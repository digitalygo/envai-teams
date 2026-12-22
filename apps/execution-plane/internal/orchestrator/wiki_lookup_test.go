package orchestrator

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/sprites"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

func TestAutomaticWikiLookupFindsPathForRootRead(t *testing.T) {
	content := "Budget targets. data:image/webp;base64,UklGRg== Recorded locally."
	document := fakesystem.Document{Handle: "source", Path: "wiki/raw/source.md", Kind: "raw", Revision: 2, Checksum: modelContextChecksum(content), Content: content, IsComplete: true}
	managed := &wikiProjectionFilesystem{documents: map[string]fakesystem.Document{document.Handle: document}}
	domain := ordinaryWikiDomain(func(_ context.Context, actor wiki.Actor, action string, _, output any) error {
		if actor.ProjectID != testProjectID || action != "resolve_source" {
			t.Fatalf("unscoped or unexpected lookup %q: %+v", action, actor)
		}
		*output.(*wiki.Source) = wiki.Source{ID: "source", Path: document.Path, Handle: document.Handle, Revision: document.Revision, SourceRevision: 3, Checksum: document.Checksum, Lifecycle: "active", HasReference: true}
		return nil
	})
	resolver := rootSkillResolver(testTeam(nil))
	provider := newFakeProvider([]providerHandler{
		func(_ context.Context, call providerCall) (ProviderResponse, error) {
			if !slices.Contains(toolNames(call.tools), "delegate_task") ||
				!strings.Contains(firstSystem(call), "subagent_type wiki_lookup") ||
				!strings.Contains(firstSystem(call), "Application listings are not the workspace Wiki") {
				t.Fatalf("missing automatic Wiki delegate: %v", toolNames(call.tools))
			}
			return respondUsage("", 1, 1, delegateCall("find", "Find the source", "Find budget target evidence", "wiki_lookup", "", false))(context.Background(), call)
		},
		func(_ context.Context, call providerCall) (ProviderResponse, error) {
			if !strings.Contains(toolResultsByCallID(call)["find"], "/wiki/raw/source.md") {
				t.Fatalf("no source returned: %+v", call.messages)
			}
			return respondUsage("", 1, 1, ToolCall{ID: "source", Name: "read", Arguments: `{"path":"/wiki/raw/source.md"}`})(context.Background(), call)
		},
		func(_ context.Context, call providerCall) (ProviderResponse, error) {
			result := toolResultsByCallID(call)["source"]
			if !strings.Contains(result, "Budget targets.") || strings.Contains(result, "data:image/") {
				t.Fatalf("invalid source result: %s", result)
			}
			return respond("Found the evidence")(context.Background(), call)
		},
	}, []providerHandler{
		func(_ context.Context, call providerCall) (ProviderResponse, error) {
			names := toolNames(call.tools)
			if len(names) != 6 || !slices.Contains(names, "wiki_read_source") || slices.Contains(names, "wiki_create_artifact") || slices.Contains(names, "execute") {
				t.Fatalf("lookup tools: %v", names)
			}
			return respondUsage("", 1, 1, ToolCall{ID: "preview", Name: "wiki_read_source", Arguments: `{"file_id":"source"}`})(context.Background(), call)
		},
		func(_ context.Context, call providerCall) (ProviderResponse, error) {
			if result := toolResultsByCallID(call)["preview"]; !strings.Contains(result, "wiki/raw/source.md") {
				t.Fatalf("managed lookup did not return the source: %s", result)
			}
			return respond("Source: /wiki/raw/source.md")(context.Background(), call)
		},
	})
	rt := NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	rt.SetWiki(&wiki.Service{Domain: domain, Filesystem: func(wiki.Actor) (wiki.ManagedFS, error) { return managed, nil }})
	rt.SetCodeExecutor(newSessionCapableExecutor(sprites.ExecResult{}, 1))
	req := testRequest("cht_auto_wiki", testUser("What do our Wiki sources say about budget?"))
	req.Claim = &completions.Claim{Token: "claim", Fence: 1}
	req.Filesystem = fakesystem.NewMemory("wsp_auto")
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("completion=%+v err=%v", completion, err)
	}
	if len(provider.ChildCalls()) != 2 {
		t.Fatalf("child calls = %d", len(provider.ChildCalls()))
	}
}

func TestAutomaticWikiLookupIsScopedAndDoesNotMutateTeam(t *testing.T) {
	fs := fakesystem.NewMemory("wsp_scope")
	rt := &Runtime{}
	st := &turnState{rt: rt, fs: fs, team: testTeam(nil, member("wiki_lookup", nil))}
	st.addWikiLookup()
	if st.wikiLookupName() != "" {
		t.Fatal("lookup available without managed Wiki")
	}
	rt.SetWiki(&wiki.Service{})
	st.perms = PermissionSet{"read": false}
	st.addWikiLookup()
	if st.wikiLookupName() != "" {
		t.Fatal("lookup accepted without read permission")
	}
	st.perms = nil
	st.addWikiLookup()
	if st.wikiLookupName() != "wiki_lookup_2" || len(st.team.Members) != 2 {
		t.Fatalf("name collision: %+v", st.team.Members)
	}
}
