package orchestrator

import (
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

const delegateTaskToolDescription = `Delegate a task to a specialized subagent.

Parameters:
- description: short task title (3-5 words)
- prompt: the task for the subagent. It must be self-contained and delimited. Write it with this schema:

GOAL: the specific operation to perform (a single, concrete one).
CONTEXT: the information already known that the subagent needs.
OUTPUT: the exact format of the final message it must return to you.
CONSTRAINTS: what it must NOT do.

- subagent_type: one of {{available_types}}
- Available subagents: {{member_descriptions}}
- task_id: to resume the same subagent (preserves its history)
- background: true = run in background, you will be notified on completion

When the subagent finishes you receive <task><task_result>...</task_result></task> (foreground), or <task state="running">Background task started</task> and then <task state="completed">...</task> (background).`

// DelegateTaskTool builds the delegate_task tool offered to the orchestrator;
// availableTypes names the invocable subagent types (plain names, matching
// MemberByType) and memberDescriptions augments the description with a
// human-readable capability hint per member.
func DelegateTaskTool(availableTypes []string, memberDescriptions string) Tool {
	types := strings.Join(availableTypes, ", ")
	return Tool{
		Name:        "delegate_task",
		Kind:        ToolKindServer,
		Description: replacePlaceholders(delegateTaskToolDescription, map[string]string{"{{available_types}}": types, "{{member_descriptions}}": memberDescriptions}),
		Parameters: map[string]any{
			"type":     "object",
			"required": []string{"description", "prompt", "subagent_type"},
			"properties": map[string]any{
				"description":   map[string]any{"type": "string", "description": "Short title, 3-5 words"},
				"prompt":        map[string]any{"type": "string", "description": "Self-contained, delimited task for the subagent, using GOAL/CONTEXT/OUTPUT/CONSTRAINTS."},
				"subagent_type": map[string]any{"type": "string", "description": "One of " + types},
				"task_id":       map[string]any{"type": "string", "description": "Optional existing running task to receive additional context."},
				"background":    map[string]any{"type": "boolean", "default": false},
				"scheduling":    map[string]any{"type": "string", "enum": []string{"parallel", "sequential"}, "default": "parallel", "description": "Detached background scheduling. Sequential tasks run one at a time; parallel tasks use the shared concurrency limit. Foreground behavior is unchanged."},
			},
		},
	}
}

// OrchestratorPrompt assembles the orchestrator system prompt for def: a
// non-empty SystemPrompt is used as-is, otherwise the built-in template;
// {{member_names}} is replaced with the comma-joined member names.
func OrchestratorPrompt(def AgentDefinition, memberNames []string) string {
	tmpl := def.SystemPrompt
	if tmpl == "" {
		if len(memberNames) == 0 {
			tmpl = orchestratorSystemPromptNoSubagents
		} else {
			tmpl = orchestratorSystemPrompt
		}
		if !chatTitleEnabled(def) {
			if len(memberNames) == 0 {
				tmpl = strings.Replace(tmpl, "Tool:\n"+orchestratorSetChatTitleTool+"\n\n", "", 1)
			} else {
				tmpl = strings.Replace(tmpl, orchestratorSetChatTitleTool+"\n", "", 1)
			}
		}
	}
	return replacePlaceholders(tmpl, map[string]string{
		"{{member_names}}": strings.Join(memberNames, ", "),
	})
}

// SubagentPrompt assembles the subagent system prompt for def: a non-empty
// SystemPrompt is used as-is, otherwise the built-in template; {{name}},
// {{role}}, {{permissions_summary}} and {{tools_overview}} placeholders are
// substituted. The derived permission set drives the permissions summary,
// the "## Strumenti" overview (see buildToolOverview). toolsOverview is the "## Strumenti"
// section built from derived; when empty the placeholder collapses to a
// single blank line and no section is rendered.
func SubagentPrompt(def AgentDefinition, role string, derived subagent.PermissionSet) string {
	tmpl := def.SystemPrompt
	if tmpl == "" {
		tmpl = subagentSystemPrompt
	}
	if role == "" {
		role = "leaf"
	}
	permissionsSummary := derived.Summary()
	if permissionsSummary == "" {
		permissionsSummary = "none"
	}
	toolsOverview := buildToolOverview(derived)
	base := replacePlaceholders(tmpl, map[string]string{
		"{{name}}":                def.Name,
		"{{role}}":                role,
		"{{permissions_summary}}": permissionsSummary,
		"{{tools_overview}}":      toolsOverview,
	})
	if toolsOverview == "" {
		// The placeholder sits on its own line above the Permessi line;
		// with nothing to render, collapse the leftover blank line so no
		// empty section remains.
		base = strings.ReplaceAll(base, "\n\n\n", "\n\n")
	}
	return base
}

// toolOverviewBullets maps the permission key of each gated server tool to
// its "Strumenti" bullet: the tool signature followed by when-to-use
// guidance. Keep the keys in sync with the gating in buildSubagentTools.
var toolOverviewBullets = []struct {
	key    string
	bullet string
}{
	{"websearch", "- exa_search(query, ...): search the web for current or external information via the Exa API. Use it only when you need data you don't already have (recent facts, external documentation). Calls are paid: avoid duplicate searches and repeating the same query."},
	{"webfetch", "- exa_contents(urls, ...): fetch the full text of known pages (1-10 HTTPS URLs) via the Exa API. Use it when you need the complete content of a page you already identified (for example from an exa_search result)."},
	{"calculator", "- calculator(expression): evaluate a math expression exactly: arithmetic (+ - * / % ^), parentheses, unary signs, the constants pi and e, and the functions abs, sqrt, cbrt, exp, ln, log10, log, sin, cos, tan, asin, acos, atan, floor, ceil, round, min, max, pow. Use it for any numeric computation instead of estimating the result in your head."},
	{"unit_converter", "- convert_units(value, from, to): convert a value between units of measure (data size, length, mass, temperature, volume, area, time, speed, data rate, energy, power, pressure, angle). Use it for precise conversions; check first that `from` and `to` belong to the same category."},
}

// buildToolOverview renders the "## Strumenti" section listing only the
// gated server tools (exa_search, exa_contents, calculator, convert_units)
// whose permission key is allowed in derived, in stable order. When none of
// the four keys is allowed it returns "" so the section is omitted entirely.
func buildToolOverview(derived subagent.PermissionSet) string {
	bullets := make([]string, 0, len(toolOverviewBullets))
	for _, entry := range toolOverviewBullets {
		if derived.Allowed(entry.key) {
			bullets = append(bullets, entry.bullet)
		}
	}
	if len(bullets) == 0 {
		return ""
	}
	return "## Tools\n\n" + strings.Join(bullets, "\n") + "\n"
}

func replacePlaceholders(s string, m map[string]string) string {
	for k, v := range m {
		s = strings.ReplaceAll(s, k, v)
	}
	return s
}
