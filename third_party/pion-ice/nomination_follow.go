// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

package ice

import (
	"context"
	"sync"
	"time"
)

// A controlled full agent upstream switches its selected pair only to a
// nominated pair of strictly higher priority (the RFC 5245 rule for
// aggressive nomination, where every checked pair is nominated). Browsers
// nominate semi-aggressively: libwebrtc puts USE-CANDIDATE on every check of
// its selected connection, on every connection while its selected one is
// unwritable, and on every connection of higher priority than its selected
// one. When a direct path dies Chrome moves to the relay pair and nominates
// it, and upstream pion keeps sending on the dead direct pair: the uplink
// recovers, the downlink does not, and Chrome, which still gets our STUN
// responses on the relay pair, stays "connected" and never asks for a
// restart. The downlink stayed dead until pion failed, 30 s later.
//
// Here a nomination is followed by consent (RFC 7675: a response to our own
// check within consentStaleAfter, two keepalive intervals, so the selected
// pair goes stale after one unanswered keepalive plus jitter):
//
//   - no switch goes to a pair that has not answered recently: it gets a
//     triggered check first, and the switch is decided on the response;
//   - a higher-priority pair that answers is followed (the upstream rule);
//   - a lower-priority pair that answers is followed once the selected pair
//     has stopped answering our keepalives. A lower-priority nomination that
//     arrives while the selected pair still answers is remembered and checked
//     again when the selected pair's consent would run out, so the switch
//     does not wait for the browser's next check on that pair.
//
// Only a pair that answered can be selected, and moving down needs the
// selected pair to be silent to our checks, so the selection does not flap.
// The deferred decision (nominateOnBindingSuccess) is one-shot: a later
// response on a pair, such as a late keepalive response on the pair just
// left, does not select it again without a new nomination.
//
// Lite agents keep the upstream rule (they must not send checks), and so
// does an agent without keepalives, whose selected pair's consent cannot be
// measured.

// nominationFollowState holds a lower-priority nomination that was ignored
// while the selected pair still answered (agent loop only, except the timer).
type nominationFollowState struct {
	pending         *CandidatePair
	pendingSelected *CandidatePair
	// seq numbers the remembered nominations, so a timer that fired for an
	// earlier one does nothing. The timer compares this, not the pairs: a
	// pair may be replaced by its signaled twin meanwhile (retarget).
	seq     uint64
	timerMu sync.Mutex // guards timer
	timer   *time.Timer
}

// retarget moves the remembered nomination from oldPair to newPair, which
// replaced it (agent.go, retargetPatchPairHolders), so the retry verifies
// the pair in the checklist and its response follows the nomination.
func (s *nominationFollowState) retarget(oldPair, newPair *CandidatePair) {
	if s.pending == oldPair {
		s.pending = newPair
	}
	if s.pendingSelected == oldPair {
		s.pendingSelected = newPair
	}
}

// pairConsentFresh reports whether a connectivity check on pair got a
// response within the agent's consent window.
func (a *Agent) pairConsentFresh(pair *CandidatePair, now time.Time) bool {
	last := pair.LastResponseReceivedAt()

	return !last.IsZero() && now.Sub(last) <= a.consentStaleAfter()
}

func (a *Agent) consentStaleAfter() time.Duration {
	return 2 * a.keepaliveInterval
}

// followNomination (agent loop) decides on a standard (non-renomination)
// USE-CANDIDATE for the succeeded pair while selected is selected. It
// returns whether to switch now, or whether to send a triggered check first
// and decide again on its response.
func (a *Agent) followNomination(pair, selected *CandidatePair, justAnswered bool) (switchNow, verify bool) {
	if a.lite || a.keepaliveInterval <= 0 {
		return selected.priority() < pair.priority(), false
	}
	now := time.Now()
	pairFresh := justAnswered || a.pairConsentFresh(pair, now)

	if selected.priority() < pair.priority() {
		return pairFresh, !pairFresh
	}
	if a.pairConsentFresh(selected, now) {
		a.rememberIgnoredNomination(pair, selected, now)

		return false, false
	}
	if !pairFresh {
		return false, true
	}
	a.log.Infof("Following nomination of lower-priority pair %s: selected pair %s stopped answering checks",
		pair, selected)

	return true, false
}

// followNominationOnResponse (agent loop) decides for a pair whose
// nomination waited for a triggered check that has just been answered.
func (a *Agent) followNominationOnResponse(pair, selected *CandidatePair) bool {
	if selected.priority() <= pair.priority() {
		return true // upstream rule; the pair has just answered
	}
	switchNow, _ := a.followNomination(pair, selected, true)

	return switchNow
}

// verifyNomination (agent loop) sends a triggered check on pair; its response
// decides on the nomination (HandleSuccessResponse).
func (a *Agent) verifyNomination(pair *CandidatePair) {
	pair.nominateOnBindingSuccess = true
	a.getSelector().PingCandidate(pair.Local, pair.Remote)
}

// rememberIgnoredNomination (agent loop) keeps the latest lower-priority
// nomination ignored while selected still answered, and arms a check for
// when selected's consent runs out.
func (a *Agent) rememberIgnoredNomination(pair, selected *CandidatePair, now time.Time) {
	state := &a.nominationFollow
	state.pending, state.pendingSelected = pair, selected
	state.seq++
	seq := state.seq
	after := selected.LastResponseReceivedAt().Add(a.consentStaleAfter()).Sub(now) + 10*time.Millisecond

	state.timerMu.Lock()
	defer state.timerMu.Unlock()
	if state.timer != nil {
		state.timer.Stop()
	}
	state.timer = time.AfterFunc(after, func() {
		// The timer fires off the agent loop; the decision must not.
		_ = a.loop.Run(a.loop, func(context.Context) { a.retryIgnoredNomination(seq) })
	})
}

// retryIgnoredNomination (agent loop): if the pair selected when nomination
// seq was remembered is still selected and has stopped answering, verify the
// remembered nomination; its response follows. The pairs are read from the
// state, not captured by the timer, as either may have been replaced since.
func (a *Agent) retryIgnoredNomination(seq uint64) {
	state := &a.nominationFollow
	if state.seq != seq || state.pending == nil {
		return // replaced by a later nomination, or already retried
	}
	pair, selected := state.pending, state.pendingSelected
	state.pending, state.pendingSelected = nil, nil
	if a.getSelectedPair() != selected || a.pairConsentFresh(selected, time.Now()) {
		return // already switched, restarted, or the selected pair answered again
	}
	a.verifyNomination(pair)
}

func (a *Agent) stopNominationFollowTimer() {
	state := &a.nominationFollow
	state.timerMu.Lock()
	defer state.timerMu.Unlock()
	if state.timer != nil {
		state.timer.Stop()
		state.timer = nil
	}
}
