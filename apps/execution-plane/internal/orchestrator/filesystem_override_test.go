package orchestrator

import (
	"context"
	"strings"
	"testing"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/fakesystem"
)

// TestCompletionRequestFilesystemOverride verifies that a per-run
// CompletionRequest.Filesystem adapter is the one used by the turn's subagent
// knowledge tools, and that a nil Filesystem falls back to the adapter
// installed on the runtime with SetFilesystem. Both cases drive a full run
// where the child reads /MEMORY.md through the read tool; the tool result
// must come from the adapter that actually won the selection.
func TestCompletionRequestFilesystemOverride(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		override bool
		wantRead string
	}{
		{"request override", true, "override content"},
		{"runtime fallback", false, "base content"},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			team := testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true}))
			resolver := &fakeResolver{team: team, defaults: map[string]string{
				RoleOrchestrator: "orch-model",
				RoleSubagent:     "sub-model",
			}}
			provider := newFakeProvider(
				[]providerHandler{
					respond("", delegateCall("call_1", "Leggi memoria", "Leggi la memoria", "researcher", "", false)),
					respond("Fatto."),
				},
				[]providerHandler{
					respond("", ToolCall{ID: "tc_1", Name: "read", Arguments: `{"path":"/MEMORY.md"}`}),
					respond("Ho letto la memoria."),
				},
			)
			rt := newTestRuntime(resolver, provider)

			baseMem := fakesystem.NewMemory("wsp_base")
			if err := baseMem.Preseed(map[string][]byte{"/MEMORY.md": []byte("base content")}); err != nil {
				t.Fatalf("preseed base: %v", err)
			}
			rt.SetFilesystem(baseMem)

			req := testRequest("cht_1", testUser("Vai"))
			if tt.override {
				overrideMem := fakesystem.NewMemory("wsp_override")
				if err := overrideMem.Preseed(map[string][]byte{"/MEMORY.md": []byte("override content")}); err != nil {
					t.Fatalf("preseed override: %v", err)
				}
				req.Filesystem = overrideMem
			}
			buf := &EventBuffer{}

			completion, err := rt.ExecuteTurn(context.Background(), req, buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Status != StatusSucceeded {
				t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
			}

			completes := eventsOfType(buf.Events(), EventAgentToolComplete)
			if len(completes) != 1 {
				t.Fatalf("agent.tool.complete count = %d, want 1", len(completes))
			}
			if completes[0].Payload["is_error"] != false {
				t.Fatalf("agent.tool.complete is_error = %v, want false (read must succeed)", completes[0].Payload["is_error"])
			}
			result, _ := completes[0].Payload["result"].(string)
			if !strings.Contains(result, tt.wantRead) {
				t.Errorf("agent.tool.complete result = %q, want it to contain %q", result, tt.wantRead)
			}
		})
	}
}
