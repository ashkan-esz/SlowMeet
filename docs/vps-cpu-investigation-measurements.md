# VPS CPU investigation: available measurements

These are the available summaries from the November 12–13, 2026 investigation, not raw time-series samples or binary pprof profiles. The original binary profiles were deleted after analysis; individual one-second A/B samples were not retained in the available session records. Values below are preserved as recorded and are not reconstructed.

## Five-device CPU quota trial

The two phases were consecutive 45-second observations of a real five-device call, sampled from cgroup counters. The 1.0-core phase ran approximately 23:13:58–23:14:43 UTC on November 12, 2026. The original 0.75-core limit was restored after the trial. CPU pressure values are averages of the rolling `avg10` values sampled during each phase, not independently measured instantaneous percentages.

| Container limit | Average CPU | Maximum CPU | Average system CPU | Throttle events | Throttled time | Mean CPU PSI `avg10` |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 0.75 core | 56.92% | 74.46% | 41.34% | 84 | 800.8 ms | 38.22% |
| 1.0 core | 57.91% | 80.35% | 41.65% | 0 | 0 ms | 37.14% |

The phases were not randomized, and the user could not tell whether call quality improved. Eliminating quota throttling in this short trial does not establish a quality improvement or eliminate other CPU pressure.

Separate earlier observations during the call included 61.02% Docker CPU, eight two-second CPU samples ranging roughly 43–67%, and cgroup CPU pressure reported as `some avg60=45.76` and `full avg60=35.93`. Individual values and exact timing for those eight samples are unavailable.

## Live CPU profile: 15-second capture

Capture began at approximately 23:17:34 UTC on November 12, 2026. Duration was 15 seconds; total sampled CPU was 7.76 seconds (51.73% of one CPU). Profile build ID: `298b74dcd0a04375d5b5c8c6577b44e09613fad5`.

| Function | Flat CPU | Flat % | Cumulative CPU | Cumulative % |
| --- | ---: | ---: | ---: | ---: |
| `internal/runtime/syscall/linux.Syscall6` | 4.63 s | 59.66% | 4.63 s | 59.66% |
| `SlowMeet/internal/media.relayRTCP` | 0.03 s | 0.39% | 5.77 s | 74.36% |
| `github.com/pion/webrtc/v4/internal/mux.(*Endpoint).Write` | 0.05 s | 0.64% | 4.67 s | 60.18% |
| `internal/poll.(*FD).WriteToInet4` | 0.04 s | 0.52% | 4.42 s | 56.96% |
| `github.com/pion/webrtc/v4.(*RTPSender).Read` | 0.05 s | 0.64% | 0.63 s | 8.12% |
| `github.com/pion/rtcp.(*TransportLayerCC).Unmarshal` | 0.06 s | 0.77% | 0.51 s | 6.57% |
| `github.com/pion/interceptor.Attributes.GetRTCPPackets` | 0.03 s | 0.39% | 0.41 s | 5.28% |

## Live CPU profile: 10-second capture

Capture began at approximately 23:18:23 UTC on November 12, 2026. Duration was 10 seconds; total sampled CPU was 5.73 seconds (57.28% of one CPU). This is a separate observation of the same deployed build.

| Function | Flat CPU | Flat % | Cumulative CPU | Cumulative % |
| --- | ---: | ---: | ---: | ---: |
| `SlowMeet/internal/media.relayRTCP` | 0 s | 0% | 4.24 s | 74.00% |
| `internal/runtime/syscall/linux.Syscall6` | 3.66 s | 63.87% | 3.66 s | 63.87% |
| `github.com/pion/webrtc/v4.(*PeerConnection).WriteRTCP` | 0 s | 0% | 3.52 s | 61.43% |
| `github.com/pion/webrtc/v4/internal/mux.(*Endpoint).Write` | 0.03 s | 0.52% | 3.44 s | 60.03% |
| `github.com/pion/srtp/v3.(*SessionSRTCP).write` | 0.02 s | 0.35% | 3.42 s | 59.69% |
| `net.(*UDPConn).WriteToUDPAddrPort` | 0 s | 0% | 3.33 s | 58.12% |
| `syscall.sendto` | 0 s | 0% | 3.29 s | 57.42% |
| `github.com/pion/webrtc/v4.(*RTPSender).ReadRTCP` | 0 s | 0% | 0.70 s | 12.22% |

Within `relayRTCP`, the 10-second profile attributed 700 ms cumulative CPU to `sender.ReadRTCP()` and 3.54 s cumulative CPU to the `source.WriteRTCP(routeRTCPFeedback(...))` line. Cumulative rows overlap and must not be added together. CPU profiles alone do not establish feedback packet counts, packet types responsible for writes, or the root cause of time in the kernel.

## December 11–12, 2026: one-vCPU KVM VPS, five-person call

A different machine from the one above: a KVM guest with one vCPU (Skylake,
2.1 GHz, page-table isolation and IBRS on), 1 GB of memory, the default
0.75-CPU container limit, clients on direct UDP. The RTCP forwarding that
dominated the November profiles is gone from these (it was removed in
between); what follows is what was left.

Workload: five headless Chrome participants on one laptop, each with a
generated camera (about 140 kbit/s, 15 fps) and a microphone that never goes
quiet, so every participant's audio is forwarded to the other four at 50
packets a second. A real meeting with silence suppression sends less audio.
The server received about 360 and sent about 1,430 media packets a second;
with RTCP and STUN the host counted about 550 datagrams in and 1,550 out.

### Deployed container, five minutes

| Container CPU | User | System | Quota throttling | Host steal | CPU per datagram |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 42.9% | 25.5% | 17.4% | 104 periods, 1.2 s | 29% | about 200 µs |

The same build pinned to one laptop core with `GOMAXPROCS=1`, with the same
five browsers and packet rates on the loopback interface, used 3.6%. Idle,
the container used 0.01%.

### Where the time went

A 60-second Go CPU profile of the same build during the call attributed 40%
of the samples to `sendto` (about 93 µs for each of 1,560 sends a second) and
3.5% to `recvmsg`. Per-thread counters over the same window:

- the runtime's monitor thread (sysmon) slept and woke 1,750–2,050 times a
  second and used 5–6% of the CPU itself;
- three or four other threads shared the work, each preempted several hundred
  times a second;
- the host counted about 5,000 context switches a second, against about
  1,000 with nobody in the room.

A send benchmark on the same host (1,500 datagrams a second to an address
outside it) showed that the time is not in the system call:

| Pattern | Process CPU | Wall time in the sends |
| --- | ---: | --- |
| one datagram every 0.67 ms | 13–17% | median 24–31 µs, 1 in 100 above 0.7–1.9 ms |
| four every 2.7 ms | 18–20% | median 96 µs for the four, 1 in 100 above 8–10 ms |
| sixteen every 10.6 ms | 7–8% | |
| 150 every 100 ms | 3.4–4.7% | |
| wake-ups only, no sends, 1,500 a second | 4.5–6% | |
| four every 2.7 ms to the loopback address | 10% | median 133 µs, 1 in 100 above 0.6 ms |

The same packets cost four to five times more when they are spread out than
when they are sent back to back, and the stalls of several milliseconds are
absent on the loopback path. On this host the cost is in each wake from idle
and the first datagram through the virtual network device after it, during
which the hypervisor takes the vCPU away; steal time rose from 7–15% idle to
20–37% during every call. One `sendmmsg` for sixteen datagrams cost no less
than sixteen `sendto` calls (8.5–9.1% against 7.3–8.0%). An SFU forwards each
packet when it arrives, so it cannot choose the back-to-back pattern without
adding delay.

### Relayed participants and the time of day

The same deployed build was measured again some hours later, with every
participant forced onto the built-in relay and then direct, 150 seconds
each. The relay leg was TURN over UDP in every run: the page did not apply
TURN over TCP or TLS on that VPS when asked to.

| Path | Container CPU | Host steal | Datagrams in / out per second |
| --- | ---: | ---: | --- |
| relayed, three runs | 34.7%, 38.5%, 34.6% | 11.8%, 16.2%, 11.6% | about 2,500 / 3,580 |
| relayed, two runs an hour later | 32.5%, 31.2% | 9.2%, 7.8% | about 2,510 / 3,590 |
| direct, right after those | 26.7% | 7.5% | 787 / 1,867 |

A relayed packet crosses three of the relay's sockets inside the server, two
of them over the loopback interface, so the datagram count more than doubles
while the CPU rises by about a fifth: the loopback legs wake nothing and pass
no virtual network device. The direct figure, 26.7%, is the build and
workload that took 42.9% in the evening; what changed is the host's steal
time, 29% then and 7.5% now. On this host the neighbours move the figure more
than anything in the server does.

In the five days before the measurements, 86 of the 193 paths that VPS's
participants connected on were relayed.

### Raw UDP system calls (change 8 of `third_party/README.md`)

Sending and receiving media datagrams without the scheduler's system call
bookkeeping keeps the monitor thread asleep between packets. Three
interleaved pairs of 150-second calls and one pair of 5-minute calls on a
second copy of the server on the same VPS (same limits,
`MEDIA_RAW_SYSCALLS=0` for "standard"):

| Pair | Standard calls | Raw calls | Context switches (standard → raw) | Throttled periods | Host steal |
| --- | ---: | ---: | --- | --- | --- |
| 1 | 37.6% | 36.2% | 5,182 → 1,855 /s | 56 → 28 | 20.6% → 23.1% |
| 2 | 41.1% | 39.1% | 5,012 → 1,766 /s | 61 → 50 | 26.4% → 27.8% |
| 3 | 45.1% | 34.7% | 4,739 → 1,951 /s | 58 → 33 | 32.4% → 22.5% |
| 4 (5 minutes) | 40.1% | 36.1% | 5,415 → 2,025 /s | 107 → 85 | 23.0% → 24.6% |
| mean | 41.0% | 36.5% | | | |

With raw calls the monitor thread woke about 250 times a second and one or
two threads did the work. The CPU figures move with the host's steal time,
which the server does not control, so the mean (11% less) is indicative only;
the context switch counts did not vary. The same comparison on one pinned
laptop core, where nothing but the server moves the figure, was 3.66% and
3.56% with standard calls against 2.88% and 2.88% with raw calls (20% less),
and 3,850 and 3,570 context switches a second against 910 and 930.

With raw calls on the SFU's sockets only, a relayed call gained nothing: on
the pinned laptop core it took 4.76% with standard calls and 5.62% with raw
ones, with about 4,000 context switches a second either way, because the
relay's own sockets still made `net`'s calls. With the relay's sockets on raw
calls as well (`internal/rawsock`), two interleaved pairs of relayed calls
took 4.96% and 4.66% with standard calls against 3.92% and 3.74% with raw
ones (20% less), and 3,150 and 4,335 context switches a second against 964
and 1,035. Relayed over TCP instead, where each packet also passes a stream
connection, two pairs took 5.82% and 5.02% against 4.38% and 4.10% (22%
less), and 3,768 and 3,187 context switches a second against 1,029 and 977.

Both modes logged the same kinds of warnings, and only while participants
joined or left (`media_publication_read_stopped` and a transport-cc write on
a closed transport at leave, an RTCP stream that could not be opened and an
ICE role conflict at join); none during a call. The server dropped nothing in
either mode: its network queue has dropped no packet since boot, the UDP
receive error counters did not move, and the loopback runs lost no packet. What the browsers counted as
lost on the way to the laptop varied from 6 to 1,179 packets a run with no
pattern by mode.
Every participant decoded all four cameras in every 30-second report of every
run; frame rates and packet loss moved with the laptop's uplink from run to
run in both modes (13.7–14.6 fps encoded with standard calls, 14.5–15.0 with
raw calls), with no pattern by mode.

### Batched receive (`recvmmsg`), tried and removed

A read that takes every queued datagram with one system call (up to 16, in
commit `f534e97`) was measured in December 2026 and removed: it gained
nothing measurable.

- In a five-person call on one laptop, 90% of the reads found one datagram
  waiting and the average was 1.10, so there was next to nothing to batch. A
  lone datagram costs more with `recvmmsg` than with `recvmsg` (350 ns
  against 262 ns).
- Two servers at once on that laptop, each on its own core with a
  five-person call, cores swapped each round, eight rounds of 40 seconds:
  2.58% of a core without batching, 2.69% with it.
- On the one-vCPU VPS, twelve interleaved 60-second calls with three
  cameras: 23.8% without and 22.7% with, but host steal was also lower in the
  batched calls (26.3% against 28.0%). Per datagram it was 318 and 312
  microseconds, and of the six neighbouring pairs three favoured each side.

### What that VPS's own configuration adds

Read on December 12, 2026 (Ubuntu 24.04, kernel 6.8.0-35, one vCPU); nothing
was changed.

- **The CPU figure includes stolen time.** The kernel is built without
  `CONFIG_PARAVIRT_TIME_ACCOUNTING`, so time the hypervisor takes from the
  vCPU while the server runs is charged to the server. `docker stats`, `htop`
  and the container's CPU quota all count it. Host-wide, `/proc/stat` shows
  it apart, as steal.
- **The container's CPU limit throttles the server during calls.**
  `SLOWMEET_CPUS=0.75` on a one-vCPU host: 15–107 throttled periods in each
  call measured here, each one a pause of up to a quarter of a 100 ms period
  for every participant. The limit also counts the stolen time above.
- **Every idle moment is an exit to the hypervisor.** No cpuidle driver is
  loaded (`current_driver` is `none`), so the vCPU halts as soon as it has
  nothing to run, some 500 times a second during a call. The
  `cpuidle-haltpoll` module, which polls briefly in the guest before
  halting, is present and not loaded; its default polling time (0.2 ms) is
  shorter than most gaps between packets here.
- **Page-table isolation and IBRS are on** (Skylake guest), which makes
  every system call and interrupt dearer. Turning mitigations off needs a
  reboot and trades away protection between processes on the VPS.
- The network path is short: `ufw` accepts media packets on its
  established-connection rule, the queue discipline is `fq`, and the network
  queue has dropped nothing. The virtio network device has one queue, sends
  a completion interrupt per packet (`tx-frames 1`) and has no UDP
  segmentation offload.
- `tuned` runs the `virtual-guest` profile. The other services are light:
  `xray`, the busiest, had used 33 minutes of CPU in five days.
- Since boot the kernel had dropped 268,109 UDP datagrams because a socket's
  receive buffer was full. No socket open at the time of reading had any
  drops (the relay's listeners have 4 MB buffers, every other media socket
  the default 256 KB), and the counter did not move during any call measured
  here, so they belong to sockets and moments that were not observed.
- The range for outgoing connections' local ports
  (`net.ipv4.ip_local_port_range`, 10240–65535) contains the media ports
  (50000–50100) and the relay ports (49152–49999); `ip_local_reserved_ports`
  is empty. Another program's outgoing connection can therefore hold a media
  port for a while. The server then binds another one.
- The container had been throttled in 2,676 of 150,076 periods since it
  started, 35 seconds in all, and had peaked at 198 MB of its 384 MB.

None of these is a setting of the server. Which of them are worth changing
on a given VPS has to be measured there; the largest factor seen, the host's
steal time, is the provider's.

### Three of those settings, tried on that VPS (December 13, 2026)

- **Container limit raised to one CPU** (`SLOWMEET_CPUS=1.0`). On one vCPU
  the quota can no longer be reached: the calls measured afterwards were
  throttled 0 times (15–107 before). The operator then chose to keep the
  shipped limit, and it was set back to 0.75.
- **Relay and media ports reserved**
  (`net.ipv4.ip_local_reserved_ports = 49152-50100` in a file of its own under
  `/etc/sysctl.d`). The kernel no longer picks them as the local port of
  another program's outgoing connection.
- **The halt-poll idle driver**, loaded for the tests and unloaded again
  (`modprobe cpuidle_haltpoll force=1`, which this host needs because it does
  not offer the hypervisor's poll control; `guest_halt_poll_ns` set by hand).

  The send benchmark, CPU of the test process:

  | Pattern | No idle driver | 0.2 ms (default) | 1 ms | 3 ms |
  | --- | ---: | ---: | ---: | ---: |
  | wake only, 1,500 a second | 4.4% | 5.0% | 2.8% | 2.4% |
  | wake only, 375 a second | 4.6–4.8% | 4.2% | 3.1% | 2.0% |
  | one datagram, 1,500 a second | 9.4–11.2% | 9.8% | 5.7% | 5.6% |
  | four datagrams, 375 a second | 8.6–9.7% | 7.6% | 5.7% | 4.8% |

  With 1 ms and more the steal time during the tests went from 3–8% to 0,
  and the slowest hundredth of the sends from 0.2–1 ms to 0.05–0.18 ms.

  Four alternating 150-second five-person calls on the deployed build. The
  laptop's uplink was losing so much that evening that the browsers paused
  their cameras, so all four carried audio only (about 265 packets a second
  in and 800 out), the same in each:

  | Idle driver | Container CPU | Host steal | Host idle |
  | --- | ---: | ---: | ---: |
  | none | 17.6%, 16.1% | 6.3%, 5.1% | 73.1%, 71.7% |
  | halt-poll, 2 ms | 11.4%, 11.6% | 1.4%, 1.6% | 81.9%, 81.1% |

  What that costs is not in those figures: the guest counts polling as idle
  time, the host does not. With 2 ms the vCPU polled for 18% of the time with
  nobody in the room and 64% during a call (on top of 19% of work); with 1 ms,
  5% with nobody in the room. Halt-poll lowers the figure the guest shows and
  the stalls, by using more of the physical CPU. Whether a provider minds is
  not something the guest can see.

  It was then left on at 1 ms, loaded at boot by a unit of its own
  (`haltpoll-idle.service`; `systemctl disable --now` undoes it). The share
  of time spent polling with nobody in the room depends on what else the
  host carries: three later samples read 11%, 13% and 17% while another
  service on the VPS was passing about 300 packets a second each way.

### The same VPS at its evening peak (December 13, 2026)

With the raw system calls deployed, halt-poll at 1 ms and the 0.75-CPU
limit. The laptop's path to the VPS lost a fifth of its packets while a call
ran (a ping during the call lost 10 of 50, none before it; the VPS's own
queues and sockets dropped nothing), so the browsers paused their cameras
again and the load was audio only, about 260 packets a second in and 770
out. Four alternating 150-second calls:

| Idle driver | Container CPU | Host steal | Throttled periods | Audio expired in the server's queue |
| --- | ---: | ---: | ---: | ---: |
| halt-poll, 1 ms | 35.6%, 31.0% | 45.0%, 39.7% | 37, 26 | 0.9, 0.3 a second |
| none | 34.3%, 31.0% | 40.0%, 33.1% | 28, 27 | 0.4, 0.5 a second |

- At the peak halt-poll changes nothing that can be measured: the gain of a
  third seen two nights earlier was at a quiet hour, when the host's steal
  time was 5–6% without it. With the host this busy the steal time is, if
  anything, a little higher with it.
- The hour matters more than any setting: this audio-only load took 11.6% of
  the vCPU at the quiet hour and 31–36% at the peak, with 33–47% steal.
- The server itself dropped audio in every run: packets that waited more
  than 80 ms in a listener's queue because the process did not run for that
  long. A five-minute call before these four expired 483 packets in two
  minutes while the container was throttled 41 times.

After that comparison halt-poll was removed from the VPS again (unit
deleted, module unloaded). Of the three host settings tried there, only the
reserved port range remains.

### What stalls the server on that VPS (December 13, 2026, late evening)

A probe outside the container, with no CPU limit, that sleeps 2 ms in a
loop and records how late it wakes:

| | Late by 5 ms or more | 20 ms or more | 40 ms or more | 80 ms or more | Worst | Steal |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| nobody in the room, 60 s | 331 | 11 | 2 | 0 | 55 ms | 26% |
| during a five-person call, 90 s | 1,907 | 214 | 31 | 2 | 101 ms | 53% |

- The whole vCPU is held back by the hypervisor, far more often while the
  guest is busy. A process that does almost nothing is stalled too, so it is
  not the server and not the container's limit.
- A busy loop got 75% of the vCPU in the same minutes (24% stolen), while
  the call, which wakes about a thousand times a second, lost over half. The
  host makes a vCPU that has halted wait for its next turn; the loss is per
  wake, which is the pattern a media server has.
- During the call's 150 seconds the guest counted about 6% of real work, 52%
  steal and 42% idle, and the container's figure, which includes the stolen
  time, read 36.9%. The server expired 3.1 audio packets a second.
- Across the 5-second samples of the four runs above, expired audio did not
  follow the container's throttling (61% of the samples with drops were
  throttled, 57% of those without) and followed steal only loosely (44%
  against 35%).

The server drops audio that waited more than 80 ms rather than deliver it
late, by design. On this host at its peak that threshold is crossed because
the vCPU is not run for that long, which no setting of the server or of the
guest changes.

The relay's raw calls were then checked on the deployed build with two
150-second calls back to back, the same audio-only load in each: with all
five participants relayed the container took 32.5% and the host counted
2,276 context switches a second; direct, 28.2% and 1,770. Before the raw
calls a direct call alone caused about 5,000.

## December 14, 2026: what wakes the server (local, one core)

Not measured on a VPS. The server pinned to one laptop core with
`GOMAXPROCS=1`, the five-browser call of the sections above on the loopback
interface (about 360 media packets a second in, 1,440 out), and a 5-second Go
execution trace in each run. A wake here is the scheduler's processor going
from idle to running.

Baseline, four runs: 664–904 wakes a second (mean 776) and 971–1,093
voluntary context switches a second across the server's threads. In the first
trace, by what ran first after each wake:

| Woken by | Wakes a second |
| --- | ---: |
| a datagram arriving | 407 |
| a NACK generator's 20 ms look (five peers, 250 timers a second) | 219 |
| nothing: the wake before a timer is due (see below) | 203 |
| a read deadline of the video loop's 100 ms poll (50 timers a second) | 31 |
| transport-cc feedback, every 100 ms for each peer (50 timers a second) | 29 |
| everything else (reports, sweeps, ICE, signaling) | about 15 |

- **A timer that finds the server idle wakes it twice.** The Go runtime
  waits for timers in whole milliseconds (`runtime/netpoll_epoll.go`, Go
  1.26): a wait of 19.7 ms is asked for as 19 ms, the server wakes 0.7 ms
  early with nothing to run, waits one more millisecond and wakes again. In
  the trace 203 wakes a second ran no goroutine and the wake after each came
  1.05 ms later (median).
- About 350 timers a second fire in this call, each peer's at the phase that
  peer joined at, against about 470 datagrams. Close to half of the wakes are
  for timers.
- The runs differ by a third with nothing changed, because a timer that
  falls where a packet has just woken the server costs no wake, and the
  phases differ from call to call.

Timers of one period on one phase for the whole process (`internal/tickgrid`)
fire in the same wake. Three or four runs of each build, interleaved:

| Build | Wakes a second (mean) | Voluntary context switches a second (mean) | CPU of the core |
| --- | --- | --- | --- |
| baseline | 664–904 (776) | 971–1,093 (1,009) | 1.92–2.07% |
| transport-cc feedback and sender reports on the grid | 653–808 (723) | 975–1,045 (1,002) | 1.89–1.98% |
| and the NACK generators' look | 559–573 (567) | 742–919 (815) | 2.09–2.15% |
| and the video loop's poll deadline | 467–532 (509) | 779–859 (824) | 2.00–2.15% |

- The feedback and report timers alone are within the baseline's own spread.
- With the NACK look on the grid the wakes fall by about a quarter and the
  context switches by about a fifth; with the poll deadline as well, wakes by
  about a third.
- The CPU of the laptop core does not fall, and reads a little higher in the
  last two rows. On that core a wake costs almost nothing; on the VPS above
  it is most of the cost. What these changes are worth there has to be
  measured there.
- Every run forwarded the same packet rates, decoded all four cameras at
  15 fps in every browser, lost no packet and dropped nothing in the server.

### The same change on the one-vCPU VPS

The VPS of the December 11–13 sections, at a quiet hour (22:00–23:00 UTC on
December 13, steal 4% with nobody connected). The last build of the table
above against the baseline, each as a second copy of the server beside the
deployed one (0.75-CPU limit, direct UDP, relay off), with the room of the
deployed one empty. Five browsers on the laptop, 150 seconds a call, the
builds alternating. As on the days before, the laptop's path lost so much
that the browsers paused their cameras: the load was audio only, about 255
packets a second in and 800 out, the same for both builds.

| Build | CPU of the server, by call | Mean | User / system | Server's context switches a second | Host's | Steal |
| --- | --- | ---: | --- | ---: | ---: | ---: |
| baseline | 18.1%, 17.5%, 17.1%, 18.2%, 17.6% | 17.7% | 10.7% / 7.0% | 758 | 2,396 | 12.0% |
| timers on the grid | 17.4%, 15.5%, 16.7%, 14.7% | 16.1% | 9.8% / 6.3% | 564 | 1,893 | 10.6% |

- About a tenth less CPU (9%), a quarter fewer context switches in the
  server and a fifth fewer on the host. The context switch counts did not
  overlap between the builds in any call; the CPU figures nearly do (17.4%
  against 17.1%), and steal, which the server does not control, was lower in
  the calls of the new build.
- Neither build was throttled more than twice in all its calls, and neither
  expired audio in its queues (one baseline call, 0.05 packets a second).
- Two calls, one of each build, did not get all five browsers into the room
  over the laptop's path and are not counted.
- Not measured: the evening peak, where a wake costs more.
- Both builds logged the same kinds of warnings, at join (a sender report
  before the DTLS handshake, an ICE role conflict) and at leave
  (`media_publication_read_stopped` with EOF, an RTCP stream that could not
  be opened), none during a call.

With cameras on, an hour later (23:05–23:40 UTC, steal 5–7%): three browsers,
the most the laptop's path carried without the cameras pausing (with four the
decoded frame rate halved). Each browser sent a camera at about 12 fps and
received the other two; about 200 packets a second in and 395 out. Four calls
of each build, alternating, 150 seconds each:

| Build | CPU of the server, by call | Mean | Server's context switches a second | Host's | Steal |
| --- | --- | ---: | ---: | ---: | ---: |
| baseline | 11.0%, 11.4%, 11.4%, 10.8% | 11.2% | 650 | 1,818 | 6.4% |
| timers on the grid | 11.0%, 10.2%, 9.8%, 10.0% | 10.3% | 516 | 1,624 | 5.4% |

- 8% less CPU and a fifth fewer context switches in the server, the same
  pattern as the audio-only calls.
- Video was the same for both builds: 34.0 against 34.7 frames a second
  encoded in all, 67.9 against 69.5 decoded. Every browser decoded both of
  the others' cameras in every 30-second report.
- The browsers lost 50–720 packets in 30 seconds while the laptop's path was
  lossy (calls 2–5, both builds) and 1–100 after it cleared (calls 6–8, both
  builds), so the repair path ran in both. Neither build expired audio or
  was throttled.

The deployed server, with nobody in its room after the update, used 0.017%
of the vCPU and woke once a second: a grid lane with no ticker sets no timer.

## December 14, 2026: the container's health check

The same VPS, nobody in the room, 120 seconds: the Docker daemon, containerd
and the container's shim used 1.70 s of CPU and the container's cgroup 0.98 s,
of which the server itself 0.01 s. That is 12 health checks (one every 10
seconds), about 220 ms each: every check starts a process in the container
(`wget` of `/health`), and starting it is the cost, not the request. At one
every 10 seconds that was 2.2% of the vCPU at every hour, with or without a
call, about a fifth of what the server itself took in a three-person call with
cameras.

The interval is now 30 seconds in the compose files and the image (0.7%).
Nothing acts on the status: Docker does not restart an unhealthy container,
and both installers wait for `/ready` with their own requests. What is slower
is the status `docker ps` shows: "healthy" up to 30 seconds after the start
instead of 10, and "unhealthy" after three failed checks, 90 seconds instead
of 30.
