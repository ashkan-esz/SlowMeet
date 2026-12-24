// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

package ice

import (
	"cmp"
	"context"
	"slices"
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
//     answered for failoverGrace (a few of its RTTs, at least one check
//     interval) after the last, plus slowLinkPatience on a slow link. The
//     checks go on meanwhile without starting that time over: they used to,
//     and with a round trip of 200 ms the browser's own checks on the relay
//     kept the agent on a dead pair for good. On a link that only loses
//     packets one of them
//     gets through, and after a stall of the whole link the selected pair
//     answers again; either way it stays selected;
//   - needs an answer from the other pair that is newer than the selected
//     pair's silence: the agent nominates it with a USE-CANDIDATE check and
//     switches on the response (once the selected pair is dead). Consent
//     from before does not count, however fresh: a stall of the whole link
//     that began after it has taken that pair down too. A pair checked for a
//     whole consent window without answering is passed over for one window,
//     so the next one gets its turn. Meanwhile the best pair of each other
//     path gets a plain check too (checkOtherPaths), and the best pair that
//     has answered since the selected pair went quiet is the one switched to:
//     when all of the client's UDP dies, a relay over TCP does not wait for
//     the relay over UDP to be passed over.
//
// Checks for this go out at most once per check interval on each pair, and a
// timer repeats them at that interval until a pair answers: left to the next
// keepalive tick, one lost check put the failover off by up to a keepalive.
// The same timer starts all this when the selected pair's consent runs out
// (watchSelected), and before that checks the pair again as soon as an answer is
// overdue, so the decision is both earlier and based on more checks.
//
// Controlled role. The same failover runs, with plain checks, while the browser
// controls. nomination_follow.go moves the selection on the browser's
// nomination, but Chrome puts USE-CANDIDATE only on the check after the one that
// made it move, 2.7 s later, and sends its own media on the new pair all that
// time; the downlink came back 6.4 s after the direct path died. The agent only
// chooses where it sends: libwebrtc, itself controlled, also moves to the pair
// it receives on, and takes media on any pair. There is no failback here. The
// browser nominates its selected pair with every check, and
// nomination_follow.go goes back to a better pair on that once it answers.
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
// remembered the agent never returned to the direct path. When there are more,
// those that answered a check lately are kept first, so pairs whose path is gone
// for good cannot keep out one that works.
//
// Return from a relay nobody failed over to. A restart during a short outage of
// the direct path, or one whose first direct checks were lost, selects the relay
// pair, and upstream a controlling agent stays there for the rest of the call.
// While a relay pair is selected, the best direct pair that outranks it and has
// answered a check lately (backup_keepalive.go sends one every 10 s) is treated
// like a pair a failover left (adoptDirectPair).
//
// Backoff. Some networks let a fresh direct UDP flow work for a few seconds and
// then drop it. When a pair the agent moved back to dies within
// returnProvenAfter, the hold before the next return doubles, up to
// failbackHold << maxReturnPenalty; a pair that lasts longer clears it, and so
// does a Restart.

// controllingFailoverState is the failover and failback state (agent loop
// only, except the timer).
type controllingFailoverState struct {
	pending *CandidatePair // pair whose nominating check is in flight
	sentAt  time.Time      // last nominating check (any pair)
	probing map[*CandidatePair]time.Time

	selectedCheck     time.Time // first check on the stale selected pair it has not answered
	selectedCheckSent time.Time // last such check
	selectedChecks    int       // such checks sent since selectedCheck
	graceFrom         time.Time // since when all those checks are out and a backup has answered
	overdueSent       time.Time // last check sent because the selected pair's answer is overdue

	left []failbackPair // pairs to move back to, best first

	returned      *CandidatePair // the pair last moved back to, while selected
	returnedAt    time.Time
	returnPenalty int // returns in a row that did not last

	timerMu sync.Mutex // guards timer
	timer   *time.Timer
}

// failbackPair is a pair to move back to: one a failover moved away from, or a
// direct pair adopted while a relay is selected.
type failbackPair struct {
	pair    *CandidatePair
	adopted bool
	checkAt time.Time // last failback check
	okSince time.Time // since when it has answered every check, or zero
}

// maxFailbackPairs bounds the pairs checked for a failback, and so the checks
// per keepalive.
const maxFailbackPairs = 3

const (
	// returnProvenAfter is how long a pair the agent moved back to must last to
	// count as recovered.
	returnProvenAfter = time.Minute
	// maxReturnPenalty bounds the doubling of the hold: 8 s to 256 s.
	maxReturnPenalty = 5
)

func (s *controllingFailoverState) resetProbe() {
	s.pending = nil
	s.probing = nil
	s.selectedCheck = time.Time{}
	s.selectedCheckSent = time.Time{}
	s.selectedChecks = 0
	s.graceFrom = time.Time{}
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
	s.returned = nil
	s.returnedAt = time.Time{}
	s.returnPenalty = 0
}

// noteReturnEnded sets the backoff when a failover leaves selected: one step
// more if that is the pair last moved back to and it did not last, none if it
// lasted. Leaving any other pair (the relay used meanwhile) changes nothing.
func (s *controllingFailoverState) noteReturnEnded(selected *CandidatePair, now time.Time) {
	if s.returned != selected {
		return
	}
	s.returned = nil
	if now.Sub(s.returnedAt) >= returnProvenAfter {
		s.returnPenalty = 0
	} else if s.returnPenalty < maxReturnPenalty {
		s.returnPenalty++
	}
}

// leave remembers selected, which a failover to pair moves away from, next to
// the pairs earlier failovers left. All of them start their hold over.
func (s *controllingFailoverState) leave(selected, pair *CandidatePair) {
	left := make([]failbackPair, 0, len(s.left)+1)
	for _, entry := range s.left {
		if entry.pair != selected && entry.pair != pair {
			left = append(left, failbackPair{pair: entry.pair, adopted: entry.adopted})
		}
	}
	s.left = append(left, failbackPair{pair: selected})
	s.keepAbove(pair)
}

// boundLeft (agent loop) orders the pairs to move back to best first and keeps
// maxFailbackPairs of them, those that answered a check lately before others.
func (a *Agent) boundLeft(now time.Time) {
	state := &a.controllingFailover
	byPriority := func(x, y failbackPair) int { return cmp.Compare(y.pair.priority(), x.pair.priority()) }
	slices.SortStableFunc(state.left, byPriority)
	if len(state.left) <= maxFailbackPairs {
		return
	}
	slices.SortStableFunc(state.left, func(x, y failbackPair) int {
		xLately, yLately := a.answeredLately(x.pair, now), a.answeredLately(y.pair, now)
		switch {
		case xLately == yLately:
			return 0
		case xLately:
			return -1
		default:
			return 1
		}
	})
	state.left = state.left[:maxFailbackPairs]
	slices.SortStableFunc(state.left, byPriority)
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
	if s.returned == oldPair {
		s.returned = newPair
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

	return a.answeredLately(pair, now)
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
// before the agent moves back to it: eight keepalives, 8 s in SlowMeet, doubled
// for each return in a row that did not last.
func (a *Agent) failbackHold() time.Duration {
	return 8 * a.keepaliveInterval << a.controllingFailover.returnPenalty
}

// answeredLately reports whether pair has answered a check within the time an
// answered backup keepalive covers.
func (a *Agent) answeredLately(pair *CandidatePair, now time.Time) bool {
	last := pair.LastResponseReceivedAt()

	return !last.IsZero() && now.Sub(last) <= backupKeepaliveInterval+a.consentStaleAfter()
}

// adoptDirectPair (agent loop) makes the best direct pair that outranks the
// selected relay pair and has answered lately one to move back to. An adopted
// pair that stops answering is dropped again, so it is checked every keepalive
// only while it works and costs no more than its backup keepalive otherwise.
func (a *Agent) adoptDirectPair(selected *CandidatePair, now time.Time) {
	state := &a.controllingFailover
	state.left = slices.DeleteFunc(state.left, func(entry failbackPair) bool {
		return entry.adopted && !a.answeredLately(entry.pair, now)
	})
	if !backupPathOf(selected).relay {
		return
	}
	var best *CandidatePair
	for _, pair := range a.checklist {
		if pair.state != CandidatePairStateSucceeded || backupPathOf(pair).relay ||
			pair.priority() <= selected.priority() || !a.answeredLately(pair, now) {
			continue
		}
		if best == nil || pair.priority() > best.priority() {
			best = pair
		}
	}
	if best == nil || slices.ContainsFunc(state.left, func(entry failbackPair) bool { return entry.pair == best }) {
		return
	}
	state.left = append(state.left, failbackPair{pair: best, adopted: true})
	a.boundLeft(now)
}

// failoverCheck (agent loop) checks pair for a failover. A controlling agent
// nominates it with that check; a controlled one must not send USE-CANDIDATE.
func (a *Agent) failoverCheck(pair *CandidatePair) {
	if s, ok := a.getSelector().(*controllingSelector); ok {
		s.nominatePair(pair)

		return
	}
	a.getSelector().PingCandidate(pair.Local, pair.Remote)
}

// maybeFailover (agent loop) runs on every tick, in either role, and on every
// check the remote sends while a pair is selected.
func (a *Agent) maybeFailover() {
	if a.lite || a.keepaliveInterval <= 0 {
		return
	}
	state := &a.controllingFailover
	selected := a.getSelectedPair()
	now := time.Now()
	if selected == nil {
		state.resetProbe()
		state.resetFailback()

		return
	}
	if a.pairConsentFresh(selected, now) {
		state.resetProbe()
		a.watchSelected(selected, now)

		return
	}

	window := a.consentStaleAfter()
	var best *CandidatePair
	bestUsed := false // the remote uses best now; such a pair goes first
	bestAnswered := false
	for _, pair := range a.checklist {
		if pair == selected || pair.state == CandidatePairStateFailed || !a.failoverCandidate(pair, now) ||
			state.unanswered(pair, now, window) {
			continue
		}
		// The other pair must have answered since the selected pair went quiet.
		// An older answer, however fresh its consent, says nothing about a stall
		// of the whole link that began after it: the selection moved to a pair
		// that was just as dead, and back again once the stall was over.
		answered := !state.selectedCheck.IsZero() && !pair.LastResponseReceivedAt().Before(state.selectedCheck)
		used := a.remoteStillUses(pair, now)
		var better bool
		switch {
		case best == nil:
			better = true
		case answered != bestAnswered:
			better = answered
		case used != bestUsed:
			better = used
		default:
			better = pair.priority() > best.priority()
		}
		if better {
			best, bestUsed, bestAnswered = pair, used, answered
		}
	}
	if best == nil {
		return
	}
	if bestAnswered {
		a.switchIfSelectedDead(best, selected, now)

		return
	}
	a.checkSelected(selected, now)
	if now.Sub(state.sentAt) < a.checkInterval {
		return
	}
	if state.probing == nil {
		state.probing = make(map[*CandidatePair]time.Time)
	}
	if _, ok := state.probing[best]; !ok {
		state.probing[best] = now
	}
	state.pending, state.sentAt = best, now
	a.failoverCheck(best)
	a.checkOtherPaths(best, selected, now)
	// Any of these checks, or its answer, may be lost: look again when the
	// next is due, not at the next keepalive tick.
	a.scheduleFailover(a.checkInterval + failoverTimerSlack)
}

// checkOtherPaths (agent loop) sends a plain check on the best failover
// candidate of each path other than best's, at most backupKeepaliveMaxPairs
// paths with it. Nothing is nominated: maybeFailover picks among the pairs that
// answered.
func (a *Agent) checkOtherPaths(best, selected *CandidatePair, now time.Time) {
	var others []*CandidatePair
	for _, pair := range a.checklist {
		if pair == selected || pair.state == CandidatePairStateFailed || !a.failoverCandidate(pair, now) {
			continue
		}
		others = append(others, pair)
	}
	slices.SortStableFunc(others, func(x, y *CandidatePair) int { return cmp.Compare(y.priority(), x.priority()) })
	checked := append(make([]backupPath, 0, backupKeepaliveMaxPairs), backupPathOf(best))
	for _, pair := range others {
		if len(checked) == backupKeepaliveMaxPairs {
			return
		}
		path := backupPathOf(pair)
		if slices.Contains(checked, path) {
			continue
		}
		checked = append(checked, path)
		a.getSelector().PingCandidate(pair.Local, pair.Remote)
	}
}

// failoverTimerSlack puts the failover's timer just past the moment it waits
// for, so the check due then is not found a moment too early.
const failoverTimerSlack = 5 * time.Millisecond

// scheduleFailover (agent loop) runs maybeFailover again after the given time,
// replacing any earlier schedule. It ends by itself: maybeFailover arms it again
// only while the selected pair is stale and another could take over.
func (a *Agent) scheduleFailover(after time.Duration) {
	if a.loop == nil {
		return // only in upstream's tests, which drive a bare Agent by hand
	}
	state := &a.controllingFailover
	state.timerMu.Lock()
	defer state.timerMu.Unlock()
	if state.timer != nil {
		state.timer.Stop()
	}
	state.timer = time.AfterFunc(after, func() {
		// The timer fires off the agent loop; the decision must not.
		_ = a.loop.Run(a.loop, func(context.Context) {
			a.maybeFailover()
		})
	})
}

// checkSelected (agent loop) gives the stale selected pair a chance to show
// it is alive: a check now (at most once per check interval), remembering
// the first one it has not answered.
func (a *Agent) checkSelected(selected *CandidatePair, now time.Time) {
	state := &a.controllingFailover
	if !state.selectedCheck.IsZero() && !selected.LastResponseReceivedAt().Before(state.selectedCheck) {
		state.selectedCheck = time.Time{} // answered since: start over
		state.selectedChecks = 0
		state.graceFrom = time.Time{}
	}
	if !state.selectedCheck.IsZero() && now.Sub(state.selectedCheckSent) < a.checkInterval {
		return
	}
	if state.selectedCheck.IsZero() {
		state.selectedCheck = now
	}
	state.selectedCheckSent = now
	state.selectedChecks++
	a.getSelector().PingCandidate(selected.Local, selected.Remote)
}

// selectedDead (agent loop) reports whether the stale selected pair has left
// failoverSelectedChecks checks in a row unanswered, and all since for the
// grace period.
func (a *Agent) selectedDead(selected *CandidatePair, now time.Time) bool {
	state := &a.controllingFailover
	grace := a.failoverGrace(selected) + slowLinkPatience(selected)

	return state.selectedChecks >= failoverSelectedChecks &&
		selected.LastResponseReceivedAt().Before(state.selectedCheck) &&
		!state.graceFrom.IsZero() && now.Sub(state.graceFrom) >= grace
}

// switchIfSelectedDead (agent loop) moves to pair, which has answered, once
// the selected pair counts as dead (selectedDead). Before that it sends the
// selected pair's next check, if one is due, and decides again when that
// check is due to be followed by another or, after the last, when its grace
// period ends. The decision comes before the next check, so a check sent
// here never puts off a failover that is already due.
func (a *Agent) switchIfSelectedDead(pair, selected *CandidatePair, now time.Time) {
	state := &a.controllingFailover
	if a.selectedDead(selected, now) {
		a.failoverTo(pair, selected)
		a.failoverCheck(pair) // tell the remote which pair we now use

		return
	}
	a.checkSelected(selected, now)
	next := state.selectedCheckSent.Add(a.checkInterval)
	if state.selectedChecks >= failoverSelectedChecks {
		if state.graceFrom.IsZero() {
			state.graceFrom = now
		}
		// The checks go on during the grace period without starting it over.
		if end := state.graceFrom.Add(a.failoverGrace(selected) + slowLinkPatience(selected)); end.Before(next) {
			next = end
		}
	}
	a.scheduleFailover(max(next.Sub(now), 0) + failoverTimerSlack)
}

// failoverOnResponse (agent loop) handles the response to a failoverCheck on
// pair while another pair is selected.
func (a *Agent) failoverOnResponse(pair *CandidatePair) {
	state := &a.controllingFailover
	if state.pending != pair {
		return
	}
	state.pending = nil
	selected := a.getSelectedPair()
	now := time.Now()
	if selected == nil || selected == pair || a.pairConsentFresh(selected, now) {
		return // the selected pair answered again meanwhile
	}
	a.switchIfSelectedDead(pair, selected, now)
}

func (a *Agent) failoverTo(pair, selected *CandidatePair) {
	role := "controlled"
	if _, ok := a.getSelector().(*controllingSelector); ok {
		role = "controlling"
	}
	a.log.Infof("Selected pair %s stopped answering checks; switching to %s, which answers (%s agent)",
		selected, pair, role)
	state := &a.controllingFailover
	state.resetProbe()
	now := time.Now()
	state.noteReturnEnded(selected, now)
	state.leave(selected, pair)
	a.boundLeft(now)
	pair.nominated = true
	a.setSelectedPair(pair)
}

// maybeFailback (agent loop) runs on every controlling tick while a pair is
// selected: it checks the pairs failovers left, and a direct pair that answers
// while a relay is selected, and moves to the best of them that has answered
// every check for failbackHold.
func (s *controllingSelector) maybeFailback() {
	agent := s.agent
	state := &agent.controllingFailover
	selected := agent.getSelectedPair()
	if agent.lite || agent.keepaliveInterval <= 0 {
		return
	}
	if selected == nil {
		state.resetFailback()

		return
	}
	now := time.Now()
	agent.adoptDirectPair(selected, now)
	state.keepAbove(selected)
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
			s.log.Infof("Pair %s answered checks for %s; switching back from %s",
				pair, agent.failbackHold(), selected)
			state.returned, state.returnedAt = pair, now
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

// watchSelected (agent loop) looks after a selected pair whose consent is
// fresh but whose last answer is getting old: it checks the pair again once an
// answer is overdue, and decides as soon as the consent runs out instead of at
// the tick after. An answer cancels it (selectedAnswered).
func (a *Agent) watchSelected(selected *CandidatePair, now time.Time) {
	state := &a.controllingFailover
	last := selected.LastResponseReceivedAt()
	if now.Sub(last) <= a.keepaliveInterval/2 {
		return
	}
	stale := last.Add(a.consentStaleAfter())
	rtt := time.Duration(selected.CurrentRoundTripTime() * float64(time.Second))
	next := last.Add(a.keepaliveInterval + max(a.checkInterval, 2*rtt))
	if !now.Before(next) {
		if now.Sub(state.overdueSent) >= a.checkInterval {
			state.overdueSent = now
			a.getSelector().PingCandidate(selected.Local, selected.Remote)
		}
		next = state.overdueSent.Add(a.checkInterval)
	}
	if next.After(stale) {
		next = stale
	}
	a.scheduleFailover(max(next.Sub(now), 0) + failoverTimerSlack)
}

// selectedAnswered (agent loop) drops the pending failover look when the
// selected pair answers a check.
func (a *Agent) selectedAnswered(pair *CandidatePair) {
	if pair != a.getSelectedPair() {
		return
	}
	state := &a.controllingFailover
	state.timerMu.Lock()
	defer state.timerMu.Unlock()
	if state.timer != nil {
		state.timer.Stop()
	}
}

// slowLinkPatience is how much longer a selected pair with a long round trip
// may stay silent before the agent leaves it. An outage of about three seconds
// there is mostly over before a move to another path pays off. A pair with a
// round trip up to 100 ms gets nothing extra.
func slowLinkPatience(selected *CandidatePair) time.Duration {
	rtt := time.Duration(selected.CurrentRoundTripTime() * float64(time.Second))

	return min(max(6*(rtt-100*time.Millisecond), 0), time.Second)
}
