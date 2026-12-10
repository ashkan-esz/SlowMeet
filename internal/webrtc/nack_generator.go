package webrtc

// The generator and its receive log follow those of
// github.com/pion/interceptor/pkg/nack (v0.1.49), which are
// Copyright (c) The Pion community <https://pion.ly> and under the MIT
// licence. They are taken over because that generator cannot be told that a
// packet has arrived by another way than its own stream.

import (
	"math/rand"
	"sync"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
)

const (
	// nackLogSize is how many of the latest sequence numbers a stream's log
	// covers, as in the library. A power of two.
	nackLogSize = 512
	// nackInterval is how often the generator looks for missing packets,
	// and so how soon one is asked for the first time. The library looks
	// every 100 ms. With a camera of 650 kbps on 10 % upload loss a look
	// every 20 ms took the stops a viewer of three cameras saw in 30 s from
	// 28 to 37 down to 10 to 21, and the frozen picture from 8 to 10 s to 3
	// to 6 s, for a few kbps more resends a sender (B32).
	nackInterval = 20 * time.Millisecond
	// nackRetry is how long a packet that was asked for is left before it
	// is asked for again: the time a resend needs to come back, as before.
	// Asking again at every look of 20 ms removed nearly every stop but
	// drew two to three resends for each lost packet. Timing it to how long
	// resends had been taking was tried twice and was worse at 20 % loss
	// and on a link that is full (docs/network-testing.md).
	nackRetry = 100 * time.Millisecond
	// nackEarlyRetry is how long a packet that was asked for once is left
	// instead, while the stream's resends are quick: while at least half of
	// its latest nackResendTimes resends came within this time, each
	// counted from the first request for its packet. One resend in ten is
	// lost itself on 10 % upload loss, and its packet waited the whole
	// retry time. Only the second request is early; every later one waits
	// nackRetry, so the requests are not spent at once on a link that
	// loses more. On a slow round trip or a full link no resend is that
	// quick and nothing changes (B35).
	nackEarlyRetry  = 60 * time.Millisecond
	nackResendTimes = 16
	// nackBatchBytes bounds the compound RTCP packet one write of a look
	// carries, as pion bounds the RTP packets it sends (outboundMTU,
	// pion/webrtc/v4@v4.2.23 constants.go:41), so the SRTCP datagram stays
	// within the path MTU. A stream's request covers at most the 512
	// numbers of its log, 31 pairs or 136 bytes, so the camera layers and a
	// screen share of a publisher fit in one write; only a publisher with
	// many lossy streams (up to maxRTPReadStreams) needs more than one.
	nackBatchBytes = 1200
)

// nackGenerator asks a publisher again for the packets of a stream that did
// not arrive, at most maxRequests times each, and stops asking for one once
// it has come: on the stream itself, or as a resend, which comes on the
// retransmission stream and which the caller reports with markArrived.
//
// The library's generator never saw resends, so every packet it had asked
// for stayed missing for it and was asked for until the limit. With three
// requests a publisher on 10 % upload loss resent each lost packet up to
// three times (B30).
//
// One generator serves one peer connection; it is its own factory.
type nackGenerator struct {
	interceptor.NoOp

	maxRequests uint16
	// interval is how often the generator looks for missing packets; retry
	// is how long it leaves a packet it has asked for before asking again.
	interval time.Duration
	retry    time.Duration
	// earlyRetry is how long it leaves a packet it has asked for once
	// while the stream's resends are quick.
	earlyRetry time.Duration
	// now is the clock a resend's arrival is read from.
	now func() time.Time

	mu      sync.Mutex
	streams map[uint32]*nackStream
	started bool
	closed  bool
	done    chan struct{}
	// bound wakes the loop when a stream is bound while it has none.
	bound chan struct{}
	wg    sync.WaitGroup
}

// nackStream is what the generator knows of one incoming stream.
type nackStream struct {
	mu  sync.Mutex
	log nackReceiveLog
	// asked holds, for each packet still missing, how often it has been
	// asked for and when last.
	asked map[uint16]nackAsk
	// present indexes the missing sequence numbers while asked is pruned; it
	// is reused from look to look.
	present map[uint16]struct{}
	// resendTimes holds how long the stream's latest resends took to come,
	// each from the first request for its packet; resendCount is how many
	// of them are held and resendNext where the next one goes.
	resendTimes [nackResendTimes]time.Duration
	resendCount int
	resendNext  int
}

type nackAsk struct {
	count uint16
	// first and at are when the packet was asked for first and last.
	first time.Time
	at    time.Time
}

func newNackGenerator(maxRequests uint16) *nackGenerator {
	return &nackGenerator{
		maxRequests: maxRequests,
		interval:    nackInterval,
		retry:       nackRetry,
		earlyRetry:  nackEarlyRetry,
		now:         time.Now,
		streams:     map[uint32]*nackStream{},
		done:        make(chan struct{}),
		bound:       make(chan struct{}, 1),
	}
}

// noteResend records how long a resend took to come.
func (s *nackStream) noteResend(took time.Duration) {
	s.resendTimes[s.resendNext] = took
	s.resendNext = (s.resendNext + 1) % nackResendTimes
	if s.resendCount < nackResendTimes {
		s.resendCount++
	}
}

// resendsAreQuick reports whether at least half of the stream's latest
// resends came within the given time. A stream that has had no resend yet
// is not quick.
func (s *nackStream) resendsAreQuick(within time.Duration) bool {
	quick := 0
	for _, took := range s.resendTimes[:s.resendCount] {
		if took < within {
			quick++
		}
	}
	return quick > 0 && 2*quick >= s.resendCount
}

func (g *nackGenerator) NewInterceptor(string) (interceptor.Interceptor, error) {
	return g, nil
}

// streamTakesNacks reports whether the publisher of a stream agreed to
// resend on request. The retransmission stream itself does not: requests
// name the original stream only (RFC 4588, section 6.3).
func streamTakesNacks(info *interceptor.StreamInfo) bool {
	for _, feedback := range info.RTCPFeedback {
		if feedback.Type == "nack" && feedback.Parameter == "" {
			return true
		}
	}
	return false
}

func (g *nackGenerator) BindRemoteStream(info *interceptor.StreamInfo, reader interceptor.RTPReader) interceptor.RTPReader {
	if !streamTakesNacks(info) {
		return reader
	}
	stream := &nackStream{asked: map[uint16]nackAsk{}}
	g.mu.Lock()
	g.streams[info.SSRC] = stream
	g.mu.Unlock()
	select {
	case g.bound <- struct{}{}:
	default:
	}

	return interceptor.RTPReaderFunc(func(buffer []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
		n, attributes, err := reader.Read(buffer, attributes)
		if err != nil {
			return 0, nil, err
		}
		if attributes == nil {
			attributes = make(interceptor.Attributes)
		}
		header, err := attributes.GetRTPHeader(buffer[:n])
		if err != nil {
			return 0, nil, err
		}
		stream.mu.Lock()
		stream.log.add(header.SequenceNumber)
		stream.mu.Unlock()
		return n, attributes, nil
	})
}

func (g *nackGenerator) UnbindRemoteStream(info *interceptor.StreamInfo) {
	g.mu.Lock()
	delete(g.streams, info.SSRC)
	g.mu.Unlock()
}

// markArrived enters a packet of a stream as arrived although it did not
// come on the stream: its resend did. Only a packet the log already expects
// is entered; anything else is left to the stream's own reader. If the
// packet had been asked for, how long its resend took is recorded.
func (g *nackGenerator) markArrived(ssrc uint32, sequence uint16) {
	if g == nil {
		return
	}
	g.mu.Lock()
	stream := g.streams[ssrc]
	g.mu.Unlock()
	if stream == nil {
		return
	}
	now := g.now()
	stream.mu.Lock()
	if stream.log.addLate(sequence) {
		if ask, ok := stream.asked[sequence]; ok {
			stream.noteResend(now.Sub(ask.first))
		}
	}
	stream.mu.Unlock()
}

func (g *nackGenerator) BindRTCPWriter(writer interceptor.RTCPWriter) interceptor.RTCPWriter {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.started {
		return writer
	}
	g.started = true
	g.wg.Add(1)
	go g.loop(writer)
	return writer
}

func (g *nackGenerator) Close() error {
	g.mu.Lock()
	if !g.closed {
		g.closed = true
		close(g.done)
	}
	g.mu.Unlock()
	g.wg.Wait()
	return nil
}

func (g *nackGenerator) loop(writer interceptor.RTCPWriter) {
	defer g.wg.Done()
	senderSSRC := rand.Uint32() // #nosec G404 -- an identifier, not a secret
	missing := make([]uint16, nackLogSize)
	// due and batch hold one look's requests and are reused at every look.
	var due []*rtcp.TransportLayerNack
	var batch []rtcp.Packet
	ticker := time.NewTicker(g.interval)
	defer ticker.Stop()
	for {
		if !g.hasStreams() {
			// Nobody to ask for anything (a participant with its camera
			// off): no look until a stream is bound.
			ticker.Stop()
			select {
			case <-g.done:
				return
			case <-g.bound:
			}
			ticker.Reset(g.interval)
			continue
		}
		select {
		case <-g.done:
			return
		case now := <-ticker.C:
			due = g.appendRequests(due[:0], senderSSRC, missing, now)
			batch = writeNackBatches(writer, due, batch)
			// Neither slice keeps this look's requests alive until the next.
			clear(due)
		}
	}
}

// writeNackBatches writes the requests of one look as compound RTCP packets
// of at most nackBatchBytes each, which for a publisher's few streams is a
// single write. batch is reused for the packets and returned empty with its
// capacity, so a look allocates no slice of its own.
//
// A write per request cost a datagram, an SRTCP encryption and a syscall
// for each lossy stream at every look of 20 ms. Whatever writer the peer
// hands the generator ends in DTLSTransport.WriteRTCP, which marshals the
// whole slice into one SRTCP packet (pion/webrtc/v4@v4.2.23
// dtlstransport.go:160-177, through peerconnection.go:210,2753-2754), and
// none of the interceptors before the generator wraps the RTCP writer. The
// writer is done with the slice when Write returns, so it can be reused.
// A failed write is a request not made; the next look asks again if the
// limit allows.
//
// The attributes are nil, as pion's transport-cc sender passes them
// (interceptor@v0.1.49 twcc/sender_interceptor.go:254): the writer at the end,
// PeerConnection.writeRTCP, ignores them and nothing between reads or writes
// them, and an empty map literal escaped to the heap at every write.
func writeNackBatches(writer interceptor.RTCPWriter, requests []*rtcp.TransportLayerNack, batch []rtcp.Packet) []rtcp.Packet {
	batch = batch[:0]
	size := 0
	flush := func() {
		if len(batch) == 0 {
			return
		}
		_, _ = writer.Write(batch, nil)
		clear(batch)
		batch = batch[:0]
		size = 0
	}
	for _, request := range requests {
		requestSize := request.MarshalSize()
		if size+requestSize > nackBatchBytes {
			flush()
		}
		batch = append(batch, request)
		size += requestSize
	}
	flush()
	return batch
}

func (g *nackGenerator) hasStreams() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.streams) > 0
}

// appendRequests appends to requests one NACK for every stream with packets
// still missing that are due: not asked for yet, or asked for less than
// maxRequests times and not within the retry time (the early retry time for
// a packet asked for once on a stream whose resends are quick). It counts
// the requests. scratch must hold nackLogSize sequence numbers.
func (g *nackGenerator) appendRequests(requests []*rtcp.TransportLayerNack, senderSSRC uint32, scratch []uint16, now time.Time) []*rtcp.TransportLayerNack {
	g.mu.Lock()
	defer g.mu.Unlock()
	// A look can come a little early; half a look of slack keeps a packet
	// from waiting a whole look longer for that.
	notBefore := now.Add(-(g.retry - g.interval/2))
	earlyNotBefore := now.Add(-(g.earlyRetry - g.interval/2))
	for ssrc, stream := range g.streams {
		request := stream.request(senderSSRC, ssrc, g.maxRequests, scratch, now, notBefore, earlyNotBefore, g.earlyRetry)
		if request != nil {
			requests = append(requests, request)
		}
	}
	return requests
}

func (s *nackStream) request(senderSSRC, ssrc uint32, maxRequests uint16, scratch []uint16,
	now, notBefore, earlyNotBefore time.Time, earlyRetry time.Duration,
) *rtcp.TransportLayerNack {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Only the second request for a packet may come early, and only while
	// the stream's resends come back within that time.
	secondNotBefore := notBefore
	if earlyNotBefore.After(notBefore) && s.resendsAreQuick(earlyRetry) {
		secondNotBefore = earlyNotBefore
	}
	missing := s.log.missing(scratch)
	// A packet that is no longer missing (it came, or the log moved past
	// it) is forgotten, so the count cannot grow without end.
	s.forgetAsked(missing)
	count := 0
	for _, sequence := range missing {
		ask := s.asked[sequence]
		if maxRequests > 0 && ask.count >= maxRequests {
			continue
		}
		switch ask.count {
		case 0:
			ask.first = now
		case 1:
			if ask.at.After(secondNotBefore) {
				continue
			}
		default:
			if ask.at.After(notBefore) {
				continue
			}
		}
		s.asked[sequence] = nackAsk{count: ask.count + 1, first: ask.first, at: now}
		// Reuse the front of the scratch for what will be asked: count
		// never runs ahead of the position being read.
		missing[count] = sequence
		count++
	}
	if count == 0 {
		return nil
	}
	return &rtcp.TransportLayerNack{
		SenderSSRC: senderSSRC,
		MediaSSRC:  ssrc,
		Nacks:      rtcp.NackPairsFromSequenceNumbers(missing[:count]),
	}
}

// forgetAsked deletes from asked every packet that is not in missing. missing is
// indexed once, so the prune is one pass over each slice. Scanning missing for
// every asked entry instead cost up to 511 x 511 comparisons per stream on each
// look, under the stream lock, every 20 ms.
func (s *nackStream) forgetAsked(missing []uint16) {
	if len(s.asked) == 0 {
		return
	}
	if s.present == nil {
		s.present = make(map[uint16]struct{}, len(missing))
	} else {
		clear(s.present)
	}
	for _, sequence := range missing {
		s.present[sequence] = struct{}{}
	}
	for sequence := range s.asked {
		if _, ok := s.present[sequence]; !ok {
			delete(s.asked, sequence)
		}
	}
}

// nackReceiveLog remembers which of the latest nackLogSize sequence numbers
// of a stream arrived. lastConsecutive is the last number before the first
// gap; everything missing lies between it and end, the newest number seen.
type nackReceiveLog struct {
	packets         [nackLogSize / 64]uint64
	end             uint16
	lastConsecutive uint16
	started         bool
}

const sequenceHalf = 1 << 15

func (l *nackReceiveLog) add(sequence uint16) {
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
		// Newer than anything seen. The slots between are those of numbers
		// one log size back and must not count as arrived.
		if ahead > nackLogSize {
			// The numbers between are a log size of them or more, and that
			// many in a row have every slot of the log among theirs, across
			// the wrap as well: 65536 is a multiple of the log size. All
			// slots at once is what clearing them one by one came to, and
			// the work for a packet stays that of one log however far its
			// number jumps. A publisher chooses its numbers; one that jumped
			// half the sequence space with every packet had 32766 slots
			// cleared for each, under the stream's lock.
			l.packets = [nackLogSize / 64]uint64{}
		} else {
			for between := l.end + 1; between != sequence; between++ {
				l.clear(between)
			}
		}
		l.end = sequence
		if l.lastConsecutive+1 == sequence {
			l.lastConsecutive = sequence
		} else if sequence-l.lastConsecutive > nackLogSize {
			l.lastConsecutive = sequence - nackLogSize
			l.advanceLastConsecutive()
		}
	case l.end-sequence >= nackLogSize:
		// Behind everything the log covers: its slot is that of a number
		// one or more log sizes newer, which would count as arrived in its
		// place and never be asked for. The branch above keeps the first
		// gap within the log, so the packet that closes it is never this
		// far behind.
		return
	case l.lastConsecutive+1 == sequence:
		// The first gap closes.
		l.lastConsecutive = sequence
		l.advanceLastConsecutive()
	}
	l.set(sequence)
}

// addLate enters a number that lies behind the newest one seen and inside
// the log; any other is ignored. It reports whether the number was missing
// until now.
func (l *nackReceiveLog) addLate(sequence uint16) bool {
	if !l.started {
		return false
	}
	if behind := l.end - sequence; behind == 0 || behind >= nackLogSize {
		return false
	}
	missing := !l.has(sequence)
	l.add(sequence)
	return missing
}

// missing writes the numbers between the first gap and the newest number
// seen that did not arrive into out, which must hold nackLogSize of them.
func (l *nackReceiveLog) missing(out []uint16) []uint16 {
	if !l.started || l.end-l.lastConsecutive >= sequenceHalf {
		return out[:0]
	}
	count := 0
	for sequence := l.lastConsecutive + 1; sequence != l.end+1 && count < len(out); sequence++ {
		if !l.has(sequence) {
			out[count] = sequence
			count++
		}
	}
	return out[:count]
}

func (l *nackReceiveLog) advanceLastConsecutive() {
	next := l.lastConsecutive + 1
	for next != l.end+1 && l.has(next) {
		next++
	}
	l.lastConsecutive = next - 1
}

func (l *nackReceiveLog) set(sequence uint16) {
	position := sequence % nackLogSize
	l.packets[position/64] |= 1 << (position % 64)
}

func (l *nackReceiveLog) clear(sequence uint16) {
	position := sequence % nackLogSize
	l.packets[position/64] &^= 1 << (position % 64)
}

func (l *nackReceiveLog) has(sequence uint16) bool {
	position := sequence % nackLogSize
	return l.packets[position/64]&(1<<(position%64)) != 0
}
