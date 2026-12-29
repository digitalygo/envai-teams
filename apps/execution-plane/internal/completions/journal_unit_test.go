package completions

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
)

func newMockJournal(t *testing.T) (pgxmock.PgxPoolIface, *Journal) {
	t.Helper()
	db, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	spool, err := usage.NewSpool(testredis.Options(t), usage.ID("journal_unit_"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(spool.Close)
	return db, &Journal{DB: db, Spool: spool}
}

func journalRecordFixture() Record {
	return Record{
		ProtocolVersion: protocol.Current,
		ID:              usage.ID("cmpl_"),
		ProjectID:       usage.ID("prj_"),
		APIKeyID:        usage.ID("key_"),
		WorkspaceID:     usage.ID("wsp_"),
		ChatID:          usage.ID("cht_"),
		TeamID:          usage.ID("team_"),
		StartedAt:       time.Now().UTC(),
		Status:          StatusRunning,
		CostUnknown:     true,
	}
}

func expectJournalAccept(db pgxmock.PgxPoolIface, record Record) {
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM chats WHERE id=$1 AND project_id=$2 AND workspace_id=$3 AND team_id=$4 AND deleted_at IS NULL FOR UPDATE`)).
		WithArgs(record.ChatID, record.ProjectID, record.WorkspaceID, record.TeamID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(record.ChatID))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT k.id FROM api_keys k JOIN projects p ON p.id=k.project_id JOIN companies co ON co.id=p.company_id WHERE k.id=$1 AND k.project_id=$2 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp()) AND p.deleted_at IS NULL AND co.deleted_at IS NULL`)).
		WithArgs(record.APIKeyID, record.ProjectID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(record.APIKeyID))
	db.ExpectQuery(regexp.QuoteMeta(pendingContextImport)).WithArgs(record.ChatID, record.ProjectID, record.WorkspaceID).WillReturnRows(pgxmock.NewRows([]string{"digest", "key", "pending", "context", "summary_consumed"}).AddRow("", "", false, nil, false))
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,completion_payload,execution_kind,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,1,clock_timestamp()+interval '90 seconds','running',$8,$9,$10,clock_timestamp(),clock_timestamp())`)).
		WithArgs(record.ID, record.ChatID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.TeamID, pgxmock.AnyArg(), record.StartedAt, pgxmock.AnyArg(), "turn").
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO ai_usage_scopes(id,project_id,api_key_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES($1,$2,$3,$4,'turn',$5,$6,'open',1,clock_timestamp(),clock_timestamp())`)).
		WithArgs(pgxmock.AnyArg(), record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ID, record.ChatID).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectExec(regexp.QuoteMeta(upsertCompletion)).
		WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID, nil, []byte("[]"), record.StartedAt, (*time.Time)(nil), (*int64)(nil), []byte(`{"prompt_tokens":0,"completion_tokens":0,"sprite_cpu_ms":0,"sprite_ram_gb_ms":0}`), nil, StatusRunning, nil, (*string)(nil)).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectCommit()
}

func TestJournalAcceptProjectKeyAttribution(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	record := journalRecordFixture()
	expectJournalAccept(db, record)
	claim, err := journal.Accept(context.Background(), record)
	if err != nil {
		t.Fatal(err)
	}
	if claim.ProjectID != record.ProjectID || claim.APIKeyID != record.APIKeyID {
		t.Fatalf("claim attribution = %s/%s", claim.ProjectID, claim.APIKeyID)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectJournalInputScope(db pgxmock.PgxPoolIface, record Record, inputID string, accepted any, manifest []byte) {
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM chats WHERE id=$1 AND project_id=$2 AND workspace_id=$3 AND team_id=$4 AND deleted_at IS NULL FOR UPDATE`)).
		WithArgs(record.ChatID, record.ProjectID, record.WorkspaceID, record.TeamID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(record.ChatID))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT k.id FROM api_keys k JOIN projects p ON p.id=k.project_id JOIN companies co ON co.id=p.company_id WHERE k.id=$1 AND k.project_id=$2 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp()) AND p.deleted_at IS NULL AND co.deleted_at IS NULL`)).
		WithArgs(record.APIKeyID, record.ProjectID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(record.APIKeyID))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT accepted_at,manifest,retention_days FROM chat_message_inputs WHERE id=$1 AND turn_id=$2 AND chat_id=$3 AND project_id=$4 AND api_key_id=$5 AND workspace_id=$6 AND snapshot_state='ready' FOR UPDATE`)).
		WithArgs(inputID, record.ID, record.ChatID, record.ProjectID, record.APIKeyID, record.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"accepted_at", "manifest", "retention_days"}).AddRow(accepted, manifest, 14))
	if accepted == nil {
		db.ExpectQuery(regexp.QuoteMeta(pendingContextImport)).WithArgs(record.ChatID, record.ProjectID, record.WorkspaceID).WillReturnRows(pgxmock.NewRows([]string{"digest", "key", "pending", "context", "summary_consumed"}).AddRow("", "", false, nil, false))
	}
}

func TestJournalAcceptInputKeepsPersistedProjectKey(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	record := journalRecordFixture()
	inputID := "cmi_test"
	fileID := "catt_test"
	manifest := []byte(`[{"attachment_id":"catt_test","revision":1}]`)
	expectJournalInputScope(db, record, inputID, nil, manifest)
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM chat_attachments WHERE id=$1 AND chat_id=$2 AND project_id=$3 AND workspace_id=$4 AND source_revision=$5 AND lifecycle='ready' AND withdrawn_at IS NULL AND expires_at>clock_timestamp() FOR SHARE`)).
		WithArgs(fileID, record.ChatID, record.ProjectID, record.WorkspaceID, int64(1)).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(fileID))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE chat_attachments SET attached_at=COALESCE(attached_at,clock_timestamp()),expires_at=clock_timestamp()+make_interval(days=>$2),updated_at=clock_timestamp() WHERE id=$1 AND project_id=$3`)).
		WithArgs(fileID, 14, record.ProjectID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE chat_message_inputs SET accepted_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1 AND project_id=$2 AND api_key_id=$3`)).
		WithArgs(inputID, record.ProjectID, record.APIKeyID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO chat_contexts(project_id,workspace_id,chat_id,context,updated_at) VALUES($1,$2,$3,$4,clock_timestamp()) ON CONFLICT(chat_id) DO UPDATE SET context=EXCLUDED.context,updated_at=EXCLUDED.updated_at WHERE chat_contexts.project_id=EXCLUDED.project_id AND chat_contexts.workspace_id=EXCLUDED.workspace_id`)).
		WithArgs(record.ProjectID, record.WorkspaceID, record.ChatID, []byte("context")).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,completion_payload,execution_kind,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,1,clock_timestamp()+interval '90 seconds','running',$8,$9,$10,clock_timestamp(),clock_timestamp())`)).
		WithArgs(record.ID, record.ChatID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.TeamID, pgxmock.AnyArg(), record.StartedAt, pgxmock.AnyArg(), "turn").
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO ai_usage_scopes(id,project_id,api_key_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES($1,$2,$3,$4,'turn',$5,$6,'open',1,clock_timestamp(),clock_timestamp())`)).
		WithArgs(pgxmock.AnyArg(), record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ID, record.ChatID).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectExec(regexp.QuoteMeta(upsertCompletion)).
		WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID, nil, []byte("[]"), record.StartedAt, (*time.Time)(nil), (*int64)(nil), []byte(`{"prompt_tokens":0,"completion_tokens":0,"sprite_cpu_ms":0,"sprite_ram_gb_ms":0}`), nil, StatusRunning, nil, (*string)(nil)).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectCommit()
	claim, err := journal.AcceptInput(context.Background(), record, inputID, []byte("context"))
	if err != nil || claim.Replayed || claim.ProjectID != record.ProjectID || claim.APIKeyID != record.APIKeyID {
		t.Fatalf("accepted input claim = %+v, %v", claim, err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJournalRejectsMissingAttributionWithoutDatabaseWork(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	if _, err := journal.Accept(context.Background(), Record{ID: "cmpl_missing"}); !errors.Is(err, ErrTurnClaim) {
		t.Fatalf("Accept() error = %v, want ErrTurnClaim", err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestValidSpoolTerminalRequiresMatchingProjectKey(t *testing.T) {
	t.Parallel()
	record := journalRecordFixture()
	claim := Claim{TurnID: record.ID, ProjectID: record.ProjectID, APIKeyID: record.APIKeyID, Token: "claim", Fence: 1}
	terminal := Terminal{Claim: claim, Record: record, EventType: "turn.started"}
	if validSpoolTerminal("turn_"+record.ID, terminal) {
		t.Fatal("invalid terminal event accepted")
	}
	terminal.Record.Status = StatusRunning
	terminal.EventType = ""
	if !validSpoolTerminal("turn_"+record.ID, terminal) {
		t.Fatal("matching project/key intent rejected")
	}
	terminal.Record.APIKeyID = usage.ID("key_other_")
	if validSpoolTerminal("turn_"+record.ID, terminal) {
		t.Fatal("mismatched project key accepted")
	}
}

func TestJournalTerminalSnapshotIsProjectKeyScoped(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	record := journalRecordFixture()
	payload := []byte(`{"event_type":"turn.completed"}`)
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND team_id=$6 AND status<>'running'`)).
		WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID).
		WillReturnRows(pgxmock.NewRows([]string{"terminal_payload"}).AddRow(payload))
	db.ExpectRollback()
	got, err := journal.TerminalSnapshot(context.Background(), record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("TerminalSnapshot() = %s, %v", got, err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJournalRenewProjectKeyScoped(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	claim := Claim{TurnID: "cmpl_turn", ProjectID: "prj_project", APIKeyID: "key_key", Token: "claim", Fence: 1}
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running' FOR UPDATE`)).
		WithArgs(claim.TurnID, claim.ProjectID, claim.APIKeyID).
		WillReturnRows(pgxmock.NewRows([]string{"claim_token", "fence"}).AddRow(claim.Token, claim.Fence))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`)).
		WithArgs(claim.TurnID, claim.ProjectID, claim.APIKeyID).
		WillReturnRows(pgxmock.NewRows([]string{"live"}).AddRow(true))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()+interval '90 seconds',updated_at=clock_timestamp() WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`)).
		WithArgs(claim.TurnID, claim.ProjectID, claim.APIKeyID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	if err := journal.Renew(context.Background(), claim); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJournalRecoverEmptySpoolChecksExpiredProjectScope(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT turn_id,project_id,api_key_id,claim_token,fence,completion_payload,execution_kind FROM execution_turn_journal WHERE status='running' AND lease_expires_at<=clock_timestamp() ORDER BY lease_expires_at,turn_id LIMIT 100`)).
		WillReturnRows(pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}))
	db.ExpectRollback()
	if err := journal.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestExpiredTurnRecoveryReconcilesOriginalProjectKeySpool(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	record := journalRecordFixture()
	claim := Claim{TurnID: record.ID, ProjectID: record.ProjectID, APIKeyID: record.APIKeyID, Token: "claim_test", Fence: 4}
	terminal := terminalFixture(record, claim)
	ctx := context.Background()
	if err := journal.Spool.Put(ctx, "turn_"+record.ID, terminal); err != nil {
		t.Fatal(err)
	}
	raw, err := journal.Spool.Entry(ctx, "turn_"+record.ID)
	if err != nil {
		t.Fatal(err)
	}
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running' AND lease_expires_at<=clock_timestamp() FOR UPDATE SKIP LOCKED`)).
		WithArgs(claim.TurnID, claim.ProjectID, claim.APIKeyID).
		WillReturnRows(pgxmock.NewRows([]string{"claim_token", "fence"}).AddRow(claim.Token, claim.Fence))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE execution_turn_journal SET status=$2,finished_at=$3,terminal_event_type=$4,terminal_payload=$5,completion_payload=$6,error_code=NULLIF($7,''),updated_at=clock_timestamp() WHERE turn_id=$1 AND project_id=$8 AND api_key_id=$9`)).
		WithArgs(claim.TurnID, "completed", terminal.Record.FinishedAt, terminal.EventType, []byte(terminal.Payload), pgxmock.AnyArg(), "", record.ProjectID, record.APIKeyID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(upsertCompletion)).
		WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID, nil, []byte("[]"), record.StartedAt, pgxmock.AnyArg(), pgxmock.AnyArg(), []byte(`{"prompt_tokens":0,"completion_tokens":0,"sprite_cpu_ms":0,"sprite_ram_gb_ms":0}`), nil, StatusSucceeded, FinishStop, (*string)(nil)).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,revision=revision+1,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	if err := journal.recoverExpiredTurn(ctx, Terminal{Claim: claim, Record: record}, raw); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestExpiredTurnWithoutTerminalSpoolKeepsProjectKeyScope(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	record := journalRecordFixture()
	claim := Claim{TurnID: record.ID, ProjectID: record.ProjectID, APIKeyID: record.APIKeyID, Token: "claim_test", Fence: 4, ProtocolVersion: protocol.Current}
	terminal := Terminal{Claim: claim, Record: record}
	ctx := context.Background()
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running' AND lease_expires_at<=clock_timestamp() FOR UPDATE SKIP LOCKED`)).
		WithArgs(claim.TurnID, claim.ProjectID, claim.APIKeyID).
		WillReturnRows(pgxmock.NewRows([]string{"claim_token", "fence"}).AddRow(claim.Token, claim.Fence))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,revision=revision+1,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT status,revision,clock_timestamp() FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND chat_id IS NOT DISTINCT FROM NULLIF($6,'')`)).
		WithArgs("turn", claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID).
		WillReturnRows(pgxmock.NewRows([]string{"status", "revision", "as_of"}).AddRow("open", int64(2), time.Now().UTC()))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT o.currency,o.amount::text,o.provenance FROM ai_invocations i LEFT JOIN LATERAL (SELECT currency,amount,provenance FROM usage_cost_observations WHERE invocation_id=i.id ORDER BY CASE provenance WHEN 'provider_reported' THEN 0 WHEN 'tariff_calculated' THEN 1 ELSE 2 END,observed_at DESC,id DESC LIMIT 1) o ON true WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.project_id=$3 AND i.api_key_id=$4 AND i.workspace_id=$5 AND NOT ((i.status='cancelled' AND i.error_code IS NOT DISTINCT FROM 'provider_not_submitted' AND NOT EXISTS(SELECT 1 FROM usage_cost_observations proof WHERE proof.invocation_id=i.id)) OR (i.status='failed' AND i.error_code IS NOT DISTINCT FROM 'billing_denied' AND (i.provider='openrouter' OR COALESCE(i.metadata->'billing_denied_before_submission'='true'::jsonb,false)) AND i.provider_request_id IS NULL AND i.resolved_model IS NULL AND o.amount IS NULL))`)).
		WithArgs("turn", claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"currency", "amount", "provenance"}))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM((usage->>'input_tokens')::bigint),0),COALESCE(SUM((usage->>'output_tokens')::bigint),0) FROM ai_invocations WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"input_tokens", "output_tokens"}).AddRow(int64(0), int64(0)))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM((usage->>'prompt_tokens')::bigint),0),COALESCE(SUM((usage->>'completion_tokens')::bigint),0),COALESCE(SUM(duration_ms),0),COALESCE(SUM((usage->>'sprite_cpu_ms')::bigint),0),COALESCE(SUM((usage->>'sprite_ram_gb_ms')::bigint),0) FROM completions WHERE project_id=$1 AND workspace_id=$2 AND chat_id=$3 AND id<>$4 AND status<>'running'`)).
		WithArgs(record.ProjectID, record.WorkspaceID, record.ChatID, claim.TurnID).
		WillReturnRows(pgxmock.NewRows([]string{"prompt_tokens", "completion_tokens", "duration", "sprite_cpu_ms", "sprite_ram_gb_ms"}).AddRow(int64(0), int64(0), int64(0), int64(0), int64(0)))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE execution_turn_journal SET fence=fence+1,status='failed',finished_at=$2,terminal_event_type=$3,terminal_payload=$4,completion_payload=$5,error_code=$6,updated_at=clock_timestamp() WHERE turn_id=$1 AND project_id=$7 AND api_key_id=$8`)).
		WithArgs(claim.TurnID, pgxmock.AnyArg(), "turn.failed", pgxmock.AnyArg(), pgxmock.AnyArg(), "owner_lease_expired", record.ProjectID, record.APIKeyID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(upsertCompletion)).
		WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID, nil, []byte("[]"), record.StartedAt, pgxmock.AnyArg(), pgxmock.AnyArg(), []byte(`{"prompt_tokens":0,"completion_tokens":0,"sprite_cpu_ms":0,"sprite_ram_gb_ms":0}`), nil, StatusFailed, FinishError, (*string)(nil)).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	if err := journal.recoverExpiredTurn(ctx, terminal, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJournalFinishKeepsProjectKeyAcrossTerminalWrite(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	record := journalRecordFixture()
	ctx := context.Background()
	expectJournalAccept(db, record)
	claim, err := journal.Accept(ctx, record)
	if err != nil {
		t.Fatal(err)
	}
	terminal := terminalFixture(record, claim)

	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT claim_token,fence,status,execution_kind FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND team_id=$6 FOR UPDATE`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID).
		WillReturnRows(pgxmock.NewRows([]string{"claim_token", "fence", "status", "execution_kind"}).AddRow(claim.Token, claim.Fence, "running", "turn"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID).
		WillReturnRows(pgxmock.NewRows([]string{"live"}).AddRow(true))
	db.ExpectRollback()

	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT claim_token,fence,status,terminal_payload,execution_kind FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND team_id=$6 FOR UPDATE`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID).
		WillReturnRows(pgxmock.NewRows([]string{"claim_token", "fence", "status", "terminal_payload", "execution_kind"}).AddRow(claim.Token, claim.Fence, "running", nil, "turn"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID).
		WillReturnRows(pgxmock.NewRows([]string{"live"}).AddRow(true))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE execution_turn_journal SET status=$2,finished_at=$3,terminal_event_type=$4,terminal_payload=$5,completion_payload=$6,error_code=NULLIF($7,''),updated_at=clock_timestamp() WHERE turn_id=$1 AND project_id=$8 AND api_key_id=$9`)).
		WithArgs(claim.TurnID, "completed", terminal.Record.FinishedAt, terminal.EventType, []byte(terminal.Payload), pgxmock.AnyArg(), "", record.ProjectID, record.APIKeyID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(upsertCompletion)).
		WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID, nil, []byte("[]"), record.StartedAt, pgxmock.AnyArg(), pgxmock.AnyArg(), []byte(`{"prompt_tokens":0,"completion_tokens":0,"sprite_cpu_ms":0,"sprite_ram_gb_ms":0}`), nil, StatusSucceeded, FinishStop, (*string)(nil)).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,revision=revision+1,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID).
		WillReturnRows(pgxmock.NewRows([]string{"live"}).AddRow(true))
	db.ExpectCommit()

	if err := journal.Finish(ctx, terminal); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectExpiredJournalRow(db pgxmock.PgxPoolIface, rows *pgxmock.Rows) {
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT turn_id,project_id,api_key_id,claim_token,fence,completion_payload,execution_kind FROM execution_turn_journal WHERE status='running' AND lease_expires_at<=clock_timestamp() ORDER BY lease_expires_at,turn_id LIMIT 100`)).
		WillReturnRows(rows)
	db.ExpectRollback()
}

func expectExpiredTurnRecoveryWithoutSpool(db pgxmock.PgxPoolIface, claim Claim, record Record) {
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running' AND lease_expires_at<=clock_timestamp() FOR UPDATE SKIP LOCKED`)).
		WithArgs(claim.TurnID, claim.ProjectID, claim.APIKeyID).
		WillReturnRows(pgxmock.NewRows([]string{"claim_token", "fence"}).AddRow(claim.Token, claim.Fence))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,revision=revision+1,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT status,revision,clock_timestamp() FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND chat_id IS NOT DISTINCT FROM NULLIF($6,'')`)).
		WithArgs("turn", claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID).
		WillReturnRows(pgxmock.NewRows([]string{"status", "revision", "as_of"}).AddRow("open", int64(2), time.Now().UTC()))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT o.currency,o.amount::text,o.provenance FROM ai_invocations i LEFT JOIN LATERAL (SELECT currency,amount,provenance FROM usage_cost_observations WHERE invocation_id=i.id ORDER BY CASE provenance WHEN 'provider_reported' THEN 0 WHEN 'tariff_calculated' THEN 1 ELSE 2 END,observed_at DESC,id DESC LIMIT 1) o ON true WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.project_id=$3 AND i.api_key_id=$4 AND i.workspace_id=$5 AND NOT ((i.status='cancelled' AND i.error_code IS NOT DISTINCT FROM 'provider_not_submitted' AND NOT EXISTS(SELECT 1 FROM usage_cost_observations proof WHERE proof.invocation_id=i.id)) OR (i.status='failed' AND i.error_code IS NOT DISTINCT FROM 'billing_denied' AND (i.provider='openrouter' OR COALESCE(i.metadata->'billing_denied_before_submission'='true'::jsonb,false)) AND i.provider_request_id IS NULL AND i.resolved_model IS NULL AND o.amount IS NULL))`)).
		WithArgs("turn", claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"currency", "amount", "provenance"}))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM((usage->>'input_tokens')::bigint),0),COALESCE(SUM((usage->>'output_tokens')::bigint),0) FROM ai_invocations WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`)).
		WithArgs(claim.TurnID, record.ProjectID, record.APIKeyID, record.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"input_tokens", "output_tokens"}).AddRow(int64(0), int64(0)))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM((usage->>'prompt_tokens')::bigint),0),COALESCE(SUM((usage->>'completion_tokens')::bigint),0),COALESCE(SUM(duration_ms),0),COALESCE(SUM((usage->>'sprite_cpu_ms')::bigint),0),COALESCE(SUM((usage->>'sprite_ram_gb_ms')::bigint),0) FROM completions WHERE project_id=$1 AND workspace_id=$2 AND chat_id=$3 AND id<>$4 AND status<>'running'`)).
		WithArgs(record.ProjectID, record.WorkspaceID, record.ChatID, claim.TurnID).
		WillReturnRows(pgxmock.NewRows([]string{"prompt_tokens", "completion_tokens", "duration", "sprite_cpu_ms", "sprite_ram_gb_ms"}).AddRow(int64(0), int64(0), int64(0), int64(0), int64(0)))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE execution_turn_journal SET fence=fence+1,status='failed',finished_at=$2,terminal_event_type=$3,terminal_payload=$4,completion_payload=$5,error_code=$6,updated_at=clock_timestamp() WHERE turn_id=$1 AND project_id=$7 AND api_key_id=$8`)).
		WithArgs(claim.TurnID, pgxmock.AnyArg(), "turn.failed", pgxmock.AnyArg(), pgxmock.AnyArg(), "owner_lease_expired", record.ProjectID, record.APIKeyID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(upsertCompletion)).
		WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID, nil, []byte("[]"), record.StartedAt, pgxmock.AnyArg(), pgxmock.AnyArg(), []byte(`{"prompt_tokens":0,"completion_tokens":0,"sprite_cpu_ms":0,"sprite_ram_gb_ms":0}`), nil, StatusFailed, FinishError, (*string)(nil)).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
}

func TestJournalRecoverExpiredSkipsRecordWithoutProvenance(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	claim := Claim{TurnID: "cmpl_legacy", ProjectID: "prj_project", APIKeyID: "key_key", Token: "claim_test", Fence: 4}
	legacy := []byte(`{"ID":"cmpl_legacy","WorkspaceID":"wsp_workspace","ChatID":"cht_chat","TeamID":"team_team","StartedAt":"2026-01-01T00:00:00Z","Status":"running","CostUnknown":true}`)
	expectExpiredJournalRow(db, pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}).AddRow(claim.TurnID, claim.ProjectID, claim.APIKeyID, claim.Token, claim.Fence, legacy, "turn"))
	err := journal.Recover(context.Background())
	if err == nil || !strings.Contains(err.Error(), claim.TurnID) || !strings.Contains(err.Error(), "provenance") {
		t.Fatalf("missing provenance was not reported as observable error: %v", err)
	}
	if err = db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJournalRecoverExpiredSkipsForeignRecordProvenance(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	claim := Claim{TurnID: "cmpl_foreign", ProjectID: "prj_project", APIKeyID: "key_key", Token: "claim_test", Fence: 4}
	record := journalRecordFixture()
	record.ID = claim.TurnID
	record.ProjectID = "prj_other"
	expectExpiredJournalRow(db, pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}).AddRow(claim.TurnID, claim.ProjectID, claim.APIKeyID, claim.Token, claim.Fence, mustJSON(record), "turn"))
	err := journal.Recover(context.Background())
	if err == nil || !strings.Contains(err.Error(), claim.TurnID) || !strings.Contains(err.Error(), "provenance") {
		t.Fatalf("foreign record provenance was not reported as observable error: %v", err)
	}
	if err = db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJournalRecoverExpiredSkipsForeignKeyProvenance(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	claim := Claim{TurnID: "cmpl_foreign_key", ProjectID: "prj_project", APIKeyID: "key_key", Token: "claim_test", Fence: 4}
	record := journalRecordFixture()
	record.ID = claim.TurnID
	record.ProjectID = claim.ProjectID
	record.APIKeyID = "key_other"
	expectExpiredJournalRow(db, pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}).AddRow(claim.TurnID, claim.ProjectID, claim.APIKeyID, claim.Token, claim.Fence, mustJSON(record), "turn"))
	err := journal.Recover(context.Background())
	if err == nil || !strings.Contains(err.Error(), claim.TurnID) || !strings.Contains(err.Error(), "provenance") {
		t.Fatalf("foreign key provenance was not reported as observable error: %v", err)
	}
	if err = db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJournalRecoverExpiredSkipsMissingAPIKeyRecordAndRecoversValidTurn(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	missingKeyRecord := journalRecordFixture()
	missingKeyClaim := Claim{TurnID: missingKeyRecord.ID, ProjectID: missingKeyRecord.ProjectID, APIKeyID: missingKeyRecord.APIKeyID, Token: "claim_missing_key", Fence: 4}
	missingKeyRecord.APIKeyID = ""
	missingKeyRecord.ProtocolVersion = 0
	validRecord := journalRecordFixture()
	validClaim := Claim{TurnID: validRecord.ID, ProjectID: validRecord.ProjectID, APIKeyID: validRecord.APIKeyID, Token: "claim_valid", Fence: 4, ProtocolVersion: protocol.Current}
	rows := pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}).
		AddRow(missingKeyClaim.TurnID, missingKeyClaim.ProjectID, missingKeyClaim.APIKeyID, missingKeyClaim.Token, missingKeyClaim.Fence, mustJSON(missingKeyRecord), "turn").
		AddRow(validClaim.TurnID, validClaim.ProjectID, validClaim.APIKeyID, validClaim.Token, validClaim.Fence, mustJSON(validRecord), "turn")
	expectExpiredJournalRow(db, rows)
	expectExpiredTurnRecoveryWithoutSpool(db, validClaim, validRecord)
	err := journal.Recover(context.Background())
	if err == nil || !strings.Contains(err.Error(), missingKeyClaim.TurnID) || !strings.Contains(err.Error(), "provenance") {
		t.Fatalf("missing api key provenance was not reported: %v", err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatalf("valid turn recovery did not continue: %v", err)
	}
}

func TestJournalRecoverExpiredSkipsLegacyRecordAndRecoversValidTurn(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	ctx := context.Background()
	legacy := Claim{TurnID: "cmpl_legacy", ProjectID: "prj_project", APIKeyID: "key_key", Token: "claim_legacy", Fence: 4}
	legacyPayload := []byte(`{"ID":"cmpl_legacy","WorkspaceID":"wsp_workspace","ChatID":"cht_chat","TeamID":"team_team","StartedAt":"2026-01-01T00:00:00Z","Status":"running","CostUnknown":true}`)
	validRecord := journalRecordFixture()
	validClaim := Claim{TurnID: validRecord.ID, ProjectID: validRecord.ProjectID, APIKeyID: validRecord.APIKeyID, Token: "claim_valid", Fence: 4, ProtocolVersion: protocol.Current}
	rows := pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}).
		AddRow(legacy.TurnID, legacy.ProjectID, legacy.APIKeyID, legacy.Token, legacy.Fence, legacyPayload, "turn").
		AddRow(validClaim.TurnID, validClaim.ProjectID, validClaim.APIKeyID, validClaim.Token, validClaim.Fence, mustJSON(validRecord), "turn")
	expectExpiredJournalRow(db, rows)
	expectExpiredTurnRecoveryWithoutSpool(db, validClaim, validRecord)
	err := journal.Recover(ctx)
	if err == nil || !strings.Contains(err.Error(), legacy.TurnID) {
		t.Fatalf("legacy row was not reported: %v", err)
	}
	if err = db.ExpectationsWereMet(); err != nil {
		t.Fatalf("valid turn recovery did not continue: %v", err)
	}
}

func TestJournalRecoverExpiredSkipsUnreadableRecordAndContinues(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	ctx := context.Background()
	corrupt := Claim{TurnID: "cmpl_corrupt", ProjectID: "prj_project", APIKeyID: "key_key", Token: "claim_corrupt", Fence: 4}
	validRecord := journalRecordFixture()
	validClaim := Claim{TurnID: validRecord.ID, ProjectID: validRecord.ProjectID, APIKeyID: validRecord.APIKeyID, Token: "claim_valid", Fence: 4, ProtocolVersion: protocol.Current}
	rows := pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}).
		AddRow(corrupt.TurnID, corrupt.ProjectID, corrupt.APIKeyID, corrupt.Token, corrupt.Fence, []byte("{invalid"), "turn").
		AddRow(validClaim.TurnID, validClaim.ProjectID, validClaim.APIKeyID, validClaim.Token, validClaim.Fence, mustJSON(validRecord), "turn")
	expectExpiredJournalRow(db, rows)
	expectExpiredTurnRecoveryWithoutSpool(db, validClaim, validRecord)
	err := journal.Recover(ctx)
	if err == nil || !strings.Contains(err.Error(), corrupt.TurnID) || !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("unreadable record was not reported as observable error: %v", err)
	}
	if err = db.ExpectationsWereMet(); err != nil {
		t.Fatalf("valid turn recovery did not continue: %v", err)
	}
}

func TestJournalRecoverExpiredContinuesAfterTurnRecoveryFailure(t *testing.T) {
	t.Parallel()
	db, journal := newMockJournal(t)
	ctx := context.Background()
	first := journalRecordFixture()
	firstClaim := Claim{TurnID: first.ID, ProjectID: first.ProjectID, APIKeyID: first.APIKeyID, Token: "claim_first", Fence: 4, ProtocolVersion: protocol.Current}
	second := journalRecordFixture()
	secondClaim := Claim{TurnID: second.ID, ProjectID: second.ProjectID, APIKeyID: second.APIKeyID, Token: "claim_second", Fence: 4, ProtocolVersion: protocol.Current}
	rows := pgxmock.NewRows([]string{"turn_id", "project_id", "api_key_id", "claim_token", "fence", "completion_payload", "execution_kind"}).
		AddRow(firstClaim.TurnID, firstClaim.ProjectID, firstClaim.APIKeyID, firstClaim.Token, firstClaim.Fence, mustJSON(first), "turn").
		AddRow(secondClaim.TurnID, secondClaim.ProjectID, secondClaim.APIKeyID, secondClaim.Token, secondClaim.Fence, mustJSON(second), "turn")
	expectExpiredJournalRow(db, rows)
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running' AND lease_expires_at<=clock_timestamp() FOR UPDATE SKIP LOCKED`)).
		WithArgs(firstClaim.TurnID, firstClaim.ProjectID, firstClaim.APIKeyID).
		WillReturnError(errors.New("storage unavailable"))
	expectExpiredTurnRecoveryWithoutSpool(db, secondClaim, second)
	err := journal.Recover(ctx)
	if err == nil || !strings.Contains(err.Error(), "storage unavailable") {
		t.Fatalf("turn recovery failure was not reported as observable error: %v", err)
	}
	if err = db.ExpectationsWereMet(); err != nil {
		t.Fatalf("recovery did not continue to the next turn: %v", err)
	}
}
