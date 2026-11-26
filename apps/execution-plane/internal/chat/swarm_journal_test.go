package chat

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
)

type swarmPartitionDB struct {
	usage.DB
	offline atomic.Bool
}

func (d *swarmPartitionDB) Begin(ctx context.Context) (pgx.Tx, error) {
	if d.offline.Load() {
		return nil, errors.New("synthetic node-A partition")
	}
	return d.DB.Begin(ctx)
}
func TestDurableSwarmChatDoesNotEmitLocalOnlyTerminal(t *testing.T) {
	pool, a, _, provider, c := reviewChatJournal(t)
	ctx := context.Background()
	dbA := &swarmPartitionDB{DB: pool}
	a.DB = dbA
	options := testredis.Options(t)
	prefix := usage.ID("shared_")
	shared, err := usage.NewSpool(options, prefix)
	if err != nil {
		t.Fatal(err)
	}
	defer shared.Close()
	a.Spool = shared
	bSpool, err := usage.NewSpool(options, prefix)
	if err != nil {
		t.Fatal(err)
	}
	defer bSpool.Close()
	b := &completions.Journal{DB: pool, Spool: bSpool}
	if err = c.StartTurn(testAuthContext(), "synthetic partition"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider, 1)
	id := c.TurnID()
	dbA.offline.Store(true)
	close(provider.release)
	deadline := time.Now().Add(5 * time.Second)
	localKnown := false
	for time.Now().Before(deadline) {
		raw, e := a.Spool.Entry(ctx, "turn_"+id)
		if e != nil {
			t.Fatal(e)
		}
		var pending completions.Terminal
		if json.Unmarshal(raw, &pending) == nil && pending.EventType != "" {
			localKnown = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !localKnown {
		t.Fatal("node A did not persist shared terminal evidence")
	}
	time.Sleep(100 * time.Millisecond)
	for _, e := range c.Replay(0) {
		if e.Type == orchestrator.EventTurnCompleted || e.Type == orchestrator.EventTurnFailed || e.Type == orchestrator.EventTurnCancelled {
			t.Fatalf("premature terminal without DB authority: %s", e.Type)
		}
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err = b.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	canonical, err := b.TerminalSnapshot(ctx, id, testProjectID, testAPIKeyID, testWSPID, testChatID, testTeamID)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err = json.Unmarshal(canonical, &stored); err != nil {
		t.Fatal(err)
	}
	if stored["event_type"] != orchestrator.EventTurnCompleted {
		t.Fatal(stored)
	}
	dbA.offline.Store(false)
	sent := waitForNthTerminal(t, c, 1)
	if sent.ID != stored["event_id"] || sent.Type != stored["event_type"] {
		t.Fatalf("node A disagrees with node B: %#v %#v", sent, stored)
	}
	encoded, err := json.Marshal(sent.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var payload any
	if err = json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(payload, stored["data"]) {
		t.Fatal("recovered emitted body differs")
	}
	if provider.CallCount() != 1 {
		t.Fatalf("AI rerun: %d", provider.CallCount())
	}
	if err = a.Recover(ctx); err != nil && !errors.Is(err, completions.ErrTurnClaim) {
		t.Fatal(err)
	}
	again, err := b.TerminalSnapshot(ctx, id, testProjectID, testAPIKeyID, testWSPID, testChatID, testTeamID)
	if err != nil || string(again) != string(canonical) {
		t.Fatal("terminal changed after late node replay", err)
	}
}

type swarmLostCommitAckDB struct {
	usage.DB
	loseAck atomic.Bool
}
type swarmLostCommitAckTx struct {
	pgx.Tx
	owner *swarmLostCommitAckDB
}

func (d *swarmLostCommitAckDB) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &swarmLostCommitAckTx{Tx: tx, owner: d}, nil
}
func (t *swarmLostCommitAckTx) Commit(ctx context.Context) error {
	err := t.Tx.Commit(ctx)
	if err == nil && t.owner.loseAck.Swap(false) {
		return errors.New("synthetic terminal commit acknowledgment lost")
	}
	return err
}
func TestDurableSwarmLostCommitAcknowledgmentKeepsCommittedTerminal(t *testing.T) {
	pool, a, _, provider, c := reviewChatJournal(t)
	ctx := context.Background()
	db := &swarmLostCommitAckDB{DB: pool}
	a.DB = db
	spoolB, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	defer spoolB.Close()
	b := &completions.Journal{DB: pool, Spool: spoolB}
	if err = c.StartTurn(testAuthContext(), "commit acknowledgment lost"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider, 1)
	db.loseAck.Store(true)
	close(provider.release)
	sent := waitForNthTerminal(t, c, 1)
	if sent.Type != orchestrator.EventTurnCompleted {
		t.Fatalf("committed success lost: %s", sent.Type)
	}
	if err = b.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	raw, err := b.TerminalSnapshot(ctx, c.TurnID(), testProjectID, testAPIKeyID, testWSPID, testChatID, testTeamID)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err = json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored["event_id"] != sent.ID || stored["event_type"] != sent.Type {
		t.Fatal("commit acknowledgment created competing terminal")
	}
	if provider.CallCount() != 1 {
		t.Fatal("provider rerun", provider.CallCount())
	}
}
