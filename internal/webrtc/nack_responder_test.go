package webrtc

import (
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/nack"
	"github.com/pion/logging"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
)

// nackTestWrite is one packet a responder wrote, as the wire would carry it.
type nackTestWrite struct {
	ssrc        uint32
	wire        string
	padding     bool
	paddingSize uint8
	profile     uint16
}

// nackRecorder records what a responder writes. On the RTX stream the
// sequence number is left out: the library draws it from a random sequencer,
// and resendHeaderCloner numbers every RTX resend again below the responder.
type nackRecorder struct {
	rtxSSRC uint32
	mu      sync.Mutex
	writes  []nackTestWrite
}

func (w nackTestWrite) String() string {
	return fmt.Sprintf("SSRC %d, padding %v of %d, profile %#x, bytes %x", w.ssrc, w.padding, w.paddingSize, w.profile, w.wire)
}

func (r *nackRecorder) writer() interceptor.RTPWriter {
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, _ interceptor.Attributes) (int, error) {
		wire, err := header.Marshal()
		if err != nil {
			return 0, err
		}
		if r.rtxSSRC != 0 && header.SSRC == r.rtxSSRC {
			wire[2], wire[3] = 0, 0
		}
		r.mu.Lock()
		r.writes = append(r.writes, nackTestWrite{
			ssrc: header.SSRC, wire: string(append(wire, payload...)),
			padding: header.Padding, paddingSize: header.PaddingSize, profile: header.ExtensionProfile,
		})
		r.mu.Unlock()
		return len(wire) + len(payload), nil
	})
}

func (r *nackRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.writes)
}

func (r *nackRecorder) snapshot() []nackTestWrite {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.writes)
}

// settleRecorders waits until no recorder has had a write for a while: the
// responders answer each NACK in a goroutine of their own.
func settleRecorders(recorders ...*nackRecorder) {
	total := func() (n int) {
		for _, r := range recorders {
			n += r.count()
		}
		return n
	}
	deadline := time.Now().Add(2 * time.Second)
	last, since := -1, time.Now()
	for time.Now().Before(deadline) {
		if n := total(); n != last {
			last, since = n, time.Now()
		} else if time.Since(since) > 30*time.Millisecond {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// nackTestPacket is one packet of the equivalence script.
type nackTestPacket struct {
	header  rtp.Header
	payload []byte
}

// nackEquivalenceScript is a stream that crosses the sequence number wrap and
// runs past the ring, with gaps, a duplicate, late packets, padding of both
// kinds, extensions of both profiles, CSRCs, nil, empty and oversized
// payloads and a packet of another SSRC.
func nackEquivalenceScript(ssrc uint32) []nackTestPacket {
	const start = 65500
	var script []nackTestPacket
	packet := func(i int, seq uint16) nackTestPacket {
		header := rtp.Header{Version: 2, PayloadType: 96, SSRC: ssrc, SequenceNumber: seq,
			Timestamp: uint32(i) * 3000, Marker: i%5 == 0}
		switch i % 3 {
		case 0:
			_ = header.SetExtension(1, []byte{byte(i), 2, 3})
			_ = header.SetExtension(3, []byte{byte(i >> 8), byte(i)})
		case 1:
			_ = header.SetExtension(5, make([]byte, 20))
		}
		if i%11 == 0 {
			header.CSRC = []uint32{1, uint32(i)}
		}
		var payload []byte
		switch {
		case i%50 == 0:
			payload = nil
		case i%50 == 1:
			payload = []byte{}
		default:
			payload = make([]byte, 1+(i*37)%1460)
			for j := range payload {
				payload[j] = byte(i + j)
			}
		}
		switch {
		case i%13 == 0:
			header.Padding, header.PaddingSize = true, byte(1+i%7)
		case i%17 == 0 && len(payload) > 0:
			// Padding left in the payload, its length in the last byte.
			header.Padding = true
			payload[len(payload)-1] = byte(min(len(payload), 1+i%9))
		}
		return nackTestPacket{header: header, payload: payload}
	}
	for i := 0; i < 1200; i++ {
		seq := uint16(start + i)
		if i%97 == 50 {
			continue // a gap, filled late below for some
		}
		script = append(script, packet(i, seq))
		switch i {
		case 10:
			// A duplicate of the newest.
			script = append(script, packet(i+1, seq))
		case 160:
			// The gap at 147 filled late.
			script = append(script, packet(i, seq-(160-147)))
		case 300:
			// A packet far behind, whose slot holds a recent one.
			script = append(script, packet(i, seq-1500))
		case 400:
			over := packet(i, seq+1)
			over.payload = make([]byte, nackMaxPayload+1)
			script = append(script, over)
		case 500:
			other := packet(i, seq)
			other.header.SSRC = ssrc + 1000
			script = append(script, other)
		case 700:
			// Padding left in the payload of an empty packet: on the RTX
			// stream the library reads its length from the prefix.
			empty := packet(i, seq+1)
			empty.header.Padding, empty.header.PaddingSize = true, 0
			empty.payload = nil
			script = append(script, empty)
		case 600:
			// Padding whose length is longer than the packet.
			bad := packet(i, seq+1)
			bad.header.Padding, bad.header.PaddingSize = true, 0
			bad.payload = []byte{0xff}
			script = append(script, bad)
		}
	}
	// A jump of more than the ring, then on from there.
	for i := 0; i < 20; i++ {
		script = append(script, packet(1200+i, uint16(start+1200+3000+i)))
	}
	return script
}

// nackEquivalenceRequests are the NACKs sent after each part of the script:
// for packets held, skipped, filled late, duplicated, overwritten, too old,
// not yet sent and across the wrap.
func nackEquivalenceRequests(ssrc uint32, part int) []*rtcp.TransportLayerNack {
	const start = 65500
	request := func(seqs ...uint16) *rtcp.TransportLayerNack {
		return &rtcp.TransportLayerNack{SenderSSRC: 1, MediaSSRC: ssrc, Nacks: rtcp.NackPairsFromSequenceNumbers(seqs)}
	}
	at := func(offsets ...int) []uint16 {
		seqs := make([]uint16, len(offsets))
		for i, offset := range offsets {
			seqs[i] = uint16(start + offset)
		}
		return seqs
	}
	if part == 0 {
		return []*rtcp.TransportLayerNack{
			request(at(0, 1, 2, 3, 13, 26, 35, 36, 37)...),
			request(at(10, 11, 50, 51, 147, 148, 160)...),
			request(at(250, 251, 252, 253, 254, 255, 256, 257, 258, 259, 260, 261, 262, 263, 264, 265, 266)...),
			request(at(300, 301, 320, 340)...),
			request(uint16(start+300-1500), uint16(start+300-1500+1024)),
			request(at(399, 400, 401, 402)...),
			request(at(499, 500, 501, 599, 600, 601)...),
			request(at(0, 640, 641, 700, 1000)...),
			{SenderSSRC: 1, MediaSSRC: ssrc + 1000, Nacks: rtcp.NackPairsFromSequenceNumbers(at(500))},
		}
	}
	return []*rtcp.TransportLayerNack{
		request(at(0, 100, 175, 176, 177, 178, 1199)...),
		request(at(1199+3000, 1200+3000, 1201+3000, 1219+3000, 1220+3000)...),
		request(at(1200+3000-1023, 1200+3000-1024, 1200+3000-2000)...),
		request(at(1210+3000, 1211+3000, 1212+3000, 1213+3000, 1214+3000, 1215+3000, 1216+3000, 1217+3000)...),
	}
}

// The responder must write exactly what the library's wrote, for the same
// packets and the same NACKs: the same packets found, in the same order, as
// the same bytes, on a stream with RTX and on one without.
func TestNackResponderMatchesLibrary(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		rtxSSRC uint32
	}{{"with RTX", 2222}, {"without RTX", 0}} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			const ssrc = 1111
			info := &interceptor.StreamInfo{SSRC: ssrc, RTCPFeedback: []interceptor.RTCPFeedback{plainNack}}
			if test.rtxSSRC != 0 {
				info.SSRCRetransmission, info.PayloadTypeRetransmission = test.rtxSSRC, 97
			}
			factory, err := nack.NewResponderInterceptor()
			if err != nil {
				t.Fatal(err)
			}
			library, err := factory.NewInterceptor("")
			if err != nil {
				t.Fatal(err)
			}
			ours, err := nackResponderFactory{}.NewInterceptor("")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = library.Close(), ours.Close() })

			responders := []interceptor.Interceptor{library, ours}
			recorders := make([]*nackRecorder, 2)
			writers := make([]interceptor.RTPWriter, 2)
			readers := make([]interceptor.RTCPReader, 2)
			var request atomic.Pointer[[]byte]
			for i, responder := range responders {
				recorders[i] = &nackRecorder{rtxSSRC: test.rtxSSRC}
				writers[i] = responder.BindLocalStream(info, recorders[i].writer())
				readers[i] = responder.BindRTCPReader(interceptor.RTCPReaderFunc(
					func(buf []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
						return copy(buf, *request.Load()), attributes, nil
					}))
			}
			script := nackEquivalenceScript(ssrc)
			parts := [][]nackTestPacket{script[:700], script[700:]}
			resends := 0
			for part, packets := range parts {
				for _, packet := range packets {
					var errs [2]string
					for i, writer := range writers {
						// Each writer gets its own copy: the responders must not
						// depend on what the caller does with it afterwards.
						header := packet.header.Clone()
						payload := slices.Clone(packet.payload)
						if _, err := writer.Write(&header, payload, nil); err != nil {
							errs[i] = err.Error()
						}
					}
					if errs[0] != errs[1] {
						t.Fatalf("packet %d: the library's write returned %q, ours %q", packet.header.SequenceNumber, errs[0], errs[1])
					}
				}
				for n, nack := range nackEquivalenceRequests(ssrc, part) {
					raw, err := nack.Marshal()
					if err != nil {
						t.Fatal(err)
					}
					request.Store(&raw)
					before := recorders[1].count()
					for _, reader := range readers {
						if _, _, err := reader.Read(make([]byte, 1500), nil); err != nil {
							t.Fatal(err)
						}
					}
					settleRecorders(recorders...)
					want, got := recorders[0].snapshot(), recorders[1].snapshot()
					resends += len(got) - before
					if len(want) != len(got) {
						t.Fatalf("part %d NACK %d: the library wrote %d packets in all, ours %d", part, n, len(want), len(got))
					}
					for i := range want {
						if want[i] != got[i] {
							t.Fatalf("part %d NACK %d: write %d differs:\nlibrary %v\nours    %v", part, n, i, want[i], got[i])
						}
					}
				}
			}
			if resends < 50 {
				t.Fatalf("only %d packets resent: the script no longer exercises the resend path", resends)
			}
			t.Logf("%d packets written by each, %d of them resends", recorders[1].count(), resends)
		})
	}
}

// newClockedNackResponder returns a responder whose clock the test sets.
func newClockedNackResponder(t *testing.T) (*nackResponder, *atomic.Int64) {
	t.Helper()
	responder := newNackResponder(logging.NewDefaultLoggerFactory().NewLogger("nack_responder"))
	clock := &atomic.Int64{}
	responder.now = func() time.Duration { return time.Duration(clock.Load()) }
	t.Cleanup(func() { _ = responder.Close() })
	return responder, clock
}

// heldPackets counts the packets a stream's ring still holds.
func heldPackets(responder *nackResponder, ssrc uint32) int {
	responder.mu.Lock()
	stream := responder.streams[ssrc]
	responder.mu.Unlock()
	stream.mu.Lock()
	defer stream.mu.Unlock()
	held := 0
	if stream.ring.slots == nil {
		return 0
	}
	for i := range stream.ring.slots {
		if stream.ring.slots[i].buf != nil {
			held++
		}
	}
	return held
}

// resentSequences reports which of seqs a NACK for them has resent.
func resentSequences(responder *nackResponder, recorder *nackRecorder, ssrc uint32, seqs ...uint16) []uint16 {
	before := recorder.count()
	responder.resendPackets(&rtcp.TransportLayerNack{MediaSSRC: ssrc, Nacks: rtcp.NackPairsFromSequenceNumbers(seqs)})
	var got []uint16
	for _, write := range recorder.snapshot()[before:] {
		// The RTX prefix carries the original sequence number.
		header := rtp.Header{}
		n, err := header.Unmarshal([]byte(write.wire))
		if err != nil {
			panic(err)
		}
		got = append(got, uint16(write.wire[n])<<8|uint16(write.wire[n+1]))
	}
	return got
}

// A packet is kept for the retention window from when a newer one went out,
// which is when a receiver can first find it missing, and let go of after
// that, on the next packet or by the sweep. The newest packet is kept: it
// cannot have been found missing yet.
func TestNackResponderReleasesPacketsPastRetention(t *testing.T) {
	t.Parallel()
	const ssrc, rtxSSRC = 1111, 2222
	responder, clock := newClockedNackResponder(t)
	recorder := &nackRecorder{rtxSSRC: rtxSSRC}
	write := responder.BindLocalStream(&interceptor.StreamInfo{
		SSRC: ssrc, SSRCRetransmission: rtxSSRC, PayloadTypeRetransmission: 97,
		RTCPFeedback: []interceptor.RTCPFeedback{plainNack},
	}, recorder.writer())
	send := func(seq uint16, at time.Duration) {
		t.Helper()
		clock.Store(int64(at))
		header := &rtp.Header{Version: 2, PayloadType: 96, SSRC: ssrc, SequenceNumber: seq}
		if _, err := write.Write(header, make([]byte, 100), nil); err != nil {
			t.Fatal(err)
		}
	}

	// A quiet stream: the next packet five seconds after the first.
	send(100, 0)
	send(101, 5*time.Second)
	clock.Store(int64(5*time.Second + nackRetention - time.Millisecond))
	if got := resentSequences(responder, recorder, ssrc, 100); !slices.Equal(got, []uint16{100}) {
		t.Fatalf("packet 100, found missing just under the window ago, resent %v", got)
	}
	clock.Store(int64(5*time.Second + nackRetention))
	if got := resentSequences(responder, recorder, ssrc, 100); len(got) != 0 {
		t.Fatalf("packet 100, past the window since the packet after it, resent %v", got)
	}
	clock.Store(int64(time.Hour))
	responder.sweep(nil)
	if got := resentSequences(responder, recorder, ssrc, 101); !slices.Equal(got, []uint16{101}) {
		t.Fatalf("the newest packet, an hour after it, resent %v", got)
	}

	// A low layer at 15 packets a second, then idle: the packets go as they
	// pass the window, and the sweep takes what is left but the newest.
	base := time.Hour
	const packets = 900 // a minute, longer than the window
	for i := 0; i < packets; i++ {
		send(uint16(102+i), base+time.Duration(i)*time.Second/15)
	}
	last := base + (packets-1)*time.Second/15
	want := int(nackRetention.Seconds() * 15)
	if held := heldPackets(responder, ssrc); held < want || held > want+2 {
		t.Fatalf("a stream of 15 packets a second holds %d packets; want the last %v, about %d", held, nackRetention, want)
	}
	clock.Store(int64(last + nackRetention + time.Second))
	responder.sweep(nil)
	if held := heldPackets(responder, ssrc); held != 1 {
		t.Fatalf("an idle stream holds %d packets after the sweep, want only the newest", held)
	}
	newest := uint16(102 + packets - 1)
	if got := resentSequences(responder, recorder, ssrc, newest-1, newest); !slices.Equal(got, []uint16{newest}) {
		t.Fatalf("after the sweep, a NACK for %d and %d resent %v, want the newest, %d", newest-1, newest, got, newest)
	}

	// A late packet can be found missing at once, so its window starts when
	// it is sent; the walk passes its slot again although it had moved on.
	now := last + time.Minute
	send(800, now)
	send(801, now)
	send(799, now+time.Second)
	if got := resentSequences(responder, recorder, ssrc, 799, 800); !slices.Equal(got, []uint16{799, 800}) {
		t.Fatalf("a late packet and its neighbour resent %v", got)
	}
	clock.Store(int64(now + time.Second + nackRetention))
	responder.sweep(nil)
	if held := heldPackets(responder, ssrc); held != 1 {
		t.Fatalf("%d packets held once the late one is past the window, want only the newest", held)
	}
}

// heapPerStream returns how many heap bytes each of streams streams holds
// once write has sent them their packets.
func heapPerStream(t *testing.T, streams int, responder interceptor.Interceptor, write func(writers []interceptor.RTPWriter)) float64 {
	t.Helper()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&before)
	writers := make([]interceptor.RTPWriter, streams)
	discard := interceptor.RTPWriterFunc(func(*rtp.Header, []byte, interceptor.Attributes) (int, error) { return 0, nil })
	for i := range writers {
		writers[i] = responder.BindLocalStream(&interceptor.StreamInfo{
			SSRC: uint32(1000 + i), SSRCRetransmission: uint32(5000 + i), PayloadTypeRetransmission: 97,
			RTCPFeedback: []interceptor.RTCPFeedback{plainNack},
		}, discard)
	}
	write(writers)
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(writers)
	runtime.KeepAlive(responder)
	return (float64(after.HeapAlloc) - float64(before.HeapAlloc)) / float64(streams)
}

// sendNackTestStream writes packets packets to each writer, with payloads of
// payloadSize bytes and two header extensions, as a browser's video packets
// have, tick apart on clock (when one is given).
func sendNackTestStream(t *testing.T, writers []interceptor.RTPWriter, packets, payloadSize int, clock *atomic.Int64, tick time.Duration) {
	t.Helper()
	payload := make([]byte, payloadSize)
	for i := 0; i < packets; i++ {
		if clock != nil {
			clock.Add(int64(tick))
		}
		for s, writer := range writers {
			header := &rtp.Header{Version: 2, PayloadType: 96, SSRC: uint32(1000 + s), SequenceNumber: uint16(i), Timestamp: uint32(i) * 3000}
			_ = header.SetExtension(2, []byte{1, 2, 3})
			_ = header.SetExtension(4, []byte{byte(i >> 8), byte(i)})
			if _, err := writer.Write(header, payload, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// The library's responder held about 1.8 MB for every stream, at any rate and
// for as long as the stream lived. A stream now holds what it sent in the
// retention window, at most 1024 packets, each in a buffer of about its size;
// one that went idle holds its ring of slots and its newest packet.
func TestNackResponderHeapPerStream(t *testing.T) {
	const streams, packets = 10, 3000
	library := func() interceptor.Interceptor {
		factory, err := nack.NewResponderInterceptor()
		if err != nil {
			t.Fatal(err)
		}
		responder, err := factory.NewInterceptor("")
		if err != nil {
			t.Fatal(err)
		}
		return responder
	}
	for _, payloadSize := range []int{100, 1200} {
		responder := library()
		perStream := heapPerStream(t, streams, responder, func(writers []interceptor.RTPWriter) {
			sendNackTestStream(t, writers, packets, payloadSize, nil, 0)
		})
		_ = responder.Close()
		t.Logf("library responder, %d-byte payloads: %.2f MB per stream", payloadSize, perStream/1e6)
	}

	for _, test := range []struct {
		name        string
		payloadSize int
		rate        int
		most        float64
	}{
		{"camera at 150 packets a second", 1200, 150, 1.45e6},
		{"small packets at 150 packets a second", 100, 150, 0.4e6},
		// 30 s of 15 packets a second is about 450 packets.
		{"low layer at 15 packets a second", 1200, 15, 0.75e6},
	} {
		responder, clock := newClockedNackResponder(t)
		perStream := heapPerStream(t, streams, responder, func(writers []interceptor.RTPWriter) {
			sendNackTestStream(t, writers, packets, test.payloadSize, clock, time.Second/time.Duration(test.rate))
		})
		t.Logf("%s, %d-byte payloads: %.3f MB per stream", test.name, test.payloadSize, perStream/1e6)
		if perStream > test.most {
			t.Errorf("%s: %.3f MB per stream, want at most %.3f MB", test.name, perStream/1e6, test.most/1e6)
		}
		// Idle past the window: the sweep leaves the slots and the newest
		// packet.
		var before, after runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&before)
		clock.Add(int64(nackRetention + time.Second))
		responder.sweep(nil)
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&after)
		idle := perStream - (float64(before.HeapAlloc)-float64(after.HeapAlloc))/streams
		t.Logf("%s, idle past the window: %.3f MB per stream", test.name, idle/1e6)
		if idle > 64e3 {
			t.Errorf("%s: an idle stream holds %.3f MB, want at most 0.064 MB", test.name, idle/1e6)
		}
		runtime.KeepAlive(responder)
		_ = responder.Close()
	}
}

// A viewer is bound a stream for each simulcast layer of a camera and sent one
// at a time. A stream that has sent nothing holds no ring of slots, and one
// that sent and was unbound holds nothing either.
func TestNackResponderStreamThatNeverSendsHoldsNoSlots(t *testing.T) {
	const streams = 200
	responder, _ := newClockedNackResponder(t)
	perStream := heapPerStream(t, streams, responder, func([]interceptor.RTPWriter) {})
	t.Logf("bound stream that never sent: %.1f KB", perStream/1e3)
	if perStream > 4e3 {
		t.Errorf("a bound stream that never sent holds %.1f KB, want at most 4 KB", perStream/1e3)
	}
	for i := 0; i < streams; i++ {
		if held := heldPackets(responder, uint32(1000+i)); held != 0 {
			t.Fatalf("stream %d holds %d packets before sending any", i, held)
		}
	}

	// The ring is allocated by the first packet and let go of on unbind.
	writer := responder.BindLocalStream(&interceptor.StreamInfo{
		SSRC: 7, RTCPFeedback: []interceptor.RTCPFeedback{plainNack},
	}, interceptor.RTPWriterFunc(func(*rtp.Header, []byte, interceptor.Attributes) (int, error) { return 0, nil }))
	if _, err := writer.Write(&rtp.Header{Version: 2, SSRC: 7, SequenceNumber: 1}, []byte{1}, nil); err != nil {
		t.Fatal(err)
	}
	responder.mu.Lock()
	stream := responder.streams[7]
	responder.mu.Unlock()
	stream.mu.Lock()
	allocated := stream.ring.slots != nil
	stream.mu.Unlock()
	if !allocated {
		t.Fatal("no ring after the first packet")
	}
	responder.UnbindLocalStream(&interceptor.StreamInfo{SSRC: 7})
	stream.mu.Lock()
	released := stream.ring.slots == nil
	stream.mu.Unlock()
	if !released {
		t.Fatal("the ring is kept after unbind")
	}
}

func BenchmarkNackResponderStore(b *testing.B) {
	responder := newNackResponder(logging.NewDefaultLoggerFactory().NewLogger("nack_responder"))
	defer func() { _ = responder.Close() }()
	write := responder.BindLocalStream(&interceptor.StreamInfo{
		SSRC: 1111, SSRCRetransmission: 2222, PayloadTypeRetransmission: 97,
		RTCPFeedback: []interceptor.RTCPFeedback{plainNack},
	}, interceptor.RTPWriterFunc(func(*rtp.Header, []byte, interceptor.Attributes) (int, error) { return 0, nil }))
	header := &rtp.Header{Version: 2, PayloadType: 96, SSRC: 1111}
	_ = header.SetExtension(2, []byte{1, 2, 3})
	payload := make([]byte, 1200)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		header.SequenceNumber = uint16(i)
		if _, err := write.Write(header, payload, nil); err != nil {
			b.Fatal(err)
		}
	}
}
