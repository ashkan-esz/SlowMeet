package signaling

import (
	"testing"
	"time"
)

// drainRoomFullFrames counts the room_full frames queued for a member.
func drainRoomFullFrames(c *client) int {
	count := 0
	for {
		select {
		case frame := <-c.outbound:
			if frame.msg != nil && frame.msg.Type == TypeRoomFull {
				count++
			}
		default:
			return count
		}
	}
}

func TestRoomFullNoticeIsThrottled(t *testing.T) {
	h := newDeferTestHub(t)
	member := newDeferTestClient("member")
	h.mu.Lock()
	h.roomMembers[member] = struct{}{}
	h.mu.Unlock()

	// Repeated refusals from fresh sockets must not each notify the room.
	h.broadcastRoomFull()
	h.broadcastRoomFull()
	h.broadcastRoomFull()
	if got := drainRoomFullFrames(member); got != 1 {
		t.Fatalf("room_full notices within one interval = %d, want 1", got)
	}

	// Once the interval has passed, the next refusal is announced again.
	h.mu.Lock()
	h.lastRoomFullNotice = time.Now().Add(-roomFullNoticeInterval - time.Millisecond)
	h.mu.Unlock()
	h.broadcastRoomFull()
	if got := drainRoomFullFrames(member); got != 1 {
		t.Fatalf("room_full notices after the interval = %d, want 1", got)
	}
}

func TestChatHistoryExpiryKeepsHistoryForJoinDuringExpiry(t *testing.T) {
	h := newDeferTestHub(t)
	history := &roomChatHistory{messages: []ChatHistoryEntry{{Text: "kept"}}}
	h.mu.Lock()
	h.chatHistory[chatRoomID] = history
	h.mu.Unlock()

	// Hold h.mu so expiry stalls, then join the room while it is stalled. The
	// join's Meeting.Join runs without h.mu, as it does in the join handler.
	// Expiry must see the participant when it checks occupancy, and so keep
	// the history, instead of checking an empty room and deleting it.
	h.mu.Lock()
	done := make(chan struct{})
	go func() {
		h.expireChatHistory(chatRoomID, history, 0)
		close(done)
	}()
	// The assertion below holds for every interleaving: with the fix, expiry
	// either runs before the join or waits on h.mu until the join is done, so
	// the history survives either way. The sleep only gives the goroutine a
	// head start to reach the occupancy check first, which is the ordering
	// that exposed the old bug. It is not needed for correctness, and expiry
	// exposes no hook to wait on instead.
	time.Sleep(50 * time.Millisecond)
	if _, err := h.Meeting.Join("Ali"); err != nil {
		h.mu.Unlock()
		t.Fatalf("join error = %v", err)
	}
	h.mu.Unlock()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("expireChatHistory did not return")
	}
	h.mu.RLock()
	current := h.chatHistory[chatRoomID]
	h.mu.RUnlock()
	if current != history {
		t.Fatal("chat history was deleted while a participant was in the room")
	}
}

func TestResumeCarriesCurrentHandOrder(t *testing.T) {
	h := newDeferTestHub(t)
	first, err := h.Meeting.Join("Ali")
	if err != nil {
		t.Fatalf("join first: %v", err)
	}
	second, err := h.Meeting.Join("Sara")
	if err != nil {
		t.Fatalf("join second: %v", err)
	}
	if _, err := h.Meeting.SetRaisedHand(second.ID, true); err != nil {
		t.Fatalf("raise second: %v", err)
	}
	// The first participant raises its hand second, so its disconnect-time
	// copy records queue position 2.
	changed, err := h.Meeting.SetRaisedHand(first.ID, true)
	if err != nil || len(changed) != 1 || changed[0].HandOrder != 2 {
		t.Fatalf("raise first = %+v, %v; want order 2", changed, err)
	}
	staleCopy := changed[0]

	// The first participant drops into its grace window, and then the second
	// leaves for good, which moves the first to position 1 in the meeting.
	oldClient := newDeferTestClient(first.ID)
	oldClient.conn = nil
	const token = "resume-token"
	h.mu.Lock()
	h.pending[token] = &pendingReconnect{participant: staleCopy, token: token, client: oldClient}
	h.mu.Unlock()
	if left, _ := h.Meeting.LeaveWithHandChanges(second.ID); !left {
		t.Fatal("second did not leave")
	}

	resumed, ok, _ := h.reclaim(newDeferTestClient(""), token)
	if !ok {
		t.Fatal("reclaim did not resume the pending participant")
	}
	if resumed.HandOrder != 1 {
		t.Fatalf("resumed HandOrder = %d, want the current position 1", resumed.HandOrder)
	}
}
