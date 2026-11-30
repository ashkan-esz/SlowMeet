package media

import (
	"testing"

	"github.com/pion/rtp"
)

// framePacketsOf returns a complete frame of count packets sharing timestamp.
func framePacketsOf(timestamp uint32, count int) []*rtp.Packet {
	packets := make([]*rtp.Packet, count)
	for i := range packets {
		packets[i] = &rtp.Packet{Header: rtp.Header{Timestamp: timestamp, SequenceNumber: uint16(i), Marker: i == count-1}}
	}
	return packets
}

func TestFramePacketPoolReusesAndClearsSlices(t *testing.T) {
	t.Parallel()
	pool := make(framePacketPool, framePacketPoolSize)
	frame := videoFrameBuffer{packetPool: pool}
	var first []*rtp.Packet
	for _, packet := range framePacketsOf(1, 3) {
		if packets, _, complete := frame.add(packet); complete {
			first = packets
		}
	}
	if len(first) != 3 {
		t.Fatalf("complete frame has %d packets; want 3", len(first))
	}
	pool.put(first)
	for i := range first {
		if first[i] != nil {
			t.Fatalf("packet %d still referenced after put; want nil so it can be collected", i)
		}
	}
	next := pool.get(2)
	if len(next) != 0 || cap(next) < 3 {
		t.Fatalf("get = len %d cap %d; want an empty slice with the pooled capacity", len(next), cap(next))
	}
	if &next[:1][0] != &first[:1][0] {
		t.Fatal("get did not return the pooled backing array")
	}
}

func TestFramePacketPoolDiscardsSlicesWhenFull(t *testing.T) {
	t.Parallel()
	pool := make(framePacketPool, 1)
	pool.put(make([]*rtp.Packet, 0, 4))
	pool.put(make([]*rtp.Packet, 0, 4))
	if len(pool) != 1 {
		t.Fatalf("pool holds %d slices; want 1 when full", len(pool))
	}
	var nilPool framePacketPool
	nilPool.put(make([]*rtp.Packet, 0, 4))
	if got := nilPool.get(2); cap(got) < 2 {
		t.Fatalf("nil pool get cap = %d; want at least 2", cap(got))
	}
}

func TestVideoFrameBufferWithPoolAllocatesNothingPerFrame(t *testing.T) {
	// Not parallel: testing.AllocsPerRun measures process-wide allocations.
	pool := make(framePacketPool, framePacketPoolSize)
	packets := framePacketsOf(7, 4)
	allocs := testing.AllocsPerRun(200, func() {
		frame := videoFrameBuffer{packetPool: pool}
		for _, packet := range packets {
			if done, _, complete := frame.add(packet); complete {
				pool.put(done)
			}
		}
	})
	if allocs != 0 {
		t.Fatalf("allocs per pooled frame = %v; want 0", allocs)
	}
}
