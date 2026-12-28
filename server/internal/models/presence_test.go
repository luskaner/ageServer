package models

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

//go:fix inline
func presenceStringPtr(s string) *string {
	return new(s)
}

func presenceTestDefinitions() *MainPresenceDefinitions {
	return &MainPresenceDefinitions{data: map[int32]PresenceDefinition{
		0: &MainPresenceDefinition{id: 0, label: nil},
		1: &MainPresenceDefinition{id: 1, label: new("Online")},
		3: &MainPresenceDefinition{id: 3, label: new("Offline")},
	}}
}

func newPresenceTestUser(t *testing.T, gameID, dir, identifier string, platformUserID uint64) User {
	t.Helper()
	persistentMap, err := NewPersistentStringMap(NewJSONUserStore(dir))
	if err != nil {
		t.Fatalf("NewPersistentStringMap: %v", err)
	}
	users := &MainUsers{}
	users.Initialize()
	user := users.Generate(gameID, persistentMap, nil, nil, identifier, false, platformUserID, "presence")
	if user == nil {
		t.Fatal("user was not generated")
	}
	return user
}

func presencePropertiesSnapshot(t *testing.T, user User) map[int32]string {
	t.Helper()
	mainUser, ok := user.(*MainUser)
	if !ok {
		t.Fatalf("user is %T, want *MainUser", user)
	}
	if mainUser.presenceProperties == nil {
		return nil
	}
	var snapshot map[int32]string
	if err := mainUser.presenceProperties.WithReadOnly(func(properties *map[int32]string) error {
		if properties != nil {
			snapshot = maps.Clone(*properties)
		}
		return nil
	}); err != nil {
		t.Fatalf("reading presence properties: %v", err)
	}
	return snapshot
}

func encodePresenceJSON(t *testing.T, user User, definitions PresenceDefinitions, language string) (string, []any) {
	t.Helper()
	encoded, err := json.Marshal(user.EncodePresenceForLanguage(definitions, language))
	if err != nil {
		t.Fatalf("encoding presence: %v", err)
	}
	var decoded []any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decoding presence %s: %v", encoded, err)
	}
	return string(encoded), decoded
}

func TestEncodePresenceEdges(t *testing.T) {
	definitions := presenceTestDefinitions()

	t.Run("empty properties encode as array", func(t *testing.T) {
		user := newPresenceTestUser(t, game.AoE2, t.TempDir(), "/steam/1", 1)
		user.SetPresence(1)
		raw, decoded := encodePresenceJSON(t, user, definitions, "en")
		if raw != `[1,null,[]]` {
			t.Fatalf("presence = %s, want [1,null,[]]", raw)
		}
		if len(decoded) != 3 {
			t.Fatalf("presence has %d fields, want 3", len(decoded))
		}
		if properties, ok := decoded[2].([]any); !ok || len(properties) != 0 {
			t.Fatalf("properties = %#v, want empty array", decoded[2])
		}
	})

	t.Run("unknown presence id keeps triple", func(t *testing.T) {
		user := newPresenceTestUser(t, game.AoE2, t.TempDir(), "/steam/2", 2)
		user.SetPresence(4)
		raw, decoded := encodePresenceJSON(t, user, definitions, "en")
		if raw != `[4,null,[]]` {
			t.Fatalf("unknown presence = %s, want [4,null,[]]", raw)
		}
		if decoded[1] != nil {
			t.Fatalf("unknown presence label = %#v, want null", decoded[1])
		}
	})

	t.Run("AoE4 empty string property is retained", func(t *testing.T) {
		user := newPresenceTestUser(t, game.AoE4, t.TempDir(), "/steam/3", 3)
		user.SetPresence(3)
		user.SetPresenceProperty(1409823, "12345")
		user.SetPresenceProperty(1409823, "")
		raw, decoded := encodePresenceJSON(t, user, definitions, "en")
		if raw != `[3,"Offline",[[1409823,""]]]` {
			t.Fatalf("AoE4 appear-offline presence = %s, want [3,\"Offline\",[[1409823,\"\"]]]", raw)
		}
		if properties := decoded[2].([]any); len(properties) != 1 {
			t.Fatalf("properties = %#v, want one empty-string property", properties)
		}
		row := append(user.EncodeProfileInfo(197), user.EncodePresenceForLanguage(definitions, "en")...)
		encodedRow, err := json.Marshal(row)
		if err != nil {
			t.Fatalf("encoding row: %v", err)
		}
		var fields []any
		if err := json.Unmarshal(encodedRow, &fields); err != nil {
			t.Fatalf("decoding row: %v", err)
		}
		if len(fields) != 18 {
			t.Fatalf("lib197 row has %d fields, want 18", len(fields))
		}
		oldRow := append(user.EncodeProfileInfo(185), user.EncodePresenceForLanguage(definitions, "en")...)
		encodedOldRow, err := json.Marshal(oldRow)
		if err != nil {
			t.Fatalf("encoding old row: %v", err)
		}
		var oldFields []any
		if err := json.Unmarshal(encodedOldRow, &oldFields); err != nil {
			t.Fatalf("decoding old row: %v", err)
		}
		if len(oldFields) != 17 {
			t.Fatalf("lib185 row has %d fields, want 17", len(oldFields))
		}
	})

	t.Run("AoE4 label follows login language", func(t *testing.T) {
		user := newPresenceTestUser(t, game.AoE4, t.TempDir(), "/steam/4", 4)
		user.SetPresence(1)
		user.SetLanguage("en")
		if raw, _ := encodePresenceJSON(t, user, definitions, user.GetLanguage()); raw != `[1,"Online",[[1409823,""]]]` {
			t.Fatalf("English presence = %s", raw)
		}
		user.SetLanguage("es")
		if raw, _ := encodePresenceJSON(t, user, definitions, user.GetLanguage()); raw != `[1,"En línea",[[1409823,""]]]` {
			t.Fatalf("Spanish presence = %s", raw)
		}
		if raw, _ := encodePresenceJSON(t, user, definitions, "es-ES"); raw != `[1,"En línea",[[1409823,""]]]` {
			t.Fatalf("Spanish regional presence = %s", raw)
		}
	})

	t.Run("AoE3 empty -1 property deletes", func(t *testing.T) {
		user := newPresenceTestUser(t, game.AoE3, t.TempDir(), "/steam/5", 5)
		user.SetPresenceProperty(-1, "value")
		if got := presencePropertiesSnapshot(t, user); got[-1] != "value" {
			t.Fatalf("AoE3 property before delete = %#v", got)
		}
		user.SetPresenceProperty(-1, "")
		if got := presencePropertiesSnapshot(t, user); len(got) != 0 {
			t.Fatalf("AoE3 properties after delete = %#v, want empty", got)
		}
	})
}

func TestPresencePropertyDefaultsAndRestart(t *testing.T) {
	defaults := []struct {
		name    string
		gameID  string
		want    map[int32]string
		updated map[int32]string
	}{
		{
			name:    "AoE2",
			gameID:  game.AoE2,
			want:    map[int32]string{},
			updated: map[int32]string{},
		},
		{
			name:   "AoE4",
			gameID: game.AoE4,
			want:   map[int32]string{1409823: ""},
			updated: map[int32]string{
				1409823: "12345",
				909:     "",
			},
		},
		{
			name:    "AoM",
			gameID:  game.AoM,
			want:    map[int32]string{1: "RP_In_The_Main_Menu"},
			updated: map[int32]string{1: "RP_InSkirmish"},
		},
	}
	for _, tc := range defaults {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			user := newPresenceTestUser(t, tc.gameID, dir, "/steam/42", 42)
			if got := presencePropertiesSnapshot(t, user); !maps.Equal(got, tc.want) {
				t.Fatalf("new-user properties = %#v, want %#v", got, tc.want)
			}
			for id, value := range tc.updated {
				user.SetPresenceProperty(id, value)
			}
			if got := presencePropertiesSnapshot(t, user); !maps.Equal(got, tc.updated) {
				t.Fatalf("updated properties = %#v, want %#v", got, tc.updated)
			}
			reloaded := newPresenceTestUser(t, tc.gameID, dir, "/steam/42", 42)
			if got := presencePropertiesSnapshot(t, reloaded); !maps.Equal(got, tc.updated) {
				t.Fatalf("restarted properties = %#v, want %#v", got, tc.updated)
			}
		})
	}

	t.Run("AoE3 initial properties", func(t *testing.T) {
		dir := t.TempDir()
		user := newPresenceTestUser(t, game.AoE3, dir, "/steam/43", 43)
		if got := presencePropertiesSnapshot(t, user); len(got) != 0 {
			t.Fatalf("AoE3 new-user properties = %#v, want empty", got)
		}
	})

	t.Run("AoE3 updates pending", func(t *testing.T) {
		t.Skip("pending: no official AoE3 setPresence/setPresenceProperty update capture")
	})

	t.Run("AoE1 pending", func(t *testing.T) {
		t.Skip("pending: no official AoE1 presence capture")
	})
}
