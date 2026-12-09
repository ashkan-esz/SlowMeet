package media

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

// recordingTrackContext binds a local track to a recorder of the sequence
// numbers written to it: what the receiver would get.
type recordingTrackContext struct {
	codec pion.RTPCodecParameters
	mu    sync.Mutex
	seqs  []uint16
}

func (c *recordingTrackContext) CodecParameters() []pion.RTPCodecParameters {
	return []pion.RTPCodecParameters{c.codec}
}

func (c *recordingTrackContext) HeaderExtensions() []pion.RTPHeaderExtensionParameter {
	return nil
}
func (c *recordingTrackContext) SSRC() pion.SSRC                       { return 0x1234 }
func (c *recordingTrackContext) SSRCRetransmission() pion.SSRC         { return 0 }
func (c *recordingTrackContext) SSRCForwardErrorCorrection() pion.SSRC { return 0 }
func (c *recordingTrackContext) WriteStream() pion.TrackLocalWriter    { return c }
func (c *recordingTrackContext) ID() string                            { return "recording" }
func (c *recordingTrackContext) RTCPReader() interceptor.RTCPReader    { return nil }

func (c *recordingTrackContext) WriteRTP(header *rtp.Header, payload []byte) (int, error) {
	c.mu.Lock()
	c.seqs = append(c.seqs, header.SequenceNumber)
	c.mu.Unlock()
	return header.MarshalSize() + len(payload), nil
}

func (c *recordingTrackContext) Write(b []byte) (int, error) { return len(b), nil }

func (c *recordingTrackContext) written() []uint16 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.seqs)
}

// newRecordingVideoTarget returns a video target whose writes are recorded.
func newRecordingVideoTarget(t *testing.T) (*publicationTarget, *recordingTrackContext) {
	t.Helper()
	codec := pion.RTPCodecCapability{MimeType: pion.MimeTypeH264, ClockRate: 90000}
	track := newIntegrationTrack(codec, "recorded")
	recorder := &recordingTrackContext{codec: pion.RTPCodecParameters{RTPCodecCapability: codec, PayloadType: 102}}
	if _, err := track.Bind(recorder); err != nil {
		t.Fatal(err)
	}
	return newTestPublicationTarget(track), recorder
}

// swappedPredecessor is a target whose receiver got video up to oldNewest.
func swappedPredecessor(oldNewest uint16) *publicationTarget {
	predecessor := &publicationTarget{}
	predecessor.lastVideo.Store(uint64(oldNewest)<<32 | uint64(9000))
	predecessor.hasLastVideo.Store(true)
	return predecessor
}

// After a swap the new source's packets continue the receiver's stream one
// number past a gap (videoRebaseSequenceStep). A packet of the new source
// behind the first one the target wrote reaches the target late (a late
// packet or resend the pacer gives every receiver of the layer, a mailbox
// repair). Rewritten, the one right behind would fill the gap, so a
// seq-only reference finder chains the new encoder's frame onto the old
// encoder's last one, and older ones would repeat numbers the old encoder
// used. None of them may be written.
func TestVideoRebaseNeverWritesBehindFirstPacket(t *testing.T) {
	t.Parallel()
	// The gap and the first number cross the wrap (a variable, so the sums
	// below wrap as uint16).
	oldNewest := uint16(65534)
	const newSource = uint16(31000)
	target, recorder := newRecordingVideoTarget(t)
	target.continueVideoFrom(swappedPredecessor(oldNewest), 90000)
	for _, header := range []rtp.Header{
		{SequenceNumber: newSource, Timestamp: 5},       // the target's first packet
		{SequenceNumber: newSource - 1, Timestamp: 5},   // late first packet of that frame
		{SequenceNumber: newSource - 2, Timestamp: 2},   // late packet of an earlier frame
		{SequenceNumber: newSource - 400, Timestamp: 1}, // older still
		{SequenceNumber: newSource + 1, Timestamp: 5, Marker: true},
		{SequenceNumber: newSource - 1, Timestamp: 5}, // a second copy
	} {
		if err := target.writeVideo(&rtp.Packet{Header: header}); err != nil {
			t.Fatal(err)
		}
	}
	got := recorder.written()
	for _, sequence := range got {
		if ahead := sequence - oldNewest; ahead <= 1 || ahead >= 1<<15 {
			t.Fatalf("receiver got %d after the old source's newest %d (written %v): it fills the gap or repeats an old number",
				sequence, oldNewest, got)
		}
	}
	if want := []uint16{oldNewest + videoRebaseSequenceStep, oldNewest + videoRebaseSequenceStep + 1}; !slices.Equal(got, want) {
		t.Fatalf("receiver got %v, want %v", got, want)
	}
	if newest := uint16(target.lastVideo.Load() >> 32); newest != oldNewest+videoRebaseSequenceStep+1 {
		t.Fatalf("recorded newest %d, want %d", newest, oldNewest+videoRebaseSequenceStep+1)
	}
}

// A packet behind the first one is written while it cannot collide: when the
// target continues no predecessor's stream, and once the source has run far
// enough past the first that nothing behind it can arrive and the modular
// comparison would soon misread new packets as behind.
func TestVideoRebaseGuardOnlyWhileNeeded(t *testing.T) {
	t.Parallel()
	t.Run("no predecessor stream", func(t *testing.T) {
		t.Parallel()
		target, recorder := newRecordingVideoTarget(t)
		target.continueVideoFrom(&publicationTarget{}, 90000)
		for _, sequence := range []uint16{500, 499} {
			if err := target.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: sequence}}); err != nil {
				t.Fatal(err)
			}
		}
		if got := recorder.written(); !slices.Equal(got, []uint16{500, 499}) {
			t.Fatalf("receiver got %v, want both packets in the source's numbering", got)
		}
		if sequences, _ := target.sourceSequences(time.Now()); sequences.guarded {
			t.Fatal("a target that continues no stream guards its first packet")
		}
	})
	t.Run("long-running stream", func(t *testing.T) {
		t.Parallel()
		target, recorder := newRecordingVideoTarget(t)
		target.continueVideoFrom(swappedPredecessor(100), 90000)
		const first = uint16(1000)
		var sent int
		// Across the whole sequence space, in steps well below the guard
		// span, as a stream advances.
		for step := 0; step <= 1<<16/1024; step++ {
			sequence := first + uint16(step*1024)
			if err := target.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: sequence}}); err != nil {
				t.Fatal(err)
			}
			sent++
		}
		if got := recorder.written(); len(got) != sent {
			t.Fatalf("receiver got %d of %d packets of a stream running past half the sequence space", len(got), sent)
		}
		if sequences, _ := target.sourceSequences(time.Now()); sequences.guarded {
			t.Fatal("the guard outlived videoRebaseGuardSpan")
		}
	})
}

// A receiver's NACK for the number in the gap maps to the source packet right
// behind the target's first one; one for the numbers behind the gap to
// older source packets. The target never writes those (videoRebase.apply),
// so the NACKs are not relayed even when the target's mailbox dropped the
// packet: the publisher's resend would only be dropped, or would fill the
// gap. A NACK for a dropped packet after the first is still relayed.
func TestRTCPRelayDropsNACKBehindSwappedTargetFirstPacket(t *testing.T) {
	t.Parallel()
	const (
		oldNewest = uint16(20000)
		newSource = uint16(31000)
	)
	target, _ := newRecordingVideoTarget(t)
	target.continueVideoFrom(swappedPredecessor(oldNewest), 90000)
	if err := target.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: newSource, Timestamp: 5}}); err != nil {
		t.Fatal(err)
	}
	// The mailbox dropped a late P0-1 and an older packet, and a packet after
	// the first.
	for _, sequence := range []uint16{newSource - 1, newSource - 2, newSource + 5} {
		recordTestMailboxLoss(target, sequence)
	}
	sequences, sent := target.sourceSequences(time.Now())
	if !sent {
		t.Fatal("a target that wrote a packet reported no numbering")
	}
	var scratch rtcpRelayScratch
	scratch.resendTarget = target
	scratch.resendNow = time.Now()
	scratch.sequences = sequences
	first := oldNewest + videoRebaseSequenceStep
	batch := []rtcp.Packet{&rtcp.TransportLayerNack{SenderSSRC: 1, MediaSSRC: 2,
		Nacks: rtcp.NackPairsFromSequenceNumbers([]uint16{first - 2, first - 1, first + 5})}}
	routed := scratch.route(batch, 77, scratch.isResendable, nil)
	if len(routed) != 1 {
		t.Fatalf("routed %d packets, want the NACK for the packet after the first", len(routed))
	}
	var named []uint16
	for _, pair := range routed[0].(*rtcp.TransportLayerNack).Nacks {
		named = append(named, pair.PacketList()...)
	}
	if want := []uint16{newSource + 5}; !slices.Equal(named, want) {
		t.Fatalf("relayed NACK names source sequences %v, want %v", named, want)
	}
}

// backdateLastWrite moves a swapped target's last write d into the past, as
// if the target had written nothing for d.
func backdateLastWrite(target *publicationTarget, d time.Duration) {
	target.videoRebase.lastWriteAt.Add(-int64(d))
}

// The pacer's FIFO drains at the publication's limit, so at a low limit a
// large first frame can take longer than videoLateWindow to go out, and the
// frame's late first packet (P0-1), queued behind it, reaches the target
// after that. The target wrote all along, so the packet is late, not new: it
// is dropped, and the receiver's NACK for the gap it would fill is not
// relayed. The guard used to end videoLateWindow after the target's first
// write, and the packet landed in the gap.
func TestVideoRebaseGuardHoldsWhileTargetWrites(t *testing.T) {
	t.Parallel()
	// Variables, so the sums below wrap as uint16.
	oldNewest, first := uint16(100), uint16(1000)
	target, recorder := newRecordingVideoTarget(t)
	target.continueVideoFrom(swappedPredecessor(oldNewest), 90000)
	write := func(sequence uint16) {
		t.Helper()
		if err := target.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: sequence, Timestamp: 5}}); err != nil {
			t.Fatal(err)
		}
	}
	write(first)
	// The first packet went out longer than videoLateWindow ago, and the
	// rest of its frame since, up to now.
	backdateLastWrite(target, videoLateWindow+time.Second)
	for i := uint16(1); i < 512; i++ {
		write(first + i)
	}
	write(first - 1) // the frame's late first packet, out of the pacer last
	write(first - 2)

	gap := oldNewest + videoRebaseSequenceStep - 1
	got := recorder.written()
	for _, sequence := range got {
		if ahead := sequence - oldNewest; ahead <= 1 || ahead >= 1<<15 {
			t.Fatalf("receiver got %d after the old source's newest %d: it fills the gap or repeats an old number", sequence, oldNewest)
		}
	}
	if len(got) != 512 {
		t.Fatalf("receiver got %d packets, want the 512 of the first frame and no late one", len(got))
	}
	sequences, sent := target.sourceSequences(time.Now())
	if !sent || !sequences.guarded {
		t.Fatalf("sourceSequences = %+v, %v; want a busy target guarded", sequences, sent)
	}
	recordTestMailboxLoss(target, first-1)
	var scratch rtcpRelayScratch
	scratch.resendTarget = target
	scratch.resendNow = time.Now()
	scratch.sequences = sequences
	batch := []rtcp.Packet{&rtcp.TransportLayerNack{SenderSSRC: 1, MediaSSRC: 2,
		Nacks: rtcp.NackPairsFromSequenceNumbers([]uint16{gap})}}
	if routed := scratch.route(batch, 77, scratch.isResendable, nil); len(routed) != 0 {
		t.Fatalf("relayed %v, want no NACK for the gap", routed)
	}

	// A publisher whose numbers jump half the sequence space is not a late
	// packet either, but while the target writes it cannot be told from one.
	// Its packets are dropped only until the target has written nothing for
	// videoLateWindow: a dropped packet is not a write.
	jumped := first + 40000
	write(jumped)
	if n := len(recorder.written()); n != 512 {
		t.Fatalf("receiver got %d packets, want the jumped packet dropped while the target writes", n)
	}
	backdateLastWrite(target, videoLateWindow)
	write(jumped + 1)
	if n := len(recorder.written()); n != 513 {
		t.Fatalf("receiver got %d packets, want the guard over once the target wrote nothing for videoLateWindow", n)
	}
}

// A simulcast layer's target gets no packets while its receiver is on
// another layer, and the source's numbers run on. When the receiver comes
// back to the layer once the source is more than half the sequence space
// past the target's first packet, its packets only look behind the first:
// no late packet can arrive that long after it. They are written, keyframes
// included, and the receiver's NACKs for them are relayed. The guard used to
// end only on a packet 2^14 to 2^15 past the first, so the receiver got no
// video on the layer until the source's numbers wrapped, minutes later.
func TestVideoRebaseGuardEndsAfterIdleTarget(t *testing.T) {
	t.Parallel()
	// Variables, so the sums below wrap as uint16.
	oldNewest, first := uint16(100), uint16(1000)
	resumed := first + 40000
	target, recorder := newRecordingVideoTarget(t)
	target.continueVideoFrom(swappedPredecessor(oldNewest), 90000)
	for i := range uint16(3000) {
		if err := target.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: first + i, Timestamp: 5}}); err != nil {
			t.Fatal(err)
		}
	}
	// The receiver was on another layer for a few minutes.
	backdateLastWrite(target, 3*time.Minute)
	target.lastVideoAt.Add(-int64(3 * time.Minute))
	for i := range uint16(5000) {
		if err := target.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: resumed + i, Timestamp: 7}}); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(recorder.written()); got != 8000 {
		t.Fatalf("receiver got %d of 8000 packets, want every packet after its return to the layer", got)
	}
	offset := oldNewest + videoRebaseSequenceStep - first
	if newest, want := uint16(target.lastVideo.Load()>>32), resumed+4999+offset; newest != want {
		t.Fatalf("recorded newest %d, want %d", newest, want)
	}

	// The mailbox dropped a packet after the return; the receiver NACKs it.
	lost := resumed + 6000
	recordTestMailboxLoss(target, lost)
	sequences, sent := target.sourceSequences(time.Now())
	if !sent || sequences.guarded {
		t.Fatalf("sourceSequences = %+v, %v; want the guard over", sequences, sent)
	}
	var scratch rtcpRelayScratch
	scratch.resendTarget = target
	scratch.resendNow = time.Now()
	scratch.sequences = sequences
	batch := []rtcp.Packet{&rtcp.TransportLayerNack{SenderSSRC: 1, MediaSSRC: 2,
		Nacks: rtcp.NackPairsFromSequenceNumbers([]uint16{lost + offset})}}
	routed := scratch.route(batch, 77, scratch.isResendable, nil)
	if len(routed) != 1 {
		t.Fatalf("routed %d packets, want the NACK for the dropped packet", len(routed))
	}
	if named := routed[0].(*rtcp.TransportLayerNack).Nacks[0].PacketList(); !slices.Equal(named, []uint16{lost}) {
		t.Fatalf("relayed NACK names source sequences %v, want [%d]", named, lost)
	}
}

// relayRTCP ends the guard on the clock as apply does, without waiting for
// the target to write: a NACK that arrives before the target's next packet
// is judged as that packet will be.
func TestVideoRebaseSourceSequencesGuardEndsWithoutPackets(t *testing.T) {
	t.Parallel()
	target, _ := newRecordingVideoTarget(t)
	target.continueVideoFrom(swappedPredecessor(100), 90000)
	if err := target.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: 1000}}); err != nil {
		t.Fatal(err)
	}
	if sequences, _ := target.sourceSequences(time.Now()); !sequences.guarded {
		t.Fatal("a freshly swapped target is not guarded")
	}
	if sequences, _ := target.sourceSequences(time.Now().Add(videoLateWindow)); sequences.guarded {
		t.Fatal("the guard outlived videoLateWindow")
	}
}

// A target that writes nothing for a while (its receiver on another simulcast
// layer) comes back to a source that ran 2^15 or more past the newest packet
// it recorded. Those packets are the newest: a swap then must continue after
// them, not after the stale one, or its numbers would land on ones the
// receiver already has. Within videoLateWindow an older packet is still a
// late one and is not recorded.
func TestWriteVideoRecordsNewestAfterIdle(t *testing.T) {
	t.Parallel()
	target, _ := newRecordingVideoTarget(t)
	write := func(sequence uint16) {
		t.Helper()
		if err := target.writeVideo(&rtp.Packet{Header: rtp.Header{SequenceNumber: sequence}}); err != nil {
			t.Fatal(err)
		}
	}
	newest := func() uint16 { return uint16(target.lastVideo.Load() >> 32) }
	write(100)
	write(99) // a late packet
	if got := newest(); got != 100 {
		t.Fatalf("recorded newest %d after a late packet, want 100", got)
	}
	target.lastVideoAt.Add(-int64(videoLateWindow))
	write(100 + 40000)
	write(100 + 40001)
	if got := newest(); got != 100+40001 {
		t.Fatalf("recorded newest %d after the target came back, want %d", got, 100+40001)
	}
}
