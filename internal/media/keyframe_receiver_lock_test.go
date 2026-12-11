package media

import (
	"testing"
	"time"

	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"

	internalwebrtc "SlowMeet/internal/webrtc"
)

// receiverOfferInProgress starts a CreateOffer on peer's connection that
// stops inside its SDP build, holding the connection's pc.mu, after it has
// assigned mids. release lets it finish; it is safe to call more than once
// and is also run at cleanup.
func receiverOfferInProgress(t *testing.T, peer *internalwebrtc.Peer, codec pion.RTPCodecCapability) (release func()) {
	t.Helper()
	holder := &lockHoldingTrack{
		TrackLocalStaticRTP: newIntegrationTrack(codec, "holder"),
		entered:             make(chan struct{}),
		release:             make(chan struct{}),
	}
	if _, err := peer.Connection().AddTrack(holder); err != nil {
		t.Fatalf("add lock-holding track: %v", err)
	}
	holder.armed.Store(true)
	offerDone := make(chan struct{})
	go func() {
		defer close(offerDone)
		_, _ = peer.Connection().CreateOffer(nil)
	}()
	released := false
	release = func() {
		if !released {
			released = true
			close(holder.release)
			<-offerDone
		}
	}
	t.Cleanup(release)
	select {
	case <-holder.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("CreateOffer never reached the SDP build")
	}
	return release
}

// waitDoneOrRouterWriteLocked returns once done is closed or the router's
// lock is write-held (or a writer waits for it), checking every millisecond
// for at most two seconds.
func waitDoneOrRouterWriteLocked(router *Router, done <-chan struct{}) {
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case <-done:
			return
		case <-timeout:
			return
		case <-ticker.C:
			if !router.mu.TryRLock() {
				return
			}
			router.mu.RUnlock()
		}
	}
}

// A completed negotiation's keyframe request must not wait on the receiver
// connection's lock while it holds the router's. Another participant's
// publish can start a CreateOffer for the same receiver in the gap after its
// answer; that offer holds pc.mu for its whole SDP build, and every audio
// packet and video frame in the room waits while r.mu is write-held. The
// request itself is unchanged: the offer gave the new sender its mid, so the
// sender's publisher is asked and the flag is cleared.
func TestNegotiationKeyFrameRequestDoesNotStallAudioDuringReceiverOffer(t *testing.T) {
	parallelPeerTest(t)
	router, video := newVideoKeyFrameRetryPublication(t)
	receiver := newIntegrationWrapperPeer(t)
	t.Cleanup(func() { _ = receiver.Close() })

	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}
	sender, err := receiver.AddTrack(newIntegrationTrack(codec, "camera"))
	if err != nil {
		t.Fatalf("add camera track: %v", err)
	}
	target := newPublicationTarget(nil, 1)
	target.setEgress(newEgressHeaderExtensions(receiver, sender))
	target.needsNegotiationKeyFrame.Store(true)
	audioTarget := newPublicationTarget(nil, 4)
	audio := &publication{
		key: "talker/audio", sourceID: "talker", role: SourceRoleAudio,
		codec:  pion.RTPCodecCapability{MimeType: pion.MimeTypeOpus, ClockRate: 48000, Channels: 2},
		tracks: map[string]*publicationTarget{"receiver": audioTarget},
	}
	router.mu.Lock()
	router.peers["receiver"] = receiver
	video.senders["receiver"] = sender
	video.tracks = map[string]*publicationTarget{"receiver": target}
	router.pubs[audio.key] = audio
	router.mu.Unlock()

	release := receiverOfferInProgress(t, receiver, codec)

	keyFrameDone := make(chan struct{})
	go func() {
		defer close(keyFrameDone)
		router.RequestVideoKeyFrame("receiver")
	}()
	waitDoneOrRouterWriteLocked(router, keyFrameDone)

	packet := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 1, Timestamp: 960, SSRC: 7, PayloadType: 111}, Payload: []byte{1, 2, 3}}
	forwarded := make(chan struct{})
	go func() {
		defer close(forwarded)
		router.forwardAudioSized(audio, packet, packet.MarshalSize())
	}()
	select {
	case <-forwarded:
	case <-time.After(2 * time.Second):
		release()
		<-forwarded
		<-keyFrameDone
		t.Fatal("an audio packet waited on the router lock while the keyframe request waited on the receiver's CreateOffer")
	}
	select {
	case <-keyFrameDone:
	case <-time.After(2 * time.Second):
		release()
		<-keyFrameDone
		t.Fatal("the keyframe request waited on the receiver connection's lock held by CreateOffer")
	}
	release()

	if len(audioTarget.pending) != 1 {
		t.Fatalf("the audio target has %d packets queued, want 1", len(audioTarget.pending))
	}
	key, _ := onlyVideoKeyFrameRetry(t, router)
	if key.publicationKey != video.key {
		t.Fatalf("keyframe asked publication %q, want %q", key.publicationKey, video.key)
	}
	if target.needsNegotiationKeyFrame.Load() {
		t.Fatal("the new sender's flag survived its keyframe request")
	}
}

// A target whose transceiver was not found when it was built is checked on
// the receiver connection itself, outside the router lock, with the same
// result: no keyframe while the sender has no mid, one once an offer gave it
// one.
func TestNegotiationKeyFrameWithoutRecordedTransceiverWaitsForTheMid(t *testing.T) {
	parallelPeerTest(t)
	router, video := newVideoKeyFrameRetryPublication(t)
	receiver := newIntegrationWrapperPeer(t)
	t.Cleanup(func() { _ = receiver.Close() })

	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}
	sender, err := receiver.AddTrack(newIntegrationTrack(codec, "camera"))
	if err != nil {
		t.Fatalf("add camera track: %v", err)
	}
	target := newPublicationTarget(nil, 1)
	target.needsNegotiationKeyFrame.Store(true)
	router.mu.Lock()
	router.peers["receiver"] = receiver
	video.senders["receiver"] = sender
	video.tracks = map[string]*publicationTarget{"receiver": target}
	router.mu.Unlock()

	router.RequestVideoKeyFrame("receiver")
	router.mu.RLock()
	scheduled := len(router.videoKeyFrameRetries)
	router.mu.RUnlock()
	if scheduled != 0 || !target.needsNegotiationKeyFrame.Load() {
		t.Fatalf("a sender without a mid scheduled %d keyframe series (flag kept: %v), want none and the flag kept",
			scheduled, target.needsNegotiationKeyFrame.Load())
	}

	if _, err := receiver.Connection().CreateOffer(nil); err != nil {
		t.Fatalf("create offer: %v", err)
	}
	router.RequestVideoKeyFrame("receiver")
	if key, _ := onlyVideoKeyFrameRetry(t, router); key.publicationKey != video.key {
		t.Fatalf("keyframe asked publication %q, want %q", key.publicationKey, video.key)
	}
	if target.needsNegotiationKeyFrame.Load() {
		t.Fatal("the negotiated sender's flag survived its keyframe request")
	}
}

// A publication swap runs under the router lock and must not look the
// receiver's transceiver up while a CreateOffer for that receiver holds the
// connection's lock. ReplaceTrack keeps the sender on its transceiver, so the
// replacement target takes the old target's.
func TestPublicationSwapDoesNotWaitOnReceiverOffer(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()
	receiver := newIntegrationWrapperPeer(t)
	t.Cleanup(func() { _ = receiver.Close() })

	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}
	sender, err := receiver.AddTrack(newIntegrationTrack(codec, "camera"))
	if err != nil {
		t.Fatalf("add camera track: %v", err)
	}
	oldTarget := newPublicationTarget(nil, 1)
	oldTarget.setEgress(newEgressHeaderExtensions(receiver, sender))
	if oldTarget.transceiver == nil {
		t.Fatal("the target did not record its sender's transceiver")
	}
	existing := &publication{
		key: "publisher/camera", sourceID: "publisher", role: SourceRoleCamera, codec: codec,
		tracks:  map[string]*publicationTarget{"receiver": oldTarget},
		senders: map[string]*pion.RTPSender{"receiver": sender},
	}
	replacement := &publication{
		key: "publisher/camera", sourceID: "publisher", role: SourceRoleCamera, codec: codec,
		trackID: "camera-resumed", streamID: "publisher", remote: &pion.TrackRemote{},
		tracks:  map[string]*publicationTarget{},
		senders: map[string]*pion.RTPSender{},
	}
	router.mu.Lock()
	router.peers["receiver"] = receiver
	router.mu.Unlock()

	release := receiverOfferInProgress(t, receiver, codec)

	swapped := make(chan struct{})
	go func() {
		defer close(swapped)
		router.mu.Lock()
		router.migrateTargetsLocked(existing, replacement)
		router.mu.Unlock()
	}()
	select {
	case <-swapped:
	case <-time.After(2 * time.Second):
		release()
		<-swapped
		t.Fatal("the swap waited on the receiver connection's lock held by CreateOffer")
	}
	release()

	router.mu.Lock()
	target := replacement.tracks["receiver"]
	router.mu.Unlock()
	if target == nil {
		t.Fatal("the swap did not move the receiver's sender")
	}
	t.Cleanup(target.stop)
	if target.transceiver != oldTarget.transceiver {
		t.Fatal("the replacement target did not keep the sender's transceiver")
	}
}
