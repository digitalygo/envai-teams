package subagent

import (
	"fmt"
	"os"
	"strconv"
)

// DefaultSubagentDepth allows orchestrator -> subagent only.
const DefaultSubagentDepth = 1

// Config holds the subagent runtime settings.
type Config struct {
	// SubagentDepth is the maximum subagent nesting depth (DRC
	// orchestration §7). A value of 1 allows orchestrator -> subagent but
	// no subagent -> subagent.
	SubagentDepth int
}

// ConfigFromEnv builds Config from the environment, applying defaults.
// Configurable per workspace later via apps/control-plane/config/envai.php;
// here env-driven, default 1 (DRC team orchestration).
func ConfigFromEnv() Config {
	return Config{
		SubagentDepth: envInt("SUBAGENT_DEPTH", DefaultSubagentDepth),
	}
}

// Validate reports whether the configuration is usable. SubagentDepth must
// be at least 1.
func (c Config) Validate() error {
	if c.SubagentDepth < 1 {
		return fmt.Errorf("subagent: SubagentDepth must be >= 1, got %d", c.SubagentDepth)
	}
	return nil
}

// envInt parses a positive int env value; unparseable, zero or negative
// values fall back to the default.
func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}
