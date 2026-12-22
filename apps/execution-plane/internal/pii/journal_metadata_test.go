package pii

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
)

func TestUpdateJournalPrivacyMetadata(t *testing.T) {
	scope := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	claim := Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}
	query := regexp.QuoteMeta(`UPDATE execution_turn_journal SET completion_payload=jsonb_set(jsonb_set(COALESCE(completion_payload,'{}'::jsonb),'{anonymize}','true'::jsonb,true),'{dictionary_revision}',to_jsonb($5::bigint),true),updated_at=clock_timestamp() WHERE turn_id=$1 AND chat_id=$2 AND project_id=$3 AND workspace_id=$4 AND claim_token=$6 AND fence=$7 AND api_key_id=$8 AND status='running' AND lease_expires_at>clock_timestamp()`)
	for _, test := range []struct {
		name        string
		result      pgconn.CommandTag
		execError   error
		wantError   error
		wantFailure bool
	}{
		{name: "updated", result: pgconn.NewCommandTag("UPDATE 1")},
		{name: "lost claim", result: pgconn.NewCommandTag("UPDATE 0"), wantError: ErrClaim},
		{name: "database error", execError: errors.New("database unavailable"), wantFailure: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			mock, err := pgxmock.NewPool()
			if err != nil {
				t.Fatal(err)
			}
			defer mock.Close()
			mock.ExpectBegin()
			expectation := mock.ExpectExec(query).WithArgs(claim.TurnID, scope.ChatID, scope.ProjectID, scope.WorkspaceID, int64(7), claim.Token, claim.Fence, claim.APIKeyID)
			if test.execError != nil {
				expectation.WillReturnError(test.execError)
			} else {
				expectation.WillReturnResult(test.result)
			}
			mock.ExpectRollback()
			tx, err := mock.Begin(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			err = updateJournalPrivacyMetadata(context.Background(), tx, scope, claim, 7)
			if test.wantFailure && err == nil || !test.wantFailure && !errors.Is(err, test.wantError) {
				t.Fatalf("update error=%v want=%v", err, test.wantError)
			}
			if err = tx.Rollback(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err = mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
