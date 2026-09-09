package lab

// Deterministic persistence-failure tests for task admission and state
// transitions. They close the underlying SQLite store to force every subsequent
// persistence write to fail, then prove that in-memory state, metrics gauges,
// timeline events and the active-task registry do NOT advance when the store
// CAS (or outcome/admission write) fails. All tests are OFFLINE: no provider,
// no network.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// onDiskLab builds a real Lab on a temp-file SQLite store so the store can be
// closed and REOPENED later to read persisted events after a failed write.
func onDiskLab(t *testing.T) (*Lab, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "lab-fail.db")
	cfg := config.Default()
	cfg.OpenRouterAPIKey = "sk-deterministic-test"
	cfg.OpenRouterModel = "test/model"
	cfg.DatabasePath = dbPath
	cfg.ProviderTimeout = time.Second
	l, err := New(cfg)
	if err != nil {
		t.Fatalf("lab.New: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, dbPath
}

// liveSession returns a registered (but not actor-launched) session object for
// a session row persisted in the store.
func liveSession(t *testing.T, l *Lab, sid string) *session {
	t.Helper()
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatalf("CreateSession(%s): %v", sid, err)
	}
	s, err := l.newSession(sid)
	if err != nil {
		t.Fatalf("newSession(%s): %v", sid, err)
	}
	l.putSession(sid, s)
	return s
}

func testDelegateArgs() delegateArgs {
	return delegateArgs{SubagentType: "general", Description: "d", Prompt: "p"}
}

// eventTypes returns the types of every persisted event for a session.
func eventTypes(t *testing.T, st *store.Store, sid string) []string {
	t.Helper()
	evs, err := st.Events(context.Background(), sid, 0)
	if err != nil {
		t.Fatalf("Events(%s): %v", sid, err)
	}
	out := make([]string, 0, len(evs))
	for _, e := range evs {
		out = append(out, e.Type)
	}
	return out
}

// TestTransitionCASFailurePreservesMemoryMetricsRegistry pins the core
// transition contract: when store.UpdateTaskState fails (closed store / CAS
// failure), the in-memory task state, metrics gauges, active registry and
// timeline events must NOT advance — the transition error is returned wrapped.
func TestTransitionCASFailurePreservesMemoryMetricsRegistry(t *testing.T) {
	l, dbPath := onDiskLab(t)
	s := liveSession(t, l, "ses_fail")
	ctx := context.Background()

	tr := l.newTaskRuntime(s, testDelegateArgs(), false)
	if err := tr.admitQueued(s, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}
	l.registerActive(tr.taskID(), tr, nil)

	// queued -> running succeeds durably (store open): event task.started is
	// persisted, metrics advance to running=1.
	if err := tr.toRunning(ctx); err != nil {
		t.Fatalf("toRunning (store open): %v", err)
	}
	if tr.tk.State != task.StateRunning {
		t.Fatalf("state after toRunning = %s, want running", tr.tk.State)
	}

	// Close the store: every subsequent persistence write fails deterministically.
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	// Attempt running -> completed: the store CAS fails, so NOTHING may advance.
	perr := tr.transition(ctx, task.StateCompleted, "")
	if perr == nil {
		t.Fatal("transition with closed store = nil, want wrapped persistence error")
	}
	if !errors.Is(perr, errTaskPersistence) {
		t.Fatalf("transition error = %v, want wrapped errTaskPersistence", perr)
	}
	// In-memory state must NOT advance (still running, never completed).
	if tr.tk.State != task.StateRunning {
		t.Errorf("in-memory state after failed transition = %s, want running (must not advance)", tr.tk.State)
	}
	// Metrics must NOT advance: no TaskCompleted, running gauge untouched.
	snap := l.metrics.Snapshot()
	if snap.TasksRunning != 1 || snap.TasksCompleted != 0 {
		t.Errorf("metrics after failed transition = running=%d completed=%d, want running=1 completed=0",
			snap.TasksRunning, snap.TasksCompleted)
	}
	// The active registry must still hold the task: unregister is a terminal side
	// effect and must not run on failure.
	if _, ok := l.activeRuntime(tr.taskID()); !ok {
		t.Error("task was unregistered from the active registry despite the failed transition")
	}
	// The terminal event must NOT have been appended: reopen the DB file and read
	// the timeline (queued + started only, never completed).
	ro, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = ro.Close() }()
	types := eventTypes(t, ro, "ses_fail")
	for _, typ := range types {
		if typ == "task.completed" {
			t.Errorf("task.completed event persisted despite the failed transition: %v", types)
		}
	}
	if len(types) != 2 {
		t.Errorf("events after failed transition = %v, want [task.queued task.started]", types)
	}
}

// TestTerminalOutcomePersistenceFailureNoAdvance pins that a failed outcome
// write (persistResult) aborts the terminal transition BEFORE any state change:
// the in-memory task stays running and no terminal metric is applied.
func TestTerminalOutcomePersistenceFailureNoAdvance(t *testing.T) {
	l, _ := onDiskLab(t)
	s := liveSession(t, l, "ses_out_fail")
	ctx := context.Background()

	tr := l.newTaskRuntime(s, testDelegateArgs(), false)
	if err := tr.admitQueued(s, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}
	l.registerActive(tr.taskID(), tr, nil)
	if err := tr.toRunning(ctx); err != nil {
		t.Fatalf("toRunning: %v", err)
	}

	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	// toCompleted must fail at persistResult BEFORE the terminal transition.
	perr := tr.toCompleted(ctx, "final output")
	if perr == nil {
		t.Fatal("toCompleted with closed store = nil, want wrapped persistence error")
	}
	if !errors.Is(perr, errTaskPersistence) {
		t.Fatalf("toCompleted error = %v, want wrapped errTaskPersistence", perr)
	}
	if tr.tk.State != task.StateRunning {
		t.Errorf("in-memory state after failed toCompleted = %s, want running", tr.tk.State)
	}
	// persistResult sets the outcome before writing; on failure that in-memory
	// Result must roll back to its prior value (empty), so the in-memory outcome
	// does not advance on a write that never happened.
	if tr.tk.Result != "" {
		t.Errorf("in-memory Result after failed toCompleted = %q, want empty (rolled back)", tr.tk.Result)
	}
	snap := l.metrics.Snapshot()
	if snap.TasksRunning != 1 || snap.TasksCompleted != 0 {
		t.Errorf("metrics after failed toCompleted = running=%d completed=%d, want running=1 completed=0",
			snap.TasksRunning, snap.TasksCompleted)
	}
	if _, ok := l.activeRuntime(tr.taskID()); !ok {
		t.Error("task was unregistered from the active registry despite the failed outcome write")
	}

	// The failure path is symmetric for toFailed (persistResult aborts before the
	// terminal transition).
	fperr := tr.toFailed(ctx, errors.New("boom"))
	if fperr == nil {
		t.Fatal("toFailed with closed store = nil, want wrapped persistence error")
	}
	if !errors.Is(fperr, errTaskPersistence) {
		t.Fatalf("toFailed error = %v, want wrapped errTaskPersistence", fperr)
	}
	if tr.tk.State != task.StateRunning {
		t.Errorf("in-memory state after failed toFailed = %s, want running", tr.tk.State)
	}
	// Mirror the Result rollback: the in-memory Error must roll back to its prior
	// value (empty) because the write never happened.
	if tr.tk.Error != "" {
		t.Errorf("in-memory Error after failed toFailed = %q, want empty (rolled back)", tr.tk.Error)
	}
	snap = l.metrics.Snapshot()
	if snap.TasksFailed != 0 || snap.TasksRunning != 1 {
		t.Errorf("metrics after failed toFailed = failed=%d running=%d, want failed=0 running=1",
			snap.TasksFailed, snap.TasksRunning)
	}
}

// TestRunChildPropagatesTransitionPersistenceError pins that runChild surfaces a
// transition persistence failure (running admission) instead of reporting the
// task as cancelled/failed/completed: a task whose running state could not be
// durably recorded is never treated as successfully run.
func TestRunChildPropagatesTransitionPersistenceError(t *testing.T) {
	l, _ := onDiskLab(t)
	s := liveSession(t, l, "ses_child_fail")
	ctx := context.Background()

	args := testDelegateArgs()
	tr := l.newTaskRuntime(s, args, false)
	if err := tr.admitQueued(s, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}
	l.registerActive(tr.taskID(), tr, nil)

	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	_, err := l.runChild(ctx, tr, args)
	if err == nil {
		t.Fatal("runChild with closed store = nil error, want wrapped persistence error")
	}
	if !errors.Is(err, errTaskPersistence) {
		t.Fatalf("runChild error = %v, want wrapped errTaskPersistence", err)
	}
	if tr.tk.State != task.StateQueued {
		t.Errorf("in-memory state after failed runChild = %s, want queued (never running)", tr.tk.State)
	}
	snap := l.metrics.Snapshot()
	if snap.TasksRunning != 0 || snap.TasksQueued != 1 {
		t.Errorf("metrics after failed runChild = running=%d queued=%d, want running=0 queued=1",
			snap.TasksRunning, snap.TasksQueued)
	}
}

// TestForegroundAdmissionFailureNoGhost pins that a failed foreground queued
// admission (CreateTask fails) leaves NO queued metric/event and NO ghost active
// task behind: runDelegateTask unregisters the fresh runtime and propagates the
// wrapped error.
func TestForegroundAdmissionFailureNoGhost(t *testing.T) {
	l := offlineLab(t, nil)
	s := liveSession(t, l, "ses_fg_adm")
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	_, _, err := s.runDelegateTask(context.Background(), testDelegateArgs(), 0)
	if err == nil {
		t.Fatal("runDelegateTask with closed store = nil error, want wrapped persistence error")
	}
	if !errors.Is(err, errTaskPersistence) {
		t.Fatalf("runDelegateTask error = %v, want wrapped errTaskPersistence", err)
	}
	snap := l.metrics.Snapshot()
	if snap.TasksQueued != 0 {
		t.Errorf("TasksQueued after failed admission = %d, want 0 (no queued metric)", snap.TasksQueued)
	}
	l.mu.Lock()
	active := len(l.active)
	l.mu.Unlock()
	if active != 0 {
		t.Errorf("active registry after failed admission has %d entries, want 0 (no ghost task)", active)
	}
}

// TestBackgroundAdmissionFailureNoGhost pins the background twin: a failed
// queued admission is rolled back (scheduler running/queue maps cleared, claimed
// WaitGroup slot released, timer/registry cleaned by the caller) and reported as
// bgRejected with zero queued metric and zero ghost active task. The WaitGroup
// balance is verified explicitly so no unmatched slot can wedge Lab.Close.
func TestBackgroundAdmissionFailureNoGhost(t *testing.T) {
	l := offlineLab(t, func(c *config.Config) {
		c.MaxBackgroundTasks = 1
		c.MaxQueuedBackgroundTasks = 2
	})
	s := liveSession(t, l, "ses_bg_adm")
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	// handleBackgroundDelegate exercises the REAL admission path: it builds the
	// task runtime, claims the tracked slot, submits and rolls back on failure.
	result := s.handleBackgroundDelegate(0, testDelegateArgs())
	if !strings.Contains(result, "task_rejected") {
		t.Errorf("handleBackgroundDelegate result = %q, want a task_rejected tool error", result)
	}
	snap := l.metrics.Snapshot()
	if snap.TasksQueued != 0 {
		t.Errorf("TasksQueued after failed background admission = %d, want 0", snap.TasksQueued)
	}
	l.mu.Lock()
	active := len(l.active)
	l.mu.Unlock()
	if active != 0 {
		t.Errorf("active registry after failed background admission has %d entries, want 0 (no ghost task)", active)
	}
	if len(l.bg.running) != 0 || len(l.bg.queue) != 0 {
		t.Errorf("scheduler after failed background admission: running=%d queue=%d, want 0/0",
			len(l.bg.running), len(l.bg.queue))
	}
	// The claimed tracked slot must be released by the rollback: the WaitGroup
	// returns to zero immediately (no unmatched Add can wedge Lab.Close).
	done := make(chan struct{})
	go func() { l.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("WaitGroup not balanced after failed background admission (slot leaked)")
	}
}

// TestCancelQueuedPersistenceFailureRetained pins that when the cancelled
// terminal state of a still-queued job cannot be persisted, cancelQueued refuses
// and the job is RETAINED: it stays in the scheduler queue with the queue gauge,
// session bgActive and active registry intact, and no background-cancelled
// synthetic/event is injected. Only a durably recorded cancellation may remove the
// job, release its accounting or report a terminal outcome.
func TestCancelQueuedPersistenceFailureRetained(t *testing.T) {
	l := offlineLab(t, func(c *config.Config) {
		c.MaxBackgroundTasks = 1
		c.MaxQueuedBackgroundTasks = 2
	})
	sid := "ses_cq_fail"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatalf("CreateSession(%s): %v", sid, err)
	}
	s, err := l.newSession(sid)
	if err != nil {
		t.Fatalf("newSession(%s): %v", sid, err)
	}
	l.putSession(sid, s)

	args := testDelegateArgs()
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
		t.Fatalf("admit(queued): %v", err)
	}
	l.bg.mu.Lock()
	l.bg.queue = append(l.bg.queue, job)
	l.bg.mu.Unlock()
	l.registerActive(tr.taskID(), tr, nil)

	// Close the store: the cancelled terminal write must fail deterministically.
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	// The durable cancellation fails, so cancelQueued reports false and RETAINS the
	// job in the queue rather than removing/accounting/injecting a state that never
	// persisted.
	if l.bg.cancelQueued(job.taskID) {
		t.Fatalf("cancelQueued(%s) returned true despite a failed durable write; it must retain", job.taskID)
	}

	// Retained accounting and visibility: the queue gauge, the scheduler queue and
	// session bgActive are all intact (nothing released on a failed write).
	snap := l.metrics.Snapshot()
	if snap.BackgroundQueueDepth != 1 {
		t.Errorf("queue depth after failed cancelQueued = %d, want 1 (retained)", snap.BackgroundQueueDepth)
	}
	if got := s.bgActive.Load(); got != 1 {
		t.Errorf("session bgActive after failed cancelQueued = %d, want 1 (retained)", got)
	}
	l.bg.mu.Lock()
	queued := len(l.bg.queue)
	l.bg.mu.Unlock()
	if queued != 1 {
		t.Errorf("scheduler queue length after failed cancelQueued = %d, want 1 (job not removed)", queued)
	}
	// No synthetic injected: the terminal state never persisted, so no
	// background-cancelled event/message may be fabricated.
	if snap.PendingSessionEvents != 0 {
		t.Errorf("pending session events after failed cancelQueued = %d, want 0 (no synthetic)", snap.PendingSessionEvents)
	}
	// The task stays NONTERMINAL in memory: no terminal persist, no advance.
	if tr.tk.State == task.StateCancelled {
		t.Errorf("in-memory task state advanced to cancelled despite the failed write")
	}
	// Active registry left untouched: a failed terminal write must not unregister.
	if _, ok := l.activeRuntime(tr.taskID()); !ok {
		t.Error("active registry lost the task after the failed cancelled write (must stay active)")
	}
}

// TestTerminalCASFailureRestoresUpdateAcceptance pins the terminal-update
// rollback contract: when the durable terminal transition CAS fails AFTER update
// acceptance has been closed and drained (a selective store failure that lets the
// outcome write succeed but rejects the state CAS), the closure and pending state
// are restored so the nonterminal task is not stranded closed with lost updates.
func TestTerminalCASFailureRestoresUpdateAcceptance(t *testing.T) {
	l, dbPath := onDiskLab(t)
	sid := "ses_term_rollback"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatalf("CreateSession(%s): %v", sid, err)
	}
	s, _ := l.newSession(sid)
	l.putSession(sid, s)
	ctx := context.Background()

	tr := l.newTaskRuntime(s, testDelegateArgs(), false)
	if err := tr.admitQueued(s, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}
	l.registerActive(tr.taskID(), tr, nil)
	if err := tr.toRunning(ctx); err != nil {
		t.Fatalf("toRunning: %v", err)
	}

	// Accept one context update into the pending FIFO so the rollback can be
	// observed (closure and pending restored).
	if err := tr.deliverUpdate(ctx, "alpha"); err != nil {
		t.Fatalf("deliverUpdate: %v", err)
	}
	closesBefore := tr.closed
	pendingBefore := len(tr.pending) // 1

	// Install a selective store trigger: the outcome UPDATE (result/error) succeeds
	// but every task state UPDATE fails — exactly the window where close/drain has
	// already run and the terminal CAS then fails.
	installStateFailureTrigger(t, dbPath)

	perr := tr.toCompleted(ctx, "final")
	if perr == nil {
		t.Fatal("toCompleted with state-CAS failure = nil, want wrapped persistence error")
	}
	if !errors.Is(perr, errTaskPersistence) {
		t.Fatalf("toCompleted error = %v, want wrapped errTaskPersistence", perr)
	}
	// The task stays NONTERMINAL and is NOT stranded closed: update acceptance and
	// the pending FIFO are restored exactly as they stood before the attempt.
	if tr.tk.State != task.StateRunning {
		t.Errorf("in-memory state after failed CAS = %s, want running (nonterminal)", tr.tk.State)
	}
	if tr.closed != closesBefore {
		t.Errorf("closed after failed CAS = %v, want restored %v", tr.closed, closesBefore)
	}
	if len(tr.pending) != pendingBefore {
		t.Errorf("pending after failed CAS = %d, want restored %d", len(tr.pending), pendingBefore)
	}
	// Deliverability restored: a fresh update is accepted after the rollback, so the
	// task is not stranded closed.
	if err := tr.deliverUpdate(ctx, "beta"); err != nil {
		t.Errorf("deliverUpdate after rollback failed: %v (update acceptance must be restored)", err)
	}
}

// TestTerminalCASFailureRestoresUpdateAcceptanceAfterPreClose pins the current
// terminal-rollback contract for runChild's final sequence: runChild closes update
// acceptance (closeUpdates) BEFORE the durable terminal CAS, so on a FAILED
// terminal CAS the captured "wasClosed" is true; the rollback therefore forces
// closed back to false on any failed terminal transition of a still-nonterminal
// task, so delivery is accepted again after the failure. This test explicitly
// pre-closes acceptance (matching runChild) before a forced terminal CAS failure,
// then proves delivery is accepted.
func TestTerminalCASFailureRestoresUpdateAcceptanceAfterPreClose(t *testing.T) {
	l, dbPath := onDiskLab(t)
	sid := "ses_preclose_rollback"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatalf("CreateSession(%s): %v", sid, err)
	}
	s, _ := l.newSession(sid)
	l.putSession(sid, s)
	ctx := context.Background()

	tr := l.newTaskRuntime(s, testDelegateArgs(), false)
	if err := tr.admitQueued(s, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}
	l.registerActive(tr.taskID(), tr, nil)
	if err := tr.toRunning(ctx); err != nil {
		t.Fatalf("toRunning: %v", err)
	}
	// Accept one update while open so the delivery blocker can be exercised.
	if err := tr.deliverUpdate(ctx, "alpha"); err != nil {
		t.Fatalf("deliverUpdate: %v", err)
	}
	// Mirror runChild's final sequence: close acceptance, then drain the pending
	// (which empties the FIFO), so captureUpdates observes wasClosed=true.
	tr.closeUpdates()
	if ups := tr.drainUpdates(); len(ups) != 1 {
		t.Fatalf("drainUpdates after close = %d, want 1", len(ups))
	}

	// Force the terminal CAS to fail after close+drain (the exact failure window
	// the rollback contract must restore).
	installStateFailureTrigger(t, dbPath)

	perr := tr.toCompleted(ctx, "final")
	if perr == nil || !errors.Is(perr, errTaskPersistence) {
		t.Fatalf("toCompleted error = %v, want wrapped errTaskPersistence", perr)
	}
	if tr.tk.State != task.StateRunning {
		t.Errorf("state after failed CAS = %s, want running (nonterminal)", tr.tk.State)
	}
	// The blocker must be released: update acceptance is forced back open even
	// though runChild pre-closed it, so the nonterminal task is not stranded closed.
	if tr.closed {
		t.Error("update acceptance stayed closed after failed terminal CAS despite runChild pre-close; must re-open")
	}
	// Delivery is accepted after the failure: the blocker is gone.
	if err := tr.deliverUpdate(ctx, "beta"); err != nil {
		t.Errorf("deliverUpdate after pre-close rollback failed: %v (acceptance must be restored)", err)
	}
}

// TestFailedCASFailureRestoresUpdateAcceptance pins the symmetric failed path:
// a failed toFailed terminal CAS also restores update acceptance and pending, so a
// failed failure-transition never strands the task closed.
func TestFailedCASFailureRestoresUpdateAcceptance(t *testing.T) {
	l, dbPath := onDiskLab(t)
	sid := "ses_fail_rollback"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatalf("CreateSession(%s): %v", sid, err)
	}
	s, _ := l.newSession(sid)
	l.putSession(sid, s)
	ctx := context.Background()

	tr := l.newTaskRuntime(s, testDelegateArgs(), false)
	if err := tr.admitQueued(s, 0); err != nil {
		t.Fatalf("admitQueued: %v", err)
	}
	l.registerActive(tr.taskID(), tr, nil)
	if err := tr.toRunning(ctx); err != nil {
		t.Fatalf("toRunning: %v", err)
	}
	if err := tr.deliverUpdate(ctx, "alpha"); err != nil {
		t.Fatalf("deliverUpdate: %v", err)
	}

	installStateFailureTrigger(t, dbPath)

	fperr := tr.toFailed(ctx, errors.New("boom"))
	if fperr == nil || !errors.Is(fperr, errTaskPersistence) {
		t.Fatalf("toFailed error = %v, want wrapped errTaskPersistence", fperr)
	}
	if tr.tk.State != task.StateRunning {
		t.Errorf("state after failed toFailed = %s, want running (nonterminal)", tr.tk.State)
	}
	if tr.closed {
		t.Error("update acceptance stayed closed after failed toFailed (must be restored)")
	}
	if len(tr.pending) != 1 {
		t.Errorf("pending after failed toFailed = %d, want restored 1", len(tr.pending))
	}
}

// TestBgShutdownPersistenceFailureRetainsQueue pins the shutdown/drain retention
// contract: shutdown snapshots the queued jobs but leaves queue entries VISIBLE
// until each durable cancellation. When the cancelled terminal state cannot be
// durably recorded, the job is RETAINED — it stays in the scheduler queue with
// the queue gauge, session bgActive and active registry intact and no
// background-cancelled synthetic/event injected — instead of a failed CAS
// silently losing queue visibility.
func TestBgShutdownPersistenceFailureRetainsQueue(t *testing.T) {
	l, _ := onDiskLab(t)
	sid := "ses_bg_shut_fail"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatalf("CreateSession(%s): %v", sid, err)
	}
	s, err := l.newSession(sid)
	if err != nil {
		t.Fatalf("newSession(%s): %v", sid, err)
	}
	l.putSession(sid, s)

	args := testDelegateArgs()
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
		t.Fatalf("admit(queued): %v", err)
	}
	l.bg.mu.Lock()
	l.bg.queue = append(l.bg.queue, job)
	l.bg.mu.Unlock()
	l.registerActive(tr.taskID(), tr, nil)

	// Close the store: the cancelled terminal write during shutdown must fail
	// deterministically, so shutdown must retain the queued entry (never lose
	// queue visibility) and release nothing that was not durably recorded.
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	l.bg.shutdown()

	snap := l.metrics.Snapshot()
	if snap.BackgroundQueueDepth != 1 {
		t.Errorf("queue depth after shutdown with failed durable cancel = %d, want 1 (retained)", snap.BackgroundQueueDepth)
	}
	if got := s.bgActive.Load(); got != 1 {
		t.Errorf("session bgActive after failed shutdown cancel = %d, want 1 (retained)", got)
	}
	l.bg.mu.Lock()
	queued := len(l.bg.queue)
	l.bg.mu.Unlock()
	if queued != 1 {
		t.Errorf("scheduler queue length after failed shutdown cancel = %d, want 1 (visibility retained)", queued)
	}
	if _, ok := l.activeRuntime(tr.taskID()); !ok {
		t.Error("active registry lost the task after failed shutdown cancel (must stay active)")
	}
	if tr.tk.State == task.StateCancelled {
		t.Errorf("in-memory task advanced to cancelled despite failed write during shutdown")
	}
	// No synthetic may be injected for a cancellation that never persisted.
	if snap.PendingSessionEvents != 0 {
		t.Errorf("pending session events after failed shutdown cancel = %d, want 0", snap.PendingSessionEvents)
	}
}

// TestForegroundReconciliationRetainsNonterminalOnFailure pins that a foreground
// delegation whose runChild returns a nonterminal error makes ONE durable
// reconcile-to-failed attempt; when that ALSO fails the task is retained active and
// nonterminal with update acceptance restored, no terminal claim is made, and the
// persistence error is returned to the parent.
func TestForegroundReconciliationRetainsNonterminalOnFailure(t *testing.T) {
	l, dbPath := onDiskLab(t)
	sid := "ses_fg_rec"
	if err := l.store.CreateSession(context.Background(), sid); err != nil {
		t.Fatalf("CreateSession(%s): %v", sid, err)
	}
	s, _ := l.newSession(sid)
	l.putSession(sid, s)

	// Introduce a selective task state-UPDATE failure: admission (INSERT) succeeds,
	// runChild's running admission CAS fails (nonterminal), and the reconcile-to-
	// failed CAS also fails, so the task must be retained nonterminal.
	installStateFailureTrigger(t, dbPath)

	tid, _, err := s.runDelegateTask(context.Background(), testDelegateArgs(), 0)
	if err == nil {
		t.Fatal("runDelegateTask = nil, want wrapped persistence error")
	}
	if !errors.Is(err, errTaskPersistence) {
		t.Fatalf("runDelegateTask error = %v, want wrapped errTaskPersistence", err)
	}

	// No terminal claim: no failed metric and no task.failed event.
	if got := l.metrics.Snapshot().TasksFailed; got != 0 {
		t.Errorf("TasksFailed = %d, want 0 (no terminal claim on failed reconciliation)", got)
	}
	for _, typ := range eventTypes(t, l.store, sid) {
		if typ == "task.failed" {
			t.Errorf("task.failed event persisted despite failed reconciliation")
		}
	}
	// Retained active and nonterminal with update acceptance restored.
	tr, ok := l.activeRuntime(tid)
	if !ok {
		t.Fatal("task was unregistered despite failed reconciliation (must stay active)")
	}
	if tr.tk.State.Terminal() {
		t.Errorf("in-memory task advanced to terminal on failed reconciliation")
	}
	if tr.closed {
		t.Error("update acceptance stayed closed on failed reconciliation (must be restored)")
	}
	if err := tr.deliverUpdate(context.Background(), "still-open"); err != nil {
		t.Errorf("deliverUpdate after failed reconciliation returned %v (acceptance must be restored)", err)
	}
}
