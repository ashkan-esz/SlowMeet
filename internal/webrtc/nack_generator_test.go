package webrtc

import (
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
)

const nackTestSSRC = 0x1234

// nackTestClock gives every look of a test its own time, one retry time
// after the look before it, so a packet asked for at one look is due again
// at the next.
var nackTestClock = &nackLookClock{now: time.Unix(1_700_000_000, 0)}

type nackLookClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *nackLookClock) next() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(nackRetry)
	return c.now
}

// nackTestStream binds a stream that takes NACKs to the generator and
// returns a function that delivers packets with the given sequence numbers
// on it, as the stream's own reader would.
func nackTestStream(t *testing.T, generator *nackGenerator, ssrc uint32) func(sequences ...uint16) {
	t.Helper()
	var next []byte
	reader := generator.BindRemoteStream(
		&interceptor.StreamInfo{SSRC: ssrc, RTCPFeedback: []interceptor.RTCPFeedback{{Type: "nack"}}},
		interceptor.RTPReaderFunc(func(buffer []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
			if next == nil {
				return 0, nil, io.EOF
			}
			return copy(buffer, next), attributes, nil
		}),
	)
	buffer := make([]byte, 1500)
	return func(sequences ...uint16) {
		t.Helper()
		for _, sequence := range sequences {
			raw, err := (&rtp.Packet{Header: rtp.Header{Version: 2, SSRC: ssrc, SequenceNumber: sequence}, Payload: []byte{1}}).Marshal()
			if err != nil {
				t.Fatal(err)
			}
			next = raw
			if _, _, err := reader.Read(buffer, nil); err != nil {
				t.Fatalf("read sequence %d: %v", sequence, err)
			}
		}
	}
}

// asked returns the sequence numbers one look of the generator asks the
// stream's publisher for.
func asked(generator *nackGenerator, ssrc uint32) []uint16 {
	var sequences []uint16
	for _, request := range generator.requests(1, make([]uint16, nackLogSize), nackTestClock.next()) {
		if request.MediaSSRC != ssrc {
			continue
		}
		for _, pair := range request.Nacks {
			sequences = append(sequences, pair.PacketList()...)
		}
	}
	slices.Sort(sequences)
	return sequences
}

func TestNackGeneratorAsksForWhatIsMissingUpToTheLimit(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(3)
	deliver := nackTestStream(t, generator, nackTestSSRC)
	deliver(10, 11, 13, 16) // 12, 14 and 15 are lost

	for look := 1; look <= 3; look++ {
		if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{12, 14, 15}) {
			t.Fatalf("look %d asked for %v; want 12, 14 and 15", look, got)
		}
	}
	if got := asked(generator, nackTestSSRC); len(got) != 0 {
		t.Fatalf("a fourth look asked for %v although the limit is three requests", got)
	}
	// A packet lost later is asked for in its own right.
	deliver(18)
	if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{17}) {
		t.Fatalf("asked for %v after a new loss; want 17 alone", got)
	}
}

// B30: a resend comes on the retransmission stream, not on the stream the
// log reads. Told that it came, the generator does not ask for it again.
func TestNackGeneratorStopsAskingForAPacketMarkedAsArrived(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(3)
	deliver := nackTestStream(t, generator, nackTestSSRC)
	deliver(10, 11, 13, 16)
	if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{12, 14, 15}) {
		t.Fatalf("asked for %v; want 12, 14 and 15", got)
	}

	generator.markArrived(nackTestSSRC, 14)
	if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{12, 15}) {
		t.Fatalf("asked for %v after the resend of 14 came; want 12 and 15", got)
	}
	generator.markArrived(nackTestSSRC, 12)
	generator.markArrived(nackTestSSRC, 15)
	if got := asked(generator, nackTestSSRC); len(got) != 0 {
		t.Fatalf("asked for %v although every resend had come", got)
	}
	// The stream goes on from where it is.
	deliver(17, 19)
	if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{18}) {
		t.Fatalf("asked for %v after the resends; want 18 alone", got)
	}
}

// Only what the log expects can be marked: a number it has not reached, one
// it has left behind, or one of another stream must not move it.
func TestNackGeneratorIgnoresMarksItDoesNotExpect(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(3)
	generator.markArrived(nackTestSSRC, 5) // no such stream yet
	deliver := nackTestStream(t, generator, nackTestSSRC)
	generator.markArrived(nackTestSSRC, 5) // nothing arrived yet
	deliver(1000, 1002)

	generator.markArrived(nackTestSSRC, 1010)             // ahead of the stream
	generator.markArrived(nackTestSSRC, 1000-nackLogSize) // behind the log
	generator.markArrived(nackTestSSRC+1, 1001)           // another stream
	if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{1001}) {
		t.Fatalf("asked for %v; want 1001 alone, untouched by marks the log does not expect", got)
	}
	deliver(1003)
	if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{1001}) {
		t.Fatalf("asked for %v after the stream went on; want 1001 alone", got)
	}
}

// The generator looks more often than it asks again: a packet is asked for
// at the first look after it went missing, and then left for the retry
// time, in which its resend can come back. Looking often without that
// asked for the same packet again before the resend could be there (two
// to three times the resends at a look every 20 ms).
func TestNackGeneratorLeavesAPacketItAskedForUntilTheRetryTime(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(3)
	deliver := nackTestStream(t, generator, nackTestSSRC)
	deliver(10, 12)
	scratch := make([]uint16, nackLogSize)
	start := time.Unix(1_800_000_000, 0)
	requested := func(after time.Duration) int {
		return len(generator.requests(1, scratch, start.Add(after)))
	}

	if requested(0) != 1 {
		t.Fatal("the first look after a packet went missing did not ask for it")
	}
	for _, after := range []time.Duration{20, 40, 60, 80} {
		if requested(after*time.Millisecond) != 0 {
			t.Fatalf("asked again %d ms after the first request, before the retry time", after)
		}
	}
	if requested(100*time.Millisecond) != 1 {
		t.Fatal("did not ask again once the retry time had passed")
	}
	// A packet lost in the meantime is asked for at once, alone.
	deliver(14)
	requests := generator.requests(1, scratch, start.Add(120*time.Millisecond))
	if len(requests) != 1 || len(requests[0].Nacks) != 1 || requests[0].Nacks[0].PacketID != 13 {
		t.Fatalf("a look 20 ms after a retry asked for %+v; want the newly lost packet 13 alone", requests)
	}
}

// A look can come a little early. That must not cost the packet a whole
// look more: half a look of slack is allowed on the retry time.
func TestNackGeneratorAsksAgainAtALookThatComesSlightlyEarly(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(3)
	deliver := nackTestStream(t, generator, nackTestSSRC)
	deliver(10, 12)
	scratch := make([]uint16, nackLogSize)
	start := time.Unix(1_800_000_000, 0)
	if len(generator.requests(1, scratch, start)) != 1 {
		t.Fatal("the first look did not ask")
	}
	if len(generator.requests(1, scratch, start.Add(nackRetry-3*time.Millisecond))) != 1 {
		t.Fatal("a look 3 ms before the retry time did not ask again")
	}
}

// A participant with its camera off has no stream to ask for anything, and
// the generator does not look until one is bound; then it does.
func TestNackGeneratorStartsLookingWhenAStreamIsBound(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(1)
	generator.interval = time.Millisecond
	written := make(chan *rtcp.TransportLayerNack, 4)
	generator.BindRTCPWriter(interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, _ interceptor.Attributes) (int, error) {
		for _, packet := range packets {
			if nack, ok := packet.(*rtcp.TransportLayerNack); ok {
				written <- nack
			}
		}
		return 0, nil
	}))
	t.Cleanup(func() { _ = generator.Close() })
	// Long enough for many looks, had the loop been looking.
	time.Sleep(20 * time.Millisecond)

	deliver := nackTestStream(t, generator, nackTestSSRC)
	deliver(10, 12)
	select {
	case request := <-written:
		if request.MediaSSRC != nackTestSSRC || request.Nacks[0].PacketID != 11 {
			t.Fatalf("wrote %+v; want a request for 11", request)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no request for a packet lost on a stream bound after the generator started")
	}
}

func TestNackGeneratorCountsAcrossTheSequenceWrap(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(2)
	deliver := nackTestStream(t, generator, nackTestSSRC)
	deliver(65533, 65534, 1, 2) // 65535 and 0 are lost

	if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{0, 65535}) {
		t.Fatalf("asked for %v; want 65535 and 0", got)
	}
	generator.markArrived(nackTestSSRC, 65535)
	if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{0}) {
		t.Fatalf("asked for %v after the resend of 65535; want 0 alone", got)
	}
	if got := asked(generator, nackTestSSRC); len(got) != 0 {
		t.Fatalf("asked for %v a third time although the limit is two", got)
	}
}

func TestNackGeneratorForgetsAStreamThatEnded(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(3)
	deliver := nackTestStream(t, generator, nackTestSSRC)
	deliver(10, 12)
	generator.UnbindRemoteStream(&interceptor.StreamInfo{SSRC: nackTestSSRC})
	if got := asked(generator, nackTestSSRC); len(got) != 0 {
		t.Fatalf("asked a stream that had ended for %v", got)
	}
	generator.markArrived(nackTestSSRC, 11) // must not panic or bring it back
}

// The retransmission stream and audio are not asked for anything: neither
// carries the feedback that says its sender resends on request.
func TestNackGeneratorLeavesStreamsWithoutNackAlone(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(3)
	inner := interceptor.RTPReaderFunc(func([]byte, interceptor.Attributes) (int, interceptor.Attributes, error) {
		return 0, nil, io.EOF
	})
	for _, feedback := range [][]interceptor.RTCPFeedback{nil, {{Type: "nack", Parameter: "pli"}}, {{Type: "transport-cc"}}} {
		generator.BindRemoteStream(&interceptor.StreamInfo{SSRC: 77, RTCPFeedback: feedback}, inner)
	}
	generator.mu.Lock()
	bound := len(generator.streams)
	generator.mu.Unlock()
	if bound != 0 {
		t.Fatalf("%d streams without NACK feedback were given a log", bound)
	}
}

// The generator writes its requests through the peer's RTCP writer and
// stops when the peer closes.
func TestNackGeneratorWritesRequestsUntilClosed(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(1)
	generator.interval = nackInterval / 20
	written := make(chan *rtcp.TransportLayerNack, 4)
	generator.BindRTCPWriter(interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, _ interceptor.Attributes) (int, error) {
		for _, packet := range packets {
			if nack, ok := packet.(*rtcp.TransportLayerNack); ok {
				written <- nack
			}
		}
		return 0, nil
	}))
	deliver := nackTestStream(t, generator, nackTestSSRC)
	deliver(10, 12)

	request := <-written
	if request.MediaSSRC != nackTestSSRC || len(request.Nacks) != 1 || request.Nacks[0].PacketID != 11 {
		t.Fatalf("wrote %+v; want one request for 11 on the stream", request)
	}
	if err := generator.Close(); err != nil {
		t.Fatal(err)
	}
	if err := generator.Close(); err != nil {
		t.Fatalf("closing twice: %v", err)
	}
	if len(written) != 0 {
		t.Fatalf("%d more requests for a packet asked for once already, with a limit of one", len(written))
	}
}
