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

func TestAutomaticProtectedWikiLookupInheritsAliasesAndBlocksRawReads(t *testing.T) {
	source := fakesystem.Document{Handle: "source", Path: "wiki/raw/source.md", Kind: "raw", Revision: 2, Content: "private@example.test", Checksum: modelContextChecksum("private@example.test"), IsComplete: true}
	artifact := fakesystem.Document{Handle: "artifact", Path: "wiki/artifacts/derived.md", Kind: "artifact", Revision: 3, Content: "private@example.test", Checksum: modelContextChecksum("private@example.test"), IsComplete: true}
	managed := &wikiProjectionFilesystem{documents: map[string]fakesystem.Document{source.Handle: source, artifact.Handle: artifact}}
	resolves := map[string]int{}
	domain := ordinaryWikiDomain(func(_ context.Context, actor wiki.Actor, action string, _ any, output any) error {
		if actor.ProjectID != "prj_1" || actor.ChatID != "cht_1" {
			t.Fatalf("unscoped lookup: %+v", actor)
		}
		resolves[action]++
		switch action {
		case "resolve_source":
			*output.(*wiki.Source) = wiki.Source{ID: "source", Path: source.Path, Handle: source.Handle, Revision: source.Revision, SourceRevision: 3, Checksum: source.Checksum, Lifecycle: "active", HasReference: true}
		case "resolve_artifact":
			*output.(*wiki.Artifact) = wiki.Artifact{ID: "artifact", Handle: artifact.Handle, Path: artifact.Path, Revision: artifact.Revision, Status: "active"}
		default:
			t.Fatalf("unexpected domain action: %s", action)
		}
		return nil
	})
	team := testTeam(nil)
	team.Orchestrator.ToolsEnabled = []ToolSpec{{Name: "wiki_read_source_pii"}, {Name: "wiki_read_artifact_pii"}, {Name: "read"}}
	provider := newFakeProvider([]providerHandler{
		func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			names := toolNames(call.tools)
			if !slices.Contains(names, "delegate_task") || !slices.Contains(names, "read") || slices.Contains(names, "wiki_read_source") || slices.Contains(names, "wiki_read_artifact") {
				t.Fatalf("unexpected protected parent tools: %v", names)
			}
			return respondUsage("", 1, 1, delegateCall("find", "Find the documents", "Read file_id source and artifact_id artifact using protected tools", "wiki_lookup", "", false))(ctx, call)
		},
		func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			return respondUsage("", 1, 1, ToolCall{ID: "raw", Name: "read", Arguments: `{"path":"/wiki/raw/source.md"}`}, ToolCall{ID: "derived", Name: "read", Arguments: `{"path":"/wiki/artifacts/derived.md"}`})(ctx, call)
		},
		func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			denied := 0
			for _, msg := range call.messages {
				if msg.Role == "tool" && strings.Contains(msg.Content, "protected_wiki_required") {
					denied++
				}
			}
			if denied != 2 {
				t.Fatalf("wanted both generic path denials, got %d", denied)
			}
			return respond("Protected lookup completed")(ctx, call)
		},
	}, []providerHandler{
		func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			names := toolNames(call.tools)
			if !slices.Contains(names, "wiki_read_source_pii") || !slices.Contains(names, "wiki_read_artifact_pii") || slices.Contains(names, "wiki_read_source") || slices.Contains(names, "wiki_read_artifact") || slices.Contains(names, "read") || slices.Contains(names, "execute") {
				t.Fatalf("unexpected protected child tools: %v", names)
			}
			for _, forbidden := range []string{"wiki_list_categories", "wiki_get_category_index", "wiki_query_category_index", "wiki_search_artifacts"} {
				if slices.Contains(names, forbidden) {
					t.Fatalf("unassigned raw catalog capability offered: %s", forbidden)
				}
			}
			guidance := strings.ToLower(firstSystem(call))
			for _, required := range []string{"explicitly offered _pii wiki read variants", "exact file ids or citation paths", "catalog/search only if explicitly offered", "never ask the caller to read raw paths"} {
				if !strings.Contains(guidance, required) {
					t.Fatalf("missing protected lookup guidance: %s", required)
				}
			}
			return respondUsage("", 1, 1, ToolCall{ID: "source", Name: "wiki_read_source_pii", Arguments: `{"file_id":"source"}`}, ToolCall{ID: "artifact", Name: "wiki_read_artifact_pii", Arguments: `{"artifact_id":"artifact"}`})(ctx, call)
		},
		func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			found := 0
			for _, msg := range call.messages {
				if msg.Role != "tool" {
					continue
				}
				if strings.Contains(msg.Content, "private@example.test") {
					t.Fatal("raw document content reached protected lookup")
				}
				if strings.Contains(msg.Content, "[EMAIL_1]") {
					found++
				}
			}
			if found != 2 {
				t.Fatalf("wanted two protected documents, got %d", found)
			}
			return respond("Evidence: [EMAIL_1]")(ctx, call)
		},
	})
	rt := NewRuntime(rootSkillResolver(team), provider, subagent.Config{SubagentDepth: 1})
	rt.SetWiki(&wiki.Service{Domain: domain, Filesystem: func(wiki.Actor) (wiki.ManagedFS, error) { return managed, nil }})
	rt.SetCodeExecutor(newSessionCapableExecutor(sprites.ExecResult{}, 1))
	req := testRequest("cht_1", testUser("Find budget evidence"))
	req.ProjectID = "prj_1"
	req.APIKeyID = "key_1"
	req.CompletionID = "cmpl_1"
	req.Anonymize = true
	req.PrivacyTurn = newWikiEnumRewriteTurn(t)
	req.Claim = &completions.Claim{Token: "claim_1", Fence: 1}
	req.Filesystem = fakesystem.NewMemory("wsp_1")
	completion, err := rt.ExecuteTurn(context.Background(), req, &EventBuffer{})
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("protected lookup status=%s err=%v", completion.Status, err)
	}
	// Source read resolves before and after the read to verify lifecycle.
	if resolves["resolve_source"] != 2 || resolves["resolve_artifact"] != 1 {
		t.Fatalf("unexpected raw/artifact resolution: %v", resolves)
	}
}
