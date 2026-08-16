// Package provider defines the minimal OpenAI-compatible response and request
// model used by the lab, plus the OpenRouter-specific HTTP client and parsing
// for usage, tool calls, reasoning tokens, cost and live model pricing. The
// real, context-aware HTTP client (chat completions and live /models metadata)
// lives here in this package; it performs no retries by default, exposes no fake
// provider and is unit-testable purely (serialization, parsing, retry
// classification) without any server.
package provider

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Usage records token usage and, when reported by the provider, the actual cost
// in USD. CostReported is set to true whenever the provider body carries a
// usage.cost field — even when its value is 0 — so a provider-reported cost of
// zero is never conflated with a call whose cost is unknown/absent. ReasoningTokens
// is surfaced from the documented nested form
// usage.completion_tokens_details.reasoning_tokens (and the supported top-level
// compatibility form) so it is auditable separately from completion tokens.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	ReasoningTokens  int
	CostUSD          float64
	CostReported     bool
}

// Price holds per-1k-token prices used to estimate cost only when the provider
// does not report an actual usage cost.
type Price struct {
	PromptUSDPer1K     float64
	CompletionUSDPer1K float64
}

// EstimateCostUSD estimates cost from token usage and prices. Estimates must
// always be flagged Estimated, never Actual.
func (u Usage) EstimateCostUSD(p Price) float64 {
	return float64(u.PromptTokens)/1000*p.PromptUSDPer1K +
		float64(u.CompletionTokens)/1000*p.CompletionUSDPer1K
}

// CostSource distinguishes where a monetary cost value originates. The three
// values are distinct and must never be conflated.
type CostSource string

const (
	// CostSourceActual is a real cost reported by the provider (usage.cost).
	CostSourceActual CostSource = "actual"
	// CostSourceEstimated is a cost computed locally from provider prices.
	CostSourceEstimated CostSource = "estimated"
	// CostSourceUnknown marks a call with no cost known.
	CostSourceUnknown CostSource = "unknown"
)

// CostSourceForUsage returns Actual whenever the provider reported a usage.cost
// (CostReported), including a zero value, or carries a positive cost; otherwise
// Unknown. An estimated cost without a provider-reported value must never be
// flagged Actual.
func CostSourceForUsage(u Usage) CostSource {
	if u.CostReported || u.CostUSD > 0 {
		return CostSourceActual
	}
	return CostSourceUnknown
}

// ProviderRouting is the OpenRouter `provider` request field: preferred
// provider order with optional fallbacks. AllowFallbacks may be nil; a nil
// routing value on ChatRequest means the field is omitted entirely.
type ProviderRouting struct {
	Order          []string
	AllowFallbacks *bool
}

// ToolCall is an assistant tool invocation parsed from a response.
type ToolCall struct {
	ID        string
	Name      string
	Type      string
	Arguments json.RawMessage
}

// Message is an assistant message within a choice.
type Message struct {
	Role      string
	Content   string
	ToolCalls []ToolCall
}

// ToolCallsByName returns the tool calls matching the given tool name, in order.
func (m Message) ToolCallsByName(name string) []ToolCall {
	var out []ToolCall
	for _, c := range m.ToolCalls {
		if c.Name == name {
			out = append(out, c)
		}
	}
	return out
}

// Choice is a single completion choice.
type Choice struct {
	Index        int
	Message      Message
	FinishReason string
}

// ChatResponse is the parsed OpenAI-compatible response. Model is the model
// REPORTED by the provider; RequestedModel is captured separately so provider
// routing/aliasing never corrupts the requested-model audit trail. GenerationID
// is the OpenRouter X-Generation-Id header, used to correlate/look up a call.
type ChatResponse struct {
	ID             string
	Model          string
	RequestedModel string
	GenerationID   string
	Choices        []Choice
	Usage          Usage
}

// wire types mirror the JSON structure for parsing.
type wireToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

type wireMessage struct {
	Role      string         `json:"role"`
	Content   *string        `json:"content"`
	ToolCalls []wireToolCall `json:"tool_calls"`
}

type wireChoice struct {
	Index        int         `json:"index"`
	Message      wireMessage `json:"message"`
	FinishReason string      `json:"finish_reason"`
}

type wireUsage struct {
	PromptTokens            *int `json:"prompt_tokens"`
	CompletionTokens        *int `json:"completion_tokens"`
	TotalTokens             *int `json:"total_tokens"`
	ReasoningTokens         *int `json:"reasoning_tokens"`
	CompletionTokensDetails *struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
	Cost *float64 `json:"cost"`
}

type wireResponse struct {
	ID      string       `json:"id"`
	Model   string       `json:"model"`
	Choices []wireChoice `json:"choices"`
	Usage   wireUsage    `json:"usage"`
}

// ParseChatResponse parses an OpenAI-compatible chat completion response body.
func ParseChatResponse(body []byte) (ChatResponse, error) {
	var resp ChatResponse
	if len(body) == 0 {
		return resp, errors.New("provider: empty response body")
	}
	var w wireResponse
	if err := json.Unmarshal(body, &w); err != nil {
		return resp, fmt.Errorf("provider: parse chat response: %w", err)
	}
	resp.ID = w.ID
	resp.Model = w.Model
	for _, c := range w.Choices {
		msg := Message{Role: c.Message.Role}
		if c.Message.Content != nil {
			msg.Content = *c.Message.Content
		}
		for _, tc := range c.Message.ToolCalls {
			msg.ToolCalls = append(msg.ToolCalls, ToolCall{
				ID:        tc.ID,
				Name:      tc.Function.Name,
				Type:      tc.Type,
				Arguments: unwrapArguments(tc.Function.Arguments),
			})
		}
		resp.Choices = append(resp.Choices, Choice{
			Index:        c.Index,
			Message:      msg,
			FinishReason: c.FinishReason,
		})
	}
	u := w.Usage
	if u.PromptTokens != nil {
		resp.Usage.PromptTokens = *u.PromptTokens
	}
	if u.CompletionTokens != nil {
		resp.Usage.CompletionTokens = *u.CompletionTokens
	}
	if u.TotalTokens != nil {
		resp.Usage.TotalTokens = *u.TotalTokens
	}
	if u.Cost != nil {
		resp.Usage.CostUSD = *u.Cost
		// Presence of usage.cost is recorded independently of its value, so a
		// provider-reported cost of zero is still flagged as reported.
		resp.Usage.CostReported = true
	}
	// Primary: documented nested completion_tokens_details.reasoning_tokens.
	if u.CompletionTokensDetails != nil && u.CompletionTokensDetails.ReasoningTokens != nil {
		resp.Usage.ReasoningTokens = *u.CompletionTokensDetails.ReasoningTokens
	} else if u.ReasoningTokens != nil {
		resp.Usage.ReasoningTokens = *u.ReasoningTokens
	}
	return resp, nil
}

// unwrapArguments normalizes a tool call's arguments field. OpenRouter encodes
// arguments as a JSON string; decode it to the underlying JSON object. When the
// provider sends a raw object, it is returned unchanged. It NEVER returns
// syntactically invalid JSON: malformed input (including truncated objects or
// strings) yields "{}" so the executor surfaces a structured invalid_args error
// while the echo stays protocol-valid. Echoing malformed tool-call arguments
// back to the provider corrupts the next request (observed as an upstream 400
// invalid_parameter that kills the whole session under load); "{}" keeps the
// echo valid and the tool executor still surfaces the parse error.
func unwrapArguments(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var out json.RawMessage
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return json.RawMessage("{}") // truncated/invalid string-encoded args
		}
		out = json.RawMessage(s)
	} else {
		out = raw
	}
	if !json.Valid(out) {
		return json.RawMessage("{}") // truncated/invalid raw args
	}
	return out
}

// ParseToolArguments parses a tool call's arguments JSON into v.
func ParseToolArguments(raw []byte, v interface{}) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("provider: parse tool arguments: %w", err)
	}
	return nil
}

// ParseError parses an OpenAI-compatible error body and returns a descriptive
// error. It never includes headers, raw requests or secrets.
func ParseError(body []byte) error {
	var w struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if len(body) == 0 {
		return errors.New("provider: empty error response")
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return fmt.Errorf("provider: parse error body: %w", err)
	}
	// Normalize OpenRouter rate-limit phrasing.
	msg := w.Error.Message
	if msg == "" {
		msg = "provider error"
	}
	if w.Error.Type != "" {
		msg = fmt.Sprintf("%s (%s)", msg, w.Error.Type)
	}
	return errors.New(msg)
}
