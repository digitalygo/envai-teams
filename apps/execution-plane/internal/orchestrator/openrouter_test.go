package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const chatOKBody = `{"id":"gen_1","model":"m-test","choices":[{"index":0,"message":{"role":"assistant","content":"ciao"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`

func TestOpenRouterChatRequestShape(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotCT string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(chatOKBody))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk-test", server.URL)
	resp, err := client.Chat(context.Background(), "model-x", []Message{{Role: "user", Content: "Ciao"}}, nil)
	if err != nil {
		t.Fatalf("Chat returned error: %v", err)
	}

	if gotPath != "/chat/completions" {
		t.Errorf("request path = %q, want /chat/completions", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Errorf("Authorization = %q, want Bearer sk-test", gotAuth)
	}
	if gotCT != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotCT)
	}
	if gotBody["model"] != "model-x" {
		t.Errorf("body model = %v, want model-x", gotBody["model"])
	}
	msgs, ok := gotBody["messages"].([]any)
	if !ok || len(msgs) != 1 {
		t.Fatalf("body messages = %v, want 1 message", gotBody["messages"])
	}
	m0 := msgs[0].(map[string]any)
	if m0["role"] != "user" || m0["content"] != "Ciao" {
		t.Errorf("message = %v, want user/Ciao", m0)
	}
	if _, ok := gotBody["tools"]; ok {
		t.Errorf("tools field must be omitted when empty, got %v", gotBody["tools"])
	}
	if _, ok := gotBody["tool_choice"]; ok {
		t.Errorf("tool_choice field must be omitted, got %v", gotBody["tool_choice"])
	}
	if _, ok := gotBody["stream"]; ok {
		t.Errorf("stream field must be omitted for non-streaming Chat, got %v", gotBody["stream"])
	}
	if _, ok := gotBody["stream_options"]; ok {
		t.Errorf("stream_options field must be omitted for non-streaming Chat, got %v", gotBody["stream_options"])
	}

	if resp.Message.Role != "assistant" || resp.Message.Content != "ciao" {
		t.Errorf("Message = %+v, want assistant/ciao", resp.Message)
	}
	if resp.PromptTokens != 10 || resp.CompletionTokens != 5 {
		t.Errorf("usage = %d/%d, want 10/5", resp.PromptTokens, resp.CompletionTokens)
	}
	if resp.CostUSD != 0 {
		t.Errorf("CostUSD = %v, want 0 when usage.cost is absent", resp.CostUSD)
	}
	if resp.Model != "m-test" {
		t.Errorf("Model = %q, want m-test", resp.Model)
	}
}

func TestOpenRouterChatToolCalls(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		tools, ok := body["tools"].([]any)
		if !ok || len(tools) != 1 {
			t.Fatalf("body tools = %v, want 1 tool", body["tools"])
		}
		tool := tools[0].(map[string]any)
		if tool["type"] != "function" {
			t.Errorf("tool type = %v, want function", tool["type"])
		}
		fn := tool["function"].(map[string]any)
		if fn["name"] != "delegate_task" {
			t.Errorf("tool function name = %v, want delegate_task", fn["name"])
		}
		if fn["description"] != "desc" {
			t.Errorf("tool function description = %v, want desc", fn["description"])
		}
		params := fn["parameters"].(map[string]any)
		if params["type"] != "object" {
			t.Errorf("tool parameters = %v, want object schema", params)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"gen_2","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"delegate_task","arguments":"{\"description\":\"x\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":4}}`))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk", server.URL)
	resp, err := client.Chat(context.Background(), "m", []Message{{Role: "user", Content: "go"}}, []Tool{
		{Name: "delegate_task", Description: "desc", Parameters: map[string]any{"type": "object"}},
	})
	if err != nil {
		t.Fatalf("Chat returned error: %v", err)
	}
	if len(resp.Message.ToolCalls) != 1 {
		t.Fatalf("ToolCalls = %+v, want 1 call", resp.Message.ToolCalls)
	}
	tc := resp.Message.ToolCalls[0]
	if tc.ID != "call_1" || tc.Name != "delegate_task" || tc.Arguments != `{"description":"x"}` {
		t.Errorf("ToolCall = %+v, want call_1/delegate_task with args object", tc)
	}
	if resp.PromptTokens != 3 || resp.CompletionTokens != 4 {
		t.Errorf("usage = %d/%d, want 3/4", resp.PromptTokens, resp.CompletionTokens)
	}
	if resp.Model != "m" {
		t.Errorf("Model = %q, want m", resp.Model)
	}
}

// TestWireChatMessageToolFidelity verifies the provider wire format keeps
// the assistant tool_calls (id, type, function{name, arguments}) and the
// role=tool tool_call_id: without them a multi-turn tool loop would lose the
// provider call ids on the wire.
func TestWireChatMessageToolFidelity(t *testing.T) {
	t.Parallel()
	messages := []Message{
		{Role: "assistant", Content: "", ToolCalls: []ToolCall{
			{ID: "call_1", Name: "delegate_task", Arguments: `{"description":"x"}`},
			{ID: "call_2", Name: "send_email", Arguments: `{"to":"a@b.c"}`},
		}},
		{Role: "tool", Content: "ok", ToolCallID: "call_1"},
		{Role: "tool", Content: `{"sent":true}`, ToolCallID: "call_2"},
		{Role: "user", Content: "plain"},
	}
	req := buildWireChatRequest("m", messages, nil, false)
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(b, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	msgs, ok := body["messages"].([]any)
	if !ok || len(msgs) != 4 {
		t.Fatalf("messages = %v, want 4", body["messages"])
	}

	asst := msgs[0].(map[string]any)
	tcs, ok := asst["tool_calls"].([]any)
	if !ok || len(tcs) != 2 {
		t.Fatalf("assistant tool_calls = %v, want 2", asst["tool_calls"])
	}
	call1 := tcs[0].(map[string]any)
	if call1["id"] != "call_1" || call1["type"] != "function" {
		t.Errorf("tool_call[0] = %v, want id call_1 / type function", call1)
	}
	fn := call1["function"].(map[string]any)
	if fn["name"] != "delegate_task" || fn["arguments"] != `{"description":"x"}` {
		t.Errorf("tool_call[0].function = %v", fn)
	}
	call2 := tcs[1].(map[string]any)
	if call2["id"] != "call_2" || call2["type"] != "function" {
		t.Errorf("tool_call[1] = %v, want id call_2 / type function", call2)
	}
	fn2 := call2["function"].(map[string]any)
	if fn2["name"] != "send_email" || fn2["arguments"] != `{"to":"a@b.c"}` {
		t.Errorf("tool_call[1].function = %v", fn2)
	}

	tool1 := msgs[1].(map[string]any)
	if tool1["role"] != "tool" || tool1["tool_call_id"] != "call_1" || tool1["content"] != "ok" {
		t.Errorf("tool message[1] = %v, want tool_call_id call_1", tool1)
	}
	tool2 := msgs[2].(map[string]any)
	if tool2["role"] != "tool" || tool2["tool_call_id"] != "call_2" {
		t.Errorf("tool message[2] = %v, want tool_call_id call_2", tool2)
	}
	// Plain messages carry no tool fields.
	plain := msgs[3].(map[string]any)
	if _, ok := plain["tool_calls"]; ok {
		t.Errorf("user message carries tool_calls: %v", plain)
	}
	if _, ok := plain["tool_call_id"]; ok {
		t.Errorf("user message carries tool_call_id: %v", plain)
	}
}

func TestOpenRouterChatParsesUsageCost(t *testing.T) {
	t.Parallel()
	const cost = 0.000023
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"gen_3","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ciao"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"cost":0.000023}}`))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk", server.URL)
	resp, err := client.Chat(context.Background(), "m", []Message{{Role: "user", Content: "go"}}, nil)
	if err != nil {
		t.Fatalf("Chat returned error: %v", err)
	}
	if resp.CostUSD != cost {
		t.Errorf("CostUSD = %v, want %v from usage.cost", resp.CostUSD, cost)
	}
}

func TestOpenRouterNon2xx(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk", server.URL)
	_, err := client.Chat(context.Background(), "m", nil, nil)
	var pe *ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("Chat error = %v, want *ProviderError", err)
	}
	if pe.StatusCode != http.StatusTooManyRequests {
		t.Errorf("StatusCode = %d, want %d", pe.StatusCode, http.StatusTooManyRequests)
	}
	if !strings.Contains(err.Error(), "rate limited") {
		t.Errorf("Error() = %q, want it to contain the body", err.Error())
	}
}

func TestOpenRouterErrorBodyTruncated(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(strings.Repeat("x", 10000)))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk", server.URL)
	_, err := client.Chat(context.Background(), "m", nil, nil)
	var pe *ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("Chat error = %v, want *ProviderError", err)
	}
	if len(pe.Body) > maxErrorBodyBytes {
		t.Errorf("Body length = %d, want <= %d", len(pe.Body), maxErrorBodyBytes)
	}
	if len(err.Error()) > len("provider: status 500: ")+maxErrorBodyBytes {
		t.Errorf("Error() length = %d, want bounded", len(err.Error()))
	}
}

func TestOpenRouterCancelledContext(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client := NewOpenRouterClient("sk", server.URL)
	_, err := client.Chat(ctx, "m", nil, nil)
	if !errors.Is(err, ErrProviderContextCancelled) {
		t.Errorf("Chat error = %v, want ErrProviderContextCancelled", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Chat error = %v, want it to unwrap to context.Canceled", err)
	}
}

func TestOpenRouterRedactsKey(t *testing.T) {
	t.Parallel()
	const key = "sk-secret-123"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key: ` + r.Header.Get("Authorization") + `"}}`))
	}))
	defer server.Close()

	client := NewOpenRouterClient(key, server.URL)
	_, err := client.Chat(context.Background(), "m", nil, nil)
	var pe *ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("Chat error = %v, want *ProviderError", err)
	}
	if strings.Contains(pe.Body, key) {
		t.Errorf("Body leaks the api key: %q", pe.Body)
	}
	if !strings.Contains(pe.Body, "[REDACTED]") {
		t.Errorf("Body = %q, want [REDACTED] marker", pe.Body)
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("Error() leaks the api key: %q", err.Error())
	}
}

func TestOpenRouterDefaultBaseURL(t *testing.T) {
	t.Parallel()
	c := NewOpenRouterClient("sk", "")
	if c.baseURL != "https://openrouter.ai/api/v1" {
		t.Errorf("baseURL = %q, want default OpenRouter root", c.baseURL)
	}
	if c.httpClient.Timeout != 120*time.Second {
		t.Errorf("httpClient timeout = %v, want 120s", c.httpClient.Timeout)
	}
}
