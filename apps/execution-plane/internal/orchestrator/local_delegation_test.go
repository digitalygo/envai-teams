package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeLocalDelegationCallback struct {
	mu        sync.Mutex
	calls     []LocalDelegationAssignment
	result    LocalDelegationResult
	err       error
	block     chan struct{}
	entered   chan struct{}
	enteredOn sync.Once
}

func (f *fakeLocalDelegationCallback) Assign(ctx context.Context, assignment LocalDelegationAssignment) (LocalDelegationResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, assignment)
	result := f.result
	err := f.err
	block := f.block
	f.mu.Unlock()
	if f.entered != nil {
		f.enteredOn.Do(func() { close(f.entered) })
	}
	if block != nil {
		select {
		case <-ctx.Done():
			return LocalDelegationResult{}, ctx.Err()
		case <-block:
		}
	}
	if result.Status == "" && err == nil {
		result.Status = LocalDelegationCompletedStatus
	}
	return result, err
}

func (f *fakeLocalDelegationCallback) recorded() []LocalDelegationAssignment {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]LocalDelegationAssignment(nil), f.calls...)
}

func localDelegationTestTeam() TeamDefinition {
	localist := member("localist", nil)
	localist.Agent.Config = map[string]any{PlanModelConfigKey: "gpt-local"}
	other := member("otherlocal", nil)
	other.Agent.Config = map[string]any{PlanModelConfigKey: "gpt-other"}
	return testTeam(nil, localist, other, member("researcher", nil))
}

func localDelegationRuntime(provider *fakeProvider) *Runtime {
	resolver := &fakeResolver{team: localDelegationTestTeam(), defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	return newTestRuntime(resolver, provider)
}

func localDelegationRequest(chatID string, callback LocalDelegationCallback, members map[string]string) CompletionRequest {
	req := testRequest(chatID, testUser("delegate please"))
	req.LocalDelegation = &LocalDelegation{Callback: callback, Members: members}
	return req
}

func TestLocalDelegationForegroundReceiptOnly(t *testing.T) {
	t.Parallel()
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", "localist", "", false)),
			respondUsage("final", 5, 7),
		},
		nil,
	)
	callback := &fakeLocalDelegationCallback{}
	rt := localDelegationRuntime(provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), localDelegationRequest("cht_ld1", callback, map[string]string{"localist": "gpt-local"}), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	calls := callback.recorded()
	if len(calls) != 1 {
		t.Fatalf("callback calls = %d, want 1", len(calls))
	}
	if calls[0].Agent != "localist" || calls[0].Model != "gpt-local" || calls[0].Task != "run locally" {
		t.Fatalf("assignment = %+v, want exact localist/gpt-local/run locally", calls[0])
	}
	if got := len(provider.ChildCalls()); got != 0 {
		t.Fatalf("project child provider calls = %d, want 0", got)
	}
	parents := provider.ParentCalls()
	if len(parents) != 2 {
		t.Fatalf("parent calls = %d, want 2", len(parents))
	}
	for _, call := range parents {
		if call.model != "orch-model" {
			t.Fatalf("parent model = %q, want orch-model; local model must never reach the project provider", call.model)
		}
	}
	toolMessages := toolMessages(parents[1])
	if len(toolMessages) != 1 {
		t.Fatalf("tool messages = %+v, want 1", toolMessages)
	}
	if !strings.Contains(toolMessages[0].Content, `state="completed"`) || !strings.Contains(toolMessages[0].Content, LocalDelegationCompletedReceipt) {
		t.Fatalf("tool result = %q, want completed receipt", toolMessages[0].Content)
	}
	if completion.Usage.PromptTokens != 15 || completion.Usage.CompletionTokens != 27 {
		t.Fatalf("usage = %+v, want root-only 15/27", completion.Usage)
	}
	events := buf.Events()
	for _, e := range events {
		for key, value := range e.Payload {
			if text, ok := value.(string); ok && strings.Contains(text, "gpt-local-result") {
				t.Fatalf("event %s payload %s leaked local content", e.Type, key)
			}
		}
	}
	textDone := eventsOfType(events, EventAgentTextDone)
	foundReceipt := false
	for _, e := range textDone {
		if e.Payload["text"] == LocalDelegationCompletedReceipt {
			foundReceipt = true
		}
	}
	if !foundReceipt {
		t.Fatalf("no child agent.text.done receipt in %v", textDone)
	}
	if deltas := eventsOfType(events, EventAgentTextDelta); len(deltas) != 1 {
		t.Fatalf("agent.text.delta count = %d, want only the root final (1)", len(deltas))
	}
}

func TestLocalDelegationDeniedWithoutCallback(t *testing.T) {
	t.Parallel()
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", "localist", "", false)),
			respondUsage("final", 5, 7),
		},
		nil,
	)
	rt := localDelegationRuntime(provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_ld2", testUser("delegate please")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	if got := len(provider.ChildCalls()); got != 0 {
		t.Fatalf("child calls = %d, want 0 (never run a client child on the server)", got)
	}
	parents := provider.ParentCalls()
	if len(parents) != 2 {
		t.Fatalf("parent calls = %d, want 2", len(parents))
	}
	toolMessages := toolMessages(parents[1])
	if len(toolMessages) != 1 || !strings.Contains(toolMessages[0].Content, "client_inference_unavailable") {
		t.Fatalf("tool messages = %+v, want client_inference_unavailable", toolMessages)
	}
}

func TestLocalDelegationDeniedUnlistedOrMismatchedMember(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		agent   string
		members map[string]string
	}{
		{"unlisted", "localist", map[string]string{"otherlocal": "gpt-other"}},
		{"model mismatch", "localist", map[string]string{"localist": "wrong-model"}},
		{"previous handle roster", "otherlocal", map[string]string{"localist": "gpt-local"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := newFakeProvider(
				[]providerHandler{
					respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", tc.agent, "", false)),
					respondUsage("final", 5, 7),
				},
				nil,
			)
			callback := &fakeLocalDelegationCallback{}
			rt := localDelegationRuntime(provider)
			buf := &EventBuffer{}
			if _, err := rt.ExecuteTurn(context.Background(), localDelegationRequest("cht_ld_"+strings.ReplaceAll(tc.name, " ", "_"), callback, tc.members), buf); err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if got := callback.recorded(); len(got) != 0 {
				t.Fatalf("callback calls = %+v, want 0 disclosures", got)
			}
			if got := len(provider.ChildCalls()); got != 0 {
				t.Fatalf("child calls = %d, want 0", got)
			}
			parents := provider.ParentCalls()
			toolMessages := toolMessages(parents[1])
			if len(toolMessages) != 1 || !strings.Contains(toolMessages[0].Content, "client_inference_unavailable") {
				t.Fatalf("tool messages = %+v, want client_inference_unavailable", toolMessages)
			}
		})
	}
}

func TestLocalDelegationBackgroundDenied(t *testing.T) {
	t.Parallel()
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", "localist", "", true)),
			respondUsage("final", 5, 7),
		},
		nil,
	)
	callback := &fakeLocalDelegationCallback{}
	rt := localDelegationRuntime(provider)
	buf := &EventBuffer{}
	if _, err := rt.ExecuteTurn(context.Background(), localDelegationRequest("cht_ld_bg", callback, map[string]string{"localist": "gpt-local"}), buf); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got := callback.recorded(); len(got) != 0 {
		t.Fatalf("callback calls = %+v, want 0 for background delegation", got)
	}
	parents := provider.ParentCalls()
	toolMessages := toolMessages(parents[1])
	if len(toolMessages) != 1 || !strings.Contains(toolMessages[0].Content, "client_inference_unavailable") {
		t.Fatalf("tool messages = %+v, want client_inference_unavailable", toolMessages)
	}
}

func TestLocalDelegationProjectChildUnchanged(t *testing.T) {
	t.Parallel()
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Remote", "search remotely", "researcher", "", false)),
			respondUsage("final", 5, 7),
		},
		[]providerHandler{
			respondUsage("remote result", 30, 40),
		},
	)
	callback := &fakeLocalDelegationCallback{}
	rt := localDelegationRuntime(provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), localDelegationRequest("cht_ld_proj", callback, map[string]string{"localist": "gpt-local"}), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got := callback.recorded(); len(got) != 0 {
		t.Fatalf("callback calls = %+v, want 0 for a project child", got)
	}
	childCalls := provider.ChildCalls()
	if len(childCalls) != 1 || childCalls[0].model != "orch-model" {
		t.Fatalf("child calls = %+v, want one project child call with the cascaded model", childCalls)
	}
	parents := provider.ParentCalls()
	toolMessages := toolMessages(parents[1])
	if len(toolMessages) != 1 || !strings.Contains(toolMessages[0].Content, "remote result") {
		t.Fatalf("tool messages = %+v, want remote result", toolMessages)
	}
	if completion.Usage.PromptTokens != 45 || completion.Usage.CompletionTokens != 67 {
		t.Fatalf("usage = %+v, want 45/67", completion.Usage)
	}
}

func TestLocalDelegationFailedAndErrorReceipts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		callback *fakeLocalDelegationCallback
	}{
		{"status failed", &fakeLocalDelegationCallback{result: LocalDelegationResult{Status: LocalDelegationFailedStatus}}},
		{"callback error", &fakeLocalDelegationCallback{err: errors.New("socket gone")}},
		{"unknown status", &fakeLocalDelegationCallback{result: LocalDelegationResult{Status: "streamed"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := newFakeProvider(
				[]providerHandler{
					respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", "localist", "", false)),
					respondUsage("final", 5, 7),
				},
				nil,
			)
			rt := localDelegationRuntime(provider)
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), localDelegationRequest("cht_ld_fail_"+strings.ReplaceAll(tc.name, " ", "_"), tc.callback, map[string]string{"localist": "gpt-local"}), buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Status != StatusSucceeded {
				t.Fatalf("completion.Status = %q, want succeeded (root continues with a failed receipt)", completion.Status)
			}
			parents := provider.ParentCalls()
			toolMessages := toolMessages(parents[1])
			if len(toolMessages) != 1 || !strings.Contains(toolMessages[0].Content, `state="failed"`) || !strings.Contains(toolMessages[0].Content, LocalDelegationFailedReceipt) {
				t.Fatalf("tool messages = %+v, want failed receipt", toolMessages)
			}
			if strings.Contains(toolMessages[0].Content, "socket gone") {
				t.Fatalf("tool result leaked callback error: %q", toolMessages[0].Content)
			}
			if completion.Usage.PromptTokens != 15 || completion.Usage.CompletionTokens != 27 {
				t.Fatalf("usage = %+v, want root-only 15/27 (no local charges)", completion.Usage)
			}
		})
	}
}

func TestLocalDelegationOversizedTaskNotDisclosed(t *testing.T) {
	t.Parallel()
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Local", strings.Repeat("x", MaxLocalDelegationTaskBytes+1), "localist", "", false)),
			respondUsage("final", 5, 7),
		},
		nil,
	)
	callback := &fakeLocalDelegationCallback{}
	rt := localDelegationRuntime(provider)
	buf := &EventBuffer{}
	if _, err := rt.ExecuteTurn(context.Background(), localDelegationRequest("cht_ld_big", callback, map[string]string{"localist": "gpt-local"}), buf); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got := callback.recorded(); len(got) != 0 {
		t.Fatalf("callback calls = %d, want 0 for oversized task", len(got))
	}
	if got := eventsOfType(buf.Events(), EventAgentDelegated); len(got) != 0 {
		t.Fatalf("agent.delegated events = %d, want 0 before the 60KB task check passes", len(got))
	}
	parents := provider.ParentCalls()
	toolMessages := toolMessages(parents[1])
	if len(toolMessages) != 1 || !strings.Contains(toolMessages[0].Content, LocalDelegationFailedReceipt) {
		t.Fatalf("tool messages = %+v, want failed receipt", toolMessages)
	}
}

func TestLocalDelegationValidationRejectsBadBindings(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		delegation *LocalDelegation
	}{
		{"nil callback", &LocalDelegation{Members: map[string]string{"localist": "gpt-local"}}},
		{"typed nil callback", &LocalDelegation{Callback: (*fakeLocalDelegationCallback)(nil), Members: map[string]string{"localist": "gpt-local"}}},
		{"no members", &LocalDelegation{Callback: &fakeLocalDelegationCallback{}}},
		{"blank model", &LocalDelegation{Callback: &fakeLocalDelegationCallback{}, Members: map[string]string{"localist": " "}}},
		{"bound proof with zero hash", &LocalDelegation{Callback: &fakeLocalDelegationCallback{}, Members: map[string]string{"localist": "gpt-local"}, TurnProofBound: true}},
		{"too many members", &LocalDelegation{Callback: &fakeLocalDelegationCallback{}, Members: map[string]string{"localist": "gpt-local", "a2": "m", "a3": "m", "a4": "m", "a5": "m", "a6": "m", "a7": "m", "a8": "m", "a9": "m", "a10": "m", "a11": "m", "a12": "m", "a13": "m", "a14": "m", "a15": "m", "a16": "m", "a17": "m"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.delegation.Validate(); !errors.Is(err, ErrLocalDelegationUnavailable) {
				t.Fatalf("Validate() error = %v, want ErrLocalDelegationUnavailable", err)
			}
		})
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", "localist", "", false)),
			respondUsage("final", 5, 7),
		},
		nil,
	)
	rt := localDelegationRuntime(provider)
	buf := &EventBuffer{}
	req := localDelegationRequest("cht_ld_bad", &fakeLocalDelegationCallback{}, map[string]string{"localist": "gpt-local"})
	req.ClientInference = &ClientInference{Source: ClientInferenceSourceProject}
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err == nil && completion.Status == StatusSucceeded {
		t.Fatal("mixed client-inference + local-delegation turn succeeded, want coded failure")
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
}

func localDelegationPlanRootTeam(rootModel string) TeamDefinition {
	team := localDelegationTestTeam()
	team.Orchestrator.Config = map[string]any{PlanModelConfigKey: "gpt-plan-root"}
	team.Orchestrator.Model = rootModel
	return team
}

func localDelegationPlanRootProvider() *fakeProvider {
	return newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", "localist", "", false)),
			respondUsage("final", 5, 7),
		},
		nil,
	)
}

func TestLocalDelegationPlanRootExactModelSupersedes(t *testing.T) {
	t.Parallel()
	provider := localDelegationPlanRootProvider()
	resolver := &fakeResolver{team: localDelegationPlanRootTeam(""), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	rt := newTestRuntime(resolver, provider)
	callback := &fakeLocalDelegationCallback{}
	req := localDelegationRequest("cht_ld_plan_exact", callback, map[string]string{"localist": "gpt-local"})
	req.ExactModel = true
	req.RequestedModel = "exact/root"
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	for _, call := range provider.ParentCalls() {
		if call.model != "exact/root" {
			t.Fatalf("parent model = %q, want exact/root superseding the plan root", call.model)
		}
	}
	if got := callback.recorded(); len(got) != 1 {
		t.Fatalf("callback calls = %+v, want 1", got)
	}
	if got := len(provider.ChildCalls()); got != 0 {
		t.Fatalf("project child calls = %d, want 0", got)
	}
}

func TestLocalDelegationPlanRootStrictConfiguredModelSupersedes(t *testing.T) {
	t.Parallel()
	provider := localDelegationPlanRootProvider()
	resolver := &strictModelResolver{fakeResolver: &fakeResolver{team: localDelegationPlanRootTeam("configured/root"), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}, available: map[string]bool{"configured/root": true}}
	rt := newTestRuntime(resolver, provider)
	callback := &fakeLocalDelegationCallback{}
	req := localDelegationRequest("cht_ld_plan_strict", callback, map[string]string{"localist": "gpt-local"})
	req.StrictModel = true
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	for _, call := range provider.ParentCalls() {
		if call.model != "configured/root" {
			t.Fatalf("parent model = %q, want configured/root", call.model)
		}
	}
	if got := callback.recorded(); len(got) != 1 {
		t.Fatalf("callback calls = %+v, want 1", got)
	}
}

func TestLocalDelegationPlanRootWithoutSupersedingModelFailsClosed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(req *CompletionRequest)
		want  error
	}{
		{"strict without configured model", func(req *CompletionRequest) { req.StrictModel = true }, ErrStrictModelUnavailable},
		{"local delegation without model selection", func(req *CompletionRequest) {}, ErrClientInferenceUnavailable},
		{"ordinary exact model without delegation", func(req *CompletionRequest) {
			req.ExactModel = true
			req.RequestedModel = "exact/root"
			req.LocalDelegation = nil
		}, ErrClientInferenceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := localDelegationPlanRootProvider()
			resolver := &strictModelResolver{fakeResolver: &fakeResolver{team: localDelegationPlanRootTeam(""), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}}
			rt := newTestRuntime(resolver, provider)
			callback := &fakeLocalDelegationCallback{}
			req := localDelegationRequest("cht_ld_plan_fail_"+strings.ReplaceAll(tc.name, " ", "_"), callback, map[string]string{"localist": "gpt-local"})
			tc.setup(&req)
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), req, buf)
			if !errors.Is(err, tc.want) {
				t.Fatalf("ExecuteTurn() error = %v, want %v", err, tc.want)
			}
			if completion.Status == StatusSucceeded {
				t.Fatal("plan root turn succeeded without a superseding project model")
			}
			if got := provider.CallCount(); got != 0 {
				t.Fatalf("provider calls = %d, want 0", got)
			}
			if got := callback.recorded(); len(got) != 0 {
				t.Fatalf("callback calls = %+v, want 0 disclosures", got)
			}
		})
	}
}

func TestLocalDelegationCancelledWhileAssigned(t *testing.T) {
	t.Parallel()
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", "localist", "", false)),
		},
		nil,
	)
	callback := &fakeLocalDelegationCallback{block: make(chan struct{}), entered: make(chan struct{})}
	rt := localDelegationRuntime(provider)
	buf := &EventBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := rt.ExecuteTurn(ctx, localDelegationRequest("cht_ld_cancel", callback, map[string]string{"localist": "gpt-local"}), buf)
		done <- err
	}()
	select {
	case <-callback.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("callback was not entered")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn did not finish after cancellation")
	}
	events := buf.Events()
	terminal := eventsOfType(events, EventTurnCancelled)
	if len(terminal) != 1 {
		t.Fatalf("turn.cancelled count = %d, want 1; events=%v", len(terminal), events)
	}
}

func driftLocalist(team *TeamDefinition, mutate func(agent *AgentDefinition)) {
	for i := range team.Members {
		if team.Members[i].Agent.Name == "localist" {
			mutate(&team.Members[i].Agent)
		}
	}
}

func TestLocalDelegationDispatchRejectsRosterDrift(t *testing.T) {
	t.Parallel()
	admittedTeam := localDelegationTestTeam()
	admittedMember, ok := admittedTeam.MemberByType("localist")
	if !ok {
		t.Fatal("admitted team has no localist member")
	}
	pin, pinOK := NewLocalDelegationMemberPin(admittedMember)
	if !pinOK {
		t.Fatal("admitted localist member does not produce a pin")
	}
	toProject := func(agent *AgentDefinition) {
		agent.Config = nil
		agent.Model = "project-model"
	}
	cases := []struct {
		name           string
		mutate         func(agent *AgentDefinition)
		flipAtDispatch bool
		teamMutate     func(team *TeamDefinition)
	}{
		{"source drift to project at dispatch", toProject, true, nil},
		{"source drift to project before turn", toProject, false, nil},
		{"identity drift at dispatch", func(agent *AgentDefinition) { agent.ID = "agt_impostor" }, true, nil},
		{"model drift at dispatch", func(agent *AgentDefinition) { agent.Config = map[string]any{PlanModelConfigKey: "gpt-other"} }, true, nil},
		{"project model drift at dispatch", func(agent *AgentDefinition) { agent.Model = "changed-project-model" }, true, nil},
		{"mode drift at dispatch", func(agent *AgentDefinition) { agent.Mode = ModePrimary }, true, nil},
		{"team drift at dispatch", nil, true, func(team *TeamDefinition) { team.ID = "team_other" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			drifted := localDelegationTestTeam()
			if tc.mutate != nil {
				driftLocalist(&drifted, tc.mutate)
			}
			if tc.teamMutate != nil {
				tc.teamMutate(&drifted)
			}
			resolver := &fakeResolver{team: localDelegationTestTeam(), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
			if !tc.flipAtDispatch {
				resolver.team = drifted
			}
			delegate := respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", "localist", "", false))
			first := delegate
			if tc.flipAtDispatch {
				first = func(ctx context.Context, call providerCall) (ProviderResponse, error) {
					resolver.team = drifted
					return delegate(ctx, call)
				}
			}
			provider := newFakeProvider([]providerHandler{first, respondUsage("final", 5, 7)}, nil)
			rt := newTestRuntime(resolver, provider)
			callback := &fakeLocalDelegationCallback{}
			req := localDelegationRequest("cht_ld_drift_"+strings.ReplaceAll(tc.name, " ", "_"), callback, map[string]string{"localist": "gpt-local"})
			req.LocalDelegation.Pins = map[string]LocalDelegationMemberPin{"localist": pin}
			req.LocalDelegation.TeamID = admittedTeam.ID
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), req, buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Status != StatusSucceeded {
				t.Fatalf("completion.Status = %q, want succeeded with a rejected delegation", completion.Status)
			}
			if got := callback.recorded(); len(got) != 0 {
				t.Fatalf("callback calls = %+v, want 0 disclosures after roster drift", got)
			}
			if got := len(provider.ChildCalls()); got != 0 {
				t.Fatalf("child provider calls = %d, want 0 alternate-source calls after roster drift", got)
			}
			if got := eventsOfType(buf.Events(), EventAgentDelegated); len(got) != 0 {
				t.Fatalf("agent.delegated events = %d, want 0 after roster drift", len(got))
			}
			parents := provider.ParentCalls()
			toolMessages := toolMessages(parents[1])
			if len(toolMessages) != 1 || !strings.Contains(toolMessages[0].Content, "client_inference_unavailable") {
				t.Fatalf("tool messages = %+v, want client_inference_unavailable", toolMessages)
			}
		})
	}
}

func TestLocalDelegationBackgroundDeclaredMemberRejectedAfterSourceDrift(t *testing.T) {
	t.Parallel()
	admittedMember, ok := localDelegationTestTeam().MemberByType("localist")
	if !ok {
		t.Fatal("admitted team has no localist member")
	}
	pin, pinOK := NewLocalDelegationMemberPin(admittedMember)
	if !pinOK {
		t.Fatal("admitted localist member does not produce a pin")
	}
	drifted := localDelegationTestTeam()
	driftLocalist(&drifted, func(agent *AgentDefinition) {
		agent.Config = nil
		agent.Model = "project-model"
	})
	resolver := &fakeResolver{team: drifted, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, delegateCall("call_1", "Local", "run locally", "localist", "", true)),
		respondUsage("final", 5, 7),
	}, nil)
	rt := newTestRuntime(resolver, provider)
	callback := &fakeLocalDelegationCallback{}
	req := localDelegationRequest("cht_ld_bg_drift", callback, map[string]string{"localist": "gpt-local"})
	req.LocalDelegation.Pins = map[string]LocalDelegationMemberPin{"localist": pin}
	buf := &EventBuffer{}
	if _, err := rt.ExecuteTurn(context.Background(), req, buf); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got := callback.recorded(); len(got) != 0 {
		t.Fatalf("callback calls = %+v, want 0 for a drifted background delegation", got)
	}
	if got := len(provider.ChildCalls()); got != 0 {
		t.Fatalf("child provider calls = %d, want 0 alternate-source background calls", got)
	}
	parents := provider.ParentCalls()
	toolMessages := toolMessages(parents[1])
	if len(toolMessages) != 1 || !strings.Contains(toolMessages[0].Content, "client_inference_unavailable") {
		t.Fatalf("tool messages = %+v, want client_inference_unavailable", toolMessages)
	}
}

func TestLocalDelegationBackgroundProjectChildDenied(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		detached bool
	}{
		{"legacy background queue", false},
		{"detached tasks", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			drifted := localDelegationTestTeam()
			members := make([]Member, 0, len(drifted.Members))
			for _, member := range drifted.Members {
				if member.Agent.Name != "researcher" {
					members = append(members, member)
				}
			}
			drifted.Members = members
			resolver := &fakeResolver{team: localDelegationTestTeam(), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
			delegate := respondUsage("", 10, 20, delegateCall("call_1", "Remote", "search remotely", "researcher", "", true))
			first := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
				resolver.team = drifted
				return delegate(ctx, call)
			}
			provider := newFakeProvider(
				[]providerHandler{first, respondUsage("final", 5, 7)},
				[]providerHandler{respondUsage("remote result", 30, 40)},
			)
			rt := localDelegationRuntime(provider)
			rt.resolver = resolver
			var detachedStarts int
			var detachedMu sync.Mutex
			req := localDelegationRequest("cht_ld_bg_project_"+strings.ReplaceAll(tc.name, " ", "_"), &fakeLocalDelegationCallback{}, map[string]string{"localist": "gpt-local"})
			if tc.detached {
				req.DetachedTasks = &DetachedHooks{Start: func(context.Context, DetachedTask) (DetachedExecution, error) {
					detachedMu.Lock()
					detachedStarts++
					detachedMu.Unlock()
					return DetachedExecution{Context: context.Background(), Sink: &EventBuffer{}}, nil
				}}
			}
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), req, buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Status != StatusSucceeded {
				t.Fatalf("completion.Status = %q, want succeeded with a rejected background delegation", completion.Status)
			}
			if got := len(provider.ChildCalls()); got != 0 {
				t.Fatalf("child provider calls = %d, want 0 for background delegation in a local delegation turn", got)
			}
			if got := eventsOfType(buf.Events(), EventAgentDelegated); len(got) != 0 {
				t.Fatalf("agent.delegated events = %d, want 0 before any background dispatch", len(got))
			}
			detachedMu.Lock()
			starts := detachedStarts
			detachedMu.Unlock()
			if starts != 0 {
				t.Fatalf("detached starts = %d, want 0 for background delegation in a local delegation turn", starts)
			}
			if completion.Usage.PromptTokens != 15 || completion.Usage.CompletionTokens != 27 {
				t.Fatalf("usage = %+v, want root-only 15/27", completion.Usage)
			}
			parents := provider.ParentCalls()
			toolMessages := toolMessages(parents[1])
			if len(toolMessages) != 1 || !strings.Contains(toolMessages[0].Content, "client_inference_unavailable") {
				t.Fatalf("tool messages = %+v, want client_inference_unavailable", toolMessages)
			}
		})
	}
}

func TestBoundTurnTaskIDWakeDenied(t *testing.T) {
	t.Parallel()
	setup := func(bound bool) (*Runtime, *turnState, *childTask) {
		team := localDelegationTestTeam()
		resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
		rt := newTestRuntime(resolver, newFakeProvider(nil, nil))
		buf := &EventBuffer{}
		st := &turnState{rt: rt, ctx: context.Background(), req: testRequest("cht_wake_bound"), team: team, sink: buf}
		if bound {
			st.req.LocalDelegation = &LocalDelegation{Callback: &fakeLocalDelegationCallback{}, Members: map[string]string{"localist": "gpt-local"}}
			st.req.LocalOperation = &LocalOperation{Tool: "delegate_task", Arguments: json.RawMessage(`{"prompt":"p","subagent_type":"researcher"}`)}
		}
		parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID(), StartedAt: time.Now()}
		st.lifecycle = newTurnLifecycle(st.ctx, buf, parent)
		child := &childTask{id: NewCompletionID(), st: st}
		rt.mu.Lock()
		rt.children[child.id] = child
		rt.mu.Unlock()
		return rt, st, child
	}

	rt, st, child := setup(true)
	results, err := rt.executeParentTools(st, []ToolCall{delegateCall("call_1", "Wake", "more context", "researcher", child.id, false)})
	if err != nil {
		t.Fatalf("executeParentTools() error = %v", err)
	}
	if len(results) != 1 || !results[0].isError || !strings.Contains(results[0].content, "client_inference_unavailable") {
		t.Fatalf("results = %+v, want one client_inference_unavailable error", results)
	}
	if got := child.drainUpdates(); len(got) != 0 {
		t.Fatalf("wake updates = %+v, want none delivered in a bound turn", got)
	}

	rt, st, child = setup(false)
	results, err = rt.executeParentTools(st, []ToolCall{delegateCall("call_1", "Wake", "more context", "researcher", child.id, false)})
	if err != nil {
		t.Fatalf("executeParentTools() error = %v", err)
	}
	if len(results) != 1 || results[0].isError || results[0].content != BackgroundTaskUpdated() {
		t.Fatalf("results = %+v, want the ordinary background update ack", results)
	}
	if got := child.drainUpdates(); len(got) != 1 || got[0] != "more context" {
		t.Fatalf("wake updates = %+v, want the ordinary update delivered", got)
	}
}
