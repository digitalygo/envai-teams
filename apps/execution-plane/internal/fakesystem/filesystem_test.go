package fakesystem

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"sync"
	"testing"
)

var testCtx = context.Background()

func TestReadMissing(t *testing.T) {
	m := NewMemory("ws-1")
	if _, err := m.Read(testCtx, WikiDir+"/absent.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Read missing: got %v, want ErrNotFound", err)
	}
}

func TestReadPresentAndMutationIsolation(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Write(testCtx, MemoryPath, []byte("hello world")); err != nil {
		t.Fatal(err)
	}
	got, err := m.Read(testCtx, MemoryPath)
	if err != nil {
		t.Fatalf("Read present: %v", err)
	}
	if string(got) != "hello world" {
		t.Fatalf("Read: got %q, want %q", got, "hello world")
	}
	got[0] = 'X'
	again, err := m.Read(testCtx, MemoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != "hello world" {
		t.Fatalf("Read aliased internal state: got %q", again)
	}
}

func TestReadDirectoryRejected(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Write(testCtx, WikiDir+"/a.md", []byte("a")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Read(testCtx, WikiDir); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("Read dir: got %v, want ErrNotADirectory", err)
	}
	if _, err := m.Read(testCtx, "/"); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("Read root: got %v, want ErrNotADirectory", err)
	}
}

func TestWriteCreateAndOverwrite(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Write(testCtx, WikiDir+"/guide.md", []byte("v1")); err != nil {
		t.Fatal(err)
	}
	got, err := m.Read(testCtx, WikiDir+"/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "v1" {
		t.Fatalf("Write create: got %q, want %q", got, "v1")
	}
	if err := m.Write(testCtx, WikiDir+"/guide.md", []byte("v2-longer")); err != nil {
		t.Fatal(err)
	}
	got, err = m.Read(testCtx, WikiDir+"/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "v2-longer" {
		t.Fatalf("Write overwrite: got %q, want %q", got, "v2-longer")
	}
	info, err := m.Stat(testCtx, WikiDir+"/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if info.Size != int64(len("v2-longer")) {
		t.Fatalf("Stat after overwrite: size %d, want %d", info.Size, len("v2-longer"))
	}
}

func TestWriteCopiesInput(t *testing.T) {
	m := NewMemory("ws-1")
	data := []byte("original")
	if err := m.Write(testCtx, "/a.md", data); err != nil {
		t.Fatal(err)
	}
	data[0] = 'X'
	got, err := m.Read(testCtx, "/a.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original" {
		t.Fatalf("Write aliased caller data: got %q", got)
	}
}

func TestWriteBinaryRoundTrip(t *testing.T) {
	m := NewMemory("ws-1")
	data := []byte{0xff, 0x00, 0x89}
	if err := m.WriteBinary(testCtx, ArtifactDir+"/image.bin", data); err != nil {
		t.Fatal(err)
	}
	got, err := m.Read(testCtx, ArtifactDir+"/image.bin")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, data) {
		t.Fatalf("WriteBinary round trip: got %#v, want %#v", got, data)
	}
}

func TestWriteZeroLength(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Write(testCtx, "/empty.md", nil); err != nil {
		t.Fatal(err)
	}
	got, err := m.Read(testCtx, "/empty.md")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("zero-length read: got %#v, want empty non-nil slice", got)
	}
	info, err := m.Stat(testCtx, "/empty.md")
	if err != nil {
		t.Fatal(err)
	}
	if info.Size != 0 || info.IsDir {
		t.Fatalf("zero-length stat: %+v, want size 0 file", info)
	}
}

func TestWriteToDirectoryRejected(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Write(testCtx, WikiDir+"/a.md", []byte("a")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{WikiDir, "/", WikiDir + "/a.md/b.md"} {
		if err := m.Write(testCtx, p, []byte("boom")); !errors.Is(err, ErrNotADirectory) {
			t.Fatalf("Write(%q): got %v, want ErrNotADirectory", p, err)
		}
	}
}

func TestListSorted(t *testing.T) {
	m := NewMemory("ws-1")
	for _, p := range []string{
		WikiDir + "/zeta.md",
		WikiDir + "/alpha.md",
		WikiDir + "/mid/x.md",
		WikiDir + "/beta.md",
	} {
		if err := m.Write(testCtx, p, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := m.List(testCtx, WikiDir)
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Name: "alpha.md", Size: 1},
		{Name: "beta.md", Size: 1},
		{Name: "mid", IsDir: true},
		{Name: "zeta.md", Size: 1},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("List sorted: got %+v, want %+v", entries, want)
	}
}

func TestListRootAndEmptyDir(t *testing.T) {
	m := NewMemory("ws-1")
	entries, err := m.List(testCtx, "/")
	if err != nil {
		t.Fatal(err)
	}
	if entries == nil || len(entries) != 0 {
		t.Fatalf("empty root list: got %#v, want empty non-nil slice", entries)
	}
	if err := m.Write(testCtx, MemoryPath, []byte("mem")); err != nil {
		t.Fatal(err)
	}
	if err := m.Write(testCtx, WikiDir+"/a.md", []byte("a")); err != nil {
		t.Fatal(err)
	}
	entries, err = m.List(testCtx, "/")
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Name: "MEMORY.md", Size: 3},
		{Name: "wiki", IsDir: true},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("root list: got %+v, want %+v", entries, want)
	}
}

func TestListMissing(t *testing.T) {
	m := NewMemory("ws-1")
	if _, err := m.List(testCtx, "/nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("List missing: got %v, want ErrNotFound", err)
	}
}

func TestListFileRejected(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Write(testCtx, MemoryPath, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.List(testCtx, MemoryPath); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("List file: got %v, want ErrNotADirectory", err)
	}
}

func TestStatFileDirRootMissing(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Write(testCtx, WikiDir+"/a.md", []byte("12345")); err != nil {
		t.Fatal(err)
	}
	info, err := m.Stat(testCtx, WikiDir+"/a.md")
	if err != nil {
		t.Fatal(err)
	}
	if info.Path != WikiDir+"/a.md" || info.Size != 5 || info.IsDir {
		t.Fatalf("Stat file: %+v", info)
	}
	if info.ModifiedAt.IsZero() {
		t.Fatal("Stat file: zero ModifiedAt")
	}
	info, err = m.Stat(testCtx, WikiDir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Path != WikiDir || info.Size != 0 || !info.IsDir {
		t.Fatalf("Stat dir: %+v", info)
	}
	if info.ModifiedAt.IsZero() {
		t.Fatal("Stat dir: zero ModifiedAt")
	}
	info, err = m.Stat(testCtx, "/")
	if err != nil || !info.IsDir {
		t.Fatalf("Stat root: %+v, %v", info, err)
	}
	if _, err := m.Stat(testCtx, "/absent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Stat missing: got %v, want ErrNotFound", err)
	}
}

func TestPathNormalization(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Write(testCtx, "/wiki//deep//notes.md", []byte("n")); err != nil {
		t.Fatal(err)
	}
	got, err := m.Read(testCtx, "/wiki/deep/notes.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "n" {
		t.Fatalf("double-slash write: got %q, want %q", got, "n")
	}
	entries, err := m.List(testCtx, "/wiki/deep/")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "notes.md" {
		t.Fatalf("trailing-slash list: got %+v", entries)
	}
	if _, err := m.Read(testCtx, "/wiki/deep/notes.md/"); err != nil {
		t.Fatalf("trailing slash on file: %v", err)
	}
}

func TestInvalidPathsRejected(t *testing.T) {
	m := NewMemory("ws-1")
	for _, p := range []string{
		"",
		"relative/path",
		"wiki/x.md",
		"../etc/passwd",
		"/../etc/passwd",
		"/wiki/../../etc/passwd",
		"/wiki/../skills",
		"/..",
	} {
		if err := m.Write(testCtx, p, []byte("x")); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("Write(%q): got %v, want ErrInvalidPath", p, err)
		}
		if _, err := m.Read(testCtx, p); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("Read(%q): got %v, want ErrInvalidPath", p, err)
		}
		if _, err := m.Stat(testCtx, p); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("Stat(%q): got %v, want ErrInvalidPath", p, err)
		}
		if _, err := m.List(testCtx, p); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("List(%q): got %v, want ErrInvalidPath", p, err)
		}
	}
	if snap := m.Snapshot(); len(snap) != 0 {
		t.Fatalf("invalid paths stored files: %v", snap)
	}
}

func TestSnapshotDeepCopy(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Write(testCtx, MemoryPath, []byte("mem")); err != nil {
		t.Fatal(err)
	}
	snap := m.Snapshot()
	if snap == nil {
		t.Fatal("Snapshot returned nil map")
	}
	if string(snap[MemoryPath]) != "mem" {
		t.Fatalf("Snapshot content: got %q", snap[MemoryPath])
	}
	snap[MemoryPath][0] = 'Z'
	delete(snap, MemoryPath)
	snap["/injected"] = []byte("x")
	got, err := m.Read(testCtx, MemoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "mem" {
		t.Fatalf("Snapshot aliased internal state: got %q", got)
	}
	if _, err := m.Read(testCtx, "/injected"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Snapshot mutated internal state: got %v", err)
	}
}

func TestPreseed(t *testing.T) {
	m := NewMemory("ws-1")
	input := map[string][]byte{
		WikiDir + "/a.md":   []byte("a"),
		SkillsDir + "/b.md": []byte("b"),
		"//MEMORY.md":       []byte("m"),
	}
	if err := m.Preseed(input); err != nil {
		t.Fatal(err)
	}
	input["//MEMORY.md"][0] = 'X'
	got, err := m.Read(testCtx, MemoryPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "m" {
		t.Fatalf("Preseed aliased caller data: got %q", got)
	}
	if snap := m.Snapshot(); len(snap) != 3 {
		t.Fatalf("Preseed stored %d files, want 3: %v", len(snap), snap)
	}
}

func TestPreseedAtomicOnInvalidPath(t *testing.T) {
	m := NewMemory("ws-1")
	err := m.Preseed(map[string][]byte{
		"/ok.md": []byte("x"),
		"../bad": []byte("y"),
	})
	if !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("Preseed invalid: got %v, want ErrInvalidPath", err)
	}
	if _, err := m.Read(testCtx, "/ok.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Preseed not atomic: /ok.md present after failed batch")
	}
}

func TestPreseedAtomicOnConflict(t *testing.T) {
	m := NewMemory("ws-1")
	if err := m.Preseed(map[string][]byte{WikiDir + "/a.md": []byte("a")}); err != nil {
		t.Fatal(err)
	}
	if err := m.Preseed(map[string][]byte{WikiDir: []byte("boom")}); !errors.Is(err, ErrNotADirectory) {
		t.Fatalf("Preseed over dir: got %v, want ErrNotADirectory", err)
	}
	err := m.Preseed(map[string][]byte{
		"/x.md": []byte("x"),
		"/a//b": []byte("b1"),
		"/a/b":  []byte("b2"),
	})
	if !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("Preseed duplicate normalized path: got %v, want ErrInvalidPath", err)
	}
	if _, err := m.Read(testCtx, "/x.md"); !errors.Is(err, ErrNotFound) {
		t.Fatal("Preseed not atomic: /x.md present after failed batch")
	}
}

func TestWorkspaceID(t *testing.T) {
	if got := NewMemory("ws-42").WorkspaceID(); got != "ws-42" {
		t.Fatalf("WorkspaceID: got %q, want %q", got, "ws-42")
	}
}

func TestConcurrentAccess(t *testing.T) {
	m := NewMemory("ws-1")
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p := WikiDir + "/file-" + strconv.Itoa(i%4) + ".md"
			if err := m.Write(testCtx, p, []byte("data")); err != nil {
				t.Errorf("concurrent Write(%s): %v", p, err)
				return
			}
			if _, err := m.Read(testCtx, p); err != nil {
				t.Errorf("concurrent Read(%s): %v", p, err)
				return
			}
			if _, err := m.Stat(testCtx, p); err != nil {
				t.Errorf("concurrent Stat(%s): %v", p, err)
				return
			}
			if _, err := m.List(testCtx, WikiDir); err != nil {
				t.Errorf("concurrent List(%s): %v", WikiDir, err)
				return
			}
			_ = m.Snapshot()
		}(i)
	}
	wg.Wait()
	snap := m.Snapshot()
	for i := 0; i < 4; i++ {
		p := WikiDir + "/file-" + strconv.Itoa(i) + ".md"
		if string(snap[p]) != "data" {
			t.Fatalf("concurrent write corrupted %s: got %q", p, snap[p])
		}
	}
}
