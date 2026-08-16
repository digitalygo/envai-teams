package lab

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"
)

// ID prefixes and canonical shapes used across the lab. IDs are bounded in
// length and constrained to a safe character set so they can never smuggle XML
// attribute breaks or control characters into delimited wrappers.
const (
	taskIDPrefix = "task_"
	// maxIDLen bounds every generated/validated lab identifier.
	maxIDLen = 96
)

// validSessionID is the canonical shape accepted for session identifiers. The
// lab allows a session id equal to the provided chat_id for test-contract
// compatibility, plus the standard lab-generated shapes.
var validSessionID = regexp.MustCompile(`^[A-Za-z0-9_\-.:/=+]{1,96}$`)

// validTaskID is the canonical shape accepted for task identifiers. Only
// lab-generated task_* ids are accepted for lookup/cancel/update operations; a
// foreign string is rejected rather than used to probe the store.
var validTaskID = regexp.MustCompile(`^task_[A-Za-z0-9_\-]{1,80}$`)

// newTaskID returns a random, bounded, unique task id of the form task_<hex>.
func newTaskID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		// Practically unreachable fallback: a nanosecond-timestamp suffix still
		// yields a bounded, valid task id.
		return taskIDPrefix + hex.EncodeToString([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
	}
	return taskIDPrefix + hex.EncodeToString(b)
}
