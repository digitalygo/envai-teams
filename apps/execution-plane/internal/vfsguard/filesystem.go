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

var _ fakesystem.MutationFilesystem = (*Filesystem)(nil)

var _ fakesystem.WorkspaceFileRemover = (*Filesystem)(nil)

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

func (f *Filesystem) WriteWithReceipt(ctx context.Context, path string, data []byte) (fakesystem.MutationReceipt, bool, error) {
	var receipt fakesystem.MutationReceipt
	var present bool
	err := f.locked(ctx, func(ctx context.Context) error {
		mutating, ok := f.fs.(fakesystem.MutationFilesystem)
		if !ok {
			return f.fs.Write(ctx, path, data)
		}
		var err error
		receipt, present, err = mutating.WriteWithReceipt(ctx, path, data)
		return err
	})
	return receipt, present, err
}

func (f *Filesystem) DeleteFile(ctx context.Context, path string) (fakesystem.MutationReceipt, error) {
	var receipt fakesystem.MutationReceipt
	err := f.locked(ctx, func(ctx context.Context) error {
		mutating, ok := f.fs.(fakesystem.MutationFilesystem)
		if !ok {
			return fakesystem.ErrMutationUnsupported
		}
		var err error
		receipt, err = mutating.DeleteFile(ctx, path)
		return err
	})
	return receipt, err
}

func (f *Filesystem) RemoveWorkspaceFile(ctx context.Context, path string) error {
	return f.locked(ctx, func(ctx context.Context) error {
		return fakesystem.RemoveWorkspaceFile(ctx, f.fs, path)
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
