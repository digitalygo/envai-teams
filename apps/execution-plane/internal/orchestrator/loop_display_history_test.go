package orchestrator

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type recordingDisplayAnalyzer struct {
	failMarker string
	mu         sync.Mutex
	texts      []string
}

func (a *recordingDisplayAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	a.mu.Lock()
	a.texts = append(a.texts, text)
	a.mu.Unlock()
	if a.failMarker != "" && strings.Contains(text, a.failMarker) {
		return "", nil, pii.ErrUnavailable
	}
	return displayBoundaryAnalyzer{}.Analyze(ctx, text, dictionary)
}

func (a *recordingDisplayAnalyzer) analyzedTexts() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.texts...)
}

func admitDuringProvider(t *testing.T, inbox *DeliveryInbox, content string, response ProviderResponse) providerHandler {
	return func(_ context.Context, _ providerCall) (ProviderResponse, error) {
		if err := inbox.Admit(context.Background(), SyntheticInput{Content: content}, nil, nil); err != nil {
			t.Errorf("Admit() error = %v", err)
		}
		return response, nil
	}
}

func TestParentLoopHistoryRetainsProviderResponseAndProtectsNewDelivery(t *testing.T) {
	t.Parallel()

	analyzer := &recordingDisplayAnalyzer{}
	_, turn := newPrivacyRuntimeTurn(t, analyzer, "cht_1", "cmpl_1")
	inbox := NewDeliveryInbox(1)
	provider := newFakeProvider([]providerHandler{
		admitDuringProvider(t, inbox, "follow up alice@example.test", ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: "Contact alice@example.test about Din Din"},
			PromptTokens:     10,
			CompletionTokens: 20,
			CostPresent:      true,
		}),
		respondUsage("Second answer for Din Din", 10, 20),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	var mu sync.Mutex
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	var snapshots [][]Message
	request := testRequest("cht_1", testUser("hello"))
	request.ProjectID = trustProjectA
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.DeliveryInbox = inbox
	request.ContextChanged = func(msgs []Message) {
		mu.Lock()
		snapshots = append(snapshots, cloneMessages(msgs))
		mu.Unlock()
	}
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(snapshots) == 0 {
		t.Fatal("ContextChanged never synced the delivery-arrival history")
	}
	sawProviderAssistant := false
	for _, snapshot := range snapshots {
		for _, msg := range snapshot {
			if msg.Role == "assistant" && msg.Content == "Contact alice@example.test about Din Din" {
				sawProviderAssistant = true
			}
		}
	}
	if !sawProviderAssistant {
		t.Fatalf("durable context snapshots = %+v, want untouched assistant content", snapshots)
	}

	done, ok := lastEventOfType(events.Events(), EventAgentTextDone)
	if !ok || done.Payload["text"] != "Second answer for Din Din" {
		t.Fatalf("display text event = %+v, want approved display text preserved", done)
	}
	deltas := eventsOfType(events.Events(), EventAgentTextDelta)
	foundFirstDisplay := false
	for _, delta := range deltas {
		if delta.Payload["delta"] == "Contact alice@example.test about Din Din" {
			foundFirstDisplay = true
		}
	}
	if !foundFirstDisplay {
		t.Fatalf("display deltas = %+v, want first approved display text preserved", deltas)
	}

	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatalf("parent calls = %d, want 2", len(calls))
	}
	var sawResponse, sawDelivery bool
	for _, msg := range calls[1].messages {
		if msg.Role == "assistant" && msg.Content == "Contact alice@example.test about Din Din" {
			sawResponse = true
		}
		if msg.Role == "user" && msg.Content == "follow up [EMAIL_1]" {
			sawDelivery = true
		}
		if msg.Role == "user" && strings.Contains(msg.Content, "alice@example.test") {
			t.Fatal("raw external delivery reached provider")
		}
	}
	if !sawResponse || !sawDelivery {
		t.Fatal("provider response or new protected delivery missing")
	}
	ingressCalls := 0
	for _, text := range analyzer.analyzedTexts() {
		if strings.Contains(text, "Contact alice@example.test about Din Din") || strings.Contains(text, "Second answer for Din Din") {
			t.Fatal("provider output sent to analyzer")
		}
		if text == "follow up alice@example.test" {
			ingressCalls++
		}
	}
	if ingressCalls != 1 {
		t.Fatalf("external delivery analyzed %d times", ingressCalls)
	}
}

func TestParentLoopNeverAnalyzesProviderTextWhenAnalyzerWouldFail(t *testing.T) {
	t.Parallel()

	analyzer := &recordingDisplayAnalyzer{failMarker: "boom@example.test"}
	_, turn := newPrivacyRuntimeTurn(t, analyzer, "cht_1", "cmpl_1")
	inbox := NewDeliveryInbox(1)
	provider := newFakeProvider([]providerHandler{
		admitDuringProvider(t, inbox, "follow up", ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: "Contact boom@example.test"},
			PromptTokens:     10,
			CompletionTokens: 20,
			CostPresent:      true,
		}),
		respondUsage("All done", 10, 20),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	var snapshots [][]Message
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	request := testRequest("cht_1", testUser("hello"))
	request.ProjectID = trustProjectA
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.DeliveryInbox = inbox
	request.ContextChanged = func(msgs []Message) {
		snapshots = append(snapshots, cloneMessages(msgs))
	}
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	if len(snapshots) == 0 {
		t.Fatal("ContextChanged never synced the delivery-arrival history")
	}
	last := snapshots[len(snapshots)-1]
	if len(last) < 2 || last[len(last)-2].Role != "assistant" || last[len(last)-2].Content != "Contact boom@example.test" {
		t.Fatalf("local history lost the provider output: %+v", last)
	}
	foundDisplay := false
	for _, delta := range eventsOfType(events.Events(), EventAgentTextDelta) {
		if delta.Payload["delta"] == "Contact boom@example.test" {
			foundDisplay = true
		}
	}
	if !foundDisplay {
		t.Fatalf("display deltas = %+v, want valid display unchanged", eventsOfType(events.Events(), EventAgentTextDelta))
	}
	if len(provider.ParentCalls()) != 2 {
		t.Fatal("provider output caused continuation failure")
	}
	for _, text := range analyzer.analyzedTexts() {
		if strings.Contains(text, "boom@example.test") {
			t.Fatal("provider output sent to analyzer")
		}
	}
}

func TestParentLoopBlocksResendWithUnknownPlaceholder(t *testing.T) {
	t.Parallel()

	_, turn := newPrivacyRuntimeTurn(t, &recordingDisplayAnalyzer{}, "cht_1", "cmpl_1")
	inbox := NewDeliveryInbox(1)
	displayContent := "Header [wide_header_1] contact [EMAIL_999] tail [EMAIL_1"
	provider := newFakeProvider([]providerHandler{
		admitDuringProvider(t, inbox, "follow up", ProviderResponse{
			Message:          AssistantMessage{Role: "assistant", Content: displayContent},
			PromptTokens:     10,
			CompletionTokens: 20,
			CostPresent:      true,
		}),
		respondUsage("All done", 10, 20),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil)), defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	var snapshots [][]Message
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	request := testRequest("cht_1", testUser("hello"))
	request.ProjectID = trustProjectA
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.DeliveryInbox = inbox
	request.ContextChanged = func(msgs []Message) {
		snapshots = append(snapshots, cloneMessages(msgs))
	}
	var events EventBuffer
	completion, err := runtime.ExecuteTurn(context.Background(), request, &events)
	if !errors.Is(err, ErrPrivacyBoundary) || completion.Status != StatusFailed {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	if len(snapshots) != 0 {
		t.Fatal("invalid provider text reached durable history")
	}
	for _, delta := range eventsOfType(events.Events(), EventAgentTextDelta) {
		if delta.Payload["delta"] == displayContent {
			t.Fatal("invalid provider text was displayed")
		}
	}
	if len(provider.ParentCalls()) != 1 {
		t.Fatal("invalid provider response continued")
	}
}

func TestParentLoopApprovedToolDurableHistoryProtectsSeparateCopy(t *testing.T) {
	t.Parallel()

	analyzer := &recordingDisplayAnalyzer{}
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

	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "get_counterparty_info"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, clientToolCall("call_12345678901234567890", "get_counterparty_info", `{"name":"Din Din","limit":20,"offset":0}`)),
		respondUsage("Done for Din Din", 10, 20),
	}, nil)
	runtime := newTestRuntime(resolver, provider)
	if err := runtime.SetApprovedBudgetMindProjectID(trustProjectA); err != nil {
		t.Fatal(err)
	}
	def := clientToolDef("get_counterparty_info", time.Hour)
	def.PII = clienttools.PIIPolicy{Input: clienttools.PIIFields{"/name": clienttools.PIIRequired}, Output: clienttools.PIIFields{"/found": clienttools.PIIRequired}}
	runtime.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{def}})
	signer := &privacySigningCapture{}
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

	reqEvent := waitForEvent(t, buf, EventAgentToolRequest)
	args, ok := reqEvent.Payload["args"].(map[string]any)
	if !ok || args["name"] != "Din Din" || args["limit"] != float64(20) {
		t.Fatalf("signed/display tool request args = %+v, want original approved arguments", reqEvent.Payload)
	}
	callID, _ := reqEvent.Payload["call_id"].(string)
	if err := broker.Resolve(callID, `{"found":"Din Din"}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn never completed after Resolve")
	}
	if runErr != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, runErr)
	}

	if !strings.Contains(signer.payload, `"name":"Din Din"`) || !strings.Contains(signer.payload, `"limit":20`) {
		t.Fatalf("signed payload = %q, want original approved arguments preserved", signer.payload)
	}
	if strings.Contains(signer.payload, "call_12345678901234567890") {
		t.Fatalf("signed payload leaked provider id: %q", signer.payload)
	}
	for _, text := range analyzer.analyzedTexts() {
		if text == `{"name":"Din Din","limit":20,"offset":0}` || text == "call_12345678901234567890" {
			t.Fatalf("analyzer called on signed wire arguments or provider id: %q", text)
		}
	}

	foundPersistedCall := false
	for _, msg := range persisted {
		for _, call := range msg.ToolCalls {
			if strings.Contains(call.Arguments, "Din Din") {
				t.Fatalf("persisted tool call leaked signed original: %+v", msg)
			}
			if call.ID == "call_12345678901234567890" {
				t.Fatalf("persisted tool call leaked provider id: %+v", msg)
			}
			if strings.Contains(call.Arguments, "[ORG_1]") && strings.Contains(call.Arguments, `"limit":20`) && strings.Contains(call.Arguments, `"offset":0`) {
				foundPersistedCall = true
			}
		}
		if msg.Role == "tool" && strings.Contains(msg.Content, "Din Din") {
			t.Fatalf("persisted tool result leaked original: %+v", msg)
		}
		if msg.ToolCallID == "call_12345678901234567890" {
			t.Fatalf("persisted tool result leaked provider id: %+v", msg)
		}
	}
	if !foundPersistedCall {
		t.Fatalf("persisted history = %+v, want protected call with paging preserved", persisted)
	}

	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatalf("parent calls = %d, want 2", len(calls))
	}
	asst := lastAssistantMessage(calls[1])
	if asst == nil || len(asst.ToolCalls) != 1 {
		t.Fatalf("second leg assistant = %+v, want echoed tool call", asst)
	}
	secondArgs := asst.ToolCalls[0].Arguments
	if strings.Contains(secondArgs, "Din Din") || !strings.Contains(secondArgs, "[ORG_1]") || !strings.Contains(secondArgs, `"limit":20`) || !strings.Contains(secondArgs, `"offset":0`) {
		t.Fatalf("second leg tool call = %s, want protected copy with paging preserved", secondArgs)
	}
	tools := toolMessages(calls[1])
	if len(tools) != 1 || tools[0].ToolCallID != asst.ToolCalls[0].ID || asst.ToolCalls[0].ID == "call_12345678901234567890" || !strings.Contains(tools[0].Content, "[ORG_1]") || strings.Contains(tools[0].Content, "Din Din") {
		t.Fatalf("second leg tool result = %+v, want protected result linked by opaque token", tools)
	}
	if _, err := validateOpaqueCorrelationToken(asst.ToolCalls[0].ID); err != nil {
		t.Fatalf("second leg tool call id = %q, want opaque correlation token: %v", asst.ToolCalls[0].ID, err)
	}
	if !strings.Contains(signer.payload, `"name":"Din Din"`) {
		t.Fatalf("signed payload mutated after history protection: %q", signer.payload)
	}
}
