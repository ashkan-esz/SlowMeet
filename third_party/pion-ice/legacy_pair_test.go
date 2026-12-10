// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build !js

package ice

// Guard tests for legacy_pair.go. They use no upstream test helpers, so they
// run in this directory on their own (go test -run Legacy .) and next to
// upstream's own suite (scripts/test-pion-ice-patch.sh).

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func legacyTestAgent(t *testing.T) *Agent {
	t.Helper()
	agent, err := NewAgent(&AgentConfig{
		NetworkTypes:     []NetworkType{NetworkTypeUDP4},
		MulticastDNSMode: MulticastDNSModeDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })

	return agent
}

func legacyTestOnLoop(t *testing.T, agent *Agent, fn func()) {
	t.Helper()
	if err := agent.loop.Run(agent.loop, func(context.Context) { fn() }); err != nil {
		t.Fatal(err)
	}
}

// legacyTestSelectPair starts a local candidate (relay-typed when onClose is
// set, host otherwise) on a real UDP socket, pairs it with a remote host
// candidate whose socket is returned, and selects the pair, as a connected
// agent would have before a Restart.
func legacyTestSelectPair(t *testing.T, agent *Agent, onClose func() error) (*CandidatePair, net.PacketConn) {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port //nolint:forcetypeassert

	var local Candidate
	if onClose != nil {
		local, err = NewCandidateRelay(&CandidateRelayConfig{
			Network: "udp", Address: "127.0.0.1", Port: port, Component: 1,
			RelAddr: "127.0.0.1", RelPort: port, OnClose: onClose,
		})
	} else {
		local, err = NewCandidateHost(&CandidateHostConfig{
			Network: "udp", Address: "127.0.0.1", Port: port, Component: 1,
		})
	}
	if err != nil {
		t.Fatal(err)
	}

	peer, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = peer.Close() })
	remote, err := NewCandidateHost(&CandidateHostConfig{
		Network: "udp", Address: "127.0.0.1", Port: peer.LocalAddr().(*net.UDPAddr).Port, //nolint:forcetypeassert
		Component: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	var pair *CandidatePair
	legacyTestOnLoop(t, agent, func() {
		initialized := make(chan struct{})
		close(initialized)
		local.start(agent, conn, initialized)
		agent.localCandidates[NetworkTypeUDP4] = append(agent.localCandidates[NetworkTypeUDP4], local)
		agent.remoteCandidates[NetworkTypeUDP4] = append(agent.remoteCandidates[NetworkTypeUDP4], remote)
		pair = agent.addPair(local, remote)
		pair.state = CandidatePairStateSucceeded
		agent.setSelectedPair(pair)
	})

	return pair, peer
}

func legacyTestReadFrom(t *testing.T, peer net.PacketConn) []byte {
	t.Helper()
	buf := make([]byte, 1500)
	_ = peer.SetReadDeadline(time.Now().Add(time.Second))
	n, _, err := peer.ReadFrom(buf)
	if err != nil {
		t.Fatalf("peer did not receive on the legacy pair: %v", err)
	}

	return buf[:n]
}

// A Restart that comes before the previous restart selected a pair must keep
// the legacy pair: it is still the only path carrying data.
func TestLegacyPairSurvivesRestartBeforeSelection(t *testing.T) {
	agent := legacyTestAgent(t)
	pair, peer := legacyTestSelectPair(t, agent, nil)

	for range 2 {
		if err := agent.Restart("", ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := agent.legacyPair.Load(); got != pair {
		t.Fatalf("legacy pair after the second restart = %v, want the pair selected before the first", got)
	}

	conn := &Conn{agent: agent}
	if _, err := conn.Write([]byte{0x80, 1, 2, 3}); err != nil {
		t.Fatalf("Conn.Write during the second restart: %v", err)
	}
	if got := legacyTestReadFrom(t, peer); len(got) != 4 {
		t.Fatalf("peer got %d bytes, want 4", len(got))
	}
}

// Non-STUN data from the legacy remote must be accepted even when it is the
// first packet seen from that address (no remote-candidate cache entry yet).
// validateNonSTUNTraffic receives the *candidateBase, not the concrete
// candidate stored in the pair.
func TestLegacyPairAcceptsDataWithColdCache(t *testing.T) {
	agent := legacyTestAgent(t)
	pair, peer := legacyTestSelectPair(t, agent, nil)
	if err := agent.Restart("", ""); err != nil {
		t.Fatal(err)
	}

	host := pair.Local.(*CandidateHost) //nolint:forcetypeassert
	legacyTestOnLoop(t, agent, func() {
		if got := agent.legacyRemoteCandidate(&host.candidateBase, pair.Remote.addrPort()); got != pair.Remote {
			t.Errorf("legacyRemoteCandidate(receiving base) = %v, want the legacy remote", got)
		}
		if got := agent.legacyRemoteCandidate(&host.candidateBase, netip.MustParseAddrPort("127.0.0.1:9")); got != nil {
			t.Errorf("legacyRemoteCandidate(other address) = %v, want nil", got)
		}
	})

	localAddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: pair.Local.Port()}
	if _, err := peer.WriteTo([]byte{0x80, 9, 9, 9}, localAddr); err != nil {
		t.Fatal(err)
	}
	conn := &Conn{agent: agent}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 1500)
	n, err := conn.Read(buf)
	if err != nil || n != 4 {
		t.Fatalf("Conn.Read on the legacy pair = %d, %v; want 4 bytes", n, err)
	}
}

// Closing the agent while it holds a legacy relay pair must run the relay's
// full close (its OnClose releases the TURN client and control socket).
func TestLegacyRelayPairClosedWithAgent(t *testing.T) {
	agent := legacyTestAgent(t)
	var onCloseCalls atomic.Int32
	legacyTestSelectPair(t, agent, func() error {
		onCloseCalls.Add(1)

		return nil
	})
	if err := agent.Restart("", ""); err != nil {
		t.Fatal(err)
	}
	if agent.legacyPair.Load() == nil {
		t.Fatal("no legacy pair after restart")
	}
	if err := agent.Close(); err != nil {
		t.Fatal(err)
	}
	if got := onCloseCalls.Load(); got != 1 {
		t.Fatalf("relay OnClose ran %d times after agent close, want 1", got)
	}
	if agent.legacyPair.Load() != nil {
		t.Fatal("legacy pair still held after agent close")
	}
}

// Failed means no path: the legacy pair goes with the other candidates.
func TestLegacyPairReleasedOnFailed(t *testing.T) {
	agent := legacyTestAgent(t)
	var onCloseCalls atomic.Int32
	legacyTestSelectPair(t, agent, func() error {
		onCloseCalls.Add(1)

		return nil
	})
	if err := agent.Restart("", ""); err != nil {
		t.Fatal(err)
	}
	legacyTestOnLoop(t, agent, func() { agent.updateConnectionState(ConnectionStateFailed) })
	if agent.legacyPair.Load() != nil {
		t.Fatal("legacy pair still held after the agent failed")
	}
	if got := onCloseCalls.Load(); got != 1 {
		t.Fatalf("relay OnClose ran %d times after failure, want 1", got)
	}
}

// Once the restarted session selects a pair, the legacy pair is kept while the
// remote still sends on it and released about legacyPairDrainTimeout after it
// stops (not at legacyPairMaxLifetime).
func TestLegacyPairDrainsAfterRemoteStops(t *testing.T) {
	agent := legacyTestAgent(t)
	// A relay pair, so the release is observable through its OnClose: the
	// pointer swap alone would pass while the candidates stay open.
	var onCloseCalls atomic.Int32
	pair, peer := legacyTestSelectPair(t, agent, func() error {
		onCloseCalls.Add(1)

		return nil
	})
	if err := agent.Restart("", ""); err != nil {
		t.Fatal(err)
	}
	localAddr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: pair.Local.Port()}
	send := func() { _, _ = peer.WriteTo([]byte{0x80, 1, 2, 3}, localAddr) }
	send()
	time.Sleep(20 * time.Millisecond)

	legacyTestSelectPair(t, agent, nil) // the restarted session selects a pair
	stopAt := time.Now().Add(700 * time.Millisecond)
	for time.Now().Before(stopAt) {
		send()
		time.Sleep(20 * time.Millisecond)
	}
	if agent.legacyPair.Load() != pair {
		t.Fatal("legacy pair released while the remote was still sending on it")
	}
	for (agent.legacyPair.Load() != nil || onCloseCalls.Load() == 0) && time.Since(stopAt) < 3*time.Second {
		time.Sleep(5 * time.Millisecond)
	}
	// Wide bounds: the regression this guards is a release at 10 s.
	if waited := time.Since(stopAt); waited < 300*time.Millisecond || waited > 2*time.Second {
		t.Fatalf("legacy pair released %v after the remote stopped, want about %v", waited, legacyPairDrainTimeout)
	}
	if got := onCloseCalls.Load(); got != 1 {
		t.Fatalf("legacy relay OnClose ran %d times after release, want 1: its candidates were not closed", got)
	}
}

// Writes, restarts, release timers and Close running at once (run with -race).
func TestLegacyPairConcurrentRestartWriteClose(t *testing.T) {
	for iteration := range 20 {
		agent := legacyTestAgent(t)
		legacyTestSelectPair(t, agent, func() error { return nil })
		conn := &Conn{agent: agent}
		stop := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				_, _ = conn.Write([]byte{0x80, 0, 0, 0})
			}
		}()
		go func() {
			defer wg.Done()
			for range 5 {
				_ = agent.Restart("", "")
				_ = agent.loop.Run(agent.loop, func(context.Context) {
					agent.scheduleLegacyPairRelease(time.Millisecond)
				})
				time.Sleep(time.Millisecond)
			}
		}()
		time.Sleep(time.Duration(iteration%5) * time.Millisecond)
		_ = agent.Close()
		close(stop)
		wg.Wait()
	}
}
