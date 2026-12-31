package clienttools

import (
	"errors"
	"reflect"
	"testing"
)

func TestPIIFieldsProjection(t *testing.T) {
	fields := PIIFields{"/response/*/name": PIIRequired, "/notes": PIIOptional, "/id": PIINone}
	var seen []string
	protect := func(s string) (string, error) { seen = append(seen, s); return "masked", nil }
	raw := `{"id":123,"notes":"secret","response":[{"name":"Alice","amount":42},{"name":"Bob","amount":43}],"date":"2026-01-02"}`
	out, err := fields.Apply(raw, nil, protect)
	if err != nil || out != `{"date":"2026-01-02","id":123,"notes":"secret","response":[{"amount":42,"name":"masked"},{"amount":43,"name":"masked"}]}` || !reflect.DeepEqual(seen, []string{"Alice", "Bob"}) {
		t.Fatalf("out=%s seen=%v err=%v", out, seen, err)
	}
	seen = nil
	out, err = fields.Apply(raw, []string{"/notes"}, protect)
	if err != nil || out != `{"date":"2026-01-02","id":123,"notes":"masked","response":[{"amount":42,"name":"masked"},{"amount":43,"name":"masked"}]}` || !reflect.DeepEqual(seen, []string{"secret", "Alice", "Bob"}) {
		t.Fatalf("out=%s seen=%v err=%v", out, seen, err)
	}
	seen = nil
	if _, err = fields.Apply(raw, nil, protect); err != nil || len(seen) != 2 {
		t.Fatalf("optional override leaked: %v %v", seen, err)
	}
	for _, selected := range [][]string{{"/id"}, {"/response/*/name"}, {"/unknown"}, {"/notes", "/notes"}} {
		if _, err := fields.Apply(raw, selected, protect); !errors.Is(err, ErrInvalidPIIPolicy) {
			t.Fatalf("invalid override=%v err=%v", selected, err)
		}
	}
	if _, err = fields.Apply(`{"notes":"one","notes":"two"}`, nil, protect); !errors.Is(err, ErrInvalidPIIPolicy) {
		t.Fatalf("duplicate key err=%v", err)
	}
	if _, err = fields.Apply(`{"response":{"name":"Alice"}}`, nil, protect); !errors.Is(err, ErrInvalidPIIPolicy) {
		t.Fatalf("bad wildcard shape err=%v", err)
	}
	if got, err := (PIIFields{}).Apply(raw, nil, protect); err != nil || got != raw {
		t.Fatalf("legacy none changed data")
	}
}

func TestPIIFieldSelectionValidation(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{"lookup":{"input":["/a","/a"]}}`, `{"lookup":{"unknown":["/a"]}}`, `{"lookup":{"input":["/a"],"input":[]}}`, `{"lookup":{"input":["invalid"]}}`} {
		if _, err := DecodePIISelections([]byte(raw)); !errors.Is(err, ErrInvalidPIIPolicy) {
			t.Fatalf("accepted %s", raw)
		}
	}
	got, err := DecodePIISelections([]byte(`{"lookup":{"input":["/z","/a"],"output":["/b"]}}`))
	if err != nil || !reflect.DeepEqual(got["lookup"].Input, []string{"/a", "/z"}) {
		t.Fatalf("got=%v err=%v", got, err)
	}
}
