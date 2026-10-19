package openrouter

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"
)

var canonicalTrustedProviders = []string{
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

var excludedUntrustedProviderSlugs = []string{
	"amazon-bedrock",
	"bedrock",
	"baidu",
	"fireworks",
	"deepinfra",
	"together",
	"chutes",
	"groq",
	"cerebras",
	"sambanova",
}

func TestTrustedProvidersPinsExactCanonicalList(t *testing.T) {
	got := TrustedProviders()
	if len(got) != 36 {
		t.Fatalf("TrustedProviders() has %d slugs, want exactly 36", len(got))
	}
	if !slices.Equal(got, canonicalTrustedProviders) {
		t.Fatalf("TrustedProviders() = %v, want %v", got, canonicalTrustedProviders)
	}
}

func TestTrustedProvidersCanonicalSlugsSortedUnique(t *testing.T) {
	slugs := TrustedProviders()
	slug := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	seen := make(map[string]bool, len(slugs))
	for i, s := range slugs {
		if s == "" {
			t.Errorf("slug %d is empty", i)
		}
		if !slug.MatchString(s) {
			t.Errorf("slug %q is not a canonical lowercase provider slug", s)
		}
		if seen[s] {
			t.Errorf("duplicate slug %q", s)
		}
		seen[s] = true
		if i > 0 && slugs[i-1] >= s {
			t.Errorf("slugs not strictly sorted at %d: %q >= %q", i, slugs[i-1], s)
		}
	}
}

func TestTrustedProvidersExcludeUntrustedHosts(t *testing.T) {
	slugs := TrustedProviders()
	for _, excluded := range excludedUntrustedProviderSlugs {
		if slices.Contains(slugs, excluded) {
			t.Errorf("untrusted provider %q is in the allowlist", excluded)
		}
	}
}

func TestTrustedProvidersAllocateFreshSlices(t *testing.T) {
	first := TrustedProviders()
	first[0] = "mutated"
	second := TrustedProviders()
	if !slices.Equal(second, canonicalTrustedProviders) {
		t.Fatalf("TrustedProviders() leaked a mutation into a later call: %v", second)
	}
}

func TestPolicyIsExplicitRestrictedAndFresh(t *testing.T) {
	p := Policy()
	if p.AllowFallbacks == nil || !*p.AllowFallbacks {
		t.Fatalf("Policy() allow_fallbacks = %v, want explicit true", p.AllowFallbacks)
	}
	if !slices.Equal(p.Only, canonicalTrustedProviders) {
		t.Fatalf("Policy() only = %v, want the canonical list", p.Only)
	}
	p.Only[0] = "mutated"
	*p.AllowFallbacks = false

	next := Policy()
	if !slices.Equal(next.Only, canonicalTrustedProviders) {
		t.Fatalf("Policy() shared its Only slice across calls: %v", next.Only)
	}
	if next.AllowFallbacks == nil || !*next.AllowFallbacks {
		t.Fatalf("Policy() shared its allow_fallbacks pointer across calls: %v", next.AllowFallbacks)
	}
}

func TestPolicyWireJSONIsExplicit(t *testing.T) {
	raw, err := json.Marshal(Policy())
	if err != nil {
		t.Fatalf("marshal policy: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal policy: %v", err)
	}
	if len(body) != 2 {
		t.Fatalf("policy JSON keys = %v, want exactly only and allow_fallbacks", body)
	}
	only, ok := body["only"].([]any)
	if !ok || len(only) != 36 {
		t.Fatalf("policy JSON only = %v, want a 36-element array", body["only"])
	}
	if body["allow_fallbacks"] != true {
		t.Fatalf("policy JSON allow_fallbacks = %v, want true", body["allow_fallbacks"])
	}
	if _, ok := body["order"]; ok {
		t.Fatalf("policy JSON must not pin an order: %v", body)
	}
}

func TestPolicyForModelScopesScaleDownSummaryWithoutChangingOrdinaryPolicy(t *testing.T) {
	summary := PolicyForModel(ScaleDownSummaryModel)
	if !slices.Equal(summary.Only, []string{"scaledown"}) {
		t.Fatalf("summary only = %v", summary.Only)
	}
	if summary.AllowFallbacks == nil || *summary.AllowFallbacks {
		t.Fatalf("summary allow_fallbacks = %v, want explicit false", summary.AllowFallbacks)
	}
	summary.Only[0] = "mutated"
	if !slices.Equal(PolicyForModel(ScaleDownSummaryModel).Only, []string{"scaledown"}) {
		t.Fatal("summary policy shared its only slice")
	}
	ordinary := PolicyForModel("openai/gpt-6-luna-decisions")
	if !slices.Equal(ordinary.Only, canonicalTrustedProviders) || ordinary.AllowFallbacks == nil || !*ordinary.AllowFallbacks {
		t.Fatalf("ordinary policy = %+v", ordinary)
	}
}
