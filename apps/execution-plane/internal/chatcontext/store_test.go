package chatcontext

import (
	"context"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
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
		WithArgs("cht_1").
		WillReturnRows(pgxmock.NewRows([]string{"context", "compact_at_seq"}).
			AddRow([]byte(sampleContext), int64(42)))

	row, err := s.Load(context.Background(), "cht_1")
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
		WithArgs("cht_new").
		WillReturnRows(pgxmock.NewRows([]string{"context", "compact_at_seq"}))

	row, err := s.Load(context.Background(), "cht_new")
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
		WithArgs("cht_2").
		WillReturnRows(pgxmock.NewRows([]string{"context", "compact_at_seq"}).
			AddRow([]byte(sampleContext), nil))

	row, err := s.Load(context.Background(), "cht_2")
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
	mock.ExpectExec(regexp.QuoteMeta(upsertContext)).
		WithArgs("cht_1", "wsp_1", []byte(sampleContext), (*int64)(nil)).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))

	if err := s.Upsert(context.Background(), "cht_1", "wsp_1", []byte(sampleContext), nil); err != nil {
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
	mock.ExpectExec(regexp.QuoteMeta(upsertContext)).
		WithArgs("cht_1", "wsp_1", []byte(sampleContext), &seq).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))

	if err := s.Upsert(context.Background(), "cht_1", "wsp_1", []byte(sampleContext), &seq); err != nil {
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
	mock.ExpectExec(regexp.QuoteMeta(upsertContext)).
		WithArgs("cht_1", "wsp_1", []byte(`[]`), (*int64)(nil)).
		WillReturnError(context.DeadlineExceeded)

	if err := s.Upsert(context.Background(), "cht_1", "wsp_1", []byte(`[]`), nil); err == nil {
		t.Fatal("Upsert() error = nil, want a propagated db error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}
