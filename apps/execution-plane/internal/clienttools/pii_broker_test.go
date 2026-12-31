package clienttools

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPIIBrokerCallBoundProjection(t *testing.T) {
	b := NewBroker(nil, "cmpl_1")
	policy := PIIPolicy{Output: PIIFields{"/name": PIIRequired, "/notes": PIIOptional, "/id": PIINone}}
	first := b.Register("tc_one", "cmpl_1", "lookup", time.Now().Add(time.Minute))
	first.policy = policy
	second := b.Register("tc_two", "cmpl_1", "lookup", time.Now().Add(time.Minute))
	second.policy = policy
	var seen int
	protect := func(context.Context, string) (string, error) { seen++; return "masked", nil }
	raw := `{"name":"Alice","notes":"secret","id":123}`
	if err := b.ResolveWithPII("unknown", raw, false, nil, protect); !errors.Is(err, ErrNotFound) || seen != 0 {
		t.Fatalf("unbound call analyzed or accepted: %v %d", err, seen)
	}
	if err := b.ResolveWithPII("tc_one", raw, false, []string{"/id"}, protect); !errors.Is(err, ErrInvalidPIIPolicy) || seen != 0 {
		t.Fatalf("forged override analyzed or accepted: %v %d", err, seen)
	}
	if err := b.ResolveWithPII("tc_one", raw, false, []string{"/notes"}, protect); err != nil {
		t.Fatal(err)
	}
	if res := <-first.result; res.output != `{"id":123,"name":"masked","notes":"masked"}` || seen != 2 {
		t.Fatalf("first: %+v seen=%d", res, seen)
	}
	if err := b.ResolveWithPII("tc_one", raw, false, nil, protect); !errors.Is(err, ErrAlreadyResolved) || seen != 2 {
		t.Fatalf("duplicate analyzed: %v %d", err, seen)
	}
	if err := b.ResolveWithPII("tc_two", raw, false, nil, protect); err != nil {
		t.Fatal(err)
	}
	if res := <-second.result; res.output != `{"id":123,"name":"masked","notes":"secret"}` || seen != 3 {
		t.Fatalf("second: %+v seen=%d", res, seen)
	}
}

func TestRequiredPIIToolRejectsUnprotectedInvocationBeforeSigning(t *testing.T) {
	for _, policy := range []PIIPolicy{{Input: PIIFields{"/name": PIIRequired}}, {Output: PIIFields{"/response": PIIRequired}}} {
		signer := &fakeSigner{}
		b := NewBroker(signer, "cmpl_1")
		emitted := false
		_, _, err := b.Request(context.Background(), Definition{Name: "lookup", Timeout: time.Second, PII: policy}, []byte(`{"name":"Alice"}`), func(string, map[string]any) error { emitted = true; return nil })
		if !errors.Is(err, ErrInvalidPIIPolicy) || emitted || len(signer.SignedPayloads()) != 0 {
			t.Fatal("required unprotected invocation emitted/signed")
		}
	}
}
