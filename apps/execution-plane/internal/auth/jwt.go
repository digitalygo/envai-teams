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
	TokenUse  string   `json:"token_use"`
	Issuer    string   `json:"iss"`
	Audience  string   `json:"aud"`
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
	return ParseTokenForKey(raw, "")
}

func ParseTokenForKey(raw, outerULID string) (*Token, error) {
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
	if header.Alg != "EdDSA" || !validEntityID(header.Kid, "sig_") {
		return nil, ErrInvalidHeader
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrMalformedToken
	}
	var rawClaims map[string]json.RawMessage
	if err := json.Unmarshal(claimsBytes, &rawClaims); err != nil {
		return nil, ErrInvalidClaims
	}
	for name := range rawClaims {
		switch name {
		case "sub", "jti", "token_use", "iss", "aud", "scopes", "iat", "exp":
		default:
			return nil, ErrInvalidClaims
		}
	}
	var claims Claims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return nil, ErrInvalidClaims
	}
	if claims.IssuedAt <= 0 || claims.TokenUse != "project_api_key" || claims.Issuer != "envai-teams" || claims.Audience != "envai-project-api" || !validEntityID(claims.Subject, "prj_") || !validEntityID(claims.JTI, "key_") {
		return nil, ErrInvalidClaims
	}
	if outerULID != "" && (len(outerULID) != TokenULIDLength || !validULID(outerULID) || claims.JTI != "key_"+outerULID) {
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

func validEntityID(value, prefix string) bool {
	return strings.HasPrefix(value, prefix) && len(value) == len(prefix)+TokenULIDLength && validULID(value[len(prefix):])
}

func validULID(value string) bool {
	if len(value) != TokenULIDLength || value[0] > '7' {
		return false
	}
	for _, character := range value {
		if !strings.ContainsRune("0123456789ABCDEFGHJKMNPQRSTVWXYZ", character) {
			return false
		}
	}
	return true
}

func hasScope(scopes []string, want string) bool {
	for _, s := range scopes {
		if s == want {
			return true
		}
	}
	return false
}
