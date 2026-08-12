package loadreport

import (
	"sort"
	"time"
)

// Interval is a half-open [Start, End) request window used to bound concurrency
// from persisted real provider-call windows. End is exclusive.
type Interval struct {
	Start time.Time
	End   time.Time
}

// OverlapPeak returns the maximum number of simultaneously-open intervals in ws
// using a sweep-line over the persisted real request windows, so a batch/overall
// provider-concurrency peak is derived from actual overlap rather than from
// cumulative batch-level metric snapshots. A zero-length or malformed window (End <=
// Start) is treated as an instantaneous interval of one nanosecond so it still
// counts as one in-flight call without overcounting. Empty input yields 0.
func OverlapPeak(ws []Interval) int {
	if len(ws) == 0 {
		return 0
	}
	starts := make([]int64, 0, len(ws))
	ends := make([]int64, 0, len(ws))
	for _, w := range ws {
		s := w.Start.UnixNano()
		f := w.End.UnixNano()
		if f <= s {
			f = s + 1 // zero-length windows contribute one in-flight call
		}
		starts = append(starts, s)
		ends = append(ends, f)
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i] < starts[j] })
	sort.Slice(ends, func(i, j int) bool { return ends[i] < ends[j] })

	i, j, cur, peak := 0, 0, 0, 0
	for i < len(starts) {
		if starts[i] < ends[j] {
			cur++
			i++
			if cur > peak {
				peak = cur
			}
			continue
		}
		cur--
		j++
	}
	return peak
}

// UnionTotal returns the total duration covered by the UNION of the half-open
// intervals in ws (i.e. the busy time during which at least one provider window
// is open). Overlapping windows are merged so the union is never double-counted.
// Unlike OverlapPeak this is a total-time measure, not a concurrency peak.
// Reversed windows are normalized by swapping their endpoints; zero-length
// windows contribute the smallest positive duration (one nanosecond).
func UnionTotal(ws []Interval) time.Duration {
	if len(ws) == 0 {
		return 0
	}
	norms := make([]Interval, 0, len(ws))
	for _, w := range ws {
		s := w.Start
		f := w.End
		if f.Before(s) {
			s, f = f, s
		}
		if f.Equal(s) {
			f = s.Add(time.Nanosecond) // zero-length windows count an instant
		}
		norms = append(norms, Interval{Start: s, End: f})
	}
	sort.Slice(norms, func(i, j int) bool { return norms[i].Start.Before(norms[j].Start) })

	var total time.Duration
	curStart, curEnd := norms[0].Start, norms[0].End
	for _, w := range norms[1:] {
		if w.Start.After(curEnd) || w.Start.Equal(curEnd) {
			// Disjoint: flush the current merged segment.
			total += curEnd.Sub(curStart)
			curStart, curEnd = w.Start, w.End
			continue
		}
		// Overlapping/adjacent: extend the merged segment.
		if w.End.After(curEnd) {
			curEnd = w.End
		}
	}
	total += curEnd.Sub(curStart)
	return total
}
