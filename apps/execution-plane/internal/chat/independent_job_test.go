package chat

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestIndependentJobFinalSynthesisWithoutParent(t *testing.T) {
	p := newDelegationJobProvider()
	m, r := newTestManager(t, p, Config{})
	r.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
	c := getTestChat(t, m)
	input := JobInput{RequestID: "automatic_workflow", Prompt: "job request"}
	receipt, err := c.StartJob(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.tasks) == 3 && !c.turnInProgress })
	again, err := c.StartJob(context.Background(), input)
	if err != nil || again != receipt {
		t.Fatalf("duplicate=%+v err=%v", again, err)
	}
	changed := input
	changed.StrictModel = true
	if _, err = c.StartJob(context.Background(), changed); !errors.Is(err, ErrDeliveryConflict) {
		t.Fatalf("policy conflict=%v", err)
	}
	close(p.release[0])
	waitNative(t, func() bool { return countJobChildren(c, "completed") == 1 })
	task, _ := c.Task(receipt.TaskID)
	if task.Status != "running" || p.synthesisCount() != 0 {
		t.Fatalf("premature completion %+v", task)
	}
	close(p.release[1])
	assertJobFinal(t, p, c, DelegationReceipt{TaskID: receipt.TaskID, TurnID: receipt.TurnID, TargetChatID: c.chatID})
	p.mu.Lock()
	calls := p.originCalls
	p.mu.Unlock()
	if calls != 0 {
		t.Fatalf("dummy parent calls=%d", calls)
	}
	for _, event := range c.Replay(0) {
		if event.Type == "chat.delivery.queued" && event.Payload["event_id"] == "result_"+receipt.TaskID {
			t.Fatal("independent result woke itself")
		}
	}
}

func TestIndependentJobCancelledSuppressesLateSynthesis(t *testing.T) {
	p := newDelegationJobProvider()
	m, r := newTestManager(t, p, Config{})
	r.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
	c := getTestChat(t, m)
	receipt, err := c.StartJob(context.Background(), JobInput{RequestID: "cancel", Prompt: "job request"})
	if err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.tasks) == 3 && !c.turnInProgress })
	if !c.CancelTask(receipt.TaskID, true) {
		t.Fatal("cancel rejected")
	}
	close(p.release[0])
	close(p.release[1])
	waitNative(t, func() bool { return countJobChildren(c, "cancelled") == 3 })
	if p.synthesisCount() != 0 {
		t.Fatal("cancelled job synthesized")
	}
}

func TestIndependentJobStrictAdmissionRollback(t *testing.T) {
	m, r, p := newStrictChatManager(t, newOKProvider(), false)
	c := getTestChat(t, m)
	input := JobInput{RequestID: "strict_job", Prompt: "work", StrictModel: true}
	if _, err := c.StartJob(context.Background(), input); !errors.Is(err, orchestrator.ErrStrictModelUnavailable) {
		t.Fatalf("strict error=%v", err)
	}
	c.mu.Lock()
	remaining := len(c.jobs) + len(c.tasks) + len(c.history) + len(c.jobAdmissions)
	c.mu.Unlock()
	if remaining != 0 || len(p.models()) != 0 {
		t.Fatal("rejected admission left effects")
	}
	r.setAvailable(true)
	receipt, err := c.StartJob(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { task, _ := c.Task(receipt.TaskID); return task.Status == "completed" })
	for _, input := range []JobInput{{Prompt: "work"}, {RequestID: "id"}} {
		if _, err := c.StartJob(context.Background(), input); !errors.Is(err, ErrInvalidDelegation) {
			t.Fatalf("invalid input=%v", err)
		}
	}
}

func TestOriginlessDeliveryStrictModelAndDedup(t *testing.T) {
	for _, available := range []bool{false, true} {
		t.Run(map[bool]string{false: "unavailable", true: "available"}[available], func(t *testing.T) {
			m, _, p := newStrictChatManager(t, newOKProvider(), available)
			c := getTestChat(t, m)
			d := Delivery{EventID: "workflow_result", TaskID: "external_task", Status: "completed", Output: "full automatic workflow output", StrictModel: true}
			if _, err := c.Deliver(context.Background(), d); err != nil {
				t.Fatal(err)
			}
			waitNative(t, func() bool {
				c.mu.Lock()
				defer c.mu.Unlock()
				return c.deliveries[d.EventID].receipt.Status != "queued"
			})
			again, err := c.Deliver(context.Background(), d)
			if err != nil || !again.Duplicate {
				t.Fatalf("duplicate=%+v %v", again, err)
			}
			if !available {
				if again.Status != "failed" || len(p.models()) != 0 {
					t.Fatalf("strict fallback %+v", again)
				}
			} else {
				waitNative(t, func() bool { return !c.TurnInProgress() })
				if again.Status != "delivered" || len(p.models()) != 1 || p.models()[0] != "configured-ceo" {
					t.Fatalf("strict wake %+v %v", again, p.models())
				}
			}
			d.StrictModel = false
			if _, err := c.Deliver(context.Background(), d); !errors.Is(err, ErrDeliveryConflict) {
				t.Fatalf("changed policy=%v", err)
			}
		})
	}
}
