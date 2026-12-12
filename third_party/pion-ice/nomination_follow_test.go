// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build !js

package ice

// Guard tests for nomination_follow.go that drive the
// selector with single messages. nomination_follow_wire_test.go has the
// over-time tests against a fake browser. Like legacy_pair_test.go they use
// no upstream test helpers.

import (
	"net"
	"testing"
	"time"

	"github.com/pion/stun/v4"
)

const followTestRemotePwd = "remotepasswordremotepassword"

type followTestSetup struct {
	agent        *Agent
	direct       *CandidatePair // higher priority (remote host)
	relay        *CandidatePair // lower priority (remote relay)
	directPeer   net.PacketConn
	relayPeer    net.PacketConn
	local        Candidate
	remoteDirect Candidate
	remoteRelay  Candidate
}

func followTestRemote(t *testing.T, relay bool) (Candidate, net.PacketConn) {
	t.Helper()
	peer, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	port := peer.LocalAddr().(*net.UDPAddr).Port //nolint:forcetypeassert
	var candidate Candidate
	if relay {
		candidate, err = NewCandidateRelay(&CandidateRelayConfig{
			Network: "udp", Address: "127.0.0.1", Port: port, Component: 1, RelAddr: "127.0.0.1", RelPort: port,
		})
	} else {
		candidate, err = NewCandidateHost(&CandidateHostConfig{
			Network: "udp", Address: "127.0.0.1", Port: port, Component: 1,
		})
	}
	if err != nil {
		t.Fatal(err)
	}

	return candidate, peer
}

// newFollowTestSetup builds a controlled agent (the SFU answering the
// browser's offer) with the direct pair selected and a relay pair that
// succeeded during the initial checks. No ticker runs: nothing is sent
// unless a test causes it.
func newFollowTestSetup(t *testing.T, config *AgentConfig) *followTestSetup {
	t.Helper()
	if config == nil {
		config = &AgentConfig{}
	}
	config.NetworkTypes = []NetworkType{NetworkTypeUDP4}
	config.MulticastDNSMode = MulticastDNSModeDisabled
	agent, err := NewAgent(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	local, err := NewCandidateHost(&CandidateHostConfig{
		Network: "udp", Address: "127.0.0.1", Port: conn.LocalAddr().(*net.UDPAddr).Port, //nolint:forcetypeassert
		Component: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	setup := &followTestSetup{agent: agent, local: local}
	setup.remoteDirect, setup.directPeer = followTestRemote(t, false)
	setup.remoteRelay, setup.relayPeer = followTestRemote(t, true)
	legacyTestOnLoop(t, agent, func() {
		if agent.isControlling.Load() {
			t.Fatal("test agent is controlling")
		}
		agent.remoteUfrag, agent.remotePwd = "remoteufrag", followTestRemotePwd
		initialized := make(chan struct{})
		close(initialized)
		local.start(agent, conn, initialized)
		agent.localCandidates[NetworkTypeUDP4] = append(agent.localCandidates[NetworkTypeUDP4], local)
		agent.remoteCandidates[NetworkTypeUDP4] = append(agent.remoteCandidates[NetworkTypeUDP4],
			setup.remoteDirect, setup.remoteRelay)
		setup.direct = agent.addPair(local, setup.remoteDirect)
		setup.relay = agent.addPair(local, setup.remoteRelay)
		for _, pair := range []*CandidatePair{setup.direct, setup.relay} {
			pair.state = CandidatePairStateSucceeded
			pair.UpdateRoundTripTime(time.Millisecond)
		}
		agent.setSelectedPair(setup.direct)
	})
	if setup.direct.priority() <= setup.relay.priority() {
		t.Fatalf("direct pair priority %d not above relay %d", setup.direct.priority(), setup.relay.priority())
	}

	return setup
}

// nominate delivers a browser check with USE-CANDIDATE on the pair to remote.
func (s *followTestSetup) nominate(t *testing.T, remote Candidate) {
	t.Helper()
	msg, err := stun.Build(stun.BindingRequest, stun.TransactionID, UseCandidate(), AttrControlling(1),
		stun.NewUsername(s.agent.localUfrag+":remoteufrag"))
	if err != nil {
		t.Fatal(err)
	}
	legacyTestOnLoop(t, s.agent, func() {
		s.agent.getSelector().HandleBindingRequest(msg, s.local, remote)
	})
}

func (s *followTestSetup) selected() *CandidatePair { return s.agent.getSelectedPair() }

// waitSelected polls for want to become the selected pair.
func (s *followTestSetup) waitSelected(want *CandidatePair) bool {
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if s.selected() == want {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}

	return false
}

// followTestAge makes pair look as if our last check on it was answered age ago.
func followTestAge(pair *CandidatePair, age time.Duration) {
	pair.lastResponseReceivedAt.Store(time.Now().Add(-age))
}

// followTestReadCheck returns the next Binding request (a check from the
// agent) on peer, or nil if none arrives within wait.
func followTestReadCheck(peer net.PacketConn, wait time.Duration) (*stun.Message, net.Addr) {
	buf := make([]byte, 1500)
	deadline := time.Now().Add(wait)
	for {
		_ = peer.SetReadDeadline(deadline)
		n, from, err := peer.ReadFrom(buf)
		if err != nil {
			return nil, nil
		}
		msg := &stun.Message{Raw: append([]byte(nil), buf[:n]...)}
		if msg.Decode() == nil && msg.Type == stun.BindingRequest {
			return msg, from
		}
	}
}

// followTestAnswer answers the agent's check req on peer with a Binding
// success, as the browser does.
func followTestAnswer(t *testing.T, peer net.PacketConn, req *stun.Message, to net.Addr) {
	t.Helper()
	udp := to.(*net.UDPAddr) //nolint:forcetypeassert
	resp, err := stun.Build(stun.NewTransactionIDSetter(req.TransactionID), stun.BindingSuccess,
		&stun.XORMappedAddress{IP: udp.IP, Port: udp.Port},
		stun.NewShortTermIntegrity(followTestRemotePwd), stun.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := peer.WriteTo(resp.Raw, to); err != nil {
		t.Fatal(err)
	}
}

// followTestPrflx adds the browser's direct address as the agent first
// learns it, from a check (a peer-reflexive remote candidate, on its own
// socket, with a succeeded pair from the setup's local candidate). It also
// returns a server-reflexive candidate with the same address, as the browser
// signals it later; adding that replaces the pair (RFC 8838 §11.4).
func followTestPrflx(t *testing.T, setup *followTestSetup) (*CandidatePair, net.PacketConn, Candidate) {
	t.Helper()
	peer, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	port := peer.LocalAddr().(*net.UDPAddr).Port //nolint:forcetypeassert
	prflx, err := NewCandidatePeerReflexive(&CandidatePeerReflexiveConfig{
		Network: "udp", Address: "127.0.0.1", Port: port, Component: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	srflx, err := NewCandidateServerReflexive(&CandidateServerReflexiveConfig{
		Network: "udp", Address: "127.0.0.1", Port: port, Component: 1, RelAddr: "192.168.1.2", RelPort: port,
	})
	if err != nil {
		t.Fatal(err)
	}
	var pair *CandidatePair
	legacyTestOnLoop(t, setup.agent, func() {
		setup.agent.remoteCandidates[NetworkTypeUDP4] = append(setup.agent.remoteCandidates[NetworkTypeUDP4], prflx)
		pair = setup.agent.addPair(setup.local, prflx)
		pair.state = CandidatePairStateSucceeded
		pair.UpdateRoundTripTime(time.Millisecond)
	})

	return pair, peer, srflx
}

// followTestReplace signals srflx, which replaces the peer-reflexive pair
// old, and returns the replacement pair.
func followTestReplace(t *testing.T, setup *followTestSetup, old *CandidatePair, srflx Candidate) *CandidatePair {
	t.Helper()
	var accepted bool
	var replacement *CandidatePair
	legacyTestOnLoop(t, setup.agent, func() {
		accepted = setup.agent.addRemoteCandidate(srflx)
		replacement = setup.agent.findPair(setup.local, srflx)
	})
	if !accepted || replacement == nil || replacement == old || replacement.id != old.id {
		t.Fatalf("precondition: signaling the address did not replace the peer-reflexive pair "+
			"(accepted %v, pair %v)", accepted, replacement)
	}

	return replacement
}

// followTestVerify expects the agent's triggered check on peer and answers it.
func followTestVerify(t *testing.T, peer net.PacketConn) {
	t.Helper()
	req, from := followTestReadCheck(peer, time.Second)
	if req == nil {
		t.Fatal("no triggered check to verify the nominated pair")
	}
	followTestAnswer(t, peer, req, from)
}

// The case upstream gets wrong: the direct path died and Chrome nominated the
// relay pair. The relay pair gets no keepalives while not selected, so its
// consent is old: it is verified with a check, and its response switches.
func TestFollowNominationOfLowerPriorityPairAfterConsentLoss(t *testing.T) {
	setup := newFollowTestSetup(t, nil)
	followTestAge(setup.direct, 10*time.Second)
	followTestAge(setup.relay, 10*time.Second)
	setup.nominate(t, setup.remoteRelay)
	if got := setup.selected(); got != setup.direct {
		t.Fatalf("switched to an unverified pair %v", got)
	}
	followTestVerify(t, setup.relayPeer)
	if !setup.waitSelected(setup.relay) {
		t.Fatalf("selected after the relay pair answered = %v, want the relay pair", setup.selected())
	}
}

// A nominated lower-priority pair that answered recently is followed at once.
func TestFollowNominationOfFreshLowerPriorityPair(t *testing.T) {
	setup := newFollowTestSetup(t, nil)
	followTestAge(setup.direct, 10*time.Second)
	setup.nominate(t, setup.remoteRelay)
	if got := setup.selected(); got != setup.relay {
		t.Fatalf("selected = %v, want the relay pair", got)
	}
}

// Chrome keeps USE-CANDIDATE on its higher-priority (dead) direct connection
// while it is unwritable. That must not pull the selection back: the pair is
// verified with a check first, whether or not the selected pair still
// answers, and followed only on its response.
func TestFollowNominationVerifiesUnansweredHigherPriorityPair(t *testing.T) {
	for _, selectedAnswers := range []bool{true, false} {
		setup := newFollowTestSetup(t, nil)
		legacyTestOnLoop(t, setup.agent, func() { setup.agent.setSelectedPair(setup.relay) })
		followTestAge(setup.direct, 10*time.Second)
		if !selectedAnswers {
			followTestAge(setup.relay, 10*time.Second)
		}
		setup.nominate(t, setup.remoteDirect)
		if got := setup.selected(); got != setup.relay {
			t.Fatalf("selected answers=%t: moved to the unanswered direct pair %v", selectedAnswers, got)
		}
		followTestVerify(t, setup.directPeer)
		if !setup.waitSelected(setup.direct) {
			t.Fatalf("selected answers=%t: answered higher-priority pair not followed", selectedAnswers)
		}
	}
}

// Upstream behaviour kept: with the selected pair answering, a lower-priority
// nomination is not followed, and a higher-priority pair that answers is.
func TestFollowNominationKeepsUpstreamRules(t *testing.T) {
	setup := newFollowTestSetup(t, nil)
	setup.nominate(t, setup.remoteRelay)
	if got := setup.selected(); got != setup.direct {
		t.Fatalf("lower-priority nomination moved a live selected pair to %v", got)
	}

	legacyTestOnLoop(t, setup.agent, func() { setup.agent.setSelectedPair(setup.relay) })
	setup.nominate(t, setup.remoteDirect)
	if got := setup.selected(); got != setup.direct {
		t.Fatalf("higher-priority answered nomination not followed, selected %v", got)
	}
}

// The consent window is two keepalive intervals.
func TestFollowNominationConsentWindow(t *testing.T) {
	keepalive := 500 * time.Millisecond
	for _, tc := range []struct {
		age    time.Duration
		follow bool
	}{{age: 700 * time.Millisecond, follow: false}, {age: 1300 * time.Millisecond, follow: true}} {
		setup := newFollowTestSetup(t, &AgentConfig{KeepaliveInterval: &keepalive})
		followTestAge(setup.direct, tc.age)
		setup.nominate(t, setup.remoteRelay)
		if got := setup.selected() == setup.relay; got != tc.follow {
			t.Fatalf("selected pair answered %v ago (keepalive %v): followed=%t, want %t",
				tc.age, keepalive, got, tc.follow)
		}
	}
}

// After following the relay pair, a late response to a keepalive that was in
// flight on the direct pair must not select it again: no nomination came.
func TestFollowNominationLateResponseDoesNotRevert(t *testing.T) {
	setup := newFollowTestSetup(t, nil)
	keepalive := func() (*stun.Message, net.Addr) {
		legacyTestOnLoop(t, setup.agent, setup.agent.checkKeepalive)

		return followTestReadCheck(setup.directPeer, time.Second)
	}
	// The browser nominated the direct pair before it succeeded, as at the
	// start of a call: the flag is set and decided by the next response.
	legacyTestOnLoop(t, setup.agent, func() { setup.direct.nominateOnBindingSuccess = true })
	firstReq, firstFrom := keepalive()
	if firstReq == nil {
		t.Fatal("no keepalive on the direct pair")
	}
	followTestAnswer(t, setup.directPeer, firstReq, firstFrom)
	time.Sleep(50 * time.Millisecond)
	heldReq, heldFrom := keepalive() // in flight, answered late
	if heldReq == nil {
		t.Fatal("no keepalive on the direct pair")
	}

	followTestAge(setup.direct, 10*time.Second)
	followTestAge(setup.relay, 10*time.Second)
	setup.nominate(t, setup.remoteRelay)
	followTestVerify(t, setup.relayPeer)
	if !setup.waitSelected(setup.relay) {
		t.Fatalf("precondition: relay pair not followed, selected %v", setup.selected())
	}

	followTestAnswer(t, setup.directPeer, heldReq, heldFrom) // the late response
	time.Sleep(100 * time.Millisecond)
	if got := setup.selected(); got != setup.relay {
		t.Fatalf("a late keepalive response re-selected %v without a nomination", got)
	}
}

// Lite agents keep the upstream rule and never send checks.
func TestFollowNominationLiteAgentSendsNoCheck(t *testing.T) {
	setup := newFollowTestSetup(t, &AgentConfig{
		Lite: true, CandidateTypes: []CandidateType{CandidateTypeHost}, EnableUseCandidateCheckPriority: true,
	})
	followTestAge(setup.direct, 10*time.Second)
	followTestAge(setup.relay, 10*time.Second)
	setup.nominate(t, setup.remoteRelay)
	if req, _ := followTestReadCheck(setup.relayPeer, 200*time.Millisecond); req != nil {
		t.Fatal("lite agent sent a connectivity check")
	}
	if got := setup.selected(); got != setup.direct {
		t.Fatalf("lite agent moved to a lower-priority pair %v", got)
	}
}

// A lower-priority nomination remembered while the selected pair answers is
// on the browser's peer-reflexive pair, and the browser then signals that
// address, which replaces the pair. When the selected pair's consent runs
// out, the replacement is verified and followed. Before, the retry verified
// the removed pair, so its answer (credited to the replacement) followed
// nothing.
func TestFollowNominationRememberedAcrossPeerReflexiveReplacement(t *testing.T) {
	log := &budgetTestLog{}
	keepalive := 100 * time.Millisecond
	setup := newFollowTestSetup(t, &AgentConfig{KeepaliveInterval: &keepalive, LoggerFactory: log})
	prflx, peer, srflx := followTestPrflx(t, setup)
	followTestAge(setup.direct, 0) // the selected pair still answers
	setup.nominate(t, prflx.Remote)
	var remembered bool
	legacyTestOnLoop(t, setup.agent, func() { remembered = setup.agent.nominationFollow.pending != nil })
	if got := setup.selected(); got != setup.direct || !remembered {
		t.Fatalf("precondition: selected %v, nomination remembered %v; want the direct pair kept and the "+
			"nomination remembered", got, remembered)
	}

	replacement := followTestReplace(t, setup, prflx, srflx)
	// The selected pair's consent runs out 2*keepalive after its last answer.
	req, from := followTestReadCheck(peer, time.Second)
	if req == nil {
		t.Fatal("the remembered nomination was not verified once the selected pair stopped answering")
	}
	followTestAnswer(t, peer, req, from)
	if !setup.waitSelected(replacement) {
		t.Fatalf("selected %v, want the replacement of the nominated pair", setup.selected())
	}
	if n := log.count("warn", "Failed to find pair"); n != 0 {
		t.Fatalf("%d checks or answers on the removed peer-reflexive candidate", n)
	}
}
