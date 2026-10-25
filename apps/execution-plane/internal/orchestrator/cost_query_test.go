package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type costDecisionsProvider func(context.Context, decisions.Request) (decisions.Response, error)

func (f costDecisionsProvider) Decide(ctx context.Context, request decisions.Request) (decisions.Response, error) {
	return f(ctx, request)
}

func TestChildQueryCostAttributionAndDeterministicToolZero(t *testing.T) {
	t.Setenv("TOOL_CALL_USD", "0")
	for _, tc := range []struct {
		name, price          string
		empty, fail          bool
		wantQuery, wantChild any
	}{
		{"priced", "0.125", false, false, 0.125, 0.155},
		{"missing", "", false, false, nil, nil},
		{"reportedzero", "0", false, false, float64(0), 0.03},
		{"partialfailure", "0.125", false, true, 0.125, 0.155},
		{"unknownfailure", "", false, true, nil, nil},
		{"emptycatalog", "", true, false, float64(0), 0.03},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := newFakeProvider([]providerHandler{
				respondUsageCost("", 1, 1, 0.1, delegateCall("delegate", "lookup", "search wiki", "researcher", "", false)),
				respondUsageCost("done", 1, 1, 0.2),
			}, []providerHandler{
				respondUsageCost("", 1, 1, 0.01, ToolCall{ID: "query", Name: "wiki_query_category_index", Arguments: `{"category_id":"cat","query":"question"}`}, ToolCall{ID: "list", Name: "wiki_list_categories", Arguments: `{}`}),
				respondUsageCost("done", 1, 1, 0.02),
			})
			decisionsCalls := 0
			classifier := &wiki.Classifier{Provider: costDecisionsProvider(func(ctx context.Context, request decisions.Request) (decisions.Response, error) {
				decisionsCalls++
				scope, ok := usage.FromContext(ctx)
				if !ok || scope.AgentID != "agt_researcher" || scope.OriginType != "turn" || scope.ChatID != "chat" || scope.Purpose != "category_query" || scope.ClaimToken != "liveclaim" || scope.ClaimFence != 7 {
					t.Error("lost Decisions attribution", scope)
				}
				p := 1.0
				response := decisions.Response{Model: decisions.Model, Answers: map[string]decisions.Answer{"entry": {Type: "noul", Noul: &p}}}
				response.Usage.Cost = json.Number(tc.price)
				if tc.fail {
					return response, errors.New("partial provider failure")
				}
				return response, nil
			})}
			domain := ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, action string, args, output any) error {
				var result any
				switch action {
				case "list_categories":
					result = wiki.Categories{Categories: []wiki.Category{{ID: "cat"}}, Revision: 1}
				case "get_category_index":
					entries := []wiki.Entry{{ID: "entry", Type: "raw", TargetID: "file"}}
					if tc.empty {
						entries = nil
					}
					result = wiki.Index{Entries: entries, TotalCount: len(entries), ReturnedCount: len(entries), Revision: 1, IsComplete: true}
				default:
					return errors.New("unexpected domain action")
				}
				encoded, err := json.Marshal(result)
				if err != nil {
					return err
				}
				return json.Unmarshal(encoded, output)
			})
			perms := PermissionSet{"read": true}
			rt := newTestRuntime(&fakeResolver{team: testTeam(perms, member("researcher", perms)), defaults: map[string]string{RoleOrchestrator: "root", RoleSubagent: "child"}}, provider)
			rt.SetWiki(&wiki.Service{Domain: domain, Classifier: classifier, QueryThreshold: 0.5})
			request := testRequest("chat", testUser("lookup"))
			request.Claim = &completions.Claim{Token: "liveclaim", Fence: 7}
			buffer := &EventBuffer{}
			result, err := rt.ExecuteTurn(context.Background(), request, buffer)
			if err != nil {
				t.Fatal(err)
			}
			assertCost := func(got, want any) {
				t.Helper()
				if want == nil {
					if got != nil {
						t.Fatal("expected unknown cost", got)
					}
					return
				}
				number, ok := got.(float64)
				if !ok || math.Abs(number-want.(float64)) > 1e-9 {
					t.Fatal(got, want)
				}
			}
			done := eventsOfType(buffer.Events(), EventAgentDone)
			if len(done) != 2 {
				t.Fatal(done)
			}
			for _, event := range done {
				want := tc.wantChild
				if event.Agent.ParentID == "" {
					want = 0.3
				}
				assertCost(event.Payload["usage"].(map[string]any)["cost_usd"], want)
			}
			tools := eventsOfType(buffer.Events(), EventAgentToolComplete)
			if len(tools) != 2 {
				t.Fatal(tools)
			}
			names := map[any]any{}
			for _, event := range eventsOfType(buffer.Events(), EventAgentToolStart) {
				names[event.Payload["call_id"]] = event.Payload["tool_name"]
			}
			for _, event := range tools {
				want := any(float64(0))
				if names[event.Payload["call_id"]] == "wiki_query_category_index" {
					want = tc.wantQuery
				}
				assertCost(event.Payload["usage"].(map[string]any)["cost_usd"], want)
			}
			if result.CostUnknown != (tc.wantChild == nil) || decisionsCalls != map[bool]int{true: 0, false: 1}[tc.empty] {
				t.Fatal(result.CostUnknown, decisionsCalls)
			}
		})
	}
}
