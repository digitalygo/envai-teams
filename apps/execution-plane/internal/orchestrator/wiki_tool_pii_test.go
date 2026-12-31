package orchestrator

import (
	"context"
	"encoding/json"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

func TestWikiPIIAliasesProtectOnlyDocumentContent(t *testing.T) {
	ctx := context.Background()
	analyzer := &protocolRewritingAnalyzer{}
	svc, err := pii.NewService(analyzer, newPrivacyTestStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := svc.Begin(ctx, pii.Scope{ProjectID: trustProjectA, WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	source := fakesystem.Document{Handle: "source-handle", Path: "wiki/raw/Din Din.md", Kind: "raw", Revision: 11, Checksum: modelContextChecksum("Din Din"), Content: "Din Din", TotalBytes: 9007199254740993, IsComplete: true}
	artifact := fakesystem.Document{Handle: "artifact-handle", Path: "wiki/artifacts/Din Din.md", Kind: "artifact", Revision: 13, Content: "Din Din", Checksum: modelContextChecksum("Din Din"), IsComplete: true}
	fs := &wikiProjectionFilesystem{documents: map[string]fakesystem.Document{source.Handle: source, artifact.Handle: artifact}}
	domainCalls := 0
	domain := ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, action string, _ any, output any) error {
		domainCalls++
		switch action {
		case "resolve_source":
			*output.(*wiki.Source) = wiki.Source{ID: "source", Path: source.Path, Handle: source.Handle, Revision: source.Revision, Checksum: source.Checksum, SourceRevision: 7, Lifecycle: "active", HasReference: true}
		case "resolve_artifact":
			*output.(*wiki.Artifact) = wiki.Artifact{ID: "artifact", Handle: artifact.Handle, Path: artifact.Path, Revision: artifact.Revision, Status: "active"}
		default:
			t.Fatalf("unexpected action %s", action)
		}
		return nil
	})
	rt := &Runtime{}
	rt.SetWiki(&wiki.Service{Domain: domain, Filesystem: func(wiki.Actor) (wiki.ManagedFS, error) { return fs, nil }})
	req := testRequest("cht_1", testUser("read wiki"))
	req.Claim = &completions.Claim{Token: "claim_1", Fence: 1}
	st := &turnState{req: req, turnID: "cmpl_1"}
	call := ToolCall{Name: "wiki_read_source_pii", Arguments: `{"file_id":"source"}`}
	if _, failed := rt.executeWikiTool(ctx, st, call); !failed || domainCalls != 0 {
		t.Fatal("plain turn read protected alias")
	}
	st.req.PrivacyTurn = turn
	plain, failed := rt.executeWikiTool(ctx, st, ToolCall{Name: "wiki_read_source", Arguments: call.Arguments})
	if failed || !strings.Contains(plain, `"content":"Din Din"`) || len(turn.Dictionary()) != 0 {
		t.Fatalf("plain=%s", plain)
	}
	protected, failed := rt.executeWikiTool(ctx, st, call)
	if failed || !strings.Contains(protected, `"content":"[ORG_1]"`) || !strings.Contains(protected, `"path":"wiki/raw/Din Din.md"`) || !strings.Contains(protected, `"total_bytes":9007199254740993`) {
		t.Fatalf("protected=%s", protected)
	}
	protectedArtifact, failed := rt.executeWikiTool(ctx, st, ToolCall{Name: "wiki_read_artifact_pii", Arguments: `{"artifact_id":"artifact"}`})
	if failed {
		t.Fatalf("artifact=%s", protectedArtifact)
	}
	parsed := decodeModelContextJSON(t, protectedArtifact)
	doc := parsed["document"].(map[string]any)
	if doc["content"] != "[ORG_1]" || doc["revision"] != json.Number("13") || doc["path"] != artifact.Path {
		t.Fatalf("artifact=%+v", parsed)
	}
	agent := AgentDefinition{ToolsEnabled: []ToolSpec{{Name: "wiki_read_source_pii"}, {Name: "wiki_read_artifact_pii"}}}
	var names []string
	for _, tool := range WikiToolsForAgent("retrieval", agent) {
		names = append(names, tool.Name)
	}
	joined := strings.Join(names, ",")
	if strings.Contains(joined, ",wiki_read_source,") || strings.Contains(joined, ",wiki_read_artifact,") || !strings.Contains(joined, "wiki_read_source_pii") || !strings.Contains(joined, "wiki_read_artifact_pii") {
		t.Fatalf("tools=%v", names)
	}
	for _, path := range []string{"/wiki/raw/file.md", "/wiki/artifacts/file.md", "//wiki/raw/./file.md"} {
		encoded, _ := json.Marshal(map[string]string{"path": path})
		if !blockedProtectedWikiPath(agent, ToolCall{Name: "read", Arguments: string(encoded)}) {
			t.Fatalf("clear read accepted %s", path)
		}
	}
	if blockedProtectedWikiPath(agent, ToolCall{Name: "read", Arguments: `{"path":"/artifact/file.md"}`}) {
		t.Fatal("unrelated read blocked")
	}
}

func TestProtectedWikiToolsRequireExplicitCatalogSelection(t *testing.T) {
	agent := AgentDefinition{ToolsEnabled: []ToolSpec{{Name: "wiki_read_source_pii"}, {Name: "wiki_get_category_index"}}}
	tools := WikiToolsForAgent("retrieval", agent)
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.Name] = true
	}
	if len(names) != 2 || !names["wiki_read_source_pii"] || !names["wiki_get_category_index"] {
		t.Fatalf("unexpected effective tools: %v", names)
	}
	lookup := wikiLookupToolsForAgent(agent)
	if len(lookup) != 2 {
		t.Fatalf("lookup tools: %v", lookup)
	}
	for _, path := range []string{"/wiki/raw/file.md", "/wiki/artifacts/file.md"} {
		raw, _ := json.Marshal(map[string]string{"path": path})
		if !blockedProtectedWikiPath(agent, ToolCall{Name: "read", Arguments: string(raw)}) {
			t.Fatal("unapproved generic read")
		}
	}
	ordinary := WikiToolsForAgent("retrieval", AgentDefinition{})
	if len(ordinary) <= len(tools) {
		t.Fatal("ordinary Wiki catalog changed")
	}
}
