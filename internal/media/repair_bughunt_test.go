package media

import (
	"testing"
	"time"
)

// A late packet that is the first to arrive after a window boundary must not
// open the next window at its own sequence number: the sequences after it
// were forwarded in the previous window, and counting them against the new
// one reported loss a clean sender did not have.
func TestForwardLossLateAtWindowBoundaryDoesNotOpenWindow(t *testing.T) {
	t.Parallel()
	start := time.Unix(1_800_000_000, 0)
	var loss forwardLoss
	for sequence := uint16(0); sequence < 30; sequence++ {
		loss.observe(sequence, start.Add(time.Duration(sequence)*10*time.Millisecond))
	}
	boundary := start.Add(forwardLossWindow)
	loss.observe(20, boundary) // a retransmission of 20, the first packet after the boundary
	for sequence := uint16(30); sequence < 60; sequence++ {
		loss.observe(sequence, boundary.Add(time.Duration(sequence-30)*10*time.Millisecond))
	}
	loss.observe(60, start.Add(2*forwardLossWindow)) // closes the second window
	if loss10, _, ok := loss.lossTenths(); !ok || loss10 != 0 {
		t.Fatalf("clean window after a late boundary packet = loss10 %d (ok %t), want 0", loss10, ok)
	}
}
