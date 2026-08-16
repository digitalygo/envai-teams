package subagent

import (
	"reflect"
	"sort"
	"testing"
)

func TestDeriveSubagentPermission(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		parent  PermissionSet
		child   PermissionSet
		primary []string
		want    PermissionSet
	}{
		{
			name:   "intersection, absent is denied",
			parent: PermissionSet{"read": true, "grep": true},
			child:  PermissionSet{"read": true, "glob": true},
			want:   PermissionSet{"read": true},
		},
		{
			name:   "child tool not in parent is denied",
			parent: PermissionSet{"read": true},
			child:  PermissionSet{"read": true, "list": true},
			want:   PermissionSet{"read": true},
		},
		{
			name:   "parent tool not in child is denied",
			parent: PermissionSet{"read": true, "grep": true},
			child:  PermissionSet{"read": true},
			want:   PermissionSet{"read": true},
		},
		{
			name:   "todowrite denied when child lacks it despite parent allow",
			parent: PermissionSet{"read": true, "todowrite": true},
			child:  PermissionSet{"read": true},
			want:   PermissionSet{"read": true},
		},
		{
			name:   "todowrite allowed when child contains it and parent allows",
			parent: PermissionSet{"read": true, "todowrite": true},
			child:  PermissionSet{"read": true, "todowrite": true},
			want:   PermissionSet{"read": true, "todowrite": true},
		},
		{
			name:   "task denied when child lacks it despite parent allow",
			parent: PermissionSet{"read": true, "task": true},
			child:  PermissionSet{"read": true},
			want:   PermissionSet{"read": true},
		},
		{
			name:   "task allowed when child contains it and parent allows",
			parent: PermissionSet{"read": true, "task": true},
			child:  PermissionSet{"read": true, "task": true},
			want:   PermissionSet{"read": true, "task": true},
		},
		{
			name:    "primary tools denied even when both sets allow",
			parent:  PermissionSet{"read": true, "write": true},
			child:   PermissionSet{"read": true, "write": true},
			primary: []string{"write"},
			want:    PermissionSet{"read": true},
		},
		{
			name:    "primary tools denied when only child allows",
			parent:  PermissionSet{"read": true},
			child:   PermissionSet{"read": true, "write": true},
			primary: []string{"write"},
			want:    PermissionSet{"read": true},
		},
		{
			name:   "empty child yields empty set",
			parent: PermissionSet{"read": true},
			child:  PermissionSet{},
			want:   PermissionSet{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := DeriveSubagentPermission(tt.parent, tt.child, tt.primary...)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("DeriveSubagentPermission() = %v, want %v", got, tt.want)
			}
			if _, ok := got["todowrite"]; ok {
				if !tt.child["todowrite"] || !tt.parent["todowrite"] {
					t.Errorf("DeriveSubagentPermission() allowed todowrite outside intersection")
				}
			}
		})
	}
}

func TestDeriveSubagentPermissionDoesNotMutateInputs(t *testing.T) {
	t.Parallel()

	parent := PermissionSet{"read": true, "todowrite": true}
	child := PermissionSet{"read": true, "todowrite": true}
	wantParent := PermissionSet{"read": true, "todowrite": true}
	wantChild := PermissionSet{"read": true, "todowrite": true}

	DeriveSubagentPermission(parent, child, "read")

	if !reflect.DeepEqual(parent, wantParent) {
		t.Errorf("parent mutated: got %v, want %v", parent, wantParent)
	}
	if !reflect.DeepEqual(child, wantChild) {
		t.Errorf("child mutated: got %v, want %v", child, wantChild)
	}
}

func TestExplorePermissionSet(t *testing.T) {
	t.Parallel()

	got := ExplorePermissionSet()
	want := PermissionSet{
		"grep":      true,
		"glob":      true,
		"list":      true,
		"read":      true,
		"webfetch":  true,
		"websearch": true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ExplorePermissionSet() = %v, want %v", got, want)
	}
	for tool, allowed := range got {
		if !allowed {
			t.Errorf("ExplorePermissionSet()[%q] = false, want true", tool)
		}
	}
	if got.Allowed("write") {
		t.Error("ExplorePermissionSet().Allowed(write) = true, want false")
	}
}

func TestPermissionSetAllowed(t *testing.T) {
	t.Parallel()

	p := PermissionSet{"read": true, "write": false}

	tests := []struct {
		tool string
		want bool
	}{
		{"read", true},
		{"write", false},
		{"absent", false},
	}

	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			t.Parallel()
			if got := p.Allowed(tt.tool); got != tt.want {
				t.Errorf("Allowed(%q) = %v, want %v", tt.tool, got, tt.want)
			}
		})
	}
}

func TestPermissionSetToolNamesSorted(t *testing.T) {
	t.Parallel()

	p := PermissionSet{"read": true, "grep": true, "webfetch": true, "denied": false}
	got := p.ToolNames()
	if !sort.StringsAreSorted(got) {
		t.Errorf("ToolNames() = %v, not sorted", got)
	}
	want := []string{"grep", "read", "webfetch"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ToolNames() = %v, want %v", got, want)
	}
}

func TestPermissionSetSummary(t *testing.T) {
	t.Parallel()

	p := PermissionSet{"webfetch": true, "grep": true, "list": true, "read": true, "glob": true, "websearch": true}
	want := "glob, grep, list, read, webfetch, websearch"
	if got := p.Summary(); got != want {
		t.Errorf("Summary() = %q, want %q", got, want)
	}

	if got := (PermissionSet{}).Summary(); got != "" {
		t.Errorf("empty Summary() = %q, want empty", got)
	}
}
