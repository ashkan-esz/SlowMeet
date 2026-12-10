package signaling

import (
	"log/slog"
	"sync"
	"sync/atomic"

	"SlowMeet/internal/webrtc"
)

// icePathLog picks the level of the webrtc_path line for each candidate
// pair one peer connection selects. Every ICE restart selects a new pair,
// and a relay rotation restarts ICE every few seconds, almost always onto a
// path of the same kind; logging each of those at info would bury the
// changes that matter. So a selection is logged at info only when its path
// differs from the last one logged at info, which keeps the info log a
// record of path changes (the first path, a move from direct to relay and
// back), and at debug otherwise.
//
// A selection after a planned relay rotation is logged at debug even when
// the kind differs: the rotation keeps the connection method, so any
// difference is the same relay seen differently (the browser's new relay
// address arriving as prflx before its candidate is signaled), not a
// change worth an info line every few seconds. A method switch is not
// exempt: it is occasional, and the move it makes (direct to relay) is what
// this log is for.
type icePathLog struct {
	mu     sync.Mutex
	logged bool
	last   webrtc.ICEPath
}

// level returns the level to log path at. afterRotation says the selection
// ends a browser-requested relay rotation.
func (l *icePathLog) level(path webrtc.ICEPath, afterRotation bool) slog.Level {
	l.mu.Lock()
	defer l.mu.Unlock()
	if afterRotation || (l.logged && path == l.last) {
		return slog.LevelDebug
	}
	l.logged, l.last = true, path
	return slog.LevelInfo
}

// selected returns the level to log a selection at. rotation is the
// client's pathRotation flag, set while a relay rotation waits for its new
// pair; the selection takes it, unless prflxReplaced says it only replaced
// the peer-reflexive remote of the current pair with its signaled candidate
// (see webrtc.Peer.OnSelectedCandidatePairChange). Such a replacement
// belongs to an earlier selection and can land after the rotation was
// requested but before its own pair is selected; taking the flag then would
// log the rotation's selection at info.
func (l *icePathLog) selected(path webrtc.ICEPath, prflxReplaced bool, rotation *atomic.Bool) slog.Level {
	afterRotation := false
	if !prflxReplaced {
		afterRotation = rotation.Swap(false)
	}
	return l.level(path, afterRotation)
}
