package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/go-chi/chi/v5"
)

// api carries the chat manager and the auth database into the HTTP handlers.
type api struct {
	mgr              *chat.Manager
	authDB           chatTargetResolver
	attachments      attachments.Resolver
	messageInputs    attachments.Resolver
	piiService       *pii.Service
	messageBodyLimit int64
}

// chatTargetResolver resolves the workspace/team target of one chat for the
// calling subject. *auth.DB implements it; handlers tests stub it.
type chatTargetResolver interface {
	ResolveChatTarget(ctx context.Context, chatID, subject string) (auth.ChatTarget, error)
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

func decodeStrictJSON(r *http.Request, destination any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("invalid request")
	}
	return nil
}

// chatByRequest resolves the chat from the chat_id path parameter and
// verifies the caller owns it: the auth database resolves the chat target
// fail-closed (404 for missing or foreign chats, no existence leak) and the
// manager creates the in-memory chat on first use. On any failure it writes
// the error response and reports not-ok.
func (a *api) chatByRequest(w http.ResponseWriter, r *http.Request) (*chat.Chat, bool) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return nil, false
	}
	chatID := chi.URLParam(r, "chat_id")
	target, err := a.authDB.ResolveChatTarget(r.Context(), chatID, id.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "chat not found")
		return nil, false
	}
	c, err := a.mgr.GetOrCreate(r.Context(), id.UserID, target.WorkspaceID, chatID)
	if err != nil {
		if errors.Is(err, chat.ErrChatNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "chat not found")
			return nil, false
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return nil, false
	}
	return c, true
}

func invalidDictionaryError(err error) bool {
	return errors.Is(err, pii.ErrDictionaryConflict) || errors.Is(err, pii.ErrInvalidDictionary) || errors.Is(err, pii.ErrInvalidKey) || errors.Is(err, pii.ErrDictionaryLimit)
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

// messagesChat accepts a user message: it implicitly opens a turn on the
// chat and answers 202 with the orchestrator completion id of the new turn.
func (a *api) messagesChat(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiate(w, r, true); !ok {
		return
	}
	c, ok := a.chatByRequest(w, r)
	if !ok {
		return
	}

	var req struct {
		Message     string   `json:"message"`
		Attachments []string `json:"attachment_ids"`
	}
	anonymize := false
	var dictionary map[string]string
	v3 := strings.HasPrefix(r.URL.Path, "/api/v1/atp/v3/")
	if v3 {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			} else {
				writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			}
			return
		}
		decoded, err := decodeV3MessageRequest(raw)
		if err != nil {
			switch {
			case errors.Is(err, errInvalidAnonymize):
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_anonymize", "anonymize must be a boolean")
			case errors.Is(err, errInvalidDictionary):
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_dictionary", "dictionary must be a valid object and requires anonymize=true")
			default:
				writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			}
			return
		}
		req.Message = decoded.Message
		req.Attachments = decoded.Attachments
		anonymize = decoded.Anonymize
		dictionary = decoded.Dictionary
		limit := a.messageBodyLimit
		if limit <= 0 {
			limit = auth.DefaultCompletionBodyLimit
		}
		if !anonymize && int64(len(raw)) > limit {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
	} else if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}

	if req.Attachments == nil {
		req.Attachments = []string{}
	}
	if anonymize && a.piiService == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "pii_unavailable", "privacy protection is unavailable")
		return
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
		value, err := resolver.Prepare(r.Context(), attachments.Request{UserID: c.UserID(), WorkspaceID: c.WorkspaceID(), ChatID: c.ChatID(), Message: req.Message, IDs: req.Attachments, Key: r.Header.Get("Idempotency-Key"), Anonymize: anonymize, Dictionary: dictionary})
		if err != nil {
			var failure *attachments.Error
			if errors.As(err, &failure) {
				writeErrorCode(w, failure.Status, "validation_error", failure.Code, "attachment preparation failed")
			} else {
				writeErrorCode(w, 503, "server_error", "attachment_preparation_failed", "attachment preparation failed")
			}
			return
		}
		if anonymize && !value.Anonymize {
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "privacy_preparation_unavailable", "privacy-protected message preparation is unavailable")
			return
		}
		prepared = &value
	}
	if anonymize && (prepared == nil || !prepared.Accepted) {
		err := a.piiService.ValidateSeed(r.Context(), pii.Scope{UserID: c.UserID(), WorkspaceID: c.WorkspaceID(), ChatID: c.ChatID()}, dictionary)
		if err != nil {
			if invalidDictionaryError(err) {
				writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_dictionary", "dictionary is invalid or conflicts with existing chat state")
			} else {
				writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "pii_unavailable", "privacy protection is unavailable")
			}
			return
		}
	}
	var startErr error
	if prepared != nil && !prepared.Accepted {
		if anonymize {
			startErr = c.StartAnonymizedTurn(r.Context(), req.Message, dictionary, prepared)
		} else {
			startErr = c.StartPreparedTurn(r.Context(), *prepared)
		}
	} else if prepared == nil {
		if anonymize {
			startErr = c.StartAnonymizedTurn(r.Context(), req.Message, dictionary, nil)
		} else {
			startErr = c.StartTurn(r.Context(), req.Message)
		}
	}
	if err := startErr; err != nil {
		switch {
		case errors.Is(err, chat.ErrInvalidMessage):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "message is required")
		case errors.Is(err, chat.ErrTurnInProgress):
			writeErrorCode(w, http.StatusConflict, "conflict", "turn_in_progress", "turn already in progress")
		case errors.Is(err, chat.ErrDraining):
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "gateway_draining", "gateway draining")
		case errors.Is(err, chat.ErrAttachmentContext):
			writeErrorCode(w, 422, "validation_error", "attachment_context_limit_exceeded", "complete attachment context does not fit")
		case errors.Is(err, chat.ErrPrivacyUnavailable):
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "pii_unavailable", "privacy protection is unavailable")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	turnID := c.TurnID()
	if prepared != nil {
		turnID = prepared.TurnID
	}
	response := map[string]any{"status": "accepted", "turn_id": turnID, "attachment_ids": req.Attachments}
	if anonymize {
		response["anonymize"] = true
	}
	_ = json.NewEncoder(w).Encode(response)
}

// eventsChat serves the Agent Team Protocol SSE stream of one chat, replaying
// events with Seq greater than the after cursor.
func (a *api) dictionaryChat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := negotiate(w, r, false); !ok {
		return
	}
	identity, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}
	chatID := chi.URLParam(r, "chat_id")
	target, err := a.authDB.ResolveChatTarget(r.Context(), chatID, identity.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "chat not found")
		return
	}
	if a.piiService == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "pii_unavailable", "privacy dictionary is unavailable")
		return
	}
	turnID := r.URL.Query().Get("turn_id")
	if len(turnID) > 80 {
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_turn_id", "turn_id is invalid")
		return
	}
	snapshot, err := a.piiService.Recover(r.Context(), pii.Scope{UserID: identity.UserID, WorkspaceID: target.WorkspaceID, ChatID: chatID}, turnID)
	if err != nil {
		switch {
		case errors.Is(err, pii.ErrNotFound), errors.Is(err, pii.ErrInvalidScope):
			writeError(w, http.StatusNotFound, "not_found", "dictionary not found")
		case errors.Is(err, pii.ErrExpired), errors.Is(err, pii.ErrCorrupt):
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "dictionary_unavailable", "privacy dictionary is unavailable")
		default:
			writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "dictionary_unavailable", "privacy dictionary is unavailable")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if turnID == "" {
		_ = json.NewEncoder(w).Encode(map[string]any{"chat_id": chatID, "dictionary": snapshot.Dictionary, "dictionary_revision": snapshot.Revision})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"chat_id": chatID, "turn_id": turnID, "dictionary_delta": snapshot.Delta, "dictionary_revision": snapshot.Revision})
}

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
	if err := c.StreamVersion(w, r, after, version); err != nil {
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
	if err := c.CancelTurn(); err != nil {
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

	if err := c.SteerTurn(req.Text, targetAgentID); err != nil {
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

	if err := c.ResolveClientTool(req.CallID, req.Output, req.IsError); err != nil {
		switch {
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

// forkChat copies the conversation history of the source chat (the chat_id in
// the path) into the destination chat created on the control plane. The
// destination must exist, belong to the same workspace and user, and have no
// history and no active turn; violations answer 422 invalid fork destination.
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
	if err := decodeStrictJSON(r, &req); err != nil {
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

	if err := a.mgr.Fork(r.Context(), id.UserID, src.WorkspaceID(), src.ChatID(), req.DestinationChatID); err != nil {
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
			Kind      string `json:"kind"`
			TurnID    string `json:"turn_id"`
			Content   string `json:"content"`
			ToolCalls []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"tool_calls"`
		} `json:"orchestrator_context"`
	}
	if err := decodeStrictJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}

	entries := make([]chat.RestoreEntry, 0, len(req.OrchestratorContext))
	for _, e := range req.OrchestratorContext {
		toolCalls := make([]orchestrator.ToolCall, 0, len(e.ToolCalls))
		for _, call := range e.ToolCalls {
			toolCalls = append(toolCalls, orchestrator.ToolCall{ID: call.ID, Name: call.Name, Arguments: call.Arguments})
		}
		entries = append(entries, chat.RestoreEntry{Kind: e.Kind, TurnID: e.TurnID, Content: e.Content, ToolCalls: toolCalls})
	}

	if err := c.RestoreWithContext(r.Context(), entries); err != nil {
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
	capabilities := CapabilitiesFor(version)
	if version == 3 && a.piiService != nil {
		capabilities.EventTypes = append(capabilities.EventTypes, orchestrator.EventTurnDictionaryDelta)
		capabilities.Features = append(capabilities.Features, "pii_anonymization")
	}
	_ = json.NewEncoder(w).Encode(capabilities)
}
