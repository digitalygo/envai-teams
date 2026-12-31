package orchestrator

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const defaultOpenRouterBaseURL = "https://openrouter.ai/api/v1"

const maxSuccessBodyBytes = 4 << 20

const maxErrorBodyBytes = 4096

type FileResolver interface {
	Resolve(context.Context, attachments.NativeFile) ([]byte, error)
}

// OpenRouterClient is a minimal non-streaming HTTP client for the OpenRouter
// chat completions endpoint. The api key is held only in memory, never logged,
// and redacted from any error text.
type OpenRouterClient struct {
	recorder        usage.Recorder
	providerAccount string
	httpClient      *http.Client
	streamTimeouts  openRouterTimeouts
	apiKey          string
	baseURL         string
	files           FileResolver
	billing         BillingLedger
	catalogRouting  OpenRouterCatalogRouting
}

func (c *OpenRouterClient) SetFileResolver(resolver FileResolver) {
	c.files = resolver
}

func NewOpenRouterClient(apiKey, baseURL string) *OpenRouterClient {
	if baseURL == "" {
		baseURL = defaultOpenRouterBaseURL
	}
	timeouts := openRouterTimeoutsFromEnv()
	return &OpenRouterClient{
		httpClient:     &http.Client{Timeout: timeouts.firstEvent},
		streamTimeouts: timeouts,
		apiKey:         apiKey,
		baseURL:        strings.TrimSuffix(baseURL, "/"),
	}
}

// Chat implements Provider: one non-streaming chat completion. A cancelled
// context yields ErrProviderContextCancelled; a non-2xx response yields
// *ProviderError with a bounded, key-redacted body.
func (c *OpenRouterClient) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (out ProviderResponse, err error) {
	nativeFiles := messagesHaveNativeFiles(messages)
	policy, err := c.providerPolicy(ctx, model, messages)
	if err != nil {
		return ProviderResponse{}, err
	}
	wire, err := buildWireChatRequestWithFilesAndPolicy(ctx, c.files, model, messages, tools, false, policy)
	if err != nil {
		return ProviderResponse{}, err
	}
	intent, err := c.beginUsage(ctx, model)
	if err != nil {
		if c.billingEnabled() {
			return out, mapBillingError(err)
		}
		return out, err
	}
	reservation, resErr := c.reserveFor(ctx, intent)
	if resErr != nil {
		c.recordDeniedCall(ctx, intent, resErr, &out)
		return out, resErr
	}
	if err := applySpendBounds(&wire, reservation); err != nil {
		return out, errors.Join(err, c.releaseNoCallReservation(ctx, intent, reservation, &out))
	}
	reqBody, err := json.Marshal(wire)
	if err != nil {
		return ProviderResponse{}, fmt.Errorf("provider: build chat request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return ProviderResponse{}, fmt.Errorf("provider: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	openrouter.SetAppAttribution(httpReq.Header)
	if intent.ID != "" {
		httpReq.Header.Set("X-OpenRouter-Metadata", "enabled")
	}

	defer c.finishUsage(ctx, intent, reservation, &out, &err)
	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return ProviderResponse{}, fmt.Errorf("%w: %v", ErrProviderContextCancelled, err)
		}
		return ProviderResponse{}, fmt.Errorf("provider: request: %w", err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return ProviderResponse{}, c.statusError(httpResp.StatusCode, httpResp.Body, nativeFiles)
	}

	respBody, err := io.ReadAll(io.LimitReader(httpResp.Body, maxSuccessBodyBytes+1))
	if err != nil {
		return ProviderResponse{}, fmt.Errorf("provider: read response: %w", err)
	}
	if len(respBody) > maxSuccessBodyBytes {
		return ProviderResponse{}, errors.New("provider: response body exceeds 4 MiB cap")
	}
	out, err = parseWireChatResponse(respBody)
	if err == nil && wire.MaxTokens > 0 {
		out.outputCapIncomplete = explicitOutputCapIncomplete(out, wire.MaxTokens, true)
	}
	return out, err
}

// ChatStream implements StreamingProvider: one streaming chat completion over
// SSE. Each text fragment is delivered to onDelta as it arrives; streaming
// tool call fragments are merged by index into the returned response. A
// cancelled context yields ErrProviderContextCancelled; a non-2xx response
// yields *ProviderError.
func (c *OpenRouterClient) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(delta string) error) (out ProviderResponse, err error) {
	nativeFiles := messagesHaveNativeFiles(messages)
	policy, err := c.providerPolicy(ctx, model, messages)
	if err != nil {
		return out, err
	}
	wire, err := buildWireChatRequestWithFilesAndPolicy(ctx, c.files, model, messages, tools, true, policy)
	if err != nil {
		return out, err
	}
	intent, err := c.beginUsage(ctx, model)
	if err != nil {
		if c.billingEnabled() {
			return out, mapBillingError(err)
		}
		return out, err
	}
	reservation, resErr := c.reserveFor(ctx, intent)
	if resErr != nil {
		c.recordDeniedCall(ctx, intent, resErr, &out)
		return out, resErr
	}
	if err := applySpendBounds(&wire, reservation); err != nil {
		return out, errors.Join(err, c.releaseNoCallReservation(ctx, intent, reservation, &out))
	}
	reqBody, err := json.Marshal(wire)
	if err != nil {
		return out, fmt.Errorf("provider: build chat request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return out, fmt.Errorf("provider: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	openrouter.SetAppAttribution(httpReq.Header)
	if intent.ID != "" {
		httpReq.Header.Set("X-OpenRouter-Metadata", "enabled")
	}

	defer c.finishUsage(ctx, intent, reservation, &out, &err)
	watchdog := newOpenRouterStreamWatchdog(ctx, c.streamTimeouts)
	defer watchdog.close()
	streamClient := *c.httpClient
	streamClient.Timeout = 0
	httpResp, err := streamClient.Do(httpReq.WithContext(watchdog.ctx))
	if err != nil {
		if timeoutErr := watchdog.timeoutError(); timeoutErr != nil {
			return out, timeoutErr
		}
		if errors.Is(err, context.Canceled) {
			return out, fmt.Errorf("%w: %v", ErrProviderContextCancelled, err)
		}
		return out, fmt.Errorf("provider: request: %w", err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return out, c.statusError(httpResp.StatusCode, httpResp.Body, nativeFiles)
	}

	var content string
	toolCalls := make(map[int]*ToolCall)
	var usage wireUsage
	var complete bool
	var finishConflict bool
	var servingProvider string
	var providerConflict bool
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
			if err := watchdog.event(); err != nil {
				return out, err
			}
			complete = true
			break
		}
		var chunk wireStreamChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			return out, fmt.Errorf("provider: parse stream chunk: %w", err)
		}
		if err := watchdog.event(); err != nil {
			return out, err
		}
		if nativeFiles && len(chunk.Error) > 0 {
			return out, midStreamProviderError(chunk.Error, c.apiKey)
		}
		if chunk.ID != "" {
			out.RequestID = chunk.ID
		}
		if chunk.Model != "" {
			out.Model = chunk.Model
		}
		if name := selectedServingProvider(chunk.RoutingMetadata); name != "" {
			providerConflict = providerConflict || (servingProvider != "" && servingProvider != name)
			servingProvider = name
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			providerConflict = true
		}
		applyWireUsage(&out, chunk.Usage)
		if len(chunk.Choices) > 0 {
			if reason := chunk.Choices[0].FinishReason; reason != "" {
				finishConflict = finishConflict || (out.providerFinishReason != "" && out.providerFinishReason != reason)
				out.providerFinishReason = reason
			}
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
	watchdog.close()
	if timeoutErr := watchdog.timeoutError(); timeoutErr != nil {
		return out, timeoutErr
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

	if complete && !providerConflict {
		out.servingProvider = servingProvider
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
	if wire.MaxTokens > 0 {
		out.outputCapIncomplete = explicitOutputCapIncomplete(out, wire.MaxTokens, complete && !finishConflict && !providerConflict)
	}
	return out, nil
}

var binaryDataURL = regexp.MustCompile(`data:[a-zA-Z0-9.+-]+/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=\r\n]+`)

var longBase64 = regexp.MustCompile(`[A-Za-z0-9+/]{512,}={0,2}`)

var providerErrorCodePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

var providerRequestIDPattern = regexp.MustCompile(`^req_[A-Za-z0-9]{1,64}$`)

const redactedProviderErrorMarker = "[REDACTED_PROVIDER_ERROR]"

func redactBinaryPayloads(s string) string {
	s = binaryDataURL.ReplaceAllString(s, "[REDACTED_BINARY]")
	return longBase64.ReplaceAllString(s, "[REDACTED_BINARY]")
}

func (c *OpenRouterClient) statusError(code int, r io.Reader, nativeFiles bool) *ProviderError {
	body, _ := io.ReadAll(io.LimitReader(r, maxErrorBodyBytes))
	s := string(body)
	if c.apiKey != "" && len(s) > 0 {
		s = strings.ReplaceAll(s, c.apiKey, "[REDACTED]")
	}
	if nativeFiles {
		return &ProviderError{StatusCode: code, Body: renderSafeProviderError(safeProviderErrorFields(s))}
	}
	s = redactBinaryPayloads(s)
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) > maxErrorBodyBytes {
		s = runeTruncate(s, maxErrorBodyBytes)
	}
	return &ProviderError{StatusCode: code, Body: s}
}

func midStreamProviderError(raw []byte, apiKey string) error {
	payload := string(raw)
	if apiKey != "" {
		payload = strings.ReplaceAll(payload, apiKey, "[REDACTED]")
	}
	fields := parseSafeProviderError([]byte(payload))
	status := 502
	if numeric, err := strconv.Atoi(fields.Code); err == nil && numeric >= 400 && numeric < 600 {
		status = numeric
	}
	return &ProviderError{StatusCode: status, Body: renderSafeProviderError(fields)}
}

type safeProviderError struct {
	Code      string
	RequestID string
}

func safeProviderErrorFields(body string) safeProviderError {
	var envelope struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err == nil && len(envelope.Error) > 0 {
		return parseSafeProviderError(envelope.Error)
	}
	return parseSafeProviderError([]byte(body))
}

func parseSafeProviderError(raw []byte) safeProviderError {
	var envelope struct {
		Code      json.RawMessage `json:"code"`
		RequestID string          `json:"request_id"`
		Metadata  struct {
			RequestID string `json:"request_id"`
		} `json:"metadata"`
	}
	var fields safeProviderError
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fields
	}
	var rawCode any
	if json.Unmarshal(envelope.Code, &rawCode) == nil {
		fields.Code = stableProviderCode(rawCode)
	}
	fields.RequestID = stableProviderRequestID(envelope.Metadata.RequestID)
	if fields.RequestID == "" {
		fields.RequestID = stableProviderRequestID(envelope.RequestID)
	}
	return fields
}

func stableProviderCode(raw any) string {
	switch value := raw.(type) {
	case float64:
		if value == float64(int64(value)) && value >= 100 && value < 600 {
			return fmt.Sprintf("%d", int64(value))
		}
		return ""
	case string:
		if providerErrorCodePattern.MatchString(value) {
			return value
		}
		return ""
	default:
		return ""
	}
}

func stableProviderRequestID(raw string) string {
	if providerRequestIDPattern.MatchString(raw) {
		return raw
	}
	return ""
}

func renderSafeProviderError(fields safeProviderError) string {
	parts := []string{redactedProviderErrorMarker}
	if fields.Code != "" {
		parts = append(parts, "code="+fields.Code)
	}
	if fields.RequestID != "" {
		parts = append(parts, "request_id="+fields.RequestID)
	}
	return strings.Join(parts, " ")
}

func messagesHaveNativeFiles(messages []Message) bool {
	for i := range messages {
		if len(messages[i].Files) > 0 {
			return true
		}
	}
	return false
}

func boundedErrorText(s string) string {
	s = redactBinaryPayloads(s)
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

type wireReasoningContinuation struct {
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
	Reasoning        json.RawMessage `json:"reasoning,omitempty"`
}

type wireChatMessage struct {
	wireReasoningContinuation
	Role       string         `json:"role"`
	Content    any            `json:"content"`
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

type wireContentPart struct {
	Type       string     `json:"type"`
	Text       string     `json:"text,omitempty"`
	File       *wireFile  `json:"file,omitempty"`
	ImageURL   *wireURL   `json:"image_url,omitempty"`
	InputAudio *wireAudio `json:"input_audio,omitempty"`
	VideoURL   *wireURL   `json:"video_url,omitempty"`
}

type wireFile struct {
	Filename string `json:"filename"`
	FileData string `json:"file_data"`
}

type wireURL struct {
	URL string `json:"url"`
}

type wireAudio struct {
	Data   string `json:"data"`
	Format string `json:"format"`
}

type wirePlugin struct {
	ID  string         `json:"id"`
	PDF *wirePDFParser `json:"pdf,omitempty"`
}

type wirePDFParser struct {
	Engine string `json:"engine"`
}

type wireChatRequest struct {
	Model          string                      `json:"model"`
	Messages       []wireChatMessage           `json:"messages"`
	Tools          []wireToolDef               `json:"tools,omitempty"`
	Stream         bool                        `json:"stream,omitempty"`
	StreamOptions  map[string]any              `json:"stream_options,omitempty"`
	Provider       *openrouter.ProviderRouting `json:"provider"`
	Reasoning      *wireReasoning              `json:"reasoning,omitempty"`
	MaxTokens      int                         `json:"max_tokens,omitempty"`
	Plugins        []wirePlugin                `json:"plugins,omitempty"`
	ResponseFormat map[string]any              `json:"response_format,omitempty"`
}

type wireReasoning struct {
	Effort string `json:"effort"`
}

type chatOptions struct {
	providerPolicy *openrouter.ProviderRouting
	responseFormat map[string]any
}

type chatOptionsKey struct{}

func withChatOptions(ctx context.Context, options chatOptions) context.Context {
	return context.WithValue(ctx, chatOptionsKey{}, options)
}

func buildWireChatRequest(model string, messages []Message, tools []Tool, stream bool) wireChatRequest {
	return buildWireChatRequestWithPolicy(model, messages, tools, stream, openrouter.Policy())
}

func buildWireChatRequestWithPolicy(model string, messages []Message, tools []Tool, stream bool, policy openrouter.ProviderRouting) wireChatRequest {
	w, _ := buildWireChatRequestWithFilesAndPolicy(context.Background(), nil, model, messages, tools, stream, policy)
	return w
}

func buildWireChatRequestWithFiles(ctx context.Context, resolver FileResolver, model string, messages []Message, tools []Tool, stream bool) (wireChatRequest, error) {
	return buildWireChatRequestWithFilesAndPolicy(ctx, resolver, model, messages, tools, stream, openrouter.Policy())
}

func buildWireChatRequestWithFilesAndPolicy(ctx context.Context, resolver FileResolver, model string, messages []Message, tools []Tool, stream bool, policy openrouter.ProviderRouting) (wireChatRequest, error) {
	w := wireChatRequest{Model: model, Stream: stream}
	if options, ok := ctx.Value(chatOptionsKey{}).(chatOptions); ok {
		w.ResponseFormat = options.responseFormat
	}
	if messagesHaveNativeFiles(messages) {
		allow := false
		policy.AllowFallbacks = &allow
	}
	if effort := usage.ReasoningEffortFromContext(ctx); effort != usage.DefaultReasoningEffort {
		required := true
		policy.RequireParameters = &required
		w.Reasoning = &wireReasoning{Effort: effort}
	}
	if maxTokens := maxOutputTokensFromContext(ctx); maxTokens > 0 {
		required := true
		policy.RequireParameters = &required
		w.MaxTokens = maxTokens
	}
	w.Provider = &policy
	if stream {
		w.StreamOptions = map[string]any{"include_usage": true}
	}
	hasPDF := false
	for _, m := range messages {
		content := any(m.Content)
		if len(m.Files) > 0 {
			parts := make([]wireContentPart, 0, len(m.Files)+1)
			if m.Content != "" {
				parts = append(parts, wireContentPart{Type: "text", Text: m.Content})
			}
			for _, file := range m.Files {
				if resolver == nil {
					return wireChatRequest{}, &attachments.Error{Status: 503, Code: "attachment_service_unavailable"}
				}
				data, err := resolver.Resolve(ctx, file)
				if err != nil {
					return wireChatRequest{}, err
				}
				sum := sha256.Sum256(data)
				if int64(len(data)) != file.Bytes || hex.EncodeToString(sum[:]) != file.SHA256 {
					return wireChatRequest{}, &attachments.Error{Status: 503, Code: "attachment_checksum_mismatch"}
				}
				part, pdf, err := nativeContentPart(file, data)
				if err != nil {
					return wireChatRequest{}, err
				}
				hasPDF = hasPDF || pdf
				parts = append(parts, part)
			}
			content = parts
		}
		wm := wireChatMessage{Role: m.Role, Content: content, ToolCallID: m.ToolCallID}
		if m.Role == "assistant" {
			wm.wireReasoningContinuation = m.providerReasoning
		}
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
	if hasPDF {
		w.Plugins = []wirePlugin{{ID: "file-parser", PDF: &wirePDFParser{Engine: "native"}}}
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
	return w, nil
}

func nativeContentPart(file attachments.NativeFile, data []byte) (wireContentPart, bool, error) {
	mime := strings.ToLower(strings.TrimSpace(file.MIME))
	name := path.Base(strings.ReplaceAll(file.Name, "\\", "/"))
	if name == "" || name == "." {
		name = "attachment"
	}
	dataURL := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	switch {
	case mime == "application/pdf":
		return wireContentPart{Type: "file", File: &wireFile{Filename: name, FileData: dataURL}}, true, nil
	case strings.HasPrefix(mime, "text/") || mime == "application/csv" || mime == "application/json" || mime == "application/xml" || mime == "application/yaml":
		return wireContentPart{Type: "file", File: &wireFile{Filename: name, FileData: dataURL}}, false, nil
	case mime == "image/png" || mime == "image/jpeg" || mime == "image/gif" || mime == "image/webp":
		return wireContentPart{Type: "image_url", ImageURL: &wireURL{URL: dataURL}}, false, nil
	case strings.HasPrefix(mime, "audio/"):
		format := audioFormat(name, mime)
		if format == "" {
			return wireContentPart{}, false, &attachments.Error{Status: 422, Code: "attachment_format_unsupported"}
		}
		return wireContentPart{Type: "input_audio", InputAudio: &wireAudio{Data: base64.StdEncoding.EncodeToString(data), Format: format}}, false, nil
	case mime == "video/mp4" || mime == "video/mpeg" || mime == "video/quicktime" || mime == "video/webm" || mime == "video/mov":
		return wireContentPart{Type: "video_url", VideoURL: &wireURL{URL: dataURL}}, false, nil
	case mime == "application/mp4":
		return wireContentPart{Type: "video_url", VideoURL: &wireURL{URL: "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(data)}}, false, nil
	default:
		return wireContentPart{}, false, &attachments.Error{Status: 422, Code: "attachment_format_unsupported"}
	}
}

func audioFormat(name, mime string) string {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	switch ext {
	case "wav", "mp3", "aiff", "aac", "ogg", "flac", "m4a", "pcm16", "pcm24":
		return ext
	}
	switch mime {
	case "audio/mpeg", "audio/mp3":
		return "mp3"
	case "audio/wav", "audio/x-wav":
		return "wav"
	case "audio/mp4":
		return "m4a"
	case "audio/aac":
		return "aac"
	case "audio/ogg":
		return "ogg"
	case "audio/flac", "audio/x-flac":
		return "flac"
	}
	return ""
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
		Delta        wireStreamDelta `json:"delta"`
		FinishReason string          `json:"finish_reason"`
	} `json:"choices"`
	RoutingMetadata json.RawMessage `json:"openrouter_metadata"`
	Usage           wireUsage       `json:"usage"`
	Error           json.RawMessage `json:"error"`
}

type wireResponseMessage struct {
	wireReasoningContinuation
	ReasoningContent json.RawMessage `json:"reasoning_content,omitempty"`
	Role             string          `json:"role"`
	Content          *string         `json:"content"`
	ToolCalls        []wireToolCall  `json:"tool_calls"`
}

type wireChoice struct {
	Message      wireResponseMessage `json:"message"`
	FinishReason string              `json:"finish_reason"`
}

type wireUsage struct {
	ExactCost         json.Number `json:"-"`
	CachedReadTokens  *int        `json:"-"`
	CachedWriteTokens *int        `json:"-"`
	PromptTokens      *int        `json:"prompt_tokens"`
	CompletionTokens  *int        `json:"completion_tokens"`
	Cost              *float64    `json:"cost"`
}

type wireChatResponse struct {
	ID              string          `json:"id"`
	Model           string          `json:"model"`
	Choices         []wireChoice    `json:"choices"`
	Usage           wireUsage       `json:"usage"`
	RoutingMetadata json.RawMessage `json:"openrouter_metadata"`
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
		out.providerFinishReason = w.Choices[0].FinishReason
		out.servingProvider = selectedServingProvider(w.RoutingMetadata)
		m := w.Choices[0].Message
		out.Message.Role = m.Role
		if len(m.ReasoningDetails) > 2 && m.ReasoningDetails[0] == '[' {
			out.Message.providerReasoning.ReasoningDetails = m.ReasoningDetails
		} else if len(m.Reasoning) > 2 && m.Reasoning[0] == '"' {
			out.Message.providerReasoning.Reasoning = m.Reasoning
		} else if len(m.ReasoningContent) > 2 && m.ReasoningContent[0] == '"' {
			out.Message.providerReasoning.Reasoning = m.ReasoningContent
		}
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

// The provider invocation already happened and remains billable. Mark only
// the parent turn incomplete rather than mislabeling a known successful HTTP
// invocation as an unknown outcome in the recorder or retrying partial work.
func explicitOutputCapIncomplete(out ProviderResponse, cap int, complete bool) bool {
	if !complete || (out.providerFinishReason != "stop" && out.providerFinishReason != "tool_calls") {
		return true
	}
	return out.OutputTokensObserved != nil && *out.OutputTokensObserved > cap
}
