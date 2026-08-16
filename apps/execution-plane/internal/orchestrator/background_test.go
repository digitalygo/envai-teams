package orchestrator

import (
	"context"
	"errors"
	"testing"
)

// TestBackgroundDelegate covers the background flow: the parent receives the
// immediate running ack, ends its turn with final content while the child
// still runs, and after the child completes the synthetic wrapper plus the
// fixed BackgroundProcessDirective are injected as one role=user message into
// the NEXT parent call; the second turn finalizes and completion.done
// aggregates the child usage.
func TestBackgroundDelegate(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "BG task", "Prompt BG", "researcher", "", true)),
			respondUsage("Avviato, attendo il risultato.", 30, 40),
			respondUsage("Sintesi finale del task in background.", 70, 80),
		},
		[]providerHandler{
			respondUsage("BG result", 50, 60),
		},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.Run(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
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
	inputs := delegates[0].Payload["inputs"].(map[string]any)
	if inputs["background"] != true {
		t.Errorf("delegate inputs.background = %v, want true", inputs["background"])
	}
	childID := delegates[0].Payload["task"].(string)
	if !ValidCompletionID(childID) {
		t.Fatalf("delegate task = %q, want cmpl_ id", childID)
	}
	started := eventsOfType(events, EventAgentStarted)
	if len(started) != 1 {
		t.Fatalf("agent.started count = %d, want 1", len(started))
	}
	if started[0].Payload["background"] != true {
		t.Errorf("agent.started background = %v, want true", started[0].Payload["background"])
	}

	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 3 {
		t.Fatalf("parent call count = %d, want 3", len(parentCalls))
	}

	// Immediate ack of the background delegate.
	tools := toolMessages(parentCalls[1])
	if len(tools) != 1 {
		t.Fatalf("parent tool messages after delegate = %+v, want 1", tools)
	}
	wantAck := "<task id=\"" + childID + "\" state=\"running\">\n" +
		"Background task started. You will be notified automatically when it completes.\n" +
		"</task>"
	if tools[0].Content != wantAck {
		t.Errorf("running ack mismatch:\ngot:\n%s\nwant:\n%s", tools[0].Content, wantAck)
	}

	// The synthetic notification + directive is injected as ONE role=user
	// message into the next parent call.
	wantInjected := BackgroundCompleted(childID, "BG task", "BG result") + "\n\n" + BackgroundProcessDirective
	users := userMessages(parentCalls[2])
	found := false
	for _, u := range users {
		if u.Content == wantInjected {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("synthetic injection missing in next parent call;\nusers:\n%+v\nwant one user message:\n%s", users, wantInjected)
	}

	// orchestrator.done is emitted exactly once, at the end (never for the
	// intermediate turn that still had a background child pending).
	dones := eventsOfType(events, EventOrchestratorDone)
	if len(dones) != 1 {
		t.Fatalf("orchestrator.done count = %d, want 1", len(dones))
	}
	if dones[0].Payload["final_message"] != "Sintesi finale del task in background." {
		t.Errorf("orchestrator.done final_message = %v", dones[0].Payload["final_message"])
	}

	// completion.done aggregates child usage: 10+30+50+70 prompt, 20+40+60+80
	// completion.
	if completion.Usage.PromptTokens != 160 {
		t.Errorf("aggregated prompt tokens = %d, want 160", completion.Usage.PromptTokens)
	}
	if completion.Usage.CompletionTokens != 200 {
		t.Errorf("aggregated completion tokens = %d, want 200", completion.Usage.CompletionTokens)
	}
	donePayload := firstPayload(events, EventCompletionDone)
	usage := donePayload["usage"].(map[string]any)
	if usage["prompt_tokens"] != 160 || usage["completion_tokens"] != 200 {
		t.Errorf("completion.done usage = %v, want 160/200", usage)
	}
}

// TestRunBackgroundFailed covers the background failure path: the failed wrapper
// is injected with the sanitized error and the parent finalizes.
func TestRunBackgroundFailed(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "BG fail", "Prompt", "researcher", "", true)),
			respondUsage("Avviato.", 10, 20),
			respondUsage("Il task in background è fallito.", 10, 20),
		},
		[]providerHandler{
			respondErr(errors.New("boom")),
		},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.Run(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	childID := firstPayload(buf.Events(), EventOrchestratorDelegate)["task"].(string)
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 3 {
		t.Fatalf("parent call count = %d, want 3", len(parentCalls))
	}
	wantInjected := BackgroundFailed(childID, "boom") + "\n\n" + BackgroundProcessDirective
	users := userMessages(parentCalls[2])
	found := false
	for _, u := range users {
		if u.Content == wantInjected {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("failed synthetic injection missing;\nusers:\n%+v\nwant:\n%s", users, wantInjected)
	}
	// The failed child still delivered its agent.done.
	dones := eventsOfType(buf.Events(), EventAgentDone)
	if len(dones) != 1 || dones[0].Payload["summary"] != "boom" {
		t.Errorf("agent.done = %+v, want summary boom", dones)
	}
}

// TestRunBackgroundCancelled covers the background cancellation injection: a
// child cancelled without the run being cancelled injects the cancelled
// wrapper. (Run-level cancellation suppresses injection entirely; that is
// covered by TestRunCancelBackground.)
func TestRunBackgroundCancelled(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "BG cancel", "Prompt", "researcher", "", true)),
			respondUsage("Avviato.", 10, 20),
			respondUsage("Il task è stato annullato.", 10, 20),
		},
		// The child is cancelled by the fake provider simulating a
		// task-level cancellation while the run context stays alive.
		[]providerHandler{
			func(ctx context.Context, call providerCall) (ProviderResponse, error) {
				return ProviderResponse{}, errChildCancelled
			},
		},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.Run(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	childID := firstPayload(buf.Events(), EventOrchestratorDelegate)["task"].(string)
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 3 {
		t.Fatalf("parent call count = %d, want 3", len(parentCalls))
	}
	wantInjected := BackgroundCancelled(childID) + "\n\n" + BackgroundProcessDirective
	found := false
	for _, u := range userMessages(parentCalls[2]) {
		if u.Content == wantInjected {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("cancelled synthetic injection missing; users:\n%+v", userMessages(parentCalls[2]))
	}
}
