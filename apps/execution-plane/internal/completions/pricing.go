package completions

import (
	"math"
	"os"
	"strconv"
)

// Pricing holds the Sprite runtime rates and the flat per-tool-call cost
// used by Cost. Sprite CPU/RAM rates are hourly prices (USD per CPU-hour and
// per GB-hour); ToolCallUSD is a flat USD charge per tool invocation.
type Pricing struct {
	SpriteCPUUSDPerHour   float64
	SpriteRAMUSDPerGBHour float64
	ToolCallUSD           float64
}

// DefaultPricing returns the production Sprite rates from the
// SPRITE_CPU_USD_PER_HOUR and SPRITE_RAM_USD_PER_GB_HOUR environment
// variables (falling back to the public Fly.io rates 0.07 and 0.04375), plus
// the flat per-tool-call cost from TOOL_CALL_USD (falling back to 0.001).
func DefaultPricing() Pricing {
	return Pricing{
		SpriteCPUUSDPerHour:   envFloat("SPRITE_CPU_USD_PER_HOUR", 0.07),
		SpriteRAMUSDPerGBHour: envFloat("SPRITE_RAM_USD_PER_GB_HOUR", 0.04375),
		ToolCallUSD:           envFloat("TOOL_CALL_USD", 0.001),
	}
}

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

// Cost returns the completion cost in USD: the LLM cost reported by the
// provider (OpenRouter usage.cost) plus the Sprite runtime priced at the
// Fly.io rates plus the flat per-tool-call cost. The result is forced to 0
// when negative or non-finite.
func (p Pricing) Cost(usage Usage) float64 {
	usd := usage.CostUSD +
		float64(usage.SpriteCPUMs)*(p.SpriteCPUUSDPerHour/3_600_000) +
		float64(usage.SpriteRAMGBMs)*(p.SpriteRAMUSDPerGBHour/3_600_000) +
		float64(usage.ToolCalls)*p.ToolCallUSD
	if math.IsNaN(usd) || math.IsInf(usd, 0) || usd < 0 {
		return 0
	}
	return usd
}
