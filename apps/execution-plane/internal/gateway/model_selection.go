package gateway

import (
	"context"
	"errors"
	"net/http"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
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
