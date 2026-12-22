package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

func isLoopbackFixtureURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func TestArtifactLifecycleAgainstLiveFFSFixture(t *testing.T) {
	if os.Getenv("ENVAI_FFS_FIXTURE_TEST") != "1" {
		t.Skip("ENVAI_FFS_FIXTURE_TEST not set")
	}
	apiURL := os.Getenv("ENVAI_FFS_FIXTURE_URL")
	if !isLoopbackFixtureURL(apiURL) {
		t.Fatalf("ENVAI_FFS_FIXTURE_URL must be a dedicated local loopback http(s) endpoint, got %q", apiURL)
	}
	workspaceID := fmt.Sprintf("wsp_envas108_%d", time.Now().UnixNano())
	fs := fakesystem.NewRemote(workspaceID, fakesystem.Config{APIURL: strings.TrimRight(apiURL, "/"), HTTPTimeout: 10 * time.Second})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := fs.EnsureWorkspace(ctx); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	var sawUpdatedReadback bool
	var sawAbsentAfterDelete bool
	var observeErr error
	producerReadTwo := "live two\n"
	producerReadThree := "live three\n"
	absentReadToolOutput := "read_file: /artifact/live.md: No such file or directory"
	childSteps := []providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "w1", Name: "write", Arguments: `{"path":"/artifact/live.md","content":"live one\n"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "w2", Name: "write", Arguments: `{"path":"/artifact/live.md","content":"live two\n"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "r1", Name: "read", Arguments: `{"path":"/artifact/live.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "d1", Name: deleteWorkspaceFileToolName, Arguments: `{"path":"/artifact/live.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "r_absent", Name: "read", Arguments: `{"path":"/artifact/live.md"}`}),
		respondUsage("", 1, 1, ToolCall{ID: "w3", Name: "write", Arguments: `{"path":"/artifact/live.md","content":"live three\n"}`}),
		respondUsage("finished", 1, 1),
	}
	wrappedChild := make([]providerHandler, len(childSteps))
	for i, step := range childSteps {
		idx := i
		next := step
		wrappedChild[idx] = func(callCtx context.Context, call providerCall) (ProviderResponse, error) {
			if idx == 2 {
				data, err := fs.Read(callCtx, "/artifact/live.md")
				if err != nil || string(data) != producerReadTwo {
					observeErr = fmt.Errorf("updated producer readback = %q, %v; want exact producer read %q", data, err, producerReadTwo)
					return ProviderResponse{}, observeErr
				}
				sawUpdatedReadback = true
			}
			if idx == 4 {
				_, err := fs.Read(callCtx, "/artifact/live.md")
				if !errors.Is(err, fakesystem.ErrNotFound) {
					observeErr = fmt.Errorf("post-delete producer read = %v; want ErrNotFound", err)
					return ProviderResponse{}, observeErr
				}
				sawAbsentAfterDelete = true
			}
			return next(callCtx, call)
		}
	}

	writer := member("writer", PermissionSet{"read": true, "write": true})
	team := testTeam(PermissionSet{"read": true, "write": true}, writer)
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 1, 1, ToolCall{ID: "delegate-writer", Name: "delegate_task", Arguments: `{"description":"Live","prompt":"Manage live artifact","subagent_type":"writer"}`}),
		respondUsage("done", 1, 1),
	}, wrappedChild)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
	runtime.SetFilesystem(fs)
	buffer := &EventBuffer{}
	req := testRequest("artifact-mutation-live", testUser("Manage live"))
	req.WorkspaceID = workspaceID
	if _, err := runtime.ExecuteTurn(context.Background(), req, buffer); err != nil {
		t.Fatalf("execute turn: %v (observation error: %v)", err, observeErr)
	}
	if observeErr != nil {
		t.Fatalf("live observation: %v (updatedReadback=%v absentAfterDelete=%v)", observeErr, sawUpdatedReadback, sawAbsentAfterDelete)
	}
	if !sawUpdatedReadback || !sawAbsentAfterDelete {
		t.Fatalf("intermediate observations missing: updatedReadback=%v absentAfterDelete=%v observation error: %v", sawUpdatedReadback, sawAbsentAfterDelete, observeErr)
	}
	mutations := mutationEvents(buffer.Events())
	if len(mutations) != 4 {
		t.Fatalf("live mutations = %d, want 4: %+v", len(mutations), buffer.Events())
	}
	created := assertMutationPayload(t, mutations[0], "/artifact/live.md", "created")
	updated := assertMutationPayload(t, mutations[1], "/artifact/live.md", "updated")
	deleted := assertMutationPayload(t, mutations[2], "/artifact/live.md", "deleted")
	recreated := assertMutationPayload(t, mutations[3], "/artifact/live.md", "created")
	if created != updated || created != deleted || recreated == created {
		t.Fatalf("live incarnation keys: %q %q %q %q", created, updated, deleted, recreated)
	}
	childCalls := provider.ChildCalls()
	if len(childCalls) != len(childSteps) {
		t.Fatalf("live child calls = %d, want %d", len(childCalls), len(childSteps))
	}
	if len(childCalls[3].messages) == 0 {
		t.Fatal("live updated read tool output missing")
	}
	if got := childCalls[3].messages[len(childCalls[3].messages)-1]; got.Role != "tool" || got.Content != producerReadTwo {
		t.Fatalf("model-facing updated read tool output = %#v, want tool output %q", got, producerReadTwo)
	}
	if len(childCalls[5].messages) == 0 {
		t.Fatal("live absent read tool output missing")
	}
	if got := childCalls[5].messages[len(childCalls[5].messages)-1]; got.Role != "tool" || got.Content != absentReadToolOutput {
		t.Fatalf("model-facing absent read tool output = %#v, want tool output %q", got, absentReadToolOutput)
	}
	if data, err := fs.Read(context.Background(), "/artifact/live.md"); err != nil || string(data) != producerReadThree {
		t.Fatalf("live producer readback = %q, %v; want exact producer read %q", data, err, producerReadThree)
	}
}
