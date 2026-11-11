package vfsguard

import (
	"context"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

type Filesystem struct {
	fs          fakesystem.Filesystem
	locker      Locker
	projectID   string
	workspaceID string
}

var _ fakesystem.Filesystem = (*Filesystem)(nil)

func NewFilesystem(fs fakesystem.Filesystem, locker Locker, projectID, workspaceID string) *Filesystem {
	return &Filesystem{fs: fs, locker: locker, projectID: projectID, workspaceID: workspaceID}
}

func (f *Filesystem) Read(ctx context.Context, path string) ([]byte, error) {
	return f.fs.Read(ctx, path)
}

func (f *Filesystem) Write(ctx context.Context, path string, data []byte) error {
	return f.locked(ctx, func(ctx context.Context) error {
		return f.fs.Write(ctx, path, data)
	})
}

func (f *Filesystem) List(ctx context.Context, dir string) ([]fakesystem.Entry, error) {
	return f.fs.List(ctx, dir)
}

func (f *Filesystem) Stat(ctx context.Context, path string) (fakesystem.FileInfo, error) {
	return f.fs.Stat(ctx, path)
}

func (f *Filesystem) EnsureWorkspace(ctx context.Context) error {
	return f.locked(ctx, func(ctx context.Context) error {
		return f.fs.EnsureWorkspace(ctx)
	})
}

func (f *Filesystem) locked(ctx context.Context, mutate func(context.Context) error) error {
	if f.locker == nil {
		return mutate(ctx)
	}
	return f.locker.Shared(ctx, f.projectID, f.workspaceID, mutate)
}
