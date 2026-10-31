package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func nativeStreamEvents(rec *streamRecorder) []orchestrator.Event {
	var events []orchestrator.Event
	frames := strings.Split(rec.Snapshot(), "\n\n")
	for _, frame := range frames[:len(frames)-1] {
		if !strings.HasPrefix(frame, "data: ") {
			continue
		}
		var event orchestrator.Event
		if json.Unmarshal([]byte(strings.TrimPrefix(frame, "data: ")), &event) == nil {
			events = append(events, event)
		}
	}
	return events
}

func TestNativeDeliveryContinuousSSEHandlesRootToolWithoutHTTPDeliveryTurnID(t *testing.T) {
	provider := &scriptedProvider{parent: []orchestrator.ProviderResponse{
		textResponse("original request completed"),
		toolCallResponse("delivery_tool", "send_email", `{"to":"owner@example.test"}`),
		textResponse("native result processed"),
	}}
	manager := managerWithClientTools(t, provider, []clienttools.Definition{sendEmailDef(time.Minute)})
	chat := getTestChat(t, manager)
	recorder := newStreamRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/atp/v3/chats/"+testChatID+"/events?after=0", nil).WithContext(recorder.ctx)
	request.Header.Set("X-Envai-Extensions", "native-tasks-v1")
	streamDone := make(chan struct{})
	go func() { chat.Stream(recorder, request, 0); close(streamDone) }()
	defer func() {
		recorder.cancel()
		select {
		case <-streamDone:
		case <-time.After(time.Second):
			t.Error("continuous stream did not close")
		}
	}()
	waitNative(t, func() bool { chat.mu.Lock(); defer chat.mu.Unlock(); return len(chat.subscribers) == 1 })
	if err := chat.StartTurn(context.Background(), "original user request"); err != nil {
		t.Fatal(err)
	}
	originTurnID := chat.TurnID()
	waitNative(t, func() bool {
		for _, event := range nativeStreamEvents(recorder) {
			if event.Type == orchestrator.EventTurnCompleted && event.TurnID != nil && *event.TurnID == originTurnID {
				return true
			}
		}
		return false
	})
	select {
	case <-streamDone:
		t.Fatal("SSE closed at original terminal")
	default:
	}
	delivery := Delivery{EventID: "workflow_completion_event", OriginTurnID: originTurnID, TaskID: "workflow_task", Status: "completed", Output: "full workflow result"}
	receipt, err := chat.Deliver(context.Background(), delivery)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "queued" || receipt.TurnID != "" {
		t.Fatalf("expected queued receipt without a delivery turn ID: %+v", receipt)
	}
	var callID, deliveryTurnID string
	waitNative(t, func() bool {
		for _, event := range nativeStreamEvents(recorder) {
			if event.Type != orchestrator.EventAgentToolRequest {
				continue
			}
			callID, _ = event.Payload["call_id"].(string)
			if event.TurnID != nil {
				deliveryTurnID = *event.TurnID
			}
			return callID != "" && deliveryTurnID != ""
		}
		return false
	})
	if deliveryTurnID == originTurnID {
		t.Fatal("root tool request belongs to terminal origin turn")
	}
	if err := chat.ResolveClientTool(callID, `{"sent":true}`, false); err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool {
		completed, correlated := false, false
		for _, event := range nativeStreamEvents(recorder) {
			if event.Type == orchestrator.EventTurnCompleted && event.TurnID != nil && *event.TurnID == deliveryTurnID {
				completed = true
			}
			if event.Type == "chat.delivery.delivered" && event.Payload["event_id"] == delivery.EventID && event.Payload["delivery_turn_id"] == deliveryTurnID {
				correlated = true
			}
		}
		return completed && correlated
	})
	wire := nativeStreamEvents(recorder)
	var ordered []orchestrator.Event
	for _, event := range wire {
		if event.Type != orchestrator.EventPing {
			ordered = append(ordered, event)
		}
	}
	replay := chat.Replay(0)
	if len(ordered) != len(replay) {
		t.Fatalf("wire events=%d replay events=%d", len(ordered), len(replay))
	}
	counts := map[string]int{}
	var originalTerminalSeq, newStartedSeq, toolRequestSeq, toolResultSeq, newTerminalSeq int64
	for i, event := range ordered {
		if event.ID != replay[i].ID || event.Seq != replay[i].Seq || event.Seq != int64(i+1) {
			t.Fatalf("SSE/replay sequence changed at %d: wire=%+v replay=%+v", i, event, replay[i])
		}
		if event.Type == "chat.delivery.queued" || event.Type == "chat.delivery.delivered" {
			counts[event.Type]++
			if event.TurnID != nil || event.Payload["origin_turn_id"] != originTurnID || event.Payload["event_id"] != delivery.EventID {
				t.Fatalf("delivery correlation: %+v", event)
			}
		}
		if event.TurnID == nil {
			continue
		}
		if *event.TurnID == originTurnID && event.Type == orchestrator.EventTurnCompleted {
			originalTerminalSeq = event.Seq
		}
		if *event.TurnID != deliveryTurnID {
			continue
		}
		switch event.Type {
		case orchestrator.EventTurnStarted:
			newStartedSeq = event.Seq
		case orchestrator.EventAgentToolRequest:
			toolRequestSeq = event.Seq
		case orchestrator.EventAgentToolResult:
			toolResultSeq = event.Seq
		case orchestrator.EventTurnCompleted:
			newTerminalSeq = event.Seq
		}
	}
	if counts["chat.delivery.queued"] != 1 || counts["chat.delivery.delivered"] != 1 {
		t.Fatalf("delivery counts=%v", counts)
	}
	if originalTerminalSeq >= newStartedSeq || newStartedSeq >= toolRequestSeq || toolRequestSeq >= toolResultSeq || toolResultSeq >= newTerminalSeq {
		t.Fatalf("turn/tool event order=%d,%d,%d,%d,%d", originalTerminalSeq, newStartedSeq, toolRequestSeq, toolResultSeq, newTerminalSeq)
	}
	select {
	case <-streamDone:
		t.Fatal("SSE closed at native terminal")
	default:
	}
}
