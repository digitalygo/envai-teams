package chat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func reviewChatJournal(t *testing.T) (*pgxpool.Pool, *completions.Journal, *Manager, *fakeProvider, *Chat) {
	t.Helper()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for _, query := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies(id,name,created_at,updated_at)VALUES($1,'fixture',clock_timestamp(),clock_timestamp()) ON CONFLICT DO NOTHING`, []any{"com_01ARZ3NDEKTSV4RRFFQ69G5FAV"}},
		{`INSERT INTO projects(id,company_id,name,created_at,updated_at)VALUES($1,$2,'fixture',clock_timestamp(),clock_timestamp()) ON CONFLICT DO NOTHING`, []any{testProjectID, "com_01ARZ3NDEKTSV4RRFFQ69G5FAV"}},
		{`INSERT INTO api_keys(id,project_id,name,token_hash,kid,created_at,updated_at)VALUES($1,$2,'fixture',repeat('a',64),$3,clock_timestamp(),clock_timestamp()) ON CONFLICT DO NOTHING`, []any{testAPIKeyID, testProjectID, "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"}},
		{`INSERT INTO workspaces(id,project_id,name)VALUES('wsp_1',$1,'test') ON CONFLICT DO NOTHING`, []any{testProjectID}},
		{`INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode)VALUES('agt_o',$1,'test','test','orchestrator') ON CONFLICT DO NOTHING`, []any{testProjectID}},
		{`INSERT INTO teams(id,project_id,name,orchestrator_id)VALUES('team_test',$1,'test','agt_o') ON CONFLICT DO NOTHING`, []any{testProjectID}},
		{`INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES('cht_1','wsp_1',$1,'team_test') ON CONFLICT DO NOTHING`, []any{testProjectID}},
	} {
		if _, err = pool.Exec(ctx, query.sql, query.args...); err != nil {
			t.Fatal(err)
		}
	}
	spool, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	j := &completions.Journal{DB: pool, Spool: spool}
	provider := newBlockingProvider()
	mgr, _ := newTestManager(t, provider, DefaultConfig())
	mgr.rt.SetJournal(j)
	mgr.rt.SetUsageReporter(&usage.PGRecorder{DB: pool})
	t.Cleanup(mgr.Close)
	return pool, j, mgr, provider, getTestChat(t, mgr)
}
func TestReviewChatExpiredTerminalMismatch(t *testing.T) {
	pool, j, _, provider, c := reviewChatJournal(t)
	ctx := context.Background()
	if err := c.StartTurn(testAuthContext(), "test"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider, 1)
	c.mu.Lock()
	turnDone := c.turnDone
	inbox := c.deliveryInbox
	c.mu.Unlock()
	if _, err := pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, c.TurnID()); err != nil {
		t.Fatal(err)
	}
	close(provider.release)
	sent := waitForNthTerminal(t, c, 1)
	select {
	case <-turnDone:
	default:
		t.Fatal("recovered terminal did not close turnDone")
	}
	if err := inbox.Admit(ctx, orchestrator.SyntheticInput{Content: "late"}, nil, nil); !errors.Is(err, orchestrator.ErrDeliveryInboxClosed) {
		t.Fatalf("recovered terminal left delivery inbox open: %v", err)
	}
	if err := j.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	var eventType string
	if err := pool.QueryRow(ctx, `SELECT terminal_event_type,terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, c.TurnID()).Scan(&eventType, &raw); err != nil {
		t.Fatal(err)
	}
	saveTerminalFixture(t, "recovered", raw)
	var durable map[string]any
	if err := json.Unmarshal(raw, &durable); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(sent.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var wire any
	if err = json.Unmarshal(encoded, &wire); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(durable["data"], wire) {
		t.Fatal("recovered data changed", string(raw), string(encoded))
	}
	if durable["event_id"] != sent.ID || eventType != sent.Type {
		t.Fatalf("stream/recovery terminal changed: sent=%s/%s durable=%s/%v", sent.Type, sent.ID, eventType, durable["event_id"])
	}
}
func TestReviewCronNewTurnClaimsAdmittedTurnIDInJournal(t *testing.T) {
	pool, _, _, provider, c := reviewChatJournal(t)
	ctx := context.Background()
	var reauthorizationCalls atomic.Int32
	authDB := auth.NewDBWithPool(pool)
	ctx, err := auth.WithInternalIdentity(ctx, auth.Identity{ProjectID: testProjectID, KeyID: testAPIKeyID}, func(ctx context.Context, projectID, keyID string) error {
		reauthorizationCalls.Add(1)
		return authDB.AuthorizeAttributedKey(ctx, keyID, projectID)
	})
	if err != nil {
		t.Fatal(err)
	}
	wakeup := orchestrator.NewEvent(orchestrator.EventChatCronWakeup, nil, map[string]any{
		"cron_id":       "cron_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"occurrence_id": "occ_01J5ABCDEFGHJKMNPQRSTVWXYZ",
		"scheduled_at":  "2026-10-25T10:00:00Z",
		"delivered_at":  "2026-10-25T10:00:01Z",
		"prompt":        "scheduled prompt",
		"target_mode":   "same_chat",
	})
	var admittedTurnID string
	turnID, injected, err := c.DeliverSynthetic(ctx, "scheduled prompt", DeliveryOptions{
		Event:  &wakeup,
		Source: "cron",
		Admission: func(admissionCtx context.Context, id string, mode DeliveryMode, acceptedEvent *orchestrator.Event) error {
			admittedTurnID = id
			admission, ok := DeliveryAdmissionFromContext(admissionCtx)
			if !ok || admission.ProjectID != testProjectID || admission.ExecutionAPIKeyID != testAPIKeyID {
				return auth.ErrInvalidClaims
			}
			if mode != DeliveryModeNewTurn {
				return errors.New("admission mode was not new_turn")
			}
			acceptedEvent.Payload["dispatch_mode"] = "turn_started"
			return nil
		},
	})
	if err != nil || injected || turnID == "" || turnID != admittedTurnID || c.TurnID() != admittedTurnID {
		t.Fatalf("DeliverSynthetic() = %q/%v/%v, admitted=%q active=%q", turnID, injected, err, admittedTurnID, c.TurnID())
	}
	if reauthorizationCalls.Load() == 0 {
		t.Fatal("admitted cron turn did not reauthorize its project key")
	}
	waitForCall(t, provider, 1)
	var claims int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM execution_turn_journal WHERE turn_id=$1 AND chat_id='cht_1' AND team_id='team_test'`, admittedTurnID).Scan(&claims); err != nil || claims != 1 {
		t.Fatalf("journal claims for admitted turn = %d, %v", claims, err)
	}
	var started *orchestrator.Event
	for _, event := range c.Replay(0) {
		if event.Type == orchestrator.EventTurnStarted {
			copy := event
			started = &copy
		}
	}
	if started == nil || started.Payload["source"] != "cron" || started.TurnID == nil || *started.TurnID != admittedTurnID {
		t.Fatalf("cron turn.started event = %+v", started)
	}
	close(provider.release)
	waitForNthTerminal(t, c, 1)
}

func TestReviewChatTerminalBodyMismatch(t *testing.T) {
	pool, _, _, provider, c := reviewChatJournal(t)
	ctx := context.Background()
	if err := c.StartTurn(testAuthContext(), "test"); err != nil {
		t.Fatal(err)
	}
	close(provider.release)
	sent := waitForEventType(t, c, orchestrator.EventTurnCompleted)
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, c.TurnID()).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	saveTerminalFixture(t, "completed", raw)
	var durable map[string]any
	if err := json.Unmarshal(raw, &durable); err != nil {
		t.Fatal(err)
	}
	body := durable["data"].(map[string]any)
	encoded, err := json.Marshal(sent.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var actual any
	if err = json.Unmarshal(encoded, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(body, actual) {
		t.Fatalf("durable body differs from wire: stored=%s wire=%s", raw, encoded)
	}
	if err = c.StartTurn(testAuthContext(), "second turn"); err != nil {
		t.Fatal(err)
	}
	sent = waitForNthTerminal(t, c, 2)
	if err = pool.QueryRow(ctx, `SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, c.TurnID()).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &durable); err != nil {
		t.Fatal(err)
	}
	encoded, err = json.Marshal(sent.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(encoded, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(durable["data"], actual) {
		t.Fatal("second turn durable body differs", string(raw), string(encoded))
	}
}

func TestManagerCachedChatRemainsProjectScopedAndCloseCallbackRuns(t *testing.T) {
	mgr, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	getTestChat(t, mgr)
	if _, err := mgr.GetOrCreate(context.Background(), "prj_foreign", testWSPID, testChatID); err != ErrChatNotFound {
		t.Fatal(err)
	}
	if _, err := mgr.GetOrCreate(context.Background(), testProjectID, "foreign", testChatID); err != ErrWorkspaceMismatch {
		t.Fatal(err)
	}
	closed := false
	mgr.cfg.OnClose = func() { closed = true }
	mgr.Close()
	if !closed || !mgr.isDraining() {
		t.Fatal("close hook did not drain")
	}
}

type partitionedJournalDB struct {
	usage.DB
	offline atomic.Bool
}

func (d *partitionedJournalDB) Begin(ctx context.Context) (pgx.Tx, error) {
	if d.offline.Load() {
		return nil, errors.New("synthetic node partition")
	}
	return d.DB.Begin(ctx)
}
func TestChatDoesNotPublishLocalTerminalBeforeDatabaseAuthority(t *testing.T) {
	pool, a, mgr, provider, c := reviewChatJournal(t)
	ctx := context.Background()
	dbA := &partitionedJournalDB{DB: pool}
	a.DB = dbA
	if err := c.StartTurn(testAuthContext(), "partition test"); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider, 1)
	dbA.offline.Store(true)
	close(provider.release)
	time.Sleep(100 * time.Millisecond)
	for _, event := range c.Replay(0) {
		if event.Type == orchestrator.EventTurnCompleted || event.Type == orchestrator.EventTurnFailed || event.Type == orchestrator.EventTurnCancelled {
			t.Fatalf("uncommitted local terminal emitted: %+v", event)
		}
	}
	if !c.TurnInProgress() {
		t.Fatal("turn stopped waiting before canonical terminal")
	}
	bSpool, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	defer bSpool.Close()
	b := &completions.Journal{DB: pool, Spool: bSpool}
	_, err = pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, c.TurnID())
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	raw, err := b.TerminalSnapshot(ctx, c.TurnID(), testProjectID, testAPIKeyID, testWSPID, testChatID, "team_test")
	if err != nil {
		t.Fatal(err)
	}
	var durable map[string]any
	if err = json.Unmarshal(raw, &durable); err != nil {
		t.Fatal(err)
	}
	dbA.offline.Store(false)
	sent := waitForNthTerminal(t, c, 1)
	if sent.ID != durable["event_id"] || sent.Type != orchestrator.EventTurnFailed {
		t.Fatal("node did not emit canonical terminal", sent, durable)
	}
	mgr.BeginDrain()
	c.interruptActiveTurn()
	if len(eventsOfTypeForJournal(c.Replay(0), orchestrator.EventTurnFailed)) != 1 {
		t.Fatal("shutdown emitted competing terminal")
	}
}
func eventsOfTypeForJournal(events []orchestrator.Event, kind string) []orchestrator.Event {
	var result []orchestrator.Event
	for _, event := range events {
		if event.Type == kind {
			result = append(result, event)
		}
	}
	return result
}
func saveTerminalFixture(t *testing.T, name string, raw []byte) {
	t.Helper()
	dir := os.Getenv("ENVAITEST_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}
