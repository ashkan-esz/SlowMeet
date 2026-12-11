package signaling

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/media"
	"SlowMeet/internal/meeting"
	internalwebrtc "SlowMeet/internal/webrtc"
	"github.com/gorilla/websocket"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	pion "github.com/pion/webrtc/v4"
)

func TestHubJoinLeaveLifecycle(t *testing.T) {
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
	if firstJoined.Type != TypeParticipant || firstJoined.Participant == nil {
		t.Fatalf("first join response = %+v", firstJoined)
	}
	if firstJoined.ReconnectToken == "" {
		t.Fatal("first join response did not include reconnect token")
	}

	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})

	var secondJoined Message
	readTestMessage(t, second, &secondJoined)
	if secondJoined.Type != TypeParticipant {
		t.Fatalf("second join response = %+v", secondJoined)
	}
	var secondSeesFirst Message
	readTestMessage(t, second, &secondSeesFirst)
	if secondSeesFirst.Type != TypeJoined || secondSeesFirst.Participant.Name != "Ashkan" {
		t.Fatalf("existing participant broadcast = %+v", secondSeesFirst)
	}
	if secondSeesFirst.ReconnectToken != "" {
		t.Fatal("reconnect token leaked in participant broadcast")
	}

	var firstSeesSecond Message
	readTestMessage(t, first, &firstSeesSecond)
	if firstSeesSecond.Type != TypeJoined || firstSeesSecond.Participant.Name != "Ali" {
		t.Fatalf("participant broadcast = %+v", firstSeesSecond)
	}
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeChat,
		ParticipantID: firstJoined.Participant.ID, ChatText: "Hello room",
	})
	var secondSeesChat Message
	readTestMessage(t, second, &secondSeesChat)
	if secondSeesChat.Type != TypeChat || secondSeesChat.ParticipantID != firstJoined.Participant.ID ||
		secondSeesChat.Name != "Ashkan" || secondSeesChat.ChatText != "Hello room" {
		t.Fatalf("chat broadcast = %+v", secondSeesChat)
	}

	hub.BroadcastConfig(config.Config{
		MaxVideoBitrate:   250000,
		MaxVideoFPS:       10,
		MaxAudioBitrate:   32000,
		EnableScreenShare: false,

		DefaultVideoFPS: 8, DefaultAudioBitrate: 24000,
		MaxCameraQuality: "720p", DefaultCameraQuality: "240p",
		MaxScreenFPS: 15, MaxScreenBitrate: 1500000, DefaultScreenBitrate: 600000,
	})
	for _, conn := range []*websocket.Conn{first, second} {
		var update Message
		readTestMessage(t, conn, &update)
		if update.Type != TypeConfigUpdate || update.MaxVideoBitrate != 250000 ||
			update.MaxVideoFPS != 10 || update.MaxAudioBitrate != 32000 ||
			update.ScreenShareEnabled == nil || *update.ScreenShareEnabled {
			t.Fatalf("configuration update = %+v", update)
		}
		if update.DefaultVideoFPS != 8 || update.DefaultAudioBitrate != 24000 ||
			update.MaxCameraQuality != "720p" || update.DefaultCameraQuality != "240p" ||
			update.MaxScreenFPS != 15 || update.MaxScreenBitrate != 1500000 ||
			update.DefaultScreenBitrate == nil || *update.DefaultScreenBitrate != 600000 {
			t.Fatalf("camera and screen settings in configuration update = %+v", update)
		}
		// An automatic default is zero, and the update must still carry it.
		if update.DefaultVideoBitrate == nil || *update.DefaultVideoBitrate != 0 ||
			update.DefaultScreenFPS == nil || *update.DefaultScreenFPS != 0 {
			t.Fatalf("automatic defaults missing from configuration update = %+v", update)
		}
	}
	writeTestMessage(t, first, Message{
		Version:       ProtocolVersion,
		Type:          TypeLeave,
		ParticipantID: firstJoined.Participant.ID,
	})
	var left Message
	readTestMessage(t, second, &left)
	if left.Type != TypeLeft || left.Participant.Name != "Ashkan" {
		t.Fatalf("leave broadcast = %+v", left)
	}
}

func TestVideoMediaStateBecameActive(t *testing.T) {
	t.Parallel()
	state := func(enabled bool, paused *bool) Message {
		return Message{VideoEnabled: &enabled, VideoPaused: paused}
	}
	paused := true
	unpaused := false

	tests := []struct {
		name     string
		previous Message
		current  Message
		want     bool
	}{
		{
			name:     "camera resumed after off",
			previous: state(false, nil),
			current:  state(true, nil),
			want:     true,
		},
		{
			name:     "video unpaused while enabled",
			previous: state(true, &paused),
			current:  state(true, &unpaused),
			want:     true,
		},
		{
			name:     "initial enabled state is not a resume",
			previous: Message{},
			current:  state(true, nil),
			want:     false,
		},
		{
			name:     "repeated enabled state is not a resume",
			previous: state(true, nil),
			current:  state(true, nil),
			want:     false,
		},
		{
			name:     "camera disabled",
			previous: state(true, nil),
			current:  state(false, nil),
			want:     false,
		},
		{
			name:     "video remains paused",
			previous: state(true, &paused),
			current:  state(true, &paused),
			want:     false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := videoMediaStateBecameActive(test.previous, test.current); got != test.want {
				t.Fatalf("videoMediaStateBecameActive() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestHubReplaysLatestMediaStateToLateJoiners(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr:            ":8080",
		MaxParticipants:     3,
		DefaultVideoQuality: "low",
		DefaultVideoFPS:     15,
		MaxVideoFPS:         30,
		DefaultAudioBitrate: 32000,
		MaxVideoBitrate:     500000,
		MaxAudioBitrate:     64000,
	}
	hub := NewHub(meeting.New(3), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()
	socketURL := "ws" + server.URL[len("http"):]

	first := dialTestSocket(t, socketURL)
	defer first.Close()
	writeTestMessage(t, first, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var firstJoined Message
	readTestMessage(t, first, &firstJoined)

	initialAudio, initialVideo := true, true
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeMediaState, ParticipantID: firstJoined.Participant.ID,
		AudioEnabled: &initialAudio, VideoEnabled: &initialVideo,
	})
	latestAudio, latestVideo, latestPaused := false, false, true
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeMediaState, ParticipantID: firstJoined.Participant.ID,
		AudioEnabled: &latestAudio, VideoEnabled: &latestVideo, VideoPaused: &latestPaused,
	})
	// The hub handles the first participant's messages on its own read
	// goroutine; join the second only once the latest state is recorded, or
	// the test races the hub instead of checking the replay.
	waitWithin(t, 3*time.Second, "the hub records the first participant's latest media state", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		state, ok := hub.mediaStates[firstJoined.Participant.ID]
		return ok && state.VideoPaused != nil && *state.VideoPaused
	})

	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})
	var secondJoined Message
	readTestMessage(t, second, &secondJoined)
	var secondSeesFirst Message
	readTestMessage(t, second, &secondSeesFirst)
	if secondSeesFirst.Type != TypeJoined || secondSeesFirst.Participant.ID != firstJoined.Participant.ID {
		t.Fatalf("second existing participant = %+v", secondSeesFirst)
	}
	var secondSeesFirstState Message
	readTestMessage(t, second, &secondSeesFirstState)
	if secondSeesFirstState.Type != TypeMediaState || secondSeesFirstState.ParticipantID != firstJoined.Participant.ID ||
		secondSeesFirstState.AudioEnabled == nil || *secondSeesFirstState.AudioEnabled ||
		secondSeesFirstState.VideoEnabled == nil || *secondSeesFirstState.VideoEnabled ||
		secondSeesFirstState.VideoPaused == nil || !*secondSeesFirstState.VideoPaused {
		t.Fatalf("replayed media state = %+v, want latest state from first participant", secondSeesFirstState)
	}

	updatedAudio, updatedVideo := true, false
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeMediaState, ParticipantID: firstJoined.Participant.ID,
		AudioEnabled: &updatedAudio, VideoEnabled: &updatedVideo,
	})
	var secondSeesUpdate Message
	readTestMessage(t, second, &secondSeesUpdate)
	if secondSeesUpdate.Type != TypeMediaState || secondSeesUpdate.ParticipantID != firstJoined.Participant.ID ||
		secondSeesUpdate.AudioEnabled == nil || !*secondSeesUpdate.AudioEnabled ||
		secondSeesUpdate.VideoEnabled == nil || *secondSeesUpdate.VideoEnabled {
		t.Fatalf("broadcast media state = %+v, want updated state from first participant", secondSeesUpdate)
	}

	third := dialTestSocket(t, socketURL)
	defer third.Close()
	writeTestMessage(t, third, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Sara"})
	var thirdJoined Message
	readTestMessage(t, third, &thirdJoined)
	joinedIDs := make(map[string]bool)
	for range 2 {
		var existing Message
		readTestMessage(t, third, &existing)
		if existing.Type != TypeJoined || existing.Participant == nil {
			t.Fatalf("third participant roster message = %+v", existing)
		}
		joinedIDs[existing.Participant.ID] = true
	}
	if !joinedIDs[firstJoined.Participant.ID] || !joinedIDs[secondJoined.Participant.ID] {
		t.Fatalf("third participant roster IDs = %v", joinedIDs)
	}
	var thirdSeesState Message
	readTestMessage(t, third, &thirdSeesState)
	if thirdSeesState.Type != TypeMediaState || thirdSeesState.ParticipantID != firstJoined.Participant.ID ||
		thirdSeesState.AudioEnabled == nil || !*thirdSeesState.AudioEnabled ||
		thirdSeesState.VideoEnabled == nil || *thirdSeesState.VideoEnabled {
		t.Fatalf("third participant state replay = %+v, want only first participant state", thirdSeesState)
	}
}

func TestChatHistoryRetentionIsRoomScopedCappedAndExpiring(t *testing.T) {
	oldExpiry := chatHistoryExpiry
	chatHistoryExpiry = 20 * time.Millisecond
	t.Cleanup(func() { chatHistoryExpiry = oldExpiry })

	cfg := config.Config{RetainChatHistory: true, MaxParticipants: 2}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	t.Cleanup(hub.Close)

	for index := 0; index < 105; index++ {
		hub.recordChatMessage("room-a", ChatHistoryEntry{
			ID: fmt.Sprintf("message-%d", index), Author: "Ashkan", Text: "hello",
			Timestamp: time.Unix(int64(index), 0).UTC(),
		})
	}
	if got := hub.chatHistorySnapshot("room-a"); len(got) != chatHistoryLimit || (len(got) > 0 && got[0].ID != "message-5") {
		first := ""
		if len(got) > 0 {
			first = got[0].ID
		}
		t.Fatalf("room-a history = %d messages starting with %q, want 100 starting with message-5", len(got), first)
	}
	if got := hub.chatHistorySnapshot("room-b"); got != nil {
		t.Fatalf("room-b history = %#v, want nil", got)
	}

	hub.scheduleChatHistoryExpiry("room-a")
	// Poll rather than sleep: the 20 ms expiry timer can fire late under load.
	waitForHubCondition(t, "room-a chat history expires", func() bool {
		return hub.chatHistorySnapshot("room-a") == nil
	})
}

func TestChatHistoryIsReplayedToNewRoomMembers(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr:            ":8080",
		RetainChatHistory:   true,
		MaxParticipants:     3,
		DefaultVideoQuality: "low",
		DefaultVideoFPS:     15,
		MaxVideoFPS:         30,
		DefaultAudioBitrate: 32000,
		MaxVideoBitrate:     500000,
		MaxAudioBitrate:     64000,
	}
	hub := NewHub(meeting.New(3), config.NewStore(cfg), slog.Default())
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
	var secondSeesFirst Message
	readTestMessage(t, second, &secondSeesFirst)
	if secondSeesFirst.Type != TypeJoined || secondSeesFirst.Participant.ID != firstJoined.Participant.ID {
		t.Fatalf("second existing participant = %+v", secondSeesFirst)
	}
	var firstSeesSecond Message
	readTestMessage(t, first, &firstSeesSecond)
	if firstSeesSecond.Type != TypeJoined || firstSeesSecond.Participant.ID != secondJoined.Participant.ID {
		t.Fatalf("first new participant = %+v", firstSeesSecond)
	}
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeChat,
		ParticipantID: firstJoined.Participant.ID, ChatText: "Retained hello",
	})
	var secondSeesChat Message
	readTestMessage(t, second, &secondSeesChat)

	third := dialTestSocket(t, socketURL)
	defer third.Close()
	writeTestMessage(t, third, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Sara"})
	var thirdJoined Message
	readTestMessage(t, third, &thirdJoined)
	if len(thirdJoined.ChatHistory) != 1 || thirdJoined.ChatHistory[0].Text != "Retained hello" ||
		thirdJoined.ChatHistory[0].Author != "Ashkan" {
		t.Fatalf("replayed chat history = %#v", thirdJoined.ChatHistory)
	}
}

func TestDisablingChatHistoryClearsExistingMessages(t *testing.T) {
	t.Parallel()
	retain := true
	store := config.NewStore(config.Config{
		HTTPAddr:            ":8080",
		RetainChatHistory:   true,
		MaxParticipants:     2,
		DefaultVideoQuality: "low",
		DefaultVideoFPS:     15,
		MaxVideoFPS:         30,
		DefaultAudioBitrate: 32000,
		MaxVideoBitrate:     500000,
		MaxAudioBitrate:     64000,
		MaxCameraQuality:    "1080p", DefaultCameraQuality: "360p",
		MaxScreenFPS: 30, MaxScreenBitrate: 3000000,
	})
	hub := NewHub(meeting.New(2), store, slog.Default())
	t.Cleanup(hub.Close)
	hub.recordChatMessage("default", ChatHistoryEntry{ID: "message-1", Author: "Ashkan", Text: "hello"})
	if got := hub.chatHistorySnapshot("default"); len(got) != 1 {
		t.Fatalf("initial history length = %d, want 1", len(got))
	}
	retain = false
	if err := store.Update(config.AdminUpdate{RetainChatHistory: &retain}); err != nil {
		t.Fatalf("disabling retention failed: %v", err)
	}
	hub.clearChatHistory()
	if got := hub.chatHistorySnapshot("default"); got != nil {
		t.Fatalf("cleared history = %#v, want nil", got)
	}
}

func TestSendOfferWaitsForInitialBrowserOffer(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(1), config.NewStore(config.Config{}), slog.Default())
	client := &client{}

	if err := hub.sendOffer(client, false); err != nil {
		t.Fatalf("sendOffer() before negotiation ready returned error: %v", err)
	}
	client.negotiationMu.Lock()
	ready, pending := client.negotiationReady, client.pendingOffer
	client.negotiationMu.Unlock()
	if ready || !pending {
		t.Fatalf("unexpected negotiation state: ready=%t pending=%t", ready, pending)
	}
}

func TestRouterOfferWaitsUntilBrowserAnswerIsWritten(t *testing.T) {
	t.Parallel()
	serverConnections := make(chan *websocket.Conn, 1)
	websocketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnections <- conn
	}))
	defer websocketServer.Close()

	browserConn, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial websocket test peer: %v", err)
	}
	defer browserConn.Close()
	serverConn := <-serverConnections
	defer serverConn.Close()

	serverPeer, err := internalwebrtc.NewPeer(nil)
	if err != nil {
		t.Fatalf("create signaling peer: %v", err)
	}
	defer serverPeer.Close()
	browserPeer, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create browser peer: %v", err)
	}
	defer browserPeer.Close()
	if _, err := browserPeer.AddTransceiverFromKind(
		pion.RTPCodecTypeVideo,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add browser receive transceiver: %v", err)
	}
	offer, err := browserPeer.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create browser offer: %v", err)
	}
	if err := browserPeer.SetLocalDescription(offer); err != nil {
		t.Fatalf("set browser local offer: %v", err)
	}
	<-pion.GatheringCompletePromise(browserPeer)
	offer = *browserPeer.LocalDescription()

	hub := NewHub(meeting.New(1), config.NewStore(config.Config{}), slog.Default())
	c := &client{
		conn:             serverConn,
		finished:         make(chan struct{}),
		outbound:         make(chan outFrame, outboundQueueSize),
		writerDone:       make(chan struct{}),
		peer:             serverPeer,
		negotiationReady: true,
	}
	startTestWriter(t, c)

	handledOffer := make(chan struct{})
	go func() {
		hub.handleWebRTCMessage(c, Message{Version: ProtocolVersion, Type: TypeOffer, SDP: offer.SDP})
		close(handledOffer)
	}()
	waitForLocalAnswer(t, serverPeer.Connection())

	// The router offer is requested while the browser answer is still being
	// handed to the connection. The outbound queue must preserve the answer's
	// head-of-line position so the browser sees the answer before the offer.
	select {
	case <-handledOffer:
	case <-time.After(2 * time.Second):
		t.Fatal("browser offer handling did not finish")
	}
	offerResult := make(chan error, 1)
	go func() { offerResult <- hub.sendOffer(c, false) }()
	select {
	case err := <-offerResult:
		if err != nil {
			t.Fatalf("send deferred router offer: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deferred router offer did not finish")
	}

	_ = browserConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var answer Message
	if err := browserConn.ReadJSON(&answer); err != nil {
		t.Fatalf("read browser answer: %v", err)
	}
	if answer.Type != TypeAnswer {
		t.Fatalf("first signaling message = %q, want answer", answer.Type)
	}
	var routerOffer Message
	if err := browserConn.ReadJSON(&routerOffer); err != nil {
		t.Fatalf("read deferred router offer: %v", err)
	}
	if routerOffer.Type != TypeOffer {
		t.Fatalf("second signaling message = %q, want offer", routerOffer.Type)
	}
}

// The first completed negotiation after a camera sender is created asks its
// publisher for a keyframe, and a later negotiation that adds no sender does
// not.
func TestCompletedNegotiationsRequestCameraKeyFrames(t *testing.T) {
	t.Parallel()
	serverConnections := make(chan *websocket.Conn, 1)
	websocketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnections <- conn
	}))
	defer websocketServer.Close()

	browserConn, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial websocket test peer: %v", err)
	}
	defer browserConn.Close()
	serverConn := <-serverConnections
	defer serverConn.Close()

	publisherBrowser, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create publisher browser peer: %v", err)
	}
	defer publisherBrowser.Close()
	publisherIngress, err := internalwebrtc.NewPeer(nil)
	if err != nil {
		t.Fatalf("create publisher ingress peer: %v", err)
	}
	defer publisherIngress.Close()
	receiverPeer, err := internalwebrtc.NewPeer(nil)
	if err != nil {
		t.Fatalf("create receiver server peer: %v", err)
	}
	defer receiverPeer.Close()
	receiverBrowser, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create receiver browser peer: %v", err)
	}
	defer receiverBrowser.Close()
	if _, err := publisherIngress.Connection().AddTransceiverFromKind(
		pion.RTPCodecTypeVideo,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add publisher ingress transceiver: %v", err)
	}
	if _, err := receiverBrowser.AddTransceiverFromKind(
		pion.RTPCodecTypeVideo,
		pion.RTPTransceiverInit{Direction: pion.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("add receiver browser transceiver: %v", err)
	}

	hub := NewHub(meeting.New(2), config.NewStore(config.Config{}), slog.Default())
	hub.router.Register("receiver", receiverPeer, nil)
	// The router only takes tracks from a participant's registered peer, and
	// the hub registers a peer before negotiating it, as this does.
	hub.router.Register("publisher", publisherIngress, nil)
	t.Cleanup(func() {
		hub.router.Unregister("receiver")
		hub.router.Unregister("publisher")
	})
	publicationReady := make(chan struct{})
	publisherIngress.OnTrack(func(track *pion.TrackRemote, _ *pion.RTPReceiver) {
		hub.router.Publish("publisher", media.SourceRoleCamera, publisherIngress, track)
		close(publicationReady)
	})
	publisherTrack, err := pion.NewTrackLocalStaticRTP(
		pion.RTPCodecCapability{MimeType: pion.MimeTypeVP8, ClockRate: 90_000},
		"publisher-camera", "publisher-stream",
	)
	if err != nil {
		t.Fatalf("create publisher camera track: %v", err)
	}
	publisherSender, err := publisherBrowser.AddTrack(publisherTrack)
	if err != nil {
		t.Fatalf("add publisher camera track: %v", err)
	}
	negotiateHubTestPeers(t, publisherBrowser, publisherIngress.Connection())
	waitForPeerConnected(t, publisherBrowser)
	waitForPeerConnected(t, publisherIngress.Connection())
	if err := publisherTrack.WriteRTP(&rtp.Packet{
		Header:  rtp.Header{Version: 2, Marker: true, PayloadType: 96, SequenceNumber: 1, Timestamp: 9_000},
		Payload: []byte{0x10, 0x00},
	}); err != nil {
		t.Fatalf("write initial camera packet: %v", err)
	}
	select {
	case <-publicationReady:
	case <-time.After(5 * time.Second):
		t.Fatal("camera publication was not created")
	}

	pliReceived := make(chan struct{}, 8)
	go func() {
		for {
			packets, _, readErr := publisherSender.ReadRTCP()
			if readErr != nil {
				return
			}
			for _, packet := range packets {
				if _, ok := packet.(*rtcp.PictureLossIndication); ok {
					select {
					case pliReceived <- struct{}{}:
					default:
					}
				}
			}
		}
	}()
	awaitPLIRequests := func(negotiation string) {
		t.Helper()
		for attempt := range 3 {
			select {
			case <-pliReceived:
			case <-time.After(2 * time.Second):
				t.Fatalf("camera publisher received only %d of 3 keyframe requests after %s", attempt, negotiation)
			}
		}
	}

	offer, err := receiverBrowser.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create receiver browser offer: %v", err)
	}
	if err := receiverBrowser.SetLocalDescription(offer); err != nil {
		t.Fatalf("set receiver browser offer: %v", err)
	}
	<-pion.GatheringCompletePromise(receiverBrowser)
	c := &client{
		conn:             serverConn,
		peer:             receiverPeer,
		participant:      meeting.Participant{ID: "receiver"},
		negotiationReady: true,
	}
	c.outbound = make(chan outFrame, outboundQueueSize)
	c.writerDone = make(chan struct{})
	startTestWriter(t, c)
	hub.handleWebRTCMessage(c, Message{
		Version: ProtocolVersion,
		Type:    TypeOffer,
		SDP:     receiverBrowser.LocalDescription().SDP,
	})
	browserConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var answer Message
	if err := browserConn.ReadJSON(&answer); err != nil {
		t.Fatalf("read receiver answer: %v", err)
	}
	if answer.Type != TypeAnswer {
		t.Fatalf("receiver offer response type = %q, want answer", answer.Type)
	}
	if err := receiverBrowser.SetRemoteDescription(pion.SessionDescription{
		Type: pion.SDPTypeAnswer,
		SDP:  answer.SDP,
	}); err != nil {
		t.Fatalf("set receiver browser remote answer: %v", err)
	}
	awaitPLIRequests("receiver-initiated negotiation")

	if err := hub.sendOffer(c, false); err != nil {
		t.Fatalf("send server offer: %v", err)
	}
	browserConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var serverOffer Message
	if err := browserConn.ReadJSON(&serverOffer); err != nil {
		t.Fatalf("read server offer: %v", err)
	}
	if serverOffer.Type != TypeOffer {
		t.Fatalf("server negotiation message type = %q, want offer", serverOffer.Type)
	}
	if err := receiverBrowser.SetRemoteDescription(pion.SessionDescription{
		Type: pion.SDPTypeOffer,
		SDP:  serverOffer.SDP,
	}); err != nil {
		t.Fatalf("set receiver browser remote offer: %v", err)
	}
	answerToServerOffer, err := receiverBrowser.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("create answer to server offer: %v", err)
	}
	if err := receiverBrowser.SetLocalDescription(answerToServerOffer); err != nil {
		t.Fatalf("set receiver browser local answer: %v", err)
	}
	<-pion.GatheringCompletePromise(receiverBrowser)
	hub.handleWebRTCMessage(c, Message{
		Version: ProtocolVersion,
		Type:    TypeAnswer,
		SDP:     receiverBrowser.LocalDescription().SDP,
	})
	// The server offer adds no sender, so the completed negotiation asks no
	// keyframe: the receiver already has its camera sender's decoder state.
	// Only a sender new to the receiver is asked (the first negotiation above).
	select {
	case <-pliReceived:
		t.Fatal("a negotiation that added no sender asked the camera publisher for a keyframe")
	case <-time.After(500 * time.Millisecond):
	}
}

func TestICERestartBuffersCandidatesUntilAnswer(t *testing.T) {
	t.Parallel()
	serverConnections := make(chan *websocket.Conn, 1)
	websocketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnections <- conn
	}))
	defer websocketServer.Close()

	browserConn, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial websocket test peer: %v", err)
	}
	defer browserConn.Close()
	serverConn := <-serverConnections
	defer serverConn.Close()

	c := &client{
		conn:              serverConn,
		negotiationReady:  true,
		remoteDescription: true,
	}
	c.outbound = make(chan outFrame, outboundQueueSize)
	c.writerDone = make(chan struct{})
	startTestWriter(t, c)
	peer := &restartSignalingPeer{}

	if err := sendOfferWithPeer(c, peer, true); err != nil {
		t.Fatalf("send ICE restart offer: %v", err)
	}
	var offer Message
	readTestMessage(t, browserConn, &offer)
	if offer.Type != TypeOffer || offer.SDP != "restart offer" {
		t.Fatalf("ICE restart offer = %+v", offer)
	}
	if c.remoteDescription {
		t.Fatal("remote description remained active while the restart offer was in flight")
	}

	candidate := Message{
		Version:       ProtocolVersion,
		Type:          TypeCandidate,
		Candidate:     "candidate:restart-generation",
		SDPMid:        stringPointer("0"),
		SDPMLineIndex: uint16Pointer(0),
	}
	c.negotiationMu.Lock()
	if err := addOrQueueCandidate(c, peer, candidate); err != nil {
		c.negotiationMu.Unlock()
		t.Fatalf("queue restart candidate: %v", err)
	}
	queued := len(c.pendingCandidates)
	c.negotiationMu.Unlock()
	if queued != 1 {
		t.Fatalf("pending candidates = %d, want 1 before restart answer", queued)
	}
	if len(peer.candidates) != 0 {
		t.Fatal("restart candidate was applied before its answer installed the matching remote description")
	}

	c.negotiationMu.Lock()
	err = applyRemoteAnswer(c, peer, "restart answer")
	c.negotiationMu.Unlock()
	if err != nil {
		t.Fatalf("apply restart answer and buffered candidate: %v", err)
	}
	if !c.remoteDescription {
		t.Fatal("remote description was not marked active after applying the restart answer")
	}
	if got := len(c.pendingCandidates); got != 0 {
		t.Fatalf("pending candidates after answer = %d, want 0", got)
	}
	if len(peer.candidates) != 1 || peer.candidates[0] != candidate.Candidate {
		t.Fatalf("applied candidates = %v, want [%q]", peer.candidates, candidate.Candidate)
	}
}

func TestServerOfferIsWrittenBeforeGatheredCandidates(t *testing.T) {
	t.Parallel()
	serverConnections := make(chan *websocket.Conn, 1)
	websocketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnections <- conn
	}))
	defer websocketServer.Close()

	browserConn, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial websocket test peer: %v", err)
	}
	defer browserConn.Close()
	serverConn := <-serverConnections
	defer serverConn.Close()

	c := &client{conn: serverConn, negotiationReady: true, remoteDescription: true}
	c.outbound = make(chan outFrame, outboundQueueSize)
	c.writerDone = make(chan struct{})
	startTestWriter(t, c)
	candidate := Message{
		Version:       ProtocolVersion,
		Type:          TypeCandidate,
		Candidate:     "candidate:restart-generation",
		SDPMid:        stringPointer("0"),
		SDPMLineIndex: uint16Pointer(0),
	}
	candidateStarted := make(chan struct{})
	candidateWritten := make(chan error, 1)
	peer := &restartSignalingPeer{
		onCreateOffer: func() {
			go func() {
				close(candidateStarted)
				candidateWritten <- c.sendOrQueueLocalCandidate(candidate)
			}()
			<-candidateStarted
		},
	}

	if err := sendOfferWithPeer(c, peer, true); err != nil {
		t.Fatalf("send ICE restart offer: %v", err)
	}
	var offer Message
	readTestMessage(t, browserConn, &offer)
	if offer.Type != TypeOffer {
		t.Fatalf("first signaling message = %q, want offer", offer.Type)
	}
	var gatheredCandidate Message
	readTestMessage(t, browserConn, &gatheredCandidate)
	if gatheredCandidate.Type != TypeCandidate || gatheredCandidate.Candidate != candidate.Candidate {
		t.Fatalf("second signaling message = %+v, want restart candidate after offer", gatheredCandidate)
	}
	if err := <-candidateWritten; err != nil {
		t.Fatalf("write gathered restart candidate: %v", err)
	}
}

type restartSignalingPeer struct {
	remoteAnswer   string
	candidates     []string
	onCreateOffer  func()
	failCandidates map[string]bool
}

func (p *restartSignalingPeer) CreateOffer(iceRestart bool) (string, error) {
	if !iceRestart {
		return "", errors.New("expected an ICE restart offer")
	}
	if p.onCreateOffer != nil {
		p.onCreateOffer()
	}
	return "restart offer", nil
}

func (p *restartSignalingPeer) SetRemoteAnswer(sdp string) error {
	p.remoteAnswer = sdp
	return nil
}

func (p *restartSignalingPeer) AddICECandidate(candidate string, _ *string, _ *uint16) error {
	if p.remoteAnswer == "" {
		return errors.New("candidate arrived before remote answer")
	}
	if p.failCandidates[candidate] {
		return fmt.Errorf("candidate %q is unusable", candidate)
	}
	p.candidates = append(p.candidates, candidate)
	return nil
}

func stringPointer(value string) *string { return &value }

func uint16Pointer(value uint16) *uint16 { return &value }

func negotiateHubTestPeers(t *testing.T, offerer, answerer *pion.PeerConnection) {
	t.Helper()
	offer, err := offerer.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create peer offer: %v", err)
	}
	if err := offerer.SetLocalDescription(offer); err != nil {
		t.Fatalf("set peer local offer: %v", err)
	}
	<-pion.GatheringCompletePromise(offerer)
	if err := answerer.SetRemoteDescription(*offerer.LocalDescription()); err != nil {
		t.Fatalf("set peer remote offer: %v", err)
	}
	answer, err := answerer.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("create peer answer: %v", err)
	}
	if err := answerer.SetLocalDescription(answer); err != nil {
		t.Fatalf("set peer local answer: %v", err)
	}
	<-pion.GatheringCompletePromise(answerer)
	if err := offerer.SetRemoteDescription(*answerer.LocalDescription()); err != nil {
		t.Fatalf("set peer remote answer: %v", err)
	}
}

func waitForPeerConnected(t *testing.T, peer *pion.PeerConnection) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for peer.ConnectionState() != pion.PeerConnectionStateConnected {
		if time.Now().After(deadline) {
			t.Fatalf("peer connection state = %s, want connected", peer.ConnectionState())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForLocalAnswer(t *testing.T, peer *pion.PeerConnection) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		local := peer.LocalDescription()
		if local != nil && local.Type == pion.SDPTypeAnswer {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("peer local description = %v, want an answer", local)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestWebSocketLivenessConfiguration(t *testing.T) {
	t.Parallel()
	if websocketPongWait <= websocketPingPeriod {
		t.Fatalf("pong wait %s must exceed ping period %s", websocketPongWait, websocketPingPeriod)
	}
	if websocketWriteWait <= 0 || websocketWriteWait >= websocketPongWait {
		t.Fatalf("write wait %s must be positive and below pong wait %s", websocketWriteWait, websocketPongWait)
	}
}

func TestReactionRateLimit(t *testing.T) {
	t.Parallel()
	client := &client{}
	for range reactionBurstLimit {
		if !client.allowReaction() {
			t.Fatal("reaction within burst limit was rejected")
		}
	}
	if client.allowReaction() {
		t.Fatal("reaction beyond burst limit was accepted")
	}
	client.reactionWindowStart = time.Now().Add(-reactionBurstWindow)
	if !client.allowReaction() {
		t.Fatal("reaction after rate-limit window was rejected")
	}
}

func TestChatRateLimit(t *testing.T) {
	t.Parallel()
	client := &client{}
	for range chatBurstLimit {
		if !client.allowChat() {
			t.Fatal("chat within burst limit was rejected")
		}
	}
	if client.allowChat() {
		t.Fatal("chat beyond burst limit was accepted")
	}
	client.chatWindowStart = time.Now().Add(-chatBurstWindow)
	if !client.allowChat() {
		t.Fatal("chat after rate-limit window was rejected")
	}
}

func TestICERestartRateLimit(t *testing.T) {
	t.Parallel()
	client := &client{}
	for range iceRestartBurstLimit {
		if !client.allowICERestart() {
			t.Fatal("ICE restart within burst limit was rejected")
		}
	}
	if client.allowICERestart() {
		t.Fatal("ICE restart beyond burst limit was accepted")
	}
	client.iceRestartWindowStart = time.Now().Add(-iceRestartBurstWindow)
	if !client.allowICERestart() {
		t.Fatal("ICE restart after rate-limit window was rejected")
	}
}

func TestVideoSubscriptionsRateLimit(t *testing.T) {
	t.Parallel()
	client := &client{}
	for range videoSubscriptionsBurstLimit {
		if !client.allowVideoSubscriptions() {
			t.Fatal("video subscription within burst limit was rejected")
		}
	}
	if client.allowVideoSubscriptions() {
		t.Fatal("video subscription beyond burst limit was accepted")
	}
	client.videoSubscriptionsWindowStart = time.Now().Add(-videoSubscriptionsBurstWindow)
	if !client.allowVideoSubscriptions() {
		t.Fatal("video subscription after rate-limit window was rejected")
	}
}

func TestICERestartRateLimitReportsErrorWithoutQueueingOffer(t *testing.T) {
	t.Parallel()
	c := &client{
		conn:                  &websocket.Conn{},
		outbound:              make(chan outFrame, 1),
		iceRestartWindowStart: time.Now(),
		iceRestartCount:       iceRestartBurstLimit,
	}
	h := &Hub{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

	h.handleWebRTCMessage(c, Message{Version: ProtocolVersion, Type: TypeICERestart})

	select {
	case frame := <-c.outbound:
		response := frame.msg
		if response.Type != TypeError || response.Error != "ice restart rate limit exceeded" ||
			response.Code != ErrorCodeICERestartRateLimited {
			t.Fatalf("rate-limit response = %+v", response)
		}
	default:
		t.Fatal("rate-limited ICE restart did not enqueue an error")
	}
	if c.pendingOffer || c.pendingICERestart || c.offerInFlight {
		t.Fatalf("rate-limited ICE restart queued negotiation work: offer=%t restart=%t in_flight=%t",
			c.pendingOffer, c.pendingICERestart, c.offerInFlight)
	}
}

// A flooded chat sender is told the message was dropped, and nothing beyond
// the burst limit reaches the rest of the room.
func TestChatRateLimitRejectsBeyondBurstWithoutBroadcast(t *testing.T) {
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

	for index := range chatBurstLimit {
		writeTestMessage(t, first, Message{
			Version: ProtocolVersion, Type: TypeChat,
			ParticipantID: firstJoined.Participant.ID, ChatText: fmt.Sprintf("msg %d", index),
		})
		var broadcast Message
		readTestMessage(t, second, &broadcast)
		if broadcast.Type != TypeChat || broadcast.ChatText != fmt.Sprintf("msg %d", index) {
			t.Fatalf("accepted chat %d = %+v, want chat broadcast", index, broadcast)
		}
	}

	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeChat,
		ParticipantID: firstJoined.Participant.ID, ChatText: "overflow",
	})
	var rejection Message
	readTestMessage(t, first, &rejection)
	if rejection.Type != TypeError || rejection.Error != "chat message rate limit exceeded" {
		t.Fatalf("flooded chat response = %+v, want rate-limit error", rejection)
	}
	assertNoTestMessage(t, second)
	if got := hub.chatHistorySnapshot(chatRoomID); got != nil && len(got) != chatBurstLimit {
		t.Fatalf("chat history holds %d entries, want only the %d accepted messages", len(got), chatBurstLimit)
	}
}

func TestReactionBroadcastsToAllParticipantsWithoutHistory(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr:            ":8080",
		RetainChatHistory:   true,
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
	var secondSeesFirst Message
	readTestMessage(t, second, &secondSeesFirst)
	var firstSeesSecond Message
	readTestMessage(t, first, &firstSeesSecond)

	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeReaction,
		ParticipantID: "spoofed", Name: "Spoofed", Emoji: "🎉",
	})
	var firstReaction, secondReaction Message
	readTestMessage(t, first, &firstReaction)
	readTestMessage(t, second, &secondReaction)
	for _, got := range []Message{firstReaction, secondReaction} {
		if got.Type != TypeReaction || got.Emoji != "🎉" ||
			got.ParticipantID != firstJoined.Participant.ID || got.Name != "Ashkan" {
			t.Fatalf("reaction = %+v, want authenticated broadcast", got)
		}
	}
	if got := hub.chatHistorySnapshot("default"); got != nil {
		t.Fatalf("reaction was stored in chat history: %#v", got)
	}
}

func TestHubRejectsWrongPasswordAndFullMeeting(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr:            ":8080",
		MeetingPassword:     "secret",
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

	wrong := dialTestSocket(t, socketURL)
	defer wrong.Close()
	writeTestMessage(t, wrong, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Wrong", Password: "nope",
	})
	var passwordError Message
	readTestMessage(t, wrong, &passwordError)
	if passwordError.Type != TypeError || passwordError.Error != "invalid meeting password" {
		t.Fatalf("wrong password response = %+v", passwordError)
	}

	first := dialTestSocket(t, socketURL)
	defer first.Close()
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan", Password: "secret",
	})
	var joined Message
	readTestMessage(t, first, &joined)
	if joined.Type != TypeParticipant {
		t.Fatalf("valid join response = %+v", joined)
	}
	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Sara", Password: "secret",
	})
	var secondJoined Message
	readTestMessage(t, second, &secondJoined)
	if secondJoined.Type != TypeParticipant {
		t.Fatalf("second valid join response = %+v", secondJoined)
	}
	var secondSeesFirst Message
	readTestMessage(t, second, &secondSeesFirst)
	if secondSeesFirst.Type != TypeJoined || secondSeesFirst.Participant == nil ||
		secondSeesFirst.Participant.Name != "Ashkan" {
		t.Fatalf("second participant update = %+v", secondSeesFirst)
	}
	var firstSeesSecond Message
	readTestMessage(t, first, &firstSeesSecond)
	if firstSeesSecond.Type != TypeJoined || firstSeesSecond.Participant == nil ||
		firstSeesSecond.Participant.Name != "Sara" {
		t.Fatalf("first participant update = %+v", firstSeesSecond)
	}

	waiting := dialTestSocket(t, socketURL)
	defer waiting.Close()
	full := dialTestSocket(t, socketURL)
	defer full.Close()
	writeTestMessage(t, full, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ali", Password: "secret",
	})
	var fullError Message
	readTestMessage(t, full, &fullError)
	if fullError.Type != TypeError || fullError.Error != "meeting is full" {
		t.Fatalf("full meeting response = %+v", fullError)
	}
	for _, member := range []*websocket.Conn{first, second} {
		var roomFull Message
		readTestMessage(t, member, &roomFull)
		if roomFull.Type != TypeRoomFull || roomFull.Name != "" || roomFull.Participant != nil {
			t.Fatalf("room-full notification = %+v, want anonymous %q event", roomFull, TypeRoomFull)
		}
	}
	assertNoTestMessage(t, waiting)
	assertNoTestMessage(t, full)

	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeLeave, ParticipantID: joined.Participant.ID,
	})
	deadline := time.Now().Add(time.Second)
	for hub.Meeting.Count() != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := hub.Meeting.Count(); got != 1 {
		t.Fatalf("meeting count after participant leaves = %d, want 1", got)
	}

	retry := dialTestSocket(t, socketURL)
	defer retry.Close()
	writeTestMessage(t, retry, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ali", Password: "secret",
	})
	var retryJoined Message
	readTestMessage(t, retry, &retryJoined)
	if retryJoined.Type != TypeParticipant {
		t.Fatalf("retry after capacity opens = %+v, want participant", retryJoined)
	}
}

func TestHubRejectsMessagesBeforeJoin(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 3, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
	}
	hub := NewHub(meeting.New(3), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()

	socketURL := "ws" + server.URL[len("http"):]
	conn := dialTestSocket(t, socketURL)
	defer conn.Close()
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeICERestart})

	var response Message
	readTestMessage(t, conn, &response)
	if response.Type != TypeError || response.Error != "join is required before this message" {
		t.Fatalf("pre-join response = %+v", response)
	}
}

func TestHubAllowsOnlyOneScreenShare(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 2, EnableScreenShare: true,
		DefaultVideoQuality: "low", DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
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

	active := true
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeScreenShare,
		ParticipantID: firstJoined.Participant.ID, ScreenShareActive: &active,
	})
	var granted Message
	readTestMessage(t, first, &granted)
	if granted.Type != TypeScreenState || granted.ScreenShareOwner != firstJoined.Participant.ID ||
		granted.ScreenShareActive == nil || !*granted.ScreenShareActive {
		t.Fatalf("screen-share grant = %+v", granted)
	}

	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})
	var secondJoined Message
	readTestMessage(t, second, &secondJoined)
	var existing Message
	readTestMessage(t, second, &existing)
	var state Message
	readTestMessage(t, second, &state)
	if state.Type != TypeScreenState || state.ScreenShareOwner != firstJoined.Participant.ID {
		t.Fatalf("late-join screen state = %+v", state)
	}

	writeTestMessage(t, second, Message{
		Version: ProtocolVersion, Type: TypeScreenShare,
		ParticipantID: secondJoined.Participant.ID, ScreenShareActive: &active,
	})
	var denied Message
	readTestMessage(t, second, &denied)
	if denied.Type != TypeError || denied.Error != "screen sharing is already active" {
		t.Fatalf("second screen-share request = %+v", denied)
	}
}

func TestHubReleasesScreenShareWhenOwnerDisconnects(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 2, EnableScreenShare: true,
		DefaultVideoQuality: "low", DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: time.Second,
	}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()
	socketURL := "ws" + server.URL[len("http"):]

	observer := dialTestSocket(t, socketURL)
	defer observer.Close()
	writeTestMessage(t, observer, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Observer"})
	var observerJoined Message
	readTestMessage(t, observer, &observerJoined)

	owner := dialTestSocket(t, socketURL)
	writeTestMessage(t, owner, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var ownerJoined Message
	readTestMessage(t, owner, &ownerJoined)
	var ownerSeesObserver Message
	readTestMessage(t, owner, &ownerSeesObserver)
	var observerSeesOwner Message
	readTestMessage(t, observer, &observerSeesOwner)
	active := true
	writeTestMessage(t, owner, Message{
		Version: ProtocolVersion, Type: TypeScreenShare,
		ParticipantID: ownerJoined.Participant.ID, ScreenShareActive: &active,
	})
	var ownerState Message
	readTestMessage(t, owner, &ownerState)
	var observerState Message
	readTestMessage(t, observer, &observerState)
	owner.Close()

	var released Message
	readTestMessage(t, observer, &released)
	if released.Type != TypeScreenState || released.ScreenShareActive == nil || *released.ScreenShareActive {
		t.Fatalf("disconnect release state = %+v", released)
	}
}

func TestHubScreenShareLeaseBindsToConnection(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(1), config.NewStore(config.Config{
		HTTPAddr: ":8080", EnableScreenShare: true,
		DefaultVideoQuality: "low", DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
	}), slog.Default())
	old := &client{participant: meeting.Participant{ID: "old"}}
	replacement := &client{participant: meeting.Participant{ID: "same-participant"}}
	hub.mu.Lock()
	hub.screenSharer = old
	hub.mu.Unlock()

	hub.releaseScreenShare(replacement)
	hub.mu.RLock()
	current := hub.screenSharer
	hub.mu.RUnlock()
	if current != old {
		t.Fatal("stale replacement cleared the active screen-share lease")
	}
	hub.releaseScreenShare(old)
	hub.mu.RLock()
	current = hub.screenSharer
	hub.mu.RUnlock()
	if current != nil {
		t.Fatal("owner did not release the screen-share lease")
	}
}

func TestHubAllowsScreenShareReleaseWhenDisabled(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(1), config.NewStore(config.Config{
		HTTPAddr: ":8080", EnableScreenShare: false,
		DefaultVideoQuality: "low", DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
	}), slog.Default())
	owner := &client{participant: meeting.Participant{ID: "owner"}}
	hub.mu.Lock()
	hub.screenSharer = owner
	hub.mu.Unlock()

	if err := hub.requestScreenShare(owner, false); err != nil {
		t.Fatalf("release with screen sharing disabled: %v", err)
	}
	hub.mu.RLock()
	current := hub.screenSharer
	hub.mu.RUnlock()
	if current != nil {
		t.Fatal("disabled screen sharing release did not clear the lease")
	}
	if err := hub.requestScreenShare(owner, true); err == nil {
		t.Fatal("acquisition with screen sharing disabled succeeded")
	}
}

func TestHubScreenShareStreamIDTracksLeaseLifecycle(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(1), config.NewStore(config.Config{
		HTTPAddr: ":8080", EnableScreenShare: true,
		DefaultVideoQuality: "low", DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
	}), slog.Default())
	owner := &client{participant: meeting.Participant{ID: "owner"}}

	if err := hub.requestScreenShare(owner, true, "screen-stream-1"); err != nil {
		t.Fatalf("start first share: %v", err)
	}
	if got := hub.screenShareStreamID(owner); got != "screen-stream-1" {
		t.Fatalf("first share stream ID = %q, want screen-stream-1", got)
	}

	if err := hub.requestScreenShare(owner, false); err != nil {
		t.Fatalf("stop first share: %v", err)
	}
	if got := hub.screenShareStreamID(owner); got != "" {
		t.Fatalf("stream ID after stop = %q, want empty", got)
	}

	if err := hub.requestScreenShare(owner, true, "screen-stream-2"); err != nil {
		t.Fatalf("start restarted share: %v", err)
	}
	if got := hub.screenShareStreamID(owner); got != "screen-stream-2" {
		t.Fatalf("restarted share stream ID = %q, want screen-stream-2", got)
	}
}

func TestHubCloseCleansUpJoinedParticipants(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 2, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
	}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()

	socketURL := "ws" + server.URL[len("http"):]
	conn := dialTestSocket(t, socketURL)
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, conn, &joined)
	if joined.Type != TypeParticipant {
		t.Fatalf("join response = %+v", joined)
	}

	hub.Close()
	defer conn.Close()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if hub.ActiveParticipants() == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("active participants after Close() = %d, want 0", hub.ActiveParticipants())
}

func TestHubReconnectReclaimsParticipantDuringGracePeriod(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 1, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: 200 * time.Millisecond,
	}
	hub := NewHub(meeting.New(1), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()

	socketURL := "ws" + server.URL[len("http"):]
	first := dialTestSocket(t, socketURL)
	writeTestMessage(t, first, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, first, &joined)
	if joined.Type != TypeParticipant || joined.ReconnectToken == "" {
		t.Fatalf("join response = %+v", joined)
	}
	first.Close()

	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan",
		ReconnectToken: joined.ReconnectToken,
	})
	var rejoined Message
	readTestMessage(t, second, &rejoined)
	if rejoined.Type != TypeParticipant || rejoined.Participant.ID != joined.Participant.ID {
		t.Fatalf("reconnect response = %+v, want participant %q", rejoined, joined.Participant.ID)
	}
}

func TestHubReconnectTakesOverStillConnectedParticipant(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 3, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: time.Second,
	}
	hub := NewHub(meeting.New(3), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()
	defer hub.Close()

	socketURL := "ws" + server.URL[len("http"):]
	first := dialTestSocket(t, socketURL)
	defer first.Close()
	writeTestMessage(t, first, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, first, &joined)
	if joined.Type != TypeParticipant || joined.ReconnectToken == "" {
		t.Fatalf("initial join response = %+v", joined)
	}

	observer := dialTestSocket(t, socketURL)
	defer observer.Close()
	writeTestMessage(t, observer, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})
	var observerJoined Message
	readTestMessage(t, observer, &observerJoined)
	if observerJoined.Type != TypeParticipant {
		t.Fatalf("observer join response = %+v", observerJoined)
	}
	var observerSeesOriginal Message
	readTestMessage(t, observer, &observerSeesOriginal)
	if observerSeesOriginal.Type != TypeJoined || observerSeesOriginal.Participant.ID != joined.Participant.ID {
		t.Fatalf("observer existing participant = %+v", observerSeesOriginal)
	}

	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan",
		ReconnectToken: joined.ReconnectToken,
	})
	var rejoined Message
	readTestMessage(t, second, &rejoined)
	if rejoined.Type != TypeParticipant || rejoined.Participant.ID != joined.Participant.ID {
		t.Fatalf("reconnect response = %+v, want participant %q", rejoined, joined.Participant.ID)
	}
	var secondSeesObserver Message
	readTestMessage(t, second, &secondSeesObserver)
	if secondSeesObserver.Type != TypeJoined || secondSeesObserver.Participant.ID != observerJoined.Participant.ID {
		t.Fatalf("reconnecting participant roster = %+v", secondSeesObserver)
	}
	if got := hub.ActiveParticipants(); got != 2 {
		t.Fatalf("active participants after reconnect = %d, want 2", got)
	}
	if err := observer.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatalf("set observer read deadline: %v", err)
	}
	var unexpected Message
	if err := observer.ReadJSON(&unexpected); err == nil {
		t.Fatalf("observer received duplicate reconnect event: %+v", unexpected)
	} else if netErr, ok := err.(net.Error); !ok || !netErr.Timeout() {
		t.Fatalf("observer read after active reconnect: %v", err)
	}

	first.Close()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		hub.mu.RLock()
		pending := len(hub.pending)
		hub.mu.RUnlock()
		if pending == 0 {
			if got := hub.ActiveParticipants(); got != 2 {
				t.Fatalf("active participants after old connection cleanup = %d, want 2", got)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("superseded connection created a pending reconnect")
}

func TestHubHidesDisconnectedParticipantDuringGracePeriod(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 2, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: time.Second,
	}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()

	socketURL := "ws" + server.URL[len("http"):]
	first := dialTestSocket(t, socketURL)
	writeTestMessage(t, first, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, first, &joined)
	first.Close()

	// Allow the closed handler to register the reconnect grace session.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		hub.mu.RLock()
		pending := len(hub.pending)
		hub.mu.RUnlock()
		if pending > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	hub.mu.RLock()
	pending := len(hub.pending)
	hub.mu.RUnlock()
	if pending == 0 {
		t.Fatal("disconnect did not enter reconnect grace period")
	}

	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})
	var response Message
	readTestMessage(t, second, &response)
	if response.Type != TypeParticipant {
		t.Fatalf("join response = %+v", response)
	}
	_ = second.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var unexpected Message
	if err := second.ReadJSON(&unexpected); err == nil {
		t.Fatalf("received disconnected participant: %+v", unexpected)
	}
}

func TestHubReconnectExpiryReleasesParticipantSlot(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 1, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: 40 * time.Millisecond,
	}
	hub := NewHub(meeting.New(1), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()

	socketURL := "ws" + server.URL[len("http"):]
	first := dialTestSocket(t, socketURL)
	writeTestMessage(t, first, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, first, &joined)
	first.Close()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && hub.ActiveParticipants() != 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := hub.ActiveParticipants(); got != 0 {
		t.Fatalf("active participants after reconnect expiry = %d, want 0", got)
	}

	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})
	var rejoined Message
	readTestMessage(t, second, &rejoined)
	if rejoined.Type != TypeParticipant || rejoined.Participant.Name != "Ali" {
		t.Fatalf("fresh join after expiry = %+v", rejoined)
	}
}

func TestHubLimitsJoinAttemptsPerConnection(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MeetingPassword: "secret", MaxParticipants: 1,
		DefaultVideoQuality: "low", DefaultVideoFPS: 15, MaxVideoFPS: 30,
		DefaultAudioBitrate: 32000, MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
	}
	hub := NewHub(meeting.New(1), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()

	socketURL := "ws" + server.URL[len("http"):]
	conn := dialTestSocket(t, socketURL)
	defer conn.Close()
	for attempt := 0; attempt < maxJoinAttempts; attempt++ {
		writeTestMessage(t, conn, Message{
			Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan", Password: "wrong",
		})
		var response Message
		readTestMessage(t, conn, &response)
		if response.Type != TypeError || response.Error != "invalid meeting password" {
			t.Fatalf("attempt %d response = %+v", attempt+1, response)
		}
	}

	writeTestMessage(t, conn, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan", Password: "wrong",
	})
	var response Message
	readTestMessage(t, conn, &response)
	if response.Type != TypeError || response.Error != "too many join attempts" {
		t.Fatalf("limit response = %+v", response)
	}
	if _, _, err := conn.NextReader(); err == nil {
		t.Fatal("connection remained open after join-attempt limit")
	}
}

func TestHubRaisedHandQueueBroadcastsAndRejectsSpoofing(t *testing.T) {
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
	var secondSeesFirst Message
	readTestMessage(t, second, &secondSeesFirst)
	if secondSeesFirst.Type != TypeJoined || secondSeesFirst.Participant.ID != firstJoined.Participant.ID {
		t.Fatalf("second existing participant = %+v", secondSeesFirst)
	}
	var firstSeesSecond Message
	readTestMessage(t, first, &firstSeesSecond)
	if firstSeesSecond.Type != TypeJoined || firstSeesSecond.Participant.ID != secondJoined.Participant.ID {
		t.Fatalf("first new participant = %+v", firstSeesSecond)
	}

	firstRaised := true
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeHandState,
		ParticipantID: firstJoined.Participant.ID, HandRaised: &firstRaised,
	})
	for _, conn := range []*websocket.Conn{first, second} {
		var update Message
		readTestMessage(t, conn, &update)
		if update.Type != TypeHandState || update.ParticipantID != firstJoined.Participant.ID ||
			update.HandRaised == nil || !*update.HandRaised || update.HandOrder != 1 {
			t.Fatalf("first raised-hand update = %+v", update)
		}
	}

	secondRaised := true
	writeTestMessage(t, second, Message{
		Version: ProtocolVersion, Type: TypeHandState,
		ParticipantID: secondJoined.Participant.ID, HandRaised: &secondRaised,
	})
	for _, conn := range []*websocket.Conn{first, second} {
		var update Message
		readTestMessage(t, conn, &update)
		if update.Type != TypeHandState || update.ParticipantID != secondJoined.Participant.ID ||
			update.HandRaised == nil || !*update.HandRaised || update.HandOrder != 2 {
			t.Fatalf("second raised-hand update = %+v", update)
		}
	}

	firstLowered := false
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeHandState,
		ParticipantID: firstJoined.Participant.ID, HandRaised: &firstLowered,
	})
	for _, conn := range []*websocket.Conn{first, second} {
		var lowered Message
		readTestMessage(t, conn, &lowered)
		var compacted Message
		readTestMessage(t, conn, &compacted)
		if lowered.ParticipantID != firstJoined.Participant.ID || lowered.HandRaised == nil ||
			*lowered.HandRaised || lowered.HandOrder != 0 ||
			compacted.ParticipantID != secondJoined.Participant.ID || compacted.HandRaised == nil ||
			!*compacted.HandRaised || compacted.HandOrder != 1 {
			t.Fatalf("lowered queue updates = %+v, %+v", lowered, compacted)
		}
	}

	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeHandState,
		ParticipantID: secondJoined.Participant.ID, HandRaised: &secondRaised,
	})
	var spoofed Message
	readTestMessage(t, first, &spoofed)
	if spoofed.Type != TypeError || spoofed.Error != "participant_id does not belong to this connection" {
		t.Fatalf("spoofed hand-state response = %+v", spoofed)
	}
}

func TestHubNegotiatesMessageCompression(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 2, DefaultVideoQuality: "low", DefaultVideoFPS: 15,
		MaxVideoFPS: 30, DefaultAudioBitrate: 32000, MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
	}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()

	dialer := websocket.Dialer{EnableCompression: true}
	conn, response, err := dialer.Dial("ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	if extensions := response.Header.Get("Sec-WebSocket-Extensions"); !strings.Contains(extensions, "permessage-deflate") {
		t.Fatalf("Sec-WebSocket-Extensions = %q, want permessage-deflate", extensions)
	}
	// Compressed client frames are read, and the replies arrive intact.
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, conn, &joined)
	if joined.Type != TypeParticipant || joined.Participant == nil {
		t.Fatalf("join response = %+v", joined)
	}
	large := strings.Repeat("a=rtpmap:96 VP8/90000\r\n", 200)
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeOffer, SDP: large})
	for {
		var reply Message
		readTestMessage(t, conn, &reply)
		if reply.Type == TypeError {
			// The fake SDP is rejected; the error reply proves the large
			// compressed frame was decoded and answered.
			return
		}
	}
}

func dialTestSocket(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	return conn
}

func writeTestMessage(t *testing.T, conn *websocket.Conn, msg Message) {
	t.Helper()
	if err := conn.WriteJSON(msg); err != nil {
		t.Fatalf("write message: %v", err)
	}
}

// startTestWriter launches the outbound writer goroutine for a client
// constructed directly in a test and stops it when the test finishes.
func startTestWriter(t *testing.T, c *client) {
	t.Helper()
	stop := make(chan struct{})
	c.startWriter(stop)
	t.Cleanup(func() { close(stop) })
}

func readTestMessage(t *testing.T, conn *websocket.Conn, msg *Message) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	if err := conn.ReadJSON(msg); err != nil {
		t.Fatalf("read message: %v", err)
	}
}

func assertNoTestMessage(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	var msg Message
	err := conn.ReadJSON(&msg)
	if err == nil {
		t.Fatalf("received unexpected message: %+v", msg)
	}
	var networkErr net.Error
	if !errors.As(err, &networkErr) || !networkErr.Timeout() {
		t.Fatalf("read without message returned %v, want timeout", err)
	}
}

func TestHubZeroReconnectTimeoutLeavesImmediately(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 2, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: 0,
	}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()

	socketURL := "ws" + server.URL[len("http"):]
	conn := dialTestSocket(t, socketURL)
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, conn, &joined)
	if joined.Type != TypeParticipant {
		t.Fatalf("join response = %+v", joined)
	}
	conn.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.ActiveParticipants() == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("participant slot held for %v after disconnect with zero reconnect timeout", hub.ActiveParticipants())
}

func TestHubBroadcastDoesNotBlockOnStalledClient(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())

	serverConnections := make(chan *websocket.Conn, 2)
	websocketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnections <- conn
	}))
	defer websocketServer.Close()
	dial := func() *websocket.Conn {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
		if err != nil {
			t.Fatalf("dial websocket test peer: %v", err)
		}
		return conn
	}

	// Healthy client: the peer side is drained by the test.
	healthyConn := dial()
	defer healthyConn.Close()
	healthy := &client{
		conn:       <-serverConnections,
		finished:   make(chan struct{}),
		outbound:   make(chan outFrame, outboundQueueSize),
		writerDone: make(chan struct{}),
	}
	defer healthy.conn.Close()
	startTestWriter(t, healthy)

	// Stalled client: the peer side is never read, so its writer goroutine
	// wedges in WriteJSON once the socket buffers fill up.
	stalledPeer := dial()
	defer stalledPeer.Close()
	stalled := &client{
		conn:       <-serverConnections,
		finished:   make(chan struct{}),
		outbound:   make(chan outFrame, outboundQueueSize),
		writerDone: make(chan struct{}),
	}
	defer stalled.conn.Close()
	startTestWriter(t, stalled)

	hub.mu.Lock()
	hub.clients[healthy] = struct{}{}
	hub.clients[stalled] = struct{}{}
	hub.roomMembers[healthy] = struct{}{}
	hub.roomMembers[stalled] = struct{}{}
	hub.mu.Unlock()

	bulky := Message{Version: ProtocolVersion, Type: TypeOffer, SDP: strings.Repeat("a", 256*1024)}
	for i := 0; i < 32; i++ {
		if err := stalled.write(bulky); err != nil {
			break
		}
	}

	start := time.Now()
	hub.broadcast(Message{Version: ProtocolVersion, Type: TypeConfigUpdate, MaxVideoFPS: 30})
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("broadcast blocked for %v behind a stalled client", elapsed)
	}
	var received Message
	readTestMessage(t, healthyConn, &received)
	if received.Type != TypeConfigUpdate {
		t.Fatalf("healthy client message type = %q, want config_update", received.Type)
	}

	// A client that stops draining its queue is disconnected instead of
	// wedging the hub: once the queue is full, write fails and the
	// connection is closed.
	overflow := Message{Version: ProtocolVersion, Type: TypeConfigUpdate}
	closed := false
	for i := 0; i < outboundQueueSize+32; i++ {
		if err := stalled.write(overflow); err != nil {
			closed = true
			break
		}
	}
	if !closed {
		t.Fatal("stalled client connection was not closed after its outbound queue overflowed")
	}
}

// Broadcast fan-out shares one prepared *Message across every member's writer
// goroutine. The regression this pins: the shared struct stays immutable once
// enqueued, so every member receives byte-identical frames — and under -race,
// no writer observes another mutating it.
func TestHubBroadcastDeliversIdenticalFramesToAllMembers(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(4), config.NewStore(config.Config{}), slog.Default())

	serverConnections := make(chan *websocket.Conn, 2)
	websocketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnections <- conn
	}))
	defer websocketServer.Close()
	dial := func() *websocket.Conn {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
		if err != nil {
			t.Fatalf("dial websocket test peer: %v", err)
		}
		return conn
	}

	peers := make([]*websocket.Conn, 0, 2)
	for i := 0; i < 2; i++ {
		peer := dial()
		defer peer.Close()
		member := &client{
			conn:       <-serverConnections,
			finished:   make(chan struct{}),
			outbound:   make(chan outFrame, outboundQueueSize),
			writerDone: make(chan struct{}),
		}
		defer member.conn.Close()
		startTestWriter(t, member)
		hub.mu.Lock()
		hub.clients[member] = struct{}{}
		hub.roomMembers[member] = struct{}{}
		hub.mu.Unlock()
		peers = append(peers, peer)
	}

	hub.broadcast(Message{Version: ProtocolVersion, Type: TypeChat, ParticipantID: "author", ChatText: "identical frame"})

	payloads := make([][]byte, 0, len(peers))
	for _, peer := range peers {
		if err := peer.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatalf("set read deadline: %v", err)
		}
		_, payload, err := peer.ReadMessage()
		if err != nil {
			t.Fatalf("read broadcast frame: %v", err)
		}
		payloads = append(payloads, payload)
	}
	for i, payload := range payloads[1:] {
		if string(payload) != string(payloads[0]) {
			t.Fatalf("member %d received a different broadcast frame:\n%s\nwant:\n%s", i+1, payload, payloads[0])
		}
	}
	if !strings.Contains(string(payloads[0]), `"text":"identical frame"`) {
		t.Fatalf("broadcast frame content unexpected: %s", payloads[0])
	}
}

// A connection that dies mid-meeting — the phone lost signal, the radio
// dropped — must be dropped without wedging the hub, the room must be told it
// left, and its reconnect token must still reclaim the slot within the grace
// window. A weak-network stall ends in a clean reconnect, not a lost
// participant.
func TestHubDeadConnectionEntersGraceThenReclaims(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 2, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: 5 * time.Second,
	}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()
	defer hub.Close()

	socketURL := "ws" + server.URL[len("http"):]
	dead := dialTestSocket(t, socketURL)
	writeTestMessage(t, dead, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, dead, &joined)
	if joined.Type != TypeParticipant || joined.ReconnectToken == "" {
		t.Fatalf("join response = %+v", joined)
	}

	observer := dialTestSocket(t, socketURL)
	defer observer.Close()
	writeTestMessage(t, observer, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})
	var observerJoined Message
	readTestMessage(t, observer, &observerJoined)
	if observerJoined.Type != TypeParticipant {
		t.Fatalf("observer join response = %+v", observerJoined)
	}
	var observerSawAshkan Message
	readTestMessage(t, observer, &observerSawAshkan)
	if observerSawAshkan.Type != TypeJoined || observerSawAshkan.Participant.ID != joined.Participant.ID {
		t.Fatalf("observer existing participant = %+v", observerSawAshkan)
	}

	observerEvents := make(chan Message, 8)
	observerDone := make(chan struct{})
	go func() {
		defer close(observerDone)
		for {
			var event Message
			if err := observer.ReadJSON(&event); err != nil {
				return
			}
			select {
			case observerEvents <- event:
			default:
			}
		}
	}()
	t.Cleanup(func() {
		observer.SetReadDeadline(time.Now())
		<-observerDone
	})

	// The radio dropped: close the socket the way a crashed client does,
	// with a TCP reset rather than a WebSocket close handshake.
	if tcp, ok := dead.UnderlyingConn().(*net.TCPConn); ok {
		_ = tcp.SetLinger(0)
	}
	dead.Close()

	waitForEvent := func(wantType string, timeout time.Duration) Message {
		t.Helper()
		deadline := time.After(timeout)
		for {
			select {
			case event := <-observerEvents:
				if event.Type == wantType {
					return event
				}
			case <-deadline:
				t.Fatalf("observer never saw %q within %s", wantType, timeout)
			}
		}
	}
	left := waitForEvent(TypeLeft, 5*time.Second)
	if left.Participant == nil || left.Participant.ID != joined.Participant.ID {
		t.Fatalf("participant_left = %+v, want participant %q", left, joined.Participant.ID)
	}
	// The room is told the seat is held, so it shows the participant as
	// reconnecting rather than removing its tile before a resume can come.
	if left.ReconnectGraceMs != 5000 {
		t.Fatalf("participant_left reconnect_grace_ms = %d, want the 5000 ms grace window", left.ReconnectGraceMs)
	}

	// The grace window holds the slot: the token still reclaims it.
	reclaim := dialTestSocket(t, socketURL)
	defer reclaim.Close()
	writeTestMessage(t, reclaim, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan",
		ReconnectToken: joined.ReconnectToken,
	})
	var rejoined Message
	readTestMessage(t, reclaim, &rejoined)
	if rejoined.Type != TypeParticipant || rejoined.Participant.ID != joined.Participant.ID {
		t.Fatalf("reclaim response = %+v, want participant %q", rejoined, joined.Participant.ID)
	}
	if got := hub.ActiveParticipants(); got != 2 {
		t.Fatalf("active participants after reclaim = %d, want 2", got)
	}

	// A deliberate leave under the same grace window holds no seat, so its
	// participant_left is not marked as one.
	writeTestMessage(t, reclaim, Message{
		Version: ProtocolVersion, Type: TypeLeave, ParticipantID: joined.Participant.ID,
	})
	left = waitForEvent(TypeLeft, 5*time.Second)
	if left.Participant == nil || left.Participant.ID != joined.Participant.ID {
		t.Fatalf("participant_left after leave = %+v, want participant %q", left, joined.Participant.ID)
	}
	if left.ReconnectGraceMs != 0 {
		t.Fatalf("a deliberate leave is marked as a held seat for %d ms", left.ReconnectGraceMs)
	}
}

func TestHubHandStateUnderConcurrentConfigBroadcast(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 2, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		EnableScreenShare: true,
	}
	hub := NewHub(meeting.New(2), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()
	defer hub.Close()

	socketURL := "ws" + server.URL[len("http"):]
	sharerConn := dialTestSocket(t, socketURL)
	defer sharerConn.Close()
	writeTestMessage(t, sharerConn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var sharerJoined Message
	readTestMessage(t, sharerConn, &sharerJoined)
	if sharerJoined.Type != TypeParticipant {
		t.Fatalf("sharer join response = %+v", sharerJoined)
	}
	observerConn := dialTestSocket(t, socketURL)
	defer observerConn.Close()
	writeTestMessage(t, observerConn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})
	var observerJoined Message
	readTestMessage(t, observerConn, &observerJoined)
	if observerJoined.Type != TypeParticipant {
		t.Fatalf("observer join response = %+v", observerJoined)
	}

	var sharer *client
	hub.mu.RLock()
	for c := range hub.clients {
		if c.participant.ID == sharerJoined.Participant.ID {
			sharer = c
		}
	}
	hub.mu.RUnlock()
	if sharer == nil {
		t.Fatal("sharer client not found in hub registry")
	}

	// Exercise the hand-state participant update concurrently with config
	// broadcasts that read the screen sharer's participant identity. Run
	// under -race: the update must be synchronized with those readers.
	toggles := make(chan error, 1)
	go func() {
		var err error
		for i := 0; i < 200; i++ {
			raised := i%2 == 0
			err = sharerConn.WriteJSON(Message{
				Version: ProtocolVersion, Type: TypeHandState,
				ParticipantID: sharerJoined.Participant.ID, HandRaised: &raised,
			})
			if err != nil {
				break
			}
		}
		toggles <- err
	}()

	broadcastCfg := cfg
	for i := 0; i < 100; i++ {
		broadcastCfg.EnableScreenShare = i%2 == 1
		if i%2 == 0 {
			hub.mu.Lock()
			hub.screenSharer = sharer
			hub.mu.Unlock()
		}
		hub.BroadcastConfig(broadcastCfg)
	}
	if err := <-toggles; err != nil {
		t.Fatalf("hand state toggling failed: %v", err)
	}
}

func TestHubAnswerWithoutOfferReturnsError(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(1), config.NewStore(config.Config{}), slog.Default())

	serverConnections := make(chan *websocket.Conn, 1)
	websocketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnections <- conn
	}))
	defer websocketServer.Close()

	browserConn, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial websocket test peer: %v", err)
	}
	defer browserConn.Close()
	serverConn := <-serverConnections
	defer serverConn.Close()

	c := &client{conn: serverConn, finished: make(chan struct{})}
	c.outbound = make(chan outFrame, outboundQueueSize)
	c.writerDone = make(chan struct{})
	startTestWriter(t, c)

	hub.handleWebRTCMessage(c, Message{Version: ProtocolVersion, Type: TypeAnswer, SDP: "stray answer"})
	var response Message
	readTestMessage(t, browserConn, &response)
	if response.Type != TypeError || response.Error != "no offer in flight" {
		t.Fatalf("stray answer response = %+v, want no-offer error", response)
	}
}

func TestHubChatRecordedDuringJoinIsDeliveredExactlyOnce(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr:          ":8080",
		MaxParticipants:   4,
		RetainChatHistory: true,
	}
	hub := NewHub(meeting.New(4), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()
	socketURL := "ws" + server.URL[len("http"):]

	first := dialTestSocket(t, socketURL)
	defer first.Close()
	writeTestMessage(t, first, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var firstJoined Message
	readTestMessage(t, first, &firstJoined)

	// Chats recorded while the second client is being admitted must reach it
	// exactly once: through the admission replay or the live broadcast. The
	// old snapshot-before-admit ordering could drop them entirely. The volume
	// stays within the per-connection chat burst limit — the exactly-once
	// property is about replay/live interleaving, not flood volume, and the
	// burst limiter now rejects anything beyond it by design.
	const concurrentChats = chatBurstLimit
	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writes := make(chan struct{})
	go func() {
		defer close(writes)
		for i := 0; i < concurrentChats; i++ {
			// t.Fatal must not run off the test goroutine: report the write
			// error and stop, so the reader fails on its own deadline.
			if err := first.WriteJSON(Message{
				Version: ProtocolVersion, Type: TypeChat,
				ParticipantID: firstJoined.Participant.ID, ChatText: fmt.Sprintf("burst %d", i),
			}); err != nil {
				t.Errorf("write burst %d: %v", i, err)
				return
			}
		}
	}()
	writeTestMessage(t, second, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ali"})
	<-writes

	// Replay entries carry server-generated IDs that live broadcasts do not,
	// so both paths are keyed by chat text. A chat delivered twice, once per
	// path, then shows up as a count of 2.
	seen := make(map[string]int)
	var joined Message
	readTestMessage(t, second, &joined)
	if joined.Type != TypeParticipant {
		t.Fatalf("second join response = %+v", joined)
	}
	for _, entry := range joined.ChatHistory {
		seen[entry.Text]++
	}
	for len(seen) < concurrentChats {
		var broadcast Message
		readTestMessage(t, second, &broadcast)
		if broadcast.Type != TypeChat {
			continue
		}
		seen[broadcast.ChatText]++
	}
	// A duplicate can arrive after the last distinct chat, so drain briefly.
	for {
		if err := second.SetReadDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
			t.Fatalf("set read deadline: %v", err)
		}
		var broadcast Message
		if err := second.ReadJSON(&broadcast); err != nil {
			break
		}
		if broadcast.Type == TypeChat {
			seen[broadcast.ChatText]++
		}
	}
	for text, count := range seen {
		if count != 1 {
			t.Fatalf("chat %q reached the joiner %d times, want exactly once", text, count)
		}
	}
}

func TestDisconnectBeforeAnnouncementDoesNotBroadcastLeft(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(4), config.NewStore(config.Config{MaxParticipants: 4}), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()
	socketURL := "ws" + server.URL[len("http"):]

	observer := dialTestSocket(t, socketURL)
	defer observer.Close()
	writeTestMessage(t, observer, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Observer"})
	var observerJoined Message
	readTestMessage(t, observer, &observerJoined)
	if observerJoined.Type != TypeParticipant {
		t.Fatalf("observer join response = %+v", observerJoined)
	}

	// The join failed after Meeting.Join reserved the slot but before the room
	// was told about the participant: no phantom left event may be broadcast.
	participant, err := hub.Meeting.Join("Ashkan")
	if err != nil {
		t.Fatalf("join meeting: %v", err)
	}
	hub.disconnect(&client{participant: participant, participantID: participant.ID})
	if got := hub.Meeting.Count(); got != 1 {
		t.Fatalf("meeting participants after failed join = %d, want only the observer", got)
	}
	// A deadline read leaves a Gorilla connection in a broken state, so this
	// observer is consumed by the negative check and never read again.
	assertNoTestMessage(t, observer)

	// An announced departure still broadcasts its left event. A fresh observer
	// receives it because the timed-out read above retired the first one.
	announced, err := hub.Meeting.Join("Ali")
	if err != nil {
		t.Fatalf("join meeting: %v", err)
	}
	receiver := dialTestSocket(t, socketURL)
	defer receiver.Close()
	writeTestMessage(t, receiver, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Receiver"})
	var receiverJoined Message
	readTestMessage(t, receiver, &receiverJoined)
	if receiverJoined.Type != TypeParticipant {
		t.Fatalf("receiver join response = %+v", receiverJoined)
	}
	hub.disconnect(&client{participant: announced, participantID: announced.ID, announced: true})
	var left Message
	for {
		readTestMessage(t, receiver, &left)
		if left.Type == TypeLeft {
			break
		}
	}
	if left.Participant == nil || left.Participant.ID != announced.ID {
		t.Fatalf("announced departure broadcast = %+v", left)
	}
}

func TestAddOrQueueCandidateCapsPendingQueue(t *testing.T) {
	t.Parallel()
	c := &client{}
	c.outbound = make(chan outFrame, outboundQueueSize)
	c.writerDone = make(chan struct{})
	peer := &restartSignalingPeer{}

	for i := 0; i < maxPendingCandidates; i++ {
		if err := addOrQueueCandidate(c, peer, Message{Version: ProtocolVersion, Type: TypeCandidate, Candidate: "candidate:queued"}); err != nil {
			t.Fatalf("queue candidate %d: %v", i, err)
		}
	}
	if err := addOrQueueCandidate(c, peer, Message{Version: ProtocolVersion, Type: TypeCandidate, Candidate: "candidate:overflow"}); err == nil {
		t.Fatal("candidate queue overflow was accepted")
	}
	if got := len(c.pendingCandidates); got != maxPendingCandidates {
		t.Fatalf("pending candidates = %d, want %d", got, maxPendingCandidates)
	}
}

func TestAddOrQueueCandidateCapsTrickledCandidatesPerICEGeneration(t *testing.T) {
	t.Parallel()
	// The restart offer is only queued: no writer drains the connection, so
	// it needs no socket behind it.
	c := &client{conn: &websocket.Conn{}, negotiationReady: true}
	c.outbound = make(chan outFrame, outboundQueueSize)
	c.writerDone = make(chan struct{})
	peer := &restartSignalingPeer{}
	trickle := func(candidate string) error {
		return addOrQueueCandidate(c, peer, Message{Version: ProtocolVersion, Type: TypeCandidate,
			Candidate: candidate, SDPMid: stringPointer("0"), SDPMLineIndex: uint16Pointer(0)})
	}
	fill := func(generation string, count int) {
		t.Helper()
		for i := 0; i < count; i++ {
			if err := trickle(fmt.Sprintf("candidate:%s-%d", generation, i)); err != nil {
				t.Fatalf("%s candidate %d: %v", generation, i, err)
			}
		}
		if err := trickle("candidate:" + generation + "-overflow"); !errors.Is(err, errTooManyRemoteCandidates) {
			t.Fatalf("%s candidate past the limit: error = %v, want %v", generation, err, errTooManyRemoteCandidates)
		}
	}

	if err := applyRemoteAnswer(c, peer, "v=0\r\na=ice-ufrag:first\r\n"); err != nil {
		t.Fatalf("apply first answer: %v", err)
	}
	fill("first", maxRemoteCandidatesPerGeneration)
	if got := len(peer.candidates); got != maxRemoteCandidatesPerGeneration {
		t.Fatalf("applied candidates = %d, want %d", got, maxRemoteCandidatesPerGeneration)
	}
	// End-of-candidates carries no address and must still reach the peer.
	if err := trickle(""); err != nil {
		t.Fatalf("end-of-candidates past the limit: %v", err)
	}

	// A renegotiation keeps the ICE credentials and so the generation.
	if err := applyRemoteAnswer(c, peer, "v=0\r\na=ice-ufrag:first\r\n"); err != nil {
		t.Fatalf("apply renegotiation answer: %v", err)
	}
	if err := trickle("candidate:renegotiated"); !errors.Is(err, errTooManyRemoteCandidates) {
		t.Fatalf("candidate after a renegotiation: error = %v, want the limit kept", err)
	}

	// A remote description with new credentials (a browser-initiated
	// restart offer goes through the same note) starts a new generation.
	if err := applyRemoteAnswer(c, peer, "v=0\r\na=ice-ufrag:second\r\n"); err != nil {
		t.Fatalf("apply restarted answer: %v", err)
	}
	fill("second", maxRemoteCandidatesPerGeneration)

	// A server ICE restart offer starts the next generation even before its
	// answer (the local restart drops the agent's remote candidates);
	// candidates wait in the pending queue until then.
	if err := sendOfferWithPeer(c, peer, true); err != nil {
		t.Fatalf("send ICE restart offer: %v", err)
	}
	if c.remoteCandidates != 0 {
		t.Fatalf("candidate count after a restart offer = %d, want 0", c.remoteCandidates)
	}
	if err := trickle("candidate:third-queued"); err != nil {
		t.Fatalf("queue restart candidate: %v", err)
	}
	c.offerInFlight = false
	if err := applyRemoteAnswer(c, peer, "v=0\r\na=ice-ufrag:third\r\n"); err != nil {
		t.Fatalf("apply restart answer: %v", err)
	}
	// The queued "third-queued" candidate was applied with the answer and
	// counts toward this generation, so only the remaining budget is filled.
	fill("third", maxRemoteCandidatesPerGeneration-1)
}

func TestSDPICEUfrag(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ sdp, want string }{
		"session level":     {sdp: "v=0\r\no=- 1 2 IN IP4 0.0.0.0\r\na=ice-ufrag:abcd\r\na=ice-pwd:x\r\n", want: "abcd"},
		"first media":       {sdp: "v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=ice-ufrag:one\r\nm=video 9 UDP/TLS/RTP/SAVPF 96\r\na=ice-ufrag:two\r\n", want: "one"},
		"bare newlines":     {sdp: "v=0\na=ice-ufrag:lf\n", want: "lf"},
		"last line":         {sdp: "v=0\r\na=ice-ufrag:end", want: "end"},
		"missing":           {sdp: "v=0\r\na=ice-pwd:x\r\n", want: ""},
		"not at line start": {sdp: "v=0\r\na=x-note:a=ice-ufrag:fake\r\n", want: ""},
	} {
		if got := sdpICEUfrag(test.sdp); got != test.want {
			t.Errorf("%s: sdpICEUfrag = %q, want %q", name, got, test.want)
		}
	}
}

func TestICEFailureTeardownClosesConnectionAndCanBeCancelled(t *testing.T) {
	oldDelay := iceFailureTeardownDelay
	iceFailureTeardownDelay = 20 * time.Millisecond
	t.Cleanup(func() { iceFailureTeardownDelay = oldDelay })

	hub := NewHub(meeting.New(2), config.NewStore(config.Config{}), slog.Default())

	serverConnections := make(chan *websocket.Conn, 2)
	websocketServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnections <- conn
	}))
	defer websocketServer.Close()
	dial := func(t *testing.T) (*websocket.Conn, *websocket.Conn) {
		t.Helper()
		browserConn, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
		if err != nil {
			t.Fatalf("dial websocket test peer: %v", err)
		}
		t.Cleanup(func() { _ = browserConn.Close() })
		return browserConn, <-serverConnections
	}

	// A cancelled teardown must leave the connection open.
	cancelBrowser, cancelServer := dial(t)
	c := &client{conn: cancelServer, finished: make(chan struct{})}
	hub.scheduleICEFailureTeardown(c, teardownReasonICEFailed)
	hub.cancelICEFailureTeardown(c)
	if err := cancelBrowser.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	if _, _, err := cancelBrowser.ReadMessage(); err == nil {
		t.Fatal("cancelled ICE failure teardown still closed the connection")
	}

	// An armed teardown closes the connection after the grace period. Each
	// scenario uses a fresh connection because a timed-out read leaves a
	// Gorilla connection in a broken state.
	fireBrowser, fireServer := dial(t)
	hub.scheduleICEFailureTeardown(&client{conn: fireServer, finished: make(chan struct{})}, teardownReasonICEFailed)
	if err := fireBrowser.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	// The teardown closes the raw connection without a close frame, so any
	// non-timeout read error proves the connection was torn down.
	for {
		if _, _, err := fireBrowser.ReadMessage(); err != nil {
			if strings.Contains(err.Error(), "timeout") {
				t.Fatal("ICE failure teardown did not close the connection")
			}
			break
		}
	}
}

func TestHubScreenShareStateCorrectedAfterActiveTakeover(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr:          ":8080",
		MaxParticipants:   4,
		EnableScreenShare: true,
	}
	hub := NewHub(meeting.New(4), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()
	socketURL := "ws" + server.URL[len("http"):]

	first := dialTestSocket(t, socketURL)
	defer first.Close()
	writeTestMessage(t, first, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var firstJoined Message
	readTestMessage(t, first, &firstJoined)
	token := firstJoined.ReconnectToken
	if token == "" {
		t.Fatal("join response did not include a reconnect token")
	}

	screenShareActive := true
	writeTestMessage(t, first, Message{
		Version: ProtocolVersion, Type: TypeScreenShare,
		ParticipantID: firstJoined.Participant.ID, ScreenShareActive: &screenShareActive,
	})
	var shareState Message
	readTestMessage(t, first, &shareState)
	if shareState.Type != TypeScreenState || shareState.ScreenShareActive == nil || !*shareState.ScreenShareActive {
		t.Fatalf("screen share start state = %+v", shareState)
	}

	// A second connection reclaims the still-connected participant. The
	// superseded connection's cleanup releases the screen share before the
	// resumed client can receive broadcasts, so the join path must send the
	// (now inactive) state explicitly.
	second := dialTestSocket(t, socketURL)
	defer second.Close()
	writeTestMessage(t, second, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan", ReconnectToken: token,
	})
	var resumed Message
	readTestMessage(t, second, &resumed)
	if resumed.Type != TypeParticipant || resumed.Participant == nil || resumed.Participant.ID != firstJoined.Participant.ID {
		t.Fatalf("resumed join response = %+v", resumed)
	}
	var corrected Message
	readTestMessage(t, second, &corrected)
	if corrected.Type != TypeScreenState || corrected.ScreenShareActive == nil || *corrected.ScreenShareActive {
		t.Fatalf("resumed client screen share state = %+v, want inactive correction", corrected)
	}
}

func TestApplyPendingCandidatesRequeuesRemainderOnError(t *testing.T) {
	t.Parallel()
	c := &client{}
	c.outbound = make(chan outFrame, outboundQueueSize)
	c.writerDone = make(chan struct{})
	peer := &restartSignalingPeer{}

	first := queuedICECandidate{candidate: "candidate:first"}
	broken := queuedICECandidate{candidate: "candidate:broken"}
	third := queuedICECandidate{candidate: "candidate:third"}
	c.pendingCandidates = []queuedICECandidate{first, broken, third}
	peer.remoteAnswer = "restart answer"

	peer.failCandidates = map[string]bool{"candidate:broken": true}
	err := applyPendingCandidates(c, peer)
	if err == nil {
		t.Fatal("the failing candidate error was not surfaced")
	}
	if len(peer.candidates) != 1 || peer.candidates[0] != first.candidate {
		t.Fatalf("applied candidates = %v, want only the first", peer.candidates)
	}
	if len(c.pendingCandidates) != 1 || c.pendingCandidates[0].candidate != third.candidate {
		t.Fatalf("queued candidates = %v, want the third preserved for retry", c.pendingCandidates)
	}
}

// seedPublicationFor installs a minimal fixture publication for a participant
// so teardown behavior is observable without a live media path.
func seedPublicationFor(t *testing.T, hub *Hub, participantID string) {
	t.Helper()
	hub.router.AddPublicationFixture(participantID, media.SourceRoleCamera)
}

func publicationRegistered(hub *Hub, participantID string) bool {
	return hub.router.HasPublication(participantID, media.SourceRoleCamera)
}

func waitForHubCondition(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s within 2s", description)
}

func TestDisconnectWithinGraceKeepsPublicationsRegistered(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 4, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: 30 * time.Second,
	}
	hub := NewHub(meeting.New(4), config.NewStore(cfg), slog.Default())
	defer hub.Close()
	server := httptest.NewServer(hub)
	defer server.Close()

	conn := dialTestSocket(t, "ws"+server.URL[len("http"):])
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, conn, &joined)
	if joined.Type != TypeParticipant || joined.Participant == nil {
		t.Fatalf("join response = %+v", joined)
	}
	participantID := joined.Participant.ID
	seedPublicationFor(t, hub, participantID)

	// An abrupt socket drop inside the grace window must keep the
	// participant's publications registered so the resume can re-bind its
	// streams without an unsubscribe/republish renegotiation cycle.
	conn.Close()
	waitForHubCondition(t, "disconnect did not enter the reconnect grace window", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.pending) == 1
	})
	if !publicationRegistered(hub, participantID) {
		t.Fatal("publications were torn down during the reconnect grace window")
	}
	if hub.ActiveParticipants() != 1 {
		t.Fatalf("meeting participants during grace = %d, want the slot kept", hub.ActiveParticipants())
	}

	// The resumed connection reclaims the slot and (with the publication
	// swap) re-binds the streams without renegotiation.
	resumed := dialTestSocket(t, "ws"+server.URL[len("http"):])
	defer resumed.Close()
	writeTestMessage(t, resumed, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan", ReconnectToken: joined.ReconnectToken,
	})
	var resumedResponse Message
	readTestMessage(t, resumed, &resumedResponse)
	if resumedResponse.Type != TypeParticipant || resumedResponse.Participant == nil ||
		resumedResponse.Participant.ID != participantID {
		t.Fatalf("resume response = %+v, want the same participant identity", resumedResponse)
	}
	if !publicationRegistered(hub, participantID) {
		t.Fatal("resume tore down the publications that the swap was going to re-bind")
	}
}

func TestGraceExpiryTearsDownDeferredMedia(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 4, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: 150 * time.Millisecond,
	}
	hub := NewHub(meeting.New(4), config.NewStore(cfg), slog.Default())
	defer hub.Close()
	server := httptest.NewServer(hub)
	defer server.Close()

	conn := dialTestSocket(t, "ws"+server.URL[len("http"):])
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, conn, &joined)
	participantID := joined.Participant.ID
	seedPublicationFor(t, hub, participantID)

	conn.Close()
	waitForHubCondition(t, "disconnect did not enter the reconnect grace window", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.pending) == 1
	})
	waitForHubCondition(t, "grace expiry did not tear down the deferred media and slot", func() bool {
		return !publicationRegistered(hub, participantID) && hub.ActiveParticipants() == 0
	})
}

func TestIntentionalLeaveTearsDownMediaImmediately(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 4, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: 30 * time.Second,
	}
	hub := NewHub(meeting.New(4), config.NewStore(cfg), slog.Default())
	defer hub.Close()
	server := httptest.NewServer(hub)
	defer server.Close()

	conn := dialTestSocket(t, "ws"+server.URL[len("http"):])
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, conn, &joined)
	participantID := joined.Participant.ID
	seedPublicationFor(t, hub, participantID)

	writeTestMessage(t, conn, Message{
		Version: ProtocolVersion, Type: TypeLeave, ParticipantID: participantID,
	})
	waitForHubCondition(t, "intentional leave did not tear down media and the slot immediately", func() bool {
		return !publicationRegistered(hub, participantID) && hub.ActiveParticipants() == 0
	})
}

func TestHubCloseTearsDownGraceWindowMedia(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 4, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: 30 * time.Second,
	}
	hub := NewHub(meeting.New(4), config.NewStore(cfg), slog.Default())
	server := httptest.NewServer(hub)
	defer server.Close()

	conn := dialTestSocket(t, "ws"+server.URL[len("http"):])
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, conn, &joined)
	participantID := joined.Participant.ID
	seedPublicationFor(t, hub, participantID)

	// Drop into the reconnect grace window, then shut the hub down: the
	// deferred media (peer connection, publications, forward goroutines)
	// must be released by Close, not outlive it.
	conn.Close()
	waitForHubCondition(t, "disconnect did not enter the reconnect grace window", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.pending) == 1
	})

	hub.Close()

	if publicationRegistered(hub, participantID) {
		t.Fatal("hub shutdown left grace-window media registered")
	}
	if hub.ActiveParticipants() != 0 {
		t.Fatalf("hub shutdown left %d meeting slot(s) reserved", hub.ActiveParticipants())
	}
}

// buildGraceState constructs the post-disconnect state directly: a meeting
// slot held by a pending reconnect whose media was deferred, so a test can
// drive a resume against it without replaying the socket drop.
func buildGraceState(t *testing.T, hub *Hub, name string) (meeting.Participant, string) {
	t.Helper()
	participant, err := hub.Meeting.Join(name)
	if err != nil {
		t.Fatalf("meeting join: %v", err)
	}
	token := "token-" + name
	client := &client{
		participant: participant, participantID: participant.ID, reconnectToken: token,
		finished: make(chan struct{}),
	}
	close(client.finished) // the disconnect that created the pending entry has completed
	hub.mu.Lock()
	hub.activeTokens[token] = client
	hub.pending[token] = &pendingReconnect{participant: participant, token: token, client: client}
	hub.mu.Unlock()
	hub.router.AddPublicationFixture(participant.ID, media.SourceRoleCamera)
	return participant, token
}

func TestWebRTCInitFailureAfterReclaimReleasesSlotImmediately(t *testing.T) {
	t.Parallel()
	// An invalid ICE transport policy makes every peer-connection creation
	// fail, deterministically exercising the failed-resume path.
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 4, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout:   30 * time.Second,
		ICETransportPolicy: "bogus",
	}
	hub := NewHub(meeting.New(4), config.NewStore(cfg), slog.Default())
	defer hub.Close()
	server := httptest.NewServer(hub)
	defer server.Close()

	participant, token := buildGraceState(t, hub, "Ashkan")

	resumed := dialTestSocket(t, "ws"+server.URL[len("http"):])
	defer resumed.Close()
	writeTestMessage(t, resumed, Message{
		Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan", ReconnectToken: token,
	})
	var resumeResponse Message
	readTestMessage(t, resumed, &resumeResponse)
	if resumeResponse.Type != TypeError || resumeResponse.Error != "unable to initialize WebRTC" {
		t.Fatalf("resume response = %+v, want the WebRTC failure", resumeResponse)
	}

	waitForHubCondition(t, "failed resume did not release the reclaimed slot", func() bool {
		return hub.ActiveParticipants() == 0 && len(hub.pending) == 0
	})
	if hub.router.HasPublication(participant.ID, media.SourceRoleCamera) {
		t.Fatal("the grace-window publication outlived the failed resume")
	}
}

func TestAdmissionFailureAfterReclaimReleasesSlotImmediately(t *testing.T) {
	t.Parallel()
	hub := NewHub(meeting.New(4), config.NewStore(config.Config{
		MaxParticipants: 4, ReconnectTimeout: 30 * time.Second,
	}), slog.Default())
	defer hub.Close()

	participant, token := buildGraceState(t, hub, "Ashkan")

	// A resumed client whose admission deadline expires after reclaim: the
	// join flow drops the resume intent (c.resumed = false), and the ensuing
	// disconnect must release the slot and media immediately.
	resumed := &client{
		outbound:   make(chan outFrame, outboundQueueSize),
		writerDone: make(chan struct{}),
		finished:   make(chan struct{}),
	}
	if _, resumedOK, _ := hub.reclaim(resumed, token); !resumedOK {
		t.Fatal("reclaim rejected a valid grace-window token")
	}
	hub.expireAdmission(resumed)
	if err := hub.admit(resumed, participant, Message{Version: ProtocolVersion, Type: TypeParticipant}, false); err == nil {
		t.Fatal("admission succeeded past its deadline")
	}
	resumed.resumed = false

	hub.disconnect(resumed)

	waitForHubCondition(t, "failed admission did not release the reclaimed slot", func() bool {
		return hub.ActiveParticipants() == 0 && len(hub.pending) == 0
	})
	if hub.router.HasPublication(participant.ID, media.SourceRoleCamera) {
		t.Fatal("the grace-window publication outlived the failed admission")
	}
}

func TestChatHistoryReArmSurvivesRoomRefill(t *testing.T) {
	oldExpiry := chatHistoryExpiry
	// The expiry is wide so the refill below always lands before the first
	// timer fires, even on a slow CI runner.
	chatHistoryExpiry = 300 * time.Millisecond
	t.Cleanup(func() { chatHistoryExpiry = oldExpiry })

	hub := NewHub(meeting.New(4), config.NewStore(config.Config{RetainChatHistory: true}), slog.Default())
	defer hub.Close()

	hub.recordChatMessage("default", ChatHistoryEntry{ID: "m1", Text: "kept"})
	hub.scheduleChatHistoryExpiry("default")

	// The room refills before the first expiry fires; the re-armed timer
	// must not delete the history while the room is occupied.
	if _, err := hub.Meeting.Join("Late"); err != nil {
		t.Fatalf("refill join: %v", err)
	}
	// Long enough for the first expiry to fire and re-arm at least once.
	time.Sleep(700 * time.Millisecond)

	hub.mu.RLock()
	history := hub.chatHistory["default"]
	hub.mu.RUnlock()
	if history == nil || len(history.messages) != 1 {
		t.Fatalf("re-armed expiry deleted history while the room was occupied: %+v", history)
	}

	// Once the room empties again, the re-armed timer cleans up.
	hub.mu.Lock()
	participants := hub.Meeting.List()
	hub.mu.Unlock()
	for _, participant := range participants {
		_ = hub.Meeting.Leave(participant.ID)
	}
	waitForHubCondition(t, "re-armed expiry did not clean the emptied room's history", func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return hub.chatHistory["default"] == nil
	})
}

// A pure relay rotation loses no media, so its answer must not force
// keyframes; every other restart, and a rotation merged with queued
// renegotiation, still must.
func TestRotationRestartSkipsKeyFramesUnlessOtherNegotiationIsInvolved(t *testing.T) {
	t.Parallel()
	type step struct {
		name                 string
		before               func(c *client)
		completedICERestart  bool
		pendingICERestart    bool
		wantRotationOnly     bool
		wantFlagAfterSettled bool
	}
	steps := []step{
		{name: "ordinary renegotiation answer", completedICERestart: false, wantRotationOnly: false},
		{name: "pure rotation restart", completedICERestart: true, wantRotationOnly: true},
		{name: "recovery or switch restart",
			before:              func(c *client) { c.noteOfferNeedsKeyFramesLocked() },
			completedICERestart: true, wantRotationOnly: false},
		{name: "the flag does not leak into the next rotation", completedICERestart: true, wantRotationOnly: true},
		{name: "rotation in flight with a recovery restart queued behind it",
			before:              func(c *client) { c.noteOfferNeedsKeyFramesLocked() },
			completedICERestart: true, pendingICERestart: true,
			wantRotationOnly: false, wantFlagAfterSettled: true},
		{name: "the queued recovery restart then keeps its keyframes",
			completedICERestart: true, wantRotationOnly: false},
	}
	c := &client{}
	for _, s := range steps {
		if s.before != nil {
			s.before(c)
		}
		if got := c.settleRestartKeyFramesLocked(s.completedICERestart, s.pendingICERestart); got != s.wantRotationOnly {
			t.Fatalf("%s: rotationOnly = %t, want %t", s.name, got, s.wantRotationOnly)
		}
		if c.restartKeyFrameWanted != s.wantFlagAfterSettled {
			t.Fatalf("%s: flag after settle = %t, want %t", s.name, c.restartKeyFrameWanted, s.wantFlagAfterSettled)
		}
	}
}

// A renegotiation queued behind an in-flight offer can be merged into a
// restart offer; that merged offer must keep its keyframe requests.
func TestQueuedRenegotiationMarksMergedRestartForKeyFrames(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name       string
		iceRestart bool
		want       bool
	}{
		{name: "queued renegotiation", iceRestart: false, want: true},
		{name: "queued rotation restart", iceRestart: true, want: false},
	} {
		c := &client{negotiationReady: true, offerInFlight: true}
		if err := sendOfferWithPeer(c, nil, tt.iceRestart); err != nil {
			t.Fatalf("%s: sendOfferWithPeer: %v", tt.name, err)
		}
		if !c.pendingOffer || c.restartKeyFrameWanted != tt.want {
			t.Fatalf("%s: pendingOffer=%t restartKeyFrameWanted=%t, want pending and %t",
				tt.name, c.pendingOffer, c.restartKeyFrameWanted, tt.want)
		}
	}
}
