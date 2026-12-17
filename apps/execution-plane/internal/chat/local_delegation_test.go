package chat

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

type ldScriptedProvider struct {
	mu          sync.Mutex
	calls       int
	models      []string
	histories   [][]orchestrator.Message
	delegateTo  string
	delegateMsg string
	background  bool
}

func (p *ldScriptedProvider) Chat(_ context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.calls++
	p.models = append(p.models, model)
	copied := cloneMessages(messages)
	p.histories = append(p.histories, copied)
	p.mu.Unlock()

	hasToolResult := len(copied) > 0 && copied[len(copied)-1].Role == "tool"
	hasDelegateTool := false
	for _, tool := range tools {
		if tool.Name == "delegate_task" {
			hasDelegateTool = true
		}
	}
	if hasToolResult {
		return orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "root final"},
			PromptTokens:     5,
			CompletionTokens: 3,
			CostPresent:      true,
			Model:            model,
		}, nil
	}
	if hasDelegateTool {
		args := map[string]any{"description": "delegate", "prompt": p.delegateMsg, "subagent_type": p.delegateTo}
		if p.background {
			args["background"] = true
		}
		raw, _ := json.Marshal(args)
		return orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_ld_1", Name: "delegate_task", Arguments: string(raw)}}},
			PromptTokens:     5,
			CompletionTokens: 3,
			CostPresent:      true,
			Model:            model,
		}, nil
	}
	return orchestrator.ProviderResponse{
		Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "project child result"},
		PromptTokens:     5,
		CompletionTokens: 3,
		CostPresent:      true,
		Model:            model,
	}, nil
}

func (p *ldScriptedProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *ldScriptedProvider) Models() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.models...)
}

func (p *ldScriptedProvider) Histories() [][]orchestrator.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([][]orchestrator.Message, len(p.histories))
	for i, history := range p.histories {
		out[i] = cloneMessages(history)
	}
	return out
}

type ldFakeCallback struct {
	mu      sync.Mutex
	calls   []orchestrator.LocalDelegationAssignment
	result  orchestrator.LocalDelegationResult
	err     error
	block   chan struct{}
	entered chan struct{}
	once    sync.Once
}

func (f *ldFakeCallback) Assign(ctx context.Context, assignment orchestrator.LocalDelegationAssignment) (orchestrator.LocalDelegationResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, assignment)
	result, err, block := f.result, f.err, f.block
	f.mu.Unlock()
	if f.entered != nil {
		f.once.Do(func() { close(f.entered) })
	}
	if block != nil {
		select {
		case <-ctx.Done():
			return orchestrator.LocalDelegationResult{}, ctx.Err()
		case <-block:
		}
	}
	if result.Status == "" && err == nil {
		result.Status = orchestrator.LocalDelegationCompletedStatus
	}
	return result, err
}

func (f *ldFakeCallback) recorded() []orchestrator.LocalDelegationAssignment {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]orchestrator.LocalDelegationAssignment(nil), f.calls...)
}

func ldChatTeam() orchestrator.TeamDefinition {
	return localTestTeam(nil,
		orchestrator.Member{
			Agent: orchestrator.AgentDefinition{
				ID:     "agt_localist",
				Name:   "localist",
				Mode:   orchestrator.ModeSubagent,
				Config: map[string]any{orchestrator.PlanModelConfigKey: "gpt-local"},
			},
			Role: "leaf",
		},
		orchestrator.Member{
			Agent: orchestrator.AgentDefinition{ID: "agt_researcher", Name: "researcher", Mode: orchestrator.ModeSubagent},
			Role:  "leaf",
		},
	)
}

func ldDelegation(callback orchestrator.LocalDelegationCallback) *orchestrator.LocalDelegation {
	return &orchestrator.LocalDelegation{Callback: callback, Members: map[string]string{"localist": "gpt-local"}}
}

func TestStartTurnWithLocalDelegationMatched(t *testing.T) {
	t.Parallel()
	provider := &ldScriptedProvider{delegateTo: "localist", delegateMsg: "run locally"}
	billingChecker := &countingBilling{}
	mgr, resolver := newTestManager(t, provider, Config{Billing: billingChecker})
	t.Cleanup(mgr.Close)
	resolver.team = ldChatTeam()
	c := getTestChat(t, mgr)
	callback := &ldFakeCallback{}

	turnID, err := c.StartTurnWithLocalDelegation(testAuthContext(), "please delegate", "exact/root", true, ldDelegation(callback))
	if err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	if turnID == "" || c.TurnID() != turnID {
		t.Fatalf("turnID = %q chat.TurnID() = %q", turnID, c.TurnID())
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if got := billingChecker.CallCount(); got != 1 {
		t.Fatalf("billing admission calls = %d, want 1 (normal project admission)", got)
	}
	calls := callback.recorded()
	if len(calls) != 1 || calls[0].Agent != "localist" || calls[0].Model != "gpt-local" || calls[0].Task != "run locally" {
		t.Fatalf("callback calls = %+v, want one exact assignment", calls)
	}
	if got := provider.CallCount(); got != 2 {
		t.Fatalf("provider calls = %d, want 2 root calls and no child call", got)
	}
	for _, model := range provider.Models() {
		if model != "exact/root" {
			t.Fatalf("provider model = %q, want exact/root for every project call", model)
		}
	}
	histories := provider.Histories()
	foundReceipt := false
	for _, history := range histories {
		for _, message := range history {
			if strings.Contains(message.Content, orchestrator.LocalDelegationCompletedReceipt) {
				foundReceipt = true
			}
		}
	}
	if !foundReceipt {
		t.Fatal("root second call did not receive the completed receipt")
	}
	for _, e := range c.Replay(0) {
		raw, _ := json.Marshal(e.Payload)
		if strings.Contains(string(raw), "gpt-local-result") {
			t.Fatalf("event %s leaked local content: %s", e.Type, raw)
		}
	}
	terminal := waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if usage, ok := terminal.Payload["usage"].(map[string]any); ok {
		if usage["input_tokens"] != 10 || usage["output_tokens"] != 6 {
			t.Fatalf("terminal usage = %v, want root-only 10/6", usage)
		}
	}
}

func TestStartTurnWithLocalDelegationValidationAndBillingDenial(t *testing.T) {
	t.Parallel()
	provider := &ldScriptedProvider{delegateTo: "localist", delegateMsg: "run locally"}
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = ldChatTeam()
	c := getTestChat(t, mgr)

	if _, err := c.StartTurnWithLocalDelegation(testAuthContext(), "hi", "exact/root", true, nil); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("nil delegation error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if _, err := c.StartTurnWithLocalDelegation(testAuthContext(), "hi", "exact/root", true, &orchestrator.LocalDelegation{Members: map[string]string{"localist": "gpt-local"}}); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("nil callback error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if _, err := c.StartTurnWithLocalDelegation(testAuthContext(), "hi", " ", true, ldDelegation(&ldFakeCallback{})); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("blank exact model error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if _, err := c.StartTurnWithLocalDelegation(testAuthContext(), " ", "exact/root", true, ldDelegation(&ldFakeCallback{})); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("blank message error = %v, want ErrInvalidMessage", err)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0 after validation failures", got)
	}

	mgr.cfg.Billing = &fakeAdmissionChecker{err: &billing.DenialError{
		Code:   "billing_wallet_insufficient",
		Notice: billing.Notice{ID: billingNoticeID, Type: "billing.credit_exhausted", Reason: "credit_exhausted", Scope: "company", Currency: "EUR"},
	}}
	callback := &ldFakeCallback{}
	_, err := c.StartTurnWithLocalDelegation(testAuthContext(), "please delegate", "exact/root", true, ldDelegation(callback))
	var denied *BillingDenied
	if !errors.As(err, &denied) {
		t.Fatalf("billing denial error = %v, want BillingDenied before assignment", err)
	}
	if got := callback.recorded(); len(got) != 0 {
		t.Fatalf("callback calls = %+v, want 0 disclosures after denial", got)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0 after denial", got)
	}
}

func TestLocalDelegationTurnRejectsAllSteerSyntheticDeliverAndToolOutput(t *testing.T) {
	t.Parallel()
	provider := &ldScriptedProvider{delegateTo: "localist", delegateMsg: "run locally"}
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = ldChatTeam()
	c := getTestChat(t, mgr)
	release := make(chan struct{})
	callback := &ldFakeCallback{block: release, entered: make(chan struct{})}

	turnID, err := c.StartTurnWithLocalDelegation(testAuthContext(), "please delegate", "exact/root", true, ldDelegation(callback))
	if err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	select {
	case <-callback.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("callback was not entered")
	}
	foreignKey := "key_foreign_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	if err := c.SteerTurn("FOREIGN STEER", "", foreignKey); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("foreign SteerTurn() error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.SteerTurn("same key steer", "", testAPIKeyID); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("same-key SteerTurn() error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if _, err := c.Deliver(testAuthContext(), Delivery{EventID: "evt_ld_blocked", OriginTurnID: turnID, TaskID: "task_ld", Status: "completed", Output: "foreign output"}); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("same-key Deliver() error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.ResolveClientTool("tc_bogus", "foreign output", false, testAPIKeyID); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("same-key ResolveClientTool() error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.ResolveClientToolWithTurnProof("tc_bogus", "foreign output", false, foreignKey, "unbound-proof-value-0123456789abcd"); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("foreign ResolveClientToolWithTurnProof() error = %v, want ErrLocalDelegationUnavailable", err)
	}
	c.mu.Lock()
	queued := len(c.deliveryQueue)
	c.mu.Unlock()
	if queued != 0 {
		t.Fatalf("delivery queue = %d, want 0 blocked deliveries queued", queued)
	}
	callbacks := 0
	_, injected, err := c.DeliverSynthetic(testAuthContext(), "FOREIGN SYNTHETIC", DeliveryOptions{Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
		callbacks++
		return nil
	}})
	if injected || !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("DeliverSynthetic() injected=%v error=%v, want false/ErrLocalDelegationUnavailable", injected, err)
	}
	if callbacks != 0 {
		t.Fatalf("synthetic admission callbacks = %d, want 0", callbacks)
	}
	close(release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnSteered && e.Payload["text"] == "FOREIGN STEER" {
			t.Fatal("foreign steer was emitted")
		}
		if e.Type == orchestrator.EventTurnSteered && e.Payload["text"] == "same key steer" {
			t.Fatal("same-key steer was emitted")
		}
	}
	if err := c.SteerTurn("after completion", "", testAPIKeyID); !errors.Is(err, ErrNoTurnInProgress) {
		t.Fatalf("SteerTurn() after completion error = %v, want ErrNoTurnInProgress", err)
	}
}

func TestLocalDelegationForeignTurnCannotUseClientChild(t *testing.T) {
	t.Parallel()
	provider := &ldScriptedProvider{delegateTo: "localist", delegateMsg: "run locally"}
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = ldChatTeam()
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "ordinary delegate"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if got := provider.CallCount(); got != 2 {
		t.Fatalf("provider calls = %d, want 2 root calls and no server child call", got)
	}
	foundUnavailable := false
	for _, history := range provider.Histories() {
		for _, message := range history {
			if strings.Contains(message.Content, "client_inference_unavailable") {
				foundUnavailable = true
			}
		}
	}
	if !foundUnavailable {
		t.Fatal("ordinary turn root did not receive client_inference_unavailable for the client child")
	}

	_, injected, err := c.DeliverSynthetic(testAuthContext(), "cron delegate", DeliveryOptions{Source: "cron"})
	if err != nil || injected {
		t.Fatalf("DeliverSynthetic() injected=%v error=%v, want a new ordinary turn", injected, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		terminalCount := 0
		for _, e := range c.Replay(0) {
			if e.Type == orchestrator.EventTurnCompleted {
				terminalCount++
			}
		}
		if terminalCount >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("synthetic turn never completed")
		}
		time.Sleep(2 * time.Millisecond)
	}
	if got := provider.CallCount(); got != 4 {
		t.Fatalf("provider calls after synthetic turn = %d, want 4 root calls and no child call", got)
	}
}

func TestLocalDelegationDisconnectContextDoesNotCancelTurn(t *testing.T) {
	t.Parallel()
	provider := &ldScriptedProvider{delegateTo: "localist", delegateMsg: "run locally"}
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = ldChatTeam()
	c := getTestChat(t, mgr)
	release := make(chan struct{})
	callback := &ldFakeCallback{block: release, entered: make(chan struct{})}
	ctx, cancel := context.WithCancel(testAuthContext())

	if _, err := c.StartTurnWithLocalDelegation(ctx, "please delegate", "exact/root", true, ldDelegation(callback)); err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	select {
	case <-callback.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("callback was not entered")
	}
	cancel()
	time.Sleep(20 * time.Millisecond)
	close(release)
	terminal := waitForEventType(t, c, orchestrator.EventTurnCompleted)
	_ = terminal
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnCancelled {
			t.Fatal("turn was cancelled by the initiating context; disconnect must not cancel a project turn")
		}
	}
}

func TestLocalDelegationBackgroundAndProjectChildAtChatLevel(t *testing.T) {
	t.Parallel()
	provider := &ldScriptedProvider{delegateTo: "localist", delegateMsg: "run locally", background: true}
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = ldChatTeam()
	c := getTestChat(t, mgr)
	callback := &ldFakeCallback{}
	if _, err := c.StartTurnWithLocalDelegation(testAuthContext(), "please delegate", "exact/root", true, ldDelegation(callback)); err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if got := callback.recorded(); len(got) != 0 {
		t.Fatalf("callback calls = %+v, want 0 for background delegation", got)
	}

	provider2 := &ldScriptedProvider{delegateTo: "researcher", delegateMsg: "search remotely"}
	mgr2, resolver2 := newTestManager(t, provider2, DefaultConfig())
	t.Cleanup(mgr2.Close)
	resolver2.team = ldChatTeam()
	c2 := getTestChat(t, mgr2)
	callback2 := &ldFakeCallback{}
	if _, err := c2.StartTurnWithLocalDelegation(testAuthContext(), "please delegate", "exact/root", true, ldDelegation(callback2)); err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	waitForEventType(t, c2, orchestrator.EventTurnCompleted)
	if got := callback2.recorded(); len(got) != 0 {
		t.Fatalf("callback calls = %+v, want 0 for a project child", got)
	}
	if got := provider2.CallCount(); got != 3 {
		t.Fatalf("provider calls = %d, want root+child+root (3)", got)
	}
}

func ldPlanRootChatTeam(rootModel string) orchestrator.TeamDefinition {
	team := ldChatTeam()
	team.Orchestrator.Config = map[string]any{orchestrator.PlanModelConfigKey: "gpt-plan-root"}
	team.Orchestrator.Model = rootModel
	return team
}

func TestLocalDelegationPlanRootExplicitModelSupersedesBeforeBilling(t *testing.T) {
	t.Parallel()
	provider := &ldScriptedProvider{delegateTo: "localist", delegateMsg: "run locally"}
	billingChecker := &countingBilling{}
	mgr, resolver := newTestManager(t, provider, Config{Billing: billingChecker})
	t.Cleanup(mgr.Close)
	resolver.team = ldPlanRootChatTeam("")
	c := getTestChat(t, mgr)
	callback := &ldFakeCallback{}
	if _, err := c.StartTurnWithLocalDelegation(testAuthContext(), "please delegate", "exact/root", true, ldDelegation(callback)); err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if got := billingChecker.CallCount(); got != 1 {
		t.Fatalf("billing admission calls = %d, want 1", got)
	}
	for _, model := range provider.Models() {
		if model != "exact/root" {
			t.Fatalf("provider model = %q, want exact/root superseding the plan root", model)
		}
	}
	if got := callback.recorded(); len(got) != 1 {
		t.Fatalf("callback calls = %+v, want 1", got)
	}
}

func TestLocalDelegationPlanRootOmittedModelWithoutConfiguredFailsBeforeBilling(t *testing.T) {
	t.Parallel()
	provider := &ldScriptedProvider{delegateTo: "localist", delegateMsg: "run locally"}
	billingChecker := &countingBilling{}
	mgr, resolver := newTestManager(t, provider, Config{Billing: billingChecker})
	t.Cleanup(mgr.Close)
	resolver.team = ldPlanRootChatTeam("")
	c := getTestChat(t, mgr)
	callback := &ldFakeCallback{}
	_, err := c.StartTurnWithLocalDelegation(testAuthContext(), "please delegate", "", false, ldDelegation(callback))
	if !errors.Is(err, orchestrator.ErrStrictModelUnavailable) {
		t.Fatalf("omitted model error = %v, want ErrStrictModelUnavailable", err)
	}
	if got := billingChecker.CallCount(); got != 0 {
		t.Fatalf("billing admission calls = %d, want 0 before model failure", got)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
	if got := callback.recorded(); len(got) != 0 {
		t.Fatalf("callback calls = %+v, want 0", got)
	}
	if err := c.StartTurn(testAuthContext(), "ordinary after rejection"); err != nil {
		t.Fatalf("ordinary StartTurn() after rejection error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnFailed)
}

func TestLocalDelegationPlanRootOmittedModelUsesConfiguredStrictModel(t *testing.T) {
	t.Parallel()
	provider := &ldScriptedProvider{delegateTo: "localist", delegateMsg: "run locally"}
	billingChecker := &countingBilling{}
	resolver := &strictChatResolver{fakeResolver: fakeResolver{team: ldPlanRootChatTeam("configured/root"), model: testModel}, available: true}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	mgr := NewManager(rt, resolver, Config{Billing: billingChecker})
	t.Cleanup(mgr.Close)
	c := getTestChat(t, mgr)
	callback := &ldFakeCallback{}
	if _, err := c.StartTurnWithLocalDelegation(testAuthContext(), "please delegate", "", false, ldDelegation(callback)); err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if got := billingChecker.CallCount(); got != 1 {
		t.Fatalf("billing admission calls = %d, want 1", got)
	}
	for _, model := range provider.Models() {
		if model != "configured/root" {
			t.Fatalf("provider model = %q, want configured/root", model)
		}
	}
	if got := callback.recorded(); len(got) != 1 {
		t.Fatalf("callback calls = %+v, want 1", got)
	}
}

func ldClientToolChat(t *testing.T, provider orchestrator.Provider) *Chat {
	t.Helper()
	team := ldChatTeam()
	team.Orchestrator.ExternalToolsEnabled = []orchestrator.ToolSpec{{Name: "send_email"}}
	resolver := &fakeResolver{team: team, model: testModel}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetClientToolsRegistry(&chatFakeRegistry{defs: []clienttools.Definition{sendEmailDef(time.Hour)}})
	mgr := NewManager(rt, resolver, Config{RequestSigner: chatTestSigner{}})
	t.Cleanup(mgr.Close)
	return getTestChat(t, mgr)
}

func TestLocalDelegationClientToolOutputRequiresBoundTurnProof(t *testing.T) {
	t.Parallel()
	provider := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("ok"), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(releaseProvider)
	c := ldClientToolChat(t, provider)
	proof := "initiating-client-turn-proof-0123456789"
	delegation := ldDelegation(&ldFakeCallback{})
	delegation.TurnProofHash = sha256.Sum256([]byte(proof))
	delegation.TurnProofBound = true
	turnID, err := c.StartTurnWithLocalDelegation(testAuthContext(), "send it", "exact/root", true, delegation)
	if err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	req := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	callID, _ := req.Payload["call_id"].(string)
	if callID == "" {
		t.Fatal("tool request has no call_id")
	}
	foreignKey := "key_foreign_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	if err := c.ResolveClientTool(callID, `{"sent":true}`, false, testAPIKeyID); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("same-key tool output without proof error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.ResolveClientToolWithTurnProof(callID, `{"sent":true}`, false, foreignKey, "wrong-proof-value-0123456789abcdef"); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("foreign tool output with wrong proof error = %v, want ErrLocalDelegationUnavailable", err)
	}
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventAgentToolResult {
			t.Fatal("rejected tool output resolved the pending call")
		}
	}
	if err := c.ResolveClientToolWithTurnProof(callID, `{"sent":true}`, false, foreignKey, proof); err != nil {
		t.Fatalf("bound proof tool output error = %v, want nil", err)
	}
	waitForEventType(t, c, orchestrator.EventAgentToolResult)
	releaseProvider()
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if err := c.ResolveClientToolWithTurnProof(callID, "late", false, foreignKey, proof); !errors.Is(err, ErrClientToolNotFound) {
		t.Fatalf("tool output after completion error = %v, want ErrClientToolNotFound", err)
	}
	_ = turnID
}

func TestLocalOperationProjectChildClientToolOutputRequiresTurnProof(t *testing.T) {
	t.Parallel()
	provider := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("reviewed"), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(releaseProvider)
	researcher := orchestrator.Member{
		Agent: orchestrator.AgentDefinition{
			ID:                   "agt_researcher",
			Name:                 "researcher",
			Mode:                 orchestrator.ModeSubagent,
			Model:                "model_test",
			ExternalToolsEnabled: []orchestrator.ToolSpec{{Name: "send_email"}},
		},
		Role: "leaf",
	}
	resolver := &fakeResolver{team: localTestTeam(nil, researcher), model: testModel}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetClientToolsRegistry(&chatFakeRegistry{defs: []clienttools.Definition{sendEmailDef(time.Hour)}})
	mgr := NewManager(rt, resolver, Config{RequestSigner: chatTestSigner{}})
	t.Cleanup(mgr.Close)
	c := getTestChat(t, mgr)
	if _, err := c.StartLocalOperationTurn(testAuthContext(), orchestrator.LocalOperation{
		Tool:           "delegate_task",
		Arguments:      json.RawMessage(`{"description":"Review","prompt":"review locally","subagent_type":"researcher"}`),
		ExpectedSource: "project",
		ExpectedModel:  "model_test",
	}, localOperationTestProofHash(), true); err != nil {
		t.Fatalf("StartLocalOperationTurn() error = %v", err)
	}
	req := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	callID, _ := req.Payload["call_id"].(string)
	if callID == "" {
		t.Fatal("tool request has no call_id")
	}
	if err := c.ResolveClientTool(callID, `{"sent":true}`, false, testAPIKeyID); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("shared-key tool output without proof error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.ResolveClientToolWithTurnProof(callID, `{"sent":true}`, false, testAPIKeyID, "wrong-proof-value-0123456789abcdef"); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("tool output with wrong proof error = %v, want ErrLocalDelegationUnavailable", err)
	}
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventAgentToolResult {
			t.Fatal("rejected tool output consumed the pending call")
		}
	}
	if err := c.ResolveClientToolWithTurnProof(callID, `{"sent":true}`, false, testAPIKeyID, localOperationTestProof); err != nil {
		t.Fatalf("authorized tool output error = %v, want nil", err)
	}
	waitForEventType(t, c, orchestrator.EventAgentToolResult)
	releaseProvider()
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if err := c.ResolveClientToolWithTurnProof(callID, "late", false, testAPIKeyID, localOperationTestProof); !errors.Is(err, ErrClientToolNotFound) {
		t.Fatalf("tool output after completion error = %v, want ErrClientToolNotFound", err)
	}
	for _, e := range c.Replay(0) {
		raw, _ := json.Marshal(e.Payload)
		if strings.Contains(string(raw), localOperationTestProof) {
			t.Fatalf("event %s leaked the turn proof", e.Type)
		}
	}
}

func TestRevokeLocalDelegationTurnProofClearsAuthorizationUntilTurnEnd(t *testing.T) {
	t.Parallel()
	provider := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("ok"), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(releaseProvider)
	c := ldClientToolChat(t, provider)
	proof := "initiating-client-turn-proof-0123456789"
	delegation := ldDelegation(&ldFakeCallback{})
	delegation.TurnProofHash = sha256.Sum256([]byte(proof))
	delegation.TurnProofBound = true
	turnID, err := c.StartTurnWithLocalDelegation(testAuthContext(), "send it", "exact/root", true, delegation)
	if err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	req := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	callID, _ := req.Payload["call_id"].(string)
	c.RevokeLocalDelegationTurnProof("")
	c.RevokeLocalDelegationTurnProof("cmpl_other_turn")
	c.mu.Lock()
	bound := c.turnProofBound
	c.mu.Unlock()
	if !bound {
		t.Fatal("empty or foreign revocation cleared the bound proof")
	}
	c.RevokeLocalDelegationTurnProof(turnID)
	if err := c.ResolveClientToolWithTurnProof(callID, `{"sent":true}`, false, testAPIKeyID, proof); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("tool output after revocation error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.SteerTurn("still guarded", "", testAPIKeyID); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("SteerTurn() after proof revocation error = %v, want ErrLocalDelegationUnavailable until turn end", err)
	}
	c.mu.Lock()
	bound = c.turnProofBound
	guarded := c.turnLocalDelegation
	c.mu.Unlock()
	if bound || !guarded {
		t.Fatalf("after revocation proofBound=%v localDelegation=%v, want proof cleared and guard retained", bound, guarded)
	}
	if err := c.CancelTurn(testAPIKeyID); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCancelled)
	c.RevokeLocalDelegationTurnProof(turnID)
}

func TestLocalDelegationClientToolOutputRejectedWhenProofUnbound(t *testing.T) {
	t.Parallel()
	provider := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("ok"), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(releaseProvider)
	c := ldClientToolChat(t, provider)
	if _, err := c.StartTurnWithLocalDelegation(testAuthContext(), "send it", "exact/root", true, ldDelegation(&ldFakeCallback{})); err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	req := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	callID, _ := req.Payload["call_id"].(string)
	if err := c.ResolveClientToolWithTurnProof(callID, `{"sent":true}`, false, testAPIKeyID, "initiating-client-turn-proof-0123456789"); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("unbound turn tool output error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.CancelTurn(testAPIKeyID); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCancelled)
}

func TestOverlappingDetachedBrokerResolvesWithOwnOriginDuringBoundTurn(t *testing.T) {
	t.Parallel()
	provider := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("ok"), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(releaseProvider)
	c := ldClientToolChat(t, provider)
	execution, err := c.startDetached(testAuthContext(), orchestrator.DetachedTask{TaskID: "task_detached_origin", OriginTurnID: "cmpl_origin_ordinary", Description: "detached child", AgentName: "researcher"})
	if err != nil {
		t.Fatalf("startDetached() error = %v", err)
	}
	if execution.Broker == nil {
		t.Fatal("detached broker is nil")
	}
	execution.Broker.Register("tc_detached_call_1", "task_detached_origin", "send_email", time.Now().Add(time.Hour))
	execution.Broker.Register("tc_detached_call_2", "task_detached_origin", "send_email", time.Now().Add(time.Hour))

	proof := "initiating-client-turn-proof-0123456789"
	delegation := ldDelegation(&ldFakeCallback{})
	delegation.TurnProofHash = sha256.Sum256([]byte(proof))
	delegation.TurnProofBound = true
	if _, err := c.StartTurnWithLocalDelegation(testAuthContext(), "send it", "exact/root", true, delegation); err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	req := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	activeCallID, _ := req.Payload["call_id"].(string)
	if activeCallID == "" {
		t.Fatal("active tool request has no call_id")
	}
	if err := c.ResolveClientTool("tc_detached_call_1", `{"sent":true}`, false, testAPIKeyID); err != nil {
		t.Fatalf("detached tool output during a bound turn error = %v, want nil from its own origin ownership", err)
	}
	if err := c.ResolveClientTool(activeCallID, `{"sent":true}`, false, testAPIKeyID); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("active tool output without proof error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.ResolveClientToolWithTurnProof(activeCallID, `{"sent":true}`, false, testAPIKeyID, "wrong-proof-value-0123456789abcdef"); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("active tool output with wrong proof error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.ResolveClientToolWithTurnProof(activeCallID, `{"sent":true}`, false, testAPIKeyID, proof); err != nil {
		t.Fatalf("active tool output with the bound proof error = %v, want nil", err)
	}
	waitForEventType(t, c, orchestrator.EventAgentToolResult)
	releaseProvider()
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if err := c.ResolveClientTool("tc_detached_call_2", `{"sent":true}`, false, testAPIKeyID); err != nil {
		t.Fatalf("detached tool output after the bound turn error = %v, want nil from its own origin ownership", err)
	}
	if err := c.ResolveClientToolWithTurnProof(activeCallID, "late", false, testAPIKeyID, proof); !errors.Is(err, ErrClientToolNotFound) {
		t.Fatalf("active tool output after completion error = %v, want ErrClientToolNotFound", err)
	}
}

func TestBoundOriginDetachedBrokerProofEndsWithOriginTurn(t *testing.T) {
	t.Parallel()
	provider := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("ok"), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(releaseProvider)
	c := ldClientToolChat(t, provider)
	proof := "initiating-client-turn-proof-0123456789"
	delegation := ldDelegation(&ldFakeCallback{})
	delegation.TurnProofHash = sha256.Sum256([]byte(proof))
	delegation.TurnProofBound = true
	turnID, err := c.StartTurnWithLocalDelegation(testAuthContext(), "send it", "exact/root", true, delegation)
	if err != nil {
		t.Fatalf("StartTurnWithLocalDelegation() error = %v", err)
	}
	execution, err := c.startDetached(testAuthContext(), orchestrator.DetachedTask{TaskID: "task_bound_detached", OriginTurnID: turnID, Description: "bound detached child", AgentName: "researcher"})
	if err != nil {
		t.Fatalf("startDetached() error = %v", err)
	}
	execution.Broker.Register("tc_bound_detached_1", "task_bound_detached", "send_email", time.Now().Add(time.Hour))
	execution.Broker.Register("tc_bound_detached_2", "task_bound_detached", "send_email", time.Now().Add(time.Hour))
	if err := c.ResolveClientTool("tc_bound_detached_1", `{"sent":true}`, false, testAPIKeyID); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("bound-origin detached output without proof error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.ResolveClientToolWithTurnProof("tc_bound_detached_1", `{"sent":true}`, false, testAPIKeyID, proof); err != nil {
		t.Fatalf("bound-origin detached output with proof error = %v, want nil", err)
	}
	req := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	activeCallID, _ := req.Payload["call_id"].(string)
	if err := c.ResolveClientToolWithTurnProof(activeCallID, `{"sent":true}`, false, testAPIKeyID, proof); err != nil {
		t.Fatalf("active tool output with the bound proof error = %v, want nil", err)
	}
	waitForEventType(t, c, orchestrator.EventAgentToolResult)
	releaseProvider()
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if err := c.ResolveClientToolWithTurnProof("tc_bound_detached_2", `{"sent":true}`, false, testAPIKeyID, proof); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("bound-origin detached output after origin turn end error = %v, want ErrLocalDelegationUnavailable", err)
	}
}

func TestClientToolCallAuthorizedLockedOwners(t *testing.T) {
	t.Parallel()
	provider := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("ok"), release: make(chan struct{})}
	c := ldClientToolChat(t, provider)
	proof := "initiating-client-turn-proof-0123456789"
	proofHash := sha256.Sum256([]byte(proof))
	activeBroker := clienttools.NewBroker(nil, "cmpl_active")
	detachedBroker := clienttools.NewBroker(nil, "task_detached")

	c.mu.Lock()
	c.broker = activeBroker
	c.turnInProgress = true
	c.currentTurnID = "cmpl_active"
	c.turnLocalDelegation = true
	c.turnProofBound = true
	c.turnProofHash = proofHash
	authorized, gone := c.clientToolCallAuthorizedLocked(nil, activeBroker, "")
	if authorized || gone {
		t.Fatalf("active bound owner without proof = %v/%v, want denied but present", authorized, gone)
	}
	authorized, gone = c.clientToolCallAuthorizedLocked(nil, activeBroker, proof)
	if !authorized || gone {
		t.Fatalf("active bound owner with proof = %v/%v, want authorized and present", authorized, gone)
	}
	authorized, gone = c.clientToolCallAuthorizedLocked(nil, detachedBroker, proof)
	if authorized || !gone {
		t.Fatalf("stale active broker = %v/%v, want gone", authorized, gone)
	}
	c.terminalDone = true
	authorized, gone = c.clientToolCallAuthorizedLocked(nil, activeBroker, proof)
	if authorized || !gone {
		t.Fatalf("terminal active broker = %v/%v, want gone", authorized, gone)
	}
	c.terminalDone = false
	c.turnLocalDelegation = false
	c.turnLocalOperation = false
	c.turnProofBound = false
	c.turnProofHash = [sha256.Size]byte{}
	authorized, gone = c.clientToolCallAuthorizedLocked(nil, activeBroker, "")
	if !authorized || gone {
		t.Fatalf("ordinary active owner = %v/%v, want authorized and present", authorized, gone)
	}

	ordinary := &taskRecord{TaskSnapshot: TaskSnapshot{Status: "running"}, broker: detachedBroker}
	authorized, gone = c.clientToolCallAuthorizedLocked(ordinary, detachedBroker, "")
	if !authorized || gone {
		t.Fatalf("ordinary detached owner = %v/%v, want authorized and present", authorized, gone)
	}
	bound := &taskRecord{TaskSnapshot: TaskSnapshot{Status: "running"}, broker: detachedBroker, turnProofRequired: true, turnProofBound: true, turnProofHash: proofHash}
	authorized, gone = c.clientToolCallAuthorizedLocked(bound, detachedBroker, "")
	if authorized || gone {
		t.Fatalf("bound detached owner without proof = %v/%v, want denied but present", authorized, gone)
	}
	authorized, gone = c.clientToolCallAuthorizedLocked(bound, detachedBroker, proof)
	if !authorized || gone {
		t.Fatalf("bound detached owner with proof = %v/%v, want authorized and present", authorized, gone)
	}
	bound.turnProofBound = false
	authorized, gone = c.clientToolCallAuthorizedLocked(bound, detachedBroker, proof)
	if authorized || gone {
		t.Fatalf("bound detached owner after proof cleared = %v/%v, want denied but present", authorized, gone)
	}
	completed := &taskRecord{TaskSnapshot: TaskSnapshot{Status: "completed"}, broker: detachedBroker}
	authorized, gone = c.clientToolCallAuthorizedLocked(completed, detachedBroker, "")
	if authorized || !gone {
		t.Fatalf("completed detached owner = %v/%v, want gone", authorized, gone)
	}
	settled := &taskRecord{TaskSnapshot: TaskSnapshot{Status: "running"}, broker: detachedBroker, settled: true}
	authorized, gone = c.clientToolCallAuthorizedLocked(settled, detachedBroker, "")
	if authorized || !gone {
		t.Fatalf("settled detached owner = %v/%v, want gone", authorized, gone)
	}
	c.clearTaskProofsLocked("")
	c.mu.Unlock()
}

func TestResolveClientToolSkipsSettledDetachedOwner(t *testing.T) {
	t.Parallel()
	provider := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("ok"), release: make(chan struct{})}
	c := ldClientToolChat(t, provider)
	execution, err := c.startDetached(testAuthContext(), orchestrator.DetachedTask{TaskID: "task_settled_owner", OriginTurnID: "cmpl_origin_ordinary", Description: "settled child", AgentName: "researcher"})
	if err != nil {
		t.Fatalf("startDetached() error = %v", err)
	}
	execution.Broker.Register("tc_settled_call", "task_settled_owner", "send_email", time.Now().Add(time.Hour))
	c.mu.Lock()
	c.tasks["task_settled_owner"].Status = "completed"
	c.mu.Unlock()
	if err := c.ResolveClientTool("tc_settled_call", `{"sent":true}`, false, testAPIKeyID); !errors.Is(err, ErrClientToolNotFound) {
		t.Fatalf("settled detached output error = %v, want ErrClientToolNotFound", err)
	}
}
