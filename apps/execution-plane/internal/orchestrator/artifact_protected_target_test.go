package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

var artifactMutationPathPattern = regexp.MustCompile(`^/artifact/.+`)

type artifactTargetAnalyzer struct {
	original string
	token    string
}

func (a artifactTargetAnalyzer) Analyze(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if !strings.Contains(text, a.original) {
		return text, map[string]string{}, nil
	}
	masked := strings.ReplaceAll(text, a.original, a.token)
	if _, known := dictionary[a.token]; known || strings.Contains(text, a.token) {
		return masked, map[string]string{}, nil
	}
	return masked, map[string]string{a.token: a.original}, nil
}

func newArtifactTargetTurn(t *testing.T, token, original string) *pii.Turn {
	t.Helper()
	service, err := pii.NewService(artifactTargetAnalyzer{original: original, token: token}, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, map[string]string{token: original})
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

func TestProtectedChildArtifactWriteUsesResolvedInternalTarget(t *testing.T) {
	ctx := context.Background()
	producer := &mutationModelProducer{files: map[string]string{}, ids: map[string]string{}}
	fs := mutationModelRemote(t, producer)
	turn := newArtifactTargetTurn(t, "[DOCID_1]", "report.md")
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Publish","prompt":"Publish the artifact","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/report.md","content":"first"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	request := testRequest("cht_1", testUser("Publish the artifact"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	buffer := &EventBuffer{}
	completion, err := runtime.ExecuteTurn(ctx, request, buffer)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}

	if data, err := fs.Read(ctx, "/artifact/report.md"); err != nil || string(data) != "first" {
		t.Fatalf("internal target content = %q, %v", data, err)
	}
	if _, err := fs.Read(ctx, "/artifact/[DOCID_1]"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("masked target was written: %v", err)
	}

	mutations := mutationEvents(buffer.Events())
	if len(mutations) != 1 {
		t.Fatalf("mutation events = %d, want 1: %+v", len(mutations), buffer.Events())
	}
	if len(mutations[0].Payload) != 3 {
		t.Fatalf("mutation payload = %v, want exactly artifact_id, path, operation", mutations[0].Payload)
	}
	if mutations[0].Payload["path"] != "/artifact/[DOCID_1]" || mutations[0].Payload["operation"] != "created" {
		t.Fatalf("mutation payload = %v, want the masked path and operation created", mutations[0].Payload)
	}
	var fileID string
	for key, id := range producer.ids {
		if strings.HasSuffix(key, "/artifact/report.md") {
			fileID = id
		}
	}
	if fileID == "" {
		t.Fatalf("producer did not record the internal file identity: %v", producer.ids)
	}
	scope := request.ProjectID + "\x00" + request.WorkspaceID
	if want := artifactMutationID(scope, "/artifact/report.md", fileID); mutations[0].Payload["artifact_id"] != want {
		t.Fatalf("artifact_id = %v, want %q", mutations[0].Payload["artifact_id"], want)
	}

	starts := eventsOfType(buffer.Events(), EventAgentToolStart)
	var wroteStart bool
	for _, event := range starts {
		if event.Payload["tool_name"] != "write" {
			continue
		}
		wroteStart = true
		args, _ := event.Payload["args"].(map[string]any)
		if args["path"] != "/artifact/[DOCID_1]" {
			t.Fatalf("tool start args = %v, want the masked path", args)
		}
	}
	if !wroteStart {
		t.Fatal("no write tool start event")
	}

	encoded, err := json.Marshal(buffer.Events())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "report.md") {
		t.Fatalf("resolved private path reached an emitted event: %s", encoded)
	}
	for index, call := range provider.Calls() {
		for _, message := range call.messages {
			payload, marshalErr := json.Marshal(message)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			if strings.Contains(string(payload), "report.md") {
				t.Fatalf("provider call %d received the resolved private path: %s", index, payload)
			}
		}
	}
}

func TestChildArtifactWriteUnresolvedInternalTargetFailsClosed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	turn := newArtifactTargetTurn(t, "[DOCID_1]", "report.md")
	fs := fakesystem.NewMemory("wsp_1")
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider(nil, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/[DOCID_9]","content":"first"}`}),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	parent := &Completion{ID: "cmpl_1"}
	derived := subagent.PermissionSet{"read": true, "write": true}
	state := &turnState{
		rt:        runtime,
		ctx:       ctx,
		provider:  provider,
		fs:        fs,
		team:      team,
		parent:    parent,
		cancel:    cancel,
		lifecycle: newTurnLifecycle(ctx, &EventBuffer{}, parent),
		req:       CompletionRequest{ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", Anonymize: true, PrivacyTurn: turn},
	}
	child := runtime.newChildTask(state, writer, derived, delegateArgs{}, "model")
	output, err := runtime.executeChild(ctx, team, writer, derived, "Publish the artifact", "model", child)
	if !errors.Is(err, ErrPrivacyBoundary) || output != "" {
		t.Fatalf("executeChild() output=%q error=%v, want a fail-closed privacy boundary", output, err)
	}
	if _, err := fs.Read(ctx, "/artifact/[DOCID_9]"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("unresolved target was written: %v", err)
	}
}

func TestPublicArtifactWritePathProjection(t *testing.T) {
	for _, tc := range []struct {
		masked string
		want   string
		ok     bool
	}{
		{masked: "/artifact/report.md", want: "/artifact/report.md", ok: true},
		{masked: "/artifact/nested/../report.md", want: "/artifact/report.md", ok: true},
		{masked: "[DOCID_1]", want: "/artifact/[DOCID_1]", ok: true},
		{masked: "notes/[DOCID_1]", want: "/artifact/[DOCID_1]", ok: true},
		{masked: "", ok: false},
		{masked: "..", ok: false},
		{masked: "/", ok: false},
		{masked: "[DOCID_1]\n", ok: false},
	} {
		got, ok := publicArtifactWritePath(tc.masked)
		if ok != tc.ok || got != tc.want {
			t.Errorf("publicArtifactWritePath(%q) = %q, %v; want %q, %v", tc.masked, got, ok, tc.want, tc.ok)
		}
		if ok && !artifactMutationPathPattern.MatchString(got) {
			t.Errorf("publicArtifactWritePath(%q) = %q, violates the agent.artifact.mutation path schema", tc.masked, got)
		}
	}
}

func TestProtectedChildArtifactWriteWithWholeTargetTokenEmitsSchemaValidPath(t *testing.T) {
	ctx := context.Background()
	producer := &mutationModelProducer{files: map[string]string{}, ids: map[string]string{}}
	fs := mutationModelRemote(t, producer)
	turn := newArtifactTargetTurn(t, "[DOCID_1]", "/artifact/report.md")
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Publish","prompt":"Publish the artifact","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/report.md","content":"first"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	request := testRequest("cht_1", testUser("Publish the artifact"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	buffer := &EventBuffer{}
	completion, err := runtime.ExecuteTurn(ctx, request, buffer)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}

	if data, err := fs.Read(ctx, "/artifact/report.md"); err != nil || string(data) != "first" {
		t.Fatalf("internal target content = %q, %v", data, err)
	}

	mutations := mutationEvents(buffer.Events())
	if len(mutations) != 1 {
		t.Fatalf("mutation events = %d, want 1: %+v", len(mutations), buffer.Events())
	}
	path, _ := mutations[0].Payload["path"].(string)
	if path != "/artifact/[DOCID_1]" {
		t.Fatalf("mutation path = %q, want the masked /artifact projection", path)
	}
	if !artifactMutationPathPattern.MatchString(path) {
		t.Fatalf("mutation path = %q, violates the agent.artifact.mutation path schema", path)
	}
	if mutations[0].Payload["operation"] != "created" {
		t.Fatalf("mutation operation = %v, want created", mutations[0].Payload["operation"])
	}

	encoded, err := json.Marshal(buffer.Events())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "report.md") {
		t.Fatalf("resolved private path reached an emitted event: %s", encoded)
	}
}

func TestArtifactWriteUnprojectableMaskedPathFailsClosedBeforeWrite(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	var events []Event
	state := &turnState{
		ctx:  ctx,
		fs:   fs,
		req:  CompletionRequest{ProjectID: "prj_1", WorkspaceID: "wsp_1"},
		sink: EventSinkFunc(func(_ context.Context, e Event) error { events = append(events, e); return nil }),
	}
	agent := &AgentRef{InstanceID: "ag_1", Name: "writer", Role: "member"}
	content, failed, err := runArtifactWriteToTarget(ctx, state, agent,
		ToolCall{Name: "write", Arguments: `{"path":"..","content":"first"}`},
		ToolCall{Name: "write", Arguments: `{"path":"/artifact/report.md","content":"first"}`},
		true)
	if err != nil || !failed || !strings.Contains(content, "artifact_path_invalid") {
		t.Fatalf("unprojectable masked path = %q failed=%v err=%v", content, failed, err)
	}
	if _, err := fs.Read(ctx, "/artifact/report.md"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("unprojectable masked path wrote a file: %v", err)
	}
	if len(mutationEvents(events)) != 0 {
		t.Fatalf("unprojectable masked path emitted a mutation: %+v", events)
	}
}

func TestChildNonWriteToolUnresolvedReferenceFailsClosed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	turn := newArtifactTargetTurn(t, "[DOCID_1]", "report.md")
	fs := fakesystem.NewMemory("wsp_1")
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider(nil, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "r1", Name: "read", Arguments: `{"path":"/notes/[DOCID_9]"}`}),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	parent := &Completion{ID: "cmpl_1"}
	derived := subagent.PermissionSet{"read": true, "write": true}
	state := &turnState{
		rt:        runtime,
		ctx:       ctx,
		provider:  provider,
		fs:        fs,
		team:      team,
		parent:    parent,
		cancel:    cancel,
		lifecycle: newTurnLifecycle(ctx, &EventBuffer{}, parent),
		req:       CompletionRequest{ProjectID: "prj_1", APIKeyID: "key_1", WorkspaceID: "wsp_1", ChatID: "cht_1", Anonymize: true, PrivacyTurn: turn},
	}
	child := runtime.newChildTask(state, writer, derived, delegateArgs{}, "model")
	output, err := runtime.executeChild(ctx, team, writer, derived, "Read the note", "model", child)
	if !errors.Is(err, ErrPrivacyBoundary) || output != "" {
		t.Fatalf("executeChild() output=%q error=%v, want a fail-closed privacy boundary", output, err)
	}
}

func TestArtifactWriteTargetSeam(t *testing.T) {
	if target, ok := artifactWriteTarget(ToolCall{Arguments: `{"path":"/artifact/report.md"}`}); !ok || target != "/artifact/report.md" {
		t.Fatalf("artifactWriteTarget(valid) = %q, %v", target, ok)
	}
	if target, ok := artifactWriteTarget(ToolCall{Arguments: `{`}); ok || target != "" {
		t.Fatalf("artifactWriteTarget(malformed) = %q, %v", target, ok)
	}
	if target, ok := artifactWriteTarget(ToolCall{Arguments: `{"content":"first"}`}); ok || target != "" {
		t.Fatalf("artifactWriteTarget(missing path) = %q, %v", target, ok)
	}
}

func TestArtifactWriteUnresolvedInternalTargetWritesNothing(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	var events []Event
	state := &turnState{
		ctx:  ctx,
		fs:   fs,
		req:  CompletionRequest{ProjectID: "prj_1", WorkspaceID: "wsp_1"},
		sink: EventSinkFunc(func(_ context.Context, e Event) error { events = append(events, e); return nil }),
	}
	agent := &AgentRef{InstanceID: "ag_1", Name: "writer", Role: "member"}
	content, failed, err := runArtifactWriteToTarget(ctx, state, agent,
		ToolCall{Name: "write", Arguments: `{"path":"/artifact/report.md","content":"first"}`},
		ToolCall{Name: "write", Arguments: `{`},
		true)
	if err != nil || !failed || !strings.Contains(content, "invalid_args") {
		t.Fatalf("unresolved internal target = %q failed=%v err=%v", content, failed, err)
	}
	if _, err := fs.Read(ctx, "/artifact/report.md"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("unresolved internal target wrote a file: %v", err)
	}
	if len(mutationEvents(events)) != 0 {
		t.Fatalf("unresolved internal target emitted a mutation: %+v", events)
	}
}

func TestProtectedChildNonArtifactWriteUsesResolvedInternalTarget(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	turn := newArtifactTargetTurn(t, "[DOCID_1]", "report.md")
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Note","prompt":"Write the note","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/notes/report.md","content":"plain"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	request := testRequest("cht_1", testUser("Write the note"))
	request.CompletionID = "cmpl_1"
	request.Anonymize = true
	request.PrivacyTurn = turn
	buffer := &EventBuffer{}
	completion, err := runtime.ExecuteTurn(ctx, request, buffer)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v error=%v", completion, err)
	}
	if data, err := fs.Read(ctx, "/notes/report.md"); err != nil || string(data) != "plain" {
		t.Fatalf("internal target content = %q, %v", data, err)
	}
	if len(mutationEvents(buffer.Events())) != 0 {
		t.Fatalf("non-artifact write emitted a mutation: %+v", buffer.Events())
	}
}
