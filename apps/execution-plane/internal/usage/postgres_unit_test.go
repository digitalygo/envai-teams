package usage

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
)

func newUsageMock(t *testing.T) pgxmock.PgxPoolIface {
	t.Helper()
	db, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func usageScopeFixture() Scope {
	return Scope{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "wsp_test", ChatID: "cht_test", OriginType: "turn", OriginID: "cmpl_test", Purpose: "orchestrator"}
}

func expectActiveUsageParents(db pgxmock.PgxPoolIface, scope Scope, active bool) {
	db.ExpectQuery(regexp.QuoteMeta(`SELECT EXISTS(SELECT 1 FROM workspaces w WHERE w.id=$1 AND w.project_id=$2 AND w.deleted_at IS NULL AND ($3='' OR EXISTS(SELECT 1 FROM chats c WHERE c.id=$3 AND c.workspace_id=w.id AND c.project_id=w.project_id AND c.deleted_at IS NULL)))`)).
		WithArgs(scope.WorkspaceID, scope.ProjectID, scope.ChatID).
		WillReturnRows(pgxmock.NewRows([]string{"active"}).AddRow(active))
}

func TestPGRecorderAllowsLateFinishAfterParentDeletionAndKeyRevocation(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	recorder := &PGRecorder{DB: db}
	scope := usageScopeFixture()
	intent := Intent{ID: "ainv_test", AttemptID: "att_test", LogicalRequestID: "logical_test", Scope: scope, Provider: "openrouter", Account: "account", Model: "model", StartedAt: time.Now().UTC(), OwnerToken: "owner_test"}

	db.ExpectBegin()
	expectActiveUsageParents(db, scope, true)
	db.ExpectQuery(regexp.QuoteMeta(`SELECT EXISTS(SELECT 1 FROM api_keys k JOIN projects p ON p.id=k.project_id JOIN companies co ON co.id=p.company_id WHERE k.id=$1 AND k.project_id=$2 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp()) AND p.deleted_at IS NULL AND co.deleted_at IS NULL)`)).
		WithArgs(scope.APIKeyID, scope.ProjectID).
		WillReturnRows(pgxmock.NewRows([]string{"active"}).AddRow(true))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id,project_id,api_key_id,workspace_id,origin_type,origin_id,requested_model,provider FROM ai_invocations WHERE attempt_id=$1`)).
		WithArgs(intent.AttemptID).WillReturnError(pgx.ErrNoRows)
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO ai_usage_scopes (id,project_id,api_key_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),'open',1,clock_timestamp(),clock_timestamp()) ON CONFLICT (origin_type,origin_id) DO UPDATE SET status='open',revision=ai_usage_scopes.revision+1,updated_at=clock_timestamp() WHERE ai_usage_scopes.project_id=excluded.project_id AND ai_usage_scopes.api_key_id=excluded.api_key_id AND ai_usage_scopes.workspace_id=excluded.workspace_id AND ai_usage_scopes.close_requested_at IS NULL AND ai_usage_scopes.chat_id IS NOT DISTINCT FROM EXCLUDED.chat_id`)).
		WithArgs(pgxmock.AnyArg(), scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, scope.ChatID).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO ai_invocations (id,attempt_id,logical_request_id,project_id,api_key_id,workspace_id,origin_type,origin_id,phase,purpose,provider,provider_account,requested_model,status,usage,metadata,started_at,owner_token,lease_expires_at,revision,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,$11,$12,$13,'submitting','{}',$14,$15,$16,clock_timestamp()+interval '90 seconds',1,clock_timestamp(),clock_timestamp())`)).
		WithArgs(intent.ID, intent.AttemptID, intent.LogicalRequestID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, scope.Phase, scope.Purpose, intent.Provider, intent.Account, intent.Model, pgxmock.AnyArg(), intent.StartedAt, intent.OwnerToken).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectCommit()
	if err := recorder.Begin(context.Background(), intent); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []struct {
		query string
		args  []any
	}{
		{query: `UPDATE workspaces SET deleted_at=clock_timestamp() WHERE id=$1`, args: []any{scope.WorkspaceID}},
		{query: `UPDATE chats SET deleted_at=clock_timestamp() WHERE id=$1 AND workspace_id=$2 AND project_id=$3`, args: []any{scope.ChatID, scope.WorkspaceID, scope.ProjectID}},
		{query: `UPDATE api_keys SET revoked_at=clock_timestamp() WHERE id=$1 AND project_id=$2`, args: []any{scope.APIKeyID, scope.ProjectID}},
	} {
		db.ExpectExec(regexp.QuoteMeta(mutation.query)).WithArgs(mutation.args...).WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
		if _, err := db.Exec(context.Background(), mutation.query, mutation.args...); err != nil {
			t.Fatal(err)
		}
	}

	finished := time.Now().UTC()
	amount := "0.125000000000"
	observed := Observation{Status: "completed", RequestID: "request", Model: "resolved", Cost: &amount, Currency: "USD", FinishedAt: finished}
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 FOR UPDATE`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow("usc_test"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id,status,COALESCE(error_code,''),COALESCE(provider_request_id,''),COALESCE(resolved_model,''),COALESCE(metadata->'billing_denied_before_submission'='true'::jsonb,false) FROM ai_invocations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND origin_type=$5 AND origin_id=$6 AND attempt_id=$7 AND provider=$8 AND provider_account=$9 AND requested_model=$10 FOR UPDATE`)).
		WithArgs(intent.ID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, intent.AttemptID, intent.Provider, intent.Account, intent.Model).
		WillReturnRows(pgxmock.NewRows([]string{"id", "status", "error_code", "provider_request_id", "resolved_model", "pre_dispatch_denial"}).AddRow(intent.ID, "running", "", "", "", false))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT payload_hash FROM usage_cost_observations WHERE invocation_id=$1 AND observation_key='response'`)).
		WithArgs(intent.ID).WillReturnError(pgx.ErrNoRows)
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_invocations SET status=$2,provider_request_id=NULLIF($3,''),resolved_model=NULLIF($4,''),usage=$5,error_code=NULLIF($6,''),finished_at=$7,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1 AND project_id=$8 AND api_key_id=$9 AND workspace_id=$10`)).
		WithArgs(intent.ID, observed.Status, observed.RequestID, observed.Model, pgxmock.AnyArg(), observed.ErrorCode, finished, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO usage_cost_observations (id,invocation_id,observation_key,payload_hash,provenance,currency,amount,units,formula,reason,observed_at,created_at,updated_at) VALUES ($1,$2,'response',$3,$4,NULLIF($5,''),$6,$7,'{}',NULLIF($8,''),$9,clock_timestamp(),clock_timestamp())`)).
		WithArgs(pgxmock.AnyArg(), intent.ID, pgxmock.AnyArg(), "provider_reported", "USD", &amount, pgxmock.AnyArg(), "", finished).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET revision=revision+1,status=CASE WHEN close_requested_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.status IN ('prepared','submitting','running')) THEN 'closed' ELSE status END,updated_at=clock_timestamp() WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	if err := recorder.Finish(context.Background(), intent, observed); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPGRecorderBlocksInactiveProjectKeyBeforeInvocation(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	recorder := &PGRecorder{DB: db}
	scope := usageScopeFixture()
	intent := Intent{ID: "ainv_test", AttemptID: "att_test", Scope: scope, Provider: "openrouter", Account: "account", Model: "model", StartedAt: time.Now().UTC(), OwnerToken: "owner_test"}
	db.ExpectBegin()
	expectActiveUsageParents(db, scope, true)
	db.ExpectQuery(regexp.QuoteMeta(`SELECT EXISTS(SELECT 1 FROM api_keys k JOIN projects p ON p.id=k.project_id JOIN companies co ON co.id=p.company_id WHERE k.id=$1 AND k.project_id=$2 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp()) AND p.deleted_at IS NULL AND co.deleted_at IS NULL)`)).
		WithArgs(scope.APIKeyID, scope.ProjectID).
		WillReturnRows(pgxmock.NewRows([]string{"active"}).AddRow(false))
	db.ExpectRollback()
	if err := recorder.Begin(context.Background(), intent); !errors.Is(err, ErrUntracked) {
		t.Fatalf("Begin() error = %v, want ErrUntracked", err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPGRecorderReturnsWorkspaceAuthorizationQueryError(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	scope := usageScopeFixture()
	queryErr := errors.New("workspace authorization query failed")
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT EXISTS(SELECT 1 FROM workspaces w WHERE w.id=$1 AND w.project_id=$2 AND w.deleted_at IS NULL AND ($3='' OR EXISTS(SELECT 1 FROM chats c WHERE c.id=$3 AND c.workspace_id=w.id AND c.project_id=w.project_id AND c.deleted_at IS NULL)))`)).
		WithArgs(scope.WorkspaceID, scope.ProjectID, scope.ChatID).
		WillReturnError(queryErr)
	db.ExpectRollback()
	if err := (&PGRecorder{DB: db}).Begin(context.Background(), Intent{Scope: scope}); !errors.Is(err, queryErr) {
		t.Fatalf("Begin() error = %v, want %v", err, queryErr)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPGRecorderRejectsInactiveOrMismatchedWorkspaceAndChatBeforeAdmission(t *testing.T) {
	cases := []struct {
		name             string
		chatID           string
		missingWorkspace bool
	}{
		{name: "missing workspace", missingWorkspace: true},
		{name: "deleted workspace"},
		{name: "workspace belongs to another project"},
		{name: "deleted chat", chatID: "cht_test"},
		{name: "chat belongs to another workspace or project", chatID: "cht_test"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			db := newUsageMock(t)
			intent := Intent{ID: "ainv_test", AttemptID: "att_test", Scope: usageScopeFixture(), Provider: "openrouter", Account: "account", Model: "model", StartedAt: time.Now().UTC(), OwnerToken: "owner_test"}
			intent.Scope.ChatID = testCase.chatID
			if testCase.missingWorkspace {
				intent.Scope.WorkspaceID = ""
			}
			db.ExpectBegin()
			expectActiveUsageParents(db, intent.Scope, false)
			db.ExpectRollback()
			if err := (&PGRecorder{DB: db}).Begin(context.Background(), intent); !errors.Is(err, ErrUntracked) {
				t.Fatalf("Begin() error = %v, want ErrUntracked", err)
			}
			if err := db.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPGRecorderOpenCloseAndSummaryUseProjectKeyScope(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	recorder := &PGRecorder{DB: db}
	scope := usageScopeFixture()

	db.ExpectBegin()
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO ai_usage_scopes(id,project_id,api_key_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,''),'open',1,clock_timestamp(),clock_timestamp()) ON CONFLICT(origin_type,origin_id) DO UPDATE SET updated_at=ai_usage_scopes.updated_at WHERE ai_usage_scopes.project_id=EXCLUDED.project_id AND ai_usage_scopes.api_key_id=EXCLUDED.api_key_id AND ai_usage_scopes.workspace_id=EXCLUDED.workspace_id AND ai_usage_scopes.chat_id IS NOT DISTINCT FROM EXCLUDED.chat_id AND ai_usage_scopes.status='open' AND ai_usage_scopes.close_requested_at IS NULL`)).
		WithArgs(pgxmock.AnyArg(), scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, scope.ChatID).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectCommit()
	if err := recorder.OpenScope(context.Background(), scope); err != nil {
		t.Fatal(err)
	}

	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND chat_id IS NOT DISTINCT FROM NULLIF($6,'') FOR UPDATE`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.ChatID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow("usc_test"))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET revision=revision+CASE WHEN close_requested_at IS NULL THEN 1 ELSE 0 END,close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,updated_at=clock_timestamp() WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	if err := recorder.CloseScope(context.Background(), scope); err != nil {
		t.Fatal(err)
	}

	db.ExpectBegin()
	db.ExpectExec(regexp.QuoteMeta(`SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY`)).
		WillReturnResult(pgconn.NewCommandTag("SET"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT status,revision,clock_timestamp() FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND chat_id IS NOT DISTINCT FROM NULLIF($6,'')`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.ChatID).
		WillReturnRows(pgxmock.NewRows([]string{"status", "revision", "as_of"}).AddRow("closed", int64(2), time.Now().UTC()))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT o.currency,o.amount::text,o.provenance FROM ai_invocations i LEFT JOIN LATERAL (SELECT currency,amount,provenance FROM usage_cost_observations WHERE invocation_id=i.id ORDER BY CASE provenance WHEN 'provider_reported' THEN 0 WHEN 'tariff_calculated' THEN 1 ELSE 2 END,observed_at DESC,id DESC LIMIT 1) o ON true WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.project_id=$3 AND i.api_key_id=$4 AND i.workspace_id=$5 AND NOT ((i.status='cancelled' AND i.error_code IS NOT DISTINCT FROM 'provider_not_submitted' AND NOT EXISTS(SELECT 1 FROM usage_cost_observations proof WHERE proof.invocation_id=i.id)) OR (i.status='failed' AND i.error_code IS NOT DISTINCT FROM 'billing_denied' AND (i.provider='openrouter' OR COALESCE(i.metadata->'billing_denied_before_submission'='true'::jsonb,false)) AND i.provider_request_id IS NULL AND i.resolved_model IS NULL AND o.amount IS NULL))`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"currency", "amount", "provenance"}))
	db.ExpectCommit()
	result, err := recorder.Summary(context.Background(), scope)
	if err != nil || result.Status != "complete" || result.ScopeStatus != "closed" {
		t.Fatalf("Summary() = %+v, %v", result, err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestTurnClaimCheckUsesProjectKeyScope(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	scope := usageScopeFixture()
	scope.ClaimToken = "claim_test"
	scope.ClaimFence = 3
	db.ExpectBegin()
	tx, err := db.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	db.ExpectQuery(regexp.QuoteMeta(`SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND status='running' FOR SHARE`)).
		WithArgs(scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.ChatID).
		WillReturnRows(pgxmock.NewRows([]string{"claim_token", "fence"}).AddRow(scope.ClaimToken, scope.ClaimFence))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1`)).
		WithArgs(scope.OriginID).
		WillReturnRows(pgxmock.NewRows([]string{"live"}).AddRow(true))
	if err := checkScopeClaim(context.Background(), tx, scope, true); err != nil {
		t.Fatal(err)
	}
	db.ExpectRollback()
	if err := tx.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPGRecorderBillingDenialBeforeSubmission(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, status, code, request, model               string
		marker, existing, contradiction, commit, persist bool
	}{
		{name: "records failed audit row without cost", status: "submitting", commit: true, persist: true},
		{name: "replay does not recreate or update records", status: "failed", code: ErrorCodeBillingDenied, marker: true, commit: true},
		{name: "prior provider request conflicts", status: "submitting", request: "req-provider"},
		{name: "prior provider model conflicts", status: "submitting", model: "model-provider"},
		{name: "prior cost observation conflicts", status: "submitting", existing: true},
		{name: "previously dispatched state conflicts", status: "running"},
		{name: "previously failed state without the marker conflicts", status: "failed", code: ErrorCodeBillingDenied},
		{name: "late provider observation cannot overwrite the denial", status: "failed", code: ErrorCodeBillingDenied, marker: true, contradiction: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := newUsageMock(t)
			recorder := &PGRecorder{DB: db}
			scope := usageScopeFixture()
			intent := Intent{ID: "ainv_test", AttemptID: "att_test", Scope: scope, Provider: "openrouter", Account: "account", Model: "model"}
			finished := time.Now().UTC()
			observed := Observation{Status: "failed", ErrorCode: ErrorCodeBillingDenied, BillingDeniedBeforeSubmission: true, FinishedAt: finished}
			if tc.contradiction {
				observed = Observation{Status: "outcome_unknown", ErrorCode: "provider_outcome_unknown", FinishedAt: finished}
			}
			db.ExpectBegin()
			db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 FOR UPDATE`)).
				WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
				WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow("usc_test"))
			db.ExpectQuery(regexp.QuoteMeta(`SELECT id,status,COALESCE(error_code,''),COALESCE(provider_request_id,''),COALESCE(resolved_model,''),COALESCE(metadata->'billing_denied_before_submission'='true'::jsonb,false) FROM ai_invocations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND origin_type=$5 AND origin_id=$6 AND attempt_id=$7 AND provider=$8 AND provider_account=$9 AND requested_model=$10 FOR UPDATE`)).
				WithArgs(intent.ID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, intent.AttemptID, intent.Provider, intent.Account, intent.Model).
				WillReturnRows(pgxmock.NewRows([]string{"id", "status", "error_code", "provider_request_id", "resolved_model", "pre_dispatch_denial"}).AddRow(intent.ID, tc.status, tc.code, tc.request, tc.model, tc.marker))
			if !tc.contradiction && tc.request == "" && tc.model == "" {
				db.ExpectQuery(regexp.QuoteMeta(`SELECT EXISTS(SELECT 1 FROM usage_cost_observations WHERE invocation_id=$1)`)).
					WithArgs(intent.ID).
					WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(tc.existing))
			}
			if tc.persist {
				db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_invocations SET status=$2,error_code=$3,metadata=metadata||'{"billing_denied_before_submission":true}'::jsonb,finished_at=$4,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1 AND project_id=$5 AND api_key_id=$6 AND workspace_id=$7`)).
					WithArgs(intent.ID, "failed", ErrorCodeBillingDenied, finished, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
					WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
				db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET revision=revision+1,status=CASE WHEN close_requested_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.status IN ('prepared','submitting','running')) THEN 'closed' ELSE status END,updated_at=clock_timestamp() WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5`)).
					WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
					WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
			}
			if tc.commit {
				db.ExpectCommit()
			} else {
				db.ExpectRollback()
			}
			err := recorder.Finish(context.Background(), intent, observed)
			if tc.commit && err != nil || !tc.commit && !errors.Is(err, ErrObservationConflict) {
				t.Fatalf("Finish() = %v, want commit = %t", err, tc.commit)
			}
			if err := db.ExpectationsWereMet(); err != nil {
				t.Fatalf("pre-dispatch failure must not write a cost observation: %v", err)
			}
		})
	}
}

func TestPGRecorderNoCallFinishPersistsStatusWithoutCostObservation(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	recorder := &PGRecorder{DB: db}
	scope := usageScopeFixture()
	intent := Intent{ID: "ainv_test", AttemptID: "att_test", Scope: scope, Provider: "sprites", Account: "account", Model: "model", StartedAt: time.Now().UTC(), OwnerToken: "owner_test"}
	finished := time.Now().UTC()
	observation := NoCallObservation()
	observation.FinishedAt = finished

	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 FOR UPDATE`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow("usc_test"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id,status,COALESCE(error_code,''),COALESCE(provider_request_id,''),COALESCE(resolved_model,''),COALESCE(metadata->'billing_denied_before_submission'='true'::jsonb,false) FROM ai_invocations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND origin_type=$5 AND origin_id=$6 AND attempt_id=$7 AND provider=$8 AND provider_account=$9 AND requested_model=$10 FOR UPDATE`)).
		WithArgs(intent.ID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, intent.AttemptID, intent.Provider, intent.Account, intent.Model).
		WillReturnRows(pgxmock.NewRows([]string{"id", "status", "error_code", "provider_request_id", "resolved_model", "pre_dispatch_denial"}).AddRow(intent.ID, "running", "", "", "", false))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT payload_hash FROM usage_cost_observations WHERE invocation_id=$1 AND observation_key='response'`)).
		WithArgs(intent.ID).WillReturnError(pgx.ErrNoRows)
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_invocations SET status=$2,error_code=NULLIF($3,''),finished_at=$4,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1 AND project_id=$5 AND api_key_id=$6 AND workspace_id=$7`)).
		WithArgs(intent.ID, "cancelled", "provider_not_submitted", finished, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET revision=revision+1,status=CASE WHEN close_requested_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.status IN ('prepared','submitting','running')) THEN 'closed' ELSE status END,updated_at=clock_timestamp() WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	if err := recorder.Finish(context.Background(), intent, observation); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatalf("no-call finish must never insert a usage_cost_observations row: %v", err)
	}
}

func TestPGRecorderNoCallReplayIsIdempotentWithoutNewRows(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	recorder := &PGRecorder{DB: db}
	scope := usageScopeFixture()
	intent := Intent{ID: "ainv_test", AttemptID: "att_test", Scope: scope, Provider: "sprites", Account: "account", Model: "model", StartedAt: time.Now().UTC(), OwnerToken: "owner_test"}

	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 FOR UPDATE`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow("usc_test"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id,status,COALESCE(error_code,''),COALESCE(provider_request_id,''),COALESCE(resolved_model,''),COALESCE(metadata->'billing_denied_before_submission'='true'::jsonb,false) FROM ai_invocations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND origin_type=$5 AND origin_id=$6 AND attempt_id=$7 AND provider=$8 AND provider_account=$9 AND requested_model=$10 FOR UPDATE`)).
		WithArgs(intent.ID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, intent.AttemptID, intent.Provider, intent.Account, intent.Model).
		WillReturnRows(pgxmock.NewRows([]string{"id", "status", "error_code", "provider_request_id", "resolved_model", "pre_dispatch_denial"}).AddRow(intent.ID, "cancelled", "provider_not_submitted", "", "", false))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT payload_hash FROM usage_cost_observations WHERE invocation_id=$1 AND observation_key='response'`)).
		WithArgs(intent.ID).WillReturnError(pgx.ErrNoRows)
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET revision=revision+1,status=CASE WHEN close_requested_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.status IN ('prepared','submitting','running')) THEN 'closed' ELSE status END,updated_at=clock_timestamp() WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	if err := recorder.Finish(context.Background(), intent, NoCallObservation()); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatalf("no-call replay must not update the invocation or insert an observation: %v", err)
	}
}

func TestPGRecorderNoCallContradictedByPriorObservationOrProviderRequest(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name             string
		priorObservation bool
		status           string
		providerRequest  string
	}{
		{name: "observed cost row", priorObservation: true, status: "running"},
		{name: "provider request captured", status: "running", providerRequest: "req_1"},
		{name: "already completed", status: "completed"},
		{name: "failed call", status: "failed"},
		{name: "unknown outcome", status: "outcome_unknown"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			db := newUsageMock(t)
			recorder := &PGRecorder{DB: db}
			scope := usageScopeFixture()
			intent := Intent{ID: "ainv_test", AttemptID: "att_test", Scope: scope, Provider: "sprites", Account: "account", Model: "model", StartedAt: time.Now().UTC(), OwnerToken: "owner_test"}
			db.ExpectBegin()
			db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 FOR UPDATE`)).
				WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
				WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow("usc_test"))
			db.ExpectQuery(regexp.QuoteMeta(`SELECT id,status,COALESCE(error_code,''),COALESCE(provider_request_id,''),COALESCE(resolved_model,''),COALESCE(metadata->'billing_denied_before_submission'='true'::jsonb,false) FROM ai_invocations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND origin_type=$5 AND origin_id=$6 AND attempt_id=$7 AND provider=$8 AND provider_account=$9 AND requested_model=$10 FOR UPDATE`)).
				WithArgs(intent.ID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, intent.AttemptID, intent.Provider, intent.Account, intent.Model).
				WillReturnRows(pgxmock.NewRows([]string{"id", "status", "error_code", "provider_request_id", "resolved_model", "pre_dispatch_denial"}).AddRow(intent.ID, testCase.status, "", testCase.providerRequest, "", false))
			if testCase.priorObservation {
				db.ExpectQuery(regexp.QuoteMeta(`SELECT payload_hash FROM usage_cost_observations WHERE invocation_id=$1 AND observation_key='response'`)).
					WithArgs(intent.ID).WillReturnRows(pgxmock.NewRows([]string{"payload_hash"}).AddRow("abc"))
			} else {
				db.ExpectQuery(regexp.QuoteMeta(`SELECT payload_hash FROM usage_cost_observations WHERE invocation_id=$1 AND observation_key='response'`)).
					WithArgs(intent.ID).WillReturnError(pgx.ErrNoRows)
			}
			db.ExpectRollback()
			if err := recorder.Finish(context.Background(), intent, NoCallObservation()); !errors.Is(err, ErrNoCallConflict) {
				t.Fatalf("Finish() error = %v, want ErrNoCallConflict", err)
			}
			if err := db.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPGRecorderNoCallRejectedForObservedUnits(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	recorder := &PGRecorder{DB: db}
	scope := usageScopeFixture()
	intent := Intent{ID: "ainv_test", AttemptID: "att_test", Scope: scope, Provider: "sprites", Account: "account", Model: "model", StartedAt: time.Now().UTC(), OwnerToken: "owner_test"}
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 FOR UPDATE`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow("usc_test"))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id,status,COALESCE(error_code,''),COALESCE(provider_request_id,''),COALESCE(resolved_model,''),COALESCE(metadata->'billing_denied_before_submission'='true'::jsonb,false) FROM ai_invocations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND origin_type=$5 AND origin_id=$6 AND attempt_id=$7 AND provider=$8 AND provider_account=$9 AND requested_model=$10 FOR UPDATE`)).
		WithArgs(intent.ID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, intent.AttemptID, intent.Provider, intent.Account, intent.Model).
		WillReturnRows(pgxmock.NewRows([]string{"id", "status", "error_code", "provider_request_id", "resolved_model", "pre_dispatch_denial"}).AddRow(intent.ID, "running", "", "", "", false))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT payload_hash FROM usage_cost_observations WHERE invocation_id=$1 AND observation_key='response'`)).
		WithArgs(intent.ID).WillReturnError(pgx.ErrNoRows)
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_invocations SET status=$2,provider_request_id=NULLIF($3,''),resolved_model=NULLIF($4,''),usage=$5,error_code=NULLIF($6,''),finished_at=$7,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1 AND project_id=$8 AND api_key_id=$9 AND workspace_id=$10`)).
		WithArgs(intent.ID, "cancelled", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), "provider_not_submitted", pgxmock.AnyArg(), scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectExec(regexp.QuoteMeta(`INSERT INTO usage_cost_observations (id,invocation_id,observation_key,payload_hash,provenance,currency,amount,units,formula,reason,observed_at,created_at,updated_at) VALUES ($1,$2,'response',$3,$4,NULLIF($5,''),$6,$7,'{}',NULLIF($8,''),$9,clock_timestamp(),clock_timestamp())`)).
		WithArgs(pgxmock.AnyArg(), intent.ID, pgxmock.AnyArg(), "unknown", "", pgxmock.AnyArg(), pgxmock.AnyArg(), "provider_cost_missing", pgxmock.AnyArg()).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_usage_scopes SET revision=revision+1,status=CASE WHEN close_requested_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.status IN ('prepared','submitting','running')) THEN 'closed' ELSE status END,updated_at=clock_timestamp() WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5`)).
		WithArgs(scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	observed := Observation{Status: "cancelled", ErrorCode: "provider_not_submitted", Units: map[string]any{"sprite_ms": 120}, FinishedAt: time.Now().UTC()}
	if err := recorder.Finish(context.Background(), intent, observed); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatalf("observed units must take the ordinary observation path, never the no-call shortcut: %v", err)
	}
}

func TestDurableRenewScopesByProjectAndKey(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	recorder := NewDurableRecorder(db, nil)
	scope := usageScopeFixture()
	intent := Intent{ID: "ainv_test", OwnerToken: "owner_test", Scope: scope}
	recorder.active[intent.ID] = intent
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM ai_invocations WHERE id=$1 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND owner_token=$2 AND status IN ('submitting','running') FOR UPDATE`)).
		WithArgs(intent.ID, intent.OwnerToken, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(intent.ID))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT lease_expires_at>clock_timestamp() FROM ai_invocations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`)).
		WithArgs(intent.ID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"live"}).AddRow(true))
	db.ExpectExec(regexp.QuoteMeta(`UPDATE ai_invocations SET lease_expires_at=clock_timestamp()+interval '90 seconds' WHERE id=$1 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND owner_token=$2`)).
		WithArgs(intent.ID, intent.OwnerToken, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID).
		WillReturnResult(pgconn.NewCommandTag("UPDATE 1"))
	db.ExpectCommit()
	if err := recorder.Renew(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDurableRecoveryQuarantinesMissingProjectKeyAttribution(t *testing.T) {
	t.Parallel()
	db := newUsageMock(t)
	spool, err := NewSpool(testredis.Options(t), "durable_unit")
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	recorder := NewDurableRecorder(db, spool)
	bad := Intent{ID: "ainv_bad", OwnerToken: "owner", Scope: Scope{ProjectID: "prj_test", WorkspaceID: "wsp_test", OriginID: "turn"}}
	if err := spool.Put(context.Background(), "invocation_"+bad.ID, observationEnvelope{Intent: bad}); err != nil {
		t.Fatal(err)
	}
	db.ExpectBegin()
	db.ExpectQuery(regexp.QuoteMeta(`SELECT id,origin_type,origin_id,project_id,api_key_id,workspace_id FROM ai_usage_scopes s WHERE EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=s.origin_type AND i.origin_id=s.origin_id AND i.project_id=s.project_id AND i.api_key_id=s.api_key_id AND i.workspace_id=s.workspace_id AND i.status IN ('prepared','submitting','running') AND i.owner_token IS NOT NULL AND i.lease_expires_at<=clock_timestamp()) FOR UPDATE OF s SKIP LOCKED LIMIT 100`)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "origin_type", "origin_id", "project_id", "api_key_id", "workspace_id"}))
	db.ExpectCommit()
	if err := recorder.Recover(context.Background()); err == nil {
		t.Fatal("corrupt spool entry did not report quarantine")
	}
	entries, err := spool.Entries(context.Background(), "invocation")
	if err != nil || len(entries) != 0 {
		t.Fatalf("active entries = %v, %v", entries, err)
	}
	backlog, err := spool.Backlog(context.Background())
	if err != nil || backlog.Quarantined != 1 {
		t.Fatalf("quarantine count = %+v, %v", backlog, err)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
