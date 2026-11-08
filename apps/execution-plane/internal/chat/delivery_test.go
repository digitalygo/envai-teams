package chat

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

type deliveryContextKey struct{}

type cancelOnSecondErr struct {
	context.Context
	cancel context.CancelFunc
	checks atomic.Int32
}

type deliveryResolverGate struct {
	*fakeResolver
	entered chan struct{}
	release chan struct{}
	gate    bool
}

func (r *deliveryResolverGate) ResolveTeam(ctx context.Context, projectID, workspaceID, chatID string) (orchestrator.TeamDefinition, error) {
	if !r.gate {
		return r.fakeResolver.ResolveTeam(ctx, projectID, workspaceID, chatID)
	}
	select {
	case r.entered <- struct{}{}:
	default:
	}
	select {
	case <-r.release:
		return r.fakeResolver.ResolveTeam(ctx, projectID, workspaceID, chatID)
	case <-ctx.Done():
		return orchestrator.TeamDefinition{}, ctx.Err()
	}
}

func (ctx *cancelOnSecondErr) Err() error {
	if ctx.checks.Add(1) == 2 {
		ctx.cancel()
	}
	return ctx.Context.Err()
}

func TestChatCloneMessagesCopiesToolCallsAndFiles(t *testing.T) {
	messages := []orchestrator.Message{{Role: "assistant", ToolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "tool", Arguments: "{}"}}, Files: []attachments.NativeFile{{AttachmentID: "file_1", Name: "source.txt"}}}}
	cloned := cloneMessages(messages)
	messages[0].ToolCalls[0].Name = "changed"
	messages[0].Files[0].Name = "changed.txt"
	if cloned[0].ToolCalls[0].Name != "tool" || cloned[0].Files[0].Name != "source.txt" {
		t.Fatalf("cloned rich message changed with source: %+v", cloned[0])
	}
	cloned[0].ToolCalls[0].Arguments = `{"changed":true}`
	cloned[0].Files[0].Name = "clone.txt"
	if messages[0].ToolCalls[0].Arguments != "{}" || messages[0].Files[0].Name != "changed.txt" {
		t.Fatalf("source rich message changed with clone: %+v", messages[0])
	}
}

func TestDeliverSyntheticCallbackFailureHasNoSideEffects(t *testing.T) {
	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	boom := errors.New("ledger rejected")

	if err := c.StartTurn(testAuthContext(), "initial"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)
	beforeEvents := len(c.Replay(0))
	c.mu.Lock()
	beforeHistory := len(c.history)
	inbox := c.deliveryInbox
	c.mu.Unlock()
	callbacks := 0
	event := orchestrator.NewEvent(orchestrator.EventAgentArtifact, nil, map[string]any{"name": "rejected"})
	turnID, injected, err := c.DeliverSynthetic(context.Background(), "rejected", DeliveryOptions{
		Event: &event,
		Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
			callbacks++
			return boom
		},
	})
	if turnID != "" || injected || !errors.Is(err, boom) {
		t.Fatalf("DeliverSynthetic() = %q, %v, %v, want callback error", turnID, injected, err)
	}
	c.mu.Lock()
	afterHistory := len(c.history)
	c.mu.Unlock()
	queued := len(inbox.Drain())
	if callbacks != 1 || afterHistory != beforeHistory || len(c.Replay(0)) != beforeEvents || queued != 0 || provider.CallCount() != 1 {
		t.Fatalf("callback=%d history=%d/%d events=%d/%d queued=%d provider calls=%d", callbacks, beforeHistory, afterHistory, beforeEvents, len(c.Replay(0)), queued, provider.CallCount())
	}
	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
}

func TestDeliverSyntheticImmediatelyAfterStartUsesActiveInbox(t *testing.T) {
	provider := newBlockingProvider()
	resolver := &deliveryResolverGate{
		fakeResolver: &fakeResolver{team: testTeam(), model: testModel},
		entered:      make(chan struct{}, 1),
		release:      make(chan struct{}),
	}
	runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	mgr := NewManager(runtime, resolver, DefaultConfig())
	t.Cleanup(mgr.Close)
	c := getTestChat(t, mgr)
	resolver.gate = true
	var releaseOnce sync.Once
	releaseResolver := func() { releaseOnce.Do(func() { close(resolver.release) }) }
	defer releaseResolver()
	if err := c.StartTurn(testAuthContext(), "initial"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	select {
	case <-resolver.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("turn did not reach the pre-request boundary")
	}
	turnID, injected, err := c.DeliverSynthetic(context.Background(), "starting-window input", DeliveryOptions{})
	if err != nil || !injected || turnID != c.TurnID() {
		t.Fatalf("DeliverSynthetic() = %q, %v, %v", turnID, injected, err)
	}
	if provider.CallCount() != 0 {
		t.Fatalf("provider calls before releasing the pre-request boundary = %d", provider.CallCount())
	}
	releaseResolver()
	waitForCall(t, provider, 1)
	calls := provider.RecordedMessages()
	users := make([]orchestrator.Message, 0)
	for _, message := range calls[0] {
		if message.Role == "user" {
			users = append(users, message)
		}
	}
	if len(users) != 2 || users[0].Content != "initial" || users[1].Content != "starting-window input" {
		t.Fatalf("first provider user messages = %+v", users)
	}
	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
}

func TestDeliverSyntheticInjectsInActiveTurnAndMirrorsHistoryOnce(t *testing.T) {
	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "initial"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)
	turnID := c.TurnID()
	ctx := context.WithValue(context.Background(), deliveryContextKey{}, "trace")
	var mode DeliveryMode
	var callbackTurnID string
	event := orchestrator.NewEvent(orchestrator.EventAgentArtifact, nil, map[string]any{"turn_id": "stale", "name": "cron", "dispatch_mode": "premature"})
	gotID, injected, err := c.DeliverSynthetic(ctx, "synthetic prompt", DeliveryOptions{
		Event:  &event,
		Source: "cron",
		Admission: func(got context.Context, id string, gotMode DeliveryMode, acceptedEvent *orchestrator.Event) error {
			if got.Value(deliveryContextKey{}) != "trace" {
				t.Errorf("callback context value = %v, want trace", got.Value(deliveryContextKey{}))
			}
			if _, exists := acceptedEvent.Payload["dispatch_mode"]; exists {
				t.Errorf("dispatch_mode was set before admission: %v", acceptedEvent.Payload["dispatch_mode"])
			}
			acceptedEvent.Payload["dispatch_mode"] = string(gotMode)
			mode = gotMode
			callbackTurnID = id
			return nil
		},
	})
	if err != nil || !injected || gotID != turnID || callbackTurnID != turnID || mode != DeliveryModeInjected {
		t.Fatalf("DeliverSynthetic() = %q, %v, %v; callback = %q/%q", gotID, injected, err, callbackTurnID, mode)
	}
	if event.Payload["dispatch_mode"] != "premature" {
		t.Fatalf("caller event payload changed: %v", event.Payload)
	}
	if err := c.StartTurn(context.Background(), "second user turn"); !errors.Is(err, ErrTurnInProgress) {
		t.Fatalf("StartTurn() during injection turn = %v, want ErrTurnInProgress", err)
	}
	if err := c.StartTurn(context.Background(), " "); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("StartTurn(blank) during injection turn = %v, want ErrInvalidMessage", err)
	}
	eventFound := false
	for _, buffered := range c.Replay(0) {
		if buffered.Type == orchestrator.EventAgentArtifact {
			eventFound = true
			if buffered.Seq <= 1 || buffered.TurnID == nil || *buffered.TurnID != turnID || buffered.Payload["turn_id"] != turnID {
				t.Errorf("delivery event identity = %+v, want sequence after start and current turn id", buffered)
			}
			if buffered.Payload["dispatch_mode"] != string(DeliveryModeInjected) {
				t.Errorf("dispatch_mode = %v, want %q", buffered.Payload["dispatch_mode"], DeliveryModeInjected)
			}
		}
	}
	if !eventFound {
		t.Fatal("supplied event was not buffered")
	}
	close(provider.release)
	waitForCall(t, provider, 2)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	waitState(t, c, false)

	c.mu.Lock()
	defer c.mu.Unlock()
	userMessages := 0
	for _, message := range c.history {
		if message.Role == "user" && message.Content == "synthetic prompt" {
			userMessages++
		}
	}
	if userMessages != 1 {
		t.Errorf("synthetic history occurrences = %d, want 1; history=%+v", userMessages, c.history)
	}
	starts, terminals, artifacts := 0, 0, 0
	for _, buffered := range c.events {
		switch buffered.Type {
		case orchestrator.EventTurnStarted:
			starts++
			if _, exists := buffered.Payload["source"]; exists {
				t.Errorf("injected wakeup added a source to the human turn: %+v", buffered.Payload)
			}
		case orchestrator.EventTurnCompleted, orchestrator.EventTurnCancelled, orchestrator.EventTurnFailed:
			terminals++
		case orchestrator.EventAgentArtifact:
			artifacts++
		}
	}
	if starts != 1 || terminals != 1 || artifacts != 1 {
		t.Errorf("event counts: starts=%d terminals=%d artifacts=%d", starts, terminals, artifacts)
	}
}

func TestDeliverSyntheticStartsIdleTurnAndOrdersEventAfterStart(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	var gotMode DeliveryMode
	var gotCallbackID string
	event := orchestrator.NewEvent(orchestrator.EventAgentArtifact, nil, map[string]any{"turn_id": "stale", "dispatch_mode": "premature"})
	turnID, injected, err := c.DeliverSynthetic(testAuthContext(), "scheduled prompt", DeliveryOptions{
		Event:  &event,
		Source: "cron",
		Admission: func(_ context.Context, id string, mode DeliveryMode, acceptedEvent *orchestrator.Event) error {
			if _, exists := acceptedEvent.Payload["dispatch_mode"]; exists {
				t.Errorf("dispatch_mode was set before admission: %v", acceptedEvent.Payload["dispatch_mode"])
			}
			acceptedEvent.Payload["dispatch_mode"] = string(mode)
			gotCallbackID = id
			gotMode = mode
			return nil
		},
	})
	if err != nil || injected || turnID == "" || gotCallbackID != turnID || gotMode != DeliveryModeNewTurn {
		t.Fatalf("DeliverSynthetic() = %q, %v, %v; callback = %q/%q", turnID, injected, err, gotCallbackID, gotMode)
	}
	if event.Payload["dispatch_mode"] != "premature" {
		t.Fatalf("caller event payload changed: %v", event.Payload)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	events := c.Replay(0)
	if len(events) < 2 || events[0].Type != orchestrator.EventTurnStarted || events[1].Type != orchestrator.EventAgentArtifact {
		t.Fatalf("first events = %+v, want turn.started then supplied event", events)
	}
	if events[0].Payload["input"] != "scheduled prompt" || events[0].Payload["source"] != "cron" || events[1].Seq != events[0].Seq+1 || events[1].TurnID == nil || *events[1].TurnID != turnID || events[1].Payload["turn_id"] != turnID {
		t.Fatalf("start or supplied event identity mismatch: %+v", events[:2])
	}
	if events[1].Payload["dispatch_mode"] != string(DeliveryModeNewTurn) {
		t.Fatalf("dispatch_mode = %v, want %q", events[1].Payload["dispatch_mode"], DeliveryModeNewTurn)
	}
	starts := 0
	for _, event := range events {
		if event.Type == orchestrator.EventTurnStarted {
			starts++
		}
	}
	if starts != 1 || c.TurnID() != turnID {
		t.Fatalf("turn starts=%d current turn=%q, want one start for %q", starts, c.TurnID(), turnID)
	}
}

func TestDeliverSyntheticRejectsFullInboxBeforeCallback(t *testing.T) {
	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "initial"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)
	var callbacks atomic.Int32
	for i := 0; i < orchestrator.DefaultDeliveryInboxCapacity; i++ {
		_, injected, err := c.DeliverSynthetic(context.Background(), "message", DeliveryOptions{
			Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
				callbacks.Add(1)
				return nil
			},
		})
		if err != nil || !injected {
			t.Fatalf("DeliverSynthetic(%d) = injected %v, error %v", i, injected, err)
		}
	}
	_, injected, err := c.DeliverSynthetic(context.Background(), "overflow", DeliveryOptions{
		Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
			callbacks.Add(1)
			return nil
		},
	})
	if injected || !errors.Is(err, ErrDeliveryInboxFull) {
		t.Fatalf("overflow delivery = injected %v, error %v, want ErrDeliveryInboxFull", injected, err)
	}
	if callbacks.Load() != orchestrator.DefaultDeliveryInboxCapacity {
		t.Fatalf("callback count = %d, want %d", callbacks.Load(), orchestrator.DefaultDeliveryInboxCapacity)
	}
	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	waitState(t, c, false)
}

func TestDeliverSyntheticRejectsIdleCallbackFailureWithoutStarting(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	boom := errors.New("admission denied")
	turnID, injected, err := c.DeliverSynthetic(context.Background(), "scheduled prompt", DeliveryOptions{
		Admission: func(_ context.Context, id string, mode DeliveryMode, _ *orchestrator.Event) error {
			if id == "" || mode != DeliveryModeNewTurn {
				t.Errorf("callback identity = %q/%q", id, mode)
			}
			return boom
		},
	})
	if turnID != "" || injected || !errors.Is(err, boom) {
		t.Fatalf("DeliverSynthetic() = %q, %v, %v, want admission error", turnID, injected, err)
	}
	if c.TurnInProgress() || c.TurnID() != "" || len(c.Replay(0)) != 0 || provider.CallCount() != 0 {
		t.Fatalf("failed idle admission changed turn=%q active=%v events=%d calls=%d", c.TurnID(), c.TurnInProgress(), len(c.Replay(0)), provider.CallCount())
	}
}

func TestStartTurnRejectsBusyChatWhileAdmissionCallbackWaits(t *testing.T) {
	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	var providerReleaseOnce sync.Once
	releaseProvider := func() { providerReleaseOnce.Do(func() { close(provider.release) }) }
	defer releaseProvider()
	if err := c.StartTurn(testAuthContext(), "initial"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseCallback := func() { releaseOnce.Do(func() { close(release) }) }
	deliveryDone := make(chan error, 1)
	go func() {
		_, _, err := c.DeliverSynthetic(context.Background(), "synthetic", DeliveryOptions{
			Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
				close(entered)
				<-release
				return nil
			},
		})
		deliveryDone <- err
	}()
	<-entered
	startDone := make(chan error, 1)
	go func() { startDone <- c.StartTurn(context.Background(), "another turn") }()
	select {
	case err := <-startDone:
		if !errors.Is(err, ErrTurnInProgress) {
			t.Fatalf("StartTurn() during admission = %v, want ErrTurnInProgress", err)
		}
	case <-time.After(time.Second):
		releaseCallback()
		t.Fatal("StartTurn() waited for the active delivery callback")
	}
	releaseCallback()
	if err := <-deliveryDone; err != nil {
		t.Fatalf("DeliverSynthetic() error = %v", err)
	}
	releaseProvider()
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
}

func TestDeliverSyntheticCancellationCancelsAdmissionCallback(t *testing.T) {
	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "initial"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)
	entered := make(chan struct{})
	delivered := make(chan error, 1)
	go func() {
		_, _, err := c.DeliverSynthetic(context.Background(), "cancelled delivery", DeliveryOptions{
			Admission: func(ctx context.Context, _ string, _ DeliveryMode, _ *orchestrator.Event) error {
				close(entered)
				<-ctx.Done()
				return ctx.Err()
			},
		})
		delivered <- err
	}()
	<-entered
	if err := c.CancelTurn(testAPIKeyID); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}
	if err := <-delivered; !errors.Is(err, ErrDeliveryCancelled) {
		t.Fatalf("DeliverSynthetic() error = %v, want ErrDeliveryCancelled", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCancelled)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, message := range c.history {
		if message.Content == "cancelled delivery" {
			t.Fatal("cancelled admission changed history")
		}
	}
	for _, event := range c.events {
		if event.Type == orchestrator.EventAgentArtifact {
			t.Fatal("cancelled admission emitted its event")
		}
	}
}

func TestConcurrentSyntheticDeliveriesRemainOrderedAndIndependent(t *testing.T) {
	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "initial"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)
	const count = 8
	start := make(chan struct{})
	acceptedOrder := make(chan string, count)
	type result struct {
		id       string
		injected bool
		err      error
	}
	results := make(chan result, count)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			message := fmt.Sprintf("parallel-%d", i)
			id, injected, err := c.DeliverSynthetic(context.Background(), message, DeliveryOptions{
				Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
					acceptedOrder <- message
					return nil
				},
			})
			results <- result{id: id, injected: injected, err: err}
		}(i)
	}
	close(start)
	wg.Wait()
	close(acceptedOrder)
	close(results)
	turnID := c.TurnID()
	ordered := make([]string, 0, count)
	for message := range acceptedOrder {
		ordered = append(ordered, message)
	}
	for result := range results {
		if result.err != nil || !result.injected || result.id != turnID {
			t.Errorf("delivery result = %+v, want accepted injection into %q", result, turnID)
		}
	}
	if len(ordered) != count {
		t.Fatalf("accepted callback count = %d, want %d", len(ordered), count)
	}
	close(provider.release)
	waitForCall(t, provider, 2)
	calls := provider.RecordedMessages()
	users := make([]orchestrator.Message, 0)
	for _, message := range calls[1] {
		if message.Role == "user" {
			users = append(users, message)
		}
	}
	if len(users) != count+1 || users[0].Content != "initial" {
		t.Fatalf("second provider user messages = %+v", users)
	}
	for i, expected := range ordered {
		if users[i+1].Content != expected {
			t.Errorf("provider input[%d] = %q, want accepted order %q", i, users[i+1].Content, expected)
		}
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, expected := range ordered {
		occurrences := 0
		for _, message := range c.history {
			if message.Role == "user" && message.Content == expected {
				occurrences++
			}
		}
		if occurrences != 1 {
			t.Errorf("history occurrences for %q = %d, want 1", expected, occurrences)
		}
	}
}

func TestSyntheticAcceptancePersistsMirroredHistory(t *testing.T) {
	provider := newBlockingProvider()
	store := newFakeContextStore()
	mgr, _ := newTestManager(t, provider, Config{ContextStore: store})
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "initial"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)
	waitForUpsertMessages(t, store, testChatID, 1)
	if _, injected, err := c.DeliverSynthetic(context.Background(), "persisted prompt", DeliveryOptions{}); err != nil || !injected {
		t.Fatalf("DeliverSynthetic() injected=%v error=%v", injected, err)
	}
	upsert := waitForUpsertMessages(t, store, testChatID, 2)
	messages, err := decodeContext(upsert.context)
	if err != nil {
		t.Fatalf("decodeContext() error = %v", err)
	}
	occurrences := 0
	for _, message := range messages {
		if message.Role == "user" && message.Content == "persisted prompt" {
			occurrences++
		}
	}
	if occurrences != 1 {
		t.Fatalf("persisted prompt occurrences = %d, messages=%+v", occurrences, messages)
	}
	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
}

func TestNormalizeDeliveryEventFillsMissingEnvelopeFields(t *testing.T) {
	turnID := orchestrator.NewCompletionID()
	event := normalizeDeliveryEvent(orchestrator.Event{Type: "cron.triggered", Payload: map[string]any{}}, turnID)
	if event.ID == "" || event.Timestamp.IsZero() || event.Seq != 0 || event.ChatID != "" || event.TurnID != nil {
		t.Fatalf("normalized event = %+v", event)
	}
}

func TestDeliverSyntheticRejectsCancellationWhileWaitingForAdmission(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &cancelOnSecondErr{Context: base, cancel: cancel}
	callbacks := 0
	if _, _, err := c.DeliverSynthetic(ctx, "scheduled prompt", DeliveryOptions{
		Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
			callbacks++
			return nil
		},
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("DeliverSynthetic() error = %v, want context.Canceled", err)
	}
	if callbacks != 0 || c.TurnInProgress() || len(c.Replay(0)) != 0 || provider.CallCount() != 0 {
		t.Fatal("cancelled waiting admission changed the chat")
	}
}

func TestNewTurnAdmissionCommitsAfterRequestCancellation(t *testing.T) {
	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	ctx, cancel := context.WithCancel(testAuthContext())
	defer cancel()
	var durableAdmission atomic.Bool
	turnID, injected, err := c.DeliverSynthetic(ctx, "durably accepted", DeliveryOptions{
		Admission: func(callbackCtx context.Context, _ string, mode DeliveryMode, _ *orchestrator.Event) error {
			if mode != DeliveryModeNewTurn {
				t.Errorf("admission mode = %q, want new turn", mode)
			}
			if callbackCtx.Err() != nil {
				t.Errorf("admission context was cancelled before durable success: %v", callbackCtx.Err())
			}
			durableAdmission.Store(true)
			cancel()
			return nil
		},
	})
	if err != nil || injected || turnID == "" || !durableAdmission.Load() {
		t.Fatalf("DeliverSynthetic() = %q, %v, %v; durable admission=%v", turnID, injected, err, durableAdmission.Load())
	}
	waitForCall(t, provider, 1)
	c.mu.Lock()
	accepted := 0
	for _, message := range c.history {
		if message.Role == "user" && message.Content == "durably accepted" {
			accepted++
		}
	}
	c.mu.Unlock()
	if accepted != 1 {
		t.Fatalf("accepted prompt occurrences = %d, want 1", accepted)
	}
	if err := c.CancelTurn(testAPIKeyID); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCancelled)
	waitState(t, c, false)
	c.mu.Lock()
	defer c.mu.Unlock()
	accepted = 0
	for _, message := range c.history {
		if message.Role == "user" && message.Content == "durably accepted" {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted prompt occurrences after cancellation = %d, want 1", accepted)
	}
}

func TestDeliverSyntheticRejectsBlankAndCancelledRequests(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	if _, _, err := c.DeliverSynthetic(context.Background(), "  \n", DeliveryOptions{}); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("blank delivery error = %v, want ErrInvalidMessage", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := c.DeliverSynthetic(ctx, "cancelled", DeliveryOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled delivery error = %v, want context.Canceled", err)
	}
	if c.TurnInProgress() || c.TurnID() != "" || len(c.Replay(0)) != 0 || provider.CallCount() != 0 {
		t.Fatal("invalid delivery changed the chat")
	}
}

func TestDeliverSyntheticCannotOverrideTurnLifecycleEvents(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	for _, eventType := range []string{
		orchestrator.EventTurnStarted,
		orchestrator.EventTurnCompleted,
		orchestrator.EventTurnCancelled,
		orchestrator.EventTurnFailed,
		orchestrator.EventPing,
	} {
		event := orchestrator.NewEvent(eventType, nil, map[string]any{})
		turnID, injected, err := c.DeliverSynthetic(testAuthContext(), "scheduled prompt", DeliveryOptions{Event: &event})
		if err != nil || injected || turnID == "" {
			t.Fatalf("DeliverSynthetic(%q) = %q, %v, %v", eventType, turnID, injected, err)
		}
		waitState(t, c, false)
		starts, completed, cancelled, failed := 0, 0, 0, 0
		for _, buffered := range c.Replay(0) {
			if buffered.TurnID == nil || *buffered.TurnID != turnID {
				continue
			}
			switch buffered.Type {
			case orchestrator.EventTurnStarted:
				starts++
			case orchestrator.EventTurnCompleted:
				completed++
			case orchestrator.EventTurnCancelled:
				cancelled++
			case orchestrator.EventTurnFailed:
				failed++
			}
		}
		if starts != 1 || completed != 1 || cancelled != 0 || failed != 0 {
			t.Fatalf("%q lifecycle events = %d/%d/%d/%d", eventType, starts, completed, cancelled, failed)
		}
	}
}

func TestActiveDeliveryBeforeTurnStartedDefersSuppliedEvent(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = turnID
	c.turnDone = make(chan struct{})
	c.turnCtx = context.Background()
	c.deliveryInbox = orchestrator.NewDeliveryInbox(1)
	c.history = append(c.history, orchestrator.Message{Role: "user", Content: "initial"})
	inbox := c.deliveryInbox
	c.mu.Unlock()
	event := orchestrator.NewEvent(orchestrator.EventAgentArtifact, nil, map[string]any{"turn_id": "stale"})
	gotID, injected, err := c.DeliverSynthetic(context.Background(), "synthetic", DeliveryOptions{Event: &event})
	if err != nil || !injected || gotID != turnID {
		t.Fatalf("DeliverSynthetic() = %q, %v, %v", gotID, injected, err)
	}
	if len(c.Replay(0)) != 0 {
		t.Fatalf("event emitted before turn.started: %+v", c.Replay(0))
	}
	inbox.Close()
	c.appendTerminalEvent(orchestrator.NewEvent(orchestrator.EventTurnCancelled, nil, map[string]any{"turn_id": turnID}), turnID)
	events := c.Replay(0)
	if len(events) != 3 || events[0].Type != orchestrator.EventTurnStarted || events[1].Type != orchestrator.EventAgentArtifact || events[2].Type != orchestrator.EventTurnCancelled {
		t.Fatalf("events = %+v, want start, supplied event, cancelled", events)
	}
	if events[1].Payload["turn_id"] != turnID || events[1].TurnID == nil || *events[1].TurnID != turnID {
		t.Fatalf("supplied event identity = %+v", events[1])
	}
}

func TestTerminalWithoutRuntimeStartAddsOneStartBeforePendingEvent(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = turnID
	c.turnDone = make(chan struct{})
	c.deliveryInbox = orchestrator.NewDeliveryInbox(1)
	c.history = append(c.history, orchestrator.Message{Role: "user", Content: "scheduled"})
	c.pendingDeliveryEvents = []orchestrator.Event{
		normalizeDeliveryEvent(orchestrator.NewEvent(orchestrator.EventAgentArtifact, nil, map[string]any{"turn_id": "stale"}), turnID),
	}
	inbox := c.deliveryInbox
	c.mu.Unlock()
	inbox.Close()
	c.appendTerminalEvent(orchestrator.NewEvent(orchestrator.EventTurnCancelled, nil, map[string]any{"turn_id": turnID}), turnID)
	events := c.Replay(0)
	if len(events) != 3 || events[0].Type != orchestrator.EventTurnStarted || events[1].Type != orchestrator.EventAgentArtifact || events[2].Type != orchestrator.EventTurnCancelled {
		t.Fatalf("events = %+v, want start, supplied event, cancelled", events)
	}
	for _, event := range events {
		if event.TurnID == nil || *event.TurnID != turnID {
			t.Errorf("event turn id = %v, want %q", event.TurnID, turnID)
		}
	}
	if events[1].Payload["turn_id"] != turnID {
		t.Errorf("pending event payload turn_id = %v, want %q", events[1].Payload["turn_id"], turnID)
	}
}

func TestDeliverSyntheticRejectsWhenManagerIsDraining(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	mgr.BeginDrain()
	callbacks := 0
	turnID, injected, err := c.DeliverSynthetic(context.Background(), "scheduled prompt", DeliveryOptions{
		Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
			callbacks++
			return nil
		},
	})
	if !errors.Is(err, ErrDraining) || turnID != "" || injected || callbacks != 0 {
		t.Fatalf("DeliverSynthetic() = %q, %v, %v, callback count %d", turnID, injected, err, callbacks)
	}
	if c.TurnInProgress() || len(c.Replay(0)) != 0 || provider.CallCount() != 0 {
		t.Fatal("draining admission changed the chat")
	}
}
