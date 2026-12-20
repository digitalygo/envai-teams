package orchestrator

import "time"

const skillReadToolName = "skill_read"

func skillReadTool() Tool {
	return Tool{
		Kind:        ToolKindKnowledge,
		Name:        skillReadToolName,
		Description: "Reads the complete Markdown of one skill by its exact title from Available skills.",
		Parameters: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"title"},
			"properties": map[string]any{
				"title": map[string]any{"type": "string", "description": "Exact skill title shown in Available skills"},
			},
		},
	}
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
	if tc.Name != skillReadToolName {
		return StructuredToolError("unknown_tool", "unknown tool: "+tc.Name), true
	}
	if !st.perms["read"] {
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
