package media

import (
	"context"
	"testing"

	pion "github.com/pion/webrtc/v4"

	internalwebrtc "SlowMeet/internal/webrtc"
)

// Pion fires OnTrack on its own goroutine after the first RTP packet, so the
// hub's OnTrack -> Publish can arrive from a peer that is no longer the
// participant's registered peer: a superseded peer after a resume (it stays
// open for supersededCloseDelay), or a peer whose participant left (the hub
// unregisters before it closes the peer). Neither may publish. A superseded
// peer's late track would replace the resumed peer's live publication, whose
// OnTrack never fires again; a departed peer's track would leave a ghost
// publication that receivers are renegotiated onto.
func TestRouterPublishIgnoresPeerThatIsNoLongerRegistered(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()
	firstClient := newIntegrationPeer(t)
	firstIngress := newIntegrationWrapperPeer(t)
	secondClient := newIntegrationPeer(t)
	secondIngress := newIntegrationWrapperPeer(t)
	t.Cleanup(func() {
		router.Unregister("source")
		_ = firstClient.Close()
		_ = secondClient.Close()
		_ = firstIngress.Close()
		_ = secondIngress.Close()
	})

	key := publicationKey("source", SourceRoleAudio, "")
	connect := func(client *pion.PeerConnection, ingress *internalwebrtc.Peer, name string, sequence uint16) *pion.TrackRemote {
		t.Helper()
		if _, err := ingress.Connection().AddTransceiverFromKind(pion.RTPCodecTypeAudio,
			pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly}); err != nil {
			t.Fatal(err)
		}
		tracks := make(chan *pion.TrackRemote, 1)
		ingress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) { tracks <- track })
		local := newIntegrationTrack(pion.RTPCodecCapability{
			MimeType: pion.MimeTypeOpus, ClockRate: 48_000, Channels: 2,
		}, name)
		if _, err := client.AddTrack(local); err != nil {
			t.Fatal(err)
		}
		negotiateIntegrationPeers(t, client, ingress.Connection())
		waitIntegrationPeerConnected(t, client, name+" publisher")
		waitIntegrationPeerConnected(t, ingress.Connection(), name+" ingress")
		sendIntegrationPacket(t, local, pion.RTPCodecTypeAudio, 48_000, sequence)
		ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
		defer cancel()
		return waitIntegrationTrack(t, ctx, tracks, name+" ingress track")
	}

	// First generation publishes normally.
	router.Register("source", firstIngress, nil)
	firstTrack := connect(firstClient, firstIngress, "first-audio", 1)
	router.Publish("source", SourceRoleAudio, firstIngress, firstTrack)
	waitIntegrationPublicationCount(t, router, 1)

	// The participant resumes onto a new peer, which publishes its audio.
	router.Register("source", secondIngress, nil)
	secondTrack := connect(secondClient, secondIngress, "second-audio", 2)
	router.Publish("source", SourceRoleAudio, secondIngress, secondTrack)
	router.mu.RLock()
	live := router.pubs[key]
	router.mu.RUnlock()
	if live == nil || live.remote != secondTrack || live.source != secondIngress {
		t.Fatal("the resumed peer's audio was not published")
	}

	// A late OnTrack from the superseded peer.
	router.Publish("source", SourceRoleAudio, firstIngress, firstTrack)
	router.mu.RLock()
	got := router.pubs[key]
	pubCount := len(router.pubs)
	router.mu.RUnlock()
	if got != live || pubCount != 1 {
		t.Fatalf("superseded peer's late track replaced the resumed peer's live publication (%d publications)", pubCount)
	}
	select {
	case <-live.stopped:
		t.Fatal("superseded peer's late track stopped the live publication")
	default:
	}

	// The participant leaves; a late OnTrack from either of its peers must
	// not bring a ghost publication back.
	router.Unregister("source")
	for _, late := range []struct {
		name  string
		peer  *internalwebrtc.Peer
		track *pion.TrackRemote
	}{
		{name: "superseded peer", peer: firstIngress, track: firstTrack},
		{name: "last registered peer", peer: secondIngress, track: secondTrack},
	} {
		router.Publish("source", SourceRoleAudio, late.peer, late.track)
		router.mu.RLock()
		pubCount = len(router.pubs)
		router.mu.RUnlock()
		if pubCount != 0 {
			t.Fatalf("late OnTrack from the %s after leave created %d publications, want none", late.name, pubCount)
		}
	}
}
