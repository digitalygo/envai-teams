package chatcontext

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/pashagolub/pgxmock/v4"
)

// newStoreMock returns a pgxmock pool and a Store over it.
func newStoreMock(t *testing.T) (pgxmock.PgxPoolIface, *Store) {
	t.Helper()
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	return mock, NewStore(mock)
}

const sampleContext = `[{"role":"system","compact":true,"content":"dense summary"},{"role":"user","content":"hi"},{"role":"assistant","content":"ok"}]`

// TestLoadFound verifies the Load SQL and the row decoding, including the
// compaction marker.
func TestLoadFound(t *testing.T) {
	t.Parallel()

	mock, s := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(loadContext)).
		WithArgs("prj_1", "wsp_1", "cht_1").
		WillReturnRows(pgxmock.NewRows([]string{"context", "compact_at_seq", "has_context", "scope_conflict"}).
			AddRow([]byte(sampleContext), int64(42), true, false))

	row, err := s.Load(context.Background(), "prj_1", "wsp_1", "cht_1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !row.Found {
		t.Fatal("Load() Found = false, want true")
	}
	if string(row.Context) != sampleContext {
		t.Errorf("Load() context = %q, want %q", row.Context, sampleContext)
	}
	if row.CompactAtSeq == nil || *row.CompactAtSeq != 42 {
		t.Errorf("Load() CompactAtSeq = %v, want 42", row.CompactAtSeq)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestLoadMissing verifies a chat without a context row is not an error:
// Found is false and the compaction marker is nil.
func TestLoadMissing(t *testing.T) {
	t.Parallel()

	mock, s := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(loadContext)).
		WithArgs("prj_1", "wsp_1", "cht_new").
		WillReturnRows(pgxmock.NewRows([]string{"context", "compact_at_seq", "has_context", "scope_conflict"}).
			AddRow(nil, nil, false, false))

	row, err := s.Load(context.Background(), "prj_1", "wsp_1", "cht_new")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if row.Found {
		t.Fatal("Load() Found = true, want false for a missing row")
	}
	if row.CompactAtSeq != nil {
		t.Errorf("Load() CompactAtSeq = %v, want nil", row.CompactAtSeq)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestLoadUncompactedNull verifies a row with a NULL compaction marker
// decodes to a nil pointer.
func TestLoadUncompactedNull(t *testing.T) {
	t.Parallel()

	mock, s := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(loadContext)).
		WithArgs("prj_1", "wsp_1", "cht_2").
		WillReturnRows(pgxmock.NewRows([]string{"context", "compact_at_seq", "has_context", "scope_conflict"}).
			AddRow([]byte(sampleContext), nil, true, false))

	row, err := s.Load(context.Background(), "prj_1", "wsp_1", "cht_2")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !row.Found {
		t.Fatal("Load() Found = false, want true")
	}
	if row.CompactAtSeq != nil {
		t.Errorf("Load() CompactAtSeq = %v, want nil", row.CompactAtSeq)
	}
}

// TestUpsert verifies the upsert SQL and the argument list: the context
// JSON, the compaction marker (nil for an uncompacted context) and now() as
// updated_at.
func TestUpsert(t *testing.T) {
	t.Parallel()

	mock, s := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(upsertContext)).
		WithArgs("prj_1", "wsp_1", "cht_1", []byte(sampleContext), (*int64)(nil)).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))

	if err := s.Upsert(context.Background(), "prj_1", "wsp_1", "cht_1", []byte(sampleContext), nil); err != nil {
		t.Fatalf("Upsert() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestUpsertWithCompactionMarker verifies a compacted context carries its
// seq.
func TestUpsertWithCompactionMarker(t *testing.T) {
	t.Parallel()

	mock, s := newStoreMock(t)
	seq := int64(42)
	mock.ExpectQuery(regexp.QuoteMeta(upsertContext)).
		WithArgs("prj_1", "wsp_1", "cht_1", []byte(sampleContext), &seq).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))

	if err := s.Upsert(context.Background(), "prj_1", "wsp_1", "cht_1", []byte(sampleContext), &seq); err != nil {
		t.Fatalf("Upsert() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestUpsertDBError propagates the database error so the chat layer can log
// it and continue.
func TestUpsertDBError(t *testing.T) {
	t.Parallel()

	mock, s := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(upsertContext)).
		WithArgs("prj_1", "wsp_1", "cht_1", []byte(`[]`), (*int64)(nil)).
		WillReturnError(context.DeadlineExceeded)

	if err := s.Upsert(context.Background(), "prj_1", "wsp_1", "cht_1", []byte(`[]`), nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Upsert() error = %v, want propagated deadline error", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

func TestContextQueriesValidateParentLivenessAndLockChat(t *testing.T) {
	queries := []string{loadContext, upsertContext}
	conditions := []string{
		"JOIN workspaces w ON w.id = c.workspace_id AND w.project_id = c.project_id",
		"JOIN projects p ON p.id = c.project_id",
		"JOIN companies co ON co.id = p.company_id",
		"WHERE c.project_id = $1",
		"AND c.workspace_id = $2",
		"AND c.id = $3",
		"AND c.deleted_at IS NULL",
		"AND w.deleted_at IS NULL",
		"AND p.deleted_at IS NULL",
		"AND co.deleted_at IS NULL",
		"FOR SHARE OF c",
	}
	for _, query := range queries {
		for _, condition := range conditions {
			if !strings.Contains(query, condition) {
				t.Errorf("query %q does not contain %q", query, condition)
			}
		}
	}
	if !strings.Contains(loadContext, "cc.project_id IS DISTINCT FROM c.project_id OR cc.workspace_id IS DISTINCT FROM c.workspace_id") {
		t.Error("load query does not reject context ownership conflicts")
	}
	if !strings.Contains(upsertContext, "WHERE chat_contexts.project_id = EXCLUDED.project_id AND chat_contexts.workspace_id = EXCLUDED.workspace_id") {
		t.Error("upsert query does not reject context ownership conflicts")
	}
}

func TestLoadDBError(t *testing.T) {
	t.Parallel()

	mock, s := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(loadContext)).
		WithArgs("prj_1", "wsp_1", "cht_1").
		WillReturnError(context.DeadlineExceeded)

	if _, err := s.Load(context.Background(), "prj_1", "wsp_1", "cht_1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Load() error = %v, want propagated deadline error", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

func TestLoadRejectsUnavailableParentScope(t *testing.T) {
	for _, parent := range []string{"company", "project", "workspace", "chat", "project scope", "workspace scope", "chat scope"} {
		t.Run(parent, func(t *testing.T) {
			t.Parallel()
			mock, s := newStoreMock(t)
			mock.ExpectQuery(regexp.QuoteMeta(loadContext)).
				WithArgs("prj_1", "wsp_1", "cht_1").
				WillReturnRows(pgxmock.NewRows([]string{"context", "compact_at_seq", "has_context", "scope_conflict"}))

			row, err := s.Load(context.Background(), "prj_1", "wsp_1", "cht_1")
			if !errors.Is(err, errChatUnavailable) {
				t.Fatalf("Load() error = %v, want generic unavailable error", err)
			}
			if err.Error() != errChatUnavailable.Error() {
				t.Errorf("Load() error = %q, want generic unavailable error", err)
			}
			if row.Found {
				t.Error("Load() Found = true for unavailable scope")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db calls: %v", err)
			}
		})
	}
}

func TestLoadRejectsContextOwnerConflict(t *testing.T) {
	t.Parallel()

	mock, s := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(loadContext)).
		WithArgs("prj_1", "wsp_1", "cht_1").
		WillReturnRows(pgxmock.NewRows([]string{"context", "compact_at_seq", "has_context", "scope_conflict"}).
			AddRow([]byte(sampleContext), int64(42), true, true))

	row, err := s.Load(context.Background(), "prj_1", "wsp_1", "cht_1")
	if !errors.Is(err, errChatUnavailable) {
		t.Fatalf("Load() error = %v, want generic unavailable error", err)
	}
	if row.Found {
		t.Error("Load() Found = true for conflicting context owner")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

func TestUpsertRejectsUnavailableParentScope(t *testing.T) {
	cases := []struct {
		name        string
		projectID   string
		workspaceID string
		chatID      string
	}{
		{name: "company tombstone", projectID: "prj_1", workspaceID: "wsp_1", chatID: "cht_1"},
		{name: "project tombstone", projectID: "prj_1", workspaceID: "wsp_1", chatID: "cht_1"},
		{name: "workspace tombstone", projectID: "prj_1", workspaceID: "wsp_1", chatID: "cht_1"},
		{name: "chat tombstone", projectID: "prj_1", workspaceID: "wsp_1", chatID: "cht_1"},
		{name: "project mismatch", projectID: "prj_other", workspaceID: "wsp_1", chatID: "cht_1"},
		{name: "workspace mismatch", projectID: "prj_1", workspaceID: "wsp_other", chatID: "cht_1"},
		{name: "chat mismatch", projectID: "prj_1", workspaceID: "wsp_1", chatID: "cht_other"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mock, s := newStoreMock(t)
			mock.ExpectQuery(regexp.QuoteMeta(upsertContext)).
				WithArgs(tc.projectID, tc.workspaceID, tc.chatID, []byte(sampleContext), (*int64)(nil)).
				WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))

			err := s.Upsert(context.Background(), tc.projectID, tc.workspaceID, tc.chatID, []byte(sampleContext), nil)
			if !errors.Is(err, errChatUnavailable) {
				t.Fatalf("Upsert() error = %v, want generic unavailable error", err)
			}
			if err.Error() != errChatUnavailable.Error() {
				t.Errorf("Upsert() error = %q, want generic unavailable error", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db calls: %v", err)
			}
		})
	}
}

func TestUpsertRejectsExistingContextOwnerConflict(t *testing.T) {
	t.Parallel()

	mock, s := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(upsertContext)).
		WithArgs("prj_1", "wsp_1", "cht_1", []byte(sampleContext), (*int64)(nil)).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))

	err := s.Upsert(context.Background(), "prj_1", "wsp_1", "cht_1", []byte(sampleContext), nil)
	if !errors.Is(err, errChatUnavailable) {
		t.Fatalf("Upsert() error = %v, want generic unavailable error", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

func TestConcurrentUpsertsKeepInputScopes(t *testing.T) {
	mock, s := newStoreMock(t)
	mock.MatchExpectationsInOrder(false)

	const writes = 12
	type write struct {
		projectID   string
		workspaceID string
		chatID      string
		context     []byte
	}
	inputs := make([]write, writes)
	for i := range inputs {
		inputs[i] = write{
			projectID:   fmt.Sprintf("prj_%d", i),
			workspaceID: fmt.Sprintf("wsp_%d", i),
			chatID:      fmt.Sprintf("cht_%d", i),
			context:     []byte(fmt.Sprintf("[%d]", i)),
		}
		mock.ExpectQuery(regexp.QuoteMeta(upsertContext)).
			WithArgs(inputs[i].projectID, inputs[i].workspaceID, inputs[i].chatID, inputs[i].context, (*int64)(nil)).
			WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))
	}

	start := make(chan struct{})
	errs := make(chan error, writes)
	var wg sync.WaitGroup
	for _, input := range inputs {
		wg.Add(1)
		go func(input write) {
			defer wg.Done()
			<-start
			errs <- s.Upsert(context.Background(), input.projectID, input.workspaceID, input.chatID, input.context, nil)
		}(input)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent Upsert() error = %v", err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}
