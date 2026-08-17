package orchestrator

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestProviderErrorFormatting(t *testing.T) {
	t.Parallel()
	e := &ProviderError{StatusCode: 429, Body: "  rate limited  "}
	want := "provider: status 429: rate limited"
	if got := e.Error(); got != want {
		t.Errorf("ProviderError.Error() = %q, want %q", got, want)
	}
}

func TestProviderErrorTruncation(t *testing.T) {
	t.Parallel()
	e := &ProviderError{StatusCode: 500, Body: strings.Repeat("a", 5000)}
	if len(e.Body) != 5000 {
		t.Fatalf("Body stored = %d bytes, want 5000", len(e.Body))
	}
	errText := e.Error()
	prefix := "provider: status 500: "
	if !strings.HasPrefix(errText, prefix) {
		t.Fatalf("Error() = %q, want %q prefix", errText, prefix)
	}
	if len(errText) > len(prefix)+maxErrorBodyBytes {
		t.Errorf("Error() length = %d, want at most %d", len(errText), len(prefix)+maxErrorBodyBytes)
	}
}

func TestProviderErrorRuneSafeTruncation(t *testing.T) {
	t.Parallel()
	// A multi-byte rune straddling the cap must never be split. "€" is 3
	// bytes, so 1500 runes are 4500 bytes and the 4096-byte cap falls one
	// byte inside a rune: a naive byte cut would emit invalid UTF-8.
	body := strings.Repeat("€", 1500) // 4500 bytes
	e := &ProviderError{StatusCode: 400, Body: body}
	errText := e.Error()
	prefix := "provider: status 400: "
	if !strings.HasPrefix(errText, prefix) {
		t.Fatalf("Error() = %q, want %q prefix", errText, prefix)
	}
	// Length bound: the body is capped at maxErrorBodyBytes.
	if len(errText) > len(prefix)+maxErrorBodyBytes {
		t.Errorf("Error() length = %d, want at most %d", len(errText), len(prefix)+maxErrorBodyBytes)
	}
	// Independent UTF-8 validity: a split multi-byte rune would make the
	// whole error text invalid UTF-8.
	if !utf8.ValidString(errText) {
		t.Errorf("Error() = %q is not valid UTF-8", errText)
	}
	bodyText := errText[len(prefix):]
	// Full rune decode without RuneError: no invalid byte remains in the
	// body.
	for i := 0; i < len(bodyText); {
		r, size := utf8.DecodeRuneInString(bodyText[i:])
		if r == utf8.RuneError && size == 1 {
			t.Errorf("Error() body has an invalid byte at offset %d: %q", i, bodyText)
			break
		}
		i += size
	}
	// The body must actually have been truncated.
	if len(bodyText) >= len(body) {
		t.Fatalf("Error() body length = %d, want < %d (truncation)", len(bodyText), len(body))
	}
	// The last rune must be complete: the input ends in "€" and the cap
	// falls inside a "€", so a split cut would leave a partial rune suffix.
	if !strings.HasSuffix(bodyText, "€") {
		t.Errorf("Error() body = %q, want it to end with a complete rune", bodyText)
	}
}

func TestParseToolArguments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
		want map[string]any
		ok   bool
	}{
		{
			name: "valid",
			raw:  `{"description":"x","prompt":"y","subagent_type":"coder","background":true}`,
			want: map[string]any{"description": "x", "prompt": "y", "subagent_type": "coder", "background": true},
			ok:   true,
		},
		{"empty object", `{}`, map[string]any{}, true},
		{"null", `null`, nil, true},
		{"malformed object", `{`, nil, false},
		{"not json", `ciao`, nil, false},
		{"array", `[1,2]`, nil, false},
		{"scalar", `42`, nil, false},
		{"empty string", ``, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseToolArguments(tt.raw)
			if tt.ok {
				if err != nil {
					t.Fatalf("ParseToolArguments(%q) error = %v, want nil", tt.raw, err)
				}
				if len(got) != len(tt.want) {
					t.Fatalf("ParseToolArguments(%q) = %v, want %v", tt.raw, got, tt.want)
				}
				for k, v := range tt.want {
					if got[k] != v {
						t.Errorf("ParseToolArguments(%q)[%q] = %v, want %v", tt.raw, k, got[k], v)
					}
				}
			} else {
				if err == nil {
					t.Fatalf("ParseToolArguments(%q) error = nil, want error", tt.raw)
				}
				if got != nil {
					t.Errorf("ParseToolArguments(%q) = %v, want nil map on error", tt.raw, got)
				}
			}
		})
	}
}
