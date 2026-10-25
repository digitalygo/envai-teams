package fakesystem

import (
	"context"
	"testing"
)

func TestLegacyIsolationIsIndependentOfWikiEnableFlag(t *testing.T) {
	ctx := context.Background()
	memory := NewMemory("workspace")
	for _, p := range []string{"/wiki/raw/a.md", "/wiki/inbox/a.md", "/wiki/outbox/a.md", "/wiki/artifacts/a.md", "/wiki/ordinary.md"} {
		if err := memory.Write(ctx, p, []byte("fixture")); err != nil {
			t.Fatal(err)
		}
	}
	fs := NewLegacyIsolation(memory)
	if err := fs.EnsureWorkspace(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/wiki/raw/a.md", "/wiki/inbox/a.md", "/wiki/outbox/a.md", "/wiki/artifacts/a.md"} {
		if _, err := fs.Read(ctx, p); err != ErrReadOnly {
			t.Fatal(p, err)
		}
		if err := fs.Write(ctx, p, []byte("x")); err != ErrReadOnly {
			t.Fatal(err)
		}
		if _, err := fs.Stat(ctx, p); err != ErrReadOnly {
			t.Fatal(err)
		}
		if _, err := fs.List(ctx, p); err != ErrReadOnly {
			t.Fatal(err)
		}
	}
	entries, err := fs.List(ctx, "/wiki")
	if err != nil || len(entries) != 1 || entries[0].Name != "ordinary.md" {
		t.Fatal(entries, err)
	}
	if data, err := fs.Read(ctx, "/wiki/ordinary.md"); err != nil || string(data) != "fixture" {
		t.Fatal(err)
	}
	if err := fs.Write(ctx, "/wiki/ordinary.md", []byte("new")); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(ctx, "/wiki/ordinary.md"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../x", "/wiki/../raw"} {
		if _, err := fs.Read(ctx, p); err != ErrInvalidPath {
			t.Fatal(err)
		}
		if err := fs.Write(ctx, p, nil); err != ErrInvalidPath {
			t.Fatal(err)
		}
		if _, err := fs.List(ctx, p); err != ErrInvalidPath {
			t.Fatal(err)
		}
		if _, err := fs.Stat(ctx, p); err != ErrInvalidPath {
			t.Fatal(err)
		}
	}
	if _, err := fs.List(ctx, "/missing"); err != ErrNotFound {
		t.Fatal(err)
	}
}
