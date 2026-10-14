package fakesystem

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func checksum(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
func managedFixture(t *testing.T, handler http.HandlerFunc) *ManagedClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("missing scoped auth")
		}
		if !strings.HasPrefix(r.URL.Path, "/v1/managed/envai/wsp_fixture/") {
			t.Errorf("wrong scope %s", r.URL.Path)
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	client, err := NewManagedClient("wsp_fixture", server.URL, "fixture-token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	return client
}
func encodeManaged(w http.ResponseWriter, value any) { _ = json.NewEncoder(w).Encode(value) }
func managedFailure(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	encodeManaged(w, map[string]any{"error": map[string]string{"code": code, "message": "fixture"}})
}

func TestManagedExactChunkedRead(t *testing.T) {
	content := strings.Repeat("é source line\n", 1600) + "last line without newline"
	split := len("é source line\n") * 1000
	client := managedFixture(t, func(w http.ResponseWriter, r *http.Request) {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		end := len(content)
		var next *int64
		if offset == 0 {
			end = split
			n := int64(split)
			next = &n
		}
		encodeManaged(w, Document{Handle: "doc_a", Path: "raw/a.md", Kind: "raw", Revision: 7, Checksum: checksum(content), Content: content[offset:end], Offset: int64(offset), NextOffset: next, IsComplete: next == nil, TotalBytes: int64(len(content))})
	})
	document, err := client.ReadAll(context.Background(), "doc_a")
	if err != nil {
		t.Fatal(err)
	}
	if document.Content != content || !document.IsComplete || document.NextOffset != nil || document.Revision != 7 {
		t.Fatal("read was lossy or incomplete")
	}
}

func TestManagedReadRejectsMixedRevisionAndBadCompleteness(t *testing.T) {
	cases := []struct {
		name string
		page Document
	}{{"wrong identity", Document{Handle: "doc_b", Revision: 1}}, {"bad checksum", Document{Handle: "doc_a", Revision: 1, Content: "abc", TotalBytes: 3, IsComplete: true, Checksum: "wrong"}}, {"missing continuation", Document{Handle: "doc_a", Revision: 1, Content: "a", TotalBytes: 3, Checksum: checksum("abc")}}, {"bad total", Document{Handle: "doc_a", Revision: 1, Content: "abc", TotalBytes: 2, IsComplete: true}}}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			client := managedFixture(t, func(w http.ResponseWriter, r *http.Request) { encodeManaged(w, test.page) })
			if _, err := client.ReadAll(context.Background(), "doc_a"); err == nil {
				t.Fatal("invalid document accepted")
			}
		})
	}
	calls := 0
	client := managedFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		n := int64(1)
		encodeManaged(w, Document{Handle: "doc_a", Revision: int64(calls), Content: "a", Offset: int64(calls - 1), TotalBytes: 2, NextOffset: &n, Checksum: checksum("aa")})
	})
	if _, err := client.ReadAll(context.Background(), "doc_a"); ManagedCode(err) != "revision_conflict" {
		t.Fatal(err)
	}
}

func TestManagedInventoryExhaustsBeyondLegacyCaps(t *testing.T) {
	client := managedFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("kind") != "artifact" || r.URL.Query().Get("query") != "source" {
			t.Error("search scope changed")
		}
		start, end := 0, 1000
		cursor := "page2"
		next := &cursor
		if r.URL.Query().Get("cursor") == "page2" {
			start, end = 1000, 1205
			next = nil
		}
		entries := []Document{}
		for n := start; n < end; n++ {
			entries = append(entries, Document{Handle: fmt.Sprintf("doc_%d", n), Kind: "artifact", Revision: 1})
		}
		encodeManaged(w, Inventory{Entries: entries, Revision: 10, ExaminedCount: 1600, TotalCount: 1205, IsComplete: next == nil, NextCursor: next})
	})
	inventory, err := client.AllArtifacts(context.Background(), "source")
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Entries) != 1205 || inventory.ExaminedCount != 1600 || !inventory.IsComplete {
		t.Fatal("silently truncated")
	}
}

func TestManagedInventoryInvalidCursorAndRevision(t *testing.T) {
	for _, mode := range []string{"repeat", "change", "count"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			client := managedFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				cursor := "same"
				page := Inventory{Entries: []Document{{Handle: "a"}}, Revision: 1, TotalCount: 3, NextCursor: &cursor}
				if calls > 1 && mode == "change" {
					page.Revision = 2
				}
				if mode == "count" {
					page.IsComplete = true
					page.NextCursor = nil
				}
				encodeManaged(w, page)
			})
			if _, err := client.AllArtifacts(context.Background(), ""); err == nil {
				t.Fatal("incomplete inventory accepted")
			}
		})
	}
}

func TestManagedLeaseMutationAndAmbiguousReceipt(t *testing.T) {
	requests := []string{}
	grant := LeaseGrant{RequestID: "lease_a", Resource: "handle:doc_a", Holder: "worker", OperationID: "op", Fence: 8, ExpiresAt: time.Now().Add(time.Minute)}
	receipt := Receipt{ID: "mutation_a", Status: "applied", Handle: "doc_a", Kind: "artifact", Path: "artifacts/a.md", Revision: 9, Checksum: checksum("new")}
	mutations := 0
	client := managedFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/leases/resource"):
			encodeManaged(w, map[string]any{"resource": "handle:doc_a", "fence": 7})
		case strings.HasSuffix(r.URL.Path, "/leases/acquire"):
			var input LeaseRequest
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Fatal(err)
			}
			if input.ExpectedFence != 7 || input.RequestID != "lease_a" {
				t.Error("missing stale-first-acquire guard")
			}
			encodeManaged(w, LeaseResult{Status: "granted", Grant: &grant})
		case strings.HasSuffix(r.URL.Path, "/leases/renew"):
			encodeManaged(w, LeaseResult{Status: "granted", Grant: &grant})
		case strings.HasSuffix(r.URL.Path, "/leases/release"):
			encodeManaged(w, map[string]bool{"released": true})
		case strings.HasSuffix(r.URL.Path, "/mutations"):
			mutations++
			managedFailure(w, 503, "transient_failure")
		case strings.HasSuffix(r.URL.Path, "/mutations/mutation_a"):
			encodeManaged(w, receipt)
		default:
			t.Error(r.URL.Path)
		}
	})
	ctx := context.Background()
	fence, err := client.LeaseFence(ctx, "handle:doc_a")
	if err != nil || fence != 7 {
		t.Fatal(err)
	}
	lease, err := client.Acquire(ctx, LeaseRequest{RequestID: "lease_a", ExpectedFence: fence, Resource: grant.Resource, Holder: "worker", OperationID: "op", Priority: "outbox", TTLSeconds: 30})
	if err != nil || lease.Grant.Fence != 8 {
		t.Fatal(err)
	}
	if _, err = client.Renew(ctx, *lease.Grant, 30); err != nil {
		t.Fatal(err)
	}
	result, err := client.Mutate(ctx, Mutation{ID: "mutation_a", Operation: "update", Kind: "artifact", Handle: "doc_a", ExpectedRevision: 8, Content: "new", Grant: *lease.Grant})
	if err != nil || result.Revision != 9 || mutations != 1 {
		t.Fatalf("receipt reconciliation failed %+v %v", result, err)
	}
	if err = client.Release(ctx, *lease.Grant); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 6 {
		t.Fatalf("requests %v", requests)
	}
}

func TestManagedErrorsAndNoLegacyBypass(t *testing.T) {
	for _, test := range []struct {
		status     int
		body, code string
	}{{403, `{"error":{"code":"immutable","message":"RAW immutable"}}`, "immutable"}, {500, "not json", "transient_failure"}, {200, "not json", "transient_failure"}} {
		t.Run(test.code+strconv.Itoa(test.status), func(t *testing.T) {
			client := managedFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = fmt.Fprint(w, test.body)
			})
			_, err := client.Read(context.Background(), "doc", 0)
			if ManagedCode(err) != test.code {
				t.Fatalf("%v", err)
			}
		})
	}
	for _, p := range []string{"", "/raw/a", "raw/../a", "raw/./a", "raw//a", "raw\\a", "raw/\x00a"} {
		if _, err := ManagedPath(p); err == nil {
			t.Errorf("accepted %q", p)
		}
	}
	if p, err := ManagedPath("artifacts/Unicode é.md"); err != nil || p == "" {
		t.Fatal(err)
	}
	for _, workspace := range []string{"", "../a", "a/b", "a%2f"} {
		if _, err := NewManagedClient(workspace, "http://localhost", "token", nil); err == nil {
			t.Fatal("invalid workspace accepted")
		}
	}
	if _, err := NewManagedClient("wsp_a", "", "", nil); err == nil {
		t.Fatal("missing config accepted")
	}
	remote := NewRemote("wsp_a", Config{APIURL: "http://127.0.0.1:1"})
	for _, p := range []string{"/wiki/raw/x.md", "/wiki/inbox/x.md", "/wiki/outbox/x.md", "/wiki/artifacts/x.md"} {
		if _, err := remote.Read(context.Background(), p); err != ErrReadOnly {
			t.Errorf("raw bypass %s %v", p, err)
		}
		if err := remote.Write(context.Background(), p, []byte("x")); err != ErrReadOnly {
			t.Errorf("write bypass %v", err)
		}
	}
}
