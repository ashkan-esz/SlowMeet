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

// After a gap with nothing forwarded (longer than forwardStaleAfter), the
// window that was open before the gap must not be published as current. A
// window that closes normally after the gap must still be published.
func TestForwardJitterDoesNotPublishStaleWindow(t *testing.T) {
	const clockRate = 48000
	const ms = time.Millisecond
	base := time.Unix(2000, 0)
	var jitter forwardJitter
	var seq uint16
	var ts uint32
	send := func(at time.Time, timestamp uint32) {
		jitter.observePacket(seq, timestamp, clockRate, at)
		seq++
	}

	// Three seconds of 20 ms packets, every other one 5 ms late, so the jitter
	// is not zero and the windows that close carry a real figure.
	for i := 0; i < 150; i++ {
		send(base.Add(time.Duration(i)*20*ms+time.Duration(i%2)*5*ms), ts)
		ts += 960
	}
	if got, ok := jitter.jitterMs(); !ok || got < 1 {
		t.Fatalf("setup: jitter before the gap = %d ms, ok %v; want a measurement", got, ok)
	}

	// Nothing for longer than the stale limit, with the RTP clock running on.
	gap := forwardStaleAfter + time.Second
	base = base.Add(150*20*ms + gap)
	ts += uint32(int64(gap) * clockRate / int64(time.Second))
	send(base, ts)
	if got, ok := jitter.jitterMs(); ok {
		t.Fatalf("the first packet after a stale gap published %d ms from before the gap", got)
	}

	// The layer keeps flowing: the next normal window is published again.
	for i := 1; i <= 100; i++ {
		send(base.Add(time.Duration(i)*20*ms+time.Duration(i%2)*5*ms), ts+uint32(i*960))
	}
	if _, ok := jitter.jitterMs(); !ok {
		t.Fatal("no jitter measurement after the layer resumed")
	}
}
