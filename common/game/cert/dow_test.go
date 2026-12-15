package cert

import (
	"testing"

	"github.com/luskaner/ageServer/common/game"
)

func TestDoWHasCA(t *testing.T) {
	if HasCA(game.DoW) {
		t.Errorf("HasCA(DoW) = true, want false (DoW DE uses OS trust store)")
	}
}
