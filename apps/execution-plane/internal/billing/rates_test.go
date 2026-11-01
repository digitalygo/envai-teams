package billing

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecimalRateDecode(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  DecimalRate
	}{
		{"integer number", `1`, "1"},
		{"decimal number", `0.000001`, "0.000001"},
		{"zero number", `0`, "0"},
		{"exponent number", `1e6`, "1e6"},
		{"null is absent", `null`, ""},
		{"empty string is absent", `""`, ""},
		{"numeric string", `"4"`, "4"},
		{"numeric string decimal", `"0.003"`, "0.003"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			var rate DecimalRate
			if err := json.Unmarshal([]byte(item.input), &rate); err != nil {
				t.Fatalf("decode %s: %v", item.input, err)
			}
			if rate != item.want {
				t.Fatalf("decode %s = %q, want %q", item.input, rate, item.want)
			}
		})
	}
}

func TestDecimalRateDecodeRejects(t *testing.T) {
	for _, input := range []string{`-1`, `-0.5`, `"abc"`, `true`, `{}`, `[]`, `"1;2"`} {
		var rate DecimalRate
		if err := json.Unmarshal([]byte(input), &rate); err == nil {
			t.Errorf("decode %s accepted", input)
		}
	}
}

func TestDecimalRateRoundTrip(t *testing.T) {
	encoded, err := json.Marshal(DecimalRate("0.000001"))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(encoded) != "0.000001" {
		t.Fatalf("marshal = %s, want raw number literal", encoded)
	}
	encoded, err = json.Marshal(DecimalRate(""))
	if err != nil || string(encoded) != "null" {
		t.Fatalf("empty marshal = %s, %v", encoded, err)
	}
	if _, err := json.Marshal(DecimalRate("abc")); err == nil {
		t.Fatal("invalid rate marshaled")
	}
	if _, err := json.Marshal(DecimalRate("-1")); err == nil {
		t.Fatal("negative rate marshaled")
	}
}

func TestMaxPriceRatesCanonicalPassthrough(t *testing.T) {
	reservation := MaxPrice{Prompt: "1", Completion: "4", Request: "0"}
	rates, err := reservation.Rates()
	if err != nil {
		t.Fatalf("rates: %v", err)
	}
	if rates.Empty() {
		t.Fatal("rates empty")
	}
	if rates.Prompt != "1" || rates.Completion != "4" || rates.Request != "0" {
		t.Fatalf("rates = %+v, want exact passthrough 1/4/0", rates)
	}
	bounds := rates.ProviderMaxPrice()
	encoded, err := json.Marshal(bounds)
	if err != nil {
		t.Fatalf("marshal max_price: %v", err)
	}
	want := `{"prompt":1,"completion":4,"request":0}`
	if string(encoded) != want {
		t.Fatalf("max_price wire = %s, want %s", encoded, want)
	}
}

func TestMaxPriceRatesPreservesAllFieldsAndRejectsInvalidImage(t *testing.T) {
	reservation := MaxPrice{Prompt: "0.001", Completion: "2", Request: "0.5", Image: "10"}
	rates, err := reservation.Rates()
	if err != nil {
		t.Fatalf("rates: %v", err)
	}
	if rates != (ProviderRates{Prompt: "0.001", Completion: "2", Request: "0.5", Image: "10"}) {
		t.Fatalf("rates = %+v, want all four fields preserved", rates)
	}
	encoded, err := json.Marshal(rates.ProviderMaxPrice())
	if err != nil {
		t.Fatalf("marshal max_price: %v", err)
	}
	want := `{"prompt":0.001,"completion":2,"request":0.5,"image":10}`
	if string(encoded) != want {
		t.Fatalf("max_price wire = %s, want %s", encoded, want)
	}
	for name, maxPrice := range map[string]MaxPrice{
		"negative image": {Image: "-1"},
		"garbage image":  {Image: "abc"},
	} {
		if _, err := maxPrice.Rates(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestMaxPriceRatesRejectsInvalid(t *testing.T) {
	for name, maxPrice := range map[string]MaxPrice{
		"negative prompt":     {Prompt: "-1"},
		"negative completion": {Completion: "-0.000001"},
		"garbage prompt":      {Prompt: "abc"},
		"garbage request":     {Request: "1,5"},
	} {
		if _, err := maxPrice.Rates(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := (MaxPrice{}).Rates(); err != nil {
		t.Fatalf("empty max_price rejected: %v", err)
	}
}

func TestReservationDecodesCanonicalQuote(t *testing.T) {
	payload := `{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"0.003","currency":"EUR","max_tokens":500,"max_price":{"prompt":1,"completion":4,"request":0},"status":"held"}`
	var reservation Reservation
	if err := json.Unmarshal([]byte(payload), &reservation); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if reservation.MaxPrice.Prompt != "1" || reservation.MaxPrice.Completion != "4" || reservation.MaxPrice.Request != "0" {
		t.Fatalf("rates = %+v", reservation.MaxPrice)
	}
	if !strings.Contains(payload, "max_tokens") || reservation.MaxTokens != 500 {
		t.Fatalf("max_tokens = %d", reservation.MaxTokens)
	}
	if _, err := json.Marshal(reservation.MaxPrice); err != nil {
		t.Fatalf("marshal max_price: %v", err)
	}
}
