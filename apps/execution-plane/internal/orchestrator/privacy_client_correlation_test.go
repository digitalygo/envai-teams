package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type clientCorrelationAnalyzer struct{}

func (clientCorrelationAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if strings.HasPrefix(text, "call_") || strings.HasPrefix(text, "ctok_") {
		return "rewritten_call_id", nil, nil
	}
	return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
}

func TestProtectedGenericClientResultCorrelation(t *testing.T) {
	turn := newProtocolTurn(t, clientCorrelationAnalyzer{}, trustProjectA)
	ctx := pii.WithTurn(context.Background(), turn)
	const name = "get_counterparty_info"
	const resultJSON = `{"status":"no_data","history":[],"count":0,"limit":20,"offset":0,"history_offset":0,"name":"Din Din","contact":"alice@example.test"}`
	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: name}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, clientToolCall(protocolCallIDOne, name, `{"name":"Din Din"}`)),
		respond("Safe continuation"),
	}, nil)
	rt := newTestRuntime(&fakeResolver{team: team}, provider)
	if err := rt.SetApprovedBudgetMindProjectID(""); err != nil {
		t.Fatal(err)
	}
	def := clientToolDef(name, time.Second)
	def.PII = clienttools.PIIPolicy{Input: clienttools.PIIFields{"/name": clienttools.PIIRequired}, Output: clienttools.PIIFields{"/name": clienttools.PIIRequired, "/contact": clienttools.PIIRequired}}
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{def}})
	signer := &privacySigningCapture{}
	broker := clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")
	req := testRequest("cht_1", testUser("Find synthetic counterparty"))
	req.ProjectID = trustProjectA
	req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = "cmpl_1", true, turn, broker
	var events EventBuffer
	type completed struct {
		result Completion
		err    error
	}
	done := make(chan completed, 1)
	go func() { result, err := rt.ExecuteTurn(ctx, req, &events); done <- completed{result, err} }()
	request := waitForEvent(t, &events, EventAgentToolRequest)
	id := request.Payload["call_id"].(string)
	if err := broker.Resolve(id, resultJSON, false); err != nil {
		t.Fatal(err)
	}
	var outcome completed
	select {
	case outcome = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not terminate")
	}
	if outcome.err != nil || outcome.result.Status != StatusSucceeded {
		t.Fatalf("protected continuation failed: %v / %s", outcome.err, outcome.result.Status)
	}
	if id == protocolCallIDOne {
		t.Fatal("raw provider ID reached tool boundary")
	}
	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatalf("provider calls=%d", len(calls))
	}
	var assistantID, resultID, resultContent string
	for _, m := range calls[1].messages {
		for _, c := range m.ToolCalls {
			if c.Name == name {
				assistantID = c.ID
				if strings.Contains(c.Arguments, "Din Din") {
					t.Fatal("raw argument reached provider")
				}
			}
		}
		if m.Role == "tool" {
			resultID = m.ToolCallID
			resultContent = m.Content
		}
	}
	if assistantID == id || assistantID == protocolCallIDOne || resultID != assistantID {
		t.Fatal("assistant/tool correlation lost")
	}
	if _, err := validateOpaqueCorrelationToken(assistantID); err != nil {
		t.Fatal("invalid correlation")
	}
	if strings.Contains(resultContent, "Din Din") || strings.Contains(resultContent, "alice@example.test") || !strings.Contains(resultContent, "[ORG_1]") || !strings.Contains(resultContent, "[EMAIL_1]") {
		t.Fatal("result content not protected")
	}
	if !strings.Contains(signer.payload, id) || strings.Contains(signer.payload, protocolCallIDOne) || strings.Contains(signer.payload, assistantID) {
		t.Fatal("signed correlation wrong")
	}
}

func TestProtectedClientCorrelationProvenance(t *testing.T) {
	turn := newProtocolTurn(t, clientCorrelationAnalyzer{}, trustProjectA)
	ctx := pii.WithTurn(context.Background(), turn)
	tool := Tool{Name: "lookup", Kind: ToolKindClient}
	raw := ToolCall{ID: protocolCallIDOne, Name: tool.Name, Arguments: `{"query":"Din Din"}`}
	response, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{raw, {ID: "call_second", Name: tool.Name, Arguments: "{}"}}})
	if err != nil {
		t.Fatal(err)
	}
	call := response.ToolCalls[0]
	if call.ID == raw.ID || call.ID == response.ToolCalls[1].ID || call.Arguments != raw.Arguments || call.approvedMark != nil {
		t.Fatal("unexpected correlation or argument elevation")
	}
	result := approvedToolResultMessage(call, "alice@example.test")
	for _, m := range []Message{{Role: "assistant", ToolCalls: []ToolCall{call}}, result} {
		if _, err := ProtectMessage(ctx, turn, m); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var restored Message
		if err = json.Unmarshal(encoded, &restored); err != nil {
			t.Fatal(err)
		}
		if _, err = ProtectMessage(ctx, turn, restored); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatal("unproven restored mark accepted", err)
		}
		foreign := newProtocolTurnForTurn(t, clientCorrelationAnalyzer{}, trustProjectB, "cmpl_2")
		if _, err = ProtectMessage(pii.WithTurn(context.Background(), foreign), foreign, m); !errors.Is(err, pii.ErrUnsupportedJSON) {
			t.Fatal("foreign scope accepted", err)
		}
	}
	tampered := result
	tampered.ToolCallID = "ctok_ABCDEFGHIJKLMNOPQRSTUV"
	if _, err := ProtectMessage(ctx, turn, tampered); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("tampered result accepted", err)
	}
	forged := Message{Role: "tool", ToolCallID: "ctok_ABCDEFGHIJKLMNOPQRSTUV", Content: "ordinary"}
	if _, err := ProtectMessage(ctx, turn, forged); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("forged token accepted", err)
	}
	for _, bad := range []string{"", " ", string([]byte{0xff})} {
		invalid := raw
		invalid.ID = bad
		if _, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{invalid}}); err == nil {
			t.Fatal("invalid provider id accepted")
		}
	}
	if _, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{raw, raw}}); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("duplicate id accepted", err)
	}
	for _, offered := range [][]Tool{nil, {{Name: tool.Name, Kind: ToolKindServer}}} {
		got, _, err := validateAssistantMessageForDisplayDetailed(ctx, turn, nil, offered, AssistantMessage{ToolCalls: []ToolCall{raw}})
		if err != nil || got.ToolCalls[0].ID == raw.ID || got.ToolCalls[0].piiBinding.client {
			t.Fatal("unoffered correlation must not grant raw dispatch")
		}
	}
	got, _, err := validateAssistantMessageForDisplayDetailed(context.Background(), nil, nil, []Tool{tool}, AssistantMessage{ToolCalls: []ToolCall{raw}})
	if err != nil || got.ToolCalls[0].ID != raw.ID {
		t.Fatal("non-PII ID changed")
	}
}

func TestRekeyCompleteProtectedHistoryWithMixedTools(t *testing.T) {
	old := newProtocolTurn(t, clientCorrelationAnalyzer{}, trustProjectA)
	current := newProtocolTurnForTurn(t, clientCorrelationAnalyzer{}, trustProjectA, "cmpl_2")
	ctx := pii.WithTurn(context.Background(), current)
	if _, err := current.Text(ctx, "Din Din alice@example.test"); err != nil {
		t.Fatal(err)
	}
	a, b, c := "ctok_ABCDEFGHIJKLMNOPQRSTUV", "ctok_1234567890123456789012", "ctok_abcdefghijklmnopqrstuv"
	approved := ToolCall{ID: a, Name: "get_counterparty_info", Arguments: `{"name":"[ORG_1]"}`, approvedMark: newApprovedToolCallMark(trustProjectA, "cmpl_1", a, "get_counterparty_info", `{"name":"Din Din"}`)}
	wiki := ToolCall{ID: b, Name: "wiki_read_artifact", Arguments: `{"artifact_id":"safe"}`, wikiCorrelationID: b}
	generic := ToolCall{ID: c, Name: "lookup", Arguments: `{"query":"[EMAIL_1]"}`, clientCorrelation: newClientToolCorrelation(old, c, "lookup")}
	native := ToolCall{ID: "native_safe", Name: "calculator", Arguments: `{"expression":"2+2"}`}
	history := []Message{
		{Role: "assistant", ToolCalls: []ToolCall{approved, wiki, generic, native}},
		approvedToolResultMessage(generic, "[EMAIL_1]"),
		approvedToolResultMessage(native, "4"),
		approvedToolResultMessage(approved, "[ORG_1]"),
		approvedToolResultMessage(wiki, "[EMAIL_1]"),
	}
	protected, err := RekeyProtectedHistoryCorrelations(current, history)
	if err != nil {
		t.Fatal(err)
	}
	if history[0].ToolCalls[0].ID != a || history[1].ToolCallID != c {
		t.Fatal("source mutated")
	}
	for i, call := range protected[0].ToolCalls {
		if i == 3 {
			if call.ID != native.ID || call.clientCorrelation != nil {
				t.Fatal("ordinary native ID changed")
			}
			continue
		}
		if call.ID == history[0].ToolCalls[i].ID || call.approvedMark != nil || call.wikiCorrelationID != "" || !call.clientCorrelation.valid(current, call.ID) || call.Arguments != history[0].ToolCalls[i].Arguments {
			t.Fatal("unexpected mark, argument or ID")
		}
	}
	if protected[1].ToolCallID != protected[0].ToolCalls[2].ID || protected[2].ToolCallID != native.ID || protected[3].ToolCallID != protected[0].ToolCalls[0].ID || protected[4].ToolCallID != protected[0].ToolCalls[1].ID {
		t.Fatal("out-of-order result matching broken")
	}
	stable, err := RekeyProtectedHistoryCorrelations(current, protected)
	if err != nil || stable[0].ToolCalls[0].ID != protected[0].ToolCalls[0].ID {
		t.Fatal("same current claim was re-keyed", err)
	}
	for _, message := range stable {
		checked, err := ProtectMessage(ctx, current, message)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(checked.Content, "alice@example.test") || strings.Contains(checked.Content, "Din Din") {
			t.Fatal("unprotected content")
		}
		for _, call := range checked.ToolCalls {
			if strings.Contains(call.Arguments, "Din Din") || strings.Contains(call.Arguments, "alice@example.test") {
				t.Fatal("unprotected arguments")
			}
		}
	}
	unchanged, err := RekeyProtectedHistoryCorrelations(nil, history)
	if err != nil || unchanged[0].ToolCalls[0].ID != a {
		t.Fatal("unprotected history modified")
	}
}

func TestRekeyMalformedProtectedHistoryFailsClosed(t *testing.T) {
	turn := newProtocolTurn(t, clientCorrelationAnalyzer{}, trustProjectA)
	a, b := "ctok_ABCDEFGHIJKLMNOPQRSTUV", "ctok_1234567890123456789012"
	call := ToolCall{ID: a, Name: "lookup", Arguments: "{}"}
	assistant := Message{Role: "assistant", ToolCalls: []ToolCall{call}}
	reply := Message{Role: "tool", ToolCallID: a, Content: "ordinary"}
	other := Message{Role: "tool", ToolCallID: b}
	for name, history := range map[string][]Message{
		"orphan":              {reply},
		"missing":             {assistant},
		"extra":               {assistant, reply, other},
		"wrong id":            {assistant, other},
		"wrong role":          {assistant, {Role: "user", ToolCallID: a}},
		"duplicate call":      {{Role: "assistant", ToolCalls: []ToolCall{call, call}}, reply, reply},
		"duplicate result":    {{Role: "assistant", ToolCalls: []ToolCall{call, {ID: b, Name: "lookup", Arguments: "{}"}}}, reply, reply},
		"duplicate exchange":  {assistant, reply, assistant, reply},
		"tool nested calls":   {assistant, {Role: "tool", ToolCallID: a, ToolCalls: []ToolCall{call}}},
		"assistant result id": {{Role: "assistant", ToolCallID: b, ToolCalls: []ToolCall{call}}, reply},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := RekeyProtectedHistoryCorrelations(turn, history); got != nil || !errors.Is(err, pii.ErrUnsupportedJSON) {
				t.Fatalf("invalid pair accepted: %v", err)
			}
		})
	}
	raw := []Message{{Role: "assistant", ToolCalls: []ToolCall{{ID: "ctok_invalid", Name: "lookup", Arguments: "{}"}}}, {Role: "tool", ToolCallID: "ctok_invalid"}}
	got, err := RekeyProtectedHistoryCorrelations(turn, raw)
	if err != nil || got[0].ToolCalls[0].ID != "ctok_invalid" {
		t.Fatal("invalid opaque ID unexpectedly re-keyed")
	}
	if _, err := ProtectMessage(context.Background(), turn, got[0]); !errors.Is(err, pii.ErrUnsupportedJSON) {
		t.Fatal("malformed ID bypassed analyzer")
	}
}
