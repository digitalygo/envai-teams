package orchestrator

import (
	"encoding/json"
	"strings"
)

const (
	ModePrimary  = "primary"
	ModeSubagent = "subagent"
)

// ToolSpec is one entry of the tools_enabled or external_tools_enabled
// jsonb columns; Extras keeps the raw fields so unknown properties survive
// the round trip, and a missing name yields an empty Name.
type ToolSpec struct {
	Name   string         `json:"name"`
	Extras map[string]any `json:"-"`
}

func (t *ToolSpec) UnmarshalJSON(data []byte) error {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	t.Extras = raw
	if name, ok := raw["name"].(string); ok {
		t.Name = name
	}
	return nil
}

// PermissionSet is the parsed jsonb permissions object of an agent
// definition; non-boolean values are coerced with their truthiness.
type PermissionSet map[string]bool

// AgentDefinition is a runtime agent loaded from agent_definitions;
// malformed jsonb is treated as empty rather than failing resolution.
type AgentDefinition struct {
	ID           string
	Name         string
	Description  string
	SystemPrompt string
	// Model may be empty and is then resolved by the cascade.
	Model                string
	Mode                 string
	ToolsEnabled         []ToolSpec
	ExternalToolsEnabled []ToolSpec
	Permissions          PermissionSet
	CanWriteKnowledge    bool
	CanWriteSkills       bool
	Config               map[string]any
}

type Member struct {
	wikiLookup bool
	Agent      AgentDefinition
	Position   int
	Role       string
}

// CapabilityHint returns a short human-readable description of what the
// member can do, derived from permissions and write flags.
func (m Member) CapabilityHint() string {
	var hints []string
	if m.Agent.Permissions["execute"] {
		hints = append(hints, "code execution")
	}
	if m.Agent.CanWriteKnowledge {
		hints = append(hints, "wiki editing")
	}
	if m.Agent.CanWriteSkills {
		hints = append(hints, "skill authoring")
	}
	if m.Agent.Permissions["websearch"] || m.Agent.Permissions["webfetch"] {
		hints = append(hints, "web search")
	}
	if m.Agent.Permissions["calculator"] {
		hints = append(hints, "calculation")
	}
	if m.Agent.Permissions["unit_converter"] {
		hints = append(hints, "unit conversion")
	}
	if len(hints) == 0 {
		if m.Role != "" {
			return m.Role
		}
		return "generic"
	}
	return strings.Join(hints, ", ")
}

type TeamDefinition struct {
	ChatCompactionThreshold *float64
	ID                      string
	Name                    string
	Orchestrator            AgentDefinition
	Members                 []Member
}

func (t TeamDefinition) MemberByType(name string) (Member, bool) {
	for _, m := range t.Members {
		if m.Agent.Name == name {
			return m, true
		}
	}
	return Member{}, false
}

func (t TeamDefinition) MemberNames() []string {
	names := make([]string, 0, len(t.Members))
	for _, m := range t.Members {
		names = append(names, m.Agent.Name)
	}
	return names
}

// Subagents returns the members invocable via delegate_task (mode
// ModeSubagent), in position order. Primary members stay in Members but are
// filtered out here.
func (t TeamDefinition) Subagents() []Member {
	subs := make([]Member, 0, len(t.Members))
	for _, m := range t.Members {
		if m.Agent.Mode == ModeSubagent {
			subs = append(subs, m)
		}
	}
	return subs
}

func parseTools(raw []byte) []ToolSpec {
	if len(raw) == 0 {
		return nil
	}
	var elems []json.RawMessage
	if err := json.Unmarshal(raw, &elems); err != nil {
		return nil
	}
	tools := make([]ToolSpec, 0, len(elems))
	for _, elem := range elems {
		var spec ToolSpec
		if err := json.Unmarshal(elem, &spec); err != nil {
			continue
		}
		tools = append(tools, spec)
	}
	return tools
}

func parsePermissions(raw []byte) PermissionSet {
	if len(raw) == 0 {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil
	}
	perms := make(PermissionSet, len(obj))
	for key, value := range obj {
		perms[key] = boolValue(value)
	}
	return perms
}

func parseConfig(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil
	}
	return cfg
}

func boolValue(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	default:
		return false
	}
}
