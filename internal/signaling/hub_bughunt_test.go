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
