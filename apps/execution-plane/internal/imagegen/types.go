package imagegen

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
	StatusTimeout   = "timeout"
)

var (
	ErrUnknownToken           = errors.New("imagegen: unknown capability token")
	ErrIDMismatch             = errors.New("imagegen: generation id mismatch")
	ErrTimeout                = errors.New("imagegen: image generation timed out")
	ErrImageGenerationTimeout = ErrTimeout
	ErrPendingLimit           = errors.New("imagegen: pending generation limit exceeded")
	ErrCapacity               = ErrPendingLimit
	ErrNonTerminal            = errors.New("imagegen: generation is not terminal")
)

// Request contains the runtime scope and the parameters submitted to the
// control-plane image-generation endpoint.
type Request struct {
	UserID          string `json:"user_id,omitempty"`
	WorkspaceID     string `json:"workspace_id,omitempty"`
	ChatID          string `json:"chat_id,omitempty"`
	TurnID          string `json:"turn_id,omitempty"`
	AgentInstanceID string `json:"agent_instance_id,omitempty"`
	AgentName       string `json:"agent_name,omitempty"`
	CallID          string `json:"call_id,omitempty"`
	ATPCallID       string `json:"atp_call_id,omitempty"`

	Model       string `json:"model,omitempty"`
	Prompt      string `json:"prompt,omitempty"`
	Resolution  string `json:"resolution,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	AspectRatio string `json:"aspect_ratio,omitempty"`
	Format      string `json:"format,omitempty"`
	Quality     int    `json:"quality,omitempty"`
	OutputName  string `json:"output_name,omitempty"`
}

// UnknownModelError reports an image model id that is not in the platform catalog.
type UnknownModelError struct {
	Requested string
	Valid     []string
}

func (e *UnknownModelError) Error() string {
	if e == nil {
		return `unknown image model "". valid models: `
	}
	valid := e.Valid
	if len(valid) > 15 {
		valid = append(append([]string(nil), valid[:15]...), "...")
	}
	return fmt.Sprintf(`unknown image model "%s". valid models: %s`, e.Requested, strings.Join(valid, ", "))
}

// Artifact identifies an image written to the workspace fake filesystem.
type Artifact struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	MediaType string    `json:"media_type"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
}

// Result is the successful output of one image generation.
type Result struct {
	GenerationID string     `json:"generation_id"`
	Artifacts    []Artifact `json:"artifacts"`
	CostUSD      float64    `json:"cost_usd"`
}

// ImageSource is a best-effort image reference extracted from a status
// response. URL and Path are fetchable references; ID is retained when a
// provider returns an asset identifier without a URL.
type ImageSource struct {
	URL       string `json:"url,omitempty"`
	ID        string `json:"id,omitempty"`
	Path      string `json:"path,omitempty"`
	Name      string `json:"name,omitempty"`
	MediaType string `json:"media_type,omitempty"`
}

// StatusResponse is the normalized status resource returned by Laravel.
type StatusResponse struct {
	ID            string    `json:"id,omitempty"`
	Status        string    `json:"status"`
	Result        any       `json:"result,omitempty"`
	Error         any       `json:"error,omitempty"`
	Files         any       `json:"files,omitempty"`
	Provider      string    `json:"provider,omitempty"`
	Model         string    `json:"model,omitempty"`
	CostUSD       float64   `json:"cost_usd,omitempty"`
	PriceCurrency string    `json:"price_currency,omitempty"`
	CompletedAt   time.Time `json:"completed_at,omitempty"`
}

// ImageSources returns image references from result.images, result.output, or
// direct common URL fields. When result references do not contain a fetchable
// value, matching files entries supply download URLs or generated paths.
func (s StatusResponse) ImageSources() []ImageSource {
	resultSources := collectImageSources(s.Result)
	fileSources := collectImageSources(s.Files)

	if len(resultSources) == 0 {
		return fileSources
	}
	for i := range resultSources {
		if i >= len(fileSources) {
			break
		}
		resultSources[i] = mergeImageSource(resultSources[i], fileSources[i])
	}
	return resultSources
}

// ExtractImageSources is an explicit alias for ImageSources.
func (s StatusResponse) ExtractImageSources() []ImageSource {
	return s.ImageSources()
}

// ImageURLs returns the URL or path portion of each extracted image source.
// Identifier-only sources are omitted because they cannot be downloaded
// without a model-specific driver.
func (s StatusResponse) ImageURLs() []string {
	sources := s.ImageSources()
	urls := make([]string, 0, len(sources))
	for _, source := range sources {
		if source.URL != "" {
			urls = append(urls, source.URL)
			continue
		}
		if source.Path != "" {
			urls = append(urls, source.Path)
		}
	}
	return urls
}

// ExtractImageURLs is an explicit alias for ImageURLs.
func (s StatusResponse) ExtractImageURLs() []string {
	return s.ImageURLs()
}

// PendingLimitError reports which pending-generation cap rejected a request.
type PendingLimitError struct {
	Scope   string
	Limit   int
	Current int
}

func (e *PendingLimitError) Error() string {
	return fmt.Sprintf("imagegen: %s pending limit reached (%d/%d)", e.Scope, e.Current, e.Limit)
}

func (e *PendingLimitError) Is(target error) bool {
	return target == ErrPendingLimit
}

// ImageGenerationTimeoutError reports a timeout and the Laravel generation
// identifier used by the final status fallback.
type ImageGenerationTimeoutError struct {
	GenerationID string
	Cause        error
}

func (e *ImageGenerationTimeoutError) Error() string {
	if e.GenerationID == "" {
		return "image_generation_timeout"
	}
	return fmt.Sprintf("image_generation_timeout: generation_id=%s", e.GenerationID)
}

func (e *ImageGenerationTimeoutError) Unwrap() error {
	return e.Cause
}

func (e *ImageGenerationTimeoutError) Is(target error) bool {
	return target == ErrTimeout
}

// TimeoutError is an alias for ImageGenerationTimeoutError.
type TimeoutError = ImageGenerationTimeoutError

// GenerationTimeoutError is an alias for ImageGenerationTimeoutError.
type GenerationTimeoutError = ImageGenerationTimeoutError

// GenerationError reports a terminal failed or cancelled generation.
type GenerationError struct {
	GenerationID string
	Status       string
	Cause        error
}

func (e *GenerationError) Error() string {
	if e.GenerationID == "" {
		return fmt.Sprintf("image_generation_%s", e.Status)
	}
	return fmt.Sprintf("image_generation_%s: generation_id=%s", e.Status, e.GenerationID)
}

func (e *GenerationError) Unwrap() error {
	return e.Cause
}

// TerminalError is an alias for GenerationError.
type TerminalError = GenerationError

// ImageGenerationError is an alias for GenerationError.
type ImageGenerationError = GenerationError

func isTerminalStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case StatusSucceeded, StatusFailed, StatusCancelled:
		return true
	default:
		return false
	}
}

func normalizeStatus(status string) string {
	return strings.ToLower(strings.TrimSpace(status))
}

func collectImageSources(value any) []ImageSource {
	switch typed := value.(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil
		}
		return []ImageSource{imageSourceFromString(typed)}
	case []any:
		out := make([]ImageSource, 0, len(typed))
		for _, item := range typed {
			out = append(out, collectImageValue(item)...)
		}
		return out
	case []map[string]any:
		out := make([]ImageSource, 0, len(typed))
		for _, item := range typed {
			out = append(out, collectImageValue(item)...)
		}
		return out
	case []string:
		out := make([]ImageSource, 0, len(typed))
		for _, item := range typed {
			out = append(out, collectImageValue(item)...)
		}
		return out
	case []ImageSource:
		return append([]ImageSource(nil), typed...)
	case json.RawMessage:
		var decoded any
		if err := json.Unmarshal(typed, &decoded); err == nil {
			return collectImageSources(decoded)
		}
		return nil
	case map[string]any:
		if images, ok := typed["images"]; ok {
			if sources := collectImageSources(images); len(sources) > 0 {
				return sources
			}
		}
		if output, ok := typed["output"]; ok {
			if sources := collectImageSources(output); len(sources) > 0 {
				return sources
			}
		}
		if source := imageSourceFromMap(typed); source.URL != "" || source.Path != "" || source.ID != "" {
			return []ImageSource{source}
		}
		for _, key := range []string{"data", "result", "files", "artifacts"} {
			if nested, ok := typed[key]; ok {
				if sources := collectImageSources(nested); len(sources) > 0 {
					return sources
				}
			}
		}
	}
	return nil
}

func collectImageValue(value any) []ImageSource {
	if source, ok := value.(map[string]any); ok {
		if images, exists := source["images"]; exists {
			return collectImageSources(images)
		}
		if output, exists := source["output"]; exists {
			return collectImageSources(output)
		}
		if image := imageSourceFromMap(source); image.URL != "" || image.Path != "" || image.ID != "" {
			return []ImageSource{image}
		}
	}
	return collectImageSources(value)
}

func imageSourceFromString(value string) ImageSource {
	value = strings.TrimSpace(value)
	if isRelativeArtifactDownloadURL(value) {
		return ImageSource{URL: value}
	}
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, "generated/") || strings.HasPrefix(value, "storage/") || strings.HasPrefix(value, "api/") {
		return ImageSource{Path: value}
	}
	if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return ImageSource{URL: value}
	}
	return ImageSource{ID: value}
}

func imageSourceFromMap(value map[string]any) ImageSource {
	var source ImageSource
	for _, key := range []string{"download_url", "source_url", "url", "public_url", "image_url", "path", "file_path"} {
		candidate, ok := value[key].(string)
		candidate = strings.TrimSpace(candidate)
		if !ok || candidate == "" || !isRelativeArtifactDownloadURL(candidate) {
			continue
		}
		source.URL = candidate
		break
	}
	if source.URL == "" {
		for _, key := range []string{"download_url", "source_url", "url", "public_url", "image_url"} {
			if candidate, ok := value[key].(string); ok && strings.TrimSpace(candidate) != "" {
				source.URL = strings.TrimSpace(candidate)
				break
			}
		}
	}
	for _, key := range []string{"path", "file_path"} {
		if candidate, ok := value[key].(string); ok && strings.TrimSpace(candidate) != "" {
			candidate = strings.TrimSpace(candidate)
			if isRelativeArtifactDownloadURL(candidate) {
				source.URL = candidate
				continue
			}
			source.Path = candidate
			break
		}
	}
	for _, key := range []string{"provider_asset_id", "asset_id", "image_id", "id"} {
		if candidate, ok := value[key].(string); ok && strings.TrimSpace(candidate) != "" {
			source.ID = strings.TrimSpace(candidate)
			break
		}
	}
	for _, key := range []string{"name", "filename", "file_name"} {
		if candidate, ok := value[key].(string); ok && strings.TrimSpace(candidate) != "" {
			source.Name = strings.TrimSpace(candidate)
			break
		}
	}
	for _, key := range []string{"mime_type", "media_type", "content_type"} {
		if candidate, ok := value[key].(string); ok && strings.TrimSpace(candidate) != "" {
			source.MediaType = strings.TrimSpace(candidate)
			break
		}
	}
	return source
}

func mergeImageSource(primary, fallback ImageSource) ImageSource {
	if downloadURL := preferredDownloadURL(fallback); downloadURL != "" {
		primary.URL = downloadURL
	} else if primary.URL == "" {
		primary.URL = fallback.URL
	}
	if primary.ID == "" {
		primary.ID = fallback.ID
	}
	if primary.Path == "" {
		primary.Path = fallback.Path
	}
	if primary.Name == "" {
		primary.Name = fallback.Name
	}
	if primary.MediaType == "" {
		primary.MediaType = fallback.MediaType
	}
	return primary
}

func preferredDownloadURL(source ImageSource) string {
	if isSignedArtifactDownloadURL(source.URL) {
		return source.URL
	}
	if isSignedArtifactDownloadURL(source.Path) {
		return source.Path
	}
	return ""
}

func decodeJSONValue(raw json.RawMessage) (any, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}
