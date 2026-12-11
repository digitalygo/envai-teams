package orchestrator

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func spriteToolLimits() *billing.ToolLimits {
	return &billing.ToolLimits{MaxPoweredMS: 300000, CleanupGraceMS: 5000}
}

func spriteReservation() billing.Reservation {
	return billing.Reservation{
		ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		MaxAmount:     "1.000000000000",
		Currency:      "EUR",
		Status:        "held",
		ToolLimits:    spriteToolLimits(),
	}
}

func spriteReservationWith(maxPoweredMS, cleanupGraceMS int64) billing.Reservation {
	reservation := spriteReservation()
	reservation.ToolLimits = &billing.ToolLimits{MaxPoweredMS: maxPoweredMS, CleanupGraceMS: cleanupGraceMS}
	return reservation
}

type boundedSpriteExecutor struct {
	mu          sync.Mutex
	result      sprites.ExecResult
	execs       int
	deadline    time.Time
	hasDeadline bool
}

func newBoundedSpriteExecutor() *boundedSpriteExecutor {
	return &boundedSpriteExecutor{result: sprites.ExecResult{Stdout: "ok", ExitCode: 0, CPUMs: 120, RAMGBMs: 60}}
}

func (e *boundedSpriteExecutor) Exec(ctx context.Context, _ sprites.ExecRequest) (sprites.ExecResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.deadline, e.hasDeadline = ctx.Deadline()
	e.execs++
	return e.result, nil
}

func (e *boundedSpriteExecutor) Execs() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.execs
}

func (e *boundedSpriteExecutor) FirstDeadline() (time.Time, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.deadline, e.hasDeadline
}

func childDeadlineRecorder(next providerHandler) (providerHandler, func() time.Time) {
	var mu sync.Mutex
	var deadline time.Time
	handler := func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		recorded, _ := ctx.Deadline()
		mu.Lock()
		deadline = recorded
		mu.Unlock()
		return next(ctx, call)
	}
	return handler, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return deadline
	}
}

func meteredChildRuntime(t *testing.T, ce *sessionCapableExecutor, ledger *fakeMeterLedger, childLane []providerHandler) (*Runtime, *fakeMeterRecorder) {
	t.Helper()
	team := testTeam(PermissionSet{"execute": true}, member("researcher", PermissionSet{"execute": true}))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Esegui", "Esegui X", "researcher", "", false)),
			respondUsage("Sintesi", 50, 60),
		},
		childLane,
	)
	rt := newTestRuntime(resolver, provider)
	rt.SetCodeExecutor(ce)
	recorder := &fakeMeterRecorder{}
	rt.SetMetering(recorder, ledger, "acc")
	return rt, recorder
}

func runSessionTurn(t *testing.T, rt *Runtime, parent context.Context) Completion {
	t.Helper()
	completion, err := rt.ExecuteTurn(parent, testRequest("cht_1", testUser("Ciao")), &EventBuffer{})
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	return completion
}

func TestChildSessionRunsBoundedBySpriteToolLimits(t *testing.T) {
	t.Parallel()

	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	recorded, childDeadline := childDeadlineRecorder(respondUsage("", 30, 40, ToolCall{ID: "exec_1", Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`}))
	rt, _ := meteredChildRuntime(t, ce, ledger, []providerHandler{recorded, respondUsage("Risultato", 5, 7)})
	completion := runSessionTurn(t, rt, context.Background())

	window, ok := spriteToolLimits().ExecutionWindow()
	if !ok {
		t.Fatal("sprite tool limits lost their execution window")
	}
	startCtxs := ce.StartCtxs()
	if len(startCtxs) != 1 {
		t.Fatalf("StartSession calls = %d, want 1", len(startCtxs))
	}
	deadline, has := startCtxs[0].Deadline()
	if !has {
		t.Fatal("StartSession ran without a deadline derived from the sprite tool limits")
	}
	if remaining := time.Until(deadline); remaining <= 0 || remaining > window {
		t.Fatalf("StartSession deadline in %v, want within the %v execution window", remaining, window)
	}
	sessions := ce.Sessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions opened = %d, want 1", len(sessions))
	}
	execDeadlines := sessions[0].ExecDeadlines()
	if len(execDeadlines) != 1 {
		t.Fatalf("session execs = %d, want 1", len(execDeadlines))
	}
	if remaining := time.Until(execDeadlines[0]); remaining <= 0 || remaining > window {
		t.Fatalf("session exec deadline in %v, want within the %v execution window", remaining, window)
	}
	if remaining := time.Until(childDeadline()); remaining <= 0 || remaining > window {
		t.Fatalf("child loop deadline in %v, want within the %v execution window", remaining, window)
	}
	if completion.Usage.SpriteCPUMs != 5000 {
		t.Fatalf("aggregated sprite cpu ms = %d, want the session powered ms", completion.Usage.SpriteCPUMs)
	}
}

func TestChildSessionKeepsShorterParentDeadline(t *testing.T) {
	t.Parallel()

	parentCtx, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)
	defer cancel()
	parentDeadline, _ := parentCtx.Deadline()
	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	recorded, childDeadline := childDeadlineRecorder(respondUsage("", 30, 40, ToolCall{ID: "exec_1", Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`}))
	rt, _ := meteredChildRuntime(t, ce, ledger, []providerHandler{recorded, respondUsage("Risultato", 5, 7)})
	runSessionTurn(t, rt, parentCtx)

	startCtxs := ce.StartCtxs()
	if len(startCtxs) != 1 {
		t.Fatalf("StartSession calls = %d, want 1", len(startCtxs))
	}
	deadline, has := startCtxs[0].Deadline()
	if !has || !deadline.Equal(parentDeadline) {
		t.Fatalf("StartSession deadline = %v (has %v), want the parent deadline %v", deadline, has, parentDeadline)
	}
	if !childDeadline().Equal(parentDeadline) {
		t.Fatalf("child loop deadline = %v, want the parent deadline %v", childDeadline(), parentDeadline)
	}
}

func TestChildSessionDeadlineStopsPaidWorkAndSettlesSourceUnits(t *testing.T) {
	t.Parallel()

	ledger := &fakeMeterLedger{reservation: spriteReservationWith(300, 100)}
	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
	blockedHandler := func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
		<-ctx.Done()
		return ProviderResponse{}, ctx.Err()
	}
	rt, recorder := meteredChildRuntime(t, ce, ledger, []providerHandler{blockedHandler, respondUsage("Risultato", 5, 7)})
	completion := runSessionTurn(t, rt, context.Background())

	if len(ledger.reserved) != 1 {
		t.Fatalf("reservations = %v, want only the session hold", ledger.reserved)
	}
	sessions := ce.Sessions()
	if len(sessions) != 1 || sessions[0].CloseCount() != 1 {
		t.Fatalf("sessions = %d closes, want exactly one closed session", len(sessions))
	}
	if len(ledger.settled) != 1 || ledger.settled[0] != ledger.reserved[0] {
		t.Fatalf("settled = %v, want exactly one settlement of the session hold", ledger.settled)
	}
	if len(ledger.released) != 0 {
		t.Fatalf("released = %v, want none once the sandbox ran", ledger.released)
	}
	if len(recorder.finish) != 1 {
		t.Fatalf("observations = %+v, want exactly the single session record with no extra fake cost", recorder.finish)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Cost != nil || observed.Units["sprite_ms"] != int64(5000) {
		t.Fatalf("observation = %+v, want completed with the measured source units only", observed)
	}
	if completion.Usage.SpriteCPUMs != 5000 {
		t.Fatalf("aggregated sprite cpu ms = %d, want only the session source units", completion.Usage.SpriteCPUMs)
	}
}

func TestChildSessionInvalidToolLimitsFailClosedBeforeStart(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		reservation billing.Reservation
	}{
		{name: "missing tool limits", reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "1.000000000000", Currency: "EUR", Status: "held"}},
		{name: "window equal to grace", reservation: spriteReservationWith(5000, 5000)},
		{name: "window shorter than grace", reservation: spriteReservationWith(100, 5000)},
		{name: "zero window", reservation: spriteReservationWith(0, 5000)},
		{name: "zero grace", reservation: spriteReservationWith(5000, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
			ledger := &fakeMeterLedger{reservation: tc.reservation}
			rt, recorder := meteredChildRuntime(t, ce, ledger, []providerHandler{respondUsage("Risultato", 30, 40)})
			completion := runSessionTurn(t, rt, context.Background())
			if completion.Status != StatusSucceeded {
				t.Fatalf("completion.Status = %q, want succeeded with the child refused", completion.Status)
			}
			if len(ledger.reserved) != 1 {
				t.Fatalf("reservations = %v, want only the refused session hold", ledger.reserved)
			}
			if calls := ce.StartCalls(); calls != 0 {
				t.Fatalf("StartSession calls = %d, want 0 with unusable sprite bounds", calls)
			}
			if len(ce.SharedReqs()) != 0 {
				t.Fatal("shared executor used after unusable sprite bounds, want fail closed over legacy fallback")
			}
			if len(ledger.released) != 1 || ledger.released[0] != tc.reservation.ReservationID {
				t.Fatalf("released = %v, want exactly the proven not-submitted release of %s", ledger.released, tc.reservation.ReservationID)
			}
			if len(ledger.settled) != 0 {
				t.Fatalf("settled = %v, want none", ledger.settled)
			}
			observed := recorder.lastObservation()
			if observed.Status != "cancelled" || observed.ErrorCode != "provider_not_submitted" {
				t.Fatalf("observation = %+v, want cancelled/provider_not_submitted", observed)
			}
			if completion.Usage.SpriteCPUMs != 0 {
				t.Fatalf("aggregated sprite cpu ms = %d, want 0", completion.Usage.SpriteCPUMs)
			}
		})
	}
}

func TestChildSessionCloseFailureKeepsHoldUnknown(t *testing.T) {
	t.Parallel()

	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
	ce.closeErr = errors.New("destroy refused")
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt, recorder := meteredChildRuntime(t, ce, ledger, defaultMeteredChildLane())
	completion := runSessionTurn(t, rt, context.Background())

	sessions := ce.Sessions()
	if len(sessions) != 1 || sessions[0].CloseCount() != 1 {
		t.Fatalf("sessions = %d closes, want exactly one close attempt", len(sessions))
	}
	if len(ledger.settled) != 0 || len(ledger.released) != 0 {
		t.Fatalf("settled = %v released = %v, want the hold retained untouched", ledger.settled, ledger.released)
	}
	observed := recorder.lastObservation()
	if observed.Status != "outcome_unknown" || observed.ErrorCode != "provider_outcome_unknown" {
		t.Fatalf("observation = %+v, want outcome_unknown without final units", observed)
	}
	if observed.Cost != nil || observed.Units != nil {
		t.Fatalf("observation units = %+v cost = %v, want neither invented", observed.Units, observed.Cost)
	}
	if completion.Usage.SpriteCPUMs != 0 {
		t.Fatalf("aggregated sprite cpu ms = %d, want 0 without a known close outcome", completion.Usage.SpriteCPUMs)
	}
}

func TestChildSessionCloseTimeoutKeepsHoldUnknown(t *testing.T) {
	t.Parallel()

	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
	ce.closeHangs = true
	ledger := &fakeMeterLedger{reservation: spriteReservationWith(300, 50)}
	rt, recorder := meteredChildRuntime(t, ce, ledger, defaultMeteredChildLane())
	completion := runSessionTurn(t, rt, context.Background())

	if len(ledger.settled) != 0 || len(ledger.released) != 0 {
		t.Fatalf("settled = %v released = %v, want the hold retained after a close timeout", ledger.settled, ledger.released)
	}
	observed := recorder.lastObservation()
	if observed.Status != "outcome_unknown" || observed.ErrorCode != "provider_outcome_unknown" {
		t.Fatalf("observation = %+v, want outcome_unknown after the cleanup grace elapsed", observed)
	}
	if observed.Cost != nil || observed.Units != nil {
		t.Fatalf("observation units = %+v cost = %v, want neither invented", observed.Units, observed.Cost)
	}
	if completion.Usage.SpriteCPUMs != 0 {
		t.Fatalf("aggregated sprite cpu ms = %d, want 0 after a timed out close", completion.Usage.SpriteCPUMs)
	}
}

func defaultMeteredChildLane() []providerHandler {
	return []providerHandler{
		respondUsage("", 30, 40, ToolCall{ID: "exec_1", Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`}),
		respondUsage("Risultato", 5, 7),
	}
}

func TestMeteredSpriteExecUsesBoundedCallContext(t *testing.T) {
	t.Parallel()

	executor := newBoundedSpriteExecutor()
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, kind, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, executor, ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`})
	if isError {
		t.Fatalf("execute errored: %s", content)
	}
	if kind != ToolKindCode {
		t.Fatalf("kind = %s", kind)
	}
	deadline, has := executor.FirstDeadline()
	if !has {
		t.Fatal("sprite exec ran without a bounded call context")
	}
	window, _ := spriteToolLimits().ExecutionWindow()
	if remaining := time.Until(deadline); remaining <= 0 || remaining > window {
		t.Fatalf("exec deadline in %v, want within the %v execution window", remaining, window)
	}
	if len(ledger.settled) != 1 || len(ledger.released) != 0 {
		t.Fatalf("settled = %v released = %v, want one settlement and no release", ledger.settled, ledger.released)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Units["sprite_ms"] != int64(120) {
		t.Fatalf("observation = %+v, want the actual exec units booked", observed)
	}

	parentCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	parentDeadline, _ := parentCtx.Deadline()
	boundedExecutor := newBoundedSpriteExecutor()
	shortLedger := &fakeMeterLedger{reservation: spriteReservation()}
	shortRt := &Runtime{}
	shortRt.SetMetering(&fakeMeterRecorder{}, shortLedger, "acc")
	if content, _, isError, _ := shortRt.executeSubagentTool(meterScopeContextWithParent(parentCtx), nil, boundedExecutor, ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`}); isError {
		t.Fatalf("bounded exec errored under a shorter parent deadline: %s", content)
	}
	deadline, has = boundedExecutor.FirstDeadline()
	if !has || !deadline.Equal(parentDeadline) {
		t.Fatalf("exec deadline = %v (has %v), want the parent deadline %v", deadline, has, parentDeadline)
	}
}

func meterScopeContextWithParent(parent context.Context) context.Context {
	return usage.WithScope(parent, usage.Scope{
		ProjectID:   "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		APIKeyID:    "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		ChatID:      "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OriginType:  "turn",
		OriginID:    "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Purpose:     "orchestrator",
	})
}

func TestMeteredSpriteExecMissingToolLimitsFailsClosed(t *testing.T) {
	t.Parallel()

	executor := newBoundedSpriteExecutor()
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.100000000000", Currency: "EUR", Status: "held"}}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, executor, ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`})
	if !isError {
		t.Fatalf("execute succeeded without sprite bounds: %s", content)
	}
	if executor.Execs() != 0 {
		t.Fatal("paid exec ran before the bounds were validated")
	}
	if len(ledger.released) != 1 || ledger.released[0] != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("released = %v, want exactly one proven not-submitted release", ledger.released)
	}
	if len(ledger.settled) != 0 {
		t.Fatalf("settled = %v, want none", ledger.settled)
	}
	observed := recorder.lastObservation()
	if observed.Status != "cancelled" || observed.ErrorCode != "provider_not_submitted" {
		t.Fatalf("observation = %+v, want cancelled/provider_not_submitted", observed)
	}
}

type failingSpriteExecutor struct{}

func (failingSpriteExecutor) Exec(context.Context, sprites.ExecRequest) (sprites.ExecResult, error) {
	return sprites.ExecResult{}, errors.New("sandbox unreachable")
}

func TestMeteredSpriteExecUnknownOutcomeRetainsHold(t *testing.T) {
	t.Parallel()

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	content, _, isError, toolUsage := rt.executeSubagentTool(meterScopeContext(), nil, failingSpriteExecutor{}, ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`})
	if !isError {
		t.Fatalf("failed execute reported success: %s", content)
	}
	if len(toolUsage) != 0 {
		t.Fatalf("tool usage = %v, want no faked sprite units on an unknown outcome", toolUsage)
	}
	observed := recorder.lastObservation()
	if observed.Status != "outcome_unknown" || observed.ErrorCode != "provider_outcome_unknown" {
		t.Fatalf("observation = %+v, want outcome_unknown for a source error", observed)
	}
	if observed.Cost != nil || observed.Units != nil {
		t.Fatalf("observation units = %+v cost = %v, want neither invented from incomplete units", observed.Units, observed.Cost)
	}
	if len(ledger.settled) != 0 || len(ledger.released) != 0 {
		t.Fatalf("settled = %v released = %v, want the hold retained for the owner", ledger.settled, ledger.released)
	}
}

func TestMeteredSpriteExecSettleErrorJoinsToolFailure(t *testing.T) {
	t.Parallel()

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation(), settleErr: errors.New("settle refused")}
	rt := &Runtime{}
	rt.SetMetering(recorder, ledger, "acc")

	_, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, newBoundedSpriteExecutor(), ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`})
	if !isError {
		t.Fatal("settle failure swallowed")
	}
	if len(ledger.settled) != 1 {
		t.Fatalf("settled = %v, want exactly one settle attempt", ledger.settled)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Units["sprite_ms"] != int64(120) {
		t.Fatalf("observation = %+v, want the known units still booked", observed)
	}
}

func TestMeteredSpriteExecRecorderMissingFailsBeforeReserve(t *testing.T) {
	t.Parallel()

	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	executor := newBoundedSpriteExecutor()
	rt := &Runtime{}
	rt.SetMetering(nil, ledger, "acc")

	content, _, isError, _ := rt.executeSubagentTool(meterScopeContext(), nil, executor, ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`})
	if !isError {
		t.Fatalf("execute without a usage recorder succeeded: %s", content)
	}
	if executor.Execs() != 0 {
		t.Fatal("paid exec ran without a usage recorder")
	}
	if len(ledger.reserved) != 0 {
		t.Fatalf("reservations = %v, want 0 (recorder checked before reserve)", ledger.reserved)
	}
}
