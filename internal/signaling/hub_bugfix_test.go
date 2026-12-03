package signaling

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
)

// newDeferTestHub is a hub with no sockets, for tests that drive the
// rate-limited handlers directly and read what they enqueue.
func newDeferTestHub(t *testing.T) *Hub {
	t.Helper()
	cfg := config.Config{
		HTTPAddr:            ":8080",
		MaxParticipants:     2,
		DefaultVideoQuality: "low",
		DefaultVideoFPS:     15,
		MaxVideoFPS:         30,
		DefaultAudioBitrate: 32000,
		MaxVideoBitrate:     500000,
		MaxAudioBitrate:     64000,
	}
	h := NewHub(meeting.New(2), config.NewStore(cfg), slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(h.Close)
	return h
}

// newDeferTestClient is a joined-looking client whose outbound queue the test
// reads. The conn is a zero value: enqueue only checks it is non-nil.
func newDeferTestClient(id string) *client {
	return &client{
		conn:        &websocket.Conn{},
		outbound:    make(chan outFrame, 256),
		participant: meeting.Participant{ID: id, Name: id},
	}
}

// expireDeferredWindow moves the client's window back so its next allow
// succeeds, then fires the pending retry now instead of after the full window.
func expireDeferredWindow(c *client, slot **deferredUpdate, windowStart *time.Time, window time.Duration) {
	c.deferMu.Lock()
	defer c.deferMu.Unlock()
	*windowStart = time.Now().Add(-window)
	(*slot).timer.Reset(0)
}

// pendingUpdate reports whether a deferred update is held in slot.
func pendingUpdate(c *client, slot **deferredUpdate) bool {
	c.deferMu.Lock()
	defer c.deferMu.Unlock()
	return *slot != nil
}

// awaitMediaState reads outbound frames until a media_state with the wanted
// audio flag arrives, and fails if none arrives in time.
func awaitMediaState(t *testing.T, c *client, audioEnabled bool) Message {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case frame := <-c.outbound:
			msg := frame.msg
			if frame.raw != nil {
				var decoded Message
				if err := json.Unmarshal(frame.raw, &decoded); err != nil {
					t.Fatalf("decode queued frame: %v", err)
				}
				msg = &decoded
			}
			if msg == nil || msg.Type != TypeMediaState || msg.AudioEnabled == nil {
				continue
			}
			if *msg.AudioEnabled == audioEnabled {
				return *msg
			}
		case <-deadline:
			t.Fatalf("no media_state with audio_enabled=%t was broadcast", audioEnabled)
		}
	}
}

// Network state has its own budget: a client whose room-state budget is spent
// (media, hand and screen-share share it) can still send its periodic report.
func TestNetworkStateHasOwnRateBudget(t *testing.T) {
	t.Parallel()
	client := &client{}
	for range roomStateBurstLimit {
		if !client.allowRoomState() {
			t.Fatal("room state within burst limit was rejected")
		}
	}
	if client.allowRoomState() {
		t.Fatal("room state beyond burst limit was accepted")
	}
	for range networkStateBurstLimit {
		if !client.allowNetworkState() {
			t.Fatal("network state within its own burst limit was rejected")
		}
	}
	if client.allowNetworkState() {
		t.Fatal("network state beyond its own burst limit was accepted")
	}
}

// A media_state past the room-state budget is not dropped: the latest one is
// kept and broadcast once the window reopens, so viewers do not stay on a
// stale "paused" for a camera that resumed.
func TestMediaStateRateLimitAppliesLatestDeferredState(t *testing.T) {
	t.Parallel()
	h := newDeferTestHub(t)
	sender := newDeferTestClient("sender")
	observer := newDeferTestClient("observer")
	h.mu.Lock()
	h.roomMembers[sender] = struct{}{}
	h.roomMembers[observer] = struct{}{}
	h.mu.Unlock()

	send := func(audioEnabled bool) {
		audio, video := audioEnabled, true
		h.handleMediaState(sender, Message{Version: ProtocolVersion, Type: TypeMediaState,
			AudioEnabled: &audio, VideoEnabled: &video})
	}
	for range roomStateBurstLimit {
		send(true)
	}
	// Both of these are over budget. The second replaces the first.
	send(false)
	send(true)
	send(false)
	if len(observer.outbound) != roomStateBurstLimit {
		t.Fatalf("observer got %d frames before the window reopened, want %d", len(observer.outbound), roomStateBurstLimit)
	}

	expireDeferredWindow(sender, &sender.mediaStateDeferred, &sender.roomStateWindowStart, roomStateBurstWindow)
	awaitMediaState(t, observer, false)
	if pendingUpdate(sender, &sender.mediaStateDeferred) {
		t.Fatal("applied deferred media_state was not cleared")
	}
}

// A newer accepted media_state supersedes a deferred one, so an older deferred
// state is never applied after it.
func TestAcceptedMediaStateSupersedesDeferredState(t *testing.T) {
	t.Parallel()
	h := newDeferTestHub(t)
	sender := newDeferTestClient("sender")
	observer := newDeferTestClient("observer")
	h.mu.Lock()
	h.roomMembers[sender] = struct{}{}
	h.roomMembers[observer] = struct{}{}
	h.mu.Unlock()

	audio := false
	video := true
	for range roomStateBurstLimit {
		h.handleMediaState(sender, Message{Version: ProtocolVersion, Type: TypeMediaState, AudioEnabled: &audio, VideoEnabled: &video})
	}
	h.handleMediaState(sender, Message{Version: ProtocolVersion, Type: TypeMediaState, AudioEnabled: &audio, VideoEnabled: &video})
	if !pendingUpdate(sender, &sender.mediaStateDeferred) {
		t.Fatal("over-budget media_state was not deferred")
	}
	// The window reopens and a fresh update is accepted before the retry runs.
	sender.deferMu.Lock()
	sender.roomStateWindowStart = time.Now().Add(-roomStateBurstWindow)
	sender.deferMu.Unlock()
	newer := true
	h.handleMediaState(sender, Message{Version: ProtocolVersion, Type: TypeMediaState, AudioEnabled: &newer, VideoEnabled: &video})
	if pendingUpdate(sender, &sender.mediaStateDeferred) {
		t.Fatal("accepted media_state left a deferred update pending")
	}
	awaitMediaState(t, observer, true)
	before := len(observer.outbound)
	h.flushMediaState(sender)
	if got := len(observer.outbound); got != before {
		t.Fatalf("retry after the newer state broadcast %d stale frame(s)", got-before)
	}
}

// A subscription update past the burst limit is kept, and the latest one is
// applied by its timer after the window reopens, with no further message. The
// client that finished its burst would otherwise keep stale subscriptions and
// simulcast layer for good.
func TestVideoSubscriptionsRateLimitAppliesLatestDeferredUpdate(t *testing.T) {
	t.Parallel()
	h := newDeferTestHub(t)
	type applied struct {
		receiver  string
		ids       []string
		layer     string
		overrides map[string]string
	}
	appliedCh := make(chan applied, 64)
	h.setVideoSubscriptionsForTest = func(receiver string, ids []string, layer string, overrides map[string]string) {
		appliedCh <- applied{receiver, ids, layer, overrides}
	}
	viewer := newDeferTestClient("viewer")
	for range videoSubscriptionsBurstLimit {
		h.handleVideoSubscriptions(viewer, Message{Version: ProtocolVersion, Type: TypeVideoSubscriptions,
			CameraParticipantIDs: []string{"camera-a"}, CameraLayer: "medium"})
	}
	// Over budget, twice: the second replaces the first.
	h.handleVideoSubscriptions(viewer, Message{Version: ProtocolVersion, Type: TypeVideoSubscriptions,
		CameraParticipantIDs: []string{"camera-b"}, CameraLayer: "low"})
	// The latest update carries per-camera overrides, which must survive the
	// deferral with the rest of the message.
	h.handleVideoSubscriptions(viewer, Message{Version: ProtocolVersion, Type: TypeVideoSubscriptions,
		CameraParticipantIDs: []string{"camera-c", "camera-d"}, CameraLayer: "high",
		CameraLayers: map[string]string{"camera-c": "low"}})
	if got := len(appliedCh); got != videoSubscriptionsBurstLimit {
		t.Fatalf("applied %d updates before the window reopened, want %d", got, videoSubscriptionsBurstLimit)
	}

	expireDeferredWindow(viewer, &viewer.videoSubsDeferred, &viewer.videoSubscriptionsWindowStart, videoSubscriptionsBurstWindow)
	deadline := time.After(2 * time.Second)
	for {
		select {
		case got := <-appliedCh:
			if got.receiver != "viewer" || got.layer != "high" || len(got.ids) != 2 ||
				got.ids[0] != "camera-c" || got.ids[1] != "camera-d" {
				continue // one of the burst's earlier updates
			}
			if got.overrides["camera-c"] != "low" || len(got.overrides) != 1 {
				t.Fatalf("deferred update overrides = %v, want camera-c low", got.overrides)
			}
			if pendingUpdate(viewer, &viewer.videoSubsDeferred) {
				t.Fatal("applied deferred subscription update was not cleared")
			}
			return
		case <-deadline:
			t.Fatal("the latest deferred subscription update was never applied")
		}
	}
}

// Ending the connection drops the pending media_state, so a later retry cannot
// announce a participant the room has already removed.
func TestDeferredMediaStateDroppedWhenConnectionEnds(t *testing.T) {
	t.Parallel()
	h := newDeferTestHub(t)
	sender := newDeferTestClient("sender")
	observer := newDeferTestClient("observer")
	h.mu.Lock()
	h.roomMembers[sender] = struct{}{}
	h.roomMembers[observer] = struct{}{}
	h.mu.Unlock()

	audio := false
	for range roomStateBurstLimit {
		h.handleMediaState(sender, Message{Version: ProtocolVersion, Type: TypeMediaState, AudioEnabled: &audio})
	}
	h.handleMediaState(sender, Message{Version: ProtocolVersion, Type: TypeMediaState, AudioEnabled: &audio})
	sender.cancelDeferred()
	if pendingUpdate(sender, &sender.mediaStateDeferred) {
		t.Fatal("cancelDeferred left a pending media_state")
	}
	before := len(observer.outbound)
	h.flushMediaState(sender)
	if got := len(observer.outbound); got != before {
		t.Fatalf("a retry after the connection ended broadcast %d frame(s)", got-before)
	}
}

func TestRoomStateRateLimit(t *testing.T) {
	t.Parallel()
	client := &client{}
	for range roomStateBurstLimit {
		if !client.allowRoomState() {
			t.Fatal("room state within burst limit was rejected")
		}
	}
	if client.allowRoomState() {
		t.Fatal("room state beyond burst limit was accepted")
	}
	client.roomStateWindowStart = time.Now().Add(-roomStateBurstWindow)
	if !client.allowRoomState() {
		t.Fatal("room state after rate-limit window was rejected")
	}
}

func TestOfferRateLimit(t *testing.T) {
	t.Parallel()
	client := &client{}
	for range offerBurstLimit {
		if !client.allowOffer() {
			t.Fatal("offer within burst limit was rejected")
		}
	}
	if client.allowOffer() {
		t.Fatal("offer beyond burst limit was accepted")
	}
	client.offerWindowStart = time.Now().Add(-offerBurstWindow)
	if !client.allowOffer() {
		t.Fatal("offer after rate-limit window was rejected")
	}
}

func TestRoomStateRateLimitRejectsFloodWithoutBroadcast(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr:            ":8080",
		MaxParticipants:     2,
		DefaultVideoQuality: "low",
		DefaultVideoFPS:     15,
		MaxVideoFPS:         30,
		DefaultAudioBitrate: 32000,
		MaxVideoBitrate:     500000,
		MaxAudioBitrate:     64000,
	}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()
	socketURL := "ws" + server.URL[len("http"):]

	first := dialTestSocket(t, socketURL)
	defer first.Close()
	writeTestMessage(t, first, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var firstJoined Message
	readTestMessage(t, first, &firstJoined)

	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})
	var secondJoined Message
	readTestMessage(t, second, &secondJoined)
	readTestMessage(t, second, &secondJoined) // sees Ashkan's join
	readTestMessage(t, first, &secondJoined)  // sees Ali's join

	for index := range roomStateBurstLimit {
		raised := index%2 == 0
		writeTestMessage(t, first, Message{
			Version: ProtocolVersion, Type: TypeHandState,
			ParticipantID: firstJoined.Participant.ID, HandRaised: &raised,
		})
		// Room-wide state echoes to the sender too; drain both copies.
		var broadcast Message
		readTestMessage(t, second, &broadcast)
		if broadcast.Type != TypeHandState {
			t.Fatalf("accepted state %d = %+v, want hand_state broadcast", index, broadcast)
		}
		readTestMessage(t, first, &broadcast)
	}

	raised := true
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeHandState,
		ParticipantID: firstJoined.Participant.ID, HandRaised: &raised,
	})
	var rejection Message
	readTestMessage(t, first, &rejection)
	if rejection.Type != TypeError || rejection.Error != "room state rate limit exceeded" {
		t.Fatalf("flooded state response = %+v, want rate-limit error", rejection)
	}
	assertNoTestMessage(t, second)
}

func TestDisconnectKeepsReconnectTokenResolvable(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr:         ":8080",
		MaxParticipants:  2,
		ReconnectTimeout: time.Minute,
	}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	defer hub.Close()

	const token = "reconnect-token"
	participant := meeting.Participant{ID: "participant-1", Name: "Ashkan", JoinedAt: time.Now().UTC()}
	old := &client{participant: participant, reconnectToken: token, joined: true}
	hub.mu.Lock()
	hub.activeTokens[token] = old
	hub.mu.Unlock()

	hub.disconnect(old)

	hub.mu.Lock()
	_, active := hub.activeTokens[token]
	pending := hub.pending[token]
	hub.mu.Unlock()
	if active || pending == nil {
		t.Fatalf("after disconnect active=%v pending=%v, want token only in pending", active, pending != nil)
	}

	resumed := &client{}
	got, ok, takeover := hub.reclaim(resumed, token)
	if !ok || takeover || got.ID != participant.ID {
		t.Fatalf("reclaim after disconnect = (%+v, %v, %v), want resumed participant %q", got, ok, takeover, participant.ID)
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if hub.activeTokens[token] != resumed {
		t.Fatalf("token maps to %p, want resumed client %p", hub.activeTokens[token], resumed)
	}
}
