// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

package ice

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
