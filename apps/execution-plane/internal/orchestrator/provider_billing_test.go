package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type fakeClientLedger struct {
	mu          sync.Mutex
	reserved    []string
	settled     []string
	released    []string
	reservation billing.Reservation
	reserveErr  error
	settleErr   error
}

func (l *fakeClientLedger) Enabled() bool { return true }

func (l *fakeClientLedger) Reserve(_ context.Context, intent usage.Intent, operation string) (billing.Reservation, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reserved = append(l.reserved, operation)
	return l.reservation, l.reserveErr
}

func (l *fakeClientLedger) Settle(_ context.Context, intent usage.Intent, reservationID string) (billing.Settlement, []billing.Notice, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.settled = append(l.settled, reservationID)
	if l.settleErr != nil {
		return billing.Settlement{}, nil, l.settleErr
	}
	return billing.Settlement{ReservationID: reservationID, Status: "settled"}, []billing.Notice{{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.limit_reached", Reason: "limit_reached", Scope: "project", Currency: "EUR"}}, nil
}

func (l *fakeClientLedger) Release(_ context.Context, _ usage.Intent, reservationID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.released = append(l.released, reservationID)
	return nil
}

func TestOpenRouterChatAppliesBoundsAndSettles(t *testing.T) {
	var outbound map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&outbound)
		_, _ = w.Write([]byte(`{"id":"req_1","model":"openai/gpt-6-luna","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":5,"completion_tokens":3,"cost":0.003}}`))
	}))
	defer server.Close()

	recorder := &fakeMeterRecorder{}
	ledger := &fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	client := NewOpenRouterClient("sk-test", server.URL)
	client.SetUsageRecorder(recorder, "acc")
	client.SetBillingLedger(ledger)
	ctx := meterScopeContext()

	response, err := client.Chat(ctx, "openai/gpt-6-luna", []Message{{Role: "user", Content: "hi"}}, nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if len(ledger.reserved) != 1 || ledger.reserved[0] != "chat" {
		t.Fatalf("reserved = %v", ledger.reserved)
	}
	if outbound["max_tokens"] != float64(500) {
		t.Fatalf("max_tokens = %v", outbound["max_tokens"])
	}
	provider, _ := outbound["provider"].(map[string]any)
	if provider == nil || provider["max_price"] == nil {
		t.Fatalf("provider routing = %v", outbound["provider"])
	}
	rates, _ := provider["max_price"].(map[string]any)
	if rates["prompt"] != float64(1) || rates["completion"] != float64(4) || rates["request"] != float64(0) {
		t.Fatalf("max_price = %v, want exact per-million passthrough 1/4/0", rates)
	}
	if _, ok := rates["total"]; ok {
		t.Fatal("total budget key on the provider wire")
	}
	if len(ledger.settled) != 1 || ledger.settled[0] == "" {
		t.Fatalf("settled = %v", ledger.settled)
	}
	if len(response.SettlementNotices) != 1 || response.SettlementNotices[0].Type != "billing.limit_reached" {
		t.Fatalf("settlement notices = %v", response.SettlementNotices)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Cost == nil || *observed.Cost != "0.003000000000" || observed.Currency != "USD" {
		t.Fatalf("observation = %+v", observed)
	}
}

func TestOpenRouterChatDenialBeforeProviderCall(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	recorder := &fakeMeterRecorder{}
	ledger := &fakeClientLedger{reserveErr: &billing.DenialError{Code: "billing_project_limit_reached", Notice: billing.Notice{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.limit_reached", Reason: "limit_reached", Scope: "project", Currency: "EUR"}}}
	client := NewOpenRouterClient("sk-test", server.URL)
	client.SetUsageRecorder(recorder, "acc")
	client.SetBillingLedger(ledger)

	_, err := client.Chat(meterScopeContext(), "openai/gpt-6-luna", []Message{{Role: "user", Content: "hi"}}, nil)
	denial, ok := err.(*billing.DenialError)
	if !ok {
		t.Fatalf("chat error = %v, want typed denial", err)
	}
	if denial.Notice.Scope != "project" {
		t.Fatalf("notice = %+v", denial.Notice)
	}
	if called {
		t.Fatal("provider called after denial")
	}
	if len(ledger.settled) != 0 {
		t.Fatal("denied call settled")
	}
	if observed := recorder.lastObservation(); observed.Status != "failed" || observed.Cost != nil {
		t.Fatalf("denied observation = %+v", observed)
	}
}

func TestOpenRouterChatInvalidQuoteAfterReserveReleasesNoCall(t *testing.T) {
	called := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	recorder := &fakeMeterRecorder{}
	ledger := &fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "abc", Completion: "4"}}}
	client := NewOpenRouterClient("sk-test", server.URL)
	client.SetUsageRecorder(recorder, "acc")
	client.SetBillingLedger(ledger)

	_, err := client.Chat(meterScopeContext(), "openai/gpt-6-luna", []Message{{Role: "user", Content: "hi"}}, nil)
	if !errors.Is(err, errBillingBound) {
		t.Fatalf("chat error = %v, want errBillingBound", err)
	}
	if called != 0 {
		t.Fatalf("provider called %d times on an invalid held quote", called)
	}
	if len(ledger.released) != 1 || ledger.released[0] != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("released = %v, want exactly one release with the reservation source proof", ledger.released)
	}
	if len(ledger.settled) != 0 {
		t.Fatalf("settled = %v, want none before any provider call", ledger.settled)
	}
	if observed := recorder.lastObservation(); observed.Status != "cancelled" || observed.ErrorCode != "provider_not_submitted" || observed.Cost != nil {
		t.Fatalf("observation = %+v, want the persisted no-call proof", observed)
	}
}

func TestOpenRouterChatBoundsReleaseFailureSurfacesWithOriginalError(t *testing.T) {
	recorder := &fakeMeterRecorder{}
	ledger := &failingClientReleaseLedger{fakeClientLedger: fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: -1, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4"}}}}
	client := NewOpenRouterClient("sk-test", "http://localhost:1")
	client.SetUsageRecorder(recorder, "acc")
	client.SetBillingLedger(ledger)

	_, err := client.Chat(meterScopeContext(), "m", []Message{{Role: "user", Content: "hi"}}, nil)
	if !errors.Is(err, errBillingBound) || !strings.Contains(err.Error(), "release unavailable") {
		t.Fatalf("error = %v, want the bound error joined with the release failure", err)
	}
	if len(ledger.released) != 1 {
		t.Fatalf("released = %v, want the release attempted once", ledger.released)
	}
}

func TestOpenRouterChatBoundsNoCallProofFailureKeepsHold(t *testing.T) {
	recorder := &failingFinishRecorder{}
	ledger := &fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 0, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4"}}}
	client := NewOpenRouterClient("sk-test", "http://localhost:1")
	client.SetUsageRecorder(recorder, "acc")
	client.SetBillingLedger(ledger)

	_, err := client.Chat(meterScopeContext(), "m", []Message{{Role: "user", Content: "hi"}}, nil)
	if !errors.Is(err, errBillingBound) || !strings.Contains(err.Error(), "usage storage offline") {
		t.Fatalf("error = %v, want the bound error joined with the metadata failure", err)
	}
	if len(ledger.released) != 0 || len(ledger.settled) != 0 {
		t.Fatalf("released=%v settled=%v, want the hold kept until recovery", ledger.released, ledger.settled)
	}
}

type failingClientReleaseLedger struct {
	fakeClientLedger
}

func (l *failingClientReleaseLedger) Release(_ context.Context, _ usage.Intent, reservationID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.released = append(l.released, reservationID)
	return errors.New("billing: release unavailable")
}

func TestOpenRouterChatFailClosedWithoutRecorderWhenEnabled(t *testing.T) {
	client := NewOpenRouterClient("sk-test", "http://localhost:1")
	client.SetBillingLedger(&fakeClientLedger{})
	_, err := client.Chat(meterScopeContext(), "m", nil, nil)
	coded, ok := err.(*codedError)
	if !ok || coded.code != BillingCodeRecorder {
		t.Fatalf("error = %v, want %s", err, BillingCodeRecorder)
	}
}

func TestOpenRouterChatLegacyWhenBillingDisabled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"req_1","model":"m","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	defer server.Close()
	var outbound map[string]any
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&outbound)
		_, _ = w.Write([]byte(`{"id":"req_1","model":"m","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	})
	client := NewOpenRouterClient("sk-test", server.URL)
	if _, err := client.Chat(context.Background(), "m", []Message{{Role: "user", Content: "hi"}}, nil); err != nil {
		t.Fatalf("legacy chat: %v", err)
	}
	if _, hasMaxTokens := outbound["max_tokens"]; hasMaxTokens {
		t.Fatalf("legacy wire carried billing caps: %v", outbound)
	}
	if outbound["provider"] != nil {
		if provider := outbound["provider"].(map[string]any); provider["max_price"] != nil {
			t.Fatalf("legacy wire carried max_price: %v", provider)
		}
	}
}
