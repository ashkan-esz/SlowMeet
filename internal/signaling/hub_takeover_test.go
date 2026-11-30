package signaling

import (
	"log/slog"
	"testing"
	"time"

	pion "github.com/pion/webrtc/v4"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
	"SlowMeet/internal/webrtc"
)

// An active takeover that fails before its own admission (here: the
// admission deadline) must still tell the room the participant left. The
// superseded connection announced it and returned without a departure, so a
// silent Meeting.Leave would leave a ghost tile in every browser and in the
// roster replayed to later joiners.
func TestFailedActiveTakeoverBroadcastsLeft(t *testing.T) {
	t.Parallel()
	hub, socketURL := newFourSeatHub(t, 5*time.Second)
	avery := joinTestParticipant(t, socketURL, "Avery", "")
	blake := joinTestParticipant(t, socketURL, "Blake", "")
	waitWithin(t, 3*time.Second, "Avery learns about Blake", func() bool {
		return countOf(avery.participantEvents(TypeJoined, 0), blake.id) == 1
	})
	mark := blake.mark()

	takeover := &client{
		outbound:   make(chan outFrame, outboundQueueSize),
		writerDone: make(chan struct{}),
		finished:   make(chan struct{}),
	}
	participant, resumed, activeTakeover := hub.reclaim(takeover, avery.token)
	if !resumed || !activeTakeover || participant.ID != avery.id {
		t.Fatalf("reclaim = (%q, %v, %v), want an active takeover of %q", participant.ID, resumed, activeTakeover, avery.id)
	}
	hub.expireAdmission(takeover)
	if err := hub.admit(takeover, participant, Message{Version: ProtocolVersion, Type: TypeParticipant}, true); err == nil {
		t.Fatal("admission succeeded past its deadline")
	}
	takeover.resumed = false
	hub.disconnect(takeover)

	waitWithin(t, 3*time.Second, "Blake hears that Avery left", func() bool {
		return countOf(blake.participantEvents(TypeLeft, mark), avery.id) == 1
	})
	hub.mu.RLock()
	_, ghost := hub.announced[avery.id]
	hub.mu.RUnlock()
	if ghost {
		t.Fatal("the failed takeover's participant is still announced to the room")
	}
	if got := hub.ActiveParticipants(); got != 1 {
		t.Fatalf("active participants = %d, want 1", got)
	}
}

// reclaim must not read the superseded client's peer while that client's own
// join flow may still be assigning it: the field is read only after the
// previous connection finished, and the peer assigned in the meantime is the
// one closed after the superseded-close delay (run with -race).
func TestTakeoverReadsPreviousPeerAfterItFinished(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(4), config.NewStore(config.Config{MaxParticipants: 4}), slog.Default())
	hub.supersededCloseDelay = 10 * time.Millisecond
	defer hub.Close()

	const token = "token"
	previous := &client{
		finished:       make(chan struct{}),
		participant:    meeting.Participant{ID: "p1", Name: "Avery"},
		participantID:  "p1",
		reconnectToken: token,
	}
	hub.mu.Lock()
	hub.activeTokens[token] = previous
	hub.mu.Unlock()

	takeover := &client{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		hub.reclaim(takeover, token)
	}()
	waitWithin(t, 3*time.Second, "takeover owns the token", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return hub.activeTokens[token] == takeover
	})
	time.Sleep(20 * time.Millisecond)

	// The previous connection's join flow completes NewPeer, then its
	// goroutine ends.
	peer, err := webrtc.NewPeer(nil)
	if err != nil {
		t.Fatalf("new peer: %v", err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	previous.peer = peer
	close(previous.finished)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("reclaim did not return after the previous connection finished")
	}
	waitWithin(t, 3*time.Second, "superseded peer closes", func() bool {
		return peer.Connection().ConnectionState() == pion.PeerConnectionStateClosed
	})
}
