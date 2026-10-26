package completions

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
)

// newWriterMock returns a pgxmock pool and a PGWriter over it.
func newWriterMock(t *testing.T) (pgxmock.PgxPoolIface, *PGWriter) {
	t.Helper()
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	return mock, NewPGWriter(mock)
}

// TestWriteUpsert verifies the SQL and the exact argument list of the
// INSERT ... ON CONFLICT upsert for a terminal record: jsonb columns are
// serialized arrays/objects with integer numbers, nil pointers become NULL.
func TestWriteUpsert(t *testing.T) {
	t.Parallel()

	mock, w := newWriterMock(t)

	started := time.Date(2026, 8, 19, 8, 0, 0, 0, time.UTC)
	finished := started.Add(2 * time.Second)
	duration := int64(2000)
	hash := "sha256:abc"
	r := Record{
		ID:                "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID:       "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		ChatID:            "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		TeamID:            "team_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		ProjectID:         "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		APIKeyID:          "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		ModelOrchestrator: "anthropic/claude-sonnet-4-5",
		ModelsSubagents:   []string{"openai/gpt-5-mini", "openai/gpt-4o"},
		StartedAt:         started,
		FinishedAt:        &finished,
		DurationMs:        &duration,
		Usage: Usage{
			PromptTokens:     1200,
			CompletionTokens: 340,
			SpriteCPUMs:      1500,
			SpriteRAMGBMs:    12,
		},
		CostUSD:      0.000023,
		Status:       StatusSucceeded,
		FinishReason: FinishStop,
		ContentHash:  &hash,
	}

	if !strings.Contains(upsertCompletion, "cost_usd") || strings.Contains(upsertCompletion, "cost_cents") {
		t.Error("upsert SQL must reference the cost_usd column, not cost_cents")
	}

	mock.ExpectExec(regexp.QuoteMeta(upsertCompletion)).
		WithArgs(
			r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID,
			r.ModelOrchestrator, []byte(`["openai/gpt-5-mini","openai/gpt-4o"]`), r.StartedAt,
			&finished, &duration,
			[]byte(`{"prompt_tokens":1200,"completion_tokens":340,"sprite_cpu_ms":1500,"sprite_ram_gb_ms":12}`),
			0.000023, r.Status, r.FinishReason, &hash,
		).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))

	if err := w.Write(context.Background(), r); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestWriteRunningRecord verifies the NULL handling of the non-terminal
// fields: empty strings and nil pointers are written as NULL, nil
// models_subagents becomes an empty JSON array (the column default), and the
// usage object keeps integer numbers.
func TestWriteRunningRecord(t *testing.T) {
	t.Parallel()

	mock, w := newWriterMock(t)

	r := Record{
		ID:          "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		WorkspaceID: "wsp_1",
		ChatID:      "cht_1",
		TeamID:      "team_1",
		ProjectID:   "prj_1",
		APIKeyID:    "key_1",
		StartedAt:   time.Date(2026, 8, 19, 8, 0, 0, 0, time.UTC),
		Usage: Usage{
			PromptTokens: 10,
		},
		Status: StatusRunning,
	}

	mock.ExpectExec(regexp.QuoteMeta(upsertCompletion)).
		WithArgs(
			r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID,
			nil, []byte(`[]`), r.StartedAt,
			(*time.Time)(nil), (*int64)(nil),
			[]byte(`{"prompt_tokens":10,"completion_tokens":0,"sprite_cpu_ms":0,"sprite_ram_gb_ms":0}`),
			0.0, r.Status, nil, (*string)(nil),
		).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))

	if err := w.Write(context.Background(), r); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestWriteDBError propagates the database error, so the runtime can ignore
// it best-effort without losing the distinction between a failed write and
// no write at all.
func TestWriteRequiresProjectKeyAttribution(t *testing.T) {
	t.Parallel()
	mock, writer := newWriterMock(t)
	if err := writer.Write(context.Background(), Record{ID: "cmpl_test"}); err != ErrTurnClaim {
		t.Fatalf("Write() error = %v, want ErrTurnClaim", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteDBError(t *testing.T) {
	t.Parallel()

	mock, w := newWriterMock(t)
	mock.ExpectExec(regexp.QuoteMeta(upsertCompletion)).
		WithArgs(
			"cmpl_x", "prj_x", "key_x", "w", "c", "t", nil, []byte(`[]`), time.Time{},
			(*time.Time)(nil), (*int64)(nil),
			[]byte(`{"prompt_tokens":0,"completion_tokens":0,"sprite_cpu_ms":0,"sprite_ram_gb_ms":0}`),
			0.0, StatusRunning, nil, (*string)(nil),
		).
		WillReturnError(context.DeadlineExceeded)

	r := Record{
		ID:          "cmpl_x",
		WorkspaceID: "w",
		ChatID:      "c",
		TeamID:      "t",
		ProjectID:   "prj_x",
		APIKeyID:    "key_x",
		Status:      StatusRunning,
	}
	if err := w.Write(context.Background(), r); err == nil {
		t.Fatal("Write() error = nil, want a propagated db error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}
