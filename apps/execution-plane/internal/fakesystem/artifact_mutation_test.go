package fakesystem

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"
	"time"
)

type mutationFakeProducer struct {
	mu        sync.Mutex
	files     map[string]string
	ids       map[string]string
	counter   int
	writeMode string
	mode      string
	rmCalls   int
}

func newMutationFakeProducer() *mutationFakeProducer {
	return &mutationFakeProducer{files: map[string]string{}, ids: map[string]string{}}
}

func (f *mutationFakeProducer) nextID() string {
	f.counter++
	return fmt.Sprintf("%064x", f.counter)
}

func (f *mutationFakeProducer) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		command := path.Base(req.URL.Path)
		var body map[string]any
		if req.Body != nil {
			_ = json.NewDecoder(req.Body).Decode(&body)
		}
		p, _ := body["path"].(string)
		w.Header().Set("Content-Type", "application/json")
		switch command {
		case commandMkdir:
			_ = json.NewEncoder(w).Encode(envelope{Response: ""})
		case commandWriteFile:
			mode := f.writeMode
			if mode == "" {
				mode = f.mode
			}
			if mode == "non200" {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(envelope{Response: "internal server error"})
				return
			}
			if mode == "logical" {
				_ = json.NewEncoder(w).Encode(envelope{Response: "write_file: cannot create '" + p + "': permission denied"})
				return
			}
			_, exists := f.files[p]
			kind := "created"
			id, ok := f.ids[p]
			if exists && ok {
				kind = "updated"
			} else {
				id = f.nextID()
				f.ids[p] = id
			}
			content, _ := body["content_text"].(string)
			f.files[p] = content
			switch mode {
			case "absent", "old":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": ""})
			case "badkind":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: "moved", Path: p, FileID: id}})
			case "badpath":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: kind, Path: p + "/other", FileID: id}})
			case "prefix":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: kind, Path: "/workspaces/other" + strings.TrimPrefix(p, "/workspaces/wsp_1"), FileID: id}})
			case "badid":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: kind, Path: p, FileID: "short"}})
			case "nonhex":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: kind, Path: p, FileID: strings.Repeat("z", 64)}})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: kind, Path: p, FileID: id}})
			}
		case commandRmFile:
			f.rmCalls++
			mode := f.mode
			if mode == "old" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(envelope{Response: "unknown command: rm_file"})
				return
			}
			if mode == "non200" {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(envelope{Response: "internal server error"})
				return
			}
			if mode == "logicaldir" {
				_ = json.NewEncoder(w).Encode(envelope{Response: "rm_file: cannot remove '" + p + "': Is a directory"})
				return
			}
			id, exists := f.files[p]
			_ = id
			fileID, hasID := f.ids[p]
			if !exists {
				_ = json.NewEncoder(w).Encode(envelope{Response: "rm_file: cannot remove '" + p + "': No such file or directory"})
				return
			}
			if mode == "logical" {
				_ = json.NewEncoder(w).Encode(envelope{Response: "rm_file: cannot remove '" + p + "': permission denied"})
				return
			}
			delete(f.files, p)
			delete(f.ids, p)
			switch mode {
			case "absent":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": ""})
			case "badkind":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: "updated", Path: p, FileID: fileID}})
			case "badpath":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: "deleted", Path: p + "/other", FileID: fileID}})
			case "prefix":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: "deleted", Path: "/workspaces/other" + strings.TrimPrefix(p, "/workspaces/wsp_1"), FileID: fileID}})
			case "badid":
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: "deleted", Path: p, FileID: "short"}})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "mutation": mutationWire{Kind: "deleted", Path: p, FileID: fileID}})
			}
			_ = hasID
		case commandReadFile:
			if content, ok := f.files[p]; ok {
				_ = json.NewEncoder(w).Encode(envelope{Response: content})
			} else {
				_ = json.NewEncoder(w).Encode(envelope{Response: "read_file: " + p + ": No such file or directory"})
			}
		case commandGetFileMetadata:
			if content, ok := f.files[p]; ok {
				_ = json.NewEncoder(w).Encode(envelope{Response: fmt.Sprintf("Size: %d\nType: file\nModified: 2026-01-02 15:04:05", len(content))})
			} else {
				_ = json.NewEncoder(w).Encode(envelope{Response: "get_file_metadata: " + p + ": No such file or directory"})
			}
		default:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(envelope{Response: "unknown command: " + command})
		}
	}
}

func mutationRemote(t *testing.T, producer *mutationFakeProducer) *Remote {
	t.Helper()
	server := httptest.NewServer(producer.handler())
	t.Cleanup(server.Close)
	return NewRemote("wsp_1", Config{APIURL: server.URL, HTTPTimeout: 5 * time.Second})
}

func TestRemoteMutationLifecycle(t *testing.T) {
	ctx := context.Background()
	producer := newMutationFakeProducer()
	remote := mutationRemote(t, producer)
	created, present, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one"))
	if err != nil || !present || created.Kind != "created" || created.Path != "/artifact/a.txt" || !ValidFileIdentity(created.FileID) {
		t.Fatalf("created = %+v present=%v err=%v", created, present, err)
	}
	updated, present, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("two"))
	if err != nil || !present || updated.Kind != "updated" || updated.FileID != created.FileID {
		t.Fatalf("updated = %+v present=%v err=%v", updated, present, err)
	}
	deleted, err := remote.DeleteFile(ctx, "/artifact/a.txt")
	if err != nil || deleted.Kind != "deleted" || deleted.Path != "/artifact/a.txt" || deleted.FileID != created.FileID {
		t.Fatalf("deleted = %+v err=%v", deleted, err)
	}
	recreated, present, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("three"))
	if err != nil || !present || recreated.Kind != "created" || recreated.FileID == created.FileID {
		t.Fatalf("recreated = %+v present=%v err=%v", recreated, present, err)
	}
	if data, err := remote.Read(ctx, "/artifact/a.txt"); err != nil || string(data) != "three" {
		t.Fatalf("readback = %q, %v", data, err)
	}
	if _, err := remote.DeleteFile(ctx, "/artifact/a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := remote.Read(ctx, "/artifact/a.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read after delete err = %v, want not found", err)
	}
}

func TestRemoteMutationOldProducerWriteCompatibleDeleteFailsClosed(t *testing.T) {
	ctx := context.Background()
	producer := newMutationFakeProducer()
	producer.mode = "old"
	remote := mutationRemote(t, producer)
	receipt, present, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one"))
	if err != nil || present || receipt.Kind != "" {
		t.Fatalf("old write = %+v present=%v err=%v", receipt, present, err)
	}
	if err := remote.Write(ctx, "/artifact/a.txt", []byte("two")); err != nil {
		t.Fatal(err)
	}
	if _, err := remote.DeleteFile(ctx, "/artifact/a.txt"); err == nil {
		t.Fatal("old delete succeeded, want fail closed")
	}
	if producer.rmCalls != 1 {
		t.Fatalf("rm calls = %d, want 1 rm_file attempt and no rm fallback", producer.rmCalls)
	}
	if data, err := remote.Read(ctx, "/artifact/a.txt"); err != nil || string(data) != "two" {
		t.Fatalf("file changed by failed delete: %q, %v", data, err)
	}
}

func TestRemoteMutationInvalidReceiptsFailWithoutEventIdentity(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"badkind", "badpath", "prefix", "badid", "nonhex"} {
		t.Run("write/"+mode, func(t *testing.T) {
			producer := newMutationFakeProducer()
			producer.mode = mode
			remote := mutationRemote(t, producer)
			_, _, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one"))
			if !errors.Is(err, ErrInvalidMutationReceipt) {
				t.Fatalf("err = %v, want invalid receipt", err)
			}
		})
	}
	for _, mode := range []string{"absent", "badkind", "badpath", "prefix", "badid"} {
		t.Run("delete/"+mode, func(t *testing.T) {
			producer := newMutationFakeProducer()
			remote := mutationRemote(t, producer)
			if _, _, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one")); err != nil {
				t.Fatal(err)
			}
			producer.mode = mode
			if _, err := remote.DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, ErrInvalidMutationReceipt) {
				t.Fatalf("err = %v, want invalid receipt", err)
			}
		})
	}
}

func TestRemoteMutationLogicalAndTransportFailures(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"logical", "non200"} {
		t.Run("write/"+mode, func(t *testing.T) {
			producer := newMutationFakeProducer()
			producer.mode = mode
			remote := mutationRemote(t, producer)
			if _, _, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one")); err == nil {
				t.Fatal("write succeeded, want error")
			}
		})
		t.Run("delete/"+mode, func(t *testing.T) {
			producer := newMutationFakeProducer()
			remote := mutationRemote(t, producer)
			if _, _, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one")); err != nil {
				t.Fatal(err)
			}
			producer.mode = mode
			if _, err := remote.DeleteFile(ctx, "/artifact/a.txt"); err == nil {
				t.Fatal("delete succeeded, want error")
			}
		})
	}
	producer := newMutationFakeProducer()
	remote := mutationRemote(t, producer)
	if _, _, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one")); err != nil {
		t.Fatal(err)
	}
	producer.mode = "logicaldir"
	if _, err := remote.DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("directory delete err = %v, want not a directory", err)
	}
	if _, err := remote.DeleteFile(ctx, "/artifact/missing.txt"); err == nil {
		t.Fatal("missing delete succeeded")
	}
}

func TestRemoteMutationManagedAndInvalidPaths(t *testing.T) {
	ctx := context.Background()
	producer := newMutationFakeProducer()
	remote := mutationRemote(t, producer)
	if _, _, err := remote.WriteWithReceipt(ctx, "/wiki/artifacts/page.md", []byte("x")); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("managed write err = %v, want read only", err)
	}
	if _, err := remote.DeleteFile(ctx, "/wiki/artifacts/page.md"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("managed delete err = %v, want read only", err)
	}
	if _, _, err := remote.WriteWithReceipt(ctx, "/artifact/../outside.txt", []byte("x")); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("traversal write err = %v, want invalid path", err)
	}
	if _, err := remote.DeleteFile(ctx, "relative.txt"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("relative delete err = %v, want invalid path", err)
	}
	if producer.rmCalls != 0 {
		t.Fatalf("managed/invalid delete reached producer: rmCalls=%d", producer.rmCalls)
	}
}

func TestRemoteStrictReceiptValidation(t *testing.T) {
	ctx := context.Background()
	validID := strings.Repeat("a", 64)
	validPath := "/workspaces/wsp_1/artifact/a.txt"

	cases := []struct {
		name    string
		rawJSON string
	}{
		{"nonempty response", `{"response":"ok","truncated":false,"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"absent response", `{"truncated":false,"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"null response", `{"response":null,"truncated":false,"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"truncated true", `{"response":"","truncated":true,"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"trailing json", `{"response":"","truncated":false,"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}{"extra":1}`},
		{"trailing bytes", `{"response":"","truncated":false,"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}garbage`},
		{"duplicate response key", `{"response":"bad","response":"","truncated":false,"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"duplicate mutation key", `{"response":"","truncated":false,"mutation":{"kind":"deleted","path":"` + validPath + `","file_id":"` + validID + `"},"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"duplicate kind key", `{"response":"","truncated":false,"mutation":{"kind":"deleted","kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"escaped duplicate key", `{"respon\u0073e":"bad","response":"","mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"conflicting response case", `{"Response":"write failed","response":"","mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"conflicting truncation case", `{"truncated":false,"Truncated":true,"response":"","mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"conflicting path case", `{"response":"","mutation":{"kind":"created","Path":"/elsewhere","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"null truncated", `{"response":"","truncated":null,"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"wrong response type", `{"response":false,"mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"}}`},
		{"wrong mutation type", `{"response":"","mutation":[]}`},
		{"null identity", `{"response":"","mutation":{"kind":"created","path":"` + validPath + `","file_id":null}}`},
		{"invalid UTF-8", `{"response":"","mutation":{"kind":"created","path":"` + validPath + `","file_id":"` + validID + `"},"metadata":"` + "\xff" + `"}`},
	}

	for _, tc := range cases {
		t.Run("write/"+tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if path.Base(r.URL.Path) == commandMkdir {
					_, _ = w.Write([]byte(`{"response":""}`))
					return
				}
				_, _ = w.Write([]byte(tc.rawJSON))
			}))
			defer srv.Close()
			remote := NewRemote("wsp_1", Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second})
			if _, _, err := remote.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one")); !errors.Is(err, ErrInvalidMutationReceipt) {
				t.Fatalf("WriteWithReceipt(%s) err = %v, want ErrInvalidMutationReceipt", tc.name, err)
			}
		})
		t.Run("delete/"+tc.name, func(t *testing.T) {
			delJSON := strings.ReplaceAll(tc.rawJSON, `"created"`, `"deleted"`)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(delJSON))
			}))
			defer srv.Close()
			remote := NewRemote("wsp_1", Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second})
			if _, err := remote.DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, ErrInvalidMutationReceipt) {
				t.Fatalf("DeleteFile(%s) err = %v, want ErrInvalidMutationReceipt", tc.name, err)
			}
		})
	}
}

func TestRemoteMutationResponseBoundary(t *testing.T) {
	const boundary = 4 << 20
	for _, tc := range []struct {
		name          string
		suffix        string
		declaredExtra int
		want          error
	}{
		{name: "complete body at limit"},
		{name: "trailing data beyond limit", suffix: `{"response":"write failed"}`, want: ErrInvalidMutationReceipt},
		{name: "whitespace beyond limit", suffix: " ", want: ErrInvalidMutationReceipt},
		{name: "incomplete HTTP body", declaredExtra: 1, want: io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				kind := "created"
				switch path.Base(r.URL.Path) {
				case commandMkdir:
					_, _ = io.WriteString(w, `{"response":""}`)
					return
				case commandRmFile:
					kind = "deleted"
				}
				prefix := fmt.Sprintf(`{"response":"","mutation":{"kind":%q,"path":"/workspaces/wsp_1/artifact/a.txt","file_id":%q}}`, kind, strings.Repeat("a", 64))
				if tc.declaredExtra > 0 {
					w.Header().Set("Content-Length", fmt.Sprint(boundary+tc.declaredExtra))
				}
				_, _ = io.WriteString(w, prefix+strings.Repeat(" ", boundary-len(prefix))+tc.suffix)
			}))
			defer server.Close()
			remote := NewRemote("wsp_1", Config{APIURL: server.URL, HTTPTimeout: 5 * time.Second})
			written, present, writeErr := remote.WriteWithReceipt(testCtx, "/artifact/a.txt", []byte("one"))
			deleted, deleteErr := remote.DeleteFile(testCtx, "/artifact/a.txt")
			if tc.want == nil {
				if writeErr != nil || !present || written.Kind != "created" || deleteErr != nil || deleted.Kind != "deleted" {
					t.Fatalf("complete body: write = (%+v, %v, %v), delete = (%+v, %v)", written, present, writeErr, deleted, deleteErr)
				}
				return
			}
			if !errors.Is(writeErr, tc.want) || present || written != (MutationReceipt{}) {
				t.Errorf("write = (%+v, %v, %v), want no receipt and %v", written, present, writeErr, tc.want)
			}
			if !errors.Is(deleteErr, tc.want) || deleted != (MutationReceipt{}) {
				t.Errorf("delete = (%+v, %v), want no receipt and %v", deleted, deleteErr, tc.want)
			}
		})
	}
}

func TestRemoteGenericReadWriteIgnoresUnrelatedMetadata(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch path.Base(r.URL.Path) {
		case commandMkdir:
			_, _ = w.Write([]byte(`{"response":"","mutation":"unrelated"}`))
		case commandWriteFile:
			_, _ = w.Write([]byte(`{"response":"","mutation":"unrelated"}`))
		case commandReadFile:
			_, _ = w.Write([]byte(`{"response":"hello","mutation":123}`))
		}
	}))
	defer srv.Close()
	remote := NewRemote("wsp_1", Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second})
	if err := remote.Write(ctx, "/notes.txt", []byte("hello")); err != nil {
		t.Fatalf("generic Write() err = %v", err)
	}
	got, err := remote.Read(ctx, "/notes.txt")
	if err != nil || string(got) != "hello" {
		t.Fatalf("generic Read() = %q, %v", got, err)
	}
}

func TestRemoteDeleteRefusesOutsideArtifactBeforeHTTP(t *testing.T) {
	ctx := context.Background()
	producer := newMutationFakeProducer()
	remote := mutationRemote(t, producer)
	for _, p := range []string{"/MEMORY.md", "/notes.txt", "/artifact", "/artifact/", "/skills/a.md"} {
		if _, err := remote.DeleteFile(ctx, p); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("DeleteFile(%q) err = %v, want ErrInvalidPath", p, err)
		}
	}
	if producer.rmCalls != 0 {
		t.Fatalf("non-artifact delete reached producer: rmCalls=%d", producer.rmCalls)
	}
}

func TestMemoryDoesNotImplementMutationFilesystem(t *testing.T) {
	if _, ok := any(NewMemory("wsp_1")).(MutationFilesystem); ok {
		t.Fatal("Memory must not implement MutationFilesystem")
	}
}
