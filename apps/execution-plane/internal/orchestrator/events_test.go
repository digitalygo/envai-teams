package orchestrator

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNewEvent(t *testing.T) {
	t.Parallel()
	agent := &AgentRef{InstanceID: "ag_1", Name: "researcher", Role: "leaf", ParentID: "ag_0"}
	payload := map[string]any{"delta": "ciao"}
	before := time.Now().UTC()
	e := NewEvent(EventAgentTextDelta, agent, payload)
	after := time.Now().UTC()

	if !strings.HasPrefix(e.ID, "evt_") || len(e.ID) <= len("evt_") {
		t.Errorf("NewEvent ID = %q, want evt_ prefixed id", e.ID)
	}
	if e.Type != EventAgentTextDelta {
		t.Errorf("Type = %q, want %q", e.Type, EventAgentTextDelta)
	}
	if e.V != 2 {
		t.Errorf("V = %d, want 2", e.V)
	}
	if e.Timestamp.IsZero() || e.Timestamp.Before(before) || e.Timestamp.After(after) {
		t.Errorf("Timestamp = %v, want within [%v, %v]", e.Timestamp, before, after)
	}
	if e.Seq != 0 || e.ChatID != "" || e.TurnID != nil {
		t.Errorf("Seq/ChatID/TurnID = %d/%q/%v, want zero values (filled by the chat layer)", e.Seq, e.ChatID, e.TurnID)
	}
	if e.Agent != agent {
		t.Errorf("Agent = %+v, want %+v", e.Agent, agent)
	}
	if e.Payload["delta"] != "ciao" {
		t.Errorf("Payload = %v, want delta=ciao", e.Payload)
	}
}

// TestAgentRefMarshalJSON verifies the ATP envelope agent field: parent_id is
// JSON null for the root orchestrator (empty ParentID) and the id string for
// children.
func TestAgentRefMarshalJSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		ref  *AgentRef
		want string
	}{
		{"root", &AgentRef{InstanceID: "ag_1", Name: "orchestrator", Role: "orchestrator"},
			`{"instance_id":"ag_1","name":"orchestrator","role":"orchestrator","parent_id":null}`},
		{"child", &AgentRef{InstanceID: "ag_2", Name: "researcher", Role: "leaf", ParentID: "ag_1"},
			`{"instance_id":"ag_2","name":"researcher","role":"leaf","parent_id":"ag_1"}`},
		{"nil", nil, `null`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := json.Marshal(tt.ref)
			if err != nil {
				t.Fatalf("MarshalJSON error = %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("MarshalJSON(%v) = %s, want %s", tt.ref, got, tt.want)
			}
		})
	}
}

func TestEventBufferEmitAndDeepCopy(t *testing.T) {
	t.Parallel()
	buf := &EventBuffer{}
	agent := &AgentRef{InstanceID: "ag_1", Name: "n", Role: "r"}
	payload := map[string]any{
		"delta":  "ciao",
		"nested": map[string]any{"k": "v"},
		"list":   []any{"a", "b"},
	}
	err := buf.Emit(context.Background(), Event{ID: "evt_1", Type: EventAgentTextDelta, Agent: agent, Payload: payload})
	if err != nil {
		t.Fatalf("Emit returned error: %v", err)
	}

	got := buf.Events()
	if len(got) != 1 {
		t.Fatalf("Events() len = %d, want 1", len(got))
	}

	// Mutate everything reachable from the returned copy.
	got[0].ID = "evt_mut"
	got[0].Agent.Name = "mutato"
	got[0].Payload["delta"] = "mutato"
	got[0].Payload["nested"].(map[string]any)["k"] = "mutato"
	got[0].Payload["list"].([]any)[0] = "mutato"

	again := buf.Events()
	if len(again) != 1 {
		t.Fatalf("Events() len after mutation = %d, want 1", len(again))
	}
	if again[0].ID != "evt_1" {
		t.Errorf("ID aliased: got %q, want evt_1", again[0].ID)
	}
	if again[0].Agent.Name != "n" {
		t.Errorf("Agent aliased: got %q, want n", again[0].Agent.Name)
	}
	if again[0].Payload["delta"] != "ciao" {
		t.Errorf("Payload aliased: delta = %v, want ciao", again[0].Payload["delta"])
	}
	if again[0].Payload["nested"].(map[string]any)["k"] != "v" {
		t.Errorf("nested payload aliased: k = %v, want v", again[0].Payload["nested"].(map[string]any)["k"])
	}
	if again[0].Payload["list"].([]any)[0] != "a" {
		t.Errorf("list payload aliased: [0] = %v, want a", again[0].Payload["list"].([]any)[0])
	}
}

func TestEventBufferNilPayload(t *testing.T) {
	t.Parallel()
	buf := &EventBuffer{}
	if err := buf.Emit(context.Background(), Event{ID: "evt_1", Type: "t"}); err != nil {
		t.Fatalf("Emit returned error: %v", err)
	}
	got := buf.Events()
	if len(got) != 1 || got[0].Payload != nil {
		t.Fatalf("Events() = %+v, want one event with nil payload", got)
	}
}

func TestEventSinkFunc(t *testing.T) {
	t.Parallel()
	var got Event
	called := false
	sink := EventSinkFunc(func(_ context.Context, e Event) error {
		called = true
		got = e
		return nil
	})
	e := Event{ID: "evt_1", Type: EventAgentTextDelta}
	if err := sink.Emit(context.Background(), e); err != nil {
		t.Fatalf("Emit returned error: %v", err)
	}
	if !called {
		t.Error("EventSinkFunc was not called")
	}
	if got.ID != "evt_1" || got.Type != EventAgentTextDelta {
		t.Errorf("EventSinkFunc received %+v, want evt_1/agent.text.delta", got)
	}
}

func TestEventBufferConcurrent(t *testing.T) {
	buf := &EventBuffer{}
	const n = 100
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := buf.Emit(context.Background(), Event{ID: NewEventID(), Type: EventAgentTextDelta}); err != nil {
				t.Errorf("Emit returned error: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := len(buf.Events()); got != n {
		t.Errorf("buffer has %d events, want %d", got, n)
	}
}
