package signaling

import (
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"SlowMeet/internal/webrtc"
)

func TestICEPathLogLevel(t *testing.T) {
	direct := webrtc.ICEPath{LocalType: "host", RemoteType: "srflx", Protocol: "udp", Family: "ipv4"}
	relay := webrtc.ICEPath{LocalType: "host", RemoteType: "relay", Protocol: "udp", Family: "ipv4"}
	relayPrflx := webrtc.ICEPath{LocalType: "host", RemoteType: "prflx", Protocol: "udp", Family: "ipv4"}
	type selection struct {
		path          webrtc.ICEPath
		afterRotation bool
		want          slog.Level
	}
	for _, test := range []struct {
		name       string
		selections []selection
	}{
		{
			name: "first path and each change are info",
			selections: []selection{
				{path: direct, want: slog.LevelInfo},
				{path: relay, want: slog.LevelInfo},
				{path: direct, want: slog.LevelInfo},
			},
		},
		{
			name: "a restart onto the same kind of path is debug",
			selections: []selection{
				{path: direct, want: slog.LevelInfo},
				{path: direct, want: slog.LevelDebug},
			},
		},
		{
			name: "rotations are debug even when the kind differs",
			selections: []selection{
				{path: relay, want: slog.LevelInfo},
				{path: relay, afterRotation: true, want: slog.LevelDebug},
				{path: relayPrflx, afterRotation: true, want: slog.LevelDebug},
				{path: relay, afterRotation: true, want: slog.LevelDebug},
			},
		},
		{
			// The info log shows relay last, so the first unplanned
			// selection of another kind must reach it.
			name: "a change hidden by a rotation is info when it next appears",
			selections: []selection{
				{path: relay, want: slog.LevelInfo},
				{path: relayPrflx, afterRotation: true, want: slog.LevelDebug},
				{path: relayPrflx, want: slog.LevelInfo},
			},
		},
		{
			name: "a first selection after a rotation is debug and the next is info",
			selections: []selection{
				{path: relay, afterRotation: true, want: slog.LevelDebug},
				{path: relay, want: slog.LevelInfo},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var log icePathLog
			for i, s := range test.selections {
				if got := log.level(s.path, s.afterRotation); got != s.want {
					t.Fatalf("selection %d (%+v, rotation %t) logged at %s, want %s", i, s.path, s.afterRotation, got, s.want)
				}
			}
		})
	}
}

// pathRecords returns the webrtc_path records logged so far.
func (b *pionLogBuffer) pathRecords() []map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	var records []map[string]any
	for _, line := range strings.Split(b.buf.String(), "\n") {
		var record map[string]any
		if json.Unmarshal([]byte(line), &record) == nil && record["msg"] == "webrtc_path" {
			records = append(records, record)
		}
	}
	return records
}

func (b *pionLogBuffer) awaitPathRecords(t *testing.T, count int, why string) []map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if records := b.pathRecords(); len(records) >= count {
			return records
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d webrtc_path records after %s, want %d: %v", len(b.pathRecords()), why, count, b.pathRecords())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The hub logs the selected path of each participant's connection: at info
// when the browser first connects, and at debug for the new pair a relay
// rotation selects, which every few seconds would otherwise flood the info
// log.
func TestHubLogsSelectedICEPath(t *testing.T) {
	output := &pionLogBuffer{}
	_, socketURL := newFourSeatHub(t, 5*time.Second, func(hub *Hub) {
		hub.Logger = slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	browser := joinDTLSTestBrowser(t, socketURL, nil)
	waitForPeerConnected(t, browser.peer)

	first := output.awaitPathRecords(t, 1, "the browser connected")[0]
	for key, want := range map[string]any{
		"level": "INFO", "local_type": "host", "protocol": "udp", "relayed": false,
	} {
		if first[key] != want {
			t.Fatalf("first webrtc_path %s = %v, want %v: %v", key, first[key], want, first)
		}
	}
	if id, _ := first["participant_id"].(string); id == "" {
		t.Fatalf("first webrtc_path has no participant_id: %v", first)
	}
	// The browser's checks can reach the hub before the pair with its
	// signaled candidate is formed, so its address may be learned as prflx.
	if remote := first["remote_type"]; remote != "host" && remote != "prflx" {
		t.Fatalf("first webrtc_path remote_type = %v: %v", remote, first)
	}
	if family := first["family"]; family != "ipv4" && family != "ipv6" {
		t.Fatalf("first webrtc_path family = %v: %v", family, first)
	}

	before := len(output.pathRecords())
	if err := browser.send(Message{Version: ProtocolVersion, Type: TypeICERestart, Reason: ICERestartReasonRotate}); err != nil {
		t.Fatalf("request rotation: %v", err)
	}
	// The rotation's line is not necessarily the first one after before: a
	// prflx in the first pair is replaced by the signaled candidate once it
	// is added (RFC 8838, section 11.4; the forked agent's
	// replaceRemoteInPairs), and that line, at info for the changed remote
	// type, can come at any time, before or after the rotation's. So any
	// debug line after before will do: the first selection was at info, and
	// a replacement is at debug only when it lands after the rotation
	// request and so is logged as the rotation's selection.
	deadline := time.Now().Add(10 * time.Second)
	for {
		records := output.pathRecords()
		for _, record := range records[before:] {
			if record["level"] == "DEBUG" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no webrtc_path at DEBUG after the rotation: %v", records[before:])
		}
		time.Sleep(10 * time.Millisecond)
	}
}
