package orchestrator

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const defaultOpenRouterBaseURL = "https://openrouter.ai/api/v1"

const defaultHTTPTimeout = 120 * time.Second

const maxSuccessBodyBytes = 4 << 20

const maxErrorBodyBytes = 4096

// OpenRouterClient is a minimal non-streaming HTTP client for the OpenRouter
// chat completions endpoint. The api key is held only in memory, never logged,
// and redacted from any error text.
type OpenRouterClient struct {
	recorder        usage.Recorder
	providerAccount string
	httpClient      *http.Client
	apiKey          string
	baseURL         string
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
func (c *OpenRouterClient) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (out ProviderResponse, err error) {
	reqBody, err := json.Marshal(buildWireChatRequestWithPolicy(model, messages, tools, false, chatProviderPolicy(ctx)))
	if err != nil {
		return ProviderResponse{}, fmt.Errorf("provider: build chat request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return ProviderResponse{}, fmt.Errorf("provider: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)

	intent, err := c.beginUsage(ctx, model)
	if err != nil {
		return out, err
	}
	defer c.finishUsage(ctx, intent, &out, &err)
	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return ProviderResponse{}, fmt.Errorf("%w: %v", ErrProviderContextCancelled, err)
		}
		return ProviderResponse{}, fmt.Errorf("provider: request: %w", err)
	}
	defer func() { _ = httpResp.Body.Close() }()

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

// ChatStream implements StreamingProvider: one streaming chat completion over
// SSE. Each text fragment is delivered to onDelta as it arrives; streaming
// tool call fragments are merged by index into the returned response. A
// cancelled context yields ErrProviderContextCancelled; a non-2xx response
// yields *ProviderError.
func (c *OpenRouterClient) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(delta string) error) (out ProviderResponse, err error) {
	reqBody, err := json.Marshal(buildWireChatRequestWithPolicy(model, messages, tools, true, chatProviderPolicy(ctx)))
	if err != nil {
		return out, fmt.Errorf("provider: build chat request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return out, fmt.Errorf("provider: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)

	intent, err := c.beginUsage(ctx, model)
	if err != nil {
		return out, err
	}
	defer c.finishUsage(ctx, intent, &out, &err)
	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return out, fmt.Errorf("%w: %v", ErrProviderContextCancelled, err)
		}
		return out, fmt.Errorf("provider: request: %w", err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return out, c.statusError(httpResp.StatusCode, httpResp.Body)
	}

	out.Model = model
	var content string
	toolCalls := make(map[int]*ToolCall)
	var usage wireUsage
	scanner := bufio.NewScanner(httpResp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), maxSuccessBodyBytes)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			if errors.Is(err, context.Canceled) {
				return out, fmt.Errorf("%w: %v", ErrProviderContextCancelled, err)
			}
			return out, fmt.Errorf("provider: stream: %w", err)
		}
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			break
		}
		var chunk wireStreamChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			return out, fmt.Errorf("provider: parse stream chunk: %w", err)
		}
		if chunk.ID != "" {
			out.RequestID = chunk.ID
		}
		if chunk.Model != "" {
			out.Model = chunk.Model
		}
		applyWireUsage(&out, chunk.Usage)
		if len(chunk.Choices) > 0 {
			delta := chunk.Choices[0].Delta
			if delta.Content != nil && *delta.Content != "" {
				content += *delta.Content
				if onDelta != nil {
					if err := onDelta(*delta.Content); err != nil {
						return out, fmt.Errorf("provider: stream delta: %w", err)
					}
				}
			}
			for _, tc := range delta.ToolCalls {
				t := toolCalls[tc.Index]
				if t == nil {
					t = &ToolCall{}
					toolCalls[tc.Index] = t
				}
				if tc.ID != "" {
					t.ID = tc.ID
				}
				if tc.Function.Name != "" {
					t.Name = tc.Function.Name
				}
				t.Arguments += tc.Function.Arguments
			}
		}
		if chunk.Usage.PromptTokens != nil || chunk.Usage.CompletionTokens != nil || chunk.Usage.Cost != nil {
			usage = chunk.Usage
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			return out, fmt.Errorf("%w: %v", ErrProviderContextCancelled, err)
		}
		if ctx.Err() != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return out, fmt.Errorf("%w: %v", ErrProviderContextCancelled, ctx.Err())
			}
			return out, fmt.Errorf("provider: stream: %w", ctx.Err())
		}
		return out, fmt.Errorf("provider: read stream: %w", err)
	}

	out.Message.Content = content
	out.Message.Role = "assistant"
	idx := make([]int, 0, len(toolCalls))
	for i := range toolCalls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		out.Message.ToolCalls = append(out.Message.ToolCalls, *toolCalls[i])
	}
	applyWireUsage(&out, usage)
	if usage.PromptTokens != nil {
		out.PromptTokens = *usage.PromptTokens
	}
	if usage.CompletionTokens != nil {
		out.CompletionTokens = *usage.CompletionTokens
	}
	if usage.Cost != nil {
		out.CostUSD = *usage.Cost
	}
	return out, nil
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
	Role       string         `json:"role"`
	Content    string         `json:"content"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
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
	Model         string                      `json:"model"`
	Messages      []wireChatMessage           `json:"messages"`
	Tools         []wireToolDef               `json:"tools,omitempty"`
	Stream        bool                        `json:"stream,omitempty"`
	StreamOptions map[string]any              `json:"stream_options,omitempty"`
	Provider      *openrouter.ProviderRouting `json:"provider"`
}

type chatOptions struct {
	providerPolicy *openrouter.ProviderRouting
}

type chatOptionsKey struct{}

func withChatOptions(ctx context.Context, options chatOptions) context.Context {
	return context.WithValue(ctx, chatOptionsKey{}, options)
}

func chatProviderPolicy(ctx context.Context) openrouter.ProviderRouting {
	if options, ok := ctx.Value(chatOptionsKey{}).(chatOptions); ok && options.providerPolicy != nil {
		return *options.providerPolicy
	}

	return openrouter.Policy()
}

func buildWireChatRequest(model string, messages []Message, tools []Tool, stream bool) wireChatRequest {
	return buildWireChatRequestWithPolicy(model, messages, tools, stream, openrouter.Policy())
}

func buildWireChatRequestWithPolicy(model string, messages []Message, tools []Tool, stream bool, policy openrouter.ProviderRouting) wireChatRequest {
	w := wireChatRequest{Model: model, Stream: stream}
	w.Provider = &policy
	if stream {
		w.StreamOptions = map[string]any{"include_usage": true}
	}
	for _, m := range messages {
		wm := wireChatMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID}
		for _, tc := range m.ToolCalls {
			wm.ToolCalls = append(wm.ToolCalls, wireToolCall{
				ID:   tc.ID,
				Type: "function",
				Function: wireToolCallFunction{
					Name:      tc.Name,
					Arguments: tc.Arguments,
				},
			})
		}
		w.Messages = append(w.Messages, wm)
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

type wireToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type wireToolCall struct {
	ID       string               `json:"id"`
	Type     string               `json:"type"`
	Function wireToolCallFunction `json:"function"`
}

// wireStreamToolCall is one streaming tool_call delta: fragments arrive in
// separate chunks and are merged by Index.
type wireStreamToolCall struct {
	Index    int                  `json:"index"`
	ID       string               `json:"id"`
	Function wireToolCallFunction `json:"function"`
}

// wireStreamDelta is the delta carried by one streaming chunk. Content is
// nil/empty on tool call fragments and on the final usage-only chunk.
type wireStreamDelta struct {
	Content   *string              `json:"content"`
	ToolCalls []wireStreamToolCall `json:"tool_calls"`
}

// wireStreamChunk is one SSE data payload of a streaming response. The final
// include_usage chunk has empty choices and populated Usage.
type wireStreamChunk struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Delta wireStreamDelta `json:"delta"`
	} `json:"choices"`
	Usage wireUsage `json:"usage"`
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
	ExactCost        json.Number `json:"-"`
	PromptTokens     *int        `json:"prompt_tokens"`
	CompletionTokens *int        `json:"completion_tokens"`
	Cost             *float64    `json:"cost"`
}

type wireChatResponse struct {
	ID      string       `json:"id"`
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
	out.RequestID = w.ID
	applyWireUsage(&out, w.Usage)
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
