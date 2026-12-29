package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

func TestDecodeV3MessageRequestWithModelAndPrivacy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		body       string
		wantErr    error
		wantModel  string
		wantSet    bool
		wantStrict bool
		wantAnon   bool
		wantSeed   int
	}{
		{
			name:       "pii and model decoded simultaneously",
			body:       `{"message":"hello","attachment_ids":["att_1"],"model":"Vendor/Exact","strict_model":true,"anonymize":true,"dictionary":{"[EMAIL_1]":"alice@example.test"}}`,
			wantModel:  "Vendor/Exact",
			wantSet:    true,
			wantStrict: true,
			wantAnon:   true,
			wantSeed:   1,
		},
		{
			name:      "legacy unprotected with model",
			body:      `{"message":"hello","model":"vendor/exact"}`,
			wantModel: "vendor/exact",
			wantSet:   true,
		},
		{name: "null model rejected", body: `{"message":"hello","anonymize":true,"model":null}`, wantErr: errInvalidMessageModel},
		{name: "padded model rejected", body: `{"message":"hello","anonymize":true,"model":" vendor/exact "}`, wantErr: errInvalidMessageModel},
		{name: "malformed strict model rejected", body: `{"message":"hello","anonymize":true,"strict_model":"yes"}`, wantErr: errMalformedMessageRequest},
		{name: "top level null rejected", body: `null`, wantErr: errMalformedMessageRequest},
		{name: "trailing json rejected", body: `{"message":"hello"} {}`, wantErr: errMalformedMessageRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := decodeV3MessageRequest([]byte(tc.body))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("decode error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if got.Model != tc.wantModel || got.ModelSet != tc.wantSet || got.StrictModel != tc.wantStrict || got.Anonymize != tc.wantAnon || len(got.Dictionary) != tc.wantSeed || got.Attachments == nil {
				t.Fatalf("request = %+v", got)
			}
		})
	}
}

func TestDecodeMessageRequestModelWhitespace(t *testing.T) {
	whitespace := []rune{'\t', '\n', '\v', '\f', '\r', ' ', '\u0085', '\u00a0', '\u1680', '\u2028', '\u2029', '\u202f', '\u205f', '\u3000'}
	for r := '\u2000'; r <= '\u200a'; r++ {
		whitespace = append(whitespace, r)
	}
	check := func(value string, valid bool) {
		t.Helper()
		encoded, err := json.Marshal(map[string]string{"message": "go", "model": value})
		if err != nil {
			t.Fatal(err)
		}
		request, err := decodeMessageRequest(strings.NewReader(string(encoded)))
		if !valid {
			if !errors.Is(err, errInvalidMessageModel) {
				t.Fatalf("%q: error = %v", value, err)
			}
			return
		}
		if err != nil || !request.ModelSet || request.Model != value {
			t.Fatalf("%q: request = %+v, error = %v", value, request, err)
		}
	}
	for _, space := range whitespace {
		t.Run(fmt.Sprintf("U+%04X", space), func(t *testing.T) {
			check(string(space)+"Vendor/模型", false)
			check("Vendor/模型"+string(space), false)
			check("Vendor"+string(space)+"/模型", true)
		})
	}
	for _, value := range []string{"Vendor/模型", "\ufeffa", "a\ufeff", "\u001ca", "a\u001d", "\u001ea", "a\u001f", "a\nb"} {
		check(value, true)
	}
}

func TestDecodeMessageRequestDistinguishesModelShapes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    string
		wantErr error
		model   string
		set     bool
		strict  bool
	}{
		{name: "omitted", body: `{"message":"go"}`},
		{name: "exact", body: `{"message":"go","model":"vendor/exact"}`, model: "vendor/exact", set: true},
		{name: "strict", body: `{"message":"go","strict_model":true}`, strict: true},
		{name: "null", body: `{"message":"go","model":null}`, wantErr: errInvalidMessageModel},
		{name: "number", body: `{"message":"go","model":7}`, wantErr: errInvalidMessageModel},
		{name: "object", body: `{"message":"go","model":{"id":"x"}}`, wantErr: errInvalidMessageModel},
		{name: "empty", body: `{"message":"go","model":""}`, wantErr: errInvalidMessageModel},
		{name: "padded", body: `{"message":"go","model":" vendor/exact "}`, wantErr: errInvalidMessageModel},
		{name: "case kept", body: `{"message":"go","model":"Vendor/Exact"}`, model: "Vendor/Exact", set: true},
		{name: "malformed", body: `{"message":"go",`, wantErr: errMalformedMessageRequest},
		{name: "trailing", body: `{"message":"go"} {}`, wantErr: errMalformedMessageRequest},
		{name: "malformed strict", body: `{"message":"go","strict_model":"yes"}`, wantErr: errMalformedMessageRequest},
		{name: "null strict", body: `{"message":"go","strict_model":null}`},
		{name: "ignores privacy fields", body: `{"message":"go","model":"vendor/exact","anonymize":"invalid","dictionary":{"[UNKNOWN_1]":"x"}}`, model: "vendor/exact", set: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request, err := decodeMessageRequest(strings.NewReader(tc.body))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("decode error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if request.ModelSet != tc.set || request.Model != tc.model || request.StrictModel != tc.strict || request.Message != "go" {
				t.Fatalf("decoded request = %+v", request)
			}
		})
	}
}

func TestDecodeV3ReasoningEffortExactAndOptional(t *testing.T) {
	for _, effort := range []string{"default", "none", "minimal", "low", "medium", "high", "xhigh", "max"} {
		t.Run(effort, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"message": "go", "model": "vendor/exact", "anonymize": true, "reasoning_effort": effort})
			got, err := decodeV3MessageRequest(body)
			if err != nil || got.ReasoningEffort != effort || !got.Anonymize {
				t.Fatalf("got %+v err=%v", got, err)
			}
		})
	}
	for _, body := range []string{
		`{"message":"go","reasoning_effort":"high"}`,
		`{"message":"go","model":"vendor/exact","reasoning_effort":null}`,
		`{"message":"go","model":"vendor/exact","reasoning_effort":true}`,
		`{"message":"go","model":"vendor/exact","reasoning_effort":1}`,
		`{"message":"go","model":"vendor/exact","reasoning_effort":""}`,
		`{"message":"go","model":"vendor/exact","reasoning_effort":"off"}`,
		`{"message":"go","model":"vendor/exact","reasoning_effort":" HIGH "}`,
		`{"message":"go","model":"vendor/exact","reasoning_effort":"High"}`,
		`{"message":"go","model":"vendor/exact","reasoning_effort":"low","reasoning_effort":"high"}`,
		`{"message":"go","model":"vendor/exact","Reasoning_Effort":"high"}`,
	} {
		if _, err := decodeV3MessageRequest([]byte(body)); !errors.Is(err, errInvalidReasoningEffort) {
			t.Fatalf("body %s: %v", body, err)
		}
	}
	got, err := decodeV3MessageRequest([]byte(`{"message":"legacy","model":"vendor/exact"}`))
	if err != nil || got.ReasoningEffort != "" {
		t.Fatalf("legacy %+v err=%v", got, err)
	}
}

func TestDecodeV3MaxOutputTokensStrictAndOptional(t *testing.T) {
	for _, test := range []struct {
		body string
		cap  int
		err  error
	}{
		{`{"message":"go","model":"vendor/exact","max_output_tokens":512}`, 512, nil},
		{`{"message":"go","model":"vendor/exact","anonymize":true,"max_output_tokens":512}`, 512, nil},
		{`{"message":"go","model":"vendor/exact"}`, 0, nil},
		{`{"message":"go","max_output_tokens":512}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","max_output_tokens":0}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","max_output_tokens":-1}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","max_output_tokens":1.5}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","max_output_tokens":1e3}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","max_output_tokens":true}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","max_output_tokens":null}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","max_output_tokens":"512"}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","max_output_tokens":9223372036854775808}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","max_output_tokens":512,"max_output_tokens":1024}`, 0, errInvalidMaxOutputTokens},
		{`{"message":"go","model":"vendor/exact","Max_Output_Tokens":512}`, 0, errInvalidMaxOutputTokens},
	} {
		t.Run(test.body, func(t *testing.T) {
			got, err := decodeV3MessageRequest([]byte(test.body))
			if !errors.Is(err, test.err) || (err == nil && got.MaxOutputTokens != test.cap) {
				t.Fatalf("got %+v err=%v want %v", got, err, test.err)
			}
		})
	}
}
