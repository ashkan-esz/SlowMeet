package webrtc

import (
	"testing"
	"time"
)

// An original packet that reaches the server well after newer ones of its
// stream, as one still queued on the path ICE just left does, must be
// decrypted and handed to the track. pion's default SRTP replay window of 64
// packets rejected it before decryption.
func TestPeerDecryptsAPacketFarBehindTheNewestOfItsStream(t *testing.T) {
	t.Parallel()
	pair := newUndeclaredPair(t, pairOptions{})
	defer pair.close()

	const behind = 200
	base := pair.sequence
	late := base + 1
	newest := base + 1 + behind
	write := func(sequence uint16) {
		t.Helper()
		pair.sequence = sequence
		if err := pair.tracks[0].WriteRTP(pair.packet(20)); err != nil {
			t.Fatalf("write packet %d: %v", sequence, err)
		}
	}
	for sequence := late + 1; sequence != newest+1; sequence++ {
		write(sequence)
		// Paced so the loopback socket and the server's reader keep up.
		if sequence%20 == 0 {
			time.Sleep(2 * time.Millisecond)
		}
	}
	write(late)
	// Packets on one socket are read in order: once the next one has been
	// read, the late one has been either read or dropped.
	sentinel := newest + 1
	write(sentinel)
	deadline := time.Now().Add(10 * time.Second)
	for {
		pair.mu.Lock()
		gotSentinel, gotLate := pair.received[sentinel], pair.received[late]
		pair.mu.Unlock()
		if gotSentinel {
			if !gotLate {
				t.Fatalf("packet %d, %d behind the newest of its stream, was not delivered", late, behind)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("packet %d sent after the late one never reached the server's track", sentinel)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
