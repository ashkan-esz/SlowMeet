package media

import "testing"

// A keyframe that the server throws away itself, because the frame-rate limit
// refuses it or the pacing queue is full, never goes out. It must not count as
// on its way: receivers' keyframe requests would be held back for
// keyFrameArrivalLimit while nothing comes. The tests in this file cover the
// keyframe whose first packet arrived in order, which the drop branches of
// queueVideoPacket and forwardFrameWithoutEnd throw away, and the keyframe too
// large for the frame buffers, which add gives up on (the oversized branch of
// queueVideoPacket).

// A keyframe whose packets all arrived in order, refused by the frame-rate
// limit: it is gone, and a receiver's request is answered as for any keyframe
// that went to nobody.
func TestDroppedKeyFrameIsNotHeldAsOnItsWay(t *testing.T) {
	t.Parallel()
	t.Run("in-order keyframe refused by the frame-rate limit", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		feed.pub.limiter.setFPS(10)
		feed.arrive(vp8TestFrame(9_000, 100, 1, false)...)
		// A ninetieth of the frame interval later: the limit refuses it.
		keyFrame := vp8TestFrame(9_100, 101, 3, true)
		feed.arrive(keyFrame...)
		if got := feed.pub.videoDrops.Snapshot().FramesFPSLimit; got != 1 {
			t.Fatalf("frames refused by the frame-rate limit = %d, want the keyframe", got)
		}
		if len(feed.frames) != 1 {
			t.Fatalf("frames queued = %d, want only the frame before the keyframe", len(feed.frames))
		}
		feed.expectNothingOnItsWay(t, "an in-order keyframe was refused by the frame-rate limit")
		feed.expectNewReceiverIsServed(t)
	})

	t.Run("in-order keyframe refused by a full pacing queue", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		keyFrame := vp8TestFrame(9_000, 100, 3, true)
		feed.arrive(keyFrame[:2]...)
		for len(feed.frames) < cap(feed.frames) {
			feed.frames <- videoFrame{}
		}
		feed.arrive(keyFrame[2])
		for len(feed.frames) > 0 {
			<-feed.frames
		}
		if got := feed.pub.videoDrops.Snapshot().FramesQueueFull; got != 1 {
			t.Fatalf("frames refused by a full queue = %d, want the keyframe", got)
		}
		feed.expectNothingOnItsWay(t, "an in-order keyframe was refused by a full pacing queue")
		feed.expectNewReceiverIsServed(t)
	})

	t.Run("keyframe without its end refused by the frame-rate limit", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		feed.pub.limiter.setFPS(10)
		feed.arrive(vp8TestFrame(9_000, 99, 1, false)...)
		keyFrame := vp8TestFrame(9_100, 100, 3, true)
		feed.arrive(keyFrame[:2]...)
		// The next frame begins before the keyframe's marker came, so the
		// keyframe is passed on without its end, and the limit refuses it.
		feed.arrive(vp8TestFrame(12_000, 103, 2, false)[0])
		if got := feed.pub.videoDrops.Snapshot().FramesFPSLimit; got != 1 {
			t.Fatalf("frames refused by the frame-rate limit = %d, want the keyframe without its end", got)
		}
		if len(feed.frames) != 1 {
			t.Fatalf("frames queued = %d, want only the frame before the keyframe", len(feed.frames))
		}
		feed.expectNothingOnItsWay(t, "a keyframe without its end was refused by the frame-rate limit")
		feed.expectNewReceiverIsServed(t)
	})

	t.Run("in-order keyframe too large for the frame buffers", func(t *testing.T) {
		t.Parallel()
		feed := newKeyFrameFeed(t, "viewer")
		// One packet more than a frame may hold: the buffer gives the frame up
		// on that packet, and the marker that follows completes nothing.
		feed.arrive(vp8TestFrame(9_000, 100, maxFramePackets+1, true)...)
		if got := feed.pub.videoDrops.Snapshot().FramesTooLarge; got != 1 {
			t.Fatalf("frames too large for the buffers = %d, want the keyframe", got)
		}
		if len(feed.frames) != 0 {
			t.Fatalf("frames queued = %d, want none: the oversized keyframe is not passed on", len(feed.frames))
		}
		feed.expectNothingOnItsWay(t, "an in-order keyframe too large for the frame buffers was given up")
		feed.expectNewReceiverIsServed(t)
	})
}
