package signaling

import (
	"log/slog"
	"testing"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
	"github.com/gorilla/websocket"
)

// A join that cancels chat history expiry and then fails before it is
// announced must re-arm the expiry, or the emptied room keeps its history.
func TestFailedUnannouncedJoinRearmsChatHistoryExpiry(t *testing.T) {
	oldExpiry := chatHistoryExpiry
	chatHistoryExpiry = 20 * time.Millisecond
	t.Cleanup(func() { chatHistoryExpiry = oldExpiry })

	hub := NewHub(meeting.New(2), config.NewStore(config.Config{RetainChatHistory: true}), slog.Default())
	defer hub.Close()

	hub.recordChatMessage(chatRoomID, ChatHistoryEntry{ID: "m1", Text: "kept"})
	hub.scheduleChatHistoryExpiry(chatRoomID)

	// The join path: the room is empty again only until this join lands, and
	// the join cancels the pending expiry.
	participant, err := hub.Meeting.Join("Late")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	hub.cancelChatHistoryExpiry(chatRoomID)

	// A later failure in the join path releases the slot without announcing.
	hub.removeClientParticipant(&client{participant: participant})

	waitForHubCondition(t, "failed unannounced join left chat history without an expiry", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return hub.chatHistory[chatRoomID] == nil
	})
}

// Departing a participant who holds a raised hand renumbers the queue; every
// remaining participant must be told, and each client's cached copy updated.
func TestDepartureBroadcastsRenumberedHandQueue(t *testing.T) {
	hub := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())
	t.Cleanup(hub.Close)

	first, err := hub.Meeting.Join("First")
	if err != nil {
		t.Fatalf("join first: %v", err)
	}
	second, err := hub.Meeting.Join("Second")
	if err != nil {
		t.Fatalf("join second: %v", err)
	}
	third, err := hub.Meeting.Join("Third")
	if err != nil {
		t.Fatalf("join third: %v", err)
	}
	for _, p := range []meeting.Participant{first, second, third} {
		if _, err := hub.Meeting.SetRaisedHand(p.ID, true); err != nil {
			t.Fatalf("raise hand: %v", err)
		}
	}

	newClient := func(p meeting.Participant) *client {
		c := &client{conn: &websocket.Conn{}, outbound: make(chan outFrame, 16), participant: p}
		hub.mu.Lock()
		hub.clients[c] = struct{}{}
		hub.roomMembers[c] = struct{}{}
		hub.mu.Unlock()
		// Runs before hub.Close (LIFO), which would otherwise close the fake
		// connections.
		t.Cleanup(func() {
			hub.mu.Lock()
			delete(hub.clients, c)
			delete(hub.roomMembers, c)
			hub.mu.Unlock()
		})
		return c
	}
	newClient(first)
	secondClient := newClient(second)
	thirdClient := newClient(third)

	hub.removeParticipant(first)

	// Drain the watcher's queue: the left event first, then one hand_state per
	// participant whose queue position changed.
	var frames []*Message
	for len(frames) < 3 {
		select {
		case frame := <-thirdClient.outbound:
			frames = append(frames, frame.msg)
		case <-time.After(2 * time.Second):
			t.Fatalf("got %d frames, want 3", len(frames))
		}
	}
	if frames[0].Type != TypeLeft || frames[0].Participant == nil || frames[0].Participant.ID != first.ID {
		t.Fatalf("first frame = %+v, want left event for first", frames[0])
	}
	want := []struct {
		id    string
		order int
	}{{second.ID, 1}, {third.ID, 2}}
	for index, expected := range want {
		msg := frames[index+1]
		if msg.Type != TypeHandState || msg.ParticipantID != expected.id || msg.HandOrder != expected.order {
			t.Fatalf("hand frame %d = %+v, want participant %s at order %d", index, msg, expected.id, expected.order)
		}
		if msg.HandRaised == nil || !*msg.HandRaised {
			t.Fatalf("hand frame %d lost raised state: %+v", index, msg)
		}
	}

	hub.mu.RLock()
	defer hub.mu.RUnlock()
	if secondClient.participant.HandOrder != 1 || thirdClient.participant.HandOrder != 2 {
		t.Fatalf("cached hand orders = %d, %d; want 1, 2", secondClient.participant.HandOrder, thirdClient.participant.HandOrder)
	}
}
