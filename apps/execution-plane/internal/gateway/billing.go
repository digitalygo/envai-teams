package gateway

import (
	"context"
	"encoding/json"
	"log"
	"net/http"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type billingLedger struct {
	ledger   *billing.Ledger
	notifier orchestrator.BillingNotifier
}

func (b *billingLedger) Enabled() bool {
	return b.ledger.Enabled()
}

func (b *billingLedger) Reserve(ctx context.Context, intent usage.Intent, operation string) (billing.Reservation, error) {
	return b.ledger.Reserve(ctx, intent, operation)
}

func (b *billingLedger) Settle(ctx context.Context, intent usage.Intent, reservationID string) (billing.Settlement, []billing.Notice, error) {
	settlement, notices, err := b.ledger.Settle(ctx, intent, reservationID)
	if err == nil && b.notifier != nil && len(notices) > 0 {
		for _, notice := range notices {
			b.notifier.EmitBillingNotice(ctx, notice)
		}
		return settlement, nil, nil
	}
	return settlement, notices, err
}

func (b *billingLedger) Release(ctx context.Context, intent usage.Intent, reservationID string) error {
	return b.ledger.Release(ctx, intent, reservationID)
}

func (b *billingLedger) AdmissionCheck(ctx context.Context, projectID, apiKeyID, workspaceID, chatID string) error {
	return b.ledger.AdmissionCheck(ctx, projectID, apiKeyID, workspaceID, chatID)
}

func wireBilling() *billingLedger {
	ledger, err := billing.LedgerFromEnv()
	if err != nil {
		log.Fatalf("gateway billing: %v", err)
		return nil
	}
	return &billingLedger{ledger: ledger}
}

var _ chat.AdmissionChecker = (*billingLedger)(nil)
var _ orchestrator.BillingLedger = (*billingLedger)(nil)

func writeBillingDenial(w http.ResponseWriter, denial *billing.DenialError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusPaymentRequired)
	notice := map[string]any{
		"id":       denial.Notice.ID,
		"type":     denial.Notice.Type,
		"reason":   denial.Notice.Reason,
		"scope":    denial.Notice.Scope,
		"currency": denial.Notice.Currency,
	}
	if denial.Notice.ResetAt != nil && *denial.Notice.ResetAt != "" {
		notice["reset_at"] = *denial.Notice.ResetAt
	}
	if denial.Notice.Scoped() {
		if denial.Notice.Amount != nil && *denial.Notice.Amount != "" {
			notice["amount"] = *denial.Notice.Amount
		}
		if denial.Notice.Remaining != nil && *denial.Notice.Remaining != "" {
			notice["remaining"] = *denial.Notice.Remaining
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"type":    "billing_error",
			"code":    denial.Code,
			"details": map[string]any{"notice": notice},
		},
	})
}
