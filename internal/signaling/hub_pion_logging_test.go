package signaling

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"

	pion "github.com/pion/webrtc/v4"
)

// pionLogBuffer collects the hub's JSON log lines, written from pion's
// goroutines as well as the hub's.
type pionLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *pionLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// libraryRecord returns the first pion record whose message starts with
// prefix, if one was logged.
func (b *pionLogBuffer) libraryRecord(prefix string) (map[string]any, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, line := range strings.Split(b.buf.String(), "\n") {
		var record map[string]any
		if json.Unmarshal([]byte(line), &record) != nil {
			continue
		}
		message, _ := record["message"].(string)
		if record["msg"] == "webrtc_library" && strings.HasPrefix(message, prefix) {
			return record, true
		}
	}
	return nil, false
}

// TestJoinLogsPionWarningsWithParticipantID joins with an ICE port range of
// one port that is already taken. pion/ice reports that only as a warning,
// which the hub's log must carry with the participant it concerns.
func TestJoinLogsPionWarningsWithParticipantID(t *testing.T) {
	occupied, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("occupy a port: %v", err)
	}
	defer occupied.Close()
	port := occupied.LocalAddr().(*net.UDPAddr).Port

	cfg := config.Config{
		HTTPAddr: ":8080", MaxParticipants: 4, DefaultVideoQuality: "low",
		DefaultVideoFPS: 15, MaxVideoFPS: 30, DefaultAudioBitrate: 32000,
		MaxVideoBitrate: 500000, MaxAudioBitrate: 64000,
		ICEUDPPortMin: port, ICEUDPPortMax: port, ICEIPv4Only: true, ICEPublicIP: "127.0.0.1",
	}
	output := &pionLogBuffer{}
	logger := slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: slog.LevelInfo}))
	hub := NewHub(meeting.New(4), config.NewStore(cfg), logger)
	server := httptest.NewServer(hub)
	t.Cleanup(func() {
		hub.Close()
		server.Close()
	})

	participant := joinTestParticipant(t, "ws"+server.URL[len("http"):], "Ada", "")
	// The SFU's peer gathers once it answers the browser's first offer.
	browser, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("create browser peer: %v", err)
	}
	defer browser.Close()
	if _, err := browser.AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
		t.Fatalf("add audio transceiver: %v", err)
	}
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := participant.conn.WriteJSON(Message{Version: ProtocolVersion, Type: TypeOffer, SDP: offer.SDP}); err != nil {
		t.Fatalf("send offer: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if record, ok := output.libraryRecord("Failed to listen"); ok {
			if record["participant_id"] != participant.id {
				t.Fatalf("participant_id = %v, want %s: %v", record["participant_id"], participant.id, record)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no pion warning about the taken ICE port in the hub's log")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
