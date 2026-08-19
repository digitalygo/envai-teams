package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
)

type Message struct {
	Role    string
	Content string
}

type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

type AssistantMessage struct {
	Role      string
	Content   string
	ToolCalls []ToolCall
}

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

// Provider is the LLM contract consumed by the runtime loop.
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
