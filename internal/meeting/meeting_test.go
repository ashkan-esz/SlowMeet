package meeting

import (
	"errors"
	"strings"
	"testing"
)

func TestJoinAndLeaveParticipant(t *testing.T) {
	m := New(2)
	first, err := m.Join(" Ashkan ")
	if err != nil {
		t.Fatalf("first Join() error = %v", err)
	}
	if first.Name != "Ashkan" || first.ID == "" {
		t.Fatalf("unexpected participant: %+v", first)
	}

	if _, err := m.Join("Ali"); err != nil {
		t.Fatalf("second Join() error = %v", err)
	}
	if _, err := m.Join("Sara"); !errors.Is(err, ErrMeetingFull) {
		t.Fatalf("third Join() error = %v, want ErrMeetingFull", err)
	}

	if !m.Leave(first.ID) || m.Leave("missing") {
		t.Fatal("unexpected leave result")
	}
	if got := len(m.List()); got != 1 {
		t.Fatalf("List() length = %d, want 1", got)
	}
	if got := m.Count(); got != 1 {
		t.Fatalf("Count() = %d, want 1", got)
	}
}

func TestJoinRejectsInvalidNames(t *testing.T) {
	m := New(5)
	for _, name := range []string{"", "   ", string(make([]byte, 33)), "Ash\nkan", string([]byte{0xff})} {
		if _, err := m.Join(name); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Join(%q) error = %v, want ErrInvalidName", name, err)
		}
	}
}

func TestSetMaxParticipantsDoesNotEvictExistingParticipants(t *testing.T) {
	m := New(3)
	for _, name := range []string{"Ashkan", "Ali", "Sara"} {
		if _, err := m.Join(name); err != nil {
			t.Fatalf("Join(%q) error = %v", name, err)
		}
	}

	m.SetMaxParticipants(1)
	if got := m.Count(); got != 3 {
		t.Fatalf("Count() = %d, want existing participants preserved", got)
	}
	if _, err := m.Join("Reza"); !errors.Is(err, ErrMeetingFull) {
		t.Fatalf("Join() error = %v, want ErrMeetingFull", err)
	}
}

func TestRaisedHandQueueIsFIFOAndCompacts(t *testing.T) {
	m := New(3)
	first, _ := m.Join("Ashkan")
	second, _ := m.Join("Ali")
	third, _ := m.Join("Sara")

	changed, err := m.SetRaisedHand(first.ID, true)
	if err != nil || len(changed) != 1 || changed[0].HandOrder != 1 {
		t.Fatalf("first raise = %+v, error = %v", changed, err)
	}
	changed, err = m.SetRaisedHand(second.ID, true)
	if err != nil || len(changed) != 1 || changed[0].HandOrder != 2 {
		t.Fatalf("second raise = %+v, error = %v", changed, err)
	}
	if changed, err = m.SetRaisedHand(second.ID, true); err != nil || changed != nil {
		t.Fatalf("duplicate raise = %+v, error = %v, want no change", changed, err)
	}

	changed, err = m.SetRaisedHand(first.ID, false)
	if err != nil || len(changed) != 2 {
		t.Fatalf("first lower = %+v, error = %v, want two changed participants", changed, err)
	}
	if changed[0].ID != first.ID || changed[0].RaisedHand || changed[0].HandOrder != 0 ||
		changed[1].ID != second.ID || !changed[1].RaisedHand || changed[1].HandOrder != 1 {
		t.Fatalf("compacted queue = %+v", changed)
	}
	if changed, err = m.SetRaisedHand(first.ID, false); err != nil || changed != nil {
		t.Fatalf("duplicate lower = %+v, error = %v, want no change", changed, err)
	}

	if changed, err = m.SetRaisedHand("missing", true); !errors.Is(err, ErrParticipantNotFound) || changed != nil {
		t.Fatalf("unknown participant = %+v, error = %v", changed, err)
	}
	if !m.Leave(second.ID) {
		t.Fatal("expected raised participant leave to succeed")
	}
	if got := m.List(); len(got) != 2 {
		t.Fatalf("participants after leave = %d, want 2", len(got))
	}
	if changed, err = m.SetRaisedHand(third.ID, true); err != nil || len(changed) != 1 || changed[0].HandOrder != 1 {
		t.Fatalf("raise after leave = %+v, error = %v", changed, err)
	}
}

func TestJoinNumbersANameAlreadyInTheRoom(t *testing.T) {
	m := New(10)
	for _, step := range []struct{ name, want string }{
		{"Sara", "Sara"},
		{"Sara", "Sara-2"},
		{" sara ", "sara-3"}, // letter case does not make a name different
		{"Sara-2", "Sara-2-2"},
		{"Ali", "Ali"},
	} {
		got, err := m.Join(step.name)
		if err != nil {
			t.Fatalf("Join(%q) error = %v", step.name, err)
		}
		if got.Name != step.want {
			t.Fatalf("Join(%q) name = %q, want %q", step.name, got.Name, step.want)
		}
	}
}

func TestJoinReusesANumberFreedByALeave(t *testing.T) {
	m := New(10)
	if _, err := m.Join("Sara"); err != nil {
		t.Fatal(err)
	}
	second, err := m.Join("Sara")
	if err != nil {
		t.Fatal(err)
	}
	if third, err := m.Join("Sara"); err != nil || third.Name != "Sara-3" {
		t.Fatalf("third Join() = %+v, error = %v, want Sara-3", third, err)
	}
	m.Leave(second.ID)
	if again, err := m.Join("Sara"); err != nil || again.Name != "Sara-2" {
		t.Fatalf("Join() after leave = %+v, error = %v, want Sara-2", again, err)
	}
}

func TestJoinShortensALongNameToFitItsNumber(t *testing.T) {
	m := New(20)
	long := strings.Repeat("a", 32)
	if _, err := m.Join(long); err != nil {
		t.Fatal(err)
	}
	second, err := m.Join(long)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("a", 30) + "-2"; second.Name != want {
		t.Fatalf("second name = %q, want %q", second.Name, want)
	}

	// The cut must not end on a space or on a joiner with nothing after it.
	spaced := strings.Repeat("b", 29) + " cd"
	if _, err := m.Join(spaced); err != nil {
		t.Fatal(err)
	}
	trimmed, err := m.Join(spaced)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("b", 29) + "-2"; trimmed.Name != want {
		t.Fatalf("trimmed name = %q, want %q", trimmed.Name, want)
	}
	for _, participant := range m.List() {
		if !validName(participant.Name) {
			t.Errorf("stored name %q is not a valid name", participant.Name)
		}
	}
}

func TestJoinIgnoringSkipsTheGivenParticipants(t *testing.T) {
	m := New(10)
	held, err := m.Join("Sara")
	if err != nil {
		t.Fatal(err)
	}
	isHeld := func(id string) bool { return id == held.ID }
	rejoined, err := m.JoinIgnoring("Sara", isHeld)
	if err != nil || rejoined.Name != "Sara" {
		t.Fatalf("JoinIgnoring() = %+v, error = %v, want Sara", rejoined, err)
	}
	if next, err := m.JoinIgnoring("Sara", isHeld); err != nil || next.Name != "Sara-2" {
		t.Fatalf("next JoinIgnoring() = %+v, error = %v, want Sara-2", next, err)
	}
}
