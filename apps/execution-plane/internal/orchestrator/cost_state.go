package orchestrator

import (
	"errors"
	"math"
	"strconv"
	"sync"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type providerCostState struct {
	mu      sync.Mutex
	calls   int
	pending int
	amount  float64
	unknown bool
	frozen  bool
}

func (s *providerCostState) BeginCost() func(usage.CostObservation) {
	s.mu.Lock()
	if s.frozen {
		s.mu.Unlock()
		return func(usage.CostObservation) {}
	}
	s.calls++
	s.pending++
	s.mu.Unlock()
	return func(result usage.CostObservation) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.frozen {
			return
		}
		s.pending--
		if result.NotInvoked {
			s.calls--
			return
		}
		if result.Amount == nil || result.Currency != "USD" {
			s.unknown = true
			return
		}
		amount, err := strconv.ParseFloat(*result.Amount, 64)
		if err != nil || amount < 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
			s.unknown = true
			return
		}
		if math.IsInf(s.amount+amount, 0) {
			s.unknown = true
			return
		}
		s.amount += amount
	}
}
func (s *providerCostState) freeze() (float64, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frozen = true
	return s.amount, s.unknown || s.pending > 0, s.calls > 0
}
func providerCostObservation(response ProviderResponse, err error) usage.CostObservation {
	if errors.Is(err, usage.ErrUntracked) {
		return usage.CostObservation{NotInvoked: true}
	}
	amount := response.ProviderCost
	if amount == nil && (response.CostPresent || response.CostUSD != 0) {
		value := strconv.FormatFloat(response.CostUSD, 'f', -1, 64)
		amount = &value
	}
	return usage.CostObservation{Amount: amount, Currency: "USD"}
}
