package webrtc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/pion/dtls/v3"
	ice "github.com/pion/ice/v4"
	"github.com/pion/logging"
	pion "github.com/pion/webrtc/v4"
)

// pionLoggerFactory routes what pion logs for one SFU peer (the ICE agent,
// DTLS, SRTP, SCTP, the PeerConnection and the interceptors) into the
// application's slog logger, which carries the participant's id. Without it
// pion builds its own default factory (webrtc/v4@v4.2.30 api.go:40-42), which
// writes unstructured text to stderr at error level only, configurable only
// through PION_LOG_* (logging@v0.2.4 logger.go:189-221): the ICE agent's
// only report of an exhausted ICE_UDP_PORT_MIN-MAX range, a Warnf
// ("Failed to listen %s %s", the forked pion/ice gather.go
// gatherCandidatesLocal), never appeared, and the errors that did could not
// be tied to a participant.
//
// pion's warnings and errors are logged at warn level; most are about what a
// browser sent, or a network the server cannot change, rather than a fault
// of the server. Those pion logs in the normal life of every peer, mostly
// a close racing a read or a connect (see pionFormatRules), are logged at
// debug level instead. Its info and debug
// messages are logged at debug level, and its trace messages, several of
// them per packet, are dropped.
//
// Some warnings repeat for every packet or candidate of a misbehaving client:
// an unhandled SSRC (peerconnection.go:2417), SRTP replay or decrypt
// failures. (The forked pion/ice logs refused remote candidates at debug,
// third_party/README.md, so only the debug gate sees them.) Each format string of each scope is therefore
// let through a few times per window, per peer; what is held back is counted
// and reported as "suppressed" on the next record that passes. A record whose
// level is disabled costs one Enabled check: the message is not formatted.
type pionLoggerFactory struct {
	logger *slog.Logger
	now    func() time.Time

	mu    sync.Mutex
	gates map[pionLogKey]*pionLogGate
	// keys counts the gates of each level, without the shared one past
	// pionLogKeysPerLevel, so debug messages cannot use up the warnings'.
	keys map[slog.Level]int
}

// pionLogKey identifies what is rate limited: one format string (or the
// start of a message logged without one) of one scope at one slog level.
type pionLogKey struct {
	level  slog.Level
	scope  string
	format string
}

// pionLogGate counts the records of one key in the current window.
type pionLogGate struct {
	windowStart time.Time
	passed      int
	suppressed  int
}

const (
	// pionWarningWindow and pionWarningsPerWindow bound one kind of pion
	// warning to one record a minute per peer, like the TURN relay's
	// repeated warnings (turnserver.repeatedWarningInterval).
	pionWarningWindow     = time.Minute
	pionWarningsPerWindow = 1
	// pionDebugWindow and pionDebugPerWindow leave the debug log readable:
	// state changes and per-candidate messages pass, a per-packet flood does
	// not.
	pionDebugWindow    = time.Second
	pionDebugPerWindow = 20
	// pionLogKeysPerLevel bounds the gates one peer keeps for each level.
	// pion has far fewer format strings than this; the rest of a level
	// share one gate.
	pionLogKeysPerLevel = 256
	// pionMessageKeyLength bounds the part of a message logged without a
	// format that keys its gate.
	pionMessageKeyLength = 48
)

// pionLibraryLogEvent is the slog message of every record from pion.
const pionLibraryLogEvent = "webrtc_library"

// pionRedacted replaces a credential in a pion message.
const pionRedacted = "[redacted]"

// pionFormatRule adjusts the records pion logs with one format string.
type pionFormatRule struct {
	// routine reports whether a warning with these arguments is part of a
	// peer's normal life, such as a close racing a read: it is logged at
	// debug level. It must not format the arguments.
	routine func(args []any) bool
	// redact returns the arguments to format in place of ones that carry a
	// credential. It runs only for a record that is logged.
	redact func(args []any) []any
}

// pionFormatRules holds the format strings pion (webrtc/v4@v4.2.30, the
// forked pion/ice, srtp@v3.1.3) logs that need more than the level mapping.
// Each warning listed was logged at warn level in a normal session (go test
// -v of internal/webrtc, internal/signaling and internal/media) although
// nothing was wrong. A warning whose error comes from a peer or connection
// being closed is routine whatever its format (pionArgsHaveClosingError).
var pionFormatRules = map[string]pionFormatRule{
	// A peer closing while its SRTP sessions wait for a stream
	// (peerconnection.go:2378 and 2441): "stream is already closed".
	"Failed to accept RTP %v":  {routine: pionAlways},
	"Failed to accept RTCP %v": {routine: pionAlways},
	// A packet arriving before DTLS finished (peerconnection.go:2364, 2371, 2434).
	"undeclaredMediaProcessor failed to open SrtpSession: %v":  {routine: pionAlways},
	"undeclaredMediaProcessor failed to open SrtcpSession: %v": {routine: pionAlways},
	// A packet arriving before its DTLS or SRTP endpoint is set up, which
	// pion queues for it (internal/mux/mux.go:177). One it drops because
	// the queue is full stays a warning.
	"Warning: mux: no endpoint for packet starting with %d, adding to queue size(%d)": {routine: pionAlways},
	// A receiver report about an SSRC the SDP does not list yet or any
	// more (peerconnection.go:2445), sent around every renegotiation. An
	// unhandled RTP SSRC stays a warning.
	"Incoming unhandled RTCP ssrc(%d), OnTrack will not be fired": {routine: pionAlways},
	// An unhandled RTP SSRC (peerconnection.go:2417), a warning, except
	// when pion could not add a transceiver for it because the peer closed:
	// peerconnection.go:2072 formats that error without wrapping it.
	"Incoming unhandled RTP ssrc(%d), OnTrack will not be fired. %v": {routine: pionArgErrorEndsWith(1, ": "+pion.ErrConnectionClosed.Error())},
	// A receiver started as its peer closes: OpenReadStream on a closed
	// SRTP session (peerconnection.go:1733, srtp session_srtp.go:93-99).
	"RTPReceiver Receive failed %s": {routine: pionArgErrorEndsWith(0, "failed to cast child")},
	// The ICE agent's first check, before any remote candidate arrived
	// (agent.go pingAllCandidates).
	"Failed to ping without candidate pairs. Connection is not possible yet.": {routine: pionAlways},
	// A browser's "<uuid>.local" host candidate, which the agent drops
	// because every SFU peer runs with mDNS disabled (agent.go
	// addRemoteMulticastCandidate). Browsers that hide their local addresses
	// send one with every offer.
	"Remote mDNS candidate added, but mDNS is disabled: (%s)": {routine: pionAlways},
	// Checks the browser still sends with the old ufrag during an ICE
	// restart (agent.go handleInboundRequest).
	"Discard request with wrong username from (%s), %v": {routine: pionAlways},
	// ICE_PUBLIC_IP maps IPv4 only, so every IPv6 host address has no
	// external address (gather.go applyHostAddressRewrite and
	// resolveSrflxAddresses).
	"Address rewrite mapping is enabled but no external IP is found for %s":     {routine: pionArgIsIPv6(0)},
	"Address rewrite mapping is enabled but no external IP is found for %s: %v": {routine: pionArgIsIPv6(0)},
	// A candidate's read loop woken by its close, which sets a deadline
	// (candidate_base.go recvLoop and abortIO).
	"Failed to read from candidate %s: %v": {routine: pionArgIsTimeout(1)},
	// The remote ICE password (agent.go startConnectivityChecks) lets
	// whoever reads the log send authenticated checks for the rest of the
	// session.
	"Started agent: isControlling? %t, remoteUfrag: %q, remotePwd: %q": {redact: pionRedactArg(2)},
}

func pionAlways([]any) bool { return true }

// pionArgIsIPv6 matches when argument index is an IPv6 address.
func pionArgIsIPv6(index int) func([]any) bool {
	return func(args []any) bool {
		if index >= len(args) {
			return false
		}
		var addr netip.Addr
		switch value := args[index].(type) {
		case string:
			parsed, err := netip.ParseAddr(value)
			if err != nil {
				return false
			}
			addr = parsed
		case netip.Addr:
			addr = value
		case net.IP:
			parsed, ok := netip.AddrFromSlice(value)
			if !ok {
				return false
			}
			addr = parsed
		default:
			return false
		}
		return addr.Is6() && !addr.Is4In6()
	}
}

// pionArgIsTimeout matches when argument index is an error from a deadline
// that expired.
func pionArgIsTimeout(index int) func([]any) bool {
	return func(args []any) bool {
		if index >= len(args) {
			return false
		}
		err, ok := args[index].(error)
		if !ok {
			return false
		}
		var netErr net.Error
		return errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout())
	}
}

// pionArgErrorEndsWith matches when argument index is an error whose text
// ends with suffix, for an error pion does not export.
func pionArgErrorEndsWith(index int, suffix string) func([]any) bool {
	return func(args []any) bool {
		if index >= len(args) {
			return false
		}
		err, ok := args[index].(error)
		return ok && strings.HasSuffix(err.Error(), suffix)
	}
}

// pionArgsHaveClosingError reports whether an argument is an error from a
// peer, agent or connection that was closed, or from work its close
// cancelled: a close racing what pion was doing.
func pionArgsHaveClosingError(args []any) bool {
	for _, arg := range args {
		err, ok := arg.(error)
		if !ok {
			continue
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed) ||
			errors.Is(err, context.Canceled) || errors.Is(err, ice.ErrClosed) ||
			errors.Is(err, ice.ErrCanceledByCaller) || errors.Is(err, dtls.ErrConnClosed) ||
			errors.Is(err, pion.ErrConnectionClosed) {
			return true
		}
	}
	return false
}

// pionRedactArg replaces argument index; the format's verb for it must
// print a string.
func pionRedactArg(index int) func([]any) []any {
	return func(args []any) []any {
		redacted := append([]any(nil), args...)
		if index < len(redacted) {
			redacted[index] = pionRedacted
		}
		return redacted
	}
}

// pionMessageKey is what keys the gate of a message logged without a
// format: its text up to the first digit, at most pionMessageKeyLength
// bytes. Such messages are often an error's text with values in it, such as
// an SRTP decrypt failure's ssrc and index (srtp@v3.1.3 session.go:162,
// errors.go:60); keyed whole, each packet would get a gate of its own.
func pionMessageKey(message string) string {
	for i := 0; i < len(message); i++ {
		if (message[i] >= '0' && message[i] <= '9') || i == pionMessageKeyLength {
			return message[:i]
		}
	}
	return message
}

// newPionLoggerFactory returns the factory for one peer. A nil logger uses
// slog.Default(), which main sets to the application's logger.
func newPionLoggerFactory(logger *slog.Logger) *pionLoggerFactory {
	if logger == nil {
		logger = slog.Default()
	}
	return &pionLoggerFactory{
		logger: logger,
		now:    time.Now,
		gates:  make(map[pionLogKey]*pionLogGate),
		keys:   make(map[slog.Level]int),
	}
}

func (f *pionLoggerFactory) NewLogger(scope string) logging.LeveledLogger {
	return pionLogger{factory: f, scope: scope}
}

// admit reports whether a record of key may be logged now, and how many
// records of it were held back since the last one that was.
func (f *pionLoggerFactory) admit(key pionLogKey, window time.Duration, limit int) (bool, int) {
	now := f.now()
	f.mu.Lock()
	defer f.mu.Unlock()
	gate := f.gates[key]
	if gate == nil {
		if f.keys[key.level] >= pionLogKeysPerLevel {
			// Past the bound the level's other keys share one gate
			// instead of growing the map.
			key = pionLogKey{level: key.level}
			gate = f.gates[key]
		} else {
			f.keys[key.level]++
		}
		if gate == nil {
			gate = &pionLogGate{}
			f.gates[key] = gate
		}
	}
	if gate.windowStart.IsZero() || now.Sub(gate.windowStart) >= window {
		gate.windowStart = now
		gate.passed = 0
	}
	if gate.passed >= limit {
		gate.suppressed++
		return false, 0
	}
	gate.passed++
	suppressed := gate.suppressed
	gate.suppressed = 0
	return true, suppressed
}

type pionLogger struct {
	factory *pionLoggerFactory
	scope   string
}

func (l pionLogger) log(level slog.Level, pionLevel, format string, args []any, formatted bool) {
	factory := l.factory
	rule := pionFormatRules[format]
	if level >= slog.LevelWarn && ((rule.routine != nil && rule.routine(args)) || pionArgsHaveClosingError(args)) {
		level = slog.LevelDebug
	}
	if !factory.logger.Enabled(context.Background(), level) {
		return
	}
	window, limit := pionDebugWindow, pionDebugPerWindow
	if level >= slog.LevelWarn {
		window, limit = pionWarningWindow, pionWarningsPerWindow
	}
	key := format
	if !formatted {
		key = pionMessageKey(format)
	}
	ok, suppressed := factory.admit(pionLogKey{level: level, scope: l.scope, format: key}, window, limit)
	if !ok {
		return
	}
	message := format
	if formatted {
		if rule.redact != nil {
			args = rule.redact(args)
		}
		message = fmt.Sprintf(format, args...)
	}
	attrs := []slog.Attr{
		slog.String("scope", l.scope),
		slog.String("pion_level", pionLevel),
		slog.String("message", message),
	}
	if suppressed > 0 {
		attrs = append(attrs, slog.Int("suppressed", suppressed))
	}
	factory.logger.LogAttrs(context.Background(), level, pionLibraryLogEvent, attrs...)
}

func (pionLogger) Trace(string)          {}
func (pionLogger) Tracef(string, ...any) {}

func (l pionLogger) Debug(message string) { l.log(slog.LevelDebug, "debug", message, nil, false) }
func (l pionLogger) Debugf(format string, args ...any) {
	l.log(slog.LevelDebug, "debug", format, args, true)
}
func (l pionLogger) Info(message string) { l.log(slog.LevelDebug, "info", message, nil, false) }
func (l pionLogger) Infof(format string, args ...any) {
	l.log(slog.LevelDebug, "info", format, args, true)
}
func (l pionLogger) Warn(message string) { l.log(slog.LevelWarn, "warn", message, nil, false) }
func (l pionLogger) Warnf(format string, args ...any) {
	l.log(slog.LevelWarn, "warn", format, args, true)
}
func (l pionLogger) Error(message string) { l.log(slog.LevelWarn, "error", message, nil, false) }
func (l pionLogger) Errorf(format string, args ...any) {
	l.log(slog.LevelWarn, "error", format, args, true)
}
