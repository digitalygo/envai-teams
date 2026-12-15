package orchestrator

import (
	"context"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type displayProvenanceStreamingProvider struct {
	inner *fakeProvider
}

func (p displayProvenanceStreamingProvider) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	return p.inner.Chat(ctx, model, messages, tools)
}

func (p displayProvenanceStreamingProvider) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(string) error) (ProviderResponse, error) {
	res, err := p.inner.Chat(ctx, model, messages, tools)
	if err != nil {
		return res, err
	}
	if onDelta != nil && res.Message.Content != "" && len(res.Message.ToolCalls) == 0 {
		if deltaErr := onDelta(res.Message.Content); deltaErr != nil {
			return res, deltaErr
		}
	}
	return res, nil
}

func displayProvenanceRequest(turn *pii.Turn) CompletionRequest {
	request := testRequest("cht_1", testUser("hello"))
	request.ProjectID = trustProjectA
	request.CompletionID = "cmpl_1"
	request.PrivacyTurn = turn
	return request
}

func assertDisplayMarks(t *testing.T, events []Event, child bool, want bool) {
	t.Helper()
	deltas := 0
	dones := 0
	for _, event := range events {
		isChild := event.Agent != nil && event.Agent.ParentID != ""
		if isChild != child {
			continue
		}
		switch event.Type {
		case EventAgentTextDelta:
			deltas++
			if event.displayTextProvenance != want {
				t.Errorf("child=%v delta provenance = %v, want %v (payload %v)", child, event.displayTextProvenance, want, event.Payload)
			}
		case EventAgentTextDone:
			dones++
			if event.displayTextProvenance != want {
				t.Errorf("child=%v done provenance = %v, want %v (payload %v)", child, event.displayTextProvenance, want, event.Payload)
			}
		}
	}
	if deltas == 0 {
		t.Errorf("child=%v: no text delta events", child)
	}
	if dones == 0 {
		t.Errorf("child=%v: no text done events", child)
	}
}

func TestDisplayProvenanceForegroundChildMarked(t *testing.T) {
	t.Parallel()
	turn := newTrustTurn(t, trustProjectA)
	fake := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, delegateCall("call_1", "task", "do work", "researcher", "", false)),
		respondUsage("parent final text", 10, 20),
	}, []providerHandler{respondUsage("child result text", 10, 20)})
	resolver := &fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	runtime := newTestRuntime(resolver, fake)
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), displayProvenanceRequest(turn), &events)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	assertDisplayMarks(t, events.Events(), true, true)
	assertDisplayMarks(t, events.Events(), false, true)
}

func TestDisplayProvenanceBackgroundChildUnmarked(t *testing.T) {
	t.Parallel()
	turn := newTrustTurn(t, trustProjectA)
	fake := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, delegateCall("call_1", "task", "do work", "researcher", "", true)),
		respondUsage("waiting text", 10, 20),
		respondUsage("parent final text", 10, 20),
	}, []providerHandler{respondUsage("child result text", 10, 20)})
	resolver := &fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	runtime := newTestRuntime(resolver, fake)
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), displayProvenanceRequest(turn), &events)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	assertDisplayMarks(t, events.Events(), true, false)
	assertDisplayMarks(t, events.Events(), false, true)
}

func TestDisplayProvenanceDetachedChildUnmarked(t *testing.T) {
	t.Parallel()
	turn := newTrustTurn(t, trustProjectA)
	fake := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, delegateCall("call_1", "task", "do work", "researcher", "", true)),
		respondUsage("waiting text", 10, 20),
	}, []providerHandler{respondUsage("child result text", 10, 20)})
	resolver := &fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	runtime := newTestRuntime(resolver, fake)
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	childEvents := &EventBuffer{}
	completed := make(chan DetachedResult, 1)
	request := displayProvenanceRequest(turn)
	request.DetachedTasks = &DetachedHooks{Start: func(_ context.Context, _ DetachedTask) (DetachedExecution, error) {
		return DetachedExecution{Sink: childEvents, Finish: func(result DetachedResult) { completed <- result }}, nil
	}}
	var parentEvents EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &parentEvents)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	select {
	case result := <-completed:
		if result.Completion.Status != StatusSucceeded {
			t.Fatalf("detached result=%+v", result)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("detached child never finished")
	}
	assertDisplayMarks(t, childEvents.Events(), true, false)
	assertDisplayMarks(t, parentEvents.Events(), false, true)
}

func TestDisplayProvenanceDeniedAndMismatchUnmarked(t *testing.T) {
	t.Run("unconfigured", func(t *testing.T) {
		t.Parallel()
		turn := newTrustTurn(t, trustProjectA)
		fake := newFakeProvider([]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "task", "do work", "researcher", "", false)),
			respondUsage("parent final text", 10, 20),
		}, []providerHandler{respondUsage("child result text", 10, 20)})
		resolver := &fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
		runtime := newTestRuntime(resolver, fake)
		var events EventBuffer
		completion, err := runtime.ExecuteTurn(context.Background(), displayProvenanceRequest(turn), &events)
		if err != nil || completion.Status != StatusSucceeded {
			t.Fatalf("completion=%+v error=%v", completion, err)
		}
		assertDisplayMarks(t, events.Events(), true, false)
		assertDisplayMarks(t, events.Events(), false, false)
	})
	t.Run("turn scope mismatch", func(t *testing.T) {
		t.Parallel()
		turn := newTrustTurn(t, trustProjectB)
		fake := newFakeProvider([]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "task", "do work", "researcher", "", false)),
			respondUsage("parent final text", 10, 20),
		}, []providerHandler{respondUsage("child result text", 10, 20)})
		resolver := &fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
		runtime := newTestRuntime(resolver, fake)
		if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
			t.Fatal(err)
		}
		var events EventBuffer
		completion, err := runtime.ExecuteTurn(context.Background(), displayProvenanceRequest(turn), &events)
		if err != nil || completion.Status != StatusSucceeded {
			t.Fatalf("completion=%+v error=%v", completion, err)
		}
		assertDisplayMarks(t, events.Events(), true, false)
		assertDisplayMarks(t, events.Events(), false, false)
	})
}

func TestDisplayProvenanceStreamingForegroundMarkedBackgroundUnmarked(t *testing.T) {
	t.Run("foreground", func(t *testing.T) {
		t.Parallel()
		turn := newTrustTurn(t, trustProjectA)
		fake := newFakeProvider([]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "task", "do work", "researcher", "", false)),
			respondUsage("parent final text", 10, 20),
		}, []providerHandler{respondUsage("child result text", 10, 20)})
		resolver := &fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
		runtime := newTestRuntime(resolver, displayProvenanceStreamingProvider{inner: fake})
		if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
			t.Fatal(err)
		}
		var events EventBuffer
		completion, err := runtime.ExecuteTurn(context.Background(), displayProvenanceRequest(turn), &events)
		if err != nil || completion.Status != StatusSucceeded {
			t.Fatalf("completion=%+v error=%v", completion, err)
		}
		assertDisplayMarks(t, events.Events(), true, true)
		assertDisplayMarks(t, events.Events(), false, true)
	})
	t.Run("background", func(t *testing.T) {
		t.Parallel()
		turn := newTrustTurn(t, trustProjectA)
		fake := newFakeProvider([]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "task", "do work", "researcher", "", true)),
			respondUsage("waiting text", 10, 20),
			respondUsage("parent final text", 10, 20),
		}, []providerHandler{respondUsage("child result text", 10, 20)})
		resolver := &fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
		runtime := newTestRuntime(resolver, displayProvenanceStreamingProvider{inner: fake})
		if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
			t.Fatal(err)
		}
		var events EventBuffer
		completion, err := runtime.ExecuteTurn(context.Background(), displayProvenanceRequest(turn), &events)
		if err != nil || completion.Status != StatusSucceeded {
			t.Fatalf("completion=%+v error=%v", completion, err)
		}
		assertDisplayMarks(t, events.Events(), true, false)
		assertDisplayMarks(t, events.Events(), false, true)
	})
}
