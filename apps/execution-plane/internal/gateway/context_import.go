package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
)

func writeContextImportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, chat.ErrInvalidContextImport):
		writeErrorCode(w, 422, "validation_error", "invalid_context_import", "invalid client context history")
	case errors.Is(err, chat.ErrContextImportConflict), errors.Is(err, completions.ErrContextImportConflict):
		writeErrorCode(w, 409, "conflict", "context_import_conflict", "client context receipt or fresh chat state conflicts")
	case errors.Is(err, chat.ErrContextImportPolicy):
		writeErrorCode(w, 422, "validation_error", "context_import_policy", "client context requires a plain dedicated tool-only team")
	case errors.Is(err, auth.ErrInvalidClaims), errors.Is(err, auth.ErrKeyRevoked), errors.Is(err, auth.ErrKeyExpired):
		writeError(w, 401, "unauthenticated", "invalid token")
	case errors.Is(err, chat.ErrChatNotFound):
		writeError(w, 404, "not_found", "chat not found")
	default:
		writeErrorCode(w, 503, "server_error", "context_import_unavailable", "client context import unavailable")
	}
}

func (a *api) contextImportChat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	_, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return
	}
	if a.mgr == nil || !a.mgr.ContextImportAvailable() || a.messageInputs == nil || !a.clientToolSignerConfigured {
		writeContextImportError(w, chat.ErrContextImportUnavailable)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil || len(body) > chat.MaxContextImportBytes {
		writeContextImportError(w, chat.ErrInvalidContextImport)
		return
	}
	var req struct {
		Messages json.RawMessage `json:"messages"`
	}
	if decodeStrictJSON(body, &req) != nil {
		writeContextImportError(w, chat.ErrInvalidContextImport)
		return
	}
	// Reject case aliases as well as duplicate/unknown fields.
	var exact map[string]json.RawMessage
	if json.Unmarshal(body, &exact) != nil || len(exact) != 1 || exact["messages"] == nil {
		writeContextImportError(w, chat.ErrInvalidContextImport)
		return
	}
	c, ok := a.loadChat(w, r, target, true)
	if !ok {
		return
	}
	digest, err := c.ImportClientContext(r.Context(), req.Messages)
	if err != nil {
		writeContextImportError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "imported", "chat_id": c.ChatID(), "context_digest": digest})
}
