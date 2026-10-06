package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/openrouter"
)

// provider_test pins the OpenAI-compatible response parsing,
// request-serialization, retry-classification and pricing-resolution contracts
// of the provider package. All of these are PURE tests: they build wire
// structures, parse bodies and classify errors directly, with no server and no
// fake provider. The
// real HTTP client is exercised only by the live acceptance suite against
// OpenRouter; the httptest server in the live harness is the real lab server,
// never a fake provider.

func TestParseChatResponseContentAndUsage(t *testing.T) {
	body := `{
	  "id": "gen_abc",
	  "model": "deepseek/deepseek-v4-flash-0731",
	  "choices": [{
	    "index": 0,
	    "message": {"role": "assistant", "content": "hello from deepseek"},
	    "finish_reason": "stop"
	  }],
	  "usage": {"prompt_tokens": 120, "completion_tokens": 45, "total_tokens": 165}
	}`
	resp, err := ParseChatResponse([]byte(body))
	if err != nil {
		t.Fatalf("ParseChatResponse error: %v", err)
	}
	if resp.Model != "deepseek/deepseek-v4-flash-0731" {
		t.Errorf("Model = %q", resp.Model)
	}
	if len(resp.Choices) != 1 {
		t.Fatalf("choices = %d", len(resp.Choices))
	}
	if resp.Choices[0].Message.Content != "hello from deepseek" {
		t.Errorf("content = %q", resp.Choices[0].Message.Content)
	}
	if resp.Usage.PromptTokens != 120 || resp.Usage.CompletionTokens != 45 || resp.Usage.TotalTokens != 165 {
		t.Errorf("usage = %+v", resp.Usage)
	}
}

func TestParseChatResponseToolCalls(t *testing.T) {
	body := `{
	  "choices": [{
	    "message": {
	      "role": "assistant",
	      "content": null,
	      "tool_calls": [
	        {"id": "call_1", "type": "function",
	         "function": {"name": "create_file", "arguments": "{\"path\":\"/r/note.txt\",\"content\":\"hi\"}"}},
	        {"id": "call_2", "type": "function",
	         "function": {"name": "delegate_task", "arguments": "{\"description\":\"d\",\"prompt\":\"p\",\"subagent_type\":\"general\"}"}}
	      ]
	    },
	    "finish_reason": "tool_calls"
	  }]
	}`
	resp, err := ParseChatResponse([]byte(body))
	if err != nil {
		t.Fatalf("ParseChatResponse error: %v", err)
	}
	calls := resp.Choices[0].Message.ToolCalls
	if len(calls) != 2 {
		t.Fatalf("tool_calls = %d, want 2", len(calls))
	}
	if calls[0].Name != "create_file" || calls[0].ID != "call_1" {
		t.Errorf("calls[0] = %+v", calls[0])
	}
	if calls[1].Name != "delegate_task" {
		t.Errorf("calls[1] = %+v", calls[1])
	}
	if !strings.Contains(string(calls[0].Arguments), `"path"`) {
		t.Errorf("arguments not preserved: %s", calls[0].Arguments)
	}
}

func TestParseChatResponseToolCallsByName(t *testing.T) {
	resp := ChatResponse{Choices: []Choice{{Message: Message{ToolCalls: []ToolCall{
		{Name: "create_file"}, {Name: "delegate_task"}, {Name: "create_file"},
	}}}}}
	m := resp.Choices[0].Message
	if got := m.ToolCallsByName("create_file"); len(got) != 2 {
		t.Errorf("ToolCallsByName(create_file) len = %d, want 2", len(got))
	}
	if got := m.ToolCallsByName("delegate_task"); len(got) != 1 {
		t.Errorf("ToolCallsByName(delegate_task) len = %d, want 1", len(got))
	}
	if got := m.ToolCallsByName("read_file"); len(got) != 0 {
		t.Errorf("ToolCallsByName(read_file) len = %d, want 0", len(got))
	}
}

func TestParseChatResponseReasoningTokens(t *testing.T) {
	// Top-level compatibility: some providers report reasoning_tokens at the top
	// level of usage. This form is retained for compatibility but is NOT the primary
	// proof of reasoning token parsing (see TestParseChatResponseReasoningTokensDetails).
	body := `{"model":"deepseek/deepseek-v4-flash-0731","choices":[{"message":{"role":"assistant","content":"x"},"finish_reason":"stop"}],
	  "usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"reasoning_tokens":3}}`
	resp, err := ParseChatResponse([]byte(body))
	if err != nil {
		t.Fatalf("ParseChatResponse error: %v", err)
	}
	if resp.Usage.ReasoningTokens != 3 {
		t.Errorf("ReasoningTokens = %d, want 3", resp.Usage.ReasoningTokens)
	}
	if resp.Usage.TotalTokens != 15 {
		t.Errorf("TotalTokens = %d, want 15", resp.Usage.TotalTokens)
	}
}

func TestParseChatResponseReasoningTokensDetails(t *testing.T) {
	// PRIMARY proof: OpenRouter documents reasoning tokens under
	// usage.completion_tokens_details.reasoning_tokens. The parser must surface them
	// into Usage.ReasoningTokens from that documented nested form.
	body := `{"model":"deepseek/deepseek-v4-flash-0731","choices":[{"message":{"role":"assistant","content":"x"},"finish_reason":"stop"}],
	  "usage":{"prompt_tokens":10,"completion_tokens":50,"total_tokens":60,
	    "completion_tokens_details":{"reasoning_tokens":42}}}`
	resp, err := ParseChatResponse([]byte(body))
	if err != nil {
		t.Fatalf("ParseChatResponse error: %v", err)
	}
	if resp.Usage.ReasoningTokens != 42 {
		t.Errorf("ReasoningTokens (from completion_tokens_details.reasoning_tokens) = %d, want 42", resp.Usage.ReasoningTokens)
	}
	if resp.Usage.CompletionTokens != 50 {
		t.Errorf("CompletionTokens = %d, want 50", resp.Usage.CompletionTokens)
	}
	if resp.Usage.TotalTokens != 60 {
		t.Errorf("TotalTokens = %d, want 60", resp.Usage.TotalTokens)
	}
}

// TestCostSourceConstantsDistinct pins that the three cost sources are distinct so
// actual vs estimated vs unknown can never be conflated in metrics/reporting.
func TestCostSourceConstantsDistinct(t *testing.T) {
	if CostSourceUnknown == CostSourceEstimated || CostSourceUnknown == CostSourceActual ||
		CostSourceEstimated == CostSourceActual {
		t.Fatalf("cost sources must be distinct: %v %v %v", CostSourceUnknown, CostSourceEstimated, CostSourceActual)
	}
}

func TestParseUsageCostActualWhenReported(t *testing.T) {
	// OpenRouter returns the real cost inside usage.cost when known.
	body := `{"choices":[{"message":{"role":"assistant","content":"x"},"finish_reason":"stop"}],
	  "usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"cost":0.000412}}`
	resp, err := ParseChatResponse([]byte(body))
	if err != nil {
		t.Fatalf("ParseChatResponse error: %v", err)
	}
	if resp.Usage.CostUSD != 0.000412 {
		t.Errorf("Usage.CostUSD = %v, want 0.000412 (actual cost from provider)", resp.Usage.CostUSD)
	}
	// A present usage.cost must also flag CostReported.
	if !resp.Usage.CostReported {
		t.Errorf("Usage.CostReported = false, want true when usage.cost is present")
	}
}

func TestParseUsageCostAbsent(t *testing.T) {
	body := `{"choices":[{"message":{"role":"assistant","content":"x"},"finish_reason":"stop"}],
	  "usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
	resp, err := ParseChatResponse([]byte(body))
	if err != nil {
		t.Fatalf("ParseChatResponse error: %v", err)
	}
	// No cost reported by the provider: it must never be treated as actual.
	if resp.Usage.CostUSD != 0 {
		t.Errorf("Usage.CostUSD = %v, want 0 when provider reports no cost", resp.Usage.CostUSD)
	}
	if resp.Usage.CostReported {
		t.Errorf("Usage.CostReported = true, want false when usage.cost is absent")
	}
}

// TestParseUsageCostZeroStillReported pins the reported-zero-cost contract: the
// PRESENCE of usage.cost is tracked independently of its value. A
// provider-reported cost of exactly 0 is genuine provider data (actual), never
// unknown, never estimated.
func TestParseUsageCostZeroStillReported(t *testing.T) {
	body := `{"choices":[{"message":{"role":"assistant","content":"x"},"finish_reason":"stop"}],
	  "usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"cost":0}}`
	resp, err := ParseChatResponse([]byte(body))
	if err != nil {
		t.Fatalf("ParseChatResponse error: %v", err)
	}
	if resp.Usage.CostUSD != 0 {
		t.Errorf("Usage.CostUSD = %v, want 0", resp.Usage.CostUSD)
	}
	if !resp.Usage.CostReported {
		t.Errorf("Usage.CostReported = false, want true: a usage.cost of 0 is still reported")
	}
}

func TestCostSourceForUsage(t *testing.T) {
	// Actual cost reported -> CostSourceActual; otherwise unknown, never actual.
	if got := CostSourceForUsage(Usage{CostUSD: 0.0001}); got != CostSourceActual {
		t.Errorf("CostSourceForUsage(cost present) = %v, want CostSourceActual", got)
	}
	if got := CostSourceForUsage(Usage{}); got != CostSourceUnknown {
		t.Errorf("CostSourceForUsage(no cost) = %v, want CostSourceUnknown", got)
	}
	// A reported cost of zero is still Actual, not Unknown.
	if got := CostSourceForUsage(Usage{CostUSD: 0, CostReported: true}); got != CostSourceActual {
		t.Errorf("CostSourceForUsage(reported zero) = %v, want CostSourceActual", got)
	}
	// A reported positive cost is Actual even without the flag.
	if got := CostSourceForUsage(Usage{CostUSD: 0.05}); got != CostSourceActual {
		t.Errorf("CostSourceForUsage(positive) = %v, want CostSourceActual", got)
	}
}

func TestEstimatedCostMarkedEstimated(t *testing.T) {
	p := Price{PromptUSDPer1K: 0.15, CompletionUSDPer1K: 0.60}
	u := Usage{PromptTokens: 1000, CompletionTokens: 500}
	c := u.EstimateCostUSD(p)
	// Estimation must be reported as ESTIMATED, never as actual cost.
	if c < 0.4499 || c > 0.4501 {
		t.Errorf("EstimateCostUSD = %v, want ~0.45", c)
	}
	if got := CostSourceForUsage(u); got != CostSourceUnknown {
		t.Errorf("estimated usage must not be flagged actual; CostSource = %v", got)
	}
}

func TestModelRequestedAndReportedDistinct(t *testing.T) {
	body := `{"id":"gen_1","model":"deepseek/deepseek-v4-flash-0731","choices":[{"message":{"role":"assistant","content":"x"},"finish_reason":"stop"}],
	  "usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`
	resp, err := ParseChatResponse([]byte(body))
	if err != nil {
		t.Fatalf("ParseChatResponse error: %v", err)
	}
	// Model is the model REPORTED by the provider in the response.
	if resp.Model != "deepseek/deepseek-v4-flash-0731" {
		t.Errorf("reported Model = %q", resp.Model)
	}
	// RequestedModel is captured separately from what the provider reported, so a
	// routed/aliased provider model never corrupts the requested-model audit.
	resp.RequestedModel = "deepseek/deepseek-v4-flash-0731"
	if resp.RequestedModel != resp.Model {
		t.Errorf("requested %q != reported %q even for the same name", resp.RequestedModel, resp.Model)
	}
	resp.RequestedModel = "some/other-route"
	if resp.RequestedModel == resp.Model {
		t.Errorf("RequestedModel and Model must be distinguishable fields")
	}
}

func TestParseChatResponseMalformed(t *testing.T) {
	if _, err := ParseChatResponse([]byte(`{not json`)); err == nil {
		t.Fatal("ParseChatResponse(malformed) = nil error, want error")
	}
	if _, err := ParseChatResponse(nil); err == nil {
		t.Fatal("ParseChatResponse(nil) = nil error, want error")
	}
}

func TestParseToolArguments(t *testing.T) {
	raw := []byte(`{"path":"/r/note.txt","content":"hi"}`)
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := ParseToolArguments(raw, &args); err != nil {
		t.Fatalf("ParseToolArguments error: %v", err)
	}
	if args.Path != "/r/note.txt" || args.Content != "hi" {
		t.Errorf("args = %+v", args)
	}
	// delegate_task argument parse
	rawD := []byte(`{"description":"d","prompt":"p","subagent_type":"general","background":true}`)
	var da struct {
		Description  string `json:"description"`
		Prompt       string `json:"prompt"`
		SubagentType string `json:"subagent_type"`
		Background   bool   `json:"background"`
		TaskID       string `json:"task_id"`
	}
	if err := ParseToolArguments(rawD, &da); err != nil {
		t.Fatalf("ParseToolArguments delegate error: %v", err)
	}
	if !da.Background || da.SubagentType != "general" {
		t.Errorf("delegate args = %+v", da)
	}
}

func TestEstimateCostUSD(t *testing.T) {
	p := Price{PromptUSDPer1K: 0.15, CompletionUSDPer1K: 0.60}
	u := Usage{PromptTokens: 1000, CompletionTokens: 500}
	got := u.EstimateCostUSD(p)
	// 1k prompt * 0.15 + 0.5k completion * 0.60 = 0.15 + 0.30 = 0.45
	if got < 0.4499 || got > 0.4501 {
		t.Errorf("EstimateCostUSD = %v, want ~0.45", got)
	}
}

func TestParseError(t *testing.T) {
	body := `{"error":{"message":"rate limited","type":"rate_limit","code":429}}`
	err := ParseError([]byte(body))
	if err == nil {
		t.Fatal("ParseError = nil, want error")
	}
	if !strings.Contains(err.Error(), "rate limit") {
		t.Errorf("ParseError message = %v", err)
	}
	if err := ParseError([]byte(`not json`)); err == nil {
		t.Fatal("ParseError(malformed) = nil, want error")
	}
}

// --- openrouter request serialization (pure, no server) ---------------------

// TestBuildWireRequest asserts the full wire serialization of a ChatRequest
// without any server: system/user/assistant(tool_calls)/tool messages, tool
// definitions, temperature, parallel tool calls and a bounded max_tokens.
func TestBuildWireRequest(t *testing.T) {
	req := ChatRequest{
		Model: "deepseek/deepseek-v4-flash-0731",
		Messages: []ChatMessage{
			{Role: RoleSystem, Content: "be safe"},
			{Role: RoleUser, Content: "hi"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Type: "function", Name: "create_file", Arguments: json.RawMessage(`{"path":"/a"}`)}}},
			{Role: RoleTool, ToolCallID: "c1", Content: "created"},
		},
		Tools:             []ToolDefinition{{Type: "function", Function: ToolFunction{Name: "create_file", Description: "d", Parameters: json.RawMessage(`{"type":"object"}`)}}},
		MaxTokens:         512,
		Temperature:       floatPtr(0),
		ParallelToolCalls: boolPtr(true),
	}
	body, err := buildWireRequest(req)
	if err != nil {
		t.Fatalf("buildWireRequest: %v", err)
	}
	var wr struct {
		Model             string   `json:"model"`
		MaxTokens         int      `json:"max_tokens"`
		ParallelToolCalls *bool    `json:"parallel_tool_calls"`
		Temperature       *float64 `json:"temperature"`
		Messages          []struct {
			Role       string `json:"role"`
			Content    string `json:"content"`
			ToolCallID string `json:"tool_call_id"`
			ToolCalls  []struct {
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
		Tools []struct {
			Type     string `json:"type"`
			Function struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &wr); err != nil {
		t.Fatalf("unmarshal request: %v (%s)", err, body)
	}
	if wr.Model != "deepseek/deepseek-v4-flash-0731" {
		t.Errorf("request model = %q", wr.Model)
	}
	if wr.MaxTokens != 512 {
		t.Errorf("request max_tokens = %d, want 512", wr.MaxTokens)
	}
	if wr.ParallelToolCalls == nil || !*wr.ParallelToolCalls {
		t.Errorf("parallel_tool_calls not set to true")
	}
	if wr.Temperature == nil || *wr.Temperature != 0 {
		t.Errorf("temperature = %v, want 0", wr.Temperature)
	}
	if len(wr.Messages) != 4 {
		t.Fatalf("messages = %d, want 4 (system/user/assistant/tool)", len(wr.Messages))
	}
	if wr.Messages[0].Role != RoleSystem || wr.Messages[1].Role != RoleUser {
		t.Errorf("roles 0/1 = %q/%q", wr.Messages[0].Role, wr.Messages[1].Role)
	}
	if len(wr.Messages[2].ToolCalls) != 1 || wr.Messages[2].ToolCalls[0].ID != "c1" {
		t.Errorf("assistant tool_calls not echoed: %+v", wr.Messages[2].ToolCalls)
	}
	if wr.Messages[2].ToolCalls[0].Function.Name != "create_file" {
		t.Errorf("tool call function name = %q", wr.Messages[2].ToolCalls[0].Function.Name)
	}
	if wr.Messages[3].Role != RoleTool || wr.Messages[3].ToolCallID != "c1" {
		t.Errorf("tool message = %+v", wr.Messages[3])
	}
	if len(wr.Tools) != 1 || wr.Tools[0].Function.Name != "create_file" {
		t.Errorf("tools = %+v", wr.Tools)
	}
}

// TestBuildWireRequestEmptyMessages asserts no empty message list is ever sent.
func TestBuildWireRequestEmptyMessages(t *testing.T) {
	if _, err := buildWireRequest(ChatRequest{Model: "m"}); err != ErrEmptyMessages {
		t.Errorf("buildWireRequest(no messages) = %v, want ErrEmptyMessages", err)
	}
}

// TestBuildWireRequestBoundedDefaultMaxTokens asserts a request with no explicit
// cap is bounded, never sent as an unbounded max_tokens request.
func TestBuildWireRequestBoundedDefaultMaxTokens(t *testing.T) {
	body, err := buildWireRequest(ChatRequest{Model: "m", Messages: []ChatMessage{{Role: RoleUser, Content: "x"}}})
	if err != nil {
		t.Fatalf("buildWireRequest: %v", err)
	}
	var wr struct {
		MaxTokens int `json:"max_tokens"`
	}
	_ = json.Unmarshal(body, &wr)
	if wr.MaxTokens != defaultMaxTokens {
		t.Errorf("max_tokens = %d, want bounded default %d (never unbounded)", wr.MaxTokens, defaultMaxTokens)
	}
}

func TestBuildWireRequestProviderRouting(t *testing.T) {
	// With routing: the provider field must serialize exactly.
	allow := true
	req := ChatRequest{
		Model:    "deepseek/deepseek-v4-flash-0731",
		Messages: []ChatMessage{{Role: RoleUser, Content: "hi"}},
		Provider: &ProviderRouting{
			Order:          []string{"DeepSeek"},
			AllowFallbacks: &allow,
		},
	}
	body, err := buildWireRequest(req)
	if err != nil {
		t.Fatalf("buildWireRequest(with routing): %v", err)
	}
	var wr struct {
		Provider *struct {
			Order          []string `json:"order"`
			Only           []string `json:"only"`
			AllowFallbacks *bool    `json:"allow_fallbacks"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(body, &wr); err != nil {
		t.Fatalf("unmarshal request: %v (%s)", err, body)
	}
	if wr.Provider == nil {
		t.Fatalf("provider routing field missing from wire body: %s", body)
	}
	if len(wr.Provider.Order) != 1 || wr.Provider.Order[0] != "DeepSeek" {
		t.Errorf("provider order = %v, want [DeepSeek]", wr.Provider.Order)
	}
	if !slices.Equal(wr.Provider.Only, openrouter.TrustedProviders()) {
		t.Errorf("provider only = %v, want the trusted provider list", wr.Provider.Only)
	}
	if len(wr.Provider.Only) != 36 {
		t.Errorf("provider only has %d slugs, want 36", len(wr.Provider.Only))
	}
	if wr.Provider.AllowFallbacks == nil || !*wr.Provider.AllowFallbacks {
		t.Errorf("provider allow_fallbacks = %v, want true", wr.Provider.AllowFallbacks)
	}
	onlyJSON, err := json.Marshal(openrouter.TrustedProviders())
	if err != nil {
		t.Fatalf("marshal trusted providers: %v", err)
	}
	wantProvider := `"provider":{"order":["DeepSeek"],"only":` + string(onlyJSON) + `,"allow_fallbacks":true}`
	if !strings.Contains(string(body), wantProvider) {
		t.Errorf("wire body does not contain the exact provider routing JSON:\nwant %s\ngot  %s", wantProvider, body)
	}

	plain, err := buildWireRequest(ChatRequest{
		Model:    "deepseek/deepseek-v4-flash-0731",
		Messages: []ChatMessage{{Role: RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("buildWireRequest(no routing): %v", err)
	}
	var plainWR struct {
		Provider *struct {
			Order          []string `json:"order"`
			Only           []string `json:"only"`
			AllowFallbacks *bool    `json:"allow_fallbacks"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(plain, &plainWR); err != nil {
		t.Fatalf("unmarshal no-routing request: %v (%s)", err, plain)
	}
	if plainWR.Provider == nil {
		t.Fatalf("provider policy missing from the no-routing wire body: %s", plain)
	}
	if len(plainWR.Provider.Order) != 0 {
		t.Errorf("provider order = %v, want none without a configured order", plainWR.Provider.Order)
	}
	if !slices.Equal(plainWR.Provider.Only, openrouter.TrustedProviders()) {
		t.Errorf("provider only = %v, want the trusted provider list", plainWR.Provider.Only)
	}
	if plainWR.Provider.AllowFallbacks == nil || !*plainWR.Provider.AllowFallbacks {
		t.Errorf("provider allow_fallbacks = %v, want explicit true", plainWR.Provider.AllowFallbacks)
	}
}

// TestBuildWireRequestProviderRoutingDoesNotAlias asserts the Order slice is
// copied, so mutating the caller's slice after building the request can never
// change the already-serialized body.
func TestBuildWireRequestProviderRoutingDoesNotAlias(t *testing.T) {
	allow := true
	order := []string{"DeepSeek"}
	req := ChatRequest{
		Model:    "m",
		Messages: []ChatMessage{{Role: RoleUser, Content: "hi"}},
		Provider: &ProviderRouting{Order: order, AllowFallbacks: &allow},
	}
	body, err := buildWireRequest(req)
	if err != nil {
		t.Fatalf("buildWireRequest: %v", err)
	}
	order[0] = "Mutated"
	if strings.Contains(string(body), "Mutated") {
		t.Errorf("wire body aliased the caller's Order slice: %s", body)
	}
}

// TestUnwrapArgumentsNeverInvalid asserts unwrapArguments never returns
// syntactically invalid JSON: truncated string-encoded and raw args collapse to
// "{}" while valid raw objects and valid string-encoded objects pass through
// unchanged/unwrapped.
func TestUnwrapArgumentsNeverInvalid(t *testing.T) {
	cases := []struct {
		name string
		raw  json.RawMessage
		want json.RawMessage
	}{
		{"truncated string-encoded args", json.RawMessage(`"{\"a\":1`), json.RawMessage("{}")},
		{"truncated raw object", json.RawMessage(`{"a":`), json.RawMessage("{}")},
		{"valid raw object unchanged", json.RawMessage(`{"a":1}`), json.RawMessage(`{"a":1}`)},
		{"valid string-encoded object unwrapped", json.RawMessage(`"{\"a\":1}"`), json.RawMessage(`{"a":1}`)},
	}
	for _, c := range cases {
		got := unwrapArguments(c.raw)
		if string(got) != string(c.want) {
			t.Errorf("%s: unwrapArguments(%s) = %s, want %s", c.name, c.raw, got, c.want)
		}
		if !json.Valid(got) {
			t.Errorf("%s: unwrapArguments returned invalid JSON %q", c.name, got)
		}
	}
}

// --- retry classification and backoff policy (pure, no server) --------------

// TestResponseRetryableClassification asserts which provider statuses are
// transient (429/5xx) and classifiable for a bounded retry, versus 4xx which are
// never retried. Classification is pure: no HTTP server involved.
func TestResponseRetryableClassification(t *testing.T) {
	cases := []struct {
		status int
		want   bool
	}{
		{429, true},
		{500, true},
		{503, true},
		{502, true},
		{400, false},
		{404, false},
		{401, false},
	}
	for _, c := range cases {
		err := &httpStatusError{StatusCode: c.status, Body: []byte(`{}`)}
		got, retryAfter := responseRetryable(err)
		if got != c.want {
			t.Errorf("responseRetryable(status=%d) = %v, want %v", c.status, got, c.want)
		}
		if c.want && retryAfter <= 0 {
			t.Errorf("responseRetryable(status=%d) retryAfter = %v, want > 0", c.status, retryAfter)
		}
	}
	// A non-httpStatusError (e.g. a transport/network error) is never retried.
	if got, _ := responseRetryable(io_err("network down")); got {
		t.Errorf("responseRetryable(transport error) = true, want false (network errors are not retried)")
	}
}

// transientNet is a minimal net.Error standing in for a wrapped network/transport
// timeout so IsTransient can be classified purely, without any real network.
type transientNet struct{}

func (transientNet) Error() string   { return "dial tcp: i/o timeout" }
func (transientNet) Timeout() bool   { return true }
func (transientNet) Temporary() bool { return false }

// TestIsTransient asserts the pure transient classification used by the bounded
// runtime retry: a wrapped deadline and a wrapped network timeout are transient,
// a 429/5xx status is transient, while a permanent 400, context.Canceled, a nil
// error and unrelated errors are never transient. No HTTP server is involved.
func TestIsTransient(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"wrapped context deadline", fmt.Errorf("provider: request: %w", context.DeadlineExceeded), true},
		{"bare context deadline", context.DeadlineExceeded, true},
		{"wrapped network timeout", fmt.Errorf("provider: request: %w", transientNet{}), true},
		{"status 429", &httpStatusError{StatusCode: 429, Body: []byte(`{}`)}, true},
		{"status 500", &httpStatusError{StatusCode: 500, Body: []byte(`{}`)}, true},
		{"status 503", &httpStatusError{StatusCode: 503, Body: []byte(`{}`)}, true},
		{"status 400 permanent", &httpStatusError{StatusCode: 400, Body: []byte(`{}`)}, false},
		{"status 401 permanent", &httpStatusError{StatusCode: 401, Body: []byte(`{}`)}, false},
		{"context canceled", context.Canceled, false},
		{"plain error", errors.New("some other error"), false},
		{"nil error", nil, false},
	}
	for _, c := range cases {
		if got := IsTransient(c.err); got != c.want {
			t.Errorf("IsTransient(%q) = %v, want %v", c.name, got, c.want)
		}
	}
	// A net.Error that is only temporary (not a timeout) is also transient.
	if !IsTransient(fmt.Errorf("provider: request: %w", temporaryNet{})) {
		t.Error("temporary-only network error must be transient")
	}
}

// temporaryNet implements net.Error with Temporary()==true and Timeout()==false.
type temporaryNet struct{}

func (temporaryNet) Error() string   { return "connection reset by peer" }
func (temporaryNet) Timeout() bool   { return false }
func (temporaryNet) Temporary() bool { return true }

// TestShouldRetryAssertPolicy pins the retry decision point: retries are opt-in
// (a positive cap), bounded (total attempts never exceed maxRetries+1) and only
// for transient failures.
func TestShouldRetryAssertPolicy(t *testing.T) {
	transient := &httpStatusError{StatusCode: 429, Body: []byte(`{}`)}
	client := &httpStatusError{StatusCode: 400, Body: []byte(`{}`)}

	cases := []struct {
		name     string
		attempt  int
		maxRetry int
		err      error
		want     bool
	}{
		{"default zero retries", 0, 0, transient, false},
		{"opt-in first attempt retryable", 0, 1, transient, true},
		{"opt-in attempt0 of 2 retryable", 0, 2, transient, true},
		{"attempt1 of 2 retryable", 1, 2, transient, true},
		{"attempt2 exhausts cap (2 total)", 2, 2, transient, false},
		{"client error never retried", 0, 3, client, false},
		{"negative cap treated as none", 0, -1, transient, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := shouldRetry(c.attempt, c.maxRetry, c.err); got != c.want {
				t.Errorf("shouldRetry(attempt=%d, max=%d) = %v, want %v", c.attempt, c.maxRetry, got, c.want)
			}
		})
	}
}

// TestWaitTransientBackoffHonorsContext asserts the backoff wait returns false
// (no sleep continuation) when the context is already cancelled, so cancellation
// always interrupts retry backoff.
func TestWaitTransientBackoffHonorsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// With an already-cancelled context the wait must not succeed.
	if waitTransient(ctx, time.Millisecond, 0) {
		t.Errorf("waitTransient with cancelled ctx = true, want false (cancellation must interrupt backoff)")
	}
}

// --- openrouter metadata URL derivation (pure, no server) -------------------

func TestModelsURLFromChatCompletions(t *testing.T) {
	cases := []struct {
		in   string
		want string
		err  bool
	}{
		{"https://openrouter.ai/api/v1/chat/completions", "https://openrouter.ai/api/v1/models", false},
		{"http://localhost:8080/v1/chat/completions", "http://localhost:8080/v1/models", false},
		{"https://openrouter.ai/api/v1/chat/completions/", "", true},
		{"https://openrouter.ai/api/v1/models", "", true},
		{"not a url", "", true},
		{"", "", true},
	}
	for _, c := range cases {
		got, err := modelsURL(c.in)
		if c.err {
			if err == nil {
				t.Errorf("modelsURL(%q) = nil error, want error", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("modelsURL(%q) error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("modelsURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// --- openrouter metadata pricing -------------------------------------------------

func TestParseModelsMetadata(t *testing.T) {
	body := `{"data":[
	  {"id":"deepseek/deepseek-v4-flash-0731","pricing":{"prompt":"2e-06","completion":"8e-06","request":"0","image":"0"}},
	  {"id":"openai/gpt-4o","pricing":{"prompt":"0.000005","completion":"0.000015","request":"0"}}
	]}`
	models, err := ParseModelsMetadata([]byte(body))
	if err != nil {
		t.Fatalf("ParseModelsMetadata: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("len = %d, want 2", len(models))
	}
	m0 := models[0]
	if m0.ID != "deepseek/deepseek-v4-flash-0731" {
		t.Errorf("m0.ID = %q", m0.ID)
	}
	// Scientific-notation per-token strings convert correctly (2e-06, 8e-06).
	if m0.Price.PromptUSD != 2e-6 || m0.Price.CompletionUSD != 8e-6 {
		t.Errorf("m0 price = %+v, want prompt=2e-06 completion=8e-06", m0.Price)
	}
	// Decimal-string per-token prices convert correctly.
	m1 := models[1]
	if m1.Price.PromptUSD != 5e-6 || m1.Price.CompletionUSD != 1.5e-5 {
		t.Errorf("m1 price = %+v, want prompt=5e-06 completion=1.5e-05", m1.Price)
	}
}

func TestParseModelsMetadataInputOutputAlias(t *testing.T) {
	// When the schema exposes input/output instead of prompt/completion, the
	// parser falls back to them so no live pricing metadata is missed.
	body := `{"data":[{"id":"m","pricing":{"input":"1e-06","output":"3e-06","request":"2e-05"}}]}`
	models, err := ParseModelsMetadata([]byte(body))
	if err != nil {
		t.Fatalf("ParseModelsMetadata: %v", err)
	}
	if models[0].Price.PromptUSD != 1e-6 || models[0].Price.CompletionUSD != 3e-6 || models[0].Price.RequestUSD != 2e-5 {
		t.Errorf("aliased price = %+v", models[0].Price)
	}
}

func TestParseModelsMetadataRejectsUnsafeNumericPrices(t *testing.T) {
	body := `{"data":[{"id":"m","pricing":{"prompt":"NaN","completion":"-1","request":"+Inf"}}]}`
	models, err := ParseModelsMetadata([]byte(body))
	if err != nil {
		t.Fatalf("ParseModelsMetadata: %v", err)
	}
	if got := models[0].Price; got != (ModelPrice{}) {
		t.Fatalf("unsafe metadata prices = %+v, want zero/unknown", got)
	}
}

func TestParseModelsMetadataEmptyAndMalformed(t *testing.T) {
	if _, err := ParseModelsMetadata(nil); err == nil {
		t.Fatal("ParseModelsMetadata(nil) = nil error")
	}
	if _, err := ParseModelsMetadata([]byte(`{nope`)); err == nil {
		t.Fatal("ParseModelsMetadata(malformed) = nil error")
	}
}

func TestEstimateCostFromPricePerToken(t *testing.T) {
	u := Usage{PromptTokens: 1000, CompletionTokens: 500}
	p := ModelPrice{PromptUSD: 2e-6, CompletionUSD: 8e-6}
	got := u.EstimateCostFromPrice(p)
	// 1000*2e-6 + 500*8e-6 = 0.002 + 0.004 = 0.006
	if got < 0.0059 || got > 0.0061 {
		t.Errorf("EstimateCostFromPrice = %v, want ~0.006", got)
	}
}

// TestResolveCostReportedVsEstimatedVsUnknown pins that the resolved cost keeps
// actual (provider reported, flagged reported), estimated (never flagged reported)
// and unknown distinct — the reported flag is separate from the three-valued source.
func TestResolveCostReportedVsEstimatedVsUnknown(t *testing.T) {
	// Provider reported a real cost: actual + reported.
	reported := ResolveCost(Usage{CostUSD: 0.000412}, ModelPrice{})
	if reported.Source != CostSourceActual || !reported.CostReported || reported.USD != 0.000412 {
		t.Errorf("reported outcome = %+v, want actual+reported=0.000412", reported)
	}
	// No provider cost, but metadata prices known: estimated, NOT reported.
	price := ModelPrice{PromptUSD: 0.15 / 1000, CompletionUSD: 0.60 / 1000}
	est := ResolveCost(Usage{PromptTokens: 1000, CompletionTokens: 500}, price)
	if est.Source != CostSourceEstimated {
		t.Errorf("estimated source = %v, want estimated", est.Source)
	}
	if est.CostReported {
		t.Errorf("estimated cost must not be flagged reported")
	}
	if d := est.USD - 0.45; d > 1e-9 || d < -1e-9 {
		t.Errorf("estimated USD = %v, want ~0.45", est.USD)
	}
	// Neither reported nor priced: unknown, not reported.
	unknown := ResolveCost(Usage{}, ModelPrice{})
	if unknown.Source != CostSourceUnknown || unknown.CostReported || unknown.USD != 0 {
		t.Errorf("unknown outcome = %+v", unknown)
	}
}

// TestResolveCostReportedZero pins the reported-zero-cost contract end-to-end:
// when usage.cost is present with value 0, the resolved cost is actual
// (reported), never unknown/estimated —
// even though the dollar amount is zero.
func TestResolveCostReportedZero(t *testing.T) {
	c := ResolveCost(Usage{CostReported: true, CostUSD: 0}, ModelPrice{})
	if c.Source != CostSourceActual || !c.CostReported || c.USD != 0 {
		t.Errorf("ResolveCost(reported zero) = %+v, want actual+reported with USD=0", c)
	}
}

// --- small helpers ----------------------------------------------------------

func floatPtr(f float64) *float64 { return &f }
func boolPtr(b bool) *bool        { return &b }

// io_err returns a plain error standing in for a non-httpStatusError (transport)
// failure, so retry classification tests do not need a server.
func io_err(s string) error { return &testTransportError{s} }

type testTransportError struct{ s string }

func (e *testTransportError) Error() string { return e.s }
