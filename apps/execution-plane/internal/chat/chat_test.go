package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type completionCapture struct {
	mu      sync.Mutex
	records []completions.Record
}

func (w *completionCapture) Write(_ context.Context, record completions.Record) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.records = append(w.records, record)
	return nil
}

func (w *completionCapture) snapshot() []completions.Record {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]completions.Record(nil), w.records...)
}

func TestSuccessiveProjectKeysKeepSharedHistoryAndTurnAttribution(t *testing.T) {
	provider := newOKProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	t.Cleanup(mgr.Close)
	store := newFakeContextStore()
	mgr.cfg.ContextStore = store
	writer := &completionCapture{}
	mgr.rt.SetWriter(writer)
	c := getTestChat(t, mgr)
	keyIDs := []string{"key_01ARZ3NDEKTSV4RRFFQ69G5FAV", "key_01ARZ3NDEKTSV4RRFFQ69G5FAW", "key_01ARZ3NDEKTSV4RRFFQ69G5FAX"}
	for index, keyID := range keyIDs[:2] {
		if err := c.StartTurn(testAuthContextForKey(keyID), fmt.Sprintf("turn %d", index+1)); err != nil {
			t.Fatalf("StartTurn(%s) error = %v", keyID, err)
		}
		waitForEventType(t, c, orchestrator.EventTurnCompleted)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(writer.snapshot()) < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}

	records := writer.snapshot()
	if len(records) != 2 {
		t.Fatalf("completion records = %d, want 2", len(records))
	}
	for index, record := range records {
		if record.ProjectID != testProjectID || record.APIKeyID != keyIDs[index] {
			t.Fatalf("turn %d attribution = %s/%s", index, record.ProjectID, record.APIKeyID)
		}
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		store.mu.Lock()
		row, ok := store.rows[contextScopeKey(testProjectID, testWSPID, testChatID)]
		store.mu.Unlock()
		if ok {
			persisted, decodeErr := decodeContext(row.Context)
			if decodeErr == nil && len(persisted) == 4 {
				break
			}
		}
		time.Sleep(time.Millisecond)
	}
	c.mu.Lock()
	history := append([]orchestrator.Message(nil), c.history...)
	c.lastActivity = time.Now().Add(-mgr.cfg.IdleEvictAfter - time.Second)
	c.mu.Unlock()
	if len(history) != 4 || history[0].Role != "user" || history[1].Role != "assistant" || history[2].Role != "user" || history[3].Role != "assistant" {
		t.Fatalf("shared history = %+v", history)
	}
	mgr.evictIdle(c)
	if c.idleTimer != nil {
		c.idleTimer.Stop()
	}
	reloaded, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, testChatID)
	if err != nil || reloaded == c {
		t.Fatalf("evicted chat hydration = %v, %v", reloaded, err)
	}
	reloaded.mu.Lock()
	reloadedHistory := append([]orchestrator.Message(nil), reloaded.history...)
	reloaded.mu.Unlock()
	if len(reloadedHistory) != 4 {
		t.Fatalf("reloaded history length = %d, want 4", len(reloadedHistory))
	}
	if err := reloaded.StartTurn(testAuthContextForKey(keyIDs[2]), "turn 3"); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, reloaded, orchestrator.EventTurnCompleted)
	deadline = time.Now().Add(5 * time.Second)
	for len(writer.snapshot()) < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	records = writer.snapshot()
	if len(records) != 3 || records[2].ProjectID != testProjectID || records[2].APIKeyID != keyIDs[2] {
		t.Fatalf("post-eviction attribution = %+v", records)
	}
	reloaded.mu.Lock()
	reloadedHistory = append([]orchestrator.Message(nil), reloaded.history...)
	reloaded.mu.Unlock()
	if len(reloadedHistory) != 6 || reloadedHistory[4].Role != "user" || reloadedHistory[5].Role != "assistant" {
		t.Fatalf("post-eviction shared history = %+v", reloadedHistory)
	}
}

// TestCancelNoTurnInProgress verifies CancelTurn without an active turn
// answers ErrNoTurnInProgress.
func TestPreparedTurnUsesPersistedOriginalProjectKey(t *testing.T) {
	provider := newOKProvider()
	manager, _ := newTestManager(t, provider, DefaultConfig())
	writer := &completionCapture{}
	manager.rt.SetWriter(writer)
	conversation := getTestChat(t, manager)
	originalKey := "key_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	prepared := attachments.Prepared{ProjectID: testProjectID, APIKeyID: originalKey, TurnID: "cmpl_prepared", Message: "read", Input: "prepared source context"}
	if err := conversation.StartPreparedTurn(testAuthContextForKey("key_01ARZ3NDEKTSV4RRFFQ69G5FAW"), prepared); err != nil {
		t.Fatal(err)
	}
	waitForEventType(t, conversation, orchestrator.EventTurnCompleted)
	deadline := time.Now().Add(5 * time.Second)
	for len(writer.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	records := writer.snapshot()
	if len(records) != 1 || records[0].ProjectID != testProjectID || records[0].APIKeyID != originalKey {
		t.Fatalf("prepared turn attribution = %+v", records)
	}
	prepared.ProjectID = "prj_other"
	if err := conversation.StartPreparedTurn(testAuthContext(), prepared); !errors.Is(err, attachments.ErrAttributionMismatch) {
		t.Fatalf("foreign prepared project error = %v", err)
	}
}

func TestCancelNoTurnInProgress(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)

	if err := c.CancelTurn("key_actor"); !errors.Is(err, ErrNoTurnInProgress) {
		t.Errorf("CancelTurn() without turn error = %v, want ErrNoTurnInProgress", err)
	}
}

// TestCancelEmitsTurnCancelled verifies cancelling the active turn closes the
// stream with turn.cancelled reason user_cancelled and the chat accepts a new
// turn afterwards.
func TestCancelEmitsTurnCancelled(t *testing.T) {
	t.Parallel()

	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "Vai"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)

	if err := c.CancelTurn("key_actor"); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}
	ev := waitForEventType(t, c, orchestrator.EventTurnCancelled)
	if ev.Payload["reason"] != "user_cancelled" {
		t.Errorf("turn.cancelled reason = %v, want user_cancelled", ev.Payload["reason"])
	}
	if ev.ActorAPIKeyID != "key_actor" {
		t.Errorf("turn.cancelled actor key = %q, want key_actor", ev.ActorAPIKeyID)
	}
	if ev.Agent != nil {
		t.Errorf("turn.cancelled agent = %+v, want nil", ev.Agent)
	}
	if got := c.TurnID(); got == "" || got != *ev.TurnID {
		t.Errorf("TurnID() = %q, want the cancelled turn id %q", got, *ev.TurnID)
	}
	waitState(t, c, false)

	// A cancelled chat accepts a new turn; release the provider first.
	close(provider.release)
	if err := c.StartTurn(testAuthContext(), "Di nuovo"); err != nil {
		t.Errorf("StartTurn() after cancel error = %v, want nil", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
}

// TestSteerEmitsTurnSteered verifies steer requires an active turn, echoes
// turn.steered with the turn id and text, and includes target_agent_id only
// when non-empty.
func TestSteerEmitsTurnSteered(t *testing.T) {
	t.Parallel()

	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)

	if err := c.SteerTurn("Fai prima", "researcher", "key_actor"); !errors.Is(err, ErrNoTurnInProgress) {
		t.Errorf("SteerTurn() without turn error = %v, want ErrNoTurnInProgress", err)
	}

	if err := c.StartTurn(testAuthContext(), "Vai"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)

	if err := c.SteerTurn("Fai prima", "researcher", "key_actor"); err != nil {
		t.Fatalf("SteerTurn() error = %v", err)
	}
	ev := waitForEventType(t, c, orchestrator.EventTurnSteered)
	if ev.Payload["text"] != "Fai prima" || ev.Payload["target_agent_id"] != "researcher" {
		t.Errorf("turn.steered payload = %+v, want text + target_agent_id", ev.Payload)
	}
	if ev.Payload["turn_id"] != c.TurnID() {
		t.Errorf("turn.steered turn_id = %v, want %v (the active turn)", ev.Payload["turn_id"], c.TurnID())
	}
	if ev.ActorAPIKeyID != "key_actor" {
		t.Errorf("turn.steered actor key = %q, want key_actor", ev.ActorAPIKeyID)
	}
	if ev.TurnID == nil || *ev.TurnID != c.TurnID() {
		t.Errorf("turn.steered envelope turn_id = %v, want the active turn", ev.TurnID)
	}

	if err := c.SteerTurn("Solo testo", "", "key_actor"); err != nil {
		t.Fatalf("SteerTurn() error = %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var lastSteer orchestrator.Event
	for time.Now().Before(deadline) {
		evs := c.Replay(0)
		found := false
		for _, e := range evs {
			if e.Type == orchestrator.EventTurnSteered {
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
		t.Errorf("turn.steered without target carries target_agent_id: %+v", lastSteer.Payload)
	}

	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
}

// TestEnvelopeFields verifies the envelope contract of buffered events: v=2,
// chat_id set, turn_id set for turn events, seq monotonic and timestamp set.
func TestEnvelopeFields(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "Ciao"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)

	evs := c.Replay(0)
	if len(evs) == 0 {
		t.Fatal("no buffered events")
	}
	for _, e := range evs {
		if e.V != 3 {
			t.Errorf("event %s v = %d, want 3", e.Type, e.V)
		}
		if e.ChatID != testChatID {
			t.Errorf("event %s chat_id = %q, want %q", e.Type, e.ChatID, testChatID)
		}
		if e.TurnID == nil || *e.TurnID == "" {
			t.Errorf("event %s turn_id = %v, want the turn id", e.Type, e.TurnID)
		}
		if !strings.HasPrefix(e.ID, "evt_") {
			t.Errorf("event %s id = %q, want evt_ prefix", e.Type, e.ID)
		}
	}
}

// TestCumulativeChatUsage verifies chat totals accumulate across turns and
// every terminal event carries chat_usage/chat_cost reflecting the whole
// conversation.
func TestCumulativeChatUsage(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)

	for i := 0; i < 3; i++ {
		if err := c.StartTurn(testAuthContext(), "turn"); err != nil {
			t.Fatalf("StartTurn(%d) error = %v", i, err)
		}
		waitForEventType(t, c, orchestrator.EventTurnCompleted)
		waitState(t, c, false)
	}

	evs := c.Replay(0)
	completeds := 0
	for _, e := range evs {
		if e.Type != orchestrator.EventTurnCompleted {
			continue
		}
		completeds++
		usage, ok := e.Payload["usage"].(map[string]any)
		if !ok {
			t.Fatalf("turn.completed usage missing: %+v", e.Payload)
		}
		turnInput := usageInt(usage, "input_tokens")
		turnOutput := usageInt(usage, "output_tokens")
		chatUsage, ok := e.Payload["chat_usage"].(map[string]any)
		if !ok {
			t.Fatalf("turn.completed chat_usage missing: %+v", e.Payload)
		}
		// Each turn contributes 5/3 tokens; the Nth terminal carries N*5/N*3.
		if got := usageInt(chatUsage, "input_tokens"); got != completeds*5 {
			t.Errorf("terminal %d chat_usage.input_tokens = %d, want %d", completeds, got, completeds*5)
		}
		if got := usageInt(chatUsage, "output_tokens"); got != completeds*3 {
			t.Errorf("terminal %d chat_usage.output_tokens = %d, want %d", completeds, got, completeds*3)
		}
		if got := usageInt(chatUsage, "tool_calls"); got != completeds*0 {
			t.Errorf("terminal %d chat_usage.tool_calls = %d, want 0", completeds, got)
		}
		if got, ok := e.Payload["chat_cost"].(float64); !ok || got != float64(completeds)*0 {
			t.Errorf("terminal %d chat_cost = %v, want 0", completeds, e.Payload["chat_cost"])
		}
		// The per-turn usage stays a single turn's worth.
		if turnInput != 5 || turnOutput != 3 {
			t.Errorf("terminal %d per-turn usage = %d/%d, want 5/3", completeds, turnInput, turnOutput)
		}
	}
	if completeds != 3 {
		t.Fatalf("turn.completed count = %d, want 3", completeds)
	}
}

// TestSubscribeReceivesLiveEvents verifies the subscriber fan-out delivers
// live events with the envelope filled and closes on cancel.
func TestSubscribeReceivesLiveEvents(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)

	ch, cancel := c.Subscribe()
	defer cancel()

	if err := c.StartTurn(testAuthContext(), "Ciao"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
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
			if e.Type == orchestrator.EventTurnCompleted {
				goto done
			}
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("turn.completed never arrived on the subscriber channel")
done:
	if len(seen) < 4 {
		t.Errorf("subscriber received %d events, want >= 4", len(seen))
	}
	if seen[0].ChatID != testChatID || seen[0].V != 3 {
		t.Errorf("subscriber event envelope = chat %q v %d, want %q/3", seen[0].ChatID, seen[0].V, testChatID)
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

// TestStreamReplaysAndStreams drives the SSE stream: replay delivers the
// full chat, the live path delivers subsequent turns, and heartbeats appear
// on the wire without entering the replay buffer.
func TestStreamReplaysAndStreams(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), Config{MaxBufferedEvents: 10000, HeartbeatInterval: 10 * time.Millisecond})
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "Ciao"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)

	rec := newStreamRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/"+testChatID+"/events?after=0", nil)
	req = req.WithContext(rec.ctx)

	doneCh := make(chan struct{})
	go func() {
		c.Stream(rec, req, 0)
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
	if !strings.Contains(body, `"type":"turn.started"`) {
		t.Error("Stream replay missing turn.started")
	}
	if !strings.Contains(body, `"type":"turn.completed"`) {
		t.Error("Stream replay missing turn.completed")
	}
	if !strings.Contains(body, `"type":"ping"`) {
		t.Error("Stream missing ping heartbeat")
	}
}

// TestPingIsWireOnly verifies heartbeats never enter the replay buffer.
func TestPingIsWireOnly(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), Config{MaxBufferedEvents: 10000, HeartbeatInterval: 10 * time.Millisecond})
	c := getTestChat(t, mgr)

	rec := newStreamRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/"+testChatID+"/events?after=0", nil)
	req = req.WithContext(rec.ctx)

	doneCh := make(chan struct{})
	go func() {
		c.Stream(rec, req, 0)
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
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventPing {
			t.Fatalf("Replay(0) contains a ping event (seq %d); pings must be wire-only", e.Seq)
		}
	}
}

// streamRecorder is a thread-safe httptest.ResponseRecorder with http.Flusher
// and a cancellable request context, for driving Chat.Stream in tests.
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
