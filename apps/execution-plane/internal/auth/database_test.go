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

func TestAuthorizeWorkspace(t *testing.T) {
	t.Parallel()

	const query = `SELECT 1 FROM workspaces WHERE id = $1 AND user_id = $2`

	tests := []struct {
		name    string
		rowErr  error
		wantErr error
	}{
		{"owned", nil, nil},
		{"not owned or missing", pgx.ErrNoRows, ErrWorkspaceDenied},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newDBMock(t)
			db := &DB{pool: mock}

			exp := expectQuery(mock, query).WithArgs("wsp_"+testULID, testUserID())
			if tt.rowErr != nil {
				exp.WillReturnError(tt.rowErr)
			} else {
				exp.WillReturnRows(pgxmock.NewRows([]string{"1"}).AddRow(1))
			}

			err := db.AuthorizeWorkspace(context.Background(), "wsp_"+testULID, testUserID())
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("AuthorizeWorkspace() error = %v, want %v", err, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}

func TestAuthorizeChat(t *testing.T) {
	t.Parallel()

	const query = `SELECT 1 FROM chats WHERE id = $1 AND workspace_id = $2`

	tests := []struct {
		name    string
		rowErr  error
		wantErr error
	}{
		{"in workspace", nil, nil},
		{"wrong workspace or missing", pgx.ErrNoRows, ErrChatDenied},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newDBMock(t)
			db := &DB{pool: mock}

			exp := expectQuery(mock, query).WithArgs("cht_"+testULID, "wsp_"+testULID)
			if tt.rowErr != nil {
				exp.WillReturnError(tt.rowErr)
			} else {
				exp.WillReturnRows(pgxmock.NewRows([]string{"1"}).AddRow(1))
			}

			err := db.AuthorizeChat(context.Background(), "cht_"+testULID, "wsp_"+testULID)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("AuthorizeChat() error = %v, want %v", err, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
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
