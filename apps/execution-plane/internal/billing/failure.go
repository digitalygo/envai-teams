package billing

import (
	"errors"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func DeniedObservation(err error) usage.Observation {
	observation := usage.Observation{Status: "failed", ErrorCode: usage.ErrorCodeBillingDenied, FinishedAt: time.Now().UTC()}
	var remote *Error
	if errors.As(err, &remote) && remote.Code != "" {
		observation.ErrorCode = remote.Code
	}
	if errors.Is(err, ErrNotConfigured) || errors.Is(err, ErrDisabled) {
		observation.ErrorCode = "billing_unavailable"
	}
	if errors.Is(err, usage.ErrUntracked) {
		observation.ErrorCode = "usage_untracked"
	}
	var denial *DenialError
	observation.BillingDeniedBeforeSubmission = observation.ErrorCode == usage.ErrorCodeBillingDenied && errors.As(err, &denial)
	return observation
}

func FailureCode(err error) string {
	var denial *DenialError
	if errors.As(err, &denial) {
		return denial.Code
	}
	var remote *Error
	if errors.As(err, &remote) && remote.Code != "" {
		return remote.Code
	}
	if errors.Is(err, ErrNotConfigured) || errors.Is(err, ErrDisabled) {
		return "billing_unavailable"
	}
	if errors.Is(err, usage.ErrUntracked) {
		return "usage_untracked"
	}
	return "billing_error"
}
