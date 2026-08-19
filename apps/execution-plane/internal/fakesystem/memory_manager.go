package fakesystem

import (
	"fmt"
	"strings"
)

// MemoryMaxChars is the workspace MEMORY.md cap in runes. Content over the
// cap must be pruned with priority to recent facts; see
// MemoryManager.Prune.
const MemoryMaxChars = 12000

// MemoryManager prunes MEMORY.md content to the workspace cap. The zero
// value is usable and applies MemoryMaxChars.
type MemoryManager struct {
	// MaxChars overrides the cap in runes; zero uses MemoryMaxChars.
	MaxChars int
}

// Prune returns the content kept within the cap and the discarded overflow.
func (m *MemoryManager) Prune(content []byte) ([]byte, []byte, error) {
	max := MemoryMaxChars
	if m != nil && m.MaxChars != 0 {
		max = m.MaxChars
	}
	if max < 0 {
		return nil, nil, fmt.Errorf("fakesystem: MemoryManager.MaxChars must not be negative, got %d", max)
	}
	text := string(content)
	if runeCount(text) <= max {
		return content, nil, nil
	}
	kept, overflow := pruneMarkdown(text, max)
	return []byte(kept), []byte(overflow), nil
}

func runeCount(s string) int {
	return len([]rune(s))
}

func pruneMarkdown(text string, max int) (kept, overflow string) {
	blocks := splitBlocks(text)
	if len(blocks) == 0 {
		return "", ""
	}
	header := blocks[0]
	if runeCount(header) > max {
		return cutRunes(text, max)
	}
	var keptSB strings.Builder
	keptSB.WriteString(header)
	count := runeCount(header)
	for i := 1; i < len(blocks); i++ {
		b := blocks[i]
		if count+2+runeCount(b) > max {
			var overflowSB strings.Builder
			writeBlocks(&overflowSB, blocks[i:])
			return keptSB.String(), overflowSB.String()
		}
		keptSB.WriteString("\n\n")
		keptSB.WriteString(b)
		count += 2 + runeCount(b)
	}
	return keptSB.String(), ""
}

func writeBlocks(sb *strings.Builder, blocks []string) {
	for i, b := range blocks {
		if i > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString(b)
	}
}

func splitBlocks(text string) []string {
	var blocks []string
	var cur []string
	flush := func() {
		for len(cur) > 0 && strings.TrimSpace(cur[0]) == "" {
			cur = cur[1:]
		}
		for len(cur) > 0 && strings.TrimSpace(cur[len(cur)-1]) == "" {
			cur = cur[:len(cur)-1]
		}
		if len(cur) > 0 {
			blocks = append(blocks, strings.Join(cur, "\n"))
		}
		cur = nil
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		cur = append(cur, strings.TrimRight(line, " \t"))
	}
	flush()
	return blocks
}

func cutRunes(text string, max int) (string, string) {
	r := []rune(text)
	if len(r) <= max {
		return text, ""
	}
	return string(r[:max]), string(r[max:])
}
