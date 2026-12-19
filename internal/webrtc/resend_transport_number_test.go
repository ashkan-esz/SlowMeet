package webrtc

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/twcc"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	pion "github.com/pion/webrtc/v4"
)

const resendTestExtension = 5

// resendChain is the peer's own interceptor chain bound to one video stream,
// with what it puts on the wire captured.
type resendChain struct {
	meter   *downlinkMeter
	built   interceptor.Interceptor
	write   interceptor.RTPWriter
	rtcp    chan []byte
	mu      sync.Mutex
	wire    []rtp.Header
	payload [][]byte
	report  []*rtcp.SenderReport
}

func newResendChain(t *testing.T, ssrc, rtxSSRC uint32) *resendChain {
	t.Helper()
	_, registry, meter, _, _, _, err := newMediaEngineAndRegistry(&pion.SettingEngine{})
	if err != nil {
		t.Fatal(err)
	}
	built, err := registry.Build("")
	if err != nil {
		t.Fatal(err)
	}
	chain := &resendChain{meter: meter, built: built, rtcp: make(chan []byte, 64)}
	t.Cleanup(func() {
		close(chain.rtcp)
		_ = built.Close()
	})
	built.BindRTCPWriter(interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, _ interceptor.Attributes) (int, error) {
		chain.mu.Lock()
		defer chain.mu.Unlock()
		for _, packet := range packets {
			if report, ok := packet.(*rtcp.SenderReport); ok {
				chain.report = append(chain.report, report)
			}
		}
		return 0, nil
	}))
	chain.write = chain.bind(ssrc, rtxSSRC)
	reader := built.BindRTCPReader(interceptor.RTCPReaderFunc(
		func(buf []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
			return copy(buf, <-chain.rtcp), attributes, nil
		}))
	go func() {
		buf := make([]byte, 1500)
		for {
			n, _, err := reader.Read(buf, nil)
			if err != nil || n == 0 {
				return
			}
		}
	}()
	return chain
}

// bind adds a video stream to the chain, with an RTX stream when rtxSSRC is
// not zero, and returns the writer its packets are sent through.
func (c *resendChain) bind(ssrc, rtxSSRC uint32) interceptor.RTPWriter {
	info := &interceptor.StreamInfo{
		SSRC: ssrc, ClockRate: 90000, MimeType: pion.MimeTypeVP8, PayloadType: 96,
		RTPHeaderExtensions: []interceptor.RTPHeaderExtension{{URI: sdp.TransportCCURI, ID: resendTestExtension}},
		RTCPFeedback:        []interceptor.RTCPFeedback{{Type: "nack"}},
		// These tests are about what each resend carries, so every request
		// is answered, however soon after the last.
		Attributes: interceptor.Attributes{nackResendGapKey{}: time.Duration(0)},
	}
	if rtxSSRC != 0 {
		info.SSRCRetransmission, info.PayloadTypeRetransmission = rtxSSRC, 97
	}
	return c.built.BindLocalStream(info, interceptor.RTPWriterFunc(
		func(header *rtp.Header, payload []byte, _ interceptor.Attributes) (int, error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.wire = append(c.wire, header.Clone())
			c.payload = append(c.payload, append([]byte(nil), payload...))
			return len(payload), nil
		}))
}

func (c *resendChain) send(t *testing.T, ssrc uint32, sequence uint16) {
	t.Helper()
	sendOn(t, c.write, ssrc, sequence)
}

// sendOn writes one media packet through a stream's writer.
func sendOn(t *testing.T, write interceptor.RTPWriter, ssrc uint32, sequence uint16) {
	t.Helper()
	header := &rtp.Header{Version: 2, PayloadType: 96, SSRC: ssrc, SequenceNumber: sequence, Timestamp: uint32(sequence) * 3000}
	if _, err := write.Write(header, []byte{0x10, 1, 2, 3}, interceptor.Attributes{}); err != nil {
		t.Fatal(err)
	}
}

func (c *resendChain) requestResend(t *testing.T, ssrc uint32, sequence uint16) {
	t.Helper()
	c.receive(t, &rtcp.TransportLayerNack{MediaSSRC: ssrc, Nacks: []rtcp.NackPair{{PacketID: sequence}}})
}

// receive hands the chain an RTCP packet from the participant.
func (c *resendChain) receive(t *testing.T, packet rtcp.Packet) {
	t.Helper()
	raw, err := packet.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	c.rtcp <- raw
}

// waitWire returns the first count headers the chain wrote.
func (c *resendChain) waitWire(t *testing.T, count int) []rtp.Header {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.mu.Lock()
		wire := append([]rtp.Header(nil), c.wire...)
		c.mu.Unlock()
		if len(wire) >= count {
			return wire
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d packets reached the wire, want %d", len(wire), count)
		}
		time.Sleep(time.Millisecond)
	}
}

func transportNumber(t *testing.T, header rtp.Header) uint16 {
	t.Helper()
	var extension rtp.TransportCCExtension
	if err := extension.Unmarshal(header.GetExtension(resendTestExtension)); err != nil {
		t.Fatalf("packet %d of SSRC %d carries no transport number: %v", header.SequenceNumber, header.SSRC, err)
	}
	return extension.TransportSequence
}

// A resend that repeats the lost packet's transport-wide number makes the
// receiver report that number as arrived, so the loss it repaired disappears
// from the download measurement. Each resend on the RTX stream must be a
// packet of its own. (A resend on the media stream has to repeat the lost
// packet whole: TestMediaStreamResendRepeatsTheLostPacket.)
func TestResentPacketsGetTheirOwnTransportNumber(t *testing.T) {
	t.Parallel()
	const ssrc, rtxSSRC = 1111, 2222
	chain := newResendChain(t, ssrc, rtxSSRC)
	chain.send(t, ssrc, 10)
	chain.send(t, ssrc, 11)
	chain.requestResend(t, ssrc, 10)
	wire := chain.waitWire(t, 3)
	chain.requestResend(t, ssrc, 10)
	wire = chain.waitWire(t, 4)
	if wire[2].SSRC != rtxSSRC || wire[2].PayloadType != 97 {
		t.Fatalf("resent as SSRC %d payload type %d", wire[2].SSRC, wire[2].PayloadType)
	}
	seen := map[uint16]int{}
	for index, header := range wire {
		number := transportNumber(t, header)
		if earlier, repeated := seen[number]; repeated {
			t.Fatalf("wire packet %d repeats transport number %d of packet %d", index, number, earlier)
		}
		seen[number] = index
		if _, known := chain.meter.sentAt(number); !known {
			t.Fatalf("the meter did not record wire packet %d (transport number %d)", index, number)
		}
	}
}

// The measurement on a video download that loses 12 % and has every loss
// resent at once: the repairs must not hide the losses, nor count as jitter.
func TestDownlinkMeterSeesLossThatResendsRepair(t *testing.T) {
	t.Parallel()
	const ssrc, rtxSSRC, packets = 1111, 2222, 500
	chain := newResendChain(t, ssrc, rtxSSRC)
	recorder := twcc.NewRecorder(1)
	// The participant's side: 3 of every 25 packets never arrive and are
	// NACKed at once, their resends arrive, and feedback goes out every 50 ms.
	taken := 0
	arrive := func() {
		chain.mu.Lock()
		wire := append([]rtp.Header(nil), chain.wire[taken:]...)
		chain.mu.Unlock()
		taken += len(wire)
		for _, header := range wire {
			place := header.SequenceNumber % 25
			if header.SSRC == ssrc && (place == 3 || place == 11 || place == 19) {
				chain.requestResend(t, ssrc, header.SequenceNumber)
				continue
			}
			recorder.Record(ssrc, transportNumber(t, header), time.Since(chain.meter.start).Microseconds()+1_000_000)
		}
	}
	for sequence := uint16(0); sequence < packets; sequence++ {
		chain.send(t, ssrc, sequence)
		time.Sleep(4 * time.Millisecond)
		arrive()
		if sequence%12 == 11 {
			for _, feedback := range recorder.BuildFeedbackPacket() {
				chain.receive(t, feedback)
			}
		}
	}
	loss10, jitterMs, counted, ok := chain.meter.quality(time.Now())
	if !ok || counted < downlinkMinPackets {
		t.Fatalf("no measurement (%d packets, ok %v)", counted, ok)
	}
	// 3 of 25 media packets lost, and the resends count as packets too: 3 of
	// 28, 10.7 %.
	if loss10 < 90 || loss10 > 130 {
		t.Fatalf("measured %d tenths of loss on a download losing 107", loss10)
	}
	if jitterMs > 20 {
		t.Fatalf("measured %d ms of jitter on a download with none", jitterMs)
	}
}

// Every NACK is served in its own goroutine from one stored packet, so
// stamping or renumbering a resend must not write to that packet's header;
// run with -race. On the RTX stream every resend is a packet of its own; on
// the media stream every one repeats the packet it resends.
func TestConcurrentResendsOfOnePacketDoNotShareItsHeader(t *testing.T) {
	t.Parallel()
	for _, rtxSSRC := range []uint32{2222, 0} {
		const ssrc, resends = 1111, 50
		chain := newResendChain(t, ssrc, rtxSSRC)
		chain.send(t, ssrc, 10)
		for range resends {
			chain.requestResend(t, ssrc, 10)
		}
		wire := chain.waitWire(t, 1+resends)
		original := transportNumber(t, wire[0])
		numbers, sequences := map[uint16]bool{}, map[uint16]bool{}
		for _, header := range wire[1:] {
			number := transportNumber(t, header)
			if rtxSSRC == 0 {
				if number != original {
					t.Fatalf("a resend on the media stream has transport number %d, want packet 10's %d", number, original)
				}
				continue
			}
			if numbers[number] || number == original {
				t.Fatalf("transport number %d used twice", number)
			}
			if sequences[header.SequenceNumber] {
				t.Fatalf("RTX sequence number %d used twice", header.SequenceNumber)
			}
			numbers[number], sequences[header.SequenceNumber] = true, true
		}
	}
}

// Resends stay out of the sender reports: those describe the media stream,
// and a resend's older timestamp and extra octets are not part of it.
func TestResendsStayOutOfSenderReports(t *testing.T) {
	t.Parallel()
	const ssrc = 1111
	chain := newResendChain(t, ssrc, 2222)
	chain.send(t, ssrc, 10)
	chain.send(t, ssrc, 11)
	for range 5 {
		chain.requestResend(t, ssrc, 10)
	}
	chain.waitWire(t, 7)
	deadline := time.Now().Add(5 * time.Second)
	for {
		chain.mu.Lock()
		reports := append([]*rtcp.SenderReport(nil), chain.report...)
		chain.mu.Unlock()
		if len(reports) > 0 {
			for _, report := range reports {
				if report.SSRC != ssrc || report.PacketCount != 2 || report.OctetCount != 8 {
					t.Fatalf("sender report for SSRC %d: %d packets, %d octets; want 2 and 8", report.SSRC, report.PacketCount, report.OctetCount)
				}
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no sender report")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// pion's responder takes a packet from its buffer and writes it after letting
// go of the buffer's lock, so the stream can send more before the resend
// reaches the stamper. Each case is what the stamper of a stream without RTX
// sees then: the resend arrives after packets that were stored behind it. A
// sequence number must never go out with two transport numbers, whatever was
// sent in between, since that is one nonce for two different headers; a
// resend whose number the stamper can no longer vouch for is dropped.
func TestStamperNeverRenumbersASequenceNumber(t *testing.T) {
	t.Parallel()
	upTo := func(last uint16, then ...uint16) []uint16 {
		sequences := make([]uint16, 0, int(last)+1+len(then))
		for sequence := range int(last) + 1 {
			sequences = append(sequences, uint16(sequence))
		}
		return append(sequences, then...)
	}
	tests := []struct {
		name      string
		sequences []uint16
		dropped   []int // indexes into sequences not sent
	}{
		// The responder still holds 10 when 1033 is its newest; 1034 is
		// stored while the resend of 10 is on its way, in 10's slot of a
		// ring as large as the responder's buffer.
		{"resend of the oldest packet after one more", upTo(1034, 10), nil},
		{"resend after the packet one buffer newer", []uint16{10, 10 + nackResponderSize, 10}, nil},
		{"resend after a whole buffer more", upTo(10+2*nackResponderSize-1, 10), nil},
		{"resend after the packet two buffers newer", upTo(10+2*nackResponderSize, 10), []int{2*nackResponderSize + 11}},
		{"resend whose slot was never overwritten", []uint16{10, 10 + 2*nackResponderSize, 10}, []int{2}},
		{"resend before its original", []uint16{10, 10}, nil},
		{"late packet never sent", []uint16{2000, 10}, nil},
		{"late packet two buffers behind", []uint16{10 + 2*nackResponderSize, 10}, []int{1}},
		{"newer across the wrap", []uint16{65535 - 2*nackResponderSize + 1, 0, 65535 - 2*nackResponderSize + 1}, []int{2}},
		{"half the sequence space behind", []uint16{10, 10 + 1<<14, 10 + 1<<15, 10}, []int{3}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			stamper, _ := transportStamperFactory{}.NewInterceptor("")
			var wire []rtp.Header
			write := stamper.BindLocalStream(&interceptor.StreamInfo{
				SSRC:                1111,
				RTPHeaderExtensions: []interceptor.RTPHeaderExtension{{URI: sdp.TransportCCURI, ID: resendTestExtension}},
				RTCPFeedback:        []interceptor.RTCPFeedback{{Type: "nack"}},
			}, interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, _ interceptor.Attributes) (int, error) {
				wire = append(wire, header.Clone())
				return len(payload), nil
			}))
			var want []uint16
			for index, sequence := range test.sequences {
				header := &rtp.Header{Version: 2, SSRC: 1111, SequenceNumber: sequence}
				if _, err := write.Write(header, []byte{1}, interceptor.Attributes{}); err != nil {
					t.Fatal(err)
				}
				if !slices.Contains(test.dropped, index) {
					want = append(want, sequence)
				}
			}
			numbers := map[uint16]uint16{}
			for index, header := range wire {
				if index >= len(want) {
					t.Fatalf("%d packets sent, want %v", len(wire), want)
				}
				if header.SequenceNumber != want[index] {
					t.Fatalf("packet %d sent is sequence number %d, want %d", index, header.SequenceNumber, want[index])
				}
				number := transportNumber(t, header)
				if earlier, seen := numbers[header.SequenceNumber]; seen && earlier != number {
					t.Fatalf("sequence number %d sent with transport numbers %d and %d", header.SequenceNumber, earlier, number)
				}
				numbers[header.SequenceNumber] = number
			}
			if len(wire) != len(want) {
				t.Fatalf("%d packets sent, want %v", len(wire), want)
			}
		})
	}
}

// The same through the peer's chain, with a receiver that keeps asking for
// the oldest packets the responder holds while video is being sent, as one
// coming out of an outage does.
func TestResendsOfTheOldestPacketsKeepTheirTransportNumbers(t *testing.T) {
	t.Parallel()
	const ssrc, packets = 1111, 8000
	chain := newResendChain(t, ssrc, 0)
	var newest atomic.Int32
	newest.Store(-1)
	done := make(chan struct{})
	asked := make(chan struct{})
	go func() {
		defer close(asked)
		// Paced and capped: each NACK asks for 17 packets and every resend
		// is kept in chain.wire, so an unpaced loop grows without bound.
		for range 2000 {
			select {
			case <-done:
				return
			default:
			}
			sent := newest.Load()
			if sent < nackResponderSize {
				time.Sleep(time.Millisecond)
				continue
			}
			nack := &rtcp.TransportLayerNack{MediaSSRC: ssrc, Nacks: []rtcp.NackPair{
				{PacketID: uint16(sent - nackResponderSize + 1), LostPackets: 0xffff},
			}}
			raw, err := nack.Marshal()
			if err != nil {
				t.Error(err)
				return
			}
			chain.rtcp <- raw
			time.Sleep(time.Millisecond)
		}
	}()
	for sequence := range packets {
		sendOn(t, chain.write, ssrc, uint16(sequence))
		newest.Store(int32(sequence))
		if sequence%8 == 7 {
			time.Sleep(time.Millisecond)
		}
	}
	close(done)
	<-asked
	// Let the resends already taken from the buffer reach the wire.
	time.Sleep(50 * time.Millisecond)

	chain.mu.Lock()
	wire := append([]rtp.Header(nil), chain.wire...)
	chain.mu.Unlock()
	numbers := map[uint16]uint16{}
	resent, renumbered := 0, 0
	for _, header := range wire {
		number := transportNumber(t, header)
		earlier, seen := numbers[header.SequenceNumber]
		if !seen {
			numbers[header.SequenceNumber] = number
			continue
		}
		resent++
		if earlier != number {
			if renumbered < 5 {
				t.Errorf("sequence number %d sent with transport numbers %d and %d", header.SequenceNumber, earlier, number)
			}
			renumbered++
		}
	}
	if renumbered > 0 {
		t.Errorf("%d of %d resends sent with a transport number of their own", renumbered, resent)
	}
	if resent == 0 {
		t.Fatal("nothing was resent")
	}
}
