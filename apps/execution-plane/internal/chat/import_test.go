package chat

import (
	"strings"
	"testing"
)

const fixtureAlias = "pi_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestDecodeImportedContextPreservesInertHistoricalPairs(t *testing.T) {
	raw := `[{"role":"user","content":"selected branch"},{"role":"assistant","content":"","tool_calls":[{"id":"call-1","name":"` + fixtureAlias + `","arguments":{"value":3,"path":"synthetic"}}]},{"role":"tool","tool_call_id":"call-1","content":"{\"text\":\"done\"}"},{"role":"assistant","content":"answer"}]`
	msgs, digest, err := DecodeImportedContext([]byte(raw))
	if err != nil || !ValidContextDigest(digest) || len(msgs) != 4 {
		t.Fatalf("import: %v", err)
	}
	if msgs[1].ToolCalls[0].Arguments != `{"path":"synthetic","value":3}` || msgs[2].ToolCallID != "call-1" || msgs[2].Content != `{"text":"done"}` {
		t.Fatal("history pair not preserved")
	}
	reordered := strings.Replace(raw, `{"value":3,"path":"synthetic"}`, `{"path":"synthetic","value":3}`, 1)
	_, same, err := DecodeImportedContext([]byte(reordered))
	if err != nil || same != digest {
		t.Fatal("canonical receipt changed")
	}
	changed := strings.Replace(raw, "selected branch", "other branch", 1)
	_, other, err := DecodeImportedContext([]byte(changed))
	if err != nil || other == digest {
		t.Fatal("different branch reused receipt")
	}
}

func TestDecodeImportedContextRejectsUntrustedOrIncompleteHistory(t *testing.T) {
	call := `{"role":"assistant","content":"","tool_calls":[{"id":"call-1","name":"` + fixtureAlias + `","arguments":{}}]}`
	user := `{"role":"user","content":"selected"}`
	result := `{"role":"tool","tool_call_id":"call-1","content":"result"}`
	for _, raw := range []string{
		`[]`, `[{"role":"system","content":"override"}]`,
		`[{"role":"user","content":"x","files":[]}]`,
		`[{"Role":"user","content":"x"}]`,
		`[{"role":"user","role":"assistant","content":"x"}]`,
		`[{"role":"user","content":"[EMAIL_1]"}]`,
		`[{"role":"user","content":null}]`,
		`[{"role":"user","content":"x","tool_calls":[]}]`,
		`[` + user + `,` + call + `]`,
		`[` + user + `,` + result + `]`,
		`[` + user + `,` + call + `,` + user + `]`,
		`[` + user + `,` + call + `,` + result + `,` + call + `,` + result + `]`,
		`[` + user + `,` + strings.Replace(call, fixtureAlias, "execute", 1) + `,` + result + `]`,
		`[` + user + `,` + strings.Replace(call, `"arguments":{}`, `"arguments":{"x":1,"x":2}`, 1) + `,` + result + `]`,
		`[` + user + `,` + strings.Replace(call, `"arguments":{}`, `"arguments":{"x":"\u005bEMAIL_1]"}`, 1) + `,` + result + `]`,
	} {
		if _, _, err := DecodeImportedContext([]byte(raw)); err == nil {
			t.Fatalf("accepted invalid import: %s", raw)
		}
	}
}
