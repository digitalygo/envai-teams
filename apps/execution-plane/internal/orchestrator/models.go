package orchestrator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

var (
	ErrUnknownModel            = errors.New("model: unknown")
	ErrModelUnavailable        = errors.New("model: unavailable")
	ErrModelIncompatible       = errors.New("model: incompatible")
	ErrModelCatalogUnavailable = errors.New("model: catalog unavailable")
)

const modelSelectionQuery = `SELECT upstream_available, sunset_at IS NOT NULL AND sunset_at <= now(), context_length, architecture, supported_parameters FROM models WHERE id=$1`

type modelCapabilities struct {
	InputModalities  []string `json:"input_modalities"`
	OutputModalities []string `json:"output_modalities"`
}

func (s *Store) ValidateModelSelection(ctx context.Context, model string) error {
	var available, sunsetPassed bool
	var window sql.NullInt64
	var architecture, supported []byte
	err := s.db.QueryRow(ctx, modelSelectionQuery, model).Scan(&available, &sunsetPassed, &window, &architecture, &supported)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknownModel
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrModelCatalogUnavailable, err)
	}
	if !available || sunsetPassed {
		return ErrModelUnavailable
	}
	if !window.Valid || window.Int64 <= 0 {
		return ErrModelIncompatible
	}
	var capabilities modelCapabilities
	if len(architecture) == 0 || json.Unmarshal(architecture, &capabilities) != nil || !slices.Contains(capabilities.InputModalities, "text") || !slices.Contains(capabilities.OutputModalities, "text") {
		return ErrModelIncompatible
	}
	var parameters []string
	if len(supported) == 0 || json.Unmarshal(supported, &parameters) != nil || !slices.Contains(parameters, "tools") {
		return ErrModelIncompatible
	}
	return nil
}

func (s *Store) ModelContextWindow(ctx context.Context, model string) (int, error) {
	var window sql.NullInt64
	if err := s.db.QueryRow(ctx, `SELECT context_length FROM models WHERE id=$1 AND `+chatMetadataAvailability, model).Scan(&window); err != nil {
		return 0, err
	}
	if !window.Valid || window.Int64 <= 0 {
		return 0, fmt.Errorf("model context window unavailable")
	}
	return int(window.Int64), nil
}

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
	chatCapable, err := s.ModelChatCapable(ctx, model)
	if err != nil {
		return "", err
	}
	if !chatCapable {
		return "", fmt.Errorf("%w: role %q", ErrModelDefaultsMissing, role)
	}
	return model, nil
}

func (s *Store) ModelInputModalities(ctx context.Context, model string) ([]string, error) {
	var raw []byte
	if err := s.db.QueryRow(ctx, `SELECT architecture FROM models WHERE id=$1 AND `+chatMetadataAvailability, model).Scan(&raw); err != nil {
		return nil, err
	}
	var architecture struct {
		InputModalities []string `json:"input_modalities"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &architecture) != nil || architecture.InputModalities == nil {
		return nil, fmt.Errorf("model input modalities unavailable")
	}
	return architecture.InputModalities, nil
}
