// SlowMeet patch — not part of upstream pion/ice. See ../README.md.

package ice

import (
	"context"
	"net/netip"
	"time"

	stunx "github.com/pion/ice/v4/internal/stun"
	"github.com/pion/stun/v4"
)

// Upstream Restart is break-before-make: it clears the selected pair and
// closes every candidate at once, so no application data can be sent or
// received until the restarted session finishes its own checks. An SFU that
// restarts ICE on purpose (SlowMeet rotates TURN/TCP relay connections every
// few seconds) turns that into a media gap of a second or more per restart.
//
// With this patch Restart detaches the selected pair and its two candidates
// instead of closing them (the "legacy pair"). The restarted session is
// otherwise untouched: new credentials, empty checklist, fresh gathering. The
// legacy pair only carries application data:
//
//   - Conn.Write uses it while no pair is selected;
//   - non-STUN packets arriving on its local candidate from its remote
//     address are still accepted;
//   - while the restarted session has selected no pair, the remote's Binding
//     requests on it, which still carry the credentials of the session it was
//     selected in, are answered with those credentials and change nothing
//     else (handleLegacyBindingRequest);
//   - any other STUN on it fails the new credentials and is ignored.
//
// The remote keeps checking its old pair. With those checks unanswered a
// browser gave the pair up about 7 s after the restart and stopped sending,
// so a restart whose new session found no path (a rotation whose fresh TURN
// connection could not be set up) took down a call that was working.
// Answered, the old pair stays usable for the browser. The answers stop when
// the restarted session selects a pair: a browser whose old pair outranks the
// new one only leaves it once its checks there fail.
//
// Once a new pair is selected the agent stops sending on the legacy pair but
// keeps receiving on it until the remote has been quiet there for
// legacyPairDrainTimeout: a browser whose old pair outranks the new one (a
// direct host pair replaced by a relay) keeps sending on the old pair until
// its own connectivity timeout, several seconds after the restart. The drain
// ends at the latest legacyPairMaxLifetime after the selection. A silent
// microphone sends one packet every 400 ms (Opus DTX), so the timeout covers
// one of them lost and the next one late.
//
// While the restarted session has selected no pair, the legacy pair is kept
// for as long as the remote is heard on it (data or checks): it is the only
// path, and the agent does not fail for a session that finds none while it is
// there. It is released once the remote has been silent on it for
// legacyPairMaxLifetime, which for a restart that follows a dead path is
// legacyPairMaxLifetime after the restart, as before. It is also released
// when a later Restart replaces it with a newer selected pair, when the agent
// fails, or when the agent closes. A Restart that comes before the previous
// one selected a pair keeps the current legacy pair and its credentials: it
// is still the only path carrying data.
//
// The patch assumes no ICE UDP/TCP mux. Restart removes the old ufrag from a
// mux before the legacy pair is retained, which leaves the legacy pair
// send-only (UDPMux) or closed (TCPMux).
const (
	legacyPairMaxLifetime  = 10 * time.Second
	legacyPairDrainTimeout = time.Second
)

// retainSelectedPairAsLegacy must run on the agent loop, before the selected
// pair is cleared and the candidates are deleted. username and localPwd are
// those of the session the selected pair belongs to (the one being replaced).
func (a *Agent) retainSelectedPairAsLegacy(username, localPwd string) {
	pair := a.getSelectedPair()
	if pair == nil {
		// Restarted again before the previous restart selected a pair: the
		// current legacy pair, if any, keeps bridging with its own
		// credentials and release schedule.
		return
	}
	a.releaseLegacyPair()

	a.detachCandidate(a.localCandidates, pair.Local)
	a.detachCandidate(a.remoteCandidates, pair.Remote)
	a.legacyPair.Store(pair)
	a.legacyUsername = username
	a.legacyLocalPwd = localPwd
	a.legacyPairDeadline = time.Now().Add(legacyPairMaxLifetime)
	a.scheduleLegacyPairRelease(legacyPairMaxLifetime)
}

// detachCandidate removes one candidate from a candidate set without closing
// it, so deleteAllCandidates leaves it running.
func (a *Agent) detachCandidate(set map[NetworkType][]Candidate, candidate Candidate) {
	networkType := candidate.NetworkType()
	candidates := set[networkType]
	for i, c := range candidates {
		if c == candidate {
			set[networkType] = append(candidates[:i:i], candidates[i+1:]...)

			return
		}
	}
}

// scheduleLegacyPairRelease (agent loop) arms the release of the current
// legacy pair, replacing any earlier schedule. It is a no-op without one.
func (a *Agent) scheduleLegacyPairRelease(after time.Duration) {
	pair := a.legacyPair.Load()
	if pair == nil {
		return
	}

	a.legacyPairTimerMu.Lock()
	defer a.legacyPairTimerMu.Unlock()
	if a.legacyPairRelease != nil {
		a.legacyPairRelease.Stop()
	}
	a.legacyPairRelease = time.AfterFunc(after, func() {
		// The timer fires off the agent loop; the release itself must not.
		_ = a.loop.Run(a.loop, func(context.Context) {
			if a.legacyPair.Load() != pair {
				return
			}
			quietFor := time.Since(pair.Remote.LastReceived())
			if a.getSelectedPair() == nil {
				// The restarted session has no path. The legacy pair stays for
				// as long as the remote uses it; the drain that follows a later
				// selection gets a full deadline of its own.
				if quietFor < legacyPairMaxLifetime {
					a.legacyPairDeadline = time.Now().Add(legacyPairMaxLifetime)
					a.scheduleLegacyPairRelease(legacyPairMaxLifetime - quietFor)

					return
				}
				a.log.Warnf("Releasing legacy pair %s, silent for %s: the restarted session selected no pair",
					pair, legacyPairMaxLifetime)
			} else if quietFor < legacyPairDrainTimeout && time.Now().Before(a.legacyPairDeadline) {
				// While draining, hold on for as long as the remote still sends
				// application data on the legacy pair (bounded by the deadline).
				a.scheduleLegacyPairRelease(legacyPairDrainTimeout - quietFor)

				return
			}
			a.releaseLegacyPair()
		})
	})
}

func (a *Agent) stopLegacyPairReleaseTimer() {
	a.legacyPairTimerMu.Lock()
	defer a.legacyPairTimerMu.Unlock()
	if a.legacyPairRelease != nil {
		a.legacyPairRelease.Stop()
		a.legacyPairRelease = nil
	}
}

// releaseLegacyPair (agent loop) closes the legacy pair's candidates.
func (a *Agent) releaseLegacyPair() {
	pair := a.legacyPair.Swap(nil)
	if pair == nil {
		return
	}
	a.stopLegacyPairReleaseTimer()
	a.legacyUsername = ""
	a.legacyLocalPwd = ""

	if err := pair.Local.close(); err != nil {
		a.log.Warnf("Failed to close legacy local candidate %s: %v", pair.Local, err)
	}
	if err := pair.Remote.close(); err != nil {
		a.log.Warnf("Failed to close legacy remote candidate %s: %v", pair.Remote, err)
	}
}

// legacyRemoteCandidate (agent loop) returns the legacy pair's remote
// candidate when a non-STUN packet arrived on the legacy local candidate from
// the legacy remote address, else nil. local is the receiving *candidateBase,
// never the concrete candidate stored in the pair, so compare with Equal.
func (a *Agent) legacyRemoteCandidate(local Candidate, remote netip.AddrPort) Candidate {
	pair := a.legacyPair.Load()
	if pair == nil || !pair.Local.Equal(local) || !addrPortEqual(pair.Remote.addrPort(), remote) {
		return nil
	}

	return pair.Remote
}

// handleLegacyBindingRequest (agent loop) answers a Binding request the
// remote sent on the legacy pair with the credentials of the session the pair
// was selected in, and reports whether msg was such a request. The remote is
// only told that the path still works: no pair is created, nominated or
// selected, and the roles are not looked at. Once the restarted session has
// selected a pair the legacy pair is on its way out and nothing is answered.
// That request, and one with any other username, is left to the restarted
// session, which refuses it as before.
func (a *Agent) handleLegacyBindingRequest(msg *stun.Message, local Candidate, remote netip.AddrPort) bool {
	if msg.Type.Class != stun.ClassRequest || a.getSelectedPair() != nil {
		return false
	}
	pair := a.legacyPair.Load()
	if pair == nil || !pair.Local.Equal(local) || !addrPortEqual(pair.Remote.addrPort(), remote) {
		return false
	}
	if stunx.AssertUsername(msg, a.legacyUsername) != nil {
		return false
	}
	if err := stun.MessageIntegrity([]byte(a.legacyLocalPwd)).Check(msg); err != nil {
		a.log.Warnf("Discard legacy pair request with broken integrity from (%s), %v", remote, err)

		return true
	}

	out, err := stun.Build(msg, stun.BindingSuccess,
		&stun.XORMappedAddress{IP: remote.Addr().Unmap().AsSlice(), Port: int(remote.Port())},
		stun.NewShortTermIntegrity(a.legacyLocalPwd),
		stun.Fingerprint)
	if err != nil {
		a.log.Warnf("Failed to build the legacy pair binding success: %v", err)

		return true
	}
	a.sendSTUN(out, pair.Local, pair.Remote)
	pair.Remote.seen(false)

	return true
}
