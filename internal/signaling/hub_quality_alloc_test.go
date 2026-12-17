package signaling

import (
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
)

// The 250 ms source-quality tick runs relayDownlinkQuality every time; with no
// measurement to relay it must not allocate, so the per-tick member and
// reading lists stay on the stack for a room of up to sixteen members.
func TestRelayDownlinkQualityNoMeasurementAllocatesNothing(t *testing.T) {
	h := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())
	defer h.Close()
	h.downlinkQualityForTest = func(string) (int, int, int) { return -1, -1, -1 }
	h.mu.Lock()
	for i := 0; i < 4; i++ {
		h.roomMembers[&client{participant: meeting.Participant{ID: fmt.Sprintf("p%d", i)}}] = struct{}{}
	}
	h.mu.Unlock()
	now := time.Now()
	h.relayDownlinkQuality(now)
	allocs := testing.AllocsPerRun(100, func() { h.relayDownlinkQuality(now) })
	if allocs != 0 {
		t.Fatalf("relayDownlinkQuality with no measurement allocated %v times per tick, want 0", allocs)
	}
}

// A downlink measurement that changed enough is encoded and queued without
// building a Message: the only allocation is the encoded frame itself.
func TestRelayDownlinkQualityMeasuredAllocs(t *testing.T) {
	h := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())
	defer h.Close()
	h.downlinkQualityForTest = func(string) (int, int, int) { return 30, 20, 0 }
	c := &client{
		conn:        &websocket.Conn{},
		outbound:    make(chan outFrame, 4),
		participant: meeting.Participant{ID: "p0"},
	}
	h.mu.Lock()
	h.roomMembers[c] = struct{}{}
	h.mu.Unlock()
	now := time.Now()
	allocs := testing.AllocsPerRun(100, func() {
		// Two seconds apart, so each run sends a new measurement.
		now = now.Add(2 * sourceQualityMinInterval)
		h.relayDownlinkQuality(now)
		select {
		case <-c.outbound:
		default:
			t.Fatal("no downlink quality frame queued")
		}
	})
	if allocs > 1 {
		t.Fatalf("relayDownlinkQuality with a measurement allocated %v times per send, want at most 1", allocs)
	}
}

// A media_state that does not resume video is fanned out from its prepared
// bytes: applying it must not allocate once the room's queues are drained.
func TestApplyMediaStateFanOutAllocatesNothing(t *testing.T) {
	h := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())
	defer h.Close()
	video := true
	msg := Message{Type: TypeMediaState, ParticipantID: "p0", VideoEnabled: &video}
	msg.prepare()
	sender := &client{conn: &websocket.Conn{}, outbound: make(chan outFrame, 4), participant: meeting.Participant{ID: "p0"}}
	members := []*client{sender}
	for i := 1; i < 3; i++ {
		members = append(members, &client{
			conn:        &websocket.Conn{},
			outbound:    make(chan outFrame, 4),
			participant: meeting.Participant{ID: fmt.Sprintf("p%d", i)},
		})
	}
	h.mu.Lock()
	for _, c := range members {
		h.roomMembers[c] = struct{}{}
	}
	h.mediaStates["p0"] = msg
	h.mu.Unlock()
	allocs := testing.AllocsPerRun(100, func() {
		h.applyMediaState(sender, msg)
		for _, c := range members[1:] {
			select {
			case <-c.outbound:
			default:
				t.Fatal("no media_state frame queued for a recipient")
			}
		}
	})
	if allocs != 0 {
		t.Fatalf("applyMediaState allocated %v times per media_state, want 0", allocs)
	}
}

// A steady downlink is re-sent once a second, so the ticks in between must not
// allocate the frame buffer for frames they never send.
func TestRelayDownlinkQualityNotDueAllocatesNothing(t *testing.T) {
	h := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())
	defer h.Close()
	h.downlinkQualityForTest = func(string) (int, int, int) { return 30, 20, 0 }
	c := &client{
		conn:        &websocket.Conn{},
		outbound:    make(chan outFrame, 4),
		participant: meeting.Participant{ID: "p0"},
	}
	h.mu.Lock()
	h.roomMembers[c] = struct{}{}
	h.mu.Unlock()
	now := time.Now()
	h.relayDownlinkQuality(now)
	select {
	case <-c.outbound:
	default:
		t.Fatal("no downlink quality frame queued for the first measurement")
	}
	next := now.Add(100 * time.Millisecond)
	allocs := testing.AllocsPerRun(100, func() {
		h.relayDownlinkQuality(next)
		select {
		case <-c.outbound:
			t.Fatal("a not-due downlink measurement was re-sent")
		default:
		}
	})
	if allocs != 0 {
		t.Fatalf("relayDownlinkQuality on a not-due tick allocated %v times, want 0", allocs)
	}
}

// Each 250 ms tick re-arms the refresh timer; it must reuse one timer rather
// than allocating a new AfterFunc per tick.
func TestRefreshSourceQualityTickAllocatesNothing(t *testing.T) {
	h := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())
	defer h.Close()
	h.refreshSourceQualityFn = func() {}
	h.forwardQualityForTest = func(string) (int, int, int, int) { return 0, 0, 0, 0 }
	h.downlinkQualityForTest = func(string) (int, int, int) { return -1, -1, -1 }
	h.mu.Lock()
	h.sourceQuality["p0"] = &sourceQualityState{}
	h.mu.Unlock()
	h.refreshSourceQuality()
	allocs := testing.AllocsPerRun(200, func() { h.refreshSourceQuality() })
	if allocs != 0 {
		t.Fatalf("refreshSourceQuality tick allocated %v times, want 0", allocs)
	}
}

// refreshSourceQuality can overlap with another timer arm (it clears
// sourceQualityRefreshArmed first), and noteSourceQuality runs from the client
// goroutines, so concurrent ticks and reports must be race-free.
func TestRefreshSourceQualityConcurrentTicksAreRaceFree(t *testing.T) {
	t.Parallel()
	h := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())
	defer h.Close()
	var tick atomic.Int32
	h.forwardQualityForTest = func(string) (int, int, int, int) {
		n := tick.Add(1)
		return 0, int(n/3%2) * 200, 0, 0
	}
	clients := make([]*client, 0, 3)
	h.mu.Lock()
	for i := 0; i < 3; i++ {
		c := &client{
			conn:        &websocket.Conn{},
			outbound:    make(chan outFrame, outboundQueueSize),
			participant: meeting.Participant{ID: fmt.Sprintf("p%d", i)},
		}
		h.roomMembers[c] = struct{}{}
		clients = append(clients, c)
	}
	h.mu.Unlock()
	for _, c := range clients {
		h.noteSourceQuality(c, 0, 0, 0, time.Now())
	}

	var wg sync.WaitGroup
	for g := 0; g < 2; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				h.refreshSourceQuality()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			h.noteSourceQuality(clients[i%len(clients)], (i%5)*40, 0, 0, time.Now())
		}
	}()
	wg.Wait()

	queued := 0
	for _, c := range clients {
		queued += len(c.outbound)
	}
	if queued == 0 {
		t.Fatal("concurrent source quality ticks queued no frames")
	}
}

// relayDownlinkQuality reads each member's participant ID while the hand-state
// handler rewrites c.participant under h.mu, so the read must be under the lock.
func TestRelayDownlinkQualityParticipantWriteRaceFree(t *testing.T) {
	h := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())
	defer h.Close()
	h.downlinkQualityForTest = func(string) (int, int, int) { return 30, 20, 0 }
	c := &client{
		conn:        &websocket.Conn{},
		outbound:    make(chan outFrame, 1024),
		participant: meeting.Participant{ID: "p0"},
	}
	h.mu.Lock()
	h.roomMembers[c] = struct{}{}
	h.mu.Unlock()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			h.mu.Lock()
			c.participant = meeting.Participant{ID: fmt.Sprintf("p%d", i%2)}
			h.mu.Unlock()
		}
	}()
	now := time.Now()
	for i := 0; i < 200; i++ {
		now = now.Add(2 * sourceQualityMinInterval)
		h.relayDownlinkQuality(now)
	}
	wg.Wait()
}
