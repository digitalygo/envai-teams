package auth

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// ErrUnknownKey reports a kid missing from the JWKS document after refresh.
var ErrUnknownKey = errors.New("unknown signing key")

type jwk struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
}

type jwkDocument struct {
	Keys []jwk `json:"keys"`
}

// JWKSClient fetches and caches the control plane signing keys.
//
// The mutex only guards in-memory state; network fetches happen outside the
// lock. Concurrent unknown-kid lookups share a single in-flight refresh, and
// a refresh cooldown prevents amplification: after any refresh attempt, an
// unknown kid is rejected without a fetch until the cooldown elapses. The
// leader's shared fetches run on a context detached from caller cancellation,
// so a disconnecting caller cannot abort or poison the shared refresh.
type JWKSClient struct {
	url        string
	httpClient *http.Client
	ttl        time.Duration
	cooldown   time.Duration

	mu          sync.Mutex
	doc         *jwkDocument
	fetchedAt   time.Time
	lastRefresh time.Time
	lastErr     error
	refreshing  bool
	refreshWait chan struct{}
}

// NewJWKSClient builds a client for the given JWKS URL with the given cache
// TTL and the default refresh cooldown. A nil httpClient uses
// http.DefaultClient.
func NewJWKSClient(url string, ttl time.Duration, httpClient *http.Client) *JWKSClient {
	return NewJWKSClientWithCooldown(url, ttl, DefaultJWKSRefreshCooldown, httpClient)
}

// NewJWKSClientWithCooldown builds a client with an explicit refresh
// cooldown. A cooldown of zero disables the cooldown gate.
func NewJWKSClientWithCooldown(url string, ttl, cooldown time.Duration, httpClient *http.Client) *JWKSClient {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &JWKSClient{url: url, ttl: ttl, cooldown: cooldown, httpClient: httpClient}
}

// Key returns the Ed25519 public key for kid.
//
// A fresh cached document that already contains kid returns immediately with
// zero fetches. A fresh document missing kid triggers exactly one refresh
// fetch, after which the lookup is retried once. An absent or stale document
// is fetched first; if the kid is still missing, one retry fetch is issued
// before ErrUnknownKey is returned.
//
// Concurrent calls share a single in-flight refresh (dedup), and after a
// refresh attempt, subsequent unknown-kid calls within the cooldown are
// rejected without any fetch. A kid present in the cached document still
// resolves without fetching while the cooldown is active.
func (c *JWKSClient) Key(ctx context.Context, kid string) (ed25519.PublicKey, error) {
	c.mu.Lock()

	if k, ok := c.resolveCachedLocked(kid); ok {
		c.mu.Unlock()
		return k, nil
	}

	if c.refreshing {
		wait := c.refreshWait
		c.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return c.resolveAfterRefresh(ctx, kid)
	}

	if c.cooldown > 0 && time.Since(c.lastRefresh) < c.cooldown {
		lastErr := c.lastErr
		c.mu.Unlock()
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, ErrUnknownKey
	}

	freshBefore := c.doc != nil && time.Since(c.fetchedAt) < c.ttl
	c.refreshing = true
	wait := make(chan struct{})
	c.refreshWait = wait
	c.mu.Unlock()

	// The leader fetches with a service-owned context detached from caller
	// cancellation: a disconnecting caller must not abort the shared refresh
	// and poison the cooldown state. The http.Client timeout still bounds it.
	fetchCtx := context.WithoutCancel(ctx)

	doc, err := c.fetch(fetchCtx)
	c.recordRefresh(doc, err, time.Now())
	if err != nil {
		c.finishRefresh(wait)
		return nil, err
	}
	if k := findKey(doc, kid); k != nil {
		c.finishRefresh(wait)
		return k, nil
	}
	if freshBefore {
		// A fresh document was refreshed once: the retry is done, reject.
		c.finishRefresh(wait)
		return nil, ErrUnknownKey
	}

	// Initial document was absent or stale: one retry before rejecting.
	doc, err = c.fetch(fetchCtx)
	c.recordRefresh(doc, err, time.Now())
	if err != nil {
		c.finishRefresh(wait)
		return nil, err
	}
	if k := findKey(doc, kid); k != nil {
		c.finishRefresh(wait)
		return k, nil
	}
	c.finishRefresh(wait)
	return nil, ErrUnknownKey
}

// resolveCachedLocked returns the cached key for kid without any network
// access. A fresh document always resolves; a stale document resolves while
// the refresh cooldown is active so that a valid kid keeps working without
// amplification.
func (c *JWKSClient) resolveCachedLocked(kid string) (ed25519.PublicKey, bool) {
	if c.doc == nil {
		return nil, false
	}
	k := findKey(c.doc, kid)
	if k == nil {
		return nil, false
	}
	now := time.Now()
	if now.Sub(c.fetchedAt) < c.ttl || (c.cooldown > 0 && now.Sub(c.lastRefresh) < c.cooldown) {
		return k, true
	}
	return nil, false
}

// resolveAfterRefresh is used by callers that waited on an in-flight refresh.
// It never fetches: the shared refresh already populated the final state.
func (c *JWKSClient) resolveAfterRefresh(ctx context.Context, kid string) (ed25519.PublicKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.doc != nil {
		if k := findKey(c.doc, kid); k != nil {
			return k, nil
		}
	}
	if err := c.lastErr; err != nil {
		return nil, err
	}
	return nil, ErrUnknownKey
}

func (c *JWKSClient) recordRefresh(doc *jwkDocument, err error, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if doc != nil {
		c.doc = doc
		c.fetchedAt = at
	}
	c.lastRefresh = at
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		// A cancellation or deadline is recorded as an attempt but never as
		// a poison error: the cooldown replays ErrUnknownKey, not this
		// error. Fail-closed semantics are unchanged.
		c.lastErr = nil
		return
	}
	c.lastErr = err
}

func (c *JWKSClient) finishRefresh(wait chan struct{}) {
	c.mu.Lock()
	c.refreshing = false
	c.refreshWait = nil
	c.mu.Unlock()
	close(wait)
}

func findKey(doc *jwkDocument, kid string) ed25519.PublicKey {
	if doc == nil {
		return nil
	}
	for _, k := range doc.Keys {
		if k.Kid != kid || k.Kty != "OKP" || k.Crv != "Ed25519" {
			continue
		}
		x, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil || len(x) != ed25519.PublicKeySize {
			return nil
		}
		return ed25519.PublicKey(x)
	}
	return nil
}

func (c *JWKSClient) fetch(ctx context.Context) (*jwkDocument, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, fmt.Errorf("jwks request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jwks fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jwks fetch: status %d", resp.StatusCode)
	}
	var doc jwkDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("jwks decode: %w", err)
	}
	return &doc, nil
}
