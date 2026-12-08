package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type routingRequestRecord struct {
	body        map[string]any
	stream      bool
	model       string
	hasDelegate bool
	toolNames   []string
}

type routingRecorder struct {
	mu       sync.Mutex
	requests []routingRequestRecord
}

func (r *routingRecorder) snapshot() []routingRequestRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]routingRequestRecord(nil), r.requests...)
}

func countToolName(names []string, want string) int {
	n := 0
	for _, name := range names {
		if name == want {
			n++
		}
	}
	return n
}

func wireSystemContent(t *testing.T, body map[string]any) string {
	t.Helper()
	messages, ok := body["messages"].([]any)
	if !ok || len(messages) == 0 {
		t.Fatalf("wire messages = %v, want a system message first", body["messages"])
	}
	first, ok := messages[0].(map[string]any)
	if !ok {
		t.Fatalf("wire message 0 = %v, want an object", messages[0])
	}
	content, _ := first["content"].(string)
	return content
}

func startRoutingServer(t *testing.T, respond func(rec routingRequestRecord) (int, string, string)) (*httptest.Server, *routingRecorder) {
	t.Helper()
	recorder := &routingRecorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("decode request body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		rec := routingRequestRecord{body: body, stream: body["stream"] == true}
		rec.model, _ = body["model"].(string)
		if tools, ok := body["tools"].([]any); ok {
			for _, tool := range tools {
				m, _ := tool.(map[string]any)
				fn, _ := m["function"].(map[string]any)
				if name, ok := fn["name"].(string); ok {
					rec.toolNames = append(rec.toolNames, name)
				}
				if fn["name"] == "delegate_task" {
					rec.hasDelegate = true
				}
			}
		}
		recorder.mu.Lock()
		recorder.requests = append(recorder.requests, rec)
		recorder.mu.Unlock()

		status, contentType, respBody := respond(rec)
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, respBody)
	}))
	t.Cleanup(server.Close)
	return server, recorder
}

func sseBody(chunks ...map[string]any) string {
	var b strings.Builder
	for _, chunk := range chunks {
		raw, err := json.Marshal(chunk)
		if err != nil {
			panic(err)
		}
		b.WriteString("data: ")
		b.Write(raw)
		b.WriteString("\n\n")
	}
	b.WriteString("data: [DONE]\n\n")
	return b.String()
}

func sseContentChunk(content string) map[string]any {
	return map[string]any{
		"choices": []any{map[string]any{
			"index": 0,
			"delta": map[string]any{"content": content},
		}},
	}
}

func sseToolCallChunk(name, arguments string) map[string]any {
	return map[string]any{
		"choices": []any{map[string]any{
			"index": 0,
			"delta": map[string]any{
				"tool_calls": []any{map[string]any{
					"index": 0,
					"id":    "call_1",
					"type":  "function",
					"function": map[string]any{
						"name":      name,
						"arguments": arguments,
					},
				}},
			},
		}},
	}
}

func sseUsageChunk(promptTokens, completionTokens int) map[string]any {
	return map[string]any{
		"choices": []any{},
		"usage":   map[string]any{"prompt_tokens": promptTokens, "completion_tokens": completionTokens},
	}
}

func nonStreamContentBody(content string, promptTokens, completionTokens int) string {
	raw, err := json.Marshal(map[string]any{
		"id":    "gen_policy",
		"model": "m",
		"choices": []any{map[string]any{
			"index":         0,
			"message":       map[string]any{"role": "assistant", "content": content},
			"finish_reason": "stop",
		}},
		"usage": map[string]any{"prompt_tokens": promptTokens, "completion_tokens": completionTokens},
	})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func TestOpenRouterExecuteTurnStreamingDelegationCarriesMandatoryPolicy(t *testing.T) {
	t.Parallel()
	var parentMu sync.Mutex
	parentCalls := 0
	server, recorder := startRoutingServer(t, func(rec routingRequestRecord) (int, string, string) {
		switch {
		case rec.stream && rec.hasDelegate:
			parentMu.Lock()
			parentCalls++
			call := parentCalls
			parentMu.Unlock()
			if call == 1 {
				args := delegateCall("call_1", "Cerca", "Cerca X", "researcher", "", false).Arguments
				return http.StatusOK, "text/event-stream", sseBody(sseToolCallChunk("delegate_task", args), sseUsageChunk(1, 2))
			}
			return http.StatusOK, "text/event-stream", sseBody(sseContentChunk("Sintesi finale"), sseUsageChunk(5, 6))
		case rec.stream:
			return http.StatusOK, "text/event-stream", sseBody(sseContentChunk("Risultato ricerca"), sseUsageChunk(3, 4))
		default:
			return http.StatusOK, "application/json", nonStreamContentBody("compact", 1, 1)
		}
	})

	researcher := member("researcher", nil)
	researcher.Agent.Model = "sub-model"
	team := testTeam(nil, researcher)
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	client := NewOpenRouterClient("sk-e2e", server.URL)
	rt := newTestRuntime(resolver, client)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	requests := recorder.snapshot()
	if len(requests) != 3 {
		t.Fatalf("provider requests = %d, want 3 (parent delegate, child, parent synthesis)", len(requests))
	}
	for i, rec := range requests {
		assertMandatoryProviderPolicy(t, rec.body)
		if i == 0 && (!rec.stream || !rec.hasDelegate) {
			t.Fatalf("request 0 = stream %v delegate %v, want the parent delegate call", rec.stream, rec.hasDelegate)
		}
		if i == 1 && (!rec.stream || rec.hasDelegate) {
			t.Fatalf("request 1 = stream %v delegate %v, want the delegated child call", rec.stream, rec.hasDelegate)
		}
		if i == 2 && (!rec.stream || !rec.hasDelegate) {
			t.Fatalf("request 2 = stream %v delegate %v, want the parent synthesis call", rec.stream, rec.hasDelegate)
		}
	}
	if got := countToolName(requests[0].toolNames, "delegate_task"); got != 1 {
		t.Fatalf("initial root delegate_task count = %d, want exactly 1 in %v", got, requests[0].toolNames)
	}
	if got := countToolName(requests[2].toolNames, "delegate_task"); got != 1 {
		t.Fatalf("continuation root delegate_task count = %d, want exactly 1 in %v", got, requests[2].toolNames)
	}
	if got := countToolName(requests[1].toolNames, "delegate_task"); got != 0 {
		t.Fatalf("child delegate_task count = %d, want 0 in %v", got, requests[1].toolNames)
	}
	if requests[0].model != "orch-model" || requests[2].model != "orch-model" {
		t.Fatalf("parent models = %q/%q, want orch-model unchanged", requests[0].model, requests[2].model)
	}
	if requests[1].model != "sub-model" {
		t.Fatalf("child model = %q, want the distinct sub-model unchanged", requests[1].model)
	}
	if completion.Usage.PromptTokens != 9 || completion.Usage.CompletionTokens != 12 {
		t.Fatalf("completion.Usage = %+v, want 9/12 aggregated across the three calls", completion.Usage)
	}

	events := buf.Events()
	if len(events) == 0 || events[len(events)-1].Type != EventTurnCompleted {
		t.Fatalf("terminal event = %v, want turn.completed last", events)
	}
	if done := eventsOfType(events, EventAgentTextDone); len(done) != 2 {
		t.Fatalf("agent.text.done count = %d, want 2 (child + parent)", len(done))
	}
}

func TestOpenRouterExecuteTurnCompactionCarriesMandatoryPolicy(t *testing.T) {
	t.Parallel()
	server, recorder := startRoutingServer(t, func(rec routingRequestRecord) (int, string, string) {
		if rec.stream {
			return http.StatusOK, "text/event-stream", sseBody(sseContentChunk("final answer"), sseUsageChunk(5, 3))
		}
		return http.StatusOK, "application/json", nonStreamContentBody("compact summary", 2, 1)
	})

	team := testTeam(nil)
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	client := NewOpenRouterClient("sk-compact", server.URL)
	rt := newTestRuntime(resolver, client)
	resolver.contextWindow = 180
	rt.SetCompaction(CompactionConfig{Threshold: 0.5})
	buf := &EventBuffer{}

	u1 := longMessage("user", "a", 120)
	a1 := longMessage("assistant", "b", 120)
	u2 := longMessage("user", "c", 120)
	completion, err := rt.ExecuteTurn(testCtx(t), testRequest("cht_1", u1, a1, u2), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	requests := recorder.snapshot()
	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want 2 (nonstream compaction + stream parent)", len(requests))
	}
	compaction := requests[0]
	assertMandatoryProviderPolicy(t, compaction.body)
	if compaction.stream {
		t.Fatalf("compaction request must be non-streaming: %v", compaction.body)
	}
	if _, ok := compaction.body["stream"]; ok {
		t.Fatalf("compaction request must omit stream: %v", compaction.body)
	}
	if _, ok := compaction.body["tools"]; ok {
		t.Fatalf("compaction request must omit tools: %v", compaction.body)
	}
	if compaction.model != "orch-model" {
		t.Fatalf("compaction model = %q, want orch-model", compaction.model)
	}

	parent := requests[1]
	assertMandatoryProviderPolicy(t, parent.body)
	if !parent.stream || parent.hasDelegate {
		t.Fatalf("request 1 = stream %v delegate %v, want the streaming parent without delegate_task for a team with no members", parent.stream, parent.hasDelegate)
	}
	if got := countToolName(parent.toolNames, "delegate_task"); got != 0 {
		t.Fatalf("parent delegate_task count = %d, want 0 in %v", got, parent.toolNames)
	}
	if got := countToolName(parent.toolNames, "set_chat_title"); got != 1 {
		t.Fatalf("parent set_chat_title count = %d, want exactly 1 in %v", got, parent.toolNames)
	}
	if system := wireSystemContent(t, parent.body); strings.Contains(system, "delegate_task") {
		t.Fatalf("parent system prompt mentions delegate_task for a team with no members: %q", system)
	}
	if parent.model != "orch-model" {
		t.Fatalf("parent model = %q, want orch-model", parent.model)
	}
	if completion.Usage.PromptTokens != 7 || completion.Usage.CompletionTokens != 4 {
		t.Fatalf("completion.Usage = %+v, want 7/4 (compaction 2/1 + parent 5/3)", completion.Usage)
	}
	events := buf.Events()
	if byType := eventsOfType(events, EventAgentContextCompacted); len(byType) != 1 {
		t.Fatalf("agent.context.compacted count = %d, want 1", len(byType))
	}
	if len(events) == 0 || events[len(events)-1].Type != EventTurnCompleted {
		t.Fatalf("terminal event = %v, want turn.completed last", events)
	}
}

func TestOpenRouterExecuteTurnWithoutSubagentsOmitsDelegateTask(t *testing.T) {
	t.Parallel()
	primaryOnly := Member{Agent: AgentDefinition{ID: "agt_boss", Name: "boss", Mode: ModePrimary, Permissions: PermissionSet{}}, Position: 0, Role: "leader"}
	cases := []struct {
		name string
		team TeamDefinition
	}{
		{"no members", testTeam(nil)},
		{"primary only", testTeam(nil, primaryOnly)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			server, recorder := startRoutingServer(t, func(rec routingRequestRecord) (int, string, string) {
				if rec.stream {
					return http.StatusOK, "text/event-stream", sseBody(sseContentChunk("direct answer"), sseUsageChunk(5, 3))
				}
				return http.StatusOK, "application/json", nonStreamContentBody("compact summary", 2, 1)
			})
			resolver := &fakeResolver{team: test.team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
			client := NewOpenRouterClient("sk-no-subagents", server.URL)
			rt := newTestRuntime(resolver, client)
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Status != StatusSucceeded {
				t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
			}
			requests := recorder.snapshot()
			if len(requests) != 1 {
				t.Fatalf("provider requests = %d, want 1 streaming parent", len(requests))
			}
			parent := requests[0]
			assertMandatoryProviderPolicy(t, parent.body)
			if !parent.stream {
				t.Fatalf("parent stream = false, want the streaming parent")
			}
			if got := countToolName(parent.toolNames, "delegate_task"); got != 0 {
				t.Fatalf("parent delegate_task count = %d, want 0 in %v", got, parent.toolNames)
			}
			if got := countToolName(parent.toolNames, "set_chat_title"); got != 1 {
				t.Fatalf("parent set_chat_title count = %d, want exactly 1 in %v", got, parent.toolNames)
			}
			system := wireSystemContent(t, parent.body)
			if strings.Contains(system, "delegate_task") || strings.Contains(system, "You may delegate") {
				t.Fatalf("parent system prompt instructs delegation without subagents: %q", system)
			}
			if !strings.Contains(system, "set_chat_title") {
				t.Fatalf("parent system prompt = %q, want set_chat_title guidance retained", system)
			}
		})
	}
}

func TestOpenRouterExecuteTurnNoEligibleProviderFailsSingleRestrictedRequest(t *testing.T) {
	t.Parallel()
	const apiKey = "sk-execute-turn-secret"
	server, recorder := startRoutingServer(t, func(routingRequestRecord) (int, string, string) {
		return http.StatusNotFound, "application/json", noEligibleProviderErrorBody + "\nkey " + apiKey
	})

	team := testTeam(nil)
	team.Orchestrator.Model = "orch-model"
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "platform-default-model",
		RoleSubagent:     "sub-model",
	}}
	client := NewOpenRouterClient(apiKey, server.URL)
	rt := newTestRuntime(resolver, client)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err == nil {
		t.Fatal("ExecuteTurn(provider 404) = nil error, want a failed turn")
	}
	var pe *ProviderError
	if !errors.As(err, &pe) || pe.StatusCode != http.StatusNotFound {
		t.Fatalf("ExecuteTurn error = %v, want the provider 404 surfaced unchanged", err)
	}
	if completion.Status != StatusFailed || completion.FinishReason != FinishError {
		t.Fatalf("completion status/reason = %q/%q, want failed/error", completion.Status, completion.FinishReason)
	}
	if completion.Model != "orch-model" {
		t.Fatalf("completion.Model = %q, want the selected orch-model unchanged", completion.Model)
	}
	if completion.TeamID != "team_test" {
		t.Fatalf("completion.TeamID = %q, want the selected team unchanged", completion.TeamID)
	}

	requests := recorder.snapshot()
	if len(requests) != 1 {
		t.Fatalf("provider requests = %d, want exactly 1 (no retry, no model substitution)", len(requests))
	}
	if requests[0].model != "orch-model" {
		t.Fatalf("request model = %q, want the selected orch-model, never the default model", requests[0].model)
	}
	if !requests[0].stream {
		t.Fatal("request stream = false, want the streaming parent call")
	}
	assertMandatoryProviderPolicy(t, requests[0].body)

	if strings.Contains(err.Error(), apiKey) {
		t.Fatalf("ExecuteTurn error leaks the api key: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("ExecuteTurn error = %q, want the redacted provider body", err.Error())
	}

	events := buf.Events()
	if len(events) == 0 {
		t.Fatal("no events emitted")
	}
	if last := events[len(events)-1]; last.Type != EventTurnFailed {
		t.Fatalf("terminal event = %q, want %s", last.Type, EventTurnFailed)
	}
	turnFailed := eventsOfType(events, EventTurnFailed)
	if len(turnFailed) != 1 {
		t.Fatalf("turn.failed count = %d, want exactly 1", len(turnFailed))
	}
	if code, _ := turnFailed[0].Payload["code"].(string); code != "provider_error" {
		t.Fatalf("turn.failed code = %v, want provider_error", turnFailed[0].Payload["code"])
	}
	message, _ := turnFailed[0].Payload["message"].(string)
	if strings.Contains(message, apiKey) {
		t.Fatalf("turn.failed message leaks the api key: %q", message)
	}
	if !strings.Contains(message, "[REDACTED]") {
		t.Fatalf("turn.failed message = %q, want the redacted provider body", message)
	}
	if len(eventsOfType(events, EventTurnCompleted)) != 0 || len(eventsOfType(events, EventTurnCancelled)) != 0 {
		t.Fatalf("events = %v, want no success or cancellation terminal", events)
	}
}
