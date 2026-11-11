package completions

import (
	"context"
	"errors"
	"testing"

	"github.com/pashagolub/pgxmock/v4"
)

func TestTaskAuthorityRevocationReturnsDatabaseFailure(t *testing.T) {
	for _, phase := range []string{"begin", "claim read"} {
		t.Run(phase, func(t *testing.T) {
			db, err := pgxmock.NewPool()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			failure := errors.New("database unavailable")
			if phase == "begin" {
				db.ExpectBegin().WillReturnError(failure)
			} else {
				db.ExpectBegin()
				db.ExpectQuery("SELECT workspace_id,chat_id FROM execution_turn_journal").WithArgs("task", "token", int64(1), "project", "key").WillReturnError(failure)
				db.ExpectRollback()
			}
			journal := &Journal{DB: db}
			if err = journal.RevokeTaskAuthority(context.Background(), Claim{ExecutionKind: "task", ProjectID: "project", APIKeyID: "key", TurnID: "task", Token: "token", Fence: 1}); !errors.Is(err, failure) {
				t.Fatal(err)
			}
			if err = db.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
