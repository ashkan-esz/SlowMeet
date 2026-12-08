package media

import (
	"context"
	"testing"
	"time"

	internalwebrtc "SlowMeet/internal/webrtc"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

const routerIntegrationTimeout = 10 * time.Second

type receivedRTP struct {
	kind  pion.RTPCodecType
	track *pion.TrackRemote
}

func TestRouterForwardsRTPBetweenRealPeerConnections(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()

	sourceClient := newIntegrationPeer(t)
	sourceIngress := newIntegrationWrapperPeer(t)
	targetEgress := newIntegrationWrapperPeer(t)
	targetClient := newIntegrationPeer(t)
	secondTargetEgress := newIntegrationWrapperPeer(t)
	secondTargetClient := newIntegrationPeer(t)

	t.Cleanup(func() {
		router.Unregister("source")
		router.Unregister("target")
		router.Unregister("second-target")
		for _, peer := range []*pion.PeerConnection{
			sourceClient, targetClient, secondTargetClient,
		} {
			_ = peer.Close()
		}
		for _, peer := range []*internalwebrtc.Peer{
			sourceIngress, targetEgress, secondTargetEgress,
		} {
			_ = peer.Close()
		}
	})

	targetTracks := make(chan receivedRTP, 3)
	targetClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		targetTracks <- receivedRTP{kind: track.Kind(), track: track}
	})
	secondTargetTracks := make(chan receivedRTP, 3)
	secondTargetClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		secondTargetTracks <- receivedRTP{kind: track.Kind(), track: track}
	})
	if _, err := sourceIngress.Connection().AddTransceiverFromKind(
		pion.RTPCodecTypeAudio, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add audio receive transceiver: %v", err)
	}
	if _, err := sourceIngress.Connection().AddTransceiverFromKind(
		pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add video receive transceiver: %v", err)
	}
	if _, err := sourceIngress.Connection().AddTransceiverFromKind(
		pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add screen receive transceiver: %v", err)
	}

	targetOffer := make(chan struct{}, 4)
	secondTargetOffer := make(chan struct{}, 4)
	router.SetVideoSubscriptionsWithLayer("target", []string{"source"}, "medium")
	router.SetVideoSubscriptionsWithLayer("second-target", nil, "medium")
	router.Register("source", sourceIngress, nil)
	router.Register("target", targetEgress, func() error {
		select {
		case targetOffer <- struct{}{}:
		default:
		}
		return nil
	})
	router.Register("second-target", secondTargetEgress, func() error {
		select {
		case secondTargetOffer <- struct{}{}:
		default:
		}
		return nil
	})

	audioTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType:  pion.MimeTypeOpus,
		ClockRate: 48000,
		Channels:  2,
	}, "source-audio")
	videoTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType:  pion.MimeTypeVP8,
		ClockRate: 90000,
	}, "source-video")
	screenTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType:  pion.MimeTypeVP8,
		ClockRate: 90000,
	}, "source-screen")
	if _, err := sourceClient.AddTrack(audioTrack); err != nil {
		t.Fatalf("add audio track: %v", err)
	}
	videoSender, err := sourceClient.AddTrack(videoTrack)
	if err != nil {
		t.Fatalf("add camera track: %v", err)
	}
	screenSender, err := sourceClient.AddTrack(screenTrack)
	if err != nil {
		t.Fatalf("add screen track: %v", err)
	}

	sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		role := SourceRoleCamera
		if track.Kind() == pion.RTPCodecTypeAudio {
			role = SourceRoleAudio
		} else if track.ID() == "source-screen" {
			role = SourceRoleScreen
		}
		router.Publish("source", role, sourceIngress, track)
	})

	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "source client")
	waitIntegrationPeerConnected(t, sourceIngress.Connection(), "source ingress")

	sendIntegrationPacket(t, audioTrack, pion.RTPCodecTypeAudio, 48_000, 0)
	sendIntegrationPacket(t, videoTrack, pion.RTPCodecTypeVideo, 90_000, 0)
	sendIntegrationPacket(t, screenTrack, pion.RTPCodecTypeVideo, 90_000, 0)
	waitIntegrationSignal(t, targetOffer, "router target offer")
	waitIntegrationSignal(t, secondTargetOffer, "router second target offer")
	waitIntegrationPublicationTargets(t, router, 3, 5)
	negotiateIntegrationPeers(t, targetEgress.Connection(), targetClient)
	negotiateIntegrationPeers(t, secondTargetEgress.Connection(), secondTargetClient)

	readPLIs := func(sender *pion.RTPSender) <-chan *rtcp.PictureLossIndication {
		feedback := make(chan *rtcp.PictureLossIndication, videoKeyFrameRequestCount+1)
		go func() {
			for {
				packets, _, err := sender.ReadRTCP()
				if err != nil {
					return
				}
				for _, packet := range packets {
					pli, ok := packet.(*rtcp.PictureLossIndication)
					if !ok {
						continue
					}
					select {
					case feedback <- pli:
					default:
					}
				}
			}
		}()
		return feedback
	}
	cameraFeedback := readPLIs(videoSender)
	screenFeedback := readPLIs(screenSender)
	router.RequestVideoKeyFrame("target", nil)
	for _, feedback := range []struct {
		role string
		pli  <-chan *rtcp.PictureLossIndication
	}{
		{role: "camera", pli: cameraFeedback},
		{role: "screen", pli: screenFeedback},
	} {
		for attempt := 0; attempt < videoKeyFrameRequestCount; attempt++ {
			select {
			case pli := <-feedback.pli:
				if pli.MediaSSRC == 0 {
					t.Fatalf("%s keyframe feedback = %#v, want PLI with source SSRC", feedback.role, pli)
				}
			case <-time.After(routerIntegrationTimeout):
				t.Fatalf("%s publisher received only %d of %d keyframe requests", feedback.role, attempt, videoKeyFrameRequestCount)
			}
		}
		select {
		case pli := <-feedback.pli:
			t.Fatalf("%s publisher received an extra keyframe request after bounded retries: %#v", feedback.role, pli)
		case <-time.After(2*keyFrameRetryDelayOfRole(feedback.role) + 50*time.Millisecond):
		}
	}

	router.RequestVideoKeyFrame("second-target", nil)
	for attempt := 0; attempt < videoKeyFrameRequestCount; attempt++ {
		select {
		case <-screenFeedback:
		case <-time.After(routerIntegrationTimeout):
			t.Fatalf("screen publisher received only %d of %d requests for second receiver", attempt, videoKeyFrameRequestCount)
		}
	}
	select {
	case pli := <-cameraFeedback:
		t.Fatalf("unsubscribed second receiver triggered a camera keyframe request: %#v", pli)
	case <-time.After(2*videoKeyFrameRetryDelay + 50*time.Millisecond):
	}

	router.RequestVideoKeyFrameForPublisher("source")
	for _, feedback := range []struct {
		role string
		pli  <-chan *rtcp.PictureLossIndication
	}{
		{role: "camera", pli: cameraFeedback},
		{role: "screen", pli: screenFeedback},
	} {
		for attempt := 0; attempt < videoKeyFrameRequestCount; attempt++ {
			select {
			case pli := <-feedback.pli:
				if pli.MediaSSRC == 0 {
					t.Fatalf("%s publisher-targeted keyframe feedback = %#v, want PLI with source SSRC", feedback.role, pli)
				}
			case <-time.After(routerIntegrationTimeout):
				t.Fatalf("publisher-targeted %s received only %d of %d keyframe requests", feedback.role, attempt, videoKeyFrameRequestCount)
			}
		}
	}

	sendIntegrationRTP(t, audioTrack, pion.RTPCodecTypeAudio, 48_000)
	sendIntegrationRTP(t, videoTrack, pion.RTPCodecTypeVideo, 90_000)
	sendIntegrationRTP(t, screenTrack, pion.RTPCodecTypeVideo, 90_000)

	receivedTracks := make(map[string]bool, 3)
	secondReceivedTracks := make(map[string]bool, 2)
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	for len(receivedTracks) < 3 || len(secondReceivedTracks) < 2 {
		select {
		case received := <-targetTracks:
			if received.track == nil {
				t.Fatal("destination reported a nil remote track")
			}
			if received.kind != pion.RTPCodecTypeAudio && received.kind != pion.RTPCodecTypeVideo {
				t.Fatalf("destination received unexpected media kind %s", received.kind)
			}
			receivedTracks[received.track.ID()] = true
			if !readIntegrationRTP(ctx, received.track) {
				t.Fatalf("timed out reading forwarded %s RTP", received.kind)
			}
		case received := <-secondTargetTracks:
			if received.track == nil {
				t.Fatal("second destination reported a nil remote track")
			}
			if received.kind != pion.RTPCodecTypeAudio && received.kind != pion.RTPCodecTypeVideo {
				t.Fatalf("second destination received unexpected media kind %s", received.kind)
			}
			if received.track.ID() == "source|camera" {
				t.Fatal("second receiver got a camera it did not subscribe to")
			}
			secondReceivedTracks[received.track.ID()] = true
			if !readIntegrationRTP(ctx, received.track) {
				t.Fatalf("timed out reading second forwarded %s RTP", received.kind)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for forwarded media; received %v and %v", receivedTracks, secondReceivedTracks)
		}
	}
	for _, id := range []string{"source|audio", "source|camera", "source|screen"} {
		if !receivedTracks[id] {
			t.Errorf("selected receiver missed %s", id)
		}
	}
	for _, id := range []string{"source|audio", "source|screen"} {
		if !secondReceivedTracks[id] {
			t.Errorf("receiver missed always-on %s", id)
		}
	}

	// The target's sender was asked for once already, so this renegotiation
	// (an ICE restart, which asks every selected publisher) is what reaches the
	// screen publisher.
	router.RequestVideoKeyFrameAfterRestart("target", nil)
	select {
	case <-screenFeedback:
	case <-time.After(routerIntegrationTimeout):
		t.Fatal("screen publisher did not receive the initial keyframe request before unpublish")
	}
	router.Unpublish("source", SourceRoleScreen)
	select {
	case pli := <-screenFeedback:
		t.Fatalf("screen publisher received a retry after unpublish: %#v", pli)
	case <-time.After(2*screenKeyFrameRetryDelay + 50*time.Millisecond):
	}
}

func TestRouterUnpublishStopsForwardingWhilePublisherStaysOpen(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()
	sourceClient := newIntegrationPeer(t)
	sourceIngress := newIntegrationWrapperPeer(t)

	t.Cleanup(func() {
		router.Unregister("source")
		_ = sourceClient.Close()
		_ = sourceIngress.Close()
	})

	if _, err := sourceIngress.Connection().AddTransceiverFromKind(
		pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add screen receive transceiver: %v", err)
	}

	router.Register("source", sourceIngress, nil)
	published := make(chan *publication, 1)
	sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("source", SourceRoleScreen, sourceIngress, track)
		router.mu.RLock()
		published <- router.pubs[publicationKey("source", SourceRoleScreen, "")]
		router.mu.RUnlock()
	})

	screenTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType: pion.MimeTypeVP8, ClockRate: 90_000,
	}, "source-screen")
	if _, err := sourceClient.AddTrack(screenTrack); err != nil {
		t.Fatalf("add screen track: %v", err)
	}
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "screen publisher")
	waitIntegrationPeerConnected(t, sourceIngress.Connection(), "screen ingress")
	sendIntegrationPacket(t, screenTrack, pion.RTPCodecTypeVideo, 90_000, 1)

	var pub *publication
	select {
	case pub = <-published:
	case <-time.After(routerIntegrationTimeout):
		t.Fatal("screen publication was not created")
	}
	if pub == nil {
		t.Fatal("publication registry entry was nil")
	}

	// The publisher stays connected (as the browser does when a screen-share
	// lease is released and its sender is reused), so nothing naturally
	// unblocks the forwarding goroutine's ReadRTP.
	router.Unpublish("source", SourceRoleScreen)

	select {
	case <-pub.stopped:
	case <-time.After(routerIntegrationTimeout):
		t.Fatal("publication was not marked stopped after unpublish")
	}
	select {
	case <-pub.forwardDone:
	case <-time.After(routerIntegrationTimeout):
		t.Fatal("forwarding goroutine did not exit after unpublish while the publisher stayed open")
	}
	if state := sourceClient.ConnectionState(); state != pion.PeerConnectionStateConnected {
		t.Fatalf("publisher connection state after unpublish = %s, want connected", state)
	}
}

func TestRouterRegistersLateReceiverForActiveCamera(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()
	sourceClient := newIntegrationPeer(t)
	sourceIngress := newIntegrationWrapperPeer(t)
	targetEgress := newIntegrationWrapperPeer(t)
	targetClient := newIntegrationPeer(t)

	t.Cleanup(func() {
		router.Unregister("source")
		router.Unregister("target")
		_ = sourceClient.Close()
		_ = targetClient.Close()
		_ = sourceIngress.Close()
		_ = targetEgress.Close()
	})

	if _, err := targetClient.AddTransceiverFromKind(
		pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add late receiver video transceiver: %v", err)
	}
	targetTracks := make(chan *pion.TrackRemote, 1)
	targetClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		targetTracks <- track
	})

	router.Register("source", sourceIngress, nil)
	sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("source", SourceRoleCamera, sourceIngress, track)
	})
	sourceTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType: pion.MimeTypeVP8, ClockRate: 90_000,
	}, "active-camera")
	if _, err := sourceClient.AddTrack(sourceTrack); err != nil {
		t.Fatalf("add active source camera: %v", err)
	}
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "active camera publisher")
	waitIntegrationPeerConnected(t, sourceIngress.Connection(), "active camera ingress")
	sendIntegrationPacket(t, sourceTrack, pion.RTPCodecTypeVideo, 90_000, 1)
	waitIntegrationPublicationCount(t, router, 1)

	// Match the join flow: the receiver is registered before the browser has
	// processed the roster and sent its visible-camera subscription list.
	targetOffer := make(chan struct{}, 1)
	router.Register("target", targetEgress, func() error {
		select {
		case targetOffer <- struct{}{}:
		default:
		}
		return nil
	})
	router.SetVideoSubscriptionsWithLayer("target", []string{"source"}, "medium")
	waitIntegrationSignal(t, targetOffer, "late receiver camera offer")
	negotiateIntegrationPeers(t, targetClient, targetEgress.Connection())
	waitIntegrationPeerConnected(t, targetClient, "late camera receiver")
	waitIntegrationPeerConnected(t, targetEgress.Connection(), "late camera egress")

	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	sendIntegrationRTP(t, sourceTrack, pion.RTPCodecTypeVideo, 90_000)
	targetTrack := waitIntegrationTrack(t, ctx, targetTracks, "late receiver camera track")
	if !readIntegrationRTP(ctx, targetTrack) {
		t.Fatal("late receiver did not get RTP from the already active camera")
	}
}

func TestRouterForwardsReorderedVideoPacketAfterMarker(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()
	sourceClient := newIntegrationPeer(t)
	sourceIngress := newIntegrationWrapperPeer(t)
	targetEgress := newIntegrationWrapperPeer(t)
	targetClient := newIntegrationPeer(t)
	t.Cleanup(func() {
		router.Unregister("source")
		router.Unregister("target")
		_ = sourceClient.Close()
		_ = targetClient.Close()
		_ = sourceIngress.Close()
		_ = targetEgress.Close()
	})

	if _, err := targetClient.AddTransceiverFromKind(pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	targetTracks := make(chan *pion.TrackRemote, 1)
	targetClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) { targetTracks <- track })
	router.Register("source", sourceIngress, nil)
	sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("source", SourceRoleCamera, sourceIngress, track)
	})
	sourceTrack := newIntegrationTrack(pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90_000}, "reordered-camera")
	if _, err := sourceClient.AddTrack(sourceTrack); err != nil {
		t.Fatal(err)
	}
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "publisher")
	waitIntegrationPeerConnected(t, sourceIngress.Connection(), "ingress")
	sendIntegrationPacket(t, sourceTrack, pion.RTPCodecTypeVideo, 90_000, 1)
	waitIntegrationPublicationCount(t, router, 1)

	offer := make(chan struct{}, 1)
	router.Register("target", targetEgress, func() error {
		select {
		case offer <- struct{}{}:
		default:
		}
		return nil
	})
	router.SetVideoSubscriptionsWithLayer("target", []string{"source"}, "medium")
	waitIntegrationSignal(t, offer, "receiver offer")
	negotiateIntegrationPeers(t, targetClient, targetEgress.Connection())
	waitIntegrationPeerConnected(t, targetClient, "receiver")
	waitIntegrationPeerConnected(t, targetEgress.Connection(), "egress")

	write := func(sequence uint16, marker bool) {
		t.Helper()
		packet := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: sequence, Timestamp: 180_000, Marker: marker}, Payload: []byte{0x10, 0x00}}
		if err := sourceTrack.WriteRTP(packet); err != nil {
			t.Fatal(err)
		}
	}
	write(2, false)
	write(4, true)
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	track := waitIntegrationTrack(t, ctx, targetTracks, "receiver track")
	if err := track.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []uint16{2, 4} {
		packet, _, err := track.ReadRTP()
		if err != nil || packet.SequenceNumber != want {
			t.Fatalf("got packet %v, error %v; want sequence %d", packet, err, want)
		}
	}
	write(3, false)
	packet, _, err := track.ReadRTP()
	if err != nil || packet.SequenceNumber != 3 {
		t.Fatalf("late packet = %v, error %v; want sequence 3", packet, err)
	}
}

func TestRouterForwardsSimultaneousCamerasBothWays(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()
	clientA := newIntegrationPeer(t)
	peerA := newIntegrationWrapperPeer(t)
	clientB := newIntegrationPeer(t)
	peerB := newIntegrationWrapperPeer(t)

	t.Cleanup(func() {
		router.Unregister("participant-a")
		router.Unregister("participant-b")
		_ = clientA.Close()
		_ = clientB.Close()
		_ = peerA.Close()
		_ = peerB.Close()
	})

	for _, client := range []*pion.PeerConnection{clientA, clientB} {
		if _, err := client.AddTransceiverFromKind(
			pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
		); err != nil {
			t.Fatalf("add camera receive transceiver: %v", err)
		}
	}

	tracksA := make(chan *pion.TrackRemote, 1)
	clientA.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		tracksA <- track
	})
	tracksB := make(chan *pion.TrackRemote, 1)
	clientB.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		tracksB <- track
	})
	offersA := make(chan struct{}, 2)
	offersB := make(chan struct{}, 2)
	router.SetVideoSubscriptionsWithLayer("participant-a", []string{"participant-b"}, "medium")
	router.SetVideoSubscriptionsWithLayer("participant-b", []string{"participant-a"}, "medium")
	router.Register("participant-a", peerA, func() error {
		offersA <- struct{}{}
		return nil
	})
	router.Register("participant-b", peerB, func() error {
		offersB <- struct{}{}
		return nil
	})
	peerA.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("participant-a", SourceRoleCamera, peerA, track)
	})
	peerB.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("participant-b", SourceRoleCamera, peerB, track)
	})

	cameraA := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType: pion.MimeTypeVP8, ClockRate: 90_000,
	}, "camera-a")
	cameraB := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType: pion.MimeTypeVP8, ClockRate: 90_000,
	}, "camera-b")
	if _, err := clientA.AddTrack(cameraA); err != nil {
		t.Fatalf("add participant A camera: %v", err)
	}
	if _, err := clientB.AddTrack(cameraB); err != nil {
		t.Fatalf("add participant B camera: %v", err)
	}

	// Both publishers establish their camera tracks before either receiver
	// handles the SFU's resulting offer, exercising overlapping publications.
	negotiateIntegrationPeers(t, clientA, peerA.Connection())
	negotiateIntegrationPeers(t, clientB, peerB.Connection())
	waitIntegrationPeerConnected(t, clientA, "participant A")
	waitIntegrationPeerConnected(t, clientB, "participant B")
	sendIntegrationPacket(t, cameraA, pion.RTPCodecTypeVideo, 90_000, 1)
	sendIntegrationPacket(t, cameraB, pion.RTPCodecTypeVideo, 90_000, 1)
	waitIntegrationPublicationCount(t, router, 2)
	waitIntegrationSignal(t, offersA, "participant A camera offer")
	waitIntegrationSignal(t, offersB, "participant B camera offer")
	negotiateIntegrationPeers(t, peerA.Connection(), clientA)
	negotiateIntegrationPeers(t, peerB.Connection(), clientB)

	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	sendIntegrationRTP(t, cameraA, pion.RTPCodecTypeVideo, 90_000)
	sendIntegrationRTP(t, cameraB, pion.RTPCodecTypeVideo, 90_000)
	trackAtA := waitIntegrationTrack(t, ctx, tracksA, "participant B camera at A")
	trackAtB := waitIntegrationTrack(t, ctx, tracksB, "participant A camera at B")
	if trackAtA.ID() != "participant-b|camera" {
		t.Fatalf("participant A received track %q, want participant B camera", trackAtA.ID())
	}
	if trackAtB.ID() != "participant-a|camera" {
		t.Fatalf("participant B received track %q, want participant A camera", trackAtB.ID())
	}
	if !readIntegrationRTP(ctx, trackAtA) || !readIntegrationRTP(ctx, trackAtB) {
		t.Fatal("both cameras must continue forwarding RTP after simultaneous publication")
	}
}

func TestRouterForwardsLateSecondCameraContinuously(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()
	clientA := newIntegrationPeer(t)
	peerA := newIntegrationWrapperPeer(t)
	clientB := newIntegrationPeer(t)
	peerB := newIntegrationWrapperPeer(t)

	t.Cleanup(func() {
		router.Unregister("participant-a")
		router.Unregister("participant-b")
		_ = clientA.Close()
		_ = clientB.Close()
		_ = peerA.Close()
		_ = peerB.Close()
	})

	for _, client := range []*pion.PeerConnection{clientA, clientB} {
		if _, err := client.AddTransceiverFromKind(
			pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
		); err != nil {
			t.Fatalf("add camera receive transceiver: %v", err)
		}
	}

	tracksA := make(chan *pion.TrackRemote, 4)
	clientA.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) { tracksA <- track })
	tracksB := make(chan *pion.TrackRemote, 1)
	clientB.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) { tracksB <- track })
	offersA := make(chan struct{}, 4)
	offersB := make(chan struct{}, 4)
	// Prefer high before the publisher's medium layer arrives. The router must
	// keep the best active layer flowing until the preferred layer is available.
	router.SetVideoSubscriptionsWithLayer("participant-a", []string{"participant-b"}, "high")
	router.SetVideoSubscriptionsWithLayer("participant-b", []string{"participant-a"}, "medium")
	router.Register("participant-a", peerA, func() error { offersA <- struct{}{}; return nil })
	router.Register("participant-b", peerB, func() error { offersB <- struct{}{}; return nil })
	peerA.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("participant-a", SourceRoleCamera, peerA, track)
	})
	peerB.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("participant-b", SourceRoleCamera, peerB, track, "medium")
	})

	cameraA := newIntegrationTrack(pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90_000}, "camera-a")
	if _, err := clientA.AddTrack(cameraA); err != nil {
		t.Fatalf("add participant A camera: %v", err)
	}
	negotiateIntegrationPeers(t, clientA, peerA.Connection())
	negotiateIntegrationPeers(t, clientB, peerB.Connection())
	waitIntegrationPeerConnected(t, clientA, "participant A")
	waitIntegrationPeerConnected(t, clientB, "participant B")
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	sendIntegrationPacket(t, cameraA, pion.RTPCodecTypeVideo, 90_000, 1)
	waitIntegrationPublicationCount(t, router, 1)
	waitIntegrationSignal(t, offersB, "participant B offer for participant A camera")
	negotiateIntegrationPeers(t, peerB.Connection(), clientB)
	sendIntegrationRTPPackets(t, cameraA, pion.RTPCodecTypeVideo, 90_000, 2, 30)
	trackAtB := waitIntegrationTrack(t, ctx, tracksB, "participant A camera at B")

	// Keep A's camera flowing before B starts publishing, matching the reported order.
	if !readIntegrationRTPCount(ctx, trackAtB, 8) {
		t.Fatal("participant B did not receive sustained frames from participant A before B enabled camera")
	}

	cameraB := newIntegrationTrack(pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90_000}, "camera-b")
	if _, err := clientB.AddTrack(cameraB); err != nil {
		t.Fatalf("add participant B camera: %v", err)
	}
	negotiateIntegrationPeers(t, clientB, peerB.Connection())
	sendIntegrationPacket(t, cameraB, pion.RTPCodecTypeVideo, 90_000, 1)
	waitIntegrationPublicationCount(t, router, 2)
	waitIntegrationSignal(t, offersA, "participant A offer for participant B camera")
	negotiateIntegrationPeers(t, peerA.Connection(), clientA)
	sendIntegrationRTPPackets(t, cameraB, pion.RTPCodecTypeVideo, 90_000, 2, 30)
	trackAtA := waitIntegrationTrack(t, ctx, tracksA, "participant B camera at A")
	wantTrackID := "participant-b|camera|medium"
	if trackAtA.ID() != wantTrackID {
		t.Fatalf("participant A received track %q, want selected camera layer %q", trackAtA.ID(), wantTrackID)
	}

	// Both streams must continue after the late publication and its renegotiation.
	sendIntegrationRTPPackets(t, cameraA, pion.RTPCodecTypeVideo, 90_000, 32, 30)
	sendIntegrationRTPPackets(t, cameraB, pion.RTPCodecTypeVideo, 90_000, 32, 30)
	if !readIntegrationRTPCount(ctx, trackAtA, 8) {
		t.Fatal("participant A received only initial frames from participant B")
	}
	if !readIntegrationRTPCount(ctx, trackAtB, 8) {
		t.Fatal("participant B camera publication stopped participant A's camera at B")
	}
}

func TestRouterRemovesEndedCameraBeforeRepublish(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()
	sourceClient := newIntegrationPeer(t)
	sourceIngress := newIntegrationWrapperPeer(t)
	targetEgress := newIntegrationWrapperPeer(t)
	targetClient := newIntegrationPeer(t)

	t.Cleanup(func() {
		router.Unregister("source")
		router.Unregister("target")
		for _, peer := range []*pion.PeerConnection{sourceClient, targetClient} {
			_ = peer.Close()
		}
		for _, peer := range []*internalwebrtc.Peer{sourceIngress, targetEgress} {
			_ = peer.Close()
		}
	})

	if _, err := targetClient.AddTransceiverFromKind(
		pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add camera receive transceiver: %v", err)
	}

	targetTracks := make(chan *pion.TrackRemote, 2)
	targetClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		targetTracks <- track
	})
	targetOffer := make(chan struct{}, 4)
	router.SetVideoSubscriptionsWithLayer("target", []string{"source"}, "medium")
	router.Register("source", sourceIngress, nil)
	router.Register("target", targetEgress, func() error {
		select {
		case targetOffer <- struct{}{}:
		default:
		}
		return nil
	})
	sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("source", SourceRoleCamera, sourceIngress, track)
	})

	firstSourceTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType: pion.MimeTypeVP8, ClockRate: 90000,
	}, "browser-camera-first")
	firstSourceSender, err := sourceClient.AddTrack(firstSourceTrack)
	if err != nil {
		t.Fatalf("add first source camera: %v", err)
	}
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "camera source client")

	sendIntegrationPacket(t, firstSourceTrack, pion.RTPCodecTypeVideo, 90_000, 1)
	waitIntegrationPublicationCount(t, router, 1)
	waitIntegrationSignal(t, targetOffer, "first camera offer")
	negotiateIntegrationPeers(t, targetEgress.Connection(), targetClient)
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()

	sendIntegrationRTP(t, firstSourceTrack, pion.RTPCodecTypeVideo, 90_000)
	firstTargetTrack := waitIntegrationTrack(t, ctx, targetTracks, "first camera track")
	if !readIntegrationRTP(ctx, firstTargetTrack) {
		t.Fatal("receiver did not get the first camera packet")
	}

	if err := sourceClient.RemoveTrack(firstSourceSender); err != nil {
		t.Fatalf("remove first source camera: %v", err)
	}
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPublicationCountExact(t, router, 0)
	waitIntegrationSignal(t, targetOffer, "camera removal offer")
	negotiateIntegrationPeers(t, targetEgress.Connection(), targetClient)

	secondSourceTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType: pion.MimeTypeVP8, ClockRate: 90000,
	}, "browser-camera-second")
	if _, err := sourceClient.AddTrack(secondSourceTrack); err != nil {
		t.Fatalf("add replacement source camera: %v", err)
	}
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	sendIntegrationPacket(t, secondSourceTrack, pion.RTPCodecTypeVideo, 90_000, 3)
	waitIntegrationPublicationCount(t, router, 1)
	waitIntegrationSignal(t, targetOffer, "replacement camera offer")
	negotiateIntegrationPeers(t, targetEgress.Connection(), targetClient)

	sendIntegrationRTP(t, secondSourceTrack, pion.RTPCodecTypeVideo, 90_000)
	secondTargetTrack := waitIntegrationTrack(t, ctx, targetTracks, "replacement camera track")
	if firstTargetTrack == secondTargetTrack {
		t.Fatal("receiver reused the ended camera track")
	}
	if !readIntegrationRTP(ctx, secondTargetTrack) {
		t.Fatal("receiver did not get a packet from the replacement camera")
	}
}

func TestRouterReplacesPublicationWhenPublisherReFiresTrack(t *testing.T) {
	parallelPeerTest(t)
	router := NewRouter()
	sourceClient := newIntegrationPeer(t)
	sourceIngress := newIntegrationWrapperPeer(t)
	targetEgress := newIntegrationWrapperPeer(t)
	targetClient := newIntegrationPeer(t)

	t.Cleanup(func() {
		router.Unregister("source")
		router.Unregister("target")
		for _, peer := range []*pion.PeerConnection{sourceClient, targetClient} {
			_ = peer.Close()
		}
		for _, peer := range []*internalwebrtc.Peer{sourceIngress, targetEgress} {
			_ = peer.Close()
		}
	})

	if _, err := targetClient.AddTransceiverFromKind(
		pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add camera receive transceiver: %v", err)
	}
	targetTracks := make(chan *pion.TrackRemote, 2)
	targetClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		targetTracks <- track
	})
	targetOffer := make(chan struct{}, 4)
	router.SetVideoSubscriptionsWithLayer("target", []string{"source"}, "medium")
	router.Register("source", sourceIngress, nil)
	router.Register("target", targetEgress, func() error {
		select {
		case targetOffer <- struct{}{}:
		default:
		}
		return nil
	})
	sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("source", SourceRoleCamera, sourceIngress, track)
	})

	firstSourceTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType: pion.MimeTypeVP8, ClockRate: 90000,
	}, "browser-camera-first")
	if _, err := sourceClient.AddTrack(firstSourceTrack); err != nil {
		t.Fatalf("add first source camera: %v", err)
	}
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "camera source client")
	sendIntegrationPacket(t, firstSourceTrack, pion.RTPCodecTypeVideo, 90_000, 1)
	waitIntegrationPublicationCount(t, router, 1)
	waitIntegrationSignal(t, targetOffer, "first camera offer")
	negotiateIntegrationPeers(t, targetEgress.Connection(), targetClient)
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	sendIntegrationRTP(t, firstSourceTrack, pion.RTPCodecTypeVideo, 90_000)
	firstTargetTrack := waitIntegrationTrack(t, ctx, targetTracks, "first camera track")
	if !readIntegrationRTP(ctx, firstTargetTrack) {
		t.Fatal("receiver did not get the first camera packet")
	}

	router.mu.RLock()
	firstPublication := router.pubs[publicationKey("source", SourceRoleCamera, "")]
	router.mu.RUnlock()
	if firstPublication == nil {
		t.Fatal("first camera publication missing")
	}

	// A replacement camera track arrives while the first publication is still
	// registered (a device swap produces a fresh SSRC without removing the
	// old track): the router must replace the stale publication instead of
	// silently dropping the fresh track.
	secondSourceTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType: pion.MimeTypeVP8, ClockRate: 90000,
	}, "browser-camera-second")
	if _, err := sourceClient.AddTrack(secondSourceTrack); err != nil {
		t.Fatalf("add replacement source camera: %v", err)
	}
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	sendIntegrationPacket(t, secondSourceTrack, pion.RTPCodecTypeVideo, 90_000, 3)
	waitForPublicationReplacement(t, router, firstPublication)
	select {
	case <-firstPublication.stopped:
	case <-time.After(routerIntegrationTimeout):
		t.Fatal("replaced publication was not stopped")
	}
	select {
	case <-firstPublication.forwardDone:
	case <-time.After(routerIntegrationTimeout):
		t.Fatal("replaced publication forwarding goroutine did not exit")
	}

	// The swap reuses the receiver's negotiated sender with ReplaceTrack, so
	// no renegotiation may fire and no orphaned transceiver may accumulate.
	select {
	case <-targetOffer:
		t.Fatal("publication swap triggered an unnecessary renegotiation offer")
	case <-time.After(300 * time.Millisecond):
	}
	if got := len(targetEgress.Connection().GetTransceivers()); got != 1 {
		t.Fatalf("receiver transceivers after swap = %d, want the original 1 (m-line leak)", got)
	}
	sendIntegrationRTP(t, secondSourceTrack, pion.RTPCodecTypeVideo, 90_000)
	if !readIntegrationRTP(ctx, firstTargetTrack) {
		t.Fatal("receiver did not get packets from the replacement camera on the reused m-line")
	}

	// A second consecutive swap must behave identically: the leak previously
	// compounded per swap over a long session.
	// Read the publication to be replaced before the third track can reach
	// the router: read after its packet, it could already be the new one.
	secondPublication := router.currentPublication(publicationKey("source", SourceRoleCamera, ""))
	if secondPublication == nil || secondPublication == firstPublication {
		t.Fatal("replacement camera publication is not current before the second swap")
	}
	thirdSourceTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType: pion.MimeTypeVP8, ClockRate: 90000,
	}, "browser-camera-third")
	if _, err := sourceClient.AddTrack(thirdSourceTrack); err != nil {
		t.Fatalf("add third source camera: %v", err)
	}
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	sendIntegrationPacket(t, thirdSourceTrack, pion.RTPCodecTypeVideo, 90_000, 5)
	waitForPublicationReplacement(t, router, secondPublication)
	select {
	case <-secondPublication.stopped:
	case <-time.After(routerIntegrationTimeout):
		t.Fatal("second replaced publication was not stopped")
	}
	select {
	case <-targetOffer:
		t.Fatal("second swap triggered an unnecessary renegotiation offer")
	case <-time.After(300 * time.Millisecond):
	}
	if got := len(targetEgress.Connection().GetTransceivers()); got != 1 {
		t.Fatalf("receiver transceivers after second swap = %d, want the original 1", got)
	}
	sendIntegrationRTP(t, thirdSourceTrack, pion.RTPCodecTypeVideo, 90_000)
	// A fresh deadline: the shared ctx is close to spent after two swap
	// cycles, and the read must not inherit that budget.
	readCtx, readCancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer readCancel()
	if !readIntegrationRTP(readCtx, firstTargetTrack) {
		t.Fatal("receiver did not get packets from the third camera on the reused m-line")
	}
}

func waitForPublicationReplacement(t *testing.T, router *Router, old *publication) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	for {
		router.mu.RLock()
		current := router.pubs[old.key]
		router.mu.RUnlock()
		if current != nil && current != old {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("stale publication was not replaced by the re-fired track")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (r *Router) currentPublication(key string) *publication {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.pubs[key]
}

func newIntegrationPeer(t *testing.T) *pion.PeerConnection {
	t.Helper()
	peer, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create Pion peer: %v", err)
	}
	return peer
}

func newIntegrationWrapperPeer(t *testing.T) *internalwebrtc.Peer {
	t.Helper()
	peer, err := internalwebrtc.NewPeer(nil)
	if err != nil {
		t.Fatalf("create wrapped Pion peer: %v", err)
	}
	return peer
}

func newIntegrationTrack(codec pion.RTPCodecCapability, id string) *pion.TrackLocalStaticRTP {
	track, err := pion.NewTrackLocalStaticRTP(codec, id, "router-integration")
	if err != nil {
		panic(err)
	}
	return track
}

func negotiateIntegrationPeers(t *testing.T, offerer, answerer *pion.PeerConnection) {
	t.Helper()

	offer, err := offerer.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := offerer.SetLocalDescription(offer); err != nil {
		t.Fatalf("set local offer: %v", err)
	}
	waitIntegrationGatheringComplete(t, offerer, "offerer")

	localOffer := offerer.LocalDescription()
	if localOffer == nil {
		t.Fatal("offerer has no local description after gathering")
	}
	if err := answerer.SetRemoteDescription(*localOffer); err != nil {
		t.Fatalf("set remote offer: %v", err)
	}

	answer, err := answerer.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("create answer: %v", err)
	}
	if err := answerer.SetLocalDescription(answer); err != nil {
		t.Fatalf("set local answer: %v", err)
	}
	waitIntegrationGatheringComplete(t, answerer, "answerer")

	localAnswer := answerer.LocalDescription()
	if localAnswer == nil {
		t.Fatal("answerer has no local description after gathering")
	}
	if err := offerer.SetRemoteDescription(*localAnswer); err != nil {
		t.Fatalf("set remote answer: %v", err)
	}
}

func waitIntegrationGatheringComplete(t *testing.T, peer *pion.PeerConnection, name string) {
	t.Helper()
	select {
	case <-pion.GatheringCompletePromise(peer):
	case <-time.After(routerIntegrationTimeout):
		t.Fatalf("timed out waiting for %s ICE gathering to complete", name)
	}
}

func sendIntegrationRTP(t *testing.T, track *pion.TrackLocalStaticRTP, kind pion.RTPCodecType, clockRate uint32) {
	sendIntegrationRTPPackets(t, track, kind, clockRate, 1, 299)
}

func sendIntegrationRTPPackets(t *testing.T, track *pion.TrackLocalStaticRTP, kind pion.RTPCodecType, clockRate uint32, first, count uint16) {
	t.Helper()

	for sequence := first; sequence < first+count; sequence++ {
		sendIntegrationPacket(t, track, kind, clockRate, sequence)
		time.Sleep(10 * time.Millisecond)
	}
}

func sendIntegrationPacket(t *testing.T, track *pion.TrackLocalStaticRTP, kind pion.RTPCodecType, clockRate uint32, sequence uint16) {
	t.Helper()
	packet := &rtp.Packet{
		Header: rtp.Header{
			Version:        2,
			Marker:         kind == pion.RTPCodecTypeVideo,
			PayloadType:    integrationPayloadType(kind),
			SequenceNumber: sequence,
			Timestamp:      uint32(sequence) * clockRate / 10,
			SSRC:           42 + uint32(kind),
		},
		Payload: []byte{0x01, 0x02, 0x03, 0x04},
	}
	if err := track.WriteRTP(packet); err != nil {
		t.Fatalf("write %s RTP: %v", kind, err)
	}
}

func integrationPayloadType(kind pion.RTPCodecType) uint8 {
	if kind == pion.RTPCodecTypeVideo {
		return 96
	}
	return 111
}

func waitIntegrationPeerConnected(t *testing.T, peer *pion.PeerConnection, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	for {
		state := peer.ConnectionState()
		if state == pion.PeerConnectionStateConnected {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%s connection state = %s", name, state)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func readIntegrationRTP(ctx context.Context, track *pion.TrackRemote) bool {
	packet := make(chan bool, 1)
	go func() {
		_, _, err := track.ReadRTP()
		packet <- err == nil
	}()
	select {
	case received := <-packet:
		return received
	case <-ctx.Done():
		return false
	}
}

func readIntegrationRTPCount(ctx context.Context, track *pion.TrackRemote, count int) bool {
	read := make(chan bool, 1)
	go func() {
		for range count {
			if _, _, err := track.ReadRTP(); err != nil {
				read <- false
				return
			}
		}
		read <- true
	}()
	select {
	case received := <-read:
		return received
	case <-ctx.Done():
		return false
	}
}

func waitIntegrationSignal(t *testing.T, signal <-chan struct{}, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for %s", name)
	}
}

func waitIntegrationPublicationCount(t *testing.T, router *Router, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	for {
		router.mu.RLock()
		got := len(router.pubs)
		router.mu.RUnlock()
		if got >= want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("router publications = %d, want at least %d", got, want)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// waitIntegrationPublicationTargets waits until every registered publication
// has its egress subscriptions applied. Subscription application runs after
// the router lock is released, so the publication count alone no longer
// implies the receivers' m-lines exist — which negotiation depends on.
func waitIntegrationPublicationTargets(t *testing.T, router *Router, wantPubs, wantTotalTargets int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	for {
		router.mu.RLock()
		got := len(router.pubs)
		totalTargets := 0
		for _, pub := range router.pubs {
			totalTargets += len(pub.tracks)
		}
		router.mu.RUnlock()
		if got >= wantPubs && totalTargets >= wantTotalTargets {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("router publications = %d with %d egress targets, want %d publications with %d targets total",
				got, totalTargets, wantPubs, wantTotalTargets)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func waitIntegrationPublicationCountExact(t *testing.T, router *Router, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	for {
		router.mu.RLock()
		got := len(router.pubs)
		router.mu.RUnlock()
		if got == want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("router publications = %d, want exactly %d", got, want)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func waitIntegrationTrack(t *testing.T, ctx context.Context, tracks <-chan *pion.TrackRemote, name string) *pion.TrackRemote {
	t.Helper()
	select {
	case track := <-tracks:
		if track == nil {
			t.Fatalf("%s is nil", name)
		}
		return track
	case <-ctx.Done():
		t.Fatalf("timed out waiting for %s", name)
		return nil
	}
}
