package loadreport

import "math"

// Percentile returns the p-th percentile (0 <= p <= 100) of a slice of
// descending or ascending values using linear interpolation between the two
// nearest ranks, matching the common definition used for latency p50/p95/p99.
// The input is sorted ascending in place as a side effect therefore callers
// should pass a copy they can mutate. The result is NaN when data is empty so
// a report can render a null/empty latency window honestly rather than an
// invented zero.
func Percentile(data []float64, p float64) float64 {
	if len(data) == 0 {
		return math.NaN()
	}
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	sortFloat64s(data)
	rank := p / 100 * float64(len(data)-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return data[lo]
	}
	return data[lo] + (rank-float64(lo))*(data[hi]-data[lo])
}

// sortFloat64s sorts a float64 slice ascending. It is defined here (rather than
// importing sort) to keep this package dependency-light; the implementation is
// the standard insertion sort, adequate for the small latency slices produced
// by a subagent load run.
func sortFloat64s(a []float64) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}
