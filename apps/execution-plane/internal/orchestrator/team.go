package orchestrator

import "encoding/json"

// Agent modes supported by agent_definitions.mode.
const (
	ModePrimary  = "primary"
	ModeSubagent = "subagent"
)

// ToolSpec is one entry of the tools_enabled or external_tools_enabled
// jsonb columns of an agent definition. Name is the tool key; Extras keeps
// the remaining raw fields of the object so unknown properties survive the
// round trip. A missing or non-string name yields an empty Name.
type ToolSpec struct {
	Name   string         `json:"name"`
	Extras map[string]any `json:"-"`
}

// UnmarshalJSON decodes the raw object and keeps every field, including
// unknown ones, in Extras.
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
// definition. It maps permission names to booleans; values that are not
// JSON booleans are coerced with their truthiness.
type PermissionSet map[string]bool

// AgentDefinition is a runtime agent loaded from agent_definitions (or the
// built-in platform default). JSON columns are already parsed: malformed
// jsonb is treated as empty rather than failing resolution.
type AgentDefinition struct {
	ID                   string
	Name                 string
	Description          string
	SystemPrompt         string
	Model                string // may be empty, resolved by cascade
	Mode                 string // ModePrimary or ModeSubagent
	ToolsEnabled         []ToolSpec
	ExternalToolsEnabled []ToolSpec
	Permissions          PermissionSet
	CanWriteKnowledge    bool
	CanWriteSkills       bool
	Config               map[string]any // may be empty
}

// Member is one agent of the team, positioned by team_agents.position.
type Member struct {
	Agent    AgentDefinition
	Position int
	Role     string // may be empty
}

// TeamDefinition is the resolved runtime team: the orchestrator agent and
// its members in position order.
type TeamDefinition struct {
	ID           string
	Name         string
	Orchestrator AgentDefinition
	Members      []Member
}

// MemberByType returns the member whose agent name matches name. The bool
// is false when no member matches.
func (t TeamDefinition) MemberByType(name string) (Member, bool) {
	for _, m := range t.Members {
		if m.Agent.Name == name {
			return m, true
		}
	}
	return Member{}, false
}

// MemberNames returns the names of all members, in position order.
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

// parseTools decodes a tools jsonb column. Malformed columns yield nil;
// malformed elements are skipped while the rest is kept.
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

// parsePermissions decodes the permissions jsonb column. Malformed columns
// yield nil; non-boolean values are coerced with their truthiness.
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

// parseConfig decodes the config jsonb column. Malformed columns or non
// object payloads yield nil.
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

// boolValue coerces a decoded JSON value to bool: booleans pass through,
// strings and numbers are truthy when non-empty/non-zero, null and anything
// else are false.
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
