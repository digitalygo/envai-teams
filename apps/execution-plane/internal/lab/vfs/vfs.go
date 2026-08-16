// Package vfs implements canonicalization and validation of virtual paths used
// by the lab's file tools. Virtual paths are scoped to a session and never touch
// the host filesystem: the vfs package only defines the grammar they must obey.
package vfs

import (
	"errors"
	"strings"
)

// MaxPathLength is the maximum allowed length of a canonical virtual path,
// including the leading slash.
const MaxPathLength = 1024

// Sentinel errors returned by Canonicalize.
var (
	ErrEmptyPath     = errors.New("vfs: empty path")
	ErrRelativePath  = errors.New("vfs: path must be absolute")
	ErrTraversal     = errors.New("vfs: path traversal not allowed")
	ErrRedundant     = errors.New("vfs: redundant path component")
	ErrTrailingSlash = errors.New("vfs: trailing slash not allowed")
	ErrNulByte       = errors.New("vfs: nul byte in path")
	ErrPathTooLong   = errors.New("vfs: path too long")
)

// Canonicalize validates path and returns its canonical form. For the lab, the
// canonical form of a valid virtual path is the path itself (identity), because
// the grammar rejects every form that would require normalization. It rejects
// empty, relative, non-canonical, traversal, trailing-slash and over-long paths.
func Canonicalize(path string) (string, error) {
	if path == "" {
		return "", ErrEmptyPath
	}
	if strings.ContainsRune(path, '\x00') {
		return "", ErrNulByte
	}
	if !strings.HasPrefix(path, "/") {
		return "", ErrRelativePath
	}
	if len(path) > MaxPathLength {
		return "", ErrPathTooLong
	}
	if strings.HasSuffix(path, "/") {
		return "", ErrTrailingSlash
	}
	// Split on "/"; the first element is empty because of the leading slash.
	parts := strings.Split(path, "/")[1:]
	for _, p := range parts {
		switch p {
		case "":
			return "", ErrRedundant
		case ".":
			return "", ErrRedundant
		case "..":
			return "", ErrTraversal
		}
	}
	return path, nil
}
