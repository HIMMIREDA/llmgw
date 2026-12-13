package httpx

import (
	"encoding/json"
	"net/http"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

// WriteError writes an OpenAI-shaped error. code is optional ("" is omitted).
func WriteError(w http.ResponseWriter, status int, errType, message, code string) {
	WriteJSON(w, status, api.ErrorResponse{Error: api.ErrorDetail{Message: message, Type: errType, Code: code}})
}

// WriteJSON encodes v before writing anything, so a marshal failure can still
// become a clean 500 instead of a half-written body.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		status = http.StatusInternalServerError
		body = []byte(`{"error":{"message":"failed to encode response","type":"` + api.ErrTypeServer + `"}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
