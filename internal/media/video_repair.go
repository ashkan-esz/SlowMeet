package media

import (
	"time"

	"github.com/pion/rtp"
)

const (
	videoRepairHistorySize = 64
	// videoRepairFrames holds the frames forwarded within videoRepairWindow:
	// two seconds at the 60 frames a second the FPS limit allows.
	videoRepairFrames = 128
	videoRepairWindow = 2 * time.Second
)

type videoRepairFrame struct {
	timestamp uint32
	marker    uint16
	forwarded time.Time
	seen      [(maxFramePackets + 63) / 64]uint64
}

// videoFrameHistory is owned by the publication's ingress goroutine. It is
// bounded independently of the number of receivers and retains no RTP payloads.
type videoFrameHistory struct {
	frames [videoRepairFrames]videoRepairFrame
	next   int
	// thrownAway holds the timestamps of the frames the server dropped
	// itself (frame-rate limit, full queue, too large, incomplete when the
	// next frame began). Their packets are never passed on late.
	thrownAway     [videoRepairHistorySize]lateVideoRecord
	thrownAwayNext int
	// passedOn holds the packets passed on for frames that never reached
	// the server (passOnMissingFrame), so that the second copy of a resend
	// does not go to every receiver again.
	passedOn     [videoRepairHistorySize]lateVideoRecord
	passedOnNext int
}

// lateVideoRecord is one entry of videoFrameHistory's thrownAway (timestamp
// only) and passedOn (timestamp and sequence). The zero value is empty.
type lateVideoRecord struct {
	timestamp uint32
	sequence  uint16
	used      bool
}

// throwAway records a frame the server dropped itself.
func (h *videoFrameHistory) throwAway(timestamp uint32) {
	h.thrownAway[h.thrownAwayNext] = lateVideoRecord{timestamp: timestamp, used: true}
	h.thrownAwayNext = (h.thrownAwayNext + 1) % len(h.thrownAway)
}

func (h *videoFrameHistory) wasThrownAway(timestamp uint32) bool {
	for i := range h.thrownAway {
		if h.thrownAway[i].used && h.thrownAway[i].timestamp == timestamp {
			return true
		}
	}
	return false
}

// followsForwardedFrame reports whether a frame older than the packet's went
// out within the repair window: the packet then fills a hole in what the
// receivers have, instead of coming from before the stream began or before a
// pause (the history is reset on a pause).
func (h *videoFrameHistory) followsForwardedFrame(packet *rtp.Packet, now time.Time) bool {
	for i := range h.frames {
		frame := &h.frames[i]
		if !frame.forwarded.IsZero() && now.Sub(frame.forwarded) <= videoRepairWindow &&
			rtpTimestampAfter(packet.Timestamp, frame.timestamp) {
			return true
		}
	}
	return false
}

// passOnMissingFrame handles a late packet that belongs to no forwarded
// frame. It is the resend of a frame that never reached the server when the
// server did not throw that frame away itself and an older frame went out
// recently: a whole frame lost on the publisher's upload, which the server
// notices only when the next frame arrives. The receivers are waiting for it
// before they can decode what followed, so it is passed on as a one-packet
// frame, once. Without this the resend was dropped and the receivers waited
// for a keyframe: with three cameras on 10 % upload loss, held at 15 frames a
// second each, a viewer got 9 to 11 of 45 frames a second (B26 in
// docs/network-testing.md). It reports true for the second copy of a packet
// already passed on, like a duplicate of a forwarded frame's packet.
// startsKeyFrame is whether the packet is the first of a keyframe
// (passOnLatePacket).
func (h *videoFrameHistory) passOnMissingFrame(pub *publication, frames chan<- videoFrame, packet *rtp.Packet,
	now time.Time, startsKeyFrame bool,
) bool {
	if h.wasThrownAway(packet.Timestamp) || !h.followsForwardedFrame(packet, now) {
		return false
	}
	for i := range h.passedOn {
		if record := &h.passedOn[i]; record.used && record.timestamp == packet.Timestamp &&
			record.sequence == packet.SequenceNumber {
			return true
		}
	}
	// A resend a full queue refuses is not recorded, so its second copy can
	// still be passed on. Nothing of this frame is known to have gone out
	// before this packet, so a keyframe it starts counts from now.
	if pub.passOnLatePacket(frames, packet, startsKeyFrame, now) {
		h.passedOn[h.passedOnNext] = lateVideoRecord{timestamp: packet.Timestamp, sequence: packet.SequenceNumber, used: true}
		h.passedOnNext = (h.passedOnNext + 1) % len(h.passedOn)
	}
	return false
}

func (h *videoFrameHistory) remember(packets []*rtp.Packet, now time.Time) {
	if frame, ok := newVideoRepairFrame(packets); ok {
		h.store(frame, now)
	}
}

// newVideoRepairFrame summarizes a frame for repair. It reports false for a
// frame without a marker packet, which can never be repaired.
func newVideoRepairFrame(packets []*rtp.Packet) (videoRepairFrame, bool) {
	var marker *rtp.Packet
	for _, packet := range packets {
		if packet.Marker {
			marker = packet
			break
		}
	}
	if marker == nil {
		return videoRepairFrame{}, false
	}
	frame := videoRepairFrame{
		timestamp: marker.Timestamp,
		marker:    marker.SequenceNumber,
	}
	for _, packet := range packets {
		frame.markSeen(packet.SequenceNumber)
	}
	return frame, true
}

// store records a summarized frame as forwarded at now.
func (h *videoFrameHistory) store(frame videoRepairFrame, now time.Time) {
	frame.forwarded = now
	h.frames[h.next] = frame
	h.next = (h.next + 1) % len(h.frames)
}

func (h *videoFrameHistory) find(packet *rtp.Packet, now time.Time) *videoRepairFrame {
	for i := range h.frames {
		frame := &h.frames[i]
		if frame.timestamp != packet.Timestamp || frame.forwarded.IsZero() ||
			now.Sub(frame.forwarded) > videoRepairWindow ||
			uint16(frame.marker-packet.SequenceNumber) >= maxFramePackets {
			continue
		}
		return frame
	}
	return nil
}

func (h *videoFrameHistory) repair(packet *rtp.Packet, now time.Time) *videoRepairFrame {
	frame := h.find(packet, now)
	if frame != nil && !frame.hasSeen(packet.SequenceNumber) {
		return frame
	}
	return nil
}

func (f *videoRepairFrame) hasSeen(sequence uint16) bool {
	offset := uint16(f.marker - sequence)
	return offset < maxFramePackets && f.seen[offset/64]&(uint64(1)<<(offset%64)) != 0
}

func (f *videoRepairFrame) markSeen(sequence uint16) {
	offset := uint16(f.marker - sequence)
	if offset < maxFramePackets {
		f.seen[offset/64] |= uint64(1) << (offset % 64)
	}
}

func queueVideoPacket(pub *publication, frame *videoFrameBuffer, history *videoFrameHistory,
	frames chan<- videoFrame, packet *rtp.Packet,
) bool {
	startsKeyFrame := pub.startsKeyFrame(packet.Payload)
	// Do not wait for missing packets before forwarding a frame: retransmissions
	// and reordered packets can follow it through the same bounded pacer queue.
	late := frame.hasLastTimestamp && !rtpTimestampAfter(packet.Timestamp, frame.lastTimestamp)
	// lastTimestamp is the last complete frame's, so a packet older than the
	// frame in assembly is not late by it. It is late all the same, and add
	// would drop it: a resend of a frame that frame pushed out (in the
	// history), or of a frame lost whole on the way up, which
	// passOnMissingFrame passes on. That resend used to be dropped whenever
	// it came before a newer frame completed: 13 times in 30 s on 20 % upload
	// loss, each costing a second request. Behind a keyframe in assembly
	// only the history's packets go on: the receivers start again from that
	// keyframe, and the missing frame's packet is of no use to them.
	behind := !late && frame.active && rtpTimestampAfter(frame.timestamp, packet.Timestamp)
	if behind {
		late = history.find(packet, time.Now()) != nil ||
			pub.keyFrameTimestamp.Load() != keyFrameStamp(frame.timestamp)
	}
	if late {
		// A late packet is nearly always a resend the server asked for. The
		// generator that asks does not read the retransmission stream, so
		// it is told here, and stops asking for this one (B30). The read
		// loop (forwardVideo) has already told it of a resend that came on
		// that stream, late or not; telling it twice does nothing more
		// (nackReceiveLog.addLate).
		pub.resendArrived(packet.SequenceNumber)
		// A track signalled by rid has its retransmission SSRC from its
		// first resend on (wakeOnRTX).
		pub.wakeOnRTX()
		now := time.Now()
		prior := history.find(packet, now)
		if prior == nil {
			return history.passOnMissingFrame(pub, frames, packet, now, startsKeyFrame)
		}
		if prior.hasSeen(packet.SequenceNumber) {
			return true
		}
		// The rest of the frame was queued at prior.forwarded, and a
		// keyframe this packet starts counts from then.
		if pub.passOnLatePacket(frames, packet, startsKeyFrame, prior.forwarded) {
			prior.markSeen(packet.SequenceNumber)
		}
		return false
	}
	// A keyframe is recorded as arriving only by a first packet that joins
	// the frame in assembly. A late one is recorded when it is passed on
	// (passOnLatePacket), and one that is dropped is not recorded at all:
	// a packet behind a keyframe in assembly that the history does not know
	// is dropped by add below. Recorded on sight, the first packet of a
	// keyframe that then never went out as one held every keyframe request
	// on the publication back for keyFrameArrivalLimit.
	if startsKeyFrame && !behind {
		// Once per picture: H.264 sends its parameter set and the picture as
		// separate packets, and a retransmission repeats the first packet.
		if stamp := keyFrameStamp(packet.Timestamp); pub.keyFrameTimestamp.Swap(stamp) != stamp {
			pub.lastKeyFrameStart.Store(time.Now().UnixNano())
			pub.videoDrops.KeyFrame()
		}
	}

	// The frame in assembly, should this packet's timestamp push it out.
	assembling, assemblingTimestamp := frame.active, frame.timestamp
	oversized, discarded := frame.oversized, frame.discarded
	packets, _, complete := frame.add(packet)
	if frame.oversized != oversized {
		pub.videoDrops.FrameTooLarge()
		history.throwAway(packet.Timestamp)
		// A keyframe too large for the buffers is never passed on, as one
		// refused by the limits below: forget its arrival now.
		pub.keyFrameThrownAway(packet.Timestamp)
	}
	if frame.discarded != discarded {
		// A newer frame began before this one's marker came: its last packet
		// was lost on the way up, or is late. The packets that did arrive go
		// out now, as a frame with a hole in the middle goes out when its
		// marker comes, and the resend of the end follows it through the late
		// branch above. Throwing them away instead cost the viewers the frame
		// and a keyframe for one lost packet: one frame in ten on 10 % upload
		// loss with frames of five packets (B28).
		if partial := frame.takePushedOut(); assembling && len(partial) > 0 {
			forwardFrameWithoutEnd(pub, frame, history, frames, partial, assemblingTimestamp, packet.SequenceNumber)
		} else {
			frame.packetPool.put(partial)
		}
	}
	switch {
	case !complete:
	case !pub.limiter.allowFrame(packets[0].Timestamp):
		history.throwAway(packets[0].Timestamp)
		pub.keyFrameThrownAway(packets[0].Timestamp)
		frame.packetPool.put(packets)
		pub.videoDrops.FrameFPSLimit()
		pub.keyFrameAfterDrop.Store(true)
	default:
		// The repair record is built before the send: once the pacer has the
		// frame it may recycle packets, so the slice must not be read after.
		now := time.Now()
		repair, hasRepair := newVideoRepairFrame(packets)
		frameTimestamp := packets[0].Timestamp
		if !enqueueVideoFrame(frames, videoFrame{
			packets:       packets,
			keyFrame:      pub.keyFrameTimestamp.Load() == keyFrameStamp(packets[0].Timestamp),
			keyFrameStart: pub.lastKeyFrameStart.Load(),
			recycle:       true,
		}) {
			history.throwAway(frameTimestamp)
			pub.keyFrameThrownAway(frameTimestamp)
			frame.packetPool.put(packets)
			pub.videoDrops.FrameQueueFull()
			pub.keyFrameAfterDrop.Store(true)
		} else if hasRepair {
			history.store(repair, now)
		}
	}
	return false
}

// resendArrived tells the publisher's peer that a packet of this publication
// came late, so that it is not asked for again. A publication built by hand
// in a test has no peer.
func (p *publication) resendArrived(sequence uint16) {
	if p.source == nil || p.remote == nil {
		return
	}
	p.source.ResendArrived(uint32(p.remote.SSRC()), sequence)
}

// forwardFrameWithoutEnd sends on a frame whose marker had not arrived when
// the next frame began, and records it so that the packets still missing are
// passed on when they come. next is the sequence number of the packet that
// began the next frame. A frame the frame-rate limit or a full queue refuses
// is dropped like any other, keyframe request included.
func forwardFrameWithoutEnd(pub *publication, frame *videoFrameBuffer, history *videoFrameHistory,
	frames chan<- videoFrame, packets []*rtp.Packet, timestamp uint32, next uint16,
) {
	if !pub.limiter.allowFrame(timestamp) {
		history.throwAway(timestamp)
		pub.keyFrameThrownAway(timestamp)
		frame.packetPool.put(packets)
		pub.videoDrops.FrameFPSLimit()
		pub.keyFrameAfterDrop.Store(true)
		return
	}
	// As for a complete frame: the record is built before the send, since
	// the pacer may recycle the packets once it has them.
	now := time.Now()
	repair := newVideoRepairFrameWithoutEnd(packets, timestamp, next)
	if !enqueueVideoFrame(frames, videoFrame{
		packets:       packets,
		keyFrame:      pub.keyFrameTimestamp.Load() == keyFrameStamp(timestamp),
		keyFrameStart: pub.lastKeyFrameStart.Load(),
		recycle:       true,
	}) {
		history.throwAway(timestamp)
		pub.keyFrameThrownAway(timestamp)
		frame.packetPool.put(packets)
		pub.videoDrops.FrameQueueFull()
		pub.keyFrameAfterDrop.Store(true)
		return
	}
	history.store(repair, now)
}

// frameEndSearch is how far past the last packet that arrived the end of a
// frame forwarded without it is looked for.
const frameEndSearch = 64

// newVideoRepairFrameWithoutEnd records a frame forwarded without its marker.
// packets are in sequence order. Where the frame ends is not known; the
// packet before the one that began the next frame (next) is the latest it
// can end when that packet came in order, and the record reaches that far.
// Otherwise it ends at the last packet that arrived, and a later one is
// passed on as the packet of a missing frame (passOnMissingFrame).
func newVideoRepairFrameWithoutEnd(packets []*rtp.Packet, timestamp uint32, next uint16) videoRepairFrame {
	end := packets[len(packets)-1].SequenceNumber
	if ahead := next - 1 - end; ahead < frameEndSearch {
		end = next - 1
	}
	frame := videoRepairFrame{timestamp: timestamp, marker: end}
	for _, packet := range packets {
		frame.markSeen(packet.SequenceNumber)
	}
	return frame
}

// keyFrameStamp is an RTP timestamp as stored in publication.keyFrameTimestamp;
// the extra bit keeps timestamp 0 apart from "no keyframe yet".
func keyFrameStamp(timestamp uint32) uint64 {
	return uint64(timestamp) | 1<<32
}

// keyFrameArrivalLimit is how long a keyframe that has started to arrive is
// trusted to still be on its way. A screen keyframe of 250 KB takes about
// three seconds to arrive from a sender limited to 300 kbps.
const keyFrameArrivalLimit = 5 * time.Second

// keyFrameComing reports whether receivers of pub need no new keyframe
// request: one has gone out to them since the given moment, or one has started
// to arrive and not yet gone out. Frames are passed on whole and their
// receivers are chosen when the pacer takes the frame, so a receiver that
// subscribed while the keyframe was still arriving gets all of it.
//
// A keyframe is by far the most expensive thing a sender on a small bitrate
// can be asked for; asking for a second while the first is on its way doubles
// the wait for everyone (B23 in docs/network-testing.md). Should the awaited
// keyframe be lost, a dropped frame is answered by keyFrameAfterDropDue and
// anything else by the receiver's own request a few seconds later.
func (pub *publication) keyFrameComing(now time.Time, since int64) bool {
	started := pub.lastKeyFrameStart.Load()
	forwarded := pub.lastKeyFrameForward.Load()
	if forwarded > since {
		return true
	}
	return started > forwarded && now.UnixNano()-started < int64(keyFrameArrivalLimit)
}

// keyFrameSettle is how long after a keyframe went out a receiver's request
// is still taken to be about the picture before it.
const keyFrameSettle = 250 * time.Millisecond

// keyFrameInTransit reports whether a receiver's own keyframe request should
// not be passed to the publisher: a keyframe is arriving, waiting for the
// pacer, being sent, or was sent a moment ago. A receiver that shows nothing
// asks again every few seconds; on a small bitrate a keyframe takes longer
// than that to arrive and be sent, so each such request started the next
// keyframe before the last was through, and no frame but keyframes was ever
// sent (the loop behind B21, B23 in docs/network-testing.md).
func (pub *publication) keyFrameInTransit(now time.Time) bool {
	started := pub.lastKeyFrameStart.Load()
	sent := pub.lastKeyFrameSent.Load()
	if started > sent {
		return now.UnixNano()-started < int64(keyFrameArrivalLimit)
	}
	return sent != 0 && now.UnixNano()-sent < int64(keyFrameSettle)
}

// keyFrameWentToNobody records that the pacer took the keyframe that started
// to arrive at started and found no receiver to pass it on to: the publication
// has none, is paused, or has every one of them on another simulcast layer.
// That keyframe is gone, and whoever subscribes next must be able to have one
// asked for.
// Left as it was, the keyframe counted as on its way until
// keyFrameArrivalLimit ran out, and a receiver that subscribed just after it
// showed nothing for up to five seconds: the first request for it was not
// sent, the repeats ended as answered, and its own request was refused.
//
// The arrival is forgotten rather than marked as forwarded and sent: nothing
// went out, and keyFrameComing would tell a request made before this moment
// that its keyframe had. The read loop may be recording the next keyframe's
// arrival at the same time, so the stamp is cleared only while it is still
// this keyframe's.
func (pub *publication) keyFrameWentToNobody(started int64) {
	pub.lastKeyFrameStart.CompareAndSwap(started, 0)
}

// keyFrameThrownAway is called where the server throws a whole frame away
// itself (the frame-rate limit or a full pacing queue). A keyframe that is
// thrown away never goes out, so it is forgotten as keyFrameWentToNobody does;
// any other frame leaves the recorded arrival alone. Only the read loop calls
// it, as it records keyframe arrivals.
func (pub *publication) keyFrameThrownAway(timestamp uint32) {
	if pub.keyFrameTimestamp.Load() == keyFrameStamp(timestamp) {
		pub.keyFrameWentToNobody(pub.lastKeyFrameStart.Load())
	}
}

// passOnLatePacket queues a late packet as a one-packet frame and reports
// whether the queue took it. startsKeyFrame is whether the packet is the first
// of a keyframe, and firstPiece when the first packet of its frame that the
// server passed on was queued: earlier than now when the frame went out
// without this packet.
//
// A keyframe whose first packet is late goes out in pieces, and has gone out
// once the pacer has passed that packet on: it is what makes the pieces a
// keyframe, and the last of them the server can name. The packet's frame is
// therefore marked as the keyframe, and the pacer records it as it records a
// keyframe that goes out whole (keyFrameForwarded, keyFrameWentToNobody).
// Before, the arrival was recorded and nothing after it: the frame had gone
// out unmarked and so did this packet. The keyframe then counted as on its way
// until keyFrameArrivalLimit ran out, and for those five seconds a viewer who
// joined, a receiver that switched to the layer and a receiver that had lost
// part of the keyframe got none. With real peers and a real resend, the
// request for a viewer who joined 450 ms after such a keyframe reached the
// publisher 4.6 s later.
//
// The arrival is recorded as of firstPiece. Only a receiver that was there
// from the keyframe's first piece on has all of it, so that is the moment
// from which it answers requests: one made between the pieces is still
// repeated.
//
// The first packet of a keyframe older than the latest one recorded is passed
// on like any other late packet. The latest is the one requests wait for; a
// resend that moved the record back to an older keyframe left the newer one
// to go out unmarked, and held requests back in the same way.
func (pub *publication) passOnLatePacket(frames chan<- videoFrame, packet *rtp.Packet, startsKeyFrame bool, firstPiece time.Time) bool {
	single := videoFrame{single: packet}
	if latest := pub.keyFrameTimestamp.Load(); startsKeyFrame &&
		(latest == 0 || rtpTimestampAfter(packet.Timestamp, uint32(latest))) {
		single.keyFrame, single.keyFrameStart = true, firstPiece.UnixNano()
		// Before the frame is queued: the pacer may take it at once, and
		// clears the arrival only while it is this frame's.
		pub.lastKeyFrameStart.Store(single.keyFrameStart)
	}
	if !enqueueVideoFrame(frames, single) {
		if single.keyFrame {
			// Not passed on, so not on its way. keyFrameTimestamp is left
			// as it was, and the packet's second copy is the keyframe's
			// first packet again.
			pub.keyFrameWentToNobody(single.keyFrameStart)
		}
		return false
	}
	if single.keyFrame {
		pub.keyFrameTimestamp.Store(keyFrameStamp(packet.Timestamp))
		pub.videoDrops.KeyFrame()
	}
	return true
}

// keyFrameForwarded records that the pacer has taken a keyframe to pass on to
// the publication's receivers. Only the pacer calls it.
//
// A keyframe that goes out whole counts from now: the receivers there now get
// all of it. A late first packet (passOnLatePacket) completes a keyframe whose
// other packets went out before it, so the keyframe counts from when its
// first piece was queued (frame.keyFrameStart), unless a keyframe has gone out
// since then: a request made before that one is answered by it.
func (pub *publication) keyFrameForwarded(frame videoFrame) {
	if frame.single == nil {
		pub.lastKeyFrameForward.Store(time.Now().UnixNano())
		return
	}
	if frame.keyFrameStart > pub.lastKeyFrameForward.Load() {
		pub.lastKeyFrameForward.Store(frame.keyFrameStart)
	}
}

// keyFrameAfterDropInterval bounds the keyframes a publisher is asked for
// because the SFU dropped its frames: a stream that keeps exceeding the limits
// is repaired once a second, not on every drop.
const keyFrameAfterDropInterval = time.Second

// keyFrameAfterDropDue reports whether to ask the publisher for a keyframe
// now, after the SFU dropped a frame whole (the frame-rate gate or a full
// pacing queue). Every later frame builds on the dropped one, so receivers
// show nothing until a keyframe; left to them, that is their own timeout of
// about three seconds (B20 in docs/network-testing.md). A frame larger than
// the SFU buffers is not answered this way: the next keyframe would be too
// large again.
//
// The need stays pending while it must wait, for the once-a-second bound or
// for the shared request budget (allowKeyFrameRequest): a request that went
// out moments ago may have produced its keyframe before the drop.
func (pub *publication) keyFrameAfterDropDue(now time.Time) bool {
	if !pub.keyFrameAfterDrop.Load() {
		return false
	}
	last := pub.lastDropKeyFrameRequest.Load()
	if last != 0 && now.UnixNano()-last < int64(keyFrameAfterDropInterval) {
		return false
	}
	if !pub.allowKeyFrameRequest(now) {
		return false
	}
	pub.lastDropKeyFrameRequest.Store(now.UnixNano())
	pub.keyFrameAfterDrop.Store(false)
	return true
}
