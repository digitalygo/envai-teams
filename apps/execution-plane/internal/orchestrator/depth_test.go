package orchestrator

import (
	"context"
	"testing"
)

// TestDelegationDepthGuard pins the exact depth semantics (DRC orchestrazione
// §7): "depth = number of parents up to the root; fail when depth >=
// subagent_depth". The check applies to the DELEGATING completion's depth:
// the orchestrator root has depth 0, so with the default limit 1 the
// orchestrator may delegate (child depth 1) but a depth-1 child may not.
func TestDelegationDepthGuard(t *testing.T) {
	t.Parallel()

	if err := delegationDepthGuard(0, 1); err != nil {
		t.Errorf("delegationDepthGuard(0, 1) = %v, want nil", err)
	}
	if err := delegationDepthGuard(1, 2); err != nil {
		t.Errorf("delegationDepthGuard(1, 2) = %v, want nil", err)
	}

	want := "Subagent depth limit reached (1). Increase subagent_depth to allow nested subagents."
	if err := delegationDepthGuard(1, 1); err == nil || err.Error() != want {
		t.Errorf("delegationDepthGuard(1, 1) = %v, want exact message %q", err, want)
	}
	if err := delegationDepthGuard(3, 2); err == nil || err.Error() != "Subagent depth limit reached (2). Increase subagent_depth to allow nested subagents." {
		t.Errorf("delegationDepthGuard(3, 2) = %v, want limit-2 message", err)
	}
}

// TestDelegationDepthFailureResult pins the refused-delegation tool results:
// no child is ever created on a depth failure. The foreground variant is the
// failed wrapper with the exact CheckDepth message and the empty task id;
// the background variant is the structured depth_limit error with the exact
// message.
func TestDelegationDepthFailureResult(t *testing.T) {
	t.Parallel()

	err := delegationDepthGuard(1, 1)
	wantFG := "<task id=\"\" state=\"failed\">\n" +
		"<task_error>Subagent depth limit reached (1). Increase subagent_depth to allow nested subagents.</task_error>\n" +
		"</task>"
	if got := depthFailureResult(err, false); got.content != wantFG || !got.isError {
		t.Errorf("depthFailureResult(false) = %+v, want failed wrapper:\n%s", got, wantFG)
	}
	wantBG := `{"error":"depth_limit","message":"Subagent depth limit reached (1). Increase subagent_depth to allow nested subagents."}`
	if got := depthFailureResult(err, true); got.content != wantBG || !got.isError {
		t.Errorf("depthFailureResult(true) = %+v, want structured error %q", got, wantBG)
	}
}

// TestDepthLimitAllowsOrchestratorDelegation runs the full runtime with the
// default limit 1: the orchestrator (depth 0) delegates and the child runs.
func TestDepthLimitAllowsOrchestratorDelegation(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Cerca", "Fai", "researcher", "", false)),
			respondUsage("Ok.", 10, 20),
		},
		[]providerHandler{respondUsage("Risultato", 5, 5)},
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
	if got := len(provider.ChildCalls()); got != 1 {
		t.Errorf("child call count = %d, want 1 (delegation allowed from depth 0)", got)
	}
}
