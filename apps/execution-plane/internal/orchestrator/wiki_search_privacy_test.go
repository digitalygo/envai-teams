package orchestrator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type wikiSearchPrivacyFS struct {
	wiki.ManagedFS
	inventory fakesystem.Inventory
}

func (f wikiSearchPrivacyFS) Inventory(context.Context, string, string, string) (fakesystem.Inventory, error) {
	return f.inventory, nil
}
func TestProtectedWikiSearchNumericMetadataCompletesForeground(t *testing.T) {
	turn := newWikiEnumRewriteTurn(t)
	provider := newFakeProvider([]providerHandler{
		respondUsageCost("", 1, 1, 0.1, delegateCall("delegate", "lookup", "search wiki", "researcher", "", false)),
		respond("done"),
	}, []providerHandler{
		respondUsageCost("", 1, 1, 0.01, ToolCall{ID: "search", Name: "wiki_search_artifacts", Arguments: `{"query":"question"}`}),
		respond("child done"),
	})
	fs := wikiSearchPrivacyFS{inventory: fakesystem.Inventory{Revision: 123456789, ExaminedCount: 123456, TotalCount: 123456, IsComplete: true, Entries: []fakesystem.Document{{Handle: "artifact-handle", Path: "private@example.test", Revision: 123456789, Checksum: modelContextChecksum("synthetic artifact")}}}}
	domain := ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, action string, _ any, out any) error {
		switch action {
		case "list_categories":
			*out.(*wiki.Categories) = wiki.Categories{}
		case "resolve_artifact":
			*out.(*wiki.Artifact) = wiki.Artifact{ID: "artifact_exact", Handle: "artifact-handle"}
		default:
			t.Fatalf("unexpected domain action: %s", action)
		}
		return nil
	})
	perms := PermissionSet{"read": true}
	rt := newTestRuntime(&fakeResolver{team: testTeam(perms, member("researcher", perms)), defaults: map[string]string{RoleOrchestrator: "root", RoleSubagent: "child"}}, provider)
	rt.SetWiki(&wiki.Service{Domain: domain, Filesystem: func(wiki.Actor) (wiki.ManagedFS, error) { return fs, nil }})
	req := testRequest("cht_1", testUser("lookup"))
	req.CompletionID = "cmpl_1"
	req.Anonymize = true
	req.PrivacyTurn = turn
	req.Claim = &completions.Claim{Token: "claim_1", Fence: 1}
	buffer := &EventBuffer{}
	result, err := rt.ExecuteTurn(context.Background(), req, buffer)
	if err != nil || result.Status != StatusSucceeded {
		t.Fatalf("protected search failed: status=%s err=%v", result.Status, err)
	}
	tools := eventsOfType(buffer.Events(), EventAgentToolComplete)
	if len(tools) != 1 || tools[0].Payload["is_error"] == true {
		t.Fatalf("expected successful search completion, got %d", len(tools))
	}
	raw, ok := tools[0].Payload["result"].(string)
	if !ok {
		t.Fatal("missing tool result")
	}
	if !strings.Contains(raw, "private@example.test") || strings.Contains(raw, "[EMAIL_1]") {
		t.Fatal("default-none path unexpectedly rewritten")
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got["inventory_revision"] != float64(123456789) || got["examined_count"] != float64(123456) || got["total_count"] != float64(123456) {
		t.Fatal("wrong inventory metadata")
	}
}

func TestProtectedWikiSearchRejectsMalformedMetadata(t *testing.T) {
	const fixture = `{"entries":[{"artifact_id":"private@example.test","path":"private@example.test","revision":123456789,"checksum":"private@example.test"}],"inventory_revision":123456789,"examined_count":123456,"total_count":123456,"is_complete":false,"next_cursor":"private@example.test"}`
	cases := map[string]string{
		"negative revision":       strings.Replace(fixture, `"revision":123456789`, `"revision":-1`, 1),
		"fractional revision":     strings.Replace(fixture, `"revision":123456789`, `"revision":1.5`, 1),
		"exponent revision":       strings.Replace(fixture, `"revision":123456789`, `"revision":1e2`, 1),
		"oversize inventory":      strings.Replace(fixture, `"inventory_revision":123456789`, `"inventory_revision":9007199254740992`, 1),
		"negative total":          strings.Replace(fixture, `"total_count":123456`, `"total_count":-1`, 1),
		"count string":            strings.Replace(fixture, `"examined_count":123456`, `"examined_count":"123456"`, 1),
		"malicious cursor object": strings.Replace(fixture, `"next_cursor":"private@example.test"`, `"next_cursor":{"number":123456}`, 1),
		"unknown root":            strings.Replace(fixture, `"is_complete":false`, `"unknown":123456`, 1),
		"unknown entry":           strings.Replace(fixture, `"checksum":"private@example.test"`, `"unknown":123456`, 1),
		"entry text numeric":      strings.Replace(fixture, `"path":"private@example.test"`, `"path":123456`, 1),
		"invalid boolean":         strings.Replace(fixture, `"is_complete":false`, `"is_complete":"false"`, 1),
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			turn := newWikiEnumRewriteTurn(t)
			decoded, err := decodeJSONValue(input)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = protectWikiArtifactSearchResult(context.Background(), turn, decoded); err == nil {
				t.Fatal("malformed metadata accepted")
			}
		})
	}
	turn := newWikiEnumRewriteTurn(t)
	decoded, err := decodeJSONValue(fixture)
	if err != nil {
		t.Fatal(err)
	}
	got, err := protectWikiArtifactSearchResult(context.Background(), turn, decoded)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(got)
	if strings.Contains(string(encoded), "private@example.test") || strings.Count(string(encoded), "[EMAIL_1]") != 4 {
		t.Fatal("untrusted text bypassed analyzer")
	}
	if !strings.Contains(string(encoded), `"inventory_revision":123456789`) {
		t.Fatal("trusted metadata lost")
	}
}

func TestProtectedWikiSearchLocalDirectResultProvenance(t *testing.T) {
	turn := newWikiEnumRewriteTurn(t)
	provider := newFakeProvider(nil, nil)
	fs := wikiSearchPrivacyFS{inventory: fakesystem.Inventory{Revision: 123456789, ExaminedCount: 123456, TotalCount: 123456, IsComplete: true, Entries: []fakesystem.Document{{Handle: "artifact-handle", Path: "private@example.test", Revision: 123456789, Checksum: modelContextChecksum("synthetic artifact")}}}}
	domain := ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, action string, _ any, out any) error {
		switch action {
		case "list_categories":
			*out.(*wiki.Categories) = wiki.Categories{}
		case "resolve_artifact":
			*out.(*wiki.Artifact) = wiki.Artifact{ID: "artifact_exact", Handle: "artifact-handle"}
		default:
			t.Fatalf("unexpected domain action: %s", action)
		}
		return nil
	})
	perms := PermissionSet{"read": true}
	rt := newTestRuntime(&fakeResolver{team: testTeam(perms), defaults: map[string]string{RoleOrchestrator: "root"}}, provider)
	rt.SetWiki(&wiki.Service{Domain: domain, Filesystem: func(wiki.Actor) (wiki.ManagedFS, error) { return fs, nil }})
	req := testRequest("cht_1", testUser("lookup"))
	req.CompletionID = "cmpl_1"
	req.Anonymize = true
	req.PrivacyTurn = turn
	req.Claim = &completions.Claim{Token: "claim_1", Fence: 1}
	req.LocalOperation = localOp("wiki_search_artifacts", `{"query":"question"}`)
	buffer := &EventBuffer{}
	result, err := rt.ExecuteTurn(context.Background(), req, buffer)
	if err != nil || result.Status != StatusSucceeded {
		t.Fatalf("protected direct search failed: status=%s err=%v", result.Status, err)
	}
	tools := eventsOfType(buffer.Events(), EventAgentToolComplete)
	if len(tools) != 1 || tools[0].Payload["is_error"] == true || !tools[0].preparedToolMetadata {
		t.Fatal("validated search did not carry provenance")
	}
	projected, err := ProtectEvent(context.Background(), turn, tools[0])
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := projected.Payload["result"].(string)
	if !strings.Contains(raw, "private@example.test") || !strings.Contains(raw, `"inventory_revision":123456789`) {
		t.Fatal("cleartext display result changed")
	}
	if provider.CallCount() != 0 {
		t.Fatal("direct search called provider")
	}
}
