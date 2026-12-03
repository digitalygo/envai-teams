package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type simulatedJournalRow struct {
	turnID            string
	chatID            string
	projectID         string
	apiKeyID          string
	workspaceID       string
	teamID            string
	claimToken        string
	fence             int64
	leaseExpiresAt    time.Time
	status            string
	terminalEventType string
	terminalPayload   []byte
	completionJSON    []byte
	executionKind     string
	finishCount       int
}

type simulatedLeaseDB struct {
	mu            sync.Mutex
	now           time.Time
	leaseDuration time.Duration
	journal       map[string]*simulatedJournalRow
	onRenew       func(turnID string, attempt int) error
	renewAttempts int
	renewedCh     chan int
	renewErrCh    chan error
	finishCh      chan string
}

func newSimulatedLeaseDB(leaseDuration time.Duration) *simulatedLeaseDB {
	return &simulatedLeaseDB{
		now:           time.Unix(1700000000, 0).UTC(),
		leaseDuration: leaseDuration,
		journal:       make(map[string]*simulatedJournalRow),
		renewedCh:     make(chan int, 32),
		renewErrCh:    make(chan error, 8),
		finishCh:      make(chan string, 8),
	}
}

func (db *simulatedLeaseDB) advance(d time.Duration) {
	db.mu.Lock()
	defer db.mu.Unlock()
	db.now = db.now.Add(d)
}

func (db *simulatedLeaseDB) isLeaseLive(turnID, projectID, apiKeyID, token string, fence int64) bool {
	db.mu.Lock()
	defer db.mu.Unlock()
	row, ok := db.journal[turnID]
	if !ok {
		return false
	}
	return row.status == "running" &&
		row.projectID == projectID &&
		row.apiKeyID == apiKeyID &&
		row.claimToken == token &&
		row.fence == fence &&
		row.leaseExpiresAt.After(db.now)
}

func (db *simulatedLeaseDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		_ = tx.Rollback(ctx)
		return pgconn.CommandTag{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return pgconn.CommandTag{}, err
	}
	return tag, nil
}

func (db *simulatedLeaseDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return nil, errors.New("simulatedLeaseDB: Query not implemented")
}

func (db *simulatedLeaseDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	db.mu.Lock()
	defer db.mu.Unlock()
	if strings.Contains(sql, "SELECT terminal_payload FROM execution_turn_journal") {
		turnID := args[0].(string)
		projectID := args[1].(string)
		apiKeyID := args[2].(string)
		workspaceID := args[3].(string)
		chatID := args[4].(string)
		teamID := args[5].(string)
		row, ok := db.journal[turnID]
		if !ok || row.projectID != projectID || row.apiKeyID != apiKeyID || row.workspaceID != workspaceID || row.chatID != chatID || row.teamID != teamID || len(row.terminalPayload) == 0 {
			return simulatedRow{err: pgx.ErrNoRows}
		}
		return simulatedRow{vals: []any{append([]byte(nil), row.terminalPayload...)}}
	}
	return simulatedRow{err: pgx.ErrNoRows}
}

func (db *simulatedLeaseDB) Begin(_ context.Context) (pgx.Tx, error) {
	return &simulatedTx{db: db}, nil
}

type simulatedRow struct {
	vals []any
	err  error
}

func (r simulatedRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i := range dest {
		switch target := dest[i].(type) {
		case *string:
			*target = r.vals[i].(string)
		case *int64:
			*target = r.vals[i].(int64)
		case *bool:
			*target = r.vals[i].(bool)
		case *[]byte:
			if r.vals[i] == nil {
				*target = nil
			} else {
				b := r.vals[i].([]byte)
				*target = append([]byte(nil), b...)
			}
		default:
			return errors.New("simulatedRow: unsupported scan type")
		}
	}
	return nil
}

type simulatedTx struct {
	db              *simulatedLeaseDB
	pendingRenewed  int
	pendingFinished string
}

func (tx *simulatedTx) Begin(context.Context) (pgx.Tx, error) { return tx, nil }
func (tx *simulatedTx) Commit(context.Context) error {
	if tx.pendingRenewed > 0 {
		select {
		case tx.db.renewedCh <- tx.pendingRenewed:
		default:
		}
	}
	if tx.pendingFinished != "" {
		select {
		case tx.db.finishCh <- tx.pendingFinished:
		default:
		}
	}
	return nil
}
func (tx *simulatedTx) Rollback(context.Context) error { return nil }
func (tx *simulatedTx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
func (tx *simulatedTx) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }
func (tx *simulatedTx) LargeObjects() pgx.LargeObjects                         { return pgx.LargeObjects{} }
func (tx *simulatedTx) Prepare(context.Context, string, string) (*pgconn.StatementDescription, error) {
	return nil, nil
}
func (tx *simulatedTx) Conn() *pgx.Conn { return nil }

func (tx *simulatedTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("simulatedTx: Query not implemented")
}

func (tx *simulatedTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	tx.db.mu.Lock()
	defer tx.db.mu.Unlock()
	switch {
	case strings.Contains(sql, "SELECT id FROM chats"):
		return simulatedRow{vals: []any{args[0].(string)}}
	case strings.Contains(sql, "FROM api_keys"):
		return simulatedRow{vals: []any{args[0].(string)}}
	case strings.Contains(sql, "SELECT status,turn_id FROM execution_turn_journal WHERE chat_id=$1"):
		chatID := args[0].(string)
		for _, row := range tx.db.journal {
			if row.chatID == chatID && row.status == "running" {
				return simulatedRow{vals: []any{row.status, row.turnID}}
			}
		}
		return simulatedRow{err: pgx.ErrNoRows}
	case strings.Contains(sql, "SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running' FOR UPDATE"):
		turnID, projectID, apiKeyID := args[0].(string), args[1].(string), args[2].(string)
		row, ok := tx.db.journal[turnID]
		if !ok || row.projectID != projectID || row.apiKeyID != apiKeyID || row.status != "running" {
			return simulatedRow{err: pgx.ErrNoRows}
		}
		return simulatedRow{vals: []any{row.claimToken, row.fence}}
	case strings.Contains(sql, "SELECT claim_token,fence,status,execution_kind FROM execution_turn_journal"):
		turnID, projectID, apiKeyID, workspaceID, chatID, teamID := args[0].(string), args[1].(string), args[2].(string), args[3].(string), args[4].(string), args[5].(string)
		row, ok := tx.db.journal[turnID]
		if !ok || row.projectID != projectID || row.apiKeyID != apiKeyID || row.workspaceID != workspaceID || row.chatID != chatID || row.teamID != teamID {
			return simulatedRow{err: pgx.ErrNoRows}
		}
		return simulatedRow{vals: []any{row.claimToken, row.fence, row.status, row.executionKind}}
	case strings.Contains(sql, "SELECT claim_token,fence,status,lease_expires_at>clock_timestamp() FROM execution_turn_journal"):
		turnID, projectID, apiKeyID, workspaceID, chatID, teamID := args[0].(string), args[1].(string), args[2].(string), args[3].(string), args[4].(string), args[5].(string)
		row, ok := tx.db.journal[turnID]
		if !ok || row.projectID != projectID || row.apiKeyID != apiKeyID || row.workspaceID != workspaceID || row.chatID != chatID || row.teamID != teamID {
			return simulatedRow{err: pgx.ErrNoRows}
		}
		return simulatedRow{vals: []any{row.claimToken, row.fence, row.status, row.leaseExpiresAt.After(tx.db.now)}}
	case strings.Contains(sql, "SELECT claim_token,fence,status,terminal_payload,execution_kind FROM execution_turn_journal"):
		turnID, projectID, apiKeyID, workspaceID, chatID, teamID := args[0].(string), args[1].(string), args[2].(string), args[3].(string), args[4].(string), args[5].(string)
		row, ok := tx.db.journal[turnID]
		if !ok || row.projectID != projectID || row.apiKeyID != apiKeyID || row.workspaceID != workspaceID || row.chatID != chatID || row.teamID != teamID {
			return simulatedRow{err: pgx.ErrNoRows}
		}
		return simulatedRow{vals: []any{row.claimToken, row.fence, row.status, row.terminalPayload, row.executionKind}}
	case strings.Contains(sql, "SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal"):
		turnID, projectID, apiKeyID := args[0].(string), args[1].(string), args[2].(string)
		row, ok := tx.db.journal[turnID]
		if !ok || row.projectID != projectID || row.apiKeyID != apiKeyID {
			return simulatedRow{err: pgx.ErrNoRows}
		}
		return simulatedRow{vals: []any{row.leaseExpiresAt.After(tx.db.now)}}
	case strings.Contains(sql, "SELECT EXISTS(SELECT 1 FROM execution_turn_journal"):
		turnID := args[0].(string)
		_, ok := tx.db.journal[turnID]
		return simulatedRow{vals: []any{ok}}
	}
	return simulatedRow{err: pgx.ErrNoRows}
}

func (tx *simulatedTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	tx.db.mu.Lock()
	switch {
	case strings.Contains(sql, "INSERT INTO execution_turn_journal"):
		turnID := args[0].(string)
		tx.db.journal[turnID] = &simulatedJournalRow{
			turnID:         turnID,
			chatID:         args[1].(string),
			projectID:      args[2].(string),
			apiKeyID:       args[3].(string),
			workspaceID:    args[4].(string),
			teamID:         args[5].(string),
			claimToken:     args[6].(string),
			fence:          1,
			leaseExpiresAt: tx.db.now.Add(tx.db.leaseDuration),
			status:         "running",
			completionJSON: append([]byte(nil), args[8].([]byte)...),
			executionKind:  args[9].(string),
		}
		tx.db.mu.Unlock()
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "UPDATE execution_turn_journal SET lease_expires_at="):
		turnID, projectID, apiKeyID := args[0].(string), args[1].(string), args[2].(string)
		tx.db.renewAttempts++
		attempt := tx.db.renewAttempts
		onRenew := tx.db.onRenew
		row, ok := tx.db.journal[turnID]
		tx.db.mu.Unlock()
		if onRenew != nil {
			if err := onRenew(turnID, attempt); err != nil {
				select {
				case tx.db.renewErrCh <- err:
				default:
				}
				return pgconn.CommandTag{}, err
			}
		}
		tx.db.mu.Lock()
		defer tx.db.mu.Unlock()
		if !ok || row.projectID != projectID || row.apiKeyID != apiKeyID || row.status != "running" {
			return pgconn.NewCommandTag("UPDATE 0"), nil
		}
		row.leaseExpiresAt = tx.db.now.Add(tx.db.leaseDuration)
		tx.pendingRenewed = attempt
		return pgconn.NewCommandTag("UPDATE 1"), nil
	case strings.Contains(sql, "UPDATE execution_turn_journal SET status="):
		turnID := args[0].(string)
		status := args[1].(string)
		eventType := args[3].(string)
		payload := args[4].([]byte)
		completionPayload := args[5].([]byte)
		if row, ok := tx.db.journal[turnID]; ok {
			row.status = status
			row.terminalEventType = eventType
			row.terminalPayload = append([]byte(nil), payload...)
			row.completionJSON = append([]byte(nil), completionPayload...)
			row.finishCount++
			tx.pendingFinished = turnID
		}
		tx.db.mu.Unlock()
		return pgconn.NewCommandTag("UPDATE 1"), nil
	}
	tx.db.mu.Unlock()
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

type leaseCheckedPrivacyStore struct {
	mu           sync.Mutex
	db           *simulatedLeaseDB
	inner        *chatPrivacyStore
	commitOrder  []string
	commitLogged bool
}

func (s *leaseCheckedPrivacyStore) Begin(ctx context.Context, scope pii.Scope, claim pii.Claim, seed map[string]string) (pii.Snapshot, error) {
	if !s.db.isLeaseLive(claim.TurnID, scope.ProjectID, claim.APIKeyID, claim.Token, claim.Fence) {
		return pii.Snapshot{}, pii.ErrClaim
	}
	return s.inner.Begin(ctx, scope, claim, seed)
}

func (s *leaseCheckedPrivacyStore) Save(ctx context.Context, scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary, delta map[string]string) (pii.Snapshot, error) {
	if !s.db.isLeaseLive(claim.TurnID, scope.ProjectID, claim.APIKeyID, claim.Token, claim.Fence) {
		return pii.Snapshot{}, pii.ErrClaim
	}
	snap, err := s.inner.Save(ctx, scope, claim, expected, dictionary, delta)
	if err == nil {
		s.mu.Lock()
		s.commitOrder = append(s.commitOrder, "pii_commit")
		s.commitLogged = true
		s.mu.Unlock()
	}
	return snap, err
}

func (s *leaseCheckedPrivacyStore) SaveFiles(ctx context.Context, scope pii.Scope, claim pii.Claim, expected pii.Snapshot, dictionary, delta map[string]string) (pii.Snapshot, error) {
	if !s.db.isLeaseLive(claim.TurnID, scope.ProjectID, claim.APIKeyID, claim.Token, claim.Fence) {
		return pii.Snapshot{}, pii.ErrClaim
	}
	snap, err := s.inner.SaveFiles(ctx, scope, claim, expected, dictionary, delta)
	if err == nil {
		s.mu.Lock()
		s.commitOrder = append(s.commitOrder, "pii_commit")
		s.commitLogged = true
		s.mu.Unlock()
	}
	return snap, err
}

func (s *leaseCheckedPrivacyStore) Recover(ctx context.Context, scope pii.Scope, turnID string) (pii.Snapshot, error) {
	return s.inner.Recover(ctx, scope, turnID)
}

func (s *leaseCheckedPrivacyStore) Fork(ctx context.Context, source, destination pii.Scope) (pii.Snapshot, error) {
	return s.inner.Fork(ctx, source, destination)
}

type orderRecordingProvider struct {
	mu           sync.Mutex
	calls        int
	messagesSeen [][]orchestrator.Message
	store        *leaseCheckedPrivacyStore
	committedAt  []bool
}

func (p *orderRecordingProvider) Chat(_ context.Context, _ string, messages []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	copied := make([]orchestrator.Message, len(messages))
	copy(copied, messages)
	p.messagesSeen = append(p.messagesSeen, copied)
	p.store.mu.Lock()
	p.committedAt = append(p.committedAt, p.store.commitLogged)
	p.store.mu.Unlock()
	return orchestrator.ProviderResponse{
		Message: orchestrator.AssistantMessage{Role: "assistant", Content: "Ciao [FULLNAME_1]!"},
	}, nil
}

func newLeaseTestManager(t *testing.T, leaseDB *simulatedLeaseDB, analyzer *httptest.Server, store *leaseCheckedPrivacyStore, provider orchestrator.Provider) (*Manager, *Chat) {
	t.Helper()
	client, err := pii.NewClient(pii.ClientConfig{BaseURL: analyzer.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(client, store)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.PIIService = service
	mgr, _ := newTestManager(t, provider, cfg)
	spool, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(spool.Close)
	mgr.rt.SetJournal(&completions.Journal{DB: leaseDB, Spool: spool})
	mgr.rt.SetJournalInterval(5 * time.Millisecond)
	mgr.rt.SetPIIService(service)
	t.Cleanup(mgr.Close)
	return mgr, getTestChat(t, mgr)
}

func TestAnonymizedTurnRenewsLeaseDuringBlockedPreflightAndPreservesOrder(t *testing.T) {
	leaseDB := newSimulatedLeaseDB(35 * time.Millisecond)
	store := &leaseCheckedPrivacyStore{db: leaseDB, inner: newChatPrivacyStore()}
	provider := &orderRecordingProvider{store: store}

	analyzerStarted := make(chan struct{})
	analyzerRelease := make(chan struct{})
	var once sync.Once
	analyzer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(analyzerStarted) })
		select {
		case <-analyzerRelease:
		case <-r.Context().Done():
			http.Error(w, "cancelled", http.StatusRequestTimeout)
			return
		}
		var req chatPrivacyAnalyzerRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		text := req.Text
		delta := map[string]string{}
		if strings.Contains(text, "Mario Rossi") {
			text = strings.ReplaceAll(text, "Mario Rossi", "[FULLNAME_1]")
			if _, ok := req.Dictionary["[FULLNAME_1]"]; !ok {
				delta["[FULLNAME_1]"] = "Mario Rossi"
			}
		}
		if strings.Contains(text, "mario@example.com") {
			text = strings.ReplaceAll(text, "mario@example.com", "[EMAIL_1]")
			if _, ok := req.Dictionary["[EMAIL_1]"]; !ok {
				delta["[EMAIL_1]"] = "mario@example.com"
			}
		}
		resp := chatPrivacyAnalyzerResponse{DictionaryDelta: delta}
		resp.Results = append(resp.Results, struct {
			InputID        string `json:"input_id"`
			AnonymizedText string `json:"anonymized_text"`
			Statistics     struct {
				PlaceholderCount int `json:"placeholder_count"`
			} `json:"statistics"`
		}{InputID: "text", AnonymizedText: text})
		resp.Results[0].Statistics.PlaceholderCount = strings.Count(text, "[FULLNAME_1]") + strings.Count(text, "[EMAIL_1]")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer analyzer.Close()

	_, c := newLeaseTestManager(t, leaseDB, analyzer, store, provider)
	if err := c.StartAnonymizedTurn(testAuthContext(), "Contatta Mario Rossi su mario@example.com", nil, nil); err != nil {
		t.Fatalf("StartAnonymizedTurn() error = %v", err)
	}

	select {
	case <-analyzerStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("analyzer was never reached")
	}

	if !c.TurnInProgress() {
		t.Fatal("TurnInProgress() = false while preflight is blocked")
	}
	provider.mu.Lock()
	if provider.calls != 0 {
		provider.mu.Unlock()
		t.Fatalf("provider called %d times before preflight finished", provider.calls)
	}
	provider.mu.Unlock()

	for i := 0; i < 3; i++ {
		for len(leaseDB.renewedCh) > 0 {
			<-leaseDB.renewedCh
		}
		select {
		case <-leaseDB.renewedCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("renewal %d did not occur while preflight was blocked", i+1)
		}
		leaseDB.advance(20 * time.Millisecond)
	}
	for len(leaseDB.renewedCh) > 0 {
		<-leaseDB.renewedCh
	}
	select {
	case <-leaseDB.renewedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("final renewal before release did not occur")
	}

	close(analyzerRelease)
	terminal := waitForNthTerminal(t, c, 1)
	if terminal.Type != orchestrator.EventTurnCompleted {
		t.Fatalf("terminal type = %s (%v), want turn.completed", terminal.Type, terminal.Payload)
	}

	c.mu.Lock()
	turnDone := c.turnDone
	c.mu.Unlock()
	if turnDone != nil {
		<-turnDone
	}
	if c.TurnInProgress() {
		t.Fatal("TurnInProgress() = true after terminal")
	}

	provider.mu.Lock()
	if provider.calls != 1 {
		provider.mu.Unlock()
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
	if !provider.committedAt[0] {
		provider.mu.Unlock()
		t.Fatal("provider was invoked before PII dictionary commit")
	}
	for _, msg := range provider.messagesSeen[0] {
		if strings.Contains(msg.Content, "Mario Rossi") || strings.Contains(msg.Content, "mario@example.com") {
			provider.mu.Unlock()
			t.Fatalf("raw PII leaked to provider: %q", msg.Content)
		}
	}
	provider.mu.Unlock()

	events := c.Replay(0)
	var startedIdx, deltaIdx, agentIdx, terminalIdx = -1, -1, -1, -1
	for idx, ev := range events {
		raw, _ := json.Marshal(ev.Payload)
		if ev.Type != orchestrator.EventTurnDictionaryDelta &&
			ev.Type != orchestrator.EventTurnCompleted &&
			(strings.Contains(string(raw), "Mario Rossi") || strings.Contains(string(raw), "mario@example.com")) {
			t.Fatalf("raw PII leaked in event %s: %s", ev.Type, string(raw))
		}
		switch ev.Type {
		case orchestrator.EventTurnStarted:
			if startedIdx == -1 {
				startedIdx = idx
			}
			input, _ := ev.Payload["input"].(string)
			if !strings.Contains(input, "[FULLNAME_1]") || !strings.Contains(input, "[EMAIL_1]") {
				t.Fatalf("turn.started input = %q, want sanitized placeholders", input)
			}
		case orchestrator.EventTurnDictionaryDelta:
			if deltaIdx == -1 {
				deltaIdx = idx
			}
		case orchestrator.EventAgentStarted:
			if agentIdx == -1 {
				agentIdx = idx
			}
		case orchestrator.EventTurnCompleted:
			terminalIdx = idx
		}
	}
	if startedIdx == -1 || deltaIdx == -1 || agentIdx == -1 || terminalIdx == -1 {
		t.Fatalf("missing expected events: started=%d delta=%d agent=%d terminal=%d", startedIdx, deltaIdx, agentIdx, terminalIdx)
	}
	if startedIdx >= deltaIdx || deltaIdx >= agentIdx || agentIdx >= terminalIdx {
		t.Fatalf("unexpected event order: started=%d delta=%d agent=%d terminal=%d", startedIdx, deltaIdx, agentIdx, terminalIdx)
	}

	leaseDB.mu.Lock()
	renewalsAtTerminal := leaseDB.renewAttempts
	leaseDB.mu.Unlock()
	time.Sleep(30 * time.Millisecond)
	leaseDB.mu.Lock()
	renewalsAfterWait := leaseDB.renewAttempts
	leaseDB.mu.Unlock()
	if renewalsAfterWait > renewalsAtTerminal+1 {
		t.Fatalf("renewal goroutine kept running after finalization: atTerminal=%d afterWait=%d", renewalsAtTerminal, renewalsAfterWait)
	}
}

func TestAnonymizedTurnLeaseLossDuringBlockedPreflightFailsClosed(t *testing.T) {
	leaseDB := newSimulatedLeaseDB(35 * time.Millisecond)
	var failRenew atomic.Bool
	leaseDB.onRenew = func(string, int) error {
		if failRenew.Load() {
			return completions.ErrTurnClaim
		}
		return nil
	}
	store := &leaseCheckedPrivacyStore{db: leaseDB, inner: newChatPrivacyStore()}
	provider := &orderRecordingProvider{store: store}

	analyzerStarted := make(chan struct{})
	analyzerCtxCancelled := make(chan struct{})
	var once sync.Once
	analyzer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		once.Do(func() { close(analyzerStarted) })
		<-r.Context().Done()
		close(analyzerCtxCancelled)
		http.Error(w, "cancelled", http.StatusRequestTimeout)
	}))
	defer analyzer.Close()

	_, c := newLeaseTestManager(t, leaseDB, analyzer, store, provider)
	if err := c.StartAnonymizedTurn(testAuthContext(), "Segreto Mario Rossi", nil, nil); err != nil {
		t.Fatalf("StartAnonymizedTurn() error = %v", err)
	}

	select {
	case <-analyzerStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("analyzer was never reached")
	}

	failRenew.Store(true)
	select {
	case <-leaseDB.renewErrCh:
	case <-time.After(2 * time.Second):
		t.Fatal("renewal failure was not triggered")
	}

	select {
	case <-analyzerCtxCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("analyzer context was not cancelled on lease loss")
	}

	terminal := waitForNthTerminal(t, c, 1)
	if terminal.Type != orchestrator.EventTurnFailed {
		t.Fatalf("terminal type = %s, want turn.failed", terminal.Type)
	}
	if code, _ := terminal.Payload["code"].(string); code != "turn_lease_lost" {
		t.Fatalf("terminal code = %q, want turn_lease_lost", code)
	}

	provider.mu.Lock()
	if provider.calls != 0 {
		provider.mu.Unlock()
		t.Fatalf("provider calls = %d, want 0", provider.calls)
	}
	provider.mu.Unlock()

	events := c.Replay(0)
	if len(events) != 5 ||
		events[0].Type != orchestrator.EventTurnAnonymizationStarted ||
		events[1].Type != orchestrator.EventTurnStarted ||
		events[2].Type != orchestrator.EventTurnDictionaryDelta ||
		events[3].Type != orchestrator.EventTurnAnonymizationFinished ||
		events[4].Type != orchestrator.EventTurnFailed {
		t.Fatalf("unexpected event order on lease loss: %+v", events)
	}
	if input, _ := events[1].Payload["input"].(string); input != "" {
		t.Fatalf("turn.started input = %q, want empty", input)
	}
	assertAnonymizationFinishedEnvelope(t, events[3], "failed")
	terminalCount := 0
	for _, ev := range events {
		raw, _ := json.Marshal(ev.Payload)
		if strings.Contains(string(raw), "Mario Rossi") || strings.Contains(string(raw), "Segreto") {
			t.Fatalf("raw input leaked in event %s: %s", ev.Type, string(raw))
		}
		if ev.Type == orchestrator.EventTurnCompleted || ev.Type == orchestrator.EventTurnCancelled || ev.Type == orchestrator.EventTurnFailed {
			terminalCount++
		}
	}
	if terminalCount != 1 {
		t.Fatalf("terminal event count = %d, want 1", terminalCount)
	}
	if c.TurnInProgress() {
		t.Fatal("TurnInProgress() = true after terminal")
	}

	leaseDB.mu.Lock()
	renewalsAtTerminal := leaseDB.renewAttempts
	leaseDB.mu.Unlock()
	time.Sleep(30 * time.Millisecond)
	leaseDB.mu.Lock()
	renewalsAfterWait := leaseDB.renewAttempts
	leaseDB.mu.Unlock()
	if renewalsAfterWait != renewalsAtTerminal {
		t.Fatalf("renewal goroutine kept running after lease loss: atTerminal=%d afterWait=%d", renewalsAtTerminal, renewalsAfterWait)
	}
}

func TestAnonymizedTurnCancelDuringBlockedPreflightFailsClosed(t *testing.T) {
	leaseDB := newSimulatedLeaseDB(35 * time.Millisecond)
	store := &leaseCheckedPrivacyStore{db: leaseDB, inner: newChatPrivacyStore()}
	provider := &orderRecordingProvider{store: store}

	analyzerStarted := make(chan struct{})
	analyzerCtxCancelled := make(chan struct{})
	var once sync.Once
	analyzer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		once.Do(func() { close(analyzerStarted) })
		<-r.Context().Done()
		close(analyzerCtxCancelled)
		http.Error(w, "cancelled", http.StatusRequestTimeout)
	}))
	defer analyzer.Close()

	_, c := newLeaseTestManager(t, leaseDB, analyzer, store, provider)
	if err := c.StartAnonymizedTurn(testAuthContext(), "Segreto Mario Rossi", nil, nil); err != nil {
		t.Fatalf("StartAnonymizedTurn() error = %v", err)
	}

	select {
	case <-analyzerStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("analyzer was never reached")
	}

	if err := c.CancelTurn(testAPIKeyID); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}

	select {
	case <-analyzerCtxCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("analyzer context was not cancelled on CancelTurn")
	}

	terminal := waitForNthTerminal(t, c, 1)
	if terminal.Type != orchestrator.EventTurnCancelled {
		t.Fatalf("terminal type = %s, want turn.cancelled", terminal.Type)
	}

	provider.mu.Lock()
	if provider.calls != 0 {
		provider.mu.Unlock()
		t.Fatalf("provider calls = %d, want 0", provider.calls)
	}
	provider.mu.Unlock()

	events := c.Replay(0)
	terminalCount := 0
	for _, ev := range events {
		raw, _ := json.Marshal(ev.Payload)
		if strings.Contains(string(raw), "Mario Rossi") || strings.Contains(string(raw), "Segreto") {
			t.Fatalf("raw input leaked in event %s: %s", ev.Type, string(raw))
		}
		if ev.Type == orchestrator.EventTurnCompleted || ev.Type == orchestrator.EventTurnCancelled || ev.Type == orchestrator.EventTurnFailed {
			terminalCount++
		}
	}
	if terminalCount != 1 {
		t.Fatalf("terminal event count = %d, want 1", terminalCount)
	}
	if c.TurnInProgress() {
		t.Fatal("TurnInProgress() = true after terminal")
	}

	leaseDB.mu.Lock()
	renewalsAtTerminal := leaseDB.renewAttempts
	leaseDB.mu.Unlock()
	time.Sleep(30 * time.Millisecond)
	leaseDB.mu.Lock()
	renewalsAfterWait := leaseDB.renewAttempts
	leaseDB.mu.Unlock()
	if renewalsAfterWait > renewalsAtTerminal+1 {
		t.Fatalf("renewal goroutine kept running after cancel: atTerminal=%d afterWait=%d", renewalsAtTerminal, renewalsAfterWait)
	}
}

func TestAnonymizedTurnCancelAfterFirstAllocationBeyondGracePreservesCommittedState(t *testing.T) {
	leaseDB := newSimulatedLeaseDB(200 * time.Millisecond)
	store := &leaseCheckedPrivacyStore{db: leaseDB, inner: newChatPrivacyStore()}
	provider := &orderRecordingProvider{store: store}

	secondAnalyzeStarted := make(chan struct{})
	secondAnalyzeCancelled := make(chan struct{})
	var callCount atomic.Int32
	analyzer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatPrivacyAnalyzerRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		n := callCount.Add(1)
		if n == 1 {
			resp := chatPrivacyAnalyzerResponse{
				DictionaryDelta: map[string]string{"[FULLNAME_1]": "Mario Rossi"},
			}
			resp.Results = append(resp.Results, struct {
				InputID        string `json:"input_id"`
				AnonymizedText string `json:"anonymized_text"`
				Statistics     struct {
					PlaceholderCount int `json:"placeholder_count"`
				} `json:"statistics"`
			}{InputID: "text", AnonymizedText: strings.ReplaceAll(req.Text, "Mario Rossi", "[FULLNAME_1]")})
			resp.Results[0].Statistics.PlaceholderCount = 1
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		if n == 2 {
			close(secondAnalyzeStarted)
			<-r.Context().Done()
			close(secondAnalyzeCancelled)
			time.Sleep(45 * time.Millisecond)
		}
		http.Error(w, "cancelled", http.StatusRequestTimeout)
	}))
	defer analyzer.Close()

	mgr, c := newLeaseTestManager(t, leaseDB, analyzer, store, provider)
	mgr.rt.SetFinalizationGrace(15 * time.Millisecond)
	c.mu.Lock()
	c.history = []orchestrator.Message{{Role: "user", Content: "Segreto Mario Rossi"}}
	c.mu.Unlock()

	if err := c.StartAnonymizedTurn(testAuthContext(), "Contatta Alice Bianchi", nil, nil); err != nil {
		t.Fatalf("StartAnonymizedTurn() error = %v", err)
	}

	select {
	case <-secondAnalyzeStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("second analyzer call was never reached")
	}

	if err := c.CancelTurn(testAPIKeyID); err != nil {
		t.Fatalf("CancelTurn() error = %v", err)
	}

	select {
	case <-secondAnalyzeCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("second analyzer context was not cancelled on CancelTurn")
	}

	terminal := waitForNthTerminal(t, c, 1)
	if terminal.Type != orchestrator.EventTurnCancelled {
		t.Fatalf("terminal type = %s, want turn.cancelled", terminal.Type)
	}

	provider.mu.Lock()
	if provider.calls != 0 {
		provider.mu.Unlock()
		t.Fatalf("provider calls = %d, want 0", provider.calls)
	}
	provider.mu.Unlock()

	committed, err := store.Recover(context.Background(), pii.Scope{
		ProjectID:   c.projectID,
		WorkspaceID: c.workspaceID,
		ChatID:      c.chatID,
	}, "")
	if err != nil {
		t.Fatalf("store.Recover() error = %v", err)
	}
	if committed.Revision <= 0 || committed.Dictionary["[FULLNAME_1]"] != "Mario Rossi" {
		t.Fatalf("unexpected committed snapshot = %+v", committed)
	}

	events := c.Replay(0)
	terminalCount := 0
	var initialDeltaEvent *orchestrator.Event
	for i := range events {
		ev := &events[i]
		raw, _ := json.Marshal(ev.Payload)
		if ev.Type != orchestrator.EventTurnDictionaryDelta && ev.Type != orchestrator.EventTurnCancelled {
			for _, forbidden := range []string{"Mario Rossi", "Alice Bianchi", "Segreto", "Contatta"} {
				if strings.Contains(string(raw), forbidden) {
					t.Fatalf("raw input %q leaked in event %s: %s", forbidden, ev.Type, string(raw))
				}
			}
		}
		if ev.Type == orchestrator.EventTurnDictionaryDelta && initialDeltaEvent == nil {
			initialDeltaEvent = ev
		}
		if ev.Type == orchestrator.EventTurnCompleted || ev.Type == orchestrator.EventTurnCancelled || ev.Type == orchestrator.EventTurnFailed {
			terminalCount++
		}
	}
	if terminalCount != 1 {
		t.Fatalf("terminal event count = %d, want 1", terminalCount)
	}
	if initialDeltaEvent == nil {
		t.Fatal("missing turn.dictionary_delta event")
	}
	assertCommittedPrivacyPayload(t, initialDeltaEvent.Payload, committed.Revision, committed.Dictionary)
	assertCommittedPrivacyPayload(t, terminal.Payload, committed.Revision, committed.Dictionary)

	if c.TurnInProgress() {
		t.Fatal("TurnInProgress() = true after terminal")
	}
}

func TestAnonymizedTurnAnalyzerDeadlineFailureFailsClosed(t *testing.T) {
	leaseDB := newSimulatedLeaseDB(200 * time.Millisecond)
	store := &leaseCheckedPrivacyStore{db: leaseDB, inner: newChatPrivacyStore()}
	provider := &orderRecordingProvider{store: store}

	deadlineHit := make(chan struct{})
	var callCount atomic.Int32
	analyzer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatPrivacyAnalyzerRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		n := callCount.Add(1)
		if n == 1 {
			resp := chatPrivacyAnalyzerResponse{
				DictionaryDelta: map[string]string{"[FULLNAME_1]": "Mario Rossi"},
			}
			resp.Results = append(resp.Results, struct {
				InputID        string `json:"input_id"`
				AnonymizedText string `json:"anonymized_text"`
				Statistics     struct {
					PlaceholderCount int `json:"placeholder_count"`
				} `json:"statistics"`
			}{InputID: "text", AnonymizedText: strings.ReplaceAll(req.Text, "Mario Rossi", "[FULLNAME_1]")})
			resp.Results[0].Statistics.PlaceholderCount = 1
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		<-r.Context().Done()
		if n == 2 {
			close(deadlineHit)
		}
		http.Error(w, "deadline exceeded", http.StatusRequestTimeout)
	}))
	defer analyzer.Close()

	client, err := pii.NewClient(pii.ClientConfig{
		BaseURL: analyzer.URL,
		Token:   "fixture",
		Timeout: 25 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	service, err := pii.NewService(client, store)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.PIIService = service
	mgr, _ := newTestManager(t, provider, cfg)
	spool, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(spool.Close)
	mgr.rt.SetJournal(&completions.Journal{DB: leaseDB, Spool: spool})
	mgr.rt.SetJournalInterval(5 * time.Millisecond)
	mgr.rt.SetPIIService(service)
	t.Cleanup(mgr.Close)

	c := getTestChat(t, mgr)
	c.mu.Lock()
	c.history = []orchestrator.Message{{Role: "user", Content: "Segreto Mario Rossi"}}
	c.mu.Unlock()

	if err := c.StartAnonymizedTurn(testAuthContext(), "Contatta Alice Bianchi", nil, nil); err != nil {
		t.Fatalf("StartAnonymizedTurn() error = %v", err)
	}

	select {
	case <-deadlineHit:
	case <-time.After(2 * time.Second):
		t.Fatal("analyzer deadline was not reached")
	}

	terminal := waitForNthTerminal(t, c, 1)
	if terminal.Type != orchestrator.EventTurnFailed {
		t.Fatalf("terminal type = %s, want turn.failed", terminal.Type)
	}
	if code, _ := terminal.Payload["code"].(string); code != "pii_preflight_failed" {
		t.Fatalf("terminal code = %q, want pii_preflight_failed", code)
	}

	provider.mu.Lock()
	if provider.calls != 0 {
		provider.mu.Unlock()
		t.Fatalf("provider calls = %d, want 0", provider.calls)
	}
	provider.mu.Unlock()

	committed, err := store.Recover(context.Background(), pii.Scope{
		ProjectID:   c.projectID,
		WorkspaceID: c.workspaceID,
		ChatID:      c.chatID,
	}, "")
	if err != nil {
		t.Fatalf("store.Recover() error = %v", err)
	}
	if committed.Revision <= 0 || committed.Dictionary["[FULLNAME_1]"] != "Mario Rossi" {
		t.Fatalf("unexpected committed snapshot = %+v", committed)
	}

	events := c.Replay(0)
	terminalCount := 0
	var initialDeltaEvent *orchestrator.Event
	for i := range events {
		ev := &events[i]
		raw, _ := json.Marshal(ev.Payload)
		if ev.Type != orchestrator.EventTurnDictionaryDelta && ev.Type != orchestrator.EventTurnFailed {
			for _, forbidden := range []string{"Mario Rossi", "Alice Bianchi", "Segreto", "Contatta"} {
				if strings.Contains(string(raw), forbidden) {
					t.Fatalf("raw input %q leaked in event %s: %s", forbidden, ev.Type, string(raw))
				}
			}
		}
		if ev.Type == orchestrator.EventTurnDictionaryDelta && initialDeltaEvent == nil {
			initialDeltaEvent = ev
		}
		if ev.Type == orchestrator.EventTurnCompleted || ev.Type == orchestrator.EventTurnCancelled || ev.Type == orchestrator.EventTurnFailed {
			terminalCount++
		}
	}
	if terminalCount != 1 {
		t.Fatalf("terminal event count = %d, want 1", terminalCount)
	}
	if initialDeltaEvent == nil {
		t.Fatal("missing turn.dictionary_delta event")
	}
	assertCommittedPrivacyPayload(t, initialDeltaEvent.Payload, committed.Revision, committed.Dictionary)
	assertCommittedPrivacyPayload(t, terminal.Payload, committed.Revision, committed.Dictionary)

	if c.TurnInProgress() {
		t.Fatal("TurnInProgress() = true after terminal")
	}
}

func assertCommittedPrivacyPayload(t *testing.T, payload map[string]any, wantRevision int64, wantDelta map[string]string) {
	t.Helper()
	gotRevision, ok := payload["dictionary_revision"]
	if !ok {
		t.Fatalf("missing dictionary_revision in payload %v", payload)
	}
	switch v := gotRevision.(type) {
	case int64:
		if v != wantRevision {
			t.Fatalf("dictionary_revision = %d, want %d", v, wantRevision)
		}
	case float64:
		if int64(v) != wantRevision {
			t.Fatalf("dictionary_revision = %v, want %d", v, wantRevision)
		}
	default:
		t.Fatalf("dictionary_revision has unexpected type %T (%v)", gotRevision, gotRevision)
	}
	rawDelta, ok := payload["dictionary_delta"].(map[string]string)
	if !ok {
		t.Fatalf("dictionary_delta has unexpected type %T (%v)", payload["dictionary_delta"], payload["dictionary_delta"])
	}
	if len(rawDelta) != len(wantDelta) {
		t.Fatalf("dictionary_delta = %v, want %v", rawDelta, wantDelta)
	}
	for k, v := range wantDelta {
		if rawDelta[k] != v {
			t.Fatalf("dictionary_delta[%q] = %q, want %q", k, rawDelta[k], v)
		}
	}
}

func TestAnonymizedTurnInvalidatedChatPreservesCommittedRevision(t *testing.T) {
	leaseDB := newSimulatedLeaseDB(200 * time.Millisecond)
	store := &leaseCheckedPrivacyStore{db: leaseDB, inner: newChatPrivacyStore()}
	provider := &orderRecordingProvider{store: store}

	secondAnalyzeStarted := make(chan struct{})
	secondAnalyzeCancelled := make(chan struct{})
	var callCount atomic.Int32
	analyzer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatPrivacyAnalyzerRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		n := callCount.Add(1)
		if n == 1 {
			resp := chatPrivacyAnalyzerResponse{
				DictionaryDelta: map[string]string{"[FULLNAME_1]": "Mario Rossi"},
			}
			resp.Results = append(resp.Results, struct {
				InputID        string `json:"input_id"`
				AnonymizedText string `json:"anonymized_text"`
				Statistics     struct {
					PlaceholderCount int `json:"placeholder_count"`
				} `json:"statistics"`
			}{InputID: "text", AnonymizedText: strings.ReplaceAll(req.Text, "Mario Rossi", "[FULLNAME_1]")})
			resp.Results[0].Statistics.PlaceholderCount = 1
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		if n == 2 {
			close(secondAnalyzeStarted)
			<-r.Context().Done()
			close(secondAnalyzeCancelled)
		}
		http.Error(w, "cancelled", http.StatusRequestTimeout)
	}))
	defer analyzer.Close()

	mgr, c := newLeaseTestManager(t, leaseDB, analyzer, store, provider)
	mgr.rt.SetFinalizationGrace(15 * time.Millisecond)
	c.mu.Lock()
	c.history = []orchestrator.Message{{Role: "user", Content: "Segreto Mario Rossi"}}
	c.mu.Unlock()

	turnDone := make(chan string, 1)
	if err := c.startAcceptedTurn(testAuthContext(), "Contatta Alice Bianchi", turnOptions{
		anonymize: true,
		finish: func(_, _, terminalType string) {
			turnDone <- terminalType
		},
	}); err != nil {
		t.Fatalf("startAcceptedTurn() error = %v", err)
	}

	select {
	case <-secondAnalyzeStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("second analyzer call was never reached")
	}

	mgr.invalidateParent(c)
	c.mu.Lock()
	postInvalidationRevision := c.privacyRevision
	c.mu.Unlock()

	select {
	case <-secondAnalyzeCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("second analyzer context was not cancelled on invalidateParent")
	}

	var finishedTurnID string
	select {
	case finishedTurnID = <-leaseDB.finishCh:
	case <-time.After(2 * time.Second):
		t.Fatal("durable terminal was not persisted")
	}

	select {
	case <-turnDone:
	case <-time.After(2 * time.Second):
		t.Fatal("turn goroutine did not finish")
	}

	provider.mu.Lock()
	if provider.calls != 0 {
		provider.mu.Unlock()
		t.Fatalf("provider calls = %d, want 0", provider.calls)
	}
	provider.mu.Unlock()

	committed, err := store.Recover(context.Background(), pii.Scope{
		ProjectID:   c.projectID,
		WorkspaceID: c.workspaceID,
		ChatID:      c.chatID,
	}, "")
	if err != nil {
		t.Fatalf("store.Recover() error = %v", err)
	}
	if committed.Revision <= 0 || committed.Dictionary["[FULLNAME_1]"] != "Mario Rossi" {
		t.Fatalf("unexpected committed snapshot = %+v", committed)
	}

	leaseDB.mu.Lock()
	row := leaseDB.journal[finishedTurnID]
	if row == nil {
		leaseDB.mu.Unlock()
		t.Fatalf("missing journal row for %s", finishedTurnID)
	}
	finishCount := row.finishCount
	status := row.status
	terminalEventType := row.terminalEventType
	completionJSON := append([]byte(nil), row.completionJSON...)
	terminalPayload := append([]byte(nil), row.terminalPayload...)
	leaseDB.mu.Unlock()

	if finishCount != 1 {
		t.Fatalf("journal finishCount = %d, want 1", finishCount)
	}
	if status != "cancelled" || terminalEventType != orchestrator.EventTurnCancelled {
		t.Fatalf("journal status=%q event=%q, want cancelled / %s", status, terminalEventType, orchestrator.EventTurnCancelled)
	}

	for _, forbidden := range []string{"Mario Rossi", "Alice Bianchi", "Segreto", "Contatta"} {
		if strings.Contains(string(completionJSON), forbidden) {
			t.Fatalf("raw input %q leaked in completion payload: %s", forbidden, string(completionJSON))
		}
		if strings.Contains(string(terminalPayload), forbidden) {
			t.Fatalf("raw input %q leaked in terminal payload: %s", forbidden, string(terminalPayload))
		}
	}

	var completion completions.Record
	if err := json.Unmarshal(completionJSON, &completion); err != nil {
		t.Fatalf("json.Unmarshal(completionJSON) error = %v", err)
	}
	if !completion.Anonymize || completion.DictionaryRevision != committed.Revision {
		t.Fatalf("completion anonymize=%v dictionary_revision=%d, want true / %d", completion.Anonymize, completion.DictionaryRevision, committed.Revision)
	}

	var persistedEvent struct {
		EventType string         `json:"event_type"`
		Data      map[string]any `json:"data"`
	}
	if err := json.Unmarshal(terminalPayload, &persistedEvent); err != nil {
		t.Fatalf("json.Unmarshal(terminalPayload) error = %v", err)
	}
	if persistedEvent.EventType != orchestrator.EventTurnCancelled {
		t.Fatalf("persisted event_type = %q, want %s", persistedEvent.EventType, orchestrator.EventTurnCancelled)
	}
	if persistedEvent.Data["anonymize"] != true {
		t.Fatalf("persisted anonymize = %v, want true", persistedEvent.Data["anonymize"])
	}
	gotRev, ok := persistedEvent.Data["dictionary_revision"].(float64)
	if !ok || int64(gotRev) != committed.Revision {
		t.Fatalf("persisted dictionary_revision = %v, want %d", persistedEvent.Data["dictionary_revision"], committed.Revision)
	}
	if _, hasDelta := persistedEvent.Data["dictionary_delta"]; hasDelta {
		t.Fatalf("persisted terminal payload contains dictionary_delta: %+v", persistedEvent.Data)
	}

	c.mu.Lock()
	invalidated := c.invalidated
	chatPrivacyTurn := c.privacyTurn
	chatPrivacyRevision := c.privacyRevision
	c.mu.Unlock()
	if !invalidated {
		t.Fatal("chat invalidated = false, want true")
	}
	if chatPrivacyTurn != nil || chatPrivacyRevision != postInvalidationRevision {
		t.Fatalf("invalidated chat privacy state mutated: turn=%v revision=%d (want %d)", chatPrivacyTurn, chatPrivacyRevision, postInvalidationRevision)
	}
	if replay := c.Replay(0); len(replay) != 0 {
		t.Fatalf("invalidated chat replay len = %d, want 0", len(replay))
	}
}

type agentDoneAllocatingProvider struct {
	mu           sync.Mutex
	calls        int
	messagesSeen [][]orchestrator.Message
}

func (p *agentDoneAllocatingProvider) Chat(_ context.Context, _ string, messages []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	copied := make([]orchestrator.Message, len(messages))
	copy(copied, messages)
	p.messagesSeen = append(p.messagesSeen, copied)
	return orchestrator.ProviderResponse{
		Model:   "Alice Bianchi",
		Message: orchestrator.AssistantMessage{Role: "assistant", Content: "Ciao [FULLNAME_1]!"},
	}, nil
}

func TestAnonymizedTurnAgentDoneAllocationPersistsFinalRevisionAndDelta(t *testing.T) {
	leaseDB := newSimulatedLeaseDB(200 * time.Millisecond)
	store := &leaseCheckedPrivacyStore{db: leaseDB, inner: newChatPrivacyStore()}
	provider := &agentDoneAllocatingProvider{}

	analyzer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatPrivacyAnalyzerRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		resp := chatPrivacyAnalyzerResponse{DictionaryDelta: map[string]string{}}
		text := req.Text
		if strings.Contains(text, "Mario Rossi") {
			text = strings.ReplaceAll(text, "Mario Rossi", "[FULLNAME_1]")
			if _, ok := req.Dictionary["[FULLNAME_1]"]; !ok {
				resp.DictionaryDelta["[FULLNAME_1]"] = "Mario Rossi"
			}
		}
		if strings.Contains(text, "Alice Bianchi") {
			text = strings.ReplaceAll(text, "Alice Bianchi", "[FULLNAME_2]")
			if _, ok := req.Dictionary["[FULLNAME_2]"]; !ok {
				resp.DictionaryDelta["[FULLNAME_2]"] = "Alice Bianchi"
			}
		}
		resp.Results = append(resp.Results, struct {
			InputID        string `json:"input_id"`
			AnonymizedText string `json:"anonymized_text"`
			Statistics     struct {
				PlaceholderCount int `json:"placeholder_count"`
			} `json:"statistics"`
		}{InputID: "text", AnonymizedText: text})
		resp.Results[0].Statistics.PlaceholderCount = len(resp.DictionaryDelta)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer analyzer.Close()

	_, c := newLeaseTestManager(t, leaseDB, analyzer, store, provider)
	if err := c.StartAnonymizedTurn(testAuthContext(), "Segreto Mario Rossi", nil, nil); err != nil {
		t.Fatalf("StartAnonymizedTurn() error = %v", err)
	}

	var finishedTurnID string
	select {
	case finishedTurnID = <-leaseDB.finishCh:
	case <-time.After(2 * time.Second):
		t.Fatal("durable terminal was not persisted")
	}

	deadline := time.Now().Add(2 * time.Second)
	for c.TurnInProgress() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if c.TurnInProgress() {
		t.Fatal("turn did not finish")
	}

	provider.mu.Lock()
	if provider.calls != 1 {
		provider.mu.Unlock()
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
	provider.mu.Unlock()

	committed, err := store.Recover(context.Background(), pii.Scope{
		ProjectID:   c.projectID,
		WorkspaceID: c.workspaceID,
		ChatID:      c.chatID,
	}, "")
	if err != nil {
		t.Fatalf("store.Recover() error = %v", err)
	}
	if committed.Revision < 2 {
		t.Fatalf("committed.Revision = %d, want >= 2 after agent.done allocation", committed.Revision)
	}
	if committed.Dictionary["[FULLNAME_1]"] != "Mario Rossi" || committed.Dictionary["[FULLNAME_2]"] != "Alice Bianchi" {
		t.Fatalf("unexpected committed dictionary = %+v (rev=%d)", committed.Dictionary, committed.Revision)
	}

	leaseDB.mu.Lock()
	row := leaseDB.journal[finishedTurnID]
	if row == nil {
		leaseDB.mu.Unlock()
		t.Fatalf("missing journal row for %s", finishedTurnID)
	}
	completionJSON := append([]byte(nil), row.completionJSON...)
	terminalPayload := append([]byte(nil), row.terminalPayload...)
	leaseDB.mu.Unlock()

	for _, forbidden := range []string{"Mario Rossi", "Alice Bianchi"} {
		if strings.Contains(string(completionJSON), forbidden) {
			t.Fatalf("raw PII %q leaked in completion payload: %s", forbidden, string(completionJSON))
		}
		if strings.Contains(string(terminalPayload), forbidden) {
			t.Fatalf("raw PII %q leaked in terminal payload: %s", forbidden, string(terminalPayload))
		}
	}

	var completion completions.Record
	if err := json.Unmarshal(completionJSON, &completion); err != nil {
		t.Fatalf("json.Unmarshal(completionJSON) error = %v", err)
	}
	if !completion.Anonymize || completion.DictionaryRevision != committed.Revision {
		t.Fatalf("completion anonymize=%v dictionary_revision=%d, want true / %d", completion.Anonymize, completion.DictionaryRevision, committed.Revision)
	}

	var persistedEvent struct {
		EventType string         `json:"event_type"`
		Data      map[string]any `json:"data"`
	}
	if err := json.Unmarshal(terminalPayload, &persistedEvent); err != nil {
		t.Fatalf("json.Unmarshal(terminalPayload) error = %v", err)
	}
	if persistedEvent.EventType != orchestrator.EventTurnCompleted {
		t.Fatalf("persisted event_type = %q, want %s", persistedEvent.EventType, orchestrator.EventTurnCompleted)
	}
	if persistedEvent.Data["anonymize"] != true {
		t.Fatalf("persisted anonymize = %v, want true", persistedEvent.Data["anonymize"])
	}
	gotPersistedRev, ok := persistedEvent.Data["dictionary_revision"].(float64)
	if !ok || int64(gotPersistedRev) != committed.Revision {
		t.Fatalf("persisted dictionary_revision = %v, want %d", persistedEvent.Data["dictionary_revision"], committed.Revision)
	}
	if _, hasDelta := persistedEvent.Data["dictionary_delta"]; hasDelta {
		t.Fatalf("persisted terminal payload contains dictionary_delta: %+v", persistedEvent.Data)
	}

	replay := c.Replay(0)
	var agentDoneFound, terminalFound bool
	for _, ev := range replay {
		raw, _ := json.Marshal(ev)
		for _, forbidden := range []string{"Mario Rossi", "Alice Bianchi"} {
			if strings.Contains(string(raw), forbidden) && ev.Type != orchestrator.EventTurnDictionaryDelta && ev.Type != orchestrator.EventTurnCompleted {
				t.Fatalf("raw PII %q leaked in replayed event %s: %s", forbidden, ev.Type, string(raw))
			}
		}
		if ev.Type == orchestrator.EventAgentDone {
			agentDoneFound = true
			if model, _ := ev.Payload["model"].(string); !strings.Contains(model, "[FULLNAME_2]") {
				t.Fatalf("agent.done model = %q, want [FULLNAME_2]", model)
			}
		}
		if ev.Type == orchestrator.EventTurnCompleted {
			terminalFound = true
			if ev.Payload["anonymize"] != true {
				t.Fatalf("wire terminal anonymize = %v, want true", ev.Payload["anonymize"])
			}
			if gotRev, ok := ev.Payload["dictionary_revision"].(int64); !ok || gotRev != committed.Revision {
				t.Fatalf("wire terminal dictionary_revision = %v (%T), want %d", ev.Payload["dictionary_revision"], ev.Payload["dictionary_revision"], committed.Revision)
			}
			delta, ok := ev.Payload["dictionary_delta"].(map[string]string)
			if !ok {
				t.Fatalf("wire terminal dictionary_delta = %T, want map[string]string", ev.Payload["dictionary_delta"])
			}
			if delta["[FULLNAME_1]"] != "Mario Rossi" || delta["[FULLNAME_2]"] != "Alice Bianchi" {
				t.Fatalf("wire terminal dictionary_delta = %+v, want both mappings", delta)
			}
		}
	}
	if !agentDoneFound || !terminalFound {
		t.Fatalf("missing expected events: agentDone=%v terminal=%v", agentDoneFound, terminalFound)
	}
}
