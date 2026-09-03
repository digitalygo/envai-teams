package subagent

import "fmt"

type depthLimitError struct{ limit int }

func (e depthLimitError) Error() string {
	return fmt.Sprintf("Subagent depth limit reached (%d). Increase subagent_depth to allow nested subagents.", e.limit)
}

// CheckDepth fails when depth has reached the limit (DRC orchestration §7);
// the error message is exactly "Subagent depth limit reached (N). Increase
// subagent_depth to allow nested subagents."
func CheckDepth(depth, limit int) error {
	if depth >= limit {
		return depthLimitError{limit: limit}
	}
	return nil
}

// DepthOf returns the depth of a completion: the number of parents up to the
// root. A fresh orchestrator completion has depth 0; its child has depth 1.
func DepthOf(parentChainLength int) int {
	return parentChainLength
}
