package chat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

func legacyCostEvent() orchestrator.Event {
	event := orchestrator.NewEvent(orchestrator.EventAgentDone, &orchestrator.AgentRef{InstanceID: orchestrator.NewInstanceID(), Name: "root", Role: "orchestrator"}, map[string]any{"status": "completed", "summary": "done", "duration_ms": 0, "usage": orchestrator.UsageObject(orchestrator.Usage{}, 0, 0)})
	turnID := orchestrator.NewCompletionID()
	event.TurnID = &turnID
	event.V = protocol.Legacy
	return event
}

func TestLegacyReplayIsFiniteExactAndRejectsWholeMixedTail(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := protocolTestChat(t, manager)
	c.appendTestEvent(legacyCostEvent())
	original := c.Replay(0)[0]
	raw, _ := json.Marshal(original)
	response := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/", nil)
	if err := c.StreamVersion(response, request, 0, protocol.Legacy); err != nil {
		t.Fatal(err)
	}
	if response.Header().Get(protocol.Header) != "2" || response.Body.String() != "data: "+string(raw)+"\n\n" {
		t.Fatal(response.Header(), response.Body.String())
	}
	c.mu.Lock()
	subscribers := len(c.subscribers)
	c.mu.Unlock()
	if subscribers != 0 {
		t.Fatal("legacy replay registered live subscriber")
	}
	c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentDone, nil, map[string]any{"usage": map[string]any{"cost_usd": nil}}))
	response = httptest.NewRecorder()
	if err := c.StreamVersion(response, request, 0, protocol.Legacy); !errors.Is(err, ErrIncompatibleReplay) || response.Flushed || response.Body.Len() != 0 {
		t.Fatal("partial legacy stream emitted", err, response.Body.String())
	}
	snapshot, subscriber, cancel, err := c.streamSnapshot(0, protocol.Current)
	if err != nil || len(snapshot) != 2 || snapshot[0].V != 2 || snapshot[1].V != 3 || subscriber == nil {
		t.Fatal(snapshot, err)
	}
	defer cancel()
	replayed, _ := json.Marshal(snapshot[0])
	if string(replayed) != string(raw) {
		t.Fatal("legacy envelope rewritten", string(replayed), string(raw))
	}
	for _, version := range []int{2, 3} {
		bad := legacyCostEvent()
		bad.Payload["usage"].(map[string]any)["cost_usd"] = nil
		manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
		broken := protocolTestChat(t, manager)
		broken.appendTestEvent(bad)
		if _, _, _, err := broken.streamSnapshot(0, version); !errors.Is(err, ErrIncompatibleReplay) {
			t.Fatal("invalid historical price accepted", version, err)
		}
	}
}

func TestReplaySubscriptionBoundaryCannotLoseOrDuplicateConcurrentEvents(t *testing.T) {
	for i := 0; i < 100; i++ {
		manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
		c := protocolTestChat(t, manager)
		c.appendTestEvent(legacyCostEvent())
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			c.appendTestEvent(orchestrator.NewEvent(orchestrator.EventAgentTextDelta, nil, map[string]any{"delta": "new"}))
		}()
		close(start)
		snapshot, subscriber, cancel, err := c.streamSnapshot(0, protocol.Current)
		if err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		seen := map[string]int{}
		for _, event := range snapshot {
			seen[event.ID]++
		}
		select {
		case event := <-subscriber:
			seen[event.ID]++
		default:
		}
		cancel()
		cancel()
		if len(seen) != 2 {
			t.Fatal("lost boundary event", snapshot, seen)
		}
		for _, count := range seen {
			if count != 1 {
				t.Fatal("duplicated boundary event", seen)
			}
		}
		if _, open := <-subscriber; open {
			t.Fatal("subscriber not closed")
		}
	}
}

func TestLegacySnapshotNeverSubscribesDuringNewTurn(t *testing.T) {
	provider := newBlockingProvider()
	manager, _ := newTestManager(t, provider, DefaultConfig())
	c := protocolTestChat(t, manager)
	c.appendTestEvent(legacyCostEvent())
	snapshot, subscriber, cancel, err := c.streamSnapshot(0, 2)
	if err != nil || len(snapshot) != 1 || subscriber != nil {
		t.Fatal(snapshot, subscriber, err)
	}
	cancel()
	if err := c.StartTurn(testAuthContext(), "new work"); err != nil {
		t.Fatal(err)
	}
	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	if len(snapshot) != 1 || snapshot[0].V != 2 {
		t.Fatal("snapshot changed", snapshot)
	}
	response := httptest.NewRecorder()
	if err := c.StreamVersion(response, httptest.NewRequest("GET", "/", nil), snapshot[0].Seq, 2); !errors.Is(err, ErrIncompatibleReplay) || response.Body.Len() != 0 {
		t.Fatal(err, response.Body.String())
	}
}

func TestCurrentStreamAcksVersionAndKeepsWirePingCurrent(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := protocolTestChat(t, manager)
	c.appendTestEvent(legacyCostEvent())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	response := httptest.NewRecorder()
	if err := c.StreamVersion(response, httptest.NewRequest("GET", "/", nil).WithContext(ctx), 0, 3); err != nil {
		t.Fatal(err)
	}
	if response.Header().Get(protocol.Header) != "3" || !strings.Contains(response.Body.String(), `"v":2`) || c.heartbeatPing().V != 3 {
		t.Fatal(response.Header(), response.Body.String())
	}
	if _, _, _, err := c.streamSnapshot(0, 4); !errors.Is(err, ErrIncompatibleReplay) {
		t.Fatal(err)
	}
	c.appendTestEvent(orchestrator.Event{V: 4, Type: "future"})
	if _, _, _, err := c.streamSnapshot(0, 3); !errors.Is(err, ErrIncompatibleReplay) {
		t.Fatal(err)
	}
}

func protocolTestChat(t *testing.T, manager *Manager) *Chat {
	t.Helper()
	c, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_01J5ABCDEFGHJKMNPQRSTVWXYZ")
	if err != nil {
		t.Fatal(err)
	}
	return c
}
