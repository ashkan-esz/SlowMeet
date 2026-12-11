// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

package ice

import (
	"sort"
	"time"
)

// Upstream sends keepalives only on the selected pair. A browser (libwebrtc)
// drops a candidate pair it has not received anything on for about 30 s, so
// half a minute into a call on the direct path its relay connection is gone,
// although its TURN allocation is still there. When the direct path then
// died there was nothing for the browser to move to and nothing for
// nomination_follow.go or controlling_failover.go to switch to: recovery
// waited for the browser's ICE restart (17 s in the e2e test).
//
// Here the agent also checks backup pairs every backupKeepaliveInterval: the
// best pair of every path other than the selected pair's. A path
// is either the direct one or one relay connection, told apart by the relay
// candidate's address. A browser given TURN over UDP, TCP and TLS has three
// relay candidates, each a UDP address on the TURN server, and keeps each
// connection only while it receives on it. Keeping only the best of them
// alive (libwebrtc ranks TURN/UDP highest) left nothing to switch to when all
// of the client's UDP failed, which takes the direct path and the TURN/UDP
// connection down together. The type preference in the relay candidate's
// priority would also tell them apart, but its values are libwebrtc's; the
// address works for any browser.
//
// The best pair of a path is the highest-priority one with evidence that it
// works: it answered a check, or the remote still sends on it. A pair that
// never answered is only checked when its path has nothing better. Priority
// alone picked pairs nothing answers on: the browser's private host address
// (192.168.x.y) outranks its server-reflexive one, and a pair is only marked
// failed by the checks before a selection, so a pair to that address was
// checked every 10 s for the whole call while the browser's real direct
// connection was dropped. A pair whose backup check goes unanswered for a
// consent window is passed over: it ranks below every other pair until an
// interval and a window after its last check, so the next pair of its path
// gets a check (a pair that answered once and then died has its turn taken
// by the next one, too); then it is tried again, as its path may have come
// back. The pass-over has to outlast the budget slot its own check holds: a
// pass-over that ended sooner gave the path's turn straight back to the
// dead pair whenever three paths were kept, so the working pair behind it
// was never checked. A pair alone on its path keeps its checks while passed
// over. With three paths kept, a pair that answered once and then died and
// the working pair behind it take turns, each checked every 20 s, still
// inside libwebrtc's 30 s.
//
// The browser's connection on each backup pair keeps receiving, so it is
// kept, and its TURN permission for us stays refreshed; the answer keeps the
// pair's consent fresh, so a switch to it needs no further check. The checks
// carry no USE-CANDIDATE: nothing is nominated or selected by them.

const (
	// backupKeepaliveInterval stays well under libwebrtc's 30 s.
	backupKeepaliveInterval = 10 * time.Second
	// backupKeepaliveMaxPairs bounds the paths kept alive, and so the backup
	// checks per backupKeepaliveInterval: the remote chooses how many relay
	// candidates it signals.
	backupKeepaliveMaxPairs = 3
)

// backupKeepaliveState is the backup checks sent to each pair (agent loop
// only). An entry is dropped once its check is older than
// backupKeepaliveInterval and was answered, or older than that plus a
// consent window, so it holds a few entries at most: the checks go out at
// most backupKeepaliveMaxPairs per interval.
type backupKeepaliveState struct {
	checks map[*CandidatePair]backupCheck
	paths  []backupPathPair // scratch for backupPairs, reused across ticks
}

type backupCheck struct {
	lastAt          time.Time // last backup check
	unansweredSince time.Time // first backup check not answered since, or zero
}

// retarget moves oldPair's checks to newPair, which replaced it (agent.go,
// retargetPatchPairHolders). Otherwise the replacement would count as a pair
// never checked, and get a check at once, out of turn, while the old entry
// still took a slot of the budget.
func (s *backupKeepaliveState) retarget(oldPair, newPair *CandidatePair) {
	if check, ok := s.checks[oldPair]; ok {
		delete(s.checks, oldPair)
		s.checks[newPair] = check
	}
}

// tidy (agent loop) forgets answers that came, and drops entries that no
// longer hold anything back: an answered check once it no longer holds a
// slot of the budget, an unanswered one, which ends its pair's pass-over,
// once that slot has been free for a window, so the next pair of its path
// had its turn.
func (s *backupKeepaliveState) tidy(now time.Time, window time.Duration) {
	for pair, check := range s.checks {
		if since := check.unansweredSince; !since.IsZero() && !pair.LastResponseReceivedAt().Before(since) {
			check.unansweredSince = time.Time{}
		}
		if age := now.Sub(check.lastAt); age >= backupKeepaliveInterval+window ||
			(age >= backupKeepaliveInterval && check.unansweredSince.IsZero()) {
			delete(s.checks, pair)

			continue
		}
		s.checks[pair] = check
	}
}

// passedOver reports whether pair's backup check has gone unanswered for
// longer than window (after tidy, which ends the pass-over an interval and a
// window after the pair's last check).
func (s *backupKeepaliveState) passedOver(pair *CandidatePair, now time.Time, window time.Duration) bool {
	since := s.checks[pair].unansweredSince

	return !since.IsZero() && now.Sub(since) > window
}

// recentChecks is the number of backup checks sent within the last interval.
func (s *backupKeepaliveState) recentChecks(now time.Time) int {
	n := 0
	for _, check := range s.checks {
		if now.Sub(check.lastAt) < backupKeepaliveInterval {
			n++
		}
	}

	return n
}

// backupPath is the path a pair takes: the direct one (the zero value) or a
// relay connection, named by the relay candidate's address.
type backupPath struct {
	relay        bool
	localRelay   bool // the relay candidate is ours, not the remote's
	relayAddr    string
	relayPort    int
	relayNetwork NetworkType
}

type backupPathPair struct {
	path backupPath
	pair *CandidatePair
}

func backupPathOf(pair *CandidatePair) backupPath {
	switch {
	case pair.Remote.Type() == CandidateTypeRelay:
		return backupPath{
			relay: true, relayAddr: pair.Remote.Address(), relayPort: pair.Remote.Port(),
			relayNetwork: pair.Remote.NetworkType(),
		}
	case pair.Local.Type() == CandidateTypeRelay:
		return backupPath{
			relay: true, localRelay: true, relayAddr: pair.Local.Address(), relayPort: pair.Local.Port(),
			relayNetwork: pair.Local.NetworkType(),
		}
	default:
		return backupPath{}
	}
}

// backupProven reports whether there is evidence pair's path works: it
// answered a check, or the remote still sends on it.
func (a *Agent) backupProven(pair *CandidatePair, now time.Time) bool {
	return pair.state == CandidatePairStateSucceeded || !pair.LastResponseReceivedAt().IsZero() ||
		a.remoteStillUses(pair, now)
}

// backupBetter reports whether pair is a better backup than other: one not
// passed over, then one with evidence its path works, then by priority.
func (a *Agent) backupBetter(pair, other *CandidatePair, now time.Time, window time.Duration) bool {
	state := &a.backupKeepalive
	if over := state.passedOver(pair, now, window); over != state.passedOver(other, now, window) {
		return !over
	}
	if proven := a.backupProven(pair, now); proven != a.backupProven(other, now) {
		return proven
	}

	return pair.priority() > other.priority()
}

// backupPairs (agent loop) returns the best usable pair of each path other
// than selected's, best first, at most backupKeepaliveMaxPairs of them. The
// slice is reused on the next call.
func (a *Agent) backupPairs(selected *CandidatePair, now time.Time, window time.Duration) []backupPathPair {
	state := &a.backupKeepalive
	paths := state.paths[:0]
	skip := backupPathOf(selected)
pairs:
	for _, pair := range a.checklist {
		if pair == selected || pair.state == CandidatePairStateFailed {
			continue
		}
		path := backupPathOf(pair)
		if path == skip {
			continue
		}
		for i := range paths {
			if paths[i].path == path {
				if a.backupBetter(pair, paths[i].pair, now, window) {
					paths[i].pair = pair
				}

				continue pairs
			}
		}
		paths = append(paths, backupPathPair{path: path, pair: pair})
	}
	sort.SliceStable(paths, func(i, j int) bool { return a.backupBetter(paths[i].pair, paths[j].pair, now, window) })
	if len(paths) > backupKeepaliveMaxPairs {
		paths = paths[:backupKeepaliveMaxPairs]
	}
	state.paths = paths

	return paths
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
	now := time.Now()
	window := a.consentStaleAfter()
	state := &a.backupKeepalive
	state.tidy(now, window)
	recent := state.recentChecks(now)
	for _, backup := range a.backupPairs(selected, now, window) {
		// A pair checked for the first time is checked at once if the budget
		// allows: libwebrtc drops a pruned connection that never received
		// anything about 10 s after creating it, so the first check should
		// not wait a whole interval.
		check, known := state.checks[backup.pair]
		if known && now.Sub(check.lastAt) < backupKeepaliveInterval {
			continue
		}
		// Otherwise, as for a pair that takes another's turn on its path (a
		// better one appeared, or the other is passed over) or a path that
		// pushes another out of the best three, it waits for the budget
		// instead of adding a fourth check within the interval. That is at
		// most an interval: every slot frees within one, and there are never
		// more due pairs than slots.
		if recent >= backupKeepaliveMaxPairs {
			return
		}
		recent++
		check.lastAt = now
		if check.unansweredSince.IsZero() {
			check.unansweredSince = now
		}
		if state.checks == nil {
			state.checks = make(map[*CandidatePair]backupCheck, backupKeepaliveMaxPairs)
		}
		state.checks[backup.pair] = check
		a.getSelector().PingCandidate(backup.pair.Local, backup.pair.Remote)
	}
}
