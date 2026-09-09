package lab

import (
	"context"
	"encoding/json"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/provider"
)

// Tool names exposed to the agents.
const (
	toolReadFile   = "read_file"
	toolCreateFile = "create_file"
	toolUpdateFile = "update_file"
	toolDeleteFile = "delete_file"
	toolDelegate   = "delegate_task"
)

// fileToolParameters is the JSON-schema parameters shared by the four file tools.
var fileToolParameters = json.RawMessage(`{"type":"object","required":["path"],"properties":{"path":{"type":"string"},"content":{"type":"string"}}}`)

// delegateToolParameters is the JSON-schema parameters for delegate_task.
var delegateToolParameters = json.RawMessage(`{
  "type":"object",
  "required":["description","prompt","subagent_type"],
  "properties":{
    "description":{"type":"string"},
    "prompt":{"type":"string"},
    "subagent_type":{"type":"string"},
    "task_id":{"type":"string","description":"Optional existing running task to receive additional context."},
    "background":{"type":"boolean","default":false}
  }
}`)

// providerToolDef builds a provider.ToolDefinition for a named function.
func providerToolDef(name, desc string, params json.RawMessage) provider.ToolDefinition {
	return provider.ToolDefinition{
		Type: "function",
		Function: provider.ToolFunction{
			Name:        name,
			Description: desc,
			Parameters:  params,
		},
	}
}

// parentTools returns the full parent tool set: the four file tools plus
// delegate_task. The parent is the only agent that can delegate.
func parentTools() []provider.ToolDefinition {
	return []provider.ToolDefinition{
		providerToolDef(toolReadFile, "Read a virtual file for this session.", fileToolParameters),
		providerToolDef(toolCreateFile, "Create a virtual file. Fails if the file already exists.", fileToolParameters),
		providerToolDef(toolUpdateFile, "Update an existing virtual file. Fails if the file does not exist.", fileToolParameters),
		providerToolDef(toolDeleteFile, "Delete a virtual file. Fails if the file does not exist.", fileToolParameters),
		providerToolDef(toolDelegate, "Delegate a bounded task to a subagent. The subagent cannot create other subagents.", delegateToolParameters),
	}
}

// childTools returns the child tool set: the four file tools only. A child never
// receives delegate_task, so it can never create nested subagents.
func childTools() []provider.ToolDefinition {
	return []provider.ToolDefinition{
		providerToolDef(toolReadFile, "Read a virtual file for this session.", fileToolParameters),
		providerToolDef(toolCreateFile, "Create a virtual file. Fails if the file already exists.", fileToolParameters),
		providerToolDef(toolUpdateFile, "Update an existing virtual file. Fails if the file does not exist.", fileToolParameters),
		providerToolDef(toolDeleteFile, "Delete a virtual file. Fails if the file does not exist.", fileToolParameters),
	}
}

// fileToolArgs are the parsed arguments of a file tool call.
type fileToolArgs struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// executeFileTool runs a file tool against the SQLite-backed virtual store,
// returning the structured result text (or structured tool error on failure).
func (s *session) executeFileTool(ctx context.Context, name string, raw json.RawMessage) string {
	var a fileToolArgs
	if err := provider.ParseToolArguments(raw, &a); err != nil {
		return structuredToolError("invalid_args", "invalid tool arguments: "+s.lab.sanitizeError(err))
	}
	st := s.lab.store
	var err error
	switch name {
	case toolReadFile:
		content, e := st.ReadFile(ctx, s.id, a.Path)
		if e != nil {
			text, _ := fileToolError(e)
			return text
		}
		return string(content)
	case toolCreateFile:
		err = st.CreateFile(ctx, s.id, a.Path, []byte(a.Content))
	case toolUpdateFile:
		err = st.UpdateFile(ctx, s.id, a.Path, []byte(a.Content))
	case toolDeleteFile:
		err = st.DeleteFile(ctx, s.id, a.Path)
	}
	if err != nil {
		text, _ := fileToolError(err)
		return text
	}
	return "ok"
}

// delegateArgs are the parsed arguments of a delegate_task call.
type delegateArgs struct {
	Description  string `json:"description"`
	Prompt       string `json:"prompt"`
	SubagentType string `json:"subagent_type"`
	TaskID       string `json:"task_id"`
	Background   bool   `json:"background"`
}

// parseDelegateArgs parses and lightly sanitizes delegate_task arguments.
func parseDelegateArgs(raw json.RawMessage) (delegateArgs, error) {
	var a delegateArgs
	if err := provider.ParseToolArguments(raw, &a); err != nil {
		return a, err
	}
	if a.SubagentType == "" {
		a.SubagentType = "general"
	}
	return a, nil
}
