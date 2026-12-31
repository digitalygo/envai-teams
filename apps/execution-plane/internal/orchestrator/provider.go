package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
)

type Message struct {
	providerReasoning wireReasoningContinuation
	Role              string
	Content           string
	Attachment        bool
	Files             []attachments.NativeFile
	// ToolCalls carries the assistant tool calls of this message: the
	// provider wire format serializes them as tool_calls so a multi-turn
	// tool loop keeps the provider's call ids stable across requests.
	ToolCalls []ToolCall
	// ToolCallID is the provider tool call id a role=tool message answers;
	// the provider wire format serializes it as tool_call_id.
	ToolCallID         string
	approvedResultMark *approvedToolResultMark
	wikiCorrelationID  string
	clientCorrelation  *clientToolCorrelation
	// PIIPreparedTail is the length of the already-protected attachment frame
	// appended by the chat runtime. It is never accepted on the client wire.
	PIIPreparedTail       int  `json:"-"`
	PIIPreparedToolResult bool `json:"-"` // Runtime-owned native metadata or an already-protected wiki read.
	piiPrepared           bool
	providerText          bool // Trusted runtime-produced model text; never serialized.
	protectedHistory      bool
	// Compact marks a system message that carries a compaction summary: it
	// is persisted into chat_contexts as {role:"system", compact:true} and
	// never appears in the provider wire format (openrouter.go serializes
	// only the wire-relevant fields).
	Compact bool
}

type ToolCall struct {
	ID                      string
	Name                    string
	Arguments               string
	approvedMark            *approvedToolCallMark
	wikiCorrelationID       string
	clientCorrelation       *clientToolCorrelation
	protectedPaging         bool
	protectedLexicalNumeric bool                 // Exact offered current client schema with lexical numeric controls.
	numericSchema           numericSchemaProfile // Scoped current/closed-pair registry evidence, never serialized.
	piiBinding              *toolPIIBinding
	piiArgumentsPrepared    bool
	historicalNumeric       bool // Registry-matched closed historical pair, never a dispatch authorization.
}

type approvedToolCallMark struct {
	projectID       string
	turnID          string
	correlationID   string
	toolName        string
	argumentsDigest [32]byte
}

type approvedToolResultMark struct {
	projectID     string
	turnID        string
	correlationID string
	toolName      string
}

type AssistantMessage struct {
	providerReasoning wireReasoningContinuation
	Role              string
	Content           string
	ToolCalls         []ToolCall
}

type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
	// Kind discriminates the ATP tool family (server, client, knowledge,
	// code). It is a runtime-only field and is never serialized.
	Kind string                `json:"-"`
	PII  clienttools.PIIPolicy `json:"-"`
}

// ProviderResponse is the parsed non-streaming chat completion result. Model
// is the model reported by the provider.
type ProviderResponse struct {
	outputCapIncomplete  bool
	providerFinishReason string
	Message              AssistantMessage
	PromptTokens         int
	CompletionTokens     int
	Model                string

	CostUSD                   float64
	CostPresent               bool
	ProviderCost              *string
	RequestID                 string
	servingProvider           string
	InvocationID              string
	InputTokensObserved       *int
	OutputTokensObserved      *int
	CachedReadTokensObserved  *int
	CachedWriteTokensObserved *int
	SettlementNotices         []billing.Notice
}

// Provider is the LLM contract consumed by the runtime loop.
type Provider interface {
	// Chat performs one non-streaming chat completion, honoring ctx for
	// cancellation and timeout.
	Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error)
}

// StreamingProvider is implemented by providers that can deliver incremental
// text deltas. The runtime prefers it over Provider.Chat when present: each
// delta becomes an agent.text.delta event and the final accumulated text a
// agent.text.done event.
type StreamingProvider interface {
	Provider
	// ChatStream performs one chat completion and calls onDelta with each
	// incremental text fragment as it arrives. onDelta returning a non-nil
	// error aborts the stream and is returned (wrapped). The returned
	// ProviderResponse carries the full accumulated content, the terminal
	// tool calls and the usage.
	ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(delta string) error) (ProviderResponse, error)
}

// ErrProviderContextCancelled is returned when a chat completion is cancelled
// via its context. It wraps context.Canceled so errors.Is matches both values.
var ErrProviderContextCancelled = fmt.Errorf("provider: request cancelled: %w", context.Canceled)

// ProviderError is a non-2xx provider response. Body is the sanitized,
// api-key-redacted and bounded (max 4 KiB) response body.
type ProviderError struct {
	StatusCode int
	Body       string
}

func (e *ProviderError) Error() string {
	return fmt.Sprintf("provider: status %d: %s", e.StatusCode, boundedErrorText(e.Body))
}

func ParseToolArguments(raw string) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("provider: parse tool arguments: %w", err)
	}
	return out, nil
}
