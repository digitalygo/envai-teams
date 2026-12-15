package main

import (
	"bytes"
	"compress/gzip"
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
	"math"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

const testSigningQueryPattern = `SELECT id, public_key, COALESCE\(execution_private_key_envelope, ''\) FROM signing_keys WHERE is_active = true LIMIT 1`

type testSigningEnvelope struct {
	V     int    `json:"v"`
	Alg   string `json:"alg"`
	Nonce string `json:"nonce"`
	Ct    string `json:"ct"`
}

type testJWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
}

type testJWKSDoc struct {
	Keys []testJWK `json:"keys"`
}

func newTestSigningFixture(t *testing.T, kid string) (kekBase64 string, kek []byte, pub ed25519.PublicKey, pubPEM []byte, envelope string) {
	t.Helper()

	kek = make([]byte, 32)
	if _, err := rand.Read(kek); err != nil {
		t.Fatalf("rand kek: %v", err)
	}
	kekBase64 = base64.StdEncoding.EncodeToString(kek)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal pkcs8: %v", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatalf("marshal spki: %v", err)
	}
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER})
	pubPEM = pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})

	nonce := make([]byte, 12)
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
	rawEnv, err := json.Marshal(testSigningEnvelope{
		V:     1,
		Alg:   "A256GCM",
		Nonce: base64.RawURLEncoding.EncodeToString(nonce),
		Ct:    base64.RawURLEncoding.EncodeToString(blob),
	})
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return kekBase64, kek, pub, pubPEM, string(rawEnv)
}

func newTestJWKSServer(t *testing.T, kid string, pub ed25519.PublicKey) *httptest.Server {
	t.Helper()
	doc := testJWKSDoc{
		Keys: []testJWK{{
			Kty: "OKP",
			Crv: "Ed25519",
			X:   base64.RawURLEncoding.EncodeToString(pub),
			Kid: kid,
			Use: "sig",
			Alg: "EdDSA",
		}},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)
	}))
}

func TestChallengeIsNotCanonicalToolRequest(t *testing.T) {
	if strings.ContainsAny(clientToolSigningChallenge, "\r\n") {
		t.Fatalf("challenge %q must not contain newlines", clientToolSigningChallenge)
	}
	if clientToolSigningChallenge == "" {
		t.Fatal("challenge must not be empty")
	}
}

func TestRunClientToolSigningCheckValidRoundtrip(t *testing.T) {
	kid := "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	kekBase64, _, pub, pubPEM, envelope := newTestSigningFixture(t, kid)

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool: %v", err)
	}
	defer mock.Close()

	rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
		AddRow(kid, string(pubPEM), envelope)
	mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

	srv := newTestJWKSServer(t, kid, pub)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, 2*time.Second, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "OK client-tool-signing" {
		t.Fatalf("stdout = %q, want %q", stdout.String(), "OK client-tool-signing")
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("pgxmock expectations: %v", err)
	}
}

func TestRunCheckClientToolSigningCLIConfigErrors(t *testing.T) {
	t.Run("unexpected args", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runCheckClientToolSigningCLI([]string{"extra"}, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=args reason=unexpected_arguments" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("missing kek", func(t *testing.T) {
		t.Setenv("EXECUTION_SIGNING_KEK", "")
		var stdout, stderr bytes.Buffer
		code := runCheckClientToolSigningCLI(nil, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=config reason=missing_signing_kek" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("invalid jwks url", func(t *testing.T) {
		kekBase64, _, _, _, _ := newTestSigningFixture(t, "sig_1")
		t.Setenv("EXECUTION_SIGNING_KEK", kekBase64)
		t.Setenv("JWKS_URL", "not-a-valid-url")
		var stdout, stderr bytes.Buffer
		code := runCheckClientToolSigningCLI(nil, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=config reason=invalid_jwks_url" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("invalid database url does not leak dsn", func(t *testing.T) {
		kekBase64, _, _, _, _ := newTestSigningFixture(t, "sig_1")
		secretDSN := "://user:supersecret@db.internal:5432/prod"
		t.Setenv("EXECUTION_SIGNING_KEK", kekBase64)
		t.Setenv("JWKS_URL", "http://127.0.0.1:1/jwks.json")
		t.Setenv("DATABASE_URL", secretDSN)
		var stdout, stderr bytes.Buffer
		code := runCheckClientToolSigningCLI(nil, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=config reason=invalid_database_url" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if strings.Contains(stderr.String(), "supersecret") || strings.Contains(stderr.String(), "db.internal") {
			t.Fatalf("stderr leaked DSN: %q", stderr.String())
		}
	})

	t.Run("unreachable database does not leak dsn", func(t *testing.T) {
		kekBase64, _, _, _, _ := newTestSigningFixture(t, "sig_1")
		t.Setenv("EXECUTION_SIGNING_KEK", kekBase64)
		t.Setenv("JWKS_URL", "http://127.0.0.1:1/jwks.json")
		t.Setenv("DATABASE_URL", "postgres://dbuser:topsecret@127.0.0.1:1/envai?sslmode=disable&connect_timeout=1")
		var stdout, stderr bytes.Buffer
		code := runCheckClientToolSigningCLI(nil, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=load_or_decrypt_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if strings.Contains(stderr.String(), "topsecret") || strings.Contains(stderr.String(), "127.0.0.1") {
			t.Fatalf("stderr leaked connection details: %q", stderr.String())
		}
	})
}

func TestRunClientToolSigningCheckFailures(t *testing.T) {
	kid := "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	kekBase64, _, pub, pubPEM, envelope := newTestSigningFixture(t, kid)

	t.Run("malformed kek", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, "not-base64", "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=config reason=invalid_signing_kek" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("absent active key", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		mock.ExpectQuery(testSigningQueryPattern).WillReturnError(pgx.ErrNoRows)

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=key_not_provisioned" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("null or empty envelope", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
			AddRow(kid, string(pubPEM), "")
		mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=key_not_provisioned" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("wrong kek decrypt mismatch", func(t *testing.T) {
		wrongKEK, _, _, _, _ := newTestSigningFixture(t, kid)
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
			AddRow(kid, string(pubPEM), envelope)
		mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, wrongKEK, "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=load_or_decrypt_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if strings.Contains(stderr.String(), kid) || strings.Contains(stderr.String(), wrongKEK) {
			t.Fatalf("stderr leaked key material: %q", stderr.String())
		}
	})

	t.Run("corrupt envelope", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
			AddRow(kid, string(pubPEM), "{corrupt")
		mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=load_or_decrypt_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("stored public key mismatch", func(t *testing.T) {
		_, _, _, otherPubPEM, _ := newTestSigningFixture(t, kid)
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
			AddRow(kid, string(otherPubPEM), envelope)
		mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=key_mismatch" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("db error does not leak connection details", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		mock.ExpectQuery(testSigningQueryPattern).WillReturnError(errors.New("dial tcp 10.0.0.5:6432: connect: connection refused"))

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=load_or_decrypt_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if strings.Contains(stderr.String(), "10.0.0.5") || strings.Contains(stderr.String(), "connection refused") {
			t.Fatalf("stderr leaked connection error: %q", stderr.String())
		}
	})

	t.Run("db permission and dsn error uses stable distinct reason without leaking diagnostics", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		mock.ExpectQuery(testSigningQueryPattern).WillReturnError(errors.New("host=pg.internal user=envai_ro: FATAL: permission denied for table signing_keys"))

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=load_or_decrypt_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		for _, forbidden := range []string{"pg.internal", "envai_ro", "permission denied", "signing_keys"} {
			if strings.Contains(stderr.String(), forbidden) {
				t.Fatalf("stderr leaked DB diagnostic %q: %q", forbidden, stderr.String())
			}
		}
	})

	t.Run("pgx wrapped deadline exceeded classifies as timeout", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		mock.ExpectQuery(testSigningQueryPattern).WillReturnError(errors.Join(errors.New("host=pg.internal"), context.DeadlineExceeded))

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=timeout" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if strings.Contains(stderr.String(), "pg.internal") {
			t.Fatalf("stderr leaked DB host: %q", stderr.String())
		}
	})

	t.Run("unavailable jwks", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
			AddRow(kid, string(pubPEM), envelope)
		mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=jwks reason=fetch_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})

	t.Run("jwks transport timeout enforced", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
			AddRow(kid, string(pubPEM), envelope)
		mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

		release := make(chan struct{})
		defer close(release)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		start := time.Now()
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, 100*time.Millisecond, &stdout, &stderr)
		elapsed := time.Since(start)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=jwks reason=timeout" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if elapsed > 2*time.Second {
			t.Fatalf("jwks timeout took too long: %v", elapsed)
		}
	})

	t.Run("jwks unknown kid", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
			AddRow(kid, string(pubPEM), envelope)
		mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

		srv := newTestJWKSServer(t, "sig_other_kid", pub)
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=jwks reason=unknown_key" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if strings.Contains(stderr.String(), kid) {
			t.Fatalf("stderr leaked kid: %q", stderr.String())
		}
	})

	t.Run("jwks wrong public key for kid", func(t *testing.T) {
		_, _, otherPub, _, _ := newTestSigningFixture(t, kid)
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()
		rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
			AddRow(kid, string(pubPEM), envelope)
		mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

		srv := newTestJWKSServer(t, kid, otherPub)
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=verify reason=signature_mismatch" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if strings.Contains(stderr.String(), kid) {
			t.Fatalf("stderr leaked kid: %q", stderr.String())
		}
	})

	t.Run("canceled context", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		defer mock.Close()

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(ctx, mock, kekBase64, "http://127.0.0.1:1/jwks.json", time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=signing_key reason=canceled" {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})
}

func TestBinaryDispatchCheckClientToolSigning(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "gateway")
	build := exec.Command("go", "build", "-o", bin, ".")
	out, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed: %v (%s)", err, string(out))
	}

	cmd := exec.Command(bin, "check-client-tool-signing")
	cmd.Env = []string{"EXECUTION_SIGNING_KEK="}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err == nil {
		t.Fatal("expected nonzero exit from binary")
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
	matched, matchErr := regexp.MatchString(`^FAIL stage=config reason=missing_signing_kek\n$`, stderr.String())
	if matchErr != nil || !matched {
		t.Fatalf("stderr = %q, want FAIL stage=config reason=missing_signing_kek", stderr.String())
	}
}

func TestBoundedTimeout(t *testing.T) {
	cases := []struct {
		name string
		in   time.Duration
		want time.Duration
	}{
		{name: "zero", in: 0, want: defaultSigningCheckTimeout},
		{name: "negative", in: -5 * time.Second, want: defaultSigningCheckTimeout},
		{name: "shorter preserved", in: 100 * time.Millisecond, want: 100 * time.Millisecond},
		{name: "exact max preserved", in: defaultSigningCheckTimeout, want: defaultSigningCheckTimeout},
		{name: "large positive clamped", in: time.Hour, want: defaultSigningCheckTimeout},
		{name: "max int64 clamped without overflow", in: math.MaxInt64, want: defaultSigningCheckTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := boundedTimeout(tc.in, defaultSigningCheckTimeout)
			if got != tc.want {
				t.Fatalf("boundedTimeout(%v) = %v, want %v", tc.in, got, tc.want)
			}
			jwksBudget := 2*got + time.Second
			if jwksBudget <= 0 || jwksBudget > 2*defaultSigningCheckTimeout+time.Second {
				t.Fatalf("jwksBudget = %v out of bounds", jwksBudget)
			}
		})
	}
}

func TestRunClientToolSigningCheckLargeHTTPTimeoutDoesNotOverflow(t *testing.T) {
	kid := "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	kekBase64, _, pub, pubPEM, envelope := newTestSigningFixture(t, kid)

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool: %v", err)
	}
	defer mock.Close()

	rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
		AddRow(kid, string(pubPEM), envelope)
	mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)

	srv := newTestJWKSServer(t, kid, pub)
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, math.MaxInt64, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "OK client-tool-signing" {
		t.Fatalf("stdout = %q, want %q", stdout.String(), "OK client-tool-signing")
	}
}

func TestRunClientToolSigningCheckJWKSBodyLimit(t *testing.T) {
	kid := "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	kekBase64, _, pub, pubPEM, envelope := newTestSigningFixture(t, kid)

	newMockPool := func(t *testing.T) pgxmock.PgxPoolIface {
		t.Helper()
		mock, err := pgxmock.NewPool()
		if err != nil {
			t.Fatalf("pgxmock.NewPool: %v", err)
		}
		rows := pgxmock.NewRows([]string{"id", "public_key", "envelope"}).
			AddRow(kid, string(pubPEM), envelope)
		mock.ExpectQuery(testSigningQueryPattern).WillReturnRows(rows)
		return mock
	}

	validDocBytes, err := json.Marshal(testJWKSDoc{
		Keys: []testJWK{{
			Kty: "OKP",
			Crv: "Ed25519",
			X:   base64.RawURLEncoding.EncodeToString(pub),
			Kid: kid,
			Use: "sig",
			Alg: "EdDSA",
		}},
	})
	if err != nil {
		t.Fatalf("marshal valid jwks: %v", err)
	}

	t.Run("valid small jwks succeeds", func(t *testing.T) {
		mock := newMockPool(t)
		defer mock.Close()

		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(validDocBytes)
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, 2*time.Second, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr.String())
		}
		if strings.TrimSpace(stdout.String()) != "OK client-tool-signing" {
			t.Fatalf("stdout = %q", stdout.String())
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1", hits.Load())
		}
	})

	t.Run("many retired keys within limit succeeds", func(t *testing.T) {
		mock := newMockPool(t)
		defer mock.Close()

		keys := make([]testJWK, 0, 501)
		encodedPub := base64.RawURLEncoding.EncodeToString(pub)
		for i := 0; i < 500; i++ {
			keys = append(keys, testJWK{
				Kty: "OKP",
				Crv: "Ed25519",
				X:   encodedPub,
				Kid: fmt.Sprintf("sig_retired_%04d", i),
				Use: "sig",
				Alg: "EdDSA",
			})
		}
		keys = append(keys, testJWK{
			Kty: "OKP",
			Crv: "Ed25519",
			X:   encodedPub,
			Kid: kid,
			Use: "sig",
			Alg: "EdDSA",
		})
		payload, err := json.Marshal(testJWKSDoc{Keys: keys})
		if err != nil {
			t.Fatalf("marshal retired keys jwks: %v", err)
		}
		if int64(len(payload)) >= maxSigningCheckJWKSBytes {
			t.Fatalf("test fixture size %d exceeds limit %d", len(payload), maxSigningCheckJWKSBytes)
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(payload)
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, 2*time.Second, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr.String())
		}
		if strings.TrimSpace(stdout.String()) != "OK client-tool-signing" {
			t.Fatalf("stdout = %q", stdout.String())
		}
	})

	t.Run("oversized chunked response rejected with no fallback", func(t *testing.T) {
		mock := newMockPool(t)
		defer mock.Close()

		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			flusher, _ := w.(http.Flusher)
			chunk := bytes.Repeat([]byte(" "), 64<<10)
			for written := 0; written <= maxSigningCheckJWKSBytes+len(chunk); written += len(chunk) {
				if _, err := w.Write(chunk); err != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, 2*time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", stdout.String())
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=jwks reason=fetch_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if strings.Contains(stderr.String(), srv.URL) || strings.Contains(stderr.String(), strconv.Itoa(maxSigningCheckJWKSBytes)) {
			t.Fatalf("stderr leaked details: %q", stderr.String())
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1 (no fallback/retry)", hits.Load())
		}
	})

	t.Run("oversized gzip decoded response rejected", func(t *testing.T) {
		mock := newMockPool(t)
		defer mock.Close()

		var gzBuf bytes.Buffer
		gz := gzip.NewWriter(&gzBuf)
		if _, err := gz.Write(validDocBytes); err != nil {
			t.Fatalf("gzip write prefix: %v", err)
		}
		padding := bytes.Repeat([]byte(" "), maxSigningCheckJWKSBytes+4096)
		if _, err := gz.Write(padding); err != nil {
			t.Fatalf("gzip write padding: %v", err)
		}
		if err := gz.Close(); err != nil {
			t.Fatalf("gzip close: %v", err)
		}
		compressed := gzBuf.Bytes()
		if int64(len(compressed)) >= maxSigningCheckJWKSBytes {
			t.Fatalf("compressed size %d should be well below limit %d", len(compressed), maxSigningCheckJWKSBytes)
		}

		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(compressed)
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, 2*time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", stdout.String())
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=jwks reason=fetch_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1 (no fallback/retry)", hits.Load())
		}
	})

	t.Run("oversized trailing data after valid jwks prefix rejected", func(t *testing.T) {
		mock := newMockPool(t)
		defer mock.Close()

		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			flusher, _ := w.(http.Flusher)
			if _, err := w.Write(validDocBytes); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			chunk := bytes.Repeat([]byte(" "), 64<<10)
			for written := len(validDocBytes); written <= maxSigningCheckJWKSBytes+len(chunk); written += len(chunk) {
				if _, err := w.Write(chunk); err != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, 2*time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", stdout.String())
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=jwks reason=fetch_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1 (no fallback/retry)", hits.Load())
		}
	})

	t.Run("oversized content length rejected immediately", func(t *testing.T) {
		mock := newMockPool(t)
		defer mock.Close()

		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", strconv.Itoa(maxSigningCheckJWKSBytes+1))
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, 2*time.Second, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=jwks reason=fetch_failed" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if hits.Load() != 1 {
			t.Fatalf("hits = %d, want 1", hits.Load())
		}
	})

	t.Run("slow body stream preserves http timeout", func(t *testing.T) {
		mock := newMockPool(t)
		defer mock.Close()

		release := make(chan struct{})
		defer close(release)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			flusher, _ := w.(http.Flusher)
			_, _ = w.Write([]byte(`{"keys":[`))
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		defer srv.Close()

		var stdout, stderr bytes.Buffer
		start := time.Now()
		code := runClientToolSigningCheck(context.Background(), mock, kekBase64, srv.URL, 100*time.Millisecond, &stdout, &stderr)
		elapsed := time.Since(start)
		if code == 0 {
			t.Fatal("expected nonzero exit code")
		}
		if strings.TrimSpace(stderr.String()) != "FAIL stage=jwks reason=timeout" {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if elapsed > 2*time.Second {
			t.Fatalf("jwks timeout took too long: %v", elapsed)
		}
	})
}
