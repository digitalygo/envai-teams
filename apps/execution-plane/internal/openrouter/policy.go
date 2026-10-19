package openrouter

import "slices"

const DefaultAllowFallbacks = true

const ScaleDownSummaryModel = "scaledown/summarize"

type ProviderRouting struct {
	Order          []string `json:"order,omitempty"`
	Only           []string `json:"only"`
	AllowFallbacks *bool    `json:"allow_fallbacks"`
}

var trustedProviderSlugs = [36]string{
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

func PolicyForModel(model string) ProviderRouting {
	if model == ScaleDownSummaryModel {
		allow := false
		return ProviderRouting{Only: []string{"scaledown"}, AllowFallbacks: &allow}
	}
	return Policy()
}
