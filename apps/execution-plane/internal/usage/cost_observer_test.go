package usage

import (
	"context"
	"sync"
	"testing"
)

type recordingCostObserver struct {
	mu      sync.Mutex
	begins  int
	results []CostObservation
}

func (r *recordingCostObserver) BeginCost() func(CostObservation) {
	r.mu.Lock()
	r.begins++
	r.mu.Unlock()
	return func(v CostObservation) { r.mu.Lock(); defer r.mu.Unlock(); r.results = append(r.results, v) }
}
func TestCostObserverInheritanceReplacementAndExactlyOnce(t *testing.T) {
	BeginCost(context.Background())(CostObservation{})
	root, child, tool := &recordingCostObserver{}, &recordingCostObserver{}, &recordingCostObserver{}
	ctx := WithCostObserver(context.Background(), root)
	BeginCost(ctx)(CostObservation{NotInvoked: true})
	childCtx := WithCostObserver(ctx, child)
	finish := BeginCost(AddCostObserver(childCtx, tool))
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); finish(CostObservation{Currency: "USD"}) }()
	}
	wg.Wait()
	if root.begins != 1 || len(root.results) != 1 || child.begins != 1 || len(child.results) != 1 || tool.begins != 1 || len(tool.results) != 1 {
		t.Fatal(root, child, tool)
	}
	BeginCost(childCtx)(CostObservation{NotInvoked: true})
	if child.begins != 2 || tool.begins != 1 {
		t.Fatal("additional observer leaked into parent context")
	}
}
