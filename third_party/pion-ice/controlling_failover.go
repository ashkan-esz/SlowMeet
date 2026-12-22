// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

package ice

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"
)

// After the SFU offers an ICE restart its agent is often the controlling one
// for the rest of the call (the browser answers the restart as controlled and
// the tiebreakers decide, see ../README.md). Upstream a controlling agent
// never leaves its selected pair:
// without renomination nothing moves it, and the controlled browser cannot.
// When that pair's path died the downlink stayed on it until the agent
// failed, 30 s later, even when the browser had already moved its own
// sending to another pair (its relay) and kept checking it.
//
// Failover. When the selected pair has stopped answering keepalives
// (consent, as in nomination_follow.go), the agent looks at the
// highest-priority other pair the remote still uses (a check or application
// data arrived on it within the consent window) or that answered the last
// backup keepalive (failoverCandidate), one in use first. It then
//
//   - checks the selected pair itself again, failoverSelectedChecks times a
//     check interval apart, and treats it as dead only when none of them is
//     answered, the last one for failoverGrace (a few of its RTTs, at least
//     one check interval). On a link that only loses packets one of them
//     gets through, and after a stall of the whole link the selected pair
//     answers again; either way it stays selected;
//   - needs an answer from the other pair that is newer than the selected
//     pair's silence: the agent nominates it with a USE-CANDIDATE check and
//     switches on the response (once the selected pair is dead). Consent
//     from before does not count, however fresh: a stall of the whole link
//     that began after it has taken that pair down too. A pair checked for a
//     whole consent window without answering is passed over for one window,
//     so the next one gets its turn.
//
// Checks for this go out at most once per check interval.
//
// Failed pairs. Before a pair is selected, pingAllCandidates marks a pair
// Failed after maxBindingRequests unanswered checks (about 1.6 s with the
// defaults), for example a direct pair whose path is down during a
// restart's checks while the relay pair waits out its acceptance time. A
// Failed pair is never a failover target, so the browser's check on one
// (HandleBindingRequest in selection.go) puts it back in Waiting, as RFC
// 8445 §7.3.1.4 asks. It sends no triggered check of its own: when the pair
// is needed the failover's nominating check above is that check, and its
// response marks the pair Succeeded; a triggered check on every revival would
// be a second stream of checks outside the once-per-check-interval pacing.
// A revived pair on the other kind of path than the selected one also
// becomes eligible for the backup keepalive (backup_keepalive.go), whose
// plain check can be the one that answers first; the switch then follows
// that answer and the USE-CANDIDATE goes out right after it. Switching still
// needs the pair's own answer, so a check from the remote alone never
// selects it.
//
// Failback. A failover to a lower-priority pair is not for good: the agent
// checks the pair it left once per keepalive and moves back once that pair
// has answered every check for failbackHold (eight keepalives), so a path
// that came back (or whose keepalive answers were only lost for a moment) is
// used again, without flapping on one that answers intermittently. After
// several failovers in a row (direct, one relay, another relay) every pair left
// that outranks the selected one is checked this way, at most maxFailbackPairs
// of them, and the best that has held is used: with only the last one
// remembered the agent never returned to the direct path.

// controllingFailoverState is the failover and failback state (agent loop
// only, except the timer).
type controllingFailoverState struct {
	pending *CandidatePair // pair whose nominating check is in flight
	sentAt  time.Time      // last nominating check (any pair)
	probing map[*CandidatePair]time.Time

	selectedCheck     time.Time // first check on the stale selected pair it has not answered
	selectedCheckSent time.Time // last such check
	selectedChecks    int       // such checks sent since selectedCheck

	left []failbackPair // pairs failovers moved away from, best first

	timerMu sync.Mutex // guards timer
	timer   *time.Timer
}

// failbackPair is a pair a failover moved away from.
type failbackPair struct {
	pair    *CandidatePair
	checkAt time.Time // last failback check
	okSince time.Time // since when it has answered every check, or zero
}

// maxFailbackPairs bounds the pairs checked for a failback, and so the checks
// per keepalive.
const maxFailbackPairs = 3

func (s *controllingFailoverState) resetProbe() {
	s.pending = nil
	s.probing = nil
	s.selectedCheck = time.Time{}
	s.selectedCheckSent = time.Time{}
	s.selectedChecks = 0
}

// failoverSelectedChecks is how many checks in a row the stale selected pair
// must leave unanswered before it counts as dead. One was too few on a link
// that loses packets at random: two keepalives lost in a row make the pair
// stale, and one more lost check then moved the selection off a pair that
// worked. Measured with a fake browser on a link losing 20 % each way, on
// both paths alike: 2 to 6 selection changes in 5 minutes with one check,
// none with three, at a 2 s keepalive. SlowMeet sets 1 s
// (internal/webrtc/ice_timeouts.go), where the pair counts as stale after half
// the silence; five checks then move it less often than three did at 2 s.
const failoverSelectedChecks = 5

func (s *controllingFailoverState) resetFailback() {
	s.left = nil
}

// leave remembers selected, which a failover to pair moves away from, next to
// the pairs earlier failovers left. All of them start their hold over.
func (s *controllingFailoverState) leave(selected, pair *CandidatePair) {
	left := make([]failbackPair, 0, len(s.left)+1)
	for _, entry := range s.left {
		if entry.pair != selected && entry.pair != pair {
			left = append(left, failbackPair{pair: entry.pair})
		}
	}
	left = append(left, failbackPair{pair: selected})
	sort.SliceStable(left, func(i, j int) bool { return left[i].pair.priority() > left[j].pair.priority() })
	s.left = left
	s.keepAbove(pair)
	if len(s.left) > maxFailbackPairs {
		s.left = s.left[:maxFailbackPairs]
	}
}

// keepAbove forgets the pairs that would be no gain over selected, and those
// that have failed.
func (s *controllingFailoverState) keepAbove(selected *CandidatePair) {
	s.left = slices.DeleteFunc(s.left, func(entry failbackPair) bool {
		return entry.pair == selected || entry.pair.priority() <= selected.priority() ||
			entry.pair.state == CandidatePairStateFailed
	})
}

// retarget moves the state held for oldPair to newPair, which replaced it
// (agent.go, retargetPatchPairHolders): the probe keeps its start time, so a
// pass-over carries on, and the failback keeps the pairs it left.
func (s *controllingFailoverState) retarget(oldPair, newPair *CandidatePair) {
	if s.pending == oldPair {
		s.pending = newPair
	}
	for i := range s.left {
		if s.left[i].pair == oldPair {
			s.left[i].pair = newPair
		}
	}
	if since, ok := s.probing[oldPair]; ok {
		delete(s.probing, oldPair)
		s.probing[newPair] = since
	}
}

// unanswered reports whether pair is passed over: it has been checked for
// longer than window without a response since. It is passed over for one
// more window and then gets checked again, as its path may have come back.
func (s *controllingFailoverState) unanswered(pair *CandidatePair, now time.Time, window time.Duration) bool {
	since, ok := s.probing[pair]
	if !ok || now.Sub(since) <= window || !pair.LastResponseReceivedAt().Before(since) {
		return false
	}
	if now.Sub(since) > 2*window {
		delete(s.probing, pair)

		return false
	}

	return true
}

// resetControllingFailover (agent loop) drops the state of the session that
// ends (Restart) or of the agent (close).
func (a *Agent) resetControllingFailover() {
	state := &a.controllingFailover
	state.resetProbe()
	state.resetFailback()
	state.timerMu.Lock()
	defer state.timerMu.Unlock()
	if state.timer != nil {
		state.timer.Stop()
		state.timer = nil
	}
}

// remoteStillUses reports whether the remote sent a check or data on pair
// within the consent window.
func (a *Agent) remoteStillUses(pair *CandidatePair, now time.Time) bool {
	window := a.consentStaleAfter()
	if last := pair.LastRequestReceivedAt(); !last.IsZero() && now.Sub(last) <= window {
		return true
	}
	last := pair.Remote.LastReceived()

	return !last.IsZero() && now.Sub(last) <= window
}

// failoverCandidate reports whether pair is worth checking for a failover: the
// remote uses it, or it answered the last backup keepalive
// (backup_keepalive.go). A browser checks its unused relay connection rarely,
// so waiting for its own use of the pair held the downlink back until the
// browser had noticed the dead path as well, over a second later. The switch
// still needs a new answer from the pair.
func (a *Agent) failoverCandidate(pair *CandidatePair, now time.Time) bool {
	if a.remoteStillUses(pair, now) {
		return true
	}
	last := pair.LastResponseReceivedAt()

	return !last.IsZero() && now.Sub(last) <= backupKeepaliveInterval+a.consentStaleAfter()
}

// failoverGrace is how long a check on the stale selected pair may go
// unanswered before the pair counts as dead.
func (a *Agent) failoverGrace(selected *CandidatePair) time.Duration {
	grace := 3 * time.Duration(selected.CurrentRoundTripTime()*float64(time.Second))
	if grace < a.checkInterval {
		grace = a.checkInterval
	}
	if grace > time.Second {
		grace = time.Second
	}

	return grace
}

// failbackHold is how long a pair a failover left must answer every check
// before the agent moves back to it: eight keepalives, 8 s in SlowMeet.
func (a *Agent) failbackHold() time.Duration {
	return 8 * a.keepaliveInterval
}

// maybeFailover (agent loop) runs on every controlling tick and on every
// check the remote sends while a pair is selected.
func (s *controllingSelector) maybeFailover() {
	agent := s.agent
	if agent.lite || agent.keepaliveInterval <= 0 {
		return
	}
	state := &agent.controllingFailover
	selected := agent.getSelectedPair()
	now := time.Now()
	if selected == nil {
		state.resetProbe()
		state.resetFailback()

		return
	}
	if agent.pairConsentFresh(selected, now) {
		state.resetProbe()

		return
	}

	window := agent.consentStaleAfter()
	var best *CandidatePair
	bestUsed := false // the remote uses best now; such a pair goes first
	for _, pair := range agent.checklist {
		if pair == selected || pair.state == CandidatePairStateFailed || !agent.failoverCandidate(pair, now) ||
			state.unanswered(pair, now, window) {
			continue
		}
		used := agent.remoteStillUses(pair, now)
		if best == nil || (used && !bestUsed) || (used == bestUsed && pair.priority() > best.priority()) {
			best, bestUsed = pair, used
		}
	}
	if best == nil {
		return
	}

	// The other pair must have answered since the selected pair went quiet.
	// An older answer, however fresh its consent, says nothing about a stall
	// of the whole link that began after it: the selection moved to a pair
	// that was just as dead, and back again once the stall was over.
	if !state.selectedCheck.IsZero() && !best.LastResponseReceivedAt().Before(state.selectedCheck) {
		s.switchIfSelectedDead(best, selected, now)

		return
	}
	s.checkSelected(selected, now)
	if now.Sub(state.sentAt) < agent.checkInterval {
		return
	}
	if state.probing == nil {
		state.probing = make(map[*CandidatePair]time.Time)
	}
	if _, ok := state.probing[best]; !ok {
		state.probing[best] = now
	}
	state.pending, state.sentAt = best, now
	s.nominatePair(best)
}

// checkSelected (agent loop) gives the stale selected pair a chance to show
// it is alive: a check now (at most once per check interval), remembering
// the first one it has not answered.
func (s *controllingSelector) checkSelected(selected *CandidatePair, now time.Time) {
	state := &s.agent.controllingFailover
	if !state.selectedCheck.IsZero() && !selected.LastResponseReceivedAt().Before(state.selectedCheck) {
		state.selectedCheck = time.Time{} // answered since: start over
		state.selectedChecks = 0
	}
	if !state.selectedCheck.IsZero() && now.Sub(state.selectedCheckSent) < s.agent.checkInterval {
		return
	}
	if state.selectedCheck.IsZero() {
		state.selectedCheck = now
	}
	state.selectedCheckSent = now
	state.selectedChecks++
	s.PingCandidate(selected.Local, selected.Remote)
}

// selectedDead (agent loop) reports whether the stale selected pair has left
// failoverSelectedChecks checks in a row unanswered, the last of them for the
// grace period.
func (s *controllingSelector) selectedDead(selected *CandidatePair, now time.Time) bool {
	state := &s.agent.controllingFailover

	return state.selectedChecks >= failoverSelectedChecks &&
		selected.LastResponseReceivedAt().Before(state.selectedCheck) &&
		now.Sub(state.selectedCheckSent) >= s.agent.failoverGrace(selected)
}

// switchIfSelectedDead (agent loop) moves to pair, which has answered, once
// the selected pair counts as dead (selectedDead). Before that it sends the
// selected pair's next check, if one is due, and decides again when that
// check is due to be followed by another or, after the last, when its grace
// period ends. The decision comes before the next check, so a check sent
// here never puts off a failover that is already due.
func (s *controllingSelector) switchIfSelectedDead(pair, selected *CandidatePair, now time.Time) {
	agent := s.agent
	state := &agent.controllingFailover
	if s.selectedDead(selected, now) {
		s.failoverTo(pair, selected)
		s.nominatePair(pair) // tell the remote which pair we now use

		return
	}
	s.checkSelected(selected, now)
	wait := agent.checkInterval
	if state.selectedChecks >= failoverSelectedChecks {
		wait = agent.failoverGrace(selected)
	}
	after := state.selectedCheckSent.Add(wait).Sub(now) + 5*time.Millisecond
	if after < 5*time.Millisecond {
		after = 5 * time.Millisecond
	}
	state.timerMu.Lock()
	defer state.timerMu.Unlock()
	if state.timer != nil {
		state.timer.Stop()
	}
	state.timer = time.AfterFunc(after, func() {
		// The timer fires off the agent loop; the decision must not.
		_ = agent.loop.Run(agent.loop, func(context.Context) {
			if sel, ok := agent.getSelector().(*controllingSelector); ok {
				sel.maybeFailover()
			}
		})
	})
}

// failoverOnResponse (agent loop) handles the response to a USE-CANDIDATE
// check on pair while another pair is selected.
func (s *controllingSelector) failoverOnResponse(pair *CandidatePair) {
	agent := s.agent
	state := &agent.controllingFailover
	if state.pending != pair {
		return
	}
	state.pending = nil
	selected := agent.getSelectedPair()
	now := time.Now()
	if selected == nil || selected == pair || agent.pairConsentFresh(selected, now) {
		return // the selected pair answered again meanwhile
	}
	s.switchIfSelectedDead(pair, selected, now)
}

func (s *controllingSelector) failoverTo(pair, selected *CandidatePair) {
	s.log.Infof("Selected pair %s stopped answering checks; switching to %s, which answers",
		selected, pair)
	state := &s.agent.controllingFailover
	state.resetProbe()
	state.leave(selected, pair)
	pair.nominated = true
	s.agent.setSelectedPair(pair)
}

// maybeFailback (agent loop) runs on every controlling tick while a pair is
// selected: it checks the pairs failovers left and moves to the best of them
// that has answered every check for failbackHold.
func (s *controllingSelector) maybeFailback() {
	agent := s.agent
	state := &agent.controllingFailover
	selected := agent.getSelectedPair()
	if len(state.left) == 0 {
		return
	}
	if selected == nil {
		state.resetFailback()

		return
	}
	state.keepAbove(selected)
	now := time.Now()
	if !agent.pairConsentFresh(selected, now) {
		return // a failover from the current pair comes first
	}
	for i := range state.left {
		left := &state.left[i]
		// The ticks come a keepalive interval apart, but a new remote
		// candidate forces one in between (requestConnectivityCheck). The
		// check sent on the last tick may then still be in flight: judging it
		// unanswered would restart the hold, and a second check would break
		// the one-per-keepalive pacing. Such a tick leaves the pair alone.
		if !left.checkAt.IsZero() && now.Sub(left.checkAt) < agent.keepaliveInterval/2 {
			continue
		}
		if !left.checkAt.IsZero() {
			if left.pair.LastResponseReceivedAt().Before(left.checkAt) {
				left.okSince = time.Time{}
			} else if left.okSince.IsZero() {
				left.okSince = left.checkAt
			}
		}
		if !left.okSince.IsZero() && now.Sub(left.okSince) >= agent.failbackHold() {
			pair := left.pair
			s.log.Infof("Pair %s answered checks for %s again; switching back from %s",
				pair, agent.failbackHold(), selected)
			state.keepAbove(pair) // the better ones are still waited for
			pair.nominated = true
			agent.setSelectedPair(pair)
			s.nominatePair(pair)

			return
		}
		left.checkAt = now
		s.PingCandidate(left.pair.Local, left.pair.Remote)
	}
}
