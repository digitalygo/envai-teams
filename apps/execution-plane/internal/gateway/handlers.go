package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/run"
	"github.com/go-chi/chi/v5"
)

// api carries the run session manager into the HTTP handlers.
type api struct {
	mgr *run.Manager
}

// writeError writes the JSON error contract body.
func writeError(w http.ResponseWriter, status int, typ, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"type": typ, "message": message}})
}

// writeAccepted writes the 202 JSON contract body.
func writeAccepted(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "accepted"})
}

// msgOr returns msg when ok, otherwise fallback.
func msgOr(msg string, ok bool, fallback string) string {
	if ok {
		return msg
	}
	return fallback
}

// sessionByRunID loads the session from the run_id path parameter and
// verifies the caller owns it; on any failure it writes a 404 and reports
// not-ok.
func sessionByRunID(w http.ResponseWriter, r *http.Request, a *api) (*run.Session, bool) {
	sess, ok := a.mgr.Get(chi.URLParam(r, "run_id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "run not found")
		return nil, false
	}
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "run not found")
		return nil, false
	}
	if sess.UserID() != id.UserID {
		writeError(w, http.StatusNotFound, "not_found", "run not found")
		return nil, false
	}
	return sess, true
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

// openRun starts a new run session for the workspace/chat/team in the body.
// The auth middleware has already read and restored the body and validated
// workspace_id and chat_id.
func (a *api) openRun(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}

	var req struct {
		WorkspaceID string `json:"workspace_id"`
		ChatID      string `json:"chat_id"`
		TeamID      string `json:"team_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if req.TeamID == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "team_id is required")
		return
	}

	sess, err := a.mgr.Open(r.Context(), id.UserID, req.WorkspaceID, req.ChatID, req.TeamID)
	if err != nil {
		if errors.Is(err, run.ErrTeamMismatch) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "team_id does not match the chat team")
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "run not found")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"run_id": sess.RunID()})
}

// restoreRun starts a session from a client-held orchestrator context,
// resuming the chat/team history without re-running the source. The auth
// middleware has already read and restored the body.
func (a *api) restoreRun(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}

	var req struct {
		WorkspaceID         string                        `json:"workspace_id"`
		ChatID              string                        `json:"chat_id"`
		TeamID              string                        `json:"team_id"`
		OrchestratorContext []run.OrchestratorContextItem `json:"orchestrator_context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if req.TeamID == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "team_id is required")
		return
	}

	sess, err := a.mgr.Restore(r.Context(), id.UserID, req.WorkspaceID, req.ChatID, req.TeamID, req.OrchestratorContext)
	if err != nil {
		switch {
		case errors.Is(err, run.ErrInvalidContext):
			msg, ok := run.ValidationMessage(err)
			writeError(w, http.StatusUnprocessableEntity, "validation_error", msgOr(msg, ok, "invalid orchestrator context"))
		case errors.Is(err, run.ErrTeamMismatch):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "team_id does not match the chat team")
		default:
			writeError(w, http.StatusNotFound, "not_found", "run not found")
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"run_id": sess.RunID()})
}

// forkRun branches a new session from a live run (run_id source) or from
// client-held orchestrator context (context source). The auth middleware has
// already read and restored the body.
func (a *api) forkRun(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}

	var req struct {
		WorkspaceID string         `json:"workspace_id"`
		ChatID      string         `json:"chat_id"`
		Source      run.ForkSource `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}

	res, err := a.mgr.Fork(r.Context(), id.UserID, req.WorkspaceID, req.ChatID, req.Source)
	if err != nil {
		switch {
		case errors.Is(err, run.ErrInvalidForkSource):
			msg, ok := run.ValidationMessage(err)
			writeError(w, http.StatusUnprocessableEntity, "validation_error", msgOr(msg, ok, "invalid fork source"))
		case errors.Is(err, run.ErrForkSourceUnavailable):
			writeError(w, http.StatusConflict, "conflict", "fork source run is not live")
		case errors.Is(err, run.ErrEventNotFound):
			writeError(w, http.StatusNotFound, "not_found", "event not found in fork source run")
		case errors.Is(err, run.ErrWorkspaceMismatch):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "fork source workspace does not match destination workspace")
		case errors.Is(err, run.ErrRunNotFound):
			writeError(w, http.StatusNotFound, "not_found", "run not found")
		case errors.Is(err, run.ErrTeamMismatch):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "team_id does not match the chat team")
		default:
			writeError(w, http.StatusNotFound, "not_found", "run not found")
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"run_id": res.Session.RunID(), "forked_from": res.ForkedFrom})
}

// listRuns lists the live run sessions of the workspace/chat query targets.
func (a *api) listRuns(w http.ResponseWriter, r *http.Request) {
	workspaceID := r.URL.Query().Get("workspace_id")
	chatID := r.URL.Query().Get("chat_id")

	sessions := a.mgr.List(workspaceID, chatID)
	runs := make([]run.Status, 0, len(sessions))
	for _, sess := range sessions {
		runs = append(runs, sess.Status())
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"runs": runs})
}

// getRun returns the status of one run session.
func (a *api) getRun(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionByRunID(w, r, a)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(sess.Status())
}

// eventsRun serves the Agent Team Protocol SSE stream of one run session,
// replaying events with Seq greater than the after cursor.
func (a *api) eventsRun(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionByRunID(w, r, a)
	if !ok {
		return
	}
	after, ok := parseAfter(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid after cursor")
		return
	}
	sess.Stream(w, r, after)
}

// inputRun submits a user message to the run session.
func (a *api) inputRun(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionByRunID(w, r, a)
	if !ok {
		return
	}

	var req struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}

	if err := sess.Input(r.Context(), req.Message); err != nil {
		switch {
		case errors.Is(err, run.ErrInvalidMessage):
			writeError(w, http.StatusUnprocessableEntity, "validation_error", "message is required")
		case errors.Is(err, run.ErrTurnInProgress):
			writeError(w, http.StatusConflict, "conflict", "turn already in progress")
		case errors.Is(err, run.ErrRunNotFound):
			writeError(w, http.StatusNotFound, "not_found", "run not found")
		default:
			writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		}
		return
	}
	writeAccepted(w)
}

// cancelRun cancels the in-flight turn of the run session.
func (a *api) cancelRun(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionByRunID(w, r, a)
	if !ok {
		return
	}
	if err := sess.Cancel(); err != nil {
		if errors.Is(err, run.ErrNoTurnInProgress) {
			writeError(w, http.StatusConflict, "conflict", "no turn in progress")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	writeAccepted(w)
}

// closeRun closes the run session.
func (a *api) closeRun(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionByRunID(w, r, a)
	if !ok {
		return
	}
	_ = sess.Close()
	writeAccepted(w)
}

// toolOutputRun is wired in a later slice; the endpoint stays registered and
// auth-protected.
func (a *api) toolOutputRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := sessionByRunID(w, r, a); !ok {
		return
	}
	writeError(w, http.StatusConflict, "conflict", "not implemented")
}

// approvalRun is wired in a later slice; the endpoint stays registered and
// auth-protected.
func (a *api) approvalRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := sessionByRunID(w, r, a); !ok {
		return
	}
	writeError(w, http.StatusConflict, "conflict", "not implemented")
}

// steerRun emits a run.steered event for the run session.
func (a *api) steerRun(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionByRunID(w, r, a)
	if !ok {
		return
	}

	var req struct {
		Text          string `json:"text"`
		TargetAgentID string `json:"target_agent_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if req.Text == "" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "text is required")
		return
	}

	if err := sess.Steer(req.Text, req.TargetAgentID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	writeAccepted(w)
}

// capabilities advertises the Agent Team Protocol surface served by this
// gateway.
func (a *api) capabilities(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"protocol_version": 1,
		"families":         []string{"run", "turn", "agent", "approval"},
		"event_types": []string{
			"ping",
			"run.started",
			"run.closed",
			"run.expired",
			"run.failed",
			"run.steered",
			"run.turn.started",
			"run.turn.completed",
			"run.turn.cancelled",
			"agent.started",
			"agent.plan",
			"agent.text.delta",
			"agent.text.done",
			"agent.reasoning.delta",
			"agent.reasoning.done",
			"agent.delegated",
			"agent.tool.start",
			"agent.tool.delta",
			"agent.tool.complete",
			"agent.tool.request",
			"agent.tool.result",
			"agent.escalate",
			"agent.escalation.result",
			"agent.artifact",
			"agent.context.compacting",
			"agent.context.compacted",
			"agent.done",
			"agent.failed",
			"approval.request",
			"approval.response",
			"approval.expire",
		},
		"tool_kinds": []string{"server", "client", "knowledge", "code"},
		"features":   []string{"replay", "client_tools", "approval", "steer", "ping", "background_delegation", "restore", "fork"},
	})
}
