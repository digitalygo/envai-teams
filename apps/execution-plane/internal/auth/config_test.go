package auth

import (
	"testing"
	"time"
)

func TestConfigFromEnvJWKSRefreshCooldown(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"zero disables the gate", "0", 0},
		{"unset uses default", "", DefaultJWKSRefreshCooldown},
		{"invalid falls back to default", "abc", DefaultJWKSRefreshCooldown},
		{"negative falls back to default", "-5s", DefaultJWKSRefreshCooldown},
		{"valid value honored", "42s", 42 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("JWKS_REFRESH_COOLDOWN", tt.value)
			if got := ConfigFromEnv().JWKSRefreshCooldown; got != tt.want {
				t.Errorf("JWKSRefreshCooldown = %v, want %v", got, tt.want)
			}
		})
	}
}
