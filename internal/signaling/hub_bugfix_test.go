package signaling

import (
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
)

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
