package loadreport

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func epoch(ms int64) time.Time { return time.Unix(0, ms*int64(time.Millisecond)) }

func TestParseSessions(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []int
		err  bool
	}{
		{"single", "1", []int{1}, false},
		{"example", "1,10,25", []int{1, 10, 25}, false},
		{"spaces", " 3 , 7 , 2 ", []int{3, 7, 2}, false},
		{"empty-spec", "", nil, true},
		{"whitespace-spec", "   ", nil, true},
		{"empty-token", "1,,2", nil, true},
		{"non-int", "1,x", nil, true},
		{"zero", "0", nil, true},
		{"negative", "-3", nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseSessions(tc.in)
			if tc.err {
				if err == nil {
					t.Fatalf("ParseSessions(%q) = %v, want error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSessions(%q) unexpected error: %v", tc.in, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseSessions(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsBackgroundEdges(t *testing.T) {
	for i := 0; i < 200; i++ {
		if IsBackground(i, 0) {
			t.Fatalf("IsBackground(%d, 0) = true, want false", i)
		}
		if !IsBackground(i, 1.5) {
			t.Fatalf("IsBackground(%d, 1.5) = false, want true", i)
		}
		if !IsBackground(i, 1) {
			t.Fatalf("IsBackground(%d, 1) = false, want true", i)
		}
		if IsBackground(i, -1) {
			t.Fatalf("IsBackground(%d, -1) = true, want false", i)
		}
	}
}

func TestIsBackgroundDeterministic(t *testing.T) {
	// Same index+ratio always yields the same choice (pure function).
	for i := 0; i < 50; i++ {
		a := IsBackground(i, 0.3)
		b := IsBackground(i, 0.3)
		if a != b {
			t.Fatalf("IsBackground(%d, 0.3) nondeterministic: %v vs %v", i, a, b)
		}
	}
	// Spread: at ratio 0.5 roughly half should be background (allow slack).
	bg := 0
	const n = 1000
	for i := 0; i < n; i++ {
		if IsBackground(i, 0.5) {
			bg++
		}
	}
	if bg < int(0.4*float64(n)) || bg > int(0.6*float64(n)) {
		t.Fatalf("ratio 0.5 background spread out of range: %d/%d", bg, n)
	}
	// Monotonic: raising the ratio never turns a background session foreground.
	for i := 0; i < 200; i++ {
		if IsBackground(i, 0.3) && !IsBackground(i, 0.7) {
			t.Fatalf("background at 0.3 but foreground at 0.7 for index %d", i)
		}
	}
}

func TestPercentile(t *testing.T) {
	if !math.IsNaN(Percentile(nil, 50)) {
		t.Fatal("Percentile(empty, 50) should be NaN")
	}
	// Median of {1,2,3,4} is 2.5 (linear interpolation).
	if got := Percentile([]float64{1, 2, 3, 4}, 50); got != 2.5 {
		t.Fatalf("p50 of 1..4 = %v, want 2.5", got)
	}
	// p50 of single element is that element.
	if got := Percentile([]float64{7}, 50); got != 7 {
		t.Fatalf("p50 of {7} = %v, want 7", got)
	}
	// p0 and p100 clamp to min/max.
	if got := Percentile([]float64{3, 1, 2}, 0); got != 1 {
		t.Fatalf("p0 = %v, want 1", got)
	}
	if got := Percentile([]float64{3, 1, 2}, 100); got != 3 {
		t.Fatalf("p100 = %v, want 3", got)
	}
}

func TestDurationMS(t *testing.T) {
	if got := DurationMS(epoch(0), epoch(1500)); got != 1500 {
		t.Fatalf("DurationMS = %d, want 1500", got)
	}
	if got := DurationMS(epoch(2000), epoch(1000)); got != 0 {
		t.Fatalf("DurationMS(reversed) = %d, want 0", got)
	}
}
