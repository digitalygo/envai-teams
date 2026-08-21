package orchestrator

import (
	"strings"
	"testing"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

func TestDelegateTaskTool(t *testing.T) {
	t.Parallel()
	tool := DelegateTaskTool([]string{"explore", "coder"}, "explore (ricerca), coder (esecuzione codice)")

	if tool.Name != "delegate_task" {
		t.Errorf("Name = %q, want delegate_task", tool.Name)
	}
	if !strings.Contains(tool.Description, "subagent_type: uno tra explore, coder") {
		t.Errorf("Description = %q, want replaced available_types", tool.Description)
	}
	if !strings.Contains(tool.Description, "Subagent disponibili: explore (ricerca), coder (esecuzione codice)") {
		t.Errorf("Description = %q, want replaced member_descriptions", tool.Description)
	}
	if strings.Contains(tool.Description, "{{") {
		t.Errorf("Description leaves a placeholder behind: %q", tool.Description)
	}
	if tool.Description == "" {
		t.Error("Description is empty")
	}

	params := tool.Parameters
	if params["type"] != "object" {
		t.Errorf("parameters type = %v, want object", params["type"])
	}
	required, ok := params["required"].([]string)
	if !ok {
		t.Fatalf("parameters required = %v (%T), want []string", params["required"], params["required"])
	}
	wantRequired := []string{"description", "prompt", "subagent_type"}
	if len(required) != len(wantRequired) {
		t.Fatalf("required = %v, want %v", required, wantRequired)
	}
	for i, r := range wantRequired {
		if required[i] != r {
			t.Errorf("required[%d] = %q, want %q", i, required[i], r)
		}
	}

	props, ok := params["properties"].(map[string]any)
	if !ok {
		t.Fatalf("parameters properties = %v (%T), want map", params["properties"], params["properties"])
	}
	desc := props["description"].(map[string]any)
	if desc["type"] != "string" || desc["description"] != "Titolo breve 3-5 parole" {
		t.Errorf("description property = %v, want string with 'Titolo breve 3-5 parole'", desc)
	}
	if prompt := props["prompt"].(map[string]any); prompt["type"] != "string" {
		t.Errorf("prompt property = %v, want string", prompt)
	}
	sa := props["subagent_type"].(map[string]any)
	if sa["type"] != "string" || sa["description"] != "Uno tra explore, coder" {
		t.Errorf("subagent_type property = %v, want string with 'Uno tra explore, coder'", sa)
	}
	if taskID := props["task_id"].(map[string]any); taskID["type"] != "string" {
		t.Errorf("task_id property = %v, want string", taskID)
	}
	bg := props["background"].(map[string]any)
	if bg["type"] != "boolean" || bg["default"] != false {
		t.Errorf("background property = %v, want boolean default false", bg)
	}
}

func TestDelegateTaskToolSingleType(t *testing.T) {
	t.Parallel()
	tool := DelegateTaskTool([]string{"coder"}, "coder (esecuzione codice)")
	if !strings.Contains(tool.Description, "subagent_type: uno tra coder") {
		t.Errorf("Description = %q, want single type joined", tool.Description)
	}
}

func TestOrchestratorPromptCustom(t *testing.T) {
	t.Parallel()
	def := AgentDefinition{Name: "orchestrator", SystemPrompt: "Custom {{member_names}} orchestrator"}
	got := OrchestratorPrompt(def, []string{"alpha", "beta"})
	want := "Custom alpha, beta orchestrator"
	if got != want {
		t.Errorf("OrchestratorPrompt = %q, want %q", got, want)
	}
}

func TestOrchestratorPromptFallback(t *testing.T) {
	t.Parallel()
	def := AgentDefinition{Name: "orchestrator"} // empty SystemPrompt -> built-in
	got := OrchestratorPrompt(def, []string{"alpha", "beta"})
	if !strings.Contains(got, "Puoi delegare solo a: alpha, beta.") {
		t.Errorf("OrchestratorPrompt = %q, want substituted member names in built-in template", got)
	}
	if strings.Contains(got, "{{") {
		t.Errorf("OrchestratorPrompt leaves placeholders behind: %q", got)
	}
}

func TestOrchestratorPromptEmptyMembers(t *testing.T) {
	t.Parallel()
	def := AgentDefinition{SystemPrompt: "membri: {{member_names}}"}
	if got := OrchestratorPrompt(def, nil); got != "membri: " {
		t.Errorf("OrchestratorPrompt = %q, want empty member list", got)
	}
}

func TestSubagentPromptSubstitution(t *testing.T) {
	t.Parallel()
	def := AgentDefinition{Name: "researcher", SystemPrompt: "{{name}}/{{role}}/{{permissions_summary}}"}
	got := SubagentPrompt(def, "leaf", "lettura wiki", "")
	if !strings.HasPrefix(got, "researcher/leaf/lettura wiki") {
		t.Errorf("SubagentPrompt = %q, want researcher/leaf/lettura wiki prefix", got)
	}
	// The hardcoded skills block is appended after the base prompt.
	if !strings.Contains(got, "## Skills disponibili (da codice)") {
		t.Errorf("SubagentPrompt = %q, want the hardcoded skills block", got)
	}
}

func TestSubagentPromptDefaults(t *testing.T) {
	t.Parallel()
	def := AgentDefinition{Name: "coder", SystemPrompt: "{{name}}|{{role}}|{{permissions_summary}}"}
	got := SubagentPrompt(def, "", "", "")
	if !strings.HasPrefix(got, "coder|leaf|nessuno") {
		t.Errorf("SubagentPrompt = %q, want coder|leaf|nessuno prefix", got)
	}
}

func TestSubagentPromptFallback(t *testing.T) {
	t.Parallel()
	def := AgentDefinition{Name: "coder"} // empty SystemPrompt -> built-in
	got := SubagentPrompt(def, "leaf", "nessuno", "")
	if !strings.Contains(got, "Sei un subagent coder (leaf).") {
		t.Errorf("SubagentPrompt = %q, want built-in template with substituted name/role", got)
	}
	if strings.Contains(got, "{{") {
		t.Errorf("SubagentPrompt leaves placeholders behind: %q", got)
	}
}

func TestBuildToolOverview(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		derived subagent.PermissionSet
		want    []string // substrings that must be present
		absent  []string // substrings that must be absent
	}{
		{
			name:    "all tools",
			derived: subagent.PermissionSet{"websearch": true, "webfetch": true, "calculator": true, "unit_converter": true},
			want:    []string{"## Strumenti", "- exa_search(query, ...):", "- exa_contents(urls, ...):", "- calculator(expression):", "- convert_units(value, from, to):"},
		},
		{
			name:    "websearch only",
			derived: subagent.PermissionSet{"websearch": true},
			want:    []string{"## Strumenti", "- exa_search(query, ...):"},
			absent:  []string{"- exa_contents(", "- calculator(expression):", "- convert_units("},
		},
		{
			name:    "webfetch only",
			derived: subagent.PermissionSet{"webfetch": true},
			want:    []string{"## Strumenti", "- exa_contents(urls, ...):"},
			absent:  []string{"- exa_search(", "- calculator(expression):", "- convert_units("},
		},
		{
			name:    "calculator only",
			derived: subagent.PermissionSet{"calculator": true},
			want:    []string{"## Strumenti", "- calculator(expression):"},
			absent:  []string{"- exa_search(", "- exa_contents(", "- convert_units("},
		},
		{
			name:    "unit_converter only",
			derived: subagent.PermissionSet{"unit_converter": true},
			want:    []string{"## Strumenti", "- convert_units(value, from, to):"},
			absent:  []string{"- exa_search(", "- exa_contents(", "- calculator(expression):"},
		},
		{
			name:    "denied keys ignored",
			derived: subagent.PermissionSet{"websearch": false, "calculator": true, "read": true},
			want:    []string{"## Strumenti", "- calculator(expression):"},
			absent:  []string{"- exa_search(", "- exa_contents(", "- convert_units("},
		},
		{
			name:    "none allowed",
			derived: subagent.PermissionSet{},
			want:    nil,
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := buildToolOverview(tt.derived)
			if tt.want == nil {
				if got != "" {
					t.Errorf("buildToolOverview() = %q, want empty string", got)
				}
				return
			}
			for i, sub := range tt.want {
				if !strings.Contains(got, sub) {
					t.Errorf("buildToolOverview() missing %q (want[%d]); got:\n%s", sub, i, got)
				}
			}
			for _, sub := range tt.absent {
				if strings.Contains(got, sub) {
					t.Errorf("buildToolOverview() contains %q, want absent; got:\n%s", sub, got)
				}
			}
		})
	}
}

func TestSubagentPromptToolsOverview(t *testing.T) {
	t.Parallel()
	// Empty SystemPrompt -> built-in template, which must render the
	// Strumenti section when the derived permissions allow gated tools.
	def := AgentDefinition{Name: "researcher"}
	derived := subagent.PermissionSet{"websearch": true, "calculator": true}
	got := SubagentPrompt(def, "leaf", derived.Summary(), buildToolOverview(derived))

	if !strings.Contains(got, "## Strumenti") {
		t.Errorf("SubagentPrompt = %q, want Strumenti section in built-in prompt", got)
	}
	if !strings.Contains(got, "- exa_search(query, ...):") || !strings.Contains(got, "- calculator(expression):") {
		t.Errorf("SubagentPrompt = %q, want bullets for allowed tools only", got)
	}
	if strings.Contains(got, "exa_contents") || strings.Contains(got, "convert_units") {
		t.Errorf("SubagentPrompt = %q, want no bullets for denied tools", got)
	}
	if strings.Contains(got, "{{") {
		t.Errorf("SubagentPrompt leaves placeholders behind: %q", got)
	}
	// The section must sit just before the Permessi line.
	if strings.Index(got, "## Strumenti") > strings.Index(got, "Permessi:") {
		t.Errorf("SubagentPrompt = %q, want Strumenti before Permessi", got)
	}
	if !strings.Contains(got, "Permessi: calculator, websearch — non puoi escalare oltre questi.") {
		t.Errorf("SubagentPrompt = %q, want Permessi line intact", got)
	}
}

func TestSubagentPromptEmptyToolsOverview(t *testing.T) {
	t.Parallel()
	def := AgentDefinition{Name: "coder"} // empty SystemPrompt -> built-in
	got := SubagentPrompt(def, "leaf", "read", "")

	if strings.Contains(got, "{{") {
		t.Errorf("SubagentPrompt leaves placeholders behind: %q", got)
	}
	if strings.Contains(got, "## Strumenti") {
		t.Errorf("SubagentPrompt renders an empty Strumenti section: %q", got)
	}
	if !strings.Contains(got, "Permessi: read — non puoi escalare oltre questi.") {
		t.Errorf("SubagentPrompt = %q, want Permessi line intact and directly after rules", got)
	}
}

func TestReplacePlaceholders(t *testing.T) {
	t.Parallel()
	got := replacePlaceholders("a {{x}} b {{y}} {{x}}", map[string]string{"{{x}}": "1", "{{y}}": "2"})
	want := "a 1 b 2 1"
	if got != want {
		t.Errorf("replacePlaceholders = %q, want %q", got, want)
	}
}
