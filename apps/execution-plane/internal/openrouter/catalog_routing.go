package openrouter

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

var ErrIncompatibleCatalogRouting = errors.New("catalog allowlist does not match trusted OpenRouter routing policy")

var providerSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(/[a-z0-9][a-z0-9-]*)*$`)

func CatalogPolicy(only []string) (ProviderRouting, error) {
	if !validProviderSlugs(only) {
		return ProviderRouting{}, ErrIncompatibleCatalogRouting
	}
	allow := DefaultAllowFallbacks
	return ProviderRouting{Only: slices.Clone(only), AllowFallbacks: &allow}, nil
}

func (policy ProviderRouting) WithCatalogOnly(only []string) (ProviderRouting, error) {
	if len(only) == 0 {
		return policy, nil
	}
	if !validProviderSlugs(only) {
		return ProviderRouting{}, ErrIncompatibleCatalogRouting
	}
	trusted := policy.Only
	if len(trusted) == 0 {
		trusted = TrustedProviders()
	}
	policy.Only = intersectProviderSlugs(only, trusted)
	if len(policy.Only) == 0 {
		return ProviderRouting{}, ErrIncompatibleCatalogRouting
	}
	if len(policy.Order) > 0 {
		policy.Order = intersectProviderSlugs(policy.Order, policy.Only)
		if len(policy.Order) == 0 {
			return ProviderRouting{}, ErrIncompatibleCatalogRouting
		}
	}
	return policy, nil
}

func validProviderSlugs(slugs []string) bool {
	for _, slug := range slugs {
		if !providerSlugPattern.MatchString(slug) {
			return false
		}
	}
	return true
}

func intersectProviderSlugs(left, right []string) []string {
	var matches []string
	for _, requested := range left {
		for _, ceiling := range right {
			var matched string
			switch {
			case providerSlugMatches(ceiling, requested):
				matched = requested
			case providerSlugMatches(requested, ceiling):
				matched = ceiling
			}
			if matched != "" && !slices.Contains(matches, matched) {
				matches = append(matches, matched)
			}
		}
	}
	return matches
}

func providerSlugMatches(prefix, candidate string) bool {
	return candidate == prefix || strings.HasPrefix(candidate, prefix+"/")
}
