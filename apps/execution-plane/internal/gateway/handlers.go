package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/cron"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/go-chi/chi/v5"
)

// api carries the chat manager and the auth database into the HTTP handlers.
type api struct {
	classifier                  *phaseClassifier
	mgr                         *chat.Manager
	authDB                      chatTargetResolver
	modelCatalog                modelCatalogValidator
	cronClient                  *cron.Client
	cronAuth                    *cron.Authenticator
	attachments                 attachments.Resolver
	messageInputs               attachments.Resolver
	startClientInference        clientInferenceStarter
	startLocalDelegation        localDelegationStarter
	clientInferencePingInterval time.Duration
}

type chatTargetResolver interface {
	ResolveChatTarget(ctx context.Context, chatID, projectID string) (auth.ChatTarget, error)
}

// writeError writes the JSON error contract body.
func writeError(w http.ResponseWriter, status int, typ, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": typ, "message": message}})
}

// writeErrorCode writes the JSON error contract body with a machine-readable
// code discriminator, used when several errors share one HTTP status.
func writeErrorCode(w http.ResponseWriter, status int, typ, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": typ, "code": code, "message": message}})
}

func (a *api) authorizedTarget(w http.ResponseWriter, r *http.Request) (auth.Identity, auth.ChatTarget, bool) {
	identity, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return auth.Identity{}, auth.ChatTarget{}, false
	}
	chatID := chi.URLParam(r, "chat_id")
	if auth.HasReauthorization(r.Context()) {
		if err := auth.Reauthorize(r.Context()); err != nil {
			if errors.Is(err, auth.ErrDatabase) {
				writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
			} else {
				writeError(w, http.StatusUnauthorized, "unauthenticated", "invalid token")
			}
			return auth.Identity{}, auth.ChatTarget{}, false
		}
	}
	target, err := a.authDB.ResolveChatTarget(r.Context(), chatID, identity.ProjectID)
	if errors.Is(err, auth.ErrDatabase) {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
		return auth.Identity{}, auth.ChatTarget{}, false
	}
	if err != nil || target.ProjectID != identity.ProjectID || target.TeamID == "" {
		writeError(w, http.StatusNotFound, "not_found", "chat not found")
		return auth.Identity{}, auth.ChatTarget{}, false
	}
	return identity, target, true
}

func (a *api) loadChat(w http.ResponseWriter, r *http.Request, target auth.ChatTarget, admission bool) (*chat.Chat, bool) {
	var c *chat.Chat
	var err error
	if admission {
		c, err = a.mgr.GetOrCreateForMessageAdmission(r.Context(), target.ProjectID, target.WorkspaceID, target.ChatID)
	} else {
		c, err = a.mgr.GetOrCreate(r.Context(), target.ProjectID, target.WorkspaceID, target.ChatID)
	}
	if err != nil {
		writeChatLoadError(w, err)
		return nil, false
	}
	return c, true
}

func writeChatLoadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, chat.ErrChatNotFound), errors.Is(err, chat.ErrWorkspaceMismatch):
		writeError(w, http.StatusNotFound, "not_found", "chat not found")
	case errors.Is(err, auth.ErrDatabase):
		writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
	}
}

func (a *api) chatByRequest(w http.ResponseWriter, r *http.Request) (*chat.Chat, bool) {
	_, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return nil, false
	}
	return a.loadChat(w, r, target, false)
}

func writeMessageAccepted(w http.ResponseWriter, turnID string, attachmentIDs []string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "accepted", "turn_id": turnID, "attachment_ids": attachmentIDs})
}

// parseAfter reads the SSE replay cursor; a missing value means 0, and any
// non-integer or negative value is rejected.
func parseAfter(r *http.Request) (int64, bool) {
	raw := r.URL.Query().Get("after")
	if raw == "" {
		return 0, true
	}
	after, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || after < 0 {
		return 0, false
	}
	return after, true
}

func (a *api) messagesChat(w http.ResponseWriter, r *http.Request) {
	a.messagesChatWithPolicy(w, r, false)
}

func (a *api) messagesWithModelChat(w http.ResponseWriter, r *http.Request) {
	a.messagesChatWithPolicy(w, r, true)
}

func (a *api) messagesChatWithPolicy(w http.ResponseWriter, r *http.Request, requireModel bool) {
	version, ok := negotiate(w, r, true)
	if !ok {
		return
	}
	nativeTasks := protocol.NativeTasksRequested(r, version)
	identity, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return
	}
	c, ok := a.loadChat(w, r, target, true)
	if !ok {
		return
	}
	req, err := decodeMessageRequest(r.Body)
	if err != nil {
		if errors.Is(err, errInvalidMessageModel) {
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_model", "model is invalid")
			return
		}
		writeErrorCode(w, http.StatusBadRequest, "invalid_request", "invalid_request", "invalid request")
		return
	}
	if requireModel && !req.ModelSet {
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_model", "model is required")
		return
	}
	if req.Attachments == nil {
		req.Attachments = []string{}
	}
	var prepared *attachments.Prepared
	if len(req.Attachments) > 0 || r.Header.Get("Idempotency-Key") != "" {
		resolver := a.attachments
		if len(req.Attachments) == 0 && a.messageInputs != nil {
			resolver = a.messageInputs
		}
		if resolver == nil {
			if len(req.Attachments) > 0 {
				writeErrorCode(w, 426, "invalid_request", "chat_attachments_unavailable", "chat attachments are unavailable")
			} else {
				writeErrorCode(w, 503, "server_error", "message_idempotency_unavailable", "message preparation is unavailable")
			}
			return
		}
		if r.Header.Get("Idempotency-Key") == "" {
			writeErrorCode(w, 422, "validation_error", "idempotency_key_required", "Idempotency-Key is required")
			return
		}
		var exactModel *string
		if req.ModelSet {
			exactModel = &req.Model
		}
		value, err := resolver.Prepare(r.Context(), attachments.Request{NativeTasks: nativeTasks, StrictModel: req.StrictModel, Model: exactModel, ProjectID: identity.ProjectID, APIKeyID: identity.KeyID, WorkspaceID: target.WorkspaceID, ChatID: target.ChatID, Message: req.Message, IDs: req.Attachments, Key: r.Header.Get("Idempotency-Key")})
		if err != nil {
			var failure *attachments.Error
			if errors.As(err, &failure) {
				writeErrorCode(w, failure.Status, "validation_error", failure.Code, "attachment preparation failed")
			} else {
				writeErrorCode(w, 503, "server_error", "attachment_preparation_failed", "attachment preparation failed")
			}
			return
		}
		if value.NativeTasks != nativeTasks {
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "native task mode differs from the prepared input policy")
			return
		}
		if value.StrictModel != req.StrictModel {
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "strict_model differs from the prepared input policy")
			return
		}
		if value.Model != req.Model {
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "model differs from the prepared input policy")
			return
		}
		prepared = &value
	}
	if prepared != nil && prepared.Accepted {
		writeMessageAccepted(w, prepared.TurnID, req.Attachments)
		return
	}
	if req.ModelSet {
		if err := a.validateModelSelection(r.Context(), req.Model); err != nil {
			writeModelSelectionError(w, err)
			return
		}
	}
	var startErr error
	if prepared != nil {
		startErr = c.StartPreparedTurnWithModelSelection(r.Context(), *prepared, req.StrictModel, nativeTasks, req.Model)
	} else {
		startErr = c.StartTurnWithModelSelection(r.Context(), req.Message, req.StrictModel, nativeTasks, req.Model)
	}
	if err := startErr; err != nil {
		switch {
		case errors.Is(err, chat.ErrExecutionPolicyConflict):
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "native task mode differs from the admitted turn policy")
		case errors.Is(err, chat.ErrModelPolicyConflict):
			writeErrorCode(w, http.StatusConflict, "conflict", "idempotency_conflict", "model policy differs from the admitted turn policy")
		case errors.Is(err, orchestrator.ErrStrictModelUnavailable):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "strict_model_unavailable", "configured model is unavailable for strict execution")
		case errors.Is(err, orchestrator.ErrModelCatalogUnavailable), errors.Is(err, orchestrator.ErrModelIncompatible):
			writeModelSelectionError(w, err)
		case errors.Is(err, chat.ErrInvalidMessage):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "message is required")
		case errors.Is(err, chat.ErrTurnInProgress):
			writeErrorCode(w, http.StatusConflict, "conflict", "turn_in_progress", "turn already in progress")
		case errors.Is(err, auth.ErrKeyRevoked), errors.Is(err, auth.ErrKeyExpired), errors.Is(err, auth.ErrTokenExpired), errors.Is(err, auth.ErrProjectUnavailable), errors.Is(err, auth.ErrKeyNotFound), errors.Is(err, auth.ErrKeyHashMismatch), errors.Is(err, auth.ErrKeyProjectMismatch), errors.Is(err, auth.ErrInvalidClaims):
			writeError(w, http.StatusUnauthorized, "unauthenticated", "invalid token")
		case errors.Is(err, auth.ErrDatabase):
			writeError(w, http.StatusServiceUnavailable, "unavailable", "authorization service unavailable")
		case errors.Is(err, chat.ErrDraining):
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "gateway_draining", "gateway draining")
		case errors.Is(err, chat.ErrAttachmentContext):
			writeErrorCode(w, 422, "validation_error", "attachment_context_limit_exceeded", "complete attachment context does not fit")
		case errors.Is(err, attachments.ErrAttributionMismatch):
			writeErrorCode(w, http.StatusConflict, "conflict", "message_attribution_mismatch", "message attribution does not match the persisted input")
		case errors.Is(err, chat.ErrBillingUnavailable):
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "billing_unavailable", "billing control-plane unavailable")
		default:
			var denial *chat.BillingDenied
			if errors.As(err, &denial) {
				writeBillingDenial(w, denial.Denial)
				return
			}
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	turnID := c.TurnID()
	if prepared != nil {
		turnID = prepared.TurnID
	}
	writeMessageAccepted(w, turnID, req.Attachments)
}

// eventsChat serves the Agent Team Protocol SSE stream of one chat, replaying
// events with Seq greater than the after cursor.
func (a *api) eventsChat(w http.ResponseWriter, r *http.Request) {
	version, ok := negotiate(w, r, false)
	if !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}
	after, ok := parseAfter(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid after cursor")
		return
	}
	identity, _ := auth.IdentityFromContext(r.Context())
	r = r.WithContext(chat.WithTargetReauthorization(r.Context(), func(ctx context.Context) error {
		_, err := a.authDB.ResolveChatTarget(ctx, c.ChatID(), identity.ProjectID)
		return err
	}))
	if err := c.StreamVersion(w, r, after, version); err != nil {
		if errors.Is(err, chat.ErrChatNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "chat not found")
			return
		}
		upgradeRequired(w)
	}
}

// cancelChat cancels the in-flight turn of the chat.
func (a *api) cancelChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}
	identity, _ := auth.IdentityFromContext(r.Context())
	if err := c.CancelTurn(identity.KeyID); err != nil {
		if errors.Is(err, chat.ErrNoTurnInProgress) {
			writeErrorCode(w, http.StatusConflict, "conflict", "no_turn_in_progress", "no turn in progress")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "accepted", "turn_id": c.TurnID()})
}

// steerChat emits a turn.steered event for the active turn of the chat.
func (a *api) steerChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}

	var req struct {
		Text          string  `json:"text"`
		TargetAgentID *string `json:"target_agent_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if req.Text == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "text is required")
		return
	}
	targetAgentID := ""
	if req.TargetAgentID != nil {
		if !orchestrator.ValidInstanceID(*req.TargetAgentID) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid target_agent_id")
			return
		}
		targetAgentID = *req.TargetAgentID
	}

	identity, _ := auth.IdentityFromContext(r.Context())
	if err := c.SteerTurn(req.Text, targetAgentID, identity.KeyID); err != nil {
		switch {
		case errors.Is(err, chat.ErrClientInferenceUnavailable):
			writeErrorCode(w, http.StatusConflict, "conflict", "client_inference_unavailable", "steering is not allowed on a bound client inference turn")
		case errors.Is(err, chat.ErrLocalDelegationUnavailable):
			writeErrorCode(w, http.StatusConflict, "conflict", "local_delegation_unavailable", "steering is not allowed on a local delegation turn")
		case errors.Is(err, chat.ErrNoTurnInProgress):
			writeErrorCode(w, http.StatusConflict, "conflict", "no_turn_in_progress", "no turn in progress")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "accepted", "turn_id": c.TurnID()})
}

// toolOutputChat resolves a pending client tool call of the active turn with
// the client output (POST /api/v1/chats/{chat_id}/tool-output): the body
// carries call_id and output (required; output is the double-encoded JSON
// string of the DRC contract) and is_error (optional, default false).
// Resolution is idempotent by call_id: an unknown call_id (or no active
// turn) answers 404 without leaking existence across chats, a duplicate
// 409 conflict tool_already_resolved and a late output 409 conflict
// tool_timed_out.
func (a *api) toolOutputChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}

	var req struct {
		CallID  string `json:"call_id"`
		Output  string `json:"output"`
		IsError bool   `json:"is_error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if req.CallID == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "call_id is required")
		return
	}
	if len(req.CallID) > 64 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "call_id too long")
		return
	}
	if req.Output == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "output is required")
		return
	}
	if len(req.Output) > 131072 {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "output too large")
		return
	}

	identity, _ := auth.IdentityFromContext(r.Context())
	turnProof := ""
	if proofValues := r.Header.Values(localDelegationTurnProofHeader); len(proofValues) == 1 {
		turnProof = proofValues[0]
	}
	if len(turnProof) > localDelegationMaxProofBytes {
		turnProof = ""
	}
	if err := c.ResolveClientToolWithTurnProof(req.CallID, req.Output, req.IsError, identity.KeyID, turnProof); err != nil {
		switch {
		case errors.Is(err, chat.ErrClientInferenceUnavailable):
			writeErrorCode(w, http.StatusConflict, "conflict", "client_inference_unavailable", "client tool output is not allowed on a bound client inference turn")
		case errors.Is(err, chat.ErrLocalDelegationUnavailable):
			writeErrorCode(w, http.StatusConflict, "conflict", "local_delegation_unavailable", "client tool output is not bound to the initiating client")
		case errors.Is(err, chat.ErrClientToolNotFound):
			writeError(w, http.StatusNotFound, "not_found", "tool call not found")
		case errors.Is(err, chat.ErrClientToolAlreadyResolved):
			writeErrorCode(w, http.StatusConflict, "conflict", "tool_already_resolved", "tool call already resolved")
		case errors.Is(err, chat.ErrClientToolTimedOut):
			writeErrorCode(w, http.StatusConflict, "conflict", "tool_timed_out", "tool call timed out")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// approvalChat is wired in a later slice; the endpoint stays registered and
// auth-protected.
func (a *api) approvalChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	if _, ok := a.chatByRequest(w, r); !ok {
		return
	}
	writeError(w, http.StatusConflict, "conflict", "not implemented")
}

func (a *api) forkChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}
	src, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}

	var req struct {
		DestinationChatID string `json:"destination_chat_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if req.DestinationChatID == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "destination_chat_id is required")
		return
	}
	if req.DestinationChatID == src.ChatID() {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid fork destination")
		return
	}
	if src.TurnInProgress() {
		writeError(w, http.StatusConflict, "conflict", "source chat busy")
		return
	}

	if err := a.mgr.Fork(r.Context(), id.ProjectID, src.WorkspaceID(), src.ChatID(), req.DestinationChatID); err != nil {
		switch {
		case errors.Is(err, chat.ErrTurnInProgress):
			writeErrorCode(w, http.StatusConflict, "conflict", "turn_in_progress", "source chat busy")
		case errors.Is(err, chat.ErrInvalidForkDestination), errors.Is(err, chat.ErrWorkspaceMismatch), errors.Is(err, chat.ErrChatNotFound):
			writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_fork_destination", "invalid fork destination")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"source_chat_id":      src.ChatID(),
		"destination_chat_id": req.DestinationChatID,
	})
}

// restoreChat rebuilds the orchestrator from the client-held context: the
// body's orchestrator_context, the compacted context first followed by
// orchestrator assistant messages, replaces the chat history and the
// persisted context row. A malformed context answers 422 validation_error
// invalid orchestrator context; an active turn answers 409 turn_in_progress.
func (a *api) restoreChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}

	var req struct {
		OrchestratorContext []struct {
			Kind    string `json:"kind"`
			TurnID  string `json:"turn_id"`
			Content string `json:"content"`
		} `json:"orchestrator_context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}

	entries := make([]chat.RestoreEntry, 0, len(req.OrchestratorContext))
	for _, e := range req.OrchestratorContext {
		entries = append(entries, chat.RestoreEntry{Kind: e.Kind, TurnID: e.TurnID, Content: e.Content})
	}

	if err := c.Restore(entries); err != nil {
		switch {
		case errors.Is(err, chat.ErrTurnInProgress):
			writeErrorCode(w, http.StatusConflict, "conflict", "turn_in_progress", "turn already in progress")
		case errors.Is(err, chat.ErrInvalidRestoreContext):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid orchestrator context")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "restored", "turn_id": nil})
}

// capabilities advertises the Agent Team Protocol surface served by this
// gateway.
func (a *api) capabilities(w http.ResponseWriter, r *http.Request) {
	version, ok := negotiate(w, r, false)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	nativeTasks := protocol.NativeTasksRequested(r, version)
	response := CapabilitiesWithExtensions(version, nativeTasks)
	if version == 3 && nativeTasks {
		response.Features = append(response.Features, "local_first_operations")
		response.Features = append(response.Features, "local_first_delegations")
	}
	if version == 3 {
		if identity, ok := auth.IdentityFromContext(r.Context()); ok {
			if config, configured := clientInferenceSimulatorConfig(); configured && identity.ProjectID == config.projectID {
				response.Features = append(response.Features, "smidja_client_inference_simulation")
			}
		}
	}
	_ = json.NewEncoder(w).Encode(response)
}
