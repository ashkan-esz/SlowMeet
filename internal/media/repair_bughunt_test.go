package media

import (
	"testing"
	"time"

	"github.com/pion/rtp"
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

// A frame the next frame pushed out, whose marker is still missing, is
// forwarded without its end and recorded. The next frame is still assembling,
// and the last complete frame is older than the pushed-out one, so a resend of
// the lost marker is not late by lastTimestamp: it must still reach the
// history, or the viewers wait for a keyframe.
func TestResendOfMarkerOfFramePushedOutByNextFrameIsPassedOn(t *testing.T) {
	t.Parallel()
	pub := &publication{limiter: newBitrateLimiter(0)}
	var frame videoFrameBuffer
	var history videoFrameHistory
	queue := make(chan videoFrame, 8)
	forwarded := map[uint16]int{}
	drain := func() {
		for {
			select {
			case next := <-queue:
				var one [1]*rtp.Packet
				for _, packet := range next.packetList(&one) {
					forwarded[packet.SequenceNumber]++
				}
			default:
				return
			}
		}
	}

	queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(500, 10))
	for sequence := uint16(11); sequence <= 14; sequence++ {
		queueVideoPacket(pub, &frame, &history, queue, &rtp.Packet{Header: rtp.Header{Timestamp: 1000, SequenceNumber: sequence}})
	}
	// Packet 15, the marker of frame 1000, is lost. Frame 2000 begins at 16
	// and pushes frame 1000 out without its end.
	queueVideoPacket(pub, &frame, &history, queue, &rtp.Packet{Header: rtp.Header{Timestamp: 2000, SequenceNumber: 16}})
	drain()
	if forwarded[11] != 1 || forwarded[14] != 1 {
		t.Fatalf("the packets of the pushed-out frame were forwarded %v; want once each", forwarded)
	}

	queueVideoPacket(pub, &frame, &history, queue, &rtp.Packet{Header: rtp.Header{Timestamp: 1000, SequenceNumber: 15, Marker: true}})
	drain()
	if forwarded[15] != 1 {
		t.Fatalf("the resent marker of the pushed-out frame was forwarded %d times; want once", forwarded[15])
	}
}
