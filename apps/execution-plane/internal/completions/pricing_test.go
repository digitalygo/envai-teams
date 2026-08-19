package completions

import (
	"math"
	"testing"
)

// knownModel is a model present in the default rate table.
const knownModel = "openai/gpt-5-mini"

// TestCostExactCents checks the cents for known usages: a full 1M-prompt +
// 1M-completion call at the gpt-5-mini rates is 0.25 + 1.25 = 1.50 USD = 150
// cents, and one Sprite CPU-hour at 0.07 plus one RAM GB-hour at 0.04375 is
// 7 + 4.375 = 11.375 cents, rounded to 11.
func TestCostExactCents(t *testing.T) {
	t.Parallel()

	p := DefaultPricing()

	tests := []struct {
		name  string
		usage Usage
		model string
		want  int64
	}{
		{"llm exact 1M tokens", Usage{PromptTokens: 1_000_000, CompletionTokens: 1_000_000}, knownModel, 150},
		{"sprite one cpu hour", Usage{SpriteCPUMs: 3_600_000}, "", 7},
		{"sprite one ram gb hour", Usage{SpriteRAMGBMs: 3_600_000}, "", 4},
		{"sprite cpu+ram rounds", Usage{SpriteCPUMs: 3_600_000, SpriteRAMGBMs: 3_600_000}, "", 11},
		{"mixed llm and sprite", Usage{PromptTokens: 1_000_000, SpriteCPUMs: 3_600_000}, knownModel, 32},
		{"zero usage", Usage{}, knownModel, 0},
		{"prompt only", Usage{PromptTokens: 1_000_000}, knownModel, 25},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := p.Cost(tt.usage, tt.model, nil); got != tt.want {
				t.Errorf("Cost(%+v, %q) = %d, want %d", tt.usage, tt.model, got, tt.want)
			}
		})
	}
}

// TestCostUnknownModelIsZero: no invented price for a model outside the rate
// table, even with tokens to price. The DefaultLLM rate is 0/0.
func TestCostUnknownModelIsZero(t *testing.T) {
	t.Parallel()

	p := DefaultPricing()
	usage := Usage{PromptTokens: 1_000_000, CompletionTokens: 1_000_000}
	if got := p.Cost(usage, "some/future-model", nil); got != 0 {
		t.Errorf("Cost(unknown model) = %d, want 0", got)
	}
	if got := p.Cost(usage, "", nil); got != 0 {
		t.Errorf("Cost(empty model) = %d, want 0", got)
	}
}

// TestCostRounding checks deterministic math.Round on the sub-cent boundary:
// 0.25 USD per 1M prompt tokens with 250_000 tokens is 6.25 cents, rounded
// down to 6; 150_000 tokens is 3.75 cents, rounded up to 4.
func TestCostRounding(t *testing.T) {
	t.Parallel()

	p := Pricing{
		SpriteCPUUSDPerHour:   0.07,
		SpriteRAMUSDPerGBHour: 0.04375,
		LLM: map[string]LLMRate{
			knownModel: {PromptUSDPer1M: 0.25, CompletionUSDPer1M: 1.25},
		},
	}

	tests := []struct {
		name  string
		usage Usage
		want  int64
	}{
		{"6.25 cents rounds down", Usage{PromptTokens: 250_000}, 6},
		{"3.75 cents rounds up", Usage{PromptTokens: 150_000}, 4},
		{"half cent rounds up", Usage{PromptTokens: 20_000}, 1}, // 0.5 cents -> 1
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := p.Cost(tt.usage, knownModel, nil); got != tt.want {
				t.Errorf("Cost(%+v) = %d, want %d", tt.usage, got, tt.want)
			}
		})
	}
}

// TestCostNonFiniteAndNegativeForcesZero: negative or non-finite results must
// never propagate into a negative or broken cost.
func TestCostNonFiniteAndNegativeForcesZero(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		price Pricing
		usage Usage
	}{
		{"negative llm rate", Pricing{LLM: map[string]LLMRate{knownModel: {PromptUSDPer1M: -1}}, DefaultLLM: LLMRate{}},
			Usage{PromptTokens: 1_000_000}},
		{"negative sprite rate", Pricing{SpriteCPUUSDPerHour: -0.07, LLM: map[string]LLMRate{}}, Usage{SpriteCPUMs: 3_600_000}},
		{"nan rate", Pricing{LLM: map[string]LLMRate{knownModel: {PromptUSDPer1M: math.NaN()}}, DefaultLLM: LLMRate{}},
			Usage{PromptTokens: 1_000_000}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.price.Cost(tt.usage, knownModel, nil); got != 0 {
				t.Errorf("Cost() = %d, want 0", got)
			}
		})
	}
}

// TestDefaultPricingEnvOverrides checks the env overrides of the Sprite
// rates; the LLM table and unknown-model fallback stay untouched. Not
// parallel: t.Setenv forbids parallel subtests.
func TestDefaultPricingEnvOverrides(t *testing.T) {
	t.Setenv("SPRITE_CPU_USD_PER_HOUR", "0.14")
	t.Setenv("SPRITE_RAM_USD_PER_GB_HOUR", "0.08")

	p := DefaultPricing()
	if p.SpriteCPUUSDPerHour != 0.14 {
		t.Errorf("SpriteCPUUSDPerHour = %v, want 0.14", p.SpriteCPUUSDPerHour)
	}
	if p.SpriteRAMUSDPerGBHour != 0.08 {
		t.Errorf("SpriteRAMUSDPerGBHour = %v, want 0.08", p.SpriteRAMUSDPerGBHour)
	}
	// One CPU-hour at the overridden rate is 14 cents.
	if got := p.Cost(Usage{SpriteCPUMs: 3_600_000}, "", nil); got != 14 {
		t.Errorf("Cost(one cpu hour) = %d, want 14", got)
	}
	if _, ok := p.LLM[knownModel]; !ok {
		t.Error("LLM table lost after env override")
	}
}

// TestDefaultPricingEnvDefaults checks the fallback when the env variables
// are unset (defaults documented in the pricing formula, docs §4.2). Not
// parallel: t.Setenv forbids parallel subtests.
func TestDefaultPricingEnvDefaults(t *testing.T) {
	t.Setenv("SPRITE_CPU_USD_PER_HOUR", "")
	t.Setenv("SPRITE_RAM_USD_PER_GB_HOUR", "not-a-number")

	p := DefaultPricing()
	if p.SpriteCPUUSDPerHour != 0.07 {
		t.Errorf("SpriteCPUUSDPerHour = %v, want 0.07", p.SpriteCPUUSDPerHour)
	}
	if p.SpriteRAMUSDPerGBHour != 0.04375 {
		t.Errorf("SpriteRAMUSDPerGBHour = %v, want 0.04375", p.SpriteRAMUSDPerGBHour)
	}
}
