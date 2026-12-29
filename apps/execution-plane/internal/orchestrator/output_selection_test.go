package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/pashagolub/pgxmock/v4"
)

func TestStoreOutputSelectionUsesAuthoritativeCap(t *testing.T) {
	for _, tc := range []struct {
		name, parameters  string
		available, sunset bool
		limit             sql.NullInt64
		cap               int
		want              error
	}{
		{"max", `["max_tokens","tools"]`, true, false, sql.NullInt64{Int64: 4096, Valid: true}, 4096, nil},
		{"below", `["max_tokens"]`, true, false, sql.NullInt64{Int64: 4096, Valid: true}, 1, nil},
		{"above", `["max_tokens"]`, true, false, sql.NullInt64{Int64: 4096, Valid: true}, 4097, ErrMaxOutputTokensUnsupported},
		{"unknown limit", `["max_tokens"]`, true, false, sql.NullInt64{}, 1, ErrMaxOutputTokensUnsupported},
		{"zero limit", `["max_tokens"]`, true, false, sql.NullInt64{Valid: true}, 1, ErrMaxOutputTokensUnsupported},
		{"unknown parameters", `null`, true, false, sql.NullInt64{Int64: 4096, Valid: true}, 1, ErrMaxOutputTokensUnsupported},
		{"unsupported parameters", `["reasoning"]`, true, false, sql.NullInt64{Int64: 4096, Valid: true}, 1, ErrMaxOutputTokensUnsupported},
		{"malformed parameters", `["max_tokens",null]`, true, false, sql.NullInt64{Int64: 4096, Valid: true}, 1, ErrMaxOutputTokensUnsupported},
		{"unavailable", `["max_tokens"]`, false, false, sql.NullInt64{Int64: 4096, Valid: true}, 1, ErrModelUnavailable},
		{"sunset", `["max_tokens"]`, true, true, sql.NullInt64{Int64: 4096, Valid: true}, 1, ErrModelUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newStoreMock(t)
			expectQuery(mock, outputSelectionQuery).WithArgs("vendor/model").WillReturnRows(pgxmock.NewRows([]string{"upstream_available", "sunset_passed", "supported_parameters", "max_completion_tokens"}).AddRow(tc.available, tc.sunset, []byte(tc.parameters), tc.limit))
			if err := NewStore(mock).ValidateMaxOutputTokens(context.Background(), "vendor/model", tc.cap); !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type outputFixtureResolver struct{ *fakeResolver }

func (*outputFixtureResolver) ValidateMaxOutputTokens(_ context.Context, model string, cap int) error {
	if model == "vendor/model" && cap > 0 && cap <= 4096 {
		return nil
	}
	return ErrMaxOutputTokensUnsupported
}

func TestRootOutputCapPinnedAcrossCallsAndChildIsolation(t *testing.T) {
	team := testTeam(nil, member("researcher", nil))
	resolver := &outputFixtureResolver{&fakeResolver{team: team}}
	check := func(want int, next providerHandler) providerHandler {
		return func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			if got := maxOutputTokensFromContext(ctx); got != want {
				t.Errorf("cap=%d want %d", got, want)
			}
			wire, err := buildWireChatRequestWithFilesAndPolicy(ctx, nil, call.model, call.messages, call.tools, false, openrouter.Policy())
			if err != nil {
				return ProviderResponse{}, err
			}
			if wire.MaxTokens != want || (want > 0 && (wire.Provider.RequireParameters == nil || !*wire.Provider.RequireParameters)) {
				t.Errorf("wire=%+v want=%d", wire, want)
			}
			return next(ctx, call)
		}
	}
	provider := newFakeProvider([]providerHandler{
		check(128, respond("", delegateCall("call_1", "Research", "Read", "researcher", "", false))),
		check(128, respond("Finished")),
		check(0, respond("Uncapped")),
	}, []providerHandler{check(0, respond("Found"))})
	rt := newTestRuntime(resolver, NewOpenRouterModelRouter(provider))
	for _, cap := range []int{128, 0} {
		req := testRequest("cht_1", testUser("Check fixture"))
		req.RequestedModel = "vendor/model"
		req.ExactModel = true
		req.MaxOutputTokens = cap
		events := &EventBuffer{}
		completion, err := rt.ExecuteTurn(context.Background(), req, events)
		if err != nil || completion.Status != StatusSucceeded {
			t.Fatalf("cap %d status %s err %v", cap, completion.Status, err)
		}
		for _, kind := range []string{EventTurnStarted, EventAgentStarted, EventTurnCompleted, EventAgentDone} {
			for _, event := range eventsOfType(events.Events(), kind) {
				key := "max_output_tokens"
				if kind == EventAgentDone {
					key = "requested_max_output_tokens"
				}
				value, present := event.Payload[key]
				isChild := event.Agent != nil && event.Agent.ParentID != ""
				if cap == 0 || isChild {
					if present {
						t.Fatalf("legacy/child echo invented: %v", event)
					}
				} else if value != cap {
					t.Fatalf("cap event %s=%v want %d", kind, value, cap)
				}
			}
		}
	}
}

func TestRootOutputRejectsUnsupportedRoutesBeforeModelCall(t *testing.T) {
	team := testTeam(nil, member("researcher", nil))
	resolver := &outputFixtureResolver{&fakeResolver{team: team}}
	provider := newFakeProvider(nil, nil)
	router := NewOpenRouterModelRouter(provider)
	if err := router.RegisterAdapter("other", provider); err != nil {
		t.Fatal(err)
	}
	if err := router.RegisterRoute("vendor/other", "other", "vendor/other"); err != nil {
		t.Fatal(err)
	}
	rt := newTestRuntime(resolver, router)
	for _, tc := range []struct {
		model string
		cap   int
	}{{"vendor/model", 4097}, {"vendor/other", 10}} {
		req := testRequest("cht_1", testUser("Check fixture"))
		req.RequestedModel = tc.model
		req.ExactModel = true
		req.MaxOutputTokens = tc.cap
		completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
		if !errors.Is(err, ErrMaxOutputTokensUnsupported) || completion.Status != StatusFailed || len(provider.ParentCalls()) != 0 {
			t.Fatalf("status=%s err=%v calls=%d", completion.Status, err, len(provider.ParentCalls()))
		}
	}
}

func TestOpenRouterExplicitOutputCapHTTPWire(t *testing.T) {
	for _, cap := range []int{512, 0} {
		for _, stream := range []bool{false, true} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				value, exists := body["max_tokens"]
				if cap == 0 {
					if exists {
						t.Errorf("legacy wire carries cap: %v", value)
					}
				} else {
					if value != float64(cap) {
						t.Errorf("cap: %v != %d", value, cap)
					}
					provider := body["provider"].(map[string]any)
					if provider["require_parameters"] != true {
						t.Errorf("missing required parameters: %v", provider)
					}
				}
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = w.Write([]byte("data: {\"id\":\"gen_1\",\"model\":\"m-test\",\"choices\":[{\"delta\":{\"content\":\"ciao\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
				} else {
					_, _ = w.Write([]byte(chatOKBody))
				}
			}))
			provider := NewOpenRouterClient("synthetic-key", server.URL)
			ctx := context.Background()
			if cap > 0 {
				ctx = withMaxOutputTokens(ctx, cap)
			}
			var err error
			if stream {
				_, err = provider.ChatStream(ctx, "vendor/model", []Message{testUser("go")}, nil, nil)
			} else {
				_, err = provider.Chat(ctx, "vendor/model", []Message{testUser("go")}, nil)
			}
			server.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestOutputCapIncompleteProviderResponseDoesNotRetryOrExecuteTool(t *testing.T) {
	team := testTeam(nil, member("researcher", nil))
	resolver := &outputFixtureResolver{&fakeResolver{team: team}}
	provider := newFakeProvider([]providerHandler{
		func(_ context.Context, _ providerCall) (ProviderResponse, error) {
			return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "partial", ToolCalls: []ToolCall{delegateCall("call_1", "Research", "Read", "researcher", "", false)}}, CompletionTokens: 128, CostUSD: 0.25, outputCapIncomplete: true}, nil
		},
	}, nil)
	rt := newTestRuntime(resolver, NewOpenRouterModelRouter(provider))
	req := testRequest("cht_1", testUser("Check fixture"))
	req.RequestedModel = "vendor/model"
	req.ExactModel = true
	req.MaxOutputTokens = 128
	events := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), req, events)
	if !errors.Is(err, ErrMaxOutputTokensIncomplete) || completion.Status != StatusFailed || len(provider.ParentCalls()) != 1 || len(provider.ChildCalls()) != 0 {
		t.Fatalf("status=%s err=%v parent=%d child=%d", completion.Status, err, len(provider.ParentCalls()), len(provider.ChildCalls()))
	}
	terminal := eventsOfType(events.Events(), EventTurnFailed)
	if len(terminal) != 1 || terminal[0].Payload["code"] != "max_output_tokens_incomplete" || terminal[0].Payload["max_output_tokens"] != 128 {
		t.Fatalf("terminal=%v", terminal)
	}
	if completion.Usage.CompletionTokens != 128 || completion.Usage.CostUSD != 0.25 {
		t.Fatalf("usage lost: %+v", completion.Usage)
	}
}

func TestOpenRouterExplicitOutputCapIncompleteHTTPWire(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, reason := range []string{"length", "stop", ""} {
			for _, cap := range []int{128, 0} {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
						_, _ = w.Write([]byte("data: {\"id\":\"gen_1\",\"model\":\"m-test\",\"choices\":[{\"delta\":{\"content\":\"partial\"},\"finish_reason\":\"" + reason + "\"}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":128}}\n\ndata: [DONE]\n\n"))
					} else {
						_, _ = w.Write([]byte(`{"id":"gen_1","model":"m-test","choices":[{"message":{"role":"assistant","content":"partial"},"finish_reason":"` + reason + `"}],"usage":{"prompt_tokens":1,"completion_tokens":128}}`))
					}
				}))
				provider := NewOpenRouterClient("synthetic-key", server.URL)
				ctx := context.Background()
				if cap > 0 {
					ctx = withMaxOutputTokens(ctx, cap)
				}
				var response ProviderResponse
				var err error
				if stream {
					response, err = provider.ChatStream(ctx, "vendor/model", []Message{testUser("go")}, nil, nil)
				} else {
					response, err = provider.Chat(ctx, "vendor/model", []Message{testUser("go")}, nil)
				}
				server.Close()
				if err != nil || response.outputCapIncomplete != (cap > 0 && reason != "stop") || response.CompletionTokens != 128 {
					t.Fatalf("stream=%v reason=%s cap=%d got=%+v err=%v", stream, reason, cap, response, err)
				}
			}
		}
	}
}
