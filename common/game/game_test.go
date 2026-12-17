package game

import (
	"testing"
)

// TestCatalogMatchesSupportedGames pins the catalog to the set: a game that is
// supported but missing from the catalog would reach an interface without a
// name, and an entry for a game that is not supported would offer a launch that
// cannot work.
func TestCatalogMatchesSupportedGames(t *testing.T) {
	if len(Catalog) != SupportedGames.Cardinality() {
		t.Fatalf("catalog has %d games, supported set has %d", len(Catalog), SupportedGames.Cardinality())
	}
	seen := make(map[string]bool, len(Catalog))
	for _, info := range Catalog {
		if !SupportedGames.ContainsOne(info.ID) {
			t.Errorf("catalog names unsupported game %q", info.ID)
		}
		if seen[info.ID] {
			t.Errorf("catalog repeats game %q", info.ID)
		}
		seen[info.ID] = true
		if info.Name == "" || info.Code == "" {
			t.Errorf("game %q has an empty name or code", info.ID)
		}
	}
}

// TestCatalogOrder is the order the interfaces rely on: the games screen paints
// it as it comes, and the configuration editor falls back to the first entry.
func TestCatalogOrder(t *testing.T) {
	want := []string{AoE1, AoE2, AoE3, AoE4, AoM, DoW}
	if len(Catalog) != len(want) {
		t.Fatalf("catalog has %d games, want %d", len(Catalog), len(want))
	}
	for index, id := range want {
		if Catalog[index].ID != id {
			t.Errorf("catalog[%d] is %q, want %q", index, Catalog[index].ID, id)
		}
	}
}

func TestCatalogCertificateStores(t *testing.T) {
	want := map[string]bool{
		AoE1: false,
		AoE2: true,
		AoE3: true,
		AoE4: false,
		AoM:  true,
		DoW:  false,
	}
	for _, info := range Catalog {
		if info.HasCertificateStore != want[info.ID] {
			t.Errorf("game %q HasCertificateStore = %v, want %v", info.ID, info.HasCertificateStore, want[info.ID])
		}
	}
}

func TestInfoFor(t *testing.T) {
	info, ok := InfoFor(AoE2)
	if !ok || info.Name != "Age of Empires II: DE" || info.Code != "AoE II: DE" {
		t.Fatalf("InfoFor(age2) = %+v, %v", info, ok)
	}
	if _, ok := InfoFor("unknown"); ok {
		t.Fatal("InfoFor accepted an unknown game")
	}
}
