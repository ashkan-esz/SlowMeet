# Options for a four-person room with two good and two bad links

Scenario: P1 and P4 on good or very good links (the `fast` tier, 20 mbit,
10 ms, no loss), P2 and P3 on bad links (`moderate` 200 kbit / 200 ms / 8 %,
`severe` 100 kbit / 300 ms / 12 %). Goal: the good pair keeps top quality to
each other, gets the best the bad pair can send, and the bad pair gets what
its links allow, with no added viewer delay.

Five analysts (server forwarding, client adaptation, test coverage, deferred
items, audio and signaling) proposed options, and one skeptic per lens
checked each claim against the code at `3ad84b0`. Scores are the skeptic's
corrected values: impact 1-5 (higher is better), effort and risk 1-5 (higher
is worse). Priority = 3 x impact - effort - risk.

## What the new scenario measured

`MEDIA_E2E_FOUR_SCENARIO=two-fast-two-bad sh scripts/test-four-person-e2e-netns.sh`,
two runs, both passed. Over the 30 s window with P2 moderate and P3 severe:

| Pair | Camera frames per second (baseline) | Audio: slices advanced of 30 | Longest audio gap (slices) |
| --- | --- | --- | --- |
| P1 from P4 | 15.0, 15.0 (15.0, 15.1) | 30, 30 | 0, 0 |
| P4 from P1 | 14.9, 15.0 (15.0, 15.0) | 30, 30 | 0, 0 |
| P1 and P4 from P2 (moderate) | - | 30, 29 | 0, 1 |
| P1 and P4 from P3 (severe) | - | 26, 27 | 1, 2 |

P1 and P4 held the top Automatic level in every sample, never paused, and
kept their peer connections. The bad participants' cameras and both fast
ladders recovered once the tiers were lifted. A slice is one second plus six
`getStats` reads, so it is a little over a second.

## Options, sorted by priority

| # | Option | Kind | Impact | Effort | Risk | Priority | Status |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | New e2e scenario `two-fast-two-bad`: P1/P4 on the fast tier, P2 moderate, P3 severe; hard asserts on the good pair's level, frames, audio and peer identity | test | 5 | 2 | 1 | 12 | implemented |
| 2 | Promote the clean-pair `expectStrict` checks in `mixed-quality-room` to hard asserts (needs strict runs first to measure pass rates) | test | 4 | 1 | 3 | 8 | done (non-simulcast checks) |
| 3 | Bound the good pair's audio gap and assert its peer identity during the impaired window | test | 4 | 3 | 2 | 7 | in #1 |
| 4 | Router test: two saturated and two healthy audio targets; the healthy pair gets every packet in order | test | 3 | 2 | 1 | 6 | implemented |
| 5 | Tighten `mixed-quality-room`: good pair at the top level in 90 % of samples, bad-sender cap in 90 % (not 60 %), bound cap changes | test | 3 | 1 | 2 | 6 | open: measure first |
| 6 | `source_quality` is not re-sent while steady, so after 5 s the viewer drops a steady bad sender's cap and asks for its high layer again; re-send it as a keepalive like `downlink_quality` | server | 3 | 2 | 2 | 5 | implemented (fix) |
| 7 | Opus RED for the bad senders' audio (listener loses 18-31 % of audio at 20 % upload loss) | audio | 4 | 4 | 3 | 5 | open: large |
| 8 | Go weaknet test: two clean and two impaired publishers with the e2e tier numbers (8 % and 12 %, limit 20) | test | 3 | 2 | 2 | 5 | implemented |
| 9 | Uplink-only variant: two bad publishers (`lossy-uplink`, `thin-uplink`), good pair on fast downlinks, with ladder asserts | test | 3 | 2 | 2 | 5 | open |
| 10 | Unit test: one `chooseSenderCameraLayers` decision with two good and two bad senders, stable over ticks | test | 2 | 1 | 1 | 4 | implemented |
| 11 | Signaling test: two stalled sockets next to two healthy clients | test | 2 | 2 | 1 | 3 | open |
| 12 | Switch simulcast layers at a keyframe (deferred item); helps up-switches only, holds the old layer meanwhile | server | 3 | 3 | 3 | 3 | open: borderline on delay |
| 13 | Let a clean-downlink receiver skip a flapping layer's recover window (up to 30 s on a lower layer of a bad publisher) | server | 3 | 3 | 4 | 2 | open: risk of keyframe ping-pong |
| 14 | Zero-loss, thin, delayed uplink case with camera-layer and cap asserts | test | 2 | 2 | 2 | 2 | open |
| 15 | Keep a late resend that lands while the next frame is assembling (`videoFrameBuffer.add`) | server | 2 | 2 | 2 | 2 | open: unmeasured |
| 16 | Direct unit test for `audioRebase.gapTicks` | test | 1 | 1 | 1 | 1 | open |
| 17 | Server-side layer ceiling for a lossy receiver, so its PLIs stop reaching the layer good viewers share | server | 2 | 3 | 3 | 0 | open: duplicates the client cap |
| 18 | Per-receiver audio cap for thin downlinks | audio | 2 | 4 | 4 | -2 | open: DTX already covers silence |
| 19 | Separate repair queue (deferred item) | server | 1 | 3 | 3 | -3 | not worth it here |

## Rejected

| Option | Why |
| --- | --- |
| Check the good participant's step-downs in old findings | Those runs predate B14 and B15; after the fixes the fast participant holds the top level. |
| Subtract only the sender-uplink share of own-link loss | Already fixed as B14. |
| Drop judgement ignoring a sender's delay and jitter | Not reachable: with zero own loss the drops never reach the layer choice. |
| Cap a sender by its measured capacity | The proposed signal is the one B27 already measured and left. |
| Longer Opus packets (ptime 40/60) | Adds packetization delay for every viewer. |
| Keep Opus RED deferred | A no-change decision, not an option. |
