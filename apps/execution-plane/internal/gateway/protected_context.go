package gateway

import (
	"encoding/json"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"net/http"
)

func (a *api) protectedContextChat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := negotiate(w, r, false); !ok {
		return
	}
	_, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return
	}
	turnID := r.URL.Query().Get("turn_id")
	if turnID == "" || len(turnID) > 80 {
		writeErrorCode(w, 422, "validation_error", "invalid_turn_id", "turn_id required")
		return
	}
	c, ok := a.loadChat(w, r, target, false)
	if !ok {
		return
	}
	snapshot, err := c.ProtectedContextSnapshot(r.Context(), turnID)
	if err != nil {
		if err == chat.ErrProtectedContext {
			writeErrorCode(w, 409, "conflict", "protected_context_unavailable", "protected context not available for requested turn")
			return
		}
		writeErrorCode(w, 503, "server_error", "protected_context_unavailable", "protected context unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(snapshot)
}
