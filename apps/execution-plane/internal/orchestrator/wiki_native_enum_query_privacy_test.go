package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type wikiEnumRewriteAnalyzer struct{}

func (wikiEnumRewriteAnalyzer) Analyze(ctx context.Context, text string, dict map[string]string) (string, map[string]string, error) {
	for _, pair := range []struct{ original, token string }{{"raw", "[FULLNAME_1]"}, {"artifact", "[FULLNAME_2]"}, {"private@example.test", "[EMAIL_1]"}, {"123", "[AMOUNT_1]"}} {
		if text == pair.original {
			if dict[pair.token] == text {
				return pair.token, map[string]string{}, nil
			}
			return pair.token, map[string]string{pair.token: text}, nil
		}
	}
	return diagnosticNumericRewriteAnalyzer{}.Analyze(ctx, text, dict)
}

func newWikiEnumRewriteTurn(t *testing.T) *pii.Turn {
	t.Helper()
	service, err := pii.NewService(wikiEnumRewriteAnalyzer{}, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func TestProtectedWikiCatalogEnumSurvivesAllBoundaries(t *testing.T) {
	for _, tool := range []string{"wiki_get_category_index", "wiki_query_category_index"} {
		for _, enum := range []string{"raw", "artifact"} {
			t.Run(tool+"/"+enum, func(t *testing.T) {
				turn := newWikiEnumRewriteTurn(t)
				ctx := pii.WithTurn(context.Background(), turn)
				call := ToolCall{ID: "proposal", Name: tool, Arguments: `{"category_id":"category","type":"` + enum + `"}`}
				if tool == "wiki_query_category_index" {
					call.Arguments = `{"category_id":"category","type":"` + enum + `","query":"question"}`
				}
				calls, err := prepareToolDispatch(ctx, turn, []ToolCall{call})
				if err != nil || len(calls) != 1 || !strings.Contains(calls[0].Arguments, `"type":"`+enum+`"`) {
					t.Fatalf("dispatch changed enum: %v, %v", calls, err)
				}
				msg, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: []ToolCall{call}})
				if err != nil || !strings.Contains(msg.ToolCalls[0].Arguments, `"type":"`+enum+`"`) {
					t.Fatalf("history changed enum: %v", err)
				}
				event, err := ProtectEvent(ctx, turn, Event{Type: EventAgentToolStart, Payload: map[string]any{"tool_name": tool, "args": parsedArgsOrEmpty(call.Arguments)}})
				if err != nil || event.Payload["args"].(map[string]any)["type"] != enum {
					t.Fatalf("display changed enum: %v", err)
				}
				if len(turn.Dictionary()) != 0 {
					t.Fatal("protocol enum entered privacy dictionary")
				}
			})
		}
	}
}

func TestProtectedWikiCatalogEnumRejectsInvalidWithoutBypass(t *testing.T) {
	for _, tool := range []string{"wiki_get_category_index", "wiki_query_category_index"} {
		for _, value := range []string{`"private@example.test"`, `"[FULLNAME_1]"`, `"RAW"`, `"all"`, `null`, `123`, `{}`} {
			turn := newWikiEnumRewriteTurn(t)
			ctx := pii.WithTurn(context.Background(), turn)
			call := ToolCall{ID: "proposal", Name: tool, Arguments: `{"category_id":"category","type":` + value + `}`}
			if calls, err := prepareToolDispatch(ctx, turn, []ToolCall{call}); !errors.Is(err, ErrPrivacyBoundary) || len(calls) != 0 {
				t.Fatalf("invalid type accepted: %s %s", tool, value)
			}
			if _, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: []ToolCall{call}}); err == nil {
				t.Fatalf("invalid history type accepted: %s %s", tool, value)
			}
			if _, err := ProtectEvent(ctx, turn, Event{Type: EventAgentToolStart, Payload: map[string]any{"tool_name": tool, "args": parsedArgsOrEmpty(call.Arguments)}}); !errors.Is(err, pii.ErrUnsupportedJSON) {
				t.Fatalf("invalid display type accepted: %s %s", tool, value)
			}
		}
	}
	turn := newWikiEnumRewriteTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	calls, err := prepareToolDispatch(ctx, turn, []ToolCall{{Name: "wiki_read_source", Arguments: `{"type":"raw"}`}})
	if err != nil || calls[0].Arguments != `{"type":"raw"}` {
		t.Fatalf("default-none unrelated field was rewritten: %v %v", calls, err)
	}
	if _, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, WikiTools("retrieval"), AssistantMessage{ToolCalls: []ToolCall{{ID: "read", Name: "wiki_read_source", Arguments: `{"type":"raw"}`}}}); err == nil {
		t.Fatal("unrelated field accepted by offered tool schema")
	}
}

func TestProtectedWikiQueryLongProbabilityCompletesForegroundTurn(t *testing.T) {
	turn := newWikiEnumRewriteTurn(t)
	provider := newFakeProvider([]providerHandler{
		respondUsageCost("", 1, 1, 0.1, delegateCall("delegate", "lookup", "search wiki", "researcher", "", false)),
		respond("done"),
	}, []providerHandler{
		respondUsageCost("", 1, 1, 0.01, ToolCall{ID: "get", Name: "wiki_get_category_index", Arguments: `{"category_id":"cat","type":"raw","all":true}`}),
		respondUsageCost("", 1, 1, 0.01, ToolCall{ID: "query", Name: "wiki_query_category_index", Arguments: `{"category_id":"cat","type":"raw","query":"question"}`}),
		respond("child done"),
	})
	domain := ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, action string, args, output any) error {
		var result any
		switch action {
		case "list_categories":
			result = wiki.Categories{Categories: []wiki.Category{{ID: "cat", Name: "Category"}}, Revision: 1}
		case "get_category_index":
			a := args.(map[string]any)
			if a["type"] != "raw" {
				return &wiki.DomainError{Code: "validation_error", Message: "invalid type"}
			}
			result = wiki.Index{Entries: []wiki.Entry{{ID: "entry", Type: "raw", TargetID: "file", Path: "raw/source.md", Description: "private@example.test"}}, TotalCount: 1, ReturnedCount: 1, Revision: 123456, IsComplete: true}
		default:
			return errors.New("unexpected domain action")
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return err
		}
		return json.Unmarshal(encoded, output)
	})
	score := 0.987654321
	classifier := &wiki.Classifier{Provider: costDecisionsProvider(func(_ context.Context, _ decisions.Request) (decisions.Response, error) {
		return decisions.Response{Model: decisions.Model, Answers: map[string]decisions.Answer{"entry": {Type: "noul", Noul: &score}}}, nil
	})}
	perms := PermissionSet{"read": true}
	rt := newTestRuntime(&fakeResolver{team: testTeam(perms, member("researcher", perms)), defaults: map[string]string{RoleOrchestrator: "root", RoleSubagent: "child"}}, provider)
	rt.SetWiki(&wiki.Service{Domain: domain, Classifier: classifier, QueryThreshold: 0.5})
	req := testRequest("cht_1", testUser("lookup"))
	req.CompletionID = "cmpl_1"
	req.Anonymize = true
	req.PrivacyTurn = turn
	req.Claim = &completions.Claim{Token: "claim_1", Fence: 1}
	buffer := &EventBuffer{}
	result, err := rt.ExecuteTurn(context.Background(), req, buffer)
	if err != nil || result.Status != StatusSucceeded {
		t.Fatalf("protected query failed: status=%s err=%v", result.Status, err)
	}
	tools := eventsOfType(buffer.Events(), EventAgentToolComplete)
	if len(tools) != 2 {
		t.Fatalf("completed tools=%d", len(tools))
	}
	for _, ev := range tools {
		if ev.Payload["is_error"] == true {
			t.Fatal("wiki tool rejected a valid enum")
		}
	}
	output, _ := tools[1].Payload["result"].(string)
	if !strings.Contains(output, "private@example.test") || strings.Contains(output, "[EMAIL_1]") || !strings.Contains(output, `"score":0.987654321`) {
		t.Fatalf("query projection lacks safe typed metadata")
	}
	found := false
	for _, call := range provider.ChildCalls() {
		for _, msg := range call.messages {
			if strings.Contains(msg.Content, "[EMAIL_1]") {
				t.Fatal("cleartext description was unexpectedly rewritten")
			}
			if strings.Contains(msg.Content, `"score":0.987654321`) && strings.Contains(msg.Content, "private@example.test") {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("score metadata not preserved in provider history")
	}
}

func TestProtectedWikiQueryProjectionRejectsMalformedTrustedMetadata(t *testing.T) {
	fixture := `{"entries":[{"canonical_path":"private@example.test","description":"123","entry_id":"entry","score":0.987654321,"target_id":"file","type":"raw"}],"score_type":"probability_of_relevance","total_candidates":1,"evaluated_count":1,"is_complete":true,"errors":["private@example.test"],"catalog_revision":123456,"policy":{"threshold":0.5,"ranking":"score_desc_entry_id_asc","maximum_results":null,"get_available":true}}`
	turn := newWikiEnumRewriteTurn(t)
	ctx := pii.WithTurn(context.Background(), turn)
	value, err := decodeJSONValue(fixture)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := protectWikiQueryResult(ctx, turn, value)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(projected)
	if err != nil || strings.Contains(string(raw), "private@example.test") || !strings.Contains(string(raw), `"description":"[AMOUNT_1]"`) || !strings.Contains(string(raw), `"catalog_revision":123456`) || !strings.Contains(string(raw), `"score":0.987654321`) {
		t.Fatal("text protection or metadata lost")
	}
	for _, tc := range []struct{ name, from, to string }{
		{"negative score", `0.987654321`, `-0.1`},
		{"over one score", `0.987654321`, `1.1`},
		{"noncanonical score", `0.987654321`, `1.0000000000000000001`},
		{"numeric string", `0.987654321`, `"0.9"`},
		{"bad count", `"total_candidates":1`, `"total_candidates":0`},
		{"noncanonical count", `"total_candidates":1`, `"total_candidates":1.0`},
		{"overflow revision", `123456`, `9007199254740992`},
		{"negative revision", `123456`, `-1`},
		{"invalid threshold", `"threshold":0.5`, `"threshold":2`},
		{"fake policy numeric", `"maximum_results":null`, `"maximum_results":123456789`},
		{"malformed policy flag", `"get_available":true`, `"get_available":"raw"`},
		{"invalid ranking", `"score_desc_entry_id_asc"`, `"private@example.test"`},
		{"unknown field", `"description":"123"`, `"financial_number":123456789`},
		{"numeric description", `"description":"123"`, `"description":123456789`},
		{"invalid type", `"type":"raw"`, `"type":"[FULLNAME_1]"`},
		{"malformed errors", `["private@example.test"]`, `[123456789]`},
		{"missing score", `"score":0.987654321,`, ``},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, err := decodeJSONValue(strings.Replace(fixture, tc.from, tc.to, 1))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = protectWikiQueryResult(ctx, turn, v); !errors.Is(err, pii.ErrUnsupportedJSON) {
				t.Fatalf("invalid trusted metadata accepted: %v", err)
			}
		})
	}
}

func TestProtectedWikiQueryPreparedFlagCannotBeForgedFromJSON(t *testing.T) {
	turn := newWikiEnumRewriteTurn(t)
	var msg Message
	if err := json.Unmarshal([]byte(`{"Role":"tool","Content":"private@example.test","PIIPreparedToolResult":true}`), &msg); err != nil {
		t.Fatal(err)
	}
	if msg.PIIPreparedToolResult {
		t.Fatal("client supplied prepared provenance was accepted")
	}
	projected, err := ProtectMessage(pii.WithTurn(context.Background(), turn), turn, msg)
	if err != nil || projected.Content != "private@example.test" {
		t.Fatalf("default-none tool content unexpectedly rewritten: %v", err)
	}
}

func TestWikiQueryPrivacyDiagnosticExcludesRawErrorAndArguments(t *testing.T) {
	logs := captureAssistantDiagnosticLog(t)
	turn := newWikiEnumRewriteTurn(t)
	logWikiToolPrivacyFailure(pii.WithTurn(context.Background(), turn), turn, "wiki_query_category_index", "projection", errors.Join(pii.ErrUnsupportedJSON, errors.New("private@example.test")), 0)
	logWikiToolPrivacyFailure(context.Background(), nil, "unrecognized-secret-tool", "private@example.test", pii.ErrUnsupportedJSON, 0)
	output := logs.String()
	if !strings.Contains(output, "stage=wiki_tool boundary=projection reason=unsupported_json") || !strings.Contains(output, "tool_name=wiki_query_category_index") || !strings.Contains(output, "boundary=unknown") || !strings.Contains(output, "tool_name=unavailable") || strings.Contains(output, "private@example.test") || strings.Contains(output, "unrecognized-secret-tool") {
		t.Fatalf("unsafe diagnostic: %s", output)
	}
}

func TestProtectedDelegationCorrelationHistorySurvivesAnalyzerRewrite(t *testing.T) {
	turn := newProtocolTurn(t, clientCorrelationAnalyzer{}, trustProjectA)
	ctx := pii.WithTurn(context.Background(), turn)
	parentID := "call_1234567890123456"
	provider := newFakeProvider([]providerHandler{
		respondUsageCost("", 1, 1, 0.1, delegateCall(parentID, "lookup", "search wiki", "researcher", "", false)),
		respond("done"),
	}, []providerHandler{respond("child result")})
	perms := PermissionSet{"read": true}
	rt := newTestRuntime(&fakeResolver{team: testTeam(perms, member("researcher", perms)), defaults: map[string]string{RoleOrchestrator: "root", RoleSubagent: "child"}}, provider)
	req := testRequest("cht_1", testUser("lookup"))
	req.ProjectID = trustProjectA
	req.CompletionID = "cmpl_1"
	req.Anonymize = true
	req.PrivacyTurn = turn
	buffer := &EventBuffer{}
	result, err := rt.ExecuteTurn(ctx, req, buffer)
	if err != nil || result.Status != StatusSucceeded {
		t.Fatalf("protected delegation failed: status=%s err=%v", result.Status, err)
	}
	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatalf("parent calls=%d", len(calls))
	}
	var assistantID, resultID string
	for _, msg := range calls[1].messages {
		for _, tool := range msg.ToolCalls {
			if tool.Name == "delegate_task" {
				assistantID = tool.ID
			}
		}
		if msg.Role == "tool" {
			resultID = msg.ToolCallID
		}
	}
	if assistantID == parentID || assistantID != resultID {
		t.Fatal("delegation tool correlation lost")
	}
	if _, err := validateOpaqueCorrelationToken(assistantID); err != nil {
		t.Fatal(err)
	}
}

func TestProtectedDelegationCorrelationOnlyOfferedServerAndScopedProvenance(t *testing.T) {
	turn := newProtocolTurn(t, clientCorrelationAnalyzer{}, trustProjectA)
	ctx := pii.WithTurn(context.Background(), turn)
	tool := DelegateTaskTool([]string{"researcher"}, "researcher")
	raw := ToolCall{ID: "call_1234567890123456", Name: "delegate_task", Arguments: `{"description":"lookup","prompt":"alice@example.test","subagent_type":"researcher"}`}
	response, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{raw}})
	if err != nil {
		t.Fatal(err)
	}
	call := response.ToolCalls[0]
	if call.ID == raw.ID || call.approvedMark != nil || !call.clientCorrelation.valid(turn, call.ID) || call.Arguments != raw.Arguments {
		t.Fatal("incorrect delegate provenance")
	}
	result := approvedToolResultMessage(call, "alice@example.test")
	protected, err := ProtectMessage(ctx, turn, result)
	if err != nil || protected.Content != "alice@example.test" {
		t.Fatalf("default-none delegation result or invalid correlation: %v", err)
	}
	assistant, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: []ToolCall{call}})
	if err != nil || assistant.ToolCalls[0].Arguments != raw.Arguments {
		t.Fatalf("delegate args unexpectedly rewritten: %v", err)
	}
	for _, offered := range [][]Tool{nil, {{Name: "delegate_task", Kind: ToolKindClient}}, {{Name: "other", Kind: ToolKindServer}}} {
		response, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, offered, AssistantMessage{ToolCalls: []ToolCall{raw}})
		if err != nil || response.ToolCalls[0].Arguments != raw.Arguments || response.ToolCalls[0].approvedMark != nil {
			t.Fatal("unoffered delegate trusted")
		}
	}
	for _, bad := range []string{"", " ", "private@example.test", "call_ invalid", "call_/secret", strings.Repeat("a", 129)} {
		invalid := raw
		invalid.ID = bad
		if _, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{invalid}}); err == nil {
			t.Fatal("invalid provider ID accepted")
		}
	}
	foreign := newProtocolTurnForTurn(t, clientCorrelationAnalyzer{}, trustProjectA, "cmpl_2")
	if _, err := ProtectMessage(pii.WithTurn(context.Background(), foreign), foreign, result); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("foreign delegation provenance accepted")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var restored Message
	if err = json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if _, err = ProtectMessage(ctx, turn, restored); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("forged restored delegation provenance accepted")
	}
	sibling := raw
	sibling.ID = "call_9876543210987654"
	response, _, err = validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{raw, sibling}})
	if err != nil || len(response.ToolCalls) != 2 || response.ToolCalls[0].ID == response.ToolCalls[1].ID {
		t.Fatal("sibling correlations collided")
	}
	for _, call := range response.ToolCalls {
		if result := approvedToolResultMessage(call, "safe"); result.ToolCallID != call.ID || result.clientCorrelation != call.clientCorrelation {
			t.Fatal("sibling result correlation mismatch")
		}
	}
	mismatched := approvedToolResultMessage(response.ToolCalls[0], "safe")
	mismatched.ToolCallID = response.ToolCalls[1].ID
	if _, err = ProtectMessage(ctx, turn, mismatched); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("mismatched sibling provenance accepted")
	}
	if _, _, err = validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{raw, raw}}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("duplicate provider call ID accepted")
	}
}

func TestProtectedWikiCatalogQueryDirectExecution(t *testing.T) {
	turn := newWikiEnumRewriteTurn(t)
	ctx, cancel := context.WithCancel(pii.WithTurn(context.Background(), turn))
	defer cancel()
	domain := ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, action string, args, output any) error {
		var result any
		switch action {
		case "list_categories":
			result = wiki.Categories{Categories: []wiki.Category{{ID: "cat", Name: "Category"}}, Revision: 1}
		case "get_category_index":
			a := args.(map[string]any)
			if a["type"] != "artifact" {
				return &wiki.DomainError{Code: "validation_error", Message: "invalid type"}
			}
			result = wiki.Index{Entries: []wiki.Entry{{ID: "entry", Type: "artifact", TargetID: "artifact", Path: "artifacts/source.md", Description: "private@example.test"}}, TotalCount: 1, ReturnedCount: 1, Revision: 123456, IsComplete: true}
		default:
			return errors.New("unexpected domain action")
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return err
		}
		return json.Unmarshal(encoded, output)
	})
	score := 0.987654321
	classifier := &wiki.Classifier{Provider: costDecisionsProvider(func(_ context.Context, _ decisions.Request) (decisions.Response, error) {
		return decisions.Response{Model: decisions.Model, Answers: map[string]decisions.Answer{"entry": {Type: "noul", Noul: &score}}}, nil
	})}
	rt := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{}), defaults: map[string]string{RoleOrchestrator: "model"}}, newFakeProvider(nil, nil))
	rt.SetWiki(&wiki.Service{Domain: domain, Classifier: classifier, QueryThreshold: 0.5})
	lifecycle := newTurnLifecycle(ctx, &EventBuffer{}, &Completion{ID: "cmpl_1"})
	state := &turnState{rt: rt, ctx: ctx, req: CompletionRequest{ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", CompletionID: "cmpl_1", PrivacyTurn: turn, Claim: &completions.Claim{TurnID: "cmpl_1", ProjectID: "prj_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}}, turnID: "cmpl_1", lifecycle: lifecycle, cancel: cancel}
	for _, call := range []ToolCall{{Name: "wiki_get_category_index", Arguments: `{"category_id":"cat","all":true,"type":"artifact"}`}, {Name: "wiki_query_category_index", Arguments: `{"category_id":"cat","query":"question","type":"artifact"}`}} {
		outbound, err := prepareToolDispatch(ctx, turn, []ToolCall{call})
		if err != nil || len(outbound) != 1 {
			t.Fatalf("dispatch failed: %v", err)
		}
		output, failed := rt.executeWikiTool(ctx, state, outbound[0])
		if failed || ctx.Err() != nil || !strings.Contains(output, "private@example.test") || strings.Contains(output, "[EMAIL_1]") {
			t.Fatalf("protected direct tool failed: %s", call.Name)
		}
		if call.Name == "wiki_query_category_index" && !strings.Contains(output, `"score":0.987654321`) {
			t.Fatal("direct score lost")
		}
	}
}
