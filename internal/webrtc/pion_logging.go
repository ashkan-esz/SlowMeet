package webrtc

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/pion/logging"
)

// pionLoggerFactory routes what pion logs for one SFU peer (the ICE agent,
// DTLS, SRTP, SCTP, the PeerConnection and the interceptors) into the
// application's slog logger, which carries the participant's id. Without it
// pion builds its own default factory (webrtc/v4@v4.2.23 api.go:40-42), which
// writes unstructured text to stderr at error level only, configurable only
// through PION_LOG_* (logging@v0.2.4 logger.go:189-221): the ICE agent's
// only report of an exhausted ICE_UDP_PORT_MIN-MAX range, a Warnf
// ("Failed to listen %s %s", the forked pion/ice gather.go:480), never
// appeared, and the errors that did could not be tied to a participant.
//
// pion's warnings and errors are logged at warn level; most are about what a
// browser sent, or a network the server cannot change, rather than a fault
// of the server. Its info and debug messages are logged at debug level, and
// its trace messages, several of them per packet, are dropped.
//
// Some warnings repeat for every packet or candidate of a misbehaving client:
// an unhandled SSRC (peerconnection.go:2319), every remote candidate the
// remote IP filter rejects (the forked pion/ice agent.go:1402), SRTP
// replay or decrypt failures. Each format string of each scope is therefore
// let through a few times per window, per peer; what is held back is counted
// and reported as "suppressed" on the next record that passes. A record whose
// level is disabled costs one Enabled check: the message is not formatted.
type pionLoggerFactory struct {
	logger *slog.Logger
	now    func() time.Time

	mu    sync.Mutex
	gates map[pionLogKey]*pionLogGate
}

// pionLogKey identifies what is rate limited: one format string (or message)
// of one scope at one slog level.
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
	// pionLogKeysPerPeer bounds the gates one peer keeps. pion has far fewer
	// format strings than this; the rest share one gate per level.
	pionLogKeysPerPeer = 256
)

// pionLibraryLogEvent is the slog message of every record from pion.
const pionLibraryLogEvent = "webrtc_library"

// newPionLoggerFactory returns the factory for one peer. A nil logger uses
// slog.Default(), which main sets to the application's logger.
func newPionLoggerFactory(logger *slog.Logger) *pionLoggerFactory {
	if logger == nil {
		logger = slog.Default()
	}
	return &pionLoggerFactory{logger: logger, now: time.Now, gates: make(map[pionLogKey]*pionLogGate)}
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
		if len(f.gates) >= pionLogKeysPerPeer {
			// Messages logged without a format can embed values; past the
			// bound they share one gate per level instead of growing the map.
			key = pionLogKey{level: key.level}
			gate = f.gates[key]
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
	if !factory.logger.Enabled(context.Background(), level) {
		return
	}
	window, limit := pionDebugWindow, pionDebugPerWindow
	if level >= slog.LevelWarn {
		window, limit = pionWarningWindow, pionWarningsPerWindow
	}
	ok, suppressed := factory.admit(pionLogKey{level: level, scope: l.scope, format: format}, window, limit)
	if !ok {
		return
	}
	message := format
	if formatted {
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
