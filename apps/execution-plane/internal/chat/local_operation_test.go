package chat

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

const localOperationTestProof = "initiating-client-turn-proof-0123456789"

func localOperationTestProofHash() [sha256.Size]byte {
	return sha256.Sum256([]byte(localOperationTestProof))
}

func localTestTeam(perms orchestrator.PermissionSet, members ...orchestrator.Member) orchestrator.TeamDefinition {
	return orchestrator.TeamDefinition{
		ID:   testTeamID,
		Name: "Test team",
		Orchestrator: orchestrator.AgentDefinition{
			ID:          "agt_o",
			Name:        "orchestrator",
			Mode:        orchestrator.ModePrimary,
			Permissions: perms,
		},
		Members: members,
	}
}

func TestStartLocalOperationCalculatorSkipsRootAdmissionAndProvider(t *testing.T) {
	t.Parallel()
	provider := newOKProvider()
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = localTestTeam(orchestrator.PermissionSet{"calculator": true})
	mgr.cfg.Billing = &fakeAdmissionChecker{err: &billing.DenialError{
		Code:   "billing_wallet_insufficient",
		Notice: billing.Notice{ID: billingNoticeID, Type: "billing.credit_exhausted", Reason: "credit_exhausted", Scope: "company", Currency: "EUR"},
	}}
	c := getTestChat(t, mgr)

	turnID, err := c.StartLocalOperationTurn(testAuthContext(), orchestrator.LocalOperation{
		Tool:      "calculator",
		Arguments: json.RawMessage(`{"expression":"2 + 3 * 4"}`),
	}, localOperationTestProofHash(), true)
	if err != nil {
		t.Fatalf("StartLocalOperationTurn() error = %v, want free tool to skip root admission", err)
	}
	if turnID == "" {
		t.Fatal("turnID is empty")
	}
	done := waitForEventType(t, c, orchestrator.EventAgentTextDone)
	if text, _ := done.Payload["text"].(string); text != "14" {
		t.Fatalf("agent.text.done text = %q, want 14", text)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
}

func localDelegateTestOp(subagentType, source, model string) orchestrator.LocalOperation {
	return orchestrator.LocalOperation{
		Tool:           "delegate_task",
		Arguments:      json.RawMessage(`{"prompt":"Find alpha","subagent_type":"` + subagentType + `"}`),
		ExpectedSource: source,
		ExpectedModel:  model,
	}
}

func TestStartLocalOperationDelegateHonoursBillingAdmission(t *testing.T) {
	t.Parallel()
	provider := newOKProvider()
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = localTestTeam(nil, orchestrator.Member{
		Agent: orchestrator.AgentDefinition{
			ID:    "agt_researcher",
			Name:  "researcher",
			Mode:  orchestrator.ModeSubagent,
			Model: "model_test",
		},
		Role: "leaf",
	})
	mgr.cfg.Billing = &fakeAdmissionChecker{err: &billing.DenialError{
		Code:   "billing_wallet_insufficient",
		Notice: billing.Notice{ID: billingNoticeID, Type: "billing.credit_exhausted", Reason: "credit_exhausted", Scope: "company", Currency: "EUR"},
	}}
	c := getTestChat(t, mgr)

	_, err := c.StartLocalOperationTurn(testAuthContext(), localDelegateTestOp("researcher", "project", "model_test"), localOperationTestProofHash(), true)
	var denied *BillingDenied
	if !errors.As(err, &denied) {
		t.Fatalf("StartLocalOperationTurn() error = %v, want BillingDenied for a billable project child", err)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0 after admission denial", got)
	}
}

func TestStartLocalOperationTurnRejectsClientMemberAndInvalidOp(t *testing.T) {
	t.Parallel()
	provider := newOKProvider()
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = localTestTeam(nil, orchestrator.Member{
		Agent: orchestrator.AgentDefinition{
			ID:     "agt_localist",
			Name:   "localist",
			Mode:   orchestrator.ModeSubagent,
			Config: map[string]any{orchestrator.PlanModelConfigKey: "gpt-local"},
		},
		Role: "leaf",
	})
	c := getTestChat(t, mgr)

	if _, err := c.StartLocalOperationTurn(testAuthContext(), localDelegateTestOp("localist", "client", "gpt-local"), localOperationTestProofHash(), true); !errors.Is(err, ErrLocalClientAssignment) {
		t.Fatalf("client member error = %v, want ErrLocalClientAssignment", err)
	}
	if _, err := c.StartLocalOperationTurn(testAuthContext(), localDelegateTestOp("localist", "project", "model_test"), localOperationTestProofHash(), true); !errors.Is(err, orchestrator.ErrLocalExpectationMismatch) {
		t.Fatalf("wrong-source client delegate error = %v, want ErrLocalExpectationMismatch", err)
	}
	if _, err := c.StartLocalOperationTurn(testAuthContext(), orchestrator.LocalOperation{
		Tool:      "delegate_task",
		Arguments: json.RawMessage(`{"prompt":"run local","subagent_type":"localist"}`),
	}, localOperationTestProofHash(), true); err == nil {
		t.Fatal("missing expected fields: want error, got nil")
	}
	var invalid *orchestrator.LocalOperationError
	if _, err := c.StartLocalOperationTurn(testAuthContext(), orchestrator.LocalOperation{
		Tool:      "execute",
		Arguments: json.RawMessage(`{"code":"x"}`),
	}, localOperationTestProofHash(), true); !errors.As(err, &invalid) {
		t.Fatalf("invalid op error = %v, want LocalOperationError", err)
	}
	resolver.teamErr = errors.New("team unavailable")
	if _, err := c.StartLocalOperationTurn(testAuthContext(), orchestrator.LocalOperation{
		Tool:      "calculator",
		Arguments: json.RawMessage(`{"expression":"1+1"}`),
	}, localOperationTestProofHash(), true); err == nil {
		t.Fatal("team resolution failure: want error, got nil")
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
}

func TestStartLocalOperationDelegateRunsOnlyChildCall(t *testing.T) {
	t.Parallel()
	provider := newOKProvider()
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = localTestTeam(nil, orchestrator.Member{
		Agent: orchestrator.AgentDefinition{
			ID:    "agt_researcher",
			Name:  "researcher",
			Mode:  orchestrator.ModeSubagent,
			Model: "model_test",
		},
		Role: "leaf",
	})
	c := getTestChat(t, mgr)

	if _, err := c.StartLocalOperationTurn(testAuthContext(), orchestrator.LocalOperation{
		Tool:           "delegate_task",
		Arguments:      json.RawMessage(`{"description":"Lookup","prompt":"Find alpha now","subagent_type":"researcher"}`),
		ExpectedSource: "project",
		ExpectedModel:  "model_test",
	}, localOperationTestProofHash(), true); err != nil {
		t.Fatalf("StartLocalOperationTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if got := provider.CallCount(); got != 1 {
		t.Fatalf("provider calls = %d, want exactly one child call and no root call", got)
	}
	messages := provider.RecordedMessages()
	if len(messages) != 1 {
		t.Fatalf("recorded provider calls = %d, want 1", len(messages))
	}
	foundPrompt := false
	for _, message := range messages[0] {
		if message.Role == "user" && message.Content == "Find alpha now" {
			foundPrompt = true
		}
		if message.Content == "local-operation:delegate_task" {
			t.Fatalf("child received the synthetic local-operation label as context: %+v", messages[0])
		}
	}
	if !foundPrompt {
		t.Fatalf("child messages = %+v, want exact delegated prompt", messages[0])
	}
}

type localCountingAdmission struct{ calls int }

func (a *localCountingAdmission) AdmissionCheck(context.Context, string, string, string, string) error {
	a.calls++
	return &billing.DenialError{
		Code:   "billing_wallet_insufficient",
		Notice: billing.Notice{ID: billingNoticeID, Type: "billing.credit_exhausted", Reason: "credit_exhausted", Scope: "company", Currency: "EUR"},
	}
}

func TestStartLocalOperationDelegateMismatchBeforeBillingAdmission(t *testing.T) {
	t.Parallel()
	provider := newOKProvider()
	mgr, resolver := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	resolver.team = localTestTeam(nil, orchestrator.Member{
		Agent: orchestrator.AgentDefinition{
			ID:    "agt_researcher",
			Name:  "researcher",
			Mode:  orchestrator.ModeSubagent,
			Model: "model_test",
		},
		Role: "leaf",
	})
	admission := &localCountingAdmission{}
	mgr.cfg.Billing = admission
	c := getTestChat(t, mgr)
	if _, err := c.StartLocalOperationTurn(testAuthContext(), localDelegateTestOp("researcher", "project", "other-model"), localOperationTestProofHash(), true); !errors.Is(err, orchestrator.ErrLocalExpectationMismatch) {
		t.Fatalf("wrong-model delegate error = %v, want ErrLocalExpectationMismatch before admission", err)
	}
	if admission.calls != 0 {
		t.Fatalf("billing admission calls = %d, want 0", admission.calls)
	}
	op := orchestrator.LocalOperation{Tool: "calculator", Arguments: json.RawMessage(`{"expression":"1+1"}`), Member: "outsider"}
	if _, err := c.StartLocalOperationTurn(testAuthContext(), op, localOperationTestProofHash(), true); !errors.Is(err, orchestrator.ErrLocalUnknownMember) {
		t.Fatalf("unknown member error = %v, want ErrLocalUnknownMember", err)
	}
	if admission.calls != 0 {
		t.Fatalf("billing admission calls = %d, want 0 after unknown member", admission.calls)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
}

func TestOrdinaryTurnClientToolOutputWithoutProofStillSucceeds(t *testing.T) {
	t.Parallel()
	provider := &holdProvider{first: toolCallResponse("call_1", "send_email", `{}`), second: textResponse("ok"), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(releaseProvider)
	mgr := managerWithClientTools(t, provider, []clienttools.Definition{sendEmailDef(time.Hour)})
	t.Cleanup(mgr.Close)
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "ordinary send"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	req := waitForEventType(t, c, orchestrator.EventAgentToolRequest)
	callID, _ := req.Payload["call_id"].(string)
	if callID == "" {
		t.Fatal("tool request has no call_id")
	}
	if err := c.ResolveClientTool(callID, `{"sent":true}`, false, testAPIKeyID); err != nil {
		t.Fatalf("ordinary tool output without proof error = %v, want nil", err)
	}
	waitForEventType(t, c, orchestrator.EventAgentToolResult)
	releaseProvider()
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
}

type alternatingToolProvider struct {
	mu    sync.Mutex
	calls int
}

func (p *alternatingToolProvider) Chat(_ context.Context, _ string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	call := p.calls
	p.calls++
	p.mu.Unlock()
	if call%2 == 0 {
		return toolCallResponse("call_1", "send_email", `{}`), nil
	}
	return textResponse("ok"), nil
}

func waitForChatEventCount(t *testing.T, c *Chat, typ string, count int) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var last orchestrator.Event
		found := 0
		for _, e := range c.Replay(0) {
			if e.Type == typ {
				found++
				last = e
			}
		}
		if found >= count {
			return last
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("event %q count %d never reached in the chat buffer", typ, count)
	return orchestrator.Event{}
}

func TestLocalOperationTurnProofClearedAndNotInheritedByNextTurns(t *testing.T) {
	t.Parallel()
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
	team := localTestTeam(nil, researcher)
	team.Orchestrator.ExternalToolsEnabled = []orchestrator.ToolSpec{{Name: "send_email"}}
	resolver := &fakeResolver{team: team, model: testModel}
	provider := &alternatingToolProvider{}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetClientToolsRegistry(&chatFakeRegistry{defs: []clienttools.Definition{sendEmailDef(time.Hour)}})
	mgr := NewManager(rt, resolver, Config{RequestSigner: chatTestSigner{}})
	t.Cleanup(mgr.Close)
	c := getTestChat(t, mgr)
	localOp := func() orchestrator.LocalOperation {
		return orchestrator.LocalOperation{
			Tool:           "delegate_task",
			Arguments:      json.RawMessage(`{"description":"Review","prompt":"review locally","subagent_type":"researcher"}`),
			ExpectedSource: "project",
			ExpectedModel:  "model_test",
		}
	}
	if _, err := c.StartLocalOperationTurn(testAuthContext(), localOp(), localOperationTestProofHash(), true); err != nil {
		t.Fatalf("first StartLocalOperationTurn() error = %v", err)
	}
	req := waitForChatEventCount(t, c, orchestrator.EventAgentToolRequest, 1)
	callID, _ := req.Payload["call_id"].(string)
	if err := c.ResolveClientToolWithTurnProof(callID, `{"sent":true}`, false, testAPIKeyID, localOperationTestProof); err != nil {
		t.Fatalf("first turn authorized tool output error = %v, want nil", err)
	}
	waitForChatEventCount(t, c, orchestrator.EventTurnCompleted, 1)
	c.mu.Lock()
	localOperationBound := c.turnLocalOperation
	proofBound := c.turnProofBound
	c.mu.Unlock()
	if localOperationBound || proofBound {
		t.Fatalf("after first turn localOperation=%v proofBound=%v, want both cleared", localOperationBound, proofBound)
	}
	if err := c.StartTurn(testAuthContext(), "ordinary send"); err != nil {
		t.Fatalf("ordinary StartTurn() error = %v", err)
	}
	req = waitForChatEventCount(t, c, orchestrator.EventAgentToolRequest, 2)
	callID, _ = req.Payload["call_id"].(string)
	if err := c.ResolveClientTool(callID, `{"sent":true}`, false, testAPIKeyID); err != nil {
		t.Fatalf("ordinary turn tool output after local-operation turn error = %v, want nil", err)
	}
	waitForChatEventCount(t, c, orchestrator.EventTurnCompleted, 2)
	secondProof := "second-turn-proof-value-0123456789ab"
	if _, err := c.StartLocalOperationTurn(testAuthContext(), localOp(), sha256.Sum256([]byte(secondProof)), true); err != nil {
		t.Fatalf("second StartLocalOperationTurn() error = %v", err)
	}
	req = waitForChatEventCount(t, c, orchestrator.EventAgentToolRequest, 3)
	callID, _ = req.Payload["call_id"].(string)
	if err := c.ResolveClientToolWithTurnProof(callID, `{"sent":true}`, false, testAPIKeyID, localOperationTestProof); !errors.Is(err, ErrLocalDelegationUnavailable) {
		t.Fatalf("previous turn proof error = %v, want ErrLocalDelegationUnavailable", err)
	}
	if err := c.ResolveClientToolWithTurnProof(callID, `{"sent":true}`, false, testAPIKeyID, secondProof); err != nil {
		t.Fatalf("second turn authorized tool output error = %v, want nil", err)
	}
	waitForChatEventCount(t, c, orchestrator.EventTurnCompleted, 3)
}

func TestTurnProofAuthorizedExhaustive(t *testing.T) {
	t.Parallel()
	correct := "initiating-client-turn-proof-0123456789"
	correctHash := sha256.Sum256([]byte(correct))
	otherHash := sha256.Sum256([]byte("other-proof-value-0123456789abcdef"))
	zeroHash := [sha256.Size]byte{}
	candidates := []struct {
		name    string
		stored  [sha256.Size]byte
		value   string
		matches bool
	}{
		{"missing", correctHash, "", false},
		{"correct", correctHash, correct, true},
		{"wrong", correctHash, "wrong-proof-value-0123456789abcdef", false},
		{"correct against other stored", otherHash, correct, false},
		{"correct against zero stored", zeroHash, correct, false},
	}
	for _, required := range []bool{false, true} {
		for _, bound := range []bool{false, true} {
			for _, tc := range candidates {
				want := !required || (bound && tc.matches)
				if got := turnProofAuthorized(required, bound, tc.stored, tc.value); got != want {
					t.Fatalf("turnProofAuthorized(required=%v, bound=%v, %s) = %v, want %v", required, bound, tc.name, got, want)
				}
			}
		}
	}
}
