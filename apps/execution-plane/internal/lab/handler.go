package lab

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/msg"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
	"github.com/go-chi/chi/v5"
)

const (
	// apiPrefix is the deliberate, non-public prefix of the lab spike API. It is
	// isolated from the production /api/v1 gateway so the spike can never be
	// mistaken for the product surface.
	apiPrefix = "/lab/v1"
	// maxBodyBytes bounds every request body so a single request can never exhaust
	// memory.
	maxBodyBytes = 1 << 20 // 1 MiB
)

// View structs mirror the live harness contract (harness_live_test.go) exactly.

type sessionResp struct {
	ID          string        `json:"id"`
	WorkspaceID string        `json:"workspace_id"`
	ChatID      string        `json:"chat_id"`
	Status      string        `json:"status"`
	CreatedAt   string        `json:"created_at"`
	Messages    []messageResp `json:"messages"`
	Tasks       []string      `json:"tasks"`
}

type messageResp struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	Synthetic bool   `json:"synthetic"`
	CreatedAt string `json:"created_at"`
	CallIndex *int   `json:"call_index,omitempty"`
}

type contextUpdateResp struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	At      string `json:"at"`
}

type taskResp struct {
	ID                       string              `json:"id"`
	SessionID                string              `json:"session_id"`
	ParentID                 string              `json:"parent_id"`
	SubagentType             string              `json:"subagent_type"`
	Mode                     string              `json:"mode"`
	Background               bool                `json:"background"`
	State                    string              `json:"state"`
	CreatedAt                string              `json:"created_at"`
	StartedAt                string              `json:"started_at"`
	FinishedAt               string              `json:"finished_at"`
	FinalOutputPreview       string              `json:"final_output_preview"`
	PID                      int                 `json:"pid"`
	ProviderCalls            int                 `json:"provider_calls"`
	ProviderPromptTokens     int                 `json:"provider_prompt_tokens"`
	ProviderCompletionTokens int                 `json:"provider_completion_tokens"`
	ProviderTotalTokens      int                 `json:"provider_total_tokens"`
	ProviderReasoningTokens  int                 `json:"provider_reasoning_tokens"`
	CostUSD                  float64             `json:"cost_usd"`
	ContextUpdates           []contextUpdateResp `json:"context_updates"`
}

type eventResp struct {
	ID        int64           `json:"id"`
	SessionID string          `json:"session_id"`
	Type      string          `json:"type"`
	TaskID    string          `json:"task_id"`
	CreatedAt string          `json:"created_at"`
	Payload   json.RawMessage `json:"payload"`
}

type eventsResp struct {
	SessionID string      `json:"session_id"`
	After     int64       `json:"after"`
	Events    []eventResp `json:"events"`
}

// buildRouter constructs the lab HTTP router.
func (l *Lab) buildRouter() http.Handler {
	r := chi.NewRouter()
	r.Use(l.requestCount)

	r.Get("/health", l.handleHealth)

	r.Route(apiPrefix, func(r chi.Router) {
		r.Post("/sessions", l.handleCreateSession)
		r.Get("/sessions/{sessionID}", l.handleGetSession)
		r.Delete("/sessions/{sessionID}", l.handleDeleteSession)
		r.Post("/sessions/{sessionID}/messages", l.handlePostMessage)
		r.Get("/sessions/{sessionID}/events", l.handleGetEvents)
		r.Get("/tasks/{taskID}", l.handleGetTask)
		r.Delete("/tasks/{taskID}", l.handleDeleteTask)
		r.Get("/metrics", l.handleMetrics)
	})
	return r
}

// requestCount increments the outer request counter per incoming request.
func (l *Lab) requestCount(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.metrics.RequestAttempted()
		next.ServeHTTP(w, r)
	})
}

// readBody reads and bounds a request body.
func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "unable to read request body")
		return nil, false
	}
	return data, true
}

func (l *Lab) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
}

// createSessionBody is the POST /sessions payload.
type createSessionBody struct {
	WorkspaceID string `json:"workspace_id"`
	ChatID      string `json:"chat_id"`
}

func (l *Lab) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	data, ok := readBody(w, r)
	if !ok {
		return
	}
	var b createSessionBody
	if err := json.Unmarshal(data, &b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON: "+l.sanitizeError(err))
		return
	}
	id := b.ChatID
	if id == "" {
		writeError(w, http.StatusBadRequest, "invalid_session", "chat_id is required")
		return
	}
	if !validSessionID.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid_session", "session id has an invalid shape")
		return
	}
	if err := l.store.CreateSessionWithMeta(r.Context(), id, b.WorkspaceID, b.ChatID); err != nil {
		writeError(w, http.StatusConflict, "session_conflict", "session already exists or could not be created")
		return
	}

	// Construct the bounded actor BEFORE any tracked admission, so a rejection
	// below never exposes the session to the registry or launches an actor.
	sess, err := l.newSession(id)
	if err != nil {
		// The durable row was created above but the actor could not be built: roll
		// it back. A rollback failure must NOT be silently ignored — the orphan
		// durable row would otherwise masquerade as a live session — so surface it
		// as a sanitized 500.
		if rerr := l.store.DeleteSession(r.Context(), id); rerr != nil {
			writeError(w, http.StatusInternalServerError, "store_error", "unable to roll back session creation: "+l.sanitizeError(rerr))
			return
		}
		writeError(w, http.StatusInternalServerError, "session_error", "unable to start session actor")
		return
	}

	// Claim the tracked-goroutine slot atomically BEFORE registry exposure. If
	// Close is already underway, startTracked returns false and the session
	// creation racing shutdown is rejected safely instead of popping a
	// WaitGroup.Add after Close starts waiting; because the session was never put
	// in the registry and its actor never launched, there is no actor/registry
	// exposure to clean up — only its derived context and the durable row.
	if !l.startTracked() {
		// Release the session's derived context (no actor was launched, so there is
		// nothing else to stop) and roll back the durable session row created above.
		sess.cancel()
		// A rollback failure must NOT be silently ignored: the orphan durable row
		// would otherwise leak and masquerade as a live session. Surface it as a
		// sanitized 500 so the client can retry/clean up, never a 503 that implies
		// the creation simply did not happen.
		if err := l.store.DeleteSession(r.Context(), id); err != nil {
			writeError(w, http.StatusInternalServerError, "store_error", "unable to roll back session creation: "+l.sanitizeError(err))
			return
		}
		writeError(w, http.StatusServiceUnavailable, "shutting_down", "lab is shutting down; session not created")
		return
	}

	// Only after tracked admission succeeds is the session exposed: register it,
	// then increment SessionActive BEFORE the actor goroutine launches so the gauge
	// can never observe a transient negative/zero count when a short-lived actor's
	// deferred SessionClosed runs before this increment (which would otherwise
	// strand a phantom active session). The rejection paths above never reach this
	// line, so they stay gauge-neutral and registry-neutral.
	l.putSession(id, sess)
	l.metrics.SessionActive()

	// Record startup evidence before launching the actor. The tracked slot claimed
	// above keeps Close waiting while these bounded writes finish; launching first
	// would let an already-cancelled actor exit and release the final tracked slot,
	// allowing Close to close SQLite while this handler is still writing startup
	// evidence.
	l.appendEvent(id, "", "session.started", "")
	_ = l.recordSample(r.Context(), id, "")
	go sess.runActor()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "workspace_id": b.WorkspaceID, "chat_id": b.ChatID, "status": sessionActive})
}

// newSession constructs a bounded actor for a session.
func (l *Lab) newSession(id string) (*session, error) {
	sctx, cancel := context.WithCancel(l.ctx)
	return &session{
		lab:    l,
		id:     id,
		ctx:    sctx,
		cancel: cancel,
		queue:  make(chan work, queueCapacity(l)),
	}, nil
}

func queueCapacity(l *Lab) int {
	if l.cfg.MaxPendingEventsPerSession <= 0 {
		return 1
	}
	return l.cfg.MaxPendingEventsPerSession
}

func (l *Lab) putSession(id string, s *session) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sessions[id] = s
}

func (l *Lab) getSessionObj(id string) (*session, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s, ok := l.sessions[id]
	return s, ok
}

func (l *Lab) dropSession(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.sessions, id)
}

func (l *Lab) handleGetSession(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	if !validSessionID.MatchString(sessionID) {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	meta, err := l.store.SessionMeta(r.Context(), sessionID)
	if err != nil {
		// Keep 404 semantics for the genuinely-missing main row, but surface any
		// unexpected store failure as a sanitized 500 rather than an incomplete view.
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "session not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "store_error", "unable to read session: "+l.sanitizeError(err))
		return
	}
	sv := sessionResp{
		ID:          meta.ID,
		WorkspaceID: meta.WorkspaceID,
		ChatID:      meta.ChatID,
		Status:      meta.Status,
		CreatedAt:   formatTime(meta.CreatedAt),
	}
	msgs, err := l.store.ListMessages(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", "unable to read messages: "+l.sanitizeError(err))
		return
	}
	for _, m := range msgs {
		sv.Messages = append(sv.Messages, messageResp{
			Role: m.Role, Content: m.Content, Synthetic: m.Synthetic,
			CreatedAt: formatTime(m.CreatedAt), CallIndex: m.CallIndex,
		})
	}
	tids, err := l.store.TasksBySession(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", "unable to read tasks: "+l.sanitizeError(err))
		return
	}
	sv.Tasks = tids
	if sv.Tasks == nil {
		sv.Tasks = []string{}
	}
	if sv.Messages == nil {
		sv.Messages = []messageResp{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(sv)
}

func (l *Lab) handlePostMessage(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	if !validSessionID.MatchString(sessionID) {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	ok, err := l.store.SessionExists(r.Context(), sessionID)
	if err != nil {
		// A genuine store failure is a sanitized 500, distinct from a missing
		// session (404): post-message must not silently mask a store error.
		writeError(w, http.StatusInternalServerError, "store_error", "unable to check session: "+l.sanitizeError(err))
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	sess, exists := l.getSessionObj(sessionID)
	if !exists {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	data, ok := readBody(w, r)
	if !ok {
		return
	}
	var b struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(data, &b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON: "+l.sanitizeError(err))
		return
	}
	if b.Content == "" {
		writeError(w, http.StatusBadRequest, "invalid_message", "content is required")
		return
	}
	// Linearize the enqueue against session deletion/cancellation: a POST that
	// observes the session being deleted (or already cancelled via ctx) must never
	// enqueue and return 200. The shared RW lock gives POST (read) a well-defined
	// order against DELETE (exclusive), and the atomic deleting marker is checked
	// both before and after acquiring the read lock so the race is deterministic.
	// Backpressure stays bounded: a full queue is refused (429) instead of wedging
	// the handler on a full channel.
	if sess.deleting.Load() {
		writeError(w, http.StatusConflict, "deleted", "session is being deleted")
		return
	}
	sess.lifecycleMu.RLock()
	if sess.deleting.Load() {
		sess.lifecycleMu.RUnlock()
		writeError(w, http.StatusConflict, "deleted", "session is being deleted")
		return
	}
	// Refuse deterministically once the session is already cancelled (e.g. a
	// shutdown cancellation that never set the deleting marker): never enqueue and
	// return 200 on a session that is no longer accepting work.
	if sess.ctx.Err() != nil {
		sess.lifecycleMu.RUnlock()
		writeError(w, http.StatusConflict, "deleted", "session is not accepting messages")
		return
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case sess.queue <- work{kind: workUser, content: b.Content}:
		sess.lifecycleMu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "queued"})
		return
	case <-sess.ctx.Done():
		// Root-Lab (or session) cancellation linearizes with this enqueue: never
		// return 200 on a session whose context ended while waiting for the bounded
		// queue, so a cancelled session cannot accept a message.
		sess.lifecycleMu.RUnlock()
		writeError(w, http.StatusConflict, "deleted", "session is not accepting messages")
		return
	case <-timer.C:
		sess.lifecycleMu.RUnlock()
		writeError(w, http.StatusTooManyRequests, "backpressure", "session queue full; retry later")
		return
	case <-r.Context().Done():
		sess.lifecycleMu.RUnlock()
		writeError(w, http.StatusRequestTimeout, "session_timeout", "session not accepting messages")
		return
	}
}

func (l *Lab) handleGetEvents(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	if !validSessionID.MatchString(sessionID) {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	after := int64(0)
	if v := r.URL.Query().Get("after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_after", "after must be an integer")
			return
		}
		after = n
	}
	evs, err := l.store.Events(r.Context(), sessionID, after)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", "unable to read events")
		return
	}
	resp := eventsResp{SessionID: sessionID, After: after}
	resp.Events = make([]eventResp, 0, len(evs))
	for _, e := range evs {
		resp.Events = append(resp.Events, eventResp{
			ID: e.ID, SessionID: e.SessionID, Type: e.Type, TaskID: e.TaskID,
			CreatedAt: formatTime(e.CreatedAt), Payload: normalizePayload(e.Payload),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (l *Lab) handleGetTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskID")
	if !validTaskID.MatchString(taskID) {
		writeError(w, http.StatusNotFound, "not_found", "task not found")
		return
	}
	tk, err := l.store.GetTask(r.Context(), taskID)
	if err != nil {
		// Keep 404 semantics for the missing main row, but surface any unexpected
		// store failure as a sanitized 500 rather than an incomplete task view.
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "task not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "store_error", "unable to read task: "+l.sanitizeError(err))
		return
	}
	tv := taskResp{
		ID: tk.ID, SessionID: tk.SessionID, ParentID: tk.ParentTaskID,
		SubagentType: tk.SubagentType, Background: tk.Background, State: string(tk.State),
		CreatedAt:          formatTime(tk.CreatedAt),
		FinalOutputPreview: boundedPreview(msg.Redact(msg.SanitizeDiagnostic(tk.Result), l.cfg.OpenRouterAPIKey)),
		PID:                tk.PID,
		Mode:               "subagent",
	}
	if tk.StartedAt != nil {
		tv.StartedAt = formatTime(*tk.StartedAt)
	}
	if tk.FinishedAt != nil {
		tv.FinishedAt = formatTime(*tk.FinishedAt)
	}
	calls, err := l.store.TaskProviderCalls(r.Context(), taskID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", "unable to read provider calls: "+l.sanitizeError(err))
		return
	}
	tv.ProviderCalls = len(calls)
	for _, c := range calls {
		// Aggregate the child's real provider usage and cost from its persisted
		// provider_calls rows, alongside the call count.
		tv.CostUSD += c.CostUSD
		tv.ProviderPromptTokens += c.Usage.PromptTokens
		tv.ProviderCompletionTokens += c.Usage.CompletionTokens
		tv.ProviderTotalTokens += c.Usage.TotalTokens
		tv.ProviderReasoningTokens += c.Usage.ReasoningTokens
	}
	ups, err := l.store.ListContextUpdates(r.Context(), taskID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", "unable to read context updates: "+l.sanitizeError(err))
		return
	}
	tv.ContextUpdates = []contextUpdateResp{}
	for _, u := range ups {
		tv.ContextUpdates = append(tv.ContextUpdates, contextUpdateResp{
			ID: u.ID, Content: u.Content, At: formatTime(u.CreatedAt),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(tv)
}

func (l *Lab) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "taskID")
	if !validTaskID.MatchString(taskID) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Task-level cancellation: cancels only this task, never siblings/session.
	if l.cancelTask(taskID) {
		// If the task is a queued (not yet running) background job, remove it from
		// the scheduler queue immediately so it reaches terminal without waiting for
		// the currently-running predecessor or ever starting a provider call.
		l.bg.cancelQueued(taskID)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (l *Lab) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	if !validSessionID.MatchString(sessionID) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	sess, ok := l.getSessionObj(sessionID)
	if !ok {
		// Already absent from the registry: still run the durable delete
		// (idempotent), but a store failure is a sanitized 500, never a false 204.
		if err := l.store.DeleteSession(r.Context(), sessionID); err != nil {
			writeError(w, http.StatusInternalServerError, "store_error", "unable to delete session: "+l.sanitizeError(err))
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Fast-path: a delete is already in progress (marker set). Report non-success
	// WITHOUT waiting on the exclusive lock the in-progress delete holds, so a
	// duplicate DELETE is never blocked behind a slow/long in-flight deletion.
	if sess.deleting.Load() {
		writeError(w, http.StatusConflict, "delete_in_progress", "session deletion already in progress")
		return
	}
	// Exclusive access: while DELETE holds the write lock no POST/synthetic enqueue
	// can commit, so durable deletion and actor cancellation form one atomic order.
	sess.lifecycleMu.Lock()
	if sess.deleting.Load() {
		// Two DELETEs started near-simultaneously; the first won the lock and set the
		// marker. Report non-success while the duplicate is still incomplete.
		sess.lifecycleMu.Unlock()
		writeError(w, http.StatusConflict, "delete_in_progress", "session deletion already in progress")
		return
	}
	sess.deleting.Store(true)
	err := l.store.DeleteSession(r.Context(), sessionID)
	if err != nil {
		// Durable deletion failed: keep the session registered and accepting. Clear
		// the deleting marker and release the lock so a retry or a new POST proceeds
		// normally. Never report 204 on a store failure.
		sess.deleting.Store(false)
		sess.lifecycleMu.Unlock()
		writeError(w, http.StatusInternalServerError, "store_error", "unable to delete session: "+l.sanitizeError(err))
		return
	}
	sess.lifecycleMu.Unlock()
	// Only on durable success cancel the actor (propagating to children) and drop
	// the session from the registry.
	sess.doCancel()
	l.dropSession(sessionID)
	w.WriteHeader(http.StatusNoContent)
}

func (l *Lab) handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(l.metrics.Snapshot())
}

// normalizePayload converts a persisted event payload into a valid JSON value for
// the events endpoint. Empty or malformed payloads become JSON "null" so the HTTP
// body is always valid JSON and never breaks the consumer.
func normalizePayload(p string) json.RawMessage {
	if p == "" || !json.Valid([]byte(p)) {
		return json.RawMessage("null")
	}
	return json.RawMessage(p)
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// finalOutputPreviewLimit bounds the FinalOutputPreview exposed by the task HTTP
// view so a huge task result can never be echoed verbatim into an unbounded
// client response. Typical short marker outputs pass through intact.
const finalOutputPreviewLimit = 400

// boundedPreviewMarker separates the preserved head and tail of a truncated
// task result preview.
const boundedPreviewMarker = "…[truncated]…"

// boundedPreview returns a bounded, middle-truncated rendering of a task result
// that keeps BOTH the head (leading summary) and the tail (e.g. a trailing
// marker like S5_DONE / SCENARIO_SEVEN_END) visible, so typical marker outputs
// remain identifiable in the HTTP preview. Inputs at or under the limit are
// returned unchanged. The cut boundaries are always aligned to UTF-8 rune
// boundaries (never splitting a multi-byte character), and the total output stays
// within finalOutputPreviewLimit bytes.
func boundedPreview(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= finalOutputPreviewLimit {
		return s
	}
	// Reserve room for the marker so the total stays bounded; split the remaining
	// byte budget evenly between the preserved head and tail.
	half := (finalOutputPreviewLimit - len(boundedPreviewMarker)) / 2
	if half < 1 {
		half = 1
	}
	return truncateBytes(s, half) + boundedPreviewMarker + tailBytes(s, half)
}

// truncateBytes returns the longest prefix of s whose byte length is <= maxBytes
// and ends on a UTF-8 rune boundary.
func truncateBytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	// Walk back from the cut to the start byte of the rune that would otherwise
	// be split, so the head never contains a partial multi-byte rune.
	i := maxBytes
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

// tailBytes returns the longest suffix of s whose byte length is <= maxBytes and
// begins on a UTF-8 rune boundary.
func tailBytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	// Walk forward from the tail cut to the start byte of the next complete rune,
	// so the tail never begins with a partial multi-byte rune.
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}
