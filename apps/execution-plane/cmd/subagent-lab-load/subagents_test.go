package main

// Offline unit tests for the N-subagent generalization of the load driver (the
// -subagents flag, its budget-floor math, the model allowlist, the prompt
// contract and the file/marker helpers). These exercise only pure code paths and
// make no live provider calls.

import (
	"fmt"
	"strings"
	"testing"
)

// TestBuildPromptForegroundSubagents pins the N-subagent foreground prompt
// contract: it must spell out every child's exact compact delegation line, plus
// the single parent done marker and the single-delegation recovery rule, with
// all markers unique per (k,i).
func TestBuildPromptForegroundSubagents(t *testing.T) {
	const k = 3
	const n = 4
	p := buildPrompt(k, n, false)

	for i := 0; i < n; i++ {
		// The prompt must prescribe the exact compact delegation arguments for
		// every child i in 0..N-1, in the canonical one-line form.
		desired := fmt.Sprintf("Child %d: delegate_task(description=\"child %d\", prompt=\"Use create_file to create %s with content %s, then reply exactly %s.\", subagent_type=\"general\", background=false).",
			i, i, filePath(k, i), fileContent(k, i), childMarker(k, i))
		if !strings.Contains(p, desired) {
			t.Errorf("foreground prompt (k=%d) missing prescribed child line %d: %q", k, i, desired)
		}
	}
	if !strings.Contains(p, doneMarkerFor(k, false)) {
		t.Errorf("foreground prompt (k=%d) missing parent done marker %q", k, doneMarkerFor(k, false))
	}
	// The recovery rule must be present and must not count as an extra delegation.
	if !strings.Contains(p, "re-issue exactly that one delegation once") {
		t.Error("foreground prompt missing the single-delegation recovery rule")
	}

	// Every marker/path must be unique across (k,i): no two children may share a
	// path, file content or done marker, and a N=1 session must not collide with
	// a differently-indexed session.
	seen := map[string]int{}
	for _, kk := range []int{k, k + 1} {
		for i := 0; i < n; i++ {
			for _, s := range []string{filePath(kk, i), fileContent(kk, i), childMarker(kk, i)} {
				if prev, ok := seen[s]; ok {
					t.Errorf("marker/path collision for %q between (k=%d,i=%d) and index %d", s, kk, i, prev)
				}
				seen[s] = i*10 + kk
			}
		}
	}
	// Distinct done markers across sessions and modes.
	if doneMarkerFor(k, false) == doneMarkerFor(k, true) {
		t.Error("foreground and background done markers must differ for the same session")
	}
}

// TestBuildPromptBackgroundSingleDelegation pins that the background prompt stays
// single-delegation (child index 0) regardless of -subagents, so background-ratio
// runs keep their stable shape.
func TestBuildPromptBackgroundSingleDelegation(t *testing.T) {
	const k = 5
	for _, n := range []int{1, 4} {
		p := buildPrompt(k, n, true)
		if !strings.Contains(p, filePath(k, 0)) || !strings.Contains(p, fileContent(k, 0)) || !strings.Contains(p, childMarker(k, 0)) {
			t.Errorf("background prompt (n=%d) must reference child index 0 exactly", n)
		}
		if strings.Contains(p, doneMarkerFor(k, false)) {
			t.Errorf("background prompt (n=%d) must not contain the foreground done marker", n)
		}
		if !strings.Contains(p, "BACKGROUND_STARTED") {
			t.Errorf("background prompt (n=%d) missing BACKGROUND_STARTED", n)
		}
	}
}

// TestMinProviderCallsMath pins the budget floor: N=1 foreground needs 4 calls,
// N=4 foreground needs 10 calls per session, each plus the 1 metadata allowance,
// and the background floor stays 3 for any N.
func TestMinProviderCallsMath(t *testing.T) {
	if got := minForegroundProviderCalls(1); got != 4 {
		t.Errorf("minForegroundProviderCalls(1) = %d, want 4", got)
	}
	if got := minForegroundProviderCalls(4); got != 10 {
		t.Errorf("minForegroundProviderCalls(4) = %d, want 10", got)
	}
	if got := minForegroundProviderCalls(0); got != 2 {
		t.Errorf("minForegroundProviderCalls(0) = %d, want 2", got)
	}
	if got := minProviderCalls(4, false); got != 10 {
		t.Errorf("minProviderCalls(4,false) = %d, want 10", got)
	}
	if got := minProviderCalls(1, false); got != 4 {
		t.Errorf("minProviderCalls(1,false) = %d, want 4", got)
	}
	if got := minProviderCalls(4, true); got != 3 {
		t.Errorf("minProviderCalls(4,true) = %d, want 3 (background floor)", got)
	}
	if got := minProviderCalls(1, true); got != 3 {
		t.Errorf("minProviderCalls(1,true) = %d, want 3 (background floor)", got)
	}
}

// TestAllowedLoadModels pins the driver-local model allowlist: both production
// models are admitted and any other model is rejected.
func TestAllowedLoadModels(t *testing.T) {
	for _, m := range []string{"deepseek/deepseek-v4-flash-0731", "qwen/qwen3.7-flash"} {
		if !allowedLoadModels[m] {
			t.Errorf("allowed model %q rejected by allowlist", m)
		}
	}
	for _, m := range []string{"", "gpt-4o", "openrouter/auto", "claude-3-5-sonnet"} {
		if allowedLoadModels[m] {
			t.Errorf("model %q unexpectedly admitted by allowlist", m)
		}
	}
}

// TestFileMarkerHelpersExact pins the exact (k,i)-parameterized strings for the
// file path, file content and child done marker helpers.
func TestFileMarkerHelpersExact(t *testing.T) {
	cases := []struct{ k, i int }{{3, 0}, {3, 1}, {7, 4}, {0, 0}}
	for _, c := range cases {
		if got := filePath(c.k, c.i); got != fmt.Sprintf("/ld/%d/%d/child_note.txt", c.k, c.i) {
			t.Errorf("filePath(%d,%d) = %q", c.k, c.i, got)
		}
		if got := fileContent(c.k, c.i); got != fmt.Sprintf("LD_%d_S%d_CHILD_MARKER", c.k, c.i) {
			t.Errorf("fileContent(%d,%d) = %q", c.k, c.i, got)
		}
		if got := childMarker(c.k, c.i); got != fmt.Sprintf("LD_%d_S%d_CHILD_DONE", c.k, c.i) {
			t.Errorf("childMarker(%d,%d) = %q", c.k, c.i, got)
		}
		if got := doneMarkerFor(c.k, false); got != fmt.Sprintf("LD_%d_DONE", c.k) {
			t.Errorf("doneMarkerFor(%d,false) = %q, want %q", c.k, got, fmt.Sprintf("LD_%d_DONE", c.k))
		}
		if got := doneMarkerFor(c.k, true); got != fmt.Sprintf("LD_%d_BG_COMPLETED", c.k) {
			t.Errorf("doneMarkerFor(%d,true) = %q, want %q", c.k, got, fmt.Sprintf("LD_%d_BG_COMPLETED", c.k))
		}
	}
}
