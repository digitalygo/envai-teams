package subagent

import "testing"

func TestConfigFromEnvSubagentDepth(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{"unset uses default", "", DefaultSubagentDepth},
		{"explicit value honored", "3", 3},
		{"unparseable falls back to default", "abc", DefaultSubagentDepth},
		{"zero falls back to default", "0", DefaultSubagentDepth},
		{"negative falls back to default", "-2", DefaultSubagentDepth},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SUBAGENT_DEPTH", tt.value)
			if got := ConfigFromEnv().SubagentDepth; got != tt.want {
				t.Errorf("SubagentDepth = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		config  Config
		wantErr bool
	}{
		{"zero is invalid", Config{SubagentDepth: 0}, true},
		{"default is valid", Config{SubagentDepth: 1}, false},
		{"greater depth is valid", Config{SubagentDepth: 5}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
