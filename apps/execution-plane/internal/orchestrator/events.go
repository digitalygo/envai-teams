package orchestrator

import (
	"context"
	"sync"
	"time"
)

const (
	EventCompletionStarted    = "completion.started"
	EventOrchestratorPlan     = "orchestrator.plan"
	EventOrchestratorDelegate = "orchestrator.delegate"
	EventAgentStarted         = "agent.started"
	EventAgentDelta           = "agent.delta"
	EventAgentToolCall        = "agent.tool_call"
	EventAgentToolResult      = "agent.tool_result"
	EventAgentDone            = "agent.done"
	EventOrchestratorDone     = "orchestrator.done"
	EventCompletionDone       = "completion.done"
	EventCompletionError      = "completion.error"
)

type AgentRef struct {
	ID   string
	Name string
	Role string
}

type Usage struct {
	PromptTokens     int
	CompletionTokens int
	SpriteCPUMs      int64
	SpriteRAMGBMs    int64
	CostUSD          float64
}

// Event is one native stream envelope. Payload holds the type-specific
// fields (docs/envai-aaas-progetto.md §7.2.2).
type Event struct {
	ID                 string
	Type               string
	Timestamp          time.Time
	WorkspaceID        string
	ChatID             string
	CompletionID       string
	ParentCompletionID string
	Agent              *AgentRef
	Payload            map[string]any
}

// EventSink receives native stream events. Implementations must be safe for
// concurrent use.
type EventSink interface {
	Emit(context.Context, Event) error
}

type EventSinkFunc func(context.Context, Event) error

func (f EventSinkFunc) Emit(ctx context.Context, e Event) error {
	return f(ctx, e)
}

// NewEvent builds a native envelope filling ID and Timestamp. The payload map
// is stored as given; callers must not mutate it after emission.
func NewEvent(t, workspaceID, chatID, completionID, parentID string, agent *AgentRef, payload map[string]any) Event {
	return Event{
		ID:                 NewEventID(),
		Type:               t,
		Timestamp:          time.Now().UTC(),
		WorkspaceID:        workspaceID,
		ChatID:             chatID,
		CompletionID:       completionID,
		ParentCompletionID: parentID,
		Agent:              agent,
		Payload:            payload,
	}
}

type EventBuffer struct {
	mu     sync.Mutex
	events []Event
}

func (b *EventBuffer) Emit(_ context.Context, e Event) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, e)
	return nil
}

// Events returns a deep copy of the buffered events, in emission order, so
// callers can mutate the result without affecting the buffer.
func (b *EventBuffer) Events() []Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Event, len(b.events))
	for i, e := range b.events {
		if e.Agent != nil {
			a := *e.Agent
			e.Agent = &a
		}
		e.Payload = copyEventPayload(e.Payload)
		out[i] = e
	}
	return out
}

func copyEventPayload(p map[string]any) map[string]any {
	if p == nil {
		return nil
	}
	out := make(map[string]any, len(p))
	for k, v := range p {
		out[k] = copyEventValue(v)
	}
	return out
}

func copyEventValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return copyEventPayload(t)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = copyEventValue(e)
		}
		return out
	default:
		return v
	}
}
