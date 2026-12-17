package orchestrator

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
)

func TestParentDeleteArtifactClientCollisionHonorsLiveRelay(t *testing.T) {
	t.Parallel()

	rt := newTestRuntime(&fakeResolver{team: testTeam(nil)}, newFakeProvider(nil, nil))
	ctx := context.Background()
	buf := &EventBuffer{}
	req := testRequest("cht_delete_relay", testUser("Delete the artifact"))
	req.ClientInference = &ClientInference{Source: ClientInferenceSourceProject, Provider: newPlanStreamProvider(nil, nil)}

	st := &turnState{
		rt:               rt,
		ctx:              ctx,
		req:              req,
		team:             testTeam(nil),
		sink:             buf,
		parentInstanceID: NewInstanceID(),
		clientTools:      clienttools.NewBroker(&fakeClientSigner{sig: "sig", kid: "kid"}, "cmpl_turn"),
		parentClientToolByName: map[string]clienttools.Definition{
			deleteArtifactToolName: clientToolDef(deleteArtifactToolName, 50*time.Millisecond),
		},
	}
	parent := &Completion{ID: NewCompletionID(), InstanceID: st.parentInstanceID}
	st.lifecycle = newTurnLifecycle(ctx, buf, parent)

	results, err := rt.executeParentTools(st, []ToolCall{{ID: "d1", Name: deleteArtifactToolName, Arguments: `{"path":"/artifact/keep.md"}`}})
	if err != nil {
		t.Fatalf("executeParentTools() error = %v", err)
	}
	if len(results) != 1 || !results[0].isError || !strings.Contains(results[0].content, "client_inference_unavailable") {
		t.Fatalf("results = %+v, want one client_inference_unavailable error", results)
	}
	if got := len(eventsOfType(buf.Events(), EventAgentToolRequest)); got != 0 {
		t.Fatalf("agent.tool.request count = %d, want 0 under a live relay", got)
	}

	delete(st.parentClientToolByName, deleteArtifactToolName)
	results, err = rt.executeParentTools(st, []ToolCall{{ID: "d2", Name: deleteArtifactToolName, Arguments: `{"path":"/artifact/keep.md"}`}})
	if err != nil {
		t.Fatalf("executeParentTools() error = %v", err)
	}
	if len(results) != 1 || !results[0].isError || !strings.Contains(results[0].content, "permission_denied") {
		t.Fatalf("results = %+v, want one permission_denied error without a client tool", results)
	}
}
