package orchestrator

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestApplySpendBoundsCanonicalPassthroughOmitsLegacyOutputCap(t *testing.T) {
	wire := wireChatRequest{Provider: &openrouter.ProviderRouting{Only: openrouter.TrustedProviders(), AllowFallbacks: boolPointer(true)}}
	reservation := billing.Reservation{
		ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		MaxAmount:     "0.003000000000",
		Currency:      "EUR",
		MaxTokens:     500,
		MaxPrice: billing.MaxPrice{
			Prompt:     "1",
			Completion: "4",
			Request:    "0",
		},
		Status: "held",
	}
	if err := applySpendBounds(&wire, reservation); err != nil {
		t.Fatalf("applySpendBounds: %v", err)
	}
	if wire.Provider.MaxPrice == nil {
		t.Fatal("max_price missing")
	}
	if wire.Provider.MaxPrice.Prompt != "1" || wire.Provider.MaxPrice.Completion != "4" || wire.Provider.MaxPrice.Request != "0" {
		t.Errorf("max_price rates = %+v, want exact per-million passthrough 1/4/0", wire.Provider.MaxPrice)
	}
	if wire.Provider.RequireParameters == nil || !*wire.Provider.RequireParameters {
		t.Error("require_parameters not conserved")
	}
	if len(wire.Provider.Only) != len(openrouter.TrustedProviders()) {
		t.Error("trusted provider policy not conserved")
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatalf("marshal wire: %v", err)
	}
	var decoded map[string]any
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		t.Fatalf("decode wire: %v", err)
	}
	assertNoAutomaticTokenBounds(t, decoded)
	provider := decoded["provider"].(map[string]any)
	maxPrice := provider["max_price"].(map[string]any)
	for field, want := range map[string]string{"prompt": "1", "completion": "4", "request": "0"} {
		if maxPrice[field].(json.Number).String() != want {
			t.Errorf("max_price.%s wire = %v, want %s", field, maxPrice[field], want)
		}
	}
	if _, ok := maxPrice["total"]; ok {
		t.Error("total budget key on the provider wire")
	}
}

func TestApplySpendBoundsAcceptsAbsentRatesAndPreservesOtherOptions(t *testing.T) {
	wire := wireChatRequest{Provider: &openrouter.ProviderRouting{
		Order:          []string{"openai"},
		Only:           openrouter.TrustedProviders(),
		AllowFallbacks: boolPointer(true),
		MaxPrice:       &openrouter.ProviderMaxPrice{Prompt: "9", Completion: "9", Request: "9"},
	}}
	reservation := billing.Reservation{
		ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		MaxTokens:     300,
		Status:        "held",
	}
	if err := applySpendBounds(&wire, reservation); err != nil {
		t.Fatalf("applySpendBounds without rates: %v", err)
	}
	if wire.Provider.MaxPrice != nil {
		t.Fatalf("max_price = %+v, want omitted", wire.Provider.MaxPrice)
	}
	if wire.Provider.RequireParameters == nil || !*wire.Provider.RequireParameters {
		t.Fatal("require_parameters not conserved")
	}
	if len(wire.Provider.Order) != 1 || wire.Provider.Order[0] != "openai" || !*wire.Provider.AllowFallbacks {
		t.Fatalf("provider options changed: %+v", wire.Provider)
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatalf("marshal wire: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode wire: %v", err)
	}
	assertNoAutomaticTokenBounds(t, decoded)
	provider := decoded["provider"].(map[string]any)
	if _, ok := provider["max_price"]; ok {
		t.Fatalf("max_price unexpectedly serialized: %v", provider["max_price"])
	}
}

func TestApplySpendBoundsCreatesProviderRoutingForAbsentRates(t *testing.T) {
	wire := wireChatRequest{}
	reservation := billing.Reservation{
		ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		MaxTokens:     64,
		Status:        "held",
	}
	if err := applySpendBounds(&wire, reservation); err != nil {
		t.Fatalf("applySpendBounds without provider routing: %v", err)
	}
	if wire.Provider == nil || wire.Provider.MaxPrice != nil {
		t.Fatalf("provider routing = %+v, want required-parameters policy without max_price", wire.Provider)
	}
	if wire.Provider.RequireParameters == nil || !*wire.Provider.RequireParameters {
		t.Fatal("require_parameters not set")
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatalf("marshal wire: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode wire: %v", err)
	}
	assertNoAutomaticTokenBounds(t, decoded)
}

func TestApplySpendBoundsRejectsNonCanonicalRates(t *testing.T) {
	for name, maxPrice := range map[string]billing.MaxPrice{
		"garbage prompt":      {Prompt: "abc", Completion: "4", Request: "0"},
		"negative prompt":     {Prompt: "-1", Completion: "4", Request: "0"},
		"negative completion": {Prompt: "1", Completion: "-4", Request: "0"},
		"missing completion":  {Prompt: "1", Request: "0"},
		"missing request":     {Prompt: "1", Completion: "4"},
	} {
		wire := wireChatRequest{}
		reservation := billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003", Currency: "EUR", MaxTokens: 500, MaxPrice: maxPrice, Status: "held"}
		if err := applySpendBounds(&wire, reservation); err != errBillingBound {
			t.Errorf("%s: error = %v, want errBillingBound", name, err)
		}
		if wire.Provider != nil {
			t.Errorf("%s: wire mutated by failed bounds", name)
		}
		encoded, err := json.Marshal(wire)
		if err != nil {
			t.Fatalf("%s: marshal wire: %v", name, err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("%s: decode wire: %v", name, err)
		}
		assertNoAutomaticTokenBounds(t, decoded)
	}
}

func TestApplySpendBoundsIgnoresLegacyTokenBounds(t *testing.T) {
	for name, maxTokens := range map[string]int{
		"negative":   -1,
		"zero":       0,
		"former cap": 235929,
		"huge":       int(^uint(0) >> 1),
	} {
		t.Run(name, func(t *testing.T) {
			wire := wireChatRequest{Provider: &openrouter.ProviderRouting{Only: openrouter.TrustedProviders(), Order: []string{"openai"}, AllowFallbacks: boolPointer(true)}}
			reservation := billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: maxTokens, MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}, Status: "held"}
			if err := applySpendBounds(&wire, reservation); err != nil {
				t.Fatalf("applySpendBounds with legacy cap %d: %v", maxTokens, err)
			}
			encoded, err := json.Marshal(wire)
			if err != nil {
				t.Fatalf("marshal wire: %v", err)
			}
			var decoded map[string]any
			decoder := json.NewDecoder(bytes.NewReader(encoded))
			decoder.UseNumber()
			if err := decoder.Decode(&decoded); err != nil {
				t.Fatalf("decode wire: %v", err)
			}
			assertNoAutomaticTokenBounds(t, decoded)
			provider := decoded["provider"].(map[string]any)
			maxPrice := provider["max_price"].(map[string]any)
			for field, want := range map[string]string{"prompt": "1", "completion": "4", "request": "0"} {
				if maxPrice[field].(json.Number).String() != want {
					t.Errorf("max_price.%s = %v, want %s", field, maxPrice[field], want)
				}
			}
			if provider["require_parameters"] != true {
				t.Error("require_parameters not conserved")
			}
			only, ok := provider["only"].([]any)
			if !ok || len(only) != len(openrouter.TrustedProviders()) {
				t.Fatalf("provider.only = %v, want trusted routing", provider["only"])
			}
			order, ok := provider["order"].([]any)
			if !ok || len(order) != 1 || order[0] != "openai" {
				t.Fatalf("provider.order = %v, want [openai]", provider["order"])
			}
			if provider["allow_fallbacks"] != true {
				t.Fatalf("provider.allow_fallbacks = %v, want true", provider["allow_fallbacks"])
			}
		})
	}
}

func TestApplySpendBoundsStillRejectsInvalidRatesWithIgnoredLegacyCap(t *testing.T) {
	for name, reservation := range map[string]billing.Reservation{
		"negative cap with malformed rate": {ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003", Currency: "EUR", MaxTokens: -1, MaxPrice: billing.MaxPrice{Prompt: "abc", Completion: "4", Request: "0"}, Status: "held"},
		"zero cap with partial rates":      {ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003", Currency: "EUR", MaxTokens: 0, MaxPrice: billing.MaxPrice{Completion: "0.002000000000"}, Status: "held"},
		"huge cap with negative rate":      {ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003", Currency: "EUR", MaxTokens: int(^uint(0) >> 1), MaxPrice: billing.MaxPrice{Prompt: "-1", Completion: "4", Request: "0"}, Status: "held"},
	} {
		wire := wireChatRequest{}
		if err := applySpendBounds(&wire, reservation); err != errBillingBound {
			t.Errorf("%s: error = %v, want errBillingBound", name, err)
		}
		if wire.Provider != nil {
			t.Errorf("%s: wire mutated by failed bounds", name)
		}
		encoded, err := json.Marshal(wire)
		if err != nil {
			t.Fatalf("%s: marshal wire: %v", name, err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("%s: decode wire: %v", name, err)
		}
		assertNoAutomaticTokenBounds(t, decoded)
	}
}

func boolPointer(value bool) *bool {
	return &value
}

func TestApplySpendBoundsDisabledLegacy(t *testing.T) {
	wire := wireChatRequest{}
	if err := applySpendBounds(&wire, billing.Reservation{}); err != nil {
		t.Fatalf("applySpendBounds: %v", err)
	}
	if wire.Provider != nil {
		t.Fatal("empty reservation changed the wire")
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatalf("marshal wire: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode wire: %v", err)
	}
	assertNoAutomaticTokenBounds(t, decoded)
}

func TestTinyProviderCostDecimalParity(t *testing.T) {
	cost, err := usage.Decimal(json.Number("0.003"))
	if err != nil || cost == nil {
		t.Fatalf("decimal: %v", err)
	}
	if *cost != "0.003000000000" {
		t.Fatalf("0.003 USD parity = %q, want 0.003000000000", *cost)
	}
}

func TestMapBillingErrorCodes(t *testing.T) {
	denial := &billing.DenialError{Code: "billing_wallet_insufficient", Notice: billing.Notice{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.credit_exhausted"}}
	mapped := mapBillingError(denial)
	coded, ok := mapped.(*codedError)
	if !ok || coded.code != BillingCodeDenied {
		t.Fatalf("denial mapped = %v", mapped)
	}
	if errors.Is(mapped, denial) == false && coded.err == nil {
		t.Fatal("denial lost")
	}
	quote := &billing.Error{Status: http.StatusServiceUnavailable, Code: BillingCodeUnquote}
	if coded, ok := mapBillingError(quote).(*codedError); !ok || coded.code != BillingCodeUnquote {
		t.Fatalf("quote unavailable mapped = %v", mapBillingError(quote))
	}
	if coded, ok := mapBillingError(&billing.Error{Status: http.StatusBadGateway}).(*codedError); !ok || coded.code != BillingCodeUnavail {
		t.Fatalf("unavailable mapped = %v", mapBillingError(&billing.Error{Status: http.StatusBadGateway}))
	}
	if coded, ok := mapBillingError(usage.ErrUntracked).(*codedError); !ok || coded.code != BillingCodeRecorder {
		t.Fatalf("untracked mapped = %v", mapBillingError(usage.ErrUntracked))
	}
}

func TestNoticeEventIdentity(t *testing.T) {
	notice := billing.Notice{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.limit_reached", Reason: "limit_reached", Scope: "project", Currency: "EUR", ResetAt: stringPointer("2026-11-01T00:00:00+00:00"), Amount: stringPointer("10.00")}
	event, ok := noticeEvent(notice)
	if !ok {
		t.Fatal("valid notice rejected")
	}
	if event.ID != notice.ID || event.Type != "billing.limit_reached" || event.Agent != nil || event.TurnID != nil {
		t.Fatalf("event = %+v", event)
	}
	if event.Payload["scope"] != "project" || event.Payload["reset_at"] != "2026-11-01T00:00:00+00:00" {
		t.Fatalf("payload = %v", event.Payload)
	}
	if _, ok := noticeEvent(billing.Notice{ID: "bnt_bad", Type: "billing.limit_reached"}); ok {
		t.Fatal("foreign id accepted")
	}
	if _, ok := noticeEvent(billing.Notice{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "turn.failed"}); ok {
		t.Fatal("terminal type accepted as billing notice")
	}
}

func stringPointer(value string) *string {
	return &value
}
