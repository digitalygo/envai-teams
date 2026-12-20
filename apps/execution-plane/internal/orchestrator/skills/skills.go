package skills

import (
	_ "embed"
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

// Skill is a first-class readonly skill defined in code. Hardcoded skills
// live in the binary and are not stored in the fake filesystem.
type Skill struct {
	Name        string
	Description string
	Content     string
	ReadOnly    bool
}

// List returns the hardcoded skills in a stable order. They are readonly
// and live in code, not in the fake filesystem.
func List() []Skill {
	return []Skill{
		{Name: "filesystem", Description: "Read, list, or write files in the virtual workspace.", Content: filesystem, ReadOnly: true},
		{Name: "read_wiki", Description: "Find and read managed wiki sources and artifacts.", Content: readWiki, ReadOnly: true},
		{Name: "read_skills", Description: "Use the catalog and load relevant procedures on demand.", Content: readSkills, ReadOnly: true},
		{Name: "memory", Description: "Maintain durable workspace facts and conventions in MEMORY.md.", Content: memory, ReadOnly: true},
		{Name: "execute", Description: "Run code using the authorized isolated execution environment.", Content: execute, ReadOnly: true},
		{Name: "server_tools", Description: "Use web search, fetch, calculations, or unit conversion.", Content: serverTools, ReadOnly: true},
		{Name: "write_wiki", Description: "Create or update wiki artifacts when permitted.", Content: writeWiki, ReadOnly: true},
		{Name: "create_skills", Description: "Create, update, or remove reusable workspace procedures when permitted.", Content: createSkills, ReadOnly: true},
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
