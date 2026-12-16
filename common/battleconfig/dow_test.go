package battleconfig

import (
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

func TestDoWDefaultSimulationPeriod(t *testing.T) {
	if got := GetDefaultSimulationPeriod(game.DoW); got != 125 {
		t.Errorf("GetDefaultSimulationPeriod(DoW) = %v, want 125", got)
	}
}
