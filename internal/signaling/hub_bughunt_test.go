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
