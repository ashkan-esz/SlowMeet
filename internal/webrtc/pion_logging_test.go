package webrtc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/pion/dtls/v3"
	"github.com/pion/dtls/v3/pkg/protocol"
	ice "github.com/pion/ice/v4"
	"github.com/pion/logging"
	pion "github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/rtcerr"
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
	// Every format is a new key; past the bound they share one gate.
	for i := 0; i < 4*pionLogKeysPerLevel; i++ {
		logger.Warnf(fmt.Sprintf("error %d", i))
	}
	factory.mu.Lock()
	keys := len(factory.gates)
	factory.mu.Unlock()
	if keys > pionLogKeysPerLevel+1 {
		t.Fatalf("%d gates kept, want at most %d", keys, pionLogKeysPerLevel+1)
	}
	if got := len(output.records(t)); got > pionLogKeysPerLevel+1 {
		t.Fatalf("logged %d records past the bound", got)
	}
}

// Debug messages with many formats must not use up the keys of warnings:
// past a shared bound, every new warning would share one gate, and all but
// the first in a minute would be lost.
func TestPionLoggerKeepsAKeyBudgetPerLevel(t *testing.T) {
	factory, output, _ := newTestPionFactory(slog.LevelDebug)
	logger := factory.NewLogger("ice")
	for i := 0; i < 2*pionLogKeysPerLevel; i++ {
		logger.Debugf(fmt.Sprintf("debug format %d", i))
	}
	before := len(output.records(t))
	logger.Warnf("Failed to listen %s %s", "udp4", "127.0.0.1")
	logger.Warnf("Ignoring remote candidate filtered by remote IP policy: %s", "x")
	records := output.records(t)
	if got := len(records) - before; got != 2 {
		t.Fatalf("logged %d of 2 distinct warnings after many debug formats: %v", got, records[before:])
	}
}

// pion logs some errors with their text as the message, without a format;
// an SRTP decrypt failure (srtp@v3.1.3 session.go:162) carries the packet's
// ssrc and index, so each packet's text differs. They must share a gate.
func TestPionLoggerKeysUnformattedMessagesByTheirStart(t *testing.T) {
	factory, output, _ := newTestPionFactory(slog.LevelDebug)
	logger := factory.NewLogger("srtp")
	for i := 0; i < 5*pionDebugPerWindow; i++ {
		logger.Info(fmt.Sprintf("srtp ssrc=%d index=%d: duplicated packet", 1000+i, 70000+i))
	}
	if got := len(output.records(t)); got != pionDebugPerWindow {
		t.Fatalf("logged %d per-packet debug records in one window, want %d", got, pionDebugPerWindow)
	}
	// Messages that differ before their first digit keep gates of their own.
	logger.Info("srtp: failed to verify auth tag")
	if got := len(output.records(t)); got != pionDebugPerWindow+1 {
		t.Fatalf("another message shared the gate: %d records", got)
	}
}

// timeoutError is a net.Error that timed out, like the TURN client's read
// deadline error.
type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

// Warnings pion logs in the normal life of every peer are logged at debug
// level, so a normal session writes no warning; the same formats with
// another cause, and real warnings, stay warnings.
func TestPionLoggerDemotesRoutineWarnings(t *testing.T) {
	closedRead := &net.OpError{Op: "read", Net: "udp", Err: net.ErrClosed}
	deadline := &net.OpError{Op: "read", Net: "udp", Err: os.ErrDeadlineExceeded}
	refused := &net.OpError{Op: "read", Net: "udp", Err: syscall.ECONNREFUSED}
	tests := []struct {
		name      string
		log       func(logging.LeveledLogger)
		wantLevel string
	}{
		{"accept RTP after close", func(l logging.LeveledLogger) {
			l.Warnf("Failed to accept RTP %v", errors.New("stream is already closed"))
		}, "DEBUG"},
		{"accept RTCP after close", func(l logging.LeveledLogger) {
			l.Warnf("Failed to accept RTCP %v", errors.New("stream is already closed"))
		}, "DEBUG"},
		{"ping before candidates", func(l logging.LeveledLogger) {
			l.Warn("Failed to ping without candidate pairs. Connection is not possible yet.")
		}, "DEBUG"},
		{"SRTP before DTLS", func(l logging.LeveledLogger) {
			l.Warnf("undeclaredMediaProcessor failed to open SrtpSession: %v", errors.New("the DTLS transport has not started yet"))
		}, "DEBUG"},
		{"SRTCP before DTLS", func(l logging.LeveledLogger) {
			l.Warnf("undeclaredMediaProcessor failed to open SrtcpSession: %v", errors.New("the DTLS transport has not started yet"))
		}, "DEBUG"},
		{"unhandled RTCP", func(l logging.LeveledLogger) {
			l.Warnf("Incoming unhandled RTCP ssrc(%d), OnTrack will not be fired", 7)
		}, "DEBUG"},
		{"browser mDNS candidate with mDNS disabled", func(l logging.LeveledLogger) {
			l.Warnf("Remote mDNS candidate added, but mDNS is disabled: (%s)", "0f2c6a3e-5b1d-4f7a-9c2e-8d4b6a1e3f70.local")
		}, "DEBUG"},
		{"old ufrag during restart", func(l logging.LeveledLogger) {
			l.Warnf("Discard request with wrong username from (%s), %v", "127.0.0.1:5000", errors.New("username mismatch"))
		}, "DEBUG"},
		{"IPv6 host without mapping", func(l logging.LeveledLogger) {
			l.Warnf("Address rewrite mapping is enabled but no external IP is found for %s", "fe80::1%eth0")
		}, "DEBUG"},
		{"IPv6 srflx without mapping", func(l logging.LeveledLogger) {
			l.Warnf("Address rewrite mapping is enabled but no external IP is found for %s: %v", "2001:db8::1", errors.New("no mapping"))
		}, "DEBUG"},
		{"IPv4 without mapping", func(l logging.LeveledLogger) {
			l.Warnf("Address rewrite mapping is enabled but no external IP is found for %s", "10.0.0.2")
		}, "WARN"},
		{"connect cancelled by close", func(l logging.LeveledLogger) {
			l.Warnf("Failed to start manager: %s", fmt.Errorf("start: %w", ice.ErrCanceledByCaller))
		}, "DEBUG"},
		{"handshake ended by close", func(l logging.LeveledLogger) {
			l.Warnf("Failed to start manager: %s", &protocol.HandshakeError{Err: io.EOF})
		}, "DEBUG"},
		{"handshake failed", func(l logging.LeveledLogger) {
			l.Warnf("Failed to start manager: %s", &protocol.HandshakeError{Err: errors.New("remote certificate does not match any fingerprint")})
		}, "WARN"},
		{"handshake timed out", func(l logging.LeveledLogger) {
			l.Warnf("Failed to start manager: %s", &protocol.HandshakeError{Err: timeoutError{}})
		}, "WARN"},
		{"SCTP write after DTLS close", func(l logging.LeveledLogger) {
			l.Warnf("[%s] failed to write packets on netConn: %v", "0xc0", dtls.ErrConnClosed)
		}, "DEBUG"},
		{"SCTP write failed", func(l logging.LeveledLogger) {
			l.Warnf("[%s] failed to write packets on netConn: %v", "0xc0", refused)
		}, "WARN"},
		{"candidate read woken by close", func(l logging.LeveledLogger) {
			l.Warnf("Failed to read from candidate %s: %v", "udp4 host 10.0.0.2:5000", deadline)
		}, "DEBUG"},
		{"relay candidate read woken by close", func(l logging.LeveledLogger) {
			l.Warnf("Failed to read from candidate %s: %v", "udp4 relay 10.0.0.2:5000", &net.OpError{Op: "read", Net: "udp", Err: timeoutError{}})
		}, "DEBUG"},
		{"candidate read after close", func(l logging.LeveledLogger) {
			l.Warnf("Failed to read from candidate %s: %v", "udp4 host 10.0.0.2:5000", closedRead)
		}, "DEBUG"},
		{"agent closed while adding a candidate", func(l logging.LeveledLogger) {
			l.Warnf("Failed to add remote candidate %s: %v", "10.0.0.3", ice.ErrClosed)
		}, "DEBUG"},
		{"handshake ended by a closed pipe", func(l logging.LeveledLogger) {
			l.Warnf("Failed to start manager: %s", &protocol.HandshakeError{Err: &protocol.FatalError{Err: io.ErrClosedPipe}})
		}, "DEBUG"},
		{"candidate gathered as the agent closes", func(l logging.LeveledLogger) {
			l.Warnf("Failed to append to localCandidates and run onCandidateHdlr: %v", context.Canceled)
		}, "DEBUG"},
		{"unhandled RTP as the peer closes", func(l logging.LeveledLogger) {
			l.Errorf("Incoming unhandled RTP ssrc(%d), OnTrack will not be fired. %v", 7,
				fmt.Errorf("%w: %d: %s", errors.New("could not add transceiver for remote SSRC"), 7,
					&rtcerr.InvalidStateError{Err: pion.ErrConnectionClosed}))
		}, "DEBUG"},
		{"packet queued for its endpoint", func(l logging.LeveledLogger) {
			l.Warnf("Warning: mux: no endpoint for packet starting with %d, adding to queue size(%d)", 22, 0)
		}, "DEBUG"},
		{"packet dropped without an endpoint", func(l logging.LeveledLogger) {
			l.Warnf("Warning: mux: no endpoint for packet starting with %d, not adding to queue size(%d)", 22, 100)
		}, "WARN"},
		{"receiver started on a closed session", func(l logging.LeveledLogger) {
			l.Warnf("RTPReceiver Receive failed %s", errors.New("failed to cast child"))
		}, "DEBUG"},
		{"receiver failed", func(l logging.LeveledLogger) {
			l.Warnf("RTPReceiver Receive failed %s", errors.New("DTLSTransport must not be nil"))
		}, "WARN"},
		{"candidate read failed", func(l logging.LeveledLogger) {
			l.Warnf("Failed to read from candidate %s: %v", "udp4 host 10.0.0.2:5000", refused)
		}, "WARN"},
		{"unhandled RTP stays a warning", func(l logging.LeveledLogger) {
			l.Errorf("Incoming unhandled RTP ssrc(%d), OnTrack will not be fired. %v", 7, errors.New("explicit SSRC"))
		}, "WARN"},
		{"port exhaustion stays a warning", func(l logging.LeveledLogger) {
			l.Warnf("Failed to listen %s %s", "udp4", "127.0.0.1")
		}, "WARN"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			debug, debugOutput, _ := newTestPionFactory(slog.LevelDebug)
			test.log(debug.NewLogger("pc"))
			records := debugOutput.records(t)
			if len(records) != 1 || records[0]["level"] != test.wantLevel {
				t.Fatalf("logged %v, want one %s record", records, test.wantLevel)
			}
			if records[0]["pion_level"] == "debug" || records[0]["pion_level"] == "info" {
				t.Fatalf("pion_level = %v, want pion's own warn or error", records[0]["pion_level"])
			}
			info, infoOutput, _ := newTestPionFactory(slog.LevelInfo)
			test.log(info.NewLogger("pc"))
			if got := len(infoOutput.records(t)); (test.wantLevel == "WARN") != (got == 1) {
				t.Fatalf("logged %d records at the default level for a %s record", got, test.wantLevel)
			}
		})
	}
}

// The ICE agent logs the remote password when it starts (the forked pion/ice
// agent.go startConnectivityChecks); it must not reach the application log.
func TestPionLoggerRedactsTheRemoteICEPassword(t *testing.T) {
	factory, output, _ := newTestPionFactory(slog.LevelDebug)
	factory.NewLogger("ice").Debugf("Started agent: isControlling? %t, remoteUfrag: %q, remotePwd: %q",
		true, "rUfr", "s3cretRemotePassword0123")
	records := output.records(t)
	if len(records) != 1 {
		t.Fatalf("logged %d records, want 1", len(records))
	}
	message, _ := records[0]["message"].(string)
	if strings.Contains(message, "s3cretRemotePassword0123") {
		t.Fatalf("remote ICE password logged: %q", message)
	}
	if want := `Started agent: isControlling? true, remoteUfrag: "rUfr", remotePwd: "[redacted]"`; message != want {
		t.Fatalf("message = %q, want %q", message, want)
	}
}

// TestPeerNeverLogsTheRemoteICEPassword connects an SFU peer logging at
// debug level to a client and checks that the client's ice-pwd appears in
// no record.
func TestPeerNeverLogsTheRemoteICEPassword(t *testing.T) {
	output := &lockedBuffer{}
	logger := slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: slog.LevelDebug}))
	server, err := NewPeerWithTURNURLsAndPortRangeAndPolicyAndPublicIP(
		nil, nil, "", "", 0, 0, true, "all", "", logger.With("participant_id", "participant-8"),
	)
	if err != nil {
		t.Fatalf("server peer: %v", err)
	}
	defer server.Close()
	client, err := pion.NewPeerConnection(pion.Configuration{})
	if err != nil {
		t.Fatalf("client peer: %v", err)
	}
	defer client.Close()
	if _, err := server.Connection().AddTransceiverFromKind(pion.RTPCodecTypeAudio); err != nil {
		t.Fatalf("add audio transceiver: %v", err)
	}
	serverOffers(t, server, client)

	var password string
	for _, line := range strings.Split(client.LocalDescription().SDP, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "a=ice-pwd:"); ok {
			password = value
			break
		}
	}
	if len(password) < 22 {
		t.Fatalf("client answer has no ice-pwd: %q", password)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		started := false
		for _, record := range output.records(t) {
			message, _ := record["message"].(string)
			if strings.HasPrefix(message, "Started agent:") {
				started = true
			}
		}
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the ICE agent's start was not logged")
		}
		time.Sleep(10 * time.Millisecond)
	}
	output.mu.Lock()
	logged := output.buf.String()
	output.mu.Unlock()
	if strings.Contains(logged, password) {
		t.Fatalf("remote ICE password %q logged:\n%s", password, logged)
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
// warning (the forked gather.go gatherCandidatesLocal), which pion's default
// logger factory drops; the participant's logger must get it.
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
