package sprites

import (
	"os"
	"time"
)

// Defaults for env-tunable Sprite client settings.
const (
	// DefaultAPIURL is the Fly.io Sprites API base URL.
	DefaultAPIURL = "https://api.sprites.dev"

	// DefaultOrg is the Fly.io organization used when SPRITE_ORG is unset.
	DefaultOrg = "personal"

	// DefaultHTTPTimeout bounds each individual Sprite API call.
	DefaultHTTPTimeout = 120 * time.Second
)

// Config holds the Fly.io Sprites client settings.
type Config struct {
	// APIURL is the Sprites API base URL.
	APIURL string

	// Token is the bearer token sent on every request.
	Token string

	// Org is the Fly.io organization owning the sprites. The current wire
	// contract authorizes by the token alone, so Org is retained for
	// account scoping and future use, not transmitted on requests.
	Org string

	// HTTPTimeout bounds each Sprite API call.
	HTTPTimeout time.Duration
}

// ConfigFromEnv builds Config from the environment, applying defaults:
// SPRITES_API_URL (default https://api.sprites.dev), SPRITES_TOKEN,
// SPRITE_ORG (default personal), SPRITES_HTTP_TIMEOUT (default 120s).
// The gateway must start even when the Sprites API is unreachable, so the
// token is allowed to be unset until an Exec actually needs it.
func ConfigFromEnv() Config {
	return Config{
		APIURL:      envOr("SPRITES_API_URL", DefaultAPIURL),
		Token:       os.Getenv("SPRITES_TOKEN"),
		Org:         envOr("SPRITE_ORG", DefaultOrg),
		HTTPTimeout: envDuration("SPRITES_HTTP_TIMEOUT", DefaultHTTPTimeout),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// envDuration parses a duration env value; unparseable, zero and negative
// values fall back to the default.
func envDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}
