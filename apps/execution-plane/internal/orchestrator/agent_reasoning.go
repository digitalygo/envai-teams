package orchestrator

import (
	"context"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func agentReasoningContext(ctx context.Context, agent AgentDefinition) (context.Context, error) {
	configured, exists := agent.Config["reasoning_effort"]
	if !exists {
		return usage.WithReasoningEffort(ctx, usage.DefaultReasoningEffort)
	}
	effort, ok := configured.(string)
	if !ok || effort == "" {
		return ctx, usage.ErrInvalidReasoningEffort
	}
	return usage.WithReasoningEffort(ctx, effort)
}
