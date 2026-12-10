package chat

import (
	"context"
	"crypto/sha256"
	"errors"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

var ErrLocalClientAssignment = errors.New("chat: local operation targets a client subagent")

func (m *Manager) ResolveBoundTeam(ctx context.Context, projectID, workspaceID, chatID string) (orchestrator.TeamDefinition, error) {
	return m.resolver.ResolveTeam(ctx, projectID, workspaceID, chatID)
}

func (c *Chat) StartLocalOperationTurn(ctx context.Context, op orchestrator.LocalOperation, turnProofHash [sha256.Size]byte, turnProofBound bool) (string, error) {
	parsed, err := orchestrator.NormalizeLocalOperation(op)
	if err != nil {
		return "", err
	}
	team, err := c.manager.resolver.ResolveTeam(ctx, c.projectID, c.workspaceID, c.chatID)
	if err != nil {
		return "", err
	}
	billable, err := orchestrator.LocalOperationBillable(parsed, team)
	if err != nil {
		if errors.Is(err, orchestrator.ErrLocalClientAssignment) {
			return "", ErrLocalClientAssignment
		}
		return "", err
	}
	options := turnOptions{
		legacyBackground:     false,
		localOperation:       &parsed,
		turnProofHash:        turnProofHash,
		turnProofBound:       turnProofBound,
		skipBillingAdmission: !billable,
	}
	if err := c.startUserTurnOptions(ctx, "local-operation:"+parsed.Tool, nil, options); err != nil {
		return "", err
	}
	return c.TurnID(), nil
}
