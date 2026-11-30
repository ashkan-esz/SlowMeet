package media

import (
	"fmt"
	"testing"

	"github.com/pion/rtp"
)

func BenchmarkVideoFrameBuffer(b *testing.B) {
	for _, count := range []int{1, 2, 3, 4, 5, 32, 128} {
		b.Run(fmt.Sprintf("%d_packets", count), func(b *testing.B) {
			packets := make([]rtp.Packet, count)
			for i := range packets {
				packets[i].SequenceNumber = uint16(i)
				packets[i].Marker = i == count-1
			}
			// The pool stands in for the pacer, which returns each forwarded
			// frame's slice.
			pool := make(framePacketPool, framePacketPoolSize)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				frame := videoFrameBuffer{packetPool: pool}
				for i := range packets {
					if done, _, complete := frame.add(&packets[i]); complete {
						pool.put(done)
					}
				}
			}
		})
	}
}
