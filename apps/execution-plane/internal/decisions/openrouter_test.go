package decisions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type ledger struct {
	intents        []usage.Intent
	observed       []usage.Observation
	beginErr       error
	finishFailures int
}

func (l *ledger) Begin(_ context.Context, intent usage.Intent) error {
	if l.beginErr != nil {
		return l.beginErr
	}
	l.intents = append(l.intents, intent)
	return nil
}
func (l *ledger) Finish(_ context.Context, _ usage.Intent, observation usage.Observation) error {
	l.observed = append(l.observed, observation)
	if l.finishFailures > 0 {
		l.finishFailures--
		return errors.New("offline")
	}
	return nil
}
func decisionContext() context.Context {
	return usage.WithScope(context.Background(), usage.Scope{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "wsp_a", OriginType: "wiki_operation", OriginID: "wop_a", Purpose: "classification"})
}
func choiceRequest() Request {
	return Request{State: map[string]any{"source": "complete raw text"}, Questions: map[string]Question{"source": {Type: "choice", Instructions: "Choose", Criteria: map[string]string{"cat_a": "Category A", "new_category": "None fits"}}}}
}

const goodResponse = `{"id":"req_1","model":"openai/gpt-6-luna-decisions","provider":"OpenAI","answers":{"source":{"type":"choice","choice":"cat_a","probabilities":{"cat_a":0.9,"new_category":0.1}}},"usage":{"input_tokens":120,"output_tokens":0,"cost":0.00000000123}}`

func TestDecisionsDedicatedWireAndLedger(t *testing.T) {
	recorded := &ledger{}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/alpha/decisions" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Errorf("wrong endpoint/auth")
		}
		if referer := r.Header.Get("HTTP-Referer"); referer != "https://envai.it" {
			t.Errorf("HTTP-Referer = %q, want https://envai.it", referer)
		}
		if title := r.Header.Get("X-OpenRouter-Title"); title != "envai" {
			t.Errorf("X-OpenRouter-Title = %q, want envai", title)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read decision wire: %v", err)
		}
		var wire map[string]json.RawMessage
		if json.NewDecoder(bytes.NewReader(raw)).Decode(&wire) != nil {
			t.Fatal("invalid request")
		}
		if string(wire["model"]) != `"`+Model+`"` || wire["messages"] != nil || wire["state"] == nil || wire["questions"] == nil {
			t.Errorf("wrong decision wire: %v", wire)
		}
		assertNoDecisionOutputCapFields(t, decodeWireWithNumbers(t, raw))
		_, _ = io.WriteString(w, goodResponse)
	}))
	defer server.Close()
	client := NewClient("fixture-key", server.URL+"/api/alpha/decisions", "account", "", recorded)
	result, err := client.Decide(decisionContext(), choiceRequest())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || result.Answers["source"].Choice != "cat_a" || result.InvocationID == "" || len(recorded.intents) != 1 || len(recorded.observed) != 1 {
		t.Fatalf("bad result %+v / %+v", result, recorded)
	}
	observation := recorded.observed[0]
	if observation.Cost == nil || *observation.Cost != "0.000000001230" || observation.RequestID != "req_1" || observation.Currency != "USD" || observation.Status != "completed" {
		t.Fatalf("bad usage %+v", observation)
	}
}

func TestDecisionsMissingZeroFailuresAndNoBlindReplay(t *testing.T) {
	tests := []struct {
		name, body string
		status     int
		wantCost   *string
		wantStatus string
		wantErr    error
	}{
		{"missing", strings.Replace(goodResponse, `,"cost":0.00000000123`, "", 1), 200, nil, "completed", nil},
		{"zero", strings.Replace(goodResponse, "0.00000000123", "0", 1), 200, pointer("0.000000000000"), "completed", nil},
		{"malformed", `{"answers":{}}`, 200, nil, "failed", ErrInvalidResponse},
		{"unknown choice", strings.Replace(goodResponse, `"choice":"cat_a"`, `"choice":"invented"`, 1), 200, pointer("0.000000001230"), "failed", ErrInvalidResponse},
		{"provider 500", goodResponse, 500, pointer("0.000000001230"), "outcome_unknown", ErrOutcomeUnknown},
		{"provider 429", `{"error":{"message":"fixture-key private prompt"}}`, 429, nil, "failed", &HTTPError{429}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorded := &ledger{}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			_, err := NewClient("fixture-key", server.URL, "account", "", recorded).Decide(decisionContext(), choiceRequest())
			if (err != nil) != (test.wantErr != nil) {
				t.Fatalf("err=%v", err)
			}
			if test.wantErr == ErrOutcomeUnknown && !errors.Is(err, ErrOutcomeUnknown) {
				t.Fatal(err)
			}
			if calls != 1 || len(recorded.observed) != 1 {
				t.Fatalf("blind retry or missing record %d %+v", calls, recorded)
			}
			got := recorded.observed[0]
			if got.Status != test.wantStatus || (got.Cost == nil) != (test.wantCost == nil) {
				t.Fatalf("observation %+v", got)
			}
			if got.Cost != nil && *got.Cost != *test.wantCost {
				t.Fatal(*got.Cost)
			}
			if err != nil && strings.Contains(err.Error(), "fixture-key") {
				t.Fatal("provider body leaked")
			}
		})
	}
}

func TestDecisionsIntentFailurePreventsCallAndObservationRetriesOnly(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; _, _ = io.WriteString(w, goodResponse) }))
	defer server.Close()
	broken := &ledger{beginErr: errors.New("db unavailable")}
	if _, err := NewClient("fixture", server.URL, "account", "", broken).Decide(decisionContext(), choiceRequest()); !errors.Is(err, usage.ErrUntracked) {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("untracked provider call")
	}
	recovering := &ledger{finishFailures: 2}
	if _, err := NewClient("fixture", server.URL, "account", "", recovering).Decide(decisionContext(), choiceRequest()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(recovering.observed) != 3 {
		t.Fatalf("calls=%d observations=%d", calls, len(recovering.observed))
	}
	permanent := &ledger{finishFailures: 3}
	if _, err := NewClient("fixture", server.URL, "account", "", permanent).Decide(decisionContext(), choiceRequest()); !errors.Is(err, usage.ErrPending) {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal("provider replayed on observation failure")
	}
}

func TestDecisionsValidationAndTransport(t *testing.T) {
	invalid := []Request{{}, {State: "x", Questions: map[string]Question{"x": {Type: "choice", Instructions: "a", Criteria: map[string]string{"a": "a"}}}}, {State: "x", Questions: map[string]Question{"x": {Type: "noul", Instructions: "a", Criteria: map[string]string{"yes": "a"}}}}, {State: "x", Questions: map[string]Question{"x": {Type: "chat", Instructions: "a"}}}}
	for _, request := range invalid {
		if request.Validate() == nil {
			t.Fatal("invalid question accepted")
		}
	}
	request := choiceRequest()
	for n := 0; n < MaxQuestions+1; n++ {
		request.Questions[strings.Repeat("a", n+1)] = request.Questions["source"]
	}
	if request.Validate() == nil {
		t.Fatal("question cap ignored")
	}
	recorder := &ledger{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, _, _ := w.(http.Hijacker).Hijack()
		_ = connection.Close()
	}))
	defer server.Close()
	if _, err := NewClient("fixture", server.URL, "account", "", recorder).Decide(decisionContext(), choiceRequest()); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	if len(recorder.observed) != 1 || recorder.observed[0].Status != "outcome_unknown" {
		t.Fatal("unknown attempt not tracked")
	}
	if _, err := NewClient("", server.URL, "account", "", recorder).Decide(decisionContext(), choiceRequest()); err == nil {
		t.Fatal("missing key accepted")
	}
	noul := Request{State: "x", Questions: map[string]Question{"a": {Type: "noul", Instructions: "Relevant?", Criteria: map[string]string{"true": "yes", "false": "no"}}}}
	if err := noul.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, score := range []float64{-1, 1.1} {
		response := Response{Model: Model, Answers: map[string]Answer{"a": {Type: "noul", Noul: &score}}}
		if response.Validate(noul) == nil {
			t.Fatal("invalid probability accepted")
		}
	}
}
func TestDecisionsCustomModelWireLedgerAndDefault(t *testing.T) {
	var mu sync.Mutex
	wireModels := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire struct {
			Model string `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&wire) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		wireModels = append(wireModels, wire.Model)
		mu.Unlock()
		_, _ = io.WriteString(w, strings.Replace(goodResponse, `"model":"`+Model+`"`, fmt.Sprintf(`"model":%q`, wire.Model+"-served"), 1))
	}))
	defer server.Close()
	custom := &ledger{}
	client := NewClient("fixture-key", server.URL, "account", "  custom/model-7  ", custom)
	if client.Model != "custom/model-7" || client.Endpoint != server.URL {
		t.Fatal(client)
	}
	result, err := client.Decide(decisionContext(), choiceRequest())
	if err != nil || result.Model != "custom/model-7-served" {
		t.Fatal(result, err)
	}
	if len(custom.intents) != 1 || custom.intents[0].Model != "custom/model-7" || custom.intents[0].Account != "account" || custom.intents[0].Provider != "openrouter" {
		t.Fatalf("requested model missing from ledger: %+v", custom.intents)
	}
	observed := custom.observed[0]
	if observed.Model != "custom/model-7-served" || observed.Cost == nil || *observed.Cost != "0.000000001230" || observed.Status != "completed" || observed.RequestID != "req_1" {
		t.Fatalf("served provenance changed: %+v", observed)
	}
	defaulted := &ledger{}
	client = NewClient("fixture-key", server.URL, "account", "   ", defaulted)
	if client.Model != Model {
		t.Fatal(client.Model)
	}
	if _, err = client.Decide(decisionContext(), choiceRequest()); err != nil {
		t.Fatal(err)
	}
	if len(defaulted.intents) != 1 || defaulted.intents[0].Model != Model {
		t.Fatalf("default model not applied: %+v", defaulted.intents)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(wireModels) != 2 || wireModels[0] != "custom/model-7" || wireModels[1] != Model {
		t.Fatalf("wire models: %v", wireModels)
	}
}

func TestDecisionsIndependentClientsDoNotCrossContaminate(t *testing.T) {
	var mu sync.Mutex
	wireModels := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire struct {
			Model string `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&wire) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		wireModels = append(wireModels, wire.Model)
		mu.Unlock()
		_, _ = io.WriteString(w, strings.Replace(goodResponse, `"model":"`+Model+`"`, fmt.Sprintf(`"model":%q`, wire.Model+"-served"), 1))
	}))
	defer server.Close()
	type run struct {
		model string
		rec   *ledger
	}
	runs := []run{{"alpha/model", &ledger{}}, {"beta/model", &ledger{}}}
	results := make(chan string, len(runs))
	var wg sync.WaitGroup
	for _, item := range runs {
		wg.Add(1)
		go func(item run) {
			defer wg.Done()
			client := NewClient("fixture-key", server.URL, "account", item.model, item.rec)
			response, err := client.Decide(decisionContext(), choiceRequest())
			if err != nil {
				results <- "error: " + err.Error()
				return
			}
			results <- response.Model
		}(item)
	}
	wg.Wait()
	close(results)
	for _, item := range runs {
		if len(item.rec.intents) != 1 || item.rec.intents[0].Model != item.model {
			t.Fatalf("requested model cross-contaminated: %+v", item.rec.intents)
		}
		if len(item.rec.observed) != 1 || item.rec.observed[0].Model != item.model+"-served" {
			t.Fatalf("served model cross-contaminated: %+v", item.rec.observed)
		}
	}
	served := []string{}
	for value := range results {
		served = append(served, value)
	}
	sort.Strings(served)
	if len(served) != 2 || served[0] != "alpha/model-served" || served[1] != "beta/model-served" {
		t.Fatal(served)
	}
	mu.Lock()
	defer mu.Unlock()
	sort.Strings(wireModels)
	if len(wireModels) != 2 || wireModels[0] != "alpha/model" || wireModels[1] != "beta/model" {
		t.Fatalf("wire models: %v", wireModels)
	}
}

func TestDecisionsEmptyModelInstanceRejectedBeforeProvider(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; _, _ = io.WriteString(w, goodResponse) }))
	defer server.Close()
	recorded := &ledger{}
	client := &Client{HTTP: server.Client(), Endpoint: server.URL, APIKey: "fixture-key", Account: "account", Recorder: recorded}
	if _, err := client.Decide(decisionContext(), choiceRequest()); err == nil || !strings.Contains(err.Error(), "model not configured") {
		t.Fatal(err)
	}
	client.Model = "   "
	if _, err := client.Decide(decisionContext(), choiceRequest()); err == nil {
		t.Fatal("blank model accepted")
	}
	if calls != 0 || len(recorded.intents) != 0 || len(recorded.observed) != 0 {
		t.Fatalf("provider or ledger touched before model validation: calls=%d intents=%d observations=%d", calls, len(recorded.intents), len(recorded.observed))
	}
}

type decisionBilling struct {
	enabled     bool
	reservation billing.Reservation
	reserveErr  error
	intents     []usage.Intent
	operations  []string
	settles     int
	releases    []string
	releaseErr  error
}

func (b *decisionBilling) Enabled() bool { return b.enabled }

func (b *decisionBilling) Reserve(_ context.Context, intent usage.Intent, operation string) (billing.Reservation, error) {
	b.intents = append(b.intents, intent)
	b.operations = append(b.operations, operation)
	return b.reservation, b.reserveErr
}

func (b *decisionBilling) Settle(context.Context, usage.Intent, string) (billing.Settlement, []billing.Notice, error) {
	b.settles++
	return billing.Settlement{ReservationID: b.reservation.ReservationID, Status: "settled"}, nil, nil
}

func (b *decisionBilling) Release(_ context.Context, _ usage.Intent, reservationID string) error {
	b.releases = append(b.releases, reservationID)
	return b.releaseErr
}

func decisionSpendBoundsReservations() map[string]billing.Reservation {
	const reservationID = "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	return map[string]billing.Reservation{
		"negative cap with malformed prompt":                  {ReservationID: reservationID, MaxAmount: "0.003", Currency: "EUR", MaxTokens: -1, MaxPrice: billing.MaxPrice{Prompt: "abc", Completion: "4", Request: "0"}, Status: "held"},
		"zero cap with partial rates":                         {ReservationID: reservationID, MaxAmount: "0.003", Currency: "EUR", MaxTokens: 0, MaxPrice: billing.MaxPrice{Completion: "0.002000000000"}, Status: "held"},
		"zero cap with negative rate":                         {ReservationID: reservationID, MaxAmount: "0.003", Currency: "EUR", MaxTokens: 0, MaxPrice: billing.MaxPrice{Prompt: "-1", Completion: "4", Request: "0"}, Status: "held"},
		"former cap with partial prompt rate":                 {ReservationID: reservationID, MaxTokens: 235929, MaxPrice: billing.MaxPrice{Prompt: "1"}, Status: "held"},
		"former cap with partial prompt and completion rates": {ReservationID: reservationID, MaxTokens: 235929, MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4"}, Status: "held"},
		"former cap with image only rate":                     {ReservationID: reservationID, MaxTokens: 235929, MaxPrice: billing.MaxPrice{Image: "0.01"}, Status: "held"},
		"garbage rate":                                        {ReservationID: reservationID, MaxTokens: 500, MaxPrice: billing.MaxPrice{Prompt: "abc", Completion: "4"}, Status: "held"},
		"negative rate":                                       {ReservationID: reservationID, MaxTokens: 500, MaxPrice: billing.MaxPrice{Prompt: "-1", Completion: "4"}, Status: "held"},
	}
}

func decisionIgnoredLegacyCapReservations() map[string]billing.Reservation {
	const reservationID = "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	return map[string]billing.Reservation{
		"negative with valid rates":   {ReservationID: reservationID, MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: -1, MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0", Image: "0.01"}, Status: "held"},
		"zero with absent rates":      {ReservationID: reservationID, MaxAmount: "1.000000000000", Currency: "EUR", MaxTokens: 0, Status: "held"},
		"former cap with valid rates": {ReservationID: reservationID, MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 235929, MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}, Status: "held"},
		"huge with absent rates":      {ReservationID: reservationID, MaxAmount: "1.000000000000", Currency: "EUR", MaxTokens: int(^uint(0) >> 1), Status: "held"},
	}
}

func completeDecisionReservation() billing.Reservation {
	return billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 235929, MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0", Image: "0.01"}, Status: "held"}
}

func emptyPriceDecisionReservation() billing.Reservation {
	return billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "1.000000000000", Currency: "EUR", MaxTokens: -1, Status: "held"}
}

func TestApplyDecisionSpendBoundsCanonicalPassthroughOmitsLegacyOutputCap(t *testing.T) {
	policy := openrouter.ProviderRouting{Only: openrouter.Policy().Only, AllowFallbacks: new(bool)}
	wire := decisionWireRequest{Model: Model, Provider: decisionProviderRouting{ProviderRouting: policy}}
	if err := applyDecisionSpendBounds(&wire, completeDecisionReservation()); err != nil {
		t.Fatalf("applyDecisionSpendBounds: %v", err)
	}
	if wire.Provider.MaxPrice == nil || wire.Provider.MaxPrice.Prompt != "1" || wire.Provider.MaxPrice.Completion != "4" || wire.Provider.MaxPrice.Request != "0" || wire.Provider.MaxPrice.Image != "0.01" {
		t.Fatalf("max_price rates = %+v, want exact per-million passthrough 1/4/0/0.01", wire.Provider.MaxPrice)
	}
	if wire.Provider.RequireParameters == nil || !*wire.Provider.RequireParameters {
		t.Fatal("require_parameters not set")
	}
	if len(wire.Provider.Only) != len(openrouter.TrustedProviders()) || wire.Provider.AllowFallbacks == nil || *wire.Provider.AllowFallbacks {
		t.Fatal("decision provider routing policy disturbed")
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	decoded := decodeWireWithNumbers(t, encoded)
	assertDecisionWireOmitsOutputCaps(t, decoded)
	provider, ok := decoded["provider"].(map[string]any)
	if !ok {
		t.Fatalf("provider wire = %v", decoded["provider"])
	}
	maxPrice, ok := provider["max_price"].(map[string]any)
	if !ok {
		t.Fatalf("max_price wire = %v", provider["max_price"])
	}
	for field, want := range map[string]string{"prompt": "1", "completion": "4", "request": "0", "image": "0.01"} {
		value, ok := maxPrice[field].(string)
		if !ok || value != want {
			t.Errorf("max_price.%s wire = %v, want %q as a JSON string", field, maxPrice[field], want)
		}
	}
	if _, ok := maxPrice["total"]; ok {
		t.Error("total budget key on the provider wire")
	}
}

func TestApplyDecisionSpendBoundsOmitsImageRateWhenAbsent(t *testing.T) {
	reservation := completeDecisionReservation()
	reservation.MaxPrice.Image = ""
	wire := decisionWireRequest{Model: Model, Provider: decisionProviderRouting{ProviderRouting: openrouter.Policy()}}
	if err := applyDecisionSpendBounds(&wire, reservation); err != nil {
		t.Fatalf("applyDecisionSpendBounds: %v", err)
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	decoded := decodeWireWithNumbers(t, encoded)
	assertDecisionWireOmitsOutputCaps(t, decoded)
	provider, ok := decoded["provider"].(map[string]any)
	if !ok {
		t.Fatalf("provider wire = %v", decoded["provider"])
	}
	maxPrice, ok := provider["max_price"].(map[string]any)
	if !ok {
		t.Fatalf("max_price wire = %v", provider["max_price"])
	}
	for field, want := range map[string]string{"prompt": "1", "completion": "4", "request": "0"} {
		value, ok := maxPrice[field].(string)
		if !ok || value != want {
			t.Errorf("max_price.%s wire = %v, want %q as a JSON string", field, maxPrice[field], want)
		}
	}
	if _, ok := maxPrice["image"]; ok {
		t.Errorf("max_price.image wire = %v, want omitted without a reservation image rate", maxPrice["image"])
	}
}

func TestApplyDecisionSpendBoundsAllowsEmptyRatesWithoutOptionsCap(t *testing.T) {
	wire := decisionWireRequest{Model: Model, Provider: decisionProviderRouting{ProviderRouting: openrouter.Policy()}}
	if err := applyDecisionSpendBounds(&wire, emptyPriceDecisionReservation()); err != nil {
		t.Fatalf("applyDecisionSpendBounds: %v", err)
	}
	if wire.Provider.MaxPrice != nil {
		t.Fatalf("max_price = %+v, want omitted for an empty quote rate set", wire.Provider.MaxPrice)
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	decoded := decodeWireWithNumbers(t, encoded)
	if decoded["model"] != Model {
		t.Fatalf("requested model changed: %v", decoded["model"])
	}
	assertDecisionWireOmitsOutputCaps(t, decoded)
	provider, ok := decoded["provider"].(map[string]any)
	if !ok {
		t.Fatalf("provider wire = %v", decoded["provider"])
	}
	if _, ok := provider["max_price"]; ok {
		t.Fatalf("max_price present for an empty quote rate set: %v", provider["max_price"])
	}
	if provider["require_parameters"] != true {
		t.Error("require_parameters missing on the wire")
	}
}

func TestApplyDecisionSpendBoundsFailClosedOnInvalidReservation(t *testing.T) {
	for name, reservation := range decisionSpendBoundsReservations() {
		t.Run(name, func(t *testing.T) {
			wire := decisionWireRequest{Provider: decisionProviderRouting{ProviderRouting: openrouter.Policy()}}
			if err := applyDecisionSpendBounds(&wire, reservation); !errors.Is(err, errDecisionSpendBound) {
				t.Fatalf("error = %v, want errDecisionSpendBound", err)
			}
			if wire.Provider.MaxPrice != nil || wire.Provider.RequireParameters != nil {
				t.Fatalf("wire mutated by failed bounds: provider=%+v", wire.Provider)
			}
			encoded, err := json.Marshal(wire)
			if err != nil {
				t.Fatalf("marshal wire: %v", err)
			}
			assertNoDecisionOutputCapFields(t, decodeWireWithNumbers(t, encoded))
		})
	}
}

func TestApplyDecisionSpendBoundsIgnoresLegacyTokenBounds(t *testing.T) {
	for name, reservation := range decisionIgnoredLegacyCapReservations() {
		t.Run(name, func(t *testing.T) {
			allowFallbacks := false
			policy := openrouter.ProviderRouting{Only: openrouter.TrustedProviders(), Order: []string{"openai"}, AllowFallbacks: &allowFallbacks}
			wire := decisionWireRequest{Model: Model, Provider: decisionProviderRouting{ProviderRouting: policy}}
			if err := applyDecisionSpendBounds(&wire, reservation); err != nil {
				t.Fatalf("applyDecisionSpendBounds with legacy cap %d: %v", reservation.MaxTokens, err)
			}
			encoded, err := json.Marshal(wire)
			if err != nil {
				t.Fatalf("marshal wire: %v", err)
			}
			decoded := decodeWireWithNumbers(t, encoded)
			assertDecisionWireOmitsOutputCaps(t, decoded)
			provider := decoded["provider"].(map[string]any)
			if provider["require_parameters"] != true {
				t.Fatalf("require_parameters = %v, want true", provider["require_parameters"])
			}
			order, ok := provider["order"].([]any)
			if !ok || len(order) != 1 || order[0] != "openai" {
				t.Fatalf("provider.order = %v, want [openai]", provider["order"])
			}
			if provider["allow_fallbacks"] != false {
				t.Fatalf("provider.allow_fallbacks = %v, want false", provider["allow_fallbacks"])
			}
			if _, hasMaxPrice := provider["max_price"]; hasMaxPrice != (reservation.MaxPrice != (billing.MaxPrice{})) {
				t.Fatalf("max_price presence = %v, want rates %+v", hasMaxPrice, reservation.MaxPrice)
			}
		})
	}
}

func TestApplyDecisionSpendBoundsDisabledLegacy(t *testing.T) {
	wire := decisionWireRequest{Provider: decisionProviderRouting{ProviderRouting: openrouter.Policy()}}
	if err := applyDecisionSpendBounds(&wire, billing.Reservation{}); err != nil {
		t.Fatalf("applyDecisionSpendBounds: %v", err)
	}
	if wire.Provider.MaxPrice != nil || wire.Provider.RequireParameters != nil {
		t.Fatal("empty reservation changed the wire")
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatalf("marshal wire: %v", err)
	}
	assertNoDecisionOutputCapFields(t, decodeWireWithNumbers(t, encoded))
}

func TestDecisionsReservationBoundsOnWireAndSettlement(t *testing.T) {
	wireCh := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		wireCh <- body
		_, _ = io.WriteString(w, goodResponse)
	}))
	defer server.Close()
	recorded := &ledger{}
	billingLedger := &decisionBilling{enabled: true, reservation: completeDecisionReservation()}
	client := NewClient("fixture-key", server.URL, "account", "", recorded)
	client.Billing = billingLedger
	if _, err := client.Decide(decisionContext(), choiceRequest()); err != nil {
		t.Fatal(err)
	}
	wire := decodeWireWithNumbers(t, <-wireCh)
	assertDecisionWireOmitsOutputCaps(t, wire)
	provider, ok := wire["provider"].(map[string]any)
	if !ok {
		t.Fatalf("provider wire = %v", wire["provider"])
	}
	maxPrice, ok := provider["max_price"].(map[string]any)
	if !ok {
		t.Fatalf("max_price wire = %v", provider["max_price"])
	}
	for field, want := range map[string]string{"prompt": "1", "completion": "4", "request": "0", "image": "0.01"} {
		value, ok := maxPrice[field].(string)
		if !ok || value != want {
			t.Errorf("max_price.%s wire = %v, want %q as a JSON string", field, maxPrice[field], want)
		}
	}
	if provider["require_parameters"] != true {
		t.Error("require_parameters missing on the wire")
	}
	if _, ok := maxPrice["total"]; ok {
		t.Error("total budget key on the provider wire")
	}
	if wire["messages"] != nil || wire["state"] == nil || wire["questions"] == nil {
		t.Errorf("decision wire shape changed: %v", wire)
	}
	if billingLedger.settles != 1 {
		t.Fatalf("settlements = %d", billingLedger.settles)
	}
	if len(billingLedger.releases) != 0 {
		t.Fatalf("releases = %v, want none for a completed call", billingLedger.releases)
	}
	observed := recorded.observed[0]
	if observed.Status != "completed" || observed.Cost == nil || *observed.Cost != "0.000000001230" {
		t.Fatalf("actual cost observation changed: %+v", observed)
	}
}

func TestDecisionsEmptyPriceReservationKeepsRequestedModelWithoutOptionsCap(t *testing.T) {
	for name, maxAmount := range map[string]string{"median hold": "0.700000000000", "fallback hold": "1.000000000000"} {
		t.Run(name, func(t *testing.T) {
			wireCh := make(chan []byte, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				wireCh <- body
				_, _ = io.WriteString(w, goodResponse)
			}))
			defer server.Close()
			recorded := &ledger{}
			reservation := emptyPriceDecisionReservation()
			reservation.MaxAmount = maxAmount
			billingLedger := &decisionBilling{enabled: true, reservation: reservation}
			client := NewClient("fixture-key", server.URL, "account", "", recorded)
			client.Billing = billingLedger
			result, err := client.Decide(decisionContext(), choiceRequest())
			if err != nil || result.InvocationID == "" {
				t.Fatalf("result=%+v error=%v", result, err)
			}
			wire := decodeWireWithNumbers(t, <-wireCh)
			if wire["model"] != Model {
				t.Fatalf("requested model changed: %v", wire["model"])
			}
			assertDecisionWireOmitsOutputCaps(t, wire)
			provider, ok := wire["provider"].(map[string]any)
			if !ok {
				t.Fatalf("provider wire = %v", wire["provider"])
			}
			if _, ok := provider["max_price"]; ok {
				t.Fatalf("max_price present for unresolved rates: %v", provider["max_price"])
			}
			if len(recorded.intents) != 1 || recorded.intents[0].Model != Model {
				t.Fatalf("requested model missing from the ledger: %+v", recorded.intents)
			}
			if len(recorded.observed) != 1 || recorded.observed[0].Cost == nil || *recorded.observed[0].Cost != "0.000000001230" {
				t.Fatalf("actual cost lost: %+v", recorded.observed)
			}
			if billingLedger.settles != 1 || len(billingLedger.releases) != 0 {
				t.Fatalf("settles=%d releases=%v", billingLedger.settles, billingLedger.releases)
			}
		})
	}
}

func TestDecisionsReserveOperationComesFromPersistedPhaseThenPurpose(t *testing.T) {
	cases := []struct {
		name     string
		origin   string
		purpose  string
		phase    string
		expected string
	}{
		{"classification with phase", "classification", "phase_classification", "inbox", "decisions"},
		{"classification without phase", "classification", "phase_classification", "", "decisions"},
		{"wiki inbox classification", "wiki_operation", "classification", "inbox", "inbox"},
		{"wiki inbox reclassification", "wiki_operation", "reclassification", "inbox", "inbox"},
		{"turn category query without phase", "turn", "category_query", "", "category_query"},
		{"phase precedence over purpose", "wiki_operation", "classification", "outbox", "outbox"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, goodResponse)
			}))
			defer server.Close()
			recorded := &ledger{}
			billingLedger := &decisionBilling{enabled: true, reservation: emptyPriceDecisionReservation()}
			client := NewClient("fixture-key", server.URL, "account", "", recorded)
			client.Billing = billingLedger
			scope := usage.Scope{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "wsp_a", OriginType: tc.origin, OriginID: "origin_a", Purpose: tc.purpose, Phase: tc.phase}
			if _, err := client.Decide(usage.WithScope(context.Background(), scope), choiceRequest()); err != nil {
				t.Fatal(err)
			}
			if len(billingLedger.operations) != 1 || billingLedger.operations[0] != tc.expected {
				t.Fatalf("operations = %v, want [%s]", billingLedger.operations, tc.expected)
			}
			if len(billingLedger.intents) != 1 {
				t.Fatalf("reservation intents = %d", len(billingLedger.intents))
			}
			intent := billingLedger.intents[0]
			if intent.Scope.Purpose != tc.purpose || intent.Scope.Phase != tc.phase {
				t.Fatalf("reservation scope = %+v, want purpose %q phase %q", intent.Scope, tc.purpose, tc.phase)
			}
			if intent.OwnerToken == "" || len(recorded.intents) != 1 || intent.OwnerToken != recorded.intents[0].OwnerToken {
				t.Fatalf("owner token changed: intent=%q recorded=%+v", intent.OwnerToken, recorded.intents)
			}
			if billingLedger.settles != 1 || len(billingLedger.releases) != 0 {
				t.Fatalf("settles=%d releases=%v", billingLedger.settles, billingLedger.releases)
			}
		})
	}
}

func TestDecisionsBillingDeniedUnknownAndActualSettlement(t *testing.T) {
	cases := []struct {
		name        string
		reservation billing.Reservation
		reserveErr  error
		status      int
		body        string
		calls       int
		wantStatus  string
		wantCode    string
		unknown     bool
	}{
		{"denied", billing.Reservation{}, &billing.DenialError{Code: "billing_wallet_insufficient"}, 200, goodResponse, 0, "failed", "billing_denied", false},
		{"unknown", completeDecisionReservation(), nil, 500, goodResponse, 1, "outcome_unknown", "http_500", true},
		{"actual", completeDecisionReservation(), nil, 200, goodResponse, 1, "completed", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			recorded := &ledger{}
			billingLedger := &decisionBilling{enabled: true, reservation: tc.reservation, reserveErr: tc.reserveErr}
			client := NewClient("fixture-key", server.URL, "account", "", recorded)
			client.Billing = billingLedger
			_, err := client.Decide(decisionContext(), choiceRequest())
			if tc.unknown && !errors.Is(err, ErrOutcomeUnknown) {
				t.Fatalf("error = %v, want ErrOutcomeUnknown", err)
			}
			if tc.reserveErr != nil && err == nil {
				t.Fatal("denied reservation returned no error")
			}
			if calls != tc.calls {
				t.Fatalf("provider calls = %d, want %d", calls, tc.calls)
			}
			if len(recorded.observed) != 1 || recorded.observed[0].Status != tc.wantStatus || recorded.observed[0].ErrorCode != tc.wantCode {
				t.Fatalf("observation = %+v", recorded.observed)
			}
			if tc.reserveErr != nil {
				if billingLedger.settles != 0 || len(billingLedger.releases) != 0 {
					t.Fatalf("denied settles=%d releases=%v", billingLedger.settles, billingLedger.releases)
				}
				return
			}
			if billingLedger.settles != 1 || len(billingLedger.releases) != 0 {
				t.Fatalf("settles=%d releases=%v", billingLedger.settles, billingLedger.releases)
			}
			if tc.wantStatus == "completed" && (recorded.observed[0].Cost == nil || *recorded.observed[0].Cost != "0.000000001230") {
				t.Fatalf("actual cost lost: %+v", recorded.observed[0])
			}
		})
	}
}

func TestDecisionsMalformedReservationFailsClosedBeforeProvider(t *testing.T) {
	for name, reservation := range decisionSpendBoundsReservations() {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; _, _ = io.WriteString(w, goodResponse) }))
			defer server.Close()
			recorded := &ledger{}
			billingLedger := &decisionBilling{enabled: true, reservation: reservation}
			client := NewClient("fixture-key", server.URL, "account", "", recorded)
			client.Billing = billingLedger
			_, err := client.Decide(decisionContext(), choiceRequest())
			if !errors.Is(err, errDecisionSpendBound) {
				t.Fatalf("error = %v, want errDecisionSpendBound", err)
			}
			if calls != 0 {
				t.Fatalf("provider called %d times on malformed reservation", calls)
			}
			if billingLedger.settles != 0 {
				t.Fatalf("settlements = %d on rejected reservation", billingLedger.settles)
			}
			if len(billingLedger.releases) != 1 || billingLedger.releases[0] != reservation.ReservationID {
				t.Fatalf("releases = %v, want exactly the no-call release of the held reservation", billingLedger.releases)
			}
			if len(recorded.observed) != 1 || recorded.observed[0].Status != "cancelled" || recorded.observed[0].ErrorCode != "provider_not_submitted" {
				t.Fatalf("no-call decision not recorded: %+v", recorded.observed)
			}
		})
	}
}

func TestDecisionsBoundsReleaseFailurePropagatesAndNeverSettles(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; _, _ = io.WriteString(w, goodResponse) }))
	defer server.Close()
	recorded := &ledger{}
	billingLedger := &decisionBilling{enabled: true, releaseErr: errors.New("release unavailable"), reservation: decisionSpendBoundsReservations()["garbage rate"]}
	client := NewClient("fixture-key", server.URL, "account", "", recorded)
	client.Billing = billingLedger
	_, err := client.Decide(decisionContext(), choiceRequest())
	if !errors.Is(err, errDecisionSpendBound) || !strings.Contains(err.Error(), "release unavailable") {
		t.Fatalf("error = %v, want the bound error joined with the release failure", err)
	}
	if calls != 0 || billingLedger.settles != 0 || len(billingLedger.releases) != 1 {
		t.Fatalf("calls=%d settles=%d releases=%v", calls, billingLedger.settles, billingLedger.releases)
	}
}

func TestDecisionsBoundsNoCallProofFailureKeepsHold(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; _, _ = io.WriteString(w, goodResponse) }))
	defer server.Close()
	recorded := &ledger{finishFailures: 999}
	billingLedger := &decisionBilling{enabled: true, reservation: decisionSpendBoundsReservations()["garbage rate"]}
	client := NewClient("fixture-key", server.URL, "account", "", recorded)
	client.Billing = billingLedger
	_, err := client.Decide(decisionContext(), choiceRequest())
	if !errors.Is(err, errDecisionSpendBound) || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("error = %v, want the bound error joined with the metadata failure", err)
	}
	if calls != 0 || billingLedger.settles != 0 || len(billingLedger.releases) != 0 {
		t.Fatalf("calls=%d settles=%d releases=%v, want the hold kept until recovery", calls, billingLedger.settles, billingLedger.releases)
	}
}

var decisionAutomaticTokenBoundKeys = map[string]bool{
	"max_tokens":            true,
	"max_completion_tokens": true,
	"max_output_tokens":     true,
	"maxtokens":             true,
	"maxcompletiontokens":   true,
	"maxoutputtokens":       true,
}

func assertNoDecisionOutputCapFields(t *testing.T, wire map[string]any) {
	t.Helper()
	assertNoDecisionOutputCapFieldsInValue(t, wire, "request")
	provider, ok := wire["provider"].(map[string]any)
	if !ok {
		return
	}
	if _, ok := provider["options"]; ok {
		t.Fatalf("provider.options must be absent: %v", provider["options"])
	}
}

func assertNoDecisionOutputCapFieldsInValue(t *testing.T, value any, path string) {
	t.Helper()
	switch typed := value.(type) {
	case map[string]any:
		for key, nested := range typed {
			if decisionAutomaticTokenBoundKeys[strings.ToLower(key)] {
				t.Fatalf("automatic token bound %s.%s = %v", path, key, nested)
			}
			assertNoDecisionOutputCapFieldsInValue(t, nested, path+"."+key)
		}
	case []any:
		for index, nested := range typed {
			assertNoDecisionOutputCapFieldsInValue(t, nested, fmt.Sprintf("%s[%d]", path, index))
		}
	}
}

func assertDecisionWireOmitsOutputCaps(t *testing.T, wire map[string]any) {
	t.Helper()
	assertNoDecisionOutputCapFields(t, wire)
	provider, ok := wire["provider"].(map[string]any)
	if !ok {
		t.Fatalf("provider wire = %v", wire["provider"])
	}
	only, ok := provider["only"].([]any)
	if !ok {
		t.Fatalf("provider.only wire = %v", provider["only"])
	}
	trusted := openrouter.TrustedProviders()
	if len(only) != len(trusted) {
		t.Fatalf("provider.only has %d entries, want %d", len(only), len(trusted))
	}
	seen := make(map[string]bool, len(only))
	for _, raw := range only {
		slug, ok := raw.(string)
		if !ok {
			t.Fatalf("provider.only entry = %v", raw)
		}
		seen[slug] = true
	}
	for _, slug := range trusted {
		if !seen[slug] {
			t.Fatalf("provider.only misses trusted provider %q", slug)
		}
	}
}

func decodeWireWithNumbers(t *testing.T, body []byte) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var decoded map[string]any
	if decoder.Decode(&decoded) != nil {
		t.Fatal("invalid wire")
	}
	return decoded
}

func pointer(value string) *string { return &value }
