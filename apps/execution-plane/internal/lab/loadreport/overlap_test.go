package loadreport

import (
	"testing"
	"time"
)

func TestOverlapPeak(t *testing.T) {
	// Non-overlapping serial windows yield peak 1.
	serial := []Interval{
		{Start: epoch(0), End: epoch(100)},
		{Start: epoch(200), End: epoch(300)},
		{Start: epoch(400), End: epoch(500)},
	}
	if got := OverlapPeak(serial); got != 1 {
		t.Fatalf("serial OverlapPeak = %d, want 1", got)
	}

	// Three fully overlapping windows yield peak 3.
	nested := []Interval{
		{Start: epoch(0), End: epoch(100)},
		{Start: epoch(10), End: epoch(90)},
		{Start: epoch(20), End: epoch(40)},
	}
	if got := OverlapPeak(nested); got != 3 {
		t.Fatalf("nested OverlapPeak = %d, want 3", got)
	}

	// Staggered: peak is 2 (first two overlap, third starts after first ends).
	staggered := []Interval{
		{Start: epoch(0), End: epoch(100)},
		{Start: epoch(50), End: epoch(150)},
		{Start: epoch(160), End: epoch(200)},
	}
	if got := OverlapPeak(staggered); got != 2 {
		t.Fatalf("staggered OverlapPeak = %d, want 2", got)
	}

	// Zero-length windows each count as one in-flight call (peak = 1 for one).
	if got := OverlapPeak([]Interval{{Start: epoch(5), End: epoch(5)}}); got != 1 {
		t.Fatalf("single zero-length OverlapPeak = %d, want 1", got)
	}
	// Two simultaneous zero-length windows: both open at the same tick => peak 2.
	if got := OverlapPeak([]Interval{
		{Start: epoch(5), End: epoch(5)},
		{Start: epoch(5), End: epoch(5)},
	}); got != 2 {
		t.Fatalf("two zero-length OverlapPeak = %d, want 2", got)
	}

	// Empty input yields 0.
	if got := OverlapPeak(nil); got != 0 {
		t.Fatalf("empty OverlapPeak = %d, want 0", got)
	}
}

func TestUnionTotal(t *testing.T) {
	// Empty input yields zero.
	if got := UnionTotal(nil); got != 0 {
		t.Fatalf("empty UnionTotal = %v, want 0", got)
	}
	// Disjoint windows sum their durations exactly.
	if got := UnionTotal([]Interval{
		{Start: epoch(0), End: epoch(100)},
		{Start: epoch(200), End: epoch(300)},
		{Start: epoch(400), End: epoch(500)},
	}); got != 300*time.Millisecond {
		t.Fatalf("disjoint UnionTotal = %v, want 300ms", got)
	}
	// Fully overlapping/nested windows merge: union equals the outer window only.
	if got := UnionTotal([]Interval{
		{Start: epoch(0), End: epoch(100)},
		{Start: epoch(10), End: epoch(90)},
		{Start: epoch(20), End: epoch(40)},
	}); got != 100*time.Millisecond {
		t.Fatalf("nested UnionTotal = %v, want 100ms (union, NOT sum 150ms)", got)
	}
	// Overlapping-but-not-nested windows merge into the covered span.
	if got := UnionTotal([]Interval{
		{Start: epoch(0), End: epoch(100)},
		{Start: epoch(50), End: epoch(150)},
	}); got != 150*time.Millisecond {
		t.Fatalf("overlap UnionTotal = %v, want 150ms", got)
	}
	// Partially-adjacent chain with one gap: gap is not counted.
	if got := UnionTotal([]Interval{
		{Start: epoch(0), End: epoch(50)},
		{Start: epoch(25), End: epoch(75)},
		{Start: epoch(100), End: epoch(120)},
	}); got != (75+20)*time.Millisecond {
		t.Fatalf("gapped UnionTotal = %v, want 95ms", got)
	}
	// Zero-length windows count as an instantaneous 1ns each (union of two at the
	// same tick is 1ns).
	if got := UnionTotal([]Interval{
		{Start: epoch(5), End: epoch(5)},
		{Start: epoch(5), End: epoch(5)},
	}); got != time.Nanosecond {
		t.Fatalf("zero-length UnionTotal = %v, want 1ns", got)
	}
	// Inputs out of order are still merged correctly.
	if got := UnionTotal([]Interval{
		{Start: epoch(200), End: epoch(300)},
		{Start: epoch(0), End: epoch(100)},
		{Start: epoch(90), End: epoch(150)},
	}); got != 250*time.Millisecond {
		t.Fatalf("unordered UnionTotal = %v, want 250ms", got)
	}
}

func TestUniqueStrings(t *testing.T) {
	got := UniqueStrings([]string{"a", "b", "a", "", "c", "b"})
	want := []string{"a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("UniqueStrings = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("UniqueStrings = %v, want %v", got, want)
		}
	}
}
