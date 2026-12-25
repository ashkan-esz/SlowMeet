package webrtc

import (
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/logging"
	"github.com/pion/rtp"
)

// earlyGateRun feeds a gate one reading a second.
type earlyGateRun struct {
	gate   earlyResendGate
	second int
	// voices is how many people speak at 120 kbit/s each.
	voices int64
	sent   int64
}

func (r *earlyGateRun) seconds(count int, reading downlinkReading) uint32 {
	for range count {
		r.second++
		// 150 kbit/s of video.
		r.gate.sentBytes.Add(150_000 / 8)
		r.sent += 150_000/8 + r.voices*120_000/8
		reading.sentBytes = r.sent
		reading.window = uint64(r.second)
		r.gate.observe(time.Duration(r.second)*time.Second, reading)
	}
	return r.gate.share.Load()
}

func TestEarlyResendGate(t *testing.T) {
	lossy := downlinkReading{loss10: 50, queueMs: 10, transitUs: 50_000, rate: 700_000, known: true}
	with := func(change func(*downlinkReading)) downlinkReading {
		reading := lossy
		change(&reading)
		return reading
	}

	t.Run("grows step by step where it fits", func(t *testing.T) {
		run := &earlyGateRun{}
		if share := run.seconds(8, lossy); share != 0 {
			t.Fatalf("share after 8 s = %d, want 0 while the level is learned", share)
		}
		if share := run.seconds(20, lossy); share != 4 {
			t.Fatalf("share after 28 s = %d, want all four", share)
		}
		if share := run.seconds(19, with(func(r *downlinkReading) { r.loss10 = 0 })); share != 4 {
			t.Fatalf("share after 19 s without loss = %d, want 4", share)
		}
		if share := run.seconds(3, with(func(r *downlinkReading) { r.loss10 = 0 })); share != 0 {
			t.Fatalf("share after 22 s without loss = %d, want 0", share)
		}
	})

	for name, reading := range map[string]downlinkReading{
		"no loss":         with(func(r *downlinkReading) { r.loss10 = 5 }),
		"no room":         with(func(r *downlinkReading) { r.rate = 400_000 }),
		"rate not known":  with(func(r *downlinkReading) { r.rate = 0 }),
		"a queue":         with(func(r *downlinkReading) { r.queueMs = 60 }),
		"no measurement":  with(func(r *downlinkReading) { r.known = false }),
		"already waiting": with(func(r *downlinkReading) { r.queueMs = 300 }),
	} {
		t.Run("stays off with "+name, func(t *testing.T) {
			if share := (&earlyGateRun{}).seconds(120, reading); share != 0 {
				t.Fatalf("share = %d, want 0", share)
			}
		})
	}

	for name, waiting := range map[string]downlinkReading{
		"queue":   with(func(r *downlinkReading) { r.queueMs = 100 }),
		"transit": with(func(r *downlinkReading) { r.transitUs += 50_000 }),
	} {
		t.Run("ends at once on a rising "+name+" and waits longer each time", func(t *testing.T) {
			run := &earlyGateRun{}
			run.seconds(30, lossy)
			if share := run.seconds(1, waiting); share != 0 {
				t.Fatalf("share = %d, want 0", share)
			}
			if share := run.seconds(58, lossy); share != 0 {
				t.Fatalf("share = %d within a minute of the failure, want 0", share)
			}
			if share := run.seconds(20, lossy); share != 4 {
				t.Fatalf("share = %d after the wait, want 4", share)
			}
			run.seconds(1, waiting)
			if share := run.seconds(118, lossy); share != 0 {
				t.Fatalf("share = %d within two minutes of the second failure, want 0", share)
			}
			run.seconds(150, lossy)
			run.seconds(1, waiting)
			if share := run.seconds(80, lossy); share != 4 {
				t.Fatalf("share = %d after copies that had fitted for long, want the short wait again", share)
			}
		})
	}

	t.Run("counts every voice in the room", func(t *testing.T) {
		if share := (&earlyGateRun{voices: 2}).seconds(40, lossy); share != 4 {
			t.Fatalf("share with two voices = %d, want 4: 540 of 700 kbit/s", share)
		}
		if share := (&earlyGateRun{voices: 3}).seconds(40, lossy); share != 0 {
			t.Fatalf("share with three voices = %d, want 0: 660 of 700 kbit/s and no margin", share)
		}
	})

	t.Run("a small rise ends it only when it lasts", func(t *testing.T) {
		run := &earlyGateRun{}
		run.seconds(30, lossy)
		small := with(func(r *downlinkReading) { r.transitUs += 30_000 })
		if share := run.seconds(1, small); share != 4 {
			t.Fatalf("share after one raised window = %d, want 4", share)
		}
		run.seconds(1, lossy)
		if share := run.seconds(2, small); share != 0 {
			t.Fatalf("share after two in a row = %d, want 0", share)
		}
	})
}

func TestEarlyResendShareAndBound(t *testing.T) {
	gate := &earlyResendGate{}
	count := func(share uint32, packets, size int, at time.Duration) (taken int) {
		gate.share.Store(share)
		for range packets {
			if gate.take(at, size) {
				taken++
			}
		}
		return taken
	}
	for _, share := range []uint32{0, 1, 2, 4} {
		if taken := count(share, 40, 100, time.Duration(share+1)*time.Second); taken != int(share)*10 {
			t.Errorf("share %d of 40 packets = %d", share, taken)
		}
	}
	if taken := count(4, 1000, 1000, time.Minute); taken != earlyResendBytesPerSecond/1000 {
		t.Errorf("copies in one second = %d, want the bound of %d", taken, earlyResendBytesPerSecond/1000)
	}
}

// Every packet goes out once more on the RTX stream, the copies spend nothing
// of the budget for requests, and a request is still answered.
func TestEarlyResendSendsEachPacketOnceMore(t *testing.T) {
	const ssrc, rtxSSRC = 1, 2
	responder := newNackResponder(logging.NewDefaultLoggerFactory().NewLogger("nack_responder"))
	responder.meter = newDownlinkMeter()
	defer responder.Close()
	info := &interceptor.StreamInfo{
		SSRC: ssrc, SSRCRetransmission: rtxSSRC, PayloadTypeRetransmission: 97,
		RTCPFeedback: []interceptor.RTCPFeedback{{Type: "nack"}},
	}
	var mu sync.Mutex
	copies := map[uint16]int{}
	limiter := &resendLimiter{}
	written := limiter.BindLocalStream(info, interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, _ interceptor.Attributes) (int, error) {
		if header.SSRC == rtxSSRC {
			mu.Lock()
			copies[uint16(payload[0])<<8|uint16(payload[1])]++
			mu.Unlock()
		}
		return len(payload), nil
	}))
	writer := responder.BindLocalStream(info, written)
	responder.early.share.Store(4)
	// The meter has no feedback here and would end the copies.
	responder.early.checked = time.Hour
	const packets = 20
	for seq := uint16(0); seq < packets; seq++ {
		if _, err := writer.Write(&rtp.Header{Version: 2, SSRC: ssrc, SequenceNumber: seq}, []byte{1, 2, 3}, nil); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		got := len(copies)
		mu.Unlock()
		if got == packets || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	for seq := uint16(0); seq < packets; seq++ {
		if copies[seq] != 1 {
			t.Errorf("packet %d was copied %d times, want once", seq, copies[seq])
		}
	}
	responder.mu.Lock()
	stream := responder.streams[ssrc]
	responder.mu.Unlock()
	resend := nackResends.Get().(*nackResend)
	defer nackResends.Put(resend)
	if _, _, status := stream.load(5, responder.now(), resend); status != nackLoaded {
		t.Errorf("a request right after the copy got status %d, want it answered", status)
	}
}

func TestEarlyResendSpendsNoBudget(t *testing.T) {
	info := &interceptor.StreamInfo{SSRC: 1, SSRCRetransmission: 2, PayloadTypeRetransmission: 97, RTCPFeedback: []interceptor.RTCPFeedback{{Type: "nack"}}}
	limiter := &resendLimiter{}
	passed := 0
	writer := limiter.BindLocalStream(info, interceptor.RTPWriterFunc(func(*rtp.Header, []byte, interceptor.Attributes) (int, error) {
		passed++
		return 0, nil
	}))
	early := true
	attributes := interceptor.Attributes{earlyResendKey{}: &early}
	for range 2 * resendBudgetMax {
		_, _ = writer.Write(&rtp.Header{SSRC: 2}, nil, attributes)
	}
	early = false
	for range 2 * resendBudgetMax {
		_, _ = writer.Write(&rtp.Header{SSRC: 2}, nil, attributes)
	}
	if want := 3 * resendBudgetMax; passed != want {
		t.Errorf("passed %d, want every copy and one full budget of requests: %d", passed, want)
	}
}

// The rate of the slowest link shows in how far apart packets sent together
// arrive, through jitter larger than that and through lost packets.
func TestDownlinkPairRate(t *testing.T) {
	for _, kbit := range []int64{250, 400, 700} {
		meter := newDownlinkMeter()
		if _, ok := meter.pairRate(); ok {
			t.Fatal("a rate without any packets")
		}
		apart := int64(1200*8*1000) / kbit
		sequence, sent, noise := uint16(65000), int64(0), int64(0)
		meter.mu.Lock()
		for frame := range 400 {
			sent += 66_000
			for packet := range int64(2) {
				sequence++
				if frame%20 == 7 && packet == 0 {
					continue
				}
				meter.sizes[int(sequence)%downlinkRingSize].Store(1200)
				meter.recordSentAfter(sequence, time.Duration(sent+packet*50)*time.Microsecond)
				noise = (noise*7919 + 12_345) % 50_000
				sentUs, _ := meter.sentAt(sequence)
				meter.notePairLocked(sequence, sentUs, 1_000_000+sent+packet*apart+noise-25_000)
			}
		}
		meter.mu.Unlock()
		bits, ok := meter.pairRate()
		if !ok || bits < kbit*750 || bits > kbit*1250 {
			t.Errorf("rate of a %d kbit link = %d bits, %v", kbit, bits, ok)
		}
	}
}
