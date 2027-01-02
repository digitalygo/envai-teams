package pii

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestContextReceiptBinding(t *testing.T) {
	old := testKeyring(t, "old", 3)
	r := ContextReceipt{Scope: Scope{ProjectID: "prj_a", WorkspaceID: "wsp_a", ChatID: "cht_a"}, TurnID: "cmpl_a", Revision: 2, SourceSeq: 4, Messages: json.RawMessage(`[{"role":"user","content":"[EMAIL_1] [ZIPCODE_3]"}]`), Dictionary: map[string]string{"[EMAIL_1]": "alice@example.test", "[ZIPCODE_3]": "43121"}}
	token, err := old.signContext(r, true)
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := NewKeyringWithPrevious("new", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("n", 32))), map[string]string{"old": base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(byte(3)), 32)))})
	if err != nil {
		t.Fatal(err)
	}
	if pinned, err := rotated.verifyContext(r, token); err != nil || !pinned {
		t.Fatalf("rotation verify: %v %v", pinned, err)
	}
	for _, mutate := range []func(*ContextReceipt){
		func(r *ContextReceipt) { r.Scope.ProjectID = "prj_b" },
		func(r *ContextReceipt) { r.Scope.ChatID = "cht_b" },
		func(r *ContextReceipt) { r.Scope.WorkspaceID = "wsp_b" },
		func(r *ContextReceipt) { r.TurnID = "cmpl_b" },
		func(r *ContextReceipt) { r.Revision++ },
		func(r *ContextReceipt) { r.SourceSeq++ },
		func(r *ContextReceipt) { r.Messages = json.RawMessage(`[{"role":"user","content":"tampered"}]`) },
		func(r *ContextReceipt) {
			r.Dictionary = map[string]string{"[EMAIL_1]": "bob@example.test", "[ZIPCODE_3]": "43121"}
		},
	} {
		current := r
		mutate(&current)
		if _, err := rotated.verifyContext(current, token); err == nil {
			t.Fatal("accepted altered receipt context")
		}
	}
	for _, bad := range []string{"", token + "a", "v1.bad.0.bad", strings.Repeat("x", 257)} {
		if _, err := rotated.verifyContext(r, bad); err == nil {
			t.Fatal("accepted malformed receipt")
		}
	}
}

func TestProtectedContextReceiptLargeTranscript(t *testing.T) {
	keyring := testKeyring(t, "test", 5)
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	messages := make([]message, 0, 100)
	for i := 0; i < 50; i++ {
		messages = append(messages, message{"user", strings.Repeat("old ", 5000)}, message{"assistant", "certified [EMAIL_1]"})
	}
	raw, err := json.Marshal(messages)
	if err != nil || len(raw) < 1000000 {
		t.Fatal("large fixture did not reach one megabyte")
	}
	r := ContextReceipt{Scope: Scope{ProjectID: "prj_a", WorkspaceID: "wsp_a", ChatID: "cht_a"}, TurnID: "cmpl_a", Revision: 9, SourceSeq: 50, Messages: raw, Dictionary: map[string]string{"[EMAIL_1]": "alice@example.test"}}
	token, err := keyring.signContext(r, false)
	if err != nil || len(token) > 256 {
		t.Fatalf("receipt not bounded: %v", err)
	}
	if _, err = keyring.verifyContext(r, token); err != nil {
		t.Fatal(err)
	}
}
