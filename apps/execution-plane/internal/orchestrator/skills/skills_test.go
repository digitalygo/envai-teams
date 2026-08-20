package skills

import (
	"strings"
	"testing"
)

// TestPromptGating covers the conditional assembly of the hardcoded skill
// blocks: the read-wiki skill is always present, write_wiki follows
// canWriteKnowledge and create_skills follows canWriteSkills.
func TestPromptGating(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name              string
		canWriteKnowledge bool
		canWriteSkills    bool
		wantReadWiki      bool
		wantWriteWiki     bool
		wantCreateSkills  bool
	}{
		{"baseline", false, false, true, false, false},
		{"knowledge only", true, false, true, true, false},
		{"skills only", false, true, true, false, true},
		{"all", true, true, true, true, true},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Prompt(tt.canWriteKnowledge, tt.canWriteSkills)
			if strings.Contains(got, "Come leggere la wiki") != tt.wantReadWiki {
				t.Errorf("Prompt(%v,%v) read-wiki presence = %v, want %v", tt.canWriteKnowledge, tt.canWriteSkills, strings.Contains(got, "Come leggere la wiki"), tt.wantReadWiki)
			}
			if strings.Contains(got, "Come modificare la wiki") != tt.wantWriteWiki {
				t.Errorf("Prompt(%v,%v) write-wiki presence = %v, want %v", tt.canWriteKnowledge, tt.canWriteSkills, strings.Contains(got, "Come modificare la wiki"), tt.wantWriteWiki)
			}
			if strings.Contains(got, "Come creare skills") != tt.wantCreateSkills {
				t.Errorf("Prompt(%v,%v) create-skills presence = %v, want %v", tt.canWriteKnowledge, tt.canWriteSkills, strings.Contains(got, "Come creare skills"), tt.wantCreateSkills)
			}
		})
	}
}

func TestPromptShape(t *testing.T) {
	t.Parallel()
	got := Prompt(true, true)
	if !strings.HasPrefix(got, "## Skills disponibili (da codice)") {
		t.Errorf("Prompt = %q, want the section marker first", got)
	}
	// The read-wiki skill references the dedicated tools.
	for _, want := range []string{"wiki_ls", "wiki_read", "skill_write", "/wiki", "/skills"} {
		if !strings.Contains(got, want) {
			t.Errorf("Prompt(true,true) missing %q", want)
		}
	}
	// Blocks are separated by blank lines.
	if !strings.Contains(got, "\n\n") {
		t.Errorf("Prompt(true,true) = %q, want blank line between blocks", got)
	}
}

// TestList covers the stable, readonly listing of the in-code skills: the
// three hardcoded skills in order with non-empty content.
func TestList(t *testing.T) {
	t.Parallel()
	got := List()
	wantNames := []string{"read_wiki", "write_wiki", "create_skills"}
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
	if !strings.Contains(s.Content, "Come leggere la wiki") {
		t.Errorf("Read(read_wiki) content = %q, want the wiki reading rules", s.Content)
	}
	if _, ok := Read("missing"); ok {
		t.Error("Read(missing) ok = true, want false")
	}
}
