package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type fakeAdmissionChecker struct {
	err error
}

func (f *fakeAdmissionChecker) AdmissionCheck(context.Context, string, string, string, string) error {
	return f.err
}

var billingNoticeID = "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV"

func TestPreTurnDenialBlocksTurnWithoutProviderCall(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	mgr.cfg.Billing = &fakeAdmissionChecker{err: &billing.DenialError{
		Code:   "billing_wallet_insufficient",
		Notice: billing.Notice{ID: billingNoticeID, Type: "billing.credit_exhausted", Reason: "credit_exhausted", Scope: "company", Currency: "EUR"},
	}}
	c := getTestChat(t, mgr)
	err := c.StartTurn(testAuthContext(), "hello")
	denied := &BillingDenied{}
	if !errors.As(err, &denied) {
		t.Fatalf("StartTurn error = %v, want BillingDenied", err)
	}
	if provider.CallCount() != 0 {
		t.Fatalf("provider called %d times after denial", provider.CallCount())
	}
	events := c.Replay(0)
	if len(events) != 1 {
		t.Fatalf("events = %d, want only the notice", len(events))
	}
	notice := events[0]
	if notice.Type != orchestrator.EventBillingCreditExhausted || notice.ID != billingNoticeID {
		t.Fatalf("notice event = %+v", notice)
	}
	if notice.Agent != nil || notice.TurnID != nil {
		t.Fatalf("notice envelope = agent %v turn %v", notice.Agent, notice.TurnID)
	}
	if notice.Seq != 1 {
		t.Fatalf("notice seq = %d, want the real chat seq 1", notice.Seq)
	}
	if notice.Payload["scope"] != "company" || notice.Payload["reason"] != "credit_exhausted" {
		t.Fatalf("payload = %v", notice.Payload)
	}
	if strings.Contains(notice.ID, "cmpl_") {
		t.Fatal("notice reused a turn id")
	}
	if err := c.StartTurn(testAuthContext(), "hello again"); !errors.As(err, &denied) {
		t.Fatalf("second StartTurn error = %v", err)
	}
	if replayed := c.Replay(0); len(replayed) != 1 {
		t.Fatalf("duplicate notice buffered, events = %d", len(replayed))
	}
}

func TestPreTurnBillingUnavailableFailsClosed(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	mgr.cfg.Billing = &fakeAdmissionChecker{err: billing.ErrNotConfigured}
	c := getTestChat(t, mgr)
	err := c.StartTurn(testAuthContext(), "hello")
	if !errors.Is(err, ErrBillingUnavailable) {
		t.Fatalf("StartTurn error = %v, want ErrBillingUnavailable", err)
	}
	if provider.CallCount() != 0 {
		t.Fatal("provider called while billing unavailable")
	}
}

func TestNoticeEventTurnIDFollowsActiveTurn(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	t.Cleanup(mgr.Close)
	c := getTestChat(t, mgr)
	c.mu.Lock()
	c.turnInProgress = true
	c.currentTurnID = "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	appended := c.appendBillingNoticeLocked(billing.Notice{ID: billingNoticeID, Type: "billing.limit_reached", Reason: "limit_reached", Scope: "project", Currency: "EUR"})
	c.mu.Unlock()
	if !appended {
		t.Fatal("notice not appended")
	}
	events := c.Replay(0)
	if len(events) != 1 || events[0].TurnID == nil || *events[0].TurnID != "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("events = %+v", events)
	}
}
