package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/imagegen"
)

var generateImageToolParams = map[string]any{
	"type":                 "object",
	"required":             []string{"prompt"},
	"additionalProperties": false,
	"properties": map[string]any{
		"model":        map[string]any{"type": "string", "description": "Platform image model id from the image model catalog. Optional: when omitted the default model is used. Unknown ids are rejected with the list of valid models."},
		"prompt":       map[string]any{"type": "string"},
		"aspect_ratio": map[string]any{"type": "string"},
		"width":        map[string]any{"type": "integer"},
		"height":       map[string]any{"type": "integer"},
		"resolution":   map[string]any{"type": "string"},
		"format":       map[string]any{"type": "string"},
		"quality":      map[string]any{"type": "integer"},
		"output_name":  map[string]any{"type": "string"},
	},
}

const generateImageToolDescription = "Generates an image via the platform image service, waits for completion and stores it under /artifact (the tool result contains the artifact paths). model is optional; pass a valid platform image model id or omit it to use the default."

func generateImageTool() Tool {
	return Tool{
		Kind:        ToolKindServer,
		Name:        "generate_image",
		Description: generateImageToolDescription,
		Parameters:  generateImageToolParams,
	}
}

type imageGenerator interface {
	Generate(context.Context, string, imagegen.Request, fakesystem.Filesystem) (imagegen.Result, error)
}

func parseImageRequest(args map[string]any) (imagegen.Request, error) {
	prompt, ok := stringArg(args, "prompt")
	if !ok || strings.TrimSpace(prompt) == "" {
		return imagegen.Request{}, errors.New("prompt is required")
	}

	req := imagegen.Request{Prompt: prompt}
	if err := optionalImageString(args, "model", &req.Model); err != nil {
		return imagegen.Request{}, err
	}
	if err := optionalImageString(args, "aspect_ratio", &req.AspectRatio); err != nil {
		return imagegen.Request{}, err
	}
	if err := optionalImageInt(args, "width", &req.Width); err != nil {
		return imagegen.Request{}, err
	}
	if err := optionalImageInt(args, "height", &req.Height); err != nil {
		return imagegen.Request{}, err
	}
	if err := optionalImageString(args, "resolution", &req.Resolution); err != nil {
		return imagegen.Request{}, err
	}
	if err := optionalImageString(args, "format", &req.Format); err != nil {
		return imagegen.Request{}, err
	}
	if err := optionalImageInt(args, "quality", &req.Quality); err != nil {
		return imagegen.Request{}, err
	}
	if err := optionalImageString(args, "output_name", &req.OutputName); err != nil {
		return imagegen.Request{}, err
	}
	return req, nil
}

func optionalImageString(args map[string]any, key string, target *string) error {
	value, ok := args[key]
	if !ok {
		return nil
	}
	stringValue, ok := value.(string)
	if !ok {
		return fmt.Errorf("%s must be a string", key)
	}
	*target = stringValue
	return nil
}

func optionalImageInt(args map[string]any, key string, target *int) error {
	if !hasKey(args, key) {
		return nil
	}
	value, ok := intArg(args, key)
	if !ok {
		return fmt.Errorf("%s must be an integer", key)
	}
	*target = value
	return nil
}

func parseImageToolCall(raw string) (imagegen.Request, error) {
	args, err := ParseToolArguments(raw)
	if err != nil {
		return imagegen.Request{}, err
	}
	return parseImageRequest(args)
}

func imageScopeForParent(st *turnState, callID string) imagegen.Request {
	return imagegen.Request{
		UserID:          st.req.UserID,
		WorkspaceID:     st.req.WorkspaceID,
		ChatID:          st.req.ChatID,
		TurnID:          st.turnID,
		AgentInstanceID: st.parentInstanceID,
		AgentName:       st.team.Orchestrator.Name,
		CallID:          callID,
	}
}

func imageScopeForChild(child *childTask, callID string) imagegen.Request {
	return imagegen.Request{
		UserID:          child.st.req.UserID,
		WorkspaceID:     child.st.req.WorkspaceID,
		ChatID:          child.st.req.ChatID,
		TurnID:          child.st.turnID,
		AgentInstanceID: child.completion.InstanceID,
		AgentName:       child.member.Agent.Name,
		CallID:          callID,
	}
}

func imageRequestWithScope(req, scope imagegen.Request) imagegen.Request {
	req.UserID = scope.UserID
	req.WorkspaceID = scope.WorkspaceID
	req.ChatID = scope.ChatID
	req.TurnID = scope.TurnID
	req.AgentInstanceID = scope.AgentInstanceID
	req.AgentName = scope.AgentName
	req.CallID = scope.CallID
	req.ATPCallID = scope.ATPCallID
	return req
}

func renderImageResult(res imagegen.Result) string {
	encoded, err := json.Marshal(res)
	if err == nil {
		return string(encoded)
	}
	fallback, fallbackErr := json.Marshal(struct {
		GenerationID string `json:"generation_id"`
	}{GenerationID: res.GenerationID})
	if fallbackErr == nil {
		return string(fallback)
	}
	return `{"generation_id":""}`
}

func imageToolErrorContent(err error) string {
	if err == nil {
		return StructuredToolError("image_generation_error", "image generation error")
	}

	var timeoutErr *imagegen.ImageGenerationTimeoutError
	if errors.As(err, &timeoutErr) && timeoutErr != nil {
		return StructuredToolError("image_generation_timeout", imageGenerationErrorMessage("image generation timed out", timeoutErr.GenerationID))
	}
	var pendingErr *imagegen.PendingLimitError
	if errors.As(err, &pendingErr) && pendingErr != nil {
		return StructuredToolError("image_generation_limit", "image generation pending limit exceeded")
	}
	var generationErr *imagegen.GenerationError
	if errors.As(err, &generationErr) && generationErr != nil {
		message := "image generation failed"
		if status := strings.TrimSpace(generationErr.Status); status != "" {
			message += " (status=" + status + ")"
		}
		return StructuredToolError("image_generation_failed", imageGenerationErrorMessage(message, generationErr.GenerationID))
	}
	if errors.Is(err, imagegen.ErrTimeout) {
		return StructuredToolError("image_generation_timeout", "image generation timed out")
	}
	if errors.Is(err, imagegen.ErrPendingLimit) {
		return StructuredToolError("image_generation_limit", "image generation pending limit exceeded")
	}
	var unknownModelErr *imagegen.UnknownModelError
	if errors.As(err, &unknownModelErr) && unknownModelErr != nil {
		return StructuredToolError("image_generation_invalid_model", unknownModelErr.Error())
	}
	return StructuredToolError("image_generation_error", truncateErrMessage(err))
}

func truncateErrMessage(err error) string {
	if err == nil {
		return ""
	}
	message := []rune(err.Error())
	if len(message) > 300 {
		message = message[:300]
	}
	return string(message)
}

func imageGenerationErrorMessage(message, generationID string) string {
	if generationID == "" {
		return message
	}
	return message + " (generation_id=" + generationID + ")"
}

func emitImageArtifacts(st *turnState, agent *AgentRef, res imagegen.Result) error {
	for _, artifact := range res.Artifacts {
		if err := st.emit(EventAgentArtifact, agent, map[string]any{
			"artifact_id": artifact.ID,
			"name":        artifact.Name,
			"path":        artifact.Path,
			"media_type":  artifact.MediaType,
			"size":        artifact.Size,
		}); err != nil {
			return err
		}
	}
	return nil
}

func parsedImageArgsOrEmpty(raw string) map[string]any {
	args := parsedArgsOrEmpty(raw)
	for key := range args {
		switch key {
		case "model", "prompt", "aspect_ratio", "width", "height", "resolution", "format", "quality", "output_name":
		default:
			delete(args, key)
		}
	}
	return args
}

func emitImageToolStart(st *turnState, agent *AgentRef, callID, rawArgs string) error {
	return st.emit(EventAgentToolStart, agent, map[string]any{
		"call_id":   callID,
		"tool_name": "generate_image",
		"kind":      ToolKindServer,
		"args":      parsedImageArgsOrEmpty(rawArgs),
	})
}

func imageToolUsage(costUSD float64, duration time.Duration) map[string]any {
	return map[string]any{
		"input_tokens":  0,
		"output_tokens": 0,
		"cost_usd":      costUSD,
		"duration_ms":   duration.Milliseconds(),
	}
}

func emitImageToolComplete(st *turnState, agent *AgentRef, callID, result string, isError bool, usage map[string]any) error {
	if usage == nil {
		usage = imageToolUsage(0, 0)
	}
	return st.emit(EventAgentToolComplete, agent, map[string]any{
		"call_id":  callID,
		"result":   result,
		"is_error": isError,
		"usage":    usage,
	})
}

func imageToolEventError() string {
	return StructuredToolError("image_generation_error", "image generation event could not be emitted")
}

func imageToolPermissionDeniedContent() string {
	return StructuredToolError("permission_denied", "generate_image is not permitted for this agent")
}

func (rt *Runtime) executeParentImageTool(st *turnState, tc ToolCall) toolResult {
	gen := rt.imageGenerator()
	if gen == nil {
		return rt.executeParentImageToolWithGenerator(st, tc, nil)
	}
	return rt.executeParentImageToolWithGenerator(st, tc, gen)
}

func (rt *Runtime) executeParentImageToolWithGenerator(st *turnState, tc ToolCall, gen imageGenerator) toolResult {
	agent := orchestratorRef(st.team, st.parentInstanceID)
	callID := NewCallID()
	if err := emitImageToolStart(st, agent, callID, tc.Arguments); err != nil {
		return toolResult{content: imageToolEventError(), isError: true}
	}

	if !st.perms["generate_image"] {
		content := imageToolPermissionDeniedContent()
		if emitErr := emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, 0)); emitErr != nil {
			return toolResult{content: content, isError: true}
		}
		return toolResult{content: content, isError: true}
	}

	req, err := parseImageToolCall(tc.Arguments)
	if err != nil {
		content := StructuredToolError("invalid_args", err.Error())
		if emitErr := emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, 0)); emitErr != nil {
			return toolResult{content: content, isError: true}
		}
		return toolResult{content: content, isError: true}
	}
	req = imageRequestWithScope(req, imageScopeForParent(st, callID))
	if gen == nil {
		content := StructuredToolError("image_generation_unavailable", "image generation service is not configured")
		if emitErr := emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, 0)); emitErr != nil {
			return toolResult{content: content, isError: true}
		}
		return toolResult{content: content, isError: true}
	}

	start := time.Now()
	res, err := gen.Generate(st.ctx, st.req.BearerToken, req, st.fs)
	duration := time.Since(start)
	if err != nil {
		content := imageToolErrorContent(err)
		if emitErr := emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, duration)); emitErr != nil {
			return toolResult{content: content, isError: true}
		}
		return toolResult{content: content, isError: true}
	}
	st.addUsage(0, 0, res.CostUSD)
	if err := emitImageArtifacts(st, agent, res); err != nil {
		content := imageToolEventError()
		_ = emitImageToolComplete(st, agent, callID, content, true, imageToolUsage(0, duration))
		return toolResult{content: content, isError: true}
	}
	content := renderImageResult(res)
	if err := emitImageToolComplete(st, agent, callID, content, false, imageToolUsage(res.CostUSD, duration)); err != nil {
		return toolResult{content: imageToolEventError(), isError: true}
	}
	return toolResult{content: content}
}

func (rt *Runtime) executeChildImageTool(ctx context.Context, child *childTask, tc ToolCall) (string, bool, error) {
	gen := rt.imageGenerator()
	if gen == nil {
		return rt.executeChildImageToolWithGenerator(ctx, child, tc, nil)
	}
	return rt.executeChildImageToolWithGenerator(ctx, child, tc, gen)
}

func (rt *Runtime) executeChildImageToolWithGenerator(ctx context.Context, child *childTask, tc ToolCall, gen imageGenerator) (string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}

	agent := child.agent
	callID := NewCallID()
	if err := emitImageToolStart(child.st, agent, callID, tc.Arguments); err != nil {
		if ctx.Err() != nil {
			return "", false, errChildCancelled
		}
		return "", true, err
	}
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}

	if child.derived == nil || !child.derived.Allowed("generate_image") {
		content := imageToolPermissionDeniedContent()
		if emitErr := emitImageToolComplete(child.st, agent, callID, content, true, imageToolUsage(0, 0)); emitErr != nil {
			if ctx.Err() != nil {
				return "", false, errChildCancelled
			}
			return "", true, emitErr
		}
		return content, true, nil
	}

	req, err := parseImageToolCall(tc.Arguments)
	if err != nil {
		content := StructuredToolError("invalid_args", err.Error())
		if emitErr := emitImageToolComplete(child.st, agent, callID, content, true, imageToolUsage(0, 0)); emitErr != nil {
			if ctx.Err() != nil {
				return "", false, errChildCancelled
			}
			return "", true, emitErr
		}
		return content, true, nil
	}
	req = imageRequestWithScope(req, imageScopeForChild(child, callID))
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}
	if gen == nil {
		content := StructuredToolError("image_generation_unavailable", "image generation service is not configured")
		if emitErr := emitImageToolComplete(child.st, agent, callID, content, true, imageToolUsage(0, 0)); emitErr != nil {
			if ctx.Err() != nil {
				return "", false, errChildCancelled
			}
			return "", true, emitErr
		}
		return content, true, nil
	}

	start := time.Now()
	res, err := gen.Generate(ctx, child.st.req.BearerToken, req, child.st.fs)
	duration := time.Since(start)
	if err == nil {
		child.completion.Usage.CostUSD += res.CostUSD
	}
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}
	if err != nil {
		content := imageToolErrorContent(err)
		if emitErr := emitImageToolComplete(child.st, agent, callID, content, true, imageToolUsage(0, duration)); emitErr != nil {
			if ctx.Err() != nil {
				return "", false, errChildCancelled
			}
			return "", true, emitErr
		}
		return content, true, nil
	}
	if err := emitImageArtifacts(child.st, agent, res); err != nil {
		if ctx.Err() != nil {
			return "", false, errChildCancelled
		}
		return "", true, err
	}
	if ctx.Err() != nil {
		return "", false, errChildCancelled
	}
	content := renderImageResult(res)
	if err := emitImageToolComplete(child.st, agent, callID, content, false, imageToolUsage(res.CostUSD, duration)); err != nil {
		if ctx.Err() != nil {
			return "", false, errChildCancelled
		}
		return "", true, err
	}
	return content, false, nil
}
