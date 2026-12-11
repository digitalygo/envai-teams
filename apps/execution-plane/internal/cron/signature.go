package cron

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	AudienceControlPlane   = "control-plane"
	AudienceExecutionPlane = "execution-plane"
	HeaderAudience         = "X-Envai-Cron-Audience"
	HeaderTimestamp        = "X-Envai-Cron-Timestamp"
	HeaderNonce            = "X-Envai-Cron-Nonce"
	HeaderSignature        = "X-Envai-Cron-Signature"
	MaxBodyBytes           = 128 << 10
	maxNonceEntries        = 4096
	nonceLifetime          = 120 * time.Second
	timestampSkew          = 60 * time.Second
)

var (
	ErrNotConfigured = errors.New("cron service is not configured")
	ErrInvalidAuth   = errors.New("invalid cron service authentication")
	ErrReplay        = errors.New("cron service request replayed")
	ErrInvalidURL    = errors.New("invalid cron control-plane URL")
	noncePattern     = regexp.MustCompile(`^[0-9a-f]{32}$`)
	timestampPattern = regexp.MustCompile(`^[0-9]{1,12}$`)
	signaturePattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type Authenticator struct {
	secret []byte
	now    func() time.Time
	random func([]byte) (int, error)
	mu     sync.Mutex
	nonces map[string]time.Time
}

func NewAuthenticator(secret string) *Authenticator {
	configured := len(secret) >= 32
	for _, value := range []byte(secret) {
		if value > 0x7f {
			configured = false
			break
		}
	}
	if strings.TrimSpace(secret) == "" {
		configured = false
	}
	if !configured {
		return &Authenticator{}
	}
	return &Authenticator{secret: []byte(secret), now: time.Now, random: readRandom, nonces: make(map[string]time.Time)}
}

func (a *Authenticator) Configured() bool {
	return len(a.secret) >= 32
}

func (a *Authenticator) Headers(audience, method, path string, body []byte) (http.Header, error) {
	if !a.Configured() {
		return nil, ErrNotConfigured
	}
	if !validAudience(audience) || !validSigningPath(path) || strings.Contains(path, "?") || strings.Contains(path, "#") {
		return nil, ErrInvalidAuth
	}
	buffer := make([]byte, 16)
	if _, err := a.random(buffer); err != nil {
		return nil, fmt.Errorf("cron: nonce generation failed: %w", err)
	}
	timestamp := strconv.FormatInt(a.now().Unix(), 10)
	nonce := hex.EncodeToString(buffer)
	headers := make(http.Header)
	headers.Set(HeaderAudience, audience)
	headers.Set(HeaderTimestamp, timestamp)
	headers.Set(HeaderNonce, nonce)
	headers.Set(HeaderSignature, a.Signature(audience, timestamp, nonce, method, path, body))
	return headers, nil
}

func (a *Authenticator) VerifyRequest(request *http.Request, expectedAudience string, body io.Reader) ([]byte, error) {
	if !a.Configured() {
		return nil, ErrNotConfigured
	}
	if request == nil || request.URL == nil || request.URL.User != nil || request.URL.Opaque != "" || body == nil || !validAudience(expectedAudience) {
		return nil, ErrInvalidAuth
	}
	if request.URL.RawQuery != "" || request.URL.ForceQuery || request.URL.Fragment != "" {
		return nil, ErrInvalidAuth
	}
	path := request.URL.EscapedPath()
	if !validSigningPath(path) || strings.Contains(path, "?") || strings.Contains(path, "#") {
		return nil, ErrInvalidAuth
	}
	if request.Method == "" || request.Method != strings.ToUpper(request.Method) {
		return nil, ErrInvalidAuth
	}
	limited := io.LimitReader(body, MaxBodyBytes+1)
	contents, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("cron: read request body: %w", err)
	}
	if len(contents) > MaxBodyBytes {
		return nil, ErrBodyTooLarge
	}
	audience, audienceOK := singleHeader(request.Header, HeaderAudience)
	timestamp, timestampOK := singleHeader(request.Header, HeaderTimestamp)
	nonce, nonceOK := singleHeader(request.Header, HeaderNonce)
	signature, signatureOK := singleHeader(request.Header, HeaderSignature)
	if !audienceOK || !timestampOK || !nonceOK || !signatureOK || audience != expectedAudience || !timestampPattern.MatchString(timestamp) || !noncePattern.MatchString(nonce) || !signaturePattern.MatchString(signature) {
		return nil, ErrInvalidAuth
	}
	issued, err := strconv.ParseInt(timestamp, 10, 64)
	now := a.now().Unix()
	skewSeconds := int64(timestampSkew / time.Second)
	if err != nil || issued < now-skewSeconds || issued > now+skewSeconds {
		return nil, ErrInvalidAuth
	}
	if !hmac.Equal([]byte(a.Signature(audience, timestamp, nonce, request.Method, path, contents)), []byte(signature)) {
		return nil, ErrInvalidAuth
	}
	if err := a.consumeNonce(audience + ":" + nonce); err != nil {
		return nil, err
	}
	return contents, nil
}

func (a *Authenticator) Signature(audience, timestamp, nonce, method, path string, body []byte) string {
	digest := sha256.Sum256(body)
	canonical := strings.Join([]string{
		audience,
		timestamp,
		nonce,
		strings.ToUpper(method),
		path,
		hex.EncodeToString(digest[:]),
	}, "\n")
	mac := hmac.New(sha256.New, a.secret)
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *Authenticator) consumeNonce(key string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for nonce, expires := range a.nonces {
		if !expires.After(now) {
			delete(a.nonces, nonce)
		}
	}
	if _, ok := a.nonces[key]; ok {
		return ErrReplay
	}
	if len(a.nonces) >= maxNonceEntries {
		return ErrNonceCapacity
	}
	a.nonces[key] = now.Add(nonceLifetime)
	return nil
}

func singleHeader(headers http.Header, key string) (string, bool) {
	values := headers.Values(key)
	if len(values) != 1 {
		return "", false
	}
	return values[0], true
}

func validAudience(audience string) bool {
	return audience == AudienceControlPlane || audience == AudienceExecutionPlane
}

func validSigningPath(path string) bool {
	return strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") && !strings.Contains(path, "@")
}

var (
	ErrBodyTooLarge  = errors.New("cron request body too large")
	ErrNonceCapacity = errors.New("cron nonce capacity reached")
)

func readRandom(buffer []byte) (int, error) {
	return rand.Read(buffer)
}
