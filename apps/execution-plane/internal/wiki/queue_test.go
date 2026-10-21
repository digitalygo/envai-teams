package wiki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

func queueFixture(t *testing.T) (*Queue, string, string) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for PostgreSQL scheduling integration")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	projectID, workspace := usage.ID("prj_"), usage.ID("wsp_")
	companyID := usage.ID("com_")
	apiKeyID := projectKeyID(projectID)
	mustExec(t, pool, `INSERT INTO companies(id,name,created_at,updated_at) VALUES($1,'fixture',clock_timestamp(),clock_timestamp())`, companyID)
	mustExec(t, pool, `INSERT INTO projects(id,company_id,name,created_at,updated_at) VALUES($1,$2,'fixture',clock_timestamp(),clock_timestamp())`, projectID, companyID)
	mustExec(t, pool, `INSERT INTO api_keys(id,project_id,name,token_hash,kid,created_at,updated_at) VALUES($1,$2,'fixture',repeat('a',64),$3,clock_timestamp(),clock_timestamp())`, apiKeyID, projectID, usage.ID("sig_"))
	mustExec(t, pool, `INSERT INTO workspaces(id,project_id,name) VALUES($1,$2,'fixture')`, workspace, projectID)
	mustExec(t, pool, `INSERT INTO wiki_workspace_state(workspace_id) VALUES($1)`, workspace)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `UPDATE wiki_operations SET status='completed' WHERE workspace_id=$1 AND project_id=$2`, workspace, projectID)
		pool.Close()
	})
	return &Queue{DB: pool, Lease: 90 * time.Second}, projectID, workspace
}
func projectKeyID(projectID string) string {
	return "key_" + strings.TrimPrefix(projectID, "prj_")
}
func mustExec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}
func seedOperation(t *testing.T, q *Queue, projectID, workspace, kind string, sequence int) string {
	t.Helper()
	id := usage.ID("wop_")
	mustExec(t, q.DB.(*pgxpool.Pool), `INSERT INTO wiki_operations(id,project_id,api_key_id,workspace_id,kind,queue_sequence,idempotency_key,payload_hash,webhook_url) VALUES($1,$2,$3,$4,$5,$6,$1,'fixture','fixture-encrypted')`, id, projectID, projectKeyID(projectID), workspace, kind, sequence)
	return id
}
func seedSource(t *testing.T, q *Queue, projectID, workspace, state string) string {
	t.Helper()
	id := usage.ID("wsrc_")
	mustExec(t, q.DB.(*pgxpool.Pool), `INSERT INTO wiki_sources(id,workspace_id,project_id,api_key_id,original_name,mime_type,byte_size,original_sha256,storage_disk,storage_key,lifecycle,conversion_status,canonical_raw_path,ffs_handle,ffs_revision,created_at) VALUES($1,$2,$3,$4,'source.md','text/markdown',1,$5,'fixture',$1,$6,'completed',$7,$8,1,clock_timestamp())`, id, workspace, projectID, projectKeyID(projectID), strings.Repeat("0", 64), state, "raw/"+id+".md", "doc_"+id)
	return id
}
func claimOperation(t *testing.T, q *Queue) *Operation {
	t.Helper()
	op, err := q.Claim(context.Background())
	if err != nil || op == nil {
		t.Fatalf("claim %+v %v", op, err)
	}
	return op
}

func TestPGQueueConcurrentFIFOClaimsAndSnapshots(t *testing.T) {
	q, user, workspace := queueFixture(t)
	first := seedOperation(t, q, user, workspace, "inbox", 1)
	seedOperation(t, q, user, workspace, "outbox", 2)
	for n := 0; n < 26; n++ {
		seedSource(t, q, user, workspace, "inbox")
	}
	var wait sync.WaitGroup
	claimed := make(chan *Operation, 12)
	errs := make(chan error, 12)
	for n := 0; n < 12; n++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			op, err := q.Claim(context.Background())
			if op != nil {
				claimed <- op
			}
			if err != nil {
				errs <- err
			}
		}()
	}
	wait.Wait()
	close(claimed)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var op *Operation
	count := 0
	for candidate := range claimed {
		op = candidate
		count++
	}
	if count != 1 || op.Actor.OperationID != first {
		t.Fatalf("claims=%d op=%+v", count, op)
	}
	files, err := q.Snapshot(context.Background(), op, "inbox")
	if err != nil || len(files) != 26 || files[24].Batch != 0 || files[25].Batch != 1 || !strings.HasPrefix(files[0].Path, "inbox/") {
		t.Fatal(files, err)
	}
	seedSource(t, q, user, workspace, "inbox")
	again, err := q.Snapshot(context.Background(), op, "inbox")
	if err != nil || len(again) != 26 {
		t.Fatal("snapshot grew", err)
	}
	if err = q.Heartbeat(context.Background(), op.Actor); err != nil {
		t.Fatal(err)
	}
	if err = q.SetFileStatus(context.Background(), op.Actor, files[0].ID, "succeeded", ""); err != nil {
		t.Fatal(err)
	}
	if err = q.SetFileStatus(context.Background(), op.Actor, files[0].ID, "failed", "late"); err != nil {
		t.Fatal(err)
	}
	if err = q.FinishPhase(context.Background(), op, "inbox"); err != nil || op.Phases["inbox"].Succeeded != 1 || op.Phases["inbox"].Failed != 25 {
		t.Fatal(op.Phases, err)
	}
}

func TestPGQueueExpiredClaimFencingAndPostLockClock(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	files, err := q.Snapshot(context.Background(), op, "inbox")
	if err != nil {
		t.Fatal(err)
	}
	pool := q.DB.(*pgxpool.Pool)
	mustExec(t, pool, `UPDATE wiki_operations SET lease_expires_at=clock_timestamp()+interval '1 second' WHERE id=$1`, op.Actor.OperationID)
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(context.Background(), `SELECT id FROM wiki_operations WHERE id=$1 FOR UPDATE`, op.Actor.OperationID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- q.Heartbeat(context.Background(), op.Actor) }()
	if _, err = tx.Exec(context.Background(), `SELECT pg_sleep(GREATEST(EXTRACT(EPOCH FROM (lease_expires_at-clock_timestamp())),0)+0.05) FROM wiki_operations WHERE id=$1`, op.Actor.OperationID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err = <-result; !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired blocked claimant renewed: %v", err)
	}
	successor := claimOperation(t, q)
	if successor.Actor.Fence <= op.Actor.Fence || successor.Attempt != 2 {
		t.Fatal(successor)
	}
	if err = q.SetFileStatus(context.Background(), op.Actor, files[0].ID, "succeeded", ""); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("stale completion admitted", err)
	}
	if err = q.SetFileStatus(context.Background(), successor.Actor, files[0].ID, "failed", "test"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, pool, `UPDATE wiki_operations SET attempt_count=3,lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, op.Actor.OperationID)
	exhausted := claimOperation(t, q)
	if !exhausted.Exhausted || exhausted.Attempt != 3 {
		t.Fatal("technical retry cap violated", exhausted)
	}
}

func TestPGQueueNoBusyWorkspaceStarvationAndEmptySnapshot(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	op := claimOperation(t, q)
	otherQ, otherUser, otherWorkspace := queueFixture(t)
	otherID := seedOperation(t, otherQ, otherUser, otherWorkspace, "sync", 1)
	other, err := q.Claim(context.Background())
	if err != nil || other == nil || other.Actor.OperationID != otherID {
		t.Fatal("busy workspace starved another", other, err)
	}
	files, err := q.Snapshot(context.Background(), op, "inbox")
	if err != nil || len(files) != 0 || op.Phases["inbox"].Status != "skipped_empty" {
		t.Fatal(op.Phases, err)
	}
	seedSource(t, q, user, workspace, "inbox")
	files, err = q.Snapshot(context.Background(), op, "inbox")
	if err != nil || len(files) != 0 {
		t.Fatal("empty snapshot was reacquired")
	}
	if _, err = q.Snapshot(context.Background(), op, "forged"); err == nil {
		t.Fatal("invalid phase")
	}
}

type runnerFunc func(context.Context, Actor, AssignedFile) error

func (f runnerFunc) RunFile(ctx context.Context, a Actor, file AssignedFile) error {
	return f(ctx, a, file)
}

type pipelineFixture struct {
	t                   *testing.T
	q                   *Queue
	categories          Categories
	references          map[string]bool
	withdrawn           map[string]bool
	run                 []string
	classificationCalls int
	failClassification  bool
	failAgent           map[string]bool
	finishedStatus      string
}

func (p *pipelineFixture) domain(_ context.Context, a Actor, action string, args, output any) error {
	arguments, _ := args.(map[string]any)
	switch action {
	case "list_categories":
		return resultInto(p.categories, output)
	case "resolve_source":
		id, _ := arguments["file_id"].(string)
		if p.withdrawn[id] {
			return &DomainError{Code: "source_withdrawn"}
		}
		return resultInto(Source{ID: id, Handle: "doc_" + id, HasReference: p.references[id]}, output)
	case "confirm_inbox_file", "confirm_outbox_file":
		id, _ := arguments["file_id"].(string)
		if id == "" {
			err := p.q.DB.QueryRow(context.Background(), `SELECT file_id FROM wiki_operation_files WHERE operation_id=$1 AND assigned_path=$2`, a.OperationID, arguments["path"]).Scan(&id)
			if err != nil {
				return err
			}
		}
		status := "succeeded"
		if p.withdrawn[id] && a.Phase == "inbox" {
			status = "withdrawn"
		}
		if action == "confirm_inbox_file" && !p.references[id] && status != "withdrawn" {
			return &DomainError{Code: "missing_reference"}
		}
		if err := p.q.SetFileStatus(context.Background(), a, id, status, ""); err != nil {
			return err
		}
		return resultInto(Outcome{FileID: id, Status: status}, output)
	case "finish_operation":
		p.finishedStatus = arguments["status"].(string)
		_, err := p.q.DB.Exec(context.Background(), `UPDATE wiki_operations SET status=$2 WHERE id=$1`, a.OperationID, p.finishedStatus)
		return err
	}
	return fmt.Errorf("unexpected domain action %s", action)
}
func (p *pipelineFixture) decide(_ context.Context, request decisions.Request) (decisions.Response, error) {
	p.classificationCalls++
	if p.failClassification {
		return decisions.Response{}, decisions.ErrOutcomeUnknown
	}
	response := decisions.Response{Model: decisions.Model, InvocationID: usage.ID("ainv_"), Answers: map[string]decisions.Answer{}}
	for name, question := range request.Questions {
		criteria := question.Criteria.(map[string]string)
		probabilities := map[string]float64{}
		choice := "new_category"
		for key := range criteria {
			probabilities[key] = 0
			if key != "new_category" {
				choice = key
			}
		}
		probabilities[choice] = 1
		response.Answers[name] = decisions.Answer{Type: "choice", Choice: choice, Probabilities: probabilities}
	}
	return response, nil
}
func (p *pipelineFixture) runner(ctx context.Context, a Actor, file AssignedFile) error {
	p.run = append(p.run, file.ID)
	if p.failAgent[file.ID] {
		return errors.New("provider failed")
	}
	if a.Phase == "inbox" {
		p.references[file.ID] = true
		if len(p.categories.Categories) == 0 {
			p.categories = Categories{Revision: 2, Categories: []Category{{ID: "cat_new", Name: "New", Description: "New category"}}}
		}
		return nil
	}
	err := p.domain(ctx, a, "confirm_outbox_file", map[string]any{"file_id": file.ID}, nil)
	return err
}
func pipeline(t *testing.T, q *Queue) *pipelineFixture {
	return &pipelineFixture{t: t, q: q, references: map[string]bool{}, withdrawn: map[string]bool{}, failAgent: map[string]bool{}}
}
func (p *pipelineFixture) worker() *Worker {
	return &Worker{OnError: func(err error) { p.t.Logf("worker phase error: %v", err) }, Queue: p.q, Service: &Service{Domain: domainFunc(p.domain), Filesystem: func(Actor) (ManagedFS, error) { return &fakeFS{}, nil }, Classifier: &Classifier{Provider: decisionsFunc(p.decide)}}, Runner: runnerFunc(p.runner)}
}

func TestPGWorkerInboxBatchesNewCategoryThenReclassify(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	for n := 0; n < 26; n++ {
		seedSource(t, q, user, workspace, "inbox")
	}
	op := claimOperation(t, q)
	fixture := pipeline(t, q)
	if err := fixture.worker().Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if fixture.finishedStatus != "completed" || len(fixture.run) != 26 || fixture.classificationCalls != 25 || op.Phases["inbox"].Succeeded != 26 {
		t.Fatalf("runs%d calls%d phases%+v status%s", len(fixture.run), fixture.classificationCalls, op.Phases, fixture.finishedStatus)
	}
	var batches int
	if err := q.DB.QueryRow(context.Background(), `SELECT count(DISTINCT batch_index) FROM wiki_operation_files WHERE operation_id=$1`, op.Actor.OperationID).Scan(&batches); err != nil || batches != 2 {
		t.Fatal(batches, err)
	}
}

func TestPGWorkerClassifiesEachSourceInSingletonRequestWithCheckpoint(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	firstID := seedSource(t, q, user, workspace, "inbox")
	secondID := seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	if _, err := q.Snapshot(context.Background(), op, "inbox"); err != nil {
		t.Fatal(err)
	}
	fixture := pipeline(t, q)
	fixture.categories = Categories{Revision: 2, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
	worker := fixture.worker()
	contents := map[string]string{"doc_" + firstID: "first source only", "doc_" + secondID: "second source only"}
	worker.Service.Filesystem = func(Actor) (ManagedFS, error) {
		return &fakeFS{read: func(handle string) (fakesystem.Document, error) {
			content, ok := contents[handle]
			if !ok {
				return fakesystem.Document{}, fmt.Errorf("unexpected source handle %s", handle)
			}
			return fakesystem.Document{Handle: handle, Revision: 1, Content: content}, nil
		}}, nil
	}
	requested := []string{}
	worker.Service.Classifier.Provider = decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
		encoded, err := json.Marshal(request.State)
		if err != nil {
			return decisions.Response{}, err
		}
		var state struct {
			Documents []ClassificationDocument `json:"documents"`
		}
		if err = json.Unmarshal(encoded, &state); err != nil {
			return decisions.Response{}, err
		}
		if len(state.Documents) != 1 || len(request.Questions) != 1 {
			return decisions.Response{}, fmt.Errorf("classification request documents=%d questions=%d", len(state.Documents), len(request.Questions))
		}
		document := state.Documents[0]
		if _, ok := request.Questions[document.FileID]; !ok {
			return decisions.Response{}, fmt.Errorf("question not keyed to %s", document.FileID)
		}
		if content, ok := contents["doc_"+document.FileID]; !ok || document.Content != content {
			return decisions.Response{}, errors.New("source content changed")
		}
		for handle, content := range contents {
			if handle != "doc_"+document.FileID && strings.Contains(string(encoded), content) {
				return decisions.Response{}, errors.New("another source was serialized")
			}
		}
		if len(requested) == 1 {
			var status, category string
			if err = q.DB.QueryRow(context.Background(), `SELECT classification_status,COALESCE(category_id,'') FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, requested[0]).Scan(&status, &category); err != nil {
				return decisions.Response{}, err
			}
			if status != "assigned" || category != "cat" {
				return decisions.Response{}, fmt.Errorf("checkpoint not saved before next request: %s %s", status, category)
			}
		}
		requested = append(requested, document.FileID)
		response := decisions.Response{Model: decisions.Model, InvocationID: usage.ID("ainv_"), Answers: map[string]decisions.Answer{}}
		response.Answers[document.FileID] = decisions.Answer{Type: "choice", Choice: "cat", Probabilities: map[string]float64{"cat": 1, "new_category": 0}}
		return response, nil
	})
	if err := worker.Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, fileID := range requested {
		seen[fileID] = true
	}
	if len(requested) != 2 || len(seen) != 2 || !seen[firstID] || !seen[secondID] {
		t.Fatalf("classification requests=%v", requested)
	}
	if fixture.finishedStatus != "completed" || len(fixture.run) != 2 || op.Phases["inbox"].Succeeded != 2 {
		t.Fatal(fixture.finishedStatus, op.Phases, fixture.run)
	}
	var rows int
	if err := q.DB.QueryRow(context.Background(), `SELECT count(*) FROM wiki_classifications WHERE operation_id=$1 AND status='assigned'`, op.Actor.OperationID).Scan(&rows); err != nil || rows != 2 {
		t.Fatal(rows, err)
	}
}

func TestPGWorkerUnknownClassificationOutcomeIsNotReplayed(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	seedSource(t, q, user, workspace, "inbox")
	seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	if _, err := q.Snapshot(context.Background(), op, "inbox"); err != nil {
		t.Fatal(err)
	}
	fixture := pipeline(t, q)
	fixture.categories = Categories{Revision: 2, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
	worker := fixture.worker()
	calls := []string{}
	worker.Service.Classifier.Provider = decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
		encoded, err := json.Marshal(request.State)
		if err != nil {
			return decisions.Response{}, err
		}
		var state struct {
			Documents []ClassificationDocument `json:"documents"`
		}
		if err = json.Unmarshal(encoded, &state); err != nil {
			return decisions.Response{}, err
		}
		if len(state.Documents) != 1 || len(request.Questions) != 1 {
			return decisions.Response{}, fmt.Errorf("classification request documents=%d questions=%d", len(state.Documents), len(request.Questions))
		}
		document := state.Documents[0]
		if _, ok := request.Questions[document.FileID]; !ok {
			return decisions.Response{}, fmt.Errorf("question not keyed to %s", document.FileID)
		}
		calls = append(calls, document.FileID)
		if len(calls) == 2 {
			return decisions.Response{}, decisions.ErrOutcomeUnknown
		}
		response := decisions.Response{Model: decisions.Model, InvocationID: usage.ID("ainv_"), Answers: map[string]decisions.Answer{}}
		response.Answers[document.FileID] = decisions.Answer{Type: "choice", Choice: "cat", Probabilities: map[string]float64{"cat": 1, "new_category": 0}}
		return response, nil
	})
	if err := worker.Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0] == calls[1] {
		t.Fatalf("classification calls=%v", calls)
	}
	successful, uncertain := calls[0], calls[1]
	var status, category string
	if err := q.DB.QueryRow(context.Background(), `SELECT classification_status,COALESCE(category_id,'') FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, successful).Scan(&status, &category); err != nil || status != "assigned" || category != "cat" {
		t.Fatal(status, category, err)
	}
	if err := q.DB.QueryRow(context.Background(), `SELECT classification_status FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, uncertain).Scan(&status); err != nil || status != "submitting" {
		t.Fatal(status, err)
	}
	var successfulRows, uncertainRows int
	if err := q.DB.QueryRow(context.Background(), `SELECT count(*) FROM wiki_classifications WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, successful).Scan(&successfulRows); err != nil || successfulRows != 1 {
		t.Fatal(successfulRows, err)
	}
	if err := q.DB.QueryRow(context.Background(), `SELECT count(*) FROM wiki_classifications WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, uncertain).Scan(&uncertainRows); err != nil || uncertainRows != 0 {
		t.Fatal(uncertainRows, err)
	}
	if op.Phases["inbox"].Failed != 2 || fixture.finishedStatus != "failed" {
		t.Fatal(op.Phases, fixture.finishedStatus)
	}
	mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operations SET status='running',lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, op.Actor.OperationID)
	retry := claimOperation(t, q)
	if retry.Attempt != 2 {
		t.Fatal(retry.Attempt)
	}
	if err := worker.Process(context.Background(), retry); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("uncertain outcome replayed: %v", calls)
	}
	var code string
	if err := q.DB.QueryRow(context.Background(), `SELECT error_code FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, retry.Actor.OperationID, uncertain).Scan(&code); err != nil || code != "provider_outcome_unknown" {
		t.Fatal(code, err)
	}
	if retry.Phases["inbox"].Failed != 1 {
		t.Fatal(retry.Phases)
	}
}

func TestPGWorkerRejectsOversizedSingleSourceWithoutProviderCall(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	id := seedSource(t, q, user, workspace, "inbox")
	op := claimOperation(t, q)
	fixture := pipeline(t, q)
	fixture.categories = Categories{Revision: 2, Categories: []Category{{ID: "cat", Name: "Category", Description: "Source material"}}}
	worker := fixture.worker()
	worker.Service.Filesystem = func(Actor) (ManagedFS, error) {
		return &fakeFS{read: func(handle string) (fakesystem.Document, error) {
			return fakesystem.Document{Handle: handle, Revision: 1, Content: strings.Repeat("complete source line\n", 256)}, nil
		}}, nil
	}
	worker.Service.Classifier.MaxInputBytes = 64
	var observed error
	worker.OnError = func(err error) { observed = err }
	if err := worker.Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if observed == nil || ErrorCode(observed) != "classification_unavailable" || fixture.classificationCalls != 0 || len(fixture.run) != 0 {
		t.Fatal(observed, fixture.classificationCalls, fixture.run)
	}
	var status, code, classificationStatus string
	if err := q.DB.QueryRow(context.Background(), `SELECT status,COALESCE(error_code,''),classification_status FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, id).Scan(&status, &code, &classificationStatus); err != nil || status != "deferred" || code != "classification_unavailable" || classificationStatus != "submitting" {
		t.Fatal(status, code, classificationStatus, err)
	}
	var rows int
	if err := q.DB.QueryRow(context.Background(), `SELECT count(*) FROM wiki_classifications WHERE operation_id=$1`, op.Actor.OperationID).Scan(&rows); err != nil || rows != 0 {
		t.Fatal(rows, err)
	}
}

func TestPGWorkerSyncContinuesOutboxAfterInboxFailure(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "sync", 1)
	seedSource(t, q, user, workspace, "inbox")
	for n := 0; n < 11; n++ {
		seedSource(t, q, user, workspace, "outbox")
	}
	op := claimOperation(t, q)
	fixture := pipeline(t, q)
	fixture.categories = Categories{Revision: 1, Categories: []Category{{ID: "cat", Name: "A", Description: "A"}}}
	fixture.failClassification = true
	if err := fixture.worker().Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if fixture.finishedStatus != "failed" || fixture.classificationCalls != 1 || len(fixture.run) != 11 || op.Phases["outbox"].Succeeded != 11 || op.Phases["inbox"].Failed != 1 {
		t.Fatal(fixture.finishedStatus, op.Phases, fixture.run)
	}
}

func TestPGWorkerRecoveryNeverReplaysAmbiguousProviderAndWithdrawnIsDistinct(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "inbox", 1)
	ids := []string{}
	for n := 0; n < 4; n++ {
		ids = append(ids, seedSource(t, q, user, workspace, "inbox"))
	}
	op := claimOperation(t, q)
	_, err := q.Snapshot(context.Background(), op, "inbox")
	if err != nil {
		t.Fatal(err)
	}
	pool := q.DB.(*pgxpool.Pool)
	mustExec(t, pool, `UPDATE wiki_operation_files SET status='running' WHERE file_id=$1`, ids[0])
	mustExec(t, pool, `UPDATE wiki_operation_files SET classification_status='submitting' WHERE file_id=$1`, ids[1])
	fixture := pipeline(t, q)
	fixture.references[ids[2]] = true
	fixture.withdrawn[ids[3]] = true
	if err = fixture.worker().Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	phase := op.Phases["inbox"]
	if len(fixture.run) != 0 || fixture.classificationCalls != 0 || phase.Failed != 2 || phase.Withdrawn != 1 || phase.Succeeded != 1 {
		t.Fatal(fixture.run, phase)
	}
}

func TestPGWorkerEmptyAndOutboxCleanupRecovery(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "sync", 1)
	op := claimOperation(t, q)
	fixture := pipeline(t, q)
	if err := fixture.worker().Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if len(fixture.run) != 0 || fixture.classificationCalls != 0 || fixture.finishedStatus != "completed" || op.Phases["outbox"].Status != "skipped_empty" {
		t.Fatal(op.Phases)
	}
	seedOperation(t, q, user, workspace, "outbox", 2)
	id := seedSource(t, q, user, workspace, "outbox")
	op = claimOperation(t, q)
	if _, err := q.Snapshot(context.Background(), op, "outbox"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operation_files SET cleaning_confirmed_at=clock_timestamp(),status='running' WHERE file_id=$1`, id)
	fixture = pipeline(t, q)
	if err := fixture.worker().Process(context.Background(), op); err != nil || len(fixture.run) != 0 || op.Phases["outbox"].Succeeded != 1 {
		t.Fatal(err, op.Phases)
	}
}

func TestPGWorkerLoopStopsOnContext(t *testing.T) {
	q, _, _ := queueFixture(t)
	var calls atomic.Int32
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	worker := &Worker{Queue: q, PollInterval: time.Millisecond, OnError: func(error) { calls.Add(1) }}
	worker.Run(ctx)
	if calls.Load() > 1 {
		t.Fatal("unexpected repeated failures")
	}
}

func TestPGWorkerFailureOutcomesRemainTerminal(t *testing.T) {
	for _, phase := range []string{"inbox", "outbox"} {
		for _, outcome := range []string{"agent_error", "missing_confirmation", "exhausted", "cancelled"} {
			t.Run(phase+"/"+outcome, func(t *testing.T) {
				q, user, workspace := queueFixture(t)
				seedOperation(t, q, user, workspace, phase, 1)
				seedSource(t, q, user, workspace, phase)
				op := claimOperation(t, q)
				fixture := pipeline(t, q)
				worker := fixture.worker()
				runs := 0
				worker.Runner = runnerFunc(func(context.Context, Actor, AssignedFile) error {
					runs++
					if outcome == "agent_error" {
						return errors.New("definite provider failure")
					}
					return nil
				})
				op.Exhausted = outcome == "exhausted"
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if outcome == "cancelled" {
					cancel()
				}
				err := worker.Process(ctx, op)
				if outcome == "cancelled" {
					if !errors.Is(err, context.Canceled) || runs != 0 {
						t.Fatal(err, runs)
					}
					return
				}
				if err != nil || fixture.finishedStatus != "failed" || op.Phases[phase].Failed != 1 {
					t.Fatal(err, fixture.finishedStatus, op.Phases)
				}
				expected := 1
				if outcome == "exhausted" {
					expected = 0
				}
				if runs != expected {
					t.Fatalf("runs=%d expected=%d", runs, expected)
				}
			})
		}
	}
}

func TestPGWorkerOutboxRecoveryDoesNotReplayUnknownCall(t *testing.T) {
	q, user, workspace := queueFixture(t)
	seedOperation(t, q, user, workspace, "outbox", 1)
	unknown := seedSource(t, q, user, workspace, "outbox")
	cleaned := seedSource(t, q, user, workspace, "outbox")
	op := claimOperation(t, q)
	if _, err := q.Snapshot(context.Background(), op, "outbox"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, q.DB.(*pgxpool.Pool), `UPDATE wiki_operation_files SET status='running',cleaning_confirmed_at=CASE WHEN file_id=$2 THEN clock_timestamp() ELSE NULL END WHERE operation_id=$1`, op.Actor.OperationID, cleaned)
	fixture := pipeline(t, q)
	worker := fixture.worker()
	worker.Service.Domain = domainFunc(func(ctx context.Context, a Actor, action string, args, output any) error {
		if action == "confirm_outbox_file" {
			return &DomainError{Code: "transient_failure"}
		}
		return fixture.domain(ctx, a, action, args, output)
	})
	if err := worker.Process(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if len(fixture.run) != 0 || op.Phases["outbox"].Failed != 2 {
		t.Fatal(fixture.run, op.Phases)
	}
	var code string
	if err := q.DB.QueryRow(context.Background(), `SELECT error_code FROM wiki_operation_files WHERE operation_id=$1 AND file_id=$2`, op.Actor.OperationID, unknown).Scan(&code); err != nil || code != "provider_outcome_unknown" {
		t.Fatal(code, err)
	}
}

func TestPGWorkerHeartbeatLossCancelsInFlightRun(t *testing.T) {
	q, user, workspace := queueFixture(t)
	q.Lease = time.Second
	seedOperation(t, q, user, workspace, "outbox", 1)
	seedSource(t, q, user, workspace, "outbox")
	op := claimOperation(t, q)
	fixture := pipeline(t, q)
	worker := fixture.worker()
	worker.Runner = runnerFunc(func(ctx context.Context, a Actor, _ AssignedFile) error {
		_, err := q.DB.Exec(ctx, `UPDATE wiki_operations SET claim_token='successor',fence=fence+1 WHERE id=$1`, a.OperationID)
		if err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := worker.Process(ctx, op); err == nil || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("heartbeat did not cancel stale worker", err)
	}
	if fixture.finishedStatus != "" {
		t.Fatal("stale worker finalized operation")
	}
}

func TestPGWorkerDomainFailureAndWithdrawalDuringClassification(t *testing.T) {
	for _, fault := range []string{"catalog_unavailable", "source_missing", "withdrawn_during_read", "source_missing_but_confirmed", "confirmation_failure"} {
		t.Run(fault, func(t *testing.T) {
			q, user, workspace := queueFixture(t)
			seedOperation(t, q, user, workspace, "inbox", 1)
			id := seedSource(t, q, user, workspace, "inbox")
			op := claimOperation(t, q)
			fixture := pipeline(t, q)
			worker := fixture.worker()
			reads := 0
			if fault == "source_missing_but_confirmed" || fault == "confirmation_failure" {
				fixture.references[id] = true
			}
			worker.Service.Domain = domainFunc(func(ctx context.Context, a Actor, action string, args, output any) error {
				if action == "list_categories" && fault == "catalog_unavailable" {
					return &DomainError{Code: "transient_failure"}
				}
				if action == "resolve_source" {
					reads++
					if fault == "source_missing" || fault == "source_missing_but_confirmed" {
						return &DomainError{Code: "source_unavailable"}
					}
					if fault == "withdrawn_during_read" && reads > 1 {
						return &DomainError{Code: "source_withdrawn"}
					}
				}
				if action == "confirm_inbox_file" && fault == "confirmation_failure" {
					return &DomainError{Code: "transient_failure"}
				}
				return fixture.domain(ctx, a, action, args, output)
			})
			if err := worker.Process(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			phase := op.Phases["inbox"]
			switch fault {
			case "withdrawn_during_read":
				if phase.Withdrawn != 1 || phase.Failed != 0 {
					t.Fatal(phase)
				}
			case "source_missing_but_confirmed":
				if phase.Succeeded != 1 {
					t.Fatal(phase)
				}
			default:
				if phase.Failed != 1 {
					t.Fatal(phase)
				}
			}
			if len(fixture.run) != 0 || fixture.classificationCalls != 0 {
				t.Fatal("failed or withdrawn source invoked provider", fixture.run)
			}
		})
	}
}

func TestPGQueueDatabaseUnavailableFailsClosed(t *testing.T) {
	q, _, _ := queueFixture(t)
	q.DB.(*pgxpool.Pool).Close()
	a := actor("inbox")
	op := &Operation{Actor: a, Phases: map[string]PhaseResult{}}
	if candidate, err := q.Claim(context.Background()); candidate != nil || err == nil {
		t.Fatal(candidate, err)
	}
	checks := []func() error{
		func() error { return q.Heartbeat(context.Background(), a) },
		func() error { _, err := q.Snapshot(context.Background(), op, "inbox"); return err },
		func() error { return q.SetFileStatus(context.Background(), a, "file", "failed", "test") },
		func() error { return q.SaveClassifications(context.Background(), a, nil) },
		func() error { return q.MarkClassifying(context.Background(), a, nil) },
		func() error { return q.FinishPhase(context.Background(), op, "inbox") },
	}
	for _, check := range checks {
		if err := check(); err == nil {
			t.Fatal("database failure accepted")
		}
	}
}

func TestPGInboxCommittedAfterFailureIsReconciledBeforeAnotherInvocation(t *testing.T) {
	for _, alreadyCommitted := range []bool{false, true} {
		t.Run(fmt.Sprint(alreadyCommitted), func(t *testing.T) {
			q, user, workspace := queueFixture(t)
			seedOperation(t, q, user, workspace, "inbox", 1)
			id := seedSource(t, q, user, workspace, "inbox")
			op := claimOperation(t, q)
			files, err := q.Snapshot(context.Background(), op, "inbox")
			if err != nil {
				t.Fatal(err)
			}
			fixture := pipeline(t, q)
			fixture.references[id] = alreadyCommitted
			worker := fixture.worker()
			runs := 0
			worker.Runner = runnerFunc(func(context.Context, Actor, AssignedFile) error {
				runs++
				fixture.references[id] = true
				return &DomainError{Code: "storage_outcome_unknown"}
			})
			if err = worker.runInboxFile(context.Background(), op.Actor, files[0]); err != nil {
				t.Fatal(err)
			}
			want := 1
			if alreadyCommitted {
				want = 0
			}
			if runs != want {
				t.Fatal("paid assignment repeated", runs, want)
			}
			latest, err := q.Files(context.Background(), op.Actor)
			if err != nil || latest[0].Status != "succeeded" {
				t.Fatal(latest, err)
			}
		})
	}
}
func TestPGOutboxReceiptReconciliationPrecedesRetryExhaustion(t *testing.T) {
	for _, exhausted := range []bool{false, true} {
		t.Run(fmt.Sprint(exhausted), func(t *testing.T) {
			q, user, workspace := queueFixture(t)
			seedOperation(t, q, user, workspace, "outbox", 1)
			id := seedSource(t, q, user, workspace, "outbox")
			op := claimOperation(t, q)
			if _, err := q.Snapshot(context.Background(), op, "outbox"); err != nil {
				t.Fatal(err)
			}
			pool := q.DB.(*pgxpool.Pool)
			if exhausted {
				mustExec(t, pool, `UPDATE wiki_operation_files SET cleaning_confirmed_at=clock_timestamp() WHERE file_id=$1`, id)
			}
			fixture := pipeline(t, q)
			worker := fixture.worker()
			runs := 0
			worker.Runner = runnerFunc(func(context.Context, Actor, AssignedFile) error {
				runs++
				mustExec(t, pool, `UPDATE wiki_operation_files SET cleaning_confirmed_at=clock_timestamp() WHERE file_id=$1`, id)
				return &DomainError{Code: "storage_outcome_unknown"}
			})
			op.Exhausted = exhausted
			if err := worker.Process(context.Background(), op); err != nil {
				t.Fatal(err)
			}
			want := 1
			if exhausted {
				want = 0
			}
			if runs != want || fixture.finishedStatus != "completed" || op.Phases["outbox"].Succeeded != 1 {
				t.Fatal(runs, fixture.finishedStatus, op.Phases)
			}
		})
	}
}
