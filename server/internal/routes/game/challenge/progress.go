package challenge

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

// maxChallengeProgressRecordsFallback bounds one request when the game has no
// challenge catalog to derive the limit from.
const maxChallengeProgressRecordsFallback = 256

// decodeProgressPayload reads the progress document of a client. AoE IV sends
// JSON, while other games post the same endpoint as form data, so both shapes
// are accepted instead of failing the request on a content type mismatch.
func decodeProgressPayload(r *http.Request) (any, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	var payload any
	if len(bytes.TrimSpace(body)) > 0 && json.Unmarshal(body, &payload) == nil {
		return payload, nil
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if err = r.ParseForm(); err != nil {
		return nil, err
	}
	form := make(map[string]any, len(r.PostForm))
	for key, values := range r.PostForm {
		if len(values) == 0 {
			continue
		}
		var decoded any
		if json.Unmarshal([]byte(values[0]), &decoded) == nil {
			form[key] = decoded
		} else {
			form[key] = values[0]
		}
	}
	return form, nil
}

// collectProgress extracts progress records from single records, arrays, and
// nested envelopes used by different AoE IV client builds.
func collectProgress(value any, out *[]models.ChallengeProgress) {
	collectProgressLimited(value, out, int(^uint(0)>>1))
}

// collectProgressLimited is collectProgress with a record cap. It returns
// false as soon as more than limit records are found, so an oversized payload
// cannot allocate an unbounded slice or keep walking nested structures.
func collectProgressLimited(value any, out *[]models.ChallengeProgress, limit int) bool {
	switch v := value.(type) {
	case map[string]any:
		if _, ok := v["progressID"]; ok {
			if len(*out) >= limit {
				return false
			}
			*out = append(*out, models.ChallengeProgress(v))
			return true
		}
		if _, ok := v["definition.definitionID"]; ok {
			if len(*out) >= limit {
				return false
			}
			*out = append(*out, models.ChallengeProgress(v))
			return true
		}
		for _, child := range v {
			if !collectProgressLimited(child, out, limit) {
				return false
			}
		}
	case []any:
		for _, child := range v {
			if !collectProgressLimited(child, out, limit) {
				return false
			}
		}
	}
	return true
}

func updateProgress(w http.ResponseWriter, r *http.Request) {
	payload, err := decodeProgressPayload(r)
	if err != nil {
		i.JSON(&w, i.A{2, i.A{}, i.A{}})
		return
	}
	game := models.G(r)
	// Validate definition IDs and bound one request by the game's challenges
	// catalog so attacker-controlled payloads cannot grow or flood the
	// persisted document.
	targets := challengeTargets(game)
	limit := len(targets)
	if limit == 0 {
		limit = maxChallengeProgressRecordsFallback
	}
	var incoming []models.ChallengeProgress
	if !collectProgressLimited(payload, &incoming, limit) || len(incoming) > limit {
		i.JSON(&w, i.A{2, i.A{}, i.A{}})
		return
	}
	if len(incoming) == 0 {
		// Some builds send progress events rather than full records. Do not
		// fabricate progress from an unknown event; acknowledge safely.
		i.JSON(&w, i.A{0, i.A{}, i.A{}})
		return
	}
	if models.SafeForRequest(r) {
		// Safe mode acknowledges the update without persisting it.
		i.JSON(&w, i.A{0, i.A{}, i.A{}})
		return
	}
	sess := models.SessionOrPanic(r)
	user, ok := game.Users().GetUserById(sess.GetUserId())
	if !ok || user.GetChallengeProgress() == nil {
		i.JSON(&w, i.A{2, i.A{}, i.A{}})
		return
	}
	hasCatalog := len(targets) > 0
	err = user.GetChallengeProgress().WithReadWrite(func(data *[]models.ChallengeProgress) error {
		if data == nil {
			return nil
		}
		// Index both identifiers so partial records that omit progressID still
		// update the matching challenge instead of creating duplicates.
		byID := make(map[string]int, len(*data)*2)
		indexRecord := func(idx int, record models.ChallengeProgress) {
			for _, field := range []string{"progressID", "definition.definitionID"} {
				if id, exists := record[field]; exists {
					byID[field+":"+jsonKey(id)] = idx
				}
			}
		}
		for idx, current := range *data {
			indexRecord(idx, current)
		}
		for _, next := range incoming {
			definitionValue, hasDefinition := next[models.ChallengeProgressFieldDefinitionID]
			validDefinition := false
			if hasDefinition {
				definitionID, ok := models.ChallengeProgressDefinitionID(next)
				if !ok {
					continue
				}
				if hasCatalog {
					if _, known := targets[definitionID]; !known {
						// Drop records referencing a challenge that the loaded
						// catalog does not declare.
						continue
					}
				}
				validDefinition = true
			}
			idx, found := -1, false
			// The definition is stable across resource updates while progressID
			// is reintroduced, so it takes precedence when both are present.
			if hasDefinition {
				if existing, ok := byID[models.ChallengeProgressFieldDefinitionID+":"+jsonKey(definitionValue)]; ok {
					idx, found = existing, true
				}
			}
			if !found {
				if id, exists := next["progressID"]; exists {
					if existing, ok := byID["progressID:"+jsonKey(id)]; ok {
						idx, found = existing, true
					}
				}
			}
			if found {
				// Merge fields: batched/event updates often contain only status or
				// progress and must not erase the other persisted fields.
				maps.Copy((*data)[idx], next)
				indexRecord(idx, (*data)[idx])
				continue
			}
			// Never append an unknown progressID or a record that cannot be
			// backed by the challenge catalog. Without a catalog only existing
			// records may be updated.
			if !hasCatalog || !validDefinition {
				continue
			}
			progressID, hasProgressID := models.ChallengeProgressID(next)
			if !hasProgressID || progressID <= 0 || progressID > int64(len(targets)) {
				continue
			}
			if len(*data) >= len(targets) {
				continue
			}
			idx = len(*data)
			copyRecord := make(models.ChallengeProgress, len(next))
			maps.Copy(copyRecord, next)
			*data = append(*data, copyRecord)
			indexRecord(idx, copyRecord)
		}
		return nil
	})
	if err != nil {
		i.JSON(&w, i.A{2, i.A{}, i.A{}})
		return
	}
	i.JSON(&w, i.A{0, i.A{}, i.A{}})
}

func jsonKey(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
