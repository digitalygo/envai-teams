package orchestrator

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func costText(s string) *string { return &s }
func TestProviderCostStateMissingZeroPartialAndFrozen(t *testing.T) {
	for _, tc := range []struct {
		name              string
		observation       usage.CostObservation
		amount            float64
		unknown, observed bool
	}{
		{"missing", usage.CostObservation{Currency: "USD"}, 0, true, true},
		{"zero", usage.CostObservation{Amount: costText("0"), Currency: "USD"}, 0, false, true},
		{"priced", usage.CostObservation{Amount: costText("0.25"), Currency: "USD"}, 0.25, false, true},
		{"nonusd", usage.CostObservation{Amount: costText("1"), Currency: "EUR"}, 0, true, true},
		{"invalid", usage.CostObservation{Amount: costText("bad"), Currency: "USD"}, 0, true, true},
		{"nan", usage.CostObservation{Amount: costText("NaN"), Currency: "USD"}, 0, true, true},
		{"negative", usage.CostObservation{Amount: costText("-1"), Currency: "USD"}, 0, true, true},
		{"notinvoked", usage.CostObservation{NotInvoked: true}, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &providerCostState{}
			s.BeginCost()(tc.observation)
			amount, unknown, observed := s.freeze()
			if amount != tc.amount || unknown != tc.unknown || observed != tc.observed {
				t.Fatal(amount, unknown, observed)
			}
		})
	}
	s := &providerCostState{}
	finish := s.BeginCost()
	amount, unknown, observed := s.freeze()
	if amount != 0 || !unknown || !observed {
		t.Fatal(amount, unknown, observed)
	}
	finish(usage.CostObservation{Amount: costText("2"), Currency: "USD"})
	s.BeginCost()(usage.CostObservation{Amount: costText("3"), Currency: "USD"})
	if amount, unknown, observed = s.freeze(); amount != 0 || !unknown || !observed {
		t.Fatal("frozen cost changed", amount, unknown, observed)
	}
	s = &providerCostState{}
	s.BeginCost()(usage.CostObservation{Amount: costText("1e308"), Currency: "USD"})
	s.BeginCost()(usage.CostObservation{Amount: costText("1e308"), Currency: "USD"})
	if _, unknown, _ = s.freeze(); !unknown {
		t.Fatal("overflow exposed as total")
	}
	if o := providerCostObservation(ProviderResponse{}, usage.ErrUntracked); !o.NotInvoked {
		t.Fatal(o)
	}
	if o := providerCostObservation(ProviderResponse{CostPresent: true}, nil); o.Amount == nil || *o.Amount != "0" {
		t.Fatal(o)
	}
	if o := providerCostObservation(ProviderResponse{}, nil); o.Amount != nil {
		t.Fatal("missing default became zero")
	}
}

func TestRuntimeAgentOwnCostsPreserveMissingPriceAndPartialFailure(t *testing.T) {
	t.Setenv("TOOL_CALL_USD", "0")
	for _, tc := range []struct {
		name     string
		response ProviderResponse
		err      error
		want     any
	}{
		{"missing", ProviderResponse{Message: AssistantMessage{Content: "done"}, PromptTokens: 3, CompletionTokens: 2}, nil, nil},
		{"reportedzero", ProviderResponse{Message: AssistantMessage{Content: "done"}, PromptTokens: 3, CompletionTokens: 2, CostPresent: true}, nil, float64(0)},
		{"partialfailure", ProviderResponse{PromptTokens: 3, CompletionTokens: 2, CostPresent: true, CostUSD: 0.25}, errors.New("partial transport failure"), 0.25},
		{"unknownfailure", ProviderResponse{PromptTokens: 3, CompletionTokens: 2}, errors.New("unknown transport failure"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := newFakeProvider([]providerHandler{func(context.Context, providerCall) (ProviderResponse, error) { return tc.response, tc.err }}, nil)
			rt := newTestRuntime(&fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
			buffer := &EventBuffer{}
			_, _ = rt.ExecuteTurn(context.Background(), testRequest("chat", testUser("test")), buffer)
			done := eventsOfType(buffer.Events(), EventAgentDone)
			if len(done) != 1 {
				t.Fatal(done)
			}
			agentUsage := done[0].Payload["usage"].(map[string]any)
			if agentUsage["cost_usd"] != tc.want || agentUsage["input_tokens"] != 3 || agentUsage["output_tokens"] != 2 {
				t.Fatal(agentUsage)
			}
			terminal := EventTurnCompleted
			if tc.err != nil {
				terminal = EventTurnFailed
			}
			event, ok := lastEventOfType(buffer.Events(), terminal)
			if !ok || event.Payload["cost"] != tc.want {
				t.Fatal(event.Payload)
			}
		})
	}
}

type orderedUsageReporter struct{ read bool }

func (r *orderedUsageReporter) CloseScope(context.Context, usage.Scope) error { return nil }
func (r *orderedUsageReporter) Summary(context.Context, usage.Scope) (usage.Summary, error) {
	r.read = true
	return usage.Summary{Status: "complete", Basis: "reported", ScopeStatus: "closed", Revision: 2, AsOf: time.Now().UTC(), InvocationCount: 3, Totals: []usage.Money{{Currency: "USD", Amount: "5.00000000"}}}, nil
}
func TestRootOwnCostNeverUsesAuthoritativeWholeTurnTotal(t *testing.T) {
	t.Setenv("TOOL_CALL_USD", "0")
	provider := newFakeProvider([]providerHandler{respondUsageCost("", 1, 1, 0.1, delegateCall("d", "work", "work", "researcher", "", false)), respondUsageCost("done", 1, 1, 0.2)}, []providerHandler{respondUsageCost("done", 1, 1, 0.4)})
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "root", RoleSubagent: "child"}}, provider)
	reporter := &orderedUsageReporter{}
	rt.SetUsageReporter(reporter)
	buffer := &EventBuffer{}
	sink := EventSinkFunc(func(ctx context.Context, event Event) error {
		if event.Type == EventAgentDone && event.Agent.ParentID == "" && !reporter.read {
			t.Error("root done emitted before authoritative accounting snapshot")
		}
		return buffer.Emit(ctx, event)
	})
	result, err := rt.ExecuteTurn(context.Background(), testRequest("chat", testUser("test")), sink)
	if err != nil {
		t.Fatal(err)
	}
	if result.CostUSD != 5 {
		t.Fatal(result.CostUSD)
	}
	for _, event := range eventsOfType(buffer.Events(), EventAgentDone) {
		got := event.Payload["usage"].(map[string]any)["cost_usd"].(float64)
		want := 0.4
		if event.Agent.ParentID == "" {
			want = 0.3
		}
		if math.Abs(got-want) > 1e-9 {
			t.Fatal(event.Agent, got, want)
		}
	}
}
