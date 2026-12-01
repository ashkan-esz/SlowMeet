package meeting

import "testing"

func TestLeaveWithHandChangesReportsRenumberedQueue(t *testing.T) {
	m := New(4)
	first := mustJoin(t, m, "First")
	second := mustJoin(t, m, "Second")
	third := mustJoin(t, m, "Third")
	fourth := mustJoin(t, m, "Fourth")
	for _, p := range []Participant{first, second, third, fourth} {
		if _, err := m.SetRaisedHand(p.ID, true); err != nil {
			t.Fatalf("SetRaisedHand(%s) error = %v", p.Name, err)
		}
	}

	left, changed := m.LeaveWithHandChanges(second.ID)
	if !left {
		t.Fatal("LeaveWithHandChanges() left = false, want true")
	}
	if len(changed) != 2 || changed[0].ID != third.ID || changed[0].HandOrder != 2 ||
		changed[1].ID != fourth.ID || changed[1].HandOrder != 3 {
		t.Fatalf("changed = %+v, want third at 2 and fourth at 3", changed)
	}

	// Removing the last queued hand renumbers nobody.
	left, changed = m.LeaveWithHandChanges(fourth.ID)
	if !left || len(changed) != 0 {
		t.Fatalf("leave last queued = (%v, %+v), want (true, none)", left, changed)
	}

	// A participant without a raised hand, and unknown IDs, change nothing.
	plain := mustJoin(t, m, "Plain")
	if left, changed := m.LeaveWithHandChanges(plain.ID); !left || len(changed) != 0 {
		t.Fatalf("leave plain = (%v, %+v), want (true, none)", left, changed)
	}
	if left, changed := m.LeaveWithHandChanges("missing"); left || changed != nil {
		t.Fatalf("leave missing = (%v, %+v), want (false, nil)", left, changed)
	}

	for _, p := range m.List() {
		if p.ID == third.ID && p.HandOrder != 2 {
			t.Fatalf("stored HandOrder for third = %d, want 2", p.HandOrder)
		}
	}
}

func TestLeaveDelegatesToLeaveWithHandChanges(t *testing.T) {
	m := New(2)
	first := mustJoin(t, m, "First")
	if !m.Leave(first.ID) || m.Leave(first.ID) {
		t.Fatal("Leave() should report the first removal only")
	}
}

func mustJoin(t *testing.T, m *Meeting, name string) Participant {
	t.Helper()
	p, err := m.Join(name)
	if err != nil {
		t.Fatalf("Join(%s) error = %v", name, err)
	}
	return p
}
