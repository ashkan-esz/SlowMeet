package media

import (
	"sync/atomic"
	"time"
)

// forwardLossWindow is the length of one forwarded-loss measurement window.
const forwardLossWindow = time.Second

// forwardLoss measures, for one publication, the share of the publisher's
// sequence numbers the SFU did not forward: what a receiver on a perfect
// downlink would count as lost. It covers everything between the publisher's
// encoder and the receivers' links — uplink loss the SFU's NACKs did not
// recover in time, frames skipped because their retransmissions came after
// they were forwarded, and frames the FPS gate or a full pacer queue dropped.
// A receiver discounts it from its streams so that loss is not charged to its
// own link (B1 in docs/network-testing.md). A sender's own uplink report
// cannot do this: the SFU's NACKs recover its packets, so the sender reads
// 0 % while the late ones are still never forwarded.
//
// observe and skip run on the publication's single forwarding goroutine;
// lossTenths may be read from any goroutine.
type forwardLoss struct {
	started    bool
	lastSeq    uint16
	ext        int64     // extended sequence number of lastSeq
	advancedAt time.Time // when lastSeq was forwarded
	// skipped is set while the publication has packets it is not asked to
	// forward (skip); skipTo is the newest of them. The first forwarded packet
	// newer than skipTo clears it.
	skipped bool
	skipTo  uint16
	// The window in progress expects the sequence numbers firstExt..maxExt
	// and has forwarded count of them.
	windowStart time.Time
	firstExt    int64
	maxExt      int64
	count       int64
	partialAt   time.Time

	// result is the last complete window: loss in tenths of a percent in the
	// low 32 bits and the window's forwarded packet count above, or 0 before
	// the first window completes.
	result atomic.Int64
	// partial is the window in progress, in result's encoding, refreshed at
	// most every forwardPartialInterval once it spans forwardPartialMinPackets
	// sequence numbers; 0 when it does not yet. An impairment reaches a
	// receiver's one-second sample before the window that holds it completes;
	// with completed windows only, the first second of a sender's new loss
	// was under-reported and the receiver charged the rest to its own link.
	partial atomic.Int64
	// lastObserved is the UnixNano time of the last observe, 0 before the
	// first; a layer silent for forwardStaleAfter is no longer reported.
	lastObserved atomic.Int64
}

const (
	// forwardPartialInterval is how often the window in progress is
	// published; forwardPartialMinPackets is the fewest sequence numbers it
	// must span to be worth reporting.
	forwardPartialInterval   = 250 * time.Millisecond
	forwardPartialMinPackets = 10
)

// forwardStaleAfter is how long a layer may go without a forwarded packet
// before its windows stop describing it. A browser that pauses a simulcast
// layer leaves that layer's last window behind, and it must not be reported.
const forwardStaleAfter = 2 * forwardLossWindow

// skip notes that the publication has a packet, sequence, that it is not asked
// to forward: nobody is subscribed to it, or every receiver is on another
// simulcast layer. The publisher's sequence numbers run on meanwhile, and what
// nobody was to be sent nobody lost. Without the note the meter cannot tell
// such a stretch from an outage: the receiver that comes back to a layer would
// find it reported as losing nearly everything, and every receiver caps that
// sender's camera at low on such a report (chooseSenderCameraLayers in
// web/js/adaptation-policy.js).
//
// The note holds how far the stretch has come, not only that there is one.
// The meter then carries on from that number, whatever is forwarded first: a
// resend of a packet from inside the stretch is not taken for the stream's
// next packet, and a stretch of more than half the sequence space, which seen
// from the last forwarded packet reads as backwards, cannot leave the meter
// taking every packet for a late one until the numbers come round.
//
// The packets a paused publication's read loop drops are not noted: they never
// reach the goroutine that calls observe. Only a shared screen is ever paused
// (SetPublicationActive), and a screen's loss is not reported (forwardLossAt).
func (f *forwardLoss) skip(sequence uint16) {
	if !f.started {
		// Nothing forwarded yet: the first packet that is starts the count.
		return
	}
	if !f.skipped {
		if int16(sequence-f.lastSeq) <= 0 {
			// A late packet nobody was left to want: no stretch of the
			// stream begins with it.
			return
		}
		f.skipped = true
		f.skipTo = sequence
		return
	}
	if int16(sequence-f.skipTo) > 0 {
		f.skipTo = sequence
	}
}

// forwardLayerLive reports whether a layer whose last observe was at
// lastObserved (UnixNano, 0 before the first) still describes its stream at
// now. A layer with no observe on record is not judged stale.
func forwardLayerLive(lastObserved int64, now time.Time) bool {
	return lastObserved == 0 || now.UnixNano()-lastObserved <= int64(forwardStaleAfter)
}

// The reported loss is the higher of the window in progress and the last
// complete window. A receiver samples its own streams on its own one-second
// clock, so a window boundary on either side can put a burst of unforwarded
// packets in the receiver's sample but not in the SFU's matching window; the
// window in progress (published every 250 ms) together with the last
// complete one covers that. Holding the worst of the last three windows as
// well over-stated a sender's loss: each window is a noisy count of about 50
// audio packets, the worst of four read a 10 % uplink as 14-20 %, and the
// excess cancelled a receiver's own download loss.

// observe records one packet forwarded to the publication's receivers.
func (f *forwardLoss) observe(sequence uint16, now time.Time) {
	if f.started && f.skipped && int16(sequence-f.skipTo) <= 0 {
		// A resend from inside the stretch that was not to be forwarded, or
		// from before it: no window expects it. Nor does it make the layer
		// live again, which would put the figure of before the stretch back
		// in the report.
		return
	}
	f.lastObserved.Store(now.UnixNano())
	if !f.started {
		f.started = true
		f.lastSeq = sequence
		f.ext = 0
		f.advancedAt = now
		f.startWindow(0, 0, now)
		f.count = 1
		return
	}
	if f.skipped {
		// The stream is forwarded again. The numbers up to skipTo were
		// skipped on purpose, so the count carries on as if skipTo had been
		// the last packet forwarded; what is missing between it and this
		// packet was to be forwarded and is loss.
		f.skipped = false
		f.lastSeq = f.skipTo
	}
	delta := int64(int16(sequence - f.lastSeq))
	ext := f.ext + delta
	stale := false
	if delta > 0 {
		stale = now.Sub(f.advancedAt) >= forwardStaleAfter
		f.lastSeq, f.ext, f.advancedAt = sequence, ext, now
	}
	// Only an in-order packet opens the next window: a late one takes the
	// sequence number of a span the previous window already counted, and
	// would make the new window expect every sequence since it.
	if delta > 0 && (stale || now.Sub(f.windowStart) >= forwardLossWindow) {
		if stale {
			// Nothing was forwarded in order for forwardStaleAfter. What the
			// windows hold is of the stream before that, and published now,
			// with a packet just observed, it would be read as current: a
			// window left open when the last receiver went away was handed
			// to the one that came back minutes later.
			f.result.Store(0)
		} else {
			f.closeWindow()
		}
		// The new window expects from the sequence number after the last one
		// the window before it expected, not from this packet: a burst that
		// was not forwarded across the edge is otherwise expected by neither
		// window and read as 0 % in both, and so was any outage longer than
		// a window.
		f.startWindow(f.maxExt+1, ext, now)
		f.count = 1
		if stale && f.maxExt-f.firstExt+1 >= forwardPartialMinPackets {
			// The stream is back from an outage. The receivers count what
			// they missed with this very packet, and there is no window
			// before this one left to speak for it: say so now and not in
			// forwardPartialInterval. After two seconds without a packet
			// the figure is high whatever follows.
			if value, ok := f.windowValue(); ok {
				f.partial.Store(value)
			}
		}
		return
	}
	if ext < f.firstExt {
		// A late packet from before the window began: it was forwarded, but
		// belongs to the previous span.
		return
	}
	if ext > f.maxExt {
		f.maxExt = ext
	}
	f.count++
	if now.Sub(f.partialAt) >= forwardPartialInterval && f.maxExt-f.firstExt+1 >= forwardPartialMinPackets {
		f.partialAt = now
		if value, ok := f.windowValue(); ok {
			f.partial.Store(value)
		}
	}
}

// startWindow opens a window at now that expects the sequence numbers
// first..last. Nothing of it is published until forwardPartialInterval has
// passed, also when it opens with a gap behind a short break: one forwarded
// packet behind 15 that were not would read 94 %, where the second that holds
// the gap lost 23 %.
func (f *forwardLoss) startWindow(first, last int64, now time.Time) {
	f.windowStart = now
	f.partialAt = now
	f.partial.Store(0)
	f.firstExt = first
	f.maxExt = last
	f.count = 0
}

// windowValue is the current window's loss in result's encoding.
func (f *forwardLoss) windowValue() (int64, bool) {
	expected := f.maxExt - f.firstExt + 1
	if expected <= 0 || f.count <= 0 {
		return 0, false
	}
	forwarded := f.count
	if forwarded > expected {
		forwarded = expected
	}
	return f.count<<32 | (expected-forwarded)*1000/expected, true
}

func (f *forwardLoss) closeWindow() {
	value, ok := f.windowValue()
	if !ok {
		return
	}
	f.result.Store(value)
}

// lossTenths reports the higher forwarded loss, in tenths of a percent, of the
// window in progress and the last complete window,
// and how many packets the latest complete one forwarded (the window in
// progress's before the first completes); ok is false with neither.
func (f *forwardLoss) lossTenths() (loss10 int, packets int64, ok bool) {
	value, partial := f.result.Load(), f.partial.Load()
	if value == 0 && partial == 0 {
		return 0, 0, false
	}
	packets = value >> 32
	if value == 0 {
		packets = partial >> 32
	}
	loss10 = -1
	consider := func(candidate int64) {
		if candidate != 0 && int(candidate&0xffffffff) > loss10 {
			loss10 = int(candidate & 0xffffffff)
		}
	}
	consider(value)
	consider(partial)
	return loss10, packets, true
}

// ForwardLoss reports the share of sourceID's audio and camera packets the SFU
// did not forward over the last measurement window, in tenths of a percent, or
// -1 when it has no measurement for that kind. For a simulcast camera it is
// the layer that forwarded the most packets, the one most receivers get.
func (r *Router) ForwardLoss(sourceID string) (audioLoss10, videoLoss10 int) {
	return r.forwardLossAt(sourceID, time.Now())
}

// forwardLossAt is ForwardLoss as of now, skipping layers that have gone stale.
func (r *Router) forwardLossAt(sourceID string, now time.Time) (audioLoss10, videoLoss10 int) {
	audioLoss10, videoLoss10 = -1, -1
	var videoPackets int64
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, pub := range r.pubs {
		if pub.sourceID != sourceID {
			continue
		}
		loss10, packets, ok := pub.forwardLoss.lossTenths()
		if !ok || !forwardLayerLive(pub.forwardLoss.lastObserved.Load(), now) {
			continue
		}
		switch pub.role {
		case SourceRoleAudio:
			audioLoss10 = loss10
		case SourceRoleCamera:
			if packets > videoPackets {
				videoPackets, videoLoss10 = packets, loss10
			}
		}
	}
	return audioLoss10, videoLoss10
}
