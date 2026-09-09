package lab

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// This deterministic local suite exercises pure logic, the store, scheduler admission, and actor status semantics directly. It never touches the provider, simulates an LLM response, or uses a fake Client.

// testLab boots a Lab with an in-memory store and a dummy key. New() performs no
// network I/O, so this is fully deterministic and offline.
func testLab(t *testing.T, mutate func(*config.Config)) *Lab {
	t.Helper()
	cfg := config.Default()
	cfg.OpenRouterAPIKey = "sk-test-not-real"
	cfg.OpenRouterModel = config.DefaultOpenRouterModel
	cfg.DatabasePath = ":memory:"
	if mutate != nil {
		mutate(&cfg)
	}
	l, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// mkSession creates a live session actor (not started) for scheduler tests.
func (l *Lab) mkSession(id string) *session {
	s, _ := l.newSession(id)
	return s
}

// mkJob builds a background job wrapping a fresh queued task runtime.
func (l *Lab) mkJob(s *session, callIndex int) *bgJob {
	tr := l.newTaskRuntime(s, delegateArgs{SubagentType: "general", Description: "d", Prompt: "p"}, true)
	childCtx, cancel := context.WithCancel(s.ctx)
	return &bgJob{
		taskID:    tr.taskID(),
		callIndex: callIndex,
		session:   s,
		delegate:  delegateArgs{SubagentType: "general", Description: "d", Prompt: "p"},
		tr:        tr,
		childCtx:  childCtx,
		cancel:    cancel,
	}
}

func TestBgSchedulerAdmissionWithoutProvider(t *testing.T) {
	l := testLab(t, func(c *config.Config) {
		c.MaxBackgroundTasks = 1
		c.MaxQueuedBackgroundTasks = 1
	})
	sess := l.mkSession("ses_sched")
	s := l.bg

	// Occupy the single running slot directly (no goroutine, so nothing can touch
	// the provider).
	runJob := l.mkJob(sess, 0)
	s.mu.Lock()
	s.running[runJob.taskID] = runJob
	s.mu.Unlock()

	// Job 1: running full, queue empty -> queued (occupies the sole queue slot).
	j1 := l.mkJob(sess, 1)
	if out := s.submit(j1); out != bgQueued {
		t.Fatalf("submit under running-full/queue-empty = %v, want bgQueued", out)
	}
	if s.l.metrics.Snapshot().BackgroundQueueDepth != 1 {
		t.Errorf("BackgroundQueueDepth = %d, want 1", s.l.metrics.Snapshot().BackgroundQueueDepth)
	}

	// Job 2: running full AND queue full -> explicit rejection; must NOT persist a
	// task and must NOT touch bgActive/queue gauges.
	j2 := l.mkJob(sess, 2)
	if out := s.submit(j2); out != bgRejected {
		t.Fatalf("submit under full capacity = %v, want bgRejected", out)
	}
	if _, err := l.store.GetTask(context.Background(), j2.taskID); err == nil {
		t.Errorf("rejected job created a task row (leak)")
	}
	if s.l.metrics.Snapshot().BackgroundQueueDepth != 1 {
		t.Errorf("BackgroundQueueDepth after reject = %d, want 1", s.l.metrics.Snapshot().BackgroundQueueDepth)
	}
	if sess.bgActive.Load() != 1 {
		t.Errorf("bgActive after reject = %d, want 1 (only the queued job counted)", sess.bgActive.Load())
	}

	// Cancel the queued job: it must be removed from the queue, terminalized, and
	// the slot + gauge released without waiting for (or starting) any execute.
	if !s.cancelQueued(j1.taskID) {
		t.Fatalf("cancelQueued(%s) returned false for a queued job", j1.taskID)
	}
	s.mu.Lock()
	stillQueued := false
	for _, q := range s.queue {
		if q.taskID == j1.taskID {
			stillQueued = true
		}
	}
	stillRunning := func(id string) bool { _, ok := s.running[id]; return ok }
	runStill := stillRunning(runJob.taskID)
	s.mu.Unlock()
	if stillQueued {
		t.Errorf("cancelled job still in queue")
	}
	if !runStill {
		t.Errorf("running slot job was disturbed by queued cancellation")
	}
	tv, err := l.store.GetTask(context.Background(), j1.taskID)
	if err != nil {
		t.Fatalf("GetTask(cancelled): %v", err)
	}
	if tv.State != task.StateCancelled {
		t.Errorf("queued-cancelled task state = %s, want cancelled", tv.State)
	}
	if s.l.metrics.Snapshot().BackgroundQueueDepth != 0 {
		t.Errorf("BackgroundQueueDepth after cancel = %d, want 0", s.l.metrics.Snapshot().BackgroundQueueDepth)
	}
	if sess.bgActive.Load() != 0 {
		t.Errorf("bgActive after cancel = %d, want 0", sess.bgActive.Load())
	}
}

// TestHandleBackgroundDelegateRejectionNoGhost exercises the real delegation
// entry path: a background delegation that is rejected at capacity must unregister
// the just-created task runtime (no ghost active task) and leave no task row.
func TestHandleBackgroundDelegateRejectionNoGhost(t *testing.T) {
	l := testLab(t, func(c *config.Config) {
		c.MaxBackgroundTasks = 1
		c.MaxQueuedBackgroundTasks = 1
	})
	sess := l.mkSession("ses_ghost")
	l.putSession(sess.id, sess)

	// Occupy the running slot and the queue so any new submission is rejected.
	s := l.bg
	runJob := l.mkJob(sess, 0)
	s.mu.Lock()
	s.running[runJob.taskID] = runJob
	s.queue = append(s.queue, l.mkJob(sess, 1))
	activeBefore := len(l.active)
	s.mu.Unlock()

	res := sess.handleBackgroundDelegate(2, delegateArgs{SubagentType: "general", Description: "d", Prompt: "p"})
	if !strings.Contains(res, "task_rejected") {
		t.Fatalf("expected task_rejected tool result, got %q", res)
	}
	// The rejected delegation must not leave a ghost active task or a task row.
	if len(l.active) != activeBefore {
		t.Errorf("active registry grew by rejection: before=%d after=%d (ghost leak)", activeBefore, len(l.active))
	}
	tasks, err := l.store.TasksBySession(context.Background(), sess.id)
	if err != nil {
		t.Fatal(err)
	}
	// Only the two manually-inserted jobs are never admitted (they are never
	// submitted), so NO task rows at all should exist for this session.
	if len(tasks) != 0 {
		t.Errorf("rejected/hand-inserted jobs created task rows: %v", tasks)
	}
}

func TestContextUpdateDeliveryBoundAndClose(t *testing.T) {
	l := testLab(t, nil)
	sess := l.mkSession("ses_upd")
	tr := newTaskRuntime(l, sess, &task.Task{ID: newTaskID(), SessionID: sess.id})

	// Fill the bounded buffer.
	for i := 0; i < taskUpdateChanCap; i++ {
		if err := tr.deliverUpdate(context.Background(), "u"+itoa(i)); err != nil {
			t.Fatalf("deliverUpdate %d: %v", i, err)
		}
	}
	// Buffer full: the next update is rejected with a sentinel, not silently dropped.
	if err := tr.deliverUpdate(context.Background(), "overflow"); err == nil {
		t.Fatalf("expected errUpdateBufferFull when buffer is full")
	}
	// Close acceptance: after close no update may be accepted.
	tr.closeUpdates()
	if err := tr.deliverUpdate(context.Background(), "after-close"); err == nil {
		t.Fatalf("expected rejection after closeUpdates")
	}
	// All accepted updates drain in FIFO order and are cleared.
	got := tr.drainUpdates()
	if len(got) != taskUpdateChanCap {
		t.Fatalf("drained %d updates, want %d", len(got), taskUpdateChanCap)
	}
	for i, u := range got {
		if u != "u"+itoa(i) {
			t.Errorf("update %d = %q, want u%d", i, u, i)
		}
	}
	if n := len(tr.drainUpdates()); n != 0 {
		t.Errorf("drain after clear returned %d updates", n)
	}
}

func TestDeliverUpdateRacesCloseAtomically(t *testing.T) {
	l := testLab(t, nil)
	sess := l.mkSession("ses_race")
	tr := newTaskRuntime(l, sess, &task.Task{ID: newTaskID(), SessionID: sess.id})

	// Concurrently deliver and close. Every accepted update must be drained; no
	// update is lost against the close.
	const n = 100
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if tr.deliverUpdate(context.Background(), "u"+itoa(i)) == nil {
				mu.Lock()
				accepted++
				mu.Unlock()
			}
		}(i)
	}
	tr.closeUpdates()
	wg.Wait()
	drained := tr.drainUpdates()
	if len(drained) != accepted {
		t.Errorf("accepted=%d but drained=%d (lost update across close)", accepted, len(drained))
	}
}

func TestActorStatusToggles(t *testing.T) {
	l := testLab(t, nil)
	if err := l.store.CreateSessionWithMeta(context.Background(), "ses_status", "w", "ses_status"); err != nil {
		t.Fatalf("CreateSessionWithMeta: %v", err)
	}
	sess := l.mkSession("ses_status")
	sess.engaged.Store(true)

	_ = sess.toActiveStatus() // no-op (not completed yet)
	if err := sess.toCompletedStatus(); err != nil {
		t.Fatalf("toCompletedStatus: %v", err)
	}
	meta, err := l.store.SessionMeta(context.Background(), sess.id)
	if err != nil {
		t.Fatalf("SessionMeta: %v", err)
	}
	if meta.Status != sessionCompleted {
		t.Errorf("status after complete = %q, want %q", meta.Status, sessionCompleted)
	}
	// Idempotent: second complete does not change status again.
	if err := sess.toCompletedStatus(); err != nil {
		t.Fatalf("second toCompletedStatus: %v", err)
	}
	// A new user/synthetic re-activates the session status.
	if err := sess.toActiveStatus(); err != nil {
		t.Fatalf("toActiveStatus: %v", err)
	}
	meta, _ = l.store.SessionMeta(context.Background(), sess.id)
	if meta.Status != sessionActive {
		t.Errorf("status after reactivate = %q, want %q", meta.Status, sessionActive)
	}
}

func TestNormalizePayloadProducesValidJSON(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "null"},
		{"not json", "null"},
		{"{broken", "null"},
		{"{}", "{}"},
		{"[1,2]", "[1,2]"},
		{`{"error":"a \"quoted\" value"}`, `{"error":"a \"quoted\" value"}`},
	}
	for _, c := range cases {
		rm := normalizePayload(c.in)
		if !json.Valid(rm) {
			t.Errorf("normalizePayload(%q) -> %q is not valid JSON", c.in, string(rm))
		}
		if string(rm) != c.want {
			t.Errorf("normalizePayload(%q) = %q, want %q", c.in, string(rm), c.want)
		}
	}
}

func TestJsonStrAlwaysValid(t *testing.T) {
	s := jsonStr(map[string]any{"call_index": 3, "reason": "x"})
	if !json.Valid([]byte(s)) {
		t.Errorf("jsonStr produced invalid JSON: %q", s)
	}
	// A payload with embedded quotes must remain valid JSON (no raw string
	// concatenation).
	s2 := jsonStr(map[string]string{"error": `a "quoted" value`})
	if !json.Valid([]byte(s2)) {
		t.Errorf("jsonStr produced invalid JSON for quoted value: %q", s2)
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(s2), &m); err != nil {
		t.Fatalf("jsonStr output not round-trippable: %v", err)
	}
	if m["error"] != `a "quoted" value` {
		t.Errorf("jsonStr round-trip = %q", m["error"])
	}
}

func TestValidateResponse(t *testing.T) {
	ok := &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: "assistant", Content: "hi"}}}}
	if err := validateResponse(ok); err != nil {
		t.Fatalf("valid response rejected: %v", err)
	}
	if err := validateResponse(nil); err == nil {
		t.Fatal("nil response accepted")
	}
	if err := validateResponse(&provider.ChatResponse{Choices: nil}); err == nil {
		t.Fatal("no-choices response accepted (would panic on Choices[0])")
	}
	emptyMsg := &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{}}}}
	if err := validateResponse(emptyMsg); err == nil {
		t.Fatal("empty-message choice accepted")
	}
	noToolID := &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: "assistant", ToolCalls: []provider.ToolCall{{Name: "read_file"}},
	}}}}
	if err := validateResponse(noToolID); err == nil {
		t.Fatal("tool call with empty id accepted")
	}
	validTools := &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "call_1", Name: "read_file", Type: "function", Arguments: json.RawMessage(`{"path":"/x"}`)}},
	}}}}
	if err := validateResponse(validTools); err != nil {
		t.Fatalf("valid tool call rejected: %v", err)
	}
}

func TestBoundHistoryNeverSplitsToolBlock(t *testing.T) {
	l := testLab(t, nil)

	// Build a history: many user/assistant turns and a trailing assistant tool-call
	// block followed by tool results. Trimming must never start at a tool message.
	msgs := []provider.ChatMessage{
		{Role: provider.RoleUser, Content: "a"},
		{Role: provider.RoleAssistant, Content: "a1"},
		{Role: provider.RoleAssistant, Content: "", ToolCalls: []provider.ToolCall{{ID: "c1", Name: "t", Type: "function", Arguments: json.RawMessage(`{}`)}}},
		{Role: provider.RoleTool, ToolCallID: "c1", Content: "r1"},
		{Role: provider.RoleAssistant, Content: "", ToolCalls: []provider.ToolCall{{ID: "c2", Name: "t", Type: "function", Arguments: json.RawMessage(`{}`)}}},
		{Role: provider.RoleTool, ToolCallID: "c2", Content: "r2"},
		{Role: provider.RoleAssistant, Content: "done"},
	}
	out := boundHistory(msgs)
	if len(out) != len(msgs) {
		t.Errorf("small history trimmed: got %d, want %d (no loss for small tests)", len(out), len(msgs))
	}
	if out[0].Role == provider.RoleTool {
		t.Errorf("trimmed history starts with a tool message (protocol break)")
	}

	// Oversized by count: force trimming; the retained window must start at a
	// non-tool message.
	big := make([]provider.ChatMessage, 0, maxContextMessages+8)
	for i := 0; i < maxContextMessages+8; i++ {
		big = append(big, provider.ChatMessage{Role: provider.RoleUser, Content: "m" + itoa(i)})
	}
	// append an assistant tool-call + trailing tool result at the very end.
	big = append(big, provider.ChatMessage{Role: provider.RoleAssistant, Content: "", ToolCalls: []provider.ToolCall{{ID: "cx", Name: "t", Type: "function", Arguments: json.RawMessage(`{}`)}}})
	big = append(big, provider.ChatMessage{Role: provider.RoleTool, ToolCallID: "cx", Content: "rx"})
	out2 := boundHistory(big)
	if out2[0].Role == provider.RoleTool {
		t.Errorf("count-trimmed history starts with a tool message (protocol break)")
	}
	for i, m := range out2 {
		if m.Role == provider.RoleTool {
			// every tool message must have its assistant tool-call inside the window
			found := false
			for j := 0; j < i; j++ {
				if out2[j].Role == provider.RoleAssistant {
					found = true
				}
			}
			if !found {
				t.Errorf("tool message at index %d has no preceding assistant in window", i)
			}
		}
	}
	if l.metrics.Snapshot().ProviderCallsTotal != 0 {
		t.Errorf("ProviderCallsTotal = %d, want 0 (no network in New/tests)", l.metrics.Snapshot().ProviderCallsTotal)
	}
}

func TestNewPerformsNoNetwork(t *testing.T) {
	l := testLab(t, nil)
	s := l.metrics.Snapshot()
	if s.ProviderCallsTotal != 0 || s.ProviderCallsInFlight != 0 || s.ProviderCallsFailed != 0 {
		t.Errorf("New performed provider work: %+v", s)
	}
}

func TestResourceProcParsing(t *testing.T) {
	rss, hwm := readProcRSSAndHWM()
	if rss < 0 || hwm < 0 {
		t.Errorf("resource parse produced negative values: rss=%d hwm=%d", rss, hwm)
	}
}

func TestSanitizeErrorRedactsAPIKey(t *testing.T) {
	l := testLab(t, nil)
	secret := l.cfg.OpenRouterAPIKey
	err := errors.New("boom with " + secret + " embedded")
	got := l.sanitizeError(err)
	if strings.Contains(got, secret) {
		t.Errorf("sanitizeError leaked the api key: %q", got)
	}
}
