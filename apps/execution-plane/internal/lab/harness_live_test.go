//go:build live

// Package lab — live acceptance suite for the subagent lab (TDD RED).
//
// This suite is NOT the fake/scripted unit tests: it drives a real HTTP server
// backed by a real on-disk SQLite database and real OpenRouter calls against
// deepseek/deepseek-v4-flash-0731. It fails loudly (never skips) when
// OPENROUTER_API_KEY is missing, so a run without the key can never be
// mistaken for a verified lab. See docs/envai-aaas-subagent-lab.md.
package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/lab/metrics"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/lab/msg"
)

const (
	liveModel = config.DefaultOpenRouterModel

	evSessionStarted     = "session.started"
	evSessionCompleted   = "session.completed"
	evTaskQueued         = "task.queued"
	evTaskStarted        = "task.started"
	evProviderStarted    = "task.provider_started"
	evProviderFinished   = "task.provider_finished"
	evTaskCompleted      = "task.completed"
	evTaskFailed         = "task.failed"
	evTaskCancelled      = "task.cancelled"
	evTaskRejected       = "task.rejected"
	evBackgroundComplete = "background_task.completed"
	evBackgroundFailed   = "background_task.failed"
	evBackgroundCancel   = "background_task.cancelled"
)

// sharedBudget is a single cross-suite hard cap on total provider requests and
// cost. Every scenario accounts into it; the suite stops the moment a cap is
// exceeded so no scenario is ever silently multiplied.
var sharedBudget = &liveBudget{maxRequest: 40, maxCostUSD: 0.05}

type liveBudget struct {
	mu         sync.Mutex
	maxRequest int
	maxCostUSD float64
	requests   int
	costUSD    float64
	breached   bool
}

func (b *liveBudget) initFromEnv() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.maxRequest = envInt("LAB_LIVE_MAX_REQUESTS", b.maxRequest)
	b.maxCostUSD = envFloat("LAB_LIVE_MAX_COST_USD", b.maxCostUSD)
}

func (b *liveBudget) checkNotBreached(t *testing.T) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.breached {
		t.Fatal("live budget already exceeded; remaining scenarios not executed. Suite NOT VERIFIED.")
	}
}

// remaining returns the unused request and cost capacity left for the whole run.
func (b *liveBudget) remaining() (int, float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	leftReq := b.maxRequest - b.requests
	leftCost := b.maxCostUSD - b.costUSD
	if leftReq < 0 {
		leftReq = 0
	}
	if leftCost < 0 {
		leftCost = 0
	}
	return leftReq, leftCost
}

func (b *liveBudget) account(t *testing.T, req int, cost float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requests += req
	b.costUSD += cost
	over := b.requests > b.maxRequest || (b.maxCostUSD >= 0 && b.costUSD > b.maxCostUSD)
	if over {
		b.breached = true
	}
	if b.breached {
		t.Errorf("live budget exceeded: requests=%d/%d cost=$%.5f/$%.5f", b.requests, b.maxRequest, b.costUSD, b.maxCostUSD)
	}
}

type harness struct {
	t        *testing.T
	l        *Lab
	srv      *httptest.Server
	cfg      config.Config
	base     string
	mu       sync.Mutex
	sessions []string
	baseline metrics.Snapshot
}

func envInt(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func envFloat(key string, def float64) float64 {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

// startLive boots a real lab (HTTP server + on-disk SQLite) on the exact
// required model. It fails the test immediately if the API key is missing.
func startLive(t *testing.T, mutate func(*config.Config)) *harness {
	t.Helper()
	sharedBudget.checkNotBreached(t)
	if sharedBudget.maxRequest == 40 && os.Getenv("LAB_LIVE_MAX_REQUESTS") != "" {
		sharedBudget.initFromEnv()
	}
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		t.Fatal("OPENROUTER_API_KEY is missing: live lab suite is not executable / NOT VERIFIED")
	}

	cfg := config.Default()
	cfg.OpenRouterAPIKey = key
	cfg.OpenRouterModel = config.DefaultOpenRouterModel // force exact model
	cfg.OpenRouterBaseURL = config.DefaultOpenRouterBaseURL
	cfg.DatabasePath = filepath.Join(t.TempDir(), "lab.db") // real on-disk SQLite
	cfg.Temperature = 0
	// Budget enforcement must consider the REMAINING cross-suite capacity, not the
	// full cap: each Lab gets only what is left and must stop before the next
	// provider call that would exceed it (never only accounted at cleanup).
	remReq, remCost := sharedBudget.remaining()
	if remReq <= 0 || remCost <= 0 {
		t.Fatalf("live budget has no remaining capacity (requests left=%d cost left=$%.5f); suite NOT VERIFIED", remReq, remCost)
	}
	cfg.LiveMaxRequests = remReq
	cfg.LiveMaxCostUSD = remCost
	if mutate != nil {
		mutate(&cfg)
		if cfg.LiveMaxRequests > remReq || (remCost >= 0 && cfg.LiveMaxCostUSD > remCost) {
			t.Fatalf("mutate raised the Lab budget above the remaining shared capacity (req=%d>%d cost=$%.5f>$%.5f)",
				cfg.LiveMaxRequests, remReq, cfg.LiveMaxCostUSD, remCost)
		}
	}
	if cfg.OpenRouterModel != config.DefaultOpenRouterModel {
		t.Fatalf("live suite must force %q, got %q", config.DefaultOpenRouterModel, cfg.OpenRouterModel)
	}

	l, err := New(cfg)
	if err != nil {
		t.Fatalf("lab.New: %v", err)
	}
	srv := httptest.NewServer(l.Handler())
	h := &harness{t: t, l: l, srv: srv, cfg: cfg, base: srv.URL}
	h.baseline = h.metrics()

	t.Cleanup(func() {
		final := h.metrics()
		usedReq := final.ProviderCallsTotal - h.baseline.ProviderCallsTotal
		usedCost := final.TotalCostUSD - h.baseline.TotalCostUSD
		// The Lab was handed exactly the remaining budget: it must never exceed it
		// (claimed previously that enforcement happens before the next provider call).
		if usedReq > cfg.LiveMaxRequests {
			t.Errorf("scenario used %d provider calls > assigned remaining budget %d; budget was NOT enforced before the call",
				usedReq, cfg.LiveMaxRequests)
		}
		if usedCost > cfg.LiveMaxCostUSD {
			t.Errorf("scenario used cost $%.5f > assigned remaining budget $%.5f; budget was NOT enforced before the call",
				usedCost, cfg.LiveMaxCostUSD)
		}
		sharedBudget.account(t, usedReq, usedCost)
		if t.Failed() {
			h.dumpTranscript()
		}
		srv.Close()
		_ = l.Close()
	})
	return h
}

// --- HTTP client plumbing ---------------------------------------------------

func (h *harness) do(method, path string, body any, wantStatus int) []byte {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("marshal body: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, h.base+path, rdr)
	if err != nil {
		h.t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		h.t.Fatalf("request %s %s = %d (want %d) body: %s", method, path, resp.StatusCode, wantStatus, sanitize(string(data)))
	}
	return data
}

// --- session / task view types (intended HTTP contract) --------------------

type sessionView struct {
	ID          string        `json:"id"`
	WorkspaceID string        `json:"workspace_id"`
	ChatID      string        `json:"chat_id"`
	Status      string        `json:"status"`
	CreatedAt   string        `json:"created_at"`
	Messages    []messageView `json:"messages"`
	Tasks       []string      `json:"tasks"`
}

type messageView struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	Synthetic bool   `json:"synthetic"`
	CreatedAt string `json:"created_at"`
	CallIndex *int   `json:"call_index,omitempty"`
}

type taskView struct {
	ID                 string  `json:"id"`
	SessionID          string  `json:"session_id"`
	ParentID           string  `json:"parent_id"`
	SubagentType       string  `json:"subagent_type"`
	Mode               string  `json:"mode"`
	Background         bool    `json:"background"`
	State              string  `json:"state"`
	CreatedAt          string  `json:"created_at"`
	StartedAt          string  `json:"started_at"`
	FinishedAt         string  `json:"finished_at"`
	FinalOutputPreview string  `json:"final_output_preview"`
	PID                int     `json:"pid"`
	ProviderCalls      int     `json:"provider_calls"`
	CostUSD            float64 `json:"cost_usd"`
	ContextUpdates     []struct {
		ID      string `json:"id"`
		Content string `json:"content"`
		At      string `json:"at"`
	} `json:"context_updates"`
}

type eventView struct {
	ID        int64           `json:"id"`
	SessionID string          `json:"session_id"`
	Type      string          `json:"type"`
	TaskID    string          `json:"task_id"`
	CreatedAt string          `json:"created_at"`
	Payload   json.RawMessage `json:"payload"`
}

type eventsResponse struct {
	SessionID string      `json:"session_id"`
	After     int64       `json:"after"`
	Events    []eventView `json:"events"`
}

// --- intended API helpers ---------------------------------------------------

func (h *harness) createSession(t *testing.T, chatID string) string {
	t.Helper()
	data := h.do("POST", "/lab/v1/sessions", map[string]string{
		"workspace_id": "wsp_lab_live",
		"chat_id":      chatID,
	}, 201)
	var sv struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &sv); err != nil {
		t.Fatalf("decode session create: %v (%s)", err, sanitize(string(data)))
	}
	if sv.ID == "" {
		t.Fatalf("empty session id from %s", sanitize(string(data)))
	}
	h.mu.Lock()
	h.sessions = append(h.sessions, sv.ID)
	h.mu.Unlock()
	return sv.ID
}

func (h *harness) postMessage(t *testing.T, sessionID, content string) {
	t.Helper()
	h.do("POST", "/lab/v1/sessions/"+sessionID+"/messages", map[string]string{"content": content}, 200)
}

func (h *harness) getSession(t *testing.T, sessionID string) sessionView {
	t.Helper()
	data := h.do("GET", "/lab/v1/sessions/"+sessionID, nil, 200)
	var sv sessionView
	if err := json.Unmarshal(data, &sv); err != nil {
		t.Fatalf("decode session: %v (%s)", err, sanitize(string(data)))
	}
	return sv
}

func (h *harness) events(t *testing.T, sessionID string, after int64) eventsResponse {
	t.Helper()
	data := h.do("GET", "/lab/v1/sessions/"+sessionID+"/events?after="+strconv.FormatInt(after, 10), nil, 200)
	var er eventsResponse
	if err := json.Unmarshal(data, &er); err != nil {
		t.Fatalf("decode events: %v (%s)", err, sanitize(string(data)))
	}
	return er
}

func (h *harness) getTask(t *testing.T, taskID string) taskView {
	t.Helper()
	data := h.do("GET", "/lab/v1/tasks/"+taskID, nil, 200)
	var tv taskView
	if err := json.Unmarshal(data, &tv); err != nil {
		t.Fatalf("decode task: %v (%s)", err, sanitize(string(data)))
	}
	return tv
}

func (h *harness) deleteTask(t *testing.T, taskID string) {
	t.Helper()
	h.do("DELETE", "/lab/v1/tasks/"+taskID, nil, 204)
}

func (h *harness) deleteSession(t *testing.T, sessionID string) {
	t.Helper()
	h.do("DELETE", "/lab/v1/sessions/"+sessionID, nil, 204)
}

func (h *harness) metrics() metrics.Snapshot {
	h.t.Helper()
	data := h.do("GET", "/lab/v1/metrics", nil, 200)
	var m metrics.Snapshot
	if err := json.Unmarshal(data, &m); err != nil {
		h.t.Fatalf("decode metrics: %v (%s)", err, sanitize(string(data)))
	}
	return m
}

// trySession returns the session view and ok=false when the session is gone (GET
// 404) WITHOUT failing the test. Diagnostics use it so a deleted session can never
// mask the primary assertion via a secondary fatal on a 404 session GET.
func (h *harness) trySession(sessionID string) (sessionView, bool) {
	h.t.Helper()
	resp, err := http.Get(h.base + "/lab/v1/sessions/" + sessionID)
	if err != nil {
		return sessionView{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return sessionView{}, false
	}
	data, _ := io.ReadAll(resp.Body)
	var sv sessionView
	if err := json.Unmarshal(data, &sv); err != nil {
		return sessionView{}, false
	}
	return sv, true
}

// tryEvents returns the retained audit events for a session and ok=false when they
// cannot be read, without failing the test. Audit events survive session deletion,
// so diagnostics query them directly instead of fatalizing on a session GET 404.
func (h *harness) tryEvents(sessionID string) ([]eventView, bool) {
	h.t.Helper()
	resp, err := http.Get(h.base + "/lab/v1/sessions/" + sessionID + "/events?after=0")
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	data, _ := io.ReadAll(resp.Body)
	var er eventsResponse
	if err := json.Unmarshal(data, &er); err != nil {
		return nil, false
	}
	return er.Events, true
}

// --- polling / assertions ----------------------------------------------------

// waitForStatus polls until the session reaches the wanted terminal status.
func (h *harness) waitForStatus(t *testing.T, sessionID, status string, timeout time.Duration) sessionView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sv := h.getSession(t, sessionID)
		if sv.Status == status {
			return sv
		}
		time.Sleep(500 * time.Millisecond)
	}
	sv := h.getSession(t, sessionID)
	t.Fatalf("session %s did not reach status %q within %s (current=%q); transcript follows:\n%s",
		sessionID, status, timeout, sv.Status, h.transcript(sessionID))
	return sv
}

// waitForFinalMarker waits for a completed session whose NON-USER, non-synthetic
// messages contain marker, so a marker quoted in the user prompt or a synthetic
// injection can never satisfy it (false-positive marker elimination).
func (h *harness) waitForFinalMarker(t *testing.T, sessionID, marker string, timeout time.Duration) sessionView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sv := h.getSession(t, sessionID)
		if sv.Status == "completed" && sessionContains(sv, marker) {
			return sv
		}
		time.Sleep(500 * time.Millisecond)
	}
	sv := h.getSession(t, sessionID)
	t.Fatalf("session %s never produced marker %q; transcript follows:\n%s", sessionID, marker, h.transcript(sessionID))
	return sv
}

// waitForMessageContaining returns the first non-synthetic assistant/user message
// that contains the substring, without requiring the session to have completed.
func (h *harness) waitForMessageContaining(t *testing.T, sessionID, sub string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sv := h.getSession(t, sessionID)
		if sessionContains(sv, sub) {
			return
		}
		time.Sleep(400 * time.Millisecond)
	}
	t.Fatalf("session %s never produced message containing %q; transcript follows:\n%s", sessionID, sub, h.transcript(sessionID))
}

// waitForTaskState polls a task until its State is one of the wanted set.
func (h *harness) waitForTaskState(t *testing.T, taskID string, wanted map[string]bool, timeout time.Duration) taskView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tv := h.getTask(t, taskID)
		if wanted[tv.State] {
			return tv
		}
		time.Sleep(400 * time.Millisecond)
	}
	tv := h.getTask(t, taskID)
	t.Fatalf("task %s never reached %v within %s (current=%s)", taskID, keysOf(wanted), timeout, tv.State)
	return tv
}

// waitForEventType waits for an event of any of the wanted types.
func (h *harness) waitForEventType(t *testing.T, sessionID string, wanted map[string]bool, timeout time.Duration) eventView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last int64
	for time.Now().Before(deadline) {
		er := h.events(t, sessionID, last)
		if len(er.Events) > 0 {
			last = er.Events[len(er.Events)-1].ID
		}
		for _, e := range er.Events {
			if wanted[e.Type] {
				return e
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("session %s never produced event %v; transcript follows:\n%s", sessionID, keysOf(wanted), h.transcript(sessionID))
	return eventView{}
}

// childTaskIDs returns the delegated child task ids registered on the session.
func (h *harness) childTaskIDs(t *testing.T, sessionID string) []string {
	t.Helper()
	return h.getSession(t, sessionID).Tasks
}

// requireBudgetFor fails BEFORE the next provider call when the remaining shared
// budget cannot safely cover the number of calls a scenario needs. This turns a
// late cleanup-time accounting failure into an early, honest NOT-VERIFIED stop.
func (h *harness) requireBudgetFor(t *testing.T, minCalls int) {
	t.Helper()
	remReq, remCost := sharedBudget.remaining()
	if remReq < minCalls {
		t.Fatalf("remaining request budget %d < %d needed for this scenario; refusing to run / NOT VERIFIED", remReq, minCalls)
	}
	if remCost <= 0 {
		t.Fatalf("remaining cost budget exhausted ($%.5f); refusing to run / NOT VERIFIED", remCost)
	}
}

// messageWith returns the first session message (excluding the user's own prompt)
// containing the substring. This avoids a false positive when the prompt itself
// quotes the marker.
func (h *harness) messageWith(t *testing.T, sessionID, sub string) (messageView, bool) {
	t.Helper()
	sv := h.getSession(t, sessionID)
	for _, m := range sv.Messages {
		if m.Role == "user" {
			continue
		}
		if strings.Contains(m.Content, sub) {
			return m, true
		}
	}
	return messageView{}, false
}

// waitForNonUserMessageContaining polls until a non-user (assistant/tool/system)
// non-synthetic message contains the substring — proof the runtime actually
// produced it, not the user prompt echoing it.
func (h *harness) waitForNonUserMessageContaining(t *testing.T, sessionID, sub string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sv := h.getSession(t, sessionID)
		for _, m := range sv.Messages {
			if m.Role == "user" || m.Synthetic {
				continue
			}
			if strings.Contains(m.Content, sub) {
				return
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
	t.Fatalf("session %s never produced a non-user message containing %q; transcript follows:\n%s",
		sessionID, sub, h.transcript(sessionID))
}

// finalReport returns the content of the final non-synthetic message containing
// the given marker (the orchestrator's closing report for a scenario).
func (h *harness) finalReport(t *testing.T, sessionID, marker string) string {
	t.Helper()
	sv := h.getSession(t, sessionID)
	for _, m := range sv.Messages {
		if m.Role == "user" || m.Synthetic {
			continue
		}
		if strings.Contains(m.Content, marker) {
			return m.Content
		}
	}
	t.Fatalf("no final non-user message containing marker %q; transcript:\n%s", marker, h.transcript(sessionID))
	return ""
}

// hasToolError reports whether a real (non-synthetic) message with role "tool"
// evidences the given structured error, e.g. file_exists or file_not_found. The
// structured tool-error text must come from an actual tool result, never from a
// user prompt or a synthetic injection.
func (h *harness) hasToolError(t *testing.T, sessionID, sub string) bool {
	t.Helper()
	sv := h.getSession(t, sessionID)
	for _, m := range sv.Messages {
		if m.Role != "tool" || m.Synthetic {
			continue
		}
		if strings.Contains(m.Content, sub) {
			return true
		}
	}
	return false
}

// procChildren returns the child process PIDs of the given PID by reading /proc
// (Linux best-effort). A pure-Go single-process lab forks nothing, so the child
// list of the lab process must be empty; goroutines are threads, not child OS
// processes and never appear here. Returns nil on non-Linux or unreadable /proc.
func procChildren(pid int) []int {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", pid, pid))
	if err != nil {
		return nil
	}
	fields := strings.Fields(string(data))
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		if n, err := strconv.Atoi(f); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// assertStoreFile checks an exact virtual file through the SQLite-backed store.
func (h *harness) assertStoreFile(t *testing.T, sessionID, path string, want string) {
	t.Helper()
	got, err := h.l.Store().ReadFile(context.Background(), sessionID, path)
	if err != nil {
		t.Fatalf("store file %q missing: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("store file %q = %q, want %q", path, got, want)
	}
}

// assertStoreFileAbsent verifies a virtual file was deleted.
func (h *harness) assertStoreFileAbsent(t *testing.T, sessionID, path string) {
	t.Helper()
	if _, err := h.l.Store().ReadFile(context.Background(), sessionID, path); err == nil {
		t.Fatalf("store file %q unexpectedly exists", path)
	}
}

// assertAllCallsUseModel checks every recorded provider call used the required model.
func (h *harness) assertAllCallsUseModel(t *testing.T, sessionID string) {
	t.Helper()
	calls, err := h.l.Store().ProviderCalls(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) == 0 {
		t.Fatalf("no provider calls recorded for session %s", sessionID)
	}
	for _, c := range calls {
		if c.Model != config.DefaultOpenRouterModel {
			t.Errorf("provider call used model %q, want %q", c.Model, config.DefaultOpenRouterModel)
		}
		if c.RequestedModel != config.DefaultOpenRouterModel {
			t.Errorf("provider call requested %q, want %q", c.RequestedModel, config.DefaultOpenRouterModel)
		}
	}
}

// --- diagnostics -------------------------------------------------------------

// transcript renders a best-effort diagnostic dump. It NEVER fatalizes: a deleted
// session (GET 404) is rendered as such and the retained audit events are read
// directly, so a failing assertion after DELETE session can never be masked by a
// secondary fatal attempting to GET the cancelled session.
func (h *harness) transcript(sessionID string) string {
	key := os.Getenv("OPENROUTER_API_KEY")
	sb := new(strings.Builder)
	sv, ok := h.trySession(sessionID)
	if !ok {
		fmt.Fprintf(sb, "=== session %s (deleted or unavailable) ===", sessionID)
	} else {
		fmt.Fprintf(sb, "=== session %s status=%s ===", sv.ID, sv.Status)
		for _, m := range sv.Messages {
			tag := m.Role
			if m.Synthetic {
				tag = "synthetic-system"
			}
			fmt.Fprintf(sb, "\n[%s] %s", tag, msg.SanitizeDiagnostic(msg.Redact(m.Content, key)))
		}
		for _, tid := range sv.Tasks {
			tv := h.getTask(h.t, tid)
			fmt.Fprintf(sb, "\n--- task %s state=%s calls=%d preview=%q",
				tv.ID, tv.State, tv.ProviderCalls, msg.SanitizeDiagnostic(msg.Redact(tv.FinalOutputPreview, key)))
		}
	}
	// Audit events are retained even after session deletion: query them directly so
	// diagnostics never fatalize on a session GET 404.
	if evs, ok := h.tryEvents(sessionID); ok {
		fmt.Fprintf(sb, "\n--- events (audit) ---")
		for _, e := range evs {
			fmt.Fprintf(sb, "\n#%d %s task=%s", e.ID, e.Type, e.TaskID)
		}
	} else {
		fmt.Fprintf(sb, "\n--- events (audit) unavailable ---")
	}
	m := h.metrics()
	fmt.Fprintf(sb, "\n--- metrics: calls_total=%d in_flight=%d max_conc=%d goroutines=%d queued=%d bg_queue=%d",
		m.ProviderCallsTotal, m.ProviderCallsInFlight, m.MaxObservedProviderConcurrency,
		m.GoroutinesCurrent, m.TasksQueued, m.BackgroundQueueDepth)
	return sb.String()
}

func (h *harness) dumpTranscript() {
	h.t.Helper()
	for _, sid := range h.sessions {
		h.t.Log(h.transcript(sid))
	}
}

// --- small helpers -----------------------------------------------------------

// sessionContains reports whether any non-user, non-synthetic message contains the
// substring. User and synthetic messages carry the marker in the prompt/synthetic
// wrappers and must never be accepted as proof the runtime produced the marker.
func sessionContains(sv sessionView, sub string) bool {
	for _, m := range sv.Messages {
		if m.Role == "user" || m.Synthetic {
			continue
		}
		if strings.Contains(m.Content, sub) {
			return true
		}
	}
	return false
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// sanitize redacts the api key and control chars for failure messages.
func sanitize(s string) string {
	return msg.SanitizeDiagnostic(msg.Redact(s, os.Getenv("OPENROUTER_API_KEY")))
}
