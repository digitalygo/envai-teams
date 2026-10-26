package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type managedProviderFunc func(context.Context, string, []Message, []Tool) (ProviderResponse, error)

func (f managedProviderFunc) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
	return f(ctx, model, messages, tools)
}

type managedDomain struct {
	mu    sync.Mutex
	calls []string
}

func (d *managedDomain) Call(_ context.Context, a wiki.Actor, action string, args, output any) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, action)
	if a.Phase != "inbox" {
		return errors.New("untrusted role")
	}
	if output != nil {
		encoded, _ := json.Marshal(map[string]any{"status": "succeeded", "file_id": "file"})
		return json.Unmarshal(encoded, output)
	}
	return nil
}
func managedActor() wiki.Actor {
	return wiki.Actor{ProjectID: "user", WorkspaceID: "workspace", OperationID: "operation", ClaimToken: "claim", Fence: 1, Phase: "inbox"}
}

func managedInboxFile() wiki.AssignedFile {
	return wiki.AssignedFile{ID: "file", Path: "inbox/file.md", ClassificationStatus: "new_category", SummaryDescription: "prepared summary"}
}

func TestManagedRuntimeSequentialForegroundAndInjectedDispatch(t *testing.T) {
	domain := &managedDomain{}
	order := []string{}
	rootCalls, childCalls := 0, 0
	provider := managedProviderFunc(func(ctx context.Context, _ string, _ []Message, tools []Tool) (ProviderResponse, error) {
		scope, ok := usage.FromContext(ctx)
		if !ok || scope.OriginType != "wiki_operation" || scope.OriginID != "operation" {
			t.Fatal("missing operation attribution")
		}
		if scope.Purpose == "orchestrator" {
			rootCalls++
			order = append(order, "root")
			if len(tools) != 1 || tools[0].Name != "delegate_task" {
				t.Fatal("managed supervisor exposed mutable tools")
			}
			if rootCalls == 1 {
				return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "a", Name: "delegate_task", Arguments: `{"file_id":"file","background":false}`}, {ID: "b", Name: "delegate_task", Arguments: `{"file_id":"other","background":false}`}}}}, nil
			}
			return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
		}
		childCalls++
		order = append(order, "child")
		for _, tool := range tools {
			if tool.Name == "execute" || tool.Name == "wiki_create_artifact" || tool.Name == "client_secret" {
				t.Fatal("managed child exposed disallowed tool")
			}
		}
		if childCalls == 1 {
			return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "inject", Name: "wiki_delete_artifact", Arguments: `{"artifact_id":"x","expected_revision":1}`}, {ID: "valid", Name: "wiki_confirm_inbox_file", Arguments: `{"path":"inbox/file.md"}`}}}}, nil
		}
		return ProviderResponse{Message: AssistantMessage{Content: "indexed"}}, nil
	})
	runner := &ManagedRunner{Provider: provider, Wiki: &wiki.Service{Domain: domain}, SupervisorModel: "supervisor-model", SubagentModel: "subagent-model"}
	err := runner.RunFile(context.Background(), managedActor(), managedInboxFile())
	if err == nil || !strings.Contains(err.Error(), "already been delegated") {
		t.Fatalf("multiple delegation not explicitly rejected: %v", err)
	}
	if strings.Join(order, ",") != "root,child,child" || strings.Join(domain.calls, ",") != "confirm_inbox_file" {
		t.Fatal(order, domain.calls)
	}
}

func TestManagedBackgroundDeniedBeforeAnySubagent(t *testing.T) {
	calls := 0
	domain := &managedDomain{}
	provider := managedProviderFunc(func(ctx context.Context, _ string, _ []Message, _ []Tool) (ProviderResponse, error) {
		scope, _ := usage.FromContext(ctx)
		if scope.Purpose == "subagent" {
			t.Fatal("background subagent started")
		}
		calls++
		if calls == 1 {
			return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "x", Name: "delegate_task", Arguments: `{"file_id":"file","background":true}`}}}}, nil
		}
		return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
	})
	runner := &ManagedRunner{Provider: provider, Wiki: &wiki.Service{Domain: domain}, SupervisorModel: "supervisor-model", SubagentModel: "subagent-model"}
	if err := runner.RunFile(context.Background(), managedActor(), managedInboxFile()); err == nil || len(domain.calls) != 0 {
		t.Fatal("background delegation accepted", err)
	}
	if err := runner.RunFile(context.Background(), wiki.Actor{}, wiki.AssignedFile{}); err == nil {
		t.Fatal("untrusted actor accepted")
	}
}

func TestManagedValidRuntimeAndDomainFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{true: "provider fails", false: "completes"}[fail], func(t *testing.T) {
			root, child := 0, 0
			domain := &managedDomain{}
			provider := managedProviderFunc(func(ctx context.Context, _ string, _ []Message, _ []Tool) (ProviderResponse, error) {
				scope, _ := usage.FromContext(ctx)
				if scope.Purpose == "orchestrator" {
					root++
					if root == 1 {
						return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
					}
					return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
				}
				child++
				if fail {
					return ProviderResponse{}, errors.New("fake provider failed")
				}
				if child == 1 {
					return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "c", Name: "wiki_confirm_inbox_file", Arguments: `{"path":"inbox/file.md"}`}}}}, nil
				}
				return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
			})
			runner := &ManagedRunner{Provider: provider, Wiki: &wiki.Service{Domain: domain}, SupervisorModel: "supervisor-model", SubagentModel: "subagent-model"}
			err := runner.RunFile(context.Background(), managedActor(), managedInboxFile())
			if (err != nil) != fail {
				t.Fatal(err)
			}
		})
	}
}

func TestManagedRuntimeUsesRoleModelsWithUsageScopes(t *testing.T) {
	for _, role := range []string{"inbox", "outbox"} {
		t.Run(role, func(t *testing.T) {
			calls := []string{}
			supervisorCalls := 0
			provider := managedProviderFunc(func(ctx context.Context, model string, _ []Message, _ []Tool) (ProviderResponse, error) {
				scope, _ := usage.FromContext(ctx)
				calls = append(calls, scope.Purpose+":"+model)
				if scope.Purpose == "orchestrator" {
					supervisorCalls++
					if supervisorCalls == 1 {
						return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "d", Name: "delegate_task", Arguments: `{"file_id":"file"}`}}}}, nil
					}
					return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
				}
				return ProviderResponse{Message: AssistantMessage{Content: "indexed"}}, nil
			})
			actor := managedActor()
			actor.Phase = role
			file := managedInboxFile()
			if role == "outbox" {
				file = wiki.AssignedFile{ID: "file", Path: "inbox/file.md"}
			}
			runner := &ManagedRunner{Provider: provider, Wiki: &wiki.Service{Domain: &managedDomain{}}, SupervisorModel: "supervisor-model", SubagentModel: "subagent-model"}
			if err := runner.RunFile(context.Background(), actor, file); err != nil {
				t.Fatal(err)
			}
			want := "orchestrator:supervisor-model,subagent:subagent-model,orchestrator:supervisor-model"
			if strings.Join(calls, ",") != want {
				t.Fatal(calls)
			}
		})
	}
}

func TestManagedRuntimeRejectsMissingRoleModelsBeforeProvider(t *testing.T) {
	provider := managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
		t.Fatal("provider called with an incomplete role model pair")
		return ProviderResponse{}, nil
	})
	for name, runner := range map[string]*ManagedRunner{
		"no roles":        {Provider: provider, Wiki: &wiki.Service{Domain: &managedDomain{}}},
		"no subagent":     {Provider: provider, Wiki: &wiki.Service{Domain: &managedDomain{}}, SupervisorModel: "supervisor-model"},
		"no supervisor":   {Provider: provider, Wiki: &wiki.Service{Domain: &managedDomain{}}, SubagentModel: "subagent-model"},
		"no wiki service": {Provider: provider, SupervisorModel: "supervisor-model", SubagentModel: "subagent-model"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := runner.RunFile(context.Background(), managedActor(), wiki.AssignedFile{ID: "file"}); err == nil {
				t.Fatal("incomplete managed runtime accepted")
			}
		})
	}
}

func TestManagedInboxRunFileRequiresNewCategoryBeforeProvider(t *testing.T) {
	for name, file := range map[string]wiki.AssignedFile{
		"pending":  {ID: "file", Path: "inbox/file.md"},
		"assigned": {ID: "file", Path: "inbox/file.md", ClassificationStatus: "assigned", CategoryID: "cat", SummaryDescription: "prepared summary"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			provider := managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
				calls++

				return ProviderResponse{}, errors.New("provider must not be called")
			})
			runner := &ManagedRunner{Provider: provider, Wiki: &wiki.Service{Domain: &managedDomain{}}, SupervisorModel: "supervisor-model", SubagentModel: "subagent-model"}
			err := runner.RunFile(context.Background(), managedActor(), file)
			if err == nil || !strings.Contains(err.Error(), "new_category") || calls != 0 {
				t.Fatal(err, calls)
			}
		})
	}
}

func TestWikiToolMatrixSchemasAndReservedCollision(t *testing.T) {
	for _, role := range []string{"inbox", "outbox", "retrieval"} {
		tools := WikiTools(role)
		if len(tools) == 0 {
			t.Fatal(role)
		}
		for _, tool := range tools {
			if !wiki.Allowed(role, tool.Name) {
				t.Fatal(tool)
			}
			encoded, err := json.Marshal(tool.Parameters)
			if err != nil || strings.Contains(string(encoded), `"required":null`) {
				t.Fatal("invalid tool JSON schema", string(encoded), err)
			}
		}
	}
	if len(WikiTools("forged")) != 0 {
		t.Fatal("forged role tools")
	}
	for _, name := range []string{"wiki_delete_raw", "wiki_create_artifact", "execute", "read", "delegate_task", "set_chat_title"} {
		if !reservedTool(name) {
			t.Fatal(name)
		}
	}
	if reservedTool("business_lookup") {
		t.Fatal("ordinary client tool reserved")
	}
}

func TestManagedChildRequiresAssignedCategoryForRawOperations(t *testing.T) {
	cases := []struct {
		name    string
		file    wiki.AssignedFile
		args    string
		allowed bool
	}{
		{name: "create assigned", file: wiki.AssignedFile{ID: "file", ClassificationStatus: "assigned", CategoryID: "cat", SummaryDescription: "summary"}, args: `{"file_id":"file","name":"Topic","description":"Category","entry_description":"summary"}`},
		{name: "upsert new category", file: wiki.AssignedFile{ID: "file", ClassificationStatus: "new_category", SummaryDescription: "summary"}, args: `{"file_id":"file","category_id":"cat","description":"summary"}`},
		{name: "upsert pending", file: wiki.AssignedFile{ID: "file"}, args: `{"file_id":"file","category_id":"cat","description":"summary"}`},
		{name: "upsert mismatched", file: wiki.AssignedFile{ID: "file", ClassificationStatus: "assigned", CategoryID: "cat"}, args: `{"file_id":"file","category_id":"other","description":"summary"}`},
		{name: "upsert assigned", file: wiki.AssignedFile{ID: "file", ClassificationStatus: "assigned", CategoryID: "cat"}, args: `{"file_id":"file","category_id":"cat","description":"summary"}`, allowed: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := []string{}
			domain := ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, action string, _, output any) error {
				calls = append(calls, action)
				if output == nil {
					return nil
				}
				encoded, _ := json.Marshal(map[string]any{"category_id": "cat", "entry_id": "entry", "type": "raw"})
				return json.Unmarshal(encoded, output)
			})
			responses := 0
			provider := managedProviderFunc(func(context.Context, string, []Message, []Tool) (ProviderResponse, error) {
				responses++
				if responses == 1 {
					name := "wiki_upsert_raw_reference"
					if tc.name == "create assigned" {
						name = "wiki_create_category_with_raw"
					}
					return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "call", Name: name, Arguments: tc.args}}}}, nil
				}
				return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
			})
			runner := &ManagedRunner{Provider: provider, Wiki: &wiki.Service{Domain: domain}, SupervisorModel: "supervisor", SubagentModel: "subagent"}
			if _, err := runner.runChild(context.Background(), managedActor(), tc.file); err != nil {
				t.Fatal(err)
			}
			if tc.allowed != (len(calls) == 1) {
				t.Fatalf("domain calls = %v allowed=%v", calls, tc.allowed)
			}
		})
	}
}

func TestOrdinaryChildInjectedHiddenExecuteIsRejected(t *testing.T) {
	team := testTeam(PermissionSet{"read": true}, member("researcher", PermissionSet{"read": true}))
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider([]providerHandler{respondUsage("", 1, 1, delegateCall("d", "read", "Read source", "researcher", "", false)), respondUsage("done", 1, 1)}, []providerHandler{respondUsage("", 1, 1, ToolCall{ID: "injected", Name: "execute", Arguments: `{"code":"steal()","language":"python"}`}), respondUsage("done", 1, 1)})
	executor := newSessionCapableExecutor(sprites.ExecResult{}, 1)
	runtime := newTestRuntime(resolver, provider)
	runtime.SetCodeExecutor(executor)
	if _, err := runtime.ExecuteTurn(context.Background(), testRequest("chat", testUser("read")), &EventBuffer{}); err != nil {
		t.Fatal(err)
	}
	for _, session := range executor.Sessions() {
		if len(session.Execs()) != 0 {
			t.Fatal("hidden execute dispatched")
		}
	}
}

type ordinaryWikiDomain func(context.Context, wiki.Actor, string, any, any) error

func (f ordinaryWikiDomain) Call(ctx context.Context, a wiki.Actor, action string, args, output any) error {
	return f(ctx, a, action, args, output)
}

func TestOrdinaryRetrievalWikiDispatchIsPermissionedAndEmitsTools(t *testing.T) {
	for _, write := range []bool{false, true} {
		t.Run(map[bool]string{false: "readonly", true: "writer"}[write], func(t *testing.T) {
			perms := PermissionSet{"read": true, "write": write}
			child := member("researcher", perms)
			child.Agent.CanWriteKnowledge = write
			resolver := &fakeResolver{team: testTeam(perms, child), defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
			provider := newFakeProvider([]providerHandler{respondUsage("", 1, 1, delegateCall("d", "wiki", "Read catalog", "researcher", "", false)), respondUsage("done", 1, 1)}, []providerHandler{
				func(_ context.Context, call providerCall) (ProviderResponse, error) {
					names := map[string]bool{}
					for _, tool := range call.tools {
						names[tool.Name] = true
					}
					if !names["wiki_list_categories"] || names["wiki_create_artifact"] != write || names["wiki_delete_artifact"] {
						t.Fatal(names)
					}
					return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{{ID: "catalog", Name: "wiki_list_categories", Arguments: `{}`}}}}, nil
				}, respondUsage("done", 1, 1),
			})
			calls := 0
			service := &wiki.Service{Domain: ordinaryWikiDomain(func(_ context.Context, a wiki.Actor, action string, args, output any) error {
				calls++
				if a.Role() != "retrieval" || a.ChatID != "chat" || a.TurnID == "" || a.ClaimToken != "liveclaim" || a.Fence != 7 || action != "list_categories" {
					t.Fatal(a, action)
				}
				*output.(*any) = map[string]any{"categories": []any{}, "catalog_revision": 1}
				return nil
			})}
			rt := newTestRuntime(resolver, provider)
			rt.SetWiki(service)
			buffer := &EventBuffer{}
			request := testRequest("chat", testUser("lookup"))
			request.Claim = &completions.Claim{Token: "liveclaim", Fence: 7}
			if _, err := rt.ExecuteTurn(context.Background(), request, buffer); err != nil {
				t.Fatal(err)
			}
			starts, ends := eventsOfType(buffer.Events(), EventAgentToolStart), eventsOfType(buffer.Events(), EventAgentToolComplete)
			if calls != 1 || len(starts) != 1 || len(ends) != 1 || starts[0].Payload["kind"] != ToolKindKnowledge || ends[0].Payload["is_error"] != false {
				t.Fatal(calls, starts, ends)
			}
		})
	}
}

func TestWikiDispatchErrorsAreStructured(t *testing.T) {
	rt := &Runtime{}
	st := &turnState{req: testRequest("chat"), turnID: "turn"}
	st.req.Claim = &completions.Claim{Token: "liveclaim", Fence: 7}
	for _, tc := range []struct{ args, want string }{{"{", "invalid_args"}, {"{}", "not_configured"}} {
		result, failed := rt.executeWikiTool(context.Background(), st, ToolCall{Name: "wiki_list_categories", Arguments: tc.args})
		if !failed || !strings.Contains(result, tc.want) {
			t.Fatal(result, failed)
		}
	}
	rt.SetWiki(&wiki.Service{Domain: ordinaryWikiDomain(func(context.Context, wiki.Actor, string, any, any) error {
		return &wiki.DomainError{Code: "source_unavailable"}
	})})
	if result, failed := rt.executeWikiTool(context.Background(), st, ToolCall{Name: "wiki_list_categories", Arguments: "{}"}); !failed || !strings.Contains(result, "source_unavailable") {
		t.Fatal(result, failed)
	}
	rt.SetWiki(&wiki.Service{Domain: ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, _ string, _ any, output any) error {
		*output.(*any) = make(chan int)
		return nil
	})})
	if result, failed := rt.executeWikiTool(context.Background(), st, ToolCall{Name: "wiki_list_categories", Arguments: "{}"}); !failed || !strings.Contains(result, "invalid_result") {
		t.Fatal(result, failed)
	}
}

func TestLegacyKnowledgeToolsCannotTraverseIntoManagedRAW(t *testing.T) {
	fs := fakesystem.NewMemory("workspace")
	if err := fs.Write(context.Background(), "/wiki/raw/source.md", []byte("protected")); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{}
	for _, name := range []string{"wiki_read", "wiki_write", "skill_read", "skill_write"} {
		for _, path := range []string{"../wiki/raw/source.md", "/wiki/raw/source.md", `..\wiki\raw\source.md`} {
			args, _ := json.Marshal(map[string]any{"page": path, "name": path, "content": "overwritten"})
			result, _, failed, _ := rt.executeSubagentTool(context.Background(), fs, nil, ToolCall{Name: name, Arguments: string(args)})
			if !failed || !strings.Contains(result, "invalid_path") {
				t.Fatal(name, path, result)
			}
		}
	}
	content, err := fs.Read(context.Background(), "/wiki/raw/source.md")
	if err != nil || string(content) != "protected" {
		t.Fatal(string(content), err)
	}
}
