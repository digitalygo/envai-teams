package wiki

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

type domainFunc func(context.Context, Actor, string, any, any) error

func (f domainFunc) Call(ctx context.Context, actor Actor, action string, args, output any) error {
	return f(ctx, actor, action, args, output)
}
func resultInto(value, output any) error {
	if output == nil {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, output)
}

type decisionsFunc func(context.Context, decisions.Request) (decisions.Response, error)

func (f decisionsFunc) Decide(ctx context.Context, request decisions.Request) (decisions.Response, error) {
	return f(ctx, request)
}

type fakeFS struct {
	acquireFailures int
	read            func(string) (fakesystem.Document, error)
	inventory       fakesystem.Inventory
	receipt         *fakesystem.Receipt
	mutations       []fakesystem.Mutation
	grantRequests   []fakesystem.LeaseRequest
	queued          bool
	err             error
}

func (f *fakeFS) ReadAll(_ context.Context, id string) (fakesystem.Document, error) {
	if f.read != nil {
		return f.read(id)
	}
	sum := sha256.Sum256([]byte(id))

	return fakesystem.Document{Handle: id, Revision: 1, Content: id, Checksum: hex.EncodeToString(sum[:])}, f.err
}
func (f *fakeFS) Inventory(context.Context, string, string, string) (fakesystem.Inventory, error) {
	return f.inventory, f.err
}
func (f *fakeFS) LeaseFence(context.Context, string) (int64, error) { return 7, f.err }
func (f *fakeFS) Acquire(_ context.Context, r fakesystem.LeaseRequest) (fakesystem.LeaseResult, error) {
	f.grantRequests = append(f.grantRequests, r)
	if f.acquireFailures > 0 {
		f.acquireFailures--
		return fakesystem.LeaseResult{}, &fakesystem.ManagedError{Code: "lease_lost"}
	}
	if f.err != nil {
		return fakesystem.LeaseResult{}, f.err
	}
	if f.queued {
		f.queued = false
		return fakesystem.LeaseResult{Status: "queued"}, nil
	}
	return fakesystem.LeaseResult{Status: "granted", Grant: &fakesystem.LeaseGrant{RequestID: r.RequestID, Resource: r.Resource, Holder: r.Holder, Fence: 8}}, nil
}
func (f *fakeFS) Release(context.Context, fakesystem.LeaseGrant) error { return nil }
func (f *fakeFS) Mutate(_ context.Context, m fakesystem.Mutation) (fakesystem.Receipt, error) {
	f.mutations = append(f.mutations, m)
	return fakesystem.Receipt{ID: m.ID, Status: "applied", Handle: "doc_a", Revision: 2}, f.err
}
func (f *fakeFS) Receipt(context.Context, string) (fakesystem.Receipt, error) {
	if f.receipt != nil {
		return *f.receipt, nil
	}
	return fakesystem.Receipt{}, &fakesystem.ManagedError{Code: "not_found"}
}
func actor(role string) Actor {
	a := Actor{ProjectID: "prj_a", APIKeyID: "key_a", WorkspaceID: "wsp_a"}
	if role == "retrieval" {
		a.TurnID = "turn"
		a.ChatID = "chat"
		a.ClaimToken = "turnclaim"
		a.Fence = 4
	} else {
		a.OperationID = "op"
		a.ClaimToken = "claim"
		a.Fence = 1
		a.Phase = role
	}
	return a
}
func serviceWith(fs *fakeFS, domain domainFunc) *Service {
	return &Service{Domain: domain, Filesystem: func(Actor) (ManagedFS, error) { return fs, nil }}
}

func TestRolesAndDispatchDenyInjectedTools(t *testing.T) {
	calls := 0
	service := serviceWith(&fakeFS{}, func(_ context.Context, _ Actor, _ string, _, output any) error {
		calls++
		return resultInto(map[string]string{"status": "applied"}, output)
	})
	for _, role := range []string{"inbox", "outbox", "retrieval", "forged"} {
		for _, name := range []string{"write", "execute", "wiki_delete_raw", "wiki_create_category_with_raw", "wiki_create_artifact", "wiki_delete_artifact"} {
			before := calls
			_, err := service.Execute(context.Background(), actor(role), name, map[string]any{})
			if !Allowed(role, name) && (err == nil || calls != before) {
				t.Fatalf("injected %s for %s executed", name, role)
			}
		}
	}
	if (Actor{}).Role() != "" {
		t.Fatal("empty actor trusted")
	}
	if _, err := service.Execute(context.Background(), actor("inbox"), "wiki_list_categories", map[string]any{}); err != nil {
		t.Fatal(err)
	}
}

func TestRAWReadRechecksLifecycleAfterStorage(t *testing.T) {
	reads := 0
	withdrawn := false
	content := "private source"
	sum := sha256.Sum256([]byte(content))
	service := serviceWith(&fakeFS{read: func(id string) (fakesystem.Document, error) {
		reads++
		withdrawn = true
		return fakesystem.Document{Handle: id, Revision: 1, Content: content, Checksum: hex.EncodeToString(sum[:])}, nil
	}}, func(_ context.Context, _ Actor, action string, args, output any) error {
		if withdrawn {
			return &DomainError{Code: "source_unavailable", Message: "withdrawn"}
		}
		return resultInto(Source{ID: "file", Handle: "doc", Revision: 1, Checksum: hex.EncodeToString(sum[:]), SourceRevision: 1}, output)
	})
	if _, err := service.ReadSource(context.Background(), actor("retrieval"), map[string]any{"file_id": "file"}); ErrorCode(err) != "source_unavailable" || reads != 1 {
		t.Fatal(err, reads)
	}
	if _, err := service.ReadSource(context.Background(), actor("retrieval"), map[string]any{"file_id": "file"}); err == nil || reads != 1 {
		t.Fatal("withdrawn source was reread")
	}
}

func TestSourceReadRejectsSameHandleChecksumAndRevisionDrift(t *testing.T) {
	content := "bound source"
	sum := sha256.Sum256([]byte(content))
	changedSum := sha256.Sum256([]byte("changed source"))
	checksum := hex.EncodeToString(sum[:])
	for name, document := range map[string]fakesystem.Document{
		"revision": {Handle: "doc", Revision: 2, Content: content, Checksum: checksum},
		"checksum": {Handle: "doc", Revision: 1, Content: "changed source", Checksum: hex.EncodeToString(changedSum[:])},
	} {
		t.Run(name, func(t *testing.T) {
			service := serviceWith(&fakeFS{read: func(string) (fakesystem.Document, error) { return document, nil }}, func(_ context.Context, _ Actor, _ string, _, output any) error {
				return resultInto(Source{ID: "file", Handle: "doc", Revision: 1, Checksum: checksum, SourceRevision: 1}, output)
			})
			if _, err := service.ReadSource(context.Background(), actor("inbox"), map[string]any{"file_id": "file"}); ErrorCode(err) != "source_changed" {
				t.Fatal(err)
			}
		})
	}
}

func TestSourceReadBoundUsesCheckpointChecksumAndRevision(t *testing.T) {
	content := "bound source"
	sum := sha256.Sum256([]byte(content))
	checksum := hex.EncodeToString(sum[:])
	document := fakesystem.Document{Handle: "doc", Revision: 1, Content: content, Checksum: checksum}
	service := serviceWith(&fakeFS{read: func(string) (fakesystem.Document, error) { return document, nil }}, func(_ context.Context, _ Actor, _ string, _, output any) error {
		return resultInto(Source{ID: "file", Handle: "doc", Revision: 1, Checksum: checksum, SourceRevision: 3}, output)
	})
	if _, err := service.ReadSourceBound(context.Background(), actor("inbox"), "file", checksum, 3); err != nil {
		t.Fatal(err)
	}
	for name, binding := range map[string]struct {
		checksum string
		revision int64
	}{
		"checksum": {checksum: strings.Repeat("a", 64), revision: 3},
		"revision": {checksum: checksum, revision: 2},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := service.ReadSourceBound(context.Background(), actor("inbox"), "file", binding.checksum, binding.revision); ErrorCode(err) != "source_changed" {
				t.Fatal(err)
			}
		})
	}
	unavailable := serviceWith(&fakeFS{read: func(string) (fakesystem.Document, error) {
		t.Fatal("storage read for an unresolvable source")
		return fakesystem.Document{}, nil
	}}, func(_ context.Context, _ Actor, _ string, _, _ any) error {
		return &DomainError{Code: "source_unavailable"}
	})
	if _, err := unavailable.ReadSourceBound(context.Background(), actor("inbox"), "file", checksum, 3); ErrorCode(err) != "source_unavailable" {
		t.Fatal(err)
	}
}

func TestSourceReadFailsClosedOnIncompleteBinding(t *testing.T) {
	sum := sha256.Sum256([]byte("source"))
	checksum := hex.EncodeToString(sum[:])
	for name, tc := range map[string]struct {
		source Source
		code   string
	}{
		"missing handle":            {source: Source{ID: "file", Revision: 1, Checksum: checksum, SourceRevision: 1}, code: "not_ready"},
		"missing checksum":          {source: Source{ID: "file", Handle: "doc", Revision: 1, SourceRevision: 1}, code: "source_unavailable"},
		"missing document revision": {source: Source{ID: "file", Handle: "doc", Checksum: checksum, SourceRevision: 1}, code: "source_unavailable"},
		"missing source revision":   {source: Source{ID: "file", Handle: "doc", Revision: 1, Checksum: checksum}, code: "source_unavailable"},
	} {
		t.Run(name, func(t *testing.T) {
			service := serviceWith(&fakeFS{read: func(string) (fakesystem.Document, error) {
				t.Fatal("storage read for an incomplete binding")
				return fakesystem.Document{}, nil
			}}, func(_ context.Context, _ Actor, _ string, _, output any) error {
				return resultInto(tc.source, output)
			})
			if _, err := service.ReadSource(context.Background(), actor("inbox"), map[string]any{"file_id": "file"}); ErrorCode(err) != tc.code {
				t.Fatal(err)
			}
		})
	}
}

func TestSourceReadPropagatesStorageFailuresAndDetectsPostReadDrift(t *testing.T) {
	content := "bound source"
	sum := sha256.Sum256([]byte(content))
	checksum := hex.EncodeToString(sum[:])
	resolved := Source{ID: "file", Handle: "doc", Revision: 1, Checksum: checksum, SourceRevision: 1}
	t.Run("filesystem factory", func(t *testing.T) {
		service := &Service{Domain: domainFunc(func(_ context.Context, _ Actor, _ string, _, output any) error {
			return resultInto(resolved, output)
		}), Filesystem: func(Actor) (ManagedFS, error) {
			return nil, &DomainError{Code: "storage_unavailable"}
		}}
		if _, err := service.ReadSource(context.Background(), actor("inbox"), map[string]any{"file_id": "file"}); ErrorCode(err) != "storage_unavailable" {
			t.Fatal(err)
		}
	})
	t.Run("storage read", func(t *testing.T) {
		service := serviceWith(&fakeFS{read: func(string) (fakesystem.Document, error) {
			return fakesystem.Document{}, &DomainError{Code: "storage_unavailable"}
		}}, func(_ context.Context, _ Actor, _ string, _, output any) error {
			return resultInto(resolved, output)
		})
		if _, err := service.ReadSource(context.Background(), actor("inbox"), map[string]any{"file_id": "file"}); ErrorCode(err) != "storage_unavailable" {
			t.Fatal(err)
		}
	})
	t.Run("second resolution", func(t *testing.T) {
		calls := 0
		document := fakesystem.Document{Handle: "doc", Revision: 1, Content: content, Checksum: checksum}
		service := serviceWith(&fakeFS{read: func(string) (fakesystem.Document, error) { return document, nil }}, func(_ context.Context, _ Actor, _ string, _, output any) error {
			calls++
			if calls > 1 {
				return &DomainError{Code: "source_unavailable"}
			}
			return resultInto(resolved, output)
		})
		if _, err := service.ReadSource(context.Background(), actor("inbox"), map[string]any{"file_id": "file"}); ErrorCode(err) != "source_unavailable" || calls != 2 {
			t.Fatal(err, calls)
		}
	})
	t.Run("post-read drift", func(t *testing.T) {
		calls := 0
		document := fakesystem.Document{Handle: "doc", Revision: 1, Content: content, Checksum: checksum}
		service := serviceWith(&fakeFS{read: func(string) (fakesystem.Document, error) { return document, nil }}, func(_ context.Context, _ Actor, _ string, _, output any) error {
			calls++
			current := resolved
			if calls > 1 {
				current.SourceRevision = 2
			}
			return resultInto(current, output)
		})
		if _, err := service.ReadSource(context.Background(), actor("inbox"), map[string]any{"file_id": "file"}); ErrorCode(err) != "source_changed" || calls != 2 {
			t.Fatal(err, calls)
		}
	})
}

func TestArtifactCASReceiptReplayAndAsyncReferences(t *testing.T) {
	for _, operation := range []string{"create", "update", "delete"} {
		t.Run(operation, func(t *testing.T) {
			fs := &fakeFS{}
			registered := false
			projected := 0
			role := "retrieval"
			if operation == "delete" {
				role = "outbox"
			}
			service := serviceWith(fs, func(_ context.Context, a Actor, action string, args, output any) error {
				switch action {
				case "resolve_artifact":
					return resultInto(Artifact{ID: "artifact", Handle: "doc_a", Path: "artifacts/a.md", Revision: 1, Status: "live"}, output)
				case "register_artifact_mutation":
					registered = true
					arguments := args.(map[string]any)
					if checksum, present := arguments["expected_checksum"]; operation == "delete" {
						if present {
							t.Fatalf("delete must retain live-content checksum, got %v", checksum)
						}
					} else if sum := sha256.Sum256([]byte("new")); checksum != hex.EncodeToString(sum[:]) {
						t.Fatalf("content checksum not bound: %v", checksum)
					}
					if arguments["expected_fence"] != int64(7) || len(arguments["payload_hash"].(string)) != 64 {
						t.Error(arguments)
					}
					handle := "doc_a"
					if operation == "create" {
						handle = ""
					}
					return resultInto(artifactIntent{MutationID: "mutation", ArtifactID: "artifact", LeaseRequestID: "lease", ExpectedFence: 7, Handle: handle, Path: "artifacts/a.md", Holder: "trusted-holder"}, output)
				case "project_artifact":
					projected++
					return resultInto(Artifact{ID: "artifact", Revision: 2}, output)
				case "request_artifact_reference":
					return resultInto(map[string]string{"mutation_id": "ref", "status": "queued"}, output)
				default:
					return fmt.Errorf("unexpected %s", action)
				}
			})
			args := map[string]any{"mutation_id": "mutation", "artifact_id": "artifact", "path": "artifacts/a.md", "expected_revision": float64(1), "content": "new"}
			result, err := service.Execute(context.Background(), actor(role), "wiki_"+operation+"_artifact", args)
			if err != nil || result == nil || !registered || len(fs.mutations) != 1 || projected != 1 {
				t.Fatalf("%v %v", result, err)
			}
			if fs.grantRequests[0].Holder != "trusted-holder" || fs.grantRequests[0].ExpectedFence != 7 {
				t.Fatal("unbound lease")
			}
			fs.receipt = &fakesystem.Receipt{ID: "mutation", Status: "applied", Handle: "doc_a", Revision: 2}
			if _, err = service.Execute(context.Background(), actor(role), "wiki_"+operation+"_artifact", args); err != nil || len(fs.mutations) != 1 || projected != 2 {
				t.Fatal("blind rewrite", err)
			}
			result, err = service.Execute(context.Background(), actor("retrieval"), "wiki_request_artifact_reference", map[string]any{"mutation_id": "ref"})
			if err != nil || result.(map[string]any)["status"] != "queued" {
				t.Fatal(result, err)
			}
		})
	}
}

func TestClassifierCompleteInputClosedChoicesAndQueryBatches(t *testing.T) {
	calls := 0
	provider := decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
		calls++
		response := decisions.Response{Model: decisions.Model, InvocationID: fmt.Sprint(calls), Answers: map[string]decisions.Answer{}}
		for name, question := range request.Questions {
			if question.Type == "choice" {
				if !strings.Contains(fmt.Sprint(request.State), "last line") {
					t.Error("source truncated")
				}
				response.Answers[name] = decisions.Answer{Type: "choice", Choice: "cat", Probabilities: map[string]float64{"cat": 0.8, "new_category": 0.2}}
			} else {
				p := 0.8
				response.Answers[name] = decisions.Answer{Type: "noul", Noul: &p}
			}
		}
		return response, nil
	})
	classifier := &Classifier{Provider: provider, MaxInputBytes: 1 << 20}
	catalog := Categories{Revision: 3, Categories: []Category{{ID: "cat", Name: "Cat", Description: "About cats"}}}
	sources := []ClassificationDocument{{FileID: "source", Content: strings.Repeat("line\n", 2000) + "last line"}}
	classified, err := classifier.Classify(context.Background(), actor("inbox"), catalog, sources, false)
	if err != nil || len(classified) != 1 || classified[0].CategoryID != "cat" || classified[0].CatalogRevision != 3 {
		t.Fatal(classified, err)
	}
	classifier.MaxInputBytes = 3
	if _, err = classifier.Classify(context.Background(), actor("inbox"), catalog, sources, false); ErrorCode(err) != "input_too_large" || calls != 1 {
		t.Fatal("silently truncated", err)
	}
	empty, err := classifier.Classify(context.Background(), actor("inbox"), Categories{}, sources, false)
	if err != nil || !empty[0].NewCategory || calls != 1 {
		t.Fatal(empty, err)
	}
	classifier.MaxInputBytes = 1 << 20
	index := Index{Revision: 3, IsComplete: true}
	for n := 0; n < 405; n++ {
		index.Entries = append(index.Entries, Entry{ID: fmt.Sprintf("entry_%04d", n), Type: "raw", Path: "raw/source.md"})
	}
	result, err := classifier.Query(context.Background(), actor("retrieval"), index, catalog.Categories[0], "question", 0.5)
	if err != nil || !result.IsComplete || result.EvaluatedCount != 405 || len(result.Entries) != 405 || calls != 4 || result.Entries[0].ID != "entry_0000" {
		t.Fatalf("%+v %v calls%d", result, err, calls)
	}
	provider = decisionsFunc(func(context.Context, decisions.Request) (decisions.Response, error) {
		return decisions.Response{}, errors.New("provider failed")
	})
	classifier.Provider = provider
	result, err = classifier.Query(context.Background(), actor("retrieval"), index, catalog.Categories[0], "question", 0.5)
	if err != nil || result.IsComplete || result.EvaluatedCount != 0 || len(result.Errors) != 3 {
		t.Fatal(result, err)
	}
}

func TestQueryFiltersConcurrentWithdrawalAndGETUsesNoAI(t *testing.T) {
	gets := 0
	calls := 0
	provider := decisionsFunc(func(_ context.Context, r decisions.Request) (decisions.Response, error) {
		calls++
		p := 1.0
		return decisions.Response{Model: decisions.Model, Answers: map[string]decisions.Answer{"entry": {Type: "noul", Noul: &p}}}, nil
	})
	service := serviceWith(&fakeFS{}, func(_ context.Context, _ Actor, action string, args, output any) error {
		switch action {
		case "list_categories":
			return resultInto(Categories{Categories: []Category{{ID: "cat"}}}, output)
		case "get_category_index":
			gets++
			entries := []Entry{{ID: "entry", Type: "raw"}}
			if gets > 2 {
				entries = nil
			}
			return resultInto(Index{Entries: entries, TotalCount: len(entries), ReturnedCount: len(entries), Revision: int64(gets), IsComplete: true}, output)
		}
		return errors.New("unexpected")
	})
	service.Classifier = &Classifier{Provider: provider}
	service.QueryThreshold = 0.5
	if _, err := service.Execute(context.Background(), actor("retrieval"), "wiki_get_category_index", map[string]any{"category_id": "cat", "all": true}); err != nil || calls != 0 {
		t.Fatal(err)
	}
	value, err := service.Execute(context.Background(), actor("retrieval"), "wiki_query_category_index", map[string]any{"category_id": "cat", "query": "question"})
	if err != nil {
		t.Fatal(err)
	}
	result := value.(QueryResult)
	if len(result.Entries) != 0 || result.IsComplete || calls != 1 {
		t.Fatal(result)
	}
}

func TestDomainWireAndFailureModes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/internal/wiki/dispatch" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("wrong endpoint/auth")
		}
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request["project_id"] != "prj_a" || request["api_key_id"] != "key_a" || request["user_id"] != nil || request["actor"].(map[string]any)["phase"] != "inbox" {
			t.Error("actor not bound")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"status": "queued"}})
	}))
	defer server.Close()
	client := NewDomainClient(server.URL, "fixture")
	var output map[string]string
	if err := client.Call(context.Background(), actor("inbox"), "list_categories", map[string]any{}, &output); err != nil || output["status"] != "queued" {
		t.Fatal(output, err)
	}
	if err := client.Call(context.Background(), Actor{}, "list_categories", nil, nil); ErrorCode(err) != "forbidden" {
		t.Fatal(err)
	}
	for _, body := range []string{"broken", `{"error":{"code":"lease_lost","message":"expired"}}`, `{}`} {
		t.Run(body, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) }))
			defer srv.Close()
			if err := NewDomainClient(srv.URL, "fixture").Call(context.Background(), actor("inbox"), "list_categories", nil, &output); err == nil {
				t.Fatal("invalid response accepted")
			}
		})
	}
}

func TestFilesystemLegacyReadAndWriteGates(t *testing.T) {
	legacy := fakesystem.NewMemory("wsp_a")
	_ = legacy.Write(context.Background(), "/MEMORY.md", []byte("ordinary"))
	for _, p := range []string{"/wiki/raw/a.md", "/wiki/outbox/a.md"} {
		_ = legacy.Write(context.Background(), p, []byte("forbidden"))
	}
	sum := sha256.Sum256([]byte("active"))
	fs := &fakeFS{read: func(id string) (fakesystem.Document, error) {
		return fakesystem.Document{Handle: id, Revision: 1, Content: "active", Checksum: hex.EncodeToString(sum[:])}, nil
	}}
	service := serviceWith(fs, func(_ context.Context, _ Actor, _ string, args, output any) error {
		if p, _ := args.(map[string]any)["path"].(string); strings.HasPrefix(p, "outbox/") {
			return &DomainError{Code: "source_unavailable"}
		}
		return resultInto(Source{ID: "file", Handle: "doc", Revision: 1, Checksum: hex.EncodeToString(sum[:]), SourceRevision: 1}, output)
	})
	protected := &Filesystem{Legacy: legacy, Service: service, Actor: actor("retrieval")}
	if data, err := protected.Read(context.Background(), "/MEMORY.md"); err != nil || string(data) != "ordinary" {
		t.Fatal(err)
	}
	if data, err := protected.Read(context.Background(), "/wiki/raw/a.md"); err != nil || string(data) != "active" {
		t.Fatal(err)
	}
	if _, err := protected.Read(context.Background(), "/wiki/outbox/a.md"); err == nil {
		t.Fatal("outbox leaked")
	}
	if err := protected.Write(context.Background(), "/wiki/raw/a.md", []byte("overwrite")); err != fakesystem.ErrReadOnly {
		t.Fatal(err)
	}
	if _, err := protected.List(context.Background(), "/wiki"); ErrorCode(err) != "use_catalog" {
		t.Fatal(err)
	}
	for _, p := range []string{"../wiki/raw/a", "/wiki/../MEMORY.md", "/wiki\\raw"} {
		if _, err := protected.Read(context.Background(), p); err != fakesystem.ErrInvalidPath {
			t.Fatal(p, err)
		}
	}
}

func TestReadArtifactsInventoryAndProjectionPending(t *testing.T) {
	fs := &fakeFS{inventory: fakesystem.Inventory{Entries: []fakesystem.Document{{Handle: "doc"}}, Revision: 4, TotalCount: 1, ExaminedCount: 1300, IsComplete: true}}
	service := serviceWith(fs, func(_ context.Context, _ Actor, action string, args, output any) error {
		switch action {
		case "list_categories":
			return resultInto(Categories{}, output)
		case "resolve_artifact":
			return resultInto(Artifact{ID: "artifact", Handle: "doc", Revision: 1, Path: "artifacts/a.md"}, output)
		}
		return errors.New("unexpected")
	})
	if _, err := service.Execute(context.Background(), actor("outbox"), "wiki_read_artifact", map[string]any{"artifact_id": "artifact"}); err != nil {
		t.Fatal(err)
	}
	result, err := service.Execute(context.Background(), actor("outbox"), "wiki_search_artifacts", map[string]any{"query": "source"})
	if err != nil || result.(ArtifactSearchResult).ExaminedCount != int64(1300) {
		t.Fatal(result, err)
	}
	fs.read = func(string) (fakesystem.Document, error) { return fakesystem.Document{Revision: 2}, nil }
	if _, err = service.ReadArtifact(context.Background(), actor("retrieval"), map[string]any{"artifact_id": "artifact"}); ErrorCode(err) != "recovery_pending" {
		t.Fatal(err)
	}
	service.Domain = domainFunc(func(_ context.Context, _ Actor, action string, _, output any) error {
		if action == "resolve_artifact" {
			return &DomainError{Code: "recovery_pending"}
		}
		return resultInto(Categories{}, output)
	})
	if _, err = service.SearchArtifacts(context.Background(), actor("outbox"), map[string]any{}); ErrorCode(err) != "recovery_pending" {
		t.Fatal("orphan projection silently omitted", err)
	}
}

func TestArtifactExpiredGrantRecoveryPreservesCASAndPayload(t *testing.T) {
	for _, revision := range []int64{1, 2} {
		t.Run(fmt.Sprint(revision), func(t *testing.T) {
			fs := &fakeFS{acquireFailures: 1, read: func(handle string) (fakesystem.Document, error) {
				return fakesystem.Document{Handle: handle, Revision: revision}, nil
			}}
			registrations := 0
			service := serviceWith(fs, func(_ context.Context, _ Actor, action string, args, output any) error {
				switch action {
				case "resolve_artifact":
					return resultInto(Artifact{ID: "artifact", Handle: "doc", Revision: 1}, output)
				case "register_artifact_mutation":
					registrations++
					if registrations == 2 && args.(map[string]any)["renew_lease"] != true {
						t.Error("missing renewal proof")
					}
					return resultInto(artifactIntent{ArtifactID: "artifact", LeaseRequestID: fmt.Sprint(registrations), ExpectedFence: 7, Handle: "doc", Holder: "holder"}, output)
				case "project_artifact":
					return resultInto(Artifact{ID: "artifact", Revision: 2}, output)
				}
				return errors.New("unexpected")
			})
			_, err := service.MutateArtifact(context.Background(), actor("retrieval"), "update", map[string]any{"mutation_id": "mutation", "artifact_id": "artifact", "expected_revision": float64(1), "content": "new"})
			if revision == 2 {
				if ErrorCode(err) != "revision_conflict" || len(fs.mutations) != 0 || registrations != 1 {
					t.Fatal("stale content replayed", err)
				}
			} else if err != nil || len(fs.mutations) != 1 || registrations != 2 || fs.grantRequests[0].RequestID == fs.grantRequests[1].RequestID {
				t.Fatal(err, fs.grantRequests)
			}
		})
	}
}

func TestArtifactValidationAndStorageFailures(t *testing.T) {
	service := serviceWith(&fakeFS{}, func(_ context.Context, _ Actor, action string, args, output any) error {
		return &DomainError{Code: "not_found"}
	})
	for _, test := range []struct {
		op   string
		args map[string]any
	}{{"create", map[string]any{}}, {"create", map[string]any{"mutation_id": "m", "path": "raw/a"}}, {"update", map[string]any{"mutation_id": "m"}}, {"update", map[string]any{"mutation_id": "m", "artifact_id": "a", "expected_revision": 1.5}}} {
		if _, err := service.MutateArtifact(context.Background(), actor("retrieval"), test.op, test.args); ErrorCode(err) != "invalid_request" {
			t.Fatal(err)
		}
	}
	for _, value := range []any{int(1), int64(1), json.Number("1"), float64(1)} {
		if n, ok := integer(value); !ok || n != 1 {
			t.Fatal(value)
		}
	}
	if _, ok := integer("1"); ok {
		t.Fatal("string revision")
	}
	if !strings.HasPrefix(NewMutationID(), "wmut_") {
		t.Fatal("mutation identity")
	}
}

func TestFilesystemMetadataAndLegacyWritePaths(t *testing.T) {
	legacy := fakesystem.NewMemory("workspace")
	_ = legacy.Write(context.Background(), "/MEMORY.md", []byte("memory"))
	service := serviceWith(&fakeFS{}, func(_ context.Context, _ Actor, action string, args, output any) error {
		if action == "resolve_artifact" {
			return resultInto(Artifact{ID: "a", Handle: "doc", Revision: 1}, output)
		}
		sum := sha256.Sum256([]byte("doc"))

		return resultInto(Source{ID: "f", Handle: "doc", Revision: 1, Checksum: hex.EncodeToString(sum[:]), SourceRevision: 1}, output)
	})
	protected := &Filesystem{Legacy: legacy, Service: service, Actor: actor("retrieval")}
	if err := protected.EnsureWorkspace(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := protected.Write(context.Background(), "/new.txt", []byte("ordinary")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/new.txt", "/wiki/raw/a.md", "/wiki/artifacts/a.md"} {
		if _, err := protected.Stat(context.Background(), p); err != nil {
			t.Fatal(p, err)
		}
	}
	if entries, err := protected.List(context.Background(), "/"); err != nil {
		t.Fatal(err)
	} else {
		for _, entry := range entries {
			if entry.Name == "wiki" {
				t.Fatal("wiki leaked through root listing")
			}
		}
	}
	for _, method := range []string{"write", "stat", "list"} {
		switch method {
		case "write":
			if err := protected.Write(context.Background(), "../bad", nil); err == nil {
				t.Fatal(method)
			}
		case "stat":
			if _, err := protected.Stat(context.Background(), "../bad"); err == nil {
				t.Fatal(method)
			}
		case "list":
			if _, err := protected.List(context.Background(), "../bad"); err == nil {
				t.Fatal(method)
			}
		}
	}
	if _, err := protected.List(context.Background(), "/missing"); err == nil {
		t.Fatal("missing directory")
	}
}

func TestDomainLaravelErrorEnvelopesAreTyped(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, code string
	}{
		{404, `{"error":{"type":"source_unavailable","message":"hidden"}}`, "source_unavailable"},
		{422, `{"message":"The given data was invalid.","errors":{"action":["Required"]}}`, "invalid_request"},
		{403, `{"error":{"message":"Denied"}}`, "forbidden"},
		{401, `{}`, "unauthenticated"}, {404, `{}`, "not_found"}, {409, `{}`, "conflict"}, {429, `{}`, "transient_failure"}, {503, `{}`, "transient_failure"}, {418, `{}`, "request_failed"},
	} {
		t.Run(tc.code+fmt.Sprint(tc.status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Accept") != "application/json" {
					t.Error("Laravel response format not requested")
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			err := NewDomainClient(server.URL, "fixture").Call(context.Background(), actor("inbox"), "list_categories", map[string]any{}, nil)
			if ErrorCode(err) != tc.code || !strings.Contains(err.Error(), tc.code) {
				t.Fatal(err)
			}
		})
	}
	if ErrorCode(&fakesystem.ManagedError{Code: "lease_lost"}) != "lease_lost" || ErrorCode(errors.New("other")) != "internal_error" {
		t.Fatal("error normalization")
	}
}
func TestClassifierRejectsNonFinitePolicyAndOversizedQuery(t *testing.T) {
	calls := 0
	classifier := &Classifier{Provider: decisionsFunc(func(context.Context, decisions.Request) (decisions.Response, error) {
		calls++
		return decisions.Response{}, errors.New("unexpected")
	})}
	for _, threshold := range []float64{math.NaN(), math.Inf(1), -1, 2} {
		if _, err := classifier.Query(context.Background(), actor("retrieval"), Index{}, Category{}, "question", threshold); ErrorCode(err) != "invalid_request" {
			t.Fatal(err)
		}
	}
	classifier.MaxInputBytes = 1
	result, err := classifier.Query(context.Background(), actor("retrieval"), Index{Entries: []Entry{{ID: "entry"}}}, Category{}, "question", 0.5)
	if err != nil || result.IsComplete || result.EvaluatedCount != 0 || calls != 0 || len(result.Errors) != 1 || result.Errors[0] != "input_too_large" {
		t.Fatal(result, err, calls)
	}
	if entries, err := classifier.Classify(context.Background(), actor("inbox"), Categories{}, nil, false); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestRetrievalAuthorityRequiresClaimAndForwardsUsageFence(t *testing.T) {
	a := actor("retrieval")
	scope := a.Scope("category_query")
	if scope.ClaimToken != a.ClaimToken || scope.ClaimFence != a.Fence || scope.OriginType != "turn" {
		t.Fatal(scope)
	}
	a.ClaimToken = ""
	if a.Role() != "" {
		t.Fatal("unclaimed retrieval accepted")
	}
	a = actor("retrieval")
	a.Fence = 0
	if a.Role() != "" {
		t.Fatal("unfenced retrieval accepted")
	}
	if operation := actor("inbox").Scope("classification"); operation.ClaimToken != "claim" || operation.ClaimFence != 1 || operation.OriginType != "wiki_operation" {
		t.Fatal("operation claim omitted or confused with turn journal", operation)
	}
}

func TestReadSourceAcceptsAbsoluteWorkspaceRAWPath(t *testing.T) {
	const absolute = "/wiki/raw/source.md"
	content := "synthetic source"
	sum := sha256.Sum256([]byte(content))
	checksum := hex.EncodeToString(sum[:])
	source := Source{ID: "source", Handle: "doc", Checksum: checksum, Revision: 5, SourceRevision: 7}
	resolves := 0
	service := serviceWith(&fakeFS{read: func(id string) (fakesystem.Document, error) {
		return fakesystem.Document{Handle: id, Revision: 5, Content: content, Checksum: checksum}, nil
	}}, func(_ context.Context, a Actor, action string, args, output any) error {
		if a.WorkspaceID != "wsp_a" || action != "resolve_source" {
			t.Fatalf("unexpected lookup: %s %s", a.WorkspaceID, action)
		}
		fields := args.(map[string]any)
		if resolves == 0 && fields["path"] != "raw/source.md" || resolves == 1 && fields["file_id"] != "source" {
			t.Fatalf("lookup %d = %v", resolves, fields)
		}
		resolves++
		return resultInto(source, output)
	})
	args := map[string]any{"path": absolute}
	doc, err := service.ReadSource(context.Background(), actor("retrieval"), args)
	if err != nil || doc.Content != content || resolves != 2 || args["path"] != absolute {
		t.Fatalf("read got %+v, %v; resolves=%d args=%v", doc, err, resolves, args)
	}
	for _, invalid := range []string{"/wiki/raw/../source.md", "/wiki/raw//source.md"} {
		if _, err := service.ReadSource(context.Background(), actor("retrieval"), map[string]any{"path": invalid}); ErrorCode(err) != "invalid_args" {
			t.Fatalf("invalid path accepted: %s: %v", invalid, err)
		}
	}
}
