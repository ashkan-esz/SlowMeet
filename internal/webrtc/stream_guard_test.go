package webrtc

import (
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor/pkg/twcc"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/transport/v5/packetio"
	pion "github.com/pion/webrtc/v4"
)

func marshalRTCP(t *testing.T, packets ...rtcp.Packet) []byte {
	t.Helper()
	raw, err := rtcp.Marshal(packets)
	if err != nil {
		t.Fatalf("marshal RTCP: %v", err)
	}
	return raw
}

// senderReport is what a publisher sends about each of its streams about
// once a second: a sender report and its SDES.
func senderReport(t *testing.T, ssrc uint32) []byte {
	t.Helper()
	return marshalRTCP(t,
		&rtcp.SenderReport{SSRC: ssrc, NTPTime: 1 << 40, RTPTime: 9000, PacketCount: 10, OctetCount: 1000},
		&rtcp.SourceDescription{Chunks: []rtcp.SourceDescriptionChunk{{
			Source: ssrc,
			Items:  []rtcp.SourceDescriptionItem{{Type: rtcp.SDESCNAME, Text: "publisher-cname"}},
		}}})
}

// Nothing reads the RTCP the participant sends about its own streams, or on
// ids nobody negotiated, so each such stream used to keep what was sent up
// to 100 KB, out of the peer's budget. Those streams keep nothing now, and
// are still counted and refused past maxRTCPReadStreams. The RTCP of the
// server's own media ids is what the router relays, so it is kept for it.
func TestUnreadRTCPStreamsKeepNothingAndStayLimited(t *testing.T) {
	const mainSSRC, rtxSSRC = 0x1000, 0x1001
	for _, test := range []struct {
		name     string
		ssrcs    []uint32
		keeps    bool  // a written packet can be read back
		counted  int64 // RTCP streams counted toward the limit
		own      int64 // RTCP streams on the server's own ids
		refused  bool  // the last stream is refused
		exceeded string
	}{
		{name: "publisher ids", ssrcs: []uint32{0x2000, 0x2001}, counted: 2},
		// The refused stream's buffer is closed at once, which uncounts it.
		{name: "past the limit", ssrcs: []uint32{0x2000, 0x2001, 0x2002}, counted: 2, refused: true, exceeded: "rtcp"},
		{name: "server media id", ssrcs: []uint32{mainSSRC}, keeps: true, own: 1},
		{name: "server retransmission id", ssrcs: []uint32{rtxSSRC}, own: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			guard := newStreamGuard()
			guard.maxRTCP = 2
			guard.ownStream(mainSSRC, rtxSSRC)
			exceeded := make(chan string, 1)
			guard.onExceeded = func(kind string, _ int64) { exceeded <- kind }

			buffers := make([]io.ReadWriteCloser, 0, len(test.ssrcs))
			for _, ssrc := range test.ssrcs {
				buffers = append(buffers, guard.newBuffer(packetio.RTCPBufferPacket, ssrc))
			}
			packet := senderReport(t, test.ssrcs[0])
			for i, buffer := range buffers {
				refused := test.refused && i == len(buffers)-1
				for range 200 {
					n, err := buffer.Write(packet)
					if refused {
						if err == nil {
							t.Fatalf("stream %d past the limit took a packet", i)
						}
						break
					}
					if err != nil || n != len(packet) {
						t.Fatalf("stream %d write = %d, %v; want %d, nil", i, n, err, len(packet))
					}
				}
			}
			if got := guard.rtcp.Load(); got != test.counted {
				t.Fatalf("%d RTCP streams counted, want %d", got, test.counted)
			}
			if got := guard.ownRTCP.Load(); got != test.own {
				t.Fatalf("%d RTCP streams on own ids, want %d", got, test.own)
			}
			buffered := guard.buffered.Load()
			if test.keeps {
				if buffered == 0 {
					t.Fatal("the relayed stream kept nothing")
				}
				got := make([]byte, 1500)
				if n, err := buffers[0].Read(got); err != nil || n != len(packet) {
					t.Fatalf("relayed stream read = %d, %v; want %d", n, err, len(packet))
				}
			} else if buffered != 0 {
				t.Fatalf("unread RTCP streams hold %d bytes, want 0", buffered)
			}
			if test.exceeded != "" {
				select {
				case kind := <-exceeded:
					if kind != test.exceeded {
						t.Fatalf("limit reported %q, want %q", kind, test.exceeded)
					}
				case <-time.After(time.Second):
					t.Fatal("limit not reported")
				}
			}

			// A read on a stream that keeps nothing waits, as on an empty
			// buffer, until the stream is closed.
			read := make(chan error, 1)
			go func() {
				_, err := buffers[len(buffers)-1].Read(make([]byte, 1500))
				read <- err
			}()
			if !test.keeps && !test.refused {
				select {
				case err := <-read:
					t.Fatalf("read on an open stream returned %v", err)
				case <-time.After(50 * time.Millisecond):
				}
			}
			for _, buffer := range buffers {
				_ = buffer.Close()
			}
			select {
			case <-read:
			case <-time.After(time.Second):
				t.Fatal("read did not end when the stream closed")
			}
			if guard.rtcp.Load() != 0 || guard.ownRTCP.Load() != 0 || guard.buffered.Load() != 0 {
				t.Fatalf("after close: %d counted, %d own, %d bytes", guard.rtcp.Load(), guard.ownRTCP.Load(), guard.buffered.Load())
			}
			if _, err := buffers[0].Write(packet); err == nil {
				t.Fatal("a closed stream took a packet")
			}
		})
	}
}

// A browser's transport-cc feedback names one media SSRC, and the library
// hands it only to that id's read stream. When it names one of the server's
// retransmission streams, which no sender reads, the guard passes it to the
// downlink meter and keeps nothing.
func TestTransportCCOnARetransmissionIDReachesTheDownlinkMeter(t *testing.T) {
	const mainSSRC, rtxSSRC = 0x1000, 0x1001
	guard := newStreamGuard()
	meter := newDownlinkMeter()
	guard.onFeedback = meter.onFeedback
	guard.ownStream(mainSSRC, rtxSSRC)
	buffer := guard.newBuffer(packetio.RTCPBufferPacket, rtxSSRC)
	defer buffer.Close()

	recorder := twcc.NewRecorder(1)
	const count, lostEvery = 40, 10
	for index := range count {
		sequence := uint16(100 + index)
		sentAt := meter.start.Add(time.Duration(index) * 5 * time.Millisecond)
		meter.recordSent(sequence, sentAt)
		// The last packet arrives: feedback reports up to the newest one
		// that did.
		if index%lostEvery != lostEvery/2 {
			recorder.Record(rtxSSRC, sequence, sentAt.Add(20*time.Millisecond).Sub(meter.start).Microseconds()+1_000_000)
		}
	}
	feedback := recorder.BuildFeedbackPacket()
	if len(feedback) != 1 {
		t.Fatalf("recorder built %d feedback packets, want 1", len(feedback))
	}
	if got := feedback[0].(*rtcp.TransportLayerCC).MediaSSRC; got != rtxSSRC {
		t.Fatalf("feedback names %#x, want the retransmission id %#x", got, rtxSSRC)
	}
	// Behind a receiver report, as in a compound packet.
	packet := marshalRTCP(t, &rtcp.ReceiverReport{SSRC: 7}, feedback[0])
	if n, err := buffer.Write(packet); err != nil || n != len(packet) {
		t.Fatalf("write = %d, %v", n, err)
	}

	account := downlinkAccountOf(meter)
	if account.lost != count/lostEvery || account.received != count-count/lostEvery {
		t.Fatalf("meter counted %v, want %d lost and %d received", account, count/lostEvery, count-count/lostEvery)
	}
	if got := meter.feedbackCount(); got != 1 {
		t.Fatalf("meter accounted %d feedbacks, want 1", got)
	}
	if got := guard.rtxFeedback.Load(); got != 1 {
		t.Fatalf("%d feedbacks counted on retransmission ids, want 1", got)
	}
	if got := guard.buffered.Load(); got != 0 {
		t.Fatalf("retransmission RTCP stream holds %d bytes, want 0", got)
	}
	// RTCP without transport-cc changes nothing.
	if _, err := buffer.Write(senderReport(t, 7)); err != nil {
		t.Fatalf("write report: %v", err)
	}
	if got := guard.rtxFeedback.Load(); got != 1 {
		t.Fatalf("%d feedbacks counted after a report alone, want 1", got)
	}
}

// Over a real connection: the server sends a video track with a
// retransmission stream, and the viewer's transport-cc feedback names that
// stream. Before the guard read it, the feedback sat unread in the stream's
// buffer and the download measurement never saw it.
func TestViewerFeedbackOnTheRetransmissionStreamIsMeasured(t *testing.T) {
	server, err := newPeerWithPortRange(pion.Configuration{}, 0, 0, false, "")
	if err != nil {
		t.Fatalf("server peer: %v", err)
	}
	defer server.Close()
	client, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("client peer: %v", err)
	}
	defer client.Close()
	track, err := pion.NewTrackLocalStaticRTP(pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8}, "video", "server")
	if err != nil {
		t.Fatalf("server track: %v", err)
	}
	sender, err := server.AddTrack(track)
	if err != nil {
		t.Fatalf("server add track: %v", err)
	}
	rtxSSRC := uint32(sender.GetParameters().Encodings[0].RTX.SSRC)
	if rtxSSRC == 0 {
		t.Fatal("server sender has no retransmission stream")
	}
	var arrived atomic.Bool
	client.OnTrack(func(remote *pion.TrackRemote, _ *pion.RTPReceiver) {
		arrived.Store(true)
		go func() {
			buf := make([]byte, 1500)
			for {
				if _, _, err := remote.Read(buf); err != nil {
					return
				}
			}
		}()
	})
	serverOffers(t, server, client)

	deadline := time.Now().Add(10 * time.Second)
	var sequence uint16
	for !arrived.Load() {
		if time.Now().After(deadline) {
			t.Fatal("client never received the track")
		}
		sequence++
		_ = track.WriteRTP(&rtp.Packet{
			Header:  rtp.Header{Version: 2, SequenceNumber: sequence, Timestamp: uint32(sequence) * 3000},
			Payload: make([]byte, 100),
		})
		time.Sleep(20 * time.Millisecond)
	}

	// What a browser's feedback looks like when the last packet it got
	// before sending it came on the retransmission stream.
	recorder := twcc.NewRecorder(1)
	for index := uint16(0); time.Now().Before(deadline) && server.streams.rtxFeedback.Load() == 0; index++ {
		recorder.Record(rtxSSRC, 30000+index, int64(index)*20_000)
		if err := client.WriteRTCP(recorder.BuildFeedbackPacket()); err != nil {
			t.Fatalf("client write feedback: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if server.streams.rtxFeedback.Load() == 0 {
		t.Fatal("feedback on the retransmission stream never reached the guard")
	}
	if server.downlink.feedbackCount() == 0 {
		t.Fatal("the downlink meter accounted no feedback")
	}
	if got := server.streams.rtcp.Load(); got != 0 {
		t.Fatalf("%d RTCP streams counted toward the limit, want 0", got)
	}
}

// A publisher sends a sender report and SDES on each of its streams about
// once a second, and nothing on the server reads them: at about 80 bytes a
// second a stream, each filled its 100 KB buffer in twenty minutes. The
// stream is still opened and counted; it keeps nothing.
func TestPublisherSenderReportsAreNotKept(t *testing.T) {
	pair := newUndeclaredPair(t, pairOptions{})
	defer pair.close()
	publisherSSRC := uint32(pair.sender.GetParameters().Encodings[0].SSRC)
	before := pair.server.streams.buffered.Load()
	report := []rtcp.Packet{
		&rtcp.SenderReport{SSRC: publisherSSRC, NTPTime: 1 << 40, RTPTime: 9000, PacketCount: 10, OctetCount: 1000},
		&rtcp.SourceDescription{Chunks: []rtcp.SourceDescriptionChunk{{
			Source: publisherSSRC,
			Items:  []rtcp.SourceDescriptionItem{{Type: rtcp.SDESCNAME, Text: "publisher-cname"}},
		}}},
	}
	const reports = 300
	for range reports {
		if err := pair.client.WriteRTCP(report); err != nil {
			t.Fatalf("client write report: %v", err)
		}
	}
	// A report on an id nobody negotiated follows them. The library reads a
	// connection's RTCP in order on one goroutine, so once the marker's
	// stream is counted, next to the publisher's, every report before it has
	// been handled. Nothing else here opens an RTCP stream on the server.
	marker := []rtcp.Packet{&rtcp.SenderReport{SSRC: publisherSSRC ^ 0x80000000, NTPTime: 1 << 40}}
	if err := pair.client.WriteRTCP(marker); err != nil {
		t.Fatalf("client write marker: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for pair.server.streams.rtcp.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("marker report never reached the server: %d RTCP streams counted", pair.server.streams.rtcp.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Each report is a few dozen bytes; 300 kept would be over 10 KB.
	after := pair.server.streams.buffered.Load()
	t.Logf("buffered %d bytes before %d sender reports, %d after; %d RTCP streams counted",
		before, reports, after, pair.server.streams.rtcp.Load())
	if after-before > 1000 {
		t.Fatalf("server kept %d bytes of %d sender reports nobody reads", after-before, reports)
	}
}
