package gameLogs

import (
	"fmt"
	"log"

	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/userData"
)

type Game interface {
	CreateLogs(path string) (err error)
}

var gameIdToGame = map[string]Game{
	game.AoE1: GameAoE1{},
	game.AoE2: GameAoE2{},
	game.AoE3: GameAoE3{},
	game.AoE4: GameAoE4{},
	game.AoM:  GameAoM{},
	game.DoW:  GameDoW{},
}

func CreateLogs(gameId string, path string) (err error) {
	userDataPath := userData.NewPath(path, gameId)
	if userDataPath == nil {
		// NewPath refuses a base that is not absolute: joining it would resolve
		// against the working directory of the mock game.
		return fmt.Errorf("%q is not an absolute game data path", path)
	}
	finalPath := userDataPath.String()
	log.Printf("Creating logs for game %s at path %s", gameId, finalPath)
	return gameIdToGame[gameId].CreateLogs(finalPath)
}
