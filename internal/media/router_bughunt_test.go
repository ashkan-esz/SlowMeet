package media

import (
	"errors"
	"testing"
	"time"

	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"

	"SlowMeet/internal/webrtc"
)

// A resumed publisher that drops and resumes again must get a full expiry
// window from its latest Register; the timer armed by the earlier Register must
// not remove the kept publication first (item 23).
func TestKeptPublicationLatestResumeSetsExpiry(t *testing.T) {
	t.Parallel()
	// The window is wide so the checks below have a large margin against
	// scheduler load and -race slowdowns.
	const timeout = time.Second
	router := NewRouter()
	router.keptPublicationTimeout = timeout
	oldPeer, newPeer := &webrtc.Peer{}, &webrtc.Peer{}
	router.Register("p", oldPeer, nil)
	pub := &publication{key: "p/camera", sourceID: "p", role: SourceRoleCamera, source: oldPeer,
		tracks: map[string]*publicationTarget{}, senders: map[string]*pion.RTPSender{}}
	router.mu.Lock()
	router.pubs[pub.key] = pub
	router.mu.Unlock()
	router.HoldPublications("p")
	router.reportPublicationReadStop(pub, errors.New("peer closed"))
	registered := func() bool {
		router.mu.RLock()
		defer router.mu.RUnlock()
		return router.pubs[pub.key] == pub
	}

	// The first resume arms a timer due at +timeout.
	router.Register("p", newPeer, nil)
	// Hold r.mu while that timer fires, so its callback is blocked on the lock
	// when the latest resume re-arms the expiry. The callback must then see that
	// its timer is no longer pub.expiry and leave the publication alone.
	router.mu.Lock()
	time.Sleep(timeout + timeout/2)
	router.expireKeptPublicationLocked(pub)
	router.mu.Unlock()
	// The latest deadline is at +timeout from the re-arm; check well before it.
	time.Sleep(timeout / 2)
	if !registered() {
		t.Fatal("an earlier resume's expiry removed the publication before the latest resume's window")
	}
	waitKeptPublicationRemoved(t, func() bool { return !registered() })
}

// A receiver whose sender is bound while a keyframe series for the same
// publication is running must be asked for a keyframe of its own: the keyframe
// the series is waiting on may have been taken by the pacer before the new
// sender was bound (item 24).
func TestNewReceiverSenderRestartsRunningKeyFrameSeries(t *testing.T) {
	t.Parallel()
	router, pub := newVideoKeyFrameRetryPublication(t, "a", "b")
	pub.tracks = map[string]*publicationTarget{
		"a": newPublicationTarget(nil, 1),
		"b": newPublicationTarget(nil, 1),
	}
	pub.tracks["a"].needsNegotiationKeyFrame.Store(true)
	pub.tracks["b"].needsNegotiationKeyFrame.Store(true)

	router.RequestVideoKeyFrame("a")
	onlyVideoKeyFrameRetry(t, router)
	time.Sleep(time.Millisecond)
	// The pacer forwards the requested keyframe before b's sender is bound.
	pub.lastKeyFrameForward.Store(time.Now().UnixNano())

	router.RequestVideoKeyFrame("b")
	key, series := onlyVideoKeyFrameRetry(t, router)
	defer stopVideoKeyFrameRetry(router, key)
	if series.startedAt <= pub.lastKeyFrameForward.Load() {
		t.Fatal("the running series predates the keyframe, so the newly bound receiver was not asked")
	}
}

// A second swap that lands before the first resumed packet reached the middle
// target must still continue the receiver's audio stream from the last packet
// the receiver got, not restart it at the new source's own numbering (item 26).
func TestAudioRebaseChainContinuesPastSilentPredecessor(t *testing.T) {
	t.Parallel()
	first := &publicationTarget{}
	first.lastAudio.Store(uint64(100)<<32 | uint64(5000))
	first.hasLastAudio.Store(true)
	middle := &publicationTarget{audioRebase: &audioRebase{predecessor: first}}
	last := &publicationTarget{audioRebase: &audioRebase{predecessor: middle}}

	out := last.audioRebase.apply(&rtp.Packet{Header: rtp.Header{SequenceNumber: 7, Timestamp: 9000}})
	if out.SequenceNumber != 101 {
		t.Fatalf("sequence number = %d, want 101 (continuing the receiver's stream)", out.SequenceNumber)
	}
	if out.Timestamp != 5960 {
		t.Fatalf("timestamp = %d, want 5960 (one frame after the last packet)", out.Timestamp)
	}
}

// After the wall clock steps back, stamps taken before the step lie in the
// future. They must not hold the keyframe request budgets shut for the length
// of the step (item 27).
func TestWallClockStepDoesNotHoldKeyFrameBudgetShut(t *testing.T) {
	t.Parallel()
	now := time.Now()
	stepped := now.Add(5 * time.Minute).UnixNano()

	pub := &publication{}
	pub.lastKeyFrameRequest.Store(stepped)
	if !pub.allowKeyFrameRequest(now) {
		t.Fatal("publication keyframe budget refused every request after a backward clock step")
	}

	target := &publicationTarget{}
	target.lastRelayedKeyFrameRequest.Store(stepped)
	if !target.receiverKeyFrameRequestClear(now) {
		t.Fatal("receiver keyframe request gate refused after a backward clock step")
	}
	if !target.takeRelayedKeyFrameRequest(now) {
		t.Fatal("receiver could not relay a keyframe request after a backward clock step")
	}
}

// A simulcast layer whose packets stop across a backward wall-clock step must
// still be seen as stalled when its next frame arrives (item 28).
func TestWallClockStepDoesNotHideLayerStall(t *testing.T) {
	t.Parallel()
	now := time.Now()
	pub := &publication{layer: "medium"}
	pub.lastPacketAt.Store(now.Add(5 * time.Second).UnixNano())

	pub.noteVideoPacket(&rtp.Packet{Header: rtp.Header{Timestamp: 1000}}, now)
	if !pub.recovering.Load() {
		t.Fatal("a frame after a backward clock step did not start a recovering run")
	}
	if got := pub.frameRunStart.Load(); got != now.UnixNano() {
		t.Fatalf("frameRunStart = %d, want the frame's own time %d", got, now.UnixNano())
	}
}
