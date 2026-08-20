package orchestrator

import (
	"strings"
	"testing"
)

func TestNewULIDShape(t *testing.T) {
	t.Parallel()
	id := newULID()
	if len(id) != 26 {
		t.Fatalf("newULID() length = %d, want 26", len(id))
	}
	for _, r := range id {
		if !strings.ContainsRune(crockfordAlphabet, r) {
			t.Fatalf("newULID() = %q contains %q outside the Crockford alphabet", id, r)
		}
	}
}

func TestNewULIDMonotonicPrefix(t *testing.T) {
	t.Parallel()
	a := newULID()
	b := newULID()
	// The first 10 chars encode the 48-bit millisecond timestamp: the prefix
	// must be non-decreasing across two calls in sequence (equal within the
	// same millisecond, strictly larger across milliseconds).
	if got := strings.Compare(b[:10], a[:10]); got < 0 {
		t.Errorf("ULID prefix not non-decreasing: %q then %q (compare %d)", a, b, got)
	}
}

func TestNewULIDUnique(t *testing.T) {
	t.Parallel()
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		id := newULID()
		if seen[id] {
			t.Fatalf("duplicate ULID %q at iteration %d", id, i)
		}
		seen[id] = true
	}
	if len(seen) != 1000 {
		t.Errorf("generated %d unique ULIDs, want 1000", len(seen))
	}
}
