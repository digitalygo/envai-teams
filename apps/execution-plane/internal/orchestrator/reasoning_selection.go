package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
)

var ErrReasoningEffortUnsupported = errors.New("reasoning effort unsupported by selected model route")

// The OpenRouter model catalog declares concrete efforts in reasoning.supported_efforts.
// Curated endpoint capabilities intersect supported_parameters across the allowed routes;
// require the reasoning parameter and a valid explicit list, never infer from old usage.
func supportedReasoningEfforts(parameters, raw []byte) []string {
	var parametersList []json.RawMessage
	if json.Unmarshal(parameters, &parametersList) != nil {
		return nil
	}
	supported := make([]string, 0, len(parametersList))
	for _, value := range parametersList {
		var parameter string
		if len(value) == 0 || value[0] != '"' || json.Unmarshal(value, &parameter) != nil {
			return nil
		}
		supported = append(supported, parameter)
	}
	if !slices.Contains(supported, "reasoning") {
		return nil
	}
	var metadata map[string]json.RawMessage
	if json.Unmarshal(raw, &metadata) != nil || metadata == nil {
		return nil
	}
	mandatory := false
	if value, exists := metadata["mandatory"]; exists {
		switch string(value) {
		case "true":
			mandatory = true
		case "false":
		default:
			return nil
		}
	}
	var levels []string
	if json.Unmarshal(metadata["supported_efforts"], &levels) != nil || levels == nil {
		return nil
	}
	seen := make(map[string]bool, len(levels))
	var result []string
	for _, level := range levels {
		if level == "" || level == usage.DefaultReasoningEffort || seen[level] {
			return nil
		}
		if _, err := usage.WithReasoningEffort(context.Background(), level); err != nil {
			return nil
		}
		seen[level] = true
		if mandatory && level == "none" {
			continue
		}
		result = append(result, level)
	}
	return result
}

const reasoningSelectionQuery = `SELECT upstream_available, sunset_at IS NOT NULL AND sunset_at <= now(), supported_parameters, reasoning FROM models WHERE id=$1`

func (s *Store) ValidateReasoningEffort(ctx context.Context, model, effort string) error {
	if effort == "" || model == "" {
		return usage.ErrInvalidReasoningEffort
	}
	if _, err := usage.WithReasoningEffort(ctx, effort); err != nil {
		return err
	}
	var available, sunset bool
	var parameters, raw []byte
	err := s.db.QueryRow(ctx, reasoningSelectionQuery, model).Scan(&available, &sunset, &parameters, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknownModel
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrModelCatalogUnavailable, err)
	}
	if !available || sunset {
		return ErrModelUnavailable
	}
	if effort == usage.DefaultReasoningEffort {
		return nil
	}
	if !slices.Contains(supportedReasoningEfforts(parameters, raw), effort) {
		return ErrReasoningEffortUnsupported
	}
	return nil
}

// Resolve the selected managed provider route before admitting an explicit effort.
// Non-OpenRouter routes and missing catalog support fail closed; an omitted
// override does not impose any new model catalog requirements on old clients.
func (rt *Runtime) ValidateRootReasoningEffort(ctx context.Context, model, effort string) error {
	if effort == "" {
		return nil
	}
	if model == "" {
		return usage.ErrInvalidReasoningEffort
	}
	if _, err := usage.WithReasoningEffort(ctx, effort); err != nil {
		return err
	}
	switch provider := rt.provider.(type) {
	case *ModelRouter:
		route, err := provider.Resolve(model)
		if err != nil || route.ProviderKey != OpenRouterAdapter || route.UpstreamModel != model {
			return ErrReasoningEffortUnsupported
		}
	case *OpenRouterClient:
	default:
		return ErrReasoningEffortUnsupported
	}
	catalog, ok := rt.resolver.(interface {
		ValidateReasoningEffort(context.Context, string, string) error
	})
	if !ok {
		return ErrModelCatalogUnavailable
	}
	return catalog.ValidateReasoningEffort(ctx, model, effort)
}
