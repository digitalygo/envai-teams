package orchestrator

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type planStreamProvider struct {
	mu       sync.Mutex
	calls    []providerCall
	handlers map[string][]providerHandler
}

func newPlanStreamProvider(parent, child []providerHandler) *planStreamProvider {
	return &planStreamProvider{handlers: map[string][]providerHandler{
		"parent": append([]providerHandler(nil), parent...),
		"child":  append([]providerHandler(nil), child...),
	}}
}

func (p *planStreamProvider) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	return p.call(ctx, model, messages, tools)
}

func (p *planStreamProvider) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(string) error) (ProviderResponse, error) {
	res, err := p.call(ctx, model, messages, tools)
	if err != nil || onDelta == nil || res.Message.Content == "" {
		return res, err
	}
	if deltaErr := onDelta(res.Message.Content); deltaErr != nil {
		return res, deltaErr
	}
	return res, nil
}

func (p *planStreamProvider) call(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	p.mu.Lock()
	call := providerCall{model: model, messages: cloneMessages(messages), tools: append([]Tool(nil), tools...)}
	if scope, ok := usage.FromContext(ctx); ok {
		call.purpose = scope.Purpose
	}
	p.calls = append(p.calls, call)
	route := "child"
	if isParentCall(call) {
		route = "parent"
	}
	queue := p.handlers[route]
	var handler providerHandler
	if len(queue) > 0 {
		handler = queue[0]
		p.handlers[route] = queue[1:]
	}
	p.mu.Unlock()
	if handler == nil {
		return ProviderResponse{}, errors.New("plan provider: no scripted response")
	}
	return handler(ctx, call)
}

func (p *planStreamProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

func (p *planStreamProvider) Calls() []providerCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]providerCall(nil), p.calls...)
}

func planMember(name string, config map[string]any) Member {
	m := member(name, PermissionSet{"read": true})
	if config != nil {
		m.Agent.Config = config
	}
	return m
}

func planRootTeam(members ...Member) TeamDefinition {
	team := testTeam(PermissionSet{"read": true}, members...)
	return team
}

func newClientInferenceRuntime(team TeamDefinition, projectProvider Provider) *Runtime {
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "project-orch-model",
		RoleSubagent:     "project-sub-model",
	}}
	return NewRuntime(resolver, projectProvider, subagent.Config{SubagentDepth: 1})
}

func TestClientInferencePlanRootUsesDeviceOnly(t *testing.T) {
	t.Parallel()
	team := planRootTeam(planMember("plan-child", map[string]any{PlanModelConfigKey: "device/child-plan"}))
	project := newFakeProvider(nil, nil)
	device := newPlanStreamProvider(
		[]providerHandler{
			respondUsage("", 10, 5, delegateCall("call_1", "Plan work", "Do plan work", "plan-child", "", false)),
			respondUsage("plan synthesis", 10, 5),
		},
		[]providerHandler{
			respondUsage("device child result", 10, 5),
		},
	)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_plan_root", testUser("hello plan"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion status = %q, want succeeded", completion.Status)
	}
	if completion.Model != "device/root-plan" {
		t.Errorf("completion model = %q, want device/root-plan", completion.Model)
	}
	if project.CallCount() != 0 {
		t.Errorf("project provider calls = %d, want 0", project.CallCount())
	}
	if device.CallCount() != 3 {
		t.Errorf("device calls = %d, want 3 (2 parent + 1 child)", device.CallCount())
	}
	calls := device.Calls()
	if len(calls) != 3 {
		t.Fatalf("device calls = %+v", calls)
	}
	if calls[0].model != "device/root-plan" {
		t.Errorf("first device model = %q, want device/root-plan", calls[0].model)
	}
	var childModel string
	for _, c := range calls {
		if !isParentTools(c.tools) {
			childModel = c.model
		}
	}
	if childModel != "device/child-plan" {
		t.Errorf("device child model = %q, want device/child-plan", childModel)
	}
}

func TestClientInferenceMixedProjectAndDeviceChildren(t *testing.T) {
	t.Parallel()
	team := planRootTeam(
		planMember("plan-child", map[string]any{PlanModelConfigKey: "device/child-plan"}),
		member("project-child", PermissionSet{"read": true}),
	)
	project := newFakeProvider(nil, []providerHandler{
		respondUsage("project child result", 10, 5),
	})
	device := newPlanStreamProvider(
		[]providerHandler{
			respondUsage("", 10, 5,
				delegateCall("c1", "Plan", "device work", "plan-child", "", false),
				delegateCall("c2", "Project", "project work", "project-child", "", false),
			),
			respondUsage("mixed synthesis", 10, 5),
		},
		[]providerHandler{
			respondUsage("device child result", 10, 5),
		},
	)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_mixed", testUser("mixed"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion status = %q", completion.Status)
	}
	if device.CallCount() != 3 {
		t.Errorf("device calls = %d, want 3", device.CallCount())
	}
	if project.CallCount() != 1 {
		t.Fatalf("project calls = %d, want 1", project.CallCount())
	}
	projectCalls := project.ChildCalls()
	if len(projectCalls) != 1 {
		t.Fatalf("project child calls = %+v", projectCalls)
	}
	if projectCalls[0].model != "project-sub-model" {
		t.Errorf("project child model = %q, want project-sub-model and not the parent plan model", projectCalls[0].model)
	}
}

func TestClientInferenceOrdinaryTurnDoesNotUseDeviceAfterPlanTurn(t *testing.T) {
	t.Parallel()
	team := planRootTeam(planMember("plan-child", map[string]any{PlanModelConfigKey: "device/child-plan"}))
	project := newFakeProvider([]providerHandler{
		respondUsage("project answer", 10, 5),
	}, nil)
	device := newPlanStreamProvider(
		[]providerHandler{respondUsage("device answer", 10, 5)},
		nil,
	)
	rt := newClientInferenceRuntime(team, project)
	planReq := testRequest("cht_isolated", testUser("plan"))
	planReq.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	if _, err := rt.ExecuteTurn(context.Background(), planReq, &EventBuffer{}); err != nil {
		t.Fatalf("plan ExecuteTurn() error = %v", err)
	}
	if device.CallCount() != 1 || project.CallCount() != 0 {
		t.Fatalf("after plan device=%d project=%d, want 1/0", device.CallCount(), project.CallCount())
	}
	ordinaryReq := testRequest("cht_isolated", testUser("ordinary"))
	if _, err := rt.ExecuteTurn(context.Background(), ordinaryReq, &EventBuffer{}); err != nil {
		t.Fatalf("ordinary ExecuteTurn() error = %v", err)
	}
	if device.CallCount() != 1 {
		t.Errorf("device calls after ordinary = %d, want 1 (no reuse across turns)", device.CallCount())
	}
	if project.CallCount() != 1 {
		t.Errorf("project calls after ordinary = %d, want 1", project.CallCount())
	}
}

func TestClientInferencePlanWithoutChannelFailsClosed(t *testing.T) {
	t.Parallel()
	team := planRootTeam(member("researcher", PermissionSet{"read": true}))
	project := newFakeProvider([]providerHandler{respondUsage("project", 10, 5)}, nil)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_no_channel", testUser("plan"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: nil}
	_, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Fatalf("ExecuteTurn() error = %v, want ErrClientInferenceUnavailable", err)
	}
	if project.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0 (no fallback)", project.CallCount())
	}
}

func TestClientInferenceMalformedSignalFailsClosed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		config map[string]any
	}{
		{"number", map[string]any{PlanModelConfigKey: 42}},
		{"empty", map[string]any{PlanModelConfigKey: "  "}},
		{"bool", map[string]any{PlanModelConfigKey: true}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			team := planRootTeam(planMember("plan-child", tt.config))
			project := newFakeProvider(nil, nil)
			device := newPlanStreamProvider(
				[]providerHandler{
					respondUsage("", 10, 5, delegateCall("call_1", "Plan", "work", "plan-child", "", false)),
					respondUsage("synthesis without child", 10, 5),
				},
				nil,
			)
			rt := newClientInferenceRuntime(team, project)
			req := testRequest("cht_malformed", testUser("malformed"))
			req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
			completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Status != StatusSucceeded {
				t.Fatalf("completion status = %q", completion.Status)
			}
			if device.CallCount() != 2 {
				t.Errorf("device calls = %d, want 2 parent only", device.CallCount())
			}
			if project.CallCount() != 0 {
				t.Errorf("project calls = %d, want 0", project.CallCount())
			}
		})
	}
}

func TestClientInferenceBackgroundPlanChildFailsClosed(t *testing.T) {
	t.Parallel()
	team := planRootTeam(planMember("plan-child", map[string]any{PlanModelConfigKey: "device/child-plan"}))
	project := newFakeProvider(nil, nil)
	device := newPlanStreamProvider(
		[]providerHandler{
			respondUsage("", 10, 5, delegateCall("call_1", "Plan", "work", "plan-child", "", true)),
			respondUsage("synthesis without background child", 10, 5),
		},
		nil,
	)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_background", testUser("background"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion status = %q", completion.Status)
	}
	if device.CallCount() != 2 {
		t.Errorf("device calls = %d, want 2 parent only and no background child call", device.CallCount())
	}
	if project.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0", project.CallCount())
	}
}

func TestClientInferenceOrdinaryTurnWithPlanChildFailsChildOnly(t *testing.T) {
	t.Parallel()
	team := planRootTeam(planMember("plan-child", map[string]any{PlanModelConfigKey: "device/child-plan"}))
	project := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 5, delegateCall("call_1", "Plan", "work", "plan-child", "", false)),
			respondUsage("ordinary synthesis", 10, 5),
		},
		nil,
	)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_ordinary", testUser("ordinary"))
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion status = %q", completion.Status)
	}
	if project.CallCount() != 2 {
		t.Errorf("project calls = %d, want 2 parent only", project.CallCount())
	}
}

func TestClientInferenceNativeFileNeverForwardedToDevice(t *testing.T) {
	t.Parallel()
	team := planRootTeam(member("researcher", PermissionSet{"read": true}))
	project := newFakeProvider(nil, nil)
	device := newPlanStreamProvider([]providerHandler{respondUsage("device", 10, 5)}, nil)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_native", Message{Role: "user", Content: "with file", Attachment: true, Files: []attachments.NativeFile{{InputID: "in", AttachmentID: "att", MIME: "text/plain", Bytes: 10}}})
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	_, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Fatalf("ExecuteTurn() error = %v, want ErrClientInferenceUnavailable", err)
	}
	if device.CallCount() != 0 || project.CallCount() != 0 {
		t.Errorf("device=%d project=%d, want 0/0", device.CallCount(), project.CallCount())
	}
}

func TestClientInferenceTitleAndCompactionDoNotUseProjectProvider(t *testing.T) {
	t.Parallel()
	store := &fakeTitleStore{}
	team := planRootTeam(member("researcher", PermissionSet{"read": true}))
	project := newFakeProvider(nil, nil)
	project.titleHandlers = []providerHandler{respondUsage("project title", 10, 5)}
	device := newPlanStreamProvider([]providerHandler{respondUsage("device answer", 10, 5)}, nil)
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "project-orch-model",
		RoleSubagent:     "project-sub-model",
	}, contextWindow: 100}
	rt := NewRuntime(resolver, project, subagent.Config{SubagentDepth: 1})
	rt.SetChatTitleStore(store)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 100, Threshold: 0.65})
	req := testRequest("cht_aux", testUser("auxiliary"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion status = %q", completion.Status)
	}
	if project.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0 including title and compaction", project.CallCount())
	}
	if device.CallCount() != 1 {
		t.Errorf("device calls = %d, want 1 root only", device.CallCount())
	}
	if got := store.current(); strings.TrimSpace(got) == "" {
		t.Error("stored title is empty, want fallback title")
	}
	if got := store.current(); got != "auxiliary" {
		t.Errorf("stored title = %q, want fallback auxiliary", got)
	}
}

func TestClientInferencePlanProviderErrorNeverFallsBack(t *testing.T) {
	t.Parallel()
	team := planRootTeam(member("researcher", PermissionSet{"read": true}))
	project := newFakeProvider([]providerHandler{respondUsage("project fallback", 10, 5)}, nil)
	device := newPlanStreamProvider([]providerHandler{respondErr(errors.New("device down"))}, nil)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_device_error", testUser("device error"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	_, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err == nil {
		t.Fatal("ExecuteTurn() error = nil, want device error")
	}
	if project.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0", project.CallCount())
	}
	if device.CallCount() != 1 {
		t.Errorf("device calls = %d, want 1", device.CallCount())
	}
}

func TestClientInferenceDeviceCancellation(t *testing.T) {
	t.Parallel()
	team := planRootTeam(member("researcher", PermissionSet{"read": true}))
	project := newFakeProvider(nil, nil)
	release := make(chan struct{})
	device := newPlanStreamProvider([]providerHandler{block(release)}, nil)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_cancel", testUser("cancel"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Completion, 1)
	go func() {
		completion, _ := rt.ExecuteTurn(ctx, req, &EventBuffer{})
		done <- completion
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && device.CallCount() == 0 {
		time.Sleep(2 * time.Millisecond)
	}
	if device.CallCount() == 0 {
		t.Fatal("device was not entered")
	}
	cancel()
	completion := <-done
	if completion.Status != StatusCanceled {
		t.Fatalf("completion status = %q, want canceled", completion.Status)
	}
	if project.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0", project.CallCount())
	}
}

func TestClientInferenceDetachedPlanChildFailsClosed(t *testing.T) {
	t.Parallel()
	team := planRootTeam(planMember("plan-child", map[string]any{PlanModelConfigKey: "device/child-plan"}))
	project := newFakeProvider(nil, nil)
	device := newPlanStreamProvider(
		[]providerHandler{
			respondUsage("", 10, 5, delegateCall("call_1", "Plan", "work", "plan-child", "", true)),
			respondUsage("synthesis without detached child", 10, 5),
		},
		nil,
	)
	rt := newClientInferenceRuntime(team, project)
	starts := 0
	req := testRequest("cht_detached", testUser("detached"))
	req.DetachedTasks = &DetachedHooks{Start: func(context.Context, DetachedTask) (DetachedExecution, error) {
		starts++
		return DetachedExecution{Finish: func(DetachedResult) {}}, nil
	}}
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion status = %q", completion.Status)
	}
	if starts != 0 {
		t.Errorf("detached starts = %d, want 0", starts)
	}
	if device.CallCount() != 2 {
		t.Errorf("device calls = %d, want 2 parent only", device.CallCount())
	}
	if project.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0", project.CallCount())
	}
}

func TestClientInferenceOrchestratorSignalRequiresLiveBinding(t *testing.T) {
	t.Parallel()
	team := planRootTeam(member("researcher", PermissionSet{"read": true}))
	team.Orchestrator.Config = map[string]any{PlanModelConfigKey: "device/root-plan"}
	project := newFakeProvider([]providerHandler{respondUsage("project", 10, 5)}, nil)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_root_signal", testUser("ordinary root signal"))
	_, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Fatalf("ExecuteTurn() error = %v, want ErrClientInferenceUnavailable", err)
	}
	if project.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0", project.CallCount())
	}
	device := newPlanStreamProvider([]providerHandler{respondUsage("device", 10, 5)}, nil)
	planReq := testRequest("cht_root_signal", testUser("plan root signal"))
	planReq.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/root-plan", Provider: device}
	if _, err := rt.ExecuteTurn(context.Background(), planReq, &EventBuffer{}); err != nil {
		t.Fatalf("plan ExecuteTurn() error = %v", err)
	}
	if device.CallCount() != 1 {
		t.Errorf("device calls = %d, want 1", device.CallCount())
	}
}

func TestClientInferenceProjectRootWithRelayDelegatesPlanChild(t *testing.T) {
	t.Parallel()
	team := planRootTeam(
		planMember("plan-child", map[string]any{PlanModelConfigKey: "device/child-plan"}),
		member("project-child", PermissionSet{"read": true}),
	)
	project := newFakeProvider([]providerHandler{
		respondUsage("", 10, 5, delegateCall("c1", "Plan", "device work", "plan-child", "", false)),
		respondUsage("project synthesis", 10, 5),
	}, []providerHandler{
		respondUsage("project child result", 10, 5),
	})
	device := newPlanStreamProvider(nil, []providerHandler{respondUsage("device child result", 10, 5)})
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_project_relay", testUser("project root with relay"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourceProject, Provider: device}
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion status = %q, want succeeded", completion.Status)
	}
	if project.CallCount() != 2 {
		t.Errorf("project calls = %d, want 2 (root only)", project.CallCount())
	}
	if device.CallCount() != 1 {
		t.Errorf("device calls = %d, want 1 (plan child only)", device.CallCount())
	}
	if got := device.Calls(); len(got) != 1 || got[0].model != "device/child-plan" {
		t.Errorf("device calls = %+v, want one call with device/child-plan", got)
	}
	if got := project.Calls(); len(got) != 2 || got[0].model != "project-orch-model" {
		t.Errorf("project calls = %+v, want root with project-orch-model", got)
	}
}

func TestClientInferenceExplicitPlanIgnoresSavedOrchestratorModel(t *testing.T) {
	t.Parallel()
	team := planRootTeam(member("researcher", PermissionSet{"read": true}))
	team.Orchestrator.Config = map[string]any{PlanModelConfigKey: "device/saved-model"}
	project := newFakeProvider(nil, nil)
	device := newPlanStreamProvider([]providerHandler{respondUsage("device", 10, 5)}, nil)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_explicit_plan", testUser("explicit plan"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourcePlan, Model: "device/explicit-model", Provider: device}
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Model != "device/explicit-model" {
		t.Errorf("completion model = %q, want device/explicit-model", completion.Model)
	}
	if device.CallCount() != 1 || project.CallCount() != 0 {
		t.Errorf("device=%d project=%d, want 1/0", device.CallCount(), project.CallCount())
	}
}

func TestClientInferenceProjectOverrideSupersedesOrchestratorMetadata(t *testing.T) {
	t.Parallel()
	team := planRootTeam(member("researcher", PermissionSet{"read": true}))
	team.Orchestrator.Config = map[string]any{PlanModelConfigKey: "device/saved-model"}
	project := newFakeProvider([]providerHandler{respondUsage("project", 10, 5)}, nil)
	device := newPlanStreamProvider([]providerHandler{respondUsage("device", 10, 5)}, nil)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_project_override", testUser("project override"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourceProject, Provider: device}
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Model != "project-orch-model" {
		t.Errorf("completion model = %q, want project-orch-model", completion.Model)
	}
	if project.CallCount() != 1 || device.CallCount() != 0 {
		t.Errorf("project=%d device=%d, want 1/0", project.CallCount(), device.CallCount())
	}
}

func TestClientInferenceProjectWithoutRelayPlanChildFailsClosed(t *testing.T) {
	t.Parallel()
	team := planRootTeam(planMember("plan-child", map[string]any{PlanModelConfigKey: "device/child-plan"}))
	project := newFakeProvider([]providerHandler{
		respondUsage("", 10, 5, delegateCall("call_1", "Plan", "work", "plan-child", "", false)),
		respondUsage("synthesis without child", 10, 5),
	}, nil)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_no_relay", testUser("no relay"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourceProject}
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion status = %q", completion.Status)
	}
	if project.CallCount() != 2 {
		t.Errorf("project calls = %d, want 2 parent only", project.CallCount())
	}
}

func TestClientInferenceProjectRelayNativeHistoryWithPlanChildFailsClosed(t *testing.T) {
	t.Parallel()
	team := planRootTeam(planMember("plan-child", map[string]any{PlanModelConfigKey: "device/child-plan"}))
	project := newFakeProvider(nil, nil)
	device := newPlanStreamProvider(nil, nil)
	rt := newClientInferenceRuntime(team, project)
	req := testRequest("cht_native_relay", Message{Role: "user", Content: "with file", Attachment: true, Files: []attachments.NativeFile{{InputID: "in", AttachmentID: "att", MIME: "text/plain", Bytes: 10}}})
	req.ClientInference = &ClientInference{Source: ClientInferenceSourceProject, Provider: device}
	_, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Fatalf("ExecuteTurn() error = %v, want ErrClientInferenceUnavailable", err)
	}
	if device.CallCount() != 0 || project.CallCount() != 0 {
		t.Errorf("device=%d project=%d, want 0/0", device.CallCount(), project.CallCount())
	}
}
