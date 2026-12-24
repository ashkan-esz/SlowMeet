// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build !js

package ice

// Wire-level guards for controlling_failover.go: the SFU's agent is
// controlling (as after an ICE restart it offered) and the fake browser of
// nomination_follow_wire_test.go is controlled, so it checks its pairs but
// never nominates.

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/logging"
	"github.com/pion/stun/v4"
)

// connectControlling waits for the agent to nominate and select the direct
// pair by itself, then lets a call run so the relay pair's last response is
// old, as it is in a call (only the selected pair gets keepalives).
func (b *wireBrowser) connectControlling(keepalive time.Duration) {
	b.t.Helper()
	wireWaitFor(b.t, 2*time.Second, "direct pair selected by the controlling agent",
		func() bool { return b.selectedPath() == b.direct })
	wireWaitFor(b.t, 2*time.Second, "relay pair checked", func() bool {
		pair := b.pair(b.relay)

		return pair != nil && !pair.LastResponseReceivedAt().IsZero()
	})
	time.Sleep(4 * keepalive)
}

// runControlledBrowser emulates a controlled libwebrtc that moved its own
// sending to the relay: it checks the given paths (no USE-CANDIDATE) and
// sends media on the relay.
func (b *wireBrowser) runControlledBrowser(stop <-chan struct{}, interval time.Duration, paths ...*wirePath) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			for _, path := range paths {
				b.check(path, false)
			}
			b.sendMedia(b.relay)
		}
	}
}

// The direct path dies both ways. The browser keeps checking its relay pair
// and sends there; the controlling agent must move its selection, and so its
// media, to the relay once its keepalives on the direct pair go unanswered,
// and nominate the relay pair to the browser.
func TestControllingFailoverAfterDirectPathDies(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, conn := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	directPair := browser.pair(browser.direct)

	var switchedAt atomic.Value
	if err := browser.agent.OnSelectedCandidatePairChange(func(Candidate, Candidate) {
		switchedAt.Store(time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 50*time.Millisecond, browser.relay)

	took := wireWaitFor(t, 20*keepalive, "relay pair selected after the direct path died",
		func() bool { return browser.selectedPath() == browser.relay })
	t.Logf("switched to relay %v after the cut (consent window %v)", took, 2*keepalive)
	wireWaitFor(t, time.Second, "selected-pair change notified", func() bool { return switchedAt.Load() != nil })
	silent := switchedAt.Load().(time.Time).Sub(directPair.LastResponseReceivedAt()) //nolint:forcetypeassert
	if silent < 2*keepalive {
		t.Fatalf("switched when the direct pair had been silent for %v, inside the consent window %v",
			silent, 2*keepalive)
	}
	if browser.relay.gotUseCand.Load() == 0 {
		t.Fatal("the relay pair was never nominated to the browser")
	}

	before := browser.relay.media.Load()
	for range 10 {
		if _, err := conn.Write([]byte{0x80, 0x60, 0, 2}); err != nil {
			t.Fatal(err)
		}
	}
	wireWaitFor(t, time.Second, "media from the agent on the relay path",
		func() bool { return browser.relay.media.Load() >= before+10 })
}

// While the selected direct pair answers, the browser's checks and media on
// the relay pair change nothing.
func TestControllingFailoverStaysWhileSelectedAnswers(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	useCandBefore := browser.relay.gotUseCand.Load()
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 50*time.Millisecond, browser.direct, browser.relay)

	deadline := time.Now().Add(10 * keepalive)
	for time.Now().Before(deadline) {
		if browser.selectedPath() != browser.direct {
			t.Fatal("left a selected pair that still answers")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := browser.relay.gotUseCand.Load() - useCandBefore; got != 0 {
		t.Fatalf("%d nominations of the relay pair while the direct pair answered", got)
	}
}

// A pair the browser sends on but whose checks go unanswered (no consent) is
// never selected, and checking it is rate-limited, not a busy loop.
func TestControllingFailoverNeedsConsent(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	browser.relay.noAnswer.Store(true)
	useCandBefore := browser.relay.gotUseCand.Load()
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 2*time.Millisecond, browser.relay)

	window := 10 * keepalive
	deadline := time.Now().Add(window)
	for time.Now().Before(deadline) {
		if browser.selectedPath() == browser.relay {
			t.Fatal("selected a pair that never answered")
		}
		time.Sleep(5 * time.Millisecond)
	}
	sent := browser.relay.gotUseCand.Load() - useCandBefore
	if sent == 0 {
		t.Fatal("the relay pair was never checked")
	}
	// At most one check per check interval (20 ms in newWireSetupRole), even
	// with the browser's checks arriving every 2 ms.
	if limit := int64(window/(20*time.Millisecond)) + 5; sent > limit {
		t.Fatalf("%d nominating checks on the unanswering relay pair in %v, want at most %d", sent, window, limit)
	}

	// The relay starts answering: the failover completes.
	browser.relay.noAnswer.Store(false)
	wireWaitFor(t, 20*keepalive, "relay pair selected once it answers",
		func() bool { return browser.selectedPath() == browser.relay })
}

// Only the downlink of the direct path dies: the browser still sends checks
// and media on it. The agent moves to the relay and stays there: the direct
// pair is used by the browser but the relay pair answers, so nothing moves
// the selection back.
func TestControllingFailoverNoFlapOnHalfDeadDirectPath(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	var changes atomic.Int64
	if err := browser.agent.OnSelectedCandidatePairChange(func(Candidate, Candidate) { changes.Add(1) }); err != nil {
		t.Fatal(err)
	}
	browser.direct.dropIn.Store(true) // pion -> browser lost on the direct path
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 50*time.Millisecond, browser.direct, browser.relay)

	wireWaitFor(t, 20*keepalive, "relay pair selected", func() bool { return browser.selectedPath() == browser.relay })
	wireWaitFor(t, time.Second, "the switch notified", func() bool { return changes.Load() > 0 })
	changesAt := changes.Load()
	deadline := time.Now().Add(10 * keepalive)
	for time.Now().Before(deadline) {
		if browser.selectedPath() != browser.relay {
			t.Fatal("selection flapped back to the half-dead direct pair")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := changes.Load(); got != changesAt {
		t.Fatalf("%d selected-pair changes while the relay pair answered", got-changesAt)
	}
}

// Real timings (2 s keepalive): the downlink is on the relay within about
// the consent window (4 s) plus one keepalive tick after the direct path dies.
func TestControllingFailoverDefaultTimings(t *testing.T) {
	if testing.Short() {
		t.Skip("takes ~10 s")
	}
	browser, _ := newWireSetupRole(t, defaultKeepaliveInterval, true)
	browser.connectControlling(defaultKeepaliveInterval)
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 500*time.Millisecond, browser.relay)
	took := wireWaitFor(t, 7*time.Second, "relay pair selected",
		func() bool { return browser.selectedPath() == browser.relay })
	t.Logf("switched to relay %v after the cut", took)
}

// addPath gives the browser another candidate (and socket) after setup.
func (b *wireBrowser) addPath(relay bool) *wirePath {
	b.t.Helper()
	path := newWirePath(b.t, relay)
	b.t.Cleanup(func() { _ = path.conn.Close() }) // runs before the setup's wg.Wait
	b.wg.Add(1)
	go b.serve(path)
	legacyTestOnLoop(b.t, b.agent, func() { b.agent.addRemoteCandidate(path.cand) })

	return path
}

func (b *wireBrowser) selects(path *wirePath) bool {
	selected := b.agent.getSelectedPair()

	return selected != nil && selected.Remote.Equal(path.cand)
}

// A higher-priority pair the browser still sends checks on but whose
// downlink is dead never answers. After a consent window of checking it the
// agent tries the next pair the browser uses, instead of checking the dead
// one forever.
func TestControllingFailoverSkipsUnansweringPair(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	// A second host path (higher priority than the relay), added after the
	// direct pair is selected so the two host pairs' equal priority cannot
	// decide which one gets selected at the start.
	direct2 := browser.addPath(false)
	direct2.dropIn.Store(true)
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 50*time.Millisecond, direct2, browser.relay)

	wireWaitFor(t, 30*keepalive, "relay pair selected past the unanswering host pair",
		func() bool { return browser.selects(browser.relay) })
	if direct2.gotUseCand.Load() == 0 {
		t.Fatal("precondition: the higher-priority host pair was never tried")
	}
}

// The browser only sends media on the relay, no checks: the agent's own tick
// still finds the relay in use and moves there.
func TestControllingFailoverOnMediaOnly(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 50*time.Millisecond) // media on the relay only

	wireWaitFor(t, 20*keepalive, "relay pair selected from media alone",
		func() bool { return browser.selectedPath() == browser.relay })
}

// One browser check on the relay after the direct pair's consent ran out:
// the switch happens on the response to the agent's nominating check, not at
// the next keepalive tick (1 s here).
func TestControllingFailoverSwitchesOnResponse(t *testing.T) {
	const keepalive = time.Second
	browser, _ := newWireSetupRole(t, keepalive, true)
	wireWaitFor(t, 2*time.Second, "direct pair selected", func() bool { return browser.selectedPath() == browser.direct })
	directPair, relayPair := browser.pair(browser.direct), browser.pair(browser.relay)
	// Only the selected pair gets keepalives: let the relay pair's consent
	// from the initial checks run out, so the switch needs a fresh response.
	wireWaitFor(t, 5*keepalive, "relay pair consent stale", func() bool {
		return time.Since(relayPair.LastResponseReceivedAt()) > 2*keepalive+50*time.Millisecond
	})
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	wireWaitFor(t, 5*keepalive, "direct pair consent stale", func() bool {
		return time.Since(directPair.LastResponseReceivedAt()) > 2*keepalive+50*time.Millisecond
	})
	if browser.selectedPath() != browser.direct {
		t.Fatal("precondition: direct pair still selected")
	}
	browser.check(browser.relay, false) // a single check, no media
	took := wireWaitFor(t, 3*keepalive, "relay pair selected",
		func() bool { return browser.selectedPath() == browser.relay })
	if took > 300*time.Millisecond {
		t.Fatalf("switched %v after the browser's check; want it on the response, not a later tick", took)
	}
}

// The whole link stalls for longer than the consent window (a Wi-Fi roam)
// and comes back. The browser's first check on the relay must not move the
// selection: the recovered direct pair gets its own check first and answers.
func TestControllingFailoverWholeLinkStallStays(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	var changes atomic.Int64
	if err := browser.agent.OnSelectedCandidatePairChange(func(Candidate, Candidate) { changes.Add(1) }); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 20*time.Millisecond, browser.direct, browser.relay)

	for _, path := range []*wirePath{browser.direct, browser.relay} {
		path.dropIn.Store(true)
		path.dropOut.Store(true)
	}
	time.Sleep(3 * keepalive) // longer than the consent window
	for _, path := range []*wirePath{browser.direct, browser.relay} {
		path.dropIn.Store(false)
		path.dropOut.Store(false)
	}
	deadline := time.Now().Add(10 * keepalive)
	for time.Now().Before(deadline) {
		if browser.selectedPath() != browser.direct {
			t.Fatal("moved off the direct pair after a stall it recovered from")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := changes.Load(); got != 0 {
		t.Fatalf("%d selected-pair changes across a recovered stall", got)
	}
}

// The same stall, begun right after the relay pair answered a check (as it
// does after each backup keepalive, every 10 s in a call), so its consent is
// fresh when the direct pair's runs out. That answer is from before the
// stall and must not move the selection to a pair that stalled with it.
func TestControllingFailoverWholeLinkStallAfterBackupAnswerStays(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	var changes atomic.Int64
	if err := browser.agent.OnSelectedCandidatePairChange(func(Candidate, Candidate) { changes.Add(1) }); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 20*time.Millisecond, browser.direct)

	relayPair := browser.pair(browser.relay)
	before := relayPair.LastResponseReceivedAt()
	legacyTestOnLoop(t, browser.agent, func() {
		browser.agent.getSelector().PingCandidate(relayPair.Local, relayPair.Remote)
	})
	wireWaitFor(t, time.Second, "relay pair answered a check", func() bool {
		return relayPair.LastResponseReceivedAt().After(before)
	})

	for _, path := range []*wirePath{browser.direct, browser.relay} {
		path.dropIn.Store(true)
		path.dropOut.Store(true)
	}
	time.Sleep(3 * keepalive) // longer than the consent window
	for _, path := range []*wirePath{browser.direct, browser.relay} {
		path.dropIn.Store(false)
		path.dropOut.Store(false)
	}
	time.Sleep(10 * keepalive)
	if got := changes.Load(); got != 0 {
		t.Fatalf("%d selected-pair changes across a recovered stall that followed an answer on the relay pair", got)
	}
}

// After a failover the pair left behind is checked, and once it has answered
// for failbackHold the agent moves back to it, not before.
func TestControllingFailoverFailsBack(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 50*time.Millisecond, browser.relay)
	wireWaitFor(t, 20*keepalive, "relay pair selected", func() bool { return browser.selectedPath() == browser.relay })

	browser.direct.dropIn.Store(false) // the direct path comes back
	browser.direct.dropOut.Store(false)
	var hold time.Duration
	legacyTestOnLoop(t, browser.agent, func() { hold = browser.agent.failbackHold() })
	took := wireWaitFor(t, hold+20*keepalive, "direct pair selected again",
		func() bool { return browser.selectedPath() == browser.direct })
	t.Logf("back on the direct pair %v after it came back (hold %v)", took, hold)
	if took < hold-keepalive {
		t.Fatalf("moved back after %v, before the direct pair had answered for the hold time %v", took, hold)
	}
}

// newTwoStepFailover fails the direct path and then the first relay, so the
// agent ends on a second relay.
func newTwoStepFailover(t *testing.T, keepalive time.Duration) (*wireBrowser, *wirePath) {
	t.Helper()
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go browser.runControlledBrowser(stop, 50*time.Millisecond, browser.relay)
	wireWaitFor(t, 20*keepalive, "first relay selected", func() bool { return browser.selects(browser.relay) })
	second := browser.addPath(true)
	go browser.runBrowserOn(stop, 50*time.Millisecond, second)
	wireWaitFor(t, 20*keepalive, "second relay checked", func() bool {
		pair := browser.pair(second)

		return pair != nil && !pair.LastResponseReceivedAt().IsZero()
	})
	browser.relay.dropIn.Store(true)
	browser.relay.dropOut.Store(true)
	wireWaitFor(t, 40*keepalive, "second relay selected", func() bool { return browser.selects(second) })

	return browser, second
}

// After two failovers in a row the agent returns to the direct pair, whether
// or not the first relay comes back too.
func TestControllingFailoverTwoStepsFailsBackToDirect(t *testing.T) {
	for _, relayToo := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct only", true: "both"}[relayToo], func(t *testing.T) {
			const keepalive = 100 * time.Millisecond
			browser, _ := newTwoStepFailover(t, keepalive)
			browser.direct.dropIn.Store(false)
			browser.direct.dropOut.Store(false)
			if relayToo {
				browser.relay.dropIn.Store(false)
				browser.relay.dropOut.Store(false)
			}
			wireWaitFor(t, 40*keepalive, "direct pair selected again",
				func() bool { return browser.selects(browser.direct) })
		})
	}
}

// The pairs failovers left are kept best first, without the pair moved to,
// those it outranks and those that failed, and each one's hold starts over.
func TestControllingFailoverRemembersPairsLeft(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		state := &u.agent.controllingFailover
		state.left = []failbackPair{{pair: u.direct, checkAt: time.Now(), okSince: time.Now()}}
		state.leave(u.relay, u.relay)
		if len(state.left) != 1 || state.left[0] != (failbackPair{pair: u.direct}) {
			t.Errorf("left = %+v, want only the direct pair with its hold started over", state.left)
		}
		state.leave(u.relay, u.direct)
		if len(state.left) != 0 {
			t.Errorf("left = %+v after moving to the best pair, want none", state.left)
		}
		state.leave(u.direct, u.relay)
		u.direct.state = CandidatePairStateFailed
		state.keepAbove(u.relay)
		if len(state.left) != 0 {
			t.Errorf("left = %+v, want no failed pair", state.left)
		}
	})
}

// A check that makes the agent switch roles is answered, in the new role; one
// refused with a role conflict error is not.
func TestControllingFailoverRoleSwitchAnswersCheck(t *testing.T) {
	for _, test := range []struct {
		name       string
		tieBreaker uint64
		want       stun.MessageClass
	}{
		{"switches", 0, stun.ClassSuccessResponse},
		{"refuses", 200, stun.ClassErrorResponse},
	} {
		t.Run(test.name, func(t *testing.T) {
			agent := legacyTestAgent(t)
			pair, peer := legacyTestSelectPair(t, agent, nil)
			var ufrag, pwd string
			legacyTestOnLoop(t, agent, func() {
				agent.remoteUfrag, agent.remotePwd = wireBrowserUfrag, wireBrowserPwd
				agent.tieBreaker = 100
				ufrag, pwd = agent.localUfrag, agent.localPwd
			})
			check, err := stun.Build(stun.BindingRequest, stun.TransactionID,
				stun.NewUsername(ufrag+":"+wireBrowserUfrag), AttrControlled(test.tieBreaker),
				PriorityAttr(1), stun.NewShortTermIntegrity(pwd), stun.Fingerprint)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = peer.WriteTo(check.Raw, pair.Local.addr()); err != nil {
				t.Fatal(err)
			}
			answer := &stun.Message{Raw: legacyTestReadFrom(t, peer)}
			if err = answer.Decode(); err != nil {
				t.Fatal(err)
			}
			if answer.TransactionID != check.TransactionID || answer.Type.Class != test.want {
				t.Fatalf("answer %s, want class %s for the check", answer, test.want)
			}
		})
	}
}

// A tick forced between two keepalive ticks (a new remote candidate) comes
// while the failback check of the last tick is still in flight. It neither
// counts that check as unanswered, which would restart the hold, nor sends
// another.
func TestControllingFailoverFailbackIgnoresForcedTick(t *testing.T) {
	u := newCFUnit(t)
	var okSince time.Time
	legacyTestOnLoop(t, u.agent, func() {
		u.agent.setSelectedPair(u.relay)
		cfAge(u.relay, 0, 0)
		state := &u.agent.controllingFailover
		// The previous tick's check, a keepalive ago, was answered.
		state.left = []failbackPair{{pair: u.direct, checkAt: time.Now().Add(-100 * time.Millisecond)}}
		u.direct.lastResponseReceivedAt.Store(time.Now().Add(-50 * time.Millisecond))
		u.sel.maybeFailback()
		okSince = state.left[0].okSince
	})
	if okSince.IsZero() {
		t.Fatal("precondition: the answered failback check did not start the hold")
	}
	if req, _ := followTestReadCheck(u.directPeer, time.Second); req == nil {
		t.Fatal("precondition: the keepalive tick sent no failback check")
	}

	var after time.Time
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.relay, 0, 0)
		u.sel.maybeFailback() // forced tick, the check above still unanswered
		after = u.agent.controllingFailover.left[0].okSince
	})
	if !after.Equal(okSince) {
		t.Fatalf("hold start moved from %v to %v on a check still in flight", okSince, after)
	}
	if req, _ := followTestReadCheck(u.directPeer, 100*time.Millisecond); req != nil {
		t.Fatal("the forced tick sent a second failback check within half a keepalive")
	}
}

// cfUnit drives the controlling selector directly on the agent loop with no
// ticker, aging pair timestamps instead of sleeping.
type cfUnit struct {
	*followTestSetup
	sel    *controllingSelector
	window time.Duration
}

func newCFUnit(t *testing.T) *cfUnit {
	t.Helper()

	return newCFUnitLogged(t, nil)
}

// newCFUnitLogged is newCFUnit with the agent logging to log (nil: the
// default logger).
func newCFUnitLogged(t *testing.T, log logging.LoggerFactory) *cfUnit {
	t.Helper()
	keepalive := 100 * time.Millisecond
	check := 20 * time.Millisecond
	setup := newFollowTestSetup(t, &AgentConfig{
		KeepaliveInterval: &keepalive, CheckInterval: &check, LoggerFactory: log,
	})
	unit := &cfUnit{followTestSetup: setup, window: 2 * keepalive}
	legacyTestOnLoop(t, setup.agent, func() {
		setup.agent.isControlling.Store(true)
		setup.agent.setSelector()
		unit.sel = setup.agent.getSelector().(*controllingSelector) //nolint:forcetypeassert
	})

	return unit
}

// cfAge sets when pair last got a response to our check and last got a check
// from the remote (negative: never).
func cfAge(pair *CandidatePair, responseAgo, requestAgo time.Duration) {
	now := time.Now()
	if responseAgo < 0 {
		pair.lastResponseReceivedAt.Store(time.Time{})
	} else {
		pair.lastResponseReceivedAt.Store(now.Add(-responseAgo))
	}
	if requestAgo < 0 {
		pair.lastRequestReceivedAt.Store(time.Time{})
	} else {
		pair.lastRequestReceivedAt.Store(now.Add(-requestAgo))
	}
}

// cfReadUseCandidate returns the next USE-CANDIDATE check the agent sent to
// peer, or nil.
func cfReadUseCandidate(t *testing.T, peer net.PacketConn, within time.Duration) *stun.Message {
	t.Helper()
	buf := make([]byte, 1500)
	deadline := time.Now().Add(within)
	for {
		_ = peer.SetReadDeadline(deadline)
		n, _, err := peer.ReadFrom(buf)
		if err != nil {
			return nil
		}
		msg := &stun.Message{Raw: append([]byte(nil), buf[:n]...)}
		if msg.Decode() == nil && msg.Type == stun.BindingRequest && msg.Contains(stun.AttrUseCandidate) {
			return msg
		}
	}
}

// respond delivers the remote's success response to req on remote.
func (u *cfUnit) respond(t *testing.T, req *stun.Message, remote Candidate) {
	t.Helper()
	resp, err := stun.Build(req, stun.BindingSuccess)
	if err != nil {
		t.Fatal(err)
	}
	legacyTestOnLoop(t, u.agent, func() {
		u.sel.HandleSuccessResponse(resp, u.local, remote, remote.addrPort())
	})
}

// A stale selected pair and another pair the remote uses whose consent is
// fresh. That consent is from before the selected pair went quiet, so it
// does not count (a stall of the whole link that began after it has taken
// both pairs down): the other pair still gets a nominating check of its own,
// and nothing moves until it answers. Then the switch follows once the
// selected pair has left its own checks unanswered, and the remote is told
// with USE-CANDIDATE.
func TestControllingFailoverNeedsAnswerAfterSelectedWentQuiet(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, 0, 0)
		u.agent.maybeFailover()
	})
	if req, _ := followTestReadCheck(u.directPeer, time.Second); req == nil {
		t.Fatal("the stale selected pair was not checked before the failover")
	}
	req := cfReadUseCandidate(t, u.relayPeer, time.Second)
	if req == nil {
		t.Fatal("the relay pair got no check of its own: its consent is from before the selected pair went quiet")
	}
	time.Sleep(100 * time.Millisecond) // past the selected pair's grace period
	if got := u.selected(); got != u.direct {
		t.Fatalf("switched to %v on consent from before the selected pair went quiet", got)
	}
	legacyTestOnLoop(t, u.agent, func() { u.relay.UpdateRequestReceived() }) // the remote still uses it
	u.respond(t, req, u.remoteRelay)
	if !u.waitSelected(u.relay) {
		t.Fatalf("selected %v, want the relay pair once it answered", u.selected())
	}
	if cfReadUseCandidate(t, u.relayPeer, time.Second) == nil {
		t.Fatal("the relay pair was not nominated to the remote")
	}
}

// cfStaleSelectedRelayAnswered sets up a stale selected (direct) pair and a
// relay pair the remote uses that has answered its nominating check since,
// so only the direct pair's own checks stand between it and a failover. It
// returns the first of those checks and where it came from.
func cfStaleSelectedRelayAnswered(t *testing.T) (*cfUnit, *stun.Message, net.Addr) {
	t.Helper()
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, time.Second, 0)
		u.agent.maybeFailover()
	})
	nominating := cfReadUseCandidate(t, u.relayPeer, time.Second)
	if nominating == nil {
		t.Fatal("precondition: no nominating check on the relay pair")
	}
	first, from := followTestReadCheck(u.directPeer, time.Second)
	if first == nil {
		t.Fatal("the stale selected pair was not checked")
	}
	u.respond(t, nominating, u.remoteRelay)
	if got := u.selected(); got != u.direct {
		t.Fatalf("switched to %v without waiting for the selected pair's checks", got)
	}

	return u, first, from
}

// The other pair has answered, but the stale selected pair gets the grace
// period to answer its own check: when it answers in time (a stall that just
// ended), nothing moves.
func TestControllingFailoverGivesSelectedPairGrace(t *testing.T) {
	u, first, from := cfStaleSelectedRelayAnswered(t)
	followTestAnswer(t, u.directPeer, first, from)
	time.Sleep(150 * time.Millisecond) // past every check and the grace period
	if got := u.selected(); got != u.direct {
		t.Fatalf("switched to %v although the selected pair answered within the grace period", got)
	}
}

// One unanswered check is not enough. On a link that loses packets at random
// two keepalives in a row are lost every so often, and the selected pair's
// first check after that may be lost too; the next one is answered and
// nothing moves.
func TestControllingFailoverOneLostCheckDoesNotMove(t *testing.T) {
	u, _, _ := cfStaleSelectedRelayAnswered(t) // the first check is lost
	second, from := followTestReadCheck(u.directPeer, time.Second)
	if second == nil {
		t.Fatal("the selected pair got no second check")
	}
	followTestAnswer(t, u.directPeer, second, from)
	time.Sleep(150 * time.Millisecond) // past every check and the grace period
	if got := u.selected(); got != u.direct {
		t.Fatalf("switched to %v although the selected pair answered its second check", got)
	}
}

// The selected pair is given up after failoverSelectedChecks checks in a row
// went unanswered, and a check is never sent in place of a failover that is
// due.
func TestControllingFailoverCountsUnansweredChecks(t *testing.T) {
	u, _, _ := cfStaleSelectedRelayAnswered(t)
	if !u.waitSelected(u.relay) {
		t.Fatalf("selected %v, want the relay pair after the selected pair's checks went unanswered", u.selected())
	}
	checks := 1 // the first was read by the setup
	for {
		req, _ := followTestReadCheck(u.directPeer, 50*time.Millisecond)
		if req == nil {
			break
		}
		checks++
	}
	if checks != failoverSelectedChecks {
		t.Fatalf("%d checks on the selected pair before the failover, want %d", checks, failoverSelectedChecks)
	}
}

// The selected pair answers while the nominating check on the other pair is
// in flight: the response must not move the selection.
func TestControllingFailoverNoSwitchWhenSelectedAnsweredMeanwhile(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, time.Second, 0)
		u.agent.maybeFailover()
	})
	req := cfReadUseCandidate(t, u.relayPeer, time.Second)
	if req == nil {
		t.Fatal("precondition: no nominating check on the relay pair")
	}
	legacyTestOnLoop(t, u.agent, func() { u.direct.UpdateRoundTripTime(time.Millisecond) })
	u.respond(t, req, u.remoteRelay)
	time.Sleep(100 * time.Millisecond) // past the grace period
	var pending *CandidatePair
	legacyTestOnLoop(t, u.agent, func() { pending = u.agent.controllingFailover.pending })
	if got := u.selected(); got != u.direct {
		t.Fatalf("switched to %v although the selected pair answered meanwhile", got)
	}
	if pending != nil {
		t.Fatal("the answered check is still pending")
	}
}

// Control for the test above: without the selected pair's answer, the
// response switches once the grace period ends.
func TestControllingFailoverSwitchesAfterResponse(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, time.Second, 0)
		u.agent.maybeFailover()
	})
	req := cfReadUseCandidate(t, u.relayPeer, time.Second)
	if req == nil {
		t.Fatal("precondition: no nominating check on the relay pair")
	}
	if got := u.selected(); got != u.direct {
		t.Fatalf("switched to %v before the response", got)
	}
	u.respond(t, req, u.remoteRelay)
	if !u.waitSelected(u.relay) {
		t.Fatalf("selected %v after the response, want the relay pair", u.selected())
	}
}

// A pair checked for more than a window without answering is passed over
// for one more window, then checked again.
func TestControllingFailoverSkipExpiresAfterTwoWindows(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, time.Second, 0)
		u.agent.maybeFailover()
	})
	if cfReadUseCandidate(t, u.relayPeer, time.Second) == nil {
		t.Fatal("precondition: first check not sent")
	}
	state := &u.agent.controllingFailover
	legacyTestOnLoop(t, u.agent, func() {
		state.probing[u.relay] = time.Now().Add(-u.window - 10*time.Millisecond)
		state.sentAt = time.Now().Add(-time.Hour) // not rate-limited
		cfAge(u.relay, time.Second, 0)
		u.agent.maybeFailover()
	})
	if cfReadUseCandidate(t, u.relayPeer, 100*time.Millisecond) != nil {
		t.Fatal("checked a pair inside its skip window")
	}
	legacyTestOnLoop(t, u.agent, func() {
		state.probing[u.relay] = time.Now().Add(-2*u.window - 10*time.Millisecond)
		state.sentAt = time.Now().Add(-time.Hour)
		cfAge(u.relay, time.Second, 0)
		u.agent.maybeFailover()
	})
	if cfReadUseCandidate(t, u.relayPeer, time.Second) == nil {
		t.Fatal("not checked again after two windows")
	}
	var since time.Time
	legacyTestOnLoop(t, u.agent, func() { since = state.probing[u.relay] })
	if time.Since(since) > u.window {
		t.Fatalf("probing start not renewed (%v ago)", time.Since(since))
	}
}

// A browser check from a new address (a peer-reflexive pair created by the
// check itself) after the selected pair went stale is checked at once, not at
// the next keepalive tick, and its response completes the failover.
func TestControllingFailoverProbesNewPeerReflexivePair(t *testing.T) {
	u := newCFUnit(t)
	peer, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	prflx, err := NewCandidatePeerReflexive(&CandidatePeerReflexiveConfig{
		Network: "udp", Address: "127.0.0.1", Port: peer.LocalAddr().(*net.UDPAddr).Port, //nolint:forcetypeassert
		Component: 1, Priority: 1_000_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	check, err := stun.Build(stun.BindingRequest, stun.TransactionID, AttrControlled(1),
		stun.NewUsername(u.agent.localUfrag+":remoteufrag"))
	if err != nil {
		t.Fatal(err)
	}
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, time.Second, -1) // the browser left the relay too
		u.agent.remoteCandidates[NetworkTypeUDP4] = append(u.agent.remoteCandidates[NetworkTypeUDP4], prflx)
		u.sel.HandleBindingRequest(check, u.local, prflx)
	})
	req := cfReadUseCandidate(t, peer, time.Second)
	if req == nil {
		t.Fatal("the new peer-reflexive pair was not checked on the browser's check")
	}
	u.respond(t, req, prflx)
	onPrflx := func() bool { got := u.selected(); return got != nil && got.Remote.Equal(prflx) }
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline) && !onPrflx(); {
		time.Sleep(5 * time.Millisecond)
	}
	if got := u.selected(); !onPrflx() {
		t.Fatalf("selected %v, want the peer-reflexive pair", got)
	}
}

// Restart while a nominating check is pending: the old session's pair is the
// legacy pair, a late response to the old check is discarded, and the
// failover state of the old session is dropped.
func TestControllingFailoverRestartDuringPendingCheck(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, time.Second, 0)
		u.agent.maybeFailover()
	})
	req := cfReadUseCandidate(t, u.relayPeer, time.Second)
	if req == nil {
		t.Fatal("precondition: no nominating check on the relay pair")
	}
	if err := u.agent.Restart("", ""); err != nil {
		t.Fatal(err)
	}
	var sel *controllingSelector
	legacyTestOnLoop(t, u.agent, func() { sel = u.agent.getSelector().(*controllingSelector) }) //nolint:forcetypeassert
	resp, err := stun.Build(req, stun.BindingSuccess)
	if err != nil {
		t.Fatal(err)
	}
	var pending *CandidatePair
	var probing int
	legacyTestOnLoop(t, u.agent, func() {
		sel.HandleSuccessResponse(resp, u.local, u.remoteRelay, u.remoteRelay.addrPort())
		pending = u.agent.controllingFailover.pending
		probing = len(u.agent.controllingFailover.probing)
	})
	time.Sleep(100 * time.Millisecond)
	if got := u.selected(); got != nil {
		t.Fatalf("a response from before the restart selected %v", got)
	}
	if legacy := u.agent.legacyPair.Load(); legacy != u.direct {
		t.Fatalf("legacy pair %v, want the pair selected before the restart", legacy)
	}
	if pending != nil || probing != 0 {
		t.Errorf("failover state of the old session kept after Restart: pending=%v probing=%d", pending, probing)
	}
}

// The browser's direct address is first known from its checks (a
// peer-reflexive pair) and is later signaled as server-reflexive, which
// replaces the pair with a new object (RFC 8838 §11.4). When that happens
// after a failover away from it, the failback still checks the direct path
// and returns to it. Before, it kept checking the removed candidate, whose
// answers were credited to the replacement, and never moved back.
func TestControllingFailoverFailsBackToReplacedPeerReflexivePair(t *testing.T) {
	log := &budgetTestLog{}
	u := newCFUnitLogged(t, log)
	prflx, peer, srflx := followTestPrflx(t, u.followTestSetup)
	legacyTestOnLoop(t, u.agent, func() {
		u.agent.setSelectedPair(prflx)
		u.agent.failoverTo(u.relay, prflx) // the direct path died
	})
	if got := u.selected(); got != u.relay {
		t.Fatalf("precondition: selected %v after the failover, want the relay pair", got)
	}
	replacement := followTestReplace(t, u.followTestSetup, prflx, srflx)

	// The direct path is back: answer every failback check while the relay
	// pair keeps its consent, until the hold time has passed several times.
	var hold time.Duration
	legacyTestOnLoop(t, u.agent, func() { hold = u.agent.failbackHold() })
	checks := 0
	for deadline := time.Now().Add(hold + 2*time.Second); time.Now().Before(deadline) && u.selected() != replacement; {
		legacyTestOnLoop(t, u.agent, func() {
			cfAge(u.relay, 0, 0)
			u.sel.maybeFailback()
		})
		if req, from := followTestReadCheck(peer, 50*time.Millisecond); req != nil {
			checks++
			followTestAnswer(t, peer, req, from)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := u.selected(); got != replacement {
		t.Fatalf("selected %v after %d answered failback checks, want the replaced direct pair", got, checks)
	}
	if n := log.count("warn", "Failed to find pair"); n != 0 {
		t.Fatalf("%d failback checks or answers on the removed peer-reflexive candidate", n)
	}
}

// newWireSetupDirectFailed starts a controlling agent whose direct path is
// down during the initial checks while the relay pair waits out its
// acceptance time (a restart's checks over a TURN relay), so
// pingAllCandidates marks the direct pair Failed before the relay pair is
// selected. On return the direct path is still cut both ways.
func newWireSetupDirectFailed(t *testing.T, keepalive time.Duration) *wireBrowser {
	t.Helper()
	// The direct pair goes Failed after maxBindingRequests+1 unanswered
	// checks, about 180 ms at the wire setup's 20 ms check interval. The
	// relay acceptance wait (300 ms in internal/webrtc/ice_acceptance.go) is
	// longer here so the check timers, which add up under -race on a busy
	// machine, still fail the direct pair before the relay pair is selected.
	relayWait := 800 * time.Millisecond
	browser, _ := newWireSetupOptions(t, keepalive, true, wireSetupOptions{
		relayAcceptanceMinWait: &relayWait,
		beforeChecks: func(b *wireBrowser) {
			b.direct.dropIn.Store(true)
			b.direct.dropOut.Store(true)
		},
	})
	wireWaitFor(t, 3*time.Second, "relay pair selected", func() bool { return browser.selectedPath() == browser.relay })
	if state := browser.pairState(browser.direct); state != CandidatePairStateFailed {
		t.Fatalf("precondition: direct pair %s, want failed", state)
	}

	return browser
}

func (b *wireBrowser) pairState(path *wirePath) CandidatePairState {
	var state CandidatePairState
	legacyTestOnLoop(b.t, b.agent, func() {
		for _, p := range b.agent.checklist {
			if p.Remote.Equal(path.cand) {
				state = p.state
			}
		}
	})

	return state
}

// runBrowserOn checks path (no USE-CANDIDATE) and sends media on it, as a
// controlled libwebrtc does on the connection it moved its sending to.
func (b *wireBrowser) runBrowserOn(stop <-chan struct{}, interval time.Duration, path *wirePath) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			b.check(path, false)
			b.sendMedia(path)
		}
	}
}

// The direct pair went Failed during the initial checks and the relay pair
// was selected. The direct path comes back and the browser uses it; then the
// relay dies. The agent must fail over to the direct pair the browser still
// uses instead of staying on the dead relay until the agent fails: the
// browser's checks put the Failed pair back in play.
func TestControllingFailoverToPairFailedBeforeSelection(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser := newWireSetupDirectFailed(t, keepalive)
	useCandBefore := browser.direct.gotUseCand.Load()
	browser.direct.dropIn.Store(false)
	browser.direct.dropOut.Store(false)
	browser.relay.dropIn.Store(true)
	browser.relay.dropOut.Store(true)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runBrowserOn(stop, 50*time.Millisecond, browser.direct)

	took := wireWaitFor(t, 30*keepalive, "direct pair selected after the relay died",
		func() bool { return browser.selectedPath() == browser.direct })
	t.Logf("switched to the direct pair %v after the relay cut", took)
	// The switch can come from the answer to the backup keepalive's plain
	// check on the revived pair, with the USE-CANDIDATE sent just after it,
	// so wait for the browser to read that check rather than look once.
	wireWaitFor(t, 10*keepalive, "direct pair nominated to the browser",
		func() bool { return browser.direct.gotUseCand.Load() != useCandBefore })
}

// As above, but pion's checks on the direct path are still lost: the
// browser's checks put the Failed pair back in play, and the agent checks
// it, but without an answer to its own check (consent) it never selects it.
func TestControllingFailoverRevivedPairNeedsItsOwnAnswer(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser := newWireSetupDirectFailed(t, keepalive)
	useCandBefore := browser.direct.gotUseCand.Load()
	browser.direct.dropOut.Store(false) // the browser's checks reach the agent, nothing comes back
	browser.relay.dropIn.Store(true)
	browser.relay.dropOut.Store(true)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runBrowserOn(stop, 50*time.Millisecond, browser.direct)

	deadline := time.Now().Add(15 * 2 * keepalive) // fifteen consent windows
	for time.Now().Before(deadline) {
		if browser.selectedPath() == browser.direct {
			t.Fatal("selected a pair that never answered the agent's own check")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if browser.direct.gotUseCand.Load() == useCandBefore {
		t.Fatal("the agent never checked the pair the browser kept using")
	}
	if state := browser.pairState(browser.direct); state == CandidatePairStateSucceeded {
		t.Fatal("direct pair succeeded without an answer")
	}
}

// A browser check on a Failed pair puts it back in Waiting with a fresh
// check budget, and with the selected pair stale the agent nominates it at
// once and switches on the response.
func TestControllingFailoverBrowserCheckRevivesFailedPair(t *testing.T) {
	u := newCFUnit(t)
	check, err := stun.Build(stun.BindingRequest, stun.TransactionID, AttrControlled(1),
		stun.NewUsername(u.agent.localUfrag+":remoteufrag"))
	if err != nil {
		t.Fatal(err)
	}
	var state CandidatePairState
	var count uint16
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, time.Second, -1)
		u.relay.state = CandidatePairStateFailed
		u.relay.bindingRequestCount = u.agent.maxBindingRequests + 1
		u.sel.HandleBindingRequest(check, u.local, u.remoteRelay)
		state, count = u.relay.state, u.relay.bindingRequestCount
	})
	if state != CandidatePairStateWaiting || count != 0 {
		t.Fatalf("after the browser's check: state %s, %d checks counted; want waiting, 0", state, count)
	}
	req := cfReadUseCandidate(t, u.relayPeer, time.Second)
	if req == nil {
		t.Fatal("the revived pair was not checked")
	}
	u.respond(t, req, u.remoteRelay)
	if !u.waitSelected(u.relay) {
		t.Fatalf("selected %v after the response, want the revived relay pair", u.selected())
	}
}

// The browser has not noticed the dead direct path yet and uses only that: the
// relay pair, which answered a backup keepalive, is enough to fail over to.
func TestControllingFailoverBeforeBrowserUsesBackup(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	time.Sleep(4 * keepalive) // the relay is unused for more than a consent window
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	wireWaitFor(t, 20*keepalive, "relay pair selected while the browser does not use it",
		func() bool { return browser.selectedPath() == browser.relay })
}

// The direct path is down while the pairs are first checked, so the relay pair
// is selected without a failover. Once the direct path works again the agent
// moves to it, after the hold.
func TestControllingFailoverReturnsFromRelaySelectedFirst(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser := newWireSetupDirectFailed(t, keepalive)
	wireWaitFor(t, 2*time.Second, "relay pair selected", func() bool { return browser.selects(browser.relay) })
	browser.direct.dropIn.Store(false)
	browser.direct.dropOut.Store(false)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runBrowserOn(stop, 50*time.Millisecond, browser.direct)
	took := wireWaitFor(t, 30*keepalive, "direct pair selected",
		func() bool { return browser.selects(browser.direct) })
	if took < 7*keepalive {
		t.Fatalf("moved to the direct pair after %v, before it had answered for the hold time", took)
	}
}

// Only a direct pair that outranks a selected relay pair and answers is
// adopted, and it is dropped once it stops answering.
func TestControllingFailoverAdoptsAnsweringDirectPair(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		state := &u.agent.controllingFailover
		now := time.Now()
		silent := u.agent.consentStaleAfter() + backupKeepaliveInterval + time.Second
		u.direct.state = CandidatePairStateSucceeded

		cfAge(u.direct, silent, 0)
		u.agent.adoptDirectPair(u.relay, now)
		if len(state.left) != 0 {
			t.Error("adopted a direct pair that does not answer")
		}
		cfAge(u.direct, time.Second, 0)
		u.agent.adoptDirectPair(u.direct, now)
		if len(state.left) != 0 {
			t.Error("adopted a pair while the direct pair is selected")
		}
		u.agent.adoptDirectPair(u.relay, now)
		u.agent.adoptDirectPair(u.relay, now)
		if len(state.left) != 1 || state.left[0].pair != u.direct || !state.left[0].adopted {
			t.Errorf("left = %+v, want the direct pair adopted once", state.left)
		}
		cfAge(u.direct, silent, 0)
		u.agent.adoptDirectPair(u.relay, now)
		if len(state.left) != 0 {
			t.Error("kept an adopted pair that stopped answering")
		}

		// A pair a failover left stays, answering or not.
		state.leave(u.direct, u.relay)
		u.agent.adoptDirectPair(u.relay, now)
		if len(state.left) != 1 {
			t.Error("dropped a pair a failover left")
		}
	})
}

// Each return that does not last doubles the hold before the next one, up to a
// bound; one that lasts, or a Restart, clears it.
func TestControllingFailoverReturnBackoff(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		state := &u.agent.controllingFailover
		base := u.agent.failbackHold()
		now := time.Now()
		dies := func(after time.Duration) {
			state.returned, state.returnedAt = u.direct, now.Add(-after)
			state.noteReturnEnded(u.direct, now)
		}
		for step := 1; step <= maxReturnPenalty+2; step++ {
			dies(time.Second)
			if want := base << min(step, maxReturnPenalty); u.agent.failbackHold() != want {
				t.Errorf("hold %v after %d returns that did not last, want %v", u.agent.failbackHold(), step, want)
			}
		}
		held := u.agent.failbackHold()
		state.returned, state.returnedAt = u.direct, now
		state.noteReturnEnded(u.relay, now)
		if u.agent.failbackHold() != held || state.returned != u.direct {
			t.Error("leaving another pair changed the backoff")
		}
		dies(returnProvenAfter)
		if u.agent.failbackHold() != base {
			t.Errorf("hold %v after a return that lasted, want %v", u.agent.failbackHold(), base)
		}
		dies(time.Second)
		u.agent.resetControllingFailover()
		if u.agent.failbackHold() != base {
			t.Error("the backoff survived a restart")
		}
	})
}

// On the wire: a direct path that dies again soon after the agent moved back
// to it is held off for twice as long.
func TestControllingFailoverBackoffAfterShortReturn(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.connectControlling(keepalive)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 50*time.Millisecond, browser.relay)
	cut := func(down bool) {
		browser.direct.dropIn.Store(down)
		browser.direct.dropOut.Store(down)
	}
	var took [2]time.Duration
	for i := range took {
		cut(true)
		wireWaitFor(t, 20*keepalive, "relay pair selected", func() bool { return browser.selects(browser.relay) })
		cut(false)
		took[i] = wireWaitFor(t, 40*keepalive, "direct pair selected again",
			func() bool { return browser.selects(browser.direct) })
	}
	if took[0] > 14*keepalive || took[1] < 15*keepalive {
		t.Fatalf("back after %v and then %v, want about 8 and then 16 keepalives of %v", took[0], took[1], keepalive)
	}
}

// The browser controls and has moved its media to the relay, but has not
// nominated it yet. The agent follows the media once the direct pair is dead,
// without USE-CANDIDATE, and goes back when the direct path answers and the
// browser nominates it again.
func TestControllingFailoverWhileControlled(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetup(t, keepalive)
	browser.connectDirect()
	time.Sleep(4 * keepalive)
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	stop := make(chan struct{})
	go browser.runControlledBrowser(stop, 50*time.Millisecond, browser.relay)
	wireWaitFor(t, 20*keepalive, "relay pair selected without a nomination",
		func() bool { return browser.selectedPath() == browser.relay })
	close(stop)
	if got := browser.relay.gotUseCand.Load() + browser.direct.gotUseCand.Load(); got != 0 {
		t.Fatalf("a controlled agent sent USE-CANDIDATE %d times", got)
	}

	browser.direct.dropIn.Store(false)
	browser.direct.dropOut.Store(false)
	browser.check(browser.direct, true)
	wireWaitFor(t, 5*keepalive, "direct pair selected on the browser's nomination",
		func() bool { return browser.selectedPath() == browser.direct })
}

// The other pair's first check is lost. The next one goes out a check interval
// later, without waiting for a keepalive tick (there is no ticker here), and
// its answer completes the failover.
func TestControllingFailoverRepeatsLostCheckWithoutTick(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, time.Second, -1)
		u.agent.maybeFailover()
	})
	if cfReadUseCandidate(t, u.relayPeer, time.Second) == nil {
		t.Fatal("precondition: no nominating check on the relay pair")
	}
	second := cfReadUseCandidate(t, u.relayPeer, time.Second)
	if second == nil {
		t.Fatal("the lost check on the relay pair was not repeated before the next tick")
	}
	u.respond(t, second, u.remoteRelay)
	if !u.waitSelected(u.relay) {
		t.Fatalf("selected %v, want the relay pair", u.selected())
	}
}

// The best backup relay died with the direct path. The next relay is checked at
// the same time, without USE-CANDIDATE, and is selected as soon as the direct
// pair counts as dead, while the dead relay is still being checked.
func TestControllingFailoverChecksNextRelayAlongside(t *testing.T) {
	u := newCFUnit(t)
	remote, peer := followTestRemote(t, true)
	var next *CandidatePair
	legacyTestOnLoop(t, u.agent, func() {
		u.agent.remoteCandidates[NetworkTypeUDP4] = append(u.agent.remoteCandidates[NetworkTypeUDP4], remote)
		next = u.agent.addPair(u.local, remote)
		next.state = CandidatePairStateSucceeded
		next.setPriorityOverride(u.relay.priority() - 1)
		cfAge(u.direct, time.Second, -1)
		cfAge(u.relay, time.Second, -1)
		cfAge(next, time.Second, -1)
		u.agent.maybeFailover()
	})
	req, _ := followTestReadCheck(peer, time.Second)
	if req == nil {
		t.Fatal("the next relay got no check while the first one was tried")
	}
	if req.Contains(stun.AttrUseCandidate) {
		t.Fatal("the next relay was nominated before it answered")
	}
	u.respond(t, req, remote)
	if !u.waitSelected(next) {
		t.Fatalf("selected %v, want the relay pair that answered", u.selected())
	}
	if cfReadUseCandidate(t, peer, time.Second) == nil {
		t.Fatal("the pair switched to was not nominated to the remote")
	}
}

// Three dead pairs a failover left, all of higher priority, do not keep out a
// direct pair that answers.
func TestControllingFailoverDeadPairsLeaveRoomForWorkingOne(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		state := &u.agent.controllingFailover
		u.agent.setSelectedPair(u.relay)
		cfAge(u.relay, 0, 0)
		cfAge(u.direct, 0, 0)
		for i := range maxFailbackPairs {
			dead := newCandidatePair(u.local, u.remoteDirect, true)
			dead.state = CandidatePairStateSucceeded
			dead.setPriorityOverride(u.direct.priority() + uint64(i) + 1)
			cfAge(dead, time.Minute, -1)
			state.left = append(state.left, failbackPair{pair: dead})
		}
		u.agent.adoptDirectPair(u.relay, time.Now())
		if len(state.left) != maxFailbackPairs {
			t.Fatalf("%d pairs kept, want %d", len(state.left), maxFailbackPairs)
		}
		if last := state.left[maxFailbackPairs-1]; last.pair != u.direct || !last.adopted {
			t.Errorf("left = %+v, want the working direct pair kept, in priority order", state.left)
		}
	})
}

// On a slow link the grace period is longer than the time between the browser's
// checks on its relay pair, each of which runs the failover again. The checks
// sent meanwhile must not start the grace period over: the agent then never
// left the dead pair.
func TestControllingFailoverSlowLinkWithBusyBrowser(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetupRole(t, keepalive, true)
	browser.direct.setRoundTrip(30 * time.Millisecond)
	browser.relay.setRoundTrip(30 * time.Millisecond)
	browser.connectControlling(keepalive)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runControlledBrowser(stop, 30*time.Millisecond, browser.relay)
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	wireWaitFor(t, 20*keepalive, "relay pair selected while the browser keeps checking it",
		func() bool { return browser.selectedPath() == browser.relay })
}

// The whole link stalls for a few keepalives, and the relay may answer first
// when it is back. The selected pair has a check of its own under way by then,
// at any moment the stall ends, so the selection stays.
func TestControllingFailoverWholeLinkStallAnyLengthStays(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	for stall := 210 * time.Millisecond; stall < 360*time.Millisecond; stall += 7 * time.Millisecond {
		t.Run(stall.String(), func(t *testing.T) {
			t.Parallel()
			browser, _ := newWireSetupRole(t, keepalive, true)
			paths := []*wirePath{browser.direct, browser.relay}
			for _, path := range paths {
				path.setRoundTrip(10 * time.Millisecond)
			}
			browser.connectControlling(keepalive)
			var switched atomic.Bool
			if err := browser.agent.OnSelectedCandidatePairChange(func(Candidate, Candidate) {
				switched.Store(true)
			}); err != nil {
				t.Fatal(err)
			}
			stop := make(chan struct{})
			defer close(stop)
			go browser.runControlledBrowser(stop, 40*time.Millisecond, paths...)
			for _, path := range paths {
				path.dropIn.Store(true)
				path.dropOut.Store(true)
			}
			time.Sleep(stall)
			for _, path := range paths {
				path.dropIn.Store(false)
				path.dropOut.Store(false)
			}
			time.Sleep(5 * keepalive)
			if switched.Load() {
				t.Fatal("the selection moved although both paths came back together")
			}
		})
	}
}

// The selected pair's answer is overdue. It is checked again and, once its
// consent has run out, the relay pair is nominated, all without a keepalive
// tick (there is no ticker here).
func TestControllingFailoverChecksOverdueSelectedPairWithoutTick(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, 60*time.Millisecond, -1)
		cfAge(u.relay, 0, -1)
		u.agent.maybeFailover()
	})
	if req, _ := followTestReadCheck(u.directPeer, time.Second); req == nil {
		t.Fatal("the selected pair was not checked again when its answer was overdue")
	}
	if cfReadUseCandidate(t, u.relayPeer, time.Second) == nil {
		t.Fatal("the failover did not start when the selected pair's consent ran out")
	}
}

// An answer in time leaves nothing scheduled, so a healthy call has no extra
// wake-ups.
func TestControllingFailoverAnswerCancelsOverdueCheck(t *testing.T) {
	u := newCFUnit(t)
	legacyTestOnLoop(t, u.agent, func() {
		cfAge(u.direct, 60*time.Millisecond, -1)
		cfAge(u.relay, 0, -1)
		u.agent.maybeFailover()
		cfAge(u.direct, 0, -1)
		u.agent.selectedAnswered(u.direct)
	})
	if req, _ := followTestReadCheck(u.directPeer, 300*time.Millisecond); req != nil {
		t.Fatal("the selected pair was checked again although it had answered")
	}
}

func TestSlowLinkPatience(t *testing.T) {
	for _, test := range []struct{ rtt, want time.Duration }{
		{0, 0},
		{100 * time.Millisecond, 0},
		{150 * time.Millisecond, 300 * time.Millisecond},
		{250 * time.Millisecond, 900 * time.Millisecond},
		{2 * time.Second, time.Second},
	} {
		u := newCFUnit(t)
		u.direct.UpdateRoundTripTime(test.rtt)
		if got := slowLinkPatience(u.direct); (got - test.want).Abs() > time.Millisecond {
			t.Errorf("round trip %v: %v more, want %v", test.rtt, got, test.want)
		}
	}
}
