package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const testBillingNoticeID = "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV"

func testDenial() *billing.DenialError {
	return &billing.DenialError{
		Code:   "billing_project_limit_reached",
		Notice: billing.Notice{ID: testBillingNoticeID, Type: "billing.limit_reached", Reason: "limit_reached", Scope: "project", Currency: "EUR"},
	}
}

type capturingNotifier struct {
	mu      sync.Mutex
	notices []billing.Notice
}

func (n *capturingNotifier) EmitBillingNotice(_ context.Context, notice billing.Notice) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notices = append(n.notices, notice)
}

func (n *capturingNotifier) all() []billing.Notice {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]billing.Notice(nil), n.notices...)
}

type deniedMeterLedger struct {
	mu           sync.Mutex
	reserveCalls int
	releaseCalls int
	settleErr    error
}

func (l *deniedMeterLedger) Enabled() bool { return true }

func (l *deniedMeterLedger) Reserve(_ context.Context, _ usage.Intent, _ string) (billing.Reservation, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reserveCalls++
	return billing.Reservation{}, testDenial()
}

func (l *deniedMeterLedger) Settle(_ context.Context, _ usage.Intent, _ string) (billing.Settlement, []billing.Notice, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return billing.Settlement{}, nil, l.settleErr
}

func (l *deniedMeterLedger) Release(context.Context, usage.Intent, string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return errors.New("billing: unexpected release on a denied ledger")
}

func (l *deniedMeterLedger) releases() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.releaseCalls
}

type disabledMeterLedger struct{}

func (l *disabledMeterLedger) Enabled() bool { return false }

func (l *disabledMeterLedger) Reserve(context.Context, usage.Intent, string) (billing.Reservation, error) {
	return billing.Reservation{}, billing.ErrDisabled
}

func (l *disabledMeterLedger) Settle(context.Context, usage.Intent, string) (billing.Settlement, []billing.Notice, error) {
	return billing.Settlement{}, nil, billing.ErrDisabled
}

func (l *disabledMeterLedger) Release(context.Context, usage.Intent, string) error {
	return billing.ErrDisabled
}

func billingEvents(evs []Event) []Event {
	out := make([]Event, 0)
	for _, event := range evs {
		if event.Type == EventBillingLimitReached || event.Type == EventBillingCreditExhausted {
			out = append(out, event)
		}
	}
	return out
}

func TestFullTurnChildProviderDenialEmitsNoticeOnRealTurn(t *testing.T) {
	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Cerca", "Cerca X", "researcher", "", false)),
			respondUsage("Sintesi: il figlio e stato rifiutato.", 50, 60),
		},
		[]providerHandler{
			func(context.Context, providerCall) (ProviderResponse, error) {
				return ProviderResponse{}, testDenial()
			},
		},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	notices := billingEvents(buf.Events())
	for _, event := range buf.Events() {
		t.Logf("event %s id=%s", event.Type, event.ID)
	}
	if len(notices) != 1 {
		t.Fatalf("billing notice events = %d (%v), want 1", len(notices), notices)
	}
	if notices[0].ID != testBillingNoticeID {
		t.Errorf("notice id = %q, want %q", notices[0].ID, testBillingNoticeID)
	}
	if notices[0].Payload["scope"] != "project" || notices[0].Payload["currency"] != "EUR" || notices[0].Payload["reason"] != "limit_reached" {
		t.Errorf("notice payload = %v", notices[0].Payload)
	}
	if _, ok := notices[0].Payload["amount"]; ok {
		t.Error("notice payload claims an amount")
	}
	if _, ok := notices[0].Payload["balance"]; ok {
		t.Error("notice payload claims a balance")
	}
	terminals := eventsOfType(buf.Events(), EventTurnCompleted)
	if len(terminals) != 1 {
		t.Fatalf("terminal events = %d, want exactly 1 (no fake extra terminal)", len(terminals))
	}
	if len(eventsOfType(buf.Events(), EventTurnFailed)) != 0 {
		t.Error("turn.failed emitted for a refused paid child step")
	}
}

func TestFullTurnChildSettlementNoticesReachTurnStream(t *testing.T) {
	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	childHandler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		response, _ := respondUsage("Risultato ricerca", 30, 40)(ctx, call)
		response.SettlementNotices = []billing.Notice{{ID: testBillingNoticeID, Type: "billing.limit_reached", Reason: "limit_reached", Scope: "project", Currency: "EUR", ResetAt: stringPointer("2026-12-01T00:00:00+00:00")}}
		return response, nil
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Cerca", "Cerca X", "researcher", "", false)),
			respondUsage("Sintesi", 50, 60),
		},
		[]providerHandler{childHandler},
	)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	notices := billingEvents(buf.Events())
	if len(notices) != 1 {
		t.Fatalf("billing notice events = %d, want 1 (child settlement notices must flow to the turn)", len(notices))
	}
	if notices[0].Payload["reset_at"] != "2026-12-01T00:00:00+00:00" {
		t.Errorf("notice payload = %v, want reset_at passthrough", notices[0].Payload)
	}
}

func TestFullTurnProviderSettleNoticesDeduplicatedAcrossRootAndChild(t *testing.T) {
	var mu sync.Mutex
	var bodies []json.RawMessage
	callIndex := 0
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		mu.Lock()
		bodies = append(bodies, body)
		callIndex++
		index := callIndex
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		switch index {
		case 1:
			args := `{"description":"Ricerca","prompt":"Cerca X","subagent_type":"researcher"}`
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"delegate_task\",\"arguments\":%s}}]}}]}\n\n", jsonStringLiteral(args))
			_, _ = fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
		case 2:
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Risultato ricerca\"}}]}\n\n")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":30,\"completion_tokens\":40}}\n\ndata: [DONE]\n\n")
		default:
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Sintesi\"}}]}\n\n")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":50,\"completion_tokens\":60}}\n\ndata: [DONE]\n\n")
		}
	}))
	defer providerServer.Close()

	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	ledger := &fakeClientLedger{reservation: billing.Reservation{
		ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		MaxAmount:     "0.003000000000",
		Currency:      "EUR",
		MaxTokens:     500,
		Status:        "held",
		MaxPrice:      billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"},
	}}
	client := NewOpenRouterClient("sk-test", providerServer.URL)
	client.SetUsageRecorder(&fakeMeterRecorder{}, "acc")
	client.SetBillingLedger(ledger)
	rt := newTestRuntime(resolver, client)
	buf := &EventBuffer{}

	if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 3 {
		t.Fatalf("provider calls = %d, want 3 (root, child, root)", len(bodies))
	}
	if settles := len(ledger.settled); settles != 3 {
		t.Fatalf("settle calls = %d, want 3", settles)
	}
	notices := billingEvents(buf.Events())
	if len(notices) != 1 {
		t.Fatalf("billing notice events = %d, want 1 deduplicated notice for the same event id", len(notices))
	}
	if notices[0].ID != testBillingNoticeID {
		t.Errorf("notice id = %q, want %q", notices[0].ID, testBillingNoticeID)
	}
	for i, body := range bodies {
		var wire map[string]any
		decoder := json.NewDecoder(strings.NewReader(string(body)))
		decoder.UseNumber()
		if err := decoder.Decode(&wire); err != nil {
			t.Fatalf("provider wire %d: %v", i, err)
		}
		if wire["max_tokens"].(json.Number).String() != "500" {
			t.Errorf("provider wire %d max_tokens = %v, want 500", i, wire["max_tokens"])
		}
		provider := wire["provider"].(map[string]any)
		maxPrice := provider["max_price"].(map[string]any)
		for field, want := range map[string]string{"prompt": "1", "completion": "4", "request": "0"} {
			if maxPrice[field].(json.Number).String() != want {
				t.Errorf("provider wire %d max_price.%s = %v, want %s", i, field, maxPrice[field], want)
			}
		}
		if _, ok := maxPrice["total"]; ok {
			t.Errorf("provider wire %d carries a total budget key", i)
		}
	}
}

func TestMeterToolReserveDenialEmitsNoticeBeforeDenial(t *testing.T) {
	recorder := &fakeMeterRecorder{}
	ledger := &deniedMeterLedger{}
	notifier := &capturingNotifier{}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")
	rt.SetBillingNotifier(notifier)

	_, _, err := rt.meterTool(meterScopeContext(), "exa", "exa_search", "m", func(context.Context) (json.Number, bool, error) {
		t.Error("metered call ran after denial")
		return "", false, nil
	})
	toolError, ok := err.(*toolError)
	if !ok || toolError.code != BillingCodeDenied {
		t.Fatalf("meterTool error = %v, want %s", err, BillingCodeDenied)
	}
	if strings.Contains(toolError.message, "secret") || strings.Contains(toolError.message, "Bearer") || strings.Contains(toolError.message, testBillingNoticeID) {
		t.Errorf("tool denial message leaks source metadata: %q", toolError.message)
	}
	notices := notifier.all()
	if len(notices) != 1 || notices[0].ID != testBillingNoticeID {
		t.Fatalf("notified notices = %v, want exactly the reserve denial notice before the return", notices)
	}
	if observed := recorder.lastObservation(); observed.Status != "failed" || observed.ErrorCode != "billing_denied" {
		t.Fatalf("denied observation = %+v", observed)
	}
}

func TestMeterUnitsReserveDenialEmitsNoticeBeforeDenial(t *testing.T) {
	recorder := &fakeMeterRecorder{}
	ledger := &deniedMeterLedger{}
	notifier := &capturingNotifier{}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")
	rt.SetBillingNotifier(notifier)

	_, err := rt.meterSpriteExec(meterScopeContext(), nil, func(context.Context) (sprites.ExecResult, error) {
		t.Error("sprite exec ran after denial")
		return sprites.ExecResult{}, nil
	})
	if _, ok := err.(*toolError); !ok {
		t.Fatalf("meterSpriteExec error = %v, want tool error", err)
	}
	if notices := notifier.all(); len(notices) != 1 || notices[0].ID != testBillingNoticeID {
		t.Fatalf("notified notices = %v, want the reserve denial notice", notices)
	}
}

func TestReserveSpriteSessionFailsClosedWhenRecorderMissing(t *testing.T) {
	ledger := &deniedMeterLedger{}
	rt := &Runtime{}
	rt.SetMetering(nil, ledger, "acc")

	intent, reservation, err := rt.reserveSpriteSession(context.Background())
	if err == nil {
		t.Fatal("paid sprite session reserved without a usage recorder")
	}
	if toolErrCode(err, "") != BillingCodeRecorder {
		t.Fatalf("error = %v, want %s", err, BillingCodeRecorder)
	}
	if intent.ID != "" || reservation.ReservationID != "" {
		t.Fatal("fail-closed reserve returned a reservation")
	}
	if ledger.reserveCalls != 0 {
		t.Fatalf("reserve calls = %d, want 0 (recorder checked before reserve)", ledger.reserveCalls)
	}

	disabled := &Runtime{}
	disabled.SetMetering(nil, &disabledMeterLedger{}, "acc")
	intent, reservation, err = disabled.reserveSpriteSession(context.Background())
	if err != nil || intent.ID != "" || reservation.ReservationID != "" {
		t.Fatalf("legacy disabled ledger = %+v, %+v, %v, want silent empty reservation", intent, reservation, err)
	}
}

func TestChildSessionReserveDenialNeverStartsSession(t *testing.T) {
	team := testTeam(PermissionSet{"execute": true}, member("researcher", PermissionSet{"execute": true}))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Esegui", "Esegui X", "researcher", "", false)),
			respondUsage("Sintesi", 50, 60),
		},
		[]providerHandler{
			respondUsage("Risultato", 30, 40),
		},
	)
	rt := newTestRuntime(resolver, provider)
	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
	rt.SetCodeExecutor(ce)
	recorder := &fakeMeterRecorder{}
	denied := &deniedMeterLedger{}
	notifier := &capturingNotifier{}
	rt.SetMetering(recorder, denied, "acc")
	rt.SetBillingNotifier(notifier)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	if denied.reserveCalls != 1 {
		t.Fatalf("reserve calls = %d, want 1", denied.reserveCalls)
	}
	if denied.releases() != 0 {
		t.Fatalf("release calls = %d, want 0 (a denial leaves no reservation to release)", denied.releases())
	}
	if calls := ce.StartCalls(); calls != 0 {
		t.Fatalf("StartSession calls = %d, want 0: the reserve must precede any session start", calls)
	}
	if sessions := ce.Sessions(); len(sessions) != 0 {
		t.Fatalf("sessions opened = %d, want 0", len(sessions))
	}
	if len(ce.SharedReqs()) != 0 {
		t.Fatal("shared executor used after session reserve denial")
	}
	if completion.Usage.SpriteCPUMs != 0 {
		t.Fatalf("sprite cpu ms = %d, want 0 (denied session is not billed)", completion.Usage.SpriteCPUMs)
	}
	if observed := recorder.lastObservation(); observed.Status != "failed" || observed.ErrorCode != "billing_denied" {
		t.Fatalf("denied observation = %+v", observed)
	}
	if notices := notifier.all(); len(notices) != 1 || notices[0].ID != testBillingNoticeID {
		t.Fatalf("notified notices = %v, want the session reserve denial notice", notices)
	}
}

func TestFullTurnRootSettleUnknownSurfacesAsError(t *testing.T) {
	var outbound json.RawMessage
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outbound, _ = io.ReadAll(io.LimitReader(r.Body, 1<<20))
		_, _ = w.Write([]byte(`{"id":"req_1","model":"m","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"cost":0.001}}`))
	}))
	defer providerServer.Close()

	ledger := &fakeClientLedger{reservation: billing.Reservation{
		ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		MaxAmount:     "0.003000000000",
		Currency:      "EUR",
		MaxTokens:     500,
		Status:        "held",
		MaxPrice:      billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"},
	}}
	ledger.settleErr = errors.New("billing: settle outcome unknown")
	client := NewOpenRouterClient("sk-test", providerServer.URL)
	client.SetUsageRecorder(&fakeMeterRecorder{}, "acc")
	client.SetBillingLedger(ledger)

	if _, err := client.Chat(meterScopeContext(), "m", []Message{{Role: "user", Content: "ciao"}}, nil); err == nil {
		t.Fatal("chat succeeded despite an unknown settlement outcome")
	}
	var wire map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(outbound)))
	decoder.UseNumber()
	if err := decoder.Decode(&wire); err != nil {
		t.Fatalf("wire: %v", err)
	}
	provider := wire["provider"].(map[string]any)
	maxPrice := provider["max_price"].(map[string]any)
	if maxPrice["prompt"].(json.Number).String() != "1" || maxPrice["completion"].(json.Number).String() != "4" {
		t.Fatalf("max_price = %v, want passthrough 1/4", maxPrice)
	}
}

func TestFullTurnBillingNoticeEmissionFailureSurfaces(t *testing.T) {
	team := testTeam(nil, member("researcher", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			func(context.Context, providerCall) (ProviderResponse, error) {
				return ProviderResponse{}, testDenial()
			},
		},
		nil,
	)
	rt := newTestRuntime(resolver, provider)

	_, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), failingSink{err: errors.New("sink down")})
	if err == nil || !strings.Contains(err.Error(), "sink down") {
		t.Fatalf("ExecuteTurn() error = %v, want the billing notice emission failure surfaced", err)
	}
}

func TestBillingNoticeEventPayloadSchemaJSON(t *testing.T) {
	limitReached := billing.Notice{ID: testBillingNoticeID, Type: "billing.limit_reached", Reason: "limit_reached", Scope: "project", Currency: "EUR", ResetAt: stringPointer("2026-12-01T00:00:00+00:00"), Amount: stringPointer("10.00"), Remaining: stringPointer("0.000000000000")}
	event, ok := noticeEvent(limitReached)
	if !ok {
		t.Fatal("limit reached notice rejected")
	}
	encoded, err := json.Marshal(event.Payload)
	if err != nil {
		t.Fatalf("payload marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("payload decode: %v", err)
	}
	allowed := map[string]bool{"reason": true, "scope": true, "currency": true, "reset_at": true, "amount": true, "remaining": true}
	if decoded["remaining"] != "0.000000000000" {
		t.Errorf("scoped payload missing own-scope remaining: %v", decoded)
	}
	for key, value := range decoded {
		if !allowed[key] {
			t.Errorf("payload key %q not in the events.json payload schema", key)
		}
		if _, ok := value.(string); !ok {
			t.Errorf("payload key %q = %v, want a JSON string", key, value)
		}
	}
	for _, required := range []string{"reason", "scope", "currency"} {
		if _, ok := decoded[required]; !ok {
			t.Errorf("payload missing required key %q", required)
		}
	}

	exhausted := billing.Notice{ID: testBillingNoticeID, Type: "billing.credit_exhausted", Reason: "credit_reserved", Scope: "company", Currency: "EUR", ResetAt: stringPointer("2026-12-01T00:00:00+00:00"), Amount: stringPointer("10.00"), Remaining: stringPointer("0.000000000000")}
	event, ok = noticeEvent(exhausted)
	if !ok {
		t.Fatal("credit exhausted notice rejected")
	}
	encoded, err = json.Marshal(event.Payload)
	if err != nil {
		t.Fatalf("payload marshal: %v", err)
	}
	decoded = map[string]any{}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("payload decode: %v", err)
	}
	for _, forbidden := range []string{"reset_at", "amount", "balance", "remaining"} {
		if _, ok := decoded[forbidden]; ok {
			t.Errorf("credit_exhausted payload carries %q: the balance is never claimed or exposed", forbidden)
		}
	}
	if decoded["reason"] != "credit_reserved" || decoded["scope"] != "company" {
		t.Fatalf("credit_exhausted payload = %v, want reason and scope passthrough", decoded)
	}
}

func jsonStringLiteral(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
