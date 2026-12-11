package meeting

import "testing"

func mustRaise(t *testing.T, m *Meeting, id string, raised bool) []Participant {
	t.Helper()
	changed, err := m.SetRaisedHand(id, raised)
	if err != nil {
		t.Fatalf("SetRaisedHand(%s, %v) error = %v", id, raised, err)
	}
	return changed
}

func mustGet(t *testing.T, m *Meeting, id string) Participant {
	t.Helper()
	participant, ok := m.Get(id)
	if !ok {
		t.Fatalf("participant %s missing", id)
	}
	return participant
}

func TestHandVersionStampsEveryChangedRecordWithANewerValue(t *testing.T) {
	m := New(10)
	a, _ := m.Join("A")
	b, _ := m.Join("B")
	c, _ := m.Join("C")

	raised := mustRaise(t, m, a.ID, true)
	if len(raised) != 1 || raised[0].HandVersion != 1 {
		t.Fatalf("A raise = %+v, want one record at version 1", raised)
	}
	mustRaise(t, m, b.ID, true)
	mustRaise(t, m, c.ID, true)

	// A lowers: A itself plus B and C, who each move up one place.
	lowered := mustRaise(t, m, a.ID, false)
	if len(lowered) != 3 {
		t.Fatalf("A lower changed %d records, want 3", len(lowered))
	}
	seen := map[int64]bool{}
	for _, participant := range lowered {
		if participant.HandVersion <= 3 {
			t.Fatalf("%s version = %d, want a value above the earlier raises", participant.Name, participant.HandVersion)
		}
		if seen[participant.HandVersion] {
			t.Fatalf("version %d used twice in one change", participant.HandVersion)
		}
		seen[participant.HandVersion] = true
		if stored := mustGet(t, m, participant.ID); stored.HandVersion != participant.HandVersion {
			t.Fatalf("stored version for %s = %d, returned %d", participant.Name, stored.HandVersion, participant.HandVersion)
		}
	}
}

func TestHandVersionOfUntouchedParticipantIsKept(t *testing.T) {
	m := New(10)
	y, _ := m.Join("Y")
	a, _ := m.Join("A")

	mustRaise(t, m, y.ID, true)
	yVersion := mustGet(t, m, y.ID).HandVersion
	mustRaise(t, m, a.ID, true)

	// A sits behind Y in the queue, so lowering A moves nobody else's place.
	lowered := mustRaise(t, m, a.ID, false)
	for _, participant := range lowered {
		if participant.ID == y.ID && participant.HandVersion != yVersion {
			t.Fatalf("Y listed with version %d after A's lower, want unchanged %d", participant.HandVersion, yVersion)
		}
	}
	if got := mustGet(t, m, y.ID).HandVersion; got != yVersion {
		t.Fatalf("Y version = %d after A's lower, want unchanged %d", got, yVersion)
	}
	if mustGet(t, m, a.ID).HandVersion <= yVersion {
		t.Fatalf("A's lower version must be newer than Y's raise version %d", yVersion)
	}
}

func TestHandVersionStampsRenumberedParticipantsOnDeparture(t *testing.T) {
	m := New(10)
	a, _ := m.Join("A")
	b, _ := m.Join("B")
	c, _ := m.Join("C")
	mustRaise(t, m, a.ID, true)
	mustRaise(t, m, b.ID, true)
	mustRaise(t, m, c.ID, true)
	before := mustGet(t, m, b.ID).HandVersion

	left, changed := m.LeaveWithHandChanges(a.ID)
	if !left || len(changed) != 2 {
		t.Fatalf("A leave = %v, %+v; want left with two renumbered records", left, changed)
	}
	for _, participant := range changed {
		if participant.HandVersion <= before {
			t.Fatalf("%s renumbered to %d, want a version above %d", participant.Name, participant.HandVersion, before)
		}
	}
}

func TestHandVersionUnchangedWhenNothingChanges(t *testing.T) {
	m := New(10)
	a, _ := m.Join("A")
	mustRaise(t, m, a.ID, true)
	version := mustGet(t, m, a.ID).HandVersion

	changed, err := m.SetRaisedHand(a.ID, true)
	if err != nil || changed != nil {
		t.Fatalf("duplicate raise = %+v, %v; want a no-op", changed, err)
	}
	if got := mustGet(t, m, a.ID).HandVersion; got != version {
		t.Fatalf("version = %d after duplicate raise, want %d", got, version)
	}
}
