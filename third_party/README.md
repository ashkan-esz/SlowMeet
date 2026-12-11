# Patched third-party code

## `pion-ice/` — github.com/pion/ice/v4 v4.4.7, with one patch

`go.mod` replaces `github.com/pion/ice/v4` with this directory. It is the
upstream v4.4.7 source (non-test Go files, `go.mod`, `go.sum`, `LICENSE`)
plus `pion-ice.patch`, which makes seven changes and adds their guard tests
(`legacy_pair_test.go`, `nomination_follow_test.go`,
`nomination_follow_wire_test.go`, `controlling_failover_test.go`,
`remote_candidate_budget_test.go`, `duplicate_local_address_test.go`,
`backup_keepalive_test.go`, `raw_udp_linux_test.go`). No exported API changes.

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

This applies while the SFU's agent is controlled: from the browser's first
offer, and after an SFU-offered restart in the calls where the browser takes
control (next section). Measured with real Chromium (`make
test-controlling-failover-e2e`): with the direct UDP path cut, the downlink
was on the relay 6.2 s later and the uplink 3.8 s later, with no ICE restart
from the app.

### 3. Failover while controlling (`controlling_failover.go`)

pion/webrtc picks the ICE role once: answering the browser's first offer, the
SFU is controlled, and it stays so when it later offers an ICE restart.
Chrome answers that restart as controlled (the restart's offerer controls),
so both are controlled and the role conflict is settled by the tiebreakers.
In the e2e runs Chrome's checks carried a tiebreaker of 0 on relay-only calls
(`make test-relay-rotation-e2e`: every SFU agent became controlling at its
first rotation) and a random 64-bit one on direct calls (a coin flip per
participant; also seen when a participant joins a meeting already in
progress). So after an SFU-offered restart the SFU is controlling on relay
calls and in about half of the direct ones, for the rest of the call. The
conflict is logged at Debug with both tiebreakers.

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

Measured with real Chromium (`make test-controlling-failover-e2e`, direct
UDP path cut): the downlink and uplink were on the relay 2.5-3.5 s later,
with no ICE restart from the app, instead of staying on the dead path until
the agent fails 30 s later. The failover needs the browser to still have a
connection on another pair; change 6 keeps it. Where there is none (Firefox
probably does not check its backup connections) the patch does nothing and
the browser's recovery restart takes over, as before. A controlling SFU also
nominates after pion's acceptance waits, shortened in
`internal/webrtc/ice_acceptance.go`: pion's default 2 s relay acceptance wait
used to keep every rotation on the legacy pair for over 2 s.

### 4. Remote candidate budget (`remote_candidate_budget.go`)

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

### 5. One socket per local address (`net.go`)

Upstream's `localInterfaces` (`net.go`) lists every (interface, address) pair
that passes the filters, and gathering opens a socket and a candidate for
each. Behind 1:1 NAT SlowMeet's IP filter keeps only the routed address
(`internal/webrtc/peer.go` `hostGatherFilter`), but a host where two
interfaces carry it (a VPN tunnel reusing a container bridge's `172.19.0.1`)
still got two host sockets on the same address: a wasted port of the ICE
range on every gathering (each peer, each restart) and a duplicate candidate
for the browser to check.

The patch lists an address once, for the first interface that carries it;
every interface with an admitted address stays in the interface list, so
mDNS still joins on each. A link-local IPv6 address is zoned by its
interface, so the same one on two interfaces is two addresses and both stay.
The change is in the address list only, so srflx and relay gathering with a
filter, the network monitor and `NewMultiUDPMuxFromPort` see the same
de-duplicated list. Restarts are unaffected: the legacy pair is detached from
the candidate set before the restarted session gathers afresh.

### 6. Keeping the browser's backup path alive (`backup_keepalive.go`)

Upstream sends keepalives only on the selected pair. Chromium drops a
candidate pair it has received nothing on (about 10 s after creating it if
it never received anything, 30 s after the last receipt otherwise), so half
a minute into a call on the direct path its relay connection was gone,
although its TURN allocation was still there. When the direct path then died
there was nothing for changes 2 and 3 to switch to: the e2e test measured
11-17 s until the app's recovery restart. The patch sends one plain check (no
USE-CANDIDATE) every 10 s on the highest-priority pair on the other kind of
path than the selected one (relayed while on a direct pair, direct while on a
relay), and at once when such a pair first appears. The browser's
connection keeps receiving, so it is kept and its TURN permission stays
refreshed, and the answer keeps the pair's consent fresh. One STUN check per
10 s per participant; lite agents send none.

### 7. UDP sends and receives outside the scheduler's bookkeeping (`raw_udp_linux.go`)

Upstream reads and writes a candidate's socket through `net.UDPConn`, whose
`sendto` and `recvmsg` go through `syscall.Syscall6`. That marks the Go
processor as "in a system call" around each one. The first such call after
the process was idle wakes the runtime's monitor thread (sysmon), which then
polls every 20 microseconds until the process is idle again and hands the
processor to another thread when a call outlasts one poll. A media server is
idle between packets, so this happens for every burst of packets.

Measured on a one-vCPU KVM VPS with a five-person call (all cameras and
microphones on, about 2,000 datagrams a second,
`docs/vps-cpu-investigation-measurements.md`): the monitor thread woke about
1,900 times a second and used 5-6% of the CPU itself, the work moved between
three or four threads, and the host counted about 5,000 context switches a
second.

On Linux (amd64 and arm64) the patch makes the same two system calls with
`syscall.RawSyscall6`, inside `syscall.RawConn`'s `Read` and `Write`. The
sockets are non-blocking, so the calls return at once; waiting for the socket
is still done by the runtime's poller, with the same deadlines and the same
lock between writers. Nothing on the wire changes: same calls, same
arguments, same control data (ECN), same errors. The monitor thread then woke
about 250 times a second, one or two threads did the work, and context
switches fell to about 1,850 a second. In three interleaved pairs of
150-second calls the process used 36.2%, 39.1% and 34.7% of the vCPU with the
patch against 37.6%, 41.1% and 45.1% without (that host's steal time moved
between 20% and 32% during the runs, so the single figures are noisy), and
the container's CPU quota throttled it about half as often. On one pinned
laptop core, without a hypervisor, the same call took 3.6% with upstream's
calls and 2.9% with the patch.

`MEDIA_RAW_SYSCALLS=0` (also `false` or `off`) in the environment turns the
path off: reads and writes then go through `net.UDPConn` as upstream's do.
Other platforms, zoned IPv6 destinations and empty datagrams always do.
SlowMeet's own `internal/rawsock` does the same for the built-in TURN
relay's sockets and reads the same variable; without it a relayed
participant's packets pass three of the relay's sockets on `net`'s calls and
the monitor thread is woken as before.

### What guards the patch

- `pion-ice/legacy_pair_test.go`, `pion-ice/nomination_follow_test.go`,
  `pion-ice/nomination_follow_wire_test.go`,
  `pion-ice/controlling_failover_test.go` and
  `pion-ice/backup_keepalive_test.go` (part of the patch) cover the backup
  keepalive (pair choice, rate, no nomination, a pair that appears later), a
  restart during a restart, inbound data on the legacy pair before any was
  cached, the drain, the release on close and on failure, the controlling
  failover (consent needed on both sides, the selected pair's grace period, a
  recovered whole-link stall, failback after the hold time, passing over a
  pair that does not answer, rate of checks, no flapping, media-only,
  single-check and peer-reflexive triggers, Restart during a check), and
  following, verifying, remembering and not flapping between nominations, the
  last against a fake browser on real sockets whose paths are cut.
- `pion-ice/remote_candidate_budget_test.go` (part of the patch) covers the
  signaled and peer-reflexive limits, repeated candidates, the fresh
  budget after a restart that keeps a legacy pair, and that refused remote
  candidates are logged at debug only.
- `pion-ice/duplicate_local_address_test.go` (part of the patch) covers an
  IPv4 and a global IPv6 address on two interfaces, link-local IPv6 on both,
  the interface list, and that gathering opens one host candidate on a shared
  address.
- `pion-ice/raw_udp_linux_test.go` (part of the patch) holds the raw sends
  and receives to what `net.UDPConn` gives: the same bytes and source address
  in every pairing of raw and plain senders and readers on IPv4, IPv6 and
  dual-stack sockets, the ECN mark, truncation, `net.ErrClosed` for a waiting
  and a later call on a closed socket, read deadlines, the same errors for
  destinations and sizes the socket refuses, concurrent senders, no
  allocation per datagram, and the off switch.
- `make test` runs all eight guard files (`-run
  'Legacy|RemoteCandidate|DuplicateLocalAddress|FollowNomination|ControllingFailover|BackupKeepalive|RawUDP'`).
  `make test-pion-ice-patch` runs them together with upstream's own test
  suite, taken from the Go module cache, against the patched tree (about two
  minutes with the race detector).
- `internal/webrtc/peer_test.go`
  `TestNewPeerBehindNATGathersOnlyOnTheRoutedAddress` expects exactly one
  host candidate behind 1:1 NAT.
- `internal/webrtc/remote_candidate_budget_test.go` drives the budget through
  pion/webrtc: candidates inside offers and trickled after them, a
  browser-initiated restart, and same-ufrag renegotiations.
- `internal/webrtc/restart_continuity_test.go` fails with upstream behaviour
  (the stream goes silent for the whole restart) and passes with the patch.
- `make test-relay-rotation-e2e` asserts no audio or video pause across
  rotations and across a direct-to-relay switch in Chromium.
- `make test-controlling-failover-e2e` gives two Chromium participants an
  SFU-offered restart each, then drops all UDP of each one's direct path in a
  private network namespace, and asserts the SFU moves the downlink to the
  relay by itself (changes 2 and 3, whichever role the tiebreakers gave it,
  with change 6 keeping the relay connection) before the app restarts ICE.
  `FAILOVER_E2E_WAIT_SECONDS=60` cuts the first path a minute after the
  restarts. Chromium in the namespace sometimes gathers no relay candidate
  for a peer at all (no TCP or relay phase, no error, same configuration as
  the other peer); such a participant is reported as skipped.

### Upgrading pion/ice

1. Replace the contents of `pion-ice/` with the new upstream version's
   non-test Go files, `go.mod`, `go.sum`, and `LICENSE`.
2. From `third_party/`, run `patch -p1 -d pion-ice < pion-ice.patch` and
   resolve any rejects (the `Agent` fields and the loop teardown in
   `NewAgent`, `updateConnectionState`, `handleRoleConflict`'s log line,
   `Restart`, `setSelectedPair`, `validateNonSTUNTraffic`,
   `addRemoteCandidate`, `shouldAcceptRemoteCandidate` in `agent.go`; the
   controlled selector's `shouldSwitchSelectedPair` and
   `HandleSuccessResponse`, and the controlling selector's
   `ContactCandidates`, `HandleBindingRequest` and `HandleSuccessResponse`,
   and the controlled selector's `ContactCandidates`, in `selection.go`;
   `Conn.Write` in `transport.go`; `localInterfaces` in `net.go`;
   `udpAddrPortReaderWriter` and `asAddrPortReaderWriter` in `addr.go`; the
   read in `newECNPacketReader` in `ecn_unix.go`;
   `legacy_pair.go`, `nomination_follow.go`, `controlling_failover.go`,
   `remote_candidate_budget.go`, `backup_keepalive.go`, `raw_udp_linux.go`,
   `raw_udp_other.go`, their tests and `duplicate_local_address_test.go` are
   new files).
3. Regenerate `pion-ice.patch` from a pristine copy
   (`diff -ruN a b > pion-ice.patch`), update the version in the heading
   above (`make test-pion-ice-patch` reads it), then run
   `go mod download github.com/pion/ice/v4@<version>`,
   `make test-pion-ice-patch`, `go test ./internal/webrtc/` and
   `make test-relay-rotation-e2e`.

If upstream gains make-before-break restarts, consent-based nomination
following, failover while controlling, a remote candidate limit, one socket
per local address or backup-pair keepalives, drop the matching part of the
patch and keep its tests (and the `internal/webrtc` tests). Change 7 is a
cost measure with no upstream counterpart: before dropping it, compare a call
with `MEDIA_RAW_SYSCALLS=0` and without on a one-CPU host. Once upstream
gains the other six and change 7 is no longer wanted, drop the replace and
this directory.
