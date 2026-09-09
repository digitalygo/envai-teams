package lab

// Deterministic quality tests for the background scheduler admission and
// run-error handling:
//
//  1. Admission visibility: a candidate must NEVER become visible (queued/running)
//     before its durable admission (CreateTask) succeeds. While admission is
//     blocked, a finishing worker cannot promote/run the candidate; only after the
//     durable success does the candidate become visible exactly once.
//
//  2. Run errors are never discarded: a durably terminal task proceeds to its
//     synthetic; a nonterminal run error is reconciled to failed exactly once, and
//     only a durable reconciliation releases the slot/injects a failure outcome.
//     A store-closed failure stays retained and silent.
//
// All tests are OFFLINE: no provider call is ever made.

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// queueCountUnderMu returns how many times taskID appears in the scheduler queue
// and whether it is in the running map. The caller must NOT hold s.mu.
func queueCountUnderMu(s *bgScheduler, taskID string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, q := range s.queue {
		if q.taskID == taskID {
			n++
		}
	}
	_, running := s.running[taskID]
	return n, running
}

// visibleUnderMu reports the queued count and running flag of a job.
func (s *bgScheduler) visible(taskID string) (int, bool) { return queueCountUnderMu(s, taskID) }

// TestSyntheticGaugeReservedBeforeQueuePublish proves the pending-event gauge is
// incremented before an outcome becomes visible on the actor queue. An unbuffered
// queue makes the publication boundary explicit: while the sender is blocked,
// the gauge already accounts for the pending notification; consuming it balances
// the gauge exactly once.
func TestSyntheticGaugeReservedBeforeQueuePublish(t *testing.T) {
	l := offlineLab(t, nil)
	s, err := l.newSession("synthetic_gauge")
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}
	s.queue = make(chan work)
	job := &bgJob{taskID: "task_synthetic_gauge", session: s}

	oldProcs := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(oldProcs)
	started := make(chan struct{})
	done := make(chan struct{})
	go func() {
		close(started)
		s.injectBackgroundOutcome(job, "background_task.completed", "done")
		close(done)
	}()
	<-started
	// Let the sender run until the unbuffered queue publication blocks.
	runtime.Gosched()
	if got := l.metrics.Snapshot().PendingSessionEvents; got != 1 {
		t.Fatalf("pending gauge before queue receive = %d, want 1", got)
	}
	<-s.queue
	l.metrics.PendingEventsSet(-1)
	<-done
	if got := l.metrics.Snapshot().PendingSessionEvents; got != 0 {
		t.Fatalf("pending gauge after consumption = %d, want 0", got)
	}
}

// TestBackgroundAdmissionBlocksPromotionUntilDurable pins the admission-visibility
// contract point: the candidate is never visible to the scheduler before its durable
// admission succeeds, and a finishing worker cannot promote/run it while admission is
// blocked. After the durable success the candidate becomes visible exactly once.
//
// The test is hook-free: an on-disk SQLite write lock (BEGIN IMMEDIATE on a second
// connection) blocks the candidate's durable CreateTask while submit holds the
// scheduler mutex. We poll s.mu.TryLock() until the blocked submit is detected
// holding the mutex, proving no finishing worker can promote a half-admitted job.
func TestBackgroundAdmissionBlocksPromotionUntilDurable(t *testing.T) {
	// On-disk SQLite so a second connection can hold the write lock and block the
	// candidate's durable admission deterministically, with no in-process hook.
	dbPath := filepath.Join(t.TempDir(), "lab-adm.db")
	cfg := config.Default()
	cfg.OpenRouterAPIKey = "sk-deterministic-test"
	cfg.OpenRouterModel = "test/model"
	cfg.DatabasePath = dbPath
	cfg.ProviderTimeout = time.Second
	cfg.MaxBackgroundTasks = 1
	cfg.MaxQueuedBackgroundTasks = 1
	l, err := New(cfg)
	if err != nil {
		t.Fatalf("lab.New: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })

	sess := l.mkSession("ses_prom_on")
	l.putSession(sess.id, sess)
	if err := l.store.CreateSession(context.Background(), sess.id); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	s := l.bg

	// A finishing worker already occupies the single running slot. Its in-memory
	// task is terminal, so runChild returns an error immediately and execute
	// proceeds straight to finalization/promotion without any provider call.
	fin := l.mkJob(sess, 0)
	fin.tr.tk.State = task.StateCompleted
	s.mu.Lock()
	s.running[fin.taskID] = fin
	s.mu.Unlock()
	// Fin entered the running slot, so account its bgActive; its execute will
	// decrement it again on finalize.
	sess.bgActive.Add(1)

	// Hold the SQLite write lock with a second on-disk connection so the candidate
	// submit blocks on its durable CreateTask INSERT while holding the scheduler
	// mutex — the exact window the admission-ordering contract protects.
	release := beginImmediate(t, dbPath)

	// Submit the candidate: the running slot is full, so it takes the queued path
	// and blocks on the durable admission write while holding s.mu.
	cand := l.mkJob(sess, 1)
	submitDone := make(chan bgOutcome, 1)
	go func() { submitDone <- s.submit(cand) }()

	// Poll until the submit visibly HOLDS the scheduler mutex (blocked on the
	// durable CreateTask). Admission in flight with the mutex held is the
	// deterministic signal that no finishing worker can promote the candidate.
	deadline := time.Now().Add(3 * time.Second)
	for s.mu.TryLock() {
		s.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("submit did not acquire the scheduler mutex while blocked on admission")
		}
		runtime.Gosched()
	}
	// s.mu is now held by the blocked submit; we must NOT unlock it here. The
	// candidate's durable admission is in flight, so no finishing worker can promote
	// it: the finishing worker needs s.mu, which the blocked submit holds.

	// A finishing worker attempts finalization+promotion. It blocks on the mutex
	// held by the in-flight admission, so it cannot promote/run the candidate.
	finStarted := make(chan struct{})
	finDone := make(chan struct{})
	l.startTracked() // balance execute's deferred wg.Done
	go func() {
		close(finStarted)
		s.execute(fin)
		close(finDone)
	}()
	<-finStarted

	// Cancel the candidate so, once promoted, its execute terminalizes quickly and
	// deterministically (no provider call).
	cand.cancel()

	// Release the DB write lock: the candidate's durable INSERT completes, it is
	// admitted and enqueued exactly once, and the finishing worker promotes it.
	release()
	if out := <-submitDone; out != bgQueued {
		t.Fatalf("submit outcome = %v, want bgQueued", out)
	}
	// Durable admission succeeded: the candidate task row now exists.
	if _, err := l.store.GetTask(context.Background(), cand.taskID); err != nil {
		t.Fatalf("candidate not durably admitted after submit: %v", err)
	}
	<-finDone

	// The finishing worker drained the queue and promoted the candidate exactly
	// once. An empty queue proves the candidate became visible exactly once (a
	// double-enqueue would leave a leftover copy because promotion pops one entry).
	if q, _ := s.visible(cand.taskID); q != 0 {
		t.Errorf("candidate duplicated in queue after promotion: %d occurrences, want 0", q)
	}
	// Wait for the promoted candidate to run to a terminal state, leave the
	// running slot, and drain session accounting (promoted exactly once, then
	// finalized once).
	waitForState(t, 3*time.Second, func() bool {
		_, running := s.visible(cand.taskID)
		return !running && sess.bgActive.Load() == 0
	}, "candidate to leave the running slot after promotion")
	tv, err := l.store.GetTask(context.Background(), cand.taskID)
	if err != nil {
		t.Fatalf("GetTask(candidate): %v", err)
	}
	if !tv.State.Terminal() {
		t.Errorf("candidate store state = %s, want terminal after being promoted and run", tv.State)
	}
	// Session accounting drained: the finishing worker's and candidate's synthetic
	// each balance bgActive.
	if got := sess.bgActive.Load(); got != 0 {
		t.Errorf("session bgActive after full round-trip = %d, want 0", got)
	}
}

// TestBackgroundRunErrorReconciledToFailed pins the run-error reconciled path: when
// runChild returns a nonterminal error, the scheduler makes ONE durable
// reconciliation to failed. Only that durable success releases the running slot,
// injects a failure outcome and balances bgActive.
func TestBackgroundRunErrorReconciledToFailed(t *testing.T) {
	l := offlineLab(t, func(c *config.Config) {
		c.MaxBackgroundTasks = 1
		c.MaxQueuedBackgroundTasks = 1
	})
	sid := "ses_rec"
	_ = l.store.CreateSession(context.Background(), sid)
	s, _ := l.newSession(sid)
	l.putSession(sid, s)

	job := l.mkJob(s, 0)
	if err := job.admit(false); err != nil {
		t.Fatalf("admit: %v", err)
	}
	l.bg.mu.Lock()
	l.bg.running[job.taskID] = job
	l.bg.mu.Unlock()

	// Durably move the task to running BEFORE execute, so execute's own running
	// admission is a duplicate transition: runChild's toRunning meets the task
	// already running in both the store and memory, returns the wrapped persistence
	// error, and — because the task is still NONTERMINAL — execute must reconcile
	// it to failed with a working store. This proves the reconciliation path with
	// deterministic store state instead of an injection hook.
	if err := l.store.UpdateTaskState(context.Background(), job.taskID, task.StateQueued, task.StateRunning); err != nil {
		t.Fatalf("pre-move task to running: %v", err)
	}
	job.tr.tk.State = task.StateRunning

	l.startTracked()
	done := make(chan struct{})
	go func() { l.bg.execute(job); close(done) }()
	<-done

	// The task durably reconciles to failed.
	tv, err := l.store.GetTask(context.Background(), job.taskID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if tv.State != task.StateFailed {
		t.Fatalf("reconciled task state = %s, want failed", tv.State)
	}
	// Slot released: the job is no longer in the running map.
	l.bg.mu.Lock()
	_, jobRunning := l.bg.running[job.taskID]
	l.bg.mu.Unlock()
	if jobRunning {
		t.Errorf("reconciled job still in the running map; slot not released")
	}
	// On durable reconciliation a failure synthetic is injected and bgActive is
	// balanced back to zero (admit +1, finalize -1).
	if l.metrics.Snapshot().PendingSessionEvents == 0 {
		t.Errorf("no failure synthetic injected after successful reconciliation")
	}
	if got := s.bgActive.Load(); got != 0 {
		t.Errorf("bgActive after reconciled failure = %d, want 0", got)
	}
}

// TestBackgroundRunErrorUnreconciledRetained pins the run-error unreconciled path:
// when a store-closed runChild error CANNOT be durably reconciled to failed, the
// job is retained in the running map, bgActive/active registry are kept, a
// successor is NOT promoted into its slot, and NO terminal synthetic/event is
// emitted — the failure is silent rather than falsely released.
func TestBackgroundRunErrorUnreconciledRetained(t *testing.T) {
	l, dbPath := onDiskLab(t)
	sid := "ses_unrec"
	_ = l.store.CreateSession(context.Background(), sid)
	s, _ := l.newSession(sid)
	l.putSession(sid, s)

	job := l.mkJob(s, 0)
	if err := job.admit(false); err != nil {
		t.Fatalf("admit: %v", err)
	}
	// A successor queued behind the retained job must never be promoted into its
	// unreconciled slot.
	succ := l.mkJob(s, 1)
	l.bg.mu.Lock()
	l.bg.running[job.taskID] = job
	l.bg.queue = append(l.bg.queue, succ)
	l.bg.mu.Unlock()

	// Close the store: runChild's running admission fails, and the reconciliation
	// write also fails, so the job is retained nonterminal and silent.
	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	l.startTracked()
	done := make(chan struct{})
	go func() { l.bg.execute(job); close(done) }()
	<-done

	// Slot retained: the job stays in the running map, and the successor is not
	// promoted into it.
	l.bg.mu.Lock()
	_, jobRunning := l.bg.running[job.taskID]
	succQueued := len(l.bg.queue) == 1
	l.bg.mu.Unlock()
	if !jobRunning {
		t.Errorf("unreconciled job was released from running; slot must be retained")
	}
	if !succQueued {
		t.Errorf("successor was promoted despite the retained, unreconciled slot")
	}
	// Retained accounting and silence: bgActive kept, active registry kept, no
	// terminal synthetic injected.
	if got := s.bgActive.Load(); got != 1 {
		t.Errorf("bgActive after unreconciled failure = %d, want 1 (retained)", got)
	}
	if _, ok := l.activeRuntime(job.taskID); !ok {
		t.Errorf("active registry lost the unreconciled job")
	}
	if l.metrics.Snapshot().PendingSessionEvents != 0 {
		t.Errorf("terminal synthetic injected despite unreconciled failure (must be silent)")
	}
	// The task stays NONTERMINAL in memory.
	if job.tr.tk.State.Terminal() {
		t.Errorf("in-memory task advanced to terminal on unreconciled failure")
	}
	// Reopen the on-disk store and confirm no task.failed event ever persisted.
	ro, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = ro.Close() }()
	for _, typ := range eventTypes(t, ro, sid) {
		if typ == "task.failed" {
			t.Errorf("task.failed event persisted despite unreconciled failure: %v", eventTypes(t, ro, sid))
		}
	}
}

// waitForState polls cond until it returns true or the timeout elapses.
func waitForState(t *testing.T, timeout time.Duration, cond func() bool, what string) {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if cond() {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("timeout waiting for %s", what)
		case <-ticker.C:
		}
	}
}
