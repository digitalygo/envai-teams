package billing

import (
	"context"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type Ledger struct {
	client *Client
}

func NewLedger(config Config, enabled bool) (*Ledger, error) {
	if !enabled {
		return &Ledger{}, nil
	}
	client, err := NewClient(config)
	if err != nil {
		return nil, err
	}
	return &Ledger{client: client}, nil
}

func LedgerFromEnv() (*Ledger, error) {
	return NewLedger(ConfigFromEnv(), EnabledFromEnv())
}

func (l *Ledger) Enabled() bool {
	return l != nil && l.client != nil
}

func (l *Ledger) AdmissionCheck(ctx context.Context, projectID, apiKeyID, workspaceID, chatID string) error {
	if !l.Enabled() {
		return nil
	}
	_, err := l.client.CheckAdmission(ctx, AdmissionRequest{ProjectID: projectID, APIKeyID: apiKeyID, WorkspaceID: workspaceID, ChatID: chatID})
	return err
}

func (l *Ledger) Reserve(ctx context.Context, intent usage.Intent, operation string) (Reservation, error) {
	if !l.Enabled() {
		return Reservation{}, ErrDisabled
	}
	if intent.ID == "" || intent.OwnerToken == "" {
		return Reservation{}, ErrNotConfigured
	}
	scope := intent.Scope
	return l.client.Reserve(ctx, ReservationRequest{
		InvocationID: intent.ID,
		OwnerToken:   intent.OwnerToken,
		ProjectID:    scope.ProjectID,
		APIKeyID:     scope.APIKeyID,
		WorkspaceID:  scope.WorkspaceID,
		ChatID:       scope.ChatID,
		OriginType:   scope.OriginType,
		OriginID:     scope.OriginID,
		ClaimToken:   scope.ClaimToken,
		ClaimFence:   scope.ClaimFence,
		Purpose:      scope.Purpose,
		Operation:    operation,
	})
}

func (l *Ledger) Settle(ctx context.Context, intent usage.Intent, reservationID string) (Settlement, []Notice, error) {
	if !l.Enabled() {
		return Settlement{}, nil, ErrDisabled
	}
	scope := intent.Scope
	settlement, err := l.client.Settle(ctx, reservationID, SettlementRequest{
		InvocationID: intent.ID,
		OwnerToken:   intent.OwnerToken,
		ProjectID:    scope.ProjectID,
		APIKeyID:     scope.APIKeyID,
		WorkspaceID:  scope.WorkspaceID,
		ChatID:       scope.ChatID,
		OriginType:   scope.OriginType,
		OriginID:     scope.OriginID,
		ClaimToken:   scope.ClaimToken,
		ClaimFence:   scope.ClaimFence,
	})
	if err != nil {
		return Settlement{}, nil, err
	}
	return settlement, settlement.Notices, nil
}

func (l *Ledger) Release(ctx context.Context, intent usage.Intent, reservationID string) error {
	if !l.Enabled() {
		return ErrDisabled
	}
	scope := intent.Scope
	_, err := l.client.Release(ctx, reservationID, SettlementRequest{
		InvocationID: intent.ID,
		OwnerToken:   intent.OwnerToken,
		ProjectID:    scope.ProjectID,
		APIKeyID:     scope.APIKeyID,
		WorkspaceID:  scope.WorkspaceID,
		ChatID:       scope.ChatID,
		OriginType:   scope.OriginType,
		OriginID:     scope.OriginID,
		ClaimToken:   scope.ClaimToken,
		ClaimFence:   scope.ClaimFence,
	})
	return err
}
