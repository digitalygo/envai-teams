package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"path"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

const deleteArtifactToolName = "delete_artifact"

func isArtifactDescendant(p string) bool {
	return fakesystem.IsArtifactDescendant(p)
}

func cleanArtifactPath(raw string) (string, error) {
	if !fakesystem.IsArtifactDescendant(raw) {
		return "", toolErr("artifact_path_invalid", "path must identify a file inside /artifact")
	}
	return path.Clean(raw), nil
}

func deleteArtifactArguments(raw string) (string, error) {
	args, err := parseStrictCronObject(raw)
	if err != nil {
		return "", toolErr("invalid_args", "Expected a JSON object")
	}
	for key, value := range args {
		if key != "path" {
			return "", toolErr("invalid_args", "Unknown artifact argument")
		}
		if _, ok := value.(string); !ok {
			return "", toolErr("invalid_args", "Artifact arguments must be strings")
		}
	}
	p, _ := args["path"].(string)
	return cleanArtifactPath(p)
}

func artifactMutationID(scope, canonicalPath, fileID string) string {
	digest := sha256.Sum256([]byte(scope + "\x00" + canonicalPath + "\x00" + fileID))
	return "art_" + hex.EncodeToString(digest[:16])
}

func mutationPayload(scope string, receipt fakesystem.MutationReceipt, expectedPath string, allowedKinds ...string) (map[string]any, bool) {
	allowed := false
	for _, kind := range allowedKinds {
		if receipt.Kind == kind {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, false
	}
	if receipt.Path != expectedPath || !isArtifactDescendant(receipt.Path) || !fakesystem.ValidFileIdentity(receipt.FileID) {
		return nil, false
	}
	return map[string]any{"artifact_id": artifactMutationID(scope, receipt.Path, receipt.FileID), "path": receipt.Path, "operation": receipt.Kind}, true
}

func artifactScope(st *turnState) (string, bool) {
	if st.req.ProjectID == "" || st.req.WorkspaceID == "" {
		return "", false
	}
	return st.req.ProjectID + "\x00" + st.req.WorkspaceID, true
}

func registerArtifactTool() Tool {
	return Tool{Kind: ToolKindServer, Name: "register_artifact", Description: "Registers an existing workspace file under /artifact and emits its path to the client. Does not copy generated media or change retention.", Parameters: map[string]any{
		"type": "object", "required": []string{"path"}, "additionalProperties": false,
		"properties": map[string]any{"path": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"}, "media_type": map[string]any{"type": "string"}},
	}}
}

func artifactArguments(raw string) (string, string, string, error) {
	args, err := parseStrictCronObject(raw)
	if err != nil {
		return "", "", "", toolErr("invalid_args", "Expected a JSON object")
	}
	for key, value := range args {
		if key != "path" && key != "name" && key != "media_type" {
			return "", "", "", toolErr("invalid_args", "Unknown artifact argument")
		}
		if _, ok := value.(string); !ok {
			return "", "", "", toolErr("invalid_args", "Artifact arguments must be strings")
		}
	}
	rawPath, _ := args["path"].(string)
	p, err := cleanArtifactPath(rawPath)
	if err != nil {
		return "", "", "", err
	}
	name, _ := args["name"].(string)
	if name == "" {
		name = path.Base(p)
	}
	if strings.ContainsAny(name, "/\\\x00\r\n") || name == "." || name == ".." {
		return "", "", "", toolErr("invalid_args", "name must be a file name")
	}
	mediaType, _ := args["media_type"].(string)
	if mediaType == "" {
		mediaType = mime.TypeByExtension(strings.ToLower(path.Ext(name)))
		if mediaType == "" {
			mediaType = "application/octet-stream"
		}
	}
	if parsed, _, err := mime.ParseMediaType(mediaType); err != nil || !strings.Contains(parsed, "/") {
		return "", "", "", toolErr("invalid_args", "Invalid media_type")
	}
	return p, name, mediaType, nil
}

func artifactPayload(ctx context.Context, fs fakesystem.Filesystem, raw, scope string) (map[string]any, error) {
	p, name, mediaType, err := artifactArguments(raw)
	if err != nil {
		return nil, err
	}
	if fs == nil {
		return nil, toolErr("artifact_unavailable", "Filesystem is not configured")
	}
	info, err := fs.Stat(ctx, p)
	if err != nil {
		if errors.Is(err, fakesystem.ErrNotFound) {
			return nil, toolErr("artifact_not_found", "Artifact file does not exist")
		}
		return nil, toolErr("artifact_error", "Could not inspect artifact file")
	}
	if info.IsDir || info.Size < 0 {
		return nil, toolErr("artifact_not_found", "Artifact must be a file")
	}
	digest := sha256.Sum256([]byte(scope + "\x00" + p))
	return map[string]any{"artifact_id": "art_" + hex.EncodeToString(digest[:16]), "path": p, "name": name, "media_type": mediaType, "size": info.Size}, nil
}

func runRegisterArtifact(ctx context.Context, st *turnState, agent *AgentRef, tc ToolCall, allowed bool) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", true, err
	}
	callID := NewCallID()
	started := time.Now()
	if err := st.emit(EventAgentToolStart, agent, map[string]any{"call_id": callID, "tool_name": "register_artifact", "kind": ToolKindServer, "args": parsedArgsOrEmpty(tc.Arguments)}); err != nil {
		return "", true, err
	}
	var payload map[string]any
	var err error
	if !allowed {
		err = toolErr("permission_denied", "register_artifact is not permitted for this agent")
	} else {
		payload, err = artifactPayload(ctx, st.fs, tc.Arguments, st.req.ProjectID+"\x00"+st.req.WorkspaceID)
	}
	if ctx.Err() != nil {
		return "", true, ctx.Err()
	}
	content := ""
	failed := err != nil
	if failed {
		content = StructuredToolError(toolErrCode(err, "artifact_error"), err.Error())
	} else {
		if err = st.emit(EventAgentArtifact, agent, payload); err != nil {
			return "", true, err
		}
		encoded, _ := json.Marshal(payload)
		content = string(encoded)
	}
	content, failed = projectServerToolOutput(ctx, st, tc, content, failed)
	err = st.emit(EventAgentToolComplete, agent, map[string]any{"call_id": callID, "result": content, "is_error": failed, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0, "cost_usd": 0, "duration_ms": time.Since(started).Milliseconds()}})
	return content, failed, err
}

func (rt *Runtime) executeParentRegisterArtifactTool(st *turnState, tc ToolCall) toolResult {
	content, failed, err := runRegisterArtifact(st.ctx, st, orchestratorRef(st.team, st.parentInstanceID), tc, st.perms["register_artifact"])
	if err != nil {
		return toolResult{content: StructuredToolError("artifact_error", "Artifact event could not be emitted"), isError: true}
	}
	return toolResult{content: content, isError: failed}
}

func (rt *Runtime) executeChildRegisterArtifactTool(ctx context.Context, child *childTask, tc ToolCall) (string, bool, error) {
	return runRegisterArtifact(ctx, child.st, child.agent, tc, child.derived.Allowed("register_artifact"))
}

func mapDeleteError(err error) error {
	switch {
	case errors.Is(err, fakesystem.ErrNotFound):
		return toolErr("artifact_not_found", "Artifact file does not exist")
	case errors.Is(err, fakesystem.ErrNotADirectory):
		return toolErr("artifact_not_found", "Artifact must be a file")
	default:
		return toolErr("artifact_error", "Could not delete artifact file")
	}
}

func deleteArtifactPayload(ctx context.Context, st *turnState, raw string) (map[string]any, error) {
	p, err := deleteArtifactArguments(raw)
	if err != nil {
		return nil, err
	}
	scope, ok := artifactScope(st)
	if !ok {
		return nil, toolErr("artifact_error", "Could not delete artifact file")
	}
	if st.fs == nil {
		return nil, toolErr("artifact_unavailable", "Filesystem is not configured")
	}
	mutating, ok := st.fs.(fakesystem.MutationFilesystem)
	if !ok {
		return nil, toolErr("artifact_error", "Could not delete artifact file")
	}
	receipt, err := mutating.DeleteFile(ctx, p)
	if err != nil {
		return nil, mapDeleteError(err)
	}
	payload, ok := mutationPayload(scope, receipt, p, "deleted")
	if !ok {
		return nil, toolErr("artifact_error", "Could not delete artifact file")
	}
	return payload, nil
}

func runDeleteArtifact(ctx context.Context, st *turnState, agent *AgentRef, tc ToolCall, allowed bool) (string, bool, error) {
	return runDeleteArtifactToTarget(ctx, st, agent, tc, tc, allowed)
}

func runDeleteArtifactToTarget(ctx context.Context, st *turnState, agent *AgentRef, public, internal ToolCall, allowed bool) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", true, err
	}
	callID := NewCallID()
	started := time.Now()
	if err := st.emit(EventAgentToolStart, agent, map[string]any{"call_id": callID, "tool_name": deleteWorkspaceFileToolName, "kind": ToolKindKnowledge, "args": parsedArgsOrEmpty(public.Arguments)}); err != nil {
		return "", true, err
	}
	var payload map[string]any
	var err error
	if !allowed {
		err = toolErr("permission_denied", deleteWorkspaceFileToolName+" is not permitted for this artifact")
	} else {
		publicTarget, ok := artifactWriteTarget(public)
		publicPath, valid := publicArtifactWritePath(publicTarget)
		if !ok || !valid {
			err = toolErr("artifact_path_invalid", "path must identify a file inside /artifact")
		} else {
			payload, err = deleteArtifactPayload(ctx, st, internal.Arguments)
			if err == nil {
				payload["path"] = publicPath
			}
		}
	}
	if ctx.Err() != nil {
		return "", true, ctx.Err()
	}
	content := ""
	failed := err != nil
	if failed {
		content = StructuredToolError(toolErrCode(err, "artifact_error"), err.Error())
	} else if err = st.emit(EventAgentArtifactMutation, agent, payload); err != nil {
		return "", true, err
	}
	content, failed = projectServerToolOutput(ctx, st, public, content, failed)
	err = st.emit(EventAgentToolComplete, agent, map[string]any{"call_id": callID, "result": content, "is_error": failed, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0, "cost_usd": 0, "duration_ms": time.Since(started).Milliseconds()}})
	return content, failed, err
}

func deleteArtifactAllowed(derived subagent.PermissionSet, def AgentDefinition) bool {
	if !derived.Allowed("write") {
		return false
	}
	if v, ok := derived[deleteArtifactToolName]; ok && !v {
		return false
	}
	if v, ok := def.Permissions[deleteArtifactToolName]; ok && !v {
		return false
	}
	return true
}

func isArtifactDeleteCall(tc ToolCall) bool {
	if tc.Name != deleteWorkspaceFileToolName {
		return false
	}
	p, ok := artifactWriteTarget(tc)
	if !ok {
		return false
	}
	_, err := cleanArtifactPath(p)
	return err == nil
}

func artifactWriteError(p string, err error) string {
	switch {
	case errors.Is(err, fakesystem.ErrInvalidMutationReceipt):
		return "write_file: " + p + ": invalid mutation receipt"
	case errors.Is(err, fakesystem.ErrNotFound), errors.Is(err, fakesystem.ErrNotADirectory), errors.Is(err, fakesystem.ErrReadOnly), errors.Is(err, fakesystem.ErrInvalidPath):
		return writeFileError(p, err)
	default:
		return "write_file: " + p + ": filesystem error"
	}
}

func isArtifactWriteCall(tc ToolCall) bool {
	if tc.Name != "write" {
		return false
	}
	args, err := ParseToolArguments(tc.Arguments)
	if err != nil {
		return false
	}
	p, ok := stringArg(args, "path")
	if !ok || p == "" {
		return false
	}
	if _, ok := stringArg(args, "content"); !ok {
		return false
	}
	_, err = cleanArtifactPath(p)
	return err == nil
}

func publicArtifactWritePath(masked string) (string, bool) {
	if masked == "" {
		return "", false
	}
	if cleaned, err := cleanArtifactPath(masked); err == nil {
		return cleaned, true
	}
	base := path.Base(path.Clean(masked))
	if base == "." || base == ".." || base == "/" || strings.ContainsAny(base, "\\\x00\r\n") {
		return "", false
	}
	return "/artifact/" + base, true
}

func artifactWriteTarget(call ToolCall) (string, bool) {
	args, err := ParseToolArguments(call.Arguments)
	if err != nil {
		return "", false
	}
	p, ok := stringArg(args, "path")
	if !ok || p == "" {
		return "", false
	}
	return p, true
}

func runArtifactWrite(ctx context.Context, st *turnState, agent *AgentRef, tc ToolCall, allowed bool) (string, bool, error) {
	return runArtifactWriteToTarget(ctx, st, agent, tc, tc, allowed)
}

func runArtifactWriteToTarget(ctx context.Context, st *turnState, agent *AgentRef, tc, internal ToolCall, allowed bool) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", true, err
	}
	callID := NewCallID()
	started := time.Now()
	if err := st.emit(EventAgentToolStart, agent, map[string]any{"call_id": callID, "tool_name": "write", "kind": ToolKindKnowledge, "args": parsedArgsOrEmpty(tc.Arguments)}); err != nil {
		return "", true, err
	}
	args, parseErr := ParseToolArguments(tc.Arguments)
	content := ""
	failed := false
	var writeErr error
	var receipt fakesystem.MutationReceipt
	var present bool
	var p string
	var target string
	var publicPath string
	if parseErr != nil {
		content = StructuredToolError("invalid_args", ErrInvalidArgsMessage)
		failed = true
	} else if !allowed {
		content = StructuredToolError("permission_denied", "write is not permitted for this agent")
		failed = true
	} else {
		var ok bool
		p, ok = stringArg(args, "path")
		if !ok || p == "" {
			content = StructuredToolError("invalid_args", "path is required")
			failed = true
		} else if st.fs == nil {
			content = StructuredToolError("filesystem_error", "filesystem not configured")
			failed = true
		} else if data, ok := stringArg(args, "content"); !ok {
			content = StructuredToolError("invalid_args", "content is required")
			failed = true
		} else if target, ok = artifactWriteTarget(internal); !ok {
			content = StructuredToolError("invalid_args", "path is required")
			failed = true
		} else if publicPath, ok = publicArtifactWritePath(p); !ok {
			content = StructuredToolError("artifact_path_invalid", "path must identify a file inside /artifact")
			failed = true
		} else if mutating, ok := st.fs.(fakesystem.MutationFilesystem); ok {
			receipt, present, writeErr = mutating.WriteWithReceipt(ctx, target, []byte(data))
			content = ""
			failed = writeErr != nil
			if failed {
				content = artifactWriteError(p, writeErr)
			}
		} else if err := st.fs.Write(ctx, target, []byte(data)); err != nil {
			content = artifactWriteError(p, err)
			failed = true
		}
	}
	if ctx.Err() != nil {
		return "", true, ctx.Err()
	}
	if !failed && present {
		if scope, ok := artifactScope(st); ok {
			payload, valid := mutationPayload(scope, receipt, path.Clean(target), "created", "updated")
			if !valid {
				content = artifactWriteError(p, fakesystem.ErrInvalidMutationReceipt)
				failed = true
			} else {
				payload["path"] = publicPath
				if err := st.emit(EventAgentArtifactMutation, agent, payload); err != nil {
					return "", true, err
				}
			}
		}
	}
	content, failed = projectServerToolOutput(ctx, st, tc, content, failed)
	err := st.emit(EventAgentToolComplete, agent, map[string]any{"call_id": callID, "result": content, "is_error": failed, "usage": map[string]any{"input_tokens": 0, "output_tokens": 0, "cost_usd": 0, "duration_ms": time.Since(started).Milliseconds()}})
	return content, failed, err
}

func (rt *Runtime) executeChildArtifactWriteTool(ctx context.Context, child *childTask, tc, internal ToolCall) (string, bool, error) {
	return runArtifactWriteToTarget(ctx, child.st, child.agent, tc, internal, child.derived.Allowed("write"))
}
