package orchestrator

import (
	"context"
	"errors"
	"strings"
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

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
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
	if delegates[0].Payload["mode"] != "background" {
		t.Errorf("agent.delegated mode = %v, want background", delegates[0].Payload["mode"])
	}
	if delegates[0].Payload["child_instance_id"] == "" {
		t.Error("agent.delegated child_instance_id is empty")
	}
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 3 {
		t.Fatalf("parent call count = %d, want 3", len(parentCalls))
	}
	childID := taskIDFromMessages(parentCalls[1].messages, runningTaskIDRe)
	if !ValidCompletionID(childID) {
		t.Fatalf("running task id = %q, want cmpl_ id", childID)
	}
	started := eventsOfType(events, EventAgentStarted)
	if len(started) != 2 {
		t.Fatalf("agent.started count = %d, want 2 (orchestrator + child)", len(started))
	}
	childStarted := started[1]
	if childStarted.Payload["name"] != "researcher" || childStarted.Payload["role"] != "leaf" {
		t.Errorf("child agent.started = %v, want name/role researcher/leaf", childStarted.Payload)
	}
	if childStarted.Payload["parent_id"] != completion.InstanceID {
		t.Errorf("child agent.started parent_id = %v, want %q", childStarted.Payload["parent_id"], completion.InstanceID)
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

	dones := eventsOfType(events, EventAgentTextDone)
	var rootTextDone, childTextDone *Event
	for i := range dones {
		if dones[i].Agent != nil && dones[i].Agent.ParentID != "" {
			childTextDone = &dones[i]
		} else {
			rootTextDone = &dones[i]
		}
	}
	if rootTextDone == nil {
		t.Fatalf("agent.text.done = %+v, want one root text.done", dones)
	}
	if rootTextDone.Payload["text"] != "Sintesi finale del task in background." {
		t.Errorf("root agent.text.done text = %v", rootTextDone.Payload["text"])
	}
	if childTextDone == nil {
		t.Fatalf("agent.text.done = %+v, want the child text.done", dones)
	}
	if childTextDone.Payload["text"] != "BG result" {
		t.Errorf("child agent.text.done text = %v", childTextDone.Payload["text"])
	}

	// completion.done aggregates child usage: 10+30+50+70 prompt, 20+40+60+80
	// completion.
	if completion.Usage.PromptTokens != 160 {
		t.Errorf("aggregated prompt tokens = %d, want 160", completion.Usage.PromptTokens)
	}
	if completion.Usage.CompletionTokens != 200 {
		t.Errorf("aggregated completion tokens = %d, want 200", completion.Usage.CompletionTokens)
	}
	donePayload := firstPayload(events, EventTurnCompleted)
	usage := donePayload["usage"].(map[string]any)
	if usage["input_tokens"] != 160 || usage["output_tokens"] != 200 {
		t.Errorf("turn.completed usage = %v, want 160/200", usage)
	}
	childScopes := provider.ScopesByPurpose("subagent")
	if len(childScopes) != 1 || childScopes[0].ProjectID != "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV" || childScopes[0].APIKeyID != "key_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("background child usage scopes = %+v", childScopes)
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

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 3 {
		t.Fatalf("parent call count = %d, want 3", len(parentCalls))
	}
	childID := taskIDFromMessages(parentCalls[1].messages, runningTaskIDRe)
	if !ValidCompletionID(childID) {
		t.Fatalf("running task id = %q, want cmpl_ id", childID)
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
	events := buf.Events()
	dones := eventsOfType(events, EventAgentDone)
	var childDone, rootDone *Event
	for i := range dones {
		if dones[i].Agent == nil {
			continue
		}
		if dones[i].Agent.ParentID != "" {
			childDone = &dones[i]
		} else {
			rootDone = &dones[i]
		}
	}
	if childDone == nil || childDone.Payload["summary"] != "boom" {
		t.Errorf("agent.done = %+v, want a child summary boom", dones)
	}
	if childDone != nil && childDone.Payload["status"] != "failed" {
		t.Errorf("child agent.done status = %v, want failed", childDone.Payload["status"])
	}
	if rootDone == nil {
		t.Error("missing root agent.done")
	}
	if last := events[len(events)-1]; last.Type != EventTurnCompleted {
		t.Errorf("last event = %q, want turn.completed", last.Type)
	}
	if childDone != nil && rootDone != nil {
		childIndex, rootIndex := -1, -1
		for i, e := range events {
			if e.Type != EventAgentDone || e.Agent == nil {
				continue
			}
			if e.Agent.ParentID != "" {
				childIndex = i
			} else {
				rootIndex = i
			}
		}
		if childIndex > rootIndex {
			t.Errorf("child agent.done at %d after root agent.done at %d", childIndex, rootIndex)
		}
	}
}

// TestRunBackgroundCancelled covers the background cancellation injection: a
// child cancelled without the turn being cancelled injects the cancelled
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
		// task-level cancellation while the turn context stays alive.
		[]providerHandler{
			func(ctx context.Context, call providerCall) (ProviderResponse, error) {
				return ProviderResponse{}, errChildCancelled
			},
		},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}

	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 3 {
		t.Fatalf("parent call count = %d, want 3", len(parentCalls))
	}
	childID := taskIDFromMessages(parentCalls[1].messages, runningTaskIDRe)
	if !ValidCompletionID(childID) {
		t.Fatalf("running task id = %q, want cmpl_ id", childID)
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

func TestProtectedBackgroundNeverAnalyzesProviderResult(t *testing.T) {
	analyzer := &recordingDisplayAnalyzer{failMarker: "MODEL_BG"}
	_, turn := newPrivacyRuntimeTurn(t, analyzer, "cht_1", "cmpl_1")
	description, prompt, output := "MODEL_BG description", "MODEL_BG prompt", "MODEL_BG result alice@example.test"
	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, delegateCall("call_1", description, prompt, "researcher", "", true)),
		respondUsage("started", 10, 20),
		respondUsage("finished", 10, 20),
	}, []providerHandler{respondUsage(output, 10, 20)})
	rt := newTestRuntime(resolver, provider)
	req := testRequest("cht_1", testUser("Find alice@example.test"))
	req.ProjectID, req.CompletionID, req.Anonymize, req.PrivacyTurn = trustProjectA, "cmpl_1", true, turn
	var events EventBuffer
	result, err := rt.ExecuteTurn(context.Background(), req, &events)
	if err != nil || result.Status != StatusSucceeded {
		t.Fatalf("background failed: %v / %s", err, result.Status)
	}
	calls := provider.ParentCalls()
	if len(calls) != 3 || len(provider.ChildCalls()) != 1 || provider.ChildCalls()[0].messages[1].Content != prompt {
		t.Fatal("background prompt changed")
	}
	found := false
	for _, msg := range calls[2].messages {
		if msg.Role == "user" && strings.Contains(msg.Content, description) && strings.Contains(msg.Content, output) {
			found = true
		}
	}
	if !found {
		t.Fatal("background model result changed before parent continuation")
	}
	for _, text := range analyzer.analyzedTexts() {
		if strings.Contains(text, "MODEL_BG") {
			t.Fatal("model-authored background data was analyzed")
		}
	}
}

func TestBackgroundFailureNotificationIsNotProviderProvenance(t *testing.T) {
	notification, err := (&bgScheduler{}).renderOutcome(&childTask{id: "cmpl_1"}, "", errors.New("untrusted runtime error"))
	if err != nil || notification.providerOutput || !strings.Contains(notification.content, "untrusted runtime error") {
		t.Fatal("runtime failure was incorrectly marked as trusted model output")
	}
}
