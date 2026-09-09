package orchestrator

import (
	"context"
	"strings"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/subagent"
)

// TestPermissionsDerivation covers the restricted permission derivation:
// derived = intersect(parent, child) with mandatory denies (todowrite/task
// denied unless the child set contains them) and primaryTools always denied,
// asserted via the permissions summary substituted into the child system
// prompt.
func TestPermissionsDerivation(t *testing.T) {
	t.Parallel()

	t.Run("intersection with mandatory denies", func(t *testing.T) {
		t.Parallel()
		// The parent allows read/websearch/task/todowrite; the child only
		// allows read and websearch, so the derived set is {read, websearch}
		// and todowrite/task are denied.
		team := testTeam(
			PermissionSet{"read": true, "websearch": true, "task": true, "todowrite": true},
			member("researcher", PermissionSet{"read": true, "websearch": true}),
		)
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

		if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		childCalls := provider.ChildCalls()
		if len(childCalls) != 1 {
			t.Fatalf("child call count = %d, want 1", len(childCalls))
		}
		if got := permissionsSummary(firstSystem(childCalls[0])); got != "read, websearch" {
			t.Errorf("derived permissions summary = %q, want read, websearch", got)
		}
	})

	t.Run("explore with empty perms defaults to readonly allowlist", func(t *testing.T) {
		t.Parallel()
		// An explore member without a configured permission set defaults to
		// ExplorePermissionSet() intersected with the parent: read and
		// websearch survive, write does not.
		team := testTeam(
			PermissionSet{"read": true, "websearch": true, "write": true},
			member("explore", nil),
		)
		resolver := &fakeResolver{team: team, defaults: map[string]string{
			RoleOrchestrator: "orch-model",
			RoleSubagent:     "sub-model",
		}}
		provider := newFakeProvider(
			[]providerHandler{
				respondUsage("", 10, 20, delegateCall("call_1", "Esplora", "Fai", "explore", "", false)),
				respondUsage("Ok.", 10, 20),
			},
			[]providerHandler{respondUsage("Risultato", 5, 5)},
		)
		rt := newTestRuntime(resolver, provider)
		buf := &EventBuffer{}

		if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		childCalls := provider.ChildCalls()
		if len(childCalls) != 1 {
			t.Fatalf("child call count = %d, want 1", len(childCalls))
		}
		if got := permissionsSummary(firstSystem(childCalls[0])); got != "read, websearch" {
			t.Errorf("derived permissions summary = %q, want read, websearch", got)
		}
	})

	t.Run("primary tools always denied", func(t *testing.T) {
		t.Parallel()
		// The orchestrator's delegate_task tool is a primary tool: it must be
		// denied to children even when both sets allow it.
		team := testTeam(
			PermissionSet{"read": true, "delegate_task": true},
			member("researcher", PermissionSet{"read": true, "delegate_task": true}),
		)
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
		rt := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1}, "delegate_task")
		buf := &EventBuffer{}

		if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		if got := permissionsSummary(firstSystem(provider.ChildCalls()[0])); got != "read" {
			t.Errorf("derived permissions summary = %q, want read (delegate_task denied)", got)
		}
	})
}

// permissionsSummary extracts the {{permissions_summary}} substitution from a
// subagent system prompt.
func permissionsSummary(system string) string {
	const prefix = "Permissions: "
	i := strings.Index(system, prefix)
	if i < 0 {
		return ""
	}
	rest := system[i+len(prefix):]
	if j := strings.Index(rest, " —"); j >= 0 {
		return rest[:j]
	}
	return rest
}
