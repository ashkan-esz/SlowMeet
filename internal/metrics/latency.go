package metrics

import (
	"sync/atomic"
	"time"
)

// LatencyBucketsMs are the upper bounds, in milliseconds, of every
// LatencyHistogram's buckets. They run from below a frame interval to the
// seconds a stalled call reaches, so a maximum alone no longer has to stand in
// for how often a delay happens.
var LatencyBucketsMs = [...]int64{1, 5, 20, 50, 100, 250, 500, 1000, 2000}

// LatencyHistogram counts durations into LatencyBucketsMs without locks, for
// hot paths such as the video pacer. The zero value is ready to use and every
// method is safe on a nil receiver.
type LatencyHistogram struct {
	// buckets[i] counts observations at or below LatencyBucketsMs[i] and
	// above the bound before it; the last slot counts the rest.
	buckets [len(LatencyBucketsMs) + 1]atomic.Uint64
	sumUs   atomic.Uint64
}

// LatencyHistogramSnapshot is a LatencyHistogram read at one moment. Buckets
// are cumulative, as Prometheus expects: Buckets[i] counts every observation
// at or below LatencyBucketsMs[i], and Count every observation.
type LatencyHistogramSnapshot struct {
	Buckets [len(LatencyBucketsMs)]uint64
	Count   uint64
	Sum     time.Duration
}

func (h *LatencyHistogram) Observe(d time.Duration) {
	if h == nil {
		return
	}
	if d < 0 {
		d = 0
	}
	slot := len(LatencyBucketsMs)
	for i, bound := range LatencyBucketsMs {
		if d <= time.Duration(bound)*time.Millisecond {
			slot = i
			break
		}
	}
	h.buckets[slot].Add(1)
	h.sumUs.Add(uint64(d / time.Microsecond))
}

func (h *LatencyHistogram) Snapshot() LatencyHistogramSnapshot {
	var snapshot LatencyHistogramSnapshot
	if h == nil {
		return snapshot
	}
	// Count is the running total of the same loads, so the buckets never
	// exceed it even while the pacer keeps observing.
	var running uint64
	for i := range LatencyBucketsMs {
		running += h.buckets[i].Load()
		snapshot.Buckets[i] = running
	}
	snapshot.Count = running + h.buckets[len(LatencyBucketsMs)].Load()
	snapshot.Sum = time.Duration(h.sumUs.Load()) * time.Microsecond
	return snapshot
}
