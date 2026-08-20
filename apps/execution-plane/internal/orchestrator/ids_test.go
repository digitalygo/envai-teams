package orchestrator

import (
	"strings"
	"testing"
)

func TestNewCompletionIDShape(t *testing.T) {
	t.Parallel()
	id := NewCompletionID()
	if !strings.HasPrefix(id, "cmpl_") {
		t.Fatalf("NewCompletionID() = %q, want cmpl_ prefix", id)
	}
	if !ValidCompletionID(id) {
		t.Errorf("NewCompletionID() = %q, want ValidCompletionID true", id)
	}
}

func TestNewEventIDShape(t *testing.T) {
	t.Parallel()
	id := NewEventID()
	if !strings.HasPrefix(id, "evt_") {
		t.Fatalf("NewEventID() = %q, want evt_ prefix", id)
	}
}

func TestNewInstanceIDShape(t *testing.T) {
	t.Parallel()
	id := NewInstanceID()
	if !strings.HasPrefix(id, "ag_") {
		t.Fatalf("NewInstanceID() = %q, want ag_ prefix", id)
	}
}

func TestNewTurnIDShape(t *testing.T) {
	t.Parallel()
	id := NewTurnID()
	if !strings.HasPrefix(id, "turn_") {
		t.Fatalf("NewTurnID() = %q, want turn_ prefix", id)
	}
}

func TestNewIDsUnique(t *testing.T) {
	t.Parallel()
	seen := make(map[string]bool, 3000)
	for i := 0; i < 1000; i++ {
		seen[NewCompletionID()] = true
		seen[NewEventID()] = true
		seen[NewInstanceID()] = true
	}
	if len(seen) != 3000 {
		t.Errorf("generated %d unique ids, want 3000", len(seen))
	}
}

func TestValidCompletionID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		id   string
		want bool
	}{
		{"generated shape", "cmpl_" + strings.Repeat("a", 24), true},
		{"minimal suffix", "cmpl_a", true},
		{"underscore and dash", "cmpl_a-b_c", true},
		{"uppercase", "cmpl_ABC123", true},
		{"max 64 suffix", "cmpl_" + strings.Repeat("a", 64), true},
		{"event id rejected", "evt_abc", false},
		{"wrong prefix", "xmpl_abc", false},
		{"empty suffix", "cmpl_", false},
		{"65 char suffix", "cmpl_" + strings.Repeat("a", 65), false},
		{"space", "cmpl_a b", false},
		{"dot", "cmpl_a.b", false},
		{"empty string", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ValidCompletionID(tt.id); got != tt.want {
				t.Errorf("ValidCompletionID(%q) = %v, want %v", tt.id, got, tt.want)
			}
		})
	}
}
