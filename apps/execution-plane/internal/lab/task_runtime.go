package lab

import (
	"context"
	"fmt"
	"sync"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/task"
)

// taskRuntime wraps a persisted lab task with the session it belongs to and the
// per-task context-update delivery state. It serializes all state transitions:
// each one CASes the persisted state via the store, adjusts the metrics gauges,
// records a resource sample and emits the matching timeline event. Context
// updates are accepted into a bounded FIFO under a mutex and drained by the child
// loop; once the child begins its terminal transition it atomically closes update
// acceptance so no update can be lost in the race between the last drain and the
// terminal write.
type taskRuntime struct {
	l               *Lab
	sess            *session
	tk              *task.Task
	updateMu        sync.Mutex
	pending         []string
	closed          bool
	cancelRequested bool
}

// taskUpdateChanCap bounds the in-memory context updates accepted per task. Any
// excess is rejected (never silently dropped) and stays persisted for audit.
const taskUpdateChanCap = 16

// Sentinel errors returned by taskRuntime.deliverUpdate when a context update
// cannot be delivered to a (possibly already terminal) task.
var (
	errUpdateRejected   = fmt.Errorf("task: not accepting context updates")
	errUpdateBufferFull = fmt.Errorf("task: context update buffer full")
)

// errTaskPersistence is the stable wrapped sentinel for ANY task persistence
// failure (admission, terminal outcome write, or state-transition CAS). It is
// never transient/retried and is surfaced to the child caller so a persistence
// failure can never be reported as a successful completed/cancelled/failed
// transition nor leave a ghost active/queued task behind.
var errTaskPersistence = fmt.Errorf("task: persistence failure")

func newTaskRuntime(l *Lab, sess *session, tk *task.Task) *taskRuntime {
	return &taskRuntime{l: l, sess: sess, tk: tk}
}

func (tr *taskRuntime) taskID() string    { return tr.tk.ID }
func (tr *taskRuntime) sessionID() string { return tr.tk.SessionID }

// admitQueued persists the task row in the queued state, emits the task.queued
// event and accounts the queued gauge. It is called once at admission for both
// foreground and background tasks. The queued row is persisted FIRST; only a
// successful durable creation accounts the queued gauge and emits the event, so
// a failed admission leaves no queued metric/event/ghost active task behind. The
// caller must unregister the (already-registered-active) task runtime on error.
func (tr *taskRuntime) admitQueued(s *session, callIndex int) error {
	if err := tr.l.store.CreateTask(context.Background(), tr.tk); err != nil {
		return fmt.Errorf("%w: create queued task %s: %v", errTaskPersistence, tr.tk.ID, err)
	}
	tr.l.metrics.TaskQueued()
	tr.l.appendEvent(s.id, tr.tk.ID, "task.queued", jsonStr(map[string]int{"call_index": callIndex}))
	return nil
}

// transition durably persists a state change (compare-and-set) and only then
// commits the in-memory state/timestamps and applies the side effects (metrics,
// resource sample, timeline event, active-registry unregister). prev is the state
// the store currently holds (CAS guard). The store itself validates the move on a
// copy and only applies it when the persisted current state still equals prev, so
// an illegal or stale transition fails WITHOUT mutating the in-memory task. All
// terminal persistence uses a short non-cancelled cleanup context so a task whose
// context is cancelled can still reach its terminal state in the store. On any
// persistence failure the wrapped errTaskPersistence is returned and NOTHING
// in-memory advances: the caller must never report a completion/cancellation/
// failure that is not durably recorded.
func (tr *taskRuntime) transition(ctx context.Context, to task.State, detail string) error {
	prev := tr.tk.State
	// Mirror task.Transition's idempotence: a terminal task already in the target
	// terminal state is a no-op, never a re-transition with duplicated side effects.
	if prev == to && prev.Terminal() {
		return nil
	}
	// CAS the persisted state FIRST. The store validates the move on a copy and
	// rejects stale writers; nothing in-memory is touched until it succeeds.
	cctx, cancel := tr.l.cleanupCtx()
	defer cancel()
	if err := tr.l.store.UpdateTaskState(cctx, tr.tk.ID, prev, to); err != nil {
		return fmt.Errorf("%w: transition %s -> %s: %v", errTaskPersistence, prev, to, err)
	}
	// The durable CAS succeeded: commit the in-memory state/timestamps. The store
	// already validated prev->to, and this task's state is single-writer (the child
	// loop goroutine), so the in-memory commit cannot fail.
	if err := tr.tk.Transition(to); err != nil {
		return fmt.Errorf("%w: store committed %s -> %s but in-memory commit failed: %v", errTaskPersistence, prev, to, err)
	}
	_ = tr.l.recordSample(cctx, tr.tk.SessionID, tr.tk.ID)
	switch to {
	case task.StateRunning:
		tr.l.metrics.TaskRunning()
		tr.l.appendEvent(tr.tk.SessionID, tr.tk.ID, "task.started", detail)
	case task.StateCompleted:
		tr.l.metrics.TaskCompleted()
		tr.l.appendEvent(tr.tk.SessionID, tr.tk.ID, "task.completed", detail)
	case task.StateFailed:
		tr.l.metrics.TaskFailed()
		tr.l.appendEvent(tr.tk.SessionID, tr.tk.ID, "task.failed", detail)
	case task.StateCancelled:
		if prev == task.StateQueued {
			tr.l.metrics.TaskQueuedCancelled()
		} else {
			tr.l.metrics.TaskCancelled()
		}
		tr.l.appendEvent(tr.tk.SessionID, tr.tk.ID, "task.cancelled", detail)
	default:
		return fmt.Errorf("lab: unexpected transition target %q", to)
	}
	if to.Terminal() {
		tr.l.unregisterActive(tr.tk.ID)
	}
	return nil
}

func (tr *taskRuntime) toRunning(ctx context.Context) error {
	// Do not persist a running state for a task whose context is already cancelled:
	// go straight to the terminal cancelled state (runChild must check ctx before
	// toRunning).
	if ctxErr := ctx.Err(); ctxErr != nil {
		return tr.toCancelled(ctx)
	}
	return tr.transition(ctx, task.StateRunning, "")
}

// captureUpdates atomically closes update acceptance, drains the pending FIFO and
// returns a rollback closure that restores the captured pending list and reopens
// update acceptance unless an explicit cancellation has already been requested.
// A terminal transition calls it immediately before its durable CAS. On a failed
// terminal CAS the task is still nonterminal, so an ordinary finalization boundary
// must not strand it closed with lost updates. Explicit cancellation remains a
// permanent acceptance boundary even when its terminal persistence fails: work
// submitted after cancellation must never be acknowledged. On durable success the
// rollback is discarded because the terminal transition is permanent.
func (tr *taskRuntime) captureUpdates() (rollback func()) {
	tr.updateMu.Lock()
	wasPending := tr.pending
	tr.closed = true
	tr.pending = nil
	tr.updateMu.Unlock()
	return func() {
		tr.updateMu.Lock()
		// Restore the captured FIFO. Reopen ordinary finalization boundaries, while
		// preserving the permanent update gate established by explicit cancellation.
		tr.closed = tr.cancelRequested
		tr.pending = wasPending
		tr.updateMu.Unlock()
	}
}

func (tr *taskRuntime) toCompleted(ctx context.Context, result string) error {
	prev := tr.tk.Result
	tr.tk.Result = result
	// The final outcome must be durably persisted BEFORE the terminal transition;
	// on failure no terminal state is reached and the error propagates honestly. On
	// a failed write the in-memory Result is rolled back to its prior value so the
	// in-memory outcome does not advance on a failure that is never recorded.
	if err := tr.persistResult(ctx); err != nil {
		tr.tk.Result = prev
		return err
	}
	// Close+ drain update acceptance and capture the prior state so a failed
	// terminal CAS restores acceptance/pending instead of stranding the task closed.
	rollback := tr.captureUpdates()
	if err := tr.transition(ctx, task.StateCompleted, ""); err != nil {
		rollback()
		return err
	}
	return nil
}

func (tr *taskRuntime) toFailed(ctx context.Context, err error) error {
	prev := tr.tk.Error
	tr.tk.Error = tr.l.sanitizeError(err)
	if err := tr.persistResult(ctx); err != nil {
		tr.tk.Error = prev
		return err
	}
	rollback := tr.captureUpdates()
	if err := tr.transition(ctx, task.StateFailed, jsonStr(map[string]string{"error": tr.tk.Error})); err != nil {
		rollback()
		return err
	}
	return nil
}

func (tr *taskRuntime) toCancelled(ctx context.Context) error {
	rollback := tr.captureUpdates()
	if err := tr.transition(ctx, task.StateCancelled, ""); err != nil {
		rollback()
		return err
	}
	return nil
}

// reconcileFailed is the single durable reconciliation attempt used when a
// background child returns a run error while its task is still NONTERMINAL (for
// example a terminal-transition persistence failure or a failed running
// admission). It records the failed outcome durably (persistResult + CAS
// transition to failed) under the provided cleanup context. It returns a wrapped
// errTaskPersistence if the reconciliation could not be durably recorded. The
// caller must treat a failed reconciliation as a retained nonterminal task: keep
// the scheduler slot/bgActive/active registry and report no terminal outcome.
func (tr *taskRuntime) reconcileFailed(ctx context.Context, err error) error {
	return tr.toFailed(ctx, err)
}

// persistResult writes the task's result/error fields so the task view can
// expose a sanitized final-output preview after completion. It persists with a
// cleanup context so a cancelled task still records its outcome. On failure it
// returns a wrapped errTaskPersistence so the caller can abort the terminal
// transition instead of reporting a success that is never durably recorded.
func (tr *taskRuntime) persistResult(ctx context.Context) error {
	cctx, cancel := tr.l.cleanupCtx()
	defer cancel()
	if err := tr.l.store.UpdateTaskOutcome(cctx, tr.tk.ID, tr.tk.Result, tr.tk.Error); err != nil {
		return fmt.Errorf("%w: persist outcome for %s: %v", errTaskPersistence, tr.tk.ID, err)
	}
	return nil
}

// drainUpdates returns all pending context updates (atomic, non-blocking) in
// FIFO order and clears them. It is race-free against deliverUpdate and never
// drops an already-accepted update.
func (tr *taskRuntime) drainUpdates() []string {
	tr.updateMu.Lock()
	defer tr.updateMu.Unlock()
	out := tr.pending
	tr.pending = nil
	return out
}

// closeUpdates atomically stops NEW context updates from being accepted. Any
// update accepted before close is retained and still drained by the child, so the
// child can never terminalize having missed an update that is already accepted.
func (tr *taskRuntime) closeUpdates() {
	tr.updateMu.Lock()
	tr.closed = true
	tr.updateMu.Unlock()
}

// requestCancel closes update acceptance permanently for an explicit task
// cancellation. A failed terminal persistence attempt may reopen an ordinary
// finalization boundary, but it must not acknowledge new work after cancellation
// has already been requested.
func (tr *taskRuntime) requestCancel() {
	tr.updateMu.Lock()
	tr.cancelRequested = true
	tr.closed = true
	tr.updateMu.Unlock()
}

// deliverUpdate persists a context update to the store and, when the task still
// accepts updates and the bounded FIFO has room, delivers it to the child. It is
// fully serialized under updateMu so it is atomic w.r.t. closeUpdates: an update
// can never be "durably saved but reported not enqueued" or vice-versa. It
// returns an error when the task is no longer accepting updates (already
// terminal/closed), its context is done, its buffer is full, or the update could
// not be persisted (wrapped errTaskPersistence) — so the caller can reject the
// update instead of silently dropping it. The context update is constructed and
// persisted FIRST, and only a durable save mutates the in-memory history/pending:
// a failed save leaves no in-memory mutation and no stored row is fabricated.
func (tr *taskRuntime) deliverUpdate(ctx context.Context, content string) error {
	tr.updateMu.Lock()
	defer tr.updateMu.Unlock()
	if tr.closed {
		return errUpdateRejected
	}
	if len(tr.pending) >= taskUpdateChanCap {
		return errUpdateBufferFull
	}
	// A task whose context is already done must not persist+enqueue an update into
	// a task that is terminalizing: reject it deterministically BEFORE persisting so
	// nothing is durably saved yet reported not-enqueued.
	if err := ctx.Err(); err != nil {
		return err
	}
	// Construct the context update WITHOUT mutating the in-memory history (the
	// history and pending are only committed after the durable save succeeds).
	cu := tr.tk.PrepareContextUpdate(content)
	// Persist first; only on durable success commit the in-memory history AND enqueue
	// (deliver). If the save fails the update is rejected with a wrapped persistence
	// error and no in-memory mutation or pending entry is left behind.
	if err := tr.l.store.SaveContextUpdate(ctx, cu); err != nil {
		return fmt.Errorf("%w: save context update for %s: %v", errTaskPersistence, tr.tk.ID, err)
	}
	tr.tk.CommitContextUpdate(cu)
	tr.pending = append(tr.pending, content)
	return nil
}
