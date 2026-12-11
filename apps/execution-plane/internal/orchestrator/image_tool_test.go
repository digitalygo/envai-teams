package orchestrator

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/imagegen"
)

type recordingImageGenerator struct {
	requests []imagegen.Request
	err      error
	cancel   context.CancelFunc
}

func TestImageToolChildUsesDerivedPermissions(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		team := cronTestTeam()
		if enabled {
			team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: "generate_image"}}
		}
		team.Members = []Member{{Agent: AgentDefinition{ID: "artist", Name: "artist", Mode: ModeSubagent, ToolsEnabled: []ToolSpec{{Name: "generate_image"}}}, Role: "leaf"}}
		provider := newFakeProvider([]providerHandler{respondUsage("", 1, 1, ToolCall{ID: "delegate", Name: "delegate_task", Arguments: `{"description":"Draw","prompt":"draw","subagent_type":"artist"}`}), respondUsage("done", 1, 1)}, []providerHandler{respondUsage("", 1, 1, ToolCall{ID: "child-image", Name: "generate_image", Arguments: `{"model":"a/b","prompt":"draw"}`}), respondUsage("child done", 1, 1)})
		runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model", RoleSubagent: "model"}}, provider)
		generator := &recordingImageGenerator{}
		runtime.SetImageGenerator(generator)
		buffer := &EventBuffer{}
		if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("draw")), buffer); err != nil {
			t.Fatal(err)
		}
		if (len(generator.requests) == 1) != enabled {
			t.Fatal("child bypassed derived permission")
		}
		if enabled && (generator.requests[0].CallID != "child-image" || generator.requests[0].TurnID == "" || generator.requests[0].AgentInstanceID == "") {
			t.Fatal("child image missing stable scope")
		}
	}
}

func TestImageToolWithoutInitiatingCredentialNeverSubmits(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests++ }))
	defer server.Close()
	team := cronTestTeam()
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: "generate_image"}}
	provider := newFakeProvider([]providerHandler{respondUsage("", 1, 1, ToolCall{ID: "call", Name: "generate_image", Arguments: `{"model":"a/b","prompt":"draw"}`}), respondUsage("done", 1, 1)}, nil)
	runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	runtime.SetImageGenerator(imagegen.NewClient(imagegen.Config{ControlPlaneBaseURL: server.URL, WebhookURL: "https://example.test/notify"}, server.Client()))
	buffer := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("draw")), buffer); err != nil {
		t.Fatal(err)
	}
	if requests != 0 {
		t.Fatal("internal identity submitted a paid generation")
	}
	if len(eventsOfType(buffer.Events(), EventAgentArtifact)) != 0 {
		t.Fatal("unauthenticated artifact emitted")
	}
}

func (g *recordingImageGenerator) Generate(_ context.Context, _ string, request imagegen.Request) (imagegen.Result, error) {
	g.requests = append(g.requests, request)
	if g.cancel != nil {
		g.cancel()
	}
	return imagegen.Result{GenerationID: "generation-one", ExpiresAt: time.Date(2026, 11, 13, 23, 0, 0, 0, time.UTC), Artifacts: []imagegen.Artifact{{ID: "artifact-one", Name: "image.png", MediaType: "image/png", Size: 12}}}, g.err
}

func TestImageAcceptedErrorsKeepGenerationAndDoNotEmitArtifacts(t *testing.T) {
	for _, test := range []struct {
		cause  error
		status string
	}{{context.DeadlineExceeded, "pending_or_unknown"}, {imagegen.ErrFailed, "failed"}, {imagegen.ErrExpired, "expired_or_unavailable"}} {
		runtime := &Runtime{}
		runtime.SetImageGenerator(&recordingImageGenerator{err: &imagegen.AcceptedError{GenerationID: "accepted-generation", ExpiresAt: time.Now().Add(time.Hour), Cause: test.cause}})
		buffer := &EventBuffer{}
		st := &turnState{ctx: context.Background(), sink: buffer}
		agent := AgentDefinition{ToolsEnabled: []ToolSpec{{Name: "generate_image"}}}
		result := runtime.executeImageTool(st.ctx, st, &AgentRef{InstanceID: "agent"}, agent, PermissionSet{"generate_image": true}, ToolCall{ID: "call", Arguments: `{"model":"a/b","prompt":"draw"}`})
		if result.isError || !strings.Contains(result.content, "accepted-generation") || !strings.Contains(result.content, test.status) {
			t.Fatal(result)
		}
		if len(eventsOfType(buffer.Events(), EventAgentArtifact)) != 0 {
			t.Fatal("unconfirmed artifact emitted")
		}
	}
}

func TestImageToolStreamErrorsAndChildCancellation(t *testing.T) {
	runtime := &Runtime{}
	runtime.SetImageGenerator(&recordingImageGenerator{})
	agent := AgentDefinition{ToolsEnabled: []ToolSpec{{Name: "generate_image"}}}
	call := ToolCall{ID: "call", Arguments: `{"model":"a/b","prompt":"draw"}`}
	for _, failAt := range []string{EventAgentToolStart, EventAgentToolComplete, EventAgentArtifact} {
		st := &turnState{ctx: context.Background(), sink: &failingCronEventSink{failType: failAt}}
		if !runtime.executeImageTool(st.ctx, st, &AgentRef{}, agent, PermissionSet{"generate_image": true}, call).isError {
			t.Fatal("stream failure hidden")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := runtime.executeChildImageTool(ctx, nil, call); !errors.Is(err, errChildCancelled) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	runtime.SetImageGenerator(&recordingImageGenerator{cancel: cancel})
	child := &childTask{st: &turnState{ctx: ctx, sink: &EventBuffer{}}, agent: &AgentRef{}, member: Member{Agent: agent}, derived: map[string]bool{"generate_image": true}}
	if _, _, err := runtime.executeChildImageTool(ctx, child, call); !errors.Is(err, errChildCancelled) {
		t.Fatal(err)
	}
}

func TestImageToolParsesCanonicalArgumentsOnly(t *testing.T) {
	for _, raw := range []string{`{"model":"openai/image","prompt":"draw","dimensions":{"width":1024,"height":1024},"quality":90,"format":"png","aspect_ratio":"1:1","resolution":"1K"}`, `{"model":"model","prompt":"draw"}`} {
		if _, err := parseImageToolCall(raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{`null`, `[]`, `{`, `{"model":"a","model":"b","prompt":"draw"}`, `{"prompt":"draw"}`, `{"model":"a","prompt":" "}`, `{"model":3,"prompt":"draw"}`, `{"model":"a","prompt":"draw","width":100}`, `{"model":"a","prompt":"draw","project_id":"other"}`, `{"model":"a","prompt":"draw","dimensions":{"width":1,"height":1,"bad":2}}`, `{"model":"a","prompt":"draw"} {}`} {
		if _, err := parseImageToolCall(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestImageToolParentLifecycleAndSafeHistory(t *testing.T) {
	for _, test := range []struct {
		name       string
		assigned   bool
		arguments  string
		configured bool
		fail       bool
		want       string
	}{
		{"success", true, `{"model":"a/b","prompt":"draw a tree"}`, true, false, ""},
		{"service error", true, `{"model":"a/b","prompt":"draw"}`, true, true, "image_generation_error"},
		{"denied", false, `{"model":"a/b","prompt":"draw"}`, true, false, "permission_denied"},
		{"invalid", true, `{"prompt":"draw"}`, true, false, "invalid_args"},
		{"unconfigured", true, `{"model":"a/b","prompt":"draw"}`, false, false, "image_generation_unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			team := cronTestTeam()
			if test.assigned {
				team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: "generate_image"}}
			}
			provider := newFakeProvider([]providerHandler{respondUsage("", 1, 1, ToolCall{ID: "provider-call", Name: "generate_image", Arguments: test.arguments}), respondUsage("done", 1, 1)}, nil)
			runtime := newTestRuntime(&fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
			generator := &recordingImageGenerator{}
			if test.fail {
				generator.err = errors.New("upstream secret must never reach history")
			}
			if test.configured {
				runtime.SetImageGenerator(generator)
			}
			buffer := &EventBuffer{}
			if _, err := runtime.ExecuteTurn(context.Background(), cronTestRequest(testUser("start")), buffer); err != nil {
				t.Fatal(err)
			}
			completes := eventsOfType(buffer.Events(), EventAgentToolComplete)
			if len(completes) != 1 {
				t.Fatalf("completes %d", len(completes))
			}
			result := completes[0].Payload["result"].(string)
			if test.want != "" && !strings.Contains(result, test.want) {
				t.Fatalf("result %s", result)
			}
			if strings.Contains(result, "secret") || strings.Contains(result, "download_url") || strings.Contains(result, "draw a tree") {
				t.Fatal("sensitive generation content leaked")
			}
			artifacts := eventsOfType(buffer.Events(), EventAgentArtifact)
			if test.want == "" {
				if len(artifacts) != 1 || artifacts[0].Payload["generation_id"] != "generation-one" {
					t.Fatal("missing artifact reference")
				}
				if len(generator.requests) != 1 || generator.requests[0].CallID != "provider-call" || generator.requests[0].ProjectID != cronTestProjectID {
					t.Fatal("scope or retry identity changed")
				}
			} else if len(artifacts) != 0 {
				t.Fatal("artifact emitted on failure")
			}
		})
	}
}
