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
	offered := []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}
	response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, offered)
	if err != nil {
		t.Fatal(err)
	}
	call := response.Message.ToolCalls[0]
	if call.ID == protocolCallIDOne || call.Name != "get_counterparty_info" || call.Arguments != rawArgs {
		t.Fatalf("approved proposal mutated or kept provider id: %+v", call)
	}
	if _, err := validateOpaqueCorrelationToken(call.ID); err != nil {
		t.Fatalf("approved proposal id = %q, want gateway opaque correlation token: %v", call.ID, err)
	}
	if response.Message.Content != "Done for Din Din" {
		t.Fatalf("approved display content = %q, want preserved", response.Message.Content)
	}
	if call.approvedMark == nil || call.approvedMark.projectID != trustProjectA || call.approvedMark.turnID != "cmpl_1" || call.approvedMark.correlationID != call.ID || call.approvedMark.toolName != "get_counterparty_info" || call.approvedMark.argumentsDigest != sha256.Sum256([]byte(rawArgs)) {
		t.Fatalf("approved provenance = %+v, want project/turn/correlation/tool/digest binding", call.approvedMark)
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
		{name: "short suffix id", call: ToolCall{ID: "call_1", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "hyphen suffix id", call: ToolCall{ID: "call_1234-5678-abcd", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "unicode suffix id", call: ToolCall{ID: "call_éééééééé", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
		{name: "unknown prefix id", call: ToolCall{ID: "func_1234567890abcdef", Name: "get_counterparty_info", Arguments: `{"name":"Din Din"}`}, want: pii.ErrUnsupportedJSON},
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
			offered := []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}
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
			if isOfferedClientTool(call.Name, tc.offered) {
				if call.ID == protocolCallIDOne || call.clientCorrelation == nil || !call.clientCorrelation.valid(turn, call.ID) {
					t.Fatal("offered client correlation was not safely re-keyed")
				}
			} else if call.ID != protocolCallIDOne || call.clientCorrelation != nil {
				t.Fatal("unoffered client ID changed")
			}
			assertNotAnalyzed(t, analyzer, protocolCallIDOne, "Din Din")
			if _, err := protectExternalToolCall(ctx, turn, call); !errors.Is(err, ErrPrivacyBoundary) {
				t.Fatalf("unsafe outbound tool request: err=%v", err)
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
	offered := []Tool{{Name: "get_counterparty_info", Kind: ToolKindClient}}
	response, err := wrapPrivacyProvider(provider, turn).Chat(ctx, "model", []Message{{Role: "user", Content: "hello"}}, offered)
	if err != nil {
		t.Fatal(err)
	}
	call := response.Message.ToolCalls[0]
	if call.ID == "" || call.ID == protocolCallIDOne {
		t.Fatalf("approved call id = %q, want minted opaque token distinct from provider id", call.ID)
	}

	analyzer.reset()
	protectedCall, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: []ToolCall{call}})
	if err != nil {
		t.Fatalf("marked assistant history rejected: %v", err)
	}
	if protectedCall.ToolCalls[0].ID != call.ID || !strings.Contains(protectedCall.ToolCalls[0].Arguments, `"name":"[ORG_1]"`) || !strings.Contains(protectedCall.ToolCalls[0].Arguments, `"limit":20`) || !strings.Contains(protectedCall.ToolCalls[0].Arguments, `"offset":0`) {
		t.Fatalf("marked assistant history = %+v, want protected copy with paging preserved", protectedCall)
	}
	assertNotAnalyzed(t, analyzer, protocolCallIDOne, call.ID, "get_counterparty_info")

	analyzer.reset()
	resultMessage := approvedToolResultMessage(call, "Found Din Din")
	if resultMessage.approvedResultMark == nil || resultMessage.approvedResultMark.projectID != trustProjectA || resultMessage.approvedResultMark.turnID != "cmpl_1" || resultMessage.approvedResultMark.correlationID != call.ID || resultMessage.approvedResultMark.toolName != "get_counterparty_info" {
		t.Fatalf("result mark = %+v, want project/turn/correlation/tool binding without raw arguments", resultMessage.approvedResultMark)
	}
	protectedResult, err := ProtectMessage(ctx, turn, resultMessage)
	if err != nil {
		t.Fatalf("marked tool result rejected: %v", err)
	}
	if protectedResult.ToolCallID != call.ID || protectedResult.Content != "Found [ORG_1]" {
		t.Fatalf("marked tool result = %+v, want protected content with preserved link", protectedResult)
	}
	assertNotAnalyzed(t, analyzer, protocolCallIDOne, call.ID)

	for _, pair := range []Message{protectedCall, protectedResult} {
		encoded, err := json.Marshal(pair)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), protocolCallIDOne) {
			t.Fatalf("protected copy leaked provider id: %s", encoded)
		}
	}

	mutatedSource := call
	mutatedSource.Arguments = `{"name":"Din Din","limit":99,"offset":0}`
	analyzer.reset()
	if _, err := ProtectMessage(ctx, turn, approvedToolResultMessage(mutatedSource, "Found Din Din")); err != nil {
		t.Fatalf("result mark depended on call arguments: %v", err)
	}
	tamperedResult := approvedToolResultMessage(call, "Found Din Din")
	tamperedResult.ToolCallID = protocolCallIDTwo
	analyzer.reset()
	if _, err := ProtectMessage(ctx, turn, tamperedResult); err == nil {
		t.Fatal("tool result with mismatched call id accepted")
	}

	tamperedCall := call
	tamperedCall.Arguments = `{"name":"Din Din","limit":21,"offset":0}`
	analyzer.reset()
	if _, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: []ToolCall{tamperedCall}}); err == nil {
		t.Fatal("assistant history with tampered arguments accepted under mark")
	}

	encodedCall, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	var restoredCall ToolCall
	if err := json.Unmarshal(encodedCall, &restoredCall); err != nil {
		t.Fatal(err)
	}
	if restoredCall.approvedMark != nil {
		t.Fatal("serialized round-trip minted call provenance")
	}
	analyzer.reset()
	if _, err := ProtectMessage(ctx, turn, Message{Role: "assistant", ToolCalls: []ToolCall{restoredCall}}); err == nil {
		t.Fatal("restored assistant history bypassed the legacy scan")
	}

	encodedResult, err := json.Marshal(approvedToolResultMessage(call, "Found Din Din"))
	if err != nil {
		t.Fatal(err)
	}
	var restoredResult Message
	if err := json.Unmarshal(encodedResult, &restoredResult); err != nil {
		t.Fatal(err)
	}
	if restoredResult.approvedResultMark != nil {
		t.Fatal("serialized round-trip minted result provenance")
	}
	analyzer.reset()
	if _, err := ProtectMessage(ctx, turn, restoredResult); err == nil {
		t.Fatal("restored tool result bypassed the legacy scan")
	}

	turnB := newProtocolTurn(t, analyzer, trustProjectB)
	ctxB := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turnB), trustProjectB, trustProjectB)
	analyzer.reset()
	if _, err := ProtectMessage(ctxB, turnB, Message{Role: "assistant", ToolCalls: []ToolCall{call}}); err == nil {
		t.Fatal("cross-project marked assistant history accepted")
	}
	analyzer.reset()
	if _, err := ProtectMessage(ctxB, turnB, approvedToolResultMessage(call, "Found Din Din")); err == nil {
		t.Fatal("cross-project marked tool result accepted")
	}

	turnOther := newProtocolTurnForTurn(t, analyzer, trustProjectA, "cmpl_2")
	ctxOther := withDisplayPrivacyBinding(pii.WithTurn(context.Background(), turnOther), trustProjectA, trustProjectA)
	analyzer.reset()
	if _, err := ProtectMessage(ctxOther, turnOther, Message{Role: "assistant", ToolCalls: []ToolCall{call}}); err == nil {
		t.Fatal("cross-turn marked assistant history accepted")
	}
	analyzer.reset()
	if _, err := ProtectMessage(ctxOther, turnOther, approvedToolResultMessage(call, "Found Din Din")); err == nil {
		t.Fatal("cross-turn marked tool result accepted")
	}

	analyzer.reset()
	if _, err := ProtectMessage(context.Background(), turn, Message{Role: "assistant", ToolCalls: []ToolCall{call}}); err == nil {
		t.Fatal("unbound-context marked assistant history accepted")
	}
	analyzer.reset()
	if _, err := ProtectMessage(context.Background(), turn, approvedToolResultMessage(call, "Found Din Din")); err == nil {
		t.Fatal("unbound-context marked tool result accepted")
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
	runtime.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("get_counterparty_info", time.Hour), clientToolDef("list_company_counterparties", time.Hour)}})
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
