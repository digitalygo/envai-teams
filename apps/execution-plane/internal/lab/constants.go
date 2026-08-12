package lab

import "errors"

// Session lifecycle statuses persisted in the sessions table.
const (
	sessionActive    = "active"
	sessionCompleted = "completed"
)

// supportedSubagentTypes is the allow-list of subagent types the lab can run. The
// map structure supports additional configurable team-agent types beyond the
// currently defined "general".
var supportedSubagentTypes = map[string]bool{"general": true}

// errTaskCancelled is returned by a child loop when its context is cancelled so
// the caller distinguishes cancellation from failure (no false completed).
var errTaskCancelled = errors.New("task cancelled")

// maxParentIterations / maxChildIterations bound the two LLM loops so a runaway
// tool loop can never spin unboundedly against the provider.
const (
	maxParentIterations = 20
	maxChildIterations  = 20
	// maxContextMessages bounds the number of messages retained in a loop's
	// context to keep requests bounded.
	maxContextMessages = 48
)
