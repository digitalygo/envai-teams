package gateway

import (
	"context"
	"errors"
	"net/http"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type modelCatalogValidator interface {
	ValidateModelSelection(context.Context, string) error
}

func (a *api) validateModelSelection(ctx context.Context, model string) error {
	if a.modelCatalog == nil {
		return orchestrator.ErrModelCatalogUnavailable
	}
	return a.modelCatalog.ValidateModelSelection(ctx, model)
}

func writeModelSelectionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, orchestrator.ErrUnknownModel):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "unknown_model", "model is unknown")
	case errors.Is(err, orchestrator.ErrModelUnavailable):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "model_unavailable", "model unavailable")
	case errors.Is(err, orchestrator.ErrModelIncompatible):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "model_incompatible", "model incompatible")
	case errors.Is(err, orchestrator.ErrModelCatalogUnavailable):
		writeErrorCode(w, http.StatusServiceUnavailable, "server_error", "model_catalog_unavailable", "model catalog unavailable")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
	}
}

func writeReasoningSelectionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, orchestrator.ErrInvalidMaxOutputTokens):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_max_output_tokens", "max_output_tokens must be a positive integer and requires an exact model")
	case errors.Is(err, orchestrator.ErrMaxOutputTokensUnsupported):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "unsupported_max_output_tokens", "max_output_tokens is unsupported by the selected model route or exceeds its known limit")
	case errors.Is(err, usage.ErrInvalidReasoningEffort):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "invalid_reasoning_effort", "reasoning_effort is invalid or requires an exact model")
	case errors.Is(err, orchestrator.ErrReasoningEffortUnsupported):
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "unsupported_reasoning_effort", "reasoning_effort is unsupported by the selected model route")
	default:
		writeModelSelectionError(w, err)
	}
}
