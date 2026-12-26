package media

import (
	"maps"
	"slices"
	"testing"

	"SlowMeet/internal/webrtc"
)

// viewerOverloadRoom is a router with a camera publisher "cam" sent to b and
// c, a simulcast camera "sim" (one layer) sent to b and c, and a screen
// share from "scr" sent to b; each receiver's overload verdict is set by the
// test.
type viewerOverloadRoom struct {
	router    *Router
	receivers map[string]*webrtc.Peer
	over      map[*webrtc.Peer]bool
	measured  map[*webrtc.Peer]bool
}

func newViewerOverloadRoom() *viewerOverloadRoom {
	room := &viewerOverloadRoom{
		router:    NewRouter(),
		receivers: map[string]*webrtc.Peer{},
		over:      map[*webrtc.Peer]bool{},
		measured:  map[*webrtc.Peer]bool{},
	}
	r := room.router
	r.downlinkOverloaded = func(peer *webrtc.Peer) (bool, bool) {
		return room.over[peer], room.measured[peer]
	}
	for _, id := range []string{"b", "c"} {
		peer := new(webrtc.Peer)
		r.peers[id] = peer
		room.receivers[id] = peer
	}
	targets := func(ids ...string) map[string]*publicationTarget {
		out := map[string]*publicationTarget{}
		for _, id := range ids {
			out[id] = nil
		}
		return out
	}
	r.pubs["cam/camera"] = &publication{key: "cam/camera", sourceID: "cam", role: SourceRoleCamera, tracks: targets("b", "c")}
	r.pubs["sim/camera/low"] = &publication{key: "sim/camera/low", sourceID: "sim", role: SourceRoleCamera, layer: "low", tracks: targets("b", "c")}
	r.pubs["scr/screen"] = &publication{key: "scr/screen", sourceID: "scr", role: SourceRoleScreen, tracks: targets("b")}
	return room
}

func (room *viewerOverloadRoom) set(id string, overloaded, measured bool) {
	peer := room.receivers[id]
	room.over[peer], room.measured[peer] = overloaded, measured
}

func sortedSources(verdict map[string]bool) []string {
	return slices.Sorted(maps.Keys(verdict))
}

// A publisher is named only when every receiver of its video is overloaded:
// one viewer on a good download, or one without a measurement, keeps it
// out, and a simulcast camera is never named.
func TestSourcesWithViewersOverloaded(t *testing.T) {
	cases := []struct {
		name         string
		b, c         [2]bool // overloaded, measured
		unsubscribeC bool
		want         []string
	}{
		{name: "nobody overloaded", b: [2]bool{false, true}, c: [2]bool{false, true}, want: nil},
		{name: "every viewer overloaded", b: [2]bool{true, true}, c: [2]bool{true, true}, want: []string{"cam", "scr"}},
		{name: "one viewer fine", b: [2]bool{true, true}, c: [2]bool{false, true}, want: []string{"scr"}},
		{name: "one viewer unmeasured", b: [2]bool{true, true}, c: [2]bool{true, false}, want: []string{"scr"}},
		{name: "the fine viewer shed the camera", b: [2]bool{true, true}, c: [2]bool{false, true}, unsubscribeC: true, want: []string{"cam", "scr"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			room := newViewerOverloadRoom()
			room.set("b", tc.b[0], tc.b[1])
			room.set("c", tc.c[0], tc.c[1])
			if tc.unsubscribeC {
				room.router.videoSubscriptionsSet["c"] = true
				room.router.videoSubscriptions["c"] = map[string]struct{}{}
			}
			got := room.router.SourcesWithViewersOverloaded()
			if !slices.Equal(sortedSources(got), tc.want) {
				t.Fatalf("SourcesWithViewersOverloaded() = %v, want %v", sortedSources(got), tc.want)
			}
			if tc.want == nil && got != nil {
				t.Fatalf("SourcesWithViewersOverloaded() = %v, want nil when nobody is overloaded", got)
			}
		})
	}
}

// A peer without a download measurement is not judged at all.
func TestPeerDownlinkOverloadedWithoutMeasurement(t *testing.T) {
	if over, ok := peerDownlinkOverloaded(nil); over || ok {
		t.Fatalf("peerDownlinkOverloaded(nil) = %v, %v, want not measured", over, ok)
	}
	if over, ok := peerDownlinkOverloaded(new(webrtc.Peer)); over || ok {
		t.Fatalf("peerDownlinkOverloaded(peer without a meter) = %v, %v, want not measured", over, ok)
	}
}

// One overloaded listener is enough for a microphone, and neither the camera
// nor an unmeasured download counts.
func TestSourcesWithListenersOverloaded(t *testing.T) {
	room := newViewerOverloadRoom()
	room.router.pubs["cam/audio"] = &publication{key: "cam/audio", sourceID: "cam", role: SourceRoleAudio,
		tracks: map[string]*publicationTarget{"b": nil, "c": nil}}
	room.router.pubs["b/audio"] = &publication{key: "b/audio", sourceID: "b", role: SourceRoleAudio,
		tracks: map[string]*publicationTarget{"c": nil}}
	for _, test := range []struct {
		name string
		b, c [2]bool // overloaded, measured
		want []string
	}{
		{name: "nobody", b: [2]bool{false, true}, c: [2]bool{false, true}},
		{name: "unmeasured", b: [2]bool{true, false}, c: [2]bool{false, true}},
		{name: "one of two", b: [2]bool{true, true}, c: [2]bool{false, true}, want: []string{"cam"}},
		{name: "a listener of both", b: [2]bool{false, true}, c: [2]bool{true, true}, want: []string{"b", "cam"}},
	} {
		room.set("b", test.b[0], test.b[1])
		room.set("c", test.c[0], test.c[1])
		if got := sortedSources(room.router.SourcesWithListenersOverloaded()); !slices.Equal(got, test.want) {
			t.Errorf("%s: %v, want %v", test.name, got, test.want)
		}
	}
	room.set("b", false, true)
	room.set("c", false, true)
	if allocs := testing.AllocsPerRun(100, func() { room.router.SourcesWithListenersOverloaded() }); allocs != 0 {
		t.Errorf("%v allocations with nobody overloaded, want none", allocs)
	}
}

// Each peer is told whether its own download is overloaded; one without a
// measurement is told it is not.
func TestRefreshResendLimits(t *testing.T) {
	r := NewRouter()
	newPeer := func() *webrtc.Peer {
		peer, err := webrtc.NewPeer(nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = peer.Close() })
		return peer
	}
	over, fine, unmeasured := newPeer(), newPeer(), newPeer()
	r.peers["over"], r.peers["fine"], r.peers["unmeasured"] = over, fine, unmeasured
	unmeasured.SetDownlinkOverloaded(true)
	r.downlinkOverloaded = func(peer *webrtc.Peer) (bool, bool) {
		switch peer {
		case over:
			return true, true
		case fine:
			return false, true
		}
		return true, false
	}
	r.RefreshResendLimits()
	if !over.DownlinkOverloaded() || fine.DownlinkOverloaded() || unmeasured.DownlinkOverloaded() {
		t.Fatalf("overloaded: over %v, fine %v, unmeasured %v; want true, false, false",
			over.DownlinkOverloaded(), fine.DownlinkOverloaded(), unmeasured.DownlinkOverloaded())
	}
}
