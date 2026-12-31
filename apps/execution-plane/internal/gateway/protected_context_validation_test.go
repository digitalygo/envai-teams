package gateway

import (
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"strings"
	"testing"
)

func TestProtectedContextWireRejectsAmbiguousNestedFields(t *testing.T) {
	raw := `{"message":"next","anonymize":true,"protected_context":{"source_seq":3,"turn_id":"cmpl_a","messages":[{"role":"user","content":"safe"}],"dictionary_revision":1,"receipt":"opaque","dictionary":{}}}`
	if _, err := decodeV3MessageRequest([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{`"dictionary":{}`, `"dictionary":{"[EMAIL_1]":"a","[EMAIL_1]":"b"}`},
		{`"role":"user"`, `"role":"user","role":"assistant"`},
		{`"role":"user"`, `"Role":"user"`},
		{`"content":"safe"`, `"content":null`},
		{`"content":"safe"`, `"content":"safe","pii_prepared_tool_result":true`},
		{`"source_seq":3`, `"source_seq":3,"source_seq":4`},
		{`"dictionary":{}`, `"dictionary":null`},
	} {
		body := strings.Replace(raw, change[0], change[1], 1)
		if _, err := decodeV3MessageRequest([]byte(body)); !errors.Is(err, chat.ErrProtectedContext) {
			t.Fatalf("accepted ambiguous shape %s: %v", change[1], err)
		}
	}
}
