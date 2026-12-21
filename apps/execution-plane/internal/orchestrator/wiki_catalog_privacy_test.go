package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func newWikiCatalogPrivacyTurn(t *testing.T) *pii.Turn {
	t.Helper()
	service, err := pii.NewService(diagnosticNumericRewriteAnalyzer{}, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func TestWikiCatalogControlArgumentsStayLocal(t *testing.T) {
	turn := newWikiCatalogPrivacyTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	for _, tc := range []struct {
		name      string
		original  string
		local     string
		projected string
	}{
		{"wiki_get_category_index", `{"from":123,"to":123456,"catalog_revision":0,"category_id":"category","type":"raw"}`, `{"catalog_revision":0,"category_id":"category","from":123,"to":123456,"type":"raw"}`, `{"category_id":"category","type":"raw"}`},
		{"wiki_query_category_index", `{"category_id":"category","catalog_revision":123456,"query":"123"}`, `{"catalog_revision":123456,"category_id":"category","query":"[AMOUNT_1]"}`, `{"category_id":"category","query":"[AMOUNT_1]"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proposal := ToolCall{Name: tc.name, Arguments: tc.original}
			calls, err := prepareToolDispatch(ctx, turn, []ToolCall{proposal})
			if err != nil || len(calls) != 1 || calls[0].Arguments != tc.local {
				t.Fatalf("local dispatch = %v, %v; want %s", calls, err, tc.local)
			}
			historyTurn := newWikiCatalogPrivacyTurn(t)
			protected, err := ProtectMessage(pii.WithTurn(context.Background(), historyTurn), historyTurn, Message{Role: "assistant", ToolCalls: []ToolCall{proposal}})
			if err != nil || len(protected.ToolCalls) != 1 || protected.ToolCalls[0].Arguments != tc.projected {
				t.Fatalf("provider history = %+v, %v; want %s", protected, err, tc.projected)
			}
			event, err := ProtectEvent(ctx, turn, Event{Type: EventAgentToolStart, Payload: map[string]any{
				"tool_name": tc.name, "args": parsedArgsOrEmpty(calls[0].Arguments),
			}})
			if err != nil {
				t.Fatal(err)
			}
			args, err := json.Marshal(event.Payload["args"])
			if err != nil || string(args) != tc.projected {
				t.Fatalf("event args = %s, %v; want %s", args, err, tc.projected)
			}
		})
	}
}

func TestWikiCatalogControlArgumentsRejectInvalidAndUnrelatedValues(t *testing.T) {
	for _, tc := range []ToolCall{
		{Name: "wiki_get_category_index", Arguments: `{"from":0}`},
		{Name: "wiki_get_category_index", Arguments: `{"to":1.5}`},
		{Name: "wiki_get_category_index", Arguments: `{"from":"123"}`},
		{Name: "wiki_get_category_index", Arguments: `{"from":9223372036854775808}`},
		{Name: "wiki_get_category_index", Arguments: `{"to":9007199254740992}`},
		{Name: "wiki_query_category_index", Arguments: `{"catalog_revision":-1}`},
		{Name: "wiki_query_category_index", Arguments: `{"catalog_revision":null}`},
		{Name: "wiki_query_category_index", Arguments: `{"from":123}`},
		{Name: "wiki_get_category_index", Arguments: `{"other":{"from":123}}`},
		{Name: "wiki_read_source", Arguments: `{"from":123}`},
	} {
		turn := newWikiCatalogPrivacyTurn(t)
		calls, err := prepareToolDispatch(pii.WithTurn(context.Background(), turn), turn, []ToolCall{tc})
		if !errors.Is(err, ErrPrivacyBoundary) || len(calls) != 0 {
			t.Errorf("%s %s = %v, %v; want privacy rejection", tc.Name, tc.Arguments, calls, err)
		}
	}
}

func TestWikiReadContentRemainsProtected(t *testing.T) {
	turn := newWikiCatalogPrivacyTurn(t)
	protected, err := protectWikiReadResult(context.Background(), turn, map[string]any{
		"path":     "raw/synthetic.pdf",
		"content":  "123",
		"revision": json.Number("123456"),
	})
	if err != nil {
		t.Fatal(err)
	}
	content, err := json.Marshal(protected)
	if err != nil || strings.Contains(string(content), `"content":"123"`) || !strings.Contains(string(content), "[AMOUNT_1]") || !strings.Contains(string(content), `"revision":123456`) {
		t.Fatalf("unexpected Wiki read projection: %s, %v", content, err)
	}
}

func TestWikiCatalogHistoryRejectionLogsOnlySafeMetadata(t *testing.T) {
	logs := captureAssistantDiagnosticLog(t)
	turn := newWikiCatalogPrivacyTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	provider := &privacyProvider{turn: turn}
	_, _, err := provider.protectRequest(ctx, []Message{{
		Role: "assistant",
		ToolCalls: []ToolCall{{
			ID:        "synthetic-identifier-never-log",
			Name:      "wiki_get_category_index",
			Arguments: `{"from":"synthetic-argument-never-log"}`,
		}},
	}}, WikiTools("retrieval"))
	if !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("privacy rejection = %v", err)
	}
	output := logs.String()
	if !strings.Contains(output, "role=assistant rejected_field=tool_call_arguments rejected_kind=unsupported_json tool_name=wiki_get_category_index") || strings.Contains(output, "never-log") {
		t.Fatalf("unexpected privacy diagnostic: %s", output)
	}
}

func TestWikiCatalogDispatchDiagnosticNamesOnlyKnownTools(t *testing.T) {
	logs := captureAssistantDiagnosticLog(t)
	turn := newWikiCatalogPrivacyTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	for _, tc := range []ToolCall{
		{Name: "wiki_get_category_index", Arguments: `{"from":false}`},
		{Name: "list_company_documents", Arguments: `{"offset":123}`},
		{Name: "synthetic-tool-name-never-log", Arguments: `{"number":123}`},
	} {
		if _, err := prepareToolDispatch(ctx, turn, []ToolCall{tc}); !errors.Is(err, ErrPrivacyBoundary) {
			t.Fatalf("dispatch did not reject %s: %v", tc.Name, err)
		}
	}
	output := logs.String()
	if !strings.Contains(output, "tool_name=wiki_get_category_index") || !strings.Contains(output, "tool_name=list_company_documents") ||
		!strings.Contains(output, "tool_name=unavailable") || strings.Contains(output, "never-log") {
		t.Fatalf("unexpected dispatch diagnostic: %s", output)
	}
}

func TestWikiCorrelationDoesNotFeedProviderIDToPII(t *testing.T) {
	turn := newWikiCatalogPrivacyTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	originalID := "123"
	proposal := ToolCall{ID: originalID, Name: "wiki_get_category_index", Arguments: `{"category_id":"category","from":123}`}
	assistant := AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{proposal}}
	for _, tools := range [][]Tool{nil, {{Name: proposal.Name, Kind: ToolKindClient}}} {
		message, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, tools, assistant)
		if err != nil || len(message.ToolCalls) != 1 || message.ToolCalls[0].ID != originalID || message.ToolCalls[0].wikiCorrelationID != "" {
			t.Fatalf("unoffered call changed: %+v, %v", message, err)
		}
	}
	message, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, WikiTools("retrieval"), assistant)
	if err != nil || len(message.ToolCalls) != 1 {
		t.Fatalf("native call validation = %+v, %v", message, err)
	}
	call := message.ToolCalls[0]
	if call.ID == originalID || call.ID != call.wikiCorrelationID || call.Arguments != proposal.Arguments {
		t.Fatalf("native call correlation or argument mismatch: %+v", call)
	}
	calls, err := prepareToolDispatch(ctx, turn, []ToolCall{call})
	if err != nil || len(calls) != 1 || !strings.Contains(calls[0].Arguments, `"from":123`) {
		t.Fatalf("dispatch = %+v, %v", calls, err)
	}
	result := approvedToolResultMessage(call, "123")
	provider := &privacyProvider{turn: turn}
	protected, _, err := provider.protectRequest(ctx, []Message{{Role: "assistant", ToolCalls: []ToolCall{call}}, result}, WikiTools("retrieval"))
	if err != nil || len(protected) != 2 || protected[0].ToolCalls[0].ID != protected[1].ToolCallID ||
		strings.Contains(protected[0].ToolCalls[0].Arguments, "123") || protected[1].Content != "[AMOUNT_1]" {
		t.Fatalf("protected request = %+v, %v", protected, err)
	}
}

func TestWikiCorrelationDoesNotTrustMatchingCallerStrings(t *testing.T) {
	turn := newWikiCatalogPrivacyTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	_, err := ProtectMessage(ctx, turn, Message{Role: "tool", ToolCallID: "123", Content: "ordinary result", wikiCorrelationID: "ctok_mismatched"})
	if !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("invalid provenance accepted: %v", err)
	}
}

func TestWikiReadResultProtectsDocumentBodyButPreservesTypedCoordinates(t *testing.T) {
	turn := newWikiCatalogPrivacyTurn(t)
	row, err := decodeJSONValue(`{"artifact_id":"artifact","document":{"content":"123","revision":123456,"offset":123,"next_offset":null,"total_bytes":123456}}`)
	if err != nil {
		t.Fatal(err)
	}
	protected, err := protectWikiReadResult(context.Background(), turn, row)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(protected)
	if err != nil || string(got) != `{"artifact_id":"artifact","document":{"content":"[AMOUNT_1]","next_offset":null,"offset":123,"revision":123456,"total_bytes":123456}}` {
		t.Fatalf("unexpected protected document: %s (%v)", got, err)
	}
	for _, value := range []any{json.Number("-1"), json.Number("1.2"), "123"} {
		if _, err := protectWikiReadResult(context.Background(), turn, map[string]any{"revision": value}); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Errorf("malformed metadata %v was not rejected: %v", value, err)
		}
	}
}

func TestWikiCatalogFilenameIsProtectedBeforeModelReplay(t *testing.T) {
	turn := newWikiCatalogPrivacyTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	result, err := protectWikiCatalogText(ctx, turn, map[string]any{
		"catalog_revision": json.Number("123"),
		"entries": []any{map[string]any{
			"type": "raw", "description": "synthetic catalog fixture",
			"original_name": "123", "canonical_path": "raw/source.md",
		}},
	})
	want := `{"catalog_revision":123,"entries":[{"canonical_path":"raw/source.md","description":"synthetic catalog fixture","original_name":"[AMOUNT_1]","type":"raw"}]}`
	encoded, encodeErr := json.Marshal(result)
	if err != nil || encodeErr != nil || string(encoded) != want {
		t.Fatalf("catalog projection = %s, %v, %v; want %s", encoded, err, encodeErr, want)
	}
	for _, invalid := range []any{
		map[string]any{"entries": "invalid"},
		map[string]any{"entries": []any{false}},
		map[string]any{"entries": []any{map[string]any{"original_name": json.Number("42")}}},
	} {
		if _, err := protectWikiCatalogText(ctx, turn, invalid); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatalf("invalid catalog was accepted: %v, %v", invalid, err)
		}
	}
	if _, err := protectWikiCatalogText(ctx, turn, []any{}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("invalid root was accepted: %v", err)
	}
}
