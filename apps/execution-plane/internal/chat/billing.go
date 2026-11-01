package chat

import (
	"context"
	"errors"
	"fmt"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const maxTrackedBillingNotices = 64

type AdmissionChecker interface {
	AdmissionCheck(ctx context.Context, projectID, apiKeyID, workspaceID, chatID string) error
}

type BillingDenied struct {
	Denial *billing.DenialError
}

func (e *BillingDenied) Error() string {
	return fmt.Sprintf("billing: admission denied: %s", e.Denial.Code)
}

func (e *BillingDenied) Unwrap() error {
	return e.Denial
}

func (c *Chat) admissionDenied(ctx context.Context, identityProjectID, apiKeyID string) error {
	checker := c.manager.cfg.Billing
	if checker == nil {
		return nil
	}
	return checker.AdmissionCheck(ctx, c.projectID, apiKeyID, c.workspaceID, c.chatID)
}

func (c *Chat) appendBillingNoticeLocked(notice billing.Notice) bool {
	if !validBillingNotice(notice) {
		return false
	}
	if c.billingNotices == nil {
		c.billingNotices = make(map[string]struct{}, maxTrackedBillingNotices)
	}
	if _, seen := c.billingNotices[notice.ID]; seen {
		return false
	}
	event, ok := orchestrator.BillingNoticeEvent(notice)
	if !ok {
		return false
	}
	turnID := ""
	if c.turnInProgress && !c.terminalDone && c.currentTurnID != "" {
		turnID = c.currentTurnID
	}
	c.trackBillingNoticeLocked(notice.ID)
	c.appendEventLocked(event, turnID)
	return true
}

func (c *Chat) trackBillingNoticeLocked(id string) {
	if len(c.billingNotices) >= maxTrackedBillingNotices {
		c.evictOldestBillingNoticeLocked()
	}
	c.billingNotices[id] = struct{}{}
}

func (c *Chat) evictOldestBillingNoticeLocked() {
	for id := range c.billingNotices {
		delete(c.billingNotices, id)
		return
	}
}

func validBillingNotice(notice billing.Notice) bool {
	return notice.ID != "" && (notice.Type == orchestrator.EventBillingLimitReached || notice.Type == orchestrator.EventBillingCreditExhausted)
}

func (m *Manager) EmitBillingNotice(ctx context.Context, notice billing.Notice) {
	if !validBillingNotice(notice) {
		return
	}
	chatID := billingNoticeChatID(ctx)
	if chatID == "" {
		return
	}
	chat, ok := m.Get(chatID)
	if !ok || chat == nil {
		return
	}
	chat.mu.Lock()
	defer chat.mu.Unlock()
	if chat.invalidated {
		return
	}
	chat.appendBillingNoticeLocked(notice)
}

func billingNoticeChatID(ctx context.Context) string {
	scope, ok := usage.FromContext(ctx)
	if !ok {
		return ""
	}
	return scope.ChatID
}

var ErrBillingUnavailable = errors.New("billing control-plane unavailable")
