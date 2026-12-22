package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

type countingFilesystem struct {
	base    fakesystem.Filesystem
	mu      sync.Mutex
	reads   int
	lists   int
	readErr error
	listErr error
}

func (f *countingFilesystem) Read(ctx context.Context, p string) ([]byte, error) {
	f.mu.Lock()
	f.reads++
	err := f.readErr
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return f.base.Read(ctx, p)
}

func (f *countingFilesystem) Write(ctx context.Context, p string, data []byte) error {
	return f.base.Write(ctx, p, data)
}

func (f *countingFilesystem) List(ctx context.Context, dir string) ([]fakesystem.Entry, error) {
	f.mu.Lock()
	f.lists++
	err := f.listErr
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return f.base.List(ctx, dir)
}

func (f *countingFilesystem) Stat(ctx context.Context, p string) (fakesystem.FileInfo, error) {
	return f.base.Stat(ctx, p)
}

func (f *countingFilesystem) EnsureWorkspace(ctx context.Context) error {
	return f.base.EnsureWorkspace(ctx)
}

func (f *countingFilesystem) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads, f.lists
}

func rootSkillProvider(offered *[]string, results *map[string]string, calls []ToolCall) *fakeProvider {
	return newFakeProvider([]providerHandler{
		func(_ context.Context, call providerCall) (ProviderResponse, error) {
			*offered = toolNames(call.tools)
			return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: calls}, PromptTokens: 1, CompletionTokens: 1}, nil
		},
		func(_ context.Context, call providerCall) (ProviderResponse, error) {
			*results = toolResultsByCallID(call)
			return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "root done"}, PromptTokens: 1, CompletionTokens: 1}, nil
		},
	}, nil)
}

func rootSkillTeam(perms PermissionSet) TeamDefinition {
	return testTeam(perms, member("researcher", perms))
}

func rootSkillResolver(team TeamDefinition) *fakeResolver {
	return &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
}

func runRootSkillTurn(t *testing.T, runtime *Runtime, filesystem fakesystem.Filesystem, chatID string, buffer *EventBuffer) Completion {
	t.Helper()
	request := testRequest(chatID, testUser("Use the skills"))
	request.Filesystem = filesystem
	completion, err := runtime.ExecuteTurn(context.Background(), request, buffer)
	if err != nil {
		t.Fatalf("ExecuteTurn(%s) error = %v", chatID, err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("ExecuteTurn(%s) status = %q, want succeeded", chatID, completion.Status)
	}
	return completion
}

func rootSkillMemory(t *testing.T) *fakesystem.Memory {
	t.Helper()
	memory := fakesystem.NewMemory("wsp_root_skills")
	if err := memory.Preseed(map[string][]byte{
		"/skills/workspace-only": []byte("workspace only content"),
		"/skills/collision":      []byte("workspace collision content"),
	}); err != nil {
		t.Fatalf("preseed workspace: %v", err)
	}
	return memory
}

func TestExecuteTurnRootSkillToolsDirectAccess(t *testing.T) {
	resolver := newProjectSkillsTestResolver()
	resolver.setSkills(testProjectID,
		fakesystem.ProjectSkill{Name: "shared", Description: "When to use shared", Content: []byte("project shared content")},
		fakesystem.ProjectSkill{Name: "collision", Content: []byte("project collision content")},
	)
	team := rootSkillTeam(PermissionSet{"read": true, "list": true})
	resolver.team = team
	resolver.defaults = map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}
	var offered []string
	var results map[string]string
	provider := rootSkillProvider(&offered, &results, []ToolCall{

		{ID: "builtin", Name: skillReadToolName, Arguments: `{"title":"filesystem"}`},
		{ID: "project", Name: skillReadToolName, Arguments: `{"title":"shared"}`},
		{ID: "workspace", Name: skillReadToolName, Arguments: `{"title":"workspace-only"}`},
		{ID: "collision", Name: skillReadToolName, Arguments: `{"title":"collision"}`},
		{ID: "missing", Name: skillReadToolName, Arguments: `{"title":"missing"}`},
	})
	runtime := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	writer := &fakeWriter{}
	runtime.SetWriter(writer)
	buffer := &EventBuffer{}

	completion := runRootSkillTurn(t, runtime, rootSkillMemory(t), "cht_root_direct", buffer)

	if len(provider.ChildCalls()) != 0 {
		t.Fatalf("child provider calls = %d, want 0 (no delegation)", len(provider.ChildCalls()))
	}
	if got := strings.Join(offered, ", "); got != "delegate_task, set_chat_title, read, list, stat, write, delete_file, skill_read, execute, exa_search, exa_contents, calculator, convert_units" {
		t.Fatalf("root tools = [%s], want delegate_task, set_chat_title, read, list, stat, write, delete_file, skill_read, execute, exa_search, exa_contents, calculator, convert_units", got)
	}
	for _, forbidden := range []string{"skill_write", "wiki_read", "wiki_write", "cron"} {
		for _, name := range offered {
			if name == forbidden {
				t.Errorf("root catalog exposes forbidden tool %q", forbidden)
			}
		}
	}
	if !strings.Contains(results["builtin"], "# How to use the workspace filesystem") {
		t.Errorf("builtin skill result = %q", results["builtin"])
	}
	if results["project"] != "project shared content" {
		t.Errorf("project skill result = %q, want project content", results["project"])
	}
	if results["workspace"] != "workspace only content" {
		t.Errorf("workspace skill result = %q, want workspace content", results["workspace"])
	}
	if results["collision"] != "project collision content" {
		t.Errorf("collision result = %q, want the project skill to win", results["collision"])
	}
	if !strings.Contains(results["missing"], `"error":"not_found"`) {
		t.Errorf("missing skill result = %q, want not_found", results["missing"])
	}
	for _, want := range []string{"filesystem", "shared", "workspace-only", "When to use shared"} {
		if !strings.Contains(firstSystem(provider.ParentCalls()[0]), want) {
			t.Errorf("initial prompt missing %q", want)
		}
	}
	for _, body := range []string{"project shared content", "workspace only content", "How to use the workspace filesystem"} {
		if strings.Contains(firstSystem(provider.ParentCalls()[0]), body) {
			t.Errorf("initial prompt leaked body %q", body)
		}
	}

	events := buffer.Events()
	starts := eventsOfType(events, EventAgentToolStart)
	completes := eventsOfType(events, EventAgentToolComplete)
	if len(starts) != 5 || len(completes) != 5 {
		t.Fatalf("tool events = %d starts / %d completes, want 5/5", len(starts), len(completes))
	}
	wantStartNames := []string{skillReadToolName, skillReadToolName, skillReadToolName, skillReadToolName, skillReadToolName}
	startIDs := make(map[string]bool, len(starts))
	for i, event := range starts {
		if event.Agent == nil || event.Agent.InstanceID != completion.InstanceID || event.Agent.Name != "orchestrator" || event.Agent.Role != "orchestrator" || event.Agent.ParentID != "" {
			t.Fatalf("tool.start agent = %+v, want the root orchestrator instance %s", event.Agent, completion.InstanceID)
		}
		callID, _ := event.Payload["call_id"].(string)
		if !strings.HasPrefix(callID, "call_") || callID == "call_" {
			t.Errorf("tool.start call_id = %q, want call_ id", callID)
		}
		startIDs[callID] = true
		if event.Payload["kind"] != ToolKindKnowledge {
			t.Errorf("tool.start kind = %v, want knowledge", event.Payload["kind"])
		}
		if event.Payload["tool_name"] != wantStartNames[i] {
			t.Errorf("tool.start[%d] tool_name = %v, want %s", i, event.Payload["tool_name"], wantStartNames[i])
		}
		args, ok := event.Payload["args"].(map[string]any)
		if !ok {
			t.Errorf("tool.start args = %v, want a parsed map", event.Payload["args"])
		}
		if i == 0 && args["title"] != "filesystem" {
			t.Errorf("skill_read args = %v, want title=filesystem", args)
		}
	}
	for _, event := range completes {
		if event.Agent == nil || event.Agent.InstanceID != completion.InstanceID || event.Agent.Role != "orchestrator" {
			t.Errorf("tool.complete agent = %+v, want the root orchestrator", event.Agent)
		}
		callID, _ := event.Payload["call_id"].(string)
		if !startIDs[callID] {
			t.Errorf("tool.complete call_id %q has no matching start", callID)
		}
		delete(startIDs, callID)
		if _, ok := event.Payload["is_error"].(bool); !ok {
			t.Errorf("tool.complete is_error = %v, want bool", event.Payload["is_error"])
		}
		if _, ok := event.Payload["result"].(string); !ok {
			t.Errorf("tool.complete result = %v, want the tool message content", event.Payload["result"])
		}
		usage, ok := event.Payload["usage"].(map[string]any)
		if !ok {
			t.Fatalf("tool.complete usage = %v, want an object", event.Payload["usage"])
		}
		if _, ok := usage["duration_ms"].(int64); !ok {
			t.Errorf("tool.complete duration_ms = %v, want int64", usage["duration_ms"])
		}
	}
	if len(startIDs) != 0 {
		t.Errorf("tool.start without complete = %v", startIDs)
	}
	if completion.Usage.ToolCalls != 5 {
		t.Errorf("completion tool calls = %d, want 5 (one per accepted attempt)", completion.Usage.ToolCalls)
	}
	rootDone, ok := agentDoneFor(events, completion.InstanceID)
	if !ok {
		t.Fatal("missing root agent.done")
	}
	rootUsage, _ := rootDone.Payload["usage"].(map[string]any)
	if rootUsage["tool_calls"] != 5 {
		t.Errorf("root agent.done tool_calls = %v, want 5", rootUsage["tool_calls"])
	}
	turnCompleted, ok := lastEventOfType(events, EventTurnCompleted)
	if !ok {
		t.Fatal("missing turn.completed")
	}
	turnUsage, _ := turnCompleted.Payload["usage"].(map[string]any)
	if turnUsage["tool_calls"] != 5 {
		t.Errorf("turn.completed tool_calls = %v, want 5", turnUsage["tool_calls"])
	}

	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent calls = %d, want 2", len(parentCalls))
	}
	if messages := toolMessages(parentCalls[1]); len(messages) != 5 {
		t.Errorf("tool messages in history = %d, want 5", len(messages))
	}
	if !strings.Contains(firstSystem(parentCalls[0]), "Available skills") {
		t.Errorf("root prompt = %q, want the bounded skill guidance", firstSystem(parentCalls[0]))
	}

	record := writer.Last()
	if record == nil || record.Usage.ToolCalls != 5 {
		t.Fatalf("completion record = %+v, want tool_calls 6", record)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatalf("marshal completion record: %v", err)
	}
	if strings.Contains(string(encoded), "project shared content") || strings.Contains(string(encoded), "# How to use the workspace filesystem") {
		t.Errorf("completion record leaked skill content: %s", encoded)
	}
}

func TestRootSkillPermissionMatrix(t *testing.T) {
	cases := []struct {
		name     string
		perms    PermissionSet
		read     bool
		toolsOn  []ToolSpec
		wantList int
	}{
		{"workspace defaults", nil, true, nil, 1},
		{"read only", PermissionSet{"read": true}, true, nil, 1},
		{"list only", PermissionSet{"list": true, "read": false}, false, nil, 0},
		{"read and list", PermissionSet{"read": true, "list": true}, true, nil, 1},
		{"read denied list allowed", PermissionSet{"read": false, "list": true}, false, nil, 0},
		{"read allowed list denied", PermissionSet{"read": true, "list": false}, true, nil, 1},
		{"tools enabled skills without permission", PermissionSet{"read": false}, false, []ToolSpec{{Name: skillReadToolName}, {Name: "skill_list"}}, 0},
		{"tools enabled empty keeps intrinsic access", PermissionSet{"read": true, "list": true}, true, []ToolSpec{}, 1},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			team := rootSkillTeam(test.perms)
			team.Orchestrator.ToolsEnabled = test.toolsOn
			var offered []string
			var results map[string]string
			provider := rootSkillProvider(&offered, &results, []ToolCall{
				{ID: "read", Name: skillReadToolName, Arguments: `{"title":"filesystem"}`},
			})
			runtime := NewRuntime(rootSkillResolver(team), provider, subagent.Config{SubagentDepth: 1})
			filesystem := &countingFilesystem{base: rootSkillMemory(t)}
			buffer := &EventBuffer{}

			completion := runRootSkillTurn(t, runtime, filesystem, "cht_root_matrix", buffer)

			hasRead := false
			hasList := false
			for _, name := range offered {
				switch name {
				case skillReadToolName:
					hasRead = true
				case "skill_list", "skill_write":
					hasList = true
				}
			}
			if hasRead != test.read || hasList {
				t.Errorf("offered tools = %v, want read=%v list=%v", offered, test.read, false)
			}
			if test.read {
				if !strings.Contains(results["read"], "# How to use the workspace filesystem") {
					t.Errorf("read result = %q, want the builtin skill", results["read"])
				}
			} else if !strings.Contains(results["read"], `"error":"permission_denied"`) {
				t.Errorf("read result = %q, want permission_denied", results["read"])
			}
			if got := strings.Contains(firstSystem(provider.ParentCalls()[0]), "Available skills"); got != test.read {
				t.Errorf("catalog present = %v, want %v", got, test.read)
			}
			reads, lists := filesystem.counts()
			if reads != 2*test.wantList || lists != test.wantList {
				t.Errorf("filesystem access = %d reads / %d lists, want %d/%d", reads, lists, 2*test.wantList, test.wantList)
			}
			if completion.Usage.ToolCalls != 1 {
				t.Errorf("tool calls = %d, want 1 accepted attempts", completion.Usage.ToolCalls)
			}
			if got := len(eventsOfType(buffer.Events(), EventAgentToolStart)); got != 1 {
				t.Errorf("tool.start events = %d, want 1", got)
			}
		})
	}
}

func TestRootWorkspaceToolsDoNotUnlockLegacyTools(t *testing.T) {
	perms := PermissionSet{"read": true, "list": true, "stat": true, "write": true, "execute": true}
	team := rootSkillTeam(perms)
	team.Orchestrator.CanWriteKnowledge = true
	team.Orchestrator.CanWriteSkills = true
	var offered []string
	var results map[string]string
	provider := rootSkillProvider(&offered, &results, []ToolCall{
		workspaceCall("write", "write", map[string]string{"path": "/skills/shared", "content": "---\ndescription: Used in the root workspace test.\n---\noverwrite"}),
		{ID: "skill-write", Name: "skill_write", Arguments: `{"title":"shared","content":"overwrite"}`},
		{ID: "read", Name: "read", Arguments: `{"path":"/MEMORY.md"}`},
		{ID: "list", Name: "list", Arguments: `{"path":"/skills"}`},
		{ID: "stat", Name: "stat", Arguments: `{"path":"/skills"}`},
		{ID: "wiki-read", Name: "wiki_read", Arguments: `{"page":"x"}`},
		{ID: "wiki-write", Name: "wiki_write", Arguments: `{"page":"x","content":"x"}`},
	})
	runtime := NewRuntime(rootSkillResolver(team), provider, subagent.Config{SubagentDepth: 1})
	filesystem := &countingFilesystem{base: rootSkillMemory(t)}
	buffer := &EventBuffer{}

	completion := runRootSkillTurn(t, runtime, filesystem, "cht_root_write", buffer)

	if got := strings.Join(offered, ", "); got != "delegate_task, set_chat_title, read, list, stat, write, delete_file, skill_read, execute, exa_search, exa_contents, calculator, convert_units" {
		t.Fatalf("root tools = [%s], want workspace and utility tools only", got)
	}
	for _, id := range []string{"skill-write", "wiki-read", "wiki-write"} {
		if !strings.Contains(results[id], `"error":"unknown_tool"`) {
			t.Errorf("call %s result = %q, want unknown_tool", id, results[id])
		}
	}
	if results["write"] != "" || !strings.Contains(results["list"], "shared") || strings.Contains(results["stat"], "error") {
		t.Fatalf("workspace tool results = %#v", results)
	}
	if reads, lists := filesystem.counts(); reads != 3 || lists != 2 {
		t.Errorf("filesystem access = %d reads / %d lists, want 3 reads and 2 listings", reads, lists)
	}
	if completion.Usage.ToolCalls != 4 {
		t.Errorf("tool calls = %d, want four workspace calls", completion.Usage.ToolCalls)
	}
	if got := len(eventsOfType(buffer.Events(), EventAgentToolStart)); got != 4 {
		t.Errorf("tool.start events = %d, want four workspace calls", got)
	}

}

func TestRootSkillSnapshotAndProjectIsolation(t *testing.T) {
	resolver := newProjectSkillsTestResolver()
	resolver.setSkills("prj_alpha", fakesystem.ProjectSkill{Name: "shared", Content: []byte("alpha version one")})
	resolver.setSkills("prj_beta", fakesystem.ProjectSkill{Name: "shared", Content: []byte("beta content")})
	team := rootSkillTeam(PermissionSet{"read": true})
	resolver.team = team
	resolver.defaults = map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}

	readProvider := func() *fakeProvider {
		var offered []string
		var results map[string]string
		return rootSkillProvider(&offered, &results, []ToolCall{{ID: "read", Name: skillReadToolName, Arguments: `{"title":"shared"}`}})
	}
	alphaOneProvider := readProvider()
	alphaOneProvider.parentHandlers[0] = func(_ context.Context, call providerCall) (ProviderResponse, error) {
		resolver.setSkills("prj_alpha", fakesystem.ProjectSkill{Name: "shared", Content: []byte("alpha version two")})
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: "read", Name: skillReadToolName, Arguments: `{"title":"shared"}`}}}, PromptTokens: 1, CompletionTokens: 1}, nil
	}
	runtime := NewRuntime(resolver, alphaOneProvider, subagent.Config{SubagentDepth: 1})
	bufferOne := &EventBuffer{}
	requestOne := testRequest("cht_snapshot_one", testUser("read"))
	requestOne.ProjectID = "prj_alpha"
	requestOne.Filesystem = fakesystem.NewMemory("wsp_alpha")
	if _, err := runtime.ExecuteTurn(context.Background(), requestOne, bufferOne); err != nil {
		t.Fatalf("first turn error = %v", err)
	}
	first := alphaOneProvider.ParentCalls()[1]
	if got := toolResultsByCallID(first)["read"]; got != "alpha version one" {
		t.Errorf("mid-turn snapshot result = %q, want the loaded version", got)
	}

	alphaTwoProvider := readProvider()
	runtime = NewRuntime(resolver, alphaTwoProvider, subagent.Config{SubagentDepth: 1})
	requestTwo := testRequest("cht_snapshot_two", testUser("read"))
	requestTwo.ProjectID = "prj_alpha"
	requestTwo.Filesystem = fakesystem.NewMemory("wsp_alpha")
	if _, err := runtime.ExecuteTurn(context.Background(), requestTwo, &EventBuffer{}); err != nil {
		t.Fatalf("second turn error = %v", err)
	}
	second := alphaTwoProvider.ParentCalls()[1]
	if got := toolResultsByCallID(second)["read"]; got != "alpha version two" {
		t.Errorf("next-turn snapshot result = %q, want the updated version", got)
	}

	betaProvider := readProvider()
	runtime = NewRuntime(resolver, betaProvider, subagent.Config{SubagentDepth: 1})
	requestBeta := testRequest("cht_snapshot_beta", testUser("read"))
	requestBeta.ProjectID = "prj_beta"
	requestBeta.Filesystem = fakesystem.NewMemory("wsp_beta")
	if _, err := runtime.ExecuteTurn(context.Background(), requestBeta, &EventBuffer{}); err != nil {
		t.Fatalf("beta turn error = %v", err)
	}
	beta := betaProvider.ParentCalls()[1]
	if got := toolResultsByCallID(beta)["read"]; got != "beta content" {
		t.Errorf("beta snapshot result = %q, want isolated project content", got)
	}
	if resolver.callCount("prj_alpha") != 2 || resolver.callCount("prj_beta") != 1 {
		t.Errorf("project skill loads = alpha:%d beta:%d, want 2/1", resolver.callCount("prj_alpha"), resolver.callCount("prj_beta"))
	}
}

func TestRootSkillToolErrors(t *testing.T) {
	readFailure := errors.New("read failed")
	cases := []struct {
		name        string
		perms       PermissionSet
		filesystem  func(t *testing.T) fakesystem.Filesystem
		call        ToolCall
		want        string
		wantReads   int
		wantLists   int
		wantSuccess bool
	}{
		{
			"malformed arguments",
			PermissionSet{"read": true},
			func(t *testing.T) fakesystem.Filesystem { return rootSkillMemory(t) },
			ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{not json`},
			`"error":"invalid_args"`, 0, 0, false,
		},
		{
			"missing name",
			PermissionSet{"read": true},
			func(t *testing.T) fakesystem.Filesystem { return rootSkillMemory(t) },
			ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{}`},
			`"error":"invalid_args"`, 0, 0, false,
		},
		{
			"path traversal name",
			PermissionSet{"read": true},
			func(t *testing.T) fakesystem.Filesystem { return rootSkillMemory(t) },
			ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{"title":"../escape"}`},
			`"error":"invalid_path"`, 0, 0, false,
		},
		{
			"not found",
			PermissionSet{"read": true},
			func(t *testing.T) fakesystem.Filesystem { return &countingFilesystem{base: rootSkillMemory(t)} },
			ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{"title":"ghost"}`},
			`"error":"not_found"`, 3, 1, false,
		},
		{
			"read failure",
			PermissionSet{"read": true},
			func(t *testing.T) fakesystem.Filesystem {
				return &countingFilesystem{base: rootSkillMemory(t), readErr: readFailure}
			},
			ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{"title":"workspace-only"}`},
			`"error":"filesystem_error"`, 3, 1, false,
		},
		{
			"nil filesystem builtin skill",
			PermissionSet{"read": true},
			func(*testing.T) fakesystem.Filesystem { return nil },
			ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{"title":"filesystem"}`},
			"# How to use the workspace filesystem", 0, 0, true,
		},
		{
			"nil filesystem workspace skill",
			PermissionSet{"read": true},
			func(*testing.T) fakesystem.Filesystem { return nil },
			ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{"title":"workspace-only"}`},
			`"error":"filesystem_error"`, 0, 0, false,
		},
		{
			"read permission denied",
			PermissionSet{"list": true, "read": false},
			func(t *testing.T) fakesystem.Filesystem { return &countingFilesystem{base: rootSkillMemory(t)} },
			ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{"title":"filesystem"}`},
			`"error":"permission_denied"`, 0, 0, false,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var offered []string
			var results map[string]string
			provider := rootSkillProvider(&offered, &results, []ToolCall{test.call})
			runtime := NewRuntime(rootSkillResolver(rootSkillTeam(test.perms)), provider, subagent.Config{SubagentDepth: 1})
			filesystem := test.filesystem(t)
			buffer := &EventBuffer{}

			completion := runRootSkillTurn(t, runtime, filesystem, "cht_root_errors", buffer)

			result := results[test.call.ID]
			if test.wantSuccess {
				if strings.Contains(result, `"error"`) || !strings.Contains(result, test.want) {
					t.Errorf("result = %q, want success containing %q", result, test.want)
				}
			} else if !strings.Contains(result, test.want) {
				t.Errorf("result = %q, want %q", result, test.want)
			}
			if counted, ok := filesystem.(*countingFilesystem); ok {
				reads, lists := counted.counts()
				if reads != test.wantReads || lists != test.wantLists {
					t.Errorf("filesystem access = %d reads / %d lists, want %d/%d", reads, lists, test.wantReads, test.wantLists)
				}
			}
			if got := len(eventsOfType(buffer.Events(), EventAgentToolStart)); got != 1 {
				t.Errorf("tool.start events = %d, want 1", got)
			}
			if got := len(eventsOfType(buffer.Events(), EventAgentToolComplete)); got != 1 {
				t.Errorf("tool.complete events = %d, want 1", got)
			}
			if completion.Usage.ToolCalls != 1 {
				t.Errorf("tool calls = %d, want 1", completion.Usage.ToolCalls)
			}
		})
	}
}

func TestExecuteTurnRootSkillGuidanceKeepsCustomPrompt(t *testing.T) {
	resolver := newProjectSkillsTestResolver()
	resolver.setSkills(testProjectID, fakesystem.ProjectSkill{Name: "shared", Content: []byte("SECRET PROJECT MARKDOWN")})
	team := rootSkillTeam(PermissionSet{"read": true, "list": true})
	team.Orchestrator.SystemPrompt = "CUSTOM ORCHESTRATOR {{member_names}}"
	resolver.team = team
	resolver.defaults = map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}
	provider := newFakeProvider([]providerHandler{respond("done")}, nil)
	runtime := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	if _, err := runtime.ExecuteTurn(context.Background(), testRequest("cht_custom_prompt", testUser("read")), &EventBuffer{}); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	system := firstSystem(provider.ParentCalls()[0])
	if !strings.HasPrefix(system, "CUSTOM ORCHESTRATOR researcher") {
		t.Errorf("system prompt = %q, want the custom prefix with member names", system)
	}
	if !strings.Contains(system, "Available skills") || !strings.Contains(system, "skill_read(title)") || strings.Contains(system, "skill_list()") {
		t.Errorf("system prompt = %q, want the bounded skill guidance appended", system)
	}
	if strings.Contains(system, "SECRET PROJECT MARKDOWN") {
		t.Errorf("system prompt injected project skill content: %q", system)
	}

	noToolsTeam := rootSkillTeam(PermissionSet{"read": false})
	plainProvider := newFakeProvider([]providerHandler{respond("done")}, nil)
	plainRuntime := NewRuntime(rootSkillResolver(noToolsTeam), plainProvider, subagent.Config{SubagentDepth: 1})
	if _, err := plainRuntime.ExecuteTurn(context.Background(), testRequest("cht_plain_prompt", testUser("read")), &EventBuffer{}); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got, want := firstSystem(plainProvider.ParentCalls()[0]), OrchestratorPrompt(noToolsTeam.Orchestrator, invocableDescriptions(noToolsTeam)); got != want {
		t.Errorf("system prompt without skill access = %q, want the unchanged OrchestratorPrompt", got)
	}
}

func TestRootSkillDispatchStopsOnRevokedAdmission(t *testing.T) {
	team := rootSkillTeam(PermissionSet{"read": true, "list": true})
	var offered []string
	var results map[string]string
	provider := rootSkillProvider(&offered, &results, []ToolCall{
		{ID: "read", Name: skillReadToolName, Arguments: `{"title":"filesystem"}`},
	})
	runtime := NewRuntime(rootSkillResolver(team), provider, subagent.Config{SubagentDepth: 1})
	filesystem := &countingFilesystem{base: rootSkillMemory(t)}
	var mu sync.Mutex
	authorizations := 0
	reauthorize := func(context.Context, string, string) error {
		mu.Lock()
		defer mu.Unlock()
		authorizations++
		if authorizations >= 2 {
			return auth.ErrKeyRevoked
		}
		return nil
	}
	ctx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV"}, reauthorize)
	if err != nil {
		t.Fatalf("WithInternalIdentity() error = %v", err)
	}
	request := testRequest("cht_root_revoked", testUser("read"))
	request.Filesystem = filesystem
	buffer := &EventBuffer{}
	completion, err := runtime.ExecuteTurn(ctx, request, buffer)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", completion.Status)
	}
	for id, result := range results {
		if !strings.Contains(result, `"error":"authorization_revoked"`) {
			t.Errorf("call %s result = %q, want authorization_revoked", id, result)
		}
	}
	if reads, lists := filesystem.counts(); reads != 2 || lists != 1 {
		t.Errorf("filesystem access = %d reads / %d lists, want only catalog discovery before revocation", reads, lists)
	}
	if got := len(eventsOfType(buffer.Events(), EventAgentToolStart)); got != 0 {
		t.Errorf("tool.start events = %d, want 0 after revocation", got)
	}
	if completion.Usage.ToolCalls != 0 {
		t.Errorf("tool calls = %d, want 0 after revocation", completion.Usage.ToolCalls)
	}
}

type rootSkillFailingSink struct {
	EventBuffer
	failType string
}

func (s *rootSkillFailingSink) Emit(ctx context.Context, event Event) error {
	if event.Type == s.failType {
		return errors.New("sink down")
	}
	return s.EventBuffer.Emit(ctx, event)
}

func TestExecuteTurnRootSkillToolEmitFailures(t *testing.T) {
	cases := []struct {
		name         string
		failType     string
		wantStart    int
		wantComplete int
	}{
		{"start emit error", EventAgentToolStart, 0, 0},
		{"complete emit error", EventAgentToolComplete, 1, 0},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			team := rootSkillTeam(PermissionSet{"read": true})
			var offered []string
			var results map[string]string
			provider := rootSkillProvider(&offered, &results, []ToolCall{{ID: "read", Name: skillReadToolName, Arguments: `{"title":"filesystem"}`}})
			runtime := NewRuntime(rootSkillResolver(team), provider, subagent.Config{SubagentDepth: 1})
			sink := &rootSkillFailingSink{failType: test.failType}
			request := testRequest("cht_root_emit", testUser("read"))
			completion, err := runtime.ExecuteTurn(context.Background(), request, sink)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Status != StatusSucceeded {
				t.Errorf("status = %q, want succeeded", completion.Status)
			}
			tools := toolMessages(provider.ParentCalls()[1])
			if len(tools) != 1 || !strings.Contains(tools[0].Content, "stream_error") {
				t.Errorf("tool message = %+v, want a structured stream_error", tools)
			}
			if got := len(eventsOfType(sink.Events(), EventAgentToolStart)); got != test.wantStart {
				t.Errorf("tool.start events = %d, want %d", got, test.wantStart)
			}
			if got := len(eventsOfType(sink.Events(), EventAgentToolComplete)); got != test.wantComplete {
				t.Errorf("tool.complete events = %d, want %d", got, test.wantComplete)
			}
			if completion.Usage.ToolCalls != 1 {
				t.Errorf("tool calls = %d, want 1", completion.Usage.ToolCalls)
			}
		})
	}
}

func TestRootSkillDirectHandlerRejectsCancelledAndClosedLifecycle(t *testing.T) {
	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		filesystem := &countingFilesystem{base: rootSkillMemory(t)}
		sink := &EventBuffer{}
		parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID()}
		rt := NewRuntime(&fakeResolver{}, newFakeProvider(nil, nil), subagent.Config{SubagentDepth: 1})
		st := &turnState{
			rt:               rt,
			ctx:              ctx,
			req:              testRequest("cht_direct", testUser("read")),
			team:             rootSkillTeam(PermissionSet{"read": true}),
			sink:             sink,
			parent:           parent,
			parentInstanceID: parent.InstanceID,
			perms:            PermissionSet{"read": true},
			fs:               filesystem,
			lifecycle:        newTurnLifecycle(ctx, sink, parent),
		}
		result := rt.executeParentWorkspaceTool(st, ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{"title":"workspace-only"}`})
		if !result.isError || !strings.Contains(result.content, `"error":"task_rejected"`) {
			t.Errorf("result = %+v, want task_rejected", result)
		}
		if reads, lists := filesystem.counts(); reads != 0 || lists != 0 {
			t.Errorf("filesystem access = %d reads / %d lists, want none", reads, lists)
		}
	})

	t.Run("closed lifecycle", func(t *testing.T) {
		filesystem := &countingFilesystem{base: rootSkillMemory(t)}
		sink := &EventBuffer{}
		parent := &Completion{ID: NewCompletionID(), InstanceID: NewInstanceID()}
		rt := NewRuntime(&fakeResolver{}, newFakeProvider(nil, nil), subagent.Config{SubagentDepth: 1})
		lifecycle := newTurnLifecycle(context.Background(), sink, parent)
		lifecycle.finalize(completedOutcome(), "")
		before := len(sink.Events())
		st := &turnState{
			rt:               rt,
			ctx:              context.Background(),
			req:              testRequest("cht_direct_closed", testUser("read")),
			team:             rootSkillTeam(PermissionSet{"read": true}),
			sink:             sink,
			parent:           parent,
			parentInstanceID: parent.InstanceID,
			perms:            PermissionSet{"read": true},
			fs:               filesystem,
			lifecycle:        lifecycle,
		}
		result := rt.executeParentWorkspaceTool(st, ToolCall{ID: "c", Name: skillReadToolName, Arguments: `{"title":"workspace-only"}`})
		if !result.isError || !strings.Contains(result.content, `"error":"task_rejected"`) {
			t.Errorf("result = %+v, want task_rejected", result)
		}
		if reads, lists := filesystem.counts(); reads != 0 || lists != 0 {
			t.Errorf("filesystem access = %d reads / %d lists, want none", reads, lists)
		}
		if after := len(sink.Events()); after != before {
			t.Errorf("late events = %d, want none after the lifecycle closed", after-before)
		}
	})

	t.Run("unlisted tool name", func(t *testing.T) {
		rt := NewRuntime(&fakeResolver{}, newFakeProvider(nil, nil), subagent.Config{SubagentDepth: 1})
		st := &turnState{rt: rt, ctx: context.Background(), perms: PermissionSet{"read": true, "write": true, "list": true}}
		content, isError := rt.runParentWorkspaceTool(st, ToolCall{ID: "c", Name: "execute", Arguments: `{"code":"x"}`})
		if !isError || !strings.Contains(content, `"error":"unknown_tool"`) {
			t.Errorf("result = %q, %v, want unknown_tool", content, isError)
		}
	})
}
