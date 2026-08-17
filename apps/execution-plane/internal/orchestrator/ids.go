package orchestrator

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"
)

// ID prefixes used by the runtime loop. Generated ids are bounded and
// constrained to a safe character set so they can never smuggle XML attribute
// breaks or control characters into delimited wrappers.
const (
	completionIDPrefix = "cmpl_"
	eventIDPrefix      = "evt_"
)

// validCompletionID is the canonical shape accepted for completion
// identifiers: the cmpl_ prefix followed by a bounded, safe suffix.
var validCompletionID = regexp.MustCompile(`^cmpl_[A-Za-z0-9_\-]{1,64}$`)

// NewCompletionID returns a random, bounded, unique completion id of the form
// cmpl_<hex> (12 random bytes).
func NewCompletionID() string {
	return completionIDPrefix + randomHexID()
}

// NewEventID returns a random, bounded, unique event id of the form
// evt_<hex> (12 random bytes).
func NewEventID() string {
	return eventIDPrefix + randomHexID()
}

// ValidCompletionID reports whether id is a canonical completion identifier.
func ValidCompletionID(id string) bool {
	return validCompletionID.MatchString(id)
}

// randomHexID returns 24 hex characters read from crypto/rand. On the
// practically unreachable rand failure it falls back to a nanosecond-timestamp
// encoding that still yields a bounded, valid id suffix.
func randomHexID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
	}
	return hex.EncodeToString(b)
}
