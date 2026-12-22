package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type projectSkillsTestResolver struct {
	*fakeResolver
	mu      sync.RWMutex
	skills  map[string][]fakesystem.ProjectSkill
	calls   map[string]int
	loadErr error
}

func (r *projectSkillsTestResolver) ProjectSkills(_ context.Context, projectID string) ([]fakesystem.ProjectSkill, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls[projectID]++
	if r.loadErr != nil {
		return nil, r.loadErr
	}
	stored := r.skills[projectID]
	out := make([]fakesystem.ProjectSkill, len(stored))
	for i, skill := range stored {
		out[i] = skill
		out[i].Content = append([]byte(nil), skill.Content...)
	}
	return out, nil
}

func (r *projectSkillsTestResolver) setSkills(projectID string, skills ...fakesystem.ProjectSkill) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(skills) == 0 {
		delete(r.skills, projectID)
		return
	}
	stored := make([]fakesystem.ProjectSkill, len(skills))
	for i, skill := range skills {
		stored[i] = skill
		stored[i].Content = append([]byte(nil), skill.Content...)
	}
	r.skills[projectID] = stored
}

func (r *projectSkillsTestResolver) callCount(projectID string) int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.calls[projectID]
}

type projectSkillObservation struct {
	project   string
	workspace string
	host      string
	listing   string
}

type projectSkillsProbeProvider struct {
	mu                 sync.Mutex
	parentCalls        map[string]int
	childCalls         map[string]int
	observations       map[string]projectSkillObservation
	parentObservations map[string]string
	onParentCall       func(chatID string, call int)
}

func newProjectSkillsProbeProvider() *projectSkillsProbeProvider {
	return &projectSkillsProbeProvider{
		parentCalls:        make(map[string]int),
		childCalls:         make(map[string]int),
		observations:       make(map[string]projectSkillObservation),
		parentObservations: make(map[string]string),
	}
}

func (p *projectSkillsProbeProvider) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	scope, ok := usage.FromContext(ctx)
	if !ok {
		return ProviderResponse{}, errors.New("missing usage scope")
	}
	response := func(message AssistantMessage) (ProviderResponse, error) {
		return ProviderResponse{Message: message, Model: model, PromptTokens: 1, CompletionTokens: 1}, nil
	}
	switch scope.Purpose {
	case "orchestrator":
		p.mu.Lock()
		p.parentCalls[scope.ChatID]++
		call := p.parentCalls[scope.ChatID]
		callback := p.onParentCall
		p.mu.Unlock()
		if callback != nil {
			callback(scope.ChatID, call)
		}
		if call == 1 {
			return response(AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{delegateCall("delegate", "Read skills", "Read the shared skill", "researcher", "", false)}})
		}
		var builder strings.Builder
		for _, message := range toolMessages(providerCall{messages: messages}) {
			builder.WriteString(message.Content)
		}
		p.mu.Lock()
		p.parentObservations[scope.ChatID] = builder.String()
		p.mu.Unlock()
		return response(AssistantMessage{Role: "assistant", Content: "parent finished"})
	case "subagent":
		p.mu.Lock()
		p.childCalls[scope.ChatID]++
		call := p.childCalls[scope.ChatID]
		p.mu.Unlock()
		if call == 1 {
			available := make(map[string]bool, len(tools))
			for _, tool := range tools {
				available[tool.Name] = true
			}
			for _, required := range []string{"skill_read", "read"} {
				if !available[required] {
					return ProviderResponse{}, fmt.Errorf("child tools missing %s", required)
				}
			}
			if available["skill_list"] || available["skill_write"] {
				return ProviderResponse{}, fmt.Errorf("retired skill tool was advertised")
			}
			return response(AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{
				{ID: "project-skill", Name: "skill_read", Arguments: `{"title":"shared"}`},
				{ID: "workspace-skill", Name: "read", Arguments: `{"path":"/skills/workspace-only"}`},
				{ID: "host-skill", Name: "read", Arguments: `{"path":"/skills/host-only"}`},
			}})
		}
		results := make(map[string]string)
		for _, message := range toolMessages(providerCall{messages: messages}) {
			results[message.ToolCallID] = message.Content
		}
		observation := projectSkillObservation{
			project:   results["project-skill"],
			workspace: results["workspace-skill"],
			host:      results["host-skill"],
			listing:   firstSystem(providerCall{messages: messages}),
		}
		p.mu.Lock()
		p.observations[scope.ChatID] = observation
		p.mu.Unlock()
		return response(AssistantMessage{Role: "assistant", Content: observation.project + "|" + observation.workspace + "|" + observation.host})
	default:
		return ProviderResponse{}, fmt.Errorf("unexpected provider purpose %q", scope.Purpose)
	}
}

func (p *projectSkillsProbeProvider) observation(chatID string) projectSkillObservation {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.observations[chatID]
}

func (p *projectSkillsProbeProvider) parentObservation(chatID string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.parentObservations[chatID]
}

func newProjectSkillsRuntime(resolver *projectSkillsTestResolver, provider Provider) *Runtime {
	team := testTeam(PermissionSet{"read": true, "list": true}, member("researcher", PermissionSet{"read": true, "list": true}))
	resolver.team = team
	resolver.defaults = map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}
	return NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
}

func newProjectSkillsTestResolver() *projectSkillsTestResolver {
	return &projectSkillsTestResolver{
		fakeResolver: &fakeResolver{},
		skills:       make(map[string][]fakesystem.ProjectSkill),
		calls:        make(map[string]int),
	}
}

func runProjectSkillsTurn(t *testing.T, runtime *Runtime, projectID, workspaceID, chatID string, filesystem fakesystem.Filesystem) {
	t.Helper()
	request := testRequest(chatID, testUser("Read the shared skill"))
	request.ProjectID = projectID
	request.WorkspaceID = workspaceID
	request.Filesystem = filesystem
	completion, err := runtime.ExecuteTurn(context.Background(), request, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn(%s/%s) error = %v", projectID, workspaceID, err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("ExecuteTurn(%s/%s) status = %q", projectID, workspaceID, completion.Status)
	}
}

func TestRuntimeProjectSkillsShareTurnAndIsolateProjectsAndWorkspaces(t *testing.T) {
	resolver := newProjectSkillsTestResolver()
	resolver.setSkills("prj_alpha", fakesystem.ProjectSkill{Name: "shared", Content: []byte("project alpha")})
	resolver.setSkills("prj_beta", fakesystem.ProjectSkill{Name: "shared", Content: []byte("project beta")})
	provider := newProjectSkillsProbeProvider()
	runtime := newProjectSkillsRuntime(resolver, provider)

	workspaceAlphaOne := fakesystem.NewMemory("wsp_alpha_one")
	if err := workspaceAlphaOne.Preseed(map[string][]byte{
		"/skills/shared":         []byte("workspace collision"),
		"/skills/workspace-only": []byte("alpha workspace one"),
		"/skills/host-only":      []byte("alpha host-only data"),
	}); err != nil {
		t.Fatal(err)
	}
	workspaceAlphaTwo := fakesystem.NewMemory("wsp_alpha_two")
	if err := workspaceAlphaTwo.Preseed(map[string][]byte{
		"/skills/workspace-only": []byte("alpha workspace two"),
		"/skills/host-only":      []byte("alpha host-only data two"),
	}); err != nil {
		t.Fatal(err)
	}
	workspaceBeta := fakesystem.NewMemory("wsp_beta")
	if err := workspaceBeta.Preseed(map[string][]byte{"/skills/workspace-only": []byte("beta workspace")}); err != nil {
		t.Fatal(err)
	}

	requests := []struct {
		projectID   string
		workspaceID string
		chatID      string
		filesystem  fakesystem.Filesystem
	}{
		{"prj_alpha", "wsp_alpha_one", "cht_alpha_one", workspaceAlphaOne},
		{"prj_alpha", "wsp_alpha_two", "cht_alpha_two", workspaceAlphaTwo},
		{"prj_beta", "wsp_beta", "cht_beta", workspaceBeta},
	}
	var wait sync.WaitGroup
	failures := make(chan error, len(requests))
	for _, request := range requests {
		request := request
		wait.Add(1)
		go func() {
			defer wait.Done()
			req := testRequest(request.chatID, testUser("Read"))
			req.ProjectID = request.projectID
			req.WorkspaceID = request.workspaceID
			req.Filesystem = request.filesystem
			completion, err := runtime.ExecuteTurn(context.Background(), req, &EventBuffer{})
			if err != nil {
				failures <- err
				return
			}
			if completion.Status != StatusSucceeded {
				failures <- fmt.Errorf("turn %s status = %q", request.chatID, completion.Status)
			}
		}()
	}
	wait.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}

	checks := []struct {
		chatID       string
		projectSkill string
		workspace    string
		host         string
	}{
		{"cht_alpha_one", "project alpha", "alpha workspace one", "alpha host-only data"},
		{"cht_alpha_two", "project alpha", "alpha workspace two", "alpha host-only data two"},
		{"cht_beta", "project beta", "beta workspace", "read_file: /skills/host-only: No such file or directory"},
	}
	for _, check := range checks {
		observation := provider.observation(check.chatID)
		if observation.project != check.projectSkill {
			t.Errorf("%s project skill = %q, want %q", check.chatID, observation.project, check.projectSkill)
		}
		if observation.workspace != check.workspace {
			t.Errorf("%s workspace skill = %q, want %q", check.chatID, observation.workspace, check.workspace)
		}
		if observation.host != check.host {
			t.Errorf("%s host skill = %q, want %q", check.chatID, observation.host, check.host)
		}
		if strings.Count(observation.listing, `"title":"shared"`) != 1 {
			t.Errorf("%s project listing = %q, want one project entry", check.chatID, observation.listing)
		}
		if strings.Contains(observation.listing, "workspace collision") {
			t.Errorf("%s listing leaked workspace collision content", check.chatID)
		}
		if parent := provider.parentObservation(check.chatID); !strings.Contains(parent, check.projectSkill) {
			t.Errorf("%s parent did not receive child result containing its project skill: %q", check.chatID, parent)
		}
	}
	if resolver.callCount("prj_alpha") != 2 || resolver.callCount("prj_beta") != 1 {
		t.Errorf("project skill resolver calls = alpha:%d beta:%d", resolver.callCount("prj_alpha"), resolver.callCount("prj_beta"))
	}
}

func TestRuntimeProjectSkillSnapshotsRefreshOnNextTurn(t *testing.T) {
	resolver := newProjectSkillsTestResolver()
	resolver.setSkills("prj_alpha", fakesystem.ProjectSkill{Name: "shared", Description: "version one metadata", Content: []byte("project version one")})
	provider := newProjectSkillsProbeProvider()
	provider.onParentCall = func(chatID string, call int) {
		if call != 1 {
			return
		}
		switch chatID {
		case "cht_snapshot_one":
			resolver.setSkills("prj_alpha", fakesystem.ProjectSkill{Name: "shared", Description: "version two metadata", Content: []byte("project version two")})
		case "cht_snapshot_two":
			resolver.setSkills("prj_alpha")
		}
	}
	runtime := newProjectSkillsRuntime(resolver, provider)
	workspace := fakesystem.NewMemory("wsp_alpha")
	if err := workspace.Preseed(map[string][]byte{"/skills/shared": []byte("workspace fallback")}); err != nil {
		t.Fatal(err)
	}

	runProjectSkillsTurn(t, runtime, "prj_alpha", "wsp_alpha", "cht_snapshot_one", workspace)
	runProjectSkillsTurn(t, runtime, "prj_alpha", "wsp_alpha", "cht_snapshot_two", workspace)
	runProjectSkillsTurn(t, runtime, "prj_alpha", "wsp_alpha", "cht_snapshot_three", workspace)

	for chatID, want := range map[string]string{
		"cht_snapshot_one":   "project version one",
		"cht_snapshot_two":   "project version two",
		"cht_snapshot_three": "workspace fallback",
	} {
		if got := provider.observation(chatID).project; got != want {
			t.Errorf("%s skill = %q, want %q", chatID, got, want)
		}
	}
	for chatID, want := range map[string]string{
		"cht_snapshot_one":   "version one metadata",
		"cht_snapshot_two":   "version two metadata",
		"cht_snapshot_three": "Workspace procedure.",
	} {
		if got := provider.observation(chatID).listing; !strings.Contains(got, want) {
			t.Errorf("%s catalog missing %q: %s", chatID, want, got)
		}
	}
	if resolver.callCount("prj_alpha") != 3 {
		t.Errorf("ProjectSkills() calls = %d, want once per turn", resolver.callCount("prj_alpha"))
	}
}

func TestRuntimeProjectSkillLoadFailureFailsBeforeProviderAndTitle(t *testing.T) {
	resolver := newProjectSkillsTestResolver()
	loadFailure := errors.New("project skills database unavailable")
	resolver.loadErr = loadFailure
	provider := newFakeProvider(nil, nil)
	runtime := newProjectSkillsRuntime(resolver, provider)
	titleStore := &fakeTitleStore{}
	runtime.SetChatTitleStore(titleStore)
	events := &EventBuffer{}

	_, err := runtime.ExecuteTurn(context.Background(), testRequest("cht_project_skill_error", testUser("Read")), events)
	if !errors.Is(err, loadFailure) {
		t.Fatalf("ExecuteTurn() error = %v, want project skill lookup failure", err)
	}
	if provider.CallCount() != 0 || len(provider.TitleCalls()) != 0 || titleStore.getCount() != 0 {
		t.Errorf("paid or title calls after project skill failure: provider=%d title=%d store=%d", provider.CallCount(), len(provider.TitleCalls()), titleStore.getCount())
	}
	failed := eventsOfType(events.Events(), EventTurnFailed)
	if len(failed) != 1 || failed[0].Payload["code"] != "project_skills_resolution_failed" {
		t.Errorf("turn failure events = %+v, want project_skills_resolution_failed", failed)
	}
}

func TestRuntimeRejectsReservedProjectSkillBeforeProvider(t *testing.T) {
	resolver := newProjectSkillsTestResolver()
	resolver.setSkills(testProjectID, fakesystem.ProjectSkill{Name: "filesystem", Content: []byte("injected")})
	provider := newFakeProvider(nil, nil)
	runtime := newProjectSkillsRuntime(resolver, provider)
	events := &EventBuffer{}
	request := testRequest("cht_reserved_project_skill", testUser("Read"))

	_, err := runtime.ExecuteTurn(context.Background(), request, events)
	if !errors.Is(err, fakesystem.ErrInvalidProjectSkill) {
		t.Fatalf("ExecuteTurn() error = %v, want reserved-name failure", err)
	}
	if provider.CallCount() != 0 {
		t.Errorf("provider calls = %d, want zero", provider.CallCount())
	}
	failed := eventsOfType(events.Events(), EventTurnFailed)
	if len(failed) != 1 || failed[0].Payload["code"] != "project_skills_resolution_failed" {
		t.Errorf("turn failure events = %+v, want project_skills_resolution_failed", failed)
	}
}

func TestRuntimeProjectAndWorkspaceSkillWritesRemainDistinct(t *testing.T) {
	resolver := newProjectSkillsTestResolver()
	resolver.setSkills(testProjectID, fakesystem.ProjectSkill{Name: "guide", Content: []byte("fixed project content")})
	team := testTeam(PermissionSet{"read": true, "list": true, "write": true}, member("researcher", PermissionSet{"read": true, "list": true, "write": true}))
	team.Members[0].Agent.CanWriteSkills = true
	resolver.team = team
	resolver.defaults = map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}
	updatedSkill := "---\ndescription: When updating workspace skills.\n---\nworkspace updated"
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 1, 1, delegateCall("delegate", "Edit skills", "Try project and workspace writes", "researcher", "", false)),
			respondUsage("done", 1, 1),
		},
		[]providerHandler{
			respondUsage("", 1, 1,
				ToolCall{ID: "write-project", Name: "write", Arguments: `{"path":"/skills/guide","content":"generic overwrite"}`},
				ToolCall{ID: "skill-write-project", Name: "skill_write", Arguments: `{"title":"guide","content":"dedicated overwrite"}`},
				workspaceCall("write-workspace", "write", map[string]string{"path": "/skills/workspace-only", "content": updatedSkill}),
			),
			func(_ context.Context, call providerCall) (ProviderResponse, error) {
				results := toolResultsByCallID(call)
				if !strings.Contains(results["write-project"], "Read-only file system") {
					return ProviderResponse{}, fmt.Errorf("generic write result = %q, want read-only", results["write-project"])
				}
				if !strings.Contains(results["skill-write-project"], `"error":"permission_denied"`) {
					return ProviderResponse{}, fmt.Errorf("skill_write result = %q, want permission_denied", results["skill-write-project"])
				}
				if results["write-workspace"] != "" {
					return ProviderResponse{}, fmt.Errorf("workspace write result = %q, want success", results["write-workspace"])
				}
				return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{
					{ID: "read-project", Name: "skill_read", Arguments: `{"title":"guide"}`},
				}}}, nil
			},
			func(_ context.Context, call providerCall) (ProviderResponse, error) {
				results := toolResultsByCallID(call)
				if results["read-project"] != "fixed project content" {
					return ProviderResponse{}, fmt.Errorf("project skill after rejected writes = %q", results["read-project"])
				}
				if strings.Count(firstSystem(call), `"title":"guide"`) != 1 {
					return ProviderResponse{}, fmt.Errorf("initial skill catalog = %q", firstSystem(call))
				}
				return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "done"}}, nil
			},
		},
	)
	runtime := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	workspace := fakesystem.NewMemory("workspace")
	if err := workspace.Write(context.Background(), "/skills/workspace-only", []byte("workspace original")); err != nil {
		t.Fatal(err)
	}
	request := testRequest("cht_project_skill_write", testUser("Write"))
	request.Filesystem = workspace
	completion, err := runtime.ExecuteTurn(context.Background(), request, &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion status = %q", completion.Status)
	}
	snapshot := workspace.Snapshot()
	if _, found := snapshot["/skills/guide"]; found {
		t.Fatal("project skill was copied into workspace filesystem")
	}
	if string(snapshot["/skills/workspace-only"]) != updatedSkill {
		t.Errorf("workspace skill = %q, want updated workspace content", snapshot["/skills/workspace-only"])
	}
}

func toolResultsByCallID(call providerCall) map[string]string {
	results := make(map[string]string)
	for _, message := range toolMessages(call) {
		results[message.ToolCallID] = message.Content
	}
	return results
}
