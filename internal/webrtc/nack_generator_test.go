package webrtc

import (
	"fmt"
	"io"
	"math/bits"
	"math/rand"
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
	for _, request := range generator.appendRequests(nil, 1, make([]uint16, nackLogSize), nackTestClock.next()) {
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
		return len(generator.appendRequests(nil, 1, scratch, start.Add(after)))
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
	requests := generator.appendRequests(nil, 1, scratch, start.Add(120*time.Millisecond))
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
	if len(generator.appendRequests(nil, 1, scratch, start)) != 1 {
		t.Fatal("the first look did not ask")
	}
	if len(generator.appendRequests(nil, 1, scratch, start.Add(nackRetry-3*time.Millisecond))) != 1 {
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

// A look that finds packets missing on several streams writes all their
// requests in one compound RTCP packet: one write, one SRTCP datagram,
// instead of one for each stream.
func TestNackGeneratorWritesOneLooksRequestsTogether(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(1)
	generator.interval = time.Millisecond
	ssrcs := []uint32{0x1001, 0x1002, 0x1003}
	for _, ssrc := range ssrcs {
		nackTestStream(t, generator, ssrc)(10, 12)
	}
	// The losses are in before the loop starts, so its first look finds
	// all three.
	writes := make(chan []uint32, 8)
	generator.BindRTCPWriter(interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, _ interceptor.Attributes) (int, error) {
		// Copied: the generator reuses the slice once the write returns.
		var media []uint32
		for _, packet := range packets {
			if nack, ok := packet.(*rtcp.TransportLayerNack); ok {
				media = append(media, nack.MediaSSRC)
			}
		}
		writes <- media
		return 0, nil
	}))

	var first []uint32
	select {
	case first = <-writes:
	case <-time.After(2 * time.Second):
		t.Fatal("no request written")
	}
	if err := generator.Close(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(first)
	if !slices.Equal(first, ssrcs) {
		t.Fatalf("the first write carried requests for %x; want all of %x in one write", first, ssrcs)
	}
	// With a limit of one, every request was in that write.
	if len(writes) != 0 {
		t.Fatalf("%d more writes after the one that carried every request", len(writes))
	}
}

// One look's requests go out together, and split only where together they
// would pass the batch size; none is lost, reordered or written empty.
func TestWriteNackBatchesSplitsOnlyPastTheBatchSize(t *testing.T) {
	t.Parallel()
	// A request with the most pairs a stream's log can give: 136 bytes.
	widest := func(ssrc uint32) *rtcp.TransportLayerNack {
		var sequences []uint16
		for sequence := uint16(0); sequence < nackLogSize; sequence += 17 {
			sequences = append(sequences, sequence)
		}
		return &rtcp.TransportLayerNack{MediaSSRC: ssrc, Nacks: rtcp.NackPairsFromSequenceNumbers(sequences)}
	}
	if size := widest(0).MarshalSize(); size != 136 {
		t.Fatalf("the widest request is %d bytes; the batch size comment assumes 136", size)
	}
	perBatch := nackBatchBytes / 136
	for _, test := range []struct {
		name     string
		requests int
		writes   []int
	}{
		{"none", 0, nil},
		{"one", 1, []int{1}},
		{"a publisher's camera layers and screen share", 4, []int{4}},
		{"exactly one batch", perBatch, []int{perBatch}},
		{"one past a batch", perBatch + 1, []int{perBatch, 1}},
		{"more than two batches", 2*perBatch + 3, []int{perBatch, perBatch, 3}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var requests []*rtcp.TransportLayerNack
			for i := range test.requests {
				requests = append(requests, widest(uint32(i)))
			}
			var writes []int
			var order []uint32
			writer := interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, _ interceptor.Attributes) (int, error) {
				raw, err := rtcp.Marshal(packets)
				if err != nil {
					t.Fatal(err)
				}
				if len(raw) > nackBatchBytes {
					t.Fatalf("wrote %d bytes in one write; the batch size is %d", len(raw), nackBatchBytes)
				}
				writes = append(writes, len(packets))
				for _, packet := range packets {
					order = append(order, packet.(*rtcp.TransportLayerNack).MediaSSRC)
				}
				return len(raw), nil
			})
			batch := make([]rtcp.Packet, 0, 2)
			for look := range 2 {
				writes, order = nil, nil
				batch = writeNackBatches(writer, requests, batch)
				if !slices.Equal(writes, test.writes) {
					t.Fatalf("look %d wrote batches of %v; want %v", look, writes, test.writes)
				}
				for i, ssrc := range order {
					if ssrc != uint32(i) {
						t.Fatalf("look %d wrote the requests in the order %v", look, order)
					}
				}
				if len(order) != test.requests {
					t.Fatalf("look %d wrote %d requests; want %d", look, len(order), test.requests)
				}
				if len(batch) != 0 || slices.ContainsFunc(batch[:cap(batch)], func(packet rtcp.Packet) bool { return packet != nil }) {
					t.Fatalf("look %d left %d requests in the reused batch", look, len(batch))
				}
			}
		})
	}
}

// nackTimedTest drives one stream of a generator on a clock of its own:
// packets are lost, asked for at looks, and resent after a time the test
// chooses.
type nackTimedTest struct {
	t         *testing.T
	generator *nackGenerator
	deliver   func(sequences ...uint16)
	now       time.Time
	next      uint16
	scratch   []uint16
}

func newNackTimedTest(t *testing.T) *nackTimedTest {
	t.Helper()
	test := &nackTimedTest{
		t: t, generator: newNackGenerator(5), now: time.Unix(1_800_000_000, 0),
		next: 100, scratch: make([]uint16, nackLogSize),
	}
	test.generator.now = func() time.Time { return test.now }
	test.deliver = nackTestStream(t, test.generator, nackTestSSRC)
	test.deliver(test.next)
	test.next++
	return test
}

// lose lets the stream go on by two packets, the first of which is lost.
func (n *nackTimedTest) lose() uint16 {
	lost := n.next
	n.deliver(lost + 1)
	n.next += 2
	return lost
}

// look returns what one look of the generator asks for now.
func (n *nackTimedTest) look() []uint16 {
	var sequences []uint16
	for _, request := range n.generator.appendRequests(nil, 1, n.scratch, n.now) {
		for _, pair := range request.Nacks {
			sequences = append(sequences, pair.PacketList()...)
		}
	}
	return sequences
}

// loseAndAsk loses a packet and has the generator ask for it.
func (n *nackTimedTest) loseAndAsk() uint16 {
	n.t.Helper()
	lost := n.lose()
	if got := n.look(); !slices.Equal(got, []uint16{lost}) {
		n.t.Fatalf("asked for %v; want the lost packet %d", got, lost)
	}
	return lost
}

// resend loses a packet, has it asked for, and brings its resend after took.
func (n *nackTimedTest) resend(took time.Duration) {
	n.t.Helper()
	lost := n.loseAndAsk()
	n.now = n.now.Add(took)
	n.generator.markArrived(nackTestSSRC, lost)
	n.now = n.now.Add(time.Second)
}

// requestTimes loses a packet whose resends never come and returns how long
// after the first request each later one is made, with a look every
// nackInterval for half a second.
func (n *nackTimedTest) requestTimes() []time.Duration {
	n.t.Helper()
	n.loseAndAsk()
	asked := n.now
	var times []time.Duration
	for after := nackInterval; after <= 500*time.Millisecond; after += nackInterval {
		n.now = asked.Add(after)
		if len(n.look()) > 0 {
			times = append(times, after)
		}
	}
	return times
}

// B35: one resend in ten is lost itself on 10 % upload loss, and its packet
// waited the whole retry time for the second request. While the resends of
// a stream are quick, the second request comes after the early retry time.
// Only the second: every later one waits the retry time, so the requests
// are not all spent at once (B32).
func TestNackGeneratorAsksASecondTimeSoonerWhileResendsAreQuick(t *testing.T) {
	t.Parallel()
	test := newNackTimedTest(t)
	test.resend(30 * time.Millisecond)

	want := []time.Duration{nackEarlyRetry, nackEarlyRetry + nackRetry, nackEarlyRetry + 2*nackRetry, nackEarlyRetry + 3*nackRetry}
	if got := test.requestTimes(); !slices.Equal(got, want) {
		t.Fatalf("asked again %v after the first request; want %v", got, want)
	}
}

// The early second request is for a link on which a resend is back within
// that time. Resends are quick while at least half of the stream's latest
// sixteen came within the early retry time, counted from the first request
// for each: a few that came at once by chance on a slow link (seen on a
// round trip of 160 ms) do not make it quick, and a stream that has had no
// resend yet is not quick.
func TestNackGeneratorAsksEarlyOnlyWhileHalfTheLatestResendsWereQuick(t *testing.T) {
	t.Parallel()
	const quick, slow = 30 * time.Millisecond, 150 * time.Millisecond
	type resends struct {
		count int
		took  time.Duration
	}
	for _, test := range []struct {
		name    string
		resends []resends
		want    time.Duration
	}{
		{"no resend yet", nil, nackRetry},
		{"quick resends", []resends{{3, quick}}, nackEarlyRetry},
		{"slow resends", []resends{{3, slow}}, nackRetry},
		{"resends that took the early retry time itself", []resends{{3, nackEarlyRetry}}, nackRetry},
		{"seven quick among the latest sixteen", []resends{{16, slow}, {7, quick}}, nackRetry},
		{"eight quick among the latest sixteen", []resends{{16, slow}, {8, quick}}, nackEarlyRetry},
		{"a quick link that turned slow", []resends{{16, quick}, {9, slow}}, nackRetry},
		{"a slow link that turned quick", []resends{{40, slow}, {16, quick}}, nackEarlyRetry},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			timed := newNackTimedTest(t)
			for _, step := range test.resends {
				for range step.count {
					timed.resend(step.took)
				}
			}
			if got := timed.requestTimes(); len(got) == 0 || got[0] != test.want {
				t.Fatalf("asked again %v after the first request; want the second request after %v", got, test.want)
			}
		})
	}
}

// Only a resend the generator asked for says how quick the link is: a
// packet that came before it was asked for, or that came on the stream
// itself after all, took no request to come.
func TestNackGeneratorTimesOnlyResendsItAskedFor(t *testing.T) {
	t.Parallel()
	test := newNackTimedTest(t)
	for range 4 {
		// Came as a resend before any look had asked for it.
		test.generator.markArrived(nackTestSSRC, test.lose())
		test.now = test.now.Add(time.Second)
		// Asked for, then came late on the stream itself, and is reported
		// again as a resend.
		lost := test.loseAndAsk()
		test.deliver(lost)
		test.generator.markArrived(nackTestSSRC, lost)
		test.now = test.now.Add(time.Second)
	}
	if got := test.requestTimes(); len(got) == 0 || got[0] != nackRetry {
		t.Fatalf("asked again %v after the first request; want %v, with no resend timed", got, nackRetry)
	}
}

// A packet that comes on the stream after the log has moved a whole log
// size past it (a duplicate, or one held up on the way) has the place in
// the log of a number one log size newer. Entered there, it made that
// number count as arrived, and a packet that was lost was never asked for.
func TestNackGeneratorAsksForAPacketAfterOneFromBehindTheLogCame(t *testing.T) {
	t.Parallel()
	generator := newNackGenerator(3)
	deliver := nackTestStream(t, generator, nackTestSSRC)
	const lost = 1600
	for sequence := uint16(1000); sequence <= 1700; sequence++ {
		if sequence != lost {
			deliver(sequence)
		}
	}
	deliver(lost - nackLogSize) // again, 612 behind the newest

	if got := asked(generator, nackTestSSRC); !slices.Equal(got, []uint16{lost}) {
		t.Fatalf("asked for %v after a packet from behind the log came; want %d alone", got, lost)
	}
}

// nackLogNewests are the newest numbers the log tests run at: one far from
// the wrap, two whose log reaches back over it, and the two beside it.
var nackLogNewests = []uint16{5000, 600, 300, 0, 65535}

// nackLogWithNewest returns a log that has reached the given number with
// every other number it covers missing: the stream began 700 numbers
// earlier and nothing came in between.
func nackLogWithNewest(t *testing.T, newest uint16) *nackReceiveLog {
	t.Helper()
	log := &nackReceiveLog{}
	log.add(newest - 700)
	log.add(newest)
	oldest := newest - (nackLogSize - 1)
	if got := log.missing(make([]uint16, nackLogSize)); len(got) != nackLogSize-1 || got[0] != oldest {
		t.Fatalf("the log under test misses %d numbers, the first after %d; want the %d from %d",
			len(got), log.lastConsecutive, nackLogSize-1, oldest)
	}
	return log
}

// The log covers the newest number and the nackLogSize-1 before it. A
// number further behind is not in it and must leave it as it is. 65536 is a
// multiple of the log size, so a number keeps its place across the wrap.
func TestNackReceiveLogIgnoresANumberBehindWhatItCovers(t *testing.T) {
	t.Parallel()
	for _, newest := range nackLogNewests {
		for _, behind := range []uint16{
			// A whole number of log sizes behind is the place of the newest
			// number itself, which has arrived: nothing to hide there, but
			// the log must not move either.
			nackLogSize, 2 * nackLogSize, sequenceHalf,
			nackLogSize + 1, 700, 2*nackLogSize - 1, sequenceHalf - 1,
		} {
			t.Run(fmt.Sprintf("newest %d, %d behind", newest, behind), func(t *testing.T) {
				t.Parallel()
				log := nackLogWithNewest(t, newest)
				before := *log
				scratch := make([]uint16, nackLogSize)
				want := slices.Clone(log.missing(scratch))

				log.add(newest - behind)

				got := log.missing(scratch)
				if shared := newest - behind%nackLogSize; shared != newest && !slices.Contains(got, shared) {
					t.Fatalf("%d, which is %d behind the newest, was entered in the place of %d: that one is no longer missing",
						newest-behind, behind, shared)
				}
				if !slices.Equal(got, want) {
					t.Fatalf("%d numbers are missing after a number %d behind the newest; want the same %d", len(got), behind, len(want))
				}
				if *log != before {
					t.Fatalf("a number %d behind the newest changed the log", behind)
				}
			})
		}
	}
}

// The oldest number the log covers is nackLogSize-1 behind the newest and
// is entered like any other. It is also the furthest behind the first gap
// can be.
func TestNackReceiveLogEntersTheOldestNumberItCovers(t *testing.T) {
	t.Parallel()
	for _, newest := range nackLogNewests {
		t.Run(fmt.Sprintf("newest %d", newest), func(t *testing.T) {
			t.Parallel()
			log := nackLogWithNewest(t, newest)
			oldest := newest - (nackLogSize - 1)

			log.add(oldest)

			got := log.missing(make([]uint16, nackLogSize))
			if slices.Contains(got, oldest) {
				t.Fatalf("%d, the oldest number the log covers, is still missing after it came", oldest)
			}
			if len(got) != nackLogSize-2 || log.lastConsecutive != oldest {
				t.Fatalf("the log misses %d numbers, the first after %d; want %d, the first after %d",
					len(got), log.lastConsecutive, nackLogSize-2, oldest)
			}
		})
	}
}

// Whatever comes in whatever order, the log misses exactly the numbers it
// covers that did not come while it covered them, and its first gap stays
// within what it covers. The second is what lets the log ignore every
// number behind that: the packet that closes the first gap is never one of
// them. If the first gap could fall further behind, it would stay open
// here and the missing numbers would differ.
func TestNackReceiveLogMissesWhatDidNotComeWhileItCoveredIt(t *testing.T) {
	t.Parallel()
	for _, first := range []int{1000, 65000, 0} {
		t.Run(fmt.Sprintf("from %d", first), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewSource(int64(first) + 1)) // #nosec G404 -- a test's fixed sequence
			var log nackReceiveLog
			log.add(uint16(first))
			// The numbers are counted here without the wrap.
			arrived := map[int]bool{first: true}
			newest := first
			oldestCovered := func() int { return max(first, newest-nackLogSize) + 1 }
			scratch := make([]uint16, nackLogSize)

			for step := range 6000 {
				var number int
				switch choice := random.Intn(100); {
				case choice < 40:
					number = newest + 1
				case choice < 60:
					number = newest + 1 + random.Intn(8)
				case choice < 64:
					number = newest + 1 + random.Intn(2*nackLogSize)
				case choice < 65:
					number = newest + 1 + random.Intn(sequenceHalf-1)
				case choice < 80:
					// Late, on either side of the far end of the log.
					number = newest - random.Intn(nackLogSize+3)
				case choice < 90:
					// From behind the log, as far as a number still counts
					// as behind.
					number = newest - nackLogSize - random.Intn(sequenceHalf-nackLogSize+1)
				default:
					// The packet that closes the first gap, if there is one.
					number = oldestCovered()
					for number < newest && arrived[number] {
						number++
					}
				}

				log.add(uint16(number))
				behind := newest - number
				switch {
				case number > newest:
					arrived[number] = true
					newest = number
				case behind < nackLogSize:
					arrived[number] = true
				}

				if log.end != uint16(newest) {
					t.Fatalf("step %d: after %d the newest number is %d; want %d", step, uint16(number), log.end, uint16(newest))
				}
				if gap := log.end - log.lastConsecutive; gap > nackLogSize {
					t.Fatalf("step %d: after %d the first gap begins %d behind the newest number, further than the log covers",
						step, uint16(number), gap-1)
				}
				var want []uint16
				for missing := oldestCovered(); missing < newest; missing++ {
					if !arrived[missing] {
						want = append(want, uint16(missing))
					}
				}
				if got := log.missing(scratch); !slices.Equal(got, want) {
					var hidden, added []uint16
					for _, sequence := range want {
						if !slices.Contains(got, sequence) {
							hidden = append(hidden, sequence)
						}
					}
					for _, sequence := range got {
						if !slices.Contains(want, sequence) {
							added = append(added, sequence)
						}
					}
					t.Fatalf("step %d: after %d, which is %d behind the newest %d, the log no longer misses %v and newly misses %v",
						step, uint16(number), behind, uint16(newest), hidden, added)
				}
			}
		})
	}
}

// nackReferenceAdd is add as it was while it cleared the slots between the
// newest number and a newer one in a loop, one slot for each number between,
// however far the new one was ahead: up to 32766 slots of a log of 512 for
// one packet. It is kept as what add must still do, slot for slot.
func nackReferenceAdd(l *nackReceiveLog, sequence uint16) {
	if !l.started {
		l.set(sequence)
		l.end = sequence
		l.lastConsecutive = sequence
		l.started = true
		return
	}
	ahead := sequence - l.end
	switch {
	case ahead == 0:
		return
	case ahead < sequenceHalf:
		for between := l.end + 1; between != sequence; between++ {
			l.clear(between)
		}
		l.end = sequence
		if l.lastConsecutive+1 == sequence {
			l.lastConsecutive = sequence
		} else if sequence-l.lastConsecutive > nackLogSize {
			l.lastConsecutive = sequence - nackLogSize
			l.advanceLastConsecutive()
		}
	case l.end-sequence >= nackLogSize:
		return
	case l.lastConsecutive+1 == sequence:
		l.lastConsecutive = sequence
		l.advanceLastConsecutive()
	}
	l.set(sequence)
}

// nackReferenceAddLate is addLate over nackReferenceAdd.
func nackReferenceAddLate(l *nackReceiveLog, sequence uint16) bool {
	if !l.started {
		return false
	}
	if behind := l.end - sequence; behind == 0 || behind >= nackLogSize {
		return false
	}
	missing := !l.has(sequence)
	nackReferenceAdd(l, sequence)
	return missing
}

// nackLogState writes a log out for a failed comparison.
func nackLogState(l nackReceiveLog) string {
	return fmt.Sprintf("newest %d, first gap after %d, slots %016x", l.end, l.lastConsecutive, l.packets)
}

// nackLogArrived is how many slots of a log count as arrived.
func nackLogArrived(l nackReceiveLog) int {
	arrived := 0
	for _, word := range l.packets {
		arrived += bits.OnesCount64(word)
	}
	return arrived
}

// nackLogFills are what a log holds of the numbers behind its newest before
// a jump: all of them, so that every slot is set and a slot left uncleared
// shows; half of them; none.
var nackLogFills = []struct {
	name string
	came func(sequence uint16) bool
}{
	{"every number came", func(uint16) bool { return true }},
	{"every other number came", func(sequence uint16) bool { return sequence%2 == 0 }},
	{"nothing else came", func(uint16) bool { return false }},
}

// A number ahead of the newest leaves the log exactly as the slot by slot
// loop left it, at every distance around the log size and at the furthest
// one that still counts as ahead. The loop cleared the slots of the numbers
// between, ahead-1 of them, and the new number's slot was set after it:
//
//   - nackLogSize-1 ahead, the furthest inside the log: nackLogSize-2 slots
//     cleared, every one but the old newest number's and the new one's. Both
//     count as arrived afterwards, so this jump must not clear the whole log.
//   - nackLogSize ahead: every slot but one cleared, and that one is the old
//     newest number's and the new number's at once.
//   - further: every slot cleared, some more than once.
//
// From nackLogSize ahead on the log holds the new number alone. 65536 is a
// multiple of the log size, so the same holds for a jump across the wrap;
// the newest numbers here put the wrap behind the log, inside it, between
// the old and the new number and beyond both.
func TestNackReceiveLogJumpsAheadAsTheSlotBySlotLoopDid(t *testing.T) {
	t.Parallel()
	aheads := []uint16{sequenceHalf - 2, sequenceHalf - 1}
	for ahead := uint16(1); ahead <= 2*nackLogSize+1; ahead++ {
		aheads = append(aheads, ahead)
	}
	for _, newest := range append([]uint16{65000, 40000}, nackLogNewests...) {
		for _, fill := range nackLogFills {
			t.Run(fmt.Sprintf("newest %d, %s", newest, fill.name), func(t *testing.T) {
				t.Parallel()
				var before nackReceiveLog
				before.add(newest - 700)
				for sequence := newest - 699; sequence != newest; sequence++ {
					if fill.came(sequence) {
						before.add(sequence)
					}
				}
				before.add(newest)

				for _, ahead := range aheads {
					sequence := newest + ahead
					got, want := before, before
					got.add(sequence)
					nackReferenceAdd(&want, sequence)
					if got != want {
						t.Fatalf("after a number %d ahead the log is\n%s\nthe slot by slot loop left\n%s",
							ahead, nackLogState(got), nackLogState(want))
					}
					arrived := nackLogArrived(got)
					if ahead >= nackLogSize && (arrived != 1 || !got.has(sequence)) {
						t.Fatalf("after a number %d ahead %d slots count as arrived; want that of the new number alone", ahead, arrived)
					}
					if ahead == nackLogSize-1 && (arrived != 2 || !got.has(newest) || !got.has(sequence)) {
						t.Fatalf("after a number %d ahead %d slots count as arrived; want those of the old newest number and the new one",
							ahead, arrived)
					}
				}
			})
		}
	}
}

// nackTestJump returns how far ahead of the newest number a number that
// jumps is: mostly beside the log size and its double, where the slots the
// loop cleared stop and start being all of them, otherwise anywhere up to
// just past where a number stops counting as ahead.
func nackTestJump(random *rand.Rand) uint16 {
	switch choice := random.Intn(10); {
	case choice < 4:
		return uint16(nackLogSize - 2 + random.Intn(5))
	case choice < 5:
		return uint16(2*nackLogSize - 1 + random.Intn(3))
	case choice < 7:
		return uint16(1 + random.Intn(3*nackLogSize))
	case choice < 9:
		return uint16(1 + random.Intn(sequenceHalf-1))
	default:
		return uint16(sequenceHalf - 2 + random.Intn(4))
	}
}

// Whatever comes in whatever order, the log is after every number what the
// slot by slot loop made of it: the slots, the newest number and the first
// gap. The streams here are a publisher's with some loss, late packets and
// now and then a jump, and for stretches one that jumps with every packet,
// which is what the loop was costly for.
func TestNackReceiveLogStaysWhatTheSlotBySlotLoopMadeOfIt(t *testing.T) {
	t.Parallel()
	for _, first := range []uint16{1000, 65000, 0, 65535, sequenceHalf} {
		t.Run(fmt.Sprintf("from %d", first), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewSource(int64(first) + 7)) // #nosec G404 -- a test's fixed sequence
			var got, want nackReceiveLog
			got.add(first)
			nackReferenceAdd(&want, first)
			jumping := false
			far, wraps := 0, 0

			for step := range 30000 {
				if jumping && random.Intn(50) == 0 || !jumping && random.Intn(300) == 0 {
					jumping = !jumping
				}
				var sequence uint16
				late := false
				switch choice := random.Intn(100); {
				case jumping || choice < 2:
					sequence = want.end + nackTestJump(random)
				case choice < 70:
					sequence = want.end + 1
				case choice < 85:
					sequence = want.end + 1 + uint16(random.Intn(8))
				case choice < 95:
					// Late, on either side of the far end of the log.
					sequence = want.end - uint16(random.Intn(nackLogSize+3))
				case choice < 99:
					// The same as a resend, which is entered by addLate.
					late = true
					sequence = want.end - uint16(random.Intn(nackLogSize+3))
				default:
					sequence = uint16(random.Intn(1 << 16))
				}
				ahead := sequence - want.end
				if ahead >= nackLogSize && ahead < sequenceHalf {
					far++
					if sequence < want.end {
						wraps++
					}
				}

				if late {
					wasMissing := got.addLate(sequence)
					if wantMissing := nackReferenceAddLate(&want, sequence); wasMissing != wantMissing {
						t.Fatalf("step %d: the resend of %d was missing until now: %t; with the slot by slot loop: %t",
							step, sequence, wasMissing, wantMissing)
					}
				} else {
					got.add(sequence)
					nackReferenceAdd(&want, sequence)
				}
				if got != want {
					t.Fatalf("step %d: after %d, which is %d ahead of the newest, the log is\n%s\nthe slot by slot loop left\n%s",
						step, sequence, ahead, nackLogState(got), nackLogState(want))
				}
			}
			// Without these the comparison would not have met what changed.
			if far < 1000 || wraps < 10 {
				t.Fatalf("only %d numbers jumped a log size or more ahead, %d of them across the wrap; the streams are too tame", far, wraps)
			}
		})
	}
}

// nackAddCost is the time the log takes for one number when each is the
// given step ahead of the last: the best of some rounds, so that a round
// another test or the collector cut into does not count. It also returns the
// log it ended with.
func nackAddCost(step uint16) (time.Duration, nackReceiveLog) {
	const adds = 1000
	var best time.Duration
	var log nackReceiveLog
	for round := range 5 {
		log = nackReceiveLog{}
		sequence := uint16(0)
		log.add(sequence)
		start := time.Now()
		for range adds {
			sequence += step
			log.add(sequence)
		}
		if took := time.Since(start); round == 0 || took < best {
			best = took
		}
	}
	return best / adds, log
}

// The work for one packet is bounded by the size of the log, not by how far
// its number is ahead. A publisher chooses its sequence numbers; one that
// made every packet jump half the sequence space had the log clear 32766
// slots for each, 64 times the 510 of the furthest jump inside a log of 512,
// under the stream's lock (measured: 16 to 17 us a packet against 2 ns for a
// stream in order). The two are timed against each other, so the machine's
// speed and the race detector cancel out; the far jump may take four times
// the jump inside the log, where it took about 64 times.
//
// Not parallel: the parallel tests wait until this one has returned.
func TestNackReceiveLogAFarJumpCostsNoMoreThanTheLogSize(t *testing.T) {
	inside, _ := nackAddCost(nackLogSize - 1)
	far, log := nackAddCost(sequenceHalf - 1)
	if arrived := nackLogArrived(log); arrived != 1 || !log.has(log.end) {
		t.Fatalf("after jumps of half the sequence space %d slots count as arrived; want that of the newest number alone", arrived)
	}
	t.Logf("one number %d ahead takes %v, one %d ahead takes %v", nackLogSize-1, inside, sequenceHalf-1, far)
	if far > 4*max(inside, time.Nanosecond) {
		t.Fatalf("a number %d ahead takes %v, a number %d ahead, the furthest inside the log, takes %v: "+
			"the work grows with the jump, not with the log", sequenceHalf-1, far, nackLogSize-1, inside)
	}
}

// What one number costs the log by how far it is ahead of the last: in
// order, around the log size, and half the sequence space.
func BenchmarkNackReceiveLogAdd(b *testing.B) {
	for _, step := range []uint16{1, nackLogSize - 1, nackLogSize, nackLogSize + 1, sequenceHalf - 1} {
		b.Run(fmt.Sprintf("%d ahead", step), func(b *testing.B) {
			var log nackReceiveLog
			sequence := uint16(0)
			log.add(sequence)
			for b.Loop() {
				sequence += step
				log.add(sequence)
			}
		})
	}
}
