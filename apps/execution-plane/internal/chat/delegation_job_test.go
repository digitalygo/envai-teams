package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

var jobChildOutputs = []string{"FIRST FULL OUTPUT\nquoted \"one\"\n" + strings.Repeat("alpha ", 200), "SECOND FULL OUTPUT\nquoted \"two\"\n" + strings.Repeat("beta ", 200)}

type delegationJobProvider struct {
	mu                sync.Mutex
	targetCalls       int
	originCalls       int
	originWake        chan struct{}
	syntheses         int
	synthesisMessages [][]orchestrator.Message
	release           [4]chan struct{}
	unrelatedAwaiting bool
	secondRound       bool
	failAck           bool
	ackRelease        chan struct{}
}

func newDelegationJobProvider() *delegationJobProvider {
	return &delegationJobProvider{release: [4]chan struct{}{make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})}}
}

func (p *delegationJobProvider) Chat(ctx context.Context, _ string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	parent := false
	for _, tool := range tools {
		if tool.Name == "set_chat_title" {
			parent = true
		}
	}
	joined := ""
	for _, message := range messages {
		joined += message.Content + "\n"
	}
	if !parent {
		index := 0
		if strings.Contains(joined, "child_two") {
			index = 1
		}
		if strings.Contains(joined, "child_three") {
			index = 2
		}
		if strings.Contains(joined, "child_unrelated") {
			index = 3
		}
		select {
		case <-p.release[index]:
		case <-ctx.Done():
			return orchestrator.ProviderResponse{}, ctx.Err()
		}
		if index == 3 {
			return textResponse("UNRELATED CHILD OUTPUT"), nil
		}
		if index == 2 {
			return textResponse("THIRD ROUND FULL OUTPUT"), nil
		}
		return textResponse(jobChildOutputs[index]), nil
	}
	if strings.Contains(joined, "nested request") && !strings.Contains(joined, "job request") {
		return textResponse("NESTED CROSS TEAM RESULT"), nil
	}
	if !strings.Contains(joined, "job request") {
		p.mu.Lock()
		p.originCalls++
		if p.originCalls > 1 && p.originWake != nil {
			select {
			case p.originWake <- struct{}{}:
			default:
			}
		}
		p.mu.Unlock()
		return textResponse("origin available"), nil
	}
	last := ""
	if len(messages) > 0 {
		last = messages[len(messages)-1].Content
	}
	if last == "unrelated spawn request" {
		p.mu.Lock()
		p.unrelatedAwaiting = true
		p.mu.Unlock()
		return toolCallResponse("unrelated_delegate", "delegate_task", `{"description":"unrelated child","prompt":"child_unrelated","subagent_type":"researcher","background":true}`), nil
	}
	p.mu.Lock()
	awaiting := p.unrelatedAwaiting
	if awaiting && len(messages) > 0 && messages[len(messages)-1].Role == "tool" {
		p.unrelatedAwaiting = false
	}
	p.mu.Unlock()
	if awaiting && len(messages) > 0 && messages[len(messages)-1].Role == "tool" {
		return textResponse("unrelated child acknowledged"), nil
	}
	if strings.Contains(last, "UNRELATED CHILD OUTPUT") {
		return textResponse("unrelated child processed"), nil
	}
	if last == "unrelated target request" {
		return textResponse("unrelated answered"), nil
	}
	p.mu.Lock()
	p.targetCalls++
	n := p.targetCalls
	if n > 2 && n != 4 {
		p.syntheses++
		p.synthesisMessages = append(p.synthesisMessages, append([]orchestrator.Message(nil), messages...))
	}
	p.mu.Unlock()
	if n == 1 {
		return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", ToolCalls: []orchestrator.ToolCall{
			{ID: "delegate_one", Name: "delegate_task", Arguments: `{"description":"first child","prompt":"child_one","subagent_type":"researcher","background":true}`},
			{ID: "delegate_two", Name: "delegate_task", Arguments: `{"description":"second child","prompt":"child_two","subagent_type":"researcher","background":true}`},
		}}}, nil
	}
	if n == 2 {
		if p.ackRelease != nil {
			select {
			case <-p.ackRelease:
			case <-ctx.Done():
				return orchestrator.ProviderResponse{}, ctx.Err()
			}
		}
		if p.failAck {
			return orchestrator.ProviderResponse{}, errors.New("coordinator provider failure")
		}
		return textResponse("target acknowledgement only"), nil
	}
	if p.secondRound && n == 3 {
		return toolCallResponse("delegate_three", "delegate_task", `{"description":"third child","prompt":"child_three","subagent_type":"researcher","background":true}`), nil
	}
	if p.secondRound && n == 4 {
		return textResponse("second round acknowledgement only"), nil
	}
	return textResponse("FINAL SYNTHESIS FROM BOTH CHILDREN"), nil
}

func (p *delegationJobProvider) synthesisCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.syntheses
}

func startDelegationJob(t *testing.T, p *delegationJobProvider) (*Manager, *Chat, *Chat, DelegationReceipt) {
	return startDelegationJobWithNotify(t, p, nil)
}

func startDelegationJobWithNotify(t *testing.T, p *delegationJobProvider, notify *bool) (*Manager, *Chat, *Chat, DelegationReceipt) {
	t.Helper()
	m, resolver := newTestManager(t, p, Config{})
	resolver.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
	origin := getTestChat(t, m)
	originID := nativeOrigin(t, origin)
	receipt, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, testChatID, Delegation{EventID: "job_event", OriginTurnID: originID, TargetChatID: "job_target", Prompt: "job request", NotifyOrigin: notify})
	if err != nil {
		t.Fatal(err)
	}
	target, _ := m.Get("job_target")
	waitNative(t, func() bool { target.mu.Lock(); defer target.mu.Unlock(); return len(target.tasks) == 2 })
	return m, origin, target, receipt
}

func countJobChildren(c *Chat, status string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	for _, task := range c.tasks {
		if task.Status == status {
			count++
		}
	}
	return count
}

func containsJobOutput(value any, output string) bool {
	switch item := value.(type) {
	case string:
		if item == output || strings.Contains(item, output) {
			return true
		}
		start := strings.Index(item, "{")
		if start >= 0 {
			var decoded any
			if json.Unmarshal([]byte(item[start:]), &decoded) == nil {
				return containsJobOutput(decoded, output)
			}
		}
	case map[string]any:
		for _, nested := range item {
			if containsJobOutput(nested, output) {
				return true
			}
		}
	case []any:
		for _, nested := range item {
			if containsJobOutput(nested, output) {
				return true
			}
		}
	}
	return false
}

func assertJobFinal(t *testing.T, p *delegationJobProvider, origin *Chat, receipt DelegationReceipt) {
	t.Helper()
	waitNative(t, func() bool { task, _ := origin.Task(receipt.TaskID); return task.Status == "completed" })
	task, _ := origin.Task(receipt.TaskID)
	if task.ResultTurnID == "" || task.ResultTurnID == receipt.TurnID {
		t.Fatalf("final synthesis turn is not correlated: %+v", task)
	}
	if task.Output != "FINAL SYNTHESIS FROM BOTH CHILDREN" {
		t.Fatalf("job completed with acknowledgement or partial output: %+v", task)
	}
	if p.synthesisCount() != 1 {
		t.Fatalf("synthesis count=%d", p.synthesisCount())
	}
	p.mu.Lock()
	messages := append([]orchestrator.Message(nil), p.synthesisMessages[0]...)
	p.mu.Unlock()
	for _, output := range jobChildOutputs {
		found := false
		for _, message := range messages {
			if containsJobOutput(message.Content, output) {
				found = true
			}
		}
		if !found {
			t.Fatalf("full child output absent from synthesis: %q", output)
		}
	}
	completions := 0
	for _, event := range origin.Replay(0) {
		if event.Type == "task.completed" && event.Payload["task_id"] == receipt.TaskID {
			completions++
		}
	}
	if completions != 1 {
		t.Fatalf("job completion events=%d", completions)
	}
}

func TestDelegationJobWaitsForBothChildrenAndAllowsUnrelatedTurns(t *testing.T) {
	p := newDelegationJobProvider()
	m, origin, target, receipt := startDelegationJob(t, p)
	defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
	waitNative(t, func() bool { return !target.TurnInProgress() })
	task, _ := origin.Task(receipt.TaskID)
	if task.Status != "running" {
		t.Fatalf("acknowledgement completed whole job: %+v", task)
	}
	if err := target.StartTurn(testAuthContext(), "unrelated target request"); err != nil {
		t.Fatal(err)
	}
	if err := origin.StartTurn(testAuthContext(), "unrelated origin request"); err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { return !target.TurnInProgress() && !origin.TurnInProgress() })
	close(p.release[0])
	waitNative(t, func() bool { return countJobChildren(target, "completed") == 1 })
	task, _ = origin.Task(receipt.TaskID)
	if task.Status != "running" || p.synthesisCount() != 0 {
		t.Fatalf("partial completion advanced job: task=%+v syntheses=%d", task, p.synthesisCount())
	}
	close(p.release[1])
	assertJobFinal(t, p, origin, receipt)
}

func TestDelegationJobChildrenFinishBeforeInitialRootTerminal(t *testing.T) {
	p := newDelegationJobProvider()
	p.ackRelease = make(chan struct{})
	m, origin, target, receipt := startDelegationJob(t, p)
	defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
	close(p.release[0])
	close(p.release[1])
	waitNative(t, func() bool { return countJobChildren(target, "completed") == 2 })
	task, _ := origin.Task(receipt.TaskID)
	if task.Status != "running" || p.synthesisCount() != 0 {
		t.Fatalf("job advanced before initial terminal: task=%+v syntheses=%d", task, p.synthesisCount())
	}
	close(p.ackRelease)
	assertJobFinal(t, p, origin, receipt)
}

func TestDelegationJobCancellationSuppressesLateSynthesis(t *testing.T) {
	p := newDelegationJobProvider()
	m, origin, target, receipt := startDelegationJob(t, p)
	defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
	waitNative(t, func() bool { return !target.TurnInProgress() })
	close(p.release[0])
	waitNative(t, func() bool { return countJobChildren(target, "completed") == 1 })
	if !origin.CancelTask(receipt.TaskID, true) {
		t.Fatal("job cancel rejected")
	}
	close(p.release[1])
	waitNative(t, func() bool {
		for _, event := range target.Replay(0) {
			if event.Type == "task.cancelled" {
				return true
			}
		}
		return false
	})
	task, _ := origin.Task(receipt.TaskID)
	if task.Status != "cancelled" || p.synthesisCount() != 0 {
		t.Fatalf("cancelled job synthesized: task=%+v syntheses=%d", task, p.synthesisCount())
	}
	for _, event := range origin.Replay(0) {
		if event.Type == "task.completed" && event.Payload["task_id"] == receipt.TaskID {
			t.Fatal("cancelled job completed")
		}
	}
}

func TestDelegationJobSynthesisMayLaunchAnotherDetachedRound(t *testing.T) {
	p := newDelegationJobProvider()
	p.secondRound = true
	m, origin, target, receipt := startDelegationJob(t, p)
	defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
	close(p.release[0])
	close(p.release[1])
	waitNative(t, func() bool {
		target.mu.Lock()
		defer target.mu.Unlock()
		return len(target.tasks) == 3 && !target.turnInProgress
	})
	task, _ := origin.Task(receipt.TaskID)
	if task.Status != "running" || p.synthesisCount() != 1 {
		t.Fatalf("second round prematurely finished: task=%+v syntheses=%d", task, p.synthesisCount())
	}
	close(p.release[2])
	waitNative(t, func() bool { task, _ := origin.Task(receipt.TaskID); return task.Status == "completed" })
	task, _ = origin.Task(receipt.TaskID)
	if task.Output != "FINAL SYNTHESIS FROM BOTH CHILDREN" || task.ResultTurnID == receipt.TurnID || p.synthesisCount() != 2 {
		t.Fatalf("final=%+v syntheses=%d", task, p.synthesisCount())
	}
	p.mu.Lock()
	second := append([]orchestrator.Message(nil), p.synthesisMessages[1]...)
	p.mu.Unlock()
	found := false
	for _, message := range second {
		if containsJobOutput(message.Content, "THIRD ROUND FULL OUTPUT") {
			found = true
		}
	}
	if !found {
		t.Fatal("second synthesis lost later child output")
	}
	for _, output := range jobChildOutputs {
		found = len(second) > 0 && containsJobOutput(second[len(second)-1].Content, output)
		if !found {
			t.Fatalf("second synthesis lost prior full output: %q", output)
		}
	}
	completions := 0
	for _, event := range origin.Replay(0) {
		if event.Type == "task.completed" && event.Payload["task_id"] == receipt.TaskID {
			completions++
		}
	}
	if completions != 1 {
		t.Fatalf("completion count=%d", completions)
	}
}

func TestDelegationJobRootFailureAndCancellationRemainDistinct(t *testing.T) {
	for _, status := range []string{"failed", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			p := newDelegationJobProvider()
			p.ackRelease = make(chan struct{})
			p.failAck = status == "failed"
			m, origin, target, receipt := startDelegationJob(t, p)
			defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
			if status == "cancelled" {
				if err := target.CancelTurn(testAPIKeyID); err != nil {
					t.Fatal(err)
				}
			} else {
				close(p.ackRelease)
			}
			waitNative(t, func() bool { task, _ := origin.Task(receipt.TaskID); return task.Status == status })
			close(p.release[0])
			close(p.release[1])
			waitNative(t, func() bool { return countJobChildren(target, "completed") == 2 })
			task, _ := origin.Task(receipt.TaskID)
			if task.Status != status || task.ResultTurnID != receipt.TurnID || p.synthesisCount() != 0 {
				t.Fatalf("terminal distinction lost: task=%+v syntheses=%d", task, p.synthesisCount())
			}
		})
	}
}

func TestDelegationJobBatchesPartialFailureOutputAndErrorWithoutChildWake(t *testing.T) {
	p := newDelegationJobProvider()
	p.ackRelease = make(chan struct{})
	m, origin, target, receipt := startDelegationJob(t, p)
	defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
	partial, err := target.startDetached(testAuthContext(), orchestrator.DetachedTask{TaskID: "partial", OriginTurnID: receipt.TurnID, Description: "partial child", AgentName: "partial specialist"})
	if err != nil {
		t.Fatal(err)
	}
	partialOutput := "FULL PARTIAL OUTPUT\n\"quoted evidence\""
	partialError := "original provider error\nrequest detail"
	partial.Finish(orchestrator.DetachedResult{Completion: orchestrator.Completion{Status: orchestrator.StatusFailed}, Output: partialOutput, Error: partialError})
	close(p.release[0])
	close(p.release[1])
	close(p.ackRelease)
	assertJobFinal(t, p, origin, receipt)
	var batch jobChildResult
	batches := 0
	for _, event := range target.Replay(0) {
		if event.Type != "chat.delivery.queued" {
			continue
		}
		id, _ := event.Payload["event_id"].(string)
		if !strings.HasPrefix(id, "synthesis_") {
			t.Fatalf("per-child model wake escaped batch: %+v", event)
		}
		batches++
		target.mu.Lock()
		record := target.deliveries[id]
		payload := record.delivery.Output
		target.mu.Unlock()
		var decoded struct {
			Results []jobChildResult `json:"results"`
		}
		if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
			t.Fatal(err)
		}
		if len(decoded.Results) != 3 {
			t.Fatalf("batch children=%d", len(decoded.Results))
		}
		for _, result := range decoded.Results {
			if result.TaskID == "partial" {
				batch = result
			}
		}
	}
	if batches != 1 || batch.Output != partialOutput || batch.Error != partialError || batch.Status != "failed" || batch.AgentName != "partial specialist" || batch.Description != "partial child" {
		t.Fatalf("batches=%d partial=%+v", batches, batch)
	}
}

func TestDelegationJobExcludesUnrelatedTurnDetachedChild(t *testing.T) {
	p := newDelegationJobProvider()
	m, origin, target, receipt := startDelegationJob(t, p)
	defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
	waitNative(t, func() bool { return !target.TurnInProgress() })
	if err := target.StartTurn(testAuthContext(), "unrelated spawn request"); err != nil {
		t.Fatal(err)
	}
	unrelatedTurn := target.TurnID()
	waitNative(t, func() bool {
		target.mu.Lock()
		defer target.mu.Unlock()
		return len(target.tasks) == 3 && !target.turnInProgress
	})
	var unrelatedTask string
	target.mu.Lock()
	for id, task := range target.tasks {
		if task.OriginTurnID == unrelatedTurn {
			unrelatedTask = id
			if task.job != nil {
				t.Error("unrelated detached child attached to prior job")
			}
		}
	}
	target.mu.Unlock()
	if unrelatedTask == "" {
		t.Fatal("unrelated child not started")
	}
	close(p.release[0])
	close(p.release[1])
	assertJobFinal(t, p, origin, receipt)
	snapshot, _ := target.Task(unrelatedTask)
	if snapshot.Status != "running" {
		t.Fatalf("unrelated child not independently active: %+v", snapshot)
	}
	close(p.release[3])
	waitNative(t, func() bool { snapshot, _ := target.Task(unrelatedTask); return snapshot.Status == "completed" })
	waitNative(t, func() bool {
		for _, event := range target.Replay(0) {
			if event.Type == "chat.delivery.delivered" && event.Payload["event_id"] == "result_"+unrelatedTask {
				return true
			}
		}
		return false
	})
	if p.synthesisCount() != 1 {
		t.Fatalf("unrelated completion resynthesized old job: %d", p.synthesisCount())
	}
}

func TestDelegationJobNestedCycleAndLateOriginRejection(t *testing.T) {
	p := newDelegationJobProvider()
	p.ackRelease = make(chan struct{})
	m, origin, target, receipt := startDelegationJob(t, p)
	defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
	nestedInput := Delegation{EventID: "nested_event", OriginTurnID: receipt.TurnID, TargetChatID: testChatID, Prompt: "nested request"}
	nested, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, target.ChatID(), nestedInput)
	if err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { task, _ := target.Task(nested.TaskID); return task.Status == "completed" })
	task, _ := origin.Task(receipt.TaskID)
	if task.Status != "running" {
		t.Fatalf("nested cycle completed outer job early: %+v", task)
	}
	close(p.release[0])
	close(p.release[1])
	close(p.ackRelease)
	assertJobFinal(t, p, origin, receipt)
	p.mu.Lock()
	messages := append([]orchestrator.Message(nil), p.synthesisMessages[0]...)
	p.mu.Unlock()
	found := false
	for _, message := range messages {
		if containsJobOutput(message.Content, "NESTED CROSS TEAM RESULT") {
			found = true
		}
	}
	if !found {
		t.Fatal("nested cross-team result missing from parent cohort")
	}
	duplicate, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, target.ChatID(), nestedInput)
	if err != nil || duplicate != nested {
		t.Fatalf("exact retry rejected: %+v %v", duplicate, err)
	}
	nestedInput.EventID = "late_new_event"
	if _, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, target.ChatID(), nestedInput); !errors.Is(err, ErrInvalidDelegation) {
		t.Fatalf("completed coordinator accepted new delegation: %v", err)
	}
}

func TestDelegationJobSynthesisAdmissionFailureIsTerminal(t *testing.T) {
	p := newDelegationJobProvider()
	m, origin, target, receipt := startDelegationJob(t, p)
	defer m.InterruptActiveTurns()
	waitNative(t, func() bool { return !target.TurnInProgress() })
	m.BeginDrain()
	close(p.release[0])
	close(p.release[1])
	waitNative(t, func() bool {
		task, _ := origin.Task(receipt.TaskID)
		return task.Status == "failed" && task.DeliveryError != ""
	})
	task, _ := origin.Task(receipt.TaskID)
	if task.Error != "coordinator synthesis admission failed" || task.DeliveryError != ErrDraining.Error() || p.synthesisCount() != 0 {
		t.Fatalf("admission failure not explicit: %+v syntheses=%d", task, p.synthesisCount())
	}
	if target.cancelDelegatedJob("unknown_job", true) {
		t.Fatal("unknown job cancellation accepted")
	}
}

func TestDelegationJobNotifyOriginFalsePreservesFinalResultWithoutWake(t *testing.T) {
	p := newDelegationJobProvider()
	p.originWake = make(chan struct{}, 1)
	notify := false
	m, origin, target, receipt := startDelegationJobWithNotify(t, p, &notify)
	defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
	waitNative(t, func() bool { return !target.TurnInProgress() })
	close(p.release[0])
	close(p.release[1])
	assertJobFinal(t, p, origin, receipt)
	snapshot, _ := origin.Task(receipt.TaskID)
	body, _ := json.Marshal(Delegation{EventID: "job_event", OriginTurnID: snapshot.OriginTurnID, TargetChatID: "job_target", Prompt: "job request", NotifyOrigin: &notify})
	var first, second Delegation
	if err := json.Unmarshal(body, &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &second); err != nil {
		t.Fatal(err)
	}
	if first.NotifyOrigin == second.NotifyOrigin {
		t.Fatal("duplicate test must use distinct decoded pointers")
	}
	for _, input := range []Delegation{first, second} {
		duplicate, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, testChatID, input)
		if err != nil || duplicate != receipt {
			t.Fatalf("same notify value not idempotent: %+v %v", duplicate, err)
		}
	}
	changed := true
	second.NotifyOrigin = &changed
	if _, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, testChatID, second); !errors.Is(err, ErrDeliveryConflict) {
		t.Fatalf("changed notify flag error=%v", err)
	}
	select {
	case <-p.originWake:
		t.Fatal("notify_origin=false automatically woke origin")
	case <-time.After(50 * time.Millisecond):
	}
	p.mu.Lock()
	calls := p.originCalls
	p.mu.Unlock()
	if calls != 1 {
		t.Fatalf("origin provider calls=%d", calls)
	}
	completed := 0
	for _, event := range origin.Replay(0) {
		if event.Payload["task_id"] != receipt.TaskID {
			continue
		}
		if event.Type == "chat.delivery.queued" || event.Type == "chat.delivery.delivered" {
			t.Fatalf("suppressed job emitted origin delivery: %+v", event)
		}
		if event.Type == "task.completed" {
			completed++
			if event.Payload["output"] != "FINAL SYNTHESIS FROM BOTH CHILDREN" || event.Payload["result_turn_id"] != snapshot.ResultTurnID {
				t.Fatalf("completion metadata=%+v", event)
			}
		}
	}
	if completed != 1 {
		t.Fatalf("job completion events=%d", completed)
	}
}
