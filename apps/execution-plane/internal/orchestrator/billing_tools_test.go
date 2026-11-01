package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type fakeMeterRecorder struct {
	mu     sync.Mutex
	begin  []usage.Intent
	finish []usage.Observation
}

func (r *fakeMeterRecorder) Begin(_ context.Context, intent usage.Intent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.begin = append(r.begin, intent)
	return nil
}

func (r *fakeMeterRecorder) Finish(_ context.Context, intent usage.Intent, observed usage.Observation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.begin = append(r.begin, intent)
	r.finish = append(r.finish, observed)
	return nil
}

func (r *fakeMeterRecorder) lastObservation() usage.Observation {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.finish) == 0 {
		return usage.Observation{}
	}
	return r.finish[len(r.finish)-1]
}

type fakeMeterLedger struct {
	reservation billing.Reservation
	reserveErr  error
	settleErr   error
	settled     []string
	released    []string
	orderLog    *billingOrderLog
	reserved    []string
	uniqueIDs   bool
}

func (l *fakeMeterLedger) Enabled() bool { return true }

func (l *fakeMeterLedger) Reserve(_ context.Context, _ usage.Intent, _ string) (billing.Reservation, error) {
	if l.orderLog != nil {
		l.orderLog.add("reserve")
	}
	reservation := l.reservation
	if l.uniqueIDs {
		reservation.ReservationID = fmt.Sprintf("%s_%02d", l.reservation.ReservationID, len(l.reserved)+1)
	}
	l.reserved = append(l.reserved, reservation.ReservationID)
	return reservation, l.reserveErr
}

func (l *fakeMeterLedger) Settle(_ context.Context, _ usage.Intent, reservationID string) (billing.Settlement, []billing.Notice, error) {
	l.settled = append(l.settled, reservationID)
	if l.settleErr != nil {
		return billing.Settlement{}, nil, l.settleErr
	}
	return billing.Settlement{ReservationID: reservationID, Status: "settled"}, nil, nil
}

func (l *fakeMeterLedger) Release(_ context.Context, _ usage.Intent, reservationID string) error {
	l.released = append(l.released, reservationID)
	return nil
}

func meterScopeContext() context.Context {
	return usage.WithScope(context.Background(), usage.Scope{
		ProjectID:   "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		APIKeyID:    "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		ChatID:      "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OriginType:  "turn",
		OriginID:    "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Purpose:     "orchestrator",
	})
}

func TestMeteredExaToolCapturesExactCost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"requestId":"req_1","results":[{"title":"A","url":"https://a.example"}],"costDollars":0.003}`))
	}))
	defer server.Close()
	oldURL, oldTimeout := exaBaseURL, exaRequestTimeout
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL, exaRequestTimeout = oldURL, oldTimeout })
	t.Setenv("EXA_API_KEY", "test-key")

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")
	ctx := meterScopeContext()

	content, kind, isError, _ := rt.executeSubagentTool(ctx, nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if isError {
		t.Fatalf("exa_search errored: %s", content)
	}
	if kind != ToolKindServer {
		t.Fatalf("kind = %s", kind)
	}
	if !strings.Contains(content, "Cost: $0.0030") {
		t.Errorf("content = %s", content)
	}
	if len(recorder.begin) == 0 || recorder.begin[0].Provider != "exa" || recorder.begin[0].Scope.Purpose != "exa_search" {
		t.Fatalf("intents = %+v", recorder.begin)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Cost == nil || *observed.Cost != "0.003000000000" || observed.Currency != "USD" {
		t.Fatalf("observation = %+v", observed)
	}
	if len(ledger.settled) != 1 || ledger.settled[0] != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("settled = %v", ledger.settled)
	}
}

func TestMeteredExaToolCapturesObjectCostDollarsTotal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"requestId":"req_2","results":[{"title":"A","url":"https://a.example"}],"costDollars":{"total":0.0125,"perSearch":0.005,"perPageText":{"value":0.0025}}}`))
	}))
	defer server.Close()
	oldURL, oldTimeout := exaBaseURL, exaRequestTimeout
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL, exaRequestTimeout = oldURL, oldTimeout })
	t.Setenv("EXA_API_KEY", "test-key")

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.020000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if isError {
		t.Fatalf("exa_search errored: %s", content)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Cost == nil || *observed.Cost != "0.012500000000" || observed.Currency != "USD" {
		t.Fatalf("observation = %+v, want the exact top-level costDollars.total", observed)
	}
	if len(ledger.settled) != 1 || ledger.settled[0] != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("settled = %v", ledger.settled)
	}
}

func TestMeteredExaToolIgnoresCostInResultMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"requestId":"req_3","results":[{"title":"A","url":"https://a.example","costDollars":{"total":42}},{"title":"B","costDollars":9.99}],"costDollars":0.003}`))
	}))
	defer server.Close()
	oldURL, oldTimeout := exaBaseURL, exaRequestTimeout
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL, exaRequestTimeout = oldURL, oldTimeout })
	t.Setenv("EXA_API_KEY", "test-key")

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if isError {
		t.Fatalf("exa_search errored: %s", content)
	}
	observed := recorder.lastObservation()
	if observed.Cost == nil || *observed.Cost != "0.003000000000" {
		t.Fatalf("observation = %+v, want the top-level bill, never nested result metadata", observed)
	}
}

func TestMeteredExaToolKeepsUnknownCostWithoutTopLevelBill(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"requestId":"req_4","results":[{"title":"A","costDollars":9.99}]}`))
	}))
	defer server.Close()
	oldURL, oldTimeout := exaBaseURL, exaRequestTimeout
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL, exaRequestTimeout = oldURL, oldTimeout })
	t.Setenv("EXA_API_KEY", "test-key")

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if isError {
		t.Fatalf("exa_search errored: %s", content)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Cost != nil {
		t.Fatalf("observation = %+v, want no invented cost: nested result metadata is not the bill", observed)
	}
	if len(ledger.settled) != 1 {
		t.Fatalf("settled = %v, want the reservation still settled without a known cost", ledger.settled)
	}
}

func TestMeteredExaToolCapturesExplicitZeroCost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"requestId":"req_5","results":[],"costDollars":0}`))
	}))
	defer server.Close()
	oldURL, oldTimeout := exaBaseURL, exaRequestTimeout
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL, exaRequestTimeout = oldURL, oldTimeout })
	t.Setenv("EXA_API_KEY", "test-key")

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if isError {
		t.Fatalf("exa_search errored: %s", content)
	}
	observed := recorder.lastObservation()
	if observed.Cost == nil || *observed.Cost != "0.000000000000" || observed.Currency != "USD" {
		t.Fatalf("observation = %+v, want the explicit zero cost captured, not treated as unknown", observed)
	}
}

func TestMeteredExaLocalFailureReleasesHoldWithoutProviderOrSettle(t *testing.T) {
	for name, invocation := range map[string]struct {
		arguments string
		apiKey    string
		code      string
	}{
		"invalid args":   {arguments: `{"numResults":"many"}`, apiKey: "test-key", code: "invalid_args"},
		"not configured": {arguments: `{"query":"golang"}`, apiKey: "", code: "exa_not_configured"},
		"missing query":  {arguments: `{}`, apiKey: "test-key", code: "invalid_args"},
	} {
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				_, _ = w.Write([]byte(`{"results":[],"costDollars":0.003}`))
			}))
			defer server.Close()
			oldURL := exaBaseURL
			exaBaseURL = server.URL
			t.Cleanup(func() { exaBaseURL = oldURL })
			if invocation.apiKey == "" {
				t.Setenv("EXA_API_KEY", "")
				t.Setenv("EXA_API_TOKEN", "")
			} else {
				t.Setenv("EXA_API_KEY", invocation.apiKey)
			}

			recorder := &fakeMeterRecorder{}
			ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
			rt := &Runtime{}
			rt.SetMetering(recorder, ledger, "acc")

			content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: invocation.arguments})
			if !isError {
				t.Fatalf("exa_search succeeded: %s", content)
			}
			if requests.Load() != 0 {
				t.Fatalf("exa HTTP requests = %d, want 0 for a local %s failure", requests.Load(), invocation.code)
			}
			observed := recorder.lastObservation()
			if observed.Status != "cancelled" || observed.ErrorCode != "provider_not_submitted" || observed.Cost != nil || observed.Units != nil {
				t.Fatalf("observation = %+v, want the persisted no-call proof", observed)
			}
			if len(ledger.released) != 1 || ledger.released[0] != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
				t.Fatalf("released = %v, want exactly one no-call release of the held reservation", ledger.released)
			}
			if len(ledger.settled) != 0 {
				t.Fatalf("settled = %v, want none for a never-submitted call", ledger.settled)
			}
		})
	}
}

func TestMeteredExaLocalFailureKeepsHoldWhenReleaseFails(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	oldURL := exaBaseURL
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL = oldURL })
	t.Setenv("EXA_API_KEY", "")

	recorder := &fakeMeterRecorder{}
	ledger := &failingReleaseLedger{fakeMeterLedger: fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if !isError {
		t.Fatal("exa_search succeeded without a configured key")
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(content), &payload); err != nil {
		t.Fatalf("structured error = %s", content)
	}
	if payload["error"] != "exa_not_configured" {
		t.Fatalf("error = %v, want the original local failure surfaced", payload)
	}
	if requests.Load() != 0 {
		t.Fatal("provider called despite the local failure")
	}
	if len(ledger.settled) != 0 || len(ledger.released) != 1 {
		t.Fatalf("settled=%v released=%v, want one attempted release and no settle", ledger.settled, ledger.released)
	}
	observed := recorder.lastObservation()
	if observed.Status != "cancelled" || observed.ErrorCode != "provider_not_submitted" {
		t.Fatalf("observation = %+v", observed)
	}
}

func TestMeteredExaHTTPFailureStaysHeldOnUnknownOutcome(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		time.Sleep(2 * exaRequestTimeout)
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer server.Close()
	oldURL, oldTimeout := exaBaseURL, exaRequestTimeout
	exaBaseURL = server.URL
	exaRequestTimeout = 10 * time.Millisecond
	t.Cleanup(func() { exaBaseURL, exaRequestTimeout = oldURL, oldTimeout })
	t.Setenv("EXA_API_KEY", "test-key")

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	_, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if !isError {
		t.Fatal("timed-out exa_search reported success")
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d, want the real outbound attempt", requests.Load())
	}
	observed := recorder.lastObservation()
	if observed.Status != "outcome_unknown" || observed.ErrorCode != "provider_outcome_unknown" {
		t.Fatalf("observation = %+v, want the unknown outcome kept for reconciliation", observed)
	}
	if len(ledger.settled) != 1 || len(ledger.released) != 0 {
		t.Fatalf("settled=%v released=%v, want the hold kept as unknown with no release", ledger.settled, ledger.released)
	}
}

func TestReleaseNotSubmittedSpriteSessionGuards(t *testing.T) {
	rt := &Runtime{}
	if err := rt.releaseNotSubmittedSpriteSession(context.Background(), usage.Intent{}, ""); err != nil {
		t.Fatalf("empty session release = %v, want nil without metering", err)
	}
	rt.SetMetering(&fakeMeterRecorder{}, nil, "acc")
	intent := usage.Intent{ID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV"}
	if err := rt.releaseNotSubmittedSpriteSession(context.Background(), intent, "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV"); !errors.Is(err, usage.ErrUntracked) {
		t.Fatalf("release without a recorder = %v, want ErrUntracked", err)
	}
}

type failingFinishRecorder struct {
	fakeMeterRecorder
}

func (r *failingFinishRecorder) Finish(_ context.Context, _ usage.Intent, _ usage.Observation) error {
	return errors.New("usage storage offline")
}

func TestMeteredExaLocalFailureWithoutNoCallProofKeepsHoldAndSurfaces(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	oldURL := exaBaseURL
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL = oldURL })
	t.Setenv("EXA_API_KEY", "")

	recorder := &failingFinishRecorder{}
	ledger := &failingReleaseLedger{fakeMeterLedger: fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if !isError {
		t.Fatal("exa_search succeeded despite the recorder outage")
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(content), &payload); err != nil {
		t.Fatalf("structured error = %s", content)
	}
	if payload["error"] != "exa_not_configured" {
		t.Fatalf("error = %v, want the original local failure surfaced", payload)
	}
	if requests != 0 || len(ledger.settled) != 0 || len(ledger.released) != 0 {
		t.Fatalf("requests=%d settled=%v released=%v, want a conservative hold with no provider retry", requests, ledger.settled, ledger.released)
	}
}

func TestMeteredSpriteExecUnboundedWindowReleaseFailureSurfaces(t *testing.T) {
	executor := newBoundedSpriteExecutor()
	recorder := &fakeMeterRecorder{}
	ledger := &failingReleaseLedger{fakeMeterLedger: fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.100000000000", Currency: "EUR", Status: "held"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, executor, ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`})
	if !isError {
		t.Fatal("execute succeeded without sprite bounds")
	}
	if executor.Execs() != 0 {
		t.Fatal("paid exec ran without bounds")
	}
	if len(ledger.released) != 1 || len(ledger.settled) != 0 {
		t.Fatalf("released=%v settled=%v, want one release attempt and no settle", ledger.released, ledger.settled)
	}
	if !strings.Contains(content, "release unavailable") {
		t.Fatalf("tool error = %s, want the release failure propagated", content)
	}
	observed := recorder.lastObservation()
	if observed.Status != "cancelled" || observed.ErrorCode != "provider_not_submitted" {
		t.Fatalf("observation = %+v", observed)
	}
}

type failingReleaseLedger struct {
	fakeMeterLedger
}

func (l *failingReleaseLedger) Release(_ context.Context, _ usage.Intent, reservationID string) error {
	l.released = append(l.released, reservationID)
	return errors.New("billing: release unavailable")
}

func TestMeteredExaToolKeepsUnknownCostOnNegativeBill(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"requestId":"req_6","results":[],"costDollars":-0.5}`))
	}))
	defer server.Close()
	oldURL, oldTimeout := exaBaseURL, exaRequestTimeout
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL, exaRequestTimeout = oldURL, oldTimeout })
	t.Setenv("EXA_API_KEY", "test-key")

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if isError {
		t.Fatalf("exa_search errored: %s", content)
	}
	observed := recorder.lastObservation()
	if observed.Cost != nil {
		t.Fatalf("observation = %+v, want unknown cost for a negative bill, never zero", observed)
	}
}

func TestFindExaCostDollarsRejectsNonBillableNumbers(t *testing.T) {
	testCases := []struct {
		name   string
		record map[string]any
		want   string
	}{
		{name: "scalar number", record: map[string]any{"costDollars": json.Number("0.003")}, want: "0.003"},
		{name: "scalar float", record: map[string]any{"costDollars": 0.25}, want: "0.250000000000"},
		{name: "object total", record: map[string]any{"costDollars": map[string]any{"total": json.Number("0.0125"), "perSearch": json.Number("0.005")}}, want: "0.0125"},
		{name: "object float total", record: map[string]any{"costDollars": map[string]any{"total": 1.5}}, want: "1.500000000000"},
		{name: "missing", record: map[string]any{}, want: ""},
		{name: "empty number", record: map[string]any{"costDollars": json.Number("")}, want: ""},
		{name: "nan scalar", record: map[string]any{"costDollars": json.Number("NaN")}, want: ""},
		{name: "nan object total", record: map[string]any{"costDollars": map[string]any{"total": json.Number("NaN")}}, want: ""},
		{name: "negative", record: map[string]any{"costDollars": json.Number("-0.003")}, want: ""},
		{name: "empty total", record: map[string]any{"costDollars": map[string]any{"total": ""}}, want: ""},
		{name: "string total", record: map[string]any{"costDollars": map[string]any{"total": "0.003"}}, want: ""},
		{name: "object without total", record: map[string]any{"costDollars": map[string]any{"perSearch": json.Number("0.005")}}, want: ""},
		{name: "nested outside top level", record: map[string]any{"results": []any{map[string]any{"costDollars": json.Number("9.99")}}}, want: ""},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cost, found := findExaCostDollars(tc.record)
			if tc.want == "" {
				if found || cost != "" {
					t.Fatalf("findExaCostDollars(%v) = %q, %v, want not found", tc.record, cost, found)
				}
				return
			}
			if !found || string(cost) != tc.want {
				t.Fatalf("findExaCostDollars(%v) = %q, %v, want %q", tc.record, cost, found, tc.want)
			}
		})
	}
}

func TestMeteredExaDenialBeforeOutbound(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	oldURL := exaBaseURL
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL = oldURL })
	t.Setenv("EXA_API_KEY", "test-key")

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reserveErr: &billing.DenialError{Code: "billing_wallet_insufficient", Notice: billing.Notice{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.credit_exhausted", Scope: "company", Currency: "EUR"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if !isError {
		t.Fatalf("denied exa_search succeeded: %s", content)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(content), &payload); err != nil {
		t.Fatalf("structured error = %s", content)
	}
	if payload["error"] != "billing_denied" {
		t.Fatalf("error = %v", payload["error"])
	}
	if called {
		t.Fatal("provider called after denial")
	}
	if observed := recorder.lastObservation(); observed.Status != "failed" || observed.ErrorCode != "billing_denied" || observed.Cost != nil {
		t.Fatalf("denied observation = %+v", observed)
	}
	if len(ledger.settled) != 0 {
		t.Fatal("denied call settled")
	}
}

func TestUnmeteredToolKeepsLegacyBehavior(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[],"costDollars":0.5}`))
	}))
	defer server.Close()
	oldURL := exaBaseURL
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL = oldURL })
	t.Setenv("EXA_API_KEY", "test-key")

	rt := &Runtime{}
	content, _, isError, _ := rt.executeSubagentTool(context.Background(), nil, nil, ToolCall{Name: "exa_search", Arguments: `{"query":"golang"}`})
	if isError {
		t.Fatalf("legacy exa_search errored: %s", content)
	}
}

type fakeSpriteExecutor struct{}

func (fakeSpriteExecutor) Exec(_ context.Context, _ sprites.ExecRequest) (sprites.ExecResult, error) {
	return sprites.ExecResult{Stdout: "ok", ExitCode: 0, CPUMs: 120, RAMGBMs: 60}, nil
}

func TestMeteredSpriteExecRecordsUnitsAndSettles(t *testing.T) {
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, kind, isError, toolUsage := rt.executeSubagentTool(meterScopeContext(), nil, fakeSpriteExecutor{}, ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`})
	if isError {
		t.Fatalf("execute errored: %s", content)
	}
	if kind != ToolKindCode || toolUsage == nil || toolUsage["sprite_ms"] != int64(120) {
		t.Fatalf("kind=%s usage=%v", kind, toolUsage)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Cost != nil {
		t.Fatalf("observation = %+v", observed)
	}
	if observed.Units["sprite_ms"] != int64(120) || observed.Units["sprite_ram_gb_ms"] != int64(60) {
		t.Fatalf("units = %v", observed.Units)
	}
	if len(ledger.settled) != 1 {
		t.Fatalf("settled = %v", ledger.settled)
	}
	if len(recorder.begin) == 0 || recorder.begin[0].Provider != "sprites" || recorder.begin[0].Scope.Purpose != "sprite_exec" {
		t.Fatalf("intents = %+v", recorder.begin)
	}
}

func TestMeteredSpriteDenialFailsTool(t *testing.T) {
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reserveErr: billing.ErrNotConfigured}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, fakeSpriteExecutor{}, ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`})
	if !isError {
		t.Fatalf("denied execute succeeded: %s", content)
	}
	if observed := recorder.lastObservation(); observed.ErrorCode != "billing_unavailable" {
		t.Fatalf("observation = %+v", observed)
	}
}

func TestBillingFailureReason(t *testing.T) {
	if reason := billingFailureReason(&billing.DenialError{Code: "billing_wallet_insufficient"}); reason != "billing_wallet_insufficient" {
		t.Fatalf("reason = %q", reason)
	}
	if reason := billingFailureReason(errors.New("boom")); reason != BillingCodeUnavail {
		t.Fatalf("reason = %q", reason)
	}
}

type captureNotifier struct {
	mu      sync.Mutex
	notices []billing.Notice
}

func (n *captureNotifier) EmitBillingNotice(_ context.Context, notice billing.Notice) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notices = append(n.notices, notice)
}

func TestSpriteSessionReserveAndSettle(t *testing.T) {
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")
	notifier := &captureNotifier{}
	rt.SetBillingNotifier(notifier)

	intent, reservation, err := rt.reserveSpriteSession(meterScopeContext())
	if err != nil || reservation.ReservationID != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" || intent.ID == "" {
		t.Fatalf("reserve session = %+v %v", reservation, err)
	}
	rt.settleSpriteSession(context.Background(), intent, reservation.ReservationID, 250, 125)
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Cost != nil || observed.Units["sprite_ms"] != int64(250) {
		t.Fatalf("observation = %+v", observed)
	}
	if len(ledger.settled) != 1 || ledger.settled[0] != reservation.ReservationID {
		t.Fatalf("settled = %v", ledger.settled)
	}
	if len(notifier.notices) != 0 {
		t.Fatalf("notices = %v", notifier.notices)
	}
}

func TestSpriteSessionReserveDenial(t *testing.T) {
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reserveErr: &billing.DenialError{Code: "billing_wallet_insufficient", Notice: billing.Notice{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.credit_exhausted", Scope: "company", Currency: "EUR"}}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")
	_, _, err := rt.reserveSpriteSession(meterScopeContext())
	var denial *billing.DenialError
	if !errors.As(err, &denial) {
		t.Fatalf("session reserve error = %v", err)
	}
	if observed := recorder.lastObservation(); observed.Status != "failed" || observed.Cost != nil {
		t.Fatalf("observation = %+v", observed)
	}
}

func TestNotifyBillingNotices(t *testing.T) {
	rt := &Runtime{}
	rt.notifyBillingNotices(context.Background(), []billing.Notice{{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.limit_reached", Scope: "project", Currency: "EUR"}})
	notifier := &captureNotifier{}
	rt.SetBillingNotifier(notifier)
	rt.notifyBillingNotices(context.Background(), []billing.Notice{{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.limit_reached", Scope: "project", Currency: "EUR"}})
	if len(notifier.notices) != 1 {
		t.Fatalf("notices = %v", notifier.notices)
	}
	if _, ok := BillingNoticeEvent(billing.Notice{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.credit_exhausted", Scope: "company", Currency: "EUR"}); !ok {
		t.Fatal("billing notice event rejected")
	}
}
