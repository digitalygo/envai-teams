package protocol

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestBundledLegacySchemaExactlyMatchesImmutableContract(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../packages/contracts/events-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var original, bundled any
	if err = json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal([]byte(legacySchemaJSON), &bundled); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(original, bundled) {
		t.Fatal("bundled legacy schema differs")
	}
}
func TestLegacyEventRejectsMalformedWholeEnvelope(t *testing.T) {
	valid := map[string]any{"v": 2, "id": "evt_01J5ABCDEFGHJKMNPQRSTVWXYZ", "seq": 0, "ts": "2026-10-13T00:00:00Z", "chat_id": "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ", "turn_id": nil, "agent": nil, "type": "ping", "data": map[string]any{}}
	if !LegacyEvent(valid) {
		t.Fatal("valid legacy ping rejected")
	}
	valid["id"] = "invalid"
	if LegacyEvent(valid) {
		t.Fatal("invalid event id accepted")
	}
	if LegacyEvent(make(chan int)) {
		t.Fatal("unserializable event accepted")
	}
}
