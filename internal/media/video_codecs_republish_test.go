package media

import (
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"
)

// limiterConfig is the configuration a limiter keeps across a codec change.
// Runtime state (token balance, FPS schedule, pacer timer) is deliberately
// left out: the replacement starts with its own.
type limiterConfig struct {
	rate        float64
	burstWindow time.Duration
	maxFPS      int
}

func readLimiterConfig(limiter *bitrateLimiter) limiterConfig {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	return limiterConfig{rate: limiter.rate, burstWindow: limiter.burstWindow, maxFPS: limiter.maxFPS}
}

// A codec change replaces the camera publication while the old publication's
// forwarding loop and pacer may still be running. The replacement must pace on
// a limiter of its own, carry over the old limiter's settings, and recycle
// frame packet slices like any other publication.
func TestCodecRepublishGivesReplacementOwnLimiterAndFramePool(t *testing.T) {
	parallelPeerTest(t)
	fixture := newCodecSwitchFixture(t, nil, nil)
	vp8, sender := fixture.publish(t, integrationVP8)
	fixture.receive(t, vp8, pion.MimeTypeVP8)

	key := publicationKey("source", SourceRoleCamera, "")
	old := fixture.router.currentPublication(key)
	if old == nil {
		t.Fatal("camera publication missing")
	}
	// The router limits are the source of truth. The old limiter is left with
	// stale settings, as it would be if a SetLimits call raced the republish,
	// and the replacement must still follow the router.
	limits := Limits{MaxVideoBitrate: 2_000_000, MaxVideoFPS: 12}
	fixture.router.SetLimits(limits)
	old.limiter.setRate(3_000_000 / 8)
	old.limiter.setFPS(15)
	ref := newPublicationBitrateLimiter(pion.RTPCodecTypeVideo, rateForKind(pion.RTPCodecTypeVideo, limits))
	ref.setFPS(limits.MaxVideoFPS)
	want := readLimiterConfig(ref)
	if readLimiterConfig(old.limiter) == want {
		t.Fatal("test setup: old limiter already matches router limits")
	}

	fixture.switchCodec(t, sender, integrationVP9)
	next := fixture.router.currentPublication(key)
	if next == nil || next == old {
		t.Fatal("codec change did not replace the camera publication")
	}
	if next.codecName != "vp9" {
		t.Fatalf("replacement codec = %q, want vp9", next.codecName)
	}
	if next.limiter == old.limiter {
		t.Fatal("replacement shares the old publication's limiter")
	}
	if got := readLimiterConfig(next.limiter); got != want {
		t.Fatalf("replacement limiter config = %+v, want %+v", got, want)
	}
	if next.framePackets == nil {
		t.Fatal("replacement has no frame packet pool")
	}
	if cap(next.framePackets) != framePacketPoolSize {
		t.Fatalf("replacement frame packet pool size = %d, want %d", cap(next.framePackets), framePacketPoolSize)
	}
}
