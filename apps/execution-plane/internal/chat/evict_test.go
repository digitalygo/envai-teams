package chat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/orchestrator"
)

// waitEvicted polls until the manager no longer holds chatID.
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
	c2, err := mgr.GetOrCreate(context.Background(), testUserID, testWSPID, testChatID)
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

	if err := c.StartTurn(context.Background(), "long turn"); err != nil {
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
