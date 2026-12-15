package pii

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestPostgresNewStoreRecoversCumulativeDeltaAndRejectsForeignStates(t *testing.T) {
	pool, scope, claim, destination, foreign := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	begin, err := store.Begin(ctx, scope, claim, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Save(ctx, scope, claim, begin, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob"}, map[string]string{"[EMAIL_2]": "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Save(ctx, scope, claim, first, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[CITY_1]": "Rome"}, map[string]string{"[CITY_1]": "Rome"})
	if err != nil {
		t.Fatal(err)
	}
	destinationClaim := Claim{TurnID: usage.ID("cmpl_"), APIKeyID: claim.APIKeyID, Token: usage.ID("claim_"), Fence: 1}
	var destinationTeam string
	if err = pool.QueryRow(ctx, `SELECT team_id FROM chats WHERE id=$1`, destination.ChatID).Scan(&destinationTeam); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,1,clock_timestamp()+interval '1 hour','running',clock_timestamp(),clock_timestamp(),clock_timestamp())`, destinationClaim.TurnID, destination.ChatID, destination.ProjectID, destinationClaim.APIKeyID, destination.WorkspaceID, destinationTeam, destinationClaim.Token); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Begin(ctx, destination, destinationClaim, nil); err != nil {
		t.Fatal(err)
	}

	recoveredStore, err := NewPostgresStore(pool, testKeyring(t, "test-key", 7), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	full, err := recoveredStore.Recover(ctx, scope, "")
	if err != nil || full.Revision != saved.Revision || len(full.Dictionary) != 3 || len(full.Delta) != 0 {
		t.Fatalf("full recovery = %+v error=%v", full, err)
	}
	turnSnapshot, err := recoveredStore.Recover(ctx, scope, claim.TurnID)
	if err != nil || turnSnapshot.Revision != saved.Revision || turnSnapshot.TurnRevision != saved.TurnRevision || len(turnSnapshot.Dictionary) != 3 || !sameStringMap(turnSnapshot.Seed, map[string]string{"[EMAIL_1]": "Alice"}) || !sameStringMap(turnSnapshot.Delta, map[string]string{"[EMAIL_2]": "Bob", "[CITY_1]": "Rome"}) {
		t.Fatalf("turn recovery = %+v error=%v", turnSnapshot, err)
	}
	wrongScope := foreign
	wrongScope.ProjectID = scope.ProjectID
	wrongScope.WorkspaceID = scope.WorkspaceID
	if _, err = recoveredStore.Recover(ctx, wrongScope, ""); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("wrong scope recovery = %v, want %v", err, ErrInvalidScope)
	}
	if _, err = recoveredStore.Recover(ctx, wrongScope, claim.TurnID); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("wrong scope turn recovery = %v, want %v", err, ErrInvalidScope)
	}
	if _, err = recoveredStore.Recover(ctx, foreign, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign empty scope recovery = %v, want %v", err, ErrNotFound)
	}
	if _, err = recoveredStore.Recover(ctx, scope, destinationClaim.TurnID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign turn recovery = %v, want %v", err, ErrNotFound)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_turns SET expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err = recoveredStore.Recover(ctx, scope, claim.TurnID); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired turn recovery = %v, want %v", err, ErrExpired)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_turns SET expires_at=clock_timestamp()+interval '1 hour' WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE pii_dictionary_scopes SET expires_at=clock_timestamp()-interval '1 second' WHERE chat_id=$1`, scope.ChatID); err != nil {
		t.Fatal(err)
	}
	if _, err = recoveredStore.Recover(ctx, scope, ""); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired scope recovery = %v, want %v", err, ErrExpired)
	}
	if _, err = recoveredStore.Recover(ctx, scope, claim.TurnID); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired turn under expired scope = %v, want %v", err, ErrExpired)
	}
}

func sameStringMap(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func TestPostgresConcurrentDeltaFenceAndLostClaimAreSafe(t *testing.T) {
	pool, scope, claim, _, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	begin, err := store.Begin(ctx, scope, claim, nil)
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		snapshot Snapshot
		err      error
	}
	start := make(chan struct{})
	results := make(chan outcome, 2)
	var wait sync.WaitGroup
	for _, delta := range []map[string]string{{"[EMAIL_1]": "Alice"}, {"[CITY_1]": "Rome"}} {
		delta := delta
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			snapshot, saveErr := store.Save(ctx, scope, claim, begin, delta, delta)
			results <- outcome{snapshot: snapshot, err: saveErr}
		}()
	}
	close(start)
	wait.Wait()
	close(results)
	successes := 0
	revisions := 0
	var winner Snapshot
	for result := range results {
		if result.err == nil {
			successes++
			winner = result.snapshot
			continue
		}
		if !errors.Is(result.err, ErrRevision) {
			t.Fatalf("concurrent save error = %v, want %v", result.err, ErrRevision)
		}
		revisions++
	}
	if successes != 1 || revisions != 1 || len(winner.Dictionary) != 1 || winner.Revision != 2 {
		t.Fatalf("concurrent saves: successes=%d revisions=%d winner=%+v", successes, revisions, winner)
	}
	recovered, err := store.Recover(ctx, scope, claim.TurnID)
	if err != nil || recovered.Revision != 2 || len(recovered.Dictionary) != 1 || !sameStringMap(recovered.Dictionary, winner.Dictionary) {
		t.Fatalf("recovered after concurrent saves = %+v error=%v", recovered, err)
	}

	duplicateDictionary := map[string]string{"[EMAIL_2]": "Bob"}
	for key, value := range winner.Dictionary {
		duplicateDictionary[key] = value
	}
	start = make(chan struct{})
	results = make(chan outcome, 2)
	for index := 0; index < 2; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			snapshot, saveErr := store.Save(ctx, scope, claim, winner, duplicateDictionary, map[string]string{"[EMAIL_2]": "Bob"})
			results <- outcome{snapshot: snapshot, err: saveErr}
		}()
	}
	close(start)
	wait.Wait()
	close(results)
	successes = 0
	revisions = 0
	for result := range results {
		if result.err == nil {
			successes++
			winner = result.snapshot
			continue
		}
		if !errors.Is(result.err, ErrRevision) {
			t.Fatalf("duplicate save error = %v, want %v", result.err, ErrRevision)
		}
		revisions++
	}
	if successes != 1 || revisions != 1 || winner.Revision != 3 || len(winner.Dictionary) != 2 || len(winner.Delta) != 2 {
		t.Fatalf("duplicate saves: successes=%d revisions=%d winner=%+v", successes, revisions, winner)
	}

	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET fence=fence+1 WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Save(ctx, scope, claim, winner, winner.Dictionary, map[string]string{"[ORG_1]": "Acme"}); !errors.Is(err, ErrClaim) {
		t.Fatalf("stale fence save = %v, want %v", err, ErrClaim)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET status='completed',finished_at=clock_timestamp() WHERE turn_id=$1`, claim.TurnID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Save(ctx, scope, claim, winner, winner.Dictionary, map[string]string{"[ORG_1]": "Acme"}); !errors.Is(err, ErrClaim) {
		t.Fatalf("lost claim save = %v, want %v", err, ErrClaim)
	}
	if _, err = store.Begin(ctx, scope, claim, nil); !errors.Is(err, ErrClaim) {
		t.Fatalf("lost claim begin = %v, want %v", err, ErrClaim)
	}
	recovered, err = store.Recover(ctx, scope, claim.TurnID)
	if err != nil || recovered.Revision != 3 || len(recovered.Dictionary) != 2 {
		t.Fatalf("recovered after lost claim = %+v error=%v", recovered, err)
	}
	var scopeRevision int64
	var envelope string
	if err = pool.QueryRow(ctx, `SELECT revision,envelope FROM pii_dictionary_scopes WHERE chat_id=$1`, scope.ChatID).Scan(&scopeRevision, &envelope); err != nil || scopeRevision != 3 {
		t.Fatalf("scope revision after rejected saves = %d error=%v", scopeRevision, err)
	}
}
