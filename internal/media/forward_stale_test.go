package media

import (
	"testing"
	"time"
)

// A simulcast layer the browser paused keeps its last window. That window
// forwarded more packets than the live layer's, so the busiest-layer pick kept
// reporting its stale loss; a layer silent for forwardStaleAfter must be
// skipped instead.
func TestRouterForwardLossSkipsStoppedSimulcastLayer(t *testing.T) {
	t.Parallel()
	start := time.Unix(1_800_000_000, 0)
	router := NewRouter()
	high := &publication{key: "p/camera/high", sourceID: "p", role: SourceRoleCamera, layer: "high"}
	medium := &publication{key: "p/camera/medium", sourceID: "p", role: SourceRoleCamera, layer: "medium"}
	router.pubs[high.key] = high
	router.pubs[medium.key] = medium

	// High: 100 packets in its first second with every other sequence missing,
	// then one packet a second later closes that window and the layer stops.
	for i := 0; i < 100; i++ {
		high.forwardLoss.observe(uint16(2*i), start.Add(time.Duration(i)*10*time.Millisecond))
	}
	high.forwardLoss.observe(200, start.Add(time.Second))

	// Medium: a packet every 20 ms for 3.5 s with every tenth sequence missing.
	for j := 0; j <= 175; j++ {
		medium.forwardLoss.observe(uint16(j+j/10), start.Add(time.Duration(j)*20*time.Millisecond))
	}

	later := start.Add(3500 * time.Millisecond)
	if forwardLayerLive(high.forwardLoss.lastObserved.Load(), later) {
		t.Fatal("high layer silent for 2.5 s still counted as live")
	}
	mediumLoss10, mediumPackets, ok := medium.forwardLoss.lossTenths()
	if !ok || mediumLoss10 == 0 {
		t.Fatalf("medium layer = loss10 %d (ok %t), want a measurement with loss", mediumLoss10, ok)
	}
	if _, highPackets, _ := high.forwardLoss.lossTenths(); highPackets <= mediumPackets {
		t.Fatalf("setup: stale high layer forwarded %d packets, want more than medium's %d", highPackets, mediumPackets)
	}
	if _, video := router.forwardLossAt("p", later); video != mediumLoss10 {
		t.Fatalf("forward loss after high stopped = %d, want the live medium layer's %d", video, mediumLoss10)
	}
	// While both layers are live the busier high layer is still the one reported.
	if _, video := router.forwardLossAt("p", start.Add(time.Second)); video == mediumLoss10 {
		t.Fatalf("forward loss with both layers live = %d, want the busier high layer's", video)
	}
}

func TestRouterForwardJitterSkipsStoppedSimulcastLayer(t *testing.T) {
	t.Parallel()
	start := time.Unix(1_800_000_000, 0)
	router := NewRouter()
	stale := &publication{key: "p/camera/high", sourceID: "p", role: SourceRoleCamera, layer: "high"}
	live := &publication{key: "p/camera/medium", sourceID: "p", role: SourceRoleCamera, layer: "medium"}
	stale.forwardLoss.result.Store(100<<32 | 500)
	stale.forwardJitter.result.Store(80*1000 + 1)
	stale.forwardLoss.lastObserved.Store(start.UnixNano())
	stale.forwardJitter.lastObserved.Store(start.UnixNano())
	live.forwardLoss.result.Store(50<<32 | 10)
	live.forwardJitter.result.Store(12*1000 + 1)
	live.forwardLoss.lastObserved.Store(start.Add(3 * time.Second).UnixNano())
	live.forwardJitter.lastObserved.Store(start.Add(3 * time.Second).UnixNano())
	router.pubs[stale.key] = stale
	router.pubs[live.key] = live

	if _, video := router.forwardJitterAt("p", start.Add(time.Second)); video != 80 {
		t.Fatalf("jitter with both layers live = %d ms, want the busier high layer's 80", video)
	}
	if _, video := router.forwardJitterAt("p", start.Add(3500*time.Millisecond)); video != 12 {
		t.Fatalf("jitter after high stopped = %d ms, want the live medium layer's 12", video)
	}
}
