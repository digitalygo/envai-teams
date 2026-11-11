package chat

import (
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"testing"
)

func TestCronConfirmationRequiresMatchingAcceptedWakeup(t *testing.T) {
	turnID := "cmpl_confirmed"
	wakeup := orchestrator.NewEvent(orchestrator.EventChatCronWakeup, nil, map[string]any{"occurrence_id": "occ_confirmed", "dispatch_mode": "turn_started"})
	wakeup.TurnID = &turnID
	for _, test := range []struct {
		name    string
		events  []orchestrator.Event
		pending []orchestrator.Event
		turn    string
		known   bool
		invalid bool
		want    bool
	}{
		{name: "absent"},
		{name: "recorded", events: []orchestrator.Event{wakeup}, want: true},
		{name: "pending accepted", pending: []orchestrator.Event{wakeup}, turn: turnID, known: true, want: true},
		{name: "pending unaccepted", pending: []orchestrator.Event{wakeup}, turn: turnID},
		{name: "different turn", pending: []orchestrator.Event{wakeup}, turn: "other", known: true},
		{name: "invalidated", events: []orchestrator.Event{wakeup}, invalid: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := &Chat{events: test.events, pendingDeliveryEvents: test.pending, currentTurnID: test.turn, knownTurns: map[string]bool{turnID: test.known}, invalidated: test.invalid}
			if got := c.HasAcceptedCronDelivery("occ_confirmed", turnID, "turn_started"); got != test.want {
				t.Fatalf("confirmed=%v want=%v", got, test.want)
			}
			if c.HasAcceptedCronDelivery("occ_other", turnID, "turn_started") || c.HasAcceptedCronDelivery("occ_confirmed", "other", "turn_started") || c.HasAcceptedCronDelivery("occ_confirmed", turnID, "turn_injected") {
				t.Fatal("mismatched delivery confirmed")
			}
		})
	}
}
