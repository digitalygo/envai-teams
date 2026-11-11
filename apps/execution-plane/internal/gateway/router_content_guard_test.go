package gateway

import (
	"context"
	"testing"
)

func TestRouterWiresWorkspaceContentGuard(t *testing.T) {
	_, mgr, err := NewRouter(context.Background())
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}
	if mgr.ContentGuard() == nil {
		t.Fatal("production router must always wire the workspace content guard into the chat manager")
	}
}

func TestScenarioRouterWiresWorkspaceContentGuard(t *testing.T) {
	clearScenarioIntegrations(t)
	provider := &bootstrapProvider{}
	_, mgr, err := NewScenarioRouter(context.Background(), provider)
	if err != nil {
		t.Fatalf("NewScenarioRouter() error = %v", err)
	}
	if mgr.ContentGuard() == nil {
		t.Fatal("scenario router must always wire the workspace content guard into the chat manager")
	}
}
