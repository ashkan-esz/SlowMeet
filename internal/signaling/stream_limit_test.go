package signaling

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SlowMeet/internal/config"
	"SlowMeet/internal/meeting"

	"github.com/gorilla/websocket"
)

// A participant over the peer's stream limit has its peer closed by the
// webrtc package; the hub must say why in the log and disconnect it, so the
// usual teardown lets the peer go and the library's state with it.
func TestStreamLimitLogsAndDisconnects(t *testing.T) {
	var log strings.Builder
	hub := NewHub(meeting.New(2), config.NewStore(config.Config{}),
		slog.New(slog.NewTextHandler(&log, nil)))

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
	browser, _, err := websocket.DefaultDialer.Dial("ws"+websocketServer.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial websocket test peer: %v", err)
	}
	defer browser.Close()
	c := &client{conn: <-serverConnections, finished: make(chan struct{})}

	hub.streamLimitReached(c, "p1")("rtp", 257)

	logged := log.String()
	for _, want := range []string{"webrtc_stream_limit", "participant_id=p1", "kind=rtp", "streams=257"} {
		if !strings.Contains(logged, want) {
			t.Fatalf("log %q lacks %q", logged, want)
		}
	}
	if err := browser.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	if _, _, err := browser.ReadMessage(); err == nil || strings.Contains(err.Error(), "timeout") {
		t.Fatalf("connection still open after the stream limit: %v", err)
	}
}
