package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
	"github.com/jackc/pgx/v5/pgxpool"
)

type detachedPGWikiDomain struct {
	pool  *pgxpool.Pool
	actor wiki.Actor
}

func (d *detachedPGWikiDomain) valid(ctx context.Context, actor wiki.Actor) bool {
	var valid bool
	err := d.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM execution_turn_journal j JOIN ai_usage_scopes s ON s.origin_type='turn' AND s.origin_id=j.turn_id AND s.project_id=j.project_id AND s.api_key_id=j.api_key_id AND s.workspace_id=j.workspace_id AND s.chat_id=j.chat_id WHERE j.turn_id=$1 AND j.claim_token=$2 AND j.fence=$3 AND j.project_id=$4 AND j.api_key_id=$7 AND j.workspace_id=$5 AND j.chat_id=$6 AND j.status='running' AND j.lease_expires_at>clock_timestamp() AND s.status='open' AND s.close_requested_at IS NULL)`, actor.TurnID, actor.ClaimToken, actor.Fence, actor.ProjectID, actor.WorkspaceID, actor.ChatID, actor.APIKeyID).Scan(&valid)
	return err == nil && valid
}
func (d *detachedPGWikiDomain) Call(ctx context.Context, actor wiki.Actor, _ string, _ any, out any) error {
	if !d.valid(ctx, actor) {
		return errors.New("invalid retrieval authority")
	}
	d.actor = actor
	*(out.(*any)) = map[string]any{"categories": []string{"independent-task-catalog"}}
	return nil
}

func TestDetachedWikiAuthorityWithRealJournalAfterParentTerminal(t *testing.T) {
	pool, rt, req := journalRuntimeFixture(t)
	resolver := rt.resolver.(*fakeResolver)
	team := testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true}))
	team.ID = req.TeamID
	resolver.team = team
	release := make(chan struct{})
	done := make(chan DetachedResult, 1)
	domain := &detachedPGWikiDomain{pool: pool}
	rt.SetWiki(&wiki.Service{Domain: domain})
	rt.SetFilesystem(fakesystem.NewMemory(req.WorkspaceID))
	recorder := &usage.PGRecorder{DB: pool}
	rt.provider = newFakeProvider([]providerHandler{respond("", delegateCall("bg", "wiki", "read", "researcher", "", true)), respond("parent finished")}, []providerHandler{
		func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			select {
			case <-release:
			case <-ctx.Done():
				return ProviderResponse{}, ctx.Err()
			}
			scope, ok := usage.FromContext(ctx)
			if !ok || scope.ClaimToken == "" || scope.OriginID == req.CompletionID {
				return ProviderResponse{}, errors.New("missing independent usage authority")
			}
			intent, err := usage.Prepare(ctx, recorder, "openrouter", "fixture", "fixture/model", "")
			if err != nil {
				return ProviderResponse{}, err
			}
			amount := "0.02"
			input, output := 17, 23
			if err = usage.Complete(ctx, recorder, intent, usage.Observation{Status: "completed", Cost: &amount, Currency: "USD", InputTokens: &input, OutputTokens: &output}); err != nil {
				return ProviderResponse{}, err
			}
			return respondUsage("", 17, 23, ToolCall{ID: "wiki", Name: "wiki_list_categories", Arguments: `{}`})(ctx, call)
		},
		func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			found := false
			for _, message := range call.messages {
				if message.Role == "tool" && strings.Contains(message.Content, "independent-task-catalog") {
					found = true
				}
			}
			if !found {
				return ProviderResponse{}, errors.New("wiki tool failed after parent terminal")
			}
			return respondUsage("child finished", 0, 0)(ctx, call)
		},
	})
	req.DetachedTasks = &DetachedHooks{Start: func(context.Context, DetachedTask) (DetachedExecution, error) {
		return DetachedExecution{Finish: func(result DetachedResult) { done <- result }}, nil
	}}
	parent, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil {
		t.Fatal(err)
	}
	var parentStatus string
	if err = pool.QueryRow(context.Background(), `SELECT status FROM execution_turn_journal WHERE turn_id=$1`, parent.ID).Scan(&parentStatus); err != nil || parentStatus != "completed" {
		t.Fatal(parentStatus, err)
	}
	close(release)
	var result DetachedResult
	select {
	case result = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("task never completed")
	}
	if result.Completion.Status != StatusSucceeded || result.Completion.Usage.PromptTokens != 17 || result.Completion.Usage.CompletionTokens != 23 {
		t.Fatalf("task %+v", result)
	}
	if domain.actor.TurnID != result.Task.TaskID || domain.valid(context.Background(), domain.actor) {
		t.Fatal("task authority not independently revoked")
	}
	var status string
	var input, output int
	if err = pool.QueryRow(context.Background(), `SELECT status,(usage->>'prompt_tokens')::int,(usage->>'completion_tokens')::int FROM completions WHERE id=$1`, result.Task.TaskID).Scan(&status, &input, &output); err != nil || status != StatusSucceeded || input != 17 || output != 23 {
		t.Fatal(status, input, output, err)
	}
}
