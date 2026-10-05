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

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	events := buf.Events()
	delegates := eventsOfType(events, EventAgentDelegated)
	if len(delegates) != 1 {
		t.Fatalf("agent.delegated count = %d, want 1", len(delegates))
	}
	if delegates[0].Payload["child_name"] != "researcher" {
		t.Errorf("agent.delegated child_name = %v, want researcher", delegates[0].Payload["child_name"])
	}
	if delegates[0].Payload["mode"] != "foreground" {
		t.Errorf("agent.delegated mode = %v, want foreground", delegates[0].Payload["mode"])
	}
	if delegates[0].Payload["title"] != "Cerca" {
		t.Errorf("agent.delegated title = %v, want Cerca", delegates[0].Payload["title"])
	}
	if delegates[0].Payload["task"] != "Cerca X" {
		t.Errorf("agent.delegated task = %v, want Cerca X", delegates[0].Payload["task"])
	}
	if delegates[0].Payload["child_instance_id"] == "" {
		t.Error("agent.delegated child_instance_id is empty")
	}
	if delegates[0].Agent == nil || delegates[0].Agent.InstanceID != completion.InstanceID {
		t.Errorf("agent.delegated agent = %+v, want the orchestrator instance %q", delegates[0].Agent, completion.InstanceID)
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
	childID := taskIDFromMessages(parentCalls[1].messages, completedTaskIDRe)
	if !ValidCompletionID(childID) {
		t.Fatalf("completed task id = %q, want cmpl_ id", childID)
	}
	want := "<task id=\"" + childID + "\" state=\"completed\">\n" +
		"<task_result>Risultato ricerca</task_result>\n" +
		"</task>"
	if gotTools[0].Content != want {
		t.Errorf("foreground tool result mismatch:\ngot:\n%s\nwant:\n%s", gotTools[0].Content, want)
	}

	// Child events: delegate, started, text delta, done, all carrying the
	// child agent instance under the orchestrator instance.
	started := eventsOfType(events, EventAgentStarted)
	if len(started) != 2 {
		t.Fatalf("agent.started count = %d, want 2 (orchestrator + child)", len(started))
	}
	childStarted := started[1]
	if childStarted.Agent == nil || childStarted.Agent.InstanceID == "" {
		t.Errorf("child agent.started agent = %+v, want a child instance id", childStarted.Agent)
	}
	if childStarted.Agent.ParentID != completion.InstanceID {
		t.Errorf("child agent.started parent instance = %q, want %q", childStarted.Agent.ParentID, completion.InstanceID)
	}
	if childStarted.Agent.Name != "researcher" || childStarted.Agent.Role != "leaf" {
		t.Errorf("child agent.started agent = %+v, want researcher/leaf", childStarted.Agent)
	}
	if childStarted.Payload["name"] != "researcher" || childStarted.Payload["role"] != "leaf" {
		t.Errorf("child agent.started payload = %v, want name/role researcher/leaf", childStarted.Payload)
	}
	if childStarted.Payload["model"] != "orch-model" {
		t.Errorf("child agent.started model = %v, want orch-model (parent effective)", childStarted.Payload["model"])
	}
	if childStarted.Payload["parent_id"] != completion.InstanceID {
		t.Errorf("child agent.started parent_id = %v, want %q", childStarted.Payload["parent_id"], completion.InstanceID)
	}

	deltas := eventsOfType(events, EventAgentTextDelta)
	if len(deltas) != 2 {
		t.Fatalf("agent.text.delta count = %d, want 2 (child + parent)", len(deltas))
	}
	childDelta := deltas[0]
	if childDelta.Agent == nil || childDelta.Agent.InstanceID == "" {
		t.Errorf("child agent.text.delta agent = %+v, want the child instance", childDelta.Agent)
	}
	if childDelta.Payload["delta"] != "Risultato ricerca" {
		t.Errorf("child agent.text.delta delta = %v, want Risultato ricerca", childDelta.Payload["delta"])
	}

	done := eventsOfType(events, EventAgentDone)
	if len(done) != 2 {
		t.Fatalf("agent.done count = %d, want 2 (child + root)", len(done))
	}
	childDone, ok := agentDoneFor(events, childStarted.Agent.InstanceID)
	if !ok {
		t.Fatalf("no agent.done for the child instance %q", childStarted.Agent.InstanceID)
	}
	if childDone.Payload["status"] != "completed" {
		t.Errorf("child agent.done status = %v, want completed", childDone.Payload["status"])
	}
	if childDone.Payload["summary"] != "Risultato ricerca" {
		t.Errorf("child agent.done summary = %v, want Risultato ricerca", childDone.Payload["summary"])
	}
	if childDone.Agent == nil || childDone.Agent.InstanceID == "" || childDone.Agent.ParentID != completion.InstanceID {
		t.Errorf("child agent.done agent = %+v, want the child instance under %q", childDone.Agent, completion.InstanceID)
	}
	rootDone, ok := agentDoneFor(events, completion.InstanceID)
	if !ok {
		t.Fatalf("no root agent.done for instance %q", completion.InstanceID)
	}
	if rootDone.Payload["status"] != "completed" {
		t.Errorf("root agent.done status = %v, want completed", rootDone.Payload["status"])
	}
	if rootDone.Payload["summary"] != "Sintesi: ho trovato i dati." {
		t.Errorf("root agent.done summary = %v, want Sintesi: ho trovato i dati.", rootDone.Payload["summary"])
	}

	// The orchestrator agent.started carries the resolved orchestrator model.
	startedPayload := firstPayload(events, EventAgentStarted)
	if startedPayload["model"] != "orch-model" {
		t.Errorf("orchestrator agent.started model = %v, want orch-model", startedPayload["model"])
	}
	// Completion linked to the parent and usage aggregated (10+30+50 prompt,
	// 20+40+60 completion).
	if completion.Usage.PromptTokens != 90 {
		t.Errorf("aggregated prompt tokens = %d, want 90", completion.Usage.PromptTokens)
	}
	if completion.Usage.CompletionTokens != 120 {
		t.Errorf("aggregated completion tokens = %d, want 120", completion.Usage.CompletionTokens)
	}
	donePayload := firstPayload(events, EventTurnCompleted)
	usage, ok := donePayload["usage"].(map[string]any)
	if !ok {
		t.Fatalf("turn.completed usage = %v, want object", donePayload["usage"])
	}
	if usage["input_tokens"] != 90 || usage["output_tokens"] != 120 {
		t.Errorf("turn.completed usage = %v, want 90/120", usage)
	}
}
