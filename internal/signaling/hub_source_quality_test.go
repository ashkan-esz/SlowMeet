package signaling

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
)

// newKeepaliveHub is a hub with a sender and a receiver in the room and a
// source-quality state for the sender bound to its admitted client. The test
// drives relaySourceQuality with explicit times (a fake clock) and the
// measurements through forwardQualityForTest; no refresh timer runs. Frames
// the receiver is sent are read from its outbound queue.
func newKeepaliveHub(t *testing.T, measure *[4]int) (*Hub, *client, *client) {
	t.Helper()
	h := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())
	t.Cleanup(h.Close)
	h.forwardQualityForTest = func(string) (int, int, int, int) {
		return measure[0], measure[1], measure[2], measure[3]
	}
	sender := &client{conn: &websocket.Conn{}, outbound: make(chan outFrame, 8), participant: meeting.Participant{ID: "p0"}}
	receiver := &client{conn: &websocket.Conn{}, outbound: make(chan outFrame, 8), participant: meeting.Participant{ID: "p1"}}
	h.mu.Lock()
	h.roomMembers[sender] = struct{}{}
	h.roomMembers[receiver] = struct{}{}
	h.sourceQuality["p0"] = &sourceQualityState{client: sender, reportedLoss10: -1, reportedJitterMs: -1, reportedAudioJitterMs: -1}
	h.mu.Unlock()
	return h, sender, receiver
}

// A steady, measured uplink is re-sent once sourceQualityKeepaliveInterval has
// passed since its last send, and not before: the browser ages a sender's
// report out after 5 s, so a steady bad uplink must keep arriving.
func TestSourceQualityKeepaliveReSendsSteadyValueAfterInterval(t *testing.T) {
	t.Parallel()
	measure := [4]int{0, 80, 2, 2} // audio loss, video loss, audio jitter, video jitter
	h, _, receiver := newKeepaliveHub(t, &measure)
	start := time.Now()

	h.relaySourceQuality("p0", start)
	if got := len(receiver.outbound); got != 1 {
		t.Fatalf("first measurement: receiver got %d frames, want 1", got)
	}
	<-receiver.outbound
	h.relaySourceQuality("p0", start.Add(sourceQualityKeepaliveInterval-100*time.Millisecond))
	if got := len(receiver.outbound); got != 0 {
		t.Fatalf("unchanged value before the keepalive interval: receiver got %d frames, want 0", got)
	}
	h.relaySourceQuality("p0", start.Add(sourceQualityKeepaliveInterval))
	if got := len(receiver.outbound); got != 1 {
		t.Fatalf("unchanged value after the keepalive interval: receiver got %d frames, want 1", got)
	}
	if frame := decodeOutFrame(t, <-receiver.outbound); frame.UplinkLoss10 != 80 {
		t.Fatalf("keepalive frame = %+v, want the steady loss 80", frame)
	}
}

// An unmeasured sender (every value -1) is never re-sent on the keepalive, and
// the keepalive does not turn -1 into a value: a measurement that disappears is
// relayed as -1 and then left alone.
func TestSourceQualityKeepaliveSkipsUnmeasuredSender(t *testing.T) {
	t.Parallel()
	measure := [4]int{0, 80, 2, 2}
	h, _, receiver := newKeepaliveHub(t, &measure)
	start := time.Now()

	h.relaySourceQuality("p0", start)
	if got := len(receiver.outbound); got != 1 {
		t.Fatalf("first measurement: receiver got %d frames, want 1", got)
	}
	measure = [4]int{-1, -1, -1, -1}
	h.relaySourceQuality("p0", start.Add(1500*time.Millisecond))
	if got := len(receiver.outbound); got != 2 {
		t.Fatalf("a measurement that went away: receiver got %d frames, want 2", got)
	}
	<-receiver.outbound
	if frame := decodeOutFrame(t, <-receiver.outbound); frame.UplinkLoss10 != -1 {
		t.Fatalf("unmeasured loss relayed as %+v, want -1", frame)
	}
	h.relaySourceQuality("p0", start.Add(10*time.Second))
	if got := len(receiver.outbound); got != 0 {
		t.Fatalf("an unmeasured sender was re-sent %d times, want 0", got)
	}
}

// The keepalive keeps only SFU-measured values fresh. A sender whose SFU
// measurements are all unmeasured (-1) but whose own report says loss 80 gets
// that report relayed once; it is not re-sent on the keepalive, so the browser
// ages the stale self-report out as before.
func TestSourceQualityKeepaliveDoesNotResendStaleSelfReport(t *testing.T) {
	t.Parallel()
	measure := [4]int{-1, -1, -1, -1}
	h, sender, receiver := newKeepaliveHub(t, &measure)
	h.mu.Lock()
	h.refreshSourceQualityFn = func() {} // no refresh timer: the test drives the clock
	h.mu.Unlock()
	start := time.Now()

	h.noteSourceQuality(sender, 80, -1, -1, start)
	if got := len(receiver.outbound); got != 1 {
		t.Fatalf("self-report: receiver got %d frames, want 1", got)
	}
	if frame := decodeOutFrame(t, <-receiver.outbound); frame.UplinkLoss10 != 80 {
		t.Fatalf("self-report relayed as %+v, want loss 80", frame)
	}
	for _, elapsed := range []time.Duration{sourceQualityKeepaliveInterval, 2 * sourceQualityKeepaliveInterval, 10 * time.Second} {
		h.relaySourceQuality("p0", start.Add(elapsed))
		if got := len(receiver.outbound); got != 0 {
			t.Fatalf("stale self-report re-sent at +%s: receiver got %d frames, want 0", elapsed, got)
		}
	}
}

// In a mixed case the SFU measures audio loss but not video loss, so the video
// loss is the sender's own report. The keepalive re-sends the measured audio
// while the report is fresh, which keeps the self-reported video loss fresh in
// the browser too. Once the sender stops reporting, that self-report must age
// out, so the keepalive stops re-sending it.
func TestSourceQualityKeepaliveMixedCaseAgesOutStaleSelfReport(t *testing.T) {
	t.Parallel()
	measure := [4]int{0, -1, -1, -1} // audio loss measured; video loss and jitter are not
	h, sender, receiver := newKeepaliveHub(t, &measure)
	h.mu.Lock()
	h.refreshSourceQualityFn = func() {} // no refresh timer: the test drives the clock
	h.mu.Unlock()
	start := time.Now()

	h.noteSourceQuality(sender, 80, -1, -1, start)
	if got := len(receiver.outbound); got != 1 {
		t.Fatalf("self-report: receiver got %d frames, want 1", got)
	}
	<-receiver.outbound

	// The report is fresh at +2 s, so the steady measured uplink is re-sent.
	h.relaySourceQuality("p0", start.Add(sourceQualityKeepaliveInterval))
	if got := len(receiver.outbound); got != 1 {
		t.Fatalf("mixed case with a fresh report at +2 s: receiver got %d frames, want 1", got)
	}
	if frame := decodeOutFrame(t, <-receiver.outbound); frame.UplinkLoss10 != 80 || frame.AudioLoss10 != 0 {
		t.Fatalf("keepalive frame = %+v, want audio loss 0 and the self-reported loss 80", frame)
	}

	// The sender has stopped reporting: the report is stale at +6 s and +10 s.
	for _, elapsed := range []time.Duration{6 * time.Second, 10 * time.Second} {
		h.relaySourceQuality("p0", start.Add(elapsed))
		if got := len(receiver.outbound); got != 0 {
			t.Fatalf("stale self-report re-sent at +%s: receiver got %d frames, want 0", elapsed, got)
		}
	}
}

// The same mixed case with the sender still reporting about once a second keeps
// its self-reported value fresh, so the keepalive keeps re-sending it every
// sourceQualityKeepaliveInterval.
func TestSourceQualityKeepaliveMixedCaseKeepsFreshSelfReport(t *testing.T) {
	t.Parallel()
	measure := [4]int{0, -1, -1, -1}
	h, sender, receiver := newKeepaliveHub(t, &measure)
	h.mu.Lock()
	h.refreshSourceQualityFn = func() {} // no refresh timer: the test drives the clock
	h.mu.Unlock()
	start := time.Now()

	h.noteSourceQuality(sender, 80, -1, -1, start)
	for len(receiver.outbound) > 0 {
		<-receiver.outbound
	}
	for sec := 1; sec <= 10; sec++ {
		h.noteSourceQuality(sender, 80, -1, -1, start.Add(time.Duration(sec)*time.Second))
		want := 0
		if sec%2 == 0 {
			want = 1
		}
		if got := len(receiver.outbound); got != want {
			t.Fatalf("report at +%ds: receiver got %d frames, want %d", sec, got, want)
		}
		for len(receiver.outbound) > 0 {
			<-receiver.outbound
		}
	}
}

func (p *testParticipant) sourceQualityFor(participantID string) []Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	var found []Message
	for _, msg := range p.events {
		if msg.Type == TypeSourceQuality && msg.ParticipantID == participantID {
			found = append(found, msg)
		}
	}
	return found
}

// A participant's reported uplink reaches the rest of the room as
// source_quality, so receivers can tell a sender's bad uplink from their own
// bad downlink (B1); a worsening is relayed at once, an easing after the
// minimum interval, a change below the step never, and a joiner is told the
// current value.
func TestHubRelaysReportedUplinkQuality(t *testing.T) {
	t.Parallel()
	_, socketURL := newFourSeatHub(t, 5*time.Second)
	sender := joinTestParticipant(t, socketURL, "Avery", "")
	receiver := joinTestParticipant(t, socketURL, "Blake", "")
	waitForRoster(t, []*testParticipant{sender, receiver})

	report := func(loss10, jitterMs int) {
		t.Helper()
		if err := sender.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: sender.id,
			RTTMs: 40, PacketLoss10: 0, JitterMs: 3, VideoKbps: 300, AudioKbps: 30,
			UplinkLoss10: loss10, UplinkJitterMs: jitterMs}); err != nil {
			t.Fatalf("send network state: %v", err)
		}
	}

	report(120, 30)
	waitWithin(t, 3*time.Second, "the receiver is told the sender's uplink", func() bool {
		return len(receiver.sourceQualityFor(sender.id)) == 1
	})
	if got := receiver.sourceQualityFor(sender.id)[0]; got.UplinkLoss10 != 120 || got.UplinkJitterMs != 30 {
		t.Fatalf("relayed uplink = loss10 %d jitter %d, want 120 and 30", got.UplinkLoss10, got.UplinkJitterMs)
	}

	// A change below the step is never relayed.
	report(125, 32)
	time.Sleep(300 * time.Millisecond)
	if got := len(receiver.sourceQualityFor(sender.id)); got != 1 {
		t.Fatalf("receiver got %d source_quality messages, want 1 (no relay for a change below the step)", got)
	}

	// A worsening is relayed at once, even inside the minimum interval: until
	// it arrives the receiver charges it to its own link.
	worseningStarted := time.Now() // no later than the hub's send of the worsening
	report(300, 30)
	waitWithin(t, 500*time.Millisecond, "a worsening is relayed at once", func() bool {
		messages := receiver.sourceQualityFor(sender.id)
		return len(messages) == 2 && messages[1].UplinkLoss10 == 300
	})
	if got := len(sender.sourceQualityFor(sender.id)); got != 0 {
		t.Fatalf("the sender was told its own uplink %d times", got)
	}

	// An easing inside the interval waits, then the hub's own refresh relays
	// it without another report. The hub cannot relay it before the interval
	// has run from its send of the worsening, which is no earlier than
	// worseningStarted; so while we are still inside that window the easing
	// must not be out yet. A CI stall past the window skips the check.
	report(100, 30)
	time.Sleep(sourceQualityMinInterval / 4)
	if time.Since(worseningStarted) < sourceQualityMinInterval {
		if got := len(receiver.sourceQualityFor(sender.id)); got != 2 {
			t.Fatalf("receiver got %d source_quality messages, want 2 (an easing waits for the interval)", got)
		}
	} else {
		t.Logf("a stall outran the minimum interval; the easing-waits check was skipped")
	}
	waitWithin(t, 3*time.Second, "the easing is relayed after the interval", func() bool {
		messages := receiver.sourceQualityFor(sender.id)
		return len(messages) == 3 && messages[2].UplinkLoss10 == 100
	})

	// A participant joining later learns the current value in its replay.
	joiner := joinTestParticipant(t, socketURL, "Casey", "")
	waitWithin(t, 3*time.Second, "the joiner is told the sender's uplink", func() bool {
		messages := joiner.sourceQualityFor(sender.id)
		return len(messages) == 1 && messages[0].UplinkLoss10 == 100
	})

	// Out-of-range reports are rejected by validation.
	invalid := Message{Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: sender.id, UplinkLoss10: 1001}
	if err := invalid.Validate(); err == nil {
		t.Fatal("an uplink loss above 100 % passed validation")
	}
}

// A sender that pauses its camera on a bad uplink has no camera jitter to
// report (-1), but its microphone still crosses the same queue. The audio
// uplink jitter is relayed on its own, so a receiver can discount the
// sender's audio stream instead of charging that queueing to its own link
// (the B1 leftover: a fast participant stuck below the top level).
func TestHubRelaysAudioUplinkJitter(t *testing.T) {
	t.Parallel()
	_, socketURL := newFourSeatHub(t, 5*time.Second)
	sender := joinTestParticipant(t, socketURL, "Avery", "")
	receiver := joinTestParticipant(t, socketURL, "Blake", "")
	waitForRoster(t, []*testParticipant{sender, receiver})

	report := func(cameraJitterMs, audioJitterMs int) {
		t.Helper()
		if err := sender.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: sender.id,
			RTTMs: 40, PacketLoss10: 0, JitterMs: 3, VideoKbps: 0, AudioKbps: 30,
			UplinkLoss10: -1, UplinkJitterMs: cameraJitterMs, AudioUplinkJitterMs: audioJitterMs}); err != nil {
			t.Fatalf("send network state: %v", err)
		}
	}

	report(-1, 40)
	waitWithin(t, 3*time.Second, "the receiver is told the sender's audio uplink jitter", func() bool {
		return len(receiver.sourceQualityFor(sender.id)) == 1
	})
	if got := receiver.sourceQualityFor(sender.id)[0]; got.UplinkJitterMs != -1 || got.AudioUplinkJitterMs != 40 {
		t.Fatalf("relayed jitter = camera %d audio %d, want -1 and 40", got.UplinkJitterMs, got.AudioUplinkJitterMs)
	}

	// A change in the audio jitter alone is worth relaying once the minimum
	// interval has passed; one below the step is not.
	time.Sleep(sourceQualityMinInterval)
	report(-1, 45)
	time.Sleep(300 * time.Millisecond)
	if got := len(receiver.sourceQualityFor(sender.id)); got != 1 {
		t.Fatalf("receiver got %d source_quality messages, want 1 (an audio jitter change below the step)", got)
	}
	report(-1, 12)
	waitWithin(t, 3*time.Second, "an audio jitter change is relayed", func() bool {
		messages := receiver.sourceQualityFor(sender.id)
		return len(messages) == 2 && messages[1].AudioUplinkJitterMs == 12
	})

	// A joiner learns the audio jitter in its replay.
	joiner := joinTestParticipant(t, socketURL, "Casey", "")
	waitWithin(t, 3*time.Second, "the joiner is told the sender's audio uplink jitter", func() bool {
		messages := joiner.sourceQualityFor(sender.id)
		return len(messages) == 1 && messages[0].AudioUplinkJitterMs == 12
	})

	for _, value := range []int{-2, 120001} {
		invalid := Message{Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: sender.id, AudioUplinkJitterMs: value}
		if err := invalid.Validate(); err == nil {
			t.Fatalf("an audio uplink jitter of %d passed validation", value)
		}
	}
}

// The SFU's own measurement of a sender's loss and jitter reaches the room
// on the hub's clock, not only when that sender's next report arrives: the
// report came about once a second and the relay waited for it, so a sender's
// new loss reached receivers a second or two after their own samples showed
// it, long enough for a participant on a fast link to step down on it.
func TestHubPushesForwardMeasurementWithoutSenderReport(t *testing.T) {
	t.Parallel()
	var measured struct {
		sync.Mutex
		audioLoss10, videoLoss10, audioJitterMs, videoJitterMs int
	}
	set := func(audioLoss10, videoLoss10, audioJitterMs, videoJitterMs int) {
		measured.Lock()
		measured.audioLoss10, measured.videoLoss10 = audioLoss10, videoLoss10
		measured.audioJitterMs, measured.videoJitterMs = audioJitterMs, videoJitterMs
		measured.Unlock()
	}
	set(0, 0, 2, 2)
	hub, socketURL := newFourSeatHub(t, 5*time.Second, func(h *Hub) {
		h.forwardQualityForTest = func(string) (int, int, int, int) {
			measured.Lock()
			defer measured.Unlock()
			return measured.audioLoss10, measured.videoLoss10, measured.audioJitterMs, measured.videoJitterMs
		}
	})
	sender := joinTestParticipant(t, socketURL, "Avery", "")
	receiver := joinTestParticipant(t, socketURL, "Blake", "")
	waitForRoster(t, []*testParticipant{sender, receiver})

	// One report creates the sender's state; the measurement, not the
	// report, is what is relayed.
	if err := sender.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: sender.id,
		RTTMs: 40, VideoKbps: 300, AudioKbps: 30, UplinkLoss10: 0, UplinkJitterMs: 0, AudioUplinkJitterMs: 0}); err != nil {
		t.Fatalf("send network state: %v", err)
	}
	waitWithin(t, 3*time.Second, "the first measurement is relayed", func() bool {
		return len(receiver.sourceQualityFor(sender.id)) == 1
	})

	// The SFU measures the sender's uplink getting worse; no further report
	// arrives. The hub relays it within a refresh or two.
	worseningStarted := time.Now() // no later than the hub's send of the worsening
	set(150, 300, 45, 60)
	waitWithin(t, 4*sourceQualityRefreshInterval, "a worse measurement is pushed without a report", func() bool {
		messages := receiver.sourceQualityFor(sender.id)
		if len(messages) != 2 {
			return false
		}
		got := messages[1]
		return got.UplinkLoss10 == 300 && got.AudioLoss10 == 150 && got.UplinkJitterMs == 60 && got.AudioUplinkJitterMs == 45
	})

	// An easing waits for the minimum interval, then is pushed too. The hub
	// cannot push it before the interval has run from its send of the
	// worsening (no earlier than worseningStarted), so the early check only
	// applies while we are still inside that window; a CI stall past it skips it.
	set(0, 0, 3, 3)
	time.Sleep(sourceQualityMinInterval / 4)
	if time.Since(worseningStarted) < sourceQualityMinInterval {
		if got := len(receiver.sourceQualityFor(sender.id)); got != 2 {
			t.Fatalf("receiver got %d source_quality messages, want 2 (an easing waits for the interval)", got)
		}
	} else {
		t.Logf("a stall outran the minimum interval; the easing-waits check was skipped")
	}
	waitWithin(t, sourceQualityMinInterval+4*sourceQualityRefreshInterval, "the easing is pushed after the interval", func() bool {
		messages := receiver.sourceQualityFor(sender.id)
		return len(messages) == 3 && messages[2].UplinkLoss10 == 0 && messages[2].AudioUplinkJitterMs == 3
	})

	// A closed hub stops refreshing.
	hub.Close()
	set(500, 500, 90, 90)
	time.Sleep(4 * sourceQualityRefreshInterval)
	if got := len(receiver.sourceQualityFor(sender.id)); got != 3 {
		t.Fatalf("a closed hub relayed again: %d source_quality messages, want 3", got)
	}
}

// A change measured while a sender is in its reconnect grace window cannot
// reach the room (its connection is gone), and must not be recorded as sent:
// the refresher used to mark it sent without broadcasting it, so after the
// resume the room kept the stale value until the next real change.
func TestHubRelaysChangeMeasuredDuringReconnectAfterResume(t *testing.T) {
	t.Parallel()
	var measured struct {
		sync.Mutex
		videoLoss10 int
	}
	set := func(videoLoss10 int) {
		measured.Lock()
		measured.videoLoss10 = videoLoss10
		measured.Unlock()
	}
	set(0)
	_, socketURL := newFourSeatHub(t, 5*time.Second, func(h *Hub) {
		h.forwardQualityForTest = func(string) (int, int, int, int) {
			measured.Lock()
			defer measured.Unlock()
			return 0, measured.videoLoss10, 2, 2
		}
	})
	sender := joinTestParticipant(t, socketURL, "Avery", "")
	receiver := joinTestParticipant(t, socketURL, "Blake", "")
	waitForRoster(t, []*testParticipant{sender, receiver})
	report := func(p *testParticipant) {
		t.Helper()
		if err := p.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: p.id,
			RTTMs: 40, VideoKbps: 300, AudioKbps: 30, UplinkLoss10: 0, UplinkJitterMs: 0, AudioUplinkJitterMs: 0}); err != nil {
			t.Fatalf("send network state: %v", err)
		}
	}
	report(sender)
	waitWithin(t, 3*time.Second, "the first value is relayed", func() bool {
		return len(receiver.sourceQualityFor(sender.id)) == 1
	})

	// The sender drops; while it is in its grace window the SFU's measurement
	// of its uplink gets worse. Nothing can be relayed for it now.
	senderID, token := sender.id, sender.token
	sender.reset()
	time.Sleep(300 * time.Millisecond)
	set(400)
	time.Sleep(4 * sourceQualityRefreshInterval)
	if got := len(receiver.sourceQualityFor(senderID)); got != 1 {
		t.Fatalf("receiver got %d source_quality messages while the sender was gone, want 1", got)
	}

	// The sender resumes and reports; the room must now hear the worse value.
	back := joinTestParticipant(t, socketURL, "Avery", token)
	if back.id != senderID {
		t.Fatalf("resume changed the participant id from %s to %s", senderID, back.id)
	}
	report(back)
	waitWithin(t, 3*time.Second, "the change measured during the grace window is relayed after the resume", func() bool {
		messages := receiver.sourceQualityFor(senderID)
		return len(messages) >= 2 && messages[len(messages)-1].UplinkLoss10 == 400
	})
}

// newSocketBackedClient is a room member on a real WebSocket connection whose
// peer never reads. Its outbound queue is one frame long and already full, so
// the next frame queued for it closes the connection, as a stalled receiver's
// would. (A zero websocket.Conn cannot be closed, so the overflow path needs a
// real socket.)
func newSocketBackedClient(t *testing.T, participantID string) *client {
	t.Helper()
	serverConns := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConns <- conn
	}))
	t.Cleanup(server.Close)
	peer, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial stalled receiver: %v", err)
	}
	t.Cleanup(func() { peer.Close() })
	c := &client{conn: <-serverConns, outbound: make(chan outFrame, 1), participant: meeting.Participant{ID: participantID}}
	c.outbound <- outFrame{raw: []byte("{}")}
	return c
}

// decodeOutFrame returns the message a queued frame carries: the struct of a
// frame queued by message, or the decoded bytes of a pre-encoded one.
func decodeOutFrame(t *testing.T, frame outFrame) Message {
	t.Helper()
	if frame.msg != nil {
		return *frame.msg
	}
	var msg Message
	if err := json.Unmarshal(frame.raw, &msg); err != nil {
		t.Fatalf("queued frame %q: %v", frame.raw, err)
	}
	return msg
}

// drainQueuedMessages returns every message queued for c so far, decoding the
// pre-encoded downlink frames.
func drainQueuedMessages(t *testing.T, c *client) []Message {
	t.Helper()
	var out []Message
	for {
		select {
		case frame := <-c.outbound:
			out = append(out, decodeOutFrame(t, frame))
		default:
			return out
		}
	}
}

// One stalled receiver in the room, whose queue is full, does not hold back a
// refresh tick: the healthy receivers get this tick's source_quality for the
// sender and their own downlink_quality at once, within one refresh interval.
func TestRefreshTickRelaysReachHealthyReceiversBehindStalledOne(t *testing.T) {
	t.Parallel()
	measure := [4]int{0, 80, 2, 2} // audio loss, video loss, audio jitter, video jitter
	h, _, healthy := newKeepaliveHub(t, &measure)
	h.downlinkQualityForTest = func(string) (int, int, int) { return 30, 20, 0 }
	h.refreshSourceQualityFn = func() {} // no refresh timer: the test drives the tick
	stalled := newSocketBackedClient(t, "p2")
	h.mu.Lock()
	h.roomMembers[stalled] = struct{}{}
	h.mu.Unlock()

	start := time.Now()
	h.refreshSourceQuality()
	if elapsed := time.Since(start); elapsed > sourceQualityRefreshInterval {
		t.Fatalf("refresh tick took %s with a stalled receiver, want within one refresh interval (%s)", elapsed, sourceQualityRefreshInterval)
	}

	var sourceQuality, downlink []Message
	for _, msg := range drainQueuedMessages(t, healthy) {
		switch msg.Type {
		case TypeSourceQuality:
			sourceQuality = append(sourceQuality, msg)
		case TypeDownlinkQuality:
			downlink = append(downlink, msg)
		}
	}
	if len(sourceQuality) != 1 || sourceQuality[0].ParticipantID != "p0" || sourceQuality[0].UplinkLoss10 != 80 {
		t.Fatalf("healthy receiver source_quality = %+v, want one for p0 with loss 80", sourceQuality)
	}
	if len(downlink) != 1 || downlink[0].ParticipantID != "p1" || downlink[0].PacketLoss10 != 30 {
		t.Fatalf("healthy receiver downlink_quality = %+v, want one for p1 with loss 30", downlink)
	}
}

// A resumed participant's uplink changes reach the room on the next refresh,
// without waiting for the resumed client to send a network_state. Admission
// rebinds the participant's source-quality state to the new connection; the
// binding used to stay on the old, no longer admitted, connection, and every
// change was withheld until the resumed client reported.
func TestHubRelaysSourceQualityAfterResumeWithoutNetworkState(t *testing.T) {
	t.Parallel()
	var measured struct {
		sync.Mutex
		videoLoss10 int
	}
	set := func(videoLoss10 int) {
		measured.Lock()
		measured.videoLoss10 = videoLoss10
		measured.Unlock()
	}
	_, socketURL := newFourSeatHub(t, 5*time.Second, func(h *Hub) {
		h.forwardQualityForTest = func(string) (int, int, int, int) {
			measured.Lock()
			defer measured.Unlock()
			return 0, measured.videoLoss10, 2, 2
		}
	})
	sender := joinTestParticipant(t, socketURL, "Avery", "")
	receiver := joinTestParticipant(t, socketURL, "Blake", "")
	waitForRoster(t, []*testParticipant{sender, receiver})
	if err := sender.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeNetworkState, ParticipantID: sender.id,
		RTTMs: 40, VideoKbps: 300, AudioKbps: 30}); err != nil {
		t.Fatalf("send network state: %v", err)
	}
	waitWithin(t, 3*time.Second, "the first value is relayed", func() bool {
		return len(receiver.sourceQualityFor(sender.id)) == 1
	})

	senderID, token := sender.id, sender.token
	sender.reset()
	back := joinTestParticipant(t, socketURL, "Avery", token)
	if back.id != senderID {
		t.Fatalf("resume changed the participant id from %s to %s", senderID, back.id)
	}

	// The resumed client sends nothing; the SFU's own measurement worsens.
	set(400)
	waitWithin(t, 3*time.Second, "the resumed participant's worse uplink is relayed without a network_state", func() bool {
		messages := receiver.sourceQualityFor(senderID)
		return len(messages) >= 2 && messages[len(messages)-1].UplinkLoss10 == 400
	})
}
