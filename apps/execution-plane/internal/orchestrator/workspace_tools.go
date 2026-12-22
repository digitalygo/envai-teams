package orchestrator

import (
	"context"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

const deleteWorkspaceFileToolName = "delete_file"

func workspaceFileTools(derived subagent.PermissionSet) []Tool {
	var tools []Tool
	if derived.Allowed("read") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "read",
			Description: "Reads a file from the workspace filesystem.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Absolute path of the file to read"},
				},
			},
		})
	}
	if derived.Allowed("list") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "list",
			Description: "Lists the files in a directory of the workspace filesystem.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Absolute path of the directory to list"},
				},
			},
		})
	}
	if derived.Allowed("stat") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "stat",
			Description: "Shows information about a file or directory of the workspace filesystem.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Absolute path of the file or directory"},
				},
			},
		})
	}
	if derived.Allowed("write") {
		tools = append(tools, Tool{
			Kind:        ToolKindKnowledge,
			Name:        "write",
			Description: "Writes a file to the workspace filesystem.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []string{"path", "content"},
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Absolute path of the file to write"},
					"content": map[string]any{"type": "string", "description": "File content"},
				},
			},
		})
	}
	if allowedWorkspaceFileTool(derived, deleteWorkspaceFileToolName) {
		tools = append(tools, Tool{Kind: ToolKindKnowledge, Name: deleteWorkspaceFileToolName,
			Description: "Deletes one file in the workspace filesystem, including files under /artifact. Directories and managed Wiki files are not supported. Use only for a deletion the user authorized.",
			Parameters: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"path"},
				"properties": map[string]any{"path": map[string]any{"type": "string", "description": "Absolute workspace path of the file to delete"}}}})
	}
	return tools
}

func allowedWorkspaceFileTool(perms subagent.PermissionSet, name string) bool {
	if name == deleteWorkspaceFileToolName {
		allowed, set := perms[name]
		return perms.Allowed("write") && (!set || allowed)
	}
	return perms.Allowed(name)
}

func (st *turnState) parentWorkspacePermissions() subagent.PermissionSet {
	permissions := make(subagent.PermissionSet, len(st.perms)+4)
	for name, allowed := range st.perms {
		permissions[name] = allowed
	}
	if st.fs == nil {
		return permissions
	}
	for _, name := range []string{"read", "list", "stat", "write"} {
		if _, set := permissions[name]; !set {
			permissions[name] = true
		}
	}
	return permissions
}

func (st *turnState) parentCanWriteSkills() bool {
	allowed, set := st.perms["write_skills"]
	return !set || allowed
}

func removeWorkspaceFile(ctx context.Context, fs fakesystem.Filesystem, args map[string]any, canWriteSkills bool) (string, bool) {
	p, ok := stringArg(args, "path")
	if !ok || p == "" {
		return StructuredToolError("invalid_args", "path is required"), true
	}
	if fs == nil {
		return StructuredToolError("filesystem_error", "filesystem not configured"), true
	}
	if denied, blocked := workspaceSkillWriteDenied(p, canWriteSkills); blocked {
		return denied, true
	}
	if err := fakesystem.RemoveWorkspaceFile(ctx, fs, p); err != nil {
		return StructuredToolError(mapFsError(err), err.Error()), true
	}
	return "", false
}
