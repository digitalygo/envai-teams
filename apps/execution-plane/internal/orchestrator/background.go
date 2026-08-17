package orchestrator

import (
	"errors"
	"sync"
	"time"
)

// bgOutcome is the synchronous result of submitting a background delegation.
type bgOutcome int

const (
	bgRunning  bgOutcome = iota // admitted and started immediately
	bgQueued                    // admitted into the bounded FIFO queue
	bgRejected                  // beyond active + queue capacity
)

// bgShutdownWait bounds how long finish() waits for admitted background child
// goroutines to exit before emitting the terminal event. The bound is a
// safety net: child loops observe ctx cancellation so they normally exit
// promptly; on timeout the terminal event is still emitted (best effort) so
// the stream never hangs.
const bgShutdownWait = 5 * time.Second

// bgScheduler is the fixed worker pool for background children of one run:
// at most maxRunning child goroutines run concurrently and at most maxQueued
// wait in a FIFO queue behind them (DRC orchestrazione §5 capacity). A
// running slot is released only when the child finishes; the first queued job
// is then promoted into that slot. Anything beyond active + queue is rejected
// explicitly with a structured tool error — never a ghost child.
//
// pending counts the admitted children whose outcome the parent still has to
// consume (it is decremented by the parent when it reads the inject channel,
// never by the child). The parent waits while pending > 0, so a completion
// never finalizes with unprocessed background outcomes; every admitted child
// delivers exactly one inject (or the run is cancelled and the parent exits
// via ctx.Done), so the wait can never deadlock. The inject channel is
// buffered with capacity maxRunning + maxQueued, which is exactly the maximum
// number of admitted children, so the delivery send never blocks.
type bgScheduler struct {
	st         *runState
	maxRunning int
	maxQueued  int

	mu      sync.Mutex
	running map[string]*childRun
	queue   []*childRun
	pending int
	// wg tracks the admitted child goroutines that have STARTED (immediately
	// on submit or on promotion from the queue). finish() waits on it so the
	// run never closes the stream while a child goroutine can still emit
	// events or fold usage into the parent. Adds always happen while at least
	// one started goroutine is alive (submit runs on the parent before wait
	// is reachable; promotion runs inside a started child that still holds
	// its own count), so the counter can never be zero during an Add.
	wg sync.WaitGroup
}

// newBGScheduler returns the scheduler of a run with the given capacity.
func newBGScheduler(st *runState, maxRunning, maxQueued int) *bgScheduler {
	return &bgScheduler{
		st:         st,
		maxRunning: maxRunning,
		maxQueued:  maxQueued,
		running:    make(map[string]*childRun),
	}
}

// expected reports how many admitted background children still owe their
// outcome to the parent.
func (s *bgScheduler) expected() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending
}

// consume records that the parent processed one background outcome.
func (s *bgScheduler) consume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending > 0 {
		s.pending--
	}
}

// drainQueue cancels and unregisters every QUEUED (never-started) background
// child of the run and empties the queue. finish() calls it BEFORE waiting
// for the started children, so a cancelled (or failed) run never leaves
// queued children behind in the Runtime registry — retaining run state, sink
// and filesystem — and no later promotion can start them into a stream that
// is closing. Started children are NOT touched: their goroutines observe ctx
// cancellation and finish() waits for them. No events and no synthetic
// outcomes are emitted for drained children: they never started, so nothing
// is owed to the parent (their pending counts are released). cancel is
// idempotent (context.CancelFunc), so a child drained twice is safe.
func (s *bgScheduler) drainQueue() {
	s.mu.Lock()
	queued := s.queue
	s.queue = nil
	if n := len(queued); n > 0 {
		s.pending -= n
		if s.pending < 0 {
			s.pending = 0
		}
	}
	s.mu.Unlock()
	for _, child := range queued {
		child.cancel()
		s.st.rt.unregisterChild(child.id)
	}
}

// wait blocks until every admitted child goroutine has exited, or the
// bounded shutdown window elapses. It returns true when all children exited
// in time, false on timeout. The bound is a safety net: child loops observe
// ctx cancellation so they normally exit promptly; the caller emits the
// terminal event anyway (best effort) so the stream never hangs.
func (s *bgScheduler) wait() bool {
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(bgShutdownWait):
		return false
	}
}

// submit admits a background child synchronously and returns the outcome that
// decides the tool result the parent sees. Admission is refused when the run
// context is already done (the parent is exiting and will never consume the
// outcome) or when capacity is full.
func (s *bgScheduler) submit(child *childRun) bgOutcome {
	if s.st.ctx.Err() != nil {
		return bgRejected
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.running[child.id]; ok {
		return bgRejected
	}
	for _, q := range s.queue {
		if q.id == child.id {
			return bgRejected
		}
	}
	switch {
	case len(s.running) < s.maxRunning:
		s.running[child.id] = child
		s.pending++
		s.wg.Add(1)
		go s.execute(child)
		return bgRunning
	case len(s.queue) < s.maxQueued:
		s.queue = append(s.queue, child)
		s.pending++
		return bgQueued
	default:
		return bgRejected
	}
}

// execute runs the child loop, releases the running slot (promoting the next
// queued job), folds the child usage into the parent, emits agent.done and
// delivers the synthetic outcome — unless the run is cancelled, in which case
// NO synthetic is injected (DRC orchestrazione §10: a cancelled background
// child never injects).
func (s *bgScheduler) execute(child *childRun) {
	defer s.wg.Done()
	st := s.st
	out, runErr := st.rt.runChild(child.ctx, st.team, child.member, child.derived, child.prompt, st.model, child.completion)
	child.cancel()
	st.completeChild(child, out, runErr)
	st.aggregateChild(child.completion)
	st.rt.unregisterChild(child.id)

	// Release the slot BEFORE delivering the outcome so the parent can never
	// observe zero background work while an inject is still owed. Promotion
	// happens outside the mutex: the promoted goroutine never needs the lock.
	var next *childRun
	var drained []*childRun
	s.mu.Lock()
	delete(s.running, child.id)
	if len(s.queue) > 0 && s.st.ctx.Err() == nil {
		next = s.queue[0]
		s.queue = s.queue[1:]
		s.running[next.id] = next
	}
	// Defensive: when the run is over (cancelled), never leave queued
	// children behind. drainQueue in finish() normally empties the queue
	// before this slot is released; this branch guarantees the same
	// invariant even if that ordering changes. Drained children are cancelled
	// and unregistered so they can never start into a stream that is closing.
	if s.st.ctx.Err() != nil && len(s.queue) > 0 {
		drained = s.queue
		s.queue = nil
		s.pending -= len(drained)
		if s.pending < 0 {
			s.pending = 0
		}
	}
	s.mu.Unlock()
	if next != nil {
		s.wg.Add(1)
		go s.execute(next)
	}
	for _, q := range drained {
		q.cancel()
		s.st.rt.unregisterChild(q.id)
	}

	summary := out
	switch {
	case runErr == nil:
	case errors.Is(runErr, errChildCancelled):
		summary = "task cancelled"
	default:
		summary = sanitizeError(runErr)
	}
	_ = st.emit(EventAgentDone, child.id, st.parent.ID, child.agent, map[string]any{"summary": summary})

	// Never inject after cancellation. The send cannot block: at most
	// maxRunning + maxQueued children are admitted and the channel has that
	// capacity.
	if st.ctx.Err() == nil {
		select {
		case st.inject <- s.renderOutcome(child, out, runErr):
		case <-st.ctx.Done():
		}
	}
}

// renderOutcome builds the synthetic wrapper for the terminal child.
func (s *bgScheduler) renderOutcome(child *childRun, out string, runErr error) string {
	switch {
	case runErr == nil:
		return BackgroundCompleted(child.id, child.description, out)
	case errors.Is(runErr, errChildCancelled):
		return BackgroundCancelled(child.id)
	default:
		return BackgroundFailed(child.id, sanitizeError(runErr))
	}
}
