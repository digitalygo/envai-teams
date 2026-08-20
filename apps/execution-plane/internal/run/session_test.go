package run

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
)

func TestInputStreamsTurnEvents(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	sess := openTestRun(t, mgr)

	if err := sess.Input(context.Background(), "Ciao"); err != nil {
		t.Fatalf("Input() error = %v", err)
	}
	done := waitForEventType(t, sess, orchestrator.EventRunTurnCompleted)

	evs := sess.Replay(0)
	if len(evs) < 6 {
		t.Fatalf("Replay(0) length = %d, want >= 6 (started + turn events)", len(evs))
	}
	for i := 1; i < len(evs); i++ {
		if evs[i].Seq <= evs[i-1].Seq {
			t.Fatalf("seq not monotonic: %d after %d", evs[i].Seq, evs[i-1].Seq)
		}
	}

	types := make([]string, len(evs))
	for i, e := range evs {
		types[i] = e.Type
	}
	wantOrder := []string{
		orchestrator.EventRunStarted,
		orchestrator.EventRunTurnStarted,
		orchestrator.EventAgentStarted,
		orchestrator.EventAgentTextDone,
		orchestrator.EventRunTurnCompleted,
	}
	for _, want := range wantOrder {
		idx := indexOf(types, want)
		if idx < 0 {
			t.Fatalf("event %q missing from stream %v", want, types)
		}
	}
	idxTurnStarted := indexOf(types, orchestrator.EventRunTurnStarted)
	idxAgentStarted := indexOf(types, orchestrator.EventAgentStarted)
	idxTextDone := indexOf(types, orchestrator.EventAgentTextDone)
	idxTurnCompleted := indexOf(types, orchestrator.EventRunTurnCompleted)
	if !(idxTurnStarted < idxAgentStarted && idxAgentStarted < idxTextDone && idxTextDone < idxTurnCompleted) {
		t.Errorf("event order wrong: %v", types)
	}

	if done.Type != orchestrator.EventRunTurnCompleted {
		t.Fatalf("terminal event = %q, want run.turn.completed", done.Type)
	}
	waitState(t, sess, stateIdle)

	// Replay after: only events with seq > after.
	replayed := sess.Replay(2)
	if len(replayed) != len(evs)-2 {
		t.Errorf("Replay(2) length = %d, want %d", len(replayed), len(evs)-2)
	}
	for _, e := range replayed {
		if e.Seq <= 2 {
			t.Errorf("Replay(2) returned event with seq %d", e.Seq)
		}
	}
}

func indexOf(types []string, want string) int {
	for i, s := range types {
		if s == want {
			return i
		}
	}
	return -1
}

func TestInputRejectsBlankMessage(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	sess := openTestRun(t, mgr)

	if err := sess.Input(context.Background(), "   "); !errors.Is(err, ErrInvalidMessage) {
		t.Errorf("Input(blank) error = %v, want ErrInvalidMessage", err)
	}
}

func TestInputRejectsConcurrentTurn(t *testing.T) {
	t.Parallel()

	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	sess := openTestRun(t, mgr)
	t.Cleanup(func() { _ = sess.Close() })

	if err := sess.Input(context.Background(), "Vai"); err != nil {
		t.Fatalf("first Input() error = %v", err)
	}
	waitForCall(t, provider, 1)

	if err := sess.Input(context.Background(), "Di nuovo"); !errors.Is(err, ErrTurnInProgress) {
		t.Errorf("second Input() error = %v, want ErrTurnInProgress", err)
	}
}

func TestCancelNoTurnInProgress(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	sess := openTestRun(t, mgr)

	if err := sess.Cancel(); !errors.Is(err, ErrNoTurnInProgress) {
		t.Errorf("Cancel() without turn error = %v, want ErrNoTurnInProgress", err)
	}
}

func TestCancelEmitsTurnCancelled(t *testing.T) {
	t.Parallel()

	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	sess := openTestRun(t, mgr)
	t.Cleanup(func() { _ = sess.Close() })

	if err := sess.Input(context.Background(), "Vai"); err != nil {
		t.Fatalf("Input() error = %v", err)
	}
	waitForCall(t, provider, 1)

	if err := sess.Cancel(); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}
	ev := waitForEventType(t, sess, orchestrator.EventRunTurnCancelled)
	if ev.Payload["reason"] != "user_cancelled" {
		t.Errorf("run.turn.cancelled reason = %v, want user_cancelled", ev.Payload["reason"])
	}
	if ev.Agent != nil {
		t.Errorf("run.turn.cancelled agent = %+v, want nil", ev.Agent)
	}

	if _, ok := mgr.Get(sess.RunID()); !ok {
		t.Errorf("session deleted after Cancel, want still live")
	}
	waitState(t, sess, stateIdle)

	// A cancelled session accepts a new turn; release the provider first.
	close(provider.release)
	if err := sess.Input(context.Background(), "Di nuovo"); err != nil {
		t.Errorf("Input() after cancel error = %v, want nil", err)
	}
	waitForEventType(t, sess, orchestrator.EventRunTurnCompleted)
}

func TestCloseEmitsRunClosedAndDeregisters(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	sess := openTestRun(t, mgr)

	if err := sess.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	evs := sess.Replay(0)
	last := evs[len(evs)-1]
	if last.Type != orchestrator.EventRunClosed {
		t.Errorf("last event = %q, want run.closed", last.Type)
	}
	if len(last.Payload) != 0 {
		t.Errorf("run.closed payload = %+v, want empty", last.Payload)
	}

	if got := sess.State(); got != stateClosed {
		t.Errorf("State() = %q, want closed", got)
	}
	if _, ok := mgr.Get(sess.RunID()); ok {
		t.Errorf("Get() after Close ok = true, want false")
	}
	// Close is idempotent.
	if err := sess.Close(); err != nil {
		t.Errorf("second Close() error = %v, want nil", err)
	}
}

func TestTTLExpiryEmitsRunExpired(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), Config{TTL: 20 * time.Millisecond, HeartbeatInterval: time.Hour})
	sess := openTestRun(t, mgr)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := mgr.Get(sess.RunID()); !ok {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if _, ok := mgr.Get(sess.RunID()); ok {
		t.Fatalf("session still registered after TTL expiry")
	}

	evs := sess.Replay(0)
	last := evs[len(evs)-1]
	if last.Type != orchestrator.EventRunExpired {
		t.Errorf("last event = %q, want run.expired", last.Type)
	}
	if got := sess.State(); got != stateExpired {
		t.Errorf("State() = %q, want expired", got)
	}
	if err := sess.Input(context.Background(), "Troppo tardi"); !errors.Is(err, ErrRunNotFound) {
		t.Errorf("Input() on expired session error = %v, want ErrRunNotFound", err)
	}
}

func TestSteerEmitsRunSteered(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	sess := openTestRun(t, mgr)

	if err := sess.Steer("Fai prima", "researcher"); err != nil {
		t.Fatalf("Steer() error = %v", err)
	}
	ev := waitForEventType(t, sess, orchestrator.EventRunSteered)
	if ev.Payload["text"] != "Fai prima" || ev.Payload["target_agent_id"] != "researcher" {
		t.Errorf("run.steered payload = %+v, want text + target_agent_id", ev.Payload)
	}

	if err := sess.Steer("Solo testo", ""); err != nil {
		t.Fatalf("Steer() error = %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var lastSteer orchestrator.Event
	for time.Now().Before(deadline) {
		evs := sess.Replay(0)
		found := false
		for _, e := range evs {
			if e.Type == orchestrator.EventRunSteered {
				lastSteer = e
				found = true
			}
		}
		if found && len(evs) >= 3 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if _, ok := lastSteer.Payload["target_agent_id"]; ok {
		t.Errorf("run.steered without target carries target_agent_id: %+v", lastSteer.Payload)
	}
}

func TestSubscribeReceivesLiveEvents(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	sess := openTestRun(t, mgr)

	ch, cancel := sess.Subscribe()
	defer cancel()

	if err := sess.Input(context.Background(), "Ciao"); err != nil {
		t.Fatalf("Input() error = %v", err)
	}

	var seen []orchestrator.Event
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatal("subscriber channel closed unexpectedly")
			}
			seen = append(seen, e)
			if e.Type == orchestrator.EventRunTurnCompleted {
				goto done
			}
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("run.turn.completed never arrived on the subscriber channel")
done:
	if len(seen) < 4 {
		t.Errorf("subscriber received %d events, want >= 4", len(seen))
	}
	if !strings.HasPrefix(seen[0].ID, "evt_") {
		t.Errorf("subscriber event id = %q, want evt_ prefix", seen[0].ID)
	}
	if seen[0].RunID != sess.RunID() {
		t.Errorf("subscriber event run_id = %q, want %q", seen[0].RunID, sess.RunID())
	}

	// The cancel func deregisters and closes the channel.
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Error("subscriber channel still open after cancel")
		}
	case <-time.After(time.Second):
		t.Error("subscriber channel not closed by cancel")
	}
}

func TestStreamReplaysAndStreams(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), Config{TTL: time.Minute, HeartbeatInterval: 10 * time.Millisecond})
	sess := openTestRun(t, mgr)
	if err := sess.Input(context.Background(), "Ciao"); err != nil {
		t.Fatalf("Input() error = %v", err)
	}
	waitForEventType(t, sess, orchestrator.EventRunTurnCompleted)

	rec := newStreamRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runs/"+sess.RunID()+"/events?after=0", nil)
	req = req.WithContext(rec.ctx)

	doneCh := make(chan struct{})
	go func() {
		sess.Stream(rec, req, 0)
		close(doneCh)
	}()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(rec.Snapshot(), `"type":"ping"`) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	rec.cancel()
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("Stream did not return after request cancellation")
	}

	body := rec.Snapshot()
	if !strings.Contains(body, `"type":"run.started"`) {
		t.Error("Stream replay missing run.started")
	}
	if !strings.Contains(body, `"type":"run.turn.completed"`) {
		t.Error("Stream replay missing run.turn.completed")
	}
	if !strings.Contains(body, `"type":"ping"`) {
		t.Error("Stream missing ping heartbeat")
	}
}

// waitState polls State until it equals want.
func waitState(t *testing.T, s *Session, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s.State() == want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("State() stayed %q, want %q", s.State(), want)
}

// streamRecorder is a thread-safe httptest.ResponseRecorder with http.Flusher
// and a cancellable request context, for driving Session.Stream in tests.
type streamRecorder struct {
	mu     sync.Mutex
	body   *bytes.Buffer
	header http.Header
	status int
	ctx    context.Context
	cancel context.CancelFunc
}

func newStreamRecorder() *streamRecorder {
	ctx, cancel := context.WithCancel(context.Background())
	return &streamRecorder{
		body:   &bytes.Buffer{},
		header: make(http.Header),
		ctx:    ctx,
		cancel: cancel,
	}
}

func (r *streamRecorder) Header() http.Header { return r.header }

func (r *streamRecorder) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.body.Write(b)
}

func (r *streamRecorder) WriteHeader(code int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status = code
}

func (r *streamRecorder) Flush() {}

// Snapshot returns the accumulated body as a string.
func (r *streamRecorder) Snapshot() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.body.String()
}

func TestPingIsWireOnly(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), Config{TTL: time.Minute, HeartbeatInterval: 10 * time.Millisecond})
	sess := openTestRun(t, mgr)

	rec := newStreamRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runs/"+sess.RunID()+"/events?after=0", nil)
	req = req.WithContext(rec.ctx)

	doneCh := make(chan struct{})
	go func() {
		sess.Stream(rec, req, 0)
		close(doneCh)
	}()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(rec.Snapshot(), `"type":"ping"`) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	rec.cancel()
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("Stream did not return after request cancellation")
	}

	if !strings.Contains(rec.Snapshot(), `"type":"ping"`) {
		t.Fatal("Stream missing ping heartbeat on the wire")
	}
	for _, e := range sess.Replay(0) {
		if e.Type == orchestrator.EventPing {
			t.Fatalf("Replay(0) contains a ping event (seq %d); pings must be wire-only", e.Seq)
		}
	}
}
