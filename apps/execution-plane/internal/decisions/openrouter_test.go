package decisions

import (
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
		var wire map[string]json.RawMessage
		if json.NewDecoder(r.Body).Decode(&wire) != nil {
			t.Fatal("invalid request")
		}
		if string(wire["model"]) != `"`+Model+`"` || wire["messages"] != nil || wire["state"] == nil || wire["questions"] == nil {
			t.Errorf("wrong decision wire: %v", wire)
		}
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

func pointer(value string) *string { return &value }
