package steam

import (
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

func TestDoWSteamAppID(t *testing.T) {
	if got := appId(game.DoW); got != "3556750" {
		t.Errorf("appId(DoW) = %q, want %q", got, "3556750")
	}
}
