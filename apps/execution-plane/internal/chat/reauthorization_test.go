package chat

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

func TestReauthorizeTargetWithoutCallback(t *testing.T) {
	if err := reauthorizeTarget(context.Background()); err != nil {
		t.Fatalf("reauthorizeTarget() error = %v", err)
	}
}

func TestFlushStreamFallbackAndError(t *testing.T) {
	flusher := &recordingStreamFlusher{}
	if err := flushStream(http.NewResponseController(unsupportedStreamResponse{}), flusher); err != nil {
		t.Fatalf("flushStream() fallback error = %v", err)
	}
	if !flusher.flushed {
		t.Fatal("fallback flusher was not called")
	}

	flushErr := errors.New("flush failed")
	flusher.flushed = false
	if err := flushStream(http.NewResponseController(errorStreamResponse{err: flushErr}), flusher); !errors.Is(err, flushErr) {
		t.Fatalf("flushStream() error = %v, want %v", err, flushErr)
	}
	if flusher.flushed {
		t.Fatal("fallback flusher ran after a flush error")
	}
}

func TestSSEReauthorizationStopsOnlyInvalidSubscriber(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	defer manager.Close()
	conversation := getTestChat(t, manager)

	invalidChecked := make(chan struct{})
	invalidRequestContext, cancelInvalid := context.WithCancel(context.Background())
	invalidContext := WithTargetReauthorization(invalidRequestContext, func(context.Context) error {
		close(invalidChecked)
		return errors.New("resource unavailable")
	})
	invalidRequest := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil).WithContext(invalidContext)
	invalidResult := make(chan struct{})
	defer func() {
		cancelInvalid()
		select {
		case <-invalidResult:
		case <-time.After(time.Second):
			t.Error("invalid stream did not stop during cleanup")
		}
	}()
	go func() {
		_ = conversation.streamVersion(httptest.NewRecorder(), invalidRequest, 0, protocol.Current, 20*time.Millisecond)
		close(invalidResult)
	}()

	validContext, cancelValid := context.WithCancel(context.Background())
	validContext = WithTargetReauthorization(validContext, func(context.Context) error { return nil })
	validRequest := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil).WithContext(validContext)
	validResult := make(chan struct{})
	defer func() {
		cancelValid()
		select {
		case <-validResult:
		case <-time.After(time.Second):
			t.Error("valid stream did not stop during cleanup")
		}
	}()
	go func() {
		_ = conversation.streamVersion(httptest.NewRecorder(), validRequest, 0, protocol.Current, 20*time.Millisecond)
		close(validResult)
	}()

	started := time.Now()
	select {
	case <-invalidChecked:
	case <-time.After(6 * time.Second):
		t.Fatal("invalid subscriber was not reauthorized within the stream interval")
	}
	select {
	case <-invalidResult:
	case <-time.After(time.Second):
		t.Fatal("invalid subscriber stayed open after reauthorization failed")
	}
	if time.Since(started) > 6*time.Second {
		t.Fatal("invalid subscriber exceeded the five-second reauthorization bound")
	}
	select {
	case <-validResult:
		t.Fatal("valid subscriber closed with another subscriber")
	case <-time.After(25 * time.Millisecond):
	}
	cancelValid()
	select {
	case <-validResult:
	case <-time.After(time.Second):
		t.Fatal("valid subscriber did not close after its client disconnected")
	}
}

type unsupportedStreamResponse struct{}

func (unsupportedStreamResponse) Header() http.Header       { return make(http.Header) }
func (unsupportedStreamResponse) Write([]byte) (int, error) { return 0, nil }
func (unsupportedStreamResponse) WriteHeader(int)           {}

type recordingStreamFlusher struct {
	flushed bool
}

func (f *recordingStreamFlusher) Flush() {
	f.flushed = true
}

type observedChatStreamResponse struct {
	*httptest.ResponseRecorder
	writes  chan []byte
	flushed chan struct{}
}

func (w *observedChatStreamResponse) Write(body []byte) (int, error) {
	written, err := w.ResponseRecorder.Write(body)
	if err == nil {
		select {
		case w.writes <- append([]byte(nil), body...):
		default:
		}
	}
	return written, err
}

func (w *observedChatStreamResponse) Flush() {
	w.ResponseRecorder.Flush()
	select {
	case w.flushed <- struct{}{}:
	default:
	}
}

type errorStreamResponse struct {
	err error
}

func (errorStreamResponse) Header() http.Header       { return make(http.Header) }
func (errorStreamResponse) Write([]byte) (int, error) { return 0, nil }
func (errorStreamResponse) WriteHeader(int)           {}

func (w errorStreamResponse) FlushError() error {
	return w.err
}

type deadlineStreamWriter struct {
	header          http.Header
	mu              sync.Mutex
	deadline        time.Time
	deadlineChanged chan struct{}
	writeStarted    chan struct{}
}

func newDeadlineStreamWriter() *deadlineStreamWriter {
	return &deadlineStreamWriter{
		header:          make(http.Header),
		deadlineChanged: make(chan struct{}),
		writeStarted:    make(chan struct{}, 1),
	}
}

func (w *deadlineStreamWriter) Header() http.Header {
	return w.header
}

func (*deadlineStreamWriter) WriteHeader(int) {}

func (w *deadlineStreamWriter) SetWriteDeadline(deadline time.Time) error {
	w.mu.Lock()
	w.deadline = deadline
	close(w.deadlineChanged)
	w.deadlineChanged = make(chan struct{})
	w.mu.Unlock()
	return nil
}

func (w *deadlineStreamWriter) Write([]byte) (int, error) {
	select {
	case w.writeStarted <- struct{}{}:
	default:
	}
	for {
		w.mu.Lock()
		deadline := w.deadline
		changed := w.deadlineChanged
		w.mu.Unlock()
		if deadline.IsZero() {
			<-changed
			continue
		}
		if !time.Now().Before(deadline) {
			return 0, context.DeadlineExceeded
		}
		timer := time.NewTimer(time.Until(deadline))
		select {
		case <-changed:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
			return 0, context.DeadlineExceeded
		}
	}
}

func (*deadlineStreamWriter) Flush() {}

func TestSSELiveEventDelivery(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	defer manager.Close()
	conversation := getTestChat(t, manager)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil).WithContext(ctx)
	response := &observedChatStreamResponse{ResponseRecorder: httptest.NewRecorder(), writes: make(chan []byte, 1), flushed: make(chan struct{}, 1)}
	finished := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		finished <- conversation.StreamVersion(response, request, 0, protocol.Current)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("live stream did not stop during cleanup")
		}
	}()
	select {
	case <-response.flushed:
	case <-time.After(time.Second):
		t.Fatal("stream headers were not flushed")
	}
	select {
	case frame := <-response.writes:
		if !strings.Contains(string(frame), `"type":"ping"`) || !strings.Contains(string(frame), `"seq":0`) || !strings.Contains(string(frame), `"turn_id":null`) {
			t.Fatalf("readiness frame = %q", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("live stream waited for its periodic heartbeat")
	}
	if len(conversation.Replay(0)) != 0 {
		t.Fatal("readiness ping entered replay")
	}
	conversation.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "live"}))
	select {
	case frame := <-response.writes:
		if !strings.Contains(string(frame), `"delta":"live"`) {
			t.Fatalf("live frame = %q", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber did not receive the live event")
	}
	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("StreamVersion() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("live stream did not stop after request cancellation")
	}
}

type readinessWriteFailure struct {
	*httptest.ResponseRecorder
}

func (readinessWriteFailure) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestSSEReadinessPingWriteFailureClosesSubscriber(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	defer manager.Close()
	conversation := getTestChat(t, manager)
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := readinessWriteFailure{httptest.NewRecorder()}
	if err := conversation.StreamVersion(response, request, 0, protocol.Current); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("StreamVersion() error = %v, want closed pipe", err)
	}
	conversation.mu.Lock()
	defer conversation.mu.Unlock()
	if len(conversation.subscribers) != 0 {
		t.Fatal("failed readiness ping left a subscriber registered")
	}
}

func TestSSEStreamsThroughResponseController(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	defer manager.Close()
	conversation := getTestChat(t, manager)
	conversation.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "controller"}))
	handlerDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		if err := conversation.StreamVersion(w, r, 0, protocol.Current); err != nil {
			t.Errorf("StreamVersion() error = %v", err)
		}
	}))
	defer server.Close()
	requestContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(requestContext, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Errorf("close response body: %v", err)
		}
	}()
	reader := bufio.NewReader(response.Body)
	line, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(line, "controller") {
		t.Fatalf("SSE event line = %q, %v", line, err)
	}
	if separator, err := reader.ReadString('\n'); err != nil || separator != "\n" {
		t.Fatalf("SSE replay separator = %q, %v", separator, err)
	}
	line, err = reader.ReadString('\n')
	if err != nil || !strings.Contains(line, `"type":"ping"`) || !strings.Contains(line, `"seq":0`) {
		t.Fatalf("SSE readiness after replay = %q, %v", line, err)
	}
	cancel()
	select {
	case <-handlerDone:
	case <-time.After(time.Second):
		t.Fatal("stream handler did not stop after request cancellation")
	}
	conversation.mu.Lock()
	subscriberCount := len(conversation.subscribers)
	conversation.mu.Unlock()
	if subscriberCount != 0 {
		t.Fatalf("subscriber count after cancellation = %d, want 0", subscriberCount)
	}
}

func TestSSEBackpressureTimesOutReplayWrite(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	defer manager.Close()
	conversation := getTestChat(t, manager)
	conversation.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "replay"}))
	writer := newDeadlineStreamWriter()
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil).WithContext(ctx)
	finished := make(chan error, 1)
	done := make(chan struct{})
	started := time.Now()
	go func() {
		defer close(done)
		finished <- conversation.streamVersion(writer, request, 0, protocol.Current, time.Hour)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("backpressured stream did not stop during cleanup")
		}
	}()
	select {
	case <-writer.writeStarted:
	case <-time.After(time.Second):
		t.Fatal("replay write did not block")
	}
	select {
	case err := <-finished:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stream error = %v, want write deadline", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("backpressured replay exceeded the write deadline")
	}
	if time.Since(started) > 2*time.Second {
		t.Fatalf("backpressured replay took %s, want at most two seconds", time.Since(started))
	}
	conversation.mu.Lock()
	subscriberCount := len(conversation.subscribers)
	conversation.mu.Unlock()
	if subscriberCount != 0 {
		t.Fatalf("subscriber count after backpressure timeout = %d, want 0", subscriberCount)
	}
}

func TestSSERevocationInterruptsBlockedReplayWrite(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	defer manager.Close()
	conversation := getTestChat(t, manager)
	conversation.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "replay"}))
	writer := newDeadlineStreamWriter()
	reauthorized := make(chan struct{}, 1)
	requestContext, cancel := context.WithCancel(context.Background())
	ctx := WithTargetReauthorization(requestContext, func(context.Context) error {
		reauthorized <- struct{}{}
		return errors.New("target revoked")
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil).WithContext(ctx)
	finished := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		finished <- conversation.streamVersion(writer, request, 0, protocol.Current, 20*time.Millisecond)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("revoked replay stream did not stop during cleanup")
		}
	}()
	select {
	case <-writer.writeStarted:
	case <-time.After(time.Second):
		t.Fatal("replay write did not block")
	}
	select {
	case <-reauthorized:
	case <-time.After(time.Second):
		t.Fatal("blocked replay was not reauthorized")
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("stream returned %v after target revocation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("revocation did not interrupt the blocked replay write")
	}
	conversation.mu.Lock()
	subscriberCount := len(conversation.subscribers)
	conversation.mu.Unlock()
	if subscriberCount != 0 {
		t.Fatalf("subscriber count after revocation = %d, want 0", subscriberCount)
	}
}

func TestSSEClientCancellationInterruptsBlockedReplayWrite(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	defer manager.Close()
	conversation := getTestChat(t, manager)
	conversation.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "replay"}))
	writer := newDeadlineStreamWriter()
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil).WithContext(ctx)
	finished := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		finished <- conversation.streamVersion(writer, request, 0, protocol.Current, time.Second)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("cancelled replay stream did not stop during cleanup")
		}
	}()
	select {
	case <-writer.writeStarted:
	case <-time.After(time.Second):
		t.Fatal("replay write did not block")
	}
	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("stream returned %v after client cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("client cancellation did not interrupt the replay write")
	}
	conversation.mu.Lock()
	subscriberCount := len(conversation.subscribers)
	conversation.mu.Unlock()
	if subscriberCount != 0 {
		t.Fatalf("subscriber count after cancellation = %d, want 0", subscriberCount)
	}
}

func TestSSEWriteFailureRemovesSubscriber(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	defer manager.Close()
	conversation := getTestChat(t, manager)
	conversation.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "replay"}))
	writeErr := errors.New("client disconnected")
	writer := &failingStreamWriter{ResponseRecorder: httptest.NewRecorder(), err: writeErr}
	err := conversation.StreamVersion(writer, httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_1/events", nil), 0, protocol.Current)
	if !errors.Is(err, writeErr) {
		t.Fatalf("StreamVersion() error = %v, want %v", err, writeErr)
	}
	conversation.mu.Lock()
	subscriberCount := len(conversation.subscribers)
	conversation.mu.Unlock()
	if subscriberCount != 0 {
		t.Fatalf("subscriber count after write failure = %d, want 0", subscriberCount)
	}
}

type failingStreamWriter struct {
	*httptest.ResponseRecorder
	err error
}

func (w *failingStreamWriter) Write([]byte) (int, error) {
	return 0, w.err
}
