package pii

import (
	"context"
	"errors"
	"testing"
)

func TestValidatePlaceholderReferences(t *testing.T) {
	t.Parallel()
	dictionary := map[string]string{"[EMAIL_1]": "alice@example.test"}
	for _, test := range []struct {
		name       string
		text       string
		dictionary map[string]string
		wantError  error
	}{
		{name: "plain text", text: "no placeholders", dictionary: dictionary},
		{name: "known token", text: "contact [EMAIL_1]", dictionary: dictionary},
		{name: "unknown token", text: "contact [EMAIL_2]", dictionary: dictionary, wantError: ErrPlaceholder},
		{name: "unknown category", text: "contact [UNKNOWN_1]", dictionary: dictionary, wantError: ErrPlaceholder},
		{name: "invalid utf8", text: string([]byte{0xff}), dictionary: dictionary, wantError: ErrInvalidText},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if err := ValidatePlaceholderReferences(test.text, test.dictionary); !errors.Is(err, test.wantError) {
				t.Fatalf("validation error = %v, want %v", err, test.wantError)
			}
		})
	}
}

func TestTurnResolveLocalRequiresKnownPlaceholder(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	service, err := NewService(emailAnalyzer(t), store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = turn.Text(context.Background(), "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	resolved, err := turn.ResolveLocal("/wiki/[EMAIL_1]/report.md")
	if err != nil || resolved != "/wiki/alice@example.test/report.md" {
		t.Fatalf("resolved=%q error=%v", resolved, err)
	}
	if _, err = turn.ResolveLocal("/wiki/[EMAIL_2]/report.md"); !errors.Is(err, ErrPlaceholder) {
		t.Fatalf("unknown reference error = %v, want ErrPlaceholder", err)
	}
}
