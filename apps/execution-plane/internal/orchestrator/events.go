package orchestrator

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

const (
	EventTurnStarted               = "turn.started"
	EventTurnCompleted             = "turn.completed"
	EventTurnCancelled             = "turn.cancelled"
	EventTurnFailed                = "turn.failed"
	EventTurnSteered               = "turn.steered"
	EventTurnDictionaryDelta       = "turn.dictionary.delta"
	EventTurnAnonymizationStarted  = "turn.anonymization.started"
	EventTurnAnonymizationFinished = "turn.anonymization.finished"
	EventChatTitleUpdated          = "chat.title.updated"
	EventChatCronWakeup            = "chat.cron.wakeup"
	EventBillingLimitReached       = "billing.limit_reached"
	EventBillingCreditExhausted    = "billing.credit_exhausted"
	EventAgentStarted              = "agent.started"
	EventAgentPlan                 = "agent.plan"
	EventAgentTextDelta            = "agent.text.delta"
	EventAgentTextDone             = "agent.text.done"
	EventAgentReasoningDelta       = "agent.reasoning.delta"
	EventAgentReasoningDone        = "agent.reasoning.done"
	EventAgentDelegated            = "agent.delegated"
	EventAgentToolStart            = "agent.tool.start"
	EventAgentToolDelta            = "agent.tool.delta"
	EventAgentToolComplete         = "agent.tool.complete"
	EventAgentToolRequest          = "agent.tool.request"
	EventAgentToolResult           = "agent.tool.result"
	EventAgentEscalate             = "agent.escalate"
	EventAgentEscalationResult     = "agent.escalation.result"
	EventAgentArtifact             = "agent.artifact"
	EventAgentArtifactMutation     = "agent.artifact.mutation"
	EventAgentContextCompacting    = "agent.context.compacting"
	EventAgentContextCompacted     = "agent.context.compacted"
	EventAgentDone                 = "agent.done"
	EventAgentFailed               = "agent.failed"
	EventApprovalRequest           = "approval.request"
	EventApprovalResponse          = "approval.response"
	EventApprovalExpire            = "approval.expire"
	EventPing                      = "ping"
)

// AgentRef identifies one agent instance of a turn: the per-turn instance
// id, the agent definition name, the runtime role and the parent instance id
// (empty for the root orchestrator).
type AgentRef struct {
	InstanceID string `json:"instance_id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	ParentID   string `json:"parent_id"`
}

// MarshalJSON serializes AgentRef rendering parent_id as JSON null when empty
// (the root orchestrator has no parent) instead of an empty string.
func (a *AgentRef) MarshalJSON() ([]byte, error) {
	if a == nil {
		return []byte("null"), nil
	}
	return json.Marshal(struct {
		InstanceID string `json:"instance_id"`
		Name       string `json:"name"`
		Role       string `json:"role"`
		ParentID   any    `json:"parent_id"`
	}{
		InstanceID: a.InstanceID,
		Name:       a.Name,
		Role:       a.Role,
		ParentID:   agentParentID(a.ParentID),
	})
}

// agentParentID returns the JSON value for the parent_id field: null when the
// agent is the root of the turn, the id string otherwise.
func agentParentID(id string) any {
	if id == "" {
		return nil
	}
	return id
}

type Usage struct {
	PromptTokens     int
	CompletionTokens int
	ToolCalls        int
	SpriteCPUMs      int64
	SpriteRAMGBMs    int64
	CostUSD          float64
}

// Event is one ATP stream envelope. V is the envelope version, Seq and ChatID
// are filled by the chat layer; TurnID carries the orchestrator completion id
// (cmpl_<ulid>) of the turn the event belongs to and is null for wire-only
// pings. Payload holds the type-specific fields.
type Event struct {
	V                     int            `json:"v"`
	ID                    string         `json:"id"`
	Seq                   int64          `json:"seq"`
	Timestamp             time.Time      `json:"ts"`
	ChatID                string         `json:"chat_id"`
	TurnID                *string        `json:"turn_id"`
	Agent                 *AgentRef      `json:"agent"`
	Type                  string         `json:"type"`
	Payload               map[string]any `json:"data"`
	ProjectID             string         `json:"-"`
	APIKeyID              string         `json:"-"`
	ActorAPIKeyID         string         `json:"-"`
	displayTextProvenance bool
	providerOutput        bool // Set only by internal provider-output producers; never serialized.
	preparedToolMetadata  bool // The native dispatcher prepared this metadata/result.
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

// NewEvent builds an ATP envelope filling V, ID and Timestamp. Seq, ChatID and
// TurnID are left at their zero values: the chat layer fills them. The payload
// map is stored as given; callers must not mutate it after emission.
func NewEvent(t string, agent *AgentRef, payload map[string]any) Event {
	return Event{
		V:         3,
		ID:        NewEventID(),
		Timestamp: time.Now().UTC(),
		Agent:     agent,
		Type:      t,
		Payload:   payload,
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
		e.TurnID = cloneTurnID(e.TurnID)
		e.Payload = copyEventPayload(e.Payload)
		out[i] = e
	}
	return out
}

// cloneTurnID deep-copies a turn id pointer so consumers never share or
// mutate the buffer's TurnID storage.
func cloneTurnID(t *string) *string {
	if t == nil {
		return nil
	}
	v := *t
	return &v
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
