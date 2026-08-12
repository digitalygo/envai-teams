package config

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// config_test pins the config package API for the lab: it verifies the contract
// of config.LoadFromEnv and Config.Validate.

func TestDefaultOpenRouterModelExact(t *testing.T) {
	// The live suite MUST send exactly this model. Freeze it here.
	if want := "deepseek/deepseek-v4-flash-0731"; DefaultOpenRouterModel != want {
		t.Fatalf("DefaultOpenRouterModel = %q, want %q", DefaultOpenRouterModel, want)
	}
	if got := Default().OpenRouterModel; got != DefaultOpenRouterModel {
		t.Fatalf("Default().OpenRouterModel = %q", got)
	}
}

func TestDefaultOpenRouterBaseURL(t *testing.T) {
	if want := "https://openrouter.ai/api/v1/chat/completions"; DefaultOpenRouterBaseURL != want {
		t.Fatalf("DefaultOpenRouterBaseURL = %q, want %q", DefaultOpenRouterBaseURL, want)
	}
}

func validConfig(t *testing.T) Config {
	t.Helper()
	c := Default()
	c.OpenRouterAPIKey = "sk-live-test-dummy-not-a-real-key"
	c.OpenRouterModel = DefaultOpenRouterModel
	c.OpenRouterBaseURL = DefaultOpenRouterBaseURL
	c.DatabasePath = filepath.Join(t.TempDir(), "lab.db")
	return c
}

func TestValidateAcceptsValidConfig(t *testing.T) {
	if err := validConfig(t).Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}

func TestValidateMissingAPIKey(t *testing.T) {
	c := validConfig(t)
	c.OpenRouterAPIKey = ""
	if err := c.Validate(); !errors.Is(err, ErrMissingOpenRouterAPIKey) {
		t.Fatalf("Validate() = %v, want ErrMissingOpenRouterAPIKey", err)
	}
}

func TestValidateMissingModel(t *testing.T) {
	c := validConfig(t)
	c.OpenRouterModel = ""
	if err := c.Validate(); !errors.Is(err, ErrMissingModel) {
		t.Fatalf("Validate() = %v, want ErrMissingModel", err)
	}
}

func TestValidateEmptyDatabasePath(t *testing.T) {
	c := validConfig(t)
	c.DatabasePath = ""
	if err := c.Validate(); !errors.Is(err, ErrEmptyDatabasePath) {
		t.Fatalf("Validate() = %v, want ErrEmptyDatabasePath", err)
	}
}

func TestValidateNonPositiveProviderConcurrency(t *testing.T) {
	for _, v := range []int{0, -1} {
		c := validConfig(t)
		c.MaxProviderConcurrency = v
		if err := c.Validate(); !errors.Is(err, ErrInvalidProviderConcurrency) {
			t.Fatalf("MaxProviderConcurrency=%d Validate() = %v, want ErrInvalidProviderConcurrency", v, err)
		}
	}
}

func TestValidateNonPositiveBackgroundLimits(t *testing.T) {
	for name, set := range map[string]func(*Config){
		"MaxBackgroundTasks":         func(c *Config) { c.MaxBackgroundTasks = 0 },
		"MaxQueuedBackgroundTasks":   func(c *Config) { c.MaxQueuedBackgroundTasks = -2 },
		"MaxPendingEventsPerSession": func(c *Config) { c.MaxPendingEventsPerSession = 0 },
		"MaxDelegationsPerTurn":      func(c *Config) { c.MaxDelegationsPerTurn = -1 },
	} {
		t.Run(name, func(t *testing.T) {
			c := validConfig(t)
			set(&c)
			if err := c.Validate(); err == nil {
				t.Fatalf("Validate() = nil, want error for invalid %s", name)
			}
		})
	}
}

func TestValidateNonPositiveTimeouts(t *testing.T) {
	fields := map[string]time.Duration{
		"ParentTimeout":   0,
		"ChildTimeout":    -5 * time.Second,
		"ProviderTimeout": 0,
	}
	for name, v := range fields {
		t.Run(name, func(t *testing.T) {
			c := validConfig(t)
			switch name {
			case "ParentTimeout":
				c.ParentTimeout = v
			case "ChildTimeout":
				c.ChildTimeout = v
			case "ProviderTimeout":
				c.ProviderTimeout = v
			}
			if err := c.Validate(); !errors.Is(err, ErrInvalidTimeout) {
				t.Fatalf("%s=%v Validate() = %v, want ErrInvalidTimeout", name, v, err)
			}
		})
	}
}

// --- defaults: temperature, max output tokens, local-only DB default ------

func TestDefaultTemperatureZero(t *testing.T) {
	if got := Default().Temperature; got != 0 {
		t.Errorf("Default().Temperature = %v, want 0 (deterministic, no sampling drift)", got)
	}
}

func TestDefaultMaxOutputTokensPrudent(t *testing.T) {
	got := Default().MaxOutputTokens
	if got <= 0 {
		t.Errorf("Default().MaxOutputTokens = %d, want > 0 (max_tokens must never be unbounded)", got)
	}
	// Prudent: a conservative bounded cap far below any unbounded request.
	if got > 32768 {
		t.Errorf("Default().MaxOutputTokens = %d, want a conservative bounded cap", got)
	}
	// The spike's small-file scenarios need only modest output; pin the deliberate
	// prudent cap at 1024.
	if DefaultMaxOutputTokens != 1024 {
		t.Errorf("DefaultMaxOutputTokens = %d, want 1024", DefaultMaxOutputTokens)
	}
	if got := Default().MaxOutputTokens; got != DefaultMaxOutputTokens {
		t.Errorf("Default().MaxOutputTokens = %d, want %d", got, DefaultMaxOutputTokens)
	}
}

func TestDefaultDatabasePathIsLocal(t *testing.T) {
	got := Default().DatabasePath
	if got == "" {
		t.Fatal("Default().DatabasePath is empty; must fall back to a local lab path, never production")
	}
	// The lab spike lives under the execution-plane lab and must never point at a
	// production database path.
	if strings.Contains(got, "prod") || strings.Contains(got, "production") ||
		strings.HasSuffix(got, ".pg") {
		t.Errorf("Default().DatabasePath = %q, must not reference production storage", got)
	}
	// The fallback database must live under the git-ignored tmp/ directory so a
	// stray spike database can never be staged or committed.
	if !strings.HasPrefix(got, "tmp/") {
		t.Errorf("Default().DatabasePath = %q, want a tmp/-ignored local path", got)
	}
	if got != DefaultDatabasePath {
		t.Errorf("Default().DatabasePath = %q, want %q", got, DefaultDatabasePath)
	}
}

func TestValidateTemperatureNegativeAndHigh(t *testing.T) {
	for _, v := range []float64{-0.1, 2.5} {
		c := validConfig(t)
		c.Temperature = v
		if err := c.Validate(); !errors.Is(err, ErrInvalidTemperature) {
			t.Errorf("Temperature=%v Validate() = %v, want ErrInvalidTemperature", v, err)
		}
	}
}
func TestValidateMaxOutputTokensZero(t *testing.T) {
	c := validConfig(t)
	c.MaxOutputTokens = 0
	if err := c.Validate(); !errors.Is(err, ErrInvalidMaxOutputTokens) {
		t.Errorf("MaxOutputTokens=0 Validate() = %v, want ErrInvalidMaxOutputTokens", err)
	}
}

func TestLoadFromEnvTemperatureAndMaxOutputTokens(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sk-env-test")
	t.Setenv("LAB_TEMPERATURE", "0.2")
	t.Setenv("LAB_MAX_OUTPUT_TOKENS", "1024")
	c, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error: %v", err)
	}
	if c.Temperature != 0.2 {
		t.Errorf("Temperature = %v, want 0.2", c.Temperature)
	}
	if c.MaxOutputTokens != 1024 {
		t.Errorf("MaxOutputTokens = %d, want 1024", c.MaxOutputTokens)
	}
}

func TestLoadFromEnvInvalidNumericFallsBackToDefault(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sk-env-test")
	t.Setenv("LAB_TEMPERATURE", "not-a-number")
	t.Setenv("LAB_MAX_OUTPUT_TOKENS", "not-a-number")
	c, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error: %v", err)
	}
	if c.Temperature != Default().Temperature {
		t.Errorf("Temperature = %v after bad env, want default %v", c.Temperature, Default().Temperature)
	}
	if c.MaxOutputTokens != Default().MaxOutputTokens {
		t.Errorf("MaxOutputTokens = %d after bad env, want default %d", c.MaxOutputTokens, Default().MaxOutputTokens)
	}
	if err := c.Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil after falling back to safe defaults", err)
	}
}

func TestValidateNegativeMaxOutputTokens(t *testing.T) {
	c := validConfig(t)
	c.MaxOutputTokens = -5
	if err := c.Validate(); !errors.Is(err, ErrInvalidMaxOutputTokens) {
		t.Errorf("MaxOutputTokens=-5 Validate() = %v, want ErrInvalidMaxOutputTokens", err)
	}
}

func TestValidateNegativeLiveBudget(t *testing.T) {
	c := validConfig(t)
	c.LiveMaxRequests = -1
	if err := c.Validate(); !errors.Is(err, ErrInvalidLiveMaxRequests) {
		t.Fatalf("Validate() = %v, want ErrInvalidLiveMaxRequests", err)
	}
	c = validConfig(t)
	c.LiveMaxCostUSD = -0.01
	if err := c.Validate(); !errors.Is(err, ErrInvalidLiveMaxCostUSD) {
		t.Fatalf("Validate() = %v, want ErrInvalidLiveMaxCostUSD", err)
	}
}

// TestValidateZeroLiveBudget pins that budgets must be POSITIVE hard limits, not
// merely non-negative: a zero request or zero cost budget can never cover the
// run and must be rejected before New.
func TestValidateZeroLiveBudget(t *testing.T) {
	c := validConfig(t)
	c.LiveMaxRequests = 0
	if err := c.Validate(); !errors.Is(err, ErrInvalidLiveMaxRequests) {
		t.Fatalf("LiveMaxRequests=0 Validate() = %v, want ErrInvalidLiveMaxRequests", err)
	}
	c = validConfig(t)
	c.LiveMaxCostUSD = 0
	if err := c.Validate(); !errors.Is(err, ErrInvalidLiveMaxCostUSD) {
		t.Fatalf("LiveMaxCostUSD=0 Validate() = %v, want ErrInvalidLiveMaxCostUSD", err)
	}
}

func TestLoadFromEnvAll(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sk-env-test")
	t.Setenv("OPENROUTER_MODEL", "deepseek/deepseek-v4-flash-0731")
	t.Setenv("LAB_DATABASE_PATH", "/tmp/lab-env.db")
	t.Setenv("LAB_MAX_PROVIDER_CONCURRENCY", "3")
	t.Setenv("LAB_MAX_BACKGROUND_TASKS", "5")
	t.Setenv("LAB_MAX_QUEUED_BACKGROUND_TASKS", "5")
	t.Setenv("LAB_MAX_PENDING_EVENTS_PER_SESSION", "64")
	t.Setenv("LAB_MAX_DELEGATIONS_PER_TURN", "4")
	t.Setenv("LAB_PARENT_TIMEOUT", "60s")
	t.Setenv("LAB_CHILD_TIMEOUT", "90s")
	t.Setenv("LAB_PROVIDER_TIMEOUT", "30s")
	t.Setenv("LAB_LIVE_MAX_REQUESTS", "40")
	t.Setenv("LAB_LIVE_MAX_COST_USD", "0.05")

	c, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error: %v", err)
	}
	if c.OpenRouterAPIKey != "sk-env-test" {
		t.Errorf("OpenRouterAPIKey = %q", c.OpenRouterAPIKey)
	}
	if c.OpenRouterModel != "deepseek/deepseek-v4-flash-0731" {
		t.Errorf("OpenRouterModel = %q", c.OpenRouterModel)
	}
	if c.DatabasePath != "/tmp/lab-env.db" {
		t.Errorf("DatabasePath = %q", c.DatabasePath)
	}
	if c.MaxProviderConcurrency != 3 {
		t.Errorf("MaxProviderConcurrency = %d", c.MaxProviderConcurrency)
	}
	if c.MaxBackgroundTasks != 5 || c.MaxQueuedBackgroundTasks != 5 {
		t.Errorf("MaxBackgroundTasks=%d MaxQueuedBackgroundTasks=%d", c.MaxBackgroundTasks, c.MaxQueuedBackgroundTasks)
	}
	if c.MaxPendingEventsPerSession != 64 {
		t.Errorf("MaxPendingEventsPerSession = %d", c.MaxPendingEventsPerSession)
	}
	if c.MaxDelegationsPerTurn != 4 {
		t.Errorf("MaxDelegationsPerTurn = %d", c.MaxDelegationsPerTurn)
	}
	if c.ParentTimeout != 60*time.Second {
		t.Errorf("ParentTimeout = %v", c.ParentTimeout)
	}
	if c.ChildTimeout != 90*time.Second {
		t.Errorf("ChildTimeout = %v", c.ChildTimeout)
	}
	if c.ProviderTimeout != 30*time.Second {
		t.Errorf("ProviderTimeout = %v", c.ProviderTimeout)
	}
	if c.LiveMaxRequests != 40 {
		t.Errorf("LiveMaxRequests = %d", c.LiveMaxRequests)
	}
	if c.LiveMaxCostUSD != 0.05 {
		t.Errorf("LiveMaxCostUSD = %v", c.LiveMaxCostUSD)
	}
}

func TestLoadFromEnvDefaultsForUnset(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sk-env-test")
	// Only the key is set; everything else should fall back to Default().
	c, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error: %v", err)
	}
	d := Default()
	if c.OpenRouterModel != d.OpenRouterModel {
		t.Errorf("OpenRouterModel = %q, want %q", c.OpenRouterModel, d.OpenRouterModel)
	}
	if c.OpenRouterBaseURL != d.OpenRouterBaseURL {
		t.Errorf("OpenRouterBaseURL = %q", c.OpenRouterBaseURL)
	}
	if c.MaxProviderConcurrency != d.MaxProviderConcurrency {
		t.Errorf("MaxProviderConcurrency = %d, want %d", c.MaxProviderConcurrency, d.MaxProviderConcurrency)
	}
	if c.ParentTimeout != d.ParentTimeout {
		t.Errorf("ParentTimeout = %v, want %v", c.ParentTimeout, d.ParentTimeout)
	}
}

func TestLoadFromEnvProviderRouting(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sk-env-test")
	// Comma-separated order, trimmed, empties dropped; allow_fallbacks default true.
	t.Setenv("LAB_PROVIDER_ORDER", "DeepSeek, Fireworks ,, , OpenRouter")
	t.Setenv("LAB_PROVIDER_ALLOW_FALLBACKS", "")
	c, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error: %v", err)
	}
	want := []string{"DeepSeek", "Fireworks", "OpenRouter"}
	if len(c.ProviderOrder) != len(want) {
		t.Fatalf("ProviderOrder = %v, want %v", c.ProviderOrder, want)
	}
	for i := range want {
		if c.ProviderOrder[i] != want[i] {
			t.Errorf("ProviderOrder[%d] = %q, want %q", i, c.ProviderOrder[i], want[i])
		}
	}
	if !c.ProviderAllowFallbacks {
		t.Error("ProviderAllowFallbacks = false, want default true")
	}

	// Explicit false.
	t.Setenv("LAB_PROVIDER_ALLOW_FALLBACKS", "false")
	c2, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error: %v", err)
	}
	if c2.ProviderAllowFallbacks {
		t.Error("ProviderAllowFallbacks = true, want false")
	}
}

func TestLoadFromEnvProviderOrderUnset(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "sk-env-test")
	t.Setenv("LAB_PROVIDER_ORDER", "")
	t.Setenv("LAB_PROVIDER_ALLOW_FALLBACKS", "")
	c, err := LoadFromEnv()
	if err != nil {
		t.Fatalf("LoadFromEnv() error: %v", err)
	}
	if c.ProviderOrder != nil && len(c.ProviderOrder) != 0 {
		t.Errorf("ProviderOrder = %v, want empty/nil", c.ProviderOrder)
	}
	if !c.ProviderAllowFallbacks {
		t.Error("ProviderAllowFallbacks = false, want default true")
	}
}

func TestLoadFromEnvMissingAPIKey(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	if _, err := LoadFromEnv(); !errors.Is(err, ErrMissingOpenRouterAPIKey) {
		t.Fatalf("LoadFromEnv() = %v, want ErrMissingOpenRouterAPIKey", err)
	}
}
