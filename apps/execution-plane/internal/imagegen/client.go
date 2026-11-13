package imagegen

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var ErrUnavailable = errors.New("image generation is unavailable")
var ErrRequest = errors.New("image generation request failed")
var ErrExpired = errors.New("image generation is unavailable or expired")
var ErrFailed = errors.New("image generation failed")

var generationID = regexp.MustCompile(`(?i)^igr_[0-7][0-9a-hjkmnp-tv-z]{25}$`)
var artifactID = regexp.MustCompile(`(?i)^art_[0-7][0-9a-hjkmnp-tv-z]{25}$`)

type AcceptedError struct {
	GenerationID string
	ExpiresAt    time.Time
	Cause        error
}

func (e *AcceptedError) Error() string {
	return "image generation accepted; completion could not be confirmed"
}
func (e *AcceptedError) Unwrap() error { return e.Cause }

type Config struct {
	ControlPlaneBaseURL string
	WebhookURL          string
	PollInterval        time.Duration
	Timeout             time.Duration
}

type Dimensions struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type Request struct {
	Model           string      `json:"model"`
	Prompt          string      `json:"prompt"`
	AspectRatio     string      `json:"aspect_ratio,omitempty"`
	Resolution      string      `json:"resolution,omitempty"`
	Format          string      `json:"format,omitempty"`
	Dimensions      *Dimensions `json:"dimensions,omitempty"`
	Quality         int         `json:"quality,omitempty"`
	ProjectID       string      `json:"-"`
	APIKeyID        string      `json:"-"`
	TurnID          string      `json:"-"`
	AgentInstanceID string      `json:"-"`
	CallID          string      `json:"-"`
}

type Artifact struct {
	ID        string
	Name      string
	MediaType string
	Size      int64
}

type Result struct {
	GenerationID string
	ExpiresAt    time.Time
	Artifacts    []Artifact
	CostUSD      *float64
}

type Client struct {
	config  Config
	http    *http.Client
	enabled bool
}

type response struct {
	Data struct {
		ID        string    `json:"id"`
		Status    string    `json:"status"`
		ExpiresAt time.Time `json:"expires_at"`
		Files     []struct {
			ID        string `json:"artifact_id"`
			MediaType string `json:"mime_type"`
			Size      int64  `json:"size"`
		} `json:"files"`
	} `json:"data"`
}

func NewClient(config Config, client *http.Client) *Client {
	if config.PollInterval <= 0 {
		config.PollInterval = 2 * time.Second
	}
	if config.Timeout <= 0 {
		config.Timeout = 3 * time.Minute
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	copied := *client
	copied.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	config.ControlPlaneBaseURL = strings.TrimRight(config.ControlPlaneBaseURL, "/")
	return &Client{config: config, http: &copied, enabled: validURL(config.ControlPlaneBaseURL, false) && validURL(config.WebhookURL, true)}
}

func validURL(raw string, https bool) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "https" || !https && u.Scheme == "http")
}

func (c *Client) Generate(ctx context.Context, bearer string, request Request) (Result, error) {
	if c == nil || !c.enabled {
		return Result{}, ErrUnavailable
	}
	if strings.TrimSpace(bearer) == "" || strings.TrimSpace(request.Model) == "" || strings.TrimSpace(request.Prompt) == "" {
		return Result{}, ErrRequest
	}
	for _, value := range []string{request.ProjectID, request.APIKeyID, request.TurnID, request.AgentInstanceID, request.CallID} {
		if value == "" {
			return Result{}, ErrRequest
		}
	}
	ctx, cancel := context.WithTimeout(ctx, c.config.Timeout)
	defer cancel()
	payload, err := json.Marshal(struct {
		Request
		WebhookURL string `json:"webhook_url"`
	}{request, c.config.WebhookURL})
	if err != nil {
		return Result{}, ErrRequest
	}
	scope, _ := json.Marshal([]string{request.ProjectID, request.APIKeyID, request.TurnID, request.AgentInstanceID, request.CallID})
	hash := sha256.Sum256(scope)
	accepted, err := c.do(ctx, bearer, http.MethodPost, "/api/v1/images/generations", hex.EncodeToString(hash[:]), payload)
	if err != nil {
		return Result{}, err
	}
	id := accepted.Data.ID
	if !generationID.MatchString(id) || !accepted.Data.ExpiresAt.After(time.Now()) {
		return Result{}, ErrExpired
	}
	fail := func(cause error) (Result, error) {
		return Result{}, &AcceptedError{GenerationID: id, ExpiresAt: accepted.Data.ExpiresAt, Cause: cause}
	}
	for {
		result, status, err := c.status(ctx, bearer, id)
		if err != nil {
			return fail(err)
		}
		if result.ExpiresAt.After(accepted.Data.ExpiresAt) {
			return fail(ErrExpired)
		}
		switch status {
		case "succeeded":
			if len(result.Artifacts) == 0 {
				return fail(ErrRequest)
			}
			return result, nil
		case "failed", "cancelled":
			return fail(ErrFailed)
		case "accepted", "submitted", "queued", "processing":
		default:
			return fail(ErrRequest)
		}
		timer := time.NewTimer(c.config.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fail(ctx.Err())
		case <-timer.C:
		}
	}
}

func (c *Client) status(ctx context.Context, bearer, id string) (Result, string, error) {
	value, err := c.do(ctx, bearer, http.MethodGet, "/api/v1/images/generations/"+id, "", nil)
	if err != nil {
		return Result{}, "", err
	}
	if value.Data.ID != id || !value.Data.ExpiresAt.After(time.Now()) {
		return Result{}, "", ErrExpired
	}
	result := Result{GenerationID: id, ExpiresAt: value.Data.ExpiresAt}
	seen := make(map[string]bool)
	for _, file := range value.Data.Files {
		if !artifactID.MatchString(file.ID) || seen[file.ID] || file.Size < 0 || file.MediaType == "" {
			return Result{}, "", ErrRequest
		}
		seen[file.ID] = true
		result.Artifacts = append(result.Artifacts, Artifact{ID: file.ID, Name: file.ID, MediaType: file.MediaType, Size: file.Size})
	}
	return result, value.Data.Status, nil
}

func (c *Client) do(ctx context.Context, bearer, method, path, key string, payload []byte) (response, error) {
	var result response
	req, err := http.NewRequestWithContext(ctx, method, c.config.ControlPlaneBaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return result, ErrRequest
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, ErrRequest
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound {
		return result, ErrExpired
	}
	expected := http.StatusOK
	if method == http.MethodPost {
		expected = http.StatusAccepted
	}
	if res.StatusCode != expected {
		return result, fmt.Errorf("%w (HTTP %d)", ErrRequest, res.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if err != nil || len(content) > 2<<20 {
		return result, ErrRequest
	}
	if json.Unmarshal(content, &result) != nil {
		return result, ErrRequest
	}
	return result, nil
}
