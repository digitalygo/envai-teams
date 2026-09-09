package lab

import (
	"context"
	"sync"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/msg"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// bgOutcome is the synchronous result of submitting a background delegation.
type bgOutcome int

const (
	bgRunning  bgOutcome = iota // admitted and started immediately
	bgQueued                    // admitted into the bounded queue
	bgRejected                  // beyond active+queue capacity -> explicit rejection
	bgUpdated                   // same task_id already active -> context update, no new child
)

// bgJob is one pending or running background child task in the bounded worker
// pool. Its child context is derived from the session context so session
// cancellation propagates, and it carries its own cancel func for task-level
// cancellation. Parent and children are goroutines of the single lab process.
type bgJob struct {
	taskID    string
	callIndex int
	session   *session
	delegate  delegateArgs
	tr        *taskRuntime
	childCtx  context.Context
	cancel    context.CancelFunc
}

// bgScheduler is the fixed worker pool for background tasks with FIXED worker
// semantics: at most MaxBackgroundTasks child goroutines run concurrently and at
// most MaxQueuedBackgroundTasks wait in a FIFO queue behind them. A running slot
// is released only when the child finishes; the first queued job is then promoted
// into that slot, so the number of live child goroutines is always bounded by
// maxRunning. Anything beyond active+queue is rejected explicitly with a
// task.rejected event carrying call_index and reason — never a ghost task. All
// queue/running mutations happen under mu, so admission, promotion and
// cancellation never race.
type bgScheduler struct {
	l          *Lab
	maxRunning int
	maxQueued  int
	mu         sync.Mutex
	running    map[string]*bgJob // taskID -> currently executing
	queue      []*bgJob          // FIFO bounded queue
	// closed is set once by shutdown; it rejects new work and prevents queued
	// promotion, so no background goroutine is launched after Close begins.
	closed bool
}

// active reports whether a task id is already running or queued.
func (s *bgScheduler) active(taskID string) bool {
	if _, ok := s.running[taskID]; ok {
		return true
	}
	for _, q := range s.queue {
		if q.taskID == taskID {
			return true
		}
	}
	return false
}

// submit admits a background job synchronously. It returns running/queued for
// admitted jobs (after persisting the queued task and emitting task.queued),
// bgUpdated for a same-task_id active job, or bgRejected when beyond capacity.
// The returned outcome decides the tool result the parent sees. A failed queued
// admission (the store could not persist the row) is rolled back — the claimed
// WaitGroup/tracked slot and the running/queue map entry are released — and
// reported as bgRejected so no ghost active task, queued metric/event or
// unmatched scheduler slot is left behind.
func (s *bgScheduler) submit(job *bgJob) bgOutcome {
	s.mu.Lock()
	// Reject new work once the scheduler shuts down OR the Lab closing starts.
	// The isClosing check is the key one for queued admission: the running path
	// also gates through startTracked below, but a queued job would otherwise be
	// accepted and later cancelled by shutdown instead of being rejected up front.
	if s.closed || s.l.isClosing() {
		s.mu.Unlock()
		return bgRejected
	}
	if s.active(job.taskID) {
		s.mu.Unlock()
		return bgUpdated
	}
	switch {
	case len(s.running) < s.maxRunning:
		// Claim the tracked-goroutine slot first (still under mu so a promotion can
		// never observe a half-admitted running slot). This routes through the
		// single Lab.Close lifecycle gate: if a shutdown is already underway,
		// startTracked rejects the Add and the admission is refused (nothing
		// persisted). The scheduler mutex is held across the short durable
		// admission write — lock ordering is safe: admission takes only the store
		// mutex and atomic gauges, never the scheduler mutex in reverse; terminal
		// writes always run OUTSIDE s.mu.
		if !s.l.startTracked() {
			s.mu.Unlock()
			return bgRejected
		}
		// Durable admission BEFORE scheduler visibility: only once the queued row
		// durably exists does the job become visible in the running map and are its
		// bgActive/queued gauges applied.
		if err := job.admit(false); err != nil {
			// The queued row could not be durably persisted: release the claimed
			// tracked slot and refuse. Nothing enters the running map, no
			// gauge/event applied (admit accounts nothing on failure), and the caller
			// unregisters the fresh runtime — no ghost row/metric/event/map/active
			// task is left behind.
			s.l.wg.Done()
			s.mu.Unlock()
			return bgRejected
		}
		s.running[job.taskID] = job
		s.mu.Unlock()
		go s.execute(job)
		return bgRunning
	case len(s.queue) < s.maxQueued:
		// Durable admission BEFORE queue visibility: only once the queued row
		// durably exists is the job appended to the FIFO queue (under the same
		// hold of s.mu), so a finishing worker promoting from the queue can never
		// claim a job whose admission is still in flight. The gauge/bgActive are
		// applied inside admit only after the durable create succeeds.
		if err := job.admit(true); err != nil {
			// The queued row could not be durably persisted: nothing enqueued,
			// no gauge/event applied (admit accounts nothing on failure), and the
			// caller unregisters the fresh runtime — no ghost row/metric/event/
			// map/active task is left behind.
			s.mu.Unlock()
			return bgRejected
		}
		s.queue = append(s.queue, job)
		s.mu.Unlock()
		return bgQueued
	default:
		s.mu.Unlock()
		// Explicit rejection with a structured payload; NO task record is created.
		payload := jsonStr(map[string]any{
			"call_index": job.callIndex,
			"reason":     "background capacity reached (running+queued = full)",
		})
		s.l.appendEvent(job.session.id, "", "task.rejected", payload)
		return bgRejected
	}
}

// admit persists the queued task and its starting event/metrics. isQueued marks
// that the job occupies a background-queue slot (increments the queue gauge). It
// returns an error when the queued row could not be persisted; on error NO queued
// metric/event/gauge/slot accounting is applied (admitQueued persists first).
func (j *bgJob) admit(isQueued bool) error {
	s := j.session
	if err := j.tr.admitQueued(s, j.callIndex); err != nil {
		return err
	}
	if isQueued {
		s.lab.metrics.BackgroundQueueSet(1)
	}
	s.bgActive.Add(1)
	return nil
}

// execute runs the child and then finalizes the job, promoting the next queued
// job to a running slot when one frees (fixed-worker semantics: a slot is only
// reused once its child stops). The runChild error is NEVER discarded: if it
// returns while the task is not durably terminal, one durable reconciliation to
// failed is attempted; only a durable terminal task may release the scheduler
// slot/bgActive and inject a failure outcome.
func (s *bgScheduler) execute(job *bgJob) {
	defer s.l.wg.Done()
	_, runErr := s.l.runChild(job.childCtx, job.tr, job.delegate)
	// Release the child's per-task timeout timer now that the task is done, so a
	// completed task never leaks a live cancellation timer until its timeout.
	job.cancel()

	// Never discard runChild's error. A normal terminal run (nil error, or an error
	// returned after a durable terminal transition — completed/failed/cancelled)
	// proceeds to the matching synthetic. If runChild returned while the task is
	// NOT durably terminal, attempt ONE durable reconciliation to failed under a
	// cleanup context.
	if runErr != nil && !job.tr.tk.State.Terminal() {
		cctx, ccancel := s.l.cleanupCtx()
		rerr := job.tr.reconcileFailed(cctx, runErr)
		ccancel()
		if rerr != nil {
			// Reconciliation ALSO failed (e.g. the store is closed). Retain the job in
			// the running map, keep bgActive and the active registry untouched, emit NO
			// terminal synthetic/event, and do NOT promote another job into this slot.
			// The slot stays occupied until the task is durably terminal, so no false
			// completion/failure is ever reported and no work is over-admitted.
			return
		}
	}

	var next *bgJob
	var drain []*bgJob
	s.mu.Lock()
	delete(s.running, job.taskID)
	if s.closed {
		// When shutdown occurs, terminalize any stragglers left queued, but never
		// promote a new goroutine (avoids Add-after-Wait and starting work after
		// Close). shutdown() normally drains the queue; this is a safety net for an
		// execute that wins mu first. Leave the queue entries VISIBLE so cancelQueued
		// can remove each exactly once on durable success (and retain it on failure).
		drain = append(drain, s.queue...)
	} else if len(s.queue) > 0 && s.l.startTracked() {
		// A queued job can be promoted while the lab is still open. startTracked
		// already claims (increments) the WaitGroup slot under mu, so the promoted
		// goroutine is tracked strictly before any Wait that shutdown could gate.
		next = s.queue[0]
		s.queue = s.queue[1:]
		s.running[next.taskID] = next
		s.l.metrics.BackgroundQueueSet(-1)
	} else if len(s.queue) > 0 {
		// Closing starts between the closed-check and the promotion attempt: stop
		// promoting and let each queued job be durably cancelled instead of starting
		// new work after Close. Entries stay visible so cancelQueued removes each
		// exactly once on durable success and retains it on failure.
		drain = append(drain, s.queue...)
	}
	s.mu.Unlock()
	if next != nil {
		go s.execute(next)
	}
	for _, q := range drain {
		// Cancel through the normal durable path: on success the job is removed from
		// the queue, its gauges released and its synthetic injected exactly once; on
		// failure the queue entry, gauge, bgActive and active registry stay intact.
		// cancelQueued also releases the queued job's WithTimeout timer.
		s.cancelQueued(q.taskID)
	}
	// Deliver the synthetic outcome (or suppress it on session cancellation).
	job.session.enqueueBackgroundOutcome(job)
}

// removeFromQueue removes the first occurrence of taskID from the bounded FIFO
// queue and reports how many occurrences it removed (0 or 1). The caller must
// hold s.mu.
func (s *bgScheduler) removeFromQueue(taskID string) int {
	for i, q := range s.queue {
		if q.taskID == taskID {
			s.queue = append(s.queue[:i], s.queue[i+1:]...)
			return 1
		}
	}
	return 0
}

// shutdown begins scheduler shutdown: it rejects new work, cancels every running
// job (they terminalize in their own execute), and terminalizes every queued job
// through the normal durable cancel path. It is idempotent and must be called by
// Lab.Close BEFORE it waits on wg, so no queued job is promoted and no background
// goroutine is launched after Close begins.
//
// The queued jobs are snapshot INSIDE the scheduler mutex but each is terminalized
// OUTSIDE it (after unlock) via cancelQueued: terminalization and the synthetic
// injection do SQLite writes and a potentially-blocking bounded enqueue into the
// session actor queue, so the scheduler mutex is never held over them. The queue
// entries stay VISIBLE until each durable cancellation: cancelQueued removes a job
// from the queue, releases its gauge/bgActive and injects its synthetic exactly
// once on durable success, and leaves the queue/gauge/bgActive/active registry
// intact on a failed CAS — so a shutdown that cannot durably record a queued
// cancellation never loses queue visibility nor fabricates a terminal outcome.
// Because removal is exactly-once, a concurrent execute drain overlapping this
// snapshot cannot double-remove a job.
func (s *bgScheduler) shutdown() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	// Snapshot the running jobs (cancel them; each execute terminalizes on exit)
	// and snapshot the queued jobs under the lock WITHOUT clearing the queue, so
	// concurrent readers never see new work (submit/execute gate on s.closed) and
	// every queued entry stays visible until its durable cancellation.
	running := make([]*bgJob, 0, len(s.running))
	for _, job := range s.running {
		running = append(running, job)
	}
	queued := append([]*bgJob(nil), s.queue...)
	s.mu.Unlock()

	// Cancel every running job: its execute will terminalize it and decrement
	// bgActive/queue gauges on the way out.
	for _, job := range running {
		job.cancel()
	}
	// Terminalize every queued job OUTSIDE the scheduler mutex through the normal
	// cancelQueued path: it persists the cancelled terminal state (SQLite write),
	// injects the synthetic background-cancelled outcome (bounded enqueue that may
	// block), and removes/decrements/injects exactly once on durable success while
	// retaining everything on failure.
	for _, job := range queued {
		s.cancelQueued(job.taskID)
	}
}

// cancelQueued removes a still-queued (not yet running) background job from the
// queue and terminalizes it immediately, so a queued task cancellation never waits
// for the currently-running predecessor nor starts a provider call. It holds the
// scheduler mutex across the short durable cancellation CAS (lock order is safe:
// toCancelled takes only the store mutex, never the scheduler mutex in reverse),
// so a finishing worker cannot promote the job while its cancellation is being
// reported. It returns true only when the job is in the queue AND its cancelled
// terminal state committed durably (removed exactly once, gauges released, outcome
// injected). It returns false when the task is not in the queue (it may be running
// or unknown — the running case is handled by context cancellation within
// execute/runChild) or when the durable cancellation failed: on a persistence
// failure the job is RETAINED in the queue with the queue gauge, session bgActive
// and active registry intact, and no cancellation is reported.
func (s *bgScheduler) cancelQueued(taskID string) bool {
	s.mu.Lock()
	var job *bgJob
	for _, q := range s.queue {
		if q.taskID == taskID {
			job = q
			break
		}
	}
	if job == nil {
		s.mu.Unlock()
		return false
	}
	// Release the queued job's WithTimeout timer without waiting for it to fire.
	job.cancel()
	// Durable CAS while holding the scheduler mutex: no promotion can race the
	// cancellation being durably recorded.
	if err := job.tr.toCancelled(context.Background()); err != nil {
		// The cancelled terminal state could not be durably recorded: retain the job
		// in the queue with the gauge/bgActive/active registry intact and inject no
		// outcome — a terminal state that never persisted must never be reported.
		s.mu.Unlock()
		return false
	}
	// Durable success: remove the job from the queue exactly once and release its
	// queue gauge; then release bgActive and inject the synthetic OUTSIDE the lock
	// (the bounded enqueue may block).
	s.removeFromQueue(taskID)
	s.l.metrics.BackgroundQueueSet(-1)
	s.mu.Unlock()
	// Queue the terminal notification before releasing bgActive so the actor can
	// never observe an idle session while this accepted outcome is still pending.
	job.session.injectBackgroundOutcome(job, "background_task.cancelled", msg.BackgroundCancelled(job.taskID))
	job.session.bgActive.Add(-1)
	return true
}

// injectBackgroundOutcome builds and injects the synthetic notification for a
// finished background task, WITHOUT touching bgActive (the caller owns that
// decrement). A cancelled/deleted session suppresses the positive injection;
// otherwise the synthetic is enqueued (bounded) through the same cancellation-safe
// mechanism as user enqueue (tryEnqueue), so it can never randomly select a ready
// queue after cancellation/deletion began; it is dropped only when the session is
// being deleted or its context is already done.
func (s *session) injectBackgroundOutcome(job *bgJob, evType, msgText string) {
	s.lab.appendEvent(s.id, job.taskID, evType, "")
	item := work{kind: workSynthetic, content: msgText, taskID: job.taskID}
	// Reserve the gauge before publishing the queue item. On an unbuffered or
	// immediately-consumed queue the actor may handle the item before the sender
	// resumes; incrementing after the send would let its decrement clamp at zero
	// and then strand a false positive. Roll the reservation back when enqueue is
	// refused by cancellation/deletion.
	s.lab.metrics.PendingEventsSet(1)
	if !s.tryEnqueue(item) {
		s.lab.metrics.PendingEventsSet(-1)
	}
}

// enqueueBackgroundOutcome renders the synthetic background notification for the
// finished child, injects it into the session's bounded actor queue (waking the
// parent) and emits the background_* event. The bounded enqueue strictly precedes
// the bgActive decrement, so the actor can never observe zero background work until
// the synthetic is already queued (no lost completion). A cancelled session
// suppresses the positive injection; a task-cancelled child injects a cancelled
// notification. The actor stays alive here — processedBackground creates no
// actor-side exit; the actor is a persistent process until DELETE/Close.
func (s *session) enqueueBackgroundOutcome(job *bgJob) {
	tk := job.tr.tk
	var msgText, evType string
	switch tk.State {
	case task.StateCompleted:
		msgText = msg.BackgroundCompleted(tk.ID, job.delegate.Description, tk.Result)
		evType = "background_task.completed"
	case task.StateFailed:
		msgText = msg.BackgroundFailed(tk.ID, errorFromString(tk.Error))
		evType = "background_task.failed"
	case task.StateCancelled:
		msgText = msg.BackgroundCancelled(tk.ID)
		evType = "background_task.cancelled"
	default:
		// Non-terminal task (should not normally happen): release the slot without
		// injecting anything, so bgActive can never leak.
		s.bgActive.Add(-1)
		return
	}
	s.injectBackgroundOutcome(job, evType, msgText)
	s.bgActive.Add(-1)
}

// handleBackgroundDelegate is the parent-tool path for a NEW background
// delegation. It builds the child task (registered active), derives a cancellable
// child context from the session context, and submits it to the bounded worker
// pool. It returns an immediate acknowledgment tool result (running/queued) or a
// structured rejection error when capacity is full. On rejection/updated the just-
// created task runtime is unregistered so no ghost task is left in the active
// registry.
func (s *session) handleBackgroundDelegate(callIndex int, a delegateArgs) string {
	if !supportedSubagentTypes[a.SubagentType] {
		return structuredToolError("unknown_agent", "unknown agent type: "+a.SubagentType)
	}
	tr := s.lab.newTaskRuntime(s, a, true)
	childCtx, cancel := context.WithTimeout(s.ctx, s.lab.cfg.ChildTimeout)
	s.lab.setActiveCancel(tr.taskID(), cancel)

	job := &bgJob{
		taskID:    tr.taskID(),
		callIndex: callIndex,
		session:   s,
		delegate:  a,
		tr:        tr,
		childCtx:  childCtx,
		cancel:    cancel,
	}
	outcome := s.lab.bg.submit(job)
	switch outcome {
	case bgRunning, bgQueued:
		return msg.BackgroundRunning(job.taskID)
	case bgUpdated:
		// A fresh task id can never collide with an active one, but keep this
		// defensive: do not leave a ghost active task behind.
		cancel()
		s.lab.unregisterActive(tr.taskID())
		return msg.BackgroundUpdated()
	case bgRejected:
		cancel()
		s.lab.unregisterActive(tr.taskID())
		return structuredToolError("task_rejected", "background capacity reached (running + queued slots full)")
	}
	cancel()
	s.lab.unregisterActive(tr.taskID())
	return structuredToolError("task_rejected", "background delegation not admitted")
}
