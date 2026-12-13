package signaling

import (
	"testing"
	"time"
)

// joinedName joins name with no token and returns the name the hub admitted
// the participant under.
func joinedName(t *testing.T, socketURL, name string) string {
	t.Helper()
	p, response, err := dialAndJoin(socketURL, name, "")
	if err != nil {
		t.Fatalf("join %s: %v", name, err)
	}
	if response.Type != TypeParticipant || response.Participant == nil {
		p.conn.Close()
		t.Fatalf("join %s response = %+v", name, response)
	}
	p.pump()
	t.Cleanup(func() {
		p.conn.Close()
		<-p.closed
	})
	return response.Participant.Name
}

func TestHubJoinNumbersANameAlreadyInTheRoom(t *testing.T) {
	_, socketURL := newFourSeatHub(t, time.Minute)
	joinTestParticipant(t, socketURL, "Sara", "")

	if got := joinedName(t, socketURL, "Sara"); got != "Sara-2" {
		t.Fatalf("second Sara joined as %q, want Sara-2", got)
	}
	if got := joinedName(t, socketURL, " sara "); got != "sara-3" {
		t.Fatalf("third Sara joined as %q, want sara-3", got)
	}
}

// A reloaded page joins again without its reconnect token while the old seat
// is still held. Numbering it would rename the participant on every reload.
func TestHubJoinKeepsTheNameOfASeatHeldForReconnect(t *testing.T) {
	hub, socketURL := newFourSeatHub(t, time.Minute)
	first := joinTestParticipant(t, socketURL, "Sara", "")

	first.reset()
	waitWithin(t, 3*time.Second, "the dropped seat is held", func() bool {
		return pendingCount(hub) == 1
	})

	if got := joinedName(t, socketURL, "Sara"); got != "Sara" {
		t.Fatalf("rejoin beside the held seat joined as %q, want Sara", got)
	}
	// The rejoined Sara is in the room, so the next one is numbered.
	if got := joinedName(t, socketURL, "Sara"); got != "Sara-2" {
		t.Fatalf("next Sara joined as %q, want Sara-2", got)
	}
}
