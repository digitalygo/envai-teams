package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func newTestAuthenticator() *Authenticator {
	authenticator := NewAuthenticator(testSecret)
	authenticator.now = func() time.Time { return time.Unix(1700000000, 0) }
	authenticator.random = func(buffer []byte) (int, error) {
		copy(buffer, []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99})
		return len(buffer), nil
	}
	return authenticator
}

func TestSignatureVector(t *testing.T) {
	authenticator := newTestAuthenticator()
	body := []byte(`{"project_id":"prj_01ARZ3NDEKTSV4RRFFQ69G5FAV"}`)
	headers, err := authenticator.Headers(http.MethodPost, "/internal/v1/billing/admissions/check", body)
	if err != nil {
		t.Fatalf("headers: %v", err)
	}
	if got := headers.Get(HeaderAudience); got != Audience {
		t.Errorf("audience header = %q", got)
	}
	if got := headers.Get(HeaderTimestamp); got != "1700000000" {
		t.Errorf("timestamp header = %q", got)
	}
	if got := headers.Get(HeaderNonce); got != "aabbccddeeff00112233445566778899" {
		t.Errorf("nonce header = %q", got)
	}
	want := "0e92e875c68b2cbd91de21f113c5c230101444c94a8acd227bb9bc588f4dfd89"
	if got := headers.Get(HeaderSignature); got != want {
		t.Errorf("signature = %q, want %q", got, want)
	}
}

func TestVerifyRequestRoundTripAndTamper(t *testing.T) {
	authenticator := newTestAuthenticator()
	body := []byte(`{"ok":true}`)
	headers, err := authenticator.Headers(http.MethodPost, "/internal/v1/billing/reservations", body)
	if err != nil {
		t.Fatalf("headers: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/internal/v1/billing/reservations", bytes.NewReader(body))
	request.Header = headers
	verified, err := authenticator.VerifyRequest(request, bytes.NewReader(body))
	if err != nil || string(verified) != string(body) {
		t.Fatalf("verify = %v", err)
	}

	tampered := append([]byte(nil), body...)
	tampered[9] ^= 0x01
	request = httptest.NewRequest(http.MethodPost, "/internal/v1/billing/reservations", bytes.NewReader(tampered))
	request.Header = headers
	if _, err := authenticator.VerifyRequest(request, bytes.NewReader(tampered)); err == nil {
		t.Fatal("tampered body accepted")
	}

	request = httptest.NewRequest(http.MethodPost, "/internal/v1/billing/reservations?q=1", bytes.NewReader(body))
	request.Header = headers
	if _, err := authenticator.VerifyRequest(request, bytes.NewReader(body)); err == nil {
		t.Fatal("query string accepted")
	}

	duplicate := httptest.NewRequest(http.MethodPost, "/internal/v1/billing/reservations", bytes.NewReader(body))
	duplicate.Header = headers
	if _, err := authenticator.VerifyRequest(duplicate, bytes.NewReader(body)); err == nil {
		t.Fatal("replayed nonce accepted")
	}
}

func TestVerifyRequestOversizeBody(t *testing.T) {
	authenticator := newTestAuthenticator()
	body := bytes.Repeat([]byte("a"), MaxBodyBytes+1)
	headers, err := authenticator.Headers(http.MethodPost, "/internal/v1/billing/reservations", body[:MaxBodyBytes])
	if err != nil {
		t.Fatalf("headers: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/internal/v1/billing/reservations", bytes.NewReader(body))
	request.Header = headers
	if _, err := authenticator.VerifyRequest(request, bytes.NewReader(body)); err != ErrBodyTooLarge {
		t.Fatalf("oversize error = %v, want ErrBodyTooLarge", err)
	}
}

func TestUnconfiguredAuthenticator(t *testing.T) {
	authenticator := NewAuthenticator("short")
	if authenticator.Configured() {
		t.Fatal("short secret configured")
	}
	if _, err := authenticator.Headers(http.MethodPost, "/x", nil); err != ErrNotConfigured {
		t.Fatalf("headers error = %v", err)
	}
}

func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(Config{ControlPlaneURL: server.URL, ServiceSecret: testSecret})
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	return client, server
}

func TestCheckAdmissionSuccessAndDenial(t *testing.T) {
	requests := 0
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxBodyBytes+1))
		if err != nil || len(body) > MaxBodyBytes {
			t.Errorf("request body read: %v", err)
		}
		if r.Header.Get("X-Envai-Billing-Audience") != Audience {
			t.Error("missing audience header")
		}
		switch requests {
		case 1:
			_, _ = w.Write([]byte(`{"data":{"allowed":true}}`))
		default:
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"error":{"type":"billing_error","code":"billing_wallet_insufficient","details":{"notice":{"id":"evt_01ARZ3NDEKTSV4RRFFQ69G5FAV","type":"billing.credit_exhausted","reason":"credit_exhausted","scope":"company","currency":"EUR","reset_at":null}}}}`))
		}
	})
	admission, err := client.CheckAdmission(context.Background(), AdmissionRequest{ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV"})
	if err != nil || !admission.Allowed {
		t.Fatalf("admission = %+v, %v", admission, err)
	}
	_, err = client.CheckAdmission(context.Background(), AdmissionRequest{ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV"})
	denial, ok := err.(*DenialError)
	if !ok {
		t.Fatalf("denial error = %v", err)
	}
	if denial.Notice.Type != "billing.credit_exhausted" || denial.Notice.Scope != "company" || denial.Notice.Currency != "EUR" || denial.Notice.ResetAt != nil {
		t.Fatalf("notice = %+v", denial.Notice)
	}
	if denial.IsLimitReached() {
		t.Error("credit exhaustion classified as limit reached")
	}
}

func TestReserveValidationAndSettle(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			InvocationID string `json:"invocation_id"`
			OwnerToken   string `json:"owner_token"`
			Prompt       string `json:"prompt"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if payload.Prompt != "" {
			t.Error("prompt content reached the billing channel")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/settle"):
			_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"settled","notices":[]}}`))
		case strings.HasSuffix(r.URL.Path, "/release"):
			_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"released","notices":[]}}`))
		default:
			_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"0.003000000000","currency":"EUR","max_tokens":500,"max_price":{"prompt":1,"completion":4,"request":0},"status":"held"}}`))
		}
	})
	reservation, err := client.Reserve(context.Background(), ReservationRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if reservation.MaxTokens != 500 || reservation.Status != "held" || reservation.Currency != "EUR" || reservation.MaxAmount != "0.003000000000" {
		t.Fatalf("reservation = %+v", reservation)
	}
	if reservation.MaxPrice.Prompt != "1" || reservation.MaxPrice.Completion != "4" || reservation.MaxPrice.Request != "0" {
		t.Fatalf("max_price rates = %+v, want canonical per-million passthrough", reservation.MaxPrice)
	}
	if _, err := client.Reserve(context.Background(), ReservationRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "blob", OriginID: "x"}); err == nil {
		t.Fatal("unknown origin type accepted")
	}
	if _, err := client.Reserve(context.Background(), ReservationRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV", ClaimToken: "claim_test"}); err == nil {
		t.Fatal("claim token without fence accepted")
	}
	settlement, err := client.Settle(context.Background(), "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", SettlementRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"})
	if err != nil || settlement.Status != "settled" {
		t.Fatalf("settle = %+v, %v", settlement, err)
	}
	if _, err := client.Settle(context.Background(), "bres_unknown", SettlementRequest{}); err == nil {
		t.Fatal("unknown reservation id accepted")
	}
	if _, err := client.Release(context.Background(), "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", SettlementRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"}); err != nil {
		t.Fatalf("release: %v", err)
	}
}

func TestReserveAcceptsZeroBoundToolQuote(t *testing.T) {
	operations := []string{"exa_search", "sprite_session"}
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxBodyBytes+1))
		if err != nil || len(body) > MaxBodyBytes {
			t.Errorf("request body read: %v", err)
		}
		var payload struct {
			InvocationID string `json:"invocation_id"`
			Operation    string `json:"operation"`
			Prompt       string `json:"prompt"`
		}
		_ = json.Unmarshal(body, &payload)
		if payload.Prompt != "" {
			t.Error("prompt content reached the billing channel")
		}
		if strings.HasSuffix(r.URL.Path, "/settle") {
			_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"settled","notices":[]}}`))
			return
		}
		if !slices.Contains(operations, payload.Operation) {
			t.Errorf("operation = %q, want a paid tool operation", payload.Operation)
		}
		_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"0.000000000000","currency":"EUR","max_tokens":0,"max_price":{},"status":"held"}}`))
	})
	for _, operation := range operations {
		reservation, err := client.Reserve(context.Background(), ReservationRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV", Operation: operation})
		if err != nil {
			t.Fatalf("reserve %s: %v", operation, err)
		}
		if reservation.ReservationID != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" || reservation.Status != "held" || reservation.Currency != "EUR" || reservation.MaxAmount != "0.000000000000" {
			t.Fatalf("%s reservation = %+v", operation, reservation)
		}
		if reservation.MaxTokens != 0 || reservation.MaxPrice != (MaxPrice{}) {
			t.Fatalf("%s tool quote bound = %d/%+v, want zero tokens and empty rates", operation, reservation.MaxTokens, reservation.MaxPrice)
		}
		settlement, err := client.Settle(context.Background(), reservation.ReservationID, SettlementRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"})
		if err != nil || settlement.Status != "settled" || settlement.ReservationID != reservation.ReservationID {
			t.Fatalf("%s settle = %+v, %v", operation, settlement, err)
		}
	}
}

func TestResponseBoundedAndStrict(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("a"), MaxBodyBytes+1))
	})
	if _, err := client.CheckAdmission(context.Background(), AdmissionRequest{ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV"}); err != ErrInvalidResponse {
		t.Fatalf("oversize response error = %v", err)
	}
}

func TestStrictDecodeRejectsUnknownFields(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"allowed":true,"balance":"12.00"}}`))
	})
	if _, err := client.CheckAdmission(context.Background(), AdmissionRequest{ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV"}); err != ErrInvalidResponse {
		t.Fatalf("leaky balance accepted: %v", err)
	}
}

func TestToolLimitsExecutionWindow(t *testing.T) {
	cases := []struct {
		name    string
		limits  *ToolLimits
		want    time.Duration
		bounded bool
	}{
		{name: "valid bounds", limits: &ToolLimits{MaxPoweredMS: 300000, CleanupGraceMS: 5000}, want: 295 * time.Second, bounded: true},
		{name: "nil limits", limits: nil},
		{name: "zero max powered", limits: &ToolLimits{MaxPoweredMS: 0, CleanupGraceMS: 5000}},
		{name: "zero grace", limits: &ToolLimits{MaxPoweredMS: 5000, CleanupGraceMS: 0}},
		{name: "grace reaches max", limits: &ToolLimits{MaxPoweredMS: 5000, CleanupGraceMS: 5000}},
		{name: "grace beyond max", limits: &ToolLimits{MaxPoweredMS: 100, CleanupGraceMS: 5000}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			window, bounded := tc.limits.ExecutionWindow()
			if bounded != tc.bounded || window != tc.want {
				t.Fatalf("ExecutionWindow() = %v, %v, want %v, %v", window, bounded, tc.want, tc.bounded)
			}
		})
	}
}

func TestReserveDecodesOptionalSpriteToolLimits(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"1.000000000000","currency":"EUR","max_tokens":0,"max_price":{},"tool_limits":{"max_powered_ms":300000,"cleanup_grace_ms":5000},"status":"held"}}`))
	})
	reservation, err := client.Reserve(context.Background(), ReservationRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV", Operation: "sprite_session"})
	if err != nil {
		t.Fatalf("reserve with tool limits: %v", err)
	}
	if reservation.ToolLimits == nil || reservation.ToolLimits.MaxPoweredMS != 300000 || reservation.ToolLimits.CleanupGraceMS != 5000 {
		t.Fatalf("tool limits = %+v, want the sprite physical bounds", reservation.ToolLimits)
	}
	window, ok := reservation.ToolLimits.ExecutionWindow()
	if !ok || window != 295*time.Second {
		t.Fatalf("execution window = %v, %v, want 295s", window, ok)
	}
}

func TestReserveKeepsToolLimitsAbsentForUnboundedOperations(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"0.003000000000","currency":"EUR","max_tokens":500,"max_price":{"prompt":1,"completion":4,"request":0},"status":"held"}}`))
	})
	reservation, err := client.Reserve(context.Background(), ReservationRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if reservation.ToolLimits != nil {
		t.Fatalf("tool limits = %+v, want none for LLM and Exa reservations", reservation.ToolLimits)
	}
}

func TestReserveRejectsUnknownToolLimitFields(t *testing.T) {
	payloads := []string{
		`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"1.000000000000","currency":"EUR","max_tokens":0,"max_price":{},"tool_limits":{"max_powered_ms":300000,"cleanup_grace_ms":5000,"cpu":"1"},"status":"held"}}`,
		`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"1.000000000000","currency":"EUR","max_tokens":0,"max_price":{},"tool_limits":{"max_powered_ms":"300000","cleanup_grace_ms":5000},"status":"held"}}`,
	}
	for _, payload := range payloads {
		client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(payload))
		})
		if _, err := client.Reserve(context.Background(), ReservationRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV", Operation: "sprite_session"}); err != ErrInvalidResponse {
			t.Fatalf("arbitrary tool limit JSON accepted: %v", err)
		}
	}
}

func TestReserveRejectsLegacyTotalBudgetKey(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"0.003000000000","currency":"EUR","max_tokens":500,"max_price":{"prompt":1,"completion":4,"request":0,"total":"0.003"},"status":"held"}}`))
	})
	if _, err := client.Reserve(context.Background(), ReservationRequest{InvocationID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"}); err != ErrInvalidResponse {
		t.Fatalf("legacy total budget key accepted: %v", err)
	}
}

func TestRedirectsAreNeverFollowed(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	_, err := client.CheckAdmission(context.Background(), AdmissionRequest{ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV"})
	remote, ok := err.(*Error)
	if !ok || remote.Status != http.StatusFound {
		t.Fatalf("redirect error = %v", err)
	}
}

func TestParseBaseURLRejectsUnsafe(t *testing.T) {
	for _, raw := range []string{"http://control-plane/?x=1", "http://user:pass@control-plane", "http://control-plane/redirect#", "ftp://control-plane", "http://control-plane/path/sub"} {
		if _, err := parseBaseURL(raw); err == nil {
			t.Errorf("base url %q accepted", raw)
		}
	}
	if _, err := parseBaseURL("http://control-plane"); err != nil {
		t.Errorf("plain base url rejected: %v", err)
	}
}

func TestLedgerFailClosed(t *testing.T) {
	t.Setenv("BILLING_ENABLED", "true")
	t.Setenv("ENVAI_BILLING_SERVICE_SECRET", "short")
	t.Setenv("BILLING_CONTROL_PLANE_URL", "")
	if _, err := LedgerFromEnv(); err == nil {
		t.Fatal("enabled ledger without a usable secret started")
	}
	t.Setenv("BILLING_ENABLED", "false")
	disabled, err := LedgerFromEnv()
	if err != nil || disabled.Enabled() {
		t.Fatalf("disabled ledger = %v, %v", disabled, err)
	}
	if err := disabled.AdmissionCheck(context.Background(), "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV"); err != nil {
		t.Fatalf("disabled admission check = %v", err)
	}
	if _, err := disabled.Reserve(context.Background(), usage.Intent{}, "chat"); err != ErrDisabled {
		t.Fatalf("disabled reserve error = %v", err)
	}
}
