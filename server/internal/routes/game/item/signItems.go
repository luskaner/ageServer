package item

import (
	"net/http"
	"strconv"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
)

// SignItems answers the signature covering the crc the client computed.
//
// The client sends the crc itself, not the items, so it is signed as received:
// hashing it again would sign a value the client never verifies against. With
// Sign off there is nothing to verify against and the reply is a refusal: result
// code 2 and no signature.
//
// A missing or malformed crc is refused the same way instead of being signed as
// 0. That is this server's choice: no official reply to such a request is known.
//
// The crc contract is captured for AoE2, AoE3, AoE4 and AoM. No AoE1 signItems
// request has been captured, so the AoE1 behaviour is not described as captured.
//
// If the requesting user's platform user ID is in SignConfigRuntime.PlatformUserIdExceptions,
// the signing behavior is inverted: users in the exception list get the opposite
// of the global Enabled setting.
func SignItems(w http.ResponseWriter, r *http.Request) {
	// Check if this user is in the exception list (reverse behavior)
	invertSigning := isPlatformUserIdException(r)

	// Global Enabled XOR invertSigning = effective signing for this user
	effectiveEnabled := i.SignConfigRuntime.Enabled != invertSigning

	if !effectiveEnabled {
		i.JSON(&w, i.A{2, ""})
		return
	}
	// FormValue covers the crc arriving in the body, in the query string or, as
	// AoE3 sometimes sends it, in both.
	crc, err := strconv.ParseUint(r.FormValue("crc"), 10, 32)
	if err != nil {
		i.JSON(&w, i.A{2, ""})
		return
	}
	signature, err := models.SignTag(uint32(crc))
	if err != nil {
		i.JSON(&w, i.A{2, ""})
		return
	}
	i.JSON(&w, i.A{0, signature})
}

// isPlatformUserIdException checks if the requesting user's platform user ID
// is in the SignConfigRuntime.PlatformUserIdExceptions list.
func isPlatformUserIdException(req *http.Request) bool {
	userVal := req.Context().Value("user")
	if userVal == nil {
		return false
	}
	user, ok := userVal.(models.User)
	if !ok {
		return false
	}
	platformUserId := user.GetPlatformUserID()
	for _, exception := range i.SignConfigRuntime.PlatformUserIdExceptions {
		if exception == strconv.FormatUint(platformUserId, 10) {
			return true
		}
	}
	return false
}
