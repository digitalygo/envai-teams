package imagegen

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
)

const imageModelCatalogTTL = 5 * time.Minute

var (
	imageCatalog          []string
	imageCatalogFetchedAt time.Time
	imageCatalogMu        sync.Mutex
)

// Service coordinates asynchronous image generation, webhook notification,
// authenticated result retrieval, and artifact persistence.
type Service struct {
	registry *Registry
	client   *Client
	cfg      Config
}

// NewService creates an image-generation service.
func NewService(cfg Config) *Service {
	cfg = cfg.withDefaults()
	return &Service{
		registry: NewRegistry(cfg),
		client:   NewClient(cfg),
		cfg:      cfg,
	}
}

func (s *Service) imageModels(ctx context.Context, bearer string) ([]string, error) {
	if s == nil {
		return nil, fmt.Errorf("imagegen: nil service")
	}
	if s.client == nil {
		return nil, fmt.Errorf("imagegen: service is not initialized")
	}

	imageCatalogMu.Lock()
	defer imageCatalogMu.Unlock()
	if !imageCatalogFetchedAt.IsZero() && time.Now().Before(imageCatalogFetchedAt.Add(imageModelCatalogTTL)) {
		return append([]string(nil), imageCatalog...), nil
	}

	models, err := s.client.Models(ctx, bearer)
	if err != nil {
		return nil, err
	}
	imageCatalog = append([]string(nil), models...)
	imageCatalogFetchedAt = time.Now()
	return append([]string(nil), imageCatalog...), nil
}

func (s *Service) resolveModel(ctx context.Context, bearer, model string) (string, error) {
	if s == nil {
		return "", fmt.Errorf("imagegen: nil service")
	}
	if model == "" && s.cfg.DefaultModel != "" {
		return s.cfg.DefaultModel, nil
	}

	catalog, err := s.imageModels(ctx, bearer)
	if err != nil {
		if model != "" {
			return model, nil
		}
		return "", err
	}
	if model == "" {
		if len(catalog) == 0 {
			return "", fmt.Errorf("imagegen: image model catalog is empty")
		}
		return catalog[0], nil
	}
	for _, candidate := range catalog {
		if candidate == model {
			return model, nil
		}
	}
	return "", &UnknownModelError{Requested: model, Valid: catalog}
}

// Generate performs one asynchronous image-generation request and stores all
// validated output images under the workspace artifact directory.
func (s *Service) Generate(ctx context.Context, bearer string, req Request, fs fakesystem.Filesystem) (Result, error) {
	if s == nil {
		return Result{}, fmt.Errorf("imagegen: nil service")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if fs == nil {
		return Result{}, fmt.Errorf("imagegen: filesystem is required")
	}
	if s.registry == nil || s.client == nil {
		return Result{}, fmt.Errorf("imagegen: service is not initialized")
	}

	resolvedModel, err := s.resolveModel(ctx, bearer, req.Model)
	if err != nil {
		return Result{}, err
	}
	req.Model = resolvedModel

	deadline := time.Now().Add(s.cfg.Timeout)
	capability, entry, err := s.registry.Register(req, deadline)
	if err != nil {
		return Result{}, err
	}
	generationID, err := s.client.submit(ctx, bearer, capability, req)
	if err != nil {
		s.registry.forget(capability)
		return Result{}, err
	}
	if err := s.registry.BindGeneration(capability, generationID); err != nil {
		s.registry.forget(capability)
		return Result{}, fmt.Errorf("imagegen: bind generation: %w", err)
	}

	_, waitErr := s.registry.Wait(ctx, entry)
	if waitErr != nil && !errors.Is(waitErr, ErrTimeout) {
		return Result{}, waitErr
	}

	status, err := s.client.Status(ctx, bearer, generationID)
	if err != nil {
		if errors.Is(waitErr, ErrTimeout) {
			return Result{}, &ImageGenerationTimeoutError{GenerationID: generationID, Cause: err}
		}
		return Result{}, err
	}
	if errors.Is(waitErr, ErrTimeout) && !isTerminalStatus(status.Status) {
		return Result{}, &ImageGenerationTimeoutError{GenerationID: generationID}
	}
	return s.finish(ctx, bearer, generationID, req, fs, status)
}

// Notify forwards a gateway webhook notification to the pending registry.
// It performs no network or filesystem work.
func (s *Service) Notify(token, generationID, status string) error {
	if s == nil || s.registry == nil {
		return ErrUnknownToken
	}
	return s.registry.Notify(token, generationID, status)
}

// CancelTurn cancels pending image generations belonging to a turn.
func (s *Service) CancelTurn(scope Request) {
	if s == nil || s.registry == nil {
		return
	}
	s.registry.Cancel(scope)
}

func (s *Service) finish(ctx context.Context, bearer, generationID string, req Request, fs fakesystem.Filesystem, status StatusResponse) (Result, error) {
	currentStatus := normalizeStatus(status.Status)
	switch currentStatus {
	case StatusFailed, StatusCancelled:
		return Result{}, &GenerationError{
			GenerationID: generationID,
			Status:       currentStatus,
		}
	case StatusSucceeded:
		return s.persist(ctx, bearer, generationID, req, fs, status)
	default:
		return Result{}, fmt.Errorf("%w: status %q", ErrNonTerminal, status.Status)
	}
}

func (s *Service) persist(ctx context.Context, bearer, generationID string, req Request, fs fakesystem.Filesystem, status StatusResponse) (Result, error) {
	sources := status.ImageSources()
	if len(sources) == 0 {
		return Result{}, fmt.Errorf("imagegen: succeeded generation %s has no image output", generationID)
	}
	result := Result{
		GenerationID: generationID,
		Artifacts:    make([]Artifact, 0, len(sources)),
		CostUSD:      status.CostUSD,
	}
	usedNames := make(map[string]struct{}, len(sources))
	for index, source := range sources {
		sourceURL, err := s.sourceURL(source)
		if err != nil {
			return Result{}, fmt.Errorf("imagegen: generation %s image %d: %w", generationID, index, err)
		}
		data, mediaType, err := s.client.Download(ctx, bearer, sourceURL)
		if err != nil {
			return Result{}, fmt.Errorf("imagegen: generation %s image %d: %w", generationID, index, err)
		}
		artifactID, err := newArtifactID()
		if err != nil {
			return Result{}, fmt.Errorf("imagegen: generate artifact id: %w", err)
		}
		name := artifactName(req.OutputName, source, mediaType, index, usedNames)
		artifactPath := path.Join(fakesystem.ArtifactDir, artifactID, name)
		createdAt := time.Now().UTC()
		digest := sha256.Sum256(data)
		artifact := Artifact{
			ID:        artifactID,
			Name:      name,
			Path:      artifactPath,
			MediaType: mediaType,
			Size:      int64(len(data)),
			SHA256:    hex.EncodeToString(digest[:]),
			CreatedAt: createdAt,
		}
		if err := fs.WriteBinary(ctx, artifactPath, data); err != nil {
			return Result{}, fmt.Errorf("imagegen: write artifact %s: %w", artifactPath, err)
		}
		sidecar, err := json.Marshal(artifactSidecar{
			SchemaVersion: 1,
			ArtifactID:    artifact.ID,
			Name:          artifact.Name,
			Path:          artifact.Path,
			MediaType:     artifact.MediaType,
			Size:          artifact.Size,
			SHA256:        artifact.SHA256,
			CreatedAt:     artifact.CreatedAt,
			Source: artifactSource{
				Type:         "image_generation",
				GenerationID: generationID,
			},
		})
		if err != nil {
			return Result{}, fmt.Errorf("imagegen: encode artifact sidecar: %w", err)
		}
		sidecarPath := path.Join(fakesystem.ArtifactDir, artifactID, "artifact.json")
		if err := fs.Write(ctx, sidecarPath, sidecar); err != nil {
			return Result{}, fmt.Errorf("imagegen: write artifact sidecar %s: %w", sidecarPath, err)
		}
		result.Artifacts = append(result.Artifacts, artifact)
	}
	return result, nil
}

type artifactSidecar struct {
	SchemaVersion int            `json:"schema_version"`
	ArtifactID    string         `json:"artifact_id"`
	Name          string         `json:"name"`
	Path          string         `json:"path"`
	MediaType     string         `json:"media_type"`
	Size          int64          `json:"size"`
	SHA256        string         `json:"sha256"`
	CreatedAt     time.Time      `json:"created_at"`
	Source        artifactSource `json:"source"`
}

type artifactSource struct {
	Type         string `json:"type"`
	GenerationID string `json:"generation_id"`
}

func (s *Service) sourceURL(source ImageSource) (string, error) {
	if source.URL != "" {
		return strings.TrimSpace(source.URL), nil
	}
	if source.Path != "" {
		candidate := strings.TrimSpace(source.Path)
		if strings.HasPrefix(candidate, "/") {
			return candidate, nil
		}
		if strings.HasPrefix(candidate, "api/") || strings.HasPrefix(candidate, "storage/") {
			return "/" + candidate, nil
		}
		if strings.HasPrefix(candidate, "generated/") {
			return candidate, nil
		}
		return "", fmt.Errorf("invalid control-plane artifact path")
	}
	if source.ID != "" {
		if strings.HasPrefix(source.ID, "/") || strings.HasPrefix(source.ID, "http://") || strings.HasPrefix(source.ID, "https://") {
			return source.ID, nil
		}
		if strings.HasPrefix(source.ID, "generated/") {
			return source.ID, nil
		}
	}
	return "", fmt.Errorf("image output has no downloadable URL or control-plane path")
}

func artifactName(outputName string, source ImageSource, mediaType string, index int, used map[string]struct{}) string {
	name := safeArtifactName(outputName)
	providedOutputName := name != ""
	if name == "" {
		name = safeArtifactName(source.Name)
	}
	if name == "" {
		name = safeArtifactName(sourceFilename(source))
	}
	extension := imageExtension(mediaType)
	if name == "" {
		name = fmt.Sprintf("image-%d.%s", index+1, extension)
	} else if !providedOutputName && path.Ext(name) == "" {
		name += "." + extension
	}
	if strings.EqualFold(name, "artifact.json") {
		name = "image-" + name
	}
	return uniqueArtifactName(name, used)
}

func sourceFilename(source ImageSource) string {
	candidate := source.Path
	if candidate == "" {
		candidate = source.URL
	}
	if candidate == "" {
		return ""
	}
	if parsed, err := url.Parse(candidate); err == nil {
		if queryPath := parsed.Query().Get("path"); queryPath != "" {
			candidate = queryPath
		} else {
			candidate = parsed.Path
		}
	}
	return path.Base(strings.ReplaceAll(candidate, "\\", "/"))
}

func safeArtifactName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = path.Base(strings.ReplaceAll(raw, "\\", "/"))
	var builder strings.Builder
	for _, character := range raw {
		switch {
		case unicode.IsLetter(character), unicode.IsDigit(character), character == '.', character == '_', character == '-':
			builder.WriteRune(character)
		default:
			builder.WriteByte('_')
		}
	}
	return strings.Trim(builder.String(), ".")
}

func uniqueArtifactName(name string, used map[string]struct{}) string {
	if _, exists := used[name]; !exists {
		used[name] = struct{}{}
		return name
	}
	base := strings.TrimSuffix(name, path.Ext(name))
	extension := path.Ext(name)
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d%s", base, suffix, extension)
		if _, exists := used[candidate]; !exists {
			used[candidate] = struct{}{}
			return candidate
		}
	}
}

func imageExtension(mediaType string) string {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "image/jpeg":
		return "jpeg"
	case "image/webp":
		return "webp"
	case "image/svg+xml":
		return "svg"
	default:
		return "png"
	}
}

func newArtifactID() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return "art_" + hex.EncodeToString(random[:]), nil
}
