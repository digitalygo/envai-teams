package main

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/chat"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/trace"
)

type coordResolver struct{}

func (coordResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	return orchestrator.TeamDefinition{
		ID:   "team_test",
		Name: "Team",
		Orchestrator: orchestrator.AgentDefinition{
			ID:   "agt_orchestrator",
			Name: "orchestrator",
			Mode: orchestrator.ModePrimary,
		},
	}, nil
}

func (coordResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	return "model_test", nil
}

func (coordResolver) ResolveMemberModel(context.Context, orchestrator.AgentDefinition, string) (string, error) {
	return "model_test", nil
}

type coordProvider struct{}

func (coordProvider) Chat(context.Context, string, []orchestrator.Message, []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	return orchestrator.ProviderResponse{}, errors.New("not used")
}

func TestCoordinateShutdownDrainsAndCloses(t *testing.T) {
	resolver := coordResolver{}
	rt := orchestrator.NewRuntime(resolver, coordProvider{}, subagent.Config{SubagentDepth: 1})
	mgr := chat.NewManager(rt, resolver, chat.Config{})
	t.Cleanup(mgr.Close)

	c, err := mgr.GetOrCreate(context.Background(), "usr_1", "wsp_1", "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ")
	if err != nil {
		t.Fatalf("GetOrCreate() error = %v", err)
	}
	ch, cancel := c.Subscribe()
	defer cancel()

	coordinateShutdown(mgr, &http.Server{})

	if err := c.StartTurn(context.Background(), "x"); !errors.Is(err, chat.ErrDraining) {
		t.Fatalf("StartTurn() after shutdown error = %v, want ErrDraining", err)
	}
	select {
	case _, ok := <-ch:
		if ok {
			t.Error("subscriber channel delivered a value after shutdown")
		}
	default:
		t.Error("subscriber channel not closed by the shutdown sequence")
	}
}

type shutdownTracer struct {
	entered   chan struct{}
	release   chan struct{}
	enterOnce sync.Once
	closeOnce sync.Once
	closed    atomic.Bool
}

func (t *shutdownTracer) Trace(trace.Record) {}

func (t *shutdownTracer) Close() {
	t.enterOnce.Do(func() { close(t.entered) })
	<-t.release
	t.closed.Store(true)
}

func (t *shutdownTracer) releaseClose() {
	t.closeOnce.Do(func() { close(t.release) })
}

func TestRunWaitsForShutdownCompletion(t *testing.T) {
	resolver := coordResolver{}
	rt := orchestrator.NewRuntime(resolver, coordProvider{}, subagent.Config{SubagentDepth: 1})
	tracer := &shutdownTracer{entered: make(chan struct{}), release: make(chan struct{})}
	mgr := chat.NewManager(rt, resolver, chat.Config{Trace: tracer})
	t.Cleanup(tracer.releaseClose)

	ctx, cancel := context.WithCancel(context.Background())
	srv := &http.Server{Addr: "127.0.0.1:0", Handler: http.NewServeMux()}
	done := make(chan error, 1)
	go func() { done <- run(ctx, mgr, srv) }()

	cancel()
	select {
	case <-tracer.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("gateway shutdown did not reach the trace flush")
	}

	select {
	case err := <-done:
		t.Fatalf("run returned before the shutdown trace flush completed (err = %v)", err)
	case <-time.After(200 * time.Millisecond):
	}

	tracer.releaseClose()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after the shutdown completed")
	}
	if !tracer.closed.Load() {
		t.Fatal("run returned before the trace flush completed")
	}
}
