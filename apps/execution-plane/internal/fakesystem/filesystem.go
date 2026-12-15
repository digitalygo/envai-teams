package fakesystem

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// Sentinel errors returned by Filesystem implementations. Compare with
// errors.Is; implementations never wrap them with additional context.
var (
	// ErrNotFound is returned when a path does not exist.
	ErrNotFound = errors.New("fakesystem: not found")

	// ErrNotADirectory is returned when a path exists but is not a
	// directory, or when a write targets an existing directory or a path
	// whose ancestor is a file.
	ErrNotADirectory = errors.New("fakesystem: not a directory")

	// ErrInvalidPath is returned when a path is empty, relative, or
	// contains ".." traversal segments.
	ErrInvalidPath = errors.New("fakesystem: invalid path")

	// ErrReadOnly is returned by read-only adapters and wrappers when a
	// write is attempted. No read-only wrapper ships in M5; the sentinel
	// is reserved for milestone M7.
	ErrReadOnly = errors.New("fakesystem: read-only")

	ErrInvalidMutationReceipt = errors.New("fakesystem: invalid mutation receipt")

	ErrMutationUnsupported = errors.New("fakesystem: mutation unsupported")
)

// Canonical layout of the workspace fake filesystem. The workspace state
// (wiki, skills, memory) lives at these fixed paths; adapters are free to
// hold additional files, but agents rely on this layout.
const (
	// WikiDir is the canonical directory for workspace wiki files.
	WikiDir     = "/wiki"
	ArtifactDir = "/artifact"

	// SkillsDir is the canonical directory for workspace skill files.
	SkillsDir = "/skills"

	// MemoryPath is the canonical path of the workspace MEMORY.md file.
	MemoryPath = "/MEMORY.md"
)

// Entry is a single entry of a directory listing. Directories report Size
// as zero.
type Entry struct {
	Name  string
	IsDir bool
	Size  int64
}

// FileInfo describes a file or directory at a normalized path.
type FileInfo struct {
	Path       string
	Size       int64
	ModifiedAt time.Time
	IsDir      bool
}

// Filesystem is the workspace-scoped contract used by runtime agents to
// access workspace state (wiki, skills, MEMORY.md) as file operations.
// Implementations must be safe for concurrent use and must return the
// package sentinel errors. The context is accepted on every method for
// cancellation; in-memory implementations may ignore it.
type Filesystem interface {
	// Read returns a copy of the content of the file at path.
	Read(ctx context.Context, path string) ([]byte, error)

	// Write creates or overwrites the file at path, creating parent
	// directories implicitly.
	Write(ctx context.Context, path string, data []byte) error

	// List returns the entries of the directory at dir, sorted by name.
	List(ctx context.Context, dir string) ([]Entry, error)

	// Stat returns information about the file or directory at path.
	Stat(ctx context.Context, path string) (FileInfo, error)

	// EnsureWorkspace provisions the canonical workspace layout on the
	// backing store: the workspace root plus WikiDir and SkillsDir. It is
	// idempotent and must return nil when the layout already exists.
	// In-memory adapters have no external state to provision and may
	// return nil unconditionally.
	EnsureWorkspace(ctx context.Context) error
}

type MutationReceipt struct {
	Kind   string
	Path   string
	FileID string
}

type MutationFilesystem interface {
	WriteWithReceipt(ctx context.Context, path string, data []byte) (MutationReceipt, bool, error)
	DeleteFile(ctx context.Context, path string) (MutationReceipt, error)
}

func ValidFileIdentity(id string) bool {
	if len(id) != 64 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func IsArtifactDescendant(p string) bool {
	if !strings.HasPrefix(p, "/artifact/") || strings.ContainsAny(p, "\\\x00\r\n") {
		return false
	}
	np, err := normalizePath(p)
	if err != nil {
		return false
	}
	return strings.HasPrefix(np, "/artifact/")
}
