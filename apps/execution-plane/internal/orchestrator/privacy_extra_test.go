package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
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
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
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

type privacyCancelProvider struct {
	cancel context.CancelFunc
}

func (p privacyCancelProvider) Chat(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
	p.cancel()
	return ProviderResponse{
		Message:          AssistantMessage{Role: "assistant", Content: "untrusted raw answer"},
		PromptTokens:     11,
		CompletionTokens: 7,
		CostUSD:          0.42,
		CostPresent:      true,
		RequestID:        "request_1",
		InvocationID:     "invocation_1",
	}, errors.Join(errors.New("private upstream response body"), context.Canceled)
}

func TestPrivacyProviderCancellationIsTerminalCancelledWithUsage(t *testing.T) {
	server := privacyHTTPServer(t)
	defer server.Close()
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "chat_1"}, pii.Claim{TurnID: "cmpl_cancel", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	provider := privacyCancelProvider{cancel: cancel}
	runtime := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	request := testRequest("chat_1", testUser("safe input"))
	request.CompletionID = "cmpl_cancel"
	request.Anonymize = true
	request.PrivacyTurn = turn
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(ctx, request, &events)
	if err != nil || completion.Status != StatusCanceled {
		t.Fatalf("completion=%+v error=%v, want cancelled without a provider failure", completion, err)
	}
	if completion.Usage.PromptTokens != 11 || completion.Usage.CompletionTokens != 7 || completion.CostUSD != 0.42 {
		t.Fatalf("cancelled completion lost paid response metadata: %+v", completion)
	}
	terminal, ok := lastEventOfType(events.Events(), EventTurnCancelled)
	if !ok || terminal.Payload["reason"] != "user_cancelled" {
		t.Fatalf("cancel terminal=%+v", terminal)
	}
	terminalJSON, marshalErr := json.Marshal(terminal.Payload)
	if marshalErr != nil || strings.Contains(string(terminalJSON), "private upstream response body") || strings.Contains(string(terminalJSON), "untrusted raw answer") {
		t.Fatalf("cancel terminal exposed upstream response data: %s error=%v", terminalJSON, marshalErr)
	}
}

type privacyRecordingAnalyzer struct {
	rawEmailInputs int
}

func (a *privacyRecordingAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if !strings.Contains(text, "alice@example.test") {
		return text, map[string]string{}, nil
	}
	a.rawEmailInputs++
	if existing, ok := dictionary["[EMAIL_1]"]; ok && existing != "alice@example.test" {
		return "", nil, pii.ErrDictionaryConflict
	}
	delta := map[string]string{}
	if _, ok := dictionary["[EMAIL_1]"]; !ok {
		delta["[EMAIL_1]"] = "alice@example.test"
	}
	return strings.ReplaceAll(text, "alice@example.test", "[EMAIL_1]"), delta, nil
}

type privacyStreamingHistoryProvider struct {
	parentCalls  int
	parentInputs [][]Message
}

func (p *privacyStreamingHistoryProvider) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	return p.ChatStream(ctx, model, messages, tools, func(string) error { return nil })
}

func (p *privacyStreamingHistoryProvider) ChatStream(_ context.Context, _ string, messages []Message, tools []Tool, onDelta func(string) error) (ProviderResponse, error) {
	parent := false
	for _, tool := range tools {
		parent = parent || tool.Name == "delegate_task"
	}
	if parent {
		p.parentCalls++
		p.parentInputs = append(p.parentInputs, append([]Message(nil), messages...))
		if p.parentCalls == 1 {
			return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{delegateCall("delegate_1", "Read source", "Read source", "researcher", "", false)}}}, nil
		}
		if err := onDelta("final stream fragment"); err != nil {
			return ProviderResponse{}, err
		}
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "done"}}, nil
	}
	if err := onDelta("Contact alice@example.test"); err != nil {
		return ProviderResponse{}, err
	}
	return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "Contact alice@example.test"}}, nil
}

type privacySingleStreamingProvider struct{}

func (privacySingleStreamingProvider) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	return privacySingleStreamingProvider{}.ChatStream(ctx, model, messages, tools, func(string) error { return nil })
}

func (privacySingleStreamingProvider) ChatStream(_ context.Context, _ string, _ []Message, _ []Tool, onDelta func(string) error) (ProviderResponse, error) {
	if err := onDelta("Full stream says alice@example.test"); err != nil {
		return ProviderResponse{}, err
	}
	return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "Final answer: alice@example.test"}}, nil
}

func newPrivacyRuntimeTurn(t *testing.T, analyzer pii.Analyzer, chatID, turnID string) (*pii.Service, *pii.Turn) {
	t.Helper()
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: trustProjectA, WorkspaceID: "wsp_1", ChatID: chatID}, pii.Claim{TurnID: turnID, APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return service, turn
}

func TestAnonymizedStreamingHistoryUsesProtectedFinalResponse(t *testing.T) {
	analyzer := &privacyRecordingAnalyzer{}
	_, turn := newPrivacyRuntimeTurn(t, analyzer, "cht_1", "cmpl_1")
	provider := &privacyStreamingHistoryProvider{}
	runtime := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{}, member("researcher", PermissionSet{})), defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	request := testRequest("cht_1", testUser("delegate"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	var childDone bool
	for _, event := range events.Events() {
		if event.Type == EventAgentTextDone && event.Agent != nil && event.Agent.Name == "researcher" {
			childDone = event.Payload["text"] == "Contact alice@example.test"
		}
	}
	if !childDone || provider.parentCalls != 2 || len(provider.parentInputs) != 2 {
		t.Fatalf("protected child final was not emitted before parent continuation: childDone=%v parentCalls=%d", childDone, provider.parentCalls)
	}
	var parentToolOutput string
	for _, message := range provider.parentInputs[1] {
		if message.Role == "tool" {
			parentToolOutput = message.Content
		}
	}
	if parentToolOutput == "" || strings.Contains(parentToolOutput, "alice@example.test") || !strings.Contains(parentToolOutput, "[EMAIL_1]") || analyzer.rawEmailInputs != 1 {
		t.Fatalf("parent continuation history=%q raw analyzer inputs=%d", parentToolOutput, analyzer.rawEmailInputs)
	}
}

func TestAnonymizedParentStreamUsesDisplayFinalResponseForDone(t *testing.T) {
	analyzer := &privacyRecordingAnalyzer{}
	_, turn := newPrivacyRuntimeTurn(t, analyzer, "cht_1", "cmpl_1")
	runtime := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}, privacySingleStreamingProvider{})
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	request := testRequest("cht_1", testUser("answer"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	for _, event := range events.Events() {
		if event.Type == EventAgentTextDone && event.Agent != nil && event.Agent.Role == "orchestrator" {
			if event.Payload["text"] != "Final answer: alice@example.test" {
				t.Fatalf("parent done did not use display final response: %+v", event.Payload)
			}
			return
		}
	}
	t.Fatal("parent agent.text.done was not emitted")
}

type privacyCountingAnalyzer struct {
	calls int
}

func (a *privacyCountingAnalyzer) Analyze(_ context.Context, text string, _ map[string]string) (string, map[string]string, error) {
	a.calls++
	return text, map[string]string{}, nil
}

func TestPrivacyProviderRejectsEmbeddedDataURIInHistoryAndToolResults(t *testing.T) {
	analyzer := &privacyCountingAnalyzer{}
	_, turn := newPrivacyRuntimeTurn(t, analyzer, "cht_1", "cmpl_1")
	provider := &privacyCaptureProvider{}
	protected := wrapPrivacyProvider(provider, turn)
	for _, role := range []string{"assistant", "tool"} {
		_, err := protected.Chat(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: role, Content: "screenshot: data:image/png;base64,AAECAw=="}}, nil)
		if !errors.Is(err, ErrPrivacyBoundary) {
			t.Fatalf("%s content error=%v, want privacy boundary rejection", role, err)
		}
		if provider.calls != 0 || analyzer.calls != 0 {
			t.Fatalf("%s rejection reached provider or analyzer: provider calls=%d analyzer calls=%d", role, provider.calls, analyzer.calls)
		}
	}
}

func TestPrivacyStreamingProviderPreservesStreamingAndDisplaysContent(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	inner := &privacyStreamingCapture{delta: "fragment", response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "alice@example.test"}}}
	provider := wrapPrivacyProvider(inner, turn)
	streaming, ok := provider.(StreamingProvider)
	if !ok {
		t.Fatal("streaming provider capability was lost")
	}
	var deltas []string
	response, err := streaming.ChatStream(withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), turn.Scope().ProjectID, turn.Scope().ProjectID), "model", []Message{{Role: "user", Content: "alice@example.test"}}, nil, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if inner.calls != 1 || len(inner.messages) != 1 || strings.Contains(inner.messages[0].Content, "alice@example.test") {
		t.Fatalf("captured stream request=%+v calls=%d", inner.messages, inner.calls)
	}
	if len(deltas) != 1 || deltas[0] != "fragment" || response.Message.Content != "alice@example.test" {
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
	if _, err := provider.ChatStream(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: "user", Content: "safe"}}, []Tool{{Name: "read", Parameters: map[string]any{"items": "invalid-schema"}}}, func(string) error { return nil }); !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatalf("unsafe tool schema error=%v", err)
	}
	if inner.calls != 1 {
		t.Fatalf("provider called for unsafe schema: %d", inner.calls)
	}
	inner.err = errors.Join(errors.New("private upstream response body"), context.Canceled)
	_, err := provider.ChatStream(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: "user", Content: "safe"}}, nil, func(string) error { return nil })
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "private upstream response body") {
		t.Fatalf("cancelled provider error classification/text = %v", err)
	}
	inner.err = errors.Join(errors.New("private deadline response body"), context.DeadlineExceeded)
	_, err = provider.ChatStream(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: "user", Content: "safe"}}, nil, func(string) error { return nil })
	if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "private deadline response body") {
		t.Fatalf("deadline provider error classification/text = %v", err)
	}
	inner.err = nil
	inner.response = ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "[EMAIL_9]"}, PromptTokens: 11, CompletionTokens: 7, CostUSD: 0.42, CostPresent: true, RequestID: "request_1", InvocationID: "invocation_1"}
	response, err := provider.ChatStream(pii.WithTurn(context.Background(), turn), "model", []Message{{Role: "user", Content: "safe"}}, nil, func(string) error { return nil })
	if err != nil {
		t.Fatalf("literal response placeholder error=%v", err)
	}
	if response.PromptTokens != 11 || response.CompletionTokens != 7 || response.CostUSD != 0.42 || !response.CostPresent || response.RequestID != "request_1" || response.InvocationID != "invocation_1" || response.Message.Content != "[EMAIL_9]" {
		t.Fatalf("privacy failure discarded metadata or retained unprotected content: %+v", response)
	}
}

func TestPrivacyEventProtectsValuesAndRetainsSignature(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	signature := map[string]any{"alg": "EdDSA", "kid": "sig_1", "sig": "synthetic-signature"}
	event := NewEvent(EventAgentToolRequest, &AgentRef{InstanceID: "ag_1", Name: "alice@example.test", Role: "member"}, map[string]any{
		"call_id":   "call_1",
		"tool_name": "lookup",
		"args":      map[string]any{"recipient": "[EMAIL_1]", "count": 1},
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
	if !reflectJSONEqual(protected.Payload["args"], map[string]any{"recipient": "[EMAIL_1]", "count": 1}) {
		t.Fatalf("signed args were changed after signing: %v", protected.Payload["args"])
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
	stringMap, err := protectDataValue(ctx, turn, map[string]string{"alice@example.test": "memo"})
	if err != nil || stringMap.(map[string]string)["[EMAIL_1]"] != "memo" {
		t.Fatalf("protected string map=%v error=%v", stringMap, err)
	}
	stringSlice, err := protectDataValue(ctx, turn, []string{"alice@example.test"})
	if err != nil || stringSlice.([]string)[0] != "[EMAIL_1]" {
		t.Fatalf("protected string slice=%v error=%v", stringSlice, err)
	}
	if _, err = protectToolCallArguments(ctx, turn, ToolCall{Arguments: "[]"}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("non-object arguments error=%v", err)
	}
	defaultValue := map[string]any{"alice@example.test": []any{"memo"}}
	vocabulary := map[string]any{"https://example.test/vocabulary": true}
	schema, err := protectSchema(ctx, turn, map[string]any{
		"type":                  []any{"object", "null"},
		"$schema":               "https://json-schema.org/draft/2020-12/schema",
		"$id":                   "https://example.test/schema",
		"$ref":                  "#/definitions/payload",
		"$anchor":               "root",
		"$dynamicAnchor":        "node",
		"$dynamicRef":           "#node",
		"$vocabulary":           vocabulary,
		"format":                "email",
		"pattern":               "^[a-z]+$",
		"contentEncoding":       "base64",
		"contentMediaType":      "application/json",
		"properties":            map[string]any{"recipient": map[string]any{"type": "string", "description": "alice@example.test"}, "active": true},
		"required":              []any{"recipient"},
		"items":                 map[string]any{"type": "string"},
		"additionalItems":       false,
		"contains":              map[string]any{"type": "string"},
		"not":                   map[string]any{"type": "null"},
		"if":                    map[string]any{"type": "object"},
		"then":                  map[string]any{"required": []string{"recipient"}},
		"else":                  map[string]any{"type": "array"},
		"allOf":                 []any{map[string]any{"type": "object"}},
		"anyOf":                 []any{map[string]any{"type": "string"}},
		"oneOf":                 []any{map[string]any{"type": "integer"}},
		"propertyNames":         map[string]any{"type": "string"},
		"additionalProperties":  false,
		"unevaluatedItems":      map[string]any{"type": "number"},
		"unevaluatedProperties": false,
		"contentSchema":         map[string]any{"type": "object"},
		"$defs":                 map[string]any{"payload": map[string]any{"type": "string", "description": "alice@example.test"}, "empty": false},
		"definitions":           map[string]any{"legacy": map[string]any{"type": "boolean"}},
		"patternProperties":     map[string]any{"^x-": map[string]any{"type": "string"}},
		"dependentSchemas":      map[string]any{"active": map[string]any{"type": "boolean"}},
		"dependentRequired":     map[string]any{"active": []any{"recipient"}},
		"dependencies":          map[string]any{"active": []any{"recipient"}, "recipient": map[string]any{"type": "string"}},
		"minimum":               json.Number("1.5"),
		"maximum":               10,
		"exclusiveMinimum":      1,
		"exclusiveMaximum":      20,
		"multipleOf":            2,
		"minLength":             1,
		"maxLength":             255,
		"minItems":              0,
		"maxItems":              10,
		"minContains":           1,
		"maxContains":           4,
		"minProperties":         1,
		"maxProperties":         5,
		"uniqueItems":           true,
		"readOnly":              false,
		"writeOnly":             false,
		"deprecated":            false,
		"title":                 "Recipient",
		"description":           "A recipient",
		"$comment":              "Schema annotation",
		"enum":                  []any{"alice@example.test"},
		"const":                 "safe",
		"default":               defaultValue,
		"examples":              []any{"example"},
		"example":               "example",
		"x-custom": map[string]any{
			"map":     map[string]string{"key": "value"},
			"strings": []string{"one", "two"},
			"values":  []any{json.Number("12"), 3, true, nil},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err = json.Marshal(schema)
	if err != nil || strings.Contains(string(encoded), "alice@example.test") || !reflectJSONEqual(schema["type"], []any{"object", "null"}) {
		t.Fatalf("protected schema=%s error=%v", encoded, err)
	}
	if schema["$schema"] != "https://json-schema.org/draft/2020-12/schema" || schema["$id"] != "https://example.test/schema" || schema["$ref"] != "#/definitions/payload" || schema["format"] != "email" || schema["pattern"] != "^[a-z]+$" || !reflectJSONEqual(schema["$vocabulary"], vocabulary) {
		t.Fatalf("structural schema keywords changed: %+v", schema)
	}
	if !reflectJSONEqual(defaultValue, map[string]any{"alice@example.test": []any{"memo"}}) || schema["default"].(map[string]any)["[EMAIL_1]"] == nil {
		t.Fatalf("protected data keywords mutated source or retained source keys: source=%v schema=%v", defaultValue, schema["default"])
	}
	if !reflectJSONEqual(schema["required"], []string{"recipient"}) || schema["properties"].(map[string]any)["recipient"] == nil {
		t.Fatalf("structural property names changed: %+v", schema)
	}
	if _, err = protectSchema(ctx, turn, map[string]any{"type": []string{"integer", "number"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = protectSchemaValue(ctx, turn, map[string]string{"type": "string"}); err != nil {
		t.Fatal(err)
	}
	if _, err = protectSchemaValue(ctx, turn, []any{map[string]any{"type": "string"}, true}); err != nil {
		t.Fatal(err)
	}
	for _, invalidSchema := range []map[string]any{
		{"properties": "invalid"},
		{"properties": map[string]any{"field": "not a schema"}},
		{"properties": map[string]any{"alice@example.test": map[string]any{"type": "string"}}, "required": []string{"alice@example.test"}},
		{"required": "field"},
		{"$defs": "invalid"},
		{"type": "unknown"},
		{"x-custom": struct{}{}},
		{"x-custom": 12345678},
		{"$id": "https://example.test/alice@example.test"},
		{"$ref": "#/definitions/alice@example.test"},
		{"pattern": "alice@example.test"},
		{"format": "alice@example.test"},
		{"x-custom": "alice@example.test"},
	} {
		if _, err = protectSchema(ctx, turn, invalidSchema); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("invalid schema %v error=%v", invalidSchema, err)
		}
	}
	provider := &privacyCaptureProvider{}
	_, err = wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "safe"}}, []Tool{{Name: "lookup", Parameters: map[string]any{"type": "object", "properties": map[string]any{"alice@example.test": map[string]any{"type": "string"}}}}})
	if err != nil || provider.calls != 1 {
		t.Fatalf("technical tool property not forwarded: err=%v provider calls=%d", err, provider.calls)
	}
	props := provider.tools[0].Parameters["properties"].(map[string]any)
	if _, ok := props["alice@example.test"]; !ok {
		t.Fatal("tool schema property was rewritten")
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
	numericTurn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_2", WorkspaceID: "wsp_2", ChatID: "cht_2"}, pii.Claim{TurnID: "cmpl_2", APIKeyID: "key_2", Token: "claim_2", Fence: 1}, nil)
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

func TestParentToolResultProtectedBeforeHistoryAndPersistence(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	filesystem := fakesystem.NewMemory("wsp_1")
	if err := filesystem.Preseed(map[string][]byte{"/skills/sample": []byte("Contact alice@example.test for details")}); err != nil {
		t.Fatal(err)
	}
	readSkill := func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{
			ID:        "call_skill_1",
			Name:      skillReadToolName,
			Arguments: `{"title":"sample"}`,
		}}}}, nil
	}
	provider := newFakeProvider([]providerHandler{readSkill, respond("done")}, nil)
	resolver := &fakeResolver{team: testTeam(PermissionSet{"read": true}), defaults: map[string]string{RoleOrchestrator: "model"}}
	runtime := newTestRuntime(resolver, provider)
	var persisted []Message
	request := testRequest("cht_1", testUser("check skill"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.Filesystem = filesystem
	request.HistoryAppend = func(messages []Message) {
		persisted = append(persisted, cloneMessages(messages)...)
	}
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	var foundPersistedTool bool
	for _, msg := range persisted {
		if strings.Contains(msg.Content, "alice@example.test") {
			t.Fatalf("persisted history leaked raw PII: %+v", msg)
		}
		if msg.Role == "tool" && msg.ToolCallID == "call_skill_1" && strings.Contains(msg.Content, "[EMAIL_1]") {
			foundPersistedTool = true
		}
	}
	if !foundPersistedTool {
		t.Fatalf("persisted history missing protected tool result: %+v", persisted)
	}
	calls := provider.Calls()
	if len(calls) != 2 {
		t.Fatalf("provider calls=%d want 2", len(calls))
	}
	var foundRuntimeTool bool
	for _, msg := range calls[1].messages {
		if strings.Contains(msg.Content, "alice@example.test") {
			t.Fatalf("runtime model history leaked raw PII: %+v", msg)
		}
		if msg.Role == "tool" && msg.ToolCallID == "call_skill_1" && strings.Contains(msg.Content, "[EMAIL_1]") {
			foundRuntimeTool = true
		}
	}
	if !foundRuntimeTool {
		t.Fatalf("runtime model history missing protected tool result: %+v", calls[1].messages)
	}
}

func TestParentToolResultProtectionFailureFailsClosedBeforeHistory(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	filesystem := fakesystem.NewMemory("wsp_1")
	if err := filesystem.Preseed(map[string][]byte{"/skills/sample": []byte("data:image/png;base64,AAECAw==")}); err != nil {
		t.Fatal(err)
	}
	readSkill := func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{
			ID:        "call_skill_1",
			Name:      skillReadToolName,
			Arguments: `{"title":"sample"}`,
		}}}}, nil
	}
	provider := newFakeProvider([]providerHandler{readSkill}, nil)
	resolver := &fakeResolver{team: testTeam(PermissionSet{"read": true}), defaults: map[string]string{RoleOrchestrator: "model"}}
	runtime := newTestRuntime(resolver, provider)
	var persisted []Message
	request := testRequest("cht_1", testUser("check skill"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.Filesystem = filesystem
	request.HistoryAppend = func(messages []Message) {
		persisted = append(persisted, cloneMessages(messages)...)
	}
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if !errors.Is(err, ErrPrivacyBoundary) || completion.Status != StatusFailed {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	if len(persisted) != 0 {
		t.Fatalf("unprotected tool result was persisted: %+v", persisted)
	}
	if len(provider.Calls()) != 1 {
		t.Fatalf("provider calls=%d want 1", len(provider.Calls()))
	}
	failed, ok := lastEventOfType(events.Events(), EventTurnFailed)
	if !ok || failed.Payload["code"] != "pii_protection_failed" {
		t.Fatalf("terminal event=%+v", failed)
	}
}

func TestProtectMessageValidatesToolIdentifiersWithoutRebinding(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	ctx := pii.WithTurn(context.Background(), turn)

	for _, invalid := range []Message{
		{Role: "tool", Content: "ok", ToolCallID: "call_alice@example.test"},
		{Role: "tool", Content: "ok", ToolCallID: "call_[EMAIL_9]"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_alice@example.test", Name: "lookup", Arguments: `{"q":"ok"}`}}},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_[EMAIL_9]", Name: "lookup", Arguments: `{"q":"ok"}`}}},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup_alice@example.test", Arguments: `{"q":"ok"}`}}},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_1", Name: "lookup_[EMAIL_9]", Arguments: `{"q":"ok"}`}}},
	} {
		if _, err := ProtectMessage(ctx, turn, invalid); err == nil {
			t.Fatalf("ProtectMessage accepted invalid identifier: %+v", invalid)
		}
		capture := &privacyCaptureProvider{}
		if _, err := wrapPrivacyProvider(capture, turn).Chat(ctx, "model", []Message{invalid}, nil); !errors.Is(err, ErrPrivacyBoundary) || capture.calls != 0 {
			t.Fatalf("privacyProvider accepted invalid identifier %+v: err=%v calls=%d", invalid, err, capture.calls)
		}
	}

	assistantResp := &privacyCaptureProvider{
		response: ProviderResponse{
			Message: AssistantMessage{
				Role:      "assistant",
				ToolCalls: []ToolCall{{ID: "call_alice@example.test", Name: "lookup", Arguments: `{"q":"ok"}`}},
			},
		},
	}
	response, err := wrapPrivacyProvider(assistantResp, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hi"}}, nil)
	if err != nil || len(response.Message.ToolCalls) != 1 || response.Message.ToolCalls[0].ID != "call_alice@example.test" {
		t.Fatalf("provider identifier mutated on receipt: %+v err=%v", response.Message, err)
	}
	if _, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: response.Message.ToolCalls}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("invalid outbound provider identifier accepted: %v", err)
	}

	validToolMsg := Message{Role: "tool", Content: "alice@example.test", ToolCallID: "call_[EMAIL_1]"}
	protectedToolMsg, err := ProtectMessage(ctx, turn, validToolMsg)
	if err != nil {
		t.Fatalf("valid placeholder ref in ToolCallID rejected: %v", err)
	}
	if protectedToolMsg.ToolCallID != "call_[EMAIL_1]" || protectedToolMsg.Content != "[EMAIL_1]" {
		t.Fatalf("unexpected protected tool message: %+v", protectedToolMsg)
	}

	validAssistantMsg := Message{
		Role: "assistant",
		ToolCalls: []ToolCall{{
			ID:        "call_[EMAIL_1]",
			Name:      "lookup_[EMAIL_1]",
			Arguments: `{"target":"alice@example.test"}`,
		}},
	}
	protectedAssistantMsg, err := ProtectMessage(ctx, turn, validAssistantMsg)
	if err != nil {
		t.Fatalf("valid placeholder ref in tool call rejected: %v", err)
	}
	if protectedAssistantMsg.ToolCalls[0].ID != "call_[EMAIL_1]" || protectedAssistantMsg.ToolCalls[0].Name != "lookup_[EMAIL_1]" {
		t.Fatalf("tool call identifiers mutated: %+v", protectedAssistantMsg.ToolCalls[0])
	}
	capture := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "ok"}}}
	if _, err := wrapPrivacyProvider(capture, turn).Chat(ctx, "model", []Message{validAssistantMsg, validToolMsg}, nil); err != nil {
		t.Fatalf("privacyProvider rejected valid placeholder refs: %v", err)
	}
	if capture.calls != 1 || capture.messages[0].ToolCalls[0].ID != "call_[EMAIL_1]" || capture.messages[1].ToolCallID != "call_[EMAIL_1]" {
		t.Fatalf("captured messages mutated valid refs: %+v", capture.messages)
	}
}

func TestProtectSchemaConstraintKeywordScalarsValidated(t *testing.T) {
	turn, closeServer := newPrivacyTurnForTest(t)
	defer closeServer()
	ctx := pii.WithTurn(context.Background(), turn)

	validSchema, err := protectSchema(ctx, turn, map[string]any{
		"minimum":          float64(1.5),
		"maximum":          json.Number("10"),
		"exclusiveMinimum": 0,
		"exclusiveMaximum": 20,
		"multipleOf":       0.5,
		"minLength":        float64(1),
		"maxLength":        json.Number("255"),
		"minItems":         0,
		"maxItems":         10,
		"minContains":      uint(1),
		"maxContains":      4,
		"minProperties":    1,
		"maxProperties":    5,
		"uniqueItems":      true,
		"readOnly":         false,
		"writeOnly":        false,
		"deprecated":       false,
	})
	if err != nil {
		t.Fatalf("valid constraint schema rejected: %v", err)
	}
	if validSchema["minLength"] != float64(1) || validSchema["uniqueItems"] != true {
		t.Fatalf("unexpected valid schema output: %+v", validSchema)
	}

	for _, invalid := range []map[string]any{
		{"minimum": "alice@example.test"},
		{"maximum": true},
		{"exclusiveMinimum": math.NaN()},
		{"exclusiveMaximum": math.Inf(1)},
		{"multipleOf": json.Number("not-a-number")},
		{"multipleOf": json.Number("1e999")},
		{"minimum": 12345678},
		{"maximum": json.Number("12345678")},
		{"minLength": "5"},
		{"maxLength": 1.5},
		{"minItems": json.Number("1.5")},
		{"maxItems": -1},
		{"minContains": json.Number("-1")},
		{"maxContains": true},
		{"minProperties": nil},
		{"maxProperties": 12345678},
		{"uniqueItems": "true"},
		{"readOnly": 1},
		{"writeOnly": []any{false}},
		{"deprecated": map[string]any{"flag": true}},
	} {
		if _, err := protectSchema(ctx, turn, invalid); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("malformed constraint %v error=%v, want ErrUnsupportedJSON", invalid, err)
		}
		// Shape remains validated. A valid large technical bound is no longer PII.
		technicalBound := invalid["maxProperties"] == 12345678 || invalid["minimum"] == 12345678 || invalid["maximum"] == json.Number("12345678")
		capture := &privacyCaptureProvider{}
		_, err := wrapPrivacyProvider(capture, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "safe"}}, []Tool{{Name: "lookup", Parameters: invalid}})
		if technicalBound {
			if err != nil || capture.calls != 1 {
				t.Fatalf("technical bound %v rejected: err=%v calls=%d", invalid, err, capture.calls)
			}
		} else if !errors.Is(err, ErrPrivacyBoundary) || capture.calls != 0 {
			t.Fatalf("privacyProvider transmitted malformed constraint %v: err=%v calls=%d", invalid, err, capture.calls)
		}
	}

	for index, sensitive := range []map[string]any{
		{"minimum": 123},
		{"maxLength": 123},
	} {
		numService, err := pii.NewService(privacyNumericAnalyzer{}, newPrivacyTestStore())
		if err != nil {
			t.Fatal(err)
		}
		numTurn, err := numService.Begin(context.Background(), pii.Scope{ProjectID: "prj_3", WorkspaceID: "wsp_3", ChatID: fmt.Sprintf("cht_3_%d", index)}, pii.Claim{TurnID: fmt.Sprintf("cmpl_3_%d", index), APIKeyID: "key_3", Token: "claim_3", Fence: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		numCtx := pii.WithTurn(context.Background(), numTurn)
		if _, err := protectSchema(numCtx, numTurn, sensitive); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("analyzer-transformed constraint %v error=%v, want ErrUnsupportedJSON", sensitive, err)
		}
	}
}
