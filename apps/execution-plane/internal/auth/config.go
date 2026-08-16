package auth

import (
	"os"
	"strconv"
	"time"
)

// Defaults for env-tunable settings.
const (
	// DefaultJWKSRefreshCooldown gates unknown-kid refetches after a refresh.
	DefaultJWKSRefreshCooldown = 10 * time.Second
	// DefaultCompletionBodyLimit bounds POST bodies read by the middleware.
	DefaultCompletionBodyLimit = 1 << 20 // 1048576
	// DefaultDenyCacheMaxEntries bounds the revocation verdict cache.
	DefaultDenyCacheMaxEntries = 10000
)

// Config holds the auth layer settings.
type Config struct {
	// JWKSURL is the control plane JWKS endpoint.
	JWKSURL string
	// DenyListKey is the Redis set holding revoked jti values.
	DenyListKey string
	// DatabaseURL is the Postgres DSN used through pgbouncer.
	DatabaseURL string
	// RedisURL is an optional redis:// URL overriding RedisAddr.
	RedisURL string
	// RedisAddr is the redis host:port used when RedisURL is empty.
	RedisAddr string
	// JWKSRefresh is the JWKS document cache TTL.
	JWKSRefresh time.Duration
	// JWKSRefreshCooldown blocks unknown-kid refetches after a refresh
	// attempt; zero disables the gate.
	JWKSRefreshCooldown time.Duration
	// DenyListCacheTTL is how long positive revocation verdicts are cached.
	DenyListCacheTTL time.Duration
	// DenyCacheMaxEntries bounds the revocation verdict cache.
	DenyCacheMaxEntries int
	// CompletionBodyLimit bounds POST bodies read by the middleware.
	CompletionBodyLimit int64
	// HTTPTimeout bounds JWKS fetches.
	HTTPTimeout time.Duration
}

// ConfigFromEnv builds Config from the environment, applying defaults.
// The gateway must start even when Redis, Postgres or the JWKS endpoint are
// unreachable, so defaults only need to be parseable, not reachable.
func ConfigFromEnv() Config {
	return Config{
		JWKSURL:             envOr("JWKS_URL", "http://control-plane/.well-known/jwks.json"),
		DenyListKey:         envOr("DENY_LIST_KEY", "envai-auth:denied-jti"),
		DatabaseURL:         envOr("DATABASE_URL", "postgres://localhost:6432/postgres?sslmode=disable"),
		RedisURL:            os.Getenv("REDIS_URL"),
		RedisAddr:           envOr("REDIS_ADDR", "localhost:6379"),
		JWKSRefresh:         5 * time.Minute,
		JWKSRefreshCooldown: envDuration("JWKS_REFRESH_COOLDOWN", DefaultJWKSRefreshCooldown),
		DenyListCacheTTL:    10 * time.Second,
		DenyCacheMaxEntries: envInt("DENY_CACHE_MAX_ENTRIES", DefaultDenyCacheMaxEntries),
		CompletionBodyLimit: envInt64("COMPLETION_BODY_LIMIT", DefaultCompletionBodyLimit),
		HTTPTimeout:         10 * time.Second,
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// envDuration parses a duration env value. An explicit zero is preserved as
// a disabling value (e.g. JWKS_REFRESH_COOLDOWN=0 disables the cooldown
// gate); negative or unparseable values fall back to the default.
func envDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}
