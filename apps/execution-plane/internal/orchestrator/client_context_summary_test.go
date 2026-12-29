package orchestrator

import (
	"strings"
	"testing"
)

func TestClientContextSummaryToolFreeBudgetAndNoCompaction(t *testing.T) {
	perms := PermissionSet{}
	for _, p := range []string{"read", "list", "stat", "write", "write_skills", "delete_file", "execute", "calculator", "websearch", "webfetch", "unit_converter", "generate_image", "register_artifact", "cron", "set_chat_title"} {
		perms[p] = false
	}
	team := testTeam(perms)
	team.Orchestrator.SystemPrompt = "summary engine"
	res := &fakeResolver{contextWindow: 128000, team: team, defaults: map[string]string{RoleOrchestrator: "orch-model"}}
	for _, tc := range []struct {
		name    string
		message string
		reply   providerHandler
		allowed bool
		calls   int
	}{
		{"tool-free", strings.Repeat("sample text ", 1000), respond("summary"), true, 1},
		{"budget exceeded", strings.Repeat("sample text ", 100000), respond("must not run"), false, 0},
		{"unsolicited tool", "summarize", respond("", ToolCall{ID: "bad", Name: "execute", Arguments: `{}`}), false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := newFakeProvider([]providerHandler{tc.reply}, []providerHandler{tc.reply})
			rt := newTestRuntime(res, provider)
			rt.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .00001})
			req := testRequest("cht_summary", testUser(tc.message))
			req.ExactModel = true
			req.RequestedModel = "orch-model"
			req.ContextSummary = true
			buf := &EventBuffer{}
			_, err := rt.ExecuteTurn(testCtx(t), req, buf)
			if (err == nil) != tc.allowed {
				t.Fatalf("summary allowed=%v error=%v", tc.allowed, err)
			}
			calls := provider.Calls()
			if len(calls) != tc.calls {
				t.Fatalf("calls %d want %d", len(calls), tc.calls)
			}
			for _, c := range calls {
				if len(c.tools) != 0 || len(c.messages) != 2 || c.messages[1].Content != tc.message {
					t.Fatal("wrong provider transcript")
				}
			}
			if len(eventsOfType(buf.Events(), EventAgentContextCompacting)) != 0 {
				t.Fatal("summary compounded")
			}
		})
	}
}
