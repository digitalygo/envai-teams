package orchestrator

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

// TestRunHappyPath covers the no-delegation run: the events sequence starts
// with completion.started (model + team_id), streams agent.delta, closes with
// orchestrator.done and completion.done last, and the returned completion
// carries team id, effective model and the aggregated usage.
func TestRunHappyPath(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider([]providerHandler{respond("Hello, world!")}, nil)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.Run(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if completion.ID == "" {
		t.Error("completion.ID is empty")
	}
	if !ValidCompletionID(completion.ID) {
		t.Errorf("completion.ID = %q, want cmpl_ shape", completion.ID)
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
	if events[0].Type != EventCompletionStarted {
		t.Errorf("first event = %q, want completion.started", events[0].Type)
	}
	last := events[len(events)-1]
	if last.Type != EventCompletionDone {
		t.Errorf("last event = %q, want completion.done", last.Type)
	}

	started := firstPayload(events, EventCompletionStarted)
	if started["model"] != "orch-model" {
		t.Errorf("completion.started model = %v, want orch-model", started["model"])
	}
	if started["team_id"] != team.ID {
		t.Errorf("completion.started team_id = %v, want %q", started["team_id"], team.ID)
	}
	if started["chat_id"] != "cht_1" {
		t.Errorf("completion.started chat_id = %v, want cht_1", started["chat_id"])
	}

	delta := eventsOfType(events, EventAgentDelta)
	if len(delta) != 1 {
		t.Fatalf("agent.delta count = %d, want 1", len(delta))
	}
	if delta[0].Payload["text"] != "Hello, world!" {
		t.Errorf("agent.delta text = %v, want Hello, world!", delta[0].Payload["text"])
	}

	done := eventsOfType(events, EventOrchestratorDone)
	if len(done) != 1 {
		t.Fatalf("orchestrator.done count = %d, want 1", len(done))
	}
	if done[0].Payload["final_message"] != "Hello, world!" {
		t.Errorf("orchestrator.done final_message = %v, want Hello, world!", done[0].Payload["final_message"])
	}

	donePayload := firstPayload(events, EventCompletionDone)
	usage, ok := donePayload["usage"].(map[string]any)
	if !ok {
		t.Fatalf("completion.done usage = %v, want object", donePayload["usage"])
	}
	if usage["prompt_tokens"] != 10 || usage["completion_tokens"] != 20 {
		t.Errorf("completion.done usage = %v, want 10/20", usage)
	}
	if usage["sprite_cpu_ms"] != int64(0) || usage["sprite_ram_gb_ms"] != int64(0) {
		t.Errorf("completion.done sprite usage = %v, want 0 in M5", usage)
	}
	if donePayload["cost_usd"] != float64(0) {
		t.Errorf("completion.done cost_usd = %v, want 0 for a provider without cost", donePayload["cost_usd"])
	}
	if donePayload["finish_reason"] != FinishStop {
		t.Errorf("completion.done finish_reason = %v, want stop", donePayload["finish_reason"])
	}

	calls := provider.ParentCalls()
	if len(calls) != 1 {
		t.Fatalf("parent call count = %d, want 1", len(calls))
	}
	if calls[0].model != "orch-model" {
		t.Errorf("parent model = %q, want orch-model", calls[0].model)
	}
	if firstSystem(calls[0]) != OrchestratorPrompt(team.Orchestrator, invocableNames(team)) {
		t.Errorf("parent system prompt mismatch:\n%s", firstSystem(calls[0]))
	}
	if len(calls[0].tools) != 1 || calls[0].tools[0].Name != "delegate_task" {
		t.Errorf("parent tools = %+v, want [delegate_task]", calls[0].tools)
	}
	users := userMessages(calls[0])
	if len(users) != 1 || users[0].Content != "Ciao" {
		t.Errorf("parent user messages = %+v, want [Ciao]", users)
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
		{"empty workspace", CompletionRequest{UserID: "u", ChatID: "c"}},
		{"empty chat", CompletionRequest{UserID: "u", WorkspaceID: "w"}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := rt.Run(context.Background(), tt.req, buf); err == nil {
				t.Error("Run() error = nil, want validation error")
			}
		})
	}

	if _, err := rt.Run(context.Background(), testRequest("cht_1", testUser("x")), nil); err == nil {
		t.Error("Run() with nil sink error = nil, want validation error")
	}

	badCfg := NewRuntime(&fakeResolver{}, newFakeProvider(nil, nil), subagent.Config{SubagentDepth: 0})
	if _, err := badCfg.Run(context.Background(), testRequest("cht_1", testUser("x")), buf); err == nil {
		t.Error("Run() with invalid cfg error = nil, want validation error")
	}

	if len(buf.Events()) != 0 {
		t.Errorf("events emitted before validation: %d", len(buf.Events()))
	}
}

// TestRunTeamResolutionFailure verifies the team_resolution_failed path: the
// error event is emitted and the resolver error is returned.
func TestRunTeamResolutionFailure(t *testing.T) {
	t.Parallel()

	boom := errors.New("db down")
	resolver := &fakeResolver{teamErr: boom}
	rt := newTestRuntime(resolver, newFakeProvider(nil, nil))
	buf := &EventBuffer{}

	_, err := rt.Run(context.Background(), testRequest("cht_1", testUser("x")), buf)
	if !errors.Is(err, boom) {
		t.Fatalf("Run() error = %v, want %v", err, boom)
	}
	events := buf.Events()
	if len(events) != 1 || events[0].Type != EventCompletionError {
		t.Fatalf("events = %+v, want a single completion.error", events)
	}
	payload := events[0].Payload
	if payload["code"] != "team_resolution_failed" {
		t.Errorf("completion.error code = %v, want team_resolution_failed", payload["code"])
	}
	if payload["message"] != "db down" {
		t.Errorf("completion.error message = %v, want db down", payload["message"])
	}
}
