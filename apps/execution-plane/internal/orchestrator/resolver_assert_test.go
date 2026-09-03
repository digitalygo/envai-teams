package orchestrator

import (
	"testing"
)

// Compile-time assertion of the phase 2b runtime contract: *Store satisfies
// TeamResolver (store.go is not edited; the method sets are verified here).
var _ TeamResolver = (*Store)(nil)

// TestStoreSatisfiesTeamResolver pins the assertion at runtime as well: a
// Store value is a valid TeamResolver.
func TestStoreSatisfiesTeamResolver(t *testing.T) {
	t.Parallel()

	var _ TeamResolver = NewStore(newStoreMock(t))
}
