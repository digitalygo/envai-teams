package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func assertAnonymizationFinishedEnvelope(t *testing.T, e orchestrator.Event, wantStatus string) {
	t.Helper()
	if e.Type != orchestrator.EventTurnAnonymizationFinished {
		t.Fatalf("finished event type = %q, want turn.anonymization.finished", e.Type)
	}
	if e.V != 3 {
		t.Fatalf("finished V = %d, want 3", e.V)
	}
	if e.Agent != nil {
		t.Fatalf("finished agent = %+v, want null", e.Agent)
	}
	if e.TurnID == nil {
		t.Fatal("finished turn_id envelope is null")
	}
	if e.Seq <= 0 {
		t.Fatalf("finished seq = %d, want positive", e.Seq)
	}
	if len(e.Payload) != 2 {
		t.Fatalf("finished payload = %+v, want exactly turn_id and status", e.Payload)
	}
	if e.Payload["turn_id"] != *e.TurnID {
		t.Fatalf("finished payload turn_id = %v, envelope = %v", e.Payload["turn_id"], *e.TurnID)
	}
	if e.Payload["status"] != wantStatus {
		t.Fatalf("finished status = %v, want %q", e.Payload["status"], wantStatus)
	}
	for _, forbidden := range []string{"error", "message", "code", "input", "dictionary_delta", "dictionary_revision", "alice@example.test"} {
		if _, ok := e.Payload[forbidden]; ok {
			t.Fatalf("finished payload contains forbidden key %q: %+v", forbidden, e.Payload)
		}
	}
}

func findFinishedEvent(events []orchestrator.Event) (orchestrator.Event, int) {
	for idx, e := range events {
		if e.Type == orchestrator.EventTurnAnonymizationFinished {
			return e, idx
		}
	}
	return orchestrator.Event{}, -1
}

func TestTurnAnonymizationFinishedSucceededLiveAndReplay(t *testing.T) {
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
	if countEvents(currentChat.Replay(0), orchestrator.EventTurnAnonymizationFinished) != 0 {
		t.Fatalf("finished emitted before preflight completed: %+v", currentChat.Replay(0))
	}
	close(analyzer.release)
	deadline := time.After(10 * time.Second)
	var liveFinished orchestrator.Event
	for liveFinished.Type != orchestrator.EventTurnAnonymizationFinished {
		select {
		case ev := <-live:
			if ev.Type == orchestrator.EventTurnAnonymizationFinished {
				liveFinished = ev
			}
		case <-deadline:
			t.Fatal("finished was not fanned out live")
		}
	}
	assertAnonymizationFinishedEnvelope(t, liveFinished, "succeeded")
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	events := currentChat.Replay(0)
	finished, idx := findFinishedEvent(events)
	if idx == -1 {
		t.Fatalf("finished missing in replay: %+v", events)
	}
	assertAnonymizationFinishedEnvelope(t, finished, "succeeded")
	if liveFinished.Seq != finished.Seq {
		t.Fatalf("live seq %d != replay seq %d", liveFinished.Seq, finished.Seq)
	}
	if countEvents(events, orchestrator.EventTurnAnonymizationFinished) != 1 {
		t.Fatalf("finished count = %d, want 1", countEvents(events, orchestrator.EventTurnAnonymizationFinished))
	}
	if idx < 3 || events[idx-1].Type != orchestrator.EventTurnDictionaryDelta || events[idx-2].Type != orchestrator.EventTurnStarted {
		t.Fatalf("finished index %d not after started+delta: %+v", idx, events)
	}
	if events[idx].Seq != events[idx-1].Seq+1 {
		t.Fatalf("finished seq %d != delta seq %d + 1", events[idx].Seq, events[idx-1].Seq)
	}
	for index := 1; index < len(events); index++ {
		if events[index].Seq <= events[index-1].Seq {
			t.Fatalf("seq not increasing at %d", index)
		}
	}
	provider.mu.Lock()
	calls := provider.calls
	provider.mu.Unlock()
	if calls == 0 {
		t.Fatal("provider was not called on success")
	}
	wire, err := json.Marshal(events)
	if err != nil || strings.Contains(string(wire), "alice@example.test") && countEvents(events, orchestrator.EventTurnDictionaryDelta) == 0 {
		t.Fatalf("wire check error=%v wire=%s", err, wire)
	}
	replayed := currentChat.Replay(finished.Seq - 1)
	if len(replayed) == 0 || replayed[0].Type != orchestrator.EventTurnAnonymizationFinished {
		t.Fatalf("replay from finished seq = %+v, want finished first", replayed)
	}
	if finished.Payload["status"] != "succeeded" {
		t.Fatalf("replayed finished status = %v", finished.Payload)
	}
}

func TestTurnAnonymizationFinishedFailedOnAnalyzerError(t *testing.T) {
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
	close(analyzer.release)
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" {
		t.Fatalf("terminal = %+v", terminal.Payload)
	}
	events := currentChat.Replay(0)
	finished, idx := findFinishedEvent(events)
	if idx == -1 {
		t.Fatalf("finished missing on analyzer failure: %+v", events)
	}
	assertAnonymizationFinishedEnvelope(t, finished, "failed")
	if events[0].Type != orchestrator.EventTurnAnonymizationStarted || events[1].Type != orchestrator.EventTurnStarted || events[2].Type != orchestrator.EventTurnDictionaryDelta || events[3].Type != orchestrator.EventTurnAnonymizationFinished {
		t.Fatalf("order = %v/%v/%v/%v, want started-anon, started, delta, finished", events[0].Type, events[1].Type, events[2].Type, events[3].Type)
	}
	if idx != 3 {
		t.Fatalf("finished index = %d, want 3", idx)
	}
	if countEvents(events, orchestrator.EventTurnAnonymizationFinished) != 1 {
		t.Fatalf("finished count = %d, want 1", countEvents(events, orchestrator.EventTurnAnonymizationFinished))
	}
	provider.mu.Lock()
	calls := provider.calls
	provider.mu.Unlock()
	if calls != 0 {
		t.Fatalf("provider calls after failure = %d, want 0", calls)
	}
	wire, err := json.Marshal(finished)
	if err != nil || strings.Contains(string(wire), "alice@example.test") || strings.Contains(string(wire), "invalid") {
		t.Fatalf("finished wire leaked raw or error: %s error=%v", wire, err)
	}
}

func TestTurnAnonymizationFinishedCancelledOnUserCancel(t *testing.T) {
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
	finished, idx := findFinishedEvent(events)
	if idx == -1 {
		t.Fatalf("finished missing on cancel: %+v", events)
	}
	assertAnonymizationFinishedEnvelope(t, finished, "cancelled")
	if events[idx-1].Type != orchestrator.EventTurnDictionaryDelta || events[idx-2].Type != orchestrator.EventTurnStarted {
		t.Fatalf("finished not after started+delta: %+v", events)
	}
	if countEvents(events, orchestrator.EventTurnAnonymizationFinished) != 1 {
		t.Fatalf("finished count = %d, want 1", countEvents(events, orchestrator.EventTurnAnonymizationFinished))
	}
	provider.mu.Lock()
	calls := provider.calls
	provider.mu.Unlock()
	if calls != 0 {
		t.Fatalf("provider calls after cancel = %d, want 0", calls)
	}
}

func TestTurnAnonymizationFinishedFailedOnAnalyzerTimeoutWhileActive(t *testing.T) {
	provider := &chatPrivacyProvider{}
	analyzer := newBlockingPrivacyAnalyzer()
	analyzer.mu.Lock()
	analyzer.failErr = fmt.Errorf("%w: %w", pii.ErrTransport, context.DeadlineExceeded)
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
	currentChat.mu.Lock()
	turnCtx := currentChat.turnCtx
	currentChat.mu.Unlock()
	if turnCtx == nil || turnCtx.Err() != nil {
		t.Fatalf("turnCtx should be active before release, err=%v", turnCtx.Err())
	}
	close(analyzer.release)
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" {
		t.Fatalf("terminal = %+v", terminal.Payload)
	}
	events := currentChat.Replay(0)
	finished, _ := findFinishedEvent(events)
	if finished.Payload["status"] != "failed" {
		t.Fatalf("timeout finished = %+v, want failed (not cancelled)", finished.Payload)
	}
	assertAnonymizationFinishedEnvelope(t, finished, "failed")
}

func TestTurnAnonymizationFinishedOnSetupFailureBeforeStarted(t *testing.T) {
	provider := &chatPrivacyProvider{}
	entered := make(chan struct{}, 8)
	_, currentChat, capture, store := newPrivacyChat(t, provider, "success", entered)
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
	if terminal.Payload["code"] != "pii_preflight_failed" || capture == nil || capture.calls != 0 {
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
	finished, idx := findFinishedEvent(events)
	if idx == -1 {
		t.Fatalf("finished missing on setup failure before started: %+v", events)
	}
	assertAnonymizationFinishedEnvelope(t, finished, "failed")
	if events[0].Type != orchestrator.EventTurnStarted || events[1].Type != orchestrator.EventTurnDictionaryDelta || events[2].Type != orchestrator.EventTurnAnonymizationFinished {
		t.Fatalf("order = %v/%v/%v, want started, delta, finished", events[0].Type, events[1].Type, events[2].Type)
	}
	if input, _ := events[0].Payload["input"].(string); input != "" {
		t.Fatalf("failed preflight started input = %q, want empty", input)
	}
	store.mu.Lock()
	saveCalls := store.saveCalls
	store.mu.Unlock()
	if saveCalls != 0 {
		t.Fatalf("preflight saves=%d, want 0", saveCalls)
	}
}

func TestTurnAnonymizationFinishedAbsentWhenOptedOut(t *testing.T) {
	provider := &chatPrivacyProvider{}
	analyzer := newBlockingPrivacyAnalyzer()
	_, currentChat, _ := newBlockingPrivacyChat(t, provider, analyzer)
	if err := currentChat.StartTurn(testAuthContext(), "Please contact alice@example.test"); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	events := currentChat.Replay(0)
	if countEvents(events, orchestrator.EventTurnAnonymizationFinished) != 0 {
		t.Fatalf("opted-out events contained anonymization finished: %+v", events)
	}
	if len(events) == 0 || events[0].Type != orchestrator.EventTurnStarted {
		t.Fatalf("opted-out first event = %+v, want turn.started", events)
	}
	if analyzer.callCount() != 0 {
		t.Fatalf("PII analyzer calls for opt-out = %d, want 0", analyzer.callCount())
	}
}

func TestTurnAnonymizationFinishedSnapshotIgnoresLaterCancel(t *testing.T) {
	analyzer := newBlockingPrivacyAnalyzer()
	provider := newBlockingProvider()
	_, currentChat, _ := newBlockingPrivacyChat(t, provider, analyzer)
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Please contact alice@example.test", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-analyzer.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("analyzer was not entered")
	}
	close(analyzer.release)
	waitForCall(t, provider, 1)
	finishedBefore, idxBefore := findFinishedEvent(currentChat.Replay(0))
	if idxBefore == -1 || finishedBefore.Payload["status"] != "succeeded" {
		t.Fatalf("finished before cancel = %+v idx=%d, want succeeded", finishedBefore.Payload, idxBefore)
	}
	if err := currentChat.CancelTurn(testAPIKeyID); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, currentChat, orchestrator.EventTurnCancelled)
	events := currentChat.Replay(0)
	finished, _ := findFinishedEvent(events)
	assertAnonymizationFinishedEnvelope(t, finished, "succeeded")
	if countEvents(events, orchestrator.EventTurnAnonymizationFinished) != 1 {
		t.Fatalf("finished count after later cancel = %d, want 1", countEvents(events, orchestrator.EventTurnAnonymizationFinished))
	}
}

func TestTurnAnonymizationFinishedSnapshotIgnoresLaterProviderError(t *testing.T) {
	provider := newOKProvider()
	provider.mu.Lock()
	provider.err = errors.New("provider boom")
	provider.mu.Unlock()
	analyzer := newBlockingPrivacyAnalyzer()
	close(analyzer.release)
	_, currentChat, _ := newBlockingPrivacyChat(t, provider, analyzer)
	if err := currentChat.StartAnonymizedTurn(testAuthContext(), "Please contact alice@example.test", nil, nil); err != nil {
		t.Fatal(err)
	}
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	events := currentChat.Replay(0)
	finished, _ := findFinishedEvent(events)
	assertAnonymizationFinishedEnvelope(t, finished, "succeeded")
	if countEvents(events, orchestrator.EventTurnAnonymizationFinished) != 1 {
		t.Fatalf("finished count after provider error = %d, want 1", countEvents(events, orchestrator.EventTurnAnonymizationFinished))
	}
	if provider.CallCount() == 0 {
		t.Fatal("provider was not called")
	}
	_ = terminal
}

func TestTurnAnonymizationFinishedPendingAdjacency(t *testing.T) {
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
	c.privacyAnonymizationOutcome = "succeeded"
	c.privacyAnonymizationOutcomeCaptured = true
	c.privacyAnonymizationFinishedEmitted = false
	c.pendingDeliveryEvents = []orchestrator.Event{validPendingCronWakeupEvent(turnID)}
	c.mu.Unlock()
	if err := c.appendEventForTurn(orchestrator.NewEvent(orchestrator.EventTurnStarted, nil, map[string]any{"turn_id": turnID, "input": "[EMAIL_1]"}), turnID); err != nil {
		t.Fatal(err)
	}
	events := c.Replay(0)
	if len(events) != 4 || events[0].Type != orchestrator.EventTurnStarted || events[1].Type != orchestrator.EventTurnDictionaryDelta || events[2].Type != orchestrator.EventTurnAnonymizationFinished || events[3].Type != orchestrator.EventChatCronWakeup {
		t.Fatalf("after started events = %+v, want started, delta, finished, pending", events)
	}
	for index := 1; index < len(events); index++ {
		if events[index].Seq != events[index-1].Seq+1 {
			t.Fatalf("non-contiguous seq at %d: %d, %d", index, events[index-1].Seq, events[index].Seq)
		}
	}
	assertAnonymizationFinishedEnvelope(t, events[2], "succeeded")
}

func TestTurnAnonymizationFinishedEnsureAdjacency(t *testing.T) {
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
	c.privacyAnonymizationOutcome = "failed"
	c.privacyAnonymizationOutcomeCaptured = true
	c.pendingDeliveryEvents = []orchestrator.Event{validPendingCronWakeupEvent(turnID)}
	c.ensureTurnStartedLocked(turnID)
	c.mu.Unlock()
	events := c.Replay(0)
	if len(events) != 3 || events[0].Type != orchestrator.EventTurnDictionaryDelta || events[1].Type != orchestrator.EventTurnAnonymizationFinished || events[2].Type != orchestrator.EventChatCronWakeup {
		t.Fatalf("events = %+v, want delta, finished, pending", events)
	}
	assertAnonymizationFinishedEnvelope(t, events[1], "failed")
}

func TestCapturePrivacyAnonymizationOutcomeClassification(t *testing.T) {
	active := context.Background()
	parentCanceled, cancelParent := context.WithCancel(active)
	cancelParent()
	childCanceled, cancelChild := context.WithCancel(active)
	cancelChild()
	parentExpired, expireParent := context.WithDeadline(active, time.Now().Add(-time.Second))
	defer expireParent()

	cases := []struct {
		name   string
		parent context.Context
		child  context.Context
		err    error
		want   string
	}{
		{name: "nil both active", parent: active, child: active, err: nil, want: "succeeded"},
		{name: "analyzer canceled while both active", parent: active, child: active, err: context.Canceled, want: "failed"},
		{name: "wrapped analyzer canceled while both active", parent: active, child: active, err: fmt.Errorf("outer: %w", context.Canceled), want: "failed"},
		{name: "parent canceled nil err", parent: parentCanceled, child: parentCanceled, err: nil, want: "cancelled"},
		{name: "parent canceled with err", parent: parentCanceled, child: parentCanceled, err: context.Canceled, want: "cancelled"},
		{name: "child-only canceled nil err", parent: active, child: childCanceled, err: nil, want: "failed"},
		{name: "child-only canceled with err", parent: active, child: childCanceled, err: context.Canceled, want: "failed"},
		{name: "parent deadline exceeded", parent: parentExpired, child: parentExpired, err: nil, want: "failed"},
		{name: "deadline", parent: active, child: active, err: context.DeadlineExceeded, want: "failed"},
		{name: "wrapped deadline", parent: active, child: active, err: fmt.Errorf("%w: %w", pii.ErrTransport, context.DeadlineExceeded), want: "failed"},
		{name: "invalid response", parent: active, child: active, err: pii.ErrInvalidResponse, want: "failed"},
		{name: "claim", parent: active, child: active, err: pii.ErrClaim, want: "failed"},
		{name: "placeholder", parent: active, child: active, err: pii.ErrPlaceholder, want: "failed"},
		{name: "wrapped claim", parent: active, child: active, err: fmt.Errorf("pii: persist turn delta: %w", pii.ErrClaim), want: "failed"},
		{name: "generic", parent: active, child: active, err: errors.New("boom"), want: "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := privacyPreflightOutcome(tc.parent, tc.child, tc.err); got != tc.want {
				t.Fatalf("outcome = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCapturePrivacyAnonymizationOutcomeGuards(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	otherID := orchestrator.NewCompletionID()
	active := context.Background()
	if gotOutcome, gotErr := c.capturePrivacyAnonymizationOutcome(turnID, active, nil); gotOutcome != "" || !errors.Is(gotErr, pii.ErrClaim) {
		t.Fatalf("capture without active turn = %q, %v; want empty outcome and ErrClaim", gotOutcome, gotErr)
	}
	if c.mu.TryLock() {
		c.mu.Unlock()
	}
	c.mu.Lock()
	var captured bool
	captured = c.privacyAnonymizationOutcomeCaptured
	c.mu.Unlock()
	if captured {
		t.Fatal("capture without active turn captured outcome")
	}
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = turnID
	c.privacyEnabled = true
	c.privacyAnonymizationOutcome = ""
	c.privacyAnonymizationOutcomeCaptured = false
	c.mu.Unlock()
	if gotOutcome, gotErr := c.capturePrivacyAnonymizationOutcome(otherID, active, nil); gotOutcome != "" || !errors.Is(gotErr, pii.ErrClaim) {
		t.Fatalf("stale turn capture = %q, %v; want empty outcome and ErrClaim", gotOutcome, gotErr)
	}
	c.mu.Lock()
	captured = c.privacyAnonymizationOutcomeCaptured
	c.mu.Unlock()
	if captured {
		t.Fatal("stale turn capture captured outcome")
	}
	if gotOutcome, gotErr := c.capturePrivacyAnonymizationOutcome(turnID, active, pii.ErrInvalidResponse); gotOutcome != "failed" || gotErr != nil {
		t.Fatalf("preflight failure capture = %q, %v; want failed outcome and nil error", gotOutcome, gotErr)
	}
	if gotOutcome, gotErr := c.capturePrivacyAnonymizationOutcome(turnID, active, nil); gotOutcome != "failed" || gotErr != nil {
		t.Fatalf("duplicate capture = %q, %v; want failed outcome and nil error", gotOutcome, gotErr)
	}
	c.mu.Lock()
	outcome := c.privacyAnonymizationOutcome
	c.mu.Unlock()
	if outcome != "failed" {
		t.Fatalf("duplicate capture overwrote outcome with %q, want failed", outcome)
	}
	c.mu.Lock()
	c.terminalDone = true
	c.privacyAnonymizationOutcome = ""
	c.privacyAnonymizationOutcomeCaptured = false
	c.mu.Unlock()
	if gotOutcome, gotErr := c.capturePrivacyAnonymizationOutcome(turnID, active, nil); gotOutcome != "" || !errors.Is(gotErr, pii.ErrClaim) {
		t.Fatalf("terminal capture = %q, %v; want empty outcome and ErrClaim", gotOutcome, gotErr)
	}
	c.mu.Lock()
	captured = c.privacyAnonymizationOutcomeCaptured
	c.mu.Unlock()
	if captured {
		t.Fatal("terminal capture captured outcome")
	}
	c.mu.Lock()
	c.terminalDone = false
	c.privacyEnabled = false
	c.privacyAnonymizationOutcome = ""
	c.privacyAnonymizationOutcomeCaptured = false
	c.mu.Unlock()
	if gotOutcome, gotErr := c.capturePrivacyAnonymizationOutcome(turnID, active, nil); gotOutcome != "" || !errors.Is(gotErr, pii.ErrClaim) {
		t.Fatalf("opt-out capture = %q, %v; want empty outcome and ErrClaim", gotOutcome, gotErr)
	}
	c.mu.Lock()
	captured = c.privacyAnonymizationOutcomeCaptured
	c.mu.Unlock()
	if captured {
		t.Fatal("opt-out capture captured outcome")
	}
	c.mu.Lock()
	c.privacyEnabled = true
	c.invalidated = true
	c.privacyAnonymizationOutcomeCaptured = false
	c.mu.Unlock()
	if gotOutcome, gotErr := c.capturePrivacyAnonymizationOutcome(turnID, active, nil); gotOutcome != "" || !errors.Is(gotErr, pii.ErrClaim) {
		t.Fatalf("invalidated capture = %q, %v; want empty outcome and ErrClaim", gotOutcome, gotErr)
	}
	c.mu.Lock()
	captured = c.privacyAnonymizationOutcomeCaptured
	c.mu.Unlock()
	if captured {
		t.Fatal("invalidated capture captured outcome")
	}
}

func TestAppendAnonymizationFinishedGuards(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = turnID
	c.privacyEnabled = true
	c.privacyInitialDeltaEmitted = true
	c.privacyAnonymizationOutcome = "succeeded"
	c.privacyAnonymizationOutcomeCaptured = false
	c.mu.Unlock()
	c.mu.Lock()
	c.appendAnonymizationFinishedLocked(turnID)
	c.mu.Unlock()
	if len(c.Replay(0)) != 0 {
		t.Fatalf("finished emitted without captured outcome: %+v", c.Replay(0))
	}
	c.mu.Lock()
	c.privacyAnonymizationOutcomeCaptured = true
	c.privacyAnonymizationOutcome = "bogus"
	c.appendAnonymizationFinishedLocked(turnID)
	c.mu.Unlock()
	if len(c.Replay(0)) != 0 {
		t.Fatalf("finished emitted with invalid status: %+v", c.Replay(0))
	}
	c.mu.Lock()
	c.privacyAnonymizationOutcome = "failed"
	c.appendAnonymizationFinishedLocked(turnID)
	c.mu.Unlock()
	events := c.Replay(0)
	if len(events) != 1 {
		t.Fatalf("finished events = %+v, want 1", events)
	}
	assertAnonymizationFinishedEnvelope(t, events[0], "failed")
}

func TestAppendAnonymizationFinishedRequiresDeltaAndOnce(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = turnID
	c.privacyEnabled = true
	c.privacyInitialDeltaEmitted = false
	c.privacyAnonymizationOutcome = "succeeded"
	c.privacyAnonymizationOutcomeCaptured = true
	c.appendAnonymizationFinishedLocked(turnID)
	c.mu.Unlock()
	if len(c.Replay(0)) != 0 {
		t.Fatalf("finished emitted before initial delta: %+v", c.Replay(0))
	}
	c.mu.Lock()
	c.privacyInitialDeltaEmitted = true
	c.appendAnonymizationFinishedLocked(turnID)
	c.appendAnonymizationFinishedLocked(turnID)
	c.mu.Unlock()
	events := c.Replay(0)
	if countEvents(events, orchestrator.EventTurnAnonymizationFinished) != 1 {
		t.Fatalf("finished count = %d, want 1", countEvents(events, orchestrator.EventTurnAnonymizationFinished))
	}
	assertAnonymizationFinishedEnvelope(t, events[0], "succeeded")
}

func TestAppendAnonymizationFinishedStaleAndTerminalAreDropped(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	otherID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = turnID
	c.privacyEnabled = true
	c.privacyInitialDeltaEmitted = true
	c.privacyAnonymizationOutcome = "succeeded"
	c.privacyAnonymizationOutcomeCaptured = true
	c.appendAnonymizationFinishedLocked(otherID)
	c.mu.Unlock()
	if len(c.Replay(0)) != 0 {
		t.Fatalf("stale finished emitted: %+v", c.Replay(0))
	}
	c.mu.Lock()
	c.terminalDone = true
	c.appendAnonymizationFinishedLocked(turnID)
	c.mu.Unlock()
	if len(c.Replay(0)) != 0 {
		t.Fatalf("terminal finished emitted: %+v", c.Replay(0))
	}
	c.mu.Lock()
	c.terminalDone = false
	c.invalidated = true
	c.appendAnonymizationFinishedLocked(turnID)
	c.mu.Unlock()
	if len(c.Replay(0)) != 0 {
		t.Fatalf("invalidated finished emitted: %+v", c.Replay(0))
	}
}

func TestTurnAnonymizationFinishedLocallyForcedTerminalDerivesFailed(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.terminalDone = false
	c.currentTurnID = turnID
	c.turnStart = time.Now()
	c.privacyEnabled = true
	c.privacyDelta = map[string]string{}
	c.privacyRevision = 1
	c.privacyAnonymizationOutcome = ""
	c.privacyAnonymizationOutcomeCaptured = false
	c.privacyAnonymizationFinishedEmitted = false
	c.turnCtx = context.Background()
	c.mu.Unlock()
	c.closeTurnWithoutRuntimeTerminal(turnID, "interrupted", "turn interrupted by gateway shutdown")
	events := c.Replay(0)
	if len(events) != 4 || events[0].Type != orchestrator.EventTurnStarted || events[1].Type != orchestrator.EventTurnDictionaryDelta || events[2].Type != orchestrator.EventTurnAnonymizationFinished || events[3].Type != orchestrator.EventTurnFailed {
		t.Fatalf("forced events = %+v, want started, delta, finished, failed", events)
	}
	assertAnonymizationFinishedEnvelope(t, events[2], "failed")
}

func TestTurnAnonymizationFinishedLocallyForcedTerminalDerivesCancelled(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.mu.Lock()
	c.turnInProgress = true
	c.terminalDone = false
	c.currentTurnID = turnID
	c.turnStart = time.Now()
	c.privacyEnabled = true
	c.privacyDelta = map[string]string{}
	c.privacyRevision = 1
	c.privacyAnonymizationOutcomeCaptured = false
	c.turnCtx = ctx
	c.mu.Unlock()
	c.closeTurnWithoutRuntimeTerminal(turnID, "interrupted", "turn interrupted by gateway shutdown")
	events := c.Replay(0)
	finished, _ := findFinishedEvent(events)
	if finished.Payload["status"] != "cancelled" {
		t.Fatalf("forced cancelled finished = %+v, want cancelled", finished.Payload)
	}
}

func TestTurnAnonymizationFinishedLocallyForcedPreservesKnownOutcome(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	turnID := orchestrator.NewCompletionID()
	c.mu.Lock()
	c.turnInProgress = true
	c.terminalDone = false
	c.currentTurnID = turnID
	c.turnStart = time.Now()
	c.privacyEnabled = true
	c.privacyDelta = map[string]string{}
	c.privacyRevision = 1
	c.privacyAnonymizationOutcome = "cancelled"
	c.privacyAnonymizationOutcomeCaptured = true
	c.turnCtx = context.Background()
	c.mu.Unlock()
	c.closeTurnWithoutRuntimeTerminal(turnID, "interrupted", "turn interrupted by gateway shutdown")
	events := c.Replay(0)
	finished, _ := findFinishedEvent(events)
	if finished.Payload["status"] != "cancelled" {
		t.Fatalf("preserved finished = %+v, want cancelled", finished.Payload)
	}
	if countEvents(events, orchestrator.EventTurnAnonymizationFinished) != 1 {
		t.Fatalf("finished count = %d, want 1", countEvents(events, orchestrator.EventTurnAnonymizationFinished))
	}
}

func TestTurnAnonymizationFinishedNotSynthesizedWithoutOutcome(t *testing.T) {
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
	c.privacyRevision = 1
	c.privacyAnonymizationOutcomeCaptured = false
	c.ensureTurnStartedLocked(turnID)
	c.mu.Unlock()
	events := c.Replay(0)
	if countEvents(events, orchestrator.EventTurnAnonymizationFinished) != 0 {
		t.Fatalf("finished synthesized without live outcome: %+v", events)
	}
	if len(events) != 1 || events[0].Type != orchestrator.EventTurnDictionaryDelta {
		t.Fatalf("events = %+v, want single delta", events)
	}
}

func TestDeliverSyntheticCannotSupplyAnonymizationFinished(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	event := orchestrator.NewEvent(orchestrator.EventTurnAnonymizationFinished, nil, map[string]any{"turn_id": "spoof", "status": "succeeded"})
	turnID, injected, err := c.DeliverSynthetic(testAuthContext(), "scheduled prompt", DeliveryOptions{Event: &event})
	if err != nil || injected || turnID == "" {
		t.Fatalf("DeliverSynthetic(finished) = %q, %v, %v", turnID, injected, err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if countEvents(c.Replay(0), orchestrator.EventTurnAnonymizationFinished) != 0 {
		t.Fatalf("synthetic finished was buffered: %+v", c.Replay(0))
	}
}

func TestTurnAnonymizationFinishedFailedOnAnalyzerCanceledWhileContextsActive(t *testing.T) {
	provider := &chatPrivacyProvider{}
	analyzer := newBlockingPrivacyAnalyzer()
	analyzer.mu.Lock()
	analyzer.failErr = fmt.Errorf("upstream canceled: %w", context.Canceled)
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
	close(analyzer.release)
	terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" {
		t.Fatalf("terminal = %+v, want pii_preflight_failed", terminal.Payload)
	}
	events := currentChat.Replay(0)
	finished, idx := findFinishedEvent(events)
	if idx == -1 {
		t.Fatalf("finished missing on analyzer canceled error: %+v", events)
	}
	assertAnonymizationFinishedEnvelope(t, finished, "failed")
	provider.mu.Lock()
	calls := provider.calls
	provider.mu.Unlock()
	if calls != 0 {
		t.Fatalf("provider calls = %d, want 0", calls)
	}
}

func TestPreparePrivacyTurnCancellationBeforeRecording(t *testing.T) {
	cases := []struct {
		name         string
		cancelParent bool
		wantOutcome  string
	}{
		{name: "parent cancelled while waiting for lock", cancelParent: true, wantOutcome: "cancelled"},
		{name: "child-only cancelled while waiting for lock", cancelParent: false, wantOutcome: "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			analyzer := newBlockingPrivacyAnalyzer()
			_, currentChat, _ := newBlockingPrivacyChat(t, &chatPrivacyProvider{}, analyzer)
			turnID := orchestrator.NewCompletionID()
			parentCtx, cancelParent := context.WithCancel(context.Background())
			defer cancelParent()
			childCtx, cancelChild := context.WithCancel(parentCtx)
			defer cancelChild()

			currentChat.mu.Lock()
			currentChat.turnInProgress = true
			currentChat.currentTurnID = turnID
			currentChat.turnCtx = parentCtx
			currentChat.turnCancel = cancelParent
			currentChat.privacyEnabled = true
			currentChat.privacyDelta = map[string]string{}
			currentChat.privacyRevision = 0
			currentChat.privacyInitialDeltaEmitted = false
			currentChat.privacyAnonymizationStartedEmitted = false
			currentChat.privacyAnonymizationOutcome = ""
			currentChat.privacyAnonymizationOutcomeCaptured = false
			currentChat.privacyAnonymizationFinishedEmitted = false
			currentChat.mu.Unlock()

			req := &orchestrator.CompletionRequest{CompletionID: turnID}
			history := []orchestrator.Message{{Role: "user", Content: "hello"}}
			claim := &completions.Claim{TurnID: turnID, Token: "tok", Fence: 1}
			identity := auth.Identity{KeyID: testAPIKeyID}
			done := make(chan bool, 1)
			go func() {
				done <- currentChat.preparePrivacyTurn(
					childCtx,
					req,
					history,
					"hello",
					nil,
					nil,
					identity,
					claim,
					false,
					false,
					"model",
				)
			}()

			select {
			case <-analyzer.entered:
			case <-time.After(5 * time.Second):
				t.Fatal("analyzer was not entered")
			}

			currentChat.mu.Lock()
			close(analyzer.release)
			time.Sleep(10 * time.Millisecond)
			if tc.cancelParent {
				cancelParent()
			} else {
				cancelChild()
			}
			currentChat.mu.Unlock()

			select {
			case ok := <-done:
				if !ok {
					t.Fatal("preparePrivacyTurn returned false, want true")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("preparePrivacyTurn did not return")
			}

			currentChat.mu.Lock()
			outcome := currentChat.privacyAnonymizationOutcome
			captured := currentChat.privacyAnonymizationOutcomeCaptured
			turnInput := currentChat.turnInput
			currentChat.mu.Unlock()

			if !captured || outcome != tc.wantOutcome {
				t.Fatalf("captured=%v outcome=%q, want true/%q", captured, outcome, tc.wantOutcome)
			}
			if turnInput != "" {
				t.Fatalf("turnInput = %q, want empty", turnInput)
			}
			if req.PreflightError == nil {
				t.Fatal("req.PreflightError = nil, want non-nil")
			}
			if req.Messages != nil || req.DisplayInput != "" || req.Attachments != nil || req.ContextSnapshot != nil {
				t.Fatalf("req released content on cancellation: messages=%v display=%q attachments=%v snapshot=%v", req.Messages, req.DisplayInput, req.Attachments, req.ContextSnapshot)
			}
		})
	}
}

func TestTurnAnonymizationFinishedStatusAbsentFromTraceProjection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  string
		fail    bool
		cancel  bool
		waitFor string
	}{
		{name: "succeeded", status: "succeeded", waitFor: orchestrator.EventTurnCompleted},
		{name: "failed", status: "failed", fail: true, waitFor: orchestrator.EventTurnFailed},
		{name: "cancelled", status: "cancelled", cancel: true, waitFor: orchestrator.EventTurnCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &chatPrivacyProvider{}
			analyzer := newBlockingPrivacyAnalyzer()
			if tc.fail {
				analyzer.mu.Lock()
				analyzer.failErr = pii.ErrInvalidResponse
				analyzer.mu.Unlock()
			}
			manager, currentChat, _ := newBlockingPrivacyChat(t, provider, analyzer)
			tracer := &fakeTracer{}
			manager.trace = tracer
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
			switch {
			case tc.cancel:
				if err := currentChat.CancelTurn(testAPIKeyID); err != nil {
					t.Fatal(err)
				}
			case tc.fail:
				close(analyzer.release)
			default:
				close(analyzer.release)
			}
			waitForEventType(t, currentChat, tc.waitFor)

			events := currentChat.Replay(0)
			finished, idx := findFinishedEvent(events)
			if idx == -1 {
				t.Fatalf("finished missing in replay: %+v", events)
			}
			assertAnonymizationFinishedEnvelope(t, finished, tc.status)

			liveFinished := captureLiveFinished(t, live, finished.Seq)
			assertAnonymizationFinishedEnvelope(t, liveFinished, tc.status)
			if liveFinished.Seq != finished.Seq || liveFinished.ID != finished.ID {
				t.Fatalf("live finished seq/id = %d/%s, want resident %d/%s", liveFinished.Seq, liveFinished.ID, finished.Seq, finished.ID)
			}

			found := false
			for _, rec := range tracer.all() {
				if rec.Type != orchestrator.EventTurnAnonymizationFinished || rec.Seq != finished.Seq {
					continue
				}
				found = true
				if rec.ID != finished.ID || rec.ChatID != testChatID {
					t.Fatalf("finished trace envelope id/chat = %s/%s, want %s/%s", rec.ID, rec.ChatID, finished.ID, testChatID)
				}
				if rec.TurnID == nil || finished.TurnID == nil || *rec.TurnID != *finished.TurnID {
					t.Fatalf("finished trace turn_id = %v, want %v", rec.TurnID, finished.TurnID)
				}
				if _, ok := rec.Data["status"]; ok {
					t.Fatalf("finished trace data = %+v, want status absent", rec.Data)
				}
			}
			if !found {
				t.Fatal("finished trace record missing")
			}

			projected := currentChat.traceRecord(finished)
			if _, ok := projected.Data["status"]; ok {
				t.Fatalf("traceRecord data = %+v, want status absent", projected.Data)
			}
			if finished.Payload["status"] != tc.status {
				t.Fatalf("resident payload after traceRecord = %+v, want status %q intact", finished.Payload, tc.status)
			}
			control := currentChat.traceRecord(orchestrator.NewEvent(orchestrator.EventAgentDone, nil, map[string]any{"status": "completed"}))
			if control.Data["status"] != "completed" {
				t.Fatalf("agent.done trace data = %+v, want status completed preserved", control.Data)
			}
		})
	}
}

func captureLiveFinished(t *testing.T, live <-chan orchestrator.Event, wantSeq int64) orchestrator.Event {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-live:
			if !ok {
				t.Fatal("live channel closed before finished")
			}
			if ev.Type == orchestrator.EventTurnAnonymizationFinished && ev.Seq == wantSeq {
				return ev
			}
		case <-deadline:
			t.Fatal("live finished was not fanned out")
		}
	}
}
