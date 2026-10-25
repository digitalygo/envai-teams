package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

const (
	defaultMaxOriginalBytes      = 20 << 20
	defaultMaxTotalOriginalBytes = 24 << 20
)

type modelWindowResolver interface {
	ModelContextWindow(context.Context, string) (int, error)
}

type modelModalityResolver interface {
	ModelInputModalities(context.Context, string) ([]string, error)
}

func (rt *Runtime) attachmentWindow(ctx context.Context, model string) (int, error) {
	window := rt.compactionConfig().ContextWindowTokens
	if window <= 0 {
		return 0, errors.New("context window unavailable")
	}
	if resolver, ok := rt.resolver.(modelWindowResolver); ok {
		actual, err := resolver.ModelContextWindow(ctx, model)
		if err != nil {
			return 0, err
		}
		window = min(window, actual)
	}
	return window, nil
}

func (rt *Runtime) checkAttachmentProviderInput(ctx context.Context, model string, messages []Message, tools []Tool) error {
	if err := validateNativeFiles(ctx, rt.resolver, model, messages); err != nil {
		return err
	}
	window, err := rt.attachmentWindow(ctx, model)
	if err != nil {
		return err
	}
	definitions, err := json.Marshal(tools)
	if err != nil {
		return err
	}
	if estimateBytes(messages)+len(definitions)+4096 > window {
		return &codedError{code: "attachment_context_limit_exceeded", err: errors.New("complete attachment context exceeds model window")}
	}
	return nil
}

func hasAttachmentContext(messages []Message) bool {
	for _, message := range messages {
		if message.Attachment || len(message.Files) > 0 {
			return true
		}
	}
	return false
}

func nativeFiles(messages []Message) []attachments.NativeFile {
	files := make([]attachments.NativeFile, 0)
	seen := make(map[string]bool)
	for _, message := range messages {
		for _, file := range message.Files {
			key := file.InputID + "/" + file.AttachmentID + "/" + strconv.FormatInt(file.Revision, 10)
			if seen[key] {
				continue
			}
			seen[key] = true
			files = append(files, file)
		}
	}
	return files
}

func validateNativeFiles(ctx context.Context, resolver TeamResolver, model string, messages []Message) error {
	files := nativeFiles(messages)
	if len(files) == 0 {
		return nil
	}
	perFile := attachmentByteLimit("CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES", defaultMaxOriginalBytes)
	totalLimit := attachmentByteLimit("CHAT_ATTACHMENTS_MAX_TOTAL_ORIGINAL_BYTES", defaultMaxTotalOriginalBytes)
	total := int64(0)
	required := make([]string, 0, len(files))
	for _, file := range files {
		if file.Bytes <= 0 || file.Bytes > int64(perFile) {
			return &codedError{code: "attachment_original_resource_limit", err: errors.New("original file exceeds the configured byte limit")}
		}
		total += file.Bytes
		if total > int64(totalLimit) {
			return &codedError{code: "attachment_original_resource_limit", err: errors.New("original files exceed the configured total byte limit")}
		}
		modality, err := requiredModality(file.MIME)
		if err != nil {
			return err
		}
		required = append(required, modality)
	}
	modalities, ok := resolver.(modelModalityResolver)
	if !ok {
		return &codedError{code: "attachment_capability_unavailable", err: errors.New("model input modalities unavailable")}
	}
	supported, err := modalities.ModelInputModalities(ctx, model)
	if err != nil {
		return &codedError{code: "attachment_capability_unavailable", err: err}
	}
	for _, modality := range required {
		if !containsModality(supported, modality) {
			return &codedError{code: "attachment_model_unsupported", err: errors.New("model does not accept the attached modality")}
		}
	}
	return nil
}

func requiredModality(mime string) (string, error) {
	mime = strings.ToLower(strings.TrimSpace(mime))
	switch {
	case mime == "application/pdf", strings.HasPrefix(mime, "text/"), mime == "application/csv", mime == "application/json", mime == "application/xml", mime == "application/yaml":
		return "file", nil
	case strings.HasPrefix(mime, "image/"):
		return "image", nil
	case strings.HasPrefix(mime, "audio/"):
		return "audio", nil
	case strings.HasPrefix(mime, "video/"), mime == "application/mp4":
		return "video", nil
	default:
		return "", &codedError{code: "attachment_format_unsupported", err: errors.New("attachment format has no native model mapping")}
	}
}

func containsModality(modalities []string, want string) bool {
	for _, modality := range modalities {
		if modality == want {
			return true
		}
	}
	return false
}

func attachmentByteLimit(key string, fallback int) int {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}
