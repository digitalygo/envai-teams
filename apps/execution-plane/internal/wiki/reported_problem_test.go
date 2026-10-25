package wiki

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNewReportedProblemValidatesUnicodeAndPreservesMessage(t *testing.T) {
	preserved := " \tProposal needs a scope.\n "
	problem, err := NewReportedProblem(preserved)
	if err != nil || problem.Message != preserved {
		t.Fatalf("message was not preserved: problem=%+v err=%v", problem, err)
	}

	boundary := strings.Repeat("🧠", MaxReportedProblemRunes)
	problem, err = NewReportedProblem(boundary)
	if err != nil || problem.Message != boundary {
		t.Fatalf("Unicode rune boundary was rejected: err=%v", err)
	}

	for _, invalid := range []string{
		"",
		" \t\n\u00a0",
		strings.Repeat("界", MaxReportedProblemRunes+1),
		string([]byte{0xff}),
		"before\x00after",
	} {
		if problem, err = NewReportedProblem(invalid); err == nil || problem != nil {
			t.Fatalf("invalid reported problem accepted: %q", invalid)
		}
	}
}

func TestReportedProblemErrorAndErrorCodeAreSafe(t *testing.T) {
	message := "private provider details"
	problem, err := NewReportedProblem(message)
	if err != nil {
		t.Fatal(err)
	}
	if problem.Error() != ReportedProblemCode || strings.Contains(problem.Error(), message) {
		t.Fatalf("unsafe reported problem error: %q", problem.Error())
	}
	if code := ErrorCode(fmt.Errorf("wrapped: %w", problem)); code != ReportedProblemCode {
		t.Fatalf("error code=%q", code)
	}
}

func reportedProblemFixture(t *testing.T) (*Queue, *Operation, AssignedFile) {
	t.Helper()
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	files, err := q.Snapshot(context.Background(), op, "inbox")
	if err != nil || len(files) != 1 {
		t.Fatalf("snapshot files=%d err=%v", len(files), err)
	}
	file := files[0]
	mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operation_files SET classification_status='new_category' WHERE operation_id=$1 AND phase='inbox' AND file_id=$2`, op.Actor.OperationID, file.ID)
	file.ClassificationStatus = "new_category"
	op.Actor.FileID = file.ID
	return q, op, file
}

func seedReportedProblemRawEntry(t *testing.T, q *Queue, op *Operation, file AssignedFile) {
	t.Helper()
	pool := q.DB.(*pgxpool.Pool)
	categoryID := usage.ID("wcat_")
	mustExec(t, pool, `INSERT INTO wiki_categories(id,workspace_id,user_id,name,description,created_at,updated_at) VALUES($1,$2,$3,'Fixture','Fixture category',clock_timestamp(),clock_timestamp())`, categoryID, op.Actor.WorkspaceID, op.Actor.UserID)
	mustExec(t, pool, `INSERT INTO wiki_category_entries(id,workspace_id,category_id,type,target_id,canonical_path,description,inserted_at,created_at,updated_at) VALUES($1,$2,$3,'raw',$4,$5,'Fixture description',clock_timestamp(),clock_timestamp(),clock_timestamp())`, usage.ID("wce_"), op.Actor.WorkspaceID, categoryID, file.ID, file.Path)
}

func TestPGQueuePersistsReportedProblemExactlyForUncommittedNewCategory(t *testing.T) {
	q, op, file := reportedProblemFixture(t)
	message := "  審査を続けるには範囲を指定してください。\n "
	if err := q.SetFileReportedProblem(context.Background(), op.Actor, file.ID, message); err != nil {
		t.Fatal(err)
	}
	var status, code, stored, phaseResults string
	pool := q.DB.(*pgxpool.Pool)
	if err := pool.QueryRow(context.Background(), `SELECT f.status,COALESCE(f.error_code,''),COALESCE(f.error_message,''),o.phase_results::text FROM wiki_operation_files f JOIN wiki_operations o ON o.id=f.operation_id WHERE f.operation_id=$1 AND f.phase='inbox' AND f.file_id=$2`, op.Actor.OperationID, file.ID).Scan(&status, &code, &stored, &phaseResults); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || code != ReportedProblemCode || stored != message {
		t.Fatalf("status=%s code=%s message=%q", status, code, stored)
	}
	if strings.Contains(phaseResults, message) {
		t.Fatal("reported message leaked into phase results")
	}
}

func TestPGQueueReportedProblemFailsClosedOutsideItsFence(t *testing.T) {
	for _, test := range []struct {
		name   string
		setup  func(*testing.T, *Queue, *Operation, AssignedFile)
		actor  func(*Operation, AssignedFile) Actor
		fileID func(AssignedFile) string
		cancel bool
	}{
		{name: "succeeded file", setup: func(t *testing.T, q *Queue, op *Operation, file AssignedFile) {
			mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operation_files SET status='succeeded' WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, file.ID)
		}},
		{name: "withdrawn file", setup: func(t *testing.T, q *Queue, op *Operation, file AssignedFile) {
			mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operation_files SET status='withdrawn' WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, file.ID)
		}},
		{name: "completed operation", setup: func(t *testing.T, q *Queue, op *Operation, _ AssignedFile) {
			mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operations SET status='completed' WHERE id=$1`, op.Actor.OperationID)
		}},
		{name: "wrong classification", setup: func(t *testing.T, q *Queue, op *Operation, file AssignedFile) {
			mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operation_files SET classification_status='assigned' WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, file.ID)
		}},
		{name: "already committed raw", setup: func(t *testing.T, q *Queue, op *Operation, file AssignedFile) {
			seedReportedProblemRawEntry(t, q, op, file)
		}},
		{name: "wrong file", fileID: func(file AssignedFile) string { return file.ID + "-other" }},
		{name: "wrong phase", actor: func(op *Operation, file AssignedFile) Actor {
			actor := op.Actor
			actor.Phase = "outbox"
			return actor
		}},
		{name: "wrong scope", actor: func(op *Operation, _ AssignedFile) Actor {
			actor := op.Actor
			actor.WorkspaceID += "-other"
			return actor
		}},
		{name: "superseded claim", setup: func(t *testing.T, q *Queue, op *Operation, _ AssignedFile) {
			mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operations SET claim_token='successor' WHERE id=$1`, op.Actor.OperationID)
		}},
		{name: "expired claim", setup: func(t *testing.T, q *Queue, op *Operation, _ AssignedFile) {
			mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operations SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, op.Actor.OperationID)
		}},
		{name: "root cancellation", cancel: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			q, op, file := reportedProblemFixture(t)
			if test.setup != nil {
				test.setup(t, q, op, file)
			}
			actor := op.Actor
			if test.actor != nil {
				actor = test.actor(op, file)
			}
			fileID := file.ID
			if test.fileID != nil {
				fileID = test.fileID(file)
			}
			ctx := context.Background()
			if test.cancel {
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			err := q.SetFileReportedProblem(ctx, actor, fileID, "must not be applied")
			if err == nil {
				t.Fatal("inapplicable report was accepted")
			}
			if test.name == "completed operation" || test.name == "superseded claim" || test.name == "expired claim" || test.name == "wrong scope" {
				if !errors.Is(err, ErrLeaseLost) {
					t.Fatalf("claim fence failure returned %v", err)
				}
			}
			if test.cancel && !errors.Is(err, context.Canceled) {
				t.Fatalf("root cancellation returned %v", err)
			}
		})
	}
}

func TestPGWorkerReconcilesAppliedRawBeforeReportedProblem(t *testing.T) {
	for _, applied := range []bool{false, true} {
		t.Run(fmt.Sprint(applied), func(t *testing.T) {
			q, op, file := reportedProblemFixture(t)
			fixture := pipeline(t, q)
			problem, err := NewReportedProblem("The managed proposal needs a clearer scope.")
			if err != nil {
				t.Fatal(err)
			}
			runs := 0
			worker := fixture.worker()
			worker.Runner = runnerFunc(func(context.Context, Actor, AssignedFile) error {
				runs++
				if applied {
					fixture.references[file.ID] = true
				}
				return problem
			})
			if err = worker.runInboxFile(context.Background(), op.Actor, file); err != nil {
				t.Fatal(err)
			}
			var status, code, message string
			if err = q.DB.QueryRow(context.Background(), `SELECT status,COALESCE(error_code,''),COALESCE(error_message,'') FROM wiki_operation_files WHERE operation_id=$1 AND phase='inbox' AND file_id=$2`, op.Actor.OperationID, file.ID).Scan(&status, &code, &message); err != nil {
				t.Fatal(err)
			}
			if applied {
				if status != "succeeded" || code != "" || message != "" {
					t.Fatalf("applied RAW lost priority: status=%s code=%s message=%q", status, code, message)
				}
			} else if status != "failed" || code != ReportedProblemCode || message != problem.Message {
				t.Fatalf("reported failure status=%s code=%s message=%q", status, code, message)
			}
			if runs != 1 {
				t.Fatalf("runner calls=%d", runs)
			}
		})
	}
}

func TestPGWorkerReportedProblemRemainsTerminalAcrossClaims(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	fixture := pipeline(t, q)
	problem, err := NewReportedProblem("The proposed category is too narrow.")
	if err != nil {
		t.Fatal(err)
	}
	runs := 0
	worker := fixture.worker()
	worker.Runner = runnerFunc(func(context.Context, Actor, AssignedFile) error {
		runs++
		return problem
	})
	if err = worker.Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if runs != 1 || fixture.finishedStatus != "failed" {
		t.Fatalf("runs=%d operation=%s", runs, fixture.finishedStatus)
	}
	mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operations SET status='running',lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, op.Actor.OperationID)
	retry := claimOperation(t, q)
	if err = worker.Process(context.Background(), retry); err != nil {
		t.Fatal(err)
	}
	var status, code, message string
	if err = q.DB.QueryRow(context.Background(), `SELECT status,COALESCE(error_code,''),COALESCE(error_message,'') FROM wiki_operation_files WHERE operation_id=$1 AND phase='inbox'`, retry.Actor.OperationID).Scan(&status, &code, &message); err != nil {
		t.Fatal(err)
	}
	if runs != 1 || status != "failed" || code != ReportedProblemCode || message != problem.Message {
		t.Fatalf("terminal report changed: runs=%d status=%s code=%s message=%q", runs, status, code, message)
	}
}

func TestPGWorkerDoesNotPersistUntypedRunnerErrorText(t *testing.T) {
	for _, failure := range []error{
		errors.New("private provider response"),
		&DomainError{Code: "transient_failure", Message: "private domain response"},
	} {
		t.Run(ErrorCode(failure), func(t *testing.T) {
			q, op, file := reportedProblemFixture(t)
			worker := pipeline(t, q).worker()
			worker.Runner = runnerFunc(func(context.Context, Actor, AssignedFile) error { return failure })
			if err := worker.runInboxFile(context.Background(), op.Actor, file); err != nil {
				t.Fatal(err)
			}
			var status, code string
			var message *string
			if err := q.DB.QueryRow(context.Background(), `SELECT status,COALESCE(error_code,''),error_message FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, file.ID).Scan(&status, &code, &message); err != nil {
				t.Fatal(err)
			}
			if status != "deferred" || message != nil || (code != "agent_failed" && code != "transient_failure") {
				t.Fatalf("untyped error persisted unexpectedly: status=%s code=%s message=%v", status, code, message)
			}
		})
	}
}

func TestPGWorkerDoesNotPersistReportedProblemAfterRootCancellation(t *testing.T) {
	q, op, file := reportedProblemFixture(t)
	fixture := pipeline(t, q)
	problem, err := NewReportedProblem("Cancelled before report persistence.")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	worker := fixture.worker()
	worker.Runner = runnerFunc(func(context.Context, Actor, AssignedFile) error {
		cancel()
		return problem
	})
	err = worker.runInboxFile(ctx, op.Actor, file)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation returned %v", err)
	}
	var status, code, message string
	if err = q.DB.QueryRow(context.Background(), `SELECT status,COALESCE(error_code,''),COALESCE(error_message,'') FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, file.ID).Scan(&status, &code, &message); err != nil {
		t.Fatal(err)
	}
	if status != "running" || code != "" || message != "" {
		t.Fatalf("cancelled report persisted: status=%s code=%s message=%q", status, code, message)
	}
}
