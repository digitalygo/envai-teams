package completions

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestSharedRedisTerminalRecoveryRaceAndIdempotency(t *testing.T) {
	pool, a, r := journalFixture(t)
	ctx := context.Background()
	options := testredis.Options(t)
	prefix := usage.ID("shared_")
	var err error
	a.Spool, err = usage.NewSpool(options, prefix)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Spool.Close()
	peer, err := usage.NewSpool(options, prefix)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	b := &Journal{DB: pool, Spool: peer}
	claim, err := a.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	terminal := terminalFixture(r, claim)
	if err = a.Spool.Put(ctx, "turn_"+r.ID, terminal); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 8)
	for n := 0; n < 8; n++ {
		go func(n int) {
			if n%2 == 0 {
				done <- a.Recover(ctx)
			} else {
				done <- b.Recover(ctx)
			}
		}(n)
	}
	for n := 0; n < 8; n++ {
		if err = <-done; err != nil {
			t.Fatal(err)
		}
	}
	before, err := b.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil || string(before) != string(terminal.Payload) {
		var stored any
		_ = json.Unmarshal(before, &stored)
		var expected any
		_ = json.Unmarshal(terminal.Payload, &expected)
		if err != nil || !jsonEqual(stored, expected) {
			t.Fatal("known shared terminal lost", string(before), err)
		}
	}
	if err = b.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := a.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil || string(before) != string(after) {
		t.Fatal("canonical terminal changed", err)
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestRedisTerminalEvidenceLossPreservesCommittedPGAndInterruptsUnknown(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	terminal := terminalFixture(r, claim)
	if err = j.Finish(ctx, terminal); err != nil {
		t.Fatal(err)
	}
	before, err := j.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil {
		t.Fatal(err)
	}
	next := r
	next.ID = usage.ID("cmpl_")
	nextClaim, err := j.Accept(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.Spool.Put(ctx, "turn_"+next.ID, terminalFixture(next, nextClaim)); err != nil {
		t.Fatal(err)
	}
	raw, err := j.Spool.Entry(ctx, "turn_"+next.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.Spool.DeleteIf(ctx, "turn_"+next.ID, raw); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, next.ID); err != nil {
		t.Fatal(err)
	}
	if err = j.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	var unknown bool
	if err = pool.QueryRow(ctx, `SELECT status,(completion_payload->>'CostUnknown')::boolean FROM execution_turn_journal WHERE turn_id=$1`, next.ID).Scan(&status, &unknown); err != nil || status != "failed" || !unknown {
		t.Fatal(status, unknown, err)
	}
	if err = j.Finish(ctx, terminalFixture(next, nextClaim)); !errors.Is(err, ErrTurnClaim) {
		t.Fatal("late success replaced interrupted terminal", err)
	}
	after, err := j.TerminalSnapshot(ctx, r.ID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.TeamID)
	if err != nil || string(before) != string(after) {
		t.Fatal("Redis loss modified PG commit", err)
	}
}

func TestMalformedTerminalIdentityIsQuarantined(t *testing.T) {
	_, j, r := journalFixture(t)
	ctx := context.Background()
	claim, err := j.Accept(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]any{"turn_empty": map[string]any{}, "turn_mismatch": terminalFixture(r, claim)} {
		if err = j.Spool.Put(ctx, key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err = j.Recover(ctx); err == nil {
		t.Fatal("corruption signal missing")
	}
	if b, err := j.Spool.Backlog(ctx); err != nil || b.Quarantined != 2 || b.Turns != 1 {
		t.Fatal(b, err)
	}
	if err = j.Recover(ctx); err != nil {
		t.Fatal(err)
	}
}

type redisLockProbeConn struct {
	net.Conn
	probe   func() error
	results chan error
	key     string
}

func (c *redisLockProbeConn) Write(data []byte) (int, error) {
	if strings.Contains(strings.ToLower(string(data)), "\r\nhget\r\n") && strings.Contains(string(data), c.key) {
		c.results <- c.probe()
	}
	return c.Conn.Write(data)
}

func TestExpiredRecoveryReadsRedisBeforeAcquiringPGLocks(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	results := make(chan error, 10)
	options := testredis.Options(t)
	options.Dialer = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &redisLockProbeConn{Conn: conn, results: results, key: r.ID, probe: func() error {
			probeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			tx, err := pool.Begin(probeCtx)
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback(probeCtx) }()
			_, err = tx.Exec(probeCtx, `SELECT turn_id FROM execution_turn_journal WHERE turn_id=$1 FOR UPDATE NOWAIT`, r.ID)
			return err
		}}, nil
	}
	spool, err := usage.NewSpool(options, usage.ID("locks_"))
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	j.Spool = spool
	if _, err = j.Accept(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, r.ID); err != nil {
		t.Fatal(err)
	}
	if err = j.recoverExpired(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-results:
		if err != nil {
			t.Fatal("PG lock held during Redis read", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Redis read not exercised")
	}
}
