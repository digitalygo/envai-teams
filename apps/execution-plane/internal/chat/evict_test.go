package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

// waitEvicted polls until the manager no longer holds chatID.
type lateUsageRecorder struct {
	begun    chan usage.Intent
	finished chan usage.Observation
}

func (r *lateUsageRecorder) Begin(_ context.Context, intent usage.Intent) error {
	r.begun <- intent
	return nil
}

func (r *lateUsageRecorder) Finish(_ context.Context, _ usage.Intent, observation usage.Observation) error {
	r.finished <- observation
	return nil
}

type lateCompletionProvider struct {
	recorder *lateUsageRecorder
	entered  chan struct{}
	release  chan struct{}
	returned chan struct{}
}

func (p *lateCompletionProvider) Chat(ctx context.Context, _ string, _ []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	intent, err := usage.Prepare(ctx, p.recorder, "openrouter", "account", "model", "")
	if err != nil {
		return orchestrator.ProviderResponse{}, err
	}
	close(p.entered)
	<-p.release
	if err := usage.Complete(ctx, p.recorder, intent, usage.Observation{Status: "completed", Currency: "USD"}); err != nil {
		return orchestrator.ProviderResponse{}, err
	}
	close(p.returned)
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "late answer"}}, nil
}

func waitEvicted(t *testing.T, mgr *Manager, chatID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := mgr.Get(chatID); !ok {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("chat %s was never evicted", chatID)
}

// TestIdleEviction verifies a chat with no activity is evicted after the
// idle window and the manager hands out a fresh chat afterwards.
func TestParentCutInvalidatesIdleChatsWithoutSubscribers(t *testing.T) {
	cases := []string{"chat", "workspace", "project", "company"}
	for _, parent := range cases {
		t.Run(parent, func(t *testing.T) {
			t.Parallel()
			liveness := newFakeParentLiveness()
			store := newFakeContextStore()
			manager := newObservedManager(t, newOKProvider(), Config{ContextStore: store}, liveness, 10*time.Millisecond)
			conversation := getTestChat(t, manager)
			conversation.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "buffered"}))
			liveness.setActive(testChatID, false)
			waitEvicted(t, manager, testChatID)
			if len(conversation.Replay(0)) != 0 {
				t.Fatal("invalidated chat retained buffered events")
			}
			conversation.mu.Lock()
			historyLength := len(conversation.history)
			invalidated := conversation.invalidated
			subscriberCount := len(conversation.subscribers)
			conversation.mu.Unlock()
			if !invalidated || historyLength != 0 || subscriberCount != 0 {
				t.Fatalf("invalidated=%v history=%d subscribers=%d", invalidated, historyLength, subscriberCount)
			}
			if _, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, testChatID); !errors.Is(err, ErrChatNotFound) {
				t.Fatalf("GetOrCreate() after parent cut error = %v, want ErrChatNotFound", err)
			}
			if err := conversation.StartTurn(testAuthContext(), "late message"); !errors.Is(err, ErrChatNotFound) {
				t.Fatalf("StartTurn() after parent cut error = %v, want ErrChatNotFound", err)
			}
			if err := conversation.Restore(validRestoreEntries()); !errors.Is(err, ErrChatNotFound) {
				t.Fatalf("Restore() after parent cut error = %v, want ErrChatNotFound", err)
			}
			lateSubscriber, _ := conversation.Subscribe()
			if _, open := <-lateSubscriber; open {
				t.Fatal("late subscriber stayed open after parent cut")
			}
			conversation.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "late"}))
			if _, _, _, err := conversation.streamSnapshot(0, protocol.Current); !errors.Is(err, ErrChatNotFound) {
				t.Fatalf("streamSnapshot() after parent cut error = %v, want ErrChatNotFound", err)
			}
			conversation.persistContext(contextSnapshot{seq: 100, chatID: testChatID, projectID: testProjectID, workspaceID: testWSPID, context: []byte(`[]`)})
			time.Sleep(20 * time.Millisecond)
			store.mu.Lock()
			lateWrites := len(store.upserts)
			store.mu.Unlock()
			if lateWrites != 0 {
				t.Fatalf("context writes after parent cut = %d, want 0", lateWrites)
			}
			if len(conversation.Replay(0)) != 0 {
				t.Fatal("late event resurrected the invalidated buffer")
			}
		})
	}
}

func TestParentCutCancelsLateProviderAndKeepsUsageMetadata(t *testing.T) {
	liveness := newFakeParentLiveness()
	recorder := &lateUsageRecorder{begun: make(chan usage.Intent, 1), finished: make(chan usage.Observation, 1)}
	provider := &lateCompletionProvider{recorder: recorder, entered: make(chan struct{}), release: make(chan struct{}), returned: make(chan struct{})}
	store := newFakeContextStore()
	manager := newObservedManager(t, provider, Config{ContextStore: store}, liveness, 10*time.Millisecond)
	conversation := getTestChat(t, manager)
	if err := conversation.StartTurn(testAuthContext(), "protected input"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("provider did not start")
	}
	intent := <-recorder.begun
	if intent.Scope.ProjectID != testProjectID || intent.Scope.APIKeyID != testAPIKeyID {
		t.Fatalf("usage intent scope = %+v", intent.Scope)
	}
	waitForUpsert(t, store, testChatID)
	subscriber, _ := conversation.Subscribe()
	liveness.setActive(testChatID, false)
	waitEvicted(t, manager, testChatID)
	select {
	case _, open := <-subscriber:
		if open {
			t.Fatal("subscriber stayed open after parent cut")
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber was not closed after parent cut")
	}
	store.mu.Lock()
	writesAfterCut := len(store.upserts)
	store.mu.Unlock()
	close(provider.release)
	select {
	case <-provider.returned:
	case <-time.After(2 * time.Second):
		t.Fatal("late provider result did not return")
	}
	select {
	case <-recorder.finished:
	case <-time.After(time.Second):
		t.Fatal("paid usage metadata was not finished after parent cut")
	}
	time.Sleep(30 * time.Millisecond)
	store.mu.Lock()
	writesAfterLateResult := len(store.upserts)
	store.mu.Unlock()
	if writesAfterLateResult != writesAfterCut {
		t.Fatalf("context writes after cut = %d, want %d", writesAfterLateResult, writesAfterCut)
	}
	if len(conversation.Replay(0)) != 0 {
		t.Fatal("late provider completion repopulated the event buffer")
	}
	conversation.mu.Lock()
	historyLength := len(conversation.history)
	conversation.mu.Unlock()
	if historyLength != 0 {
		t.Fatalf("late provider completion repopulated history with %d messages", historyLength)
	}
}

func TestTransientParentDatabaseErrorCancelsWorkWithoutEvictingChat(t *testing.T) {
	liveness := newFakeParentLiveness()
	provider := newBlockingProvider()
	manager := newObservedManager(t, provider, Config{}, liveness, 10*time.Millisecond)
	conversation := getTestChat(t, manager)
	if err := conversation.StartTurn(testAuthContext(), "no content after outage"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider, 1)
	liveness.setError(errors.New("database unavailable"))
	waitForEventType(t, conversation, orchestrator.EventTurnCancelled)
	waitState(t, conversation, false)
	if cached, ok := manager.Get(testChatID); !ok || cached != conversation {
		t.Fatal("transient database error evicted a potentially active chat")
	}
	conversation.mu.Lock()
	history := cloneMessages(conversation.history)
	conversation.mu.Unlock()
	if len(history) != 1 || history[0].Content != "no content after outage" {
		t.Fatalf("history after transient error = %+v", history)
	}
}

func TestIdleEviction(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), Config{IdleEvictAfter: 50 * time.Millisecond})
	c := getTestChat(t, mgr)
	if _, ok := mgr.Get(testChatID); !ok {
		t.Fatal("chat not registered after creation")
	}
	waitEvicted(t, mgr, testChatID)

	// The next access creates a fresh chat (hydrated from persisted state in
	// production; fresh here).
	c2, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, testChatID)
	if err != nil {
		t.Fatalf("GetOrCreate() after eviction error = %v", err)
	}
	if c2 == c {
		t.Error("GetOrCreate() after eviction returned the evicted instance")
	}
	if _, ok := mgr.Get(testChatID); !ok {
		t.Error("chat not re-registered after eviction + GetOrCreate")
	}
}

// TestPingDoesNotPostponeEviction verifies heartbeat pings are wire-only:
// a stream delivering pings does not keep the chat alive, the chat is
// evicted while the pings keep flowing.
func TestPingDoesNotPostponeEviction(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), Config{IdleEvictAfter: 50 * time.Millisecond, HeartbeatInterval: 5 * time.Millisecond})
	c := getTestChat(t, mgr)

	rec := newStreamRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/chats/"+testChatID+"/events?after=0", nil)
	req = req.WithContext(rec.ctx)
	doneCh := make(chan struct{})
	go func() {
		c.Stream(rec, req, 0)
		close(doneCh)
	}()

	// Let pings flow for several idle windows.
	time.Sleep(250 * time.Millisecond)
	rec.cancel()
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("Stream did not return after cancellation")
	}

	waitEvicted(t, mgr, testChatID)
	if body := rec.Snapshot(); !strings.Contains(body, `"type":"ping"`) {
		t.Error("stream never delivered a ping")
	}
}

// TestActivityPostponesEviction verifies buffered non-ping events reset the
// idle window: the chat survives while events keep arriving and is evicted
// once they stop.
func TestActivityPostponesEviction(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), Config{IdleEvictAfter: 100 * time.Millisecond})
	c := getTestChat(t, mgr)

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "x"}))
			}
		}
	}()

	// Activity for ~400ms, several idle windows: the chat must survive.
	time.Sleep(400 * time.Millisecond)
	if _, ok := mgr.Get(testChatID); !ok {
		t.Fatal("chat evicted while events kept arriving")
	}
	close(stop)
	<-done

	// Once the events stop, the idle window runs out.
	waitEvicted(t, mgr, testChatID)
}

// TestActiveTurnPostponesEviction verifies an active turn postpones the
// eviction: the timer fires while the turn runs and re-arms; after the turn
// completes the chat is evicted once the idle window passes.
func TestActiveTurnPostponesEviction(t *testing.T) {
	t.Parallel()

	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, Config{IdleEvictAfter: 50 * time.Millisecond})
	c := getTestChat(t, mgr)

	if err := c.StartTurn(testAuthContext(), "long turn"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)

	// Several idle windows pass while the turn runs: the chat survives.
	time.Sleep(200 * time.Millisecond)
	if _, ok := mgr.Get(testChatID); !ok {
		t.Fatal("chat evicted while the turn was active")
	}
	if !c.TurnInProgress() {
		t.Fatal("turn no longer active while the provider is blocked")
	}

	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	waitState(t, c, false)

	// After the terminal the chat is idle again: evicted after the window.
	waitEvicted(t, mgr, testChatID)
}
