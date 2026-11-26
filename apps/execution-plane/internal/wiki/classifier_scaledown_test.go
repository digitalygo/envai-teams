package wiki

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type scaleDownLedger struct {
	intents      []usage.Intent
	observations []usage.Observation
}

func (l *scaleDownLedger) Begin(_ context.Context, intent usage.Intent) error {
	l.intents = append(l.intents, intent)
	return nil
}

func (l *scaleDownLedger) Finish(_ context.Context, _ usage.Intent, observation usage.Observation) error {
	l.observations = append(l.observations, observation)
	return nil
}

func TestScaleDownWikiClassificationAndIndependentRelevance(t *testing.T) {
	for _, incomplete := range []bool{false, true} {
		t.Run(fmt.Sprintf("incomplete=%t", incomplete), func(t *testing.T) {
			recorded := &scaleDownLedger{}
			queryBatches := []int{}
			source := strings.Repeat("Full source content.\n", 2000) + "Final Unicode line: caffè 日本語"
			scores := map[string]float64{}
			index := Index{Revision: 7, IsComplete: true}
			for n := range 405 {
				id := fmt.Sprintf("entry_%04d", n)
				scores[id] = []float64{0, 0.49, 0.5, 0.9, 1}[n%5]
				index.Entries = append(index.Entries, Entry{ID: id, Type: "raw", Path: "raw/" + id + ".md"})
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var wire struct {
					Model     string                        `json:"model"`
					State     json.RawMessage               `json:"state"`
					Questions map[string]decisions.Question `json:"questions"`
					Provider  struct {
						Only           []string `json:"only"`
						AllowFallbacks *bool    `json:"allow_fallbacks"`
					} `json:"provider"`
				}
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if r.URL.Path != "/api/alpha/decisions" || wire.Model != "openai/gpt-6-luna-decisions" || len(wire.Provider.Only) != 37 || !slices.Contains(wire.Provider.Only, "openai") || !slices.Equal(wire.Provider.Only, openrouter.Policy().Only) || wire.Provider.AllowFallbacks == nil || *wire.Provider.AllowFallbacks {
					t.Error("wiki did not use the shared provider policy for Decisions")
				}
				answers := map[string]any{}
				isQuery := false
				for id, question := range wire.Questions {
					if question.Type == "choice" {
						var state struct {
							Documents []ClassificationDocument `json:"documents"`
						}
						if err := json.Unmarshal(wire.State, &state); err != nil || len(state.Documents) != 1 || state.Documents[0].Content != source {
							t.Error("full classification source changed")
						}
						answers[id] = map[string]any{"type": "choice", "choice": "cat", "probabilities": map[string]float64{"cat": 0.8, "new_category": 0.2}}
					} else {
						isQuery = true
						if question.Type != "noul" {
							t.Errorf("relevance must be independent yes/no, got %s", question.Type)
						}
						answers[id] = map[string]any{"type": "noul", "noul": scores[id]}
					}
				}
				if isQuery {
					queryBatches = append(queryBatches, len(wire.Questions))
					if incomplete && len(queryBatches) == 1 {
						delete(answers, "entry_0000")
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("decision-%d", len(recorded.intents)), "model": "openai/gpt-6-luna-decisions-20261014", "provider": "OpenAI", "answers": answers, "usage": map[string]any{"input_tokens": 120, "output_tokens": 0, "cost": 0.0000048}})
			}))
			defer server.Close()
			classifier := &Classifier{Provider: decisions.NewClient("fixture-key", server.URL+"/api/alpha/decisions", "fixture-account", "", recorded)}
			catalog := Categories{Revision: 7, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
			for _, reclassify := range []bool{false, true} {
				classified, err := classifier.Classify(context.Background(), actor("inbox"), catalog, []ClassificationDocument{{FileID: "source", Content: source}}, reclassify)
				if err != nil || len(classified) != 1 || classified[0].CategoryID != "cat" || classified[0].CatalogRevision != 7 || classified[0].InvocationID == "" {
					t.Fatalf("classification=%+v error=%v", classified, err)
				}
			}
			result, err := classifier.Query(context.Background(), actor("retrieval"), index, catalog.Categories[0], "Find relevant source material", 0.5)
			expectedEvaluated := 405
			if incomplete {
				expectedEvaluated -= 200
			}
			if err != nil || result.IsComplete == incomplete || result.EvaluatedCount != expectedEvaluated || result.TotalCandidates != 405 || result.Revision != 7 || result.ScoreType != "probability_of_relevance" || result.Policy["threshold"] != 0.5 || !slices.Equal(queryBatches, []int{200, 200, 5}) {
				t.Fatalf("query=%+v error=%v batches=%v", result, err, queryBatches)
			}
			expectedIDs := []string{}
			for n, entry := range index.Entries {
				if scores[entry.ID] >= 0.5 && (!incomplete || n >= 200) {
					expectedIDs = append(expectedIDs, entry.ID)
				}
			}
			sort.Slice(expectedIDs, func(i, j int) bool {
				if scores[expectedIDs[i]] == scores[expectedIDs[j]] {
					return expectedIDs[i] < expectedIDs[j]
				}
				return scores[expectedIDs[i]] > scores[expectedIDs[j]]
			})
			if len(result.Entries) != len(expectedIDs) || (incomplete && !slices.Equal(result.Errors, []string{"batch_0_failed"})) || (!incomplete && len(result.Errors) != 0) {
				t.Fatalf("wrong selection or completeness: %+v", result)
			}
			for n, entry := range result.Entries {
				if entry.ID != expectedIDs[n] || entry.Score == nil || *entry.Score != scores[entry.ID] {
					t.Fatalf("ranking or score changed: %+v", entry)
				}
			}
			if len(recorded.intents) != 5 || len(recorded.observations) != 5 {
				t.Fatalf("provider call or accounting replay: %+v", recorded)
			}
			for n, intent := range recorded.intents {
				purpose := []string{"classification", "reclassification", "category_query", "category_query", "category_query"}[n]
				observed := recorded.observations[n]
				if intent.Model != "openai/gpt-6-luna-decisions" || intent.Scope.Purpose != purpose || observed.Model != "openai/gpt-6-luna-decisions-20261014" || observed.Cost == nil || *observed.Cost != "0.000004800000" {
					t.Fatalf("lost cost/provenance: %+v %+v", intent, observed)
				}
			}
		})
	}
}
