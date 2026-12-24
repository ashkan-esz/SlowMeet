# Patched third-party code

## `pion-ice/` — github.com/pion/ice/v4 v4.4.10, with one patch

`go.mod` replaces `github.com/pion/ice/v4` with this directory. It is the
upstream v4.4.10 source (non-test Go files, `go.mod`, `go.sum`, `LICENSE`)
plus `pion-ice.patch`, which makes eight changes and adds their guard tests
(`legacy_pair_test.go`, `nomination_follow_test.go`,
`nomination_follow_wire_test.go`, `controlling_failover_test.go`,
`remote_candidate_budget_test.go`, `duplicate_local_address_test.go`,
`backup_keepalive_test.go`, `controlling_nomination_test.go`,
`raw_udp_linux_test.go`). No exported API changes.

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

A restarted session may find no path at all: a rotation's fresh TURN
connection can fail while the old one is fine. The legacy pair then stays the
call's path for as long as the browser uses it:

- the browser keeps checking its old pair with the old session's
  credentials. While the restarted session has selected no pair, those
  Binding requests are answered with the old credentials. Unanswered, Chrome
  gave the pair up 7 s after the restart and stopped sending, and the legacy
  pair was released at 10 s. Once a pair is selected the answers stop, as
  before: a browser whose old pair outranks the new one (a direct pair
  replaced by a relay, or a relay candidate of a TURN server that was first
  in a longer list) only leaves it when its checks there fail;
- the legacy pair is released when the browser has been silent on it for
  10 s, not 10 s after the restart;
- the agent does not fail from "checking" while it holds a legacy pair.

The checking deadline (30 s) also starts over with each restart. Upstream it
kept running when a restart came while the agent was still checking, so the
last of the browser's recovery restarts (5 or 12 s apart) could be cut off
after a few seconds.

Once the restarted session selects a pair, the legacy pair drains: it is
closed when the browser has sent nothing on it for 1 s, and at the latest
10 s after that selection. The 10 s used to count from the restart, so after
a slow one a browser that still sent on its old pair lost its uplink. The
silence was 500 ms at first, but a silent microphone sends one packet every
400 ms (Opus DTX): with 5 % of them lost the pair was closed too early in 14
of 30 tests, and in none with 1 s.

Measured with real Chromium on a rotating TURN/TCP call whose TURN server
refused every new connection for 30 s: before, the participant's media
stopped 7 s after the next rotation and came back only with a rejoin after
the server recovered (15 s without media); now there is no gap, and rotations
resume when the server does.

### Make-before-break limits

- **No ICE mux.** `Restart` removes the old ufrag from a UDP/TCP mux before
  the legacy pair is retained, so with `SettingEngine.SetICEUDPMux` the legacy
  pair becomes send-only and with `SetICETCPMux` it is closed. SlowMeet sets
  neither. Adopting a mux needs the old ufrag's removal moved to
  `releaseLegacyPair`, plus a mux variant of the guard tests.
- **Ports.** Without a mux each restart holds the legacy pair's UDP port until
  the legacy pair is released (from 1 s after the new pair is selected, at
  most 10 s after that; without a new pair, until the browser has been
  silent on it for 10 s), so a participant on a rotating method can use two
  ports from `ICE_UDP_PORT_MIN`-`ICE_UDP_PORT_MAX` at once. Size the range for
  that.

### Keepalive interval (changes 2, 3 and 6)

SlowMeet sets pion's keepalive to 1 s (`internal/webrtc/ice_timeouts.go`)
instead of the default 2 s. The consent window below is two keepalives, so
2 s, and a dead path is noticed sooner.

### 2. Following the browser's nomination (`nomination_follow.go`)

A controlled agent upstream only follows a nomination of a higher-priority
pair. When a direct path died, Chrome moved to its relay pair and nominated
it, and pion kept sending the downlink on the dead direct pair until it failed
30 s later; Chrome, receiving on the relay, stayed "connected" and never asked
for a restart. The patch switches only to a pair that answered pion's own
check recently (consent, RFC 7675), sending a check first when it has not:

- a lower-priority nominated pair is followed once the selected pair has
  stopped answering pion's keepalives (its last answer older than two
  intervals, 2 s: one unanswered keepalive plus jitter). A nomination that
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
from the app (at the 2 s keepalive).

Following alone is slow: Chrome sends its own media on the new pair at once but
puts USE-CANDIDATE only on its next check there, 2.7 s later, so the downlink
came back 6.4 s after the direct path died. The failover of change 3 therefore
also runs while the agent is controlled, with checks that carry no
USE-CANDIDATE, and brings it back in 2.3-2.5 s (`make
test-controlled-failover-e2e`). It only chooses where the SFU
sends. Going back is left to the browser's nomination, as described above.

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
conflict is logged at Debug with both tiebreakers. The check that makes the
agent switch roles is answered in the new role (RFC 8445 §7.3.1.1); upstream
dropped it, and the browser had to send another.

A controlling agent upstream never leaves its selected pair: without
renomination nothing moves it, and the controlled browser cannot. The patch
moves it when the selected pair has stopped answering pion's keepalives
(the same consent window as change 2) to the highest-priority other pair the
browser still uses (a check or data from it within that window) or that
answered the last backup keepalive (change 6), one in use first:

- the selected pair gets five more checks of its own, a check interval
  apart, and counts as dead only if none is answered within a grace period
  after the last (three of its RTTs, at least a check interval, at most 1 s),
  so after a stall of the whole link (a Wi-Fi roam) the recovered pair stays
  selected. One check was too few on a link that loses packets at random:
  two lost keepalives make the pair stale, and a third loss then moved the
  selection off a pair that worked. With a fake browser on real sockets,
  default timings, a 40 ms round trip and the same loss on both paths,
  5-minute calls, six per loss rate: at 20 % loss each way 2 to 6 selection
  changes per call with one check (12 to 43 s of each call on the relay) and
  none with three; at 30 %, 2 to 8 with one, and with three none in four
  calls and 2 in each of the other two. That was with the 2 s keepalive. At
  1 s a pair goes stale after half the silence, and it takes five checks to
  move less often than before: with the fake browser at ten times the speed,
  24 calls of 40 s (400 s of a real call) per setting, 20 % loss each way
  gave a mean of 1.6 changes with 2 s and three checks, 2.0 with 1 s and
  three, 0.8 with 1 s and four and 0.2 with 1 s and five; at 10 % each way
  1 s and five gave none. Each check adds a check interval (0.2 s) to a real
  failover;
- the other pair must answer too, and after the selected pair went quiet:
  pion nominates it with a USE-CANDIDATE check and switches on the response.
  Consent from before does not count, however fresh. Each backup keepalive
  (change 6) leaves the relay pair with fresh consent for a consent window,
  and a stall of the whole link that began in that time moved the selection
  to the relay, which had stalled with it, and back after the failback hold:
  20 of 20 times in a test, none since. A pair checked for a whole consent
  window without answering is passed over for one window, so the next one
  gets its turn. These checks go out at most once per check interval, and a
  timer repeats them at that interval until a pair answers. Before, they
  waited for the next keepalive tick or browser check, so one lost check
  cost up to a keepalive. The best pair of each other path is checked at the
  same time without USE-CANDIDATE, at most three paths in all, and the best
  pair that has answered is the one switched to. Before, a dead relay was
  tried alone for over 2 s, for example TURN/UDP when all of the client's UDP
  had failed and only TURN/TCP worked. With the fake browser at ten times
  the speed (four to eight runs each), scaled back to real time, the failover
  took 2.5 s as before when the relay answered at once, 2.5 s instead of
  3.2 s with one check lost, 3.3 s instead of 4.8 s with the first relay dead
  too, and 3.3 s instead of 5.5 s with both. Under random loss on both
  paths (24 calls of 400 s, 40 ms round trip) the selection moved about as
  often as before: 0 against 0 times a call at 10 % each way, 0.12 against
  0.08 at 20 %, 1.04 against 1.00 at 30 %;
- the checks on the selected pair go on during its grace period without
  starting it over. They used to restart it, and the browser's checks on its
  relay kept that going: with a fake browser at real speed that checked its
  relay every 400 ms, the agent stayed on a dead direct pair for the 20 s
  observed at a round trip of 200 or 300 ms. It now leaves after 3.8 and
  4.5 s. Real Chromium did not keep the old code there: with
  `FAILOVER_E2E_RTT_MS=200` and `300` its downlink was back after 5.1 and
  6.0 s, and after 4.3 and 5.1 s now (means of three each). In 800 random path changes with round trips of 10 to 350 ms the agent
  was stuck 11 times before and never since;
- the failover starts when the selected pair's consent runs out, not at the
  keepalive tick after, and the pair is checked again as soon as an answer is
  overdue. A timer does both, and an answer cancels it, so a healthy call has
  no extra wake-ups. At a 100 ms round trip a failover took 2.7 s instead of
  3.6 s, and at 30 % loss each way the selection moved 0.3 times a call
  instead of 1.0;
- a pair with a round trip above 100 ms gets up to 1 s more
  (`slowLinkPatience`): with 200 ms or more, an outage of up to 3 s of the
  direct path alone no longer moves the call to the relay. When the whole link
  stalls the selection stays as before: never moved in 1,200 stalls of 2 to
  5 s, and twice in 1,200 with 5 % loss on top;
- a failover to a lower-priority pair is undone: pion checks the pair it
  left once per keepalive and moves back once that pair has answered every
  check for eight keepalives (8 s), so a path that came back, or whose
  keepalive answers were only lost for a moment, is used again without
  flapping on one that answers intermittently. A tick forced between two
  keepalive ticks (a new remote candidate arrived) leaves the failback alone
  when the last failback check went out less than half a keepalive before:
  that check may still be in flight, and counting it unanswered restarted
  the 8 s hold. After several failovers in a row (direct, one relay, another
  relay) every pair left that outranks the selected one is checked this way,
  at most three, and the best that has held is used. With only the last one
  remembered, the agent never returned to the direct path. When there are
  more than three, those that answered a check lately are kept first: three
  dead pairs of higher priority used to keep out a direct pair that worked;
- a call that came up on a relay without a failover also moves to the direct
  path: after a restart during a short outage of that path, or one whose first
  direct checks were lost, the relay pair is selected and upstream it stayed
  for the rest of the call. While a relay pair is selected, the best direct
  pair that outranks it and answered a check lately (the backup keepalive of
  change 6 sends one every 10 s) is checked and held for the same 8 s. It is
  dropped again when it stops answering. The browser must still have a
  connection on that pair: after a longer outage it has given the pair up, the
  pair is Failed here, and only the next restart brings the direct path back;
- some networks let a fresh direct UDP flow work for a few seconds and then
  drop it. When a pair the agent moved back to dies within a minute, the hold
  before the next return doubles, from 8 s up to 256 s. A return that lasts a
  minute, or a restart, clears that;
- a pair the initial checks gave up on is not lost for good. Before a pair is
  selected pion marks a pair Failed after 8 unanswered checks (about 1.6 s),
  for example the direct pairs of a restart that runs while the direct path
  is down and the relay pair takes longer than that to be selected. Upstream
  nothing takes a pair out of Failed while controlling, so failover, failback
  and the backup keepalive (change 6) skipped it for the rest of that ICE
  generation even while the browser used it again. The patch puts a Failed
  pair back in Waiting when the browser checks it (RFC 8445 §7.3.1.4). It
  sends no triggered check for that: the failover's own nominating check is
  that check, within the pacing above, and the pair is still selected only
  once it answers. A revived pair on the other kind of path than the selected
  one is also eligible again for the backup keepalive (change 6), whose plain
  check may be the one answered first; the switch then follows that answer
  and the USE-CANDIDATE goes out right after it. A direct pair revived this way while a relay is
  selected is what the return above picks up, once it answers.

Measured with real Chromium (`make test-controlling-failover-e2e`, direct
UDP path cut): the downlink was on the relay 3.9 s later and the uplink
3.7 s later in three runs (2.5-3.5 s while the selected pair got one check),
with no ICE restart from the app, instead of staying on the dead path until
the agent fails 30 s later. With the 1 s keepalive, and with a pair that
answered the last backup keepalive tried before the browser uses it, the
downlink was back after 2.3-2.4 s and the uplink after 2.6-2.7 s in three
runs. The keepalive alone gave 3.6-3.7 s: until then the SFU waited for the
browser to notice the dead path and move first. The failover needs the browser to still have a
connection on another pair; change 6 keeps it. Where there is none (Firefox
probably does not check its backup connections) the patch does nothing and
the browser's recovery restart takes over, as before. A controlling SFU also
nominates after pion's acceptance waits, shortened in
`internal/webrtc/ice_acceptance.go`: pion's default 2 s relay acceptance wait
used to keep every rotation on the legacy pair for over 2 s.

`make test-return-to-direct-e2e` restarts ICE while the direct path is down in
real Chromium. The call came up on the relay and stayed there for the 30 s
observed with a 3, 6 or 9 s outage; with the return it was on the direct path
11-17 s after that worked again, with no audio gap over about 100 ms.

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
generation. Past the budget a candidate is dropped (logged at debug only),
except that a new peer-reflexive candidate takes the slot of the held one
the remote has been silent on longest, once that silence reaches 30 s
(libwebrtc drops such a connection by then) and no pair on it is selected,
nominated or held by the patch's failover, nomination or backup-keepalive
state; its pairs leave the checklist with it, and it leaves the local
candidates' source caches, so data from that address is credited to the
candidate held for it if the browser comes back to it. Without that, a client whose
NAT rebound its port more than 16 times between ICE restarts (a long direct
call on a mobile network) had its next address refused.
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
USE-CANDIDATE) every 10 s on the best pair of every path other than the
selected pair's, and at once when such a pair first appears if the budget
below allows (otherwise within 10 s). A path
is the direct one or one relay connection, told apart by the relay
candidate's address and port: a browser given TURN over UDP, TCP and TLS has
three relay candidates, all UDP addresses on the TURN server, and keeping
only the best of them (libwebrtc ranks TURN/UDP highest) left nothing to
switch to when all of the client's UDP failed, taking the direct path and
the TURN/UDP connection down together. The type preference in the relay
candidate's priority is not used to tell them apart, because its values are
libwebrtc's. The browser's connections keep receiving, so they are kept and
their TURN permissions stay refreshed, and the answers keep the pairs'
consent fresh.

The best pair of a path is the highest-priority one with evidence that it
works (it answered a check, or the browser still sends on it); a pair that
never answered is checked only when its path has nothing better. By priority
alone the browser's private host address (192.168.x.y), which outranks its
server-reflexive one, was checked for the whole call while its real direct
connection was dropped: pion marks a pair failed only during the checks
before a selection. A pair whose backup check goes unanswered for a consent
window (2 s) is passed over, ranked below every other pair, until 10 s and a
window after that check, so the next pair of its path gets a check; then it
is tried again. The pass-over outlasts the budget slot the dead pair's own
check holds: when it ended after one more window, three kept paths filled
the budget until then and the path's turn went straight back to the dead
pair, so the working pair behind it was never checked. With three paths
kept, a pair that answered once and then died and the working pair behind
it now take turns, each checked every 20 s, inside Chromium's 30 s. A pair
alone on its path keeps its 10 s checks while passed over.

At most three paths are kept alive, the best ones, and at most three STUN
checks go out per 10 s per participant (a pair that takes another's turn on
its path, or a path that pushes another out of the best three, waits for
that budget, at most 10 s); lite agents send none.

### 7. Moving on from an unanswered nomination (`controlling_nomination.go`)

Upstream a controlling agent with no selected pair nominates the best pair
that has answered a check, and from then on only re-sends USE-CANDIDATE on
that one pair, every check interval, until it answers. It never gives the
nomination up and checks no other pair meanwhile. That is the SFU's agent
after every relay rotation but the first and in about half of the direct
calls (change 3), and with the acceptance waits of
`internal/webrtc/ice_acceptance.go` a direct pair is nominated right after
its first answer. When the direct path died in that moment (a path that
polices STUN on UDP, where a fresh flow works briefly, as `web/js/app.js`
describes), nothing was ever selected: the relay pair, still Waiting or
trickled later, got no checks, and the failover of change 3 acts only on a
selected pair. The downlink had no path until the agent failed from
checking, 30 s later, while the browser, whose own checks were answered,
reported connected and did not restart. On a rotating relay call the next
rotation ended it; on a direct call nothing did.

The patch changes only the time before a pair is selected:

- while a nomination is pending the agent keeps checking the other pairs as
  before the nomination (`pingAllCandidates`, the same checks and limits), so
  a pair still Waiting or added later can answer and be nominated next;
- a nominated pair that has answered nothing for as long as those checks
  give an unanswered pair (`(maxBindingRequests+1)` check intervals, about
  1.6 s with the defaults), counted from its first USE-CANDIDATE or from a
  later answer to an earlier check, is marked Failed and its nomination
  dropped. The same tick then nominates the best pair that has answered, if
  its acceptance wait is over, or else keeps checking. A browser
  check on the given-up pair puts it back in Waiting (change 3), so it is
  checked again and can be nominated again once it answers.

Once a pair is selected nothing changes, and `Restart` starts a fresh
nomination as before.

### Pairs replaced by a signaled candidate (changes 2, 3 and 6)

With mDNS off, the browser's direct address often reaches the SFU first as a
peer-reflexive candidate (from its check) and only later as a signaled
server-reflexive one; after a network change the trickle can be seconds late,
as the WebSocket reconnects too. Upstream then replaces every pair on the
peer-reflexive candidate with a new pair object (RFC 8838 §11.4) and updates
only its own holders of the old one. The patch's state held pairs too: the
pair a failover left, the pair whose nominating check is in flight and the
pairs being passed over (change 3), a remembered nomination (change 2) and
the backup checks (change 6). Still holding the removed pair, the failback
checked a candidate no longer in the checklist, whose answers were credited
to the replacement, so it never moved back to the direct path; a remembered
nomination verified the removed pair, so its switch was lost; and the backup
keepalive took the replacement for a new pair. `replaceRemoteInPairs` now
also calls `retargetPatchPairHolders`, which moves each of these to the
replacement, keeping their times. The remembered nomination's timer reads
the pairs from the state when it fires rather than capturing them.

### 8. UDP sends and receives outside the scheduler's bookkeeping (`raw_udp_linux.go`)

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
The interface name of a link-local IPv6 source comes from a table read again
at most once a minute, as in the net package, not from a netlink dump per
datagram.

Reading several datagrams per system call (`recvmmsg`) was tried on top of
this and removed: 90% of reads in a five-person call found one datagram
waiting, and it saved no measurable CPU on that VPS
(`docs/vps-cpu-investigation-measurements.md`).
SlowMeet's own `internal/rawsock` does the same for the built-in TURN
relay's sockets and reads the same variable; without it a relayed
participant's packets pass three of the relay's sockets on `net`'s calls and
the monitor thread is woken as before.

### What guards the patch

- `pion-ice/legacy_pair_test.go`, `pion-ice/nomination_follow_test.go`,
  `pion-ice/nomination_follow_wire_test.go`,
  `pion-ice/controlling_failover_test.go` and
  `pion-ice/backup_keepalive_test.go` (part of the patch) cover the backup
  keepalive (pair choice, every relay connection of a browser given TURN
  over UDP, TCP and TLS, the cap of three paths, rate, no nomination, a pair
  that appears later, a pair that never answered next to one that did,
  passing over a pair that stops answering, also with the budget full of
  three paths, the schedule of a pair replaced
  by a signaled candidate), a
  restart during a restart, inbound data on the legacy pair before any was
  cached, the drain, also of a silent microphone, the release on close and on failure, the controlling
  failover (an answer needed on both sides, the other pair's from after the
  selected pair went quiet, the selected pair's grace period, one lost check
  not moving the selection, the number of unanswered checks before it does, a
  slow link whose browser keeps checking its relay, an overdue answer checked
  and acted on without a tick, stalls of the whole link of any length, a
  recovered whole-link stall, also one that follows an answer on the relay
  pair, failback after the hold time, also after two failovers in a row and
  with dead pairs in every slot, the
  answer to a check that switches the role, passing over a
  pair that does not answer, repeating a lost check without a tick, checking
  the next relay alongside a dead one, rate of checks, no flapping, media-only,
  single-check and peer-reflexive triggers, Restart during a check, failback
  to a peer-reflexive pair replaced by a signaled candidate, a pair that went
  Failed in the initial checks and is used by the browser again, with and
  without its own answer), and following, verifying, remembering (also across
  such a replacement) and not flapping between nominations, the last against
  a fake browser on real sockets whose paths are cut.
- `pion-ice/controlling_nomination_test.go` (part of the patch) covers a
  nomination that goes unanswered before any pair is selected: it stands
  within the timeout, is given up after it and the next pair is nominated
  and selected, also against the fake browser on real sockets with its own
  ticker; and a pair added while a nomination is pending is checked.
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
  allocation per datagram, the off switch, and the cached zone names.
- `make test` runs all nine guard files (`-run
  'Legacy|RemoteCandidate|DuplicateLocalAddress|FollowNomination|ControllingFailover|BackupKeepalive|ControllingNomination|RawUDP'`).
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
   `addRemoteCandidate`, `shouldAcceptRemoteCandidate`,
   `connectivityChecks`, `handleInboundRequest`,
   `replaceRemoteInPairs` and the new `retargetPatchPairHolders` after
   `retargetKnownPairHolders` in `agent.go`; the
   controlled selector's `shouldSwitchSelectedPair` and
   `HandleSuccessResponse`, and the controlling selector's fields, `Start`,
   `ContactCandidates`, `HandleBindingRequest` and `HandleSuccessResponse`,
   and the controlled selector's `ContactCandidates`, in `selection.go`;
   `Conn.Write` in `transport.go`; `localInterfaces` in `net.go`;
   `udpAddrPortReaderWriter` and `asAddrPortReaderWriter` in `addr.go`; the
   read in `newECNPacketReader` in `ecn_unix.go`;
   `replaceRemoteCandidateCacheValues` in `candidate_base.go`;
   `legacy_pair.go`, `nomination_follow.go`, `controlling_failover.go`,
   `remote_candidate_budget.go`, `backup_keepalive.go`,
   `controlling_nomination.go`, `raw_udp_linux.go`,
   `raw_udp_other.go`, their
   tests and `duplicate_local_address_test.go` are new files).
3. Regenerate `pion-ice.patch` from a pristine copy
   (`diff -ruN a b > pion-ice.patch`), update the version in the heading
   above (`make test-pion-ice-patch` reads it), then run
   `go mod download github.com/pion/ice/v4@<version>`,
   `make test-pion-ice-patch`, `go test ./internal/webrtc/` and
   `make test-relay-rotation-e2e`.

If upstream gains make-before-break restarts, consent-based nomination
following, failover while controlling, a remote candidate limit, one socket
per local address, backup-pair keepalives or a controlling agent that moves
on from an unanswered nomination, drop the matching part of the patch and
keep its tests (and the `internal/webrtc` tests). Change 8 is a cost measure
with no upstream counterpart: before dropping it, compare a call with
`MEDIA_RAW_SYSCALLS=0` and without on a one-CPU host. Once upstream gains the
other seven and change 8 is no longer wanted, drop the replace and this
directory.
