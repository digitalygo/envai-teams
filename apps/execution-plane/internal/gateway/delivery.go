package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/go-chi/chi/v5"
)

func (a *api) taskChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, false); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}
	task, found := c.Task(chi.URLParam(r, "task_id"))
	if !found {
		writeErrorCode(w, http.StatusNotFound, "not_found", "task_unknown", "task is unknown; restart or eviction may have removed its status")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(task)
}

func (a *api) cancelTaskChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Subtree bool `json:"subtree"`
	}
	if !decodeNativeRequest(w, r, &req) {
		return
	}
	taskID := chi.URLParam(r, "task_id")
	identity, _ := auth.IdentityFromContext(r.Context())
	cancelled, err := c.CancelTaskWithActor(taskID, req.Subtree, identity.KeyID)
	if err != nil {
		writeNativeError(w, err)
		return
	}
	if !cancelled {
		writeErrorCode(w, http.StatusNotFound, "not_found", "task_unknown", "active task not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"task_id": taskID, "status": "cancelled", "subtree": req.Subtree})
}

func (a *api) deliverChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		chat.Delivery
	}
	if !decodeNativeRequest(w, r, &req) {
		return
	}
	if req.WorkspaceID != c.WorkspaceID() {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "workspace_id must match the chat workspace")
		return
	}
	receipt, err := c.Deliver(r.Context(), req.Delivery)
	if err != nil {
		writeNativeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(receipt)
}

func (a *api) delegateChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		chat.Delegation
	}
	if !decodeNativeRequest(w, r, &req) {
		return
	}
	if req.WorkspaceID != c.WorkspaceID() {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "workspace_id must match the chat workspace")
		return
	}
	target, err := a.authDB.ResolveChatTarget(r.Context(), req.TargetChatID, c.ProjectID())
	if err != nil || target.ProjectID != c.ProjectID() || target.WorkspaceID != c.WorkspaceID() {
		writeError(w, http.StatusNotFound, "not_found", "target chat not found")
		return
	}
	receipt, err := a.mgr.Delegate(r.Context(), c.ProjectID(), c.WorkspaceID(), c.ChatID(), req.Delegation)
	if err != nil {
		writeNativeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(receipt)
}

func decodeNativeRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "request must contain one JSON object")
		return false
	}
	return true
}

func writeNativeError(w http.ResponseWriter, err error) {
	var denial *chat.BillingDenied
	switch {
	case errors.As(err, &denial):
		writeBillingDenial(w, denial.Denial)
	case errors.Is(err, chat.ErrBillingUnavailable):
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "billing_unavailable", "billing control-plane unavailable")
	case errors.Is(err, auth.ErrKeyRevoked), errors.Is(err, auth.ErrKeyExpired), errors.Is(err, auth.ErrTokenExpired), errors.Is(err, auth.ErrProjectUnavailable), errors.Is(err, auth.ErrKeyNotFound), errors.Is(err, auth.ErrKeyHashMismatch), errors.Is(err, auth.ErrKeyProjectMismatch), errors.Is(err, auth.ErrInvalidClaims):
		writeError(w, http.StatusUnauthorized, "unauthenticated", "invalid token")
	case errors.Is(err, auth.ErrDatabase):
		writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
	case errors.Is(err, orchestrator.ErrStrictModelUnavailable):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "strict_model_unavailable", "configured model is unavailable for strict execution")
	case errors.Is(err, chat.ErrClientInferenceUnavailable):
		writeErrorCode(w, http.StatusConflict, "conflict", "client_inference_unavailable", "delivery is not allowed on a bound client inference turn")
	case errors.Is(err, chat.ErrLocalDelegationUnavailable):
		writeErrorCode(w, http.StatusConflict, "conflict", "local_delegation_unavailable", "delivery is not allowed on a local delegation turn")
	case errors.Is(err, chat.ErrInvalidDelivery), errors.Is(err, chat.ErrInvalidDelegation), errors.Is(err, chat.ErrInvalidMessage):
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid delivery or delegation")
	case errors.Is(err, chat.ErrDeliveryConflict):
		writeErrorCode(w, http.StatusConflict, "conflict", "delivery_conflict", "event_id was already used with different content")
	case errors.Is(err, chat.ErrDeliveryFull):
		writeErrorCode(w, http.StatusTooManyRequests, "rate_limit_error", "delivery_inbox_full", "delivery inbox is full")
	case errors.Is(err, chat.ErrTurnInProgress):
		writeErrorCode(w, http.StatusConflict, "conflict", "turn_in_progress", "target chat already has an active turn")
	case errors.Is(err, chat.ErrDraining):
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "gateway_draining", "gateway draining")
	case errors.Is(err, chat.ErrChatNotFound), errors.Is(err, chat.ErrWorkspaceMismatch):
		writeError(w, http.StatusNotFound, "not_found", "chat not found")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
	}
}
