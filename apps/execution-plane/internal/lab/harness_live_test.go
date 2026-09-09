//go:build live

// Package lab — live acceptance suite for the subagent lab. The tests drive the
// implemented lab end-to-end against a real server, a real on-disk SQLite
// database and real OpenRouter calls.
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
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/metrics"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/msg"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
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
//
// The live suite runs EXACTLY SEVEN paid scenarios (1–7) under this shared
// 40-request cap; the same-process / no-child-process proof is covered by
// Scenario 2's real foreground child via assertSameProcessNoChildProcess and is
// NOT a separate paid scenario. See
// requireBudgetFor and the per-scenario honest minima for the call accounting.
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
	start    time.Time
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
	// LIVE-SUITE-ONLY timeout override (never in config.Default, so the standalone
	// lab keeps its production defaults). Give the parent turn and each delegate
	// child a full logical turn plus headroom for the single bounded transient
	// retry: with the default ParentTimeout=2m a slow final-synthesis provider call
	// could expire the whole parent-turn context before the one-shot retry could
	// run (ctx.Err()!=nil), leaving the scenario to poll until its own deadline.
	// 5m lifts that bound while ProviderTimeout (90s) still bounds each individual
	// HTTP call and all request/cost caps are untouched: the timeout permits one
	// bounded 90s retry within the turn. Scenario deadlines stay bounded
	// (4-5m) and remain the real overall stop — this only removes the spurious
	// parent-turn expiry, it never weakens an assertion.
	cfg.ParentTimeout = 5 * time.Minute
	cfg.ChildTimeout = 5 * time.Minute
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
	h := &harness{t: t, l: l, srv: srv, cfg: cfg, base: srv.URL, start: time.Now()}
	h.baseline = h.metrics()

	t.Cleanup(func() {
		final := h.metrics()
		usedReq := final.ProviderCallsTotal - h.baseline.ProviderCallsTotal
		usedCost := final.TotalCostUSD - h.baseline.TotalCostUSD
		// The Lab receives exactly the remaining budget and never exceeds it before the next provider call.
		// Enforcement happens before the next provider call.
		if usedReq > cfg.LiveMaxRequests {
			t.Errorf("scenario used %d provider calls > assigned remaining budget %d; budget was NOT enforced before the call",
				usedReq, cfg.LiveMaxRequests)
		}
		if usedCost > cfg.LiveMaxCostUSD {
			t.Errorf("scenario used cost $%.5f > assigned remaining budget $%.5f; budget was NOT enforced before the call",
				usedCost, cfg.LiveMaxCostUSD)
		}
		// Pre-close persistence-health check: any timeline event or resource sample
		// that could not be durably persisted by THIS scenario (delta over the harness
		// baseline) invalidates the evidence. Both counters are monotonic, so the
		// delta is the scenario's own loss and must be zero.
		h.assertNoPersistenceDegradation(t, final)
		// Always-on, safe live-scenario evidence: grounded in persisted/current real
		// samples BEFORE the DB is closed. Never logs keys, raw requests or .env.
		h.logScenarioEvidence(t, usedReq)
		sharedBudget.account(t, usedReq, usedCost)
		if t.Failed() {
			h.dumpTranscript()
		}
		srv.Close()
		// Never ignore a Close failure: a store that fails to close durably (or leaks)
		// must fail the scenario loudly, not pass silently.
		if err := l.Close(); err != nil {
			t.Errorf("lab.Close: %v", err)
		}
		// Re-snapshot AFTER Close so close/drain-time persistence degradation (writes
		// attempted while the store is shutting down) is caught, not just the pre-close
		// state read above.
		h.assertNoPersistenceDegradation(t, l.Metrics().Snapshot())
	})
	return h
}

// assertNoPersistenceDegradation fails the scenario when its best-effort
// persistence-degradation counters moved over the harness baseline. Both are
// monotonic counters, so a non-zero scenario delta means timeline events or
// resource samples were silently lost by the store -- which invalidates this
// scenario's evidence. It never logs keys, raw requests or .env values.
func (h *harness) assertNoPersistenceDegradation(t *testing.T, snap metrics.Snapshot) {
	t.Helper()
	ev := snap.EventPersistenceFailures - h.baseline.EventPersistenceFailures
	rs := snap.ResourceSamplePersistenceFailures - h.baseline.ResourceSamplePersistenceFailures
	if ev != 0 {
		t.Errorf("scenario persistence degradation: %d timeline event(s) failed to persist (event_persistence_failures delta %d over baseline %d)",
			ev, snap.EventPersistenceFailures, h.baseline.EventPersistenceFailures)
	}
	if rs != 0 {
		t.Errorf("scenario persistence degradation: %d resource sample(s) failed to persist (resource_sample_persistence_failures delta %d over baseline %d)",
			rs, snap.ResourceSamplePersistenceFailures, h.baseline.ResourceSamplePersistenceFailures)
	}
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
	ID                       string  `json:"id"`
	SessionID                string  `json:"session_id"`
	ParentID                 string  `json:"parent_id"`
	SubagentType             string  `json:"subagent_type"`
	Mode                     string  `json:"mode"`
	Background               bool    `json:"background"`
	State                    string  `json:"state"`
	CreatedAt                string  `json:"created_at"`
	StartedAt                string  `json:"started_at"`
	FinishedAt               string  `json:"finished_at"`
	FinalOutputPreview       string  `json:"final_output_preview"`
	PID                      int     `json:"pid"`
	ProviderCalls            int     `json:"provider_calls"`
	ProviderPromptTokens     int     `json:"provider_prompt_tokens"`
	ProviderCompletionTokens int     `json:"provider_completion_tokens"`
	ProviderTotalTokens      int     `json:"provider_total_tokens"`
	ProviderReasoningTokens  int     `json:"provider_reasoning_tokens"`
	CostUSD                  float64 `json:"cost_usd"`
	ContextUpdates           []struct {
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
		if sessionContains(sv, marker) {
			if sv.Status == "completed" {
				return sv
			}
			// Marker present but the session is not yet settled to completed (e.g. a
			// background wake still in flight): keep waiting for the final transaction.
			time.Sleep(500 * time.Millisecond)
			continue
		}
		// Fail fast on an impossible terminal state: by the lifecycle invariant a
		// session reaches "completed" only when its queue is empty AND no background
		// task remains (bgActive==0), so no background work can ever produce the
		// marker later. Polling further to the deadline would only burn time.
		if sv.Status == "completed" {
			t.Fatalf("session %s reached completed status without producing marker %q (no background work remains); transcript follows:\n%s",
				sessionID, marker, h.transcript(sessionID))
		}
		time.Sleep(500 * time.Millisecond)
	}
	sv := h.getSession(t, sessionID)
	t.Fatalf("session %s never produced marker %q; transcript follows:\n%s", sessionID, marker, h.transcript(sessionID))
	return sv
}

// waitForMessageContaining returns the first non-synthetic assistant/user message
// that contains the substring, without requiring the session to be completed.
func (h *harness) waitForMessageContaining(t *testing.T, sessionID, sub string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sv := h.getSession(t, sessionID)
		if sessionContains(sv, sub) {
			return
		}
		// Fail fast when the session settles to completed without the message: no
		// background work remains to produce it, so polling to the deadline is wasted.
		if sv.Status == "completed" {
			t.Fatalf("session %s reached completed status without producing message containing %q (no background work remains); transcript follows:\n%s",
				sessionID, sub, h.transcript(sessionID))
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
		// Fail fast on an impossible terminal state: the task state machine has no
		// terminal->non-terminal transition, so once the task lands on completed/
		// failed/cancelled it can never become a wanted state. Polling to the deadline
		// would only burn time; surface the terminal state with the transcript now.
		if tv.State == "completed" || tv.State == "failed" || tv.State == "cancelled" {
			t.Fatalf("task %s reached terminal state %q, not in wanted %v (no further progress possible); transcript follows:\n%s",
				taskID, tv.State, keysOf(wanted), h.transcript(tv.SessionID))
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
// The minCalls passed by each of the seven paid scenarios is its HONEST minimum
// real provider-call count (see the per-scenario comments), not a token value.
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
// produces it, not the user prompt echoing it.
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
		// Fail fast when the session settles to completed without the message: no
		// background work remains to produce it, so polling to the deadline is wasted.
		if sv.Status == "completed" {
			t.Fatalf("session %s reached completed status without producing a non-user message containing %q (no background work remains); transcript follows:\n%s",
				sessionID, sub, h.transcript(sessionID))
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

// assertStoreFileAbsent verifies that a virtual file is absent.
func (h *harness) assertStoreFileAbsent(t *testing.T, sessionID, path string) {
	t.Helper()
	if _, err := h.l.Store().ReadFile(context.Background(), sessionID, path); err == nil {
		t.Fatalf("store file %q unexpectedly exists", path)
	}
}

// assertAllCallsUseModel checks every recorded provider call uses the required model.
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
		// The requested model must ALWAYS equal the exact required model for every
		// call, successful or not.
		if c.RequestedModel != config.DefaultOpenRouterModel {
			t.Errorf("provider call requested %q, want %q", c.RequestedModel, config.DefaultOpenRouterModel)
		}
		// The REPORTED model must equal the exact model on success; but an EMPTY
		// reported model is valid for a failed/cancelled provider call whose persisted
		// note is an error (the runtime records model="" with note "error: ...").
		// Never allow any nonempty mismatch, and never accept an empty reported model
		// without an error note.
		if c.Model != config.DefaultOpenRouterModel {
			if c.Model != "" {
				t.Errorf("provider call reported model %q, want %q", c.Model, config.DefaultOpenRouterModel)
			} else if !strings.Contains(c.Note, "error") {
				t.Errorf("provider call has empty reported model but note %q is not an error", c.Note)
			}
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
			fmt.Fprintf(sb, "\n--- task %s state=%s calls=%d prompt=%d completion=%d total=%d reasoning=%d cost=$%.6f preview=%q",
				tv.ID, tv.State, tv.ProviderCalls, tv.ProviderPromptTokens, tv.ProviderCompletionTokens,
				tv.ProviderTotalTokens, tv.ProviderReasoningTokens, tv.CostUSD,
				msg.SanitizeDiagnostic(msg.Redact(tv.FinalOutputPreview, key)))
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

// logScenarioEvidence emits always-on, safe live-scenario evidence grounded in
// persisted (SQLite) and current real samples, called in harness cleanup BEFORE the
// DB is closed. It reports per scenario: duration; actual provider_calls; the
// requested and reported model set; prompt/completion/reasoning/total tokens;
// actual/estimated/unknown completion costs separated; the metadata (models) call
// count; max observed provider concurrency; goroutines; and heap/RSS/HWM/CPU from
// persisted + current real samples. It NEVER logs the API key, raw request bodies
// or .env values. Correlation is by task_id, so we only aggregate rows that are
// persisted and attributable to this scenario's sessions.
func (h *harness) logScenarioEvidence(t *testing.T, usedReq int) {
	t.Helper()
	duration := time.Since(h.start)
	final := h.metrics()

	requested := map[string]bool{}
	reported := map[string]bool{}
	var promptTok, compTok, reasTok, totalTok int
	var costActual, costEstimated, costUnknown float64
	metadataCalls := 0
	// providerProtocolFailures counts persisted provider calls whose sanitized note
	// carries the provider protocol violation marker. It reports how often the
	// strict validation rejected a malformed response (and typically triggered
	// the single bounded provider retry, which also covers transient provider errors).
	// It never includes raw bodies, keys or secrets.
	providerProtocolFailures := 0

	ctx := context.Background()
	for _, sid := range h.sessions {
		calls, err := h.l.Store().ProviderCalls(ctx, sid)
		if err != nil {
			t.Logf("[%s] evidence: could not read provider_calls (%v)", sid, err)
			continue
		}
		for _, c := range calls {
			if c.RequestedModel != "" {
				requested[c.RequestedModel] = true
			}
			if c.Model != "" {
				reported[c.Model] = true
			}
			promptTok += c.Usage.PromptTokens
			compTok += c.Usage.CompletionTokens
			reasTok += c.Usage.ReasoningTokens
			totalTok += c.Usage.TotalTokens
			switch c.CostSource {
			case provider.CostSourceActual:
				costActual += c.CostUSD
			case provider.CostSourceEstimated:
				costEstimated += c.CostUSD
			case provider.CostSourceUnknown:
				costUnknown += c.CostUSD
			}
			if strings.Contains(c.Note, "models metadata") {
				metadataCalls++
			}
			if strings.Contains(c.Note, "provider protocol violation") {
				providerProtocolFailures++
			}
		}
	}

	// Resource samples from persisted rows (peak/current across this scenario) + a
	// current sampleResources() snapshot.
	var nSamples int
	var peakGoroutines, peakHeap, peakRSS, peakHWM int64
	var peakCPUUser, peakCPUSys float64
	cur := sampleResources()
	for _, sid := range h.sessions {
		samples, err := h.l.Store().ResourceSamples(ctx, sid)
		if err != nil {
			continue
		}
		for _, rs := range samples {
			nSamples++
			peakGoroutines = max64(peakGoroutines, rs.Goroutines)
			peakHeap = max64(peakHeap, rs.HeapAlloc)
			peakRSS = max64(peakRSS, rs.RSS)
			peakHWM = max64(peakHWM, rs.RSSHighWater)
			if rs.CPUUser > peakCPUUser {
				peakCPUUser = rs.CPUUser
			}
			if rs.CPUSystem > peakCPUSys {
				peakCPUSys = rs.CPUSystem
			}
		}
	}

	usageTag := ""
	if len(h.sessions) > 0 {
		usageTag = h.sessions[0]
	}
	t.Logf("[%s] live-evidence: duration=%s actual_provider_calls=%d (delta vs baseline) metadata_models_calls=%d provider_calls_failed_total=%d provider_protocol_failures=%d",
		usageTag, duration.Round(time.Millisecond), usedReq, metadataCalls, final.ProviderCallsFailed, providerProtocolFailures)
	t.Logf("[%s] live-evidence: event_persistence_failures_delta=%d resource_sample_persistence_failures_delta=%d (must be 0 for verified evidence)",
		usageTag,
		final.EventPersistenceFailures-h.baseline.EventPersistenceFailures,
		final.ResourceSamplePersistenceFailures-h.baseline.ResourceSamplePersistenceFailures)
	t.Logf("[%s] live-evidence: requested_models=%v reported_models=%v", usageTag, sortedKeys(requested), sortedKeys(reported))
	t.Logf("[%s] live-evidence: tokens prompt=%d completion=%d reasoning=%d total=%d", usageTag, promptTok, compTok, reasTok, totalTok)
	t.Logf("[%s] live-evidence: cost actual=$%.6f estimated=$%.6f unknown=$%.6f", usageTag, costActual, costEstimated, costUnknown)
	t.Logf("[%s] live-evidence: max_provider_concurrency=%d goroutines_current=%d goroutines_peak(persist)=%d",
		usageTag, final.MaxObservedProviderConcurrency, final.GoroutinesCurrent, peakGoroutines)
	t.Logf("[%s] live-evidence: resources_heap_peak=%dB rss_peak=%dB rss_hwm_peak=%dB cpu_user=%.4fs cpu_system=%.4fs samples=%d current_goroutines=%d current_rss=%dB",
		usageTag, peakHeap, peakRSS, peakHWM, peakCPUUser, peakCPUSys, nSamples, cur.Goroutines, cur.RSS)
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// --- small helpers -----------------------------------------------------------

// sessionContains reports whether any non-user, non-synthetic message contains the
// substring. User and synthetic messages carry the marker in the prompt/synthetic
// wrappers and must never be accepted as proof the runtime produces the marker.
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
