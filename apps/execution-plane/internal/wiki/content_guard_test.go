package wiki

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/vfsguard"
)

type guardSpy struct {
	calls       int
	projectID   string
	workspaceID string
	refuse      bool
}

func (s *guardSpy) Shared(ctx context.Context, projectID, workspaceID string, mutate func(context.Context) error) error {
	s.calls++
	s.projectID = projectID
	s.workspaceID = workspaceID
	if s.refuse {
		return vfsguard.ErrWorkspaceUnavailable
	}
	return mutate(ctx)
}

func mutationDomain() domainFunc {
	return func(_ context.Context, _ Actor, action string, _, output any) error {
		switch action {
		case "resolve_artifact":
			return resultInto(Artifact{ID: "artifact", Handle: "doc", Revision: 1}, output)
		case "register_artifact_mutation":
			return resultInto(artifactIntent{ArtifactID: "artifact", LeaseRequestID: "lease", ExpectedFence: 7, Handle: "doc", Holder: "holder"}, output)
		case "project_artifact":
			return resultInto(Artifact{ID: "artifact", Revision: 2}, output)
		}
		return errors.New("unexpected domain call " + action)
	}
}

func TestManagedMutationRunsUnderContentGuard(t *testing.T) {
	fs := &fakeFS{}
	spy := &guardSpy{}
	service := serviceWith(fs, mutationDomain())
	service.Guard = spy

	if _, err := service.MutateArtifact(context.Background(), actor("retrieval"), "update", map[string]any{"mutation_id": "mutation", "artifact_id": "artifact", "expected_revision": float64(1), "content": "new"}); err != nil {
		t.Fatalf("MutateArtifact() error = %v", err)
	}
	if spy.calls != 1 {
		t.Fatalf("guard saw %d calls, want exactly one around the managed mutation", spy.calls)
	}
	if spy.projectID != "prj_a" || spy.workspaceID != "wsp_a" {
		t.Errorf("guard scope = (%q, %q), want the operation actor scope", spy.projectID, spy.workspaceID)
	}
	if len(fs.mutations) != 1 {
		t.Fatalf("managed mutations = %d, want 1", len(fs.mutations))
	}
}

func TestManagedMutationRefusedByContentGuardDoesNotReachVFS(t *testing.T) {
	fs := &fakeFS{}
	spy := &guardSpy{refuse: true}
	service := serviceWith(fs, mutationDomain())
	service.Guard = spy

	_, err := service.MutateArtifact(context.Background(), actor("retrieval"), "update", map[string]any{"mutation_id": "mutation", "artifact_id": "artifact", "expected_revision": float64(1), "content": "new"})
	if !errors.Is(err, vfsguard.ErrWorkspaceUnavailable) {
		t.Fatalf("MutateArtifact() error = %v, want ErrWorkspaceUnavailable", err)
	}
	if spy.calls != 1 {
		t.Fatalf("guard saw %d calls, want 1", spy.calls)
	}
	if len(fs.mutations) != 0 {
		t.Fatalf("late managed mutation reached the vfs: %v", fs.mutations)
	}
}

func TestManagedMutationWithoutContentGuardKeepsDirectPath(t *testing.T) {
	fs := &fakeFS{}
	service := serviceWith(fs, mutationDomain())

	if _, err := service.MutateArtifact(context.Background(), actor("retrieval"), "update", map[string]any{"mutation_id": "mutation", "artifact_id": "artifact", "expected_revision": float64(1), "content": "new"}); err != nil {
		t.Fatalf("MutateArtifact() error = %v", err)
	}
	if len(fs.mutations) != 1 {
		t.Fatalf("managed mutations = %d, want 1", len(fs.mutations))
	}
}
