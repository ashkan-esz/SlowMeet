package media

import (
	"testing"
	"time"

	"SlowMeet/internal/webrtc"
)

// audioLossHintFraction100 is the fraction a 10 % download loss becomes
// (webrtc audioLossFraction): the cap.
const audioLossHintFraction100 = 26

// audioLossHintRoom is a router with one microphone and one camera
// publisher, each sent to the receivers b, c and d, whose download losses
// the test sets.
type audioLossHintRoom struct {
	router    *Router
	mic, cam  *webrtc.Peer
	receivers map[string]*webrtc.Peer
	loss      map[*webrtc.Peer]int
	measured  map[*webrtc.Peer]bool
}

func newAudioLossHintRoom(t *testing.T) *audioLossHintRoom {
	t.Helper()
	newPeer := func() *webrtc.Peer {
		peer, err := webrtc.NewPeer(nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = peer.Close() })
		return peer
	}
	room := &audioLossHintRoom{
		router:    NewRouter(),
		mic:       newPeer(),
		cam:       newPeer(),
		receivers: map[string]*webrtc.Peer{},
		loss:      map[*webrtc.Peer]int{},
		measured:  map[*webrtc.Peer]bool{},
	}
	r := room.router
	r.downlinkLoss = func(peer *webrtc.Peer) (int, bool) {
		return room.loss[peer], room.measured[peer]
	}
	r.peers["mic"], r.peers["cam"] = room.mic, room.cam
	micTargets := map[string]*publicationTarget{}
	camTargets := map[string]*publicationTarget{}
	for _, id := range []string{"b", "c", "d"} {
		// Receivers only need an identity here: their loss comes from
		// downlinkLoss.
		peer := new(webrtc.Peer)
		r.peers[id] = peer
		room.receivers[id] = peer
		micTargets[id], camTargets[id] = nil, nil
	}
	r.pubs["mic:audio"] = &publication{key: "mic:audio", sourceID: "mic", role: SourceRoleAudio, source: room.mic, tracks: micTargets}
	r.pubs["cam:camera"] = &publication{key: "cam:camera", sourceID: "cam", role: SourceRoleCamera, source: room.cam, tracks: camTargets}
	return room
}

func (room *audioLossHintRoom) setLoss(id string, loss10 int, measured bool) {
	peer := room.receivers[id]
	room.loss[peer], room.measured[peer] = loss10, measured
}

// The microphone's publisher gets the worst measured download loss among its
// receivers; a receiver without a measurement and the camera are left out.
func TestRefreshAudioLossHintsUsesWorstMeasuredReceiver(t *testing.T) {
	room := newAudioLossHintRoom(t)
	room.setLoss("b", 30, true)
	room.setLoss("c", 80, true)
	room.setLoss("d", 900, false)
	room.router.RefreshAudioLossHints(time.Now())
	if got, want := room.mic.AudioLossHint(), uint8(20); got != want {
		t.Errorf("microphone publisher's hint = %d/256, want %d/256 (8 %%)", got, want)
	}
	if got := room.cam.AudioLossHint(); got != 0 {
		t.Errorf("camera-only publisher's hint = %d/256, want none", got)
	}
}

// The hints are recomputed at most once a second, however often the hub's
// tick runs, and clear once no receiver measures any loss.
func TestRefreshAudioLossHintsOncePerInterval(t *testing.T) {
	room := newAudioLossHintRoom(t)
	start := time.Now()
	room.setLoss("b", 100, true)
	room.router.RefreshAudioLossHints(start)
	if got := room.mic.AudioLossHint(); got != audioLossHintFraction100 {
		t.Fatalf("hint = %d/256, want %d/256", got, audioLossHintFraction100)
	}
	room.setLoss("b", 0, true)
	room.router.RefreshAudioLossHints(start.Add(audioLossHintInterval / 4))
	if got := room.mic.AudioLossHint(); got != audioLossHintFraction100 {
		t.Fatalf("hint recomputed within the interval: %d/256", got)
	}
	room.router.RefreshAudioLossHints(start.Add(audioLossHintInterval))
	if got := room.mic.AudioLossHint(); got != 0 {
		t.Fatalf("hint = %d/256 after the receivers' loss ended, want none", got)
	}
}

func TestRefreshAudioLossHintsWithoutReceiversClears(t *testing.T) {
	room := newAudioLossHintRoom(t)
	room.setLoss("b", 100, true)
	start := time.Now()
	room.router.RefreshAudioLossHints(start)
	room.router.mu.Lock()
	room.router.pubs["mic:audio"].tracks = map[string]*publicationTarget{}
	room.router.mu.Unlock()
	room.router.RefreshAudioLossHints(start.Add(audioLossHintInterval))
	if got := room.mic.AudioLossHint(); got != 0 {
		t.Errorf("hint = %d/256 with no receiver left, want none", got)
	}
}
