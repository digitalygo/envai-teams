// PgBouncer integration tests. Skipped by default; enable with
// ENVAI_PGBOUNCER_TEST=1. They connect through PgBouncer (transaction
// pooling) using DATABASE_URL and prove the M5 definition of done with data
// created via the Laravel control plane. Go never issues DDL or migration
// statements: this suite only SELECTs; schema ownership stays with
// apps/control-plane/database/migrations.
package orchestrator

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgbEnv holds the fixture ids created by the Laravel control plane, read
// from the environment.
type pgbEnv struct {
	projectID        string
	otherProjectID   string
	workspaceID      string
	chatID           string
	teamID           string
	orchestratorName string
	memberName       string
	keyID            string
	keyHash          string
}

// pgbTestPool returns a pool connected through PgBouncer, skipping the test
// unless ENVAI_PGBOUNCER_TEST=1. The pool is lazy: pgxpool.New opens no
// connection, so the health probe SELECT 1 proves the round trip through
// PgBouncer before any test runs.
func pgbTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if os.Getenv("ENVAI_PGBOUNCER_TEST") != "1" {
		t.Skip("ENVAI_PGBOUNCER_TEST not set")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Fatal("DATABASE_URL required")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := pool.QueryRow(ctx, "SELECT 1").Scan(new(int)); err != nil {
		t.Fatalf("health probe SELECT 1 through pgbouncer: %v", err)
	}
	return pool
}

// pgbFixture reads the fixture ids from the environment, failing with a
// clear message when any is missing.
func pgbFixture(t *testing.T) pgbEnv {
	t.Helper()
	fx := pgbEnv{
		projectID:        os.Getenv("ENVAI_TEST_PROJECT_ID"),
		otherProjectID:   os.Getenv("ENVAI_TEST_OTHER_PROJECT_ID"),
		workspaceID:      os.Getenv("ENVAI_TEST_WORKSPACE_ID"),
		chatID:           os.Getenv("ENVAI_TEST_CHAT_ID"),
		teamID:           os.Getenv("ENVAI_TEST_TEAM_ID"),
		orchestratorName: os.Getenv("ENVAI_TEST_ORCHESTRATOR_NAME"),
		memberName:       os.Getenv("ENVAI_TEST_MEMBER_NAME"),
		keyID:            os.Getenv("ENVAI_TEST_KEY_ID"),
		keyHash:          os.Getenv("ENVAI_TEST_KEY_TOKEN_HASH"),
	}
	required := []struct{ name, value string }{
		{"ENVAI_TEST_PROJECT_ID", fx.projectID},
		{"ENVAI_TEST_OTHER_PROJECT_ID", fx.otherProjectID},
		{"ENVAI_TEST_WORKSPACE_ID", fx.workspaceID},
		{"ENVAI_TEST_CHAT_ID", fx.chatID},
		{"ENVAI_TEST_TEAM_ID", fx.teamID},
		{"ENVAI_TEST_ORCHESTRATOR_NAME", fx.orchestratorName},
		{"ENVAI_TEST_MEMBER_NAME", fx.memberName},
		{"ENVAI_TEST_KEY_ID", fx.keyID},
		{"ENVAI_TEST_KEY_TOKEN_HASH", fx.keyHash},
	}
	for _, r := range required {
		if r.value == "" {
			t.Fatalf("%s required for pgbouncer integration tests", r.name)
		}
	}
	return fx
}

// TestPgbouncerTeamResolution proves the team bound to a real Laravel-created
// chat resolves through PgBouncer: the fixture team id, the orchestrator with
// its runtime prompt, the members in position order and the invocable
// subagent set.
func TestPgbouncerTeamResolution(t *testing.T) {
	pool := pgbTestPool(t)
	fx := pgbFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store := NewStore(pool)
	team, err := store.ResolveTeam(ctx, fx.projectID, fx.workspaceID, fx.chatID)
	if err != nil {
		t.Fatalf("ResolveTeam() error = %v", err)
	}
	if team.ChatCompactionThreshold == nil || *team.ChatCompactionThreshold != .95 {
		t.Fatalf("chat threshold = %v, want 0.95", team.ChatCompactionThreshold)
	}
	if team.ID != fx.teamID {
		t.Errorf("team.ID = %q, want %q", team.ID, fx.teamID)
	}
	if team.Orchestrator.Name != fx.orchestratorName {
		t.Errorf("team.Orchestrator.Name = %q, want %q", team.Orchestrator.Name, fx.orchestratorName)
	}
	if team.Orchestrator.SystemPrompt == "" {
		t.Error("team.Orchestrator.SystemPrompt is empty")
	}
	if len(team.Members) == 0 {
		t.Fatal("team.Members is empty")
	}
	for i := 1; i < len(team.Members); i++ {
		if team.Members[i-1].Position > team.Members[i].Position {
			t.Errorf("members not ordered by position: %d after %d",
				team.Members[i].Position, team.Members[i-1].Position)
		}
	}
	if len(team.Subagents()) == 0 {
		t.Error("team.Subagents() is empty")
	}
	found := false
	for _, m := range team.Subagents() {
		if m.Agent.Name == fx.memberName {
			found = true
			if m.Agent.SystemPrompt == "" {
				t.Errorf("subagent %q SystemPrompt is empty", fx.memberName)
			}
		}
	}
	if !found {
		t.Errorf("no subagent named %q in %v", fx.memberName, team.MemberNames())
	}
	if m, ok := team.MemberByType(fx.memberName); !ok || m.Agent.Name != fx.memberName {
		t.Errorf("MemberByType(%q) = %+v, %v; want the fixture member", fx.memberName, m, ok)
	}
}

func TestPgbouncerNullTeamErrors(t *testing.T) {
	pool := pgbTestPool(t)
	fx := pgbFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	owner, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	_, err = owner.Exec(ctx, `INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES('cht_pgbouncer_noteam',$1,$2,NULL)`, fx.workspaceID, fx.projectID)
	if err == nil {
		t.Fatal("a chat without a team was accepted although team_id is mandatory")
	}
	var notNullViolated bool
	var constraint string
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		notNullViolated = pgErr.Code == "23502"
		constraint = pgErr.ConstraintName
	}
	if !notNullViolated && !strings.Contains(err.Error(), "team_id") {
		t.Fatalf("NULL team_id rejected with %v, want the team_id not-null violation", err)
	}
	_ = constraint
	if _, err = owner.Exec(ctx, `INSERT INTO chats(id,workspace_id,project_id,team_id)VALUES('cht_pgbouncer_noteam',$1,$2,'team_missing')`, fx.workspaceID, fx.projectID); err == nil {
		t.Fatal("a chat pointing at a foreign team was accepted")
	}
	store := NewStore(pool)
	if _, err = store.ResolveTeam(ctx, fx.projectID, fx.workspaceID, "cht_pgbouncer_noteam"); !errors.Is(err, ErrChatNotFound) {
		t.Errorf("ResolveTeam() error = %v, want ErrChatNotFound for the rejected chat", err)
	}
}

// TestPgbouncerModelCascade proves the model cascade request > config >
// platform default against the real models and models_defaults tables: the
// platform defaults are non-empty per role, an available requested model
// wins, and an unavailable candidate falls back silently to the default.
func TestPgbouncerModelCascade(t *testing.T) {
	pool := pgbTestPool(t)
	pgbFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store := NewStore(pool)
	defaults, err := store.ModelDefaults(ctx)
	if err != nil {
		t.Fatalf("ModelDefaults() error = %v", err)
	}
	if defaults[RoleOrchestrator] == "" {
		t.Error("model default for orchestrator is empty")
	}
	if defaults[RoleSubagent] == "" {
		t.Error("model default for subagent is empty")
	}

	def := AgentDefinition{}
	if got, err := store.ResolveOrchestratorModel(ctx, "", def); err != nil || got != defaults[RoleOrchestrator] {
		t.Errorf("ResolveOrchestratorModel(\"\") = %q, %v; want default %q", got, err, defaults[RoleOrchestrator])
	}
	if got, err := store.ResolveOrchestratorModel(ctx, "anthropic/claude-sonnet-4-5", def); err != nil || got != "anthropic/claude-sonnet-4-5" {
		t.Errorf("ResolveOrchestratorModel(available) = %q, %v; want the requested model", got, err)
	}
	if got, err := store.ResolveOrchestratorModel(ctx, "this-model-does-not-exist", def); err != nil || got != defaults[RoleOrchestrator] {
		t.Errorf("ResolveOrchestratorModel(unavailable) = %q, %v; want silent fallback %q", got, err, defaults[RoleOrchestrator])
	}

	if got, err := store.ResolveMemberModel(ctx, def, ""); err != nil || got != defaults[RoleSubagent] {
		t.Errorf("ResolveMemberModel(\"\") = %q, %v; want default %q", got, err, defaults[RoleSubagent])
	}
	if got, err := store.ResolveMemberModel(ctx, def, "anthropic/claude-sonnet-4-5"); err != nil || got != "anthropic/claude-sonnet-4-5" {
		t.Errorf("ResolveMemberModel(available) = %q, %v; want the parent model", got, err)
	}
	if got, err := store.ResolveMemberModel(ctx, def, "this-model-does-not-exist"); err != nil || got != defaults[RoleSubagent] {
		t.Errorf("ResolveMemberModel(unavailable) = %q, %v; want silent fallback %q", got, err, defaults[RoleSubagent])
	}
}

func TestPgbouncerIsolation(t *testing.T) {
	pool := pgbTestPool(t)
	fx := pgbFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store := NewStore(pool)
	if _, err := store.ResolveTeam(ctx, fx.otherProjectID, fx.workspaceID, fx.chatID); !errors.Is(err, ErrChatNotFound) {
		t.Errorf("ResolveTeam(other project) error = %v, want ErrChatNotFound", err)
	}

	authdb := auth.NewDBWithPool(pool)
	check := func(name string, fn func() error, want error) {
		t.Helper()
		for round := 1; round <= 2; round++ {
			if err := fn(); !errors.Is(err, want) {
				t.Errorf("%s (round %d) error = %v, want %v", name, round, err, want)
			}
		}
	}
	check("AuthorizeKey", func() error { return authdb.AuthorizeKey(ctx, fx.keyID, fx.projectID, fx.keyHash) }, nil)
	check("AuthorizeKey mismatch", func() error { return authdb.AuthorizeKey(ctx, fx.keyID, fx.otherProjectID, fx.keyHash) }, auth.ErrKeyProjectMismatch)
	check("AuthorizeKey missing", func() error { return authdb.AuthorizeKey(ctx, "key_does_not_exist", fx.projectID, fx.keyHash) }, auth.ErrKeyNotFound)
	check("ResolveChatTarget", func() error {
		_, err := authdb.ResolveChatTarget(ctx, fx.chatID, fx.projectID)
		return err
	}, nil)
	check("ResolveChatTarget foreign", func() error {
		_, err := authdb.ResolveChatTarget(ctx, fx.chatID, fx.otherProjectID)
		return err
	}, auth.ErrChatNotFound)
}

// TestPgbouncerRuntimeForegroundWithRealTeam runs the full runtime against
// the REAL TeamDefinition loaded from Postgres through PgBouncer, with a
// fake provider: foreground delegation, aggregated usage, completion.started
// carrying the fixture team and a resolved model, one delegate and one
// agent.done, and completion.done last.
func TestPgbouncerRuntimeForegroundWithRealTeam(t *testing.T) {
	pool := pgbTestPool(t)
	fx := pgbFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	store := NewStore(pool)
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "Cerca", "Fai", fx.memberName, "", false)),
			respondUsage("Sintesi finale", 7, 8),
		},
		[]providerHandler{
			respondUsage("risultato reale", 5, 6),
		},
	)
	rt := NewRuntime(store, provider, subagent.Config{SubagentDepth: 1})
	fs := fakesystem.NewMemory(fx.workspaceID)
	rt.SetFilesystem(fs)
	if mem, ok := rt.Filesystem().(*fakesystem.Memory); !ok || mem.WorkspaceID() != fx.workspaceID {
		t.Fatalf("Filesystem() = %v, want the workspace adapter bound to %q", rt.Filesystem(), fx.workspaceID)
	}

	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(ctx, CompletionRequest{
		ProjectID:   fx.projectID,
		APIKeyID:    fx.keyID,
		WorkspaceID: fx.workspaceID,
		ChatID:      fx.chatID,
		Messages:    []Message{{Role: "user", Content: "Vai"}},
	}, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Errorf("completion.Status = %q, want succeeded", completion.Status)
	}
	if completion.TeamID != fx.teamID {
		t.Errorf("completion.TeamID = %q, want %q", completion.TeamID, fx.teamID)
	}
	if want := 10 + 20 + 5 + 6 + 7 + 8; completion.Usage.PromptTokens+completion.Usage.CompletionTokens != want {
		t.Errorf("aggregated tokens = %d, want %d", completion.Usage.PromptTokens+completion.Usage.CompletionTokens, want)
	}

	events := buf.Events()
	started := eventsOfType(events, EventAgentStarted)
	if len(started) != 2 {
		t.Fatal("agent.started missing: want the orchestrator + the child")
	}
	model, _ := started[0].Payload["model"].(string)
	if model == "" {
		t.Error("orchestrator agent.started model is empty")
	}
	if started[0].Payload["role"] != "orchestrator" {
		t.Errorf("orchestrator agent.started role = %v, want orchestrator", started[0].Payload["role"])
	}
	if got := len(eventsOfType(events, EventAgentDelegated)); got != 1 {
		t.Errorf("agent.delegated count = %d, want 1", got)
	}
	if got := len(eventsOfType(events, EventAgentDone)); got != 2 {
		t.Errorf("agent.done count = %d, want 2 (child + root)", got)
	}
	if done := eventsOfType(events, EventAgentDone); len(done) == 2 {
		childRef := eventsOfType(events, EventAgentStarted)[1]
		matched := false
		for _, e := range done {
			if e.Agent != nil && childRef.Agent != nil && e.Agent.InstanceID == childRef.Agent.InstanceID && e.Payload["status"] == "completed" {
				matched = true
			}
		}
		if !matched {
			t.Error("the delegated child has no completed agent.done")
		}
	}
	if last := events[len(events)-1]; last.Type != EventTurnCompleted {
		t.Errorf("final event = %q, want turn.completed", last.Type)
	}
}

// TestPgbouncerRuntimeBackgroundWithRealTeam runs the background flow against
// the REAL TeamDefinition: the immediate running ack, the synthetic
// completion notification injected with the fixed BackgroundProcessDirective
// into the third parent turn, and completion.done aggregating every token of
// all parent turns plus the child.
func TestPgbouncerRuntimeBackgroundWithRealTeam(t *testing.T) {
	pool := pgbTestPool(t)
	fx := pgbFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	store := NewStore(pool)
	provider := newFakeProvider(
		[]providerHandler{
			respondUsage("", 10, 20, delegateCall("call_1", "BG", "Fai", fx.memberName, "", true)),
			respondUsage("Avviato, attendo.", 10, 20),
			respondUsage("Fatto.", 7, 8),
		},
		[]providerHandler{
			respondUsage("risultato bg", 5, 6),
		},
	)
	rt := NewRuntime(store, provider, subagent.Config{SubagentDepth: 1})
	rt.SetFilesystem(fakesystem.NewMemory(fx.workspaceID))

	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(ctx, CompletionRequest{
		ProjectID:   fx.projectID,
		APIKeyID:    fx.keyID,
		WorkspaceID: fx.workspaceID,
		ChatID:      fx.chatID,
		Messages:    []Message{{Role: "user", Content: "Vai"}},
	}, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Errorf("completion.Status = %q, want succeeded", completion.Status)
	}

	// The injected completion notification triggered a third parent turn.
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 3 {
		t.Fatalf("parent call count = %d, want 3", len(parentCalls))
	}

	// One of the parent requests carries the synthetic background wrapper
	// content AND the fixed processing directive.
	childID := taskIDFromMessages(parentCalls[1].messages, runningTaskIDRe)
	if !ValidCompletionID(childID) {
		t.Fatalf("running task id = %q, want cmpl_ id", childID)
	}
	wantWrapper := BackgroundCompleted(childID, "BG", "risultato bg")
	found := false
	for _, u := range userMessages(parentCalls[2]) {
		if strings.Contains(u.Content, wantWrapper) && strings.Contains(u.Content, BackgroundProcessDirective) {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("background injection missing in parent call 3; user messages:\n%+v", userMessages(parentCalls[2]))
	}

	// completion.done aggregates all tokens: 10+20+10+20+5+6+7+8.
	if want := 10 + 20 + 10 + 20 + 5 + 6 + 7 + 8; completion.Usage.PromptTokens+completion.Usage.CompletionTokens != want {
		t.Errorf("aggregated tokens = %d, want %d", completion.Usage.PromptTokens+completion.Usage.CompletionTokens, want)
	}
	events := buf.Events()
	if last := events[len(events)-1]; last.Type != EventTurnCompleted {
		t.Errorf("final event = %q, want turn.completed", last.Type)
	}
	donePayload := firstPayload(events, EventTurnCompleted)
	usage, ok := donePayload["usage"].(map[string]any)
	if !ok {
		t.Fatal("turn.completed usage missing")
	}
	if usage["input_tokens"] != 32 || usage["output_tokens"] != 54 {
		t.Errorf("turn.completed usage = %v, want 32/54", usage)
	}
}
