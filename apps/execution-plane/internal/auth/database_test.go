package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

func newDBMock(t *testing.T) pgxmock.PgxPoolIface {
	t.Helper()
	db, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	return db
}

func TestAuthorizeKey(t *testing.T) {
	t.Parallel()

	const query = `SELECT user_id, revoked_at IS NOT NULL FROM api_keys WHERE id = $1`

	tests := []struct {
		name    string
		userID  string
		revoked bool
		rowErr  error
		subject string
		wantErr error
	}{
		{"active and owned", testUserID(), false, nil, testUserID(), nil},
		{"not found", "", false, pgx.ErrNoRows, testUserID(), ErrKeyNotFound},
		{"revoked", testUserID(), true, nil, testUserID(), ErrKeyRevoked},
		{"owner mismatch", "usr_other", false, nil, testUserID(), ErrKeyUserMismatch},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newDBMock(t)
			db := &DB{pool: mock}

			exp := expectQuery(mock, query).WithArgs(testKeyID())
			if tt.rowErr != nil {
				exp.WillReturnError(tt.rowErr)
			} else {
				exp.WillReturnRows(pgxmock.NewRows([]string{"user_id", "revoked"}).AddRow(tt.userID, tt.revoked))
			}

			err := db.AuthorizeKey(context.Background(), testKeyID(), tt.subject)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("AuthorizeKey() error = %v, want %v", err, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}

func TestResolveChatTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		rowErr     error
		wantErr    error
		wantTarget ChatTarget
	}{
		{"owned chat", nil, nil, ChatTarget{ChatID: "cht_" + testULID, WorkspaceID: "wsp_" + testULID, TeamID: "team_" + testULID}},
		{"missing or foreign", pgx.ErrNoRows, ErrChatNotFound, ChatTarget{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newDBMock(t)
			db := &DB{pool: mock}

			exp := expectQuery(mock, chatTargetQuery).WithArgs("cht_"+testULID, testUserID())
			if tt.rowErr != nil {
				exp.WillReturnError(tt.rowErr)
			} else {
				exp.WillReturnRows(pgxmock.NewRows([]string{"workspace_id", "team_id"}).AddRow("wsp_"+testULID, "team_"+testULID))
			}

			got, err := db.ResolveChatTarget(context.Background(), "cht_"+testULID, testUserID())
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("ResolveChatTarget() error = %v, want %v", err, tt.wantErr)
			}
			if err == nil {
				if got != tt.wantTarget {
					t.Errorf("ResolveChatTarget() = %+v, want %+v", got, tt.wantTarget)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}

func TestResolveChatTargetDatabaseError(t *testing.T) {
	t.Parallel()

	mock := newDBMock(t)
	db := &DB{pool: mock}

	expectQuery(mock, chatTargetQuery).WithArgs("cht_"+testULID, testUserID()).
		WillReturnError(errors.New("connection refused"))

	_, err := db.ResolveChatTarget(context.Background(), "cht_"+testULID, testUserID())
	if !errors.Is(err, ErrDatabase) {
		t.Errorf("ResolveChatTarget() error = %v, want ErrDatabase", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestRevokedQuery(t *testing.T) {
	t.Parallel()

	const query = `SELECT revoked_at IS NOT NULL FROM api_keys WHERE id = $1`

	tests := []struct {
		name    string
		revoked bool
		rowErr  error
		want    bool
	}{
		{"active row", false, nil, false},
		{"revoked row", true, nil, true},
		{"missing row fails closed", false, pgx.ErrNoRows, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newDBMock(t)
			db := &DB{pool: mock}

			exp := expectQuery(mock, query).WithArgs(testKeyID())
			if tt.rowErr != nil {
				exp.WillReturnError(tt.rowErr)
			} else {
				exp.WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(tt.revoked))
			}

			got, err := db.revoked(context.Background(), testKeyID())
			if err != nil {
				t.Fatalf("revoked() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("revoked() = %v, want %v", got, tt.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}
