package fakesystem

import (
	"context"
	"testing"
)

func TestArtifactNamespacePolicy(t *testing.T) {
	fs := NewMemory("ws")
	scoped := NewPolicyFS(fs, Actor{})
	for _, p := range []string{"/artifact/report.md", "/artifact/nested/output.txt"} {
		if err := scoped.Write(context.Background(), p, []byte("artifact")); err != nil {
			t.Fatal(err)
		}
		if _, err := scoped.Stat(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"/artifact", "/artifacts/report.md", "/artifact/../outside"} {
		if err := scoped.Write(context.Background(), p, []byte("denied")); err == nil {
			t.Fatal(p)
		}
	}
}
