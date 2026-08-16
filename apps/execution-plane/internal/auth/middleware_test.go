package auth

import (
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

func workspaceID() string { return "wsp_" + testULID }
func chatID() string      { return "cht_" + testULID }

const requestBody = `{"workspace_id":"wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV","chat_id":"cht_01ARZ3NDEKTSV4RRFFQ69G5FAV","model":"gpt-5"}`

type fixture struct {
	t        *testing.T
	priv     ed25519.PrivateKey
	kid      string
	jwks     *httptest.Server
	jwksHits atomic.Int32
	redis    *miniredis.Miniredis
	db       pgxmock.PgxPoolIface
	handler  http.Handler
}

func newFixture(t *testing.T, jwksHandler http.HandlerFunc) *fixture {
	return newFixtureWithLimit(t, jwksHandler, DefaultCompletionBodyLimit)
}

func newFixtureWithLimit(t *testing.T, jwksHandler http.HandlerFunc, bodyLimit int64) *fixture {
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
	mw := New(jwksClient, revoker, &DB{pool: db}, bodyLimit)
	f.handler = mw.Wrap(http.HandlerFunc(echoIdentity))
	return f
}

func echoIdentity(w http.ResponseWriter, r *http.Request) {
	id, _ := IdentityFromContext(r.Context())
	body, _ := io.ReadAll(r.Body)
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "%s|%s|%s", id.UserID, id.KeyID, body)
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
	return f.serve(http.MethodPost, "/api/v1/chat/completions", token, body)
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

func (f *fixture) ws(token string, ws, chat string) *httptest.ResponseRecorder {
	target := "/api/v1/completions/native/ws?workspace_id=" + ws + "&chat_id=" + chat
	return f.serve(http.MethodGet, target, token, "")
}

func (f *fixture) token() string {
	return mintToken(f.t, f.priv, f.kid, testClaims{})
}

func (f *fixture) serveDefaultJWKS(w http.ResponseWriter, _ *http.Request) {
	doc, _ := json.Marshal(jwkDocument{Keys: []jwk{ed25519JWK(f.t, f.priv, f.kid)}})
	_, _ = w.Write(doc)
}

func (f *fixture) expectActiveKey() {
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	expectQuery(f.db, keyQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"user_id", "revoked"}).AddRow(testUserID(), false))
}

func (f *fixture) expectWorkspace() {
	expectQuery(f.db, wsQuery).WithArgs(workspaceID(), testUserID()).
		WillReturnRows(pgxmock.NewRows([]string{"1"}).AddRow(1))
}

func (f *fixture) expectChat() {
	expectQuery(f.db, chatQuery).WithArgs(chatID(), workspaceID()).
		WillReturnRows(pgxmock.NewRows([]string{"1"}).AddRow(1))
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

func TestMiddlewareValidTokenAccepted(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	f.expectActiveKey()
	f.expectWorkspace()
	f.expectChat()

	rec := f.post(f.token(), requestBody)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	want := testUserID() + "|" + testKeyID() + "|" + requestBody
	if got := rec.Body.String(); got != want {
		t.Errorf("identity/body = %q, want %q", got, want)
	}
	f.expectMet()
}

func TestMiddlewareValidTokenWebSocketQuery(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	f.expectActiveKey()
	f.expectWorkspace()
	f.expectChat()

	rec := f.ws(f.token(), workspaceID(), chatID())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	want := testUserID() + "|" + testKeyID() + "|"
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
	f.expectActiveKey()
	f.expectWorkspace()
	f.expectChat()

	rec := f.post(mintToken(t, priv, kid, testClaims{}), requestBody)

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
	f.expectActiveKey()
	f.expectWorkspace()
	f.expectChat()

	rec := f.post(f.token(), requestBody)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	f.expectMet()
}

func TestMiddlewareRevokedViaRedisDenylist(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	f.redis.SAdd("envai-auth:denied-jti", testKeyID())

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

func TestMiddlewareWorkspaceOwnedByAnotherUser(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	f.expectActiveKey()
	expectQuery(f.db, wsQuery).WithArgs(workspaceID(), testUserID()).
		WillReturnError(pgx.ErrNoRows)

	rec := f.post(f.token(), requestBody)

	assertError(t, rec, http.StatusForbidden, "access_denied", msgWorkspaceDenied)
	f.expectMet()
}

func TestMiddlewareChatNotInRequestedWorkspace(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	f.expectActiveKey()
	f.expectWorkspace()
	expectQuery(f.db, chatQuery).WithArgs(chatID(), workspaceID()).
		WillReturnError(pgx.ErrNoRows)

	rec := f.post(f.token(), requestBody)

	assertError(t, rec, http.StatusForbidden, "access_denied", msgChatDenied)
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
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	expectQuery(f.db, keyQuery).WithArgs(testKeyID()).
		WillReturnError(pgx.ErrNoRows)

	rec := f.post(f.token(), requestBody)

	assertError(t, rec, http.StatusUnauthorized, "unauthenticated", msgInvalidToken)
	f.expectMet()
}

func TestMiddlewareAPIKeyOwnerMismatch(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	expectQuery(f.db, revokeQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	expectQuery(f.db, keyQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"user_id", "revoked"}).AddRow("usr_other", false))

	rec := f.post(f.token(), requestBody)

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
			rec := f.serveRaw(http.MethodPost, "/api/v1/chat/completions", tt.authHeader, requestBody)

			assertError(t, rec, http.StatusUnauthorized, "unauthenticated", tt.message)
			f.expectMet()
		})
	}
}

func TestMiddlewareMissingTargets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		body    string
		message string
	}{
		{"empty body", `{}`, msgTargetsRequired},
		{"missing chat_id", `{"workspace_id":"wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV"}`, msgTargetsRequired},
		{"invalid json", `{"workspace_id":`, msgInvalidRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, nil)
			f.expectActiveKey()

			rec := f.post(f.token(), tt.body)

			assertError(t, rec, http.StatusBadRequest, "invalid_request", tt.message)
			f.expectMet()
		})
	}
}

func TestMiddlewareMissingWebSocketQueryParams(t *testing.T) {
	t.Parallel()

	f := newFixture(t, nil)
	f.expectActiveKey()

	rec := f.serve(http.MethodGet, "/api/v1/completions/native/ws?workspace_id="+workspaceID(), f.token(), "")

	assertError(t, rec, http.StatusBadRequest, "invalid_request", msgTargetsRequired)
	f.expectMet()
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

func TestMiddlewareAuthzUnavailableOnWorkspaceOrChat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(f *fixture)
	}{
		{
			name: "workspace transport error",
			setup: func(f *fixture) {
				expectQuery(f.db, wsQuery).WithArgs(workspaceID(), testUserID()).
					WillReturnError(errors.New("connection refused"))
			},
		},
		{
			name: "chat transport error",
			setup: func(f *fixture) {
				f.expectWorkspace()
				expectQuery(f.db, chatQuery).WithArgs(chatID(), workspaceID()).
					WillReturnError(errors.New("connection refused"))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, nil)
			f.expectActiveKey()
			tt.setup(f)

			rec := f.post(f.token(), requestBody)

			assertError(t, rec, http.StatusServiceUnavailable, "unavailable", msgAuthzUnavailable)
			f.expectMet()
		})
	}
}

func TestMiddlewareBodyTooLarge(t *testing.T) {
	t.Parallel()

	f := newFixtureWithLimit(t, nil, 16)
	f.expectActiveKey()

	rec := f.post(f.token(), requestBody)

	assertError(t, rec, http.StatusRequestEntityTooLarge, "invalid_request", msgBodyTooLarge)
	f.expectMet()
}

func TestMiddlewareBodyLimitConfigurable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		limit    int64
		wantCode int
		wantTyp  string
		wantMsg  string
	}{
		{"limit above body passes through", 1024, http.StatusOK, "", ""},
		{"limit below body rejected", 16, http.StatusRequestEntityTooLarge, "invalid_request", msgBodyTooLarge},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFixtureWithLimit(t, nil, tt.limit)
			f.expectActiveKey()
			if tt.wantCode == http.StatusOK {
				f.expectWorkspace()
				f.expectChat()
			}

			rec := f.post(f.token(), requestBody)

			if tt.wantCode == http.StatusOK {
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want %d (body %s)", rec.Code, http.StatusOK, rec.Body.String())
				}
				want := testUserID() + "|" + testKeyID() + "|" + requestBody
				if got := rec.Body.String(); got != want {
					t.Errorf("body = %q, want %q (restored body)", got, want)
				}
			} else {
				assertError(t, rec, tt.wantCode, tt.wantTyp, tt.wantMsg)
			}
			f.expectMet()
		})
	}
}
