package fakesystem

import (
	"testing"
	"time"
)

func TestConfigFromEnvDefaults(t *testing.T) {
	t.Setenv("FAKESYSTEM_API_URL", "")
	t.Setenv("FAKESYSTEM_HTTP_TIMEOUT", "")
	cfg := ConfigFromEnv()
	if cfg.APIURL != "" {
		t.Errorf("APIURL = %q, want empty", cfg.APIURL)
	}
	if cfg.HTTPTimeout != DefaultHTTPTimeout {
		t.Errorf("HTTPTimeout = %v, want %v", cfg.HTTPTimeout, DefaultHTTPTimeout)
	}
}

func TestConfigFromEnvAPIURL(t *testing.T) {
	t.Setenv("FAKESYSTEM_API_URL", "http://vfs:8080")
	if got := ConfigFromEnv().APIURL; got != "http://vfs:8080" {
		t.Errorf("APIURL = %q, want %q", got, "http://vfs:8080")
	}
}

func TestConfigFromEnvHTTPTimeout(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"unset uses default", "", DefaultHTTPTimeout},
		{"invalid falls back to default", "abc", DefaultHTTPTimeout},
		{"negative falls back to default", "-5s", DefaultHTTPTimeout},
		{"zero disables the timeout", "0", 0},
		{"valid value honored", "42s", 42 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FAKESYSTEM_HTTP_TIMEOUT", tt.value)
			if got := ConfigFromEnv().HTTPTimeout; got != tt.want {
				t.Errorf("HTTPTimeout = %v, want %v", got, tt.want)
			}
		})
	}
}
