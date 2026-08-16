package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSplitAPIKey(t *testing.T) {
	t.Parallel()

	jwtPart := "eyJhbGciOiJFZERTQSJ9.eyJzdWIiOiJ1In0.sig"
	valid := TokenPrefix + testULID + jwtPart

	tests := []struct {
		name    string
		raw     string
		wantUL  string
		wantJWT string
		wantErr error
	}{
		{"valid", valid, testULID, jwtPart, nil},
		{"missing prefix", testULID + jwtPart, "", "", ErrMalformedToken},
		{"prefix only", TokenPrefix, "", "", ErrMalformedToken},
		{"no jwt after ulid", TokenPrefix + testULID, "", "", ErrMalformedToken},
		{"remainder shorter than ulid", TokenPrefix + "short", "", "", ErrMalformedToken},
		{"empty token", "", "", "", ErrMalformedToken},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ul, jwt, err := SplitAPIKey(tt.raw)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("SplitAPIKey() error = %v, want %v", err, tt.wantErr)
			}
			if ul != tt.wantUL || jwt != tt.wantJWT {
				t.Errorf("SplitAPIKey() = (%q, %q), want (%q, %q)", ul, jwt, tt.wantUL, tt.wantJWT)
			}
		})
	}
}

func TestParseToken(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	exp := time.Now().Add(time.Hour).Unix()
	expired := time.Now().Add(-time.Hour).Unix()

	valid := mintToken(t, priv, testSigningKeyID(), testClaims{Exp: &exp})
	validRaw := strings.TrimPrefix(valid, TokenPrefix)
	validRaw = validRaw[len(testULID):]

	tests := []struct {
		name    string
		jwtRaw  string
		wantErr error
		check   func(t *testing.T, tok *Token)
	}{
		{
			name:    "valid with exp",
			jwtRaw:  validRaw,
			wantErr: nil,
			check: func(t *testing.T, tok *Token) {
				if tok.Claims.Subject != testUserID() || tok.Claims.JTI != testKeyID() {
					t.Errorf("claims = %+v", tok.Claims)
				}
				if tok.header.Kid != testSigningKeyID() {
					t.Errorf("kid = %q", tok.header.Kid)
				}
				if tok.Claims.ExpiresAt == nil || *tok.Claims.ExpiresAt != exp {
					t.Errorf("exp = %v", tok.Claims.ExpiresAt)
				}
			},
		},
		{
			name:    "valid without exp",
			jwtRaw:  strings.TrimPrefix(mintToken(t, priv, testSigningKeyID(), testClaims{}), TokenPrefix)[len(testULID):],
			wantErr: nil,
			check: func(t *testing.T, tok *Token) {
				if tok.Claims.ExpiresAt != nil {
					t.Errorf("exp = %v, want nil (no expiry claim)", *tok.Claims.ExpiresAt)
				}
			},
		},
		{
			name:    "expired",
			jwtRaw:  strings.TrimPrefix(mintToken(t, priv, testSigningKeyID(), testClaims{Exp: &expired}), TokenPrefix)[len(testULID):],
			wantErr: ErrTokenExpired,
		},
		{
			name:    "missing scope",
			jwtRaw:  strings.TrimPrefix(mintToken(t, priv, testSigningKeyID(), testClaims{Scopes: []string{"chat:read"}}), TokenPrefix)[len(testULID):],
			wantErr: ErrMissingScope,
		},
		{
			name:    "too many segments",
			jwtRaw:  validRaw + ".extra",
			wantErr: ErrMalformedToken,
		},
		{
			name:    "bad header base64",
			jwtRaw:  "not-base64!!." + validRaw[strings.Index(validRaw, ".")+1:],
			wantErr: ErrMalformedToken,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tok, err := ParseToken(tt.jwtRaw)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParseToken() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil {
				if tok == nil {
					t.Fatal("ParseToken() = nil token")
				}
				if tt.check != nil {
					tt.check(t, tok)
				}
			}
		})
	}
}

func TestParseTokenWrongAlg(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	token := mintToken(t, priv, testSigningKeyID(), testClaims{})
	raw := strings.TrimPrefix(token, TokenPrefix)[len(testULID):]

	parts := strings.Split(raw, ".")
	header, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode header: %v", err)
	}
	header = []byte(`{"alg":"RS256","kid":"` + testSigningKeyID() + `"}`)
	parts[0] = base64.RawURLEncoding.EncodeToString(header)

	_, err = ParseToken(strings.Join(parts, "."))
	if !errors.Is(err, ErrInvalidHeader) {
		t.Fatalf("ParseToken() error = %v, want ErrInvalidHeader", err)
	}
}

func TestParseTokenMissingRequiredClaims(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	cases := []testClaims{
		{},
		{Sub: testUserID(), Scopes: []string{RequiredScope}, IAT: time.Now().Unix()},
		{Sub: testUserID(), JTI: testKeyID(), Scopes: []string{RequiredScope}},
	}
	for _, c := range cases {
		token := strings.TrimPrefix(mintClaims(t, priv, testSigningKeyID(), c), TokenPrefix)[len(testULID):]
		if _, err := ParseToken(token); !errors.Is(err, ErrInvalidClaims) {
			t.Errorf("ParseToken(%+v) error = %v, want ErrInvalidClaims", c, err)
		}
	}
}

func TestTokenVerify(t *testing.T) {
	t.Parallel()

	priv := newTestKey(t)
	pub := priv.Public().(ed25519.PublicKey)
	token := strings.TrimPrefix(mintToken(t, priv, testSigningKeyID(), testClaims{}), TokenPrefix)[len(testULID):]

	tok, err := ParseToken(token)
	if err != nil {
		t.Fatalf("ParseToken() error = %v", err)
	}

	if err := tok.Verify(pub); err != nil {
		t.Errorf("Verify() with matching key = %v, want nil", err)
	}

	_, otherPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("generate other key: %v", err)
	}
	if err := tok.Verify(otherPriv.Public().(ed25519.PublicKey)); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("Verify() with wrong key = %v, want ErrInvalidSignature", err)
	}
}
