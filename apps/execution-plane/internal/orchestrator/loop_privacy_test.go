package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

func TestParentLoopInitialDrainPrivacyFailureSkipsModelWork(t *testing.T) {
	t.Parallel()

	_, turn := newPrivacyRuntimeTurn(t, &detachedToggleAnalyzer{}, "cht_1", "cmpl_1")
	inbox := NewDeliveryInbox(1)
	if err := inbox.Admit(context.Background(), SyntheticInput{Content: "report [EMAIL_999]"}, nil, nil); err != nil {
		t.Fatalf("Admit() error = %v", err)
	}
	provider := newFakeProvider(nil, nil)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil, member("researcher", nil))}, provider)
	request := testRequest("cht_1", testUser("hello"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	request.DeliveryInbox = inbox
	var events EventBuffer
	completion, err := rt.ExecuteTurn(context.Background(), request, &events)
	if !errors.Is(err, ErrPrivacyBoundary) {
		t.Fatalf("ExecuteTurn() error = %v, want privacy boundary failure", err)
	}
	if completion.Status != StatusFailed {
		t.Fatalf("completion status = %s, want failed", completion.Status)
	}
	if calls := provider.Calls(); len(calls) != 0 {
		t.Fatalf("provider calls = %d, want 0 (model work must not run when the initial drain fails)", len(calls))
	}
	failedEvent, ok := lastEventOfType(events.Events(), EventTurnFailed)
	if !ok || failedEvent.Payload["code"] != "pii_protection_failed" {
		t.Fatalf("terminal event = %+v, want pii_protection_failed", failedEvent)
	}
}

func TestPrepareToolDispatchRejectsEntireUnsafeBatchWithoutMutatingProposals(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	proposals := []ToolCall{
		{ID: "call_1", Name: "lookup", Arguments: `{"name":"Din Din"}`},
		{ID: "call_2", Name: "lookup", Arguments: `{"account":123456789}`},
	}
	ctx := context.Background()
	protected, err := prepareToolDispatch(ctx, turn, proposals)
	if !errors.Is(err, ErrPrivacyBoundary) || protected != nil {
		t.Fatalf("unsafe batch returned outbound calls: %+v, error=%v", protected, err)
	}
	protected, err = prepareToolDispatch(ctx, turn, proposals[:1])
	if err != nil || len(protected) != 1 || protected[0].Arguments != `{"name":"[ORG_1]"}` {
		t.Fatalf("dispatch copy=%+v error=%v", protected, err)
	}
	if proposals[0].Arguments != `{"name":"Din Din"}` || proposals[1].Arguments != `{"account":123456789}` {
		t.Fatalf("provider proposals changed: %+v", proposals)
	}
}

func TestProtectedNativeListingKeepsFilenameAndReadMasksFileBody(t *testing.T) {
	ctx := context.Background()
	turn := newTrustTurn(t, trustProjectA)
	fs := fakesystem.NewMemory("wsp_1")
	const name = "alice@example.test.txt"
	const path = "/" + name
	if err := fs.Write(ctx, path, []byte("Contact alice@example.test")); err != nil {
		t.Fatal(err)
	}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate", Name: "delegate_task", Arguments: `{"description":"Find file","prompt":"Read the file","subagent_type":"researcher"}`}),
		respond("done"),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "listing", Name: "list", Arguments: `{"path":"/"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "read_file", Name: "read", Arguments: `{"path":"/alice@example.test.txt"}`}),
		respond("found"),
	})
	perms := PermissionSet{"read": true, "list": true}
	rt := newTestRuntime(&fakeResolver{team: testTeam(perms, member("researcher", perms))}, provider)
	req := testRequest("cht_1", testUser("Find a file"))
	req.Anonymize, req.PrivacyTurn, req.CompletionID, req.Filesystem = true, turn, "cmpl_1", fs
	req.ProjectID = trustProjectA
	var events EventBuffer
	if completion, err := rt.ExecuteTurn(ctx, req, &events); err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v err=%v", completion, err)
	}
	calls := provider.ChildCalls()
	if len(calls) != 3 {
		t.Fatalf("child made %d calls, want listing and read round trips", len(calls))
	}
	var listed, fileContents string
	var fileArgument bool
	for _, msg := range calls[2].messages {
		if msg.Role == "tool" && msg.ToolCallID == "listing" {
			listed = msg.Content
		}
		if msg.Role == "tool" && msg.ToolCallID == "read_file" {
			fileContents = msg.Content
		}
		for _, call := range msg.ToolCalls {
			if call.ID == "read_file" {
				fileArgument = strings.Contains(call.Arguments, name)
			}
		}
	}
	if !strings.Contains(listed, name) || !fileArgument || fileContents != "Contact [EMAIL_1]" {
		t.Fatalf("listing=%q exact filename=%v read result=%q", listed, fileArgument, fileContents)
	}
}

func TestFreshProtectedChartProposalStopsBeforeClientToolDispatchOnUnsafeOperand(t *testing.T) {
	_, turn := newPrivacyRuntimeTurn(t, &detachedToggleAnalyzer{}, "cht_1", "cmpl_1")
	ctx := context.Background()
	const safe = `{"type":"bar","title":"Projected series","labels":["A","B"],"version":1,"datasets":[{"label":"Amount","data":[-2.5,3]}]}`
	const unsafe = `{"type":"bar","title":"Projected series","labels":["A","B"],"version":1,"datasets":[{"label":"Amount","data":[-2.5,123456789]}]}`
	if proposal, err := prepareToolDispatch(ctx, turn, []ToolCall{clientToolCall("call_fixture", "render_chart", safe)}); err != nil || len(proposal) != 1 {
		t.Fatalf("ordinary chart operands rejected: %v", err)
	}

	logs := captureAssistantDiagnosticLog(t)
	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "render_chart"}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, clientToolCall("call_fixture", "render_chart", unsafe)),
	}, nil)
	signer := &privacySigningCapture{}
	rt := newTestRuntime(&fakeResolver{team: team}, provider)
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("render_chart", 50*time.Millisecond)}})
	req := testRequest("cht_1", testUser("Create synthetic data chart"))
	req.ProjectID = trustProjectA
	req.CompletionID, req.Anonymize, req.PrivacyTurn = "cmpl_1", true, turn
	req.ClientTools = clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")
	var buffer EventBuffer
	completion, err := rt.ExecuteTurn(ctx, req, &buffer)
	if !errors.Is(err, ErrPrivacyBoundary) || completion.Status != StatusFailed {
		t.Fatalf("unsafe chart did not fail closed: status=%s error=%v", completion.Status, err)
	}
	for i, event := range buffer.Events() {
		if event.Type == EventAgentToolRequest || event.Type == EventAgentToolResult {
			t.Fatalf("tool event escaped the dispatch boundary at index %d", i)
		}
	}
	failed, ok := lastEventOfType(buffer.Events(), EventTurnFailed)
	if !ok || failed.Payload["code"] != "pii_protection_failed" || signer.payload != "" {
		t.Fatal("expected privacy terminal event and no broker signing")
	}
	captured := logs.String()
	parsed := strings.Index(captured, "stage=assistant_response outcome=succeeded")
	refused := strings.Index(captured, "stage=tool_dispatch rejected_field=tool_call_arguments reason=unsupported_json rejected_kind=numeric_long_digit_sequence")
	if parsed < 0 || refused < parsed || strings.Contains(captured, "123456789") {
		t.Fatal("expected ordered, redacted response validation then dispatch rejection")
	}
}

func TestParentReplansOneRewrittenNumericClientArgumentWithoutLeakingProposal(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		name := "safe_omission"
		if repeat {
			name = "retry_is_bounded"
		}
		t.Run(name, func(t *testing.T) {
			turn := newTrustTurn(t, trustProjectA)
			team := testTeam(nil, member("researcher", nil))
			team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: "list_contracts"}}
			rejected := clientToolCall("abandoned_fixture", "list_contracts", `{"limit":17}`)
			corrected := clientToolCall("corrected_fixture", "list_contracts", `{}`)
			if repeat {
				corrected = clientToolCall("second_abandoned_fixture", "list_contracts", `{"limit":18}`)
			}
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 10, 20, clientToolCall("first_batch_fixture", "list_contracts", `{}`), rejected),
				respondUsage("", 10, 20, corrected),
				respond("Safe result"),
			}, nil)
			rt := newTestRuntime(&fakeResolver{team: team}, provider)
			if err := rt.SetApprovedBudgetMindProjectID(""); err != nil {
				t.Fatal(err)
			}
			rt.SetWiki(&wiki.Service{})
			rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("list_contracts", time.Second)}})
			signer := &privacySigningCapture{}
			broker := clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")
			req := testRequest("cht_1", testUser("Find contracts without changing their scope"))
			req.ProjectID = trustProjectA
			req.Filesystem = fakesystem.NewMemory("wsp_1")
			req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = "cmpl_1", true, turn, broker
			var persisted []Message
			req.HistoryAppend = func(msgs []Message) { persisted = append(persisted, cloneMessages(msgs)...) }
			var result Completion
			var err error
			var buffer EventBuffer
			done := make(chan struct{})
			go func() {
				defer close(done)
				result, err = rt.ExecuteTurn(context.Background(), req, &buffer)
			}()
			if !repeat {
				request := waitForEvent(t, &buffer, EventAgentToolRequest)
				args, ok := request.Payload["args"].(map[string]any)
				if !ok || len(args) != 0 {
					t.Fatal("only the independently checked replacement is allowed to dispatch")
				}
				if err := broker.Resolve(request.Payload["call_id"].(string), `{"result":"none"}`, false); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("turn did not terminate")
			}
			calls := provider.ParentCalls()
			requests := eventsOfType(buffer.Events(), EventAgentToolRequest)
			if repeat {
				if !errors.Is(err, ErrPrivacyBoundary) || len(requests) != 0 || len(calls) != 2 || signer.payload != "" {
					t.Fatalf("repeated rejection not fail-closed: requests=%d calls=%d status=%s err=%v", len(requests), len(calls), result.Status, err)
				}
			} else if err != nil || len(requests) != 1 || len(calls) != 3 || result.Status != StatusSucceeded {
				t.Fatalf("safe replan did not complete: requests=%d calls=%d status=%s err=%v", len(requests), len(calls), result.Status, err)
			}
			containsHint := func(msgs []Message) bool {
				hasHint := false
				for _, message := range msgs {
					if strings.Contains(message.Content, "Your previous tool proposal could not be sent") {
						hasHint = true
						if !strings.Contains(message.Content, "If the user explicitly asked for workspace Wiki content") ||
							!strings.Contains(message.Content, "subagent_type wiki_lookup") {
							t.Fatal("expected a conditional Wiki fallback for requests explicitly about the Wiki")
						}
					}
					for _, call := range message.ToolCalls {
						if strings.Contains(call.ID, "abandoned_fixture") || strings.Contains(call.ID, "first_batch_fixture") || strings.Contains(call.Arguments, `"limit":17`) || strings.Contains(call.Arguments, `"limit":18`) {
							t.Fatal("the unexecuted proposal escaped into retained history")
						}
					}
				}
				return hasHint
			}
			if !containsHint(calls[1].messages) || containsHint(persisted) || (!repeat && containsHint(calls[2].messages)) {
				t.Fatal("the fixed replan hint must be sent to the replacement request only")
			}
		})
	}
}
