package openrouter

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestCatalogPolicyOmitsOnlyWhenUnrestricted(t *testing.T) {
	policy, err := CatalogPolicy([]string{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(policy)
	if err != nil || string(encoded) != `{"allow_fallbacks":true}` {
		t.Fatalf("wire policy = %s, error = %v", encoded, err)
	}
	only := []string{"deepseek", "together/fp8"}
	policy, err = CatalogPolicy(only)
	if err != nil || !slices.Equal(policy.Only, only) {
		t.Fatalf("catalog policy = %+v, error = %v", policy, err)
	}
	policy.Only[0] = "changed"
	if only[0] != "deepseek" {
		t.Fatal("returned policy shares backing storage with the snapshot")
	}
	if _, err := CatalogPolicy([]string{"openai,deepseek"}); !errors.Is(err, ErrIncompatibleCatalogRouting) {
		t.Fatal(err)
	}
}

func TestCatalogPolicyKeepsIndependentTrustRestrictions(t *testing.T) {
	base := Policy()
	policy, err := base.WithCatalogOnly(nil)
	if err != nil || !slices.Equal(policy.Only, base.Only) {
		t.Fatalf("empty list should leave the independent trust restriction intact: %+v %v", policy, err)
	}
	policy, err = base.WithCatalogOnly([]string{"deepseek", "together/fp8", "google-vertex/global"})
	if err != nil || !slices.Equal(policy.Only, []string{"deepseek", "google-vertex/global"}) {
		t.Fatalf("policy = %+v, error = %v", policy, err)
	}
	if _, err := base.WithCatalogOnly([]string{"together"}); !errors.Is(err, ErrIncompatibleCatalogRouting) {
		t.Fatal(err)
	}
	if _, err := base.WithCatalogOnly([]string{"DEEPSEEK"}); !errors.Is(err, ErrIncompatibleCatalogRouting) {
		t.Fatal(err)
	}
	base.Only = []string{"openai/platform"}
	base.Order = []string{"openai"}
	policy, err = base.WithCatalogOnly([]string{"openai"})
	if err != nil || !slices.Equal(policy.Only, []string{"openai/platform"}) || !slices.Equal(policy.Order, policy.Only) {
		t.Fatalf("prefix policy = %+v, error = %v", policy, err)
	}
	base.Order = []string{"anthropic"}
	if _, err := base.WithCatalogOnly([]string{"openai"}); !errors.Is(err, ErrIncompatibleCatalogRouting) {
		t.Fatal(err)
	}
}
