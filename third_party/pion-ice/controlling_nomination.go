// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

package ice

import "time"

// Before a pair is selected, a controlling agent upstream nominates the best
// pair that has answered a check and then only re-sends USE-CANDIDATE on
// that one pair, every check interval, until it answers. It never gives the
// nomination up and stops checking every other pair. When the nominated
// pair's path died between its first answer and the answer to the
// USE-CANDIDATE (a direct path that polices STUN, where a fresh flow works
// for a moment; with ice_acceptance.go a direct pair is nominated right
// after its first answer), nothing was ever selected: pairs still Waiting,
// or added later by a trickled or peer-reflexive candidate, got no checks,
// and controlling_failover.go acts only on a selected pair. The downlink had
// no path until the agent failed, 30 s later, while the browser, whose own
// checks were still answered, saw a working connection and did not restart.
//
// The patch keeps checking the other pairs while a nomination is pending
// (ContactCandidates in selection.go), and gives the nomination up when the
// nominated pair has not answered for as long as pingAllCandidates checks a
// pair before it marks it Failed, counted from its first USE-CANDIDATE or
// from a later answer to an earlier check: the pair is marked Failed and the
// same tick then nominates the best pair that has answered, if any. A browser check on
// the given-up pair puts it back in Waiting (HandleBindingRequest), so it is
// checked again and can be nominated again once it answers. Nothing changes
// once a pair is selected, and the acceptance waits still apply to the next
// nomination.

// nominationAnswerTimeout is how long a nominated pair may leave its
// USE-CANDIDATE checks unanswered before the nomination is given up: as long
// as pingAllCandidates gives an unanswered pair (about 1.6 s with the
// defaults).
func (a *Agent) nominationAnswerTimeout() time.Duration {
	return time.Duration(int64(a.maxBindingRequests)+1) * a.checkInterval
}

// dropUnansweredNomination (agent loop) gives up the pending nomination when
// the nominated pair has answered nothing for nominationAnswerTimeout since
// its first USE-CANDIDATE, or since a later answer to an earlier check. It
// runs before ContactCandidates picks a branch, so the same call nominates
// the next pair. Only before a pair is selected: the answer to a
// USE-CANDIDATE selects the pair.
func (s *controllingSelector) dropUnansweredNomination() {
	pair := s.nominatedPair
	if pair == nil || s.agent.getSelectedPair() != nil {
		return
	}
	now := time.Now()
	if s.nominatedAt.IsZero() {
		s.nominatedAt = now // nominated by a path that set no time: start counting now

		return
	}
	since := s.nominatedAt
	if last := pair.LastResponseReceivedAt(); last.After(since) {
		since = last // a late answer to an earlier check: the path still works
	}
	if now.Sub(since) < s.agent.nominationAnswerTimeout() {
		return
	}
	s.log.Infof("Nominated pair %s left USE-CANDIDATE unanswered for %s; nominating another pair",
		pair, now.Sub(s.nominatedAt))
	pair.state = CandidatePairStateFailed
	pair.nominated = false
	s.nominatedPair = nil
	s.nominatedAt = time.Time{}
}
