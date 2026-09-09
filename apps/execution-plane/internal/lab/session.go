package lab

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/msg"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
)

// errSessionPersistence is the stable wrapped sentinel for a session-level
// persistence failure (lifecycle status write or transcript message write). It is
// never transient and is surfaced so the caller stops/cancels the session rather
// than claim a completion or continue with in-memory-only history after a failed
// write.
var errSessionPersistence = fmt.Errorf("lab: session persistence failure")

func itoa(n int) string { return strconv.Itoa(n) }

// aliases so call-site brevity does not obscure the domain model.
type storeMsg = store.Message

// workKind discriminates the actor input types a session queues.
type workKind int

const (
	workUser      workKind = iota // a new user message
	workSynthetic                 // synthesized background completion / failure / cancellation
	workCancel                    // explicit session cancellation
)

// work is one serialized item consumed by a session's actor loop.
type work struct {
	kind    workKind
	content string
	taskID  string
}

// session is a single persistent actor with a bounded input queue. It owns the
// parent LLM loop (only ever run by the actor goroutine, so two parent LLM loops
// can never run concurrently for one session) and tracks the number of active
// background tasks so it can decide when the session is genuinely idle.
//
// The actor stays alive for the whole session lifetime (until DELETE or Lab.Close)
// and serializes every turn; it never returns just because it becomes idle. It
// transitions the persisted session status to "completed" once the queue is empty
// and no background task remains, and back to "active" whenever a new user or
// synthetic message arrives, so a completed session can be re-engaged later.
type session struct {
	lab    *Lab
	id     string
	ctx    context.Context
	cancel context.CancelFunc

	queue   chan work
	history []provider.ChatMessage

	bgActive  atomic.Int64
	cancelled atomic.Bool
	engaged   atomic.Bool
	completed atomic.Bool

	// lifecycleMu and deleting serialize every enqueue (user and synthetic) against
	// session deletion/cancellation. A POST/synthetic enqueue takes the read lock
	// and re-checks the atomic deleting marker; DELETE takes the exclusive write
	// lock and sets the marker before the durable store delete, so enqueue and
	// delete have a well-defined atomic order (see handlePostMessage /
	// handleDeleteSession / tryEnqueue).
	lifecycleMu sync.RWMutex
	deleting    atomic.Bool
}

// runActor is the persistent serial event loop for a session. It never runs two
// parent LLM loops at the same time, never returns while the session is alive, and
// completes the session status each time it becomes idle with no background work.
// It returns only when the session / lab context is cancelled.
func (s *session) runActor() {
	defer s.finishActor()

	for {
		select {
		case <-s.ctx.Done():
			return
		case w := <-s.queue:
			s.handle(w)
		}
		s.settle()
	}
}

// finishActor performs every actor-exit side effect before releasing the Lab's
// tracked-goroutine slot. In particular, the terminal resource sample must finish
// while SQLite is still open; wg.Done is deliberately last so Lab.Close cannot
// pass its wait and close the store underneath that write.
func (s *session) finishActor() {
	// Drain work first and release the pending-synthetic gauge once per unconsumed
	// synthetic item, so an enqueue that linearized before cancellation never
	// strands the gauge.
	s.drainUnconsumed()
	s.lab.dropSession(s.id)
	_ = s.lab.recordSample(context.Background(), s.id, "")
	s.lab.metrics.SessionClosed()
	s.lab.wg.Done()
}

// drainUnconsumed drains every work item still queued on actor exit (after
// session/lab cancellation) and decrements the pending-synthetic gauge exactly
// once for each unconsumed synthetic item. The synthetic gauge is incremented at
// enqueue time (injectBackgroundOutcome) and normally released when the actor
// processes the item (handle workSynthetic); an item that linearized before
// cancellation but is never processed would otherwise leak the gauge. Only
// synthetic items carry the gauge, so user items are not counted. It runs only on
// the actor goroutine at exit, so it is the sole reader and cannot race a
// consumer; new enqueues are refused once the session/lab context is cancelled.
func (s *session) drainUnconsumed() {
	nSynthetic := 0
	for {
		select {
		case w := <-s.queue:
			if w.kind == workSynthetic {
				nSynthetic++
			}
		default:
			for i := 0; i < nSynthetic; i++ {
				s.lab.metrics.PendingEventsSet(-1)
			}
			return
		}
	}
}

// settle drains all currently-available work, then — when the queue is empty and
// no background task remains — transitions the session to the completed status. It
// is serialized on the actor goroutine. Because background outcomes are enqueued
// BEFORE their bgActive decrement, an actor that reaches zero background work is
// guaranteed to see the corresponding synthetic in its queue (or the session is
// cancelled). A failed completed-status write stops the session (cancel) rather
// than claiming a completion that never reached the store.
func (s *session) settle() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case w := <-s.queue:
			s.handle(w)
		default:
			if s.bgActive.Load() == 0 && s.engaged.Load() {
				// Re-check once to catch a synthetic enqueued during the drain (the
				// enqueue strictly precedes the bgActive decrement).
				select {
				case w := <-s.queue:
					s.handle(w)
					continue
				default:
				}
				if err := s.toCompletedStatus(); err != nil {
					// The completed status could not be durably recorded: stop the session
					// rather than claim a completion that never persisted.
					s.doCancel()
				}
			}
			return
		}
	}
}

// handle processes a single work item on the actor goroutine. Any session-level
// persistence failure (lifecycle status or transcript write) stops the session: it
// cancels the actor rather than claiming a completion or continuing with
// in-memory-only history.
func (s *session) handle(w work) {
	s.engaged.Store(true)
	switch w.kind {
	case workUser:
		if s.ctx.Err() != nil {
			return
		}
		if err := s.toActiveStatus(); err != nil {
			s.abortOnPersistence(err)
			return
		}
		if err := s.appendMessage(provider.RoleUser, w.content, false, nil, nil); err != nil {
			s.abortOnPersistence(err)
			return
		}
		s.runParentTurn()
	case workSynthetic:
		if s.ctx.Err() != nil {
			return
		}
		if err := s.toActiveStatus(); err != nil {
			s.abortOnPersistence(err)
			return
		}
		s.lab.metrics.PendingEventsSet(-1)
		// Inject the synthetic background wrapper plus the FIXED trusted processing
		// directive as ONE synthetic role=user message (see injectSyntheticBackground),
		// then re-run the parent loop (the real "wake" provider call). No late
		// role=system message is appended, so the parent system prompt stays unique.
		if err := s.injectSyntheticBackground(w.content); err != nil {
			s.abortOnPersistence(err)
			return
		}
		s.runParentTurn()
	case workCancel:
		s.doCancel()
	}
}

// abortOnPersistence stops the session because a session-level persistence write
// failed: it marks the session cancelled and cancels the context (propagating to
// children), so the actor loop exits instead of continuing with in-memory-only
// state or claiming a completion that never reached the store.
func (s *session) abortOnPersistence(err error) {
	_ = err
	s.doCancel()
}

// doCancel cancels the session context, propagating to every child task, then
// takes the lifecycle write lock to join every read-lock enqueue already in
// flight. Cancelling before waiting for the lock is essential: a bounded enqueue
// may be blocked on a full queue while holding the read lock, and ctx.Done must
// become ready so it can release that lock. Once the write lock is acquired, all
// earlier enqueues have either committed (and are drained by the actor) or refused;
// every later enqueue observes the cancelled context and refuses. Callers that
// already hold the lifecycle write lock must release it before calling doCancel.
func (s *session) doCancel() {
	s.cancelled.Store(true)
	s.cancel()
	s.drainInFlightEnqueues()
}

func (s *session) drainInFlightEnqueues() {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
}

func (s *session) isCancelled() bool { return s.cancelled.Load() }

// tryEnqueue is the single cancellation-safe enqueue path shared by user (HTTP
// POST) and internal synthetic/background work. It linearizes the enqueue against
// session deletion/cancellation: it takes the read lock, re-checks the atomic
// deleting marker set by an in-progress DELETE, and returns false when the session
// is being deleted or its context is already done. This guarantees an enqueue can
// never commit onto a session whose deletion/cancellation already began (a select
// on a ready queue would otherwise randomly win against ctx.Done). It returns true
// only when the item commits to the bounded queue. Bounded backpressure
// (429 for POST, drop for synthetic) is the caller's decision via the return value.
func (s *session) tryEnqueue(w work) bool {
	if s.deleting.Load() {
		return false
	}
	s.lifecycleMu.RLock()
	defer s.lifecycleMu.RUnlock()
	if s.deleting.Load() {
		return false
	}
	// Deterministic refusal once the session is already cancelled: check the
	// context BEFORE a select that would otherwise randomly pick the ready queue
	// over ctx.Done, so a cancelled/deleted session never accepts work.
	if s.ctx.Err() != nil {
		return false
	}
	select {
	case s.queue <- w:
		return true
	case <-s.ctx.Done():
		return false
	}
}

// toActiveStatus transitions a completed session back to the active lifecycle
// status and emits no event (idempotent — only writes the store when the status
// actually changes). The status is persisted FIRST; only on durable success is the
// in-memory completed flag cleared. A failed write returns a wrapped
// errSessionPersistence and leaves the completed flag unchanged, so the caller can
// stop the session instead of proceeding on a false active state.
func (s *session) toActiveStatus() error {
	if !s.completed.Load() {
		return nil
	}
	cctx, cancel := s.lab.cleanupCtx()
	defer cancel()
	if err := s.lab.store.UpdateSessionStatus(cctx, s.id, sessionActive); err != nil {
		return fmt.Errorf("%w: persist active status for %s: %v", errSessionPersistence, s.id, err)
	}
	s.completed.Store(false)
	return nil
}

// toCompletedStatus transitions the session to the completed lifecycle status and
// emits the session.completed event exactly once per active->completed transition.
// The status is persisted FIRST and the session.completed event is emitted only
// after the durable write succeeds, so a failed write never fabricates a completion
// or an event and leaves the completed flag unchanged.
func (s *session) toCompletedStatus() error {
	if s.completed.Load() {
		return nil
	}
	cctx, cancel := s.lab.cleanupCtx()
	defer cancel()
	if err := s.lab.store.UpdateSessionStatus(cctx, s.id, sessionCompleted); err != nil {
		return fmt.Errorf("%w: persist completed status for %s: %v", errSessionPersistence, s.id, err)
	}
	s.completed.Store(true)
	s.lab.appendEvent(s.id, "", "session.completed", "")
	return nil
}

// appendMessage persists a store message and appends the matching OpenAI message
// to the in-memory parent history so the next turn sees it. The store write is
// attempted FIRST; only on durable success is the in-memory history mutated, so a
// failed write never leaves a false in-memory transcript entry and the caller can
// stop the turn/session. ci is the tool-result call_index (nil for non-tool
// messages). toolCalls carries the assistant's tool-call list so the next request
// can echo them back.
func (s *session) appendMessage(role, content string, synthetic bool, ci *int, toolCalls []provider.ToolCall) error {
	m := provider.ChatMessage{Role: role, Content: content}
	for _, tc := range toolCalls {
		m.ToolCalls = append(m.ToolCalls, provider.ToolCall{ID: tc.ID, Name: tc.Name, Type: tc.Type, Arguments: tc.Arguments})
	}
	// Persist FIRST; only on durable success commit the in-memory history.
	if err := s.lab.store.AppendMessage(context.Background(), s.id, storeMsg{
		SessionID: s.id, Role: role, Content: content, Synthetic: synthetic, CallIndex: ci,
	}); err != nil {
		return fmt.Errorf("%w: persist message for %s: %v", errSessionPersistence, s.id, err)
	}
	s.history = append(s.history, m)
	return nil
}

// injectSyntheticBackground injects the delivered synthetic background notification
// as ONE synthetic role=user message: the untrusted <background_task> wrapper text
// followed, strictly AFTER its closed </background_task> tag, by the FIXED trusted
// BackgroundProcessDirective. The directive is outside the child-controlled wrapper
// so task output cannot alter it, and the whole thing is a synthetic USER message so
// the child's own output stays at user/untrusted privilege. It is persisted as
// synthetic/auditable. No late role=system message is appended — the main parent
// system prompt (buildParentMessages) remains the sole system message, so the
// wake re-turn never sees back-to-back/late system messages and never mistakes the
// notification for a fresh instruction.
func (s *session) injectSyntheticBackground(content string) error {
	return s.appendMessage(provider.RoleUser, content+"\n\n"+msg.BackgroundProcessDirective, true, nil, nil)
}

// appendAssistantToolCalls persists a readable rendering of an assistant tool-call
// turn while keeping the in-memory OpenAI message content empty (content is
// significant only for final messages; tool_calls carry the action for the wire).
// The store write is attempted FIRST; only on durable success is the in-memory
// history mutated, so a failed write never leaves a false tool-call turn.
func (s *session) appendAssistantToolCalls(readable string, toolCalls []provider.ToolCall) error {
	m := provider.ChatMessage{Role: provider.RoleAssistant, Content: ""}
	for _, tc := range toolCalls {
		m.ToolCalls = append(m.ToolCalls, provider.ToolCall{ID: tc.ID, Name: tc.Name, Type: tc.Type, Arguments: tc.Arguments})
	}
	if err := s.lab.store.AppendMessage(context.Background(), s.id, storeMsg{
		SessionID: s.id, Role: "assistant", Content: readable, Synthetic: false,
	}); err != nil {
		return fmt.Errorf("%w: persist assistant tool calls for %s: %v", errSessionPersistence, s.id, err)
	}
	s.history = append(s.history, m)
	return nil
}

// appendTool persists a tool-result message and appends it to the in-memory parent
// history, linked to the assistant tool-call id, with the given call_index (role
// "tool"). The store write is attempted FIRST; only on durable success is the
// in-memory history mutated, so a failed write never leaves a false tool result.
func (s *session) appendTool(toolCallID, content string, ci *int) error {
	if err := s.lab.store.AppendMessage(context.Background(), s.id, storeMsg{
		SessionID: s.id, Role: "tool", Content: content, Synthetic: false, CallIndex: ci,
	}); err != nil {
		return fmt.Errorf("%w: persist tool result for %s: %v", errSessionPersistence, s.id, err)
	}
	s.history = append(s.history, provider.ChatMessage{
		Role:       provider.RoleTool,
		ToolCallID: toolCallID,
		Content:    content,
	})
	return nil
}
