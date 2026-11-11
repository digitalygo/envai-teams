package usage

import "testing"

func TestBillingOperationPhasePrecedencePurposeFallbackAndEmpty(t *testing.T) {
	cases := []struct {
		name  string
		scope Scope
		want  string
	}{
		{"phase precedence over purpose", Scope{Phase: "inbox", Purpose: "classification"}, "inbox"},
		{"purpose fallback without phase", Scope{Purpose: "category_query"}, "category_query"},
		{"empty scope yields empty operation", Scope{}, ""},
		{"whitespace phase wins without trim", Scope{Phase: " inbox ", Purpose: "classification"}, " inbox "},
		{"whitespace only phase wins without trim", Scope{Phase: "  ", Purpose: "classification"}, "  "},
		{"whitespace purpose fallback without trim", Scope{Purpose: " classification "}, " classification "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := BillingOperation(tc.scope); got != tc.want {
				t.Fatalf("BillingOperation(%+v) = %q, want %q", tc.scope, got, tc.want)
			}
		})
	}
}
