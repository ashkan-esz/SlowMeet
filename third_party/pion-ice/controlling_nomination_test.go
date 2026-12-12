// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build !js

package ice

// Guards for controlling_nomination.go: a controlling agent with no selected
// pair gives up a nomination that goes unanswered and keeps checking the
// other pairs meanwhile.

import (
	"testing"
	"time"

	"github.com/pion/stun/v4"
)

// newCNUnit is newCFUnit with no pair selected yet and the acceptance waits
// over, as in the checks after a restart the SFU offered.
func newCNUnit(t *testing.T) *cfUnit {
	t.Helper()
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		u.agent.setSelectedPair(nil)
		u.sel.startTime = time.Now().Add(-time.Minute)
	})

	return u
}

// The pion side of a direct path answered its first check, so the
// controlling agent nominated it, and then its USE-CANDIDATE checks go
// unanswered (the path died). Within the timeout the nomination stands;
// after it the pair is given up and the relay pair, which answered, is
// nominated and selected.
func TestControllingNominationGivesUpUnansweredPair(t *testing.T) {
	u := newCNUnit(t)
	legacyTestOnLoop(t, u.agent, func() { u.sel.ContactCandidates() })
	if cfReadUseCandidate(t, u.directPeer, time.Second) == nil {
		t.Fatal("precondition: the direct pair was not nominated")
	}

	legacyTestOnLoop(t, u.agent, func() {
		// Restart the count so a slow run (-race, a loaded machine) cannot
		// let the timeout pass between the two calls.
		u.sel.nominatedAt = time.Now()
		u.sel.ContactCandidates()
	})
	if cfReadUseCandidate(t, u.directPeer, time.Second) == nil {
		t.Fatal("the nomination was not repeated within the timeout")
	}
	if cfReadUseCandidate(t, u.relayPeer, 50*time.Millisecond) != nil {
		t.Fatal("nominated the relay pair while the direct pair's nomination was still within the timeout")
	}

	var state CandidatePairState
	var nominated bool
	legacyTestOnLoop(t, u.agent, func() {
		// The timeout ran out: nominated that long ago, last answered before.
		timeout := u.agent.nominationAnswerTimeout()
		u.sel.nominatedAt = time.Now().Add(-timeout)
		cfAge(u.direct, timeout+time.Millisecond, -1)
		u.sel.ContactCandidates()
		state, nominated = u.direct.state, u.direct.nominated
	})
	if state != CandidatePairStateFailed || nominated {
		t.Fatalf("given-up direct pair: state %s, nominated %v; want failed, not nominated", state, nominated)
	}
	req := cfReadUseCandidate(t, u.relayPeer, time.Second)
	if req == nil {
		t.Fatal("the relay pair was not nominated after the direct pair's nomination went unanswered")
	}
	u.respond(t, req, u.remoteRelay)
	if !u.waitSelected(u.relay) {
		t.Fatalf("selected %v, want the relay pair", u.selected())
	}
}

// A candidate trickled while a nomination is pending gets checked, so it is
// there to be nominated if the pending nomination is given up.
func TestControllingNominationKeepsCheckingNewPairs(t *testing.T) {
	u := newCNUnit(t)
	legacyTestOnLoop(t, u.agent, func() { u.sel.ContactCandidates() })
	if cfReadUseCandidate(t, u.directPeer, time.Second) == nil {
		t.Fatal("precondition: the direct pair was not nominated")
	}

	added, addedPeer := followTestRemote(t, true)
	legacyTestOnLoop(t, u.agent, func() {
		u.sel.nominatedAt = time.Now() // the nomination still stands however slow the run
		u.agent.addRemoteCandidate(added)
		u.sel.ContactCandidates()
	})
	req, _ := followTestReadCheck(addedPeer, time.Second)
	if req == nil {
		t.Fatal("the pair added while the nomination was pending got no check")
	}
	if req.Contains(stun.AttrUseCandidate) {
		t.Fatal("the added pair was nominated before it answered")
	}
	if cfReadUseCandidate(t, u.directPeer, time.Second) == nil {
		t.Fatal("the pending nomination was not repeated")
	}
}

// Over the wire, with the agent's own ticker: pion's USE-CANDIDATE checks on
// the direct path are lost while its plain checks were answered. The agent
// must move on to the relay pair and select it instead of nominating the
// direct pair until it fails.
func TestControllingNominationWireMovesOnFromUnansweredPair(t *testing.T) {
	relayWait := 100 * time.Millisecond
	browser, _ := newWireSetupOptions(t, 100*time.Millisecond, true, wireSetupOptions{
		relayAcceptanceMinWait: &relayWait,
		beforeChecks:           func(b *wireBrowser) { b.direct.noAnswerUC.Store(true) },
	})

	took := wireWaitFor(t, 3*time.Second, "relay pair selected",
		func() bool { return browser.selectedPath() == browser.relay })
	t.Logf("relay pair selected %v after the checks started", took)
	if browser.direct.gotUseCand.Load() == 0 {
		t.Fatal("precondition: the direct pair was never nominated")
	}
	if state := browser.pairState(browser.direct); state != CandidatePairStateFailed {
		t.Fatalf("direct pair %s, want failed", state)
	}
}
