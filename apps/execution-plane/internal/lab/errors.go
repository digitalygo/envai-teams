package lab

import (
	"encoding/json"
	"net/http"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/lab/store"
)

// structuredToolError renders a machine-readable tool error string that is fed
// to the model as a tool result. The structured error code is stable so the live
// suite can assert on it from a real role=tool message.
func structuredToolError(code, message string) string {
	obj := map[string]string{"error": code, "message": message}
	b, _ := json.Marshal(obj)
	return string(b)
}

// fileToolError maps a store/vfs error to its structured tool error text and
// stable code (file_exists / file_not_found / invalid_path).
func fileToolError(err error) (string, string) {
	switch {
	case err == nil:
		return "ok", ""
	case err == store.ErrFileExists:
		return structuredToolError("file_exists", "file already exists"), "file_exists"
	case err == store.ErrFileNotFound:
		return structuredToolError("file_not_found", "file not found"), "file_not_found"
	default:
		return structuredToolError("invalid_path", err.Error()), "invalid_path"
	}
}

// errorEnvelope is the JSON error body returned by the lab HTTP API. It never
// carries secrets or raw requests.
type errorEnvelope struct {
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Code    int    `json:"code,omitempty"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, code int, typ, msg string) {
	env := errorEnvelope{}
	env.Error.Type = typ
	env.Error.Message = msg
	env.Error.Code = code
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(env)
}
