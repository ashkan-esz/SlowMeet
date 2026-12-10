package media

import (
	"context"
	"encoding/binary"
	"sync/atomic"
	"testing"
	"time"

	internalwebrtc "SlowMeet/internal/webrtc"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

const (
	nackIntegrationLostSequence = uint16(101)
)

type nackIntegrationProbe struct {
	dropped chan uint16
	nacked  chan uint16
	resent  chan uint16
	didDrop atomic.Bool
	// How many NACKs named the dropped packet.
	nackCount  atomic.Int32
	ssrc       atomic.Uint32
	nackSSRC   atomic.Uint32
	rtxSSRC    atomic.Uint32
	releaseRTX <-chan struct{}
}

type nackIntegrationFactory struct {
	probe *nackIntegrationProbe
}

func (f *nackIntegrationFactory) NewInterceptor(string) (interceptor.Interceptor, error) {
	return &nackIntegrationInterceptor{probe: f.probe}, nil
}

type nackIntegrationInterceptor struct {
	interceptor.NoOp
	probe *nackIntegrationProbe
}

func (i *nackIntegrationInterceptor) BindLocalStream(info *interceptor.StreamInfo, writer interceptor.RTPWriter) interceptor.RTPWriter {
	i.probe.ssrc.Store(info.SSRC)
	i.probe.rtxSSRC.Store(info.SSRCRetransmission)
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attributes interceptor.Attributes) (int, error) {
		if header != nil && header.SSRC == i.probe.rtxSSRC.Load() && len(payload) >= 2 && binary.BigEndian.Uint16(payload) == nackIntegrationLostSequence {
			signalNackProbeSequence(i.probe.resent, nackIntegrationLostSequence)
			if i.probe.releaseRTX != nil {
				<-i.probe.releaseRTX
			}
		}
		if header != nil && header.SSRC == i.probe.ssrc.Load() && header.SequenceNumber == nackIntegrationLostSequence {
			if i.probe.didDrop.CompareAndSwap(false, true) {
				signalNackProbeSequence(i.probe.dropped, header.SequenceNumber)
				// Report success to the sender while intentionally losing this packet
				// after Pion's NACK responder has cached it for retransmission.
				return len(payload), nil
			}
		}
		return writer.Write(header, payload, attributes)
	})
}

func (i *nackIntegrationInterceptor) BindRTCPReader(reader interceptor.RTCPReader) interceptor.RTCPReader {
	return interceptor.RTCPReaderFunc(func(buffer []byte, attributes interceptor.Attributes) (int, interceptor.Attributes, error) {
		n, receivedAttributes, err := reader.Read(buffer, attributes)
		if err != nil || n == 0 {
			return n, receivedAttributes, err
		}

		packets, parseErr := receivedAttributes.GetRTCPPackets(buffer[:n])
		if parseErr == nil {
			for _, packet := range packets {
				nack, ok := packet.(*rtcp.TransportLayerNack)
				if !ok {
					continue
				}
				i.probe.nackSSRC.Store(nack.MediaSSRC)
				for _, pair := range nack.Nacks {
					for _, sequence := range pair.PacketList() {
						if sequence == nackIntegrationLostSequence {
							i.probe.nackCount.Add(1)
							signalNackProbeSequence(i.probe.nacked, sequence)
							return n, receivedAttributes, err
						}
					}
				}
			}
		}
		return n, receivedAttributes, err
	})
}

func signalNackProbeSequence(channel chan<- uint16, sequence uint16) {
	select {
	case channel <- sequence:
	default:
	}
}

func newNackIntegrationPeer(t *testing.T, probe *nackIntegrationProbe) *pion.PeerConnection {
	t.Helper()

	mediaEngine := &pion.MediaEngine{}
	if err := mediaEngine.RegisterDefaultCodecs(); err != nil {
		t.Fatalf("register default codecs: %v", err)
	}

	registry := &interceptor.Registry{}
	// Register the loss injector before Pion's defaults. The default NACK
	// responder therefore caches the original packet before the injector drops
	// its first outbound transmission.
	registry.Add(&nackIntegrationFactory{probe: probe})
	if err := pion.RegisterDefaultInterceptors(mediaEngine, registry); err != nil {
		t.Fatalf("register default interceptors: %v", err)
	}

	api := pion.NewAPI(
		pion.WithMediaEngine(mediaEngine),
		pion.WithInterceptorRegistry(registry),
	)
	peer, err := api.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create loss-injected Pion peer: %v", err)
	}
	return peer
}

func TestRouterRetransmitsIngressVideoPacketLostBeforeMarker(t *testing.T) {
	parallelPeerTest(t)
	t.Run("continuous source", func(t *testing.T) { testRouterRetransmitsIngressVideo(t, retransmitWhileSending) })
	t.Run("idle source", func(t *testing.T) { testRouterRetransmitsIngressVideo(t, retransmitWhileIdle) })
}

// A resend that comes while the video read loop waits for the track's next
// packet is read at once, not when the camera sends again or the loop's
// poll wakes it: pion returns a queued resend only from a read that has not
// started to wait (track_remote.go:153-166). The track stays quiet, and the
// loop is parked with a deadline far past the poll, as it is just after a
// poll woke it; only the wake on the retransmission stream can take the
// resend in time.
func TestRouterReadsAResendWithoutWaitingForThePoll(t *testing.T) {
	parallelPeerTest(t)
	testRouterRetransmitsIngressVideo(t, retransmitWhileParked)
}

// retransmitSource is what the publisher does around the resend in
// testRouterRetransmitsIngressVideo.
type retransmitSource int

const (
	// retransmitWhileSending keeps sending frames after the resend.
	retransmitWhileSending retransmitSource = iota
	// retransmitWhileIdle sends nothing more once the resend is released,
	// after the read loop has crossed several polls.
	retransmitWhileIdle
	// retransmitWhileParked is retransmitWhileIdle with the read loop parked
	// far past its poll when the resend is released, which must then reach
	// the receiver well within one poll.
	retransmitWhileParked
)

func testRouterRetransmitsIngressVideo(t *testing.T, source retransmitSource) {
	idleSource := source != retransmitWhileSending
	probe := &nackIntegrationProbe{
		dropped: make(chan uint16, 1),
		nacked:  make(chan uint16, 1),
		resent:  make(chan uint16, 1),
	}
	var releaseRTX chan struct{}
	if idleSource {
		releaseRTX = make(chan struct{})
		probe.releaseRTX = releaseRTX
		defer func() {
			if releaseRTX != nil {
				close(releaseRTX)
			}
		}()
	}
	router := NewRouter()
	sourceClient := newNackIntegrationPeer(t, probe)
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

	if _, err := sourceIngress.Connection().AddTransceiverFromKind(
		pion.RTPCodecTypeVideo,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add ingress video transceiver: %v", err)
	}
	if _, err := targetClient.AddTransceiverFromKind(
		pion.RTPCodecTypeVideo,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add receiver video transceiver: %v", err)
	}

	targetTracks := make(chan *pion.TrackRemote, 1)
	targetClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		targetTracks <- track
	})
	router.Register("source", sourceIngress, nil)
	ingressTracks := make(chan *pion.TrackRemote, 1)
	sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		select {
		case ingressTracks <- track:
		default:
		}
		router.Publish("source", SourceRoleCamera, sourceIngress, track)
	})

	sourceTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType:  pion.MimeTypeVP8,
		ClockRate: 90_000,
	}, "source-video")
	sourceSender, err := sourceClient.AddTrack(sourceTrack)
	if err != nil {
		t.Fatalf("add source camera track: %v", err)
	}
	go func() {
		for {
			if _, _, err := sourceSender.ReadRTCP(); err != nil {
				return
			}
		}
	}()
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "publisher")
	waitIntegrationPeerConnected(t, sourceIngress.Connection(), "ingress")

	write := func(sequence uint16, timestamp uint32, marker bool) {
		t.Helper()
		packet := &rtp.Packet{
			Header: rtp.Header{
				Version:        2,
				SequenceNumber: sequence,
				Timestamp:      timestamp,
				Marker:         marker,
			},
			Payload: []byte{0x10, 0x00},
		}
		if err := sourceTrack.WriteRTP(packet); err != nil {
			t.Fatalf("write source RTP sequence %d: %v", sequence, err)
		}
	}

	// The first packet opens the publication before a receiver subscribes.
	write(99, 179_000, true)
	waitIntegrationPublicationCount(t, router, 1)

	targetOffer := make(chan struct{}, 1)
	router.Register("target", targetEgress, func() error {
		select {
		case targetOffer <- struct{}{}:
		default:
		}
		return nil
	})
	router.SetVideoSubscriptionsWithLayer("target", []string{"source"}, "medium")
	waitIntegrationSignal(t, targetOffer, "receiver offer")
	negotiateIntegrationPeers(t, targetClient, targetEgress.Connection())
	waitIntegrationPeerConnected(t, targetClient, "receiver")
	waitIntegrationPeerConnected(t, targetEgress.Connection(), "egress")

	// Sequence 101 is lost on the publisher's local send path. Sequence 102
	// closes the frame, which makes successful forwarding of 101 afterward
	// depend on ingress NACK repair and the router's late-packet handling.
	write(100, 180_000, false)
	write(101, 180_000, false)
	write(102, 180_000, true)

	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	targetTrack := waitIntegrationTrack(t, ctx, targetTracks, "receiver video track")
	if err := targetTrack.SetReadDeadline(time.Now().Add(routerIntegrationTimeout)); err != nil {
		t.Fatalf("set receiver RTP deadline: %v", err)
	}

	awaitNackProbeSequence(t, ctx, probe.dropped, nackIntegrationLostSequence, "injected packet loss")
	awaitNackProbeSequence(t, ctx, probe.nacked, nackIntegrationLostSequence, "automatic NACK")
	select {
	case <-probe.resent:
	case <-ctx.Done():
		t.Fatalf("publisher did not retransmit: local ssrc %d, nack ssrc %d", probe.ssrc.Load(), probe.nackSSRC.Load())
	}
	for _, want := range []uint16{100, 102} {
		packet, _, err := targetTrack.ReadRTP()
		if err != nil || packet.SequenceNumber != want {
			t.Fatalf("received RTP packet = %v, error = %v; want sequence %d", packet, err, want)
		}
	}
	var released time.Time
	if idleSource {
		// The final original packet has reached the receiver. Let the ingress
		// reader park before releasing RTX, with no further primary packets.
		// Cross more than one idle poll interval while the track is quiet.
		time.Sleep(2*videoRTXReadPollInterval + 50*time.Millisecond)
		waitIntegrationPublicationCount(t, router, 1)
		if source == retransmitWhileParked {
			// The loop waits on the quiet track; push its deadline past
			// the receiver's, so that only a wake delivers the resend.
			ingressTrack := waitIntegrationTrack(t, ctx, ingressTracks, "ingress video track")
			if err := ingressTrack.SetReadDeadline(time.Now().Add(20 * videoRTXReadPollInterval)); err != nil {
				t.Fatalf("park ingress read: %v", err)
			}
		}
		released = time.Now()
		close(releaseRTX)
		releaseRTX = nil
		if err := targetTrack.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	// A continuing camera provides primary packets; the idle case deliberately
	// sends none after releasing the retransmission.
	stopSource := make(chan struct{})
	sourceStopped := make(chan struct{})
	sourceErrors := make(chan error, 1)
	go func() {
		defer close(sourceStopped)
		if idleSource {
			return
		}
		ticker := time.NewTicker(30 * time.Millisecond)
		defer ticker.Stop()
		sequence := uint16(103)
		timestamp := uint32(183_000)
		for {
			select {
			case <-stopSource:
				return
			case <-ticker.C:
				packet := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: sequence, Timestamp: timestamp, Marker: true}, Payload: []byte{0x10, 0x00}}
				if err := sourceTrack.WriteRTP(packet); err != nil {
					sourceErrors <- err
					return
				}
				sequence++
				timestamp += 3_000
			}
		}
	}()
	defer func() { close(stopSource); <-sourceStopped }()

	for {
		packet, _, err := targetTrack.ReadRTP()
		if err != nil {
			select {
			case sourceErr := <-sourceErrors:
				t.Fatalf("source stopped before repair: %v", sourceErr)
			default:
				t.Fatalf("receiver did not get repair: %v", err)
			}
		}
		if packet.SequenceNumber == nackIntegrationLostSequence {
			break
		}
	}
	if source == retransmitWhileParked {
		// The resend crosses two loopback hops and the pacer; the read
		// loop's poll is not part of that.
		took := time.Since(released)
		if took > videoRTXReadPollInterval/2 {
			t.Fatalf("resend reached the receiver %v after its release, want under %v", took, videoRTXReadPollInterval/2)
		}
		t.Logf("resend reached the receiver %v after its release", took)
	}
}

// The server asks a publisher again for a packet it did not get, a few times
// and no more, also when nothing follows the packet. The library's generator
// asks every 100 ms without limit and does not see the resend arrive: a
// camera turned off after a lossy spell was asked for its last missing
// packets ten times a second for good, and resent them every time
// (internalwebrtc.MaxNacksPerLostPacket).
func TestIngressAsksForALostVideoPacketAFewTimesOnly(t *testing.T) {
	parallelPeerTest(t)
	probe := &nackIntegrationProbe{
		dropped: make(chan uint16, 1),
		nacked:  make(chan uint16, 1),
		resent:  make(chan uint16, 1),
	}
	router := NewRouter()
	sourceClient := newNackIntegrationPeer(t, probe)
	sourceIngress := newIntegrationWrapperPeer(t)
	t.Cleanup(func() {
		router.Unregister("source")
		_ = sourceClient.Close()
		_ = sourceIngress.Close()
	})
	if _, err := sourceIngress.Connection().AddTransceiverFromKind(
		pion.RTPCodecTypeVideo,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add ingress video transceiver: %v", err)
	}
	router.Register("source", sourceIngress, nil)
	sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("source", SourceRoleCamera, sourceIngress, track)
	})
	sourceTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType:  pion.MimeTypeVP8,
		ClockRate: 90_000,
	}, "source-video")
	sourceSender, err := sourceClient.AddTrack(sourceTrack)
	if err != nil {
		t.Fatalf("add source camera track: %v", err)
	}
	go func() {
		for {
			if _, _, err := sourceSender.ReadRTCP(); err != nil {
				return
			}
		}
	}()
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "publisher")
	waitIntegrationPeerConnected(t, sourceIngress.Connection(), "ingress")

	write := func(sequence uint16, timestamp uint32, marker bool) {
		t.Helper()
		packet := &rtp.Packet{
			Header:  rtp.Header{Version: 2, SequenceNumber: sequence, Timestamp: timestamp, Marker: marker},
			Payload: []byte{0x10, 0x00},
		}
		if err := sourceTrack.WriteRTP(packet); err != nil {
			t.Fatalf("write source RTP sequence %d: %v", sequence, err)
		}
	}
	write(99, 179_000, true)
	waitIntegrationPublicationCount(t, router, 1)
	// 101 is lost on the publisher's way out; 102 lets the server see the
	// hole. Then the camera is off: nothing more is sent.
	write(100, 180_000, false)
	write(101, 180_000, false)
	write(102, 180_000, true)

	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	awaitNackProbeSequence(t, ctx, probe.dropped, nackIntegrationLostSequence, "injected packet loss")
	awaitNackProbeSequence(t, ctx, probe.nacked, nackIntegrationLostSequence, "first NACK")

	// Fifteen of the generator's 100 ms rounds.
	time.Sleep(1500 * time.Millisecond)
	if got := probe.nackCount.Load(); got > internalwebrtc.MaxNacksPerLostPacket {
		t.Fatalf("the lost packet was asked for %d times in 1.5 s of silence, want at most %d",
			got, internalwebrtc.MaxNacksPerLostPacket)
	}
}

// A frame that is lost whole, here a frame of one packet, as a camera at a
// small bitrate sends them: the server sees the hole only when the next
// frame arrives, asks for the packet, and the publisher resends it. The
// resend must still reach a receiver, which is waiting for exactly that frame
// before it can decode the ones after it. The server used to drop it, because
// its frame was not one it had forwarded (B26, passOnMissingFrame).
func TestRouterForwardsTheResendOfAFrameLostWhole(t *testing.T) {
	parallelPeerTest(t)
	_, targetTrack := publishWithOneFrameLostAndResent(t)
	awaitTheLostFrameAtTheReceiver(t, targetTrack)
}

// B30: the server asked for a lost packet again although its resend had
// arrived. The library's generator logs what comes on the media stream; a
// resend comes on the retransmission stream and never reached that log, so
// the packet stayed missing for it and was asked for until the limit. Every
// such request cost the publisher a resend of a packet the server had (3
// requests here, 2 of them after the resend had arrived). The server's own
// generator is told of a late packet and stops asking for it.
func TestIngressStopsAskingOnceTheResendArrived(t *testing.T) {
	parallelPeerTest(t)
	probe, targetTrack := publishWithOneFrameLostAndResent(t)
	awaitTheLostFrameAtTheReceiver(t, targetTrack)
	// The resend has passed through the server. Four more looks of the
	// generator (one every 100 ms) must not ask for it again.
	atArrival := probe.nackCount.Load()
	time.Sleep(450 * time.Millisecond)
	if got := probe.nackCount.Load(); got != atArrival {
		t.Fatalf("the publisher was asked for the lost packet %d times, %d of them after its resend had arrived", got, got-atArrival)
	}
}

// The server told its generator of a resend only when it found the packet
// late. The resend of an early packet of a keyframe whose last packets are
// still coming joins the frame in assembly and is not late, so the generator
// kept the packet missing and asked for it again every retry until the
// limit, and the publisher resent it each time. Here the keyframe's marker
// never comes while the generator looks, as on a paced keyframe on a slow
// uplink: the resend must still stop the requests.
func TestIngressStopsAskingForAResendThatJoinsTheFrameInAssembly(t *testing.T) {
	parallelPeerTest(t)
	probe := &nackIntegrationProbe{
		dropped: make(chan uint16, 1),
		nacked:  make(chan uint16, 1),
		resent:  make(chan uint16, 1),
	}
	router := NewRouter()
	sourceClient := newNackIntegrationPeer(t, probe)
	sourceIngress := newIntegrationWrapperPeer(t)
	t.Cleanup(func() {
		router.Unregister("source")
		_ = sourceClient.Close()
		_ = sourceIngress.Close()
	})
	if _, err := sourceIngress.Connection().AddTransceiverFromKind(
		pion.RTPCodecTypeVideo,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add ingress video transceiver: %v", err)
	}
	router.Register("source", sourceIngress, nil)
	sourceIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("source", SourceRoleCamera, sourceIngress, track)
	})
	sourceTrack := newIntegrationTrack(pion.RTPCodecCapability{
		MimeType:  pion.MimeTypeVP8,
		ClockRate: 90_000,
	}, "source-video")
	sourceSender, err := sourceClient.AddTrack(sourceTrack)
	if err != nil {
		t.Fatalf("add source camera track: %v", err)
	}
	go func() {
		for {
			if _, _, err := sourceSender.ReadRTCP(); err != nil {
				return
			}
		}
	}()
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "publisher")
	waitIntegrationPeerConnected(t, sourceIngress.Connection(), "ingress")

	write := func(sequence uint16, timestamp uint32, payload []byte, marker bool) {
		t.Helper()
		packet := &rtp.Packet{
			Header:  rtp.Header{Version: 2, SequenceNumber: sequence, Timestamp: timestamp, Marker: marker},
			Payload: payload,
		}
		if err := sourceTrack.WriteRTP(packet); err != nil {
			t.Fatalf("write source RTP sequence %d: %v", sequence, err)
		}
	}
	// VP8: 0x10 starts a partition, and a frame whose first byte has its
	// low bit clear is a keyframe; 0x00 goes on with it.
	keyFrameStart := []byte{0x10, 0x00}
	keyFrameMore := []byte{0x00, 0x01}
	write(99, 179_000, keyFrameStart, true)
	waitIntegrationPublicationCount(t, router, 1)
	// A keyframe: 101 is lost on the publisher's way out, 102 shows the
	// server the hole, and the marker is not sent while the test watches.
	write(100, 180_000, keyFrameStart, false)
	write(101, 180_000, keyFrameMore, false)
	write(102, 180_000, keyFrameMore, false)

	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	awaitNackProbeSequence(t, ctx, probe.dropped, nackIntegrationLostSequence, "injected packet loss")
	awaitNackProbeSequence(t, ctx, probe.nacked, nackIntegrationLostSequence, "first NACK")
	awaitNackProbeSequence(t, ctx, probe.resent, nackIntegrationLostSequence, "resend")

	// The resend crosses one loopback hop; the generator asks again no
	// sooner than nackRetry (100 ms) after its first request, and every
	// nackRetry after that until internalwebrtc.MaxNacksPerLostPacket.
	time.Sleep(450 * time.Millisecond)
	if got := probe.nackCount.Load(); got != 1 {
		t.Fatalf("the publisher was asked for the lost keyframe packet %d times, %d of them after its resend had arrived",
			got, got-1)
	}
}

// awaitTheLostFrameAtTheReceiver reads the receiver's track until the frame
// lost on the way up arrives. Two seconds is the server's own window for
// passing a late packet on.
func awaitTheLostFrameAtTheReceiver(t *testing.T, targetTrack *pion.TrackRemote) {
	t.Helper()
	if err := targetTrack.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for {
		packet, _, err := targetTrack.ReadRTP()
		if err != nil {
			t.Fatalf("the resend of the frame lost whole (sequence %d) did not reach the receiver within 2 s: %v",
				nackIntegrationLostSequence, err)
		}
		if packet.SequenceNumber == nackIntegrationLostSequence {
			return
		}
	}
}

// publishWithOneFrameLostAndResent sets up a publisher of one-packet frames
// and a receiver through the router, loses frame nackIntegrationLostSequence
// on the way up, and returns once the server has asked for it and the
// publisher has resent it. The camera goes on until the test ends.
func publishWithOneFrameLostAndResent(t *testing.T) (*nackIntegrationProbe, *pion.TrackRemote) {
	t.Helper()
	probe := &nackIntegrationProbe{
		dropped: make(chan uint16, 1),
		nacked:  make(chan uint16, 1),
		resent:  make(chan uint16, 1),
	}
	router := NewRouter()
	sourceClient := newNackIntegrationPeer(t, probe)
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
	for _, connection := range []*pion.PeerConnection{sourceIngress.Connection(), targetClient} {
		if _, err := connection.AddTransceiverFromKind(
			pion.RTPCodecTypeVideo,
			pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
		); err != nil {
			t.Fatalf("add video transceiver: %v", err)
		}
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
		MimeType:  pion.MimeTypeVP8,
		ClockRate: 90_000,
	}, "source-video")
	sourceSender, err := sourceClient.AddTrack(sourceTrack)
	if err != nil {
		t.Fatalf("add source camera track: %v", err)
	}
	go func() {
		for {
			if _, _, err := sourceSender.ReadRTCP(); err != nil {
				return
			}
		}
	}()
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "publisher")
	waitIntegrationPeerConnected(t, sourceIngress.Connection(), "ingress")

	// One packet a frame: every packet carries the marker and its own
	// timestamp, 30 ms apart.
	write := func(sequence uint16) {
		t.Helper()
		packet := &rtp.Packet{
			Header: rtp.Header{
				Version: 2, SequenceNumber: sequence,
				Timestamp: 180_000 + (uint32(sequence)-100)*2_700, Marker: true,
			},
			Payload: []byte{0x10, 0x00},
		}
		if err := sourceTrack.WriteRTP(packet); err != nil {
			t.Fatalf("write source RTP sequence %d: %v", sequence, err)
		}
	}
	write(99)
	waitIntegrationPublicationCount(t, router, 1)
	targetOffer := make(chan struct{}, 1)
	router.Register("target", targetEgress, func() error {
		select {
		case targetOffer <- struct{}{}:
		default:
		}
		return nil
	})
	router.SetVideoSubscriptionsWithLayer("target", []string{"source"}, "medium")
	waitIntegrationSignal(t, targetOffer, "receiver offer")
	negotiateIntegrationPeers(t, targetClient, targetEgress.Connection())
	waitIntegrationPeerConnected(t, targetClient, "receiver")
	waitIntegrationPeerConnected(t, targetEgress.Connection(), "egress")

	// 101 is the frame that is lost whole; the camera goes on after it.
	stopSource := make(chan struct{})
	sourceStopped := make(chan struct{})
	go func() {
		defer close(sourceStopped)
		ticker := time.NewTicker(30 * time.Millisecond)
		defer ticker.Stop()
		for sequence := uint16(100); ; sequence++ {
			select {
			case <-stopSource:
				return
			case <-ticker.C:
				packet := &rtp.Packet{
					Header: rtp.Header{
						Version: 2, SequenceNumber: sequence,
						Timestamp: 180_000 + (uint32(sequence)-100)*2_700, Marker: true,
					},
					Payload: []byte{0x10, 0x00},
				}
				if err := sourceTrack.WriteRTP(packet); err != nil {
					return
				}
			}
		}
	}()
	// Registered after the peers' cleanup, so it runs before they close.
	t.Cleanup(func() { close(stopSource); <-sourceStopped })

	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	targetTrack := waitIntegrationTrack(t, ctx, targetTracks, "receiver video track")
	awaitNackProbeSequence(t, ctx, probe.dropped, nackIntegrationLostSequence, "injected packet loss")
	awaitNackProbeSequence(t, ctx, probe.nacked, nackIntegrationLostSequence, "automatic NACK")
	select {
	case <-probe.resent:
	case <-ctx.Done():
		t.Fatal("the publisher did not resend the lost frame")
	}
	// The resend is on its way to the server now.
	return probe, targetTrack
}

func awaitNackProbeSequence(t *testing.T, ctx context.Context, sequences <-chan uint16, want uint16, what string) {
	t.Helper()
	select {
	case got := <-sequences:
		if got != want {
			t.Fatalf("%s sequence = %d, want %d", what, got, want)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for %s sequence %d", what, want)
	}
}
