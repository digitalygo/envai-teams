package chat

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type blockingPrivacyAnalyzer struct {
	mu      sync.Mutex
	calls   int
	entered chan struct{}
	release chan struct{}
	failErr error
}

func newBlockingPrivacyAnalyzer() *blockingPrivacyAnalyzer {
	return &blockingPrivacyAnalyzer{entered: make(chan struct{}, 8), release: make(chan struct{})}
}

func (a *blockingPrivacyAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	a.mu.Lock()
	a.calls++
	failErr := a.failErr
	a.mu.Unlock()
	select {
	case a.entered <- struct{}{}:
	default:
	}
	select {
	case <-ctx.Done():
		return "", nil, ctx.Err()
	case <-a.release:
	}
	if failErr != nil {
		return "", nil, failErr
	}
	if dictionary == nil {
		dictionary = map[string]string{}
	}
	delta := map[string]string{}
	anonymized := text
	if strings.Contains(text, "alice@example.test") {
		if dictionary["[EMAIL_1]"] != "alice@example.test" {
			delta["[EMAIL_1]"] = "alice@example.test"
		}
		anonymized = strings.ReplaceAll(text, "alice@example.test", "[EMAIL_1]")
	}
	return anonymized, delta, nil
}

func (a *blockingPrivacyAnalyzer) callCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

func newBlockingPrivacyChat(t *testing.T, provider orchestrator.Provider, analyzer *blockingPrivacyAnalyzer) (*Manager, *Chat, *chatPrivacyStore) {
	t.Helper()
	store := newChatPrivacyStore()
	service, err := pii.NewService(analyzer, store)
	if err != nil {
		t.Fatal(err)
	}
	config := DefaultConfig()
	config.PIIService = service
	config.IdleEvictAfter = 0
	manager, _ := newTestManager(t, provider, config)
	manager.rt.SetPIIService(service)
	manager.rt.SetTurnAdmission(func(_ context.Context, request orchestrator.CompletionRequest) (*completions.Claim, error) {
		return &completions.Claim{ProtocolVersion: 3, TurnID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, Token: "claim_1", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	currentChat := getTestChat(t, manager)
	return manager, currentChat, store
}

func countEvents(events []orchestrator.Event, typ string) int {
	n := 0
	for _, e := range events {
		if e.Type == typ {
			n++
		}
	}
	return n
}

func assertAnonymizationEnvelope(t *testing.T, e orchestrator.Event) {
	t.Helper()
	if e.V != 3 {
		t.Fatalf("anonymization started V = %d, want 3", e.V)
	}
	if e.Agent != nil {
		t.Fatalf("anonymization started agent = %+v, want null", e.Agent)
	}
	if e.TurnID == nil {
		t.Fatal("anonymization started turn_id envelope is null")
	}
	if e.Seq <= 0 {
		t.Fatalf("anonymization started seq = %d, want positive", e.Seq)
	}
	if len(e.Payload) != 1 {
		t.Fatalf("anonymization started payload = %+v, want exactly turn_id", e.Payload)
	}
	if e.Payload["turn_id"] != *e.TurnID {
		t.Fatalf("anonymization started payload turn_id = %v, envelope = %v", e.Payload["turn_id"], *e.TurnID)
	}
}

func TestTurnAnonymizationStartedPrecedesBlockedAnalysis(t *testing.T) {
	provider := &chatPrivacyProvider{}
	analyzer := newBlockingPrivacyAnalyzer()
	_, currentChat, _ := newBlockingPrivacyChat(t, provider, analyzer)
	live, cancelLive := currentChat.Subscribe()
	defer cancelLive()
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Please contact alice@example.test", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-analyzer.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("analyzer was not entered")
	}
	events := currentChat.Replay(0)
	if len(events) != 1 || events[0].Type != orchestrator.EventTurnAnonymizationStarted {
		t.Fatalf("pre-release events = %+v, want single anonymization started", events)
	}
	assertAnonymizationEnvelope(t, events[0])
	turnID := *events[0].TurnID
	select {
	case liveEvent := <-live:
		if liveEvent.Type != orchestrator.EventTurnAnonymizationStarted {
			t.Fatalf("live event before release = %q, want anonymization started", liveEvent.Type)
		}
		if liveEvent.TurnID == nil || *liveEvent.TurnID != turnID || liveEvent.Seq != events[0].Seq {
			t.Fatalf("live envelope = %+v, want same turn and seq as replay", liveEvent)
		}
		assertAnonymizationEnvelope(t, liveEvent)
	case <-time.After(2 * time.Second):
		t.Fatal("anonymization started was not fanned out live before release")
	}
	provider.mu.Lock()
	calls := provider.calls
	provider.mu.Unlock()
	if calls != 0 {
		t.Fatalf("provider calls before release = %d, want 0", calls)
	}
	wire, err := json.Marshal(events)
	if err != nil || strings.Contains(string(wire), "alice@example.test") {
		t.Fatalf("pre-release wire leaked raw PII: %s error=%v", wire, err)
	}
	close(analyzer.release)
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	events = currentChat.Replay(0)
	if len(events) < 4 {
		t.Fatalf("events after release = %+v", events)
	}
	if events[0].Type != orchestrator.EventTurnAnonymizationStarted || events[1].Type != orchestrator.EventTurnStarted || events[2].Type != orchestrator.EventTurnDictionaryDelta {
		t.Fatalf("order = %v/%v/%v, want anonymization.started, started, delta", events[0].Type, events[1].Type, events[2].Type)
	}
	assertAnonymizationEnvelope(t, events[0])
	if countEvents(events, orchestrator.EventTurnAnonymizationStarted) != 1 {
		t.Fatalf("anonymization started count = %d, want 1", countEvents(events, orchestrator.EventTurnAnonymizationStarted))
	}
	if input, _ := events[1].Payload["input"].(string); !strings.Contains(input, "[EMAIL_1]") || strings.Contains(input, "alice@example.test") {
		t.Fatalf("turn.started input = %q, want sanitized placeholder", input)
	}
	if delta, ok := events[2].Payload["dictionary_delta"].(map[string]string); !ok || delta["[EMAIL_1]"] != "alice@example.test" {
		t.Fatalf("initial delta = %+v", events[2].Payload)
	}
	for index := 1; index < len(events); index++ {
		if events[index].Seq <= events[index-1].Seq {
			t.Fatalf("seq not increasing at %d: %d <= %d", index, events[index].Seq, events[index-1].Seq)
		}
	}
	replayed := currentChat.Replay(events[0].Seq)
	found := false
	for _, e := range replayed {
		if e.Type == orchestrator.EventTurnAnonymizationStarted {
			found = true
		}
	}
	if found {
		t.Fatal("replay after first seq still contained first event")
	}
	afterAnon := currentChat.Replay(events[0].Seq - 1)
	if len(afterAnon) == 0 || afterAnon[0].Type != orchestrator.EventTurnAnonymizationStarted {
		t.Fatalf("replay from first seq = %+v, want anonymization started first", afterAnon)
	}
}

func TestTurnAnonymizationStartedOnceOnAnalyzerFailure(t *testing.T) {
	provider := &chatPrivacyProvider{}
	analyzer := newBlockingPrivacyAnalyzer()
	analyzer.mu.Lock()
	analyzer.failErr = pii.ErrInvalidResponse
	analyzer.mu.Unlock()
	_, currentChat, _ := newBlockingPrivacyChat(t, provider, analyzer)
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Please contact alice@example.test", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-analyzer.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("analyzer was not entered")
	}
	events := currentChat.Replay(0)
	if len(events) != 1 || events[0].Type != orchestrator.EventTurnAnonymizationStarted {
		t.Fatalf("pre-failure events = %+v", events)
	}
	close(analyzer.release)
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" {
		t.Fatalf("terminal = %+v", terminal.Payload)
	}
	events = currentChat.Replay(0)
	if countEvents(events, orchestrator.EventTurnAnonymizationStarted) != 1 || countEvents(events, orchestrator.EventTurnStarted) != 1 || countEvents(events, orchestrator.EventTurnDictionaryDelta) != 1 || countEvents(events, orchestrator.EventTurnFailed) != 1 {
		t.Fatalf("failure counts anon=%d started=%d delta=%d failed=%d events=%+v", countEvents(events, orchestrator.EventTurnAnonymizationStarted), countEvents(events, orchestrator.EventTurnStarted), countEvents(events, orchestrator.EventTurnDictionaryDelta), countEvents(events, orchestrator.EventTurnFailed), events)
	}
	if events[0].Type != orchestrator.EventTurnAnonymizationStarted || events[1].Type != orchestrator.EventTurnStarted || events[2].Type != orchestrator.EventTurnDictionaryDelta {
		t.Fatalf("failure order = %v/%v/%v", events[0].Type, events[1].Type, events[2].Type)
	}
	if input, _ := events[1].Payload["input"].(string); input != "" {
		t.Fatalf("failed preflight started input = %q, want empty", input)
	}
	provider.mu.Lock()
	calls := provider.calls
	provider.mu.Unlock()
	if calls != 0 {
		t.Fatalf("provider calls after failure = %d, want 0", calls)
	}
	wire, err := json.Marshal(events)
	if err != nil || strings.Contains(string(wire), "alice@example.test") {
		t.Fatalf("failure wire leaked raw PII: %s error=%v", wire, err)
	}
}

func TestTurnAnonymizationStartedOnceOnCancellationDuringPreflight(t *testing.T) {
	provider := &chatPrivacyProvider{}
	analyzer := newBlockingPrivacyAnalyzer()
	_, currentChat, _ := newBlockingPrivacyChat(t, provider, analyzer)
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Please contact alice@example.test", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-analyzer.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("analyzer was not entered")
	}
	if err := currentChat.CancelTurn(testAPIKeyID); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCancelled)
	events := currentChat.Replay(0)
	if countEvents(events, orchestrator.EventTurnAnonymizationStarted) != 1 || countEvents(events, orchestrator.EventTurnStarted) != 1 || countEvents(events, orchestrator.EventTurnDictionaryDelta) != 1 || countEvents(events, orchestrator.EventTurnCancelled) != 1 {
		t.Fatalf("cancel counts anon=%d started=%d delta=%d cancelled=%d events=%+v", countEvents(events, orchestrator.EventTurnAnonymizationStarted), countEvents(events, orchestrator.EventTurnStarted), countEvents(events, orchestrator.EventTurnDictionaryDelta), countEvents(events, orchestrator.EventTurnCancelled), events)
	}
	if input, _ := events[1].Payload["input"].(string); input != "" {
		t.Fatalf("cancelled preflight started input = %q, want empty", input)
	}
	provider.mu.Lock()
	calls := provider.calls
	provider.mu.Unlock()
	if calls != 0 {
		t.Fatalf("provider calls after cancel = %d, want 0", calls)
	}
}

func TestTurnAnonymizationStartedAbsentWhenOptedOut(t *testing.T) {
	provider := &chatPrivacyProvider{}
	analyzer := newBlockingPrivacyAnalyzer()
	_, currentChat, _ := newBlockingPrivacyChat(t, provider, analyzer)
	if err := currentChat.StartTurn(testAuthContext(), "Please contact alice@example.test"); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	events := currentChat.Replay(0)
	if countEvents(events, orchestrator.EventTurnAnonymizationStarted) != 0 {
		t.Fatalf("opted-out events contained anonymization started: %+v", events)
	}
	if len(events) == 0 || events[0].Type != orchestrator.EventTurnStarted {
		t.Fatalf("opted-out first event = %+v, want turn.started", events)
	}
	if analyzer.callCount() != 0 {
		t.Fatalf("PII analyzer calls for opt-out = %d, want 0", analyzer.callCount())
	}
	if input, _ := events[0].Payload["input"].(string); !strings.Contains(input, "alice@example.test") {
		t.Fatalf("opted-out started input = %q, want raw input", input)
	}
}

func TestTurnAnonymizationStartedAbsentOnRejectedReferences(t *testing.T) {
	provider := &chatPrivacyProvider{}
	entered := make(chan struct{}, 8)
	_, currentChat, capture, _ := newPrivacyChat(t, provider, "success", entered)
	currentChat.mu.Lock()
	currentChat.history = []orchestrator.Message{
		{Role: "user", Content: "alice@example.test"},
		{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "read_1", Name: "read", Arguments: `{"path":"/wiki/[EMAIL_1]/report.md"}`}}},
	}
	currentChat.mu.Unlock()
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "continue", nil, nil); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" || capture.calls != 0 {
		t.Fatalf("terminal=%+v providerCalls=%d", terminal.Payload, capture.calls)
	}
	select {
	case <-entered:
		t.Fatal("analyzer was called before rejected references")
	default:
	}
	events := currentChat.Replay(0)
	if countEvents(events, orchestrator.EventTurnAnonymizationStarted) != 0 {
		t.Fatalf("rejected events contained anonymization started: %+v", events)
	}
}

func TestEmitTurnAnonymizationStartedGuards(t *testing.T) {
	_, currentChat, _, _ := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
	background := context.Background()
	currentChat.emitTurnAnonymizationStarted(background, "cmpl_not_active")
	if len(currentChat.Replay(0)) != 0 {
		t.Fatal("inactive turn emitted anonymization started")
	}
	turnID := orchestrator.NewCompletionID()
	currentChat.mu.Lock()
	currentChat.currentTurnID = turnID
	currentChat.turnInProgress = true
	currentChat.privacyEnabled = true
	currentChat.privacyAnonymizationStartedEmitted = false
	currentChat.turnCtx = background
	currentChat.mu.Unlock()
	currentChat.emitTurnAnonymizationStarted(background, turnID)
	events := currentChat.Replay(0)
	if len(events) != 1 || events[0].Type != orchestrator.EventTurnAnonymizationStarted {
		t.Fatalf("admitted emit events = %+v", events)
	}
	assertAnonymizationEnvelope(t, events[0])
	currentChat.emitTurnAnonymizationStarted(background, turnID)
	if countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationStarted) != 1 {
		t.Fatal("second emit duplicated anonymization started")
	}
	cancelledCtx, cancel := context.WithCancel(background)
	cancel()
	currentChat.mu.Lock()
	currentChat.privacyAnonymizationStartedEmitted = false
	currentChat.mu.Unlock()
	currentChat.emitTurnAnonymizationStarted(cancelledCtx, turnID)
	if countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationStarted) != 1 {
		t.Fatal("cancelled context emitted anonymization started")
	}
	currentChat.mu.Lock()
	currentChat.privacyAnonymizationStartedEmitted = false
	currentChat.terminalDone = true
	currentChat.mu.Unlock()
	currentChat.emitTurnAnonymizationStarted(background, turnID)
	if countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationStarted) != 1 {
		t.Fatal("terminal turn emitted anonymization started")
	}
	currentChat.mu.Lock()
	currentChat.terminalDone = false
	currentChat.privacyEnabled = false
	currentChat.mu.Unlock()
	currentChat.emitTurnAnonymizationStarted(background, turnID)
	if countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationStarted) != 1 {
		t.Fatal("opted-out turn emitted anonymization started")
	}
	currentChat.mu.Lock()
	currentChat.privacyEnabled = true
	currentChat.invalidated = true
	currentChat.mu.Unlock()
	currentChat.emitTurnAnonymizationStarted(background, turnID)
	if countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationStarted) != 1 {
		t.Fatal("invalidated chat emitted anonymization started")
	}
	staleCtx, staleCancel := context.WithCancel(background)
	staleCancel()
	currentChat.mu.Lock()
	currentChat.invalidated = false
	currentChat.privacyAnonymizationStartedEmitted = false
	currentChat.turnCtx = staleCtx
	currentChat.mu.Unlock()
	defer func() {
		currentChat.mu.Lock()
		currentChat.turnCtx = background
		currentChat.mu.Unlock()
	}()
	currentChat.emitTurnAnonymizationStarted(background, turnID)
	if countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationStarted) != 1 {
		t.Fatal("cancelled turn context emitted anonymization started")
	}
}

type emitStartedPreflightContext struct {
	context.Context
	entered chan struct{}
	once    sync.Once
}

func (ctx *emitStartedPreflightContext) Err() error {
	ctx.once.Do(func() { close(ctx.entered) })
	return ctx.Context.Err()
}

func TestEmitTurnAnonymizationStartedChildCancelledDuringMutexWait(t *testing.T) {
	_, currentChat, _, _ := newPrivacyChat(t, &chatPrivacyProvider{}, "success", nil)
	parentCtx, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()
	childCtx, cancelChild := context.WithCancel(parentCtx)
	defer cancelChild()
	turnID := orchestrator.NewCompletionID()
	currentChat.mu.Lock()
	currentChat.currentTurnID = turnID
	currentChat.turnInProgress = true
	currentChat.privacyEnabled = true
	currentChat.privacyAnonymizationStartedEmitted = false
	currentChat.turnCtx = parentCtx
	currentChat.mu.Unlock()
	preflightCtx := &emitStartedPreflightContext{Context: childCtx, entered: make(chan struct{})}
	currentChat.mu.Lock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		currentChat.emitTurnAnonymizationStarted(preflightCtx, turnID)
	}()
	select {
	case <-preflightCtx.entered:
	case <-time.After(5 * time.Second):
		currentChat.mu.Unlock()
		<-done
		t.Fatal("preflight child check was not reached")
	}
	cancelChild()
	currentChat.mu.Unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("emit did not return after mutex release")
	}
	if parentCtx.Err() != nil {
		t.Fatal("parent turn context was cancelled with the child")
	}
	if countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationStarted) != 0 {
		t.Fatalf("child cancelled during mutex wait emitted anonymization started: %+v", currentChat.Replay(0))
	}
	currentChat.mu.Lock()
	emitted := currentChat.privacyAnonymizationStartedEmitted
	currentChat.mu.Unlock()
	if emitted {
		t.Fatal("child cancelled during mutex wait marked anonymization started")
	}
	currentChat.emitTurnAnonymizationStarted(parentCtx, turnID)
	if countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationStarted) != 1 {
		t.Fatalf("live parent emit after child cancellation = %d, want 1", countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationStarted))
	}
}

func validPendingCronWakeupEvent(turnID string) orchestrator.Event {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return normalizeDeliveryEvent(orchestrator.NewEvent(orchestrator.EventChatCronWakeup, nil, map[string]any{
		"cron_id":       "cron_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"occurrence_id": "occ_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"scheduled_at":  now,
		"delivered_at":  now,
		"prompt":        "wake up",
		"target_mode":   "same_chat",
		"dispatch_mode": "injected",
	}), turnID)
}

func TestPrivacyPendingDeliveryFlushAfterDelta(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = turnID
	c.privacyEnabled = true
	c.privacyInitialDeltaEmitted = false
	c.privacyDelta = map[string]string{"[EMAIL_1]": "alice@example.test"}
	c.privacyRevision = 2
	c.pendingDeliveryEvents = []orchestrator.Event{validPendingCronWakeupEvent(turnID)}
	c.mu.Unlock()
	if err := c.appendEventForTurn(orchestrator.NewEvent(orchestrator.EventTurnStarted, nil, map[string]any{"turn_id": turnID, "input": "[EMAIL_1]"}), turnID); err != nil {
		t.Fatal(err)
	}
	events := c.Replay(0)
	if len(events) != 3 || events[0].Type != orchestrator.EventTurnStarted || events[1].Type != orchestrator.EventTurnDictionaryDelta || events[2].Type != orchestrator.EventChatCronWakeup {
		t.Fatalf("after started events = %+v, want started, delta, pending", events)
	}
	if events[1].Seq != events[0].Seq+1 || events[2].Seq != events[1].Seq+1 {
		t.Fatalf("non-contiguous seq: %d, %d, %d", events[0].Seq, events[1].Seq, events[2].Seq)
	}
	if err := c.appendEventForTurn(orchestrator.NewEvent(orchestrator.EventTurnDictionaryDelta, nil, map[string]any{"turn_id": turnID}), turnID); err != nil {
		t.Fatal(err)
	}
	events = c.Replay(0)
	if len(events) != 3 || countEvents(events, orchestrator.EventTurnDictionaryDelta) != 1 {
		t.Fatalf("after redundant delta events = %+v, want no duplicate delta", events)
	}
}

func TestNonPrivacyPendingDeliveryFlushAfterStarted(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = turnID
	c.privacyEnabled = false
	c.pendingDeliveryEvents = []orchestrator.Event{validPendingCronWakeupEvent(turnID)}
	c.mu.Unlock()
	if err := c.appendEventForTurn(orchestrator.NewEvent(orchestrator.EventTurnStarted, nil, map[string]any{"turn_id": turnID, "input": "hi"}), turnID); err != nil {
		t.Fatal(err)
	}
	events := c.Replay(0)
	if len(events) != 2 || events[0].Type != orchestrator.EventTurnStarted || events[1].Type != orchestrator.EventChatCronWakeup {
		t.Fatalf("non-privacy events = %+v, want started, pending", events)
	}
}

func TestEnsureTurnStartedLockedEmitsMissingInitialDeltaWhenAlreadyStarted(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = turnID
	c.turnStarted = true
	c.privacyEnabled = true
	c.privacyInitialDeltaEmitted = false
	c.privacyDelta = map[string]string{"[EMAIL_1]": "alice@example.test"}
	c.privacyRevision = 3
	c.pendingDeliveryEvents = []orchestrator.Event{validPendingCronWakeupEvent(turnID)}
	c.ensureTurnStartedLocked(turnID)
	c.mu.Unlock()
	events := c.Replay(0)
	if len(events) != 2 || events[0].Type != orchestrator.EventTurnDictionaryDelta || events[1].Type != orchestrator.EventChatCronWakeup {
		t.Fatalf("events = %+v, want delta, pending", events)
	}
	if countEvents(events, orchestrator.EventTurnStarted) != 0 {
		t.Fatalf("unexpected duplicate turn.started: %+v", events)
	}
}

func TestProtectedStartAndInitialDeltaAtomicWithSubsequentObserverDelta(t *testing.T) {
	provider := &chatPrivacyProvider{}
	analyzer := newBlockingPrivacyAnalyzer()
	_, currentChat, _ := newBlockingPrivacyChat(t, provider, analyzer)
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Please contact alice@example.test", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-analyzer.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("analyzer was not entered")
	}
	if err := currentChat.SteerTurn("focus", "", testAPIKeyID); err != nil {
		t.Fatal(err)
	}
	close(analyzer.release)
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	currentChat.mu.Lock()
	turnID := orchestrator.NewCompletionID()
	currentChat.turnInProgress = true
	currentChat.terminalDone = false
	currentChat.currentTurnID = turnID
	currentChat.privacyEnabled = true
	currentChat.privacyInitialDeltaEmitted = true
	currentChat.mu.Unlock()
	observer := currentChat.privacyObserver(turnID)
	if err := observer(map[string]string{"[PHONE_1]": "+15550100"}, 4); err != nil {
		t.Fatal(err)
	}
	events := currentChat.Replay(0)
	startedIdx := -1
	deltaIdx := -1
	for i, e := range events {
		if e.Type == orchestrator.EventTurnStarted && startedIdx == -1 {
			startedIdx = i
		}
		if e.Type == orchestrator.EventTurnDictionaryDelta && deltaIdx == -1 {
			deltaIdx = i
		}
	}
	if startedIdx < 0 || deltaIdx != startedIdx+1 {
		t.Fatalf("turn.started (%d) and initial turn.dictionary.delta (%d) not adjacent: %+v", startedIdx, deltaIdx, events)
	}
	if events[deltaIdx].Seq != events[startedIdx].Seq+1 {
		t.Fatalf("non-contiguous seq between started (%d) and initial delta (%d)", events[startedIdx].Seq, events[deltaIdx].Seq)
	}
	if countEvents(events, orchestrator.EventTurnDictionaryDelta) != 2 {
		t.Fatalf("dictionary delta count = %d, want 2 (initial + subsequent observer): %+v", countEvents(events, orchestrator.EventTurnDictionaryDelta), events)
	}
	last := events[len(events)-1]
	if last.Type != orchestrator.EventTurnDictionaryDelta {
		t.Fatalf("last event = %+v, want subsequent observer delta", last)
	}
	if delta, ok := last.Payload["dictionary_delta"].(map[string]string); !ok || delta["[PHONE_1]"] != "+15550100" {
		t.Fatalf("observer delta payload = %+v", last.Payload)
	}
}

func TestDeliverSyntheticCannotSupplyAnonymizationStarted(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	event := orchestrator.NewEvent(orchestrator.EventTurnAnonymizationStarted, nil, map[string]any{"turn_id": "spoof"})
	turnID, injected, err := c.DeliverSynthetic(testAuthContext(), "scheduled prompt", DeliveryOptions{Event: &event})
	if err != nil || injected || turnID == "" {
		t.Fatalf("DeliverSynthetic(anonymization started) = %q, %v, %v", turnID, injected, err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if countEvents(c.Replay(0), orchestrator.EventTurnAnonymizationStarted) != 0 {
		t.Fatalf("synthetic anonymization started was buffered: %+v", c.Replay(0))
	}
}
