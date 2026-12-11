package orchestrator

import (
	"context"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"sync/atomic"
	"testing"
	"time"
)

func TestSequentialDetachedRevalidatesKeyAfterQueueAndCopiesCallbacks(t *testing.T) {
	var revoked atomic.Bool
	var childCalls atomic.Int32
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	done := make(chan DetachedResult, 2)
	req := testRequest("cht_1", testUser("work"))
	req.ProjectID = "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	req.APIKeyID = "key_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	ctx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: req.ProjectID, KeyID: req.APIKeyID}, func(context.Context, string, string) error {
		if revoked.Load() {
			return auth.ErrInvalidClaims
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	parentCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	one := delegateCall("one", "one", "work", "researcher", "", true)
	one.Arguments = `{"description":"one","prompt":"work","subagent_type":"researcher","background":true,"scheduling":"sequential"}`
	two := one
	two.ID = "two"
	p := newFakeProvider([]providerHandler{respond("", one, two), respond("parent done")}, []providerHandler{func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		childCalls.Add(1)
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		}
		return respond("child done")(ctx, call)
	}})
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, p)
	req.DetachedTasks = &DetachedHooks{Start: func(context.Context, DetachedTask) (DetachedExecution, error) {
		return DetachedExecution{Context: context.Background(), Finish: func(result DetachedResult) { done <- result }}, nil
	}}
	if _, err = rt.ExecuteTurn(parentCtx, req, &EventBuffer{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first task never ran")
	}
	cancel()
	revoked.Store(true)
	close(release)
	failed := 0
	for i := 0; i < 2; i++ {
		select {
		case result := <-done:
			if result.Completion.APIKeyID != req.APIKeyID || result.Completion.ProjectID != req.ProjectID {
				t.Fatal("lost task payer")
			}
			if result.Completion.Status != StatusSucceeded {
				failed++
			}
		case <-time.After(3 * time.Second):
			t.Fatal("detached task failed to settle")
		}
	}
	if childCalls.Load() != 1 || failed != 1 {
		t.Fatalf("calls=%d failed=%d", childCalls.Load(), failed)
	}
}
