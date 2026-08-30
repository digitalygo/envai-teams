package skills

import (
	"strings"
	"testing"
)

// TestPromptGating covers the conditional assembly of the hardcoded skill
// blocks: the baseline skills (filesystem, read_wiki, read_skills) and
// server_tools are always present, execute follows the "execute" permission,
// write_wiki follows canWriteKnowledge and create_skills follows
// canWriteSkills.
func TestPromptGating(t *testing.T) {
	t.Parallel()
	base := func() map[string]bool {
		return map[string]bool{}
	}
	cases := []struct {
		name              string
		derived           map[string]bool
		canWriteKnowledge bool
		canWriteSkills    bool
		wantExecute       bool
		wantServer        bool
		wantWriteWiki     bool
		wantCreateSkills  bool
	}{
		{"baseline", base(), false, false, false, true, false, false},
		{"execute", withKey(base(), "execute"), false, false, true, true, false, false},
		{"server websearch", withKey(base(), "websearch"), false, false, false, true, false, false},
		{"server calculator", withKey(base(), "calculator"), false, false, false, true, false, false},
		{"server unit", withKey(base(), "unit_converter"), false, false, false, true, false, false},
		{"knowledge only", base(), true, false, false, true, true, false},
		{"skills only", base(), false, true, false, true, false, true},
		{"all", map[string]bool{"execute": true, "webfetch": true}, true, true, true, true, true, true},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Prompt(tt.derived, tt.canWriteKnowledge, tt.canWriteSkills)
			assertContains(t, got, "How to use the workspace filesystem", true)
			assertContains(t, got, "How to read the wiki", true)
			assertContains(t, got, "How to find and use skills", true)
			assertContains(t, got, "How to use MEMORY.md", true)
			assertContains(t, got, "How to run code on a Sprite", tt.wantExecute)
			assertContains(t, got, "Server tools (web, math, conversions, images, artifacts)", tt.wantServer)
			assertContains(t, got, "register_artifact(path, name?, media_type?)", tt.wantServer)
			assertContains(t, got, "How to write to the wiki", tt.wantWriteWiki)
			assertContains(t, got, "How to create skills", tt.wantCreateSkills)
		})
	}
}

func withKey(m map[string]bool, k string) map[string]bool {
	out := map[string]bool{}
	for kk, vv := range m {
		out[kk] = vv
	}
	out[k] = true
	return out
}

func assertContains(t *testing.T, got, sub string, want bool) {
	t.Helper()
	if strings.Contains(got, sub) != want {
		t.Errorf("Prompt() presence of %q = %v, want %v", sub, strings.Contains(got, sub), want)
	}
}

func TestPromptShape(t *testing.T) {
	t.Parallel()
	got := Prompt(map[string]bool{"execute": true, "websearch": true}, true, true)
	if !strings.HasPrefix(got, "## Available skills (in code)") {
		t.Errorf("Prompt = %q, want the section marker first", got)
	}
	// The read-wiki skill references the dedicated tools.
	for _, want := range []string{"wiki_ls", "wiki_read", "skill_write", "/wiki", "/skills"} {
		if !strings.Contains(got, want) {
			t.Errorf("Prompt(...) missing %q", want)
		}
	}
	// Blocks are separated by blank lines.
	if !strings.Contains(got, "\n\n") {
		t.Errorf("Prompt(...) = %q, want blank line between blocks", got)
	}
}

// TestList covers the stable, readonly listing of the in-code skills.
func TestList(t *testing.T) {
	t.Parallel()
	got := List()
	wantNames := []string{"filesystem", "read_wiki", "read_skills", "memory", "execute", "server_tools", "write_wiki", "create_skills"}
	if len(got) != len(wantNames) {
		t.Fatalf("List() length = %d, want %d", len(got), len(wantNames))
	}
	for i, want := range wantNames {
		if got[i].Name != want {
			t.Errorf("List()[%d].Name = %q, want %q", i, got[i].Name, want)
		}
		if !got[i].ReadOnly {
			t.Errorf("List()[%d] %s ReadOnly = false, want true", i, got[i].Name)
		}
		if got[i].Content == "" {
			t.Errorf("List()[%d] %s has empty Content", i, got[i].Name)
		}
	}
}

// TestRead covers lookup of the hardcoded skills by name, including the
// missing-name miss path.
func TestRead(t *testing.T) {
	t.Parallel()
	s, ok := Read("read_wiki")
	if !ok {
		t.Fatal("Read(read_wiki) ok = false, want true")
	}
	if s.Name != "read_wiki" || !s.ReadOnly {
		t.Errorf("Read(read_wiki) = %+v, want readonly read_wiki", s)
	}
	if !strings.Contains(s.Content, "How to read the wiki") {
		t.Errorf("Read(read_wiki) content = %q, want the wiki reading rules", s.Content)
	}
	if _, ok := Read("missing"); ok {
		t.Error("Read(missing) ok = true, want false")
	}
}
