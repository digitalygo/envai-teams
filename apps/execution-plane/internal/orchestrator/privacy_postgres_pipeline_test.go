package orchestrator_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/trace"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

type pipelineResolver struct {
	team orchestrator.TeamDefinition
}

func (r *pipelineResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	return r.team, nil
}

func (r *pipelineResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	return "model_test", nil
}

func (r *pipelineResolver) ResolveMemberModel(context.Context, orchestrator.AgentDefinition, string) (string, error) {
	return "model_test", nil
}

func (r *pipelineResolver) ModelContextWindow(context.Context, string) (int, error) {
	return 128000, nil
}

type pipelineProvider struct {
	mu       sync.Mutex
	calls    int
	messages [][]orchestrator.Message
	response orchestrator.ProviderResponse
	onCall   func(context.Context)
}

func (p *pipelineProvider) Chat(ctx context.Context, _ string, messages []orchestrator.Message, _ []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	p.mu.Lock()
	p.calls++
	p.messages = append(p.messages, append([]orchestrator.Message(nil), messages...))
	onCall := p.onCall
	p.mu.Unlock()
	if onCall != nil {
		onCall(ctx)
	}
	return p.response, nil
}

func (p *pipelineProvider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *pipelineProvider) captured() [][]orchestrator.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([][]orchestrator.Message, len(p.messages))
	for i, messages := range p.messages {
		out[i] = append([]orchestrator.Message(nil), messages...)
	}
	return out
}

type pipelineAnalyzer struct {
	mu     sync.Mutex
	calls  int
	fail   bool
	texts  []string
	pinned bool
}

func (a *pipelineAnalyzer) IsPinned() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.pinned }

func (a *pipelineAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	a.mu.Lock()
	a.calls++
	a.texts = append(a.texts, text)
	fail := a.fail
	a.mu.Unlock()
	if fail {
		return "", nil, errors.New("analyzer must not be called")
	}
	delta := map[string]string{}
	for key, value := range dictionary {
		if strings.Contains(text, value) {
			text = strings.ReplaceAll(text, value, key)
		}
	}
	for _, replacement := range []struct {
		original string
		label    string
	}{
		{original: "alice@example.test", label: "EMAIL"},
		{original: "bob@example.test", label: "EMAIL"},
		{original: "carol@example.test", label: "EMAIL"},
		{original: "Alice Researcher", label: "FULLNAME"},
		{original: "Bob Builder", label: "FULLNAME"},
		{original: "Rome", label: "CITY"},
	} {
		if !strings.Contains(text, replacement.original) {
			continue
		}
		token := pipelineFindToken(dictionary, delta, replacement.original)
		if token == "" {
			token = pipelineNextToken(dictionary, delta, replacement.label)
			delta[token] = replacement.original
		}
		text = strings.ReplaceAll(text, replacement.original, token)
	}
	return text, delta, nil
}

func (a *pipelineAnalyzer) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

func pipelineFindToken(dictionary, delta map[string]string, original string) string {
	for key, value := range dictionary {
		if value == original {
			return key
		}
	}
	for key, value := range delta {
		if value == original {
			return key
		}
	}
	return ""
}

func pipelineNextToken(dictionary, delta map[string]string, label string) string {
	maximum := 0
	consider := func(key string) {
		prefix := "[" + label + "_"
		if !strings.HasPrefix(key, prefix) || !strings.HasSuffix(key, "]") {
			return
		}
		index, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(key, prefix), "]"))
		if err == nil && index > maximum {
			maximum = index
		}
	}
	for key := range dictionary {
		consider(key)
	}
	for key := range delta {
		consider(key)
	}
	return fmt.Sprintf("[%s_%d]", label, maximum+1)
}

type pipelineFixture struct {
	pool      *pgxpool.Pool
	journal   *completions.Journal
	service   *pii.Service
	analyzer  *pipelineAnalyzer
	resolver  *pipelineResolver
	project   string
	apiKey    string
	workspace string
	team      string
	chat      string
	scope     pii.Scope
}

func pipelineKeyring(t *testing.T) *pii.Keyring {
	t.Helper()
	encoded := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	keyring, err := pii.NewKeyring("test-key", encoded)
	if err != nil {
		t.Fatal(err)
	}
	return keyring
}

func newPipelineFixture(t *testing.T) *pipelineFixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for PostgreSQL PII pipeline integration")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var scopesTable, turnsTable *string
	if err = pool.QueryRow(ctx, `SELECT to_regclass('public.pii_dictionary_scopes'),to_regclass('public.pii_dictionary_turns')`).Scan(&scopesTable, &turnsTable); err != nil {
		t.Fatal(err)
	}
	if scopesTable == nil || turnsTable == nil {
		t.Skip("PII dictionary migration is not applied")
	}
	fixture := &pipelineFixture{pool: pool}
	companyID := usage.ID("com_")
	signingKeyID := usage.ID("sig_")
	fixture.project = usage.ID("prj_")
	fixture.apiKey = usage.ID("key_")
	fixture.workspace = usage.ID("wsp_")
	agent := usage.ID("agt_")
	fixture.team = usage.ID("team_")
	fixture.chat = usage.ID("cht_")
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies(id,name,created_at,updated_at) VALUES($1,'pipeline fixture',clock_timestamp(),clock_timestamp())`, []any{companyID}},
		{`INSERT INTO projects(id,company_id,name,created_at,updated_at) VALUES($1,$2,'pipeline fixture',clock_timestamp(),clock_timestamp())`, []any{fixture.project, companyID}},
		{`INSERT INTO api_keys(id,project_id,name,token_hash,kid,created_at,updated_at) VALUES($1,$2,'pipeline fixture',repeat('a',64),$3,clock_timestamp(),clock_timestamp())`, []any{fixture.apiKey, fixture.project, signingKeyID}},
		{`INSERT INTO workspaces(id,project_id,name) VALUES($1,$2,'pipeline fixture')`, []any{fixture.workspace, fixture.project}},
		{`INSERT INTO agent_definitions(id,project_id,name,system_prompt,mode) VALUES($1,$2,'pipeline fixture','fixture','orchestrator')`, []any{agent, fixture.project}},
		{`INSERT INTO teams(id,project_id,name,orchestrator_id) VALUES($1,$2,'pipeline fixture',$3)`, []any{fixture.team, fixture.project, agent}},
		{`INSERT INTO chats(id,workspace_id,project_id,team_id) VALUES($1,$2,$3,$4)`, []any{fixture.chat, fixture.workspace, fixture.project, fixture.team}},
	} {
		if _, err = pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `UPDATE execution_turn_journal SET status='cancelled' WHERE project_id=$1 AND status='running'`, fixture.project)
	})
	spool, err := usage.NewSpool(testredis.Options(t), usage.ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(spool.Close)
	store, err := pii.NewPostgresStore(pool, pipelineKeyring(t), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	fixture.analyzer = &pipelineAnalyzer{}
	fixture.service, err = pii.NewService(fixture.analyzer, store)
	if err != nil {
		t.Fatal(err)
	}
	fixture.journal = &completions.Journal{DB: pool, Spool: spool}
	fixture.scope = pii.Scope{ProjectID: fixture.project, WorkspaceID: fixture.workspace, ChatID: fixture.chat}
	fixture.resolver = &pipelineResolver{team: orchestrator.TeamDefinition{
		ID:   fixture.team,
		Name: "pipeline fixture",
		Orchestrator: orchestrator.AgentDefinition{
			ID:   agent,
			Name: "pipeline fixture",
			Mode: orchestrator.ModePrimary,
		},
	}}
	return fixture
}

func pipelineWaitEvent(t *testing.T, current *chat.Chat, eventType string) orchestrator.Event {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		for _, event := range current.Replay(0) {
			if event.Type == eventType {
				return event
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("event %q never appeared", eventType)
	return orchestrator.Event{}
}

func pipelineAssertNoRaw(t *testing.T, label, value string, raw []string) {
	t.Helper()
	for _, original := range raw {
		if strings.Contains(value, original) {
			t.Fatalf("%s contains raw dictionary value %q: %s", label, original, value)
		}
	}
}

func pipelineAssertNoCiphertext(t *testing.T, label, value string) {
	t.Helper()
	if strings.Contains(value, `"envelope"`) || strings.Contains(value, `"ciphertext"`) {
		t.Fatalf("%s carries an encrypted dictionary envelope: %s", label, value)
	}
}

func pipelineEqualMap(left, right map[string]string) bool {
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

func pipelineCapturedContains(captured [][]orchestrator.Message, value string) bool {
	for _, messages := range captured {
		for _, message := range messages {
			if strings.Contains(message.Content, value) {
				return true
			}
		}
	}
	return false
}

func TestProtectedChatPostgresPipelineKeepsMetadataArtifactsFreeOfRawDictionary(t *testing.T) {
	fixture := newPipelineFixture(t)
	ctx := context.Background()
	raw := []string{"alice@example.test", "Alice Researcher", "Rome"}
	tracer := trace.NewAsyncWriter(trace.NewPGWriter(fixture.pool), trace.AsyncConfig{QueueSize: 128, FlushInterval: 5 * time.Millisecond, BatchSize: 64, WriteTimeout: 2 * time.Second})
	provider := &pipelineProvider{response: orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "Reply for alice@example.test"}, PromptTokens: 11, CompletionTokens: 7, Model: "model_test"}}
	runtime := orchestrator.NewRuntime(fixture.resolver, provider, subagent.Config{SubagentDepth: 1})
	runtime.SetJournal(fixture.journal)
	runtime.SetPIIService(fixture.service)
	manager := chat.NewManager(runtime, fixture.resolver, chat.Config{PIIService: fixture.service, Trace: tracer, MaxBufferedEvents: 64, HeartbeatInterval: time.Hour})
	defer manager.Close()
	current, err := manager.GetOrCreate(ctx, fixture.project, fixture.workspace, fixture.chat)
	if err != nil {
		t.Fatal(err)
	}
	var spoolMu sync.Mutex
	var spoolEntry []byte
	var spoolErr error
	provider.onCall = func(callContext context.Context) {
		entry, entryErr := fixture.journal.Spool.Entry(callContext, "turn_"+current.TurnID())
		spoolMu.Lock()
		spoolEntry = append([]byte(nil), entry...)
		spoolErr = entryErr
		spoolMu.Unlock()
	}
	authCtx := auth.WithIdentity(ctx, auth.Identity{ProjectID: fixture.project, KeyID: fixture.apiKey})
	if err = current.StartAnonymizedTurn(authCtx, "Please contact alice@example.test and Alice Researcher in Rome.", nil, nil); err != nil {
		t.Fatal(err)
	}
	turnID := current.TurnID()
	terminal := pipelineWaitEvent(t, current, orchestrator.EventTurnCompleted)
	manager.Close()

	if provider.count() != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.count())
	}
	for callIndex, messages := range provider.captured() {
		for _, message := range messages {
			pipelineAssertNoRaw(t, fmt.Sprintf("provider call %d message", callIndex), message.Content, raw)
		}
	}
	captured := provider.captured()
	if !pipelineCapturedContains(captured, "[EMAIL_1]") || !pipelineCapturedContains(captured, "[FULLNAME_1]") || !pipelineCapturedContains(captured, "[CITY_1]") {
		t.Fatalf("provider did not receive the protected prompt: %+v", captured)
	}

	spoolMu.Lock()
	snapshot := append([]byte(nil), spoolEntry...)
	snapshotErr := spoolErr
	spoolMu.Unlock()
	if snapshotErr != nil || len(snapshot) == 0 {
		t.Fatalf("missing spool reservation during provider call: %s error=%v", snapshot, snapshotErr)
	}
	pipelineAssertNoRaw(t, "spool reservation", string(snapshot), raw)
	pipelineAssertNoCiphertext(t, "spool reservation", string(snapshot))
	var reservation completions.Terminal
	if err = json.Unmarshal(snapshot, &reservation); err != nil {
		t.Fatal(err)
	}
	if !reservation.Record.Anonymize {
		t.Fatalf("spool reservation lost the privacy flag: %s", snapshot)
	}

	var status string
	var completionPayload, terminalPayload []byte
	if err = fixture.pool.QueryRow(ctx, `SELECT status,completion_payload,terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, turnID).Scan(&status, &completionPayload, &terminalPayload); err != nil {
		t.Fatal(err)
	}
	if status != "completed" {
		t.Fatalf("journal status = %q, want completed", status)
	}
	pipelineAssertNoRaw(t, "journal completion payload", string(completionPayload), raw)
	pipelineAssertNoRaw(t, "journal terminal payload", string(terminalPayload), raw)
	pipelineAssertNoCiphertext(t, "journal completion payload", string(completionPayload))
	pipelineAssertNoCiphertext(t, "journal terminal payload", string(terminalPayload))
	var journalRecord completions.Record
	if err = json.Unmarshal(completionPayload, &journalRecord); err != nil {
		t.Fatal(err)
	}
	if !journalRecord.Anonymize || journalRecord.DictionaryRevision < 2 {
		t.Fatalf("journal completion record privacy metadata = %+v", journalRecord)
	}
	var terminalSnapshot struct {
		Type string         `json:"event_type"`
		Data map[string]any `json:"data"`
	}
	if err = json.Unmarshal(terminalPayload, &terminalSnapshot); err != nil {
		t.Fatal(err)
	}
	revision, revisionOK := terminalSnapshot.Data["dictionary_revision"].(float64)
	if terminalSnapshot.Type != orchestrator.EventTurnCompleted || terminalSnapshot.Data["anonymize"] != true || !revisionOK || int64(revision) != journalRecord.DictionaryRevision {
		t.Fatalf("journal terminal metadata = %+v", terminalSnapshot)
	}
	if _, exists := terminalSnapshot.Data["dictionary_delta"]; exists {
		t.Fatalf("journal terminal payload carries a dictionary: %s", terminalPayload)
	}

	var completionJSON string
	if err = fixture.pool.QueryRow(ctx, `SELECT to_jsonb(c)::text FROM completions c WHERE id=$1`, turnID).Scan(&completionJSON); err != nil {
		t.Fatal(err)
	}
	pipelineAssertNoRaw(t, "completion row", completionJSON, raw)
	pipelineAssertNoCiphertext(t, "completion row", completionJSON)

	var scopeEnvelope, turnEnvelope string
	if err = fixture.pool.QueryRow(ctx, `SELECT envelope FROM pii_dictionary_scopes WHERE chat_id=$1`, fixture.chat).Scan(&scopeEnvelope); err != nil {
		t.Fatal(err)
	}
	if err = fixture.pool.QueryRow(ctx, `SELECT envelope FROM pii_dictionary_turns WHERE turn_id=$1`, turnID).Scan(&turnEnvelope); err != nil {
		t.Fatal(err)
	}
	pipelineAssertNoRaw(t, "scope envelope", scopeEnvelope, raw)
	pipelineAssertNoRaw(t, "turn envelope", turnEnvelope, raw)
	recovered, err := fixture.service.Recover(ctx, fixture.scope, turnID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Revision != journalRecord.DictionaryRevision || len(recovered.Dictionary) != 3 || len(recovered.Delta) != 3 {
		t.Fatalf("recovered snapshot = %+v", recovered)
	}

	wireDelta, ok := terminal.Payload["dictionary_delta"].(map[string]string)
	if !ok || wireDelta["[EMAIL_1]"] != "alice@example.test" || wireDelta["[FULLNAME_1]"] != "Alice Researcher" || wireDelta["[CITY_1]"] != "Rome" {
		t.Fatalf("live terminal dictionary delta = %+v", terminal.Payload["dictionary_delta"])
	}

	rows, err := fixture.pool.Query(ctx, `SELECT type,data::text FROM chat_events WHERE chat_id=$1 ORDER BY seq`, fixture.chat)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	traced := 0
	sawTerminal := false
	for rows.Next() {
		var eventType, data string
		if err = rows.Scan(&eventType, &data); err != nil {
			t.Fatal(err)
		}
		traced++
		if eventType == orchestrator.EventTurnCompleted {
			sawTerminal = true
		}
		pipelineAssertNoRaw(t, "trace data", data, raw)
		pipelineAssertNoCiphertext(t, "trace data", data)
		if strings.Contains(data, "dictionary_delta") {
			t.Fatalf("trace data carries a dictionary: %s", data)
		}
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if traced == 0 || !sawTerminal {
		t.Fatalf("trace rows = %d, terminal=%v", traced, sawTerminal)
	}
}

func TestProtectedExpiredClaimRecoversFailedTerminalFromEncryptedDictionary(t *testing.T) {
	fixture := newPipelineFixture(t)
	ctx := context.Background()
	request := orchestrator.CompletionRequest{ProtocolVersion: 3, ProjectID: fixture.project, APIKeyID: fixture.apiKey, WorkspaceID: fixture.workspace, ChatID: fixture.chat, TeamID: fixture.team, CompletionID: usage.ID("cmpl_"), Anonymize: true}
	firstProvider := &pipelineProvider{response: orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "must not run"}}}
	firstRuntime := orchestrator.NewRuntime(fixture.resolver, firstProvider, subagent.Config{SubagentDepth: 1})
	firstRuntime.SetJournal(fixture.journal)
	firstRuntime.SetPIIService(fixture.service)
	claim, err := firstRuntime.AcceptTurn(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := fixture.service.Begin(ctx, fixture.scope, pii.Claim{TurnID: request.CompletionID, APIKeyID: fixture.apiKey, Token: claim.Token, Fence: claim.Fence}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = turn.Text(ctx, "alice@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err = turn.Text(ctx, "bob@example.test"); err != nil {
		t.Fatal(err)
	}
	expected := turn.Snapshot()
	if len(expected.Delta) != 2 || expected.Delta["[EMAIL_1]"] != "alice@example.test" || expected.Delta["[EMAIL_2]"] != "bob@example.test" {
		t.Fatalf("turn delta = %+v", expected.Delta)
	}
	if _, err = fixture.pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, request.CompletionID); err != nil {
		t.Fatal(err)
	}
	entry, err := fixture.journal.Spool.Entry(ctx, "turn_"+request.CompletionID)
	if err != nil || len(entry) == 0 {
		t.Fatalf("missing interrupted spool reservation: %s error=%v", entry, err)
	}
	pipelineAssertNoRaw(t, "interrupted spool reservation", string(entry), []string{"alice@example.test", "bob@example.test"})
	pipelineAssertNoCiphertext(t, "interrupted spool reservation", string(entry))

	failingAnalyzer := &pipelineAnalyzer{fail: true}
	secondStore, err := pii.NewPostgresStore(fixture.pool, pipelineKeyring(t), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	secondService, err := pii.NewService(failingAnalyzer, secondStore)
	if err != nil {
		t.Fatal(err)
	}
	secondProvider := &pipelineProvider{response: orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "must not run"}}}
	secondRuntime := orchestrator.NewRuntime(fixture.resolver, secondProvider, subagent.Config{SubagentDepth: 1})
	secondRuntime.SetJournal(fixture.journal)
	secondRuntime.SetPIIService(secondService)

	event, err := secondRuntime.RecoverTerminal(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if event.Type != orchestrator.EventTurnFailed || event.Payload["code"] != "owner_lease_expired" || event.Payload["anonymize"] != true {
		t.Fatalf("recovered terminal = %+v", event)
	}
	if event.Payload["dictionary_revision"] != expected.Revision {
		t.Fatalf("recovered revision = %v, want %d", event.Payload["dictionary_revision"], expected.Revision)
	}
	recoveredDelta, ok := event.Payload["dictionary_delta"].(map[string]string)
	if !ok || !pipelineEqualMap(recoveredDelta, expected.Delta) {
		t.Fatalf("recovered delta = %+v, want %+v", event.Payload["dictionary_delta"], expected.Delta)
	}
	if firstProvider.count() != 0 || secondProvider.count() != 0 || failingAnalyzer.count() != 0 {
		t.Fatalf("provider/analyzer replay: first=%d second=%d analyzer=%d", firstProvider.count(), secondProvider.count(), failingAnalyzer.count())
	}

	terminalSnapshot, err := fixture.journal.TerminalSnapshot(ctx, request.CompletionID, fixture.project, fixture.apiKey, fixture.workspace, fixture.chat, fixture.team)
	if err != nil {
		t.Fatal(err)
	}
	pipelineAssertNoRaw(t, "recovered journal terminal", string(terminalSnapshot), []string{"alice@example.test", "bob@example.test"})
	pipelineAssertNoCiphertext(t, "recovered journal terminal", string(terminalSnapshot))
	if strings.Contains(string(terminalSnapshot), "dictionary_delta") {
		t.Fatalf("recovered journal terminal carries a dictionary: %s", terminalSnapshot)
	}
	var terminalMetadata struct {
		Type string         `json:"event_type"`
		Data map[string]any `json:"data"`
	}
	if err = json.Unmarshal(terminalSnapshot, &terminalMetadata); err != nil {
		t.Fatal(err)
	}
	recoveredRevision, recoveredRevisionOK := terminalMetadata.Data["dictionary_revision"].(float64)
	if terminalMetadata.Type != orchestrator.EventTurnFailed || terminalMetadata.Data["anonymize"] != true || !recoveredRevisionOK || int64(recoveredRevision) != expected.Revision || terminalMetadata.Data["code"] != "owner_lease_expired" {
		t.Fatalf("recovered journal metadata = %+v", terminalMetadata)
	}

	var completionStatus string
	if err = fixture.pool.QueryRow(ctx, `SELECT status FROM completions WHERE id=$1`, request.CompletionID).Scan(&completionStatus); err != nil || completionStatus != completions.StatusFailed {
		t.Fatalf("completion status = %q error=%v", completionStatus, err)
	}

	again, err := secondRuntime.RecoverTerminal(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != event.ID || again.Type != event.Type {
		t.Fatalf("second recovery = %+v, first = %+v", again, event)
	}
	after, err := fixture.journal.TerminalSnapshot(ctx, request.CompletionID, fixture.project, fixture.apiKey, fixture.workspace, fixture.chat, fixture.team)
	if err != nil || string(after) != string(terminalSnapshot) {
		t.Fatalf("terminal snapshot changed: %s error=%v", after, err)
	}
	entry, err = fixture.journal.Spool.Entry(ctx, "turn_"+request.CompletionID)
	if err != nil || len(entry) != 0 {
		t.Fatalf("spool reservation not cleaned after recovery: %s error=%v", entry, err)
	}
	if secondProvider.count() != 0 || failingAnalyzer.count() != 0 {
		t.Fatal("recovery repeated provider or analyzer work")
	}
}

func TestProtectedPreflightBeforeBeginRecoversEmptyDictionaryTerminal(t *testing.T) {
	fixture := newPipelineFixture(t)
	ctx := context.Background()
	request := orchestrator.CompletionRequest{ProtocolVersion: 3, ProjectID: fixture.project, APIKeyID: fixture.apiKey, WorkspaceID: fixture.workspace, ChatID: fixture.chat, TeamID: fixture.team, CompletionID: usage.ID("cmpl_"), Anonymize: true}
	firstProvider := &pipelineProvider{response: orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "must not run"}}}
	firstRuntime := orchestrator.NewRuntime(fixture.resolver, firstProvider, subagent.Config{SubagentDepth: 1})
	firstRuntime.SetJournal(fixture.journal)
	firstRuntime.SetPIIService(fixture.service)
	if _, err := firstRuntime.AcceptTurn(ctx, request); err != nil {
		t.Fatal(err)
	}

	var dictionaryTurns, dictionaryScopes int64
	if err := fixture.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pii_dictionary_turns WHERE turn_id=$1),(SELECT count(*) FROM pii_dictionary_scopes WHERE chat_id=$2)`, request.CompletionID, fixture.chat).Scan(&dictionaryTurns, &dictionaryScopes); err != nil {
		t.Fatal(err)
	}
	if dictionaryTurns != 0 || dictionaryScopes != 0 {
		t.Fatalf("dictionary rows before recovery: turns=%d scopes=%d", dictionaryTurns, dictionaryScopes)
	}
	var completionPayload []byte
	if err := fixture.pool.QueryRow(ctx, `SELECT completion_payload FROM execution_turn_journal WHERE turn_id=$1`, request.CompletionID).Scan(&completionPayload); err != nil {
		t.Fatal(err)
	}
	var record completions.Record
	if err := json.Unmarshal(completionPayload, &record); err != nil {
		t.Fatal(err)
	}
	if !record.Anonymize || record.DictionaryRevision != 0 {
		t.Fatalf("admission record privacy metadata = %+v", record)
	}
	if _, err := fixture.pool.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, request.CompletionID); err != nil {
		t.Fatal(err)
	}

	failingAnalyzer := &pipelineAnalyzer{fail: true}
	secondStore, err := pii.NewPostgresStore(fixture.pool, pipelineKeyring(t), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	secondService, err := pii.NewService(failingAnalyzer, secondStore)
	if err != nil {
		t.Fatal(err)
	}
	secondProvider := &pipelineProvider{response: orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "must not run"}}}
	secondRuntime := orchestrator.NewRuntime(fixture.resolver, secondProvider, subagent.Config{SubagentDepth: 1})
	secondRuntime.SetJournal(fixture.journal)
	secondRuntime.SetPIIService(secondService)

	event, err := secondRuntime.RecoverTerminal(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if event.Type != orchestrator.EventTurnFailed || event.Payload["code"] != "owner_lease_expired" || event.Payload["anonymize"] != true {
		t.Fatalf("recovered terminal = %+v", event)
	}
	if event.Payload["dictionary_revision"] != int64(0) {
		t.Fatalf("recovered revision = %v, want 0", event.Payload["dictionary_revision"])
	}
	recoveredDelta, ok := event.Payload["dictionary_delta"].(map[string]string)
	if !ok || len(recoveredDelta) != 0 {
		t.Fatalf("recovered delta = %+v, want empty", event.Payload["dictionary_delta"])
	}
	if firstProvider.count() != 0 || secondProvider.count() != 0 || failingAnalyzer.count() != 0 {
		t.Fatalf("provider/analyzer replay: first=%d second=%d analyzer=%d", firstProvider.count(), secondProvider.count(), failingAnalyzer.count())
	}

	terminalSnapshot, err := fixture.journal.TerminalSnapshot(ctx, request.CompletionID, fixture.project, fixture.apiKey, fixture.workspace, fixture.chat, fixture.team)
	if err != nil {
		t.Fatal(err)
	}
	pipelineAssertNoCiphertext(t, "recovered journal terminal", string(terminalSnapshot))
	if strings.Contains(string(terminalSnapshot), "dictionary_delta") {
		t.Fatalf("recovered journal terminal carries a dictionary: %s", terminalSnapshot)
	}
	var terminalMetadata struct {
		Type string         `json:"event_type"`
		Data map[string]any `json:"data"`
	}
	if err = json.Unmarshal(terminalSnapshot, &terminalMetadata); err != nil {
		t.Fatal(err)
	}
	recoveredRevision, recoveredRevisionOK := terminalMetadata.Data["dictionary_revision"].(float64)
	if terminalMetadata.Type != orchestrator.EventTurnFailed || terminalMetadata.Data["anonymize"] != true || !recoveredRevisionOK || int64(recoveredRevision) != 0 || terminalMetadata.Data["code"] != "owner_lease_expired" {
		t.Fatalf("recovered journal metadata = %+v", terminalMetadata)
	}

	var completionStatus string
	if err = fixture.pool.QueryRow(ctx, `SELECT status FROM completions WHERE id=$1`, request.CompletionID).Scan(&completionStatus); err != nil || completionStatus != completions.StatusFailed {
		t.Fatalf("completion status = %q error=%v", completionStatus, err)
	}
	if err = fixture.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pii_dictionary_turns WHERE turn_id=$1),(SELECT count(*) FROM pii_dictionary_scopes WHERE chat_id=$2)`, request.CompletionID, fixture.chat).Scan(&dictionaryTurns, &dictionaryScopes); err != nil {
		t.Fatal(err)
	}
	if dictionaryTurns != 0 || dictionaryScopes != 0 {
		t.Fatalf("dictionary rows after recovery: turns=%d scopes=%d", dictionaryTurns, dictionaryScopes)
	}
	if _, err = secondService.Recover(ctx, fixture.scope, request.CompletionID); !errors.Is(err, pii.ErrNotFound) {
		t.Fatalf("dictionary recovery = %v, want %v", err, pii.ErrNotFound)
	}

	again, err := secondRuntime.RecoverTerminal(ctx, request)
	if err != nil || again.ID != event.ID || again.Type != event.Type {
		t.Fatalf("second recovery = %+v, first = %+v, error = %v", again, event, err)
	}
	after, err := fixture.journal.TerminalSnapshot(ctx, request.CompletionID, fixture.project, fixture.apiKey, fixture.workspace, fixture.chat, fixture.team)
	if err != nil || string(after) != string(terminalSnapshot) {
		t.Fatalf("terminal snapshot changed: %s error=%v", after, err)
	}
	if firstProvider.count() != 0 || secondProvider.count() != 0 || failingAnalyzer.count() != 0 {
		t.Fatal("recovery repeated provider or analyzer work")
	}
}

func TestProtectedPreparedAttachmentReplayKeepsSeedAndSkipsRawContext(t *testing.T) {
	fixture := newPipelineFixture(t)
	ctx := context.Background()
	provider := &pipelineProvider{response: orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "Attachment read"}, PromptTokens: 5, CompletionTokens: 3, Model: "model_test"}}
	runtime := orchestrator.NewRuntime(fixture.resolver, provider, subagent.Config{SubagentDepth: 1})
	runtime.SetJournal(fixture.journal)
	runtime.SetPIIService(fixture.service)
	manager := chat.NewManager(runtime, fixture.resolver, chat.Config{PIIService: fixture.service, ContextStore: chatcontext.NewStore(fixture.pool), MaxBufferedEvents: 64, HeartbeatInterval: time.Hour})
	defer manager.Close()
	current, err := manager.GetOrCreate(ctx, fixture.project, fixture.workspace, fixture.chat)
	if err != nil {
		t.Fatal(err)
	}
	inputID := usage.ID("cmi_")
	turnID := usage.ID("cmpl_")
	manifest, err := json.Marshal([]map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fixture.pool.Exec(ctx, `INSERT INTO chat_message_inputs(id,project_id,api_key_id,workspace_id,chat_id,idempotency_key,payload_hash,turn_id,message,prepared_input,manifest,retention_days,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$1,repeat('b',64),$6,'Read alice@example.test and seed@example.test','Read alice@example.test and seed@example.test',$7::jsonb,14,clock_timestamp(),clock_timestamp())`, inputID, fixture.project, fixture.apiKey, fixture.workspace, fixture.chat, turnID, manifest); err != nil {
		t.Fatal(err)
	}
	seed := map[string]string{"[EMAIL_9]": "seed@example.test"}
	prepared := &attachments.Prepared{ProjectID: fixture.project, APIKeyID: fixture.apiKey, InputID: inputID, TurnID: turnID, Message: "Read alice@example.test and seed@example.test", Input: "Read alice@example.test and seed@example.test", Anonymize: true}
	authCtx := auth.WithIdentity(ctx, auth.Identity{ProjectID: fixture.project, KeyID: fixture.apiKey})
	if err = current.StartAnonymizedTurn(authCtx, prepared.Message, seed, prepared); err != nil {
		t.Fatal(err)
	}
	pipelineWaitEvent(t, current, orchestrator.EventTurnCompleted)
	if provider.count() != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.count())
	}
	raw := []string{"alice@example.test", "seed@example.test"}
	for callIndex, messages := range provider.captured() {
		for _, message := range messages {
			pipelineAssertNoRaw(t, fmt.Sprintf("attachment provider call %d message", callIndex), message.Content, raw)
		}
	}
	captured := provider.captured()
	if !pipelineCapturedContains(captured, "[EMAIL_9]") || !pipelineCapturedContains(captured, "[EMAIL_10]") {
		t.Fatalf("provider did not receive the seeded protected prompt: %+v", captured)
	}
	if seed["[EMAIL_9]"] != "seed@example.test" || len(seed) != 1 {
		t.Fatalf("seed input was mutated: %+v", seed)
	}
	var acceptedAt time.Time
	if err = fixture.pool.QueryRow(ctx, `SELECT accepted_at FROM chat_message_inputs WHERE id=$1`, inputID).Scan(&acceptedAt); err != nil || acceptedAt.IsZero() {
		t.Fatalf("message input accepted_at = %v error=%v", acceptedAt, err)
	}
	var contextText string
	contextDeadline := time.Now().Add(5 * time.Second)
	for {
		if err = fixture.pool.QueryRow(ctx, `SELECT context::text FROM chat_contexts WHERE chat_id=$1`, fixture.chat).Scan(&contextText); err == nil {
			break
		}
		if time.Now().After(contextDeadline) {
			t.Fatalf("chat context was not persisted: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	pipelineAssertNoRaw(t, "chat context", contextText, raw)
	if !strings.Contains(contextText, "[EMAIL_9]") || !strings.Contains(contextText, "[EMAIL_10]") {
		t.Fatalf("chat context did not retain protected placeholders: %s", contextText)
	}
	var completionPayload []byte
	if err = fixture.pool.QueryRow(ctx, `SELECT completion_payload FROM execution_turn_journal WHERE turn_id=$1`, turnID).Scan(&completionPayload); err != nil {
		t.Fatal(err)
	}
	pipelineAssertNoRaw(t, "attachment journal completion", string(completionPayload), raw)
	var record completions.Record
	if err = json.Unmarshal(completionPayload, &record); err != nil {
		t.Fatal(err)
	}
	if !record.Anonymize || record.DictionaryRevision < 2 {
		t.Fatalf("attachment journal record = %+v", record)
	}
	if err = current.StartAnonymizedTurn(authCtx, prepared.Message, seed, prepared); err != nil {
		t.Fatal(err)
	}
	if provider.count() != 1 {
		t.Fatalf("prepared replay called the provider: %d", provider.count())
	}
	var turnCount int
	if err = fixture.pool.QueryRow(ctx, `SELECT count(*) FROM execution_turn_journal WHERE chat_id=$1`, fixture.chat).Scan(&turnCount); err != nil || turnCount != 1 {
		t.Fatalf("prepared replay journal turns = %d error=%v", turnCount, err)
	}
	var acceptedAfter time.Time
	if err = fixture.pool.QueryRow(ctx, `SELECT accepted_at FROM chat_message_inputs WHERE id=$1`, inputID).Scan(&acceptedAfter); err != nil || !acceptedAfter.Equal(acceptedAt) {
		t.Fatalf("prepared replay changed accepted_at: before=%v after=%v error=%v", acceptedAt, acceptedAfter, err)
	}
	var contextCount int
	if err = fixture.pool.QueryRow(ctx, `SELECT count(*) FROM chat_contexts WHERE chat_id=$1`, fixture.chat).Scan(&contextCount); err != nil || contextCount != 1 {
		t.Fatalf("prepared replay context rows = %d error=%v", contextCount, err)
	}
}

type protectedSnapshotWriteFixture struct {
	chat.ContextStore
	mu      sync.Mutex
	blocked bool
}

func (s *protectedSnapshotWriteFixture) Upsert(ctx context.Context, project, workspace, id string, raw []byte, seq *int64) error {
	s.mu.Lock()
	blocked := s.blocked
	s.mu.Unlock()
	if blocked && strings.Contains(string(raw), `"protected_context"`) {
		return errors.New("synthetic blocked durable snapshot write")
	}
	return s.ContextStore.Upsert(ctx, project, workspace, id, raw, seq)
}

func TestProtectedClientContextSurvivesRetentionWithoutReanalyzingHistory(t *testing.T) {
	fixture := newPipelineFixture(t)
	ctx := context.Background()
	provider := &pipelineProvider{response: orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "MODEL_REPLY_SENTINEL Reply for Alice Researcher"}, PromptTokens: 5, CompletionTokens: 3, Model: "model_test"}}
	store := &protectedSnapshotWriteFixture{ContextStore: chatcontext.NewStore(fixture.pool), blocked: true}
	create := func() *chat.Manager {
		runtime := orchestrator.NewRuntime(fixture.resolver, provider, subagent.Config{SubagentDepth: 1})
		runtime.SetJournal(fixture.journal)
		runtime.SetPIIService(fixture.service)
		return chat.NewManager(runtime, fixture.resolver, chat.Config{PIIService: fixture.service, ContextStore: store, MaxBufferedEvents: 64, HeartbeatInterval: time.Hour})
	}
	manager := create()
	current, err := manager.GetOrCreate(ctx, fixture.project, fixture.workspace, fixture.chat)
	if err != nil {
		t.Fatal(err)
	}
	authCtx := auth.WithIdentity(ctx, auth.Identity{ProjectID: fixture.project, KeyID: fixture.apiKey})
	if err = current.StartAnonymizedTurn(authCtx, "OLD_SENTINEL Alice Researcher", nil, nil); err != nil {
		t.Fatal(err)
	}
	terminal := pipelineWaitEvent(t, current, orchestrator.EventTurnCompleted)
	firstTurn := *terminal.TurnID
	if _, err := current.ProtectedContextSnapshot(ctx, firstTurn); !errors.Is(err, chat.ErrProtectedContextPersistence) {
		t.Fatalf("GET exposed undurable snapshot: %v", err)
	}
	if provider.count() != 1 {
		t.Fatal("failed context persistence replayed provider")
	}
	store.mu.Lock()
	store.blocked = false
	store.mu.Unlock()
	snapshot, err := current.ProtectedContextSnapshot(ctx, firstTurn)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(snapshot.Messages) < 2 || len(snapshot.Dictionary) == 0 || snapshot.SourceSeq != terminal.Seq {
		t.Fatal("incomplete protected context")
	}
	fixture.analyzer.mu.Lock()
	initialAnalyzed := append([]string(nil), fixture.analyzer.texts...)
	fixture.analyzer.mu.Unlock()
	for _, text := range initialAnalyzed {
		if strings.Contains(text, "MODEL_REPLY_SENTINEL") {
			t.Fatal("provider response analyzed during first turn")
		}
	}
	if snapshot.Messages[len(snapshot.Messages)-1].Content != "MODEL_REPLY_SENTINEL Reply for Alice Researcher" {
		t.Fatal("provider response changed before certification")
	}
	raw, err := json.Marshal(snapshot)
	if err != nil || strings.Contains(string(raw), "OLD_SENTINEL Alice Researcher") {
		t.Fatal("raw historical input in snapshot projection")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var row string
		err = fixture.pool.QueryRow(ctx, `SELECT context::text FROM chat_contexts WHERE chat_id=$1`, fixture.chat).Scan(&row)
		if err == nil && strings.Contains(row, snapshot.Receipt) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("signed context not persisted: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	manager.Close()
	manager = create()
	current, err = manager.GetOrCreate(ctx, fixture.project, fixture.workspace, fixture.chat)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := current.ProtectedContextSnapshot(ctx, firstTurn)
	if err != nil || recovered.Receipt != snapshot.Receipt {
		t.Fatalf("cold live snapshot retrieval: %v", err)
	}
	manager.Close()
	if _, err = fixture.pool.Exec(ctx, `UPDATE pii_dictionary_scopes SET expires_at=clock_timestamp()-interval '1 second' WHERE chat_id=$1`, fixture.chat); err != nil {
		t.Fatal(err)
	}
	if _, err = fixture.pool.Exec(ctx, `DELETE FROM chat_contexts WHERE chat_id=$1`, fixture.chat); err != nil {
		t.Fatal(err)
	}
	manager = create()
	defer manager.Close()
	current, err = manager.GetOrCreate(ctx, fixture.project, fixture.workspace, fixture.chat)
	if err != nil {
		t.Fatal(err)
	}
	fixture.analyzer.mu.Lock()
	fixture.analyzer.texts = nil
	fixture.analyzer.mu.Unlock()
	inputID, turnID := usage.ID("cmi_"), usage.ID("cmpl_")
	message := "NEW_SENTINEL Bob Builder"
	if _, err = fixture.pool.Exec(ctx, `INSERT INTO chat_message_inputs(id,project_id,api_key_id,workspace_id,chat_id,idempotency_key,payload_hash,turn_id,message,prepared_input,manifest,retention_days,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$1,repeat('b',64),$6,$7,$7,'[]'::jsonb,14,clock_timestamp(),clock_timestamp())`, inputID, fixture.project, fixture.apiKey, fixture.workspace, fixture.chat, turnID, message); err != nil {
		t.Fatal(err)
	}
	prepared := &attachments.Prepared{ProjectID: fixture.project, APIKeyID: fixture.apiKey, InputID: inputID, TurnID: turnID, Message: message, Input: message, Anonymize: true}
	if err = current.StartAnonymizedTurnWithProtectedContext(authCtx, message, nil, prepared, false, true, "", "", 0, &snapshot, snapshot.SourceSeq+42); err != nil {
		t.Fatal(err)
	}
	secondTerminal := pipelineWaitEvent(t, current, orchestrator.EventTurnCompleted)
	if secondTerminal.Seq <= snapshot.SourceSeq+42 {
		t.Fatal("cold resume did not advance events beyond client cursor")
	}
	fixture.analyzer.mu.Lock()
	analyzed := append([]string(nil), fixture.analyzer.texts...)
	fixture.analyzer.mu.Unlock()
	for _, text := range analyzed {
		if strings.Contains(text, "OLD_SENTINEL") || strings.Contains(text, "MODEL_REPLY_SENTINEL") {
			t.Fatalf("reanalyzed certified history")
		}
	}
	if !pipelineCapturedContains(provider.captured(), "OLD_SENTINEL [FULLNAME_1]") || !pipelineCapturedContains(provider.captured(), "NEW_SENTINEL [FULLNAME_2]") || !pipelineCapturedContains(provider.captured(), "MODEL_REPLY_SENTINEL Reply for Alice Researcher") {
		t.Fatal("provider did not receive complete protected context")
	}
	next, err := current.ProtectedContextSnapshot(ctx, turnID)
	if err != nil || next.Dictionary["[FULLNAME_1]"] != "Alice Researcher" || next.Dictionary["[FULLNAME_2]"] != "Bob Builder" || next.SourceSeq != secondTerminal.Seq {
		t.Fatalf("next snapshot: %v", err)
	}
	if _, _, err = current.VerifyProtectedContext(ctx, &snapshot, nil); err != nil {
		t.Fatalf("stateless older receipt did not verify: %v", err)
	}
	if _, err = current.ProtectedContextSnapshot(ctx, firstTurn); err == nil {
		t.Fatal("served stale completed context")
	}
	if _, err = fixture.pool.Exec(ctx, `UPDATE pii_dictionary_turns SET expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, turnID); err != nil {
		t.Fatal(err)
	}
	if _, err = current.ProtectedContextSnapshot(ctx, turnID); !errors.Is(err, pii.ErrExpired) {
		t.Fatalf("hot GET ignored turn expiry: %v", err)
	}
	if _, err = fixture.pool.Exec(ctx, `UPDATE pii_dictionary_turns SET expires_at=clock_timestamp()+interval '1 hour' WHERE turn_id=$1`, turnID); err != nil {
		t.Fatal(err)
	}
	if _, err = fixture.pool.Exec(ctx, `UPDATE pii_dictionary_scopes SET expires_at=clock_timestamp()-interval '1 second' WHERE chat_id=$1`, fixture.chat); err != nil {
		t.Fatal(err)
	}
	if _, err = current.ProtectedContextSnapshot(ctx, turnID); !errors.Is(err, pii.ErrExpired) {
		t.Fatalf("hot GET ignored scope expiry: %v", err)
	}

	manager.Close()
	if _, err = fixture.pool.Exec(ctx, `DELETE FROM pii_dictionary_turns WHERE chat_id=$1`, fixture.chat); err != nil {
		t.Fatal(err)
	}
	if _, err = fixture.pool.Exec(ctx, `DELETE FROM pii_dictionary_scopes WHERE chat_id=$1`, fixture.chat); err != nil {
		t.Fatal(err)
	}
	if _, err = fixture.pool.Exec(ctx, `DELETE FROM chat_contexts WHERE chat_id=$1`, fixture.chat); err != nil {
		t.Fatal(err)
	}
	fresh := create()
	defer fresh.Close()
	current, err = fresh.GetOrCreate(ctx, fixture.project, fixture.workspace, fixture.chat)
	if err != nil {
		t.Fatal(err)
	}
	prepare := func(msg string) *attachments.Prepared {
		i, tID := usage.ID("cmi_"), usage.ID("cmpl_")
		if _, err := fixture.pool.Exec(ctx, `INSERT INTO chat_message_inputs(id,project_id,api_key_id,workspace_id,chat_id,idempotency_key,payload_hash,turn_id,message,prepared_input,manifest,retention_days,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$1,repeat('b',64),$6,$7,$7,'[]'::jsonb,14,clock_timestamp(),clock_timestamp())`, i, fixture.project, fixture.apiKey, fixture.workspace, fixture.chat, tID, msg); err != nil {
			t.Fatal(err)
		}
		return &attachments.Prepared{ProjectID: fixture.project, APIKeyID: fixture.apiKey, InputID: i, TurnID: tID, Message: msg, Input: msg, Anonymize: true}
	}
	old := prepare("rejected stale context")
	callsBefore := provider.count()
	if err = current.StartAnonymizedTurnWithProtectedContext(authCtx, old.Message, nil, old, false, true, "", "", 0, &snapshot, next.SourceSeq+10); err == nil {
		pipelineWaitEvent(t, current, orchestrator.EventTurnFailed)
	}
	if provider.count() != callsBefore {
		t.Fatal("stale signed receipt admitted a provider call")
	}
	overlay := map[string]string{"[EMAIL_7]": "failed-display@example.test"}
	unpinned := prepare("rejected unpinned overlay")
	callsBefore = provider.count()
	if err = current.StartAnonymizedTurnWithProtectedContext(authCtx, unpinned.Message, overlay, unpinned, false, true, "", "", 0, &next, next.SourceSeq+100); err != nil {
		t.Fatal(err)
	}
	pipelineWaitEvent(t, current, orchestrator.EventTurnFailed)
	if provider.count() != callsBefore {
		t.Fatal("untrusted pin provenance allowed provider execution")
	}
	fixture.analyzer.mu.Lock()
	fixture.analyzer.pinned = true
	fixture.analyzer.mu.Unlock()
	third := prepare("THIRD_SENTINEL carol@example.test")
	if err = current.StartAnonymizedTurnWithProtectedContext(authCtx, third.Message, overlay, third, false, true, "", "", 0, &next, next.SourceSeq+100); err != nil {
		t.Fatal(err)
	}
	pipelineWaitEvent(t, current, orchestrator.EventTurnCompleted)
	final, err := current.ProtectedContextSnapshot(ctx, third.TurnID)
	if err != nil || final.Dictionary["[EMAIL_7]"] != "failed-display@example.test" || final.Dictionary["[EMAIL_8]"] != "carol@example.test" || final.SourceSeq <= next.SourceSeq+100 || final.DictionaryRevision <= next.DictionaryRevision+1 {
		t.Fatalf("purged scope recovery or append-only overlay failed: %v", err)
	}

}
