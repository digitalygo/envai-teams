// Package skills holds the hardcoded prompt-level skills injected "da
// codice" into the subagent system prompt at runtime. The skill texts live
// in this folder as markdown files and are embedded at build time; they are
// not workspace skills and never touch the fake filesystem.
package skills

import (
	_ "embed"
	"strings"
)

//go:embed read_wiki.md
var readWiki string

//go:embed write_wiki.md
var writeWiki string

//go:embed create_skills.md
var createSkills string

// Prompt assembles the hardcoded skill blocks for the subagent system
// prompt. The read-wiki skill is always included; write_wiki is included
// only when canWriteKnowledge is true; create_skills only when
// canWriteSkills is true.
func Prompt(canWriteKnowledge, canWriteSkills bool) string {
	blocks := []string{strings.TrimSpace(readWiki)}
	if canWriteKnowledge {
		blocks = append(blocks, strings.TrimSpace(writeWiki))
	}
	if canWriteSkills {
		blocks = append(blocks, strings.TrimSpace(createSkills))
	}
	var sb strings.Builder
	sb.WriteString("## Skills disponibili (da codice)\n\n")
	sb.WriteString(strings.Join(blocks, "\n\n"))
	return sb.String()
}

// Skill is a first-class readonly skill defined in code. Hardcoded skills
// live in the binary and are not stored in the fake filesystem.
type Skill struct {
	Name     string
	Content  string
	ReadOnly bool
}

// List returns the hardcoded skills in a stable order (read_wiki, write_wiki,
// create_skills). They are readonly and live in code, not in the fake
// filesystem.
func List() []Skill {
	return []Skill{
		{Name: "read_wiki", Content: readWiki, ReadOnly: true},
		{Name: "write_wiki", Content: writeWiki, ReadOnly: true},
		{Name: "create_skills", Content: createSkills, ReadOnly: true},
	}
}

// Read returns the hardcoded skill with the given name, if any.
func Read(name string) (Skill, bool) {
	for _, s := range List() {
		if s.Name == name {
			return s, true
		}
	}
	return Skill{}, false
}
