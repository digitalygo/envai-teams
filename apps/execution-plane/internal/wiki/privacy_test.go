package wiki

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

func TestClassifierDoesNotAbsorbPrivacyBoundaryFailure(t *testing.T) {
	provider := decisionsFunc(func(context.Context, decisions.Request) (decisions.Response, error) {
		return decisions.Response{}, pii.ErrPrivacyBoundary
	})
	classifier := &Classifier{Provider: provider}
	_, err := classifier.Query(context.Background(), Actor{}, Index{Entries: []Entry{{ID: "entry_1", Description: "safe"}}, Revision: 1}, Category{ID: "category_1", Name: "category"}, "question", 0.5)
	if !errors.Is(err, pii.ErrPrivacyBoundary) {
		t.Fatalf("privacy boundary error=%v", err)
	}
}
