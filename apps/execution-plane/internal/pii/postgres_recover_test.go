package pii

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresRecoverRejectsReassignedChat(t *testing.T) {
	pool, scope, claim, _, _ := piiFixture(t)
	ctx := context.Background()
	store := newTestStore(t, pool)
	if _, err := store.Begin(ctx, scope, claim, map[string]string{"[EMAIL_1]": "Alice"}); err != nil {
		t.Fatal(err)
	}
	reassignedProject, _, reassignedWorkspace, _, reassignedTeam := createPIIOwner(t, pool)
	_, err := pool.Exec(ctx, `UPDATE chats SET project_id=$2,workspace_id=$3,team_id=$4 WHERE id=$1`, scope.ChatID, reassignedProject, reassignedWorkspace, reassignedTeam)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" || pgErr.ConstraintName != "execution_turn_journal_chat_workspace_project_foreign" {
		t.Fatalf("reassign chat error = %v, want SQLSTATE 23503 on execution_turn_journal_chat_workspace_project_foreign", err)
	}
	var chatProject, chatWorkspace string
	if err = pool.QueryRow(ctx, `SELECT project_id,workspace_id FROM chats WHERE id=$1`, scope.ChatID).Scan(&chatProject, &chatWorkspace); err != nil {
		t.Fatal(err)
	}
	if chatProject != scope.ProjectID || chatWorkspace != scope.WorkspaceID {
		t.Fatalf("reassigned chat owner = %s/%s, want original %s/%s", chatProject, chatWorkspace, scope.ProjectID, scope.WorkspaceID)
	}
	reassigned := Scope{ProjectID: reassignedProject, WorkspaceID: reassignedWorkspace, ChatID: scope.ChatID}
	if _, err := store.Recover(ctx, reassigned, ""); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("recover wrong project scope = %v, want %v", err, ErrInvalidScope)
	}
	if _, err := store.Recover(ctx, reassigned, claim.TurnID); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("recover wrong project turn = %v, want %v", err, ErrInvalidScope)
	}
	recovered, err := store.Recover(ctx, scope, "")
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Revision != 1 || recovered.Dictionary["[EMAIL_1]"] != "Alice" {
		t.Fatalf("same-project recover = %+v, want revision 1 dictionary with Alice", recovered)
	}
	turnRecovered, err := store.Recover(ctx, scope, claim.TurnID)
	if err != nil {
		t.Fatal(err)
	}
	if turnRecovered.TurnID != claim.TurnID || turnRecovered.Seed["[EMAIL_1]"] != "Alice" || len(turnRecovered.Delta) != 0 {
		t.Fatalf("same-project turn recover = %+v, want seed with Alice and empty delta", turnRecovered)
	}
}

func TestPostgresRecoverSerializesWithConcurrentSave(t *testing.T) {
	pool, scope, claim, _, _ := piiFixture(t)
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

	gate := newRecoverScopeGate()
	recoverStore, err := NewPostgresStore(&recoverScopeDB{pool: pool, gate: gate}, store.keys, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	savePID := make(chan uint32, 1)
	saveStore, err := NewPostgresStore(&savePIDDB{pool: pool, pid: savePID}, store.keys, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	type outcome struct {
		snapshot Snapshot
		err      error
	}
	recoverResult := make(chan outcome, 1)
	saveResult := make(chan outcome, 1)
	var wg sync.WaitGroup
	defer func() {
		gate.open()
		wg.Wait()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		snapshot, recoverErr := recoverStore.Recover(ctx, scope, claim.TurnID)
		recoverResult <- outcome{snapshot: snapshot, err: recoverErr}
	}()
	gate.awaitReached(t)

	wg.Add(1)
	go func() {
		defer wg.Done()
		snapshot, saveErr := saveStore.Save(ctx, scope, claim, saved, map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[CITY_1]": "Rome"}, map[string]string{"[CITY_1]": "Rome"})
		saveResult <- outcome{snapshot: snapshot, err: saveErr}
	}()

	var pid uint32
	select {
	case pid = <-savePID:
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent save did not start a transaction")
	}

	var saveOutcome outcome
	committedBeforeRelease := false
	waitingForLock := false
	deadline := time.Now().Add(10 * time.Second)
	for !committedBeforeRelease && !waitingForLock {
		select {
		case saveOutcome = <-saveResult:
			committedBeforeRelease = true
		default:
		}
		if committedBeforeRelease {
			break
		}
		if err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks WHERE pid=$1 AND NOT granted)`, pid).Scan(&waitingForLock); err != nil {
			t.Fatal(err)
		}
		if waitingForLock {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("concurrent save neither committed nor waited for the chat lock")
		}
		time.Sleep(5 * time.Millisecond)
	}

	gate.open()
	recovered := <-recoverResult
	if !committedBeforeRelease {
		saveOutcome = <-saveResult
	}

	if committedBeforeRelease {
		t.Errorf("save committed while recover was paused between scope and turn reads")
	}
	if recovered.err != nil {
		t.Fatalf("recover during concurrent save = %v", recovered.err)
	}
	if !sameSnapshot(recovered.snapshot, saved) {
		t.Fatalf("recover snapshot = %+v, want committed snapshot %+v", recovered.snapshot, saved)
	}
	if saveOutcome.err != nil {
		t.Fatalf("concurrent save = %v", saveOutcome.err)
	}
	expected := Snapshot{
		TurnID:       claim.TurnID,
		Dictionary:   map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[CITY_1]": "Rome"},
		Delta:        map[string]string{"[EMAIL_2]": "Bob", "[CITY_1]": "Rome"},
		Seed:         map[string]string{"[EMAIL_1]": "Alice"},
		Revision:     3,
		TurnRevision: 3,
	}
	if !sameSnapshot(saveOutcome.snapshot, expected) {
		t.Fatalf("save snapshot = %+v, want %+v", saveOutcome.snapshot, expected)
	}
	final, err := store.Recover(ctx, scope, claim.TurnID)
	if err != nil {
		t.Fatal(err)
	}
	if !sameSnapshot(final, expected) {
		t.Fatalf("final recover snapshot = %+v, want %+v", final, expected)
	}
}

func sameSnapshot(left, right Snapshot) bool {
	return left.TurnID == right.TurnID &&
		left.Revision == right.Revision &&
		left.TurnRevision == right.TurnRevision &&
		maps.Equal(left.Dictionary, right.Dictionary) &&
		maps.Equal(left.Delta, right.Delta) &&
		maps.Equal(left.Seed, right.Seed)
}

type recoverScopeGate struct {
	reached     chan struct{}
	release     chan struct{}
	reachOnce   sync.Once
	releaseOnce sync.Once
}

func newRecoverScopeGate() *recoverScopeGate {
	return &recoverScopeGate{reached: make(chan struct{}), release: make(chan struct{})}
}

func (g *recoverScopeGate) awaitReached(t *testing.T) {
	t.Helper()
	select {
	case <-g.reached:
	case <-time.After(5 * time.Second):
		t.Fatal("recover did not read the scope")
	}
}

func (g *recoverScopeGate) reach() {
	g.reachOnce.Do(func() { close(g.reached) })
}

func (g *recoverScopeGate) open() {
	g.releaseOnce.Do(func() { close(g.release) })
}

type recoverScopeDB struct {
	pool *pgxpool.Pool
	gate *recoverScopeGate
}

func (d *recoverScopeDB) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &recoverScopeTx{Tx: tx, gate: d.gate}, nil
}

type recoverScopeTx struct {
	pgx.Tx
	gate *recoverScopeGate
}

func (t *recoverScopeTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	row := t.Tx.QueryRow(ctx, sql, args...)
	if strings.Contains(sql, "FROM pii_dictionary_scopes") {
		return &recoverScopeRow{Row: row, gate: t.gate}
	}
	return row
}

type recoverScopeRow struct {
	pgx.Row
	gate *recoverScopeGate
}

func (r *recoverScopeRow) Scan(dest ...any) error {
	if err := r.Row.Scan(dest...); err != nil {
		return err
	}
	r.gate.reach()
	<-r.gate.release
	return nil
}

type savePIDDB struct {
	pool *pgxpool.Pool
	pid  chan uint32
}

func (d *savePIDDB) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	select {
	case d.pid <- tx.Conn().PgConn().PID():
	default:
	}
	return tx, nil
}
