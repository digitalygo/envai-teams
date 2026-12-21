package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/scenario"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/scenariohttp"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/go-chi/chi/v5"
)

type scenarioSigningKey struct{ private ed25519.PrivateKey }

func (s scenarioSigningKey) ActiveSigningKey(context.Context) (string, ed25519.PrivateKey, error) {
	return "scenario-signing-key", s.private, nil
}

type scenarioHandlerFixture struct {
	engine  *scenario.Engine
	manager *chat.Manager
	server  *httptest.Server
	public  ed25519.PublicKey
}

func newScenarioHandlerFixture(t *testing.T, manifest scenario.Scenario) *scenarioHandlerFixture {
	t.Helper()
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := scenario.Parse(encoded)
	if err != nil {
		t.Fatal(err)
	}
	engine := scenario.NewEngine()
	if _, err := engine.Register(scenario.Binding{RunID: "run_http", ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "wsp_1", ChatID: "cht_1", Scenario: parsed}); err != nil {
		t.Fatal(err)
	}
	team := gwTeam()
	team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{
		ID: "agt_lookup", Name: "lookup", Mode: orchestrator.ModeSubagent,
		ExternalToolsEnabled: []orchestrator.ToolSpec{{Name: "lookup_record"}},
	}}}
	resolver := &gwFakeResolver{team: team, model: "model_test"}
	runtime := orchestrator.NewRuntime(resolver, engine, subagent.Config{SubagentDepth: 1})
	runtime.SetCompaction(orchestrator.CompactionConfig{})
	runtime.SetClientToolsRegistry(&gwToolRegistry{defs: []clienttools.Definition{{
		Name: "lookup_record", Description: "Find one fixture record", Timeout: time.Minute,
		Parameters: json.RawMessage(`{"type":"object","properties":{"key":{"type":"string"}},"required":["key"]}`),
	}}})
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manager := chat.NewManager(runtime, resolver, chat.Config{RequestSigner: clienttools.NewSigner(scenarioSigningKey{private: private})})
	api := &api{mgr: manager, authDB: gwTargetResolver{}}
	router := chi.NewRouter()
	router.Post("/api/v1/atp/v3/chats/{chat_id}/messages", api.messagesChat)
	router.Get("/api/v1/atp/v3/chats/{chat_id}/events", api.eventsChat)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/tool-output", api.toolOutputChat)
	router.Post("/api/v1/atp/v3/chats/{chat_id}/cancel", api.cancelChat)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		router.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{ProjectID: "prj_test", KeyID: "key_test"})))
	}))
	server.Client().Timeout = 5 * time.Second
	t.Cleanup(func() {
		manager.InterruptActiveTurns()
		manager.CloseStreams()
		manager.Close()
		server.Close()
	})
	return &scenarioHandlerFixture{engine: engine, manager: manager, server: server, public: public}
}

func (f *scenarioHandlerFixture) post(t *testing.T, path string, body any, wantStatus int) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, f.server.URL+"/api/v1/atp/v3/chats/cht_1/"+path, bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Envai-Contract-Version", "3")
	response, err := f.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != wantStatus {
		t.Fatalf("POST %s = %d %s, want %d", path, response.StatusCode, raw, wantStatus)
	}
	var decoded map[string]any
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
	}
	return decoded
}

func (f *scenarioHandlerFixture) events(t *testing.T, after int64) (*bufio.Scanner, io.Closer) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/atp/v3/chats/cht_1/events?after=%d", f.server.URL, after), nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Envai-Contract-Version", "3")
	response, err := f.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" || response.Header.Get("X-Envai-Contract-Version") != "3" {
		t.Fatalf("events response = %d %+v", response.StatusCode, response.Header)
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	return scanner, response.Body
}

func nextScenarioEvent(t *testing.T, scanner *bufio.Scanner) orchestrator.Event {
	t.Helper()
	for scanner.Scan() {
		if !strings.HasPrefix(scanner.Text(), "data: ") {
			continue
		}
		var event orchestrator.Event
		if err := json.Unmarshal([]byte(strings.TrimPrefix(scanner.Text(), "data: ")), &event); err != nil {
			t.Fatal(err)
		}
		if event.V != 3 || event.ChatID != "cht_1" || event.ID == "" {
			t.Fatalf("invalid ATP envelope: %+v", event)
		}
		if event.Type == orchestrator.EventPing {
			if event.Seq != 0 || event.TurnID != nil || event.Agent != nil {
				t.Fatalf("invalid ATP wire ping: %+v", event)
			}
			continue
		}
		if event.Seq <= 0 {
			t.Fatalf("invalid ATP event sequence: %+v", event)
		}
		return event
	}
	t.Fatalf("event stream ended: %v", scanner.Err())
	return orchestrator.Event{}
}

func scenarioEventsUntil(t *testing.T, scanner *bufio.Scanner, eventType string) []orchestrator.Event {
	t.Helper()
	var events []orchestrator.Event
	for {
		event := nextScenarioEvent(t, scanner)
		events = append(events, event)
		if event.Type == eventType {
			return events
		}
		if event.Type == orchestrator.EventTurnFailed || event.Type == orchestrator.EventTurnCancelled || event.Type == orchestrator.EventTurnCompleted {
			t.Fatalf("unexpected terminal event while waiting for %s: %+v", eventType, event)
		}
	}
}

func (f *scenarioHandlerFixture) reportWhen(t *testing.T, predicate func(scenario.Report) bool) scenario.Report {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var report scenario.Report
	for time.Now().Before(deadline) {
		var err error
		report, err = f.engine.Get("run_http")
		if err != nil {
			t.Fatal(err)
		}
		if report.Failure != nil {
			t.Fatalf("scenario failed: %+v", report.Failure)
		}
		if predicate(report) {
			return report
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("scenario condition not reached: %+v", report)
	return report
}

func (f *scenarioHandlerFixture) verifyToolRequest(t *testing.T, event orchestrator.Event) string {
	t.Helper()
	if event.Type != orchestrator.EventAgentToolRequest || event.Agent == nil || event.Agent.Name != "lookup" || event.Agent.Role != "leaf" || event.Agent.ParentID == "" {
		t.Fatalf("tool request is not attributed to the child: %+v", event)
	}
	callID, _ := event.Payload["call_id"].(string)
	name, _ := event.Payload["tool_name"].(string)
	args, err := json.Marshal(event.Payload["args"])
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := clienttools.CanonicalizeJSON(args)
	if err != nil {
		t.Fatal(err)
	}
	signature, ok := event.Payload["signature"].(map[string]any)
	if !ok || signature["alg"] != "EdDSA" || signature["kid"] != "scenario-signing-key" || name != "lookup_record" || !strings.HasPrefix(callID, "tc_") {
		t.Fatalf("invalid signed request: %+v", event.Payload)
	}
	encodedSignature, _ := signature["sig"].(string)
	sig, err := base64.RawURLEncoding.DecodeString(encodedSignature)
	if err != nil || !ed25519.Verify(f.public, []byte(callID+"\n"+name+"\n"+string(canonical)), sig) {
		t.Fatalf("tool signature did not verify: %v", err)
	}
	return callID
}

func scenarioText(value string) *string { return &value }

func scenarioDelegate(id, prompt string) scenario.ToolCall {
	arguments, _ := json.Marshal(map[string]any{"subagent_type": "lookup", "description": prompt, "prompt": prompt, "background": false})
	return scenario.ToolCall{ID: id, Name: "delegate_task", Arguments: arguments}
}

func TestScenarioHTTPChildToolOutputReplayAndSecondTurn(t *testing.T) {
	t.Parallel()
	fixture := newScenarioHandlerFixture(t, scenario.Scenario{Version: 1, Name: "child output and second turn", Turns: []scenario.Turn{
		{Message: "Look up alpha", Lanes: []scenario.Lane{
			{ID: "root", Purpose: scenario.PurposeOrchestrator, Steps: []scenario.Step{
				{Expect: &scenario.Expectation{Tools: []string{"delegate_task", "set_chat_title", "read", "list", "stat", "write", "delete_file", "skill_read", "execute", "exa_search", "exa_contents", "calculator", "convert_units"}}, ToolCalls: []scenario.ToolCall{scenarioDelegate("delegate_alpha", "lookup alpha")}},
				{Expect: &scenario.Expectation{Messages: []scenario.MessageExpectation{{Role: "tool", ToolCallID: "delegate_alpha", Contains: scenarioText("child matched")}}}, Chunks: []string{"First ", "complete"}},
			}},
			{ID: "lookup-alpha", Purpose: scenario.PurposeSubagent, Agent: "lookup", Prompt: "lookup alpha", Steps: []scenario.Step{
				{Expect: &scenario.Expectation{Tools: []string{"lookup_record"}}, ToolCalls: []scenario.ToolCall{{ID: "lookup_alpha", Name: "lookup_record", Arguments: json.RawMessage(`{"key":"alpha"}`)}}},
				{Expect: &scenario.Expectation{Messages: []scenario.MessageExpectation{{Role: "tool", ToolCallID: "lookup_alpha", Equals: scenarioText(`{"value":"ALPHA"}`)}}}, Chunks: []string{"child matched"}, WaitFor: "finish_child"},
			}},
		}},
		{Message: "Continue", Lanes: []scenario.Lane{{ID: "root", Purpose: scenario.PurposeOrchestrator, Steps: []scenario.Step{{
			Expect: &scenario.Expectation{Messages: []scenario.MessageExpectation{{Role: "assistant", Equals: scenarioText("First complete")}, {Role: "user", Equals: scenarioText("Continue")}}}, Chunks: []string{"Second complete"},
		}}}}},
	}})
	accepted := fixture.post(t, "messages", map[string]any{"message": "Look up alpha"}, http.StatusAccepted)
	scanner, stream := fixture.events(t, 0)
	initial := scenarioEventsUntil(t, scanner, orchestrator.EventAgentToolRequest)
	request := initial[len(initial)-1]
	callID := fixture.verifyToolRequest(t, request)
	if request.TurnID == nil || *request.TurnID != accepted["turn_id"] {
		t.Fatalf("tool turn = %v, accepted = %v", request.TurnID, accepted)
	}
	args := request.Payload["args"].(map[string]any)
	output := map[string]string{"value": strings.ToUpper(args["key"].(string))}
	encoded, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"call_id": callID, "output": string(encoded)}
	fixture.post(t, "tool-output", body, http.StatusNoContent)
	fixture.reportWhen(t, func(report scenario.Report) bool { return report.InFlight == 1 && report.ConsumedSteps == 2 })
	duplicate := fixture.post(t, "tool-output", body, http.StatusConflict)
	if !strings.Contains(fmt.Sprint(duplicate), "tool_already_resolved") {
		t.Fatalf("duplicate output = %v", duplicate)
	}
	if err := fixture.engine.Release("run_http", "finish_child"); err != nil {
		t.Fatal(err)
	}
	finished := scenarioEventsUntil(t, scanner, orchestrator.EventTurnCompleted)
	terminal := finished[len(finished)-1]
	_ = stream.Close()
	beforeReplay := fixture.reportWhen(t, func(report scenario.Report) bool { return report.ConsumedSteps == 4 && report.InFlight == 0 })
	replay, replayStream := fixture.events(t, request.Seq)
	replayed := scenarioEventsUntil(t, replay, orchestrator.EventTurnCompleted)
	results := 0
	for _, event := range replayed {
		if event.Seq <= request.Seq || event.Type == orchestrator.EventAgentToolRequest {
			t.Fatalf("replay repeated an acknowledged event: %+v", event)
		}
		if event.Type == orchestrator.EventAgentToolResult {
			results++
			if event.Payload["call_id"] != callID || event.Payload["output"] != string(encoded) {
				t.Fatalf("tool result = %+v", event.Payload)
			}
		}
	}
	if results != 1 || replayed[len(replayed)-1].ID != terminal.ID {
		t.Fatalf("replay results = %d, terminal = %+v", results, replayed[len(replayed)-1])
	}
	_ = replayStream.Close()
	afterReplay, err := fixture.engine.Get("run_http")
	if err != nil || afterReplay.ConsumedSteps != beforeReplay.ConsumedSteps {
		t.Fatalf("replay consumed provider steps: %+v, %v", afterReplay, err)
	}
	second := fixture.post(t, "messages", map[string]any{"message": "Continue"}, http.StatusAccepted)
	if second["turn_id"] == accepted["turn_id"] {
		t.Fatal("second turn reused the first turn ID")
	}
	secondStream, _ := fixture.events(t, terminal.Seq)
	scenarioEventsUntil(t, secondStream, orchestrator.EventTurnCompleted)
	fixture.reportWhen(t, func(report scenario.Report) bool { return report.Status == "completed" && report.ConsumedSteps == 5 })
}

func TestScenarioHTTPParallelSameAgentPromptLanes(t *testing.T) {
	t.Parallel()
	root := scenario.Lane{ID: "root", Purpose: scenario.PurposeOrchestrator, Steps: []scenario.Step{
		{ToolCalls: []scenario.ToolCall{scenarioDelegate("delegate_alpha", "lookup alpha"), scenarioDelegate("delegate_beta", "lookup beta")}},
		{Expect: &scenario.Expectation{Messages: []scenario.MessageExpectation{
			{Role: "tool", ToolCallID: "delegate_alpha", Contains: scenarioText("matched alpha")},
			{Role: "tool", ToolCallID: "delegate_beta", Contains: scenarioText("matched beta")},
		}}, Chunks: []string{"both matched"}},
	}}
	lanes := []scenario.Lane{root}
	for _, key := range []string{"alpha", "beta"} {
		args, err := json.Marshal(map[string]string{"key": key})
		if err != nil {
			t.Fatal(err)
		}
		output, err := json.Marshal(map[string]string{"value": strings.ToUpper(key)})
		if err != nil {
			t.Fatal(err)
		}
		lanes = append(lanes, scenario.Lane{ID: key, Purpose: scenario.PurposeSubagent, Agent: "lookup", Prompt: "lookup " + key, Steps: []scenario.Step{
			{ToolCalls: []scenario.ToolCall{{ID: "lookup_" + key, Name: "lookup_record", Arguments: args}}},
			{Expect: &scenario.Expectation{Messages: []scenario.MessageExpectation{{Role: "tool", ToolCallID: "lookup_" + key, Equals: scenarioText(string(output))}}}, Chunks: []string{"matched " + key}},
		}})
	}
	fixture := newScenarioHandlerFixture(t, scenario.Scenario{Version: 1, Turns: []scenario.Turn{{Message: "Look up both", Lanes: lanes}}})
	fixture.post(t, "messages", map[string]any{"message": "Look up both"}, http.StatusAccepted)
	scanner, _ := fixture.events(t, 0)
	requests := make(map[string]orchestrator.Event)
	for len(requests) < 2 {
		events := scenarioEventsUntil(t, scanner, orchestrator.EventAgentToolRequest)
		request := events[len(events)-1]
		fixture.verifyToolRequest(t, request)
		args := request.Payload["args"].(map[string]any)
		key := args["key"].(string)
		if _, exists := requests[key]; exists {
			t.Fatalf("duplicate tool request for %s", key)
		}
		requests[key] = request
	}
	if requests["alpha"].Agent.InstanceID == requests["beta"].Agent.InstanceID {
		t.Fatal("parallel tasks shared a child instance")
	}
	for _, key := range []string{"beta", "alpha"} {
		output, err := json.Marshal(map[string]string{"value": strings.ToUpper(key)})
		if err != nil {
			t.Fatal(err)
		}
		fixture.post(t, "tool-output", map[string]any{"call_id": requests[key].Payload["call_id"], "output": string(output)}, http.StatusNoContent)
	}
	scenarioEventsUntil(t, scanner, orchestrator.EventTurnCompleted)
	report := fixture.reportWhen(t, func(report scenario.Report) bool { return report.Status == "completed" && report.ConsumedSteps == 6 })
	for _, lane := range report.Turns[0].Lanes[1:] {
		if lane.InstanceID != requests[lane.ID].Agent.InstanceID || lane.ConsumedSteps != 2 || lane.PendingSteps != 0 {
			t.Fatalf("lane identity or consumption mismatch: %+v", lane)
		}
	}
}

func TestScenarioHTTPCancellationAndProviderError(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		step     scenario.Step
		terminal string
		outcome  string
		cancel   bool
	}{
		{"cancelled stream", scenario.Step{Chunks: []string{"partial"}, WaitFor: "hold"}, orchestrator.EventTurnCancelled, "cancelled", true},
		{"scripted provider error", scenario.Step{Chunks: []string{"partial"}, Error: &scenario.ScriptError{Status: 503, Message: "fixture outage"}}, orchestrator.EventTurnFailed, "scripted_error", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fixture := newScenarioHandlerFixture(t, scenario.Scenario{Version: 1, Turns: []scenario.Turn{{
				Message: "Start", Lanes: []scenario.Lane{{ID: "root", Purpose: scenario.PurposeOrchestrator, Steps: []scenario.Step{test.step}}},
			}}})
			fixture.post(t, "messages", map[string]any{"message": "Start"}, http.StatusAccepted)
			scanner, stream := fixture.events(t, 0)
			events := scenarioEventsUntil(t, scanner, orchestrator.EventAgentTextDelta)
			if test.cancel {
				fixture.post(t, "cancel", map[string]any{}, http.StatusAccepted)
			}
			events = append(events, scenarioEventsUntil(t, scanner, test.terminal)...)
			terminal := events[len(events)-1]
			_ = stream.Close()
			report := fixture.reportWhen(t, func(report scenario.Report) bool { return report.InFlight == 0 && report.ConsumedSteps == 1 })
			if report.Turns[0].Lanes[0].Steps[0].Outcome != test.outcome {
				t.Fatalf("step outcome = %+v", report.Turns[0].Lanes[0].Steps[0])
			}
			if test.cancel {
				fixture.post(t, "cancel", map[string]any{}, http.StatusConflict)
			}
			replay, _ := fixture.events(t, 0)
			replayed := scenarioEventsUntil(t, replay, test.terminal)
			terminalCount := 0
			for _, event := range replayed {
				if event.Type == orchestrator.EventTurnCompleted || event.Type == orchestrator.EventTurnCancelled || event.Type == orchestrator.EventTurnFailed {
					terminalCount++
				}
			}
			if terminalCount != 1 || replayed[len(replayed)-1].ID != terminal.ID {
				t.Fatalf("terminal replay count = %d, event = %+v", terminalCount, replayed[len(replayed)-1])
			}
		})
	}
}

func TestScenarioHTTPRejectsUnexpectedConsumerOutput(t *testing.T) {
	t.Parallel()
	fixture := newScenarioHandlerFixture(t, scenario.Scenario{Version: 1, Turns: []scenario.Turn{{Message: "Look up alpha", Lanes: []scenario.Lane{
		{ID: "root", Purpose: scenario.PurposeOrchestrator, Steps: []scenario.Step{
			{ToolCalls: []scenario.ToolCall{scenarioDelegate("delegate_alpha", "lookup alpha")}},
			{Chunks: []string{"would complete only after a valid child result"}},
		}},
		{ID: "child", Purpose: scenario.PurposeSubagent, Agent: "lookup", Prompt: "lookup alpha", Steps: []scenario.Step{
			{ToolCalls: []scenario.ToolCall{{ID: "lookup_alpha", Name: "lookup_record", Arguments: json.RawMessage(`{"key":"alpha"}`)}}},
			{Expect: &scenario.Expectation{Messages: []scenario.MessageExpectation{{Role: "tool", ToolCallID: "lookup_alpha", Equals: scenarioText(`{"value":"ALPHA"}`)}}}, Chunks: []string{"must not be emitted"}},
		}},
	}}}})
	fixture.post(t, "messages", map[string]any{"message": "Look up alpha"}, http.StatusAccepted)
	scanner, _ := fixture.events(t, 0)
	initial := scenarioEventsUntil(t, scanner, orchestrator.EventAgentToolRequest)
	callID := fixture.verifyToolRequest(t, initial[len(initial)-1])
	fixture.post(t, "tool-output", map[string]any{"call_id": callID, "output": `{"value":"WRONG"}`}, http.StatusNoContent)
	failed := scenarioEventsUntil(t, scanner, orchestrator.EventTurnFailed)
	for _, event := range failed {
		if event.Type == orchestrator.EventAgentTextDelta || event.Type == orchestrator.EventAgentTextDone {
			t.Fatalf("unexpected response after failed input assertion: %+v", event)
		}
	}
	report, err := fixture.engine.Get("run_http")
	if err != nil || report.Status != "failed" || report.Failure == nil || report.Failure.Code != "input_mismatch" || report.Failure.LaneID != "child" {
		t.Fatalf("consumer output mismatch report = %+v, %v", report, err)
	}
}

const scenarioControllerTestToken = "synthetic-controller-token-for-gateway-tests"

func scenarioControllerRequest(t *testing.T, server *httptest.Server, method, path string, body any, wantStatus int) {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(method, server.URL+path, bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+scenarioControllerTestToken)
	request.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != wantStatus {
		t.Fatalf("controller %s %s = %d %s, want %d", method, path, response.StatusCode, raw, wantStatus)
	}
}

func TestScenarioHTTPCancelledRunCanBeDeletedAndChatRebound(t *testing.T) {
	t.Parallel()
	fixture := newScenarioHandlerFixture(t, scenario.Scenario{Version: 1, Turns: []scenario.Turn{
		{Message: "Start", Lanes: []scenario.Lane{{ID: "root", Purpose: scenario.PurposeOrchestrator, Steps: []scenario.Step{
			{Chunks: []string{"partial"}, WaitFor: "hold"},
			{Chunks: []string{"unconsumed step"}},
		}}}},
		{Message: "Unused turn", Lanes: []scenario.Lane{{ID: "root", Purpose: scenario.PurposeOrchestrator, Steps: []scenario.Step{{Chunks: []string{"unconsumed turn"}}}}}},
	}})
	handler, err := scenariohttp.New(fixture.engine, scenarioControllerTestToken, func(chatID string) bool {
		chat, exists := fixture.manager.Get(chatID)
		return exists && chat.TurnInProgress()
	})
	if err != nil {
		t.Fatal(err)
	}
	controller := httptest.NewServer(handler)
	controller.Client().Timeout = 5 * time.Second
	t.Cleanup(controller.Close)
	fixture.post(t, "messages", map[string]any{"message": "Start"}, http.StatusAccepted)
	scanner, stream := fixture.events(t, 0)
	scenarioEventsUntil(t, scanner, orchestrator.EventAgentTextDelta)
	scenarioControllerRequest(t, controller, http.MethodDelete, "/runs/run_http", nil, http.StatusConflict)
	replacement := scenario.Binding{RunID: "run_http", ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "wsp_1", ChatID: "cht_1", Scenario: scenario.Scenario{Version: 1, Turns: []scenario.Turn{{
		Message: "Restart", Lanes: []scenario.Lane{{ID: "root", Purpose: scenario.PurposeOrchestrator, Steps: []scenario.Step{{Chunks: []string{"fresh run complete"}}}}},
	}}}}
	scenarioControllerRequest(t, controller, http.MethodPost, "/runs", replacement, http.StatusConflict)
	fixture.post(t, "cancel", map[string]any{}, http.StatusAccepted)
	cancelled := scenarioEventsUntil(t, scanner, orchestrator.EventTurnCancelled)
	terminal := cancelled[len(cancelled)-1]
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	report := fixture.reportWhen(t, func(report scenario.Report) bool { return report.InFlight == 0 && report.ConsumedSteps == 1 })
	if report.PendingSteps != 2 || report.Turns[0].Lanes[0].Steps[0].Outcome != "cancelled" {
		t.Fatalf("cancelled run did not retain unused work: %+v", report)
	}
	scenarioControllerRequest(t, controller, http.MethodDelete, "/runs/run_http", nil, http.StatusNoContent)
	scenarioControllerRequest(t, controller, http.MethodGet, "/runs/run_http", nil, http.StatusNotFound)
	scenarioControllerRequest(t, controller, http.MethodPost, "/runs", replacement, http.StatusCreated)
	pending := fixture.reportWhen(t, func(report scenario.Report) bool { return report.Status == "pending" })
	if pending.ConsumedSteps != 0 || pending.PendingSteps != 1 || len(pending.Turns) != 1 {
		t.Fatalf("replacement retained cancelled run state: %+v", pending)
	}
	accepted := fixture.post(t, "messages", map[string]any{"message": "Restart"}, http.StatusAccepted)
	if terminal.TurnID == nil || accepted["turn_id"] == *terminal.TurnID {
		t.Fatal("replacement run reused the cancelled turn ID")
	}
	restarted, _ := fixture.events(t, terminal.Seq)
	finished := scenarioEventsUntil(t, restarted, orchestrator.EventTurnCompleted)
	if finished[len(finished)-1].TurnID == nil || *finished[len(finished)-1].TurnID != accepted["turn_id"] {
		t.Fatalf("replacement terminal belongs to a different turn: %+v", finished[len(finished)-1])
	}
	fixture.reportWhen(t, func(report scenario.Report) bool { return report.Status == "completed" && report.ConsumedSteps == 1 })
}
