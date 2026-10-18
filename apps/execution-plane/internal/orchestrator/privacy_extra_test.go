package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type privacyStreamingCapture struct {
	messages []Message
	calls    int
	delta    string
	response ProviderResponse
	err      error
}

func (p *privacyStreamingCapture) Chat(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
	return ProviderResponse{}, nil
}

func (p *privacyStreamingCapture) ChatStream(_ context.Context, _ string, messages []Message, _ []Tool, onDelta func(string) error) (ProviderResponse, error) {
	p.calls++
	p.messages = append([]Message(nil), messages...)
	if p.err != nil {
		return ProviderResponse{}, p.err
	}
	if p.delta != "" {
		if err := onDelta(p.delta); err != nil {
			return ProviderResponse{}, err
		}
	}
	return p.response, nil
}

type privacyNumericAnalyzer struct{}

func (privacyNumericAnalyzer) Analyze(_ context.Context, text string, _ map[string]string) (string, map[string]string, error) {
	if text == "123" {
		return "[AMOUNT_1]", map[string]string{"[AMOUNT_1]": "123"}, nil
	}
	return text, map[string]string{}, nil
}

func newPrivacyTurnForTest(t *testing.T) (*pii.Turn, func()) {
	t.Helper()
	server := privacyHTTPServer(t)
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{UserID: "usr_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	if _, err = turn.Text(context.Background(), "alice@example.test"); err != nil {
		server.Close()
		t.Fatal(err)
	}
	return turn, server.Close
}

func TestPrivacyStreamingProviderPreservesStreamingAndMasksContent(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	inner := &privacyStreamingCapture{delta: "fragment", response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "alice@example.test"}}}
	provider := wrapPrivacyProvider(inner, turn)
	streaming, ok := provider.(StreamingProvider)
	if !ok {
		t.Fatal("streaming provider capability was lost")
	}
	var deltas []string
	response, err := streaming.ChatStream(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: "user", Content: "alice@example.test"}}, nil, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if inner.calls != 1 || len(inner.messages) != 1 || strings.Contains(inner.messages[0].Content, "alice@example.test") {
		t.Fatalf("captured stream request=%+v calls=%d", inner.messages, inner.calls)
	}
	if len(deltas) != 1 || deltas[0] != "fragment" || response.Message.Content != "[EMAIL_1]" {
		t.Fatalf("deltas=%v response=%+v", deltas, response.Message)
	}
}

func TestPrivacyStreamingProviderFailsClosedOnInputAndOutputErrors(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	inner := &privacyStreamingCapture{err: errors.New("upstream unavailable")}
	provider := wrapPrivacyProvider(inner, turn).(StreamingProvider)
	if _, err := provider.ChatStream(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: "user", Content: "safe"}}, nil, func(string) error { return nil }); err == nil || !strings.Contains(err.Error(), "provider request failed") {
		t.Fatalf("upstream error=%v", err)
	}
	if inner.calls != 1 {
		t.Fatalf("stream calls=%d", inner.calls)
	}
	inner.err = nil
	if _, err := provider.ChatStream(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: "user", Content: "safe"}}, []Tool{{Name: "read", Description: "data:image/png;base64,AAECAw=="}}, func(string) error { return nil }); !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatalf("unsafe tool schema error=%v", err)
	}
	if inner.calls != 1 {
		t.Fatalf("provider called for unsafe schema: %d", inner.calls)
	}
	inner.response = ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "[EMAIL_9]"}}
	if _, err := provider.ChatStream(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: "user", Content: "safe"}}, nil, func(string) error { return nil }); !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatalf("unknown response placeholder error=%v", err)
	}
}

func TestPrivacyEventProtectsValuesAndRetainsSignature(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	signature := map[string]any{"alg": "EdDSA", "kid": "sig_1", "sig": "synthetic-signature"}
	event := NewEvent(EventAgentToolRequest, &AgentRef{InstanceID: "ag_1", Name: "alice@example.test", Role: "member"}, map[string]any{
		"call_id":   "call_1",
		"tool_name": "lookup",
		"args":      map[string]any{"alice@example.test": "alice@example.test", "count": 1},
		"signature": signature,
	})
	protected, err := ProtectEvent(pii.WithTurn(context.Background(), turn), turn, event)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(protected)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "alice@example.test") || protected.Agent.Name != "[EMAIL_1]" {
		t.Fatalf("event retained raw PII: %s", encoded)
	}
	if !reflectJSONEqual(protected.Payload["signature"], signature) {
		t.Fatalf("signature mutated: %v", protected.Payload["signature"])
	}
}

func TestPrivacyPayloadDecodingAndSchemaBranches(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	ctx := pii.WithTurn(context.Background(), turn)
	value, err := decodeJSONValue(`{"nested":["alice@example.test",null,true],"count":3}`)
	if err != nil {
		t.Fatal(err)
	}
	protected, err := protectDataValue(ctx, turn, value)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(protected)
	if err != nil || strings.Contains(string(encoded), "alice@example.test") {
		t.Fatalf("protected data=%s error=%v", encoded, err)
	}
	for _, raw := range []string{`{"duplicate":1,"duplicate":2}`, `{"trailing":true} false`, `{`, `{"open":1`, `}`, `["open"`} {
		if _, err = decodeJSONValue(raw); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("invalid JSON %q error=%v", raw, err)
		}
	}
	if _, err = protectDataValue(ctx, turn, struct{}{}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("unsupported value error=%v", err)
	}
	if _, err = protectToolCallArguments(ctx, turn, ToolCall{Arguments: "[]"}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("non-object arguments error=%v", err)
	}
	schema, err := protectSchema(ctx, turn, map[string]any{
		"type":       "object",
		"properties": map[string]any{"recipient": map[string]any{"type": "string", "description": "alice@example.test"}},
		"required":   []string{"recipient"},
		"items":      map[string]any{"type": "string"},
		"anyOf":      []any{map[string]any{"type": "string"}},
		"$defs":      map[string]any{"payload": map[string]any{"type": "string", "description": "alice@example.test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err = json.Marshal(schema)
	if err != nil || strings.Contains(string(encoded), "alice@example.test") || schema["type"] != "object" {
		t.Fatalf("protected schema=%s error=%v", encoded, err)
	}
	if _, err = protectSchemaValue(ctx, turn, map[string]string{"type": "string"}); err != nil {
		t.Fatal(err)
	}
	if _, err = protectSchemaValue(ctx, turn, []string{"alice@example.test"}); err != nil {
		t.Fatal(err)
	}
	for _, invalidSchema := range []map[string]any{
		{"properties": "invalid"},
		{"properties": map[string]any{"field": "not a schema"}},
		{"required": "field"},
		{"$defs": "invalid"},
	} {
		if _, err = protectSchema(ctx, turn, invalidSchema); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("invalid schema %v error=%v", invalidSchema, err)
		}
	}
	if !longDigitSequence("1234567") || longDigitSequence("12.34") || longDigitSequence("12abc3456") {
		t.Fatal("numeric safety classifier mismatch")
	}
}

func TestProtectTextAndNumbersFailClosed(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	ctx := pii.WithTurn(context.Background(), turn)
	if value, err := protectText(ctx, turn, "  "); err != nil || value != "  " {
		t.Fatalf("blank text=%q error=%v", value, err)
	}
	if _, err := protectText(ctx, turn, string([]byte{0xff})); !errors.Is(err, pii.ErrInvalidText) {
		t.Fatalf("invalid UTF-8 error=%v", err)
	}
	if _, err := protectText(ctx, turn, "data:image/png;base64,AAECAw=="); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("data URI error=%v", err)
	}
	if _, err := protectText(ctx, turn, strings.Repeat("A", 128)); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("base64 payload error=%v", err)
	}
	if value, err := protectText(ctx, turn, "alice@example.test"); err != nil || value != "[EMAIL_1]" {
		t.Fatalf("protected text=%q error=%v", value, err)
	}
	if err := protectNumber(ctx, turn, "12"); err != nil {
		t.Fatal(err)
	}
	if err := protectNumber(ctx, turn, "12345678"); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("long number error=%v", err)
	}
	analyzer := privacyNumericAnalyzer{}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	numericTurn, err := service.Begin(context.Background(), pii.Scope{UserID: "usr_2", WorkspaceID: "wsp_2", ChatID: "cht_2"}, pii.Claim{TurnID: "cmpl_2", Token: "claim_2", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = protectNumber(pii.WithTurn(context.Background(), numericTurn), numericTurn, "123"); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("transformed number error=%v", err)
	}
}

func reflectJSONEqual(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftJSON) == string(rightJSON)
}
