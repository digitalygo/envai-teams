package gateway

import (
	"errors"
	"strings"
	"testing"
)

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
