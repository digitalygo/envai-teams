package lab

// Deterministic local hardening tests for the lifecycle/close admission, queued
// background timer release and metrics accounting, context-aware price single-
// flight wait, UTF-8-safe preview truncation and provider metadata non-2xx
// bounded errors. These tests are OFFLINE: no fake/scripted LLM client and no
// network (the only HTTP server is httptest serving canned byte responses).

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// offlineLab builds a real Lab with an in-memory store and a dummy key — no
// provider call is ever made, so it is safe for deterministic local tests.
func offlineLab(t *testing.T, mutate func(*config.Config)) *Lab {
	t.Helper()
	cfg := config.Default()
	cfg.OpenRouterAPIKey = "sk-deterministic-test"
	cfg.OpenRouterModel = "test/model"
	cfg.DatabasePath = ":memory:"
	cfg.ProviderTimeout = time.Second
	if mutate != nil {
		mutate(&cfg)
	}
	l, err := New(cfg)
	if err != nil {
		t.Fatalf("lab.New: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// TestLifecycleStartTrackedAdmission asserts the single lifecycle gate: tracked-
// goroutine slots are admitted while the lab is open and rejected once Close
// begins, so no WaitGroup.Add can ever race the shutdown Wait.
func TestLifecycleStartTrackedAdmission(t *testing.T) {
	l := offlineLab(t, nil)

	// While open, admission succeeds and each slot is tracked.
	for i := 0; i < 3; i++ {
		if !l.startTracked() {
			t.Fatalf("startTracked before Close returned false at iter %d", i)
		}
	}
	// Balance the three claimed slots (one per admitted goroutine) so Close can drain
	// the WaitGroup.
	for i := 0; i < 3; i++ {
		l.wg.Done()
	}
	if err := l.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// After Close no further admission is possible.
	if l.startTracked() {
		t.Fatal("startTracked after Close returned true; admission must be rejected")
	}
}

// TestCreateSessionRejectedDuringShutdown exercises the full HTTP create-session
// path racing a shutdown that is underway (closing flagged, store still open):
// the half-created session is rejected with 503 instead of leaking an actor or an
// unmatched WaitGroup slot, and the rejection stays gauge-neutral (no phantom
// SessionActive).
func TestCreateSessionRejectedDuringShutdown(t *testing.T) {
	l := offlineLab(t, nil)
	srv := httptest.NewServer(l.Handler())
	defer srv.Close()

	// Mark the lab closing WITHOUT closing the store — the exact window where the
	// store is still writable but tracked-goroutine admission is gated.
	l.beginClose()

	resp, err := http.Post(srv.URL+"/lab/v1/sessions", "application/json",
		strings.NewReader(`{"workspace_id":"wsp_x","chat_id":"racing_1"}`))
	if err != nil {
		t.Fatalf("POST session: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("create-session during shutdown = %d, want 503", resp.StatusCode)
	}
	// No actor must remain in the in-memory registry (leak check).
	if _, ok := l.getSessionObj("racing_1"); ok {
		t.Error("rejected session actor remained in the registry")
	}
	// The rejection path must be gauge-neutral: no SessionActive increment.
	if got := l.metrics.Snapshot().SessionsActive; got != 0 {
		t.Errorf("rejected session left SessionsActive=%d, want 0 (gauge-neutral rejection)", got)
	}
}

// TestSessionActorImmediateExitNoPhantomGauge pins the metric-ordering contract
// under -race: SessionActive is incremented AFTER the tracked admission succeeds
// but BEFORE go sess.runActor() launches. A session actor that exits immediately
// (its context already cancelled) therefore decrements the very increment we made
// and can never strand a phantom active gauge. The actor also drops its registry
// entry on exit.
func TestSessionActorImmediateExitNoPhantomGauge(t *testing.T) {
	l := offlineLab(t, nil)
	sid := "ses_immediate"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	sess, err := l.newSession(sid)
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}
	l.putSession(sid, sess)

	if got := l.metrics.Snapshot().SessionsActive; got != 0 {
		t.Fatalf("SessionsActive before launch = %d, want 0", got)
	}

	// Mirror the handler ordering exactly: claim the tracked slot, increment the
	// gauge, THEN launch the actor — with the session already cancelled so the
	// actor exits immediately after its deferred SessionClosed.
	if !l.startTracked() {
		t.Fatal("startTracked rejected a live lab admission")
	}
	l.metrics.SessionActive()
	sess.cancel()
	go sess.runActor()

	// The gauge must converge to 0: the increment precedes the launch, so the
	// actor's deferred SessionClosed decrements the counted session. Poll so the
	// assertion is deterministic regardless of goroutine scheduling.
	deadline := time.Now().Add(2 * time.Second)
	for l.metrics.Snapshot().SessionsActive != 0 {
		if time.Now().After(deadline) {
			t.Fatal("phantom active session gauge: SessionsActive never returned to 0")
		}
		time.Sleep(time.Millisecond)
	}
	// The actor must also drop its in-memory registry entry and persist its final
	// resource sample before releasing the tracked slot used by Close.
	if _, ok := l.getSessionObj(sid); ok {
		t.Error("session actor did not drop its registry entry on exit")
	}
	l.wg.Wait()
	if got := l.metrics.Snapshot().ResourceSamplePersistenceFailures; got != 0 {
		t.Fatalf("actor exit resource sample failed before wg release: %d", got)
	}
	samples, err := l.store.ResourceSamples(context.Background(), sid)
	if err != nil {
		t.Fatalf("ResourceSamples: %v", err)
	}
	if len(samples) != 1 {
		t.Fatalf("actor exit resource samples = %d, want 1", len(samples))
	}
}

// TestPriceCacheWaitHonorsContext asserts the single-flight wait is context-aware
// and bounded: a waiter with a cancelled context returns its context error
// immediately, and a waiter with a live context blocks until the in-flight fetch
// finishes (returning nil for a clean fetch).
func TestPriceCacheWaitHonorsContext(t *testing.T) {
	c := newPriceCache("test/model")
	owner, f := c.beginFetch()
	if !owner {
		t.Fatal("beginFetch should claim the single-flight fetch")
	}

	// A caller whose own context is already cancelled must not block on the fetch.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.wait(ctx, f); err == nil {
		t.Fatal("wait with cancelled caller ctx returned nil; must abort with a context error")
	}

	// A live-context waiter blocks until the fetch finishes, then returns nil.
	done := make(chan error, 1)
	go func() { done <- c.wait(context.Background(), f) }()
	select {
	case <-done:
		t.Fatal("wait with live ctx returned before the fetch finished")
	case <-time.After(50 * time.Millisecond):
	}

	c.finishFetch(f, provider.ModelPrice{PromptUSD: 1e-6}, true, nil)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("wait returned an error after a clean fetch: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wait did not return after finishFetch")
	}
	if p, ok := c.cached(); !ok || p.PromptUSD != 1e-6 {
		t.Fatalf("cached after finish = %+v, %v", p, ok)
	}
}

// TestBoundedPreviewUTF8Safe asserts the preview is truncated on UTF-8 rune
// boundaries (never splitting a multi-byte character), stays bounded, and keeps
// both the head and tail (marker) of the input visible.
func TestBoundedPreviewUTF8Safe(t *testing.T) {
	headMarker := "HEAD:"
	tailMarker := ":TAIL"
	// "é" is a 2-byte rune; repeating it well past the limit forces a cut that
	// would otherwise land mid-rune.
	long := strings.Repeat("é", finalOutputPreviewLimit+200)
	s := headMarker + long + tailMarker
	out := boundedPreview(s)

	if !utf8.ValidString(out) {
		t.Fatalf("boundedPreview returned invalid UTF-8: %q", out)
	}
	if len(out) > finalOutputPreviewLimit {
		t.Fatalf("boundedPreview output %d bytes > limit %d", len(out), finalOutputPreviewLimit)
	}
	if !strings.HasPrefix(out, headMarker) {
		t.Errorf("head marker lost: %q", out)
	}
	if !strings.HasSuffix(out, tailMarker) {
		t.Errorf("tail marker lost: %q", out)
	}
	if !strings.Contains(out, boundedPreviewMarker) {
		t.Errorf("truncation marker missing: %q", out)
	}

	// Inputs at or under the limit pass through unchanged.
	if got := boundedPreview("short"); got != "short" {
		t.Errorf("short input changed: %q", got)
	}
	if got := boundedPreview(strings.Repeat("x", finalOutputPreviewLimit)); got != strings.Repeat("x", finalOutputPreviewLimit) {
		t.Errorf("at-limit input changed (len=%d)", len(got))
	}
}

// TestBgSchedulerShutdownTerminalizesQueued pins the scheduler shutdown contract:
// shutdown calls each queued job's cancel() (releasing its WithTimeout timer) and
// terminalizes it to cancelled while preserving the exact queue gauge and session
// bgActive counts.
func TestBgSchedulerShutdownTerminalizesQueued(t *testing.T) {
	l := offlineLab(t, func(c *config.Config) {
		c.MaxBackgroundTasks = 2
		c.MaxQueuedBackgroundTasks = 4
	})
	sid := "ses_queue_shut"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	s, err := l.newSession(sid)
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}
	l.putSession(sid, s)

	type jobInfo struct {
		job       *bgJob
		cancelled *atomic.Bool
	}
	var jobs []*jobInfo
	for i := 0; i < 3; i++ {
		args := delegateArgs{SubagentType: "general", Description: "d", Prompt: "p"}
		tr := l.newTaskRuntime(s, args, true)
		var called atomic.Bool
		job := &bgJob{
			taskID:    tr.taskID(),
			callIndex: i,
			session:   s,
			delegate:  args,
			tr:        tr,
			childCtx:  context.Background(),
			cancel:    func() { called.Store(true) },
		}
		if err := job.admit(true); err != nil {
			t.Fatalf("admit queued job %d: %v", i, err)
		}
		l.bg.queue = append(l.bg.queue, job)
		jobs = append(jobs, &jobInfo{job: job, cancelled: &called})
	}

	if depth := l.metrics.Snapshot().BackgroundQueueDepth; depth != 3 {
		t.Fatalf("queue depth before shutdown = %d, want 3", depth)
	}

	l.bg.shutdown()

	for _, ji := range jobs {
		if !ji.cancelled.Load() {
			t.Errorf("queued job %s cancel() was not called during shutdown (timer leak)", ji.job.taskID)
		}
		tk, err := l.store.GetTask(context.Background(), ji.job.taskID)
		if err != nil {
			t.Fatalf("GetTask(%s): %v", ji.job.taskID, err)
		}
		if tk.State != task.StateCancelled {
			t.Errorf("task %s state = %s, want cancelled", ji.job.taskID, tk.State)
		}
	}
	after := l.metrics.Snapshot()
	if after.BackgroundQueueDepth != 0 {
		t.Errorf("queue depth after shutdown = %d, want 0", after.BackgroundQueueDepth)
	}
	if got := s.bgActive.Load(); got != 0 {
		t.Errorf("session bgActive after shutdown = %d, want 0", got)
	}
	// Every queued job must terminalize to cancelled with its synthetic
	// background-cancelled outcome injected exactly once (3 waited events), so
	// cancellation accounting and the pending-event gauge converge exactly with
	// zero leak. The queue is cleared to a fresh empty slice.
	if after.PendingSessionEvents != 3 {
		t.Errorf("pending session events after shutdown = %d, want 3 (one injected per queued job)", after.PendingSessionEvents)
	}
	if len(l.bg.queue) != 0 {
		t.Errorf("scheduler queue length after shutdown = %d, want 0", len(l.bg.queue))
	}
	evs, err := l.store.Events(context.Background(), sid, 0)
	if err != nil {
		t.Fatalf("SessionEvents: %v", err)
	}
	injected := 0
	for _, e := range evs {
		if e.Type == "background_task.cancelled" {
			injected++
		}
	}
	if injected != 3 {
		t.Errorf("background_task.cancelled events after shutdown = %d, want 3", injected)
	}
}

// TestBgShutdownNoneBlockingHoldingMutex verifies scheduler shutdown behavior: the
// queued jobs are snapshot and the queue cleared under the scheduler mutex, then
// terminalized AFTER it is released. A concurrent caller that acquires the mutex
// mid-shutdown must never be blocked behind SQLite terminalize writes or a
// blocking injection. We prove this by holding the scheduler mutex, starting a
// shutdown, and confirming shutdown blocks waiting for it (it does NOT call
// cancelQueuedJob while holding the lock), then releasing and confirming the run
// completes with exact accounting.
func TestBgShutdownNoneBlockingHoldingMutex(t *testing.T) {
	l := offlineLab(t, func(c *config.Config) {
		c.MaxBackgroundTasks = 1
		c.MaxQueuedBackgroundTasks = 4
	})
	sid := "ses_mutex_shut"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	s, err := l.newSession(sid)
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}
	l.putSession(sid, s)

	args := delegateArgs{SubagentType: "general", Description: "d", Prompt: "p"}
	tr := l.newTaskRuntime(s, args, true)
	job := &bgJob{
		taskID:    tr.taskID(),
		callIndex: 0,
		session:   s,
		delegate:  args,
		tr:        tr,
		childCtx:  context.Background(),
		cancel:    func() {},
	}
	if err := job.admit(true); err != nil {
		t.Fatalf("admit queued job: %v", err)
	}
	l.bg.queue = append(l.bg.queue, job)

	// Hold the scheduler mutex, then start shutdown in a goroutine: it must block
	// on the mutex (snapshot phase) rather than racing past it. This proves shutdown
	// acquires the lock to snapshot/clear the queue and does not terminalize nobody
	// while another holder is mid-critical-section.
	l.bg.mu.Lock()
	done := make(chan struct{})
	go func() {
		l.bg.shutdown()
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("shutdown returned while the scheduler mutex was held (it must snapshot under the lock)")
	case <-time.After(30 * time.Millisecond):
	}
	l.bg.mu.Unlock()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not complete after the scheduler mutex was released")
	}

	tk, err := l.store.GetTask(context.Background(), job.taskID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if tk.State != task.StateCancelled {
		t.Errorf("queued job state after shutdown = %s, want cancelled", tk.State)
	}
	after := l.metrics.Snapshot()
	if after.BackgroundQueueDepth != 0 {
		t.Errorf("queue depth after shutdown = %d, want 0", after.BackgroundQueueDepth)
	}
	if got := s.bgActive.Load(); got != 0 {
		t.Errorf("session bgActive after shutdown = %d, want 0", got)
	}
}

// TestBgSubmitRejectsQueuedAdmissionWhileClosing verifies that once Lab Close
// begins, background submission must reject queued admission up front (not
// accept-then-cancel), so a job is never accepted into the queue just to be
// terminalized by shutdown. It returns bgRejected for both running and queued
// paths.
func TestBgSubmitRejectsQueuedAdmissionWhileClosing(t *testing.T) {
	l := offlineLab(t, func(c *config.Config) {
		c.MaxBackgroundTasks = 1
		c.MaxQueuedBackgroundTasks = 4
	})
	sid := "ses_closing_reject"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	s, err := l.newSession(sid)
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}
	l.putSession(sid, s)

	args := delegateArgs{SubagentType: "general", Description: "d", Prompt: "p"}
	tr := l.newTaskRuntime(s, args, true)
	job := &bgJob{
		taskID:    tr.taskID(),
		callIndex: 0,
		session:   s,
		delegate:  args,
		tr:        tr,
		childCtx:  context.Background(),
		cancel:    func() {},
	}

	// Mark closing WITHOUT closing the store, then submit: must be rejected, not
	// queued. The fresh task runtime must not be left active/queued.
	l.beginClose()
	if got := l.bg.submit(job); got != bgRejected {
		t.Fatalf("submit while closing = %v, want bgRejected", got)
	}
	if l.bg.active(job.taskID) {
		t.Error("rejected job remained active/queued in the scheduler")
	}
}

// TestCloseFailsOnUnreconciledRetainedTask pins the shutdown-completeness
// contract: when a task is retained nonterminal/unreconciled after every tracked
// goroutine has stopped (here: a queued task registered active but never run and
// never durably reconciled), Close returns a clear error and leaves the store
// OPEN so a later reconciliation can still write — never closing the store
// underneath an unresolved task. Once the active registry is reconciled/cleared,
// Close succeeds and the store closes.
func TestCloseFailsOnUnreconciledRetainedTask(t *testing.T) {
	l := offlineLab(t, nil)
	s := liveSession(t, l, "ses_close_unrec")
	// A queued (nonterminal) task retained in the active registry, never run and
	// never tracked by a goroutine: wg.Wait returns immediately but the task is
	// NOT durably reconciled, so shutdown is incomplete.
	tr := l.newTaskRuntime(s, testDelegateArgs(), false)
	if tr.tk.State.Terminal() {
		t.Fatal("fresh task runtime is terminal; a queued task must be nonterminal")
	}

	err := l.Close()
	if err == nil {
		t.Fatal("Close with a retained nonterminal task = nil, want an error")
	}
	if !strings.Contains(err.Error(), "store left open") {
		t.Errorf("Close error = %q, want it to state the store was left open", err)
	}
	// The store must remain usable for a reconciliation pass after the failed Close.
	if err := l.store.CreateSession(context.Background(), "ses_after_failed_close"); err != nil {
		t.Fatalf("store unusable after failed Close: %v", err)
	}
	// Once the registry is reconciled/cleared, Close succeeds and the store closes.
	l.unregisterActive(tr.taskID())
	if err := l.Close(); err != nil {
		t.Fatalf("Close after registry reconciled = %v, want nil", err)
	}
	if err := l.store.CreateSession(context.Background(), "ses_closed"); err == nil {
		t.Error("store still writable after successful Close")
	}
}

// TestCloseSucceedsWhenRegistryReconciled pins the success side of the same
// contract with an on-disk store: after a retained nonterminal task is durably
// reconciled to a terminal state (here by a durable cancelled transition), Close
// reports success and actually closes the store.
func TestCloseSucceedsAfterDurableReconcile(t *testing.T) {
	l, _ := onDiskLab(t)
	s := liveSession(t, l, "ses_close_ok")
	tr := l.newTaskRuntime(s, testDelegateArgs(), false)

	// Durable reconcile: transition the retained task to terminal cancelled. This
	// unregisters it from the active registry so shutdown is complete.
	if err := tr.admitQueued(s, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}
	if err := tr.toCancelled(context.Background()); err != nil {
		t.Fatalf("toCancelled: %v", err)
	}

	// Sanity: no nonterminal/unreconciled task remains.
	if ids := l.unreconciledActive(); len(ids) != 0 {
		t.Fatalf("unreconciled after durable reconcile: %v", ids)
	}

	if err := l.Close(); err != nil {
		t.Fatalf("Close after durable reconcile = %v, want nil", err)
	}
	// With the same on-disk dbPath, confirm the store actually closed by reopening
	// it independently works (the lab's store handle is closed).
	if err := l.store.CreateSession(context.Background(), "ses_closed_ok"); err == nil {
		t.Error("store still writable after successful Close")
	}
}
