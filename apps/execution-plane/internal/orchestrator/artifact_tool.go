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
)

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
	p, _ := args["path"].(string)
	if !strings.HasPrefix(p, "/artifact/") || strings.ContainsAny(p, "\\\x00\r\n") {
		return "", "", "", toolErr("artifact_path_invalid", "path must identify a file inside /artifact")
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == ".." {
			return "", "", "", toolErr("artifact_path_invalid", "Path traversal is not permitted")
		}
	}
	p = path.Clean(p)
	if !strings.HasPrefix(p, "/artifact/") {
		return "", "", "", toolErr("artifact_path_invalid", "path must identify a file inside /artifact")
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
