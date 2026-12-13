package media

import (
	"testing"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/twcc"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	pion "github.com/pion/webrtc/v4"
)

const egressTrackTestTWCCID = 3

// egressTrackTestSink stands in for SRTP below the interceptors: it marshals
// the header it was given into a buffer of its own, as SRTP keeps nothing,
// and allocates nothing doing so.
type egressTrackTestSink struct {
	writes int
	buf    [1500]byte
	size   int
}

func (s *egressTrackTestSink) Write(header *rtp.Header, payload []byte, _ interceptor.Attributes) (int, error) {
	s.writes++
	n, err := header.MarshalTo(s.buf[:])
	if err != nil {
		return 0, err
	}
	s.size = n
	return n + len(payload), nil
}

// header decodes the last header written.
func (s *egressTrackTestSink) header(t testing.TB) rtp.Header {
	t.Helper()
	var header rtp.Header
	if _, err := header.Unmarshal(s.buf[:s.size]); err != nil {
		t.Fatalf("decode the sent header: %v", err)
	}
	return header
}

// egressTrackTestStream is a sender's write stream: pion's transport-cc
// stamper on top of the sink.
type egressTrackTestStream struct{ writer interceptor.RTPWriter }

func (w egressTrackTestStream) WriteRTP(header *rtp.Header, payload []byte) (int, error) {
	return w.writer.Write(header, payload, nil)
}

func (egressTrackTestStream) Write([]byte) (int, error) { return 0, nil }

type egressTrackTestContext struct {
	id     string
	ssrc   pion.SSRC
	codec  pion.RTPCodecParameters
	writer pion.TrackLocalWriter
}

func (c egressTrackTestContext) CodecParameters() []pion.RTPCodecParameters {
	return []pion.RTPCodecParameters{c.codec}
}
func (egressTrackTestContext) HeaderExtensions() []pion.RTPHeaderExtensionParameter { return nil }
func (c egressTrackTestContext) SSRC() pion.SSRC                                    { return c.ssrc }
func (egressTrackTestContext) SSRCRetransmission() pion.SSRC                        { return 0 }
func (egressTrackTestContext) SSRCForwardErrorCorrection() pion.SSRC                { return 0 }
func (c egressTrackTestContext) WriteStream() pion.TrackLocalWriter                 { return c.writer }
func (c egressTrackTestContext) ID() string                                         { return c.id }
func (egressTrackTestContext) RTCPReader() interceptor.RTCPReader                   { return nil }

var egressTrackTestCodec = pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}

// bindEgressTrackTest binds track the way a sender does, with pion's
// transport-cc header extension interceptor in the write stream.
func bindEgressTrackTest(t testing.TB, track *egressTrack, id string, ssrc pion.SSRC) (*egressTrackTestSink, egressTrackTestContext) {
	t.Helper()
	factory, err := twcc.NewHeaderExtensionInterceptor()
	if err != nil {
		t.Fatal(err)
	}
	stamper, err := factory.NewInterceptor(id)
	if err != nil {
		t.Fatal(err)
	}
	sink := &egressTrackTestSink{}
	info := &interceptor.StreamInfo{SSRC: uint32(ssrc), RTPHeaderExtensions: []interceptor.RTPHeaderExtension{
		{URI: sdp.TransportCCURI, ID: egressTrackTestTWCCID},
	}}
	context := egressTrackTestContext{
		id:     id,
		ssrc:   ssrc,
		codec:  pion.RTPCodecParameters{RTPCodecCapability: egressTrackTestCodec, PayloadType: 100},
		writer: egressTrackTestStream{writer: stamper.BindLocalStream(info, sink)},
	}
	if _, err := track.Bind(context); err != nil {
		t.Fatal(err)
	}
	return sink, context
}

func newEgressTrackTest(t testing.TB) *egressTrack {
	t.Helper()
	track, err := newEgressTrack(egressTrackTestCodec, "camera", "stream")
	if err != nil {
		t.Fatal(err)
	}
	return track
}

// A forwarded packet costs no allocation of the track's own. pion/webrtc
// v4.2.30's TrackLocalStaticRTP.WriteRTP deep-copies the header for every
// binding: three more allocations per packet per receiver, on top of the one
// the transport-cc stamper makes for its own two-byte payload.
func TestEgressTrackWriteAllocations(t *testing.T) {
	// Not parallel: testing.AllocsPerRun measures process-wide allocations.
	track := newEgressTrackTest(t)
	sink, _ := bindEgressTrackTest(t, track, "receiver", 1234)
	e, source := egressReuseFixture(100, make([]byte, 1100))
	allocs := testing.AllocsPerRun(1000, func() {
		if err := track.WriteRTP(e.packet(source)); err != nil {
			t.Fatal(err)
		}
	})
	if allocs > 1 {
		t.Fatalf("a forwarded packet allocated %v times, want at most the stamper's 1", allocs)
	}
	sent := sink.header(t)
	if got := string(sent.GetExtension(e.midID)); got != "4" {
		t.Fatalf("sent mid = %q, want %q", got, "4")
	}
	if len(sent.GetExtension(egressTrackTestTWCCID)) == 0 {
		t.Fatal("the transport-cc stamper's extension was not sent")
	}
}

// The caller's packet keeps its SSRC, payload type and extensions, and a
// packet with no extensions, which may be shared by every receiver, does not
// get the stamper's extension written into its spare capacity.
func TestEgressTrackLeavesCallerPacketAlone(t *testing.T) {
	t.Parallel()
	track := newEgressTrackTest(t)
	sink, _ := bindEgressTrackTest(t, track, "receiver", 1234)
	var shared [4]rtp.Extension
	packet := &rtp.Packet{
		Header:  rtp.Header{Version: 2, SequenceNumber: 7, SSRC: 1, PayloadType: 96, Extensions: shared[:0]},
		Payload: []byte{1, 2, 3},
	}
	if err := track.WriteRTP(packet); err != nil {
		t.Fatal(err)
	}
	if packet.SSRC != 1 || packet.PayloadType != 96 || len(packet.Extensions) != 0 {
		t.Fatalf("caller's header changed: ssrc %d, pt %d, %d extensions", packet.SSRC, packet.PayloadType, len(packet.Extensions))
	}
	spare := rtp.Header{Extension: true, ExtensionProfile: rtp.ExtensionProfileOneByte, Extensions: shared[:1]}
	if len(spare.GetExtension(egressTrackTestTWCCID)) != 0 {
		t.Fatal("the stamper's extension was written into the caller's spare capacity")
	}
	sent := sink.header(t)
	if sent.SSRC != 1234 || sent.PayloadType != 100 {
		t.Fatalf("sent ssrc %d, pt %d, want the binding's 1234, 100", sent.SSRC, sent.PayloadType)
	}
	if len(sent.GetExtension(egressTrackTestTWCCID)) == 0 {
		t.Fatal("the transport-cc stamper's extension was not sent")
	}
}

// With two bindings the track writes through pion, which gives each its own
// header copy; after one is unbound it writes to the other alone.
func TestEgressTrackSeveralBindings(t *testing.T) {
	t.Parallel()
	track := newEgressTrackTest(t)
	first, firstContext := bindEgressTrackTest(t, track, "first", 1111)
	second, _ := bindEgressTrackTest(t, track, "second", 2222)
	e, source := egressReuseFixture(100, []byte{1, 2, 3})
	if err := track.WriteRTP(e.packet(source)); err != nil {
		t.Fatal(err)
	}
	if first.writes != 1 || second.writes != 1 {
		t.Fatalf("writes = %d and %d, want one each", first.writes, second.writes)
	}
	if a, b := first.header(t).SSRC, second.header(t).SSRC; a != 1111 || b != 2222 {
		t.Fatalf("ssrcs = %d and %d, want each binding's own", a, b)
	}
	if err := track.Unbind(firstContext); err != nil {
		t.Fatal(err)
	}
	if err := track.WriteRTP(e.packet(source)); err != nil {
		t.Fatal(err)
	}
	if first.writes != 1 || second.writes != 2 {
		t.Fatalf("after unbinding the first, writes = %d and %d, want 1 and 2", first.writes, second.writes)
	}
}
