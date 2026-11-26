package orchestrator

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

type mappingAdapter struct {
	mu           sync.Mutex
	chatModels   []string
	streamModels []string
	routes       []ModelRoute
}

func (a *mappingAdapter) recordRoute(ctx context.Context, model string, stream bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if stream {
		a.streamModels = append(a.streamModels, model)
	} else {
		a.chatModels = append(a.chatModels, model)
	}
	if route, ok := ModelRouteFromContext(ctx); ok {
		a.routes = append(a.routes, route)
	}
}

func (a *mappingAdapter) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	a.recordRoute(ctx, model, false)
	return ProviderResponse{Model: "provider/alias", Message: AssistantMessage{Role: "assistant", Content: "ok"}}, nil
}

func (a *mappingAdapter) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, onDelta func(string) error) (ProviderResponse, error) {
	a.recordRoute(ctx, model, true)
	if onDelta != nil {
		if err := onDelta("ok"); err != nil {
			return ProviderResponse{}, err
		}
	}
	return ProviderResponse{Model: "provider/alias", Message: AssistantMessage{Role: "assistant", Content: "ok"}}, nil
}

func (a *mappingAdapter) models() ([]string, []string, []ModelRoute) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.chatModels...), append([]string(nil), a.streamModels...), append([]ModelRoute(nil), a.routes...)
}

type mappingFiles struct{}

func (mappingFiles) Resolve(context.Context, attachments.NativeFile) ([]byte, error) {
	return nil, nil
}

func TestModelRouterMapsLogicalAndUpstreamModels(t *testing.T) {
	defaultAdapter := &mappingAdapter{}
	fakeAdapter := &mappingAdapter{}
	router := NewOpenRouterModelRouter(defaultAdapter)
	if router.DefaultProviderKey() != OpenRouterAdapter || !slices.Equal(router.AdapterKeys(), []string{OpenRouterAdapter}) {
		t.Fatalf("active adapters = %v, default = %q", router.AdapterKeys(), router.DefaultProviderKey())
	}
	if err := router.RegisterAdapter("fake", fakeAdapter); err != nil {
		t.Fatal(err)
	}
	if err := router.RegisterRoute("logical/model", "fake", "fake/upstream/model"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(router.AdapterKeys(), []string{"fake", OpenRouterAdapter}) {
		t.Fatalf("active adapters = %v", router.AdapterKeys())
	}
	route, err := router.Resolve("logical/model")
	if err != nil || route.LogicalModel != "logical/model" || route.ProviderKey != "fake" || route.UpstreamModel != "fake/upstream/model" {
		t.Fatalf("resolved route = %+v %v", route, err)
	}
	if _, err := router.Chat(context.Background(), "logical/model", nil, nil); err != nil {
		t.Fatal(err)
	}
	var deltas []string
	if _, err := router.ChatStream(context.Background(), "logical/model", nil, nil, func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(deltas) != 1 || deltas[0] != "ok" {
		t.Fatalf("deltas = %v", deltas)
	}
	if _, err := router.Chat(context.Background(), "vendor/identity", nil, nil); err != nil {
		t.Fatal(err)
	}
	chatModels, streamModels, routes := fakeAdapter.models()
	if !slices.Equal(chatModels, []string{"fake/upstream/model"}) || !slices.Equal(streamModels, []string{"fake/upstream/model"}) || len(routes) != 2 {
		t.Fatalf("fake adapter chat=%v stream=%v routes=%+v", chatModels, streamModels, routes)
	}
	for _, got := range routes {
		if got.LogicalModel != "logical/model" || got.ProviderKey != "fake" || got.UpstreamModel != "fake/upstream/model" {
			t.Fatalf("route context = %+v", got)
		}
	}
	defaultChat, _, _ := defaultAdapter.models()
	if !slices.Equal(defaultChat, []string{"vendor/identity"}) {
		t.Fatalf("identity route models = %v", defaultChat)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	beforeChat, beforeStream, _ := fakeAdapter.models()
	if _, err := router.Chat(canceled, "logical/model", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Chat error = %v", err)
	}
	if _, err := router.ChatStream(canceled, "logical/model", nil, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ChatStream error = %v", err)
	}
	afterChat, afterStream, _ := fakeAdapter.models()
	if len(afterChat) != len(beforeChat) || len(afterStream) != len(beforeStream) {
		t.Fatal("canceled adapter was called")
	}
}

func TestModelRouterFailsClosedOnInvalidRoutes(t *testing.T) {
	adapter := &mappingAdapter{}
	router := NewOpenRouterModelRouter(adapter)
	if err := router.RegisterAdapter("", nil); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("invalid adapter error = %v", err)
	}
	if err := router.RegisterRoute("", "fake", "upstream"); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("empty logical route error = %v", err)
	}
	if err := router.RegisterRoute("logical", "fake", ""); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("empty upstream route error = %v", err)
	}
	if err := router.RegisterRoute("unregistered", "native", "upstream"); err != nil {
		t.Fatal(err)
	}
	if _, err := router.Resolve("unregistered"); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("unregistered provider error = %v", err)
	}
	if _, err := router.Resolve(""); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("empty model error = %v", err)
	}
	router.routes["invalid"] = ModelRoute{LogicalModel: "invalid", ProviderKey: "", UpstreamModel: "upstream"}
	if _, err := router.Resolve("invalid"); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("invalid provider key error = %v", err)
	}
	if _, err := router.Chat(context.Background(), "", nil, nil); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("chat empty route error = %v", err)
	}
	if _, err := router.ChatStream(context.Background(), "invalid", nil, nil, nil); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("chat stream invalid provider error = %v", err)
	}
	empty := NewOpenRouterModelRouter(nil)
	if _, err := empty.Resolve("logical/model"); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("missing active adapter error = %v", err)
	}
	if _, err := empty.Chat(context.Background(), "logical/model", nil, nil); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("missing active adapter chat error = %v", err)
	}
	if _, err := empty.ChatStream(context.Background(), "logical/model", nil, nil, nil); !errors.Is(err, ErrInvalidModelRoute) {
		t.Fatalf("missing active adapter stream error = %v", err)
	}
	chatModels, streamModels, _ := adapter.models()
	if len(chatModels) != 0 || len(streamModels) != 0 {
		t.Fatal("invalid route reached adapter")
	}
}

func TestModelRouterForwardsRuntimeInjection(t *testing.T) {
	client := NewOpenRouterClient("fixture", "")
	router := NewOpenRouterModelRouter(client)
	recorder := &captureUsageRecorder{}
	ledger := &disabledMeterLedger{}
	resolver := mappingFiles{}
	router.SetUsageRecorder(recorder, "account")
	router.SetBillingLedger(ledger)
	router.SetFileResolver(resolver)
	if client.recorder != recorder || client.providerAccount != "account" {
		t.Fatal("usage recorder injection was not forwarded")
	}
	if client.billing != ledger {
		t.Fatal("billing ledger injection was not forwarded")
	}
	if client.files != resolver {
		t.Fatal("file resolver injection was not forwarded")
	}
}

type fallbackResolver struct {
	*fakeResolver
}

func (r *fallbackResolver) ResolveOrchestratorModel(context.Context, string, AgentDefinition) (string, error) {
	return "default/model", nil
}

type routeAdapter struct {
	*fakeProvider
	mu     sync.Mutex
	models []string
	routes []ModelRoute
}

func (a *routeAdapter) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	a.mu.Lock()
	a.models = append(a.models, model)
	if route, ok := ModelRouteFromContext(ctx); ok {
		a.routes = append(a.routes, route)
	}
	a.mu.Unlock()
	response, err := a.fakeProvider.Chat(ctx, model, messages, tools)
	response.Model = ""
	return response, err
}

func (a *routeAdapter) observed() ([]string, []ModelRoute) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.models...), append([]ModelRoute(nil), a.routes...)
}

func TestExactModelPinsEveryRootCallAndRoutesLogicalIdentity(t *testing.T) {
	for _, configuredChild := range []bool{false, true} {
		team := testTeam(nil, member("researcher", nil))
		childModel := "configured/child"
		if configuredChild {
			team.Members[0].Agent.Model = childModel
		}
		resolver := &fallbackResolver{fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "default/model", RoleSubagent: "sub-default"}}}
		adapter := &routeAdapter{fakeProvider: newFakeProvider(
			[]providerHandler{
				respond("", delegateCall("call_1", "Ricerca", "Fai", "researcher", "", false)),
				respond("Fatto."),
			},
			[]providerHandler{respond("Risultato")},
		)}
		router := NewOpenRouterModelRouter(adapter)
		if err := router.RegisterAdapter("fake", adapter); err != nil {
			t.Fatal(err)
		}
		if err := router.RegisterRoute("logical/model", "fake", "fake/upstream/model"); err != nil {
			t.Fatal(err)
		}
		rt := newTestRuntime(resolver, router)
		req := testRequest("cht_1", testUser("Vai"))
		req.RequestedModel = "logical/model"
		req.ExactModel = true
		events := &EventBuffer{}
		completion, err := rt.ExecuteTurn(context.Background(), req, events)
		if err != nil {
			t.Fatal(err)
		}
		if completion.Model != "logical/model" {
			t.Fatalf("completion.Model = %q, want logical/model", completion.Model)
		}
		started := eventsOfType(events.Events(), EventAgentStarted)
		if len(started) < 1 || started[0].Payload["model"] != "logical/model" {
			t.Fatalf("root agent.started models = %+v", started)
		}
		var rootDone []Event
		for _, event := range eventsOfType(events.Events(), EventAgentDone) {
			if event.Agent != nil && event.Agent.Role == "orchestrator" {
				rootDone = append(rootDone, event)
			}
		}
		if len(rootDone) != 1 || rootDone[0].Payload["requested_model"] != "logical/model" {
			t.Fatalf("root agent.done models = %+v", rootDone)
		}
		if _, ok := rootDone[0].Payload["model"]; ok {
			t.Fatal("invented provider-reported model")
		}
		models, routes := adapter.observed()
		wantChild := "fake/upstream/model"
		if configuredChild {
			wantChild = childModel
		}
		if len(models) != 3 || models[0] != "fake/upstream/model" || models[1] != wantChild || models[2] != "fake/upstream/model" {
			t.Fatalf("provider models = %v, configuredChild=%v", models, configuredChild)
		}
		for _, route := range routes {
			if route.UpstreamModel == "" || route.LogicalModel == "" {
				t.Fatalf("route context = %+v", route)
			}
		}
	}
}
