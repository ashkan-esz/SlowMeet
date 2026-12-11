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
// highest-priority pair of every path other than the selected pair's. A path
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

// backupKeepaliveState is when the last backup check went to each pair
// (agent loop only). It holds only checks younger than
// backupKeepaliveInterval, so it never has more than backupKeepaliveMaxPairs
// entries.
type backupKeepaliveState struct {
	lastAt map[*CandidatePair]time.Time
	paths  []backupPathPair // scratch for backupPairs, reused across ticks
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

// backupBetter reports whether pair is a better backup than other.
func backupBetter(pair, other *CandidatePair) bool {
	return pair.priority() > other.priority()
}

// backupPairs (agent loop) returns the best usable pair of each path other
// than selected's, best first, at most backupKeepaliveMaxPairs of them. The
// slice is reused on the next call.
func (a *Agent) backupPairs(selected *CandidatePair) []backupPathPair {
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
				if backupBetter(pair, paths[i].pair) {
					paths[i].pair = pair
				}

				continue pairs
			}
		}
		paths = append(paths, backupPathPair{path: path, pair: pair})
	}
	sort.SliceStable(paths, func(i, j int) bool { return backupBetter(paths[i].pair, paths[j].pair) })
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
	state := &a.backupKeepalive
	// A check older than the interval no longer holds its pair back. What is
	// left is the checks of the last interval, which is the budget.
	for pair, last := range state.lastAt {
		if now.Sub(last) >= backupKeepaliveInterval {
			delete(state.lastAt, pair)
		}
	}
	for _, backup := range a.backupPairs(selected) {
		// A pair checked for the first time is checked at once: libwebrtc
		// drops a pruned connection that never received anything about 10 s
		// after creating it, so the first check must not wait a whole
		// interval.
		if _, recent := state.lastAt[backup.pair]; recent {
			continue
		}
		// A pair that replaces another on its path (a better one appeared)
		// waits for the budget instead of adding a fourth check.
		if len(state.lastAt) >= backupKeepaliveMaxPairs {
			return
		}
		if state.lastAt == nil {
			state.lastAt = make(map[*CandidatePair]time.Time, backupKeepaliveMaxPairs)
		}
		state.lastAt[backup.pair] = now
		a.getSelector().PingCandidate(backup.pair.Local, backup.pair.Remote)
	}
}
