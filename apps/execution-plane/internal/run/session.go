package run

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
)

// Session states. "active" and "idle" are live states (a turn is running vs
// waiting for input); "closed" and "expired" are terminal.
const (
	stateActive  = "active"
	stateIdle    = "idle"
	stateClosed  = "closed"
	stateExpired = "expired"
)

// subscriberBuffer is the capacity of every subscriber channel; a slow
// subscriber is dropped by the non-blocking fan-out instead of blocking the
// run.
const subscriberBuffer = 256

// Status is one entry of the run listing and of the run detail endpoint.
type Status struct {
	RunID         string    `json:"run_id"`
	WorkspaceID   string    `json:"workspace_id"`
	ChatID        string    `json:"chat_id"`
	TeamID        string    `json:"team_id"`
	State         string    `json:"state"`
	CurrentTurnID string    `json:"current_turn_id"`
	LastSeq       int64     `json:"last_seq"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// Session is one Agent Team Protocol run: the replayable event buffer, the
// subscriber fan-out, the SSE stream, the turn lifecycle and the TTL expiry.
// All methods are safe for concurrent use.
type Session struct {
	manager     *Manager
	cfg         Config
	runID       string
	userID      string
	workspaceID string
	chatID      string
	teamID      string
	model       string
	instanceID  string
	// fs is the workspace-scoped fake filesystem adapter of this run,
	// created by Manager.Open and handed to every CompletionRequest.
	fs fakesystem.Filesystem

	mu             sync.Mutex
	state          string
	nextSeq        int64
	events         []orchestrator.Event
	subscribers    map[chan orchestrator.Event]struct{}
	history        []orchestrator.Message
	currentTurnID  string
	turnCancel     context.CancelFunc
	turnInProgress bool
	lastActivity   time.Time
	timer          *time.Timer
	createdAt      time.Time
	updatedAt      time.Time

	// ctx is cancelled when the session closes or expires, killing any
	// in-flight turn; turn contexts derive from it.
	ctx        context.Context
	cancelBase context.CancelFunc
}

// newSession builds a live session in stateActive with the TTL timer armed.
func newSession(m *Manager, cfg Config, runID, userID, workspaceID, chatID, teamID, model, instanceID string, fs fakesystem.Filesystem) *Session {
	now := time.Now().UTC()
	s := &Session{
		manager:      m,
		cfg:          cfg,
		runID:        runID,
		userID:       userID,
		workspaceID:  workspaceID,
		chatID:       chatID,
		teamID:       teamID,
		model:        model,
		instanceID:   instanceID,
		fs:           fs,
		state:        stateActive,
		nextSeq:      1,
		events:       make([]orchestrator.Event, 0, 64),
		subscribers:  make(map[chan orchestrator.Event]struct{}),
		lastActivity: now,
		createdAt:    now,
		updatedAt:    now,
	}
	s.ctx, s.cancelBase = context.WithCancel(context.Background())
	s.timer = time.AfterFunc(cfg.TTL, s.expire)
	return s
}

// RunID returns the run_<ulid> session id.
func (s *Session) RunID() string { return s.runID }

// UserID returns the owner user id.
func (s *Session) UserID() string { return s.userID }

// WorkspaceID returns the workspace the run belongs to.
func (s *Session) WorkspaceID() string { return s.workspaceID }

// ChatID returns the chat the run belongs to.
func (s *Session) ChatID() string { return s.chatID }

// TeamID returns the team bound to the chat.
func (s *Session) TeamID() string { return s.teamID }

// State returns the session state: active, idle, closed or expired.
func (s *Session) State() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Status returns the run status snapshot for the API surface.
func (s *Session) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{
		RunID:         s.runID,
		WorkspaceID:   s.workspaceID,
		ChatID:        s.chatID,
		TeamID:        s.teamID,
		State:         s.state,
		CurrentTurnID: s.currentTurnID,
		LastSeq:       s.nextSeq - 1,
		CreatedAt:     s.createdAt,
		UpdatedAt:     s.updatedAt,
	}
}

// Replay returns deep copies of the buffered events with Seq greater than
// after, in emission order.
func (s *Session) Replay(after int64) []orchestrator.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]orchestrator.Event, 0, len(s.events))
	for _, e := range s.events {
		if e.Seq > after {
			out = append(out, cloneEvent(e))
		}
	}
	return out
}

// Subscribe registers a buffered subscriber channel for live events and
// returns it with a cancel func that deregisters and closes the channel.
func (s *Session) Subscribe() (<-chan orchestrator.Event, func()) {
	ch := make(chan orchestrator.Event, subscriberBuffer)
	s.mu.Lock()
	s.subscribers[ch] = struct{}{}
	s.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			s.mu.Lock()
			if _, ok := s.subscribers[ch]; ok {
				delete(s.subscribers, ch)
				close(ch)
			}
			s.mu.Unlock()
		})
	}
	return ch, cancel
}

// Input starts a turn with message as the user input and returns immediately.
// The orchestrator runs in a goroutine streaming into the session buffer; the
// assistant final text is appended to the session history when the turn ends.
func (s *Session) Input(ctx context.Context, message string) error {
	if strings.TrimSpace(message) == "" {
		return ErrInvalidMessage
	}

	s.mu.Lock()
	if s.state != stateActive && s.state != stateIdle {
		s.mu.Unlock()
		return ErrRunNotFound
	}
	if s.turnInProgress {
		s.mu.Unlock()
		return ErrTurnInProgress
	}
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.turnInProgress = true
	s.state = stateActive
	s.currentTurnID = orchestrator.NewTurnID()
	s.history = append(s.history, orchestrator.Message{Role: "user", Content: message})
	turnCtx, turnCancel := context.WithCancel(s.ctx)
	s.turnCancel = turnCancel
	req := orchestrator.CompletionRequest{
		UserID:         s.userID,
		WorkspaceID:    s.workspaceID,
		ChatID:         s.chatID,
		InstanceID:     s.instanceID,
		RequestedModel: s.model,
		Filesystem:     s.fs,
		Messages:       append([]orchestrator.Message(nil), s.history...),
	}
	s.touchLocked()
	s.mu.Unlock()

	go func() {
		var finalText string
		sink := orchestrator.EventSinkFunc(func(_ context.Context, e orchestrator.Event) error {
			s.appendEvent(e)
			if e.Type == orchestrator.EventAgentTextDone && e.Agent != nil && e.Agent.InstanceID == s.instanceID {
				if text, _ := e.Payload["text"].(string); text != "" {
					finalText = text
				}
			}
			return nil
		})
		_, _ = s.manager.rt.Run(turnCtx, req, sink)

		s.mu.Lock()
		if finalText != "" {
			s.history = append(s.history, orchestrator.Message{Role: "assistant", Content: finalText})
		}
		s.turnInProgress = false
		s.currentTurnID = ""
		s.turnCancel = nil
		s.state = stateIdle
		s.touchLocked()
		turnCancel()
		s.mu.Unlock()
	}()

	return nil
}

// Cancel cancels the in-flight turn. The orchestrator emits run.turn.cancelled
// as its terminal event (see internal/orchestrator/runtime.go finish).
func (s *Session) Cancel() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.turnInProgress {
		return ErrNoTurnInProgress
	}
	if s.turnCancel != nil {
		s.turnCancel()
	}
	return nil
}

// Close terminates the session: it cancels any in-flight turn, emits
// run.closed, closes every subscriber channel, stops the TTL timer and
// deregisters the session from the manager. Idempotent.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == stateClosed || s.state == stateExpired {
		return nil
	}
	s.state = stateClosed
	if s.turnCancel != nil {
		s.turnCancel()
	}
	s.cancelBase()
	s.appendEventLocked(orchestrator.NewEvent(orchestrator.EventRunClosed, nil, map[string]any{}))
	s.closeAllLocked()
	s.timer.Stop()
	s.manager.Delete(s.runID)
	return nil
}

// Steer emits run.steered with the steer text; target_agent_id is included
// only when non-empty. Actual mid-turn delivery to the LLM is out of scope
// for this slice: the event is echoed so clients can trace steering.
func (s *Session) Steer(text, targetAgentID string) error {
	payload := map[string]any{"text": text}
	if targetAgentID != "" {
		payload["target_agent_id"] = targetAgentID
	}
	s.appendEvent(orchestrator.NewEvent(orchestrator.EventRunSteered, nil, payload))
	return nil
}

// appendEvent assigns the envelope seq/run_id/v, buffers the event, fans it
// out to subscribers, refreshes the activity timestamps and re-arms the TTL.
func (s *Session) appendEvent(e orchestrator.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appendEventLocked(e)
}

func (s *Session) appendEventLocked(e orchestrator.Event) {
	e.V = 1
	e.Seq = s.nextSeq
	s.nextSeq++
	e.RunID = s.runID
	if len(s.events) >= s.cfg.MaxBufferedEvents {
		// Drop the oldest event, in place, keeping the buffer bounded.
		s.events = append(s.events[:0], s.events[1:]...)
	}
	s.events = append(s.events, e)
	for ch := range s.subscribers {
		select {
		case ch <- cloneEvent(e):
		default:
		}
	}
	s.touchLocked()
}

// touchLocked refreshes the activity timestamps and re-arms the TTL timer on
// live states. Callers hold s.mu.
func (s *Session) touchLocked() {
	now := time.Now().UTC()
	s.lastActivity = now
	s.updatedAt = now
	if s.state == stateActive || s.state == stateIdle {
		s.timer.Reset(s.cfg.TTL)
	}
}

// heartbeatPing returns a wire-only ping envelope with the run id filled and
// re-arms the session TTL, without assigning a seq, buffering the event, or
// fanning it out to subscribers. Session.Stream writes the returned event
// directly to the requesting connection so pings never enter the replay
// buffer nor evict buffered events.
func (s *Session) heartbeatPing() orchestrator.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.touchLocked()
	e := orchestrator.NewEvent(orchestrator.EventPing, nil, map[string]any{})
	e.RunID = s.runID
	return e
}

// expire is the TTL timer callback: it transitions the session to expired,
// emits run.expired, closes subscribers and deregisters the session.
func (s *Session) expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != stateActive && s.state != stateIdle {
		return
	}
	s.state = stateExpired
	if s.turnCancel != nil {
		s.turnCancel()
	}
	s.cancelBase()
	s.appendEventLocked(orchestrator.NewEvent(orchestrator.EventRunExpired, nil, map[string]any{}))
	s.closeAllLocked()
	s.timer.Stop()
	s.manager.Delete(s.runID)
}

// closeAllLocked closes every subscriber channel and clears the map. Callers
// hold s.mu.
func (s *Session) closeAllLocked() {
	for ch := range s.subscribers {
		close(ch)
		delete(s.subscribers, ch)
	}
}

// cloneEvent deep-copies an event so replay and fan-out consumers never
// mutate the shared buffer entries.
func cloneEvent(e orchestrator.Event) orchestrator.Event {
	if e.Agent != nil {
		a := *e.Agent
		e.Agent = &a
	}
	e.Payload = clonePayload(e.Payload)
	return e
}

func clonePayload(p map[string]any) map[string]any {
	if p == nil {
		return nil
	}
	out := make(map[string]any, len(p))
	for k, v := range p {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return clonePayload(t)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = cloneValue(e)
		}
		return out
	default:
		return v
	}
}
