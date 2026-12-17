package chat

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

var ErrLocalDelegationUnavailable = errors.New("chat: local delegation unavailable")

func (c *Chat) StartTurnWithLocalDelegation(ctx context.Context, message, model string, modelSet bool, delegation *orchestrator.LocalDelegation) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", ErrInvalidMessage
	}
	if delegation == nil || delegation.Validate() != nil {
		return "", fmt.Errorf("%w: no live local delegation channel", ErrLocalDelegationUnavailable)
	}
	members := make(map[string]string, len(delegation.Members))
	for agent, memberModel := range delegation.Members {
		members[agent] = memberModel
	}
	var pins map[string]orchestrator.LocalDelegationMemberPin
	if delegation.Pins != nil {
		pins = make(map[string]orchestrator.LocalDelegationMemberPin, len(delegation.Pins))
		for agent, pin := range delegation.Pins {
			pins[agent] = pin
		}
	}
	options := turnOptions{
		localDelegation: &orchestrator.LocalDelegation{Callback: delegation.Callback, TeamID: delegation.TeamID, Members: members, Pins: pins, TurnProofHash: delegation.TurnProofHash, TurnProofBound: delegation.TurnProofBound, ShareFinalResult: delegation.ShareFinalResult},
	}
	if modelSet {
		if strings.TrimSpace(model) == "" || strings.TrimSpace(model) != model {
			return "", fmt.Errorf("%w: root model is required", ErrLocalDelegationUnavailable)
		}
		options.requestedModel = model
	} else {
		options.strictModel = true
	}
	if err := c.startUserTurnOptions(ctx, message, nil, options); err != nil {
		return "", err
	}
	return c.TurnID(), nil
}

func (c *Chat) RevokeLocalDelegationTurnProof(turnID string) {
	if turnID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.currentTurnID != turnID || !c.turnLocalDelegation {
		return
	}
	c.turnProofHash = [32]byte{}
	c.turnProofBound = false
	c.clearTaskProofsLocked(turnID)
}

func (c *Chat) turnProofSnapshotLocked(turnID string) (bool, [sha256.Size]byte, bool) {
	if turnID == "" || c.currentTurnID != turnID || !c.turnInProgress || c.terminalDone {
		return false, [sha256.Size]byte{}, false
	}
	if !c.turnLocalDelegation && !c.turnLocalOperation {
		return false, [sha256.Size]byte{}, false
	}
	return true, c.turnProofHash, c.turnProofBound
}

func (c *Chat) clearTaskProofsLocked(turnID string) {
	if turnID == "" {
		return
	}
	for _, task := range c.tasks {
		if task.OriginTurnID == turnID {
			task.turnProofHash = [sha256.Size]byte{}
			task.turnProofBound = false
		}
	}
}
