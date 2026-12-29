package orchestrator

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/pashagolub/pgxmock/v4"
)

func TestSupportedReasoningEffortsAuthoritativeCatalog(t *testing.T) {
	for _, tc := range []struct {
		name, parameters, metadata string
		want                       []string
	}{
		{"deepseek", `["tools","reasoning"]`, `{"mandatory":false,"supported_efforts":["max","high","low","none"],"default_effort":"high"}`, []string{"max", "high", "low", "none"}},
		{"mandatory", `["tools","reasoning"]`, `{"mandatory":true,"supported_efforts":["high","none"]}`, []string{"high"}},
		{"unknown mandatory allowed", `["reasoning"]`, `{"supported_efforts":["low"]}`, []string{"low"}},
		{"generic absent", `["tools"]`, `{"supported_efforts":["high"]}`, nil},
		{"malformed params", `["reasoning",null]`, `{"supported_efforts":["high"]}`, nil},
		{"no levels", `["reasoning"]`, `{}`, nil},
		{"unknown levels", `["reasoning"]`, `{"supported_efforts":["high","future"]}`, nil},
		{"duplicate", `["reasoning"]`, `{"supported_efforts":["high","high"]}`, nil},
		{"nonstring", `["reasoning"]`, `{"supported_efforts":["high",null]}`, nil},
		{"malformed mandatory", `["reasoning"]`, `{"mandatory":null,"supported_efforts":["high"]}`, nil},
		{"not inferred default", `["reasoning"]`, `{"default_effort":"high"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := supportedReasoningEfforts([]byte(tc.parameters), []byte(tc.metadata)); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestStoreReasoningSelection(t *testing.T) {
	for _, tc := range []struct {
		effort    string
		available bool
		metadata  string
		want      error
	}{
		{"high", true, `{"supported_efforts":["high","none"]}`, nil},
		{"none", true, `{"supported_efforts":["high","none"]}`, nil},
		{"none", true, `{"mandatory":true,"supported_efforts":["high","none"]}`, ErrReasoningEffortUnsupported},
		{"medium", true, `{"supported_efforts":["high","none"]}`, ErrReasoningEffortUnsupported},
		{"default", true, `null`, nil},
		{"high", false, `{"supported_efforts":["high"]}`, ErrModelUnavailable},
	} {
		t.Run(tc.effort+tc.metadata, func(t *testing.T) {
			mock := newStoreMock(t)
			rows := pgxmock.NewRows([]string{"upstream_available", "sunset_passed", "supported_parameters", "reasoning"}).AddRow(tc.available, false, []byte(`["reasoning"]`), []byte(tc.metadata))
			expectQuery(mock, reasoningSelectionQuery).WithArgs("vendor/model").WillReturnRows(rows)
			if err := NewStore(mock).ValidateReasoningEffort(context.Background(), "vendor/model", tc.effort); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type reasoningFixtureResolver struct{ *fakeResolver }

func (r *reasoningFixtureResolver) ValidateReasoningEffort(_ context.Context, model, effort string) error {
	if model == "vendor/model" && (effort == "none" || effort == "high" || effort == "default") {
		return nil
	}
	return ErrReasoningEffortUnsupported
}

// Exercise the real runtime parent/child loop and the same wire request builder
// used by OpenRouter, ensuring the override remains fixed during tool continuation.
func TestRootReasoningEffortPinnedAcrossCallsAndChildIsolation(t *testing.T) {
	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.Config = map[string]any{"reasoning_effort": "low"}
	team.Members[0].Agent.Config = map[string]any{"reasoning_effort": "medium"}
	resolver := &reasoningFixtureResolver{&fakeResolver{team: team}}
	check := func(want string, next providerHandler) providerHandler {
		return func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			t.Helper()
			if got := usage.ReasoningEffortFromContext(ctx); got != want {
				t.Errorf("effort=%q want %q", got, want)
			}
			wire, err := buildWireChatRequestWithFilesAndPolicy(ctx, nil, call.model, call.messages, call.tools, false, openrouter.Policy())
			if err != nil {
				return ProviderResponse{}, err
			}
			if want == "default" {
				if wire.Reasoning != nil {
					t.Errorf("default sent explicit reasoning %+v", wire.Reasoning)
				}
			} else if wire.Reasoning == nil || wire.Reasoning.Effort != want || wire.Provider.RequireParameters == nil || !*wire.Provider.RequireParameters {
				t.Errorf("wire did not require exact effort %s: %+v", want, wire.Reasoning)
			}
			return next(ctx, call)
		}
	}
	provider := newFakeProvider([]providerHandler{
		check("none", respond("", delegateCall("call_1", "Research", "Read", "researcher", "", false))),
		check("none", respond("Finished")),
		check("default", respond("Default")),
		check("low", respond("Inherited")),
	}, []providerHandler{check("medium", respond("Found"))})
	rt := newTestRuntime(resolver, NewOpenRouterModelRouter(provider))
	for _, effort := range []string{"none", "default", ""} {
		req := testRequest("cht_1", testUser("Check fixture"))
		req.RequestedModel = "vendor/model"
		req.ExactModel = true
		req.ReasoningEffort = effort
		events := &EventBuffer{}
		completion, err := rt.ExecuteTurn(context.Background(), req, events)
		if err != nil || completion.Status != StatusSucceeded {
			t.Fatalf("effort %q status %s err %v", effort, completion.Status, err)
		}
		started := eventsOfType(events.Events(), EventTurnStarted)[0].Payload
		terminal := eventsOfType(events.Events(), EventTurnCompleted)[0].Payload
		for _, payload := range []map[string]any{started, terminal} {
			value, present := payload["reasoning_effort"]
			if effort == "" {
				if present {
					t.Fatal("legacy echo invented")
				}
			} else if value != effort {
				t.Fatalf("effort echo=%v want %v", value, effort)
			}
		}
	}
}

func TestRootReasoningRejectsUnsupportedRoutesBeforeModelCall(t *testing.T) {
	team := testTeam(nil, member("researcher", nil))
	resolver := &reasoningFixtureResolver{&fakeResolver{team: team}}
	provider := newFakeProvider(nil, nil)
	router := NewOpenRouterModelRouter(provider)
	if err := router.RegisterAdapter("other", provider); err != nil {
		t.Fatal(err)
	}
	if err := router.RegisterRoute("vendor/other", "other", "vendor/other"); err != nil {
		t.Fatal(err)
	}
	rt := newTestRuntime(resolver, router)
	for _, tc := range []struct{ model, effort string }{{"vendor/model", "medium"}, {"vendor/other", "high"}} {
		req := testRequest("cht_1", testUser("Check fixture"))
		req.RequestedModel = tc.model
		req.ExactModel = true
		req.ReasoningEffort = tc.effort
		events := &EventBuffer{}
		completion, err := rt.ExecuteTurn(context.Background(), req, events)
		if !errors.Is(err, ErrReasoningEffortUnsupported) || completion.Status != StatusFailed || len(provider.ParentCalls()) != 0 {
			t.Fatalf("unsupported effort: status=%s err=%v provider calls=%d", completion.Status, err, len(provider.ParentCalls()))
		}
	}
}
