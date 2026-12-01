package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

type planDeviceProvider struct {
	mu         sync.Mutex
	calls      int
	responses  []orchestrator.ProviderResponse
	release    chan struct{}
	entered    chan struct{}
	enteredOne sync.Once
	block      bool
}

func (p *planDeviceProvider) Chat(ctx context.Context, model string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	return p.call(ctx)
}

func (p *planDeviceProvider) ChatStream(ctx context.Context, _ string, _ []orchestrator.Message, _ []orchestrator.Tool, onDelta func(string) error) (orchestrator.ProviderResponse, error) {
	res, err := p.call(ctx)
	if err != nil || onDelta == nil || res.Message.Content == "" {
		return res, err
	}
	if deltaErr := onDelta(res.Message.Content); deltaErr != nil {
		return res, deltaErr
	}
	return res, nil
}

func (p *planDeviceProvider) call(ctx context.Context) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.calls++
	call := p.calls
	p.mu.Unlock()
	if p.entered != nil {
		p.enteredOne.Do(func() { close(p.entered) })
	}
	if p.block {
		select {
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		case <-p.release:
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.responses) == 0 {
		return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "device ok"}, PromptTokens: 5, CompletionTokens: 3, Model: "device/root-plan"}, nil
	}
	if call-1 < len(p.responses) {
		return p.responses[call-1], nil
	}
	return p.responses[len(p.responses)-1], nil
}

func (p *planDeviceProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

type countingBilling struct {
	mu    sync.Mutex
	calls int
}

func (b *countingBilling) AdmissionCheck(context.Context, string, string, string, string) error {
	b.mu.Lock()
	b.calls++
	b.mu.Unlock()
	return nil
}

func (b *countingBilling) CallCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls
}

func TestClientInferencePlanReturnsAdmittedIDAndUsesDeviceOnly(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	device := &planDeviceProvider{}
	turnID, err := chat.StartTurnWithClientInference(testAuthContext(), "hello plan", "chatgpt_plan", "device/root-plan", device)
	if err != nil {
		t.Fatalf("StartTurnWithClientInference() error = %v", err)
	}
	if turnID == "" {
		t.Fatal("turnID is empty")
	}
	if chat.TurnID() != turnID {
		t.Fatalf("Chat.TurnID() = %q, want admitted %q", chat.TurnID(), turnID)
	}
	waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if projectProvider.CallCount() != 0 {
		t.Errorf("project provider calls = %d, want 0", projectProvider.CallCount())
	}
	if device.CallCount() != 1 {
		t.Errorf("device calls = %d, want 1", device.CallCount())
	}
	events := chat.Replay(0)
	terminal := waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if tid, _ := terminal.Payload["turn_id"].(string); tid != "" && tid != turnID {
		t.Errorf("terminal turn_id = %q, want %q", tid, turnID)
	}
	_ = events
}

func TestClientInferencePlanValidation(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	device := &planDeviceProvider{}
	cases := []struct {
		name     string
		message  string
		source   string
		model    string
		provider orchestrator.StreamingProvider
	}{
		{"blank message", " ", "chatgpt_plan", "device/root-plan", device},
		{"unknown source", "hi", "unknown", "device/root-plan", device},
		{"plan missing model", "hi", "chatgpt_plan", "", device},
		{"plan blank model", "hi", "chatgpt_plan", "   ", device},
		{"plan missing provider", "hi", "chatgpt_plan", "device/root-plan", nil},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			turnID, err := chat.StartTurnWithClientInference(testAuthContext(), tt.message, tt.source, tt.model, tt.provider)
			if err == nil {
				t.Fatalf("StartTurnWithClientInference() = %q, nil, want error", turnID)
			}
			if tt.name == "blank message" {
				if !errors.Is(err, ErrInvalidMessage) {
					t.Errorf("error = %v, want ErrInvalidMessage", err)
				}
				return
			}
			if !errors.Is(err, ErrClientInferenceUnavailable) {
				t.Errorf("error = %v, want ErrClientInferenceUnavailable", err)
			}
			if !errors.Is(err, orchestrator.ErrClientInferenceUnavailable) {
				t.Errorf("error = %v, want orchestrator ErrClientInferenceUnavailable", err)
			}
		})
	}
	if projectProvider.CallCount() != 0 || device.CallCount() != 0 {
		t.Errorf("project=%d device=%d, want 0/0", projectProvider.CallCount(), device.CallCount())
	}
}

func TestClientInferencePlanTypedNilProviderFailsClosed(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	var device *planDeviceProvider
	_, err := chat.StartTurnWithClientInference(testAuthContext(), "hi", "chatgpt_plan", "device/root-plan", device)
	if !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Fatalf("error = %v, want ErrClientInferenceUnavailable", err)
	}
	if projectProvider.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0", projectProvider.CallCount())
	}
}

func TestClientInferenceProjectSourceUsesProjectProvider(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	device := &planDeviceProvider{}
	turnID, err := chat.StartTurnWithClientInference(testAuthContext(), "hello project", "project", "project-exact-model", device)
	if err != nil {
		t.Fatalf("StartTurnWithClientInference() error = %v", err)
	}
	if turnID == "" {
		t.Fatal("turnID is empty")
	}
	waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if projectProvider.CallCount() != 1 {
		t.Errorf("project provider calls = %d, want 1", projectProvider.CallCount())
	}
	if device.CallCount() != 0 {
		t.Errorf("device calls = %d, want 0", device.CallCount())
	}
}

func TestClientInferenceProjectSourceOmitsModelUsesStrictConfigured(t *testing.T) {
	projectProvider := newOKProvider()
	mgr, _, recording := newStrictChatManager(t, projectProvider, true)
	chat := getTestChat(t, mgr)
	turnID, err := chat.StartTurnWithClientInference(testAuthContext(), "hello strict", "project", "", nil)
	if err != nil {
		t.Fatalf("StartTurnWithClientInference() error = %v", err)
	}
	if turnID == "" {
		t.Fatal("turnID is empty")
	}
	waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if projectProvider.CallCount() != 1 {
		t.Errorf("project provider calls = %d, want 1", projectProvider.CallCount())
	}
	models := recording.models()
	if len(models) != 1 || models[0] != "configured-ceo" {
		t.Errorf("strict models = %v, want [configured-ceo]", models)
	}
}

func TestClientInferenceConnectionContextCancelsTurn(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	device := &planDeviceProvider{block: true, release: make(chan struct{}), entered: make(chan struct{})}
	ctx, cancel := context.WithCancel(testAuthContext())
	turnID, err := chat.StartTurnWithClientInference(ctx, "blocking plan", "chatgpt_plan", "device/root-plan", device)
	if err != nil {
		t.Fatalf("StartTurnWithClientInference() error = %v", err)
	}
	select {
	case <-device.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("device was not entered")
	}
	if chat.TurnID() != turnID {
		t.Fatalf("Chat.TurnID() = %q, want %q", chat.TurnID(), turnID)
	}
	cancel()
	terminal := waitForEventType(t, chat, orchestrator.EventTurnCancelled)
	if tid, _ := terminal.Payload["turn_id"].(string); tid != "" && tid != turnID {
		t.Errorf("terminal turn_id = %q, want %q", tid, turnID)
	}
	if projectProvider.CallCount() != 0 {
		t.Errorf("project provider calls = %d, want 0", projectProvider.CallCount())
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Errorf("ctx.Err() = %v, want canceled", ctx.Err())
	}
}

func TestOrdinaryTurnDetachedRequestCancellationDoesNotCancel(t *testing.T) {
	t.Parallel()
	projectProvider := newBlockingProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	ctx, cancel := context.WithCancel(testAuthContext())
	if err := chat.StartTurn(ctx, "blocking ordinary"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, projectProvider, 1)
	cancel()
	close(projectProvider.release)
	waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if projectProvider.CallCount() != 1 {
		t.Errorf("project provider calls = %d, want 1", projectProvider.CallCount())
	}
}

func TestClientInferencePlanNativeHistoryRejected(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	chat.history = append(chat.history, orchestrator.Message{Role: "user", Content: "old", Attachment: true})
	device := &planDeviceProvider{}
	_, err := chat.StartTurnWithClientInference(testAuthContext(), "next", "chatgpt_plan", "device/root-plan", device)
	if !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Fatalf("error = %v, want ErrClientInferenceUnavailable", err)
	}
	if device.CallCount() != 0 || projectProvider.CallCount() != 0 {
		t.Errorf("device=%d project=%d, want 0/0", device.CallCount(), projectProvider.CallCount())
	}
}

func TestClientInferencePlanKeepsProjectAndKeyProvenance(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	device := &planDeviceProvider{}
	turnID, err := chat.StartTurnWithClientInference(testAuthContext(), "audit", "chatgpt_plan", "device/root-plan", device)
	if err != nil {
		t.Fatalf("StartTurnWithClientInference() error = %v", err)
	}
	terminal := waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	_ = terminal
	_ = turnID
	for _, e := range chat.Replay(0) {
		if e.Type == orchestrator.EventTurnStarted {
			if e.ProjectID != testProjectID {
				t.Errorf("turn.started project = %q, want %q", e.ProjectID, testProjectID)
			}
			if e.APIKeyID != testAPIKeyID {
				t.Errorf("turn.started key = %q, want %q", e.APIKeyID, testAPIKeyID)
			}
		}
	}
}

func TestClientInferencePlanSkipsBillingAdmissionButProjectDoesNot(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	billing := &countingBilling{}
	cfg := Config{Billing: billing}
	mgr, _ := newTestManager(t, projectProvider, cfg)
	chat := getTestChat(t, mgr)
	device := &planDeviceProvider{}
	_, err := chat.StartTurnWithClientInference(testAuthContext(), "plan no admission", "chatgpt_plan", "device/root-plan", device)
	if err != nil {
		t.Fatalf("plan StartTurnWithClientInference() error = %v", err)
	}
	waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if billing.CallCount() != 0 {
		t.Errorf("billing admission calls after plan = %d, want 0", billing.CallCount())
	}
	_, err = chat.StartTurnWithClientInference(testAuthContext(), "project admission", "project", "project-exact-model", nil)
	if err != nil {
		t.Fatalf("project StartTurnWithClientInference() error = %v", err)
	}
	waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if billing.CallCount() != 1 {
		t.Errorf("billing admission calls after project = %d, want 1", billing.CallCount())
	}
}

func TestClientInferenceNoSourceMutationDuringRun(t *testing.T) {
	t.Parallel()
	projectProvider := newBlockingProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	device := &planDeviceProvider{block: true, release: make(chan struct{}), entered: make(chan struct{})}
	ctx := testAuthContext()
	turnID, err := chat.StartTurnWithClientInference(ctx, "first", "chatgpt_plan", "device/root-plan", device)
	if err != nil {
		t.Fatalf("StartTurnWithClientInference() error = %v", err)
	}
	if err := chat.StartTurn(ctx, "second"); !errors.Is(err, ErrTurnInProgress) {
		t.Fatalf("second StartTurn() error = %v, want ErrTurnInProgress", err)
	}
	_, err = chat.StartTurnWithClientInference(ctx, "second plan", "chatgpt_plan", "device/root-plan", device)
	if !errors.Is(err, ErrTurnInProgress) {
		t.Fatalf("second StartTurnWithClientInference() error = %v, want ErrTurnInProgress", err)
	}
	close(device.release)
	waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if chat.TurnID() != turnID {
		t.Errorf("TurnID = %q, want unchanged %q", chat.TurnID(), turnID)
	}
	_ = auth.WithIdentity
	_ = strings.Contains
	_ = subagent.Config{}
}

func TestClientInferenceRelayRejectsIngressFromOtherKey(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	device := &planDeviceProvider{block: true, release: make(chan struct{}), entered: make(chan struct{})}
	turnID, err := chat.StartTurnWithClientInference(testAuthContext(), "first", "chatgpt_plan", "device/root-plan", device)
	if err != nil {
		t.Fatalf("StartTurnWithClientInference() error = %v", err)
	}
	select {
	case <-device.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("device was not entered")
	}
	chat.mu.Lock()
	beforeHistory := len(chat.history)
	chat.mu.Unlock()
	foreignCtx := testAuthContextForKey("key_foreign_01ARZ3NDEKTSV4RRFFQ69G5FAV")
	if err := chat.SteerTurn("FOREIGN STEER", "", "key_foreign_01ARZ3NDEKTSV4RRFFQ69G5FAV"); !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Errorf("SteerTurn() error = %v, want ErrClientInferenceUnavailable", err)
	}
	callbacks := 0
	if _, injected, err := chat.DeliverSynthetic(foreignCtx, "FOREIGN SYNTHETIC", DeliveryOptions{Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
		callbacks++
		return nil
	}}); injected || !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Errorf("DeliverSynthetic() injected=%v error=%v, want false/ErrClientInferenceUnavailable", injected, err)
	}
	if callbacks != 0 {
		t.Errorf("DeliverSynthetic callbacks = %d, want 0", callbacks)
	}
	if _, err := chat.Deliver(foreignCtx, Delivery{EventID: "evt_foreign", TaskID: "task_foreign", Status: "completed", Output: "FOREIGN DELIVERY"}); !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Errorf("Deliver() error = %v, want ErrClientInferenceUnavailable", err)
	}
	if err := chat.ResolveClientTool("tc_foreign", `{"sent":true}`, false, "key_foreign_01ARZ3NDEKTSV4RRFFQ69G5FAV"); !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Errorf("ResolveClientTool() error = %v, want ErrClientInferenceUnavailable", err)
	}
	chat.mu.Lock()
	afterHistory := len(chat.history)
	queued := len(chat.deliveryQueue)
	chat.mu.Unlock()
	if afterHistory != beforeHistory {
		t.Errorf("history len = %d, want unchanged %d", afterHistory, beforeHistory)
	}
	if queued != 0 {
		t.Errorf("delivery queue len = %d, want 0", queued)
	}
	for _, e := range chat.Replay(0) {
		if e.Type == orchestrator.EventTurnSteered {
			t.Error("turn.steered emitted during relay turn")
		}
	}
	close(device.release)
	waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if device.CallCount() != 1 {
		t.Errorf("device calls = %d, want 1", device.CallCount())
	}
	if projectProvider.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0", projectProvider.CallCount())
	}
	chat.mu.Lock()
	for _, m := range chat.history {
		if strings.Contains(m.Content, "FOREIGN") {
			t.Errorf("history contains foreign content: %q", m.Content)
		}
	}
	chat.mu.Unlock()
	if chat.TurnID() != turnID {
		t.Errorf("TurnID = %q, want %q", chat.TurnID(), turnID)
	}
}

func TestClientInferenceRelayAllowsCancellation(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	device := &planDeviceProvider{block: true, release: make(chan struct{}), entered: make(chan struct{})}
	if _, err := chat.StartTurnWithClientInference(testAuthContext(), "blocking plan", "chatgpt_plan", "device/root-plan", device); err != nil {
		t.Fatalf("StartTurnWithClientInference() error = %v", err)
	}
	select {
	case <-device.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("device was not entered")
	}
	if err := chat.CancelTurn(testAPIKeyID); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}
	waitForEventType(t, chat, orchestrator.EventTurnCancelled)
	if projectProvider.CallCount() != 0 {
		t.Errorf("project calls = %d, want 0", projectProvider.CallCount())
	}
}

func TestClientInferenceSourceSwitchPreservesChatIdentity(t *testing.T) {
	t.Parallel()
	projectProvider := newOKProvider()
	mgr, _ := newTestManager(t, projectProvider, Config{})
	chat := getTestChat(t, mgr)
	chatID := chat.ChatID()
	device := &planDeviceProvider{}
	firstID, err := chat.StartTurnWithClientInference(testAuthContext(), "plan first", "chatgpt_plan", "device/root-plan", device)
	if err != nil {
		t.Fatalf("plan StartTurnWithClientInference() error = %v", err)
	}
	waitForEventType(t, chat, orchestrator.EventTurnCompleted)
	if chat.ChatID() != chatID {
		t.Errorf("ChatID = %q, want unchanged %q", chat.ChatID(), chatID)
	}
	secondID, err := chat.StartTurnWithClientInference(testAuthContext(), "project second", "project", "project-exact-model", device)
	if err != nil {
		t.Fatalf("project StartTurnWithClientInference() error = %v", err)
	}
	if secondID == firstID {
		t.Errorf("turn id %q reused across source switch", secondID)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		count := 0
		for _, e := range chat.Replay(0) {
			if e.Type == orchestrator.EventTurnCompleted {
				count++
			}
		}
		if count >= 2 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if projectProvider.CallCount() != 1 {
		t.Fatalf("project calls before assertions = %d, want 1", projectProvider.CallCount())
	}
	if chat.ChatID() != chatID {
		t.Errorf("ChatID after switch = %q, want %q", chat.ChatID(), chatID)
	}
	if device.CallCount() != 1 {
		t.Errorf("device calls = %d, want 1 (no reuse after switch)", device.CallCount())
	}
	if projectProvider.CallCount() != 1 {
		t.Errorf("project calls = %d, want 1", projectProvider.CallCount())
	}
	chat.mu.Lock()
	all := strings.Join(func() []string {
		out := make([]string, 0, len(chat.history))
		for _, m := range chat.history {
			out = append(out, m.Content)
		}
		return out
	}(), "|")
	chat.mu.Unlock()
	if !strings.Contains(all, "plan first") || !strings.Contains(all, "project second") || !strings.Contains(all, "device ok") || !strings.Contains(all, "ok") {
		t.Errorf("history after switch = %q, want plan and project content", all)
	}
}
