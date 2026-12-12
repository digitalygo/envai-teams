package orchestrator

import (
	"context"
	"errors"
	"testing"
)

func TestParentLoopInitialDrainPrivacyFailureSkipsModelWork(t *testing.T) {
	t.Parallel()

	_, turn := newPrivacyRuntimeTurn(t, &detachedToggleAnalyzer{}, "cht_1", "cmpl_1")
	inbox := NewDeliveryInbox(1)
	if err := inbox.Admit(context.Background(), SyntheticInput{Content: "report [EMAIL_999]"}, nil, nil); err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	provider := newFakeProvider(nil, nil)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
	request := testRequest("cht_1", testUser("hello"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.DeliveryInbox = inbox
	var events EventBuffer
	completion, err := rt.ExecuteTurn(context.Background(), request, &events)
	if !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatalf("ExecuteTurn() error = %v, want privacy boundary failure", err)
	}
	if completion.Status != StatusFailed {
		t.Fatalf("completion status = %s, want failed", completion.Status)
	}
	if calls := provider.Calls(); len(calls) != 0 {
		t.Fatalf("provider calls = %d, want 0 (model work must not run when the initial drain fails)", len(calls))
	}
	failedEvent, ok := lastEventOfType(events.Events(), EventTurnFailed)
	if !ok || failedEvent.Payload["code"] != "pii_protection_failed" {
		t.Fatalf("terminal event = %+v, want pii_protection_failed", failedEvent)
	}
}
