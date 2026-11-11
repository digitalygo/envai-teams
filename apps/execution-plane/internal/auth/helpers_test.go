package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v4"
)

// testULID is a valid 26-character Crockford ULID used across tests.
const testULID = "01ARZ3NDEKTSV4RRFFQ69G5FAV"

// SQL statements as executed by the database layer, shared by mocks.
const (
	revokeQuery = `SELECT revoked_at IS NOT NULL FROM api_keys WHERE id = $1`
	keyQuery    = authorizeKeyQuery
)

func testProjectID() string { return "prj_" + testULID }
func testKeyID() string     { return "key_" + testULID }
func testTokenHash(t *testing.T, token string) string {
	t.Helper()
	_, raw, err := SplitAPIKey(token)
	if err != nil {
		t.Fatalf("split test token: %v", err)
	}
	digest := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(digest[:])
}
func testSigningKeyID() string { return "sig_" + testULID }

type testClaims struct {
	Sub      string   `json:"sub"`
	JTI      string   `json:"jti"`
	TokenUse string   `json:"token_use"`
	Issuer   string   `json:"iss"`
	Audience string   `json:"aud"`
	Scopes   []string `json:"scopes"`
	IAT      int64    `json:"iat"`
	Exp      *int64   `json:"exp,omitempty"`
}

// expectQuery registers a QueryRow expectation, escaping the SQL for the
// mock's regexp matcher.
func expectQuery(db pgxmock.PgxPoolIface, sql string) *pgxmock.ExpectedQuery {
	return db.ExpectQuery(regexp.QuoteMeta(sql))
}

// mintToken builds a full wire token: envai_sk_<ulid><jwt>, signed with priv.
// Missing claims fields are filled with valid defaults.
func mintToken(t *testing.T, priv ed25519.PrivateKey, kid string, claims testClaims) string {
	t.Helper()

	now := time.Now()
	if claims.Sub == "" {
		claims.Sub = testProjectID()
	}
	if claims.TokenUse == "" {
		claims.TokenUse = "project_api_key"
	}
	if claims.Issuer == "" {
		claims.Issuer = "envai-teams"
	}
	if claims.Audience == "" {
		claims.Audience = "envai-project-api"
	}
	if claims.JTI == "" {
		claims.JTI = testKeyID()
	}
	if claims.Scopes == nil {
		claims.Scopes = []string{RequiredScope}
	}
	if claims.IAT == 0 {
		claims.IAT = now.Unix()
	}
	return mintClaims(t, priv, kid, claims)
}

// mintClaims builds a token exactly from the given claims, without default
// filling, for negative claim tests.
func mintClaims(t *testing.T, priv ed25519.PrivateKey, kid string, claims testClaims) string {
	t.Helper()

	header, err := json.Marshal(tokenHeader{Alg: "EdDSA", Kid: kid})
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}

	encode := func(b []byte) string {
		return base64.RawURLEncoding.EncodeToString(b)
	}
	signingInput := encode(header) + "." + encode(payload)
	signature := ed25519.Sign(priv, []byte(signingInput))

	return TokenPrefix + testULID + signingInput + "." + encode(signature)
}

// newTestKey generates an Ed25519 key pair for tests.
func newTestKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return priv
}
