package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// defaultOpenRouterBaseURL is the OpenRouter API root used by
// NewOpenRouterClient when baseURL is empty.
const defaultOpenRouterBaseURL = "https://openrouter.ai/api/v1"

// defaultHTTPTimeout bounds every provider HTTP round-trip.
const defaultHTTPTimeout = 120 * time.Second

// maxSuccessBodyBytes is the hard cap on a successful (2xx) provider response
// body: a response that exceeds it yields an error instead of an unbounded
// read or allocation.
const maxSuccessBodyBytes = 4 << 20

// maxErrorBodyBytes bounds how much of a non-2xx provider response body is
// read, retained and rendered, so a misbehaving endpoint can never force an
// unbounded, unsanitized error message into logs.
const maxErrorBodyBytes = 4096

// OpenRouterClient is a minimal non-streaming HTTP client for the OpenRouter
// chat completions endpoint. The api key is held only in memory, never logged,
// and redacted from any error text.
type OpenRouterClient struct {
	httpClient *http.Client
	apiKey     string
	baseURL    string
}

// NewOpenRouterClient returns a client for the OpenRouter chat completions
// endpoint. An empty baseURL defaults to the OpenRouter API root; the HTTP
// client gets a 120s timeout.
func NewOpenRouterClient(apiKey, baseURL string) *OpenRouterClient {
	if baseURL == "" {
		baseURL = defaultOpenRouterBaseURL
	}
	return &OpenRouterClient{
		httpClient: &http.Client{Timeout: defaultHTTPTimeout},
		apiKey:     apiKey,
		baseURL:    strings.TrimSuffix(baseURL, "/"),
	}
}

// Chat implements Provider. It issues one non-streaming chat completion
// against {baseURL}/chat/completions. A cancelled context yields
// ErrProviderContextCancelled; a non-2xx response yields *ProviderError with a
// bounded, key-redacted body.
func (c *OpenRouterClient) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	reqBody, err := json.Marshal(buildWireChatRequest(model, messages, tools))
	if err != nil {
		return ProviderResponse{}, fmt.Errorf("provider: build chat request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return ProviderResponse{}, fmt.Errorf("provider: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)

	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return ProviderResponse{}, fmt.Errorf("%w: %v", ErrProviderContextCancelled, err)
		}
		return ProviderResponse{}, fmt.Errorf("provider: request: %w", err)
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return ProviderResponse{}, c.statusError(httpResp.StatusCode, httpResp.Body)
	}

	respBody, err := io.ReadAll(io.LimitReader(httpResp.Body, maxSuccessBodyBytes+1))
	if err != nil {
		return ProviderResponse{}, fmt.Errorf("provider: read response: %w", err)
	}
	if len(respBody) > maxSuccessBodyBytes {
		return ProviderResponse{}, errors.New("provider: response body exceeds 4 MiB cap")
	}
	return parseWireChatResponse(respBody)
}

// statusError builds a *ProviderError from a non-2xx response body: the body
// is bounded to maxErrorBodyBytes, every occurrence of the api key is redacted
// in place, and the byte cap is enforced AGAIN after redaction with a UTF-8
// safe cut (replacing a short secret can expand the body).
func (c *OpenRouterClient) statusError(code int, r io.Reader) *ProviderError {
	body, _ := io.ReadAll(io.LimitReader(r, maxErrorBodyBytes))
	s := string(body)
	if c.apiKey != "" && len(s) > 0 {
		s = strings.ReplaceAll(s, c.apiKey, "[REDACTED]")
	}
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) > maxErrorBodyBytes {
		s = runeTruncate(s, maxErrorBodyBytes)
	}
	return &ProviderError{StatusCode: code, Body: s}
}

// boundedErrorText renders a sanitized, bounded diagnostic message from an
// error body: valid UTF-8, capped at maxErrorBodyBytes on a rune boundary and
// trimmed.
func boundedErrorText(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) > maxErrorBodyBytes {
		s = runeTruncate(s, maxErrorBodyBytes)
	}
	return strings.TrimSpace(s)
}

// runeTruncate returns the longest prefix of s whose byte length is <=
// maxBytes and ends on a UTF-8 rune boundary.
func runeTruncate(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	i := maxBytes
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

// wire types mirror the OpenAI-compatible request and response JSON.

type wireChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type wireToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type wireToolDef struct {
	Type     string           `json:"type"`
	Function wireToolFunction `json:"function"`
}

type wireChatRequest struct {
	Model    string            `json:"model"`
	Messages []wireChatMessage `json:"messages"`
	Tools    []wireToolDef     `json:"tools,omitempty"`
}

// buildWireChatRequest converts a provider call into its wire JSON form.
// tool_choice is intentionally omitted (auto default); the tools field is
// omitted entirely when no tools are offered.
func buildWireChatRequest(model string, messages []Message, tools []Tool) wireChatRequest {
	w := wireChatRequest{Model: model}
	for _, m := range messages {
		w.Messages = append(w.Messages, wireChatMessage{Role: m.Role, Content: m.Content})
	}
	if len(tools) > 0 {
		for _, t := range tools {
			w.Tools = append(w.Tools, wireToolDef{
				Type: "function",
				Function: wireToolFunction{
					Name:        t.Name,
					Description: t.Description,
					Parameters:  t.Parameters,
				},
			})
		}
	}
	return w
}

type wireToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type wireResponseMessage struct {
	Role      string         `json:"role"`
	Content   *string        `json:"content"`
	ToolCalls []wireToolCall `json:"tool_calls"`
}

type wireChoice struct {
	Message wireResponseMessage `json:"message"`
}

type wireUsage struct {
	PromptTokens     *int     `json:"prompt_tokens"`
	CompletionTokens *int     `json:"completion_tokens"`
	Cost             *float64 `json:"cost"`
}

type wireChatResponse struct {
	Model   string       `json:"model"`
	Choices []wireChoice `json:"choices"`
	Usage   wireUsage    `json:"usage"`
}

// parseWireChatResponse parses a 2xx chat completion body into
// ProviderResponse, taking the first choice.
func parseWireChatResponse(body []byte) (ProviderResponse, error) {
	var w wireChatResponse
	if err := json.Unmarshal(body, &w); err != nil {
		return ProviderResponse{}, fmt.Errorf("provider: parse chat response: %w", err)
	}
	var out ProviderResponse
	out.Model = w.Model
	if len(w.Choices) > 0 {
		m := w.Choices[0].Message
		out.Message.Role = m.Role
		if m.Content != nil {
			out.Message.Content = *m.Content
		}
		for _, tc := range m.ToolCalls {
			out.Message.ToolCalls = append(out.Message.ToolCalls, ToolCall{
				ID:        tc.ID,
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
			})
		}
	}
	if w.Usage.PromptTokens != nil {
		out.PromptTokens = *w.Usage.PromptTokens
	}
	if w.Usage.CompletionTokens != nil {
		out.CompletionTokens = *w.Usage.CompletionTokens
	}
	if w.Usage.Cost != nil {
		out.CostUSD = *w.Usage.Cost
	}
	return out, nil
}
