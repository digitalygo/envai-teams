package sprites

import (
	"testing"
	"time"
)

func TestConfigFromEnvDefaults(t *testing.T) {
	t.Setenv("SPRITES_API_URL", "")
	t.Setenv("SPRITES_TOKEN", "")
	t.Setenv("SPRITE_ORG", "")
	t.Setenv("SPRITES_HTTP_TIMEOUT", "")

	cfg := ConfigFromEnv()
	if cfg.APIURL != DefaultAPIURL {
		t.Errorf("APIURL = %q, want %q", cfg.APIURL, DefaultAPIURL)
	}
	if cfg.Token != "" {
		t.Errorf("Token = %q, want empty", cfg.Token)
	}
	if cfg.Org != DefaultOrg {
		t.Errorf("Org = %q, want %q", cfg.Org, DefaultOrg)
	}
	if cfg.HTTPTimeout != DefaultHTTPTimeout {
		t.Errorf("HTTPTimeout = %v, want %v", cfg.HTTPTimeout, DefaultHTTPTimeout)
	}
}

func TestConfigFromEnvOverrides(t *testing.T) {
	t.Setenv("SPRITES_API_URL", "http://localhost:9999")
	t.Setenv("SPRITES_TOKEN", "secret-token")
	t.Setenv("SPRITE_ORG", "acme")
	t.Setenv("SPRITES_HTTP_TIMEOUT", "45s")

	cfg := ConfigFromEnv()
	if cfg.APIURL != "http://localhost:9999" {
		t.Errorf("APIURL = %q", cfg.APIURL)
	}
	if cfg.Token != "secret-token" {
		t.Errorf("Token = %q", cfg.Token)
	}
	if cfg.Org != "acme" {
		t.Errorf("Org = %q", cfg.Org)
	}
	if cfg.HTTPTimeout != 45*time.Second {
		t.Errorf("HTTPTimeout = %v", cfg.HTTPTimeout)
	}
}

func TestConfigFromEnvHTTPTimeoutValidation(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"unset uses default", "", DefaultHTTPTimeout},
		{"invalid falls back to default", "abc", DefaultHTTPTimeout},
		{"zero falls back to default", "0", DefaultHTTPTimeout},
		{"negative falls back to default", "-5s", DefaultHTTPTimeout},
		{"valid value honored", "42s", 42 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SPRITES_HTTP_TIMEOUT", tt.value)
			if got := ConfigFromEnv().HTTPTimeout; got != tt.want {
				t.Errorf("HTTPTimeout = %v, want %v", got, tt.want)
			}
		})
	}
}
