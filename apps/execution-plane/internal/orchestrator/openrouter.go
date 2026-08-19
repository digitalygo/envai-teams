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

const defaultOpenRouterBaseURL = "https://openrouter.ai/api/v1"

const defaultHTTPTimeout = 120 * time.Second

const maxSuccessBodyBytes = 4 << 20

const maxErrorBodyBytes = 4096

// OpenRouterClient is a minimal non-streaming HTTP client for the OpenRouter
// chat completions endpoint. The api key is held only in memory, never logged,
// and redacted from any error text.
type OpenRouterClient struct {
	httpClient *http.Client
	apiKey     string
	baseURL    string
}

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

// Chat implements Provider: one non-streaming chat completion. A cancelled
// context yields ErrProviderContextCancelled; a non-2xx response yields
// *ProviderError with a bounded, key-redacted body.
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

func boundedErrorText(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) > maxErrorBodyBytes {
		s = runeTruncate(s, maxErrorBodyBytes)
	}
	return strings.TrimSpace(s)
}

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
