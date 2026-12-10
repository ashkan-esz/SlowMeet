package media

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	pion "github.com/pion/webrtc/v4"

	internalwebrtc "SlowMeet/internal/webrtc"
)

// lockHoldingTrack stalls the receiver connection's CreateOffer while it
// holds pc.mu. CreateOffer locks pc.mu for its whole SDP build
// (pion/webrtc v4.2.23 peerconnection.go:727-728) and reads every sending
// track's StreamID while building it (sdp.go:491), after it has assigned
// mids (peerconnection.go:760-776).
type lockHoldingTrack struct {
	*pion.TrackLocalStaticRTP
	armed   atomic.Bool
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (t *lockHoldingTrack) StreamID() string {
	if t.armed.Load() {
		t.once.Do(func() {
			close(t.entered)
			<-t.release
		})
	}
	return t.TrackLocalStaticRTP.StreamID()
}

func egressMidTestPacket() *rtp.Packet {
	packet := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: 1, Timestamp: 3000, SSRC: 1, PayloadType: 96}, Payload: []byte{1, 2, 3}}
	_ = packet.Header.SetExtension(9, []byte("9"))
	return packet
}

func egressMidOf(t *testing.T, e *egressHeaderExtensions, packet *rtp.Packet) string {
	t.Helper()
	if !e.resolved || e.midID == 0 {
		return ""
	}
	return string(packet.Header.GetExtension(e.midID))
}

// A writer must not take the receiver connection's lock per packet while it
// waits for its sender's mid. The receiver's CreateOffer holds that lock
// while it builds the SDP; a join burst puts up to ~200 new targets on one
// receiver, every one of whose writers used to scan GetTransceivers under
// that lock on every packet until the offer finished.
func TestEgressMidResolvesWhileReceiverConnectionIsLocked(t *testing.T) {
	parallelPeerTest(t)
	peer := newIntegrationWrapperPeer(t)
	t.Cleanup(func() { _ = peer.Close() })

	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}
	sender, err := peer.AddTrack(newIntegrationTrack(codec, "camera"))
	if err != nil {
		t.Fatalf("add camera track: %v", err)
	}
	egress := newEgressHeaderExtensions(peer, sender)
	if out := egress.packet(egressMidTestPacket()); egressMidOf(t, egress, out) != "" {
		t.Fatal("the target resolved a mid before any offer assigned one")
	}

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
	releaseOffer := func() {
		if !released {
			released = true
			close(holder.release)
			<-offerDone
		}
	}
	t.Cleanup(releaseOffer)
	select {
	case <-holder.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("CreateOffer never reached the SDP build")
	}

	// CreateOffer now holds pc.mu and has already assigned the mids.
	written := make(chan string, 1)
	go func() {
		out := egress.packet(egressMidTestPacket())
		written <- egressMidOf(t, egress, out)
	}()
	var got string
	select {
	case got = <-written:
	case <-time.After(2 * time.Second):
		releaseOffer()
		<-written
		t.Fatal("the target's packet waited on the receiver connection's lock held by CreateOffer")
	}
	releaseOffer()

	want := ""
	for _, transceiver := range peer.Connection().GetTransceivers() {
		if transceiver.Sender() == sender {
			want = transceiver.Mid()
		}
	}
	if want == "" || got != want {
		t.Fatalf("the target stamped mid %q, want its transceiver's %q", got, want)
	}
}

// A migrated target (ReplaceTrack on an already negotiated sender, as
// migrateTargetsLocked does) gets the existing transceiver's mid at once.
func TestEgressMidFollowsReplaceTrackOnNegotiatedSender(t *testing.T) {
	parallelPeerTest(t)
	peer := newIntegrationWrapperPeer(t)
	t.Cleanup(func() { _ = peer.Close() })

	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}
	sender, err := peer.AddTrack(newIntegrationTrack(codec, "camera"))
	if err != nil {
		t.Fatalf("add camera track: %v", err)
	}
	if _, err := peer.Connection().CreateOffer(nil); err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := sender.ReplaceTrack(newIntegrationTrack(codec, "camera-swapped")); err != nil {
		t.Fatalf("replace track: %v", err)
	}
	egress := newEgressHeaderExtensions(peer, sender)
	out := egress.packet(egressMidTestPacket())

	want := ""
	for _, transceiver := range peer.Connection().GetTransceivers() {
		if transceiver.Sender() == sender {
			want = transceiver.Mid()
		}
	}
	var midID uint8
	for _, extension := range sender.GetParameters().HeaderExtensions {
		if extension.URI == sdp.SDESMidURI {
			midID = uint8(extension.ID)
		}
	}
	if midID == 0 {
		t.Skip("the receiver connection does not register the mid extension")
	}
	if got := egressMidOf(t, egress, out); want == "" || got != want {
		t.Fatalf("the migrated target stamped mid %q, want %q", got, want)
	}
}

// A removed sender's transceiver can be reused by the next AddTrack
// (rtptransceiver.go isSendAllowed). The removed target must not pick up
// the mid that transceiver is later given for another sender.
func TestEgressMidIgnoresTransceiverReusedByAnotherSender(t *testing.T) {
	parallelPeerTest(t)
	peer := newIntegrationWrapperPeer(t)
	t.Cleanup(func() { _ = peer.Close() })

	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}
	removed, err := peer.AddTrack(newIntegrationTrack(codec, "first"))
	if err != nil {
		t.Fatalf("add first track: %v", err)
	}
	egress := newEgressHeaderExtensions(peer, removed)
	if err := peer.RemoveTrack(removed); err != nil {
		t.Fatalf("remove first track: %v", err)
	}
	if _, err := peer.AddTrack(newIntegrationTrack(codec, "second")); err != nil {
		t.Fatalf("add second track: %v", err)
	}
	if count := len(peer.Connection().GetTransceivers()); count != 1 {
		t.Fatalf("the second track did not reuse the transceiver (%d transceivers)", count)
	}
	if _, err := peer.Connection().CreateOffer(nil); err != nil {
		t.Fatalf("create offer: %v", err)
	}
	out := egress.packet(egressMidTestPacket())
	if got := egressMidOf(t, egress, out); got != "" {
		t.Fatalf("the removed target stamped the reused transceiver's mid %q", got)
	}
}

// BenchmarkEgressPacketBeforeMid is one packet to a new target of a
// receiver with 200 transceivers, before the receiver's offer assigns the
// target a mid: the join-burst window this path is hot in.
func BenchmarkEgressPacketBeforeMid(b *testing.B) {
	peer, err := internalwebrtc.NewPeer(nil)
	if err != nil {
		b.Fatalf("create peer: %v", err)
	}
	defer func() { _ = peer.Close() }()
	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeOpus, ClockRate: 48000, Channels: 2}
	var sender *pion.RTPSender
	for index := 0; index < 200; index++ {
		track, err := pion.NewTrackLocalStaticRTP(codec, "track-"+strconv.Itoa(index), "bench")
		if err != nil {
			b.Fatalf("new track: %v", err)
		}
		if sender, err = peer.AddTrack(track); err != nil {
			b.Fatalf("add track: %v", err)
		}
	}
	egress := newEgressHeaderExtensions(peer, sender)
	packet := egressMidTestPacket()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = egress.packet(packet)
	}
	if egress.resolved {
		b.Fatal("the target resolved without an offer")
	}
}
