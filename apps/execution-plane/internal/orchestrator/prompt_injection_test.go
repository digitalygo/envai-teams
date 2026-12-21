package orchestrator

import (
	"context"
	"strings"
	"testing"
)

// TestPromptInjection covers the orchestrator system prompt assembly: the
// first provider call's system message is OrchestratorPrompt with ALL member
// names (only the invocable subagent members, never primary members), each
// annotated with its capability hint.
func TestPromptInjection(t *testing.T) {
	t.Parallel()

	team := TeamDefinition{
		ID:   "team_test",
		Name: "Test team",
		Orchestrator: AgentDefinition{
			ID:   "agt_orchestrator",
			Name: "orchestrator",
			Mode: ModePrimary,
		},
		Members: []Member{
			{
				Agent:    AgentDefinition{ID: "agt_researcher", Name: "researcher", Mode: ModeSubagent, Permissions: PermissionSet{"execute": true}},
				Position: 0,
				Role:     "leaf",
			},
			{
				Agent:    AgentDefinition{ID: "agt_coder", Name: "coder", Mode: ModeSubagent, CanWriteSkills: true},
				Position: 1,
				Role:     "leaf",
			},
			{
				Agent:    AgentDefinition{ID: "agt_boss", Name: "boss", Mode: ModePrimary},
				Position: 2,
				Role:     "leader",
			},
		},
	}
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{respond("Ciao!")},
		nil,
	)
	rt := newTestRuntime(resolver, provider)

	if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), &EventBuffer{}); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	calls := provider.ParentCalls()
	if len(calls) != 1 {
		t.Fatalf("parent call count = %d, want 1", len(calls))
	}
	system := firstSystem(calls[0])
	want := OrchestratorPrompt(team.Orchestrator, invocableDescriptions(team))
	if system != want {
		t.Errorf("system prompt mismatch:\ngot:\n%s\nwant:\n%s", system, want)
	}
	if !strings.Contains(system, "researcher (code execution), coder (skill authoring)") {
		t.Errorf("system prompt missing member capability hints: %q", system)
	}
	if strings.Contains(system, "boss") {
		t.Errorf("system prompt leaks the primary member name: %q", system)
	}
	// The tool offered alongside carries the same invocable types.
	if strings.Join(toolNames(calls[0].tools), ", ") != "delegate_task, set_chat_title, execute, exa_search, exa_contents, calculator, convert_units" {
		t.Fatalf("tools = %+v, want [delegate_task set_chat_title execute exa_search exa_contents calculator convert_units]", calls[0].tools)
	}
	if calls[0].tools[1].Name != "set_chat_title" || calls[0].tools[1].Kind != ToolKindServer {
		t.Errorf("tool[1] = %+v, want the built-in set_chat_title server tool", calls[0].tools[1])
	}
	if !strings.Contains(calls[0].tools[0].Description, "researcher, coder") {
		t.Errorf("delegate_task description missing types: %q", calls[0].tools[0].Description)
	}
	if !strings.Contains(calls[0].tools[0].Description, "Available subagents: researcher (code execution), coder (skill authoring)") {
		t.Errorf("delegate_task description missing capability hints: %q", calls[0].tools[0].Description)
	}
}
