package chat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

// Stop the actual SSE writer after its initial snapshot and registration so
// the burst deterministically exceeds the live subscriber channel capacity.
type pausedSSEWriter struct {
	*streamRecorder
	ready           chan struct{}
	resume          chan struct{}
	once            sync.Once
	stopAt          int64
	deadlineExpired chan struct{}
	deadlineOnce    sync.Once
}

func (w *pausedSSEWriter) SetWriteDeadline(deadline time.Time) error {
	if w.deadlineExpired != nil && !deadline.After(time.Now()) {
		w.deadlineOnce.Do(func() { close(w.deadlineExpired) })
	}
	return nil
}

func (w *pausedSSEWriter) Write(body []byte) (int, error) {
	w.once.Do(func() { close(w.ready); <-w.resume })
	n, err := w.streamRecorder.Write(body)
	if w.stopAt > 0 {
		var event orchestrator.Event
		if line, ok := strings.CutPrefix(string(body), "data: "); ok && json.Unmarshal([]byte(line), &event) == nil && event.Seq == w.stopAt {
			w.cancel()
		}
	}
	if strings.Contains(string(body), `"type":"turn.completed"`) {
		w.cancel()
	}
	return n, err
}

func ssePositiveEvents(t *testing.T, body string) []orchestrator.Event {
	t.Helper()
	var events []orchestrator.Event
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event orchestrator.Event
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event); err != nil {
			t.Fatal(err)
		}
		if event.Seq > 0 {
			events = append(events, event)
		}
	}
	return events
}

func TestSSEBackpressureRetainsEntireBurstAndTerminal(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, manager)
	writer := &pausedSSEWriter{streamRecorder: newStreamRecorder(), ready: make(chan struct{}), resume: make(chan struct{})}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/atp/v3/chats/"+testChatID+"/events?after=0", nil).WithContext(writer.ctx)
	done := make(chan error, 1)
	go func() { done <- c.StreamVersion(writer, req, 0, protocol.Current) }()
	t.Cleanup(writer.cancel)
	select {
	case <-writer.ready:
	case <-time.After(time.Second):
		close(writer.resume)
		t.Fatal("SSE writer never registered")
	}
	const count = 1631
	burstDone := make(chan struct{})
	go func() {
		for range count {
			c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "synthetic chunk"}))
		}
		c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventTurnCompleted, nil, map[string]any{}))
		close(burstDone)
	}()
	select {
	case <-burstDone:
	case <-time.After(2 * time.Second):
		close(writer.resume)
		t.Fatal("producer blocked on slow SSE consumer")
	}
	close(writer.resume)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		writer.cancel()
		<-done
	}
	events := ssePositiveEvents(t, writer.Snapshot())
	if len(events) != count+1 {
		t.Fatalf("wire positive events %d, retained replay %d, want %d", len(events), len(c.Replay(0)), count+1)
	}
	for i, event := range events {
		if event.Seq != int64(i+1) {
			t.Fatalf("sequence at index %d = %d", i, event.Seq)
		}
	}
	if events[len(events)-1].Type != orchestrator.EventTurnCompleted {
		t.Fatal("terminal event missing")
	}
}

// Disconnect after a known delivered cursor, then replay the same retained
// chat. Neither the old channel's backlog nor reconnect duplicates a frame.
func TestSSEBackpressureReconnectAtDeliveredCursor(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, manager)
	writer := &pausedSSEWriter{streamRecorder: newStreamRecorder(), ready: make(chan struct{}), resume: make(chan struct{}), stopAt: 100}
	req := httptest.NewRequest(http.MethodGet, "/events?after=0", nil).WithContext(writer.ctx)
	done := make(chan error, 1)
	go func() { done <- c.StreamVersion(writer, req, 0, protocol.Current) }()
	t.Cleanup(writer.cancel)
	select {
	case <-writer.ready:
	case <-time.After(time.Second):
		close(writer.resume)
		t.Fatal("writer not ready")
	}
	for range 600 {
		c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "synthetic chunk"}))
	}
	c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventTurnCompleted, nil, map[string]any{}))
	close(writer.resume)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("first SSE did not close")
	}
	first := ssePositiveEvents(t, writer.Snapshot())
	if len(first) != 100 {
		t.Fatalf("first leg = %d", len(first))
	}
	replay := &pausedSSEWriter{streamRecorder: newStreamRecorder(), ready: make(chan struct{}), resume: make(chan struct{})}
	close(replay.resume)
	req = httptest.NewRequest(http.MethodGet, "/events?after=100", nil).WithContext(replay.ctx)
	done = make(chan error, 1)
	go func() { done <- c.StreamVersion(replay, req, 100, protocol.Current) }()
	t.Cleanup(replay.cancel)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("replay did not finish")
	}
	all := append(first, ssePositiveEvents(t, replay.Snapshot())...)
	if len(all) != 601 {
		t.Fatalf("reconnect delivered %d, want 601", len(all))
	}
	for i, event := range all {
		if event.Seq != int64(i+1) {
			t.Fatalf("sequence at index %d = %d", i, event.Seq)
		}
	}
	if all[len(all)-1].Type != orchestrator.EventTurnCompleted {
		t.Fatal("missing terminal")
	}
}

func TestSSEBackpressureRetentionExpiryStopsBeforeGap(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxBufferedEvents = 128
	manager, _ := newTestManager(t, newOKProvider(), cfg)
	c := getTestChat(t, manager)
	c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "first"}))
	writer := &pausedSSEWriter{streamRecorder: newStreamRecorder(), ready: make(chan struct{}), resume: make(chan struct{})}
	req := httptest.NewRequest(http.MethodGet, "/events?after=0", nil).WithContext(writer.ctx)
	done := make(chan error, 1)
	go func() { done <- c.StreamVersion(writer, req, 0, protocol.Current) }()
	t.Cleanup(writer.cancel)
	select {
	case <-writer.ready:
	case <-time.After(time.Second):
		close(writer.resume)
		t.Fatal("writer not ready")
	}
	for range 300 {
		c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "synthetic chunk"}))
	}
	close(writer.resume)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("expired stream did not close")
	}
	events := ssePositiveEvents(t, writer.Snapshot())
	if len(events) != 1 || events[0].Seq != 1 {
		t.Fatalf("emitted events after actual retention gap: %d", len(events))
	}
	retained := c.Replay(0)
	if len(retained) != 128 || retained[0].Seq != 174 {
		t.Fatalf("fixture retained window %d", len(retained))
	}
}

func TestSSEBackpressureRevokedDuringBurstDoesNotReleasePrivateTail(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, manager)
	writer := &pausedSSEWriter{streamRecorder: newStreamRecorder(), ready: make(chan struct{}), resume: make(chan struct{})}
	writer.deadlineExpired = make(chan struct{})
	checked := make(chan struct{})
	ctx := WithTargetReauthorization(writer.ctx, func(context.Context) error { close(checked); return errors.New("revoked target") })
	req := httptest.NewRequest(http.MethodGet, "/events?after=0", nil).WithContext(ctx)
	done := make(chan error, 1)
	go func() { done <- c.streamVersion(writer, req, 0, protocol.Current, 10*time.Millisecond) }()
	t.Cleanup(writer.cancel)
	select {
	case <-writer.ready:
	case <-time.After(time.Second):
		close(writer.resume)
		t.Fatal("writer not ready")
	}
	for range 300 {
		c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "synthetic chunk"}))
	}
	select {
	case <-checked:
	case <-time.After(time.Second):
		close(writer.resume)
		t.Fatal("reauthorization never ran")
	}
	// The reauthorizer cancels the stream immediately upon rejection; let the
	// blocked readiness frame finish only after that cancellation has propagated.
	select {
	case <-writer.deadlineExpired:
	case <-time.After(time.Second):
		close(writer.resume)
		t.Fatal("reauthorization did not cancel stream and expire deadline")
	}
	close(writer.resume)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("revoked SSE did not close")
	}
	if events := ssePositiveEvents(t, writer.Snapshot()); len(events) != 0 {
		t.Fatalf("revoked consumer received %d buffered events", len(events))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.subscribers) != 0 {
		t.Fatal("revoked subscriber retained")
	}
}
