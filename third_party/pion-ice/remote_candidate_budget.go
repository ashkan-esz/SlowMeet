// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

package ice

import "time"

// Upstream accepts every remote candidate that passes the IP filter and is not
// an exact duplicate (agent.go addRemoteCandidate). Each one is paired with
// every local candidate of its network type, and until a pair is selected
// both selectors' ContactCandidates (selection.go) call pingAllCandidates
// (agent.go) on every check tick, which sends up to maxBindingRequests+1
// Binding Requests per pair. The remote decides how long that lasts: it can
// simply never complete ICE. So one signaling peer could aim STUN traffic
// from the media port at as many addresses as it can name: in the candidate
// lines of each offer or answer (pion/webrtc v4.2.23 peerconnection.go:1390
// adds every one), in trickled candidates, in resolved mDNS names, and as
// peer-reflexive sources (agent.go handleInboundRequest).
//
// The budget below bounds the remote candidates held in one ICE generation,
// whichever way they arrived. It is applied after the IP filter and the
// duplicate check, so a candidate repeated by a renegotiation (a browser's
// description repeats every candidate it has already trickled for the same
// ufrag) is still accepted and never takes a second slot. The count is taken
// from the candidate set itself, so it starts over whenever the set is
// cleared by deleteAllCandidates: in Restart, which starts the next
// generation, on the move to Failed (updateConnectionState), and on Close. The
// legacy pair's remote candidate is detached from the set before Restart
// clears it (legacy_pair.go retainSelectedPairAsLegacy), so a
// make-before-break restart does not charge it to the new generation.
//
// Peer-reflexive candidates have a separate, smaller allowance. They come only
// from Binding Requests that passed the short-term credential check, so their
// address is the request's source, and a real NAT rebinding must still get
// its candidate when the signaled budget is used up.
const (
	// A browser signals about 10 to 30 candidates per ICE generation, even
	// multi-homed and dual-stack with three TURN transports; the unbundled
	// first offer of the "balanced" bundle policy can double that.
	maxSignaledRemoteCandidates = 100
	// About one per local socket of the remote behind a NAT, plus rebinding.
	maxPeerReflexiveRemoteCandidates = 16
	// A peer-reflexive candidate the remote has sent nothing from for this
	// long is given up when a new one needs its slot: libwebrtc drops a
	// connection that has received nothing for 30 s, so the remote no longer
	// uses it either.
	peerReflexiveEvictAfter = 30 * time.Second
)

// remoteCandidateBudgetAllows (agent loop) reports whether cand, which is not
// in the remote candidate set yet, fits in the current generation's budget.
func (a *Agent) remoteCandidateBudgetAllows(cand Candidate) bool {
	peerReflexive := cand.Type() == CandidateTypePeerReflexive
	limit := maxSignaledRemoteCandidates
	if peerReflexive {
		limit = maxPeerReflexiveRemoteCandidates
	}

	held := 0
	for _, set := range a.remoteCandidates {
		for _, candidate := range set {
			if (candidate.Type() == CandidateTypePeerReflexive) == peerReflexive {
				held++
			}
		}
	}
	if held < limit {
		return true
	}
	if peerReflexive && a.evictStalePeerReflexiveCandidate(time.Now()) {
		return true
	}

	// Debug, not Warn: the remote controls how many candidates are refused
	// (about 1,500 per 64 KiB offer), and each would be one log line.
	a.log.Debugf("Ignoring remote candidate %s: %d %s remote candidates already held in this ICE generation",
		cand, held, remoteCandidateBudgetClass(peerReflexive))

	return false
}

func remoteCandidateBudgetClass(peerReflexive bool) string {
	if peerReflexive {
		return "peer-reflexive"
	}

	return "signaled"
}

// evictStalePeerReflexiveCandidate (agent loop) frees a peer-reflexive slot
// for a new candidate by dropping the held one the remote has been silent on
// longest, if that is at least peerReflexiveEvictAfter, and reports whether
// it did. Without it the allowance is spent for the rest of the ICE
// generation: a mobile client whose NAT rebinds its port more often than the
// app restarts ICE (a long direct call) had its next address refused, and
// its checks from there were never answered.
//
// A candidate that was never heard from is not dropped (peer-reflexive
// candidates are made from a received check and marked seen right after),
// nor one on a pair the agent or this patch still holds: the selected pair,
// the controlling nomination, the failover's and failback's pairs, a
// remembered nomination or a backup keepalive's check. The candidate's pairs
// leave the checklist with it.
func (a *Agent) evictStalePeerReflexiveCandidate(now time.Time) bool {
	var victim Candidate
	var victimLast time.Time
	for _, set := range a.remoteCandidates {
		for _, candidate := range set {
			if candidate.Type() != CandidateTypePeerReflexive {
				continue
			}
			last := candidate.LastReceived()
			if last.IsZero() || now.Sub(last) < peerReflexiveEvictAfter || a.remoteCandidateInUse(candidate) {
				continue
			}
			if victim == nil || last.Before(victimLast) {
				victim, victimLast = candidate, last
			}
		}
	}
	if victim == nil {
		return false
	}
	a.log.Debugf("Dropping peer-reflexive remote candidate %s, silent for %s, to make room for a new one",
		victim, now.Sub(victimLast))
	a.removeRemoteCandidate(victim)

	return true
}

// remoteCandidateInUse (agent loop) reports whether a pair on remote is held
// by the agent's selection or by this patch's state.
func (a *Agent) remoteCandidateInUse(remote Candidate) bool {
	held := func(pair *CandidatePair) bool { return pair != nil && pair.Remote == remote }
	if held(a.getSelectedPair()) {
		return true
	}
	if s, ok := a.getSelector().(*controllingSelector); ok && held(s.nominatedPair) {
		return true
	}
	failover := &a.controllingFailover
	if held(failover.pending) {
		return true
	}
	for _, left := range failover.left {
		if held(left.pair) {
			return true
		}
	}
	for pair := range failover.probing {
		if held(pair) {
			return true
		}
	}
	if held(a.nominationFollow.pending) || held(a.nominationFollow.pendingSelected) {
		return true
	}
	for pair := range a.backupKeepalive.checks {
		if held(pair) {
			return true
		}
	}

	return false
}

// removeRemoteCandidate (agent loop) takes remote and its pairs out of the
// candidate set, the checklist and the local candidates' source caches, and
// closes it. Left in a cache, it would be credited with the data of a remote
// that comes back to its address, instead of the candidate held for it then.
func (a *Agent) removeRemoteCandidate(remote Candidate) {
	a.detachCandidate(a.remoteCandidates, remote)
	for _, locals := range a.localCandidates {
		for _, local := range locals {
			local.replaceRemoteCandidateCacheValues(remote, nil)
		}
	}
	kept := a.checklist[:0]
	for _, pair := range a.checklist {
		if pair.Remote == remote {
			delete(a.pairsByID, pair.id)

			continue
		}
		kept = append(kept, pair)
	}
	clear(a.checklist[len(kept):])
	a.checklist = kept
	if err := remote.close(); err != nil {
		a.log.Warnf("Failed to close dropped remote candidate %s: %v", remote, err)
	}
}
