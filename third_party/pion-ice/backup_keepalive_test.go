// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build !js

package ice

// Guard tests for backup_keepalive.go, on the setup of
// nomination_follow_test.go (direct pair selected, relay pair succeeded).

import (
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
	legacyTestOnLoop(t, setup.agent, func() {
		setup.agent.backupKeepalive.lastAt = time.Now().Add(-backupKeepaliveInterval - time.Millisecond)
		setup.agent.maybeBackupKeepalive()
	})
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
