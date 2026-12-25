package webrtc

import (
	"sync"
	"sync/atomic"
	"time"
)

// Early resends: on a download that loses packets and has room left, each
// video packet is sent a second time on the RTX stream shortly after the
// first, before the receiver can miss it. A lost packet is otherwise
// repaired by a NACK, which costs a round trip in which the picture stands
// still: with a 190 ms round trip and 5% loss, 17 to 19 s of every 60. The
// copy arrives before the next frame is due, so it adds no delay.
//
// The copies are as much video again, so they are sent only where they fit.
// Trying is not free: a second of overload leaves the browser's voice buffer
// larger for a minute, and so does a burst sent to measure the room. So the
// video's own packets measure it: those of one frame leave together, and how
// far apart they arrive is the download's rate (downlinkMeter.pairRate). The
// copies begin only if that rate has room for them. They then start at a quarter of the packets and grow to all of them, and the
// first sign that packets wait longer than before ends them for minutes. A
// share that seems to fit is not kept: on a 400 kbit download half the copies
// built no queue that lasted, but the voice packets waited behind them often
// enough to grow the listener's buffer from 100 to 170 ms. On 550 and 700
// kbit all of them fit and the buffer stayed as it was. Only the downlink
// meter's own numbers are used, nothing the participant says.
const (
	// earlyResendDelay keeps the copy out of the loss burst that took the
	// original, and is well inside a frame interval.
	earlyResendDelay = 25 * time.Millisecond
	// earlyResendLoss10 and earlyResendCalmQueueMs are the loss (in tenths of
	// a percent) and the queue a sample needs to count towards the next step.
	earlyResendLoss10      = 10
	earlyResendCalmQueueMs = 50
	// earlyResendFullQueueMs, the window's smallest queue, ends the copies. It
	// is under the queue at which the senders are told of an overloaded viewer
	// (media.viewerOverloadQueueMs), so the copies go before the picture is
	// lowered.
	earlyResendFullQueueMs = 80
	// The mean transit of a one-second window shows packets waiting behind
	// the copies long before the smallest one does. It ends the copies when it
	// is this far above its level before they began, once or twice in a row.
	// Without copies it varied by up to 18 ms on a path with 25 ms of jitter.
	earlyResendRiseUs      = 40_000
	earlyResendRiseTwiceUs = 25_000
	// earlyResendLearnWindows are needed to know that level.
	earlyResendLearnWindows = 5
	// earlyResendStepTime is how long a step is watched before the next one.
	earlyResendStepTime = 4 * time.Second
	// earlyResendCleanTime without loss ends the copies.
	earlyResendCleanTime = 20 * time.Second
	// earlyVoiceBits is the least room kept for what is sent beside the video:
	// one microphone at the top level with its headers, also while nobody
	// speaks. More is kept where more is sent, as in a room with several
	// voices. The rate must exceed the whole load by earlyRoomPercent.
	earlyVoiceBits   = 120_000
	earlyRoomPercent = 15
	// Copies that did not fit are tried again after earlyResendRetry, and
	// twice as long after each further failure. Copies that fitted for
	// earlyResendHeld before they failed start over with the short wait.
	earlyResendRetry    = time.Minute
	earlyResendRetryMax = 16 * time.Minute
	earlyResendHeld     = 2 * time.Minute
	// earlyResendCheck is how often the meter is read while copies are sent.
	// While none are, it is read on the responder's sweep, once a second.
	earlyResendCheck = 250 * time.Millisecond
	// earlyResendBytesPerSecond bounds the copies of one participant, so a
	// large screen share on a lossy link does not double what the server
	// encrypts and sends.
	earlyResendBytesPerSecond = 500_000 / 8
)

// earlyResendShare is how many of every four packets each step copies.
var earlyResendShare = [...]uint32{0, 1, 2, 4}

// earlyResendGate decides how many packets one participant is sent twice.
type earlyResendGate struct {
	// share is earlyResendShare of the current step. It is all a packet
	// costs while no copies are sent.
	share   atomic.Uint32
	counter atomic.Uint32

	mu      sync.Mutex
	checked time.Duration
	step    int
	// retryAt is when copies may be tried again and wait how long the next
	// failure keeps them off.
	retryAt time.Duration
	wait    time.Duration
	// startedAt is when the present copies began.
	startedAt time.Duration
	// levelUs is the smoothed mean transit without copies, over levelWindows
	// windows; window is the last one read and raised whether it was over
	// earlyResendRiseTwiceUs.
	levelUs      int64
	levelWindows int
	window       uint64
	raised       bool
	// videoBits is the video sent per second, on the wire, smoothed over the
	// readings; sentBytes counts what went out since the last one.
	videoBits int64
	// otherBits is the same for everything else sent, and allBytes the
	// meter's total at the last reading.
	otherBits  int64
	allBytes   int64
	sentBytes  atomic.Int64
	measuredAt time.Duration
	// calmSince is when the present run of samples with loss and no queue
	// began, lossAt when loss was last seen. Zero is none.
	calmSince time.Duration
	lossAt    time.Duration
	// budgetAt and budgetUsed are the second in progress and its bytes.
	budgetAt   time.Duration
	budgetUsed int
}

// downlinkReading is one reading of the downlink meter; known is false without
// a measurement.
type downlinkReading struct {
	loss10, queueMs int
	transitUs       int64
	window          uint64
	known           bool
	// rate is the download's in bits per second, zero while not known.
	rate int64
	// sentBytes is all that was sent to the participant so far.
	sentBytes int64
}

// observe takes one reading at now, on the responder's clock, and sets the
// share.
func (g *earlyResendGate) observe(now time.Duration, reading downlinkReading) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.checked = now
	if g.wait == 0 {
		g.wait = earlyResendRetry
	}
	if elapsed := now - g.measuredAt; elapsed >= 900*time.Millisecond {
		video, all := g.sentBytes.Swap(0), reading.sentBytes-g.allBytes
		g.allBytes = reading.sentBytes
		perSecond := func(bytes int64) int64 { return bytes * 8 * int64(time.Second) / int64(elapsed) }
		g.videoBits += (perSecond(video) - g.videoBits) / 4
		g.otherBits += (perSecond(max(all-video, 0)) - g.otherBits) / 4
		g.measuredAt = now
	}
	waiting := g.waitingLocked(reading)
	switch {
	case !reading.known:
		g.step, g.calmSince = 0, 0
	case waiting:
		g.calmSince = 0
		if g.step > 0 {
			g.failLocked(now)
		}
	case reading.loss10 >= earlyResendLoss10:
		g.lossAt = now
		if reading.queueMs > earlyResendCalmQueueMs || g.levelWindows < earlyResendLearnWindows || now < g.retryAt {
			g.calmSince = 0
			break
		}
		if g.calmSince == 0 {
			g.calmSince = now
		}
		if g.step == 0 && !g.fitsLocked(reading.rate) {
			break
		}
		if g.step < len(earlyResendShare)-1 && now-g.calmSince >= earlyResendStepTime {
			if g.step == 0 {
				g.startedAt = now
			}
			g.step++
			g.calmSince = now
		}
	case g.step > 0 && now-g.lossAt > earlyResendCleanTime:
		g.step, g.calmSince = 0, 0
	}
	g.share.Store(earlyResendShare[g.step])
}

// failLocked ends the copies for a while.
func (g *earlyResendGate) failLocked(now time.Duration) {
	g.step, g.calmSince = 0, 0
	if now-g.startedAt >= earlyResendHeld {
		g.wait = earlyResendRetry
	}
	g.retryAt = now + g.wait
	g.wait = min(2*g.wait, earlyResendRetryMax)
}

// fitsLocked reports whether a download of this rate has room for the video,
// its copies and everything else sent.
func (g *earlyResendGate) fitsLocked(rate int64) bool {
	return rate*100 >= (2*g.videoBits+max(g.otherBits, earlyVoiceBits))*(100+earlyRoomPercent)
}

// waitingLocked reports whether the reading shows packets waiting on the
// download: a queue, or with copies a mean transit above its level without
// them. Without copies it learns that level.
func (g *earlyResendGate) waitingLocked(reading downlinkReading) bool {
	if !reading.known {
		g.levelWindows, g.raised = 0, false
		return false
	}
	queued := reading.queueMs > earlyResendFullQueueMs
	if reading.window == g.window {
		return queued
	}
	g.window = reading.window
	rise := reading.transitUs - g.levelUs
	if g.step > 0 {
		over := rise > earlyResendRiseUs || (g.raised && rise > earlyResendRiseTwiceUs)
		g.raised = rise > earlyResendRiseTwiceUs
		return queued || over
	}
	g.raised = false
	if g.levelWindows == 0 {
		g.levelUs = reading.transitUs
	} else {
		g.levelUs += rise / 4
	}
	g.levelWindows++
	return queued
}

// due reports whether the meter should be read again.
func (g *earlyResendGate) due(now time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return now-g.checked >= earlyResendCheck
}

// take reports whether the packet of size bytes going out now is to be sent
// twice.
func (g *earlyResendGate) take(now time.Duration, size int) bool {
	share := g.share.Load()
	if share == 0 || g.counter.Add(1)%4 >= share {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if now-g.budgetAt >= time.Second {
		g.budgetAt, g.budgetUsed = now, 0
	}
	if g.budgetUsed+size > earlyResendBytesPerSecond {
		return false
	}
	g.budgetUsed += size
	return true
}

// observeDownlink reads the meter for the gate.
func (n *nackResponder) observeDownlink(now time.Duration) {
	if n.meter == nil {
		return
	}
	wall := time.Now()
	loss10, _, _, lossKnown := n.meter.quality(wall)
	queueMs, queueKnown := n.meter.queueDelay(wall)
	transitUs, window := n.meter.meanTransit()
	rate, _ := n.meter.pairRate()
	n.early.observe(now, downlinkReading{
		loss10: loss10, queueMs: queueMs, transitUs: transitUs, window: window,
		known: lossKnown && queueKnown, rate: rate, sentBytes: n.meter.sentBytes.Load(),
	})
}

// maybeResendEarly schedules the copy of a packet that just went out.
func (n *nackResponder) maybeResendEarly(stream *nackResponderStream, seq uint16, size int) {
	if !stream.rtx || n.meter == nil {
		return
	}
	n.early.sentBytes.Add(int64(size + downlinkPacketOverhead))
	if n.early.share.Load() == 0 {
		return
	}
	now := n.now()
	if n.early.due(now) {
		n.observeDownlink(now)
	}
	if n.early.take(now, size) {
		time.AfterFunc(earlyResendDelay, func() { n.resendEarly(stream, seq) })
	}
}

// resendEarly sends one packet again unasked. It leaves no mark on the
// packet: a request for it means the receiver has neither, and is answered
// like any first request.
func (n *nackResponder) resendEarly(stream *nackResponderStream, seq uint16) {
	resend := nackResends.Get().(*nackResend)
	defer nackResends.Put(resend)
	header, payload, status := stream.load(seq, n.now(), resend)
	if status != nackLoaded {
		// Unbound meanwhile, or already resent on request.
		return
	}
	stream.unmarkResend(seq, resend.stamp, resend.previousStamp)
	resend.early = true
	_, err := stream.writer.Write(header, payload, resend.attributes)
	resend.early = false
	if err == nil {
		nackResendTotals.early.Add(1)
	}
}
