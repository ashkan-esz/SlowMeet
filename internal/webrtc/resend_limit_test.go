package webrtc

import (
	"maps"
	"math/rand"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
)

// limitedStream is one stream bound to a limiter alone, with what the limiter
// lets through counted.
type limitedStream struct {
	limiter *resendLimiter
	write   interceptor.RTPWriter
	passed  atomic.Int64
}

func newLimitedStream(limiter *resendLimiter, ssrc, rtxSSRC uint32, feedback ...interceptor.RTCPFeedback) *limitedStream {
	stream := &limitedStream{limiter: limiter}
	info := &interceptor.StreamInfo{SSRC: ssrc, RTCPFeedback: feedback}
	if rtxSSRC != 0 {
		info.SSRCRetransmission, info.PayloadTypeRetransmission = rtxSSRC, 97
	}
	stream.write = limiter.BindLocalStream(info, interceptor.RTPWriterFunc(
		func(*rtp.Header, []byte, interceptor.Attributes) (int, error) {
			stream.passed.Add(1)
			return 4, nil
		}))
	return stream
}

// send writes one packet and reports whether it went through.
func (s *limitedStream) send(t *testing.T, ssrc uint32, sequence uint16) bool {
	t.Helper()
	before := s.passed.Load()
	if _, err := s.write.Write(&rtp.Header{Version: 2, SSRC: ssrc, SequenceNumber: sequence}, []byte{1, 2, 3, 4}, nil); err != nil {
		t.Fatalf("writing packet %d of SSRC %d: %v", sequence, ssrc, err)
	}
	return s.passed.Load() != before
}

var plainNack = interceptor.RTCPFeedback{Type: "nack"}

// A stream starts with one responder buffer of resends, earns one more with
// each packet it sends and never holds more than a buffer of them. Resends
// earn nothing, or a receiver that asked for enough of them could go on
// asking.
func TestResendLimiterBudget(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		rtxSSRC uint32
	}{{"resends on the RTX stream", 2222}, {"resends on the media stream", 0}} {
		t.Run(test.name, func(t *testing.T) {
			const ssrc = 1111
			resendSSRC := uint32(ssrc)
			if test.rtxSSRC != 0 {
				resendSSRC = test.rtxSSRC
			}
			limiter := &resendLimiter{}
			stream := newLimitedStream(limiter, ssrc, test.rtxSSRC, plainNack)
			if !stream.send(t, ssrc, 100) {
				t.Fatal("the stream's first packet was not sent")
			}
			// The budget was full already: that packet earned nothing.
			for resend := 0; resend < resendBudgetMax; resend++ {
				if !stream.send(t, resendSSRC, 100) {
					t.Fatalf("resend %d of the first %d was refused", resend+1, resendBudgetMax)
				}
			}
			if stream.send(t, resendSSRC, 100) {
				t.Fatalf("resend %d went out with no packet sent since the stream began", resendBudgetMax+1)
			}
			if refused := limiter.refused.Load(); refused != 1 {
				t.Fatalf("refused resends counted = %d, want 1", refused)
			}
			// Ten packets earn ten resends, and no resend earns another.
			for sequence := uint16(101); sequence <= 110; sequence++ {
				if !stream.send(t, ssrc, sequence) {
					t.Fatalf("packet %d was not sent", sequence)
				}
			}
			for resend := 0; resend < 10; resend++ {
				if !stream.send(t, resendSSRC, 105) {
					t.Fatalf("resend %d of ten earned was refused", resend+1)
				}
			}
			if stream.send(t, resendSSRC, 105) {
				t.Fatal("an eleventh resend went out for ten packets sent")
			}
			// However much is sent, no more than one buffer is saved up.
			for sequence := uint16(111); sequence < 111+3*resendBudgetMax; sequence++ {
				if !stream.send(t, ssrc, sequence) {
					t.Fatalf("packet %d was not sent", sequence)
				}
			}
			allowed := 0
			for stream.send(t, resendSSRC, 111+3*resendBudgetMax-1) {
				allowed++
			}
			if allowed != resendBudgetMax {
				t.Fatalf("after %d packets the stream could resend %d, want %d", 3*resendBudgetMax, allowed, resendBudgetMax)
			}
		})
	}
}

// Without an RTX stream a resend carries the number of the packet it repeats,
// and is known by not being newer than what was sent: across the wrap of the
// sequence number as well.
func TestResendLimiterKnowsAResendByItsNumber(t *testing.T) {
	t.Parallel()
	const ssrc = 1111
	limiter := &resendLimiter{}
	stream := newLimitedStream(limiter, ssrc, 0, plainNack)
	stream.send(t, ssrc, 65530)
	for stream.send(t, ssrc, 65530) {
	}
	refused := limiter.refused.Load()
	// 65531 to 4, ten packets, each newer than the one before.
	for step := uint16(1); step <= 10; step++ {
		if !stream.send(t, ssrc, 65530+step) {
			t.Fatalf("packet %d, newer than every one before it, was taken for a resend and refused", 65530+step)
		}
	}
	if got := limiter.refused.Load(); got != refused {
		t.Fatalf("%d of ten new packets across the wrap were refused", got-refused)
	}
	allowed := 0
	for _, sequence := range []uint16{65535, 0, 3, 65531, 4, 2, 1, 65534, 65533, 65532, 4} {
		if stream.send(t, ssrc, sequence) {
			allowed++
		}
	}
	if allowed != 10 {
		t.Fatalf("%d resends went out for ten packets sent, want 10", allowed)
	}
}

// Each stream has its own budget, so one that is asked for everything does
// not take the resends of another; and a stream that answers no NACKs, as
// audio, is left alone.
func TestResendLimiterKeepsStreamsApart(t *testing.T) {
	t.Parallel()
	limiter := &resendLimiter{}
	drained := newLimitedStream(limiter, 1111, 2222, plainNack)
	other := newLimitedStream(limiter, 3333, 4444, plainNack)
	audio := newLimitedStream(limiter, 5555, 0)
	pictureLossOnly := newLimitedStream(limiter, 6666, 0, interceptor.RTCPFeedback{Type: "nack", Parameter: "pli"})
	drained.send(t, 1111, 1)
	other.send(t, 3333, 1)
	for drained.send(t, 2222, 1) {
	}
	if !other.send(t, 4444, 1) {
		t.Fatal("a stream's resend was refused because another stream had spent its own")
	}
	for _, unlimited := range []*limitedStream{audio, pictureLossOnly} {
		for repeat := 0; repeat < 2*resendBudgetMax; repeat++ {
			if !unlimited.send(t, 5555, 7) {
				t.Fatalf("a stream that answers no NACKs had packet %d refused", repeat+1)
			}
		}
	}
}

// The budget is written by the stream's own goroutine and by one goroutine
// per request; run with -race. Whatever the interleaving, no more goes out
// than was earned.
func TestResendLimiterCountsUnderConcurrentResends(t *testing.T) {
	t.Parallel()
	const ssrc, rtxSSRC, packets, askers = 1111, 2222, 4000, 8
	limiter := &resendLimiter{}
	var originals, resends atomic.Int64
	info := &interceptor.StreamInfo{
		SSRC: ssrc, SSRCRetransmission: rtxSSRC, PayloadTypeRetransmission: 97,
		RTCPFeedback: []interceptor.RTCPFeedback{plainNack},
	}
	write := limiter.BindLocalStream(info, interceptor.RTPWriterFunc(
		func(header *rtp.Header, _ []byte, _ interceptor.Attributes) (int, error) {
			if header.SSRC == ssrc {
				originals.Add(1)
			} else {
				resends.Add(1)
			}
			return 4, nil
		}))
	var wait, started sync.WaitGroup
	stop := make(chan struct{})
	for range askers {
		wait.Add(1)
		started.Add(1)
		go func() {
			defer wait.Done()
			started.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_, _ = write.Write(&rtp.Header{Version: 2, SSRC: rtxSSRC}, nil, nil)
				}
			}
		}()
	}
	// On a runner with few CPUs the stream can finish before an asker is
	// scheduled at all, so the askers are let in first, and kept asking
	// after the stream ends until the budget has run dry: with no packet
	// left to earn more, a refusal must come.
	started.Wait()
	for sequence := 0; sequence < packets; sequence++ {
		_, _ = write.Write(&rtp.Header{Version: 2, SSRC: ssrc, SequenceNumber: uint16(sequence)}, nil, nil)
	}
	for deadline := time.Now().Add(10 * time.Second); limiter.refused.Load() == 0 && time.Now().Before(deadline); {
		runtime.Gosched()
	}
	close(stop)
	wait.Wait()
	if got := originals.Load(); got != packets {
		t.Fatalf("%d of the stream's %d packets went out", got, packets)
	}
	if got := resends.Load(); got > packets+resendBudgetMax {
		t.Fatalf("%d resends went out for %d packets sent, more than those and one buffer of %d", got, packets, resendBudgetMax)
	}
	if limiter.refused.Load() == 0 {
		t.Fatal("eight goroutines asking without pause were refused nothing")
	}
}

// floodNack is one RTCP packet asking again for the 17 packets up to newest,
// 172 times over: a NACK packet holds no more pairs, and two of them fill a
// datagram of 1400 bytes.
func floodNack(ssrc uint32, newest uint16) *rtcp.TransportLayerNack {
	pairs := make([]rtcp.NackPair, 172)
	for index := range pairs {
		pairs[index] = rtcp.NackPair{PacketID: newest - 16, LostPackets: 0xffff}
	}
	return &rtcp.TransportLayerNack{MediaSSRC: ssrc, Nacks: pairs}
}

// wireCounts is how many media packets and how many resends reached the wire.
func (c *resendChain) wireCounts(ssrc uint32) (media, resent int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, header := range c.wire {
		if header.SSRC == ssrc {
			media++
		} else {
			resent++
		}
	}
	return media, resent
}

// settle waits until the responder's goroutines have written what they will:
// until nothing more has reached the wire for quiet.
func (c *resendChain) settle(ssrc uint32, quiet time.Duration) (media, resent int) {
	previous, since := -1, time.Now()
	for {
		media, resent = c.wireCounts(ssrc)
		if media+resent != previous {
			previous, since = media+resent, time.Now()
		} else if time.Since(since) > quiet {
			return media, resent
		}
		time.Sleep(time.Millisecond)
	}
}

// answered waits until the responder has started answering a request, the
// count of resends having grown past before, and then until it has done.
// Without it the stream can run ahead of the responder's goroutines on a
// slow runner, and its packets then earn into a budget that is still full.
func (c *resendChain) answered(ssrc uint32, before int) int {
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if _, resent := c.wireCounts(ssrc); resent > before {
			break
		}
	}
	_, resent := c.settle(ssrc, 20*time.Millisecond)
	return resent
}

// A participant that receives a stream and keeps asking for its newest
// packets again, with every request as full as a datagram allows: 300 packets
// a second for five seconds, and ten datagrams of requests a second. Through
// the peer's own chain, with pion's responder answering. Unlimited, each
// datagram drew 5848 resends, 286 000 in all against 1500 packets sent.
func TestResendFloodDrawsNoMoreThanWasSent(t *testing.T) {
	t.Parallel()
	const ssrc, rtxSSRC, packets = 1111, 2222, 1500
	chain := newResendChain(t, ssrc, rtxSSRC)
	asked, resent := 0, 0
	for sequence := uint16(0); sequence < packets; sequence++ {
		chain.send(t, ssrc, sequence)
		if sequence >= 16 && sequence%30 == 29 {
			chain.receive(t, floodNack(ssrc, sequence))
			chain.receive(t, floodNack(ssrc, sequence))
			asked += 2 * 172 * 17
			resent = chain.answered(ssrc, resent)
		}
	}
	media, resent := chain.settle(ssrc, 200*time.Millisecond)
	t.Logf("%d packets sent, %d resends asked for, %d resent: %.2f resends for each packet sent", media, asked, resent, float64(resent)/float64(media))
	if media != packets {
		t.Fatalf("%d of the stream's %d packets reached the wire", media, packets)
	}
	if resent > packets+resendBudgetMax {
		t.Fatalf("%d resends for %d packets sent: more than those and one buffer of %d", resent, packets, resendBudgetMax)
	}
	// The limit is a limit and not a wall: what was earned is still answered.
	if resent < packets {
		t.Fatalf("%d resends for %d packets sent and %d asked for: fewer than were earned", resent, packets, asked)
	}
}

// The same flood through the responder alone, to show what the limiter is
// there for: this is the test above with the limiter left out of the chain,
// and it must draw far more.
func TestResendFloodWithoutTheLimiter(t *testing.T) {
	t.Parallel()
	const ssrc, rtxSSRC, packets = 1111, 2222, 1500
	responder, err := nackResponderFactory{}.NewInterceptor("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = responder.Close() })
	var media, resent atomic.Int64
	info := &interceptor.StreamInfo{
		SSRC: ssrc, SSRCRetransmission: rtxSSRC, PayloadTypeRetransmission: 97,
		RTCPFeedback: []interceptor.RTCPFeedback{plainNack},
		// The flood as it was before repeats were skipped, to show what the
		// limiter alone is there for.
		Attributes: interceptor.Attributes{nackResendGapKey{}: time.Duration(0)},
	}
	write := responder.BindLocalStream(info, interceptor.RTPWriterFunc(
		func(header *rtp.Header, _ []byte, _ interceptor.Attributes) (int, error) {
			if header.SSRC == ssrc {
				media.Add(1)
			} else {
				resent.Add(1)
			}
			return 4, nil
		}))
	requests := make(chan []byte, 256)
	reader := responder.BindRTCPReader(interceptor.RTCPReaderFunc(
		func(buf []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
			return copy(buf, <-requests), attributes, nil
		}))
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 1500)
		for {
			if n, _, err := reader.Read(buf, nil); err != nil || n == 0 {
				return
			}
		}
	}()
	asked := 0
	for sequence := uint16(0); sequence < packets; sequence++ {
		header := &rtp.Header{Version: 2, PayloadType: 96, SSRC: ssrc, SequenceNumber: sequence}
		if _, err := write.Write(header, []byte{0x10, 1, 2, 3}, interceptor.Attributes{}); err != nil {
			t.Fatal(err)
		}
		if sequence >= 16 && sequence%30 == 29 {
			for range 2 {
				raw, err := floodNack(ssrc, sequence).Marshal()
				if err != nil {
					t.Fatal(err)
				}
				requests <- raw
				asked += 172 * 17
			}
		}
	}
	close(requests)
	<-done
	// Until the responder's goroutines have written what they will: some of
	// what was asked for is no longer in its buffer by the time it looks.
	for previous, since := int64(-1), time.Now(); ; time.Sleep(5 * time.Millisecond) {
		if now := resent.Load(); now != previous {
			previous, since = now, time.Now()
		} else if time.Since(since) > 200*time.Millisecond {
			break
		}
	}
	t.Logf("without the limiter: %d packets sent, %d resends asked for, %d resent: %.1f resends for each packet sent",
		media.Load(), asked, resent.Load(), float64(resent.Load())/float64(media.Load()))
	if got := resent.Load(); got < 100*packets {
		t.Fatalf("the responder resent %d for %d packets sent: if it limits resends itself now, the limiter may no longer be needed", got, packets)
	}
}

// A receiver on a download that loses three packets in ten, resends included,
// asks for everything it misses the way a browser does: again after every
// round trip until it has the packet, ten times at most. 300 packets a second
// for ten seconds. Nothing it asks for may be refused.
func TestResendLimiterRefusesNothingAtThirtyPercentLoss(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		rtxSSRC uint32
	}{{"resends on the RTX stream", 2222}, {"resends on the media stream", 0}} {
		t.Run(test.name, func(t *testing.T) {
			const ssrc, packets, roundTrip, tries = 1111, 3000, 15, 10
			limiter := &resendLimiter{}
			random := rand.New(rand.NewSource(7))
			// missing holds what the receiver still lacks and how often it asked.
			missing := map[uint16]int{}
			resendSSRC := uint32(ssrc)
			if test.rtxSSRC != 0 {
				resendSSRC = test.rtxSSRC
			}
			stream := newLimitedStream(limiter, ssrc, test.rtxSSRC, plainNack)
			asked := 0
			for sequence := uint16(0); sequence < packets; sequence++ {
				if !stream.send(t, ssrc, sequence) {
					t.Fatalf("packet %d was not sent", sequence)
				}
				if random.Float64() < 0.3 {
					missing[sequence] = 0
				}
				if sequence%roundTrip != roundTrip-1 {
					continue
				}
				// In the order lost, so the run is the same every time.
				for _, lost := range slices.Sorted(maps.Keys(missing)) {
					count := missing[lost]
					asked++
					if !stream.send(t, resendSSRC, lost) {
						t.Fatalf("the resend of packet %d was refused at packet %d, after %d resends asked for", lost, sequence, asked)
					}
					if random.Float64() >= 0.3 || count+1 == tries {
						delete(missing, lost)
					} else {
						missing[lost] = count + 1
					}
				}
			}
			if refused := limiter.refused.Load(); refused != 0 {
				t.Fatalf("%d resends refused of %d asked for", refused, asked)
			}
			t.Logf("%d packets sent, %d resends asked for (%.2f for each packet sent), none refused",
				packets, asked, float64(asked)/float64(packets))
			if asked < packets*3/10 {
				t.Fatalf("only %d resends asked for of %d packets at 30 %% loss: the test does not ask as it means to", asked, packets)
			}
		})
	}
}

// While the download is overloaded the saved-up budget is given up down to
// overloadedResendBudgetMax, a resend is earned for every
// overloadedResendEarnEvery packets, and no more than
// overloadedResendBudgetMax are held; once it is not, a packet earns one
// again, up to the full buffer.
func TestResendLimiterOnAnOverloadedDownload(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		rtxSSRC uint32
	}{{"resends on the RTX stream", 2222}, {"resends on the media stream", 0}} {
		t.Run(test.name, func(t *testing.T) {
			const ssrc = 1111
			resendSSRC := uint32(ssrc)
			if test.rtxSSRC != 0 {
				resendSSRC = test.rtxSSRC
			}
			limiter := &resendLimiter{}
			stream := newLimitedStream(limiter, ssrc, test.rtxSSRC, plainNack)
			stream.send(t, ssrc, 100)
			drain := func(sequence uint16) int {
				allowed := 0
				for stream.send(t, resendSSRC, sequence) {
					allowed++
				}
				return allowed
			}
			limiter.overloaded.Store(true)
			if got := drain(100); got != overloadedResendBudgetMax {
				t.Fatalf("with a full budget saved up, an overloaded download could draw %d resends, want %d", got, overloadedResendBudgetMax)
			}
			sequence := uint16(101)
			for range 40 {
				stream.send(t, ssrc, sequence)
				sequence++
			}
			if got := drain(sequence - 1); got != 40/overloadedResendEarnEvery {
				t.Fatalf("40 packets on an overloaded download earned %d resends, want %d", got, 40/overloadedResendEarnEvery)
			}
			for range 10 * overloadedResendBudgetMax * overloadedResendEarnEvery {
				stream.send(t, ssrc, sequence)
				sequence++
			}
			if got := drain(sequence - 1); got != overloadedResendBudgetMax {
				t.Fatalf("an overloaded download saved up %d resends, want at most %d", got, overloadedResendBudgetMax)
			}
			limiter.overloaded.Store(false)
			for range 100 {
				stream.send(t, ssrc, sequence)
				sequence++
			}
			if got := drain(sequence - 1); got != 100 {
				t.Fatalf("100 packets once the overload ended earned %d resends, want 100", got)
			}
		})
	}
}

// A peer passes the overload on to its limiter; a nil peer or one built
// without a limiter ignores it.
func TestPeerSetDownlinkOverloaded(t *testing.T) {
	t.Parallel()
	peer, err := NewPeer(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	if peer.DownlinkOverloaded() {
		t.Fatal("a new peer starts overloaded")
	}
	peer.SetDownlinkOverloaded(true)
	if !peer.DownlinkOverloaded() || !peer.resendLimit.overloaded.Load() {
		t.Fatal("SetDownlinkOverloaded(true) did not reach the limiter")
	}
	peer.SetDownlinkOverloaded(false)
	if peer.DownlinkOverloaded() {
		t.Fatal("SetDownlinkOverloaded(false) did not clear it")
	}
	var nilPeer *Peer
	nilPeer.SetDownlinkOverloaded(true)
	new(Peer).SetDownlinkOverloaded(true)
}
