// Package config defines the runtime configuration for the subagent lab.
//
// It is a local spike configuration, isolated from the production envai-api
// gateways. All values are loaded from environment variables with deliberate
// conservative defaults documented in the lab design. No secrets are ever
// stored in this package: the OpenRouter API key is read from the environment
// and only held in memory.
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// Default model identifiers, endpoints and conservative runtime knobs frozen
// for the live acceptance suite. The live suite MUST send exactly
// DefaultOpenRouterModel.
const (
	// DefaultOpenRouterModel is the model the lab requests and the live
	// acceptance suite must use verbatim.
	DefaultOpenRouterModel = "deepseek/deepseek-v4-flash-0731"
	// DefaultOpenRouterBaseURL is the OpenRouter chat completions endpoint.
	DefaultOpenRouterBaseURL = "https://openrouter.ai/api/v1/chat/completions"
	// DefaultMaxOutputTokens is the conservative per-completion cap. The lab is
	// always bounded; it never issues an unbounded max_tokens request. 1024 is a
	// prudent bound for the small-file tool scenarios the spike exercises.
	DefaultMaxOutputTokens = 1024
	// DefaultDatabasePath is the fallback local SQLite path for the lab spike.
	// It lives under the git-ignored tmp/ directory, so any stray database the
	// spike leaves behind can never be staged or committed. It is always a local
	// development path — never a production path. The lab must never touch
	// production storage.
	DefaultDatabasePath = "tmp/subagent-lab.sqlite"
)

// MaxTemperature is the inclusive upper bound accepted by Config.Validate.
const MaxTemperature = 2.0

// Sentinel validation errors returned by Config.Validate / LoadFromEnv.
var (
	ErrMissingOpenRouterAPIKey    = errors.New("config: missing OPENROUTER_API_KEY")
	ErrMissingModel               = errors.New("config: missing OpenRouter model")
	ErrEmptyDatabasePath          = errors.New("config: empty database path")
	ErrInvalidProviderConcurrency = errors.New("config: MaxProviderConcurrency must be > 0")
	ErrInvalidLimit               = errors.New("config: background/pending/delegation limits must be > 0")
	ErrInvalidTimeout             = errors.New("config: timeouts must be > 0")
	ErrInvalidLiveMaxRequests     = errors.New("config: LiveMaxRequests must be > 0")
	ErrInvalidLiveMaxCostUSD      = errors.New("config: LiveMaxCostUSD must be > 0")
	ErrInvalidTemperature         = errors.New("config: Temperature must be within [0, 2]")
	ErrInvalidMaxOutputTokens     = errors.New("config: MaxOutputTokens must be > 0")
)

// Config holds all knobs of the subagent lab.
type Config struct {
	OpenRouterAPIKey  string
	OpenRouterModel   string
	OpenRouterBaseURL string
	DatabasePath      string

	Temperature     float64
	MaxOutputTokens int

	MaxProviderConcurrency     int
	MaxBackgroundTasks         int
	MaxQueuedBackgroundTasks   int
	MaxPendingEventsPerSession int
	MaxDelegationsPerTurn      int

	ParentTimeout   time.Duration
	ChildTimeout    time.Duration
	ProviderTimeout time.Duration

	LiveMaxRequests int
	LiveMaxCostUSD  float64

	// ProviderOrder is the OpenRouter provider routing hint: a preferred provider
	// order. Empty means no routing field is sent at all. ProviderAllowFallbacks
	// lets the provider fall back when the preferred provider is capacity-limited.
	ProviderOrder          []string
	ProviderAllowFallbacks bool
}

// Default returns a Config populated with conservative lab defaults. It never
// reads the environment and does not include any secret.
func Default() Config {
	return Config{
		OpenRouterBaseURL:          DefaultOpenRouterBaseURL,
		OpenRouterModel:            DefaultOpenRouterModel,
		DatabasePath:               DefaultDatabasePath,
		Temperature:                0,
		MaxOutputTokens:            DefaultMaxOutputTokens,
		MaxProviderConcurrency:     4,
		MaxBackgroundTasks:         8,
		MaxQueuedBackgroundTasks:   16,
		MaxPendingEventsPerSession: 64,
		MaxDelegationsPerTurn:      5,
		ParentTimeout:              2 * time.Minute,
		ChildTimeout:               3 * time.Minute,
		ProviderTimeout:            90 * time.Second,
		LiveMaxRequests:            40,
		LiveMaxCostUSD:             0.05,
		ProviderAllowFallbacks:     true,
	}
}

// Validate checks that the configuration is sane enough to run the lab.
func (c Config) Validate() error {
	if c.OpenRouterAPIKey == "" {
		return ErrMissingOpenRouterAPIKey
	}
	if c.OpenRouterModel == "" {
		return ErrMissingModel
	}
	if c.DatabasePath == "" {
		return ErrEmptyDatabasePath
	}
	if c.Temperature < 0 || c.Temperature > MaxTemperature {
		return ErrInvalidTemperature
	}
	if c.MaxOutputTokens <= 0 {
		return ErrInvalidMaxOutputTokens
	}
	if c.MaxProviderConcurrency <= 0 {
		return ErrInvalidProviderConcurrency
	}
	if c.MaxBackgroundTasks <= 0 || c.MaxQueuedBackgroundTasks <= 0 ||
		c.MaxPendingEventsPerSession <= 0 || c.MaxDelegationsPerTurn <= 0 {
		return ErrInvalidLimit
	}
	if c.ParentTimeout <= 0 || c.ChildTimeout <= 0 || c.ProviderTimeout <= 0 {
		return ErrInvalidTimeout
	}
	if c.LiveMaxRequests <= 0 {
		return ErrInvalidLiveMaxRequests
	}
	if c.LiveMaxCostUSD <= 0 {
		return ErrInvalidLiveMaxCostUSD
	}
	return nil
}

// LoadFromEnv builds a Config from the environment, falling back to Default()
// for every unset variable. It returns ErrMissingOpenRouterAPIKey when the key
// is absent or empty; it does not perform full validation of other fields so
// that a config with deliberately empty overrides can still be inspected.
func LoadFromEnv() (Config, error) {
	c := Default()
	c.OpenRouterAPIKey = os.Getenv("OPENROUTER_API_KEY")
	c.OpenRouterModel = envOr("OPENROUTER_MODEL", c.OpenRouterModel)
	if v := os.Getenv("OPENROUTER_BASE_URL"); v != "" {
		c.OpenRouterBaseURL = v
	}
	c.Temperature = envFloatOr("LAB_TEMPERATURE", c.Temperature)
	c.MaxOutputTokens = envIntOr("LAB_MAX_OUTPUT_TOKENS", c.MaxOutputTokens)
	if v := os.Getenv("LAB_DATABASE_PATH"); v != "" {
		c.DatabasePath = v
	}
	c.MaxProviderConcurrency = envIntOr("LAB_MAX_PROVIDER_CONCURRENCY", c.MaxProviderConcurrency)
	c.MaxBackgroundTasks = envIntOr("LAB_MAX_BACKGROUND_TASKS", c.MaxBackgroundTasks)
	c.MaxQueuedBackgroundTasks = envIntOr("LAB_MAX_QUEUED_BACKGROUND_TASKS", c.MaxQueuedBackgroundTasks)
	c.MaxPendingEventsPerSession = envIntOr("LAB_MAX_PENDING_EVENTS_PER_SESSION", c.MaxPendingEventsPerSession)
	c.MaxDelegationsPerTurn = envIntOr("LAB_MAX_DELEGATIONS_PER_TURN", c.MaxDelegationsPerTurn)
	c.ParentTimeout = envDurOr("LAB_PARENT_TIMEOUT", c.ParentTimeout)
	c.ChildTimeout = envDurOr("LAB_CHILD_TIMEOUT", c.ChildTimeout)
	c.ProviderTimeout = envDurOr("LAB_PROVIDER_TIMEOUT", c.ProviderTimeout)
	c.LiveMaxRequests = envIntOr("LAB_LIVE_MAX_REQUESTS", c.LiveMaxRequests)
	c.LiveMaxCostUSD = envFloatOr("LAB_LIVE_MAX_COST_USD", c.LiveMaxCostUSD)
	c.ProviderOrder = envList("LAB_PROVIDER_ORDER")
	c.ProviderAllowFallbacks = envBoolOr("LAB_PROVIDER_ALLOW_FALLBACKS", c.ProviderAllowFallbacks)

	if c.OpenRouterAPIKey == "" {
		return c, ErrMissingOpenRouterAPIKey
	}
	return c, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envList parses a comma-separated environment value into a slice of non-empty,
// trimmed strings. Unset or empty input yields an empty (nil) slice.
func envList(key string) []string {
	v := os.Getenv(key)
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// envBoolOr parses an environment value as a bool, falling back to def for an
// unset or unparseable value.
func envBoolOr(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func envIntOr(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func envFloatOr(key string, def float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func envDurOr(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}
