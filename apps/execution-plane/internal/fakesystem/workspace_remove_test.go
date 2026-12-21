package fakesystem

import (
	"context"
	"errors"
	"testing"
)

func TestRemoteWorkspaceFileRemovalUsesScopedReceipt(t *testing.T) {
	ctx := context.Background()
	producer := newMutationFakeProducer()
	remote := mutationRemote(t, producer)
	file := "/skills/example/SKILL.md"
	if err := remote.Write(ctx, file, []byte("---\ndescription: Used in the removal test.\n---\nexample")); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"/skills", "/", "/artifact/skip", "/wiki/raw/skip", "/skills/../../workspaces/other/skip", "relative", "/skills/bad\\name"} {
		if err := remote.RemoveWorkspaceFile(ctx, invalid); err == nil {
			t.Errorf("deleted forbidden path %q", invalid)
		}
	}
	if producer.rmCalls != 0 {
		t.Fatalf("invalid requests reached producer: %d", producer.rmCalls)
	}
	if err := remote.RemoveWorkspaceFile(ctx, file); err != nil {
		t.Fatal(err)
	}
	if _, err := remote.Read(ctx, file); !errors.Is(err, ErrNotFound) {
		t.Fatalf("file still present: %v", err)
	}
	if err := remote.RemoveWorkspaceFile(ctx, file); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing file error: %v", err)
	}
	if err := remote.Write(ctx, file, []byte("---\ndescription: Used in the removal test.\n---\nexample")); err != nil {
		t.Fatal(err)
	}
	producer.mode = "badpath"
	if err := remote.RemoveWorkspaceFile(ctx, file); !errors.Is(err, ErrInvalidMutationReceipt) {
		t.Fatalf("invalid receipt error: %v", err)
	}
	if producer.rmCalls != 3 {
		t.Fatalf("rm calls = %d, want three attempts without fallback", producer.rmCalls)
	}
}

func TestWorkspaceRemovalGuardsThroughPolicy(t *testing.T) {
	ctx := context.Background()
	memory := NewMemory("wsp_policy_delete")
	file := "/skills/keep.md"
	if err := memory.Write(ctx, file, []byte("keep")); err != nil {
		t.Fatal(err)
	}
	denied := NewPolicyFS(memory, Actor{})
	if err := denied.RemoveWorkspaceFile(ctx, file); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("unprivileged removal: %v", err)
	}
	allowed := NewPolicyFS(memory, Actor{CanWriteKnowledge: true})
	if err := allowed.RemoveWorkspaceFile(ctx, file); err != nil {
		t.Fatal(err)
	}
	if err := allowed.RemoveWorkspaceFile(ctx, file); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second removal: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := memory.RemoveWorkspaceFile(cancelled, file); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled removal: %v", err)
	}
}
