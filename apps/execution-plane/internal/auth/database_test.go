package auth

import (
	"context"
	"errors"
	"regexp"
	"strings"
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

	const tokenHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	tests := []struct {
		name           string
		storedProject  string
		storedHash     string
		expired        bool
		revoked        bool
		projectDeleted bool
		companyDeleted bool
		rowErr         error
		projectID      string
		tokenHash      string
		wantErr        error
	}{
		{name: "active project key", storedProject: testProjectID(), storedHash: tokenHash, projectID: testProjectID(), tokenHash: tokenHash},
		{name: "not found", rowErr: pgx.ErrNoRows, projectID: testProjectID(), tokenHash: tokenHash, wantErr: ErrKeyNotFound},
		{name: "revoked", storedProject: testProjectID(), storedHash: tokenHash, revoked: true, projectID: testProjectID(), tokenHash: tokenHash, wantErr: ErrKeyRevoked},
		{name: "expired", storedProject: testProjectID(), storedHash: tokenHash, expired: true, projectID: testProjectID(), tokenHash: tokenHash, wantErr: ErrKeyExpired},
		{name: "project mismatch", storedProject: "prj_other", storedHash: tokenHash, projectID: testProjectID(), tokenHash: tokenHash, wantErr: ErrKeyProjectMismatch},
		{name: "hash mismatch", storedProject: testProjectID(), storedHash: strings.Repeat("b", 64), projectID: testProjectID(), tokenHash: tokenHash, wantErr: ErrKeyHashMismatch},
		{name: "deleted project", storedProject: testProjectID(), storedHash: tokenHash, projectDeleted: true, projectID: testProjectID(), tokenHash: tokenHash, wantErr: ErrProjectUnavailable},
		{name: "deleted company", storedProject: testProjectID(), storedHash: tokenHash, companyDeleted: true, projectID: testProjectID(), tokenHash: tokenHash, wantErr: ErrProjectUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newDBMock(t)
			db := &DB{pool: mock}
			expectation := expectQuery(mock, authorizeKeyQuery).WithArgs(testKeyID())
			if tt.rowErr != nil {
				expectation.WillReturnError(tt.rowErr)
			} else {
				expectation.WillReturnRows(pgxmock.NewRows([]string{"project_id", "token_hash", "expired", "revoked", "project_deleted", "company_deleted"}).AddRow(tt.storedProject, tt.storedHash, tt.expired, tt.revoked, tt.projectDeleted, tt.companyDeleted))
			}
			err := db.AuthorizeKey(context.Background(), testKeyID(), tt.projectID, tt.tokenHash)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("AuthorizeKey() error = %v, want %v", err, tt.wantErr)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}

func TestAuthorizeAttributedKey(t *testing.T) {
	t.Parallel()
	if strings.Contains(authorizeKeyQuery, "created_by_user_id") {
		t.Fatal("attributed key authorization depends on its creator")
	}

	mock := newDBMock(t)
	db := &DB{pool: mock}
	expectQuery(mock, authorizeKeyQuery).WithArgs(testKeyID()).
		WillReturnRows(pgxmock.NewRows([]string{"project_id", "token_hash", "expired", "revoked", "project_deleted", "company_deleted"}).AddRow(testProjectID(), "persisted-hash", false, false, false, false))
	if err := db.AuthorizeAttributedKey(context.Background(), testKeyID(), testProjectID()); err != nil {
		t.Fatalf("AuthorizeAttributedKey() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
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
		{name: "project chat", wantTarget: ChatTarget{ChatID: "cht_" + testULID, ProjectID: testProjectID(), WorkspaceID: "wsp_" + testULID, TeamID: "team_" + testULID}},
		{name: "missing or foreign", rowErr: pgx.ErrNoRows, wantErr: ErrChatNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newDBMock(t)
			db := &DB{pool: mock}
			expectation := expectQuery(mock, chatTargetQuery).WithArgs("cht_"+testULID, testProjectID())
			if tt.rowErr != nil {
				expectation.WillReturnError(tt.rowErr)
			} else {
				expectation.WillReturnRows(pgxmock.NewRows([]string{"project_id", "workspace_id", "team_id"}).AddRow(testProjectID(), "wsp_"+testULID, "team_"+testULID))
			}
			got, err := db.ResolveChatTarget(context.Background(), "cht_"+testULID, testProjectID())
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("ResolveChatTarget() error = %v, want %v", err, tt.wantErr)
			}
			if err == nil && got != tt.wantTarget {
				t.Errorf("ResolveChatTarget() = %+v, want %+v", got, tt.wantTarget)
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
	expectQuery(mock, chatTargetQuery).WithArgs("cht_"+testULID, testProjectID()).
		WillReturnError(errors.New("connection refused"))
	_, err := db.ResolveChatTarget(context.Background(), "cht_"+testULID, testProjectID())
	if !errors.Is(err, ErrDatabase) {
		t.Errorf("ResolveChatTarget() error = %v, want ErrDatabase", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestCheckChatParents(t *testing.T) {
	t.Parallel()

	mock := newDBMock(t)
	db := NewDBWithQueryRower(mock)
	targets := []ChatTarget{
		{ChatID: "cht_live", ProjectID: "prj_live", WorkspaceID: "wsp_live"},
		{ChatID: "cht_cut", ProjectID: "prj_cut", WorkspaceID: "wsp_cut"},
	}
	mock.ExpectQuery(regexp.QuoteMeta(chatParentLivenessQuery)).
		WithArgs([]string{"cht_live", "cht_cut"}, []string{"prj_live", "prj_cut"}, []string{"wsp_live", "wsp_cut"}).
		WillReturnRows(pgxmock.NewRows([]string{"chat_id", "active"}).AddRow("cht_live", true).AddRow("cht_cut", false))

	active, err := db.CheckChatParents(context.Background(), targets)
	if err != nil {
		t.Fatalf("CheckChatParents() error = %v", err)
	}
	if !active["cht_live"] || active["cht_cut"] {
		t.Errorf("parent liveness = %v, want live chat true and cut chat false", active)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestCheckChatParentsFailsClosedOnDatabaseErrors(t *testing.T) {
	t.Parallel()

	mock := newDBMock(t)
	db := NewDBWithQueryRower(mock)
	target := ChatTarget{ChatID: "cht_live", ProjectID: "prj_live", WorkspaceID: "wsp_live"}
	mock.ExpectQuery(regexp.QuoteMeta(chatParentLivenessQuery)).
		WithArgs([]string{"cht_live"}, []string{"prj_live"}, []string{"wsp_live"}).
		WillReturnError(errors.New("connection refused"))

	if _, err := db.CheckChatParents(context.Background(), []ChatTarget{target}); !errors.Is(err, ErrDatabase) {
		t.Fatalf("CheckChatParents() error = %v, want ErrDatabase", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestCheckChatParentsRejectsIncompleteResults(t *testing.T) {
	t.Parallel()

	mock := newDBMock(t)
	db := NewDBWithQueryRower(mock)
	targets := []ChatTarget{
		{ChatID: "cht_live", ProjectID: "prj_live", WorkspaceID: "wsp_live"},
		{ChatID: "cht_cut", ProjectID: "prj_cut", WorkspaceID: "wsp_cut"},
	}
	mock.ExpectQuery(regexp.QuoteMeta(chatParentLivenessQuery)).
		WithArgs([]string{"cht_live", "cht_cut"}, []string{"prj_live", "prj_cut"}, []string{"wsp_live", "wsp_cut"}).
		WillReturnRows(pgxmock.NewRows([]string{"chat_id", "active"}).AddRow("cht_live", true))

	if _, err := db.CheckChatParents(context.Background(), targets); !errors.Is(err, ErrDatabase) {
		t.Fatalf("CheckChatParents() error = %v, want ErrDatabase", err)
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
		{name: "active row"},
		{name: "revoked row", revoked: true, want: true},
		{name: "missing row fails closed", rowErr: pgx.ErrNoRows, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newDBMock(t)
			db := &DB{pool: mock}
			expectation := expectQuery(mock, query).WithArgs(testKeyID())
			if tt.rowErr != nil {
				expectation.WillReturnError(tt.rowErr)
			} else {
				expectation.WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(tt.revoked))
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
