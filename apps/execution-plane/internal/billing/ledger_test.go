package billing

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestLedgerReserveSettleReleaseFlow(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch calls {
		case 1:
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"error":{"type":"billing_error","code":"billing_project_limit_reached","details":{"notice":{"id":"evt_01ARZ3NDEKTSV4RRFFQ69G5FAV","type":"billing.limit_reached","reason":"limit_reached","scope":"project","currency":"EUR","reset_at":null,"amount":"10.00","remaining":"0.000000000000"}}}}`))
		case 2:
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"error":{"type":"billing_error","code":"billing_wallet_insufficient","details":{"notice":{"id":"evt_01ARZ3NDEKTSV4RRFFQ69G5FAW","type":"billing.credit_exhausted","reason":"credit_exhausted","scope":"company","currency":"EUR"}}}}`))
		case 3:
			_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"0.003000000000","currency":"EUR","max_tokens":64,"max_price":{"prompt":1,"completion":4,"request":0},"status":"held"}}`))
		case 4:
			_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"settled","notices":[{"id":"evt_01ARZ3NDEKTSV4RRFFQ69G5FAX","type":"billing.limit_reached","reason":"limit_reached","scope":"project","currency":"EUR","reset_at":null,"amount":"10.00","remaining":"0.000000000000"}]}}`))
		default:
			_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"released","notices":[]}}`))
		}
	}))
	defer server.Close()
	ledger, err := NewLedger(Config{ControlPlaneURL: server.URL, ServiceSecret: testSecret}, true)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if !ledger.Enabled() {
		t.Fatal("ledger disabled")
	}
	intent := usage.Intent{ID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", Scope: usage.Scope{ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"}}
	if err := ledger.AdmissionCheck(context.Background(), intent.Scope.ProjectID, intent.Scope.APIKeyID, intent.Scope.WorkspaceID, intent.Scope.ChatID); err == nil {
		t.Fatal("denial not surfaced by ledger admission check")
	}
	if _, err := ledger.Reserve(context.Background(), intent, "chat"); err == nil {
		t.Fatal("denial not surfaced by ledger reserve")
	}
	reservation, err := ledger.Reserve(context.Background(), intent, "chat")
	if err != nil || reservation.MaxTokens != 64 {
		t.Fatalf("reserve = %+v, %v", reservation, err)
	}
	settlement, notices, err := ledger.Settle(context.Background(), intent, reservation.ReservationID)
	if err != nil || settlement.Status != "settled" || len(notices) != 1 || notices[0].Scope != "project" {
		t.Fatalf("settle = %+v notices %v, %v", settlement, notices, err)
	}
	if notices[0].Remaining == nil || *notices[0].Remaining != "0.000000000000" {
		t.Fatalf("settle notice = %+v, want remaining passthrough", notices[0])
	}
	if err := ledger.Release(context.Background(), intent, reservation.ReservationID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := ledger.Release(context.Background(), intent, ""); err == nil {
		t.Fatal("empty reservation id released")
	}
}

func TestFailureCodeAndDeniedObservation(t *testing.T) {
	if code := FailureCode(&DenialError{Code: "billing_wallet_insufficient"}); code != "billing_wallet_insufficient" {
		t.Fatalf("code = %q", code)
	}
	if code := FailureCode(&Error{Status: 503, Code: "billing_quote_unavailable"}); code != "billing_quote_unavailable" {
		t.Fatalf("code = %q", code)
	}
	if code := FailureCode(ErrNotConfigured); code != "billing_unavailable" {
		t.Fatalf("code = %q", code)
	}
	if code := FailureCode(usage.ErrUntracked); code != "usage_untracked" {
		t.Fatalf("code = %q", code)
	}
	if code := FailureCode(errors.New("other")); code != "billing_error" {
		t.Fatalf("code = %q", code)
	}
	denied := DeniedObservation(&DenialError{Code: "billing_wallet_insufficient"})
	if !denied.BillingDeniedBeforeSubmission || denied.Status != "failed" || denied.ErrorCode != usage.ErrorCodeBillingDenied {
		t.Fatalf("denied observation does not preserve the pre-dispatch failure: %+v", denied)
	}
	if ambiguous := DeniedObservation(ErrUnavailable); ambiguous.BillingDeniedBeforeSubmission {
		t.Fatalf("ambiguous response cannot prove a billing denial: %+v", ambiguous)
	}
	observed := DeniedObservation(&Error{Status: 503, Code: "billing_quote_unavailable"})
	if observed.Status != "failed" || observed.ErrorCode != "billing_quote_unavailable" || observed.Cost != nil {
		t.Fatalf("observation = %+v", observed)
	}
	if observed := DeniedObservation(ErrDisabled); observed.ErrorCode != "billing_unavailable" {
		t.Fatalf("observation = %+v", observed)
	}
	if observed := DeniedObservation(usage.ErrUntracked); observed.ErrorCode != "usage_untracked" {
		t.Fatalf("observation = %+v", observed)
	}
}
