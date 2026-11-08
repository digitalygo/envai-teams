package completions

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestTaskJournalIndependentAuthorityAndParentConcurrency(t *testing.T) {
	pool, j, parent := journalFixture(t)
	ctx := context.Background()
	parentClaim, err := j.Accept(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	task := parent
	task.ID = usage.ID("cmpl_")
	taskClaim, err := j.AcceptTask(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	if taskClaim.Token == parentClaim.Token || taskClaim.TurnID == parentClaim.TurnID || taskClaim.ExecutionKind != "task" {
		t.Fatal("task reused parent claim")
	}
	another := parent
	another.ID = usage.ID("cmpl_")
	if _, err = j.Accept(ctx, another); err == nil {
		t.Fatal("multiple foreground turns admitted")
	}
	foreign := task
	foreign.ID = usage.ID("cmpl_")
	foreign.ProjectID = usage.ID("prj_")
	if _, err = j.AcceptTask(ctx, foreign); !errors.Is(err, ErrTurnClaim) {
		t.Fatal("cross-owner task admission", err)
	}
	if err = j.Finish(ctx, terminalFixture(parent, parentClaim)); err != nil {
		t.Fatal(err)
	}
	if err = j.Renew(ctx, taskClaim); err != nil {
		t.Fatal("parent completion invalidated task", err)
	}
	anotherClaim, err := j.Accept(ctx, another)
	if err != nil {
		t.Fatal("detached task blocked next foreground turn", err)
	}
	terminal := terminalFixture(task, taskClaim)
	terminal.EventType = "task.completed"
	if err = j.Finish(ctx, terminal); err != nil {
		t.Fatal(err)
	}
	if err = j.Renew(ctx, taskClaim); !errors.Is(err, ErrTurnClaim) {
		t.Fatal("finished task retained authority", err)
	}
	if err = j.Renew(ctx, anotherClaim); err != nil {
		t.Fatal("task completion invalidated new parent", err)
	}
	var status, kind string
	if err = pool.QueryRow(ctx, `SELECT status,execution_kind FROM execution_turn_journal WHERE turn_id=$1`, task.ID).Scan(&status, &kind); err != nil || status != "completed" || kind != "task" {
		t.Fatal(status, kind, err)
	}
	if err = j.Finish(ctx, terminalFixture(another, anotherClaim)); err != nil {
		t.Fatal(err)
	}
}

func TestTaskJournalRecoveryPreservesTaskIdentityAndDoesNotRestart(t *testing.T) {
	pool, j, task := journalFixture(t)
	ctx := context.Background()
	claim, err := j.AcceptTask(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, task.ID); err != nil {
		t.Fatal(err)
	}
	if err = j.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var status, event string
	var payload []byte
	if err = pool.QueryRow(ctx, `SELECT status,terminal_event_type,terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, task.ID).Scan(&status, &event, &payload); err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Data map[string]any `json:"data"`
	}
	if err = json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || event != "task.failed" || decoded.Data["task_id"] != task.ID || decoded.Data["turn_id"] != nil {
		t.Fatalf("recovery %s %s %s", status, event, payload)
	}
	if err = j.Renew(ctx, claim); !errors.Is(err, ErrTurnClaim) {
		t.Fatal("expired authority revived", err)
	}
	if err = j.Recover(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestTaskJournalRevocationClosesAuthorityWithoutFreezingAccounting(t *testing.T) {
	pool, j, task := journalFixture(t)
	ctx := context.Background()
	claim, err := j.AcceptTask(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	wrong := claim
	wrong.Token = "foreign"
	if err = j.RevokeTaskAuthority(ctx, wrong); !errors.Is(err, ErrTurnClaim) {
		t.Fatal("wrong token revoked task", err)
	}
	if err = j.RevokeTaskAuthority(ctx, claim); err != nil {
		t.Fatal(err)
	}
	var status string
	var closeRequested bool
	if err = pool.QueryRow(ctx, `SELECT j.status,s.close_requested_at IS NOT NULL FROM execution_turn_journal j JOIN ai_usage_scopes s ON s.origin_type='turn' AND s.origin_id=j.turn_id WHERE j.turn_id=$1`, task.ID).Scan(&status, &closeRequested); err != nil || status != "running" || !closeRequested {
		t.Fatal(status, closeRequested, err)
	}
	scope := usage.Scope{ProjectID: task.ProjectID, APIKeyID: task.APIKeyID, WorkspaceID: task.WorkspaceID, ChatID: task.ChatID, OriginType: "turn", OriginID: task.ID, ClaimToken: claim.Token, ClaimFence: claim.Fence, Purpose: "subagent"}
	recorder := &usage.PGRecorder{DB: pool}
	if _, err = usage.Prepare(usage.WithScope(ctx, scope), recorder, "openrouter", "fixture", "fixture/model", ""); !errors.Is(err, usage.ErrUntracked) {
		t.Fatal("revoked task started paid call", err)
	}
	terminal := terminalFixture(task, claim)
	terminal.Record.Status = StatusCanceled
	terminal.Record.FinishReason = FinishCanceled
	terminal.EventType = "task.cancelled"
	terminal.Record.Usage.PromptTokens = 17
	terminal.Record.Usage.CompletionTokens = 23
	if err = j.Finish(ctx, terminal); err != nil {
		t.Fatal(err)
	}
	var prompt, completion int
	if err = pool.QueryRow(ctx, `SELECT (usage->>'prompt_tokens')::integer,(usage->>'completion_tokens')::integer FROM completions WHERE id=$1`, task.ID).Scan(&prompt, &completion); err != nil || prompt != 17 || completion != 23 {
		t.Fatal(prompt, completion, err)
	}
}

func TestTaskJournalRejectsForgedPayerAndRevokedAdmission(t *testing.T) {
	pool, journal, task := journalFixture(t)
	ctx := context.Background()
	claim, err := journal.AcceptTask(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"project", "key", "kind"} {
		wrong := claim
		switch field {
		case "project":
			wrong.ProjectID = usage.ID("prj_")
		case "key":
			wrong.APIKeyID = usage.ID("key_")
		case "kind":
			wrong.ExecutionKind = "turn"
		}
		if err := journal.RevokeTaskAuthority(ctx, wrong); !errors.Is(err, ErrTurnClaim) {
			t.Fatalf("forged %s revoked authority: %v", field, err)
		}
		terminal := terminalFixture(task, wrong)
		terminal.EventType = "task.completed"
		if err := journal.Finish(ctx, terminal); !errors.Is(err, ErrTurnClaim) {
			t.Fatalf("forged %s persisted terminal: %v", field, err)
		}
	}
	if err := journal.Renew(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE api_keys SET revoked_at=clock_timestamp() WHERE id=$1", task.APIKeyID); err != nil {
		t.Fatal(err)
	}
	next := task
	next.ID = usage.ID("cmpl_")
	if _, err := journal.AcceptTask(ctx, next); !errors.Is(err, ErrTurnClaim) {
		t.Fatal("revoked key admitted task", err)
	}
	terminal := terminalFixture(task, claim)
	terminal.EventType = "task.completed"
	if err := journal.Finish(ctx, terminal); err != nil {
		t.Fatal("revoked payer prevented accounting", err)
	}
	var project, key string
	if err := pool.QueryRow(ctx, "SELECT project_id,api_key_id FROM completions WHERE id=$1", task.ID).Scan(&project, &key); err != nil || project != task.ProjectID || key != task.APIKeyID {
		t.Fatal(project, key, err)
	}
}
