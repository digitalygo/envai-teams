package completions

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
	"sync"
	"testing"
)

func attachmentInputFixture(t *testing.T, pool *pgxpool.Pool, r Record) (string, string) {
	t.Helper()
	ctx := context.Background()
	file, input := usage.ID("catt_"), usage.ID("cmi_")
	_, err := pool.Exec(ctx, `INSERT INTO chat_attachments(id,user_id,workspace_id,chat_id,idempotency_key,payload_hash,original_name,mime_type,byte_size,original_sha256,storage_disk,storage_key,lifecycle,conversion_status,expires_at) VALUES($1::text,$2,$3,$4,$1::text,repeat('a',64),'synthetic.txt','text/plain',1,repeat('a',64),'fixture',$1::text,'ready','completed',clock_timestamp()+interval '1 day')`, file, r.UserID, r.WorkspaceID, r.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal([]map[string]any{{"attachment_id": file, "revision": 1}})
	_, err = pool.Exec(ctx, `INSERT INTO chat_message_inputs(id,user_id,workspace_id,chat_id,idempotency_key,payload_hash,turn_id,message,prepared_input,manifest,retention_days,private_files,snapshot_plan,snapshot_state,snapshot_fence,snapshot_claim_token,snapshot_lease_expires_at,draft_retention_hours,created_at,updated_at) VALUES($1::text,$2,$3,$4,$1::text,repeat('b',64),$5,'read','complete synthetic attachment',$6,14,'[]','[]','ready',0,NULL,NULL,24,clock_timestamp(),clock_timestamp())`, input, r.UserID, r.WorkspaceID, r.ChatID, r.ID, manifest)
	if err != nil {
		t.Fatal(err)
	}
	return input, file
}
func TestAttachmentInputAcceptanceIsAtomicAndIdempotentAcrossGateways(t *testing.T) {
	pool, j, r := journalFixture(t)
	input, file := attachmentInputFixture(t, pool, r)
	snapshot := []byte(`[{"role":"user","content":"complete synthetic attachment","attachment":true}]`)
	ctx := context.Background()
	var wait sync.WaitGroup
	claims := make(chan Claim, 8)
	for n := 0; n < 8; n++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			claim, err := j.AcceptInput(ctx, r, input, snapshot)
			if err != nil {
				t.Error(err)
				return
			}
			claims <- claim
		}()
	}
	wait.Wait()
	close(claims)
	accepted, replayed := 0, 0
	var original Claim
	for claim := range claims {
		if claim.Replayed {
			replayed++
		} else {
			accepted++
			original = claim
		}
	}
	if accepted != 1 || replayed != 7 {
		t.Fatalf("accepted=%d replayed=%d", accepted, replayed)
	}
	var count int
	var body []byte
	var marked bool
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM execution_turn_journal WHERE chat_id=$1`, r.ChatID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if err := pool.QueryRow(ctx, `SELECT context FROM chat_contexts WHERE chat_id=$1 AND workspace_id=$2`, r.ChatID, r.WorkspaceID).Scan(&body); err != nil {
		t.Fatal(err)
	}
	var value any
	if json.Unmarshal(body, &value) != nil || len(body) == 0 {
		t.Fatal("missing durable context")
	}
	if err := pool.QueryRow(ctx, `SELECT attached_at IS NOT NULL AND expires_at>clock_timestamp()+interval '13 days' FROM chat_attachments WHERE id=$1`, file).Scan(&marked); err != nil || !marked {
		t.Fatal(marked, err)
	}
	if err := j.Finish(ctx, terminalFixture(r, original)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE chat_attachments SET withdrawn_at=clock_timestamp(),lifecycle='deleting' WHERE id=$1`, file); err != nil {
		t.Fatal(err)
	}
	claim, err := j.AcceptInput(ctx, r, input, snapshot)
	if err != nil || !claim.Replayed {
		t.Fatal("accepted replay must not reread withdrawn originals", claim, err)
	}
}
func TestAttachmentInputRejectsUnfinishedSnapshots(t *testing.T) {
	for _, state := range []string{"pending", "deleting"} {
		t.Run(state, func(t *testing.T) {
			pool, j, r := journalFixture(t)
			input, _ := attachmentInputFixture(t, pool, r)
			ctx := context.Background()
			if _, err := pool.Exec(ctx, `UPDATE chat_message_inputs SET snapshot_state=$2 WHERE id=$1`, input, state); err != nil {
				t.Fatal(err)
			}
			if _, err := j.AcceptInput(ctx, r, input, []byte(`[]`)); !errors.Is(err, ErrTurnClaim) {
				t.Fatal(err)
			}
			var accepted bool
			var count int
			if err := pool.QueryRow(ctx, `SELECT accepted_at IS NOT NULL FROM chat_message_inputs WHERE id=$1`, input).Scan(&accepted); err != nil || accepted {
				t.Fatal(accepted, err)
			}
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM execution_turn_journal WHERE turn_id=$1`, r.ID).Scan(&count); err != nil || count != 0 {
				t.Fatal(count, err)
			}
		})
	}
}

func TestAttachmentInputRollbackRejectsExpiredWithdrawnWrongRevisionAndForeignOwnership(t *testing.T) {
	for _, mutation := range []string{"expired", "withdrawn", "revision", "foreign", "retention"} {
		t.Run(mutation, func(t *testing.T) {
			pool, j, r := journalFixture(t)
			input, file := attachmentInputFixture(t, pool, r)
			ctx := context.Background()
			statement := ""
			switch mutation {
			case "expired":
				statement = `UPDATE chat_attachments SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`
			case "withdrawn":
				statement = `UPDATE chat_attachments SET withdrawn_at=clock_timestamp() WHERE id=$1`
			case "revision":
				statement = `UPDATE chat_attachments SET source_revision=2 WHERE id=$1`
			case "foreign":
				r.UserID = usage.ID("usr_")
			case "retention":
				statement = `UPDATE chat_message_inputs SET retention_days=0 WHERE id=$1`
			}
			target := file
			if mutation == "retention" {
				target = input
			}
			if statement != "" {
				if _, err := pool.Exec(ctx, statement, target); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := j.AcceptInput(ctx, r, input, []byte(`[]`)); !errors.Is(err, ErrTurnClaim) {
				t.Fatal(err)
			}
			var accepted bool
			var count int
			if err := pool.QueryRow(ctx, `SELECT accepted_at IS NOT NULL FROM chat_message_inputs WHERE id=$1`, input).Scan(&accepted); err != nil || accepted {
				t.Fatal(accepted, err)
			}
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM execution_turn_journal WHERE turn_id=$1`, r.ID).Scan(&count); err != nil || count != 0 {
				t.Fatal(count, err)
			}
		})
	}
}
