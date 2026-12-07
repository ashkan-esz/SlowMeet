package media

import (
	"sync"
	"testing"
	"time"

	"SlowMeet/internal/metrics"

	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

// A keyframe holds back further keyframe requests while it is on its way to
// the receivers (keyFrameComing, keyFrameInTransit). The tests in this file
// are about the keyframe that reaches the pacer when the publication has no
// receiver to pass it to: it is thrown away, and nothing may wait for it.

// keyFrameFeed is a publication with the two ends of its video path in the
// test's hands: packets arrive as from the read loop, and the pacer runs only
// when asked to.
type keyFrameFeed struct {
	router  *Router
	pub     *publication
	frames  chan videoFrame
	frame   videoFrameBuffer
	history videoFrameHistory
}

func newKeyFrameFeed(t *testing.T, receiverIDs ...string) *keyFrameFeed {
	t.Helper()
	router, pub := newVideoKeyFrameRetryPublication(t)
	feed := &keyFrameFeed{router: router, pub: pub, frames: make(chan videoFrame, maxQueuedVideoFrames)}
	feed.prepare()
	for _, receiverID := range receiverIDs {
		feed.subscribe(receiverID)
	}
	return feed
}

// prepare gives the publication what queueVideoPacket and the pacer read.
func (f *keyFrameFeed) prepare() {
	f.pub.codec = pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}
	f.pub.limiter = newBitrateLimiterAt(0, time.Now)
	f.pub.videoDrops = &metrics.VideoDrops{}
	if f.pub.tracks == nil {
		f.pub.tracks = map[string]*publicationTarget{}
	}
	if f.pub.senders == nil {
		f.pub.senders = map[string]*pion.RTPSender{}
	}
}

// subscribe adds a receiver whose sender is new, as a completed negotiation
// leaves it.
func (f *keyFrameFeed) subscribe(receiverID string) *publicationTarget {
	target := newPublicationTarget(nil, targetVideoQueueDepth)
	target.needsNegotiationKeyFrame.Store(true)
	f.router.mu.Lock()
	f.pub.senders[receiverID] = &pion.RTPSender{}
	f.pub.tracks[receiverID] = target
	f.router.mu.Unlock()
	return target
}

func (f *keyFrameFeed) arrive(packets ...*rtp.Packet) {
	for _, packet := range packets {
		queueVideoPacket(f.pub, &f.frame, &f.history, f.frames, packet)
	}
}

// queueEmpty reports whether the pacer has taken every queued frame.
func (f *keyFrameFeed) queueEmpty() bool { return len(f.frames) == 0 }

// runPacer runs the pacer until done reports true, then stops it and waits
// for it to return. The pacer finishes a frame it found no receiver for before
// it looks at stop again, so with queueEmpty every such frame is dealt with
// when runPacer returns. A frame with receivers is given up between two
// packets on stop: wait for what the pacer records after it instead.
func (f *keyFrameFeed) runPacer(t *testing.T, done func() bool) {
	t.Helper()
	stop, finished := make(chan struct{}), make(chan struct{})
	go func() { defer close(finished); f.router.forwardVideoFrames(f.pub, f.frames, stop) }()
	deadline := time.Now().Add(5 * time.Second)
	for !done() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	reached := done()
	close(stop)
	<-finished
	if !reached {
		t.Fatal("the pacer did not get through the queued frames")
	}
}

// seriesContinues runs the next repeat of the publication's keyframe request
// series by hand and reports whether the series is still running after it,
// that is, whether the repeat went out and was not taken as answered.
func (f *keyFrameFeed) seriesContinues(t *testing.T) bool {
	t.Helper()
	key, request := onlyVideoKeyFrameRetry(t, f.router)
	stopVideoKeyFrameRetry(f.router, key)
	f.router.retryVideoKeyFrame(key, request)
	f.router.mu.RLock()
	_, continued := f.router.videoKeyFrameRetries[key]
	f.router.mu.RUnlock()
	stopVideoKeyFrameRetry(f.router, key)
	return continued
}

// A keyframe passes while nobody receives the publication; a viewer subscribes
// a moment later. The keyframe is gone, so the viewer must be able to get one:
// the server's first request goes out, the repeats go on until one arrives,
// and the viewer's own request is passed on. They were all held back for
// keyFrameArrivalLimit, and the viewer showed nothing for that long.
func TestKeyFrameNobodyReceivedDoesNotHoldBackANewReceiver(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t)
	before := time.Now().UnixNano()
	feed.arrive(vp8TestFrame(9_000, 100, 3, true)...)
	feed.runPacer(t, feed.queueEmpty)

	if now := time.Now(); feed.pub.keyFrameComing(now, now.UnixNano()) {
		t.Error("a keyframe that went to nobody is reported as on its way")
	}
	// Nor has it gone out to anyone, whenever the request was made.
	if feed.pub.keyFrameComing(time.Now(), before) {
		t.Error("a keyframe that went to nobody answers a request made before it arrived")
	}
	if forwarded, sent := feed.pub.lastKeyFrameForward.Load(), feed.pub.lastKeyFrameSent.Load(); forwarded != 0 || sent != 0 {
		t.Errorf("a keyframe that went to nobody is recorded as forwarded at %d and sent at %d", forwarded, sent)
	}
	if feed.pub.keyFrameInTransit(time.Now()) {
		t.Error("a keyframe that went to nobody is reported as in transit")
	}

	viewer := feed.subscribe("viewer")
	feed.router.RequestVideoKeyFrame("viewer")
	if feed.pub.lastKeyFrameRequest.Load() == 0 {
		t.Error("the new receiver's first keyframe request was not sent to the publisher")
	}
	if !feed.seriesContinues(t) {
		t.Error("the new receiver's request series ended as answered by a keyframe it never got")
	}
	// A second later, clear of the shared request budget the lines above used.
	route := &feedbackRoute{pub: feed.pub, videoTarget: viewer}
	if !route.keyFrameRequestAllowed(time.Now().Add(time.Second)) {
		t.Error("the new receiver's own keyframe request was refused")
	}
}

// The same when the receivers exist but are all on another simulcast layer:
// the layer's keyframe goes to nobody, and a receiver that then moves to the
// layer must have its keyframe asked for.
func TestKeyFrameOfAnUnselectedLayerDoesNotHoldBackTheSwitchToIt(t *testing.T) {
	t.Parallel()
	router, retry := newVideoKeyFrameRetryPublication(t)
	router.videoSubscriptionsSet["receiver"] = true
	router.videoSubscriptions["receiver"] = map[string]struct{}{"publisher": {}}
	router.cameraLayers["receiver"] = "low"
	medium := newTestLayerPublication(t, router, "medium")
	low := newTestLayerPublication(t, router, "low")
	now := time.Now()
	medium.lastPacketAt.Store(now.UnixNano())
	low.lastPacketAt.Store(now.UnixNano())
	medium.source, medium.remote = retry.source, retry.remote
	medium.senders = map[string]*pion.RTPSender{"receiver": {}}
	feed := &keyFrameFeed{router: router, pub: medium, frames: make(chan videoFrame, maxQueuedVideoFrames)}
	feed.prepare()

	feed.arrive(vp8TestFrame(9_000, 100, 2, true)...)
	feed.runPacer(t, feed.queueEmpty)
	if got := len(medium.tracks["receiver"].pending); got != 0 {
		t.Fatalf("a receiver on the low layer got %d packets of the medium layer", got)
	}

	router.mu.Lock()
	router.cameraLayers["receiver"] = "medium"
	router.mu.Unlock()
	feed.arrive(vp8TestFrame(12_000, 102, 1, false)...)
	// The pacer asks for the keyframe after it has passed the frame on, and
	// starts the request series before it writes the request.
	feed.runPacer(t, func() bool {
		router.mu.RLock()
		defer router.mu.RUnlock()
		return len(router.videoKeyFrameRetries) != 0
	})
	if medium.lastKeyFrameRequest.Load() == 0 {
		t.Fatal("the receiver's switch to the layer did not ask its publisher for a keyframe")
	}
}

// Unchanged: a keyframe that has started to arrive, or has arrived and waits
// for the pacer, still holds every further request back. Asking twice doubles
// the wait on a small bitrate (B23 in docs/network-testing.md). A receiver
// that subscribed in the meantime gets that keyframe.
func TestKeyFrameNotYetTakenByThePacerStillHoldsRequestsBack(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t)
	keyFrame := vp8TestFrame(9_000, 100, 3, true)
	feed.arrive(keyFrame[:1]...)

	viewer := feed.subscribe("viewer")
	feed.router.RequestVideoKeyFrame("viewer")
	if feed.pub.lastKeyFrameRequest.Load() != 0 {
		t.Fatal("a keyframe was asked for while one was arriving")
	}
	route := &feedbackRoute{pub: feed.pub, videoTarget: viewer}
	if route.keyFrameRequestAllowed(time.Now()) {
		t.Fatal("a receiver's own request was passed on while a keyframe was arriving")
	}

	feed.arrive(keyFrame[1:]...)
	if len(feed.frames) != 1 {
		t.Fatalf("frames queued = %d, want the keyframe", len(feed.frames))
	}
	if now := time.Now(); !feed.pub.keyFrameComing(now, now.UnixNano()) {
		t.Fatal("a keyframe waiting for the pacer is not reported as on its way")
	}
	if route.keyFrameRequestAllowed(time.Now()) {
		t.Fatal("a receiver's own request was passed on while a keyframe waited for the pacer")
	}
	if feed.seriesContinues(t) {
		t.Fatal("the request was repeated while a keyframe waited for the pacer")
	}
	if feed.pub.lastKeyFrameRequest.Load() != 0 {
		t.Fatal("a keyframe was asked for while one waited for the pacer")
	}

	feed.runPacer(t, func() bool { return feed.pub.lastKeyFrameSent.Load() != 0 })
	if got := len(viewer.pending); got != len(keyFrame) {
		t.Fatalf("the receiver that subscribed while the keyframe arrived got %d of its %d packets", got, len(keyFrame))
	}
}

// Unchanged: a keyframe that went out to a receiver counts as forwarded and
// sent, and answers the request that asked for it.
func TestKeyFrameSomeoneReceivedCountsAsForwardedAndSent(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t, "viewer")
	feed.router.RequestVideoKeyFrameForPublisher("publisher")
	_, request := onlyVideoKeyFrameRetry(t, feed.router)
	time.Sleep(time.Millisecond)

	feed.arrive(vp8TestFrame(9_000, 100, 3, true)...)
	started := feed.pub.lastKeyFrameStart.Load()
	feed.runPacer(t, func() bool { return feed.pub.lastKeyFrameSent.Load() != 0 })

	forwarded, sent := feed.pub.lastKeyFrameForward.Load(), feed.pub.lastKeyFrameSent.Load()
	if started == 0 || feed.pub.lastKeyFrameStart.Load() != started {
		t.Fatalf("the keyframe's arrival time changed from %d to %d when it went out", started, feed.pub.lastKeyFrameStart.Load())
	}
	if forwarded < started || sent < forwarded {
		t.Fatalf("started %d, forwarded %d, sent %d: want them in that order", started, forwarded, sent)
	}
	if !feed.pub.keyFrameComing(time.Now(), request.startedAt) {
		t.Fatal("the keyframe that went out is not seen by the request that asked for it")
	}
	if feed.seriesContinues(t) {
		t.Fatal("the request was repeated after its keyframe went out")
	}
	if !feed.pub.keyFrameInTransit(time.Unix(0, sent).Add(time.Millisecond)) {
		t.Fatal("a keyframe sent a millisecond ago is not reported as in transit")
	}
	if now := time.Now(); feed.pub.keyFrameComing(now, now.UnixNano()) {
		t.Fatal("a keyframe that already went out is reported as coming to a later receiver")
	}
}

// The next keyframe starts to arrive while the pacer still holds an older one
// that it then finds no receiver for. Only the older one is gone: the newer is
// on its way to whoever has subscribed by the time the pacer takes it.
func TestKeyFrameArrivingBehindADiscardedOneIsStillComing(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t)
	feed.arrive(vp8TestFrame(9_000, 100, 3, true)...)
	older := feed.pub.lastKeyFrameStart.Load()
	// The two arrival times must differ for the test to tell them apart.
	time.Sleep(time.Millisecond)
	next := vp8TestFrame(12_000, 103, 3, true)
	feed.arrive(next[:1]...)
	newer := feed.pub.lastKeyFrameStart.Load()
	if newer == older {
		t.Fatal("the second keyframe's arrival was not recorded")
	}

	feed.runPacer(t, feed.queueEmpty)

	if got := feed.pub.lastKeyFrameStart.Load(); got != newer {
		t.Fatalf("the arriving keyframe's start changed from %d to %d when the older one was thrown away", newer, got)
	}
	if now := time.Now(); !feed.pub.keyFrameComing(now, now.UnixNano()) {
		t.Fatal("the arriving keyframe is not reported as on its way")
	}
	if !feed.pub.keyFrameInTransit(time.Now()) {
		t.Fatal("the arriving keyframe is not reported as in transit")
	}
	viewer := feed.subscribe("viewer")
	feed.router.RequestVideoKeyFrame("viewer")
	if feed.pub.lastKeyFrameRequest.Load() != 0 {
		t.Fatal("a keyframe was asked for while the next one was arriving")
	}

	feed.arrive(next[1:]...)
	feed.runPacer(t, func() bool { return feed.pub.lastKeyFrameSent.Load() != 0 })
	if got := len(viewer.pending); got != len(next) {
		t.Fatalf("the receiver got %d of the arriving keyframe's %d packets", got, len(next))
	}
}

// A repair frame is one lost packet sent again to the receivers that missed
// it, not a keyframe on its way to everyone. That the pacer finds nobody for
// it says nothing about the keyframe that is arriving, even for a repair that
// carries the keyframe's marks.
func TestRepairFrameWithNoReceiverLeavesTheArrivingKeyFrameAlone(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t)
	keyFrame := vp8TestFrame(9_000, 100, 3, true)
	feed.arrive(keyFrame[:1]...)
	started := feed.pub.lastKeyFrameStart.Load()
	if started == 0 {
		t.Fatal("the keyframe's arrival was not recorded")
	}

	left := newPublicationTarget(nil, targetVideoQueueDepth)
	feed.frames <- videoFrame{
		single: keyFrame[0], repairTargets: []*publicationTarget{left},
		keyFrame: true, keyFrameStart: started,
	}
	feed.runPacer(t, feed.queueEmpty)

	if got := feed.pub.lastKeyFrameStart.Load(); got != started {
		t.Fatalf("a repair frame nobody needed changed the keyframe's arrival time from %d to %d", started, got)
	}
	if forwarded, sent := feed.pub.lastKeyFrameForward.Load(), feed.pub.lastKeyFrameSent.Load(); forwarded != 0 || sent != 0 {
		t.Fatalf("a repair frame nobody needed is recorded as a keyframe forwarded at %d and sent at %d", forwarded, sent)
	}
	if now := time.Now(); !feed.pub.keyFrameComing(now, now.UnixNano()) {
		t.Fatal("the arriving keyframe is no longer reported as on its way")
	}
}

// A keyframe whose last packet never arrives is passed on when the next frame
// begins (forwardFrameWithoutEnd). Thrown away for want of a receiver, it must
// not hold requests back either.
func TestKeyFrameWithoutItsEndThatNobodyReceivedIsNotComing(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t)
	keyFrame := vp8TestFrame(9_000, 100, 3, true)
	feed.arrive(keyFrame[:2]...)
	feed.arrive(vp8TestFrame(12_000, 103, 2, false)[:1]...)
	if len(feed.frames) != 1 {
		t.Fatalf("frames queued = %d, want the keyframe without its end", len(feed.frames))
	}
	feed.runPacer(t, feed.queueEmpty)
	if now := time.Now(); feed.pub.keyFrameComing(now, now.UnixNano()) {
		t.Fatal("a keyframe without its end that went to nobody is reported as on its way")
	}
}

// A receiver moves to a simulcast layer, its publisher is asked for a
// keyframe, and the receiver is moved off the layer again before the keyframe
// is there. That keyframe goes to nobody, which does not answer the request;
// the repeats must end all the same, or the publisher is asked for two more
// keyframes on a layer nobody watches.
func TestKeyFrameRepeatsEndWhenNobodyIsLeftOnTheLayer(t *testing.T) {
	t.Parallel()
	router, retry := newVideoKeyFrameRetryPublication(t)
	router.videoSubscriptionsSet["receiver"] = true
	router.videoSubscriptions["receiver"] = map[string]struct{}{"publisher": {}}
	router.cameraLayers["receiver"] = "medium"
	medium := newTestLayerPublication(t, router, "medium")
	low := newTestLayerPublication(t, router, "low")
	now := time.Now()
	medium.lastPacketAt.Store(now.UnixNano())
	low.lastPacketAt.Store(now.UnixNano())
	medium.source, medium.remote = retry.source, retry.remote
	medium.senders = map[string]*pion.RTPSender{"receiver": {}}
	feed := &keyFrameFeed{router: router, pub: medium, frames: make(chan videoFrame, maxQueuedVideoFrames)}
	feed.prepare()

	// The receiver's first frame on the layer starts the request series.
	feed.arrive(vp8TestFrame(9_000, 100, 1, false)...)
	feed.runPacer(t, func() bool {
		router.mu.RLock()
		defer router.mu.RUnlock()
		return len(router.videoKeyFrameRetries) != 0
	})
	first := medium.lastKeyFrameRequest.Load()
	if first == 0 {
		t.Fatal("the receiver's start on the layer did not ask its publisher for a keyframe")
	}

	router.mu.Lock()
	router.cameraLayers["receiver"] = "low"
	router.mu.Unlock()
	feed.arrive(vp8TestFrame(12_000, 101, 3, true)...)
	feed.runPacer(t, feed.queueEmpty)
	if now := time.Now(); medium.keyFrameComing(now, now.UnixNano()) {
		t.Fatal("the keyframe that went to nobody is reported as on its way")
	}

	if feed.seriesContinues(t) {
		t.Fatal("the request series goes on for a layer nobody is on")
	}
	if got := medium.lastKeyFrameRequest.Load(); got != first {
		t.Fatal("the publisher was asked for another keyframe on a layer nobody is on")
	}
}

// The same with the two goroutines of a publication really racing: the read
// loop records the next keyframe's first packet while the pacer throws the
// one before it away. Whichever comes first, the arriving keyframe must still
// be reported.
func TestKeyFrameDiscardDoesNotOverwriteAConcurrentArrival(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t)
	const rounds = 200
	timestamp, sequence := uint32(9_000), uint16(100)
	next := vp8TestFrame(timestamp, sequence, 2, true)
	feed.arrive(next[:1]...)
	for round := range rounds {
		// The keyframe in arrival completes and waits for the pacer.
		feed.arrive(next[1:]...)
		timestamp, sequence = timestamp+3_000, sequence+2
		next = vp8TestFrame(timestamp, sequence, 2, true)

		var arrived sync.WaitGroup
		arrived.Add(1)
		go func() {
			defer arrived.Done()
			feed.arrive(next[:1]...)
		}()
		feed.runPacer(t, feed.queueEmpty)
		arrived.Wait()

		if now := time.Now(); !feed.pub.keyFrameComing(now, now.UnixNano()) || !feed.pub.keyFrameInTransit(now) {
			t.Fatalf("round %d: the keyframe that started to arrive while the one before it was thrown away is not reported", round)
		}
	}
}
