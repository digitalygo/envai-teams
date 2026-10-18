package gateway

import (
	"errors"
	"testing"
)

func TestDecodeV3MessageRequestStrictPrivacyFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		body      string
		wantError error
		wantFlag  bool
		wantSeed  int
	}{
		{name: "legacy default", body: `{"message":"hello"}`},
		{name: "explicit false with empty seed", body: `{"message":"hello","anonymize":false,"dictionary":{}}`},
		{name: "protected seed", body: `{"message":"hello","anonymize":true,"dictionary":{"[EMAIL_1]":"alice@example.test"}}`, wantFlag: true, wantSeed: 1},
		{name: "null flag", body: `{"anonymize":null}`, wantError: errInvalidAnonymize},
		{name: "numeric flag", body: `{"anonymize":1}`, wantError: errInvalidAnonymize},
		{name: "string flag", body: `{"anonymize":"true"}`, wantError: errInvalidAnonymize},
		{name: "duplicate flag true then false", body: `{"anonymize":true,"anonymize":false}`, wantError: errInvalidAnonymize},
		{name: "duplicate flag false then true", body: `{"anonymize":false,"anonymize":true}`, wantError: errInvalidAnonymize},
		{name: "duplicate dictionary control", body: `{"anonymize":true,"dictionary":{},"dictionary":{"[EMAIL_1]":"alice@example.test"}}`, wantError: errInvalidDictionary},
		{name: "duplicate dictionary control reverse", body: `{"anonymize":true,"dictionary":{"[EMAIL_1]":"alice@example.test"},"dictionary":{}}`, wantError: errInvalidDictionary},
		{name: "null seed", body: `{"anonymize":true,"dictionary":null}`, wantError: errInvalidDictionary},
		{name: "array seed", body: `{"anonymize":true,"dictionary":[]}`, wantError: errInvalidDictionary},
		{name: "duplicate seed key", body: `{"anonymize":true,"dictionary":{"[EMAIL_1]":"alice@example.test","[EMAIL_1]":"bob@example.test"}}`, wantError: errInvalidDictionary},
		{name: "non-string seed value", body: `{"anonymize":true,"dictionary":{"[EMAIL_1]":1}}`, wantError: errInvalidDictionary},
		{name: "non-empty seed without opt-in", body: `{"dictionary":{"[EMAIL_1]":"alice@example.test"}}`, wantError: errInvalidDictionary},
		{name: "invalid category", body: `{"anonymize":true,"dictionary":{"[UNKNOWN_1]":"value"}}`, wantError: errInvalidDictionary},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := decodeV3MessageRequest([]byte(test.body))
			if test.wantError == nil && err != nil || test.wantError != nil && !errors.Is(err, test.wantError) {
				t.Fatalf("decode error = %v, want %v", err, test.wantError)
			}
			if err != nil {
				return
			}
			if got.Anonymize != test.wantFlag || len(got.Dictionary) != test.wantSeed {
				t.Fatalf("request = %+v, want anonymize=%v seed entries=%d", got, test.wantFlag, test.wantSeed)
			}
		})
	}
}
