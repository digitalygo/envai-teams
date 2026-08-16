package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Token wire format constants.
const (
	// TokenPrefix precedes the raw api key ULID and the JWT.
	TokenPrefix = "envai_sk_"
	// TokenULIDLength is the length of the raw api key ULID right after the prefix.
	TokenULIDLength = 26
	// RequiredScope is the scope an api key must carry for streaming routes.
	RequiredScope = "completions:write"
)

// Parse and validation errors.
var (
	ErrMalformedToken   = errors.New("malformed api key")
	ErrInvalidHeader    = errors.New("invalid token header")
	ErrInvalidClaims    = errors.New("invalid token claims")
	ErrTokenExpired     = errors.New("token expired")
	ErrMissingScope     = errors.New("missing required scope")
	ErrInvalidSignature = errors.New("invalid token signature")
)

type tokenHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

// Claims is the JWT payload of an api key token.
type Claims struct {
	Subject   string   `json:"sub"`
	JTI       string   `json:"jti"`
	Scopes    []string `json:"scopes"`
	IssuedAt  int64    `json:"iat"`
	ExpiresAt *int64   `json:"exp,omitempty"`
}

// Token is a structurally validated JWT ready for signature verification.
type Token struct {
	header       tokenHeader
	Claims       Claims
	signingInput string
	signature    []byte
}

// SplitAPIKey separates the raw 26-character api key ULID from the JWT.
// The token format is envai_sk_<ulid><jwt> with no separator.
func SplitAPIKey(raw string) (ulid string, jwtRaw string, err error) {
	if !strings.HasPrefix(raw, TokenPrefix) {
		return "", "", ErrMalformedToken
	}
	rest := raw[len(TokenPrefix):]
	if len(rest) <= TokenULIDLength {
		return "", "", ErrMalformedToken
	}
	return rest[:TokenULIDLength], rest[TokenULIDLength:], nil
}

// ParseToken parses the JWT and validates structure, algorithm, expiry and
// scope. It does not verify the signature; call Token.Verify for that.
func ParseToken(raw string) (*Token, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, ErrMalformedToken
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrMalformedToken
	}
	var header tokenHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, ErrInvalidHeader
	}
	if header.Alg != "EdDSA" || header.Kid == "" {
		return nil, ErrInvalidHeader
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrMalformedToken
	}
	var claims Claims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return nil, ErrInvalidClaims
	}
	if claims.Subject == "" || claims.JTI == "" || claims.IssuedAt == 0 {
		return nil, ErrInvalidClaims
	}
	now := time.Now().Unix()
	if claims.ExpiresAt != nil && now >= *claims.ExpiresAt {
		return nil, ErrTokenExpired
	}
	if !hasScope(claims.Scopes, RequiredScope) {
		return nil, ErrMissingScope
	}

	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrMalformedToken
	}

	return &Token{
		header:       header,
		Claims:       claims,
		signingInput: parts[0] + "." + parts[1],
		signature:    signature,
	}, nil
}

// Verify checks the EdDSA signature against the given public key.
func (t *Token) Verify(pub ed25519.PublicKey) error {
	if !ed25519.Verify(pub, []byte(t.signingInput), t.signature) {
		return ErrInvalidSignature
	}
	return nil
}

func hasScope(scopes []string, want string) bool {
	for _, s := range scopes {
		if s == want {
			return true
		}
	}
	return false
}
