package dow

import (
	"net/http"

	"github.com/luskaner/ageServer/server/internal/models"
)

type dowResources struct {
	models.MainResources
}

// ReturnSignedAsset answers 404 when a signed catalogue is not shipped for DoW
// (such as itemDefinitions.json), avoiding per-game route exclusions in router/game.go.
func (r *dowResources) ReturnSignedAsset(name string, w *http.ResponseWriter, req *http.Request, keyedResponse bool) {
	if keyedResponse {
		if body, ok := r.SignedAssets()[name]; !ok || len(body) == 0 {
			http.NotFound(*w, req)
			return
		}
	} else {
		if body, ok := r.ArrayFiles()[name]; !ok || len(body) == 0 {
			http.NotFound(*w, req)
			return
		}
	}
	r.MainResources.ReturnSignedAsset(name, w, req, keyedResponse)
}
