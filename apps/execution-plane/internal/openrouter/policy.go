package openrouter

import (
	"encoding/json"
	"slices"
)

const DefaultAllowFallbacks = true

const ScaleDownSummaryModel = "scaledown/summarize"
const MistralSummaryModel = "mistralai/mistral-5-flash"

type ProviderRouting struct {
	Order             []string          `json:"order,omitempty"`
	Only              []string          `json:"only,omitempty"`
	AllowFallbacks    *bool             `json:"allow_fallbacks"`
	MaxPrice          *ProviderMaxPrice `json:"max_price,omitempty"`
	RequireParameters *bool             `json:"require_parameters,omitempty"`
	ZDR               *bool             `json:"zdr,omitempty"`
}

type ProviderMaxPrice struct {
	Prompt     json.Number `json:"prompt,omitempty"`
	Completion json.Number `json:"completion,omitempty"`
	Request    json.Number `json:"request,omitempty"`
	Image      json.Number `json:"image,omitempty"`
}

var trustedProviderSlugs = [37]string{
	"aion-labs",
	"alibaba",
	"anthropic",
	"arcee-ai",
	"azure",
	"claude-on-aws",
	"cohere",
	"deepseek",
	"google-ai-studio",
	"google-vertex",
	"inception",
	"inference-net",
	"liquid",
	"meta",
	"minimax",
	"mistral",
	"moonshotai",
	"morph",
	"nex-agi",
	"nvidia",
	"openai",
	"perceptron",
	"perplexity",
	"poolside",
	"reka",
	"relace",
	"sakana",
	"scaledown",
	"seed",
	"stepfun",
	"tencent",
	"thinkingmachines",
	"unbiased",
	"upstage",
	"xai",
	"xiaomi",
	"z-ai",
}

func TrustedProviders() []string {
	return slices.Clone(trustedProviderSlugs[:])
}

func Policy() ProviderRouting {
	allow := DefaultAllowFallbacks
	return ProviderRouting{
		Only:           TrustedProviders(),
		AllowFallbacks: &allow,
	}
}

func SummaryPolicy() ProviderRouting {
	allow := false
	return ProviderRouting{Only: []string{"scaledown"}, AllowFallbacks: &allow}
}

// MistralSummaryPolicy is the only approved fallback for raw Wiki source text.
// A unavailable ZDR endpoint fails closed rather than routing to a contributor.
func MistralSummaryPolicy() ProviderRouting {
	no, yes := false, true
	return ProviderRouting{Only: []string{"mistral/zdr"}, AllowFallbacks: &no, RequireParameters: &yes, ZDR: &yes}
}
