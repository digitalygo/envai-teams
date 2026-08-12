// metadata parsing for OpenRouter model pricing. Prices are read live from the
// provider `/models` metadata as USD per token and used to estimate a call's
// cost ONLY when the completion response does not report it. Prices are never
// hardcoded in this package.
package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
)

// ModelPrice holds per-token pricing parsed from OpenRouter metadata. Values are
// USD per token; RequestUSD is a fixed per-request fee (often 0). A zero-valued
// field means that the component lacks pricing/reporting.
type ModelPrice struct {
	PromptUSD     float64
	CompletionUSD float64
	RequestUSD    float64
}

// ModelInfo is a parsed OpenRouter model metadata entry with its pricing.
type ModelInfo struct {
	ID    string
	Price ModelPrice
}

// wireModels mirrors the OpenRouter `/api/v1/models` response envelope.
type wireModels struct {
	Data []wireModel `json:"data"`
}

type wireModel struct {
	ID      string `json:"id"`
	Pricing struct {
		Prompt     string `json:"prompt"`
		Completion string `json:"completion"`
		Request    string `json:"request"`
		// OpenRouter metadata may expose input/output aliases; the parser supports
		// both, preferring prompt/completion when present.
		Input  string `json:"input"`
		Output string `json:"output"`
	} `json:"pricing"`
}

// ParseModelsMetadata parses an OpenRouter `/api/v1/models` response body into
// model pricing info. It is pure parsing: no network, no keys, no hardcoded
// prices. Malformed bodies return an error.
func ParseModelsMetadata(body []byte) ([]ModelInfo, error) {
	if len(body) == 0 {
		return nil, errors.New("provider: empty models metadata body")
	}
	var w wireModels
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, fmt.Errorf("provider: parse models metadata: %w", err)
	}
	out := make([]ModelInfo, 0, len(w.Data))
	for _, m := range w.Data {
		out = append(out, ModelInfo{
			ID: m.ID,
			Price: ModelPrice{
				PromptUSD:     parsePrice(m.Pricing.Prompt, m.Pricing.Input),
				CompletionUSD: parsePrice(m.Pricing.Completion, m.Pricing.Output),
				RequestUSD:    parsePrice(m.Pricing.Request, ""),
			},
		})
	}
	return out, nil
}

// parsePrice converts an OpenRouter pricing string (USD per token) to float64,
// trying the primary then the alias. Empty or unparseable values resolve to 0.
func parsePrice(primary, alias string) float64 {
	for _, s := range []string{primary, alias} {
		if s == "" {
			continue
		}
		f, err := strconv.ParseFloat(s, 64)
		if err == nil && f >= 0 && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f
		}
	}
	return 0
}

// EstimateCostFromPrice estimates cost in USD from token usage and per-token
// prices. Estimates are always flagged Estimated by ResolveCost, never Actual.
func (u Usage) EstimateCostFromPrice(p ModelPrice) float64 {
	return float64(u.PromptTokens)*p.PromptUSD +
		float64(u.CompletionTokens)*p.CompletionUSD +
		p.RequestUSD
}

// Cost is the resolved monetary value of a provider call: the dollar amount, its
// CostSource, and whether the provider actually reported it. CostReported is
// deliberately distinct from Source so a provider number is never conflated with
// a local estimate.
type Cost struct {
	USD          float64
	Source       CostSource
	CostReported bool
}

// ResolveCost determines the effective cost for a usage given per-token prices.
// A provider-reported usage.cost wins and is flagged reported — even when its
// value is zero (CostReported), so a reported cost of 0 is never unknown or
// estimated. Otherwise cost is estimated from the parsed metadata prices; with
// neither it is unknown.
func ResolveCost(u Usage, prices ModelPrice) Cost {
	if u.CostReported || u.CostUSD > 0 {
		return Cost{USD: u.CostUSD, Source: CostSourceActual, CostReported: true}
	}
	if prices.PromptUSD > 0 || prices.CompletionUSD > 0 || prices.RequestUSD > 0 {
		return Cost{USD: u.EstimateCostFromPrice(prices), Source: CostSourceEstimated, CostReported: false}
	}
	return Cost{Source: CostSourceUnknown, CostReported: false}
}
