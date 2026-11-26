package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestProtectSchemaChildLocationsRequireObjectOrBooleanSchemas(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	ctx := pii.WithTurn(context.Background(), turn)

	validSchemas := []map[string]any{
		{"items": false},
		{"items": map[string]any{"type": "string"}},
		{"prefixItems": []any{map[string]any{"type": "string"}, true}},
		{"additionalItems": false},
		{"additionalProperties": true},
		{"additionalProperties": map[string]any{"type": "integer"}},
		{"contains": map[string]any{"type": "string"}},
		{"not": false},
		{"not": map[string]any{"type": "null"}},
		{"if": map[string]any{"type": "object"}, "then": true, "else": false},
		{"allOf": []any{map[string]any{"type": "object"}, false}},
		{"anyOf": []any{true, map[string]any{"type": "string"}}},
		{"oneOf": []any{map[string]any{"type": "integer"}}},
		{"propertyNames": map[string]any{"type": "string"}},
		{"unevaluatedItems": false},
		{"unevaluatedProperties": map[string]any{"type": "number"}},
		{"contentSchema": map[string]any{"type": "object"}},
		{"type": "object", "properties": map[string]any{"field": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}},
		{"type": "object", "properties": map[string]any{"field": map[string]any{"allOf": []any{map[string]any{"type": "string"}, true}}}},
		{"allOf": []any{map[string]string{"type": "string"}}},
		{"type": "object", "properties": map[string]any{"field": map[string]string{"type": "string"}}},
	}
	for _, valid := range validSchemas {
		if _, err := protectSchema(ctx, turn, valid); err != nil {
			t.Fatalf("valid schema %v rejected: %v", valid, err)
		}
		capture := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "ok"}}}
		if _, err := wrapPrivacyProvider(capture, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "safe"}}, []Tool{{Name: "lookup", Parameters: valid}}); err != nil {
			t.Fatalf("privacyProvider rejected valid schema %v: %v", valid, err)
		}
		if capture.calls != 1 {
			t.Fatalf("privacyProvider calls=%d for valid schema %v, want 1", capture.calls, valid)
		}
	}

	invalidSchemas := []map[string]any{
		{"items": "schema"},
		{"items": 42},
		{"items": nil},
		{"items": []any{"schema"}},
		{"items": []any{42}},
		{"items": []any{nil}},
		{"prefixItems": "schema"},
		{"prefixItems": []any{map[string]any{"type": "string"}, "schema"}},
		{"additionalItems": "schema"},
		{"not": "schema"},
		{"not": 0},
		{"not": nil},
		{"contains": json.Number("1")},
		{"additionalProperties": "false"},
		{"additionalProperties": 0},
		{"additionalProperties": nil},
		{"allOf": "schema"},
		{"allOf": 42},
		{"allOf": nil},
		{"allOf": []any{"schema"}},
		{"allOf": []any{map[string]any{"type": "string"}, 42}},
		{"anyOf": []any{nil}},
		{"oneOf": []any{[]any{map[string]any{"type": "string"}}}},
		{"propertyNames": "schema"},
		{"propertyNames": []string{"schema"}},
		{"unevaluatedItems": 1.5},
		{"unevaluatedProperties": "schema"},
		{"contentSchema": "schema"},
		{"if": "schema"},
		{"then": 42},
		{"else": nil},
		{"properties": map[string]any{"field": map[string]any{"items": "schema"}}},
		{"properties": map[string]any{"field": map[string]any{"allOf": []any{42}}}},
		{"items": map[string]any{"items": 42}},
	}
	for _, invalid := range invalidSchemas {
		if _, err := protectSchema(ctx, turn, invalid); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("invalid schema %v error=%v, want ErrUnsupportedJSON", invalid, err)
		}
		capture := &privacyCaptureProvider{}
		if _, err := wrapPrivacyProvider(capture, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "safe"}}, []Tool{{Name: "lookup", Parameters: invalid}}); !errors.Is(err, ErrPrivacyBoundary) || capture.calls != 0 {
			t.Fatalf("privacyProvider transmitted invalid schema %v: err=%v calls=%d", invalid, err, capture.calls)
		}
	}
}

func TestProtectSchemaNumericConstraintsUseJSONSerialization(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	ctx := pii.WithTurn(context.Background(), turn)

	validSchemas := []map[string]any{
		{"minimum": float64(1.5), "maximum": 10, "multipleOf": 0.5, "exclusiveMinimum": json.Number("0.5")},
		{"minLength": float64(1), "maxLength": json.Number("255"), "minItems": 0, "maxItems": 10},
		{"minimum": float64(100000)},
		{"multipleOf": float32(0.5), "minLength": 2},
		{"minimum": int(1)},
		{"minimum": int8(1)},
		{"minimum": int16(1)},
		{"minimum": int32(1)},
		{"minimum": int64(1)},
		{"minimum": uint(1)},
		{"minimum": uint8(1)},
		{"minimum": uint16(1)},
		{"minimum": uint32(1)},
		{"minimum": uint64(1)},
		{"minimum": float32(1.5)},
		{"minLength": int(1)},
		{"minLength": int8(1)},
		{"minLength": int16(1)},
		{"minLength": int32(1)},
		{"minLength": int64(1)},
		{"minLength": uint(1)},
		{"minLength": uint8(1)},
		{"minLength": uint16(1)},
		{"minLength": uint32(1)},
		{"minLength": uint64(1)},
		{"minLength": float32(1)},
	}
	for _, valid := range validSchemas {
		if _, err := protectSchema(ctx, turn, valid); err != nil {
			t.Fatalf("valid numeric constraint schema %v rejected: %v", valid, err)
		}
	}

	invalidSchemas := []map[string]any{
		{"minimum": float64(1000000)},
		{"maximum": float32(1234567)},
		{"multipleOf": float64(0.000001)},
		{"exclusiveMaximum": float64(1e20)},
		{"minimum": float64(1234567)},
		{"minLength": float64(1000000)},
		{"maxLength": float32(1000000)},
		{"minItems": float64(1234567)},
		{"maxItems": float64(1000000)},
		{"minContains": float64(1000000)},
		{"minimum": json.Number("00123")},
		{"minLength": json.Number("001")},
		{"minimum": float32(math.NaN())},
		{"minimum": float64(math.Inf(1))},
		{"minLength": int(-1)},
		{"minLength": int8(-1)},
		{"minLength": int16(-1)},
		{"minLength": int32(-1)},
		{"minLength": int64(-1)},
		{"minLength": float32(-1)},
		{"minLength": float64(-1)},
		{"minLength": float32(math.NaN())},
		{"enum": []any{math.NaN()}},
		{"x-custom": math.NaN()},
	}
	for _, invalid := range invalidSchemas {
		if _, err := protectSchema(ctx, turn, invalid); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("numeric constraint %v error=%v, want ErrUnsupportedJSON", invalid, err)
		}
		capture := &privacyCaptureProvider{}
		if _, err := wrapPrivacyProvider(capture, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "safe"}}, []Tool{{Name: "lookup", Parameters: invalid}}); !errors.Is(err, ErrPrivacyBoundary) || capture.calls != 0 {
			t.Fatalf("privacyProvider transmitted numeric constraint %v: err=%v calls=%d", invalid, err, capture.calls)
		}
	}
}
