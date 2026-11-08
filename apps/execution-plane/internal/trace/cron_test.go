package trace

import (
	"reflect"
	"testing"
)

func TestCronWakeupTraceKeepsOnlyMetadata(t *testing.T) {
	payload := map[string]any{
		"cron_id":       "cron_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"occurrence_id": "occ_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"scheduled_at":  "2030-01-01T00:00:00Z",
		"delivered_at":  "2030-01-01T00:00:01Z",
		"target_mode":   "same_chat",
		"dispatch_mode": "turn_injected",
		"prompt":        "private scheduled prompt",
		"args":          map[string]any{"prompt": "nested private prompt"},
	}
	got := Sanitize(payload)
	want := map[string]any{
		"cron_id":       payload["cron_id"],
		"occurrence_id": payload["occurrence_id"],
		"scheduled_at":  payload["scheduled_at"],
		"delivered_at":  payload["delivered_at"],
		"target_mode":   payload["target_mode"],
		"dispatch_mode": payload["dispatch_mode"],
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Sanitize() = %v, want %v", got, want)
	}
	started := Sanitize(map[string]any{"source": "cron", "input": "private prompt", "turn_id": "cmpl_01J5ABCDEFGHJKMNPQRSTVWXYZ"})
	if !reflect.DeepEqual(started, map[string]any{"source": "cron"}) {
		t.Fatalf("turn.started trace = %v, want source metadata only", started)
	}
}
