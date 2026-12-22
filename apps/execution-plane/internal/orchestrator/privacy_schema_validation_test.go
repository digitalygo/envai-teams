package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"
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
	for index, invalid := range invalidSchemas {
		if _, err := protectSchema(ctx, turn, invalid); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("numeric constraint %v error=%v, want ErrUnsupportedJSON", invalid, err)
		}
		capture := &privacyCaptureProvider{}
		_, err := wrapPrivacyProvider(capture, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "safe"}}, []Tool{{Name: "lookup", Parameters: invalid}})
		if index < 10 {
			if err != nil || capture.calls != 1 {
				t.Fatalf("valid structural number %v: err=%v calls=%d", invalid, err, capture.calls)
			}
		} else if !errors.Is(err, ErrPrivacyBoundary) || capture.calls != 0 {
			t.Fatalf("privacyProvider transmitted malformed numeric constraint %v: err=%v calls=%d", invalid, err, capture.calls)
		}
	}
}

type verdaBuildingNumAnalyzer struct{}

func (verdaBuildingNumAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if text == "255" {
		if existing, ok := dictionary["[BUILDINGNUM_1]"]; ok && existing != "255" {
			return "", nil, pii.ErrDictionaryConflict
		}
		delta := map[string]string{}
		if _, ok := dictionary["[BUILDINGNUM_1]"]; !ok {
			delta["[BUILDINGNUM_1]"] = "255"
		}
		return "[BUILDINGNUM_1]", delta, nil
	}
	if strings.Contains(text, "alice@example.test") {
		if existing, ok := dictionary["[EMAIL_1]"]; ok && existing != "alice@example.test" {
			return "", nil, pii.ErrDictionaryConflict
		}
		delta := map[string]string{}
		if _, ok := dictionary["[EMAIL_1]"]; !ok {
			delta["[EMAIL_1]"] = "alice@example.test"
		}
		return strings.ReplaceAll(text, "alice@example.test", "[EMAIL_1]"), delta, nil
	}
	return text, map[string]string{}, nil
}

type privacyToolStreamCapture struct {
	calls    int
	messages []Message
	tools    []Tool
}

func (p *privacyToolStreamCapture) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	return p.ChatStream(ctx, model, messages, tools, func(string) error { return nil })
}

func (p *privacyToolStreamCapture) ChatStream(_ context.Context, _ string, messages []Message, tools []Tool, onDelta func(string) error) (ProviderResponse, error) {
	p.calls++
	p.messages = cloneMessages(messages)
	p.tools = append([]Tool(nil), tools...)
	if err := onDelta("Acknowledged "); err != nil {
		return ProviderResponse{}, err
	}
	if err := onDelta("[EMAIL_1]"); err != nil {
		return ProviderResponse{}, err
	}
	return ProviderResponse{
		Message:          AssistantMessage{Role: "assistant", Content: "Acknowledged [EMAIL_1]"},
		PromptTokens:     12,
		CompletionTokens: 6,
	}, nil
}

func TestSetChatTitleToolCanonicalSchemaSurvivesBuildingNumAnalyzerOnEmptyTeamRootTurn(t *testing.T) {
	_, turn := newPrivacyRuntimeTurn(t, verdaBuildingNumAnalyzer{}, "cht_title_canon", "cmpl_title_canon")
	sanitizedInput, err := turn.Text(context.Background(), "Please contact alice@example.test")
	if err != nil {
		t.Fatalf("turn.Text() error = %v", err)
	}
	provider := &privacyToolStreamCapture{}
	runtime := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	request := testRequest("cht_title_canon", testUser(sanitizedInput))
	request.CompletionID = "cmpl_title_canon"
	request.Anonymize = true
	request.PrivacyTurn = turn

	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want %q", completion.Status, StatusSucceeded)
	}
	if provider.calls != 1 {
		t.Fatalf("provider.calls = %d, want 1", provider.calls)
	}
	var sawSanitizedUser bool
	for _, msg := range provider.messages {
		if strings.Contains(msg.Content, "alice@example.test") {
			t.Fatalf("provider received raw PII in message: %+v", msg)
		}
		if msg.Role == "user" && strings.Contains(msg.Content, "[EMAIL_1]") {
			sawSanitizedUser = true
		}
	}
	if !sawSanitizedUser {
		t.Fatalf("provider messages missing sanitized user input: %+v", provider.messages)
	}
	var foundTitleTool bool
	for _, tool := range provider.tools {
		if tool.Name == setChatTitleToolName {
			foundTitleTool = true
			props := tool.Parameters["properties"].(map[string]any)
			title := props["title"].(map[string]any)
			if title["minLength"] != 1 || title["maxLength"] != maxChatTitleRunes {
				t.Fatalf("title bounds = (%v, %v), want (1, %d)", title["minLength"], title["maxLength"], maxChatTitleRunes)
			}
		}
	}
	if !foundTitleTool {
		t.Fatalf("provider tools missing %q: %+v", setChatTitleToolName, provider.tools)
	}
	wantDict := map[string]string{"[EMAIL_1]": "alice@example.test"}
	if gotDict := turn.Dictionary(); !maps.Equal(gotDict, wantDict) {
		t.Fatalf("turn.Dictionary() = %v, want %v", gotDict, wantDict)
	}
	turnStarted := firstPayload(events.Events(), EventTurnStarted)
	if turnStarted["input"] != "Please contact [EMAIL_1]" {
		t.Fatalf("turn.started input = %v, want sanitized input", turnStarted["input"])
	}
	if len(eventsOfType(events.Events(), EventAgentTextDelta)) != 2 {
		t.Fatalf("expected 2 streamed text deltas, got %d", len(eventsOfType(events.Events(), EventAgentTextDelta)))
	}
	if last := events.Events()[len(events.Events())-1]; last.Type != EventTurnCompleted {
		t.Fatalf("last event = %q, want %q", last.Type, EventTurnCompleted)
	}
}

func TestSetChatTitleToolDefinitionsDoNotCallPIIAnalyzer(t *testing.T) {
	canonical := SetChatTitleTool()
	plainSameSchema := Tool{
		Kind:        ToolKindServer,
		Name:        setChatTitleToolName,
		Description: setChatTitleToolDescription,
		Parameters: map[string]any{
			"type":                 "object",
			"required":             []string{"title"},
			"additionalProperties": false,
			"properties": map[string]any{
				"title": map[string]any{
					"type":        "string",
					"minLength":   1,
					"maxLength":   maxChatTitleRunes,
					"description": setChatTitleTitleDesc,
				},
			},
		},
	}
	canonicalJSON, err := json.Marshal(canonical)
	if err != nil {
		t.Fatalf("json.Marshal(canonical) error = %v", err)
	}
	plainJSON, err := json.Marshal(plainSameSchema)
	if err != nil {
		t.Fatalf("json.Marshal(plainSameSchema) error = %v", err)
	}
	if string(canonicalJSON) != string(plainJSON) {
		t.Fatalf("canonical tool JSON = %s, want byte-equivalent %s", canonicalJSON, plainJSON)
	}

	var decodedJSON Tool
	if err := json.Unmarshal(canonicalJSON, &decodedJSON); err != nil {
		t.Fatalf("json.Unmarshal error = %v", err)
	}
	decodedJSON.Kind = ToolKindServer

	modifiedMin := SetChatTitleTool()
	modifiedMin.Parameters["properties"].(map[string]any)["title"].(map[string]any)["minLength"] = 2

	modifiedAdditional := SetChatTitleTool()
	modifiedAdditional.Parameters["additionalProperties"] = true

	modifiedDesc := SetChatTitleTool()
	modifiedDesc.Parameters["properties"].(map[string]any)["title"].(map[string]any)["description"] = "Custom title"

	extraProp := SetChatTitleTool()
	extraProp.Parameters["properties"].(map[string]any)["extra"] = map[string]any{"type": "string", "maxLength": 255}

	modifiedName := SetChatTitleTool()
	modifiedName.Name = "custom_title"

	modifiedKind := SetChatTitleTool()
	modifiedKind.Kind = ToolKindClient

	modifiedMax := SetChatTitleTool()
	modifiedMax.Parameters["properties"].(map[string]any)["title"].(map[string]any)["maxLength"] = json.Number("255")

	modifiedTopType := SetChatTitleTool()
	modifiedTopType.Parameters["type"] = "array"

	modifiedRequired := SetChatTitleTool()
	modifiedRequired.Parameters["required"] = []string{"other"}

	modifiedTitleType := SetChatTitleTool()
	modifiedTitleType.Parameters["properties"].(map[string]any)["title"].(map[string]any)["type"] = "integer"

	extraTopKey := SetChatTitleTool()
	extraTopKey.Parameters["x-extra"] = true

	cases := []struct {
		name string
		tool Tool
	}{
		{name: "external same name and schema", tool: plainSameSchema},
		{name: "json unmarshaled same name and schema", tool: decodedJSON},
		{name: "modified minLength", tool: modifiedMin},
		{name: "modified maxLength", tool: modifiedMax},
		{name: "modified additionalProperties", tool: modifiedAdditional},
		{name: "modified title description", tool: modifiedDesc},
		{name: "extra property with 255", tool: extraProp},
		{name: "modified tool name", tool: modifiedName},
		{name: "modified tool kind", tool: modifiedKind},
		{name: "modified top-level type", tool: modifiedTopType},
		{name: "modified required", tool: modifiedRequired},
		{name: "modified title type", tool: modifiedTitleType},
		{name: "extra top-level key", tool: extraTopKey},
	}

	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, turn := newPrivacyRuntimeTurn(t, verdaBuildingNumAnalyzer{}, fmt.Sprintf("cht_ext_%d", index), fmt.Sprintf("cmpl_ext_%d", index))
			ctx := pii.WithTurn(context.Background(), turn)
			capture := &privacyCaptureProvider{}
			_, err := wrapPrivacyProvider(capture, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "safe"}}, []Tool{tc.tool})
			if err != nil || capture.calls != 1 {
				t.Fatalf("%s: err=%v calls=%d, want unchanged tool metadata", tc.name, err, capture.calls)
			}
			before, _ := json.Marshal(tc.tool)
			after, _ := json.Marshal(capture.tools[0])
			if string(before) != string(after) {
				t.Fatalf("provider schema changed: %s != %s", before, after)
			}
		})
	}
}
