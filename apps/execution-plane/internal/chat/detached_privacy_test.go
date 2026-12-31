package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type toggleAnalyzer struct {
	mu   sync.Mutex
	fail bool
}

func (a *toggleAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	a.mu.Lock()
	shouldFail := a.fail
	a.mu.Unlock()
	if shouldFail {
		return "", nil, errors.New("analyzer failed")
	}
	delta := map[string]string{}
	out := text
	if strings.Contains(out, "alice@example.test") {
		placeholder := "[EMAIL_1]"
		for k, v := range dictionary {
			if v == "alice@example.test" {
				placeholder = k
				break
			}
		}
		if _, exists := dictionary[placeholder]; !exists {
			delta[placeholder] = "alice@example.test"
		}
		out = strings.ReplaceAll(out, "alice@example.test", placeholder)
	}
	if strings.Contains(out, "bob@example.test") {
		placeholder := "[EMAIL_2]"
		for k, v := range dictionary {
			if v == "bob@example.test" {
				placeholder = k
				break
			}
		}
		if _, exists := dictionary[placeholder]; !exists {
			delta[placeholder] = "bob@example.test"
		}
		out = strings.ReplaceAll(out, "bob@example.test", placeholder)
	}
	return out, delta, nil
}

func (a *toggleAnalyzer) setFail(fail bool) {
	a.mu.Lock()
	a.fail = fail
	a.mu.Unlock()
}

func newDetachedPrivacyChat(t *testing.T, analyzer pii.Analyzer) (*Manager, *Chat, *fakeTracer, *pii.Turn) {
	t.Helper()
	service, err := pii.NewService(analyzer, newChatPrivacyStore())
	if err != nil {
		t.Fatal(err)
	}
	tracer := &fakeTracer{}
	cfg := DefaultConfig()
	cfg.PIIService = service
	manager, _ := newTestManager(t, &chatPrivacyProvider{}, cfg)
	manager.trace = tracer
	currentChat := getTestChat(t, manager)

	turn, err := service.Begin(
		context.Background(),
		pii.Scope{ProjectID: testProjectID, WorkspaceID: testWSPID, ChatID: testChatID},
		pii.Claim{TurnID: "turn_origin", APIKeyID: testAPIKeyID, Token: "claim_1", Fence: 1},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	turn.SetObserver(currentChat.privacyObserver("turn_origin"))

	currentChat.mu.Lock()
	currentChat.currentTurnID = "turn_origin"
	currentChat.currentTurnAPIKeyID = testAPIKeyID
	currentChat.turnInProgress = true
	currentChat.turnStarted = true
	currentChat.privacyEnabled = true
	currentChat.privacyTurn = turn
	currentChat.privacyRevision = turn.Revision()
	currentChat.privacyInitialDeltaEmitted = true
	if currentChat.knownTurns == nil {
		currentChat.knownTurns = make(map[string]bool)
	}
	currentChat.knownTurns["turn_origin"] = true
	currentChat.mu.Unlock()

	return manager, currentChat, tracer, turn
}

func TestDetachedPrivacyEventsProtectedBeforeReplayTraceAndDelivery(t *testing.T) {
	t.Parallel()

	analyzer := &toggleAnalyzer{}
	_, currentChat, tracer, _ := newDetachedPrivacyChat(t, analyzer)
	sub, cancelSub := currentChat.Subscribe()
	defer cancelSub()

	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID})
	exec, err := currentChat.startDetached(ctx, orchestrator.DetachedTask{
		TaskID:       "tsk_1",
		ProjectID:    testProjectID,
		APIKeyID:     testAPIKeyID,
		WorkspaceID:  testWSPID,
		ChatID:       testChatID,
		OriginTurnID: "turn_origin",
		Description:  "inspect alice@example.test",
		AgentName:    "Researcher",
	})
	if err != nil {
		t.Fatalf("startDetached() error = %v", err)
	}

	err = exec.Sink.Emit(exec.Context, orchestrator.NewEvent(
		orchestrator.EventAgentTextDone,
		&orchestrator.AgentRef{Name: "Researcher", Role: "researcher", InstanceID: "inst_1"},
		map[string]any{"text": "Found alice@example.test"},
	))
	if err != nil {
		t.Fatalf("Sink.Emit() error = %v", err)
	}

	exec.Finish(orchestrator.DetachedResult{
		Task:       orchestrator.DetachedTask{TaskID: "tsk_1", OriginTurnID: "turn_origin"},
		Completion: orchestrator.Completion{ID: "tsk_1", Status: orchestrator.StatusSucceeded},
		Output:     "Summary for bob@example.test",
	})

	snap, ok := currentChat.Task("tsk_1")
	if !ok {
		t.Fatal("missing task snapshot")
	}
	if snap.Status != "completed" || snap.Output != "Summary for bob@example.test" {
		t.Fatalf("task snapshot = %+v", snap)
	}

	replayed := currentChat.Replay(0)
	var sawTaskEvent, sawTaskCompleted, sawDelta bool
	for _, ev := range replayed {
		raw, _ := json.Marshal(ev)
		s := string(raw)
		if ev.Type == orchestrator.EventTurnDictionaryDelta {
			sawDelta = true
			continue
		}
		if strings.Contains(s, "alice@example.test") || (ev.Type != "task.completed" && strings.Contains(s, "bob@example.test")) {
			t.Fatalf("unexpected raw content in replay event %s: %s", ev.Type, s)
		}
		if ev.Type == "task.event" {
			sawTaskEvent = true
			if !strings.Contains(s, "[EMAIL_1]") {
				t.Fatalf("task.event missing placeholder: %s", s)
			}
		}
		if ev.Type == "task.completed" {
			sawTaskCompleted = true
			if ev.Payload["output"] != "Summary for bob@example.test" {
				t.Fatalf("task.completed changed the provider output: %s", s)
			}
		}
	}
	if !sawTaskEvent || !sawTaskCompleted || !sawDelta {
		t.Fatalf("missing events: taskEvent=%v taskCompleted=%v delta=%v", sawTaskEvent, sawTaskCompleted, sawDelta)
	}

	for _, rec := range tracer.all() {
		raw, _ := json.Marshal(rec)
		s := string(raw)
		if strings.Contains(s, "alice@example.test") || strings.Contains(s, "bob@example.test") {
			t.Fatalf("raw PII leaked in trace record %s: %s", rec.Type, s)
		}
		if rec.Type != orchestrator.EventTurnDictionaryDelta && strings.Contains(s, "dictionary_delta") {
			t.Fatalf("unexpected dictionary_delta in trace record %s: %s", rec.Type, s)
		}
	}

	currentChat.mu.Lock()
	deliv := currentChat.deliveries["result_tsk_1"]
	currentChat.mu.Unlock()
	if deliv == nil || deliv.delivery.Output != "Summary for bob@example.test" {
		t.Fatalf("delivery = %+v", deliv)
	}

	select {
	case ev := <-sub:
		_ = ev
	case <-time.After(time.Second):
		t.Fatal("subscriber received no events")
	}
}

func TestDetachedPrivacyEventProtectionFailureNoRawFallback(t *testing.T) {
	t.Parallel()

	analyzer := &toggleAnalyzer{}
	_, currentChat, tracer, _ := newDetachedPrivacyChat(t, analyzer)
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID})
	exec, err := currentChat.startDetached(ctx, orchestrator.DetachedTask{
		TaskID:       "tsk_fail_ev",
		ProjectID:    testProjectID,
		APIKeyID:     testAPIKeyID,
		WorkspaceID:  testWSPID,
		ChatID:       testChatID,
		OriginTurnID: "turn_origin",
	})
	if err != nil {
		t.Fatalf("startDetached() error = %v", err)
	}

	analyzer.setFail(true)
	err = exec.Sink.Emit(exec.Context, orchestrator.NewEvent(
		orchestrator.EventAgentTextDone,
		&orchestrator.AgentRef{Name: "Researcher", Role: "researcher", InstanceID: "inst_1"},
		map[string]any{"text": "Secret alice@example.test"},
	))
	if err == nil {
		t.Fatal("expected Sink.Emit to fail when privacy protection fails")
	}

	for _, ev := range currentChat.Replay(0) {
		raw, _ := json.Marshal(ev)
		if strings.Contains(string(raw), "alice@example.test") || ev.Type == "task.event" {
			t.Fatalf("unexpected raw or buffered task.event on protection failure: %s", string(raw))
		}
	}
	for _, rec := range tracer.all() {
		raw, _ := json.Marshal(rec)
		if strings.Contains(string(raw), "alice@example.test") || rec.Type == "task.event" {
			t.Fatalf("unexpected raw or traced task.event on protection failure: %s", string(raw))
		}
	}
}

func TestDetachedPrivacyFinishProtectionFailureNoRawFallback(t *testing.T) {
	t.Parallel()

	analyzer := &toggleAnalyzer{}
	_, currentChat, tracer, _ := newDetachedPrivacyChat(t, analyzer)
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID})
	exec, err := currentChat.startDetached(ctx, orchestrator.DetachedTask{
		TaskID:       "tsk_fail_fin",
		ProjectID:    testProjectID,
		APIKeyID:     testAPIKeyID,
		WorkspaceID:  testWSPID,
		ChatID:       testChatID,
		OriginTurnID: "turn_origin",
	})
	if err != nil {
		t.Fatalf("startDetached() error = %v", err)
	}

	analyzer.setFail(true)
	exec.Finish(orchestrator.DetachedResult{
		Task:       orchestrator.DetachedTask{TaskID: "tsk_fail_fin", OriginTurnID: "turn_origin"},
		Completion: orchestrator.Completion{ID: "tsk_fail_fin", Status: orchestrator.StatusSucceeded},
		Output:     "Raw secret alice@example.test [EMAIL_999]",
		Error:      "Raw err bob@example.test",
	})

	snap, ok := currentChat.Task("tsk_fail_fin")
	if !ok {
		t.Fatal("missing task snapshot")
	}
	if snap.Status != "failed" || snap.Output != "" || snap.Error != "privacy protection failed" {
		t.Fatalf("task snapshot = %+v, want failed with static privacy message", snap)
	}

	for _, ev := range currentChat.Replay(0) {
		raw, _ := json.Marshal(ev)
		s := string(raw)
		if strings.Contains(s, "alice@example.test") || strings.Contains(s, "bob@example.test") {
			t.Fatalf("raw PII leaked in replay: %s", s)
		}
	}
	for _, rec := range tracer.all() {
		raw, _ := json.Marshal(rec)
		s := string(raw)
		if strings.Contains(s, "alice@example.test") || strings.Contains(s, "bob@example.test") {
			t.Fatalf("raw PII leaked in trace: %s", s)
		}
	}

	currentChat.mu.Lock()
	deliv := currentChat.deliveries["result_tsk_fail_fin"]
	currentChat.mu.Unlock()
	if deliv == nil || deliv.delivery.Status != "failed" || deliv.delivery.Output != "privacy protection failed" {
		t.Fatalf("delivery = %+v", deliv)
	}
}

func TestDetachedPrivacyMissingTurnFailsClosed(t *testing.T) {
	t.Parallel()

	_, currentChat, _, _ := newDetachedPrivacyChat(t, &toggleAnalyzer{})
	currentChat.mu.Lock()
	currentChat.privacyTurn = nil
	currentChat.mu.Unlock()

	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID})
	_, err := currentChat.startDetached(ctx, orchestrator.DetachedTask{
		TaskID:       "tsk_nil_turn",
		ProjectID:    testProjectID,
		APIKeyID:     testAPIKeyID,
		WorkspaceID:  testWSPID,
		ChatID:       testChatID,
		OriginTurnID: "turn_origin",
	})
	if !errors.Is(err, ErrPrivacyUnavailable) {
		t.Fatalf("startDetached() error = %v, want ErrPrivacyUnavailable", err)
	}
	if _, ok := currentChat.Task("tsk_nil_turn"); ok {
		t.Fatal("task should not have been registered")
	}
}

func TestDetachedProviderResultNeverAnalyzedAndExternalDeliveryNeverTrusted(t *testing.T) {
	analyzer := &toggleAnalyzer{}
	_, c, _, turn := newDetachedPrivacyChat(t, analyzer)
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID})
	if _, err := turn.Text(ctx, "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	exec, err := c.startDetached(ctx, orchestrator.DetachedTask{TaskID: "tsk_model", ProjectID: testProjectID, APIKeyID: testAPIKeyID, WorkspaceID: testWSPID, ChatID: testChatID, OriginTurnID: "turn_origin", Description: "model-authored description [EMAIL_1]", AgentName: "Researcher"})
	if err != nil {
		t.Fatal(err)
	}
	// The analyzer is unavailable; a validated model response must not call it.
	analyzer.setFail(true)
	output := "Model answer [EMAIL_1] and bob@example.test"
	exec.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{ID: "tsk_model", Status: orchestrator.StatusSucceeded}, Output: output})
	snap, ok := c.Task("tsk_model")
	if !ok || snap.Status != "completed" || snap.Output != output {
		t.Fatalf("model output changed or rejected: %+v", snap)
	}
	c.mu.Lock()
	record := c.deliveries["result_tsk_model"]
	c.mu.Unlock()
	if record == nil || !record.providerDelivery || !record.anonymize || record.delivery.Output != output || record.dictionary["[EMAIL_1]"] != "alice@example.test" {
		t.Fatal("validated scoped model output provenance lost")
	}
	// The public route cannot obtain internal provenance, even by claiming the
	// same settled task and using the exact same bytes as its model result.
	_, err = c.Deliver(ctx, Delivery{EventID: "external_same_task", TaskID: "tsk_model", OriginTurnID: "turn_origin", Status: "completed", Output: output})
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	external := c.deliveries["external_same_task"]
	c.mu.Unlock()
	if external == nil || external.providerDelivery || !external.anonymize {
		t.Fatal("public result bypassed protected ingress")
	}
}

func TestSyntheticProtectedIngressMirroredHistoryMarkedOnce(t *testing.T) {
	analyzer := &toggleAnalyzer{}
	_, c, _, _ := newDetachedPrivacyChat(t, analyzer)
	c.mu.Lock()
	c.deliveryInbox = orchestrator.NewDeliveryInbox(4)
	c.turnCtx = context.Background()
	c.turnDone = make(chan struct{})
	c.mu.Unlock()
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID})
	if _, injected, err := c.DeliverSynthetic(ctx, "new raw alice@example.test", DeliveryOptions{Source: "cron"}); err != nil || !injected {
		t.Fatalf("injected=%v err=%v", injected, err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.history) != 1 || len(c.turnDeliveryMessages) != 1 || !orchestrator.IsProtectedHistory(c.history[0]) || !orchestrator.IsProtectedHistory(c.turnDeliveryMessages[0]) || c.history[0].Content != "new raw [EMAIL_1]" {
		t.Fatal("protected ingress was not retained with runtime provenance")
	}
}

// A model-only sentinel must never reach PII, including when a detached result
// starts a new protected turn. Other ingress is still analyzed normally.
type noModelOutputAnalyzer struct{ toggleAnalyzer }

func (a *noModelOutputAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if strings.Contains(text, "NEVER_ANALYZE_MODEL_RESPONSE") {
		return "", nil, errors.New("model output sent to analyzer")
	}
	return a.toggleAnalyzer.Analyze(ctx, text, dictionary)
}

func TestDetachedDerivedProtectedTurnPreservesModelOutputAndAnalyzesPublicIngress(t *testing.T) {
	analyzer := &noModelOutputAnalyzer{}
	manager, c, _, turn := newDetachedPrivacyChat(t, analyzer)
	manager.rt.SetPIIService(manager.cfg.PIIService)
	manager.rt.SetTurnAdmission(func(_ context.Context, req orchestrator.CompletionRequest) (*completions.Claim, error) {
		return &completions.Claim{ProtocolVersion: 3, TurnID: req.CompletionID, ProjectID: req.ProjectID, APIKeyID: req.APIKeyID, Token: "claim_derived", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID})
	if _, err := turn.Text(ctx, "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	exec, err := c.startDetached(ctx, orchestrator.DetachedTask{TaskID: "tsk_turn", ProjectID: testProjectID, APIKeyID: testAPIKeyID, WorkspaceID: testWSPID, ChatID: testChatID, OriginTurnID: "turn_origin", Description: "model-authored task", AgentName: "Researcher"})
	if err != nil {
		t.Fatal(err)
	}
	output := "NEVER_ANALYZE_MODEL_RESPONSE [EMAIL_1] bob@example.test"
	exec.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{ID: "tsk_turn", Status: orchestrator.StatusSucceeded}, Output: output})
	// The public result uses the same known task ID but a distinct raw payload.
	if _, err := c.Deliver(ctx, Delivery{EventID: "external_raw", TaskID: "tsk_turn", OriginTurnID: "turn_origin", Status: "completed", Output: "raw external alice@example.test"}); err != nil {
		t.Fatal(err)
	}
	// Finish the artificial origin fixture; both actual queued turns run through
	// normal admission, preflight, provider, completion and history persistence.
	c.mu.Lock()
	c.turnInProgress = false
	c.terminalDone = true
	c.resetPrivacyLocked()
	c.mu.Unlock()
	c.scheduleDeliveries()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		first := c.deliveries["result_tsk_turn"]
		second := c.deliveries["external_raw"]
		idle := !c.turnInProgress && !c.deliveryRunning
		ready := first != nil && second != nil && first.receipt.Status == "delivered" && second.receipt.Status == "delivered" && idle
		history := cloneMessages(c.history)
		completed := 0
		for _, event := range c.events {
			if event.Type == orchestrator.EventTurnCompleted {
				completed++
			}
		}
		c.mu.Unlock()
		if ready {
			if completed != 2 {
				t.Fatalf("wanted two completed derived turns, got %d", completed)
			}
			model, external := false, false
			for _, m := range history {
				if strings.Contains(m.Content, output) && orchestrator.IsProtectedHistory(m) {
					model = true
				}
				if strings.Contains(m.Content, "raw external [EMAIL_1]") && orchestrator.IsProtectedHistory(m) {
					external = true
				}
				if strings.Contains(m.Content, "raw external alice@example.test") {
					t.Fatal("external delivery was not analyzed")
				}
			}
			if !model || !external {
				t.Fatalf("missing validated model or protected public history: model=%v public=%v", model, external)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("queued derived protected turns did not complete")
}

func TestIdleSyntheticDeliveryKeepsCertifiedChatProtected(t *testing.T) {
	analyzer := &toggleAnalyzer{}
	manager, c, _, turn := newDetachedPrivacyChat(t, analyzer)
	manager.rt.SetPIIService(manager.cfg.PIIService)
	manager.rt.SetTurnAdmission(func(_ context.Context, req orchestrator.CompletionRequest) (*completions.Claim, error) {
		return &completions.Claim{ProtocolVersion: 3, TurnID: req.CompletionID, ProjectID: req.ProjectID, APIKeyID: req.APIKeyID, Token: "claim_idle", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID})
	if _, err := turn.Text(ctx, "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.turnInProgress = false
	c.terminalDone = true
	c.lastCertifiedTurn = "turn_origin"
	c.resetPrivacyLocked()
	c.mu.Unlock()
	_, injected, err := c.DeliverSynthetic(ctx, "idle raw alice@example.test", DeliveryOptions{Source: "cron"})
	if err != nil || injected {
		t.Fatalf("idle delivery injected=%v err=%v", injected, err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.history) < 1 || c.history[0].Content != "idle raw [EMAIL_1]" || !orchestrator.IsProtectedHistory(c.history[0]) {
		t.Fatal("idle public ingress escaped protected context")
	}
}

func TestIdleSyntheticDeliveryCertifiedChatFailsClosedWhenPIIUnavailable(t *testing.T) {
	analyzer := &toggleAnalyzer{}
	manager, c, _, _ := newDetachedPrivacyChat(t, analyzer)
	manager.rt.SetPIIService(manager.cfg.PIIService)
	manager.rt.SetTurnAdmission(func(_ context.Context, req orchestrator.CompletionRequest) (*completions.Claim, error) {
		return &completions.Claim{ProtocolVersion: 3, TurnID: req.CompletionID, ProjectID: req.ProjectID, APIKeyID: req.APIKeyID, Token: "claim_idle_failure", Fence: 1, StartedAt: time.Now().UTC()}, nil
	})
	ctx := auth.WithIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID})
	c.mu.Lock()
	c.turnInProgress = false
	c.terminalDone = true
	c.lastCertifiedTurn = "turn_origin"
	c.resetPrivacyLocked()
	c.mu.Unlock()
	analyzer.setFail(true)
	_, injected, err := c.DeliverSynthetic(ctx, "idle raw alice@example.test", DeliveryOptions{Source: "cron"})
	if err != nil || injected {
		t.Fatalf("idle delivery injected=%v err=%v", injected, err)
	}
	terminal := waitForEventType(t, c, orchestrator.EventTurnFailed)
	if terminal.Payload["code"] != "pii_preflight_failed" {
		t.Fatalf("unexpected failure code: %v", terminal.Payload["code"])
	}
	for _, event := range c.Replay(0) {
		if event.Type == orchestrator.EventAgentStarted || event.Type == orchestrator.EventTurnCompleted {
			t.Fatal("provider started despite unavailable required PII")
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, msg := range c.history {
		if strings.Contains(msg.Content, "alice@example.test") {
			t.Fatal("raw idle input persisted on PII failure")
		}
	}
}
