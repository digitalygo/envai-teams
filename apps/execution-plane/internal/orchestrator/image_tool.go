package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/imagegen"
)

type ImageGenerator interface {
	Generate(context.Context, string, imagegen.Request) (imagegen.Result, error)
}

func (rt *Runtime) SetImageGenerator(generator ImageGenerator) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.images = generator
}

func (rt *Runtime) imageGenerator() ImageGenerator {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.images
}

func generateImageTool() Tool {
	return Tool{Kind: ToolKindServer, Name: "generate_image", Description: "Generate an image using a canonical platform image model. Returns a generation reference valid until expires_at, not a permanent workspace file. The client resolves artifacts using the authenticated image generation status API.", Parameters: map[string]any{
		"type": "object", "required": []string{"model", "prompt"}, "additionalProperties": false,
		"properties": map[string]any{
			"model":        map[string]any{"type": "string"},
			"prompt":       map[string]any{"type": "string", "minLength": 1, "maxLength": 5000},
			"aspect_ratio": map[string]any{"type": "string"},
			"resolution":   map[string]any{"type": "string"},
			"format":       map[string]any{"type": "string", "enum": []string{"png", "jpeg", "webp"}},
			"quality":      map[string]any{"type": "integer"},
			"dimensions":   map[string]any{"type": "object", "required": []string{"width", "height"}, "additionalProperties": false, "properties": map[string]any{"width": map[string]any{"type": "integer", "minimum": 1}, "height": map[string]any{"type": "integer", "minimum": 1}}},
		},
	}}
}

func parseImageToolCall(raw string) (imagegen.Request, error) {
	args, err := parseStrictCronObject(raw)
	if err != nil {
		return imagegen.Request{}, err
	}
	for name := range args {
		switch name {
		case "model", "prompt", "aspect_ratio", "resolution", "format", "quality", "dimensions":
		default:
			return imagegen.Request{}, errors.New("unknown image argument")
		}
	}
	var parameters struct {
		Model       string               `json:"model"`
		Prompt      string               `json:"prompt"`
		AspectRatio string               `json:"aspect_ratio"`
		Resolution  string               `json:"resolution"`
		Format      string               `json:"format"`
		Quality     int                  `json:"quality"`
		Dimensions  *imagegen.Dimensions `json:"dimensions"`
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parameters); err != nil {
		return imagegen.Request{}, err
	}
	if strings.TrimSpace(parameters.Model) == "" || strings.TrimSpace(parameters.Prompt) == "" {
		return imagegen.Request{}, errors.New("model and prompt required")
	}
	return imagegen.Request{Model: parameters.Model, Prompt: parameters.Prompt, AspectRatio: parameters.AspectRatio, Resolution: parameters.Resolution, Format: parameters.Format, Quality: parameters.Quality, Dimensions: parameters.Dimensions}, nil
}

func (rt *Runtime) executeParentImageTool(st *turnState, tc ToolCall) toolResult {
	return rt.executeImageTool(st.ctx, st, orchestratorRef(st.team, st.parentInstanceID), st.team.Orchestrator, st.perms, tc)
}

func (rt *Runtime) executeChildImageTool(ctx context.Context, child *childTask, tc ToolCall) (string, bool, error) {
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}
	result := rt.executeImageTool(ctx, child.st, child.agent, child.member.Agent, PermissionSet(child.derived), tc)
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}
	return result.content, result.isError, nil
}

func (rt *Runtime) executeImageTool(ctx context.Context, st *turnState, ref *AgentRef, agent AgentDefinition, permissions PermissionSet, tc ToolCall) toolResult {
	callID := NewCallID()
	started := time.Now()
	if err := st.emit(EventAgentToolStart, ref, map[string]any{"call_id": callID, "tool_name": "generate_image", "kind": ToolKindServer, "args": map[string]any{}}); err != nil {
		return toolResult{content: StructuredToolError("stream_error", "image tool event unavailable"), isError: true}
	}
	finish := func(content string, failed bool) toolResult {
		content, failed = projectServerToolOutput(ctx, st, tc, content, failed)
		if err := st.emit(EventAgentToolComplete, ref, map[string]any{"call_id": callID, "result": content, "is_error": failed, "usage": toolCompleteUsage(map[string]any{"cost_usd": nil}, time.Since(started))}); err != nil {
			return toolResult{content: StructuredToolError("stream_error", "image tool event unavailable"), isError: true}
		}
		return toolResult{content: content, isError: failed}
	}
	if !permissions["generate_image"] || !assignedNativeTool(agent, "generate_image") {
		return finish(StructuredToolError("permission_denied", "generate_image is not enabled for this agent"), true)
	}
	request, err := parseImageToolCall(tc.Arguments)
	if err != nil {
		return finish(StructuredToolError("invalid_args", "image arguments are invalid"), true)
	}
	generator := rt.imageGenerator()
	if generator == nil {
		return finish(StructuredToolError("image_generation_unavailable", "image service is not configured"), true)
	}
	if err := st.reauthorizeAdmission(); err != nil {
		return finish(StructuredToolError("authorization_revoked", "turn authorization is no longer active"), true)
	}
	request.ProjectID, request.APIKeyID, request.TurnID = st.req.ProjectID, st.req.APIKeyID, st.turnID
	request.AgentInstanceID, request.CallID = ref.InstanceID, tc.ID
	result, err := generator.Generate(ctx, auth.ForwardedBearer(ctx, st.req.ProjectID, st.req.APIKeyID), request)
	if ctx.Err() != nil {
		return toolResult{content: StructuredToolError("cancelled", "Image wait cancelled; an accepted generation may still complete."), isError: true}
	}
	if err != nil {
		var accepted *imagegen.AcceptedError
		if errors.As(err, &accepted) {
			status := "pending_or_unknown"
			if errors.Is(err, imagegen.ErrFailed) {
				status = "failed"
			}
			if errors.Is(err, imagegen.ErrExpired) {
				status = "expired_or_unavailable"
			}
			content, _ := json.Marshal(map[string]any{"generation_id": accepted.GenerationID, "expires_at": accepted.ExpiresAt, "status": status, "message": "Generation was accepted. Check its status through the authenticated images API; do not submit another generation to retry this wait."})
			return finish(string(content), false)
		}
		return finish(StructuredToolError("image_generation_error", "Image generation could not be confirmed. Do not retry blindly: a submission may already have been accepted."), true)
	}
	for _, artifact := range result.Artifacts {
		if err := st.emit(EventAgentArtifact, ref, map[string]any{"artifact_id": artifact.ID, "name": artifact.Name, "media_type": artifact.MediaType, "size": artifact.Size, "generation_id": result.GenerationID, "expires_at": result.ExpiresAt}); err != nil {
			return finish(StructuredToolError("stream_error", "image artifact event unavailable"), true)
		}
	}
	content, _ := json.Marshal(map[string]any{"generation_id": result.GenerationID, "status": "succeeded", "expires_at": result.ExpiresAt})
	return finish(string(content), false)
}
