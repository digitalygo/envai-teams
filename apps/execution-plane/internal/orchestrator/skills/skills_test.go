package skills

import (
	"strings"
	"testing"
)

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
		if got[i].Content == "" || got[i].Description == "" {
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
