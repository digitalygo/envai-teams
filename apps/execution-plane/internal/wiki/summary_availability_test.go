package wiki

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSummaryAvailabilityCircuitOnlyChangesFutureSelection(t *testing.T) {
	now := time.Unix(100, 0)
	circuit := &SummaryAvailability{Cooldown: time.Minute, now: func() time.Time { return now }}
	if circuit.Select(DefaultSummaryModel) != DefaultSummaryModel {
		t.Fatal("primary not selected")
	}
	circuit.RecordFailure(DefaultSummaryModel, context.Canceled)
	if circuit.Select(DefaultSummaryModel) != DefaultSummaryModel {
		t.Fatal("cancellation opened circuit")
	}
	circuit.RecordFailure(DefaultSummaryModel, errors.New("malformed response"))
	if circuit.Select(DefaultSummaryModel) != DefaultSummaryModel {
		t.Fatal("nonavailability opened circuit")
	}
	circuit.RecordFailure(DefaultSummaryModel, ErrSummaryOutcomeUnknown)
	if circuit.Select(DefaultSummaryModel) != FallbackSummaryModel {
		t.Fatal("new source not routed to fallback")
	}
	now = now.Add(30 * time.Second)
	circuit.RecordFailure(FallbackSummaryModel, ErrSummaryOutcomeUnknown)
	now = now.Add(31 * time.Second)
	if circuit.Select(DefaultSummaryModel) != DefaultSummaryModel {
		t.Fatal("fallback failure extended primary cooldown")
	}
	circuit.RecordFailure(DefaultSummaryModel, ErrSummaryPrimaryUnavailable)
	if circuit.Select(DefaultSummaryModel) != FallbackSummaryModel {
		t.Fatal("provider rejection did not open circuit")
	}
	force := &SummaryAvailability{ForceFallback: true}
	if force.Select(DefaultSummaryModel) != FallbackSummaryModel {
		t.Fatal("operator override ignored")
	}
}

func TestSummaryCatalogSelectsFallbackBeforeAdmissionAndFailsClosed(t *testing.T) {
	ctx := context.Background()
	status := map[string]bool{DefaultSummaryModel: false, FallbackSummaryModel: true}
	a := &SummaryAvailability{Available: func(_ context.Context, model string) (bool, error) { return status[model], nil }}
	if model, ok := a.SelectFor(ctx, DefaultSummaryModel); model != FallbackSummaryModel || !ok {
		t.Fatal(model, ok)
	}
	status[DefaultSummaryModel] = true
	if model, ok := a.SelectFor(ctx, DefaultSummaryModel); model != DefaultSummaryModel || !ok {
		t.Fatal(model, ok)
	}
	a.ForceFallback = true
	status[FallbackSummaryModel] = false
	if model, ok := a.SelectFor(ctx, DefaultSummaryModel); model != FallbackSummaryModel || ok {
		t.Fatal(model, ok)
	}
	a.ForceFallback = false
	a.Available = func(context.Context, string) (bool, error) { return false, errors.New("catalog unavailable") }
	if _, ok := a.SelectFor(ctx, DefaultSummaryModel); ok {
		t.Fatal("catalog outage authorized inference")
	}
}
