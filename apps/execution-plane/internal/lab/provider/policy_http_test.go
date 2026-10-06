package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/openrouter"
)

const policyChatResponse = `{"id":"gen_policy","model":"test/model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`

func assertWireProviderPolicy(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	provider, ok := body["provider"].(map[string]any)
	if !ok {
		t.Fatalf("request body carries no provider object: %v", body)
	}
	onlyRaw, ok := provider["only"].([]any)
	if !ok {
		t.Fatalf("provider.only missing or not an array: %v", provider)
	}
	only := make([]string, 0, len(onlyRaw))
	for _, v := range onlyRaw {
		s, ok := v.(string)
		if !ok {
			t.Fatalf("provider.only entry is not a string: %v", v)
		}
		only = append(only, s)
	}
	if !slices.Equal(only, openrouter.TrustedProviders()) {
		t.Fatalf("provider.only = %v, want the trusted provider list", only)
	}
	if _, ok := provider["allow_fallbacks"].(bool); !ok {
		t.Fatalf("provider.allow_fallbacks missing or not a bool: %v", provider)
	}
	for _, forbidden := range []string{"service_tier", "quantization", "require_parameters", "price"} {
		if _, ok := body[forbidden]; ok {
			t.Fatalf("request body added forbidden field %q: %v", forbidden, body)
		}
		if _, ok := provider[forbidden]; ok {
			t.Fatalf("provider added forbidden field %q: %v", forbidden, provider)
		}
	}
	for key := range provider {
		if key != "order" && key != "only" && key != "allow_fallbacks" {
			t.Fatalf("provider carries unexpected key %q: %v", key, provider)
		}
	}
	return provider
}

func basePolicyChatRequest() ChatRequest {
	return ChatRequest{
		Model:    "test/model",
		Messages: []ChatMessage{{Role: RoleUser, Content: "hi"}},
		Tools: []ToolDefinition{{
			Type:     "function",
			Function: ToolFunction{Name: "create_file", Description: "d", Parameters: json.RawMessage(`{"type":"object"}`)},
		}},
		ToolChoice:        "auto",
		ParallelToolCalls: boolPtr(true),
		Temperature:       floatPtr(0.25),
		MaxTokens:         321,
	}
}

func TestChatHTTPAlwaysCarriesMandatoryProviderPolicy(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		provider  *ProviderRouting
		wantOrder []string
		wantAllow bool
	}{
		{name: "nil provider keeps shared defaults", provider: nil, wantAllow: true},
		{name: "configured order with fallbacks", provider: &ProviderRouting{Order: []string{"DeepSeek", "OpenAI"}, AllowFallbacks: boolPtr(true)}, wantOrder: []string{"DeepSeek", "OpenAI"}, wantAllow: true},
		{name: "configured order without fallbacks", provider: &ProviderRouting{Order: []string{"DeepSeek"}, AllowFallbacks: boolPtr(false)}, wantOrder: []string{"DeepSeek"}, wantAllow: false},
		{name: "non-nil provider with nil fallbacks maps to false", provider: &ProviderRouting{Order: []string{"anthropic"}}, wantOrder: []string{"anthropic"}, wantAllow: false},
		{name: "excluded order entries are preserved not widened", provider: &ProviderRouting{Order: []string{"Fireworks", "DeepSeek"}, AllowFallbacks: boolPtr(false)}, wantOrder: []string{"Fireworks", "DeepSeek"}, wantAllow: false},
		{name: "empty provider stays restricted", provider: &ProviderRouting{}, wantAllow: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var raws [][]byte
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read request body: %v", err)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				mu.Lock()
				raws = append(raws, raw)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, policyChatResponse)
			}))
			defer srv.Close()

			c := NewOpenRouterClient("sk-policy", srv.URL+"/chat/completions")
			req := basePolicyChatRequest()
			req.Provider = tc.provider
			if _, err := c.Chat(context.Background(), req); err != nil {
				t.Fatalf("Chat returned error: %v", err)
			}
			mu.Lock()
			captured := append([][]byte(nil), raws...)
			mu.Unlock()
			if len(captured) != 1 {
				t.Fatalf("requests = %d, want 1", len(captured))
			}
			var body map[string]any
			if err := json.Unmarshal(captured[0], &body); err != nil {
				t.Fatalf("unmarshal request: %v (%s)", err, captured[0])
			}
			provider := assertWireProviderPolicy(t, body)
			if got := provider["allow_fallbacks"]; got != tc.wantAllow {
				t.Fatalf("allow_fallbacks = %v, want %v", got, tc.wantAllow)
			}
			orderRaw, hasOrder := provider["order"].([]any)
			if tc.wantOrder == nil {
				if hasOrder {
					t.Fatalf("order = %v, want none", provider["order"])
				}
			} else {
				if !hasOrder || len(orderRaw) != len(tc.wantOrder) {
					t.Fatalf("order = %v, want %v", provider["order"], tc.wantOrder)
				}
				for i, want := range tc.wantOrder {
					if orderRaw[i] != want {
						t.Fatalf("order[%d] = %v, want %q", i, orderRaw[i], want)
					}
				}
			}
			if body["model"] != "test/model" {
				t.Errorf("model = %v, want test/model", body["model"])
			}
			if body["temperature"] != 0.25 {
				t.Errorf("temperature = %v, want preserved 0.25", body["temperature"])
			}
			if body["max_tokens"] != float64(321) {
				t.Errorf("max_tokens = %v, want preserved 321", body["max_tokens"])
			}
			if body["tool_choice"] != "auto" {
				t.Errorf("tool_choice = %v, want preserved auto", body["tool_choice"])
			}
			if body["parallel_tool_calls"] != true {
				t.Errorf("parallel_tool_calls = %v, want preserved true", body["parallel_tool_calls"])
			}
			tools, ok := body["tools"].([]any)
			if !ok || len(tools) != 1 {
				t.Fatalf("tools = %v, want the preserved tool definition", body["tools"])
			}
			fn := tools[0].(map[string]any)["function"].(map[string]any)
			if fn["name"] != "create_file" {
				t.Errorf("tool name = %v, want preserved create_file", fn["name"])
			}
		})
	}
}

func TestChatRetryAttemptsReuseTheSameRestrictedPayload(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var raws [][]byte
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		mu.Lock()
		raws = append(raws, raw)
		attempts++
		n := attempts
		mu.Unlock()
		switch n {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"message":"busy"}}`)
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, policyChatResponse)
		}
	}))
	defer srv.Close()

	c := NewOpenRouterClient("sk-retry", srv.URL+"/chat/completions", WithMaxRetries(3))
	resp, err := c.Chat(context.Background(), basePolicyChatRequest())
	if err != nil {
		t.Fatalf("Chat returned error after transient retries: %v", err)
	}
	if len(resp.Choices) != 1 || resp.Choices[0].Message.Content != "ok" {
		t.Fatalf("response = %+v, want the successful third attempt", resp)
	}
	mu.Lock()
	captured := append([][]byte(nil), raws...)
	mu.Unlock()
	if len(captured) != 3 {
		t.Fatalf("HTTP attempts = %d, want 3 (two transient retries)", len(captured))
	}
	for i, raw := range captured {
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("attempt %d: unmarshal request: %v (%s)", i, err, raw)
		}
		assertWireProviderPolicy(t, body)
		if !bytes.Equal(raw, captured[0]) {
			t.Fatalf("attempt %d body differs from attempt 0:\n%s\n%s", i, captured[0], raw)
		}
	}
}

func TestChat404WithMaxRetriesIsNotRetried(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var raws [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		mu.Lock()
		raws = append(raws, raw)
		mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"message":"No allowed providers are available"}}`)
	}))
	defer srv.Close()

	c := NewOpenRouterClient("sk-404", srv.URL+"/chat/completions", WithMaxRetries(3))
	_, err := c.Chat(context.Background(), basePolicyChatRequest())
	if err == nil {
		t.Fatal("Chat(404) = nil error, want a permanent failure")
	}
	if IsTransient(err) {
		t.Fatalf("404 classified transient: %v", err)
	}
	mu.Lock()
	captured := append([][]byte(nil), raws...)
	mu.Unlock()
	if len(captured) != 1 {
		t.Fatalf("HTTP attempts = %d, want exactly 1 (404 is never retried)", len(captured))
	}
	var body map[string]any
	if err := json.Unmarshal(captured[0], &body); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}
	assertWireProviderPolicy(t, body)
}

func TestModelsMetadataGETCarriesNoRequestBody(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var method, path string
	var body []byte
	var contentLength int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		mu.Lock()
		method, path = r.Method, r.URL.Path
		body, contentLength = raw, r.ContentLength
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"test/model","pricing":{"prompt":"1e-6","completion":"2e-6"}}]}`)
	}))
	defer srv.Close()

	c := NewOpenRouterClient("sk-meta", srv.URL+"/chat/completions")
	models, err := c.ModelsMetadata(context.Background())
	if err != nil {
		t.Fatalf("ModelsMetadata returned error: %v", err)
	}
	if len(models) != 1 || models[0].ID != "test/model" {
		t.Fatalf("models = %+v, want test/model", models)
	}
	mu.Lock()
	defer mu.Unlock()
	if method != http.MethodGet {
		t.Errorf("metadata method = %q, want GET", method)
	}
	if path != "/models" {
		t.Errorf("metadata path = %q, want /models", path)
	}
	if len(body) != 0 {
		t.Errorf("metadata request body = %s, want absent", body)
	}
	if contentLength > 0 {
		t.Errorf("metadata Content-Length = %d, want 0", contentLength)
	}
}
