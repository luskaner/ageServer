package shared

import (
	"net/http"

	i "github.com/luskaner/ageServer/server/internal"
)

type response struct {
	Code   int32  `json:"code"`
	Status string `json:"status"`
}

type okResponse struct {
	response
	Data any `json:"data"`
}

type errResponse struct {
	response
	ErrorCode    int32  `json:"errorCode"`
	Error        string `json:"error"`
	ErrorMessage string `json:"errorMessage"`
}

func Respond(w *http.ResponseWriter, code int32, status string, data any) {
	r := okResponse{
		Code:   code,
		Status: status,
		Data:   data,
	}
	i.JSON(w, r)
}

func RespondOK(w *http.ResponseWriter, data any) {
	Respond(w, 200, "OK", data)
}

func RespondError(w *http.ResponseWriter, code int32, status string, errorCode int32, error string, errorMessage string) {
	r := errResponse{
		Code:         code,
		Status:       status,
		ErrorCode:    errorCode,
		Error:        error,
		ErrorMessage: errorMessage,
	}
	i.JSON(w, r)
}

func RespondBadRequest(w *http.ResponseWriter) {
	RespondError(
		w,
		400,
		"BadRequest",
		-1,
		"Could not parse request body.",
		"",
	)
}

// RespondInvalidSteamTicket answers the official invalid-ticket shape
// (issue #765): HTTP 400 with errorCode 1010 and error "InvalidSteamTicket"
// instead of the generic body-parse error. The official errorMessage text was
// not captured; this detailed message stands in for it.
func RespondInvalidSteamTicket(w *http.ResponseWriter) {
	RespondError(
		w,
		400,
		"BadRequest",
		1010,
		"InvalidSteamTicket",
		"The Steam ticket is invalid or has expired.",
	)
}

func RespondNotAvailable(w *http.ResponseWriter) {
	RespondError(
		w,
		503,
		"ServiceUnavailable",
		-2,
		"Service is currently not available.",
		"",
	)
}
