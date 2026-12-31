package pii

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

type ContextReceipt struct {
	Scope      Scope
	TurnID     string
	Revision   int64
	SourceSeq  int64
	Messages   json.RawMessage
	Dictionary map[string]string
}

type verifiedContext struct {
	overlayExpanded bool
	turnID          string
	scope           Scope
	revision        int64
	dictionary      map[string]string
	pinned          bool
}

type verifiedContextKey struct{}

func (r ContextReceipt) payload(pinned bool) ([]byte, error) {
	if r.Scope.validate() != nil || r.TurnID == "" || len(r.TurnID) > 80 || r.Revision < 1 || r.SourceSeq < 1 || r.SourceSeq > 9007199254740991 || !json.Valid(r.Messages) || len(r.Messages) > MaxRequestBytes || validateMapping(r.Dictionary) != nil {
		return nil, ErrInvalidResponse
	}
	dictionary := r.Dictionary
	if dictionary == nil {
		dictionary = map[string]string{}
	}
	return json.Marshal(struct {
		Version    string
		Scope      Scope
		TurnID     string
		Revision   int64
		SourceSeq  int64
		Messages   json.RawMessage
		Dictionary map[string]string
		Pinned     bool
	}{"envai-protected-context-v1", r.Scope, r.TurnID, r.Revision, r.SourceSeq, r.Messages, dictionary, pinned})
}

func contextMAC(key []byte, payload []byte) []byte {
	derive := hmac.New(sha256.New, key)
	derive.Write([]byte("envai.context.receipt.signing-key.v1"))
	mac := hmac.New(sha256.New, derive.Sum(nil))
	mac.Write([]byte("envai.context.receipt.v1\x00"))
	mac.Write(payload)
	return mac.Sum(nil)
}

func (k *Keyring) signContext(receipt ContextReceipt, pinned bool) (string, error) {
	payload, err := receipt.payload(pinned)
	if err != nil {
		return "", err
	}
	flag := "0"
	if pinned {
		flag = "1"
	}
	return strings.Join([]string{"v1", base64.RawURLEncoding.EncodeToString([]byte(k.currentID)), flag, base64.RawURLEncoding.EncodeToString(contextMAC(k.current, payload))}, "."), nil
}

func (k *Keyring) verifyContext(receipt ContextReceipt, token string) (bool, error) {
	if len(token) > 256 {
		return false, ErrInvalidResponse
	}
	chunks := strings.Split(token, ".")
	if len(chunks) != 4 || chunks[0] != "v1" || (chunks[2] != "0" && chunks[2] != "1") {
		return false, ErrInvalidResponse
	}
	keyId, err := base64.RawURLEncoding.DecodeString(chunks[1])
	if err != nil {
		return false, ErrInvalidResponse
	}
	key := k.previous[string(keyId)]
	if string(keyId) == k.currentID {
		key = k.current
	}
	if len(key) != 32 {
		return false, ErrInvalidResponse
	}
	signature, err := base64.RawURLEncoding.DecodeString(chunks[3])
	if err != nil || len(signature) != sha256.Size {
		return false, ErrInvalidResponse
	}
	pinned := chunks[2] == "1"
	payload, err := receipt.payload(pinned)
	if err != nil || !hmac.Equal(signature, contextMAC(key, payload)) {
		return false, ErrInvalidResponse
	}
	return pinned, nil
}

type contextReceiptStore interface {
	ContextReceiptKeyring() *Keyring
}

func (s *PostgresStore) ContextReceiptKeyring() *Keyring { return s.keys }

func (s *Service) SignContext(receipt ContextReceipt, snapshot Snapshot) (string, error) {
	store, ok := s.store.(contextReceiptStore)
	if !ok || store.ContextReceiptKeyring() == nil || receipt.Revision != snapshot.Revision || receipt.TurnID != snapshot.TurnID || !maps.Equal(receipt.Dictionary, snapshot.Dictionary) {
		return "", ErrInvalidConfig
	}
	return store.ContextReceiptKeyring().signContext(receipt, snapshot.PinRequired)
}

func (s *Service) VerifyContext(ctx context.Context, receipt ContextReceipt, token string) (context.Context, error) {
	return s.VerifyContextWithOverlay(ctx, receipt, token, nil)
}

func (s *Service) VerifyContextWithOverlay(ctx context.Context, receipt ContextReceipt, token string, overlay map[string]string) (context.Context, error) {
	store, ok := s.store.(contextReceiptStore)
	if !ok || store.ContextReceiptKeyring() == nil {
		return ctx, ErrInvalidConfig
	}
	pinned, err := store.ContextReceiptKeyring().verifyContext(receipt, token)
	if err != nil {
		return ctx, fmt.Errorf("%w: protected context receipt", ErrInvalidResponse)
	}
	merged, err := mergeMappings(receipt.Dictionary, overlay)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, verifiedContextKey{}, verifiedContext{scope: receipt.Scope, turnID: receipt.TurnID, revision: receipt.Revision, dictionary: merged, pinned: pinned, overlayExpanded: !maps.Equal(receipt.Dictionary, merged)}), nil
}

func verifiedRecovery(ctx context.Context, scope Scope, seed map[string]string) (verifiedContext, bool) {
	v, ok := ctx.Value(verifiedContextKey{}).(verifiedContext)
	return v, ok && v.scope == scope && mappingSubset(seed, v.dictionary)
}

type contextFreshnessStore interface {
	CheckContextFreshness(context.Context, Scope, string) error
}

func (s *Service) CheckContextFreshness(ctx context.Context, scope Scope, expectedTurn string) error {
	store, ok := s.store.(contextFreshnessStore)
	if !ok {
		return ErrInvalidConfig
	}
	return store.CheckContextFreshness(ctx, scope, expectedTurn)
}

func (s *Service) SupportsProtectedClientContext() bool {
	if s == nil {
		return false
	}
	store, ok := s.store.(contextReceiptStore)
	if !ok || store.ContextReceiptKeyring() == nil {
		return false
	}
	_, ok = s.store.(contextFreshnessStore)
	return ok
}
