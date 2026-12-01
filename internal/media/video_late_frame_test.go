package media

import (
	"testing"
	"time"

	"SlowMeet/internal/metrics"

	"github.com/pion/rtp"
)

// One packet a frame, 3000 ticks apart, as a camera at a small bitrate sends
// them.
func oneFramePacket(timestamp uint32, sequence uint16) *rtp.Packet {
	return &rtp.Packet{Header: rtp.Header{Timestamp: timestamp, SequenceNumber: sequence, Marker: true}}
}

// B26: a frame that never reached the server is resent by its publisher
// after the frames that followed it have gone out. The resend is passed on,
// once: the viewers are waiting for exactly that frame.
func TestResendOfAFrameThatNeverArrivedIsPassedOnOnce(t *testing.T) {
	t.Parallel()
	pub := &publication{limiter: newBitrateLimiter(0)}
	var frame videoFrameBuffer
	var history videoFrameHistory
	queue := make(chan videoFrame, 8)

	queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(3000, 10))
	queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(9000, 12))
	<-queue
	<-queue

	resend := oneFramePacket(6000, 11)
	if queueVideoPacket(pub, &frame, &history, queue, resend) {
		t.Fatal("the first resend of a frame that never arrived is not a duplicate")
	}
	select {
	case passed := <-queue:
		if passed.single != resend {
			t.Fatalf("passed on %+v; want the resent packet alone", passed)
		}
	default:
		t.Fatal("the resend of a frame that never arrived was dropped")
	}

	// The server asks twice, so the same packet can come twice. The second
	// copy goes only to receivers that dropped the first (the caller's
	// business when this returns true), not to everyone again.
	if !queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(6000, 11)) {
		t.Fatal("the second copy of a resend already passed on must count as a duplicate")
	}
	if len(queue) != 0 {
		t.Fatal("the second copy of a resend was passed on to everyone again")
	}
}

// A resend that a full queue refused stays eligible, as a late packet for a
// forwarded frame does.
func TestResendOfAFrameThatNeverArrivedSurvivesAFullQueue(t *testing.T) {
	t.Parallel()
	pub := &publication{limiter: newBitrateLimiter(0)}
	var frame videoFrameBuffer
	var history videoFrameHistory
	queue := make(chan videoFrame, 1)

	queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(3000, 10))
	<-queue
	queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(9000, 12))
	// The queue still holds frame 9000.
	queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(6000, 11))
	<-queue
	queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(6000, 11))
	if len(queue) != 1 {
		t.Fatal("a resend refused by a full queue must remain eligible")
	}
}

// What the server threw away itself stays thrown away: replaying those
// packets is what B8 took out.
func TestResendOfAFrameThrownAwayOnPurposeIsNotReplayed(t *testing.T) {
	t.Parallel()

	t.Run("over the frame-rate limit", func(t *testing.T) {
		pub := &publication{limiter: newBitrateLimiter(0)}
		pub.limiter.maxFPS = 10
		var frame videoFrameBuffer
		var history videoFrameHistory
		queue := make(chan videoFrame, 8)
		// 90000 ticks a second: 9000 apart is the 10 fps allowed, 100 apart
		// is not.
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(9000, 10))
		<-queue
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(9100, 12)) // limited
		if len(queue) != 0 {
			t.Fatal("the frame over the limit was forwarded; the test is not testing the limit")
		}
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(27000, 14))
		if len(queue) != 1 {
			t.Fatal("the frame after the limited one was not forwarded")
		}
		<-queue
		// Its own packet again, and a packet of it that was lost.
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(9100, 12))
		late := oneFramePacket(9100, 11)
		late.Marker = false
		queueVideoPacket(pub, &frame, &history, queue, late)
		if len(queue) != 0 {
			t.Fatal("a frame dropped by the frame-rate limit was replayed")
		}
	})

	t.Run("refused by a full queue", func(t *testing.T) {
		pub := &publication{limiter: newBitrateLimiter(0)}
		var frame videoFrameBuffer
		var history videoFrameHistory
		queue := make(chan videoFrame, 1)
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(3000, 10))
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(6000, 12)) // refused
		<-queue
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(9000, 14))
		<-queue
		late := oneFramePacket(6000, 11)
		late.Marker = false
		queueVideoPacket(pub, &frame, &history, queue, late)
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(6000, 12))
		if len(queue) != 0 {
			t.Fatal("a frame refused by a full queue was replayed")
		}
	})

	t.Run("incomplete when the next frame began", func(t *testing.T) {
		pub := &publication{limiter: newBitrateLimiter(0)}
		var frame videoFrameBuffer
		var history videoFrameHistory
		queue := make(chan videoFrame, 8)
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(3000, 10))
		<-queue
		first := oneFramePacket(6000, 11)
		first.Marker = false
		queueVideoPacket(pub, &frame, &history, queue, first) // its marker, 12, is lost
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(9000, 13))
		<-queue
		// The marker's resend: the frame's first packet was thrown away
		// with the frame, so the marker alone completes nothing.
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(6000, 12))
		if len(queue) != 0 {
			t.Fatal("the resent marker of a frame thrown away as incomplete was replayed")
		}
	})
}

// A resend is passed on only into a hole in what the viewers have: not from
// before the first frame they got, and not once that is too long ago.
func TestResendFromOutsideTheForwardedFramesIsNotReplayed(t *testing.T) {
	t.Parallel()

	t.Run("before the first forwarded frame", func(t *testing.T) {
		pub := &publication{limiter: newBitrateLimiter(0)}
		var frame videoFrameBuffer
		var history videoFrameHistory
		queue := make(chan videoFrame, 8)
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(6000, 11))
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(9000, 12))
		<-queue
		<-queue
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(3000, 10))
		if len(queue) != 0 {
			t.Fatal("a packet from before the first forwarded frame was replayed")
		}
	})

	t.Run("older than the repair window", func(t *testing.T) {
		pub := &publication{limiter: newBitrateLimiter(0)}
		queue := make(chan videoFrame, 8)
		var history videoFrameHistory
		history.remember([]*rtp.Packet{oneFramePacket(3000, 10)}, time.Now().Add(-videoRepairWindow-time.Second))
		frame := videoFrameBuffer{lastTimestamp: 9000, hasLastTimestamp: true}
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(6000, 11))
		if len(queue) != 0 {
			t.Fatal("a resend was passed on although the frame before it went out too long ago")
		}
	})
}

// Passing on the resend of a frame that never arrived must not allocate: it
// happens once for every packet a lossy upload loses.
func TestResendOfAMissingFrameAllocsPerRun(t *testing.T) {
	// Not parallel: testing.AllocsPerRun measures process-wide allocations.
	var drops metrics.VideoDrops
	pub := &publication{limiter: newBitrateLimiter(0), videoDrops: &drops}
	queue := make(chan videoFrame, 1)
	before := oneFramePacket(3000, 10)
	resend := oneFramePacket(6000, 11)
	var buffer videoFrameBuffer
	var history videoFrameHistory
	allocs := testing.AllocsPerRun(200, func() {
		buffer = videoFrameBuffer{lastTimestamp: 9000, hasLastTimestamp: true}
		history = videoFrameHistory{}
		history.remember([]*rtp.Packet{before}, time.Now())
		if queueVideoPacket(pub, &buffer, &history, queue, resend) {
			t.Fatal("the resend must not count as a duplicate")
		}
		select {
		case got := <-queue:
			if got.single != resend {
				t.Fatalf("passed on %+v; want the resend alone", got)
			}
		default:
			t.Fatal("the resend was not passed on")
		}
	})
	if allocs != 0 {
		t.Fatalf("allocs per passed-on resend = %v; want 0", allocs)
	}
}
