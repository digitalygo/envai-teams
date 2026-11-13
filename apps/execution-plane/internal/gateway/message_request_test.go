package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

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
