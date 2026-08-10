// Package openrouter implements the minimal, context-aware OpenAI-compatible
// HTTP client used by the lab to talk to OpenRouter: chat completions and the
// live /models metadata endpoint. It lives here (inside the provider package)
// rather than in the top-level lab runtime so the wire contract, request
// serialization and response parsing are self-contained and unit-testable
// without a real LLM. It performs no retries by default (see WithMaxRetries) and
// exposes no fake provider. No secrets are logged and no request bodies are
// included in errors.
package provider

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
)

// role constants for OpenAI-compatible chat messages.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

const (
	// generationIDHeader is the OpenRouter response header carrying the
	// generation identifier.
	generationIDHeader = "X-Generation-Id"
	// defaultMaxTokens is applied when a request carries no explicit bound, so a
	// completion is never sent as an unbounded max_tokens request.
	defaultMaxTokens = 2048
	// defaultMaxRetries is the DEFAULT retry count: zero. Retrying is always an
	// explicit opt-in via WithMaxRetries and is never unbounded, so a retry can
	// never silently multiply provider requests or bills.
	defaultMaxRetries = 0
	// transientRetryBase is the initial backoff before a transient retry.
	transientRetryBase = 250 * time.Millisecond
)

// ErrEmptyMessages is returned when a chat request has no messages.
var ErrEmptyMessages = errors.New("provider: chat request has no messages")

// ChatMessage is an OpenAI-compatible message within a chat request. It supports
// system, user, assistant (optionally with tool_calls) and tool roles. For tool
// messages, ToolCallID is the caller's assistant tool-call identifier.
type ChatMessage struct {
	Role       string
	Content    string
	Name       string
	ToolCallID string
	ToolCalls  []ToolCall
}

// ToolFunction describes an OpenAI function tool definition offered to the model.
type ToolFunction struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// ToolDefinition is a tool offered to the model (type "function" typically).
type ToolDefinition struct {
	Type     string
	Function ToolFunction
}

// ChatRequest is the OpenAI-compatible chat completion request built by the lab.
type ChatRequest struct {
	Model             string
	Messages          []ChatMessage
	Tools             []ToolDefinition
	ToolChoice        string // "auto", "none" or "required" ("" => auto)
	ParallelToolCalls *bool  // enable parallel tool calls
	Temperature       *float64
	MaxTokens         int
}

// Client is the minimal provider chat interface used by the lab runtime.
type Client interface {
	// Chat performs one chat completion, honoring ctx for cancellation/timeout.
	Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error)
}

// OpenRouterClient is a context-aware HTTP client for the OpenRouter chat
// completions endpoint. The API key is held only in memory and never logged.
type OpenRouterClient struct {
	baseURL    string
	apiKey     string
	http       *http.Client
	maxRetries int
}

// OpenRouterOption configures an OpenRouterClient.
type OpenRouterOption func(*OpenRouterClient)

// WithHTTPClient overrides the underlying *http.Client (used in tests).
func WithHTTPClient(c *http.Client) OpenRouterOption {
	return func(o *OpenRouterClient) { o.http = c }
}

// WithMaxRetries caps the number of transient (429/5xx) retries.
func WithMaxRetries(n int) OpenRouterOption {
	return func(o *OpenRouterClient) { o.maxRetries = n }
}

// NewOpenRouterClient returns a client for a single chat-completions endpoint.
// apiKey is kept only in memory; it is never logged or returned in errors.
func NewOpenRouterClient(apiKey, baseURL string, opts ...OpenRouterOption) *OpenRouterClient {
	c := &OpenRouterClient{
		baseURL:    baseURL,
		apiKey:     apiKey,
		http:       &http.Client{},
		maxRetries: defaultMaxRetries,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// wire types for the OpenAI-compatible request body.

type wireToolCallReq struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type wireMessageReq struct {
	Role       string            `json:"role"`
	Content    string            `json:"content"`
	Name       string            `json:"name,omitempty"`
	ToolCallID string            `json:"tool_call_id,omitempty"`
	ToolCalls  []wireToolCallReq `json:"tool_calls,omitempty"`
}

type wireToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type wireToolDef struct {
	Type     string           `json:"type"`
	Function wireToolFunction `json:"function"`
}

type wireChatRequest struct {
	Model             string           `json:"model"`
	Messages          []wireMessageReq `json:"messages"`
	Tools             []wireToolDef    `json:"tools,omitempty"`
	ToolChoice        string           `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool            `json:"parallel_tool_calls,omitempty"`
	Temperature       *float64         `json:"temperature,omitempty"`
	MaxTokens         int              `json:"max_tokens,omitempty"`
}

// buildWireRequest converts a ChatRequest into its wire JSON form, bounded by an
// explicit max_tokens cap.
func buildWireRequest(req ChatRequest) ([]byte, error) {
	if len(req.Messages) == 0 {
		return nil, ErrEmptyMessages
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}
	w := wireChatRequest{
		Model:             req.Model,
		ToolChoice:        req.ToolChoice,
		ParallelToolCalls: req.ParallelToolCalls,
		Temperature:       req.Temperature,
		MaxTokens:         maxTokens,
	}
	for _, m := range req.Messages {
		wm := wireMessageReq{Role: m.Role, Content: m.Content, Name: m.Name, ToolCallID: m.ToolCallID}
		for _, tc := range m.ToolCalls {
			wm.ToolCalls = append(wm.ToolCalls, wireToolCallReq{
				ID:   tc.ID,
				Type: tc.Type,
			})
			wm.ToolCalls[len(wm.ToolCalls)-1].Function.Name = tc.Name
			// Tool-call arguments are echoed back as a JSON object string.
			wm.ToolCalls[len(wm.ToolCalls)-1].Function.Arguments = string(tc.Arguments)
		}
		w.Messages = append(w.Messages, wm)
	}
	for _, td := range req.Tools {
		w.Tools = append(w.Tools, wireToolDef{
			Type: td.Type,
			Function: wireToolFunction{
				Name:        td.Function.Name,
				Description: td.Function.Description,
				Parameters:  td.Function.Parameters,
			},
		})
	}
	return json.Marshal(w)
}

// Chat implements Client. It issues one OpenAI-compatible chat completion, honors
// ctx, retries a bounded number of times on transient failures, returns the parsed
// response (with RequestedModel and X-Generation-Id captured) and never leaks the
// API key or request body.
func (c *OpenRouterClient) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	body, err := buildWireRequest(req)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for attempt := 0; ; attempt++ {
		resp, err := c.doOnce(ctx, body)
		if err != nil {
			lastErr = err
			if shouldRetry(attempt, c.maxRetries, err) {
				_, retryAfter := responseRetryable(err)
				if !waitTransient(ctx, retryAfter, attempt) {
					return nil, ctx.Err()
				}
				continue
			}
			return nil, lastErr
		}
		resp.RequestedModel = req.Model
		return resp, nil
	}
}

// doOnce performs a single HTTP round-trip and parses the response or error.
func (c *OpenRouterClient) doOnce(ctx context.Context, body []byte) (*ChatResponse, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("provider: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)

	httpResp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("provider: request: %w", err)
	}
	defer httpResp.Body.Close()

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, fmt.Errorf("provider: read response: %w", err)
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return nil, &httpStatusError{StatusCode: httpResp.StatusCode, Body: respBody}
	}

	parsed, err := ParseChatResponse(respBody)
	if err != nil {
		return nil, err
	}
	parsed.GenerationID = httpResp.Header.Get(generationIDHeader)
	return &parsed, nil
}

// httpStatusError wraps a non-2xx provider response. It carries the status and a
// parsed message but never the API key or the raw request.
type httpStatusError struct {
	StatusCode int
	Body       []byte
}

// modelsEndpointSuffix is the OpenRouter model-metadata path relative to the
// API root, derived by replacing the trailing "/chat/completions" segment.
var modelsEndpointSuffix = "/models"

// modelsURL derives the OpenRouter model-metadata endpoint (GET /api/v1/models)
// from the chat-completions base URL. It is pure and unit-testable without any
// network or server, and prices are never hardcoded.
func modelsURL(chatCompletionsURL string) (string, error) {
	suffix := "/chat/completions"
	if !strings.HasSuffix(chatCompletionsURL, suffix) {
		return "", fmt.Errorf("provider: cannot derive models endpoint from %q: missing %q suffix", chatCompletionsURL, suffix)
	}
	return strings.TrimSuffix(chatCompletionsURL, suffix) + modelsEndpointSuffix, nil
}

// ModelsMetadata performs a context-aware GET against the live OpenRouter model
// metadata endpoint (derived from the chat-completions base URL) and returns the
// parsed per-model pricing. It is called by the runtime and counted as a provider
// request. Errors never include the API key or any raw request.
func (c *OpenRouterClient) ModelsMetadata(ctx context.Context) ([]ModelInfo, error) {
	url, err := modelsURL(c.baseURL)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("provider: build models metadata request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpResp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("provider: models metadata request: %w", err)
	}
	defer httpResp.Body.Close()
	body, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, fmt.Errorf("provider: read models metadata: %w", err)
	}
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider: models metadata status %d: %s", httpResp.StatusCode, ParseError(body).Error())
	}
	return ParseModelsMetadata(body)
}

// ErrModelNotFound is returned by ResolveModelPrice when the model is absent from
// live metadata.
var ErrModelNotFound = errors.New("provider: model not found in live metadata")

// ResolveModelPrice fetches live metadata and returns the exact pricing for the
// given model ID. A missing model yields ErrModelNotFound. The metadata request
// is counted as a provider request by the caller.
func (c *OpenRouterClient) ResolveModelPrice(ctx context.Context, modelID string) (ModelPrice, error) {
	models, err := c.ModelsMetadata(ctx)
	if err != nil {
		return ModelPrice{}, err
	}
	for _, m := range models {
		if m.ID == modelID {
			return m.Price, nil
		}
	}
	return ModelPrice{}, ErrModelNotFound
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("provider: status %d: %s", e.StatusCode, ParseError(e.Body).Error())
}

// responseRetryable reports whether an error is a transient failure worth a
// bounded retry (429 rate-limit or 5xx), and a per-request retry-after delay when
// provided.
func responseRetryable(err error) (bool, time.Duration) {
	var se *httpStatusError
	if !errors.As(err, &se) {
		return false, 0
	}
	switch {
	case se.StatusCode == http.StatusTooManyRequests:
		return true, transientRetryBase
	case se.StatusCode >= 500 && se.StatusCode < 600:
		return true, transientRetryBase
	default:
		return false, 0
	}
}

// shouldRetry reports whether another attempt should be made given the number of
// already-failed attempts (0-based), the configured retry cap and the last error.
// It is the single pure decision point for retry policy: retries only happen when
// a positive cap is configured (opt-in) and the failure is transient (429/5xx),
// and the total number of attempts never exceeds maxRetries+1, so retries stay
// bounded. Network/transport and client errors are never retried.
func shouldRetry(attempt, maxRetries int, err error) bool {
	if maxRetries <= 0 {
		return false
	}
	if attempt >= maxRetries {
		return false
	}
	retryable, _ := responseRetryable(err)
	return retryable
}

// waitTransient waits for the backoff or until ctx is done.
func waitTransient(ctx context.Context, d time.Duration, attempt int) bool {
	backoff := d * time.Duration(1<<attempt)
	t := time.NewTimer(backoff)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
