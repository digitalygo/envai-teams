package fakesystem

import (
	"context"
	"strings"
	"time"
)

type WorkspaceFileRemover interface {
	RemoveWorkspaceFile(context.Context, string) error
}

func RemoveWorkspaceFile(ctx context.Context, fs Filesystem, p string) error {
	remover, ok := fs.(WorkspaceFileRemover)
	if !ok {
		return ErrMutationUnsupported
	}
	return remover.RemoveWorkspaceFile(ctx, p)
}

func workspaceRemovalPath(p string) (string, error) {
	clean, err := normalizePath(p)
	if err != nil || strings.ContainsAny(p, "\\\x00\r\n") {
		return "", ErrInvalidPath
	}
	if clean == "/" || clean == SkillsDir || clean == WikiDir || clean == ArtifactDir || IsManagedNamespace(clean) {
		return "", ErrReadOnly
	}
	if IsArtifactDescendant(clean) {
		return "", ErrInvalidPath
	}
	return clean, nil
}

func (m *Memory) RemoveWorkspaceFile(ctx context.Context, p string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := workspaceRemovalPath(p)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.files[clean]; !exists {
		if isDirEntry(m.files, clean) {
			return ErrNotADirectory
		}
		return ErrNotFound
	}
	delete(m.files, clean)
	m.touch(clean, time.Now())
	delete(m.modTimes, clean)
	return nil
}

func (r *Remote) RemoveWorkspaceFile(ctx context.Context, p string) error {
	clean, err := workspaceRemovalPath(p)
	if err != nil {
		return err
	}
	_, remote, err := r.mapPath(clean)
	if err != nil {
		return err
	}
	wire, err := r.doMutationCommand(ctx, commandRmFile, vfsReadRequest{Path: remote})
	if err != nil {
		return err
	}
	_, err = checkedMutation(wire, remote, "deleted")
	return err
}

func (f *ProjectSkillsFilesystem) RemoveWorkspaceFile(ctx context.Context, p string) error {
	clean, err := workspaceRemovalPath(p)
	if err != nil {
		return err
	}
	if f.protectedProjectPath(clean) {
		return ErrReadOnly
	}
	return RemoveWorkspaceFile(ctx, f.base, clean)
}

func (f *legacyIsolation) RemoveWorkspaceFile(ctx context.Context, p string) error {
	clean, err := workspaceRemovalPath(p)
	if err != nil {
		return err
	}
	return RemoveWorkspaceFile(ctx, f.base, clean)
}

func (w *PolicyFS) RemoveWorkspaceFile(ctx context.Context, p string) error {
	if err := w.policy.AuthorizeWrite(w.actor, p); err != nil {
		return err
	}
	return RemoveWorkspaceFile(ctx, w.fs, p)
}
