package wiki_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
	"github.com/jackc/pgx/v5/pgxpool"
)

func crossRejectInvalidArtifactContent(t *testing.T, ctx context.Context, pool *pgxpool.Pool, service *wiki.Service, actor wiki.Actor, artifact wiki.Artifact) {
	t.Helper()
	fs, err := service.Filesystem(actor)
	if err != nil {
		t.Fatal(err)
	}
	before, err := fs.ReadAll(ctx, artifact.Handle)
	if err != nil {
		t.Fatal(err)
	}
	fenceBefore, err := fs.LeaseFence(ctx, "handle:"+artifact.Handle)
	if err != nil {
		t.Fatal(err)
	}
	inventoryBefore, err := fs.Inventory(ctx, "artifact", "", "")
	if err != nil {
		t.Fatal(err)
	}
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
			t.Run("reject_content/"+operation+"/"+input.name, func(t *testing.T) {
				mutationID := usage.ID("wmut_")
				args := map[string]any{"mutation_id": mutationID, "artifact_id": artifact.ID, "expected_revision": artifact.Revision, "path": "artifacts/rejected-" + input.name + ".md"}
				if input.present {
					args["content"] = input.content
				}
				if _, err := service.Execute(ctx, actor, "wiki_"+operation+"_artifact", args); wiki.ErrorCode(err) != "invalid_request" {
					t.Fatalf("invalid content accepted: %v", err)
				}
				var intents int
				if err := pool.QueryRow(ctx, `SELECT count(*) FROM wiki_mutation_intents WHERE id=$1`, mutationID).Scan(&intents); err != nil || intents != 0 {
					t.Fatalf("invalid content persisted mutation intent: %d %v", intents, err)
				}
				after, err := fs.ReadAll(ctx, artifact.Handle)
				if err != nil || !reflect.DeepEqual(before, after) {
					t.Fatalf("invalid content changed authoritative document: before=%+v after=%+v error=%v", before, after, err)
				}
				fenceAfter, err := fs.LeaseFence(ctx, "handle:"+artifact.Handle)
				if err != nil || fenceAfter != fenceBefore {
					t.Fatalf("invalid content changed lease fence: %d -> %d error=%v", fenceBefore, fenceAfter, err)
				}
				inventoryAfter, err := fs.Inventory(ctx, "artifact", "", "")
				if err != nil || !reflect.DeepEqual(inventoryBefore, inventoryAfter) {
					t.Fatalf("invalid content changed artifact inventory: before=%+v after=%+v error=%v", inventoryBefore, inventoryAfter, err)
				}
			})
		}
	}
}
