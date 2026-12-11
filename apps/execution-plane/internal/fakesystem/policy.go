package fakesystem

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrPermissionDenied is returned by KnowledgePolicy when a write is not
// authorized for the actor.
var ErrPermissionDenied = errors.New("fakesystem: permission denied")

// Roles understood by KnowledgePolicy.
const (
	// RoleOrchestrator is the leading agent of a team run.
	RoleOrchestrator = "orchestrator"
	// RoleWikiUpdater is the asynchronous wiki maintenance agent.
	RoleWikiUpdater = "wiki_updater"
)

// Actor describes the knowledge-write capabilities of a runtime agent.
type Actor struct {
	// Role is the agent role ("orchestrator", "wiki_updater", or any
	// member role).
	Role string
	// CanWriteKnowledge grants write access to /skills.
	CanWriteKnowledge bool
}

// KnowledgePolicy implements the M7 write policy for workspace knowledge:
//
//   - /skills/** is writable only by actors with CanWriteKnowledge;
//   - /wiki/** is writable by the wiki_updater, and by the orchestrator
//     only for generated summaries, never for /wiki/index* or /wiki/log*
//     (managed exclusively by the wiki_updater);
//   - /MEMORY.md is writable by every actor;
//   - any other path is denied, failing closed on the canonical layout.
type KnowledgePolicy struct {
	// ReservedWikiPrefixes lists wiki paths never writable under the
	// orchestrator summary allowance. Empty uses the defaults
	// /wiki/index and /wiki/log.
	ReservedWikiPrefixes []string
}

var defaultReservedWikiPrefixes = []string{WikiDir + "/index", WikiDir + "/log"}

// AuthorizeWrite reports whether actor may write path. It returns nil when
// the write is allowed, ErrPermissionDenied with a clear message when it
// is not, and ErrInvalidPath when path is not a valid canonical path.
func (p *KnowledgePolicy) AuthorizeWrite(actor Actor, path string) error {
	np, err := normalizePath(path)
	if err != nil {
		return err
	}
	switch {
	case strings.HasPrefix(np, ArtifactDir+"/"):
		return nil
	case np == MemoryPath:
		return nil
	case np == WikiDir || strings.HasPrefix(np, WikiDir+"/"):
		return p.authorizeWikiWrite(actor, np)
	case np == SkillsDir || strings.HasPrefix(np, SkillsDir+"/"):
		if actor.CanWriteKnowledge {
			return nil
		}
		return fmt.Errorf("%w: writing skills requires an actor with CanWriteKnowledge", ErrPermissionDenied)
	default:
		return fmt.Errorf("%w: %q is outside the canonical knowledge layout", ErrPermissionDenied, np)
	}
}

func (p *KnowledgePolicy) authorizeWikiWrite(actor Actor, np string) error {
	switch actor.Role {
	case RoleWikiUpdater:
		return nil
	case RoleOrchestrator:
		for _, reserved := range p.reservedWikiPrefixes() {
			if strings.HasPrefix(np, reserved) {
				return fmt.Errorf("%w: orchestrator may not write %q, reserved for the wiki_updater", ErrPermissionDenied, np)
			}
		}
		return nil
	default:
		return fmt.Errorf("%w: only the wiki_updater, or the orchestrator for summaries, may write the wiki", ErrPermissionDenied)
	}
}

func (p *KnowledgePolicy) reservedWikiPrefixes() []string {
	if len(p.ReservedWikiPrefixes) > 0 {
		return p.ReservedWikiPrefixes
	}
	return defaultReservedWikiPrefixes
}

// PolicyFS wraps a Filesystem with a fixed Actor and applies the M7
// knowledge policy to Write; read operations pass through unchanged. It
// fails closed: a denied write never reaches the underlying filesystem.
type PolicyFS struct {
	fs     Filesystem
	actor  Actor
	policy *KnowledgePolicy
}

var _ Filesystem = (*PolicyFS)(nil)

func NewPolicyFS(fs Filesystem, actor Actor) *PolicyFS {
	return &PolicyFS{fs: fs, actor: actor, policy: &KnowledgePolicy{}}
}

func (w *PolicyFS) Read(ctx context.Context, p string) ([]byte, error) {
	return w.fs.Read(ctx, p)
}

// Write authorizes the write before reaching the underlying filesystem.
func (w *PolicyFS) Write(ctx context.Context, p string, data []byte) error {
	if err := w.policy.AuthorizeWrite(w.actor, p); err != nil {
		return err
	}
	return w.fs.Write(ctx, p, data)
}

func (w *PolicyFS) WriteWithReceipt(ctx context.Context, p string, data []byte) (MutationReceipt, bool, error) {
	if err := w.policy.AuthorizeWrite(w.actor, p); err != nil {
		return MutationReceipt{}, false, err
	}
	mutating, ok := w.fs.(MutationFilesystem)
	if !ok {
		if err := w.fs.Write(ctx, p, data); err != nil {
			return MutationReceipt{}, false, err
		}
		return MutationReceipt{}, false, nil
	}
	return mutating.WriteWithReceipt(ctx, p, data)
}

func (w *PolicyFS) DeleteFile(ctx context.Context, p string) (MutationReceipt, error) {
	if err := w.policy.AuthorizeWrite(w.actor, p); err != nil {
		return MutationReceipt{}, err
	}
	mutating, ok := w.fs.(MutationFilesystem)
	if !ok {
		return MutationReceipt{}, ErrMutationUnsupported
	}
	return mutating.DeleteFile(ctx, p)
}

func (w *PolicyFS) List(ctx context.Context, dir string) ([]Entry, error) {
	return w.fs.List(ctx, dir)
}

func (w *PolicyFS) Stat(ctx context.Context, p string) (FileInfo, error) {
	return w.fs.Stat(ctx, p)
}

// EnsureWorkspace forwards provisioning to the wrapped filesystem. The
// policy only governs writes to knowledge paths, so workspace bootstrap is
// always allowed.
func (w *PolicyFS) EnsureWorkspace(ctx context.Context) error {
	return w.fs.EnsureWorkspace(ctx)
}
