package completions

import (
	"math"
	"testing"
)

func TestCostLLMPassthrough(t *testing.T) {
	t.Parallel()

	p := DefaultPricing()

	tests := []struct {
		name  string
		usage Usage
		want  float64
	}{
		{"zero usage", Usage{}, 0},
		{"llm cost passthrough", Usage{CostUSD: 0.000023}, 0.000023},
		{"llm cost added to sprite", Usage{CostUSD: 0.000023, SpriteCPUMs: 3_600_000}, 0.000023 + 0.07},
		{"llm cost added to ram", Usage{CostUSD: 0.000023, SpriteRAMGBMs: 3_600_000}, 0.000023 + 0.04375},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := p.Cost(tt.usage); math.Abs(got-tt.want) > 1e-9 {
				t.Errorf("Cost(%+v) = %.10f, want %.10f", tt.usage, got, tt.want)
			}
		})
	}
}

func TestCostNoRoundToCents(t *testing.T) {
	t.Parallel()

	p := DefaultPricing()
	got := p.Cost(Usage{CostUSD: 0.000023})
	if got != 0.000023 {
		t.Errorf("Cost() = %.10f, want exactly 0.000023 (no rounding to cents)", got)
	}
}

func TestCostSprite(t *testing.T) {
	t.Parallel()

	p := DefaultPricing()

	if got := p.Cost(Usage{SpriteCPUMs: 3_600_000}); math.Abs(got-0.07) > 1e-9 {
		t.Errorf("Cost(one cpu hour) = %.10f, want 0.07", got)
	}
	if got := p.Cost(Usage{SpriteRAMGBMs: 3_600_000}); math.Abs(got-0.04375) > 1e-9 {
		t.Errorf("Cost(one ram gb hour) = %.10f, want 0.04375", got)
	}
	if got := p.Cost(Usage{SpriteCPUMs: 3_600_000, SpriteRAMGBMs: 3_600_000}); math.Abs(got-(0.07+0.04375)) > 1e-9 {
		t.Errorf("Cost(cpu+ram hour) = %.10f, want %v", got, 0.07+0.04375)
	}
}

func TestCostNonFiniteAndNegativeForcesZero(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		price Pricing
		usage Usage
	}{
		{"negative llm cost", DefaultPricing(), Usage{CostUSD: -1}},
		{"nan llm cost", DefaultPricing(), Usage{CostUSD: math.NaN()}},
		{"inf llm cost", DefaultPricing(), Usage{CostUSD: math.Inf(1)}},
		{"nan llm cost overrides sprite", DefaultPricing(), Usage{CostUSD: math.NaN(), SpriteCPUMs: 3_600_000}},
		{"negative cpu rate", Pricing{SpriteCPUUSDPerHour: -0.07}, Usage{SpriteCPUMs: 3_600_000}},
		{"nan cpu rate", Pricing{SpriteCPUUSDPerHour: math.NaN()}, Usage{SpriteCPUMs: 3_600_000}},
		{"negative ram rate", Pricing{SpriteRAMUSDPerGBHour: -0.04375}, Usage{SpriteRAMGBMs: 3_600_000}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.price.Cost(tt.usage); got != 0 {
				t.Errorf("Cost(%+v) = %v, want 0", tt.usage, got)
			}
		})
	}
}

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
	if got := p.Cost(Usage{SpriteCPUMs: 3_600_000}); math.Abs(got-0.14) > 1e-9 {
		t.Errorf("Cost(one cpu hour) = %v, want 0.14", got)
	}
}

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
