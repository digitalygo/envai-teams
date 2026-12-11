package chat

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

type failingDefaultResolver struct {
	fakeResolver
	orchestratorErr error
}

func (r *failingDefaultResolver) ResolveOrchestratorModel(ctx context.Context, requested string, definition orchestrator.AgentDefinition) (string, error) {
	if r.orchestratorErr != nil {
		return "", r.orchestratorErr
	}
	return r.fakeResolver.ResolveOrchestratorModel(ctx, requested, definition)
}

func TestMessageAdmissionSkipsEagerModelResolution(t *testing.T) {
	resolver := &failingDefaultResolver{fakeResolver: fakeResolver{team: testTeam(), model: testModel}, orchestratorErr: errors.New("catalog offline")}
	runtime := orchestrator.NewRuntime(resolver, newOKProvider(), subagent.Config{SubagentDepth: 1})
	manager := NewManager(runtime, resolver, Config{})
	t.Cleanup(manager.Close)
	if _, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, "normal_chat"); err == nil {
		t.Fatal("normal load ignored the default model failure")
	}
	if _, err := manager.GetOrCreateForMessageAdmission(context.Background(), testProjectID, testWSPID, "admission_chat"); err != nil {
		t.Fatalf("message admission resolved the default model: %v", err)
	}
}

func TestDefaultRootModelResolutionErrorsAreTyped(t *testing.T) {
	resolver := &failingDefaultResolver{fakeResolver: fakeResolver{team: testTeam(), teamErr: errors.New("chat lookup failed")}}
	runtime := orchestrator.NewRuntime(resolver, newOKProvider(), subagent.Config{SubagentDepth: 1})
	manager := NewManager(runtime, resolver, Config{})
	if _, err := manager.resolveDefaultRootModel(context.Background(), testProjectID, testWSPID, testChatID); err == nil {
		t.Fatal("team resolution failure was ignored")
	}
	resolver.teamErr = nil
	resolver.orchestratorErr = errors.New("catalog offline")
	if _, err := manager.resolveDefaultRootModel(context.Background(), testProjectID, testWSPID, testChatID); !errors.Is(err, orchestrator.ErrModelCatalogUnavailable) {
		t.Fatalf("default model failure = %v", err)
	}
}
