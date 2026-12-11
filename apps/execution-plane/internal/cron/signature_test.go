package cron

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

type signatureVectorFile struct {
	Secret  string `json:"secret"`
	Vectors []struct {
		Audience  string `json:"audience"`
		Timestamp int64  `json:"timestamp"`
		Nonce     string `json:"nonce"`
		Method    string `json:"method"`
		Path      string `json:"path"`
		Body      string `json:"body"`
		Signature string `json:"signature"`
	} `json:"vectors"`
}

func TestSharedSignatureVectors(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "packages", "contracts", "cron-service-signature.json")
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read shared vectors: %v", err)
	}
	var vectors signatureVectorFile
	if err := json.Unmarshal(contents, &vectors); err != nil {
		t.Fatalf("decode shared vectors: %v", err)
	}
	if len(vectors.Vectors) == 0 {
		t.Fatal("shared vector file contains no vectors")
	}
	auth := NewAuthenticator(vectors.Secret)
	for _, vector := range vectors.Vectors {
		vector := vector
		t.Run(vector.Audience+" "+vector.Path, func(t *testing.T) {
			got := auth.Signature(vector.Audience, strconvInt(vector.Timestamp), vector.Nonce, vector.Method, vector.Path, []byte(vector.Body))
			if got != vector.Signature {
				t.Fatalf("signature = %q, want %q", got, vector.Signature)
			}
			request := signedVectorRequest(t, vector)
			auth.now = func() time.Time { return time.Unix(vector.Timestamp, 0) }
			verified, err := auth.VerifyRequest(request, vector.Audience, strings.NewReader(vector.Body))
			if err != nil {
				t.Fatalf("VerifyRequest() error = %v", err)
			}
			if string(verified) != vector.Body {
				t.Fatalf("verified body = %q, want %q", verified, vector.Body)
			}
			if _, err := auth.VerifyRequest(signedVectorRequest(t, vector), vector.Audience, strings.NewReader(vector.Body)); !errors.Is(err, ErrReplay) {
				t.Fatalf("replay error = %v, want ErrReplay", err)
			}
		})
	}
}

func signedVectorRequest(t *testing.T, vector struct {
	Audience  string `json:"audience"`
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	Body      string `json:"body"`
	Signature string `json:"signature"`
}) *http.Request {
	t.Helper()
	requestURL, err := url.Parse("https://control-plane" + vector.Path)
	if err != nil {
		t.Fatalf("parse vector path: %v", err)
	}
	request := &http.Request{Method: vector.Method, URL: requestURL, Header: make(http.Header)}
	request.Header.Set(HeaderAudience, vector.Audience)
	request.Header.Set(HeaderTimestamp, strconvInt(vector.Timestamp))
	request.Header.Set(HeaderNonce, vector.Nonce)
	request.Header.Set(HeaderSignature, vector.Signature)
	return request
}

func TestAuthenticatorRejectsTamperingAndInvalidHeaders(t *testing.T) {
	secret := "envai-cron-vector-secret-0123456789abcdef"
	fixed := time.Unix(1760000000, 0)
	cases := []struct {
		name   string
		mutate func(*http.Request, *strings.Reader)
	}{
		{name: "method", mutate: func(request *http.Request, _ *strings.Reader) { request.Method = http.MethodGet }},
		{name: "path", mutate: func(request *http.Request, _ *strings.Reader) { request.URL.Path += "/changed" }},
		{name: "audience", mutate: func(request *http.Request, _ *strings.Reader) {
			request.Header.Set(HeaderAudience, AudienceExecutionPlane)
		}},
		{name: "signature", mutate: func(request *http.Request, _ *strings.Reader) {
			request.Header.Set(HeaderSignature, strings.Repeat("0", 64))
		}},
		{name: "timestamp", mutate: func(request *http.Request, _ *strings.Reader) { request.Header.Set(HeaderTimestamp, "not-a-timestamp") }},
		{name: "timestamp outside skew", mutate: func(request *http.Request, _ *strings.Reader) { request.Header.Set(HeaderTimestamp, "999999999999") }},
		{name: "duplicate signature header", mutate: func(request *http.Request, _ *strings.Reader) {
			request.Header.Add(HeaderSignature, request.Header.Get(HeaderSignature))
		}},
		{name: "duplicate audience header", mutate: func(request *http.Request, _ *strings.Reader) {
			request.Header.Add(HeaderAudience, request.Header.Get(HeaderAudience))
		}},

		{name: "nonce", mutate: func(request *http.Request, _ *strings.Reader) {
			request.Header.Set(HeaderNonce, strings.ToUpper(strings.Repeat("a", 32)))
		}},
		{name: "query", mutate: func(request *http.Request, _ *strings.Reader) { request.URL.RawQuery = "x=1" }},
		{name: "fragment", mutate: func(request *http.Request, _ *strings.Reader) { request.URL.Fragment = "x" }},
		{name: "body", mutate: func(_ *http.Request, body *strings.Reader) { *body = *strings.NewReader(`{"changed":true}`) }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			auth := NewAuthenticator(secret)
			auth.now = func() time.Time { return fixed }
			body := `{"action":"list"}`
			headers, err := auth.Headers(AudienceControlPlane, http.MethodPost, "/internal/v1/crons/tool", []byte(body))
			if err != nil {
				t.Fatalf("Headers() error = %v", err)
			}
			requestURL, _ := url.Parse("https://control-plane/internal/v1/crons/tool")
			request := &http.Request{Method: http.MethodPost, URL: requestURL, Header: headers}
			reader := strings.NewReader(body)
			test.mutate(request, reader)
			if _, err := auth.VerifyRequest(request, AudienceControlPlane, reader); !errors.Is(err, ErrInvalidAuth) {
				t.Fatalf("VerifyRequest() error = %v, want ErrInvalidAuth", err)
			}
		})
	}
	for _, headers := range []map[string]string{
		{},
		{HeaderAudience: AudienceControlPlane},
		{HeaderAudience: AudienceControlPlane, HeaderTimestamp: "1", HeaderNonce: "bad", HeaderSignature: "bad"},
	} {
		auth := NewAuthenticator(secret)
		auth.now = func() time.Time { return fixed }
		request := &http.Request{Method: http.MethodPost, URL: &url.URL{Path: "/internal/v1/crons/tool"}, Header: make(http.Header)}
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		if _, err := auth.VerifyRequest(request, AudienceControlPlane, strings.NewReader("{}")); !errors.Is(err, ErrInvalidAuth) {
			t.Errorf("missing/malformed headers error = %v, want ErrInvalidAuth", err)
		}
	}
}

func TestAuthenticatorRejectsExpiredTimestampAndOversizedBody(t *testing.T) {
	auth := NewAuthenticator("envai-cron-vector-secret-0123456789abcdef")
	auth.now = func() time.Time { return time.Unix(1760000000, 0) }
	body := []byte(`{}`)
	headers, err := auth.Headers(AudienceExecutionPlane, http.MethodPost, "/internal/v1/crons/occurrences/occ_01J5ABCDEFGHJKMNPQRSTVWXYZ/deliver", body)
	if err != nil {
		t.Fatalf("Headers() error = %v", err)
	}
	requestURL, _ := url.Parse("https://execution-plane/internal/v1/crons/occurrences/occ_01J5ABCDEFGHJKMNPQRSTVWXYZ/deliver")
	request := &http.Request{Method: http.MethodPost, URL: requestURL, Header: headers}
	auth.now = func() time.Time { return time.Unix(1760000061, 0) }
	if _, err := auth.VerifyRequest(request, AudienceExecutionPlane, strings.NewReader(string(body))); !errors.Is(err, ErrInvalidAuth) {
		t.Fatalf("expired VerifyRequest() error = %v, want ErrInvalidAuth", err)
	}
	large := strings.Repeat("x", MaxBodyBytes+1)
	if _, err := auth.VerifyRequest(request, AudienceExecutionPlane, strings.NewReader(large)); !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("oversized VerifyRequest() error = %v, want ErrBodyTooLarge", err)
	}
}

func TestAuthenticatorConfigurationPathAndNonceBounds(t *testing.T) {
	unconfigured := NewAuthenticator("")
	if unconfigured.Configured() || NewAuthenticator(strings.Repeat("x", 31)).Configured() || NewAuthenticator(strings.Repeat("é", 32)).Configured() {
		t.Fatal("invalid secrets configured the authenticator")
	}
	request := &http.Request{Method: http.MethodPost, URL: &url.URL{Path: "/path"}, Header: make(http.Header)}
	if _, err := unconfigured.VerifyRequest(request, AudienceControlPlane, strings.NewReader("{}")); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("unconfigured VerifyRequest() error = %v, want ErrNotConfigured", err)
	}
	auth := NewAuthenticator(strings.Repeat("a", 32))
	auth.now = func() time.Time { return time.Unix(10, 0) }
	if _, err := auth.Headers(AudienceControlPlane, http.MethodPost, "/path?x=1", []byte("{}")); !errors.Is(err, ErrInvalidAuth) {
		t.Fatalf("query signing path error = %v, want ErrInvalidAuth", err)
	}
	auth.random = func([]byte) (int, error) { return 0, errors.New("random unavailable") }
	if _, err := auth.Headers(AudienceControlPlane, http.MethodPost, "/path", []byte("{}")); err == nil {
		t.Fatal("Headers() succeeded with failing random source")
	}
	auth.random = readRandom
	for i := 0; i < maxNonceEntries; i++ {
		auth.nonces[strconvInt(int64(i))] = time.Unix(10+int64(nonceLifetime/time.Second), 0)
	}
	if err := auth.consumeNonce("overflow"); !errors.Is(err, ErrNonceCapacity) {
		t.Fatalf("full nonce cache error = %v, want ErrNonceCapacity", err)
	}
	auth.now = func() time.Time { return time.Unix(130, 0) }
	if err := auth.consumeNonce("after-expiry"); err != nil {
		t.Fatalf("expired nonce cache error = %v", err)
	}
	if len(auth.nonces) != 1 {
		t.Fatalf("nonce cache size after expiry = %d, want 1", len(auth.nonces))
	}
}

func strconvInt(value int64) string {
	return strconv.FormatInt(value, 10)
}
