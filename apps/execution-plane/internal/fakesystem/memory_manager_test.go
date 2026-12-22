package fakesystem

import (
	"fmt"
	"strings"
	"testing"
)

func TestPruneUnderCap(t *testing.T) {
	m := &MemoryManager{}
	content := []byte("# Memory\n\nfact one\nfact two\n")
	kept, overflow, err := m.Prune(content)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != string(content) {
		t.Fatalf("under-cap content changed: got %q, want %q", kept, content)
	}
	if len(overflow) != 0 {
		t.Fatalf("under-cap content produced overflow: %q", overflow)
	}
}

func TestPruneExactCap(t *testing.T) {
	m := &MemoryManager{}
	content := []byte(strings.Repeat("a", MemoryMaxChars))
	kept, overflow, err := m.Prune(content)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != string(content) {
		t.Fatal("exact-cap content changed")
	}
	if len(overflow) != 0 {
		t.Fatal("exact-cap content produced overflow")
	}
}

func TestPruneOverCapSingleBlock(t *testing.T) {
	m := &MemoryManager{}
	content := strings.Repeat("a", MemoryMaxChars+1)
	kept, overflow, err := m.Prune([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if n := runeCount(string(kept)); n != MemoryMaxChars {
		t.Fatalf("kept %d runes, want %d", n, MemoryMaxChars)
	}
	if string(overflow) != "a" {
		t.Fatalf("overflow = %q, want the single trailing rune", overflow)
	}
}

func TestPruneOverCapBlocks(t *testing.T) {
	m := &MemoryManager{}
	var sections []string
	for i := 0; i < 800; i++ {
		sections = append(sections, fmt.Sprintf("## fact %04d %s", i, strings.Repeat("x", MemoryMaxChars/400)))
	}
	content := "# Memory header\n\n" + strings.Join(sections, "\n\n")
	kept, overflow, err := m.Prune([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	keptStr := string(kept)
	overStr := string(overflow)
	if n := runeCount(keptStr); n > MemoryMaxChars {
		t.Fatalf("pruned content has %d runes, cap %d", n, MemoryMaxChars)
	}
	if overStr == "" {
		t.Fatal("over-cap content produced empty overflow")
	}
	if !strings.HasPrefix(keptStr, "# Memory header") {
		t.Fatalf("header not preserved: %q...", keptStr[:min(40, len(keptStr))])
	}
	if !strings.Contains(keptStr, "## fact 0000") {
		t.Error("newest fact missing from kept content")
	}
	if !strings.Contains(overStr, "## fact 0799") {
		t.Error("oldest fact missing from overflow")
	}
	if strings.Contains(keptStr, "## fact 0799") {
		t.Error("oldest fact leaked into kept content")
	}
	// Determinism.
	kept2, overflow2, err := m.Prune([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if string(kept2) != keptStr || string(overflow2) != overStr {
		t.Fatal("Prune is not deterministic")
	}
}

func TestPruneHeaderOverCapFallsBackToCut(t *testing.T) {
	m := &MemoryManager{MaxChars: 10}
	content := "# " + strings.Repeat("a", 20) + "\n\nsection\n"
	kept, overflow, err := m.Prune([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	total := runeCount(content)
	if n := runeCount(string(kept)); n != 10 {
		t.Fatalf("kept %d runes, want 10", n)
	}
	if n := runeCount(string(overflow)); n != total-10 {
		t.Fatalf("overflow %d runes, want %d", n, total-10)
	}
	if string(kept)+string(overflow) != content {
		t.Fatal("kept + overflow do not reconstruct the input")
	}
}

func TestPruneCustomCap(t *testing.T) {
	m := &MemoryManager{MaxChars: 24}
	content := "# Memory\n\nfact one\n\nfact two\n\nfact three\n"
	kept, overflow, err := m.Prune([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if n := runeCount(string(kept)); n > 24 {
		t.Fatalf("kept %d runes, cap 24", n)
	}
	if !strings.Contains(string(kept), "fact one") {
		t.Error("newest fact missing from kept content")
	}
	if !strings.Contains(string(overflow), "fact three") {
		t.Error("oldest fact missing from overflow")
	}
}

func TestPruneNormalizesBlankSeparators(t *testing.T) {
	m := &MemoryManager{MaxChars: 30}
	content := "# Memory\n\nfact one\n\n\n\nfact two\n\nfact three\n"
	kept, overflow, err := m.Prune([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	keptStr := string(kept)
	if n := runeCount(keptStr); n > 30 {
		t.Fatalf("kept %d runes, cap 30", n)
	}
	if strings.Contains(keptStr, "\n\n\n") {
		t.Errorf("kept content has 3+ consecutive newlines: %q", keptStr)
	}
	if !strings.Contains(keptStr, "fact one") {
		t.Error("newest fact missing from kept content")
	}
	if !strings.Contains(string(overflow), "fact three") {
		t.Error("oldest fact missing from overflow")
	}
}

func TestPruneNegativeCapErrors(t *testing.T) {
	m := &MemoryManager{MaxChars: -1}
	if _, _, err := m.Prune([]byte("x")); err == nil {
		t.Fatal("negative cap: want error")
	}
}

func TestPruneNil(t *testing.T) {
	m := &MemoryManager{}
	kept, overflow, err := m.Prune(nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != "" || len(overflow) != 0 {
		t.Fatalf("nil input: kept=%q overflow=%q", kept, overflow)
	}
}
