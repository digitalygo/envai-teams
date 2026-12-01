package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	clientToolSigningChallenge = "envai-client-tool-signing-check:v1"
	defaultSigningCheckTimeout = 10 * time.Second
	maxSigningCheckJWKSBytes   = 1 << 20
)

var errJWKSResponseTooLarge = errors.New("jwks response exceeds size limit")

func runCheckClientToolSigningCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		_, _ = fmt.Fprintln(stderr, "FAIL stage=args reason=unexpected_arguments")
		return 1
	}
	return checkClientToolSigningFromEnv(context.Background(), stdout, stderr)
}

func checkClientToolSigningFromEnv(ctx context.Context, stdout, stderr io.Writer) int {
	kekBase64 := os.Getenv("EXECUTION_SIGNING_KEK")
	if kekBase64 == "" {
		_, _ = fmt.Fprintln(stderr, "FAIL stage=config reason=missing_signing_kek")
		return 1
	}

	cfg := auth.ConfigFromEnv()
	if !isValidHTTPURL(cfg.JWKSURL) {
		_, _ = fmt.Fprintln(stderr, "FAIL stage=config reason=invalid_jwks_url")
		return 1
	}

	httpTimeout := boundedTimeout(cfg.HTTPTimeout, defaultSigningCheckTimeout)

	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "FAIL stage=config reason=invalid_database_url")
		return 1
	}
	poolConfig.ConnConfig.RuntimeParams["timezone"] = "UTC"
	poolConfig.ConnConfig.ConnectTimeout = boundedTimeout(poolConfig.ConnConfig.ConnectTimeout, defaultSigningCheckTimeout)
	poolConfig.MaxConns = 1

	poolCtx, poolCancel := context.WithTimeout(ctx, defaultSigningCheckTimeout)
	defer poolCancel()

	pool, err := pgxpool.NewWithConfig(poolCtx, poolConfig)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "FAIL stage=database reason=pool_init_failed")
		return 1
	}
	defer pool.Close()

	return runClientToolSigningCheck(ctx, pool, kekBase64, cfg.JWKSURL, httpTimeout, stdout, stderr)
}

func runClientToolSigningCheck(ctx context.Context, pool clienttools.RowQueryer, kekBase64, jwksURL string, httpTimeout time.Duration, stdout, stderr io.Writer) int {
	stage, reason := verifyClientToolSigning(ctx, pool, kekBase64, jwksURL, httpTimeout)
	if stage != "" {
		_, _ = fmt.Fprintf(stderr, "FAIL stage=%s reason=%s\n", stage, reason)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "OK client-tool-signing")
	return 0
}

func verifyClientToolSigning(ctx context.Context, pool clienttools.RowQueryer, kekBase64, jwksURL string, httpTimeout time.Duration) (string, string) {
	if kekBase64 == "" {
		return "config", "missing_signing_kek"
	}
	if !isValidHTTPURL(jwksURL) {
		return "config", "invalid_jwks_url"
	}
	httpTimeout = boundedTimeout(httpTimeout, defaultSigningCheckTimeout)

	ks, err := clienttools.NewDBKeySource(pool, kekBase64, clienttools.WithKeyCacheTTL(0))
	if err != nil {
		return "config", "invalid_signing_kek"
	}

	signer := clienttools.NewSigner(ks)
	signCtx, signCancel := context.WithTimeout(ctx, defaultSigningCheckTimeout)
	defer signCancel()

	sigBase64URL, kid, err := signer.Sign(signCtx, []byte(clientToolSigningChallenge))
	if err != nil {
		return classifySigningError(err)
	}

	sig, err := base64.RawURLEncoding.DecodeString(sigBase64URL)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return "verify", "invalid_signature_encoding"
	}

	httpClient := &http.Client{
		Timeout: httpTimeout,
		Transport: &boundedResponseTransport{
			base:     http.DefaultTransport,
			maxBytes: maxSigningCheckJWKSBytes,
		},
	}
	jwks := auth.NewJWKSClientWithCooldown(jwksURL, 0, 0, httpClient)
	jwksCtx, jwksCancel := context.WithTimeout(ctx, 2*httpTimeout+time.Second)
	defer jwksCancel()

	pubKey, err := jwks.Key(jwksCtx, kid)
	if err != nil {
		return classifyJWKSError(err)
	}

	if !ed25519.Verify(pubKey, []byte(clientToolSigningChallenge), sig) {
		return "verify", "signature_mismatch"
	}
	return "", ""
}

type boundedResponseTransport struct {
	base     http.RoundTripper
	maxBytes int64
}

func (t *boundedResponseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	resp, err := base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.Body == nil {
		return resp, nil
	}
	if resp.ContentLength > t.maxBytes {
		_ = resp.Body.Close()
		return nil, errJWKSResponseTooLarge
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, t.maxBytes+1))
	closeErr := resp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(body)) > t.maxBytes {
		return nil, errJWKSResponseTooLarge
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	return resp, nil
}

func boundedTimeout(d, max time.Duration) time.Duration {
	if d <= 0 || d > max {
		return max
	}
	return d
}

func isValidHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func classifySigningError(err error) (string, string) {
	switch {
	case errors.Is(err, clienttools.ErrKeyNotProvisioned):
		return "signing_key", "key_not_provisioned"
	case errors.Is(err, clienttools.ErrKeyLoadFailed):
		return "signing_key", "load_or_decrypt_failed"
	case errors.Is(err, clienttools.ErrKeyMismatch):
		return "signing_key", "key_mismatch"
	case errors.Is(err, clienttools.ErrSignatureFailed):
		return "sign", "signature_self_check_failed"
	case errors.Is(err, context.DeadlineExceeded):
		return "signing_key", "timeout"
	case errors.Is(err, context.Canceled):
		return "signing_key", "canceled"
	default:
		return "signing_key", "load_or_decrypt_failed"
	}
}

func classifyJWKSError(err error) (string, string) {
	switch {
	case errors.Is(err, auth.ErrUnknownKey):
		return "jwks", "unknown_key"
	case errors.Is(err, context.DeadlineExceeded):
		return "jwks", "timeout"
	case errors.Is(err, context.Canceled):
		return "jwks", "canceled"
	default:
		return "jwks", "fetch_failed"
	}
}
