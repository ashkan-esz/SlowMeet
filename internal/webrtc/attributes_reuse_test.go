package webrtc

import (
	"testing"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/twcc"
	"github.com/pion/rtcp"
)

// feedbackDatagram returns one marshalled transport-cc feedback packet that
// reports twenty received packets, as a participant's browser sends it.
func feedbackDatagram(t testing.TB) []byte {
	t.Helper()
	recorder := twcc.NewRecorder(1)
	for sequence := uint16(0); sequence < 20; sequence++ {
		recorder.Record(2, sequence, 1_000_000+int64(sequence)*5000)
	}
	raw, err := rtcp.Marshal(recorder.BuildFeedbackPacket())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// feedbackReader returns the same feedback datagram on every read and passes
// the attributes it was given through, as pion's innermost reader does.
func feedbackReader(raw []byte) interceptor.RTCPReader {
	return interceptor.RTCPReaderFunc(func(buf []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
		return copy(buf, raw), attributes, nil
	})
}

// TestDownlinkRTCPReaderAllocatesNoMoreForNilAttributes pins that a relay
// which passes nil attributes costs no more than one that passes its own map.
func TestDownlinkRTCPReaderAllocatesNoMoreForNilAttributes(t *testing.T) {
	read := newDownlinkMeter().BindRTCPReader(feedbackReader(feedbackDatagram(t)))
	buf := make([]byte, 1500)
	own := make(interceptor.Attributes)
	withMap := testing.AllocsPerRun(200, func() {
		clear(own)
		if _, _, err := read.Read(buf, own); err != nil {
			panic(err)
		}
	})
	withNil := testing.AllocsPerRun(200, func() {
		if _, _, err := read.Read(buf, nil); err != nil {
			panic(err)
		}
	})
	if withNil > withMap {
		t.Fatalf("nil attributes cost %v allocs per batch; a caller's map costs %v", withNil, withMap)
	}
}

func BenchmarkDownlinkRTCPReaderNilAttributes(b *testing.B) {
	read := newDownlinkMeter().BindRTCPReader(feedbackReader(feedbackDatagram(b)))
	buf := make([]byte, 1500)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := read.Read(buf, nil); err != nil {
			b.Fatal(err)
		}
	}
}
