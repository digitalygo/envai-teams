package gateway

import (
	"encoding/json"
	"net/http"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
)

func (a *api) startJob(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		chat.JobInput
	}
	if !decodeNativeRequest(w, r, &req) {
		return
	}
	if req.WorkspaceID != c.WorkspaceID() {
		writeError(w, 422, "validation_error", "workspace_id must match the chat workspace")
		return
	}
	receipt, err := c.StartJob(r.Context(), req.JobInput)
	if err != nil {
		writeNativeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(receipt)
}
