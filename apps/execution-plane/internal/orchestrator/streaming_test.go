package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeStreamingProvider is a StreamingProvider for runtime tests: it embeds
// the scripted fakeProvider (so the non-streaming Chat contract stays valid)
// and ChatStream emits scripted deltas, returning their concatenation as the
// final content.
type fakeStreamingProvider struct {
	fakeProvider
	deltas []string
}

// ChatStream implements StreamingProvider.
func (f *fakeStreamingProvider) ChatStream(_ context.Context, model string, _ []Message, _ []Tool, onDelta func(delta string) error) (ProviderResponse, error) {
	for _, d := range f.deltas {
		if err := onDelta(d); err != nil {
			return ProviderResponse{}, err
		}
	}
	return ProviderResponse{
		Message:          AssistantMessage{Role: "assistant", Content: strings.Join(f.deltas, "")},
		PromptTokens:     10,
		CompletionTokens: 20,
		Model:            model,
	}, nil
}

// TestRunStreamingDeltas covers the streaming parent path: each ChatStream
// delta becomes one agent.text.delta event, the accumulated text closes with
// agent.text.done and turn.completed arrives last.
func TestRunStreamingDeltas(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := &fakeStreamingProvider{deltas: []string{"a", "b"}}
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}

	events := buf.Events()
	deltas := eventsOfType(events, EventAgentTextDelta)
	if len(deltas) != 2 {
		t.Fatalf("agent.text.delta count = %d, want 2", len(deltas))
	}
	if deltas[0].Payload["delta"] != "a" {
		t.Errorf("agent.text.delta[0] delta = %v, want a", deltas[0].Payload["delta"])
	}
	if deltas[1].Payload["delta"] != "b" {
		t.Errorf("agent.text.delta[1] delta = %v, want b", deltas[1].Payload["delta"])
	}

	done := eventsOfType(events, EventAgentTextDone)
	if len(done) != 1 {
		t.Fatalf("agent.text.done count = %d, want 1", len(done))
	}
	if done[0].Payload["text"] != "ab" {
		t.Errorf("agent.text.done text = %v, want ab", done[0].Payload["text"])
	}

	last := events[len(events)-1]
	if last.Type != EventTurnCompleted {
		t.Errorf("last event = %q, want turn.completed", last.Type)
	}
	if completion.Usage.PromptTokens != 10 || completion.Usage.CompletionTokens != 20 {
		t.Errorf("completion.Usage = %+v, want 10/20", completion.Usage)
	}
}

// TestOpenRouterChatStreamRequestShape verifies the streaming request wire
// shape: stream true, stream_options.include_usage true, same headers and
// messages as the non-streaming Chat.
func TestOpenRouterChatStreamRequestShape(t *testing.T) {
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
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"model\":\"model-x\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ciao\"}}]}\n\ndata: [DONE]\n"))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk-test", server.URL)
	resp, err := client.ChatStream(context.Background(), "model-x", []Message{{Role: "user", Content: "Ciao"}}, nil, func(string) error { return nil })
	if err != nil {
		t.Fatalf("ChatStream returned error: %v", err)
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
	if gotBody["stream"] != true {
		t.Errorf("body stream = %v, want true", gotBody["stream"])
	}
	so, ok := gotBody["stream_options"].(map[string]any)
	if !ok {
		t.Fatalf("body stream_options = %v, want object with include_usage", gotBody["stream_options"])
	}
	if so["include_usage"] != true {
		t.Errorf("stream_options.include_usage = %v, want true", so["include_usage"])
	}
	msgs, ok := gotBody["messages"].([]any)
	if !ok || len(msgs) != 1 {
		t.Fatalf("body messages = %v, want 1 message", gotBody["messages"])
	}
	if resp.Message.Content != "ciao" {
		t.Errorf("Message.Content = %q, want ciao", resp.Message.Content)
	}
	if resp.Model != "model-x" {
		t.Errorf("Model = %q, want the requested model %q", resp.Model, "model-x")
	}
}

// TestOpenRouterChatStreamAggregates drives a full SSE stream: content
// fragments, out-of-order tool call fragments (merged by index, arguments
// concatenated) and a final usage-only chunk.
func TestOpenRouterChatStreamDoesNotInventObservedModel(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ciao\"}}]}\n\ndata: [DONE]\n"))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk-test", server.URL)
	resp, err := client.ChatStream(context.Background(), "model-x", []Message{{Role: "user", Content: "Ciao"}}, nil, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if resp.Model != "" {
		t.Fatalf("Model = %q, want empty when the provider omits it", resp.Model)
	}
}

func TestOpenRouterChatStreamAggregates(t *testing.T) {
	t.Parallel()
	sse := strings.Join([]string{
		`data: {"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"Ciao"}}]}`,
		``,
		`data: {"choices":[{"index":0,"delta":{"content":" "}}]}`,
		`data: {"choices":[{"index":0,"delta":{"content":"mondo"}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_2","type":"function","function":{"name":"read_file","arguments":"{\"path\":"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"delegate_task","arguments":"{\"description\":"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"x\"}"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"function":{"arguments":"\"/tmp/f\"}"}}]}}]}`,
		`data: {"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":9,"cost":0.0001}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(sse))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk", server.URL)
	var deltas []string
	resp, err := client.ChatStream(context.Background(), "m", []Message{{Role: "user", Content: "go"}}, nil, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	})
	if err != nil {
		t.Fatalf("ChatStream returned error: %v", err)
	}

	wantDeltas := []string{"Ciao", " ", "mondo"}
	if len(deltas) != len(wantDeltas) {
		t.Fatalf("deltas = %v, want %v", deltas, wantDeltas)
	}
	for i, want := range wantDeltas {
		if deltas[i] != want {
			t.Errorf("delta[%d] = %q, want %q", i, deltas[i], want)
		}
	}
	if resp.Message.Content != "Ciao mondo" {
		t.Errorf("Message.Content = %q, want %q", resp.Message.Content, "Ciao mondo")
	}
	if len(resp.Message.ToolCalls) != 2 {
		t.Fatalf("ToolCalls = %+v, want 2 calls in ascending index order", resp.Message.ToolCalls)
	}
	tc0 := resp.Message.ToolCalls[0]
	if tc0.ID != "call_1" || tc0.Name != "delegate_task" || tc0.Arguments != `{"description":"x"}` {
		t.Errorf("ToolCalls[0] = %+v, want call_1/delegate_task with merged args", tc0)
	}
	tc1 := resp.Message.ToolCalls[1]
	if tc1.ID != "call_2" || tc1.Name != "read_file" || tc1.Arguments != `{"path":"/tmp/f"}` {
		t.Errorf("ToolCalls[1] = %+v, want call_2/read_file with merged args", tc1)
	}
	if resp.PromptTokens != 7 || resp.CompletionTokens != 9 {
		t.Errorf("usage = %d/%d, want 7/9 from the final chunk", resp.PromptTokens, resp.CompletionTokens)
	}
	if resp.CostUSD != 0.0001 {
		t.Errorf("CostUSD = %v, want 0.0001 from the final chunk", resp.CostUSD)
	}
	if resp.Model != "m" {
		t.Errorf("Model = %q, want the requested model m", resp.Model)
	}
}

// TestOpenRouterChatStreamDone verifies data: [DONE] terminates the stream
// cleanly after the last content chunk.
func TestOpenRouterChatStreamDone(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(": keep-alive comment\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ciao\"}}]}\n\ndata: [DONE]\n"))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk", server.URL)
	var deltas []string
	resp, err := client.ChatStream(context.Background(), "m", nil, nil, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	})
	if err != nil {
		t.Fatalf("ChatStream returned error: %v", err)
	}
	if len(deltas) != 1 || deltas[0] != "ciao" {
		t.Errorf("deltas = %v, want [ciao]", deltas)
	}
	if resp.Message.Content != "ciao" {
		t.Errorf("Message.Content = %q, want ciao", resp.Message.Content)
	}
}

// TestOpenRouterChatStreamNon2xx verifies a non-2xx streaming response yields
// *ProviderError like the non-streaming path.
func TestOpenRouterChatStreamNon2xx(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk", server.URL)
	_, err := client.ChatStream(context.Background(), "m", nil, nil, func(string) error { return nil })
	var pe *ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("ChatStream error = %v, want *ProviderError", err)
	}
	if pe.StatusCode != http.StatusTooManyRequests {
		t.Errorf("StatusCode = %d, want %d", pe.StatusCode, http.StatusTooManyRequests)
	}
	if !strings.Contains(err.Error(), "rate limited") {
		t.Errorf("Error() = %q, want it to contain the body", err.Error())
	}
}

// TestOpenRouterChatStreamDeltaError verifies an error returned by onDelta
// aborts the stream and is wrapped for context.
func TestOpenRouterChatStreamDeltaError(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"x\"}}]}\n\n"))
	}))
	defer server.Close()

	client := NewOpenRouterClient("sk", server.URL)
	boom := errors.New("sink closed")
	_, err := client.ChatStream(context.Background(), "m", nil, nil, func(string) error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("ChatStream error = %v, want the onDelta error wrapped", err)
	}
	if !strings.Contains(err.Error(), "stream delta") {
		t.Errorf("Error() = %q, want it to mention the stream delta stage", err.Error())
	}
}
