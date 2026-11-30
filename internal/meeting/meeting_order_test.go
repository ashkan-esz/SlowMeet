package meeting

import (
	"testing"
	"time"
)

func TestListReturnsParticipantsInJoinOrder(t *testing.T) {
	m := New(10)
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	// Inserted out of join order, with a tie on JoinedAt broken by ID.
	m.participants["c"] = Participant{ID: "c", Name: "Late", JoinedAt: base.Add(2 * time.Second)}
	m.participants["b"] = Participant{ID: "b", Name: "TieB", JoinedAt: base.Add(time.Second)}
	m.participants["a"] = Participant{ID: "a", Name: "First", JoinedAt: base}
	m.participants["d"] = Participant{ID: "d", Name: "TieD", JoinedAt: base.Add(time.Second)}

	want := []string{"a", "b", "d", "c"}
	for range 20 {
		list := m.List()
		if len(list) != len(want) {
			t.Fatalf("List() returned %d participants, want %d", len(list), len(want))
		}
		for i, participant := range list {
			if participant.ID != want[i] {
				t.Fatalf("List()[%d] = %q, want %q", i, participant.ID, want[i])
			}
		}
	}
}
