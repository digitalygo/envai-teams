package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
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
	revokeQuery     = `SELECT revoked_at IS NOT NULL FROM api_keys WHERE id = $1`
	keyQuery        = `SELECT user_id, revoked_at IS NOT NULL FROM api_keys WHERE id = $1`
	chatTargetQuery = `SELECT c.workspace_id, c.team_id FROM chats c JOIN workspaces w ON w.id = c.workspace_id AND w.user_id = c.user_id WHERE c.id = $1 AND c.user_id = $2 AND w.user_id = $2`
)

func testUserID() string       { return "usr_" + testULID }
func testKeyID() string        { return "key_" + testULID }
func testSigningKeyID() string { return "sig_" + testULID }

type testClaims struct {
	Sub    string   `json:"sub"`
	JTI    string   `json:"jti"`
	Scopes []string `json:"scopes"`
	IAT    int64    `json:"iat"`
	Exp    *int64   `json:"exp,omitempty"`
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
		claims.Sub = testUserID()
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
