package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type captureUsageRecorder struct {
	beginErr, finishErr error
	observed            usage.Observation
	intent              usage.Intent
	calls               int
}

func (r *captureUsageRecorder) Begin(_ context.Context, i usage.Intent) error {
	r.intent = i
	return r.beginErr
}
func (r *captureUsageRecorder) Finish(_ context.Context, _ usage.Intent, o usage.Observation) error {
	r.calls++
	r.observed = o
	return r.finishErr
}
func TestProviderUsageRecorderPreservesKnownUnknownAndErrorEvidence(t *testing.T) {
	ctx := usage.WithScope(context.Background(), usage.Scope{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "w", ChatID: "c", OriginType: "turn", OriginID: "turn", Purpose: "title"})
	client := NewOpenRouterClient("fixture", "")
	if i, err := client.beginUsage(ctx, "m"); err != nil || i.ID != "" {
		t.Fatal(i, err)
	}
	var callErr error
	response := ProviderResponse{}
	client.finishUsage(ctx, usage.Intent{}, billing.Reservation{}, &response, &callErr)
	recorder := &captureUsageRecorder{}
	client.SetUsageRecorder(recorder, "account")
	intent, err := client.beginUsage(ctx, "model")
	if err != nil || recorder.intent.Account != "account" {
		t.Fatal(intent, err)
	}
	amount := "0.000000000000"
	input, output := 3, 4
	response = ProviderResponse{RequestID: "request", Model: "resolved", ProviderCost: &amount, InputTokensObserved: &input, OutputTokensObserved: &output}
	client.finishUsage(ctx, intent, billing.Reservation{}, &response, &callErr)
	if callErr != nil || recorder.observed.Currency != "USD" || recorder.observed.Cost == nil || recorder.observed.RequestID != "request" || response.InvocationID != intent.ID {
		t.Fatal(recorder, callErr)
	}
	for _, test := range []struct {
		err          error
		status, code string
	}{{errors.New("private transport details"), "outcome_unknown", "provider_outcome_unknown"}, {&ProviderError{StatusCode: 429}, "failed", "http_429"}, {&ProviderError{StatusCode: 503}, "outcome_unknown", "http_503"}} {
		callErr = test.err
		response = ProviderResponse{}
		client.finishUsage(ctx, intent, billing.Reservation{}, &response, &callErr)
		if recorder.observed.Status != test.status || recorder.observed.ErrorCode != test.code || recorder.observed.Cost != nil {
			t.Fatal(recorder.observed)
		}
	}
	recorder.finishErr = errors.New("database offline")
	callErr = nil
	client.finishUsage(ctx, intent, billing.Reservation{}, &response, &callErr)
	if !errors.Is(callErr, usage.ErrPending) {
		t.Fatal(callErr)
	}
	recorder.beginErr = errors.New("database offline")
	if _, err = client.beginUsage(ctx, "model"); !errors.Is(err, usage.ErrUntracked) {
		t.Fatal(err)
	}
	client.finishUsage(ctx, usage.Intent{}, billing.Reservation{}, &response, &callErr)
}
func TestProviderUsageWirePresenceAndInvalidNumbers(t *testing.T) {
	for _, raw := range []string{`{"prompt_tokens":"wrong"}`, `{"cost":"invalid"}`} {
		var wire wireUsage
		if err := json.Unmarshal([]byte(raw), &wire); err == nil {
			t.Fatal("invalid usage accepted", raw)
		}
	}
	var wire wireUsage
	if err := json.Unmarshal([]byte(`{"prompt_tokens":0,"completion_tokens":2,"cost":0.000000001234}`), &wire); err != nil {
		t.Fatal(err)
	}
	response := ProviderResponse{}
	applyWireUsage(&response, wire)
	if !response.CostPresent || *response.ProviderCost != "0.000000001234" || response.InputTokensObserved == nil || *response.InputTokensObserved != 0 {
		t.Fatal(response)
	}
	zero := 0.0
	response = ProviderResponse{}
	applyWireUsage(&response, wireUsage{Cost: &zero})
	if response.ProviderCost == nil || *response.ProviderCost != "0.000000000000" {
		t.Fatal(response)
	}
	negative := -1.0
	response = ProviderResponse{}
	applyWireUsage(&response, wireUsage{Cost: &negative, ExactCost: json.Number("-1")})
	if response.ProviderCost != nil || response.CostPresent {
		t.Fatal(response)
	}
}

func TestOpenRouterTrackedAdmissionBlocksRequestsAndCapturesChatAndStream(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"id\":\"stream-request\",\"model\":\"resolved\",\"choices\":[],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":3,\"cost\":0}}\n\ndata: [DONE]\n\n")
			return
		}
		_, _ = fmt.Fprint(w, `{"id":"chat-request","model":"resolved","choices":[{"message":{"role":"assistant","content":"private output"}}],"usage":{"prompt_tokens":2,"completion_tokens":3,"cost":0}}`)
	}))
	defer server.Close()
	client := NewOpenRouterClient("fixture-not-a-secret", server.URL)
	recorder := &captureUsageRecorder{beginErr: errors.New("intent unavailable")}
	client.SetUsageRecorder(recorder, "fixture")
	ctx := usage.WithScope(context.Background(), usage.Scope{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "w", OriginType: "turn", OriginID: "turn", Purpose: "orchestrator"})
	if _, err := client.Chat(ctx, "m", nil, nil); !errors.Is(err, usage.ErrUntracked) {
		t.Fatal(err)
	}
	if _, err := client.ChatStream(ctx, "m", nil, nil, nil); !errors.Is(err, usage.ErrUntracked) {
		t.Fatal(err)
	}
	if requests.Load() != 0 {
		t.Fatal("untracked request reached provider")
	}
	recorder.beginErr = nil
	if _, err := client.Chat(ctx, "m", nil, nil); err != nil {
		t.Fatal(err)
	}
	if recorder.observed.RequestID != "chat-request" || recorder.observed.Cost == nil {
		t.Fatal(recorder.observed)
	}
	if _, err := client.ChatStream(ctx, "m", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if recorder.observed.RequestID != "stream-request" || recorder.observed.Cost == nil || *recorder.observed.Cost != "0.000000000000" {
		t.Fatal(recorder.observed)
	}
	if requests.Load() != 2 {
		t.Fatal(requests.Load())
	}
}

type routeBillingLedger struct {
	intent usage.Intent
}

func (l *routeBillingLedger) Enabled() bool { return true }

func (l *routeBillingLedger) Reserve(_ context.Context, intent usage.Intent, _ string) (billing.Reservation, error) {
	l.intent = intent
	return billing.Reservation{}, nil
}

func (l *routeBillingLedger) Settle(context.Context, usage.Intent, string) (billing.Settlement, []billing.Notice, error) {
	return billing.Settlement{}, nil, nil
}

func (l *routeBillingLedger) Release(context.Context, usage.Intent, string) error { return nil }

func TestProviderUsageKeepsLogicalAndObservedModelsDistinct(t *testing.T) {
	ctx := usage.WithScope(context.Background(), usage.Scope{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "w", ChatID: "c", OriginType: "turn", OriginID: "turn", Purpose: "orchestrator"})
	client := NewOpenRouterClient("fixture", "")
	recorder := &captureUsageRecorder{}
	ledger := &routeBillingLedger{}
	client.SetUsageRecorder(recorder, "account")
	client.SetBillingLedger(ledger)
	route := ModelRoute{LogicalModel: "logical/model", ProviderKey: OpenRouterAdapter, UpstreamModel: "vendor/upstream"}
	intent, err := client.beginUsage(WithModelRoute(ctx, route), route.UpstreamModel)
	if err != nil {
		t.Fatal(err)
	}
	if intent.Model != route.LogicalModel || intent.Provider != OpenRouterAdapter || intent.RouteProvider != OpenRouterAdapter || intent.UpstreamModel != route.UpstreamModel {
		t.Fatalf("intent = %+v", intent)
	}
	if _, err := client.reserveFor(ctx, intent); err != nil {
		t.Fatal(err)
	}
	if ledger.intent.Model != route.LogicalModel {
		t.Fatalf("billing intent model = %q", ledger.intent.Model)
	}
	for _, reported := range []string{"provider/alias", ""} {
		var callErr error
		response := ProviderResponse{RequestID: "request", Model: reported}
		client.finishUsage(ctx, intent, billing.Reservation{}, &response, &callErr)
		if callErr != nil {
			t.Fatal(callErr)
		}
		if recorder.observed.Model != reported || response.InvocationID != intent.ID {
			t.Fatalf("reported=%q observation=%+v response=%+v", reported, recorder.observed, response)
		}
	}
}
