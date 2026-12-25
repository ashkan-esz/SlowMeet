package signaling

import (
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"
)

func newDeadConnectionHub(t *testing.T) (*Hub, string) {
	t.Helper()
	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 3, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ReconnectTimeout: 5 * time.Second,
	}
	hub := NewHub(meeting.New(3), config.NewStore(cfg), slog.New(slog.DiscardHandler))
	server := httptest.NewServer(hub)
	t.Cleanup(server.Close)
	t.Cleanup(hub.Close)
	return hub, "ws" + server.URL[len("http"):]
}

// A join whose reply was lost with its connection is repeated on a new one:
// the page has no reconnect token, only the join_id it sent both times.
func TestHubJoinRetryTakesOverTheSessionOfTheLostReply(t *testing.T) {
	t.Parallel()
	joinID := strings.Repeat("a1", 16)
	for _, test := range []struct {
		name        string
		retryID     string
		closeFirst  bool
		sameSession bool
	}{
		{name: "connection still looks alive", retryID: joinID, sameSession: true},
		{name: "server already saw it close", retryID: joinID, closeFirst: true, sameSession: true},
		{name: "another page", retryID: strings.Repeat("b2", 16)},
		{name: "older page without join_id"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			hub, socketURL := newDeadConnectionHub(t)
			first := dialTestSocket(t, socketURL)
			defer first.Close()
			writeTestMessage(t, first, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan", JoinID: joinID})
			var joined Message
			readTestMessage(t, first, &joined)
			if joined.JoinID != "" {
				t.Fatal("join_id was sent back")
			}
			if test.closeFirst {
				first.Close()
				deadline := time.Now().Add(2 * time.Second)
				for {
					hub.mu.RLock()
					pending := len(hub.pending)
					hub.mu.RUnlock()
					if pending == 1 {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("the closed session was not held for a reconnect")
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
			for attempt := 1; attempt <= 2; attempt++ {
				retry := dialTestSocket(t, socketURL)
				defer retry.Close()
				writeTestMessage(t, retry, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan", JoinID: test.retryID})
				var rejoined Message
				readTestMessage(t, retry, &rejoined)
				if rejoined.Type != TypeParticipant {
					t.Fatalf("retry %d response = %+v", attempt, rejoined)
				}
				if same := rejoined.Participant.ID == joined.Participant.ID; same != test.sameSession {
					t.Fatalf("retry %d kept the session = %t, want %t", attempt, same, test.sameSession)
				}
				if !test.sameSession {
					return
				}
				if got := hub.ActiveParticipants(); got != 1 {
					t.Fatalf("participants after retry %d = %d, want 1", attempt, got)
				}
			}
		})
	}
}

func TestHubAnswersPing(t *testing.T) {
	t.Parallel()
	_, socketURL := newDeadConnectionHub(t)
	conn := dialTestSocket(t, socketURL)
	defer conn.Close()
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan"})
	writeTestMessage(t, conn, Message{Version: ProtocolVersion, Type: TypePing})
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var message Message
		if err := conn.ReadJSON(&message); err != nil {
			t.Fatalf("no pong: %v", err)
		}
		if message.Type == TypePong {
			return
		}
	}
}

func TestValidateRejectsGuessableJoinID(t *testing.T) {
	t.Parallel()
	for id, valid := range map[string]bool{
		"": true, "1": false, strings.Repeat("a", 31): false,
		strings.Repeat("a", 32): true, strings.Repeat("a", 129): false,
	} {
		err := Message{Version: ProtocolVersion, Type: TypeJoin, Name: "Ashkan", JoinID: id}.Validate()
		if (err == nil) != valid {
			t.Errorf("join_id of %d characters: error %v, want valid %t", len(id), err, valid)
		}
	}
}
