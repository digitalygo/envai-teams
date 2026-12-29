package orchestrator

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const pagingSchemaPattern = `^(?:(?:0|[1-9][0-9]{0,12})|\[AMOUNT_[1-9][0-9]{0,8}\])$`

func testLexicalPagingTool() Tool {
	field := func() map[string]any {
		return map[string]any{"anyOf": []any{map[string]any{"type": "integer"}, map[string]any{"type": "string", "pattern": pagingSchemaPattern}}}
	}
	return Tool{Name: "list_contracts", Kind: ToolKindClient, Parameters: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"limit": field(), "offset": field(), "code": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"}, "status": map[string]any{"type": "string"}, "counterparty_id": map[string]any{"type": "string"}, "contract_type_id": map[string]any{"type": "string"}, "include_archived": map[string]any{"type": "boolean"}}}}
}
func TestListContractsProtectedPagingPreservesExactMeaning(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	ctx := pii.WithTurn(context.Background(), turn)
	tool := testLexicalPagingTool()
	message, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: tool.Name, Arguments: `{"limit":17,"title":"Din Din"}`}}})
	if err != nil {
		t.Fatal(err)
	}
	outbound, err := prepareToolDispatch(ctx, turn, message.ToolCalls)
	if err != nil || len(outbound) != 1 {
		t.Fatalf("protected exact paging dispatch failed: %v", err)
	}
	var args map[string]any
	if err = json.Unmarshal([]byte(outbound[0].Arguments), &args); err != nil {
		t.Fatal(err)
	}
	token, ok := args["limit"].(string)
	if !ok || turn.Dictionary()[token] != "17" || !strings.HasPrefix(token, "[AMOUNT_") || args["title"] != "[ORG_1]" {
		t.Fatal("numeric meaning or PII protection lost")
	}
	history, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: message.ToolCalls})
	if err != nil || history.ToolCalls[0].Arguments != outbound[0].Arguments {
		t.Fatal("history diverges from protected dispatch", err)
	}
}

func TestListContractsPagingRejectsUnprovedOrMalformedValues(t *testing.T) {
	for _, test := range []struct {
		name, args string
		mutate     func(*Tool)
		foreign    bool
	}{
		{name: "old schema", args: `{"limit":17}`, mutate: func(tool *Tool) {
			tool.Parameters["properties"].(map[string]any)["limit"] = map[string]any{"type": "integer"}
		}},
		{name: "wrong token pattern", args: `{"limit":17}`, mutate: func(tool *Tool) {
			field := tool.Parameters["properties"].(map[string]any)["limit"].(map[string]any)
			field["anyOf"].([]any)[1].(map[string]any)["pattern"] = ".*"
		}},
		{name: "foreign scope", args: `{"limit":17}`, foreign: true},
		{name: "unexpected field", args: `{"limit":17,"title":17}`},
		{name: "out of range", args: `{"limit":51}`},
		{name: "negative", args: `{"offset":-1}`},
		{name: "too large", args: `{"offset":1000000}`},
		{name: "decimal", args: `{"limit":17.0}`},
		{name: "exponent", args: `{"limit":1e1}`},
		{name: "leading zero", args: `{"limit":"017"}`},
		{name: "boolean", args: `{"limit":true}`},
		{name: "orphan", args: `{"limit":"[AMOUNT_999]"}`},
		{name: "wrong category", args: `{"limit":"[ORG_1]"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			turn := newTrustTurn(t, trustProjectA)
			ctx := pii.WithTurn(context.Background(), turn)
			tool := testLexicalPagingTool()
			if test.mutate != nil {
				test.mutate(&tool)
			}
			proposal, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: tool.Name, Arguments: test.args}}})
			if err != nil {
				t.Fatal(err)
			}
			if test.foreign {
				turn = newTrustTurn(t, trustProjectB)
				ctx = pii.WithTurn(context.Background(), turn)
			}
			if outbound, err := prepareToolDispatch(ctx, turn, proposal.ToolCalls); outbound != nil || !errors.Is(err, ErrPrivacyBoundary) {
				t.Fatalf("unproved value escaped: %v", err)
			}
		})
	}
}

type pagingFixtureKey struct{ private ed25519.PrivateKey }

func (key pagingFixtureKey) ActiveSigningKey(context.Context) (string, ed25519.PrivateKey, error) {
	return "fixture", key.private, nil
}

type pagingFixtureSigner struct {
	real     clienttools.RequestSigner
	payloads []string
}

func (s *pagingFixtureSigner) Sign(ctx context.Context, payload []byte) (string, string, error) {
	s.payloads = append(s.payloads, string(payload))
	return s.real.Sign(ctx, payload)
}

func TestListContractsPagingRealSignedToolLoop(t *testing.T) {
	testProtectedPagingSignedLoop(t, testLexicalPagingTool(), "limit", "title")
}

func TestListCompanyDocumentsPagingRealSignedToolLoop(t *testing.T) {
	testProtectedPagingSignedLoop(t, testLexicalDocumentsTool(), "offset", "query")
}

func testProtectedPagingSignedLoop(t *testing.T, tool Tool, field, search string) {
	t.Helper()
	turn := newTrustTurn(t, trustProjectA)
	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: tool.Name}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, clientToolCall("call_fixture", tool.Name, `{"`+field+`":17,"`+search+`":"Din Din"}`)),
		respond("Verified result"),
	}, nil)
	rt := newTestRuntime(&fakeResolver{team: team}, provider)
	if err := rt.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	def := clientToolDef(tool.Name, time.Second)
	schema, err := json.Marshal(tool.Parameters)
	if err != nil {
		t.Fatal(err)
	}
	def.Parameters = schema
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{def}})
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer := &pagingFixtureSigner{real: clienttools.NewSigner(pagingFixtureKey{private: privateKey})}
	broker := clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")
	req := testRequest("cht_1", testUser("Find synthetic contracts"))
	req.ProjectID = trustProjectA
	req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = "cmpl_1", true, turn, broker
	var events EventBuffer
	type completed struct {
		result Completion
		err    error
	}
	done := make(chan completed, 1)
	go func() {
		result, err := rt.ExecuteTurn(context.Background(), req, &events)
		done <- completed{result, err}
	}()
	event := waitForEvent(t, &events, EventAgentToolRequest)
	args := event.Payload["args"].(map[string]any)
	token, ok := args[field].(string)
	if !ok || turn.Dictionary()[token] != "17" || args[search] != "[ORG_1]" {
		t.Fatal("signed request escaped privacy")
	}
	if len(signer.payloads) != 2 {
		t.Fatal("missing dual signature preimages")
	}
	signature, ok := event.Payload["signature"].(map[string]any)
	if !ok {
		t.Fatal("missing signature")
	}
	scoped, ok := signature["scoped"].(map[string]any)
	if !ok {
		t.Fatal("missing scope signature")
	}
	for i, proof := range []map[string]any{signature, scoped} {
		payload := signer.payloads[i]
		if !strings.Contains(payload, token) || strings.Contains(payload, `"`+field+`":17`) || strings.Contains(payload, "Din Din") {
			t.Fatal("signed payload mismatch")
		}
		raw, err := base64.RawURLEncoding.DecodeString(proof["sig"].(string))
		if err != nil || !ed25519.Verify(publicKey, []byte(payload), raw) {
			t.Fatal("Ed25519 signature was not valid")
		}
		if ed25519.Verify(publicKey, []byte(strings.Replace(payload, token, "17", 1)), raw) {
			t.Fatal("numeric substitution accepted")
		}
	}

	if err := broker.Resolve(event.Payload["call_id"].(string), `{"status":"found","name":"Din Din"}`, false); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-done:
		if result.err != nil || result.result.Status != StatusSucceeded {
			t.Fatalf("turn failed: %v", result.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not terminate")
	}
	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatal("unexpected inference count")
	}
	found := false
	for _, m := range calls[1].messages {
		for _, call := range m.ToolCalls {
			if call.Name == tool.Name {
				found = true
				if !strings.Contains(call.Arguments, token) || strings.Contains(call.Arguments, `"`+field+`":17`) || strings.Contains(call.Arguments, "Din Din") {
					t.Fatal("unsafe history")
				}
			}
		}
		if m.Role == "tool" && strings.Contains(m.Content, "Din Din") {
			t.Fatal("unprotected result")
		}
	}
	if !found {
		t.Fatal("missing tool history")
	}
}

type pagingAnalyzerFunc func(context.Context, string, map[string]string) (string, map[string]string, error)

func (f pagingAnalyzerFunc) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	return f(ctx, text, dictionary)
}

func TestListContractsPagingExactTokenAndRewriteNegatives(t *testing.T) {
	ctx := context.Background()
	turn := newTrustTurn(t, trustProjectA)
	token, err := turn.Text(ctx, "42")
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{json.Number("42"), "42", token} {
		got, _, err := protectVerifiedPagingValue(ctx, turn, "offset", value)
		if err != nil || got != token {
			t.Fatalf("exact lexical token failed: %v", err)
		}
	}
	zero, _, err := protectVerifiedPagingValue(ctx, turn, "offset", json.Number("0"))
	if err != nil || turn.Dictionary()[zero.(string)] != "0" {
		t.Fatal("zero offset lost", err)
	}
	if _, _, err := protectVerifiedPagingValue(ctx, turn, "limit", zero); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("out-of-range token accepted")
	}
	for _, test := range []struct {
		name, output string
		delta        map[string]string
	}{
		{name: "wrong_category", output: "[AGE_1]", delta: map[string]string{"[AGE_1]": "17"}},
		{name: "unmapped_rewrite", output: "18"},
		{name: "mismatched_mapping", output: "[AMOUNT_1]", delta: map[string]string{"[AMOUNT_1]": "18"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
				if text == "17" {
					return test.output, test.delta, nil
				}
				return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
			})
			turn := newProtocolTurn(t, analyzer, trustProjectA)
			if got, _, err := protectVerifiedPagingValue(ctx, turn, "limit", json.Number("17")); err == nil || got != nil {
				t.Fatal("unsafe rewrite accepted")
			}
		})
	}
	identity := pagingAnalyzerFunc(func(_ context.Context, text string, _ map[string]string) (string, map[string]string, error) {
		return text, nil, nil
	})
	clear := newProtocolTurn(t, identity, trustProjectA)
	if got, _, err := protectVerifiedPagingValue(ctx, clear, "offset", json.Number("999999")); err != nil || got != json.Number("999999") {
		t.Fatal("unchanged bounded value rejected", err)
	}
	if _, _, err := protectVerifiedPagingValue(ctx, clear, "other", json.Number("1")); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("unknown control accepted")
	}
}

func TestListContractsPagingSchemaAndKeyCollisionsFailClosed(t *testing.T) {
	tool := testLexicalPagingTool()
	if offeredProtectedPaging(tool.Name, []Tool{tool, tool}) {
		t.Fatal("duplicate tool accepted")
	}
	for _, mutate := range []func(*Tool){
		func(t *Tool) { delete(t.Parameters, "properties") },
		func(t *Tool) { t.Parameters["properties"].(map[string]any)["code"] = map[string]any{"type": "integer"} },
		func(t *Tool) {
			t.Parameters["properties"].(map[string]any)["limit"] = map[string]any{"anyOf": []any{map[string]any{"type": "integer"}}}
		},
		func(t *Tool) { t.Kind = ToolKindServer },
	} {
		bad := testLexicalPagingTool()
		mutate(&bad)
		if hasProtectedPagingSchema(bad) {
			t.Fatal("malformed schema accepted")
		}
	}
	for _, key := range []string{"renamed", "limit"} {
		analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
			if key == "renamed" && text == "renamed" {
				return "limit", nil, nil
			}
			if key == "limit" && text == "limit" {
				return "renamed", nil, nil
			}
			return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
		})
		turn := newProtocolTurn(t, analyzer, trustProjectA)
		args, _ := json.Marshal(map[string]any{key: 17})
		ctx := pii.WithTurn(context.Background(), turn)
		response, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: tool.Name, Arguments: string(args)}}})
		if err != nil {
			t.Fatal(err)
		}
		if result, err := prepareToolDispatch(ctx, turn, response.ToolCalls); result != nil || !errors.Is(err, ErrPrivacyBoundary) {
			t.Fatal("rewritten key bypassed policy")
		}
	}
}

func testLexicalDocumentsTool() Tool {
	tool := testLexicalPagingTool()
	tool.Name = "list_company_documents"
	paging := tool.Parameters["properties"].(map[string]any)
	tool.Parameters["properties"] = map[string]any{"limit": paging["limit"], "offset": paging["offset"], "query": map[string]any{"type": "string"}, "counterparty_id": map[string]any{"type": "string"}, "internal": map[string]any{"type": "boolean"}}
	return tool
}
func TestListCompanyDocumentsProtectedPagingPreservesExactMeaning(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	ctx := pii.WithTurn(context.Background(), turn)
	tool := testLexicalDocumentsTool()
	proposal, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: tool.Name, Arguments: `{"internal":false,"offset":17}`}}})
	if err != nil {
		t.Fatal(err)
	}
	outbound, err := prepareToolDispatch(ctx, turn, proposal.ToolCalls)
	if err != nil || len(outbound) != 1 {
		t.Fatalf("protected exact paging dispatch failed: %v", err)
	}
	var args map[string]any
	if err = json.Unmarshal([]byte(outbound[0].Arguments), &args); err != nil {
		t.Fatal(err)
	}
	token, ok := args["offset"].(string)
	if !ok || turn.Dictionary()[token] != "17" || args["internal"] != false {
		t.Fatal("numeric meaning or explicit internal filter lost")
	}
	history, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: proposal.ToolCalls})
	if err != nil || history.ToolCalls[0].Arguments != outbound[0].Arguments {
		t.Fatal("history diverges from protected dispatch", err)
	}
}

func TestListCompanyDocumentsPagingRejectsUnprovedSchemasAndValues(t *testing.T) {
	for _, test := range []struct {
		name, args string
		mutate     func(*Tool)
		foreign    bool
	}{
		{name: "old schema", args: `{"offset":17}`, mutate: func(tool *Tool) {
			tool.Parameters["properties"].(map[string]any)["offset"] = map[string]any{"type": "integer"}
		}},
		{name: "wrong name", args: `{"offset":17}`, mutate: func(tool *Tool) { tool.Name = "untrusted_list" }},
		{name: "wrong property", args: `{"offset":17}`, mutate: func(tool *Tool) {
			tool.Parameters["properties"].(map[string]any)["query"] = map[string]any{"type": "integer"}
		}},
		{name: "foreign scope", args: `{"offset":17}`, foreign: true},
		{name: "unexpected numeric query", args: `{"limit":17,"query":17}`},
		{name: "invalid maximum", args: `{"offset":1000000}`},
		{name: "orphan", args: `{"offset":"[AMOUNT_999]"}`},
		{name: "wrong category", args: `{"offset":"[ORG_1]"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			turn := newTrustTurn(t, trustProjectA)
			ctx := pii.WithTurn(context.Background(), turn)
			tool := testLexicalDocumentsTool()
			if test.mutate != nil {
				test.mutate(&tool)
			}
			proposal, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{{ID: "call_fixture", Name: tool.Name, Arguments: test.args}}})
			if err != nil {
				t.Fatal(err)
			}
			if test.foreign {
				turn = newTrustTurn(t, trustProjectB)
				ctx = pii.WithTurn(context.Background(), turn)
			}
			if outbound, err := prepareToolDispatch(ctx, turn, proposal.ToolCalls); outbound != nil || !errors.Is(err, ErrPrivacyBoundary) {
				t.Fatalf("unproved value escaped: %v", err)
			}
		})
	}
}
