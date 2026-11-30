package signaling

import (
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
)

func TestChatRateLimitErrorNamesFailedRequest(t *testing.T) {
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

	sender := dialTestSocket(t, socketURL)
	defer sender.Close()
	writeTestMessage(t, sender, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, sender, &joined)

	for range chatBurstLimit {
		writeTestMessage(t, sender, Message{
			Version: ProtocolVersion, Type: TypeChat,
			ParticipantID: joined.Participant.ID, ChatText: "burst",
		})
	}
	writeTestMessage(t, sender, Message{
		Version: ProtocolVersion, Type: TypeChat,
		ParticipantID: joined.Participant.ID, ChatText: "overflow",
	})

	// Only the rejection is sent to the sender; accepted chats go to other
	// members, of which there are none here. Skip any echoed chat frames.
	var rejection Message
	for {
		readTestMessage(t, sender, &rejection)
		if rejection.Type == TypeError {
			break
		}
	}
	if rejection.Error != "chat message rate limit exceeded" {
		t.Fatalf("flooded chat error = %q, want rate-limit message", rejection.Error)
	}
	if rejection.RequestType != TypeChat {
		t.Fatalf("request_type = %q, want %q", rejection.RequestType, TypeChat)
	}
	if rejection.Code != ErrorCodeChatRateLimited {
		t.Fatalf("code = %q, want %q", rejection.Code, ErrorCodeChatRateLimited)
	}
}

func TestForeignHandStateErrorNamesFailedRequest(t *testing.T) {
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

	conn := dialTestSocket(t, socketURL)
	defer conn.Close()
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	var joined Message
	readTestMessage(t, conn, &joined)

	raised := true
	writeTestMessage(t, conn, Message{
		Version: ProtocolVersion, Type: TypeHandState,
		ParticipantID: "not-my-participant", HandRaised: &raised,
	})

	// Read the raw frame to pin the wire name of the field, not just the Go tag.
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	_, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read error frame: %v", err)
	}
	var frame map[string]any
	if err := json.Unmarshal(payload, &frame); err != nil {
		t.Fatalf("decode error frame: %v", err)
	}
	if frame["type"] != TypeError {
		t.Fatalf("frame = %s, want error", payload)
	}
	if frame["request_type"] != "hand_state" {
		t.Fatalf("request_type = %v, want %q in %s", frame["request_type"], "hand_state", payload)
	}
	if frame["error"] != "participant_id does not belong to this connection" {
		t.Fatalf("error = %v, want foreign participant rejection", frame["error"])
	}
}
