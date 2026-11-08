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

func TestDeliveryAdmissionCapturesOriginOrCurrentExecutionKey(t *testing.T) {
	t.Run("new turn uses occurrence key", func(t *testing.T) {
		manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
		live := getTestChat(t, manager)
		var captured DeliveryAdmission
		var capturedMode DeliveryMode
		_, injected, err := live.DeliverSynthetic(testAuthContextForKey(testAPIKeyID), "scheduled", DeliveryOptions{
			Source: "cron",
			Admission: func(ctx context.Context, _ string, mode DeliveryMode, _ *orchestrator.Event) error {
				captured, _ = DeliveryAdmissionFromContext(ctx)
				capturedMode = mode
				return nil
			},
		})
		if err != nil || injected {
			t.Fatalf("new cron turn = injected %v, error %v", injected, err)
		}
		if captured.ProjectID != testProjectID || captured.ExecutionAPIKeyID != testAPIKeyID || capturedMode != DeliveryModeNewTurn {
			t.Fatalf("new-turn admission = %+v, mode %q", captured, capturedMode)
		}
		waitForEventType(t, live, orchestrator.EventTurnCompleted)
	})

	t.Run("injection keeps active turn key", func(t *testing.T) {
		provider := newBlockingProvider()
		manager, _ := newTestManager(t, provider, DefaultConfig())
		live := getTestChat(t, manager)
		executionKeyID := "key_01J5ZYXWVTSRQPNMKJHGFEDCBA"
		if err := live.StartTurn(testAuthContextForKey(executionKeyID), "human"); err != nil {
			t.Fatal(err)
		}
		waitForCall(t, provider, 1)
		var captured DeliveryAdmission
		var capturedMode DeliveryMode
		_, injected, err := live.DeliverSynthetic(testAuthContextForKey(testAPIKeyID), "scheduled", DeliveryOptions{
			Source: "cron",
			Admission: func(ctx context.Context, _ string, mode DeliveryMode, _ *orchestrator.Event) error {
				captured, _ = DeliveryAdmissionFromContext(ctx)
				capturedMode = mode
				return nil
			},
		})
		if err != nil || !injected {
			t.Fatalf("cron injection = injected %v, error %v", injected, err)
		}
		if captured.ProjectID != testProjectID || captured.ExecutionAPIKeyID != executionKeyID || capturedMode != DeliveryModeInjected {
			t.Fatalf("injected admission = %+v, mode %q", captured, capturedMode)
		}
		close(provider.release)
		waitForEventType(t, live, orchestrator.EventTurnCompleted)
	})
}

func TestNewChatDeliveryRejectsExistingHistoryBeforeAdmission(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	live := getTestChat(t, manager)
	live.mu.Lock()
	live.history = append(live.history, orchestrator.Message{Role: "user", Content: "existing history"})
	live.mu.Unlock()
	admissions := 0
	if _, _, err := live.DeliverSynthetic(testAuthContext(), "scheduled", DeliveryOptions{
		Source:       "cron",
		RequireFresh: true,
		Admission: func(context.Context, string, DeliveryMode, *orchestrator.Event) error {
			admissions++
			return nil
		},
	}); !errors.Is(err, ErrCronTargetNotFresh) {
		t.Fatalf("DeliverSynthetic() error = %v, want ErrCronTargetNotFresh", err)
	}
	if admissions != 0 || live.TurnInProgress() {
		t.Fatalf("admissions=%d, turn in progress=%v", admissions, live.TurnInProgress())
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
