package webrtc

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
)

// suppressionStream binds a stream with RTX to a clocked responder, with
// what it writes recorded; refuseNext makes the next resend come back
// refused, as the resend limiter refuses one.
type suppressionStream struct {
	responder  *nackResponder
	clock      *atomic.Int64
	recorder   *nackRecorder
	write      interceptor.RTPWriter
	refuseNext atomic.Bool
}

const suppressionSSRC, suppressionRTXSSRC = 1111, 2222

func newSuppressionStream(t *testing.T) *suppressionStream {
	t.Helper()
	responder, clock := newClockedNackResponder(t)
	s := &suppressionStream{responder: responder, clock: clock, recorder: &nackRecorder{rtxSSRC: suppressionRTXSSRC}}
	recorded := s.recorder.writer()
	s.write = responder.BindLocalStream(&interceptor.StreamInfo{
		SSRC: suppressionSSRC, SSRCRetransmission: suppressionRTXSSRC, PayloadTypeRetransmission: 97,
		RTCPFeedback: []interceptor.RTCPFeedback{plainNack},
	}, interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		if header.SSRC == suppressionRTXSSRC && s.refuseNext.Swap(false) {
			refused, ok := attributes[resendRefusalKey{}].(*bool)
			if !ok {
				t.Error("a resend carried no refusal flag")
				return 0, nil
			}
			*refused = true
			return 0, nil
		}
		return recorded.Write(header, payload, attributes)
	}))
	for seq := uint16(100); seq <= 102; seq++ {
		header := &rtp.Header{Version: 2, PayloadType: 96, SSRC: suppressionSSRC, SequenceNumber: seq}
		if _, err := s.write.Write(header, make([]byte, 100), nil); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (s *suppressionStream) at(now time.Duration) *suppressionStream {
	s.clock.Store(int64(now))
	return s
}

func (s *suppressionStream) resent(seqs ...uint16) []uint16 {
	return resentSequences(s.responder, s.recorder, suppressionSSRC, seqs...)
}

func (s *suppressionStream) rtt() time.Duration {
	s.responder.mu.Lock()
	stream := s.responder.streams[suppressionSSRC]
	s.responder.mu.Unlock()
	stream.mu.Lock()
	defer stream.mu.Unlock()
	return stream.rtt
}

// receiverReport is a report block the receiver would send now about the
// stream, for a sender report sent sinceReport ago that it held for held.
func receiverReport(now time.Time, ssrc uint32, sinceReport, held time.Duration) rtcp.ReceptionReport {
	return rtcp.ReceptionReport{
		SSRC:             ssrc,
		LastSenderReport: ntpCompact(now.Add(-sinceReport)),
		Delay:            uint32(held * (1 << 16) / time.Second),
	}
}

// Before the receiver's first report the round trip is unknown and a packet
// is not resent again for nackResendGap; after that it is.
func TestNackResponderSkipsARepeatWithinTheGap(t *testing.T) {
	t.Parallel()
	s := newSuppressionStream(t)
	start := time.Second
	if got := s.at(start).resent(100); !slices.Equal(got, []uint16{100}) {
		t.Fatalf("the first request for 100 resent %v", got)
	}
	if got := s.at(start+nackResendGap-time.Millisecond).resent(100, 101); !slices.Equal(got, []uint16{101}) {
		t.Fatalf("a request for 100 and 101 just after 100 was resent resent %v, want 101 alone", got)
	}
	if got := s.at(start + nackResendGap).resent(100); !slices.Equal(got, []uint16{100}) {
		t.Fatalf("a request for 100 one gap after its resend resent %v", got)
	}
}

// The round trip comes from the receiver's reports: the time since the sender
// report a block names, less how long the receiver held it, smoothed by 1/8.
// A repeat is skipped for that round trip and nackResendGap.
func TestNackResponderRoundTripFromReports(t *testing.T) {
	t.Parallel()
	s := newSuppressionStream(t)
	now := time.Now()
	s.responder.updateRTT([]rtcp.ReceptionReport{
		receiverReport(now, suppressionSSRC, 100*time.Millisecond, 20*time.Millisecond),
		// Not about a stream of this responder.
		receiverReport(now, 9999, time.Second, 0),
		// No sender report received yet.
		{SSRC: suppressionSSRC},
		// A sender report from the future.
		receiverReport(now, suppressionSSRC, -time.Second, 0),
	}, now)
	if rtt := s.rtt(); rtt < 79*time.Millisecond || rtt > 81*time.Millisecond {
		t.Fatalf("round trip %v after one report of 100 ms held 20, want 80 ms", rtt)
	}
	s.responder.updateRTT([]rtcp.ReceptionReport{receiverReport(now, suppressionSSRC, 160*time.Millisecond, 0)}, now)
	if rtt := s.rtt(); rtt < 89*time.Millisecond || rtt > 91*time.Millisecond {
		t.Fatalf("round trip %v after a second sample of 160 ms, want 90 ms", rtt)
	}

	start := time.Second
	if got := s.at(start).resent(102); !slices.Equal(got, []uint16{102}) {
		t.Fatalf("the first request for 102 resent %v", got)
	}
	gap := s.rtt() + nackResendGap
	if got := s.at(start + gap - 2*time.Millisecond).resent(102); len(got) != 0 {
		t.Fatalf("a request for 102 within the round trip of its resend resent %v", got)
	}
	if got := s.at(start + gap + time.Millisecond).resent(102); !slices.Equal(got, []uint16{102}) {
		t.Fatalf("a request for 102 a round trip after its resend resent %v", got)
	}
}

// A resend the limiter refused never left, so the receiver's next request for
// the packet is answered at once.
func TestNackResponderRefusedResendIsNotARepeat(t *testing.T) {
	t.Parallel()
	s := newSuppressionStream(t)
	s.refuseNext.Store(true)
	if got := s.at(time.Second).resent(100); len(got) != 0 {
		t.Fatalf("a refused resend was written: %v", got)
	}
	if got := s.resent(100); !slices.Equal(got, []uint16{100}) {
		t.Fatalf("the request after a refused resend resent %v", got)
	}
	if got := s.resent(100); len(got) != 0 {
		t.Fatalf("a request right after a resend that went out resent %v", got)
	}
}

// The limiter marks a resend it refuses through the attribute the responder
// sends it with.
func TestResendLimiterMarksARefusedResend(t *testing.T) {
	t.Parallel()
	const ssrc, rtxSSRC = 1111, 2222
	limiter := &resendLimiter{}
	stream := newLimitedStream(limiter, ssrc, rtxSSRC, plainNack)
	for range resendBudgetMax {
		var refused bool
		attributes := interceptor.Attributes{resendRefusalKey{}: &refused}
		if _, err := stream.write.Write(&rtp.Header{Version: 2, SSRC: rtxSSRC}, []byte{1}, attributes); err != nil {
			t.Fatal(err)
		}
		if refused {
			t.Fatal("a resend within the budget was marked refused")
		}
	}
	var refused bool
	attributes := interceptor.Attributes{resendRefusalKey{}: &refused}
	if _, err := stream.write.Write(&rtp.Header{Version: 2, SSRC: rtxSSRC}, []byte{1}, attributes); err != nil {
		t.Fatal(err)
	}
	if !refused {
		t.Fatal("a resend past the budget was not marked refused")
	}
}

// The compact NTP time is the middle 32 bits of the 64-bit NTP timestamp.
func TestNTPCompact(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 18, 12, 0, 0, int(time.Second/4), time.UTC)
	seconds := uint32(at.Unix() + 2208988800)
	if got, want := ntpCompact(at), seconds<<16|1<<14; got != want {
		t.Fatalf("ntpCompact = %#x, want %#x", got, want)
	}
}
