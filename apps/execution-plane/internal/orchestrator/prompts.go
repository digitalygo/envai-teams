package orchestrator

import (
	"strings"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator/skills"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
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
// {{role}}, {{permissions_summary}} and {{tools_overview}} placeholders are
// substituted. toolsOverview is the "## Strumenti" section built from the
// derived permissions (see buildToolOverview); when empty the placeholder
// collapses to a single blank line and no section is rendered.
func SubagentPrompt(def AgentDefinition, role, permissionsSummary, toolsOverview string) string {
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
		"{{tools_overview}}":      toolsOverview,
	})
	if toolsOverview == "" {
		// The placeholder sits on its own line above the Permessi line;
		// with nothing to render, collapse the leftover blank line so no
		// empty section remains.
		base = strings.ReplaceAll(base, "\n\n\n", "\n\n")
	}
	return base + "\n\n" + skills.Prompt(def.CanWriteKnowledge, def.CanWriteSkills)
}

// toolOverviewBullets maps the permission key of each gated server tool to
// its "Strumenti" bullet: the tool signature followed by when-to-use
// guidance. Keep the keys in sync with the gating in buildSubagentTools.
var toolOverviewBullets = []struct {
	key    string
	bullet string
}{
	{"websearch", "- exa_search(query, ...): cerca sul web informazioni attuali o esterne tramite l'API Exa. Usalo solo quando ti servono dati che non hai già (fatti recenti, documentazione esterna). Le chiamate sono a pagamento: evita ricerche duplicate e di ripetere la stessa query."},
	{"webfetch", "- exa_contents(urls, ...): recupera il testo completo di pagine note (1-10 URL HTTPS) tramite l'API Exa. Usalo quando serve il contenuto integrale di una pagina già individuata (ad esempio col risultato di exa_search)."},
	{"calculator", "- calculator(expression): valuta un'espressione matematica in modo esatto: aritmetica (+ - * / % ^), parentesi, segni unari, costanti pi ed e, e le funzioni abs, sqrt, cbrt, exp, ln, log10, log, sin, cos, tan, asin, acos, atan, floor, ceil, round, min, max, pow. Usalo per qualsiasi calcolo numerico invece di stimare il risultato a mente."},
	{"unit_converter", "- convert_units(value, from, to): converte un valore tra unità di misura (dimensione dati, lunghezza, massa, temperatura, volume, area, tempo, velocità, velocità dati, energia, potenza, pressione, angolo). Usalo per conversioni precise; controlla prima che `from` e `to` appartengano alla stessa categoria."},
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
	return "## Strumenti\n\n" + strings.Join(bullets, "\n") + "\n"
}

func replacePlaceholders(s string, m map[string]string) string {
	for k, v := range m {
		s = strings.ReplaceAll(s, k, v)
	}
	return s
}
