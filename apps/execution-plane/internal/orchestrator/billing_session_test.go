package orchestrator

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
)

type billingOrderLog struct {
	mu    sync.Mutex
	steps []string
}

func (l *billingOrderLog) add(step string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.steps = append(l.steps, step)
}

func (l *billingOrderLog) recorded() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.steps...)
}

func meteredSessionRuntime(t *testing.T, ce *sessionCapableExecutor, ledger *fakeMeterLedger, order *billingOrderLog) (*Runtime, *fakeMeterRecorder) {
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
		[]providerHandler{
			respondUsage("", 30, 40, ToolCall{ID: "exec_1", Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`}),
			respondUsage("Risultato", 5, 7),
		},
	)
	rt := newTestRuntime(resolver, provider)
	ce.orderLog = order
	ledger.orderLog = order
	rt.SetCodeExecutor(ce)
	recorder := &fakeMeterRecorder{}
	rt.SetMetering(recorder, ledger, "acc")
	return rt, recorder
}

func TestChildSessionReservesBeforeStartAndSettlesOnce(t *testing.T) {
	t.Parallel()

	const poweredMS = int64(5000)
	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, poweredMS)
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	order := &billingOrderLog{}
	rt, recorder := meteredSessionRuntime(t, ce, ledger, order)
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	if steps := order.recorded(); len(steps) != 2 || steps[0] != "reserve" || steps[1] != "start" {
		t.Fatalf("billing order = %v, want exactly [reserve start]", steps)
	}
	sessions := ce.Sessions()
	if len(sessions) != 1 {
		t.Fatalf("sessions opened = %d, want 1", len(sessions))
	}
	if n := sessions[0].CloseCount(); n != 1 {
		t.Fatalf("session Close calls = %d, want 1", n)
	}
	if len(ledger.settled) != 1 || ledger.settled[0] != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("settled = %v, want exactly one settlement of the session reservation", ledger.settled)
	}
	if len(ledger.released) != 0 {
		t.Fatalf("released = %v, want none on the success path", ledger.released)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Cost != nil {
		t.Fatalf("observation = %+v, want completed without an invented cost", observed)
	}
	if observed.Units["sprite_ms"] != poweredMS {
		t.Fatalf("observation sprite_ms = %v, want %d", observed.Units["sprite_ms"], poweredMS)
	}
	if completion.Usage.SpriteCPUMs != poweredMS {
		t.Fatalf("aggregated sprite cpu ms = %d, want exactly the session powered ms (no one-off plus session double count)", completion.Usage.SpriteCPUMs)
	}
}

func TestChildSessionRecorderMissingNeverStartsSession(t *testing.T) {
	t.Parallel()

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
		[]providerHandler{
			respondUsage("Risultato", 30, 40),
		},
	)
	rt := newTestRuntime(resolver, provider)
	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
	rt.SetCodeExecutor(ce)
	ledger := &deniedMeterLedger{}
	rt.SetMetering(nil, ledger, "acc")
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	if ledger.reserveCalls != 0 {
		t.Fatalf("reserve calls = %d, want 0 (recorder checked before reserve)", ledger.reserveCalls)
	}
	if calls := ce.StartCalls(); calls != 0 {
		t.Fatalf("StartSession calls = %d, want 0 with a missing usage recorder", calls)
	}
	if sessions := ce.Sessions(); len(sessions) != 0 {
		t.Fatalf("sessions opened = %d, want 0", len(sessions))
	}
	if len(ce.SharedReqs()) != 0 {
		t.Fatal("shared executor used after a missing-recorder refusal")
	}
	if completion.Usage.SpriteCPUMs != 0 {
		t.Fatalf("sprite cpu ms = %d, want 0", completion.Usage.SpriteCPUMs)
	}
}

func TestChildSessionStartFailureKeepsReservationUnknown(t *testing.T) {
	t.Parallel()

	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
	ce.setStartErr(errors.New("provider unreachable"))
	ledger := &fakeMeterLedger{uniqueIDs: true, reservation: spriteReservation()}
	rt, recorder := meteredSessionRuntime(t, ce, ledger, &billingOrderLog{})
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(context.Background(), testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded (start failure falls back)", completion.Status)
	}
	if calls := ce.StartCalls(); calls != 1 {
		t.Fatalf("StartSession calls = %d, want 1", calls)
	}
	if len(ce.SharedReqs()) != 1 {
		t.Fatalf("shared executor execs = %d, want 1 (fallback path)", len(ce.SharedReqs()))
	}
	if len(ledger.reserved) != 2 {
		t.Fatalf("reservations = %v, want two distinct holds: the session start and the separate fallback exec", ledger.reserved)
	}
	sessionReservation, fallbackReservation := ledger.reserved[0], ledger.reserved[1]
	for _, id := range ledger.settled {
		if id == sessionReservation {
			t.Fatalf("settled = %v, the reservation behind an unknown start outcome must never settle", ledger.settled)
		}
	}
	for _, id := range ledger.released {
		if id == sessionReservation {
			t.Fatalf("released = %v, the reservation behind an unknown start outcome must never release", ledger.released)
		}
	}
	if len(ledger.settled) != 1 || ledger.settled[0] != fallbackReservation {
		t.Fatalf("settled = %v, want exactly the separate fallback reservation %s", ledger.settled, fallbackReservation)
	}
	if len(ledger.released) != 0 {
		t.Fatalf("released = %v, want none: the unknown start hold stays untouched and the fallback settles its own", ledger.released)
	}
	if len(recorder.finish) != 2 {
		t.Fatalf("observations = %+v, want one per metered hold (unknown session start, fallback exec)", recorder.finish)
	}
	if observations := recorder.finish[0]; observations.Status != "outcome_unknown" || observations.ErrorCode != "provider_outcome_unknown" {
		t.Fatalf("session observation = %+v, want outcome_unknown without inventing non-submission", observations)
	}
	if observations := recorder.finish[1]; observations.Status != "completed" {
		t.Fatalf("fallback observation = %+v, want completed for the separately settled exec", observations)
	}
	if completion.Usage.SpriteCPUMs != 7 {
		t.Fatalf("aggregated sprite cpu ms = %d, want 7 (fallback per-exec accumulation)", completion.Usage.SpriteCPUMs)
	}
}

type cancelledBeforeSessionResolver struct {
	*fakeResolver
	cancel context.CancelFunc
	once   sync.Once
}

func (r *cancelledBeforeSessionResolver) ResolveMemberModel(ctx context.Context, member AgentDefinition, parentEffective string) (string, error) {
	r.once.Do(r.cancel)
	return r.fakeResolver.ResolveMemberModel(ctx, member, parentEffective)
}

func TestChildSessionNotStartedWhenTurnCancelledBeforeStart(t *testing.T) {
	t.Parallel()

	rootCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	team := testTeam(PermissionSet{"execute": true}, member("researcher", PermissionSet{"execute": true}))
	fake := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	resolver := &cancelledBeforeSessionResolver{fakeResolver: fake, cancel: cancel}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Esegui", "Esegui X", "researcher", "", false)),
			respondUsage("Sintesi", 50, 60),
		},
		[]providerHandler{
			respondUsage("Risultato", 30, 40),
		},
	)
	rt := newTestRuntime(resolver, provider)
	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, 5000)
	rt.SetCodeExecutor(ce)
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt.SetMetering(recorder, ledger, "acc")
	buf := &EventBuffer{}

	completion, err := rt.ExecuteTurn(rootCtx, testRequest("cht_1", testUser("Ciao")), buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusCanceled {
		t.Fatalf("completion.Status = %q, want cancelled", completion.Status)
	}
	if calls := ce.StartCalls(); calls != 0 {
		t.Fatalf("StartSession calls = %d, want 0 after a provable pre-start cancellation", calls)
	}
	if sessions := ce.Sessions(); len(sessions) != 0 {
		t.Fatalf("sessions opened = %d, want 0", len(sessions))
	}
	if len(ledger.settled) != 0 {
		t.Fatalf("settled = %v, want none", ledger.settled)
	}
	if len(ledger.released) != 1 || ledger.released[0] != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("released = %v, want exactly one release of the unsubmitted reservation", ledger.released)
	}
	observed := recorder.lastObservation()
	if observed.Status != "cancelled" || observed.ErrorCode != "provider_not_submitted" {
		t.Fatalf("observation = %+v, want cancelled/provider_not_submitted from real proof", observed)
	}
	if completion.Usage.SpriteCPUMs != 0 {
		t.Fatalf("sprite cpu ms = %d, want 0", completion.Usage.SpriteCPUMs)
	}
}

func TestChildSessionCancelClosesAndSettlesOnce(t *testing.T) {
	t.Parallel()

	team := testTeam(PermissionSet{"execute": true}, member("researcher", PermissionSet{"execute": true}))
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	childEntered := make(chan struct{}, 1)
	childHandler := func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
		childEntered <- struct{}{}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
		return respondUsage("Risultato", 5, 7)(ctx, providerCall{model: "sub-model"})
	}
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Esegui", "Esegui X", "researcher", "", false)),
			respondUsage("Sintesi", 50, 60),
		},
		[]providerHandler{childHandler},
	)
	rt := newTestRuntime(resolver, provider)
	const poweredMS = int64(5000)
	ce := newSessionCapableExecutor(sprites.ExecResult{Stdout: "ok", CPUMs: 7, RAMGBMs: 3}, poweredMS)
	rt.SetCodeExecutor(ce)
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt.SetMetering(recorder, ledger, "acc")
	req := testRequest("cht_cancel", testUser("Ciao"))
	req.CompletionID = "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	buf := &EventBuffer{}
	done := make(chan turnResult, 1)
	go func() {
		c, err := rt.ExecuteTurn(context.Background(), req, buf)
		done <- turnResult{completion: c, err: err}
	}()
	waitForCalls(t, provider, 2)
	<-childEntered
	interrupted := make(chan bool, 1)
	go func() { interrupted <- rt.InterruptTurn("cht_cancel", req.CompletionID) }()

	res := waitTurn(t, done)
	if !<-interrupted {
		t.Error("InterruptTurn() = false, want the interrupt admitted")
	}
	if res.completion.Status != StatusFailed {
		t.Fatalf("completion.Status = %q, want failed (interrupted)", res.completion.Status)
	}
	if n := ce.Sessions()[0].CloseCount(); n != 1 {
		t.Fatalf("session Close calls = %d, want 1 after cancellation", n)
	}
	if len(ledger.settled) != 1 || ledger.settled[0] != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Fatalf("settled = %v, want exactly one settlement after cancellation", ledger.settled)
	}
	if len(ledger.released) != 0 {
		t.Fatalf("released = %v, want none: the cancelled session holds real powered usage", ledger.released)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Units["sprite_ms"] != poweredMS {
		t.Fatalf("observation = %+v, want completed with the powered session ms", observed)
	}
	if res.completion.Usage.SpriteCPUMs != poweredMS {
		t.Fatalf("aggregated sprite cpu ms = %d, want %d", res.completion.Usage.SpriteCPUMs, poweredMS)
	}
}
