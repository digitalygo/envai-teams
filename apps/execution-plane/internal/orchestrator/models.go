package orchestrator

import (
	"context"
	"fmt"
)

const (
	RoleOrchestrator = "orchestrator"
	RoleSubagent     = "subagent"
)

// ResolveOrchestratorModel returns the effective orchestrator model via the
// cascade request > config > platform default, skipping unavailable
// candidates silently (ErrModelDefaultsMissing when no default exists).
func (s *Store) ResolveOrchestratorModel(ctx context.Context, requested string, def AgentDefinition) (string, error) {
	return s.resolveModel(ctx, RoleOrchestrator, requested, def.Model)
}

// ResolveMemberModel returns the effective subagent model via the cascade
// config > parent effective model > platform default, skipping unavailable
// candidates silently (ErrModelDefaultsMissing when no default exists).
func (s *Store) ResolveMemberModel(ctx context.Context, member AgentDefinition, parentEffective string) (string, error) {
	return s.resolveModel(ctx, RoleSubagent, member.Model, parentEffective)
}

func (s *Store) resolveModel(ctx context.Context, role string, candidates ...string) (string, error) {
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		available, err := s.ModelAvailable(ctx, candidate)
		if err != nil {
			return "", err
		}
		if available {
			return candidate, nil
		}
	}
	defaults, err := s.ModelDefaults(ctx)
	if err != nil {
		return "", err
	}
	model, ok := defaults[role]
	if !ok || model == "" {
		return "", fmt.Errorf("%w: role %q", ErrModelDefaultsMissing, role)
	}
	return model, nil
}
