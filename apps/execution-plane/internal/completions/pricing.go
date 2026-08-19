package completions

import (
	"math"
	"os"
	"strconv"
)

// LLMRate is the price of one LLM model, in USD per 1M tokens (OpenRouter
// convention, docs/envai-aaas-progetto.md §4.2).
type LLMRate struct {
	PromptUSDPer1M     float64
	CompletionUSDPer1M float64
}

// Pricing holds the explicit rates used by Cost. Sprite CPU/RAM rates are
// hourly prices (USD per CPU-hour and per GB-hour); the LLM table maps model
// ids to per-1M-token rates with a zero-rate fallback for unknown models.
type Pricing struct {
	SpriteCPUUSDPerHour   float64
	SpriteRAMUSDPerGBHour float64
	LLM                   map[string]LLMRate
	DefaultLLM            LLMRate
}

// defaultLLMRates is the static M8 rate table. Rates are USD per 1M tokens
// and were verified against OpenRouter public pricing at milestone time.
var defaultLLMRates = map[string]LLMRate{
	"anthropic/claude-sonnet-4-5": {PromptUSDPer1M: 3.00, CompletionUSDPer1M: 15.00},
	"anthropic/claude-sonnet-4":   {PromptUSDPer1M: 3.00, CompletionUSDPer1M: 15.00},
	"openai/gpt-5-mini":           {PromptUSDPer1M: 0.25, CompletionUSDPer1M: 1.25},
	"openai/gpt-4o":               {PromptUSDPer1M: 2.50, CompletionUSDPer1M: 10.00},
}

// DefaultPricing returns the production rates: Sprite CPU/RAM from the
// SPRITE_CPU_USD_PER_HOUR and SPRITE_RAM_USD_PER_GB_HOUR environment
// variables (falling back to the public Fly.io rates 0.07 and 0.04375), and
// the static LLM rate table. Unknown models fall back to a zero rate: no
// invented price, the cost of an unknown model is 0 and never blocks
// persistence.
func DefaultPricing() Pricing {
	return Pricing{
		SpriteCPUUSDPerHour:   envFloat("SPRITE_CPU_USD_PER_HOUR", 0.07),
		SpriteRAMUSDPerGBHour: envFloat("SPRITE_RAM_USD_PER_GB_HOUR", 0.04375),
		LLM:                   defaultLLMRates,
		DefaultLLM:            LLMRate{},
	}
}

// envFloat reads a float64 environment variable, returning def when the
// variable is unset or unparsable.
func envFloat(key string, def float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

// Cost returns the completion cost in euro cents, deterministic and without
// network:
//
//	llm_usd    = prompt_tokens/1e6*rate.Prompt + completion_tokens/1e6*rate.Completion
//	sprite_usd = sprite_cpu_ms*(cpu/3_600_000) + sprite_ram_gb_ms*(ram/3_600_000)
//	tool_usd   = 0 (storage and external tools are not tracked in M8)
//	cost_cents = round((llm_usd+sprite_usd+tool_usd)*100)
//
// APPROXIMATION: the runtime aggregates the tokens of every model of the run
// into a single Usage without distinguishing per model, so the LLM side uses
// the orchestrator model rate on that total. subagentModels is therefore NOT
// used to split tokens; it only feeds the models_subagents column of the
// persisted record. The result is forced to 0 when negative or non-finite.
func (p Pricing) Cost(usage Usage, orchestratorModel string, subagentModels []string) int64 {
	rate := p.DefaultLLM
	if r, ok := p.LLM[orchestratorModel]; ok {
		rate = r
	}

	llmUSD := float64(usage.PromptTokens)/1e6*rate.PromptUSDPer1M +
		float64(usage.CompletionTokens)/1e6*rate.CompletionUSDPer1M
	spriteUSD := float64(usage.SpriteCPUMs)*(p.SpriteCPUUSDPerHour/3_600_000) +
		float64(usage.SpriteRAMGBMs)*(p.SpriteRAMUSDPerGBHour/3_600_000)
	toolUSD := 0.0 // storage and external tools are not tracked in M8

	cents := math.Round((llmUSD + spriteUSD + toolUSD) * 100)
	if math.IsNaN(cents) || math.IsInf(cents, 0) || cents < 0 {
		return 0
	}
	return int64(cents)
}
