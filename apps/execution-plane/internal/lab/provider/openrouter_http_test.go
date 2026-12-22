package provider

// Offline HTTP tests for the real OpenRouter client against an httptest server
// serving canned byte responses. No LLM is involved: these assert the client's
// non-2xx handling is consistent, sanitized and bounded for both chat and model
// metadata, without ever touching the network or a scripted provider.

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestOpenRouterChatAndModelsCarryEnvaiAttribution(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if referer := r.Header.Get("HTTP-Referer"); referer != "https://envai.it" {
			t.Errorf("HTTP-Referer = %q, want https://envai.it", referer)
		}
		if title := r.Header.Get("X-OpenRouter-Title"); title != "envai" {
			t.Errorf("X-OpenRouter-Title = %q, want envai", title)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /chat/completions":
			_, _ = w.Write([]byte("{\"choices\":[{\"message\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}"))
		case "GET /models":
			_, _ = w.Write([]byte("{\"data\":[]}"))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewOpenRouterClient("test-key", server.URL+"/chat/completions")
	if _, err := client.Chat(context.Background(), ChatRequest{
		Model:    "test/model",
		Messages: []ChatMessage{{Role: RoleUser, Content: "hi"}},
	}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if _, err := client.ModelsMetadata(context.Background()); err != nil {
		t.Fatalf("ModelsMetadata: %v", err)
	}
}

// TestModelsMetadataNon2xxBounded pins the metadata non-2xx contract: a non-2xx
// /models response yields a sanitized *httpStatusError whose body and rendered
// message are bounded (never an unbounded read of an attacker-controlled body)
// and never leak the API key.
func TestModelsMetadataNon2xxBounded(t *testing.T) {
	apiKey := "sk-metadata-secret"
	// The huge page CONTAINS the API key, so the redaction assertion is not
	// vacuous: the body must still be bounded AND the key must not leak into the
	// rendered error. The leak check only passes because the client redacts it.
	// The key is placed INSIDE the bounded 4096-byte window (at the start of the
	// huge page), so the redaction assertion is not vacuous: the bounded body still
	// holds the key and only passes because the client redacts it.
	huge := append([]byte("echoed key: "+apiKey+" ..."), bytes.Repeat([]byte("A"), maxErrorBodyBytes*3)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(huge)
	}))
	defer srv.Close()

	c := NewOpenRouterClient(apiKey, srv.URL+"/chat/completions")
	_, err := c.ModelsMetadata(context.Background())
	if err == nil {
		t.Fatal("ModelsMetadata(non-2xx) = nil, want error")
	}
	var se *httpStatusError
	if !errors.As(err, &se) {
		t.Fatalf("error type = %T, want *httpStatusError", err)
	}
	if se.StatusCode != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", se.StatusCode)
	}
	if len(se.Body) > maxErrorBodyBytes {
		t.Errorf("bounded body too large: %d > %d", len(se.Body), maxErrorBodyBytes)
	}
	if msg := se.Error(); len(msg) > maxErrorBodyBytes+64 {
		t.Errorf("rendered error message not bounded: %d bytes", len(msg))
	}
	if strings.Contains(se.Error(), apiKey) {
		t.Error("api key leaked into the metadata error (body contained the key)")
	}
	if strings.Contains(string(se.Body), apiKey) {
		t.Error("api key leaked into the stored non-2xx body")
	}
}

// TestBoundedErrorUTF8Safe pins that boundedError truncates a large multi-byte
// body on a UTF-8 rune boundary so the diagnostic is always valid UTF-8 and stays
// within the bound, never splitting a multi-byte character.
func TestBoundedErrorUTF8Safe(t *testing.T) {
	long := strings.Repeat("é", maxErrorBodyBytes+10) // 2-byte runes far past the bound
	body := append([]byte("head:"), []byte(long)...)

	out := boundedError(body)
	if !utf8.ValidString(out) {
		t.Fatalf("boundedError returned invalid UTF-8: %q", out)
	}
	if len(out) > maxErrorBodyBytes {
		t.Fatalf("boundedError output %d bytes > bound %d", len(out), maxErrorBodyBytes)
	}
	if !strings.HasPrefix(out, "head:") {
		t.Errorf("head of body lost in truncation: %q", out)
	}

	// Inputs at or under the bound pass through as-is (still valid UTF-8).
	if got := boundedError([]byte("fine")); got != "fine" {
		t.Errorf("short body changed: %q", got)
	}
}

// TestRuneTruncateBoundary verifies the low-level rune-boundary truncation used by
// boundedError: cutting mid-rune backs off to a valid boundary and never produces
// invalid UTF-8.
func TestRuneTruncateBoundary(t *testing.T) {
	// 6 bytes: 'a'(1) + 'é'(2) + '界'(3). Cutting mid-rune must back off to the
	// longest valid prefix, never splitting a rune or producing invalid UTF-8.
	s := "aé界"
	if out := runeTruncate(s, 4); out != "aé" {
		t.Errorf("runeTruncate(s,4) = %q, want %q", out, "aé")
	}
	if !utf8.ValidString(runeTruncate(s, 4)) {
		t.Error("runeTruncate(s,4) not valid UTF-8")
	}
	// Truncate to 2 bytes: must back off within 'é' to keep just 'a'.
	if out := runeTruncate(s, 2); out != "a" {
		t.Errorf("runeTruncate(s,2) = %q, want %q", out, "a")
	}
	if out := runeTruncate(s, 1); out != "a" {
		t.Errorf("runeTruncate(s,1) = %q, want %q", out, "a")
	}
	// Short input returns unchanged.
	if out := runeTruncate(s, 100); out != s {
		t.Errorf("runeTruncate under bound changed input: %q", out)
	}
}

// TestChatNon2xxBounded asserts the chat non-2xx path is bounded and sanitized
// exactly like metadata, so a misbehaving chat endpoint cannot force an unbounded
// body read or leak the key on the error path.
func TestChatNon2xxBounded(t *testing.T) {
	apiKey := "sk-chat-secret"
	// Include the key in the echoed body so the leak assertion is meaningful.
	// The key sits within the bounded read window so this is a real leak check.
	huge := append([]byte("leaked "+apiKey+" ..."), bytes.Repeat([]byte("B"), maxErrorBodyBytes*3)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write(huge)
	}))
	defer srv.Close()

	c := NewOpenRouterClient(apiKey, srv.URL+"/chat/completions")
	_, err := c.Chat(context.Background(), ChatRequest{
		Model:    "test/model",
		Messages: []ChatMessage{{Role: RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("Chat(non-2xx) = nil, want error")
	}
	var se *httpStatusError
	if !errors.As(err, &se) {
		t.Fatalf("error type = %T, want *httpStatusError", err)
	}
	if len(se.Body) > maxErrorBodyBytes {
		t.Errorf("bounded body too large: %d > %d", len(se.Body), maxErrorBodyBytes)
	}
	if strings.Contains(se.Error(), apiKey) {
		t.Error("api key leaked into the chat error (body contained the key)")
	}
	if strings.Contains(string(se.Body), apiKey) {
		t.Error("api key leaked into the stored chat non-2xx body")
	}
}

// TestNon2xxRedactionExpansionBounded pins the redaction-expansion guard: a
// SHORT secret repeated through the whole bounded read window EXPANDS the body on
// redaction (each byte becomes the 9-byte [REDACTED] token), so the byte cap must
// be enforced AGAIN after secret replacement with a UTF-8-safe cut. The stored
// body and every rendering stay within maxErrorBodyBytes, remain valid UTF-8, and
// never leak the secret (the secret "x" is not contained in "[REDACTED]", so the
// leak assertion is meaningful).
func TestNon2xxRedactionExpansionBounded(t *testing.T) {
	secret := "x"
	// 4096 one-byte secrets: redaction alone would expand this to 36 KiB, far past
	// the cap, so the post-redaction bound is the only thing keeping it at 4 KiB.
	body := bytes.Repeat([]byte(secret), maxErrorBodyBytes)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := NewOpenRouterClient(secret, srv.URL+"/chat/completions")
	_, err := c.Chat(context.Background(), ChatRequest{
		Model:    "test/model",
		Messages: []ChatMessage{{Role: RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("Chat(non-2xx) = nil, want error")
	}
	var se *httpStatusError
	if !errors.As(err, &se) {
		t.Fatalf("error type = %T, want *httpStatusError", err)
	}
	if len(se.Body) > maxErrorBodyBytes {
		t.Errorf("stored body after redaction too large: %d > %d", len(se.Body), maxErrorBodyBytes)
	}
	if !utf8.ValidString(string(se.Body)) {
		t.Errorf("stored body is not valid UTF-8: %q", string(se.Body))
	}
	if msg := se.Error(); len(msg) > maxErrorBodyBytes+64 {
		t.Errorf("rendered error message not bounded: %d bytes", len(msg))
	}
	if strings.Contains(string(se.Body), secret) {
		t.Error("secret leaked into the stored body after expansion redaction")
	}
	if strings.Contains(se.Error(), secret) {
		t.Error("secret leaked into the rendered error after expansion redaction")
	}
	// Every occurrence must have been replaced by the redaction token: the body is
	// a concatenation of [REDACTED] tokens (no partial secret can remain).
	if strings.Count(string(se.Body), "[REDACTED]") == 0 {
		t.Errorf("stored body carries no redaction tokens: %q", string(se.Body))
	}
}

// TestNon2xxInvalidUTF8BodyCappedAndValid pins that a non-2xx body carrying
// INVALID UTF-8 is never stored or rendered invalid: boundRedactedBody repairs
// broken sequences (U+FFFD) first and enforces the byte cap AFTER that
// normalization, even when the raw body is under cap but expands past it once
// repaired. The input is under maxErrorBodyBytes in raw bytes (so an
// under-cap short-circuit would have shipped the broken bytes unchanged), yet
// each invalid byte repairs to a 3-byte U+FFFD and blows past the cap — so the
// stored body must be both valid UTF-8 and re-bounded, and redaction of the
// echoed key must still hold.
func TestNon2xxInvalidUTF8BodyCappedAndValid(t *testing.T) {
	apiKey := "sk-invalid-utf8"
	// Under cap in raw bytes but full of invalid 0x80 bytes: normalization
	// expands it 3x past the cap, so the post-normalization bound is the only
	// thing keeping it at maxErrorBodyBytes, and a naive under-cap passthrough
	// would return invalid UTF-8.
	raw := append([]byte("key="+apiKey+"|"), bytes.Repeat([]byte("\x80"), maxErrorBodyBytes/2)...)
	if len(raw) > maxErrorBodyBytes {
		t.Fatalf("test precondition: raw body must start under cap, got %d", len(raw))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write(raw)
	}))
	defer srv.Close()

	c := NewOpenRouterClient(apiKey, srv.URL+"/chat/completions")
	_, err := c.Chat(context.Background(), ChatRequest{
		Model:    "test/model",
		Messages: []ChatMessage{{Role: RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatal("Chat(non-2xx invalid utf8) = nil, want error")
	}
	var se *httpStatusError
	if !errors.As(err, &se) {
		t.Fatalf("error type = %T, want *httpStatusError", err)
	}
	if len(se.Body) > maxErrorBodyBytes {
		t.Errorf("stored body after normalization too large: %d > %d", len(se.Body), maxErrorBodyBytes)
	}
	if !utf8.ValidString(string(se.Body)) {
		t.Errorf("stored body is NOT valid UTF-8 after repair: %q", string(se.Body))
	}
	if msg := se.Error(); !utf8.ValidString(msg) {
		t.Errorf("rendered error is NOT valid UTF-8: %q", msg)
	}
	if msg := se.Error(); len(msg) > maxErrorBodyBytes+64 {
		t.Errorf("rendered error message not bounded: %d bytes", len(msg))
	}
	// The repaired body must contain no U+FFFD beyond the cap window but MUST
	// carry the redaction token for the echoed key, and the key must never leak
	// into the stored body or the rendered error.
	if strings.Contains(string(se.Body), apiKey) {
		t.Error("api key leaked into the stored invalid-utf8 body")
	}
	if strings.Contains(se.Error(), apiKey) {
		t.Error("api key leaked into the rendered invalid-utf8 error")
	}
	if strings.Count(string(se.Body), "[REDACTED]") == 0 {
		t.Errorf("stored body carries no redaction token: %q", string(se.Body))
	}
}

// writeChunked relays body to w in fixed-size chunks, flushing each, without
// ever setting Content-Length. net/http therefore frames the response as chunked
// Transfer-Encoding: the client must cap by bytes actually read, never by a
// trusted length header.
func writeChunked(t *testing.T, w http.ResponseWriter, body []byte) {
	t.Helper()
	fl, ok := w.(http.Flusher)
	if !ok {
		t.Fatal("response writer is not an http.Flusher")
	}
	const chunk = 32 << 10
	for i := 0; i < len(body); i += chunk {
		end := i + chunk
		if end > len(body) {
			end = len(body)
		}
		if _, err := w.Write(body[i:end]); err != nil {
			return
		}
		fl.Flush()
	}
}

// oversizeHead builds a body strictly larger than maxSuccessBodyBytes+1 whose
// head carries a leak-probe marker and the API key, so a leak assertion on the
// error path is never vacuous (an oversize body whose first cap+1 bytes contain
// no marker would trivially pass).
func oversizeHead(marker, apiKey string) []byte {
	return append([]byte(marker+" "+apiKey+" "), bytes.Repeat([]byte("x"), maxSuccessBodyBytes+1+1024)...)
}

// assertOversizeError pins the contract shared by both successful-response
// paths: the exact stable sentinel, permanent (non-transient, never an
// *httpStatusError) classification, and zero API-key or body-marker leakage into
// the rendered error.
func assertOversizeError(t *testing.T, err error, marker, apiKey string) {
	t.Helper()
	if err == nil {
		t.Fatal("oversize 2xx response = nil error, want ErrResponseBodyTooLarge")
	}
	if !errors.Is(err, ErrResponseBodyTooLarge) {
		t.Fatalf("error = %v, want ErrResponseBodyTooLarge", err)
	}
	if IsTransient(err) {
		t.Errorf("oversize response classified as transient: %v", err)
	}
	var se *httpStatusError
	if errors.As(err, &se) {
		t.Errorf("oversize response error is an *httpStatusError, want permanent sentinel")
	}
	if msg := err.Error(); strings.Contains(msg, apiKey) || strings.Contains(msg, marker) {
		t.Errorf("oversize error leaks body content or key: %q", msg)
	}
}

// TestChatSuccessOversizeBounded pins that a successful chat response past the
// 4 MiB cap is rejected by bytes actually read — even when the endpoint sends
// chunked bytes with no trusted Content-Length — with the stable permanent
// sentinel and no key/body leakage.
func TestChatSuccessOversizeBounded(t *testing.T) {
	apiKey := "sk-chat-oversize"
	marker := "CHAT-OVERSIZE-MARKER"
	body := oversizeHead(marker, apiKey)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		writeChunked(t, w, body)
	}))
	defer srv.Close()

	c := NewOpenRouterClient(apiKey, srv.URL+"/chat/completions")
	_, err := c.Chat(context.Background(), ChatRequest{
		Model:    "test/model",
		Messages: []ChatMessage{{Role: RoleUser, Content: "hi"}},
	})
	assertOversizeError(t, err, marker, apiKey)
}

// TestModelsMetadataSuccessOversizeBounded is the /models twin of the chat
// oversize test: chunked bytes, no Content-Length, same stable sentinel.
func TestModelsMetadataSuccessOversizeBounded(t *testing.T) {
	apiKey := "sk-models-oversize"
	marker := "MODELS-OVERSIZE-MARKER"
	body := oversizeHead(marker, apiKey)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		writeChunked(t, w, body)
	}))
	defer srv.Close()

	c := NewOpenRouterClient(apiKey, srv.URL+"/chat/completions")
	_, err := c.ModelsMetadata(context.Background())
	assertOversizeError(t, err, marker, apiKey)
}

// TestReadSuccessBodyCaps pins the byte-cap helper directly: bodies at or under
// maxSuccessBodyBytes pass through, one byte over yields the permanent sentinel,
// and a failing reader propagates its error with no body content.
func TestReadSuccessBodyCaps(t *testing.T) {
	t.Run("under cap passes through", func(t *testing.T) {
		got, err := readSuccessBody(bytes.NewReader([]byte("small")))
		if err != nil {
			t.Fatalf("readSuccessBody(under cap) error: %v", err)
		}
		if string(got) != "small" {
			t.Errorf("body = %q, want %q", got, "small")
		}
	})

	t.Run("exactly at cap passes through", func(t *testing.T) {
		body := bytes.Repeat([]byte("a"), maxSuccessBodyBytes)
		got, err := readSuccessBody(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("readSuccessBody(at cap) error: %v", err)
		}
		if len(got) != maxSuccessBodyBytes {
			t.Errorf("body length = %d, want %d", len(got), maxSuccessBodyBytes)
		}
	})

	t.Run("cap plus one rejected", func(t *testing.T) {
		body := bytes.Repeat([]byte("b"), maxSuccessBodyBytes+1)
		_, err := readSuccessBody(bytes.NewReader(body))
		if !errors.Is(err, ErrResponseBodyTooLarge) {
			t.Errorf("error = %v, want ErrResponseBodyTooLarge", err)
		}
	})

	t.Run("read error propagates without body content", func(t *testing.T) {
		boom := errors.New("provider: probe read failure")
		got, err := readSuccessBody(&errAfterReader{remaining: 16, err: boom})
		if !errors.Is(err, boom) {
			t.Errorf("read error = %v, want to wrap %v", err, boom)
		}
		if got != nil {
			t.Errorf("body = %d bytes on error, want nil (no body content)", len(got))
		}
	})
}

// errAfterReader yields remaining bytes of 'z', then fails with err forever.
// It models a mid-stream transport failure.
type errAfterReader struct {
	remaining int
	err       error
}

func (r *errAfterReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, r.err
	}
	n := r.remaining
	if n > len(p) {
		n = len(p)
	}
	for i := 0; i < n; i++ {
		p[i] = 'z'
	}
	r.remaining -= n
	return n, nil
}
