package signaling

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func (p *testParticipant) downlinkQuality() []Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	var found []Message
	for _, msg := range p.events {
		if msg.Type == TypeDownlinkQuality {
			found = append(found, msg)
		}
	}
	return found
}

// Each room member is told its own download as the SFU measures it from that
// member's transport-cc feedback, and only its own: a worsening at once, the
// current value about once a second otherwise, nothing without a
// measurement.
func TestHubTellsEachMemberItsOwnDownlink(t *testing.T) {
	t.Parallel()
	var measured sync.Mutex
	downlinks := map[string][3]int{}
	set := func(participantID string, loss10, jitterMs int) {
		measured.Lock()
		downlinks[participantID] = [3]int{loss10, jitterMs, 0}
		measured.Unlock()
	}
	setQueue := func(participantID string, queueMs int) {
		measured.Lock()
		value := downlinks[participantID]
		value[2] = queueMs
		downlinks[participantID] = value
		measured.Unlock()
	}
	_, socketURL := newFourSeatHub(t, 5*time.Second, func(h *Hub) {
		h.downlinkQualityForTest = func(participantID string) (int, int, int) {
			measured.Lock()
			defer measured.Unlock()
			if value, ok := downlinks[participantID]; ok {
				return value[0], value[1], value[2]
			}
			return -1, -1, -1
		}
	})
	avery := joinTestParticipant(t, socketURL, "Avery", "")
	blake := joinTestParticipant(t, socketURL, "Blake", "")
	waitForRoster(t, []*testParticipant{avery, blake})
	set(avery.id, 0, 2)

	waitWithin(t, 2*time.Second, "Avery is told its downlink", func() bool { return len(avery.downlinkQuality()) >= 1 })
	if got := avery.downlinkQuality()[0]; got.ParticipantID != avery.id || got.PacketLoss10 != 0 || got.JitterMs != 2 {
		t.Fatalf("Avery's downlink_quality = %+v, want its own loss 0 jitter 2", got)
	}

	// Steady: about once a second, not on every 250 ms refresh.
	before := len(avery.downlinkQuality())
	time.Sleep(2200 * time.Millisecond)
	if sent := len(avery.downlinkQuality()) - before; sent < 1 || sent > 3 {
		t.Fatalf("Avery got %d downlink_quality messages in 2.2 s of a steady link, want 1-3", sent)
	}

	// A worsening goes out at once.
	set(avery.id, 120, 30)
	waitWithin(t, 600*time.Millisecond, "a worsening reaches Avery at once", func() bool {
		messages := avery.downlinkQuality()
		last := messages[len(messages)-1]
		return last.PacketLoss10 == 120 && last.JitterMs == 30
	})
	// An easing within the next second or so.
	set(avery.id, 0, 2)
	waitWithin(t, 1600*time.Millisecond, "an easing reaches Avery", func() bool {
		messages := avery.downlinkQuality()
		return messages[len(messages)-1].PacketLoss10 == 0
	})
	// A queue that builds goes out at once too, with the loss and jitter.
	setQueue(avery.id, 450)
	waitWithin(t, 600*time.Millisecond, "a growing queue reaches Avery at once", func() bool {
		messages := avery.downlinkQuality()
		last := messages[len(messages)-1]
		return last.QueueDelayMs == 450 && last.JitterMs == 2
	})

	// Blake has no measurement, so it is told nothing, and never Avery's.
	if got := blake.downlinkQuality(); len(got) != 0 {
		t.Fatalf("Blake, unmeasured, got %d downlink_quality messages: %+v", len(got), got[0])
	}
	set(blake.id, 80, 5)
	waitWithin(t, 2*time.Second, "Blake is told its own downlink", func() bool { return len(blake.downlinkQuality()) >= 1 })
	for _, msg := range blake.downlinkQuality() {
		if msg.ParticipantID != blake.id || msg.PacketLoss10 != 80 {
			t.Fatalf("Blake got %+v, want only its own loss 80", msg)
		}
	}
	for _, msg := range avery.downlinkQuality() {
		if msg.ParticipantID != avery.id {
			t.Fatalf("Avery got another participant's downlink: %+v", msg)
		}
	}
}

// An overloaded listener of a microphone is reported in the same message,
// apart from the video's viewers, at once and once when it ends.
func TestHubTellsASpeakerAListenerIsOverloaded(t *testing.T) {
	t.Parallel()
	var overloaded atomic.Pointer[map[string]bool]
	_, socketURL := newFourSeatHub(t, 5*time.Second, func(h *Hub) {
		h.downlinkQualityForTest = func(string) (int, int, int) { return -1, -1, -1 }
		h.listenersOverloadedForTest = func() map[string]bool {
			if state := overloaded.Load(); state != nil {
				return *state
			}
			return nil
		}
	})
	avery := joinTestParticipant(t, socketURL, "Avery", "")
	blake := joinTestParticipant(t, socketURL, "Blake", "")
	waitForRoster(t, []*testParticipant{avery, blake})
	overloaded.Store(&map[string]bool{avery.id: true})
	last := func() Message { messages := avery.viewersOverloaded(); return messages[len(messages)-1] }
	waitWithin(t, 2*time.Second, "Avery is told a listener is overloaded", func() bool {
		return len(avery.viewersOverloaded()) > 0 && last().ListenersOverloaded && !last().ViewersOverloaded
	})
	overloaded.Store(nil)
	waitWithin(t, 2*time.Second, "Avery is told it ended", func() bool { return !last().ListenersOverloaded })
	if got := blake.viewersOverloaded(); len(got) != 0 {
		t.Fatalf("Blake got %+v", got[0])
	}
}

// downlink_quality is the server's to send; a client sending it is refused.
func TestDownlinkQualityIsServerOnly(t *testing.T) {
	t.Parallel()
	if err := (Message{Version: ProtocolVersion, Type: TypeDownlinkQuality, PacketLoss10: 0}).Validate(); err == nil {
		t.Fatal("a client-sent downlink_quality validated")
	}
}

func (p *testParticipant) viewersOverloaded() []Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	var found []Message
	for _, msg := range p.events {
		if msg.Type == TypeViewersOverloaded {
			found = append(found, msg)
		}
	}
	return found
}

// A publisher whose every viewer is on an overloaded download is told so at
// once, again about once a second while it lasts, and once when it ends;
// nobody else is told anything. It reaches a publisher whose own download is
// unmeasured (it receives nothing), which downlink_quality never would.
func TestHubTellsAPublisherItsViewersAreOverloaded(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	overloaded := map[string]bool{}
	_, socketURL := newFourSeatHub(t, 5*time.Second, func(h *Hub) {
		h.downlinkQualityForTest = func(string) (int, int, int) { return -1, -1, -1 }
		h.viewersOverloadedForTest = func() map[string]bool {
			mu.Lock()
			defer mu.Unlock()
			if len(overloaded) == 0 {
				return nil
			}
			out := map[string]bool{}
			for id, over := range overloaded {
				out[id] = over
			}
			return out
		}
	})
	avery := joinTestParticipant(t, socketURL, "Avery", "")
	blake := joinTestParticipant(t, socketURL, "Blake", "")
	waitForRoster(t, []*testParticipant{avery, blake})
	time.Sleep(600 * time.Millisecond)
	if got := avery.viewersOverloaded(); len(got) != 0 {
		t.Fatalf("Avery was told %+v before its viewers were overloaded", got[0])
	}

	mu.Lock()
	overloaded[avery.id] = true
	mu.Unlock()
	waitWithin(t, 600*time.Millisecond, "Avery is told at once that its viewers are overloaded", func() bool {
		messages := avery.viewersOverloaded()
		return len(messages) > 0 && messages[len(messages)-1].ViewersOverloaded
	})
	if got := avery.viewersOverloaded()[0]; got.ParticipantID != avery.id {
		t.Fatalf("Avery's viewers_overloaded = %+v, want its own participant ID", got)
	}
	before := len(avery.viewersOverloaded())
	time.Sleep(2200 * time.Millisecond)
	if sent := len(avery.viewersOverloaded()) - before; sent < 1 || sent > 3 {
		t.Fatalf("Avery got %d viewers_overloaded messages in 2.2 s of overload, want 1-3", sent)
	}

	mu.Lock()
	delete(overloaded, avery.id)
	mu.Unlock()
	waitWithin(t, 600*time.Millisecond, "Avery is told at once that the overload ended", func() bool {
		messages := avery.viewersOverloaded()
		return !messages[len(messages)-1].ViewersOverloaded
	})
	ended := len(avery.viewersOverloaded())
	time.Sleep(1500 * time.Millisecond)
	if got := len(avery.viewersOverloaded()); got != ended {
		t.Fatalf("Avery got %d more viewers_overloaded messages after the overload ended, want none", got-ended)
	}
	if got := blake.viewersOverloaded(); len(got) != 0 {
		t.Fatalf("Blake, whose viewers are fine, got %+v", got[0])
	}
}

// viewers_overloaded is the server's to send; a client sending it is refused.
func TestViewersOverloadedIsServerOnly(t *testing.T) {
	t.Parallel()
	if err := (Message{Version: ProtocolVersion, Type: TypeViewersOverloaded, ViewersOverloaded: true}).Validate(); err == nil {
		t.Fatal("a client-sent viewers_overloaded validated")
	}
}
