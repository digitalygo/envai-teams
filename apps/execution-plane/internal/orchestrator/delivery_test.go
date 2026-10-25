package orchestrator

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

func TestDeliveryInboxDefaultCapacityAndInputCopy(t *testing.T) {
	q := NewDeliveryInbox(0)
	if q.capacity != DefaultDeliveryInboxCapacity {
		t.Fatalf("capacity = %d, want %d", q.capacity, DefaultDeliveryInboxCapacity)
	}
	turnID := NewCompletionID()
	expectedTurnID := turnID
	event := NewEvent("cron.triggered", &AgentRef{InstanceID: "agent", Name: "name"}, map[string]any{
		"turn_id": turnID,
		"nested":  map[string]any{"value": "original"},
	})
	event.TurnID = &turnID
	input := SyntheticInput{Content: "prompt", Event: &event}
	if err := q.Admit(context.Background(), input, nil, nil); err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	event.Agent.Name = "changed"
	event.Payload["nested"].(map[string]any)["value"] = "changed"
	*event.TurnID = "changed"
	cloned := q.Drain()
	if len(cloned) != 1 || cloned[0].Event == nil || cloned[0].Event.Agent.Name != "name" || cloned[0].Event.Payload["nested"].(map[string]any)["value"] != "original" || *cloned[0].Event.TurnID != expectedTurnID {
		t.Fatalf("admitted input shares event state: %+v", cloned)
	}
}

func TestCloneMessagesCopiesFilesAndToolCalls(t *testing.T) {
	messages := []Message{{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_1", Name: "tool", Arguments: "{}"}}, Files: []attachments.NativeFile{{AttachmentID: "file_1", Name: "source.txt"}}}}
	cloned := cloneMessages(messages)
	messages[0].ToolCalls[0].Name = "changed"
	messages[0].Files[0].Name = "changed.txt"
	if cloned[0].ToolCalls[0].Name != "tool" || cloned[0].Files[0].Name != "source.txt" {
		t.Fatalf("cloned rich message changed with source: %+v", cloned[0])
	}
	cloned[0].ToolCalls[0].Arguments = `{"changed":true}`
	cloned[0].Files[0].Name = "clone.txt"
	if messages[0].ToolCalls[0].Arguments != "{}" || messages[0].Files[0].Name != "changed.txt" {
		t.Fatalf("source rich message changed with clone: %+v", messages[0])
	}
}

func TestNilDeliveryInboxMethods(t *testing.T) {
	var inbox *DeliveryInbox
	if err := inbox.Admit(context.Background(), SyntheticInput{Content: "late"}, nil, nil); !errors.Is(err, ErrDeliveryInboxClosed) {
		t.Fatalf("nil Admit() error = %v, want closed", err)
	}
	if inbox.Drain() != nil || inbox.Wake() != nil || inbox.DrainedInputCount() != 0 {
		t.Fatal("nil inbox exposed values")
	}
	if inputs, sealed := inbox.SealIfEmpty(); len(inputs) != 0 || !sealed {
		t.Fatalf("nil SealIfEmpty() = %v, %v", inputs, sealed)
	}
	inbox.Close()
}

func TestDeliveryInboxDrainedInputCountIsMonotonic(t *testing.T) {
	q := NewDeliveryInbox(3)
	if q.DrainedInputCount() != 0 {
		t.Fatalf("initial drained input count = %d, want 0", q.DrainedInputCount())
	}
	for _, content := range []string{"first", "second"} {
		if err := q.Admit(context.Background(), SyntheticInput{Content: content}, nil, nil); err != nil {
			t.Fatalf("Admit(%q) error = %v", content, err)
		}
	}
	if got := len(q.Drain()); got != 2 || q.DrainedInputCount() != 2 {
		t.Fatalf("Drain() count=%d drained=%d, want 2 each", got, q.DrainedInputCount())
	}
	if got := len(q.Drain()); got != 0 || q.DrainedInputCount() != 2 {
		t.Fatalf("empty Drain() count=%d drained=%d, want 0/2", got, q.DrainedInputCount())
	}
	if err := q.Admit(context.Background(), SyntheticInput{Content: "third"}, nil, nil); err != nil {
		t.Fatalf("Admit(third) error = %v", err)
	}
	inputs, sealed := q.SealIfEmpty()
	if sealed || len(inputs) != 1 || q.DrainedInputCount() != 3 {
		t.Fatalf("first SealIfEmpty() = %v, %v, drained=%d, want one input, open, 3", inputs, sealed, q.DrainedInputCount())
	}
	inputs, sealed = q.SealIfEmpty()
	if !sealed || len(inputs) != 0 || q.DrainedInputCount() != 3 {
		t.Fatalf("second SealIfEmpty() = %v, %v, drained=%d, want empty, sealed, 3", inputs, sealed, q.DrainedInputCount())
	}
}

func TestDeliveryInboxFailureCapacityAndContext(t *testing.T) {
	q := NewDeliveryInbox(1)
	boom := errors.New("admission failed")
	var accepted atomic.Int32
	admissionCalls := 0
	if err := q.Admit(context.Background(), SyntheticInput{Content: "rejected"}, func(context.Context) error {
		admissionCalls++
		return boom
	}, func(SyntheticInput) { accepted.Add(1) }); !errors.Is(err, boom) {
		t.Fatalf("Admit() error = %v, want %v", err, boom)
	}
	if len(q.Drain()) != 0 || accepted.Load() != 0 {
		t.Fatal("failed admission changed the queue or ran the accepted callback")
	}

	ctx := context.WithValue(context.Background(), deliveryContextKey{}, "preserved")
	if err := q.Admit(ctx, SyntheticInput{Content: "one"}, func(got context.Context) error {
		if got.Value(deliveryContextKey{}) != "preserved" {
			t.Errorf("callback context value = %v, want preserved", got.Value(deliveryContextKey{}))
		}
		admissionCalls++
		return nil
	}, func(SyntheticInput) { accepted.Add(1) }); err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	if err := q.Admit(context.Background(), SyntheticInput{Content: "two"}, func(context.Context) error {
		admissionCalls++
		return nil
	}, func(SyntheticInput) { accepted.Add(1) }); !errors.Is(err, ErrDeliveryInboxFull) {
		t.Fatalf("full Admit() error = %v, want ErrDeliveryInboxFull", err)
	}
	if admissionCalls != 2 || accepted.Load() != 1 {
		t.Fatalf("callback counts = admission %d, accepted %d, want 2 and 1", admissionCalls, accepted.Load())
	}
	if got := q.Drain(); len(got) != 1 || got[0].Content != "one" {
		t.Fatalf("Drain() = %+v, want one accepted input", got)
	}
}

type deliveryContextKey struct{}

func TestDeliveryInboxCloseCancelsInFlightAdmission(t *testing.T) {
	q := NewDeliveryInbox(1)
	entered := make(chan struct{})
	admitDone := make(chan error, 1)
	var accepted atomic.Int32
	go func() {
		admitDone <- q.Admit(context.Background(), SyntheticInput{Content: "late"}, func(ctx context.Context) error {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		}, func(SyntheticInput) { accepted.Add(1) })
	}()
	<-entered
	q.Close()
	if err := <-admitDone; !errors.Is(err, ErrDeliveryInboxClosed) {
		t.Fatalf("Admit() error = %v, want ErrDeliveryInboxClosed", err)
	}
	if accepted.Load() != 0 || len(q.Drain()) != 0 {
		t.Fatal("closed admission committed an input")
	}
	if err := q.Admit(context.Background(), SyntheticInput{Content: "after close"}, nil, nil); !errors.Is(err, ErrDeliveryInboxClosed) {
		t.Fatalf("post-close Admit() error = %v, want closed", err)
	}
}

func TestDeliveryInboxCommitsDurableAdmissionWhenCloseCancelsContext(t *testing.T) {
	q := NewDeliveryInbox(1)
	callbackEntered := make(chan struct{})
	admissionContextCancelled := make(chan struct{})
	admitDone := make(chan error, 1)
	closeDone := make(chan struct{})
	var durableWrites atomic.Int32
	var accepted atomic.Int32
	go func() {
		admitDone <- q.Admit(context.Background(), SyntheticInput{Content: "durable prompt"}, func(ctx context.Context) error {
			close(callbackEntered)
			<-ctx.Done()
			close(admissionContextCancelled)
			durableWrites.Add(1)
			return nil
		}, func(SyntheticInput) { accepted.Add(1) })
	}()
	select {
	case <-callbackEntered:
	case <-time.After(time.Second):
		t.Fatal("admission callback did not start")
	}
	go func() {
		q.Close()
		close(closeDone)
	}()
	select {
	case <-admissionContextCancelled:
	case <-time.After(time.Second):
		t.Fatal("close did not cancel the admission context")
	}
	if err := <-admitDone; err != nil {
		t.Fatalf("Admit() error = %v, want accepted durable admission", err)
	}
	select {
	case <-closeDone:
	case <-time.After(time.Second):
		t.Fatal("Close() did not finish after admission")
	}
	if durableWrites.Load() != 1 || accepted.Load() != 1 {
		t.Fatalf("durable writes=%d accepted callbacks=%d, want 1 each", durableWrites.Load(), accepted.Load())
	}
	inputs, sealed := q.SealIfEmpty()
	if sealed || len(inputs) != 1 || inputs[0].Content != "durable prompt" {
		t.Fatalf("first terminal drain = %v, %v, want accepted prompt and open flush", inputs, sealed)
	}
	inputs, sealed = q.SealIfEmpty()
	if !sealed || len(inputs) != 0 {
		t.Fatalf("terminal flush = %v, %v, want sealed empty inbox", inputs, sealed)
	}
}

func TestDeliveryInboxAdmissionWinsSealCollision(t *testing.T) {
	q := NewDeliveryInbox(2)
	entered := make(chan struct{})
	release := make(chan struct{})
	admitDone := make(chan error, 1)
	go func() {
		admitDone <- q.Admit(context.Background(), SyntheticInput{Content: "first"}, func(context.Context) error {
			close(entered)
			<-release
			return nil
		}, nil)
	}()
	<-entered
	sealStarted := make(chan struct{})
	sealDone := make(chan struct {
		inputs []SyntheticInput
		sealed bool
	}, 1)
	go func() {
		close(sealStarted)
		inputs, sealed := q.SealIfEmpty()
		sealDone <- struct {
			inputs []SyntheticInput
			sealed bool
		}{inputs: inputs, sealed: sealed}
	}()
	<-sealStarted
	close(release)
	if err := <-admitDone; err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	result := <-sealDone
	if result.sealed || len(result.inputs) != 1 || result.inputs[0].Content != "first" {
		t.Fatalf("SealIfEmpty() = %+v, want the accepted input and open gate", result)
	}
}

func TestDeliveryInboxSealDrainsAlreadyAcceptedInputsAfterClose(t *testing.T) {
	q := NewDeliveryInbox(1)
	if err := q.Admit(context.Background(), SyntheticInput{Content: "accepted"}, nil, nil); err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	q.Close()
	inputs, sealed := q.SealIfEmpty()
	if sealed || len(inputs) != 1 || inputs[0].Content != "accepted" {
		t.Fatalf("SealIfEmpty() = %v, %v, want accepted input and closed gate", inputs, sealed)
	}
	if inputs, sealed = q.SealIfEmpty(); !sealed || len(inputs) != 0 {
		t.Fatalf("second SealIfEmpty() = %v, %v, want empty closed gate", inputs, sealed)
	}
}

func TestDeliveryInboxSealWinsAdmissionCollision(t *testing.T) {
	q := NewDeliveryInbox(1)
	if inputs, sealed := q.SealIfEmpty(); !sealed || len(inputs) != 0 {
		t.Fatalf("SealIfEmpty() = %v, %v, want empty sealed inbox", inputs, sealed)
	}
	if inputs, sealed := q.SealIfEmpty(); !sealed || len(inputs) != 0 {
		t.Fatalf("second SealIfEmpty() = %v, %v, want closed inbox", inputs, sealed)
	}
	admissionCalls := 0
	acceptedCalls := 0
	err := q.Admit(context.Background(), SyntheticInput{Content: "late"}, func(context.Context) error {
		admissionCalls++
		return nil
	}, func(SyntheticInput) { acceptedCalls++ })
	if !errors.Is(err, ErrDeliveryInboxClosed) {
		t.Fatalf("Admit() error = %v, want ErrDeliveryInboxClosed", err)
	}
	if admissionCalls != 0 || acceptedCalls != 0 {
		t.Fatalf("late callback counts = %d/%d, want zero", admissionCalls, acceptedCalls)
	}
}

func TestRuntimeConsumesInputBeforeActiveRegistration(t *testing.T) {
	provider := newFakeProvider([]providerHandler{respond("completed")}, nil)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, provider)
	inbox := NewDeliveryInbox(1)
	req := testRequest("cht_start_window", testUser("initial"))
	req.DeliveryInbox = inbox
	result := make(chan turnResult, 1)
	rt.mu.Lock()
	go func() {
		completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
		result <- turnResult{completion: completion, err: err}
	}()
	if rt.active[req.ChatID] != nil {
		rt.mu.Unlock()
		t.Fatal("active turn registered while runtime map lock was held")
	}
	if err := inbox.Admit(context.Background(), SyntheticInput{Content: "before registration"}, nil, nil); err != nil {
		rt.mu.Unlock()
		t.Fatalf("Admit() error = %v", err)
	}
	rt.mu.Unlock()
	got := waitTurn(t, result)
	if got.err != nil || got.completion.Status != StatusSucceeded {
		t.Fatalf("ExecuteTurn() = %q, %v, want succeeded", got.completion.Status, got.err)
	}
	calls := provider.ParentCalls()
	if len(calls) != 1 {
		t.Fatalf("parent calls = %d, want 1", len(calls))
	}
	users := userMessages(calls[0])
	if len(users) != 2 || users[0].Content != "initial" || users[1].Content != "before registration" {
		t.Fatalf("provider user messages = %+v", users)
	}
}

func TestRuntimeConsumesEverySyntheticInputBeforeSuccessfulTerminal(t *testing.T) {
	release := make(chan struct{})
	provider := newFakeProvider([]providerHandler{block(release), respond("final answer")}, nil)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, provider)
	inbox := NewDeliveryInbox(3)
	req := testRequest("cht_delivery", testUser("initial"))
	req.DeliveryInbox = inbox
	buf := &EventBuffer{}
	result := make(chan turnResult, 1)
	go func() {
		completion, err := rt.ExecuteTurn(context.Background(), req, buf)
		result <- turnResult{completion: completion, err: err}
	}()
	waitForCalls(t, provider, 1)
	for _, content := range []string{"synthetic one", "synthetic two"} {
		if err := inbox.Admit(context.Background(), SyntheticInput{Content: content}, nil, nil); err != nil {
			t.Fatalf("Admit(%q) error = %v", content, err)
		}
	}
	close(release)
	got := waitTurn(t, result)
	if got.err != nil || got.completion.Status != StatusSucceeded {
		t.Fatalf("ExecuteTurn() = %q, %v, want succeeded", got.completion.Status, got.err)
	}
	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatalf("parent calls = %d, want 2", len(calls))
	}
	firstUsers := userMessages(calls[0])
	if len(firstUsers) != 1 || firstUsers[0].Content != "initial" {
		t.Fatalf("in-flight provider request changed after admission: %+v", firstUsers)
	}
	users := userMessages(calls[1])
	want := []string{"initial", "synthetic one", "synthetic two"}
	if len(users) != len(want) {
		t.Fatalf("second-call user messages = %+v, want %v", users, want)
	}
	for i, expected := range want {
		if users[i].Content != expected || users[i].Role != "user" {
			t.Errorf("second-call user[%d] = %+v, want role=user content=%q", i, users[i], expected)
		}
	}
	events := buf.Events()
	if len(eventsOfType(events, EventTurnStarted)) != 1 || len(eventsOfType(events, EventTurnCompleted)) != 1 || len(eventsOfType(events, EventTurnFailed)) != 0 {
		t.Fatalf("turn lifecycle counts = start %d, completed %d, failed %d", len(eventsOfType(events, EventTurnStarted)), len(eventsOfType(events, EventTurnCompleted)), len(eventsOfType(events, EventTurnFailed)))
	}
	if events[len(events)-1].Type != EventTurnCompleted {
		t.Fatalf("last event = %q, want turn.completed", events[len(events)-1].Type)
	}
	if err := inbox.Admit(context.Background(), SyntheticInput{Content: "after terminal"}, nil, nil); !errors.Is(err, ErrDeliveryInboxClosed) {
		t.Fatalf("post-terminal Admit() error = %v, want ErrDeliveryInboxClosed", err)
	}
}

func TestRuntimeAdmissionWinsFinalizationWhileCallbackIsPaused(t *testing.T) {
	releaseProvider := make(chan struct{})
	provider := newFakeProvider([]providerHandler{block(releaseProvider), respond("second answer")}, nil)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, provider)
	inbox := NewDeliveryInbox(1)
	req := testRequest("cht_collision", testUser("initial"))
	req.DeliveryInbox = inbox
	result := make(chan turnResult, 1)
	go func() {
		completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
		result <- turnResult{completion: completion, err: err}
	}()
	waitForCalls(t, provider, 1)
	callbackEntered := make(chan struct{})
	releaseAdmission := make(chan struct{})
	admitDone := make(chan error, 1)
	go func() {
		admitDone <- inbox.Admit(context.Background(), SyntheticInput{Content: "racing input"}, func(context.Context) error {
			close(callbackEntered)
			<-releaseAdmission
			return nil
		}, nil)
	}()
	<-callbackEntered
	close(releaseProvider)
	close(releaseAdmission)
	if err := <-admitDone; err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	got := waitTurn(t, result)
	if got.err != nil || got.completion.Status != StatusSucceeded {
		t.Fatalf("ExecuteTurn() = %q, %v, want succeeded", got.completion.Status, got.err)
	}
	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatalf("parent calls = %d, want 2", len(calls))
	}
	users := userMessages(calls[1])
	if len(users) != 2 || users[1].Content != "racing input" {
		t.Fatalf("second-call user messages = %+v, want racing input", users)
	}
}

func TestRuntimeClosesInboxAfterProviderFailureAndCancellation(t *testing.T) {
	t.Run("provider failure", func(t *testing.T) {
		boom := errors.New("provider unavailable")
		inbox := NewDeliveryInbox(1)
		provider := newFakeProvider([]providerHandler{respondErr(boom)}, nil)
		rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, provider)
		req := testRequest("cht_provider_failure", testUser("initial"))
		req.DeliveryInbox = inbox
		buf := &EventBuffer{}
		completion, err := rt.ExecuteTurn(context.Background(), req, buf)
		if !errors.Is(err, boom) || completion.Status != StatusFailed {
			t.Fatalf("ExecuteTurn() = %q, %v, want failed provider error", completion.Status, err)
		}
		callbacks := 0
		if err := inbox.Admit(context.Background(), SyntheticInput{Content: "late"}, func(context.Context) error {
			callbacks++
			return nil
		}, nil); !errors.Is(err, ErrDeliveryInboxClosed) {
			t.Fatalf("post-failure Admit() error = %v, want closed", err)
		}
		if callbacks != 0 || len(eventsOfType(buf.Events(), EventTurnFailed)) != 1 {
			t.Fatalf("post-failure callbacks=%d events=%+v", callbacks, buf.Events())
		}
	})

	t.Run("cancellation", func(t *testing.T) {
		release := make(chan struct{})
		inbox := NewDeliveryInbox(1)
		provider := newFakeProvider([]providerHandler{block(release)}, nil)
		rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, provider)
		req := testRequest("cht_provider_cancel", testUser("initial"))
		req.DeliveryInbox = inbox
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		buf := &EventBuffer{}
		result := make(chan turnResult, 1)
		go func() {
			completion, err := rt.ExecuteTurn(ctx, req, buf)
			result <- turnResult{completion: completion, err: err}
		}()
		waitForCalls(t, provider, 1)
		cancel()
		got := waitTurn(t, result)
		if got.err != nil || got.completion.Status != StatusCanceled {
			t.Fatalf("ExecuteTurn() = %q, %v, want canceled", got.completion.Status, got.err)
		}
		if len(eventsOfType(buf.Events(), EventTurnCancelled)) != 1 {
			t.Fatalf("turn.cancelled count = %d, want 1", len(eventsOfType(buf.Events(), EventTurnCancelled)))
		}
		if err := inbox.Admit(context.Background(), SyntheticInput{Content: "late"}, nil, nil); !errors.Is(err, ErrDeliveryInboxClosed) {
			t.Fatalf("post-cancel Admit() error = %v, want closed", err)
		}
	})
}

func TestRuntimeSyntheticDeliveryCoexistsWithBackgroundInjection(t *testing.T) {
	childEntered := make(chan struct{})
	childRelease := make(chan struct{})
	var enteredOnce sync.Once
	child := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		enteredOnce.Do(func() { close(childEntered) })
		select {
		case <-childRelease:
			return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "child done"}, Model: call.model}, nil
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		}
	}
	provider := newFakeProvider([]providerHandler{
		respond("", delegateCall("call_bg_delivery", "background work", "do work", "worker", "", true)),
		respond("parent waiting"),
		respond("synthetic handled"),
		respond("background handled"),
	}, []providerHandler{child})
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("worker", nil))}, provider)
	inbox := NewDeliveryInbox(2)
	req := testRequest("cht_background_delivery", testUser("initial"))
	req.DeliveryInbox = inbox
	result := make(chan turnResult, 1)
	go func() {
		completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
		result <- turnResult{completion: completion, err: err}
	}()
	<-childEntered
	waitForParentCalls(t, provider, 2)
	if err := inbox.Admit(context.Background(), SyntheticInput{Content: "while background runs"}, nil, nil); err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	waitForParentCalls(t, provider, 3)
	parentCalls := provider.ParentCalls()
	users := userMessages(parentCalls[2])
	found := false
	for _, message := range users {
		if message.Content == "while background runs" {
			found = true
		}
	}
	if !found {
		t.Fatalf("synthetic input missing from parent call: %+v", users)
	}
	close(childRelease)
	waitForParentCalls(t, provider, 4)
	got := waitTurn(t, result)
	if got.err != nil || got.completion.Status != StatusSucceeded {
		t.Fatalf("ExecuteTurn() = %q, %v, want succeeded", got.completion.Status, got.err)
	}
	parentCalls = provider.ParentCalls()
	if !stringsContain(userMessages(parentCalls[3]), "state=\"completed\"") {
		t.Fatalf("background notification missing from parent call: %+v", userMessages(parentCalls[3]))
	}
}

func waitForParentCalls(t *testing.T, provider *fakeProvider, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if len(provider.ParentCalls()) >= n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("parent call count = %d, want at least %d", len(provider.ParentCalls()), n)
}

func stringsContain(messages []Message, content string) bool {
	for _, message := range messages {
		if message.Role == "user" && strings.Contains(message.Content, content) {
			return true
		}
	}
	return false
}
