// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build !js

package ice

// Wire-level guards for nomination_follow.go: a fake
// libwebrtc peer on real UDP sockets answers pion's checks, nominates with
// USE-CANDIDATE, and paths are cut by dropping packets. Nothing is called on
// the selector directly; every decision is reached through handleInbound and
// the agent's own keepalive ticker.

import (
	"math"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/stun/v4"
)

const (
	wireBrowserUfrag = "browserufrag"
	wireBrowserPwd   = "browserpasswordbrowserpassword"
)

// wirePath is one browser-side socket (a direct host path or a relay path).
type wirePath struct {
	conn       net.PacketConn
	cand       Candidate
	dropIn     atomic.Bool // drop everything pion sends here (downlink dead)
	dropOut    atomic.Bool // browser stops sending here (uplink dead)
	noAnswer   atomic.Bool // browser keeps sending here but ignores pion's checks
	noAnswerUC atomic.Bool // pion's USE-CANDIDATE checks here are lost (plain ones answered)
	media      atomic.Int64
	gotChecks  atomic.Int64
	gotUseCand atomic.Int64 // pion's checks with USE-CANDIDATE (pion controlling)
	gotSuccess atomic.Int64
}

type wireBrowser struct {
	t          *testing.T
	agent      *Agent
	agentAddr  *net.UDPAddr
	agentUfrag string
	agentPwd   string
	tieBreaker uint64
	controlled bool // pion is controlling: ICE-CONTROLLED, no USE-CANDIDATE
	direct     *wirePath
	relay      *wirePath
	wg         sync.WaitGroup
}

func newWirePath(t *testing.T, relay bool) *wirePath {
	t.Helper()
	cand, conn := followTestRemote(t, relay)

	return &wirePath{conn: &wireDelayConn{PacketConn: conn}, cand: cand}
}

// wireDelayConn sends what the browser writes after delay, which gives the path
// that round trip.
type wireDelayConn struct {
	net.PacketConn
	delay atomic.Int64
}

func (c *wireDelayConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	delay := time.Duration(c.delay.Load())
	if delay == 0 {
		return c.PacketConn.WriteTo(b, addr)
	}
	packet := append([]byte(nil), b...)
	time.AfterFunc(delay, func() { _, _ = c.PacketConn.WriteTo(packet, addr) })

	return len(b), nil
}

func (p *wirePath) setRoundTrip(rtt time.Duration) {
	p.conn.(*wireDelayConn).delay.Store(int64(rtt)) //nolint:forcetypeassert
}

// serve answers pion's checks on the path like libwebrtc does, unless the
// downlink is cut.
func (b *wireBrowser) serve(path *wirePath) {
	defer b.wg.Done()
	buf := make([]byte, 1500)
	for {
		n, from, err := path.conn.ReadFrom(buf)
		if err != nil {
			return
		}
		raw := append([]byte(nil), buf[:n]...)
		msg := &stun.Message{Raw: raw}
		isCheck := stun.IsMessage(raw) && msg.Decode() == nil && msg.Type == stun.BindingRequest
		if isCheck {
			// A check for someone else (a stale datagram from an earlier
			// test's agent on a reused port) is ignored, as a browser does.
			var username stun.Username
			if username.GetFrom(msg) != nil || username.String() != wireBrowserUfrag+":"+b.agentUfrag {
				continue
			}
			// Counted as sent by pion, delivered or not.
			path.gotChecks.Add(1)
			if msg.Contains(stun.AttrUseCandidate) {
				path.gotUseCand.Add(1)
			}
		}
		if path.dropIn.Load() {
			continue
		}
		if !stun.IsMessage(raw) {
			path.media.Add(1)

			continue
		}
		if !isCheck && msg.Decode() != nil {
			continue
		}
		switch msg.Type {
		case stun.BindingRequest:
			if stun.MessageIntegrity([]byte(wireBrowserPwd)).Check(msg) != nil {
				b.t.Errorf("pion check with bad integrity from %s", from)

				continue
			}
			if path.dropOut.Load() || path.noAnswer.Load() ||
				(path.noAnswerUC.Load() && msg.Contains(stun.AttrUseCandidate)) {
				continue
			}
			udp := from.(*net.UDPAddr) //nolint:forcetypeassert
			resp, err := stun.Build(msg, stun.BindingSuccess,
				&stun.XORMappedAddress{IP: udp.IP, Port: udp.Port},
				stun.NewShortTermIntegrity(wireBrowserPwd), stun.Fingerprint)
			if err != nil {
				b.t.Error(err)

				continue
			}
			_, _ = path.conn.WriteTo(resp.Raw, from)
		case stun.BindingSuccess:
			path.gotSuccess.Add(1)
		}
	}
}

// check sends one browser connectivity check on path.
func (b *wireBrowser) check(path *wirePath, useCandidate bool) {
	if path.dropOut.Load() {
		return
	}
	setters := []stun.Setter{
		stun.BindingRequest, stun.TransactionID,
		stun.NewUsername(b.agentUfrag + ":" + wireBrowserUfrag),
		PriorityAttr(path.cand.Priority()),
	}
	if b.controlled {
		setters = append(setters, AttrControlled(b.tieBreaker))
	} else {
		setters = append(setters, AttrControlling(b.tieBreaker)) // the browser offered
	}
	if useCandidate {
		setters = append(setters, UseCandidate())
	}
	setters = append(setters, stun.NewShortTermIntegrity(b.agentPwd), stun.Fingerprint)
	msg, err := stun.Build(setters...)
	if err != nil {
		b.t.Error(err)

		return
	}
	_, _ = path.conn.WriteTo(msg.Raw, b.agentAddr)
}

func (b *wireBrowser) sendMedia(path *wirePath) {
	if !path.dropOut.Load() {
		_, _ = path.conn.WriteTo([]byte{0x80, 0x60, 0, 1}, b.agentAddr)
	}
}

// newWireSetup starts a controlled agent (the SFU answering the browser's
// offer) with one local host candidate and the browser's direct and relay
// candidates, with keepalive as configured.
func newWireSetup(t *testing.T, keepalive time.Duration) (*wireBrowser, *Conn) {
	t.Helper()

	return newWireSetupRole(t, keepalive, false)
}

// newWireSetupRole is newWireSetup with the SFU controlling when controlling
// is set, as after an ICE restart the SFU offered; the browser is then
// controlled and never nominates.
func newWireSetupRole(t *testing.T, keepalive time.Duration, controlling bool) (*wireBrowser, *Conn) {
	t.Helper()

	return newWireSetupOptions(t, keepalive, controlling, wireSetupOptions{})
}

// wireSetupOptions adjusts newWireSetupOptions for a test.
type wireSetupOptions struct {
	relayAcceptanceMinWait *time.Duration
	// beforeChecks runs before the browser's candidates are added, so a path
	// can be cut before the first check goes out.
	beforeChecks func(*wireBrowser)
}

func newWireSetupOptions(
	t *testing.T, keepalive time.Duration, controlling bool, opts wireSetupOptions,
) (*wireBrowser, *Conn) {
	t.Helper()
	checkInterval := 20 * time.Millisecond
	agent, err := NewAgent(&AgentConfig{
		NetworkTypes:           []NetworkType{NetworkTypeUDP4},
		MulticastDNSMode:       MulticastDNSModeDisabled,
		KeepaliveInterval:      &keepalive,
		CheckInterval:          &checkInterval,
		RelayAcceptanceMinWait: opts.relayAcceptanceMinWait,
	})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	agentAddr := conn.LocalAddr().(*net.UDPAddr) //nolint:forcetypeassert
	local, err := NewCandidateHost(&CandidateHostConfig{
		Network: "udp", Address: "127.0.0.1", Port: agentAddr.Port, Component: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	ufrag, pwd, err := agent.GetLocalUserCredentials()
	if err != nil {
		t.Fatal(err)
	}
	browser := &wireBrowser{
		t: t, agent: agent, agentAddr: agentAddr, agentUfrag: ufrag, agentPwd: pwd,
		tieBreaker: math.MaxUint64 - 7,
		controlled: controlling,
		direct:     newWirePath(t, false),
		relay:      newWirePath(t, true),
	}
	t.Cleanup(func() {
		_ = agent.Close()
		_ = browser.direct.conn.Close()
		_ = browser.relay.conn.Close()
		browser.wg.Wait()
	})
	browser.wg.Add(2)
	go browser.serve(browser.direct)
	go browser.serve(browser.relay)

	legacyTestOnLoop(t, agent, func() {
		initialized := make(chan struct{})
		close(initialized)
		local.start(agent, conn, initialized)
		agent.localCandidates[NetworkTypeUDP4] = append(agent.localCandidates[NetworkTypeUDP4], local)
	})
	if opts.beforeChecks != nil {
		opts.beforeChecks(browser)
	}
	if err := agent.startConnectivityChecks(controlling, wireBrowserUfrag, wireBrowserPwd); err != nil {
		t.Fatal(err)
	}
	legacyTestOnLoop(t, agent, func() {
		agent.addRemoteCandidate(browser.direct.cand)
		agent.addRemoteCandidate(browser.relay.cand)
	})

	return browser, &Conn{agent: agent}
}

func (b *wireBrowser) pair(path *wirePath) *CandidatePair {
	var pair *CandidatePair
	legacyTestOnLoop(b.t, b.agent, func() {
		for _, p := range b.agent.checklist {
			if p.Remote.Equal(path.cand) {
				pair = p
			}
		}
	})

	return pair
}

func (b *wireBrowser) selectedPath() *wirePath {
	selected := b.agent.getSelectedPair()
	switch {
	case selected == nil:
		return nil
	case selected.Remote.Equal(b.direct.cand):
		return b.direct
	case selected.Remote.Equal(b.relay.cand):
		return b.relay
	}

	return nil
}

func wireWaitFor(t *testing.T, within time.Duration, what string, cond func() bool) time.Duration {
	t.Helper()
	start := time.Now()
	for !cond() {
		if time.Since(start) > within {
			t.Fatalf("%s: not within %v", what, within)
		}
		time.Sleep(5 * time.Millisecond)
	}

	return time.Since(start)
}

// connectDirect runs the initial checks (both pairs succeed) and lets the
// browser nominate the direct pair, as Chrome does on a LAN.
func (b *wireBrowser) connectDirect() {
	b.t.Helper()
	wireWaitFor(b.t, 2*time.Second, "both pairs succeeded", func() bool {
		ok := false
		legacyTestOnLoop(b.t, b.agent, func() {
			succeeded := 0
			for _, p := range b.agent.checklist {
				if p.state == CandidatePairStateSucceeded {
					succeeded++
				}
			}
			ok = succeeded == 2
		})

		return ok
	})
	b.check(b.direct, true)
	wireWaitFor(b.t, time.Second, "direct pair selected", func() bool { return b.selectedPath() == b.direct })
}

// runBrowser emulates libwebrtc after it moved to the relay: USE-CANDIDATE
// on every check of its selected connection, and on the higher-priority
// direct connection while it is unwritable; media on the relay.
func (b *wireBrowser) runBrowser(stop <-chan struct{}, interval time.Duration, alsoNominateDirect bool) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			b.check(b.relay, true)
			if alsoNominateDirect {
				b.check(b.direct, true)
			}
			b.sendMedia(b.relay)
		}
	}
}

// The direct path dies both ways; the browser moves to the relay and
// nominates it. pion must follow once its own keepalives on the direct pair
// go unanswered, and its media must arrive on the relay.
func TestFollowNominationWireAfterDirectPathDies(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, conn := newWireSetup(t, keepalive)
	browser.connectDirect()
	// A call in progress: only the selected pair gets keepalives, so the
	// relay pair's last response is old when the browser nominates it.
	time.Sleep(4 * keepalive)

	directPair, relayPair := browser.pair(browser.direct), browser.pair(browser.relay)
	if age := time.Since(relayPair.LastResponseReceivedAt()); age <= 2*keepalive {
		t.Fatalf("precondition: relay pair answered %v ago; the verify-then-follow path would be skipped", age)
	}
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
	go browser.runBrowser(stop, 50*time.Millisecond, false)

	// Stale after 2*keepalive from the last answered keepalive, plus a
	// nomination interval, plus the triggered check's round trip.
	took := wireWaitFor(t, 20*keepalive, "relay pair selected after the direct path died",
		func() bool { return browser.selectedPath() == browser.relay })
	t.Logf("switched to relay %v after the cut (consent window %v)", took, 2*keepalive)
	wireWaitFor(t, time.Second, "selected-pair change notified", func() bool { return switchedAt.Load() != nil })
	silent := switchedAt.Load().(time.Time).Sub(directPair.LastResponseReceivedAt()) //nolint:forcetypeassert
	if silent < 2*keepalive {
		t.Fatalf("switched when the direct pair had been silent for %v, inside the consent window %v",
			silent, 2*keepalive)
	}

	before := browser.relay.media.Load()
	for range 10 {
		if _, err := conn.Write([]byte{0x80, 0x60, 0, 2}); err != nil {
			t.Fatal(err)
		}
	}
	wireWaitFor(t, time.Second, "media from pion on the relay path",
		func() bool { return browser.relay.media.Load() >= before+10 })
}

// The downlink of the direct path dies but the uplink still works: the
// browser's checks with USE-CANDIDATE on the (unwritable for it) direct pair
// still reach pion. pion must move to the relay and not flap back to the
// direct pair, whose triggered checks go unanswered.
func TestFollowNominationWireNoFlapOnHalfDeadDirectPath(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetup(t, keepalive)
	browser.connectDirect()
	time.Sleep(4 * keepalive)

	var changes atomic.Int64
	if err := browser.agent.OnSelectedCandidatePairChange(func(Candidate, Candidate) { changes.Add(1) }); err != nil {
		t.Fatal(err)
	}
	browser.direct.dropIn.Store(true) // downlink only
	stop := make(chan struct{})
	defer close(stop)
	go browser.runBrowser(stop, 50*time.Millisecond, true)

	wireWaitFor(t, 20*keepalive, "relay pair selected", func() bool { return browser.selectedPath() == browser.relay })
	checksBefore := browser.direct.gotChecks.Load()
	changesAt := changes.Load()
	deadline := time.Now().Add(10 * keepalive)
	for time.Now().Before(deadline) {
		if browser.selectedPath() != browser.relay {
			t.Fatal("selection flapped back to the half-dead direct pair")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := changes.Load(); got != changesAt {
		t.Fatalf("%d selected-pair changes while the direct pair stayed unanswered", got-changesAt)
	}
	// Each USE-CANDIDATE on the direct pair costs one triggered check; the
	// verification is not a busy loop.
	sent := browser.direct.gotChecks.Load() - checksBefore
	if limit := int64(10*keepalive/(50*time.Millisecond)) + 5; sent > limit {
		t.Fatalf("%d checks on the dead direct pair in %v, want at most %d", sent, 10*keepalive, limit)
	}

	// The direct downlink comes back: the browser's next USE-CANDIDATE on it
	// is verified and followed (upstream rule, higher priority).
	browser.direct.dropIn.Store(false)
	wireWaitFor(t, 20*keepalive, "direct pair re-selected once it answers",
		func() bool { return browser.selectedPath() == browser.direct })
}

// With both pairs answering, a lower-priority nomination is not followed.
func TestFollowNominationWireIgnoresLowerPriorityWhileSelectedAnswers(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetup(t, keepalive)
	browser.connectDirect()
	stop := make(chan struct{})
	defer close(stop)
	go browser.runBrowser(stop, 50*time.Millisecond, false)
	deadline := time.Now().Add(10 * keepalive)
	for time.Now().Before(deadline) {
		if browser.selectedPath() != browser.direct {
			t.Fatal("followed a lower-priority nomination while the selected pair answered")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Real timings (2 s keepalive): the downlink is back on the relay within
// about consentStaleAfter (4 s) plus one Chrome check interval.
func TestFollowNominationWireDefaultTimings(t *testing.T) {
	if testing.Short() {
		t.Skip("takes ~5 s")
	}
	browser, _ := newWireSetup(t, defaultKeepaliveInterval)
	browser.connectDirect()
	time.Sleep(5 * time.Second) // the relay pair's consent goes old, as in a call
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	stop := make(chan struct{})
	defer close(stop)
	go browser.runBrowser(stop, 500*time.Millisecond, false)
	took := wireWaitFor(t, 6*time.Second, "relay pair selected",
		func() bool { return browser.selectedPath() == browser.relay })
	t.Logf("switched to relay %v after the cut", took)
}

// One USE-CANDIDATE on a relay pair with old consent, after the selected
// pair went silent: the switch must happen on the triggered check's response
// (HandleSuccessResponse), not wait for the browser's next nomination, which
// Chrome sends only with its next check on that connection (~2.5 s later).
func TestFollowNominationWireOnTriggeredCheckResponse(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetup(t, keepalive)
	browser.connectDirect()
	time.Sleep(4 * keepalive)
	directPair := browser.pair(browser.direct)
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	wireWaitFor(t, 20*keepalive, "direct pair consent stale", func() bool {
		return time.Since(directPair.LastResponseReceivedAt()) > 2*keepalive+20*time.Millisecond
	})
	if browser.selectedPath() != browser.direct {
		t.Fatal("precondition: direct pair still selected")
	}
	browser.check(browser.relay, true) // a single nomination
	wireWaitFor(t, 20*keepalive, "relay selected on the triggered check's response",
		func() bool { return browser.selectedPath() == browser.relay })
}

// One relay nomination arrives while the direct pair still answers (Chrome
// moved first), then the direct path dies and no further nomination comes.
// The ignored nomination is remembered and checked again once the direct
// pair's consent runs out, so the downlink follows without waiting for the
// browser's next check on the relay connection.
func TestFollowNominationWireRetriesIgnoredNomination(t *testing.T) {
	const keepalive = 100 * time.Millisecond
	browser, _ := newWireSetup(t, keepalive)
	browser.connectDirect()
	time.Sleep(4 * keepalive)
	browser.check(browser.relay, true) // a single nomination, ignored for now
	wireWaitFor(t, time.Second, "nomination received", func() bool {
		ignored := false
		legacyTestOnLoop(t, browser.agent, func() { ignored = browser.agent.nominationFollow.pending != nil })

		return ignored
	})
	if browser.selectedPath() != browser.direct {
		t.Fatal("followed a lower-priority nomination while the direct pair answered")
	}
	browser.direct.dropIn.Store(true)
	browser.direct.dropOut.Store(true)
	took := wireWaitFor(t, 20*keepalive, "relay pair selected from the remembered nomination",
		func() bool { return browser.selectedPath() == browser.relay })
	t.Logf("switched %v after the cut, with no second nomination", took)
}
