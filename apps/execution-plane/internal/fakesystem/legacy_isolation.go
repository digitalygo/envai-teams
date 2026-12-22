package fakesystem

import (
	"context"
	"path"
	"strings"
)

type legacyIsolation struct{ base Filesystem }

func NewLegacyIsolation(base Filesystem) Filesystem { return &legacyIsolation{base: base} }
func (f *legacyIsolation) Read(ctx context.Context, p string) ([]byte, error) {
	clean, err := normalizePath(p)
	if err != nil {
		return nil, err
	}
	if isWorkspaceWikiPath(clean) {
		return nil, ErrReadOnly
	}
	return f.base.Read(ctx, clean)
}
func (f *legacyIsolation) Write(ctx context.Context, p string, data []byte) error {
	clean, err := normalizePath(p)
	if err != nil {
		return err
	}
	if isWorkspaceWikiPath(clean) {
		return ErrReadOnly
	}
	return f.base.Write(ctx, clean, data)
}
func (f *legacyIsolation) Stat(ctx context.Context, p string) (FileInfo, error) {
	clean, err := normalizePath(p)
	if err != nil {
		return FileInfo{}, err
	}
	if isWorkspaceWikiPath(clean) {
		return FileInfo{}, ErrReadOnly
	}
	return f.base.Stat(ctx, clean)
}
func (f *legacyIsolation) WriteWithReceipt(ctx context.Context, p string, data []byte) (MutationReceipt, bool, error) {
	clean, err := normalizePath(p)
	if err != nil {
		return MutationReceipt{}, false, err
	}
	if isWorkspaceWikiPath(clean) {
		return MutationReceipt{}, false, ErrReadOnly
	}
	mutating, ok := f.base.(MutationFilesystem)
	if !ok {
		if err := f.base.Write(ctx, clean, data); err != nil {
			return MutationReceipt{}, false, err
		}
		return MutationReceipt{}, false, nil
	}
	return mutating.WriteWithReceipt(ctx, clean, data)
}
func (f *legacyIsolation) DeleteFile(ctx context.Context, p string) (MutationReceipt, error) {
	clean, err := normalizePath(p)
	if err != nil {
		return MutationReceipt{}, err
	}
	if isWorkspaceWikiPath(clean) {
		return MutationReceipt{}, ErrReadOnly
	}
	mutating, ok := f.base.(MutationFilesystem)
	if !ok {
		return MutationReceipt{}, ErrMutationUnsupported
	}
	return mutating.DeleteFile(ctx, clean)
}
func (f *legacyIsolation) List(ctx context.Context, p string) ([]Entry, error) {
	clean, err := normalizePath(p)
	if err != nil {
		return nil, err
	}
	if isWorkspaceWikiPath(clean) {
		return nil, ErrReadOnly
	}
	entries, err := f.base.List(ctx, clean)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if !isWorkspaceWikiPath(path.Join(clean, entry.Name)) {
			out = append(out, entry)
		}
	}
	return out, nil
}
func (f *legacyIsolation) EnsureWorkspace(ctx context.Context) error {
	return f.base.EnsureWorkspace(ctx)
}

func isWorkspaceWikiPath(path string) bool {
	return path == WikiDir || strings.HasPrefix(path, WikiDir+"/")
}
