package pii

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func testKeyring(t *testing.T, id string, fill byte) *Keyring {
	t.Helper()
	key := make([]byte, 32)
	for index := range key {
		key[index] = fill
	}
	keyring, err := NewKeyring(id, base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	return keyring
}

func TestEnvelopeRoundTripAndAADBinding(t *testing.T) {
	t.Parallel()
	keyring := testKeyring(t, "k1", 1)
	scope := Scope{UserID: "usr_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	dictionary := map[string]string{"[EMAIL_1]": "Mario Rossi"}
	sealed, err := keyring.encrypt(recordScope, scope, "", 7, dictionary)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "Mario Rossi") {
		t.Fatal("envelope contains plaintext")
	}
	var opened map[string]string
	if err = keyring.decrypt(recordScope, scope, "", 7, sealed, &opened); err != nil {
		t.Fatal(err)
	}
	if opened["[EMAIL_1]"] != "Mario Rossi" {
		t.Fatal(opened)
	}
	wrongScopes := []Scope{
		{UserID: "usr_2", WorkspaceID: "wsp_1", ChatID: "cht_1"},
		{UserID: "usr_1", WorkspaceID: "wsp_2", ChatID: "cht_1"},
		{UserID: "usr_1", WorkspaceID: "wsp_1", ChatID: "cht_2"},
	}
	for _, wrong := range wrongScopes {
		if err = keyring.decrypt(recordScope, wrong, "", 7, sealed, &opened); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("wrong scope %+v: %v", wrong, err)
		}
	}
	if err = keyring.decrypt(recordScope, scope, "turn", 7, sealed, &opened); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	if err = keyring.decrypt(recordScope, scope, "", 8, sealed, &opened); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	if err = keyring.decrypt(recordTurn, scope, "", 7, sealed, &opened); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
}

func TestEnvelopeRejectsTampering(t *testing.T) {
	t.Parallel()
	keyring := testKeyring(t, "k1", 2)
	scope := Scope{UserID: "usr_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	sealed, err := keyring.encrypt(recordTurn, scope, "cmpl_1", 3, turnState{Seed: map[string]string{"[EMAIL_1]": "Alice"}, Delta: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	mutations := []func(*envelope){
		func(value *envelope) { value.Ciphertext = mutateBase64(value.Ciphertext) },
		func(value *envelope) { value.Nonce = mutateBase64(value.Nonce) },
		func(value *envelope) { value.Version = 2 },
		func(value *envelope) { value.KeyID = "unknown" },
		func(value *envelope) { value.Ciphertext = "" },
	}
	for index, mutate := range mutations {
		var wrapped envelope
		if err = json.Unmarshal([]byte(sealed), &wrapped); err != nil {
			t.Fatal(err)
		}
		mutate(&wrapped)
		changed, marshalErr := json.Marshal(wrapped)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		var opened turnState
		if err = keyring.decrypt(recordTurn, scope, "cmpl_1", 3, string(changed), &opened); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("mutation %d error = %v", index, err)
		}
	}
}

func mutateBase64(value string) string {
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(decoded) == 0 {
		return "AA=="
	}
	decoded[len(decoded)-1] ^= 0xff
	return base64.StdEncoding.EncodeToString(decoded)
}

func TestEnvelopeWrongKeyAndPreviousRing(t *testing.T) {
	t.Parallel()
	oldKeyring := testKeyring(t, "old", 3)
	scope := Scope{UserID: "usr_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	sealed, err := oldKeyring.encrypt(recordScope, scope, "", 1, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	wrong := testKeyring(t, "old", 4)
	var opened map[string]string
	if err = wrong.decrypt(recordScope, scope, "", 1, sealed, &opened); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	oldEncoded := base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(rune(3)), 32)))
	currentEncoded := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("d", 32)))
	rotated, err := NewKeyringWithPrevious("new", currentEncoded, map[string]string{"old": oldEncoded})
	if err != nil {
		t.Fatal(err)
	}
	sealedOld, err := oldKeyring.encrypt(recordScope, scope, "", 1, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if err = rotated.decrypt(recordScope, scope, "", 1, sealedOld, &opened); err != nil || opened["[EMAIL_1]"] != "Alice" {
		t.Fatal(opened, err)
	}
}

func TestKeyringValidation(t *testing.T) {
	t.Parallel()
	valid := base64.StdEncoding.EncodeToString(make([]byte, 32))
	invalid := []struct {
		id       string
		key      string
		previous map[string]string
	}{
		{"", valid, nil},
		{"bad key", valid, nil},
		{strings.Repeat("k", 65), valid, nil},
		{"current", "not-base64", nil},
		{"current", base64.StdEncoding.EncodeToString(make([]byte, 31)), nil},
		{"current", valid, map[string]string{"current": valid}},
		{"current", valid, map[string]string{"old": "not-base64"}},
	}
	for _, testCase := range invalid {
		if _, err := NewKeyringWithPrevious(testCase.id, testCase.key, testCase.previous); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("accepted %+v: %v", testCase, err)
		}
	}
	raw := base64.RawStdEncoding.EncodeToString(make([]byte, 32))
	if _, err := NewKeyring("raw", raw); err != nil {
		t.Fatal(err)
	}
}

func TestRecordAADIsUnambiguous(t *testing.T) {
	t.Parallel()
	first := recordAAD("scope", Scope{UserID: "a", WorkspaceID: "bc", ChatID: "d"}, "", 1)
	second := recordAAD("scope", Scope{UserID: "ab", WorkspaceID: "c", ChatID: "d"}, "", 1)
	if string(first) == string(second) {
		t.Fatal("ambiguous AAD")
	}
	if string(recordAAD(recordScope, Scope{}, "", 1)) == string(recordAAD(recordScope, Scope{}, "", 2)) {
		t.Fatal("revision not bound")
	}
}
