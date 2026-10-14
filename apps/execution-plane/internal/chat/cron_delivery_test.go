package chat

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestSyntheticDeliverySourceIsRestricted(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	live := getTestChat(t, manager)
	if _, _, err := live.DeliverSynthetic(context.Background(), "wake", DeliveryOptions{Source: "user"}); !errors.Is(err, ErrInvalidDeliverySource) {
		t.Fatalf("DeliverSynthetic() error = %v, want ErrInvalidDeliverySource", err)
	}
	if live.TurnInProgress() || len(live.Replay(0)) != 0 {
		t.Fatal("invalid source changed the chat")
	}
}

func TestTurnStartedFallbackKeepsOriginalCronInput(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	live := getTestChat(t, manager)
	turnID := orchestrator.NewCompletionID()
	live.mu.Lock()
	live.turnInProgress = true
	live.currentTurnID = turnID
	live.turnInput = "original scheduled prompt"
	live.turnSource = "cron"
	live.history = append(live.history,
		orchestrator.Message{Role: "user", Content: "original scheduled prompt"},
		orchestrator.Message{Role: "user", Content: "later injected prompt"},
	)
	live.ensureTurnStartedLocked(turnID)
	live.mu.Unlock()
	events := live.Replay(0)
	if len(events) != 1 || events[0].Type != orchestrator.EventTurnStarted {
		t.Fatalf("fallback events = %+v", events)
	}
	if events[0].Payload["input"] != "original scheduled prompt" || events[0].Payload["source"] != "cron" {
		t.Fatalf("fallback turn.started payload = %+v", events[0].Payload)
	}
}
