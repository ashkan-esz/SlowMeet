# Options for a four-person room with two good and two bad links

Scenario: P1 and P4 on good or very good links (the `fast` tier, 20 mbit,
10 ms, no loss), P2 and P3 on bad links (`moderate` 200 kbit / 200 ms / 8 %,
`severe` 100 kbit / 300 ms / 12 %, or the upload-only `lossy-uplink` and
`thin-uplink`). Goal: the good pair keeps top quality to each other, gets the
best the bad pair can send, and the bad pair gets what its links allow, with
no added viewer delay.

Two rounds. In each, five analysts proposed options and one skeptic per lens
checked each claim against the code (round 1 at `3ad84b0`, round 2 at
`bb7883b`). Scores are the skeptic's corrected values: impact 1-5 (higher is
better), effort and risk 1-5 (higher is worse). Priority = 3 x impact -
effort - risk.

## What the scenarios measured

`MEDIA_E2E_FOUR_SCENARIO=<name> sh scripts/test-four-person-e2e-netns.sh`.
Every run below passed. A slice is one second plus the `getStats` reads, so a
little over a second.

`two-fast-two-bad` (P2 moderate, P3 severe, both directions):

| Pair | Camera frames per second | Audio: slices advanced of 30 | Longest audio gap (slices) |
| --- | --- | --- | --- |
| P1 from P4, P4 from P1 | 14.9 to 15.0 (baseline 15.0) | 30 in every run | 0 |
| P1 and P4 from P2 (moderate) | 0.0 to 0.1, camera paused | 29 to 30 | 0 to 1 |
| P1 and P4 from P3 (severe), round 1 code | 0.1, camera paused | 26, 27, 29, 26 | 1 to 2 |
| P1 and P4 from P3 (severe), with audio priority | 0.1, camera paused | 29, 30, 28 to 29 | 0 to 1 |

`two-fast-two-bad-uplinks` (P2 `lossy-uplink` 10 %, P3 `thin-uplink` 300 kbit /
8 %, downloads clean), two runs: the good pair 15.0 fps both ways; from P2
14.9 to 15.0 fps, from P3 7.1 to 7.9 fps; every audio pair 30 of 30 slices
with no gap.

`two-fast-two-bad-simulcast` (simulcast on, 360p cameras sending 180 px and
360 px layers): see the round 2 notes below.

P1 and P4 held the top Automatic level in every sample, never paused, kept
their peer connections, and were never capped by each other. The bad
participants' cameras and both fast ladders recovered once the tiers were
lifted. `mixed-quality-room` passed 6 of 6 strict runs before its clean-pair
checks were made hard asserts, and 2 of 2 after.

## Round 3: master `e2bbf93`, 10 December

The same scenarios on master after about 185 more commits (B29 to B39,
`networkPriority` taken out again by B33, remote senders judged without the
viewer's own download loss). `make check` passed and all 8 live runs passed:

| Scenario | Runs | Good pair, camera fps | From the moderate sender (P2) | From the severe or thin sender (P3) |
| --- | --- | --- | --- | --- |
| `two-fast-two-bad` | 2 | 15.0 both ways | camera 0.0 to 0.2 fps (paused); audio 30 of 30 | camera 0.1 fps (paused); audio 27, 27 of 30, longest gap 1 to 2 |
| `two-fast-two-bad-uplinks` | 2 | 15.0 both ways | camera 15.0 fps; audio 30 of 30 | camera 10.9, 14.9 fps; audio 30 of 30 |
| `two-fast-two-bad-simulcast` | 2 | 15.0 both ways, 180 px and 360 px layers | camera 0.0 fps (paused), capped in 26 to 28 of 30 samples; audio 30 of 30 | camera 0.0 fps (paused), capped in 23 to 27 of 30; audio **18** and 29 of 30, longest gap **4** and 1 |
| `mixed-quality-room` | 1 | P1 244, P4 242 frames | 28 frames | 23 frames |
| `simulcast-mixed-room` (strict) | 1 | passed | | |

The good pair is untouched in every run. What is left is on the bad side:
the moderate sender still pauses its camera (#5), and the severe sender's
audio dropped to 18 of 30 slices with a 4-slice gap in one simulcast run;
the scenario passed because its bar for a bad sender's audio is half the
slices.

### Open options, sorted

Numbers are the item numbers of the full table below; #31 and #32 are new.

| Priority | # | Option | Kind | Impact / effort / risk | Next step |
| --- | --- | --- | --- | --- | --- |
| 9 | 31 | The severe sender's audio reached the good pair in 18 of 30 slices with a 4-slice gap in one of two simulcast runs (27 to 30 in the other six runs). Whether two layers starve the audio on a 100 kbit upload, or the run was an outlier, is not known | audio | 4 / 2 / 1 | Run `two-fast-two-bad-simulcast` 6 to 8 times and compare P3's audio and outbound video with the non-simulcast scenario |
| 6 | 5 | The moderate sender (200 kbit both ways, 8 %) pauses its camera on its bad download, so the good pair gets 0 to 0.2 fps; a sender whose loss is only on the upload keeps 15 fps | client | 4 / 3 / 3 | Pause on send-path trouble only, or keep the floor flowing while the upload estimate carries it; measure audio loss with B33's method before keeping it |
| 6 | 32 | Raise the bar for a bad sender's audio in the `two-fast-two-bad` scenarios from half the slices to about 24 of 30 with a gap of at most 3, so a drop like #31 fails | test | 3 / 1 / 2 | After #31's runs show the normal range |
| 6 | 7 | Tighten `mixed-quality-room` (good pair at the top level in 90 % of samples, bad-sender cap in 90 %, bound cap changes) | test | 3 / 1 / 2 | The cap checks run only with simulcast |
| 5 | 9 | Opus RED for the bad senders' audio | audio | 4 / 4 / 3 | Deferred by the user |
| 3 | 16 | A floor that leaves room for audio on a 100 kbit upload | client | 3 / 3 / 3 | B31 and B33 measured that the floor's 90 kbit, not its frame rate, is what protects the audio |
| 3 | 17 | Lower the floor's audio cap from 24 to 16 kbit | audio | 2 / 1 / 2 | Needs a listening check |
| 3 | 19 | Switch simulcast layers at a keyframe | server | 3 / 3 / 3 | Borderline on delay |
| 3 | 20 | Count signaling frames per receiver in `two-fast-two-bad` | test | 2 / 2 / 1 | |
| 2 | 22 | Let a clean-downlink receiver skip a flapping layer's recover window | server | 3 / 3 / 4 | Risk of keyframe ping-pong |
| 2 | 23 | Zero-loss, thin, delayed upload case with camera-layer and cap asserts | test | 2 / 2 / 2 | |
| 2 | 24 | Keep a late resend that lands while the next frame is assembling | server | 2 / 2 / 2 | Check whether B30 to B39 changed it |
| 0 | 26 | Server-side layer ceiling for a lossy receiver | server | 2 / 3 / 3 | Duplicates the client cap |
| 0 | 27 | Charge repair bytes outside the publication-wide pacer | server | 2 / 3 / 3 | |
| 0 | 28 | Measure the worsening-relay flap rate of `source_quality` | signaling | 1 / 2 / 1 | |
| -2 | 29 | Per-receiver audio cap for thin downlinks | audio | 2 / 4 / 4 | DTX already covers silence |

## Options, sorted by priority

| # | Option | Kind | Impact | Effort | Risk | Priority | Status |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | E2E scenario `two-fast-two-bad`: hard asserts on the good pair's level, frames, audio and peer identity | test | 5 | 2 | 1 | 12 | done (round 1) |
| 2 | Make the clean-pair `expectStrict` checks in `mixed-quality-room` hard asserts | test | 4 | 1 | 3 | 8 | done (round 2, the checks that run without simulcast) |
| 3 | Assert in `two-fast-two-bad` that the bad pair's cameras reach the good pair (frames advance, or the tile is marked paused or degraded) | test | 4 | 1 | 3 | 8 | done (round 2) |
| 4 | Bound the good pair's audio gap and assert its peer identity through the impaired window | test | 4 | 3 | 2 | 7 | done (round 1) |
| 5 | A moderate link (200 kbit both ways, 8 %) pauses its own camera: the good pair gets 0.1 fps from P2, against 15 fps from a sender whose loss is only on the upload. The pause follows the download (`shouldPauseVideo` on critical own-link samples at the floor), while the upload could carry the 90 kbit floor | client | 4 | 3 | 3 | 6 | open: found in round 2 |
| 6 | Router test: two saturated and two healthy audio targets | test | 3 | 2 | 1 | 6 | done (round 1) |
| 7 | Tighten `mixed-quality-room` further: good pair at the top level in 90 % of samples, bad-sender cap in 90 % (not 60 %), bound cap changes | test | 3 | 1 | 2 | 6 | open: the cap checks run only with simulcast |
| 8 | `source_quality` was not re-sent while steady, so after 5 s viewers dropped a steady bad sender's cap | server | 3 | 2 | 2 | 5 | done (round 1 fix) |
| 9 | Opus RED for the bad senders' audio | audio | 4 | 4 | 3 | 5 | deferred by the user |
| 10 | Go weaknet test: two clean and two impaired publishers at the e2e tier numbers | test | 3 | 2 | 2 | 5 | done (round 1) |
| 11 | Upload-only variant `two-fast-two-bad-uplinks` | test | 3 | 2 | 2 | 5 | done (round 2) |
| 12 | Simulcast variant `two-fast-two-bad-simulcast`: the good peer is never capped | test | 3 | 2 | 2 | 5 | done (round 2) |
| 13 | Audio sender `priority` and `networkPriority` "high" | audio | 2 | 1 | 1 | 4 | done (round 2); severe-sender audio 26-29 of 30 slices before, 28-30 after, in few runs. `networkPriority` was taken out again: on a full link shared by three senders it raised the audio lost from 10 % to 18 % (`docs/network-testing.md`, B33) |
| 14 | Unit test: one sender-cap decision with two good and two bad senders | test | 2 | 1 | 1 | 4 | done (round 1) |
| 15 | Test: a stalled receiver cannot delay the refresh-tick relays | test | 2 | 1 | 1 | 4 | done (round 2) |
| 16 | Video floor that leaves room for audio on a 100 kbit upload (the floor is 90 kbit video + 24 kbit audio, about 137 kbit on the wire) | client | 3 | 3 | 3 | 3 | open |
| 17 | Lower the floor's audio cap from 24 to 16 kbit | audio | 2 | 1 | 2 | 3 | open: needs a listening check |
| 18 | Signaling test: two stalled sockets next to two healthy clients | test | 2 | 2 | 1 | 3 | done (round 2) |
| 19 | Switch simulcast layers at a keyframe (deferred item) | server | 3 | 3 | 3 | 3 | open: borderline on delay |
| 20 | Count signaling frames per receiver in `two-fast-two-bad` | test | 2 | 2 | 1 | 3 | open |
| 21 | Keepalive in a mixed case (some values measured, others from the sender's own report) kept a stale self-report fresh | signaling | 2 | 2 | 2 | 2 | done (round 2 fix) |
| 22 | Let a clean-downlink receiver skip a flapping layer's recover window | server | 3 | 3 | 4 | 2 | open: risk of keyframe ping-pong |
| 23 | Zero-loss, thin, delayed upload case with camera-layer and cap asserts | test | 2 | 2 | 2 | 2 | open |
| 24 | Keep a late resend that lands while the next frame is assembling | server | 2 | 2 | 2 | 2 | open: unmeasured |
| 25 | Direct unit test for `audioRebase.gapTicks` | test | 1 | 1 | 1 | 1 | done (round 2); a gap over 2^32 ticks (about 24.8 h at 48 kHz) wraps below the floor, harmless at reconnect timescales |
| 26 | Server-side layer ceiling for a lossy receiver | server | 2 | 3 | 3 | 0 | open: duplicates the client cap |
| 27 | Charge repair bytes outside the publication-wide pacer | server | 2 | 3 | 3 | 0 | open |
| 28 | Measure the worsening-relay flap rate of `source_quality` | signaling | 1 | 2 | 1 | 0 | open |
| 29 | Per-receiver audio cap for thin downlinks | audio | 2 | 4 | 4 | -2 | open: DTX already covers silence |
| 30 | Separate repair queue (deferred item) | server | 1 | 3 | 3 | -3 | not worth it here |

## Round 2 notes

- The first simulcast runs failed in the test, not the app: P4's tile was
  re-bound from P1's 180 px layer track to its 360 px track during the
  baseline, which reloads the `<video>` element and restarts its frame
  counter, so the difference of two reads went negative. P4 decoded about
  15 fps on the new track throughout. The scenario now adds frames per track
  across one-second samples (`tileVideoFrameGain`).
- The layer check of the simulcast variant reads the good pair's layers only
  after their Automatic ladders reach the top level; before that the camera
  sends one small layer.

## Rejected

| Option | Why |
| --- | --- |
| Check the good participant's step-downs in old findings | Those runs predate B14 and B15; after the fixes the fast participant holds the top level. |
| Subtract only the sender-uplink share of own-link loss | Already fixed as B14. |
| Drop judgement ignoring a sender's delay and jitter | Not reachable: with zero own loss the drops never reach the layer choice. |
| Cap a sender by its measured capacity | The proposed signal is the one B27 already measured and left. |
| Longer Opus packets (ptime 40/60) | Adds packetization delay for every viewer. |
| Resume hysteresis after an automatic video pause | No cycling measured; the pause and resume bands are already apart. |
| Replay the bad participant's ladder at the real tier numbers | Already in `scripts/test-room-network-scenarios.js`. |
| Repair packets starving complete frames in the shared queue | The queue-full drops are measured and stay at zero. |
| Rate-limit relayed NACKs from a lossy receiver | Would delay repairs for that receiver; B8 already limits relays to mailbox-dropped packets. |
