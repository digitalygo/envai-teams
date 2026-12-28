package orchestrator

import (
	"context"
	"math"
	"testing"
)

type chatCompactionResolver struct {
	*fakeResolver
	overrides map[string]*float64
}

func (r *chatCompactionResolver) ResolveTeam(ctx context.Context, project, workspace, chat string) (TeamDefinition, error) {
	team, err := r.fakeResolver.ResolveTeam(ctx, project, workspace, chat)
	team.ChatCompactionThreshold = r.overrides[chat]
	return team, err
}

func TestChatCompactionOverrideUsesSameWindowAndDoesNotLeakAcrossTurns(t *testing.T) {
	rt, provider, _ := newCompactRuntime(t, 100, .65, respond("summary"))
	provider.parentHandlers = []providerHandler{respond("final"), respond("final"), respond("final"), respond("final"), respond("final")}
	provider.childHandlers = []providerHandler{respond("summary"), respond("summary"), respond("summary")}
	threshold := .95
	resolver := &chatCompactionResolver{fakeResolver: rt.resolver.(*fakeResolver), overrides: map[string]*float64{"cht_pi": &threshold}}
	rt.resolver = resolver

	for _, tc := range []struct {
		chat    string
		chars   int
		want    int
		trigger int
	}{
		{"cht_pi", 100, 0, 0},
		{"cht_inherited", 100, 1, 65},
		{"cht_pi", 120, 1, 95},
		{"cht_other", 60, 0, 0},
	} {
		buf := &EventBuffer{}
		req := testRequest(tc.chat, longMessage("user", "a", tc.chars), longMessage("assistant", "b", tc.chars), longMessage("user", "c", tc.chars))
		if _, err := rt.ExecuteTurn(testCtx(t), req, buf); err != nil {
			t.Fatal(err)
		}
		events := eventsOfType(buf.Events(), EventAgentContextCompacting)
		if len(events) != tc.want {
			t.Fatalf("%s: got %d compaction events, want %d", tc.chat, len(events), tc.want)
		}
		if tc.want != 0 && (events[0].Payload["threshold_tokens"] != tc.trigger || events[0].Payload["window_tokens"] != 100) {
			t.Fatalf("%s: unexpected event %v", tc.chat, events[0].Payload)
		}
	}
	if rt.compactionConfig().Threshold != .65 {
		t.Fatal("chat override changed global configuration")
	}
	delete(resolver.overrides, "cht_pi")
	buf := &EventBuffer{}
	req := testRequest("cht_pi", longMessage("user", "a", 100), longMessage("assistant", "b", 100), longMessage("user", "c", 100))
	if _, err := rt.ExecuteTurn(testCtx(t), req, buf); err != nil {
		t.Fatal(err)
	}
	events := eventsOfType(buf.Events(), EventAgentContextCompacting)
	if len(events) != 1 || events[0].Payload["threshold_tokens"] != 65 {
		t.Fatalf("null reset did not inherit global: %v", events)
	}
}

func TestChatCompactionOverridePreservesDisabledAndInvalidValues(t *testing.T) {
	fallback := CompactionConfig{ContextWindowTokens: 100, Threshold: .65}
	for _, bad := range []float64{0, -.1, 1.01, math.NaN(), math.Inf(1)} {
		if cfg := fallback.forChat(&bad); cfg != fallback {
			t.Fatalf("invalid override changed configuration: %+v", cfg)
		}
	}
	override := .95
	if cfg := (CompactionConfig{}).forChat(&override); cfg.Enabled() {
		t.Fatal("override activated disabled compaction")
	}
	atLimit := 1.0
	if cfg := fallback.forChat(&atLimit); cfg.Threshold != 1 || cfg.ContextWindowTokens != 100 {
		t.Fatalf("upper endpoint invalid: %+v", cfg)
	}
}
