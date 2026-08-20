package orchestrator

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"
)

const (
	completionIDPrefix = "cmpl_"
	eventIDPrefix      = "evt_"
	instanceIDPrefix   = "ag_"
	turnIDPrefix       = "turn_"
	callIDPrefix       = "call_"
)

var validCompletionID = regexp.MustCompile(`^cmpl_[A-Za-z0-9_\-]{1,64}$`)

func NewCompletionID() string {
	return completionIDPrefix + newULID()
}

func NewEventID() string {
	return eventIDPrefix + newULID()
}

// NewInstanceID returns a fresh orchestrator instance id: one per agent
// instance of a run (the root orchestrator and every subagent).
func NewInstanceID() string {
	return instanceIDPrefix + newULID()
}

// NewTurnID returns a fresh turn id for one run of the orchestrator.
func NewTurnID() string {
	return turnIDPrefix + newULID()
}

// NewCallID returns a fresh tool call id for one agent.tool.start/
// agent.tool.complete pair.
func NewCallID() string {
	return callIDPrefix + newULID()
}

func ValidCompletionID(id string) bool {
	return validCompletionID.MatchString(id)
}

// randomHexID is the pre-ULID id generator: the hex encoding of the current
// time in nanoseconds. It is kept only as the fallback of newULID.
func randomHexID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
	}
	return hex.EncodeToString(b)
}
