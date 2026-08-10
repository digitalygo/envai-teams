package vfs

import (
	"errors"
	"strings"
	"testing"
)

// vfs_test defines the intended path canonicalization contract (TDD RED).
// The implementation must reject traversal, empty, non-absolute and non-canonical
// virtual paths before any storage operation.

func TestCanonicalizeAcceptsValid(t *testing.T) {
	cases := []string{
		"/a.txt",
		"/a/b/c.txt",
		"/r1/parent_note.txt",
		"/sessions/x/file",
	}
	for _, in := range cases {
		got, err := Canonicalize(in)
		if err != nil {
			t.Errorf("Canonicalize(%q) error: %v", in, err)
			continue
		}
		if got != in {
			t.Errorf("Canonicalize(%q) = %q, want identity", in, got)
		}
	}
}

func TestCanonicalizeRejectsInvalid(t *testing.T) {
	cases := []struct {
		in  string
		err error
	}{
		{"", ErrEmptyPath},
		{"a.txt", ErrRelativePath},
		{"a/b.txt", ErrRelativePath},
		{"/..", ErrTraversal},
		{"/a/../b", ErrTraversal},
		{"/a/..", ErrTraversal},
		{"/a/./b", ErrRedundant},
		{"/a//b", ErrRedundant},
		{"//a", ErrRedundant},
		{"/a/", ErrTrailingSlash},
		{"/a/b/", ErrTrailingSlash},
		{"/a\x00b", ErrNulByte},
	}
	for _, c := range cases {
		if _, err := Canonicalize(c.in); !errors.Is(err, c.err) {
			t.Errorf("Canonicalize(%q) = %v, want %v", c.in, err, c.err)
		}
	}
}

func TestCanonicalizeRejectsOversize(t *testing.T) {
	in := "/" + strings.Repeat("x", MaxPathLength) + ".txt"
	if _, err := Canonicalize(in); !errors.Is(err, ErrPathTooLong) {
		t.Errorf("Canonicalize(oversize) = %v, want ErrPathTooLong", err)
	}
}

func TestCanonicalizeBoundaryLength(t *testing.T) {
	in := "/" + strings.Repeat("x", MaxPathLength-1)
	if _, err := Canonicalize(in); err != nil {
		t.Errorf("Canonicalize(boundary length) error: %v", err)
	}
}
