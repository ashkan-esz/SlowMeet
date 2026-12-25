package webrtc

import (
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
)

// downlinkMeter measures the SFU-to-participant leg of one peer connection:
// the share of the SFU's packets that never reached the participant and the
// RFC 3550 jitter of those that did. Every packet this peer sends carries the
// SFU's own transport-wide sequence number (the transport-cc header
// extension interceptor stamps it), and the participant's browser answers
// with transport-cc feedback saying which of those numbers arrived and when.
//
// That is the participant's own download, with nothing of any sender's
// uplink in it: the send time is taken as the SFU writes the packet, after
// forwarding and pacing. Browsers can only estimate it from their inbound
// streams, discounting what each sender's uplink lost, which fails when every
// sender is near an outage or over-reports its loss (B1, B14 in
// docs/network-testing.md).
//
// The meter must be registered before the header extension interceptor: the
// last interceptor added wraps the others, so the stamper writes the sequence
// number before this meter's writer reads it. Both must be registered before
// the NACK responder, so a resend on an RTX stream gets a number and a record
// of its own (see newMediaEngineAndRegistry) and the loss it repairs stays
// counted. A resend on a stream without RTX repeats the transport number of
// the packet it resends (transportStamper), so it is not a packet of its own
// here: its slot is written again with the resend's send time, and feedback
// that then reports the number received takes back the loss while the
// window that counted it is open.
type downlinkMeter struct {
	interceptor.NoOp

	start time.Time
	// sent holds, per sequence number modulo the ring, the sequence number
	// in its top 16 bits and the send time in microseconds since start (plus
	// one, so zero means empty) below. A slot can have more than one
	// writer: a resend on a stream without RTX goes out with its original's
	// number and writes that slot again, from the responder's goroutine. The
	// stores are atomic and carry the same sequence number, so a reader sees
	// one send time or the other.
	sent [downlinkRingSize]atomic.Uint64
	// sizes holds each slot's packet size on the wire.
	sizes [downlinkRingSize]atomic.Uint32
	// sentBytes is everything sent to the participant, on the wire.
	sentBytes atomic.Int64

	mu sync.Mutex
	// fate is what feedback said about each slot's packet: 0 nothing yet,
	// downlinkLost, or downlinkReceived; fateSeq is the sequence number it is
	// about and fateWindow the window that counted it.
	fate       [downlinkRingSize]uint8
	fateSeq    [downlinkRingSize]uint16
	fateWindow [downlinkRingSize]uint32
	// The last feedback, to skip it should it be delivered twice. A
	// defensive guard against duplicate delivery: srtp/v3@v3.1.3 hands each
	// sub-packet of a compound RTCP packet only to the streams whose SSRCs
	// it names, and a transport-cc packet names one, so the library does
	// not deliver one feedback to several senders' RTCP readers.
	seenFeedback   bool
	lastFbCount    uint8
	lastFbBase     uint16
	jitterStarted  bool
	lastTransitUs  int64
	jitterUs       float64
	window         uint32
	windowStart    time.Time
	windowLost     int
	windowReceived int
	windowJitterUs float64
	partialAt      time.Time
	lastFeedback   time.Time
	// feedbacks counts the feedback packets accounted (duplicates skipped).
	feedbacks uint64

	// Queueing delay (see queueDelay): the window's smallest transit
	// (arrival on the participant's clock minus the SFU's send time) and
	// the smallest transit of each recent closed window, the baseline the
	// window is measured against.
	windowHasTransit bool
	windowMinTransit int64
	// windowTransitSum adds up the window's transits over windowTransits
	// packets. meanTransitUs is the mean of the last complete window with
	// enough packets and meanWindow counts those windows (meanTransit).
	windowTransitSum int64
	windowTransits   int
	meanTransitUs    int64
	meanWindow       uint64
	// Packets sent right behind one another arrive as far apart as the
	// slowest link on the way needs for the second: pairBytes over pairUs is
	// its rate, over the last pairs packet pairs (pairRate). lastSequence and
	// lastArrivalUs are the packet the next one is paired with.
	pairs         int
	pairBytes     int64
	pairUs        int64
	pairStarted   bool
	lastSequence  uint16
	lastArrivalUs int64
	baseline      [downlinkBaselineWindows]downlinkBaselineWindow
	baselineNext  int

	// result and partial are the last complete window and the window in
	// progress, packed by packDownlink; 0 when there is none. resultQueue
	// and partialQueue are the same windows' queueing delay, packed by
	// packDownlinkQueue.
	result       atomic.Uint64
	partial      atomic.Uint64
	resultQueue  atomic.Uint64
	partialQueue atomic.Uint64
}

// downlinkBaselineWindow is one closed window's smallest transit, kept for
// the queueing delay's baseline.
type downlinkBaselineWindow struct {
	minTransit int64
	at         time.Time
	ok         bool
}

const (
	downlinkRingSize = 8192
	downlinkLost     = 1
	downlinkReceived = 2
	// downlinkWindow, downlinkPartialInterval and downlinkPartialMinPackets
	// mirror media's forwardLoss windows, so the downlink and the senders'
	// source quality describe the same stretch of time.
	downlinkWindow            = time.Second
	downlinkPartialInterval   = 250 * time.Millisecond
	downlinkPartialMinPackets = 10
	// downlinkMinPackets is the fewest reported packets a measurement needs.
	downlinkMinPackets = 20
	// downlinkStaleAfter is how long without feedback leaves the meter with
	// nothing to report (the participant stopped sending it, or nothing was
	// sent to it). The feedback that ends such a silence starts the
	// measurement again: what was counted before it is not published.
	downlinkStaleAfter = 2 * downlinkWindow
	// downlinkMaxTransitStepUs ends the jitter chain on a jump no queue
	// explains (a reference-time wrap, a gap of seconds): it restarts.
	downlinkMaxTransitStepUs = 2_000_000
	// downlinkBaselineSpan is how far back the queueing delay's baseline
	// reaches: the smallest transit of the windows closed within it is the
	// transit of an empty queue. Long enough to see the queue drain between
	// bursts and to hold through a few seconds of overload, short enough
	// that a route change to a longer path stops reading as queueing soon.
	// Clock drift between the SFU and the browser is a few microseconds
	// over it.
	downlinkBaselineSpan    = 10 * time.Second
	downlinkBaselineWindows = 12
	// downlinkMaxQueueStepUs ends the baseline on a transit jump no queue
	// explains: the participant's 24-bit reference time wrapped (every 12.4
	// days), or its clock was set.
	downlinkMaxQueueStepUs = 30_000_000
)

func newDownlinkMeter() *downlinkMeter {
	now := time.Now()
	return &downlinkMeter{start: now, windowStart: now, partialAt: now}
}

// NewInterceptor makes the meter its own factory: the registry is built for
// one peer connection, so it is built once.
func (m *downlinkMeter) NewInterceptor(string) (interceptor.Interceptor, error) {
	return m, nil
}

func transportCCExtensionID(info *interceptor.StreamInfo) uint8 {
	for _, extension := range info.RTPHeaderExtensions {
		if extension.URI == sdp.TransportCCURI {
			return uint8(extension.ID)
		}
	}
	return 0
}

// BindLocalStream records the send time of every packet that carries a
// transport-wide sequence number.
func (m *downlinkMeter) BindLocalStream(info *interceptor.StreamInfo, writer interceptor.RTPWriter) interceptor.RTPWriter {
	id := transportCCExtensionID(info)
	if id == 0 {
		return writer
	}
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		if extension := header.GetExtension(id); len(extension) >= 2 {
			// time.Since reads only the monotonic clock, which is all Sub uses here.
			sequence := binary.BigEndian.Uint16(extension)
			size := len(payload) + downlinkPacketOverhead
			m.sizes[int(sequence)%downlinkRingSize].Store(uint32(size))
			m.sentBytes.Add(int64(size))
			m.recordSentAfter(sequence, time.Since(m.start))
		}
		return writer.Write(header, payload, attributes)
	})
}

func (m *downlinkMeter) recordSent(sequence uint16, now time.Time) {
	m.recordSentAfter(sequence, now.Sub(m.start))
}

// recordSentAfter stores sequence as sent elapsed after m.start.
func (m *downlinkMeter) recordSentAfter(sequence uint16, elapsed time.Duration) {
	micros := uint64(elapsed.Microseconds()) + 1
	m.sent[int(sequence)%downlinkRingSize].Store(uint64(sequence)<<48 | micros&(1<<48-1))
}

// sentAt returns the send time of sequence in microseconds since start, or
// false when the ring no longer (or never) held it.
func (m *downlinkMeter) sentAt(sequence uint16) (int64, bool) {
	slot := m.sent[int(sequence)%downlinkRingSize].Load()
	if slot == 0 || uint16(slot>>48) != sequence {
		return 0, false
	}
	return int64(slot&(1<<48-1)) - 1, true
}

// BindRTCPReader reads the participant's transport-cc feedback. The packets
// are parsed through the attributes, which cache them for the NACK
// interceptor and the router's relay.
func (m *downlinkMeter) BindRTCPReader(reader interceptor.RTCPReader) interceptor.RTCPReader {
	// One map per bound reader. The sender's relay reads one batch at a time
	// and is done with its packets before the next read, so the map is
	// cleared and reused for every read that passes nil attributes.
	reused := make(interceptor.Attributes)
	return interceptor.RTCPReaderFunc(func(buf []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
		if attributes == nil {
			clear(reused)
			attributes = reused
		}
		n, attributes, err := reader.Read(buf, attributes)
		if err != nil {
			return n, attributes, err
		}
		if attributes == nil {
			clear(reused)
			attributes = reused
		}
		packets, parseErr := attributes.GetRTCPPackets(buf[:n])
		if parseErr != nil {
			return n, attributes, nil
		}
		var now time.Time
		for _, packet := range packets {
			if feedback, ok := packet.(*rtcp.TransportLayerCC); ok {
				if now.IsZero() {
					now = time.Now()
				}
				m.onFeedback(feedback, now)
			}
		}
		return n, attributes, nil
	})
}

// onFeedback accounts one transport-cc feedback packet. It comes from the
// senders' RTCP readers (BindRTCPReader) or, for feedback naming one of the
// server's retransmission streams, from the stream guard (stream_guard.go
// readRTXFeedback). One feedback reaches only one of them: the library hands
// an RTCP packet only to the stream it names (srtp/v3@v3.1.3
// session_srtcp.go:215-257), and a transport-cc packet names one. Were one
// delivered twice, nothing would be counted twice: a packet's fate is
// recorded once (noteLostLocked, noteReceivedLocked).
func (m *downlinkMeter) onFeedback(feedback *rtcp.TransportLayerCC, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seenFeedback && feedback.FbPktCount == m.lastFbCount && feedback.BaseSequenceNumber == m.lastFbBase {
		return
	}
	m.seenFeedback, m.lastFbCount, m.lastFbBase = true, feedback.FbPktCount, feedback.BaseSequenceNumber
	m.feedbacks++
	previous := m.lastFeedback
	m.lastFeedback = now
	switch {
	case !previous.IsZero() && now.Sub(previous) >= downlinkStaleAfter:
		// Everything the open window counted is older than quality reports:
		// publishing it now, with lastFeedback just renewed, would hand it
		// out as current.
		m.dropWindowLocked(now)
	case now.Sub(m.windowStart) >= downlinkWindow:
		m.closeWindowLocked(now)
	}

	// The reference time counts 64 ms steps; deltas are in microseconds.
	arrivalUs := int64(feedback.ReferenceTime) * 64_000
	sequence := feedback.BaseSequenceNumber
	remaining := int(feedback.PacketStatusCount)
	deltaIndex := 0
	// A feedback reports consecutive sequence numbers up to the newest that
	// arrived, and the ring holds the last downlinkRingSize sent, so only the
	// last downlinkRingSize statuses of a feedback can be about a packet the
	// meter still knows. The ones ahead of them are stepped over, keeping the
	// sequence number and the arrival time in step, and a run-length chunk of
	// them in one step: it claims 8191 statuses in two bytes, so 40 bytes
	// claiming 65535 were walked one by one under the lock. It is the end
	// that counts, not the start: after an outage a browser reports up to
	// 32766 packets missing ahead of the first one that arrived.
	status := func(symbol uint16) {
		if remaining <= 0 {
			return
		}
		remaining--
		known := remaining < downlinkRingSize
		current := sequence
		sequence++
		switch symbol {
		case rtcp.TypeTCCPacketReceivedSmallDelta, rtcp.TypeTCCPacketReceivedLargeDelta:
			if deltaIndex >= len(feedback.RecvDeltas) {
				return
			}
			arrivalUs += feedback.RecvDeltas[deltaIndex].Delta
			deltaIndex++
			if known {
				m.noteReceivedLocked(current, arrivalUs)
			}
		case rtcp.TypeTCCPacketNotReceived:
			if known {
				m.noteLostLocked(current)
			}
		}
	}
	for _, chunk := range feedback.PacketChunks {
		switch chunk := chunk.(type) {
		case *rtcp.RunLengthChunk:
			run := int(chunk.RunLength)
			if early := min(run, remaining-downlinkRingSize); early > 0 {
				run -= early
				remaining -= early
				sequence += uint16(early)
				switch chunk.PacketStatusSymbol {
				case rtcp.TypeTCCPacketReceivedSmallDelta, rtcp.TypeTCCPacketReceivedLargeDelta:
					// Each delta is a byte or two of the feedback, so this
					// is bounded by its size and not by what it claims.
					for ; early > 0 && deltaIndex < len(feedback.RecvDeltas); early-- {
						arrivalUs += feedback.RecvDeltas[deltaIndex].Delta
						deltaIndex++
					}
				}
			}
			for ; run > 0 && remaining > 0; run-- {
				status(chunk.PacketStatusSymbol)
			}
		case *rtcp.StatusVectorChunk:
			for _, symbol := range chunk.SymbolList {
				if chunk.SymbolSize == rtcp.TypeTCCSymbolSizeOneBit && symbol == 1 {
					// A one-bit vector marks a received packet with 1; it
					// carries a small delta.
					symbol = rtcp.TypeTCCPacketReceivedSmallDelta
				}
				status(symbol)
			}
		}
	}
	m.publishPartialLocked(now)
}

// feedbackCount returns how many feedback packets onFeedback accounted.
func (m *downlinkMeter) feedbackCount() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.feedbacks
}

func (m *downlinkMeter) noteLostLocked(sequence uint16) {
	if _, known := m.sentAt(sequence); !known {
		return
	}
	slot := int(sequence) % downlinkRingSize
	if m.fateSeq[slot] == sequence && m.fate[slot] != 0 {
		return
	}
	m.fate[slot], m.fateSeq[slot], m.fateWindow[slot] = downlinkLost, sequence, m.window
	m.windowLost++
}

func (m *downlinkMeter) noteReceivedLocked(sequence uint16, arrivalUs int64) {
	sentUs, known := m.sentAt(sequence)
	if !known {
		return
	}
	slot := int(sequence) % downlinkRingSize
	if m.fateSeq[slot] == sequence {
		switch m.fate[slot] {
		case downlinkReceived:
			return
		case downlinkLost:
			// Reported missing, then late: it did arrive. Correct the
			// window that counted it while that window is still open.
			if m.fateWindow[slot] == m.window {
				m.windowLost--
				m.windowReceived++
			}
			m.fate[slot] = downlinkReceived
			return
		}
	}
	m.fate[slot], m.fateSeq[slot], m.fateWindow[slot] = downlinkReceived, sequence, m.window
	m.windowReceived++

	transitUs := arrivalUs - sentUs
	if m.jitterStarted && absInt64(transitUs-m.lastTransitUs) > downlinkMaxQueueStepUs {
		m.resetBaselineLocked()
	}
	if !m.windowHasTransit || transitUs < m.windowMinTransit {
		m.windowHasTransit, m.windowMinTransit = true, transitUs
	}
	m.notePairLocked(sequence, sentUs, arrivalUs)
	m.windowTransitSum += transitUs
	m.windowTransits++
	if m.jitterStarted {
		difference := math.Abs(float64(transitUs - m.lastTransitUs))
		if difference > downlinkMaxTransitStepUs {
			m.jitterUs = 0
		} else {
			m.jitterUs += (difference - m.jitterUs) / 16
		}
	}
	m.jitterStarted, m.lastTransitUs = true, transitUs
	if m.jitterUs > m.windowJitterUs {
		m.windowJitterUs = m.jitterUs
	}
}

func (m *downlinkMeter) closeWindowLocked(now time.Time) {
	m.result.Store(packDownlink(m.windowLost, m.windowReceived, m.windowJitterUs))
	m.resultQueue.Store(m.packQueueLocked(now))
	if m.windowTransits >= downlinkMinPackets {
		m.meanTransitUs = m.windowTransitSum / int64(m.windowTransits)
		m.meanWindow++
	}
	if m.windowHasTransit {
		m.baseline[m.baselineNext] = downlinkBaselineWindow{minTransit: m.windowMinTransit, at: now, ok: true}
		m.baselineNext = (m.baselineNext + 1) % downlinkBaselineWindows
	}
	m.startWindowLocked(now)
}

// packQueueLocked packs the open window's queueing delay: its smallest
// transit above the smallest of it and the baseline windows closed within
// downlinkBaselineSpan of now. The smallest transit, not a mean or the
// largest, so that a burst the queue absorbs and drains within the window
// (a keyframe, a few late packets on a radio link) is not counted: only a
// queue that never emptied in the whole window is. 0 when the window
// measured no transit.
func (m *downlinkMeter) packQueueLocked(now time.Time) uint64 {
	if !m.windowHasTransit {
		return 0
	}
	floor := m.windowMinTransit
	for _, window := range m.baseline {
		if window.ok && now.Sub(window.at) < downlinkBaselineSpan && window.minTransit < floor {
			floor = window.minTransit
		}
	}
	return packDownlinkQueue(m.windowLost+m.windowReceived, m.windowMinTransit-floor)
}

// resetBaselineLocked forgets every transit measured so far, for a jump in
// the participant's clock that no queue explains.
func (m *downlinkMeter) resetBaselineLocked() {
	m.baseline = [downlinkBaselineWindows]downlinkBaselineWindow{}
	m.windowHasTransit = false
}

// dropWindowLocked opens a window at now and publishes nothing of the one
// before it, for the feedback that ends a silence of downlinkStaleAfter. The
// last complete window goes too, being older still: there is no measurement
// until the new window has one, which is not the same as a measured zero.
// The jitter chain restarts as it does on a transit step no queue explains:
// the running value would seed the new window with the queueing of before
// the silence, and the first packet after it has no neighbour to be compared
// with.
func (m *downlinkMeter) dropWindowLocked(now time.Time) {
	m.result.Store(0)
	m.resultQueue.Store(0)
	m.jitterStarted, m.jitterUs = false, 0
	m.startWindowLocked(now)
}

func (m *downlinkMeter) startWindowLocked(now time.Time) {
	m.windowTransitSum, m.windowTransits = 0, 0
	m.partial.Store(0)
	m.partialQueue.Store(0)
	m.windowHasTransit = false
	m.window++
	m.windowStart, m.partialAt = now, now
	m.windowLost, m.windowReceived = 0, 0
	m.windowJitterUs = m.jitterUs
}

func (m *downlinkMeter) publishPartialLocked(now time.Time) {
	if now.Sub(m.partialAt) < downlinkPartialInterval || m.windowLost+m.windowReceived < downlinkPartialMinPackets {
		return
	}
	m.partialAt = now
	m.partial.Store(packDownlink(m.windowLost, m.windowReceived, m.windowJitterUs))
	m.partialQueue.Store(m.packQueueLocked(now))
}

// packDownlinkQueue packs a window's queueing delay in milliseconds (32
// bits) and packet count (31 bits) under a set top bit, so a stored window
// is never 0.
func packDownlinkQueue(packets int, queueUs int64) uint64 {
	if packets <= 0 {
		return 0
	}
	queueMs := uint64(min(max(queueUs+500, 0)/1000, 1<<32-1))
	return 1<<63 | queueMs<<31 | uint64(min(packets, 1<<31-1))
}

func unpackDownlinkQueue(value uint64) (queueMs, packets int) {
	return int(value >> 31 & (1<<32 - 1)), int(value & (1<<31 - 1))
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// packDownlink packs a window's loss tenths (11 bits), jitter in
// milliseconds (21 bits) and packet count (31 bits) under a set top bit, so a
// stored window is never 0.
func packDownlink(lost, received int, jitterUs float64) uint64 {
	packets := lost + received
	if packets <= 0 {
		return 0
	}
	loss10 := uint64(math.Round(float64(lost) * 1000 / float64(packets)))
	jitterMs := uint64(math.Min(math.Round(jitterUs/1000), 1<<21-1))
	return 1<<63 | loss10<<52 | jitterMs<<31 | uint64(min(packets, 1<<31-1))
}

func unpackDownlink(value uint64) (loss10, jitterMs, packets int) {
	return int(value >> 52 & (1<<11 - 1)), int(value >> 31 & (1<<21 - 1)), int(value & (1<<31 - 1))
}

// quality reports the worse of the window in progress and the last complete
// window, each measure on its own: loss in tenths of a percent, jitter in
// milliseconds, and the most packets either window counted. A window with no
// loss but a queue must not be hidden by one with a little loss and none. ok
// is false when neither window counted downlinkMinPackets packets, or no
// feedback arrived for two windows (the participant stopped sending it, or
// nothing was sent to it).
func (m *downlinkMeter) quality(now time.Time) (loss10, jitterMs, packets int, ok bool) {
	m.mu.Lock()
	stale := m.lastFeedback.IsZero() || now.Sub(m.lastFeedback) >= downlinkStaleAfter
	m.mu.Unlock()
	if stale {
		return 0, 0, 0, false
	}
	for _, value := range []uint64{m.result.Load(), m.partial.Load()} {
		if value == 0 {
			continue
		}
		windowLoss, windowJitter, windowPackets := unpackDownlink(value)
		if windowPackets < downlinkMinPackets {
			continue
		}
		loss10, jitterMs, packets = max(loss10, windowLoss), max(jitterMs, windowJitter), max(packets, windowPackets)
		ok = true
	}
	return loss10, jitterMs, packets, ok
}

// queueDelay reports how long the participant's download holds the SFU's
// packets in a queue, in milliseconds: the smallest transit of the window in
// progress and of the last complete window, whichever is larger, above the
// smallest transit of the last downlinkBaselineSpan. Transit is the
// participant's arrival time from its transport-cc feedback minus the SFU's
// send time; the two clocks' offset cancels in the difference. Unlike loss,
// which a lossy radio link shows without being full and NACK repairs, a
// queue that never empties for a whole window means more is sent than the
// download carries. ok is false under the same conditions as quality.
func (m *downlinkMeter) queueDelay(now time.Time) (queueMs int, ok bool) {
	m.mu.Lock()
	stale := m.lastFeedback.IsZero() || now.Sub(m.lastFeedback) >= downlinkStaleAfter
	m.mu.Unlock()
	if stale {
		return 0, false
	}
	for _, value := range []uint64{m.resultQueue.Load(), m.partialQueue.Load()} {
		if value == 0 {
			continue
		}
		windowQueue, windowPackets := unpackDownlinkQueue(value)
		if windowPackets < downlinkMinPackets {
			continue
		}
		queueMs, ok = max(queueMs, windowQueue), true
	}
	return queueMs, ok
}

// meanTransit returns the mean transit (arrival on the participant's clock
// minus the SFU's send time, so only differences mean anything) of the last
// complete window with enough packets, and that window's number.
func (m *downlinkMeter) meanTransit() (us int64, window uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.meanTransitUs, m.meanWindow
}

const (
	// downlinkPairGapUs is how close together two packets must have been sent
	// to be a pair, downlinkPairBytes how large the second must be for its
	// time on the link to stand out from the jitter, and downlinkPairMaxUs
	// what is taken for a disturbance instead.
	downlinkPairGapUs = 1000
	downlinkPairBytes = 600
	downlinkPairMaxUs = 400_000
	// The jitter of single pairs is larger than what they measure, but it
	// averages out: 25 ms of it leave about 3 ms over downlinkPairsNeeded
	// pairs, where a 1200-byte packet takes 24 ms at 400 kbit and 14 at 700.
	downlinkPairsNeeded = 120
	// downlinkPacketOverhead is what the wire adds to a payload: IP, UDP,
	// SRTP and RTP headers with their extensions.
	downlinkPacketOverhead = 70
)

// notePairLocked pairs an arrived packet with the one sent just before it.
func (m *downlinkMeter) notePairLocked(sequence uint16, sentUs, arrivalUs int64) {
	previous, previousArrivalUs, started := m.lastSequence, m.lastArrivalUs, m.pairStarted
	m.lastSequence, m.lastArrivalUs, m.pairStarted = sequence, arrivalUs, true
	if !started || sequence != previous+1 {
		return
	}
	size := int64(m.sizes[int(sequence)%downlinkRingSize].Load())
	if size < downlinkPairBytes {
		return
	}
	previousSentUs, known := m.sentAt(previous)
	apart := arrivalUs - previousArrivalUs
	if !known || sentUs-previousSentUs > downlinkPairGapUs || sentUs < previousSentUs || absInt64(apart) > downlinkPairMaxUs {
		return
	}
	m.pairs++
	m.pairBytes += size
	m.pairUs += apart
	if m.pairs >= 2*downlinkPairsNeeded {
		// Older pairs count half, so the rate follows the link.
		m.pairs, m.pairBytes, m.pairUs = m.pairs/2, m.pairBytes/2, m.pairUs/2
	}
}

// pairRate returns the bits per second the download carries, as the packet
// pairs show it, and false before there are enough of them.
func (m *downlinkMeter) pairRate() (bits int64, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pairs < downlinkPairsNeeded {
		return 0, false
	}
	// On a fast link the jitter can be all there is, of either sign.
	return m.pairBytes * 8 * 1_000_000 / max(m.pairUs, int64(m.pairs)*100), true
}
