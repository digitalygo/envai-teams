package chat

import (
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestProjectionPreservesCanonicalEvents(t *testing.T) {
	for _, kind := range []string{"task.started", "task.event", "task.completed", "task.failed", "task.cancelled", "chat.delivery.queued", "chat.delivery.delivered", "agent.done", "agent.text.delta"} {
		original := orchestrator.Event{Type: kind, Seq: 42, Payload: map[string]any{"requested_model": "selected", "model": "actual", "summary": "result"}}
		projected := projectEvent(original, false)
		if (projected.Type != "chat.extension") != (kind == "agent.done" || kind == "agent.text.delta") {
			t.Fatalf("visibility %s", kind)
		}
		if projected.Seq != 42 {
			t.Fatal("sequence changed")
		}
		if kind == "agent.done" {
			if len(projected.Payload) != 1 || projected.Payload["summary"] != "result" {
				t.Fatal(projected.Payload)
			}
		}
		if len(original.Payload) != 3 {
			t.Fatal("canonical event mutated")
		}
		extended := projectEvent(original, true)
		if !reflect.DeepEqual(extended, original) {
			t.Fatal("extension lost canonical data")
		}
	}
}

func TestStreamProjectsReplayAndLiveWithoutMutatingLog(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), Config{MaxBufferedEvents: 100, HeartbeatInterval: time.Hour})
	c := getTestChat(t, manager)
	publish := func() {
		c.appendTestEvent(orchestrator.Event{V: 3, Type: "task.completed", Payload: map[string]any{"task_id": "task1"}})
		c.appendTestEvent(orchestrator.Event{V: 3, Type: "agent.done", Payload: map[string]any{"status": "completed", "requested_model": "selected", "model": "actual"}})
	}
	publish()
	for _, enabled := range []bool{false, true} {
		recorder := newStreamRecorder()
		request := httptest.NewRequest("GET", "/", nil).WithContext(recorder.ctx)
		if enabled {
			request.Header.Set("X-Envai-Extensions", "native-tasks-v1")
		}
		done := make(chan struct{})
		go func() { c.Stream(recorder, request, 0); close(done) }()
		waitNative(t, func() bool { return strings.Contains(recorder.Snapshot(), `"seq":2`) })
		publish()
		last := c.Replay(0)
		end := last[len(last)-1].Seq
		waitNative(t, func() bool { return strings.Contains(recorder.Snapshot(), fmt.Sprintf(`"seq":%d`, end)) })
		recorder.cancel()
		<-done
		var replayed int64
		var pings int
		for _, event := range nativeStreamEvents(recorder) {
			if event.Type == orchestrator.EventPing {
				if event.Seq != 0 || event.TurnID != nil || event.Agent != nil {
					t.Fatalf("invalid wire ping: %+v", event)
				}
				pings++
				continue
			}
			replayed++
			if event.Seq != replayed {
				t.Fatal("legacy sequence continuity lost", event.Seq)
			}
		}
		if pings != 1 || replayed != end {
			t.Fatalf("got %d wire pings and %d ordered events, want 1 and %d", pings, replayed, end)
		}
		if strings.Contains(recorder.Snapshot(), `"type":"task.completed"`) != enabled || strings.Contains(recorder.Snapshot(), `"requested_model"`) != enabled {
			t.Fatal(recorder.Snapshot())
		}
	}
	for _, event := range c.Replay(0) {
		if event.Type == "agent.done" && event.Payload["model"] != "actual" {
			t.Fatal("log was mutated")
		}
	}
}
