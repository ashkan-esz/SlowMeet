package media

import (
	"context"
	"sync"
	"testing"
	"time"

	internalwebrtc "SlowMeet/internal/webrtc"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

// A keyframe counts as on its way from the arrival of its first packet until
// the pacer has passed it on, and holds further keyframe requests back for
// that time (keyFrameComing, keyFrameInTransit). The tests in this file are
// about the keyframe whose first packet reaches the server after the rest of
// it, lost on the publisher's upload and sent again: the frame went out
// without it, and the packet follows as a frame of its own. Recorded as
// arriving and never as passed on, such a keyframe held every request on the
// publication back for keyFrameArrivalLimit.

// deliver runs the pacer until the receiver holds count packets, which must be
// everything queued: the pacer then has also recorded what it passed on.
func (f *keyFrameFeed) deliver(t *testing.T, target *publicationTarget, count int) {
	t.Helper()
	f.runPacer(t, func() bool { return len(target.pending) >= count })
	if got := len(target.pending); got != count || len(f.frames) != 0 {
		t.Fatalf("the receiver holds %d packets with %d frames still queued, want %d and none", got, len(f.frames), count)
	}
}

// heldBackFor is how much longer the recorded arrival of a keyframe would go
// on holding requests back.
func (f *keyFrameFeed) heldBackFor(now time.Time) time.Duration {
	started := f.pub.lastKeyFrameStart.Load()
	return (time.Duration(started) + keyFrameArrivalLimit - time.Duration(now.UnixNano())).Round(time.Millisecond)
}

// expectNothingOnItsWay checks that no keyframe is waited for.
func (f *keyFrameFeed) expectNothingOnItsWay(t *testing.T, when string) {
	t.Helper()
	now := time.Now()
	if f.pub.keyFrameComing(now, now.UnixNano()) {
		t.Errorf("%s: a keyframe counts as on its way to the receivers, for another %v", when, f.heldBackFor(now))
	}
	if f.pub.keyFrameInTransit(now) {
		t.Errorf("%s: a keyframe counts as in transit, for another %v", when, f.heldBackFor(now))
	}
}

// expectNewReceiverIsServed checks that a receiver that subscribes now gets a
// keyframe: the server's first request goes out at once, the repeats go on
// until a keyframe comes, and the receiver's own request is passed on.
func (f *keyFrameFeed) expectNewReceiverIsServed(t *testing.T) {
	t.Helper()
	const receiverID = "subscribes afterwards"
	asked := f.pub.lastKeyFrameRequest.Load()
	viewer := f.subscribe(receiverID)
	f.router.RequestVideoKeyFrame(receiverID)
	if f.pub.lastKeyFrameRequest.Load() == asked {
		t.Errorf("a new receiver's first keyframe request was not sent to the publisher; held back for another %v",
			f.heldBackFor(time.Now()))
	}
	if !f.seriesContinues(t) {
		t.Error("a new receiver's request series ended as answered by a keyframe it never got")
	}
	// A second later: past the settle time of a keyframe just sent, and clear
	// of the shared request budget the lines above used.
	route := &feedbackRoute{pub: f.pub, videoTarget: viewer}
	if later := time.Now().Add(time.Second); !route.keyFrameRequestAllowed(later) {
		t.Errorf("a receiver's own keyframe request a second later was refused; held back for another %v", f.heldBackFor(later))
	}
}

// expectKeyFrameGoneOut checks what holds once a keyframe is with the
// receivers: it is recorded as passed on, a request is refused only for the
// settle time of any keyframe just sent, and nothing else waits for it.
func (f *keyFrameFeed) expectKeyFrameGoneOut(t *testing.T) {
	t.Helper()
	started, forwarded, sent := f.pub.lastKeyFrameStart.Load(), f.pub.lastKeyFrameForward.Load(), f.pub.lastKeyFrameSent.Load()
	if forwarded < started || sent < forwarded || sent == 0 {
		t.Errorf("the keyframe went out and is recorded as started %d, forwarded %d, sent %d: want all three, in that order",
			started, forwarded, sent)
	}
	if now := time.Now(); f.pub.keyFrameComing(now, now.UnixNano()) {
		t.Errorf("the keyframe went out and still counts as on its way, for another %v", f.heldBackFor(now))
	}
	if sent != 0 {
		if !f.pub.keyFrameInTransit(time.Unix(0, sent).Add(time.Millisecond)) {
			t.Error("a keyframe sent a millisecond ago is not reported as in transit")
		}
		if f.pub.keyFrameInTransit(time.Unix(0, sent).Add(keyFrameSettle)) {
			t.Errorf("the keyframe still counts as in transit once the settle time is over, for another %v",
				f.heldBackFor(time.Unix(0, sent).Add(keyFrameSettle)))
		}
	}
	f.expectNewReceiverIsServed(t)
}

// The keyframe's packets reach the server as 2, 3 and then 1. The frame goes
// out at its marker without waiting, and the first packet follows it. From
// then on the keyframe is with the receivers, and whoever comes next must be
// able to have one asked for.
func TestKeyFrameWhoseFirstPacketCameLateHasGoneOut(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t, "viewer")
	viewer := feed.pub.tracks["viewer"]
	keyFrame := vp8TestFrame(9_000, 100, 3, true)
	feed.arrive(keyFrame[1:]...)
	feed.deliver(t, viewer, 2)
	feed.expectNothingOnItsWay(t, "a frame without its first packet went out")

	feed.arrive(keyFrame[0])
	// Unchanged: while the packet that makes it a keyframe waits for the
	// pacer, a second keyframe must not be asked for (B23).
	if now := time.Now(); !feed.pub.keyFrameComing(now, now.UnixNano()) || !feed.pub.keyFrameInTransit(now) {
		t.Error("a keyframe whose late first packet waits for the pacer is not reported as on its way")
	}
	feed.deliver(t, viewer, 3)
	// A second copy of the resend is dropped and changes nothing.
	feed.arrive(keyFrame[0])
	if len(feed.frames) != 0 {
		t.Fatal("the second copy of the late first packet was passed on again")
	}
	feed.expectKeyFrameGoneOut(t)
	if got := feed.pub.videoDrops.Snapshot().KeyFrames; got != 1 {
		t.Errorf("keyframes counted = %d, want 1", got)
	}
}

// The request that asked for the keyframe was made before any of it went out,
// and is answered by it: the repeats stop (each one costs another keyframe,
// B23). A receiver that subscribed between the frame and its late first
// packet has that one packet of the keyframe and no more; its request is not
// answered, and the repeats for it go on.
func TestKeyFrameWhoseFirstPacketCameLateAnswersOnlyRequestsMadeBeforeIt(t *testing.T) {
	t.Parallel()
	t.Run("the request that asked for it", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		viewer := feed.pub.tracks["viewer"]
		feed.router.RequestVideoKeyFrameForPublisher("publisher")
		_, request := onlyVideoKeyFrameRetry(t, feed.router)
		time.Sleep(time.Millisecond)

		keyFrame := vp8TestFrame(9_000, 100, 3, true)
		feed.arrive(keyFrame[1:]...)
		feed.deliver(t, viewer, 2)
		time.Sleep(time.Millisecond)
		feed.arrive(keyFrame[0])
		feed.deliver(t, viewer, 3)

		if !feed.pub.keyFrameComing(time.Now(), request.startedAt) {
			t.Error("the keyframe that went out is not seen by the request that asked for it")
		}
		if feed.seriesContinues(t) {
			t.Error("the request was repeated after its keyframe went out")
		}
	})
	t.Run("a request made between the frame and its first packet", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		viewer := feed.pub.tracks["viewer"]
		keyFrame := vp8TestFrame(9_000, 100, 3, true)
		feed.arrive(keyFrame[1:]...)
		feed.deliver(t, viewer, 2)
		time.Sleep(time.Millisecond)

		between := feed.subscribe("between")
		feed.router.RequestVideoKeyFrame("between")
		if feed.pub.lastKeyFrameRequest.Load() == 0 {
			t.Fatal("the first request of a receiver that subscribed after the frame went out was not sent")
		}
		time.Sleep(time.Millisecond)
		feed.arrive(keyFrame[0])
		feed.deliver(t, viewer, 3)
		if got := len(between.pending); got != 1 {
			t.Fatalf("the receiver that subscribed after the frame went out holds %d packets of the keyframe, want its first only", got)
		}

		if !feed.seriesContinues(t) {
			t.Error("the request of a receiver that got one packet of the keyframe ended as answered")
		}
		route := &feedbackRoute{pub: feed.pub, videoTarget: between}
		if later := time.Now().Add(time.Second); !route.keyFrameRequestAllowed(later) {
			t.Errorf("that receiver's own keyframe request a second later was refused; held back for another %v", feed.heldBackFor(later))
		}
	})
}

// A whole keyframe is lost on the upload and sent again after the frame behind
// it went out (the path of B26 in docs/network-testing.md): every packet of it
// is passed on late, as a frame of its own. It has gone out all the same.
func TestKeyFrameLostWholeAndResentHasGoneOut(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t, "viewer")
	viewer := feed.pub.tracks["viewer"]
	feed.arrive(vp8TestFrame(6_000, 100, 1, false)...)
	keyFrame := vp8TestFrame(9_000, 101, 3, true)
	feed.arrive(vp8TestFrame(12_000, 104, 1, false)...)
	feed.deliver(t, viewer, 2)

	feed.arrive(keyFrame...)
	if len(feed.frames) != len(keyFrame) {
		t.Fatalf("frames queued = %d, want the keyframe's %d resent packets", len(feed.frames), len(keyFrame))
	}
	feed.deliver(t, viewer, 5)
	feed.expectKeyFrameGoneOut(t)
	if got := feed.pub.videoDrops.Snapshot().KeyFrames; got != 1 {
		t.Errorf("keyframes counted = %d, want 1", got)
	}
}

// The late first packet goes out when nobody receives the publication. As for
// a whole keyframe that went to nobody (B37), it is gone, and it is not
// recorded as passed on either.
func TestKeyFrameLateFirstPacketThatNobodyReceivedIsNotComing(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t)
	keyFrame := vp8TestFrame(9_000, 100, 3, true)
	feed.arrive(keyFrame[1:]...)
	feed.runPacer(t, feed.queueEmpty)
	feed.arrive(keyFrame[0])
	if len(feed.frames) != 1 {
		t.Fatalf("frames queued = %d, want the late first packet", len(feed.frames))
	}
	feed.runPacer(t, feed.queueEmpty)

	feed.expectNothingOnItsWay(t, "the late first packet went to nobody")
	if forwarded, sent := feed.pub.lastKeyFrameForward.Load(), feed.pub.lastKeyFrameSent.Load(); forwarded != 0 || sent != 0 {
		t.Errorf("a keyframe that went to nobody is recorded as forwarded at %d and sent at %d", forwarded, sent)
	}
	feed.expectNewReceiverIsServed(t)
}

// A late first packet that is not passed on says nothing about a keyframe on
// its way: none of these keyframes will reach the receivers, so none may be
// waited for.
func TestKeyFrameLateFirstPacketNotPassedOnIsNotComing(t *testing.T) {
	t.Parallel()
	t.Run("its frame was thrown away by the frame-rate limit", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		feed.pub.limiter.setFPS(10)
		feed.arrive(vp8TestFrame(9_000, 100, 1, false)...)
		// A ninetieth of the frame interval later: the limit refuses it.
		keyFrame := vp8TestFrame(9_100, 101, 3, true)
		feed.arrive(keyFrame[1:]...)
		if got := feed.pub.videoDrops.Snapshot().FramesFPSLimit; got != 1 {
			t.Fatalf("frames refused by the frame-rate limit = %d, want the keyframe", got)
		}
		feed.arrive(keyFrame[0])
		if len(feed.frames) != 1 {
			t.Fatalf("frames queued = %d, want only the frame before the keyframe", len(feed.frames))
		}
		feed.expectNothingOnItsWay(t, "the first packet of a frame the server threw away came late")
		feed.expectNewReceiverIsServed(t)
	})
	t.Run("nothing went out before it", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		// The stream's first frame is lost whole; no receiver has anything
		// its resend could complete.
		keyFrame := vp8TestFrame(9_000, 100, 3, true)
		feed.arrive(vp8TestFrame(12_000, 103, 1, false)...)
		feed.arrive(keyFrame[0])
		if len(feed.frames) != 1 {
			t.Fatalf("frames queued = %d, want only the frame after the keyframe", len(feed.frames))
		}
		feed.expectNothingOnItsWay(t, "the first packet of a frame from before the stream began came late")
		feed.expectNewReceiverIsServed(t)
	})
	t.Run("the pacing queue was full", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		viewer := feed.pub.tracks["viewer"]
		keyFrame := vp8TestFrame(9_000, 100, 3, true)
		feed.arrive(keyFrame[1:]...)
		feed.deliver(t, viewer, 2)
		for len(feed.frames) < cap(feed.frames) {
			feed.frames <- videoFrame{}
		}
		feed.arrive(keyFrame[0])
		for len(feed.frames) > 0 {
			<-feed.frames
		}
		feed.expectNothingOnItsWay(t, "the late first packet was refused by a full queue")

		// The second copy of the resend is passed on, and is the keyframe's
		// first packet as much as the first copy was.
		feed.arrive(keyFrame[0])
		feed.deliver(t, viewer, 3)
		feed.expectKeyFrameGoneOut(t)
	})
}

// A frame lost whole on the way up has its resend come while a newer frame is
// still arriving. The packet is passed on at once, not dropped by the frame
// buffer: it was dropped until the newer frame completed, and each time the
// receivers waited for a second request.
func TestLateResendBehindAFrameStillArrivingIsPassedOn(t *testing.T) {
	t.Parallel()
	t.Run("the first packet of a lost keyframe", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		viewer := feed.pub.tracks["viewer"]
		feed.arrive(vp8TestFrame(6_000, 100, 1, false)...)
		keyFrame := vp8TestFrame(9_000, 101, 3, true)
		next := vp8TestFrame(12_000, 104, 2, false)
		feed.arrive(next[0])
		feed.arrive(keyFrame[0])
		if len(feed.frames) != 2 {
			t.Fatalf("frames queued = %d, want the frame before the keyframe and the keyframe's first packet", len(feed.frames))
		}

		// The rest of the keyframe follows it; its first packet's second
		// copy is not passed on again.
		feed.arrive(next[1])
		feed.arrive(keyFrame...)
		feed.deliver(t, viewer, 6)
		feed.expectKeyFrameGoneOut(t)
	})
	// "A resend that comes while the next frame but one is arriving" in
	// docs/network-testing.md: B is lost whole, C loses its marker and is
	// pushed out by D, and B's resend comes while D arrives.
	t.Run("a frame lost whole, behind one pushed out without its end", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		viewer := feed.pub.tracks["viewer"]
		feed.arrive(vp8TestFrame(3_000, 100, 1, false)...)
		lost := vp8TestFrame(6_000, 101, 1, false)
		withoutEnd := vp8TestFrame(9_000, 102, 2, false)
		arriving := vp8TestFrame(12_000, 104, 2, false)
		feed.arrive(withoutEnd[0])
		feed.arrive(arriving[0])
		queued := len(feed.frames)
		feed.arrive(lost[0])
		if got := len(feed.frames); got != queued+1 {
			t.Fatalf("frames queued after the resend = %d, want %d: the resend was dropped", got, queued+1)
		}
		feed.arrive(lost[0])
		if got := len(feed.frames); got != queued+1 {
			t.Fatalf("frames queued after the resend's second copy = %d, want %d", got, queued+1)
		}
		feed.arrive(arriving[1])
		feed.deliver(t, viewer, 5)
	})
	// Behind a keyframe in assembly a frame nobody has is of no use: the
	// receivers start again from that keyframe.
	t.Run("not behind a keyframe in assembly", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		viewer := feed.pub.tracks["viewer"]
		feed.arrive(vp8TestFrame(6_000, 100, 1, false)...)
		lost := vp8TestFrame(9_000, 101, 1, false)
		keyFrame := vp8TestFrame(12_000, 102, 2, true)
		feed.arrive(keyFrame[0])
		feed.arrive(lost[0])
		if len(feed.frames) != 1 {
			t.Fatalf("frames queued = %d, want only the frame before the keyframe", len(feed.frames))
		}
		feed.arrive(keyFrame[1])
		feed.deliver(t, viewer, 3)
		feed.expectKeyFrameGoneOut(t)
	})
}

// The first packet of an older keyframe is sent again while a newer keyframe
// is arriving, or after it went out. The newer keyframe is the one requests
// wait for: its arrival time must not move, and it must still be recognised
// as a keyframe when it goes out.
func TestKeyFrameFirstPacketOfAnOlderOneLeavesTheNewerAlone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// before brings the older keyframe (timestamp 9000, sequences 101
		// to 103) to the state the test is about, after an ordinary frame
		// of one packet, and has the viewer receive what went out.
		before func(t *testing.T, feed *keyFrameFeed, viewer *publicationTarget)
		// passedOn is whether the resent first packet goes to the viewer.
		passedOn bool
	}{
		{
			name: "a second copy of a packet that went out",
			before: func(t *testing.T, feed *keyFrameFeed, viewer *publicationTarget) {
				feed.arrive(vp8TestFrame(9_000, 101, 3, true)...)
				feed.deliver(t, viewer, 4)
			},
		},
		{
			name: "the first packet of a keyframe that went out without it",
			before: func(t *testing.T, feed *keyFrameFeed, viewer *publicationTarget) {
				feed.arrive(vp8TestFrame(9_000, 101, 3, true)[1:]...)
				feed.deliver(t, viewer, 3)
			},
			passedOn: true,
		},
		{
			name:   "the first packet of a keyframe that was lost whole",
			before: func(t *testing.T, feed *keyFrameFeed, viewer *publicationTarget) { feed.deliver(t, viewer, 1) },
		},
	}
	for _, test := range tests {
		t.Run(test.name+", while the newer one arrives", func(t *testing.T) {
			t.Parallel()
			feed := newKeyFrameFeed(t, "viewer")
			viewer := feed.pub.tracks["viewer"]
			feed.arrive(vp8TestFrame(6_000, 100, 1, false)...)
			test.before(t, feed, viewer)
			held := len(viewer.pending)
			time.Sleep(time.Millisecond)

			newer := vp8TestFrame(12_000, 104, 3, true)
			feed.arrive(newer[0])
			started := feed.pub.lastKeyFrameStart.Load()
			counted := feed.pub.videoDrops.Snapshot().KeyFrames
			time.Sleep(time.Millisecond)

			feed.arrive(vp8TestFrame(9_000, 101, 3, true)[0])
			if got := feed.pub.lastKeyFrameStart.Load(); got != started {
				t.Errorf("the arriving keyframe's start moved by %v when an older keyframe's first packet came again",
					time.Duration(got-started))
			}
			if got := feed.pub.videoDrops.Snapshot().KeyFrames; got != counted {
				t.Errorf("keyframes counted = %d after the resend, want %d as before it", got, counted)
			}
			if test.passedOn {
				held++
			}
			if got, want := len(feed.frames), held-len(viewer.pending); got != want {
				t.Fatalf("frames queued after the resend = %d, want %d", got, want)
			}

			feed.arrive(newer[1:]...)
			feed.deliver(t, viewer, held+len(newer))
			feed.expectKeyFrameGoneOut(t)
		})
	}

	t.Run("the first packet of a keyframe that was lost whole, after the newer one went out", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		viewer := feed.pub.tracks["viewer"]
		feed.arrive(vp8TestFrame(6_000, 100, 1, false)...)
		feed.arrive(vp8TestFrame(12_000, 104, 3, true)...)
		feed.deliver(t, viewer, 4)
		started, forwarded, sent := feed.pub.lastKeyFrameStart.Load(), feed.pub.lastKeyFrameForward.Load(), feed.pub.lastKeyFrameSent.Load()
		time.Sleep(time.Millisecond)

		feed.arrive(vp8TestFrame(9_000, 101, 3, true)...)
		feed.deliver(t, viewer, 7)
		if got := feed.pub.lastKeyFrameStart.Load(); got != started {
			t.Errorf("the start of the keyframe that went out moved by %v when an older keyframe's first packet came",
				time.Duration(got-started))
		}
		if gotForwarded, gotSent := feed.pub.lastKeyFrameForward.Load(), feed.pub.lastKeyFrameSent.Load(); gotForwarded != forwarded || gotSent != sent {
			t.Errorf("an older keyframe's resent packets changed when the newer one counts as forwarded (by %v) and sent (by %v)",
				time.Duration(gotForwarded-forwarded), time.Duration(gotSent-sent))
		}
		feed.expectKeyFrameGoneOut(t)
	})
}

// An older keyframe still waits for the pacer when the late first packet of
// the next one is queued behind it. A request made in between is answered by
// the older keyframe, which its receiver gets whole; that the next keyframe
// counts from the earlier moment its frame was queued must not unsay it.
func TestKeyFrameLateFirstPacketDoesNotUnsayAnOlderKeyFrameStillQueued(t *testing.T) {
	t.Parallel()
	feed := newKeyFrameFeed(t, "viewer")
	viewer := feed.pub.tracks["viewer"]
	feed.arrive(vp8TestFrame(6_000, 100, 2, true)...)
	keyFrame := vp8TestFrame(9_000, 102, 3, true)
	feed.arrive(keyFrame[1:]...)
	time.Sleep(time.Millisecond)

	feed.router.RequestVideoKeyFrameForPublisher("publisher")
	_, request := onlyVideoKeyFrameRetry(t, feed.router)
	if feed.pub.lastKeyFrameRequest.Load() != 0 {
		t.Fatal("a keyframe was asked for while one waited for the pacer")
	}
	time.Sleep(time.Millisecond)
	feed.arrive(keyFrame[0])
	feed.deliver(t, viewer, 5)

	if !feed.pub.keyFrameComing(time.Now(), request.startedAt) {
		t.Error("the request made while a keyframe waited for the pacer is no longer answered by it")
	}
	if feed.seriesContinues(t) {
		t.Error("the request was repeated after the keyframe it waited for went out")
	}
}

// h264TestKeyFrame is an H.264 keyframe as browsers send it: the parameter
// set in a packet of its own, then the picture in two fragments.
func h264TestKeyFrame(timestamp uint32, firstSequence uint16) []*rtp.Packet {
	packets := fastLinkFramePackets(timestamp, firstSequence, 3)
	packets[0].Payload[0] = 0x67
	copy(packets[1].Payload, []byte{0x7C, 0x85})
	copy(packets[2].Payload, []byte{0x7C, 0x45})
	return packets
}

// H.264 sends the parameter set and the picture's first packet separately,
// and each counts as the start of the keyframe. Either may be the one that
// comes late.
func TestH264KeyFrameWhoseStartCameLateHasGoneOut(t *testing.T) {
	t.Parallel()
	newFeed := func(t *testing.T) (*keyFrameFeed, *publicationTarget) {
		feed := newKeyFrameFeed(t, "viewer")
		feed.pub.codec.MimeType = pion.MimeTypeH264
		return feed, feed.pub.tracks["viewer"]
	}
	t.Run("the parameter set", func(t *testing.T) {
		t.Parallel()
		feed, viewer := newFeed(t)
		keyFrame := h264TestKeyFrame(9_000, 100)
		feed.arrive(keyFrame[1:]...)
		feed.deliver(t, viewer, 2)
		forwarded := feed.pub.lastKeyFrameForward.Load()
		if forwarded == 0 {
			t.Fatal("a keyframe that went out from its picture's first packet on is not recorded as forwarded")
		}
		feed.arrive(keyFrame[0])
		feed.deliver(t, viewer, 3)
		if got := feed.pub.lastKeyFrameForward.Load(); got != forwarded {
			t.Errorf("the late parameter set moved when the keyframe counts as forwarded by %v", time.Duration(got-forwarded))
		}
		feed.expectKeyFrameGoneOut(t)
	})
	t.Run("the parameter set and the picture's first packet", func(t *testing.T) {
		t.Parallel()
		feed, viewer := newFeed(t)
		keyFrame := h264TestKeyFrame(9_000, 100)
		feed.arrive(keyFrame[2:]...)
		feed.deliver(t, viewer, 1)
		feed.arrive(keyFrame[0])
		feed.deliver(t, viewer, 2)
		feed.arrive(keyFrame[1])
		feed.deliver(t, viewer, 3)
		feed.expectKeyFrameGoneOut(t)
		if got := feed.pub.videoDrops.Snapshot().KeyFrames; got != 1 {
			t.Errorf("keyframes counted = %d, want 1", got)
		}
	})
}

// The same with real peers and a real resend: the first packet of a keyframe
// is lost between the publisher and the server, the server asks for it, and
// the publisher sends it again on the retransmission stream, after the rest
// of the frame went out. A viewer who joins 450 ms later must have its
// keyframe asked for at once. Its request used to reach the publisher when
// keyFrameArrivalLimit had run out, more than four seconds after it joined.
func TestRouterAsksForAKeyFrameForAViewerJoiningAfterOneWhoseFirstPacketWasResent(t *testing.T) {
	parallelPeerTest(t)
	probe := &nackIntegrationProbe{
		dropped: make(chan uint16, 1),
		nacked:  make(chan uint16, 1),
		resent:  make(chan uint16, 1),
	}
	router := NewRouter()
	sourceClient := newNackIntegrationPeer(t, probe)
	sourceIngress := newIntegrationWrapperPeer(t)
	viewerEgress, joinerEgress := newIntegrationWrapperPeer(t), newIntegrationWrapperPeer(t)
	viewerClient, joinerClient := newIntegrationPeer(t), newIntegrationPeer(t)
	t.Cleanup(func() {
		for _, id := range []string{"source", "viewer", "joiner"} {
			router.Unregister(id)
		}
		for _, client := range []*pion.PeerConnection{sourceClient, viewerClient, joinerClient} {
			_ = client.Close()
		}
		_ = sourceIngress.Close()
		_ = viewerEgress.Close()
		_ = joinerEgress.Close()
	})
	for _, connection := range []*pion.PeerConnection{sourceIngress.Connection(), viewerClient, joinerClient} {
		if _, err := connection.AddTransceiverFromKind(
			pion.RTPCodecTypeVideo,
			pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
		); err != nil {
			t.Fatalf("add video transceiver: %v", err)
		}
	}
	viewerTracks, joinerTracks := make(chan *pion.TrackRemote, 1), make(chan *pion.TrackRemote, 1)
	viewerClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) { viewerTracks <- track })
	joinerClient.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) { joinerTracks <- track })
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
	// When each keyframe request reached the publisher.
	requests := make(chan time.Time, 64)
	go func() {
		for {
			packets, _, err := sourceSender.ReadRTCP()
			if err != nil {
				return
			}
			for _, packet := range packets {
				if _, ok := packet.(*rtcp.PictureLossIndication); ok {
					select {
					case requests <- time.Now():
					default:
					}
				}
			}
		}
	}()
	negotiateIntegrationPeers(t, sourceClient, sourceIngress.Connection())
	waitIntegrationPeerConnected(t, sourceClient, "publisher")
	waitIntegrationPeerConnected(t, sourceIngress.Connection(), "ingress")

	// Sequence 101, which the publisher's connection loses once on the way
	// up, is the first of the three packets of a keyframe. Every other frame
	// is an ordinary one of one packet, 30 ms apart.
	write := func(sequence uint16) error {
		frame, payload := sequence, []byte{0x10, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
		switch sequence {
		case 101:
			payload = []byte{0x10, 0x00, 0x00, 0x00, 0x9d, 0x01, 0x2a, 0x00}
		case 102, 103:
			frame, payload = 101, []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
		}
		return sourceTrack.WriteRTP(&rtp.Packet{
			Header: rtp.Header{
				Version: 2, SequenceNumber: sequence,
				Timestamp: 180_000 + (uint32(frame)-100)*2_700, Marker: sequence != 101 && sequence != 102,
			},
			Payload: payload,
		})
	}
	if err := write(99); err != nil {
		t.Fatalf("write the first frame: %v", err)
	}
	waitIntegrationPublicationCount(t, router, 1)
	join := func(id string, egress *internalwebrtc.Peer, client *pion.PeerConnection) {
		t.Helper()
		offer := make(chan struct{}, 1)
		router.Register(id, egress, func() error {
			select {
			case offer <- struct{}{}:
			default:
			}
			return nil
		})
		router.SetVideoSubscriptionsWithLayer(id, []string{"source"}, "medium")
		waitIntegrationSignal(t, offer, id+"'s offer")
		negotiateIntegrationPeers(t, client, egress.Connection())
		waitIntegrationPeerConnected(t, client, id)
		waitIntegrationPeerConnected(t, egress.Connection(), id+"'s egress")
	}
	join("viewer", viewerEgress, viewerClient)

	stop := make(chan struct{})
	var stopped sync.WaitGroup
	// Registered after the peers' cleanup, so it runs before they close.
	t.Cleanup(func() { close(stop); stopped.Wait() })
	stopped.Add(1)
	go func() {
		defer stopped.Done()
		ticker := time.NewTicker(30 * time.Millisecond)
		defer ticker.Stop()
		for sequence := uint16(100); ; sequence++ {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			if err := write(sequence); err != nil {
				return
			}
			// The keyframe's other two packets follow its first at once.
			for sequence == 101 || sequence == 102 {
				sequence++
				if err := write(sequence); err != nil {
					return
				}
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), routerIntegrationTimeout)
	defer cancel()
	viewerTrack := waitIntegrationTrack(t, ctx, viewerTracks, "viewer's video track")
	awaitNackProbeSequence(t, ctx, probe.dropped, nackIntegrationLostSequence, "injected packet loss")
	awaitNackProbeSequence(t, ctx, probe.nacked, nackIntegrationLostSequence, "automatic NACK")
	awaitTheLostFrameAtTheReceiver(t, viewerTrack)

	time.Sleep(450 * time.Millisecond)
	join("joiner", joinerEgress, joinerClient)
	// A viewer with no picture also asks by itself, here every 200 ms. With
	// the server's own requests held back, one of these was the first to get
	// through.
	stopped.Add(1)
	go func() {
		defer stopped.Done()
		var track *pion.TrackRemote
		select {
		case track = <-joinerTracks:
		case <-stop:
			return
		}
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				_ = joinerClient.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(track.SSRC())}})
			}
		}
	}()
	joined := time.Now()
	router.RequestVideoKeyFrame("joiner")

	deadline := time.After(keyFrameArrivalLimit + 3*time.Second)
	for {
		select {
		case at := <-requests:
			if at.Before(joined) {
				continue
			}
			waited := at.Sub(joined).Round(time.Millisecond)
			t.Logf("the joining viewer's keyframe request reached the publisher %v after it joined", waited)
			if waited > time.Second {
				t.Fatalf("the joining viewer's keyframe request reached the publisher %v after it joined, want it at once", waited)
			}
			return
		case <-deadline:
			t.Fatal("no keyframe request reached the publisher for the joining viewer")
		}
	}
}
