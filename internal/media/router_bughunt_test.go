package media

import (
	"errors"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"

	"SlowMeet/internal/webrtc"
)

// A resumed publisher that drops and resumes again must get a full expiry
// window from its latest Register; the timer armed by the earlier Register must
// not remove the kept publication first (item 23).
func TestKeptPublicationLatestResumeSetsExpiry(t *testing.T) {
	t.Parallel()
	const timeout = 200 * time.Millisecond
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

	router.Register("p", newPeer, nil)
	// The first resume's deadline is at +timeout. Resume again well before it.
	time.Sleep(timeout / 2)
	router.Register("p", newPeer, nil)
	// Past the first deadline but before the second one.
	time.Sleep(timeout * 3 / 4)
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
