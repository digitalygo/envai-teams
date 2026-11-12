package orchestrator

import (
	"os"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

func TestNewRuntimeCompactionThresholdFromEnv(t *testing.T) {
	for _, tc := range []struct {
		name      string
		value     string
		unset     bool
		threshold float64
	}{
		{name: "unset", unset: true, threshold: 0.8},
		{name: "empty", value: "", threshold: 0.8},
		{name: "explicit default", value: "0.8", threshold: 0.8},
		{name: "override", value: "0.65", threshold: 0.65},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHAT_CONTEXT_WINDOW_TOKENS", "130")
			t.Setenv("CHAT_COMPACTION_THRESHOLD", tc.value)
			if tc.unset {
				if err := os.Unsetenv("CHAT_COMPACTION_THRESHOLD"); err != nil {
					t.Fatal(err)
				}
			}
			rt := NewRuntime(nil, nil, subagent.Config{})
			got := rt.compactionConfig()
			if got.ContextWindowTokens != 0 || got.Threshold != tc.threshold || !got.Enabled() {
				t.Errorf("compaction config = %+v, want unresolved window and threshold %v enabled", got, tc.threshold)
			}
		})
	}
}

func TestEnvCompactionThresholdChangesTrigger(t *testing.T) {
	for _, tc := range []struct {
		threshold string
		want      int
	}{
		{threshold: "0.8", want: 0},
		{threshold: "0.65", want: 1},
	} {
		t.Run(tc.threshold, func(t *testing.T) {
			t.Setenv("CHAT_CONTEXT_WINDOW_TOKENS", "130")
			t.Setenv("CHAT_COMPACTION_THRESHOLD", tc.threshold)
			team := testTeam(nil)
			resolver := &fakeResolver{contextWindow: 130, team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
			provider := newFakeProvider(
				[]providerHandler{respondUsage("final answer", 5, 3)},
				[]providerHandler{respondUsage("compact summary", 2, 1)},
			)
			rt := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
			buf := &EventBuffer{}
			_, err := rt.ExecuteTurn(testCtx(t), testRequest("cht_1", longMessage("user", "a", 120), longMessage("assistant", "b", 120), longMessage("user", "c", 120)), buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if got := len(eventsOfType(buf.Events(), EventAgentContextCompacted)); got != tc.want {
				t.Errorf("compacted events = %d, want %d", got, tc.want)
			}
		})
	}
}
