package orchestrator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
)

var registerArtifactToolParams = map[string]any{
	"type":                 "object",
	"required":             []string{"path"},
	"additionalProperties": false,
	"properties": map[string]any{
		"path":       map[string]any{"type": "string", "description": "Workspace path of the artifact file under /artifact (for example /artifact/report.md)"},
		"name":       map[string]any{"type": "string", "description": "defaults to the file basename"},
		"media_type": map[string]any{"type": "string", "description": "defaults to the type derived from the file extension"},
	},
}

const registerArtifactToolDescription = "Registers a file you created under /artifact as a workspace artifact and emits the agent.artifact event so the client can react to it. Call it after you write the file. The path must be inside /artifact."

func registerArtifactTool() Tool {
	return Tool{
		Kind:        ToolKindServer,
		Name:        "register_artifact",
		Description: registerArtifactToolDescription,
		Parameters:  registerArtifactToolParams,
	}
}

func parseRegisterArtifactArgs(args map[string]any) (string, string, string, error) {
	rawPath, ok := stringArg(args, "path")
	if !ok || strings.TrimSpace(rawPath) == "" {
		return "", "", "", toolErr("artifact_path_invalid", "path is required")
	}
	normalizedPath, err := normalizeArtifactPath(rawPath)
	if err != nil {
		return "", "", "", err
	}

	name, ok := stringArg(args, "name")
	if hasKey(args, "name") && !ok {
		return "", "", "", toolErr("invalid_args", "name must be a string")
	}
	if strings.TrimSpace(name) == "" {
		name = path.Base(normalizedPath)
	}

	mediaType, ok := stringArg(args, "media_type")
	if hasKey(args, "media_type") && !ok {
		return "", "", "", toolErr("invalid_args", "media_type must be a string")
	}
	return normalizedPath, name, artifactMediaType(name, mediaType), nil
}

func normalizeArtifactPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", toolErr("artifact_path_invalid", "path is required")
	}
	normalized := raw
	if !strings.HasPrefix(normalized, "/") {
		normalized = "/" + normalized
	}
	normalized = strings.TrimRight(normalized, "/")
	if normalized == "" {
		return "", toolErr("artifact_path_invalid", "path must be inside /artifact")
	}
	if strings.Contains(normalized, "..") {
		return "", toolErr("artifact_path_invalid", "path must not contain ..")
	}

	cleaned := path.Clean(normalized)
	if cleaned != fakesystem.ArtifactDir && !strings.HasPrefix(cleaned, fakesystem.ArtifactDir+"/") {
		return "", toolErr("artifact_path_invalid", "path must be inside /artifact")
	}
	return cleaned, nil
}

var artifactMediaTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".pdf":  "application/pdf",
	".md":   "text/markdown",
	".txt":  "text/plain",
	".json": "application/json",
	".csv":  "text/csv",
	".html": "text/html",
	".yaml": "application/yaml",
	".yml":  "application/yaml",
	".js":   "text/javascript",
	".ts":   "text/javascript",
	".go":   "text/x-go",
	".php":  "text/x-php",
	".py":   "text/x-python",
	".sql":  "text/sql",
	".xml":  "application/xml",
}

func artifactMediaType(name, provided string) string {
	if provided != "" {
		return provided
	}
	if mediaType, ok := artifactMediaTypes[strings.ToLower(path.Ext(name))]; ok {
		return mediaType
	}
	return "application/octet-stream"
}

func newArtifactID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "art_" + fmt.Sprintf("%032x", time.Now().UnixNano())
	}
	return "art_" + hex.EncodeToString(b[:])
}

func emitRegisterArtifactEvent(st *turnState, agent *AgentRef, artifactID, name, artifactPath, mediaType string, size int64) error {
	return st.emit(EventAgentArtifact, agent, map[string]any{
		"artifact_id": artifactID,
		"name":        name,
		"path":        artifactPath,
		"media_type":  mediaType,
		"size":        size,
	})
}

func emitRegisterArtifactToolStart(st *turnState, agent *AgentRef, callID, rawArgs string) error {
	return st.emit(EventAgentToolStart, agent, map[string]any{
		"call_id":   callID,
		"tool_name": "register_artifact",
		"kind":      ToolKindServer,
		"args":      parsedArgsOrEmpty(rawArgs),
	})
}

func registerArtifactResult(artifactID, name, artifactPath, mediaType string, size int64) string {
	result := struct {
		ArtifactID string `json:"artifact_id"`
		Name       string `json:"name"`
		Path       string `json:"path"`
		MediaType  string `json:"media_type"`
		Size       int64  `json:"size"`
	}{
		ArtifactID: artifactID,
		Name:       name,
		Path:       artifactPath,
		MediaType:  mediaType,
		Size:       size,
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return `{"artifact_id":"","name":"","path":"","media_type":"","size":0}`
	}
	return string(encoded)
}

func registerArtifactErrorContent(err error, fallback string) string {
	code := toolErrCode(err, fallback)
	message := truncateErrMessage(err)
	if message == "" {
		message = fallback
	}
	return StructuredToolError(code, message)
}

func artifactNotFoundContent(artifactPath string, directory bool) string {
	if directory {
		return StructuredToolError("artifact_not_found", "artifact path is a directory: "+artifactPath)
	}
	return StructuredToolError("artifact_not_found", "artifact file not found: "+artifactPath)
}

func artifactStatErrorContent(err error, artifactPath string) string {
	if errors.Is(err, fakesystem.ErrNotFound) {
		return artifactNotFoundContent(artifactPath, false)
	}
	return StructuredToolError("artifact_error", "could not stat artifact: "+truncateErrMessage(err))
}

func registerArtifactEventErrorContent() string {
	return StructuredToolError("artifact_error", "artifact event could not be emitted")
}

func (rt *Runtime) executeParentRegisterArtifactTool(st *turnState, tc ToolCall) toolResult {
	agent := orchestratorRef(st.team, st.parentInstanceID)
	callID := NewCallID()
	if err := emitRegisterArtifactToolStart(st, agent, callID, tc.Arguments); err != nil {
		return toolResult{content: registerArtifactEventErrorContent(), isError: true}
	}

	start := time.Now()
	args, err := ParseToolArguments(tc.Arguments)
	var artifactPath, name, mediaType string
	if err == nil {
		artifactPath, name, mediaType, err = parseRegisterArtifactArgs(args)
	}
	if err != nil {
		content := registerArtifactErrorContent(err, "invalid_args")
		if emitErr := emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, time.Since(start))); emitErr != nil {
			return toolResult{content: content, isError: true}
		}
		return toolResult{content: content, isError: true}
	}
	if st.fs == nil {
		content := StructuredToolError("artifact_error", "filesystem not configured")
		if emitErr := emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, time.Since(start))); emitErr != nil {
			return toolResult{content: content, isError: true}
		}
		return toolResult{content: content, isError: true}
	}

	info, err := st.fs.Stat(st.ctx, artifactPath)
	if err != nil {
		content := artifactStatErrorContent(err, artifactPath)
		if emitErr := emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, time.Since(start))); emitErr != nil {
			return toolResult{content: content, isError: true}
		}
		return toolResult{content: content, isError: true}
	}
	if info.IsDir {
		content := artifactNotFoundContent(artifactPath, true)
		if emitErr := emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, time.Since(start))); emitErr != nil {
			return toolResult{content: content, isError: true}
		}
		return toolResult{content: content, isError: true}
	}

	artifactID := newArtifactID()
	if err := emitRegisterArtifactEvent(st, agent, artifactID, name, artifactPath, mediaType, info.Size); err != nil {
		content := registerArtifactEventErrorContent()
		_ = emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, time.Since(start)))
		return toolResult{content: content, isError: true}
	}
	content := registerArtifactResult(artifactID, name, artifactPath, mediaType, info.Size)
	if err := emitImageToolComplete(st, agent, callID, content, false, imageToolUsage(0, time.Since(start))); err != nil {
		return toolResult{content: registerArtifactEventErrorContent(), isError: true}
	}
	return toolResult{content: content}
}

func (rt *Runtime) executeChildRegisterArtifactTool(ctx context.Context, child *childTask, tc ToolCall) (string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}

	agent := child.agent
	callID := NewCallID()
	if err := emitRegisterArtifactToolStart(child.st, agent, callID, tc.Arguments); err != nil {
		if ctx.Err() != nil {
			return "", false, errChildCancelled
		}
		return "", true, err
	}
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}

	start := time.Now()
	completeError := func(content string) (string, bool, error) {
		if err := emitImageToolComplete(child.st, agent, callID, content, true, imageToolUsage(0, time.Since(start))); err != nil {
			if ctx.Err() != nil {
				return "", false, errChildCancelled
			}
			return "", true, err
		}
		return content, true, nil
	}

	args, err := ParseToolArguments(tc.Arguments)
	if err != nil {
		return completeError(registerArtifactErrorContent(err, "invalid_args"))
	}
	artifactPath, name, mediaType, err := parseRegisterArtifactArgs(args)
	if err != nil {
		return completeError(registerArtifactErrorContent(err, "invalid_args"))
	}
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}
	if child.st.fs == nil {
		return completeError(StructuredToolError("artifact_error", "filesystem not configured"))
	}

	info, err := child.st.fs.Stat(ctx, artifactPath)
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}
	if err != nil {
		return completeError(artifactStatErrorContent(err, artifactPath))
	}
	if info.IsDir {
		return completeError(artifactNotFoundContent(artifactPath, true))
	}

	artifactID := newArtifactID()
	if err := emitRegisterArtifactEvent(child.st, agent, artifactID, name, artifactPath, mediaType, info.Size); err != nil {
		if ctx.Err() != nil {
			return "", false, errChildCancelled
		}
		return "", true, err
	}
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}
	content := registerArtifactResult(artifactID, name, artifactPath, mediaType, info.Size)
	if err := emitImageToolComplete(child.st, agent, callID, content, false, imageToolUsage(0, time.Since(start))); err != nil {
		if ctx.Err() != nil {
			return "", false, errChildCancelled
		}
		return "", true, err
	}
	return content, false, nil
}
