package usage

import (
	"context"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"testing"
)

func TestClassificationPrepareReauthorizesImmutablePayer(t *testing.T) {
	for _, revoked := range []bool{false, true} {
		for _, sameKey := range []bool{false, true} {
			scope := testScope()
			scope.ProjectID = ID("prj_")
			scope.APIKeyID = ID("key_")
			scope.OriginType = "classification"
			callerKey := scope.APIKeyID
			if !sameKey {
				callerKey = ID("key_")
			}
			checked := 0
			ctx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: scope.ProjectID, KeyID: callerKey}, func(_ context.Context, project, key string) error {
				checked++
				if project != scope.ProjectID || key != scope.APIKeyID {
					t.Fatal("payer changed", project, key)
				}
				if revoked {
					return errors.New("revoked")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			recorder := &memoryRecorder{}
			_, err = Prepare(WithScope(ctx, scope), recorder, "provider", "account", "model", "request")
			if checked != 1 {
				t.Fatal(checked)
			}
			if revoked {
				if !errors.Is(err, ErrUntracked) || recorder.Begins != 0 {
					t.Fatal(err, recorder)
				}
			} else if err != nil || recorder.Begins != 1 {
				t.Fatal(err, recorder)
			}
		}
	}
}
