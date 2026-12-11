package usage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReviewOperationClaimFencesNewCallsKeepsLateEvidence(t *testing.T) {
	pool, scope := usageDB(t)
	ctx := context.Background()
	scope.OriginType = "wiki_operation"
	scope.OriginID = ID("wop_")
	scope.ChatID = ""
	scope.Phase = "inbox"
	scope.ClaimToken = ID("claim_")
	scope.ClaimFence = 1
	_, err := pool.Exec(ctx, `INSERT INTO wiki_operations(id,project_id,api_key_id,workspace_id,kind,queue_sequence,idempotency_key,payload_hash,webhook_url,status,phase,claim_token,fence,lease_expires_at) VALUES($1,$2,$3,$4,'inbox',1,$1,'test','test','running','inbox',$5,1,clock_timestamp()+interval '90 seconds')`, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.ClaimToken)
	if err != nil {
		t.Fatal(err)
	}
	r := &PGRecorder{DB: pool}
	i, err := Prepare(WithScope(ctx, scope), r, "openrouter", "account", "model", "")
	if err != nil {
		t.Fatalf("live operation rejected: %v", err)
	}
	for _, mode := range []string{"token", "fence", "phase", "owner", "workspace"} {
		forged := scope
		switch mode {
		case "token":
			forged.ClaimToken = "wrong"
		case "fence":
			forged.ClaimFence++
		case "phase":
			forged.Phase = "outbox"
		case "owner":
			forged.ProjectID = "foreign"
		case "workspace":
			forged.WorkspaceID = "foreign"
		}
		if _, err = Prepare(WithScope(ctx, forged), r, "openrouter", "account", "model", ""); !errors.Is(err, ErrUntracked) {
			t.Fatalf("%s mismatch accepted: %v", mode, err)
		}
	}
	if _, err = pool.Exec(ctx, `UPDATE wiki_operations SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, scope.OriginID); err != nil {
		t.Fatal(err)
	}
	if _, err = Prepare(WithScope(ctx, scope), r, "openrouter", "account", "model", ""); !errors.Is(err, ErrUntracked) {
		t.Fatalf("expired operation accepted: %v", err)
	}
	amount := "0.123456789012"
	if err = Complete(ctx, r, i, Observation{Status: "completed", Cost: &amount, Currency: "USD", FinishedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("late evidence lost: %v", err)
	}
}
