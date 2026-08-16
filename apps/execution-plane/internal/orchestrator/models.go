package orchestrator

import (
	"context"
	"fmt"
)

// models_defaults role keys.
const (
	RoleOrchestrator = "orchestrator"
	RoleSubagent     = "subagent"
)

// ResolveOrchestratorModel returns the effective model for the orchestrator
// following the cascade request > config > platform default for the
// orchestrator role (docs/envai-aaas-progetto.md §6.4). Candidates that are
// empty or not available (see ModelAvailable) are skipped silently; the
// platform default is used as the last resort without an availability check.
// A missing platform default is an error wrapped as ErrModelDefaultsMissing.
func (s *Store) ResolveOrchestratorModel(ctx context.Context, requested string, def AgentDefinition) (string, error) {
	return s.resolveModel(ctx, RoleOrchestrator, requested, def.Model)
}

// ResolveMemberModel returns the effective model for a subagent following
// the cascade config > parent effective model > platform default for the
// subagent role (docs/envai-aaas-progetto.md §6.4 and
// docs/envai-aaas-orchestrazione.md §8: subagent.model ?? parent.model ??
// default_per_role). Candidates that are empty or not available are skipped
// silently; the platform default is used as the last resort without an
// availability check. A missing platform default is an error wrapped as
// ErrModelDefaultsMissing.
func (s *Store) ResolveMemberModel(ctx context.Context, member AgentDefinition, parentEffective string) (string, error) {
	return s.resolveModel(ctx, RoleSubagent, member.Model, parentEffective)
}

// resolveModel runs the cascade: first available candidate wins, otherwise
// the platform default for role. Silent fallback contract: unavailable
// candidates are skipped without error, and the resolved model is always
// reported by the caller in completion.started.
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
