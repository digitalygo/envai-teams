package clienttools

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	scopedTestChatID = "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	scopedTestTurnID = "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"
)

type scopedFailSecondSigner struct {
	mu       sync.Mutex
	calls    int
	payloads []string
	sig      string
	kid      string
}

func (s *scopedFailSecondSigner) Sign(_ context.Context, payload []byte) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.payloads = append(s.payloads, string(payload))
	if s.calls == 2 {
		return "", "", errors.New("scoped key unavailable")
	}
	return s.sig, s.kid, nil
}

type sequenceSigner struct {
	mu    sync.Mutex
	calls int
	sigs  []string
	kids  []string
}

func (s *sequenceSigner) Sign(_ context.Context, payload []byte) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.calls
	s.calls++
	if idx >= len(s.sigs) {
		idx = len(s.sigs) - 1
	}
	return s.sigs[idx], s.kids[idx], nil
}

type stubKeySource struct {
	kid  string
	priv ed25519.PrivateKey
}

func (s stubKeySource) ActiveSigningKey(context.Context) (string, ed25519.PrivateKey, error) {
	return s.kid, s.priv, nil
}

type rotatingKeySource struct {
	mu    sync.Mutex
	calls int
	kids  []string
	privs []ed25519.PrivateKey
}

func (s *rotatingKeySource) ActiveSigningKey(context.Context) (string, ed25519.PrivateKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.calls
	if idx >= len(s.kids) {
		idx = len(s.kids) - 1
	}
	s.calls++
	return s.kids[idx], s.privs[idx], nil
}

func newScopedTestBroker(signer RequestSigner) *Broker {
	return NewForegroundBroker(signer, scopedTestChatID, scopedTestTurnID)
}

func TestForegroundRequestHasLegacyAndScopedProofs(t *testing.T) {
	t.Parallel()
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newScopedTestBroker(signer)
	args := json.RawMessage(`{"to":"a@b.c","subject":"hi"}`)
	resCh := runRequest(t, b, testDefinition("send_email", time.Hour), args, emit.emit)
	req := waitForRequestPayload(t, emit)
	callID := req["call_id"].(string)
	sigMap := req["signature"].(map[string]any)
	if sigMap["alg"] != "EdDSA" || sigMap["kid"] != brokerTestKID || sigMap["sig"] != brokerTestSig {
		t.Fatalf("legacy signature = %v", sigMap)
	}
	scopedMap := sigMap["scoped"].(map[string]any)
	if scopedMap["version"] != ScopedSignatureVersion || scopedMap["kid"] != brokerTestKID || scopedMap["sig"] != brokerTestSig {
		t.Fatalf("scoped signature = %v", scopedMap)
	}
	if len(sigMap) != 4 {
		t.Fatalf("signature keys = %v, want alg kid sig scoped", sigMap)
	}
	payloads := signer.SignedPayloads()
	if len(payloads) != 2 {
		t.Fatalf("signed payload count = %d, want 2", len(payloads))
	}
	wantLegacy := callID + "\n" + "send_email" + "\n" + `{"subject":"hi","to":"a@b.c"}`
	if payloads[0] != wantLegacy {
		t.Errorf("legacy payload = %q, want %q", payloads[0], wantLegacy)
	}
	wantScoped := scopedPreimagePrefix + scopedTestChatID + "\n" + scopedTestTurnID + "\n" + callID + "\n" + "send_email" + "\n" + `{"subject":"hi","to":"a@b.c"}`
	if payloads[1] != wantScoped {
		t.Errorf("scoped payload = %q, want %q", payloads[1], wantScoped)
	}
	if err := b.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case res := <-resCh:
		if res.out != `{"sent":true}` || res.isError || res.err != nil {
			t.Fatalf("Request() = (%q, %v, %v)", res.out, res.isError, res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned")
	}
}

func TestForegroundInvalidCoordinatesFailClosed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		chatID string
		turnID string
		tool   string
	}{
		{name: "empty chat", chatID: "", turnID: scopedTestTurnID, tool: "send_email"},
		{name: "empty turn", chatID: scopedTestChatID, turnID: "", tool: "send_email"},
		{name: "empty tool", chatID: scopedTestChatID, turnID: scopedTestTurnID, tool: ""},
		{name: "chat newline", chatID: "cht_bad\ninjection", turnID: scopedTestTurnID, tool: "send_email"},
		{name: "turn newline", chatID: scopedTestChatID, turnID: "cmpl_bad\ninjection", tool: "send_email"},
		{name: "tool newline", chatID: scopedTestChatID, turnID: scopedTestTurnID, tool: "send_email\ninjection"},
		{name: "chat prefix", chatID: "chat_01ARZ3NDEKTSV4RRFFQ69G5FAV", turnID: scopedTestTurnID, tool: "send_email"},
		{name: "turn prefix", chatID: scopedTestChatID, turnID: "turn_01ARZ3NDEKTSV4RRFFQ69G5FAV", tool: "send_email"},
		{name: "tool uppercase", chatID: scopedTestChatID, turnID: scopedTestTurnID, tool: "Send_email"},
		{name: "tool dash", chatID: scopedTestChatID, turnID: scopedTestTurnID, tool: "send-email"},
		{name: "tool digit lead", chatID: scopedTestChatID, turnID: scopedTestTurnID, tool: "9send_email"},
		{name: "chat illegal", chatID: "cht_bad space", turnID: scopedTestTurnID, tool: "send_email"},
		{name: "chat long", chatID: "cht_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", turnID: scopedTestTurnID, tool: "send_email"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
			emit := &fakeEmit{}
			b := NewForegroundBroker(signer, tc.chatID, tc.turnID)
			_, _, err := b.Request(context.Background(), testDefinition(tc.tool, time.Hour), json.RawMessage(`{}`), emit.emit)
			if !errors.Is(err, ErrScopedCoordinatesInvalid) {
				t.Fatalf("Request() error = %v, want ErrScopedCoordinatesInvalid", err)
			}
			if len(signer.SignedPayloads()) != 0 {
				t.Fatalf("signed payloads = %v, want none before validation", signer.SignedPayloads())
			}
			if len(emit.Events()) != 0 {
				t.Fatalf("emitted events = %v, want none", emit.Events())
			}
			if len(b.pending) != 0 {
				t.Fatalf("pending = %d, want 0", len(b.pending))
			}
		})
	}
}

func TestScopedSigningErrorFailsClosedWithoutFallback(t *testing.T) {
	t.Parallel()
	signer := &scopedFailSecondSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newScopedTestBroker(signer)
	_, _, err := b.Request(context.Background(), testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit.emit)
	if err == nil || !strings.Contains(err.Error(), "sign scoped") {
		t.Fatalf("Request() error = %v, want sign scoped failure", err)
	}
	if len(emit.Events()) != 0 {
		t.Fatalf("emitted = %v, want none without fallback", emit.Events())
	}
	if len(b.pending) != 0 {
		t.Fatalf("pending = %d, want 0", len(b.pending))
	}
	if len(signer.payloads) != 2 {
		t.Fatalf("signed payloads = %d, want 2 attempts", len(signer.payloads))
	}
}

func TestForegroundSharesCoordinatesAcrossCalls(t *testing.T) {
	t.Parallel()
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newScopedTestBroker(signer)
	args := json.RawMessage(`{"to":"synthetic@example.test"}`)
	firstCh := runRequest(t, b, testDefinition("send_email", time.Hour), args, emit.emit)
	firstID := waitForRequestCallID(t, emit)
	if err := b.Resolve(firstID, `{"ok":true}`, false); err != nil {
		t.Fatalf("first Resolve() error = %v", err)
	}
	select {
	case <-firstCh:
	case <-time.After(5 * time.Second):
		t.Fatal("first Request() never returned")
	}
	secondCh := runRequest(t, b, testDefinition("send_email", time.Hour), args, emit.emit)
	payloads := signer.SignedPayloads()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(payloads) >= 4 {
			break
		}
		time.Sleep(time.Millisecond)
		payloads = signer.SignedPayloads()
	}
	if len(payloads) != 4 {
		t.Fatalf("signed payloads = %d, want 4", len(payloads))
	}
	wantPrefix := scopedPreimagePrefix + scopedTestChatID + "\n" + scopedTestTurnID + "\n"
	if !strings.HasPrefix(payloads[1], wantPrefix) || !strings.HasPrefix(payloads[3], wantPrefix) {
		t.Fatalf("scoped payloads missing shared prefix: %q %q", payloads[1], payloads[3])
	}
	if payloads[1] == payloads[3] {
		t.Errorf("scoped payloads identical across calls, want distinct call ids")
	}
	secondID := ""
	for _, e := range emit.Events() {
		if e.typ == EventToolRequest {
			if id, _ := e.payload["call_id"].(string); id != firstID {
				secondID = id
			}
		}
	}
	if secondID == "" {
		t.Fatal("second call id missing")
	}
	if err := b.Resolve(secondID, `{"ok":true}`, false); err != nil {
		t.Fatalf("second Resolve() error = %v", err)
	}
	select {
	case <-secondCh:
	case <-time.After(5 * time.Second):
		t.Fatal("second Request() never returned")
	}
}

func TestRealEd25519BothProofsVerify(t *testing.T) {
	t.Parallel()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	kid := "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	signer := NewSigner(stubKeySource{kid: kid, priv: privateKey})
	emit := &fakeEmit{}
	b := newScopedTestBroker(signer)
	args := json.RawMessage(`{"to":"synthetic@example.test","subject":"hello"}`)
	resCh := runRequest(t, b, testDefinition("send_email", time.Hour), args, emit.emit)
	req := waitForRequestPayload(t, emit)
	callID := req["call_id"].(string)
	sigMap := req["signature"].(map[string]any)
	scopedMap := sigMap["scoped"].(map[string]any)
	if sigMap["kid"] != kid || scopedMap["kid"] != kid {
		t.Fatalf("kids = %v %v, want %s", sigMap["kid"], scopedMap["kid"], kid)
	}
	canonicalArgs, err := CanonicalizeJSON(args)
	if err != nil {
		t.Fatal(err)
	}
	legacyPreimage := callID + "\n" + "send_email" + "\n" + string(canonicalArgs)
	legacySig, err := base64.RawURLEncoding.DecodeString(sigMap["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(publicKey, []byte(legacyPreimage), legacySig) {
		t.Error("legacy proof does not verify")
	}
	scopedPreimage := scopedPreimagePrefix + scopedTestChatID + "\n" + scopedTestTurnID + "\n" + callID + "\n" + "send_email" + "\n" + string(canonicalArgs)
	scopedSig, err := base64.RawURLEncoding.DecodeString(scopedMap["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(publicKey, []byte(scopedPreimage), scopedSig) {
		t.Error("scoped proof does not verify")
	}
	gotArgs := req["args"].(map[string]any)
	if gotArgs["to"] != "synthetic@example.test" || gotArgs["subject"] != "hello" {
		t.Fatalf("emitted args = %v", gotArgs)
	}
	if err := b.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case <-resCh:
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned")
	}
}

func TestRealEd25519RebindRejected(t *testing.T) {
	t.Parallel()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	kid := "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	signer := NewSigner(stubKeySource{kid: kid, priv: privateKey})
	emit := &fakeEmit{}
	b := newScopedTestBroker(signer)
	args := json.RawMessage(`{"to":"synthetic@example.test"}`)
	resCh := runRequest(t, b, testDefinition("send_email", time.Hour), args, emit.emit)
	req := waitForRequestPayload(t, emit)
	callID := req["call_id"].(string)
	sigMap := req["signature"].(map[string]any)
	scopedMap := sigMap["scoped"].(map[string]any)
	scopedSig, err := base64.RawURLEncoding.DecodeString(scopedMap["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	canonicalArgs, err := CanonicalizeJSON(args)
	if err != nil {
		t.Fatal(err)
	}
	otherCanonicalArgs, err := CanonicalizeJSON(json.RawMessage(`{"to":"other@example.test"}`))
	if err != nil {
		t.Fatal(err)
	}
	variants := map[string]string{
		"chat":   scopedPreimagePrefix + "cht_01ARZ3NDEKTSV4RRFFQ69G5FBV\n" + scopedTestTurnID + "\n" + callID + "\n" + "send_email" + "\n" + string(canonicalArgs),
		"turn":   scopedPreimagePrefix + scopedTestChatID + "\n" + "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FBV\n" + callID + "\n" + "send_email" + "\n" + string(canonicalArgs),
		"call":   scopedPreimagePrefix + scopedTestChatID + "\n" + scopedTestTurnID + "\n" + "tc_01ARZ3NDEKTSV4RRFFQ69G5FBV" + "\n" + "send_email" + "\n" + string(canonicalArgs),
		"tool":   scopedPreimagePrefix + scopedTestChatID + "\n" + scopedTestTurnID + "\n" + callID + "\n" + "other_tool" + "\n" + string(canonicalArgs),
		"args":   scopedPreimagePrefix + scopedTestChatID + "\n" + scopedTestTurnID + "\n" + callID + "\n" + "send_email" + "\n" + string(otherCanonicalArgs),
		"prefix": "envai-teams:client-tool:scope:v2\n" + scopedTestChatID + "\n" + scopedTestTurnID + "\n" + callID + "\n" + "send_email" + "\n" + string(canonicalArgs),
	}
	for name, preimage := range variants {
		if ed25519.Verify(publicKey, []byte(preimage), scopedSig) {
			t.Errorf("rebound %s preimage verified", name)
		}
	}
	legacySig, err := base64.RawURLEncoding.DecodeString(sigMap["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	legacyPreimage := callID + "\n" + "send_email" + "\n" + string(canonicalArgs)
	if !ed25519.Verify(publicKey, []byte(legacyPreimage), legacySig) {
		t.Error("legacy proof does not verify on original")
	}
	if err := b.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case <-resCh:
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned")
	}
}

func TestRealEd25519SeparateKidsAcrossRotation(t *testing.T) {
	t.Parallel()
	publicA, privateA, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicB, privateB, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	kidA := "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	kidB := "sig_01ARZ3NDEKTSV4RRFFQ69G5FBV"
	source := &rotatingKeySource{kids: []string{kidA, kidB}, privs: []ed25519.PrivateKey{privateA, privateB}}
	signer := NewSigner(source)
	emit := &fakeEmit{}
	b := newScopedTestBroker(signer)
	args := json.RawMessage(`{"to":"synthetic@example.test"}`)
	resCh := runRequest(t, b, testDefinition("send_email", time.Hour), args, emit.emit)
	req := waitForRequestPayload(t, emit)
	callID := req["call_id"].(string)
	sigMap := req["signature"].(map[string]any)
	scopedMap := sigMap["scoped"].(map[string]any)
	if sigMap["kid"] != kidA {
		t.Fatalf("legacy kid = %v, want %s", sigMap["kid"], kidA)
	}
	if scopedMap["kid"] != kidB {
		t.Fatalf("scoped kid = %v, want %s", scopedMap["kid"], kidB)
	}
	canonicalArgs, err := CanonicalizeJSON(args)
	if err != nil {
		t.Fatal(err)
	}
	legacyPreimage := callID + "\n" + "send_email" + "\n" + string(canonicalArgs)
	legacySig, err := base64.RawURLEncoding.DecodeString(sigMap["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(publicA, []byte(legacyPreimage), legacySig) {
		t.Error("legacy proof does not verify with key A")
	}
	if ed25519.Verify(publicB, []byte(legacyPreimage), legacySig) {
		t.Error("legacy proof verifies with key B, want separate kids")
	}
	scopedPreimage := scopedPreimagePrefix + scopedTestChatID + "\n" + scopedTestTurnID + "\n" + callID + "\n" + "send_email" + "\n" + string(canonicalArgs)
	scopedSig, err := base64.RawURLEncoding.DecodeString(scopedMap["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(publicB, []byte(scopedPreimage), scopedSig) {
		t.Error("scoped proof does not verify with key B")
	}
	if ed25519.Verify(publicA, []byte(scopedPreimage), scopedSig) {
		t.Error("scoped proof verifies with key A, want separate kids")
	}
	if err := b.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case <-resCh:
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned")
	}
}

func TestLegacyBrokerOmitsScopedProof(t *testing.T) {
	t.Parallel()
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := NewBroker(signer, scopedTestTurnID)
	resCh := runRequest(t, b, testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit.emit)
	req := waitForRequestPayload(t, emit)
	sigMap := req["signature"].(map[string]any)
	if _, ok := sigMap["scoped"]; ok {
		t.Fatalf("legacy signature carries scoped: %v", sigMap)
	}
	if len(sigMap) != 3 {
		t.Fatalf("signature keys = %v, want 3", sigMap)
	}
	if len(signer.SignedPayloads()) != 1 {
		t.Fatalf("signed payloads = %d, want 1", len(signer.SignedPayloads()))
	}
	callID := req["call_id"].(string)
	if err := b.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case <-resCh:
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned")
	}
}

func TestSequenceSignerKeepsSeparateKids(t *testing.T) {
	t.Parallel()
	signer := &sequenceSigner{sigs: []string{"legacy-sig", "scoped-sig"}, kids: []string{"kid-legacy", "kid-scoped"}}
	emit := &fakeEmit{}
	b := newScopedTestBroker(signer)
	resCh := runRequest(t, b, testDefinition("send_email", time.Hour), json.RawMessage(`{}`), emit.emit)
	req := waitForRequestPayload(t, emit)
	sigMap := req["signature"].(map[string]any)
	scopedMap := sigMap["scoped"].(map[string]any)
	if sigMap["kid"] != "kid-legacy" || sigMap["sig"] != "legacy-sig" {
		t.Fatalf("legacy = %v", sigMap)
	}
	if scopedMap["kid"] != "kid-scoped" || scopedMap["sig"] != "scoped-sig" {
		t.Fatalf("scoped = %v", scopedMap)
	}
	callID := req["call_id"].(string)
	if err := b.Resolve(callID, `{"sent":true}`, false); err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	select {
	case <-resCh:
	case <-time.After(5 * time.Second):
		t.Fatal("Request() never returned")
	}
}

func TestForegroundInvalidArgsFailClosed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		args   json.RawMessage
		secret string
	}{
		{name: "nil", args: nil},
		{name: "empty", args: json.RawMessage(``)},
		{name: "whitespace", args: json.RawMessage("   \t\n  ")},
		{name: "array", args: json.RawMessage(`[1,2,"secret-value"]`), secret: "secret-value"},
		{name: "empty array", args: json.RawMessage(`[]`)},
		{name: "null", args: json.RawMessage(`null`)},
		{name: "bool true", args: json.RawMessage(`true`)},
		{name: "number scalar", args: json.RawMessage(`42`)},
		{name: "string scalar", args: json.RawMessage(`"secret-scalar"`), secret: "secret-scalar"},
		{name: "malformed unclosed", args: json.RawMessage(`{"secret":"secret-unclosed"`), secret: "secret-unclosed"},
		{name: "malformed key", args: json.RawMessage(`{secret:1}`), secret: "secret"},
		{name: "trailing garbage", args: json.RawMessage(`{"a":"secret-trail"} x`), secret: "secret-trail"},
		{name: "multiple objects", args: json.RawMessage(`{"a":"secret-multi"}{"b":2}`), secret: "secret-multi"},
		{name: "duplicate keys", args: json.RawMessage(`{"a":"secret-dup-1","a":"secret-dup-2"}`), secret: "secret-dup"},
		{name: "nested duplicate keys", args: json.RawMessage(`{"x":{"k":"secret-nested-1","k":"secret-nested-2"}}`), secret: "secret-nested"},
		{name: "unicode duplicate keys", args: json.RawMessage(`{"\u0061":"secret-u-1","a":"secret-u-2"}`), secret: "secret-u"},
		{name: "canonicalization number overflow", args: json.RawMessage(`{"secret":1e999}`), secret: "1e999"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
			emit := &fakeEmit{}
			b := newScopedTestBroker(signer)
			_, _, err := b.Request(context.Background(), testDefinition("send_email", time.Hour), tc.args, emit.emit)
			if !errors.Is(err, ErrScopedArgsInvalid) {
				t.Fatalf("Request() error = %v, want ErrScopedArgsInvalid", err)
			}
			if err.Error() != ErrScopedArgsInvalid.Error() {
				t.Fatalf("Request() error string = %q, want fixed %q", err.Error(), ErrScopedArgsInvalid.Error())
			}
			if tc.secret != "" && strings.Contains(err.Error(), tc.secret) {
				t.Fatalf("Request() error leaked raw args: %q", err.Error())
			}
			if len(signer.SignedPayloads()) != 0 {
				t.Fatalf("signed payloads = %v, want none", signer.SignedPayloads())
			}
			if len(emit.Events()) != 0 {
				t.Fatalf("emitted events = %v, want none", emit.Events())
			}
			if len(b.pending) != 0 {
				t.Fatalf("pending = %d, want 0", len(b.pending))
			}
		})
	}
}

func TestForegroundValidEdgeArgsVerifyEmittedRepresentation(t *testing.T) {
	t.Parallel()
	type wireScoped struct {
		Version int    `json:"version"`
		Kid     string `json:"kid"`
		Sig     string `json:"sig"`
	}
	type wireSignature struct {
		Alg    string      `json:"alg"`
		Kid    string      `json:"kid"`
		Sig    string      `json:"sig"`
		Scoped *wireScoped `json:"scoped"`
	}
	type wireToolRequest struct {
		CallID    string          `json:"call_id"`
		ToolName  string          `json:"tool_name"`
		Kind      string          `json:"kind"`
		Args      json.RawMessage `json:"args"`
		Signature wireSignature   `json:"signature"`
	}

	cases := []struct {
		name          string
		args          json.RawMessage
		wantCanonical string
		checkWire     func(t *testing.T, wireArgs string)
	}{
		{
			name:          "empty object",
			args:          json.RawMessage(`{}`),
			wantCanonical: `{}`,
		},
		{
			name:          "empty containers",
			args:          json.RawMessage(`{"obj":{},"arr":[],"nested":{"a":{},"b":[]}}`),
			wantCanonical: `{"arr":[],"nested":{"a":{},"b":[]},"obj":{}}`,
			checkWire: func(t *testing.T, wireArgs string) {
				if !strings.Contains(wireArgs, `"obj":{}`) || !strings.Contains(wireArgs, `"arr":[]`) {
					t.Fatalf("wire args lost empty containers: %s", wireArgs)
				}
			},
		},
		{
			name:          "numeric edge cases",
			args:          json.RawMessage(`{"zero":-0,"float":56.0,"sci":1E30,"tiny":1e-27,"prec":333333333.33333329,"neg":-42.5}`),
			wantCanonical: `{"float":56,"neg":-42.5,"prec":333333333.3333333,"sci":1e+30,"tiny":1e-27,"zero":0}`,
			checkWire: func(t *testing.T, wireArgs string) {
				for _, token := range []string{`"float":56`, `"sci":1e+30`, `"tiny":1e-27`, `"zero":0`, `"prec":333333333.3333333`, `"neg":-42.5`} {
					if !strings.Contains(wireArgs, token) {
						t.Fatalf("wire args missing %s in %s", token, wireArgs)
					}
				}
			},
		},
		{
			name:          "unicode html and whitespace",
			args:          json.RawMessage("  { \"b\" : \"€</script>\" , \"a\" : null, \"c\" : true }  "),
			wantCanonical: `{"a":null,"b":"€</script>","c":true}`,
		},
		{
			name:          "privacy protected placeholder",
			args:          json.RawMessage(`{"to":"[EMAIL_1]","count":42}`),
			wantCanonical: `{"count":42,"to":"[EMAIL_1]"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			kid := "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
			signer := NewSigner(stubKeySource{kid: kid, priv: privateKey})
			emit := &fakeEmit{}
			b := newScopedTestBroker(signer)

			resCh := runRequest(t, b, testDefinition("send_email", time.Hour), tc.args, emit.emit)
			req := waitForRequestPayload(t, emit)
			wireBytes, err := json.Marshal(req)
			if err != nil {
				t.Fatalf("json.Marshal(req) error = %v", err)
			}
			var decoded wireToolRequest
			if err := json.Unmarshal(wireBytes, &decoded); err != nil {
				t.Fatalf("json.Unmarshal(wireBytes) error = %v", err)
			}
			if tc.checkWire != nil {
				tc.checkWire(t, string(decoded.Args))
			}
			emittedCanonical, err := CanonicalizeJSON(decoded.Args)
			if err != nil {
				t.Fatalf("CanonicalizeJSON(emitted args) error = %v", err)
			}
			if string(emittedCanonical) != tc.wantCanonical {
				t.Fatalf("emitted canonical args = %s, want %s", emittedCanonical, tc.wantCanonical)
			}
			legacySig, err := base64.RawURLEncoding.DecodeString(decoded.Signature.Sig)
			if err != nil {
				t.Fatal(err)
			}
			legacyPreimage := decoded.CallID + "\n" + decoded.ToolName + "\n" + string(emittedCanonical)
			if !ed25519.Verify(publicKey, []byte(legacyPreimage), legacySig) {
				t.Error("legacy signature failed against emitted representation")
			}
			if decoded.Signature.Scoped == nil || decoded.Signature.Scoped.Version != ScopedSignatureVersion {
				t.Fatalf("scoped signature missing or wrong version: %+v", decoded.Signature.Scoped)
			}
			scopedSig, err := base64.RawURLEncoding.DecodeString(decoded.Signature.Scoped.Sig)
			if err != nil {
				t.Fatal(err)
			}
			scopedPreimage := scopedPreimagePrefix + scopedTestChatID + "\n" + scopedTestTurnID + "\n" + decoded.CallID + "\n" + decoded.ToolName + "\n" + string(emittedCanonical)
			if !ed25519.Verify(publicKey, []byte(scopedPreimage), scopedSig) {
				t.Error("scoped signature failed against emitted representation")
			}

			if err := b.Resolve(decoded.CallID, `{"sent":true}`, false); err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			select {
			case res := <-resCh:
				if res.err != nil {
					t.Fatalf("Request() error = %v", res.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Request() never returned")
			}
		})
	}
}

func TestLegacyBrokerRetainsFallbackOnInvalidArgs(t *testing.T) {
	t.Parallel()
	for _, raw := range []json.RawMessage{nil, json.RawMessage(``), json.RawMessage(`{"a":`)} {
		signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
		emit := &fakeEmit{}
		b := NewBroker(signer, scopedTestTurnID)
		resCh := runRequest(t, b, testDefinition("send_email", time.Hour), raw, emit.emit)
		req := waitForRequestPayload(t, emit)
		callID := req["call_id"].(string)
		payloads := signer.SignedPayloads()
		if len(payloads) != 1 || payloads[0] != callID+"\nsend_email\n{}" {
			t.Fatalf("legacy payloads = %v", payloads)
		}
		if err := b.Resolve(callID, `{"ok":true}`, false); err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		select {
		case res := <-resCh:
			if res.err != nil {
				t.Fatalf("Request() error = %v", res.err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Request() never returned")
		}
	}
}

func TestForegroundAlreadyCancelledReturnsCtxErrorWithoutSigning(t *testing.T) {
	t.Parallel()
	signer := &fakeSigner{sig: brokerTestSig, kid: brokerTestKID}
	emit := &fakeEmit{}
	b := newScopedTestBroker(signer)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := b.Request(ctx, testDefinition("send_email", time.Hour), json.RawMessage(`{"secret":`), emit.emit)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Request() error = %v, want context.Canceled", err)
	}
	if errors.Is(err, ErrScopedArgsInvalid) {
		t.Fatalf("Request() error = %v, want ctx error before invalid-args rejection", err)
	}
	if len(signer.SignedPayloads()) != 0 {
		t.Fatalf("signed payloads = %v, want none", signer.SignedPayloads())
	}
	if len(emit.Events()) != 0 {
		t.Fatalf("emitted events = %v, want none", emit.Events())
	}
	if len(b.pending) != 0 {
		t.Fatalf("pending = %d, want 0", len(b.pending))
	}
}
