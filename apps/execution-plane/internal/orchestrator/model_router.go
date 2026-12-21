package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const OpenRouterAdapter = "openrouter"

var ErrInvalidModelRoute = errors.New("model route unavailable")

type ModelRoute struct {
	LogicalModel  string
	ProviderKey   string
	UpstreamModel string
}

type modelRouteKey struct{}

func WithModelRoute(ctx context.Context, route ModelRoute) context.Context {
	return context.WithValue(ctx, modelRouteKey{}, route)
}

func ModelRouteFromContext(ctx context.Context) (ModelRoute, bool) {
	route, ok := ctx.Value(modelRouteKey{}).(ModelRoute)
	return route, ok
}

type ModelRouter struct {
	adapters           map[string]Provider
	routes             map[string]ModelRoute
	defaultProviderKey string
}

func NewOpenRouterModelRouter(adapter Provider) *ModelRouter {
	router := &ModelRouter{
		adapters:           map[string]Provider{},
		routes:             map[string]ModelRoute{},
		defaultProviderKey: OpenRouterAdapter,
	}
	if adapter != nil {
		router.adapters[OpenRouterAdapter] = adapter
	}
	return router
}

func (r *ModelRouter) AdapterKeys() []string {
	keys := make([]string, 0, len(r.adapters))
	for key := range r.adapters {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func (r *ModelRouter) DefaultProviderKey() string {
	return r.defaultProviderKey
}

func (r *ModelRouter) RegisterAdapter(key string, adapter Provider) error {
	if key == "" || adapter == nil {
		return ErrInvalidModelRoute
	}
	r.adapters[key] = adapter
	return nil
}

func (r *ModelRouter) RegisterRoute(logical, providerKey, upstream string) error {
	if logical == "" || providerKey == "" || upstream == "" {
		return ErrInvalidModelRoute
	}
	r.routes[logical] = ModelRoute{LogicalModel: logical, ProviderKey: providerKey, UpstreamModel: upstream}
	return nil
}

func (r *ModelRouter) Resolve(logical string) (ModelRoute, error) {
	if logical == "" {
		return ModelRoute{}, ErrInvalidModelRoute
	}
	route, ok := r.routes[logical]
	if !ok {
		route = ModelRoute{LogicalModel: logical, ProviderKey: r.defaultProviderKey, UpstreamModel: logical}
	}
	route.LogicalModel = logical
	if route.ProviderKey == "" || route.UpstreamModel == "" {
		return ModelRoute{}, ErrInvalidModelRoute
	}
	if _, ok := r.adapters[route.ProviderKey]; !ok {
		return ModelRoute{}, fmt.Errorf("%w: adapter %q is not registered", ErrInvalidModelRoute, route.ProviderKey)
	}
	return route, nil
}

func (r *ModelRouter) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	if err := ctx.Err(); err != nil {
		return ProviderResponse{}, err
	}
	route, err := r.Resolve(model)
	if err != nil {
		return ProviderResponse{}, err
	}
	adapter := r.adapters[route.ProviderKey]
	return adapter.Chat(WithModelRoute(ctx, route), route.UpstreamModel, messages, tools)
}

func (r *ModelRouter) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(string) error) (ProviderResponse, error) {
	if err := ctx.Err(); err != nil {
		return ProviderResponse{}, err
	}
	route, err := r.Resolve(model)
	if err != nil {
		return ProviderResponse{}, err
	}
	adapter := r.adapters[route.ProviderKey]
	if streaming, ok := adapter.(StreamingProvider); ok {
		return streaming.ChatStream(WithModelRoute(ctx, route), route.UpstreamModel, messages, tools, onDelta)
	}
	return adapter.Chat(WithModelRoute(ctx, route), route.UpstreamModel, messages, tools)
}

func (r *ModelRouter) SetUsageRecorder(recorder usage.Recorder, account string) {
	for _, adapter := range r.adapters {
		if setter, ok := adapter.(interface{ SetUsageRecorder(usage.Recorder, string) }); ok {
			setter.SetUsageRecorder(recorder, account)
		}
	}
}

func (r *ModelRouter) SetBillingLedger(ledger BillingLedger) {
	for _, adapter := range r.adapters {
		if setter, ok := adapter.(interface{ SetBillingLedger(BillingLedger) }); ok {
			setter.SetBillingLedger(ledger)
		}
	}
}

func (r *ModelRouter) SetOpenRouterCatalogRouting(resolver OpenRouterCatalogRouting) {
	if setter, ok := r.adapters[OpenRouterAdapter].(interface {
		SetOpenRouterCatalogRouting(OpenRouterCatalogRouting)
	}); ok {
		setter.SetOpenRouterCatalogRouting(resolver)
	}
}

func (r *ModelRouter) SetFileResolver(resolver FileResolver) {
	for _, adapter := range r.adapters {
		if setter, ok := adapter.(interface{ SetFileResolver(FileResolver) }); ok {
			setter.SetFileResolver(resolver)
		}
	}
}

var _ Provider = (*ModelRouter)(nil)
var _ StreamingProvider = (*ModelRouter)(nil)
