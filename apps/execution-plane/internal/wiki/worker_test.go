package wiki

import (
	"context"
	"errors"
	"testing"
)

func TestInboxFailureOutcomeSeparatesDeferredAndPermanentFailures(t *testing.T) {
	for _, tc := range []struct {
		code   string
		status string
		stored string
	}{
		{code: "transient_failure", status: "deferred", stored: "transient_failure"},
		{code: "storage_unavailable", status: "deferred", stored: "storage_unavailable"},
		{code: "internal_error", status: "deferred", stored: "internal_error"},
		{code: "source_withdrawn", status: "withdrawn", stored: ""},
		{code: "source_changed", status: "failed", stored: "summary_source_changed"},
		{code: "source_unavailable", status: "failed", stored: "source_unavailable"},
		{code: "summary_checkpoint_invalid", status: "failed", stored: "summary_checkpoint_invalid"},
		{code: "summary_provider_unavailable", status: "failed", stored: "summary_provider_unavailable"},
		{code: "summary_model_mismatch", status: "failed", stored: "summary_model_mismatch"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			status, stored := inboxFailureOutcome(&DomainError{Code: tc.code})
			if status != tc.status || stored != tc.stored {
				t.Fatalf("status=%s stored=%s", status, stored)
			}
		})
	}
}

func TestSummaryCheckpointErrorCodePrefersStoredCode(t *testing.T) {
	if code := summaryCheckpointErrorCode(SummaryCheckpoint{ErrorCode: "summary_provider_failed"}, "summary_failed"); code != "summary_provider_failed" {
		t.Fatal(code)
	}
	if code := summaryCheckpointErrorCode(SummaryCheckpoint{}, "summary_failed"); code != "summary_failed" {
		t.Fatal(code)
	}
}

func TestInboxDomainFailurePreservesCancellationAndLeaseLoss(t *testing.T) {
	worker := &Worker{}
	leaseLost := &DomainError{Code: "lease_lost"}
	if err := worker.handleInboxDomainFailure(context.Background(), actor("inbox"), AssignedFile{ID: "file"}, leaseLost); !errors.Is(err, leaseLost) {
		t.Fatalf("lease loss was not returned unchanged: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	domainErr := &DomainError{Code: "source_unavailable"}
	if err := worker.handleInboxDomainFailure(ctx, actor("inbox"), AssignedFile{ID: "file"}, domainErr); !errors.Is(err, context.Canceled) || !errors.Is(err, domainErr) {
		t.Fatalf("cancellation was not joined with the domain failure: %v", err)
	}
}
