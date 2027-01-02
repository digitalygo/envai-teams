package pii_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type crossStore struct {
	mu     sync.Mutex
	scopes map[string]map[string]string
	turns  map[string]pii.Snapshot
	revs   map[string]int64
	pinned map[string]bool
}

func newCrossStore() *crossStore {
	return &crossStore{scopes: map[string]map[string]string{}, turns: map[string]pii.Snapshot{}, revs: map[string]int64{}, pinned: map[string]bool{}}
}

func crossCopy(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func (s *crossStore) Begin(_ context.Context, scope pii.Scope, claim pii.Claim, seed map[string]string) (pii.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if snapshot, ok := s.turns[claim.TurnID]; ok {
		return snapshot, nil
	}
	dictionary := s.scopes[scope.ChatID]
	if dictionary == nil {
		dictionary = map[string]string{}
		s.scopes[scope.ChatID] = dictionary
		s.revs[scope.ChatID] = 1
	}
	for key, value := range seed {
		if current, ok := dictionary[key]; ok && current != value {
			return pii.Snapshot{}, pii.ErrDictionaryConflict
		}
		dictionary[key] = value
	}
	snapshot := pii.Snapshot{TurnID: claim.TurnID, Dictionary: crossCopy(dictionary), Delta: map[string]string{}, Seed: crossCopy(dictionary), Revision: s.revs[scope.ChatID], TurnRevision: 1, PinRequired: s.pinned[scope.ChatID]}
	s.turns[claim.TurnID] = snapshot
	return snapshot, nil
}

func (s *crossStore) Save(_ context.Context, scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary, delta map[string]string) (pii.Snapshot, error) {
	return s.saveFiles(scope, claim, expected, dictionary, delta, false)
}

func (s *crossStore) SaveFiles(_ context.Context, scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary, delta map[string]string) (pii.Snapshot, error) {
	return s.saveFiles(scope, claim, expected, dictionary, delta, true)
}

func (s *crossStore) saveFiles(scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary map[string]string, delta map[string]string, setPinRequired bool) (pii.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.turns[claim.TurnID]
	if !ok || current.Revision != expected.Revision || current.TurnRevision != expected.TurnRevision {
		return pii.Snapshot{}, pii.ErrRevision
	}
	for key, value := range delta {
		s.scopes[scope.ChatID][key] = value
		current.Delta[key] = value
	}
	if !maps.Equal(s.scopes[scope.ChatID], dictionary) {
		return pii.Snapshot{}, pii.ErrDictionaryConflict
	}
	s.revs[scope.ChatID]++
	current.Dictionary = crossCopy(s.scopes[scope.ChatID])
	current.Delta = crossCopy(current.Delta)
	current.Revision = s.revs[scope.ChatID]
	current.TurnRevision++
	if setPinRequired {
		s.pinned[scope.ChatID] = true
	}
	current.PinRequired = s.pinned[scope.ChatID]
	s.turns[claim.TurnID] = current
	return current, nil
}

func (s *crossStore) Recover(_ context.Context, scope pii.Scope, turnID string) (pii.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if turnID == "" {
		dictionary, ok := s.scopes[scope.ChatID]
		if !ok {
			return pii.Snapshot{}, pii.ErrNotFound
		}
		return pii.Snapshot{Dictionary: crossCopy(dictionary), Delta: map[string]string{}, Seed: map[string]string{}, Revision: s.revs[scope.ChatID], PinRequired: s.pinned[scope.ChatID]}, nil
	}
	snapshot, ok := s.turns[turnID]
	if !ok {
		return pii.Snapshot{}, pii.ErrNotFound
	}
	return snapshot, nil
}

func (s *crossStore) Fork(context.Context, pii.Scope, pii.Scope) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrNotFound
}

func crossBaseURL(value string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(value), "/")
	trimmed = strings.TrimSuffix(trimmed, "/api/v1/analyses")
	return strings.TrimSuffix(trimmed, "/api/v1")
}

func TestCrossRepoGuardrailHTTPContractWithSeedBeyond256(t *testing.T) {
	baseURL := crossBaseURL(os.Getenv("TEST_PII_API_URL"))
	token := os.Getenv("TEST_PII_API_TOKEN")
	if baseURL == "" || token == "" {
		t.Skip("TEST_PII_API_URL and TEST_PII_API_TOKEN required for cross-repo PII contract")
	}
	client, err := pii.NewClient(pii.ClientConfig{BaseURL: baseURL, Token: token, Timeout: 60 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seed := make(map[string]string, 300)
	for index := 1; index <= 300; index++ {
		seed[fmt.Sprintf("[EMAIL_%d]", index)] = fmt.Sprintf("seed-%03d@example.test", index)
	}
	readonly := maps.Clone(seed)
	known := "seed-001@example.test"
	fresh := "cross-301@example.test"
	text := "Known " + known + " and new " + fresh
	anonymized, delta, err := client.Analyze(ctx, text, seed)
	if err != nil {
		t.Fatal(err)
	}
	if len(seed) != 300 || !maps.Equal(seed, readonly) {
		t.Fatal("seed dictionary was mutated")
	}
	if !strings.Contains(anonymized, "[EMAIL_1]") || !strings.Contains(anonymized, "[EMAIL_301]") || strings.Contains(anonymized, known) || strings.Contains(anonymized, fresh) {
		t.Fatalf("anonymized text = %q", anonymized)
	}
	if len(delta) != 1 || delta["[EMAIL_301]"] != fresh {
		t.Fatalf("first delta = %+v", delta)
	}
	merged := maps.Clone(seed)
	maps.Copy(merged, delta)
	reused, secondDelta, err := client.Analyze(ctx, text, merged)
	if err != nil {
		t.Fatal(err)
	}
	if len(secondDelta) != 0 || reused != anonymized {
		t.Fatalf("reused delta = %+v text=%q", secondDelta, reused)
	}
	conflicting := maps.Clone(seed)
	conflicting["[EMAIL_301]"] = known
	if _, _, err = client.Analyze(ctx, "conflict "+known, conflicting); !errors.Is(err, pii.ErrDictionaryConflict) {
		t.Fatalf("local first-binding validation error = %v", err)
	}
	rawPayload, err := json.Marshal(map[string]any{"text": "conflict " + known, "dictionary": conflicting})
	if err != nil {
		t.Fatal(err)
	}
	rawRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/analyses", bytes.NewReader(rawPayload))
	if err != nil {
		t.Fatal(err)
	}
	rawRequest.Header.Set("Authorization", "Bearer "+token)
	rawRequest.Header.Set("Content-Type", "application/json")
	rawRequest.Header.Set("Accept", "application/json")
	rawResponse, err := (&http.Client{Timeout: 60 * time.Second}).Do(rawRequest)
	if err != nil {
		t.Fatal(err)
	}
	rawBody, err := io.ReadAll(io.LimitReader(rawResponse.Body, 4096))
	if err != nil {
		if closeErr := rawResponse.Body.Close(); closeErr != nil {
			t.Errorf("close raw response body: %v", closeErr)
		}
		t.Fatal(err)
	}
	if err = rawResponse.Body.Close(); err != nil {
		t.Fatalf("close raw response body: %v", err)
	}
	if rawResponse.StatusCode != http.StatusBadRequest {
		t.Fatalf("upstream seed conflict status = %d body=%q", rawResponse.StatusCode, rawBody)
	}
	var rawError struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err = json.Unmarshal(rawBody, &rawError); err != nil {
		t.Fatalf("upstream seed conflict body = %q: %v", rawBody, err)
	}
	if rawError.Code != "seed_conflict" || rawError.Error == "" {
		t.Fatalf("upstream seed conflict error = %+v", rawError)
	}
	for _, original := range seed {
		if strings.Contains(string(rawBody), original) {
			t.Fatalf("upstream seed conflict leaked an original: %q", rawBody)
		}
	}
	if strings.Contains(string(rawBody), "conflict "+known) {
		t.Fatalf("upstream seed conflict leaked request text: %q", rawBody)
	}

	service, err := pii.NewService(client, newCrossStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(ctx, pii.Scope{ProjectID: "prj_cross", WorkspaceID: "wsp_cross", ChatID: "cht_cross"}, pii.Claim{TurnID: "cmpl_cross", APIKeyID: "key_cross", Token: "claim_cross", Fence: 1}, merged)
	if err != nil {
		t.Fatal(err)
	}
	raw := "Please contact pipeline-302@example.test about the report"
	protected, err := turn.Text(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(protected, "pipeline-302@example.test") || !strings.Contains(protected, "[EMAIL_302]") {
		t.Fatalf("pipeline protected text = %q", protected)
	}
	fakeLLMInput := ""
	fakeLLMCall := func(input string) string {
		fakeLLMInput = input
		return "ok"
	}
	fakeLLMCall(protected)
	if strings.Contains(fakeLLMInput, "pipeline-302@example.test") {
		t.Fatalf("fake LLM received raw PII: %q", fakeLLMInput)
	}
	if turn.Dictionary()["[EMAIL_302]"] != "pipeline-302@example.test" || turn.Snapshot().Delta["[EMAIL_302]"] != "pipeline-302@example.test" {
		t.Fatalf("pipeline dictionary = %+v", turn.Dictionary())
	}
}

// This exercises the actual analyzer's category contract through Teams, not
// a second implementation of detection. Semantic classification can vary;
// require the excluded labels never to be allocated, and email still masked.
func TestCrossRepoGuardrailHTTPSelectedCategories(t *testing.T) {
	baseURL := crossBaseURL(os.Getenv("TEST_PII_API_URL"))
	token := os.Getenv("TEST_PII_API_TOKEN")
	if baseURL == "" || token == "" {
		t.Skip("TEST_PII_API_URL and TEST_PII_API_TOKEN required for cross-repo PII contract")
	}
	client, err := pii.NewClient(pii.ClientConfig{BaseURL: baseURL, Token: token, Timeout: 60 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	seed := map[string]string{"[DATE_4]": "2025-03-20", "[AMOUNT_2]": "90 EUR", "[AGE_2]": "32", "[ZIPCODE_3]": "43121"}
	text := "Storico [DATE_4] [ZIPCODE_3]. Totale 25 EUR. Data 2026-03-15. Contatto: fixture@example.test."
	anonymized, delta, err := client.Analyze(context.Background(), text, seed)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(anonymized, "[DATE_4]") || !strings.Contains(anonymized, "[ZIPCODE_3]") || strings.Contains(anonymized, "fixture@example.test") || delta["[EMAIL_1]"] != "fixture@example.test" {
		t.Fatalf("unexpected synthetic output: %q %+v", anonymized, delta)
	}
	if !strings.Contains(anonymized, "25 EUR") || !strings.Contains(anonymized, "2026-03-15") {
		t.Fatalf("clear date or amount changed in selected fixture: %q", anonymized)
	}
	if len(delta) != 1 {
		t.Fatalf("unexpected additional allocations: %+v", delta)
	}
	if len(seed) != 4 {
		t.Fatal("seed mutated")
	}
	arithmetic := "quanto fa 10532€ + 1023€ ?"
	arithmeticOutput, arithmeticDelta, err := client.Analyze(context.Background(), arithmetic, nil)
	if err != nil {
		t.Fatal(err)
	}
	if arithmeticOutput != arithmetic || len(arithmeticDelta) != 0 {
		t.Fatalf("five-digit amount changed in selected fixture: %q %+v", arithmeticOutput, arithmeticDelta)
	}
}
