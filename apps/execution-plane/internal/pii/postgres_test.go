package pii

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

func piiFixture(t *testing.T) (*pgxpool.Pool, Scope, Claim, Scope, Scope) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for PostgreSQL PII integration")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	var scopesTable, turnsTable *string
	if err = pool.QueryRow(ctx, `SELECT to_regclass('public.pii_dictionary_scopes'),to_regclass('public.pii_dictionary_turns')`).Scan(&scopesTable, &turnsTable); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	if scopesTable == nil || turnsTable == nil {
		pool.Close()
		t.Skip("PII dictionary migration is not applied")
	}
	project, apiKey, workspace, _, team := createPIIOwner(t, pool)
	chat := createPIIChat(t, pool, project, workspace, team)
	destination := createPIIChat(t, pool, project, workspace, team)
	foreignProject, foreignAPIKey, foreignWorkspace, _, foreignTeam := createPIIOwner(t, pool)
	foreignChat := createPIIChat(t, pool, foreignProject, foreignWorkspace, foreignTeam)
	claim := Claim{TurnID: usage.ID("cmpl_"), APIKeyID: apiKey, Token: usage.ID("claim_"), Fence: 1}
	if _, err = pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,1,clock_timestamp()+interval '1 hour','running',clock_timestamp(),clock_timestamp(),clock_timestamp())`, claim.TurnID, chat, project, apiKey, workspace, team, claim.Token); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `UPDATE execution_turn_journal SET status='cancelled' WHERE project_id=$1 AND status='running'`, project)
		pool.Close()
	})
	scope := Scope{ProjectID: project, WorkspaceID: workspace, ChatID: chat}
	destinationScope := Scope{ProjectID: project, WorkspaceID: workspace, ChatID: destination}
	foreignScope := Scope{ProjectID: foreignProject, WorkspaceID: foreignWorkspace, ChatID: foreignChat}
	_ = foreignAPIKey
	return pool, scope, claim, destinationScope, foreignScope
}

func createPIIOwner(t *testing.T, pool *pgxpool.Pool) (string, string, string, string, string) {
	t.Helper()
	ctx := context.Background()
	company := usage.ID("com_")
	project := usage.ID("prj_")
	apiKey := usage.ID("key_")
	workspace := usage.ID("wsp_")
	agent := usage.ID("agt_")
	team := usage.ID("team_")
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies(id,name,created_at,updated_at) VALUES($1,'pii fixture',clock_timestamp(),clock_timestamp())`, []any{company}},
		{`INSERT INTO projects(id,company_id,name,created_at,updated_at) VALUES($1,$2,'pii fixture',clock_timestamp(),clock_timestamp())`, []any{project, company}},
		{`INSERT INTO api_keys(id,project_id,name,token_hash,kid,created_at,updated_at) VALUES($1,$2,'pii fixture',repeat('a',64),$3,clock_timestamp(),clock_timestamp())`, []any{apiKey, project, usage.ID("sig_")}},
		{`INSERT INTO workspaces(id,project_id,name) VALUES($1,$2,'pii fixture')`, []any{workspace, project}},
		{`INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode) VALUES($1,$2,'pii fixture','fixture','orchestrator')`, []any{agent, project}},
		{`INSERT INTO teams(id,project_id,name,orchestrator_id) VALUES($1,$2,'pii fixture',$3)`, []any{team, project, agent}},
	} {
		if _, err := pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	return project, apiKey, workspace, agent, team
}

func createPIIChat(t *testing.T, pool *pgxpool.Pool, project, workspace, team string) string {
	t.Helper()
	chat := usage.ID("cht_")
	if _, err := pool.Exec(context.Background(), `INSERT INTO chats(id,workspace_id,project_id,team_id) VALUES($1,$2,$3,$4)`, chat, workspace, project, team); err != nil {
		t.Fatal(err)
	}
	return chat
}

func newTestStore(t *testing.T, pool *pgxpool.Pool) *PostgresStore {
	t.Helper()
	store, err := NewPostgresStore(pool, testKeyring(t, "test-key", 7), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestPostgresBeginSaveRecoverAndCiphertext(t *testing.T) {
	pool, scope, claim, _, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	begin, err := store.Begin(ctx, scope, claim, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if begin.Revision != 1 || begin.TurnRevision != 1 || begin.Dictionary["[EMAIL_1]"] != "Alice" || len(begin.Delta) != 0 {
		t.Fatal(begin)
	}
	first, err := store.Save(ctx, scope, claim, begin, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob"}, map[string]string{"[EMAIL_2]": "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Save(ctx, scope, claim, first, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[CITY_1]": "Rome"}, map[string]string{"[CITY_1]": "Rome"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Revision != 3 || second.TurnRevision != 3 || len(second.Dictionary) != 3 || len(second.Delta) != 2 {
		t.Fatal(second)
	}
	var scopeEnvelope, turnEnvelope string
	var scopeRevision, turnRevision int64
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_scopes WHERE chat_id=$1`, scope.ChatID).Scan(&scopeRevision, &scopeEnvelope); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_turns WHERE turn_id=$1`, claim.TurnID).Scan(&turnRevision, &turnEnvelope); err != nil {
		t.Fatal(err)
	}
	if scopeRevision != 3 || turnRevision != 3 {
		t.Fatal(scopeRevision, turnRevision)
	}
	for _, secret := range []string{"Alice", "Bob", "Rome"} {
		if strings.Contains(scopeEnvelope, secret) || strings.Contains(turnEnvelope, secret) {
			t.Fatalf("ciphertext contains %q", secret)
		}
	}
	recovered, err := NewPostgresStore(pool, testKeyring(t, "test-key", 7), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	full, err := recovered.Recover(ctx, scope, "")
	if err != nil || full.Revision != 3 || len(full.Dictionary) != 3 || len(full.Delta) != 0 || len(full.Seed) != 0 {
		t.Fatal(full, err)
	}
	turnSnapshot, err := recovered.Recover(ctx, scope, claim.TurnID)
	if err != nil || turnSnapshot.Revision != 3 || turnSnapshot.TurnRevision != 3 || turnSnapshot.Seed["[EMAIL_1]"] != "Alice" || len(turnSnapshot.Delta) != 2 || len(turnSnapshot.Dictionary) != 3 {
		t.Fatal(turnSnapshot, err)
	}
	replay, err := recovered.Begin(ctx, scope, claim, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil || replay.Revision != 3 || replay.TurnRevision != 3 || len(replay.Dictionary) != 3 || len(replay.Delta) != 2 {
		t.Fatal(replay, err)
	}
	if _, err = recovered.Begin(ctx, scope, claim, map[string]string{"[EMAIL_1]": "Mallory"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	if _, err = recovered.Begin(ctx, scope, claim, map[string]string{"[EMAIL_9]": "Eve"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	stale := second
	stale.Revision--
	if _, err = recovered.Save(ctx, scope, claim, stale, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[CITY_1]": "Rome", "[ORG_1]": "Acme"}, map[string]string{"[ORG_1]": "Acme"}); !errors.Is(err, ErrRevision) {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT revision FROM pii_dictionary_scopes WHERE chat_id=$1`, scope.ChatID).Scan(&scopeRevision); err != nil || scopeRevision != 3 {
		t.Fatal(scopeRevision, err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET status='completed',finished_at=clock_timestamp() WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err = recovered.Save(ctx, scope, claim, second, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[CITY_1]": "Rome", "[ORG_1]": "Acme"}, map[string]string{"[ORG_1]": "Acme"}); !errors.Is(err, ErrClaim) {
		t.Fatal(err)
	}
}

func TestPostgresBeginRejectsInvalidClaimWithoutState(t *testing.T) {
	pool, scope, claim, _, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	wrongToken := claim
	wrongToken.Token = "other_claim"
	if _, err := store.Begin(ctx, scope, wrongToken, nil); !errors.Is(err, ErrClaim) {
		t.Fatal(err)
	}
	wrongFence := claim
	wrongFence.Fence = 9
	if _, err := store.Begin(ctx, scope, wrongFence, nil); !errors.Is(err, ErrClaim) {
		t.Fatal(err)
	}
	unknown := claim
	unknown.TurnID = usage.ID("cmpl_")
	if _, err := store.Begin(ctx, scope, unknown, nil); !errors.Is(err, ErrClaim) {
		t.Fatal(err)
	}
	foreign := scope
	foreign.ProjectID = usage.ID("prj_")
	if _, err := store.Begin(ctx, foreign, claim, nil); !errors.Is(err, ErrInvalidScope) {
		t.Fatal(err)
	}
	if _, err := store.Begin(ctx, scope, claim, map[string]string{"[EMAIL_0]": "x"}); !errors.Is(err, ErrInvalidDictionary) {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(ctx, scope, claim, nil); !errors.Is(err, ErrClaim) {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()+interval '1 hour',status='completed',finished_at=clock_timestamp() WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(ctx, scope, claim, nil); !errors.Is(err, ErrClaim) {
		t.Fatal(err)
	}
	var scopes, turns int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pii_dictionary_scopes WHERE chat_id=$1),(SELECT count(*) FROM pii_dictionary_turns WHERE turn_id=$2)`, scope.ChatID, claim.TurnID).Scan(&scopes, &turns); err != nil || scopes != 0 || turns != 0 {
		t.Fatal(scopes, turns, err)
	}
}

func TestPostgresExpiryFailsClosedAndFork(t *testing.T) {
	pool, scope, claim, destination, foreign := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	begin, err := store.Begin(ctx, scope, claim, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Save(ctx, scope, claim, begin, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob"}, map[string]string{"[EMAIL_2]": "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	var originalEnvelope string
	var originalRevision int64
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_scopes WHERE chat_id=$1`, scope.ChatID).Scan(&originalRevision, &originalEnvelope); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_turns SET expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Save(ctx, scope, claim, saved, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[ORG_1]": "Acme"}, map[string]string{"[ORG_1]": "Acme"}); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_turns SET expires_at=clock_timestamp()+interval '1 hour' WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_scopes SET expires_at=clock_timestamp()-interval '1 second' WHERE chat_id=$1`, scope.ChatID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Save(ctx, scope, claim, saved, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[ORG_1]": "Acme"}, map[string]string{"[ORG_1]": "Acme"}); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	if _, err = store.Recover(ctx, scope, ""); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	if _, err = store.Fork(ctx, scope, destination); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET status='completed',finished_at=clock_timestamp() WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	nextClaim := Claim{TurnID: usage.ID("cmpl_"), APIKeyID: claim.APIKeyID, Token: usage.ID("claim_"), Fence: 1}
	if _, err = pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,created_at,updated_at) SELECT $1,chat_id,project_id,api_key_id,workspace_id,team_id,$2,1,clock_timestamp()+interval '1 hour','running',clock_timestamp(),clock_timestamp(),clock_timestamp() FROM execution_turn_journal WHERE turn_id=$3`, nextClaim.TurnID, nextClaim.Token, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Begin(ctx, scope, nextClaim, nil); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	var revision int64
	var envelope string
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_scopes WHERE chat_id=$1`, scope.ChatID).Scan(&revision, &envelope); err != nil || revision != originalRevision || envelope != originalEnvelope {
		t.Fatal(revision, envelope, err)
	}
	var turns int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM pii_dictionary_turns WHERE turn_id=$1`, nextClaim.TurnID).Scan(&turns); err != nil || turns != 0 {
		t.Fatal(turns, err)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_scopes SET expires_at=clock_timestamp()+interval '1 hour' WHERE chat_id=$1`, scope.ChatID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_turns SET expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Recover(ctx, scope, claim.TurnID); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	if _, err = store.Fork(ctx, scope, foreign); !errors.Is(err, ErrForkConflict) {
		t.Fatal(err)
	}
	forked, err := store.Fork(ctx, scope, destination)
	if err != nil || forked.Revision != 1 || len(forked.Dictionary) != 2 || len(forked.Delta) != 0 {
		t.Fatal(forked, err)
	}
	var destinationEnvelope string
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_scopes WHERE chat_id=$1`, destination.ChatID).Scan(&revision, &destinationEnvelope); err != nil || revision != 1 {
		t.Fatal(revision, err)
	}
	var dictionary map[string]string
	if err = store.keys.decrypt(recordScope, destination, "", 1, destinationEnvelope, &dictionary); err != nil || dictionary["[EMAIL_2]"] != "Bob" {
		t.Fatal(dictionary, err)
	}
	if err = store.keys.decrypt(recordScope, scope, "", 1, destinationEnvelope, &dictionary); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	destRecovered, err := store.Recover(ctx, destination, "")
	if err != nil || len(destRecovered.Dictionary) != 2 {
		t.Fatal(destRecovered, err)
	}
	if _, err = store.Fork(ctx, scope, destination); !errors.Is(err, ErrForkConflict) {
		t.Fatal(err)
	}
	if _, err = store.Fork(ctx, scope, scope); !errors.Is(err, ErrForkConflict) {
		t.Fatal(err)
	}
	var sourceTurns, destinationTurns int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pii_dictionary_turns WHERE chat_id=$1),(SELECT count(*) FROM pii_dictionary_turns WHERE chat_id=$2)`, scope.ChatID, destination.ChatID).Scan(&sourceTurns, &destinationTurns); err != nil || sourceTurns != 1 || destinationTurns != 0 {
		t.Fatal(sourceTurns, destinationTurns, err)
	}
	if saved.Revision != 2 {
		t.Fatal(saved)
	}
}

func TestPostgresTamperWrongKeyAndWrongScope(t *testing.T) {
	pool, scope, claim, destination, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	if _, err := store.Begin(ctx, scope, claim, map[string]string{"[EMAIL_1]": "Alice"}); err != nil {
		t.Fatal(err)
	}
	wrongKey, err := NewPostgresStore(pool, testKeyring(t, "test-key", 8), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = wrongKey.Recover(ctx, scope, ""); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	var sealed string
	var revision int64
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_scopes WHERE chat_id=$1`, scope.ChatID).Scan(&revision, &sealed); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO pii_dictionary_scopes(chat_id,project_id,workspace_id,revision,envelope,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,clock_timestamp()+interval '1 hour',clock_timestamp(),clock_timestamp())`, destination.ChatID, destination.ProjectID, destination.WorkspaceID, revision, sealed); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Recover(ctx, destination, ""); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	var wrapped envelope
	if err = json.Unmarshal([]byte(sealed), &wrapped); err != nil {
		t.Fatal(err)
	}
	wrapped.Ciphertext = mutateBase64(wrapped.Ciphertext)
	tampered, err := json.Marshal(wrapped)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_scopes SET envelope=$2 WHERE chat_id=$1`, scope.ChatID, string(tampered)); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Recover(ctx, scope, ""); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
}

func TestPostgresServicePersistFailureHasZeroExposure(t *testing.T) {
	pool, scope, claim, _, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	analyzer := AnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		return "[EMAIL_1]", map[string]string{"[EMAIL_1]": "Bob"}, nil
	})
	service, err := NewService(analyzer, store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(ctx, scope, claim, nil)
	if err != nil {
		t.Fatal(err)
	}
	observed := 0
	turn.SetObserver(func(map[string]string, int64) error { observed++; return nil })
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET status='completed',finished_at=clock_timestamp() WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	anonymized, err := turn.Text(ctx, "Bob")
	if anonymized != "" || !errors.Is(err, ErrClaim) || observed != 0 || len(turn.Delta()) != 0 || turn.Revision() != 1 {
		t.Fatal(anonymized, err, observed, turn.Snapshot())
	}
	var revision int64
	var sealed string
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_scopes WHERE chat_id=$1`, scope.ChatID).Scan(&revision, &sealed); err != nil || revision != 1 {
		t.Fatal(revision, err)
	}
	var turnRevision int64
	var turnSealed string
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_turns WHERE turn_id=$1`, claim.TurnID).Scan(&turnRevision, &turnSealed); err != nil || turnRevision != 1 || turnSealed == "" {
		t.Fatal(turnRevision, err)
	}
}
