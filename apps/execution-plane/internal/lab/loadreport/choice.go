package loadreport

// deterministicSeed is a fixed odd multiplier used by IsBackground so a
// session's foreground/background choice is a pure function of its index alone,
// independent of how many other sessions are launched. Adding or removing a
// session never reshuffles the mode of the other sessions, which keeps a load
// proof reproducible run-to-run.
const deterministicSeed = uint32(2654435761)

// IsBackground deterministically decides, from a session's zero-based index
// alone, whether that session runs its delegate_task in the background at the
// requested ratio [0,1]. A ratio <= 0 forces every session foreground; a ratio
// >= 1 forces every session background. The middle range spreads background
// sessions evenly across indices via a fixed multiplicative hash, so the choice
// is stable for a given (index, ratio) and does not depend on the batch size.
func IsBackground(index int, ratio float64) bool {
	if ratio <= 0 {
		return false
	}
	if ratio >= 1 {
		return true
	}
	h := uint32(index) * deterministicSeed
	return float64(h)/float64(1<<32) < ratio
}
