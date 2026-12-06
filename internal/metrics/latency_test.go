package metrics

import (
	"testing"
	"time"
)

func TestLatencyHistogramCountsCumulativeBuckets(t *testing.T) {
	var h LatencyHistogram
	for _, d := range []time.Duration{
		0,                      // le=1
		time.Millisecond,       // le=1: a bound is inclusive
		3 * time.Millisecond,   // le=5
		120 * time.Millisecond, // le=250
		5 * time.Second,        // only +Inf
		-time.Millisecond,      // a clock step back counts as zero
	} {
		h.Observe(d)
	}
	got := h.Snapshot()
	want := [len(LatencyBucketsMs)]uint64{3, 4, 4, 4, 4, 5, 5, 5, 5}
	if got.Buckets != want {
		t.Fatalf("buckets = %v, want %v", got.Buckets, want)
	}
	if got.Count != 6 {
		t.Fatalf("count = %d, want 6", got.Count)
	}
	if wantSum := 5124 * time.Millisecond; got.Sum != wantSum {
		t.Fatalf("sum = %v, want %v", got.Sum, wantSum)
	}
}

func TestVideoLatencyIsSafeOnNil(t *testing.T) {
	var m *VideoDrops
	m.ObserveFrameWait(true, time.Second)
	m.ObserveFrameSend(false, time.Second)
	m.PacerWakeLate().Observe(time.Second)
	if got := m.Latency(); got != (VideoLatencySnapshot{}) {
		t.Fatalf("nil VideoDrops latency = %+v, want zero", got)
	}
}

func TestVideoLatencySeparatesKeyFrames(t *testing.T) {
	var m VideoDrops
	m.ObserveFrameWait(true, 300*time.Millisecond)
	m.ObserveFrameWait(false, 2*time.Millisecond)
	m.ObserveFrameSend(true, 600*time.Millisecond)
	got := m.Latency()
	if got.FrameWaitKey.Count != 1 || got.FrameWaitDelta.Count != 1 ||
		got.FrameSendKey.Count != 1 || got.FrameSendDelta.Count != 0 {
		t.Fatalf("latency counts = wait key %d delta %d, send key %d delta %d; want 1 1 1 0",
			got.FrameWaitKey.Count, got.FrameWaitDelta.Count, got.FrameSendKey.Count, got.FrameSendDelta.Count)
	}
	// Bounds 1 5 20 50 100 250 500 ...: index 5 is le=250, index 6 le=500.
	if got.FrameWaitKey.Buckets[5] != 0 || got.FrameWaitKey.Buckets[6] != 1 {
		t.Fatalf("a 300 ms keyframe wait landed in %v, want the le=500 bucket", got.FrameWaitKey.Buckets)
	}
}
