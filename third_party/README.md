# Patched third-party code

## `pion-ice/` — github.com/pion/ice/v4 v4.4.7, with one patch

`go.mod` replaces `github.com/pion/ice/v4` with this directory. It is the
upstream v4.4.7 source (non-test Go files, `go.mod`, `go.sum`, `LICENSE`)
plus `pion-ice.patch`, which makes three changes and adds their guard tests
(`legacy_pair_test.go`, `nomination_follow_test.go`,
`nomination_follow_wire_test.go`, `controlling_failover_test.go`). No
exported API changes.

### 1. Make-before-break restarts (`legacy_pair.go`)

Upstream `Agent.Restart` is break-before-make: it clears the selected pair and
closes every candidate at once, so no media can be sent or received until the
restarted ICE session has finished its own connectivity checks. SlowMeet
restarts ICE on purpose: the rotating TURN connection methods do it every
`TURN_TCP_ROTATE_SECONDS`, and a connection-method change does it once. With
upstream pion that was a 1-2 second audio and video freeze per restart.

The patch keeps the previously selected pair alive as a "legacy pair" that
only carries application data until the restarted session selects a new pair
(and then until the remote stops sending on it). See the comment at the top of
`pion-ice/legacy_pair.go`.

A restart issued before the previous one selected a pair keeps the current
legacy pair. The legacy pair is released when the agent fails or closes; a
legacy relay candidate is then closed in full, so its TURN client goes too.

### 2. Following the browser's nomination (`nomination_follow.go`)

A controlled agent upstream only follows a nomination of a higher-priority
pair. When a direct path died, Chrome moved to its relay pair and nominated
it, and pion kept sending the downlink on the dead direct pair until it failed
30 s later; Chrome, receiving on the relay, stayed "connected" and never asked
for a restart. The patch switches only to a pair that answered pion's own
check recently (consent, RFC 7675), sending a check first when it has not:

- a lower-priority nominated pair is followed once the selected pair has
  stopped answering pion's keepalives (its last answer older than two
  intervals, 4 s: one unanswered keepalive plus jitter). A nomination that
  arrives while the selected pair still answers is remembered and checked
  again when that consent runs out, so the switch does not wait for the
  browser's next check on the pair;
- a higher-priority nominated pair is followed once it answers, so the
  browser's repeated nomination of a dead direct pair does not pull the
  selection back onto it;
- the deferred decision is one-shot: a late keepalive answer on the pair just
  left does not select it again without a new nomination.

Lite agents and agents without keepalives keep the upstream rule.

This applies while the SFU's agent is controlled, which it is from the
browser's first offer until the first ICE restart the SFU offers (for every
call that never restarts, such as a direct call on "Automatic"). See the next
section for after that.

### 3. Failover while controlling (`controlling_failover.go`)

pion/webrtc picks the ICE role once: answering the browser's first offer, the
SFU is controlled, and it stays so when it later offers an ICE restart.
Chrome answers that restart as controlled (the restart's offerer controls),
and its checks then carry an ICE-CONTROLLED tiebreaker of 0, so the role
conflict always makes the SFU controlling, for the rest of the call. Lowering
pion's tiebreaker cannot change that (measured in `make
test-relay-rotation-e2e`: every participant's SFU agent switched to
controlling at its first rotation). The conflict is logged at Debug with both
tiebreakers.

A controlling agent upstream never leaves its selected pair: without
renomination nothing moves it, and the controlled browser cannot. The patch
moves it when the selected pair has stopped answering pion's keepalives
(the same consent window as change 2) to the highest-priority other pair the
browser still uses (a check or data from it within that window):

- the selected pair gets one more check of its own and counts as dead only if
  that check goes unanswered for a grace period (three of its RTTs, at least
  a check interval, at most 1 s), so after a stall of the whole link (a
  Wi-Fi roam) the recovered pair stays selected;
- the other pair must answer too: pion nominates it with a USE-CANDIDATE
  check and switches on the response. A pair checked for a whole consent
  window without answering is passed over for one window, so the next one
  gets its turn. These checks go out at most once per check interval;
- a failover to a lower-priority pair is undone: pion checks the pair it
  left once per keepalive and moves back once that pair has answered every
  check for two consent windows (8 s), so a path that came back, or whose
  keepalive answers were only lost for a moment, is used again without
  flapping on one that answers intermittently.

Measured against a fake browser on real sockets at pion's default 2 s
keepalive, the downlink is on the relay 2-4 s after the direct path dies,
instead of staying on the dead path until the agent fails 30 s later. Not
yet measured with a real browser: the failover needs the browser to keep
checking or sending on another pair. libwebrtc (Chrome, Edge, Safari) checks
its backup connections, but may drop one that has received nothing for a
while; Firefox probably does not check them. Where there is no such evidence
the patch does nothing and the browser's recovery restart takes over, as
before. A controlling SFU also nominates after pion's acceptance waits,
shortened in `internal/webrtc/ice_acceptance.go`.

### Limits

- **No ICE mux.** `Restart` removes the old ufrag from a UDP/TCP mux before
  the legacy pair is retained, so with `SettingEngine.SetICEUDPMux` the legacy
  pair becomes send-only and with `SetICETCPMux` it is closed. SlowMeet sets
  neither. Adopting a mux needs the old ufrag's removal moved to
  `releaseLegacyPair`, plus a mux variant of the guard tests.
- **Ports.** Without a mux each restart holds the legacy pair's UDP port until
  the legacy pair is released (from 500 ms after the new pair is selected, at
  most 10 s after the restart), so a participant on a rotating method can use
  two ports from `ICE_UDP_PORT_MIN`-`ICE_UDP_PORT_MAX` at once. Size the range
  for that.

### What guards it

- `pion-ice/legacy_pair_test.go`, `pion-ice/nomination_follow_test.go`,
  `pion-ice/nomination_follow_wire_test.go` and
  `pion-ice/controlling_failover_test.go` (part of the patch) cover a
  restart during a restart, inbound data on the legacy pair before any was
  cached, the drain, the release on close and on failure, the controlling
  failover (consent needed on both sides, the selected pair's grace period, a
  recovered whole-link stall, failback after the hold time, passing over a
  pair that does not answer, rate of checks, no flapping, media-only,
  single-check and peer-reflexive triggers, Restart during a check), and
  following,
  verifying, remembering and not flapping between nominations, the last
  against a fake browser on real sockets whose paths are cut. `make test`
  runs them. `make
  test-pion-ice-patch` runs them together with upstream's own test suite,
  taken from the Go module cache, against the patched tree (about two minutes
  with the race detector).
- `internal/webrtc/restart_continuity_test.go` fails with upstream behaviour
  (the stream goes silent for the whole restart) and passes with the patch.
- `make test-relay-rotation-e2e` asserts no audio or video pause across
  rotations and across a direct-to-relay switch in Chromium.

### Upgrading pion/ice

1. Replace the contents of `pion-ice/` with the new upstream version's
   non-test Go files, `go.mod`, `go.sum`, and `LICENSE`.
2. From `third_party/`, run `patch -p1 -d pion-ice < pion-ice.patch` and
   resolve any rejects (the `Agent` fields and the loop teardown in
   `NewAgent`, `updateConnectionState`, `handleRoleConflict`'s log line,
   `Restart`, `setSelectedPair`, `validateNonSTUNTraffic` in `agent.go`; the
   controlled selector's `shouldSwitchSelectedPair` and
   `HandleSuccessResponse`, and the controlling selector's
   `ContactCandidates`, `HandleBindingRequest` and `HandleSuccessResponse` in
   `selection.go`; `Conn.Write` in `transport.go`; `legacy_pair.go`,
   `nomination_follow.go`, `controlling_failover.go` and their tests are new
   files).
3. Regenerate `pion-ice.patch` from a pristine copy
   (`diff -ruN a b > pion-ice.patch`), update the version in the heading
   above (`make test-pion-ice-patch` reads it), then run
   `go mod download github.com/pion/ice/v4@<version>`,
   `make test-pion-ice-patch`, `go test ./internal/webrtc/` and
   `make test-relay-rotation-e2e`.

If upstream gains make-before-break restarts, consent-based nomination
following or failover while controlling, drop the matching part of the patch
and keep its tests.
