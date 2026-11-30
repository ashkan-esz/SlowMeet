package httpserver

import (
	"fmt"
	"math"
	"strconv"
	"testing"
)

// The scrape writer replaces fmt verbs with strconv appends; these pin the
// primitives to the fmt output they stand in for.
func TestMetricFormattingMatchesFmt(t *testing.T) {
	ints := []int64{0, 1, -1, 42, 1 << 40, math.MaxInt64, math.MinInt64}
	for _, v := range ints {
		if got, want := string(appendMetricInteger(nil, v)), fmt.Sprintf("%d", v); got != want {
			t.Fatalf("int64 %d: got %q want %q", v, got, want)
		}
		if got, want := string(appendMetricInteger(nil, int(v))), fmt.Sprintf("%d", int(v)); got != want {
			t.Fatalf("int %d: got %q want %q", int(v), got, want)
		}
	}
	for _, v := range []uint64{0, 7, 1 << 63, math.MaxUint64} {
		if got, want := string(appendMetricInteger(nil, v)), fmt.Sprintf("%d", v); got != want {
			t.Fatalf("uint64 %d: got %q want %q", v, got, want)
		}
	}
	for _, v := range []float64{0, 0.04, 0.05, 12.25, 99.95, 1234.5} {
		if got, want := string(strconv.AppendFloat(nil, v, 'f', 1, 64)), fmt.Sprintf("%.1f", v); got != want {
			t.Fatalf("float %v: got %q want %q", v, got, want)
		}
	}
	for _, s := range []string{"pli", "receiver_report", "tcp", `a"b`} {
		if got, want := string(strconv.AppendQuote(nil, s)), fmt.Sprintf("%q", s); got != want {
			t.Fatalf("quote %q: got %s want %s", s, got, want)
		}
	}
	line := string(appendMetric(nil, "slowmeet_test_total", uint64(3)))
	if line != "slowmeet_test_total 3\n" {
		t.Fatalf("appendMetric line = %q", line)
	}
}
