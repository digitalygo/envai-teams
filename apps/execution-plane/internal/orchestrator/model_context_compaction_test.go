package orchestrator

import (
	"context"
	"errors"
	"testing"
)

type resolverWithoutWindow struct {
	TeamResolver
}

func TestCompactionUsesSelectedModelWindowPerTurn(t *testing.T) {
	t.Setenv("CHAT_CONTEXT_WINDOW_TOKENS", "1")
	rt, provider, _ := newCompactRuntime(t, 130, .8, respond("summary"))
	provider.parentHandlers = []providerHandler{respond("final"), respond("final"), respond("final")}
	provider.childHandlers = []providerHandler{respond("summary"), respond("summary")}
	rt.resolver = &attachmentResolver{
		fakeResolver: rt.resolver.(*fakeResolver),
		windows:      map[string]int{"small": 100, "large": 1000},
	}
	for _, tc := range []struct {
		model string
		want  int
	}{{"small", 1}, {"large", 0}, {"small", 1}} {
		buf := &EventBuffer{}
		req := testRequest("cht_"+tc.model, longMessage("user", "a", 120), longMessage("assistant", "b", 120), longMessage("user", "c", 120))
		req.RequestedModel = tc.model
		if _, err := rt.ExecuteTurn(testCtx(t), req, buf); err != nil {
			t.Fatal(err)
		}
		events := eventsOfType(buf.Events(), EventAgentContextCompacting)
		if len(events) != tc.want {
			t.Fatalf("%s: got %d compactions, want %d", tc.model, len(events), tc.want)
		}
		if tc.want > 0 && (events[0].Payload["window_tokens"] != 100 || events[0].Payload["threshold_tokens"] != 80) {
			t.Fatalf("wrong model budget: %v", events[0].Payload)
		}
	}
	if len(provider.ParentCalls()) != 3 {
		t.Fatal("missing parent calls")
	}
	if rt.compactionConfig().ContextWindowTokens != 130 {
		t.Fatal("turn changed shared configuration")
	}
}

func TestMissingModelWindowRejectsBeforeProviderCall(t *testing.T) {
	for _, tc := range []struct {
		name        string
		window      int
		err         error
		unsupported bool
	}{
		{name: "absent resolver", unsupported: true},
		{name: "missing"},
		{name: "negative", window: -1},
		{name: "catalog error", err: errors.New("catalog unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, provider, _ := newCompactRuntime(t, 130, .8, respond("must not run"))
			base := rt.resolver.(*fakeResolver)
			if tc.unsupported {
				rt.resolver = resolverWithoutWindow{TeamResolver: base}
			} else {
				rt.resolver = &attachmentResolver{fakeResolver: base, windows: map[string]int{"orch-model": tc.window}, windowErr: tc.err}
			}
			if _, err := rt.ExecuteTurn(testCtx(t), testRequest("cht_1", testUser("hello")), &EventBuffer{}); err == nil {
				t.Fatal("unknown context window accepted")
			}
			if len(provider.Calls()) != 0 {
				t.Fatal("provider called without model budget")
			}
		})
	}
}

func TestAttachmentWindowIsNotCappedByLegacyConfiguration(t *testing.T) {
	rt, _, _ := newCompactRuntime(t, 128000, .8, nil)
	rt.resolver = &attachmentResolver{fakeResolver: rt.resolver.(*fakeResolver), windows: map[string]int{"large": 1000000}}
	window, err := rt.attachmentWindow(context.Background(), "large")
	if err != nil || window != 1000000 {
		t.Fatalf("window=%d err=%v", window, err)
	}
}
