package chat

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func (c *Chat) StartTurnWithLiveClientInference(ctx context.Context, message, model string, provider orchestrator.StreamingProvider, proof [sha256.Size]byte, names []string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", ErrInvalidMessage
	}
	if strings.TrimSpace(model) == "" || isNilProvider(provider) || proof == ([sha256.Size]byte{}) {
		return "", fmt.Errorf("%w: a model, relay and turn proof are required", ErrClientInferenceUnavailable)
	}
	clientTools := make(map[string]bool, len(names))
	for _, name := range names {
		clientTools[name] = true
	}
	binding := &orchestrator.ClientInference{
		Source:              orchestrator.ClientInferenceSourcePlan,
		Model:               model,
		Provider:            provider,
		ClientToolAllowlist: clientTools,
	}
	if err := c.startUserTurnOptions(ctx, message, nil, turnOptions{
		clientInference: binding,
		requestedModel:  model,
		connectionCtx:   ctx,
		turnProofHash:   proof,
		turnProofBound:  true,
	}); err != nil {
		return "", err
	}
	return c.TurnID(), nil
}

func (c *Chat) RevokeLiveClientInferenceTurnProof(turnID string) {
	c.controlMu.Lock()
	defer c.controlMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turnClientInferenceTools && c.currentTurnID == turnID {
		c.turnProofHash = [sha256.Size]byte{}
		c.turnProofBound = false
	}
}
