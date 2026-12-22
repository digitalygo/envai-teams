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
		{"llm cost added to sprite", Usage{CostUSD: 0.000023, SpriteCPUMs: 3_600_000}, 0.000023 + 0.0385},
		{"llm cost added to ram", Usage{CostUSD: 0.000023, SpriteRAMGBMs: 3_600_000}, 0.000023 + 0.021875},
		{"no default markup on tools", Usage{ToolCalls: 3}, 0},
		{"llm cost with unpriced tools", Usage{CostUSD: 0.000023, ToolCalls: 2}, 0.000023},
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

func TestCostToolCall(t *testing.T) {
	t.Parallel()

	p := Pricing{ToolCallUSD: 0.001}
	if got := p.Cost(Usage{ToolCalls: 100}); math.Abs(got-0.1) > 1e-9 {
		t.Errorf("Cost(100 tool calls) = %.10f, want 0.1", got)
	}
}

func TestCostSprite(t *testing.T) {
	t.Parallel()

	p := DefaultPricing()

	if got := p.Cost(Usage{SpriteCPUMs: 3_600_000}); math.Abs(got-0.0385) > 1e-9 {
		t.Errorf("Cost(one cpu hour) = %.10f, want 0.0385", got)
	}
	if got := p.Cost(Usage{SpriteRAMGBMs: 3_600_000}); math.Abs(got-0.021875) > 1e-9 {
		t.Errorf("Cost(one ram gb hour) = %.10f, want 0.021875", got)
	}
	if got := p.Cost(Usage{SpriteCPUMs: 3_600_000, SpriteRAMGBMs: 3_600_000}); math.Abs(got-(0.0385+0.021875)) > 1e-9 {
		t.Errorf("Cost(cpu+ram hour) = %.10f, want %v", got, 0.0385+0.021875)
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
		{"negative cpu rate", Pricing{SpriteCPUUSDPerHour: -0.0385}, Usage{SpriteCPUMs: 3_600_000}},
		{"nan cpu rate", Pricing{SpriteCPUUSDPerHour: math.NaN()}, Usage{SpriteCPUMs: 3_600_000}},
		{"negative ram rate", Pricing{SpriteRAMUSDPerGBHour: -0.021875}, Usage{SpriteRAMGBMs: 3_600_000}},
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
	t.Setenv("TOOL_CALL_USD", "0.01")

	p := DefaultPricing()
	if p.SpriteCPUUSDPerHour != 0.14 {
		t.Errorf("SpriteCPUUSDPerHour = %v, want 0.14", p.SpriteCPUUSDPerHour)
	}
	if p.SpriteRAMUSDPerGBHour != 0.08 {
		t.Errorf("SpriteRAMUSDPerGBHour = %v, want 0.08", p.SpriteRAMUSDPerGBHour)
	}
	if p.ToolCallUSD != 0.01 {
		t.Errorf("ToolCallUSD = %v, want 0.01", p.ToolCallUSD)
	}
	if got := p.Cost(Usage{SpriteCPUMs: 3_600_000}); math.Abs(got-0.14) > 1e-9 {
		t.Errorf("Cost(one cpu hour) = %v, want 0.14", got)
	}
	if got := p.Cost(Usage{ToolCalls: 5}); math.Abs(got-0.05) > 1e-9 {
		t.Errorf("Cost(5 tool calls) = %v, want 0.05", got)
	}
}

func TestDefaultPricingEnvDefaults(t *testing.T) {
	t.Setenv("SPRITE_CPU_USD_PER_HOUR", "")
	t.Setenv("SPRITE_RAM_USD_PER_GB_HOUR", "not-a-number")
	t.Setenv("TOOL_CALL_USD", "")

	p := DefaultPricing()
	if p.SpriteCPUUSDPerHour != 0.0385 {
		t.Errorf("SpriteCPUUSDPerHour = %v, want 0.0385", p.SpriteCPUUSDPerHour)
	}
	if p.SpriteRAMUSDPerGBHour != 0.021875 {
		t.Errorf("SpriteRAMUSDPerGBHour = %v, want 0.021875", p.SpriteRAMUSDPerGBHour)
	}
	if p.Cost(Usage{ToolCalls: 10}) != 0 {
		t.Fatal("tool calls must not contribute to cost by default")
	}
	if p.ToolCallUSD != 0 {
		t.Errorf("ToolCallUSD = %v, want default 0", p.ToolCallUSD)
	}
}
