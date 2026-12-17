package media

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"SlowMeet/internal/metrics"
	"SlowMeet/internal/tickgrid"
	"SlowMeet/internal/webrtc"
	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

type Offerer func() error

type SourceRole string

const (
	SourceRoleAudio  SourceRole = "audio"
	SourceRoleCamera SourceRole = "camera"
	SourceRoleScreen SourceRole = "screen"
)

// Limits are hard server-side caps for published RTP streams. A zero value
// disables shaping for that media kind.
type Limits struct {
	MaxAudioBitrate int
	MaxVideoBitrate int
	MaxVideoFPS     int
}

type publication struct {
	// videoDrops counts video this publication could not pass on. Nil in
	// tests that build a publication by hand.
	videoDrops *metrics.VideoDrops

	key      string
	sourceID string
	role     SourceRole
	layer    string
	trackID  string
	streamID string
	codec    pion.RTPCodecCapability
	// keyFrameKind caches keyFrameCodecOf(codec.MimeType); see startsKeyFrame.
	keyFrameKind keyFrameCodec
	// codecName is the configuration name of a video publication's codec
	// (video_codecs.go), empty for audio. payloadType is the ingress payload
	// type that codec was read from; it changes when the publisher's browser
	// switches codec on the same track.
	codecName   string
	payloadType uint8
	remote      *pion.TrackRemote
	source      *webrtc.Peer
	tracks      map[string]*publicationTarget
	senders     map[string]*pion.RTPSender
	limiter     *bitrateLimiter
	// lastPacketAt is when a packet last arrived (audio) or a packet of a
	// new video frame last arrived (noteVideoPacket). Camera layer selection
	// reads it (hasRecentPacket).
	lastPacketAt atomic.Int64
	// recovering is set when a video layer resumes after a gap longer than
	// cameraLayerStallWindow; frameRunStart is when that resumed run of
	// frames began. Until the run has lasted the layer's recover window
	// (recoverWindowDuration), the layer is not live (hasRecentPacket). Both are
	// written by
	// noteVideoPacket before lastPacketAt, so a reader that sees the new
	// lastPacketAt sees them too.
	recovering    atomic.Bool
	frameRunStart atomic.Int64
	// recoverWindow is the recover window (nanoseconds) the layer's next
	// resumed run must last; 0 means cameraLayerRecoverWindow. It doubles while
	// the layer keeps flapping (settleRecoverWindow). Written by noteVideoPacket
	// before frameRunStart, so a reader that sees the new run sees its window.
	recoverWindow atomic.Int64
	paused        atomic.Bool
	// newestTimestamp is the newest RTP timestamp of this video
	// publication's packets. Only its read loop touches it (noteVideoPacket).
	newestTimestamp    uint32
	hasNewestTimestamp bool
	// lastKeyFrameRequest is when (Unix nanoseconds) a keyframe request last
	// reached this publication's publisher; see allowKeyFrameRequest.
	lastKeyFrameRequest atomic.Int64
	// keyFrameAfterDrop is set when the SFU dropped one of this publication's
	// frames whole: no receiver can continue the picture until a keyframe.
	// lastDropKeyFrameRequest is when the SFU last asked for one for that
	// reason; see keyFrameAfterDropDue.
	keyFrameAfterDrop       atomic.Bool
	lastDropKeyFrameRequest atomic.Int64
	// lastKeyFrameStart is when the first packet of this publication's latest
	// keyframe arrived (startsVideoKeyFrame), in Unix nanoseconds. It is 0
	// again once the pacer found no receiver to pass that keyframe on to
	// (keyFrameWentToNobody). For a keyframe whose first packet came late
	// it is when the first piece of the keyframe was queued
	// (passOnLatePacket).
	lastKeyFrameStart atomic.Int64
	// keyFrameTimestamp is that keyframe's RTP timestamp (keyFrameStamp).
	keyFrameTimestamp atomic.Uint64
	// lastKeyFrameForward is when the pacer last took a keyframe to pass on
	// to this publication's receivers, in Unix nanoseconds
	// (keyFrameForwarded).
	lastKeyFrameForward atomic.Int64
	// lastKeyFrameSent is when the pacer finished passing a keyframe on.
	lastKeyFrameSent atomic.Int64
	// forwardLoss measures the publisher's packets the SFU did not forward
	// (forward_loss.go).
	forwardLoss forwardLoss
	// forwardJitter measures the jitter of what the SFU forwards
	// (forward_jitter.go).
	forwardJitter forwardJitter

	// layerKeys caches the publication key of every camera simulcast quality
	// for this source so the per-packet layer selection never builds strings.
	// It is only populated for camera publications.
	layerKeys [len(cameraLayersByQuality)]string
	// readBuf is the ingress read buffer reused by the publication's single
	// forwarding goroutine; packets must copy their payload out of it before
	// escaping the read loop.
	readBuf []byte
	// stopRTXWake removes the waker wakeOnRTX set on the publisher's peer;
	// nil until it is set. Only the video read loop touches it.
	stopRTXWake func()
	// framePackets recycles the packet slices of forwarded video frames. The
	// ingress goroutine takes from it and the pacer returns to it.
	framePackets framePacketPool
	// targetScratch reuses a single fan-out buffer per publication;
	// forwardPacket for a publication always runs on its single forwarding
	// goroutine (the read loop for audio, the pacer for video).
	targetScratch []*publicationTarget

	// stopped is closed when the publication is torn down while its publisher
	// stays connected; forwardDone is closed by the forwarding goroutine when
	// it has exited for any reason.
	stopped     chan struct{}
	stopOnce    sync.Once
	forwardDone chan struct{}
	// readStopped is set when the publication's ingress read ended (its
	// forwarding goroutine reported the stop), so a kept publication can be
	// told apart from a live one when its publisher resumes.
	readStopped atomic.Bool
	// expiry is the pending timer that removes a kept publication unless its
	// publisher re-publishes; guarded by r.mu. Re-arming stops the previous one.
	expiry *time.Timer
}

// keptPublicationResumeTimeout bounds how long a publication kept for a
// resume (keepStoppedPublicationLocked) waits for the resumed publisher to
// re-publish the same key. A resumed browser re-publishes within seconds; one
// that never does (its camera or screen share ended during the outage) would
// otherwise leave receivers subscribed to a dead track until it leaves.
const keptPublicationResumeTimeout = 30 * time.Second

// publicationTarget is one receiver's negotiated egress track for a
// publication. Forwarded packets are handed to the target's writer goroutine
// through a depth-bounded mailbox, so a slow receiver's egress can never
// block the publisher's read loop or delay the other receivers; overflowing
// drops the packet and the receiver recovers via RTCP feedback.
type publicationTarget struct {
	track *egressTrack
	// egress rewrites the publisher's header extensions for this receiver
	// (egress_extensions.go); nil for targets built without a peer (tests).
	egress *egressHeaderExtensions
	// transceiver is the receiver transceiver that owned the target's sender
	// when the target was built (setEgress); nil if that lookup missed. It is
	// set before the target is published and never changes, so code under
	// r.mu reads it instead of calling GetTransceivers, which takes the
	// receiver connection's pc.mu: CreateOffer holds that lock for its whole
	// SDP build, and every audio packet and video frame in the room waits
	// while r.mu is write-held.
	transceiver *pion.RTPTransceiver
	pending     chan *rtp.Packet
	audio       *audioMailbox
	done        chan struct{}
	videoLosses atomic.Pointer[targetVideoLosses]
	// lastRelayedKeyFrameRequest is when (Unix nanoseconds) a keyframe request
	// from this receiver was last relayed to the publisher; see
	// allowRelayedKeyFrameRequest. It lives on the target, one per receiver and
	// publication, so it goes away with the receiver's track.
	lastRelayedKeyFrameRequest atomic.Int64
	// lastSentLayer tracks the camera layer most recently forwarded to this
	// receiver by the owning publication, so a receiver that starts receiving
	// the layer mid-GOP triggers a keyframe request. Written only by the
	// publication's single forwarding goroutine.
	lastSentLayer string
	// needsNegotiationKeyFrame is set when this target's sender is new to its
	// receiver: created by applyTrackOps, or moved onto a new publication by
	// migrateTargetsLocked. Packets sent before the receiver's answer are lost,
	// so the next completed negotiation of the receiver asks the publisher for
	// a keyframe (requestVideoKeyFrame), which clears the flag.
	needsNegotiationKeyFrame atomic.Bool
	stopOnce                 sync.Once
	// lastAudio is the sequence number (high 32 bits) and timestamp (low 32
	// bits) of the last audio packet written, valid once hasLastAudio is set.
	// A publication swap reads it to continue the receiver's stream.
	lastAudio    atomic.Uint64
	hasLastAudio atomic.Bool
	// lastAudioAt is when (Unix nanoseconds) that packet was written. A swap
	// reads it to size the timestamp step across the gap (audioRebase.gapTicks).
	lastAudioAt atomic.Int64
	// audioRebase is set on a target that took over a receiver's sender in a
	// publication swap; written only by the target's writer goroutine.
	audioRebase *audioRebase
	// lastVideo, hasLastVideo and lastVideoAt are lastAudio, hasLastAudio and
	// lastAudioAt for video: the newest video packet written (the highest
	// sequence number; the pacer also writes late packets and repairs, which
	// are older). A swap continues the receiver's stream after it.
	lastVideo    atomic.Uint64
	hasLastVideo atomic.Bool
	lastVideoAt  atomic.Int64
	// videoRebase is audioRebase for video. It is set before the target's
	// writer starts and before the feedback route names the target, and the
	// pointer never changes after that.
	videoRebase *videoRebase
}

// audioRebase keeps one receiver's audio stream continuous across a
// publication swap. The receiver's sender (and its SSRC) stays the same while
// the source becomes the resumed publisher, whose RTP sequence numbers and
// timestamps start somewhere unrelated; on an unchanged SSRC a browser's audio
// receiver can read that jump as old or duplicate packets and drop them, so
// the resumed participant goes silent for the room (B11 in
// docs/network-testing.md). Video is rebased the same way (videoRebase).
type audioRebase struct {
	// predecessor is the target this one replaced. Its last packet is read
	// when the first packet of the new source arrives, after the swap stopped
	// the predecessor's writer, so a packet it was still flushing is counted.
	// It is atomic because a later swap's target walks through this one
	// (lastAudioSource) while this target's writer may still be flushing a
	// packet and clearing the link.
	//
	// A target that never writes keeps its link, so each swap while it is
	// idle adds one target to the chain the receiver's next writing target
	// reads through; they are freed when a target of the chain writes or the
	// receiver leaves. Audio targets write almost at once; a video target of
	// an unselected simulcast layer can stay idle for a session, so the chain
	// grows by one per swap per idle layer. Linking past an idle predecessor
	// at the swap would bound it, but that predecessor's writer may still be
	// flushing a packet the receiver gets, so it is not skipped.
	predecessor     atomic.Pointer[publicationTarget]
	clockRate       uint32
	started         bool
	sequenceOffset  uint16
	timestampOffset uint32
	// scratch holds the rewritten packet apply returns; it is reused by the
	// next call, like egressHeaderExtensions.out.
	scratch rtp.Packet
}

// audioRebaseFrameTicks is the minimum timestamp step between the last packet
// before a swap and the first one after it: one 20 ms Opus frame at 48 kHz.
// A longer wall-clock gap advances the timestamp by its real length instead
// (gapTicks), so the receiver's jitter buffer does not see seconds of audio
// compressed into 20 ms.
const audioRebaseFrameTicks = 960

// audioRebaseClockRate is the RTP clock of the audio codec this server
// forwards (Opus) when the rebase does not know the track's own rate.
const audioRebaseClockRate = 48000

// lastAudioSource returns the target whose last audio packet the receiver's
// stream continues from. That is the predecessor, or, when the predecessor
// never wrote audio, the target it replaced: the receiver never saw a target
// that wrote nothing, so a swap in between must not reset the stream. A target
// drops its link once it has written audio (writeAudio).
func (rebase *audioRebase) lastAudioSource() *publicationTarget {
	source := rebase.predecessor.Load()
	for source != nil && !source.hasLastAudio.Load() {
		if source.audioRebase == nil {
			return nil
		}
		next := source.audioRebase.predecessor.Load()
		if next == nil {
			// The link is set at the swap and cleared only after the target
			// recorded its first write, so it wrote meanwhile.
			return source
		}
		source = next
	}
	return source
}

func newAudioRebase(predecessor *publicationTarget, clockRate uint32) *audioRebase {
	rebase := &audioRebase{clockRate: clockRate}
	rebase.predecessor.Store(predecessor)
	return rebase
}

func (rebase *audioRebase) apply(packet *rtp.Packet) *rtp.Packet {
	if !rebase.started {
		rebase.started = true
		if source := rebase.lastAudioSource(); source != nil {
			last := source.lastAudio.Load()
			rebase.sequenceOffset = uint16(last>>32) + 1 - packet.SequenceNumber
			ticks := rebase.gapTicks(source.lastAudioAt.Load(), time.Now())
			rebase.timestampOffset = uint32(last) + ticks - packet.Timestamp
		}
	}
	// The packet is shared by every target of the publication: rewrite a copy.
	// The copy is reused by the next call (only the target's writer calls
	// apply, and WriteRTP copies the packet before returning).
	rebase.scratch = *packet
	rebase.scratch.SequenceNumber += rebase.sequenceOffset
	rebase.scratch.Timestamp += rebase.timestampOffset
	return &rebase.scratch
}

// gapTicks returns the RTP timestamp step from the predecessor's last packet,
// written at lastAt (Unix nanoseconds, 0 when unknown), to a packet arriving
// at now: the wall-clock gap at the codec clock rate, and never less than
// audioRebaseFrameTicks. The step is modular like RTP timestamps.
func (rebase *audioRebase) gapTicks(lastAt int64, now time.Time) uint32 {
	return rebaseGapTicks(lastAt, now, rebase.clockRate, audioRebaseClockRate, audioRebaseFrameTicks)
}

// rebaseGapTicks is the timestamp step of a swap: the wall-clock gap from
// lastAt (Unix nanoseconds, 0 when unknown) to now at clockRate (defaultRate
// when 0), and never less than floor.
func rebaseGapTicks(lastAt int64, now time.Time, clockRate, defaultRate, floor uint32) uint32 {
	if lastAt == 0 {
		return floor
	}
	elapsed := now.UnixNano() - lastAt
	if elapsed <= 0 {
		return floor
	}
	rate := uint64(clockRate)
	if rate == 0 {
		rate = uint64(defaultRate)
	}
	gap := uint64(elapsed) * rate / uint64(time.Second)
	if gap > uint64(floor) {
		return uint32(gap)
	}
	return floor
}

// writeAudio writes one audio packet to the receiver, continuing its stream
// across a publication swap, and records what was sent for the next swap.
func (t *publicationTarget) writeAudio(packet *rtp.Packet) error {
	if t.audioRebase != nil {
		packet = t.audioRebase.apply(packet)
	}
	packet = t.egress.packet(packet)
	if err := t.track.WriteRTP(packet); err != nil {
		return err
	}
	t.lastAudio.Store(uint64(packet.SequenceNumber)<<32 | uint64(packet.Timestamp))
	t.lastAudioAt.Store(time.Now().UnixNano())
	if !t.hasLastAudio.Load() {
		t.hasLastAudio.Store(true)
		// From here on the receiver's stream continues from this target, so
		// the link to the targets it replaced is no longer needed.
		if t.audioRebase != nil {
			t.audioRebase.predecessor.Store(nil)
		}
	}
	return nil
}

// continueAudioFrom makes t continue predecessor's audio stream to the same
// receiver. Called in a publication swap before t's writer starts. clockRate
// is the RTP clock of the audio track (0 for the Opus default).
func (t *publicationTarget) continueAudioFrom(predecessor *publicationTarget, clockRate uint32) {
	if t.audio == nil || predecessor == nil {
		return
	}
	t.audioRebase = newAudioRebase(predecessor, clockRate)
}

// videoRebase keeps one receiver's video stream continuous across a
// publication swap, as audioRebase does for audio. ReplaceTrack keeps the
// sender, its SSRC and its interceptor binding: pion binds a sender's
// interceptors only in Send and unbinds them only in Stop (rtpsender.go:371,
// :400 in webrtc v4.2.30), and the new track rewrites nothing but the SSRC and
// payload type (track_local_static.go:207-208). So the NACK responder's packet
// buffer and the sender report's RTP anchor carry on from the old source. When
// the new source's sequence numbers land behind the old highest one (about
// half of all swaps), the buffer stores them but never advances
// (rtpbuffer.go:40-71 in interceptor v0.1.53) and answers no NACK for them
// (Get, rtpbuffer.go:86-93) until the new numbers pass the old highest, up to
// 32767 packets later; the sender report keeps the old anchor just as long,
// because it moves only on in-order packets (report/sender_stream.go:43).
// Continuing the receiver's numbering, past a one-number gap that keeps the
// new encoder's frames from chaining onto the old one's
// (videoRebaseSequenceStep), keeps both working.
//
// A packet of the new source behind the first one the target wrote is
// dropped, not written (apply), while one can still arrive late
// (videoLateWindow). Rewritten, the one right behind it would
// fill the gap and chain the new encoder's frame onto the old one's after
// all, and those further behind would repeat numbers the old source already
// used. Such packets do reach a target after its first one: late packets
// and resends the pacer gives every receiver of the layer
// (passOnLatePacket, passOnMissingFrame), and repairs of mailbox drops. A
// target's first packet is the first of whatever frame the pacer hands it
// next, which need not be a keyframe or a whole frame (a frame goes out
// without its late first packet), so a dropped packet can belong to the
// first frame. That frame then cannot be decoded. A delta frame could not
// be anyway: it references frames of the new encoder the receiver never
// got. Only a keyframe whose first packet came late is lost: the receiver
// waits for the next one, which it asks for, as the swap
// (requestReplacementKeyFrame) and a layer start already did. Keeping that
// one packet would take the codec's keyframe check in the writer, and it
// would still fill the gap.
//
// The receiver's NACKs then name the continued numbers; relayRTCP maps them
// back with sourceSequences before it looks them up in the mailbox-loss
// records (target_video_loss.go, which stay in the publisher's numbering)
// and relays them to the publisher, except those that map behind the first
// packet, which the target would drop. A publisher's resend that repairs a
// mailbox drop goes through the target's writer like any other packet, so it
// is rewritten too.
type videoRebase struct {
	// predecessor is audioRebase.predecessor for video.
	predecessor     atomic.Pointer[publicationTarget]
	clockRate       uint32
	started         bool
	sequenceOffset  uint16
	timestampOffset uint32
	// first is the source sequence number of the first packet rewritten.
	// While guarded, packets behind it are dropped: set when the stream
	// continues a predecessor's, cleared once the source is
	// videoRebaseGuardSpan packets past first or the target has written
	// nothing for videoLateWindow (lastWriteAt), whichever comes first.
	first   uint16
	guarded bool
	// lastWriteAt is the lossClock of the target's last write while guarded:
	// of the first packet's rewrite, stored before the state that first
	// publishes it, then of each packet written (wrote). A dropped packet is
	// not a write.
	lastWriteAt atomic.Int64
	// state is sequenceOffset, first and guarded for relayRTCP's goroutine,
	// with videoRebaseStarted set once the first packet was rewritten
	// (publish, sourceSequences).
	state atomic.Uint64
	// scratch is audioRebase.scratch for video.
	scratch rtp.Packet
}

const (
	// videoRebaseFrameTicks is the minimum timestamp step across a swap: one
	// frame at 30 fps on the 90 kHz video clock. A longer wall-clock gap
	// advances the timestamp by its real length, as for audio.
	videoRebaseFrameTicks = 3000
	videoRebaseClockRate  = 90000
	// videoRebaseStarted and videoRebaseGuarded are flags of
	// videoRebase.state, above the offset (bits 0-15) and first (16-31).
	videoRebaseStarted = 1 << 32
	videoRebaseGuarded = 1 << 33
	// videoRebaseGuardSpan is how far past its first packet a swapped
	// target's source may run before packets behind the first are written
	// again, unless an idle target ends the guard first (videoLateWindow).
	// Late packets are passed on only within videoRepairWindow of their
	// frame, a few thousand packets at most, so none can be behind the first
	// by then; past half the sequence space the modular comparison would
	// read the source's new packets as behind it.
	//
	// This is what ends a busy target's guard, so a busy target must write a
	// packet in [span, 2^15) past the first before its packets read as
	// behind it. Its writes are less than videoLateWindow apart, and to step
	// over the range its source would have to number 2^14 packets between
	// two of them, none of which the target gets: over 3000 packets a
	// second, about 30 Mbps of full packets, where the bitrate cap is 20
	// Mbps (the pacer's catch-up sends a backlog faster, but the publisher
	// numbered those packets at its own rate). A receiver that leaves the
	// layer and comes back within the window is the same case. Only a
	// publisher whose numbers jump, or one far over the cap, can do it; the
	// target then drops its packets for at most videoLateWindow, because a
	// dropped packet is not a write and an idle target's guard ends.
	//
	// The span alone does not bound the guard: a simulcast layer's target
	// gets no packets while its receiver is on another layer, and its
	// source's numbers run on meanwhile.
	videoRebaseGuardSpan = 1 << 14
	// videoRebaseSequenceStep is the step from the predecessor's newest
	// sequence number to the new source's first one: one number is left
	// out on purpose. The SFU strips the publisher's header extensions,
	// dependency descriptor included (egress_extensions.go), so a browser
	// finds the references of H.264 and AV1 frames by sequence number alone
	// (libwebrtc's RtpSeqNumOnlyRefFinder), and it chains a delta frame to
	// the previous frame when its first number follows that frame's last
	// one. The SFU forwards delta frames to a target before its first
	// keyframe (a layer start only requests one), so without the gap the new
	// encoder's delta frames would be decoded against the old encoder's
	// picture: corruption with no decode error and so no PLI, until the
	// keyframe. With the gap the browser holds them until a keyframe, as it
	// does after any loss, and a keyframe decodes at once. The gap stays
	// empty: the target never writes a packet behind its first one
	// (videoRebase.apply), and the one right behind it is the one that would
	// land there. The browser's NACK for the missing number finds nothing in
	// the NACK responder and maps to that packet, so relayRTCP does not relay
	// it even when the target's mailbox dropped it (keepResendable). The
	// responder's buffer takes a step of 2 as in order.
	videoRebaseSequenceStep = 2
)

// videoLateWindow is how long a target must have written nothing before a
// packet that seems behind the ones it wrote is taken for a new one: the
// source's numbers having run on while the target got none (a simulcast layer
// its receiver left and came back to). Every path that passes on an older
// packet does so within videoRepairWindow: a late packet or a resend of a
// missing frame within it of its frame going out (passOnLatePacket,
// passOnMissingFrame), and the repair of a mailbox drop, recorded no later
// than that, within it of the drop (targetVideoLoss). The pacer and the
// target's mailbox then hold it for no bounded time: the pacer's FIFO takes up
// to 64 frames of up to 512 packets and drains them at the publication's
// limit, at most twice that when it catches up, so a late packet queued
// behind a large keyframe at a low limit goes out many seconds later. So the
// window is not counted from the packet it is late for but from the target's
// last write: while a late packet waits in the pacer or the mailbox, the
// packets queued ahead of it are written to the target, which is busy, not
// idle. A target idle for the window is one whose receiver was off the layer,
// and the pacer gave it nothing meanwhile, late packets included.
const videoLateWindow = 2*videoRepairWindow + time.Second

// lastVideoSource is lastAudioSource for video.
func (rebase *videoRebase) lastVideoSource() *publicationTarget {
	source := rebase.predecessor.Load()
	for source != nil && !source.hasLastVideo.Load() {
		if source.videoRebase == nil {
			return nil
		}
		next := source.videoRebase.predecessor.Load()
		if next == nil {
			return source // it wrote meanwhile, as in lastAudioSource
		}
		source = next
	}
	return source
}

func newVideoRebase(predecessor *publicationTarget, clockRate uint32) *videoRebase {
	rebase := &videoRebase{clockRate: clockRate}
	rebase.predecessor.Store(predecessor)
	return rebase
}

// apply returns the packet rewritten for the receiver, or nil for a packet
// behind the first one rewritten, which must not be written (videoRebase).
func (rebase *videoRebase) apply(packet *rtp.Packet) *rtp.Packet {
	if !rebase.started {
		rebase.started = true
		rebase.first = packet.SequenceNumber
		rebase.lastWriteAt.Store(lossClock(time.Now()))
		if source := rebase.lastVideoSource(); source != nil {
			last := source.lastVideo.Load()
			rebase.sequenceOffset = uint16(last>>32) + videoRebaseSequenceStep - packet.SequenceNumber
			ticks := rebaseGapTicks(source.lastVideoAt.Load(), time.Now(),
				rebase.clockRate, videoRebaseClockRate, videoRebaseFrameTicks)
			rebase.timestampOffset = uint32(last) + ticks - packet.Timestamp
			// Only a continued stream has a gap and old numbers to keep
			// clear; with no predecessor stream the receiver has nothing on
			// this SSRC, and late packets of its first frame are written.
			rebase.guarded = true
		}
		rebase.publish()
	} else if rebase.guarded {
		switch ahead := packet.SequenceNumber - rebase.first; {
		case ahead >= 1<<15:
			// Behind the first only while a late packet can still arrive,
			// which is while the target writes: once it has written
			// nothing for videoLateWindow, the source ran on while it got
			// nothing, and this is a new packet. The clock is read here
			// only for a packet that seems behind; wrote reads it after
			// the write, where writeVideo already does.
			if lossClock(time.Now())-rebase.lastWriteAt.Load() < int64(videoLateWindow) {
				return nil
			}
			rebase.guarded = false
			rebase.publish()
		case ahead >= videoRebaseGuardSpan:
			rebase.guarded = false
			rebase.publish()
		}
	}
	// The packet is shared by every target of the publication: rewrite a
	// copy, reused like audioRebase.scratch.
	rebase.scratch = *packet
	rebase.scratch.SequenceNumber += rebase.sequenceOffset
	rebase.scratch.Timestamp += rebase.timestampOffset
	return &rebase.scratch
}

// wrote records that the target wrote a packet at now, which keeps the guard
// on (lastWriteAt). Once the guard is over nothing reads the time.
func (rebase *videoRebase) wrote(now time.Time) {
	if rebase.guarded {
		rebase.lastWriteAt.Store(lossClock(now))
	}
}

// publish stores the rebase's numbering for relayRTCP (sourceSequences).
func (rebase *videoRebase) publish() {
	state := videoRebaseStarted | uint64(rebase.first)<<16 | uint64(rebase.sequenceOffset)
	if rebase.guarded {
		state |= videoRebaseGuarded
	}
	rebase.state.Store(state)
}

// sourceSequenceMap maps a receiver's video sequence numbers back to its
// publisher's.
type sourceSequenceMap struct {
	// offset is what the target adds to the publisher's numbers.
	offset uint16
	// first is the publisher's number of the first packet the target wrote.
	// While guarded the target writes no packet behind it (videoRebase).
	first   uint16
	guarded bool
}

// source returns the publisher's number for the receiver's sequence, and
// false when it names a packet the target never writes.
func (m sourceSequenceMap) source(sequence uint16) (uint16, bool) {
	source := sequence - m.offset
	return source, !m.guarded || source-m.first < 1<<15
}

// sourceSequences returns how t's receiver numbering maps back to its
// publisher's at now, so the receiver's NACKs can be mapped back. It reports
// false while a swapped target has written nothing yet: the receiver's NACKs
// then name the predecessor's packets, which this publisher never sent. The
// guard ends by the same rule as in apply, once the target has written
// nothing for videoLateWindow, without waiting for its next packet.
func (t *publicationTarget) sourceSequences(now time.Time) (sourceSequenceMap, bool) {
	if t.videoRebase == nil {
		return sourceSequenceMap{}, true
	}
	state := t.videoRebase.state.Load()
	guarded := state&videoRebaseGuarded != 0 &&
		lossClock(now)-t.videoRebase.lastWriteAt.Load() < int64(videoLateWindow)
	return sourceSequenceMap{
		offset:  uint16(state),
		first:   uint16(state >> 16),
		guarded: guarded,
	}, state&videoRebaseStarted != 0
}

// writeVideo writes one video packet to the receiver, continuing its stream
// across a publication swap, and records the newest packet sent for the next
// swap.
func (t *publicationTarget) writeVideo(packet *rtp.Packet) error {
	if t.videoRebase != nil {
		if packet = t.videoRebase.apply(packet); packet == nil {
			return nil
		}
	}
	packet = t.egress.packet(packet)
	if err := t.track.WriteRTP(packet); err != nil {
		return err
	}
	written := time.Now()
	if t.videoRebase != nil {
		t.videoRebase.wrote(written)
	}
	now := written.UnixNano()
	if t.hasLastVideo.Load() && now-t.lastVideoAt.Load() < int64(videoLateWindow) {
		// Late packets and repairs are older than what was already sent; a
		// swap must continue after the newest one, or its first numbers would
		// repeat ones the receiver already has. Past videoLateWindow no
		// older packet can come, and a packet that seems behind the newest
		// is the source's numbers having run on while the target got none:
		// it is the newest.
		newest := uint16(t.lastVideo.Load() >> 32)
		if ahead := packet.SequenceNumber - newest; ahead == 0 || ahead >= 1<<15 {
			return nil
		}
	}
	t.lastVideo.Store(uint64(packet.SequenceNumber)<<32 | uint64(packet.Timestamp))
	t.lastVideoAt.Store(now)
	if !t.hasLastVideo.Load() {
		t.hasLastVideo.Store(true)
		if t.videoRebase != nil {
			t.videoRebase.predecessor.Store(nil)
		}
	}
	return nil
}

// continueVideoFrom is continueAudioFrom for video.
func (t *publicationTarget) continueVideoFrom(predecessor *publicationTarget, clockRate uint32) {
	if t.audio != nil || predecessor == nil {
		return
	}
	t.videoRebase = newVideoRebase(predecessor, clockRate)
}

const (
	targetAudioQueueDepth = 4 // ~80ms of 20ms Opus frames
	// targetVideoQueueDepth is a receiver's video mailbox. The pacer hands a
	// frame's packets over back to back while its token bucket allows (31
	// full packets at the 3 Mbps default), far faster than the receiver's
	// writer can encrypt and send them, so the mailbox must hold a whole
	// frame. At 24 packets every frame above about 28 KB lost its tail for
	// every receiver: a 720p or 1080p keyframe never arrived complete, the
	// receiver asked for another, and the stream stayed dark.
	targetVideoQueueDepth = maxFramePackets
	// receiveMTU matches pion's default receive MTU; every ingress packet is
	// read into a per-publication buffer of this size.
	receiveMTU = 1500
)

func targetQueueDepth(remote *pion.TrackRemote) int {
	if remote != nil && remote.Kind() == pion.RTPCodecTypeAudio {
		return targetAudioQueueDepth
	}
	return targetVideoQueueDepth
}

func newPublicationTarget(track *egressTrack, queueDepth int) *publicationTarget {
	return &publicationTarget{
		track:   track,
		pending: make(chan *rtp.Packet, queueDepth),
		done:    make(chan struct{}),
	}
}

// setEgress gives the target its egress rewriter and records the transceiver
// that rewriter found for the sender. The caller runs it before the target is
// published or its writer starts; after that only the writer touches egress,
// whose own transceiver it may fill in later, while t.transceiver stays as
// set here.
func (t *publicationTarget) setEgress(egress *egressHeaderExtensions) {
	t.egress = egress
	if egress != nil {
		t.transceiver = egress.transceiver
	}
}

// enqueue hands a packet to the target's writer without ever blocking. The
// packet is shared between all target writers on purpose: pion v4
// (track_local_static.go WriteRTP) copies the whole packet into pooled
// storage before rewriting its SSRC and payload type, so concurrent writers
// never mutate the caller's packet. The per-target copies made for egress
// (egressHeaderExtensions.packet, audioRebase.apply and videoRebase.apply)
// are reused by that target's next write for the same reason: WriteRTP keeps
// nothing after it returns. If the pinned pion version is upgraded, re-verify
// that behavior before removing the copy-once note below.
func (t *publicationTarget) enqueue(packet *rtp.Packet) bool {
	if t.audio != nil {
		return t.audio.enqueue(packet)
	}
	if len(t.pending) >= cap(t.pending) {
		// The receiver's mailbox is full because its egress is slow; drop the
		// packet. RTP receivers recover loss through NACK and PLI feedback.
		return false
	}
	select {
	case t.pending <- packet:
		return true
	default:
		return false
	}
}

func (t *publicationTarget) stop() {
	t.stopOnce.Do(func() {
		if t.done == nil {
			t.done = make(chan struct{})
		}
		close(t.done)
	})
}

// writePackets drains the mailbox until the target or its publication is
// removed. WriteRTP failures (receiver left, track removed) are dropped.
func (t *publicationTarget) writePackets(stopped <-chan struct{}) {
	if t.audio != nil {
		t.audio.writePackets(t.writeAudio, t.done, stopped)
		return
	}
	for {
		select {
		case <-t.done:
			return
		case <-stopped:
			return
		case packet := <-t.pending:
			_ = t.writeVideo(packet)
		}
	}
}

// stoppedChannel returns the publication's stop channel for target writers.
// Publications built outside Publish (tests) may have none, in which case
// target.stop remains the only exit path.
func (pub *publication) stoppedChannel() <-chan struct{} {
	if pub.stopped == nil {
		return nil
	}
	return pub.stopped
}

// removeTargetLocked deletes one receiver's sender and egress target and
// stops its writer goroutine. The caller must hold r.mu.
func (r *Router) removeTargetLocked(pub *publication, targetID string) {
	target := pub.tracks[targetID]
	sender := pub.senders[targetID]
	delete(pub.tracks, targetID)
	delete(pub.senders, targetID)
	if sender != nil {
		delete(r.senderFeedback, sender)
	}
	if target != nil {
		target.stop()
	}
}

// stop tears down a publication that is being removed. Setting a read
// deadline unblocks the forwarding goroutine if it is parked in ReadRTP on a
// publisher whose peer connection is still open.
func (pub *publication) stop() {
	pub.stopOnce.Do(func() {
		if pub.stopped == nil {
			// Publications constructed outside Publish (tests) have no stop
			// channel; closing a fresh one keeps stop idempotent and safe.
			pub.stopped = make(chan struct{})
		}
		close(pub.stopped)
		if pub.remote != nil {
			_ = pub.remote.SetReadDeadline(time.Now())
		}
	})
}

type videoKeyFrameRequestKey struct {
	receiverID     string
	publicationKey string
}

type videoKeyFrameRetry struct {
	publication *publication
	remaining   int
	startedAt   int64
	timer       *time.Timer
	onError     func(error)
}

const (
	videoKeyFrameRetryDelay = 250 * time.Millisecond
	// screenKeyFrameRetryDelay is the same for a shared screen. The repeats
	// stop once a keyframe has started to arrive (keyFrameComing). A
	// camera's does within 250 ms; a 1920x1080 screen's does not, least of
	// all right after a codec change, so all three requests went out, the
	// browser made three full keyframes in a second, and then encoded
	// nothing for about five more while it paid for them. The viewer saw
	// two frames in six seconds, and the page, taking the encoder for
	// starved, shrank the share to 1280x720 for good. With a second
	// between the requests one reaches the sender, the stall is about four
	// seconds and the share stays at full size (B34).
	screenKeyFrameRetryDelay  = time.Second
	videoKeyFrameRequestCount = 3
	maxVideoFrameBufferBytes  = 16 << 20
	// maxQueuedVideoFrames is how many complete frames wait for the pacer.
	// The queue fills only while the pacer is busy with a frame larger than
	// its burst: a 150 KB keyframe at the 3 Mbps default takes about 300 ms,
	// and the frames the publisher sends right behind it arrive meanwhile.
	// With room for 4, those were dropped, the picture could not continue
	// from its own keyframe, and the receiver froze until it asked for the
	// next one (B19 in docs/network-testing.md). 64 is one second at 60 fps.
	maxQueuedVideoFrames = 64
	// cameraLayerStallWindow is how long a simulcast layer may go without a
	// new frame before it stops counting as live. A layer of a slow camera
	// can pause for a few frame intervals without being stopped: 30 frame
	// intervals at 30 fps and about 5 at 5 fps. One second is safely above
	// those gaps, and short enough that a viewer on a layer whose publisher
	// stopped it does not sit on a blank tile for seconds.
	cameraLayerStallWindow = 1 * time.Second
	// cameraLayerRecoverWindow is how long a layer that went stale must keep
	// delivering frames, without a gap longer than cameraLayerStallWindow,
	// before it counts as live again while another layer is live. Each
	// switch between layers costs the receiver a keyframe request, so a layer
	// that resumes briefly must not pull the receiver back and forth. It does
	// not hold back a receiver with no live layer: then the resumed layer is
	// selected on its first frame (selectedCameraLayerLocked). A layer that
	// has never gone stale is live as soon as its first frame arrives.
	cameraLayerRecoverWindow = 2 * time.Second
	// cameraLayerRecoverMax caps the recover window a flapping layer backs off
	// to. Each flap that follows a recovery doubles the window from
	// cameraLayerRecoverWindow (2, 4, 8, 16, then this cap), so a layer that
	// keeps stopping and resuming stops pulling receivers back and forth every
	// few seconds.
	cameraLayerRecoverMax = 30 * time.Second
	// cameraLayerFlapWindow is how soon after recovering a layer that goes
	// stale again counts as a flap, doubling its recover window.
	cameraLayerFlapWindow = 10 * time.Second
	// cameraLayerStableWindow is how long a resumed run must stay live without a
	// gap longer than cameraLayerStallWindow before the layer's recover window
	// goes back to cameraLayerRecoverWindow.
	cameraLayerStableWindow = 30 * time.Second
	// cameraLayerFallbackWindow is how long a layer's last frame still counts
	// when no layer is live under the strict rule. A badly congested publisher
	// can send its only layer below 1 fps, and with the 1 s stall window the
	// receiver's tile would go blank between frames. Three seconds is the
	// window the router used before the stall and recover windows existed.
	cameraLayerFallbackWindow = 3 * time.Second
	// maxFramePackets bounds a buffered frame; a frame with more packets is
	// dropped whole. It must hold a keyframe at the highest bitrate cap: a
	// 1080p keyframe at the 3 Mbps default reaches ~150 KB, about 130 full
	// packets, and the old limit of 128 dropped exactly those, so receivers
	// kept asking for keyframes that never arrived (B3 in
	// docs/network-testing.md). 512 packets (~600 KB) leaves room for larger
	// keyframes while keeping the per-frame dedupe scan, insertion sort and
	// repair bitmaps (videoRepairFrame.seen) small.
	maxFramePackets            = 512
	initialFramePacketCapacity = 2
)

type Router struct {
	mu                    sync.RWMutex
	peers                 map[string]*webrtc.Peer
	offerers              map[string]Offerer
	pubs                  map[string]*publication
	videoSubscriptions    map[string]map[string]struct{}
	videoSubscriptionsSet map[string]bool
	cameraLayers          map[string]string
	// cameraLayerOverrides holds, per receiver, the layer it prefers for
	// individual camera sources (receiver ID to source ID to layer). It
	// replaces cameraLayers for those sources only.
	cameraLayerOverrides map[string]map[string]string
	videoKeyFrameRetries map[videoKeyFrameRequestKey]*videoKeyFrameRetry
	// senderFeedback holds where each relay goroutine sends a receiver's RTCP
	// feedback: the publisher peer and its ingress SSRC. Publication swaps
	// reuse the receiver's sender and replace the route in place, so the
	// long-lived relay goroutine always targets the current source — the
	// resumed publisher, not the peer it superseded (B7).
	senderFeedback map[*pion.RTPSender]*atomic.Pointer[feedbackRoute]
	// heldSources are publishers inside their reconnect grace window: their
	// publications outlive the end of their media (see keepStoppedPublication).
	heldSources map[string]struct{}
	// keptPublicationTimeout is keptPublicationResumeTimeout; a field so tests
	// can shorten it.
	keptPublicationTimeout time.Duration
	// receiverVideoCodecs is the video codecs each receiver's browser supports
	// and allowedVideoCodecs the ones the server allows (video_codecs.go). A
	// receiver without an entry, or a nil allowed set, is not filtered.
	receiverVideoCodecs map[string]map[string]struct{}
	allowedVideoCodecs  map[string]struct{}
	limits              Limits
	audioDrops          metrics.AudioDrops
	rtcpRelay           metrics.RTCPRelay
	// videoCodecSwitches counts publications replaced because their publisher
	// changed codec (VideoCodecs).
	videoCodecSwitches atomic.Uint64
	videoDrops         metrics.VideoDrops
	// audioLossHintAt is when (Unix nanoseconds) RefreshAudioLossHints last
	// ran (audio_loss_hint.go); downlinkLoss replaces the receivers'
	// download measurement in tests.
	audioLossHintAt atomic.Int64
	downlinkLoss    func(*webrtc.Peer) (loss10 int, ok bool)
	// downlinkOverloaded replaces the receivers' overload verdict in tests
	// (viewer_overload.go).
	downlinkOverloaded func(*webrtc.Peer) (overloaded, ok bool)
}

func NewRouter(config ...Limits) *Router {
	var limits Limits
	if len(config) > 0 {
		limits = config[0]
	}
	return &Router{
		peers:                  make(map[string]*webrtc.Peer),
		offerers:               make(map[string]Offerer),
		pubs:                   make(map[string]*publication),
		videoSubscriptions:     make(map[string]map[string]struct{}),
		videoSubscriptionsSet:  make(map[string]bool),
		cameraLayers:           make(map[string]string),
		cameraLayerOverrides:   make(map[string]map[string]string),
		videoKeyFrameRetries:   make(map[videoKeyFrameRequestKey]*videoKeyFrameRetry),
		senderFeedback:         make(map[*pion.RTPSender]*atomic.Pointer[feedbackRoute]),
		heldSources:            make(map[string]struct{}),
		keptPublicationTimeout: keptPublicationResumeTimeout,
		limits:                 limits,
	}
}

// expireKeptPublicationLocked removes pub after keptPublicationTimeout unless
// the resumed publisher re-published its key (which replaces pub in r.pubs)
// or went back into a grace window (the next Register re-arms the expiry).
// The caller must hold r.mu.
func (r *Router) expireKeptPublicationLocked(pub *publication) {
	// Only the latest deadline counts: an earlier timer left running would
	// remove the publication before the resumed publisher had its full window.
	if pub.expiry != nil {
		pub.expiry.Stop()
	}
	// Stop does nothing once the timer has fired, so a callback that already
	// fired can still be waiting on r.mu here. It must not act for a deadline
	// that a later arming has replaced.
	var timer *time.Timer
	timer = time.AfterFunc(r.keptPublicationTimeout, func() {
		r.mu.RLock()
		_, held := r.heldSources[pub.sourceID]
		current := pub.expiry == timer && r.pubs[pub.key] == pub && !held &&
			r.peers[pub.sourceID] != pub.source
		r.mu.RUnlock()
		if !current {
			return
		}
		slog.Default().Info("media_publication_kept_expired",
			"source_id", pub.sourceID, "role", pub.role, "layer", pub.layer)
		r.removePublication(pub)
	})
	pub.expiry = timer
}

// HoldPublications keeps sourceID's publications registered when their media
// ends, until sourceID registers a new peer (a resume) or is unregistered (it
// left, or its grace window lapsed). The hub calls it when a participant
// enters its reconnect grace window.
func (r *Router) HoldPublications(sourceID string) {
	r.mu.Lock()
	r.heldSources[sourceID] = struct{}{}
	r.mu.Unlock()
}

// keepStoppedPublication reports whether a publication whose media ended must
// stay registered instead of being removed. It does while its publisher is in
// the reconnect grace window, and once the publisher has resumed onto a new
// peer. A browser closes its old peer connection when it reconnects, so every
// publication's media ends within seconds of the drop; removing them would
// detach every receiver's sender, and the resume would republish onto
// whichever free transceivers pion's AddTrack picks — a camera landing on the
// old screen's transceiver keeps the receiver's "|screen" track ID, and the
// browser client shows nothing (B9). Kept, each publication is replaced by
// the resumed one through migrateTargetsLocked: the same senders and
// transceivers, the same track IDs, and no renegotiation for the room. A
// publication whose publisher is still on the same peer ended for real and is
// removed. The caller must hold r.mu.
func (r *Router) keepStoppedPublicationLocked(pub *publication) bool {
	if _, held := r.heldSources[pub.sourceID]; held {
		return true
	}
	current := r.peers[pub.sourceID]
	return current != nil && pub.source != nil && current != pub.source
}

func (r *Router) AudioDrops() metrics.AudioDropSnapshot {
	return r.audioDrops.Snapshot()
}

// RTCPRelay reports the subscriber RTCP forwarded to publishers by type.
func (r *Router) RTCPRelay() metrics.RTCPRelaySnapshot {
	return r.rtcpRelay.Snapshot()
}

// VideoDrops reports the video the router did not pass on, by cause.
func (r *Router) VideoDrops() metrics.VideoDropSnapshot {
	return r.videoDrops.Snapshot()
}

func (r *Router) newTarget(track *egressTrack, pub *publication) *publicationTarget {
	target := newPublicationTarget(track, targetQueueDepth(pub.remote))
	if pub.remote != nil && pub.remote.Kind() == pion.RTPCodecTypeAudio {
		target.audio = newAudioMailbox(&r.audioDrops, time.Now)
	}
	return target
}

// SetLimits updates the hard server-side caps. Existing publications use the
// new limits immediately; new publications inherit them.
func (r *Router) SetLimits(limits Limits) {
	r.mu.Lock()
	r.limits = limits
	type limiterUpdate struct {
		limiter *bitrateLimiter
		kind    pion.RTPCodecType
	}
	updates := make([]limiterUpdate, 0, len(r.pubs))
	for _, pub := range r.pubs {
		if pub.limiter != nil && pub.remote != nil {
			updates = append(updates, limiterUpdate{limiter: pub.limiter, kind: pub.remote.Kind()})
		}
	}
	r.mu.Unlock()
	for _, update := range updates {
		// Existing publications are updated outside the router lock so the
		// forwarding path cannot deadlock while taking its limiter lock.
		update.limiter.setRate(rateForKind(update.kind, limits))
		if update.kind == pion.RTPCodecTypeVideo {
			update.limiter.setFPS(limits.MaxVideoFPS)
		}
	}
}

// pendingTrackOp is one pion egress operation decided under the router lock
// and applied after it is released: AddTrack allocates transceivers and takes
// pion-internal locks, and running it under r.mu stalls every media forward
// on the server for the duration of a join or leave.
type pendingTrackOp struct {
	subscribe bool
	pub       *publication
	targetID  string
	peer      *webrtc.Peer
	sender    *pion.RTPSender
}

func (r *Router) Register(id string, peer *webrtc.Peer, offerer Offerer) {
	var ops []pendingTrackOp
	offers := make(map[string]Offerer)
	r.mu.Lock()
	r.peers[id] = peer
	r.offerers[id] = offerer
	// From here on a stopped publication of the predecessor peer is kept by
	// the peer comparison in keepStoppedPublicationLocked.
	delete(r.heldSources, id)
	// A resumed client reclaims its participant ID with a brand-new peer
	// while the reconnect-grace path deliberately skips the superseded
	// client's teardown (publications are kept alive for the publication-swap
	// re-bind). Any target still registered under this ID therefore belongs
	// to the dead predecessor: left in place, queueSubscriptionLocked would
	// treat it as an existing subscription and suppress every re-subscription
	// for the rebuilt peer. Camera publications self-heal because the resume
	// churn replaces them; long-lived audio publications never swap, so the
	// rebuilt peer would otherwise receive zero audio for the rest of the
	// meeting while ICE stays connected.
	for _, pub := range r.pubs {
		if pub.sourceID == id && pub.source != peer && pub.readStopped.Load() {
			// Media that ended while the publisher was held is kept for this
			// resume; it must not outlive a resume that never re-publishes it.
			r.expireKeptPublicationLocked(pub)
		}
		if pub.tracks[id] != nil {
			r.removeTargetLocked(pub, id)
		}
		if r.shouldSubscribeLocked(pub, id) && r.queueSubscriptionLocked(pub, id, &ops) && offerer != nil {
			offers[id] = offerer
		}
	}
	r.mu.Unlock()
	r.applyTrackOps(ops)
	dispatchOffers(offers)
}

func (r *Router) Unregister(id string) {
	offers := make(map[string]Offerer)
	var ops []pendingTrackOp
	r.mu.Lock()
	r.cancelVideoKeyFrameRetriesForReceiverLocked(id)
	delete(r.peers, id)
	delete(r.offerers, id)
	delete(r.heldSources, id)
	delete(r.videoSubscriptions, id)
	delete(r.videoSubscriptionsSet, id)
	delete(r.receiverVideoCodecs, id)
	delete(r.cameraLayers, id)
	delete(r.cameraLayerOverrides, id)
	for _, subscriptions := range r.videoSubscriptions {
		delete(subscriptions, id)
	}
	for key, pub := range r.pubs {
		if pub.sourceID == id {
			r.removePublicationLocked(pub, offers, &ops)
			delete(r.pubs, key)
			continue
		}
		r.removeTargetLocked(pub, id)
		r.cancelVideoKeyFramePublisherRetryWithoutSubscribersLocked(pub)
	}
	r.mu.Unlock()
	r.applyTrackOps(ops)
	dispatchOffers(offers)
}

// Publish accepts the role-aware form (sourceID, role, source, remote[, layer]).
// The legacy (sourceID, source, remote) form remains supported for older callers.
func (r *Router) Publish(sourceID string, roleOrSource interface{}, args ...interface{}) {
	var role SourceRole
	var source *webrtc.Peer
	var remote *pion.TrackRemote
	switch value := roleOrSource.(type) {
	case SourceRole:
		role = value
		if len(args) >= 2 {
			source, _ = args[0].(*webrtc.Peer)
			remote, _ = args[1].(*pion.TrackRemote)
		}
	case string:
		role = SourceRole(value)
		if len(args) >= 2 {
			source, _ = args[0].(*webrtc.Peer)
			remote, _ = args[1].(*pion.TrackRemote)
		}
	case *webrtc.Peer:
		source = value
		if len(args) >= 1 {
			remote, _ = args[0].(*pion.TrackRemote)
		}
		if remote != nil {
			role = roleForKind(remote.Kind())
		}
	}
	if source == nil || remote == nil {
		return
	}
	if role == "" {
		role = roleForKind(remote.Kind())
	}
	layer := ""
	if role == SourceRoleCamera && len(args) >= 3 {
		layer, _ = args[2].(string)
	}
	if role != SourceRoleCamera {
		layer = ""
	}
	key := publicationKey(sourceID, role, layer)
	trackID := sourceID + "|" + string(role)
	if layer != "" {
		trackID += "|" + layer
	}
	streamID := "slowmeet-" + sourceID + "-" + string(role)
	pub := &publication{
		key:          key,
		sourceID:     sourceID,
		role:         role,
		layer:        layer,
		trackID:      trackID,
		streamID:     streamID,
		codec:        remote.Codec().RTPCodecCapability,
		codecName:    videoCodecNameForTrack(remote),
		payloadType:  uint8(remote.PayloadType()),
		remote:       remote,
		source:       source,
		tracks:       make(map[string]*publicationTarget),
		senders:      make(map[string]*pion.RTPSender),
		readBuf:      make([]byte, receiveMTU),
		framePackets: make(framePacketPool, framePacketPoolSize),
		videoDrops:   &r.videoDrops,
		stopped:      make(chan struct{}),
		forwardDone:  make(chan struct{}),
	}
	if role == SourceRoleCamera {
		for rank, layer := range cameraLayersByQuality {
			pub.layerKeys[rank] = publicationKey(sourceID, SourceRoleCamera, layer)
		}
	}

	offers := make(map[string]Offerer)
	var ops []pendingTrackOp
	// migrated is the replacement whose receivers were moved onto it with
	// ReplaceTrack; it needs a keyframe without any negotiation.
	var migrated *publication
	r.mu.Lock()
	if registered := r.peers[sourceID]; registered != source {
		// The track belongs to a peer that is no longer this participant's
		// registered peer: it left (Unregister runs before the hub closes the
		// peer) or it resumed onto a new peer while the superseded one stays
		// open for supersededCloseDelay. Pion fires OnTrack only once the
		// first RTP packet of a track has been read (startReceiver's peek,
		// pion/webrtc v4.2.30 peerconnection.go:1749-1763, and simulcast RIDs
		// in handleIncomingSSRC, :2242) and runs the handler on a fresh
		// goroutine (:513-522), so the callback can land after either event.
		// Taking it would replace the registered peer's live publication
		// under the same key, and that peer's track never fires OnTrack again;
		// or it would publish a ghost for a participant who left, costing the
		// room two renegotiations before its read ends. Legitimate tracks
		// always pass: the hub registers the peer before any negotiation can
		// make it fire OnTrack.
		r.mu.Unlock()
		slog.Default().Debug("media_publish_stale_peer",
			"source_id", sourceID, "role", role, "layer", layer,
			"superseded", registered != nil)
		return
	}
	// The limiter is built from the limits under r.mu, as codec republishing
	// does, so a concurrent SetLimits either lands before this read or updates
	// the publication once it is in r.pubs.
	pub.limiter = newPublicationBitrateLimiter(remote.Kind(), rateForKind(remote.Kind(), r.limits))
	pub.limiter.setFPS(r.limits.MaxVideoFPS)
	if existing, exists := r.pubs[key]; exists && existing != pub {
		if existing.remote == remote {
			// The identical track re-fired; there is nothing to replace.
			r.mu.Unlock()
			return
		}
		// A fresh track arrived for an existing publication key (device swap,
		// screen re-share, or pion re-firing onTrack for a new SSRC). Replace
		// the stale publication so receivers stay on live media instead of a
		// track that may never produce packets again.
		slog.Default().Warn("media_publication_replaced_track",
			"source_id", sourceID,
			"role", role,
			"layer", layer,
			"track_id", trackID,
			"existing_ssrc", existing.remote.SSRC(),
			"new_ssrc", remote.SSRC(),
		)
		if sameCodecCapability(existing.codec, pub.codec) {
			// Reuse each receiver's already-negotiated sender with ReplaceTrack:
			// removing and re-adding tracks would leak one orphaned transceiver
			// per receiver per swap and force a full renegotiation each time.
			r.migrateTargetsLocked(existing, pub)
			migrated = pub
		}
		r.removePublicationLocked(existing, offers, &ops)
	}
	r.pubs[key] = pub
	r.warnIfVideoCodecNotAllowedLocked(pub)
	for id := range r.peers {
		if r.shouldSubscribeLocked(pub, id) && r.queueSubscriptionLocked(pub, id, &ops) {
			if offerer := r.offerers[id]; offerer != nil {
				offers[id] = offerer
			}
		}
	}
	r.mu.Unlock()
	r.applyTrackOps(ops)
	dispatchOffers(offers)
	if migrated != nil {
		r.requestReplacementKeyFrame(migrated)
	}

	go r.forward(pub)
}

// SetVideoSubscriptionsWithLayer replaces the visible camera sources and the
// receiver's preferred simulcast layer. Layer changes only affect packet
// forwarding; subscribed layer tracks are negotiated when the camera appears.
func (r *Router) SetVideoSubscriptionsWithLayer(receiverID string, cameraParticipantIDs []string, cameraLayer string) {
	r.SetVideoSubscriptionsWithOverrides(receiverID, cameraParticipantIDs, cameraLayer, nil)
}

// SetVideoSubscriptionsWithOverrides is SetVideoSubscriptionsWithLayer with
// per-source preferences: a camera listed in overrides is received on its own
// layer instead of cameraLayer. The overrides replace the previous ones, so
// nil clears them. Invalid layers and the receiver's own ID are ignored.
func (r *Router) SetVideoSubscriptionsWithOverrides(receiverID string, cameraParticipantIDs []string, cameraLayer string, overrides map[string]string) {
	desired := make(map[string]struct{}, len(cameraParticipantIDs))
	for _, participantID := range cameraParticipantIDs {
		if participantID != "" && participantID != receiverID {
			desired[participantID] = struct{}{}
		}
	}
	var layers map[string]string
	for sourceID, layer := range overrides {
		if sourceID == "" || sourceID == receiverID || !validCameraLayer(layer) {
			continue
		}
		if layers == nil {
			layers = make(map[string]string, len(overrides))
		}
		layers[sourceID] = layer
	}

	var offer Offerer
	var ops []pendingTrackOp
	changed := false
	r.mu.Lock()
	if !validCameraLayer(cameraLayer) {
		cameraLayer = "medium"
	}
	r.videoSubscriptions[receiverID] = desired
	r.videoSubscriptionsSet[receiverID] = true
	r.cameraLayers[receiverID] = cameraLayer
	if layers == nil {
		delete(r.cameraLayerOverrides, receiverID)
	} else {
		r.cameraLayerOverrides[receiverID] = layers
	}
	changed = r.reconcileReceiverLocked(receiverID, &ops)
	if changed {
		offer = r.offerers[receiverID]
	}
	r.mu.Unlock()
	r.applyTrackOps(ops)
	if offer != nil {
		_ = offer()
	}
}

func CameraLayerFromRID(rid string) string {
	if validCameraLayer(rid) {
		return rid
	}
	switch rid {
	case "q":
		return "low"
	case "h":
		return "medium"
	case "f":
		return "high"
	default:
		return ""
	}
}

func validCameraLayer(layer string) bool {
	return layer == "low" || layer == "medium" || layer == "high"
}

func publicationKey(sourceID string, role SourceRole, layer string) string {
	key := sourceID + "/" + string(role)
	if role == SourceRoleCamera && layer != "" {
		key += "/" + layer
	}
	return key
}

func (r *Router) shouldSubscribeLocked(pub *publication, receiverID string) bool {
	if pub.sourceID == receiverID {
		return false
	}
	if !r.videoCodecUsableLocked(pub, receiverID) {
		return false
	}
	if pub.role != SourceRoleCamera || !r.videoSubscriptionsSet[receiverID] {
		return true
	}
	_, subscribed := r.videoSubscriptions[receiverID][pub.sourceID]
	return subscribed
}

func roleForKind(kind pion.RTPCodecType) SourceRole {
	if kind == pion.RTPCodecTypeAudio {
		return SourceRoleAudio
	}
	return SourceRoleCamera
}

func (r *Router) Unpublish(sourceID string, role SourceRole) {
	offers := make(map[string]Offerer)
	var ops []pendingTrackOp
	r.mu.Lock()
	for key, pub := range r.pubs {
		if pub.sourceID != sourceID || pub.role != role {
			continue
		}
		r.removePublicationLocked(pub, offers, &ops)
		delete(r.pubs, key)
	}
	r.mu.Unlock()
	r.applyTrackOps(ops)
	dispatchOffers(offers)
}

// SetPublicationActive pauses or resumes forwarding for an existing source
// without removing its negotiated receiver tracks. Screen-share senders may
// replace their local track with nil while stopped, then reuse the same sender
// and remote track when sharing resumes.
func (r *Router) SetPublicationActive(sourceID string, role SourceRole, active bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, pub := range r.pubs {
		if pub.sourceID == sourceID && pub.role == role {
			pub.paused.Store(!active)
		}
	}
}

// RequestVideoKeyFrame asks the camera and screen publishers whose senders to
// receiverID are new since its last completed negotiation (flagged by
// needsNegotiationKeyFrame) for a fresh frame, after negotiation signaling.
// Senders that already existed keep their decoder state and are not asked.
// It retries a bounded number of times and cancels retries when either peer
// or the publication is removed. onError is optional and reports RTCP write
// failures from the initial request or a retry.
func (r *Router) RequestVideoKeyFrame(receiverID string, onError ...func(error)) {
	var reportError func(error)
	if len(onError) > 0 {
		reportError = onError[0]
	}
	r.requestVideoKeyFrame(receiverID, reportError, false)
}

// RequestVideoKeyFrameAfterRestart asks every selected camera and screen
// publisher for a fresh frame for receiverID, as RequestVideoKeyFrame does
// for new senders. An ICE restart that is not a pure relay rotation may have
// lost packets on every sender, so it needs all of them.
func (r *Router) RequestVideoKeyFrameAfterRestart(receiverID string, onError ...func(error)) {
	var reportError func(error)
	if len(onError) > 0 {
		reportError = onError[0]
	}
	r.requestVideoKeyFrame(receiverID, reportError, true)
}

// RequestVideoKeyFrameForPublisher asks each active camera or screen
// publication from sourceID to produce a fresh keyframe for its subscribers.
func (r *Router) RequestVideoKeyFrameForPublisher(sourceID string, onError ...func(error)) {
	var reportError func(error)
	if len(onError) > 0 {
		reportError = onError[0]
	}
	if sourceID == "" {
		return
	}

	var requests []*videoKeyFrameRetry
	r.mu.Lock()
	now := time.Now()
	for _, pub := range r.pubs {
		if pub.sourceID != sourceID || (pub.role != SourceRoleCamera && pub.role != SourceRoleScreen) ||
			pub.source == nil || pub.remote == nil || pub.paused.Load() {
			continue
		}
		// Every simulcast layer holds a sender for each receiver, so the
		// sender check alone asks all three layers. Only a layer some receiver
		// is currently selected on needs a keyframe.
		if pub.layer != "" {
			if !r.hasSelectedCameraLayerSubscriberLocked(pub, now) {
				continue
			}
		} else if !hasVideoKeyFrameSubscriber(pub) {
			continue
		}
		if request := r.scheduleVideoKeyFrameRetryLocked(pub, "", reportError); request != nil {
			requests = append(requests, request)
		}
	}
	r.mu.Unlock()

	for _, request := range requests {
		r.writeFirstVideoKeyFrame(request.publication, request.onError)
	}
}

// targetSenderNegotiated is senderNegotiated without the receiver
// connection's lock, for callers that hold r.mu. It reads the transceiver the
// target recorded when it was built; Sender and Mid are atomic loads (pion/
// webrtc v4.2.30 rtptransceiver.go:239, 286). The sender check keeps
// senderNegotiated's answer for a sender RemoveTrack took off that
// transceiver. known is false when the target has no recorded transceiver;
// the caller then asks senderNegotiated after releasing r.mu.
func targetSenderNegotiated(peer *webrtc.Peer, sender *pion.RTPSender, target *publicationTarget) (negotiated, known bool) {
	if peer == nil || sender == nil || peer.Connection() == nil {
		return true, true
	}
	transceiver := target.transceiver
	if transceiver == nil {
		return false, false
	}
	return transceiver.Sender() == sender && transceiver.Mid() != "", true
}

// senderNegotiated reports whether sender has a negotiated media section on
// peer's connection, that is, its transceiver has a mid. A sender added since
// the connection's last local description has none yet. A router without a
// real connection (tests) is taken as negotiated. It takes the connection's
// pc.mu (GetTransceivers), so it must not run under r.mu.
func senderNegotiated(peer *webrtc.Peer, sender *pion.RTPSender) bool {
	if peer == nil || sender == nil {
		return true
	}
	connection := peer.Connection()
	if connection == nil {
		return true
	}
	for _, transceiver := range connection.GetTransceivers() {
		if transceiver.Sender() == sender {
			return transceiver.Mid() != ""
		}
	}
	return false
}

// requestReplacementKeyFrame asks the publisher of a replacement publication
// for a keyframe after its receivers' senders were moved onto it with
// ReplaceTrack. That swap renegotiates nothing, so no completed negotiation
// would ask: without this request the receivers decode nothing from the new
// source until its own keyframe. The migrated targets' flags are cleared,
// since this request covers them. A simulcast layer is asked only when some
// receiver is selected on it, as in requestVideoKeyFrame. Only camera and
// screen publications carry video to key-frame; an audio swap asks nothing.
func (r *Router) requestReplacementKeyFrame(pub *publication) {
	r.mu.Lock()
	for _, target := range pub.tracks {
		target.needsNegotiationKeyFrame.Store(false)
	}
	var request *videoKeyFrameRetry
	if (pub.role == SourceRoleCamera || pub.role == SourceRoleScreen) &&
		pub.source != nil && pub.remote != nil && len(pub.tracks) > 0 &&
		(pub.layer == "" || r.hasSelectedCameraLayerSubscriberLocked(pub, time.Now())) {
		request = r.scheduleVideoKeyFrameRetryLocked(pub, "", nil)
	}
	r.mu.Unlock()
	if request != nil {
		r.writeFirstVideoKeyFrame(pub, nil)
	}
}

// dropKeyFrameWanted reports whether the read loop should ask pub's publisher
// for a keyframe now, after a dropped frame or a recovered layer. The request
// must be due (keyFrameAfterDropDue), and for a simulcast layer some receiver
// must be selected on it: a layer nobody takes is not asked, and the
// receiver's switch to it asks (requestVideoKeyFrameForPublication). A due
// request that is skipped for that reason is consumed like one sent.
func (r *Router) dropKeyFrameWanted(pub *publication, now time.Time) bool {
	if !pub.keyFrameAfterDropDue(now) {
		return false
	}
	if pub.layer == "" {
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.hasSelectedCameraLayerSubscriberLocked(pub, now)
}

// writeFirstVideoKeyFrame sends the first request of a series, unless a
// keyframe is already on its way to the receivers (keyFrameComing). The
// repeats still follow and ask if that keyframe never goes out.
func (r *Router) writeFirstVideoKeyFrame(pub *publication, onError func(error)) {
	if now := time.Now(); pub.keyFrameComing(now, now.UnixNano()) {
		return
	}
	r.writeVideoKeyFrame(pub, onError)
}

// requestVideoKeyFrame asks for keyframes for receiverID after its negotiation
// completed. Only a publication whose sender to receiverID is new is asked
// (its target's needsNegotiationKeyFrame flag): the receiver's other senders
// already have their decoder state, and a keyframe for each one costs the
// publisher bitrate on every renegotiation, including one that only removed a
// track. With allSelected every publication the receiver is selected for is
// asked instead. The flag is cleared either way, so a sender is asked once.
//
// Each simulcast layer is its own publication, but the receiver only gets the
// layer it is selected for (resolveFrameTargets), so only that layer's
// publisher is asked: asking every layer made each renegotiation of one bad
// receiver cost a keyframe on all three layers of every good publisher. A
// layer the receiver is not on is asked for when the receiver switches to it
// (requestVideoKeyFrameForPublication), so a flag on it is cleared here.
//
// Whether a sender is negotiated is read from its target's recorded
// transceiver, not from GetTransceivers: that takes the receiver connection's
// pc.mu, which another goroutine's CreateOffer for this receiver can hold for
// its whole SDP build, and r.mu is write-held here, so every audio packet and
// video frame in the room would wait on it.
func (r *Router) requestVideoKeyFrame(receiverID string, onError func(error), allSelected bool) {
	var requests []*videoKeyFrameRetry
	var unresolved []unresolvedNegotiation
	r.mu.Lock()
	now := time.Now()
	peer := r.peers[receiverID]
	for _, pub := range r.pubs {
		if !negotiationKeyFrameCandidate(pub, receiverID) {
			continue
		}
		// The flag is cleared only once the sender is negotiated: a completion
		// of an offer made before the sender was added does not carry it, and
		// the keyframe belongs to the completion that does.
		target := pub.tracks[receiverID]
		newSender := false
		if target != nil && target.needsNegotiationKeyFrame.Load() {
			negotiated, known := targetSenderNegotiated(peer, pub.senders[receiverID], target)
			if !known {
				unresolved = append(unresolved, unresolvedNegotiation{
					pub: pub, target: target, sender: pub.senders[receiverID],
				})
				continue
			}
			newSender = negotiated
		}
		if request := r.negotiationKeyFrameLocked(pub, target, receiverID, newSender, allSelected, now, onError); request != nil {
			requests = append(requests, request)
		}
	}
	r.mu.Unlock()

	for _, request := range requests {
		r.writeFirstVideoKeyFrame(request.publication, request.onError)
	}
	if len(unresolved) > 0 {
		r.requestUnresolvedVideoKeyFrames(receiverID, peer, unresolved, onError, allSelected)
	}
}

// unresolvedNegotiation is a flagged target whose transceiver was not found
// when it was built, so requestVideoKeyFrame cannot tell under r.mu whether
// its sender is negotiated.
type unresolvedNegotiation struct {
	pub    *publication
	target *publicationTarget
	sender *pion.RTPSender
}

// requestUnresolvedVideoKeyFrames finishes requestVideoKeyFrame for targets
// without a recorded transceiver. It walks the receiver connection's
// transceivers (senderNegotiated, which takes pc.mu) with r.mu released, then
// takes r.mu again and handles each target that is still its publication's
// target for the receiver, as requestVideoKeyFrame would have.
func (r *Router) requestUnresolvedVideoKeyFrames(receiverID string, peer *webrtc.Peer, unresolved []unresolvedNegotiation, onError func(error), allSelected bool) {
	negotiated := make([]bool, len(unresolved))
	for i, entry := range unresolved {
		negotiated[i] = senderNegotiated(peer, entry.sender)
	}

	var requests []*videoKeyFrameRetry
	r.mu.Lock()
	now := time.Now()
	for i, entry := range unresolved {
		pub := entry.pub
		if r.pubs[pub.key] != pub || r.peers[receiverID] != peer ||
			pub.tracks[receiverID] != entry.target || pub.senders[receiverID] != entry.sender ||
			!negotiationKeyFrameCandidate(pub, receiverID) {
			continue
		}
		// The flag may have been cleared meanwhile (a concurrent completion,
		// or a swap's own keyframe request); then this sender is not new here.
		newSender := negotiated[i] && entry.target.needsNegotiationKeyFrame.Load()
		if request := r.negotiationKeyFrameLocked(pub, entry.target, receiverID, newSender, allSelected, now, onError); request != nil {
			requests = append(requests, request)
		}
	}
	r.mu.Unlock()

	for _, request := range requests {
		r.writeFirstVideoKeyFrame(request.publication, request.onError)
	}
}

// negotiationKeyFrameCandidate reports whether pub is a live camera or screen
// publication with a sender to receiverID, the only kind requestVideoKeyFrame
// asks for a keyframe.
func negotiationKeyFrameCandidate(pub *publication, receiverID string) bool {
	if (pub.role != SourceRoleCamera && pub.role != SourceRoleScreen) || pub.source == nil || pub.remote == nil || pub.paused.Load() {
		return false
	}
	return pub.senders[receiverID] != nil
}

// negotiationKeyFrameLocked is requestVideoKeyFrame's decision for one
// publication once it is known whether the receiver's sender is new
// (newSender, which also clears target's flag). It returns the retry series
// it started, whose first request the caller writes after releasing r.mu.
// The caller must hold r.mu.
func (r *Router) negotiationKeyFrameLocked(pub *publication, target *publicationTarget, receiverID string, newSender, allSelected bool, now time.Time, onError func(error)) *videoKeyFrameRetry {
	if newSender {
		target.needsNegotiationKeyFrame.Store(false)
	}
	if !newSender && !allSelected {
		return nil
	}
	// An empty selection means no layer reaches the receiver right now,
	// so no layer of the publication is asked on its behalf.
	if pub.layer != "" && r.selectedCameraLayerLocked(pub, receiverID, now) != pub.layer {
		return nil
	}
	if newSender {
		// A keyframe the pacer took before this receiver's sender was bound
		// never reached it, and the running series would stop once that
		// keyframe is seen forwarded. Restart the series so it asks again.
		key := videoKeyFrameRequestKey{publicationKey: pub.key}
		if existing := r.videoKeyFrameRetries[key]; existing != nil && existing.publication == pub {
			existing.timer.Stop()
			delete(r.videoKeyFrameRetries, key)
		}
	}
	return r.scheduleVideoKeyFrameRetryLocked(pub, receiverID, onError)
}

// scheduleVideoKeyFrameRetryLocked starts a keyframe retry series for pub, or
// returns nil if one is already running. There is one series per publication,
// not per receiver: one keyframe from the publisher's encoder reaches every
// receiver of it, and receivers that switch to the same layer in one frame
// used to start one series each against that single encoder (B2 in
// docs/network-testing.md). receiverID only names who asked.
func (r *Router) scheduleVideoKeyFrameRetryLocked(pub *publication, receiverID string, onError func(error)) *videoKeyFrameRetry {
	_ = receiverID
	key := videoKeyFrameRequestKey{publicationKey: pub.key}
	if existing := r.videoKeyFrameRetries[key]; existing != nil {
		if existing.publication == pub {
			return nil
		}
		existing.timer.Stop()
		delete(r.videoKeyFrameRetries, key)
	}
	request := &videoKeyFrameRetry{
		publication: pub,
		remaining:   videoKeyFrameRequestCount - 1,
		startedAt:   time.Now().UnixNano(),
		onError:     onError,
	}
	request.timer = time.AfterFunc(pub.keyFrameRetryDelay(), func() {
		r.retryVideoKeyFrame(key, request)
	})
	r.videoKeyFrameRetries[key] = request
	return request
}

// keyFrameRetryDelay is how long the server waits before it repeats a
// keyframe request to this publication's sender.
func (pub *publication) keyFrameRetryDelay() time.Duration {
	if pub.role == SourceRoleScreen {
		return screenKeyFrameRetryDelay
	}
	return videoKeyFrameRetryDelay
}

func (r *Router) retryVideoKeyFrame(key videoKeyFrameRequestKey, request *videoKeyFrameRetry) {
	r.mu.Lock()
	if r.videoKeyFrameRetries[key] != request {
		r.mu.Unlock()
		return
	}
	hasSubscriber := request.publication.senders[key.receiverID] != nil
	if key.receiverID == "" {
		hasSubscriber = hasVideoKeyFrameSubscriber(request.publication)
	}
	if hasSubscriber && request.publication.layer != "" {
		// Every subscriber of a simulcast camera has a sender on each of its
		// layers. A layer nobody is selected on any more has nobody to show
		// the keyframe to: the one that arrives is thrown away
		// (keyFrameWentToNobody), which is no answer, and the repeats asked
		// the publisher for two more to throw away.
		hasSubscriber = r.hasSelectedCameraLayerSubscriberLocked(request.publication, time.Now())
	}
	// The repeats cover a request lost on the way. Once a keyframe has started
	// to arrive, the request was answered, and every further one makes the
	// encoder produce another: measured with a shared screen at a 300 kbps
	// limit, one series of three cost three extra keyframes of about 250 KB,
	// 20 s of the stream's bitrate (B23 in docs/network-testing.md).
	answered := request.publication.keyFrameComing(time.Now(), request.startedAt)
	if r.pubs[request.publication.key] != request.publication || !hasSubscriber || answered {
		delete(r.videoKeyFrameRetries, key)
		r.mu.Unlock()
		return
	}
	request.remaining--
	if request.remaining == 0 {
		delete(r.videoKeyFrameRetries, key)
	} else {
		// Re-arm the same timer: its callback is this function with the same
		// key and request, and request.timer is set before any callback can
		// run (scheduleVideoKeyFrameRetryLocked holds r.mu across both).
		request.timer.Reset(request.publication.keyFrameRetryDelay())
	}
	r.mu.Unlock()

	r.writeVideoKeyFrame(request.publication, request.onError)
}

func (r *Router) writeVideoKeyFrame(pub *publication, onError func(error)) {
	// The SFU's own requests are already bounded to one series per
	// publication and are always sent: a completed negotiation needs its
	// keyframe now. They do mark the publication's budget, so receivers'
	// PLIs that follow within the interval are not relayed on top.
	pub.lastKeyFrameRequest.Store(time.Now().UnixNano())
	err := pub.source.WriteRTCP([]rtcp.Packet{
		&rtcp.PictureLossIndication{MediaSSRC: uint32(pub.remote.SSRC())},
	})
	if err != nil && onError != nil {
		onError(err)
	}
}

func (r *Router) cancelVideoKeyFrameRetriesForReceiverLocked(receiverID string) {
	for key, request := range r.videoKeyFrameRetries {
		if key.receiverID != receiverID {
			continue
		}
		request.timer.Stop()
		delete(r.videoKeyFrameRetries, key)
	}
}

func (r *Router) cancelVideoKeyFrameRetriesForPublicationLocked(pub *publication) {
	for key, request := range r.videoKeyFrameRetries {
		if request.publication != pub {
			continue
		}
		request.timer.Stop()
		delete(r.videoKeyFrameRetries, key)
	}
}

func (r *Router) cancelVideoKeyFramePublisherRetryWithoutSubscribersLocked(pub *publication) {
	if hasVideoKeyFrameSubscriber(pub) {
		return
	}
	key := videoKeyFrameRequestKey{publicationKey: pub.key}
	if request := r.videoKeyFrameRetries[key]; request != nil {
		request.timer.Stop()
		delete(r.videoKeyFrameRetries, key)
	}
}

func hasVideoKeyFrameSubscriber(pub *publication) bool {
	for _, sender := range pub.senders {
		if sender != nil {
			return true
		}
	}
	return false
}

// hasSelectedCameraLayerSubscriberLocked reports whether some receiver with a
// sender on the simulcast layer pub is selected on that layer at now. The
// caller must hold r.mu.
func (r *Router) hasSelectedCameraLayerSubscriberLocked(pub *publication, now time.Time) bool {
	for receiverID, sender := range pub.senders {
		if sender != nil && r.selectedCameraLayerLocked(pub, receiverID, now) == pub.layer {
			return true
		}
	}
	return false
}

func (r *Router) currentLimits() Limits {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.limits
}

// audioHeaderAllowance is the RTP overhead, in bytes per second, the audio
// limiter admits on top of MaxAudioBitrate. Browsers apply the audio ceiling
// (the sender's maxBitrate) to the Opus payload alone, while the limiter
// counts whole RTP packets: at 50 packets a second of 20 ms frames, a 12-byte
// header and up to 28 bytes of extensions (audio level, transport-wide
// sequence number, mid) each. Without it, a participant sending at exactly
// the ceiling (Max at a 256 kbps ceiling, Low at the 24 kbps floor) would lose
// a steady share of its packets once the burst credit ran out.
const audioHeaderAllowance = 50 * (12 + 28)

func rateForKind(kind pion.RTPCodecType, limits Limits) int {
	bitrate := limits.MaxVideoBitrate
	if kind == pion.RTPCodecTypeAudio {
		bitrate = limits.MaxAudioBitrate
	}
	if bitrate <= 0 {
		return 0
	}
	bytesPerSecond := bitrate / 8
	if kind == pion.RTPCodecTypeAudio {
		return bytesPerSecond + audioHeaderAllowance
	}
	if bytesPerSecond == 0 {
		return 1
	}
	return bytesPerSecond
}

// sameCodecCapability reports whether a publication swap can reuse the
// existing senders: ReplaceTrack across different codecs would leave the
// receiver's negotiated m-line inconsistent.
func sameCodecCapability(a, b pion.RTPCodecCapability) bool {
	return a.MimeType == b.MimeType && a.ClockRate == b.ClockRate &&
		a.Channels == b.Channels && a.SDPFmtpLine == b.SDPFmtpLine
}

// migrateTargetsLocked moves an existing publication's receiver senders onto
// its replacement, retargeting every sender with ReplaceTrack so the already
// negotiated m-lines keep working without renegotiation. Senders whose
// ReplaceTrack fails stay behind for removePublicationLocked, which falls
// back to the remove-and-add path for them. The caller must hold r.mu. This
// path stays under the lock: swaps are rare (device changes), unlike the
// bulk join/leave subscription flows.
func (r *Router) migrateTargetsLocked(existing, replacement *publication) {
	for targetID, oldTarget := range existing.tracks {
		sender := existing.senders[targetID]
		if sender == nil || replacement.remote == nil {
			continue
		}
		local, err := newEgressTrack(replacement.codec, replacement.trackID, replacement.streamID)
		if err != nil {
			continue
		}
		if err := sender.ReplaceTrack(local); err != nil {
			continue
		}
		target := r.newTarget(local, replacement)
		// The receiver's sender now carries a publication it has not decoded
		// from yet, so its next negotiation asks for a keyframe.
		target.needsNegotiationKeyFrame.Store(true)
		// The old target's transceiver, not a GetTransceivers lookup: that
		// takes the receiver connection's pc.mu, which a CreateOffer can hold
		// for its whole SDP build, and this runs under r.mu. The old target's
		// egress is not read; it belongs to the old writer goroutine.
		target.setEgress(newEgressHeaderExtensionsOn(r.peers[targetID], sender, oldTarget.transceiver))
		target.continueAudioFrom(oldTarget, replacement.codec.ClockRate)
		target.continueVideoFrom(oldTarget, replacement.codec.ClockRate)
		replacement.tracks[targetID] = target
		replacement.senders[targetID] = sender
		if route := r.senderFeedback[sender]; route != nil {
			route.Store(newFeedbackRoute(replacement, target))
		}
		go target.writePackets(replacement.stoppedChannel())
		// The old target's writer exits through stop; any packets still in its
		// mailbox belong to the retired track and are dropped with it.
		oldTarget.stop()
		delete(existing.tracks, targetID)
		delete(existing.senders, targetID)
	}
}

// queueSubscriptionLocked records a subscription decision for application
// after the router lock is released. It reports whether the subscription was
// queued, so callers can count it as a renegotiation trigger. The caller
// must hold r.mu and pass its own operation slice.
func (r *Router) queueSubscriptionLocked(pub *publication, targetID string, ops *[]pendingTrackOp) bool {
	if _, exists := pub.tracks[targetID]; exists {
		return false
	}
	peer := r.peers[targetID]
	if peer == nil {
		return false
	}
	*ops = append(*ops, pendingTrackOp{
		subscribe: true, pub: pub, targetID: targetID, peer: peer,
	})
	return true
}

// applyTrackOps performs the queued pion operations in decision order. Each
// operation revalidates its decision against the current router state before
// touching pion: a mutation that ran while the lock was released may have
// superseded it. A superseded subscription removes the just-added sender; a
// superseded removal skips the RemoveTrack when a publication swap migrated
// that sender into a live replacement publication — removing it there would
// silently kill the receiver's media.
func (r *Router) applyTrackOps(ops []pendingTrackOp) {
	for _, op := range ops {
		if !op.subscribe {
			if r.senderMigrated(op) {
				continue
			}
			_ = op.peer.RemoveTrack(op.sender)
			continue
		}
		local, err := newEgressTrack(op.pub.codec, op.pub.trackID, op.pub.streamID)
		if err != nil {
			continue
		}
		sender, err := op.peer.AddTrack(local)
		if err != nil {
			continue
		}
		if !senderNegotiatedCodec(sender, op.pub.codec) {
			// Starting a sender for a codec the receiver never negotiated
			// fails its whole next description, not just this track.
			slog.Default().Warn("media_subscription_codec_not_negotiated",
				"source_id", op.pub.sourceID, "role", op.pub.role,
				"receiver_id", op.targetID, "codec", op.pub.codec.MimeType)
			_ = op.peer.RemoveTrack(sender)
			continue
		}
		target := r.newTarget(local, op.pub)
		// A new sender: packets sent before the receiver's answer are lost,
		// so its next completed negotiation asks the publisher for a keyframe.
		target.needsNegotiationKeyFrame.Store(true)
		target.setEgress(newEgressHeaderExtensions(op.peer, sender))
		r.mu.Lock()
		valid := r.pubs[op.pub.key] == op.pub &&
			r.peers[op.targetID] == op.peer &&
			op.pub.tracks[op.targetID] == nil &&
			r.shouldSubscribeLocked(op.pub, op.targetID)
		if valid {
			op.pub.tracks[op.targetID] = target
			op.pub.senders[op.targetID] = sender
			if op.pub.source != nil && op.pub.remote != nil {
				route := &atomic.Pointer[feedbackRoute]{}
				route.Store(newFeedbackRoute(op.pub, target))
				r.senderFeedback[sender] = route
				go target.writePackets(op.pub.stoppedChannel())
				go relayRTCP(sender, route, &r.rtcpRelay)
			}
		}
		r.mu.Unlock()
		if !valid {
			_ = op.peer.RemoveTrack(sender)
		}
	}
}

// senderMigrated is cheap defense for queued RemoveTrack operations: the
// decide phase deletes the sender from its publication's maps in the same
// exclusive-lock hold that queues the op, and migration also runs under the
// lock — so at apply time no registered publication can still hold a
// queued-for-removal sender, and this scan never fires today. It guards
// against a future decide-phase reordering where a swap could relocate a
// sender between the queueing and the application of its removal; in that
// state, removing the sender would silently kill a live publication's media.
func (r *Router) senderMigrated(op pendingTrackOp) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, pub := range r.pubs {
		if pub.senders[op.targetID] == op.sender {
			return true
		}
	}
	return false
}

// dispatchOffers runs renegotiation callbacks concurrently: each offer
// generates SDP for a different peer under that peer's own negotiation lock,
// so a large room's join or leave fan-out takes as long as the slowest single
// offer instead of the sum of all of them.
func dispatchOffers(offers map[string]Offerer) {
	if len(offers) <= 1 {
		for _, offer := range offers {
			_ = offer()
		}
		return
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, offer := range offers {
		wg.Add(1)
		go func(offer Offerer) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			_ = offer()
		}(offer)
	}
	wg.Wait()
}

// feedbackRoute is where one receiver's RTCP feedback goes: the publisher's
// peer and the ingress SSRC to rewrite the feedback with. It is replaced as a
// whole on a publication swap, never mutated.
type feedbackRoute struct {
	source *webrtc.Peer
	ssrc   uint32
	// pub is the publication the feedback is about; its keyframe-request
	// budget is shared by every receiver (allowKeyFrameRequest).
	pub *publication
	// videoTarget is the receiver's egress target for a video publication,
	// whose mailbox-loss record decides which NACKed packets only the
	// publisher can resend; nil for audio, whose NACKs relay unfiltered.
	videoTarget *publicationTarget
}

// keyFrameRequestInterval is the shortest gap between two keyframe requests
// that reach one publisher. It is below videoKeyFrameRetryDelay so a retry
// series still runs, and long enough that subscribers asking in the same
// moment — they all lost the picture to the same cause — share one keyframe.
const keyFrameRequestInterval = 200 * time.Millisecond

// allowKeyFrameRequest reports whether a keyframe request (a receiver's PLI or
// FIR, or the SFU's own) may reach this publication's publisher now. The
// keyframe a request produces is forwarded to every receiver, so requests in
// the same interval are redundant: relaying each subscriber's and running a
// retry series per subscriber made N lossy receivers cost N times the
// keyframes on one encoder (B2 in docs/network-testing.md).
func (pub *publication) allowKeyFrameRequest(now time.Time) bool {
	last := pub.lastKeyFrameRequest.Load()
	if last != 0 && clockDistance(now, last) < int64(keyFrameRequestInterval) {
		return false
	}
	return pub.lastKeyFrameRequest.CompareAndSwap(last, now.UnixNano())
}

// receiverKeyFrameRequestInterval is the shortest gap between two keyframe
// requests a single receiver may have relayed to a publisher (PLI or FIR).
// The shared budget above lets one request through per 200 ms from any
// receiver, so a receiver whose picture keeps freezing could still cost the
// publisher about one keyframe every 250 ms on its layer. A receiver that
// needs a keyframe again within a second is not helped by a faster one: the
// encoder needs about that long to produce and send the last one. The SFU's
// own requests (layer switches, drop repair, renegotiation) are not limited
// by this.
const receiverKeyFrameRequestInterval = time.Second

// receiverKeyFrameRequestClear reports whether this receiver's last relayed
// keyframe request is at least receiverKeyFrameRequestInterval old. It does
// not record anything; the slot is taken by takeRelayedKeyFrameRequest.
func (t *publicationTarget) receiverKeyFrameRequestClear(now time.Time) bool {
	last := t.lastRelayedKeyFrameRequest.Load()
	return last == 0 || clockDistance(now, last) >= int64(receiverKeyFrameRequestInterval)
}

// clockDistance is how far apart the wall-clock stamp last (Unix nanoseconds)
// and now are, in either direction. A stamp in the future means the wall clock
// stepped back after the stamp was taken. A signed difference would read such a
// stamp as recent and hold every request budget and stall check shut for the
// length of the step, so the distance is used instead.
func clockDistance(now time.Time, last int64) int64 {
	d := now.UnixNano() - last
	if d < 0 {
		return -d
	}
	return d
}

// takeRelayedKeyFrameRequest records a relayed keyframe request for this
// receiver at now, unless another request took the slot first.
func (t *publicationTarget) takeRelayedKeyFrameRequest(now time.Time) bool {
	last := t.lastRelayedKeyFrameRequest.Load()
	if last != 0 && clockDistance(now, last) < int64(receiverKeyFrameRequestInterval) {
		return false
	}
	return t.lastRelayedKeyFrameRequest.CompareAndSwap(last, now.UnixNano())
}

// keyFrameRequestAllowed decides whether a receiver's PLI or FIR is relayed to
// the publisher. The keyframe must not be in transit already, the receiver's
// own interval must be clear, and the publication's shared budget must allow
// a request. The receiver's slot is taken only once the request is granted:
// a request the shared budget refuses leaves the receiver free to ask again
// when the shared budget opens, not a full receiver interval later.
func (route *feedbackRoute) keyFrameRequestAllowed(now time.Time) bool {
	if route.pub.keyFrameInTransit(now) {
		return false
	}
	if route.videoTarget != nil && !route.videoTarget.receiverKeyFrameRequestClear(now) {
		return false
	}
	if !route.pub.allowKeyFrameRequest(now) {
		return false
	}
	if route.videoTarget != nil && !route.videoTarget.takeRelayedKeyFrameRequest(now) {
		// Another request took this receiver's slot concurrently; the
		// shared slot is then spent, which the shared interval absorbs.
		return false
	}
	return true
}

func newFeedbackRoute(pub *publication, target *publicationTarget) *feedbackRoute {
	route := &feedbackRoute{source: pub.source, ssrc: uint32(pub.remote.SSRC()), pub: pub}
	if pub.remote.Kind() == pion.RTPCodecTypeVideo {
		route.videoTarget = target
	}
	return route
}

// rtcpRelayScratch is the reusable state of one relayRTCP goroutine. It is
// created once when the goroutine starts and never shared: the packets a
// batch builds are read only by WriteRTCP, which serialises them before it
// returns, and the goroutine reads its next batch only after that, so the
// next batch may overwrite them.
type rtcpRelayScratch struct {
	routed    []rtcp.Packet
	routedBuf [8]rtcp.Packet
	plis      []rtcp.PictureLossIndication
	firs      []rtcp.FullIntraRequest
	nacks     []rtcp.TransportLayerNack
	kept      []uint16
	// resendTarget and resendNow are the receiver's video target and the
	// batch time isResendable judges NACKed sequence numbers by.
	resendTarget *publicationTarget
	resendNow    time.Time
	// sequences maps resendTarget's receiver numbering back to the
	// publisher's after a swap (videoRebase). keepResendable maps every
	// NACKed number with it, so the mailbox-loss records and the publisher
	// see the publisher's own numbers.
	sequences sourceSequenceMap
}

// resendNothing is the NACK filter of a swapped target that has not written
// a packet yet (sourceSequences).
func resendNothing(uint16) bool { return false }

// isResendable reports, for a receiver's NACK, the packets only the
// publisher can resend: those this receiver's mailbox dropped, which the
// SFU never wrote to the receiver and repairs from the publisher's
// retransmission (target_video_loss.go). Every other NACKed packet is
// already handled at the SFU — its NACK responder resends what it wrote and
// lost on the downlink, its NACK generator requests what the publisher's
// uplink lost, and frames the FPS gate or a full pacer queue dropped are
// meant to stay dropped — so relaying it would only multiply the
// publisher's retransmissions by the number of receivers. On a thin lossy
// uplink that multiplication filled the link and starved the publisher's
// own audio (B8 in docs/network-testing.md).
func (s *rtcpRelayScratch) isResendable(sequence uint16) bool {
	return s.resendTarget.hasVideoLossSequence(sequence, s.resendNow)
}

// nextSlot returns a pointer to the next unused element of slots in this
// batch, growing the slice only when an earlier batch needed fewer elements.
// Elements keep their buffers from earlier batches, which the caller reuses.
func nextSlot[T any](slots *[]T) *T {
	n := len(*slots)
	if n < cap(*slots) {
		*slots = (*slots)[:n+1]
	} else {
		var zero T
		*slots = append(*slots, zero)
	}
	return &(*slots)[n]
}

// rtcpRelayMaxConsecutiveReadErrors is how many reads of a sender's RTCP in
// a row may fail without the sender having closed before relayRTCP stops. A
// failed read has already consumed its datagram, so a few bad batches pass
// in a few reads; only an error that comes back on every read (one the
// classification below does not know as a closure) reaches the cap, which
// keeps such a read from spinning for the life of the sender.
const rtcpRelayMaxConsecutiveReadErrors = 1000

// rtcpBatchReader is the part of *pion.RTPSender the relay reads from.
type rtcpBatchReader interface {
	Read([]byte) (int, interceptor.Attributes, error)
}

// mediaReadClosed reports whether a read error means the stream read from is
// gone for good. relayRTCP and the publication read loops (forwardVideo,
// forwardAudio) stop on it; every other read error is about one datagram.
//
// The library returns io.ErrClosedPipe from RTPSender.Read once Stop was
// called (webrtc/v4@v4.2.30 rtpsender.go:410-416, srtp_writer_future.go:29-56)
// and io.EOF from TrackRemote.Read once its receiver stopped
// (track_remote.go:143, rtpreceiver.go:556). The SRTP and SRTCP read streams
// return io.EOF once their buffer is closed and drained (transport/v5@v5.1.7
// packetio/buffer.go:232-235). net.ErrClosed is what a closed connection
// returns, should one surface here.
//
// Everything else is about one datagram, read off the stream before the error
// came back: an interceptor that parses it (the NACK responder's RTCP parse,
// internal/webrtc/nack_responder.go BindRTCPReader, or the NACK
// generator's header parse, internal/webrtc/nack_generator.go), or
// readSenderRTCP and decodeIngressPacket themselves, return the parse error
// of a datagram that does not parse.
func mediaReadClosed(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed)
}

// relayRTCP forwards receiver feedback to the publication's source. The route
// is read per batch so a publication swap that reuses this sender retargets
// the feedback to the new source peer and track without restarting the
// goroutine (the sender keeps one RTCP reader for its whole lifetime). A
// failed write does not end the relay: it can be the superseded peer closing
// just before a swap moves the route, and the goroutine still exits when the
// sender itself stops.
//
// This loop is the only reader of the sender's RTCP, and the library runs the
// peer's RTCP interceptors inside its read, so it also drives the NACK
// responder and the downlink meter for this sender. A read error that is not
// a closure (mediaReadClosed) therefore skips the batch and goes on: returning
// would silently end NACK answers, keyframe-request relay and transport-cc
// metering for the track until the receiver resubscribes.
func relayRTCP(sender rtcpBatchReader, route *atomic.Pointer[feedbackRoute], relayed *metrics.RTCPRelay) {
	buf := make([]byte, receiveMTU)
	scratch := new(rtcpRelayScratch)
	readErrors := 0
	logged := false
	for {
		packets, err := readSenderRTCP(sender, buf)
		if err != nil {
			if mediaReadClosed(err) {
				return
			}
			relayed.ReadErrors.Add(1)
			readErrors++
			if !logged {
				logged = true
				logRTCPRelayError("media_rtcp_read_error", route.Load(), err)
			}
			if readErrors >= rtcpRelayMaxConsecutiveReadErrors {
				logRTCPRelayError("media_rtcp_relay_stopped", route.Load(), err)
				return
			}
			continue
		}
		readErrors = 0
		current := route.Load()
		if !feedbackConcernsPublisher(packets) {
			// routeFilteredRTCPFeedback returns nothing for a batch with
			// no keyframe request or NACK, so only the metrics see it.
			relayed.Observe(packets)
			continue
		}
		now := time.Now()
		var keyFrameAllowed func() bool
		if current.pub != nil {
			keyFrameAllowed = func() bool { return current.keyFrameRequestAllowed(now) }
		}
		var resendable func(uint16) bool
		scratch.sequences = sourceSequenceMap{}
		if current.videoTarget != nil {
			sequences, sent := current.videoTarget.sourceSequences(now)
			scratch.resendTarget = current.videoTarget
			scratch.resendNow = now
			scratch.sequences = sequences
			resendable = scratch.isResendable
			if !sent {
				resendable = resendNothing
			}
		}
		routed := scratch.route(packets, current.ssrc, resendable, keyFrameAllowed)
		relayed.Observe(packets)
		if len(routed) == 0 || current.source == nil {
			// Nothing in the batch concerns the publisher; skip the
			// encrypt-and-send entirely.
			continue
		}
		// Counted only once the batch is sent: a failed write (the superseded
		// peer closing) is not a forwarded batch.
		if err := current.source.WriteRTCP(routed); err == nil {
			relayed.ForwardedBatches.Add(1)
		}
	}
}

// logRTCPRelayError logs a sender RTCP read error with the publication the
// sender carries. relayRTCP logs only the first per sender and the one that
// makes it stop, so a peer that sends many bad batches cannot flood the log.
func logRTCPRelayError(event string, route *feedbackRoute, err error) {
	attrs := []any{"error", err}
	if route != nil {
		attrs = append(attrs, "ssrc", route.ssrc)
		if route.pub != nil {
			attrs = append(attrs, "source_id", route.pub.sourceID, "role", route.pub.role, "layer", route.pub.layer)
		}
	}
	slog.Default().Warn(event, attrs...)
}

func readSenderRTCP(sender rtcpBatchReader, buf []byte) ([]rtcp.Packet, error) {
	n, attrs, err := sender.Read(buf)
	if err != nil {
		return nil, err
	}
	// The NACK interceptor has usually parsed this batch already. Reuse it
	// instead of unmarshalling the same RTCP a second time.
	return attrs.GetRTCPPackets(buf[:n])
}

// routeRTCPFeedback keeps only the subscriber feedback a publisher can act on
// and retargets it at the publisher's own track: keyframe requests (PLI, FIR)
// and retransmission requests (NACK).
//
// Everything else describes the SFU-to-subscriber leg and is dropped. Receiver
// reports and transport-wide congestion feedback name the subscriber-side SSRC
// and sequence space, which the publisher does not know, and the SFU already
// sends the publisher its own reports and transport-cc feedback for the
// publisher-to-SFU leg (internal/webrtc/peer.go). REMB is dropped too: it is a
// receiver's bandwidth estimate for the one leg to it, and a publisher applies
// it as a send-rate cap on every receiver, so one receiver on a bad link would
// lower the stream for the whole room. On a relayed two-person call 99.9% of
// the forwarded batches were of this kind (see
// docs/vps-regression-diagnostics.md), each one an SRTCP encrypt, a send, and
// bytes on the publisher's downlink.
func routeRTCPFeedback(packets []rtcp.Packet, sourceSSRC uint32) []rtcp.Packet {
	return routeFilteredRTCPFeedback(packets, sourceSSRC, nil, nil)
}

// routeFilteredRTCPFeedback is routeRTCPFeedback that keeps, in each NACK,
// only the sequence numbers resendable accepts (a NACK left with nothing is
// not relayed at all), and relays a keyframe request (PLI or FIR) only when
// keyFrameAllowed grants it. Nil filters keep everything.
func routeFilteredRTCPFeedback(packets []rtcp.Packet, sourceSSRC uint32, resendable func(uint16) bool,
	keyFrameAllowed func() bool,
) []rtcp.Packet {
	var scratch rtcpRelayScratch
	return scratch.route(packets, sourceSSRC, resendable, keyFrameAllowed)
}

// route is routeFilteredRTCPFeedback on the scratch's reused packets. The
// returned slice and the packets in it stay valid until the next call.
func (s *rtcpRelayScratch) route(packets []rtcp.Packet, sourceSSRC uint32, resendable func(uint16) bool,
	keyFrameAllowed func() bool,
) []rtcp.Packet {
	routed := s.routed[:0]
	if cap(routed) == 0 {
		routed = s.routedBuf[:0]
	}
	s.plis = s.plis[:0]
	s.firs = s.firs[:0]
	s.nacks = s.nacks[:0]
	for _, packet := range packets {
		switch feedback := packet.(type) {
		case *rtcp.PictureLossIndication:
			if keyFrameAllowed != nil && !keyFrameAllowed() {
				continue
			}
			pli := nextSlot(&s.plis)
			*pli = *feedback
			pli.MediaSSRC = sourceSSRC
			routed = append(routed, pli)
		case *rtcp.FullIntraRequest:
			if keyFrameAllowed != nil && !keyFrameAllowed() {
				continue
			}
			fir := nextSlot(&s.firs)
			entries := fir.FIR[:0]
			*fir = *feedback
			fir.MediaSSRC = sourceSSRC
			fir.FIR = append(entries, feedback.FIR...)
			for index := range fir.FIR {
				fir.FIR[index].SSRC = sourceSSRC
			}
			routed = append(routed, fir)
		case *rtcp.TransportLayerNack:
			if resendable != nil {
				s.keepResendable(feedback.Nacks, resendable)
				if len(s.kept) == 0 {
					continue
				}
			}
			nack := nextSlot(&s.nacks)
			pairs := nack.Nacks[:0]
			*nack = *feedback
			nack.MediaSSRC = sourceSSRC
			if resendable != nil {
				nack.Nacks = appendNackPairs(pairs, s.kept)
			} else {
				nack.Nacks = append(pairs, feedback.Nacks...)
			}
			routed = append(routed, nack)
		}
	}
	s.routed = routed
	return routed
}

// feedbackConcernsPublisher reports whether a batch holds a packet that
// routeFilteredRTCPFeedback acts on: a keyframe request or a NACK.
func feedbackConcernsPublisher(packets []rtcp.Packet) bool {
	for _, packet := range packets {
		switch packet.(type) {
		case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest, *rtcp.TransportLayerNack:
			return true
		}
	}
	return false
}

// keepResendable collects into s.kept the sequence numbers of pairs, mapped
// back to the publisher's numbering (s.sequences), that resendable
// accepts, in order. The receiver's pairs are never modified.
func (s *rtcpRelayScratch) keepResendable(pairs []rtcp.NackPair, resendable func(uint16) bool) {
	s.kept = s.kept[:0]
	for _, pair := range pairs {
		pair.Range(func(sequence uint16) bool {
			// Subtracting one offset keeps the numbers ascending in RTP's
			// modular order, which is all appendNackPairs needs. A number
			// that maps behind a swapped target's first packet is never
			// written to the receiver (videoRebase), so its resend would be
			// dropped: it is not relayed even after a mailbox drop.
			if source, writable := s.sequences.source(sequence); writable && resendable(source) {
				s.kept = append(s.kept, source)
			}
			return true
		})
	}
}

// appendNackPairs appends to dst the NACK pairs that name seqs, which must be
// non-empty and ascending. It packs them exactly as
// rtcp.NackPairsFromSequenceNumbers does, without allocating a new slice.
func appendNackPairs(dst []rtcp.NackPair, seqs []uint16) []rtcp.NackPair {
	pair := rtcp.NackPair{PacketID: seqs[0]}
	for _, sequence := range seqs[1:] {
		if sequence-pair.PacketID > 16 {
			dst = append(dst, pair)
			pair = rtcp.NackPair{PacketID: sequence}
			continue
		}
		pair.LostPackets |= 1 << (sequence - pair.PacketID - 1)
	}
	return append(dst, pair)
}

func (r *Router) forward(pub *publication) {
	// Audio publications never enter the pacer path; spawning its goroutine
	// and channel for them would park both forever.
	defer close(pub.forwardDone)
	if pub.remote.Kind() == pion.RTPCodecTypeVideo {
		r.forwardVideo(pub)
		return
	}
	r.forwardAudio(pub)
}

func (r *Router) forwardVideo(pub *publication) {
	frame := videoFrameBuffer{packetPool: pub.framePackets}
	var history videoFrameHistory
	var wasPaused bool
	var readErrors ingressReadErrors
	frames := make(chan videoFrame, maxQueuedVideoFrames)
	stopPacer := make(chan struct{})
	go r.forwardVideoFrames(pub, frames, stopPacer)
	defer close(stopPacer)
	// TrackRemote checks Pion's separate RTX queue before waiting for primary
	// RTP. Wake when a retransmission comes (wakeOnRTX), and periodically so
	// a quiet screen share can deliver a queued retransmission even if no
	// more primary packets arrive and the wake was missed.
	pub.wakeOnRTX()
	defer pub.stopWakeOnRTX()
	if err := pub.remote.SetReadDeadline(nextRTXReadPoll()); err != nil {
		r.reportPublicationReadStop(pub, err)
		return
	}
	select {
	case <-pub.stoppedChannel():
		return
	default:
	}
	for {
		packet, resent, err := readIngressPacket(pub)
		if err != nil {
			select {
			case <-pub.stoppedChannel():
				return
			default:
			}
			// The poll deadline expiring is the loop's wake-up signal, not a
			// transport failure. Pion returns two distinct timeout values with
			// the same "i/o timeout" message: os.ErrDeadlineExceeded from the
			// SRTP read stream and packetio.ErrTimeout from transport
			// buffers — recognize both, or one lost-mid-gap read under delay
			// tears down a live publication.
			if readTimedOut(err) {
				if err = pub.remote.SetReadDeadline(nextRTXReadPoll()); err == nil {
					select {
					case <-pub.stoppedChannel():
						return
					default:
					}
					continue
				}
				r.reportPublicationReadStop(pub, err)
				return
			}
			if readErrors.skip(pub, err, r.videoDrops.ReadError) {
				continue
			}
			r.reportPublicationReadStop(pub, err)
			return
		}
		readErrors.consecutive = 0
		if resent {
			// The generator that asked for this packet does not read the
			// retransmission stream: the library binds it with no feedback
			// (pion/webrtc/v4@v4.2.30 rtpreceiver.go:258-264), and a resend
			// does not pass the media stream's reader
			// (track_remote.go:153-160). queueVideoPacket tells it only of a
			// packet it finds late, and a resend for the frame still in
			// assembly (an early packet of a paced keyframe, or a marker
			// resent within a frame interval) is not late, so the packet
			// stayed missing and was asked for, and resent, again. Told on
			// every resend, it stops asking, and the resend's quick time
			// counts toward the early retry.
			pub.resendArrived(packet.SequenceNumber)
			// A track signalled by rid has its retransmission SSRC from its
			// first resend on.
			pub.wakeOnRTX()
		}
		if payloadType := uint8(packet.PayloadType); payloadType != pub.payloadType {
			if r.handleIngressCodecChange(pub, payloadType) {
				return
			}
			if payloadType != pub.payloadType {
				// Neither the publication's codec nor one the track moved to.
				continue
			}
		}
		// Skip the clock read for packets noteVideoPacket would ignore anyway.
		if !pub.videoPacketOfKnownFrame(packet) {
			pub.noteVideoPacket(packet, time.Now())
		}
		if pub.paused.Load() {
			if !wasPaused {
				history = videoFrameHistory{}
				wasPaused = true
			}
			continue
		}
		wasPaused = false
		if queueVideoPacket(pub, &frame, &history, frames, packet) {
			if targets := r.videoLossTargets(pub, packet); len(targets) > 0 {
				enqueueVideoFrame(frames, videoFrame{single: packet, repairTargets: targets})
			}
		}
		if pub.keyFrameAfterDrop.Load() && r.dropKeyFrameWanted(pub, time.Now()) {
			r.writeVideoKeyFrame(pub, nil)
		}
	}
}

const videoRTXReadPollInterval = 100 * time.Millisecond

// nextRTXReadPoll is the read deadline of a video loop's next poll: the next
// point of the process's grid of the poll interval (internal/tickgrid). A
// loop polls at least as often as with a deadline one interval from now, and
// every publication's poll expires at the same moment, so the server wakes
// once for all of them.
func nextRTXReadPoll() time.Time {
	return tickgrid.Next(time.Now(), videoRTXReadPollInterval)
}

// videoRTXWakeDelay is how long after a resend is read off the network the
// video read loop is woken to take it. The library's repair reader queues
// the resend for the track only after the interceptors' read has returned
// and the packet has been rewritten (webrtc/v4@v4.2.30
// rtpreceiver.go:707-773). Woken at once, the loop could look before the
// resend is queued, find nothing, and wait the whole poll again.
const videoRTXWakeDelay = time.Millisecond

// wakeOnRTX has the publisher's peer cut the video read loop's wait short
// when a resend comes on the track's retransmission stream. The library
// returns a queued resend only from a read that has not yet started to wait
// for the track's next packet (track_remote.go:153-166), so without a wake a
// resend that comes while the loop waits sits until the camera's next
// packet or the poll: up to a frame interval on a camera, the whole poll on
// a quiet screen share. In that time the request generator, which hears of
// the resend only when the loop reads it (resendArrived), may ask for the
// packet again, and the resend times it keeps to judge early retries are
// read long.
//
// The library knows the retransmission SSRC of a track signalled by SSRC
// from the start; one signalled by rid only, from its first resend
// (rtpreceiver.go:658-667). wakeOnRTX is therefore also called when a late
// packet is read, and sets the waker once the SSRC is known. Only the video
// read loop calls it.
func (p *publication) wakeOnRTX() {
	if p.stopRTXWake != nil || p.source == nil || p.remote == nil {
		return
	}
	rtxSSRC := uint32(p.remote.RtxSSRC())
	if rtxSSRC == 0 {
		return
	}
	remote := p.remote
	// Setting the deadline from the library's goroutine can race the loop's
	// own re-arm after a poll. Either order is harmless: at worst the loop
	// wakes once more for nothing, or this wake is lost and the resend waits
	// for the poll as it did without it.
	p.stopRTXWake = p.source.SetRTXWaker(rtxSSRC, func() {
		_ = remote.SetReadDeadline(time.Now().Add(videoRTXWakeDelay))
	})
}

// stopWakeOnRTX removes the waker wakeOnRTX set, when the read loop ends. A
// publication that replaces this one on the same track (a codec change) may
// already have set its own, which stays.
func (p *publication) stopWakeOnRTX() {
	if p.stopRTXWake != nil {
		p.stopRTXWake()
		p.stopRTXWake = nil
	}
}

func (r *Router) forwardAudio(pub *publication) {
	var readErrors ingressReadErrors
	countReadError := func() { r.audioDrops.ReadErrors.Add(1) }
	for {
		packet, _, err := readIngressPacket(pub)
		if err != nil {
			if readErrors.skip(pub, err, countReadError) {
				continue
			}
			r.reportPublicationReadStop(pub, err)
			return
		}
		readErrors.consecutive = 0
		pub.lastPacketAt.Store(time.Now().UnixNano())
		if pub.paused.Load() {
			continue
		}
		packetBytes := packet.MarshalSize()
		if !pub.limiter.allow(packetBytes) {
			r.audioDrops.Admission.Add(1)
			continue
		}
		r.forwardAudioSized(pub, packet, packetBytes)
	}
}

// ingressMaxConsecutiveReadErrors is how many reads of a publication's track
// in a row may fail, without the track having closed, before its read loop
// ends the publication. A failed read has already consumed its packet, so a
// few bad packets pass in a few reads; only an error that comes back on every
// read (one mediaReadClosed does not know as a closure) reaches the cap, which
// keeps such a read from spinning for the life of the publication.
const ingressMaxConsecutiveReadErrors = 1000

// ingressReadErrors tracks the failed reads of one publication's read loop.
// The loop sets consecutive to 0 after each packet it reads.
type ingressReadErrors struct {
	consecutive int
	logged      bool
}

// skip reports whether the read loop should drop the packet whose read failed
// with err and read on. It returns false, and the loop ends the publication
// through reportPublicationReadStop as before, when the track is closed
// (mediaReadClosed), so a publisher that left is still kept for resume. It
// also returns false on a read deadline: only forwardVideo arms one and
// re-arms it before it calls skip, so for audio it is the deadline
// publication.stop sets, after which every read fails at once.
//
// A packet whose payload type the media engine does not know (the library
// drops it after reading it) is skipped without being counted: it says
// nothing about the transport. Any other error is one packet that could not
// be read, such as one that does not parse: count is called, the first per
// publication is logged as media_ingress_read_error, and after
// ingressMaxConsecutiveReadErrors in a row the publication ends. Before, any
// such packet ended the publication, and the library does not fire OnTrack
// again for the same SSRC, so the tile stayed frozen until the publisher
// reconnected.
func (e *ingressReadErrors) skip(pub *publication, err error, count func()) bool {
	if errors.Is(err, pion.ErrCodecNotFound) {
		return true
	}
	if mediaReadClosed(err) || readTimedOut(err) {
		return false
	}
	count()
	e.consecutive++
	if e.consecutive >= ingressMaxConsecutiveReadErrors {
		return false
	}
	if !e.logged {
		e.logged = true
		attrs := []any{"source_id", pub.sourceID, "role", pub.role, "layer", pub.layer, "error", err}
		if pub.remote != nil {
			attrs = append(attrs, "ssrc", pub.remote.SSRC())
		}
		slog.Default().Warn("media_ingress_read_error", attrs...)
	}
	return true
}

// readTimedOut reports whether a read failed because its deadline passed.
func readTimedOut(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// readIngressPacket reads one RTP packet into the publication's reusable
// buffer instead of the fresh 1500-byte allocation pion's ReadRTP makes per
// packet — at meeting scale that buffer is the single largest source of GC
// churn. Unmarshal aliases the reused buffer for both the payload and the
// header extension payloads (pion rtp's Header.Unmarshal slices extension
// payloads straight out of the input), and the next read overwrites them
// while the frame buffer and mailboxes hold packets asynchronously. The
// decoder copies the bytes into owned storage before parsing. A packet that
// does not parse returns its parse error; the read loops skip it
// (ingressReadErrors).
//
// resent reports whether the packet is a resend that came on the track's
// retransmission stream (isRTXResend).
func readIngressPacket(pub *publication) (packet *rtp.Packet, resent bool, err error) {
	n, attributes, err := pub.remote.Read(pub.readBuf)
	if err != nil {
		return nil, false, err
	}
	packet, err = decodeIngressPacket(pub.readBuf[:n])
	return packet, isRTXResend(attributes), err
}

// isRTXResend reports whether a packet the track returned came on its
// retransmission stream. The library's repair reader rewrites such a packet
// into the media stream's form and marks it with the retransmission SSRC,
// payload type and sequence number (pion/webrtc/v4@v4.2.30
// rtpreceiver.go:755-760); a bandwidth probe is skipped before that
// (rtpreceiver.go:748-753), so only real resends carry the mark. The track
// returns the packet with that map (track_remote.go:153-160), the one the
// repair stream's chain returned for this packet alone, read with nil
// attributes (rtpreceiver.go:707). Looking it up costs no allocation. A
// reader in that chain that handed the same map to every read would make
// this lookup race the repair reader's goroutine, so the inbound RTP
// attributes must not be reused across reads.
func isRTXResend(attributes interceptor.Attributes) bool {
	return attributes.Get(pion.AttributeRtxSsrc) != nil
}

// ingressSmallWire and ingressLargeWire are the wire capacities of the two
// merged ingress size classes. Audio packets use the small class so they do not
// pay for a receive-MTU-sized buffer. The large class is sized for the common
// ~1200-byte video payload plus RTP header and extensions: with the packet
// struct it lands in the 1536-byte allocation class. The struct costs ~290 B,
// so a full receiveMTU array would round up to 1792 B and add ~14% bytes/op for
// those packets. Longer packets fall back to separate allocations.
const (
	ingressSmallWire = 192
	ingressLargeWire = 1232
)

// ingressPacketSmall and ingressPacketLarge keep a packet, room for its first
// header extensions, and a copy of its wire bytes in one allocation. pion's
// Header.Unmarshal reuses Extensions capacity (h.Extensions = h.Extensions[:0]),
// so the extensions of a typical packet need no separate slice growth.
type ingressPacketSmall struct {
	pkt  rtp.Packet
	ext  [4]rtp.Extension
	wire [ingressSmallWire]byte
}

type ingressPacketLarge struct {
	pkt  rtp.Packet
	ext  [4]rtp.Extension
	wire [ingressLargeWire]byte
}

// decodeIngressPacket copies the wire bytes before parsing because Unmarshal
// aliases its input for the payload and header extensions. The returned packet
// remains valid when the next read overwrites the publication's buffer.
//
// The packet, its first extensions, and the copy share one allocation for any
// packet that fits a size class; larger input falls back to separate
// allocations. The copy is capped at its length so an append to a payload can
// never write into the spare bytes of the shared allocation. A packet without
// extensions gets a nil Extensions slice, matching a plain Unmarshal, because
// packets without extensions are forwarded shared to every receiver and spare
// capacity would let an appending interceptor race on ext.
func decodeIngressPacket(wire []byte) (*rtp.Packet, error) {
	var (
		pkt   *rtp.Packet
		ext   []rtp.Extension
		owned []byte
	)
	switch {
	case len(wire) <= ingressSmallWire:
		ip := &ingressPacketSmall{}
		pkt, ext, owned = &ip.pkt, ip.ext[:0], ip.wire[:len(wire):len(wire)]
	case len(wire) <= ingressLargeWire:
		ip := &ingressPacketLarge{}
		pkt, ext, owned = &ip.pkt, ip.ext[:0], ip.wire[:len(wire):len(wire)]
	default:
		pkt, ext, owned = &rtp.Packet{}, nil, make([]byte, len(wire))
	}
	copy(owned, wire)
	pkt.Header.Extensions = ext
	if err := pkt.Unmarshal(owned); err != nil {
		return nil, err
	}
	if len(pkt.Header.Extensions) == 0 {
		pkt.Header.Extensions = nil
	}
	return pkt, nil
}

func (r *Router) reportPublicationReadStop(pub *publication, err error) {
	// Set before the check below so that either this report or a concurrent
	// Register of the resumed peer arms the kept publication's expiry.
	pub.readStopped.Store(true)
	// Write lock: expireKeptPublicationLocked re-arms pub.expiry under r.mu.
	r.mu.Lock()
	stillRegistered := r.pubs[pub.key] == pub
	keep := stillRegistered && r.keepStoppedPublicationLocked(pub)
	if keep {
		if _, held := r.heldSources[pub.sourceID]; !held {
			// Already resumed onto a new peer: wait for the re-publish only so
			// long. While held, the resume's Register arms it instead.
			r.expireKeptPublicationLocked(pub)
		}
	}
	r.mu.Unlock()
	if keep {
		slog.Default().Info("media_publication_kept_for_resume",
			"source_id", pub.sourceID, "role", pub.role, "layer", pub.layer, "error", err)
		return
	}
	if stillRegistered {
		slog.Default().Warn("media_publication_read_stopped",
			"source_id", pub.sourceID,
			"role", pub.role,
			"layer", pub.layer,
			"track_id", pub.trackID,
			"ssrc", pub.remote.SSRC(),
			"error", err,
		)
	}
	r.removePublication(pub)
}

func (r *Router) forwardVideoFrames(pub *publication, frames <-chan videoFrame, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case frame := <-frames:
			if frame.repairTargets == nil && !frame.queuedAt.IsZero() {
				pub.videoDrops.ObserveFrameQueue(len(frames)+1, time.Since(frame.queuedAt))
			}
			// The camera-layer selection can only change per frame, not per
			// packet; resolve the target list and any layer transitions once.
			targets, layerStarts := r.resolveFrameTargets(pub)
			var one [1]*rtp.Packet
			packets := frame.packetList(&one)
			if frame.repairTargets != nil {
				// A duplicate source packet is useful only to receivers whose
				// mailbox dropped it. Recheck current subscriptions and losses:
				// a prior queued repair may already have reached the mailbox.
				now := time.Now()
				eligible := targets[:0]
				for _, target := range targets {
					for _, repairTarget := range frame.repairTargets {
						if target == repairTarget && target.hasVideoLoss(packets[0], now) {
							eligible = append(eligible, target)
							break
						}
					}
				}
				targets = eligible
			}
			if len(targets) == 0 {
				if frame.repairTargets == nil {
					// Nobody was to get this frame, so nobody lost it. A repair
					// with no receiver left to want it is a second copy and
					// says nothing about the stream. The packets are read
					// before they go back to the pool below.
					for _, packet := range packets {
						pub.forwardLoss.skip(packet.SequenceNumber)
					}
					if frame.keyFrame {
						pub.keyFrameWentToNobody(frame.keyFrameStart)
					}
				}
				if frame.recycle {
					pub.framePackets.put(frame.packets)
				}
				for _, receiverID := range layerStarts {
					r.requestVideoKeyFrameForPublication(pub, receiverID)
				}
				continue
			}
			if frame.keyFrame && frame.repairTargets == nil {
				pub.keyFrameForwarded(frame)
			}
			for _, packet := range packets {
				if pub.paused.Load() {
					break
				}
				select {
				case <-stop:
					return
				default:
				}
				if !pub.limiter.waitForBytes(pacedVideoBytes(packet.MarshalSize(), frame.queuedAt), stop) {
					return
				}
				now := time.Now()
				if frame.repairTargets == nil {
					// Repairs go to the few receivers whose mailbox dropped the
					// packet; only the main forward path describes the stream
					// every receiver gets.
					pub.forwardLoss.observe(packet.SequenceNumber, now)
					pub.forwardJitter.observePacket(packet.SequenceNumber, packet.Timestamp, pub.codec.ClockRate, now)
				}
				peak := 0
				observed := false
				for _, target := range targets {
					if frame.repairTargets == nil || target.hasVideoLoss(packet, now) {
						if !target.enqueueVideo(packet) {
							pub.videoDrops.MailboxDrop()
						}
						peak = max(peak, len(target.pending))
						observed = true
					}
				}
				if observed {
					pub.videoDrops.ObserveMailbox(peak)
				}
			}
			if frame.recycle {
				pub.framePackets.put(frame.packets)
			}
			if frame.keyFrame && frame.repairTargets == nil {
				pub.lastKeyFrameSent.Store(time.Now().UnixNano())
			}
			// A receiver just started receiving this publication's layer
			// mid-GOP; ask its publisher for a keyframe so the tile recovers
			// immediately instead of waiting for the next natural keyframe.
			for _, receiverID := range layerStarts {
				r.requestVideoKeyFrameForPublication(pub, receiverID)
			}
		}
	}
}

// A frame that has waited this long for the pacer is late for a live call, and
// the pacer sends it faster to catch up: at one and a half times the rate
// after videoCatchUpAfter, at twice the rate after videoCatchUpFastAfter.
//
// Without this the queue only ever drains at the rate it fills. A sender that
// encodes at exactly the server's limit is a few percent over it once packet
// headers are counted, so the queue grew until it was full and stayed there:
// measured with a browser sharing a moving screen at a 300 kbps limit, every
// frame reached the viewers 12 s late (B22 in docs/network-testing.md). The
// limit still holds for a sender's average; only a backlog, such as the one a
// keyframe leaves behind, is sent above it, and never above twice.
const (
	videoCatchUpAfter     = 250 * time.Millisecond
	videoCatchUpFastAfter = time.Second
)

// pacedVideoBytes is what the pacer charges for a packet of size bytes that
// belongs to a frame queued at queuedAt: less than its size once the frame is
// late, which is what sends it faster.
func pacedVideoBytes(size int, queuedAt time.Time) int {
	if queuedAt.IsZero() {
		return size
	}
	switch waited := time.Since(queuedAt); {
	case waited >= videoCatchUpFastAfter:
		return (size + 1) / 2
	case waited >= videoCatchUpAfter:
		return (size*2 + 2) / 3
	}
	return size
}

func enqueueVideoFrame(queue chan<- videoFrame, frame videoFrame) bool {
	frame.queuedAt = time.Now()
	select {
	case queue <- frame:
		return true
	default:
		return false
	}
}

// forwardAudioPacket fans one audio packet out to every subscriber. Audio
// publications carry no simulcast layer, so no per-receiver selection applies.
func (r *Router) forwardAudioPacket(pub *publication, packet *rtp.Packet) {
	r.forwardAudioSized(pub, packet, packet.MarshalSize())
}

// forwardAudioSized is forwardAudioPacket for a caller that has measured the
// packet; packetBytes must equal packet.MarshalSize(). Each receiver's mailbox
// reuses it instead of measuring the packet again.
func (r *Router) forwardAudioSized(pub *publication, packet *rtp.Packet, packetBytes int) {
	r.mu.RLock()
	if pub.paused.Load() || len(pub.tracks) == 0 {
		r.mu.RUnlock()
		pub.forwardLoss.skip(packet.SequenceNumber)
		return
	}
	targets := pub.targetScratch[:0]
	for _, target := range pub.tracks {
		targets = append(targets, target)
	}
	pub.targetScratch = targets
	r.mu.RUnlock()
	now := time.Now()
	pub.forwardLoss.observe(packet.SequenceNumber, now)
	pub.forwardJitter.observe(packet.Timestamp, pub.codec.ClockRate, now)
	for _, target := range targets {
		if target.audio != nil {
			target.audio.enqueueSized(packet, packetBytes)
			continue
		}
		target.enqueue(packet)
	}
}

// resolveFrameTargets selects the receivers that should currently receive the
// publication's layer and reports the receivers whose layer just changed, so
// their publisher can be asked for a keyframe. The caller is the
// publication's single video pacer goroutine.
func (r *Router) resolveFrameTargets(pub *publication) ([]*publicationTarget, []string) {
	var layerStarts []string
	r.mu.RLock()
	if pub.paused.Load() || len(pub.tracks) == 0 {
		r.mu.RUnlock()
		return nil, nil
	}
	targets := pub.targetScratch[:0]
	if pub.layer == "" {
		for _, target := range pub.tracks {
			targets = append(targets, target)
		}
	} else {
		now := time.Now()
		layers := r.cameraLayerPublicationsLocked(pub)
		for targetID, target := range pub.tracks {
			if r.selectedCameraLayerAmongLocked(&layers, pub.sourceID, targetID, now) != pub.layer {
				// The receiver is receiving another layer right now; clear the
				// marker so returning to this layer requests a fresh keyframe.
				if target.lastSentLayer == pub.layer {
					target.lastSentLayer = ""
				}
				continue
			}
			if target.lastSentLayer != pub.layer {
				target.lastSentLayer = pub.layer
				layerStarts = append(layerStarts, targetID)
			}
			targets = append(targets, target)
		}
	}
	pub.targetScratch = targets
	r.mu.RUnlock()
	return targets, layerStarts
}

// requestVideoKeyFrameForPublication asks one publication's publisher for a
// fresh keyframe for one receiver, with bounded retries.
func (r *Router) requestVideoKeyFrameForPublication(pub *publication, receiverID string) {
	r.mu.Lock()
	request := r.scheduleVideoKeyFrameRetryLocked(pub, receiverID, nil)
	r.mu.Unlock()
	if request == nil || pub.source == nil || pub.remote == nil {
		return
	}
	r.writeFirstVideoKeyFrame(pub, nil)
}

// selectedCameraLayerLocked returns the layer the receiver is on at now. It
// makes three passes, each choosing the layer nearest the receiver's
// preference among the layers that pass accepts:
//  1. strict: hasRecentPacket, so a stale layer must finish its recover window;
//  2. a frame within cameraLayerStallWindow, ignoring the recover window, so a
//     layer that just resumed is taken over one that has been silent longer;
//  3. a frame within cameraLayerFallbackWindow, so a sparse layer still counts
//     while nothing fresher exists.
//
// A receiver is therefore never held back by the recover window alone, and
// never handed a layer silent for longer than a fresher one it could take.
func (r *Router) selectedCameraLayerLocked(pub *publication, receiverID string, now time.Time) string {
	layers := r.cameraLayerPublicationsLocked(pub)
	return r.selectedCameraLayerAmongLocked(&layers, pub.sourceID, receiverID, now)
}

// selectedCameraLayerAmongLocked is selectedCameraLayerLocked for a source whose
// layer publications are already in layers, so a caller that loops over the
// receivers of one frame looks them up once.
func (r *Router) selectedCameraLayerAmongLocked(layers *[len(cameraLayersByQuality)]*publication, sourceID, receiverID string, now time.Time) string {
	preferred := r.cameraLayers[receiverID]
	if !validCameraLayer(preferred) {
		preferred = "medium"
	}
	// A per-source override replaces the receiver's default for that source.
	if override, ok := r.cameraLayerOverrides[receiverID][sourceID]; ok {
		preferred = override
	}
	preferredRank := cameraLayerRank(preferred)
	for pass := 0; pass < 3; pass++ {
		if layer := nearestCameraLayer(layers, receiverID, now, preferredRank, pass); layer != "" {
			return layer
		}
	}
	return ""
}

// cameraLayerPublicationsLocked returns the publication of each layer of pub's
// camera source by rank, nil where the layer is not published. The caller must
// hold r.mu, and the result is valid only while it does.
func (r *Router) cameraLayerPublicationsLocked(pub *publication) (layers [len(cameraLayersByQuality)]*publication) {
	for rank := range layers {
		layers[rank] = r.pubs[pub.layerKeys[rank]]
	}
	return layers
}

// cameraLayerLive reports whether a candidate layer passes the liveness check
// of the given selectedCameraLayerLocked pass (0, 1 or 2 in that order).
func cameraLayerLive(p *publication, now time.Time, pass int) bool {
	switch pass {
	case 0:
		return p.hasRecentPacket(now)
	case 1:
		return p.hasFrameWithinStall(now)
	default:
		return p.hasFrameWithin(now)
	}
}

// nearestCameraLayer returns the layer nearest the receiver's preferred
// one among the source's layer publications that pass the liveness check for
// pass, or "" when none does.
func nearestCameraLayer(layers *[len(cameraLayersByQuality)]*publication, receiverID string, now time.Time, preferredRank int, pass int) string {
	selected := ""
	selectedDistance := len(cameraLayersByQuality)
	selectedRank := len(cameraLayersByQuality)
	for rank, layer := range cameraLayersByQuality {
		candidate := layers[rank]
		if candidate == nil || !cameraLayerLive(candidate, now, pass) || candidate.tracks[receiverID] == nil {
			continue
		}
		distance := rank - preferredRank
		if distance < 0 {
			distance = -distance
		}
		if distance < selectedDistance || (distance == selectedDistance && rank < selectedRank) {
			selected = layer
			selectedDistance = distance
			selectedRank = rank
		}
	}
	return selected
}

var cameraLayersByQuality = [...]string{"low", "medium", "high"}

func cameraLayerRank(layer string) int {
	for rank, candidate := range cameraLayersByQuality {
		if candidate == layer {
			return rank
		}
	}
	return len(cameraLayersByQuality)
}

// staleVideoTimestampWindow is how far behind the newest RTP timestamp a
// packet may be and still count as a resend: 10 s at the 90 kHz video clock.
// A larger step back is a new timestamp base, not a resend.
const staleVideoTimestampWindow = 10 * 90000

// videoPacketOfKnownFrame reports whether noteVideoPacket ignores packet: it
// belongs to the newest frame seen, or to one less than
// staleVideoTimestampWindow behind it (a resend or probe). Only the read loop
// calls it.
func (pub *publication) videoPacketOfKnownFrame(packet *rtp.Packet) bool {
	if !pub.hasNewestTimestamp {
		return false
	}
	behind := int32(pub.newestTimestamp - packet.Timestamp)
	return behind >= 0 && behind < staleVideoTimestampWindow
}

// noteVideoPacket stamps lastPacketAt only for a packet of a frame newer than
// every one before it. A browser whose encoder stopped a simulcast layer for
// its bandwidth estimate can keep sending that layer's recent packets again
// as bandwidth probes: about 20 a second of 658 bytes, with no new frame.
// Counting those kept the dead layer "live", so a receiver that preferred it
// got neither it nor the layer below, and its tile showed nothing (the "0 px"
// failure of simulcast-mixed-room in docs/network-testing.md).
func (pub *publication) noteVideoPacket(packet *rtp.Packet, now time.Time) {
	if pub.videoPacketOfKnownFrame(packet) {
		return
	}
	pub.newestTimestamp = packet.Timestamp
	pub.hasNewestTimestamp = true
	last := pub.lastPacketAt.Load()
	if last == 0 {
		// The publication's first frame starts its first run.
		pub.frameRunStart.Store(now.UnixNano())
	} else if clockDistance(now, last) > int64(cameraLayerStallWindow) {
		// The layer had stopped: this frame starts a new run of frames. The
		// run that ended sets the window this one must last first.
		pub.settleRecoverWindow(last)
		pub.frameRunStart.Store(now.UnixNano())
		pub.recovering.Store(true)
		// The frames after a whole-frame gap build on a reference the
		// receivers no longer have, so the layer's receivers need a keyframe
		// (the same repair as a dropped frame; the read loop sends it, rate
		// limited). Only simulcast layers: a screen share that is idle for
		// over a second would otherwise cost a keyframe per idle gap.
		if pub.layer != "" {
			pub.keyFrameAfterDrop.Store(true)
		}
	}
	pub.lastPacketAt.Store(now.UnixNano())
}

// hasFrameWithinStall reports whether a video layer delivered a new frame
// within cameraLayerStallWindow of now, ignoring the recover window.
func (pub *publication) hasFrameWithinStall(now time.Time) bool {
	return pub.frameWithin(now, cameraLayerStallWindow)
}

// hasFrameWithin reports whether a video layer delivered a new frame within
// cameraLayerFallbackWindow of now, ignoring the stall and recover windows.
func (pub *publication) hasFrameWithin(now time.Time) bool {
	return pub.frameWithin(now, cameraLayerFallbackWindow)
}

// frameWithin reports whether a video layer delivered a new frame within window
// of now.
func (pub *publication) frameWithin(now time.Time, window time.Duration) bool {
	lastPacketAt := pub.lastPacketAt.Load()
	return lastPacketAt != 0 && now.UnixNano()-lastPacketAt <= int64(window)
}

// settleRecoverWindow sets the recover window the next resumed run of a video
// layer must last, as the run that ended at last closes. A run live for
// cameraLayerStableWindow resets the window to cameraLayerRecoverWindow. A
// resumed run that lasted its whole window and then went stale within
// cameraLayerFlapWindow of becoming live is a flap: the window doubles, up to
// cameraLayerRecoverMax. Only the read loop calls it, before it stores the
// next run's frameRunStart.
func (pub *publication) settleRecoverWindow(last int64) {
	runStart := pub.frameRunStart.Load()
	if runStart == 0 || last <= runStart {
		return
	}
	runLength := last - runStart
	window := pub.recoverWindowDuration()
	switch {
	case runLength >= int64(cameraLayerStableWindow):
		pub.recoverWindow.Store(0)
	case pub.recovering.Load() && runLength >= int64(window) &&
		runLength-int64(window) <= int64(cameraLayerFlapWindow):
		pub.recoverWindow.Store(int64(min(2*window, cameraLayerRecoverMax)))
	}
}

// recoverWindowDuration is the recover window the layer's current run must
// last: cameraLayerRecoverWindow unless a flapping layer has backed off.
func (pub *publication) recoverWindowDuration() time.Duration {
	if window := pub.recoverWindow.Load(); window != 0 {
		return time.Duration(window)
	}
	return cameraLayerRecoverWindow
}

// hasRecentPacket reports whether a video layer is live at now under the
// strict rule: it has a frame within cameraLayerStallWindow, and if it went
// stale before, its current run of frames has lasted the layer's recover
// window (recoverWindowDuration). Audio and hand-stamped test publications
// never set recovering, so they are live as soon as lastPacketAt is recent.
func (pub *publication) hasRecentPacket(now time.Time) bool {
	if !pub.frameWithin(now, cameraLayerStallWindow) {
		return false
	}
	if !pub.recovering.Load() {
		return true
	}
	return now.UnixNano()-pub.frameRunStart.Load() >= int64(pub.recoverWindowDuration())
}

type videoFrameBuffer struct {
	timestamp        uint32
	lastTimestamp    uint32
	packets          []*rtp.Packet
	bytes            int
	lastSequence     uint16
	consecutive      bool
	active           bool
	dropping         bool
	hasLastTimestamp bool
	// oversized counts frames given up for exceeding the buffer limits; it
	// survives the resets between frames.
	oversized uint32
	// discarded counts frames that a newer timestamp pushed out before their
	// marker arrived (their last packet lost on the way up, or late). It
	// survives the resets between frames too.
	discarded uint32
	// pushedOut holds the packets of the latest such frame until
	// queueVideoPacket takes them (takePushedOut) and forwards the frame
	// without its end; pushedOutOrdered is whether they are in sequence
	// order. Both survive the resets between frames.
	pushedOut        []*rtp.Packet
	pushedOutOrdered bool
	// lastFramePackets is the packet count of the latest complete frame, used
	// to size the next frame's packet slice. It survives the resets too.
	lastFramePackets int
	// packetPool supplies the packet slices of new frames. It survives resets.
	packetPool framePacketPool
}

// framePacketPoolSize bounds the spare frame packet slices a publication keeps.
const framePacketPoolSize = 8

// framePacketPool is a per-publication free list of frame packet slices. A
// slice is taken when a frame starts and returned by the pacer once the frame
// has been forwarded. Only packet pointers leave a frame, so a returned slice
// has no other holder. A nil pool allocates every slice.
type framePacketPool chan []*rtp.Packet

// get returns an empty slice with at least capacity room, reusing a spare when
// one is available.
func (p framePacketPool) get(capacity int) []*rtp.Packet {
	select {
	case packets := <-p:
		if cap(packets) >= capacity {
			return packets[:0]
		}
	default:
	}
	return make([]*rtp.Packet, 0, capacity)
}

// put clears a slice so its packets can be collected, then keeps it for reuse
// if the pool has room. The caller must not touch the slice afterwards.
func (p framePacketPool) put(packets []*rtp.Packet) {
	if cap(packets) == 0 {
		return
	}
	clear(packets)
	select {
	case p <- packets[:0]:
	default:
	}
}

type videoFrame struct {
	packets []*rtp.Packet
	// single is the packet of a one-packet repair frame that has no packets
	// slice. Storing the pointer here avoids allocating a slice per repair;
	// packetList builds the slice on the caller's stack.
	single        *rtp.Packet
	repairTargets []*publicationTarget
	// queuedAt is when the frame entered the pacing queue (enqueueVideoFrame).
	queuedAt time.Time
	// keyFrame marks a frame whose first packet starts a keyframe.
	keyFrame bool
	// keyFrameStart is the publication's lastKeyFrameStart as the read loop
	// queued the frame: for a keyframe, when this one started to arrive. It
	// tells the pacer which keyframe it holds (keyFrameWentToNobody).
	keyFrameStart int64
	// recycle marks packets as a slice from the frame buffer's pool, which the
	// pacer returns once the frame has been forwarded.
	recycle bool
}

// packetList returns the frame's packets. A frame built with single has no
// packets slice; its one packet is placed in one, so the caller's array holds
// the slice and nothing escapes to the heap.
func (f videoFrame) packetList(one *[1]*rtp.Packet) []*rtp.Packet {
	if f.packets != nil || f.single == nil {
		return f.packets
	}
	one[0] = f.single
	return one[:]
}

// add returns a complete video frame only after its marker packet arrives.
// A timestamp change before the marker pushes the previous frame out: it is
// counted in discarded and its packets are kept in pushedOut, for
// queueVideoPacket to forward without the end that did not come.
func (f *videoFrameBuffer) add(packet *rtp.Packet) ([]*rtp.Packet, int, bool) {
	if !f.active {
		if f.hasLastTimestamp && !rtpTimestampAfter(packet.Timestamp, f.lastTimestamp) {
			return nil, 0, false
		}
		f.start(packet.Timestamp)
	} else if f.timestamp != packet.Timestamp {
		if !rtpTimestampAfter(packet.Timestamp, f.timestamp) {
			return nil, 0, false
		}
		if !f.dropping && len(f.packets) > 0 {
			f.discarded++
			// Only the latest is kept; queueVideoPacket takes it after
			// every add, so an older one here was never wanted.
			f.packetPool.put(f.pushedOut)
			f.pushedOut, f.pushedOutOrdered = f.packets, f.consecutive
			f.packets = nil
		}
		f.start(packet.Timestamp)
	}

	if !f.dropping {
		if len(f.packets) > 0 {
			// The common in-order case cannot contain a duplicate: a frame is
			// limited to maxFramePackets, far fewer than a sequence number cycle.
			if !f.consecutive || packet.SequenceNumber != f.lastSequence+1 {
				f.consecutive = false
				if framePacketDuplicate(f.packets, packet.SequenceNumber) {
					return nil, 0, false
				}
			}
		}
		packetBytes := packet.MarshalSize()
		if packetBytes > maxVideoFrameBufferBytes-f.bytes || len(f.packets) >= maxFramePackets {
			f.packetPool.put(f.packets)
			f.packets = nil
			f.bytes = 0
			f.dropping = true
			f.oversized++
		} else {
			if f.packets == nil {
				// The slice is handed to the pacer channel, so it is owned by
				// the frame until forwardVideoFrames returns it to the pool.
				f.packets = f.packetPool.get(max(initialFramePacketCapacity, min(f.lastFramePackets, maxFramePackets)))
			}
			f.packets = append(f.packets, packet)
			f.bytes += packetBytes
			f.lastSequence = packet.SequenceNumber
		}
	}
	if !packet.Marker {
		return nil, 0, false
	}

	packets, frameBytes, complete := f.packets, f.bytes, !f.dropping
	frameTimestamp := f.timestamp
	// While consecutive holds, every buffered packet followed its predecessor
	// in sequence order, so the frame is already sorted.
	ordered := f.consecutive
	lastFramePackets := f.lastFramePackets
	if complete {
		lastFramePackets = len(packets)
	}
	lastTimestamp, hasLastTimestamp := frameTimestamp, true
	*f = videoFrameBuffer{
		lastTimestamp: lastTimestamp, hasLastTimestamp: hasLastTimestamp, oversized: f.oversized, discarded: f.discarded,
		pushedOut: f.pushedOut, pushedOutOrdered: f.pushedOutOrdered,
		lastFramePackets: lastFramePackets, packetPool: f.packetPool,
	}
	if !complete {
		return nil, 0, false
	}
	if len(packets) > 1 && !ordered {
		sortFramePackets(packets)
	}
	return packets, frameBytes, true
}

// takePushedOut hands over the packets of the frame a newer timestamp pushed
// out before its marker arrived, in sequence order, or nil. The caller owns
// the slice.
func (f *videoFrameBuffer) takePushedOut() []*rtp.Packet {
	packets := f.pushedOut
	if len(packets) > 1 && !f.pushedOutOrdered {
		sortFramePackets(packets)
	}
	f.pushedOut = nil
	return packets
}

// framePacketDuplicate reports whether the sequence was already buffered for
// the current frame (a retransmission). Frames are capped at maxFramePackets
// packets, so the linear scan stays trivially cheap.
func framePacketDuplicate(packets []*rtp.Packet, sequence uint16) bool {
	for _, packet := range packets {
		if packet.SequenceNumber == sequence {
			return true
		}
	}
	return false
}

// sortFramePackets orders a frame's packets by sequence number with wraparound
// using an insertion sort; frames are bounded to maxFramePackets packets.
func sortFramePackets(packets []*rtp.Packet) {
	for i := 1; i < len(packets); i++ {
		packet := packets[i]
		j := i - 1
		for j >= 0 && int16(packets[j].SequenceNumber-packet.SequenceNumber) > 0 {
			packets[j+1] = packets[j]
			j--
		}
		packets[j+1] = packet
	}
}

func (f *videoFrameBuffer) start(timestamp uint32) {
	lastTimestamp, hasLastTimestamp := f.lastTimestamp, f.hasLastTimestamp
	// A frame given up as too large was never handed to the pacer, so its
	// slice goes back to the pool. (A frame pushed out without its marker
	// has moved to pushedOut by now.)
	f.packetPool.put(f.packets)
	*f = videoFrameBuffer{
		oversized:        f.oversized,
		discarded:        f.discarded,
		pushedOut:        f.pushedOut,
		pushedOutOrdered: f.pushedOutOrdered,
		lastFramePackets: f.lastFramePackets,
		packetPool:       f.packetPool,
		timestamp:        timestamp,
		lastTimestamp:    lastTimestamp,
		consecutive:      true,
		active:           true,
		hasLastTimestamp: hasLastTimestamp,
	}
}

func rtpTimestampAfter(timestamp, previous uint32) bool {
	return int32(timestamp-previous) > 0
}

// bitrateLimiter meters bytes per second with a short burst allowance.
type bitrateLimiter struct {
	mu     sync.Mutex
	rate   float64
	tokens float64
	last   time.Time
	now    func() time.Time
	// Audio retains bounded catch-up credit while video keeps its short burst.
	burstWindow time.Duration
	initialized bool
	// pacerTimer is owned by the publication's single pacer goroutine and
	// reused across waitForBytes calls instead of allocating one per packet.
	pacerTimer *time.Timer
	maxFPS     int
	haveFrame  bool
	// nextFrameDue is the RTP timestamp at which the FPS gate's schedule
	// expects the next frame; see allowFrame.
	nextFrameDue        uint32
	currentFrame        uint32
	currentFrameAllowed bool
}

func newBitrateLimiter(rate int) *bitrateLimiter {
	return newBitrateLimiterAt(rate, time.Now)
}

func newBitrateLimiterAt(rate int, now func() time.Time) *bitrateLimiter {
	current := now()
	limiter := &bitrateLimiter{now: now, last: current}
	limiter.setRate(rate)
	return limiter
}

func (l *bitrateLimiter) burstLocked() float64 {
	if l.burstWindow > 0 {
		return l.rate * l.burstWindow.Seconds()
	}
	return max(l.rate/10, 1200)
}

func (l *bitrateLimiter) setRate(rate int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refillLocked()
	if rate <= 0 {
		l.rate = 0
		l.tokens = 0
		l.initialized = true
		return
	}
	l.rate = float64(rate)
	burst := l.burstLocked()
	if l.tokens > burst {
		l.tokens = burst
	}
	if !l.initialized || (l.burstWindow == 0 && l.tokens == 0) {
		l.tokens = burst
	}
	l.initialized = true
}

func (l *bitrateLimiter) allow(bytes int) bool {
	if bytes <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rate <= 0 {
		return true
	}
	l.refillLocked()
	if float64(bytes) > l.tokens {
		return false
	}
	l.tokens -= float64(bytes)
	return true
}

// waitForBytes paces a packet until the configured byte budget can admit it.
// The timer is reused across waits: it belongs to the publication's single
// pacer goroutine (setRate/setFPS touch no timer state), so a fresh
// time.NewTimer per paced packet — tens of thousands per second under load —
// is pure garbage.
func (l *bitrateLimiter) waitForBytes(bytes int, stop <-chan struct{}) bool {
	if bytes <= 0 {
		return true
	}
	for {
		l.mu.Lock()
		if l.rate <= 0 {
			l.mu.Unlock()
			return true
		}
		l.refillLocked()
		if l.tokens >= float64(bytes) {
			l.tokens -= float64(bytes)
			l.mu.Unlock()
			return true
		}
		deficit := float64(bytes) - l.tokens
		rate := l.rate
		burst := rate / 10
		if burst < 1200 {
			burst = 1200
		}
		oversizedPacket := float64(bytes) > burst
		if oversizedPacket {
			deficit = burst - l.tokens
		}
		wait := time.Duration(deficit / rate * float64(time.Second))
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		l.mu.Unlock()

		if l.pacerTimer == nil {
			l.pacerTimer = time.NewTimer(wait)
		} else {
			l.pacerTimer.Reset(wait)
		}
		select {
		case <-stop:
			if !l.pacerTimer.Stop() {
				select {
				case <-l.pacerTimer.C:
				default:
				}
			}
			return false
		case <-l.pacerTimer.C:
		}
		if oversizedPacket {
			l.mu.Lock()
			l.refillLocked()
			l.tokens -= float64(bytes)
			l.mu.Unlock()
			return true
		}
	}
}

func (l *bitrateLimiter) setFPS(fps int) {
	l.mu.Lock()
	l.maxFPS = fps
	l.haveFrame = false
	l.mu.Unlock()
}

func (l *bitrateLimiter) allowFrame(timestamp uint32) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.maxFPS <= 0 {
		return true
	}
	if l.haveFrame && l.currentFrame == timestamp {
		return l.currentFrameAllowed
	}

	// The gate keeps a schedule rather than a minimum gap. Each passed frame
	// books the next slot one frame interval later, and a frame passes when it
	// reaches its slot within a quarter of an interval. Capture jitter around
	// the cap then moves frames within the slack instead of failing every
	// short gap (B4 in docs/network-testing.md: a source at exactly the cap
	// with ±1 ms jitter lost half its frames), while a faster source still
	// cannot pass more than one frame per interval on average.
	allowed := true
	minTicks := uint32(90000 / l.maxFPS)
	slack := minTicks / 4
	if l.haveFrame && minTicks > 0 {
		early := int32(l.nextFrameDue - timestamp)
		switch {
		case early > int32(90000):
			// More than a second behind its slot: the source restarted its
			// timestamps. Start a new schedule rather than block it.
			l.nextFrameDue = timestamp + minTicks
		case early > int32(slack):
			allowed = false
		default:
			due := l.nextFrameDue
			if int32(timestamp-slack-due) > 0 {
				// Late (a gap in the source): never bank the missed slots.
				due = timestamp - slack
			}
			l.nextFrameDue = due + minTicks
		}
	} else {
		l.nextFrameDue = timestamp + minTicks
	}
	l.haveFrame = true
	l.currentFrame = timestamp
	l.currentFrameAllowed = allowed
	return allowed
}

func (l *bitrateLimiter) refillLocked() {
	current := l.now()
	if current.Before(l.last) {
		if l.burstWindow == 0 {
			l.last = current
		}
		return
	}
	if l.rate > 0 {
		burst := l.burstLocked()
		l.tokens += current.Sub(l.last).Seconds() * l.rate
		if l.tokens > burst {
			l.tokens = burst
		}
	}
	l.last = current
}

func (r *Router) removePublication(pub *publication) {
	offers := make(map[string]Offerer)
	var ops []pendingTrackOp
	r.mu.Lock()
	if current, exists := r.pubs[pub.key]; exists && current == pub {
		r.removePublicationLocked(pub, offers, &ops)
		delete(r.pubs, pub.key)
	}
	r.mu.Unlock()
	r.applyTrackOps(ops)
	dispatchOffers(offers)
}

// removePublicationLocked detaches a publication's outgoing tracks. The
// caller must hold r.mu; offers are collected keyed by receiver so a
// replace-and-resubscribe sequence produces one renegotiation per receiver,
// and RemoveTrack operations are queued for application after the lock is
// released. Callers must apply the queued ops via applyTrackOps.
func (r *Router) removePublicationLocked(pub *publication, offers map[string]Offerer, ops *[]pendingTrackOp) {
	pub.stop()
	r.cancelVideoKeyFrameRetriesForPublicationLocked(pub)
	for targetID, sender := range pub.senders {
		if peer := r.peers[targetID]; peer != nil {
			if sender != nil {
				*ops = append(*ops, pendingTrackOp{peer: peer, sender: sender})
			}
			if offerer := r.offerers[targetID]; offerer != nil {
				offers[targetID] = offerer
			}
		}
		r.removeTargetLocked(pub, targetID)
	}
}

// AddPublicationFixture registers an empty publication for a source and role
// without a live media path. It forwards nothing and is removed by the
// ordinary teardown paths; it exists so other packages can test teardown
// behavior end to end.
func (r *Router) AddPublicationFixture(sourceID string, role SourceRole) {
	key := publicationKey(sourceID, role, "")
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.pubs[key]; exists {
		return
	}
	r.pubs[key] = &publication{
		key:      key,
		sourceID: sourceID,
		role:     role,
		tracks:   make(map[string]*publicationTarget),
		senders:  make(map[string]*pion.RTPSender),
	}
}

// HasPublication reports whether any publication is registered for the
// source and role.
// PublicationSource returns the peer connection a source's role is currently
// published from, or nil when it is not published. Like HasPublication it
// lets other packages observe a publication swap end to end.
func (r *Router) PublicationSource(sourceID string, role SourceRole) *webrtc.Peer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, pub := range r.pubs {
		if pub.sourceID == sourceID && pub.role == role {
			return pub.source
		}
	}
	return nil
}

func (r *Router) HasPublication(sourceID string, role SourceRole) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, pub := range r.pubs {
		if pub.sourceID == sourceID && pub.role == role {
			return true
		}
	}
	return false
}
