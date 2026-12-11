package chat

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type coexistenceProvider struct {
	provider *fakeProvider
	mu       sync.Mutex
	scopes   []usage.Scope
}

func (p *coexistenceProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	scope, _ := usage.FromContext(ctx)
	p.mu.Lock()
	p.scopes = append(p.scopes, scope)
	call := len(p.scopes)
	p.mu.Unlock()
	response, err := p.provider.Chat(ctx, model, messages, tools)
	response.Message.Content = fmt.Sprintf("response %d", call)
	return response, err
}

func TestCronInjectionAndNativeQueuedDeliveryCoexistWithImmutablePayers(t *testing.T) {
	for _, cronFirst := range []bool{true, false} {
		name := "native first"
		if cronFirst {
			name = "cron first"
		}
		t.Run(name, func(t *testing.T) {
			blocked := newBlockingProvider()
			provider := &coexistenceProvider{provider: blocked}
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { close(blocked.release) }) }
			defer release()
			manager, _ := newTestManager(t, provider, Config{})
			t.Cleanup(manager.Close)
			writer := &completionCapture{}
			manager.rt.SetWriter(writer)
			chat := getTestChat(t, manager)
			keyA := testAPIKeyID
			keyB := "key_01ARZ3NDEKTSV4RRFFQ69G5FAW"
			keyC := "key_01ARZ3NDEKTSV4RRFFQ69G5FAX"
			if err := chat.StartTurn(testAuthContextForKey(keyB), "active coordinator request"); err != nil {
				t.Fatal(err)
			}
			waitForCall(t, blocked, 1)
			activeTurn := chat.TurnID()
			native := Delivery{EventID: "native-result", TaskID: "workflow-result", Status: "completed", Output: "FULL NATIVE OUTPUT\nquoted \"value\""}
			var receipt DeliveryReceipt
			queueNative := func() {
				t.Helper()
				var err error
				receipt, err = chat.Deliver(testAuthContextForKey(keyA), native)
				if err != nil || receipt.Status != "queued" {
					t.Fatalf("native admission=%+v %v", receipt, err)
				}
			}
			admissions := 0
			injectCron := func() {
				t.Helper()
				event := orchestrator.NewEvent(orchestrator.EventAgentArtifact, nil, map[string]any{"name": "combined-cron", "turn_id": "untrusted"})
				turnID, injected, err := chat.DeliverSynthetic(testAuthContextForKey(keyC), "CRON INPUT ONCE", DeliveryOptions{Source: "cron", Event: &event, Admission: func(ctx context.Context, id string, mode DeliveryMode, accepted *orchestrator.Event) error {
					admissions++
					admission, ok := DeliveryAdmissionFromContext(ctx)
					if !ok || admission.ProjectID != testProjectID || admission.ExecutionAPIKeyID != keyB || id != activeTurn || mode != DeliveryModeInjected {
						t.Fatalf("wrong cron attribution: %+v %s %s", admission, id, mode)
					}
					accepted.Payload["dispatch_mode"] = string(mode)
					return nil
				}})
				if err != nil || !injected || turnID != activeTurn {
					t.Fatalf("cron delivery=%s %v %v", turnID, injected, err)
				}
			}
			if cronFirst {
				injectCron()
				queueNative()
			} else {
				queueNative()
				injectCron()
			}
			if admissions != 1 || blocked.CallCount() != 1 {
				t.Fatal("delivery started another provider call before boundary")
			}
			chat.mu.Lock()
			historyBefore := cloneMessages(chat.history)
			queueLength := len(chat.deliveryQueue)
			chat.mu.Unlock()
			if queueLength != 1 {
				t.Fatalf("native queue length=%d", queueLength)
			}
			for _, message := range historyBefore {
				if strings.Contains(message.Content, native.EventID) {
					t.Fatal("native result entered active turn history")
				}
			}
			duplicate, err := chat.Deliver(testAuthContextForKey(keyC), native)
			if err != nil || !duplicate.Duplicate || duplicate.Status != "queued" {
				t.Fatalf("queued retry=%+v %v", duplicate, err)
			}
			release()
			waitNative(t, func() bool {
				chat.mu.Lock()
				defer chat.mu.Unlock()
				return chat.deliveries[native.EventID].receipt.Status == "delivered" && !chat.turnInProgress
			})
			waitNative(t, func() bool { return len(writer.snapshot()) == 2 })
			final, err := chat.Deliver(testAuthContextForKey(keyC), native)
			if err != nil || !final.Duplicate || final.TurnID == activeTurn {
				t.Fatalf("final retry=%+v %v", final, err)
			}
			if blocked.CallCount() != 3 {
				t.Fatalf("provider calls=%d, want active call + cron continuation + native wake", blocked.CallCount())
			}
			calls := blocked.RecordedMessages()
			for i, messages := range calls {
				cronCount, nativeCount := 0, 0
				for _, message := range messages {
					if message.Content == "CRON INPUT ONCE" {
						cronCount++
					}
					if strings.Contains(message.Content, native.EventID) {
						nativeCount++
						if message.Role != "system" {
							t.Fatal("native result changed role")
						}
					}
				}
				wantCron, wantNative := 0, 0
				if i > 0 {
					wantCron = 1
				}
				if i == 2 {
					wantNative = 1
				}
				if cronCount != wantCron || nativeCount != wantNative {
					t.Fatalf("call%d cron=%d native=%d", i, cronCount, nativeCount)
				}
			}
			provider.mu.Lock()
			scopes := append([]usage.Scope(nil), provider.scopes...)
			provider.mu.Unlock()
			for i, scope := range scopes {
				wantKey, wantTurn := keyB, activeTurn
				if i == 2 {
					wantKey, wantTurn = keyA, final.TurnID
				}
				if scope.APIKeyID != wantKey || scope.OriginID != wantTurn || scope.ProjectID != testProjectID {
					t.Fatalf("call%d payer changed: %+v", i, scope)
				}
			}
			for _, record := range writer.snapshot() {
				want := keyB
				if record.ID == final.TurnID {
					want = keyA
				}
				if record.APIKeyID != want {
					t.Fatalf("completion payer changed %+v", record)
				}
			}
			counts := map[string]int{}
			var activeTerminal, nativeStart int64
			for _, event := range chat.Replay(0) {
				counts[event.Type]++
				if event.Type == orchestrator.EventTurnCompleted && event.TurnID != nil && *event.TurnID == activeTurn {
					activeTerminal = event.Seq
				}
				if event.Type == orchestrator.EventTurnStarted && event.TurnID != nil && *event.TurnID == final.TurnID {
					nativeStart = event.Seq
				}
				if event.Type == orchestrator.EventAgentArtifact {
					if event.TurnID == nil || *event.TurnID != activeTurn || event.APIKeyID != keyB || event.Payload["dispatch_mode"] != "injected" {
						t.Fatalf("cron bookkeeping %+v", event)
					}
				}
				if strings.HasPrefix(event.Type, "chat.delivery.") && event.APIKeyID != keyA {
					t.Fatalf("native event payer changed %+v", event)
				}
			}
			if activeTerminal == 0 || nativeStart <= activeTerminal {
				t.Fatalf("native wake before terminal: %d/%d", activeTerminal, nativeStart)
			}
			for kind, want := range map[string]int{orchestrator.EventTurnStarted: 2, orchestrator.EventTurnCompleted: 2, orchestrator.EventAgentArtifact: 1, "chat.delivery.queued": 1, "chat.delivery.delivered": 1} {
				if counts[kind] != want {
					t.Fatalf("%s count=%d want%d", kind, counts[kind], want)
				}
			}
			chat.mu.Lock()
			history := cloneMessages(chat.history)
			chat.mu.Unlock()
			cronCount, nativeCount := 0, 0
			var assistants []string
			for _, message := range history {
				if message.Content == "CRON INPUT ONCE" {
					cronCount++
				}
				if strings.Contains(message.Content, native.EventID) {
					nativeCount++
				}
				if message.Role == "assistant" {
					assistants = append(assistants, message.Content)
				}
			}
			if cronCount != 1 || nativeCount != 1 || strings.Join(assistants, "|") != "response 1|response 2|response 3" {
				t.Fatalf("history duplicated or reordered: cron%d native%d assistants%v", cronCount, nativeCount, assistants)
			}
		})
	}
}
