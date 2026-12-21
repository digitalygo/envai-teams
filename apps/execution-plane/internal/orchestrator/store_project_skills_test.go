package orchestrator

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v4"
)

func TestStoreProjectSkillsScopedOrderedQuery(t *testing.T) {
	t.Parallel()
	mock := newStoreMock(t)
	store := NewStore(mock)
	updated := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery(regexp.QuoteMeta(projectSkillsQuery)).WithArgs(testProjectID).
		WillReturnRows(pgxmock.NewRows([]string{"name", "description", "content", "updated_at"}).
			AddRow("alpha", "description", []byte("first"), updated).
			AddRow("beta", "", []byte("second"), updated.Add(time.Minute)))

	skills, err := store.ProjectSkills(context.Background(), testProjectID)
	if err != nil {
		t.Fatalf("ProjectSkills() error = %v", err)
	}
	if len(skills) != 2 {
		t.Fatalf("ProjectSkills() returned %d entries, want 2", len(skills))
	}
	if skills[0].Name != "alpha" || skills[0].Description != "description" || string(skills[0].Content) != "first" || !skills[0].UpdatedAt.Equal(updated) {
		t.Errorf("ProjectSkills()[0] = %+v", skills[0])
	}
	if skills[1].Name != "beta" || skills[1].Description != "" || string(skills[1].Content) != "second" || !skills[1].UpdatedAt.Equal(updated.Add(time.Minute)) {
		t.Errorf("ProjectSkills()[1] = %+v", skills[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
	if !regexp.MustCompile(`ps\.project_id=\$1`).MatchString(projectSkillsQuery) || !regexp.MustCompile(`p\.deleted_at IS NULL`).MatchString(projectSkillsQuery) || !regexp.MustCompile(`co\.deleted_at IS NULL`).MatchString(projectSkillsQuery) || !regexp.MustCompile(`ORDER BY ps\.name, ps\.id`).MatchString(projectSkillsQuery) {
		t.Errorf("project skills query lost project scope, active parents, or stable ordering: %s", projectSkillsQuery)
	}
}

func TestStoreProjectSkillsQueryAndScanErrors(t *testing.T) {
	t.Parallel()
	queryFailure := errors.New("query failed")
	rowFailure := errors.New("rows failed")

	t.Run("query error", func(t *testing.T) {
		t.Parallel()
		mock := newStoreMock(t)
		mock.ExpectQuery(regexp.QuoteMeta(projectSkillsQuery)).WithArgs(testProjectID).WillReturnError(queryFailure)
		_, err := NewStore(mock).ProjectSkills(context.Background(), testProjectID)
		if !errors.Is(err, queryFailure) {
			t.Errorf("ProjectSkills() error = %v, want wrapped query error", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unexpected db queries: %v", err)
		}
	})

	t.Run("scan error", func(t *testing.T) {
		t.Parallel()
		mock := newStoreMock(t)
		mock.ExpectQuery(regexp.QuoteMeta(projectSkillsQuery)).WithArgs(testProjectID).
			WillReturnRows(pgxmock.NewRows([]string{"name", "description", "content", "updated_at"}).AddRow("alpha", "description", 42, time.Now()))
		_, err := NewStore(mock).ProjectSkills(context.Background(), testProjectID)
		if err == nil || !regexp.MustCompile(`scan project skill`).MatchString(err.Error()) {
			t.Errorf("ProjectSkills() error = %v, want scan error", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unexpected db queries: %v", err)
		}
	})

	t.Run("rows error", func(t *testing.T) {
		t.Parallel()
		mock := newStoreMock(t)
		rows := pgxmock.NewRows([]string{"name", "description", "content", "updated_at"}).AddRow("alpha", "description", []byte("content"), time.Now()).CloseError(rowFailure)
		mock.ExpectQuery(regexp.QuoteMeta(projectSkillsQuery)).WithArgs(testProjectID).WillReturnRows(rows)
		_, err := NewStore(mock).ProjectSkills(context.Background(), testProjectID)
		if !errors.Is(err, rowFailure) {
			t.Errorf("ProjectSkills() error = %v, want wrapped rows error", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unexpected db queries: %v", err)
		}
	})
}
