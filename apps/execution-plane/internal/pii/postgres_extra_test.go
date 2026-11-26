package pii

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
)

func TestNewPostgresStoreValidation(t *testing.T) {
	t.Parallel()
	if _, err := NewPostgresStore(nil, testKeyring(t, "key", 1), time.Hour); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal(err)
	}
	if _, err := NewPostgresStore((*pgxPoolStub)(nil), nil, time.Hour); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal(err)
	}
	store, err := NewPostgresStore((*pgxPoolStub)(nil), testKeyring(t, "key", 1), 0)
	if err != nil || store.retention != DefaultRetention {
		t.Fatal(store, err)
	}
	if _, err = NewPostgresStore((*pgxPoolStub)(nil), testKeyring(t, "key", 1), -time.Second); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal(err)
	}
}

type pgxPoolStub struct{}

func (*pgxPoolStub) Begin(context.Context) (pgx.Tx, error) {
	return nil, nil
}

func TestPostgresNewTurnOverlayAndSaveValidation(t *testing.T) {
	pool, scope, claim, destination, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	begin, err := store.Begin(ctx, scope, claim, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Save(ctx, scope, claim, begin, map[string]string{"[EMAIL_1]": "Alice"}, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Save(ctx, scope, claim, first, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob"}, map[string]string{"[EMAIL_2]": "Bob"}); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET status='completed',finished_at=clock_timestamp() WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	secondClaim := Claim{TurnID: usage.ID("cmpl_"), APIKeyID: claim.APIKeyID, Token: usage.ID("claim_"), Fence: 1}
	if _, err = pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,created_at,updated_at) SELECT $1,chat_id,project_id,api_key_id,workspace_id,team_id,$2,1,clock_timestamp()+interval '1 hour','running',clock_timestamp(),clock_timestamp(),clock_timestamp() FROM execution_turn_journal WHERE turn_id=$3`, secondClaim.TurnID, secondClaim.Token, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	second, err := store.Begin(ctx, scope, secondClaim, map[string]string{"[CITY_1]": "Rome"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Revision != 4 || second.TurnRevision != 1 || len(second.Dictionary) != 3 || second.Seed["[CITY_1]"] != "Rome" || len(second.Delta) != 0 {
		t.Fatal(second)
	}
	if _, err = store.Save(ctx, scope, secondClaim, second, map[string]string{"[EMAIL_1]": "Alice"}, map[string]string{"[ORG_1]": "Acme"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	if _, err = store.Save(ctx, scope, secondClaim, second, second.Dictionary, map[string]string{"[EMAIL_1]": "Alice"}); !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET status='completed',finished_at=clock_timestamp() WHERE turn_id=$1`, secondClaim.TurnID); err != nil {
		t.Fatal(err)
	}
	thirdClaim := Claim{TurnID: usage.ID("cmpl_"), APIKeyID: claim.APIKeyID, Token: usage.ID("claim_"), Fence: 1}
	if _, err = pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,created_at,updated_at) SELECT $1,chat_id,project_id,api_key_id,workspace_id,team_id,$2,1,clock_timestamp()+interval '1 hour','running',clock_timestamp(),clock_timestamp(),clock_timestamp() FROM execution_turn_journal WHERE turn_id=$3`, thirdClaim.TurnID, thirdClaim.Token, secondClaim.TurnID); err != nil {
		t.Fatal(err)
	}
	third, err := store.Begin(ctx, scope, thirdClaim, nil)
	if err != nil {
		t.Fatal(err)
	}
	if third.Revision != 4 || third.TurnRevision != 1 || len(third.Seed) != 3 {
		t.Fatal(third)
	}
	thirdSaved, err := store.Save(ctx, scope, thirdClaim, third, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[CITY_1]": "Rome", "[EMAIL_3]": "Carol"}, map[string]string{"[EMAIL_3]": "Carol"})
	if err != nil {
		t.Fatal(err)
	}
	missing := scope
	missing.ChatID = usage.ID("cht_")
	if _, err = store.Recover(ctx, missing, ""); !errors.Is(err, ErrInvalidScope) {
		t.Fatal(err)
	}
	if _, err = store.Recover(ctx, scope, usage.ID("cmpl_")); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = store.Fork(ctx, destination, scope); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = store.Save(ctx, missing, thirdClaim, third, third.Dictionary, map[string]string{}); !errors.Is(err, ErrInvalidScope) {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET status='completed',finished_at=clock_timestamp() WHERE turn_id=$1`, thirdClaim.TurnID); err != nil {
		t.Fatal(err)
	}
	fourthClaim := Claim{TurnID: usage.ID("cmpl_"), APIKeyID: claim.APIKeyID, Token: usage.ID("claim_"), Fence: 1}
	if _, err = pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,created_at,updated_at) SELECT $1,chat_id,project_id,api_key_id,workspace_id,team_id,$2,1,clock_timestamp()+interval '1 hour','running',clock_timestamp(),clock_timestamp(),clock_timestamp() FROM execution_turn_journal WHERE turn_id=$3`, fourthClaim.TurnID, fourthClaim.Token, thirdClaim.TurnID); err != nil {
		t.Fatal(err)
	}
	fourthExpected := thirdSaved
	fourthExpected.TurnID = fourthClaim.TurnID
	if _, err = store.Save(ctx, scope, fourthClaim, fourthExpected, thirdSaved.Dictionary, map[string]string{}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestPostgresCorruptTurnAndRecoverBranches(t *testing.T) {
	pool, scope, claim, _, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	begin, err := store.Begin(ctx, scope, claim, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Save(ctx, scope, claim, begin, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob"}, map[string]string{"[EMAIL_2]": "Bob"}); err != nil {
		t.Fatal(err)
	}
	sealed, err := store.keys.encrypt(recordTurn, scope, claim.TurnID, 2, turnState{Seed: map[string]string{"bad": "Alice"}, Delta: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_turns SET envelope=$2 WHERE turn_id=$1`, claim.TurnID, sealed); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Recover(ctx, scope, claim.TurnID); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	valid, err := store.keys.encrypt(recordTurn, scope, claim.TurnID, 2, turnState{Seed: map[string]string{"[EMAIL_1]": "Alice"}, Delta: map[string]string{"[EMAIL_2]": "Bob"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_turns SET envelope=$2 WHERE turn_id=$1`, claim.TurnID, valid); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresForkRejectsOrphanTurnHistory(t *testing.T) {
	pool, scope, claim, destination, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	source, err := store.Begin(ctx, scope, claim, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	orphanClaim := Claim{TurnID: usage.ID("cmpl_"), APIKeyID: claim.APIKeyID, Token: usage.ID("claim_"), Fence: 1}
	if _, err = pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,finished_at,created_at,updated_at) SELECT $1,id,project_id,$4,workspace_id,team_id,$2,1,clock_timestamp()+interval '1 hour','completed',clock_timestamp(),clock_timestamp(),clock_timestamp(),clock_timestamp() FROM chats WHERE id=$3`, orphanClaim.TurnID, orphanClaim.Token, destination.ChatID, orphanClaim.APIKeyID); err != nil {
		t.Fatal(err)
	}
	sealed, err := store.keys.encrypt(recordTurn, destination, orphanClaim.TurnID, 1, turnState{Seed: map[string]string{"[EMAIL_1]": "Alice"}, Delta: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO pii_dictionary_turns(turn_id,chat_id,project_id,workspace_id,api_key_id,claim_token,claim_fence,revision,envelope,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,1,1,$7,clock_timestamp()+interval '1 hour',clock_timestamp(),clock_timestamp())`, orphanClaim.TurnID, destination.ChatID, destination.ProjectID, destination.WorkspaceID, orphanClaim.APIKeyID, orphanClaim.Token, sealed); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Fork(ctx, scope, destination); !errors.Is(err, ErrForkConflict) || !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	var destinationScopes, destinationTurns int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pii_dictionary_scopes WHERE chat_id=$1),(SELECT count(*) FROM pii_dictionary_turns WHERE chat_id=$1)`, destination.ChatID).Scan(&destinationScopes, &destinationTurns); err != nil || destinationScopes != 0 || destinationTurns != 1 {
		t.Fatal(destinationScopes, destinationTurns, err)
	}
	var sourceRevision int64
	var sourceEnvelope string
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_scopes WHERE chat_id=$1`, scope.ChatID).Scan(&sourceRevision, &sourceEnvelope); err != nil || sourceRevision != source.Revision || sourceEnvelope == "" {
		t.Fatal(sourceRevision, err)
	}
	var orphanTurns int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM pii_dictionary_turns WHERE turn_id=$1 AND chat_id=$2 AND project_id=$3 AND workspace_id=$4`, orphanClaim.TurnID, destination.ChatID, destination.ProjectID, destination.WorkspaceID).Scan(&orphanTurns); err != nil || orphanTurns != 1 {
		t.Fatal(orphanTurns, err)
	}
}

func TestPostgresBeginRefusesOrphanTurnHistory(t *testing.T) {
	pool, _, claim, destination, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	oldClaim := Claim{TurnID: usage.ID("cmpl_"), APIKeyID: claim.APIKeyID, Token: usage.ID("claim_"), Fence: 1}
	if _, err := pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,finished_at,created_at,updated_at) SELECT $1,id,project_id,$4,workspace_id,team_id,$2,1,clock_timestamp()+interval '1 hour','completed',clock_timestamp(),clock_timestamp(),clock_timestamp(),clock_timestamp() FROM chats WHERE id=$3`, oldClaim.TurnID, oldClaim.Token, destination.ChatID, oldClaim.APIKeyID); err != nil {
		t.Fatal(err)
	}
	sealed, err := store.keys.encrypt(recordTurn, destination, oldClaim.TurnID, 1, turnState{Seed: map[string]string{"[EMAIL_1]": "Alice"}, Delta: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO pii_dictionary_turns(turn_id,chat_id,project_id,workspace_id,api_key_id,claim_token,claim_fence,revision,envelope,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,1,1,$7,clock_timestamp()+interval '1 hour',clock_timestamp(),clock_timestamp())`, oldClaim.TurnID, destination.ChatID, destination.ProjectID, destination.WorkspaceID, oldClaim.APIKeyID, oldClaim.Token, sealed); err != nil {
		t.Fatal(err)
	}
	nextClaim := Claim{TurnID: usage.ID("cmpl_"), APIKeyID: claim.APIKeyID, Token: usage.ID("claim_"), Fence: 1}
	if _, err = pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,created_at,updated_at) SELECT $1,id,project_id,$4,workspace_id,team_id,$2,1,clock_timestamp()+interval '1 hour','running',clock_timestamp(),clock_timestamp(),clock_timestamp() FROM chats WHERE id=$3`, nextClaim.TurnID, nextClaim.Token, destination.ChatID, nextClaim.APIKeyID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Begin(ctx, destination, nextClaim, nil); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	var scopes, turns int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pii_dictionary_scopes WHERE chat_id=$1),(SELECT count(*) FROM pii_dictionary_turns WHERE turn_id=$2)`, destination.ChatID, nextClaim.TurnID).Scan(&scopes, &turns); err != nil || scopes != 0 || turns != 0 {
		t.Fatal(scopes, turns, err)
	}
}
