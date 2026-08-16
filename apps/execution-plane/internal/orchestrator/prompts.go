package orchestrator

import "strings"

// delegateTaskToolDescription is the delegate_task tool description, faithful
// to docs/envai-aaas-direttive.md §5. The {{available_types}} placeholder is
// substituted with the comma-joined invocable member names by
// DelegateTaskTool.
const delegateTaskToolDescription = `Delega un task a un subagent specializzato.

- description: titolo 3-5 parole
- prompt: task dettagliato e autonomo per il subagent, specifica cosa deve ritornarti
- subagent_type: uno tra {{available_types}}
- task_id: se vuoi riprendere lo stesso subagent con la sua history
- background: se true lancia in background e ritorna subito, sarai notificato con messaggio sintetico quando finisce

Quando il subagent finisce riceverai <task><task_result>...</task_result></task> come tool_result (foreground)
o <task state="running">Background task started</task> e poi <task state="completed">Background task completed</task> come messaggio sintetico (background).`

// DelegateTaskTool builds the delegate_task tool offered to the orchestrator.
// availableTypes names the invocable subagent types, comma-joined into the
// description and the subagent_type property hint. Assembled prompts stay far
// below any sane context bound: the description and schema are constant-size
// except for the joined type list, which is bounded by the team size.
func DelegateTaskTool(availableTypes []string) Tool {
	types := strings.Join(availableTypes, ", ")
	return Tool{
		Name:        "delegate_task",
		Description: replacePlaceholders(delegateTaskToolDescription, map[string]string{"{{available_types}}": types}),
		Parameters: map[string]any{
			"type":     "object",
			"required": []string{"description", "prompt", "subagent_type"},
			"properties": map[string]any{
				"description":   map[string]any{"type": "string", "description": "Titolo breve 3-5 parole"},
				"prompt":        map[string]any{"type": "string"},
				"subagent_type": map[string]any{"type": "string", "description": "Uno tra " + types},
				"task_id":       map[string]any{"type": "string", "description": "Optional existing running task to receive additional context."},
				"background":    map[string]any{"type": "boolean", "default": false},
			},
		},
	}
}

// OrchestratorPrompt assembles the orchestrator system prompt for def. A
// non-empty SystemPrompt is used as-is; otherwise the built-in template is
// used. {{member_names}} is replaced with the comma-joined member names in
// both cases.
func OrchestratorPrompt(def AgentDefinition, memberNames []string) string {
	tmpl := def.SystemPrompt
	if tmpl == "" {
		tmpl = orchestratorSystemPrompt
	}
	return replacePlaceholders(tmpl, map[string]string{
		"{{member_names}}": strings.Join(memberNames, ", "),
	})
}

// SubagentPrompt assembles the subagent system prompt for def. A non-empty
// SystemPrompt is used as-is; otherwise the built-in template is used. The
// {{name}}, {{role}} and {{permissions_summary}} placeholders are substituted
// in both cases; an empty role defaults to "leaf" and an empty permissions
// summary to "nessuno".
func SubagentPrompt(def AgentDefinition, role, permissionsSummary string) string {
	tmpl := def.SystemPrompt
	if tmpl == "" {
		tmpl = subagentSystemPrompt
	}
	if role == "" {
		role = "leaf"
	}
	if permissionsSummary == "" {
		permissionsSummary = "nessuno"
	}
	return replacePlaceholders(tmpl, map[string]string{
		"{{name}}":                def.Name,
		"{{role}}":                role,
		"{{permissions_summary}}": permissionsSummary,
	})
}

// replacePlaceholders replaces every key of m in s with its value. Keys are
// expected to carry their own {{...}} delimiters.
func replacePlaceholders(s string, m map[string]string) string {
	for k, v := range m {
		s = strings.ReplaceAll(s, k, v)
	}
	return s
}
