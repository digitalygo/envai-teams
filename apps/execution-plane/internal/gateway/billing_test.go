package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
)

func TestWriteBillingDenialContract(t *testing.T) {
	resetAt := "2026-11-01T00:00:00+00:00"
	remaining := "0.000000000000"
	denial := &billing.DenialError{
		Code: "billing_project_limit_reached",
		Notice: billing.Notice{
			ID:        "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			Type:      "billing.limit_reached",
			Reason:    "limit_reached",
			Scope:     "project",
			Currency:  "EUR",
			ResetAt:   &resetAt,
			Amount:    pointer("10.00"),
			Remaining: &remaining,
		},
	}
	recorder := httptest.NewRecorder()
	writeBillingDenial(recorder, denial)
	body := recorder.Body.String()
	if recorder.Code != 402 {
		t.Fatalf("status = %d, want 402", recorder.Code)
	}
	for _, want := range []string{`"type":"billing_error"`, `"code":"billing_project_limit_reached"`, `"scope":"project"`, `"currency":"EUR"`, `"reset_at":"2026-11-01T00:00:00+00:00"`, `"amount":"10.00"`, `"remaining":"0.000000000000"`, "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %s: %s", want, body)
		}
	}
	if strings.Contains(body, "balance") || strings.Contains(body, "wallet") {
		t.Errorf("company balance leaked: %s", body)
	}
	company := &billing.DenialError{
		Code:   "billing_wallet_insufficient",
		Notice: billing.Notice{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAW", Type: "billing.credit_exhausted", Reason: "credit_exhausted", Scope: "company", Currency: "EUR"},
	}
	recorder = httptest.NewRecorder()
	writeBillingDenial(recorder, company)
	if recorder.Code != 402 || strings.Contains(recorder.Body.String(), "amount") {
		t.Fatalf("company denial leaked amounts: %s", recorder.Body.String())
	}
	leaky := &billing.DenialError{
		Code: "billing_wallet_insufficient",
		Notice: billing.Notice{
			ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAW", Type: "billing.credit_exhausted", Reason: "credit_exhausted", Scope: "company", Currency: "EUR",
			Amount: pointer("10.00"), Remaining: &remaining,
		},
	}
	recorder = httptest.NewRecorder()
	writeBillingDenial(recorder, leaky)
	if body := recorder.Body.String(); strings.Contains(body, "amount") || strings.Contains(body, "remaining") {
		t.Fatalf("company notice carried scoped amounts: %s", body)
	}
}

func pointer(value string) *string {
	return &value
}
