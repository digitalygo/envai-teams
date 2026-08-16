package fakesystem

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// Memory is an in-memory, workspace-scoped Filesystem implementation.
//
// Directories are implicit: they exist while they have at least one child
// file, and the root directory "/" always exists. All stored paths are
// normalized (see normalizePath), so repeated slashes and trailing slashes
// are equivalent to their cleaned form.
//
// Memory is safe for concurrent use. The context passed to its methods is
// accepted for interface compatibility; in-memory operations cannot be
// cancelled.
type Memory struct {
	mu          sync.RWMutex
	files       map[string][]byte
	modTimes    map[string]time.Time
	workspaceID string
}

// NewMemory returns an empty in-memory filesystem bound to workspaceID.
func NewMemory(workspaceID string) *Memory {
	return &Memory{
		files:       make(map[string][]byte),
		modTimes:    make(map[string]time.Time),
		workspaceID: workspaceID,
	}
}

// WorkspaceID returns the workspace the adapter is bound to. The gateway
// creates one adapter per workspace stream initialization.
func (m *Memory) WorkspaceID() string {
	return m.workspaceID
}

// Read returns a copy of the content of the file at p, never aliasing
// internal state. It returns ErrNotFound when the path is missing and
// ErrNotADirectory when the path is a directory.
func (m *Memory) Read(ctx context.Context, p string) ([]byte, error) {
	np, err := normalizePath(p)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if data, ok := m.files[np]; ok {
		return cloneBytes(data), nil
	}
	if isDirEntry(m.files, np) {
		return nil, ErrNotADirectory
	}
	return nil, ErrNotFound
}

// Write creates or overwrites the file at p, creating parent directories
// implicitly. Zero-length writes create the file. It returns
// ErrNotADirectory when p is an existing directory or when an ancestor of p
// is a file.
func (m *Memory) Write(ctx context.Context, p string, data []byte) error {
	np, err := normalizePath(p)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if isDirEntry(m.files, np) || hasFileAncestor(m.files, np) {
		return ErrNotADirectory
	}
	now := time.Now()
	m.files[np] = cloneBytes(data)
	m.touch(np, now)
	return nil
}

// List returns the entries of the directory at p, sorted by name. It
// returns ErrNotFound when the directory is missing and ErrNotADirectory
// when p is a file. An existing directory with no entries yields an empty,
// non-nil slice.
func (m *Memory) List(ctx context.Context, p string) ([]Entry, error) {
	np, err := normalizePath(p)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, ok := m.files[np]; ok {
		return nil, ErrNotADirectory
	}
	if !isDirEntry(m.files, np) {
		return nil, ErrNotFound
	}
	prefix := "/"
	if np != "/" {
		prefix = np + "/"
	}
	children := make(map[string]Entry)
	for f, data := range m.files {
		if !strings.HasPrefix(f, prefix) {
			continue
		}
		rest := strings.TrimPrefix(f, prefix)
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			children[rest[:i]] = Entry{Name: rest[:i], IsDir: true}
			continue
		}
		children[rest] = Entry{Name: rest, Size: int64(len(data))}
	}
	names := make([]string, 0, len(children))
	for name := range children {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Entry, 0, len(names))
	for _, name := range names {
		out = append(out, children[name])
	}
	return out, nil
}

// Stat returns information about the file or directory at p. It returns
// ErrNotFound when the path is missing. Directories report Size as zero;
// their ModifiedAt is the time of the most recent write under them.
func (m *Memory) Stat(ctx context.Context, p string) (FileInfo, error) {
	np, err := normalizePath(p)
	if err != nil {
		return FileInfo{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if data, ok := m.files[np]; ok {
		return FileInfo{Path: np, Size: int64(len(data)), ModifiedAt: m.modTimes[np], IsDir: false}, nil
	}
	if isDirEntry(m.files, np) {
		return FileInfo{Path: np, ModifiedAt: m.modTimes[np], IsDir: true}, nil
	}
	return FileInfo{}, ErrNotFound
}

// Snapshot returns a deep copy of the current file tree, keyed by
// normalized path. It is intended for tests and inspection.
func (m *Memory) Snapshot() map[string][]byte {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string][]byte, len(m.files))
	for p, data := range m.files {
		out[p] = cloneBytes(data)
	}
	return out
}

// Preseed loads files into the adapter, normalizing every path. The batch
// is applied atomically: on the first invalid or conflicting path the
// adapter is left unchanged and the error is returned. Preseed is used by
// tests and by milestone M7 to load Postgres-backed state.
func (m *Memory) Preseed(files map[string][]byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	scratch := make(map[string][]byte, len(m.files)+len(files))
	for p, data := range m.files {
		scratch[p] = data
	}
	type item struct {
		p    string
		data []byte
	}
	items := make([]item, 0, len(files))
	seen := make(map[string]struct{}, len(files))
	for p, data := range files {
		np, err := normalizePath(p)
		if err != nil {
			return err
		}
		if _, dup := seen[np]; dup {
			return fmt.Errorf("%w: duplicate path %q in preseed", ErrInvalidPath, np)
		}
		seen[np] = struct{}{}
		if isDirEntry(scratch, np) || hasFileAncestor(scratch, np) {
			return fmt.Errorf("%w: %q conflicts with existing state", ErrNotADirectory, np)
		}
		items = append(items, item{p: np, data: cloneBytes(data)})
		scratch[np] = items[len(items)-1].data
	}
	now := time.Now()
	for _, it := range items {
		m.files[it.p] = it.data
		m.touch(it.p, now)
	}
	return nil
}

// touch records t as the modification time of p and of every ancestor
// directory of p.
func (m *Memory) touch(p string, t time.Time) {
	m.modTimes[p] = t
	for d := path.Dir(p); d != "/"; d = path.Dir(d) {
		m.modTimes[d] = t
	}
}

// normalizePath validates and canonicalizes a path. Valid paths are
// non-empty and absolute, and contain no ".." segments; the result is
// cleaned via path.Clean, so repeated slashes and trailing slashes are
// removed. The root "/" is valid and refers to the always-existing root
// directory.
func normalizePath(p string) (string, error) {
	if p == "" {
		return "", ErrInvalidPath
	}
	if !strings.HasPrefix(p, "/") {
		return "", ErrInvalidPath
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", ErrInvalidPath
		}
	}
	return path.Clean(p), nil
}

// isDirEntry reports whether p exists as a directory: it is either the root
// or the parent of at least one stored file. A stored file at p always
// wins: a path that is a file is never a directory.
func isDirEntry(files map[string][]byte, p string) bool {
	if _, ok := files[p]; ok {
		return false
	}
	if p == "/" {
		return true
	}
	prefix := p + "/"
	for f := range files {
		if strings.HasPrefix(f, prefix) {
			return true
		}
	}
	return false
}

// hasFileAncestor reports whether an ancestor of p exists as a file, which
// would make p unreachable as a directory child.
func hasFileAncestor(files map[string][]byte, p string) bool {
	for d := path.Dir(p); d != "/"; d = path.Dir(d) {
		if _, ok := files[d]; ok {
			return true
		}
	}
	return false
}

// cloneBytes returns a copy of b so stored state never aliases caller data
// and returned data never aliases stored state.
func cloneBytes(b []byte) []byte {
	c := make([]byte, len(b))
	copy(c, b)
	return c
}
