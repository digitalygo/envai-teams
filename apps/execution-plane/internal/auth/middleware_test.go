package auth

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/redis/go-redis/v9"
)

const requestBody = `{"message":"ciao"}`

type fixture struct {
	t        *testing.T
	priv     ed25519.PrivateKey
	kid      string
	jwks     *httptest.Server
	jwksHits atomic.Int32
	redis    *miniredis.Miniredis
	db       pgxmock.PgxPoolIface
	mw       *Middleware
	handler  http.Handler
}

func newFixture(t *testing.T, jwksHandler http.HandlerFunc) *fixture {
	t.Helper()

	f := &fixture{t: t, priv: newTestKey(t), kid: testSigningKeyID()}
	if jwksHandler == nil {
		jwksHandler = f.serveDefaultJWKS
	}
	f.jwks = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.jwksHits.Add(1)
		jwksHandler(w, r)
	}))
	t.Cleanup(f.jwks.Close)

	f.redis = miniredis.RunT(t)

	db, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	f.db = db

	jwksClient := NewJWKSClient(f.jwks.URL, time.Hour, f.jwks.Client())
	rdb := redis.NewClient(&redis.Options{Addr: f.redis.Addr()})
	revoker := NewRevocationChecker(rdb, "envai-auth:denied-jti", time.Hour, DefaultDenyCacheMaxEntries, &DB{pool: db})
	mw := New(jwksClient, revoker, &DB{pool: db})
	f.mw = mw
	f.handler = mw.Wrap(http.HandlerFunc(echoIdentity))
	return f
}

func echoIdentity(w http.ResponseWriter, r *http.Request) {
	id, _ := IdentityFromContext(r.Context())
	body, _ := io.ReadAll(r.Body)
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "%s|%s|%s", id.ProjectID, id.KeyID, body)
}

func (f *fixture) serve(method, target, token, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func (f *fixture) post(token, body string) *httptest.ResponseRecorder {
	return f.serve(http.MethodPost, "/api/v1/chats/cht_x/messages", token, body)
}

// serveRaw sets the Authorization header exactly as given, for malformed
// header tests.
func (f *fixture) serveRaw(method, target, authHeader, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func (f *fixture) token() string {
	return mintToken(f.t, f.priv, f.kid, testClaims{})
}

func (f *fixture) serveDefaultJWKS(w http.ResponseWriter, _ *http.Request) {
	doc, _ := json.Marshal(jwkDocument{Keys: []jwk{ed25519JWK(f.t, f.priv, f.kid)}})
	_, _ = w.Write(doc)
}

func (f *fixture) expectActiveKey(token string) {
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	expectQuery(f.db, keyQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"project_id", "token_hash", "expired", "revoked", "project_deleted", "company_deleted"}).AddRow(testProjectID(), testTokenHash(f.t, token), false, false, false, false))
}

func (f *fixture) expectMet() {
	f.t.Helper()
	if err := f.db.ExpectationsWereMet(); err != nil {
		f.t.Errorf("unexpected db queries: %v", err)
	}
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, typ, message string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d", rec.Code, status)
	}
	var payload struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("error body not json: %v (%q)", err, rec.Body.String())
	}
	if payload.Error.Type != typ || payload.Error.Message != message {
		t.Errorf("error = (%q, %q), want (%q, %q)", payload.Error.Type, payload.Error.Message, typ, message)
	}
}

// TestMiddlewareValidTokenAccepted verifies the middleware authenticates the
// bearer token, injects the identity and leaves the body untouched: it never
// reads or restores bodies (chat resolution lives in the gateway handlers).
func TestMiddlewareValidTokenAccepted(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	token := f.token()
	f.expectActiveKey(token)

	rec := f.post(token, requestBody)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	want := testProjectID() + "|" + testKeyID() + "|" + requestBody
	if got := rec.Body.String(); got != want {
		t.Errorf("identity/body = %q, want %q", got, want)
	}
	f.expectMet()
}

// TestMiddlewareValidTokenAnyPath verifies the middleware is path-agnostic:
// it never extracts workspace/chat targets from the path, query or body.
func TestMiddlewareValidTokenAnyPath(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	token := f.token()
	f.expectActiveKey(token)

	rec := f.serve(http.MethodGet, "/api/v1/chats/cht_whatever/events", token, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	want := testProjectID() + "|" + testKeyID() + "|"
	if got := rec.Body.String(); got != want {
		t.Errorf("identity = %q, want %q", got, want)
	}
	f.expectMet()
}

func TestMiddlewareTamperedSignature(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)

	raw := strings.TrimPrefix(f.token(), TokenPrefix)[len(testULID):]
	parts := strings.Split(raw, ".")
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	sig[0] ^= 0xFF
	parts[2] = base64.RawURLEncoding.EncodeToString(sig)

	rec := f.post(TokenPrefix+testULID+strings.Join(parts, "."), requestBody)

	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgInvalidSignature)
	if f.jwksHits.Load() != 1 {
		t.Errorf("jwks fetches = %d, want 1", f.jwksHits.Load())
	}
	f.expectMet()
}

func TestMiddlewareUnknownKidRefreshSucceeds(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	kid := testSigningKeyID()
	var f *fixture
	f = newFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		doc := jwksDocument(ed25519JWK(t, priv, kid))
		if f.jwksHits.Load() == 1 {
			doc = jwksDocument()
		}
		_, _ = w.Write([]byte(doc))
	})
	token := mintToken(t, priv, kid, testClaims{})
	f.expectActiveKey(token)

	rec := f.post(token, requestBody)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	if f.jwksHits.Load() != 2 {
		t.Errorf("jwks fetches = %d, want 2 (refresh on unknown kid)", f.jwksHits.Load())
	}
	f.expectMet()
}

func TestMiddlewareUnknownKidFailsAfterRetry(t *testing.T) {
	t.Parallel()

	f := newFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(jwksDocument()))
	})

	rec := f.post(f.token(), requestBody)

	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgUnknownSigningKey)
	if f.jwksHits.Load() != 2 {
		t.Errorf("jwks fetches = %d, want 2 (refresh and retry once)", f.jwksHits.Load())
	}
	f.expectMet()
}

func TestMiddlewareExpiredToken(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	exp := time.Now().Add(-time.Hour).Unix()
	token := mintToken(f.t, f.priv, f.kid, testClaims{Exp: &exp})

	rec := f.post(token, requestBody)

	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgTokenExpired)
	f.expectMet()
}

func TestMiddlewareTokenWithoutExpAccepted(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	token := f.token()
	f.expectActiveKey(token)

	rec := f.post(token, requestBody)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	f.expectMet()
}

func TestMiddlewareRevokedViaRedisDenylist(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	if _, err := f.redis.SAdd("envai-auth:denied-jti", testKeyID()); err != nil {
		t.Fatalf("seed redis denied-jti denylist: %v", err)
	}

	rec := f.post(f.token(), requestBody)

	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgTokenRevoked)
	f.expectMet()
}

func TestMiddlewareRevokedViaDBFallback(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(true))

	rec := f.post(f.token(), requestBody)

	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgTokenRevoked)
	f.expectMet()
}

func TestMiddlewareMissingScope(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	token := mintToken(f.t, f.priv, f.kid, testClaims{Scopes: []string{"chat:read"}})

	rec := f.post(token, requestBody)

	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgMissingScope)
	f.expectMet()
}

func TestMiddlewareAPIKeyNotFoundInDB(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	token := f.token()
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	expectQuery(f.db, keyQuery).WithArgs(testKeyID()).
		WillReturnError(pgx.ErrNoRows)

	rec := f.post(token, requestBody)

	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
	f.expectMet()
}

func TestMiddlewareAPIKeyProjectMismatch(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	token := f.token()
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	expectQuery(f.db, keyQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"project_id", "token_hash", "expired", "revoked", "project_deleted", "company_deleted"}).AddRow("prj_other", testTokenHash(f.t, token), false, false, false, false))

	rec := f.post(token, requestBody)

	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
	f.expectMet()
}

func TestMiddlewareMalformedBearer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		authHeader string
		message    string
	}{
		{"no authorization header", "", msgMissingBearer},
		{"non bearer scheme", "Basic abc", msgInvalidAuthHeader},
		{"missing prefix", "Bearer " + strings.TrimPrefix(mintToken(t, newTestKey(t), testSigningKeyID(), testClaims{}), TokenPrefix), msgMalformedAPIKey},
		{"prefix with no ulid", "Bearer " + TokenPrefix + "short", msgMalformedAPIKey},
		{"prefix and ulid without jwt", "Bearer " + TokenPrefix + testULID, msgMalformedAPIKey},
		{"jwt with bad segment count", "Bearer " + TokenPrefix + testULID + "eyJ.abc", msgMalformedAPIKey},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, nil)
			rec := f.serveRaw(http.MethodPost, "/api/v1/chats/cht_x/messages", tt.authHeader, requestBody)

			assertError(t, rec, http.StatusUnauthorized, "unauthenticated", tt.message)
			f.expectMet()
		})
	}
}

func TestMiddlewareJWKSUnavailable(t *testing.T) {
	t.Parallel()

	f := newFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})

	rec := f.post(f.token(), requestBody)

	assertError(t, rec, http.StatusServiceUnavailable, "unavailable", msgJWKSUnavailable)
	f.expectMet()
}

func TestMiddlewareAuthzUnavailableOnRevocation(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	f.redis.Close()
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnError(errors.New("connection refused"))

	rec := f.post(f.token(), requestBody)

	assertError(t, rec, http.StatusServiceUnavailable, "unavailable", msgAuthzUnavailable)
	f.expectMet()
}

func TestMiddlewareAuthzUnavailableOnKeyCheck(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	token := f.token()
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	expectQuery(f.db, keyQuery).WithArgs(testKeyID()).
		WillReturnError(errors.New("connection refused"))

	rec := f.post(token, requestBody)

	assertError(t, rec, http.StatusServiceUnavailable, "unavailable", msgAuthzUnavailable)
	f.expectMet()
}

func TestMiddlewareWrapAuthenticateIsAuthOnly(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	token := f.token()
	f.expectActiveKey(token)
	handler := f.mw.WrapAuthenticate(http.HandlerFunc(echoIdentity))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_y/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	f.expectMet()
}

func TestReauthorizationRejectsExpiredIdentityWithoutDatabaseQuery(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	expired := time.Now().Add(-time.Second).Unix()
	if err := f.mw.reauthorize(context.Background(), Identity{ProjectID: testProjectID(), KeyID: testKeyID(), ExpiresAt: &expired}); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("reauthorize() error = %v, want ErrTokenExpired", err)
	}
	f.expectMet()
}

func TestReauthorizationKeepsActiveKeyAndProjectAttribution(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	token := f.token()
	f.expectActiveKey(token)
	f.expectActiveKey(token)
	f.expectActiveKey(token)
	handler := f.mw.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := Reauthorize(r.Context()); err != nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
			return
		}
		if err := ReauthorizeKey(r.Context(), testProjectID(), testKeyID()); err != nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reauthorized request status = %d, body %s", rec.Code, rec.Body.String())
	}
	f.expectMet()
}

func TestReauthorizationRejectsKeyRevokedAfterHandshake(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	token := f.token()
	f.expectActiveKey(token)
	handler := f.mw.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := f.redis.SAdd("envai-auth:denied-jti", testKeyID()); err != nil {
			t.Error(err)
		}
		if err := Reauthorize(r.Context()); err != nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", msgTokenRevoked)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgTokenRevoked)
	f.expectMet()
}

func TestCopyReauthorizationPreservesBothCallbacks(t *testing.T) {
	t.Parallel()
	identityCalled := false
	keyCalled := false
	ctx := withReauthorization(WithIdentity(context.Background(), Identity{ProjectID: testProjectID(), KeyID: testKeyID()}), func(context.Context) error {
		identityCalled = true
		return nil
	}, func(_ context.Context, projectID, keyID string) error {
		keyCalled = projectID == testProjectID() && keyID == testKeyID()
		return nil
	})
	copied := CopyReauthorization(ctx, context.Background())
	if !HasReauthorization(copied) || !HasKeyReauthorization(copied) {
		t.Fatal("reauthorization callbacks were not copied")
	}
	identity, ok := IdentityFromContext(copied)
	if !ok || identity.ProjectID != testProjectID() || identity.KeyID != testKeyID() {
		t.Fatalf("copied identity = %+v, %v", identity, ok)
	}
	if err := Reauthorize(copied); err != nil {
		t.Fatal(err)
	}
	if err := ReauthorizeKey(copied, testProjectID(), testKeyID()); err != nil {
		t.Fatal(err)
	}
	if !identityCalled || !keyCalled {
		t.Fatalf("callbacks called: identity=%v key=%v", identityCalled, keyCalled)
	}
}

func TestInternalIdentityRequiresProjectKeyProvenanceAndReauthorizes(t *testing.T) {
	projectID := testProjectID()
	keyID := testKeyID()
	for _, identity := range []Identity{
		{ProjectID: "usr_01ARZ3NDEKTSV4RRFFQ69G5FAV", KeyID: keyID},
		{ProjectID: projectID, KeyID: keyID, TokenHash: "token"},
	} {
		if _, err := WithInternalIdentity(context.Background(), identity, func(context.Context, string, string) error { return nil }); !errors.Is(err, ErrInvalidClaims) {
			t.Fatalf("WithInternalIdentity(%+v) error = %v", identity, err)
		}
	}
	checks := 0
	ctx, err := WithInternalIdentity(context.Background(), Identity{ProjectID: projectID, KeyID: keyID}, func(_ context.Context, gotProjectID, gotKeyID string) error {
		checks++
		if gotProjectID != projectID || gotKeyID != keyID {
			return ErrInvalidClaims
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	copied := CopyReauthorization(ctx, context.Background())
	identity, ok := IdentityFromContext(copied)
	if !ok || identity.ProjectID != projectID || identity.KeyID != keyID || !HasReauthorization(copied) || !HasKeyReauthorization(copied) {
		t.Fatalf("copied internal identity = %+v, %v", identity, ok)
	}
	if err := Reauthorize(copied); err != nil {
		t.Fatal(err)
	}
	if err := ReauthorizeKey(copied, projectID, keyID); err != nil {
		t.Fatal(err)
	}
	if checks != 2 {
		t.Fatalf("reauthorization checks = %d, want 2", checks)
	}
}

func TestMiddlewareRejectsSessionCookieWithoutBearer(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil)
	req.AddCookie(&http.Cookie{Name: "laravel_session", Value: "session"})
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgMissingBearer)
	f.expectMet()
}

func TestMiddlewareRejectsStoredHashMismatch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	token := f.token()
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	expectQuery(f.db, keyQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"project_id", "token_hash", "expired", "revoked", "project_deleted", "company_deleted"}).AddRow(testProjectID(), "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", false, false, false, false))
	rec := f.post(token, requestBody)
	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
	f.expectMet()
}

func TestMiddlewareProjectHeaderCannotOverrideCredential(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	token := f.token()
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Envai-Project-Id", "prj_01ARZ3NDEKTSV4RRFFQ69G5FAW")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
	f.expectMet()
}
