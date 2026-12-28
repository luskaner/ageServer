package cloudScriptFunction

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/luskaner/ageServer/server/internal/models/athens/user"
	"github.com/luskaner/ageServer/server/internal/models/playfab"
	playfabdata "github.com/luskaner/ageServer/server/internal/models/playfab/data"
)

type AwardMissionRewardsParameters struct {
	CdnPath    string
	Difficulty string
	MissionId  string
	Won        bool
}

type AwardMissionRewardsResultItemsAdded struct {
	Amount         int    `json:"amount"`
	ItemFriendlyId string `json:"itemFriendlyId"`
}

type AwardMissionRewardsResult struct {
	ItemsAdded []AwardMissionRewardsResultItemsAdded `json:"itemsAdded"`
}

type AwardMissionRewardsFunction struct {
	*playfab.CloudScriptFunctionBase[AwardMissionRewardsParameters, AwardMissionRewardsResult]
}

func (a *AwardMissionRewardsFunction) RunTyped(_ models.Game, u models.User, parameters *AwardMissionRewardsParameters) *AwardMissionRewardsResult {
	result := &AwardMissionRewardsResult{
		ItemsAdded: []AwardMissionRewardsResultItemsAdded{},
	}
	elements := strings.Split(parameters.MissionId, "_")
	if len(elements) < 2 {
		return result
	}
	mode := elements[1]
	var category i.ProgressionCategory
	switch mode {
	case "Season0":
		category = i.ProgressionPlayFabStory
	case "DailySkirmishPlus":
		category = i.ProgressionPlayFabDaily
	case "Gauntlet":
		category = i.ProgressionPlayFabGauntlet
	default:
		return result
	}
	if i.ProgressionMasterEnabled() && !i.ProgressionActive(category) {
		return result
	}
	athensUser, ok := u.(*user.User)
	if !ok || athensUser.PlayfabData == nil {
		return result
	}
	ledgerKey := parameters.MissionId + "|" + parameters.Difficulty + "|" + strconv.FormatBool(parameters.Won)
	_ = athensUser.PlayfabData.WithReadWrite(func(data *user.Data) error {
		if data == nil {
			return fmt.Errorf("playfab data unavailable")
		}
		if data.AppliedRewards == nil {
			data.AppliedRewards = make(map[string]bool)
		}
		if data.StoryMissions == nil {
			data.StoryMissions = make(map[string]playfabdata.BaseValue[user.StoryMission])
		}
		if data.AppliedRewards[ledgerKey] {
			return nil
		}
		var rewards []AwardMissionRewardsResultItemsAdded
		var gauntletInventory []user.ProgressInventory
		switch mode {
		case "Season0":
			if parameters.Won {
				rewards = append(rewards, AwardMissionRewardsResultItemsAdded{
					Amount:         1,
					ItemFriendlyId: "Item_Season0_" + strings.Join(elements[2:], "_") + "_1",
				})
			}
		case "DailySkirmishPlus":
			// The reviewed DailySkirmishPlus loss still returns one item, so
			// the daily branch does not apply a global win-only rule.
			rewards = append(rewards, AwardMissionRewardsResultItemsAdded{
				Amount:         1,
				ItemFriendlyId: "Item_DailySkirmishPlus_" + strings.Join(elements[2:], "_") + "_1",
			})
		case "Gauntlet":
			if !parameters.Won {
				return fmt.Errorf("no rewards awarded for lost mission")
			}
			progress := data.Challenge.Progress
			if progress == nil || progress.Value == nil {
				return fmt.Errorf("no challenge progress found")
			}
			if progress.Value.MissionBeingPlayedRightNow != parameters.MissionId {
				return fmt.Errorf("challenge progress not correct")
			}
			actualMissionId := strings.Join(elements[2:], "_")
			if data.Challenge.Labyrinth == nil || data.Challenge.Labyrinth.Value == nil {
				return fmt.Errorf("no labyrinth found")
			}
			for _, mission := range data.Challenge.Labyrinth.Value.Missions {
				if mission.Id != actualMissionId {
					continue
				}
				for _, reward := range mission.Rewards {
					rewardElements := strings.Split(reward.ItemId, "_")
					if len(rewardElements) < 4 {
						continue
					}
					rarity, _ := strconv.Atoi(rewardElements[3])
					gauntletInventory = append(gauntletInventory, user.ProgressInventory{
						SeasonId: "Gauntlet",
						Item:     rewardElements[2],
						Rarity:   rarity,
					})
					rewards = append(rewards, AwardMissionRewardsResultItemsAdded{
						Amount:         reward.Amount,
						ItemFriendlyId: reward.ItemId,
					})
				}
			}
		}
		// Atomic mixed-category policy: a mission reward that includes items
		// requires PlayFabInventory too. If it is disabled, nothing is
		// persisted (not even the mission completion).
		if len(rewards) > 0 && i.ProgressionMasterEnabled() && !i.ProgressionActive(i.ProgressionPlayFabInventory) {
			return nil
		}
		switch mode {
		case "Season0":
			mission := data.StoryMissions[parameters.MissionId]
			if mission.Value == nil {
				mission = playfabdata.BaseValue[user.StoryMission]{
					LastUpdated: playfabdata.CustomTime{Time: timeNow(), Format: playfabdata.CustomTimeFormat},
					Permission:  "Private",
					Value:       &user.StoryMission{},
				}
			}
			mission.Value.State = "Completed"
			if parameters.Won {
				mission.Value.RewardsAwarded = parameters.Difficulty
				switch parameters.Difficulty {
				case "Easy":
					mission.Value.CompletionCountEasy++
				case "Medium":
					mission.Value.CompletionCountMedium++
				case "Hard":
					mission.Value.CompletionCountHard++
				}
			}
			mission.UpdateLastUpdated()
			data.StoryMissions[parameters.MissionId] = mission
		case "DailySkirmishPlus":
			// Daily progress/read models are evidence-gated; only the proven
			// reward transaction is persisted.
		case "Gauntlet":
			progress := data.Challenge.Progress
			progressValue := progress.Value
			progressValue.Inventory = append(progressValue.Inventory, gauntletInventory...)
			progressValue.CompletedMissions = append(progressValue.CompletedMissions, parameters.MissionId)
			progressValue.MissionBeingPlayedRightNow = ""
			progress.UpdateLastUpdated()
		}
		for _, reward := range rewards {
			data.Inventory = append(data.Inventory, user.PlayFabInventoryItem{
				Id:      reward.ItemFriendlyId,
				StackId: "default",
				Amount:  reward.Amount,
				Type:    "catalogItem",
			})
			result.ItemsAdded = append(result.ItemsAdded, reward)
		}
		data.AppliedRewards[ledgerKey] = true
		data.DataVersion++
		return nil
	})
	return result
}

func (a *AwardMissionRewardsFunction) Name() string {
	return "AwardMissionRewards"
}

func NewAwardMissionRewardsFunction() *AwardMissionRewardsFunction {
	f := &AwardMissionRewardsFunction{}
	f.CloudScriptFunctionBase = playfab.NewCloudScriptFunctionBase[AwardMissionRewardsParameters, AwardMissionRewardsResult](f)
	return f
}

// timeNow is a package variable so tests can pin timestamps if needed.
var timeNow = func() time.Time { return time.Now() }
