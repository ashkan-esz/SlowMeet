package ratelimit

import (
	"testing"
	"time"
)

// The clock must be read while the limiter lock is held. A clock sampled
// before Lock can carry an older timestamp than the one a concurrent caller
// has already stored, which would move bucket.last backwards.
func TestClockIsSampledUnderLimiterLock(t *testing.T) {
	var limiter *Limiter
	unlocked := 0
	clock := func() time.Time {
		if limiter != nil && limiter.mu.TryLock() {
			unlocked++
			limiter.mu.Unlock()
		}
		return time.Unix(1000, 0)
	}
	limiter = NewWithClock(60, 2, clock)
	unlocked = 0

	limiter.AllowAttempt("192.0.2.1")
	limiter.RefundAttempt("192.0.2.1")
	if unlocked != 0 {
		t.Fatalf("clock was read outside the limiter lock %d time(s)", unlocked)
	}
}
