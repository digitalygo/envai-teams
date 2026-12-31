package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type protocolRewritingAnalyzer struct {
	mu    sync.Mutex
	texts []string
}

func (a *protocolRewritingAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	a.mu.Lock()
	a.texts = append(a.texts, text)
	a.mu.Unlock()
	if strings.HasPrefix(text, "call_") || strings.HasPrefix(text, "toolu_") || strings.HasPrefix(text, "ctok_") {
		return "call_rewritten", nil, nil
	}
	if _, ok := approvedBudgetMindTools[text]; ok {
		return "rewritten_tool_name", nil, nil
	}
	return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
}

func (a *protocolRewritingAnalyzer) analyzedTexts() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.texts...)
}

func (a *protocolRewritingAnalyzer) reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.texts = nil
}

func assertNotAnalyzed(t *testing.T, analyzer *protocolRewritingAnalyzer, forbidden ...string) {
	t.Helper()
	for _, text := range analyzer.analyzedTexts() {
		for _, banned := range forbidden {
			if text == banned {
				t.Fatalf("analyzer was called on approved technical part %q", banned)
			}
		}
	}
}

func newProtocolTurn(t *testing.T, analyzer pii.Analyzer, projectID string) *pii.Turn {
	t.Helper()
	return newProtocolTurnForTurn(t, analyzer, projectID, "cmpl_1")
}

func newProtocolTurnForTurn(t *testing.T, analyzer pii.Analyzer, projectID string, turnID string) *pii.Turn {
	t.Helper()
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: projectID, WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: turnID, APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := turn.Text(context.Background(), "Din Din alice@example.test"); err != nil {
		t.Fatal(err)
	}
	if recording, ok := analyzer.(*protocolRewritingAnalyzer); ok {
		recording.reset()
	}
	return turn
}

const protocolCallIDOne = "call_12345678901234567890"
const protocolCallIDTwo = "toolu_01ARZ3NDEKTSV4RRFFQ69G5FAV"

func TestApprovedProposalTechnicalPartsSkipAnalyzer(t *testing.T) {
	analyzer := &protocolRewritingAnalyzer{}
	turn := newProtocolTurn(t, analyzer, trustProjectA)
	if _, err := validateSchemaTextDetailed(context.Background(), turn, protocolCallIDOne); err == nil {
		t.Fatal("legacy schema validation accepted a call id the analyzer rewrites")
	}
	if _, err := validateSchemaTextDetailed(context.Background(), turn, "get_counterparty_info"); err == nil {
		t.Fatal("legacy schema validation accepted a tool name the analyzer rewrites")
	}
	analyzer.reset()

	rawArgs := `{"name":"Din Din","limit":20,"offset":0}`
	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
		Role:    "assistant",
		Content: "Done for Din Din",
		ToolCalls: []ToolCall{{
			ID:        protocolCallIDOne,
			Name:      "get_counterparty_info",
			Arguments: rawArgs,
		}},
	}}}
	ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, trustProjectA)
	offered := []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient, PII: clienttools.PIIPolicy{Input: clienttools.PIIFields{"/name": clienttools.PIIRequired}}}}
	response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, offered)
	if err != nil {
		t.Fatal(err)
	}
	call := response.Message.ToolCalls[0]
	if call.ID == protocolCallIDOne || call.Name != "get_counterparty_info" || !strings.Contains(call.Arguments, "[ORG_1]") {
		t.Fatalf("approved proposal mutated or kept provider id: %+v", call)
	}
	if _, err := validateOpaqueCorrelationToken(call.ID); err != nil {
		t.Fatalf("approved proposal id = %q, want gateway opaque correlation token: %v", call.ID, err)
	}
	if response.Message.Content != "Done for Din Din" {
		t.Fatalf("approved display content = %q, want preserved", response.Message.Content)
	}
	if call.piiBinding == nil || call.piiBinding.projectID != trustProjectA || call.piiBinding.turnID != "cmpl_1" || call.piiBinding.callID != call.ID || call.piiBinding.toolName != "get_counterparty_info" || call.piiBinding.digest != sha256.Sum256([]byte(call.Arguments)) {
		t.Fatalf("missing generic protected provenance %+v", call)
	}
	local, err := call.authorizedClientPIIDispatch(turn)
	if err != nil || !strings.Contains(local.Arguments, `"name":"Din Din"`) || !strings.Contains(local.Arguments, `"limit":20`) {
		t.Fatalf("authorized local projection=%+v err=%v", local, err)
	}

	assertNotAnalyzed(t, analyzer, protocolCallIDOne, call.ID, "get_counterparty_info", rawArgs)
}

func TestApprovedProposalStructuralNegativesFailClosed(t *testing.T) {
	cases := []struct {
		name string
		call ToolCall
		want error
	}{
		{name: "empty id", call: ToolCall{ID: "", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "space in id", call: ToolCall{ID: "call_bad id", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "control in id", call: ToolCall{ID: "call_bad\nid", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "oversize id", call: ToolCall{ID: "call_" + strings.Repeat("a", 508), Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "data uri id", call: ToolCall{ID: "data:text/plain,hello", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "non utf8 id", call: ToolCall{ID: string([]byte{'c', 0xff}), Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrInvalidText},
		{name: "email-like id", call: ToolCall{ID: "alice@example.test", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "sentence-like id", call: ToolCall{ID: "Found Din Din for alice", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "unicode suffix id", call: ToolCall{ID: "call_éééééééé", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "malformed arguments", call: ToolCall{ID: protocolCallIDOne, Name: "get_counterparty_info", Arguments: `{`}, want: pii.ErrUnsupportedJSON},
		{name: "unknown field", call: ToolCall{ID: protocolCallIDOne, Name: "get_counterparty_info", Arguments: `{"name":"Din Din","bogus":1}`}, want: pii.ErrUnsupportedJSON},
		{name: "limit out of range", call: ToolCall{ID: protocolCallIDOne, Name: "get_counterparty_info", Arguments: `{"name":"Din Din","limit":51}`}, want: pii.ErrUnsupportedJSON},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			analyzer := &protocolRewritingAnalyzer{}
			turn := newProtocolTurn(t, analyzer, trustProjectA)
			provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
				Role:      "assistant",
				ToolCalls: []ToolCall{tc.call},
			}}}
			ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, trustProjectA)
			offered := []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient, Parameters: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "limit": map[string]any{"type": "integer", "maximum": 50}}, "additionalProperties": false}}}
			response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, offered)
			if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want privacy boundary wrapping %v", err, tc.want)
			}
			if len(response.Message.ToolCalls) != 0 {
				t.Fatalf("rejected proposal leaked into response: %+v", response.Message)
			}
			assertNotAnalyzed(t, analyzer, tc.call.ID, tc.call.Name, tc.call.Arguments)
		})
	}
}

func TestProtocolIDGrammarsBounded(t *testing.T) {
	for _, id := range []string{"call_12345678", protocolCallIDOne, protocolCallIDTwo, "toolu_" + strings.Repeat("aA1", 21)} {
		if _, err := validateSupportedProviderToolCallID(id); err != nil {
			t.Fatalf("supported provider id %q rejected: %v", id, err)
		}
	}
	for _, id := range []string{"", "call_1", "call_1234567", "alice@example.test", "Found Din Din", "call_1234-5678", "call_éééééééé", "data:text/plain,hello", "toolu_" + strings.Repeat("a", 65), string([]byte{'c', 0xff})} {
		if _, err := validateSupportedProviderToolCallID(id); err == nil {
			t.Fatalf("unsupported provider id %q accepted", id)
		}
	}
	first, err := mintApprovedCorrelationToken()
	if err != nil {
		t.Fatal(err)
	}
	second, err := mintApprovedCorrelationToken()
	if err != nil {
		t.Fatal(err)
	}
	if first == second || first == protocolCallIDOne || second == protocolCallIDTwo {
		t.Fatalf("minted correlation tokens = %q, %q, want distinct opaque tokens", first, second)
	}
	for _, token := range []string{first, second} {
		if _, err := validateOpaqueCorrelationToken(token); err != nil {
			t.Fatalf("minted correlation token %q rejected: %v", token, err)
		}
		if _, err := validateSupportedProviderToolCallID(token); err == nil {
			t.Fatalf("minted correlation token %q accepted as provider id", token)
		}
	}
	for _, token := range []string{"", protocolCallIDOne, "ctok_short", "ctok_" + strings.Repeat("a", 23), string([]byte{'c', 0xff})} {
		if _, err := validateOpaqueCorrelationToken(token); err == nil {
			t.Fatalf("unsupported correlation token %q accepted", token)
		}
	}
}

func TestApprovedProposalDuplicateProviderIDFailsClosed(t *testing.T) {
	analyzer := &protocolRewritingAnalyzer{}
	turn := newProtocolTurn(t, analyzer, trustProjectA)
	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
		Role: "assistant",
		ToolCalls: []ToolCall{
			{ID: protocolCallIDOne, Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`},
			{ID: protocolCallIDOne, Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`},
		},
	}}}
	ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, trustProjectA)
	offered := []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}
	response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, offered)
	if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("duplicate provider id error = %v, want privacy boundary wrapping unsupported json", err)
	}
	if len(response.Message.ToolCalls) != 0 {
		t.Fatalf("duplicate provider id proposal leaked into response: %+v", response.Message)
	}
	assertNotAnalyzed(t, analyzer, protocolCallIDOne, "get_counterparty_info")
}

func TestUnapprovedProposalPreservedAndDispatchStillProtected(t *testing.T) {
	cases := []struct {
		name       string
		trusted    string
		authorized string
		turnProj   string
		offered    []Tool
	}{
		{name: "other trusted project", trusted: trustProjectB, authorized: trustProjectA, turnProj: trustProjectA, offered: []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}},
		{name: "scope mismatch", trusted: trustProjectA, authorized: trustProjectA, turnProj: trustProjectB, offered: []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}},
		{name: "not offered", trusted: trustProjectA, authorized: trustProjectA, turnProj: trustProjectA},
		{name: "offered as server kind", trusted: trustProjectA, authorized: trustProjectA, turnProj: trustProjectA, offered: []Tool{{Name: "get_counterparty_info", Kind: ToolKindServer}}},
		{name: "unconfigured", trusted: trustProjectA, authorized: "", turnProj: trustProjectA, offered: []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			analyzer := &protocolRewritingAnalyzer{}
			turn := newProtocolTurn(t, analyzer, tc.turnProj)
			provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
				Role: "assistant",
				ToolCalls: []ToolCall{{
					ID:        protocolCallIDOne,
					Name:      "get_counterparty_info",
					Arguments: `{"name":"Din Din","limit":20}`,
				}},
			}}}
			ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), tc.trusted, tc.authorized)
			response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, tc.offered)
			if err != nil || len(response.Message.ToolCalls) != 1 {
				t.Fatalf("provider response=%+v err=%v", response.Message, err)
			}
			call := response.Message.ToolCalls[0]
			if call.approvedMark != nil || call.Arguments != provider.response.Message.ToolCalls[0].Arguments {
				t.Fatalf("unapproved provider proposal changed or elevated: %+v", call)
			}
			if call.ID == protocolCallIDOne {
				t.Fatal("provider protocol id leaked")
			}
			if !call.clientCorrelation.valid(turn, call.ID) || call.piiBinding.client != isOfferedClientTool(call.Name, tc.offered) {
				t.Fatal("correlation must not grant raw dispatch to unoffered tools")
			}
			assertNotAnalyzed(t, analyzer, protocolCallIDOne, "Din Din")
			outbound, err := protectExternalToolCall(ctx, turn, call)
			if err != nil || outbound.Arguments != call.Arguments {
				t.Fatalf("undeclared policy should preserve arguments: %+v %v", outbound, err)
			}

		})
	}
}

func TestApprovedToolExchangeProvenanceCoversBothHalves(t *testing.T) {
	analyzer := &protocolRewritingAnalyzer{}
	turn := newProtocolTurn(t, analyzer, trustProjectA)
	rawArgs := `{"name":"Din Din","limit":20,"offset":0}`
	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{
		Role: "assistant",
		ToolCalls: []ToolCall{{
			ID:        protocolCallIDOne,
			Name:      "get_counterparty_info",
			Arguments: rawArgs,
		}},
	}}}
	ctx := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turn), trustProjectA, trustProjectA)
	offered := []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient, PII: clienttools.PIIPolicy{Input: clienttools.PIIFields{"/name": clienttools.PIIRequired}}}}
	response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, offered)
	if err != nil {
		t.Fatal(err)
	}
	call := response.Message.ToolCalls[0]
	if call.ID == "" || call.ID == protocolCallIDOne {
		t.Fatalf("approved call id = %q, want minted opaque token distinct from provider id", call.ID)
	}

	local, err := call.authorizedClientPIIDispatch(turn)
	if err != nil || !strings.Contains(local.Arguments, "Din Din") {
		t.Fatal("authorized local dispatch unavailable")
	}
	tampered := call
	tampered.Arguments = `{"name":"[ORG_1]","limit":21}`
	if _, err := tampered.authorizedClientPIIDispatch(turn); err == nil {
		t.Fatal("tampered protected digest authorized raw dispatch")
	}
	tampered = call
	tampered.ID = protocolCallIDTwo
	if _, err := tampered.authorizedClientPIIDispatch(turn); err == nil {
		t.Fatal("tampered correlation authorized raw dispatch")
	}
	encoded, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "Din Din") || strings.Contains(string(encoded), protocolCallIDOne) {
		t.Fatal("private raw dispatch leaked to serialized history")
	}
	var restored ToolCall
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.piiBinding != nil {
		t.Fatal("serialized input minted runtime provenance")
	}
	restoredLocal, err := restored.authorizedClientPIIDispatch(turn)
	if err != nil || strings.Contains(restoredLocal.Arguments, "Din Din") {
		t.Fatal("restored history acquired raw dispatch")
	}
	otherProject := newProtocolTurn(t, analyzer, trustProjectB)
	if _, err := call.authorizedClientPIIDispatch(otherProject); err == nil {
		t.Fatal("cross-project raw dispatch authorized")
	}
	otherTurn := newProtocolTurnForTurn(t, analyzer, trustProjectA, "cmpl_2")
	if _, err := call.authorizedClientPIIDispatch(otherTurn); err == nil {
		t.Fatal("cross-turn raw dispatch authorized")
	}
	if _, err := call.authorizedClientPIIDispatch(nil); err == nil {
		t.Fatal("unbound raw dispatch authorized")
	}
}

type protocolSigningCapture struct {
	mu       sync.Mutex
	payloads []string
}

func (s *protocolSigningCapture) Sign(_ context.Context, payload []byte) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.payloads = append(s.payloads, string(payload))
	return "signature", "key_1", nil
}

func (s *protocolSigningCapture) joined() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.payloads, "\n")
}

func waitForToolRequestCount(t *testing.T, buf *EventBuffer, count int) Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		seen := 0
		for _, event := range buf.Events() {
			if event.Type != EventAgentToolRequest {
				continue
			}
			seen++
			if seen == count {
				return event
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("tool request event %d never appeared", count)
	return Event{}
}

func TestParentLoopApprovedProtocolIDsMultiLeg(t *testing.T) {
	t.Parallel()

	analyzer := &protocolRewritingAnalyzer{}
	service, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: trustProjectA, WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := turn.Text(context.Background(), "Din Din alice@example.test"); err != nil {
		t.Fatal(err)
	}
	analyzer.reset()

	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "get_counterparty_info"}, {Name: "list_company_counterparties"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	firstArgs := `{"name":"Din Din","limit":20,"offset":0}`
	secondArgs := `{"query":"Din Din","limit":5}`
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, clientToolCall(protocolCallIDOne, "get_counterparty_info", firstArgs)),
		respondUsage("", 10, 20, clientToolCall(protocolCallIDTwo, "list_company_counterparties", secondArgs)),
		respondUsage("Done for Din Din", 10, 20),
	}, nil)
	runtime := newTestRuntime(resolver, provider)
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	firstDef, secondDef := clientToolDef("get_counterparty_info", time.Hour), clientToolDef("list_company_counterparties", time.Hour)
	firstDef.PII = clienttools.PIIPolicy{Input: clienttools.PIIFields{"/name": clienttools.PIIRequired}, Output: clienttools.PIIFields{"/found": clienttools.PIIRequired}}
	secondDef.PII = clienttools.PIIPolicy{Input: clienttools.PIIFields{"/query": clienttools.PIIRequired}, Output: clienttools.PIIFields{"/found": clienttools.PIIRequired}}
	runtime.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{firstDef, secondDef}})
	signer := &protocolSigningCapture{}
	broker := clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")

	var persisted []Message
	request := testRequest("cht_1", testUser("hello"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.ClientTools = broker
	request.HistoryAppend = func(msgs []Message) {
		persisted = append(persisted, cloneMessages(msgs)...)
	}
	buf := &EventBuffer{}
	done := make(chan struct{})
	var completion Completion
	var runErr error
	go func() {
		defer close(done)
		completion, runErr = runtime.ExecuteTurn(context.Background(), request, buf)
	}()

	firstEvent := waitForToolRequestCount(t, buf, 1)
	firstBrokerID, _ := firstEvent.Payload["call_id"].(string)
	if err := broker.Resolve(firstBrokerID, `{"found":"Din Din"}`, false); err != nil {
		t.Fatalf("first Resolve() error = %v", err)
	}
	secondEvent := waitForToolRequestCount(t, buf, 2)
	secondBrokerID, _ := secondEvent.Payload["call_id"].(string)
	if firstBrokerID == "" || secondBrokerID == "" || firstBrokerID == secondBrokerID {
		t.Fatalf("broker call ids = %q, %q, want distinct broker-generated ids", firstBrokerID, secondBrokerID)
	}
	if err := broker.Resolve(secondBrokerID, `{"found":"Din Din again"}`, false); err != nil {
		t.Fatalf("second Resolve() error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn never completed after second Resolve")
	}
	if runErr != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, runErr)
	}

	joined := signer.joined()
	if !strings.Contains(joined, `"name":"Din Din"`) || !strings.Contains(joined, `"query":"Din Din"`) {
		t.Fatalf("signed payloads = %q, want both raw approved proposals preserved", joined)
	}
	if strings.Contains(joined, protocolCallIDOne) || strings.Contains(joined, protocolCallIDTwo) {
		t.Fatalf("signed payloads leaked provider protocol ids: %q", joined)
	}
	assertNotAnalyzed(t, analyzer, protocolCallIDOne, protocolCallIDTwo, "get_counterparty_info", "list_company_counterparties", firstArgs, secondArgs)

	calls := provider.ParentCalls()
	if len(calls) != 3 {
		t.Fatalf("parent calls = %d, want 3", len(calls))
	}
	secondLegAssistant := lastAssistantMessage(calls[1])
	if secondLegAssistant == nil || len(secondLegAssistant.ToolCalls) != 1 || secondLegAssistant.ToolCalls[0].ID == "" || secondLegAssistant.ToolCalls[0].ID == protocolCallIDOne {
		t.Fatalf("second leg assistant = %+v, want first call re-keyed with opaque token", secondLegAssistant)
	}
	mintedFirst := secondLegAssistant.ToolCalls[0].ID
	if _, err := validateOpaqueCorrelationToken(mintedFirst); err != nil {
		t.Fatalf("second leg assistant id = %q, want opaque correlation token: %v", mintedFirst, err)
	}
	if strings.Contains(secondLegAssistant.ToolCalls[0].Arguments, "Din Din") || !strings.Contains(secondLegAssistant.ToolCalls[0].Arguments, "[ORG_1]") || !strings.Contains(secondLegAssistant.ToolCalls[0].Arguments, `"limit":20`) {
		t.Fatalf("second leg first call = %s, want protected copy", secondLegAssistant.ToolCalls[0].Arguments)
	}
	secondLegTools := toolMessages(calls[1])
	if len(secondLegTools) != 1 || secondLegTools[0].ToolCallID != mintedFirst || strings.Contains(secondLegTools[0].Content, "Din Din") || !strings.Contains(secondLegTools[0].Content, "[ORG_1]") {
		t.Fatalf("second leg tool result = %+v, want protected result linked by opaque token", secondLegTools)
	}
	if len(calls[2].messages) < 5 {
		t.Fatalf("third leg messages = %+v, want both exchanges replayed", calls[2].messages)
	}
	thirdLegAssistant := lastAssistantMessage(calls[2])
	if thirdLegAssistant == nil || len(thirdLegAssistant.ToolCalls) != 1 || thirdLegAssistant.ToolCalls[0].ID == "" || thirdLegAssistant.ToolCalls[0].ID == protocolCallIDTwo || thirdLegAssistant.ToolCalls[0].ID == mintedFirst {
		t.Fatalf("third leg assistant = %+v, want second call re-keyed with distinct opaque token", thirdLegAssistant)
	}
	mintedSecond := thirdLegAssistant.ToolCalls[0].ID
	if _, err := validateOpaqueCorrelationToken(mintedSecond); err != nil {
		t.Fatalf("third leg assistant id = %q, want opaque correlation token: %v", mintedSecond, err)
	}
	if strings.Contains(thirdLegAssistant.ToolCalls[0].Arguments, "Din Din") || !strings.Contains(thirdLegAssistant.ToolCalls[0].Arguments, "[ORG_1]") || !strings.Contains(thirdLegAssistant.ToolCalls[0].Arguments, `"limit":5`) {
		t.Fatalf("third leg second call = %s, want protected copy", thirdLegAssistant.ToolCalls[0].Arguments)
	}
	thirdLegTools := toolMessages(calls[2])
	if len(thirdLegTools) != 2 || thirdLegTools[0].ToolCallID != mintedFirst || thirdLegTools[1].ToolCallID != mintedSecond {
		t.Fatalf("third leg tool results = %+v, want both opaque links preserved in order", thirdLegTools)
	}
	assertNotAnalyzed(t, analyzer, mintedFirst, mintedSecond)
	if strings.Contains(joined, mintedFirst) || strings.Contains(joined, mintedSecond) {
		t.Fatalf("signed payloads leaked opaque correlation tokens: %q", joined)
	}
	for _, result := range thirdLegTools {
		if strings.Contains(result.Content, "Din Din") || !strings.Contains(result.Content, "[ORG_1]") {
			t.Fatalf("third leg tool result = %+v, want protected content", result)
		}
	}

	foundFirst := false
	foundSecond := false
	for _, msg := range persisted {
		if strings.Contains(msg.Content, "Din Din") {
			t.Fatalf("persisted message leaked original content: %+v", msg)
		}
		if msg.Role == "tool" && !strings.Contains(msg.Content, "[ORG_1]") {
			t.Fatalf("persisted tool result = %+v, want protected content", msg)
		}
		for _, call := range msg.ToolCalls {
			if strings.Contains(call.Arguments, "Din Din") {
				t.Fatalf("persisted tool call leaked signed original: %+v", msg)
			}
			if call.ID == protocolCallIDOne || call.ID == protocolCallIDTwo {
				t.Fatalf("persisted tool call leaked provider id: %+v", msg)
			}
			if call.ID == mintedFirst && strings.Contains(call.Arguments, `"limit":20`) {
				foundFirst = true
			}
			if call.ID == mintedSecond && strings.Contains(call.Arguments, `"limit":5`) {
				foundSecond = true
			}
		}
		if msg.ToolCallID == protocolCallIDOne || msg.ToolCallID == protocolCallIDTwo {
			t.Fatalf("persisted tool result leaked provider id: %+v", msg)
		}
	}
	if !foundFirst || !foundSecond {
		t.Fatalf("persisted history = %+v, want both protected calls with paging preserved", persisted)
	}

	finalSeen := false
	for _, event := range buf.Events() {
		if event.Type == EventAgentTextDone && event.Payload["text"] == "Done for Din Din" {
			finalSeen = true
		}
	}
	if !finalSeen {
		t.Fatal("final display text event missing or mutated")
	}
}

func TestBoundClientDispatchDiagnosticContainsNoArguments(t *testing.T) {
	analyzer := &protocolRewritingAnalyzer{}
	const turnID = "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	turn := newProtocolTurnForTurn(t, analyzer, trustProjectA, turnID)
	ctx := pii.WithTurn(context.Background(), turn)
	tool := Tool{Name: "create_counterparty_from_document", Kind: ToolKindClient, PII: clienttools.PIIPolicy{Input: clienttools.PIIFields{"/business_name": clienttools.PIIRequired}}}
	provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{{ID: protocolCallIDOne, Name: tool.Name, Arguments: `{"business_name":"[ORG_1]","country":"IT"}`}}}}}
	response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, []Tool{tool})
	if err != nil {
		t.Fatal(err)
	}
	call := response.Message.ToolCalls[0]
	outbound, err := prepareToolDispatch(ctx, turn, []ToolCall{call})
	if err != nil || len(outbound) != 1 || !strings.Contains(outbound[0].Arguments, "Din Din") {
		t.Fatalf("valid synthetic dispatch failed: %v", err)
	}
	buffer := captureAssistantDiagnosticLog(t)
	bad := call
	bad.Arguments = `{"business_name":"PRIVATE_ARGUMENT_SENTINEL"}`
	if out, err := prepareToolDispatch(ctx, turn, []ToolCall{bad}); out != nil || !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatalf("tampered call not rejected: %v", err)
	}
	assertAssistantDiagnosticContains(t, buffer, []string{"PRIVATE_ARGUMENT_SENTINEL", "Din Din", call.ID, "[ORG_1]"}, "stage=bound_tool_dispatch", "boundary=client_binding", "reason=unsupported_json", "turn_correlation="+turnID)
	buffer.Reset()
	bad = call
	copyBinding := *call.piiBinding
	copyBinding.dispatch = `{"business_name":"[ORG_999]"}`
	bad.piiBinding = &copyBinding
	if out, err := prepareToolDispatch(ctx, turn, []ToolCall{bad}); out != nil || !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrPlaceholder) {
		t.Fatalf("unknown reference not rejected: %v", err)
	}
	assertAssistantDiagnosticContains(t, buffer, []string{"[ORG_999]", "Din Din", call.ID}, "stage=bound_tool_dispatch", "boundary=client_local_resolution", "reason=placeholder_conflict", "turn_correlation="+turnID)
	buffer.Reset()
	logBoundToolPrivacyFailure(ctx, turn, "PRIVATE_TOOL_SENTINEL", "PRIVATE_BOUNDARY_SENTINEL", errors.New("PRIVATE_ERROR_SENTINEL"), time.Millisecond)
	assertAssistantDiagnosticContains(t, buffer, []string{"PRIVATE_TOOL_SENTINEL", "PRIVATE_BOUNDARY_SENTINEL", "PRIVATE_ERROR_SENTINEL"}, "stage=bound_tool_dispatch", "boundary=unknown", "reason=unknown", "tool_name=unavailable")
}

// The parent dispatch already refuses malformed or unbound placeholders in
// delegated provider text. Validate that same boundary before any tool from
// the response's batch is allowed to execute.
func TestProtectedDelegateProposalRejectsMalformedPlaceholderBeforeDispatch(t *testing.T) {
	analyzer := &protocolRewritingAnalyzer{}
	turn := newProtocolTurn(t, analyzer, trustProjectA)
	ctx := pii.WithTurn(context.Background(), turn)
	tool := Tool{Name: "delegate_task", Kind: ToolKindServer}
	for _, tc := range []struct{ name, description, prompt string }{
		{"description", "PRIVATE_DESCRIPTION_SENTINEL [ORG]", "valid prompt"},
		{"prompt", "valid description", "PRIVATE_PROMPT_SENTINEL [DATE_0]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := delegateCall("call_probe", tc.description, tc.prompt, "researcher", "", false)
			provider := &privacyCaptureProvider{response: ProviderResponse{Message: AssistantMessage{Role: "assistant", ToolCalls: []ToolCall{call}}}}
			buffer := captureAssistantDiagnosticLog(t)
			resp, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, []Tool{tool})
			if !errors.Is(err, ErrPrivacyBoundary) || !errors.Is(err, pii.ErrPlaceholder) || len(resp.Message.ToolCalls) != 0 {
				t.Fatalf("malformed delegation reached dispatch: %v", err)
			}
			assertAssistantDiagnosticContains(t, buffer, []string{"PRIVATE_DESCRIPTION_SENTINEL", "PRIVATE_PROMPT_SENTINEL", "[ORG]", "[DATE_0]"}, "stage=assistant_response", "reason=placeholder_conflict", "rejected_field=tool_call_arguments", "detail=delegate_"+tc.name)
		})
	}
}
