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
)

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
	loggerFactory logging.LoggerFactory
}

func (f nackResponderFactory) NewInterceptor(string) (interceptor.Interceptor, error) {
	loggerFactory := f.loggerFactory
	if loggerFactory == nil {
		loggerFactory = logging.NewDefaultLoggerFactory()
	}
	return newNackResponder(loggerFactory.NewLogger("nack_responder")), nil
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
}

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
		for _, packet := range pkts {
			if nack, ok := packet.(*rtcp.TransportLayerNack); ok {
				go n.resendPackets(nack)
			}
		}
		return i, attr, err
	})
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
		return writer.Write(header, payload, attributes)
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
// in the order it names them, as the library does. The ring's lock is held
// only to copy a packet out, never across the write.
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
			header, payload, ok := stream.load(seq, n.now(), resend)
			if !ok {
				return true
			}
			if _, err := stream.writer.Write(header, payload, interceptor.Attributes{}); err != nil {
				n.log.Warnf("failed resending nacked packet: %+v", err)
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
}

var nackResends = sync.Pool{New: func() any {
	return &nackResend{wire: make([]byte, 0, nackBufferSizes[len(nackBufferSizes)-1])}
}}

// load copies the packet with sequence number seq into resend and returns its
// header and payload in the form the library resent it: the original header,
// or on the RTX stream the header with the RTX SSRC, payload type and a
// sequence number of its own and without padding, and the RTX prefix ahead of
// the payload.
func (s *nackResponderStream) load(seq uint16, now time.Duration, resend *nackResend) (*rtp.Header, []byte, bool) {
	s.mu.Lock()
	entry, ok := s.ring.get(seq, now)
	if !ok {
		s.mu.Unlock()
		return nil, nil, false
	}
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
		return nil, nil, false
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
	return header, resend.wire[entry.headerLength:entry.size], true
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
