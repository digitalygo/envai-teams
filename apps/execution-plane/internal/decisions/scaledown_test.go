package decisions

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
)

func TestScaleDownPinnedDecisionsWireAndProvenance(t *testing.T) {
	recorded := &ledger{}
	sharedOnly := openrouter.Policy().Only
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire struct {
			Model     string                     `json:"model"`
			State     map[string]string          `json:"state"`
			Questions map[string]Question        `json:"questions"`
			Provider  openrouter.ProviderRouting `json:"provider"`
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/alpha/decisions" || r.Header.Get("Authorization") != "Bearer fixture-key" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("incorrect Decisions request transport")
		}
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if wire.Model != "openai/gpt-6-luna-decisions" || wire.State["source"] != "complete raw text" || len(wire.Questions) != 1 {
			t.Errorf("incorrect classifier request: %+v", wire)
		}
		if !slices.Equal(wire.Provider.Only, sharedOnly) || len(wire.Provider.Only) != 36 || !slices.Contains(wire.Provider.Only, "openai") || wire.Provider.AllowFallbacks == nil || *wire.Provider.AllowFallbacks || len(wire.Provider.Order) != 0 {
			t.Errorf("classifier routing is not the shared provider allowlist: %+v", wire.Provider)
		}
		_, _ = io.WriteString(w, strings.Replace(goodResponse, `"model":"openai/gpt-6-luna-decisions"`, `"model":"openai/gpt-6-luna-decisions-20261014"`, 1))
	}))
	defer server.Close()
	client := NewClient("fixture-key", "", "account", "", recorded)
	if client.Endpoint != "https://openrouter.ai/api/alpha/decisions" {
		t.Fatal(client.Endpoint)
	}
	client.Endpoint = server.URL + "/api/alpha/decisions"
	result, err := client.Decide(decisionContext(), choiceRequest())
	if err != nil || len(recorded.intents) != 1 || len(recorded.observed) != 1 {
		t.Fatalf("result=%+v error=%v ledger=%+v", result, err, recorded)
	}
	intent, observed := recorded.intents[0], recorded.observed[0]
	if intent.Model != "openai/gpt-6-luna-decisions" || intent.Provider != "openrouter" || intent.Account != "account" || result.Provider != "OpenAI" || observed.Model != "openai/gpt-6-luna-decisions-20261014" || result.InvocationID != intent.ID || observed.RequestID != "req_1" {
		t.Fatalf("requested/served provenance changed: %+v %+v %+v", intent, observed, result)
	}
	shared := openrouter.Policy()
	if shared.AllowFallbacks == nil || !*shared.AllowFallbacks {
		t.Fatalf("shared policy default fallback changed: %v", shared.AllowFallbacks)
	}
	if len(shared.Only) != 36 || !slices.Contains(shared.Only, "openai") || !slices.Equal(shared.Only, sharedOnly) {
		t.Fatalf("classifier mutated the shared provider allowlist: %v", shared.Only)
	}
}

func TestScaleDownRejectsIncompleteChoiceDistributions(t *testing.T) {
	tests := map[string]string{
		"missing distribution": `{"type":"choice","choice":"cat_a","confidence":0.9}`,
		"partial distribution": `{"type":"choice","choice":"cat_a","probabilities":{"cat_a":1}}`,
		"unknown option":       `{"type":"choice","choice":"cat_a","probabilities":{"cat_a":0.9,"invented":0.1}}`,
		"unnormalized":         `{"type":"choice","choice":"cat_a","probabilities":{"cat_a":0.9,"new_category":0.9}}`,
		"out of range":         `{"type":"choice","choice":"cat_a","probabilities":{"cat_a":1.1,"new_category":-0.1}}`,
		"wrong type":           `{"type":"noul","noul":0.9}`,
	}
	for name, answer := range tests {
		t.Run(name, func(t *testing.T) {
			calls := 0
			recorded := &ledger{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				_, _ = io.WriteString(w, `{"id":"rejected","model":"openai/gpt-6-luna-decisions","answers":{"source":`+answer+`},"usage":{"input_tokens":120,"output_tokens":0,"cost":0.0000048}}`)
			}))
			defer server.Close()
			_, err := NewClient("fixture-key", server.URL, "account", "", recorded).Decide(decisionContext(), choiceRequest())
			if !errors.Is(err, ErrInvalidResponse) || calls != 1 || len(recorded.observed) != 1 {
				t.Fatalf("invalid answer accepted or replayed: %v calls=%d", err, calls)
			}
			observed := recorded.observed[0]
			if observed.Status != "failed" || observed.ErrorCode != "invalid_response" || observed.Cost == nil || *observed.Cost != "0.000004800000" || observed.RequestID != "rejected" {
				t.Fatalf("rejected paid response lost accounting: %+v", observed)
			}
		})
	}
}
