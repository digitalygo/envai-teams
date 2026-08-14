package auth

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func jwksDocument(keys ...jwk) string {
	doc, _ := json.Marshal(jwkDocument{Keys: keys})
	return string(doc)
}

func ed25519JWK(t *testing.T, priv ed25519.PrivateKey, kid string) jwk {
	t.Helper()
	pub := priv.Public().(ed25519.PublicKey)
	return jwk{
		Kty: "OKP",
		Crv: "Ed25519",
		X:   base64.RawURLEncoding.EncodeToString(pub),
		Kid: kid,
		Use: "sig",
		Alg: "EdDSA",
	}
}

func TestJWKSKeyCachesWithinTTL(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, kid))))
	}))
	defer srv.Close()

	client := NewJWKSClient(srv.URL, time.Hour, srv.Client())

	key1, err := client.Key(context.Background(), kid)
	if err != nil {
		t.Fatalf("first Key() error = %v", err)
	}
	before := hits.Load()

	key2, err := client.Key(context.Background(), kid)
	if err != nil {
		t.Fatalf("second Key() error = %v", err)
	}

	if got := hits.Load() - before; got != 0 {
		t.Errorf("fresh-hit Key() fetches = %d, want 0 (cached within TTL)", got)
	}
	if hits.Load() != 1 {
		t.Errorf("jwks fetches = %d, want 1 (cached within TTL)", hits.Load())
	}
	if !key1.Equal(key2) {
		t.Error("cached key differs from first fetch")
	}
}

func TestJWKSFreshMissSingleRefreshSucceeds(t *testing.T) {
	t.Parallel()

	const setupKid = "sig_setup"
	priv := newTestKey(t)
	kid := testSigningKeyID()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			// Populate a fresh document without the requested kid.
			_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, setupKid))))
			return
		}
		// The refresh fetch serves the requested kid.
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, kid))))
	}))
	defer srv.Close()

	// The cooldown must elapse between the setup refresh and the test call,
	// otherwise the unknown kid would be rejected without a fetch.
	client := NewJWKSClientWithCooldown(srv.URL, time.Hour, time.Millisecond, srv.Client())

	if _, err := client.Key(context.Background(), setupKid); err != nil {
		t.Fatalf("setup Key() error = %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	before := hits.Load()

	key, err := client.Key(context.Background(), kid)
	if err != nil {
		t.Fatalf("Key() error = %v, want success after single refresh", err)
	}
	if len(key) != ed25519.PublicKeySize {
		t.Errorf("key length = %d", len(key))
	}
	if got := hits.Load() - before; got != 1 {
		t.Errorf("fresh-miss Key() fetches = %d, want exactly 1 refresh", got)
	}
}

func TestJWKSFreshMissSingleRefreshRejects(t *testing.T) {
	t.Parallel()

	const setupKid = "sig_setup"
	priv := newTestKey(t)
	kid := testSigningKeyID()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		// The document never contains the requested kid.
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, setupKid))))
	}))
	defer srv.Close()

	client := NewJWKSClientWithCooldown(srv.URL, time.Hour, time.Millisecond, srv.Client())

	if _, err := client.Key(context.Background(), setupKid); err != nil {
		t.Fatalf("setup Key() error = %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	before := hits.Load()

	_, err := client.Key(context.Background(), kid)
	if !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("Key() error = %v, want ErrUnknownKey", err)
	}
	if got := hits.Load() - before; got != 1 {
		t.Errorf("fresh-miss Key() fetches = %d, want exactly 1 refresh", got)
	}
}

func TestJWKSAbsentDocFirstFetchMissRetrySucceeds(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		doc := jwksDocument(ed25519JWK(t, priv, kid))
		if hits.Add(1) == 1 {
			// First fetch (no cached document) misses the kid.
			doc = jwksDocument()
		}
		_, _ = w.Write([]byte(doc))
	}))
	defer srv.Close()

	client := NewJWKSClient(srv.URL, time.Hour, srv.Client())

	key, err := client.Key(context.Background(), kid)
	if err != nil {
		t.Fatalf("Key() error = %v, want success after one retry", err)
	}
	if len(key) != ed25519.PublicKeySize {
		t.Errorf("key length = %d", len(key))
	}
	if hits.Load() != 2 {
		t.Errorf("jwks fetches = %d, want exactly 2 (first fetch miss, one retry)", hits.Load())
	}
}

func TestJWKSAbsentDocMissRetryMissRejects(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, kid))))
	}))
	defer srv.Close()

	client := NewJWKSClient(srv.URL, time.Hour, srv.Client())

	_, err := client.Key(context.Background(), "sig_other")
	if !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("Key() error = %v, want ErrUnknownKey", err)
	}
	if hits.Load() != 2 {
		t.Errorf("jwks fetches = %d, want exactly 2 (first fetch miss, retry miss)", hits.Load())
	}
}

func TestJWKSExpiredTTLRefetches(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, kid))))
	}))
	defer srv.Close()

	// A 1ms cooldown keeps the second call outside the cooldown gate so the
	// TTL expiry alone drives the refetch.
	client := NewJWKSClientWithCooldown(srv.URL, 20*time.Millisecond, time.Millisecond, srv.Client())

	if _, err := client.Key(context.Background(), kid); err != nil {
		t.Fatalf("first Key() error = %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if _, err := client.Key(context.Background(), kid); err != nil {
		t.Fatalf("second Key() error = %v", err)
	}
	if hits.Load() != 2 {
		t.Errorf("jwks fetches = %d, want 2 (TTL expired)", hits.Load())
	}
}

func TestJWKSFetchError(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, kid))))
	}))
	defer srv.Close()

	client := NewJWKSClient(srv.URL, time.Hour, srv.Client())

	if _, err := client.Key(context.Background(), kid); err == nil {
		t.Fatal("Key() error = nil, want fetch error")
	}
}

func TestJWKSInvalidKeyMaterial(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	j := ed25519JWK(t, priv, kid)
	j.Crv = "Ed448"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(jwksDocument(j)))
	}))
	defer srv.Close()

	client := NewJWKSClient(srv.URL, time.Hour, srv.Client())

	if _, err := client.Key(context.Background(), kid); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("Key() error = %v, want ErrUnknownKey for non-Ed25519 key", err)
	}
}

func TestJWKSConcurrentUnknownKidSingleFetch(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, "sig_setup"))))
	}))
	defer srv.Close()

	client := NewJWKSClient(srv.URL, time.Hour, srv.Client())

	const callers = 10
	errs := make(chan error, callers)
	start := make(chan struct{})
	for i := 0; i < callers; i++ {
		go func() {
			<-start
			_, err := client.Key(context.Background(), "sig_unknown")
			errs <- err
		}()
	}
	close(start)

	for i := 0; i < callers; i++ {
		if err := <-errs; !errors.Is(err, ErrUnknownKey) {
			t.Errorf("Key() error = %v, want ErrUnknownKey", err)
		}
	}

	if got := hits.Load(); got != 2 {
		t.Errorf("jwks fetches = %d, want 2 (shared refresh + single retry for %d callers)", got, callers)
	}
}

func TestJWKSRefreshCooldownBlocksRefetch(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, "sig_setup"))))
	}))
	defer srv.Close()

	client := NewJWKSClientWithCooldown(srv.URL, time.Hour, 50*time.Millisecond, srv.Client())

	// Absent document: first fetch miss + retry miss = 2 fetches.
	_, err := client.Key(context.Background(), "sig_unknown")
	if !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("first Key() error = %v, want ErrUnknownKey", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("fetches after first Key() = %d, want 2", hits.Load())
	}

	// Within the cooldown: unknown kid is rejected with zero fetches.
	_, err = client.Key(context.Background(), "sig_unknown")
	if !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("cooldown Key() error = %v, want ErrUnknownKey", err)
	}
	if hits.Load() != 2 {
		t.Errorf("fetches within cooldown = %d, want 2 (no amplification)", hits.Load())
	}

	// After the cooldown elapses a fetch is allowed again. The document is
	// fresh, so the fresh-miss contract applies: exactly one refresh fetch.
	time.Sleep(60 * time.Millisecond)
	_, err = client.Key(context.Background(), "sig_unknown")
	if !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("post-cooldown Key() error = %v, want ErrUnknownKey", err)
	}
	if hits.Load() != 3 {
		t.Errorf("fetches after cooldown = %d, want 3 (refresh allowed again)", hits.Load())
	}
}

func TestJWKSRefreshCooldownReturnsLastFetchError(t *testing.T) {
	t.Parallel()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewJWKSClientWithCooldown(srv.URL, time.Hour, time.Minute, srv.Client())

	if _, err := client.Key(context.Background(), "sig_unknown"); err == nil {
		t.Fatal("first Key() error = nil, want fetch error")
	}

	// Within the cooldown the previous fetch error is returned, no refetch.
	_, err := client.Key(context.Background(), "sig_unknown")
	if err == nil {
		t.Fatal("cooldown Key() error = nil, want fetch error")
	}
	if hits.Load() != 1 {
		t.Errorf("fetches within cooldown = %d, want 1 (no amplification)", hits.Load())
	}
}

func TestJWKSValidKidResolvesDuringCooldown(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, kid))))
	}))
	defer srv.Close()

	// TTL expires quickly but the cooldown stays long.
	client := NewJWKSClientWithCooldown(srv.URL, 20*time.Millisecond, time.Hour, srv.Client())

	if _, err := client.Key(context.Background(), kid); err != nil {
		t.Fatalf("first Key() error = %v", err)
	}
	time.Sleep(30 * time.Millisecond) // document is now stale

	// Stale but present and inside the cooldown: resolve without fetching.
	if _, err := client.Key(context.Background(), kid); err != nil {
		t.Fatalf("second Key() error = %v, want cached resolution", err)
	}
	if hits.Load() != 1 {
		t.Errorf("jwks fetches = %d, want 1 (no refetch during cooldown)", hits.Load())
	}
}

func TestJWKSRotationAppearsOnRetry(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			// The rotated key is not yet published.
			_, _ = w.Write([]byte(jwksDocument()))
			return
		}
		// The retry fetch sees the rotated key.
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, kid))))
	}))
	defer srv.Close()

	client := NewJWKSClient(srv.URL, time.Hour, srv.Client())

	key, err := client.Key(context.Background(), kid)
	if err != nil {
		t.Fatalf("Key() error = %v, want success after rotation appears on retry", err)
	}
	if len(key) != ed25519.PublicKeySize {
		t.Errorf("key length = %d", len(key))
	}
	if hits.Load() != 2 {
		t.Errorf("jwks fetches = %d, want 2 (first fetch miss, retry sees rotation)", hits.Load())
	}
}

func TestJWKSZeroCooldownDisablesGate(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, "sig_setup"))))
	}))
	defer srv.Close()

	// A zero cooldown disables the gate: every unknown-kid call refreshes.
	client := NewJWKSClientWithCooldown(srv.URL, time.Hour, 0, srv.Client())

	for i, wantHits := range []int32{2, 3, 4} {
		_, err := client.Key(context.Background(), "sig_unknown")
		if !errors.Is(err, ErrUnknownKey) {
			t.Fatalf("call %d Key() error = %v, want ErrUnknownKey", i+1, err)
		}
		if got := hits.Load(); got != wantHits {
			t.Errorf("call %d fetches = %d, want %d (gate disabled, fetch-count contract)", i+1, got, wantHits)
		}
	}
}

func TestJWKSLeaderCancellationDoesNotPoisonState(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	entered := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, kid))))
	}))
	defer srv.Close()

	client := NewJWKSClient(srv.URL, time.Hour, srv.Client())

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		key, err := client.Key(ctx, kid)
		if err != nil {
			result <- err
			return
		}
		if len(key) != ed25519.PublicKeySize {
			result <- errors.New("wrong key length")
			return
		}
		result <- nil
	}()

	<-entered // the shared fetch is in flight
	cancel()  // the leader's caller disconnects mid-fetch

	if err := <-result; err != nil {
		t.Fatalf("leader Key() error = %v, want success despite caller cancellation", err)
	}

	// A subsequent healthy caller resolves from the shared state.
	key, err := client.Key(context.Background(), kid)
	if err != nil {
		t.Fatalf("subsequent Key() error = %v, want success", err)
	}
	if len(key) != ed25519.PublicKeySize {
		t.Errorf("key length = %d", len(key))
	}
}

func TestJWKSRefreshCancellationErrorNotReplayed(t *testing.T) {
	t.Parallel()

	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-block // never respond: the fetch times out
	}))
	defer func() {
		close(block)
		srv.Close()
	}()

	client := NewJWKSClientWithCooldown(srv.URL, time.Hour, time.Minute,
		&http.Client{Timeout: 30 * time.Millisecond})

	// The first caller sees the real fetch (timeout) error.
	_, err := client.Key(context.Background(), "sig_unknown")
	if err == nil {
		t.Fatal("first Key() error = nil, want fetch error")
	}

	// Within the cooldown the failure is replayed as ErrUnknownKey, not as
	// the deadline/cancellation error.
	_, err = client.Key(context.Background(), "sig_unknown")
	if !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("cooldown Key() error = %v, want ErrUnknownKey", err)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		t.Errorf("cooldown Key() error = %v, want no cancellation poison", err)
	}
}

func TestJWKSRecordRefreshIgnoresCancellationErrors(t *testing.T) {
	t.Parallel()

	client := NewJWKSClient("http://unused", time.Hour, nil)
	at := time.Unix(1000, 0)

	for _, poison := range []error{context.Canceled, context.DeadlineExceeded} {
		client.recordRefresh(nil, poison, at)
		client.mu.Lock()
		lastErr, lastRefresh := client.lastErr, client.lastRefresh
		client.mu.Unlock()
		if lastErr != nil {
			t.Errorf("lastErr = %v, want nil for %v", lastErr, poison)
		}
		if !lastRefresh.Equal(at) {
			t.Errorf("lastRefresh = %v, want %v (attempt recorded)", lastRefresh, at)
		}
		at = at.Add(time.Second)
	}

	other := errors.New("jwks fetch: connection refused")
	client.recordRefresh(nil, other, at)
	client.mu.Lock()
	lastErr := client.lastErr
	client.mu.Unlock()
	if !errors.Is(lastErr, other) {
		t.Errorf("lastErr = %v, want %v (other errors kept)", lastErr, other)
	}
}

func TestJWKSWaiterCancellationIsIsolated(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	entered := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		once.Do(func() { close(entered) })
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(jwksDocument(ed25519JWK(t, priv, kid))))
	}))
	defer srv.Close()

	client := NewJWKSClient(srv.URL, time.Hour, srv.Client())

	leaderResult := make(chan error, 1)
	go func() {
		_, err := client.Key(context.Background(), kid)
		leaderResult <- err
	}()

	<-entered // the leader's shared fetch is in flight

	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	waiterResult := make(chan error, 1)
	go func() {
		_, err := client.Key(waiterCtx, kid)
		waiterResult <- err
	}()
	time.Sleep(30 * time.Millisecond) // let the waiter join the in-flight refresh
	cancelWaiter()

	if err := <-waiterResult; !errors.Is(err, context.Canceled) {
		t.Errorf("waiter Key() error = %v, want context.Canceled (own context only)", err)
	}

	if err := <-leaderResult; err != nil {
		t.Errorf("leader Key() error = %v, want success", err)
	}

	// A healthy caller still resolves from the shared refresh result.
	key, err := client.Key(context.Background(), kid)
	if err != nil {
		t.Fatalf("healthy Key() error = %v, want success", err)
	}
	if len(key) != ed25519.PublicKeySize {
		t.Errorf("key length = %d", len(key))
	}
}
