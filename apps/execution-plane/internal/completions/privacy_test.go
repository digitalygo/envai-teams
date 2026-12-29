package completions

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
)

func TestAcceptProtectedInputSkipsRawContextSnapshot(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	spool, err := usage.NewSpool(testredis.Options(t), "pii:protected-input")
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	journal := &Journal{DB: mock, Spool: spool}
	record := Record{ProtocolVersion: 3, ID: "cmpl_1", ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", TeamID: "team_1", StartedAt: time.Now().UTC(), Status: StatusRunning, CostUnknown: true, Anonymize: true}
	expectInputAcceptance(mock, record, "input_1", false, nil)
	got, err := journal.AcceptProtectedInput(context.Background(), record, "input_1")
	if err != nil || got.TurnID != record.ID || got.Token == "" || got.ProjectID != record.ProjectID || got.APIKeyID != record.APIKeyID {
		t.Fatalf("claim=%+v error=%v", got, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAcceptProtectedInputRequiresProjectAndKeyProvenance(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	spool, err := usage.NewSpool(testredis.Options(t), "pii:protected-provenance")
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	journal := &Journal{DB: mock, Spool: spool}
	for _, record := range []Record{
		{ProtocolVersion: 3, ID: "cmpl_missing_prj", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", TeamID: "team_1", StartedAt: time.Now().UTC(), Status: StatusRunning, Anonymize: true},
		{ProtocolVersion: 3, ID: "cmpl_missing_key", ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1", TeamID: "team_1", StartedAt: time.Now().UTC(), Status: StatusRunning, Anonymize: true},
	} {
		if _, err := journal.AcceptProtectedInput(context.Background(), record, "input_1"); !errors.Is(err, ErrTurnClaim) {
			t.Fatalf("expected ErrTurnClaim for %+v, got %v", record, err)
		}
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAcceptInputPersistsLegacyContextSnapshot(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	spool, err := usage.NewSpool(testredis.Options(t), "pii:legacy-input")
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	journal := &Journal{DB: mock, Spool: spool}
	record := Record{ProtocolVersion: 3, ID: "cmpl_2", ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", TeamID: "team_1", StartedAt: time.Now().UTC(), Status: StatusRunning, CostUnknown: true}
	snapshot := []byte(`[{"role":"user","content":"legacy input"}]`)
	expectInputAcceptance(mock, record, "input_2", true, snapshot)
	got, err := journal.AcceptInput(context.Background(), record, "input_2", snapshot)
	if err != nil || got.TurnID != record.ID || got.Token == "" {
		t.Fatalf("claim=%+v error=%v", got, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectInputAcceptance(mock pgxmock.PgxPoolIface, record Record, inputID string, persistContext bool, snapshot []byte) {
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM chats WHERE id=$1 AND project_id=$2 AND workspace_id=$3 AND team_id=$4 AND deleted_at IS NULL FOR UPDATE`)).WithArgs(record.ChatID, record.ProjectID, record.WorkspaceID, record.TeamID).WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(record.ChatID))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT k.id FROM api_keys k JOIN projects p ON p.id=k.project_id JOIN companies co ON co.id=p.company_id WHERE k.id=$1 AND k.project_id=$2 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp()) AND p.deleted_at IS NULL AND co.deleted_at IS NULL`)).WithArgs(record.APIKeyID, record.ProjectID).WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(record.APIKeyID))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT accepted_at,manifest,retention_days FROM chat_message_inputs WHERE id=$1 AND turn_id=$2 AND chat_id=$3 AND project_id=$4 AND api_key_id=$5 AND workspace_id=$6 AND snapshot_state='ready' FOR UPDATE`)).WithArgs(inputID, record.ID, record.ChatID, record.ProjectID, record.APIKeyID, record.WorkspaceID).WillReturnRows(pgxmock.NewRows([]string{"accepted_at", "manifest", "retention_days"}).AddRow(nil, []byte("[]"), 14))
	mock.ExpectQuery(regexp.QuoteMeta(pendingContextImport)).WithArgs(record.ChatID, record.ProjectID, record.WorkspaceID).WillReturnRows(pgxmock.NewRows([]string{"digest", "key", "pending", "context", "summary_consumed"}).AddRow("", "", false, nil, false))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE chat_message_inputs SET accepted_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1 AND project_id=$2 AND api_key_id=$3`)).WithArgs(inputID, record.ProjectID, record.APIKeyID).WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	if persistContext {
		mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO chat_contexts(project_id,workspace_id,chat_id,context,updated_at) VALUES($1,$2,$3,$4,clock_timestamp()) ON CONFLICT(chat_id) DO UPDATE SET context=EXCLUDED.context,updated_at=EXCLUDED.updated_at WHERE chat_contexts.project_id=EXCLUDED.project_id AND chat_contexts.workspace_id=EXCLUDED.workspace_id`)).WithArgs(record.ProjectID, record.WorkspaceID, record.ChatID, snapshot).WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	}
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,completion_payload,execution_kind,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,1,clock_timestamp()+interval '90 seconds','running',$8,$9,$10,clock_timestamp(),clock_timestamp())`)).WithArgs(record.ID, record.ChatID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.TeamID, pgxmock.AnyArg(), record.StartedAt, pgxmock.AnyArg(), "turn").WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO ai_usage_scopes(id,project_id,api_key_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES($1,$2,$3,$4,'turn',$5,$6,'open',1,clock_timestamp(),clock_timestamp())`)).WithArgs(pgxmock.AnyArg(), record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ID, record.ChatID).WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	mock.ExpectExec("INSERT INTO completions").WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID, nil, []byte("[]"), record.StartedAt, (*time.Time)(nil), (*int64)(nil), pgxmock.AnyArg(), nil, StatusRunning, nil, (*string)(nil)).WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	mock.ExpectCommit()
}

type terminalPrivacyMatcher struct{}

func (terminalPrivacyMatcher) Match(value any) bool {
	data, ok := value.([]byte)
	if !ok {
		return false
	}
	var payload struct {
		Data map[string]any `json:"data"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return false
	}
	return payload.Data["anonymize"] == true && payload.Data["dictionary_revision"] == float64(7) && payload.Data["dictionary_delta"] == nil
}

func TestExpiredPrivacyTurnPersistsOnlyTerminalMetadata(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()
	now := time.Now().UTC()
	record := Record{ProtocolVersion: 3, ID: "cmpl_1", ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", TeamID: "team_1", StartedAt: now.Add(-time.Second), Status: StatusRunning, CostUnknown: true, Anonymize: true, DictionaryRevision: 7}
	claim := Claim{ProtocolVersion: 3, TurnID: record.ID, ProjectID: record.ProjectID, APIKeyID: record.APIKeyID, Token: "claim_1", Fence: 1, StartedAt: record.StartedAt}
	terminal := Terminal{Claim: claim, Record: record}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running' AND lease_expires_at<=clock_timestamp() FOR UPDATE SKIP LOCKED`)).WithArgs(record.ID, record.ProjectID, record.APIKeyID).WillReturnRows(pgxmock.NewRows([]string{"claim_token", "fence"}).AddRow(claim.Token, claim.Fence))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,revision=revision+1,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`)).WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID).WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status,revision,clock_timestamp() FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND chat_id IS NOT DISTINCT FROM NULLIF($6,'')`)).WithArgs("turn", record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID).WillReturnRows(pgxmock.NewRows([]string{"status", "revision", "clock_timestamp"}).AddRow("closed", int64(1), now))
	mock.ExpectQuery("SELECT o.currency,o.amount::text,o.provenance FROM ai_invocations").WithArgs("turn", record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID).WillReturnRows(pgxmock.NewRows([]string{"currency", "amount", "provenance"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM((usage->>'input_tokens')::bigint),0),COALESCE(SUM((usage->>'output_tokens')::bigint),0) FROM ai_invocations WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`)).WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID).WillReturnRows(pgxmock.NewRows([]string{"input_tokens", "output_tokens"}).AddRow(int64(0), int64(0)))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM((usage->>'prompt_tokens')::bigint),0),COALESCE(SUM((usage->>'completion_tokens')::bigint),0),COALESCE(SUM(duration_ms),0),COALESCE(SUM((usage->>'sprite_cpu_ms')::bigint),0),COALESCE(SUM((usage->>'sprite_ram_gb_ms')::bigint),0) FROM completions WHERE project_id=$1 AND workspace_id=$2 AND chat_id=$3 AND id<>$4 AND status<>'running'`)).WithArgs(record.ProjectID, record.WorkspaceID, record.ChatID, record.ID).WillReturnRows(pgxmock.NewRows([]string{"input_tokens", "output_tokens", "duration_ms", "sprite_ms", "sprite_ram_gb_ms"}).AddRow(int64(0), int64(0), int64(0), int64(0), int64(0)))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE execution_turn_journal SET fence=fence+1,status='failed',finished_at=$2,terminal_event_type=$3,terminal_payload=$4,completion_payload=$5,error_code=$6,updated_at=clock_timestamp() WHERE turn_id=$1 AND project_id=$7 AND api_key_id=$8`)).WithArgs(record.ID, pgxmock.AnyArg(), "turn.failed", terminalPrivacyMatcher{}, pgxmock.AnyArg(), "owner_lease_expired", record.ProjectID, record.APIKeyID).WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	mock.ExpectExec("INSERT INTO completions").WithArgs(record.ID, record.ProjectID, record.APIKeyID, record.WorkspaceID, record.ChatID, record.TeamID, nil, []byte("[]"), record.StartedAt, pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), nil, StatusFailed, FinishError, (*string)(nil)).WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	mock.ExpectCommit()
	journal := &Journal{DB: mock}
	if err = journal.recoverExpiredTurn(context.Background(), terminal, nil); err != nil {
		t.Fatal(err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
