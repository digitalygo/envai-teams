package orchestrator

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/fakesystem"
)

// TestChildToolLoopDetected verifies that runChild aborts with an error
// wrapping errToolLoop when a subagent keeps invoking the SAME tool with
// IDENTICAL arguments, well before the maxChildIterations bound.
func TestChildToolLoopDetected(t *testing.T) {
	t.Parallel()

	team := testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true}))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	readCall := ToolCall{ID: "tc_1", Name: "read", Arguments: `{"path":"/MEMORY.md"}`}
	provider := newFakeProvider(
		[]providerHandler{
			respond("", delegateCall("call_1", "Leggi", "Leggi la memoria", "researcher", "", false)),
			respond("Ignora."),
		},
		// The child keeps issuing the same read call; the runtime must abort
		// on the 6th identical call and never spin up to the iteration bound.
		[]providerHandler{
			respond("", readCall),
			respond("", readCall),
			respond("", readCall),
			respond("", readCall),
			respond("", readCall),
			respond("", readCall),
		},
	)
	mem := fakesystem.NewMemory("wsp_1")
	if err := mem.Preseed(map[string][]byte{"/MEMORY.md": []byte("memory content")}); err != nil {
		t.Fatalf("preseed: %v", err)
	}
	rt := newTestRuntime(resolver, provider)
	rt.SetFilesystem(mem)
	buf := &EventBuffer{}

	_, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err == nil {
		t.Fatal("ExecuteTurn() error = nil, want a wrapped tool loop error")
	}
	if !errors.Is(err, errToolLoop) {
		t.Fatalf("ExecuteTurn() error = %v, want errToolLoop wrapped in %q", err, errToolLoop)
	}
	if got := len(provider.ChildCalls()); got >= maxChildIterations {
		t.Errorf("child calls = %d, want far fewer than maxChildIterations %d", got, maxChildIterations)
	}
}

// TestParentDelegateLoopDetected verifies that the orchestrator loop aborts
// with an error wrapping errToolLoop when it keeps re-delegating the same task
// to the same subagent in the same turn, well before the maxParentIterations
// bound.
func TestParentDelegateLoopDetected(t *testing.T) {
	t.Parallel()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		// The orchestrator keeps re-delegating the identical task forever;
		// loop detection must abort on the 6th identical delegate_task.
		[]providerHandler{
			respond("", delegateCall("call_1", "Cerca", "Cerca X", "researcher", "", false)),
			respond("", delegateCall("call_2", "Cerca", "Cerca X", "researcher", "", false)),
			respond("", delegateCall("call_3", "Cerca", "Cerca X", "researcher", "", false)),
			respond("", delegateCall("call_4", "Cerca", "Cerca X", "researcher", "", false)),
			respond("", delegateCall("call_5", "Cerca", "Cerca X", "researcher", "", false)),
			respond("", delegateCall("call_6", "Cerca", "Cerca X", "researcher", "", false)),
		},
		[]providerHandler{
			respond("Risultato ricerca"),
		},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err == nil {
		t.Fatal("ExecuteTurn() error = nil, want a wrapped tool loop error")
	}
	if !errors.Is(err, errToolLoop) {
		t.Fatalf("ExecuteTurn() error = %v, want errToolLoop wrapped in %q", err, errToolLoop)
	}
	if completion.Status != StatusFailed {
		t.Errorf("completion.Status = %q, want %q", completion.Status, StatusFailed)
	}
	// The loop aborted early: a handful of identical delegations, not the
	// maxParentIterations bound.
	if got := len(provider.ParentCalls()); got >= maxParentIterations {
		t.Errorf("parent calls = %d, want far fewer than maxParentIterations %d", got, maxParentIterations)
	}
}
