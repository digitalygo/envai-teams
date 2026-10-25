package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func (c *OpenRouterClient) beginUsage(ctx context.Context, model string) (usage.Intent, error) {
	if c.recorder == nil {
		return usage.Intent{}, nil
	}
	return usage.Prepare(ctx, c.recorder, "openrouter", c.providerAccount, model, "")
}

func (c *OpenRouterClient) finishUsage(ctx context.Context, intent usage.Intent, response *ProviderResponse, callErr *error) {
	if c.recorder == nil || intent.ID == "" {
		return
	}
	observation := usage.Observation{Status: "completed", RequestID: response.RequestID, Model: response.Model, InputTokens: response.InputTokensObserved, OutputTokens: response.OutputTokensObserved, Cost: response.ProviderCost, FinishedAt: time.Now().UTC()}
	if observation.Cost != nil {
		observation.Currency = "USD"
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
}

func (c *OpenRouterClient) SetUsageRecorder(recorder usage.Recorder, account string) {
	c.recorder = recorder
	c.providerAccount = account
}

func applyWireUsage(response *ProviderResponse, wire wireUsage) {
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
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return err
	}
	w.PromptTokens = parsed.PromptTokens
	w.CompletionTokens = parsed.CompletionTokens
	w.ExactCost = parsed.Cost
	if parsed.Cost != "" {
		number, err := parsed.Cost.Float64()
		if err != nil {
			return err
		}
		w.Cost = &number
	}
	return nil
}
