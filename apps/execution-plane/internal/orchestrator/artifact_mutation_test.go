package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/vfsguard"
)

const artifactMutationEventType = "agent.artifact.mutation"

func mutationEvents(evs []Event) []Event {
	return eventsOfType(evs, artifactMutationEventType)
}

func assertMutationPayload(t *testing.T, ev Event, path, operation string) string {
	t.Helper()
	if len(ev.Payload) != 3 {
		t.Fatalf("mutation payload = %v, want exactly artifact_id, path, operation", ev.Payload)
	}
	if ev.Payload["path"] != path || ev.Payload["operation"] != operation {
		t.Fatalf("mutation payload = %v, want path %q operation %q", ev.Payload, path, operation)
	}
	id, _ := ev.Payload["artifact_id"].(string)
	if !strings.HasPrefix(id, "art_") || len(id) != 36 {
		t.Fatalf("artifact_id = %q, want art_ scoped incarnation key", id)
	}
	if _, ok := ev.Payload["file_id"]; ok {
		t.Fatalf("mutation payload leaks producer identity: %v", ev.Payload)
	}
	if ev.Agent == nil {
		t.Fatal("mutation event missing agent")
	}
	return id
}

func newRemoteArtifactFS(t *testing.T) *fakesystem.Remote {
	t.Helper()
	producer := &mutationModelProducer{files: map[string]string{}, ids: map[string]string{}}
	srv := httptest.NewServer(producer.handler())
	t.Cleanup(srv.Close)
	return fakesystem.NewRemote("wsp_1", fakesystem.Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second})
}

func TestArtifactMutationLifecycleThroughModelLoop(t *testing.T) {
	ctx := context.Background()
	fs := newRemoteArtifactFS(t)
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Lifecycle","prompt":"Manage artifact","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/report.md","content":"first"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "w2", Name: "write", Arguments: `{"path":"/artifact/report.md","content":"second"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "r1", Name: "read", Arguments: `{"path":"/artifact/report.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d1", Name: "delete_file", Arguments: `{"path":"/artifact/report.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "w3", Name: "write", Arguments: `{"path":"/artifact/report.md","content":"third"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "r2", Name: "read", Arguments: `{"path":"/artifact/report.md"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-mutation-lifecycle", testUser("Manage report")), buffer); err != nil {
		t.Fatal(err)
	}
	mutations := mutationEvents(buffer.Events())
	if len(mutations) != 4 {
		t.Fatalf("mutation events = %d, want 4 created/updated/deleted/created: %+v", len(mutations), buffer.Events())
	}
	created := assertMutationPayload(t, mutations[0], "/artifact/report.md", "created")
	updated := assertMutationPayload(t, mutations[1], "/artifact/report.md", "updated")
	deleted := assertMutationPayload(t, mutations[2], "/artifact/report.md", "deleted")
	recreated := assertMutationPayload(t, mutations[3], "/artifact/report.md", "created")
	if created != updated || created != deleted {
		t.Fatalf("incarnation key changed across overwrite/delete: %q %q %q", created, updated, deleted)
	}
	if recreated == created {
		t.Fatalf("recreate reused incarnation key %q", recreated)
	}
	if data, err := fs.Read(ctx, "/artifact/report.md"); err != nil || string(data) != "third" {
		t.Fatalf("readback after recreate = %q, %v", data, err)
	}
	childCalls := provider.ChildCalls()
	if len(childCalls) != 7 {
		t.Fatalf("child calls %d, want 7", len(childCalls))
	}
	foundDeleteTool := false
	for _, tool := range childCalls[0].tools {
		if tool.Name == "delete_file" {
			foundDeleteTool = true
		}
	}
	if !foundDeleteTool {
		t.Fatal("delete_artifact not advertised to write-authorized child")
	}
	if !strings.Contains(childCalls[3].messages[len(childCalls[3].messages)-1].Content, "second") {
		t.Fatal("authorized readback after update missing")
	}
}

func TestArtifactMutationDeniedWithoutWrite(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	if err := fs.Write(ctx, "/artifact/existing.md", []byte("keep")); err != nil {
		t.Fatal(err)
	}
	writer := member("writer", PermissionSet{"read": true})
	team := testTeam(PermissionSet{"read": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Denied","prompt":"Try writes","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/new.md","content":"nope"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d1", Name: "delete_file", Arguments: `{"path":"/artifact/existing.md"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-mutation-denied", testUser("Try denied writes")), buffer); err != nil {
		t.Fatal(err)
	}
	if len(mutationEvents(buffer.Events())) != 0 {
		t.Fatalf("denied mutations emitted: %+v", mutationEvents(buffer.Events()))
	}
	if _, err := fs.Read(ctx, "/artifact/new.md"); err == nil {
		t.Fatal("denied write created file")
	}
	if data, err := fs.Read(ctx, "/artifact/existing.md"); err != nil || string(data) != "keep" {
		t.Fatalf("denied delete changed file: %q, %v", data, err)
	}
	if !containsToolError(provider.ChildCalls()[1].messages, "forbidden_tool") {
		t.Fatalf("denied write error missing: %+v", provider.ChildCalls()[1].messages)
	}
}

func TestArtifactMutationNonArtifactWriteNoEvent(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Plain","prompt":"Write plain","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/notes.txt","content":"plain"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "r1", Name: "read", Arguments: `{"path":"/notes.txt"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-mutation-plain", testUser("Write plain")), buffer); err != nil {
		t.Fatal(err)
	}
	if len(mutationEvents(buffer.Events())) != 0 {
		t.Fatalf("non-artifact write emitted mutation: %+v", mutationEvents(buffer.Events()))
	}
	if data, err := fs.Read(ctx, "/notes.txt"); err != nil || string(data) != "plain" {
		t.Fatalf("plain write/readback = %q, %v", data, err)
	}
}

func TestArtifactDeleteOutOfScopeThroughModelLoop(t *testing.T) {
	ctx := context.Background()
	fs := newRemoteArtifactFS(t)
	if err := fs.Write(ctx, "/wiki/page.md", []byte("wiki")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Write(ctx, "/artifact/keep.md", []byte("keep")); err != nil {
		t.Fatal(err)
	}
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Scoped","prompt":"Try deletes","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "d1", Name: "delete_file", Arguments: `{"path":"/wiki/raw/page.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d2", Name: "delete_file", Arguments: `{"path":"/artifact"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d3", Name: "delete_file", Arguments: `{"path":"/artifact/../wiki/page.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d4", Name: "delete_file", Arguments: `{"path":"/artifact/missing.md"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-delete-scope", testUser("Try scoped deletes")), buffer); err != nil {
		t.Fatal(err)
	}
	if len(mutationEvents(buffer.Events())) != 0 {
		t.Fatalf("out-of-scope deletes emitted mutation: %+v", mutationEvents(buffer.Events()))
	}
	if data, err := fs.Read(ctx, "/wiki/page.md"); err != nil || string(data) != "wiki" {
		t.Fatalf("managed path changed: %q, %v", data, err)
	}
	if data, err := fs.Read(ctx, "/artifact/keep.md"); err != nil || string(data) != "keep" {
		t.Fatalf("artifact changed: %q, %v", data, err)
	}
	childCalls := provider.ChildCalls()
	if len(childCalls) != 5 {
		t.Fatalf("child calls %d, want 5", len(childCalls))
	}
	for i, want := range []string{"read_only", "read_only", "invalid_path", "artifact_not_found"} {
		if !containsToolError(childCalls[i+1].messages, want) {
			t.Fatalf("delete %d error = %+v, want %s", i+1, childCalls[i+1].messages, want)
		}
	}
}

func TestArtifactDeleteParentForgedDenied(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	if err := fs.Write(ctx, "/artifact/existing.md", []byte("keep")); err != nil {
		t.Fatal(err)
	}
	team := testTeam(PermissionSet{"read": true, "write": true})
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "d1", Name: "delete_artifact", Arguments: `{"path":"/artifact/existing.md"}`}),
		respondUsage("done", 1, 1),
	}, nil)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-delete-parent", testUser("Delete it")), buffer); err != nil {
		t.Fatal(err)
	}
	if len(mutationEvents(buffer.Events())) != 0 {
		t.Fatalf("parent forged delete emitted mutation: %+v", mutationEvents(buffer.Events()))
	}
	if data, err := fs.Read(ctx, "/artifact/existing.md"); err != nil || string(data) != "keep" {
		t.Fatalf("parent forged delete changed file: %q, %v", data, err)
	}
	parentCalls := provider.ParentCalls()
	if len(parentCalls) != 2 {
		t.Fatalf("parent calls %d, want 2", len(parentCalls))
	}
	foundDeleteTool := false
	for _, tool := range parentCalls[0].tools {
		if tool.Name == "delete_artifact" {
			foundDeleteTool = true
		}
	}
	if foundDeleteTool {
		t.Fatal("delete_artifact advertised to parent")
	}
	if !containsToolError(parentCalls[1].messages, "permission_denied") {
		t.Fatalf("parent forged delete error = %+v, want permission_denied", parentCalls[1].messages)
	}
}

type mutationModelProducer struct {
	mu      sync.Mutex
	files   map[string]string
	ids     map[string]string
	counter int
	old     bool
	bad     bool
}

func (f *mutationModelProducer) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		command := path.Base(req.URL.Path)
		var body map[string]any
		if req.Body != nil {
			_ = json.NewDecoder(req.Body).Decode(&body)
		}
		p, _ := body["path"].(string)
		w.Header().Set("Content-Type", "application/json")
		write := func(v map[string]any) { _ = json.NewEncoder(w).Encode(v) }
		switch command {
		case "mkdir":
			write(map[string]any{"response": ""})
		case "write_file":
			_, exists := f.files[p]
			kind := "created"
			id := f.ids[p]
			if exists {
				kind = "updated"
			} else {
				f.counter++
				id = fmt.Sprintf("%064x", f.counter)
				f.ids[p] = id
			}
			content, _ := body["content_text"].(string)
			f.files[p] = content
			if f.old {
				write(map[string]any{"response": ""})
			} else if f.bad {
				write(map[string]any{"response": "", "mutation": map[string]any{"kind": kind, "path": p, "file_id": "short"}})
			} else {
				write(map[string]any{"response": "", "mutation": map[string]any{"kind": kind, "path": p, "file_id": id}})
			}
		case "rm_file":
			if f.old {
				w.WriteHeader(http.StatusBadRequest)
				write(map[string]any{"response": "unknown command: rm_file"})
				return
			}
			id, exists := f.ids[p]
			if _, ok := f.files[p]; !ok {
				write(map[string]any{"response": "rm_file: cannot remove '" + p + "': No such file or directory"})
				return
			}
			delete(f.files, p)
			delete(f.ids, p)
			_ = exists
			write(map[string]any{"response": "", "mutation": map[string]any{"kind": "deleted", "path": p, "file_id": id}})
		case "read_file":
			if content, ok := f.files[p]; ok {
				write(map[string]any{"response": content})
			} else {
				write(map[string]any{"response": "read_file: " + p + ": No such file or directory"})
			}
		case "get_file_metadata":
			if content, ok := f.files[p]; ok {
				write(map[string]any{"response": fmt.Sprintf("Size: %d\nType: file\nModified: 2026-01-02 15:04:05", len(content))})
			} else {
				write(map[string]any{"response": "get_file_metadata: " + p + ": No such file or directory"})
			}
		default:
			w.WriteHeader(http.StatusBadRequest)
			write(map[string]any{"response": "unknown command: " + command})
		}
	}
}

func mutationModelRemote(t *testing.T, producer *mutationModelProducer) *fakesystem.Remote {
	t.Helper()
	server := httptest.NewServer(producer.handler())
	t.Cleanup(server.Close)
	return fakesystem.NewRemote("wsp_1", fakesystem.Config{APIURL: server.URL, HTTPTimeout: 5 * time.Second})
}

func TestArtifactMutationOldFFSThroughModelLoop(t *testing.T) {
	ctx := context.Background()
	producer := &mutationModelProducer{files: map[string]string{}, ids: map[string]string{}, old: true}
	fs := mutationModelRemote(t, producer)
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Old","prompt":"Manage","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/report.md","content":"first"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d1", Name: "delete_file", Arguments: `{"path":"/artifact/report.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "r1", Name: "read", Arguments: `{"path":"/artifact/report.md"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-mutation-old", testUser("Manage")), buffer); err != nil {
		t.Fatal(err)
	}
	if len(mutationEvents(buffer.Events())) != 0 {
		t.Fatalf("old FFS emitted mutation: %+v", mutationEvents(buffer.Events()))
	}
	if data, err := fs.Read(ctx, "/artifact/report.md"); err != nil || string(data) != "first" {
		t.Fatalf("old write/readback = %q, %v", data, err)
	}
	childCalls := provider.ChildCalls()
	if len(childCalls) != 4 {
		t.Fatalf("child calls %d, want 4", len(childCalls))
	}
	if !containsToolError(childCalls[2].messages, "artifact_error") {
		t.Fatalf("old delete error = %+v, want artifact_error", childCalls[2].messages)
	}
}

func TestArtifactMutationMalformedReceiptThroughModelLoop(t *testing.T) {
	ctx := context.Background()
	producer := &mutationModelProducer{files: map[string]string{}, ids: map[string]string{}, bad: true}
	fs := mutationModelRemote(t, producer)
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Bad","prompt":"Write","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/report.md","content":"first"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-mutation-bad", testUser("Write")), buffer); err != nil {
		t.Fatal(err)
	}
	if len(mutationEvents(buffer.Events())) != 0 {
		t.Fatalf("malformed receipt emitted mutation: %+v", mutationEvents(buffer.Events()))
	}
	childCalls := provider.ChildCalls()
	if len(childCalls) != 2 {
		t.Fatalf("child calls %d, want 2", len(childCalls))
	}
	last := childCalls[1].messages[len(childCalls[1].messages)-1]
	if !strings.Contains(last.Content, "invalid mutation receipt") {
		t.Fatalf("malformed write error = %q, want invalid receipt", last.Content)
	}
}

func TestArtifactMutationManualRegisterCoexists(t *testing.T) {
	ctx := context.Background()
	fs := newRemoteArtifactFS(t)
	writer := member("writer", PermissionSet{"read": true, "write": true})
	writer.Agent.ToolsEnabled = []ToolSpec{{Name: "register_artifact"}}
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: "register_artifact"}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Manual","prompt":"Publish","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/report.md","content":"report"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "reg1", Name: "register_artifact", Arguments: `{"path":"/artifact/report.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d1", Name: "delete_file", Arguments: `{"path":"/artifact/report.md"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-mutation-manual", testUser("Publish")), buffer); err != nil {
		t.Fatal(err)
	}
	mutations := mutationEvents(buffer.Events())
	if len(mutations) != 2 {
		t.Fatalf("mutations = %+v, want created and deleted", mutations)
	}
	assertMutationPayload(t, mutations[0], "/artifact/report.md", "created")
	assertMutationPayload(t, mutations[1], "/artifact/report.md", "deleted")
	manual := eventsOfType(buffer.Events(), EventAgentArtifact)
	if len(manual) != 1 {
		t.Fatalf("manual artifacts = %+v, want 1 unchanged agent.artifact", manual)
	}
	if manual[0].Payload["path"] != "/artifact/report.md" || manual[0].Payload["size"] != int64(6) || manual[0].Payload["name"] != "report.md" {
		t.Fatalf("manual payload changed: %v", manual[0].Payload)
	}
	if _, ok := manual[0].Payload["operation"]; ok {
		t.Fatalf("manual payload gained operation: %v", manual[0].Payload)
	}
}

func TestRetiredWikiWriteDoesNotMutateOrEmitArtifactEvent(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	writer := member("writer", PermissionSet{"read": true, "write": true})
	writer.Agent.CanWriteKnowledge = true
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Wiki","prompt":"Write wiki","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "wiki_write", Arguments: `{"page":"page.md","content":"wiki"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-mutation-wiki", testUser("Write wiki")), buffer); err != nil {
		t.Fatal(err)
	}
	if len(mutationEvents(buffer.Events())) != 0 {
		t.Fatalf("wiki write emitted mutation: %+v", mutationEvents(buffer.Events()))
	}
	if data, err := fs.Read(ctx, "/wiki/page.md"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("retired wiki write changed backing data = %q, %v", data, err)
	}
	calls := provider.ChildCalls()
	if len(calls) != 2 || !strings.Contains(toolResultsByCallID(calls[1])["w1"], "forbidden_tool") {
		t.Fatalf("retired tool did not return authorization error: %+v", calls)
	}
}

func TestArtifactMutationDetachedThroughModelLoop(t *testing.T) {
	ctx := context.Background()
	fs := newRemoteArtifactFS(t)
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	childEvents := &EventBuffer{}
	completed := make(chan DetachedResult, 1)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Detached","prompt":"Write detached","subagent_type":"writer","background":true}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/detached.md","content":"detached"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d1", Name: "delete_file", Arguments: `{"path":"/artifact/detached.md"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	req := testRequest("artifact-mutation-detached", testUser("Write detached"))
	var detachedTask DetachedTask
	req.DetachedTasks = &DetachedHooks{Start: func(_ context.Context, task DetachedTask) (DetachedExecution, error) {
		detachedTask = task
		return DetachedExecution{Sink: childEvents, Finish: func(result DetachedResult) { completed <- result }}, nil
	}}
	if _, err := runtime.ExecuteTurn(ctx, req, &EventBuffer{}); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-completed:
		if result.Completion.Status != StatusSucceeded {
			t.Fatalf("detached status = %q, error %q", result.Completion.Status, result.Error)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("detached child did not complete")
	}
	if detachedTask.ProjectID == "" || detachedTask.WorkspaceID == "" || detachedTask.ChatID == "" {
		t.Fatalf("detached scope missing: %+v", detachedTask)
	}
	mutations := mutationEvents(childEvents.Events())
	if len(mutations) != 2 {
		t.Fatalf("detached mutations = %+v, want created and deleted", mutations)
	}
	created := assertMutationPayload(t, mutations[0], "/artifact/detached.md", "created")
	deleted := assertMutationPayload(t, mutations[1], "/artifact/detached.md", "deleted")
	if created != deleted {
		t.Fatalf("detached incarnation changed: %q vs %q", created, deleted)
	}
	if _, err := fs.Read(ctx, "/artifact/detached.md"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("detached file remains: %v", err)
	}
}

type failingLocker struct{}

func (failingLocker) Shared(_ context.Context, _, _ string, _ func(context.Context) error) error {
	return errors.New("guard unavailable")
}

func TestArtifactMutationGuardFailureNoEvent(t *testing.T) {
	ctx := context.Background()
	memory := fakesystem.NewMemory("wsp_1")
	fs := vfsguard.NewFilesystem(memory, failingLocker{}, "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", "wsp_1")
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Guard","prompt":"Write guarded","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/report.md","content":"first"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-mutation-guard", testUser("Write guarded")), buffer); err != nil {
		t.Fatal(err)
	}
	if len(mutationEvents(buffer.Events())) != 0 {
		t.Fatalf("guard failure emitted mutation: %+v", mutationEvents(buffer.Events()))
	}
	if _, err := memory.Read(ctx, "/artifact/report.md"); !errors.Is(err, fakesystem.ErrNotFound) {
		t.Fatalf("guard failure wrote file: %v", err)
	}
}

func TestArtifactMutationAbsentScopeNoEmission(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	if err := fs.Write(ctx, "/artifact/existing.md", []byte("keep")); err != nil {
		t.Fatal(err)
	}
	var events []Event
	st := &turnState{ctx: ctx, fs: fs, sink: EventSinkFunc(func(_ context.Context, e Event) error { events = append(events, e); return nil })}
	agent := &AgentRef{InstanceID: "ag_01J5ABCDEFGHJKMNPQRSTVWXYZ", Name: "writer", Role: "member"}
	if _, failed, err := runDeleteArtifact(ctx, st, agent, ToolCall{Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/existing.md"}`}, true); err != nil || !failed {
		t.Fatalf("absent scope delete failed=%v err=%v, want tool failure", failed, err)
	}
	if len(eventsOfType(events, artifactMutationEventType)) != 0 {
		t.Fatalf("absent scope emitted mutation: %+v", events)
	}
	if data, err := fs.Read(ctx, "/artifact/existing.md"); err != nil || string(data) != "keep" {
		t.Fatalf("absent scope delete changed file: %q, %v", data, err)
	}
	events = nil
	content, failed, err := runArtifactWrite(ctx, st, agent, ToolCall{Name: "write", Arguments: `{"path":"/artifact/new.md","content":"new"}`}, true)
	if err != nil || failed || content != "" {
		t.Fatalf("absent scope write = %q failed=%v err=%v", content, failed, err)
	}
	if len(eventsOfType(events, artifactMutationEventType)) != 0 {
		t.Fatalf("absent scope write emitted mutation: %+v", events)
	}
	if data, err := fs.Read(ctx, "/artifact/new.md"); err != nil || string(data) != "new" {
		t.Fatalf("absent scope write = %q, %v", data, err)
	}
}

func TestArtifactDeleteUnsupportedFilesystemFailsClosed(t *testing.T) {
	ctx := context.Background()
	fs := artifactStatFS{err: fakesystem.ErrNotFound}
	var events []Event
	st := &turnState{ctx: ctx, fs: fs, req: CompletionRequest{ProjectID: "prj_1", WorkspaceID: "wsp_1"}, sink: EventSinkFunc(func(_ context.Context, e Event) error { events = append(events, e); return nil })}
	agent := &AgentRef{InstanceID: "ag_01J5ABCDEFGHJKMNPQRSTVWXYZ", Name: "writer", Role: "member"}
	content, failed, err := runDeleteArtifact(ctx, st, agent, ToolCall{Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/a.txt"}`}, true)
	if err != nil || !failed || !strings.Contains(content, "artifact_error") {
		t.Fatalf("unsupported delete = %q failed=%v err=%v", content, failed, err)
	}
	if len(eventsOfType(events, artifactMutationEventType)) != 0 {
		t.Fatalf("unsupported delete emitted mutation: %+v", events)
	}
}

func TestDeleteArtifactClientToolCollisionRootAndChild(t *testing.T) {
	ctx := context.Background()
	fs := newRemoteArtifactFS(t)
	if err := fs.Write(ctx, "/artifact/keep.md", []byte("keep")); err != nil {
		t.Fatal(err)
	}

	writer := member("writer", PermissionSet{"read": true, "write": true})
	writer.Agent.ExternalToolsEnabled = []ToolSpec{{Name: deleteArtifactToolName}}
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: deleteArtifactToolName}}

	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "root-del", Name: deleteArtifactToolName, Arguments: `{"path":"/artifact/keep.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Child","prompt":"Call client delete_artifact","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "child-del", Name: deleteArtifactToolName, Arguments: `{"path":"/artifact/keep.md"}`}),
		respondUsage("child done", 1, 1),
	})

	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	runtime.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef(deleteArtifactToolName, time.Minute)}})

	broker := clienttools.NewBroker(&fakeClientSigner{sig: "sig", kid: "kid"}, "cmpl_turn")
	req := testRequest("artifact-client-collision", testUser("Run colliding tool"))
	req.ClientTools = broker
	buffer := &EventBuffer{}

	done := make(chan error, 1)
	go func() {
		_, err := runtime.ExecuteTurn(ctx, req, buffer)
		done <- err
	}()

	resolved := 0
	deadline := time.After(5 * time.Second)
	for resolved < 2 {
		select {
		case err := <-done:
			t.Fatalf("ExecuteTurn ended early after %d client tool calls: %v", resolved, err)
		case <-deadline:
			t.Fatalf("timed out waiting for client tool requests (resolved=%d)", resolved)
		default:
			evs := eventsOfType(buffer.Events(), EventAgentToolRequest)
			if len(evs) > resolved {
				reqID, _ := evs[resolved].Payload["call_id"].(string)
				if err := broker.Resolve(reqID, "client_ok", false); err != nil {
					t.Fatalf("broker.Resolve(%q): %v", reqID, err)
				}
				resolved++
				continue
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	if err := <-done; err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}

	if reqs := len(eventsOfType(buffer.Events(), EventAgentToolRequest)); reqs != 2 {
		t.Fatalf("agent.tool.request count = %d, want 2 (root and child client tool)", reqs)
	}
	if muts := len(mutationEvents(buffer.Events())); muts != 0 {
		t.Fatalf("mutation events = %d, want 0", muts)
	}
	for _, call := range provider.ChildCalls() {
		matches := 0
		for _, tool := range call.tools {
			if tool.Name == deleteArtifactToolName {
				matches++
				if tool.Kind != ToolKindClient {
					t.Errorf("child delete_artifact kind = %q, want client", tool.Kind)
				}
			}
		}
		if matches != 1 {
			t.Errorf("child delete_artifact count = %d, want 1", matches)
		}
	}
	if data, err := fs.Read(ctx, "/artifact/keep.md"); err != nil || string(data) != "keep" {
		t.Fatalf("colliding client tool deleted file: %q, %v", data, err)
	}
}

func TestChildRegisterArtifactNativePrecedenceOverClientTool(t *testing.T) {
	ctx := context.Background()
	fs := fakesystem.NewMemory("wsp_1")
	if err := fs.Write(ctx, "/artifact/report.md", []byte("report")); err != nil {
		t.Fatal(err)
	}

	writer := member("writer", nil)
	writer.Agent.ToolsEnabled = []ToolSpec{{Name: "register_artifact"}}
	writer.Agent.ExternalToolsEnabled = []ToolSpec{{Name: "register_artifact"}}
	team := testTeam(nil, writer)
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: "register_artifact"}}

	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Report","prompt":"Publish report","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "register-child", Name: "register_artifact", Arguments: `{"path":"/artifact/report.md"}`}),
		respondUsage("published", 1, 1),
	})

	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	runtime.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{clientToolDef("register_artifact", time.Minute)}})

	broker := clienttools.NewBroker(&fakeClientSigner{sig: "sig", kid: "kid"}, "cmpl_turn")
	req := testRequest("artifact-register-client-collision", testUser("Publish report"))
	req.ClientTools = broker
	buffer := &EventBuffer{}

	done := make(chan error, 1)
	go func() {
		_, err := runtime.ExecuteTurn(ctx, req, buffer)
		done <- err
	}()

	finished := false
	deadline := time.After(5 * time.Second)
	for !finished {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			finished = true
		case <-deadline:
			t.Fatalf("timed out waiting for child register_artifact")
		default:
			if evs := eventsOfType(buffer.Events(), EventAgentToolRequest); len(evs) > 0 {
				reqID, _ := evs[0].Payload["call_id"].(string)
				_ = broker.Resolve(reqID, "client_ok", false)
				t.Fatalf("child client register_artifact was executed before assigned native tool")
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	if reqs := len(eventsOfType(buffer.Events(), EventAgentToolRequest)); reqs != 0 {
		t.Fatalf("agent.tool.request count = %d, want 0: native register_artifact must not use the client broker", reqs)
	}
	artifacts := eventsOfType(buffer.Events(), EventAgentArtifact)
	if len(artifacts) != 1 || artifacts[0].Payload["path"] != "/artifact/report.md" || artifacts[0].Agent == nil || artifacts[0].Agent.Name != "writer" {
		t.Fatalf("native artifacts %+v", artifacts)
	}
	calls := provider.ChildCalls()
	if len(calls) != 2 {
		t.Fatalf("child calls %d", len(calls))
	}
	if !strings.Contains(calls[1].messages[len(calls[1].messages)-1].Content, "/artifact/report.md") {
		t.Fatal("native register_artifact result absent from next provider call")
	}
}

func TestDeleteArtifactExplicitParentAndChildDeny(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name        string
		parentPerms PermissionSet
		childPerms  PermissionSet
	}{
		{
			name:        "parent explicit deny",
			parentPerms: PermissionSet{"read": true, "write": true, deleteWorkspaceFileToolName: false},
			childPerms:  PermissionSet{"read": true, "write": true},
		},
		{
			name:        "child explicit deny",
			parentPerms: PermissionSet{"read": true, "write": true},
			childPerms:  PermissionSet{"read": true, "write": true, deleteWorkspaceFileToolName: false},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := newRemoteArtifactFS(t)
			if err := fs.Write(ctx, "/artifact/keep.md", []byte("keep")); err != nil {
				t.Fatal(err)
			}
			writer := member("writer", tc.childPerms)
			team := testTeam(tc.parentPerms, writer)
			provider := newFakeProvider([]providerHandler{
				respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Delete","prompt":"Try delete","subagent_type":"writer"}`}),
				respondUsage("done", 1, 1),
			}, []providerHandler{
				respondUsage("", 1, 1, ToolCall{ID: "del-1", Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/keep.md"}`}),
				respondUsage("denied", 1, 1),
			})
			runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
			runtime.SetFilesystem(fs)
			buffer := &EventBuffer{}
			if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-explicit-deny", testUser("Try delete")), buffer); err != nil {
				t.Fatalf("ExecuteTurn() error = %v", err)
			}
			for _, call := range provider.ChildCalls() {
				for _, tool := range call.tools {
					if tool.Name == deleteWorkspaceFileToolName {
						t.Errorf("child advertised %s despite explicit deny", deleteWorkspaceFileToolName)
					}
				}
			}
			var gotDeny bool
			for _, ev := range eventsOfType(buffer.Events(), EventAgentToolComplete) {
				if isErr, _ := ev.Payload["is_error"].(bool); isErr {
					if res, _ := ev.Payload["result"].(string); strings.Contains(res, "permission_denied") || strings.Contains(res, "forbidden_tool") {
						gotDeny = true
					}
				}
			}
			for _, call := range provider.ChildCalls() {
				for _, m := range call.messages {
					if m.Role == "tool" && (strings.Contains(m.Content, "permission_denied") || strings.Contains(m.Content, "forbidden_tool")) {
						gotDeny = true
					}
				}
			}
			if !gotDeny {
				t.Fatalf("expected denial tool result, got %+v", buffer.Events())
			}
			if data, err := fs.Read(ctx, "/artifact/keep.md"); err != nil || string(data) != "keep" {
				t.Fatalf("denied delete removed file: %q, %v", data, err)
			}
		})
	}
}

func TestArtifactMemoryNoEventsAndDeleteFails(t *testing.T) {
	ctx := context.Background()
	mem := fakesystem.NewMemory("wsp_1")
	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Memory","prompt":"Write and delete","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/mem.md","content":"hello"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d1", Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/mem.md"}`}),
		respondUsage("finished", 1, 1),
	})
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(mem)
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(ctx, testRequest("artifact-memory-regression", testUser("Memory")), buffer); err != nil {
		t.Fatalf("ExecuteTurn() error = %v", err)
	}
	if muts := len(mutationEvents(buffer.Events())); muts != 0 {
		t.Fatalf("memory emitted %d mutation events, want 0", muts)
	}
	if data, err := mem.Read(ctx, "/artifact/mem.md"); err != nil || string(data) != "hello" {
		t.Fatalf("memory file after failed delete = %q, %v", data, err)
	}
}
