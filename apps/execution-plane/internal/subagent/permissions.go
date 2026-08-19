package subagent

import (
	"sort"
	"strings"
)

// PermissionSet maps tool names to their allowed state. A tool is allowed
// only when present with value true; absent keys are denied.
type PermissionSet map[string]bool

// Intersect parent and child rules (DRC §6): a tool is allowed only when
// allowed in both sets. Mandatory denies: todowrite and task unless present
// in child; primaryTools are always denied. Inputs are never mutated.
func DeriveSubagentPermission(parent, child PermissionSet, primaryTools ...string) PermissionSet {
	derived := make(PermissionSet)
	for tool := range child {
		if child[tool] && parent[tool] {
			derived[tool] = true
		}
	}
	for _, tool := range []string{"todowrite", "task"} {
		if !child[tool] {
			delete(derived, tool)
		}
	}
	for _, tool := range primaryTools {
		delete(derived, tool)
	}
	return derived
}

// ExplorePermissionSet returns the readonly allowlist for the explore
// subagent: grep, glob, list, read, webfetch, websearch.
func ExplorePermissionSet() PermissionSet {
	return PermissionSet{
		"grep":      true,
		"glob":      true,
		"list":      true,
		"read":      true,
		"webfetch":  true,
		"websearch": true,
	}
}

func (p PermissionSet) Allowed(tool string) bool {
	return p[tool]
}

// ToolNames returns the allowed tool names in sorted order, for prompt
// summaries.
func (p PermissionSet) ToolNames() []string {
	names := make([]string, 0, len(p))
	for tool, allowed := range p {
		if allowed {
			names = append(names, tool)
		}
	}
	sort.Strings(names)
	return names
}

// Summary returns a compact comma-separated summary of the allowed tools for
// the {{permissions_summary}} placeholder, e.g. "grep, glob, list, read,
// webfetch, websearch".
func (p PermissionSet) Summary() string {
	return strings.Join(p.ToolNames(), ", ")
}
