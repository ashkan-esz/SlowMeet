# Patched third-party code

## `pion-ice/` — github.com/pion/ice/v4 v4.4.7, with one patch

`go.mod` replaces `github.com/pion/ice/v4` with this directory. It is the
upstream v4.4.7 source (non-test Go files, `go.mod`, `go.sum`, `LICENSE`)
plus `pion-ice.patch`, which makes two changes (make-before-break restarts
and a remote candidate budget, below) and adds their guard tests in
`legacy_pair_test.go` and `remote_candidate_budget_test.go`.

### Make-before-break restarts: why

Upstream `Agent.Restart` is break-before-make: it clears the selected pair and
closes every candidate at once, so no media can be sent or received until the
restarted ICE session has finished its own connectivity checks. SlowMeet
restarts ICE on purpose: the rotating TURN connection methods do it every
`TURN_TCP_ROTATE_SECONDS`, and a connection-method change does it once. With
upstream pion that was a 1-2 second audio and video freeze per restart.

The patch keeps the previously selected pair alive as a "legacy pair" that
only carries application data until the restarted session selects a new pair
(and then until the remote stops sending on it). See the comment at the top of
`pion-ice/legacy_pair.go`. No exported API changes.

A restart issued before the previous one selected a pair keeps the current
legacy pair. The legacy pair is released when the agent fails or closes; a
legacy relay candidate is then closed in full, so its TURN client goes too.

### Make-before-break limits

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

### Remote candidate budget

Upstream accepts every remote candidate that passes the IP filter and is not
an exact duplicate, pairs it with every local candidate and sends Binding
Requests on every pair until one is selected, which the remote can put off
for as long as it likes. One participant could therefore aim STUN traffic
from the media port at as many addresses as fit in its offers (about 1,500
`a=candidate` lines in a 64 KiB signaling message, again for each offer that
names new ones), its trickled candidates, resolved mDNS names and
peer-reflexive sources.

The patch bounds the remote candidates the agent holds in one ICE generation
to 100 signaled (host, srflx, relay) and 16 peer-reflexive ones, counted after
the IP filter and the duplicate check, so the candidates a renegotiation
repeats take no new slot. The count is the candidate set itself, so it starts
over on `Restart` (and on failure or close); the make-before-break legacy
pair is detached from the set first and is not charged to the new
generation. Past the budget a candidate is dropped (logged at debug only).
See the comment at the top of `pion-ice/remote_candidate_budget.go`. The
SlowMeet hub keeps its own trickle limit only to tell the client early.

For the same reason the patch also logs upstream's other two refusals in
`shouldAcceptRemoteCandidate` (a candidate the remote IP filter refuses, and
one with an address the filter cannot read, such as an unresolved host name)
at debug instead of warn: the remote decides how many there are, and at warn
one offer full of link-local or multicast addresses was about 1,500 lines.

### What guards the patch

- `pion-ice/legacy_pair_test.go` (part of the patch) covers a restart during a
  restart, inbound data on the legacy pair before any was cached, and the
  release on close and on failure. `make test-pion-ice-patch` runs it together
  with upstream's own test suite, taken from the Go module cache, against the
  patched tree (about two minutes with the race detector).
- `pion-ice/remote_candidate_budget_test.go` (part of the patch) covers the
  signaled and peer-reflexive limits, repeated candidates, the fresh
  budget after a restart that keeps a legacy pair, and that refused remote
  candidates are logged at debug only. `make test` runs both
  guard files (`-run 'Legacy|RemoteCandidate'`).
- `internal/webrtc/remote_candidate_budget_test.go` drives the budget through
  pion/webrtc: candidates inside offers and trickled after them, a
  browser-initiated restart, and same-ufrag renegotiations.
- `internal/webrtc/restart_continuity_test.go` fails with upstream behaviour
  (the stream goes silent for the whole restart) and passes with the patch.
- `make test-relay-rotation-e2e` asserts no audio or video pause across
  rotations and across a direct-to-relay switch in Chromium.

### Related setting

`internal/webrtc/ice_acceptance.go` shortens pion's acceptance waits. After
the SFU offers an ICE restart its agent usually becomes the controlling one (a
role conflict pion/webrtc does not avoid), and the default 2 s relay wait then
kept every rotation on the legacy pair for over 2 s.

### Upgrading pion/ice

1. Replace the contents of `pion-ice/` with the new upstream version's
   non-test Go files, `go.mod`, `go.sum`, and `LICENSE`.
2. From `third_party/`, run `patch -p1 -d pion-ice < pion-ice.patch` and
   resolve any rejects (the loop teardown in `NewAgent`,
   `updateConnectionState`, `Restart`, `setSelectedPair`,
   `validateNonSTUNTraffic`, `addRemoteCandidate`,
   `shouldAcceptRemoteCandidate` in `agent.go`; `Conn.Write`
   in `transport.go`; `legacy_pair.go`, `legacy_pair_test.go`,
   `remote_candidate_budget.go` and `remote_candidate_budget_test.go` are new
   files).
3. Regenerate `pion-ice.patch` from a pristine copy
   (`diff -ruN a b > pion-ice.patch`), update the version in the heading
   above (`make test-pion-ice-patch` reads it), then run
   `go mod download github.com/pion/ice/v4@<version>`,
   `make test-pion-ice-patch`, `go test ./internal/webrtc/` and
   `make test-relay-rotation-e2e`.

If upstream gains make-before-break restarts and a remote candidate limit,
drop the replace and this directory, and keep the `internal/webrtc` tests.
