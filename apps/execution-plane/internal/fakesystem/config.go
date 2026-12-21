package fakesystem

import (
	"os"
	"strings"
	"time"
)

// DefaultHTTPTimeout bounds remote fake-filesystem calls when
// FAKESYSTEM_HTTP_TIMEOUT is not set.
const DefaultHTTPTimeout = 30 * time.Second

// Config holds the fake filesystem http api settings.
type Config struct {
	ManagedWiki bool
	// APIURL is the base URL of the fake-filesystem-for-agents service,
	// for example http://host.docker.internal:8080. Empty means every
	// remote call fails with a descriptive error.
	APIURL string
	// HTTPTimeout bounds each remote call; zero disables the timeout.
	HTTPTimeout time.Duration
}

// ConfigFromEnv builds Config from the environment. FAKESYSTEM_API_URL is
// left empty when absent, so the gateway still starts when the fake
// filesystem service is not configured; FAKESYSTEM_HTTP_TIMEOUT defaults
// to DefaultHTTPTimeout.
func ConfigFromEnv() Config {
	return Config{
		ManagedWiki: ManagedWikiEnabledFromEnv(),
		APIURL:      envOr("FAKESYSTEM_API_URL", ""),
		HTTPTimeout: envDuration("FAKESYSTEM_HTTP_TIMEOUT", DefaultHTTPTimeout),
	}
}

func ManagedWikiEnabledFromEnv() bool {
	if enabled := strings.TrimSpace(os.Getenv("WIKI_ENABLED")); enabled != "" {
		return enabled == "true"
	}
	return ManagedWikiDependenciesConfigured()
}

func ManagedWikiDependenciesConfigured() bool {
	for _, key := range []string{"WIKI_SERVICE_TOKEN", "FAKESYSTEM_API_URL", "FAKESYSTEM_MANAGED_TOKEN", "FAKESYSTEM_OUTBOX_TOKEN", "OPENROUTER_API_KEY"} {
		if strings.TrimSpace(os.Getenv(key)) == "" {
			return false
		}
	}
	return true
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return fallback
}
