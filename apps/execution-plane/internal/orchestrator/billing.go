package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const (
	BillingCodeDenied   = "billing_denied"
	BillingCodeUnquote  = "billing_quote_unavailable"
	BillingCodeUnavail  = "billing_unavailable"
	BillingCodeRecorder = "billing_recorder_missing"

	BillingCodeSpriteUnconfigured = "sprites_not_configured"

	spriteMeterOperation   = "sprite_exec"
	spriteSessionOperation = "sprite_session"
)

type BillingLedger interface {
	Enabled() bool
	Reserve(ctx context.Context, intent usage.Intent, operation string) (billing.Reservation, error)
	Settle(ctx context.Context, intent usage.Intent, reservationID string) (billing.Settlement, []billing.Notice, error)
	Release(ctx context.Context, intent usage.Intent, reservationID string) error
}

type BillingNotifier interface {
	EmitBillingNotice(ctx context.Context, notice billing.Notice)
}

type metering struct {
	recorder usage.Recorder
	ledger   BillingLedger
	account  string
}

func (rt *Runtime) SetMetering(recorder usage.Recorder, ledger BillingLedger, account string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.meter = &metering{recorder: recorder, ledger: ledger, account: account}
}

func (rt *Runtime) SetBillingNotifier(notifier BillingNotifier) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.billingNotifier = notifier
}

func (rt *Runtime) meteringRef() *metering {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.meter
}

func (rt *Runtime) billingNotifierRef() BillingNotifier {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.billingNotifier
}

func mapBillingError(err error) error {
	if err == nil {
		return nil
	}
	var denial *billing.DenialError
	if errors.As(err, &denial) {
		return &codedError{code: BillingCodeDenied, err: fmt.Errorf("billing: %s (%s)", denial.Notice.Type, denial.Code)}
	}
	var remote *billing.Error
	if errors.As(err, &remote) {
		switch {
		case remote.Status == 503 && remote.Code == BillingCodeUnquote:
			return &codedError{code: BillingCodeUnquote, err: errors.New("billing: quote unavailable for paid operation")}
		case remote.Status >= 500:
			return &codedError{code: BillingCodeUnavail, err: errors.New("billing: control-plane unavailable")}
		}
	}
	if errors.Is(err, billing.ErrNotConfigured) || errors.Is(err, billing.ErrDisabled) {
		return &codedError{code: BillingCodeUnavail, err: errors.New("billing: control-plane unavailable")}
	}
	if errors.Is(err, usage.ErrUntracked) {
		return &codedError{code: BillingCodeRecorder, err: fmt.Errorf("billing: %v", err)}
	}
	return err
}

func billingToolCode(err error) string {
	var coded *codedError
	if errors.As(err, &coded) {
		return coded.code
	}
	return billing.FailureCode(err)
}

func deniedObservation(err error) usage.Observation {
	return billing.DeniedObservation(err)
}

func toolDenied(err error) error {
	return toolErr(billingToolCode(mapBillingError(err)), "paid operation refused: "+billingFailureReason(err))
}

func (rt *Runtime) notifyBillingNotices(ctx context.Context, notices []billing.Notice) {
	notifier := rt.billingNotifierRef()
	if notifier == nil {
		return
	}
	for _, notice := range notices {
		notifier.EmitBillingNotice(ctx, notice)
	}
}

func (rt *Runtime) notifyBillingDenial(ctx context.Context, err error) {
	var denial *billing.DenialError
	if !errors.As(err, &denial) {
		return
	}
	rt.notifyBillingNotices(ctx, []billing.Notice{denial.Notice})
}

func (rt *Runtime) meterTool(ctx context.Context, provider, operation, model string, call func(context.Context) (json.Number, bool, error)) (json.Number, bool, error) {
	meter := rt.meteringRef()
	if meter == nil || meter.ledger == nil || !meter.ledger.Enabled() {
		return call(ctx)
	}
	if meter.recorder == nil {
		return "", false, toolErr(BillingCodeRecorder, "paid operation refused: usage recorder missing")
	}
	opCtx := usage.WithOperation(ctx, operation)
	intent, err := usage.Prepare(opCtx, meter.recorder, provider, meter.account, model, "")
	if err != nil {
		return "", false, toolErr(BillingCodeRecorder, "paid operation refused: invocation could not be recorded")
	}
	reservation, resErr := meter.ledger.Reserve(opCtx, intent, operation)
	if resErr != nil {
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(opCtx), 10*time.Second)
		defer cancel()
		_ = usage.Complete(finishCtx, meter.recorder, intent, billing.DeniedObservation(resErr))
		rt.notifyBillingDenial(opCtx, resErr)
		return "", false, toolDenied(resErr)
	}
	cost, costFound, callErr := call(opCtx)
	observed := usage.Observation{Status: "completed", FinishedAt: time.Now().UTC()}
	if costFound {
		if exact, err := usage.Decimal(cost); err == nil && exact != nil {
			observed.Cost = exact
			observed.Currency = "USD"
		}
	}
	if callErr != nil {
		observed.Status = "outcome_unknown"
		observed.ErrorCode = "provider_outcome_unknown"
		var te *toolError
		if errors.As(callErr, &te) {
			if strings.HasPrefix(te.code, "http_") {
				observed.Status = "failed"
				observed.ErrorCode = te.code
			} else if te.code == "exa_not_configured" || te.code == "invalid_args" {
				if releaseErr := rt.completeNoCallAndRelease(opCtx, meter, intent, reservation.ReservationID); releaseErr != nil {
					callErr = errors.Join(callErr, releaseErr)
				}
				return cost, costFound, callErr
			}
		}
	}
	if err := usage.Complete(opCtx, meter.recorder, intent, observed); err != nil {
		callErr = errors.Join(callErr, err)
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(opCtx), 10*time.Second)
	defer cancel()
	if _, notices, settleErr := meter.ledger.Settle(settleCtx, intent, reservation.ReservationID); settleErr != nil {
		callErr = errors.Join(callErr, settleErr)
	} else {
		rt.notifyBillingNotices(opCtx, notices)
	}
	return cost, costFound, callErr
}

func (rt *Runtime) meterExa(ctx context.Context, operation string, call func(context.Context) (string, error)) (string, error) {
	side := &exaMeter{}
	meteredCtx := context.WithValue(ctx, exaMeterKey{}, side)
	_, _, err := rt.meterTool(meteredCtx, "exa", operation, strings.TrimPrefix(operation, "exa_"), func(ctx context.Context) (json.Number, bool, error) {
		content, callErr := call(ctx)
		side.content = content
		return side.cost, side.found, callErr
	})
	return side.content, err
}

type exaMeterKey struct{}

type exaMeter struct {
	cost    json.Number
	found   bool
	content string
}

func captureExaCost(ctx context.Context, record map[string]any) {
	side, ok := ctx.Value(exaMeterKey{}).(*exaMeter)
	if !ok || side == nil || record == nil {
		return
	}
	if cost, found := findExaCostDollars(record); found {
		side.cost = cost
		side.found = true
	}
}

func findExaCostDollars(record map[string]any) (json.Number, bool) {
	return exaBillableCost(record["costDollars"])
}

func exaBillableCost(value any) (json.Number, bool) {
	switch cost := value.(type) {
	case json.Number:
		return exaBillableNumber(cost)
	case float64:
		return exaBillableNumber(json.Number(fmt.Sprintf("%.12f", cost)))
	case map[string]any:
		return exaBillableCost(cost["total"])
	}
	return "", false
}

func exaBillableNumber(raw json.Number) (json.Number, bool) {
	if raw == "" {
		return "", false
	}
	if _, err := usage.Decimal(raw); err != nil {
		return "", false
	}
	return raw, true
}

func (rt *Runtime) spriteCredentialsReady() error {
	return executorCredentialsReady(rt.CodeExecutor())
}

func executorCredentialsReady(ce CodeExecutor) error {
	checker, ok := ce.(readinessChecker)
	if !ok {
		return nil
	}
	if err := checker.Ready(); err != nil {
		return toolErr(BillingCodeSpriteUnconfigured, "paid operation refused: sandbox credentials not configured")
	}
	return nil
}

func (rt *Runtime) meterSpriteExec(ctx context.Context, ce CodeExecutor, call func(context.Context) (sprites.ExecResult, error)) (sprites.ExecResult, error) {
	if err := executorCredentialsReady(ce); err != nil {
		return sprites.ExecResult{}, err
	}
	meter := rt.meteringRef()
	if meter == nil || meter.ledger == nil || !meter.ledger.Enabled() {
		return call(ctx)
	}
	if meter.recorder == nil {
		return sprites.ExecResult{}, toolErr(BillingCodeRecorder, "paid operation refused: usage recorder missing")
	}
	var result sprites.ExecResult
	_, err := rt.meterUnits(ctx, "sprites", spriteMeterOperation, spriteMeterOperation, func(opCtx context.Context) (map[string]any, error) {
		var callErr error
		result, callErr = call(opCtx)
		return map[string]any{"sprite_ms": result.CPUMs, "sprite_ram_gb_ms": result.RAMGBMs}, callErr
	})
	return result, err
}

var errSpriteToolLimits = errors.New("billing: sprite tool limits missing or unusable")

func (rt *Runtime) reserveSpriteSession(ctx context.Context) (usage.Intent, billing.Reservation, error) {
	if err := rt.spriteCredentialsReady(); err != nil {
		return usage.Intent{}, billing.Reservation{}, err
	}
	meter := rt.meteringRef()
	if meter == nil || meter.ledger == nil || !meter.ledger.Enabled() {
		return usage.Intent{}, billing.Reservation{}, nil
	}
	if meter.recorder == nil {
		return usage.Intent{}, billing.Reservation{}, toolErr(BillingCodeRecorder, "paid operation refused: usage recorder missing")
	}
	opCtx := usage.WithOperation(ctx, spriteSessionOperation)
	intent, err := usage.Prepare(opCtx, meter.recorder, "sprites", meter.account, spriteSessionOperation, "")
	if err != nil {
		return usage.Intent{}, billing.Reservation{}, err
	}
	reservation, resErr := meter.ledger.Reserve(opCtx, intent, spriteSessionOperation)
	if resErr != nil {
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(opCtx), 10*time.Second)
		defer cancel()
		_ = usage.Complete(finishCtx, meter.recorder, intent, billing.DeniedObservation(resErr))
		rt.notifyBillingDenial(opCtx, resErr)
		return usage.Intent{}, billing.Reservation{}, resErr
	}
	if _, bounded := reservation.ToolLimits.ExecutionWindow(); !bounded {
		releaseErr := rt.releaseNotSubmittedSpriteSession(opCtx, intent, reservation.ReservationID)
		if releaseErr != nil {
			return usage.Intent{}, billing.Reservation{}, errors.Join(&codedError{code: BillingCodeUnavail, err: errSpriteToolLimits}, releaseErr)
		}
		return usage.Intent{}, billing.Reservation{}, &codedError{code: BillingCodeUnavail, err: errSpriteToolLimits}
	}
	return intent, reservation, nil
}

func (rt *Runtime) settleSpriteSession(ctx context.Context, intent usage.Intent, reservationID string, poweredMS, ramGBms int64) {
	if intent.ID == "" || reservationID == "" {
		return
	}
	meter := rt.meteringRef()
	if meter == nil || meter.recorder == nil {
		return
	}
	observed := usage.Observation{Status: "completed", FinishedAt: time.Now().UTC(), Units: map[string]any{"sprite_ms": poweredMS, "sprite_ram_gb_ms": ramGBms}}
	_ = usage.Complete(ctx, meter.recorder, intent, observed)
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, notices, settleErr := meter.ledger.Settle(settleCtx, intent, reservationID); settleErr == nil {
		rt.notifyBillingNotices(settleCtx, notices)
	}
}

func (rt *Runtime) recordUnknownSpriteSessionOutcome(ctx context.Context, intent usage.Intent, reservationID string) {
	if intent.ID == "" || reservationID == "" {
		return
	}
	meter := rt.meteringRef()
	if meter == nil || meter.recorder == nil {
		return
	}
	observed := usage.Observation{Status: "outcome_unknown", ErrorCode: "provider_outcome_unknown", FinishedAt: time.Now().UTC()}
	_ = usage.Complete(ctx, meter.recorder, intent, observed)
}

func (rt *Runtime) completeNoCallAndRelease(ctx context.Context, meter *metering, intent usage.Intent, reservationID string) error {
	if err := usage.Complete(ctx, meter.recorder, intent, usage.NoCallObservation()); err != nil {
		return err
	}
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return meter.ledger.Release(releaseCtx, intent, reservationID)
}

func (rt *Runtime) releaseNotSubmittedSpriteSession(ctx context.Context, intent usage.Intent, reservationID string) error {
	if intent.ID == "" || reservationID == "" {
		return nil
	}
	meter := rt.meteringRef()
	if meter == nil || meter.recorder == nil || meter.ledger == nil {
		return usage.ErrUntracked
	}
	return rt.completeNoCallAndRelease(ctx, meter, intent, reservationID)
}

func (rt *Runtime) meterUnits(ctx context.Context, provider, operation, model string, call func(context.Context) (map[string]any, error)) (map[string]any, error) {
	meter := rt.meteringRef()
	if meter == nil || meter.ledger == nil || !meter.ledger.Enabled() {
		return call(ctx)
	}
	if meter.recorder == nil {
		return nil, toolErr(BillingCodeRecorder, "paid operation refused: usage recorder missing")
	}
	opCtx := usage.WithOperation(ctx, operation)
	intent, err := usage.Prepare(opCtx, meter.recorder, provider, meter.account, model, "")
	if err != nil {
		return nil, toolErr(BillingCodeRecorder, "paid operation refused: invocation could not be recorded")
	}
	reservation, resErr := meter.ledger.Reserve(opCtx, intent, operation)
	if resErr != nil {
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(opCtx), 10*time.Second)
		defer cancel()
		_ = usage.Complete(finishCtx, meter.recorder, intent, billing.DeniedObservation(resErr))
		rt.notifyBillingDenial(opCtx, resErr)
		return nil, toolDenied(resErr)
	}
	window, bounded := reservation.ToolLimits.ExecutionWindow()
	if !bounded {
		releaseErr := rt.releaseNotSubmittedSpriteSession(opCtx, intent, reservation.ReservationID)
		boundsErr := toolDenied(&codedError{code: BillingCodeUnavail, err: errSpriteToolLimits})
		return nil, errors.Join(boundsErr, releaseErr)
	}
	callCtx, callCancel := context.WithTimeout(opCtx, window)
	defer callCancel()
	units, callErr := call(callCtx)
	if callErr != nil {
		observed := usage.Observation{Status: "outcome_unknown", ErrorCode: "provider_outcome_unknown", FinishedAt: time.Now().UTC()}
		if err := usage.Complete(opCtx, meter.recorder, intent, observed); err != nil {
			callErr = errors.Join(callErr, err)
		}
		return nil, callErr
	}
	observed := usage.Observation{Status: "completed", FinishedAt: time.Now().UTC()}
	if units != nil {
		observed.Units = units
	}
	if err := usage.Complete(opCtx, meter.recorder, intent, observed); err != nil {
		callErr = errors.Join(callErr, err)
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(opCtx), 10*time.Second)
	defer cancel()
	if _, notices, settleErr := meter.ledger.Settle(settleCtx, intent, reservation.ReservationID); settleErr != nil {
		callErr = errors.Join(callErr, settleErr)
	} else {
		rt.notifyBillingNotices(opCtx, notices)
	}
	return units, callErr
}

func billingFailureReason(err error) string {
	var denial *billing.DenialError
	if errors.As(err, &denial) {
		return denial.Code
	}
	var coded *codedError
	if errors.As(err, &coded) {
		return coded.code
	}
	return BillingCodeUnavail
}

func noticeEvent(notice billing.Notice) (Event, bool) {
	if !billing.ValidExternalID(notice.ID) || (notice.Type != EventBillingLimitReached && notice.Type != EventBillingCreditExhausted) {
		return Event{}, false
	}
	if !notice.MoneyValid() || notice.Type == EventBillingCreditExhausted && notice.Scoped() || notice.Type == EventBillingLimitReached && !notice.Scoped() {
		return Event{}, false
	}
	payload := map[string]any{"reason": notice.Reason, "scope": notice.Scope, "currency": notice.Currency}
	if notice.Type == EventBillingLimitReached {
		if notice.ResetAt != nil && *notice.ResetAt != "" {
			payload["reset_at"] = *notice.ResetAt
		}
		if notice.Scoped() {
			if notice.Amount != nil && *notice.Amount != "" {
				payload["amount"] = *notice.Amount
			}
			if notice.Remaining != nil && *notice.Remaining != "" {
				payload["remaining"] = *notice.Remaining
			}
		}
	}
	return Event{V: 3, ID: notice.ID, Timestamp: time.Now().UTC(), Type: notice.Type, Payload: payload}, true
}

func BillingNoticeEvent(notice billing.Notice) (Event, bool) {
	return noticeEvent(notice)
}

func (st *turnState) emitBillingNotice(notice billing.Notice) error {
	event, ok := noticeEvent(notice)
	if !ok {
		return nil
	}
	st.billingNoticeMu.Lock()
	defer st.billingNoticeMu.Unlock()
	if st.billingNoticeIDs == nil {
		st.billingNoticeIDs = make(map[string]struct{})
	}
	if _, seen := st.billingNoticeIDs[event.ID]; seen {
		return nil
	}
	st.billingNoticeIDs[event.ID] = struct{}{}
	if err := st.lifecycle.emitRaw(event); err != nil {
		delete(st.billingNoticeIDs, event.ID)
		return err
	}
	return nil
}

func (st *turnState) emitBillingFailure(err error) error {
	var denial *billing.DenialError
	if !errors.As(err, &denial) {
		return nil
	}
	return st.emitBillingNotice(denial.Notice)
}

func (st *turnState) emitBillingSettlement(notices []billing.Notice) error {
	for _, notice := range notices {
		if err := st.emitBillingNotice(notice); err != nil {
			return err
		}
	}
	return nil
}
