package atp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type funcProvider struct {
	fn func(call providerCall) (orchestrator.ProviderResponse, error)
}

func (p *funcProvider) Chat(_ context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	return p.fn(providerCall{
		model:    model,
		messages: append([]orchestrator.Message(nil), messages...),
		tools:    append([]orchestrator.Tool(nil), tools...),
	})
}

func terminalCount(evs []orchestrator.Event) int {
	count := 0
	for _, e := range evs {
		switch e.Type {
		case orchestrator.EventTurnCompleted, orchestrator.EventTurnCancelled, orchestrator.EventTurnFailed:
			count++
		}
	}
	return count
}

func TestEarlyResolutionFailureStillStartsAndTerminates(t *testing.T) {
	t.Parallel()

	provider := &testProvider{parent: respondText("never"), child: respondText("never")}
	h := newHarness(t, provider, nil)
	h.resolver.teamErr = errors.New("team resolution down")

	h.start(t, "x")
	terminal := waitTerminal(t, h.chat, 1)
	events := h.chat.Replay(0)
	if len(events) != 2 {
		t.Fatalf("event count = %d, want 2 (turn.started, turn.failed)", len(events))
	}
	if events[0].Type != orchestrator.EventTurnStarted {
		t.Errorf("first event = %q, want turn.started", events[0].Type)
	}
	if terminal.Type != orchestrator.EventTurnFailed || terminal.Payload["code"] != "team_resolution_failed" {
		t.Errorf("terminal = %+v, want turn.failed team_resolution_failed", terminal.Payload)
	}
	validateEvents(t, events)
}

func TestModelResolutionFailureStillStartsAndTerminates(t *testing.T) {
	t.Parallel()

	provider := &testProvider{parent: respondText("never"), child: respondText("never")}
	h := newHarness(t, provider, nil)
	h.resolver.modelErr = errors.New("model resolution down")

	h.start(t, "x")
	terminal := waitTerminal(t, h.chat, 1)
	events := h.chat.Replay(0)
	if len(events) != 2 || events[0].Type != orchestrator.EventTurnStarted {
		t.Fatalf("events = %+v, want [turn.started turn.failed]", events)
	}
	if terminal.Payload["code"] != "model_resolution_failed" {
		t.Errorf("terminal code = %v, want model_resolution_failed", terminal.Payload["code"])
	}
	validateEvents(t, events)
}

func TestEveryStartedAgentClosesExactlyOnce(t *testing.T) {
	t.Parallel()

	var first sync.Once
	parent := func(call providerCall) (orchestrator.ProviderResponse, error) {
		var issue bool
		first.Do(func() { issue = true })
		if !issue {
			return respondText("final")(call)
		}
		return respondToolCalls(
			delegateToolCall("fg", "Foreground", "run", "researcher", false),
			delegateToolCall("bg", "Background", "run", "researcher", true),
		)(call)
	}
	child := func(call providerCall) (orchestrator.ProviderResponse, error) {
		return respondText("child result")(call)
	}
	provider := &testProvider{parent: parent, child: child}
	h := newHarness(t, provider, nil)
	h.start(t, "delega")
	terminal := waitTerminal(t, h.chat, 1)

	waitForType(t, h.chat, "task.completed")
	waitForType(t, h.chat, "chat.delivery.delivered")
	wake := waitTerminal(t, h.chat, 2)
	rawEvents := h.chat.Replay(0)
	validateEvents(t, rawEvents)
	if wake.TurnID == nil || terminal.TurnID == nil || *wake.TurnID == *terminal.TurnID {
		t.Fatal("native completion did not wake a distinct turn")
	}
	events := originatingAgentEvents(t, rawEvents, *terminal.TurnID)

	startedByInstance := make(map[string]int)
	for _, e := range eventsOfType(events, orchestrator.EventAgentStarted) {
		if e.Agent == nil {
			t.Fatal("agent.started without agent")
		}
		startedByInstance[e.Agent.InstanceID]++
	}
	textDoneIndex := make(map[string]int)
	for i, e := range events {
		if e.Type == orchestrator.EventAgentTextDone && e.Agent != nil {
			textDoneIndex[e.Agent.InstanceID] = i
		}
	}
	doneByInstance := make(map[string]int)
	doneIndex := make(map[string]int)
	doneStatus := make(map[string]any)
	for i, e := range events {
		if e.Type != orchestrator.EventAgentDone || e.Agent == nil {
			continue
		}
		doneByInstance[e.Agent.InstanceID]++
		doneIndex[e.Agent.InstanceID] = i
		doneStatus[e.Agent.InstanceID] = e.Payload["status"]
	}
	if len(startedByInstance) != 3 {
		t.Fatalf("started instance count = %d, want 3 (root + two children)", len(startedByInstance))
	}
	for instance, count := range startedByInstance {
		if count != 1 {
			t.Errorf("instance %s started %d times, want exactly 1", instance, count)
		}
		if doneByInstance[instance] != 1 {
			t.Errorf("instance %s done count = %d, want exactly 1", instance, doneByInstance[instance])
		}
		if doneStatus[instance] != "completed" {
			t.Errorf("instance %s done status = %v, want completed", instance, doneStatus[instance])
		}
		if idx, ok := textDoneIndex[instance]; !ok || idx > doneIndex[instance] {
			t.Errorf("instance %s text.done index = %d, want a text.done before done at %d", instance, idx, doneIndex[instance])
		}
	}
	if len(doneByInstance) != len(startedByInstance) {
		t.Errorf("done instance count = %d, want %d", len(doneByInstance), len(startedByInstance))
	}
	if terminal.Type != orchestrator.EventTurnCompleted {
		t.Fatalf("terminal = %q, want turn.completed", terminal.Type)
	}
	assertTurnEndsAt(t, rawEvents, terminal)
	if len(eventsOfType(rawEvents, "chat.delivery.delivered")) != 1 {
		t.Fatal("background completion must be delivered once")
	}
	if terminalCount(events) != 1 {
		t.Errorf("terminal count = %d, want 1", terminalCount(events))
	}
}

func TestChildDonePrecedesRootDonePrecedesTerminal(t *testing.T) {
	t.Parallel()

	var first sync.Once
	parent := func(call providerCall) (orchestrator.ProviderResponse, error) {
		var issue bool
		first.Do(func() { issue = true })
		if !issue {
			return respondText("final")(call)
		}
		return respondToolCalls(delegateToolCall("fg", "Foreground", "run", "researcher", false))(call)
	}
	provider := &testProvider{parent: parent, child: respondText("child result")}
	h := newHarness(t, provider, nil)
	h.start(t, "delega")
	waitTerminal(t, h.chat, 1)

	events := h.chat.Replay(0)
	childIndex, rootIndex, terminalIndex := -1, -1, -1
	for i, e := range events {
		switch {
		case e.Type == orchestrator.EventAgentDone && e.Agent != nil && e.Agent.ParentID != "":
			childIndex = i
		case e.Type == orchestrator.EventAgentDone && e.Agent != nil:
			rootIndex = i
		case e.Type == orchestrator.EventTurnCompleted:
			terminalIndex = i
		}
	}
	if childIndex < 0 || rootIndex < 0 || terminalIndex < 0 {
		t.Fatalf("indices child=%d root=%d terminal=%d, want all set", childIndex, rootIndex, terminalIndex)
	}
	if childIndex >= rootIndex || rootIndex >= terminalIndex {
		t.Errorf("ordering child=%d root=%d terminal=%d, want child < root < terminal", childIndex, rootIndex, terminalIndex)
	}
}

func TestSuccessfulAgentEmitsTextDoneBeforeDone(t *testing.T) {
	t.Parallel()

	provider := &testProvider{parent: respondText("risposta"), child: respondText("child")}
	h := newHarness(t, &streamingTestProvider{provider}, nil)
	h.start(t, "Ciao")
	waitTerminal(t, h.chat, 1)

	events := h.chat.Replay(0)
	textDone, rootDone := -1, -1
	rootInstance := ""
	for _, e := range eventsOfType(events, orchestrator.EventAgentStarted) {
		if e.Agent != nil && e.Agent.ParentID == "" {
			rootInstance = e.Agent.InstanceID
		}
	}
	for i, e := range events {
		if e.Type == orchestrator.EventAgentTextDone {
			textDone = i
		}
		if e.Type == orchestrator.EventAgentDone && e.Agent != nil && e.Agent.InstanceID == rootInstance {
			rootDone = i
		}
	}
	if textDone < 0 || rootDone < 0 || textDone >= rootDone {
		t.Errorf("text.done index=%d root done index=%d, want text.done first", textDone, rootDone)
	}
}

func TestFreshRootInstancePerTurn(t *testing.T) {
	t.Parallel()

	provider := &testProvider{parent: respondText("ok"), child: respondText("child")}
	h := newHarness(t, provider, nil)
	h.start(t, "Prima")
	terminal1 := waitTerminal(t, h.chat, 1)
	h.start(t, "Seconda")
	terminal2 := waitTerminal(t, h.chat, 2)

	events := h.chat.Replay(0)
	instances := make([]string, 0, 2)
	for _, e := range eventsOfType(events, orchestrator.EventAgentStarted) {
		if e.Agent != nil {
			instances = append(instances, e.Agent.InstanceID)
		}
	}
	if len(instances) != 2 || instances[0] == instances[1] {
		t.Fatalf("root instances = %v, want two distinct ag_ ids", instances)
	}
	if terminal1.TurnID == nil || terminal2.TurnID == nil || *terminal1.TurnID == *terminal2.TurnID {
		t.Fatalf("turn ids = %v and %v, want distinct", terminal1.TurnID, terminal2.TurnID)
	}
	for _, e := range events {
		if e.TurnID == nil {
			t.Errorf("event %s has nil turn_id", e.Type)
		}
	}
}

func TestUsageAttributionSeparatesRootChildAndTurn(t *testing.T) {
	// Exercise cost attribution with operator-configured nonzero tool pricing.
	t.Setenv("TOOL_CALL_USD", "0.001")

	var first sync.Once
	parent := func(call providerCall) (orchestrator.ProviderResponse, error) {
		var issue bool
		first.Do(func() { issue = true })
		if !issue {
			return respondText("final")(call)
		}
		return respondToolCalls(delegateToolCall("fg", "Foreground", "run", "researcher", false))(call)
	}
	child := func(call providerCall) (orchestrator.ProviderResponse, error) {
		for _, m := range call.messages {
			if m.Role == "tool" {
				return respondText("child result")(call)
			}
		}
		return respondToolCalls(orchestrator.ToolCall{ID: "read_1", Name: "read", Arguments: `{"path":"/MEMORY.md"}`})(call)
	}
	provider := &testProvider{parent: parent, child: child}
	h := newHarness(t, provider, nil)
	h.start(t, "delega")
	terminal := waitTerminal(t, h.chat, 1)
	events := h.chat.Replay(0)
	validateEvents(t, events)

	usageField := func(e orchestrator.Event, field string) int64 {
		t.Helper()
		usage, ok := e.Payload["usage"].(map[string]any)
		if !ok {
			t.Fatalf("event %s usage = %v, want object", e.Type, e.Payload["usage"])
		}
		return int64(toInt(usage[field]))
	}

	var rootDone, childDone orchestrator.Event
	for _, e := range eventsOfType(events, orchestrator.EventAgentDone) {
		if e.Agent != nil && e.Agent.ParentID != "" {
			childDone = e
		} else {
			rootDone = e
		}
	}
	rootInput := usageField(rootDone, "input_tokens")
	rootOutput := usageField(rootDone, "output_tokens")
	childInput := usageField(childDone, "input_tokens")
	childOutput := usageField(childDone, "output_tokens")
	turnInput := usageField(terminal, "input_tokens")
	turnOutput := usageField(terminal, "output_tokens")

	if rootInput == 0 || childInput == 0 {
		t.Fatalf("usage not observed: root=%d child=%d", rootInput, childInput)
	}
	if turnInput != rootInput+childInput || turnOutput != rootOutput+childOutput {
		t.Errorf("terminal usage = %d/%d, want root+child = %d/%d", turnInput, turnOutput, rootInput+childInput, rootOutput+childOutput)
	}
	rootCost, _ := rootDone.Payload["usage"].(map[string]any)["cost_usd"].(float64)
	childCost, _ := childDone.Payload["usage"].(map[string]any)["cost_usd"].(float64)
	if childCost <= rootCost {
		t.Errorf("child cost = %v, root cost = %v; want the child tool call priced in the child done", childCost, rootCost)
	}
	if got := usageField(childDone, "tool_calls"); got != 1 {
		t.Errorf("child done tool_calls = %d, want 1", got)
	}
	if got := usageField(rootDone, "tool_calls"); got != 0 {
		t.Errorf("root done tool_calls = %d, want 0 (delegation is not a tool count)", got)
	}

	chatUsage, ok := terminal.Payload["chat_usage"].(map[string]any)
	if !ok {
		t.Fatalf("chat_usage = %v, want object", terminal.Payload["chat_usage"])
	}
	if got, want := toInt(chatUsage["duration_ms"]), toInt(terminal.Payload["usage"].(map[string]any)["duration_ms"]); got != want {
		t.Errorf("chat duration = %d, want the single terminal turn duration %d", got, want)
	}
}

func TestChatDurationSumsTurnDurations(t *testing.T) {
	t.Parallel()

	provider := &testProvider{parent: respondText("ok"), child: respondText("child")}
	h := newHarness(t, provider, nil)
	h.start(t, "Prima")
	waitTerminal(t, h.chat, 1)
	h.start(t, "Seconda")
	terminal := waitTerminal(t, h.chat, 2)

	events := h.chat.Replay(0)
	var turnDuration int64
	for _, e := range events {
		if terminalCount([]orchestrator.Event{e}) == 1 {
			if usage, ok := e.Payload["usage"].(map[string]any); ok {
				turnDuration += int64(toInt(usage["duration_ms"]))
			}
		}
	}
	chatUsage, ok := terminal.Payload["chat_usage"].(map[string]any)
	if !ok {
		t.Fatalf("chat_usage = %v, want object", terminal.Payload["chat_usage"])
	}
	if got := int64(toInt(chatUsage["duration_ms"])); got != turnDuration {
		t.Errorf("chat duration = %d, want the sum of terminal turn durations %d", got, turnDuration)
	}
}

func TestClientToolCountedInRootUsage(t *testing.T) {
	t.Parallel()

	var first sync.Once
	parent := func(call providerCall) (orchestrator.ProviderResponse, error) {
		var issue bool
		first.Do(func() { issue = true })
		if !issue {
			return respondText("final")(call)
		}
		return respondToolCalls(orchestrator.ToolCall{ID: "client_1", Name: "send_email", Arguments: `{"to":"a@b.c"}`})(call)
	}
	provider := &testProvider{parent: parent, child: respondText("child")}
	h := newHarness(t, provider, nil)
	h.start(t, "client tool")
	request := waitForType(t, h.chat, orchestrator.EventAgentToolRequest)
	callID, _ := request.Payload["call_id"].(string)
	if err := h.chat.ResolveClientTool(callID, `{"sent":true}`, false, "key_actor"); err != nil {
		t.Fatalf("ResolveClientTool() error = %v", err)
	}
	terminal := waitTerminal(t, h.chat, 1)
	events := h.chat.Replay(0)
	validateEvents(t, events)

	var rootDone orchestrator.Event
	for _, e := range eventsOfType(events, orchestrator.EventAgentDone) {
		if e.Agent != nil && e.Agent.ParentID == "" {
			rootDone = e
		}
	}
	usage := rootDone.Payload["usage"].(map[string]any)
	if got := toInt(usage["tool_calls"]); got != 1 {
		t.Errorf("root done tool_calls = %d, want 1 (client tool counted)", got)
	}
	if got := toInt(terminal.Payload["usage"].(map[string]any)["tool_calls"]); got != 1 {
		t.Errorf("terminal tool_calls = %d, want 1", got)
	}
}

func TestBackgroundCapacityAndQueueCloseEveryStartedAgent(t *testing.T) {
	t.Parallel()

	childRelease := make(chan struct{})
	batchDone := make(chan struct{})
	var once, batchOnce sync.Once
	capacityRejected := make(chan int, 1)
	parent := func(call providerCall) (orchestrator.ProviderResponse, error) {
		var issue bool
		once.Do(func() { issue = true })
		if !issue {
			batchOnce.Do(func() {
				rejected := 0
				for _, message := range call.messages {
					if message.Role == "tool" && strings.Contains(message.Content, "background capacity") {
						rejected++
					}
				}
				capacityRejected <- rejected
				close(batchDone)
			})
			select {
			case <-childRelease:
			case <-time.After(5 * time.Second):
			}
			return respondText("final")(call)
		}
		calls := make([]orchestrator.ToolCall, 0, 45)
		for i := 0; i < 45; i++ {
			calls = append(calls, delegateToolCall("bg_"+string(rune('a'+i%26))+string(rune('a'+i/26)), "Background", fmt.Sprintf("run %d", i), "researcher", true))
		}
		return respondToolCalls(calls...)(call)
	}
	child := func(call providerCall) (orchestrator.ProviderResponse, error) {
		<-childRelease
		return respondText("child result")(call)
	}
	provider := &testProvider{parent: parent, child: child}
	h := newHarness(t, provider, nil)
	h.start(t, "capacity")
	select {
	case <-batchDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the background submission batch never completed")
	}

	h.mgr.InterruptActiveTurns()
	close(childRelease)
	terminal := waitTerminal(t, h.chat, 1)

	waitEventCount(t, h.chat, "task.cancelled", 40)
	rawEvents := h.chat.Replay(0)
	validateEvents(t, rawEvents)
	if terminal.TurnID == nil {
		t.Fatal("parent terminal missing turn id")
	}
	events := originatingAgentEvents(t, rawEvents, *terminal.TurnID)
	startedByInstance := make(map[string]int)
	doneByInstance := make(map[string]int)
	for _, event := range events {
		if event.Agent == nil {
			continue
		}
		if event.Type == orchestrator.EventAgentStarted {
			startedByInstance[event.Agent.InstanceID]++
		}
		if event.Type == orchestrator.EventAgentDone {
			doneByInstance[event.Agent.InstanceID]++
		}
	}
	for instance, count := range startedByInstance {
		if count != 1 || doneByInstance[instance] != 1 {
			t.Errorf("agent %s started=%d done=%d", instance, count, doneByInstance[instance])
		}
	}
	if len(doneByInstance) != len(startedByInstance) {
		t.Fatal("done event for an agent that never started")
	}
	if got := <-capacityRejected; got != 5 {
		t.Errorf("capacity rejected tool results=%d, want5", got)
	}
	if len(eventsOfType(rawEvents, "task.started")) != 40 {
		t.Fatal("accepted task count must include8 running and32 queued")
	}
	if got := len(eventsOfType(rawEvents, "task.cancelled")); got != 40 {
		t.Errorf("cancelled task count=%d,want40", got)
	}
	if len(eventsOfType(rawEvents, "chat.delivery.queued")) != 0 {
		t.Fatal("cancelled tasks woke parent")
	}
	if terminal.Type != orchestrator.EventTurnFailed || terminal.Payload["code"] != "interrupted" {
		t.Errorf("terminal=%+v,want interrupted", terminal)
	}
	assertTurnEndsAt(t, rawEvents, terminal)
}

func TestUncooperativeProviderFinalizesWithinGrace(t *testing.T) {
	providerCalled := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	provider := &funcProvider{fn: func(call providerCall) (orchestrator.ProviderResponse, error) {
		var block bool
		once.Do(func() { block = true })
		if block {
			close(providerCalled)
			<-release
			return respondText("late")(call)
		}
		return respondText("ok")(call)
	}}
	h := newHarness(t, provider, nil)
	h.start(t, "BLOCK")
	<-providerCalled
	if err := h.chat.CancelTurn("key_actor"); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}

	started := time.Now()
	terminal := waitTerminal(t, h.chat, 1)
	elapsed := time.Since(started)
	if elapsed > orchestrator.FinalizationGrace+3*time.Second {
		t.Errorf("finalization took %v, want at most grace + 3s", elapsed)
	}
	if terminal.Type != orchestrator.EventTurnCancelled {
		t.Fatalf("terminal = %q, want turn.cancelled", terminal.Type)
	}
	events := h.chat.Replay(0)
	validateEvents(t, events)
	var rootDone orchestrator.Event
	for _, e := range eventsOfType(events, orchestrator.EventAgentDone) {
		if e.Agent != nil && e.Agent.ParentID == "" {
			rootDone = e
		}
	}
	if rootDone.Type != orchestrator.EventAgentDone || rootDone.Payload["status"] != "cancelled" {
		t.Fatalf("root agent.done = %+v, want cancelled", rootDone.Payload)
	}
	if rootDone.Seq >= terminal.Seq {
		t.Errorf("root done seq = %d, want before terminal seq %d", rootDone.Seq, terminal.Seq)
	}

	close(release)
	h.start(t, "seconda")
	second := waitTerminal(t, h.chat, 2)
	if second.Type != orchestrator.EventTurnCompleted {
		t.Fatalf("second terminal = %q, want turn.completed on a reused chat", second.Type)
	}
	if second.TurnID == nil || terminal.TurnID == nil || *second.TurnID == *terminal.TurnID {
		t.Errorf("turn ids = %v and %v, want distinct", terminal.TurnID, second.TurnID)
	}
}

func TestLateCallbacksCannotMutateAfterInterruptOrNewTurn(t *testing.T) {
	providerCalled := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	provider := &funcProvider{fn: func(call providerCall) (orchestrator.ProviderResponse, error) {
		if strings.Contains(lastUserContent(call), "BLOCK") {
			once.Do(func() { close(providerCalled) })
			<-release
			return respondText("late")(call)
		}
		return respondText("ok")(call)
	}}
	h := newHarness(t, provider, nil)
	h.start(t, "BLOCK")
	<-providerCalled

	h.mgr.InterruptActiveTurns()
	first := waitTerminal(t, h.chat, 1)
	if first.Payload["code"] != "interrupted" {
		t.Fatalf("first terminal = %+v, want interrupted", first.Payload)
	}
	seqAfterFirst := first.Seq
	countAfterFirst := len(h.chat.Replay(0))

	close(release)
	time.Sleep(100 * time.Millisecond)

	h.start(t, "seconda")
	second := waitTerminal(t, h.chat, 2)
	if second.Type != orchestrator.EventTurnCompleted {
		t.Fatalf("second terminal = %q, want turn.completed", second.Type)
	}

	events := h.chat.Replay(0)
	validateEvents(t, events)
	for _, e := range events {
		if e.Type == orchestrator.EventTurnCompleted && e.Seq <= seqAfterFirst {
			t.Errorf("old turn completed after interruption: seq %d", e.Seq)
		}
	}
	if countAfterFirst < 2 {
		t.Fatalf("event count after interrupt = %d, want at least turn.started + terminal", countAfterFirst)
	}
	newTurnEvents := 0
	for _, e := range events {
		if e.Type == orchestrator.EventTurnStarted && e.Seq > seqAfterFirst {
			newTurnEvents++
		}
	}
	if newTurnEvents != 1 {
		t.Errorf("new turn.started count = %d, want 1 on the reused chat", newTurnEvents)
	}
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

func originatingAgentEvents(t *testing.T, events []orchestrator.Event, turnID string) []orchestrator.Event {
	t.Helper()
	var result []orchestrator.Event
	for _, event := range events {
		if event.TurnID != nil && *event.TurnID == turnID {
			result = append(result, event)
			continue
		}
		if event.Type != "task.event" || event.Payload["origin_turn_id"] != turnID {
			continue
		}
		if event.TurnID != nil {
			t.Fatal("detached event must not target terminated origin turn")
		}
		eventType, ok := event.Payload["event_type"].(string)
		if !ok {
			t.Fatal("missing task event type")
		}
		payload, ok := event.Payload["event_payload"].(map[string]any)
		if !ok {
			t.Fatal("missing task event payload")
		}
		event.Type, event.Payload = eventType, payload
		result = append(result, event)
	}
	return result
}

func assertTurnEndsAt(t *testing.T, events []orchestrator.Event, terminal orchestrator.Event) {
	t.Helper()
	if terminal.TurnID == nil {
		t.Fatal("terminal missing turn id")
	}
	for _, event := range events {
		if event.TurnID != nil && *event.TurnID == *terminal.TurnID && event.Seq > terminal.Seq {
			t.Errorf("event %s after its turn terminal", event.Type)
		}
	}
}
