package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func tabularAttachmentText(rows int) string {
	var b strings.Builder
	b.WriteString("Data\tImporto\tTotale\tPaese\tCitta\n")
	for i := 0; i < rows; i++ {
		b.WriteString("2024-01-15\t1234,56\t9876,54\tIT\tRoma\n")
	}
	return b.String()
}

func TestEstimateTextTokensIsDeterministicAndClassBounded(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
		want int
	}{
		{"empty", "", 0},
		{"prose word", "abcd", 1},
		{"prose word remainder", "abcde", 2},
		{"digits", "1234", 2},
		{"digits remainder", "12345", 3},
		{"punctuation is one token each", "a,b", 2},
		{"wide script", "中文", 3},
		{"fullwidth form", "\uFF21", 2},
		{"accented latin", "è", 1},
		{"symbol", "\U0001F600", 1},
		{"newlines count as prose", "ab\ncd", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := estimateTextTokens(tc.text); got != tc.want {
				t.Fatalf("estimateTextTokens(%q) = %d, want %d", tc.text, got, tc.want)
			}
			if again := estimateTextTokens(tc.text); again != tc.want {
				t.Fatalf("estimateTextTokens(%q) is not deterministic: %d then %d", tc.text, tc.want, again)
			}
		})
	}
}

func TestEstimateTextTokensIsDenserForTabularAndMultilingualContent(t *testing.T) {
	prose := strings.Repeat("the quick brown fox jumps over the lazy dog ", 100)
	tabular := tabularAttachmentText(100)
	wide := strings.Repeat("中文表格数据", 100)
	for _, tc := range []struct {
		name          string
		text          string
		wantMinPerKib float64
	}{
		{"prose", prose, 0},
		{"tabular", tabular, 0},
		{"wide", wide, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tokens := estimateTextTokens(tc.text)
			if tokens <= 0 || tokens > len(tc.text) {
				t.Fatalf("%s tokens = %d for %d bytes: estimate is not bounded by the text", tc.name, tokens, len(tc.text))
			}
		})
	}
	prosePerByte := float64(estimateTextTokens(prose)) / float64(len(prose))
	tabularPerByte := float64(estimateTextTokens(tabular)) / float64(len(tabular))
	widePerByte := float64(estimateTextTokens(wide)) / float64(len(wide))
	if prosePerByte >= tabularPerByte || prosePerByte >= widePerByte {
		t.Fatalf("prose density %.4f is not lower than tabular %.4f and wide %.4f", prosePerByte, tabularPerByte, widePerByte)
	}
}

func TestEstimateProviderInputTokensCoversMessagesToolsAndToolTraffic(t *testing.T) {
	bare := []Message{{Role: "user", Content: "read"}}
	withRole := []Message{{Role: "user", Content: "read"}, {Role: "assistant", Content: "answer"}}
	withToolCall := []Message{{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: `{"path":"/source.txt"}`}}}}
	withToolResult := append(append([]Message(nil), withToolCall...), Message{Role: "tool", ToolCallID: "call_1", Content: "source result"})

	base := estimateMessageTokens(bare)
	if base <= 0 {
		t.Fatalf("message estimate = %d, want a positive framing plus content estimate", base)
	}
	if got := estimateMessageTokens(withRole); got <= base {
		t.Fatalf("a second message did not add tokens: %d then %d", base, got)
	}
	callTokens := estimateMessageTokens(withToolCall)
	resultTokens := estimateMessageTokens(withToolResult)
	if callTokens <= base || resultTokens <= callTokens {
		t.Fatalf("tool call and tool result did not add tokens: base=%d call=%d result=%d", base, callTokens, resultTokens)
	}

	empty, err := estimateToolDefinitionTokens(nil)
	if err != nil || empty != 0 {
		t.Fatalf("no tools = %d, %v", empty, err)
	}
	tools := []Tool{{Name: "large", Description: strings.Repeat("x", 4000)}}
	definitions, err := estimateToolDefinitionTokens(tools)
	if err != nil || definitions <= 0 {
		t.Fatalf("tool definitions = %d, %v", definitions, err)
	}
	if definitions >= len(tools[0].Description) {
		t.Fatalf("tool definition estimate %d is not below the %d raw bytes", definitions, len(tools[0].Description))
	}
	total, err := estimateProviderInputTokens(withToolResult, tools)
	if err != nil || total != resultTokens+definitions {
		t.Fatalf("provider input = %d, want %d (%v)", total, resultTokens+definitions, err)
	}
}

func TestUnserializableToolDefinitionFailsTheGuardInsteadOfGuessing(t *testing.T) {
	tools := []Tool{{Name: "broken", Parameters: map[string]any{"unsupported": make(chan int)}}}
	if _, err := estimateToolDefinitionTokens(tools); err == nil {
		t.Fatal("unserializable tool definition was estimated")
	}
	if _, err := estimateProviderInputTokens([]Message{{Role: "user", Content: "read"}}, tools); err == nil {
		t.Fatal("unserializable tool definition was accepted as provider input")
	}
	resolver := &attachmentResolver{fakeResolver: &fakeResolver{}, windows: map[string]int{"parent": 10000}}
	rt := newTestRuntime(resolver, nil)
	err := rt.checkAttachmentProviderInput(context.Background(), "parent", []Message{{Role: "user", Content: "read", Attachment: true}}, tools)
	if err == nil {
		t.Fatal("guard accepted an unserializable tool definition")
	}
	var coded *codedError
	if errors.As(err, &coded) {
		t.Fatalf("guard answered %q instead of the serialization failure", coded.code)
	}
}

func TestTabularAttachmentContextIsAdmittedByTheFinalGuard(t *testing.T) {
	team := testTeam(nil, member("reader", nil))
	resolver := &attachmentResolver{
		fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent", RoleSubagent: "child"}},
		windows:      map[string]int{"parent": 32768, "child": 32768},
	}
	provider := newFakeProvider([]providerHandler{respond("done")}, nil)
	rt := newTestRuntime(resolver, provider)
	text := tabularAttachmentText(900)
	request := testRequest("chat", Message{Role: "user", Content: text, Attachment: true})
	if _, err := rt.ExecuteTurn(context.Background(), request, &EventBuffer{}); err != nil {
		t.Fatalf("tabular attachment context was rejected: %v", err)
	}
	calls := provider.ParentCalls()
	if len(calls) != 1 {
		t.Fatalf("parent calls = %d, want 1", len(calls))
	}
	last := calls[0].messages[len(calls[0].messages)-1]
	if last.Content != text {
		t.Fatalf("provider input was truncated: %d bytes, want %d", len(last.Content), len(text))
	}
	rawTools, err := json.Marshal(calls[0].tools)
	if err != nil {
		t.Fatal(err)
	}
	legacy := estimateBytes(calls[0].messages) + len(rawTools) + attachmentProviderReserveTokens
	if legacy <= 32768 {
		t.Fatalf("legacy byte estimate %d does not exceed the 32768 window: the regression is not covered", legacy)
	}
}

func TestOverLimitAttachmentContextRejectsBeforeAnyProviderCall(t *testing.T) {
	resolver := &attachmentResolver{
		fakeResolver: &fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "parent"}},
		windows:      map[string]int{"parent": 32768},
	}
	provider := newFakeProvider([]providerHandler{respond("never")}, nil)
	rt := newTestRuntime(resolver, provider)
	text := strings.Repeat("parola ", 40000)
	request := testRequest("chat", Message{Role: "user", Content: text, Attachment: true})
	if _, err := rt.ExecuteTurn(context.Background(), request, &EventBuffer{}); err == nil {
		t.Fatal("over-limit attachment context was admitted")
	}
	if provider.CallCount() != 0 {
		t.Fatalf("provider calls = %d, want 0", provider.CallCount())
	}
	if request.Messages[0].Content != text {
		t.Fatal("rejected attachment context was mutated")
	}
}

func TestValidateAttachmentContextReservesTokenMargin(t *testing.T) {
	team := testTeam(nil)
	resolver := &attachmentResolver{
		fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent"}},
		windows:      map[string]int{"parent": 32768},
	}
	rt := newTestRuntime(resolver, nil)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 32768, Threshold: .8})
	promptTokens := estimateTextTokens(OrchestratorPrompt(team.Orchestrator, invocableDescriptions(team)))
	framing := estimateMessageTokens([]Message{{Role: "user", Content: ""}})
	budget := 32768 - attachmentAdmissionReserveTokens - promptTokens - framing

	fitting := []Message{{Role: "user", Content: strings.Repeat("x", budget*asciiLettersPerToken), Attachment: true}}
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", fitting); err != nil {
		t.Fatalf("context inside the reserved budget was rejected: %v", err)
	}
	overLength := (budget + 1) * asciiLettersPerToken
	over := []Message{{Role: "user", Content: strings.Repeat("x", overLength), Attachment: true}}
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", over); err == nil {
		t.Fatal("context above the reserved budget was admitted")
	}
	if len(over[0].Content) != overLength {
		t.Fatal("rejected context was reduced")
	}
}

func TestChildOverLimitAttachmentContextRejectsBeforeAnyChildProviderCall(t *testing.T) {
	team := testTeam(nil, member("reader", nil))
	team.Members[0].Agent.Model = "child"
	resolver := &attachmentResolver{
		fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent", RoleSubagent: "child"}},
		windows:      map[string]int{"parent": 32768, "child": 2000},
	}
	provider := newFakeProvider(
		[]providerHandler{respond("", delegateCall("delegation", "Read attachment", "Read the attached source", "reader", "", false)), respond("done")},
		[]providerHandler{respond("never")},
	)
	rt := newTestRuntime(resolver, provider)
	request := testRequest("chat", Message{Role: "user", Content: tabularAttachmentText(900), Attachment: true})
	if _, err := rt.ExecuteTurn(context.Background(), request, &EventBuffer{}); err != nil {
		t.Fatalf("parent turn failed: %v", err)
	}
	if calls := provider.ChildCalls(); len(calls) != 0 {
		t.Fatalf("child provider calls = %d, want 0 for an over-limit child window", len(calls))
	}
}

func TestChildAttachmentGuardUsesTheSameTokenEstimate(t *testing.T) {
	team := testTeam(nil, member("reader", nil))
	resolver := &attachmentResolver{
		fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent", RoleSubagent: "child"}},
		windows:      map[string]int{"parent": 32768, "child": 32768},
	}
	provider := newFakeProvider(
		[]providerHandler{respond("", delegateCall("delegation", "Read attachment", "Read the attached source", "reader", "", false)), respond("done")},
		[]providerHandler{func(_ context.Context, call providerCall) (ProviderResponse, error) {
			if !strings.Contains(call.messages[1].Content, "1234,56") {
				t.Fatal("child did not receive the complete tabular context")
			}
			return ProviderResponse{Message: AssistantMessage{Content: "read"}}, nil
		}},
	)
	rt := newTestRuntime(resolver, provider)
	request := testRequest("chat", Message{Role: "user", Content: tabularAttachmentText(900), Attachment: true})
	if _, err := rt.ExecuteTurn(context.Background(), request, &EventBuffer{}); err != nil {
		t.Fatalf("delegated tabular attachment context was rejected: %v", err)
	}
	if len(provider.ChildCalls()) != 1 {
		t.Fatalf("child calls = %d, want 1", len(provider.ChildCalls()))
	}
}
