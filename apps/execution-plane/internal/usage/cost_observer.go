package usage

import (
	"context"
	"sync"
)

type CostObservation struct {
	Amount     *string
	Currency   string
	NotInvoked bool
}
type CostObserver interface{ BeginCost() func(CostObservation) }
type costObserversKey struct{}

func WithCostObserver(ctx context.Context, observer CostObserver) context.Context {
	return context.WithValue(ctx, costObserversKey{}, []CostObserver{observer})
}
func AddCostObserver(ctx context.Context, observer CostObserver) context.Context {
	existing, _ := ctx.Value(costObserversKey{}).([]CostObserver)
	observers := append(append([]CostObserver(nil), existing...), observer)
	return context.WithValue(ctx, costObserversKey{}, observers)
}
func BeginCost(ctx context.Context) func(CostObservation) {
	observers, _ := ctx.Value(costObserversKey{}).([]CostObserver)
	callbacks := make([]func(CostObservation), 0, len(observers))
	for _, observer := range observers {
		callbacks = append(callbacks, observer.BeginCost())
	}
	var once sync.Once
	return func(result CostObservation) {
		once.Do(func() {
			for _, callback := range callbacks {
				callback(result)
			}
		})
	}
}
