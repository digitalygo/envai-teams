package orchestrator

import (
	"context"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type reviewWikiDomain struct {
	calls   atomic.Int64
	journal *fakeDetachedJournal
	actor   wiki.Actor
}

func (d *reviewWikiDomain) Call(_ context.Context, actor wiki.Actor, _ string, _ any, out any) error {
	if d.journal != nil && !d.journal.valid(actor) {
		return errors.New("invalid task authority")
	}
	d.actor = actor
	d.calls.Add(1)
	*(out.(*any)) = map[string]any{"categories": []string{"fixture-catalog"}}
	return nil
}
func TestDetachedWikiUsesIndependentAuthority(t *testing.T) {
	for _, background := range []bool{false, true} {
		name := "foreground"
		if background {
			name = "detached"
		}
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			done := make(chan DetachedResult, 1)
			output := make(chan string, 1)
			provider := newFakeProvider([]providerHandler{respond("", delegateCall("delegate", "read knowledge", "read categories", "researcher", "", background)), respond("Parent finished")}, []providerHandler{
				func(ctx context.Context, call providerCall) (ProviderResponse, error) {
					offered := false
					for _, tool := range call.tools {
						if tool.Name == "wiki_list_categories" {
							offered = true
						}
					}
					if !offered {
						t.Error("wiki tool not offered")
					}
					if background {
						select {
						case <-release:
						case <-ctx.Done():
							return ProviderResponse{}, ctx.Err()
						}
					}
					return respond("", ToolCall{ID: "wiki-call", Name: "wiki_list_categories", Arguments: `{}`})(ctx, call)
				},
				func(ctx context.Context, call providerCall) (ProviderResponse, error) {
					text := ""
					for _, m := range call.messages {
						if m.Role == "tool" {
							text += m.Content
						}
					}
					output <- text
					return respond("Child finished")(ctx, call)
				},
			})
			rt := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true}))}, provider)
			domain := &reviewWikiDomain{}
			rt.SetWiki(&wiki.Service{Domain: domain})
			journal := newFakeDetachedJournal()
			if background {
				rt.taskJournal = journal
				domain.journal = journal
			}
			rt.SetFilesystem(fakesystem.NewMemory("wsp_1"))
			req := testRequest("cht_1", testUser("read knowledge"))
			req.Claim = &completions.Claim{TurnID: "parent-turn", Token: "fixture-claim", Fence: 1}
			if background {
				req.DetachedTasks = &DetachedHooks{Start: func(context.Context, DetachedTask) (DetachedExecution, error) {
					return DetachedExecution{Sink: &EventBuffer{}, Finish: func(r DetachedResult) { done <- r }}, nil
				}}
			}
			if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
				t.Fatal(err)
			}
			if background {
				rt.mu.Lock()
				var child *childTask
				for _, candidate := range rt.children {
					child = candidate
				}
				rt.mu.Unlock()
				if child == nil {
					t.Fatal("missing child")
				}
				filesystem, ok := child.st.fs.(*wiki.Filesystem)
				if !ok {
					t.Fatal("missing wiki filesystem")
				}
				if filesystem.Actor.TurnID != child.id || filesystem.Actor.ClaimToken == req.Claim.Token || !journal.valid(filesystem.Actor) {
					t.Fatal("filesystem retained parent authority")
				}
				close(release)
				select {
				case <-done:
				case <-time.After(3 * time.Second):
					t.Fatal("child did not finish")
				}
			}
			var text string
			select {
			case text = <-output:
			case <-time.After(3 * time.Second):
				t.Fatal("missing tool output")
			}
			if domain.calls.Load() != 1 || !strings.Contains(text, "fixture-catalog") {
				t.Fatal(domain.calls.Load(), text)
			}
			if background && journal.valid(domain.actor) {
				t.Fatal("completed task retained authority")
			}
			t.Logf("advertised=true domain_calls=%d tool_output=%s", domain.calls.Load(), text)
		})
	}
}

type fakeDetachedJournal struct {
	mu        sync.Mutex
	claims    map[string]completions.Claim
	records   map[string]completions.Terminal
	revoked   map[string]bool
	acceptErr error
	renewErr  error
	finishErr error
	renews    int
}

func newFakeDetachedJournal() *fakeDetachedJournal {
	return &fakeDetachedJournal{claims: map[string]completions.Claim{}, records: map[string]completions.Terminal{}, revoked: map[string]bool{}}
}
func (j *fakeDetachedJournal) AcceptTask(_ context.Context, r completions.Record) (completions.Claim, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.acceptErr != nil {
		return completions.Claim{}, j.acceptErr
	}
	claim := completions.Claim{TurnID: r.ID, Token: "task-" + r.ID, Fence: 1, ExecutionKind: "task", StartedAt: r.StartedAt, ProtocolVersion: r.ProtocolVersion}
	j.claims[r.ID] = claim
	return claim, nil
}
func (j *fakeDetachedJournal) Renew(_ context.Context, claim completions.Claim) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.renews++
	return j.renewErr
}
func (j *fakeDetachedJournal) Finish(_ context.Context, terminal completions.Terminal) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.finishErr != nil {
		return j.finishErr
	}
	delete(j.claims, terminal.Claim.TurnID)
	j.records[terminal.Claim.TurnID] = terminal
	return nil
}
func (j *fakeDetachedJournal) valid(actor wiki.Actor) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	claim, ok := j.claims[actor.TurnID]
	return ok && !j.revoked[actor.TurnID] && claim.Token == actor.ClaimToken && claim.Fence == actor.Fence
}

func TestDetachedAuthorityCancellationRevokesBeforeProviderReturns(t *testing.T) {
	for _, leaseLost := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "lease lost"}[leaseLost], func(t *testing.T) {
			release := make(chan struct{})
			started := make(chan struct{})
			finished := make(chan DetachedResult, 1)
			defer close(release)
			provider := newFakeProvider([]providerHandler{respond("", delegateCall("bg", "wiki", "read", "researcher", "", true)), respond("parent finished")}, []providerHandler{func(context.Context, providerCall) (ProviderResponse, error) {
				close(started)
				<-release
				return ProviderResponse{}, context.Canceled
			}})
			rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
			rt.journalInterval = time.Millisecond
			journal := newFakeDetachedJournal()
			rt.taskJournal = journal
			req := testRequest("cht_1", testUser("start"))
			var task DetachedTask
			req.DetachedTasks = &DetachedHooks{Start: func(_ context.Context, info DetachedTask) (DetachedExecution, error) {
				task = info
				return DetachedExecution{Finish: func(result DetachedResult) { finished <- result }}, nil
			}}
			if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("child not running")
			}
			journal.mu.Lock()
			claim := journal.claims[task.TaskID]
			journal.mu.Unlock()
			actor := wiki.Actor{TurnID: task.TaskID, ClaimToken: claim.Token, Fence: claim.Fence}
			if !journal.valid(actor) {
				t.Fatal("task authority missing")
			}
			if leaseLost {
				journal.mu.Lock()
				journal.renewErr = completions.ErrTurnClaim
				journal.mu.Unlock()
			} else if !rt.CancelDetached(task.ProjectID, task.WorkspaceID, task.ChatID, task.TaskID) {
				t.Fatal("cancel rejected")
			}
			deadline := time.Now().Add(3 * time.Second)
			for journal.valid(actor) && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if journal.valid(actor) {
				t.Fatal("uncooperative provider retained live authority after cancellation")
			}
			select {
			case <-finished:
				t.Fatal("provider unexpectedly returned before release")
			default:
			}
			release <- struct{}{}
			select {
			case result := <-finished:
				if result.Completion.Status != StatusCanceled {
					t.Fatal(result)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("task not finished")
			}
		})
	}
}

func TestDetachedAuthorityAdmissionAndTerminalFailures(t *testing.T) {
	for _, failure := range []string{"missing journal", "admission", "terminal"} {
		t.Run(failure, func(t *testing.T) {
			done := make(chan DetachedResult, 1)
			provider := newFakeProvider([]providerHandler{respond("", delegateCall("bg", "wiki", "read", "researcher", "", true)), respond("parent finished")}, []providerHandler{respond("child finished")})
			rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
			journal := newFakeDetachedJournal()
			switch failure {
			case "missing journal":
				rt.SetWiki(&wiki.Service{})
			case "admission":
				journal.acceptErr = errors.New("journal offline")
				rt.taskJournal = journal
			case "terminal":
				journal.finishErr = errors.New("terminal offline")
				rt.taskJournal = journal
			}
			req := testRequest("cht_1", testUser("start"))
			req.DetachedTasks = &DetachedHooks{Start: func(context.Context, DetachedTask) (DetachedExecution, error) {
				return DetachedExecution{Finish: func(result DetachedResult) { done <- result }}, nil
			}}
			if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
				t.Fatal(err)
			}
			select {
			case result := <-done:
				if result.Completion.Status != StatusFailed || result.Error == "" {
					t.Fatal(result)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("missing failure result")
			}
			if failure != "terminal" && len(provider.ChildCalls()) != 0 {
				t.Fatal("provider called before authority admission")
			}
		})
	}
}

func (j *fakeDetachedJournal) RevokeTaskAuthority(_ context.Context, claim completions.Claim) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.revoked[claim.TurnID] = true
	return nil
}

func TestDetachedAuthorityCancellationPersistsConsumedUsage(t *testing.T) {
	for _, leaseLost := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "lease lost"}[leaseLost], func(t *testing.T) {
			blocked := make(chan struct{})
			release := make(chan struct{})
			done := make(chan DetachedResult, 1)
			defer close(release)
			provider := newFakeProvider([]providerHandler{respond("", delegateCall("bg", "work", "read", "researcher", "", true)), respond("parent finished")}, []providerHandler{
				respondUsage("", 17, 23, ToolCall{ID: "read", Name: "read", Arguments: `{"path":"/MEMORY.md"}`}),
				func(context.Context, providerCall) (ProviderResponse, error) {
					close(blocked)
					<-release
					return ProviderResponse{}, context.Canceled
				},
			})
			rt := newTestRuntime(&fakeResolver{team: testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true}))}, provider)
			rt.SetFilesystem(fakesystem.NewMemory("wsp_1"))
			rt.journalInterval = time.Millisecond
			journal := newFakeDetachedJournal()
			rt.taskJournal = journal
			req := testRequest("cht_1", testUser("start"))
			var task DetachedTask
			req.DetachedTasks = &DetachedHooks{Start: func(_ context.Context, info DetachedTask) (DetachedExecution, error) {
				task = info
				return DetachedExecution{Finish: func(result DetachedResult) { done <- result }}, nil
			}}
			if _, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-blocked:
			case <-time.After(3 * time.Second):
				t.Fatal("child not blocked")
			}
			if leaseLost {
				journal.mu.Lock()
				journal.renewErr = completions.ErrTurnClaim
				journal.mu.Unlock()
			} else {
				rt.CancelDetached(task.ProjectID, task.WorkspaceID, task.ChatID, task.TaskID)
			}
			deadline := time.Now().Add(3 * time.Second)
			for {
				journal.mu.Lock()
				revoked := journal.revoked[task.TaskID]
				terminalCount := len(journal.records)
				journal.mu.Unlock()
				if terminalCount != 0 {
					t.Fatal("revocation prematurely committed zero-usage terminal")
				}
				if revoked {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("authority not revoked")
				}
				time.Sleep(time.Millisecond)
			}
			release <- struct{}{}
			select {
			case result := <-done:
				if result.Completion.Usage.PromptTokens != 17 || result.Completion.Usage.CompletionTokens != 23 {
					t.Fatalf("callback usage %+v", result.Completion.Usage)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("no completion")
			}
			journal.mu.Lock()
			record := journal.records[task.TaskID]
			journal.mu.Unlock()
			if record.Record.Status != StatusCanceled || record.Record.Usage.PromptTokens != 17 || record.Record.Usage.CompletionTokens != 23 {
				t.Fatalf("persisted metadata %+v", record.Record)
			}
		})
	}
}
