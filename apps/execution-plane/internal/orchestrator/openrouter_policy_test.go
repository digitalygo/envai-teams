package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
)

const noEligibleProviderErrorBody = `{"error":{"message":"No allowed providers are available for the selected model"}}`

func decodeCapturedBody(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode captured request body: %v (%s)", err, raw)
	}
	return body
}

func assertMandatoryProviderPolicy(t *testing.T, body map[string]any) {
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
	if provider["allow_fallbacks"] != true {
		t.Fatalf("provider.allow_fallbacks = %v, want explicit true", provider["allow_fallbacks"])
	}
	if _, ok := provider["order"]; ok {
		t.Fatalf("production must not pin a provider order: %v", provider)
	}
	if len(provider) != 2 {
		t.Fatalf("provider carries unexpected keys: %v", provider)
	}
	for _, forbidden := range []string{"service_tier", "quantization", "require_parameters", "price"} {
		if _, ok := body[forbidden]; ok {
			t.Fatalf("request body added forbidden field %q: %v", forbidden, body)
		}
		if _, ok := provider[forbidden]; ok {
			t.Fatalf("provider added forbidden field %q: %v", forbidden, provider)
		}
	}
}

func TestOpenRouterChatAndChatStreamCarryMandatoryProviderPolicy(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var raws [][]byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if referer := r.Header.Get("HTTP-Referer"); referer != "https://envai.it" {
			t.Errorf("HTTP-Referer = %q, want https://envai.it", referer)
		}
		if title := r.Header.Get("X-OpenRouter-Title"); title != "envai" {
			t.Errorf("X-OpenRouter-Title = %q, want envai", title)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		mu.Lock()
		raws = append(raws, raw)
		mu.Unlock()
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if body["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ciao\"}}]}\n\ndata: [DONE]\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, chatOKBody)
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk-test", server.URL)
	tools := []Tool{{Name: "delegate_task", Description: "desc", Parameters: map[string]any{"type": "object"}}}
	if _, err := client.Chat(context.Background(), "model-chat", []Message{{Role: "user", Content: "Ciao"}}, tools); err != nil {
		t.Fatalf("Chat returned error: %v", err)
	}
	if _, err := client.ChatStream(context.Background(), "model-stream", []Message{{Role: "user", Content: "Ciao"}}, tools, func(string) error { return nil }); err != nil {
		t.Fatalf("ChatStream returned error: %v", err)
	}

	mu.Lock()
	captured := append([][]byte(nil), raws...)
	mu.Unlock()
	if len(captured) != 2 {
		t.Fatalf("captured requests = %d, want 2 (Chat + ChatStream)", len(captured))
	}
	for i, raw := range captured {
		body := decodeCapturedBody(t, raw)
		assertMandatoryProviderPolicy(t, body)
		if i == 0 {
			if body["model"] != "model-chat" {
				t.Errorf("Chat model = %v, want model-chat", body["model"])
			}
			if _, ok := body["stream"]; ok {
				t.Errorf("Chat body must not carry stream: %v", body)
			}
		}
		if i == 1 {
			if body["model"] != "model-stream" {
				t.Errorf("ChatStream model = %v, want model-stream", body["model"])
			}
			if body["stream"] != true {
				t.Errorf("ChatStream stream = %v, want true", body["stream"])
			}
			streamOptions, ok := body["stream_options"].(map[string]any)
			if !ok || streamOptions["include_usage"] != true {
				t.Errorf("ChatStream stream_options = %v, want include_usage true", body["stream_options"])
			}
		}
		toolsRaw, ok := body["tools"].([]any)
		if !ok || len(toolsRaw) != 1 {
			t.Fatalf("tools = %v, want the preserved tool definition", body["tools"])
		}
		tool := toolsRaw[0].(map[string]any)
		fn := tool["function"].(map[string]any)
		if fn["name"] != "delegate_task" || fn["description"] != "desc" {
			t.Errorf("tool function = %v, want preserved delegate_task/desc", fn)
		}
	}
}

func TestBuildWireChatRequestAllocatesFreshPolicyPerRequest(t *testing.T) {
	t.Parallel()
	first := buildWireChatRequest("m", nil, nil, false)
	first.Provider.Only[0] = "mutated"
	*first.Provider.AllowFallbacks = false

	second := buildWireChatRequest("m", nil, nil, false)
	if !slices.Equal(second.Provider.Only, openrouter.TrustedProviders()) {
		t.Fatalf("second request inherited a mutated only list: %v", second.Provider.Only)
	}
	if second.Provider.AllowFallbacks == nil || !*second.Provider.AllowFallbacks {
		t.Fatalf("second request inherited a mutated allow_fallbacks: %v", second.Provider.AllowFallbacks)
	}
}

func TestOpenRouterOrdinaryChatKeepsSharedPolicyForSummaryModelName(t *testing.T) {
	t.Parallel()
	var raw []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, chatOKBody)
	}))
	defer server.Close()
	client := NewOpenRouterClient("sk-test", server.URL)
	if _, err := client.Chat(context.Background(), openrouter.ScaleDownSummaryModel, []Message{{Role: "user", Content: "Ciao"}}, nil); err != nil {
		t.Fatal(err)
	}
	body := decodeCapturedBody(t, raw)
	assertMandatoryProviderPolicy(t, body)
}

func TestOpenRouterNoEligibleProviderIsSingleRedactedFailure(t *testing.T) {
	t.Parallel()
	const key = "sk-no-provider-secret"
	for _, tc := range []struct {
		name   string
		stream bool
	}{
		{name: "chat", stream: false},
		{name: "chat_stream", stream: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var raws [][]byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
				_, _ = io.WriteString(w, noEligibleProviderErrorBody+"\nkey "+key)
			}))
			defer server.Close()

			client := NewOpenRouterClient(key, server.URL)
			var err error
			if tc.stream {
				_, err = client.ChatStream(context.Background(), "model-x", []Message{{Role: "user", Content: "go"}}, nil, func(string) error { return nil })
			} else {
				_, err = client.Chat(context.Background(), "model-x", []Message{{Role: "user", Content: "go"}}, nil)
			}
			var pe *ProviderError
			if !errors.As(err, &pe) {
				t.Fatalf("error = %v, want *ProviderError", err)
			}
			if pe.StatusCode != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", pe.StatusCode)
			}
			if strings.Contains(err.Error(), key) || strings.Contains(pe.Body, key) {
				t.Fatalf("404 error leaks the api key: %q", err.Error())
			}
			if !strings.Contains(pe.Body, "[REDACTED]") {
				t.Fatalf("404 body = %q, want the redaction marker", pe.Body)
			}

			mu.Lock()
			captured := append([][]byte(nil), raws...)
			mu.Unlock()
			if len(captured) != 1 {
				t.Fatalf("provider attempts = %d, want exactly 1 (no retry, no alternate model)", len(captured))
			}
			body := decodeCapturedBody(t, captured[0])
			if body["model"] != "model-x" {
				t.Fatalf("attempted model = %v, want the requested model-x", body["model"])
			}
			assertMandatoryProviderPolicy(t, body)
		})
	}
}
