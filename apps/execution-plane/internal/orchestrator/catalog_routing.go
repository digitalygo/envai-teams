package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/jackc/pgx/v5"
)

type OpenRouterCatalogRouting interface {
	OpenRouterOnly(context.Context, string) ([]string, error)
}

func (s *Store) OpenRouterOnly(ctx context.Context, model string) ([]string, error) {
	var raw []byte
	err := s.db.QueryRow(ctx, `SELECT catalog_metadata FROM models WHERE id=$1`, model).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && len(raw) == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrModelCatalogUnavailable, err)
	}
	var metadata struct {
		Only []string `json:"routing_only"`
	}
	if err := json.Unmarshal(raw, &metadata); err != nil || metadata.Only == nil {
		return nil, ErrModelCatalogUnavailable
	}
	return metadata.Only, nil
}

func (c *OpenRouterClient) SetOpenRouterCatalogRouting(resolver OpenRouterCatalogRouting) {
	c.catalogRouting = resolver
}

func (c *OpenRouterClient) providerPolicy(ctx context.Context, model string, messages []Message) (openrouter.ProviderRouting, error) {
	if options, ok := ctx.Value(chatOptionsKey{}).(chatOptions); ok && options.providerPolicy != nil {
		return *options.providerPolicy, nil
	}
	if c.catalogRouting == nil {
		return openrouter.Policy(), nil
	}
	logicalModel := model
	if route, ok := ModelRouteFromContext(ctx); ok {
		logicalModel = route.LogicalModel
	}
	only, err := c.catalogRouting.OpenRouterOnly(ctx, logicalModel)
	if err != nil {
		return openrouter.ProviderRouting{}, err
	}
	if only == nil {
		return openrouter.Policy(), nil
	}
	if _, protected := pii.TurnFromContext(ctx); protected || messagesHaveNativeFiles(messages) {
		return openrouter.Policy().WithCatalogOnly(only)
	}
	return openrouter.CatalogPolicy(only)
}
