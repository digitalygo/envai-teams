package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func waitNative(t *testing.T, predicate func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if predicate() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("native lifecycle condition did not complete")
}

func nativeOrigin(t *testing.T, c *Chat) string {
	t.Helper()
	if err := c.StartTurn(context.Background(), "original request"); err != nil {
		t.Fatal(err)
	}
	id := c.TurnID()
	waitNative(t, func() bool { return !c.TurnInProgress() })
	return id
}

func TestNativeDeliveryIdleDeduplicatesAndPreservesFullSystemInput(t *testing.T) {
	p := newRecProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	origin := nativeOrigin(t, c)
	output := "quoted \"value\"\n" + strings.Repeat("long output ", 1000)
	d := Delivery{EventID: "event_result", OriginTurnID: origin, TaskID: "workflow_task", Status: "completed", Output: output}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Deliver(context.Background(), d); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	waitNative(t, func() bool { return p.CallCount() == 2 && !c.TurnInProgress() })
	receipt, err := c.Deliver(context.Background(), d)
	if err != nil || !receipt.Duplicate || receipt.Status != "delivered" || receipt.TurnID == origin {
		t.Fatalf("receipt=%+v err=%v", receipt, err)
	}
	messages := p.Messages(1)
	found := false
	for _, message := range messages {
		if strings.Contains(message.Content, "event_result") {
			found = true
			if message.Role != "system" || !strings.Contains(message.Content, `quoted \"value\"\n`) {
				t.Fatalf("unexpected delivery message: %+v", message)
			}
		}
	}
	if !found {
		t.Fatal("delivery missing from provider input")
	}
	d.Output = "different"
	if _, err := c.Deliver(context.Background(), d); !errors.Is(err, ErrDeliveryConflict) {
		t.Fatalf("conflict error=%v", err)
	}
	queued, delivered := 0, 0
	for _, event := range c.Replay(0) {
		if event.Type == "chat.delivery.queued" {
			queued++
		}
		if event.Type == "chat.delivery.delivered" {
			delivered++
		}
		if strings.HasPrefix(event.Type, "chat.delivery.") && event.TurnID != nil {
			t.Fatal("delivery event bound to turn")
		}
	}
	if queued != 1 || delivered != 1 {
		t.Fatalf("queued=%d delivered=%d", queued, delivered)
	}
}

func TestNativeDeliveryBusyDefersToTerminalBoundary(t *testing.T) {
	p := newBlockingProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	if err := c.StartTurn(context.Background(), "busy request"); err != nil {
		t.Fatal(err)
	}
	origin := c.TurnID()
	waitForCall(t, p, 1)
	d := Delivery{EventID: "event_busy", OriginTurnID: origin, TaskID: "workflow_task", Status: "blocked", Output: "need input"}
	r, err := c.Deliver(context.Background(), d)
	if err != nil || r.Status != "queued" {
		t.Fatalf("receipt=%+v err=%v", r, err)
	}
	if p.CallCount() != 1 {
		t.Fatal("delivery ran concurrently")
	}
	c.mu.Lock()
	history := cloneMessages(c.history)
	c.mu.Unlock()
	if len(history) != 1 || history[0].Content != "busy request" {
		t.Fatalf("busy history mutated: %+v", history)
	}
	close(p.release)
	waitNative(t, func() bool { return p.CallCount() == 2 && !c.TurnInProgress() })
	terminalSeq, deliverySeq := int64(0), int64(0)
	for _, event := range c.Replay(0) {
		if event.Type == orchestrator.EventTurnCompleted && event.TurnID != nil && *event.TurnID == origin {
			terminalSeq = event.Seq
		}
		if event.Type == "chat.delivery.delivered" {
			deliverySeq = event.Seq
		}
	}
	if terminalSeq == 0 || deliverySeq <= terminalSeq {
		t.Fatalf("terminal=%d delivery=%d", terminalSeq, deliverySeq)
	}
}

func TestNativeDeliveryRejectsUnknownOriginAndShutdown(t *testing.T) {
	p := newOKProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	d := Delivery{EventID: "event", OriginTurnID: "unknown", TaskID: "task", Status: "completed", Output: "result"}
	if _, err := c.Deliver(context.Background(), d); !errors.Is(err, ErrInvalidDelivery) {
		t.Fatalf("unknown origin error=%v", err)
	}
	d.OriginTurnID = nativeOrigin(t, c)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Deliver(cancelled, d); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled error=%v", err)
	}
	m.BeginDrain()
	if _, err := c.Deliver(context.Background(), d); !errors.Is(err, ErrDraining) {
		t.Fatalf("draining error=%v", err)
	}
}

func TestNativeDelegationCompletesBackToOriginOnce(t *testing.T) {
	p := newOKProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	origin := nativeOrigin(t, c)
	d := Delegation{EventID: "delegation", OriginTurnID: origin, TargetChatID: "target_chat", Prompt: "review full input"}
	receipt, err := m.Delegate(context.Background(), testUserID, testWSPID, testChatID, d)
	if err != nil {
		t.Fatal(err)
	}
	again, err := m.Delegate(context.Background(), testUserID, testWSPID, testChatID, d)
	if err != nil || again != receipt {
		t.Fatalf("duplicate=%+v err=%v", again, err)
	}
	waitNative(t, func() bool {
		task, ok := c.Task(receipt.TaskID)
		return ok && task.Status == "completed" && p.CallCount() == 3 && !c.TurnInProgress()
	})
	task, _ := c.Task(receipt.TaskID)
	if task.Output != "ok" || task.OriginTurnID != origin || task.TargetChatID != d.TargetChatID {
		t.Fatalf("task=%+v", task)
	}
	d.Prompt = "other"
	if _, err := m.Delegate(context.Background(), testUserID, testWSPID, testChatID, d); !errors.Is(err, ErrDeliveryConflict) {
		t.Fatalf("conflict=%v", err)
	}
	if _, err := m.Delegate(context.Background(), "foreign", testWSPID, testChatID, d); !errors.Is(err, ErrChatNotFound) {
		t.Fatalf("foreign=%v", err)
	}
}

func TestNativeCancelledTaskSuppressesLateCompletion(t *testing.T) {
	p := newOKProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	origin := nativeOrigin(t, c)
	execution, err := c.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "task", OriginTurnID: origin})
	if err != nil {
		t.Fatal(err)
	}
	if !c.CancelTask("task", true) {
		t.Fatal("cancel rejected")
	}
	select {
	case <-execution.Context.Done():
	default:
		t.Fatal("task context survived cancellation")
	}
	execution.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusSucceeded}, Output: "late"})
	task, _ := c.Task("task")
	if task.Status != "cancelled" {
		t.Fatalf("task=%+v", task)
	}
	if p.CallCount() != 1 {
		t.Fatal("late completion woke origin")
	}
	for _, event := range c.Replay(0) {
		if event.Type == "chat.delivery.queued" {
			t.Fatal("cancelled completion queued")
		}
	}
	if c.CancelTask("unknown", false) {
		t.Fatal("unknown task accepted")
	}
}

type nativeBackgroundProvider struct {
	mu          sync.Mutex
	parentCalls int
	childCalls  int
	release     chan struct{}
}

func (p *nativeBackgroundProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	parent := false
	for _, tool := range tools {
		if tool.Name == "delegate_task" {
			parent = true
		}
	}
	p.mu.Lock()
	if parent {
		p.parentCalls++
		call := p.parentCalls
		p.mu.Unlock()
		if call == 1 {
			return toolCallResponse("delegate", "delegate_task", `{"description":"background work","prompt":"do work","subagent_type":"researcher","background":true}`), nil
		}
		return textResponse("parent available"), nil
	}
	p.childCalls++
	call := p.childCalls
	p.mu.Unlock()
	if call == 1 {
		select {
		case <-p.release:
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		}
		return toolCallResponse("client", "send_email", `{"to":"a@b.c"}`), nil
	}
	return textResponse("full child output"), nil
}

func TestNativeBackgroundClientToolSurvivesParentAndNewTurn(t *testing.T) {
	p := &nativeBackgroundProvider{release: make(chan struct{})}
	m, resolver := newTestManager(t, p, Config{RequestSigner: chatTestSigner{}})
	resolver.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent, ExternalToolsEnabled: []orchestrator.ToolSpec{{Name: "send_email"}}}, Role: "leaf"}}
	m.rt.SetClientToolsRegistry(&chatFakeRegistry{defs: []clienttools.Definition{sendEmailDef(time.Minute)}})
	c := getTestChat(t, m)
	origin := nativeOrigin(t, c)
	start := waitForEventType(t, c, "task.started")
	taskID, _ := start.Payload["task_id"].(string)
	task, ok := c.Task(taskID)
	if !ok || task.Status != "running" {
		t.Fatalf("task=%+v found=%v", task, ok)
	}
	if err := c.StartTurn(context.Background(), "new user request"); err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { return !c.TurnInProgress() })
	close(p.release)
	var callID string
	waitNative(t, func() bool {
		for _, event := range c.Replay(0) {
			if event.Type == "task.event" && event.Payload["event_type"] == orchestrator.EventAgentToolRequest {
				payload, _ := event.Payload["event_payload"].(map[string]any)
				callID, _ = payload["call_id"].(string)
				return callID != ""
			}
		}
		return false
	})
	if err := c.ResolveClientTool(callID, `{"sent":true}`, false); err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { task, _ := c.Task(taskID); return task.Status == "completed" })
	waitForEventType(t, c, "chat.delivery.delivered")
	waitNative(t, func() bool { return !c.TurnInProgress() })
	task, _ = c.Task(taskID)
	if task.Output != "full child output" {
		t.Fatalf("task=%+v", task)
	}
	terminal := int64(0)
	for _, event := range c.Replay(0) {
		if event.Type == orchestrator.EventTurnCompleted && event.TurnID != nil && *event.TurnID == origin {
			terminal = event.Seq
		}
		if terminal > 0 && event.Seq > terminal && event.TurnID != nil && *event.TurnID == origin {
			t.Fatalf("post-terminal event: %+v", event)
		}
	}
	if terminal == 0 {
		t.Fatal("parent terminal missing")
	}
}

func TestNativeDeliveryValidationAndCapacity(t *testing.T) {
	p := newBlockingProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	if err := c.StartTurn(context.Background(), "hold"); err != nil {
		t.Fatal(err)
	}
	defer close(p.release)
	valid := Delivery{EventID: "evt", OriginTurnID: c.TurnID(), TaskID: "task", Status: "completed", Output: "result"}
	for _, mutation := range []func(*Delivery){func(d *Delivery) { d.EventID = " " }, func(d *Delivery) { d.TaskID = "" }, func(d *Delivery) { d.OriginTurnID = "unknown" }, func(d *Delivery) { d.Status = "running" }} {
		d := valid
		mutation(&d)
		if _, err := c.Deliver(context.Background(), d); !errors.Is(err, ErrInvalidDelivery) {
			t.Fatalf("delivery=%+v err=%v", d, err)
		}
	}
	c.mu.Lock()
	c.deliveryQueue = make([]string, 256)
	c.mu.Unlock()
	if _, err := c.Deliver(context.Background(), valid); !errors.Is(err, ErrDeliveryFull) {
		t.Fatalf("capacity error=%v", err)
	}
	c.mu.Lock()
	c.deliveryQueue = nil
	c.mu.Unlock()
}

func TestNativeDelegationBusyTargetRejectsWithoutOrphanTask(t *testing.T) {
	p := newBlockingProvider()
	m, _ := newTestManager(t, p, Config{})
	origin := getTestChat(t, m)
	target, err := m.GetOrCreate(context.Background(), testUserID, testWSPID, "target")
	if err != nil {
		t.Fatal(err)
	}
	if err = origin.StartTurn(context.Background(), "origin"); err != nil {
		t.Fatal(err)
	}
	if err = target.StartTurn(context.Background(), "target busy"); err != nil {
		t.Fatal(err)
	}
	defer close(p.release)
	d := Delegation{EventID: "delegation", OriginTurnID: origin.TurnID(), TargetChatID: "target", Prompt: "work"}
	if _, err = m.Delegate(context.Background(), testUserID, testWSPID, testChatID, d); !errors.Is(err, ErrTurnInProgress) {
		t.Fatalf("busy error=%v", err)
	}
	origin.mu.Lock()
	n := len(origin.tasks)
	origin.mu.Unlock()
	if n != 0 {
		t.Fatalf("orphan tasks=%d", n)
	}
	d.OriginTurnID = "unknown"
	if _, err = m.Delegate(context.Background(), testUserID, testWSPID, testChatID, d); !errors.Is(err, ErrInvalidDelegation) {
		t.Fatalf("origin error=%v", err)
	}
	d.TargetChatID = testChatID
	if _, err = m.Delegate(context.Background(), testUserID, testWSPID, testChatID, d); !errors.Is(err, ErrInvalidDelegation) {
		t.Fatalf("self error=%v", err)
	}
}

func TestNativeDetachedFailureAndAdmissionCancellation(t *testing.T) {
	p := newOKProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	origin := nativeOrigin(t, c)
	task := orchestrator.DetachedTask{TaskID: "failed_task", OriginTurnID: origin}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.startDetached(cancelled, task); !errors.Is(err, context.Canceled) {
		t.Fatalf("admission error=%v", err)
	}
	execution, err := c.startDetached(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	execution.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusFailed}, Error: "provider failed"})
	waitForEventType(t, c, "task.failed")
	waitForEventType(t, c, "chat.delivery.delivered")
	snapshot, _ := c.Task(task.TaskID)
	if snapshot.Status != "failed" || snapshot.Error != "provider failed" {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	if _, ok := c.Task("missing"); ok {
		t.Fatal("missing task present")
	}
	c.finishTask("missing", "completed", "", "")
	m.BeginDrain()
	if _, err := c.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "rejected"}); !errors.Is(err, ErrDraining) {
		t.Fatalf("drain error=%v", err)
	}
}

func TestNativeSubtreeCancelStopsCrossTeamDetachedDescendants(t *testing.T) {
	p := newBlockingProvider()
	m, _ := newTestManager(t, p, Config{})
	origin := getTestChat(t, m)
	if err := origin.StartTurn(context.Background(), "origin"); err != nil {
		t.Fatal(err)
	}
	defer close(p.release)
	receipt, err := m.Delegate(context.Background(), testUserID, testWSPID, testChatID, Delegation{EventID: "delegation", OriginTurnID: origin.TurnID(), TargetChatID: "target", Prompt: "work"})
	if err != nil {
		t.Fatal(err)
	}
	target, _ := m.Get("target")
	execution, err := target.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "nested", OriginTurnID: receipt.TaskID})
	if err != nil {
		t.Fatal(err)
	}
	if !origin.CancelTask(receipt.TaskID, true) {
		t.Fatal("subtree cancel rejected")
	}
	select {
	case <-execution.Context.Done():
	default:
		t.Fatal("cross-team child survived subtree cancellation")
	}
	execution.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusCanceled}})
	snapshot, _ := target.Task("nested")
	if snapshot.Status != "cancelled" {
		t.Fatalf("nested=%+v", snapshot)
	}
}

func TestNativeCancelRemovesQueuedCompletion(t *testing.T) {
	p := newBlockingProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	if err := c.StartTurn(context.Background(), "hold"); err != nil {
		t.Fatal(err)
	}
	execution, err := c.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "queued_task", OriginTurnID: c.TurnID()})
	if err != nil {
		t.Fatal(err)
	}
	execution.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusSucceeded}, Output: "result"})
	if !c.CancelTask("queued_task", false) {
		t.Fatal("cancel rejected")
	}
	c.mu.Lock()
	queued := len(c.deliveryQueue)
	status := c.deliveries["result_queued_task"].receipt.Status
	c.mu.Unlock()
	snapshot, _ := c.Task("queued_task")
	if snapshot.Status != "cancelled" {
		t.Fatalf("cancelled task status=%s", snapshot.Status)
	}
	if _, err := c.Deliver(context.Background(), Delivery{EventID: "late_event", OriginTurnID: snapshot.OriginTurnID, TaskID: snapshot.TaskID, Status: "completed", Output: "late"}); !errors.Is(err, ErrInvalidDelivery) {
		t.Fatalf("late completion error=%v", err)
	}
	if queued != 0 || status != "cancelled" {
		t.Fatalf("queued=%d status=%s", queued, status)
	}
	close(p.release)
	waitNative(t, func() bool { return !c.TurnInProgress() })
	if p.CallCount() != 1 {
		t.Fatal("cancelled completion woke origin")
	}
}

func TestNativeRestartDoesNotReplayUnknownPaidWork(t *testing.T) {
	p := newOKProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	origin := nativeOrigin(t, c)
	fresh, _ := newTestManager(t, p, Config{})
	restored := getTestChat(t, fresh)
	if _, err := restored.Deliver(context.Background(), Delivery{EventID: "old_delivery", OriginTurnID: origin, TaskID: "old_task", Status: "completed", Output: "result"}); !errors.Is(err, ErrInvalidDelivery) {
		t.Fatalf("restart delivery=%v", err)
	}
	if _, err := fresh.Delegate(context.Background(), testUserID, testWSPID, testChatID, Delegation{EventID: "old_delegation", OriginTurnID: origin, TargetChatID: "target", Prompt: "work"}); !errors.Is(err, ErrInvalidDelegation) {
		t.Fatalf("restart delegation=%v", err)
	}
	if _, ok := restored.Task("old_task"); ok {
		t.Fatal("unknown task recovered as known")
	}
	if p.CallCount() != 1 {
		t.Fatal("restart silently repeated paid work")
	}
}

func TestNativeCompletionReservesAdmissionWhenExternalInboxFull(t *testing.T) {
	p := newBlockingProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	if err := c.StartTurn(context.Background(), "hold"); err != nil {
		t.Fatal(err)
	}
	origin := c.TurnID()
	execution, err := c.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "native", OriginTurnID: origin})
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 256; n++ {
		if _, err := c.Deliver(context.Background(), Delivery{EventID: fmt.Sprintf("external_%d", n), OriginTurnID: origin, TaskID: "workflow", Status: "completed", Output: "external result"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Deliver(context.Background(), Delivery{EventID: "external_overflow", OriginTurnID: origin, TaskID: "workflow", Status: "completed", Output: "external result"}); !errors.Is(err, ErrDeliveryFull) {
		t.Fatalf("external overflow=%v", err)
	}
	execution.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusSucceeded}, Output: "native full output"})
	c.mu.Lock()
	record := c.deliveries["result_native"]
	queued := len(c.deliveryQueue)
	c.mu.Unlock()
	if record == nil || record.delivery.Output != "native full output" || queued != 257 {
		t.Fatalf("record=%+v queued=%d", record, queued)
	}
	snapshot, _ := c.Task("native")
	if snapshot.DeliveryError != "" {
		t.Fatalf("delivery error=%s", snapshot.DeliveryError)
	}
	m.BeginDrain()
	m.InterruptActiveTurns()
	close(p.release)
}

func TestNativeShutdownCancelsDetachedWithoutWakingParent(t *testing.T) {
	p := newOKProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	origin := nativeOrigin(t, c)
	execution, err := c.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "shutdown", OriginTurnID: origin})
	if err != nil {
		t.Fatal(err)
	}
	m.BeginDrain()
	m.InterruptActiveTurns()
	select {
	case <-execution.Context.Done():
	default:
		t.Fatal("shutdown left task context alive")
	}
	execution.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusCanceled}})
	snapshot, _ := c.Task("shutdown")
	if snapshot.Status != "cancelled" {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	if p.CallCount() != 1 {
		t.Fatal("shutdown woke origin")
	}
}

func TestNativeFailedDeliveryIsVisibleAndProviderErrorReachesParent(t *testing.T) {
	p := newBlockingProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	if err := c.StartTurn(context.Background(), "hold"); err != nil {
		t.Fatal(err)
	}
	execution, err := c.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "failed", OriginTurnID: c.TurnID()})
	if err != nil {
		t.Fatal(err)
	}
	execution.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusFailed}, Error: "provider failed original diagnostic"})
	c.mu.Lock()
	output := c.deliveries["result_failed"].delivery.Output
	c.mu.Unlock()
	if output != "provider failed original diagnostic" {
		t.Fatalf("delivered error=%q", output)
	}
	unknown, err := c.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "unknown_origin", OriginTurnID: "unknown"})
	if err != nil {
		t.Fatal(err)
	}
	unknown.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusSucceeded}, Output: "result"})
	snapshot, _ := c.Task("unknown_origin")
	if snapshot.DeliveryError != ErrInvalidDelivery.Error() {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	m.BeginDrain()
	m.InterruptActiveTurns()
	close(p.release)
}

func TestNativeTaskAdmissionBound(t *testing.T) {
	p := newOKProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	c.mu.Lock()
	c.tasks = make(map[string]*taskRecord, 10000)
	for n := 0; n < 10000; n++ {
		c.tasks[fmt.Sprint(n)] = &taskRecord{TaskSnapshot: TaskSnapshot{Status: "completed"}}
	}
	c.mu.Unlock()
	if _, err := c.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "overflow"}); !errors.Is(err, ErrDeliveryFull) {
		t.Fatalf("capacity=%v", err)
	}
}

func TestNativeDeliveryTurnAdmissionFailureIsVisibleWithoutReplay(t *testing.T) {
	p := newOKProvider()
	m, _ := newTestManager(t, p, Config{})
	c := getTestChat(t, m)
	origin := nativeOrigin(t, c)
	m.rt.SetCompaction(orchestrator.CompactionConfig{})
	c.mu.Lock()
	c.history = append(c.history, orchestrator.Message{Role: "user", Content: "attachment context", Attachment: true})
	c.mu.Unlock()
	execution, err := c.startDetached(context.Background(), orchestrator.DetachedTask{TaskID: "admission_failure", OriginTurnID: origin})
	if err != nil {
		t.Fatal(err)
	}
	execution.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusSucceeded}, Output: "preserved result"})
	waitNative(t, func() bool { snapshot, _ := c.Task("admission_failure"); return snapshot.DeliveryError != "" })
	snapshot, _ := c.Task("admission_failure")
	if snapshot.Output != "preserved result" || snapshot.Status != "completed" {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	receipt, err := c.Deliver(context.Background(), Delivery{EventID: "result_admission_failure", OriginTurnID: origin, TaskID: "admission_failure", Status: "completed", Output: "preserved result"})
	if err != nil || receipt.Status != "failed" || receipt.Error == "" || !receipt.Duplicate {
		t.Fatalf("receipt=%+v err=%v", receipt, err)
	}
	if p.CallCount() != 1 {
		t.Fatal("failed admission replayed provider call")
	}
}
