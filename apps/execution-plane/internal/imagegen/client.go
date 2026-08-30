package imagegen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	maxJSONResponseBytes       = 2 * 1024 * 1024
	artifactsDownloadPath      = "/api/v1/artifacts/download"
	storageGeneratedPathPrefix = "/storage/generated/"
)

// Client is an authenticated HTTP client for the control-plane image API.
type Client struct {
	cfg    Config
	client *http.Client
}

// NewClient creates a control-plane image API client using cfg.HTTPClient when
// provided.
func NewClient(cfg Config) *Client {
	cfg = cfg.withDefaults()
	client := cfg.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	return &Client{cfg: cfg, client: client}
}

// Submit submits an asynchronous generation and returns the accepted Laravel
// record id. For direct use, token is used both as the bearer credential and
// as the capability token embedded in the webhook URL. Service uses a private
// variant to keep those credentials separate.
func (c *Client) Submit(ctx context.Context, token string, req Request) (string, error) {
	return c.submit(ctx, token, token, req)
}

func (c *Client) submit(ctx context.Context, bearer, callbackToken string, generation Request) (string, error) {
	if c == nil {
		return "", fmt.Errorf("imagegen: submit: nil client")
	}
	if bearer == "" {
		return "", fmt.Errorf("imagegen: submit: bearer token is required")
	}
	if callbackToken == "" {
		return "", fmt.Errorf("imagegen: submit: callback token is required")
	}
	base, err := c.controlPlaneBase()
	if err != nil {
		return "", err
	}
	webhook, err := c.webhookURL(callbackToken)
	if err != nil {
		return "", err
	}
	payload := generationPayload{
		Model:       generation.Model,
		Prompt:      generation.Prompt,
		WebhookURL:  webhook,
		Resolution:  generation.Resolution,
		AspectRatio: generation.AspectRatio,
		Format:      generation.Format,
	}
	if generation.Width != 0 || generation.Height != 0 {
		payload.Dimensions = &dimensionsPayload{Width: generation.Width, Height: generation.Height}
	}
	if generation.Quality != 0 {
		payload.Quality = &generation.Quality
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("imagegen: submit: encode request: %w", err)
	}
	endpoint := strings.TrimRight(base.String(), "/") + "/api/v1/images/generations"
	response, err := c.do(ctx, http.MethodPost, endpoint, bearer, body, "application/json")
	if err != nil {
		return "", fmt.Errorf("imagegen: submit: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := readJSONResponse(response.Body)
	if err != nil {
		return "", fmt.Errorf("imagegen: submit: read response: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", httpStatusError("submit", response.StatusCode, responseBody)
	}
	id, err := acceptedGenerationID(responseBody)
	if err != nil {
		return "", fmt.Errorf("imagegen: submit: %w", err)
	}
	return id, nil
}

// Models fetches the image model catalog from the control plane.
func (c *Client) Models(ctx context.Context, bearer string) ([]string, error) {
	if c == nil {
		return nil, fmt.Errorf("imagegen: models: nil client")
	}
	if bearer == "" {
		return nil, fmt.Errorf("imagegen: models: bearer token is required")
	}
	base, err := c.controlPlaneBase()
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(base.String(), "/") + "/api/v1/images/models"
	response, err := c.do(ctx, http.MethodGet, endpoint, bearer, nil, "")
	if err != nil {
		return nil, fmt.Errorf("imagegen: models: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := readJSONResponse(response.Body)
	if err != nil {
		return nil, fmt.Errorf("imagegen: models: read response: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, httpStatusError("models", response.StatusCode, responseBody)
	}
	payload, err := unwrapResource(responseBody)
	if err != nil {
		return nil, fmt.Errorf("imagegen: models: %w", err)
	}
	var resources []struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(payload, &resources); err != nil {
		return nil, fmt.Errorf("imagegen: models: decode catalog: %w", err)
	}
	models := make([]string, 0, len(resources))
	seen := make(map[string]struct{}, len(resources))
	for _, resource := range resources {
		if strings.TrimSpace(resource.Model) == "" {
			continue
		}
		if _, exists := seen[resource.Model]; exists {
			continue
		}
		seen[resource.Model] = struct{}{}
		models = append(models, resource.Model)
	}
	return models, nil
}

// Status fetches and decodes a generation status resource.
func (c *Client) Status(ctx context.Context, bearer, generationID string) (StatusResponse, error) {
	if c == nil {
		return StatusResponse{}, fmt.Errorf("imagegen: status: nil client")
	}
	if bearer == "" {
		return StatusResponse{}, fmt.Errorf("imagegen: status: bearer token is required")
	}
	if generationID == "" {
		return StatusResponse{}, fmt.Errorf("imagegen: status: generation id is required")
	}
	base, err := c.controlPlaneBase()
	if err != nil {
		return StatusResponse{}, err
	}
	endpoint := strings.TrimRight(base.String(), "/") + "/api/v1/images/generations/" + url.PathEscape(generationID)
	response, err := c.do(ctx, http.MethodGet, endpoint, bearer, nil, "")
	if err != nil {
		return StatusResponse{}, fmt.Errorf("imagegen: status: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := readJSONResponse(response.Body)
	if err != nil {
		return StatusResponse{}, fmt.Errorf("imagegen: status: read response: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return StatusResponse{}, httpStatusError("status", response.StatusCode, responseBody)
	}
	status, err := decodeStatusResponse(responseBody)
	if err != nil {
		return StatusResponse{}, fmt.Errorf("imagegen: status: %w", err)
	}
	return status, nil
}

// Download fetches an image from the configured control-plane origin, rejects
// redirects and external origins, enforces MaxFileBytes, and validates image
// magic bytes before returning the data and detected media type.
func (c *Client) Download(ctx context.Context, bearer, source string) ([]byte, string, error) {
	if c == nil {
		return nil, "", fmt.Errorf("imagegen: download: nil client")
	}
	if bearer == "" {
		return nil, "", fmt.Errorf("imagegen: download: bearer token is required")
	}
	base, err := c.controlPlaneBase()
	if err != nil {
		return nil, "", err
	}
	source, err = normalizeDownloadSource(source)
	if err != nil {
		return nil, "", fmt.Errorf("imagegen: download: %w", err)
	}
	target, err := resolveOriginURL(base, source)
	if err != nil {
		return nil, "", fmt.Errorf("imagegen: download: %w", err)
	}
	response, err := c.do(ctx, http.MethodGet, target.String(), bearer, nil, "")
	if err != nil {
		return nil, "", fmt.Errorf("imagegen: download: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		body, readErr := readLimited(response.Body, maxJSONResponseBytes)
		if readErr != nil {
			return nil, "", fmt.Errorf("imagegen: download: read error response: %w", readErr)
		}
		return nil, "", httpStatusError("download", response.StatusCode, body)
	}
	maxBytes := c.cfg.MaxFileBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxFileBytes
	}
	if response.ContentLength > maxBytes {
		return nil, "", fmt.Errorf("imagegen: download: response exceeds max file bytes %d", maxBytes)
	}
	readLimit := maxBytes
	if maxBytes < int64(^uint64(0)>>1) {
		readLimit++
	}
	limited := io.LimitReader(response.Body, readLimit)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, "", fmt.Errorf("imagegen: download: read image: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, "", fmt.Errorf("imagegen: download: response exceeds max file bytes %d", maxBytes)
	}
	mediaType, ok := detectImageMediaType(data)
	if !ok {
		return nil, "", fmt.Errorf("imagegen: download: response is not a supported image")
	}
	return data, mediaType, nil
}

type generationPayload struct {
	Model       string             `json:"model"`
	Prompt      string             `json:"prompt"`
	WebhookURL  string             `json:"webhook_url"`
	Resolution  string             `json:"resolution,omitempty"`
	Dimensions  *dimensionsPayload `json:"dimensions,omitempty"`
	AspectRatio string             `json:"aspect_ratio,omitempty"`
	Format      string             `json:"format,omitempty"`
	Quality     *int               `json:"quality,omitempty"`
}

type dimensionsPayload struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

func (c *Client) controlPlaneBase() (*url.URL, error) {
	if err := validateBaseURL(c.cfg.ControlPlaneBaseURL, "control plane base URL"); err != nil {
		return nil, err
	}
	parsed, err := url.Parse(c.cfg.ControlPlaneBaseURL)
	if err != nil {
		return nil, fmt.Errorf("imagegen: parse control plane base URL: %w", err)
	}
	return parsed, nil
}

func (c *Client) webhookURL(callbackToken string) (string, error) {
	if err := validateBaseURL(c.cfg.WebhookPublicBaseURL, "webhook public base URL"); err != nil {
		return "", err
	}
	return strings.TrimRight(c.cfg.WebhookPublicBaseURL, "/") + "/api/v1/webhooks/image-generations/" + url.PathEscape(callbackToken), nil
}

func (c *Client) do(ctx context.Context, method, endpoint, bearer string, body []byte, contentType string) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+bearer)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	client := c.client
	if client == nil {
		client = http.DefaultClient
	}
	clientCopy := *client
	clientCopy.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return clientCopy.Do(request)
}

func normalizeDownloadSource(source string) (string, error) {
	trimmed := strings.TrimSpace(source)
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid image source: %w", err)
	}
	if parsed.IsAbs() && strings.HasPrefix(parsed.Path, storageGeneratedPathPrefix) {
		if strings.Contains(parsed.Path, "..") {
			return "", fmt.Errorf("invalid control-plane artifact path")
		}
		return parsed.Path, nil
	}
	if !parsed.IsAbs() && parsed.Host == "" && parsed.Scheme == "" {
		switch {
		case strings.HasPrefix(parsed.Path, artifactsDownloadPath):
			return trimmed, nil
		case strings.HasPrefix(parsed.Path, "generated/"):
			if strings.Contains(parsed.Path, "..") {
				return "", fmt.Errorf("invalid control-plane artifact path")
			}
			if parsed.Query().Get("signature") != "" {
				return trimmed, nil
			}
			normalized := storageGeneratedPathPrefix + strings.TrimPrefix(parsed.Path, "generated/")
			if parsed.RawQuery != "" {
				normalized += "?" + parsed.RawQuery
			}
			return normalized, nil
		case strings.HasPrefix(parsed.Path, storageGeneratedPathPrefix) && strings.Contains(parsed.Path, ".."):
			return "", fmt.Errorf("invalid control-plane artifact path")
		}
	}
	return trimmed, nil
}

func isRelativeArtifactDownloadURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && !parsed.IsAbs() && parsed.Host == "" && parsed.Scheme == "" && strings.HasPrefix(parsed.Path, artifactsDownloadPath)
}

func isSignedArtifactDownloadURL(value string) bool {
	if !isRelativeArtifactDownloadURL(value) {
		return false
	}
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && parsed.Query().Get("signature") != ""
}

func resolveOriginURL(base *url.URL, source string) (*url.URL, error) {
	if strings.TrimSpace(source) == "" {
		return nil, fmt.Errorf("image source is empty")
	}
	parsed, err := url.Parse(strings.TrimSpace(source))
	if err != nil {
		return nil, fmt.Errorf("invalid image source: %w", err)
	}
	if parsed.IsAbs() {
		if parsed.User != nil || parsed.Scheme == "" || parsed.Host == "" {
			return nil, fmt.Errorf("image source is not a control-plane origin URL")
		}
	} else {
		if parsed.Host != "" || parsed.Scheme != "" {
			return nil, fmt.Errorf("image source is not a relative URL")
		}
		parsed = base.ResolveReference(parsed)
	}
	if parsed.User != nil || parsed.Scheme != base.Scheme || !strings.EqualFold(parsed.Host, base.Host) {
		return nil, fmt.Errorf("image source is outside the configured control-plane origin")
	}
	if parsed.Fragment != "" {
		return nil, fmt.Errorf("image source must not contain a fragment")
	}
	return parsed, nil
}

func readJSONResponse(reader io.Reader) ([]byte, error) {
	return readLimited(reader, maxJSONResponseBytes+1)
}

func readLimited(reader io.Reader, limit int) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("invalid read limit")
	}
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)))
	if err != nil {
		return nil, err
	}
	if len(data) >= limit {
		return nil, fmt.Errorf("response exceeds %d bytes", limit-1)
	}
	return data, nil
}

func detectImageMediaType(data []byte) (string, bool) {
	if len(data) >= 4 && bytes.Equal(data[:4], []byte{0x89, 'P', 'N', 'G'}) {
		return "image/png", true
	}
	if len(data) >= 2 && data[0] == 0xff && data[1] == 0xd8 {
		return "image/jpeg", true
	}
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp", true
	}
	trimmed := bytes.TrimSpace(data)
	trimmed = bytes.TrimPrefix(trimmed, []byte{0xef, 0xbb, 0xbf})
	trimmed = bytes.TrimSpace(trimmed)
	lower := bytes.ToLower(trimmed)
	if bytes.HasPrefix(lower, []byte("<svg")) || bytes.HasPrefix(lower, []byte("<?xml")) {
		return "image/svg+xml", true
	}
	return "", false
}

func httpStatusError(operation string, status int, body []byte) error {
	message := strings.TrimSpace(string(body))
	if len(message) > 256 {
		message = message[:256]
	}
	if message == "" {
		return fmt.Errorf("%s returned HTTP %d", operation, status)
	}
	return fmt.Errorf("%s returned HTTP %d: %s", operation, status, message)
}

func acceptedGenerationID(body []byte) (string, error) {
	payload, err := unwrapResource(body)
	if err != nil {
		return "", err
	}
	var accepted struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(payload, &accepted); err != nil {
		return "", fmt.Errorf("decode accepted resource: %w", err)
	}
	if accepted.ID == "" {
		return "", fmt.Errorf("accepted resource has no id")
	}
	return accepted.ID, nil
}

func decodeStatusResponse(body []byte) (StatusResponse, error) {
	payload, err := unwrapResource(body)
	if err != nil {
		return StatusResponse{}, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		return StatusResponse{}, fmt.Errorf("decode status resource: %w", err)
	}
	var result StatusResponse
	result.ID, err = rawString(fields, "id")
	if err != nil {
		return StatusResponse{}, err
	}
	result.Status, err = rawString(fields, "status")
	if err != nil {
		return StatusResponse{}, err
	}
	result.Provider, err = rawString(fields, "provider")
	if err != nil {
		return StatusResponse{}, err
	}
	result.Model, err = rawString(fields, "model")
	if err != nil {
		return StatusResponse{}, err
	}
	result.Result, err = rawValue(fields, "result", "result_payload")
	if err != nil {
		return StatusResponse{}, err
	}
	result.Error, err = rawValue(fields, "error", "error_payload")
	if err != nil {
		return StatusResponse{}, err
	}
	result.Files, err = rawValue(fields, "files", "result_files")
	if err != nil {
		return StatusResponse{}, err
	}
	result.CostUSD, result.PriceCurrency = rawPrice(fields, "price")
	completedAt, err := rawString(fields, "completed_at")
	if err != nil {
		return StatusResponse{}, err
	}
	if completedAt != "" {
		result.CompletedAt, err = time.Parse(time.RFC3339Nano, completedAt)
		if err != nil {
			return StatusResponse{}, fmt.Errorf("decode completed_at: %w", err)
		}
	}
	return result, nil
}

func unwrapResource(body []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, fmt.Errorf("decode JSON resource: %w", err)
	}
	if data, ok := fields["data"]; ok && string(data) != "null" {
		return data, nil
	}
	return body, nil
}

func rawString(fields map[string]json.RawMessage, key string) (string, error) {
	raw, ok := fields[key]
	if !ok || string(raw) == "null" {
		return "", nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", fmt.Errorf("decode %s: %w", key, err)
	}
	return value, nil
}

func rawValue(fields map[string]json.RawMessage, keys ...string) (any, error) {
	for _, key := range keys {
		if raw, ok := fields[key]; ok {
			value, err := decodeJSONValue(raw)
			if err != nil {
				return nil, fmt.Errorf("decode %s: %w", key, err)
			}
			if value == nil && string(raw) == "null" {
				continue
			}
			return value, nil
		}
	}
	return nil, nil
}

func rawPrice(fields map[string]json.RawMessage, key string) (float64, string) {
	raw, ok := fields[key]
	if !ok || string(raw) == "null" {
		return 0, ""
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return 0, ""
	}

	amount, amountErr := rawString(object, "amount")
	currency, currencyErr := rawString(object, "currency")
	currency = strings.TrimSpace(currency)
	if amountErr != nil || currencyErr != nil || strings.TrimSpace(amount) == "" || currency == "" {
		return 0, currency
	}
	cost, err := strconv.ParseFloat(strings.TrimSpace(amount), 64)
	if err != nil || cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
		return 0, currency
	}
	return cost, currency
}
