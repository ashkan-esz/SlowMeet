// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

package ice

import "time"

// Upstream sends keepalives only on the selected pair. A browser (libwebrtc)
// drops a candidate pair it has not received anything on for about 30 s, so
// half a minute into a call on the direct path its relay connection is gone,
// although its TURN allocation is still there. When the direct path then
// died there was nothing for the browser to move to and nothing for
// nomination_follow.go or controlling_failover.go to switch to: recovery
// waited for the browser's ICE restart (17 s in the e2e test).
//
// Here the agent also checks one backup pair every backupKeepaliveInterval:
// the highest-priority pair on the other kind of path than the selected one
// (relayed if the selected pair is direct, direct if it is relayed). The
// browser's connection on that pair keeps receiving, so it is kept, and its
// TURN permission for us stays refreshed; the answer keeps the pair's
// consent fresh, so a switch to it needs no further check. The checks carry
// no USE-CANDIDATE: nothing is nominated or selected by them.

// backupKeepaliveInterval stays well under libwebrtc's 30 s.
const backupKeepaliveInterval = 10 * time.Second

// backupKeepaliveState is when the last backup check went out, and to which
// pair (agent loop only).
type backupKeepaliveState struct {
	lastAt   time.Time
	lastPair *CandidatePair
}

func pairIsRelayed(pair *CandidatePair) bool {
	return pair.Local.Type() == CandidateTypeRelay || pair.Remote.Type() == CandidateTypeRelay
}

// backupPair (agent loop) returns the highest-priority usable pair on the
// other kind of path than selected, or nil.
func (a *Agent) backupPair(selected *CandidatePair) *CandidatePair {
	var best *CandidatePair
	for _, pair := range a.checklist {
		if pair == selected || pair.state == CandidatePairStateFailed || pairIsRelayed(pair) == pairIsRelayed(selected) {
			continue
		}
		if best == nil || pair.priority() > best.priority() {
			best = pair
		}
	}

	return best
}

// maybeBackupKeepalive (agent loop) runs on every connectivity tick while a
// pair is selected, for either role.
func (a *Agent) maybeBackupKeepalive() {
	if a.lite || a.keepaliveInterval <= 0 {
		return
	}
	selected := a.getSelectedPair()
	if selected == nil {
		return
	}
	pair := a.backupPair(selected)
	if pair == nil {
		return // none yet (the remote's relay candidate may still be on its way)
	}
	now := time.Now()
	state := &a.backupKeepalive
	// A pair checked for the first time is checked at once: libwebrtc drops
	// a pruned connection that never received anything about 10 s after
	// creating it, so the first check must not wait a whole interval.
	if pair == state.lastPair && now.Sub(state.lastAt) < backupKeepaliveInterval {
		return
	}
	state.lastAt, state.lastPair = now, pair
	a.getSelector().PingCandidate(pair.Local, pair.Remote)
}
