package wiki

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

func TestArtifactContentMustBePresentStringBeforeEffects(t *testing.T) {
	for _, operation := range []string{"create", "update"} {
		for _, input := range []struct {
			name    string
			content any
			present bool
		}{
			{name: "missing"},
			{name: "null", present: true},
			{name: "number", content: float64(42), present: true},
			{name: "boolean", content: true, present: true},
			{name: "object", content: map[string]any{"text": "keep"}, present: true},
			{name: "array", content: []any{"keep"}, present: true},
		} {
			t.Run(operation+"/"+input.name, func(t *testing.T) {
				service := &Service{
					Domain: domainFunc(func(context.Context, Actor, string, any, any) error {
						t.Fatal("invalid content reached domain registration")
						return nil
					}),
					Filesystem: func(Actor) (ManagedFS, error) {
						t.Fatal("invalid content reached filesystem access")
						return nil, nil
					},
				}
				args := map[string]any{"mutation_id": "mutation", "artifact_id": "artifact", "path": "artifacts/a.md", "expected_revision": float64(1)}
				if input.present {
					args["content"] = input.content
				}
				if _, err := service.Execute(context.Background(), actor("retrieval"), "wiki_"+operation+"_artifact", args); ErrorCode(err) != "invalid_request" {
					t.Fatalf("invalid content accepted: %v", err)
				}
			})
		}
	}
}

func TestArtifactExplicitEmptyContentAndContentlessDelete(t *testing.T) {
	for _, operation := range []string{"create", "update", "delete"} {
		t.Run(operation, func(t *testing.T) {
			fs := &fakeFS{}
			registered, projected := 0, 0
			service := serviceWith(fs, func(_ context.Context, _ Actor, action string, args, output any) error {
				switch action {
				case "resolve_artifact":
					return resultInto(Artifact{ID: "artifact", Handle: "doc_a", Revision: 1}, output)
				case "register_artifact_mutation":
					registered++
					checksum, present := args.(map[string]any)["expected_checksum"]
					if operation == "delete" {
						if present {
							t.Fatal("delete includes replacement-content checksum")
						}
					} else if sum := sha256.Sum256(nil); checksum != hex.EncodeToString(sum[:]) {
						t.Fatal("explicit empty content checksum lost", checksum)
					}
					return resultInto(artifactIntent{MutationID: "mutation", ArtifactID: "artifact", LeaseRequestID: "lease", ExpectedFence: 7, Handle: "doc_a", Path: "artifacts/a.md", Holder: "holder"}, output)
				case "project_artifact":
					projected++
					return resultInto(Artifact{ID: "artifact", Revision: 2}, output)
				}
				return fmt.Errorf("unexpected action %s", action)
			})
			args := map[string]any{"mutation_id": "mutation", "artifact_id": "artifact", "path": "artifacts/a.md", "expected_revision": float64(1)}
			role := "outbox"
			if operation != "delete" {
				role = "retrieval"
				args["content"] = ""
			}
			if _, err := service.Execute(context.Background(), actor(role), "wiki_"+operation+"_artifact", args); err != nil {
				t.Fatal(err)
			}
			if registered != 1 || projected != 1 || len(fs.mutations) != 1 || len(fs.grantRequests) != 1 {
				t.Fatalf("mutation flow changed: %d %d %v %v", registered, projected, fs.mutations, fs.grantRequests)
			}
			mutation := fs.mutations[0]
			if mutation.Operation != operation || mutation.Content != "" || (operation != "create" && mutation.ExpectedRevision != 1) {
				t.Fatal("mutation or CAS changed", mutation)
			}
			fs.receipt = &fakesystem.Receipt{ID: "mutation", Status: "applied", Handle: "doc_a", Revision: 2}
			if _, err := service.Execute(context.Background(), actor(role), "wiki_"+operation+"_artifact", args); err != nil || len(fs.mutations) != 1 || projected != 2 {
				t.Fatal("receipt replay rewrote empty content", err)
			}
		})
	}
}

func TestArtifactInvalidContentDoesNotBypassActorAuthorization(t *testing.T) {
	service := &Service{}
	for _, name := range []string{"wiki_create_artifact", "wiki_update_artifact", "wiki_delete_artifact"} {
		if _, err := service.Execute(context.Background(), Actor{}, name, map[string]any{"mutation_id": "mutation"}); ErrorCode(err) != "forbidden_tool" {
			t.Fatal(name, err)
		}
	}
}
