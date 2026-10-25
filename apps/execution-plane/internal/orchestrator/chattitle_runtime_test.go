package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

func TestExecuteTurnGeneratesInitialTitle(t *testing.T) {
	t.Parallel()

	log := []string{}
	events := []Event{}
	store := &fakeTitleStore{log: &log}
	provider := newFakeProvider([]providerHandler{respondUsage("Risposta normale", 10, 20)}, nil)
	provider.titleHandlers = []providerHandler{respondUsage("Titolo generato", 3, 2)}
	rt := newTitleRuntime(store, provider)

	sink := EventSinkFunc(func(_ context.Context, e Event) error {
		log = append(log, "emit:"+e.Type)
		events = append(events, e)
		return nil
	})
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Come ordino la mia libreria?")), sink)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	if store.current() != "Titolo generato" {
		t.Errorf("stored title = %q, want Titolo generato", store.current())
	}
	if got := store.setCalls(); len(got) != 1 || got[0] != "Titolo generato" {
		t.Errorf("store sets = %v, want [Titolo generato]", got)
	}

	titleCalls := provider.TitleCalls()
	if len(titleCalls) != 1 {
		t.Fatalf("title calls = %d, want 1", len(titleCalls))
	}
	call := titleCalls[0]
	if call.model != "orch-model" {
		t.Errorf("title model = %q, want orch-model", call.model)
	}
	if len(call.tools) != 0 {
		t.Errorf("title tools = %+v, want none", call.tools)
	}
	if len(call.messages) != 2 || call.messages[0].Content != chatTitleSystemPrompt || call.messages[1].Content != "Come ordino la mia libreria?" {
		t.Errorf("title messages = %+v, want title prompt + user input only", call.messages)
	}

	titleEvents := eventsOfType(events, EventChatTitleUpdated)
	if len(titleEvents) != 1 {
		t.Fatalf("chat.title.updated count = %d, want 1", len(titleEvents))
	}
	index := func(s string) int {
		for i, v := range log {
			if v == s {
				return i
			}
		}
		return -1
	}
	started, got := index("emit:"+EventAgentStarted), index("store.get")
	if started < 0 || got < started {
		t.Errorf("order agent.started=%d store.get=%d, want agent.started first", started, got)
	}
	if set := index("store.set:Titolo generato"); set < got {
		t.Errorf("order store.get=%d store.set=%d, want get before set", got, set)
	}
	if published := index("emit:" + EventChatTitleUpdated); published < index("store.set:Titolo generato") {
		t.Errorf("chat.title.updated published before the store write")
	}
	if delta := index("emit:" + EventAgentTextDelta); delta >= 0 && delta < index("emit:"+EventChatTitleUpdated) {
		t.Errorf("agent.text.delta at %d before chat.title.updated", delta)
	}

	if completion.Usage.PromptTokens != 13 || completion.Usage.CompletionTokens != 22 || completion.Usage.ToolCalls != 0 {
		t.Errorf("completion usage = %+v, want 13/22 with no tool calls", completion.Usage)
	}
	terminal, ok := lastEventOfType(events, EventTurnCompleted)
	if !ok {
		t.Fatal("no turn.completed")
	}
	usage, ok := terminal.Payload["usage"].(map[string]any)
	if !ok || usage["input_tokens"] != 13 || usage["output_tokens"] != 22 || usage["tool_calls"] != 0 {
		t.Errorf("terminal usage = %v, want 13/22/0", terminal.Payload["usage"])
	}
}

func TestExecuteTurnKeepsExistingTitleAcrossTurnsAndRuntimes(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{title: "Titolo esistente"}
	provider := newFakeProvider([]providerHandler{respondUsage("uno", 10, 20), respondUsage("due", 10, 20)}, nil)
	rt := newTitleRuntime(store, provider)

	for i, msg := range []string{"primo", "secondo"} {
		if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser(msg)), &EventBuffer{}); err != nil {
			t.Fatalf("turn %d error = %v", i+1, err)
		}
	}
	restarted := newTitleRuntime(store, newFakeProvider([]providerHandler{respondUsage("tre", 10, 20)}, nil))
	buf := &EventBuffer{}
	if _, err := restarted.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("terzo")), buf); err != nil {
		t.Fatalf("restarted turn error = %v", err)
	}
	if got := provider.TitleCalls(); len(got) != 0 {
		t.Errorf("title calls = %d, want 0 when the title exists", len(got))
	}
	if got := store.setCalls(); len(got) != 0 {
		t.Errorf("store sets = %v, want none", got)
	}
	if got := store.getCount(); got != 3 {
		t.Errorf("store gets = %d, want 3 (one per turn)", got)
	}
	if n := len(eventsOfType(buf.Events(), EventChatTitleUpdated)); n != 0 {
		t.Errorf("chat.title.updated count = %d, want 0", n)
	}
}

func TestExecuteTurnTitleFallbackCases(t *testing.T) {
	t.Parallel()

	userMessage := "Gestione delle fatture arretrate"
	cases := []struct {
		name    string
		handler providerHandler
		want    string
	}{
		{"provider error", respondErr(errors.New("title down")), expectedFallback(userMessage)},
		{"empty output", respondUsage("   ", 1, 1), expectedFallback(userMessage)},
		{"multiline normalized", respondUsage("prima\nseconda", 1, 1), "prima seconda"},
		{"invalid control", respondUsage("prima\x00seconda", 1, 1), expectedFallback(userMessage)},
		{"oversize output", respondUsage(strings.Repeat("a", 300), 1, 1), expectedFallback(userMessage)},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeTitleStore{}
			provider := newFakeProvider([]providerHandler{respondUsage("Risposta", 10, 20)}, nil)
			provider.titleHandlers = []providerHandler{tt.handler}
			rt := newTitleRuntime(store, provider)
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser(userMessage)), buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Status != StatusSucceeded {
				t.Errorf("status = %q, want succeeded", completion.Status)
			}
			if got := store.current(); got != tt.want {
				t.Errorf("stored title = %q, want fallback %q", got, tt.want)
			}
			titleEvents := eventsOfType(buf.Events(), EventChatTitleUpdated)
			if len(titleEvents) != 1 || titleEvents[0].Payload["title"] != tt.want {
				t.Errorf("title events = %+v, want fallback %q", titleEvents, tt.want)
			}
			if n := len(eventsOfType(buf.Events(), EventAgentTextDone)); n != 1 {
				t.Errorf("agent.text.done count = %d, want the normal response preserved", n)
			}
		})
	}

	t.Run("long unicode input truncated", func(t *testing.T) {
		t.Parallel()
		message := strings.Repeat("Riga di prova 😀 ", 10)
		store := &fakeTitleStore{}
		provider := newFakeProvider([]providerHandler{respondUsage("Risposta", 10, 20)}, nil)
		provider.titleHandlers = []providerHandler{respondUsage("", 1, 1)}
		rt := newTitleRuntime(store, provider)
		buf := &EventBuffer{}
		if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser(message)), buf); err != nil {
			t.Fatalf("ExecuteTurn() error = %v", err)
		}
		want := expectedFallback(message)
		if len([]rune(want)) > preferredChatTitleRunes {
			t.Fatalf("test expectation too long: %d", len([]rune(want)))
		}
		if got := store.current(); got != want {
			t.Errorf("stored title = %q, want %q", got, want)
		}
	})
}

func TestExecuteTurnTitleControlOnlyMessageFallsBackToDefault(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		handler providerHandler
	}{
		{"provider error", respondErr(errors.New("title down"))},
		{"empty output", respondUsage("  ", 1, 1)},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeTitleStore{}
			provider := newFakeProvider([]providerHandler{respondUsage("Risposta", 10, 20)}, nil)
			provider.titleHandlers = []providerHandler{tt.handler}
			rt := newTitleRuntime(store, provider)
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("\x00")), buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Status != StatusSucceeded {
				t.Errorf("status = %q, want succeeded", completion.Status)
			}
			if got := store.setCalls(); len(got) != 1 || got[0] != "Chat" {
				t.Errorf("store sets = %v, want [Chat]", got)
			}
			events := buf.Events()
			titles := eventsOfType(events, EventChatTitleUpdated)
			if len(titles) != 1 || titles[0].Payload["title"] != "Chat" {
				t.Errorf("title events = %+v, want one Chat title", titles)
			}
			titleIndex := eventIndex(events, EventChatTitleUpdated)
			responseIndex := eventIndex(events, EventAgentTextDelta)
			if titleIndex < 0 || responseIndex < 0 || titleIndex > responseIndex {
				t.Errorf("indices title=%d first response=%d, want the guaranteed title before the first response", titleIndex, responseIndex)
			}
		})
	}
}

func TestExecuteTurnTitleKnownUsageOnProviderError(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{}
	provider := newFakeProvider([]providerHandler{respondUsageCost("Risposta", 10, 20, 0.5)}, nil)
	provider.titleHandlers = []providerHandler{func(context.Context, providerCall) (ProviderResponse, error) {
		return ProviderResponse{PromptTokens: 5, CompletionTokens: 1, CostUSD: 0.02, Model: "m"}, errors.New("title provider down")
	}}
	rt := newTitleRuntime(store, provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Messaggio di prova")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Usage.PromptTokens != 15 || completion.Usage.CompletionTokens != 21 {
		t.Errorf("usage = %+v, want 15/21 including the failed title call usage", completion.Usage)
	}
	if got := completion.CostUSD; got < 0.519 || got > 0.521 {
		t.Errorf("cost = %v, want 0.52 including the failed title call cost", got)
	}
	titleEvents := eventsOfType(buf.Events(), EventChatTitleUpdated)
	if len(titleEvents) != 1 || titleEvents[0].Payload["title"] != "Messaggio di prova" {
		t.Errorf("title events = %+v, want the fallback", titleEvents)
	}
}

func TestExecuteTurnTitleProviderTimeoutFallback(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{}
	provider := newFakeProvider([]providerHandler{respondUsage("Risposta", 10, 20)}, nil)
	provider.titleHandlers = []providerHandler{func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
		<-ctx.Done()
		return ProviderResponse{}, ctx.Err()
	}}
	rt := newTitleRuntime(store, provider)
	rt.titleTimeout = 30 * time.Millisecond
	buf := &EventBuffer{}
	start := time.Now()
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Titolo dal timeout")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Errorf("status = %q, want succeeded with the fallback title", completion.Status)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("turn took %v, want the short title timeout to fire", elapsed)
	}
	if got := store.current(); got != "Titolo dal timeout" {
		t.Errorf("stored title = %q, want the fallback", got)
	}
}

func TestExecuteTurnTitleStoreFailuresFailsClosed(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		store *fakeTitleStore
	}{
		{"read error", &fakeTitleStore{getErr: errors.New("read down")}},
		{"read unknown chat", &fakeTitleStore{getErr: fmt.Errorf("%w: chat", ErrChatNotFound)}},
		{"write error", &fakeTitleStore{setErr: errors.New("write down")}},
		{"write unknown chat", &fakeTitleStore{setErr: fmt.Errorf("%w: chat", ErrChatNotFound)}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			provider := newFakeProvider([]providerHandler{respondUsage("mai", 10, 20)}, nil)
			provider.titleHandlers = []providerHandler{respondUsage("Titolo", 1, 1)}
			rt := newTitleRuntime(tt.store, provider)
			buf := &EventBuffer{}
			_, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
			if err == nil {
				t.Fatal("ExecuteTurn() error = nil, want title_update_failed")
			}
			events := buf.Events()
			terminal, ok := lastEventOfType(events, EventTurnFailed)
			if !ok {
				t.Fatalf("events = %+v, want a turn.failed terminal", events)
			}
			if terminal.Payload["code"] != "title_update_failed" {
				t.Errorf("terminal code = %v, want title_update_failed", terminal.Payload["code"])
			}
			if n := len(eventsOfType(events, EventAgentTextDelta)); n != 0 {
				t.Errorf("agent.text.delta count = %d, want none before the title failure", n)
			}
			if n := len(eventsOfType(events, EventChatTitleUpdated)); n != 0 {
				t.Errorf("chat.title.updated count = %d, want none", n)
			}
			if len(provider.ParentCalls()) != 0 {
				t.Errorf("parent provider calls = %d, want none", len(provider.ParentCalls()))
			}
		})
	}
}

func TestExecuteTurnTitleCancelDuringGeneration(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{}
	started := make(chan struct{})
	provider := newFakeProvider([]providerHandler{respondUsage("mai", 10, 20)}, nil)
	provider.titleHandlers = []providerHandler{func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
		close(started)
		<-ctx.Done()
		return ProviderResponse{}, ctx.Err()
	}}
	rt := newTitleRuntime(store, provider)
	buf := &EventBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Completion, 1)
	go func() {
		completion, _ := rt.ExecuteTurn(ctx, testRequest("cht_1", testUser("Ciao")), buf)
		done <- completion
	}()
	<-started
	cancel()
	var completion Completion
	select {
	case completion = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled turn never returned")
	}
	if completion.Status != StatusCanceled {
		t.Errorf("status = %q, want canceled", completion.Status)
	}
	if got := store.setCalls(); len(got) != 0 {
		t.Errorf("store sets = %v, want none after cancellation", got)
	}
	events := buf.Events()
	if n := len(eventsOfType(events, EventChatTitleUpdated)); n != 0 {
		t.Errorf("chat.title.updated count = %d, want none", n)
	}
	if _, ok := lastEventOfType(events, EventTurnCancelled); !ok {
		t.Errorf("events = %+v, want turn.cancelled last", events)
	}
}

func TestExecuteTurnTitleUncooperativeProviderNoLateMutation(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{}
	started := make(chan struct{})
	release := make(chan struct{})
	provider := newFakeProvider([]providerHandler{respondUsage("mai", 10, 20)}, nil)
	provider.titleHandlers = []providerHandler{func(context.Context, providerCall) (ProviderResponse, error) {
		close(started)
		<-release
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "Titolo tardivo"}, PromptTokens: 7, CompletionTokens: 3, CostUSD: 0.25}, nil
	}}
	rt := newTitleRuntime(store, provider)
	rt.finalizationGrace = 20 * time.Millisecond
	buf := &EventBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan Completion, 1)
	go func() {
		completion, _ := rt.ExecuteTurn(ctx, testRequest("cht_1", testUser("Ciao")), buf)
		done <- completion
	}()
	<-started
	cancel()
	at := activeTurnFor(t, rt, "cht_1")
	select {
	case <-at.lifecycle.done():
	case <-time.After(5 * time.Second):
		t.Fatal("watchdog never finalized the turn before the provider release")
	}
	terminal, ok := lastEventOfType(buf.Events(), EventTurnCancelled)
	if !ok {
		t.Fatalf("events = %+v, want the terminal emitted before the provider release", buf.Events())
	}
	frozen := at.lifecycle.resultSnapshot()
	close(release)
	var completion Completion
	select {
	case completion = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn never returned")
	}
	if completion.Status != StatusCanceled {
		t.Errorf("status = %q, want canceled", completion.Status)
	}
	if got := store.setCalls(); len(got) != 0 {
		t.Errorf("store sets = %v, want none after the late title", got)
	}
	if n := len(eventsOfType(buf.Events(), EventChatTitleUpdated)); n != 0 {
		t.Errorf("chat.title.updated count = %d, want no late event", n)
	}
	after := at.lifecycle.resultSnapshot()
	if after.Usage != frozen.Usage || after.CostUSD != frozen.CostUSD {
		t.Errorf("late provider mutated usage/cost: before=%+v/%v after=%+v/%v", frozen.Usage, frozen.CostUSD, after.Usage, after.CostUSD)
	}
	if frozen.Usage != (Usage{}) || frozen.CostUSD != 0 {
		t.Errorf("cancelled turn usage/cost = %+v/%v, want zero before the provider release", frozen.Usage, frozen.CostUSD)
	}
	usage, ok := terminal.Payload["usage"].(map[string]any)
	if !ok {
		t.Fatalf("terminal usage = %v, want a usage object", terminal.Payload["usage"])
	}
	if usage["input_tokens"] != 0 || usage["output_tokens"] != 0 || usage["tool_calls"] != 0 {
		t.Errorf("terminal usage = %v, want zero", usage)
	}
	if terminal.Payload["cost"] != nil || usage["cost_usd"] != nil || !frozen.CostUnknown {
		t.Errorf("in-flight provider cost must stay unknown: terminal=%v usage=%v", terminal.Payload["cost"], usage)
	}
}

func TestExecuteTurnTitleConcurrentSetWins(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{noChange: true}
	provider := newFakeProvider([]providerHandler{respondUsage("Risposta", 10, 20)}, nil)
	provider.titleHandlers = []providerHandler{respondUsage("Titolo generato", 1, 1)}
	rt := newTitleRuntime(store, provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Errorf("status = %q, want succeeded", completion.Status)
	}
	if n := len(eventsOfType(buf.Events(), EventChatTitleUpdated)); n != 0 {
		t.Errorf("chat.title.updated count = %d, want none when the store refuses the change", n)
	}
}

func TestExecuteTurnChatTitleToolRename(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{title: "Titolo esistente"}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, setTitleCall("call_1", "  Nuovo \n\ttitolo  ")),
		respondUsage("Fatto", 10, 20),
	}, nil)
	rt := newTitleRuntime(store, provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Rinomina")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got := provider.TitleCalls(); len(got) != 0 {
		t.Errorf("title generation calls = %d, want 0 with an existing title", len(got))
	}
	if got := store.setCalls(); len(got) != 1 || got[0] != "Nuovo titolo" {
		t.Errorf("store sets = %v, want [Nuovo titolo]", got)
	}
	if completion.Usage.ToolCalls != 1 {
		t.Errorf("tool_calls = %d, want 1", completion.Usage.ToolCalls)
	}

	events := buf.Events()
	starts := eventsOfType(events, EventAgentToolStart)
	completes := eventsOfType(events, EventAgentToolComplete)
	titles := eventsOfType(events, EventChatTitleUpdated)
	if len(starts) != 1 || len(completes) != 1 || len(titles) != 1 {
		t.Fatalf("start/complete/title counts = %d/%d/%d, want 1/1/1", len(starts), len(completes), len(titles))
	}
	start, complete := starts[0], completes[0]
	if start.Payload["tool_name"] != setChatTitleToolName || start.Payload["kind"] != ToolKindServer {
		t.Errorf("tool.start payload = %v, want set_chat_title kind server", start.Payload)
	}
	callID, _ := start.Payload["call_id"].(string)
	if !strings.HasPrefix(callID, "call_") {
		t.Errorf("call_id = %q, want the canonical call_ id", callID)
	}
	if complete.Payload["call_id"] != callID || complete.Payload["is_error"] != false {
		t.Errorf("tool.complete payload = %v, want matching call_id and no error", complete.Payload)
	}
	result, _ := complete.Payload["result"].(string)
	if !strings.Contains(result, `"changed":true`) || !strings.Contains(result, `"title":"Nuovo titolo"`) {
		t.Errorf("tool.complete result = %q, want changed true with the normalized title", result)
	}
	if titles[0].Agent != nil {
		t.Errorf("chat.title.updated agent = %+v, want null", titles[0].Agent)
	}
	if len(titles[0].Payload) != 1 || titles[0].Payload["title"] != "Nuovo titolo" {
		t.Errorf("chat.title.updated payload = %v, want exactly {title: Nuovo titolo}", titles[0].Payload)
	}
	index := func(typ string) int {
		for i, e := range events {
			if e.Type == typ {
				return i
			}
		}
		return -1
	}
	if index(EventAgentToolStart) >= index(EventChatTitleUpdated) || index(EventChatTitleUpdated) >= index(EventAgentToolComplete) {
		t.Errorf("event order = %+v, want start < chat.title.updated < complete", events)
	}

	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent calls = %d, want 2", len(parentCalls))
	}
	tools := toolMessages(parentCalls[1])
	if len(tools) != 1 || tools[0].ToolCallID != "call_1" || tools[0].Content != result {
		t.Errorf("tool message = %+v, want provider call id call_1 with the result %q", tools, result)
	}
}

func TestExecuteTurnChatTitleToolNoOpAndErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		args        string
		storeTitle  string
		wantError   string
		wantIsError bool
	}{
		{"no-op identical", `{"title":"Titolo"}`, "Titolo", "", false},
		{"missing title", `{}`, "Titolo", "invalid_args", true},
		{"non-string title", `{"title":7}`, "Titolo", "invalid_args", true},
		{"blank title", `{"title":"   "}`, "Titolo", "invalid_args", true},
		{"unknown argument", `{"title":"Ok","extra":1}`, "Titolo", "invalid_args", true},
		{"oversize title", `{"title":"` + strings.Repeat("a", 256) + `"}`, "Titolo", "invalid_args", true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeTitleStore{title: tt.storeTitle}
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 10, 20, ToolCall{ID: "call_1", Name: setChatTitleToolName, Arguments: tt.args}),
				respondUsage("Fatto", 10, 20),
			}, nil)
			rt := newTitleRuntime(store, provider)
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if completion.Usage.ToolCalls != 1 {
				t.Errorf("tool_calls = %d, want 1 even for a no-op or error", completion.Usage.ToolCalls)
			}
			completes := eventsOfType(buf.Events(), EventAgentToolComplete)
			if len(completes) != 1 {
				t.Fatalf("tool.complete count = %d, want 1", len(completes))
			}
			isErr, _ := completes[0].Payload["is_error"].(bool)
			if isErr != tt.wantIsError {
				t.Errorf("is_error = %v, want %v", isErr, tt.wantIsError)
			}
			result, _ := completes[0].Payload["result"].(string)
			if tt.wantError != "" && !strings.Contains(result, tt.wantError) {
				t.Errorf("result = %q, want code %q", result, tt.wantError)
			}
			n := len(eventsOfType(buf.Events(), EventChatTitleUpdated))
			if tt.wantIsError {
				if n != 0 {
					t.Errorf("chat.title.updated count = %d, want none on error", n)
				}
			} else {
				if n != 0 {
					t.Errorf("chat.title.updated count = %d, want none on the no-op", n)
				}
				if !strings.Contains(result, `"changed":false`) {
					t.Errorf("result = %q, want changed false", result)
				}
			}
		})
	}
}

func TestExecuteTurnChatTitleToolWithoutStore(t *testing.T) {
	t.Parallel()

	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, setTitleCall("call_1", "Titolo")),
		respondUsage("Fatto", 10, 20),
	}, nil)
	resolver := &fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "orch-model"}}
	rt := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	offered := false
	for _, tool := range provider.ParentCalls()[0].tools {
		if tool.Name == setChatTitleToolName {
			offered = true
		}
	}
	if !offered {
		t.Errorf("tools = %+v, want set_chat_title offered without a store", provider.ParentCalls()[0].tools)
	}
	completes := eventsOfType(buf.Events(), EventAgentToolComplete)
	if len(completes) != 1 {
		t.Fatalf("tool.complete count = %d, want 1", len(completes))
	}
	if completes[0].Payload["is_error"] != true {
		t.Errorf("is_error = %v, want true", completes[0].Payload["is_error"])
	}
	result, _ := completes[0].Payload["result"].(string)
	if !strings.Contains(result, "configuration_error") {
		t.Errorf("result = %q, want a structured configuration error", result)
	}
	if n := len(eventsOfType(buf.Events(), EventChatTitleUpdated)); n != 0 {
		t.Errorf("chat.title.updated count = %d, want none", n)
	}
	if completion.Usage.ToolCalls != 1 {
		t.Errorf("tool_calls = %d, want 1", completion.Usage.ToolCalls)
	}
}

func TestExecuteTurnChatTitleToolSequentialBatch(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{title: "Titolo esistente"}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20,
			setTitleCall("call_a", "Primo titolo"),
			setTitleCall("call_b", "Secondo titolo"),
		),
		respondUsage("Fatto", 10, 20),
	}, nil)
	rt := newTitleRuntime(store, provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got := store.setCalls(); len(got) != 2 || got[0] != "Primo titolo" || got[1] != "Secondo titolo" {
		t.Errorf("store sets = %v, want both titles in order", got)
	}
	events := buf.Events()
	starts := eventsOfType(events, EventAgentToolStart)
	completes := eventsOfType(events, EventAgentToolComplete)
	titles := eventsOfType(events, EventChatTitleUpdated)
	if len(starts) != 2 || len(completes) != 2 || len(titles) != 2 {
		t.Fatalf("start/complete/title counts = %d/%d/%d, want 2/2/2", len(starts), len(completes), len(titles))
	}
	if titles[0].Payload["title"] != "Primo titolo" || titles[1].Payload["title"] != "Secondo titolo" {
		t.Errorf("title events = %v / %v, want ordered titles", titles[0].Payload, titles[1].Payload)
	}
	callIDs := []string{starts[0].Payload["call_id"].(string), starts[1].Payload["call_id"].(string)}
	if callIDs[0] == callIDs[1] {
		t.Errorf("call ids = %v, want distinct ids per call", callIDs)
	}
	if completes[0].Payload["call_id"] != callIDs[0] || completes[1].Payload["call_id"] != callIDs[1] {
		t.Errorf("complete call ids = %v/%v, want %v", completes[0].Payload["call_id"], completes[1].Payload["call_id"], callIDs)
	}
	index := func(typ string, nth int) int {
		seen := 0
		for i, e := range events {
			if e.Type == typ {
				if seen == nth {
					return i
				}
				seen++
			}
		}
		return -1
	}
	if index(EventAgentToolStart, 0) >= index(EventChatTitleUpdated, 0) ||
		index(EventChatTitleUpdated, 0) >= index(EventAgentToolComplete, 0) ||
		index(EventAgentToolComplete, 0) >= index(EventAgentToolStart, 1) {
		t.Errorf("event order = %+v, want the two calls strictly sequential", events)
	}
	if completion.Usage.ToolCalls != 2 {
		t.Errorf("tool_calls = %d, want 2", completion.Usage.ToolCalls)
	}
}

func TestExecuteTurnChatTitleUsageCountedOnceWithCompletionRecord(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{}
	provider := newFakeProvider([]providerHandler{respondUsageCost("Risposta", 10, 20, 0.5)}, nil)
	provider.titleHandlers = []providerHandler{respondUsageCost("Titolo", 3, 2, 0.01)}
	rt := newTitleRuntime(store, provider)
	writer := &fakeWriter{}
	rt.SetWriter(writer)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Usage.PromptTokens != 13 || completion.Usage.CompletionTokens != 22 {
		t.Errorf("usage = %+v, want 13/22", completion.Usage)
	}
	if completion.Usage.ToolCalls != 0 {
		t.Errorf("tool_calls = %d, want 0 (the title call is not a tool call)", completion.Usage.ToolCalls)
	}
	if got := completion.CostUSD; got < 0.509 || got > 0.511 {
		t.Errorf("cost = %v, want 0.51", got)
	}
	if writer.WriteCount() != 1 {
		t.Errorf("completion writes = %d, want 1", writer.WriteCount())
	}
	record := writer.Last()
	if record == nil || record.Usage.PromptTokens != 13 || record.Usage.CompletionTokens != 22 {
		t.Errorf("record = %+v, want the aggregated 13/22 usage", record)
	}
}

func TestExecuteTurnChatTitleMixedBatchWithDelegation(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{title: "Titolo esistente"}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20,
			setTitleCall("call_t", "Titolo nuovo"),
			delegateCall("call_d", "Task", "fallo", "researcher", "", false),
		),
		respondUsage("Fatto", 10, 20),
	}, []providerHandler{respondUsage("child ok", 5, 5)})
	rt := newTitleRuntime(store, provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got := store.setCalls(); len(got) != 1 || got[0] != "Titolo nuovo" {
		t.Errorf("store sets = %v, want [Titolo nuovo]", got)
	}
	events := buf.Events()
	if n := len(eventsOfType(events, EventChatTitleUpdated)); n != 1 {
		t.Errorf("chat.title.updated count = %d, want 1", n)
	}
	if n := len(eventsOfType(events, EventAgentDelegated)); n != 1 {
		t.Errorf("agent.delegated count = %d, want 1", n)
	}
	if completion.Usage.ToolCalls != 1 {
		t.Errorf("tool_calls = %d, want 1 (only the title tool)", completion.Usage.ToolCalls)
	}
	if completion.Usage.PromptTokens != 25 || completion.Usage.CompletionTokens != 45 {
		t.Errorf("usage = %+v, want 25/45 (title + parent + child)", completion.Usage)
	}
	titleIndex := eventIndex(events, EventChatTitleUpdated)
	delegatedIndex := eventIndex(events, EventAgentDelegated)
	if titleIndex < 0 || delegatedIndex < 0 || titleIndex > delegatedIndex {
		t.Errorf("indices title=%d delegated=%d, want the title update before the delegation", titleIndex, delegatedIndex)
	}
}

func TestExecuteTurnChatTitleSubagentInvisibleAndLegacyCollision(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{title: "Titolo esistente"}
	team := testTeam(PermissionSet{"set_chat_title": true, "read": true}, member("researcher", PermissionSet{"set_chat_title": true, "read": true}))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: setChatTitleToolName}, {Name: "send_email"}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, delegateCall("call_d", "Task", "fallo", "researcher", "", false)),
		respondUsage("Fatto", 10, 20),
	}, []providerHandler{respondUsage("child ok", 5, 5)})
	rt := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetChatTitleStore(store)
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{
		clientToolDef(setChatTitleToolName, time.Hour),
		clientToolDef("send_email", time.Hour),
	}})

	buf := &EventBuffer{}
	if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}

	parentTools := provider.ParentCalls()[0].tools
	builtins := 0
	for _, tool := range parentTools {
		if tool.Name == setChatTitleToolName {
			builtins++
			if tool.Kind != ToolKindServer {
				t.Errorf("set_chat_title kind = %q, want server (legacy client tool must not shadow the builtin)", tool.Kind)
			}
			if tool.Description == "desc set_chat_title" {
				t.Error("set_chat_title carries the client registry description")
			}
		}
	}
	if builtins != 1 {
		t.Errorf("set_chat_title offered %d times, want exactly the builtin", builtins)
	}

	childCalls := provider.ChildCalls()
	if len(childCalls) != 1 {
		t.Fatalf("child calls = %d, want 1", len(childCalls))
	}
	for _, tool := range childCalls[0].tools {
		if tool.Name == setChatTitleToolName {
			t.Errorf("subagent tools = %+v, want no set_chat_title", childCalls[0].tools)
		}
	}
	if summary := permissionsSummary(firstSystem(childCalls[0])); strings.Contains(summary, setChatTitleToolName) {
		t.Errorf("subagent permissions summary = %q, want set_chat_title denied", summary)
	}
}

func TestExecuteTurnChatTitleLegacyClientCollisionDispatchesBuiltin(t *testing.T) {
	t.Parallel()

	team := testTeam(nil)
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: setChatTitleToolName}}
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model"}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, setTitleCall("call_1", "Titolo")),
		respondUsage("Fatto", 10, 20),
	}, nil)
	rt := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef(setChatTitleToolName, time.Hour)}})
	buf := &EventBuffer{}
	if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), buf); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	events := buf.Events()
	if n := len(eventsOfType(events, EventAgentToolRequest)); n != 0 {
		t.Errorf("agent.tool.request count = %d, want 0 (the builtin handled the call)", n)
	}
	starts := eventsOfType(events, EventAgentToolStart)
	if len(starts) != 1 || starts[0].Payload["tool_name"] != setChatTitleToolName || starts[0].Payload["kind"] != ToolKindServer {
		t.Fatalf("tool.start events = %+v, want the builtin server tool", starts)
	}
	completes := eventsOfType(events, EventAgentToolComplete)
	if len(completes) != 1 {
		t.Fatalf("tool.complete count = %d, want 1", len(completes))
	}
	result, _ := completes[0].Payload["result"].(string)
	if !strings.Contains(result, "configuration_error") {
		t.Errorf("result = %q, want the builtin configuration error without a store", result)
	}
}

func TestParseSetChatTitleTitleInvalidUTF8(t *testing.T) {
	t.Parallel()

	_, err := parseSetChatTitleTitle(map[string]any{"title": "a\xffb"})
	if err == nil || toolErrCode(err, "") != "invalid_args" {
		t.Fatalf("error = %v, want invalid_args", err)
	}
}

func TestExecuteTurnChatTitleBlankMessageSkipsStoreWrite(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{}
	provider := newFakeProvider([]providerHandler{respondUsage("Risposta", 10, 20)}, nil)
	rt := newTitleRuntime(store, provider)
	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("   ")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Errorf("status = %q, want succeeded", completion.Status)
	}
	if len(provider.TitleCalls()) != 0 {
		t.Errorf("title calls = %d, want none for a blank message", len(provider.TitleCalls()))
	}
	if got := store.setCalls(); len(got) != 0 {
		t.Errorf("store sets = %v, want none", got)
	}
	if n := len(eventsOfType(buf.Events(), EventChatTitleUpdated)); n != 0 {
		t.Errorf("chat.title.updated count = %d, want 0", n)
	}
}

func TestExecuteTurnChatTitleDefaultTimeout(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{}
	provider := newFakeProvider([]providerHandler{respondUsage("Risposta", 10, 20)}, nil)
	provider.titleHandlers = []providerHandler{respondUsage("Titolo", 1, 1)}
	rt := newTitleRuntime(store, provider)
	rt.titleTimeout = 0
	buf := &EventBuffer{}
	if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if got := store.current(); got != "Titolo" {
		t.Errorf("stored title = %q, want Titolo with the default timeout", got)
	}
}

func TestExecuteTurnChatTitleCanceledStoreHooks(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		configure func(store *fakeTitleStore, cancel context.CancelFunc)
	}{
		{"get canceled", func(s *fakeTitleStore, cancel context.CancelFunc) {
			s.afterGet = func(context.Context) { cancel() }
		}},
		{"get error canceled", func(s *fakeTitleStore, cancel context.CancelFunc) {
			s.getErr = errors.New("read down")
			s.afterGet = func(context.Context) { cancel() }
		}},
		{"set error canceled", func(s *fakeTitleStore, cancel context.CancelFunc) {
			s.setErr = errors.New("write down")
			s.beforeSet = func(context.Context) { cancel() }
		}},
		{"set canceled", func(s *fakeTitleStore, cancel context.CancelFunc) {
			s.beforeSet = func(context.Context) { cancel() }
		}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeTitleStore{}
			provider := newFakeProvider([]providerHandler{respondUsage("Risposta", 10, 20)}, nil)
			provider.titleHandlers = []providerHandler{respondUsage("Titolo generato", 1, 1)}
			rt := newTitleRuntime(store, provider)
			buf := &EventBuffer{}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			tt.configure(store, cancel)
			completion, err := rt.ExecuteTurn(ctx, testRequest("cht_1", testUser("Ciao")), buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v, want a cancelled turn", err)
			}
			if completion.Status != StatusCanceled {
				t.Errorf("status = %q, want canceled", completion.Status)
			}
			if n := len(eventsOfType(buf.Events(), EventChatTitleUpdated)); n != 0 {
				t.Errorf("chat.title.updated count = %d, want none after cancellation", n)
			}
		})
	}
}

func TestRunSetChatTitleRejectedWhenCanceled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rt := &Runtime{}
	rt.SetChatTitleStore(&fakeTitleStore{})
	st := &turnState{
		ctx:       ctx,
		req:       testRequest("cht_1"),
		lifecycle: newTurnLifecycle(ctx, &EventBuffer{}, &Completion{ID: "cmpl_test"}),
	}
	content, isError := rt.runSetChatTitle(st, map[string]any{"title": "Titolo"})
	if !isError || !strings.Contains(content, "task_rejected") {
		t.Errorf("runSetChatTitle() = %q, %v, want task_rejected", content, isError)
	}
}

type titleFailingSink struct {
	EventBuffer
	failType string
}

func (s *titleFailingSink) Emit(ctx context.Context, e Event) error {
	if e.Type == s.failType {
		return errors.New("sink down")
	}
	return s.EventBuffer.Emit(ctx, e)
}

func TestExecuteTurnChatTitleToolEmitErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		failType       string
		wantTitleEvent bool
		wantComplete   bool
	}{
		{"start emit error", EventAgentToolStart, false, false},
		{"complete emit error", EventAgentToolComplete, true, false},
		{"title emit error", EventChatTitleUpdated, false, true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeTitleStore{title: "Titolo esistente"}
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 10, 20, setTitleCall("call_1", "Nuovo titolo")),
				respondUsage("Fatto", 10, 20),
			}, nil)
			rt := newTitleRuntime(store, provider)
			sink := &titleFailingSink{failType: tt.failType}
			if _, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Vai")), sink); err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			calls := provider.ParentCalls()
			if len(calls) != 2 {
				t.Fatalf("parent calls = %d, want 2", len(calls))
			}
			tools := toolMessages(calls[1])
			if len(tools) != 1 || !strings.Contains(tools[0].Content, "stream_error") {
				t.Errorf("tool message = %+v, want a structured stream_error", tools)
			}
			titleEvents := len(eventsOfType(sink.Events(), EventChatTitleUpdated))
			if (titleEvents == 1) != tt.wantTitleEvent {
				t.Errorf("chat.title.updated count = %d, want present=%v", titleEvents, tt.wantTitleEvent)
			}
			completes := len(eventsOfType(sink.Events(), EventAgentToolComplete))
			if (completes == 1) != tt.wantComplete {
				t.Errorf("tool.complete count = %d, want present=%v", completes, tt.wantComplete)
			}
		})
	}
}

func TestExecuteTurnChatTitleToolStoreErrorAndCancel(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		configure    func(store *fakeTitleStore, cancel context.CancelFunc)
		wantResult   string
		wantCanceled bool
	}{
		{
			"store error",
			func(s *fakeTitleStore, _ context.CancelFunc) { s.setErr = errors.New("write down") },
			"title_update_failed",
			false,
		},
		{
			"store error canceled",
			func(s *fakeTitleStore, cancel context.CancelFunc) {
				s.setErr = errors.New("write down")
				s.beforeSet = func(context.Context) { cancel() }
			},
			"task_rejected",
			true,
		},
		{
			"set canceled",
			func(s *fakeTitleStore, cancel context.CancelFunc) {
				s.beforeSet = func(context.Context) { cancel() }
			},
			`"changed":true`,
			true,
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeTitleStore{title: "Titolo esistente"}
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 10, 20, setTitleCall("call_1", "Nuovo titolo")),
				respondUsage("Fatto", 10, 20),
			}, nil)
			rt := newTitleRuntime(store, provider)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			tt.configure(store, cancel)
			buf := &EventBuffer{}
			completion, err := rt.ExecuteTurn(ctx, testRequest("cht_1", testUser("Vai")), buf)
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			if (completion.Status == StatusCanceled) != tt.wantCanceled {
				t.Errorf("status = %q, want canceled=%v", completion.Status, tt.wantCanceled)
			}
			completes := eventsOfType(buf.Events(), EventAgentToolComplete)
			if len(completes) != 1 {
				t.Fatalf("tool.complete count = %d, want 1", len(completes))
			}
			result, _ := completes[0].Payload["result"].(string)
			if !strings.Contains(result, tt.wantResult) {
				t.Errorf("result = %q, want %q", result, tt.wantResult)
			}
			if n := len(eventsOfType(buf.Events(), EventChatTitleUpdated)); n != 0 {
				t.Errorf("chat.title.updated count = %d, want none", n)
			}
		})
	}
}

func TestEnsureChatTitleClosureDuringProviderSkipsWrite(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{}
	started := make(chan struct{})
	release := make(chan struct{})
	provider := newFakeProvider([]providerHandler{respondUsage("mai", 10, 20)}, nil)
	provider.titleHandlers = []providerHandler{func(context.Context, providerCall) (ProviderResponse, error) {
		close(started)
		<-release
		return ProviderResponse{Message: AssistantMessage{Role: "assistant", Content: "Titolo tardivo"}, PromptTokens: 7, CompletionTokens: 3, CostUSD: 0.25}, nil
	}}
	rt := newTitleRuntime(store, provider)
	buf := &EventBuffer{}
	done := make(chan Completion, 1)
	go func() {
		completion, _ := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
		done <- completion
	}()
	<-started
	at := activeTurnFor(t, rt, "cht_1")
	at.lifecycle.finalize(completedOutcome(), "")
	close(release)
	var completion Completion
	select {
	case completion = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("turn never returned")
	}
	if completion.Status != StatusSucceeded {
		t.Errorf("status = %q, want the frozen completed outcome", completion.Status)
	}
	if got := store.setCalls(); len(got) != 0 {
		t.Errorf("store sets = %v, want none after the late title", got)
	}
	if n := len(eventsOfType(buf.Events(), EventChatTitleUpdated)); n != 0 {
		t.Errorf("chat.title.updated count = %d, want no late event", n)
	}
	if completion.Usage != (Usage{}) || completion.CostUSD != 0 {
		t.Errorf("completion usage/cost = %+v/%v, want zero after the late title", completion.Usage, completion.CostUSD)
	}
}

func TestEnsureChatTitleInactiveTurnSkipsStoreAndProvider(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		cancelled  bool
		closeFirst bool
	}{
		{"ctx cancelled before read", true, false},
		{"lifecycle closed before read", false, true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeTitleStore{}
			provider := newFakeProvider(nil, nil)
			provider.titleHandlers = []providerHandler{respondUsage("Titolo", 1, 1)}
			rt := &Runtime{provider: provider}
			rt.SetChatTitleStore(store)
			ctx := context.Background()
			if tt.cancelled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			buf := &EventBuffer{}
			lifecycle := newTurnLifecycle(ctx, buf, &Completion{ID: "cmpl_test"})
			if tt.closeFirst {
				lifecycle.finalize(completedOutcome(), "")
			}
			beforeEvents := len(buf.Events())
			st := &turnState{
				ctx:       ctx,
				req:       testRequest("cht_1", testUser("Ciao")),
				team:      testTeam(nil),
				lifecycle: lifecycle,
				model:     "orch-model",
			}
			err := rt.ensureChatTitle(st)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("ensureChatTitle() error = %v, want the cancelled sentinel", err)
			}
			if got := store.getCount(); got != 0 {
				t.Errorf("store gets = %d, want none", got)
			}
			if got := store.setCalls(); len(got) != 0 {
				t.Errorf("store sets = %v, want none", got)
			}
			if got := len(provider.TitleCalls()); got != 0 {
				t.Errorf("title provider calls = %d, want none", got)
			}
			if got := len(buf.Events()); got != beforeEvents {
				t.Errorf("events increased from %d to %d, want no events from ensureChatTitle", beforeEvents, got)
			}
		})
	}
}

func TestEnsureChatTitleClosureDuringReadSkipsProviderAndWrite(t *testing.T) {
	t.Parallel()

	store := &fakeTitleStore{}
	provider := newFakeProvider(nil, nil)
	provider.titleHandlers = []providerHandler{respondUsage("Titolo", 1, 1)}
	rt := &Runtime{provider: provider}
	rt.SetChatTitleStore(store)
	ctx := context.Background()
	lifecycle := newTurnLifecycle(ctx, &EventBuffer{}, &Completion{ID: "cmpl_test"})
	store.afterGet = func(context.Context) { lifecycle.finalize(completedOutcome(), "") }
	st := &turnState{
		ctx:       ctx,
		req:       testRequest("cht_1", testUser("Ciao")),
		team:      testTeam(nil),
		lifecycle: lifecycle,
		model:     "orch-model",
	}
	err := rt.ensureChatTitle(st)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ensureChatTitle() error = %v, want the cancelled sentinel", err)
	}
	if got := store.getCount(); got != 1 {
		t.Errorf("store gets = %d, want the single initial read", got)
	}
	if got := store.setCalls(); len(got) != 0 {
		t.Errorf("store sets = %v, want none after the lifecycle closed", got)
	}
	if got := len(provider.TitleCalls()); got != 0 {
		t.Errorf("title provider calls = %d, want none after the lifecycle closed", got)
	}
}
