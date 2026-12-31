package orchestrator

import (
	"context"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"testing"
)

type expiredNumericHistoryStore struct {
	*privacyTestStore
	expiredBegin bool
}

func (s expiredNumericHistoryStore) Begin(ctx context.Context, scope pii.Scope, claim pii.Claim, seed map[string]string) (pii.Snapshot, error) {
	if s.expiredBegin {
		return pii.Snapshot{}, pii.ErrExpired
	}
	return s.privacyTestStore.Begin(ctx, scope, claim, seed)
}
func (s expiredNumericHistoryStore) Save(context.Context, pii.Scope, pii.Claim, pii.Snapshot, map[string]string, map[string]string) (pii.Snapshot, error) {
	return pii.Snapshot{}, pii.ErrExpired
}

func TestRequiredFieldCannotUseExpiredDictionary(t *testing.T) {
	ctx := context.Background()
	analyzer := pagingAnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		if text == "2" {
			return "[BUILDINGNUM_1]", map[string]string{"[BUILDINGNUM_1]": "2"}, nil
		}
		return text, nil, nil
	})
	scope := pii.Scope{ProjectID: trustProjectA, WorkspaceID: "wsp_1", ChatID: "cht_1"}
	claim := pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_fixture", Fence: 1}
	for _, expiredBegin := range []bool{true, false} {
		service, err := pii.NewService(analyzer, expiredNumericHistoryStore{privacyTestStore: newPrivacyTestStore(), expiredBegin: expiredBegin})
		if err != nil {
			t.Fatal(err)
		}
		turn, err := service.Begin(ctx, scope, claim, nil)
		if expiredBegin {
			if turn != nil || !errors.Is(err, pii.ErrExpired) {
				t.Fatal("expired dictionary admitted", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := protectText(ctx, turn, "2"); !errors.Is(err, pii.ErrExpired) {
			t.Fatal("unpersisted expired dictionary mapping reached history", err)
		}
	}
}
