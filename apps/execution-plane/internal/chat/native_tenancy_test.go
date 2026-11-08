package chat

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestNativeJobSynthesisKeepsOriginalPayerAfterAnotherKeyTurn(t *testing.T) {
	provider := newDelegationJobProvider()
	m, r := newTestManager(t, provider, Config{})
	t.Cleanup(m.Close)
	r.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
	writer := &completionCapture{}
	m.rt.SetWriter(writer)
	c := getTestChat(t, m)
	receipt, err := c.StartJob(testAuthContext(), JobInput{RequestID: "payer-a", Prompt: "job request"})
	if err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.tasks) == 3 && !c.turnInProgress })
	otherKey := "key_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	if err = c.StartTurn(testAuthContextForKey(otherKey), "unrelated target request"); err != nil {
		t.Fatal(err)
	}
	otherTurn := c.TurnID()
	waitNative(t, func() bool { return !c.TurnInProgress() })
	duplicate, err := c.StartJob(testAuthContextForKey(otherKey), JobInput{RequestID: "payer-a", Prompt: "job request"})
	if err != nil || duplicate != receipt {
		t.Fatal(duplicate, err)
	}
	close(provider.release[0])
	close(provider.release[1])
	waitNative(t, func() bool { task, _ := c.Task(receipt.TaskID); return task.Status == "completed" })
	waitNative(t, func() bool { return len(writer.snapshot()) == 5 })
	for _, record := range writer.snapshot() {
		expected := testAPIKeyID
		if record.ID == otherTurn {
			expected = otherKey
		}
		if record.APIKeyID != expected || record.ProjectID != testProjectID {
			t.Fatalf("wrong completion payer: %+v", record)
		}
	}
	for _, event := range c.Replay(0) {
		if event.Type == "task.completed" || event.Type == "task.event" || event.Type == "chat.delivery.delivered" {
			if event.APIKeyID != testAPIKeyID {
				t.Fatalf("wrong event payer: %+v", event)
			}
		}
	}
}

func TestNativeQueuedDeliveryReauthorizesOriginalKey(t *testing.T) {
	var revoked atomic.Bool
	ctx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID}, func(context.Context, string, string) error {
		if revoked.Load() {
			return auth.ErrInvalidClaims
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p := newOKProvider()
	m, _ := newTestManager(t, p, Config{})
	t.Cleanup(m.Close)
	c := getTestChat(t, m)
	c.deliveryMu.Lock()
	_, err = c.Deliver(ctx, Delivery{EventID: "queued", TaskID: "external", Status: "completed", Output: "evidence"})
	if err != nil {
		c.deliveryMu.Unlock()
		t.Fatal(err)
	}
	revoked.Store(true)
	c.deliveryMu.Unlock()
	waitNative(t, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.deliveries["queued"].receipt.Status == "failed"
	})
	p.mu.Lock()
	calls := p.calls
	p.mu.Unlock()
	if calls != 0 {
		t.Fatalf("revoked payer made %d calls", calls)
	}
	c.mu.Lock()
	history := len(c.history)
	c.mu.Unlock()
	if history != 0 {
		t.Fatal("revoked delivery mutated history")
	}
}

func TestNativeTaskStopsWithChatLifecycle(t *testing.T) {
	p := newDelegationJobProvider()
	m, r := newTestManager(t, p, Config{})
	r.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
	c := getTestChat(t, m)
	receipt, err := c.StartJob(testAuthContext(), JobInput{RequestID: "lifecycle", Prompt: "job request"})
	if err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.tasks) == 3 && !c.turnInProgress })
	c.cancelLifecycle()
	waitNative(t, func() bool { return countJobChildren(c, "cancelled") >= 2 })
	m.Close()
	if _, err = c.StartJob(testAuthContext(), JobInput{RequestID: "new", Prompt: "work"}); err == nil || errors.Is(err, ErrTurnInProgress) {
		t.Fatalf("admitted on terminated chat: %+v %v", receipt, err)
	}
}

func TestPreparedNativeContinuationUsesOriginalPayerAuthority(t *testing.T) {
	var retryRevoked atomic.Bool
	retryKey := "key_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	ctx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: testProjectID, KeyID: retryKey}, func(_ context.Context, project, key string) error {
		if project != testProjectID {
			return auth.ErrInvalidClaims
		}
		if key == retryKey && retryRevoked.Load() {
			return auth.ErrInvalidClaims
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p := newDelegationJobProvider()
	m, r := newTestManager(t, p, Config{})
	t.Cleanup(m.Close)
	r.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
	writer := &completionCapture{}
	m.rt.SetWriter(writer)
	c := getTestChat(t, m)
	prepared := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, TurnID: "cmpl_prepared_payer", Input: "job request"}
	if err = c.StartPreparedTurn(ctx, prepared); err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.tasks) == 2 && !c.turnInProgress })
	retryRevoked.Store(true)
	close(p.release[0])
	close(p.release[1])
	waitNative(t, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.deliveries) != 2 {
			return false
		}
		for _, record := range c.deliveries {
			if record.receipt.Status != "delivered" {
				return false
			}
		}
		return true
	})
	waitNative(t, func() bool { return len(writer.snapshot()) == 5 })
	for _, record := range writer.snapshot() {
		if record.APIKeyID != testAPIKeyID {
			t.Fatalf("wrong prepared payer %+v", record)
		}
	}
	for _, event := range c.Replay(0) {
		if event.APIKeyID != testAPIKeyID {
			t.Fatalf("wrong prepared event attribution %+v", event)
		}
	}
}

func TestParentVerificationFailureCancelsNativeChildrenAndJob(t *testing.T) {
	p := newDelegationJobProvider()
	m, r := newTestManager(t, p, Config{})
	t.Cleanup(m.Close)
	r.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
	c := getTestChat(t, m)
	receipt, err := c.StartJob(testAuthContext(), JobInput{RequestID: "liveness", Prompt: "job request"})
	if err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.tasks) == 3 && !c.turnInProgress })
	c.cancelActiveTurn()
	waitNative(t, func() bool { return countJobChildren(c, "cancelled") == 3 })
	task, _ := c.Task(receipt.TaskID)
	if task.Status != "cancelled" || p.synthesisCount() != 0 {
		t.Fatal(task)
	}
}

func TestNativeSubtreeCancellationRecordsControllerWithoutChangingPayer(t *testing.T) {
	p := newDelegationJobProvider()
	m, r := newTestManager(t, p, Config{})
	t.Cleanup(m.Close)
	r.team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
	c := getTestChat(t, m)
	receipt, err := c.StartJob(testAuthContext(), JobInput{RequestID: "controller", Prompt: "job request"})
	if err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.tasks) == 3 && !c.turnInProgress })
	controller := "key_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	if ok, err := c.CancelTaskWithActor(receipt.TaskID, true, controller); !ok || err != nil {
		t.Fatal(ok, err)
	}
	waitNative(t, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, task := range c.tasks {
			if !task.settled {
				return false
			}
		}
		return true
	})
	count := 0
	for _, event := range c.Replay(0) {
		if event.Type == "task.cancelled" {
			count++
			if event.APIKeyID != testAPIKeyID || event.ActorAPIKeyID != controller {
				t.Fatalf("wrong cancellation attribution %+v", event)
			}
		}
	}
	if count != 3 {
		t.Fatalf("cancelled events=%d", count)
	}
}
