// Package imagegen submits asynchronous image generations to the control plane,
// waits for their capability-token webhooks, and stores validated outputs in a
// workspace filesystem.
package imagegen

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultGenerationTimeout = 10 * time.Minute
	DefaultMaxFileBytes      = 10 * 1024 * 1024
	DefaultMaxPendingGlobal  = 1024
	DefaultMaxPendingPerUser = 16
	DefaultMaxPendingPerTurn = 4
)

// Config contains the control-plane, webhook, timeout, and concurrency
// settings used by a Service.
type Config struct {
	ControlPlaneBaseURL  string
	WebhookPublicBaseURL string
	// DefaultModel is used when a request omits a model; empty falls back to the first catalog entry.
	DefaultModel      string
	Timeout           time.Duration
	MaxFileBytes      int64
	MaxPendingGlobal  int
	MaxPendingPerUser int
	MaxPendingPerTurn int
	HTTPClient        *http.Client
}

// ConfigFromEnv reads image-generation settings from the environment. Invalid
// duration and numeric values use their defaults.
func ConfigFromEnv() Config {
	return Config{
		ControlPlaneBaseURL:  envString("IMAGE_CONTROL_PLANE_BASE_URL", "http://control-plane"),
		WebhookPublicBaseURL: envString("IMAGE_WEBHOOK_PUBLIC_BASE_URL", "http://gateway:8081"),
		DefaultModel:         envString("IMAGE_DEFAULT_MODEL", ""),
		Timeout:              envDuration("IMAGE_GENERATION_TIMEOUT", DefaultGenerationTimeout),
		MaxFileBytes:         envInt64("IMAGE_MAX_FILE_BYTES", DefaultMaxFileBytes),
		MaxPendingGlobal:     envInt("IMAGE_MAX_PENDING_GLOBAL", DefaultMaxPendingGlobal),
		MaxPendingPerUser:    envInt("IMAGE_MAX_PENDING_PER_USER", DefaultMaxPendingPerUser),
		MaxPendingPerTurn:    envInt("IMAGE_MAX_PENDING_PER_TURN", DefaultMaxPendingPerTurn),
	}
}

// Validate checks that the configured URLs are absolute HTTP(S) origins and
// that timeout and pending limits are positive.
func (c Config) Validate() error {
	if err := validateBaseURL(c.ControlPlaneBaseURL, "control plane base URL"); err != nil {
		return err
	}
	if err := validateBaseURL(c.WebhookPublicBaseURL, "webhook public base URL"); err != nil {
		return err
	}
	if c.Timeout <= 0 {
		return fmt.Errorf("imagegen: timeout must be positive")
	}
	if c.MaxFileBytes <= 0 {
		return fmt.Errorf("imagegen: max file bytes must be positive")
	}
	if c.MaxPendingGlobal <= 0 {
		return fmt.Errorf("imagegen: max pending global must be positive")
	}
	if c.MaxPendingPerUser <= 0 {
		return fmt.Errorf("imagegen: max pending per user must be positive")
	}
	if c.MaxPendingPerTurn <= 0 {
		return fmt.Errorf("imagegen: max pending per turn must be positive")
	}
	return nil
}

func (c Config) withDefaults() Config {
	if c.Timeout <= 0 {
		c.Timeout = DefaultGenerationTimeout
	}
	if c.MaxFileBytes <= 0 {
		c.MaxFileBytes = DefaultMaxFileBytes
	}
	if c.MaxPendingGlobal <= 0 {
		c.MaxPendingGlobal = DefaultMaxPendingGlobal
	}
	if c.MaxPendingPerUser <= 0 {
		c.MaxPendingPerUser = DefaultMaxPendingPerUser
	}
	if c.MaxPendingPerTurn <= 0 {
		c.MaxPendingPerTurn = DefaultMaxPendingPerTurn
	}
	return c
}

func validateBaseURL(raw, label string) error {
	if raw == "" {
		return fmt.Errorf("imagegen: %s is required", label)
	}
	if strings.HasSuffix(raw, "/") {
		return fmt.Errorf("imagegen: %s must not have a trailing slash", label)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("imagegen: %s is invalid: %w", label, err)
	}
	if !parsed.IsAbs() || parsed.Host == "" || parsed.Hostname() == "" {
		return fmt.Errorf("imagegen: %s must be an absolute URL", label)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("imagegen: %s must use http or https", label)
	}
	if parsed.User != nil {
		return fmt.Errorf("imagegen: %s must not contain user information", label)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("imagegen: %s must not contain a query or fragment", label)
	}
	return nil
}

func envString(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return fallback
	}
	return duration
}

func envInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	number, err := strconv.Atoi(value)
	if err != nil || number <= 0 {
		return fallback
	}
	return number
}

func envInt64(key string, fallback int64) int64 {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	number, err := strconv.ParseInt(value, 10, 64)
	if err != nil || number <= 0 {
		return fallback
	}
	return number
}
