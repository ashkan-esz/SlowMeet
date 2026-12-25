package webrtc

// The responder and its packet ring follow nack.ResponderInterceptor and
// rtpbuffer.RTPBuffer of github.com/pion/interceptor (v0.1.49), which are
// Copyright (c) The Pion community <https://pion.ly> and under the MIT
// licence. They are taken over because the library's ring cannot be told how
// long to keep a packet and keeps every one in a 1460-byte buffer, and the
// packet factory that decides both is internal to the library.

import (
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/logging"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
)

const (
	// nackRetention is how long the responder keeps a packet after a newer
	// one of its stream went out. A receiver can only find a packet missing
	// once a newer one arrives, so the clock starts there and not when the
	// packet itself was sent: on a quiet screen share the next packet can be
	// seconds later, and the browser asks only then. From there Chrome's
	// NACK requester asks for a packet at most ten times, one round trip
	// (plus up to 20 ms) apart, and the last request reaches the server
	// about ten round trips after the window started: thirty seconds covers
	// all ten up to a round trip of about 3 s, which covers the 1-3 s paths
	// recorded in docs/vps-regression-diagnostics.md.
	//
	// On a slower path the browser usually stops asking earlier: with no
	// decodable frame for 3 s it asks for a keyframe, and once the keyframe
	// arrives it drops its requests for older packets. Only in a spike past
	// 3 s (4.8 s is recorded there) with no keyframe in time can a late
	// request for a stream below about 34 packets a second be refused where
	// the library's ring, which held that stream for more than thirty
	// seconds, answered it; the keyframe then repairs the picture. For a
	// stream above that rate the library's ring did not hold thirty seconds
	// either.
	//
	// The library kept the newest 1024 packets of a stream whatever their
	// age: about 1.8 MB a stream, held as long as the stream lived, though
	// 1024 packets are 70 s of a 150 kbit/s simulcast layer and a layer the
	// viewer was moved off never sends again. The ring still holds at most
	// 1024 packets; this only lets go of them sooner once they are past the
	// window.
	nackRetention = 30 * time.Second
	// nackSweepInterval is how often a peer's responder looks for packets
	// past nackRetention in streams that send nothing, which lazy release on
	// each packet never reaches.
	nackSweepInterval = time.Second
	// nackMaxPayload is the largest payload the responder takes, as in the
	// library (rtpbuffer.go maxPayloadLen). A larger one fails its write
	// with io.ErrShortBuffer there, and here.
	nackMaxPayload = 1460
	// rtxPrefixLength is the original sequence number an RTX packet carries
	// ahead of the payload (RFC 4588).
	rtxPrefixLength = 2
	// nackResendGap is added to the stream's round trip to give how long a
	// packet that was resent is not resent again, as pion/interceptor
	// v0.1.53's responder does (responder_interceptor.go resendPackets) after
	// libwebrtc's RtpPacketHistory: a request that arrives sooner than the
	// earlier resend could have reached the receiver and been reported is
	// one the receiver sent before that resend arrived, so a second copy
	// would only add to a link that is already losing packets.
	nackResendGap = 5 * time.Millisecond
	// nackRTTWeight is the weight of a new round-trip sample in the stream's
	// smoothed round trip, 1/8 as in TCP's (RFC 6298).
	nackRTTWeight = 8
)

// NackResendCounts are, over the whole process, the packets the NACK
// responders were asked for and still held: sent, skipped because the same
// packet was resent less than a round trip earlier, or refused by the resend
// limiter (resend_limit.go). Early counts the copies sent before any request
// (early_resend.go).
type NackResendCounts struct {
	Sent, Suppressed, Refused, Early uint64
}

var nackResendTotals struct {
	sent, suppressed, refused, early atomic.Uint64
}

// NackResendTotals returns the process's NackResendCounts.
func NackResendTotals() NackResendCounts {
	return NackResendCounts{
		Sent:       nackResendTotals.sent.Load(),
		Suppressed: nackResendTotals.suppressed.Load(),
		Refused:    nackResendTotals.refused.Load(),
		Early:      nackResendTotals.early.Load(),
	}
}

// nackBufferSizes are the capacities a stored packet's buffer is taken from,
// each a Go allocation size class so none rounds up further. A packet is the
// marshalled header, the RTX prefix and the payload: a browser's full video
// packet is about 1200 bytes and fits 1280, the last packet of a small frame
// fits one of the smaller ones, and 1536 takes anything up to the 1500-byte
// receive MTU the router reads with. A packet larger than all of them gets a
// buffer of its own size.
var nackBufferSizes = [...]int{256, 512, 768, 1024, 1280, 1536}

var nackBufferPools [len(nackBufferSizes)]sync.Pool

func init() {
	for i, size := range nackBufferSizes {
		nackBufferPools[i].New = func() any {
			buf := make([]byte, size)
			return &buf
		}
	}
}

// nackBuffer returns a buffer of at least size bytes.
func nackBuffer(size int) *[]byte {
	for i, capacity := range nackBufferSizes {
		if size <= capacity {
			return nackBufferPools[i].Get().(*[]byte)
		}
	}
	buf := make([]byte, size)
	return &buf
}

// putNackBuffer gives a buffer back to the pool it came from.
func putNackBuffer(buf *[]byte) {
	for i, capacity := range nackBufferSizes {
		if cap(*buf) == capacity {
			nackBufferPools[i].Put(buf)
			return
		}
	}
}

// errNackPaddingOverflow is the library's error for an RTX packet whose
// padding length is longer than the packet (rtpbuffer errors.go).
var errNackPaddingOverflow = errors.New("padding size exceeds payload size")

// nackResponderFactory builds one responder for each peer connection's
// registry.
type nackResponderFactory struct {
	// meter measures the peer's download for the early resends
	// (early_resend.go); without one there are none.
	meter         *downlinkMeter
	loggerFactory logging.LoggerFactory
}

func (f nackResponderFactory) NewInterceptor(string) (interceptor.Interceptor, error) {
	loggerFactory := f.loggerFactory
	if loggerFactory == nil {
		loggerFactory = logging.NewDefaultLoggerFactory()
	}
	responder := newNackResponder(loggerFactory.NewLogger("nack_responder"))
	responder.meter = f.meter
	return responder, nil
}

// nackResponder resends the packets a receiver asks for with a NACK, as the
// library's responder does: the same ring of 1024 packets indexed by sequence
// number, the same RTX packets, and each request answered in a goroutine of
// its own through the writer the stream was bound with. Only how long it
// keeps a packet, and in how large a buffer, are its own.
type nackResponder struct {
	interceptor.NoOp
	log logging.LeveledLogger
	// now is a monotonic clock that packets are stamped and released by.
	now       func() time.Duration
	retention time.Duration
	meter     *downlinkMeter
	early     earlyResendGate

	mu      sync.Mutex
	streams map[uint32]*nackResponderStream
	// sweeping is set once the sweep goroutine runs; stop ends it and done
	// closes when it has.
	sweeping bool
	closed   bool
	stop     chan struct{}
	done     chan struct{}
}

func newNackResponder(log logging.LeveledLogger) *nackResponder {
	start := time.Now()
	return &nackResponder{
		log:       log,
		now:       func() time.Duration { return time.Since(start) },
		retention: nackRetention,
		streams:   map[uint32]*nackResponderStream{},
		stop:      make(chan struct{}),
		done:      make(chan struct{}),
	}
}

// nackResponderStream is one stream that answers NACKs.
type nackResponderStream struct {
	writer interceptor.RTPWriter
	// rtxSSRC and rtxPayloadType are the RTX stream resends go out on, when
	// rtx is set; without it they repeat the packet as it was.
	rtx            bool
	rtxSSRC        uint32
	rtxPayloadType uint8

	mu sync.Mutex
	// rtxSequence is the last sequence number given to a resend on the RTX
	// stream. resendHeaderCloner numbers them again after the limiter, so
	// this only keeps the responder's own output a valid stream.
	rtxSequence uint16
	ring        nackRing
	// rtt is the smoothed round trip to the receiver, from its reports on
	// this stream; zero until the first one.
	rtt time.Duration
	// resendGap is nackResendGap unless the stream's info gives another
	// (nackResendGapKey).
	resendGap time.Duration
}

// nackResendGapKey is a stream info attribute that replaces nackResendGap for
// the stream. Only tests set it: zero, with no receiver reports, resends every
// request again, for tests about what repeated resends carry.
type nackResendGapKey struct{}

// BindRTCPReader answers every NACK that comes in, each in a goroutine of its
// own, as the library does.
func (n *nackResponder) BindRTCPReader(reader interceptor.RTCPReader) interceptor.RTCPReader {
	return interceptor.RTCPReaderFunc(func(b []byte, a interceptor.Attributes) (int, interceptor.Attributes, error) {
		i, attr, err := reader.Read(b, a)
		if err != nil {
			return 0, nil, err
		}
		if attr == nil {
			attr = make(interceptor.Attributes)
		}
		pkts, err := attr.GetRTCPPackets(b[:i])
		if err != nil {
			return 0, nil, err
		}
		now := time.Now()
		for _, packet := range pkts {
			switch packet := packet.(type) {
			case *rtcp.TransportLayerNack:
				go n.resendPackets(packet)
			case *rtcp.ReceiverReport:
				n.updateRTT(packet.Reports, now)
			case *rtcp.SenderReport:
				n.updateRTT(packet.Reports, now)
			}
		}
		return i, attr, err
	})
}

// updateRTT takes a round-trip sample from each report block about a stream
// that answers NACKs: the time since the sender report it names, less the
// delay the receiver says it held that report (RFC 3550 6.4.1). The sender
// reports are pion's report interceptor's, stamped with the wall clock.
func (n *nackResponder) updateRTT(reports []rtcp.ReceptionReport, now time.Time) {
	nowNTP := ntpCompact(now)
	for _, report := range reports {
		if report.LastSenderReport == 0 {
			continue
		}
		sample := nowNTP - report.LastSenderReport - report.Delay
		if sample >= 1<<31 {
			// The report names a sender report from the future.
			continue
		}
		n.mu.Lock()
		stream, ok := n.streams[report.SSRC]
		n.mu.Unlock()
		if !ok {
			continue
		}
		rtt := time.Duration(sample) * time.Second / (1 << 16)
		stream.mu.Lock()
		if stream.rtt == 0 {
			stream.rtt = rtt
		} else {
			stream.rtt += (rtt - stream.rtt) / nackRTTWeight
		}
		stream.mu.Unlock()
	}
}

// ntpCompact is t in the middle 32 bits of an NTP timestamp, the form report
// blocks carry: seconds since 1900 in the high 16 bits, the fraction in the
// low 16.
func ntpCompact(t time.Time) uint32 {
	seconds := uint64(t.Unix()) + 2208988800
	fraction := uint64(t.Nanosecond()) << 32 / uint64(time.Second)
	return uint32(seconds<<16) | uint32(fraction>>16)
}

// BindLocalStream keeps the packets of a stream that negotiated NACK.
func (n *nackResponder) BindLocalStream(info *interceptor.StreamInfo, writer interceptor.RTPWriter) interceptor.RTPWriter {
	if !streamAnswersNacks(info) {
		return writer
	}
	stream := &nackResponderStream{
		writer:         writer,
		rtx:            info.SSRCRetransmission != 0 && info.PayloadTypeRetransmission != 0,
		rtxSSRC:        info.SSRCRetransmission,
		rtxPayloadType: info.PayloadTypeRetransmission,
		rtxSequence:    uint16(rand.Uint32()),
		resendGap:      nackResendGap,
	}
	if gap, ok := info.Attributes[nackResendGapKey{}].(time.Duration); ok {
		stream.resendGap = gap
	}
	n.mu.Lock()
	n.streams[info.SSRC] = stream
	if !n.sweeping && !n.closed {
		n.sweeping = true
		go n.sweepLoop()
	}
	n.mu.Unlock()

	ssrc := info.SSRC
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		// What is not the stream's own, the library passes on unstored.
		if header.SSRC != ssrc {
			return writer.Write(header, payload, attributes)
		}
		if len(payload) > nackMaxPayload {
			return 0, io.ErrShortBuffer
		}
		if err := stream.store(header, payload, n.now(), n.retention); err != nil {
			return 0, err
		}
		written, err := writer.Write(header, payload, attributes)
		if err == nil {
			n.maybeResendEarly(stream, header.SequenceNumber, len(payload))
		}
		return written, err
	})
}

// UnbindLocalStream lets go of everything the stream holds.
func (n *nackResponder) UnbindLocalStream(info *interceptor.StreamInfo) {
	n.mu.Lock()
	stream, ok := n.streams[info.SSRC]
	delete(n.streams, info.SSRC)
	n.mu.Unlock()
	if ok {
		stream.mu.Lock()
		stream.ring.clear()
		stream.mu.Unlock()
	}
}

// Close stops the sweep and lets go of every stream's packets.
func (n *nackResponder) Close() error {
	n.mu.Lock()
	streams := n.streams
	n.streams = map[uint32]*nackResponderStream{}
	sweeping := n.sweeping
	if !n.closed {
		n.closed = true
		close(n.stop)
	}
	n.mu.Unlock()
	if sweeping {
		<-n.done
	}
	for _, stream := range streams {
		stream.mu.Lock()
		stream.ring.clear()
		stream.mu.Unlock()
	}
	return nil
}

// sweepLoop releases, once a second, what streams that stopped sending still
// hold past the retention window. A stream that sends releases its own on
// each packet; this is for those that do not, such as a simulcast layer the
// viewer was moved off.
func (n *nackResponder) sweepLoop() {
	defer close(n.done)
	ticker := time.NewTicker(nackSweepInterval)
	defer ticker.Stop()
	var streams []*nackResponderStream
	for {
		select {
		case <-n.stop:
			return
		case <-ticker.C:
			streams = n.sweep(streams[:0])
			n.observeDownlink(n.now())
		}
	}
}

// sweep releases every stream's packets past the retention window. It takes
// and returns a slice to collect the streams in, so a sweep allocates nothing
// once the slice has grown to the peer's stream count.
func (n *nackResponder) sweep(streams []*nackResponderStream) []*nackResponderStream {
	n.mu.Lock()
	for _, stream := range n.streams {
		streams = append(streams, stream)
	}
	n.mu.Unlock()
	now := n.now()
	for _, stream := range streams {
		stream.mu.Lock()
		stream.ring.releaseExpired(now)
		stream.mu.Unlock()
	}
	clear(streams)
	return streams
}

// store copies a packet into the stream's ring: its header marshalled and its
// payload, in the RTX form when the stream has an RTX stream. The copy and
// the RTX rewrite are what the library's PacketFactoryCopy.NewPacket does,
// and fail as it does.
func (s *nackResponderStream) store(header *rtp.Header, payload []byte, now, retention time.Duration) error {
	headerLength := header.MarshalSize()
	size := headerLength + len(payload)
	if s.rtx {
		size += rtxPrefixLength
	}
	if size > 0xffff {
		// No UDP datagram carries it, so no receiver can ask for it again.
		return nil
	}
	buf := nackBuffer(size)
	wire := *buf
	headerLength, err := header.MarshalTo(wire)
	if err != nil {
		// A header that does not marshal fails on its way out as well.
		putNackBuffer(buf)
		return nil
	}
	used := headerLength
	if s.rtx {
		// The original sequence number goes ahead of the payload.
		binary.BigEndian.PutUint16(wire[used:], header.SequenceNumber)
		used += rtxPrefixLength
		used += copy(wire[used:], payload)
		// The library takes a padding length from the last byte when the
		// header gives none, as older pion/rtp left padding in the payload.
		if header.Padding && header.PaddingSize == 0 {
			padding := int(wire[used-1])
			if padding > used-headerLength {
				putNackBuffer(buf)
				return errNackPaddingOverflow
			}
			used -= padding
		}
	} else {
		used += copy(wire[used:], payload)
	}
	entry := nackSlot{
		buf:              buf,
		seq:              header.SequenceNumber,
		headerLength:     uint16(headerLength),
		size:             uint16(used),
		extensionProfile: header.ExtensionProfile,
		paddingSize:      header.PaddingSize,
	}
	s.mu.Lock()
	s.ring.add(entry, now, retention)
	s.mu.Unlock()
	return nil
}

// resendPackets writes every packet a NACK names that the stream still holds,
// in the order it names them, as the library does, except one resent less
// than a round trip and nackResendGap earlier. The ring's lock is held only to
// copy a packet out, never across the write.
func (n *nackResponder) resendPackets(nack *rtcp.TransportLayerNack) {
	n.mu.Lock()
	stream, ok := n.streams[nack.MediaSSRC]
	n.mu.Unlock()
	if !ok {
		return
	}
	resend := nackResends.Get().(*nackResend)
	defer nackResends.Put(resend)
	for i := range nack.Nacks {
		nack.Nacks[i].Range(func(seq uint16) bool {
			header, payload, status := stream.load(seq, n.now(), resend)
			switch status {
			case nackMissing:
				return true
			case nackSuppressed:
				nackResendTotals.suppressed.Add(1)
				return true
			}
			resend.refused = false
			if _, err := stream.writer.Write(header, payload, resend.attributes); err != nil {
				n.log.Warnf("failed resending nacked packet: %+v", err)
			}
			if resend.refused {
				// The limiter dropped it, so the receiver can ask again at once.
				stream.unmarkResend(seq, resend.stamp, resend.previousStamp)
				nackResendTotals.refused.Add(1)
			} else {
				nackResendTotals.sent.Add(1)
			}
			return true
		})
	}
}

// nackResend holds one resend while it is written: the packet's bytes and the
// header parsed from them, with room for the CSRCs and the usual extensions
// so that parsing allocates nothing. The writers below the responder marshal
// the header and payload before Write returns and keep no reference to them,
// as they did with the library's buffers, which went back to its pool after
// the write.
type nackResend struct {
	header     rtp.Header
	extensions [pooledExtensions]rtp.Extension
	csrc       [15]uint32
	wire       []byte
	// attributes go with the write and carry refused, which the resend
	// limiter sets when it drops the resend (resendRefusalKey).
	attributes interceptor.Attributes
	refused    bool
	// early marks a copy sent unasked, which the limiter passes on without
	// spending the budget kept for requests (earlyResendKey).
	early bool
	// stamp and previousStamp are the mark load put on the packet and the
	// one it replaced, to give back if the limiter refuses the resend.
	stamp, previousStamp uint32
}

// resendRefusalKey is the attribute under which a resend carries a *bool the
// resend limiter sets when it drops the resend.
type resendRefusalKey struct{}

// earlyResendKey is the attribute under which a resend carries a *bool that is
// set while it is a copy sent unasked (early_resend.go).
type earlyResendKey struct{}

var nackResends = sync.Pool{New: func() any {
	resend := &nackResend{wire: make([]byte, 0, nackBufferSizes[len(nackBufferSizes)-1])}
	resend.attributes = interceptor.Attributes{resendRefusalKey{}: &resend.refused, earlyResendKey{}: &resend.early}
	return resend
}}

// nackLoad is what load found for a requested sequence number.
type nackLoad int

const (
	// nackMissing: the stream no longer holds the packet.
	nackMissing nackLoad = iota
	// nackSuppressed: the packet was resent less than a round trip and
	// nackResendGap ago.
	nackSuppressed
	// nackLoaded: the packet is copied out and marked as resent now.
	nackLoaded
)

// resendStamp is now on the responder's clock in whole milliseconds, never
// zero, which a slot's resentAt keeps for a packet never resent. It wraps
// after 49 days; the comparison is by difference, so only a packet held
// across the wrap, past the retention window, could be read wrong.
func resendStamp(now time.Duration) uint32 {
	stamp := uint32(now / time.Millisecond)
	if stamp == 0 {
		stamp = 1
	}
	return stamp
}

// unmarkResend gives back the mark load put on a packet the limiter then
// refused, if the slot still holds that packet and that mark.
func (s *nackResponderStream) unmarkResend(seq uint16, stamp, previous uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ring.slots == nil {
		return
	}
	slot := &s.ring.slots[seq%nackResponderSize]
	if slot.buf != nil && slot.seq == seq && slot.resentAt == stamp {
		slot.resentAt = previous
	}
}

// load copies the packet with sequence number seq into resend and returns its
// header and payload in the form the library resent it: the original header,
// or on the RTX stream the header with the RTX SSRC, payload type and a
// sequence number of its own and without padding, and the RTX prefix ahead of
// the payload.
func (s *nackResponderStream) load(seq uint16, now time.Duration, resend *nackResend) (*rtp.Header, []byte, nackLoad) {
	s.mu.Lock()
	entry, ok := s.ring.get(seq, now)
	if !ok {
		s.mu.Unlock()
		return nil, nil, nackMissing
	}
	// A resend is marked when it is copied out, so a request handled at the
	// same time on another goroutine sees it too.
	stamp := resendStamp(now)
	gap := uint32((s.rtt + s.resendGap + time.Millisecond - 1) / time.Millisecond)
	if entry.resentAt != 0 && stamp-entry.resentAt < gap {
		s.mu.Unlock()
		return nil, nil, nackSuppressed
	}
	s.ring.slots[seq%nackResponderSize].resentAt = stamp
	resend.stamp, resend.previousStamp = stamp, entry.resentAt
	resend.wire = append(resend.wire[:0], (*entry.buf)[:entry.size]...)
	var rtxSequence uint16
	if s.rtx {
		s.rtxSequence++
		rtxSequence = s.rtxSequence
	}
	s.mu.Unlock()

	header := &resend.header
	*header = rtp.Header{CSRC: resend.csrc[:0], Extensions: resend.extensions[:0]}
	if _, err := header.Unmarshal(resend.wire[:entry.headerLength]); err != nil {
		// It was marshalled by store, so this does not happen.
		return nil, nil, nackMissing
	}
	// Neither is in the header's bytes: the profile is only when the
	// extension bit is set, and the padding length is the packet's last byte.
	header.ExtensionProfile = entry.extensionProfile
	header.PaddingSize = entry.paddingSize
	if s.rtx {
		header.SSRC = s.rtxSSRC
		header.PayloadType = s.rtxPayloadType
		header.SequenceNumber = rtxSequence
		if header.Padding {
			header.Padding = false
			header.PaddingSize = 0
		}
	}
	return header, resend.wire[entry.headerLength:entry.size], nackLoaded
}

// nackSlot is one packet in a ring: its marshalled header, the RTX prefix if
// any, and its payload, in a pooled buffer.
type nackSlot struct {
	buf *[]byte
	// expires is when the packet is let go of, on the responder's clock; zero
	// while it is the newest of its stream.
	expires          time.Duration
	seq              uint16
	headerLength     uint16
	size             uint16
	extensionProfile uint16
	paddingSize      uint8
	// resentAt is resendStamp of the packet's last resend, zero if it was
	// never resent. It fits the slot's padding, so a ring stays 32 KB.
	resentAt uint32
}

// nackRing is the library's RTPBuffer with the size fixed at
// nackResponderSize, and a packet released once it is past the retention
// window as well as when its slot is taken.
type nackRing struct {
	// slots is allocated with the first packet. At 32 KB it is most of what
	// an idle stream holds, and a viewer is bound a stream for each simulcast
	// layer of a camera but sent one at a time, so the layers it is never
	// moved to never need one.
	slots   *[nackResponderSize]nackSlot
	newest  uint16
	started bool
	// tail is the oldest sequence number whose slot may still hold a packet
	// that is not yet past the window; releaseExpired walks from it.
	tail uint16
}

func (r *nackRing) release(slot *nackSlot) {
	if slot.buf != nil {
		putNackBuffer(slot.buf)
	}
	*slot = nackSlot{}
}

// add places a packet as RTPBuffer.Add does: a newer one clears the slots of
// the numbers it skipped, one equal to the newest is dropped, and an older one
// takes its slot without moving the newest.
func (r *nackRing) add(entry nackSlot, now, retention time.Duration) {
	const size = nackResponderSize
	seq := entry.seq
	if !r.started {
		if r.slots == nil {
			r.slots = new([size]nackSlot)
		}
		r.release(&r.slots[seq%size])
		r.slots[seq%size] = entry
		r.newest, r.tail, r.started = seq, seq, true
		return
	}
	diff := seq - r.newest
	if diff == 0 {
		putNackBuffer(entry.buf)
		return
	}
	if diff < 1<<15 {
		// The newest packet until now can be found missing from here on.
		if previous := &r.slots[r.newest%size]; previous.buf != nil && previous.seq == r.newest {
			previous.expires = now + retention
		}
		// Clearing a slot twice changes nothing, so a jump of more than the
		// ring clears each slot once rather than once per number.
		skipped := int(diff) - 1
		if skipped > size {
			skipped = size
		}
		for i := 1; i <= skipped; i++ {
			r.release(&r.slots[(r.newest+uint16(i))%size])
		}
		r.newest = seq
		if r.newest-r.tail >= size {
			r.tail = r.newest - size + 1
		}
	} else {
		// A late packet: newer ones went out already, so a receiver can find
		// it missing now. It lands in a slot the walk from tail may have
		// passed; send the walk back over it.
		entry.expires = now + retention
		position := r.newest - (r.newest-seq)%size
		if r.newest-position > r.newest-r.tail {
			r.tail = position
		}
	}
	slot := &r.slots[seq%size]
	r.release(slot)
	*slot = entry
	r.releaseExpired(now)
}

// releaseExpired lets go of packets past the window, oldest first, up to the
// first one that is not. Packets go past it in the order they were sent, so
// each is looked at about once.
func (r *nackRing) releaseExpired(now time.Duration) {
	for r.started && r.tail != r.newest {
		slot := &r.slots[r.tail%nackResponderSize]
		if slot.buf != nil {
			if slot.expires == 0 || now < slot.expires {
				return
			}
			r.release(slot)
		}
		r.tail++
	}
}

// get returns the packet with sequence number seq, as RTPBuffer.Get does, if
// it is not past the window.
func (r *nackRing) get(seq uint16, now time.Duration) (nackSlot, bool) {
	if !r.started {
		return nackSlot{}, false
	}
	diff := r.newest - seq
	if diff >= 1<<15 || diff >= nackResponderSize {
		return nackSlot{}, false
	}
	slot := &r.slots[seq%nackResponderSize]
	if slot.buf == nil || slot.seq != seq {
		return nackSlot{}, false
	}
	if slot.expires != 0 && now >= slot.expires {
		r.release(slot)
		return nackSlot{}, false
	}
	return *slot, true
}

// clear lets go of every packet, as RTPBuffer.Clear does, and of the slots.
func (r *nackRing) clear() {
	if r.slots != nil {
		for i := range r.slots {
			r.release(&r.slots[i])
		}
	}
	r.slots = nil
	r.started = false
}
