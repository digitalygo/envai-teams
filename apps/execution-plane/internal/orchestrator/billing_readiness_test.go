package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func unconfiguredSpriteRuntime() (*Runtime, *sprites.Client, *fakeMeterRecorder, *fakeMeterLedger) {
	rt := &Runtime{}
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt.SetMetering(recorder, ledger, "acc")
	ce := sprites.New(sprites.Config{})
	rt.SetCodeExecutor(ce)
	return rt, ce, recorder, ledger
}

func TestMeterSpriteExecWithoutTokenBlocksBeforeReserve(t *testing.T) {
	t.Parallel()

	rt, ce, recorder, ledger := unconfiguredSpriteRuntime()
	calls := 0
	_, err := rt.meterSpriteExec(context.Background(), ce, func(context.Context) (sprites.ExecResult, error) {
		calls++
		return sprites.ExecResult{}, nil
	})

	var te *toolError
	if !errors.As(err, &te) || te.code != BillingCodeSpriteUnconfigured {
		t.Fatalf("meterSpriteExec error = %v, want toolError code %s", err, BillingCodeSpriteUnconfigured)
	}
	if te.message != "paid operation refused: sandbox credentials not configured" {
		t.Errorf("error message = %q, want a stable structured-safe refusal", te.message)
	}
	if calls != 0 {
		t.Errorf("provider calls = %d, want 0", calls)
	}
	if len(recorder.begin) != 0 || len(recorder.finish) != 0 {
		t.Errorf("recorder calls = begin %d finish %d, want 0 before any reservation", len(recorder.begin), len(recorder.finish))
	}
	if len(ledger.reserved) != 0 || len(ledger.settled) != 0 || len(ledger.released) != 0 {
		t.Errorf("ledger calls = reserved %v settled %v released %v, want none", ledger.reserved, ledger.settled, ledger.released)
	}
}

func TestReserveSpriteSessionWithoutTokenBlocksBeforeReserve(t *testing.T) {
	t.Parallel()

	rt, _, recorder, ledger := unconfiguredSpriteRuntime()
	intent, reservation, err := rt.reserveSpriteSession(context.Background())

	var te *toolError
	if !errors.As(err, &te) || te.code != BillingCodeSpriteUnconfigured {
		t.Fatalf("reserveSpriteSession error = %v, want toolError code %s", err, BillingCodeSpriteUnconfigured)
	}
	if intent != (usage.Intent{}) || reservation != (billing.Reservation{}) {
		t.Errorf("reserveSpriteSession returned intent %+v reservation %+v, want zero values", intent, reservation)
	}
	if len(recorder.begin) != 0 || len(recorder.finish) != 0 {
		t.Errorf("recorder calls = begin %d finish %d, want 0", len(recorder.begin), len(recorder.finish))
	}
	if len(ledger.reserved) != 0 || len(ledger.settled) != 0 || len(ledger.released) != 0 {
		t.Errorf("ledger calls = reserved %v settled %v released %v, want none", ledger.reserved, ledger.settled, ledger.released)
	}
}

func TestMeterSpriteExecConfiguredTokenPreservesMeteredFlow(t *testing.T) {
	t.Parallel()

	rt := &Runtime{}
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt.SetMetering(recorder, ledger, "acc")
	ce := sprites.New(sprites.Config{Token: "tok"})
	rt.SetCodeExecutor(ce)
	calls := 0
	res, err := rt.meterSpriteExec(meterScopeContext(), ce, func(context.Context) (sprites.ExecResult, error) {
		calls++
		return sprites.ExecResult{Stdout: "ok", CPUMs: 10, RAMGBMs: 5}, nil
	})

	if err != nil {
		t.Fatalf("meterSpriteExec error = %v, want nil", err)
	}
	if calls != 1 || res.Stdout != "ok" {
		t.Errorf("provider calls = %d result = %+v, want exactly one call returning the result", calls, res)
	}
	if len(ledger.reserved) != 1 || len(ledger.settled) != 1 {
		t.Errorf("ledger calls = reserved %v settled %v, want one reserve and one settle", ledger.reserved, ledger.settled)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" {
		t.Errorf("observation status = %q, want completed", observed.Status)
	}
}

func TestMeterSpriteExecWithoutReadinessCheckerStaysMetered(t *testing.T) {
	t.Parallel()

	rt := &Runtime{}
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: spriteReservation()}
	rt.SetMetering(recorder, ledger, "acc")
	ce := &fakeCodeExecutor{res: sprites.ExecResult{Stdout: "fake", CPUMs: 3}}
	rt.SetCodeExecutor(ce)

	res, err := rt.meterSpriteExec(meterScopeContext(), ce, func(opCtx context.Context) (sprites.ExecResult, error) {
		return ce.Exec(opCtx, sprites.ExecRequest{Code: "print(1)", Language: "python"})
	})
	if err != nil {
		t.Fatalf("meterSpriteExec error = %v, want nil for an executor without readiness", err)
	}
	if res.Stdout != "fake" {
		t.Errorf("result = %+v, want the fake executor output", res)
	}
	if len(ledger.reserved) != 1 || len(ledger.settled) != 1 {
		t.Errorf("ledger calls = reserved %v settled %v, want the unchanged metered flow", ledger.reserved, ledger.settled)
	}
	if reqs := ce.Reqs(); len(reqs) != 1 {
		t.Errorf("exec calls = %d, want 1", len(reqs))
	}
}

func TestExecuteToolWithoutTokenSurfacesTypedCode(t *testing.T) {
	t.Parallel()

	rt := &Runtime{}
	rt.SetMetering(&fakeMeterRecorder{}, &fakeMeterLedger{reservation: spriteReservation()}, "acc")
	content, kind, isError, usage := rt.executeSubagentTool(
		meterScopeContext(), nil, sprites.New(sprites.Config{}),
		ToolCall{Name: "execute", Arguments: `{"code":"print(1)","language":"python"}`},
	)
	if !isError {
		t.Fatalf("execute content = %s, want an error", content)
	}
	if kind != ToolKindCode {
		t.Errorf("kind = %q, want code", kind)
	}
	if !strings.Contains(content, `"sprites_not_configured"`) {
		t.Errorf("execute error = %s, want the sprites_not_configured code", content)
	}
	if !strings.Contains(content, "sandbox credentials not configured") {
		t.Errorf("execute error = %s, want a structured-safe refusal without credential material", content)
	}
	if usage != nil {
		t.Errorf("usage = %v, want nil on refusal", usage)
	}
}

func TestFinishExecuteToolMapsSentinelToTypedCode(t *testing.T) {
	t.Parallel()

	content, _, isError, _ := finishExecuteTool(sprites.ExecResult{}, fmt.Errorf("wrapped: %w", sprites.ErrNotConfigured))
	if !isError || !strings.Contains(content, `"sprites_not_configured"`) {
		t.Errorf("finishExecuteTool error = %s isError = %v, want the sprites_not_configured code", content, isError)
	}

	content, _, isError, _ = finishExecuteTool(sprites.ExecResult{}, errors.New("sprite exploded"))
	if !isError || !strings.Contains(content, `"exec_failed"`) {
		t.Errorf("finishExecuteTool error = %s isError = %v, want exec_failed preserved for plain errors", content, isError)
	}
}
