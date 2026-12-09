package media

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"

	internalwebrtc "SlowMeet/internal/webrtc"
)

// After a publication swap a receiver keeps its sender, SSRC and NACK
// responder, so the new source's video continues the receiver's sequence
// numbers and timestamps past a one-number gap after the predecessor's newest
// (videoRebaseSequenceStep), and the target reports the offset its NACKs are
// mapped back by.
func TestVideoRebaseContinuesSwappedStream(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		predecessor func() *publicationTarget
		packet      rtp.Header
		wantSeq     uint16
		wantMinTS   uint32
		wantMaxTS   uint32
	}{
		{
			name: "continues across the sequence wrap",
			predecessor: func() *publicationTarget {
				target := &publicationTarget{}
				target.lastVideo.Store(uint64(65535)<<32 | uint64(4_000_000_000))
				target.hasLastVideo.Store(true)
				return target
			},
			packet:  rtp.Header{SequenceNumber: 40000, Timestamp: 77},
			wantSeq: 1, wantMinTS: 4_000_000_000 + videoRebaseFrameTicks, wantMaxTS: 4_000_000_000 + videoRebaseFrameTicks,
		},
		{
			name: "timestamp follows a 2 s gap at 90 kHz",
			predecessor: func() *publicationTarget {
				target := &publicationTarget{}
				target.lastVideo.Store(uint64(10)<<32 | uint64(1000))
				target.hasLastVideo.Store(true)
				target.lastVideoAt.Store(time.Now().Add(-2 * time.Second).UnixNano())
				return target
			},
			packet:  rtp.Header{SequenceNumber: 50000, Timestamp: 42},
			wantSeq: 12, wantMinTS: 1000 + 180000, wantMaxTS: 1000 + 180000 + 9000,
		},
		{
			name: "continues past a predecessor that sent nothing",
			predecessor: func() *publicationTarget {
				first := &publicationTarget{}
				first.lastVideo.Store(uint64(300)<<32 | uint64(9000))
				first.hasLastVideo.Store(true)
				return &publicationTarget{videoRebase: newVideoRebase(first, 0)}
			},
			packet:  rtp.Header{SequenceNumber: 7, Timestamp: 5},
			wantSeq: 302, wantMinTS: 9000 + videoRebaseFrameTicks, wantMaxTS: 9000 + videoRebaseFrameTicks,
		},
		{
			name:        "no predecessor stream leaves the source numbering",
			predecessor: func() *publicationTarget { return &publicationTarget{} },
			packet:      rtp.Header{SequenceNumber: 9, Timestamp: 10},
			wantSeq:     9, wantMinTS: 10, wantMaxTS: 10,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			target := &publicationTarget{}
			target.continueVideoFrom(tt.predecessor(), 90000)
			if _, sent := target.sourceSequences(time.Now()); sent {
				t.Fatal("a swapped target that wrote nothing reported an offset")
			}
			shared := &rtp.Packet{Header: tt.packet}
			out := target.videoRebase.apply(shared)
			if out.SequenceNumber != tt.wantSeq || out.Timestamp < tt.wantMinTS || out.Timestamp > tt.wantMaxTS {
				t.Fatalf("first packet = seq %d ts %d, want seq %d ts in [%d, %d]",
					out.SequenceNumber, out.Timestamp, tt.wantSeq, tt.wantMinTS, tt.wantMaxTS)
			}
			if shared.SequenceNumber != tt.packet.SequenceNumber || shared.Timestamp != tt.packet.Timestamp {
				t.Fatal("the packet shared with other receivers was modified")
			}
			sequences, sent := target.sourceSequences(time.Now())
			if !sent || tt.packet.SequenceNumber+sequences.offset != tt.wantSeq {
				t.Fatalf("sourceSequences offset = %d, %v, want %d, true", sequences.offset, sent, tt.wantSeq-tt.packet.SequenceNumber)
			}
			// apply reuses its copy, so keep the first packet's values.
			firstTimestamp := out.Timestamp
			next := target.videoRebase.apply(&rtp.Packet{Header: rtp.Header{
				SequenceNumber: tt.packet.SequenceNumber + 1, Timestamp: tt.packet.Timestamp + 3000,
			}})
			if next.SequenceNumber != tt.wantSeq+1 || next.Timestamp != firstTimestamp+3000 {
				t.Fatalf("second packet = seq %d ts %d, want the stream to continue", next.SequenceNumber, next.Timestamp)
			}
		})
	}
}

// A browser finds H.264 and AV1 references by sequence number alone (the
// SFU strips the dependency descriptor) and chains a delta frame to the
// previous frame when its first number follows that frame's last one. The
// new encoder's first packet after a swap must therefore not follow the old
// encoder's newest, or a delta frame forwarded before the keyframe (a layer
// start, a lost keyframe) would decode against the old encoder's picture.
// The receiver's NACK for the skipped number is not relayed to the
// publisher.
func TestVideoSwapLeavesSequenceGapForSeqOnlyReferenceFinder(t *testing.T) {
	t.Parallel()
	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeH264, ClockRate: 90000}
	predecessor := newTestPublicationTarget(newIntegrationTrack(codec, "before"))
	for sequence := uint16(65533); sequence != 1; sequence++ {
		if err := predecessor.writeVideo(&rtp.Packet{Header: rtp.Header{
			SequenceNumber: sequence, Timestamp: 9000, Marker: sequence == 0,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	oldNewest := uint16(predecessor.lastVideo.Load() >> 32)

	target := newTestPublicationTarget(newIntegrationTrack(codec, "after"))
	target.continueVideoFrom(predecessor, 90000)
	const newSource = uint16(31000) // a delta frame's first packet
	if err := target.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: newSource, Timestamp: 5}}); err != nil {
		t.Fatal(err)
	}
	first := uint16(target.lastVideo.Load() >> 32)
	if first == oldNewest+1 {
		t.Fatalf("the new source's first packet is %d, right after the old source's newest %d: a seq-only reference finder chains it to the old frame",
			first, oldNewest)
	}
	if ahead := first - oldNewest; ahead != videoRebaseSequenceStep {
		t.Fatalf("the new source's first packet is %d ahead of the old newest, want %d (in order for the NACK responder)",
			ahead, videoRebaseSequenceStep)
	}

	// The receiver NACKs the skipped number. Even with a mailbox loss on
	// the target, it maps to no packet the publisher should resend.
	recordTestMailboxLoss(target, newSource+5)
	sequences, sent := target.sourceSequences(time.Now())
	if !sent {
		t.Fatal("a target that wrote a packet reported no offset")
	}
	var scratch rtcpRelayScratch
	scratch.resendTarget = target
	scratch.resendNow = time.Now()
	scratch.sequences = sequences
	batch := []rtcp.Packet{&rtcp.TransportLayerNack{SenderSSRC: 1, MediaSSRC: 2,
		Nacks: rtcp.NackPairsFromSequenceNumbers([]uint16{oldNewest + 1})}}
	if routed := scratch.route(batch, 77, scratch.isResendable, nil); len(routed) != 0 {
		t.Fatalf("the NACK for the skipped number was relayed to the publisher: %v", routed)
	}
}

// Two swaps in a row: the middle target's writer may still be flushing its
// first packet, recording it and clearing its link, while the last target
// walks through it. The walk must neither race nor lose the stream: it
// continues from the middle target once that wrote, from the first before.
func TestVideoRebaseWalksPastTargetWritingConcurrently(t *testing.T) {
	t.Parallel()
	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}
	for range 200 {
		first := &publicationTarget{}
		first.lastVideo.Store(uint64(100)<<32 | uint64(9000))
		first.hasLastVideo.Store(true)
		middle := newTestPublicationTarget(newIntegrationTrack(codec, "middle"))
		middle.continueVideoFrom(first, 90000)
		last := &publicationTarget{}
		last.continueVideoFrom(middle, 90000)

		written := make(chan error, 1)
		go func() {
			written <- middle.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: 5000, Timestamp: 1}})
		}()
		out := last.videoRebase.apply(&rtp.Packet{Header: rtp.Header{SequenceNumber: 20000, Timestamp: 2}})
		if err := <-written; err != nil {
			t.Fatal(err)
		}
		// first's newest is 100; middle writes 102.
		if got := out.SequenceNumber; got != 100+videoRebaseSequenceStep && got != 102+videoRebaseSequenceStep {
			t.Fatalf("last target's first packet = %d, want it to continue from the first (%d) or middle (%d) target",
				got, 100+videoRebaseSequenceStep, 102+videoRebaseSequenceStep)
		}
	}
}

// A swap continues after the newest packet the receiver was sent, not the
// last one written: the pacer also writes late packets and repairs, and
// continuing after one of those would repeat numbers the receiver has.
func TestVideoWriteRecordsNewestPacketForSwap(t *testing.T) {
	t.Parallel()
	track := newIntegrationTrack(pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90000}, "video")
	target := newTestPublicationTarget(track)
	for _, header := range []rtp.Header{
		{SequenceNumber: 65534, Timestamp: 100},
		{SequenceNumber: 1, Timestamp: 400},     // newest, across the wrap
		{SequenceNumber: 65535, Timestamp: 100}, // late
		{SequenceNumber: 0, Timestamp: 400},     // repair
	} {
		if err := target.writeVideo(&rtp.Packet{Header: header}); err != nil {
			t.Fatal(err)
		}
	}
	if last := target.lastVideo.Load(); uint16(last>>32) != 1 || uint32(last) != 400 {
		t.Fatalf("recorded seq %d ts %d, want the newest packet: seq 1 ts 400", uint16(last>>32), uint32(last))
	}
}

// The relay maps a NACK from a receiver of a swapped target back to the
// publisher's numbering before it looks the packets up in the mailbox-loss
// records and relays them.
func TestRTCPRelayMapsSwappedReceiverNACKToSource(t *testing.T) {
	t.Parallel()
	target := newTestPublicationTarget(nil)
	for _, sequence := range []uint16{65535, 0, 3} {
		recordTestMailboxLoss(target, sequence)
	}
	var scratch rtcpRelayScratch
	scratch.resendTarget = target
	scratch.resendNow = time.Now()
	scratch.sequences = sourceSequenceMap{offset: 1000} // the receiver sees source sequence s as s+1000
	batch := []rtcp.Packet{&rtcp.TransportLayerNack{SenderSSRC: 1, MediaSSRC: 2,
		Nacks: rtcp.NackPairsFromSequenceNumbers([]uint16{999, 1000, 1001, 1003})}}
	routed := scratch.route(batch, 77, scratch.isResendable, nil)
	if len(routed) != 1 {
		t.Fatalf("routed %d packets, want the NACK", len(routed))
	}
	nack := routed[0].(*rtcp.TransportLayerNack)
	var got []uint16
	for _, pair := range nack.Nacks {
		got = append(got, pair.PacketList()...)
	}
	if want := []uint16{65535, 0, 3}; nack.MediaSSRC != 77 || !slices.Equal(got, want) {
		t.Fatalf("relayed NACK for SSRC %d names %v, want SSRC 77 and source sequences %v", nack.MediaSSRC, got, want)
	}
}

// swapRebaseViewerPacket is one video packet the viewer read: its sequence
// number and the publisher's sequence number the payload carries.
type swapRebaseViewerPacket struct {
	sequence, source uint16
}

// swapRebasePublisher is one publisher of the swapped camera.
type swapRebasePublisher struct {
	client   *pion.PeerConnection
	ingress  *internalwebrtc.Peer
	track    *pion.TrackLocalStaticRTP
	sender   *pion.RTPSender
	feedback *rtcpFanInFeedback
}

func connectSwapRebasePublisher(t *testing.T, router *Router, name string) *swapRebasePublisher {
	t.Helper()
	publisher := &swapRebasePublisher{client: newIntegrationPeer(t), ingress: newIntegrationWrapperPeer(t)}
	t.Cleanup(func() {
		_ = publisher.client.Close()
		_ = publisher.ingress.Close()
	})
	if _, err := publisher.ingress.Connection().AddTransceiverFromKind(pion.RTPCodecTypeVideo,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	ingress := publisher.ingress
	ingress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		router.Publish("source", SourceRoleCamera, ingress, track)
	})
	publisher.track = newIntegrationTrack(pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90_000}, name)
	sender, err := publisher.client.AddTrack(publisher.track)
	if err != nil {
		t.Fatal(err)
	}
	publisher.sender = sender
	publisher.feedback = rtcpFanInReadFeedback(sender)
	negotiateIntegrationPeers(t, publisher.client, publisher.ingress.Connection())
	waitIntegrationPeerConnected(t, publisher.client, name)
	waitIntegrationPeerConnected(t, publisher.ingress.Connection(), name+" ingress")
	return publisher
}

// write sends one single-packet VP8 keyframe whose payload carries its own
// sequence number, so the viewer can tell which source packet it read
// whatever number the SFU gave it.
func (publisher *swapRebasePublisher) write(t *testing.T, sequence uint16) {
	t.Helper()
	if err := publisher.track.WriteRTP(&rtp.Packet{
		Header:  rtp.Header{Version: 2, Marker: true, SequenceNumber: sequence, Timestamp: uint32(sequence) * 3000},
		Payload: []byte{0x10, 0x00, byte(sequence >> 8), byte(sequence)},
	}); err != nil {
		t.Fatal(err)
	}
}

// A swap whose new source numbers its packets behind the old source's
// highest left the SFU's NACK responder for that receiver holding packets it
// would not hand out (videoRebase). With the stream continued, a viewer's
// NACK for a packet sent after the swap is answered by the responder, a NACK
// for a packet the viewer's mailbox dropped reaches the new publisher in its
// own numbering, and the publisher's resend reaches the viewer in the
// viewer's numbering.
func TestVideoSwapKeepsReceiverNACKRepair(t *testing.T) {
	parallelPeerTest(t)
	const (
		oldSource = uint16(10000)
		// More than 2^15 ahead of the old source, so "behind" it for the
		// responder's buffer.
		newSource = uint16(50000)
		dropped   = newSource + 8
		nackFrom  = uint32(0x5eed)
	)
	router := NewRouter()
	viewerClient, viewerEgress := newIntegrationPeer(t), newIntegrationWrapperPeer(t)
	t.Cleanup(func() {
		router.Unregister("viewer")
		router.Unregister("source")
		_ = viewerClient.Close()
		_ = viewerEgress.Close()
	})
	if _, err := viewerClient.AddTransceiverFromKind(pion.RTPCodecTypeVideo,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	viewerTracks := make(chan *pion.TrackRemote, 1)
	viewerClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) { viewerTracks <- track })

	before := connectSwapRebasePublisher(t, router, "camera-before")
	router.Register("source", before.ingress, nil)
	before.write(t, oldSource)
	waitIntegrationPublicationCount(t, router, 1)
	offer := make(chan struct{}, 1)
	router.Register("viewer", viewerEgress, func() error {
		select {
		case offer <- struct{}{}:
		default:
		}
		return nil
	})
	router.SetVideoSubscriptionsWithLayer("viewer", []string{"source"}, "medium")
	waitIntegrationSignal(t, offer, "viewer offer")
	negotiateIntegrationPeers(t, viewerClient, viewerEgress.Connection())
	waitIntegrationPeerConnected(t, viewerClient, "viewer client")
	waitIntegrationPeerConnected(t, viewerEgress.Connection(), "viewer egress")

	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	sequence := oldSource + 1
	before.write(t, sequence)
	viewerTrack := waitIntegrationTrack(t, ctx, viewerTracks, "viewer track")
	packets := make(chan swapRebaseViewerPacket, 1024)
	go func() {
		for {
			packet, _, err := viewerTrack.ReadRTP()
			if err != nil {
				return
			}
			if len(packet.Payload) < 4 {
				continue
			}
			select {
			case packets <- swapRebaseViewerPacket{packet.SequenceNumber, uint16(packet.Payload[2])<<8 | uint16(packet.Payload[3])}:
			default:
			}
		}
	}()
	// awaitSource returns the viewer's sequence number for the next packet
	// it reads that carries source.
	awaitSource := func(source uint16, what string) uint16 {
		t.Helper()
		for {
			select {
			case packet := <-packets:
				if packet.source == source {
					return packet.sequence
				}
			case <-ctx.Done():
				t.Fatalf("viewer did not read %s (source sequence %d)", what, source)
				return 0
			}
		}
	}
	// The first packets can go out before the viewer's DTLS is up; keep the
	// old source sending until one arrives.
	for received := false; !received; {
		select {
		case packet := <-packets:
			received = packet.source >= oldSource && packet.source < newSource
		case <-time.After(20 * time.Millisecond):
			sequence++
			before.write(t, sequence)
		case <-ctx.Done():
			t.Fatal("viewer read nothing from the old source")
		}
	}
	sequence++
	before.write(t, sequence)
	lastBefore := awaitSource(sequence, "the old source's last packet")

	// The resumed publisher's camera replaces the publication; the viewer's
	// sender moves onto it with ReplaceTrack.
	after := connectSwapRebasePublisher(t, router, "camera-after")
	router.Register("source", after.ingress, nil)
	after.write(t, newSource)
	for router.PublicationSource("source", SourceRoleCamera) != after.ingress {
		select {
		case <-ctx.Done():
			t.Fatal("the camera publication never moved to the new publisher")
		case <-time.After(5 * time.Millisecond):
		}
	}
	for source := newSource + 1; source < dropped; source++ {
		after.write(t, source)
	}
	first := awaitSource(newSource+1, "the new source's second packet") - 1
	if first != lastBefore+videoRebaseSequenceStep {
		t.Fatalf("the new source's first packet reached the viewer as %d after %d, want %d: the viewer's stream continues past a one-number gap",
			first, lastBefore, lastBefore+videoRebaseSequenceStep)
	}
	// Read past the packet NACKed below, so the next copy of it is a resend.
	if got := awaitSource(dropped-1, "the new source's packets"); got != first+dropped-1-newSource {
		t.Fatalf("the new source's packet %d reached the viewer as %d, want %d", dropped-1, got, first+dropped-1-newSource)
	}

	// The responder answers a NACK for a packet sent after the swap. pion
	// hands the viewer a resend that came on the RTX stream only when ReadRTP
	// is called again, not while it waits for the next packet
	// (track_remote.go:154 in webrtc v4.2.23), so the new publisher keeps
	// sending meanwhile. It skips the packet the mailbox drop below is about.
	resent := newSource + 3
	if err := viewerClient.WriteRTCP([]rtcp.Packet{&rtcp.TransportLayerNack{SenderSSRC: nackFrom,
		MediaSSRC: uint32(viewerTrack.SSRC()),
		Nacks:     rtcp.NackPairsFromSequenceNumbers([]uint16{first + resent - newSource})}}); err != nil {
		t.Fatal(err)
	}
	keepSending := time.NewTicker(20 * time.Millisecond)
	defer keepSending.Stop()
	for next, answered := dropped+1, false; !answered; {
		select {
		case packet := <-packets:
			if packet.source != resent {
				continue
			}
			if packet.sequence != first+resent-newSource {
				t.Fatalf("resend reached the viewer as %d, want %d", packet.sequence, first+resent-newSource)
			}
			answered = true
		case <-keepSending.C:
			after.write(t, next)
			next++
		case <-ctx.Done():
			t.Fatalf("viewer did not read the responder's resend of a packet sent after the swap (source sequence %d)", resent)
		}
	}

	// A packet the viewer's mailbox dropped is relayed to the new publisher
	// in its own numbering.
	router.mu.RLock()
	target := router.pubs[publicationKey("source", SourceRoleCamera, "")].tracks["viewer"]
	router.mu.RUnlock()
	if target == nil {
		t.Fatal("viewer has no target on the new publication")
	}
	recordTestMailboxLoss(target, dropped)
	droppedAtViewer := first + dropped - newSource
	if err := viewerClient.WriteRTCP([]rtcp.Packet{&rtcp.TransportLayerNack{SenderSSRC: nackFrom,
		MediaSSRC: uint32(viewerTrack.SSRC()), Nacks: rtcp.NackPairsFromSequenceNumbers([]uint16{droppedAtViewer})}}); err != nil {
		t.Fatal(err)
	}
	publisherSSRC := uint32(after.sender.GetParameters().Encodings[0].SSRC)
	for relayed := false; !relayed; {
		select {
		case nack := <-after.feedback.nacks:
			if nack.SenderSSRC != nackFrom {
				continue // the SFU's own and the viewer client's requests
			}
			var named []uint16
			for _, pair := range nack.Nacks {
				named = append(named, pair.PacketList()...)
			}
			if nack.MediaSSRC != publisherSSRC || !slices.Equal(named, []uint16{dropped}) {
				t.Fatalf("publisher got NACK for SSRC %d naming %v, want SSRC %d naming %d",
					nack.MediaSSRC, named, publisherSSRC, dropped)
			}
			relayed = true
		case <-ctx.Done():
			t.Fatal("the viewer's NACK for a dropped packet did not reach the new publisher")
		}
	}

	// The publisher's resend repairs the viewer's stream in its numbering.
	after.write(t, dropped)
	if got := awaitSource(dropped, "the publisher's resend"); got != droppedAtViewer {
		t.Fatalf("publisher's resend reached the viewer as %d, want %d", got, droppedAtViewer)
	}
}
