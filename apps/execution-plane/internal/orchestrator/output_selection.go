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
	ErrInvalidMaxOutputTokens     = errors.New("invalid max_output_tokens or missing exact model")
	ErrMaxOutputTokensUnsupported = errors.New("max_output_tokens unsupported by selected model route")
	ErrMaxOutputTokensIncomplete  = errors.New("provider response incomplete with explicit max_output_tokens")
)

const outputSelectionQuery = `SELECT upstream_available, sunset_at IS NOT NULL AND sunset_at <= now(), supported_parameters, max_completion_tokens FROM models WHERE id=$1`

// ValidateMaxOutputTokens is deliberately tied to the curated endpoint
// intersection and the minimum known completion limit. Unknown limits and
// parameter support do not authorize a provider request.
func (s *Store) ValidateMaxOutputTokens(ctx context.Context, model string, maxTokens int) error {
	if model == "" || maxTokens <= 0 {
		return ErrInvalidMaxOutputTokens
	}
	var available, sunset bool
	var parameters []byte
	var limit sql.NullInt64
	err := s.db.QueryRow(ctx, outputSelectionQuery, model).Scan(&available, &sunset, &parameters, &limit)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknownModel
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrModelCatalogUnavailable, err)
	}
	if !available || sunset {
		return ErrModelUnavailable
	}
	// OpenRouter's catalog advertises max_tokens as a supported request
	// parameter. The explicit wire field uses this documented alias only
	// when the entire curated route declares support.
	var raw []json.RawMessage
	if json.Unmarshal(parameters, &raw) != nil || !limit.Valid || limit.Int64 <= 0 || int64(maxTokens) > limit.Int64 {
		return ErrMaxOutputTokensUnsupported
	}
	var supported []string
	for _, entry := range raw {
		var parameter string
		if len(entry) == 0 || entry[0] != '"' || json.Unmarshal(entry, &parameter) != nil {
			return ErrMaxOutputTokensUnsupported
		}
		supported = append(supported, parameter)
	}
	if !slices.Contains(supported, "max_tokens") {
		return ErrMaxOutputTokensUnsupported
	}
	return nil
}

// ValidateRootMaxOutputTokens rejects routes that cannot guarantee this wire
// policy. A missing override preserves the existing runtime behavior.
func (rt *Runtime) ValidateRootMaxOutputTokens(ctx context.Context, model string, maxTokens int) error {
	if maxTokens == 0 {
		return nil
	}
	if model == "" || maxTokens < 0 {
		return ErrInvalidMaxOutputTokens
	}
	switch provider := rt.provider.(type) {
	case *ModelRouter:
		route, err := provider.Resolve(model)
		if err != nil || route.ProviderKey != OpenRouterAdapter || route.UpstreamModel != model {
			return ErrMaxOutputTokensUnsupported
		}
	case *OpenRouterClient:
	default:
		return ErrMaxOutputTokensUnsupported
	}
	validator, ok := rt.resolver.(interface {
		ValidateMaxOutputTokens(context.Context, string, int) error
	})
	if !ok {
		return ErrModelCatalogUnavailable
	}
	return validator.ValidateMaxOutputTokens(ctx, model, maxTokens)
}

type maxOutputTokensKey struct{}

// This value is set only for the parent provider request; it is deliberately
// absent from child/utility/compaction contexts and global configuration.
func withMaxOutputTokens(ctx context.Context, maxTokens int) context.Context {
	return context.WithValue(ctx, maxOutputTokensKey{}, maxTokens)
}

func maxOutputTokensFromContext(ctx context.Context) int {
	value, _ := ctx.Value(maxOutputTokensKey{}).(int)
	return value
}
