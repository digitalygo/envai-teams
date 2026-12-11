package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"testing"
)

type billingNoticesFixture struct {
	Schema struct {
		ScopedNotice struct {
			Required   []string `json:"required"`
			Properties struct {
				Remaining struct {
					Pattern string `json:"pattern"`
				} `json:"remaining"`
				ResetAt struct {
					Types []string `json:"type"`
				} `json:"reset_at"`
			} `json:"properties"`
		} `json:"scoped_notice"`
		CompanyNotice struct {
			Required []string `json:"required"`
		} `json:"company_notice"`
	} `json:"schema"`
	HTTPDeny struct {
		Status int `json:"status"`
		Body   struct {
			Error struct {
				Type    string `json:"type"`
				Code    string `json:"code"`
				Details struct {
					Notice Notice `json:"notice"`
				} `json:"details"`
			} `json:"error"`
		} `json:"body"`
	} `json:"http_deny"`
	Settle struct {
		Body struct {
			Data Settlement `json:"data"`
		} `json:"body"`
	} `json:"settle"`
	CompanySettle struct {
		Body struct {
			Data Settlement `json:"data"`
		} `json:"body"`
	} `json:"company_settle"`
}

func noticesFixturePath(t *testing.T) string {
	t.Helper()
	for _, candidate := range []string{
		"../../../../packages/contracts/billing-notices.json",
		"/packages/contracts/billing-notices.json",
	} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	t.Fatal("billing-notices fixture missing: packages/contracts/billing-notices.json is the PHP-owned cross-runtime contract and must exist")
	return ""
}

func loadBillingNoticesFixture(t *testing.T) billingNoticesFixture {
	t.Helper()
	raw, err := os.ReadFile(noticesFixturePath(t))
	if err != nil {
		t.Fatalf("billing-notices fixture unreadable: %v", err)
	}
	var fixture billingNoticesFixture
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&fixture); err != nil {
		t.Fatalf("billing-notices fixture decode: %v", err)
	}
	return fixture
}

func TestBillingNoticesFixturePHPShapeDecodesStrictly(t *testing.T) {
	fixture := loadBillingNoticesFixture(t)
	scopedNotices := append(append([]Notice(nil), fixture.Settle.Body.Data.Notices...), fixture.HTTPDeny.Body.Error.Details.Notice)
	for _, notice := range scopedNotices {
		encoded, err := json.Marshal(notice)
		if err != nil {
			t.Fatalf("notice marshal: %v", err)
		}
		strict := json.NewDecoder(bytes.NewReader(encoded))
		strict.DisallowUnknownFields()
		var decoded Notice
		if err := strict.Decode(&decoded); err != nil {
			t.Fatalf("PHP notice shape %s rejected by the strict Go decoder: %v", encoded, err)
		}
		if decoded.Remaining == nil || *decoded.Remaining == "" {
			t.Fatalf("scoped PHP notice %s lost remaining on the Go side", encoded)
		}
		if !decoded.MoneyValid() {
			t.Fatalf("scoped PHP notice %s failed Go money validation", encoded)
		}
	}
	if len(fixture.Settle.Body.Data.Notices) < 2 {
		t.Fatal("settle fixture must carry more than the synthetic minimal single notice")
	}
	for _, required := range fixture.Schema.ScopedNotice.Required {
		switch required {
		case "id", "type", "reason", "scope", "currency", "amount", "remaining":
		default:
			t.Errorf("fixture scoped_notice requires unknown key %q: extend billing.Notice before accepting the contract", required)
		}
	}
	for _, required := range fixture.Schema.CompanyNotice.Required {
		switch required {
		case "id", "type", "reason", "scope", "currency":
		default:
			t.Errorf("fixture company_notice requires unknown key %q: extend billing.Notice before accepting the contract", required)
		}
	}
	types := fixture.Schema.ScopedNotice.Properties.ResetAt.Types
	if len(types) != 2 {
		t.Fatal("reset_at must stay nullable in the contract")
	}
}

func TestBillingNoticesFixtureDecimalPatternMatchesGoValidation(t *testing.T) {
	fixture := loadBillingNoticesFixture(t)
	pattern := fixture.Schema.ScopedNotice.Properties.Remaining.Pattern
	if pattern == "" {
		t.Fatal("fixture remaining pattern missing")
	}
	matcher := regexp.MustCompile(pattern)
	if !matcher.MatchString("0.000000000000") || !matcher.MatchString("0.003") {
		t.Fatal("fixture pattern rejects PHP decimal shapes the Go side must accept")
	}
	for _, value := range []string{"-0.003", "0.0000000000001", "1e3", "", "0.0000000000000.5"} {
		if matcher.MatchString(value) != ValidDecimalAmount(value) {
			t.Fatalf("fixture pattern and Go validation disagree on %q", value)
		}
	}
}

func TestClientSettleAcceptsExactPHPNoticeShapeOverHTTP(t *testing.T) {
	fixture := loadBillingNoticesFixture(t)
	encoded, err := json.Marshal(fixture.Settle.Body)
	if err != nil {
		t.Fatalf("settle body marshal: %v", err)
	}
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/billing/reservations/bres_01ARZ3NDEKTSV4RRFFQ69G5FAV/settle" {
			t.Errorf("settle path = %s", r.URL.Path)
		}
		_, _ = w.Write(encoded)
	})
	reservationID := fixture.Settle.Body.Data.ReservationID
	settlement, err := client.Settle(context.Background(), reservationID, SettlementRequest{
		InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OwnerToken:   "owner_test",
		ProjectID:    "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		APIKeyID:     "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID:  "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OriginType:   "turn",
		OriginID:     "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
	})
	if err != nil {
		t.Fatalf("settle with the exact PHP shape failed: %v", err)
	}
	if len(settlement.Notices) != 2 {
		t.Fatalf("notices = %+v", settlement.Notices)
	}
	if settlement.Notices[0].Scope != "project" || settlement.Notices[1].Scope != "api_key" {
		t.Fatalf("notice scopes = %+v", settlement.Notices)
	}
	for _, notice := range settlement.Notices {
		if notice.Amount == nil || *notice.Amount != "0.001000000000" || notice.Remaining == nil || *notice.Remaining != "0.000000000000" {
			t.Fatalf("notice = %+v, want PHP amount and clamped remaining passthrough", notice)
		}
	}
}

func TestClientDenialCarriesRemainingFromPHPErrorBody(t *testing.T) {
	fixture := loadBillingNoticesFixture(t)
	encoded, err := json.Marshal(fixture.HTTPDeny.Body)
	if err != nil {
		t.Fatalf("deny body marshal: %v", err)
	}
	status := fixture.HTTPDeny.Status
	if status == 0 {
		status = http.StatusPaymentRequired
	}
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write(encoded)
	})
	_, err = client.CheckAdmission(context.Background(), AdmissionRequest{
		ProjectID:   "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		APIKeyID:    "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		ChatID:      "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
	})
	var denial *DenialError
	if !errors.As(err, &denial) {
		t.Fatalf("admission error = %v, want the typed denial from the exact PHP body", err)
	}
	if denial.Code != fixture.HTTPDeny.Body.Error.Code {
		t.Fatalf("denial code = %s, want %s", denial.Code, fixture.HTTPDeny.Body.Error.Code)
	}
	if denial.Notice.Remaining == nil || *denial.Notice.Remaining != "0.000000000000" {
		t.Fatalf("denial notice = %+v, want remaining passthrough", denial.Notice)
	}
}

func TestClientCompanySettleCarriesNoAmounts(t *testing.T) {
	fixture := loadBillingNoticesFixture(t)
	encoded, err := json.Marshal(fixture.CompanySettle.Body)
	if err != nil {
		t.Fatalf("company settle body marshal: %v", err)
	}
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(encoded)
	})
	reservationID := fixture.CompanySettle.Body.Data.ReservationID
	settlement, err := client.Settle(context.Background(), reservationID, SettlementRequest{
		InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OwnerToken:   "owner_test",
		ProjectID:    "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		APIKeyID:     "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID:  "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OriginType:   "turn",
		OriginID:     "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
	})
	if err != nil {
		t.Fatalf("company settle: %v", err)
	}
	if len(settlement.Notices) != 1 || settlement.Notices[0].Scoped() {
		t.Fatalf("company notices = %+v", settlement.Notices)
	}
	if settlement.Notices[0].Amount != nil || settlement.Notices[0].Remaining != nil {
		t.Fatalf("company notice carries amounts: %+v", settlement.Notices[0])
	}
}

func TestClientRejectsNegativeRemainingInSettlement(t *testing.T) {
	responses := []string{
		`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"settled","notices":[{"id":"evt_01ARZ3NDEKTSV4RRFFQ69G5FA2","type":"billing.limit_reached","reason":"limit_reached","scope":"project","currency":"EUR","amount":"0.001000000000","remaining":"-0.500000000000"}]}}`,
		`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"settled","notices":[{"id":"evt_01ARZ3NDEKTSV4RRFFQ69G5FA2","type":"billing.limit_reached","reason":"limit_reached","scope":"project","currency":"EUR","amount":"0.001.5","remaining":"0.000000000000"}]}}`,
	}
	for _, body := range responses {
		client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		})
		if _, err := client.Settle(context.Background(), "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", SettlementRequest{
			InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			OwnerToken:   "owner_test",
			ProjectID:    "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			APIKeyID:     "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			WorkspaceID:  "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			OriginType:   "turn",
			OriginID:     "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		}); !errors.Is(err, ErrInvalidResponse) {
			t.Fatalf("settle error = %v, want ErrInvalidResponse for %s", err, body)
		}
	}
	denialBody := `{"error":{"type":"billing_error","code":"billing_project_limit_reached","details":{"notice":{"id":"evt_01ARZ3NDEKTSV4RRFFQ69G5FA1","type":"billing.limit_reached","reason":"limit_reserved","scope":"project","currency":"EUR","amount":"0.001000000000","remaining":"-1"}}}}`
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(denialBody))
	})
	_, err := client.CheckAdmission(context.Background(), AdmissionRequest{
		ProjectID:   "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		APIKeyID:    "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		ChatID:      "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
	})
	var denial *DenialError
	if errors.As(err, &denial) {
		t.Fatalf("invalid remaining accepted as a denial: %+v", denial.Notice)
	}
}

func TestClientSettleStillRejectsRawInternalExtras(t *testing.T) {
	body := `{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"settled","notices":[{"id":"evt_01ARZ3NDEKTSV4RRFFQ69G5FA2","type":"billing.limit_reached","reason":"limit_reached","scope":"project","currency":"EUR","amount":"0.001000000000","remaining":"0.000000000000","internal_balance":"9.000000000000"}]}}`
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	})
	if _, err := client.Settle(context.Background(), "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", SettlementRequest{
		InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OwnerToken:   "owner_test",
		ProjectID:    "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		APIKeyID:     "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID:  "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OriginType:   "turn",
		OriginID:     "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
	}); !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("settle error = %v, want ErrInvalidResponse for the raw internal extra", err)
	}
}
