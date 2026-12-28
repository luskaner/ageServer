package account

import (
	"net/http"
	"unicode"
	"unicode/utf8"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

type addProfilePropertyRequest struct {
	profilePropertiesRequest
	PropertyValue string `schema:"property_value"`
}

func validProfilePropertyID(id string) bool {
	if id == "" || len(id) > models.MaxProfilePropertyKeyLength || !utf8.ValidString(id) {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func profilePropertiesSize(properties map[string]string) int {
	size := 0
	for key, value := range properties {
		// Account for the key, value and the small JSON punctuation overhead.
		size += len(key) + len(value) + 4
	}
	return size
}

func AddProfileProperty(w http.ResponseWriter, r *http.Request) {
	response := i.A{0}
	var req addProfilePropertyRequest
	err := i.Bind(r, &req)
	if err != nil {
		i.JSON(&w, response)
		return
	}
	if !validProfilePropertyID(req.PropertyId) {
		i.JSON(&w, i.A{2})
		return
	}
	sess := models.SessionOrPanic(r)
	u, ok := models.G(r).Users().GetUserById(sess.GetUserId())
	if !ok || u == nil {
		i.JSON(&w, response)
		return
	}
	profileProperties := u.GetProfileProperties()
	if profileProperties != nil {
		rejected := false
		_ = profileProperties.WithReadWrite(func(data *map[string]string) error {
			if data == nil {
				return nil
			}
			if *data == nil {
				*data = make(map[string]string)
			}
			_, exists := (*data)[req.PropertyId]
			if !exists && len(*data) >= models.MaxProfileProperties {
				rejected = true
				return nil
			}
			previous, hadPrevious := (*data)[req.PropertyId]
			(*data)[req.PropertyId] = req.PropertyValue
			if profilePropertiesSize(*data) > models.MaxProfilePropertiesBytes {
				if hadPrevious {
					(*data)[req.PropertyId] = previous
				} else {
					delete(*data, req.PropertyId)
				}
				rejected = true
			}
			return nil
		})
		if rejected {
			i.JSON(&w, i.A{2})
			return
		}
	}
	i.JSON(&w, response)
}
