package fakesystem

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// vfsCall records one command observed by the mock server.
type vfsCall struct {
	command string
	body    map[string]any
}

// vfsMock is a stateful in-memory implementation of the
// fake-filesystem-for-agents command protocol, used to exercise Remote
// without network access. Like the real backend, it does not create
// workspace roots under /workspaces implicitly: /workspaces/{ws} appears
// only when a mkdir with parents:true (as Remote.mkdirAll issues) creates
// it, so the unit tests exercise the same workspace bootstrap path as
// production. Metadata responses use the real get_file_metadata layout,
// with Size and Type sharing one line.
type vfsMock struct {
	mu       sync.Mutex
	files    map[string]string
	dirs     map[string]bool
	modTimes map[string]time.Time
	calls    []vfsCall
}

func newVFSMock() *vfsMock {
	return &vfsMock{
		files:    map[string]string{},
		dirs:     map[string]bool{"/": true},
		modTimes: map[string]time.Time{},
	}
}

// handler returns the http handler serving the command protocol.
func (m *vfsMock) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		command := path.Base(req.URL.Path)
		var body map[string]any
		if req.Body != nil {
			_ = json.NewDecoder(req.Body).Decode(&body)
		}
		m.calls = append(m.calls, vfsCall{command: command, body: body})
		response, truncated := m.execute(command, body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(envelope{Response: response, Truncated: truncated})
	}
}

// execute dispatches one command and returns the response text and whether
// the response was truncated.
func (m *vfsMock) execute(command string, body map[string]any) (string, bool) {
	p := strField(body, "path")
	switch command {
	case commandLS:
		return m.cmdLS(p), false
	case commandReadFile:
		return m.cmdRead(p)
	case commandWriteFile:
		return m.cmdWrite(p, strField(body, "content_text"), boolField(body, "overwrite")), false
	case commandMkdir:
		return m.cmdMkdir(p, boolField(body, "parents")), false
	case commandGetFileMetadata:
		return m.cmdMetadata(p), false
	default:
		return command + ": unknown command", false
	}
}

func (m *vfsMock) isFile(p string) bool {
	_, ok := m.files[p]
	return ok
}

func (m *vfsMock) isDir(p string) bool {
	if m.isFile(p) {
		return false
	}
	if p == "/" {
		return true
	}
	ok, _ := m.dirs[p]
	return ok
}

func (m *vfsMock) cmdLS(p string) string {
	if m.isFile(p) {
		return fmt.Sprintf("ls: %s: Not a directory", p)
	}
	if !m.isDir(p) {
		return fmt.Sprintf("ls: %s: No such file or directory", p)
	}
	prefix := "/"
	if p != "/" {
		prefix = p + "/"
	}
	names := map[string]bool{}
	for f := range m.files {
		if !strings.HasPrefix(f, prefix) {
			continue
		}
		rest := strings.TrimPrefix(f, prefix)
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			names[rest[:i]] = true
		} else {
			names[rest] = true
		}
	}
	for d := range m.dirs {
		if d == "/" || !strings.HasPrefix(d, prefix) {
			continue
		}
		rest := strings.TrimPrefix(d, prefix)
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			names[rest[:i]] = true
		} else {
			names[rest] = true
		}
	}
	keys := make([]string, 0, len(names))
	for n := range names {
		keys = append(keys, n)
	}
	sort.Strings(keys)
	return strings.Join(keys, "\n")
}

func (m *vfsMock) cmdRead(p string) (string, bool) {
	if m.isDir(p) {
		return fmt.Sprintf("read_file: '%s': Is a directory", p), false
	}
	content, ok := m.files[p]
	if !ok {
		return fmt.Sprintf("read_file: %s: No such file or directory", p), false
	}
	lines := strings.Split(content, "\n")
	if len(lines) > 1000 {
		return strings.Join(lines[:1000], "\n"), true
	}
	return content, false
}

func (m *vfsMock) cmdWrite(p, content string, overwrite bool) string {
	if m.isDir(p) {
		return fmt.Sprintf("write_file: '%s': Is a directory", p)
	}
	if !m.isDir(path.Dir(p)) {
		return fmt.Sprintf("write_file: %s: No such file or directory", p)
	}
	if _, exists := m.files[p]; exists && !overwrite {
		return fmt.Sprintf("write_file: %s: File exists", p)
	}
	m.files[p] = content
	m.modTimes[p] = time.Now()
	return "ok"
}

func (m *vfsMock) cmdMkdir(p string, parents bool) string {
	if m.isFile(p) {
		return fmt.Sprintf("mkdir: %s: Not a directory", p)
	}
	if m.isDir(p) {
		return "ok"
	}
	if !parents && !m.isDir(path.Dir(p)) {
		return fmt.Sprintf("mkdir: %s: No such file or directory", p)
	}
	if parents {
		// Walk up to the deepest existing ancestor, then create from the
		// top down so every intermediate directory exists.
		var create []string
		for d := p; !m.isDir(d); d = path.Dir(d) {
			if m.isFile(d) {
				return fmt.Sprintf("mkdir: %s: Not a directory", d)
			}
			create = append(create, d)
		}
		for i := len(create) - 1; i >= 0; i-- {
			m.dirs[create[i]] = true
			m.modTimes[create[i]] = time.Now()
		}
		return "ok"
	}
	m.dirs[p] = true
	m.modTimes[p] = time.Now()
	return "ok"
}

// cmdMetadata returns a get_file_metadata block in the layout the real VFS
// emits: Size and Type on the same line separated by a tab, prefixed
// lines, plus MIME, Created and Modified.
func (m *vfsMock) cmdMetadata(p string) string {
	mod := m.modTimes[p].Format("2006-01-02 15:04:05")
	if m.isFile(p) {
		return fmt.Sprintf("  File: %s\n  Size: %d\t Type: file\n  MIME: text/plain\n  Created: %s\n  Modified: %s",
			p, len(m.files[p]), mod, mod)
	}
	if m.isDir(p) {
		return fmt.Sprintf("  File: %s\n  Size: 0\t Type: directory\n  MIME: application/octet-stream\n  Created: %s\n  Modified: %s",
			p, mod, mod)
	}
	return fmt.Sprintf("get_file_metadata: %s: No such file or directory", p)
}

// snapshotCalls returns a copy of the calls observed so far.
func (m *vfsMock) snapshotCalls() []vfsCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]vfsCall, len(m.calls))
	copy(out, m.calls)
	return out
}

// pathsFor returns the path field of every observed call for command (all
// commands when command is empty).
func (m *vfsMock) pathsFor(command string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, c := range m.calls {
		if command == "" || c.command == command {
			out = append(out, strField(c.body, "path"))
		}
	}
	return out
}

func strField(body map[string]any, key string) string {
	v, _ := body[key].(string)
	return v
}

func boolField(body map[string]any, key string) bool {
	v, _ := body[key].(bool)
	return v
}

// newTestRemote starts a mock VFS server and returns a Remote bound to ws.
func newTestRemote(t *testing.T, ws string, mock *vfsMock) *Remote {
	t.Helper()
	srv := httptest.NewServer(mock.handler())
	t.Cleanup(srv.Close)
	return NewRemote(ws, Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second})
}

func TestRemoteWorkspaceID(t *testing.T) {
	mock := newVFSMock()
	if got := newTestRemote(t, "ws-42", mock).WorkspaceID(); got != "ws-42" {
		t.Fatalf("WorkspaceID: got %q, want %q", got, "ws-42")
	}
}

func TestRemoteWriteSendsMkdirThenWriteFile(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	if err := r.Write(testCtx, WikiDir+"/guide.md", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	calls := mock.snapshotCalls()
	if len(calls) != 2 {
		t.Fatalf("Write issued %d calls, want 2 (mkdir + write_file): %+v", len(calls), calls)
	}
	mkdir := calls[0]
	if mkdir.command != commandMkdir {
		t.Fatalf("first call = %q, want %q", mkdir.command, commandMkdir)
	}
	if strField(mkdir.body, "path") != "/workspaces/ws-1/wiki" {
		t.Fatalf("mkdir path = %q, want %q", strField(mkdir.body, "path"), "/workspaces/ws-1/wiki")
	}
	if !boolField(mkdir.body, "parents") {
		t.Fatalf("mkdir parents = false, want true: %+v", mkdir.body)
	}
	wf := calls[1]
	if wf.command != commandWriteFile {
		t.Fatalf("second call = %q, want %q", wf.command, commandWriteFile)
	}
	if strField(wf.body, "path") != "/workspaces/ws-1/wiki/guide.md" {
		t.Fatalf("write_file path = %q, want %q", strField(wf.body, "path"), "/workspaces/ws-1/wiki/guide.md")
	}
	if strField(wf.body, "content_text") != "hello" || !boolField(wf.body, "overwrite") {
		t.Fatalf("write_file body = %+v, want content_text=hello overwrite=true", wf.body)
	}
}

func TestRemoteWriteBinarySendsBase64WithoutText(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	data := []byte{0xff, 0x00, 0x89}
	if err := r.WriteBinary(testCtx, ArtifactDir+"/image.bin", data); err != nil {
		t.Fatal(err)
	}
	calls := mock.snapshotCalls()
	if len(calls) != 2 {
		t.Fatalf("WriteBinary issued %d calls, want 2 (mkdir + write_file): %+v", len(calls), calls)
	}
	mkdir := calls[0]
	if mkdir.command != commandMkdir || strField(mkdir.body, "path") != "/workspaces/ws-1/artifact" || !boolField(mkdir.body, "parents") {
		t.Fatalf("first call = %+v, want mkdir on the artifact directory with parents:true", mkdir)
	}
	wf := calls[1]
	if wf.command != commandWriteFile {
		t.Fatalf("second call = %q, want %q", wf.command, commandWriteFile)
	}
	if strField(wf.body, "path") != "/workspaces/ws-1/artifact/image.bin" {
		t.Fatalf("write_file path = %q, want %q", strField(wf.body, "path"), "/workspaces/ws-1/artifact/image.bin")
	}
	if got, want := strField(wf.body, "content_binary"), base64.StdEncoding.EncodeToString(data); got != want {
		t.Fatalf("content_binary = %q, want %q", got, want)
	}
	if _, ok := wf.body["content_text"]; ok {
		t.Fatalf("write_file body unexpectedly included content_text: %+v", wf.body)
	}
	if !boolField(wf.body, "overwrite") {
		t.Fatalf("write_file body = %+v, want overwrite=true", wf.body)
	}
}

func TestRemoteReadRoundTrip(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	content := "line one\nline two\nunicode: ünïcode ✓"
	if err := r.Write(testCtx, WikiDir+"/guide.md", []byte(content)); err != nil {
		t.Fatal(err)
	}
	got, err := r.Read(testCtx, WikiDir+"/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != content {
		t.Fatalf("Read: got %q, want %q", got, content)
	}
	last := mock.pathsFor(commandReadFile)
	if len(last) != 1 || last[0] != "/workspaces/ws-1/wiki/guide.md" {
		t.Fatalf("read_file paths = %v, want the workspace-prefixed path", last)
	}
}

func TestRemoteReadErrors(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	if _, err := r.Read(testCtx, "/absent.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Read missing: got %v, want ErrNotFound", err)
	}
	if err := r.Write(testCtx, WikiDir+"/a.md", []byte("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(testCtx, WikiDir); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("Read dir: got %v, want ErrNotADirectory", err)
	}
	if _, err := r.Read(testCtx, "/"); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("Read root: got %v, want ErrNotADirectory", err)
	}
}

func TestRemoteWriteErrors(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	if err := r.Write(testCtx, WikiDir+"/a.md", []byte("a")); err != nil {
		t.Fatal(err)
	}
	// Writing onto an existing directory is rejected.
	if err := r.Write(testCtx, WikiDir, []byte("boom")); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("Write(dir): got %v, want ErrNotADirectory", err)
	}
	// Writing under a file ancestor is rejected.
	if err := r.Write(testCtx, WikiDir+"/a.md/x.md", []byte("boom")); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("Write(file ancestor): got %v, want ErrNotADirectory", err)
	}
}

func TestRemoteList(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	for _, p := range []string{
		WikiDir + "/zeta.md",
		WikiDir + "/alpha.md",
		WikiDir + "/sub/x.md",
	} {
		if err := r.Write(testCtx, p, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := r.List(testCtx, WikiDir)
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Name: "alpha.md", Size: 1},
		{Name: "sub", IsDir: true},
		{Name: "zeta.md", Size: 1},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("List: got %+v, want %+v", entries, want)
	}
}

func TestRemoteListRoot(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	if err := r.Write(testCtx, MemoryPath, []byte("mem")); err != nil {
		t.Fatal(err)
	}
	if err := r.Write(testCtx, WikiDir+"/a.md", []byte("a")); err != nil {
		t.Fatal(err)
	}
	entries, err := r.List(testCtx, "/")
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Name: "MEMORY.md", Size: 3},
		{Name: "wiki", IsDir: true},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("List root: got %+v, want %+v", entries, want)
	}
}

func TestRemoteListErrors(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	if _, err := r.List(testCtx, "/absent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("List missing: got %v, want ErrNotFound", err)
	}
	if err := r.Write(testCtx, MemoryPath, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(testCtx, MemoryPath); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("List file: got %v, want ErrNotADirectory", err)
	}
}

func TestRemoteStat(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	if err := r.Write(testCtx, WikiDir+"/a.md", []byte("12345")); err != nil {
		t.Fatal(err)
	}
	info, err := r.Stat(testCtx, WikiDir+"/a.md")
	if err != nil {
		t.Fatal(err)
	}
	if info.Path != WikiDir+"/a.md" || info.Size != 5 || info.IsDir {
		t.Fatalf("Stat file: %+v", info)
	}
	if info.ModifiedAt.IsZero() {
		t.Fatal("Stat file: zero ModifiedAt")
	}
	info, err = r.Stat(testCtx, WikiDir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Path != WikiDir || info.Size != 0 || !info.IsDir {
		t.Fatalf("Stat dir: %+v", info)
	}
	if _, err := r.Stat(testCtx, "/absent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stat missing: got %v, want ErrNotFound", err)
	}
}

func TestRemoteCrossWorkspaceIsolation(t *testing.T) {
	mock := newVFSMock()
	r1 := newTestRemote(t, "ws-1", mock)
	r2 := newTestRemote(t, "ws-2", mock)
	if err := r1.Write(testCtx, WikiDir+"/shared.md", []byte("from ws-1")); err != nil {
		t.Fatal(err)
	}
	if err := r2.Write(testCtx, WikiDir+"/shared.md", []byte("from ws-2")); err != nil {
		t.Fatal(err)
	}
	got1, err := r1.Read(testCtx, WikiDir+"/shared.md")
	if err != nil {
		t.Fatal(err)
	}
	got2, err := r2.Read(testCtx, WikiDir+"/shared.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(got1) != "from ws-1" || string(got2) != "from ws-2" {
		t.Fatalf("cross-workspace bleed: ws-1=%q ws-2=%q", got1, got2)
	}
	// The server observed distinct VFS paths for the same canonical path.
	paths := mock.pathsFor(commandWriteFile)
	if !reflect.DeepEqual(paths, []string{
		"/workspaces/ws-1/wiki/shared.md",
		"/workspaces/ws-2/wiki/shared.md",
	}) {
		t.Fatalf("write_file paths = %v, want distinct workspace prefixes", paths)
	}
	// ws-1 cannot see a file written only by ws-2.
	if err := r2.Write(testCtx, "/secret.md", []byte("s")); err != nil {
		t.Fatal(err)
	}
	if _, err := r1.Read(testCtx, "/secret.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ws-1 read ws-2 secret: got %v, want ErrNotFound", err)
	}
}

func TestRemoteNeverAddressesOutsideWorkspacePrefix(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-42", mock)
	for _, p := range []string{MemoryPath, WikiDir + "/a.md", SkillsDir + "/b.md", ArtifactDir + "/c.bin", "/"} {
		_ = r.Write(testCtx, p, []byte("x"))
		_, _ = r.Read(testCtx, p)
		_, _ = r.Stat(testCtx, p)
		_, _ = r.List(testCtx, p)
	}
	for _, c := range mock.snapshotCalls() {
		p := strField(c.body, "path")
		// Writing the canonical root triggers mkdir on /workspaces, the
		// shared container created with parents:true; no call ever
		// addresses another workspace's subtree.
		if p != "/workspaces" && p != "/workspaces/ws-42" && !strings.HasPrefix(p, "/workspaces/ws-42/") {
			t.Errorf("%s addressed path %q outside the workspace prefix", c.command, p)
		}
	}
}

// TestRemoteWriteBootstrapsWorkspaceRoot proves mkdirAll creates the
// workspace root (the real VFS does not): writing /MEMORY.md issues mkdir
// with parents:true on /workspaces/{ws} first, and the file round-trips.
func TestRemoteWriteBootstrapsWorkspaceRoot(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	if err := r.Write(testCtx, MemoryPath, []byte("mem")); err != nil {
		t.Fatal(err)
	}
	calls := mock.snapshotCalls()
	if len(calls) != 2 {
		t.Fatalf("Write issued %d calls, want 2 (mkdir + write_file): %+v", len(calls), calls)
	}
	mkdir := calls[0]
	if mkdir.command != commandMkdir ||
		strField(mkdir.body, "path") != "/workspaces/ws-1" ||
		!boolField(mkdir.body, "parents") {
		t.Fatalf("first call = %+v, want mkdir on the workspace root with parents:true", mkdir)
	}
	if !mock.isDir("/workspaces/ws-1") {
		t.Fatal("workspace root was not created")
	}
	got, err := r.Read(testCtx, MemoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "mem" {
		t.Fatalf("Read(MEMORY.md) = %q, want %q", got, "mem")
	}
}

// TestRemoteEnsureWorkspace proves EnsureWorkspace provisions the
// workspace root and the canonical state directories (/wiki, /skills,
// /artifact) on the vfs, which never creates them implicitly. After
// provisioning the root lists all directories immediately (the ENOENT
// regression this method fixes), and a second call is a no-op (mkdir
// parents:true is idempotent).
func TestRemoteEnsureWorkspace(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)

	if err := r.EnsureWorkspace(testCtx); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{
		"/workspaces/ws-1",
		"/workspaces/ws-1/wiki",
		"/workspaces/ws-1/skills",
		"/workspaces/ws-1/artifact",
	} {
		if !mock.isDir(dir) {
			t.Errorf("EnsureWorkspace did not create %s", dir)
		}
	}

	// Every canonical path resolves right away: this is the fix for
	// list /, wiki_ls, skill_list and read /MEMORY.md failing with
	// ENOENT on a fresh workspace.
	entries, err := r.List(testCtx, "/")
	if err != nil {
		t.Fatalf("List root after EnsureWorkspace: %v", err)
	}
	want := []Entry{
		{Name: "artifact", IsDir: true},
		{Name: "skills", IsDir: true},
		{Name: "wiki", IsDir: true},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("List root = %+v, want %+v", entries, want)
	}
	if _, err := r.List(testCtx, WikiDir); err != nil {
		t.Fatalf("List wiki after EnsureWorkspace: %v", err)
	}
	if _, err := r.List(testCtx, SkillsDir); err != nil {
		t.Fatalf("List skills after EnsureWorkspace: %v", err)
	}
	if _, err := r.List(testCtx, ArtifactDir); err != nil {
		t.Fatalf("List artifact after EnsureWorkspace: %v", err)
	}

	// Idempotent: re-provisioning succeeds and issues only mkdir calls
	// that the vfs answers with ok.
	callsBefore := mock.snapshotCalls()
	if err := r.EnsureWorkspace(testCtx); err != nil {
		t.Fatalf("second EnsureWorkspace: %v", err)
	}
	delta := mock.snapshotCalls()[len(callsBefore):]
	if len(delta) != 4 {
		t.Fatalf("second EnsureWorkspace issued %d calls, want 4 mkdirs: %+v", len(delta), delta)
	}
	for _, c := range delta {
		if c.command != commandMkdir || !boolField(c.body, "parents") {
			t.Errorf("unexpected provisioning call: %+v", c)
		}
	}
}

func TestRemoteInvalidPaths(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	for _, p := range []string{
		"",
		"relative/path",
		"../etc/passwd",
		"/../etc/passwd",
		"/wiki/../skills",
	} {
		if _, err := r.Read(testCtx, p); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Read(%q): got %v, want ErrInvalidPath", p, err)
		}
		if err := r.Write(testCtx, p, []byte("x")); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Write(%q): got %v, want ErrInvalidPath", p, err)
		}
		if _, err := r.List(testCtx, p); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("List(%q): got %v, want ErrInvalidPath", p, err)
		}
		if _, err := r.Stat(testCtx, p); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Stat(%q): got %v, want ErrInvalidPath", p, err)
		}
	}
	if n := len(mock.snapshotCalls()); n != 0 {
		t.Fatalf("invalid paths issued %d VFS calls, want 0", n)
	}
}

func TestRemoteInvalidWorkspaceID(t *testing.T) {
	mock := newVFSMock()
	for _, ws := range []string{"", ".", "..", "ws/1", `ws\1`} {
		r := newTestRemote(t, ws, mock)
		if _, err := r.Read(testCtx, WikiDir+"/a.md"); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("workspace %q: got %v, want ErrInvalidPath", ws, err)
		}
		if err := r.EnsureWorkspace(testCtx); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("workspace %q EnsureWorkspace: got %v, want ErrInvalidPath", ws, err)
		}
	}
	if n := len(mock.snapshotCalls()); n != 0 {
		t.Fatalf("invalid workspace ids issued %d VFS calls, want 0", n)
	}
}

func TestRemoteErrorTextMapping(t *testing.T) {
	tests := []struct {
		name    string
		command string
		text    string
		want    error
	}{
		{"read missing", commandReadFile, "read_file: /workspaces/ws-1/x: No such file or directory", ErrNotFound},
		{"read dir", commandReadFile, "read_file: '/workspaces/ws-1/x': Is a directory", ErrNotADirectory},
		{"write dir", commandWriteFile, "write_file: '/x': Is a directory", ErrNotADirectory},
		{"ls missing", commandLS, "ls: /x: No such file or directory", ErrNotFound},
		{"ls file", commandLS, "ls: /x: Not a directory", ErrNotADirectory},
		{"metadata missing", commandGetFileMetadata, "get_file_metadata: /x: No such file or directory", ErrNotFound},
		{"invalid path text", commandReadFile, "read_file: invalid path /x", ErrInvalidPath},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(envelope{Response: tt.text})
			}))
			t.Cleanup(srv.Close)
			r := NewRemote("ws-1", Config{APIURL: srv.URL, HTTPTimeout: time.Second})
			var err error
			switch tt.command {
			case commandReadFile:
				_, err = r.Read(testCtx, "/x")
			case commandWriteFile:
				err = r.Write(testCtx, "/x", []byte("d"))
			case commandLS:
				_, err = r.List(testCtx, "/x")
			case commandGetFileMetadata:
				_, err = r.Stat(testCtx, "/x")
			}
			if !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestRemoteUnknownErrorKeepsVFSText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(envelope{Response: "read_file: something else broke"})
	}))
	t.Cleanup(srv.Close)
	r := NewRemote("ws-1", Config{APIURL: srv.URL, HTTPTimeout: time.Second})
	_, err := r.Read(testCtx, "/x")
	if err == nil {
		t.Fatal("want error")
	}
	for _, sentinel := range []error{ErrNotFound, ErrNotADirectory, ErrInvalidPath} {
		if errors.Is(err, sentinel) {
			t.Fatalf("unknown VFS error classified as %v: %v", sentinel, err)
		}
	}
	if !strings.Contains(err.Error(), "something else broke") {
		t.Fatalf("error lost the VFS text: %v", err)
	}
}

func TestRemoteTransportError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	r := NewRemote("ws-1", Config{APIURL: srv.URL, HTTPTimeout: time.Second})
	_, err := r.Read(testCtx, "/wiki/x.md")
	if err == nil {
		t.Fatal("want error")
	}
	for _, sentinel := range []error{ErrNotFound, ErrNotADirectory, ErrInvalidPath} {
		if errors.Is(err, sentinel) {
			t.Fatalf("transport error classified as %v: %v", sentinel, err)
		}
	}
	if !strings.Contains(err.Error(), "500") {
		t.Fatalf("transport error should mention the status: %v", err)
	}
}

func TestRemoteContextCancellation(t *testing.T) {
	mock := newVFSMock()
	r := newTestRemote(t, "ws-1", mock)
	ctx, cancel := context.WithCancel(testCtx)
	cancel()
	if _, err := r.Read(ctx, WikiDir+"/x.md"); err == nil {
		t.Fatal("want error on canceled context")
	}
}

func TestRemoteEmptyAPIURL(t *testing.T) {
	r := NewRemote("ws-1", Config{})
	_, err := r.Read(testCtx, WikiDir+"/x.md")
	if err == nil || !strings.Contains(err.Error(), "FAKESYSTEM_API_URL") {
		t.Fatalf("empty APIURL: got %v, want descriptive error", err)
	}
}
