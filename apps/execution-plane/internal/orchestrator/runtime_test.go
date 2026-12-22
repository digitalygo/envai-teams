package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

// TestRunHappyPath covers the no-delegation run: the events sequence starts
// with turn.started and the orchestrator agent.started, streams
// agent.text.delta, closes with agent.text.done and turn.completed last,
// and the returned completion carries team id, effective model, the generated
// instance id and the aggregated usage.
func TestRunHappyPath(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider([]providerHandler{respond("Hello, world!")}, nil)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}

	if completion.ID == "" {
		t.Error("completion.ID is empty")
	}
	if !ValidCompletionID(completion.ID) {
		t.Errorf("completion.ID = %q, want cmpl_ shape", completion.ID)
	}
	if completion.InstanceID == "" || !strings.HasPrefix(completion.InstanceID, "ag_") {
		t.Errorf("completion.InstanceID = %q, want generated ag_ id", completion.InstanceID)
	}
	if completion.TeamID != team.ID {
		t.Errorf("completion.TeamID = %q, want %q", completion.TeamID, team.ID)
	}
	if completion.Model != "orch-model" {
		t.Errorf("completion.Model = %q, want orch-model", completion.Model)
	}
	if completion.Status != StatusSucceeded {
		t.Errorf("completion.Status = %q, want %q", completion.Status, StatusSucceeded)
	}
	if completion.FinishReason != FinishStop {
		t.Errorf("completion.FinishReason = %q, want %q", completion.FinishReason, FinishStop)
	}
	if completion.Usage.PromptTokens != 10 || completion.Usage.CompletionTokens != 20 {
		t.Errorf("completion.Usage = %+v, want 10/20", completion.Usage)
	}
	if completion.CostUSD != 0 {
		t.Errorf("completion.CostUSD = %v, want 0 for a provider without cost", completion.CostUSD)
	}
	if completion.FinishedAt.Before(completion.StartedAt) {
		t.Error("FinishedAt before StartedAt")
	}

	events := buf.Events()
	if len(events) == 0 {
		t.Fatal("no events emitted")
	}
	if events[0].Type != EventTurnStarted {
		t.Errorf("first event = %q, want turn.started", events[0].Type)
	}
	last := events[len(events)-1]
	if last.Type != EventTurnCompleted {
		t.Errorf("last event = %q, want turn.completed", last.Type)
	}

	turnStarted := firstPayload(events, EventTurnStarted)
	if turnStarted["turn_id"] == "" {
		t.Errorf("turn.started turn_id = %v, want a turn id", turnStarted["turn_id"])
	}
	if turnStarted["input"] != "Ciao" {
		t.Errorf("turn.started input = %v, want Ciao", turnStarted["input"])
	}

	started := eventsOfType(events, EventAgentStarted)
	if len(started) != 1 {
		t.Fatalf("agent.started count = %d, want 1 (the orchestrator)", len(started))
	}
	if started[0].Payload["name"] != "orchestrator" || started[0].Payload["role"] != "orchestrator" {
		t.Errorf("orchestrator agent.started = %v, want name/role orchestrator", started[0].Payload)
	}
	if started[0].Payload["model"] != "orch-model" {
		t.Errorf("orchestrator agent.started model = %v, want orch-model", started[0].Payload["model"])
	}
	if started[0].Payload["parent_id"] != nil {
		t.Errorf("orchestrator agent.started parent_id = %v, want nil", started[0].Payload["parent_id"])
	}
	if started[0].Agent == nil || started[0].Agent.InstanceID != completion.InstanceID {
		t.Errorf("orchestrator agent.started agent = %+v, want instance %q", started[0].Agent, completion.InstanceID)
	}

	delta := eventsOfType(events, EventAgentTextDelta)
	if len(delta) != 1 {
		t.Fatalf("agent.text.delta count = %d, want 1", len(delta))
	}
	if delta[0].Payload["delta"] != "Hello, world!" {
		t.Errorf("agent.text.delta delta = %v, want Hello, world!", delta[0].Payload["delta"])
	}

	done := eventsOfType(events, EventAgentTextDone)
	if len(done) != 1 {
		t.Fatalf("agent.text.done count = %d, want 1", len(done))
	}
	if done[0].Payload["text"] != "Hello, world!" {
		t.Errorf("agent.text.done text = %v, want Hello, world!", done[0].Payload["text"])
	}

	donePayload := firstPayload(events, EventTurnCompleted)
	usage, ok := donePayload["usage"].(map[string]any)
	if !ok {
		t.Fatalf("turn.completed usage = %v, want object", donePayload["usage"])
	}
	if usage["input_tokens"] != 10 || usage["output_tokens"] != 20 {
		t.Errorf("turn.completed usage = %v, want 10/20", usage)
	}
	if usage["sprite_ms"] != int64(0) {
		t.Errorf("turn.completed sprite usage = %v, want 0 in M5", usage["sprite_ms"])
	}
	if usage["sprite_ram_gb_ms"] != int64(0) {
		t.Errorf("turn.completed sprite ram usage = %v, want 0 in M5", usage["sprite_ram_gb_ms"])
	}
	if usage["tool_calls"] != 0 {
		t.Errorf("turn.completed tool_calls = %v, want 0 in M5", usage["tool_calls"])
	}
	if usage["cost_usd"] != float64(0) {
		t.Errorf("turn.completed usage.cost_usd = %v, want 0 for a provider without cost", usage["cost_usd"])
	}
	if donePayload["cost"] != float64(0) {
		t.Errorf("turn.completed cost = %v, want 0 for a provider without cost", donePayload["cost"])
	}
	if donePayload["finish_reason"] != FinishStop {
		t.Errorf("turn.completed finish_reason = %v, want stop", donePayload["finish_reason"])
	}
	if donePayload["turn_id"] != turnStarted["turn_id"] {
		t.Errorf("turn.completed turn_id = %v, want %v", donePayload["turn_id"], turnStarted["turn_id"])
	}

	calls := provider.ParentCalls()
	if len(calls) != 1 {
		t.Fatalf("parent call count = %d, want 1", len(calls))
	}
	if calls[0].model != "orch-model" {
		t.Errorf("parent model = %q, want orch-model", calls[0].model)
	}
	if firstSystem(calls[0]) != OrchestratorPrompt(team.Orchestrator, invocableDescriptions(team)) {
		t.Errorf("parent system prompt mismatch:\n%s", firstSystem(calls[0]))
	}
	if strings.Join(toolNames(calls[0].tools), ", ") != "delegate_task, set_chat_title, execute, exa_search, exa_contents, calculator, convert_units" {
		t.Errorf("parent tools = %+v, want [delegate_task set_chat_title execute exa_search exa_contents calculator convert_units]", calls[0].tools)
	}
	users := userMessages(calls[0])
	if len(users) != 1 || users[0].Content != "Ciao" {
		t.Errorf("parent user messages = %+v, want [Ciao]", users)
	}
	if len(provider.ChildCalls()) != 0 {
		t.Error("unexpected child calls")
	}
}

func TestRunWithoutSubagentsOmitsDelegateTask(t *testing.T) {
	t.Parallel()
	team := testTeam(nil)
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider([]providerHandler{respond("Direct answer")}, nil)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	calls := provider.ParentCalls()
	if len(calls) != 1 {
		t.Fatalf("parent call count = %d, want 1", len(calls))
	}
	if strings.Join(toolNames(calls[0].tools), ", ") != "set_chat_title, execute, exa_search, exa_contents, calculator, convert_units" {
		t.Errorf("parent tools = %+v, want [set_chat_title execute exa_search exa_contents calculator convert_units]", calls[0].tools)
	}
	if system := firstSystem(calls[0]); strings.Contains(system, "delegate_task") {
		t.Errorf("parent system prompt mentions delegate_task without subagents: %q", system)
	}
	if len(provider.ChildCalls()) != 0 {
		t.Error("unexpected child calls")
	}
}

// TestRunInvalidInput verifies the validation contract: invalid input returns
// an error BEFORE any event is emitted.
func TestRunInvalidInput(t *testing.T) {
	t.Parallel()

	rt := newTestRuntime(&fakeResolver{}, newFakeProvider(nil, nil))
	buf := &EventBuffer{}

	cases := []struct {
		name string
		req  CompletionRequest
	}{
		{"empty user", CompletionRequest{WorkspaceID: "w", ChatID: "c"}},
		{"empty workspace", CompletionRequest{ProjectID: "u", ChatID: "c"}},
		{"empty chat", CompletionRequest{ProjectID: "u", WorkspaceID: "w"}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := rt.ExecuteTurn(context.Background(), tt.req, buf); err == nil {
				t.Error("ExecuteTurn() error = nil, want validation error")
			}
		})
	}

	if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("x")), nil); err == nil {
		t.Error("Run() with nil sink error = nil, want validation error")
	}

	badCfg := NewRuntime(&fakeResolver{}, newFakeProvider(nil, nil), subagent.Config{SubagentDepth: 0})
	if _, err := badCfg.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("x")), buf); err == nil {
		t.Error("ExecuteTurn() with invalid cfg error = nil, want validation error")
	}

	if len(buf.Events()) != 0 {
		t.Errorf("events emitted before validation: %d", len(buf.Events()))
	}
}

func TestRunTeamResolutionFailure(t *testing.T) {
	t.Parallel()

	boom := errors.New("db down")
	resolver := &fakeResolver{teamErr: boom}
	rt := newTestRuntime(resolver, newFakeProvider(nil, nil))
	buf := &EventBuffer{}

	_, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("x")), buf)
	if !errors.Is(err, boom) {
		t.Fatalf("ExecuteTurn() error = %v, want %v", err, boom)
	}
	events := buf.Events()
	if len(events) != 2 || events[0].Type != EventTurnStarted || events[1].Type != EventTurnFailed {
		t.Fatalf("events = %+v, want [turn.started turn.failed]", events)
	}
	if events[0].Payload["input"] != "x" {
		t.Errorf("turn.started input = %v, want x", events[0].Payload["input"])
	}
	if got := len(eventsOfType(events, EventAgentStarted)); got != 0 {
		t.Errorf("agent.started count = %d, want 0 (resolution failed before the root started)", got)
	}
	payload := events[1].Payload
	if payload["code"] != "team_resolution_failed" {
		t.Errorf("turn.failed code = %v, want team_resolution_failed", payload["code"])
	}
	if payload["message"] != "db down" {
		t.Errorf("turn.failed message = %v, want db down", payload["message"])
	}
}
