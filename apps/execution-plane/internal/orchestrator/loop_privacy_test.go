package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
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
