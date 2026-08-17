package orchestrator

import (
	"context"
	"strings"
	"testing"
)

// TestDelegateForeground covers one foreground delegate_task: the child runs
// with the substituted subagent prompt, the tool result is the exact XML
// golden, the parent continues and finalizes, the child completion is linked
// to the parent and usage is aggregated across parent and child.
func TestDelegateForeground(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Cerca", "Cerca X", "researcher", "", false)),
			respondUsage("Sintesi: ho trovato i dati.", 50, 60),
		},
		[]providerHandler{
			respondUsage("Risultato ricerca", 30, 40),
		},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.Run(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	events := buf.Events()
	delegates := eventsOfType(events, EventOrchestratorDelegate)
	if len(delegates) != 1 {
		t.Fatalf("orchestrator.delegate count = %d, want 1", len(delegates))
	}
	childID, _ := delegates[0].Payload["task"].(string)
	if !ValidCompletionID(childID) {
		t.Fatalf("delegate task = %q, want cmpl_ id", childID)
	}
	if delegates[0].Payload["to_agent_id"] != "agt_researcher" {
		t.Errorf("delegate to_agent_id = %v, want agt_researcher", delegates[0].Payload["to_agent_id"])
	}
	inputs, ok := delegates[0].Payload["inputs"].(map[string]any)
	if !ok {
		t.Fatalf("delegate inputs = %v, want object", delegates[0].Payload["inputs"])
	}
	if inputs["description"] != "Cerca" {
		t.Errorf("delegate inputs.description = %v, want Cerca", inputs["description"])
	}
	if inputs["background"] != false {
		t.Errorf("delegate inputs.background = %v, want false", inputs["background"])
	}

	// The child ran with the substituted subagent prompt: name, role and the
	// permissions summary (the orchestrator has no perms, so the summary is
	// "nessuno").
	childCalls := provider.ChildCalls()
	if len(childCalls) != 1 {
		t.Fatalf("child call count = %d, want 1", len(childCalls))
	}
	system := firstSystem(childCalls[0])
	if !strings.Contains(system, "researcher") || !strings.Contains(system, "leaf") {
		t.Errorf("child system prompt = %q, want name and role", system)
	}
	users := userMessages(childCalls[0])
	if len(users) != 1 || users[0].Content != "Cerca X" {
		t.Errorf("child user messages = %+v, want the delegated prompt", users)
	}

	// The parent's next call carries the exact completed wrapper as the tool
	// message.
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent call count = %d, want 2", len(parentCalls))
	}
	gotTools := toolMessages(parentCalls[1])
	if len(gotTools) != 1 {
		t.Fatalf("parent tool messages = %+v, want 1", gotTools)
	}
	want := "<task id=\"" + childID + "\" state=\"completed\">\n" +
		"<task_result>Risultato ricerca</task_result>\n" +
		"</task>"
	if gotTools[0].Content != want {
		t.Errorf("foreground tool result mismatch:\ngot:\n%s\nwant:\n%s", gotTools[0].Content, want)
	}

	// Child events: delegate, started, delta, done, all with the child id.
	started := eventsOfType(events, EventAgentStarted)
	if len(started) != 1 {
		t.Fatalf("agent.started count = %d, want 1", len(started))
	}
	if started[0].CompletionID != childID {
		t.Errorf("agent.started completion_id = %q, want %q", started[0].CompletionID, childID)
	}
	if started[0].ParentCompletionID != completion.ID {
		t.Errorf("agent.started parent_completion_id = %q, want %q", started[0].ParentCompletionID, completion.ID)
	}
	if started[0].Payload["goal"] != "Cerca" {
		t.Errorf("agent.started goal = %v, want Cerca", started[0].Payload["goal"])
	}
	if started[0].Agent == nil || started[0].Agent.Name != "researcher" || started[0].Agent.Role != "leaf" {
		t.Errorf("agent.started agent = %+v, want researcher/leaf", started[0].Agent)
	}

	deltas := eventsOfType(events, EventAgentDelta)
	if len(deltas) != 2 {
		t.Fatalf("agent.delta count = %d, want 2 (child + parent)", len(deltas))
	}
	childDelta := deltas[0]
	if childDelta.CompletionID != childID {
		t.Errorf("child agent.delta completion_id = %q, want %q", childDelta.CompletionID, childID)
	}
	if childDelta.Payload["text"] != "Risultato ricerca" {
		t.Errorf("child agent.delta text = %v, want Risultato ricerca", childDelta.Payload["text"])
	}

	done := eventsOfType(events, EventAgentDone)
	if len(done) != 1 {
		t.Fatalf("agent.done count = %d, want 1", len(done))
	}
	if done[0].CompletionID != childID {
		t.Errorf("agent.done completion_id = %q, want %q", done[0].CompletionID, childID)
	}
	if done[0].Payload["summary"] != "Risultato ricerca" {
		t.Errorf("agent.done summary = %v, want Risultato ricerca", done[0].Payload["summary"])
	}

	// Completion linked to the parent and usage aggregated (10+30+50 prompt,
	// 20+40+60 completion).
	startedPayload := firstPayload(events, EventCompletionStarted)
	if startedPayload["model"] != "orch-model" {
		t.Errorf("completion.started model = %v, want orch-model", startedPayload["model"])
	}
	if completion.Usage.PromptTokens != 90 {
		t.Errorf("aggregated prompt tokens = %d, want 90", completion.Usage.PromptTokens)
	}
	if completion.Usage.CompletionTokens != 120 {
		t.Errorf("aggregated completion tokens = %d, want 120", completion.Usage.CompletionTokens)
	}
	donePayload := firstPayload(events, EventCompletionDone)
	usage, ok := donePayload["usage"].(map[string]any)
	if !ok {
		t.Fatalf("completion.done usage = %v, want object", donePayload["usage"])
	}
	if usage["prompt_tokens"] != 90 || usage["completion_tokens"] != 120 {
		t.Errorf("completion.done usage = %v, want 90/120", usage)
	}
}
