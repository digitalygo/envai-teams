package orchestrator

import (
	"testing"
)

// TestHasRepeatedPattern covers the repeated-pattern detector across pattern
// lengths 1, 2 and 3, plus the insufficient-repetition and empty inputs.
func TestHasRepeatedPattern(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		h       []string
		minReps int
		want    bool
	}{
		{"length-1 repeat 3", []string{"read", "read", "read"}, 3, true},
		{"length-1 repeat 4", []string{"read", "read", "read", "read"}, 3, true},
		{"length-2 alternation 3x", []string{"wiki_ls", "list", "wiki_ls", "list", "wiki_ls", "list"}, 3, true},
		{"length-2 alternation 2x", []string{"wiki_ls", "list", "wiki_ls", "list"}, 3, false},
		{"length-3 repeat 3", []string{"a", "b", "c", "a", "b", "c", "a", "b", "c"}, 3, true},
		{"length-3 repeat 2", []string{"a", "b", "c", "a", "b", "c"}, 3, false},
		{"insufficient length-1", []string{"read", "read"}, 3, false},
		{"insufficient minReps 1", []string{"read"}, 2, false},
		{"empty", []string{}, 3, false},
		{"single element", []string{"read"}, 3, false},
		{"non-repeating", []string{"read", "list", "write", "execute", "read"}, 3, false},
		{"recent run but not tail", []string{"a", "a", "a", "b", "b"}, 3, false},
		{"minReps 1 length-2", []string{"a", "a"}, 1, true},
		{"nil", nil, 3, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasRepeatedPattern(tt.h, tt.minReps); got != tt.want {
				t.Errorf("hasRepeatedPattern(%v, %d) = %v, want %v", tt.h, tt.minReps, got, tt.want)
			}
		})
	}
}

// TestToolFingerprint covers key-order invariance and the parse-failure
// fallback of the tool fingerprint.
func TestToolFingerprint(t *testing.T) {
	t.Parallel()

	if a, b := toolFingerprint("read", `{"path":"/a","depth":1}`), toolFingerprint("read", `{"depth":1,"path":"/a"}`); a != b {
		t.Errorf("key-order fingerprints differ:\n a = %s\n b = %s", a, b)
	}
	if got := toolFingerprint("read", `{"path":"/a"}`); got != "read::{\"path\":\"/a\"}" {
		t.Errorf("toolFingerprint = %q, want canonical ordered JSON", got)
	}
	// Shuffled keys produce the same fingerprint as the canonical order.
	if a, b := toolFingerprint("write", `{"content":"x","path":"/p"}`), toolFingerprint("write", `{"path":"/p","content":"x"}`); a != b {
		t.Errorf("key-order write fingerprints differ")
	}
	// Parse failure falls back to the raw arguments string.
	raw := `{"path":`
	if a, b := toolFingerprint("read", raw), toolFingerprint("read", raw); a != b {
		t.Errorf("parse-failure fallback not deterministic")
	}
	if got := toolFingerprint("read", raw); got != "read::"+raw {
		t.Errorf("toolFingerprint parse failure = %q, want %q", got, "read::"+raw)
	}
	// Different names with identical args stay distinct.
	if a, b := toolFingerprint("read", `{}`), toolFingerprint("wiki_ls", `{}`); a == b {
		t.Error("different tool names must fingerprint differently")
	}
	// Numbers: 1 and 1.0 unify under the JSON decoder.
	if a, b := toolFingerprint("read", `{"depth":1}`), toolFingerprint("read", `{"depth":1.0}`); a != b {
		t.Errorf("numeric 1 vs 1.0 fingerprints differ:\n a = %s\n b = %s", a, b)
	}
}
