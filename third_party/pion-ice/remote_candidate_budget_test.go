// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

//go:build !js

package ice

// Guard tests for remote_candidate_budget.go. Like legacy_pair_test.go they
// use no upstream test helpers, so they run in this directory on their own
// (go test -run 'Legacy|RemoteCandidate' .) and next to upstream's own
// suite (scripts/test-pion-ice-patch.sh).

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/logging"
)

func budgetTestHost(t *testing.T, port int) Candidate {
	t.Helper()
	cand, err := NewCandidateHost(&CandidateHostConfig{
		Network: "udp", Address: "198.51.100.7", Port: port, Component: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	return cand
}

func budgetTestPrflx(t *testing.T, port int) Candidate {
	t.Helper()
	cand, err := NewCandidatePeerReflexive(&CandidatePeerReflexiveConfig{
		Network: "udp", Address: "198.51.100.7", Port: port, Component: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	return cand
}

// budgetTestAdd adds each candidate on the agent loop, the way every remote
// candidate path does, and returns how many were accepted.
func budgetTestAdd(t *testing.T, agent *Agent, candidates ...Candidate) int {
	t.Helper()
	accepted := 0
	legacyTestOnLoop(t, agent, func() {
		for _, cand := range candidates {
			if agent.addRemoteCandidate(cand) {
				accepted++
			}
		}
	})

	return accepted
}

// budgetTestHeld returns the remote candidates and candidate pairs the agent
// holds.
func budgetTestHeld(t *testing.T, agent *Agent) (candidates, pairs int) {
	t.Helper()
	legacyTestOnLoop(t, agent, func() {
		for _, set := range agent.remoteCandidates {
			candidates += len(set)
		}
		pairs = len(agent.checklist)
	})

	return candidates, pairs
}

// budgetTestLocal gives the agent one local candidate, so every accepted
// remote candidate also creates a pair, as on a gathering agent.
func budgetTestLocal(t *testing.T, agent *Agent) {
	t.Helper()
	local, err := NewCandidateHost(&CandidateHostConfig{
		Network: "udp", Address: "192.0.2.1", Port: 9, Component: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	legacyTestOnLoop(t, agent, func() {
		agent.localCandidates[NetworkTypeUDP4] = append(agent.localCandidates[NetworkTypeUDP4], local)
	})
}

func budgetTestHosts(t *testing.T, firstPort, count int) []Candidate {
	t.Helper()
	candidates := make([]Candidate, 0, count)
	for i := range count {
		candidates = append(candidates, budgetTestHost(t, firstPort+i))
	}

	return candidates
}

// Every remote candidate is paired and probed with STUN until a pair is
// selected, so one ICE generation holds a bounded number of them however
// many the remote signals. Repeats of held candidates are still accepted: a
// browser's renegotiation answer repeats every candidate it already trickled.
func TestRemoteCandidateBudgetCapsSignaledCandidates(t *testing.T) {
	agent := legacyTestAgent(t)
	budgetTestLocal(t, agent)
	signaled := budgetTestHosts(t, 10000, maxSignaledRemoteCandidates+50)

	if got := budgetTestAdd(t, agent, signaled...); got != maxSignaledRemoteCandidates {
		t.Fatalf("accepted %d signaled candidates, want %d", got, maxSignaledRemoteCandidates)
	}
	if candidates, pairs := budgetTestHeld(t, agent); candidates != maxSignaledRemoteCandidates ||
		pairs != maxSignaledRemoteCandidates {
		t.Fatalf("held %d remote candidates and %d pairs, want %d of each",
			candidates, pairs, maxSignaledRemoteCandidates)
	}

	// A renegotiation repeating the held candidates is not refused.
	repeat := budgetTestHosts(t, 10000, 30)
	if got := budgetTestAdd(t, agent, repeat...); got != len(repeat) {
		t.Fatalf("accepted %d of %d repeated candidates, want all", got, len(repeat))
	}
	if got := budgetTestAdd(t, agent, budgetTestHost(t, 10000+maxSignaledRemoteCandidates)); got != 0 {
		t.Fatal("a candidate refused for the budget was accepted when signaled again")
	}

	// Peer-reflexive candidates have their own allowance, so a NAT rebinding
	// still gets its candidate once the signaled budget is used up.
	prflx := make([]Candidate, 0, maxPeerReflexiveRemoteCandidates+4)
	for i := range maxPeerReflexiveRemoteCandidates + 4 {
		prflx = append(prflx, budgetTestPrflx(t, 20000+i))
	}
	if got := budgetTestAdd(t, agent, prflx...); got != maxPeerReflexiveRemoteCandidates {
		t.Fatalf("accepted %d peer-reflexive candidates, want %d", got, maxPeerReflexiveRemoteCandidates)
	}
	want := maxSignaledRemoteCandidates + maxPeerReflexiveRemoteCandidates
	if candidates, pairs := budgetTestHeld(t, agent); candidates != want || pairs != want {
		t.Fatalf("held %d remote candidates and %d pairs, want %d of each", candidates, pairs, want)
	}
}

// A signaled candidate that replaces a peer-reflexive one (RFC 8838 11.4)
// frees the peer-reflexive slot.
func TestRemoteCandidateBudgetFreesReplacedPeerReflexiveSlot(t *testing.T) {
	agent := legacyTestAgent(t)
	prflx := make([]Candidate, 0, maxPeerReflexiveRemoteCandidates)
	for i := range maxPeerReflexiveRemoteCandidates {
		prflx = append(prflx, budgetTestPrflx(t, 20000+i))
	}
	if got := budgetTestAdd(t, agent, prflx...); got != maxPeerReflexiveRemoteCandidates {
		t.Fatalf("accepted %d peer-reflexive candidates, want %d", got, maxPeerReflexiveRemoteCandidates)
	}
	if got := budgetTestAdd(t, agent, budgetTestPrflx(t, 30000)); got != 0 {
		t.Fatal("a peer-reflexive candidate past the allowance was accepted")
	}

	// The signaled candidate for the first peer-reflexive address replaces it.
	if got := budgetTestAdd(t, agent, budgetTestHost(t, 20000)); got != 1 {
		t.Fatal("the signaled candidate for a peer-reflexive address was refused")
	}
	if got := budgetTestAdd(t, agent, budgetTestPrflx(t, 30000)); got != 1 {
		t.Fatal("a peer-reflexive candidate was refused after one of the allowance was replaced")
	}
}

// The budget is per ICE generation: Restart, which starts the next one, frees
// it. The legacy pair kept across a make-before-break restart is detached
// from the candidate set, so it does not use a slot of the new generation.
func TestRemoteCandidateBudgetStartsOverOnRestart(t *testing.T) {
	agent := legacyTestAgent(t)
	pair, _ := legacyTestSelectPair(t, agent, nil)
	// The selected pair's remote candidate holds one slot.
	if got := budgetTestAdd(t, agent, budgetTestHosts(t, 10000, maxSignaledRemoteCandidates)...); got !=
		maxSignaledRemoteCandidates-1 {
		t.Fatalf("accepted %d signaled candidates next to the selected pair, want %d",
			got, maxSignaledRemoteCandidates-1)
	}

	if err := agent.Restart("", ""); err != nil {
		t.Fatal(err)
	}
	if got := agent.legacyPair.Load(); got != pair {
		t.Fatalf("legacy pair after the restart = %v, want the pair selected before it", got)
	}
	if candidates, _ := budgetTestHeld(t, agent); candidates != 0 {
		t.Fatalf("held %d remote candidates after a restart, want 0", candidates)
	}

	// The same addresses again, now for the new generation, all fit.
	if got := budgetTestAdd(t, agent, budgetTestHosts(t, 10000, maxSignaledRemoteCandidates)...); got !=
		maxSignaledRemoteCandidates {
		t.Fatalf("accepted %d signaled candidates after a restart, want %d", got, maxSignaledRemoteCandidates)
	}
	if got := budgetTestAdd(t, agent, budgetTestHost(t, 10000+maxSignaledRemoteCandidates)); got != 0 {
		t.Fatal("the new generation accepted a candidate past the budget")
	}
}

// budgetTestLog records the agent's log lines by level.
type budgetTestLog struct {
	mu    sync.Mutex
	lines map[string][]string
}

func (l *budgetTestLog) NewLogger(string) logging.LeveledLogger { return l }

func (l *budgetTestLog) record(level, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lines == nil {
		l.lines = make(map[string][]string)
	}
	l.lines[level] = append(l.lines[level], fmt.Sprintf(format, args...))
}

// count returns how many lines at level contain substr.
func (l *budgetTestLog) count(level, substr string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, line := range l.lines[level] {
		if strings.Contains(line, substr) {
			n++
		}
	}

	return n
}

func (l *budgetTestLog) Trace(msg string)                  { l.record("trace", "%s", msg) }
func (l *budgetTestLog) Tracef(format string, args ...any) { l.record("trace", format, args...) }
func (l *budgetTestLog) Debug(msg string)                  { l.record("debug", "%s", msg) }
func (l *budgetTestLog) Debugf(format string, args ...any) { l.record("debug", format, args...) }
func (l *budgetTestLog) Info(msg string)                   { l.record("info", "%s", msg) }
func (l *budgetTestLog) Infof(format string, args ...any)  { l.record("info", format, args...) }
func (l *budgetTestLog) Warn(msg string)                   { l.record("warn", "%s", msg) }
func (l *budgetTestLog) Warnf(format string, args ...any)  { l.record("warn", format, args...) }
func (l *budgetTestLog) Error(msg string)                  { l.record("error", "%s", msg) }
func (l *budgetTestLog) Errorf(format string, args ...any) { l.record("error", format, args...) }

// The remote decides how many of its candidates are refused, by the remote IP
// filter, as unparsable or for the budget: about 1,500 in one 64 KiB offer. A
// refusal is therefore logged at debug only, never once per candidate at warn.
func TestRemoteCandidateRefusalsLogOnlyAtDebug(t *testing.T) {
	_, refusedNet, err := net.ParseCIDR("203.0.113.0/24")
	if err != nil {
		t.Fatal(err)
	}
	log := &budgetTestLog{}
	agent, err := NewAgent(&AgentConfig{
		NetworkTypes:     []NetworkType{NetworkTypeUDP4},
		MulticastDNSMode: MulticastDNSModeDisabled,
		LoggerFactory:    log,
		RemoteIPFilter:   func(ip net.IP) bool { return !refusedNet.Contains(ip) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })
	budgetTestLocal(t, agent)

	const filteredCount = 50
	refused := make([]Candidate, 0, filteredCount+1)
	for i := range filteredCount {
		cand, err := NewCandidateHost(&CandidateHostConfig{
			Network: "udp", Address: "203.0.113.9", Port: 10000 + i, Component: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		refused = append(refused, cand)
	}
	// A host name the agent does not resolve has no IP for the filter.
	unparsable, err := NewCandidateHost(&CandidateHostConfig{
		Network: "udp", Address: "remote.invalid", Port: 9, Component: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	refused = append(refused, unparsable)
	if got := budgetTestAdd(t, agent, refused...); got != 0 {
		t.Fatalf("accepted %d candidates the remote IP filter refuses, want 0", got)
	}

	const overBudget = 20
	signaled := budgetTestHosts(t, 10000, maxSignaledRemoteCandidates+overBudget)
	if got := budgetTestAdd(t, agent, signaled...); got != maxSignaledRemoteCandidates {
		t.Fatalf("accepted %d signaled candidates, want %d", got, maxSignaledRemoteCandidates)
	}

	const refusal = "Ignoring remote candidate"
	for _, level := range []string{"info", "warn", "error"} {
		if got := log.count(level, refusal); got != 0 {
			t.Errorf("logged %d candidate refusals at %s, want 0", got, level)
		}
	}
	if got, want := log.count("debug", refusal), filteredCount+1+overBudget; got != want {
		t.Errorf("logged %d candidate refusals at debug, want %d", got, want)
	}
}

// Once the peer-reflexive allowance is used up, a new peer-reflexive
// candidate (a NAT that rebound the remote's port again) takes the slot of
// the one the remote has been silent on longest, if that is at least
// peerReflexiveEvictAfter and no pair on it is held. Its pairs go with it.
func TestRemoteCandidateBudgetEvictsStalePeerReflexive(t *testing.T) {
	agent := legacyTestAgent(t)
	budgetTestLocal(t, agent)
	prflx := make([]Candidate, 0, maxPeerReflexiveRemoteCandidates)
	for i := range maxPeerReflexiveRemoteCandidates {
		prflx = append(prflx, budgetTestPrflx(t, 20000+i))
	}
	if got := budgetTestAdd(t, agent, prflx...); got != maxPeerReflexiveRemoteCandidates {
		t.Fatalf("accepted %d peer-reflexive candidates, want %d", got, maxPeerReflexiveRemoteCandidates)
	}
	now := time.Now()
	for _, cand := range prflx {
		cand.(*CandidatePeerReflexive).setLastReceived(now) //nolint:forcetypeassert
	}
	if got := budgetTestAdd(t, agent, budgetTestPrflx(t, 30000)); got != 0 {
		t.Fatal("a peer-reflexive candidate took the slot of one the remote still uses")
	}

	// Two went silent long ago; the older one is selected, so the other goes.
	selected, stale := prflx[0], prflx[1]
	selected.(*CandidatePeerReflexive).setLastReceived(now.Add(-2 * peerReflexiveEvictAfter)) //nolint:forcetypeassert
	stale.(*CandidatePeerReflexive).setLastReceived(now.Add(-peerReflexiveEvictAfter))        //nolint:forcetypeassert
	legacyTestOnLoop(t, agent, func() {
		for _, pair := range agent.checklist {
			if pair.Remote == selected {
				agent.setSelectedPair(pair)
			}
		}
	})
	if got := budgetTestAdd(t, agent, budgetTestPrflx(t, 30001)); got != 1 {
		t.Fatal("a new peer-reflexive candidate was refused while a held one had been silent for the eviction time")
	}
	var staleHeld, stalePairs, selectedHeld int
	legacyTestOnLoop(t, agent, func() {
		for _, set := range agent.remoteCandidates {
			for _, cand := range set {
				switch cand {
				case stale:
					staleHeld++
				case selected:
					selectedHeld++
				}
			}
		}
		for _, pair := range agent.checklist {
			if pair.Remote == stale {
				stalePairs++
			}
		}
		for _, pair := range agent.pairsByID {
			if pair.Remote == stale {
				stalePairs++
			}
		}
	})
	if staleHeld != 0 || stalePairs != 0 {
		t.Fatalf("the silent candidate is still held (%d) with %d pairs", staleHeld, stalePairs)
	}
	if selectedHeld != 1 {
		t.Fatal("the candidate of the selected pair was dropped")
	}
	if candidates, pairs := budgetTestHeld(t, agent); candidates != maxPeerReflexiveRemoteCandidates ||
		pairs != maxPeerReflexiveRemoteCandidates {
		t.Fatalf("held %d remote candidates and %d pairs, want %d of each",
			candidates, pairs, maxPeerReflexiveRemoteCandidates)
	}
	if got := budgetTestAdd(t, agent, budgetTestPrflx(t, 30002)); got != 0 {
		t.Fatal("a second candidate was let in with no silent candidate left to drop")
	}
}

// Data from the address of a dropped peer-reflexive candidate that came back
// is credited to the candidate now held for it, not to the dropped one.
func TestRemoteCandidateBudgetDroppedCandidateLeavesSourceCache(t *testing.T) {
	agent := legacyTestAgent(t)
	pair, _ := legacyTestSelectPair(t, agent, nil)
	local := &pair.Local.(*CandidateHost).candidateBase //nolint:forcetypeassert
	dropped := budgetTestPrflx(t, 20001)
	budgetTestAdd(t, agent, dropped)
	source := dropped.addrPort()
	local.addRemoteCandidateCache(dropped, source)
	legacyTestOnLoop(t, agent, func() { agent.removeRemoteCandidate(dropped) })
	if local.validateSTUNTrafficCache(source) {
		t.Fatal("the dropped candidate is still in the local candidate's source cache")
	}

	back := budgetTestPrflx(t, 20001)
	budgetTestAdd(t, agent, back)
	if got, ok := agent.validateNonSTUNTraffic(local, source); !ok || got != back {
		t.Fatalf("data from the address credited to %v, want the candidate now held", got)
	}
}
