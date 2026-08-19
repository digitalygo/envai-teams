package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
)

// Message is one chat message sent to the provider. Role is an
// OpenAI-compatible role ("system", "user", "assistant", "tool").
type Message struct {
	Role    string
	Content string
}

// ToolCall is an assistant tool invocation parsed from a provider response.
// Arguments is the raw JSON object string of the call.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// AssistantMessage is the assistant message of a provider response choice. It
// carries optional tool calls alongside text content.
type AssistantMessage struct {
	Role      string
	Content   string
	ToolCalls []ToolCall
}

// Tool is an OpenAI-function tool offered to the provider. Parameters is a
// JSON-schema object (see DelegateTaskTool).
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// ProviderResponse is the parsed non-streaming chat completion result. Model
// is the model reported by the provider.
type ProviderResponse struct {
	Message          AssistantMessage
	PromptTokens     int
	CompletionTokens int
	Model            string
	// CostUSD is the cost in USD reported by OpenRouter usage.cost; 0 when
	// absent.
	CostUSD float64
}

// Provider is the LLM contract consumed by the runtime loop (phase 2b).
type Provider interface {
	// Chat performs one non-streaming chat completion, honoring ctx for
	// cancellation and timeout.
	Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error)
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

// Error implements error.
func (e *ProviderError) Error() string {
	return fmt.Sprintf("provider: status %d: %s", e.StatusCode, boundedErrorText(e.Body))
}

// ParseToolArguments parses a tool call's JSON arguments object into a map.
// Malformed input yields a nil map and an error.
func ParseToolArguments(raw string) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("provider: parse tool arguments: %w", err)
	}
	return out, nil
}
