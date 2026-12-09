package webrtc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/logging"
	pion "github.com/pion/webrtc/v4"
)

// lockedBuffer collects log output written from pion's goroutines.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// records decodes the JSON lines written so far.
func (b *lockedBuffer) records(t *testing.T) []map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		if line == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

// newTestPionFactory returns a factory logging JSON at level into the
// returned buffer, with a clock the test moves.
func newTestPionFactory(level slog.Level) (*pionLoggerFactory, *lockedBuffer, *time.Time) {
	output := &lockedBuffer{}
	logger := slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: level}))
	factory := newPionLoggerFactory(logger.With("participant_id", "p1"))
	now := time.Unix(1000, 0)
	factory.now = func() time.Time { return now }
	return factory, output, &now
}

func TestPionLoggerMapsLevels(t *testing.T) {
	tests := []struct {
		name      string
		handler   slog.Level
		log       func(logging.LeveledLogger)
		wantLevel string // empty: nothing is logged
		wantPion  string
		wantMsg   string
	}{
		{"errorf is a warning", slog.LevelInfo,
			func(l logging.LeveledLogger) { l.Errorf("Incoming unhandled RTP ssrc(%d)", 7) },
			"WARN", "error", "Incoming unhandled RTP ssrc(7)"},
		{"error is a warning", slog.LevelInfo,
			func(l logging.LeveledLogger) { l.Error("plain error") }, "WARN", "error", "plain error"},
		{"warnf is a warning", slog.LevelInfo,
			func(l logging.LeveledLogger) { l.Warnf("Failed to listen %s %s", "udp4", "127.0.0.1") },
			"WARN", "warn", "Failed to listen udp4 127.0.0.1"},
		{"warn is a warning", slog.LevelInfo,
			func(l logging.LeveledLogger) { l.Warn("plain warning") }, "WARN", "warn", "plain warning"},
		{"infof is debug", slog.LevelDebug,
			func(l logging.LeveledLogger) { l.Infof("ICE connection state changed: %s", "checking") },
			"DEBUG", "info", "ICE connection state changed: checking"},
		{"debug is debug", slog.LevelDebug,
			func(l logging.LeveledLogger) { l.Debug("plain debug") }, "DEBUG", "debug", "plain debug"},
		{"info hidden at info level", slog.LevelInfo,
			func(l logging.LeveledLogger) { l.Info("state change") }, "", "", ""},
		{"warning hidden at error level", slog.LevelError,
			func(l logging.LeveledLogger) { l.Warnf("Failed to listen %s", "udp4") }, "", "", ""},
		{"trace dropped", slog.LevelDebug - 4,
			func(l logging.LeveledLogger) { l.Tracef("packet %d", 1); l.Trace("packet") }, "", "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			factory, output, _ := newTestPionFactory(test.handler)
			test.log(factory.NewLogger("ice"))
			records := output.records(t)
			if test.wantLevel == "" {
				if len(records) != 0 {
					t.Fatalf("logged %v, want nothing", records)
				}
				return
			}
			if len(records) != 1 {
				t.Fatalf("logged %d records, want 1: %v", len(records), records)
			}
			record := records[0]
			want := map[string]any{
				"level": test.wantLevel, "msg": pionLibraryLogEvent, "participant_id": "p1",
				"scope": "ice", "pion_level": test.wantPion, "message": test.wantMsg,
			}
			for key, value := range want {
				if record[key] != value {
					t.Errorf("%s = %v, want %v (record %v)", key, record[key], value, record)
				}
			}
			if _, ok := record["suppressed"]; ok {
				t.Errorf("first record carries suppressed: %v", record)
			}
		})
	}
}

func TestPionLoggerRateLimitsRepeatedMessages(t *testing.T) {
	factory, output, now := newTestPionFactory(slog.LevelDebug)
	ice := factory.NewLogger("ice")
	pc := factory.NewLogger("pc")
	// A filtered candidate per trickle message, and a second logger instance
	// of the same scope (pion builds one per RTPReceiver): one gate.
	for i := 0; i < 50; i++ {
		ice.Warnf("Ignoring remote candidate filtered by remote IP policy: %s", fmt.Sprint(i))
		factory.NewLogger("ice").Warnf("Ignoring remote candidate filtered by remote IP policy: %s", "x")
	}
	// Another format, another scope: each has its own gate.
	ice.Warnf("Failed to listen %s %s", "udp4", "127.0.0.1")
	pc.Warnf("Ignoring remote candidate filtered by remote IP policy: %s", "y")
	if got := len(output.records(t)); got != 3 {
		t.Fatalf("logged %d warnings in the first window, want 3: %v", got, output.records(t))
	}

	*now = now.Add(pionWarningWindow - time.Millisecond)
	ice.Warnf("Ignoring remote candidate filtered by remote IP policy: %s", "late")
	if got := len(output.records(t)); got != 3 {
		t.Fatalf("a warning passed before its window ended: %v", output.records(t))
	}
	*now = now.Add(time.Millisecond)
	ice.Warnf("Ignoring remote candidate filtered by remote IP policy: %s", "next")
	records := output.records(t)
	if len(records) != 4 {
		t.Fatalf("logged %d records, want the warning of the next window: %v", len(records), records)
	}
	last := records[3]
	if last["message"] != "Ignoring remote candidate filtered by remote IP policy: next" {
		t.Fatalf("next window's record = %v", last)
	}
	if last["suppressed"] != float64(100) {
		t.Fatalf("suppressed = %v, want the 100 held back", last["suppressed"])
	}

	// Debug messages get a larger budget over a shorter window.
	for i := 0; i < 3*pionDebugPerWindow; i++ {
		ice.Debugf("Received STUN error response %d", i)
	}
	if got := len(output.records(t)) - 4; got != pionDebugPerWindow {
		t.Fatalf("logged %d debug records in one window, want %d", got, pionDebugPerWindow)
	}
}

func TestPionLoggerBoundsDistinctMessages(t *testing.T) {
	factory, output, _ := newTestPionFactory(slog.LevelDebug)
	logger := factory.NewLogger("ortc")
	// Messages logged without a format can embed values, so each is a new key.
	for i := 0; i < 4*pionLogKeysPerPeer; i++ {
		logger.Warn(fmt.Sprintf("error %d", i))
	}
	factory.mu.Lock()
	keys := len(factory.gates)
	factory.mu.Unlock()
	if keys > pionLogKeysPerPeer+1 {
		t.Fatalf("%d gates kept, want at most %d", keys, pionLogKeysPerPeer+1)
	}
	if got := len(output.records(t)); got > pionLogKeysPerPeer+1 {
		t.Fatalf("logged %d records past the bound", got)
	}
}

// countingStringer counts how often it is formatted.
type countingStringer struct{ calls *atomic.Int64 }

func (s countingStringer) String() string {
	s.calls.Add(1)
	return "candidate"
}

func TestPionLoggerDoesNotFormatSuppressedMessages(t *testing.T) {
	var calls atomic.Int64
	arg := countingStringer{calls: &calls}

	disabled, _, _ := newTestPionFactory(slog.LevelError)
	disabledLogger := disabled.NewLogger("ice")
	for i := 0; i < 10; i++ {
		disabledLogger.Warnf("Ignoring remote candidate %s", arg)
		disabledLogger.Debugf("Ignore duplicate candidate: %s", arg)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("disabled levels formatted %d messages", got)
	}

	gated, _, _ := newTestPionFactory(slog.LevelInfo)
	gatedLogger := gated.NewLogger("ice")
	for i := 0; i < 10; i++ {
		gatedLogger.Warnf("Ignoring remote candidate %s", arg)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("formatted %d of 10 warnings, want only the one logged", got)
	}
}

// TestPeerLogsICEPortExhaustionWithParticipant builds a peer whose ICE port
// range is a single port already in use. pion/ice reports that only with a
// warning (the forked gather.go:480), which pion's default logger factory
// drops; the participant's logger must get it.
func TestPeerLogsICEPortExhaustionWithParticipant(t *testing.T) {
	occupied, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("occupy a port: %v", err)
	}
	defer occupied.Close()
	port := occupied.LocalAddr().(*net.UDPAddr).Port

	output := &lockedBuffer{}
	logger := slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: slog.LevelInfo}))
	peer, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		nil, nil, "", "", port, port, true, "all", "127.0.0.1",
		logger.With("participant_id", "participant-7"),
	)
	if err != nil {
		t.Fatalf("create peer: %v", err)
	}
	defer peer.Close()
	if _, err := peer.Connection().AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
		t.Fatalf("add audio transceiver: %v", err)
	}
	gatheringComplete := pion.GatheringCompletePromise(peer.Connection())
	offer, err := peer.Connection().CreateOffer(nil)
	if err != nil {
		t.Fatalf("create offer: %v", err)
	}
	if err := peer.Connection().SetLocalDescription(offer); err != nil {
		t.Fatalf("set local offer: %v", err)
	}
	select {
	case <-gatheringComplete:
	case <-time.After(5 * time.Second):
		t.Fatal("ICE candidate gathering did not complete")
	}

	for _, record := range output.records(t) {
		message, _ := record["message"].(string)
		if record["msg"] == pionLibraryLogEvent && strings.HasPrefix(message, "Failed to listen") {
			if record["participant_id"] != "participant-7" || record["level"] != "WARN" {
				t.Fatalf("port exhaustion logged as %v", record)
			}
			return
		}
	}
	t.Fatalf("no port exhaustion warning logged; got %v", output.records(t))
}
