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

// Prune returns up to the cap runes of content (kept) and the discarded
// overflow as a second value, so the agent can decide whether to spill it
// into the wiki.
//
// Content at or under the cap is returned unchanged with an empty
// overflow. Content over the cap is pruned with the following documented
// markdown heuristic, which assumes MEMORY.md is maintained newest-first:
//
//   - the file is split into blocks separated by blank lines;
//   - the first block (the header with the title) is always kept;
//   - following blocks are kept in order while they still fit under the
//     cap, so the most recent facts survive;
//   - the oldest blocks left in the tail are discarded and returned as
//     the overflow;
//   - degenerate inputs fall back to a hard rune cut at the cap boundary
//     (a header alone over the cap, or a file with no blank lines).
//
// Prune is deterministic and never fails unless MaxChars is negative.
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

// runeCount counts runes, the unit the cap is expressed in.
func runeCount(s string) int {
	return len([]rune(s))
}

// pruneMarkdown applies the block-based pruning heuristic described on
// MemoryManager.Prune. It is only called when runeCount(text) > max.
func pruneMarkdown(text string, max int) (kept, overflow string) {
	blocks := splitBlocks(text)
	if len(blocks) == 0 {
		// Degenerate all-blank input: nothing meaningful to keep.
		return "", ""
	}
	header := blocks[0]
	if runeCount(header) > max {
		// The header alone does not fit: hard cut at the cap.
		return cutRunes(text, max)
	}
	var keptSB strings.Builder
	keptSB.WriteString(header)
	count := runeCount(header)
	for i := 1; i < len(blocks); i++ {
		b := blocks[i]
		if count+2+runeCount(b) > max {
			// This block and every older one go to the overflow.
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

// writeBlocks joins blocks with single blank-line separators.
func writeBlocks(sb *strings.Builder, blocks []string) {
	for i, b := range blocks {
		if i > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString(b)
	}
}

// splitBlocks splits text into non-empty blocks separated by one or more
// blank lines, trimming trailing whitespace from every line.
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

// cutRunes keeps the first max runes of text and returns the remainder.
func cutRunes(text string, max int) (string, string) {
	r := []rune(text)
	if len(r) <= max {
		return text, ""
	}
	return string(r[:max]), string(r[max:])
}
