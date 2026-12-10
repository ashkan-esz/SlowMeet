package media

import (
	"testing"
	"time"
)

// A late resend (an older sequence number carrying an older RTP timestamp)
// must not change the jitter measured on the in-order stream it was resent
// into: receivers do not count such packets, and the estimate is meant to be
// what a receiver on a perfect downlink would measure.
func TestForwardJitterIgnoresLateResends(t *testing.T) {
	const clockRate = 48000
	start := time.Unix(1000, 0)
	arrival := func(seq int) time.Time { return start.Add(time.Duration(seq) * 20 * time.Millisecond) }
	timestampOf := func(seq int) uint32 { return uint32(seq * 960) }

	var clean, withResends forwardJitter
	for seq := 0; seq < 300; seq++ {
		clean.observePacket(uint16(seq), timestampOf(seq), clockRate, arrival(seq))
		withResends.observePacket(uint16(seq), timestampOf(seq), clockRate, arrival(seq))
		if seq >= 6 {
			// The packet six back, resent 120 ms late, forwarded right after seq.
			late := seq - 6
			withResends.observePacket(uint16(late), timestampOf(late), clockRate, arrival(seq).Add(time.Millisecond))
		}
	}
	if withResends.jitter != clean.jitter {
		t.Fatalf("late resends moved the jitter estimate: %.9fs with resends, %.9fs without", withResends.jitter, clean.jitter)
	}
}
