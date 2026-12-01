package clienttools

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/singleflight"
)

// Errors reported by the signing key sources, stable across the broker
// boundary.
var (
	// ErrKeyNotProvisioned reports a missing or NULL execution signing key
	// envelope: either no active row exists or it was never rewrapped with
	// the frozen envelope format. Fail-closed: no envelope, no signature.
	ErrKeyNotProvisioned = errors.New("execution signing key envelope not provisioned")

	ErrKeyLoadFailed = errors.New("clienttools: failed to load active signing key")

	// ErrKeyMismatch reports a decrypted private key whose derived public
	// key differs from the public_key stored on the row.
	ErrKeyMismatch = errors.New("execution signing key public key mismatch")

	// ErrSignatureFailed reports an internal Ed25519 signature self-check
	// failure. The key source cache is invalidated before returning so the
	// next call reloads the key from Postgres.
	ErrSignatureFailed = errors.New("clienttools: ed25519 signature self-check failed")
)

// RequestSigner signs canonical client tool request payloads
// (DRC-envai-aaas-client-tools.md "Signature scheme") with the active
// execution signing key. This is the exact contract consumed by the broker:
// Sign returns the unpadded base64url EdDSA signature and the kid of the
// key that produced it, or an error when the key cannot be resolved. The
// context bounds the whole signing step: Sign returns ctx.Err() when the
// context is already done before any key resolution or signature work.
type RequestSigner interface {
	Sign(ctx context.Context, canonicalPayload []byte) (sigBase64URL string, kid string, err error)
}

// KeySource resolves the active execution signing key (id + Ed25519 private
// key) that signs client tool requests.
type KeySource interface {
	ActiveSigningKey(ctx context.Context) (kid string, privateKey ed25519.PrivateKey, err error)
}

// Frozen envelope format (apps/control-plane SigningKeyEnvelope.php):
//
//	{"v":1,"alg":"A256GCM","nonce":"<b64url 12 bytes>","ct":"<b64url ciphertext||tag 16 bytes>"}
//
// The cipher is AES-256-GCM with a 32-byte key decoded from base64
// (standard or url-safe) of EXECUTION_SIGNING_KEK. The associated data is
// the raw kid string bytes and the plaintext is the PKCS#8 PEM private key.
const (
	envelopeVersion    = 1
	envelopeAlgorithm  = "A256GCM"
	envelopeNonceBytes = 12
	envelopeTagBytes   = 16
	envelopeKeyBytes   = 32
)

// keyEnvelope mirrors the frozen envelope JSON shape.
type keyEnvelope struct {
	V     int    `json:"v"`
	Alg   string `json:"alg"`
	Nonce string `json:"nonce"`
	Ct    string `json:"ct"`
}

// DefaultKeyCacheTTL is how long the decrypted active key stays cached
// before the next ActiveSigningKey reloads it from Postgres.
const DefaultKeyCacheTTL = 60 * time.Second

// RowQueryer is the pgx surface used by the db KeySource. It is satisfied
// by *pgxpool.Pool and by pgxmock in tests.
type RowQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// signingKeySQL selects the active execution signing key. The partial
// unique index signing_keys_active_unique guarantees at most one active
// row. COALESCE maps the nullable envelope to an empty string so an unrewrapped key
// fails closed with ErrKeyNotProvisioned instead of a scan error.
const signingKeySQL = `SELECT id, public_key, COALESCE(execution_private_key_envelope, '') FROM signing_keys WHERE is_active = true LIMIT 1`

// KeySourceOption tunes a db KeySource.
type KeySourceOption func(*dbKeySource)

// WithKeyCacheTTL overrides the decrypted-key cache TTL; a non-positive
// value disables caching so every ActiveSigningKey reloads from Postgres.
func WithKeyCacheTTL(ttl time.Duration) KeySourceOption {
	return func(s *dbKeySource) { s.ttl = ttl }
}

// WithKeySourceClock overrides the time source used for cache expiry (test
// hook; the production default is time.Now).
func WithKeySourceClock(now func() time.Time) KeySourceOption {
	return func(s *dbKeySource) { s.now = now }
}

// NewDBKeySource builds a KeySource over a pgx pool. kek is the key
// encryption key of the frozen envelope: either the base64 (standard or
// url-safe) of exactly 32 bytes from EXECUTION_SIGNING_KEK, or a
// func() (string, error) that resolves it through the caller's config
// layer. The KEK is resolved and validated once at construction: this
// package never reads the environment directly.
func NewDBKeySource(pool RowQueryer, kek any, opts ...KeySourceOption) (KeySource, error) {
	resolve, ok := kek.(func() (string, error))
	if !ok {
		str, isString := kek.(string)
		if !isString {
			return nil, fmt.Errorf("clienttools: kek must be a base64 string or func() (string, error), got %T", kek)
		}
		resolve = func() (string, error) { return str, nil }
	} else if resolve == nil {
		return nil, errors.New("clienttools: nil kek resolver")
	}

	kekBase64, err := resolve()
	if err != nil {
		return nil, fmt.Errorf("clienttools: resolve signing kek: %w", err)
	}
	key, err := decodeKEK(kekBase64)
	if err != nil {
		return nil, err
	}

	s := &dbKeySource{pool: pool, kek: key, ttl: DefaultKeyCacheTTL, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

type dbKeySource struct {
	pool RowQueryer
	kek  []byte
	ttl  time.Duration
	now  func() time.Time

	mu     sync.Mutex
	cached *activeKey
	group  singleflight.Group
}

// activeKey is one decrypted execution signing key held in memory. The
// private key must never be persisted or logged.
type activeKey struct {
	kid        string
	privateKey ed25519.PrivateKey
	fetchedAt  time.Time
}

// flightKey is the single-flight key of the active signing key reload: there
// is exactly one active key, so one in-flight reload covers every caller.
const flightKey = "active"

// ActiveSigningKey returns the active execution signing key, loading and
// decrypting it from Postgres on cache miss and caching it for the TTL.
// Concurrent misses are coalesced with single-flight: only one caller runs
// the query and the others wait on its result, so a burst of concurrent
// tool requests cannot pile up identical queries. The load runs with the
// first caller's context; a caller whose own context is cancelled while
// waiting exits with ctx.Err() without poisoning the shared reload.
func (s *dbKeySource) ActiveSigningKey(ctx context.Context) (string, ed25519.PrivateKey, error) {
	s.mu.Lock()
	if c := s.cached; c != nil && s.now().Sub(c.fetchedAt) < s.ttl {
		s.mu.Unlock()
		return c.kid, c.privateKey, nil
	}
	s.mu.Unlock()

	ch := s.group.DoChan(flightKey, func() (any, error) {
		// Another caller may have filled the cache while we waited for the
		// single-flight gate.
		s.mu.Lock()
		if c := s.cached; c != nil && s.now().Sub(c.fetchedAt) < s.ttl {
			s.mu.Unlock()
			return c, nil
		}
		s.mu.Unlock()

		kid, priv, err := s.load(ctx)
		if err != nil {
			// Never cache failures and drop any stale entry so the next call
			// retries from Postgres.
			s.Invalidate()
			return nil, err
		}
		entry := &activeKey{kid: kid, privateKey: priv, fetchedAt: s.now()}
		s.mu.Lock()
		s.cached = entry
		s.mu.Unlock()
		return entry, nil
	})

	select {
	case <-ctx.Done():
		// Our own window expired while waiting: drop the shared flight so the
		// next caller can start a fresh reload, and exit with ctx.Err().
		s.group.Forget(flightKey)
		return "", nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return "", nil, res.Err
		}
		entry := res.Val.(*activeKey)
		return entry.kid, entry.privateKey, nil
	}
}

// Invalidate drops the cached decrypted key so the next ActiveSigningKey
// reloads and re-decrypts it from Postgres.
func (s *dbKeySource) Invalidate() {
	s.mu.Lock()
	s.cached = nil
	s.mu.Unlock()
}

// load reads the active row, decrypts the envelope and defensively checks
// the derived public key against the stored public_key.
func (s *dbKeySource) load(ctx context.Context) (string, ed25519.PrivateKey, error) {
	var (
		kid       string
		publicPEM string
		envelope  string
	)
	err := s.pool.QueryRow(ctx, signingKeySQL).Scan(&kid, &publicPEM, &envelope)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrKeyNotProvisioned
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "", nil, context.DeadlineExceeded
	}
	if errors.Is(err, context.Canceled) {
		return "", nil, context.Canceled
	}
	if err != nil {
		return "", nil, ErrKeyLoadFailed
	}
	if envelope == "" {
		return "", nil, ErrKeyNotProvisioned
	}

	priv, err := decryptSigningKeyEnvelope(s.kek, kid, envelope)
	if err != nil {
		return "", nil, err
	}

	derived, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return "", nil, ErrKeyMismatch
	}
	stored, err := parsePublicKeyPEM([]byte(publicPEM))
	if err != nil {
		return "", nil, fmt.Errorf("clienttools: parse signing key public key: %w", err)
	}
	if !bytes.Equal(derived, stored) {
		return "", nil, ErrKeyMismatch
	}
	return kid, priv, nil
}

// decryptSigningKeyEnvelope unwraps the frozen A256GCM envelope: nonce is
// 12 bytes, ct is ciphertext||16-byte tag, the AAD is the kid bytes and
// the plaintext is the PKCS#8 PEM private key.
func decryptSigningKeyEnvelope(kek []byte, kid, raw string) (ed25519.PrivateKey, error) {
	var env keyEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return nil, fmt.Errorf("clienttools: parse signing key envelope: %w", err)
	}
	if env.V != envelopeVersion || env.Alg != envelopeAlgorithm {
		return nil, errors.New("clienttools: unsupported signing key envelope")
	}
	nonce, err := decodeBase64URL(env.Nonce)
	if err != nil {
		return nil, fmt.Errorf("clienttools: decode envelope nonce: %w", err)
	}
	blob, err := decodeBase64URL(env.Ct)
	if err != nil {
		return nil, fmt.Errorf("clienttools: decode envelope ciphertext: %w", err)
	}
	if len(nonce) != envelopeNonceBytes || len(blob) <= envelopeTagBytes {
		return nil, errors.New("clienttools: malformed signing key envelope")
	}

	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, fmt.Errorf("clienttools: envelope cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("clienttools: envelope gcm: %w", err)
	}
	plaintext, err := gcm.Open(nil, nonce, blob, []byte(kid))
	if err != nil {
		return nil, fmt.Errorf("clienttools: envelope decrypt: %w", err)
	}
	return parsePrivateKeyPEM(plaintext)
}

// decodeKEK decodes the base64 (standard or url-safe, padded or not)
// 32-byte key encryption key, matching the Laravel SigningKeyEnvelope
// acceptance rules.
func decodeKEK(kekBase64 string) ([]byte, error) {
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		b, err := enc.DecodeString(kekBase64)
		if err == nil && len(b) == envelopeKeyBytes {
			return b, nil
		}
	}
	return nil, errors.New("EXECUTION_SIGNING_KEK must be base64 of exactly 32 bytes")
}

// decodeBase64URL decodes unpadded base64url, falling back to the padded
// form (the Laravel codec accepts both).
func decodeBase64URL(s string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(s)
}

// parsePrivateKeyPEM parses a PKCS#8 PEM private key and asserts it is an
// Ed25519 key (the plaintext of the frozen envelope).
func parsePrivateKeyPEM(data []byte) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("clienttools: signing key PEM decode failed")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("clienttools: signing key PKCS#8 parse: %w", err)
	}
	priv, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("clienttools: signing key is %T, want ed25519", key)
	}
	return priv, nil
}

// parsePublicKeyPEM parses an SPKI PEM public key and asserts it is an
// Ed25519 key (the shape written by openssl_pkey_get_details on Laravel).
func parsePublicKeyPEM(data []byte) (ed25519.PublicKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("clienttools: signing key public PEM decode failed")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("clienttools: signing key SPKI parse: %w", err)
	}
	pub, ok := key.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("clienttools: signing key public is %T, want ed25519", key)
	}
	return pub, nil
}

// Signer signs canonical client tool request payloads with the active
// execution signing key. It implements RequestSigner.
type Signer struct {
	keys KeySource
}

// NewSigner returns a Signer over keys. The returned value implements
// RequestSigner, the contract consumed by the broker.
func NewSigner(keys KeySource) *Signer {
	return &Signer{keys: keys}
}

// Sign signs the canonical payload (call_id + "\n" + tool_name + "\n" +
// canonical_json(args)) with the active key and returns the unpadded
// base64url Ed25519 signature and the kid of the signing key. The context
// bounds the step end-to-end: a context already done returns its error
// before any key resolution, and key reloads respect cancellation.
func (s *Signer) Sign(ctx context.Context, canonicalPayload []byte) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	kid, priv, err := s.keys.ActiveSigningKey(ctx)
	if err != nil {
		return "", "", err
	}

	sig := ed25519.Sign(priv, canonicalPayload)
	if !ed25519.Verify(priv.Public().(ed25519.PublicKey), canonicalPayload, sig) {
		// Defensive self-check: the private key came from a decrypted
		// envelope, so a failure means the key material is corrupt.
		// Invalidate the cache so the next call reloads from Postgres.
		if inv, ok := s.keys.(interface{ Invalidate() }); ok {
			inv.Invalidate()
		}
		return "", "", ErrSignatureFailed
	}
	return base64.RawURLEncoding.EncodeToString(sig), kid, nil
}
