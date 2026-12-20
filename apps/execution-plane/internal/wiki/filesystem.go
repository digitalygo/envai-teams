package wiki

import (
	"context"
	"path"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

type Filesystem struct {
	Legacy  fakesystem.Filesystem
	Service *Service
	Actor   Actor
}

func checkedPath(p string) (string, error) {
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
		return "", fakesystem.ErrInvalidPath
	}
	for _, component := range strings.Split(p, "/") {
		if component == ".." {
			return "", fakesystem.ErrInvalidPath
		}
	}
	return path.Clean(p), nil
}
func managedWikiPath(p string) bool { return p == "/wiki" || strings.HasPrefix(p, "/wiki/") }
func (f *Filesystem) Read(ctx context.Context, p string) ([]byte, error) {
	clean, err := checkedPath(p)
	if err != nil {
		return nil, err
	}
	if !managedWikiPath(clean) {
		return f.Legacy.Read(ctx, clean)
	}
	relative := strings.TrimPrefix(clean, "/wiki/")
	if strings.HasPrefix(relative, "artifacts/") {
		var artifact Artifact
		if err = f.Service.Domain.Call(ctx, f.Actor, "resolve_artifact", map[string]any{"path": relative}, &artifact); err != nil {
			return nil, err
		}
		fs, err := f.Service.Filesystem(f.Actor)
		if err != nil {
			return nil, err
		}
		document, err := fs.ReadAll(ctx, artifact.Handle)
		if err != nil {
			return nil, err
		}
		return []byte(document.Content), nil
	}
	document, err := f.Service.ReadSource(ctx, f.Actor, map[string]any{"path": relative})
	if err != nil {
		return nil, err
	}
	return []byte(document.Content), nil
}
func (f *Filesystem) Write(ctx context.Context, p string, data []byte) error {
	clean, err := checkedPath(p)
	if err != nil {
		return err
	}
	if managedWikiPath(clean) || clean == "/" {
		return fakesystem.ErrReadOnly
	}
	return f.Legacy.Write(ctx, clean, data)
}
func (f *Filesystem) WriteWithReceipt(ctx context.Context, p string, data []byte) (fakesystem.MutationReceipt, bool, error) {
	clean, err := checkedPath(p)
	if err != nil {
		return fakesystem.MutationReceipt{}, false, err
	}
	if managedWikiPath(clean) || clean == "/" {
		return fakesystem.MutationReceipt{}, false, fakesystem.ErrReadOnly
	}
	mutating, ok := f.Legacy.(fakesystem.MutationFilesystem)
	if !ok {
		if err := f.Legacy.Write(ctx, clean, data); err != nil {
			return fakesystem.MutationReceipt{}, false, err
		}
		return fakesystem.MutationReceipt{}, false, nil
	}
	return mutating.WriteWithReceipt(ctx, clean, data)
}
func (f *Filesystem) DeleteFile(ctx context.Context, p string) (fakesystem.MutationReceipt, error) {
	clean, err := checkedPath(p)
	if err != nil {
		return fakesystem.MutationReceipt{}, err
	}
	if managedWikiPath(clean) || clean == "/" {
		return fakesystem.MutationReceipt{}, fakesystem.ErrReadOnly
	}
	mutating, ok := f.Legacy.(fakesystem.MutationFilesystem)
	if !ok {
		return fakesystem.MutationReceipt{}, fakesystem.ErrMutationUnsupported
	}
	return mutating.DeleteFile(ctx, clean)
}
func (f *Filesystem) List(ctx context.Context, p string) ([]fakesystem.Entry, error) {
	clean, err := checkedPath(p)
	if err != nil {
		return nil, err
	}
	if managedWikiPath(clean) {
		return nil, &DomainError{Code: "use_catalog", Message: "use deterministic wiki catalog and artifact inventory tools"}
	}
	entries, err := f.Legacy.List(ctx, clean)
	if err != nil {
		return nil, err
	}
	if clean == "/" {
		safe := entries[:0]
		for _, entry := range entries {
			if strings.TrimSuffix(entry.Name, "/") != "wiki" {
				safe = append(safe, entry)
			}
		}
		entries = safe
	}
	return entries, nil
}
func (f *Filesystem) Stat(ctx context.Context, p string) (fakesystem.FileInfo, error) {
	clean, err := checkedPath(p)
	if err != nil {
		return fakesystem.FileInfo{}, err
	}
	if !managedWikiPath(clean) {
		return f.Legacy.Stat(ctx, clean)
	}
	data, err := f.Read(ctx, clean)
	if err != nil {
		return fakesystem.FileInfo{}, err
	}
	return fakesystem.FileInfo{Path: clean, Size: int64(len(data))}, nil
}
func (f *Filesystem) EnsureWorkspace(ctx context.Context) error { return f.Legacy.EnsureWorkspace(ctx) }

func (f *Filesystem) RemoveWorkspaceFile(ctx context.Context, p string) error {
	clean, err := checkedPath(p)
	if err != nil {
		return err
	}
	if clean == "/" || managedWikiPath(clean) {
		return fakesystem.ErrReadOnly
	}
	return fakesystem.RemoveWorkspaceFile(ctx, f.Legacy, clean)
}
