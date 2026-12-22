package webrtc

import (
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"
)

// The server checks its selected pair every iceKeepaliveInterval, not at
// pion's 2 s: the failover of the patched agent is timed by it.
func TestServerChecksSelectedPairEveryKeepaliveInterval(t *testing.T) {
	t.Parallel()
	pair := newRestartPair(t)
	defer pair.close()
	requests := func() uint64 {
		for _, stats := range pair.server.Connection().GetStats() {
			if candidatePair, ok := stats.(pion.ICECandidatePairStats); ok && candidatePair.Nominated {
				return candidatePair.RequestsSent
			}
		}
		t.Fatal("no nominated pair in the server's stats")
		return 0
	}

	time.Sleep(500 * time.Millisecond) // past the initial checks
	before := requests()
	time.Sleep(4*iceKeepaliveInterval + iceKeepaliveInterval/2)
	// Four or five at the interval, at most three at pion's.
	if sent := requests() - before; sent < 4 || sent > 6 {
		t.Fatalf("%d checks on the selected pair in %v, want one per %v",
			sent, 4*iceKeepaliveInterval+iceKeepaliveInterval/2, iceKeepaliveInterval)
	}
}
