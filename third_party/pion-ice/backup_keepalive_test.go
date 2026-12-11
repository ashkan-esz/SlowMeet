// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build !js

package ice

// Guard tests for backup_keepalive.go, on the setup of
// nomination_follow_test.go (direct pair selected, relay pair succeeded).

import (
	"net"
	"slices"
	"testing"
	"time"

	"github.com/pion/stun/v4"
)

// backupTestCheck returns whether a plain check (no USE-CANDIDATE) arrived.
func backupTestCheck(t *testing.T, setup *followTestSetup, onRelay bool, wait time.Duration) bool {
	t.Helper()
	peer := setup.directPeer
	if onRelay {
		peer = setup.relayPeer
	}
	req, _ := followTestReadCheck(peer, wait)
	if req != nil && req.Contains(stun.AttrUseCandidate) {
		t.Fatal("a backup check nominated its pair")
	}

	return req != nil
}

// backupTestAge makes every backup check look age older.
func backupTestAge(t *testing.T, agent *Agent, age time.Duration) {
	t.Helper()
	legacyTestOnLoop(t, agent, func() {
		for pair, last := range agent.backupKeepalive.lastAt {
			agent.backupKeepalive.lastAt[pair] = last.Add(-age)
		}
	})
}

// backupTestRelayPriority is a libwebrtc relay candidate priority with type
// preference typePref: TURN/UDP 2, TURN/TCP 1, TURNS 0.
func backupTestRelayPriority(typePref uint32) uint32 {
	return typePref<<24 | 0xffff<<8 | 255
}

// backupTestRemote adds a remote candidate of type typ and priority on its
// own socket, and a pair to it from the setup's local candidate in state.
func backupTestRemote(t *testing.T, setup *followTestSetup, typ CandidateType, priority uint32,
	state CandidatePairState,
) (*CandidatePair, net.PacketConn) {
	t.Helper()
	peer, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	port := peer.LocalAddr().(*net.UDPAddr).Port //nolint:forcetypeassert
	var remote Candidate
	switch typ {
	case CandidateTypeRelay:
		remote, err = NewCandidateRelay(&CandidateRelayConfig{
			Network: "udp", Address: "127.0.0.1", Port: port, Component: 1,
			RelAddr: "127.0.0.1", RelPort: port, Priority: priority,
		})
	case CandidateTypeServerReflexive:
		remote, err = NewCandidateServerReflexive(&CandidateServerReflexiveConfig{
			Network: "udp", Address: "127.0.0.1", Port: port, Component: 1,
			RelAddr: "127.0.0.1", RelPort: port, Priority: priority,
		})
	default:
		remote, err = NewCandidateHost(&CandidateHostConfig{
			Network: "udp", Address: "127.0.0.1", Port: port, Component: 1, Priority: priority,
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	var pair *CandidatePair
	legacyTestOnLoop(t, setup.agent, func() {
		setup.agent.remoteCandidates[NetworkTypeUDP4] = append(setup.agent.remoteCandidates[NetworkTypeUDP4], remote)
		pair = setup.agent.addPair(setup.local, remote)
		pair.state = state
	})

	return pair, peer
}

// backupTestChecked returns which of peers got a plain check within wait.
func backupTestChecked(t *testing.T, peers []net.PacketConn, wait time.Duration) []bool {
	t.Helper()
	got := make([]bool, len(peers))
	for i, peer := range peers {
		req, _ := followTestReadCheck(peer, wait)
		if req != nil && req.Contains(stun.AttrUseCandidate) {
			t.Fatal("a backup check nominated its pair")
		}
		got[i] = req != nil
	}

	return got
}

// The relay pair is checked while the direct pair is selected, once per
// interval, without nominating it, and answering it refreshes its consent.
func TestBackupKeepaliveChecksRelayPairWhileDirectSelected(t *testing.T) {
	setup := newFollowTestSetup(t, nil)
	followTestAge(setup.relay, 10*time.Second)
	legacyTestOnLoop(t, setup.agent, setup.agent.maybeBackupKeepalive)
	req, from := followTestReadCheck(setup.relayPeer, time.Second)
	if req == nil {
		t.Fatal("no check on the relay pair")
	}
	if req.Contains(stun.AttrUseCandidate) {
		t.Fatal("the backup check nominated the relay pair")
	}
	if backupTestCheck(t, setup, false, 100*time.Millisecond) {
		t.Fatal("the backup check went to the selected direct pair")
	}
	followTestAnswer(t, setup.relayPeer, req, from)
	deadline := time.Now().Add(time.Second)
	for !setup.agent.pairConsentFresh(setup.relay, time.Now()) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !setup.agent.pairConsentFresh(setup.relay, time.Now()) {
		t.Fatal("the answer did not refresh the relay pair's consent")
	}
	if got := setup.selected(); got != setup.direct {
		t.Fatalf("the backup check changed the selection to %v", got)
	}

	legacyTestOnLoop(t, setup.agent, setup.agent.maybeBackupKeepalive)
	if backupTestCheck(t, setup, true, 100*time.Millisecond) {
		t.Fatal("a second backup check within the interval")
	}
	backupTestAge(t, setup.agent, backupKeepaliveInterval)
	legacyTestOnLoop(t, setup.agent, setup.agent.maybeBackupKeepalive)
	if !backupTestCheck(t, setup, true, time.Second) {
		t.Fatal("no backup check after the interval")
	}
}

// A backup pair that appears later (the remote's relay candidate arrives
// after the selection) is checked at once, not an interval later.
func TestBackupKeepaliveChecksNewPairAtOnce(t *testing.T) {
	setup := newFollowTestSetup(t, nil)
	legacyTestOnLoop(t, setup.agent, func() {
		setup.relay.state = CandidatePairStateFailed // no backup yet
		setup.agent.maybeBackupKeepalive()
	})
	if backupTestCheck(t, setup, true, 100*time.Millisecond) {
		t.Fatal("checked a failed pair")
	}
	legacyTestOnLoop(t, setup.agent, func() {
		setup.relay.state = CandidatePairStateWaiting // the relay pair is there now
		setup.agent.maybeBackupKeepalive()
	})
	if !backupTestCheck(t, setup, true, time.Second) {
		t.Fatal("a backup pair that appeared later was not checked at once")
	}
}

// With the relay pair selected, the backup is the direct pair.
func TestBackupKeepaliveChecksDirectPairWhileRelaySelected(t *testing.T) {
	setup := newFollowTestSetup(t, nil)
	legacyTestOnLoop(t, setup.agent, func() {
		setup.agent.setSelectedPair(setup.relay)
		setup.agent.maybeBackupKeepalive()
	})
	if !backupTestCheck(t, setup, false, time.Second) {
		t.Fatal("no check on the direct pair while the relay pair is selected")
	}
}

// Lite agents send no checks.
func TestBackupKeepaliveLiteAgentSendsNothing(t *testing.T) {
	setup := newFollowTestSetup(t, &AgentConfig{
		Lite: true, CandidateTypes: []CandidateType{CandidateTypeHost},
	})
	legacyTestOnLoop(t, setup.agent, setup.agent.maybeBackupKeepalive)
	if backupTestCheck(t, setup, true, 200*time.Millisecond) {
		t.Fatal("a lite agent sent a backup check")
	}
}

// A browser given TURN over UDP, TCP and TLS has three relay candidates, all
// UDP addresses on the TURN server, which libwebrtc ranks by type preference
// 2, 1 and 0. Each relay connection is kept alive, not only the TURN/UDP one,
// so a failure of all UDP leaves the TCP and TLS relays to switch to. With a
// relay pair selected, the direct pair and the other relays are kept alive.
func TestBackupKeepaliveChecksEveryRelayConnection(t *testing.T) {
	setup := newFollowTestSetup(t, nil)
	legacyTestOnLoop(t, setup.agent, func() { setup.relay.state = CandidatePairStateFailed })
	udp, udpPeer := backupTestRemote(t, setup, CandidateTypeRelay, backupTestRelayPriority(2), CandidatePairStateSucceeded)
	_, tcpPeer := backupTestRemote(t, setup, CandidateTypeRelay, backupTestRelayPriority(1), CandidatePairStateSucceeded)
	_, tlsPeer := backupTestRemote(t, setup, CandidateTypeRelay, backupTestRelayPriority(0), CandidatePairStateSucceeded)

	legacyTestOnLoop(t, setup.agent, setup.agent.maybeBackupKeepalive)
	got := backupTestChecked(t, []net.PacketConn{udpPeer, tcpPeer, tlsPeer, setup.directPeer}, 200*time.Millisecond)
	if !got[0] || !got[1] || !got[2] {
		t.Fatalf("direct selected: relay checks udp=%t tcp=%t tls=%t, want all", got[0], got[1], got[2])
	}
	if got[3] {
		t.Fatal("direct selected: a backup check went to the selected direct pair")
	}

	// An interval later, so the checks above no longer hold the budget.
	backupTestAge(t, setup.agent, backupKeepaliveInterval)
	legacyTestOnLoop(t, setup.agent, func() {
		setup.agent.setSelectedPair(udp)
		setup.agent.maybeBackupKeepalive()
	})
	got = backupTestChecked(t, []net.PacketConn{setup.directPeer, tcpPeer, tlsPeer, udpPeer}, 200*time.Millisecond)
	if !got[0] || !got[1] || !got[2] {
		t.Fatalf("TURN/UDP selected: checks direct=%t tcp=%t tls=%t, want all", got[0], got[1], got[2])
	}
	if got[3] {
		t.Fatal("TURN/UDP selected: a backup check went to the selected relay pair")
	}
}

// At most backupKeepaliveMaxPairs paths are kept alive, the best ones, and
// at most that many checks go out per interval, also when a better pair
// appears on a path checked moments ago.
func TestBackupKeepaliveCapsPairsAndRate(t *testing.T) {
	setup := newFollowTestSetup(t, nil)
	legacyTestOnLoop(t, setup.agent, func() { setup.relay.state = CandidatePairStateFailed })
	peers := make([]net.PacketConn, 4)
	for i := range peers {
		_, peers[i] = backupTestRemote(t, setup, CandidateTypeRelay, backupTestRelayPriority(uint32(4-i)), CandidatePairStateSucceeded)
	}
	want := []bool{true, true, true, false}

	legacyTestOnLoop(t, setup.agent, setup.agent.maybeBackupKeepalive)
	if got := backupTestChecked(t, peers, 200*time.Millisecond); !slices.Equal(got, want) {
		t.Fatalf("checked %v, want the best three %v", got, want)
	}
	for range 3 {
		legacyTestOnLoop(t, setup.agent, setup.agent.maybeBackupKeepalive)
	}
	if got := backupTestChecked(t, peers, 100*time.Millisecond); !slices.Equal(got, make([]bool, 4)) {
		t.Fatalf("checked %v again within the interval", got)
	}

	// A better relay appears and pushes the fourth one out: it waits for the
	// budget instead of being a fourth check within the interval.
	_, betterPeer := backupTestRemote(t, setup, CandidateTypeRelay, backupTestRelayPriority(5), CandidatePairStateSucceeded)
	legacyTestOnLoop(t, setup.agent, setup.agent.maybeBackupKeepalive)
	if got := backupTestChecked(t, []net.PacketConn{betterPeer}, 100*time.Millisecond); got[0] {
		t.Fatal("a fourth check within the interval")
	}

	backupTestAge(t, setup.agent, backupKeepaliveInterval)
	legacyTestOnLoop(t, setup.agent, setup.agent.maybeBackupKeepalive)
	got := backupTestChecked(t, append([]net.PacketConn{betterPeer}, peers...), 200*time.Millisecond)
	if want := []bool{true, true, true, false, false}; !slices.Equal(got, want) {
		t.Fatalf("after the interval checked %v, want %v", got, want)
	}
}
