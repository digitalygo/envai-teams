package orchestrator

import (
	"context"
	"testing"
)

// TestModelCascade covers the effective-model cascade (progetto §6.4):
// orchestrator request > config > default; member config > parent effective >
// role default. The resolved model strings are asserted per provider call.
func TestModelCascade(t *testing.T) {
	t.Parallel()

	t.Run("requested model available is used by the parent", func(t *testing.T) {
		t.Parallel()
		team := testTeam(nil, member("researcher", nil))
		resolver := &fakeResolver{team: team, defaults: map[string]string{
			RoleOrchestrator: "orch-default",
			RoleSubagent:     "sub-default",
		}}
		provider := newFakeProvider(
			[]providerHandler{respond("Ciao")},
			nil,
		)
		rt := newTestRuntime(resolver, provider)

		req := testRequest("cht_1", testUser("Vai"))
		req.RequestedModel = "req-model"
		if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		parentCalls := provider.ParentCalls()
		if len(parentCalls) != 1 || parentCalls[0].model != "req-model" {
			t.Errorf("parent calls = %+v, want one call with model req-model", parentCalls)
		}
	})

	t.Run("member model set is used by the child", func(t *testing.T) {
		t.Parallel()
		m := member("researcher", nil)
		m.Agent.Model = "member-model"
		team := testTeam(nil, m)
		resolver := &fakeResolver{team: team, defaults: map[string]string{
			RoleOrchestrator: "orch-model",
			RoleSubagent:     "sub-default",
		}}
		provider := newFakeProvider(
			[]providerHandler{
				respondUsage("", 10, 20, delegateCall("call_1", "Cerca", "Fai", "researcher", "", false)),
				respondUsage("Ok.", 10, 20),
			},
			[]providerHandler{respondUsage("Risultato", 5, 5)},
		)
		rt := newTestRuntime(resolver, provider)

		if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), &EventBuffer{}); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		childCalls := provider.ChildCalls()
		if len(childCalls) != 1 || childCalls[0].model != "member-model" {
			t.Errorf("child calls = %+v, want one call with model member-model", childCalls)
		}
	})

	t.Run("member empty inherits parent effective", func(t *testing.T) {
		t.Parallel()
		team := testTeam(nil, member("researcher", nil))
		resolver := &fakeResolver{team: team, defaults: map[string]string{
			RoleOrchestrator: "orch-model",
			RoleSubagent:     "sub-default",
		}}
		provider := newFakeProvider(
			[]providerHandler{
				respondUsage("", 10, 20, delegateCall("call_1", "Cerca", "Fai", "researcher", "", false)),
				respondUsage("Ok.", 10, 20),
			},
			[]providerHandler{respondUsage("Risultato", 5, 5)},
		)
		rt := newTestRuntime(resolver, provider)

		req := testRequest("cht_1", testUser("Vai"))
		req.RequestedModel = "req-model"
		if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		parentCalls := provider.ParentCalls()
		if len(parentCalls) != 2 || parentCalls[0].model != "req-model" {
			t.Errorf("parent calls = %+v, want models req-model", parentCalls)
		}
		childCalls := provider.ChildCalls()
		if len(childCalls) != 1 || childCalls[0].model != "req-model" {
			t.Errorf("child calls = %+v, want inherited req-model", childCalls)
		}
	})

	t.Run("both empty fall back to role default", func(t *testing.T) {
		t.Parallel()
		resolver := &fakeResolver{defaults: map[string]string{
			RoleOrchestrator: "orch-default",
			RoleSubagent:     "sub-default",
		}}
		orch, err := resolver.ResolveOrchestratorModel(context.Background(), "", AgentDefinition{})
		if err != nil {
			t.Fatalf("ResolveOrchestratorModel() error = %v", err)
		}
		if orch != "orch-default" {
			t.Errorf("orchestrator model = %q, want orch-default", orch)
		}
		memberModel, err := resolver.ResolveMemberModel(context.Background(), AgentDefinition{}, "")
		if err != nil {
			t.Fatalf("ResolveMemberModel() error = %v", err)
		}
		if memberModel != "sub-default" {
			t.Errorf("member model = %q, want sub-default", memberModel)
		}
	})
}
