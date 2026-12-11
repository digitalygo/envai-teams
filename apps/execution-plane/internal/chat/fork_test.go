package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

// recProvider is a scripted provider for fork tests: it records the messages
// of every Chat call.
type recProvider struct {
	mu       sync.Mutex
	calls    int
	resp     orchestrator.ProviderResponse
	messages [][]orchestrator.Message
}

func newRecProvider() *recProvider {
	return &recProvider{
		resp: orchestrator.ProviderResponse{
			Message:          orchestrator.AssistantMessage{Role: "assistant", Content: "ok"},
			PromptTokens:     5,
			CompletionTokens: 3,
			Model:            testModel,
		},
	}
}

func (p *recProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.messages = append(p.messages, append([]orchestrator.Message(nil), messages...))
	return p.resp, nil
}

func (p *recProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *recProvider) Messages(call int) []orchestrator.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	if call < 0 || call >= len(p.messages) {
		return nil
	}
	return p.messages[call]
}

// turnOn runs one completed turn on c with the given message, waiting for
// the terminal event of THIS turn: the previous turns' terminal events may
// already be buffered, so the wait starts from the sequence reached before
// the turn was started.
func turnOn(t *testing.T, c *Chat, message string) {
	t.Helper()
	after := lastBufferedSeq(c)
	if err := c.StartTurn(testAuthContext(), message); err != nil {
		t.Fatalf("StartTurn(%q) error = %v", message, err)
	}
	waitForTerminalAfter(t, c, after)
}

// lastBufferedSeq returns the seq of the last buffered event, or 0.
func lastBufferedSeq(c *Chat) int64 {
	evs := c.Replay(0)
	if len(evs) == 0 {
		return 0
	}
	return evs[len(evs)-1].Seq
}

// waitForTerminalAfter polls until a terminal event with Seq greater than
// after is buffered, in emission order.
func waitForTerminalAfter(t *testing.T, c *Chat, after int64) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range c.Replay(after) {
			if e.Type == orchestrator.EventTurnCompleted || e.Type == orchestrator.EventTurnCancelled || e.Type == orchestrator.EventTurnFailed {
				return e
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("terminal event after seq %d never appeared in the chat buffer", after)
	return orchestrator.Event{}
}

// TestForkCopiesHistory verifies a fork into a fresh chat copies ONLY the
// source conversation history: the destination history equals the source's
// and nothing else (events, sequence numbers, usage totals) is copied.
func TestForkCopiesHistory(t *testing.T) {
	t.Parallel()

	p := newRecProvider()
	mgr, _ := newTestManager(t, p, DefaultConfig())
	src := getTestChat(t, mgr)
	turnOn(t, src, "turn one")
	turnOn(t, src, "turn two")

	dst, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_fork")
	if err != nil {
		t.Fatalf("GetOrCreate(destination) error = %v", err)
	}

	if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_fork"); err != nil {
		t.Fatalf("Fork() error = %v", err)
	}

	src.mu.Lock()
	srcHistory := cloneMessages(src.history)
	srcUsage := src.chatInputTokens
	src.mu.Unlock()
	dst.mu.Lock()
	dstHistory := cloneMessages(dst.history)
	dstForked := dst.forkInitialized
	dstUsage := dst.chatInputTokens
	dstLen := len(dst.events)
	dstSeq := dst.nextSeq
	dst.mu.Unlock()

	if len(dstHistory) != len(srcHistory) {
		t.Fatalf("fork history length = %d, want %d", len(dstHistory), len(srcHistory))
	}
	for i := range srcHistory {
		if !messagesEqual(dstHistory[i], srcHistory[i]) {
			t.Errorf("history[%d] = %+v, want %+v (deep copy)", i, dstHistory[i], srcHistory[i])
		}
	}
	if !dstForked {
		t.Error("destination not marked forkInitialized")
	}
	if dstLen != 0 {
		t.Errorf("destination buffered %d events, want 0 (events are not copied)", dstLen)
	}
	if dstSeq != 1 {
		t.Errorf("destination nextSeq = %d, want 1 (sequence is not copied)", dstSeq)
	}
	if dstUsage != 0 {
		t.Errorf("destination usage = %d, want 0 (usage totals are not copied)", dstUsage)
	}
	if srcUsage != 10 {
		t.Errorf("source usage = %d, want 10 (two completed turns of 5 prompt tokens)", srcUsage)
	}
	if dst == src {
		t.Error("fork returned the source chat as destination")
	}
}

// TestForkDivergence verifies the two chats evolve independently after the
// fork: a new message on each side produces different histories.
func TestForkRejectsInvalidatedChatPointer(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), Config{})
	t.Cleanup(mgr.Close)
	source := getTestChat(t, mgr)
	if _, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_destination"); err != nil {
		t.Fatal(err)
	}
	source.mu.Lock()
	source.invalidated = true
	source.mu.Unlock()

	if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_destination"); !errors.Is(err, ErrChatNotFound) {
		t.Fatalf("Fork() error = %v, want ErrChatNotFound", err)
	}
}

func TestForkDivergence(t *testing.T) {
	t.Parallel()

	p := newRecProvider()
	mgr, _ := newTestManager(t, p, DefaultConfig())
	src := getTestChat(t, mgr)
	turnOn(t, src, "shared")

	dst, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_div")
	if err != nil {
		t.Fatalf("GetOrCreate(destination) error = %v", err)
	}
	if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_div"); err != nil {
		t.Fatalf("Fork() error = %v", err)
	}

	// Both chats carry the same pre-fork exchange.
	dst.mu.Lock()
	preLen := len(dst.history)
	dst.mu.Unlock()
	if preLen != 2 {
		t.Fatalf("destination pre-divergence history length = %d, want 2 (user + assistant)", preLen)
	}

	turnOn(t, src, "source only")
	turnOn(t, dst, "destination only")

	src.mu.Lock()
	srcLast := cloneMessages(src.history)
	src.mu.Unlock()
	dst.mu.Lock()
	dstLast := cloneMessages(dst.history)
	dst.mu.Unlock()
	if len(srcLast) != 4 || len(dstLast) != 4 {
		t.Fatalf("post-divergence lengths = %d/%d, want 4/4", len(srcLast), len(dstLast))
	}
	if srcLast[2].Content != "source only" || dstLast[2].Content != "destination only" {
		t.Errorf("divergence failed: src = %+v, dst = %+v", srcLast, dstLast)
	}
	if !messagesEqual(srcLast[0], dstLast[0]) || !messagesEqual(srcLast[1], dstLast[1]) {
		t.Error("pre-fork history diverged unexpectedly")
	}
}

// TestForkValidation verifies every invalid fork destination answers
// ErrInvalidForkDestination (or ErrWorkspaceMismatch), including the
// concurrent-fork single-winner rule: the first fork wins, the second
// observes non-empty history and is rejected.
func TestForkValidation(t *testing.T) {
	t.Parallel()

	t.Run("unknown destination chat", func(t *testing.T) {
		mgr, resolver := newTestManager(t, newRecProvider(), DefaultConfig())
		getTestChat(t, mgr)
		// The destination fails team resolution (missing or foreign), which
		// the manager surfaces as a resolver error that the gateway maps to
		// an invalid fork destination.
		resolver.teamErr = orchestrator.ErrChatNotFound

		err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_missing")
		if !errors.Is(err, ErrChatNotFound) && !errors.Is(err, orchestrator.ErrChatNotFound) {
			t.Errorf("Fork(missing destination) error = %v, want a chat-not-found failure", err)
		}
	})

	t.Run("destination with history", func(t *testing.T) {
		mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
		src := getTestChat(t, mgr)
		turnOn(t, src, "one")
		dst, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_busy")
		if err != nil {
			t.Fatalf("GetOrCreate error = %v", err)
		}
		turnOn(t, dst, "own history")

		if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_busy"); !errors.Is(err, ErrInvalidForkDestination) {
			t.Errorf("Fork(destination with history) error = %v, want ErrInvalidForkDestination", err)
		}
	})

	t.Run("already fork-initialized destination", func(t *testing.T) {
		mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
		src := getTestChat(t, mgr)
		turnOn(t, src, "one")

		if _, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_twice"); err != nil {
			t.Fatalf("GetOrCreate error = %v", err)
		}
		if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_twice"); err != nil {
			t.Fatalf("first Fork() error = %v", err)
		}
		// Clear history without clearing the flag: the flag alone must reject.
		mgr.mu.Lock()
		dst := mgr.chats["cht_twice"]
		mgr.mu.Unlock()
		dst.mu.Lock()
		dst.history = nil
		dst.mu.Unlock()

		if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_twice"); !errors.Is(err, ErrInvalidForkDestination) {
			t.Errorf("second Fork() error = %v, want ErrInvalidForkDestination", err)
		}
	})

	t.Run("destination with active turn", func(t *testing.T) {
		provider := newBlockingProvider()
		mgr, _ := newTestManager(t, provider, DefaultConfig())
		getTestChat(t, mgr)
		dst, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_active")
		if err != nil {
			t.Fatalf("GetOrCreate error = %v", err)
		}
		if err := dst.StartTurn(testAuthContext(), "running"); err != nil {
			t.Fatalf("StartTurn error = %v", err)
		}
		waitForCall(t, provider, 1)
		t.Cleanup(func() { close(provider.release) })

		if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_active"); !errors.Is(err, ErrInvalidForkDestination) {
			t.Errorf("Fork(destination with active turn) error = %v, want ErrInvalidForkDestination", err)
		}
	})

	t.Run("source with active turn", func(t *testing.T) {
		provider := newBlockingProvider()
		mgr, _ := newTestManager(t, provider, DefaultConfig())
		src := getTestChat(t, mgr)
		if _, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_srcbusy"); err != nil {
			t.Fatalf("GetOrCreate error = %v", err)
		}
		if err := src.StartTurn(testAuthContext(), "running"); err != nil {
			t.Fatalf("StartTurn error = %v", err)
		}
		waitForCall(t, provider, 1)
		t.Cleanup(func() { close(provider.release) })

		if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_srcbusy"); !errors.Is(err, ErrTurnInProgress) {
			t.Errorf("Fork(source with active turn) error = %v, want ErrTurnInProgress", err)
		}
	})

	t.Run("cross workspace destination", func(t *testing.T) {
		mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
		getTestChat(t, mgr) // source chat in wsp_1
		dst, err := mgr.GetOrCreate(context.Background(), testProjectID, "wsp_other", "cht_ws")
		if err != nil {
			t.Fatalf("GetOrCreate(cross workspace) error = %v", err)
		}
		if dst.WorkspaceID() != "wsp_other" {
			t.Fatalf("destination workspace = %q, want wsp_other", dst.WorkspaceID())
		}

		if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_ws"); !errors.Is(err, ErrWorkspaceMismatch) {
			t.Errorf("Fork(cross workspace) error = %v, want ErrWorkspaceMismatch", err)
		}
	})

	t.Run("source equals destination", func(t *testing.T) {
		mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
		src := getTestChat(t, mgr)
		if err := mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, testChatID); !errors.Is(err, ErrInvalidForkDestination) {
			t.Errorf("Fork(self) error = %v, want ErrInvalidForkDestination", err)
		}
		if src.TurnInProgress() {
			t.Error("source chat marked as busy after self-fork")
		}
	})
}

// TestForkConcurrentSingleWinner hammers two concurrent forks into the same
// destination: exactly one succeeds and the other observes non-empty history
// or the fork-initialized flag.
func TestForkConcurrentSingleWinner(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newRecProvider(), DefaultConfig())
	src := getTestChat(t, mgr)
	turnOn(t, src, "shared context")

	if _, err := mgr.GetOrCreate(context.Background(), testProjectID, testWSPID, "cht_race"); err != nil {
		t.Fatalf("GetOrCreate error = %v", err)
	}

	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = mgr.Fork(context.Background(), testProjectID, testWSPID, testChatID, "cht_race")
		}(i)
	}
	wg.Wait()

	wins := 0
	for _, err := range errs {
		if err == nil {
			wins++
		} else if !errors.Is(err, ErrInvalidForkDestination) {
			t.Errorf("concurrent fork error = %v, want ErrInvalidForkDestination", err)
		}
	}
	if wins != 1 {
		t.Fatalf("concurrent fork winners = %d, want exactly 1", wins)
	}
	dst, _ := mgr.Get("cht_race")
	dst.mu.Lock()
	histLen := len(dst.history)
	forked := dst.forkInitialized
	dst.mu.Unlock()
	if !forked || histLen != 2 {
		t.Errorf("destination after race: forked=%v history=%d, want forked with 2 messages", forked, histLen)
	}
}

// TestNoGeneratedExecutionID verifies no run_ or turn_ prefixed execution id
// is generated anywhere by the chat layer: the only ids are the cmpl_ turn
// ids (and evt_/ag_ inside events).
func TestNoGeneratedExecutionID(t *testing.T) {
	t.Parallel()

	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "Ciao"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForEventType(t, c, orchestrator.EventTurnCompleted)

	if got := c.TurnID(); strings.HasPrefix(got, "turn_") || strings.HasPrefix(got, "run_") {
		t.Errorf("turn id = %q, want no run_/turn_ prefix (must be cmpl_)", got)
	}
	for _, e := range c.Replay(0) {
		if strings.Contains(e.Type, "run.") {
			t.Errorf("event type %q survives the run removal", e.Type)
		}
		if e.TurnID != nil && strings.HasPrefix(*e.TurnID, "turn_") {
			t.Errorf("envelope turn_id = %q, want cmpl_", *e.TurnID)
		}
	}
}

func TestInterruptActiveTurns(t *testing.T) {
	t.Parallel()

	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	c := getTestChat(t, mgr)
	if err := c.StartTurn(testAuthContext(), "Vai"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitForCall(t, provider, 1)

	mgr.InterruptActiveTurns()

	// Exactly one terminal event, the interrupted failure, with the turn id.
	deadline := time.Now().Add(5 * time.Second)
	var terminal orchestrator.Event
	for time.Now().Before(deadline) {
		found := false
		for _, e := range c.Replay(0) {
			if e.Type == orchestrator.EventTurnCompleted || e.Type == orchestrator.EventTurnCancelled || e.Type == orchestrator.EventTurnFailed {
				terminal = e
				found = true
			}
		}
		if found {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if terminal.Type != orchestrator.EventTurnFailed {
		t.Fatalf("terminal event after interrupt = %q, want turn.failed", terminal.Type)
	}
	if terminal.Payload["code"] != "interrupted" {
		t.Errorf("turn.failed code = %v, want interrupted", terminal.Payload["code"])
	}
	if terminal.Payload["turn_id"] != c.TurnID() {
		t.Errorf("turn.failed turn_id = %v, want %v", terminal.Payload["turn_id"], c.TurnID())
	}
	if c.TurnInProgress() {
		t.Error("chat still has an active turn after interrupt")
	}
	evTerminals := 0
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnCompleted || e.Type == orchestrator.EventTurnCancelled || e.Type == orchestrator.EventTurnFailed {
			evTerminals++
		}
	}
	if evTerminals != 1 {
		t.Errorf("terminal event count = %d, want exactly 1", evTerminals)
	}

	// The chat accepts new work after the interruption.
	if err := c.StartTurn(testAuthContext(), "Di nuovo"); err != nil {
		t.Errorf("StartTurn() after interrupt error = %v, want nil", err)
	}
	close(provider.release)
	waitForEventType(t, c, orchestrator.EventTurnCompleted)
	waitState(t, c, false)
	if got := provider.CallCount(); got != 2 {
		t.Errorf("provider call count = %d, want 2 (second turn launched)", got)
	}
}
