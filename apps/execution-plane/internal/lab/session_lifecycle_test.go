package lab

// Deterministic OFFLINE tests for the session lifecycle hardening:
//
//   A. POST-vs-DELETE linearization and durable delete. A POST that linearizes
//      after deletion begins is refused (non-2xx) and leaves no orphan queue
//      entry; a failed durable delete returns 500 and keeps the session
//      registered/accepting. Synthetic/background injection is routed through the
//      same cancellation-safe enqueue mechanism.
//
//   B. Session lifecycle status persistence. toActiveStatus/toCompletedStatus
//      persist FIRST and only then commit the in-memory completed flag; a failed
//      status write leaves flags unchanged, emits no session.completed event, and
//      stops the actor (cancel) rather than claiming completion.
//
//   C. Core transcript persistence. appendMessage / appendAssistantToolCalls /
//      appendTool persist FIRST and only then mutate in-memory history; a failed
//      write returns a wrapped errSessionPersistence, leaves no false in-memory
//      transcript entry, and propagates to stop the turn/session.
//
// No fake/scripted LLM client and no network.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
	_ "modernc.org/sqlite"
)

// createViaHTTP creates a session through the real HTTP handler and returns the
// registered session object. The actor goroutine is started, mirroring production.
func createViaHTTP(t *testing.T, srv *httptest.Server, chatID string) {
	t.Helper()
	resp, err := http.Post(srv.URL+"/lab/v1/sessions", "application/json",
		strings.NewReader(`{"workspace_id":"w","chat_id":"`+chatID+`"}`))
	if err != nil {
		t.Fatalf("POST create session: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create session = %d, want 201", resp.StatusCode)
	}
}

func httpDelete(t *testing.T, srv *httptest.Server, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, srv.URL+path, nil)
	if err != nil {
		t.Fatalf("DELETE %s: %v", path, err)
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE %s req: %v", path, err)
	}
	defer func() { _ = r.Body.Close() }()
	buf := make([]byte, 256)
	n, _ := r.Body.Read(buf)
	return r.StatusCode, string(buf[:n])
}

// openSecondDB opens a second on-disk SQLite connection to the same database file
// the lab store uses, with the same busy-timeout so it can install deterministic
// failure triggers or hold the write lock. A second connection is safe here: the
// store never writes while a test holds this connection idle, and WAL allows the
// concurrent use needed to install schema objects.
func openSecondDB(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open second sqlite connection: %v", err)
	}
	if _, err := db.Exec(`PRAGMA busy_timeout=10000`); err != nil {
		_ = db.Close()
		t.Fatalf("second connection busy_timeout: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// installMessageFailureTrigger makes every messages INSERT fail by installing a
// BEFORE INSERT trigger with RAISE(ABORT) through a second on-disk connection. It
// reproduces a selective transcript persistence failure while the store stays open
// (so events/messages can still be read back) and needs no injection hook.
func installMessageFailureTrigger(t *testing.T, dbPath string) {
	t.Helper()
	ro := openSecondDB(t, dbPath)
	if _, err := ro.Exec(`CREATE TRIGGER IF NOT EXISTS lab_test_msg_fail
		BEFORE INSERT ON messages
		BEGIN
			SELECT RAISE(ABORT, 'injected message failure');
		END`); err != nil {
		t.Fatalf("create message failure trigger: %v", err)
	}
}

// installStatusFailureTrigger makes every sessions status UPDATE fail by installing
// a BEFORE UPDATE OF status trigger with RAISE(ABORT) through a second on-disk
// connection, reproducing a selective session-status persistence failure while the
// store stays open.
func installStatusFailureTrigger(t *testing.T, dbPath string) {
	t.Helper()
	ro := openSecondDB(t, dbPath)
	if _, err := ro.Exec(`CREATE TRIGGER IF NOT EXISTS lab_test_status_fail
		BEFORE UPDATE OF status ON sessions
		BEGIN
			SELECT RAISE(ABORT, 'injected status failure');
		END`); err != nil {
		t.Fatalf("create status failure trigger: %v", err)
	}
}

// installEventsFailureTrigger makes every events INSERT fail by installing a
// BEFORE INSERT trigger with RAISE(ABORT) through a second on-disk connection,
// reproducing a selective timeline-event persistence failure while the store stays
// open (so events/messages remain readable).
func installEventsFailureTrigger(t *testing.T, dbPath string) {
	t.Helper()
	ro := openSecondDB(t, dbPath)
	if _, err := ro.Exec(`CREATE TRIGGER IF NOT EXISTS lab_test_events_fail
		BEFORE INSERT ON events
		BEGIN
			SELECT RAISE(ABORT, 'injected events failure');
		END`); err != nil {
		t.Fatalf("create events failure trigger: %v", err)
	}
}

// installResourceSampleFailureTrigger makes every resource_samples INSERT fail by
// installing a BEFORE INSERT trigger with RAISE(ABORT) through a second on-disk
// connection, reproducing a selective resource-sample persistence failure while
// the store stays open.
func installResourceSampleFailureTrigger(t *testing.T, dbPath string) {
	t.Helper()
	ro := openSecondDB(t, dbPath)
	if _, err := ro.Exec(`CREATE TRIGGER IF NOT EXISTS lab_test_rs_fail
		BEFORE INSERT ON resource_samples
		BEGIN
			SELECT RAISE(ABORT, 'injected resource sample failure');
		END`); err != nil {
		t.Fatalf("create resource sample failure trigger: %v", err)
	}
}

// installStateFailureTrigger makes every tasks state UPDATE fail by installing a
// BEFORE UPDATE OF state trigger with RAISE(ABORT) through a second on-disk
// connection, reproducing a selective terminal-CAS persistence failure while the
// store stays open. It deliberately does NOT affect outcome (result/error)
// UPDATEs or task INSERTs, so admission and outcome writes still succeed.
func installStateFailureTrigger(t *testing.T, dbPath string) {
	t.Helper()
	ro := openSecondDB(t, dbPath)
	if _, err := ro.Exec(`CREATE TRIGGER IF NOT EXISTS lab_test_state_fail
		BEFORE UPDATE OF state ON tasks
		BEGIN
			SELECT RAISE(ABORT, 'injected state failure');
		END`); err != nil {
		t.Fatalf("create state failure trigger: %v", err)
	}
}

// installDeletedAtFailureTrigger makes every sessions deleted_at UPDATE fail by
// installing a BEFORE UPDATE OF deleted_at trigger with RAISE(ABORT) through a
// second on-disk connection, reproducing a selective session rollback/delete
// failure while session CREATE INSERTs still succeed.
func installDeletedAtFailureTrigger(t *testing.T, dbPath string) {
	t.Helper()
	ro := openSecondDB(t, dbPath)
	if _, err := ro.Exec(`CREATE TRIGGER IF NOT EXISTS lab_test_deleted_at_fail
		BEFORE UPDATE OF deleted_at ON sessions
		BEGIN
			SELECT RAISE(ABORT, 'injected deleted_at failure');
		END`); err != nil {
		t.Fatalf("create deleted_at failure trigger: %v", err)
	}
}

// beginImmediate holds the SQLite write lock with a second on-disk connection so
// the lab store's next write blocks. The DELETE handler sets the deleting marker
// before its durable store delete, so holding the lock makes the DELETE block at
// that exact linearization point after the marker is set. The returned func must
// be called by the test to release the lock and let the in-flight DELETE proceed.
func beginImmediate(t *testing.T, dbPath string) func() {
	t.Helper()
	db := openSecondDB(t, dbPath)
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("pinned second connection: %v", err)
	}
	if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		_ = conn.Close()
		t.Fatalf("begin immediate on second connection: %v", err)
	}
	var released bool
	return func() {
		if released {
			return
		}
		released = true
		_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		_ = conn.Close()
		_ = db.Close()
	}
}

// waitDeleting polls the session's atomic deleting marker until the in-flight
// DELETE sets it (the durable lock-holding delete has begun).
func waitDeleting(t *testing.T, s *session) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(2 * time.Millisecond)
	defer ticker.Stop()
	for {
		if s.deleting.Load() {
			return
		}
		select {
		case <-deadline.C:
			t.Fatal("timeout waiting for the deleting marker")
		case <-ticker.C:
		}
	}
}

// --- A: POST-vs-DELETE linearization and durable delete ---

// TestDoCancelSignalsBeforeJoiningLifecycleReaders proves cancellation cannot
// deadlock behind an enqueue that already holds the lifecycle read lock. The
// context is cancelled before doCancel waits for the exclusive lock, allowing a
// blocked channel send to select ctx.Done and release its reader slot.
func TestDoCancelSignalsBeforeJoiningLifecycleReaders(t *testing.T) {
	l := testLab(t, nil)
	s, err := l.newSession("cancel_join")
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}

	s.lifecycleMu.RLock()
	done := make(chan struct{})
	go func() {
		s.doCancel()
		close(done)
	}()
	select {
	case <-s.ctx.Done():
		// Cancellation is visible even though the writer cannot acquire the lock yet.
	case <-time.After(time.Second):
		s.lifecycleMu.RUnlock()
		t.Fatal("doCancel waited for the write lock before signalling ctx.Done")
	}
	s.lifecycleMu.RUnlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("doCancel did not join the released lifecycle reader")
	}
}

// TestCancelTaskRejectsUpdatesAndPreservesEarlyCancellation proves a task-level
// cancellation closes update acceptance immediately and is not lost when the
// task-specific cancel function is installed after the request.
func TestCancelTaskRejectsUpdatesAndPreservesEarlyCancellation(t *testing.T) {
	l := testLab(t, nil)
	s, err := l.newSession("task_cancel_gate")
	if err != nil {
		t.Fatalf("newSession: %v", err)
	}
	tr := newTaskRuntime(l, s, &task.Task{ID: "task_cancel_gate", SessionID: s.id, State: task.StateQueued})
	l.registerActive(tr.taskID(), tr, nil)
	defer l.unregisterActive(tr.taskID())
	if !l.cancelTask(tr.taskID()) {
		t.Fatal("active task cancellation was not accepted")
	}
	if err := tr.deliverUpdate(context.Background(), "late update"); !errors.Is(err, errUpdateRejected) {
		t.Fatalf("deliverUpdate after cancellation = %v, want errUpdateRejected", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	l.setActiveCancel(tr.taskID(), cancel)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("cancellation requested before setActiveCancel was lost")
	}
}

// TestConcurrentCancelVsEnqueueLinearizes stress-exercises doCancel against
// tryEnqueue under the data race detector: cancellation signals ctx first and
// then joins the lifecycle write lock, so a concurrent read-lock enqueue either
// commits before the join or observes the cancelled context and refuses. A large bounded
// queue ensures no send blocks, so the test cannot deadlock; the assertions verify
// the linearization post-condition on every interleaving.
func TestConcurrentCancelVsEnqueueLinearizes(t *testing.T) {
	l := testLab(t, nil)
	const iters = 200
	for i := 0; i < iters; i++ {
		s := l.mkSession("ses_race_" + itoa(i))
		s.queue = make(chan work, 64)

		var wg sync.WaitGroup
		var accepted atomic.Bool
		wg.Add(2)
		go func() {
			defer wg.Done()
			s.doCancel()
		}()
		go func() {
			defer wg.Done()
			if s.tryEnqueue(work{kind: workUser, content: "x"}) {
				accepted.Store(true)
			}
		}()
		wg.Wait()

		// A true tryEnqueue result means the send committed under the read lock
		// before cancellation linearized; the item must be present exactly once and
		// the session ends cancelled. A false result means it observed the
		// cancellation and refused (no orphan entry).
		if !s.isCancelled() {
			t.Fatalf("iter %d: session not cancelled after doCancel", i)
		}
		if accepted.Load() && len(s.queue) != 1 {
			t.Fatalf("iter %d: tryEnqueue accepted %d item(s), want exactly 1 committed", i, len(s.queue))
		}
		if !accepted.Load() && len(s.queue) != 0 {
			t.Fatalf("iter %d: tryEnqueue refused but %d item(s) enqueued", i, len(s.queue))
		}
	}

	// Deterministic post-condition on a separate fresh session: after doCancel
	// completes, tryEnqueue must always refuse.
	s := l.mkSession("ses_post_cancel")
	s.queue = make(chan work, 8)
	s.doCancel()
	if s.tryEnqueue(work{kind: workUser, content: "y"}) {
		t.Errorf("tryEnqueue succeeded after doCancel completed; must refuse")
	}
}

// TestConcurrentDeleteThenPostRejected pins the linearization contract: a POST
// issued after deletion begins (deleting marker set, durable delete in flight) is
// refused with a non-2xx and leaves NO orphan queue entry, while the in-flight
// DELETE still completes 204 and drops the session only on durable success.
func TestConcurrentDeleteThenPostRejected(t *testing.T) {
	l, dbPath := onDiskLab(t)
	srv := httptest.NewServer(l.Handler())
	defer srv.Close()
	createViaHTTP(t, srv, "ses_lin")

	sess, ok := l.getSessionObj("ses_lin")
	if !ok {
		t.Fatal("session not registered after create")
	}

	// Hold the SQLite write lock with a second on-disk connection so the DELETE's
	// durable store delete blocks AFTER it sets the deleting marker (the exact
	// linearization point). This lets the test deterministically observe
	// "deletion began" and drive a POST into exactly that window, without any
	// in-process injection hook.
	release := beginImmediate(t, dbPath)

	delCode := make(chan int, 1)
	go func() {
		code, _ := httpDelete(t, srv, "/lab/v1/sessions/ses_lin")
		delCode <- code
	}()
	waitDeleting(t, sess) // durable deletion began; deleting marker is set

	// Send the POST while the DELETE holds the lifecycle write lock and the single
	// store connection (blocked on the held BEGIN IMMEDIATE). The POST's store read
	// resolves after deletion, so it can never see a live session past the refusing
	// marker.
	postCode := make(chan int, 1)
	go func() {
		pr, err := http.Post(srv.URL+"/lab/v1/sessions/ses_lin/messages", "application/json",
			strings.NewReader(`{"content":"late"}`))
		if err != nil {
			t.Errorf("POST message: %v", err)
			postCode <- -1
			return
		}
		_ = pr.Body.Close()
		postCode <- pr.StatusCode
	}()

	// Release the write lock so the durable delete completes; the POST must then be
	// refused (non-2xx) and must NOT enqueue.
	release()
	if code := <-delCode; code != http.StatusNoContent {
		t.Errorf("DELETE = %d, want 204", code)
	}
	pc := <-postCode
	if pc >= 200 && pc < 300 {
		t.Fatalf("POST concurrent with deletion = %d, want non-2xx (must never enqueue and return 200)", pc)
	}
	if n := len(sess.queue); n != 0 {
		t.Errorf("orphan queue entry after rejected POST: %d item(s)", n)
	}
	if _, ok := l.getSessionObj("ses_lin"); ok {
		t.Error("session still registered after successful durable delete")
	}
}

// TestConcurrentDuplicateDeleteInProgressConflict pins that a second DELETE while
// the first is still draining is reported non-success (conflict) rather than a
// false 204, and that a DELETE issued after the session is gone is an idempotent
// 204.
func TestConcurrentDuplicateDeleteInProgressConflict(t *testing.T) {
	l, dbPath := onDiskLab(t)
	srv := httptest.NewServer(l.Handler())
	defer srv.Close()
	createViaHTTP(t, srv, "ses_dup")

	sess, ok := l.getSessionObj("ses_dup")
	if !ok {
		t.Fatal("session not registered after create")
	}

	// Hold the write lock so the first DELETE blocks after setting the deleting
	// marker, giving the duplicate DELETE a deterministic in-progress window.
	release := beginImmediate(t, dbPath)
	first := make(chan int, 1)
	go func() { code, _ := httpDelete(t, srv, "/lab/v1/sessions/ses_dup"); first <- code }()
	waitDeleting(t, sess)

	// Duplicate DELETE while the first is still in progress.
	if code, _ := httpDelete(t, srv, "/lab/v1/sessions/ses_dup"); code >= 200 && code < 300 {
		t.Fatalf("duplicate DELETE while in progress = %d, want non-2xx", code)
	}
	release()
	if code := <-first; code != http.StatusNoContent {
		t.Errorf("first DELETE = %d, want 204", code)
	}
	// Once absent, DELETE is an idempotent 204.
	if code, _ := httpDelete(t, srv, "/lab/v1/sessions/ses_dup"); code != http.StatusNoContent {
		t.Errorf("DELETE after session absent = %d, want 204", code)
	}
}

// TestDeleteSessionStoreFailureKeepsSession pins the durable-delete contract: when
// the store delete fails (closed store), DELETE returns a sanitized 500 (never
// 204), does NOT cancel/drop the actor, and clears the deleting marker so the
// session stays registered and accepting.
func TestDeleteSessionStoreFailureKeepsSession(t *testing.T) {
	l, _ := onDiskLab(t)
	srv := httptest.NewServer(l.Handler())
	defer srv.Close()
	createViaHTTP(t, srv, "ses_del_fail")

	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	code, body := httpDelete(t, srv, "/lab/v1/sessions/ses_del_fail")
	if code != http.StatusInternalServerError {
		t.Fatalf("DELETE with closed store = %d, want 500", code)
	}
	if !strings.Contains(body, "store_error") {
		t.Errorf("DELETE failure body %q missing store_error code", body)
	}
	sess, ok := l.getSessionObj("ses_del_fail")
	if !ok {
		t.Fatal("session was dropped from the registry despite failed delete (must stay registered)")
	}
	if sess.deleting.Load() {
		t.Error("deleting marker stayed set after failed delete; session must remain accepting")
	}
	if sess.isCancelled() {
		t.Error("session was cancelled despite a failed durable delete; it must remain accepting")
	}
}

// TestCreateSessionRollbackDeleteFailureReturns500 pins the shutdown-racing
// create rollback contract: when the closing gate rejects a half-created session
// AFTER its durable session row is created, a failing rollback DeleteSession is
// surfaced as a sanitized 500 (never 503) and the orphan durable row is not
// silently ignored.
func TestCreateSessionRollbackDeleteFailureReturns500(t *testing.T) {
	l, dbPath := onDiskLab(t)
	srv := httptest.NewServer(l.Handler())
	defer srv.Close()

	// Make the rollback DeleteSession fail selectively (its UPDATE of deleted_at
	// aborts) while the create INSERT still succeeds: the trigger fires only on
	// deleted_at updates, not on the session INSERT.
	installDeletedAtFailureTrigger(t, dbPath)

	// Reject tracked admission so the half-created session is abandoned and its
	// durable row is rolled back.
	l.beginClose()

	resp, err := http.Post(srv.URL+"/lab/v1/sessions", "application/json",
		strings.NewReader(`{"workspace_id":"w","chat_id":"rollback_orphan"}`))
	if err != nil {
		t.Fatalf("POST create session: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("create-session rollback delete failure = %d, want 500 (not 503)", resp.StatusCode)
	}
	// The orphan durable row is NOT silently ignored: the failed rollback delete
	// leaves it in the store rather than pretending creation simply did not happen.
	ok, err := l.store.SessionExists(context.Background(), "rollback_orphan")
	if err != nil {
		t.Fatalf("SessionExists: %v", err)
	}
	if !ok {
		t.Error("orphan durable session row was removed despite a failed rollback delete")
	}
}

// TestSyntheticInjectionAfterCancellationDropped pins that internal synthetic
// background injection routes through the cancellation-safe enqueue: after the
// session is cancelled, injection is dropped deterministically (never a random
// select onto a ready queue), repeated many times to rule out a flaky winner.
func TestSyntheticInjectionAfterCancellationDropped(t *testing.T) {
	l := testLab(t, nil)
	s := l.mkSession("ses_syn")
	s.cancel() // cancel, not delete

	job := &bgJob{taskID: "t_syn_cancel", session: s}
	for i := 0; i < 50; i++ {
		s.injectBackgroundOutcome(job, "background_task.completed", "noted")
		if n := len(s.queue); n != 0 {
			t.Fatalf("iter %d: synthetic enqueued after cancellation (%d items)", i, n)
		}
		if l.metrics.Snapshot().PendingSessionEvents != 0 {
			t.Fatalf("iter %d: pending-session-event gauge advanced after cancellation", i)
		}
	}
}

// TestPendingSyntheticDrainedOnCancel pins that an enqueue that linearizes BEFORE
// cancellation cannot strand the pending-synthetic gauge: on actor exit
// (cancellation) drainUnconsumed decrements the gauge once for every unconsumed
// synthetic item, while queued user items (which carry no gauge) are not counted.
func TestPendingSyntheticDrainedOnCancel(t *testing.T) {
	l := testLab(t, nil)
	s := l.mkSession("ses_drain_gauge")
	l.putSession(s.id, s)

	job := &bgJob{taskID: "t_drain", session: s}
	// Enqueue synthetic items BEFORE cancellation: each increments the gauge and
	// sits unconsumed in the queue.
	s.injectBackgroundOutcome(job, "background_task.completed", "n1")
	s.injectBackgroundOutcome(job, "background_task.completed", "n2")
	if got := l.metrics.Snapshot().PendingSessionEvents; got != 2 {
		t.Fatalf("PendingSessionEvents after 2 synthetic enqueues = %d, want 2", got)
	}
	// A user item (not gauge-bearing) also queued before cancellation.
	s.queue <- work{kind: workUser, content: "u"}

	// Cancel, then drain on actor exit: the two unconsumed synthetic items must
	// release the gauge exactly once each (back to 0), the user item not counted.
	s.doCancel()
	s.drainUnconsumed()
	if got := l.metrics.Snapshot().PendingSessionEvents; got != 0 {
		t.Errorf("PendingSessionEvents after drain = %d, want 0 (gauge stranded)", got)
	}
	if n := len(s.queue); n != 0 {
		t.Errorf("queue not drained on actor exit: %d items remain", n)
	}
}

// TestCloseStyleCancelNoPendingGaugeStrand stress-exercises (under -race) the
// Close cancellation contract: Lab.Close cancels every registered session via
// doCancel, which signals the context and then joins the exclusive lifecycle
// gate. A concurrent synthetic enqueue (the gauge-bearing background injection) either
// commits under its read lock before the cancellation linearizes — and is then
// released by the actor's drainUnconsumed — or observes the cancellation and
// refuses while rolling back its gauge reservation. Either way no post-cancel enqueue can
// strand a PendingEvents gauge. This runs the same doCancel/tryEnqueue/drain
// sequence Close performs, across many interleavings.
func TestCloseStyleCancelNoPendingGaugeStrand(t *testing.T) {
	l := testLab(t, nil)
	const iters = 50
	for i := 0; i < iters; i++ {
		s := l.mkSession("ses_close_gauge_" + itoa(i))
		s.queue = make(chan work, 4)
		l.putSession(s.id, s)

		job := &bgJob{taskID: "t_g", session: s}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			s.doCancel() // Close's per-session cancellation-and-join path
		}()
		go func() {
			defer wg.Done()
			// Synthetic enqueue: reserves the gauge before publish and rolls it back on refusal.
			s.injectBackgroundOutcome(job, "background_task.completed", "x")
		}()
		wg.Wait()

		// Simulate the actor exit drain: any committed synthetic releases the gauge
		// exactly once; a refused enqueue rolls back its reservation. Either way the gauge
		// must return to 0 — no stranded pending-synthetic gauge.
		s.drainUnconsumed()
		if got := l.metrics.Snapshot().PendingSessionEvents; got != 0 {
			t.Fatalf("iter %d: PendingEvents stranded = %d after cancel+drain", i, got)
		}
	}
}

// TestCloseCancelsRegisteredSessions pins the Close integration: Close cancels
// every registered session through doCancel (context cancellation plus lifecycle
// join) before closing the store, so no registered session survives Close uncancelled. It also
// confirms the pending-synthetic gauge stays at zero across a Close with no
// in-flight synthetic work (no phantom gauge).
func TestCloseCancelsRegisteredSessions(t *testing.T) {
	l := offlineLab(t, nil)
	const n = 5
	var sessions []*session
	for i := 0; i < n; i++ {
		sid := "ses_close_" + itoa(i)
		if err := l.store.CreateSession(context.Background(), sid); err != nil {
			t.Fatalf("CreateSession(%s): %v", sid, err)
		}
		s, err := l.newSession(sid)
		if err != nil {
			t.Fatalf("newSession(%s): %v", sid, err)
		}
		l.putSession(sid, s)
		sessions = append(sessions, s)
	}

	if err := l.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	for _, s := range sessions {
		if !s.isCancelled() {
			t.Errorf("session %s not cancelled after Close", s.id)
		}
	}
	if got := l.metrics.Snapshot().PendingSessionEvents; got != 0 {
		t.Errorf("PendingSessionEvents after Close = %d, want 0", got)
	}
}

// --- B: session lifecycle status persistence ---

func sessionRow(t *testing.T, l *Lab, id string) {
	t.Helper()
	if err := l.store.CreateSession(context.Background(), id); err != nil {
		t.Fatalf("CreateSession(%s): %v", id, err)
	}
}

// TestToCompletedStatusClosedStoreNoCommit pins that a failed completed-status
// write leaves the in-memory completed flag unchanged and returns a wrapped
// errSessionPersistence: completion is never claimed in memory before the durable
// write succeeds.
func TestToCompletedStatusClosedStoreNoCommit(t *testing.T) {
	l, dbPath := onDiskLab(t)
	sessionRow(t, l, "ses_co_closed")
	sess := l.mkSession("ses_co_closed")
	sess.engaged.Store(true)
	sess.completed.Store(false)

	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	err := sess.toCompletedStatus()
	if err == nil {
		t.Fatal("toCompletedStatus with closed store = nil error, want wrapped errSessionPersistence")
	}
	if !errors.Is(err, errSessionPersistence) {
		t.Fatalf("toCompletedStatus error = %v, want wrapped errSessionPersistence", err)
	}
	if sess.completed.Load() {
		t.Error("completed flag advanced to true despite failed write (must stay false)")
	}
	// No session.completed event may have been emitted (never reached on failure).
	ro, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = ro.Close() }()
	for _, typ := range eventTypes(t, ro, "ses_co_closed") {
		if typ == "session.completed" {
			t.Errorf("session.completed event persisted despite failed status write")
		}
	}
}

// TestToActiveStatusClosedStoreKeepsCompletedFlag pins the symmetric active path:
// when the active write fails, the in-memory completed flag is left unchanged
// (still completed), so the session never proceeds on a false active state.
func TestToActiveStatusClosedStoreKeepsCompletedFlag(t *testing.T) {
	l, _ := onDiskLab(t)
	sessionRow(t, l, "ses_ac_closed")
	sess := l.mkSession("ses_ac_closed")
	sess.completed.Store(true) // session currently completed in memory

	if err := l.store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	err := sess.toActiveStatus()
	if err == nil {
		t.Fatal("toActiveStatus with closed store = nil error, want wrapped errSessionPersistence")
	}
	if !errors.Is(err, errSessionPersistence) {
		t.Fatalf("toActiveStatus error = %v, want wrapped errSessionPersistence", err)
	}
	if !sess.completed.Load() {
		t.Error("completed flag was cleared despite failed active-status write (must stay completed)")
	}
}

// TestSettleStatusFailureCancelsSession pins that when the completed-status write
// fails (selective store failure), settle cancels the actor instead of claiming a
// completion, leaves the completed flag false and emits no session.completed event.
func TestSettleStatusFailureCancelsSession(t *testing.T) {
	l, dbPath := onDiskLab(t)
	installStatusFailureTrigger(t, dbPath)
	sessionRow(t, l, "ses_settle")
	sess := l.mkSession("ses_settle")
	sess.engaged.Store(true) // actor idle with no work and no background tasks

	sess.settle()

	if !sess.isCancelled() {
		t.Error("session was not cancelled after a failed completed-status write (must stop, not claim completion)")
	}
	if sess.completed.Load() {
		t.Error("completed flag advanced despite failed status write")
	}
	// Store is open (selective trigger failure): confirm no session.completed event.
	for _, typ := range eventTypes(t, l.store, "ses_settle") {
		if typ == "session.completed" {
			t.Errorf("session.completed event emitted despite failed status write")
		}
	}
}

// --- C: core transcript persistence ---

// TestAppendMessageFailureNoHistoryMutation pins that appendMessage persists FIRST
// and only mutates in-memory history on durable success: a failed write returns a
// wrapped errSessionPersistence and leaves no false in-memory or stored entry.
func TestAppendMessageFailureNoHistoryMutation(t *testing.T) {
	l, dbPath := onDiskLab(t)
	installMessageFailureTrigger(t, dbPath)
	sess := l.mkSession("ses_msg_fail")

	err := sess.appendMessage(provider.RoleUser, "hello", false, nil, nil)
	if err == nil || !errors.Is(err, errSessionPersistence) {
		t.Fatalf("appendMessage error = %v, want wrapped errSessionPersistence", err)
	}
	if len(sess.history) != 0 {
		t.Errorf("in-memory history mutated despite failed write: %d entries", len(sess.history))
	}
	msgs, err := l.store.ListMessages(context.Background(), sess.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Errorf("persisted messages = %d, want 0 (no false row)", len(msgs))
	}
}

// TestAppendAssistantToolCallsFailureNoHistoryMutation pins the assistant tool-call
// transcript twin.
func TestAppendAssistantToolCallsFailureNoHistoryMutation(t *testing.T) {
	l, dbPath := onDiskLab(t)
	installMessageFailureTrigger(t, dbPath)
	sess := l.mkSession("ses_ac_fail")

	err := sess.appendAssistantToolCalls("[tool_calls]", []provider.ToolCall{
		{ID: "c1", Name: toolReadFile, Type: "function", Arguments: json.RawMessage(`{}`)},
	})
	if err == nil || !errors.Is(err, errSessionPersistence) {
		t.Fatalf("appendAssistantToolCalls error = %v, want wrapped errSessionPersistence", err)
	}
	if len(sess.history) != 0 {
		t.Errorf("in-memory history mutated despite failed write: %d entries", len(sess.history))
	}
}

// TestAppendToolFailureNoHistoryMutation pins the tool-result transcript twin.
func TestAppendToolFailureNoHistoryMutation(t *testing.T) {
	l, dbPath := onDiskLab(t)
	installMessageFailureTrigger(t, dbPath)
	sess := l.mkSession("ses_tool_fail")

	ci := 0
	err := sess.appendTool("c1", "result", &ci)
	if err == nil || !errors.Is(err, errSessionPersistence) {
		t.Fatalf("appendTool error = %v, want wrapped errSessionPersistence", err)
	}
	if len(sess.history) != 0 {
		t.Errorf("in-memory history mutated despite failed write: %d entries", len(sess.history))
	}
}

// TestHandleUserTranscriptFailureCancelsSession pins that handle propagates a
// failed core transcript write: it cancels/stop the session rather than continuing
// with in-memory-only history, leaving no false history entry.
func TestHandleUserTranscriptFailureCancelsSession(t *testing.T) {
	l, dbPath := onDiskLab(t)
	installMessageFailureTrigger(t, dbPath)
	sess := l.mkSession("ses_handle_fail")

	sess.handle(work{kind: workUser, content: "hi"})
	if !sess.isCancelled() {
		t.Error("session was not cancelled after a failed user-message write (must stop the turn/session)")
	}
	if len(sess.history) != 0 {
		t.Errorf("in-memory history mutated despite failed write: %d entries", len(sess.history))
	}
}

// TestExecuteParentToolsFailureStopsTurn pins that executeParentTools propagates a
// failed appendTool write (returning a wrapped errSessionPersistence) so the parent
// loop can stop the turn instead of continuing with in-memory-only tool results.
func TestExecuteParentToolsFailureStopsTurn(t *testing.T) {
	l, dbPath := onDiskLab(t)
	installMessageFailureTrigger(t, dbPath)
	sess := l.mkSession("ses_exec_fail")

	calls := []provider.ToolCall{
		{ID: "c0", Name: toolReadFile, Type: "function", Arguments: json.RawMessage(`{"path":"/r/x"}`)},
	}
	err := sess.executeParentTools(context.Background(), calls)
	if err == nil || !errors.Is(err, errSessionPersistence) {
		t.Fatalf("executeParentTools error = %v, want wrapped errSessionPersistence", err)
	}
	if len(sess.history) != 0 {
		t.Errorf("in-memory history mutated despite failed write: %d entries", len(sess.history))
	}
}
