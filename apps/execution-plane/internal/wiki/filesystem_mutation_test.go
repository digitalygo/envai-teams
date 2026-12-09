package wiki

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
)

type stubMutationFS struct {
	*fakesystem.Memory
}

func (s stubMutationFS) WriteWithReceipt(ctx context.Context, p string, data []byte) (fakesystem.MutationReceipt, bool, error) {
	if err := s.Write(ctx, p, data); err != nil {
		return fakesystem.MutationReceipt{}, false, err
	}
	return fakesystem.MutationReceipt{Kind: "created", Path: p, FileID: strings.Repeat("a", 64)}, true, nil
}

func (s stubMutationFS) DeleteFile(_ context.Context, p string) (fakesystem.MutationReceipt, error) {
	return fakesystem.MutationReceipt{Kind: "deleted", Path: p, FileID: strings.Repeat("a", 64)}, nil
}

func TestWikiFilesystemMutationForwardingAndManagedDenial(t *testing.T) {
	ctx := context.Background()
	base := stubMutationFS{Memory: fakesystem.NewMemory("wsp_1")}
	fs := &Filesystem{Legacy: base}
	created, present, err := fs.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("one"))
	if err != nil || !present || created.Kind != "created" {
		t.Fatalf("created = %+v present=%v err=%v", created, present, err)
	}
	if _, _, err := fs.WriteWithReceipt(ctx, "/wiki/page.md", []byte("x")); !errors.Is(err, fakesystem.ErrReadOnly) {
		t.Fatalf("managed write err = %v", err)
	}
	if _, err := fs.DeleteFile(ctx, "/wiki/page.md"); !errors.Is(err, fakesystem.ErrReadOnly) {
		t.Fatalf("managed delete err = %v", err)
	}
	if _, _, err := fs.WriteWithReceipt(ctx, "/", []byte("x")); !errors.Is(err, fakesystem.ErrReadOnly) {
		t.Fatalf("root write err = %v", err)
	}
	if _, err := fs.DeleteFile(ctx, "/"); !errors.Is(err, fakesystem.ErrReadOnly) {
		t.Fatalf("root delete err = %v", err)
	}
	deleted, err := fs.DeleteFile(ctx, "/artifact/a.txt")
	if err != nil || deleted.Kind != "deleted" || deleted.FileID != created.FileID {
		t.Fatalf("deleted = %+v err=%v", deleted, err)
	}
}

type plainLegacy struct {
	fakesystem.Filesystem
}

func TestWikiFilesystemMutationPlainLegacy(t *testing.T) {
	ctx := context.Background()
	fs := &Filesystem{Legacy: plainLegacy{Filesystem: fakesystem.NewMemory("wsp_1")}}
	receipt, present, err := fs.WriteWithReceipt(ctx, "/artifact/a.txt", []byte("x"))
	if err != nil || present || receipt.Kind != "" {
		t.Fatalf("plain write = %+v present=%v err=%v", receipt, present, err)
	}
	if _, err := fs.DeleteFile(ctx, "/artifact/a.txt"); !errors.Is(err, fakesystem.ErrMutationUnsupported) {
		t.Fatalf("plain delete err = %v", err)
	}
	if _, _, err := fs.WriteWithReceipt(ctx, "relative.txt", []byte("x")); !errors.Is(err, fakesystem.ErrInvalidPath) {
		t.Fatalf("invalid write err = %v", err)
	}
	if _, err := fs.DeleteFile(ctx, "relative.txt"); !errors.Is(err, fakesystem.ErrInvalidPath) {
		t.Fatalf("invalid delete err = %v", err)
	}
}
