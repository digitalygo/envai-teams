package usage

import "testing"

func TestBillingOperationPhasePrecedencePurposeFallbackAndEmpty(t *testing.T) {
	cases := []struct {
		name  string
		scope Scope
		want  string
	}{
		{"classification with phase", Scope{OriginType: "classification", Phase: "inbox", Purpose: "phase_classification"}, "decisions"},
		{"classification without phase", Scope{OriginType: "classification", Purpose: "phase_classification"}, "decisions"},
		{"wiki phase precedence", Scope{OriginType: "wiki_operation", Phase: "inbox", Purpose: "classification"}, "inbox"},
		{"wiki purpose fallback", Scope{OriginType: "wiki_operation", Purpose: "classification"}, "classification"},
		{"turn phase precedence", Scope{OriginType: "turn", Phase: "outbox", Purpose: "category_query"}, "outbox"},
		{"turn purpose fallback", Scope{OriginType: "turn", Purpose: "category_query"}, "category_query"},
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
