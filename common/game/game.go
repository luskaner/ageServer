package game

import mapset "github.com/deckarep/golang-set/v3"

type Locatable interface {
	Path() string
}

const (
	AoE1 = "age1"
	AoE2 = "age2"
	AoE3 = "age3"
	AoE4 = "age4"
	AoM  = "athens"
	DoW  = "dow1-de"
)

var SupportedGames = mapset.NewThreadUnsafeSet[string](AoE1, AoE2, AoE3, AoE4, AoM, DoW)
var AllGames = SupportedGames

// Info is one supported game as the interfaces name it: the identifier the
// configuration uses, the name a person reads, the short code the tables show,
// and the capabilities the launcher and the server have to account for.
type Info struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
	// HasCertificateStore reports whether the game keeps a cacert.pem the
	// launcher can trust the server certificate in. AoE I: DE, AoE IV: AE, and
	// DoW: DE do not, so their game documents have no certificate settings.
	HasCertificateStore bool `json:"hasCertificateStore"`
}

// Catalog lists every supported game in the order the interfaces show it.
//
// The order is contract: a list is painted top to bottom and a screen that has
// to fall back to "the first game" takes the first entry. SupportedGames is a
// set without an order, so the catalog is a slice of its own instead of an
// iteration over it.
var Catalog = []Info{
	{ID: AoE1, Name: "Age of Empires: DE", Code: "AoE: DE"},
	{ID: AoE2, Name: "Age of Empires II: DE", Code: "AoE II: DE", HasCertificateStore: true},
	{ID: AoE3, Name: "Age of Empires III: DE", Code: "AoE III: DE", HasCertificateStore: true},
	{ID: AoE4, Name: "Age of Empires IV: AE", Code: "AoE IV: AE"},
	{ID: AoM, Name: "Age of Mythology: Retold", Code: "AoM: RT", HasCertificateStore: true},
	{ID: DoW, Name: "Dawn of War: DE", Code: "DoW: DE"},
}

// InfoFor returns the catalog entry of a game identifier.
func InfoFor(id string) (Info, bool) {
	for _, info := range Catalog {
		if info.ID == id {
			return info, true
		}
	}
	return Info{}, false
}
