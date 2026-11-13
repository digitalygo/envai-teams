package orchestrator

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

type strictModelResolver struct {
	*fakeResolver
	available       map[string]bool
	availabilityErr error
	checked         []string
	legacyCalls     int
}

func (r *strictModelResolver) ModelAvailable(_ context.Context, model string) (bool, error) {
	r.checked = append(r.checked, model)
	return r.available[model], r.availabilityErr
}
func (r *strictModelResolver) ResolveOrchestratorModel(ctx context.Context, requested string, definition AgentDefinition) (string, error) {
	r.legacyCalls++
	return r.fakeResolver.ResolveOrchestratorModel(ctx, requested, definition)
}

func TestStrictRootModelSelectionBeforeInference(t *testing.T) {
	for _, tc := range []struct {
		name, requested, configured string
		available                   map[string]bool
		strict                      bool
		want                        string
		unavailable                 bool
	}{
		{name: "configured exact", configured: "owner-model", available: map[string]bool{"owner-model": true}, strict: true, want: "owner-model"},
		{name: "request overrides configured", requested: "requested-model", configured: "owner-model", available: map[string]bool{"requested-model": true}, strict: true, want: "requested-model"},
		{name: "unavailable configured", configured: "owner-model", strict: true, unavailable: true},
		{name: "unavailable request does not fall back to config", requested: "requested-model", configured: "owner-model", available: map[string]bool{"owner-model": true}, strict: true, unavailable: true},
		{name: "missing strict model does not use platform default", strict: true, unavailable: true},
		{name: "legacy default preserved", want: "default-model"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			team := testTeam(nil)
			team.Orchestrator.Model = tc.configured
			resolver := &strictModelResolver{fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "default-model"}}, available: tc.available}
			provider := newFakeProvider([]providerHandler{respond("done")}, nil)
			rt := newTestRuntime(resolver, provider)
			request := testRequest("cht_1", testUser("go"))
			request.StrictModel = tc.strict
			request.RequestedModel = tc.requested
			events := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), request, events)
			if tc.unavailable {
				if !errors.Is(err, ErrStrictModelUnavailable) || len(provider.Calls()) != 0 {
					t.Fatalf("err=%v calls=%d", err, len(provider.Calls()))
				}
				if completion.Status != StatusFailed {
					t.Fatalf("completion %+v", completion)
				}
				if len(eventsOfType(events.Events(), EventAgentStarted)) != 0 {
					t.Fatal("unavailable model started agent")
				}
				return
			}
			if err != nil || completion.Model != tc.want {
				t.Fatalf("completion %+v error=%v", completion, err)
			}
			calls := provider.ParentCalls()
			if len(calls) != 1 || calls[0].model != tc.want {
				t.Fatalf("provider calls %+v", calls)
			}
			if tc.strict && resolver.legacyCalls != 0 {
				t.Fatal("strict selection consulted fallback")
			}
			if !tc.strict && len(resolver.checked) != 0 {
				t.Fatal("legacy selection used strict path")
			}
			started := eventsOfType(events.Events(), EventAgentStarted)
			if len(started) != 1 || started[0].Payload["model"] != tc.want {
				t.Fatalf("started %+v", started)
			}
		})
	}
}

func TestStrictModelPreflightFailsClosedAndPropagatesCatalogErrors(t *testing.T) {
	team := testTeam(nil)
	team.Orchestrator.Model = "configured"
	base := &fakeResolver{team: team}
	if _, err := ResolveStrictOrchestratorModel(context.Background(), base, "", team.Orchestrator); !errors.Is(err, ErrStrictModelUnavailable) {
		t.Fatalf("missing verifier err=%v", err)
	}
	backendErr := errors.New("catalog down")
	resolver := &strictModelResolver{fakeResolver: base, availabilityErr: backendErr}
	rt := newTestRuntime(resolver, newFakeProvider(nil, nil))
	if _, err := rt.ValidateStrictOrchestratorModel(context.Background(), "u", "w", "c", ""); !errors.Is(err, backendErr) {
		t.Fatalf("backend err=%v", err)
	}
	resolver.availabilityErr = nil
	resolver.available = map[string]bool{"configured": true}
	if model, err := rt.ValidateStrictOrchestratorModel(context.Background(), "u", "w", "c", ""); err != nil || model != "configured" {
		t.Fatalf("model=%q err=%v", model, err)
	}
	base.teamErr = backendErr
	if _, err := rt.ValidateStrictOrchestratorModel(context.Background(), "u", "w", "c", ""); !errors.Is(err, backendErr) {
		t.Fatalf("team err=%v", err)
	}
}

func TestStrictModelUsesProductionAvailabilityWithoutFallback(t *testing.T) {
	for _, available := range []bool{false, true} {
		t.Run(map[bool]string{false: "unavailable", true: "available"}[available], func(t *testing.T) {
			mock := newStoreMock(t)
			query := expectQuery(mock, availableQuery).WithArgs("owner-configured-model")
			if available {
				query.WillReturnRows(pgxmock.NewRows(availCols).AddRow(1))
			} else {
				query.WillReturnError(pgx.ErrNoRows)
			}
			model, err := ResolveStrictOrchestratorModel(context.Background(), NewStore(mock), "", AgentDefinition{Model: "owner-configured-model"})
			if available {
				if err != nil || model != "owner-configured-model" {
					t.Fatalf("model=%q err=%v", model, err)
				}
			} else if !errors.Is(err, ErrStrictModelUnavailable) {
				t.Fatalf("err=%v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRootDoneExposesProviderReportedModelWithoutRejectingAliases(t *testing.T) {
	for _, reported := range []string{"provider/actual-revision", ""} {
		t.Run(reported, func(t *testing.T) {
			team := testTeam(nil)
			team.Orchestrator.Model = "configured-alias"
			resolver := &strictModelResolver{fakeResolver: &fakeResolver{team: team}, available: map[string]bool{"configured-alias": true}}
			provider := newFakeProvider([]providerHandler{func(ctx context.Context, call providerCall) (ProviderResponse, error) {
				response, err := respond("done")(ctx, call)
				response.Model = reported
				return response, err
			}}, nil)
			rt := newTestRuntime(resolver, provider)
			req := testRequest("cht_1", testUser("go"))
			req.StrictModel = true
			events := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), req, events)
			if err != nil {
				t.Fatal(err)
			}
			if completion.Model != "configured-alias" || completion.ReportedModel != reported {
				t.Fatalf("completion %+v", completion)
			}
			done := eventsOfType(events.Events(), EventAgentDone)
			if len(done) != 1 || done[0].Payload["requested_model"] != "configured-alias" {
				t.Fatalf("done %+v", done)
			}
			if reported == "" {
				if _, ok := done[0].Payload["model"]; ok {
					t.Fatal("invented provider-reported model")
				}
			} else if done[0].Payload["model"] != reported {
				t.Fatalf("done %+v", done)
			}
		})
	}
}

func TestExactRootModelRequiresRequestedID(t *testing.T) {
	resolver := &strictModelResolver{fakeResolver: &fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "default-model"}}}
	provider := newFakeProvider([]providerHandler{respond("done")}, nil)
	runtime := newTestRuntime(resolver, provider)
	request := testRequest("cht_1", testUser("go"))
	request.ExactModel = true
	events := &EventBuffer{}
	completion, err := runtime.ExecuteTurn(context.Background(), request, events)
	if err == nil || completion.Status != StatusFailed || len(provider.Calls()) != 0 || len(eventsOfType(events.Events(), EventAgentStarted)) != 0 {
		t.Fatalf("completion=%+v error=%v calls=%d", completion, err, len(provider.Calls()))
	}
}
