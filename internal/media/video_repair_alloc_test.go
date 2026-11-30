package media

import (
	"testing"
	"time"

	"SlowMeet/internal/metrics"

	"github.com/pion/rtp"
)

// A late packet that repairs a forwarded frame travels as a one-packet repair
// frame. Building it must not allocate a packets slice.
func TestLateVideoPacketRepairAllocsPerRun(t *testing.T) {
	// Not parallel: testing.AllocsPerRun measures process-wide allocations.
	var drops metrics.VideoDrops
	pub := &publication{limiter: newBitrateLimiter(0), videoDrops: &drops}
	queue := make(chan videoFrame, 1)
	marker := &rtp.Packet{Header: rtp.Header{Timestamp: 50, SequenceNumber: 110, Marker: true}}
	late := &rtp.Packet{Header: rtp.Header{Timestamp: 50, SequenceNumber: 105}}
	var buffer videoFrameBuffer
	var history videoFrameHistory
	allocs := testing.AllocsPerRun(200, func() {
		// Each run repairs an unseen packet of a fresh, marker-only frame.
		buffer = videoFrameBuffer{lastTimestamp: 50, hasLastTimestamp: true}
		history = videoFrameHistory{}
		history.remember([]*rtp.Packet{marker}, time.Now())
		if queueVideoPacket(pub, &buffer, &history, queue, late) {
			t.Fatal("the late packet must not count as a duplicate")
		}
		got := <-queue
		if got.single != late || got.packets != nil {
			t.Fatalf("repair frame = %+v; want the late packet alone", got)
		}
	})
	if allocs != 0 {
		t.Fatalf("allocs per repair enqueue = %v; want 0", allocs)
	}
}

func TestVideoFramePacketListForSinglePacket(t *testing.T) {
	t.Parallel()
	packet := &rtp.Packet{Header: rtp.Header{SequenceNumber: 9}}
	var one [1]*rtp.Packet
	if got := (videoFrame{single: packet}).packetList(&one); len(got) != 1 || got[0] != packet {
		t.Fatalf("packetList = %v; want the single packet", got)
	}
	if got := (videoFrame{}).packetList(&one); len(got) != 0 {
		t.Fatalf("empty frame packetList = %v; want none", got)
	}
	slice := []*rtp.Packet{packet, packet}
	if got := (videoFrame{packets: slice}).packetList(&one); len(got) != 2 {
		t.Fatalf("slice frame packetList has %d packets; want 2", len(got))
	}
}
