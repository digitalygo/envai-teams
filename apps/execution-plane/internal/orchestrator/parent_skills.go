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

func (rt *Runtime) executeParentWorkspaceTool(st *turnState, tc ToolCall) toolResult {
	ref := orchestratorRef(st.team, st.parentInstanceID)
	if (tc.Name == "write" || tc.Name == deleteWorkspaceFileToolName) && st.ctx.Err() == nil && (st.lifecycle == nil || !st.lifecycle.isClosed()) && allowedWorkspaceFileTool(st.parentWorkspacePermissions(), tc.Name) {
		internal := tc
		if st.req.PrivacyTurn != nil {
			resolved, err := resolveLocalToolReferences(st.req.PrivacyTurn, tc)
			if err != nil {
				st.failPrivacy()
				return toolResult{content: StructuredToolError("pii_protection_failed", "privacy protection failed"), isError: true}
			}
			internal = resolved
		}
		if isArtifactWriteCall(internal) || isArtifactDeleteCall(internal) {
			var content string
			var failed bool
			var err error
			if tc.Name == deleteWorkspaceFileToolName {
				content, failed, err = runDeleteArtifactToTarget(st.ctx, st, ref, tc, internal, deleteArtifactAllowed(st.parentWorkspacePermissions(), st.team.Orchestrator))
			} else {
				content, failed, err = runArtifactWriteToTarget(st.ctx, st, ref, tc, internal, true)
			}
			if err != nil {
				return toolResult{content: StructuredToolError("stream_error", sanitizeError(err)), isError: true}
			}
			return toolResult{content: content, isError: failed}
		}
	}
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
	content, isError := rt.runParentWorkspaceTool(st, tc)
	content, isError = projectServerToolOutput(st.ctx, st, tc, content, isError)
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

func (rt *Runtime) runParentWorkspaceTool(st *turnState, tc ToolCall) (string, bool) {
	permission := tc.Name
	switch tc.Name {
	case skillReadToolName:
		permission = "read"
	case "read", "list", "stat", "write", deleteWorkspaceFileToolName:
	default:
		return StructuredToolError("unknown_tool", "unknown tool: "+tc.Name), true
	}
	if !allowedWorkspaceFileTool(st.parentWorkspacePermissions(), permission) {
		return StructuredToolError("permission_denied", "tool is not permitted for this agent"), true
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
	if blockedProtectedWikiPath(st.team.Orchestrator, tc) {
		return StructuredToolError("protected_wiki_required", "use the approved protected Wiki read tool"), true
	}
	content, _, isError, _ := rt.executeAgentTool(st.ctx, st.fs, nil, tc, st.parentCanWriteSkills())
	return content, isError
}
