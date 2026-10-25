package wiki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type singleDocumentCostObserver struct {
	begins  int
	results []usage.CostObservation
}

func (o *singleDocumentCostObserver) BeginCost() func(usage.CostObservation) {
	o.begins++
	return func(observation usage.CostObservation) {
		o.results = append(o.results, observation)
	}
}

func TestClassifierRejectsMultipleDocumentsForClassificationAndReclassification(t *testing.T) {
	catalogs := map[string]Categories{
		"populated": {Revision: 4, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}},
		"empty":     {Revision: 4},
	}
	for name, catalog := range catalogs {
		for _, reclassify := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/reclassify=%t", name, reclassify), func(t *testing.T) {
				calls := 0
				classifier := &Classifier{Provider: decisionsFunc(func(context.Context, decisions.Request) (decisions.Response, error) {
					calls++
					return decisions.Response{}, errors.New("multiple documents reached the provider")
				})}
				documents := []ClassificationDocument{
					{FileID: "file_a", Path: "inbox/a.md", Content: "first complete source"},
					{FileID: "file_b", Path: "inbox/b.md", Content: "second complete source"},
				}
				classified, err := classifier.Classify(context.Background(), actor("inbox"), catalog, documents, reclassify)
				if ErrorCode(err) != "invalid_request" || len(classified) != 0 || calls != 0 {
					t.Fatalf("classified=%+v error=%v calls=%d", classified, err, calls)
				}
			})
		}
	}
}

func TestClassifierSerializesOnlyOneCompleteDocumentWithKeyedQuestion(t *testing.T) {
	for _, reclassify := range []bool{false, true} {
		t.Run(fmt.Sprintf("reclassify=%t", reclassify), func(t *testing.T) {
			documents := []ClassificationDocument{
				{FileID: "file_a", Path: "inbox/a.md", Content: "alpha-sensitive-source-body-7f3a91c2d4e6f8"},
				{FileID: "file_b", Path: "inbox/b.md", Content: "beta-sensitive-source-body-9e8f07a6b1d3c5e7"},
			}
			catalog := Categories{Revision: 5, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
			requests := []decisions.Request{}
			classifier := &Classifier{Provider: decisionsFunc(func(ctx context.Context, request decisions.Request) (decisions.Response, error) {
				requests = append(requests, request)
				scope, ok := usage.FromContext(ctx)
				purpose := "classification"
				if reclassify {
					purpose = "reclassification"
				}
				if !ok || scope.Purpose != purpose {
					t.Errorf("purpose=%+v wanted %s", scope, purpose)
				}
				response := decisions.Response{Model: decisions.Model, InvocationID: usage.ID("ainv_"), Answers: map[string]decisions.Answer{}}
				for fileID := range request.Questions {
					response.Answers[fileID] = decisions.Answer{Type: "choice", Choice: "cat", Probabilities: map[string]float64{"cat": 1, "new_category": 0}}
				}
				return response, nil
			})}
			for _, document := range documents {
				classified, err := classifier.Classify(context.Background(), actor("inbox"), catalog, []ClassificationDocument{document}, reclassify)
				if err != nil || len(classified) != 1 || classified[0].FileID != document.FileID || classified[0].CategoryID != "cat" {
					t.Fatalf("classified=%+v error=%v", classified, err)
				}
			}
			if len(requests) != len(documents) {
				t.Fatalf("requests=%d", len(requests))
			}
			for n, request := range requests {
				stateData, err := json.Marshal(request.State)
				if err != nil {
					t.Fatal(err)
				}
				requestData, err := json.Marshal(request)
				if err != nil {
					t.Fatal(err)
				}
				var state struct {
					Documents []ClassificationDocument `json:"documents"`
				}
				if err = json.Unmarshal(stateData, &state); err != nil {
					t.Fatal(err)
				}
				if len(state.Documents) != 1 || state.Documents[0] != documents[n] || len(request.Questions) != 1 {
					t.Fatalf("state=%+v questions=%+v", state.Documents, request.Questions)
				}
				if _, ok := request.Questions[documents[n].FileID]; !ok {
					t.Fatalf("question not keyed to %s", documents[n].FileID)
				}
				currentContent, err := json.Marshal(documents[n].Content)
				if err != nil {
					t.Fatal(err)
				}
				foreignContent, err := json.Marshal(documents[1-n].Content)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(stateData), documents[n].Content) || !strings.Contains(string(stateData), string(currentContent)) || !strings.Contains(string(requestData), string(currentContent)) {
					t.Fatalf("current source missing from serialized state: %s", documents[n].FileID)
				}
				if strings.Contains(string(stateData), documents[1-n].Content) || strings.Contains(string(stateData), string(foreignContent)) || strings.Contains(string(requestData), documents[1-n].Content) || strings.Contains(string(requestData), string(foreignContent)) {
					t.Fatalf("another source was serialized: %s", documents[1-n].FileID)
				}
			}
		})
	}
}

func TestClassifierObservesCostForEachSingleDocumentClassificationAndReclassification(t *testing.T) {
	providerCosts := []string{"0.0000048", "0.000000123456"}
	observedCosts := []string{"0.000004800000", "0.000000123456"}
	documents := []ClassificationDocument{
		{FileID: "file_a", Path: "inbox/a.md", Content: "alpha complete source"},
		{FileID: "file_b", Path: "inbox/b.md", Content: "beta complete source"},
	}
	catalog := Categories{Revision: 5, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
	for _, reclassify := range []bool{false, true} {
		for _, reported := range []bool{true, false} {
			t.Run(fmt.Sprintf("reclassify=%t/reported=%t", reclassify, reported), func(t *testing.T) {
				observer := &singleDocumentCostObserver{}
				calls := 0
				classifier := &Classifier{Provider: decisionsFunc(func(ctx context.Context, request decisions.Request) (decisions.Response, error) {
					purpose := "classification"
					if reclassify {
						purpose = "reclassification"
					}
					scope, ok := usage.FromContext(ctx)
					expected := actor("inbox").Scope(purpose)
					if !ok || scope != expected {
						t.Errorf("scope=%+v wanted %+v", scope, expected)
					}
					response := decisions.Response{Model: decisions.Model, InvocationID: usage.ID("ainv_"), Answers: map[string]decisions.Answer{}}
					if reported {
						response.Usage.Cost = json.Number(providerCosts[calls])
					}
					for fileID := range request.Questions {
						response.Answers[fileID] = decisions.Answer{Type: "choice", Choice: "cat", Probabilities: map[string]float64{"cat": 1, "new_category": 0}}
					}
					calls++
					return response, nil
				})}
				ctx := usage.WithCostObserver(context.Background(), observer)
				for n, document := range documents {
					classified, err := classifier.Classify(ctx, actor("inbox"), catalog, []ClassificationDocument{document}, reclassify)
					if err != nil || len(classified) != 1 || classified[0].FileID != document.FileID || classified[0].CategoryID != "cat" {
						t.Fatalf("classified=%+v error=%v", classified, err)
					}
					if calls != n+1 || observer.begins != n+1 || len(observer.results) != n+1 {
						t.Fatalf("call=%d calls=%d begins=%d observations=%+v", n+1, calls, observer.begins, observer.results)
					}
				}
				if calls != len(documents) || observer.begins != len(documents) || len(observer.results) != len(documents) {
					t.Fatalf("calls=%d begins=%d observations=%+v", calls, observer.begins, observer.results)
				}
				for n, observation := range observer.results {
					if observation.Currency != "USD" || observation.NotInvoked {
						t.Fatalf("observation=%+v", observation)
					}
					if !reported {
						if observation.Amount != nil {
							t.Fatalf("missing provider cost became %q", *observation.Amount)
						}
						continue
					}
					if observation.Amount == nil || *observation.Amount != observedCosts[n] {
						t.Fatalf("observation=%+v wanted %s", observation, observedCosts[n])
					}
				}
			})
		}
	}
}

func TestClassifierZeroDocumentsAndEmptyCatalogShortcutsAvoidProvider(t *testing.T) {
	calls := 0
	classifier := &Classifier{Provider: decisionsFunc(func(context.Context, decisions.Request) (decisions.Response, error) {
		calls++
		return decisions.Response{}, errors.New("unexpected provider call")
	})}
	empty, err := classifier.Classify(context.Background(), actor("inbox"), Categories{Revision: 6}, nil, false)
	if err != nil || len(empty) != 0 || calls != 0 {
		t.Fatalf("classified=%+v error=%v calls=%d", empty, err, calls)
	}
	document := ClassificationDocument{FileID: "file_a", Path: "inbox/a.md", Content: "complete source"}
	classified, err := classifier.Classify(context.Background(), actor("inbox"), Categories{Revision: 7}, []ClassificationDocument{document}, true)
	if err != nil || len(classified) != 1 || !classified[0].NewCategory || classified[0].CategoryID != "" || classified[0].CatalogRevision != 7 || calls != 0 {
		t.Fatalf("classified=%+v error=%v calls=%d", classified, err, calls)
	}
}

func TestClassifierRejectsOversizedSingleDocumentWithoutTruncationOrProviderCall(t *testing.T) {
	calls := 0
	classifier := &Classifier{MaxInputBytes: 64, Provider: decisionsFunc(func(context.Context, decisions.Request) (decisions.Response, error) {
		calls++
		return decisions.Response{}, errors.New("oversized source reached the provider")
	})}
	document := ClassificationDocument{FileID: "file_a", Path: "inbox/a.md", Content: strings.Repeat("complete source line\n", 32)}
	catalog := Categories{Revision: 8, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
	classified, err := classifier.Classify(context.Background(), actor("inbox"), catalog, []ClassificationDocument{document}, false)
	if ErrorCode(err) != "input_too_large" || len(classified) != 0 || calls != 0 {
		t.Fatalf("classified=%+v error=%v calls=%d", classified, err, calls)
	}
}

func TestClassifierQueryBatchCardinalityRemainsUnchanged(t *testing.T) {
	batches := []int{}
	classifier := &Classifier{Provider: decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
		batches = append(batches, len(request.Questions))
		response := decisions.Response{Model: decisions.Model, Answers: map[string]decisions.Answer{}}
		for entryID := range request.Questions {
			score := 0.9
			response.Answers[entryID] = decisions.Answer{Type: "noul", Noul: &score}
		}
		return response, nil
	})}
	index := Index{Revision: 9, IsComplete: true}
	for n := 0; n < 405; n++ {
		index.Entries = append(index.Entries, Entry{ID: fmt.Sprintf("entry_%04d", n), Type: "raw"})
	}
	result, err := classifier.Query(context.Background(), actor("retrieval"), index, Category{ID: "cat"}, "question", 0.5)
	if err != nil || !result.IsComplete || result.EvaluatedCount != 405 || len(result.Entries) != 405 || !slices.Equal(batches, []int{200, 200, 5}) {
		t.Fatalf("query=%+v error=%v batches=%v", result, err, batches)
	}
}
