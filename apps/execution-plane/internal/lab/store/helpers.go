package store

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

func nowNano() int64 { return time.Now().UnixNano() }
func fromNano(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}
func nanoPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	n := t.UnixNano()
	return &n
}
func hashOf(content []byte) string {
	h := sha256.Sum256(content)
	return hex.EncodeToString(h[:])
}
func isConstraint(err error) bool {
	// Modernc uses *sqlite.Error with code 2067 (SQLITE_CONSTRAINT_UNIQUE) or 19.
	type codeErr interface{ Code() int }
	if ce, ok := err.(codeErr); ok && ce.Code() == 2067 {
		return true
	}
	return false
}
