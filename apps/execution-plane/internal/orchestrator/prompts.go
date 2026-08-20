package orchestrator

import (
	"strings"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator/skills"
)

const delegateTaskToolDescription = `Delega un task a un subagent specializzato.

Parametri:
- description: titolo breve del task (3-5 parole)
- prompt: il task per il subagent. Deve essere autonomo e delimitato. Scrivilo con questo schema:

OBIETTIVO: l'operazione specifica da eseguire (una sola, concreta).
CONTESTO: le informazioni già note che servono al subagent.
OUTPUT: il formato esatto del messaggio finale che deve ritornarti.
VINCOLI: cosa NON deve fare.

- subagent_type: uno tra {{available_types}}
- Subagent disponibili: {{member_descriptions}}
- task_id: per riprendere lo stesso subagent (mantiene la sua history)
- background: true = esegue in background, riceverai notifica a fine esecuzione

Quando il subagent termina ricevi <task><task_result>...</task_result></task> (foreground) oppure <task state="running">Background task started</task> e poi <task state="completed">...</task> (background).`

// DelegateTaskTool builds the delegate_task tool offered to the orchestrator;
// availableTypes names the invocable subagent types (plain names, matching
// MemberByType) and memberDescriptions augments the description with a
// human-readable capability hint per member.
func DelegateTaskTool(availableTypes []string, memberDescriptions string) Tool {
	types := strings.Join(availableTypes, ", ")
	return Tool{
		Name:        "delegate_task",
		Description: replacePlaceholders(delegateTaskToolDescription, map[string]string{"{{available_types}}": types, "{{member_descriptions}}": memberDescriptions}),
		Parameters: map[string]any{
			"type":     "object",
			"required": []string{"description", "prompt", "subagent_type"},
			"properties": map[string]any{
				"description":   map[string]any{"type": "string", "description": "Titolo breve 3-5 parole"},
				"prompt":        map[string]any{"type": "string", "description": "Task autonomo e delimitato per il subagent, con OBIETTIVO/CONTESTO/OUTPUT/VINCOLI."},
				"subagent_type": map[string]any{"type": "string", "description": "Uno tra " + types},
				"task_id":       map[string]any{"type": "string", "description": "Optional existing running task to receive additional context."},
				"background":    map[string]any{"type": "boolean", "default": false},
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
		tmpl = orchestratorSystemPrompt
	}
	return replacePlaceholders(tmpl, map[string]string{
		"{{member_names}}": strings.Join(memberNames, ", "),
	})
}

// SubagentPrompt assembles the subagent system prompt for def: a non-empty
// SystemPrompt is used as-is, otherwise the built-in template; {{name}},
// {{role}} and {{permissions_summary}} placeholders are substituted.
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
	base := replacePlaceholders(tmpl, map[string]string{
		"{{name}}":                def.Name,
		"{{role}}":                role,
		"{{permissions_summary}}": permissionsSummary,
	})
	return base + "\n\n" + skills.Prompt(def.CanWriteKnowledge, def.CanWriteSkills)
}

func replacePlaceholders(s string, m map[string]string) string {
	for k, v := range m {
		s = strings.ReplaceAll(s, k, v)
	}
	return s
}
