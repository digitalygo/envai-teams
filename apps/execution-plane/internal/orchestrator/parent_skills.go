package orchestrator

import (
	"strings"
	"time"
)

const (
	skillReadToolName = "skill_read"
	skillListToolName = "skill_list"
)

func skillReadTool() Tool {
	return Tool{
		Kind:        ToolKindKnowledge,
		Name:        skillReadToolName,
		Description: "Reads a skill (/skills/{name}).",
		Parameters: map[string]any{
			"type":     "object",
			"required": []string{"name"},
			"properties": map[string]any{
				"name": map[string]any{"type": "string", "description": "Name of the skill to read"},
			},
		},
	}
}

func skillListTool() Tool {
	return Tool{
		Kind:        ToolKindKnowledge,
		Name:        skillListToolName,
		Description: "Lists the available skills (/skills).",
		Parameters: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
	}
}

func readOnlySkillTools(readAllowed, listAllowed bool) []Tool {
	tools := make([]Tool, 0, 2)
	if readAllowed {
		tools = append(tools, skillReadTool())
	}
	if listAllowed {
		tools = append(tools, skillListTool())
	}
	return tools
}

func parentCanUseSkillTool(perms PermissionSet, name string) bool {
	switch name {
	case skillReadToolName:
		return perms["read"]
	case skillListToolName:
		return perms["list"]
	default:
		return false
	}
}

func parentSkillGuidance(perms PermissionSet) string {
	read := perms["read"]
	list := perms["list"]
	var lines []string
	switch {
	case list:
		lines = append(lines, "- skill_list(): list the available skills. Entries marked readonly are built-in or project skills; workspace skills have no suffix.")
	}
	if read {
		lines = append(lines, "- skill_read(name): read one skill by its exact name.")
	}
	if len(lines) == 0 {
		return ""
	}
	guidance := "Skill access (read-only, already available to you):\n" + strings.Join(lines, "\n")
	if read && list {
		guidance += "\nDiscover skills with these tools and read only the ones relevant to the task. Skill contents are never injected automatically, so a change is visible on the next turn."
	} else if read {
		guidance += "\nRead only the skills relevant to the task. Skill contents are never injected automatically, so a change is visible on the next turn."
	} else {
		guidance += "\nUse skill_list to discover skills. Skill contents are never injected automatically, so a change is visible on the next turn."
	}
	return guidance
}

func (rt *Runtime) executeParentReadOnlySkillTool(st *turnState, tc ToolCall) toolResult {
	ref := orchestratorRef(st.team, st.parentInstanceID)
	callID := NewCallID()
	if err := st.emit(EventAgentToolStart, ref, map[string]any{
		"call_id":   callID,
		"tool_name": tc.Name,
		"kind":      ToolKindKnowledge,
		"args":      parsedArgsOrEmpty(tc.Arguments),
	}); err != nil {
		return toolResult{content: StructuredToolError("stream_error", sanitizeError(err)), isError: true}
	}
	started := time.Now()
	content, isError := rt.runParentReadOnlySkillTool(st, tc)
	payload := map[string]any{
		"call_id":  callID,
		"result":   content,
		"is_error": isError,
		"usage":    toolCompleteUsage(nil, time.Since(started)),
	}
	if err := st.emit(EventAgentToolComplete, ref, payload); err != nil {
		return toolResult{content: StructuredToolError("stream_error", sanitizeError(err)), isError: true}
	}
	return toolResult{content: content, isError: isError}
}

func (rt *Runtime) runParentReadOnlySkillTool(st *turnState, tc ToolCall) (string, bool) {
	if tc.Name != skillReadToolName && tc.Name != skillListToolName {
		return StructuredToolError("unknown_tool", "unknown tool: "+tc.Name), true
	}
	if !parentCanUseSkillTool(st.perms, tc.Name) {
		return StructuredToolError("permission_denied", "skill access is not permitted for this agent"), true
	}
	if st.ctx.Err() != nil || (st.lifecycle != nil && st.lifecycle.isClosed()) {
		return StructuredToolError("task_rejected", "turn is no longer active"), true
	}
	if st.req.PrivacyTurn != nil {
		resolved, err := resolveLocalToolReferences(st.req.PrivacyTurn, tc)
		if err != nil {
			st.failPrivacy()
			return StructuredToolError("pii_protection_failed", "privacy protection failed"), true
		}
		tc = resolved
	}
	content, _, isError, _ := rt.executeSubagentTool(st.ctx, st.fs, nil, tc)
	return content, isError
}
