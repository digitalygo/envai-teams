package clienttools

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestResolve(t *testing.T) {
	t.Parallel()

	registered := []Definition{
		{Name: "send_email", Description: "Send an email", Parameters: json.RawMessage(`{"type":"object"}`), Timeout: 120 * time.Second},
		{Name: "lookup_order", Description: "Look up an order", Timeout: 30 * time.Second},
		{Name: "calc", Description: "Local calculation", Timeout: 10 * time.Second},
	}

	tests := []struct {
		name       string
		authorized []AuthorizedTool
		wantNames  []string
		wantWarn   []Warning
	}{
		{
			name:       "intersection keeps authorized order",
			authorized: []AuthorizedTool{{Name: "calc"}, {Name: "send_email"}},
			wantNames:  []string{"calc", "send_email"},
		},
		{
			name:       "authorized order not registered order",
			authorized: []AuthorizedTool{{Name: "lookup_order"}, {Name: "send_email"}},
			wantNames:  []string{"lookup_order", "send_email"},
		},
		{
			name:       "dedup by name",
			authorized: []AuthorizedTool{{Name: "send_email"}, {Name: "send_email"}, {Name: "calc"}},
			wantNames:  []string{"send_email", "calc"},
		},
		{
			name:       "not registered dropped with warning",
			authorized: []AuthorizedTool{{Name: "send_email"}, {Name: "ghost_tool"}},
			wantNames:  []string{"send_email"},
			wantWarn:   []Warning{{Name: "ghost_tool", Reason: ReasonNotRegistered}},
		},
		{
			name:       "empty name skipped without warning",
			authorized: []AuthorizedTool{{Name: ""}, {Name: "calc"}},
			wantNames:  []string{"calc"},
		},
		{
			name:      "empty authorized",
			wantNames: []string{},
		},
		{
			name:       "no registration for any authorized",
			authorized: []AuthorizedTool{{Name: "a"}, {Name: "b"}},
			wantNames:  []string{},
			wantWarn:   []Warning{{Name: "a", Reason: ReasonNotRegistered}, {Name: "b", Reason: ReasonNotRegistered}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, warnings := Resolve(tt.authorized, registered)

			names := make([]string, 0, len(got))
			for _, def := range got {
				names = append(names, def.Name)
			}
			if !reflect.DeepEqual(names, tt.wantNames) {
				t.Errorf("Resolve() names = %v, want %v", names, tt.wantNames)
			}
			if len(warnings) == 0 && len(tt.wantWarn) == 0 {
				return
			}
			if !reflect.DeepEqual(warnings, tt.wantWarn) {
				t.Errorf("Resolve() warnings = %v, want %v", warnings, tt.wantWarn)
			}
		})
	}
}

// TestResolveRegistryMetadataWins pins the "Extras never override" contract:
// the resolved Definition is the registry metadata, not something derived
// from the authorized input (which carries only a name).
func TestResolveRegistryMetadataWins(t *testing.T) {
	t.Parallel()

	registered := []Definition{
		{Name: "send_email", Description: "Registry description", Parameters: json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"}}}`), Timeout: 200 * time.Second},
	}
	got, warnings := Resolve([]AuthorizedTool{{Name: "send_email"}}, registered)

	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none", warnings)
	}
	if len(got) != 1 {
		t.Fatalf("Resolve() = %d tools, want 1", len(got))
	}
	want := registered[0]
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("Resolve() = %+v, want registry metadata %+v", got[0], want)
	}
}

// TestResolveRegisteredWithoutAuthorization ensures tools registered on the
// workspace but absent from the agent's tools list stay invisible.
func TestResolveRegisteredWithoutAuthorization(t *testing.T) {
	t.Parallel()

	registered := []Definition{
		{Name: "send_email"},
		{Name: "lookup_order"},
	}
	got, warnings := Resolve([]AuthorizedTool{{Name: "lookup_order"}}, registered)

	if len(got) != 1 || got[0].Name != "lookup_order" {
		t.Errorf("Resolve() = %+v, want only lookup_order", got)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %v, want none", warnings)
	}
}

// TestResolveEmptyRegistered covers an empty registry: every authorized name
// is a not_registered warning.
func TestResolveEmptyRegistered(t *testing.T) {
	t.Parallel()

	got, warnings := Resolve([]AuthorizedTool{{Name: "send_email"}}, nil)
	if len(got) != 0 {
		t.Errorf("Resolve() = %+v, want empty", got)
	}
	want := []Warning{{Name: "send_email", Reason: ReasonNotRegistered}}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings = %v, want %v", warnings, want)
	}
}

// TestTimeoutFromSeconds pins the timeout mapping contract, including the
// defensive fallback for values outside the 1-600 CHECK.
func TestTimeoutFromSeconds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		secs int
		want time.Duration
	}{
		{120, 120 * time.Second},
		{1, time.Second},
		{600, 600 * time.Second},
		{0, DefaultTimeout},
		{-5, DefaultTimeout},
		{601, DefaultTimeout},
	}
	for _, tt := range tests {
		if got := TimeoutFromSeconds(tt.secs); got != tt.want {
			t.Errorf("TimeoutFromSeconds(%d) = %v, want %v", tt.secs, got, tt.want)
		}
	}
}
