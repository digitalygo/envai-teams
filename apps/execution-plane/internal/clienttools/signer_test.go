package clienttools

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

const (
	testKID = "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	// Directive-shaped canonical payload (DRC-envai-aaas-client-tools.md
	// "Signature scheme"): call_id + "\n" + tool_name + "\n" + canonical_json.
	testCallID    = "tc_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testToolName  = "send_email"
	testCanonical = "tc_01ARZ3NDEKTSV4RRFFQ69G5FAV\nsend_email\n{\"body\":\"hello\",\"to\":\"user@example.com\"}"
)

// testEnvelope mirrors the frozen envelope JSON shape in test helpers.
type testEnvelope struct {
	V     int    `json:"v"`
	Alg   string `json:"alg"`
	Nonce string `json:"nonce"`
	Ct    string `json:"ct"`
}

// wrapTestEnvelope encrypts a PKCS#8 PEM private key with AES-256-GCM into
// the same envelope format Laravel SigningKeyEnvelope::wrap produces:
// nonce 12 random bytes, ct = ciphertext||16-byte tag, associated data =
// kid bytes, nonce and ct encoded unpadded base64url. It is a test-local
// reimplementation of the PHP cipher, not an import of it.
func wrapTestEnvelope(t *testing.T, kek []byte, kid string, privPEM []byte) string {
	t.Helper()

	nonce := make([]byte, envelopeNonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatalf("rand nonce: %v", err)
	}
	block, err := aes.NewCipher(kek)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("cipher.NewGCM: %v", err)
	}
	blob := gcm.Seal(nil, nonce, privPEM, []byte(kid))

	raw, err := json.Marshal(testEnvelope{
		V:     envelopeVersion,
		Alg:   envelopeAlgorithm,
		Nonce: base64.RawURLEncoding.EncodeToString(nonce),
		Ct:    base64.RawURLEncoding.EncodeToString(blob),
	})
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return string(raw)
}

// newTestSigningKey generates an Ed25519 pair and returns the PKCS#8 and
// SPKI PEM encodings exactly as Laravel stores them (openssl_pkey_export
// and openssl_pkey_get_details).
func newTestSigningKey(t *testing.T) (priv ed25519.PrivateKey, privPEM, pubPEM []byte) {
	t.Helper()

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal pkcs8: %v", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(priv.Public())
	if err != nil {
		t.Fatalf("marshal spki: %v", err)
	}
	return priv,
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}),
		pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})
}

func randomKEK(t *testing.T) []byte {
	t.Helper()
	kek := make([]byte, envelopeKeyBytes)
	if _, err := rand.Read(kek); err != nil {
		t.Fatalf("rand kek: %v", err)
	}
	return kek
}

// mockActiveKey returns a pgx mock whose only expectation is the active
// signing key query returning one row.
func mockActiveKey(t *testing.T, kid string, pubPEM, envelope string) pgxmock.PgxPoolIface {
	t.Helper()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	mock.ExpectQuery(regexp.QuoteMeta(signingKeySQL)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "public_key", "execution_private_key_envelope"}).
			AddRow(kid, pubPEM, envelope))
	return mock
}

// TestSignerRoundTrip drives the full path: a generated Ed25519 pair, the
// Laravel-format envelope, the db KeySource and the Signer, and verifies
// the produced signature against the public key with crypto/ed25519.
func TestSignerRoundTrip(t *testing.T) {
	t.Parallel()

	priv, privPEM, pubPEM := newTestSigningKey(t)
	kek := randomKEK(t)
	envelope := wrapTestEnvelope(t, kek, testKID, privPEM)

	mock := mockActiveKey(t, testKID, string(pubPEM), envelope)
	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(kek))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	signer := NewSigner(src)

	sigB64, kid, err := signer.Sign(context.Background(), []byte(testCanonical))
	if err != nil {
		t.Fatalf("Sign() error = %v", err)
	}
	if kid != testKID {
		t.Errorf("kid = %q, want %q", kid, testKID)
	}

	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	if len(sig) != ed25519.SignatureSize {
		t.Errorf("signature length = %d, want %d", len(sig), ed25519.SignatureSize)
	}
	if strings.Contains(sigB64, "=") {
		t.Errorf("signature is padded base64url: %q", sigB64)
	}
	if !ed25519.Verify(priv.Public().(ed25519.PublicKey), []byte(testCanonical), sig) {
		t.Error("ed25519.Verify(public, canonical, sig) = false")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestSignerCanonicalPayloadRoundTrip builds the canonical payload exactly
// as the directive defines it (call_id || "\n" || tool_name || "\n" ||
// canonical_json(args)) through CanonicalizeJSON and verifies the signature
// with the public key, mirroring the client SDK verification steps.
func TestSignerCanonicalPayloadRoundTrip(t *testing.T) {
	t.Parallel()

	priv, privPEM, pubPEM := newTestSigningKey(t)
	kek := randomKEK(t)
	mock := mockActiveKey(t, testKID, string(pubPEM), wrapTestEnvelope(t, kek, testKID, privPEM))

	src, err := NewDBKeySource(mock, base64.RawURLEncoding.EncodeToString(kek))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	signer := NewSigner(src)

	args := json.RawMessage(`{"body":"hello","to":"user@example.com"}`)
	canonicalArgs, err := CanonicalizeJSON(args)
	if err != nil {
		t.Fatalf("CanonicalizeJSON() error = %v", err)
	}
	payload := []byte(testCallID + "\n" + testToolName + "\n" + string(canonicalArgs))
	if string(payload) != testCanonical {
		t.Fatalf("payload = %q, want %q", payload, testCanonical)
	}

	sigB64, _, err := signer.Sign(context.Background(), payload)
	if err != nil {
		t.Fatalf("Sign() error = %v", err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	if !ed25519.Verify(priv.Public().(ed25519.PublicKey), payload, sig) {
		t.Error("ed25519.Verify(public, canonical payload, sig) = false")
	}
}

// TestSignDeterministic verifies Ed25519 determinism: two Sign calls over
// the same payload produce the identical unpadded base64url signature.
func TestSignDeterministic(t *testing.T) {
	t.Parallel()

	_, privPEM, pubPEM := newTestSigningKey(t)
	kek := randomKEK(t)
	mock := mockActiveKey(t, testKID, string(pubPEM), wrapTestEnvelope(t, kek, testKID, privPEM))

	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(kek))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	signer := NewSigner(src)

	first, kid1, err := signer.Sign(context.Background(), []byte(testCanonical))
	if err != nil {
		t.Fatalf("first Sign() error = %v", err)
	}
	second, kid2, err := signer.Sign(context.Background(), []byte(testCanonical))
	if err != nil {
		t.Fatalf("second Sign() error = %v", err)
	}
	if first != second {
		t.Errorf("signatures differ: %q vs %q", first, second)
	}
	if kid1 != kid2 || kid1 != testKID {
		t.Errorf("kids = %q, %q", kid1, kid2)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestActiveKeyCacheWithinTTL verifies the decrypted key is cached: a
// second ActiveSigningKey within the TTL must not hit Postgres (the mock
// only queues one row).
func TestActiveKeyCacheWithinTTL(t *testing.T) {
	t.Parallel()

	priv, privPEM, pubPEM := newTestSigningKey(t)
	kek := randomKEK(t)
	mock := mockActiveKey(t, testKID, string(pubPEM), wrapTestEnvelope(t, kek, testKID, privPEM))

	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(kek))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}

	kid1, key1, err := src.ActiveSigningKey(context.Background())
	if err != nil {
		t.Fatalf("first ActiveSigningKey() error = %v", err)
	}
	kid2, key2, err := src.ActiveSigningKey(context.Background())
	if err != nil {
		t.Fatalf("second ActiveSigningKey() error = %v", err)
	}
	if kid1 != kid2 || kid1 != testKID {
		t.Errorf("kids = %q, %q", kid1, kid2)
	}
	if !key1.Equal(key2) {
		t.Error("cached private key differs from the first load")
	}
	if !key1.Public().(ed25519.PublicKey).Equal(priv.Public().(ed25519.PublicKey)) {
		t.Error("loaded key does not match the generated key")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestKIDRotation verifies key rotation: when the cached key expires (clock
// advanced past the TTL), ActiveSigningKey reloads from Postgres and the
// Signer starts using the new key. Both signatures verify against their own
// public key.
func TestKIDRotation(t *testing.T) {
	t.Parallel()

	kidA := "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	kidB := "sig_01ARZ3NDEKTSV4RRFFQ69G5FBB"

	privA, privPEMA, pubPEMA := newTestSigningKey(t)
	privB, privPEMB, pubPEMB := newTestSigningKey(t)
	kek := randomKEK(t)

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	mock.ExpectQuery(regexp.QuoteMeta(signingKeySQL)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "public_key", "execution_private_key_envelope"}).
			AddRow(kidA, string(pubPEMA), wrapTestEnvelope(t, kek, kidA, privPEMA)))
	mock.ExpectQuery(regexp.QuoteMeta(signingKeySQL)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "public_key", "execution_private_key_envelope"}).
			AddRow(kidB, string(pubPEMB), wrapTestEnvelope(t, kek, kidB, privPEMB)))

	now, advance := fixedClock(time.Unix(1000, 0))
	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(kek), WithKeySourceClock(now))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	signer := NewSigner(src)

	sigA, kid1, err := signer.Sign(context.Background(), []byte(testCanonical))
	if err != nil {
		t.Fatalf("first Sign() error = %v", err)
	}
	if kid1 != kidA {
		t.Errorf("kid = %q, want %q", kid1, kidA)
	}

	advance(DefaultKeyCacheTTL + time.Second)

	sigB, kid2, err := signer.Sign(context.Background(), []byte(testCanonical))
	if err != nil {
		t.Fatalf("second Sign() error = %v", err)
	}
	if kid2 != kidB {
		t.Errorf("kid after rotation = %q, want %q", kid2, kidB)
	}

	rawA, _ := base64.RawURLEncoding.DecodeString(sigA)
	rawB, _ := base64.RawURLEncoding.DecodeString(sigB)
	if !ed25519.Verify(privA.Public().(ed25519.PublicKey), []byte(testCanonical), rawA) {
		t.Error("first signature does not verify with key A")
	}
	if !ed25519.Verify(privB.Public().(ed25519.PublicKey), []byte(testCanonical), rawB) {
		t.Error("second signature does not verify with key B")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestEnvelopeMissingRow verifies fail-closed behavior when no active row
// exists.
func TestEnvelopeMissingRow(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	mock.ExpectQuery(regexp.QuoteMeta(signingKeySQL)).WillReturnError(pgx.ErrNoRows)

	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(randomKEK(t)))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	_, _, err = src.ActiveSigningKey(context.Background())
	if !errors.Is(err, ErrKeyNotProvisioned) {
		t.Fatalf("ActiveSigningKey() error = %v, want ErrKeyNotProvisioned", err)
	}
}

// TestEnvelopeMissingColumn verifies fail-closed behavior when the active
// row exists but the envelope column is NULL (the COALESCE makes it an empty string).
func TestEnvelopeMissingColumn(t *testing.T) {
	t.Parallel()

	_, _, pubPEM := newTestSigningKey(t)
	mock := mockActiveKey(t, testKID, string(pubPEM), "")

	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(randomKEK(t)))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	_, _, err = src.ActiveSigningKey(context.Background())
	if !errors.Is(err, ErrKeyNotProvisioned) {
		t.Fatalf("ActiveSigningKey() error = %v, want ErrKeyNotProvisioned", err)
	}
}

func TestLoadDBErrorNotMaskedAsNotProvisioned(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		dbErr     error
		forbidden []string
	}{
		{
			name:      "connection refused",
			dbErr:     errors.New("dial tcp 10.0.0.5:6432: connect: connection refused"),
			forbidden: []string{"10.0.0.5", "6432", "connection refused"},
		},
		{
			name:      "dsn and permission error",
			dbErr:     errors.New("failed to connect to `host=db.internal user=envai_ro database=prod`: FATAL: permission denied for table signing_keys"),
			forbidden: []string{"db.internal", "envai_ro", "permission denied", "signing_keys"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mock, err := pgxmock.NewPool()
			if err != nil {
				t.Fatalf("pgxmock.NewPool() error = %v", err)
			}
			mock.ExpectQuery(regexp.QuoteMeta(signingKeySQL)).WillReturnError(tc.dbErr)

			src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(randomKEK(t)))
			if err != nil {
				t.Fatalf("NewDBKeySource() error = %v", err)
			}
			_, _, err = src.ActiveSigningKey(context.Background())
			if err == nil {
				t.Fatal("ActiveSigningKey() error = nil, want non-nil")
			}
			if errors.Is(err, ErrKeyNotProvisioned) {
				t.Fatalf("ActiveSigningKey() error = %v, must not be ErrKeyNotProvisioned", err)
			}
			if !errors.Is(err, ErrKeyLoadFailed) {
				t.Fatalf("ActiveSigningKey() error = %v, want ErrKeyLoadFailed", err)
			}
			if errors.Is(err, tc.dbErr) {
				t.Fatalf("ActiveSigningKey() error = %v, must not wrap underlying %v", err, tc.dbErr)
			}
			for _, bad := range tc.forbidden {
				if strings.Contains(err.Error(), bad) {
					t.Fatalf("ActiveSigningKey() error %q leaked %q", err.Error(), bad)
				}
			}
		})
	}
}

func TestLoadDBContextErrorsReturnStaticSentinels(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		want error
	}{
		{name: "deadline exceeded", want: context.DeadlineExceeded},
		{name: "canceled", want: context.Canceled},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mock, err := pgxmock.NewPool()
			if err != nil {
				t.Fatalf("pgxmock.NewPool() error = %v", err)
			}
			wrapped := fmt.Errorf("pgx query on host=db.internal port=6432: %w", tc.want)
			mock.ExpectQuery(regexp.QuoteMeta(signingKeySQL)).WillReturnError(wrapped)

			src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(randomKEK(t)))
			if err != nil {
				t.Fatalf("NewDBKeySource() error = %v", err)
			}
			_, _, err = src.ActiveSigningKey(context.Background())
			if !errors.Is(err, tc.want) {
				t.Fatalf("ActiveSigningKey() error = %v, want %v", err, tc.want)
			}
			if errors.Is(err, ErrKeyLoadFailed) || errors.Is(err, ErrKeyNotProvisioned) {
				t.Fatalf("ActiveSigningKey() error = %v, must not be key load/provisioned sentinel", err)
			}
			if strings.Contains(err.Error(), "db.internal") || strings.Contains(err.Error(), "6432") {
				t.Fatalf("ActiveSigningKey() error %q leaked pgx details", err.Error())
			}
		})
	}
}

// TestEnvelopeWrongKEK verifies decryption fails closed when the KEK does
// not match the one used to wrap the envelope.
func TestEnvelopeWrongKEK(t *testing.T) {
	t.Parallel()

	_, privPEM, pubPEM := newTestSigningKey(t)
	wrapKEK := randomKEK(t)
	otherKEK := randomKEK(t)
	mock := mockActiveKey(t, testKID, string(pubPEM), wrapTestEnvelope(t, wrapKEK, testKID, privPEM))

	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(otherKEK))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	_, _, err = src.ActiveSigningKey(context.Background())
	if err == nil || !strings.Contains(err.Error(), "envelope decrypt") {
		t.Fatalf("ActiveSigningKey() error = %v, want gcm decrypt failure", err)
	}
}

// TestEnvelopeWrongAAD verifies decryption fails closed when the associated
// data (kid) does not match the kid used at wrap time.
func TestEnvelopeWrongAAD(t *testing.T) {
	t.Parallel()

	otherKID := "sig_01ARZ3NDEKTSV4RRFFQ69G5FBB"
	_, privPEM, pubPEM := newTestSigningKey(t)
	kek := randomKEK(t)
	// Envelope wrapped with a different kid as AAD than the row id.
	mock := mockActiveKey(t, testKID, string(pubPEM), wrapTestEnvelope(t, kek, otherKID, privPEM))

	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(kek))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	_, _, err = src.ActiveSigningKey(context.Background())
	if err == nil || !strings.Contains(err.Error(), "envelope decrypt") {
		t.Fatalf("ActiveSigningKey() error = %v, want gcm decrypt failure", err)
	}
}

// TestEnvelopePublicKeyMismatch verifies the defensive check: a decrypted
// private key whose derived public key differs from public_key on the row
// fails closed with ErrKeyMismatch.
func TestEnvelopePublicKeyMismatch(t *testing.T) {
	t.Parallel()

	_, privPEM, _ := newTestSigningKey(t)
	_, _, otherPubPEM := newTestSigningKey(t)
	kek := randomKEK(t)
	mock := mockActiveKey(t, testKID, string(otherPubPEM), wrapTestEnvelope(t, kek, testKID, privPEM))

	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(kek))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	_, _, err = src.ActiveSigningKey(context.Background())
	if !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("ActiveSigningKey() error = %v, want ErrKeyMismatch", err)
	}
}

// TestEnvelopeMalformed verifies a corrupt envelope JSON fails closed.
func TestEnvelopeMalformed(t *testing.T) {
	t.Parallel()

	_, _, pubPEM := newTestSigningKey(t)
	mock := mockActiveKey(t, testKID, string(pubPEM), `{"v":1,"alg":"A256GCM","nonce":"AAAA"}`)

	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(randomKEK(t)))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	_, _, err = src.ActiveSigningKey(context.Background())
	if err == nil {
		t.Fatal("ActiveSigningKey() error = nil, want envelope error")
	}
}

// TestNewDBKeySourceValidation verifies the constructor rejects invalid KEK
// inputs before any query runs.
func TestNewDBKeySourceValidation(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}

	if _, err := NewDBKeySource(mock, 42); err == nil {
		t.Error("NewDBKeySource(42) error = nil, want type error")
	}
	if _, err := NewDBKeySource(mock, "not-base64!"); err == nil {
		t.Error("NewDBKeySource(bad base64) error = nil, want error")
	}
	if _, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString([]byte("too-short"))); err == nil {
		t.Error("NewDBKeySource(short key) error = nil, want error")
	}
	if _, err := NewDBKeySource(mock, func() (string, error) { return "", errors.New("config missing") }); err == nil {
		t.Error("NewDBKeySource(failing func) error = nil, want error")
	}
	var nilFunc func() (string, error)
	if _, err := NewDBKeySource(mock, nilFunc); err == nil {
		t.Error("NewDBKeySource(nil func) error = nil, want error")
	}
}

// TestSignRespectsCancelledContext verifies Sign aborts with ctx.Err()
// before any key resolution when the context is already done: the mock has
// no expectations, so any db call would fail the test.
func TestSignRespectsCancelledContext(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	src, err := NewDBKeySource(mock, base64.StdEncoding.EncodeToString(randomKEK(t)))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}
	signer := NewSigner(src)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := signer.Sign(ctx, []byte(testCanonical)); !errors.Is(err, context.Canceled) {
		t.Fatalf("Sign() error = %v, want context.Canceled", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// fakeRow is a pgx.Row returning one fixed row on Scan; it supports the
// *string destinations used by the signing key query.
type fakeRow struct {
	values []any
}

func (r fakeRow) Scan(dest ...any) error {
	if len(dest) != len(r.values) {
		return fmt.Errorf("fakeRow: %d destinations for %d values", len(dest), len(r.values))
	}
	for i := range dest {
		s, ok := dest[i].(*string)
		if !ok {
			return fmt.Errorf("fakeRow: unsupported destination %T", dest[i])
		}
		*s = r.values[i].(string)
	}
	return nil
}

// blockingRowQueryer is a RowQueryer whose QueryRow blocks on release before
// returning a fixed row, letting tests observe concurrent load coalescing.
// entered is closed once on the first QueryRow call.
type blockingRowQueryer struct {
	mu      sync.Mutex
	queries int
	entered chan struct{}
	release chan struct{}
	row     pgx.Row
}

func (q *blockingRowQueryer) QueryRow(context.Context, string, ...any) pgx.Row {
	q.mu.Lock()
	q.queries++
	q.mu.Unlock()
	if q.entered != nil {
		select {
		case <-q.entered:
		default:
			close(q.entered)
		}
	}
	<-q.release
	return q.row
}

func (q *blockingRowQueryer) count() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.queries
}

// TestDBKeySourceSingleFlight verifies concurrent cache misses coalesce:
// eight callers share one reload (one QueryRow) and all receive the same
// decrypted key.
func TestDBKeySourceSingleFlight(t *testing.T) {
	t.Parallel()

	priv, privPEM, pubPEM := newTestSigningKey(t)
	kek := randomKEK(t)
	row := fakeRow{values: []any{testKID, string(pubPEM), wrapTestEnvelope(t, kek, testKID, privPEM)}}
	q := &blockingRowQueryer{release: make(chan struct{}), row: row}

	src, err := NewDBKeySource(q, base64.StdEncoding.EncodeToString(kek))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}

	type outcome struct {
		kid string
		key ed25519.PrivateKey
		err error
	}
	results := make([]outcome, 8)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			kid, key, err := src.ActiveSigningKey(context.Background())
			results[i] = outcome{kid: kid, key: key, err: err}
		}(i)
	}
	// Give every goroutine time to reach the single-flight gate before the
	// query returns, so the coalescing is observable.
	time.Sleep(50 * time.Millisecond)
	close(q.release)
	wg.Wait()

	if got := q.count(); got != 1 {
		t.Errorf("queries = %d, want 1 for 8 concurrent callers", got)
	}
	for i, r := range results {
		if r.err != nil {
			t.Errorf("caller %d error = %v", i, r.err)
		}
		if r.kid != testKID {
			t.Errorf("caller %d kid = %q, want %q", i, r.kid, testKID)
		}
		if r.key == nil || !r.key.Equal(priv) {
			t.Errorf("caller %d key differs from the generated key", i)
		}
	}
}

// TestDBKeySourceCancelledWaiterForgetsFlight verifies a caller cancelled
// while its reload is in flight exits with ctx.Err() and forgets the shared
// flight, so a later caller starts a fresh reload instead of inheriting the
// cancelled load.
func TestDBKeySourceCancelledWaiterForgetsFlight(t *testing.T) {
	t.Parallel()

	priv, privPEM, pubPEM := newTestSigningKey(t)
	kek := randomKEK(t)
	row := fakeRow{values: []any{testKID, string(pubPEM), wrapTestEnvelope(t, kek, testKID, privPEM)}}
	q := &blockingRowQueryer{entered: make(chan struct{}), release: make(chan struct{}), row: row}

	src, err := NewDBKeySource(q, base64.StdEncoding.EncodeToString(kek))
	if err != nil {
		t.Fatalf("NewDBKeySource() error = %v", err)
	}

	// Caller A starts the reload (blocked in the query) and is cancelled:
	// it must exit with ctx.Err() and forget the flight.
	ctxA, cancelA := context.WithCancel(context.Background())
	outA := make(chan error, 1)
	go func() {
		_, _, err := src.ActiveSigningKey(ctxA)
		outA <- err
	}()
	<-q.entered
	cancelA()
	if err := <-outA; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled caller error = %v, want context.Canceled", err)
	}

	// Caller B retries with a fresh context: the forgotten flight cannot
	// poison it, so a second query must start instead of B inheriting the
	// cancelled load.
	type outcome struct {
		kid string
		key ed25519.PrivateKey
		err error
	}
	resB := make(chan outcome, 1)
	go func() {
		kid, key, err := src.ActiveSigningKey(context.Background())
		resB <- outcome{kid: kid, key: key, err: err}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for q.count() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := q.count(); got != 2 {
		t.Fatalf("queries = %d, want 2 (fresh reload for the second caller)", got)
	}
	close(q.release)
	b := <-resB

	if b.err != nil {
		t.Fatalf("second caller error = %v, want the decrypted key", b.err)
	}
	if b.kid != testKID {
		t.Errorf("second caller kid = %q, want %q", b.kid, testKID)
	}
	if b.key == nil || !b.key.Equal(priv) {
		t.Error("second caller key differs from the generated key")
	}
}
