package pii

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type metadataTestDB struct {
	tx *metadataTestTx
}

func (d *metadataTestDB) Begin(context.Context) (pgx.Tx, error) {
	if d.tx == nil {
		d.tx = &metadataTestTx{}
	}
	return d.tx, nil
}

type metadataTestTx struct {
	pgx.Tx
	scopeRevision      int64
	scopeEnvelope      string
	scopePinRequired   bool
	turnRevision       int64
	turnEnvelope       string
	turnHistory        bool
	turnHistoryErr     error
	privacyMetadataErr error
	claim              Claim
	journalRevs        []int64
}

func (tx *metadataTestTx) QueryRow(_ context.Context, query string, _ ...any) pgx.Row {
	switch {
	case strings.HasPrefix(query, "SELECT c.id FROM chats"):
		return metadataTestRow{values: []any{"cht_1"}}
	case strings.HasPrefix(query, "SELECT api_key_id,claim_token,fence,status,lease_expires_at"):
		return metadataTestRow{values: []any{tx.claim.APIKeyID, tx.claim.Token, tx.claim.Fence, "running", true}}
	case strings.HasPrefix(query, "SELECT revision,pin_required,envelope,expires_at>"):
		if tx.scopeRevision == 0 {
			return metadataTestRow{err: pgx.ErrNoRows}
		}
		return metadataTestRow{values: []any{tx.scopeRevision, tx.scopePinRequired, tx.scopeEnvelope, true}}
	case strings.HasPrefix(query, "SELECT api_key_id,claim_token,claim_fence,revision,envelope,expires_at>"):
		if tx.turnRevision == 0 {
			return metadataTestRow{err: pgx.ErrNoRows}
		}
		return metadataTestRow{values: []any{tx.claim.APIKeyID, tx.claim.Token, tx.claim.Fence, tx.turnRevision, tx.turnEnvelope, true}}
	case strings.Contains(query, "SELECT EXISTS(SELECT 1 FROM pii_dictionary_turns"):
		if tx.turnHistoryErr != nil {
			return metadataTestRow{err: tx.turnHistoryErr}
		}
		return metadataTestRow{values: []any{tx.turnHistory}}
	default:
		return metadataTestRow{err: errors.New("unexpected metadata test query")}
	}
}

func (tx *metadataTestTx) Exec(_ context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	switch {
	case strings.HasPrefix(query, "INSERT INTO pii_dictionary_scopes"):
		tx.scopeRevision = 1
		if len(args) == 6 {
			tx.scopePinRequired = args[3].(bool)
			tx.scopeEnvelope = args[4].(string)
		} else {
			tx.scopeEnvelope = args[3].(string)
		}
	case strings.HasPrefix(query, "INSERT INTO pii_dictionary_turns"):
		tx.turnRevision = 1
		tx.turnEnvelope = args[7].(string)
	case strings.HasPrefix(query, "UPDATE pii_dictionary_scopes SET revision="):
		tx.scopeRevision = args[1].(int64)
		tx.scopePinRequired = args[2].(bool)
		tx.scopeEnvelope = args[3].(string)
	case strings.HasPrefix(query, "UPDATE pii_dictionary_turns SET revision="):
		tx.turnRevision = args[1].(int64)
		tx.turnEnvelope = args[2].(string)
	case strings.HasPrefix(query, "UPDATE execution_turn_journal SET completion_payload="):
		if tx.privacyMetadataErr != nil {
			return pgconn.CommandTag{}, tx.privacyMetadataErr
		}
		tx.journalRevs = append(tx.journalRevs, args[4].(int64))
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (*metadataTestTx) Commit(context.Context) error   { return nil }
func (*metadataTestTx) Rollback(context.Context) error { return nil }

type metadataTestRow struct {
	values []any
	err    error
}

func (r metadataTestRow) Scan(destinations ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(destinations) != len(r.values) {
		return errors.New("metadata test scan length mismatch")
	}
	for index, value := range r.values {
		switch destination := destinations[index].(type) {
		case *string:
			*destination = value.(string)
		case *int64:
			*destination = value.(int64)
		case *bool:
			*destination = value.(bool)
		default:
			return errors.New("metadata test scan type mismatch")
		}
	}
	return nil
}

func TestPostgresStoreForkRejectsOrphanTurnHistory(t *testing.T) {
	for _, test := range []struct {
		name      string
		history   bool
		wantError error
	}{
		{name: "empty source", wantError: ErrNotFound},
		{name: "orphan turns", history: true, wantError: ErrCorrupt},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := &metadataTestDB{tx: &metadataTestTx{turnHistory: test.history}}
			store, err := NewPostgresStore(db, testKeyring(t, "active", 1), time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			source := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
			destination := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_2"}
			if _, err = store.Fork(context.Background(), source, destination); !errors.Is(err, test.wantError) {
				t.Fatalf("fork error=%v want=%v", err, test.wantError)
			}
		})
	}
}

func TestPostgresStorePrivacyMetadataFailuresAbortWrites(t *testing.T) {
	scope := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	claim := Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}
	t.Run("begin metadata failure", func(t *testing.T) {
		db := &metadataTestDB{tx: &metadataTestTx{claim: claim, privacyMetadataErr: errors.New("metadata update failed")}}
		store, err := NewPostgresStore(db, testKeyring(t, "active", 1), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = store.Begin(context.Background(), scope, claim, nil); err == nil {
			t.Fatal("begin accepted failed privacy metadata update")
		}
	})
	t.Run("save metadata failure", func(t *testing.T) {
		db := &metadataTestDB{tx: &metadataTestTx{claim: claim}}
		store, err := NewPostgresStore(db, testKeyring(t, "active", 1), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		begin, err := store.Begin(context.Background(), scope, claim, nil)
		if err != nil {
			t.Fatal(err)
		}
		db.tx.privacyMetadataErr = errors.New("metadata update failed")
		if _, err = store.Save(context.Background(), scope, claim, begin, map[string]string{"[EMAIL_1]": "Alice"}, map[string]string{"[EMAIL_1]": "Alice"}); err == nil {
			t.Fatal("save accepted failed privacy metadata update")
		}
	})
	t.Run("orphan check failure", func(t *testing.T) {
		db := &metadataTestDB{tx: &metadataTestTx{turnHistoryErr: errors.New("history query failed")}}
		store, err := NewPostgresStore(db, testKeyring(t, "active", 1), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		source := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
		destination := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_2"}
		if _, err = store.Fork(context.Background(), source, destination); err == nil {
			t.Fatal("fork ignored orphan query failure")
		}
	})
}

func TestPostgresStoreWritesOnlyDictionaryRevisionToJournal(t *testing.T) {
	db := &metadataTestDB{tx: &metadataTestTx{claim: Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}}}
	store, err := NewPostgresStore(db, testKeyring(t, "active", 1), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	claim := Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}
	begin, err := store.Begin(context.Background(), scope, claim, map[string]string{"[EMAIL_1]": "Alice✓"})
	if err != nil {
		t.Fatal(err)
	}
	delta := map[string]string{"[EMAIL_2]": "Bob✓"}
	if _, err = store.Save(context.Background(), scope, claim, begin, map[string]string{"[EMAIL_1]": "Alice✓", "[EMAIL_2]": "Bob✓"}, delta); err != nil {
		t.Fatal(err)
	}
	replayed, err := store.Begin(context.Background(), scope, claim, map[string]string{"[EMAIL_1]": "Alice✓"})
	if err != nil || replayed.Revision != 2 || replayed.Delta["[EMAIL_2]"] != "Bob✓" {
		t.Fatalf("replayed snapshot=%+v error=%v", replayed, err)
	}
	if len(db.tx.journalRevs) != 3 || db.tx.journalRevs[0] != 1 || db.tx.journalRevs[1] != 2 || db.tx.journalRevs[2] != 2 {
		t.Fatalf("journal revisions=%v", db.tx.journalRevs)
	}
	if strings.Contains(db.tx.scopeEnvelope, "Alice✓") || strings.Contains(db.tx.scopeEnvelope, "Bob✓") || strings.Contains(db.tx.turnEnvelope, "Alice✓") || strings.Contains(db.tx.turnEnvelope, "Bob✓") {
		t.Fatal("dictionary plaintext was written to encrypted state")
	}
}

func TestPostgresStoreFencesClaimAPIKeyIDAndRecoversByProjectScope(t *testing.T) {
	scope := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	claim := Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}
	db := &metadataTestDB{tx: &metadataTestTx{claim: claim}}
	store, err := NewPostgresStore(db, testKeyring(t, "active", 1), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Begin(context.Background(), Scope{WorkspaceID: "wsp_1", ChatID: "cht_1"}, claim, nil); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("missing project id error=%v, want %v", err, ErrInvalidScope)
	}
	if _, err = store.Begin(context.Background(), scope, Claim{TurnID: "cmpl_1", Token: "claim_1", Fence: 1}, nil); !errors.Is(err, ErrInvalidClaim) {
		t.Fatalf("missing api key id error=%v, want %v", err, ErrInvalidClaim)
	}
	begin, err := store.Begin(context.Background(), scope, claim, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Save(context.Background(), scope, claim, begin, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob"}, map[string]string{"[EMAIL_2]": "Bob"}); err != nil {
		t.Fatal(err)
	}
	otherKeyClaim := Claim{TurnID: "cmpl_1", APIKeyID: "key_2", Token: "claim_1", Fence: 1}
	if _, err = store.Begin(context.Background(), scope, otherKeyClaim, nil); !errors.Is(err, ErrClaim) {
		t.Fatalf("mismatched key replay error=%v, want %v", err, ErrClaim)
	}
	if _, err = store.Save(context.Background(), scope, otherKeyClaim, begin, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_3]": "Carol"}, map[string]string{"[EMAIL_3]": "Carol"}); !errors.Is(err, ErrClaim) {
		t.Fatalf("mismatched key save error=%v, want %v", err, ErrClaim)
	}
	recovered, err := store.Recover(context.Background(), scope, "cmpl_1")
	if err != nil || recovered.Delta["[EMAIL_2]"] != "Bob" {
		t.Fatalf("recover=%+v error=%v", recovered, err)
	}
}
