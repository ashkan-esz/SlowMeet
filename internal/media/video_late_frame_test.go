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

	t.Run("without its end when the next frame began, and refused by a full queue", func(t *testing.T) {
		pub := &publication{limiter: newBitrateLimiter(0)}
		var frame videoFrameBuffer
		var history videoFrameHistory
		queue := make(chan videoFrame, 1)
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(3000, 10))
		first := oneFramePacket(6000, 11)
		first.Marker = false
		queueVideoPacket(pub, &frame, &history, queue, first) // its marker, 12, is lost
		// Frame 3000 still fills the queue, so the frame without its end
		// is refused when frame 9000 begins.
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(9000, 13))
		if !pub.keyFrameAfterDrop.Load() {
			t.Fatal("a frame refused by a full queue must be answered with a keyframe")
		}
		<-queue
		// The marker's resend: the frame's first packet was thrown away
		// with the frame, so the marker alone completes nothing.
		queueVideoPacket(pub, &frame, &history, queue, oneFramePacket(6000, 12))
		if len(queue) != 0 {
			t.Fatal("the resent marker of a frame thrown away at a full queue was replayed")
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

// A frame of five packets, as a camera at 650 kbps and 15 frames a second
// sends them: 3000 ticks apart, the last packet carries the marker.
func fivePacketFrame(timestamp uint32, first uint16) []*rtp.Packet {
	packets := make([]*rtp.Packet, 5)
	for i := range packets {
		packets[i] = &rtp.Packet{Header: rtp.Header{
			Timestamp: timestamp, SequenceNumber: first + uint16(i), Marker: i == len(packets)-1,
		}}
	}
	return packets
}

// B28: a frame whose last packet is lost on the way up has no marker when
// the next frame begins. Its four packets that did arrive were thrown away,
// the resend of the fifth completed nothing, and the viewers waited for a
// keyframe. With frames of five packets on 10 % upload loss that is one
// frame in ten (measured: 100 to 108 such frames and 66 to 71 keyframes
// from three cameras in 30 s; the viewer got 26 to 28 of 45 frames a
// second). The viewers get all five packets: the four when the next frame
// begins, the fifth when its resend comes.
func TestFrameThatLostItsLastPacketReachesTheViewers(t *testing.T) {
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

	for _, packet := range fivePacketFrame(3000, 10) {
		queueVideoPacket(pub, &frame, &history, queue, packet)
	}
	lossy := fivePacketFrame(6000, 15)
	for _, packet := range lossy[:4] {
		queueVideoPacket(pub, &frame, &history, queue, packet)
	}
	// Packet 19, the marker of frame 6000, is lost. Frame 9000 follows.
	for _, packet := range fivePacketFrame(9000, 20) {
		queueVideoPacket(pub, &frame, &history, queue, packet)
	}
	drain()
	for sequence := uint16(15); sequence <= 18; sequence++ {
		if forwarded[sequence] != 1 {
			t.Errorf("packet %d of the frame that lost its last packet was forwarded %d times; want once", sequence, forwarded[sequence])
		}
	}

	queueVideoPacket(pub, &frame, &history, queue, lossy[4])
	drain()
	if forwarded[19] != 1 {
		t.Errorf("the resent last packet was forwarded %d times; want once", forwarded[19])
	}
	if pub.keyFrameAfterDrop.Load() {
		t.Error("a keyframe was asked for although every packet of the frame reached the viewers")
	}

	// The server asks twice, so the last packet can come twice, and a
	// packet that did arrive can be resent too. Neither goes to everyone
	// again: a second copy is the caller's business (true).
	for _, again := range []*rtp.Packet{lossy[4], lossy[2]} {
		if !queueVideoPacket(pub, &frame, &history, queue, again) {
			t.Errorf("a second copy of packet %d must count as a duplicate", again.SequenceNumber)
		}
	}
	drain()
	if forwarded[19] != 1 || forwarded[17] != 1 {
		t.Errorf("second copies were forwarded to everyone: packet 19 %d times, packet 17 %d times", forwarded[19], forwarded[17])
	}
}

// The next frame can lose its first packet too, and a frame can lose more
// than its last packet: every packet of the frame that comes later is still
// passed on, once.
func TestFrameThatLostItsEndAndTheNextItsStartReachesTheViewers(t *testing.T) {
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

	for _, packet := range fivePacketFrame(3000, 10) {
		queueVideoPacket(pub, &frame, &history, queue, packet)
	}
	lossy := fivePacketFrame(6000, 15)
	following := fivePacketFrame(9000, 20)
	// Packets 18 and 19 of frame 6000 and packet 20 of frame 9000 are lost.
	for _, packet := range append(append([]*rtp.Packet{}, lossy[:3]...), following[1:]...) {
		queueVideoPacket(pub, &frame, &history, queue, packet)
	}
	for _, resend := range []*rtp.Packet{lossy[3], lossy[4], following[0]} {
		if queueVideoPacket(pub, &frame, &history, queue, resend) {
			t.Errorf("the first resend of packet %d is not a duplicate", resend.SequenceNumber)
		}
	}
	drain()
	for sequence := uint16(10); sequence <= 24; sequence++ {
		if forwarded[sequence] != 1 {
			t.Errorf("packet %d was forwarded %d times; want once", sequence, forwarded[sequence])
		}
	}
	if pub.keyFrameAfterDrop.Load() {
		t.Error("a keyframe was asked for although every packet reached the viewers")
	}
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
