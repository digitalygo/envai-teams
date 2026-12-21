package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func (c *OpenRouterClient) beginUsage(ctx context.Context, model string) (usage.Intent, error) {
	if c.recorder == nil {
		if c.billing != nil && c.billing.Enabled() {
			return usage.Intent{}, usage.ErrUntracked
		}
		return usage.Intent{}, nil
	}
	logicalModel := model
	var metadata usage.RouteMetadata
	if route, ok := ModelRouteFromContext(ctx); ok {
		logicalModel = route.LogicalModel
		if route.UpstreamModel != route.LogicalModel || route.ProviderKey != OpenRouterAdapter {
			metadata = usage.RouteMetadata{ProviderKey: route.ProviderKey, UpstreamModel: route.UpstreamModel}
		}
	}
	return usage.Prepare(usage.WithRouteMetadata(ctx, metadata), c.recorder, "openrouter", c.providerAccount, logicalModel, "")
}

func (c *OpenRouterClient) reserveFor(ctx context.Context, intent usage.Intent) (billing.Reservation, error) {
	if c.billing == nil || !c.billing.Enabled() {
		return billing.Reservation{}, nil
	}
	operation := intent.Scope.Phase
	if operation == "" {
		operation = intent.Scope.Purpose
	}
	return c.billing.Reserve(ctx, intent, operation)
}

func (c *OpenRouterClient) recordDeniedCall(ctx context.Context, intent usage.Intent, resErr error, response *ProviderResponse) {
	if intent.ID == "" || c.recorder == nil {
		return
	}
	response.InvocationID = intent.ID
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = usage.Complete(finishCtx, c.recorder, intent, deniedObservation(resErr))
}

func (c *OpenRouterClient) releaseNoCallReservation(ctx context.Context, intent usage.Intent, reservation billing.Reservation, response *ProviderResponse) error {
	response.InvocationID = intent.ID
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := usage.Complete(finishCtx, c.recorder, intent, usage.NoCallObservation()); err != nil {
		return err
	}
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return c.billing.Release(releaseCtx, intent, reservation.ReservationID)
}

func (c *OpenRouterClient) finishUsage(ctx context.Context, intent usage.Intent, reservation billing.Reservation, response *ProviderResponse, callErr *error) {
	if c.recorder == nil || intent.ID == "" {
		return
	}
	observation := usage.Observation{Status: "completed", RequestID: response.RequestID, Model: response.Model, InputTokens: response.InputTokensObserved, OutputTokens: response.OutputTokensObserved, Cost: response.ProviderCost, FinishedAt: time.Now().UTC()}
	if response.CachedReadTokensObserved != nil || response.CachedWriteTokensObserved != nil {
		observation.Units = map[string]any{
			"input_tokens":  response.InputTokensObserved,
			"output_tokens": response.OutputTokensObserved,
		}
		if response.CachedReadTokensObserved != nil {
			observation.Units["cached_read_tokens"] = *response.CachedReadTokensObserved
		}
		if response.CachedWriteTokensObserved != nil {
			observation.Units["cached_write_tokens"] = *response.CachedWriteTokensObserved
		}
	}
	if observation.Cost != nil {
		observation.Currency = "USD"
	}
	if *callErr == nil && response.RequestID != "" {
		observation.ServingProvider = response.servingProvider
	}
	if *callErr != nil {
		observation.Status = "outcome_unknown"
		observation.ErrorCode = "provider_outcome_unknown"
		var providerErr *ProviderError
		if errors.As(*callErr, &providerErr) {
			observation.ErrorCode = fmt.Sprintf("http_%d", providerErr.StatusCode)
			if providerErr.StatusCode < 500 {
				observation.Status = "failed"
			}
		}
	}
	response.InvocationID = intent.ID
	if err := usage.Complete(ctx, c.recorder, intent, observation); err != nil {
		*callErr = errors.Join(*callErr, err)
	}
	c.settleCall(ctx, intent, reservation, response, callErr)
}

func (c *OpenRouterClient) settleCall(ctx context.Context, intent usage.Intent, reservation billing.Reservation, response *ProviderResponse, callErr *error) {
	if reservation.ReservationID == "" || c.billing == nil {
		return
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, notices, err := c.billing.Settle(settleCtx, intent, reservation.ReservationID)
	if err != nil {
		*callErr = errors.Join(*callErr, err)
		return
	}
	if len(notices) > 0 {
		response.SettlementNotices = append(response.SettlementNotices, notices...)
	}
}

func (c *OpenRouterClient) SetBillingLedger(ledger BillingLedger) {
	c.billing = ledger
}

func (c *OpenRouterClient) billingEnabled() bool {
	return c.billing != nil && c.billing.Enabled()
}

func applySpendBounds(wire *wireChatRequest, reservation billing.Reservation) error {
	if reservation.ReservationID == "" {
		return nil
	}
	rates, err := reservation.MaxPrice.Rates()
	if err != nil {
		return errBillingBound
	}
	if !rates.Empty() && (rates.Prompt.Empty() || rates.Completion.Empty() || rates.Request.Empty()) {
		return errBillingBound
	}
	if wire.Provider == nil {
		wire.Provider = &openrouter.ProviderRouting{}
	}
	if rates.Empty() {
		wire.Provider.MaxPrice = nil
	} else {
		wire.Provider.MaxPrice = rates.ProviderMaxPrice()
	}
	require := true
	wire.Provider.RequireParameters = &require
	return nil
}

var errBillingBound = errors.New("provider: invalid spend bound from billing reservation")

func (c *OpenRouterClient) SetUsageRecorder(recorder usage.Recorder, account string) {
	c.recorder = recorder
	c.providerAccount = account
}

func applyWireUsage(response *ProviderResponse, wire wireUsage) {
	if wire.CachedReadTokens != nil {
		response.CachedReadTokensObserved = wire.CachedReadTokens
	}
	if wire.CachedWriteTokens != nil {
		response.CachedWriteTokensObserved = wire.CachedWriteTokens
	}
	if wire.PromptTokens != nil {
		response.PromptTokens = *wire.PromptTokens
		response.InputTokensObserved = wire.PromptTokens
	}
	if wire.CompletionTokens != nil {
		response.CompletionTokens = *wire.CompletionTokens
		response.OutputTokensObserved = wire.CompletionTokens
	}
	if wire.Cost != nil {
		response.CostUSD = *wire.Cost
		raw := wire.ExactCost
		if raw == "" {
			raw = json.Number(fmt.Sprintf("%.12f", *wire.Cost))
		}
		if cost, err := usage.Decimal(raw); err == nil {
			response.ProviderCost = cost
			response.CostPresent = cost != nil
		}
	}
}

func (w *wireUsage) UnmarshalJSON(data []byte) error {
	var parsed struct {
		PromptTokens     *int        `json:"prompt_tokens"`
		CompletionTokens *int        `json:"completion_tokens"`
		Cost             json.Number `json:"cost"`
		PromptDetails    struct {
			CachedTokens     json.RawMessage `json:"cached_tokens"`
			CacheWriteTokens json.RawMessage `json:"cache_write_tokens"`
		} `json:"prompt_tokens_details"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return err
	}
	w.PromptTokens = parsed.PromptTokens
	w.CompletionTokens = parsed.CompletionTokens
	w.ExactCost = parsed.Cost
	w.Cost = nil
	w.CachedReadTokens = optionalUsageCount(parsed.PromptDetails.CachedTokens)
	w.CachedWriteTokens = optionalUsageCount(parsed.PromptDetails.CacheWriteTokens)
	if parsed.Cost != "" {
		number, err := parsed.Cost.Float64()
		if err != nil {
			return err
		}
		w.Cost = &number
	}
	return nil
}

func optionalUsageCount(raw json.RawMessage) *int {
	var count *int
	if json.Unmarshal(raw, &count) != nil || count == nil || *count < 0 {
		return nil
	}
	return count
}
