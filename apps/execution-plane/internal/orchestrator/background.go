package orchestrator

import (
	"errors"
	"sync"
	"time"
)

type bgOutcome int

const (
	bgRunning bgOutcome = iota
	bgQueued
	bgRejected
)

const bgShutdownWait = 5 * time.Second

type bgScheduler struct {
	st         *turnState
	maxRunning int
	maxQueued  int

	mu      sync.Mutex
	running map[string]*childTask
	queue   []*childTask
	pending int
	wg      sync.WaitGroup
}

func newBGScheduler(st *turnState, maxRunning, maxQueued int) *bgScheduler {
	return &bgScheduler{
		st:         st,
		maxRunning: maxRunning,
		maxQueued:  maxQueued,
		running:    make(map[string]*childTask),
	}
}

func (s *bgScheduler) expected() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending
}

func (s *bgScheduler) consume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending > 0 {
		s.pending--
	}
}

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

func (s *bgScheduler) submit(child *childTask) bgOutcome {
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

func (s *bgScheduler) execute(child *childTask) {
	defer s.wg.Done()
	st := s.st
	out, taskErr := st.rt.executeChild(child.ctx, st.team, child.member, child.derived, child.prompt, st.model, child.completion)
	child.cancel()
	st.completeChild(child, out, taskErr)
	st.aggregateChild(child.completion)
	st.rt.unregisterChild(child.id)

	var next *childTask
	var drained []*childTask
	s.mu.Lock()
	delete(s.running, child.id)
	if len(s.queue) > 0 && s.st.ctx.Err() == nil {
		next = s.queue[0]
		s.queue = s.queue[1:]
		s.running[next.id] = next
	}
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
	case taskErr == nil:
	case errors.Is(taskErr, errChildCancelled):
		summary = "task cancelled"
	default:
		summary = sanitizeError(taskErr)
	}
	_ = st.emit(EventAgentDone, child.agent, map[string]any{
		"status":      statusFor(taskErr),
		"summary":     summary,
		"usage":       usageMapForChild(child),
		"duration_ms": durationMsForChild(child),
	})

	if st.ctx.Err() == nil {
		select {
		case st.inject <- s.renderOutcome(child, out, taskErr):
		case <-st.ctx.Done():
		}
	}
}

func (s *bgScheduler) renderOutcome(child *childTask, out string, taskErr error) string {
	switch {
	case taskErr == nil:
		return BackgroundCompleted(child.id, child.description, out)
	case errors.Is(taskErr, errChildCancelled):
		return BackgroundCancelled(child.id)
	default:
		return BackgroundFailed(child.id, sanitizeError(taskErr))
	}
}
