package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

func localOp(tool, arguments string) *LocalOperation {
	return &LocalOperation{Tool: tool, Arguments: json.RawMessage(arguments)}
}

func localDelegateOp(subagentType, source, model string) *LocalOperation {
	return &LocalOperation{
		Tool:           "delegate_task",
		Arguments:      json.RawMessage(`{"prompt":"p","subagent_type":"` + subagentType + `"}`),
		ExpectedSource: source,
		ExpectedModel:  model,
	}
}

func localMemberOp(tool, arguments, memberName string) *LocalOperation {
	op := localOp(tool, arguments)
	op.Member = memberName
	return op
}

func TestParseLocalOperationWhitelist(t *testing.T) {
	t.Parallel()
	valid := []struct{ tool, args string }{
		{"wiki_ls", `{}`},
		{"wiki_read", `{"page":"alpha.md"}`},
		{"wiki_list_categories", `{}`},
		{"wiki_get_category_index", `{"category_id":"cat_1","type":"raw","from":1,"to":3}`},
		{"wiki_search_artifacts", `{"query":"alpha"}`},
		{"wiki_read_artifact", `{"artifact_id":"art_1"}`},
		{"list", `{"path":"/wiki"}`},
		{"list", `{"path":"/wiki/sub/../sub"}`},
		{"calculator", `{"expression":"2 + 3 * 4"}`},
		{"exa_search", `{"query":"atlas"}`},
		{"delegate_task", `{"description":"d","prompt":"p","subagent_type":"researcher"}`},
		{"delegate_task", `{"prompt":"p","subagent_type":"researcher","background":false}`},
	}
	for _, tc := range valid {
		if _, err := ParseLocalOperation(tc.tool, json.RawMessage(tc.args)); err != nil {
			t.Errorf("ParseLocalOperation(%q, %s) error = %v, want valid", tc.tool, tc.args, err)
		}
	}
	invalid := []struct{ tool, args string }{
		{"execute", `{"code":"x","language":"go"}`},
		{"wiki_write", `{"page":"a","content":"b"}`},
		{"wiki_delete_artifact", `{"mutation_id":"m","artifact_id":"a","expected_revision":1}`},
		{"exa_contents", `{"urls":["https://example.com"]}`},
		{"read", `{"path":"/wiki/a.md"}`},
		{"write", `{"path":"/wiki/a.md","content":"b"}`},
		{"cron", `{}`},
		{"wiki_ls", `{"path":"/wiki"}`},
		{"wiki_read", `{}`},
		{"wiki_read", `{"page":"a","extra":1}`},
		{"wiki_read", `{"page":1}`},
		{"wiki_read", `{"page":"a","page":"b"}`},
		{"wiki_get_category_index", `{"category_id":"c","from":3,"to":1}`},
		{"wiki_get_category_index", `{"category_id":"c","type":"other"}`},
		{"wiki_get_category_index", `{"category_id":"c","from":1.5}`},
		{"list", `{"path":"/skills"}`},
		{"list", `{"path":"/wiki/../MEMORY.md"}`},
		{"list", `{"path":"relative/wiki"}`},
		{"calculator", `{"expression":""}`},
		{"exa_search", `{"query":"x","num_results":3}`},
		{"delegate_task", `{"prompt":"p","subagent_type":"researcher","background":true}`},
		{"delegate_task", `{"prompt":"p","subagent_type":"researcher","task_id":"cmpl_1"}`},
		{"delegate_task", `{"prompt":"p","subagent_type":"researcher","scheduling":"sequential"}`},
		{"delegate_task", `{"subagent_type":"researcher"}`},
		{"delegate_task", `{"prompt":"p"}`},
		{"delegate_task", `{"prompt":"p","subagent_type":"researcher","model":"other"}`},
		{"wiki_ls", `["/wiki"]`},
		{"wiki_ls", `"x"`},
		{"wiki_ls", ``},
		{"", `{}`},
	}
	for _, tc := range invalid {
		_, err := ParseLocalOperation(tc.tool, json.RawMessage(tc.args))
		var invalidErr *LocalOperationError
		if !errors.As(err, &invalidErr) {
			t.Errorf("ParseLocalOperation(%q, %s) error = %v, want LocalOperationError", tc.tool, tc.args, err)
		}
	}
}

func TestLocalOperationBillable(t *testing.T) {
	t.Parallel()
	project := member("researcher", nil)
	project.Agent.Model = "exact-child-model"
	client := member("localist", nil)
	client.Agent.Config = map[string]any{PlanModelConfigKey: "gpt-local"}
	team := testTeam(nil, project, client)

	billable, err := LocalOperationBillable(*localDelegateOp("researcher", "project", "exact-child-model"), team)
	if err != nil || !billable {
		t.Fatalf("project delegate billable = %v, %v; want true, nil", billable, err)
	}
	if _, err := LocalOperationBillable(*localDelegateOp("localist", "client", "gpt-local"), team); !errors.Is(err, ErrLocalClientAssignment) {
		t.Fatalf("client delegate error = %v, want ErrLocalClientAssignment", err)
	}
	if _, err := LocalOperationBillable(*localDelegateOp("outsider", "project", "exact-child-model"), team); !errors.Is(err, ErrLocalUnknownMember) {
		t.Fatalf("unknown delegate member error = %v, want ErrLocalUnknownMember", err)
	}
	mismatches := []*LocalOperation{
		localDelegateOp("researcher", "client", "gpt-local"),
		localDelegateOp("researcher", "project", "other-model"),
		localDelegateOp("localist", "project", "exact-child-model"),
		localDelegateOp("localist", "client", "other-local"),
	}
	for _, op := range mismatches {
		if _, err := LocalOperationBillable(*op, team); !errors.Is(err, ErrLocalExpectationMismatch) {
			t.Fatalf("mismatched delegate %s/%s error = %v, want ErrLocalExpectationMismatch", op.Arguments, op.ExpectedSource, err)
		}
	}
	broken := member("broken", nil)
	broken.Agent.Config = map[string]any{PlanModelConfigKey: 42}
	brokenTeam := testTeam(nil, broken)
	if _, err := LocalOperationBillable(*localDelegateOp("broken", "client", "gpt-local"), brokenTeam); !errors.Is(err, ErrClientInferenceUnavailable) {
		t.Fatalf("malformed plan delegate error = %v, want ErrClientInferenceUnavailable", err)
	}
	billable, err = LocalOperationBillable(*localOp("exa_search", `{"query":"x"}`), team)
	if err != nil || !billable {
		t.Fatalf("exa_search billable = %v, %v; want true, nil", billable, err)
	}
	billable, err = LocalOperationBillable(*localOp("calculator", `{"expression":"1+1"}`), team)
	if err != nil || billable {
		t.Fatalf("calculator billable = %v, %v; want false, nil", billable, err)
	}
}

func TestLocalOperationCalculatorWithoutProviderCall(t *testing.T) {
	t.Parallel()
	team := testTeam(PermissionSet{"calculator": true})
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model"}}
	provider := newFakeProvider(nil, nil)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	req := testRequest("cht_local_calc", testUser("user history that must not reach a model"))
	req.LocalOperation = localOp("calculator", `{"expression":"2 + 3 * 4"}`)
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
	dones := eventsOfType(buf.Events(), EventAgentTextDone)
	if len(dones) != 1 || dones[0].Payload["text"] != "14" {
		t.Fatalf("agent.text.done = %+v, want one root done with text 14", dones)
	}
	if len(eventsOfType(buf.Events(), EventTurnCompleted)) != 1 {
		t.Fatalf("turn.completed missing in %v", buf.Events())
	}
	if len(eventsOfType(buf.Events(), EventAgentStarted)) != 1 {
		t.Fatalf("agent.started count = %d, want root only", len(eventsOfType(buf.Events(), EventAgentStarted)))
	}
}

func TestLocalOperationWikiLsAndPermissionGate(t *testing.T) {
	t.Parallel()
	fs := fakesystem.NewMemory("wsp_1")
	if err := fs.Write(context.Background(), "/wiki/alpha.md", []byte("alpha")); err != nil {
		t.Fatalf("seed wiki: %v", err)
	}
	if err := fs.Write(context.Background(), "/wiki/beta.md", []byte("beta")); err != nil {
		t.Fatalf("seed wiki: %v", err)
	}

	allowed := testTeam(PermissionSet{"list": true})
	rt := newTestRuntime(&fakeResolver{team: allowed, defaults: map[string]string{RoleOrchestrator: "orch-model"}}, newFakeProvider(nil, nil))
	rt.SetFilesystem(fs)
	buf := &EventBuffer{}
	req := testRequest("cht_local_wiki", testUser("history"))
	req.LocalOperation = localOp("wiki_ls", `{}`)
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	dones := eventsOfType(buf.Events(), EventAgentTextDone)
	if len(dones) != 1 {
		t.Fatalf("agent.text.done count = %d, want 1", len(dones))
	}
	if text, _ := dones[0].Payload["text"].(string); !strings.Contains(text, "alpha.md") || !strings.Contains(text, "beta.md") {
		t.Fatalf("wiki_ls text = %q, want alpha.md and beta.md", text)
	}
	toolDone := eventsOfType(buf.Events(), EventAgentToolComplete)
	if len(toolDone) != 1 || toolDone[0].Payload["is_error"] != false {
		t.Fatalf("agent.tool.complete = %+v, want one non-error completion", toolDone)
	}

	denied := testTeam(nil)
	rtDenied := newTestRuntime(&fakeResolver{team: denied, defaults: map[string]string{RoleOrchestrator: "orch-model"}}, newFakeProvider(nil, nil))
	rtDenied.SetFilesystem(fs)
	bufDenied := &EventBuffer{}
	reqDenied := testRequest("cht_local_wiki_denied", testUser("history"))
	reqDenied.LocalOperation = localOp("wiki_ls", `{}`)
	if _, err := rtDenied.ExecuteTurn(context.Background(), reqDenied, bufDenied); err != nil {
		t.Fatalf("ExecuteTurn denied() error = %v", err)
	}
	deniedDones := eventsOfType(bufDenied.Events(), EventAgentTextDone)
	if len(deniedDones) != 1 {
		t.Fatalf("agent.text.done count = %d, want 1", len(deniedDones))
	}
	if text, _ := deniedDones[0].Payload["text"].(string); !strings.Contains(text, "permission_denied") {
		t.Fatalf("denied wiki_ls text = %q, want permission_denied", text)
	}
}

func TestLocalOperationDelegateProjectChildFreshAndExactModel(t *testing.T) {
	t.Parallel()
	researcher := member("researcher", nil)
	researcher.Agent.Model = "exact-child-model"
	team := testTeam(nil, researcher)
	resolver := &fakeResolver{team: team, defaults: map[string]string{
		RoleOrchestrator: "orch-model",
		RoleSubagent:     "sub-model",
	}}
	provider := newFakeProvider(nil, []providerHandler{
		respondUsage("child result", 11, 13),
	})
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	req := testRequest("cht_local_delegate", testUser("stale local history must not reach the child"))
	req.LocalOperation = &LocalOperation{Tool: "delegate_task", Arguments: json.RawMessage(`{"description":"Look up alpha","prompt":"Find alpha now","subagent_type":"researcher"}`), ExpectedSource: "project", ExpectedModel: "exact-child-model"}
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	if got := len(provider.ParentCalls()); got != 0 {
		t.Fatalf("parent/root provider calls = %d, want 0", got)
	}
	if got := len(provider.TitleCalls()); got != 0 {
		t.Fatalf("title provider calls = %d, want 0", got)
	}
	childCalls := provider.ChildCalls()
	if len(childCalls) != 1 {
		t.Fatalf("child provider calls = %d, want 1", len(childCalls))
	}
	if childCalls[0].model != "exact-child-model" {
		t.Fatalf("child model = %q, want exact-child-model", childCalls[0].model)
	}
	users := userMessages(childCalls[0])
	if len(users) != 1 || users[0].Content != "Find alpha now" {
		t.Fatalf("child user messages = %+v, want only the exact delegated prompt", users)
	}
	delegates := eventsOfType(buf.Events(), EventAgentDelegated)
	if len(delegates) != 1 || delegates[0].Payload["mode"] != "foreground" || delegates[0].Payload["child_name"] != "researcher" || delegates[0].Payload["task"] != "Find alpha now" {
		t.Fatalf("agent.delegated = %+v, want one foreground researcher delegation", delegates)
	}
	childDones := make([]Event, 0)
	for _, e := range eventsOfType(buf.Events(), EventAgentTextDone) {
		if e.Agent != nil && e.Agent.Name == "researcher" {
			childDones = append(childDones, e)
		}
	}
	if len(childDones) != 1 || childDones[0].Payload["text"] != "child result" {
		t.Fatalf("child agent.text.done = %+v, want child result", childDones)
	}
	if completion.Usage.PromptTokens != 11 || completion.Usage.CompletionTokens != 13 {
		t.Fatalf("aggregated usage = %+v, want child usage 11/13", completion.Usage)
	}
	if len(eventsOfType(buf.Events(), EventTurnCompleted)) != 1 {
		t.Fatalf("turn.completed missing")
	}
}

func TestLocalOperationExaSearchMeteredWithoutProviderCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"requestId":"req_local","results":[{"title":"A","url":"https://a.example"}],"costDollars":0.003}`))
	}))
	defer server.Close()
	oldURL, oldTimeout := exaBaseURL, exaRequestTimeout
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL, exaRequestTimeout = oldURL, oldTimeout })
	t.Setenv("EXA_API_KEY", "test-key")

	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	team := testTeam(PermissionSet{"websearch": true})
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model"}}
	provider := newFakeProvider(nil, nil)
	rt := newTestRuntime(resolver, provider)
	rt.SetMetering(recorder, ledger, "acc")
	buf := &EventBuffer{}

	req := testRequest("cht_local_exa", testUser("history"))
	req.LocalOperation = localOp("exa_search", `{"query":"golang"}`)
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
	dones := eventsOfType(buf.Events(), EventAgentTextDone)
	if len(dones) != 1 {
		t.Fatalf("agent.text.done count = %d, want 1", len(dones))
	}
	if text, _ := dones[0].Payload["text"].(string); !strings.Contains(text, "Cost: $0.0030") {
		t.Fatalf("exa_search text = %q, want metered cost line", text)
	}
	if len(recorder.begin) == 0 || recorder.begin[0].Provider != "exa" || recorder.begin[0].Scope.Purpose != "exa_search" {
		t.Fatalf("meter intents = %+v, want exa_search reservation", recorder.begin)
	}
	if len(ledger.settled) != 1 {
		t.Fatalf("settled = %v, want one settlement", ledger.settled)
	}
}

func TestLocalOperationDelegateClientMemberNeverRunsServerChild(t *testing.T) {
	t.Parallel()
	localist := member("localist", nil)
	localist.Agent.Config = map[string]any{PlanModelConfigKey: "gpt-local"}
	team := testTeam(nil, localist)
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	provider := newFakeProvider(nil, nil)
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}

	req := testRequest("cht_local_client_delegate", testUser("history"))
	req.LocalOperation = localDelegateOp("localist", "client", "gpt-local")
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded with structured tool error text", completion.Status)
	}
	if got := provider.CallCount(); got != 0 {
		t.Fatalf("provider calls = %d, want 0", got)
	}
	dones := eventsOfType(buf.Events(), EventAgentTextDone)
	if len(dones) != 1 {
		t.Fatalf("agent.text.done count = %d, want 1", len(dones))
	}
	if text, _ := dones[0].Payload["text"].(string); !strings.Contains(text, "client_inference_unavailable") {
		t.Fatalf("client delegate text = %q, want client_inference_unavailable", text)
	}
	if len(eventsOfType(buf.Events(), EventAgentDelegated)) != 0 {
		t.Fatalf("agent.delegated must not fire for a client member")
	}
}

func TestNormalizeLocalOperationHeader(t *testing.T) {
	t.Parallel()
	delegate := func(source, model, memberName string) LocalOperation {
		op := *localDelegateOp("researcher", source, model)
		op.Member = memberName
		return op
	}
	valid := []LocalOperation{
		delegate("project", "exact-child-model", ""),
		delegate("client", "gpt-local", "researcher"),
		*localMemberOp("calculator", `{"expression":"1+1"}`, "researcher"),
		*localOp("calculator", `{"expression":"1+1"}`),
	}
	for _, op := range valid {
		if _, err := NormalizeLocalOperation(op); err != nil {
			t.Fatalf("NormalizeLocalOperation(%+v) error = %v, want valid", op, err)
		}
	}
	invalid := []LocalOperation{
		delegate("", "", ""),
		delegate("project", "", ""),
		delegate("server", "model", ""),
		delegate("project", " model", ""),
		delegate("project", "model", "localist"),
		func() LocalOperation {
			op := *localOp("calculator", `{"expression":"1+1"}`)
			op.ExpectedSource = "project"
			op.ExpectedModel = "model"
			return op
		}(),
		func() LocalOperation {
			op := *localMemberOp("calculator", `{"expression":"1+1"}`, " researcher")
			return op
		}(),
	}
	for _, op := range invalid {
		if _, err := NormalizeLocalOperation(op); err == nil {
			t.Fatalf("NormalizeLocalOperation(%+v) error = nil, want invalid", op)
		}
	}
}

func TestLocalOperationDelegateMismatchNeverCallsProvider(t *testing.T) {
	t.Parallel()
	researcher := member("researcher", nil)
	researcher.Agent.Model = "exact-child-model"
	localist := member("localist", nil)
	localist.Agent.Config = map[string]any{PlanModelConfigKey: "gpt-local"}
	cas := []*LocalOperation{
		localDelegateOp("researcher", "client", "gpt-local"),
		localDelegateOp("researcher", "project", "wrong-model"),
		localDelegateOp("localist", "project", "exact-child-model"),
		localDelegateOp("localist", "client", "wrong-local"),
		localOp("delegate_task", `{"prompt":"p","subagent_type":"researcher"}`),
	}
	for _, op := range cas {
		team := testTeam(nil, researcher, localist)
		resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
		provider := newFakeProvider(nil, nil)
		rt := newTestRuntime(resolver, provider)
		buf := &EventBuffer{}
		req := testRequest("cht_local_mismatch", testUser("history"))
		req.LocalOperation = op
		completion, _ := rt.ExecuteTurn(context.Background(), req, buf)
		if completion.Status == StatusSucceeded {
			t.Fatalf("mismatched delegate %s/%s succeeded, want failed turn", op.ExpectedSource, op.ExpectedModel)
		}
		if got := provider.CallCount(); got != 0 {
			t.Fatalf("provider calls = %d, want 0 for mismatched delegate", got)
		}
		if len(eventsOfType(buf.Events(), EventAgentDelegated)) != 0 {
			t.Fatalf("agent.delegated must not fire for mismatched delegate")
		}
	}
}

func TestLocalOperationMemberDirectUsesDerivedPermissions(t *testing.T) {
	t.Parallel()
	fs := fakesystem.NewMemory("wsp_1")
	if err := fs.Write(context.Background(), "/wiki/alpha.md", []byte("alpha")); err != nil {
		t.Fatalf("seed wiki: %v", err)
	}
	reader := member("reader", PermissionSet{"read": true})
	calc := member("calc", PermissionSet{"calculator": true})
	broken := member("broken", PermissionSet{"calculator": true})
	broken.Agent.Config = map[string]any{PlanModelConfigKey: 42}
	team := testTeam(PermissionSet{"list": true, "calculator": true}, reader, calc, broken)
	cases := []struct {
		name    string
		op      *LocalOperation
		want    string
		wantErr bool
	}{
		{"member calculator allowed by intersection", localMemberOp("calculator", `{"expression":"2 + 3 * 4"}`, "calc"), "14", false},
		{"member wiki_ls denied without child list", localMemberOp("wiki_ls", `{}`, "reader"), "permission_denied", false},
		{"unknown member denied", localMemberOp("calculator", `{"expression":"1+1"}`, "outsider"), "", true},
		{"unchecked member mismatch denied", localMemberOp("calculator", `{"expression":"1+1"}`, "calc "), "", true},
		{"malformed plan member denied", localMemberOp("calculator", `{"expression":"1+1"}`, "broken"), "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model"}}
			provider := newFakeProvider(nil, nil)
			rt := newTestRuntime(resolver, provider)
			rt.SetFilesystem(fs)
			buf := &EventBuffer{}
			req := testRequest("cht_local_member", testUser("history"))
			req.LocalOperation = tc.op
			completion, err := rt.ExecuteTurn(context.Background(), req, buf)
			if tc.wantErr {
				if completion.Status == StatusSucceeded {
					t.Fatalf("completion succeeded, want failed turn")
				}
				if err == nil {
					t.Fatalf("ExecuteTurn() error = nil, want failed-turn error")
				}
			} else {
				if err != nil {
					t.Fatalf("ExecuteTurn() error = %v", err)
				}
				if completion.Status != StatusSucceeded {
					t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
				}
				dones := eventsOfType(buf.Events(), EventAgentTextDone)
				if len(dones) != 1 {
					t.Fatalf("agent.text.done count = %d, want 1", len(dones))
				}
				text, _ := dones[0].Payload["text"].(string)
				if tc.want != "" && !strings.Contains(text, tc.want) {
					t.Fatalf("text = %q, want containing %q", text, tc.want)
				}
			}
			if got := provider.CallCount(); got != 0 {
				t.Fatalf("provider calls = %d, want 0", got)
			}
		})
	}
}

func TestBoundLocalOperationResultUTF8Safe(t *testing.T) {
	t.Parallel()
	out := boundLocalOperationResult(strings.Repeat("é", 200000))
	if !utf8.ValidString(out) {
		t.Fatal("bounded multibyte result is not valid UTF-8")
	}
	if len(out) > maxLocalOperationResultBytes || !strings.HasSuffix(out, "[truncated]") {
		t.Fatalf("bounded result len = %d, want <= %d with truncation marker", len(out), maxLocalOperationResultBytes)
	}
	invalid := boundLocalOperationResult(strings.Repeat("\xff", 300000))
	if !utf8.ValidString(invalid) || len(invalid) > maxLocalOperationResultBytes {
		t.Fatalf("bounded invalid-byte result valid=%v len=%d, want valid UTF-8 within bound", utf8.ValidString(invalid), len(invalid))
	}
	if got := boundLocalOperationResult("short"); got != "short" {
		t.Fatalf("short result = %q, want unchanged", got)
	}
}

func TestLocalOperationWikiReadBoundsBeforeEmit(t *testing.T) {
	t.Parallel()
	fs := fakesystem.NewMemory("wsp_1")
	body := strings.Repeat("é", 200000)
	if err := fs.Write(context.Background(), "/wiki/big.md", []byte(body)); err != nil {
		t.Fatalf("seed wiki: %v", err)
	}
	team := testTeam(PermissionSet{"read": true})
	rt := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model"}}, newFakeProvider(nil, nil))
	rt.SetFilesystem(fs)
	buf := &EventBuffer{}
	req := testRequest("cht_local_big", testUser("history"))
	req.LocalOperation = localOp("wiki_read", `{"page":"big.md"}`)
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	toolDone := eventsOfType(buf.Events(), EventAgentToolComplete)
	if len(toolDone) != 1 {
		t.Fatalf("agent.tool.complete count = %d, want 1", len(toolDone))
	}
	result, _ := toolDone[0].Payload["result"].(string)
	if !utf8.ValidString(result) || len(result) > maxLocalOperationResultBytes || !strings.HasSuffix(result, "[truncated]") {
		t.Fatalf("tool.complete result valid=%v len=%d, want bounded valid UTF-8 with marker", utf8.ValidString(result), len(result))
	}
	dones := eventsOfType(buf.Events(), EventAgentTextDone)
	if len(dones) != 1 {
		t.Fatalf("agent.text.done count = %d, want 1", len(dones))
	}
	text, _ := dones[0].Payload["text"].(string)
	if !utf8.ValidString(text) || len(text) > maxLocalOperationResultBytes {
		t.Fatalf("text.done len = %d valid=%v, want bounded valid UTF-8", len(text), utf8.ValidString(text))
	}
}

func TestLocalOperationExaMemberDeniedNoMeterNoCall(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"requestId":"req_local","results":[]}`))
	}))
	defer server.Close()
	oldURL, oldTimeout := exaBaseURL, exaRequestTimeout
	exaBaseURL = server.URL
	t.Cleanup(func() { exaBaseURL, exaRequestTimeout = oldURL, oldTimeout })
	t.Setenv("EXA_API_KEY", "test-key")
	recorder := &fakeMeterRecorder{}
	ledger := &fakeMeterLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 500, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	noWeb := member("no_web", PermissionSet{"calculator": true})
	team := testTeam(PermissionSet{"websearch": true}, noWeb)
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model"}}
	provider := newFakeProvider(nil, nil)
	rt := newTestRuntime(resolver, provider)
	rt.SetMetering(recorder, ledger, "acc")
	buf := &EventBuffer{}
	req := testRequest("cht_local_exa_member", testUser("history"))
	req.LocalOperation = localMemberOp("exa_search", `{"query":"golang"}`, "no_web")
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded with permission-denied tool text", completion.Status)
	}
	dones := eventsOfType(buf.Events(), EventAgentTextDone)
	if len(dones) != 1 {
		t.Fatalf("agent.text.done count = %d, want 1", len(dones))
	}
	if text, _ := dones[0].Payload["text"].(string); !strings.Contains(text, "permission_denied") {
		t.Fatalf("exa member text = %q, want permission_denied", text)
	}
	if len(recorder.begin) != 0 || len(ledger.settled) != 0 {
		t.Fatalf("meter begins/settled = %d/%d, want none", len(recorder.begin), len(ledger.settled))
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("exa server hits = %d, want 0", got)
	}
}

type pinnedModelCountingResolver struct {
	*fakeResolver
	mu    sync.Mutex
	calls int
}

func (r *pinnedModelCountingResolver) ResolveMemberModel(context.Context, AgentDefinition, string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.calls == 1 {
		return "exact-child-model", nil
	}
	return "drifted-default-model", nil
}

func (r *pinnedModelCountingResolver) resolveCalls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func TestLocalOperationDelegateUsesPinnedModelWithoutSecondResolve(t *testing.T) {
	t.Parallel()
	researcher := member("researcher", nil)
	researcher.Agent.Model = "exact-child-model"
	team := testTeam(nil, researcher)
	base := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}}
	resolver := &pinnedModelCountingResolver{fakeResolver: base}
	provider := newFakeProvider(nil, []providerHandler{respondUsage("child result", 11, 13)})
	rt := newTestRuntime(resolver, provider)
	buf := &EventBuffer{}
	req := testRequest("cht_local_pinned", testUser("history"))
	req.LocalOperation = &LocalOperation{Tool: "delegate_task", Arguments: json.RawMessage(`{"description":"Look up alpha","prompt":"Find alpha now","subagent_type":"researcher"}`), ExpectedSource: "project", ExpectedModel: "exact-child-model"}
	completion, err := rt.ExecuteTurn(context.Background(), req, buf)
	if err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if completion.Status != StatusSucceeded {
		t.Fatalf("completion.Status = %q, want succeeded", completion.Status)
	}
	childCalls := provider.ChildCalls()
	if len(childCalls) != 1 || childCalls[0].model != "exact-child-model" {
		t.Fatalf("child calls = %+v, want one call with the pinned exact-child-model", childCalls)
	}
	if got := resolver.resolveCalls(); got != 1 {
		t.Fatalf("ResolveMemberModel calls = %d, want exactly 1 threaded to executeChild", got)
	}
}

func TestLocalOperationDelegateRejectsBackgroundAndResumeArgs(t *testing.T) {
	t.Parallel()
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, newFakeProvider(nil, nil))
	st := &turnState{rt: rt, ctx: context.Background(), team: testTeam(nil, member("researcher", nil))}
	for name, arguments := range map[string]string{
		"background":      `{"description":"Look","prompt":"Find","subagent_type":"researcher","background":true}`,
		"task_id":         `{"description":"Look","prompt":"Find","subagent_type":"researcher","task_id":"cmpl_1"}`,
		"scheduling":      `{"description":"Look","prompt":"Find","subagent_type":"researcher","scheduling":"parallel"}`,
		"background_task": `{"description":"Look","prompt":"Find","subagent_type":"researcher","background":true,"task_id":"cmpl_1"}`,
	} {
		op := LocalOperation{Tool: "delegate_task", Arguments: json.RawMessage(arguments)}
		content, fatal, err := rt.executeLocalDelegateOperation(st, op)
		if err != nil || fatal {
			t.Fatalf("%s: executeLocalDelegateOperation() fatal=%v error=%v, want a structured tool error", name, fatal, err)
		}
		if !strings.Contains(content, "invalid_local_operation") {
			t.Fatalf("%s: content = %q, want invalid_local_operation", name, content)
		}
	}
}
