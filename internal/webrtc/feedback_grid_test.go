package webrtc

import (
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	pion "github.com/pion/webrtc/v4"
)

// feedbackTimes builds a peer's interceptor chain as the server does, feeds
// it a received video stream at a packet every 10 ms and returns the times
// at which the chain wrote transport-cc feedback.
func feedbackTimes(t *testing.T, ssrc uint32) <-chan time.Time {
	t.Helper()
	_, registry, _, _, _, _, err := newMediaEngineAndRegistry(&pion.SettingEngine{})
	if err != nil {
		t.Fatal(err)
	}
	built, err := registry.Build("")
	if err != nil {
		t.Fatal(err)
	}
	times := make(chan time.Time, 64)
	built.BindRTCPWriter(interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, _ interceptor.Attributes) (int, error) {
		for _, packet := range packets {
			if _, ok := packet.(*rtcp.TransportLayerCC); ok {
				select {
				case times <- time.Now():
				default:
				}
				break
			}
		}
		return 0, nil
	}))

	const extension = 5
	var sequence uint16
	reader := built.BindRemoteStream(&interceptor.StreamInfo{
		SSRC: ssrc, ClockRate: 90000, MimeType: pion.MimeTypeVP8, PayloadType: 96,
		RTPHeaderExtensions: []interceptor.RTPHeaderExtension{{URI: sdp.TransportCCURI, ID: extension}},
	}, interceptor.RTPReaderFunc(func(buf []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
		sequence++
		packet := rtp.Packet{
			Header:  rtp.Header{Version: 2, PayloadType: 96, SSRC: ssrc, SequenceNumber: sequence, Timestamp: uint32(sequence) * 900},
			Payload: []byte{0x10, 1, 2, 3},
		}
		transport, err := (&rtp.TransportCCExtension{TransportSequence: sequence}).Marshal()
		if err != nil {
			return 0, nil, err
		}
		if err := packet.SetExtension(extension, transport); err != nil {
			return 0, nil, err
		}
		n, err := packet.MarshalTo(buf)
		return n, attributes, err
	}))

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 1500)
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			if _, _, err := reader.Read(buf, interceptor.Attributes{}); err != nil {
				t.Errorf("read: %v", err)
				return
			}
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		<-done
		_ = built.Close()
	})
	return times
}

// Every peer sends congestion feedback every 100 ms. With a ticker of its
// own each peer did so at the phase it happened to join at, and the server
// woke for each of them; on the process's grid they all send at the same
// moments (internal/tickgrid). A peer that starts in the middle of another's
// interval must send with it, not half an interval later.
func TestPeersSendCongestionFeedbackAtTheSameMoments(t *testing.T) {
	const (
		interval = 100 * time.Millisecond
		rounds   = 5
		// Two goroutines woken by one tick write within microseconds of each
		// other; separate tickers would be about 45 ms apart here.
		together = 20 * time.Millisecond
	)
	first := feedbackTimes(t, 0x1000)
	receive := func(times <-chan time.Time, who string) time.Time {
		t.Helper()
		select {
		case at := <-times:
			return at
		case <-time.After(10 * interval):
			t.Fatalf("no feedback from the %s peer", who)
			return time.Time{}
		}
	}
	receive(first, "first")
	time.Sleep(45 * time.Millisecond)
	second := feedbackTimes(t, 0x2000)

	// Start comparing from a tick both have sent on.
	from := receive(second, "second")
	var mine []time.Time
	for len(mine) < rounds {
		if at := receive(first, "first"); at.After(from.Add(together)) {
			mine = append(mine, at)
		}
	}
	matched := 0
	for range rounds {
		at := receive(second, "second")
		for _, other := range mine {
			if gap := at.Sub(other).Abs(); gap <= together {
				matched++
				break
			}
		}
	}
	// One stalled round on a busy test machine is not a failure; separate
	// tickers match none.
	if matched < rounds-1 {
		t.Fatalf("%d of %d feedback rounds were sent within %v of the other peer's", matched, rounds, together)
	}
}
