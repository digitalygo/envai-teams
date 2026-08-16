// Package loadreport contains the pure, testable helpers used by the
// subagent-lab-load driver: CSV batch parsing, deterministic background
// selection, latency quantiles, report aggregation and atomic file output.
// Nothing in this package performs I/O to a provider or an LLM and it never
// touches an OpenRouter API key, so every helper is safe to unit-test without
// any network calls.
package loadreport

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrEmptySessions is returned when a session spec contains no batch size.
var ErrEmptySessions = errors.New("loadreport: empty sessions spec")

// ParseSessions parses a CSV list of integer batch sizes, e.g. "1,10,25" into
// [1 10 25]. It trims surrounding whitespace, rejects empty tokens and
// non-integer values, and requires every batch size to be positive. An empty or
// whitespace-only spec returns ErrEmptySessions.
func ParseSessions(spec string) ([]int, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, ErrEmptySessions
	}
	var out []int
	for _, raw := range strings.Split(trimmed, ",") {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			return nil, fmt.Errorf("loadreport: empty session batch in spec %q", spec)
		}
		n, err := strconv.Atoi(tok)
		if err != nil {
			return nil, fmt.Errorf("loadreport: invalid session batch %q in spec %q: %w", tok, spec, err)
		}
		if n <= 0 {
			return nil, fmt.Errorf("loadreport: session batch must be > 0, got %d in spec %q", n, spec)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, ErrEmptySessions
	}
	return out, nil
}
