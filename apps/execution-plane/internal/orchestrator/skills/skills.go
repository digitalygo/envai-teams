// Package skills holds the hardcoded prompt-level skills injected "da
// codice" into the subagent system prompt at runtime. The skill texts live
// in this folder as markdown files and are embedded at build time; they are
// not workspace skills and never touch the fake filesystem.
package skills

import (
	_ "embed"
	"strings"
)

//go:embed filesystem.md
var filesystem string

//go:embed execute.md
var execute string

//go:embed read_wiki.md
var readWiki string

//go:embed write_wiki.md
var writeWiki string

//go:embed read_skills.md
var readSkills string

//go:embed memory.md
var memory string

//go:embed create_skills.md
var createSkills string

//go:embed server_tools.md
var serverTools string

// Prompt assembles the hardcoded skill blocks for the subagent system
// prompt. Baseline skills (filesystem, wiki read, skills read, memory) are
// always included; the execute skill follows the "execute" permission;
// write_wiki follows canWriteKnowledge; create_skills follows canWriteSkills;
// the server-tools skill follows any server-tool permission (websearch,
// webfetch, calculator, unit_converter). derived is the derived permission
// set of the subagent (map key -> allowed).
func Prompt(derived map[string]bool, canWriteKnowledge, canWriteSkills bool) string {
	blocks := []string{
		strings.TrimSpace(filesystem),
		strings.TrimSpace(readWiki),
		strings.TrimSpace(readSkills),
		strings.TrimSpace(memory),
	}
	if derived["execute"] {
		blocks = append(blocks, strings.TrimSpace(execute))
	}
	if hasServerTool(derived) {
		blocks = append(blocks, strings.TrimSpace(serverTools))
	}
	if canWriteKnowledge {
		blocks = append(blocks, strings.TrimSpace(writeWiki))
	}
	if canWriteSkills {
		blocks = append(blocks, strings.TrimSpace(createSkills))
	}
	var sb strings.Builder
	sb.WriteString("## Available skills (in code)\n\n")
	sb.WriteString(strings.Join(blocks, "\n\n"))
	return sb.String()
}

// hasServerTool reports whether any server tool permission is granted.
func hasServerTool(derived map[string]bool) bool {
	return derived["websearch"] || derived["webfetch"] ||
		derived["calculator"] || derived["unit_converter"]
}

// Skill is a first-class readonly skill defined in code. Hardcoded skills
// live in the binary and are not stored in the fake filesystem.
type Skill struct {
	Name     string
	Content  string
	ReadOnly bool
}

// List returns the hardcoded skills in a stable order. They are readonly
// and live in code, not in the fake filesystem.
func List() []Skill {
	return []Skill{
		{Name: "filesystem", Content: filesystem, ReadOnly: true},
		{Name: "read_wiki", Content: readWiki, ReadOnly: true},
		{Name: "read_skills", Content: readSkills, ReadOnly: true},
		{Name: "memory", Content: memory, ReadOnly: true},
		{Name: "execute", Content: execute, ReadOnly: true},
		{Name: "server_tools", Content: serverTools, ReadOnly: true},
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
