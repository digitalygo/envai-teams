package orchestrator

import (
	"bytes"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
)

const billingQuoteFixtureSecret = "billing-quote-fixture-secret-0123456789abcdef"

type billingQuoteFixture struct {
	contextLength      json.Number
	maxCompletion      json.Number
	catalogPrompt      json.Number
	catalogCompletion  json.Number
	catalogRequest     json.Number
	maxAmount          json.Number
	maxTokens          json.Number
	promptRate         json.Number
	completionRate     json.Number
	requestRate        json.Number
	promptRateText     string
	completionRateText string
	requestRateText    string
}

func fixtureNumber(value any) (json.Number, bool) {
	switch typed := value.(type) {
	case json.Number:
		return typed, true
	case string:
		return json.Number(typed), true
	}
	return "", false
}

func fixtureField(t *testing.T, document map[string]any, keys ...string) json.Number {
	t.Helper()
	current := document
	for _, key := range keys[:len(keys)-1] {
		next, ok := current[key].(map[string]any)
		if !ok {
			t.Fatalf("billing-quote fixture missing %s", key)
		}
		current = next
	}
	value, ok := fixtureNumber(current[keys[len(keys)-1]])
	if !ok {
		t.Fatalf("billing-quote fixture missing %s", joinFixtureKeys(keys))
	}
	return value
}

func joinFixtureKeys(keys []string) string {
	out := ""
	for i, key := range keys {
		if i > 0 {
			out += "."
		}
		out += key
	}
	return out
}

func loadBillingQuoteFixture(t *testing.T) *billingQuoteFixture {
	t.Helper()
	data, err := os.ReadFile(fixtureCandidatePath(t))
	if err != nil {
		t.Fatalf("billing-quote fixture: %v", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("billing-quote fixture decode: %v", err)
	}
	fixture := &billingQuoteFixture{
		contextLength:      fixtureField(t, document, "catalog_model", "context_length"),
		maxCompletion:      fixtureField(t, document, "catalog_model", "max_completion_tokens"),
		catalogPrompt:      fixtureField(t, document, "catalog_model", "pricing", "prompt"),
		catalogCompletion:  fixtureField(t, document, "catalog_model", "pricing", "completion"),
		catalogRequest:     fixtureField(t, document, "catalog_model", "pricing", "request"),
		maxAmount:          fixtureField(t, document, "expected", "max_amount"),
		promptRateText:     fixtureField(t, document, "expected", "max_price", "prompt").String(),
		completionRateText: fixtureField(t, document, "expected", "max_price", "completion").String(),
		requestRateText:    fixtureField(t, document, "expected", "max_price", "request").String(),
	}
	fixture.promptRate = json.Number(fixture.promptRateText)
	fixture.completionRate = json.Number(fixture.completionRateText)
	fixture.requestRate = json.Number(fixture.requestRateText)
	maxTokens, ok := fixtureNumber(fixtureField(t, document, "expected", "max_tokens"))
	if !ok {
		t.Fatal("billing-quote fixture expected.max_tokens is not a number")
	}
	fixture.maxTokens = maxTokens
	return fixture
}

func fixtureCandidatePath(t *testing.T) string {
	t.Helper()
	for _, candidate := range []string{
		"../../../../packages/contracts/billing-quote.json",
		"/packages/contracts/billing-quote.json",
	} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	t.Fatal("billing-quote fixture missing: packages/contracts/billing-quote.json is frozen and must exist")
	return ""
}

func fixtureRat(t *testing.T, value json.Number) *big.Rat {
	t.Helper()
	parsed, ok := new(big.Rat).SetString(value.String())
	if !ok {
		t.Fatalf("fixture value %s is not a decimal", value)
	}
	return parsed
}

func assertFixtureParity(t *testing.T, fixture *billingQuoteFixture) {
	t.Helper()
	million := new(big.Rat).SetInt64(1_000_000)
	if perToken := new(big.Rat).Quo(fixtureRat(t, fixture.promptRate), million); perToken.Cmp(fixtureRat(t, fixture.catalogPrompt)) != 0 {
		t.Fatalf("prompt rate %s is not the exact per-million form of %s USD per token", fixture.promptRate, fixture.catalogPrompt)
	}
	if perToken := new(big.Rat).Quo(fixtureRat(t, fixture.completionRate), million); perToken.Cmp(fixtureRat(t, fixture.catalogCompletion)) != 0 {
		t.Fatalf("completion rate %s is not the exact per-million form of %s USD per token", fixture.completionRate, fixture.catalogCompletion)
	}
	if fixtureRat(t, fixture.requestRate).Cmp(fixtureRat(t, fixture.catalogRequest)) != 0 {
		t.Fatalf("request rate %s != per-call catalog price %s", fixture.requestRate, fixture.catalogRequest)
	}
	budget := new(big.Rat).Quo(
		new(big.Rat).Add(
			new(big.Rat).Mul(fixtureRat(t, fixture.promptRate), fixtureRat(t, fixture.contextLength)),
			new(big.Rat).Mul(fixtureRat(t, fixture.completionRate), fixtureRat(t, fixture.maxCompletion)),
		),
		million,
	)
	if budget.Cmp(fixtureRat(t, fixture.maxAmount)) != 0 {
		t.Fatalf("fixture budget parity broken: full-context prompt %s plus max output %s over one million = %s, want max_amount %s", fixture.promptRate, fixture.completionRate, budget.FloatString(12), fixture.maxAmount)
	}
	if fixture.maxTokens.String() != fixture.maxCompletion.String() {
		t.Fatalf("reservation max_tokens %s does not match the model max output %s", fixture.maxTokens, fixture.maxCompletion)
	}
}

func TestBillingQuoteFixtureParity(t *testing.T) {
	fixture := loadBillingQuoteFixture(t)
	assertFixtureParity(t, fixture)
	t.Logf("billing quote fixture parity holds: rates %s/%s per million, request %s, max_amount %s EUR, max_tokens %s", fixture.promptRate, fixture.completionRate, fixture.requestRate, fixture.maxAmount, fixture.maxTokens)
}

func TestBillingQuoteFixtureProviderWireOnRealServer(t *testing.T) {
	fixture := loadBillingQuoteFixture(t)
	assertFixtureParity(t, fixture)

	var outbound []byte
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outbound, _ = io.ReadAll(io.LimitReader(r.Body, 1<<20))
		_, _ = w.Write([]byte(`{"id":"req_fixture","model":"fixture/model","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"cost":0.000005}}`))
	}))
	defer providerServer.Close()

	maxTokens, err := fixture.maxTokens.Int64()
	if err != nil {
		t.Fatalf("fixture max_tokens: %v", err)
	}
	quota, err := json.Marshal(map[string]any{
		"reservation_id": "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"max_amount":     fixture.maxAmount.String(),
		"currency":       "EUR",
		"max_tokens":     maxTokens,
		"max_price": map[string]string{
			"prompt":     fixture.promptRateText,
			"completion": fixture.completionRateText,
			"request":    fixture.requestRateText,
		},
		"status": "held",
	})
	if err != nil {
		t.Fatalf("reservation build: %v", err)
	}
	billingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/settle"):
			_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"settled","notices":[]}}`))
		case strings.HasSuffix(r.URL.Path, "/release"):
			_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"released","notices":[]}}`))
		default:
			_, _ = w.Write([]byte(`{"data":` + string(quota) + `}`))
		}
	}))
	defer billingServer.Close()

	ledger, err := billing.NewLedger(billing.Config{ControlPlaneURL: billingServer.URL, ServiceSecret: billingQuoteFixtureSecret}, true)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	client := NewOpenRouterClient("sk-fixture", providerServer.URL)
	client.SetUsageRecorder(&fakeMeterRecorder{}, "acc")
	client.SetBillingLedger(ledger)

	response, err := client.Chat(meterScopeContext(), "fixture/model", []Message{{Role: "user", Content: "ciao"}}, nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if response.Message.Content != "ok" {
		t.Fatalf("chat content = %q", response.Message.Content)
	}
	var wire map[string]any
	decoder := json.NewDecoder(bytes.NewReader(outbound))
	decoder.UseNumber()
	if err := decoder.Decode(&wire); err != nil {
		t.Fatalf("provider wire decode: %v", err)
	}
	if wire["max_tokens"].(json.Number).String() != fixture.maxTokens.String() {
		t.Fatalf("provider wire max_tokens = %v, want %s from the fixture", wire["max_tokens"], fixture.maxTokens)
	}
	provider := wire["provider"].(map[string]any)
	maxPrice := provider["max_price"].(map[string]any)
	for field, want := range map[string]json.Number{"prompt": fixture.promptRate, "completion": fixture.completionRate, "request": fixture.requestRate} {
		got, ok := maxPrice[field].(json.Number)
		if !ok {
			t.Fatalf("provider wire max_price.%s missing", field)
		}
		if got.String() != want.String() {
			t.Fatalf("provider wire max_price.%s = %s, want the fixture rate %s unchanged (no recomputation)", field, got, want)
		}
	}
	if _, ok := maxPrice["total"]; ok {
		t.Fatal("provider wire carries a total budget key")
	}
	if provider["require_parameters"] != true {
		t.Fatal("provider wire does not require parameters for the bounded routing")
	}
}
