# Network impairment testing

SlowMeet should be tested with two or more browsers while applying impairment
to the client network namespace or interface. These commands require Linux
`iproute2` and usually root privileges.

Two automated suites cover the weak-network guarantees without touching any
host interface:

- `make test-weaknet` runs the Go integration suite (`//go:build weaknet`)
  inside a disposable network namespace: real peer connections over shaped
  loopback assert that audio survives what starves video, loss is repaired
  through NACK, and recovery is immediate once the impairment lifts. The
  suite also covers an inconsistent link (three impairment cycles with the
  repair loop re-engaging in each window), a pure rate bottleneck (rate
  shaping with a small queue limit, where congestion — not injected loss —
  produces the drops that video must absorb before audio), a cold join whose
  handshakes establish under per-participant tiers with no clean state, and a
  total blackout on one subscriber's port that freezes its media while the
  rest of the room flows and resumes on the same connection after the lift.
- `make test-media-e2e-netns` runs the browser network profile in the same
  kind of namespace: impairment measurement and recovery, the severe 100 kbps
  profile (video yields before audio), and a signaling reconnect whose
  resumed session must survive impairment.
- `make test-media-e2e-four-netns` runs the four-person mixed-quality room:
  P1/P4 stay clean while P2 sees 200 kbit/200 ms/8% loss and P3 sees
  100 kbit/300 ms/12% loss (loss values sit above the client's poor/critical
  thresholds so the adaptation reaction is deterministic on any machine),
  applied per participant by classifying each browser's ICE UDP port into
  per-tier `tc` classes. The scenarios assert that audio
  keeps moving for everyone, each participant's degradation stays theirs, and
  a clean participant's screen share reaches the impaired viewers. The suite
  also covers the inconsistent, slow, and reconnection cases in the same
  four-person room:

  - `fluctuating-link` — the moderate tier arrives, lifts, and returns; every
    impaired window degrades the impaired camera while the clean pair stays
    live, and every lift recovers it before the next window.
  - `slow-bandwidth-room` — a rate-only `capped` tier (150 kbit/50 ms/0%
    loss) congests through queueing instead of injected loss; audio survives
    the standing queue, the capped participant's video trails the clean pair,
    and degradation stays owned by the capped link.
  - `reconnect-under-impairment` — an impaired participant's signaling socket
    is closed mid-impairment; the token resume restores the seat and media
    while the link stays degraded and the rest of the room keeps flowing.
  - `ice-restart-under-impairment` — an impaired participant's manual ICE
    restart renegotiates in place with no signaling reconnect.
  - `reconnect-after-expiry-under-impairment` — a killed impaired browser
    frees its seat after the grace window and the fresh rejoin re-establishes
    media while the impairment is still armed.
  - `cold-join-under-impairment` — all four browsers join while three tiers
    (moderate/severe/capped) are already armed: ICE gathering, DTLS, and the
    first media seconds happen under impairment, degradation stays per-tier
    on links that never knew a clean state, and the clean sender's camera
    still reaches the capped receiver.
  - `blackout-and-recovery` — a `blackout` tier (100% loss) severs one
    participant's media mid-call while the signaling WebSocket stays alive:
    the room keeps flowing, the impaired participant's video intake collapses
    on the clean observer while an unimpaired sender's keeps advancing, and
    the client's own recovery machinery restores media after the lift
    without a reload.
  - `all-distinct-qualities` — all four participants sit on different tiers
    at once (clean/moderate/severe/capped): audio advances everywhere, the
    severe camera yields on the clean observer, the capped receiver's view of
    the clean camera either trickles through the cap or shows the visible
    degradation reaction, and every camera recovers on lift.
  - `impaired-sharer-screen-share` — the inverse of the clean-sharer case:
    the share owner's own uplink is impaired while every viewer is clean; the
    lease survives a starving owner, the sharer keeps sending, and every
    viewer decodes the share again once the window lifts.
  - `delay-and-jitter-links` — the two degradation shapes no rate/loss tier
    covers, both as own-path contracts (each participant's media rides one
    client↔SFU connection, so remote tiles only see per-stream loss): a
    pure-latency link (RTT ≈ 350 ms, poor but not critical) turns the
    participant's own chip poor while video keeps decoding at full rate, and
    does not lower the ladder while the upload has room, and a jitter-only link crosses the 50 ms jitter
    bar and steps the ladder without suspending video; the clean pair's
    chips stay unaffected, and the ladder climbs back from the floor on
    transport health once the tiers lift.
    Policy-level only (`scripts/test-room-network-scenarios.js`): a phone
    hotspot measured on 2026-12-21 (110 ms floor, round trip wandering
    130-300 ms, 10-45 ms jitter, no loss) read transport-healthy in about a
    quarter of its samples, so a ladder at the floor, or a camera paused after
    a short outage, never came back. The ladder and the pause recovery now
    also accept a "steady" streak (no loss, nothing past the poor bars, round
    trip and jitter each dipping under the healthy bar at least once) at three
    times the healthy count. The replay of that trace spent 454 of 538 s at
    the floor before and 185 s after; a round trip that stays up between the
    bars still never climbs. Over the hotspot itself, three alternating
    3-minute two-camera runs against fin averaged level 1.07 against 0.67,
    with no rise in concealed audio.
    The same hotspot also leaves whole TCP connections dead: on 2026-12-25, 3
    of 10 first visits had not loaded after 15 s, and one of eight downloads
    hung from fin and from GitHub alike. `web/js/load-watchdog.js`, inlined in
    the page, reloads it when a second request for a missing file overtakes
    the first (`scripts/test-load-watchdog.js`). In Chrome, with the first
    connection frozen by a proxy, the page was ready in 4.3 s instead of
    never; on links shaped to 60, 100 and 250 kbps it was never reloaded and
    loaded as fast as before (within 0.3 s). Scripts and stylesheets are
    requested by content version and kept for good, so a return visit makes
    about 5 requests instead of 43.
    A phone that changes network while the page loads fails its requests
    instead (`ERR_NETWORK_CHANGED`), and the page then ran without the failed
    scripts and could not join. It is now reloaded once the failed file can
    be fetched.
    The signaling WebSocket dies the same way, and nothing noticed: with it
    frozen by a proxy, a page stayed on "Joining meeting…" for the 90 s it
    was watched, and a call never found out that its chat and controls were
    gone. `web/js/dead-connection.js` (`scripts/test-dead-connection.js`)
    gives a join 8 s for its first answer (12, 18 and 25 s on the retries)
    and then starts it again on a new connection. A retry carries the same
    `join_id`, so when only the reply was lost it takes over the session
    already made. In a call the page sends `ping` after 10 s of silence. It
    replaces the connection only when the server has not answered for 8 s
    and a second connection, opened then, gets through, because the
    replacement restarts audio and video too. With the proxy a frozen join
    connected after 8.3 s, and a call was whole again about 25 s after the
    freeze. Loss alone does not cause this: 24 of 24 joins worked at up to
    25% random loss before the change, and 12 of 12 on bad links after it.
    A screen share on a slow link failed for another reason, its first
    1920x1080 keyframe. On 700 kbps shared by both directions (150 ms round
    trip) viewers saw nothing for 12 to 24 s, with 0, 5 and 10% loss alike.
    A share now starts at about 360 lines unless the browser's upload
    estimate is known to be higher (`startLines` in
    `web/js/screen-share-adaptation.js`), and grows with the estimate or,
    on a quiet link, one size at a time. The first frame came after 4 s at
    all three loss rates. On a fast link, a share with no camera before it
    is full size within 4 s; on a 400 kbps upload it reaches 1280x720 after
    about 30 s. Each size is on trial for 15 s and goes back when viewers
    keep asking for a new picture. Still open: the estimate says nothing
    about a viewer's own slow download. With a fast sharer and one viewer on
    400 kbps the picture grows to full size, stalls for about 24 s and comes
    back small.
    Voice and cameras on such links, measured on 2026-12-25 between a slow
    participant (190 ms round trip with 25 ms of jitter, real speech) and one
    on a fast link, three pairs of runs each:
    - Voice only, 100 kbit: the fast side sent 96 kbps of voice for the whole
      call; the listener lost 26% of the packets, missed 5.4 to 5.9% of the
      sound and had a round trip of a second. `viewers_overloaded` now also
      says `listeners_overloaded`, which lowers an Automatic voice to 48, 32
      and 24 kbps (`createVoiceCap`), and a voice-only call stays at 48 kbps
      while the browser's estimate is under 200 kbps (`createVoiceOnlyHold`;
      not on a link that has carried the full voice, as one short
      disturbance leaves the estimate low on a fast link too):
      nothing missing either way, round trip 0.3 s. Not below 24 kbps, where
      Opus stops sending FEC.
    - Two cameras, 250 kbit with 3% loss: the fast side climbed into the same
      overload about every 35 s, and the slow side's camera was paused and
      stayed off, because every way back needed under 1% loss. A level that
      failed on a full link now waits 20 to 120 s before the next try
      (`levelWaits`), the download's own queue no longer pauses the camera
      (`roundTripWithoutDownloadQueue`), and a paused camera returns after
      15 s with up to 5% loss (`createPauseRecovery`). The slow side's
      camera showed 4.8 to 9.9 frames a second instead of mostly 1 to 5.
      The voice did not change (about 1% missing), nor did the fast side's
      picture (20 to 28 s of 90 frozen).
    - Temporal layers were tried against those freezes and not built. With
      VP9 at 700 kbit and 5% loss, L1T2 cut the frozen time from 21-25 s to
      9-11 s of 60 and L1T3 to 5-9 s, at about 13 and 12 instead of 15
      frames a second. But without loss the time from a frame's arrival to
      its display rose from 42-46 ms to 94 ms (L1T2) and 90-145 ms (L1T3),
      which every viewer would pay on every link (two 45 s runs each).
    - Early resends (`internal/webrtc/early_resend.go`): a video packet is
      sent a second time after 25 ms on a download that loses packets and
      has room, so a loss costs no round trip. Frozen time of the video in
      90 s, before and with them: 28 s and 3 to 8 s at 700 kbit with 5%
      loss, 21 s and 14 to 16 s at 550 kbit with 3%, 21 s and 10 s at
      2 Mbit with loss in bursts. The voice buffer (about 95 ms) and the
      missing voice stayed as they were, and the time from arrival to
      display fell from about 95 to 50 ms at 700 kbit. The copies nearly
      double the video sent to that viewer, up to 500 kbps more. They start
      about 30 s into a call, once enough packets were timed.
      They must not start where they do not fit: at 400 kbit even one to two
      seconds of trying, or a burst of 8 kB to measure the room, grew the
      browser's voice buffer from 100 to 170 ms for a minute. The room is
      therefore measured on the video's own packets
      (`downlinkMeter.pairRate`: 363 to 385 kbit read on the 400 kbit link,
      231 to 245 on 250, 500 to 608 on 700), and on 400 and 250 kbit no copy
      is sent. `slowmeet_nack_resends_total{result="early"}` counts them.
    - A phone hotspot without loss, measured on 2026-12-25 with 700 pings at
      100 ms: round trip 120 ms at least, 264 median, 490 at p90, 1288 at
      most; nothing lost or reordered, but packets held back for 85 to
      400 ms and then delivered together. Replayed with netem's `slot` and
      stalls of 250 to 950 ms every 2.5 to 8 s, with 2 mbit of room, the
      ladder took the delay for a full link: level 0, 28 to 46 kbps of voice
      and 10 to 14 frames a second in the worst of three runs. Delay of the
      own path alone no longer steps the ladder down while the browser's
      estimate is 1.5 times what is sent or more (`uploadHasRoom`,
      `createOwnDelayMemory`): level 3, 96 kbps and 15 frames throughout. On
      links of 180 to 300 kbit the estimate falls to what is sent and the
      ladder steps down as before. What stays: a listener misses about 1% of
      the voice in the stalls, and the browser's voice buffer grows to 350
      to 450 ms.
    - Camera calls of 2 to 4 from the moment of joining, 2026-12-28, on the
      same links. Clean links: the first picture after 1 s, the top level
      after 4 s, nothing missing. On the hotspot the first picture comes after
      1 to 2 s, but 10 of 35 participants in rooms where all were on one sent
      less than 70 kbps of voice over the call, some 24 kbps for 50 s: at the
      lowest level a camera and voice send 110 kbps, which held the estimate
      at 120 to 240. The rule for a shared screen below now counts for a
      camera too: 3 of 35, 87 instead of 78 kbps on average, and 2 instead of
      9 s at the two lowest levels after the first 15 s, with the same missing
      voice (0.8%) and buffer (about 500 ms). Uploads of 130 (12 runs), 180
      and 300 kbit (4 each) are no worse. On an upload that falls to 60 or 90
      kbit for 15 s the missing voice is the same and the buffer 9 to 16%
      larger (6 runs each). Tried and not kept: stopping at "normal" when only
      the others' packets jitter, which changed nothing.
    - A link with almost no capacity for half a minute, 2026-12-30. The same
      hotspot answered after 0.5 to 9 s for a minute, with 1.4% lost, and was
      fine (40 ms) minutes later. Replayed as 10 to 200 kbit each way, new
      every 2 s, for 30 s in calls of 2 to 4. The quality level came back
      within about 20 s, but the voice sent to the person on that link stayed
      at 24 to 48 kbps: the voice cap waited 30 s per step and 120 s for the
      last. Now, when the listeners carried the uncapped voice for 30 s before
      the overload, it waits 10 s per step and 40 s for the last, until one
      raise fails (`voiceCapPassingSamples`). In the 45 s after the spell the
      others sent 78 instead of 38 kbps on average, with a buffer of 295 and
      313 ms (5 pairs of calls). Downloads that were 100 or 150 kbit from the
      start keep the usual waits: shortening those too raised the buffer on
      100 kbit from 183 to 572 ms. A download that turns thin for good, to
      100 kbit, gets its first failed try at the full voice after about 60
      instead of 180 s, which fills the buffer once more for some 20 s; the
      waits after that are the usual ones.
    - A hotspot that also loses packets, 2026-12-30. That night it lost 2 to
      3% at random (round trip 235 ms median, 870 at most). Replayed in calls
      of 2 to 4 with 1 to 2% lost each way, 35 of 36 participants sent less
      than 50 kbps of voice over the call, though the estimate was 260 to 570
      kbps for the 115 sent: two chance samples over 5% stepped the ladder
      down, and the climb wants many under 1%. That is loss of the download,
      which sending less does not mend. Now it does not count for the ladder,
      up to 10%, while the upload has room and the estimate is 220 kbps or
      more (`ladderLossPct`): 10 of 36 under 50 kbps, 71 instead of 36 kbps
      on average, voice alone included, with the same missing voice (1.1%)
      and buffer (about 475 ms). Those still low started with a collapsed
      estimate and were climbing. Uploads of 130, 180 and 300 kbit, and of 60
      and 100 kbit with voice alone, all with 3% loss, stay at the levels they
      had. The bar of 220 is needed: without it voice alone on 100 kbit
      climbed, with a buffer of 134 instead of 99 ms. An upload that falls to
      60 or 90 kbit for 15 s with 2% loss (6 pairs) had 4.6 instead of 3.7%
      missing and a buffer of 715 instead of 600 ms, as more was being sent
      before the fall; pairs without loss, where nothing changed, differ as
      much.
    - A link that freezes, 2026-12-29. In the evening the same hotspot passed
      nothing at all for about 10 and 18 s, then delivered almost everything
      it had held back (pings of up to 18.8 s, 0.7% lost). Replayed in calls
      of 2 to 4: the connection survives 18 s and the voice is back within a
      second or so, but the ladder had gone to the lowest level and climbed
      from there, although the estimate was back at 400 to 450 kbps at once.
      Now a silence of 3 s or more counts as a freeze and not as a full link,
      on which packets keep coming, and the level and the camera go back to
      what they were once a fresh round trip is under the critical bar
      (`createFreezeMemory`). Paired calls with freezes of 8 to 18 s, 43
      people on the hotspot each: about 65 instead of 33 kbps of voice sent
      in the 40 s after it, the own camera back after about 2 instead of 4 s,
      the same missing voice (about 1.8%) and voice buffer (about 570 ms). 14
      listeners on fast links: buffer 290 instead of 269 ms and 0.7 instead
      of 0.6% missing, within the spread between calls. On uploads
      that fall to 60 or 90 kbit for 15 s it never acted (3 runs).
    - A camera left at half its frame rate, 2026-12-29, in calls of 2 to 4 on
      the same links. After a stall some senders on the hotspot encoded
      exactly every second frame, 7 to 8 a second at the top level, for the
      rest of the call. The camera still gave 15, the estimate stayed at 410
      to 450 kbps, and the encoder's target had halved with
      `qualityLimitationReason` "none". That is how Chromium's congestion
      window pushback would act (inferred, its source was not read). Any
      write of a changed `maxBitrate` lifts it within a second, so
      `createSkippedFrameWatch` does that after 3 such seconds, while the
      upload has room, and waits 10 to 80 s before the next one. Paired
      calls, people on the slow side stuck for more than 8 s: hotspot 1 of 32
      before and 0 of 32 after; hotspot with 20 s in which packets are held
      for 200 to 1300 ms (the real link had round trips up to 2.6 s that day)
      5 of 24 and 2 of 24. Those two had estimates of 126 and 213 kbps in the
      spell, where the watch rightly does nothing. Missing voice
      and voice buffer are the same, on uploads of 130, 180 and 300 kbit too
      (2 runs each).
    - Rooms of 2 to 4 with voice, cameras and a shared screen, 2026-12-27, on
      clean links and with one or all on the replayed phone hotspot. Clean
      links: no voice missing, 23 to 37 ms of voice buffer, 15 frames a second.
      Hotspot: 0.1 to 4% of the voice missing in the stalls, 15 frames a
      second, but whoever shared a screen from it was often left at the lowest
      level with 24 kbps of voice. A still screen sends 8 kbps, which held the
      browser's estimate at 167 kbps, under the 220 that count as poor. The
      estimate is now ignored during a share while it is 1.5 times what is
      sent or more (`sendEstimateForVerdict`). Voice sent by the sharer, 10
      calls: 54 to 83 kbps on average, and the screen 1060 to 1470 wide, with
      the same buffer and missing voice for the others. On uploads of 130, 180
      and 300 kbit: 24 to 35, 40 and 51 kbps, the buffer not larger, 0.4%
      missing at 130 where there was none. On an upload that falls to 60 kbit
      for 15 s during a share the others miss 19 instead of 15%, with half
      the buffer; at 90 kbit there is no clear difference (5 runs each).
      Tried and not kept: ignoring the estimate whenever the round trip is
      calm gave 93 kbps on the hotspot but doubled the buffer at 130 and 180
      kbit; asking for 3 times what is sent helped little.
    - An upload that collapses under a camera, 2026-12-26. The round trip is
      known only once its answer is back, 2 to 10 s later, and the ladder
      then went down a level at a time: the camera paused 5 to 15 s after the
      fall. Now a check unanswered for 2 s beside an estimate under 220 kbps
      sets the lowest level and pauses the camera at once (`createAnswerWait`,
      `uploadCollapsed`). Local calls, an upload falling for 15 s, voice
      missing for the listener during the fall: 90 kbit 20 to 18%, 60 kbit
      29 to 25% (12 runs each), 40 kbit with 20% loss 41 to 37% (9 runs). The
      picture is gone for 2 to 4 s longer, and the voice buffer is up to 10%
      larger during the fall and about 10% smaller after it. Most of what is
      still missing was queued in the first 2 to 4 s. With stalls of 250 to
      950 ms and of 500 to 3000 ms it never paused the camera (10 runs). A
      shared screen is left out: at 90 kbit it went from 9 to 16% missing.
    - Tried and not kept, 2026-12-26: a shared screen that slows down to
      40 kbps and 3 frames a second instead of stopping with the protect-audio
      pause. Local calls with a 1080p screen, 3 or 4 runs each, on an upload
      that falls to 40 to 90 kbit for 15 s and heals, or stays there for 60 s.
      Slowing down before pausing left the listener's voice buffer at about
      1750 ms instead of 320 after a fall to 60 kbit. Pausing at once and
      coming back slowly, once three samples in a row were usable, cut the
      time without a new picture from 22 to 11 s after a fall to 90 kbit and
      from 24 to 18 s after one to 60. But on an upload that stays at 90 kbit
      every return costs a whole picture: the voice buffer went from 800 to
      1320 ms and the missing voice from 6 to 10%, for a frame or so per try.
      The pause itself is not the main cost: with 40 to 60 kbit a listener
      misses 25 to 50% of the voice during the fall in every version, most of
      it before the pause starts.
    - The same test with the fake beeping microphone, or with both
      directions in one queue, says little about voice: FEC repairs speech
      (9% lost, 1.5% missing) and does nothing for the beep.
  - `all-fast-link-top-quality` — all four participants on the `fast` tier
    (20 mbit/10 ms/0% loss, both directions; shaped, unlike the unshaped
    clean default class), each on its own copy of it (`fast-2`…`fast-4`,
    opt-in like `moderate-2`…`moderate-4`), so the four links do not share
    one 20 mbit queue and one participant's burst cannot read as another's
    loss. Every participant's Auto ladder reaches and holds
    level 3 (`high`) with no suspension or degraded tile, and the camera
    sender runs at the `high` bitrate. A short moderate window on one
    participant then lifts, and all four climb back to level 3.
  - `one-fast-three-bad-uplinks` — the 1 good / 3 bad room where the three
    bad participants have lossy uplinks (moderate/severe/moderate, both
    directions), so the fast participant has no clean inbound stream to
    calibrate against. Audio advances for everyone, the bad cameras degrade
    on the fast participant, one bad participant leaving alone does not
    interrupt the rest, and everything recovers on lift. The fast
    participant's own camera must never pause, and its ladder may step down
    at most once and must spend most of the window at, and end at, the top
    level (fixed issue B1 below).
  - `all-four-impaired` — every participant on the moderate tier at once,
    each on its own copy of it (`moderate-2`…`moderate-4`, so four people do
    not share one 200 kbit queue), with no clean peer anywhere: audio keeps
    advancing, the room does not rebuild peers in a storm, and every camera
    recovers on lift.
  - `bad-downlink-among-bad-senders` — the guard on the sender discount: one
    participant's own download loses 12 % (`lossy-downlink`: no rate cap,
    10 ms, clean upload) while the other three send over uploads losing
    10 % (`lossy-uplink`). Only inbound loss can show that participant's
    damage, and the discount for the senders' loss must not cancel it: its
    own loss must read above 5 % in at least 60 % of the samples and its
    ladder must step down (fixed issue B14 below). The SFU's own measurement
    of each download (F4 below) must read 8-16 % for that participant and
    under 3 % for the three clean downloads, and that participant's
    adaptation must use it in at least 80 % of the samples.
  - `lossy-downlink-clean-senders` — the guard on that measurement under
    NACK repair: the same 12 % download carrying only video (the three
    senders' microphones are taken off the wire), so every lost packet is
    resent. The SFU must still read 8-19 % and no jitter. Not in the CI list.
  - `lossy-downlink-clean-senders-firefox` — the same with a Firefox
    receiver (P2), whose transport-cc feedback, resends and stats are its
    own; it also asserts that Firefox's adaptation used the SFU's value. In
    the `firefox` group, so it runs only by name or with
    `MEDIA_E2E_FOUR_GROUP=firefox`, and needs `MEDIA_E2E_FOUR_ENGINES=mixed`.
  - `lossy-downlink-opus-fec` — the audio loss hint: one participant's
    download loses 12 % while every upload is clean. The SFU raises the
    fraction lost of each publisher's microphone receiver report to the
    worst download loss among that microphone's listeners (capped at
    26/256, `internal/webrtc/audio_loss_hint.go`), which is the only input
    libwebrtc's Opus encoder takes for its loss rate, so the publishers add
    in-band FEC. The lossy listener's inbound audio must carry FEC on at
    least 20 % of packets from every publisher (all-Chromium room), no
    stream may carry any on clean links, a clean listener's stream from the
    lossy participant (whose listeners are clean) must stay under 5 %, and
    the hinted publisher's send-side estimate must not fall below 0.8 of its
    clean value. Measured with Chromium's fake beeping microphone, where
    only the active frames carry FEC: 0 % before, 23-24 % while impaired, 0 %
    on the lossy participant's own microphone, estimate 968 kbps before and
    during. Not in the CI list.

Deterministic coverage for the same rooms runs in `make check` without a
namespace:

- `scripts/test-room-network-scenarios.js` (`make test-room-network-scenarios`)
  drives the real adaptation-policy functions through the same ladder wiring
  as `web/js/app.js`: a fast link climbing to and holding level 3 (including
  missing stats fields and isolated loss blips), recovery to the top after a
  failed climb, and a room-mix table (4 good, 3/1, 2/2, 1 good/3 bad, 4 bad)
  for the participant on the good link.
- `internal/media` Go tests: a four-party full mesh on loopback
  (`TestRouterForwardsFourPartyFullMesh`), keyframe-request fan-in from
  several subscribers, mixed simulcast layers across four receivers,
  high-rate fan-out to three healthy targets, and three saturated targets
  beside a healthy one.
- `TestWeakNetSymmetricMeshIsolatesCleanParticipant` (`make test-weaknet`)
  is the Go form of the 1 good / 3 bad room: four peers that all publish,
  three with impaired uplinks.

### Known issues pinned by tests

These tests pin today's behaviour with a `knownIssue("Bn", ...)` check that
says what should change. Fixing an issue means flipping that assertion.

- **B10 — a ghost tile after a signaling stall.** In
  `signaling-stall-during-churn` one participant's signaling is held while
  another leaves and rejoins; when the held `participant_left`,
  `participant_joined` and offers arrive in one burst, the departed tile
  ("Participant left") has stayed next to the rejoined one for more than
  20 s instead of being removed after 1.2 s. Seen once, in the first two
  runs that reached the check, and not since. The `participant_left`
  handler now schedules the tile's removal before its UI updates, so an
  exception in one of them can no longer leave the tile behind; whether
  that was the cause is unproven, so the scenario keeps logging
  `KNOWN ISSUE B10` if it ever reproduces. A dedicated hunt with that
  change in place found no ghost in 12 runs with
  `SLOWMEET_KNOWN_FAILING=1`. Those were 10 runs of the scenario alone and 2
  of the whole `resilience` group, with every tile's add, remove and
  connection change logged on the stalled page. Earlier runs had not shown
  it either. If it comes back, log P2's tiles the same way (a
  `MutationObserver` on `li[data-participant-id]` in the
  `createParticipant` init script) to see what kept the tile.

- **Fixed: `simulcast-mixed-room`'s "0 px after the cap lifted".** After B17 it
  was recorded as 4 of 4. Measured again: 1 failure in 6 runs on the B17
  commit and 4 in 10 with B18 and B19 fixed, too few runs to call the two
  rates different. Three of the four fail as "P3 decodes P1's camera at 0 px,
  not the 360 px top layer after the cap lifted": P3's receiver for P1's
  medium layer is bound and live but stopped receiving at about 150 to
  230 KB while the other cameras' medium layers passed 950 KB. One fails the
  sender-side B12 check (P1's medium layer capped at 60 kbps); that one was
  the split layer writers, fixed under B12 below. In every
  failing run the server's video path dropped nothing
  (`slowmeet_video_frames_dropped_total` and
  `slowmeet_video_mailbox_drops_total` all 0), no publisher changed codec,
  and the server log has no warning, so neither B18 nor B19 is the cause.
  Followed up: with `DEFAULT_VIDEO_CODEC=vp8` it passed 8 of 8, with the AV1
  default it failed 6 of 22 in all, so it goes with AV1 simulcast layers
  (too few runs to be sure). Chromium accepts every layer change the refit
  makes with the AV1 layer mode set (`setParameters` with one, two and three
  layers), so the refit is not being refused. In a failing run P1, the
  participant on the fast tier, is on the `slow` profile at the end while
  the other three are still on `normal`, without having rejoined or
  reloaded: its own adaptation stepped it down during the run. `slow`
  captures 360x240, which `planCameraSimulcast` gives one layer, so P1 no
  longer sends the 360 px layer the check waits for, and P3 keeps a bound
  receiver that gets nothing. What makes P1 step down on a clean link, and
  only with AV1, was not found; its link figures at the end are clean (0 %
  loss, estimated 558 kbps out against 948 and 1023 for P2 and P4).
  Later "0 px" failures had P1 on `normal`, with the medium encoding active
  but no longer encoded: its `outbound-rtp` had no frame size and
  `qualityLimitationReason` `bandwidth` (AV1 through
  `SimulcastEncoderAdapter`), so Chromium had dropped the layer for its
  bandwidth estimate and the SFU had nothing to forward. The rate follows
  machine load: in alternating runs while another browser suite ran beside
  them, 3 of 6 failed without the B12 layer-writer fix and 1 of 6 with it,
  and 6 of 10 failed with the fix in a run of its own beside that suite.
  Cause, from per-second samples of a failing run under that load: P1's
  medium encoding stopped producing frames (`framesEncoded` stuck,
  `qualityLimitationReason` `bandwidth`), but Chromium kept sending about
  20 packets a second of 658 bytes on that layer, no new frame among them:
  resends of its recent packets as bandwidth probes. The SFU counted every
  packet as a sign of life (`lastPacketAt`, read by `hasRecentPacket`), so
  it kept choosing P1's medium layer for P3, which wanted it, and held back
  the low layer; P3 received nothing of P1. Where the layer went silent
  instead, the SFU fell back to low after 3 s and P3 showed 180 px. (Since
  the layer liveness change, a silent layer stops counting after 1 s:
  `cameraLayerStallWindow`; see the section below.) The SFU now counts a layer live only for a packet of a newer frame
  (`noteVideoPacket`: an RTP timestamp past the newest, and a step back of
  more than 10 s as a new base), with
  `TestResentPacketsDoNotKeepAStoppedCameraLayerSelected`.
  The scenario's last check now waits for P3 to decode the top layer P1 is
  encoding, not a fixed 360 px, and fails on a black tile: under load P1
  can hold back its 360 px layer for its own estimate (101 kbit/s of video
  sent against a 553 kbit/s estimate), and the 180 px layer is the right
  thing for P3 to show. Under the same load: before, 1 of 10 runs failed
  with 0 px; with the SFU fix, no 0 px in 10, but 4 of 10 failed the old
  fixed 360 px check while showing 180 px; with both changes, 9 of 10 passed
  (two of them with P1 encoding only 180 px). The other failure, in 2 of 20
  runs, was a different one: "P3 on the narrow downlink never stepped down to
  the low camera layer". Per-second samples of one, under the same load: the
  narrow tier was full (about 90 kB/s at 700 kbit) but dropped little (0 to
  16 packets a second, against 232 to 729 over the same span in passing
  runs); the SFU measured 6.3, 6.3, 5.8 and 6.0 % loss on P3's download four
  seconds in a row, while P3's own camera stats never passed 3.2 %. The
  camera layer choice (`chooseCameraLayer`) read only those camera stats,
  which the SFU's resends keep low, the same reason F4 moved the quality
  ladder to the SFU's measurement; it never saw the 5 % that steps a layer
  down. It now reads the higher of the two (`cameraLayerLossPct`, the SFU's
  only while recent). That change is kept, since the SFU's figure is the
  truer one, but it was not the cause: with it the failure came back in 3 of
  81 runs under load (1 of 20 before it). The cause was the test's link.
  Per-second counters of a later failure: the SFU passed on everything P3's
  camera layers brought in and dropped nothing for P3, but the publishers'
  360 px layers ran at 106-177 kbit/s (135-155 on average) against their
  280 kbit/s budget, with bandwidth estimates of 968 and 1915 kbit/s for two
  of them, so the encoders were simply sending less on the generated video
  under load. Three of them and the audio fit the 700 kbit tier, and P3 was
  right to keep 360 px. The tier is now 450 kbit, which fits three 180 px
  layers and their audio (about 325 kbit/s) but not three 360 px layers
  even at that low rate (about 500): 0 of 20 runs under load failed to step
  down, the tier dropping 978 to 2292 packets per run. Capping the climb at the top layer any
  camera sends (`high` forwards `medium` when every camera is 360p, so its
  step down changes nothing) was tried with it and reverted: under load the
  fast receiver P1 then fell to `low` on decoder frame drops alone in 15 of
  20 runs, because the unused `high` step had been giving it two samples of
  slack. A link that fills by queueing without losing packets still never
  steps the layer down; nothing in the layer choice reads delay.
  Still open from the same runs: "after P3's camera layer climbed back, P1,
  P2 and P4 get no video from P3" (P3's camera reaches nobody, 2 in about
  100 runs under load, one of them on the 450 kbit tier) and the sender-side
  B12 check failing with a one-layer camera (`low:true:1:400000`,
  `medium:false`, 2 in about 60).

- **Closed, a fault of the test: "signaling reconnects under network
  impairment" failed every second run** of `make test-media-e2e-netns` (3
  failures in 6 runs on `c506d5a`, 2 in 5 on `d42c094`, 3 in 5 after B20 and
  B21, 2 in 4 after B23, and in CI on a fresh machine): its second
  participant's join did not reach the meeting view within 20 s. The join
  page said why: "This room is full". The scenario before it ends under a
  severe profile. When that scenario's pages were closed, one participant's
  leave reached the server 2.2 s late (its TCP connection was still backing
  off from the impairment; the media connection closed at once), and the
  seat is held for the reconnect timeout after that (1 s in this suite):
  3.2 s in all. The harness waited a fixed 1.1 s between scenarios, so the
  next scenario's first participant took one seat, the participant who had
  not left yet held the other, and the room of two refused the second. The
  harness now waits until `/metrics` reports
  `slowmeet_active_participants 0` (`waitForEmptyRoom` in
  `scripts/test-media-e2e.js`): 6 passes in 6 runs. The server did what it
  is meant to. Not explained: why passes and failures alternated strictly.
  Seen on the way, once in 10 runs and not looked into: before any
  impairment, one participant's audio element for the other was playing
  with a playback clock that stood still at 16004 s while audio packets
  arrived ("remote audio playback time did not advance").

- **Closed, a fault of the test: `all-fast-link-top-quality` failed in CI
  only** (on `0449cf9` and `f55ad06`, about 2 runs in 5; never on a
  developer machine): a participant on the fast tier stepped down, as far
  as level 0, "while only P2's link was moderate", with 0 % loss, 1 ms
  jitter and a 23 ms round trip. Reproduced by pinning the run to two CPUs
  beside four busy loops (2 of 3 runs). To move P2 to the moderate tier the
  scenario deleted the root qdisc and built it again, for all four
  participants: what the three fast ones had queued was dropped (the SFU
  measured 1.5 to 2.4 % loss on them for a moment) and their delay went
  away and came back. A browser answers that by cutting its send estimate to
  about 0.85 of what it is sending. A fake camera on a starved machine sends
  about 100 kbps, so the estimate fell from 900-1500 kbps to 162-189 kbps,
  under the 220 kbps bar that makes a link "poor", for two to ten seconds,
  and two poor samples step the ladder down. On a faster machine the camera
  sends more and the same cut stays above the bar. The scenario now moves
  only P2 (override filters at a higher priority, removed afterwards;
  `overrideFilterCommands` in `scripts/netem-tiers.js`): 5 passes in 5 runs
  under the same starvation, the fast participants' estimates not moving at
  all. It prints each fast participant's lowest send estimate, highest
  jitter and round trip on every run, and a step-down names what its
  not-good samples measured.
  What this showed in the product, a send estimate under 220 kbps counting
  as a poor link whatever the sender has to send, was then measured with
  senders of every kind: B24 below.

- **Open, seen once: `reconnect-after-expiry-under-impairment` lost a tile
  before it did anything** (CI on `2e9c867`, "Casey participant tile has no
  participant ID"). All four tiles were on every page when the scenario
  before it ended; 18 s later, 10 s after P3 went on the severe tier and
  before the scenario closed any browser, P1's page had no tile for P3. A
  tile always carries its ID, so the tile itself was gone. P3's ICE port did
  not change in that time. Not reproduced: 0 failures in 19 runs here, 13 of
  them pinned to two CPUs beside four busy loops. The code leaves two ways.
  The likelier one: P3's signaling socket closed. The server sends
  `participant_left` as soon as the socket closes, not when the 5 s grace
  window ends (`internal/signaling/hub.go`, the left fan-out before the
  grace timer is armed), and the other pages remove the tile 1.2 s later.
  A reconnect after an ordinary close waits at least 2 s
  (`nextReconnectStep` in `web/js/reconnect-policy.js`), so any such close
  leaves P3 without a tile on the other pages for about 0.8 s or more, even
  when P3 resumes well inside the grace window. Only the connection-method
  switch fallback reconnects at once. The other way: P1's own signaling
  reconnected, and a page drops every tile until the room list comes back
  (`resetMediaConnection` in `web/js/app.js`). That window is only the few
  milliseconds before the join reply on the same socket, and it would have
  removed every tile, not only P3's. The keepalive (60 s) and the
  write timeout (10 s) are too long to have closed either socket in 18 s.
  The CI log could not say which, and the job kept no artifacts. Now the
  failed lookup prints the tiles the page had, its socket count and state,
  its status line and its last six signaling messages, and the four-person
  CI job uploads the failure folder (page state, signaling messages,
  screenshots, traces, the end of the server log) when a shard fails.
  The first way is closed for a resume on the first retry: the server marks
  the `participant_left` it sends for a held seat with `reconnect_grace_ms`,
  and the other pages keep that tile as "Reconnecting…" for the grace
  window, at most 6 s and at least the 1.2 s of a deliberate leave
  (`tileRemovalDelayMs` in `web/js/reconnect-policy.js`). The chat says
  the participant left only if the tile is removed, and a resume into the
  tile adds no "joined" line. The tile keeps a raised hand, as the server
  does for a held seat, and a resume takes the hand from its
  `participant_joined`. A resume on a later retry (4 s and more of
  backoff) still finds the tile gone. Whether this was the cause is
  unproven, so the entry stays open.

- **Closed, a fault of the test: `TestRouterReplacesPublicationWhenPublisherReFiresTrack`**
  failed in one `make check` on `5ef6b04` ("stale publication was not
  replaced by the re-fired track", a 10 s wait). Not reproduced at first:
  35 of 35 alone and 9 of 9 for the whole `internal/media` package with the
  race detector. For the second swap the test read the publication it
  expected to be replaced only after it had sent the third track's packet.
  When `Router.Publish` for that track ran first, the test took the new
  publication for the old one and waited for a replacement that could not
  come. A 300 ms sleep before that read failed 2 of 2 runs. The test now
  reads the publication before it adds the third track. `Router.Publish`
  was right throughout.

- **Closed, a fault of the test: `TestRepeatedICERestartsReleaseTheOldPath`
  failed on a developer machine** ("stream went silent for 830-980 ms across
  back-to-back restarts", 500 ms tolerated): 41 of 110 runs with the race
  detector, 1 of 40 without, CI green on the same code. It ran twelve ICE
  restarts with no pause between them. No single restart is slow (130 ms at
  most), but each costs the stream about as long as it takes, 60 to 70 ms
  under the race detector, so twelve in a row ran into one silence of 300 to
  540 ms, and the test's own SCTP stream sometimes stalled for 1.2 s on top
  (it was still silent 600 ms after the last restart had finished). With
  100, 300 or 600 ms between restarts the longest silence was 58 to 117 ms
  in 45 of 45 runs. A relay rotation restarts every few seconds, so the
  test now leaves 100 ms between restarts and waits for both ends: 40 of 40
  alone, 10 of 10 with its package.
  Seen on the way and left as it is: a restart that begins while the one
  before it has not selected a pair releases the kept-alive pair and has
  nothing to put in its place (`retainSelectedPairAsLegacy` in
  `third_party/pion-ice/legacy_pair.go`). In the test that was the
  answering side, which in production is a browser and keeps its old path.
  The server cannot replace an offer that was not answered, but it can
  still hit the same release: an `ice_restart` queued behind a restart
  offer is sent from the handler that applies that offer's answer
  (`internal/signaling/hub.go`), before any pair can have been selected, and
  so can one that arrives just after that answer. The pre-restart path is
  then released with nothing in its place, and media stops both ways until
  the second restart selects a pair. It recovers by itself; the triggers
  are a user's method switch or Retry during a rotation or recovery
  restart. Fixed in `eec1dfe`: a restart that comes before the previous one
  selected a pair keeps the current kept-alive pair and its deadline
  (`third_party/pion-ice/legacy_pair_test.go`, part of the patch). Keeping the
  best pair instead took the failures from 37 % to 20 % and was taken out
  again: no test could show it, and nothing in production asks for it.

- **Closed, a fault of the test: the fast participant of
  `one-fast-three-bad-uplinks` stepped down once as the three bad links
  began.** In the first two seconds it read about 10 % and then 6 % loss on
  its own link, went from level 3 to 2 and was back after five seconds; the
  check wants no step ("stepped its ladder down 1 times with three bad
  uplinks (B1)"). Twice in the 35 runs of this scenario whose logs were
  kept. The scenario put the three bad participants on their tiers by
  deleting the root qdisc and building it again, the fast participant's
  class with it, which drops what that participant has queued and takes
  its 10 ms of delay away and back (measured before for `two-fast-two-bad`,
  see `overrideFilterCommands` in `scripts/netem-tiers.js`). In the 35 runs
  the fast participant read loss on its own link at second 1 or 2 in 32:
  0.5 to 3.8 % in 27, 5 to 10.6 % in 5, the two that stepped down among
  them (10.4 then 5.7 %, 10.6 then 5.7 %: one burst, read first in the
  server's window in progress and then in the complete one). At no later
  second in any run, with the three senders bad for all 40 s. The scenario
  now adds only the three bad participants' filters and leaves the fast
  one's alone: 9 of 9 runs of the scenario alone passed, 0 % at every
  sample, the top level in 39 of 39. In the one run that kept its samples
  all 52 took the loss from the server's measurement of that participant's
  download (`downlink_quality`), which has nothing of any sender in it; the
  loss of the earlier runs was on the fast participant's own link.
  What is true of the earlier guess, that a sender's loss reaches the
  reader a moment after the loss itself: second 1 is still marked critical
  in 9 of 9. That mark is the pause condition, judged on the page's own
  estimate from its streams, not the ladder's. In the kept run the three
  audio streams read 24, 46 and 46 % loss in that second while the relayed
  sender reports said 19, 3.5 and 0 %. It is one sample (one run had a
  second, at second 38), a pause needs three in a row, and the fast
  participant paused in none of the runs. Left as it is.
  B36 was expected to end it and did not: with the forwarded loss counted
  across window edges, second 1 is marked critical in 4 of 5 runs (the
  strict suite's and three of four runs of the scenario alone), with the
  audio streams at 31 to 61 % and the relayed reports at 60, 33 and 8 %,
  42, 0 and 38 %, 14, 48 and 27 % in the three kept samples. The reports
  are no longer far under the streams as a whole, but one of the three is
  still behind in each sample. Not looked into further.

- **Closed, a fault of the test: `fluctuating-link` timed out in its room
  setup once** ("page.waitForFunction: Timeout 15000ms exceeded" in
  `enableCameras`, 1 of 7 strict runs of that scenario after its two
  predecessors). P3 came out of the scenario before it on the severe tier
  with its camera paused by the page; a paused camera reads as not pressed
  (`setLocalMediaControls`). The harness read the button, then clicked it;
  the camera had come back by itself in between, so the click turned it
  off (P3 sent `media_state` with video on, then off). The harness now
  reads and clicks in one step in the page.

- **Open, measured: on heavy random upload loss the ladder still walks a
  sender down, and the page cannot tell that from a link that is full.**
  B27 keeps a sender's level on upload loss only while its send estimate
  is at least twice what it sends. A camera of 650 kbps leaves less room
  than that already at 10 % (1250 to 1800 kbps against 650 to 1100 sent),
  and at 20 % the browser cuts the estimate to 180 to 530 kbps, part of
  the time under the 220 kbps the classifier itself calls poor. A sender
  at the floor on 20 % random loss and one at the floor on 300 kbit with
  8 % read the same: a low estimate, a flat round trip, about 10 % upload
  loss. What differs shows only when more is sent (on the full link the
  round trip grows by 40 to 70 ms and the listener loses 28 to 53 % of
  the audio), so a rule that held the level for one would hold it for
  the other. B31 changed what the low levels send instead. What a call
  on Automatic gets is in B31's table: level with held senders at 5 and
  10 %, 32 to 36 of 45 frames a second at 20 % against 40 held.

- **Measured: how often the server asks for a lost packet went from twice
  to three and then five times, and how soon from within 100 ms to within
  20** (B25, B29, B30, B32; since B35 the second request comes after 60 ms
  instead of 100 where resends are quick). The table is from before B29, with two requests
  as the setting and the library's generator. With the busy camera of B28,
  three senders on 10 % upload loss held at "high", two runs each, what the
  viewer got of 45 frames a second:

  | the server asks | round trip | the viewer got | frozen, summed | keyframes | resent per sender |
  | --- | --- | --- | --- | --- | --- |
  | every 100 ms, twice (as it is) | 20 ms | 33.8, 36.9 fps | 27.3, 20.4 s | 7, 5 | 119–142 kbps |
  | every 50 ms, twice | 20 ms | 32.3, 38.6 fps | 26.2, 13.0 s | 8, 4 | 114–134 kbps |
  | every 20 ms, twice | 20 ms | 15.7, 21.8 fps | 51.0, 47.6 s | 18, 15 | 109–137 kbps |
  | every 100 ms, twice (as it is) | 160 ms | 36.3, 42.8 fps | 39.9, 35.8 s | 5, 1 | 75–91 kbps |
  | every 100 ms, four times | 160 ms | 43.2, 44.6 fps | 37.0, 35.6 s | 1, 0 | 120–166 kbps |

  Asking every 50 ms is inside the spread of two runs; every 20 ms is
  clearly worse. Why was not known then; B32 found it: that generator
  asked twice within 40 ms and gave up, so a packet whose resends were
  both lost stayed lost. Four requests on the slow round trip gave 1 to
  8 frames a second more in runs that differ by 6 among themselves, for
  twice the resends; not enough by itself, and B29 then measured the short
  round trip. On the slow round
  trip the picture stops 89 to 120 times in the 30 s whatever is asked:
  every lost packet holds its frame for the request and the round trip,
  and the viewer's browser does not wait for it, since its own round trip
  to the server is short. Making it wait was measured and is not wanted:
  with the viewer's video buffer held at 200 or 400 ms and more
  (`jitterBufferTarget`; the page sets it to the browser's own minimum, 70
  ms in these runs) the stops went from 34 to 5 to 7 on the short round
  trip and from 89 to 108 down to 7 on the slow one, the frozen seconds
  stayed at 15 to 25, and every frame came 180 to 375 ms later. Delay is
  not traded for a smoother picture here.
  `MEDIA_E2E_RESEND_DELAY` sets the delay of the bad link in
  `resends-under-upload-loss`.

- **Fixed: a resend that came while the next frame but one was arriving
  was dropped.** A late packet is passed on when its
  timestamp is not after the last frame that completed; one whose frame
  lies between that and the frame being put together is ignored by the
  frame buffer (`videoFrameBuffer.add`), which happens when the frame after
  it has lost its last packet too. More exactly: a packet behind the frame
  being put together takes the late path only when the repair history
  knows its frame (`queueVideoPacket` in `internal/media/video_repair.go`).
  A frame that never reached the server has no record, so the resend of
  any frame lost whole is dropped whenever it arrives before a newer frame
  completes, whether that frame is still arriving or lost its marker.
  Counted with the busy camera, three senders held at "high": once in 30 s
  at 10 % upload loss (of about 700 lost packets) and 13 times at 20 % (of
  about 1300). The server asked for such a packet again, so it cost one
  resend and 100 ms each time.
  Now a packet behind the frame in assembly is late whether or not the
  history knows its frame, and one the history does not know goes through
  `passOnMissingFrame` (a frame lost whole on the way up), at once, so no
  frame is held back. Behind a keyframe in assembly only the history's
  packets go on: the receivers start again from that keyframe.
  `TestLateResendBehindAFrameStillArrivingIsPassedOn`. Not measured again
  in `resends-under-upload-loss`.

- **Open, measured: a shared screen changed to H.264 still stalls and is
  shrunk.** A 1920x1080 share changed from AV1 to H.264 (OpenH264, headless
  Chrome, no loss): the sender makes its first keyframe by itself, gets
  one keyframe request two to three seconds later and makes a second, then
  encodes nothing until the page shrinks the share to 1280x720 at about
  6 s, where it stays. One request before B34 and after, so the repeats
  are not it. Tried and without effect: the server not sending its own
  request while a keyframe has started to arrive (`keyFrameComing` in
  `writeVideoKeyFrame`); the request still came and the second keyframe
  with it. The request is the viewer's own and it is needed: the server
  has the sender's first H.264 keyframe at second 1, the viewer has
  received no frame at all by second 4 and asks every 200 ms (1, 6, 11
  requests by seconds 2, 3 and 4), and the server passes one on. The first
  keyframe went by before the viewer's side of the new stream was
  connected. What would mend it is the server keeping a publication's
  latest keyframe for a receiver that connects just after it, or holding
  the new stream back until its receivers are ready; neither is tried.
  Found later in the code and not yet measured: the packet that shows the
  new payload type is dropped. `forwardVideo` (`internal/media/router.go`)
  hands it to `handleIngressCodecChange`, which builds the replacement
  publication, and the old loop then returns without passing that packet
  on. A browser changing codec starts with a keyframe, so this is most
  likely the first packet of the new codec's first keyframe: for H.264 the
  one with the parameter sets (SPS and PPS), without which the viewer
  cannot decode the IDR that follows, even with its receiver ready. For VP9
  and AV1 it is the packet that starts the frame, which matches "the first
  one's bytes reach the viewer and make no frame" below. A keyframe cache
  would store the same incomplete keyframe, so passing that packet on
  comes first.

  Where the seconds go was then measured in bytes, half second by half
  second (same page, 10 frames a second offered, the share's cap 650 kbps
  and the encoder's target 542 kbps after a change, a send estimate of 1500
  to 1900 kbps; two runs of each change, alike to the half second). The
  sender makes no frame until its keyframes are paid for at the share's
  bitrate, and a keyframe of this page is large:

  | the share | keyframes | their size | the sender's next frame | at the size |
  | --- | --- | --- | --- | --- |
  | AV1 changed to VP9 | 2 | 2.45 Mbit (153 KB each) | between 4 and 4.5 s | 1920x1080 |
  | AV1 changed to H.264 | 3 | 5.49 Mbit (266, 247 and 173 KB) | single frames from 9 s, steady from about 10.5 s | 1280x720 |
  | started in H.264 | 2 | 3.95 Mbit with the one frame after them | at about 10 s (3 frames in the first 10 s) | 1920x1080 |
  | started in VP9 | 1 | not split from the frames after it | 56 of 100 frames in the first 10 s | 1920x1080 |
  | started in AV1 | 1 | not split from the frames after it | 91 to 93 of 100 frames in the first 10 s | 1920x1080 |

  2.45 Mbit at 542 kbps is 4.5 s and 5.49 Mbit is 10.1 s: the stall is the
  keyframes' size over the target, in both codecs. In the change to VP9 the
  second keyframe follows the first inside half a second, on the server's
  own request, and the viewer shows it at 2 s; the first one's bytes reach
  the viewer and make no frame. In the change to H.264 the two keyframes
  alone would have been paid for at 7.6 s. At 6 s the page's starvation
  rule (`screen-share-adaptation.js`: two samples of 2 s under two frames a
  second) reads the wait as an encoder that cannot carry the picture and
  shrinks it, which costs the third keyframe and leaves the share at
  1280x720 for the three minutes the rule holds a size.

  Tried and taken out again: the starvation rule not judging while a
  keyframe is being paid for (what a keyframe's window sent, as a debt paid
  down at the encoder's target; three keyframes in a row with no other
  frame, or half a minute of paying, judged all the same). With it the
  share changed to H.264 was not shrunk at 6 s, and was worse off. Three
  seconds after the last frame it got, the viewer asked for a keyframe of
  its own (its request count went from 12 to 13 between 7 and 7.5 s), the
  sender made a third keyframe at full size at 8 s, the rule then saw three
  keyframes in a row and shrank the share at 10 s, and frames ran steadily
  from 14 s instead of 10.5 s: 3 frames at the viewer in the first 12 s
  against 20, two runs each, alike. Nothing else moved: the change to VP9
  gave 69 or 70 frames in 12 s with the rule and without and was never
  shrunk, and a share started in VP9 on the 180 kbps profile was shrunk at
  14.5 s and ran steadily from 20 s either way (405 to 407 frames in the
  first minute, two runs each).
  So the wait is bounded by the viewer, not by the sender: a pause of more
  than 3 s after a keyframe brings a request for the next one. A keyframe
  of this page in H.264 at 1920x1080 costs 3.6 to 3.9 s of a 542 kbps
  target, and at 1280x720 (173 KB) 2.5 s; the rule's shrink at 6 s is what
  ends the round of keyframes, and it is right to. The same shows on the
  180 kbps profile, where VP9 at 1920x1080 made nothing but keyframes, one
  every 5 s, until it was shrunk: the viewer asked for each 3 s after the
  one before had arrived (frames at 0.5, 5 and 10.5 s, requests at 3.5, 8
  and 13.5 s).
  A share started in H.264 reaches full size after about 10 s with two
  keyframes and no third, and it is a near thing (logged from its first
  second, two runs alike): the viewer shows the first keyframe at 2 s and
  asks at 5 s, the sender having made nothing for 4.7 s; the second
  keyframe is made at 5 s and shown at 7.5 s, and the sender's next frame
  comes at 9 s, 4 s after it made the keyframe and 1.5 s after the viewer
  got it, inside the 3 s. A keyframe takes 1.5 to 2.5 s to leave and
  arrive, so the viewer's 3 s end 4.5 to 5.5 s after the keyframe is made,
  about when the sender is done paying for it.
  What is left that would shorten the stall, neither tried: the first
  keyframe not being wasted (above), and a share's bitrate cap that is not
  this far under what the link carries.

- **Fixed: B1–B9 and B11–B45.** Their tests now enforce the fix without a gate.
  - B1, a participant on a good link blaming its own link: its own-link
    estimate is the minimum loss across inbound streams, and with every
    remote sender on a bad uplink there is no clean stream. In
    `one-fast-three-bad-uplinks` the fast participant read up to 70 % loss,
    stepped 3 -> 0 and paused its camera in 33–34 of 40 samples. Most of that
    loss is created at the SFU: over a slow lossy uplink the SFU's NACKs do
    recover the packets (so the sender's own receiver reports read 0 %), but
    too late, after their frame was forwarded or skipped. The SFU now
    measures, per publication, the share of the publisher's sequence numbers
    it did not forward (`forward_loss.go`, the higher of its window in
    progress and the last one-second window) and relays it per sender and kind in
    `source_quality`, with the jitter of what it forwards (B13); receivers discount
    each stream by its sender's share and pool the reported streams
    (`selectOwnLinkMeasurements`, B14). The fast participant now never pauses,
    reads 0 % in nearly every sample, and at most steps down once in the
    first second or two, before the first measurement reaches it. That early
    step once left it at level 2 for the rest of the window: the bad senders
    pause their cameras at the floor, a paused camera has no uplink jitter to
    report, and their audio still carried 30–45 ms of their own uplink
    queueing, which the fast participant read as its own jitter, so it never
    counted a healthy sample to climb back. Senders now also report their
    microphone's uplink jitter (`audio_uplink_jitter_ms` in `network_state`
    and `source_quality`), and receivers discount each stream by its own
    kind's report (`senderUplinkForStream`). The early step also used to
    count as a failed climb (the fast participant had just climbed to the
    top), doubling the healthy samples the next climb needed. A climb only
    raises what a participant sends, so the climb backoff now doubles only
    when the step-down shows on the send path: uplink loss above 5 %, a
    round trip above the poor bar, or a send estimate below 220 kbps
    (`sendPathPoor`, `noteStepDown(onSendPath)`). The early step itself is
    gone too (see B13): the hub re-reads the SFU's measurements every 250 ms
    and relays a worsening at once, instead of waiting for the sender's next
    report and a 1 s minimum interval (`refreshSourceQuality`), and the SFU
    includes its measurement window in progress, so the onset is no longer
    under-reported for a second. The scenario asserts no pause, no step-down,
    the top level at the end of the window, and the top level for at least
    90 % of it. `TestHubPushesForwardMeasurementWithoutSenderReport`,
    `TestForwardLossReportsWindowInProgress`, `TestHubRelaysAudioUplinkJitter`
    and the paused-camera case in `scripts/test-room-network-scenarios.js`
    cover the relay and the discount. `TestForwardLossMeasuresUnforwardedSequences`,
    `TestHubRelaysReportedUplinkQuality`,
    `scripts/test-room-network-scenarios.js`, `one-fast-three-bad-uplinks`.
  - B13, leftover jitter slowing the fast participant's climb back: even
    with the per-kind discount, its own-link jitter read 18–46 ms now and
    then on a clean 20 ms link, and each such sample restarted its climb
    streak (9/40 samples at the top in one run, ~30 s to climb back). The
    evidence showed every bad sender's report present but reading 0–1 ms
    while its audio reached receivers with 30–60 ms of jitter: the jitter in
    the SFU's receiver reports, which the sender relays, does not reflect its
    uplink queueing. The SFU now measures the RFC 3550 jitter of what it
    forwards, per publication, at the moment of forwarding
    (`forward_jitter.go`, its window in progress and the last one-second
    window, like the loss), and the hub relays that in `source_quality` with the sender's
    report as the fallback. Over five runs no sample after the first 5 s
    read 30 ms or more; the fast participant held the top for 34, 34, 28, 34
    and 39 of 39 samples and climbed back within 5–11 s (the 11 s one waited
    out a single late loss reading). That early step and late reading came
    from lag: the hub read the SFU's measurements only when a sender's own
    report arrived, at most once a second, and the SFU reported only
    completed one-second windows, so at onset it said ~55 % loss while the
    streams already lost 78–92 %. With the 250 ms push (worsenings at once)
    and the window in progress, five more rounds never stepped down and held
    the top for every sample (39/39, 39/39, 40/40, 40/40, 40/40).
    `TestForwardJitterMeasuresForwardedInterarrivalJitter`,
    `TestRouterForwardJitterPicksAudioAndBusiestCameraLayer`,
    `one-fast-three-bad-uplinks`.
  - B14, the sender discount hiding a receiver's own bad download: in
    `bad-downlink-among-bad-senders` the participant whose download loses
    12 % read its own loss above 5 % in only 0-2 of 35 samples and never
    stepped down. Three causes. The own-link estimate took the minimum over
    discounted streams, and a video stream with five packets in a second
    reads 0 % about a third of the time at 20 % loss; the SFU reported the
    worst of four windows, each a noisy count of about 50 audio packets, so a
    10 % uplink read 14-20 % and the excess cancelled the receiver's own
    loss; and senders near an outage (the moderate tier's audio loses
    60-85 %) leave too few packets to reveal anything, while the discount
    divides by what is left and turns a 2-point report gap into 7-10 % own
    loss. Now the estimate pools every reported stream (packets received
    against packets the receiver's path was handed after each sender's
    reported loss), keeps the minimum only for unreported streams, skips
    streams whose sender reports 50 % loss or more, and treats a pool under
    20 packets as unmeasurable rather than falling back to the polluted
    pooled loss (`selectOwnLinkMeasurements`); the SFU reports the higher of
    its window in progress and the last complete window only. Three rounds:
    own loss visible in 27, 29 and 26 of 35 samples, ladder at the floor; the
    fast participant in `one-fast-three-bad-uplinks` still 40/40 at the top
    with no step-down. With only near-outage senders a receiver's own
    download loss is unmeasurable from their streams (its round trip and send
    path still judge the link). `scripts/test-room-network-scenarios.js`
    (pooling, lucky small samples, near-outage and small-pool cases),
    `TestForwardJitterReportsLastCompleteWindow`,
    `bad-downlink-among-bad-senders`. The jitter discount has the same
    shape and limit: a receiver's own 60 ms of download jitter shows through
    accurate sender reports and reads poor, reports 20 ms too high leave it
    neither poor nor healthy, 40 ms too high hide it (unit cases in the same
    script). Superseded by a direct measurement (F4, next).
  - F4, a receiver's own download measured at the SFU: the estimate above
    can only infer the download from what the senders' streams lost, so
    over-stated sender reports hide it and near-outage senders leave it
    unmeasurable. Since B15 every SFU transport numbers its own packets, so
    each browser's transport-cc feedback says which of the SFU's packets
    reached it and when. A per-peer interceptor (`downlinkMeter`, registered
    before the transport-cc stamper so it sees the stamped number) records
    each send time and reads that feedback: loss is the share reported
    missing (a late arrival corrects it within the window), jitter is RFC
    3550 jitter of the one-way transit. It keeps the same one-second
    windows and 250 ms window-in-progress as the forward measurements and
    reports the worse of the two, loss and jitter each on its own. The hub
    sends each room member its own value (`downlink_quality`, server-only):
    a worsening at once, otherwise once a second, which also tells the
    browser the value is fresh. The browser uses it for its own-link loss
    and jitter while it is under 3 s old and falls back to
    `selectOwnLinkMeasurements` otherwise (old servers, a peer without
    transport-cc, the first seconds of a call; `chooseOwnLinkQuality`).
    A feedback reaches only the RTCP stream of the SSRC it names, and one
    that names the SFU's retransmission stream (the stream of the last
    packet the browser got before sending it) reaches no sender's reader;
    the peer's stream guard hands those to the meter
    (`stream_guard.go` `readRTXFeedback`), and a peer that got any logs
    how many when it closes (`downlink feedback on retransmission
    streams`). It drives the quality ladder and, since the fix under
    `simulcast-mixed-room` above, counts in the receiver's camera layer
    choice too (`cameraLayerLossPct`: the higher of it and the camera's own
    inbound loss, which since the camera-layer change is first discounted by
    each sender's reported uplink loss, `cameraStreamsLossPct`); not the
    pause. The loss is counted before NACK
    repair (since the fix below), so a 12 % download reads about 12 % steadily
    and crosses the 10 % critical bar in most samples, and pausing the own
    camera cannot help a download: when it drove the pause too, the camera was
    paused in 34 of 35 samples in each of three runs of
    `bad-downlink-among-bad-senders`.
    Pausing and resuming therefore stay on the estimate (`pauseCondition` in
    `app.js`): of seven runs each, the camera paused in two (21 and 16
    samples), and before this change in three (9, 25 and 6).
    Measured in the netns rooms: the `lossy-downlink` receiver read a median
    of 9.9-13.2 % over twelve runs of its 12 % tier, from the SFU's
    measurement in every sample; the three clean downloads behind lossy
    senders read a median of 0 %; the fast participant in
    `one-fast-three-bad-uplinks` held the top level in 40 of 40 samples. The
    jitter is far above a browser's own on an overloaded link (up to 662 ms),
    but no sample in `bad-downlink-among-bad-senders` or
    `one-fast-three-bad-uplinks` was poor by its jitter alone, and on the
    700 kbit download it stayed at or under 30 ms. A Firefox receiver
    measures the same (`lossy-downlink-clean-senders-firefox`, five runs of
    the 12 % video-only download): the SFU read medians of 12.9-16.0 % with
    no jitter from its feedback, against 12.0-12.9 % dropped by the tier and
    11.8-13.0 % in Firefox's own estimate; Firefox's adaptation used the
    SFU's value in every sample, its ladder reached the floor in 6-8 s and
    the camera paused in 19-31 of 34 samples. On the code from before F4,
    when Firefox's estimate drove the ladder, five runs reached the floor in
    6-8 s with 22-33 paused samples. A Chromium receiver with two Firefox
    senders read 13.5-15.0 % (three runs).
    `TestDownlinkMeterMeasuresLossAndJitterFromFeedback`,
    `TestDownlinkMeterReportsTheWorseOfEachMeasure`,
    `TestRouterMeasuresEachReceiversDownlink` (reads nothing with the meter
    registered after the stamper), `TestHubTellsEachMemberItsOwnDownlink`
    (fails when the value is broadcast), `bad-downlink-among-bad-senders`
    (asserts the SFU-measured loss per participant and that the receiver's
    adaptation used it).
    As first pushed, the measurement missed most video loss: pion's NACK
    responder was registered before the stamper, so a resend repeated the
    lost packet's transport number, the browser reported that number as
    arrived, and the meter took the loss back. On a 12 % download with a
    10 ms round trip, two instrumented runs left 11.5 and 12.2 % of the
    audio (never resent) lost but 0.5 and 1.6 % of the video. The room
    above hid it: a receiver this lossy takes the low camera layers, so three
    quarters of its packets are audio. A repair that beat the first feedback
    also read as jitter. The meter, the stamper and a header copy for resends
    (`resendHeaderCloner`) are now registered before the responder, so a
    resend is numbered and recorded as a packet of its own; the sender reports
    stay after it. (Only on the RTX stream: a resend on the media stream, sent
    when no RTX was negotiated, repeats the lost packet's SRTP index and so
    must repeat its bytes, transport number included, or it reuses an
    AES-GCM nonce for a different message. `transportStamper` keeps it the
    same, and the meter does not see the loss it repairs.) With a video-only download, three runs before read medians
    of 4.8, 4.8 and 10.3 % and 7, 7 and 14 ms; ten runs after, 10.9-15.6 % and
    0 ms (the browser's own estimate: 9.7-11.7 %). In
    `bad-downlink-among-bad-senders` the lossy download now reads 13.6-14.2 %
    (three runs). The ladder reached its floor in 8, 20 and 23 s before, in
    6-8 s after, and in 6-10 s in five runs of the code from before F4, when
    the estimate drove it; the camera then paused in 18-32 of 35 samples, and
    in 5-34 after the fix.
    `TestResentPacketsGetTheirOwnTransportNumber`,
    `TestDownlinkMeterSeesLossThatResendsRepair`,
    `TestConcurrentResendsOfOnePacketDoNotShareItsHeader`,
    `TestResendsStayOutOfSenderReports`, `lossy-downlink-clean-senders`
    (not in the CI list).
  - B15, a transport-cc feedback flood: `all-fast-link-top-quality` failed
    in every full CI-list run (also on code from before B14) yet passed on
    its own. Late in a long session the browsers sent 1,600-12,600 non-RTP
    packets a second each (normal is 25-50) and the SFU relayed up to 20,000
    transport-cc feedback packets a second, saturating the shared 20 mbit
    fast tier (13 % dropped) so every participant read loss on a clean link.
    The SFU negotiated the transport-cc header extension with every browser
    but only generated feedback for what it received
    (`ConfigureTWCCSenderWithOptions`); nothing stamped its own transport
    sequence on what it sent, so each forwarded packet kept its publisher's
    number. A receiver saw its senders' unrelated counters interleaved as one
    transport, and as they drifted apart (an impaired publisher sends less)
    every packet read as a huge jump or reorder. The SFU now registers pion's
    transport-cc header extension interceptor, so each of its transports
    numbers its own packets; each receiver's write gets its own copy of the
    packet's header extensions (now `egressHeaderExtensions`, see B17),
    since the interceptor writes into them in place. Three runs of the CI list
    up to the fast scenario: 24-51 non-RTP packets a second per browser and
    every scenario passing. The scenario asserts under 200 a second per
    browser and logs the rate; on failure it records the tiers' tc counters,
    host load and every browser's packet counters.
    `TestRouterStampsItsOwnTransportSequenceOnForwardedPackets`,
    `TestEgressHeaderExtensionsRewriteForEachReceiver`,
    `all-fast-link-top-quality`.
  - B16, a source-quality change marked as sent without being sent: the
    hub's 250 ms refresher recorded each relayed value before checking that
    the sender's connection was still a room member. Between a resume (or
    during a reconnect grace window) and the new connection's first report,
    it recorded changes for the old, gone connection and broadcast nothing,
    so the room kept the stale value until the next real change. The hub now
    records only what it broadcasts, and a joiner is not replayed a value
    never sent. `TestHubRelaysChangeMeasuredDuringReconnectAfterResume`.
  - B17, forwarded packets naming the publisher's transceiver:
    `simulcast-mixed-room` passed about half its runs. The SFU forwarded
    each publisher's RTP header extensions unchanged, and every forwarded
    camera packet carried the publisher's mid ("4", "5") while the
    receiver's transceiver for that track had another (1, 6, 7, 8, 9).
    Chrome routes an incoming packet by its mid before its SSRC, so a
    forwarded layer was delivered to whichever of the receiver's
    transceivers happened to have that mid; whether the sender's top layer
    decoded depended on how the mids lined up (Chrome's SFU-side IDs match
    the publisher's, so the IDs were fine; the values were not). Stripping
    the extensions made it worse (0 of 3). Each receiver's forwarded packets
    now drop all of the publisher's extensions (which a Firefox publisher
    also numbers differently) and carry the receiver's own transceiver mid;
    the transport-cc interceptor adds the SFU's transport sequence
    (`egressHeaderExtensions`). `simulcast-mixed-room` 4 of 4, a mixed
    Chromium/Firefox room 4 of 4, and the core netns scenarios pass.
    `TestRouterGivesEachReceiverItsOwnMid` (fails with the publisher's
    mid forwarded), `TestEgressHeaderExtensionsRewriteForEachReceiver`.
  - B18, a receiver's video mailbox smaller than the pacer's burst: a
    shared screen at 720p or 1080p never appeared for the viewer, in any
    codec, on a loss-free local link. The pacer hands a frame's packets to
    each receiver's mailbox back to back while the token bucket allows (31
    full packets at the 3 Mbps default), in microseconds, and the mailbox
    held 24: every frame above about 28 KB lost its tail for every receiver.
    Repair by retransmission could not keep up, the viewer asked for a
    keyframe, and the keyframe lost its tail too. Measured with a 1280x720
    VP8 screen: the viewer received 5341 packets, counted 444 lost, sent
    1670 NACKs and 108 PLIs and assembled 0 frames; the sender encoded 85
    keyframes. At 640x360 the same scenario passed. The mailbox now holds a
    whole frame (`maxFramePackets`); the same run shows 0 NACKs and a
    keyframe only on request. `TestVideoTargetMailboxHoldsAWholeFrame`, and
    the browser scenario "a screen share uses the room's codec, follows a
    codec pick, and keeps arriving" at 1920x1080
    (`MEDIA_E2E_SCREEN_SIZE` changes the size).
  - B19, the frames right behind a large keyframe dropped: with B18 fixed,
    a 1080p AV1 screen from Chromium still showed the viewer 10 of 77 encoded
    frames in 12 s on a loss-free link. The pacer is busy with a keyframe
    larger than its burst for 170 to 300 ms; the frames the publisher sends
    right behind it arrive meanwhile, and the queue of complete frames held
    4. The fifth was dropped whole (14 drops in one run, all of 1 to 5
    packets, in clusters right after a keyframe), so the picture could not
    continue from its own keyframe; the viewer froze about 3 s, asked for a
    keyframe, and the same happened again. The queue now holds 64 frames.
    `TestFramesBehindALargeKeyframeAreNotDropped`;
    `slowmeet_video_frames_dropped_total{reason="queue_full"}` counts what
    it still drops.
  - B20, a frame the SFU drops froze the picture for about three seconds:
    the frame-rate gate dropped one frame of a 720p VP8 screen (two captured
    frames 12 ms apart) and the viewer showed 19 of the 49 frames encoded in
    the next 12 s. Every later frame builds on the dropped one, and nothing
    asked for a keyframe until the viewer's own timeout did. The SFU now asks
    the publisher itself as soon as it drops a frame at the gate or at a full
    pacing queue, through the shared request budget and at most once a second
    per stream; not for a frame larger than it buffers, whose replacement
    would be too large again.
    `TestDroppedFrameAsksForAKeyframeButAnOversizedOneDoesNot`,
    `TestKeyframeAfterDropIsBoundedAndWaitsForTheSharedBudget`.
  - B21, a shared screen stuck at a frame every few seconds: on the default
    slow profile (180 kbps) a full-size screen in VP9 or VP8 fell into a
    keyframe loop after a codec change in the middle of the share. One
    1920x1080 keyframe costs seconds of that bitrate; the change asks for
    several, the viewer sees nothing for longer than the three seconds it
    waits before asking again, and every frame becomes a keyframe. Measured
    per 12 s, loss-free: VP9 2 to 4 frames at 1920x1080 and at 1280x720, 87 at
    960x540; VP8 12, 61 and 90; AV1 119 at full size (its keyframes are small).
    The same on the production server: VP9 2 frames in 12 s. VP9 from the
    start of a share did not loop in Chromium (10 fps at 34 kbps). The
    sender's screen adaptation only watched the bitrate, which stays inside
    the cap. It now also compares the frames the screen offers with the
    frames the encoder makes (`screenShareStarving`); below 2 a second for two
    samples it sends the next smaller size (1.5, 2, 3) and keeps the starved
    size ruled out for three minutes or until the budget grows. Browser
    scenario "a shared screen too large for its bitrate shrinks until it
    moves again": 4 frames in the first 12 s, then 76 (Chromium) and 46
    (Firefox). Where the browser does not report its video source, only an
    encoder using half its budget for less than a frame a second counts, so
    a slow VP8 encoder in Firefox (6 to 8 frames in 12 s at 55 kbps) is not
    caught. A smaller picture helps Firefox as much: per 12 s at 180 kbps,
    VP9 made 5, 24, 58 and 73 frames at 1920x1080, 1280x720, 960x540 and
    640x360, and VP8 12, 14, 48 and 70; in those runs the rule did shrink
    Firefox's share (to 1280x720, then 853x480), because its encoder was
    using the budget. What starvation teaches is kept per codec: a share that shrank
    in VP9 is full size again within one sample of being sent in AV1, and
    shrinks at once when the room returns to VP9. For 20 s after a codec
    change the rule samples every 2 s instead of every 5 s: measured from the
    codec pick on a moving 1920x1080 screen at 180 kbps, the share shrank
    after 12 to 16 s and moved again (ten frames in four seconds) after 21 to
    29 s before, and shrinks after 6 to 7 s and moves after 14 to 17 s now, in
    Chromium and Firefox. Two things the short samples must not do, both seen
    in the first attempt: the bitrate rule does not read them (it cut the
    frame-rate cap from 15 to between 7 and 12 after every codec change), and
    the sample right after a size change is not judged (it holds the new
    size's keyframe and took the picture straight on to 960x540).
  - B22, video many seconds late with nothing lost: a sender whose profile
    reaches `MAX_VIDEO_BITRATE` encodes at exactly the rate the SFU's pacer
    lets through, and is 1 to 3% over it once packet headers and the
    encoder's own overshoot are counted. The pacing queue then only grows.
    With room for 4 frames (before B19) that was a steady trickle of dropped
    frames; with room for 64 it was delay: a browser sharing a moving screen
    through a 300 kbps limit had every frame reach the viewers 12 s late (63
    frames queued, 0 dropped, so no counter showed it). The same follows a
    keyframe at any limit it is large against. The pacer now sends a frame
    that has waited 250 ms at one and a half times the rate and one that has
    waited a second at twice the rate, until the backlog is gone. Same
    browser run after: at most 5 frames queued, and steady state no longer
    grows. Synthetic, 20% over the rate for 20 s: longest wait 3.2 s before,
    0.2 s after. `slowmeet_video_frame_wait_max_ms` and
    `slowmeet_video_frame_queue_peak_frames` now show this delay.
    `TestASenderALittleOverTheRateDoesNotFallBehind`,
    `TestPacedVideoBytesSpeedUpALateFrame`.
  - B23, keyframes asked for while one was already on its way: a new viewer
    of a stream, a layer switch, and a publisher's renegotiation each sent
    three requests 250 ms apart, whether or not a keyframe was arriving. A
    sender on a small bitrate needs seconds to deliver one, so the request
    and both repeats went out while the first keyframe of a new screen share
    was still arriving (it would have reached the new viewer whole), and
    the encoder answered them one after another: 4 keyframes of about
    250 KB in the first 20 s of a 720p VP8 screen at 300 kbps, the viewer
    showed 5 of 23 frames and the pacer was 12 s behind. The SFU now reads
    the few header bits that mark a keyframe's first packet in VP8, VP9, AV1
    and H.264 (`startsVideoKeyFrame`; counts checked against the browser's
    own in all four), and neither asks nor repeats while a keyframe has
    started to arrive and not yet gone out, or once one has gone out since
    the request. Same run after: 2 keyframes (the second from a resolution
    step), no request, 16 of 19 frames shown, at most 1.2 s behind; AV1 at
    1920x1080: 3 keyframes before, 1 after. A viewer's own request (it asks
    every few seconds while it shows nothing) is likewise not passed on while
    a keyframe is arriving, queued, being sent, or was sent in the last
    250 ms: after a codec change in the middle of a 1080p share at 180 kbps
    the sender received 9 requests and made 7 keyframes in the first seconds
    before, 4 and 4 after. That change still costs 14 to 17 s of a crawling
    picture in VP9 (21 to 29 s before the faster sampling described under
    B21) until the sender has shrunk it and the smaller picture's keyframe
    has arrived; one full-size VP9 keyframe is simply seconds of that
    bitrate.
    `slowmeet_video_keyframes_total` counts keyframes.
    `TestVideoKeyFrameStartIsRecognisedPerCodec`, `TestKeyFrameComing`,
    `TestKeyFrameInTransit`, `TestKeyFramesAreCountedOnceAndMarkedOnTheirWayOut`,
    `TestKeyFrameRequestIsNotRepeatedOnceAKeyFrameIsComing`; browser scenario
    "a sender at the server's bitrate limit does not fall seconds behind"
    covers B22 and B23 together.
  - B24, a participant with the camera off called "poor" on a clean link: a
    browser answers a short disturbance by cutting its send estimate to
    about what it is sending, and only video brings the estimate back; with
    audio alone nothing probes the path. An estimate under 220 kbps counted
    as a poor link whatever the participant had to send. Measured in
    `light-senders-after-disturbance`: four participants on clean 20 mbit
    links, 1.5 s of 175 ms extra delay on each one's own traffic, 40 s
    watched, then the cameras that were off turned on. Before, in 5 runs
    and 5 more pinned to two CPUs beside four busy loops:

    | sender | sends | estimate | under 220 kbps | ladder | camera turned on |
    | --- | --- | --- | --- | --- | --- |
    | camera off, microphone on | 92-97 kbps | 900-1780 -> 115-119 | the whole 40 s, 10 of 10 | 3 -> 0 in 5 s, 10 of 10 | at level 0; 23.5-25.3 s to the top |
    | camera off, muted | 10 kbps | unchanged in 5 of 5; pinned: -> 115 in 4 of 5 | pinned: the whole 40 s | pinned: 3 -> 0, 4 of 5 | pinned: at level 0; 24.7-67.5 s to the top |
    | camera on, top level (the fake camera sends about 200 kbps) | 200-215 kbps | 630-1930 -> 152-190 | 1-4 s | 3 -> 2, in 3 runs 1, back at 3 | |
    | camera on, fixed "slow" profile | 150-180 kbps | 500-1500 -> 125-149 | 1-12 s | none (fixed) | |

    At level 0 the ladder also sets the audio bitrate: the participant with
    the microphone on went from about 95 to about 40 kbps on the wire, on a
    clean link, for as long as its camera stayed off. 10 % upload loss for
    1.5 s instead of the delay moved no estimate (3 runs).
    Now the estimate is left out of the verdict while the participant
    encodes no video frame (`sendEstimateForVerdict` in
    `web/js/adaptation-policy.js`; round trip, loss and jitter still count;
    an automatic pause keeps its own rules). Frames, not bytes: a first
    version asked whether any video-stream bytes were sent, and passed 28
    runs of the scenario alone, in a fresh room (both camera-off
    participants at level 3 after the 40 s and when the camera came on, the
    audio at 90-97 kbps, the estimate itself still at 115 kbps, as it must).
    Run after other scenarios in the same room it did nothing: there a
    participant with the camera off was still sending 70 to 294 kbps of
    video-stream bytes with 0 frames, and was "poor" for the whole 40 s
    again. (I took those bytes for the browser padding its idle stream.
    They were resends the server went on asking for: B25.)
    The scenario checks that a camera-off participant never reads as "poor"
    once the disturbance is over while its estimate is under the bar, that
    it is at level 3 after the 40 s and when its camera comes on, and that
    its audio is not cut. It repeats the disturbance up to three times when
    no camera-off estimate was cut (the microphone-on participant's came
    back by itself within 2 s in 2 of 7 runs). It says whether the rule was
    exercised instead of failing when it was not: in CI it first ran after
    three other scenarios, the camera-off and the audio-only participant
    were resending 236 and 635 kbps (B25), no estimate starved, and a check
    that demanded a starved estimate failed the job with every other check
    holding.
    Left as it is: (1) the camera turned on while the estimate is still
    starved. With the microphone on the estimate was back over 400 kbps
    within 2 s and the level stayed 3 (18 of 18 starts). A muted participant
    sent about 43 kbps for 6 to 9 s first and went 3 -> 2 for 7 to 9 s (12
    of 14). Leaving the first 4 s of video out of the verdict as well only
    moved that step 4 s later (6 of 6), so it was taken out again. (2) The
    two camera-on rows of the table: with video flowing, a cut estimate and
    a thin link read the same, and the step lasts seconds. A real camera at
    the top level sends about 650 kbps, and 0.85 of that stays over the bar.
    Audio-only mode ("Protect audio") was left out at first: it sets the
    flag an automatic pause sets (`videoSuspended`), for which the rule kept
    the estimate. Measured beside the others in the same room (the scenario's
    third participant, in place of the fixed "slow" camera), 2 of 2 runs:
    "poor" for the 36 s watched, ladder 3 -> 0, 93-96 -> 39-40 kbps on the
    wire, video back at level 0 and 23.9 s to the top, while the camera-off
    participant next to it was untouched. The rule now makes its exception
    for an automatic pause only (`videoSuspendedAutomatically`).
    The test camera is not a real camera, and none of this was run in
    Firefox or Safari.
  - B25, the server asking for the same packet without end: the SFU's NACK
    generator ran with the library's defaults. It asks again for every
    missing packet every 100 ms for as long as the packet is among the last
    512 it expects, with no limit, and it does not see the resend arrive
    (that comes on the retransmission stream), so it went on asking for
    packets it already had. B8 had cut the viewers' NACKs and left this one.
    Measured in `resends-under-upload-loss` (opt-in): three cameras of about
    110 kbps on 10 % upload loss for 30 s, a fourth participant watching on
    a clean link, then the link clean, then the video off.

    | at most | resent per sender in the loss | on the wire per sender | the viewer gets (45 fps clean) | frozen, summed | after the video is off |
    | --- | --- | --- | --- | --- | --- |
    | no limit | 839-898 kbps | 1132-1354 kbps | 10 fps | 62 s | 49-1003 kbps and 10 NACKs a second, for good |
    | 8 | 60-108 | 229-334 | 9.9, 10 | 51, 52 s | 0 |
    | 4 | 24-53 | 158-265 | 14.7, 14.7 | 28, 32 s | 0 |
    | 3 | 23-38 | 198-254 | 12.8, 14.6 | 53, 44 s | 0 |
    | 2 | 14-25 | 150-249 | 15.6, 15.5 | 30, 29 s | 0 |

    One run without a limit, two with each. So a lossy upload carried 8 to
    10 times its video in resends, about 80 to 95 for every packet lost, and
    the picture was worse for it. When the video stopped the window stopped
    moving and the asking never ended: in another run a muted participant
    with the camera off sent 1.3 mbit/s for the two minutes watched. With
    the video off before the link went bad nothing was resent at all, which
    is why a fresh room never showed it. Without a limit the senders'
    ladders also stayed at the top level through the loss (the resends hid
    it from them); with one they step down, as they are meant to on a lossy
    upload. On the `moderate` tier (200 kbit, 200 ms, 8 %) the picture is
    gone with or without a limit; afterwards the viewer got 9.6 fps without
    one and 18.9 and 23.5 with 2 and 4, and without one the senders went on
    resending 848 to 1332 kbps.
    The limit was 2 (`MaxNacksPerLostPacket` in `internal/webrtc/peer.go`)
    and is 3 since B29 and 5 since B30. Runs with 2, 3 and 4 could not be told apart by
    picture here (two runs of one limit differ as much as two limits do;
    when each sender's ladder steps down decides more), so it was the
    smallest: two requests repair 99 % of what a random 10 % loss takes,
    and on a slow link every further request is a duplicate resend.
    `TestIngressAsksForALostVideoPacketAFewTimesOnly` (15 or 16 requests in
    1.5 s of silence without the limit).
    Checked for what the resends may have been hiding: the Go weak-network
    suite, `slow-uplink-room`, `bursty-link-room`, `all-impaired-room` and
    the two-person suite pass unchanged. In `one-fast-three-bad-uplinks`
    the participant on the good link stepped down once, reading 10.4 % in
    the second the bad uploads were armed, in 1 of 5 runs with the limit
    and 0 of 4 without; in the other runs it read 0 to 1.6 % there with or
    without it. The same check had failed twice on CI before the limit
    existed (`96bd515`, `9e97763`), so the limit is not shown to be its
    cause, and not shown not to add to it.
    Not done: telling the generator that a resend arrived, so that it stops
    at once. One browser, a test camera, random loss on an emulated link.
  - B26, the resend of a frame that never reached the SFU was dropped: a
    frame lost whole on a publisher's upload (the test camera's frames are
    about one packet each, so every lost packet is one) is noticed only
    when the next frame arrives. The publisher resends it, and
    `queueVideoPacket` (`internal/media/video_repair.go`) dropped the
    resend, because it passed a late packet on only into a frame that had
    gone out without it. The viewers waited for a keyframe, about one every
    three seconds per sender. Asking sooner did not help (the generator
    looking every 20 or 40 ms instead of 100: 9.7 to 14.5 fps against 12.6
    and 14.4), since the hole is seen only when the next frame comes.
    The frame history now knows which frames the server threw away itself
    (frame-rate limit, full queue, too large, incomplete when the next
    frame began: their packets stay dropped, as B8 wants) and passes a late
    packet of any other missing frame on as a one-packet frame, once, when
    an older frame went out within the repair window (`passOnMissingFrame`).
    Three cameras on 10 % upload loss for 30 s, a fourth participant
    watching (`resends-under-upload-loss`), two runs each:

    | senders | the viewer got, before | after | frozen, summed, before | after | keyframes, before | after |
    | --- | --- | --- | --- | --- | --- | --- |
    | fixed "high" (45 fps encoded) | 9.4, 10.9 fps | 40.2, 41.0 fps | 69, 60 s | 11.3, 7.3 s | 30, 28 | 20, 12 |
    | Automatic (the ladder at level 0) | 12.6, 14.4 fps | 21.1, 19.5 fps | 25, 27 s | 12.5, 10.0 s | 15, 18 | 17, 15 |

    The senders resent 13 to 25 kbps each in every run.
    `TestRouterForwardsTheResendOfAFrameLostWhole` (the publisher resends,
    the receiver gets the packet; it never did before),
    `TestResendOfAFrameThatNeverArrivedIsPassedOnOnce`,
    `TestResendOfAFrameThrownAwayOnPurposeIsNotReplayed`,
    `TestResendFromOutsideTheForwardedFramesIsNotReplayed`.
    Measured with one-packet frames, the best case for it: a real camera's
    frames are several packets and it loses whole frames less often.
  - B27, the ladder walking to the floor on upload loss that resends
    repair: a sample with more than 5 % upload loss (the SFU's receiver
    reports, counted before any resend) was a poor sample whatever else the
    page knew, so two in a row stepped the sender down and no climb was
    counted while it lasted. Right while a lost frame stayed lost, and
    right on a link that loses packets because it is full. Since B26 a
    link that loses them at random with room to spare is repaired without
    sending less, and the floor only costs frames. What separates the two
    on the sender's own page is the browser's send estimate against what
    is being sent (video and audio), medians over the 30 s, per sender:

    | the three senders' link | held at | sent | estimate | upload loss read | round trip |
    | --- | --- | --- | --- | --- | --- |
    | 5 % at random | "high" | 221–232 kbps | 919–962 | 4.2–5.0 % | 20 ms |
    | 10 % at random | "high" | 219–263 kbps | 913–1810 | 5.0–7.7 % | 20 ms |
    | 20 % at random | "high" | 200–235 kbps | 200–309 | 9.4–10.7 % | 20 ms |
    | 30 % at random | "high" | 161–230 kbps | 159–228 | 14.3–14.8 % | 20 ms |
    | 300 kbit and 8 % (`thin-uplink`) | "high" | 143–167 kbps | 145 | 14.3–20.5 % | 90–116 ms |
    | 300 kbit and 8 % (`thin-uplink`) | Automatic, at the floor | 81–85 kbps | 77–87 | 0–11.1 % | 60–69 ms |

    The round trip does not separate them (on the thin link it stays under
    its poor bar). Upload loss over 5 % is now a poor sample, and holds
    back a climb, only while the estimate is under twice what is sent
    (`uploadLossShowsAFullLink`); with no estimate or nothing sent the loss
    alone decides, as before. What the viewer of the three cameras got in
    the 30 s, of 45 frames a second (`resends-under-upload-loss`):

    | the three senders' link | held at "high" | Automatic, before | Automatic, after |
    | --- | --- | --- | --- |
    | 5 % at random | 43.7 fps, 2.8 s frozen | 36.5 fps, 4.5 s (levels 2, 0, 1) | 44.6 fps, 3.6 s (level 3) |
    | 10 % at random | 40.2, 41.0, 43.5 fps; 11.3, 7.3, 12.2 s | 21.1, 19.5 fps; 12.5, 10.0 s (level 0) | 44.2, 41.9 fps; 6.6, 11.3 s (level 3) |
    | 300 kbit and 8 % | 6.1, 9.0 fps; 67.5, 63.9 s; audio loss 27–61 % | 13.4, 14.9 fps; 13.2, 14.1 s; audio loss 8–10 % | 13.5, 12.4 fps; 15.8, 22.2 s; audio loss 10–12 % (level 0) |

    On the thin link the ladder is the cure and still acts: those samples
    are poor on the estimate itself (under 220 kbps) for 23 to 28 of the
    30 s. The audio loss the listener hears from a sender on 10 % random
    loss is 8 to 10 % held or not: audio is not resent.
    Unit cases in `scripts/test-adaptation.js` and
    `scripts/test-room-network-scenarios.js` (loss with room to spare
    holds the level and does not hold back a climb; the same loss with the
    estimate near the send rate walks to the floor; no estimate, the old
    rule). Random loss on an emulated link and a test camera of about
    110 kbps at "high": real loss comes in bursts, and a real camera sends
    more, so its estimate has less room over it (measured in B28: it has
    not, see the open note above).
  - B28, a frame that lost its last packet thrown away at the SFU: the
    runs of B26 and B27 used Chromium's test pattern, a packet a frame.
    `MEDIA_E2E_FAKE_VIDEO_FILE` plays a file as the camera instead; a noisy
    640x480 picture (`ffmpeg -f lavfi -i testsrc2=size=640x480:rate=15 -vf
    noise=alls=25:allf=t,format=yuv420p -t 4 busy.y4m`) gives 648 kbps at
    "high", about five packets a frame. With it the gains of B26 mostly
    went: a frame whose last packet is lost has no marker when the next
    frame begins, and the server threw away the packets of it that did
    arrive, counted it as incomplete and asked for a keyframe; the resend
    of the last packet completed nothing. One frame in ten at 10 % loss,
    and a keyframe of thirty packets rarely arrives whole. A frame with a
    hole in the middle never had the problem: it goes out when its marker
    comes and the resend follows.
    The frame without its end now goes out when the next frame begins, and
    its record in the frame history reaches to the packet before the one
    that began the next frame, so the resend of the end is passed on once
    like any other late packet (`forwardFrameWithoutEnd`). A frame the
    frame-rate limit or a full queue refuses is still dropped and answered
    with a keyframe. Three cameras on random upload loss for 30 s, a
    fourth participant watching, 45 frames a second sent
    (`resends-under-upload-loss`):

    | senders | the viewer got, before | after | frozen, summed, before | after | frames thrown away as incomplete, before | keyframes, before | after |
    | --- | --- | --- | --- | --- | --- | --- | --- |
    | 10 %, fixed "high" | 25.9, 27.9 fps | 33.8, 36.9 fps | 39.2, 35.7 s | 27.3, 20.4 s | 103, 100 | 67, 71 | 7, 5 |
    | 10 %, Automatic | 25.6 fps | 33.7 fps | 39.0 s | 24.2 s | 108 | 66 | 7 |
    | 5 %, fixed "high" | 34.3 fps | 40.4 fps | 23.1 s | 8.0 s | 70 | 57 | 3 |

    What is left at 10 % is the wait for the resend, about a tenth of a
    second for four frames in ten. One run each where one number stands.
    `TestFrameThatLostItsLastPacketReachesTheViewers`,
    `TestFrameThatLostItsEndAndTheNextItsStartReachesTheViewers`,
    `TestFrameWithoutItsMarkerIsForwardedWhenTheNextBegins`.
    Random loss on an emulated link, and a noisy picture that always fills
    the profile's bitrate, which a real camera's picture does not.
  - B29, two requests leaving a viewer frozen for three seconds at a time:
    what was left after B28 at 10 % loss was not the wait for resends but a
    few long stops, about two a camera in 30 s. Two requests leave one lost
    packet in a hundred unrepaired at 10 % loss; the viewer's browser then
    waits about three seconds before it asks for a keyframe. B25 chose 2
    with a camera of a packet a frame, before the server passed resends
    on, when 2, 3 and 4 could not be told apart. With the busy camera of
    B28 they can. Three senders held at "high" on random upload loss for
    30 s, what the viewer got of 45 frames a second:

    | upload loss | requests | the viewer got | frozen, summed | keyframes | resent per sender |
    | --- | --- | --- | --- | --- | --- |
    | 5 % | 2 | 40.4 fps | 8.0 s | 3 | 60–68 kbps |
    | 5 % | 3 | 44.9 fps | 2.1 s | 0 | 86–105 kbps |
    | 10 % | 2 | 33.8, 36.9, 35.4 fps | 27.3, 20.4, 26.5 s | 7, 5 | 119–142 kbps |
    | 10 % | 3 | 41.7, 43.4 fps | 14.0, 9.7 s | 2, 1 | 155–208 kbps |
    | 10 % | 4 | 45.0, 45.0 fps | 7.4, 10.2 s | 0, 0 | 217–256 kbps |
    | 20 % | 2 | 22.0 fps | 40.0 s | 11 | 29–96 kbps |
    | 20 % | 3 | 42.0 fps | 18.1 s | 1 | 97–149 kbps |

    The streams are about 1000 kbps at 5 and 10 % and 270 to 400 at 20 %,
    where the browser has cut its estimate. On a link that is full
    (`thin-uplink`, 300 kbit and 8 %, Automatic, the senders at the floor)
    the limits could not be told apart: 8.2 and 9.4 fps with 2, 7.1 with 3,
    5.3 and 11.6 with 4; 22 to 38 s frozen and 8 to 15 % audio loss in
    every setting. The viewer's buffer held a frame 70 to 72 ms in every
    run. The limit became 3: most of the gain for a third more resends. 4
    measured better at 10 %; the server still asked for packets whose
    resend had arrived, so with four requests three resends in four
    brought a packet it already had. B30 mended that.
    `TestIngressAsksForALostVideoPacketAFewTimesOnly` follows the constant.
  - B30, the server asking again for a packet whose resend had arrived:
    the library's NACK generator (`pion/interceptor`, `pkg/nack`) logs what
    arrives on the media stream and asks for the gaps every 100 ms. A
    resend comes on the retransmission stream and never reached that log,
    so a packet stayed missing for it and was asked for until the limit,
    and the publisher resent it each time. The log is private to the
    library. The server now has its own generator
    (`internal/webrtc/nack_generator.go`, after the library's, the same in
    when and how often it asks) that can be told a packet arrived; the
    late branch of `queueVideoPacket` tells it through the publisher's
    peer (`Peer.ResendArrived`). The responder, which answers the
    receivers' requests, stays the library's. In the integration test the
    publisher was asked 3 times for one lost packet, 2 of them after its
    resend had arrived; now once.
    Busy camera of B28, three senders held at "high" on random upload loss
    for 30 s, what the viewer got of 45 frames a second:

    | upload loss, round trip | generator, requests | the viewer got | frozen, summed | keyframes | resent per sender |
    | --- | --- | --- | --- | --- | --- |
    | 5 %, 20 ms | library's, 3 | 44.9 fps | 2.1 s | 0 | 86–105 kbps |
    | 5 %, 20 ms | own, 5 | 44.9 fps | 2.0 s | 0 | 26–40 kbps |
    | 10 %, 20 ms | library's, 3 | 41.7, 43.4 fps | 14.0, 9.7 s | 2, 1 | 155–208 kbps |
    | 10 %, 20 ms | own, 3 | 43.4, 41.7 fps | 8.1, 14.0 s | 1, 2 | 74–92 kbps |
    | 10 %, 20 ms | own, 4 | 43.3, 44.7 fps | 9.6, 10.6 s | 1, 0 | 65–78 kbps |
    | 10 %, 20 ms | own, 5 | 44.9, 45.1 fps | 8.8, 10.3 s | 0, 0 | 66–81 kbps |
    | 10 %, 160 ms | library's, 4 | 43.2, 44.6 fps | 37.0, 35.6 s | 1, 0 | 120–166 kbps |
    | 10 %, 160 ms | own, 3 | 39.9 fps | 40.1 s | 3 | 94–99 kbps |
    | 10 %, 160 ms | own, 5 | 44.9 fps | 39.6 s | 0 | 87–100 kbps |
    | 20 %, 20 ms | own, 3 | 33.0 fps | 25.1 s | 5 | 13–55 kbps |
    | 20 %, 20 ms | own, 5 | 40.1 fps | 15.7 s | 2 | 26–43 kbps |

    A further request now costs a resend only when one is needed, so the
    resends are the same at 3, 4 and 5, and less than half of what the
    library's generator drew. The limit is 5
    (`MaxNacksPerLostPacket`); it stays for the packets that never come,
    the last ones of a camera that was turned off. On the slow round trip
    the second request leaves before the first resend can be back, so
    less is saved there. On `thin-uplink` (300 kbit and 8 %, Automatic)
    the viewer got 9.6 fps with 3 and 6.8 with 5, 31 and 33 s frozen, 10
    to 12 % audio loss, inside the spread of that link's runs (5 to 12
    fps). One run each where one number stands; another session ran Go
    tests on the machine during the runs with 5 requests at 5, 10 and 20 %
    (load 14 to 24).
    `TestIngressStopsAskingOnceTheResendArrived`, `TestNackGenerator*` in
    `internal/webrtc/nack_generator_test.go`.
    The generator is the library's code taken over: when the library is
    brought up to date it has to be compared by hand.
  - B31, the two lowest camera profiles costing a viewer its frames: B26
    to B30 were measured with senders held at "high". On Automatic, with
    the busy camera of B28, three senders and a fourth watching, 30 s on
    the bad link, what the viewer got of 45 frames a second:

    | the senders' link | Automatic | held at "high" | where the ladders were |
    | --- | --- | --- | --- |
    | 5 % upload loss | 45.0, 44.8 fps; 5.8, 2.2 s frozen | 44.9 fps; 2.0 s | level 3, some seconds at 2 |
    | 10 % | 43.5, 43.7 fps; 6.9, 5.3 s | 45.1 fps; 8.8 s | levels 3 and 2 |
    | 20 % | 22.8, 21.7 fps; 15.9, 15.6 s | 39.8 fps; 13.0 s | 11 to 20 s at level 0, 5 to 12 s at level 1 |
    | 10 %, round trip 160 ms | 30.1 fps; 28.6 s | 44.9 fps; 39.6 s | 20 to 25 s at level 1 |
    | 300 kbit and 8 % (`thin-uplink`) | 8.0, 6.3 fps; 27.6, 26.6 s; audio loss 8 to 12 % | 6.7, 10.4 fps; 62.8, 56.2 s; audio loss 28 to 53 % | 19 to 23 s at level 0 |

    At 5 and 10 % the repairs reach a call left on Automatic. At 20 % and
    on the slow round trip the ladder cost 15 to 17 frames a second and the
    listener lost the same audio either way; on the full link it is what
    keeps the audio. The page cannot tell the two apart (open note above).
    What costs the frames is that level 0 sent 5 and level 1 sent 10 a
    second; the viewer's picture was 240 high in every run, held or not.
    A browser held at "high" on the same small budget (170 to 270 kbps at
    20 % loss) keeps 15 and shrinks the picture. And what protects the
    audio on the full link is the low levels' bitrate (90 and 180 kbps),
    not their frame rate. Tried, on Automatic:

    | the senders' link | levels 0 and 1 at 5 and 10 fps (before) | at 10 and 15 (now) | both at 15 |
    | --- | --- | --- | --- |
    | 20 % | 22.8, 21.7 fps; 15.9, 15.6 s frozen | 35.9, 32.4 fps; 13.3, 14.4 s | 42.0, 43.0 fps; 18.3, 21.1 s |
    | 10 %, round trip 160 ms | 30.1 fps; 28.6 s | 35.9 fps; 26.0 s | 43.5 fps; 37.1 s |
    | `thin-uplink`, the viewer | 6.3 to 9.6 fps; 26.6 to 32.6 s (four runs) | 10.0 to 12.8 fps; 19.9 to 34.9 s (four) | 7.6 to 23.8 fps; 25.3 to 42.0 s (five) |
    | `thin-uplink`, audio loss per sender | 8 to 12 %, mean 10.5 | 8.3 to 15.4 %, mean 11.0 | 9.8 to 18.9 %, mean 13.0 |

    Both at 15 gives the most frames and costs audio on the full link, why
    is not known (the senders put the same 77 to 94 kbps on the wire), so
    the profiles are 10 and 15 (`profiles` in `web/js/app.js`). At the
    floor on the full link a sender encodes 3 to 6 frames a second
    whatever the limit says; 90 kbps does not carry more of this picture.
    The same two profiles are what a user gets who picks "slow" or "very
    slow" by hand. Audio loss at 20 % is 18 to 22 % in every column: audio
    is not resent. Random loss on an emulated link and a noisy picture.
  - B32, a lost packet waiting up to 100 ms before it was asked for: what
    was left after B30 on a lossy upload is short stops, each a frame
    waiting for one resend. The generator looked for gaps every 100 ms.
    It now looks every 20 ms and leaves a packet it has asked for alone
    for 100 ms, as before (`nackInterval`, `nackRetry` in
    `internal/webrtc/nack_generator.go`); one with no stream to ask for
    does not look at all. Busy camera of B28, three senders held at "high",
    30 s, the viewer at 45 of 45 frames a second unless said:

    | upload loss | the server looks, asks again after | stops | frozen, summed | resent per sender |
    | --- | --- | --- | --- | --- |
    | 10 % | every 100 ms, 100 ms (before) | 28, 31, 33, 34, 37 | 7.9, 8.4, 8.8, 8.8, 10.3 s | 65–81 kbps |
    | 10 % | every 20 ms, 100 ms (now) | 21, 10 | 5.9, 2.9 s | 68–77 kbps |
    | 10 % | every 50 ms, 50 ms | 4 | 1.0 s | 84–92 kbps |
    | 10 % | every 20 ms, 20 ms | 0, 1 | 0, 0.2 s | 164–210 kbps |
    | 10 % | every 20 ms, timed to resends, smoothed | 41, 49 | 13.4, 16.9 s | 65–82 kbps |
    | 10 % | every 20 ms, timed to the quickest resend | 5, 5 | 1.2, 1.2 s | 89–106 kbps |
    | 20 % | every 100 ms, 100 ms (before) | 58, 39 | 16.3, 13.0 s | 81–98 kbps |
    | 20 % | every 20 ms, 100 ms (now) | 51, 47 | 14.5, 14.3 s | 82–106 kbps |
    | 20 % | every 20 ms, timed to resends, smoothed | 106 | 43.4 s | 67–96 kbps |
    | 20 % | every 20 ms, timed to the quickest resend | 10; 37 fps, 5 keyframes | 14.2 s | 121–131 kbps |

    The first request sooner is worth a third to two thirds of the stops
    at 10 % and nothing clear at 20 %. Most of the stops that are left are
    the second try: one resend in ten is lost itself and waits the 100 ms.
    Asking again sooner removes them and was not kept (B35 has since made
    the second request alone sooner, where resends are quick). At every look it
    draws two to three resends a lost packet. Timed to how long resends
    take, smoothed, every resend that answered a second request pushed the
    time up and it ended longer than 100 ms. Timed to the quickest of the
    latest sixteen it worked at 10 %, but at 20 % the five requests are
    spent within 200 ms and the viewer lost frames and got keyframes
    again, and on the full link the listener lost 15 to 25 % of the audio.
    On `thin-uplink`, Automatic, same day, four runs each: 19.4 % of the
    audio lost per sender with the old setting (12 to 29), 14.4 % with the
    new (11.5 to 18.4).
    `TestNackGeneratorLeavesAPacketItAskedForUntilTheRetryTime`,
    `TestNackGeneratorAsksAgainAtALookThatComesSlightlyEarly`,
    `TestNackGeneratorStartsLookingWhenAStreamIsBound`.
    On a round trip of 160 ms, one run: 108 stops and 30.0 s frozen against
    115 to 131 and about 40 s before; the round trip is most of the wait
    there. Resends stay at about 18 % of the stream. Random loss on an
    emulated link and a noisy picture.
  - B33, a high network priority on the audio sender costing the audio on
    a full link: seen in passing in B32's runs. On `thin-uplink` (300 kbit
    and 8 %, shared by the three senders, Automatic, the busy camera) the
    listener lost 8 to 15 % of each sender's audio on 3 December and 12 to
    29 % on 5 December with the same request setting; in between came a
    rebase onto about 150 commits of other work and a reboot. The code of
    3 December and master, turn about on one afternoon, say it is the code.
    The senders at the lowest level send half again as much video on
    master for about the same send estimate (58 to 98 kbps against 74 to
    84), three of them overfill the link, a queue builds and the audio
    pays. `c5db27a` set `priority` and `networkPriority` to "high" on the
    audio sender, so that audio wins the send budget on a thin uplink
    (`applyAudioSenderBitrate`, `web/js/app.js`). Each line by itself:

    | audio sender | audio lost per sender | video per sender at the floor | on the wire | round trip |
    | --- | --- | --- | --- | --- |
    | code of 3 December (neither), four runs | 9.7–12.5 %, mean 11.3 | 38–49 kbps | 79–87 kbps | 60–71 ms |
    | master (both), four runs | 12–24 %, mean 18.4 | 58–85 kbps | 91–132 kbps | 60–101 ms |
    | master, neither, two runs | 8–10.2 % | 43–49 kbps | 83–86 kbps | 60–67 ms |
    | master, `priority` only, two runs | 9.6–11.5 % | 42–48 kbps | 76–89 kbps | 60–64 ms |
    | master, `networkPriority` only, two runs | 12.2–25.5 % | 59–69 kbps | 97–105 kbps | 88–106 ms |
    | after the change, four runs | 8.2–11.5 %, mean 9.9 | 37–48 kbps | 76–87 kbps | 60 ms |

    `networkPriority` is taken out; `priority` stays. Why a mark for
    routers changes how much the camera sends is not known: the emulated
    link sorts packets by port (`roomQdiscCommands` in
    `scripts/netem-tiers.js`), not by the mark. One machine and one
    emulated link; whether `priority` alone buys the audio anything is
    not measured here (its own runs are in
    `docs/two-good-two-bad-options.md`, item 13).
    `scripts/test-media-fixes.js` asks that the line stays out.
  - B34, a shared screen frozen for six seconds and then shrunk after a
    codec change: seen in the live check of 5 December (the screen changed
    from AV1 to VP9: "0 of 64" frames in the next 12 s) and reproduced
    locally 3 of 3 with no loss. That zero is partly the check's counting
    (the viewer's old stream ends in the window and takes its count with
    it). Counted stream by stream, second by second, a 1920x1080 share:

    | after AV1 to VP9 | requests to the sender in the first second | keyframes made | no new frame for | then |
    | --- | --- | --- | --- | --- |
    | before | 3 | 3 | about 6 s (the viewer had 2 frames) | shrunk to 1280x720, 10 fps, stays there |
    | repeats 1 s apart (now) | 1 | 2 | about 4 s | 1920x1080, 10 fps |

    The server asks a publisher for a keyframe up to three times, 250 ms
    apart, and stops once one has started to arrive (`keyFrameComing`,
    B23). A camera's does within 250 ms. A full-size screen's does not
    right after a codec change, so all three went out, the browser made
    three full keyframes in a second and then encoded nothing while it
    paid for them, and the page, taking the encoder for starved, shrank
    the share (B21). The repeats to a screen are now a second apart
    (`screenKeyFrameRetryDelay`, `keyFrameRetryDelay` in
    `internal/media/router.go`); a camera's stay at 250 ms.
    VP9 to AV1 has no stall. AV1 to H.264 is not this and is unchanged:
    one request before and after, and the encoder gives nothing until the
    page shrinks the share at about 6 s. Still two keyframes for one
    request, and about 4 s without a frame: the first request reaches the
    browser while its new encoder is making its first keyframe anyway.
    Headless Chrome with software encoders on one machine; a generated
    screen in which a small counter changes.
    `TestScreenKeyFrameRequestsAreRepeatedMoreSlowly`.
  - B35, a packet whose first resend was lost waiting 100 ms for the
    second request: what B32 left on a lossy upload. The second request
    for a packet now goes out after 60 ms instead of 100 while the
    stream's resends are quick: while at least half of its latest sixteen
    came within 60 ms, each counted from the first request for its packet
    (`nackEarlyRetry`, `resendsAreQuick` in
    `internal/webrtc/nack_generator.go`). The third to fifth request wait
    100 ms as before, so the five are not spent at once (what B32 saw at
    20 %). Busy camera of B28, three senders held at "high", 30 s, one run
    at a time, the code before and after turn about on 6 December; the
    viewer at 45 of 45 frames a second at 10 %:

    | upload loss | second request after | stops | frozen, summed | resent per sender | a frame waits in the viewer's buffer |
    | --- | --- | --- | --- | --- | --- |
    | 10 % | 100 ms (before), five runs | 21, 19, 13, 18, 22 | 5.7, 5.1, 3.7, 4.6, 6.2 s | 67–86 kbps, mean 74 | 41–47 ms |
    | 10 % | 60 ms where resends are quick (now), five runs | 11, 7, 11, 13, 10 | 3.1, 1.9, 2.9, 3.5, 2.7 s | 71–94 kbps, mean 83 | 37–41 ms |
    | 20 % | 100 ms (before), 21 runs | 28–51, mean 41 | 9.6–17.5 s, mean 13.7 | 16–90 kbps, mean 46 | 44–65 ms |
    | 20 % | 60 ms where resends are quick (now), 14 runs | 19–46, mean 34 | 8.2–14.6 s, mean 11.5 | 16–82 kbps, mean 49 | 41–51 ms |

    At 20 % the viewer got 35.8 to 44.8 frames a second before (mean
    41.1, 0 to 5 keyframes a run, mean 1.6) and 37.6 to 44.0 now (mean
    41.3, 0 to 2 keyframes, mean 1.1): no difference that these runs can
    show. That is not the 45 and no keyframe of B32's two runs at 20 %;
    twelve runs of the code before, untouched, read 38.1 to 44.8 with 0
    to 3 keyframes on this day, and why is not looked into. Runs at 20 %
    differ by up to 9 frames a second among themselves with the same
    code: in a first round (five runs and six) the new code was 2.2
    behind, in a second (four each) 1.4 ahead. Three runs at once at
    10 %: 16, 22, 21 and 13 stops before, 3 and 8 now. "Before" takes in
    the untouched code and builds with the early request switched off,
    "now" the final code and a measuring build with the same rule.

    What it costs: about 9 kbps a sender at 10 %. On this link (a round
    trip of 20 ms) a resend is back within 40 ms of its request for about
    16 % of the lost packets, within 60 ms for about 68 %, and takes
    longer than 100 ms for about 14 %; every one that takes longer than
    60 ms is now asked for twice, about 30 % of the lost packets against
    about 14 % before.

    Where resends are not quick nothing changes, counted in a build that
    counts its requests: on a round trip of 160 ms
    (`MEDIA_E2E_RESEND_DELAY=150ms`) no second request went early in two
    runs (103 and 112 stops against 113, 114 and 127 before; the round
    trip is the wait there), and on `thin-uplink` (300 kbit and 8 %,
    shared, Automatic) none in three runs. The listener there lost 8 to
    14.8 % of each sender's audio in seven runs with the new rule (mean
    11.3) and 8 to 18.8 % in nine runs before (mean 10.9).

    Tried first and dropped, the same day: taking a link for quick when
    the quickest of the latest sixteen resends came within 40 ms. With
    the second request after 40 ms, 60 % of the lost packets were asked
    for twice: 10, 10 and 7 stops for 77 to 116 kbps resent a sender
    (mean 98). With it after 60 ms the stops at 10 % were as now, but on
    the round trip of 160 ms a few resends come within 40 ms of a request
    by chance, and 1 to 18 second requests a sender went early there.
    Half of sixteen does not open on those.
    How long a round trip still counts as quick was not measured: only
    20 ms and 160 ms were. Random loss on an emulated link and a noisy
    picture; the logs are in `soak-artifacts/round18-early-repeat/`.
    `TestNackGeneratorAsksASecondTimeSoonerWhileResendsAreQuick`,
    `TestNackGeneratorAsksEarlyOnlyWhileHalfTheLatestResendsWereQuick`,
    `TestNackGeneratorTimesOnlyResendsItAskedFor`.
  - B36, the forwarded-loss meter missing what fell on the edge of its
    window (B1's measurement, `internal/media/forward_loss.go`). Found by
    reading, in a review of the video and measurement code on 7 December;
    B37 to B39 come from the same review. A window was closed by the first
    packet a second after it began and the next window began at that
    packet, so the sequence numbers skipped between the two were expected
    by neither. 50 packets 20 ms apart, 15 skipped with 300 ms of silence
    across the one-second mark, 50 more: 0.0 % in both windows, where 15 of
    115 were never forwarded. An outage of more than a second was never
    counted at all. The receivers then charged that loss to their own
    links, which is what the meter is there to prevent. The next window now
    expects from the number after the last one the window before it
    expected: 23.0 % for that case.
    Counting a silence brought three things with it, each found by a
    reviewer's probe and fixed with it:
    - A publication is not forwarded while nobody is subscribed to it or
      every receiver is on another simulcast layer, and its numbers run on.
      Counted, the receiver that came back found the layer reported as
      losing nearly everything, and every receiver caps a sender's camera
      at low on such a report. The router now tells the meter which
      packets it was not asked to forward (`forwardLoss.skip`, from
      `forwardAudioSized` and the pacer), and the count carries on behind
      the last of them. The note holds the sequence number, not only that
      there was a stretch: a resend of a packet from inside the stretch,
      forwarded first when the receiver was back, used a plain mark up
      and left 16 of 23 counted as lost.
    - The meter standing still, which it did before this change as well:
      a stretch of more than half the sequence space reads as backwards,
      every packet after it was taken for a late one, and the figure of
      before the stretch was reported as current until the numbers came
      round (25 537 packets, eight and a half minutes at 50 a second, in
      the probe). A participant alone in a room for eleven minutes is such
      a stretch for its audio. Gone with the note above.
    - A window left open when the last receiver went away being handed to
      the one that came back, minutes later, as the last complete window.
      An in-order packet that comes two seconds or more after the one
      before it now publishes nothing of the windows before it
      (`forwardStaleAfter`); an outage it ends is said at once, since the
      receivers count it with that packet.

    A randomized probe by a reviewer, 3000 runs of packets, gaps, late
    packets, stretches nobody was sent and silences against what a
    receiver would count, the code before against the code now: the meter
    standing still in 1193 runs before (35 s at worst) and none now; a
    figure of 5 % or more with nothing lost in the last three seconds in
    923 and 141; a second with 30 % or more really lost of which less than
    half was reported in 1494 and 15.
    What a call sees that it did not: after an outage of a sender's upload
    of a second or more, that sender is reported at a high figure for two
    seconds (91 % falling to 75 % after three seconds without a packet, in
    the probe). Receivers no longer take the outage for their own link. In a
    simulcast room they also cap that sender's camera at low for about
    five seconds after it is back (read from the client code, not run in
    a browser). With Opus DTX, one lost packet of a silent microphone
    reads 25 to 33 % audio loss for about a second wherever it falls;
    before, only where it fell inside a window.
    Left: a resend from a stretch nobody was sent that is forwarded after
    the first new packet can be counted in the window in progress (one
    window, as before); a paused screen share's packets are not noted, a
    screen's loss not being reported.
    Unit tests and the reviewers' probes only; the strict four-person
    suite passed 18 of 18 with it. It did not end the critical mark at
    second 1 of `one-fast-three-bad-uplinks` (see the closed note above).
    `TestForwardLossCountsGapOnWindowEdge`,
    `TestForwardLossLatePacketsAroundEdgeGap`,
    `TestForwardLossResendFromASkippedStretchDoesNotEndIt`,
    `TestForwardLossGoesOnAfterAStretchOfHalfTheSequenceSpace`,
    `TestForwardLossDropsWhatItHeldBeforeALongSilence`,
    `TestAudioNobodyWasSentIsNotForwardedLoss`,
    `TestVideoNobodyWasSentIsNotForwardedLoss`.
  - B37, a keyframe that passed while nobody received it holding back the
    next viewer's keyframe for up to five seconds. The arrival of a
    keyframe's first packet was recorded, the pacer threw the frame away
    for want of a receiver before recording that it went out, and so the
    keyframe counted as on its way until `keyFrameArrivalLimit` ran out:
    for a viewer who subscribed just after it the server's first request
    was not sent, the repeats ended as answered and the viewer's own
    request was refused (B23's rules, applied to a keyframe that was
    gone). The pacer now forgets the arrival of a keyframe it finds no
    receiver for (`keyFrameWentToNobody`), by the arrival time the frame
    carries, so a newer keyframe that has begun to arrive meanwhile is
    left alone. With that, a keyframe thrown away no longer ends a request
    series, and the repeats for a simulcast layer whose receiver had
    already moved off it asked for two more keyframes nobody would get
    (three requests where there was one); the repeats now end when nobody
    is selected on the layer. Read from the code and shown in unit tests,
    not seen in a call.
    `TestKeyFrameNobodyReceivedDoesNotHoldBackANewReceiver`,
    `TestKeyFrameOfAnUnselectedLayerDoesNotHoldBackTheSwitchToIt`,
    `TestKeyFrameNotYetTakenByThePacerStillHoldsRequestsBack`,
    `TestKeyFrameArrivingBehindADiscardedOneIsStillComing`,
    `TestKeyFrameWithoutItsEndThatNobodyReceivedIsNotComing`,
    `TestKeyFrameRepeatsEndWhenNobodyIsLeftOnTheLayer`.
  - B38, the download meter reporting an old window as fresh
    (`internal/webrtc/downlink_meter.go`). The first transport-cc feedback
    after a pause closed the window that was open before the pause and
    published it, and with the time of the last feedback just renewed the
    figure passed for current: 20 % loss from ten seconds ago, for about a
    second, to a participant whose page acts on it (`downlink_quality`).
    The feedback that ends two windows or more without any now starts the
    measurement again and publishes neither the open window nor the last
    complete one (`downlinkStaleAfter`, the age at which `quality` already
    reported nothing). Unit tests only.
    `TestDownlinkMeterDropsTheWindowFromBeforeAFeedbackGap`,
    `TestDownlinkMeterDropsTheClosedWindowFromBeforeAFeedbackGap`.
  - B39, the server's record of received packets marking the wrong one
    (`nackReceiveLog.add` in `internal/webrtc/nack_generator.go`). A packet
    512 or more behind the newest took the slot of a newer number that
    shares its place in the log; if that newer packet was missing it was
    never asked for. Such a packet is now ignored, as `addLate` already
    did. Rare: it takes a packet more than 512 late, or a duplicate of
    one. Unit tests only.
    `TestNackGeneratorAsksForAPacketAfterOneFromBehindTheLogCame`.
  - B40, a participant drawing hundreds of megabits of resends. Found in
    a second pass over the review of 7 December, in which every finding
    had to be shown by a probe on the running code and was then run again
    by someone told to refute it; B41 to B44 come from the same pass.
    The library's NACK responder answers every request a receiver sends
    with whatever its buffer of the last 1024 packets still holds, as
    often as it is asked, and nothing limited it: the router's limit on
    what a participant is sent does not see resends. One RTCP datagram of
    1400 bytes names 5848 packets. A participant receiving one stream
    that sent 49 such datagrams in 5.3 s, all for the stream's newest
    packets, drew 352 MB: about 537 Mbit/s out of the server for about
    14 KB/s in, 5138 bytes for each byte, and a core spent on encrypting
    them (two pion peers on one machine through the application's own
    interceptors).
    Each packet of a stream that goes out now earns the stream one
    resend, up to the 1024 of the responder's buffer, which is also what
    a stream starts with; each resend spends one, and one with nothing
    left to spend is not sent (`resendLimiter` in
    `internal/webrtc/resend_limit.go`). It sits where the responder
    writes, so the requests themselves reach the responder and the
    router's relay to the publisher as before, and a refused resend is
    dropped, not held. The same flood through the peer's interceptor
    chain, 1500 packets sent and 292 400 resends asked for: 2346 resent,
    1.56 for each packet sent, against 268 204 with the limiter left out,
    178.8 for each. A receiver losing 30 % of everything, resends
    included, and asking again after every round trip up to ten times,
    asks for 0.42 resends for each packet sent (1249 for 3000) and was
    refused none; it would take a loss of more than half, kept up, to
    meet the limit.
    Not measured again between real peers with the limit in place. Not
    limited: the responder still looks up every packet it is asked for,
    which costs processor time and no bandwidth. The count of refused
    resends is kept per peer and shown nowhere yet.
    `TestResendFloodDrawsNoMoreThanWasSent`,
    `TestResendFloodWithoutTheLimiter`,
    `TestResendLimiterRefusesNothingAtThirtyPercentLoss`,
    `TestResendLimiterBudget`.
  - B41, a feedback packet of 40 bytes walked as 65 535 packets. A
    transport-cc feedback says how many packets it reports on, and a
    run of 8191 of them takes two bytes; the download meter walked every
    one under its lock (`onFeedback` in
    `internal/webrtc/downlink_meter.go`). 126 µs for such a packet, 35 of
    them in a datagram: about 2.5 Mbit/s of feedback from one participant
    held a core. The meter remembers what it sent in a ring of 8192, so
    only the last 8192 of a feedback can be about a packet it still
    knows; the ones before them are now stepped over, a run at a time.
    16.5 µs for the same packet, what an honest feedback of 8192 costs.
    Walking the first 8192 instead, the obvious bound, was tried and
    taken out: after an outage a browser reports up to 32 766 packets
    missing ahead of the first one that arrived, and the feedback that
    ends the outage was then counted as 6359 lost and none received where
    it was 8167 and 20.
    `TestDownlinkMeterWalksNoMoreThanARingOfStatuses`,
    `TestDownlinkMeterAccountsALongFeedbackAsItsLastRingOfStatuses`,
    `TestDownlinkMeterAccountsTheFeedbackThatEndsALongOutage`.
  - B42, a jump of the sequence number clearing the server's record of
    received packets slot by slot (`nackReceiveLog.add`): up to 32 766
    steps for one packet, for a record of 512 slots, under the stream's
    lock. A jump of more than the record's size now clears it at once,
    which is what the loop came to: 2.4 ns where it took 18 µs. The
    library's own receiver report has a loop of the same kind and is left
    as it is.
    `TestNackReceiveLogJumpsAheadAsTheSlotBySlotLoopDid`,
    `TestNackReceiveLogAFarJumpCostsNoMoreThanTheLogSize`.
  - B43, a keyframe whose first packet came late holding back every
    keyframe request for five seconds. The first packet of a keyframe,
    lost on the publisher's upload and resent, reaches the server after
    the rest of the frame has gone out (a frame is passed on at its last
    packet, not held for a missing one). Its arrival was recorded as a
    keyframe starting; the frame had gone out unmarked and so did the late
    packet, so nothing ever recorded that the keyframe had gone out, and
    it counted as on its way until `keyFrameArrivalLimit` ran out. A
    viewer who joined, a receiver that switched to the layer, a receiver
    that had lost part of the keyframe on its own download: none could get
    one. Between real peers with a real resend, the request for a viewer
    who joined 450 ms after such a keyframe reached the publisher 4.6 s
    later, and at once with the packets in order. How often: the first
    packet of a camera keyframe is lost as often as any packet of the
    upload, one keyframe in ten at 10 %; not counted in a call.
    The late first packet now goes out marked as the keyframe, which the
    pacer records as it does one that goes out whole (`passOnLatePacket`,
    `keyFrameForwarded` in `internal/media/video_repair.go`), and the
    keyframe counts from when its first piece went out: a request made
    between the pieces is still repeated, since that receiver has only
    the one packet. A late first packet that is not passed on leaves no
    record, and one that belongs to a keyframe older than the latest does
    not move the latest's. Same test between real peers: 0 s.
    Left, the same five seconds for a keyframe that arrives in order and
    is then thrown away by the server itself (the frame-rate limit, a
    full queue, a frame larger than the buffer): the server asks for
    another at once in the first two cases, but a receiver's own request
    is refused meanwhile.
    `TestRouterAsksForAKeyFrameForAViewerJoiningAfterOneWhoseFirstPacketWasResent`,
    `TestKeyFrameWhoseFirstPacketCameLateHasGoneOut`,
    `TestKeyFrameLostWholeAndResentHasGoneOut`,
    `TestKeyFrameLateFirstPacketNotPassedOnIsNotComing`,
    `TestKeyFrameFirstPacketOfAnOlderOneLeavesTheNewerAlone`.
  - B44, a shared screen shrinking itself while it was paused. While the
    pause that protects audio has a share switched off, Chromium goes on
    counting the frames of the screen and encodes none, which is exactly
    what a starving encoder looks like to the share's sampler
    (`web/js/screen-share-adaptation.js`): in Chromium 153, with a moving
    screen, the size went to 1.5 after 10 s of pause, 2 after 20 s and 3
    after 30 s, and a 1920x1080 share that had been paused for 35 s came
    back at 640x360 and was at full size again about six minutes later.
    The same samples, with nothing sent, read as a budget with room to
    spare and raised the frame rate. Firefox counts about one frame a
    second while paused and a screen that does not move offers none, so
    neither shrank.
    The sampler now passes no verdict on a sender that is switched off
    (its track disabled, or every encoding inactive, which is all a share
    started during a pause has), forgets what it had counted, and takes
    the first sample after the resume as a baseline only. A sample that
    throws no longer leaves the sampler silent for the rest of the share,
    which a failed read of the sender's parameters did.
    Shown with a faked sender; the fix has not been run in a browser.
    `scripts/test-screen-share-adaptation.js`.
  - B45, a participant using up the server's memory with packets on
    stream ids that were never negotiated. Found on 7 December beside B40
    to B42. For RTP or RTCP on an SSRC it does not know, pion's SRTP
    session opens a read stream with its own buffer (1 MB for RTP, 100 KB
    for RTCP), and for RTP hands it to a routine that tries to match it to
    a simulcast layer; the streams are kept until the peer connection is
    gone. Between pion peers on one machine, built as the application
    builds its peer (`internal/webrtc/undeclared_ssrc_test.go`): 2000 RTP
    packets of 20 bytes, each on a new SSRC, at a thousand a second, kept
    8.2 MB (4 KB an SSRC) and no goroutine. When the offer's one media
    section names no SSRC at all, pion adds a transceiver for every new
    SSRC and fires OnTrack, so the router publishes each as a track: 29.3
    MB and one goroutine per SSRC for the 2000 (the 7 December numbers,
    109 MB and 5061 goroutines for 4999, came from this path). 3100 SSRCs
    named in 100 receiver reports kept 8.5 MB (2.7 KB each). Nothing reads
    a stream nobody negotiated, so its buffer keeps what is sent on it:
    11 MB sent on 50 new SSRCs kept 13.7 MB. Closing the peer connection
    alone freed nothing; all of it came back once the closed peer was
    dropped.
    What pion offers to bound it, read in webrtc v4.2.23 and srtp v3.1.3:
    no setting for undeclared SSRCs (`SetHandleUndeclaredSSRCWithoutAnswer`
    only widens the offerer's case); `simulcastMaxProbeRoutines` (25, not
    settable) limits the matching routines, not the streams; the replay
    windows and receive MTU size other state; an interceptor sees a
    stream only after its read stream exists; a filter in front of the
    demultiplexer would need its own idea of which SSRCs are known. What
    does see every new read stream is the SettingEngine's
    `BufferFactory`, which the session calls for each one. Each peer now
    has its own factory (`streamGuard` in `internal/webrtc/stream_guard.go`)
    that hands out the same buffers with the same limits, and counts the
    peer's open read streams and the bytes they hold. Past 256 RTP or 256
    RTCP streams open at once it refuses the stream, closes the peer
    connection, and the hub logs `webrtc_stream_limit` and disconnects the
    participant, which ends in the usual teardown and lets the peer go.
    A packet that would take the peer's buffers past 16 MB together is
    dropped, as one over a single stream's limit always was; it costs only
    the participant who sent it. The application's own peers, across the
    264 of `internal/media` and `internal/signaling` tests, held at most 6
    RTP and 12 RTCP streams and 660 bytes; a browser with three camera
    layers, a screen and their retransmission streams needs about a dozen
    of each.
    RTCP about the server's own streams is not counted. pion opens an RTCP
    stream for each stream the server sends a participant and one for its
    retransmission stream, and when the sender is removed it never closes
    the second, and the participant's next receiver report, sent before the
    renegotiation reaches it, opens the first again for good: 30 rounds of
    adding and removing a track to a pion client left 60 RTCP streams, two
    a track. With a first limit of 2048 on all RTCP streams, a viewer in a
    full room whose others turned their cameras off and on a few hundred
    times between them would have been disconnected. Those streams grow
    with what the server sends, not with what the participant does, so the
    guard is told the SSRCs of each sender the peer adds and leaves them
    out of the count (`TestRemovedTracksDoNotCountTowardTheStreamLimit`,
    16 left after 8 rounds, none counted). What is left to count is one per
    stream the participant sends, as for RTP, so the RTCP limit is 256 too.
    After: the same 2000 RTP packets close the peer at 256 streams, and
    the server keeps 0.8 MB (2.3 MB with the offer that names no SSRC),
    goroutines back to where they were; the 3100 RTCP SSRCs close it at
    256, 0.5 MB; with the byte budget lowered to 2 MB, the 11 MB on 50
    SSRCs kept 3.6 MB and did not close the peer. Three simulcast layers
    known only by their RID still arrive, a resend on a negotiated
    retransmission stream still reaches its track, and the hub's handler
    logs and closes the socket (`TestStreamLimitLogsAndDisconnects`).
    The worst one peer can now hold is about 16 MB of buffers (their
    storage can be twice what they hold, so up to 32) plus 256 RTP streams
    at 15 KB and 256 RTCP streams at 2.7 KB, some 37 MB, until it is
    closed. A participant can join again and repeat it, as any can.
    Costs: with a buffer factory set, pion starts reading a retransmission
    stream when the application first reads its track rather than at once
    (the router reads every track it is given). Left as it was: the two
    RTCP streams pion keeps for every removed sender, about 5 KB each pair,
    for as long as the viewer stays. The bound needs no change in pion; a
    setting there limiting streams per session, dropping RTCP for SSRCs no
    stream has, and closing a stopped sender's retransmission RTCP stream
    would make the factory and its exemption unnecessary.
  - B2, keyframe requests not coalesced: one retry series per publication
    (not per receiver), and relayed PLI/FIR share a 200 ms budget per
    publication with the SFU's own requests, so N receivers losing the
    picture together cost the encoder one keyframe. (Since the per-receiver
    limit, a receiver's relayed PLI/FIR is also at most one a second,
    `receiverKeyFrameRequestInterval`; see the section below.)
    `TestSubscriberKeyFrameRequestsFanInToPublisher`,
    `TestLayerTransitionKeyFrameRetriesPerReceiver`.
  - B3, frames over 128 packets dropped whole: `maxFramePackets` is 512, so a
    1080p keyframe at 3 Mbps (~130 packets) is forwarded.
    `TestVideoFrameBufferMaxPacketsBoundary`.
  - B4, the FPS gate halving a jittered source at the cap: the gate keeps a
    schedule with a quarter-interval slack instead of a minimum gap, so
    capture jitter passes and faster sources are still held to the cap.
    `TestBitrateLimiterFPSGateAtSourceRate`.
  - B5, a peer announced twice when admissions overlap: `admit` now
    broadcasts the joiner's `participant_joined` and replays only
    participants the room already knows (the hub's `announced` set) under
    one lock hold. `TestHubSimultaneousReconnect`,
    `TestHubRestartRejoinWithStaleTokensFillsExactlyFourSeats`.
  - B6, a takeover closing the superseded peer at once: `disconnect` leaves
    a superseded client's media to the takeover, which closes the old peer
    after `supersededCloseDelay`. `TestResumeSupersededPeerCloseDelay`.
  - B7, receiver feedback going to a resumed publisher's old peer: each
    receiver's relay reads a feedback route (peer and SSRC) that a
    publication swap replaces. `TestRouterResumedCameraPublisherRebindsThreeReceivers`.
  - B8, a lossy thin uplink starving its own audio: the documented cause
    (NACKs for frames the SFU drops on purpose) was only part of it.
    Every receiver NACKed each packet lost on the publisher's uplink, on
    top of the SFU's own NACK generator, so the publisher resent each loss
    up to four times and filled the link (its netem class dropped ~5,400
    packets in 8 s against ~145 from the configured loss). A receiver's
    NACK now reaches the publisher only for packets the SFU dropped from
    that receiver's mailbox, the one loss only the publisher can repair;
    the SFU's NACK responder answers downlink loss and its generator
    uplink loss. Audio rose from 107–164 to 264–288 of ~300 packets.
    `TestWeakNetImpairedPublisherUplinkReachesEverySubscriber/lossy_uplink`,
    `TestSubscriberKeyFrameRequestsFanInToPublisher`.
  - B9, a camera turned on after a mid-share resume never shown (viewers got
    one packet, then nothing): a browser closes its old peer connection
    when it reconnects, so the SFU's reads of its publications ended with
    `EOF` about 2 s after the drop and the publications were removed. The
    resume then republished onto whichever free transceivers pion's
    `AddTrack` picked; the owner's new screen took the receivers' old camera
    transceiver and its camera the old screen one. A browser keeps a
    receiver's `track.id` from that transceiver's first use, so the client
    saw the camera as `|screen` and showed nothing. Now the SFU keeps a
    publication whose media ends while its publisher is in the grace window
    or has resumed onto a new peer (`HoldPublications`,
    `keepStoppedPublicationLocked`), and the resume swaps into the same
    senders and transceivers (`migrateTargetsLocked`): track IDs stay right
    and the room is not renegotiated (the scenario went from 34 s to 15 s).
    `TestKeepStoppedPublicationAcrossResume`, `sharer-reconnect-mid-share`.
  - B11, a resumed participant not heard: two causes on that swap path.
    No `ontrack` fires for a swap, so the tile that `participant_left`
    cleared stayed unbound; the client now remembers each participant's
    bound tracks and binds the live ones again on `participant_joined`
    (`web/js/remote-track-memory.js`, `rebindRememberedTracks`). And the
    receiver's sender keeps its SSRC while the source becomes the resumed
    publisher with unrelated RTP sequence numbers and timestamps, which a
    browser's audio receiver dropped as out of sequence; a swapped audio
    target now continues the receiver's stream (`audioRebase`).
    `TestAudioRebaseContinuesSwappedStream`,
    `scripts/test-remote-track-memory.js`,
    `sharer-reconnect-mid-share-impaired`,
    `reconnect-under-impairment-isolated`.
  - B12, simulcast cameras stuck on one tiny layer. With
    `SIMULCAST_ENABLED=true` every camera reached receivers as a single
    90x60 layer, so per-receiver layer selection had nothing to choose
    from. First reported as "impaired participants' cameras reach no one";
    that part was the protect-audio pause, which happens the same way with
    simulcast off. Five causes, all fixed:
    - Only the profile pass wrote the layers' scales and bitrates; the
      reconcile after a negotiation and the pause/resume write recomputed
      the plan from the capture but wrote only `active`. A camera whose
      layers were last fitted to a one-layer plan (the 360x240 `slow`
      capture, or a capture size read before it changed) and that then ran
      at 640x360 had its medium layer switched on at full size with the
      0.15 fallback share: `low:true:1:400000`, `medium:true:1:60000`,
      `high:false`, failing `simulcast-mixed-room`'s sender-side check now
      and then. Every writer
      now fits active, scale and bitrate together from one plan
      (`fitCameraSimulcastEncodings`), reusing the last profile bitrate
      and frame rate.
    - The three encodings had fixed 4/2/1 scales. Chrome caps simulcast
      layers by capture size (one below 480x270, two below 960x540) and
      keeps the lowest, so a 240p or 360p camera sent only the quarter-scale
      layer at 15 % of the bitrate. `planCameraSimulcast` now fits the
      layer count, scales and bitrate shares to the capture, the same way
      in every browser.
    - pion repeated the pause marks of the browser's first offer
      (`a=simulcast:recv low;~medium;~high`) in every later offer, and
      Chrome applies them to its encodings, so each renegotiation switched
      the upper layer off again. The SFU now sets
      `SetIgnoreRidPauseForRecv`, and the client puts its layers back to
      what it wants after every negotiation (`reconcileCameraSimulcast`).
      The pause and resume write also joined the serialized
      sender-parameter chain, so a stale write cannot land last.
    - The SFU can deliver a layer on a transceiver whose browser track ID
      is not the signaled one (the page's own first video transceiver, or
      one reused from another source). The client now reads each
      receiver's identity from the remote description's `a=msid`
      (`signaledTrackID`), not from `track.id`.
    - The client picked the shown layer by the browser's `muted` flag,
      which lags the SFU's switch by seconds. It now shows the layer track
      that is receiving packets (`selectLayer`'s `isFlowing`, sampled each
      stats tick).
    `TestSFUDoesNotEchoSimulcastPauseMarks`, `scripts/test-adaptation.js`
    (`planCameraSimulcast`), `scripts/test-remote-camera-video.js`,
    `simulcast-mixed-room`.

  A `knownIssue("Bn", ...)` check in the browser suite logs `KNOWN ISSUE
  Bn still present` and fails only with `SLOWMEET_KNOWN_FAILING=1`.

  Run the whole gated set the way CI does:

  ```sh
  MEDIA_E2E_FOUR_SCENARIO="mixed-quality-room,screen-share-mixed-quality,fluctuating-link,slow-bandwidth-room,reconnect-under-impairment,ice-restart-under-impairment,reconnect-after-expiry-under-impairment,cold-join-under-impairment,blackout-and-recovery,all-distinct-qualities,impaired-sharer-screen-share,delay-and-jitter-links,all-fast-link-top-quality,one-fast-three-bad-uplinks,all-four-impaired,slow-uplink-room,bad-downlink-among-bad-senders,light-senders-after-disturbance" make test-media-e2e-four-netns
  ```

- `make test-soak-netns` runs the sustained weak-network soak: the same
  four-tier room (P1 clean, P2 moderate, P3 severe, P4 capped-downlink)
  under CYCLING impairment — two impaired windows (~90 s each, a CPU
  profile captured mid-window) each followed by a clean recovery window.
  Where the scenarios above prove each guarantee in a short window, the
  soak proves it holds over time: audio advances within every window
  (impaired ones included), every lift recovers every camera for the clean
  observer, reconnect counts stay bounded per window, and the goroutine
  count returns to baseline after each clean window (recovery-loop leak
  guard). Artifacts land in `soak-artifacts/` with the usual pprof
  captures plus a `metrics.json` timeline of `/metrics` snapshots per
  window. `SOAK_SECONDS=300` (default) runs two full cycles; the plain
  clean soak (`make test-soak`) is unchanged. Gated in the weaknet CI
  job; locally it stays opt-in for shorter or clean soaks (`SOAK_SECONDS`,
  `SOAK_IMPAIRMENT=0`). Each impaired window must show traffic in every
  tier's class (a classifier that never matched a port fails the soak).
  The default path lifts each window once its checks finish (about 35 s);
  `make test-soak-netns-strict` (`SOAK_STRICT=1`) holds the full
  `SOAK_IMPAIR_WINDOW_SECONDS`, measures per-participant audio continuity
  (no participant may hear total silence from the room for more than
  `SOAK_STRICT_ROOM_SILENCE_MS`, default 3000) and counts reconnects from
  the moment the tiers are armed.

### Clean viewer, two bad peers (4-person room)

Changes for a clean viewer with two impaired peers in the same room. The
server side is in `internal/media/router.go`, the client side in
`web/js/app.js` and `web/js/adaptation-policy.js`.

- **Keyframe requests stay on the receiver's layer.** After a completed
  renegotiation, `requestVideoKeyFrame` asks only the simulcast layer selected
  for that receiver, not every layer.
  `TestRenegotiationKeyFrameRequestOnlyReachesTheReceiversLayer`.
- **A frame without its marker is forwarded when the next frame begins**
  (B28), and its end is passed on when the publisher resends it. It is no
  longer discarded, so `slowmeet_video_frames_dropped_total{reason="incomplete"}`
  stays at zero and no keyframe is asked for.
  `TestFrameWithoutItsMarkerIsForwardedWhenTheNextBegins`.
- **Receiver REMB is not relayed.** `routeRTCPFeedback` drops it like the other
  subscriber-side feedback, and it is counted in metrics only.
  `TestReceiverREMBIsNotRelayedToPublisher`.
- **Receiver PLI/FIR is limited per receiver.** At most one is relayed per
  second per receiver (`receiverKeyFrameRequestInterval`), and the slot is used
  only when the shared budget grants the request.
  `TestReceiverKeyFrameRequestsAreLimitedPerReceiver`.
- **Simulcast layer liveness.** `cameraLayerStallWindow` (1 s) is how long a
  layer may go without a new frame before it stops counting as live.
  `cameraLayerRecoverWindow` (2 s) is how long a layer that went stale must
  keep delivering before it is preferred again. `cameraLayerFallbackWindow`
  (3 s) is the last-resort window. `selectedCameraLayerLocked` runs three
  passes: strict (live and recovered), then any layer with a frame within 1 s,
  then any layer with a frame within 3 s.
  `TestPreferredCameraLayerFallsBackAfterStallWindow`,
  `TestResumedCameraLayerWaitsForRecoverWindow`,
  `TestSparseSoleCameraLayerStaysSelected`,
  `TestMediumResumesFirstThenHighWaitsForItsRecoverWindow`.
- **Camera layer on the client.** The layer a viewer requests is chosen from
  its camera loss after `cameraStreamsLossPct` removes each sender's reported
  uplink loss, so a sender's own uplink does not read as this viewer's
  download loss. `scripts/test-adaptation.js` and
  `scripts/test-room-network-scenarios.js`.
- **Remote tile badges.** `classifyRemoteParticipantQuality` ignores the local
  RTT, keeps the current badge on windows under 10 packets, and reads poor for
  an empty window from a subscribed sender that should be sending. A local
  connection drop shows on the local tile; remote badges go neutral and are not
  reclassified while the local link is down. When the viewer's own download
  loses 2 % or more, that loss is left out of each sender's verdict: the
  sender is judged on the smaller of its window loss with the own-link loss
  divided out and the SFU's `source_quality` measurement of the sender.
  Before this, a viewer on a 7 % lossy download in a five-person room saw
  every healthy sender with a camera or microphone on turn red, on its screen
  only (measured in a namespace with loss on that viewer's download port).
  A poor or degraded badge goes back to unknown after 8 samples in a row
  that say nothing about the sender (`nextSilentRemoteBadge`): a sender that
  turned its microphone and camera off after a short real burst used to stay
  red for the rest of the call.
  `scripts/test-adaptation.js` and `scripts/test-room-network-scenarios.js`.
- **Video stalled.** A remote camera that is on but has decoded no frame for
  3 s gets `data-video-stalled` and a "Video stalled" chip. The avatar shows,
  and the hidden video keeps playing. `web/js/app.js`.
- **Steady uplink keeps its freshness.** `relaySourceQuality` re-sends an
  unchanged value every `sourceQualityKeepaliveInterval` (2 s), so a steady bad
  sender is not aged out after the browser's 5 s `remoteSourceQualityMaxAgeMs`,
  which would lift its camera cap. The keepalive runs only when the SFU measured
  at least one value. A value the SFU did not measure is filled from the
  sender's own last report, and that value is re-sent only while the report is
  under 5 s old (`sourceQualityReportMaxAge`). So a mixed uplink stays fresh
  while the sender reports, and a sender that stops reporting ages out even
  when its audio is measured. A sender whose SFU measurements are all
  unmeasured is not re-sent at all, so its own report ages out as before.
  `TestSourceQualityKeepaliveReSendsSteadyValueAfterInterval`,
  `TestSourceQualityKeepaliveSkipsUnmeasuredSender`,
  `TestSourceQualityKeepaliveDoesNotResendStaleSelfReport`,
  `TestSourceQualityKeepaliveMixedCaseAgesOutStaleSelfReport` and
  `TestSourceQualityKeepaliveMixedCaseKeepsFreshSelfReport`.

#### Round 2: per-sender layers, signaling and keyframes

Commits `30aa0d5` (server) and `411e37b` (client).

- **Per-sender camera layers.** `set_video_subscriptions` accepts an optional
  `camera_layers` map. It is capped at `MaxCameraLayerOverrides` (16) and
  never longer than `camera_participant_ids`; `camera_layer` stays the default.
  The router keeps the overrides in `cameraLayerOverrides`, and
  `selectedCameraLayerLocked` uses them before the receiver default.
  `TestVideoSubscriptionsCameraLayerOverrides`,
  `TestCameraLayerOverrideAppliesOnlyToItsSource`,
  `TestCameraLayerOverridesReplacedByEachMessage`,
  `TestCameraLayerOverridesClearedOnUnregister`.
- **Sender cap on the client.** `chooseSenderCameraLayers`
  (`web/js/adaptation-policy.js`) caps a sender's layer from its own reported
  uplink: `low` at 5 % video loss or when paused, `medium` at 2 %. It is never
  above the global layer. A cap tightens at once and loosens only after 3
  supporting reports (`senderCameraCapThresholds`). Reports older than
  `remoteSourceQualityMaxAgeMs` (5 s) are dropped. `scripts/test-adaptation.js`.
- **Per-sender drop judgement.** `cameraDropPctForLayer` ignores a sender with
  2 % or more reported uplink loss, so that sender's own upload does not read
  as this viewer's dropped frames. `scripts/test-room-network-scenarios.js`.
- **Own-link pool size.** `selectOwnLinkMeasurements` reports a pool under
  `minimumPooledPackets` (20) as `poolTooSmall`, separately from
  `unmeasurable`. Loss is withheld and jitter is kept.
  `scripts/test-adaptation.js`.
- **Signaling rate limits.** A rate-limited `set_video_subscriptions` or
  `media_state` keeps the latest update and applies it when the window reopens.
  `network_state` has its own budget. A resumed participant's source-quality
  client is rebound, so the SFU's measured loss for it is relayed again.
  `TestVideoSubscriptionsRateLimitAppliesLatestDeferredUpdate`,
  `TestMediaStateRateLimitAppliesLatestDeferredState`,
  `TestNetworkStateHasOwnRateBudget`,
  `TestHubRelaysSourceQualityAfterResumeWithoutNetworkState`.
- **Keyframes.** After a negotiation, only senders that negotiation added are
  asked (`needsNegotiationKeyFrame`, checked with `senderNegotiated`). A
  non-rotation ICE restart asks every selected publisher
  (`RequestVideoKeyFrameAfterRestart`). A resume track swap asks the
  replacement publication (`requestReplacementKeyFrame`). Publisher-side and
  recovery keyframes go only to layers a receiver selects.
  `TestAddedTrackRequestsKeyFrameFromItsPublisherOnly`,
  `TestNewSenderKeyFrameWaitsForNegotiatedSender`,
  `TestReplacementSwapRequestsKeyFrameWithoutNegotiation`,
  `TestReplacementSwapSkipsUnselectedLayer`,
  `TestRecoveredLayerNoOneSelectsIsNotAskedForKeyFrame`;
  `internal/media/router_integration_test.go` covers the restart request.
- **Recover-window backoff.** A flapping simulcast layer doubles its recover
  window from `cameraLayerRecoverWindow` (2 s) up to `cameraLayerRecoverMax`
  (30 s), and the window resets after 30 s live.
  `TestFlappingCameraLayerBacksOffRecoverWindow`,
  `TestStableCameraLayerResetsRecoverWindow`.
- **Audio rebase after resume.** The rebased RTP timestamp advances by the
  wall-clock gap since the predecessor's last packet (`audioRebase.gapTicks`),
  so the receiver's jitter buffer does not see seconds of audio.
  `TestAudioRebaseGapTicks` covers `gapTicks` directly (floor, zero clock rate,
  1 s gap, wrapped gap); `TestAudioRebaseContinuesSwappedStream` covers the
  rebase.
- **Client quick rejoin and stale peers.** A reused tile resets its quality
  badge, stalled flag and per-sender state (`tileReuseResetPlan`) and restores
  a pin the leave dropped. A diagnostics tick is skipped when its peer or camera
  sender changed during an await. Video playout samples are pruned
  (`pruneStaleSamples`), and a reused receiver's jitter-buffer target is reset
  (`sampleMinimumJitterBufferTarget`). `scripts/test-adaptation.js`,
  `scripts/test-media-fixes.js`.
- **Tried and removed.**
  - Keeping a reconnecting peer's camera targets during grace. Every viewer then
    went through the track-swap path on resume, and some got no video from that
    peer in reconnect-under-impairment runs.
  - Draining receiver RTCP so publishers get RTT. Publishers behaved differently
    under impairment, and reconnect scenarios failed more often. Since then
    the stream guard keeps none of the RTCP nobody reads (`stream_guard.go`);
    reading receiver RTCP again (`ReadSimulcastRTCP`) needs real buffers for
    those SSRCs.

Still deferred: a per-source keyframe interval, a "reconnecting" signal during
the grace window, switching layers at a keyframe (a layer change does not wait
for a keyframe on the new layer), a separate repair queue, dormant-layer
retention, Opus RED, keeping a reconnecting peer's camera targets during grace,
and draining receiver RTCP so publishers get RTT. Forwarding a frame that lost
its last packet landed separately (`9beeaf2`) and replaces the old
partial-frame forwarding item; the per-sender camera layer is done (round 2).
The options found for two good and two bad links, ranked, with what the
`two-fast-two-bad` scenario measured, are in
[two-good-two-bad-options.md](two-good-two-bad-options.md).

### Opt-in resilience tests

These cover what the CI set does not: whole-link outages, several
participants reconnecting at once, server restarts, path changes, flapping,
bursty and upload-only links, rooms where nobody has a good link, and the
TURN/TCP fallback. None of them runs in CI. They also cover:

- `repeated-signaling-resumes`: five TCP resets of one participant's
  signaling in a row, each resuming the same identity.
- `seat-handover-churn` and `seat-handover-churn-simulcast`: a new
  participant taking a departed one's seat, with every page binding the
  newcomer to its own tile.
- `two-fast-two-bad` (netns): P1 and P4 on the fast tiers, P2 on moderate
  and P3 on severe, both directions. For 30 s P1 and P4 must keep the top
  Automatic level in every sample, never pause their cameras, keep their
  peer connections, and decode each other's cameras at 0.8x their own
  baseline frame rate; P1 and P4 must hear each other and both bad
  participants. After the lift both bad cameras and both ladders recover.
- `two-fast-two-bad-uplinks` (netns): the same room with P2 on `lossy-uplink`
  (10 % loss, 10 ms) and P3 on `thin-uplink` (300 kbit, 8 % loss, 50 ms),
  both shaping only what those participants send. The same good-pair checks
  apply, and each P2/P3 camera must either advance on P1 and P4 or be marked
  paused or degraded on their tile.
- `two-fast-two-bad-simulcast` (netns, `SIMULCAST_ENABLED=true`): the
  `two-fast-two-bad` room with simulcast on. P1 and P4 sample their own
  per-sender camera caps and subscription payloads through the impaired
  window; the good peer must never be capped (in `senderLayers` or
  `camera_layers`), and how often P2 and P3 are capped is only logged.
- `simulcast-mixed-room`: every 360p camera sends a 180 px and a 360 px
  layer (B12); a receiver on the `narrow-downlink` tier (450 kbit, fits
  only the low layers) steps down and decodes every camera at 180 px while
  the fast and clean receivers keep 360 px, then climbs back once the cap
  lifts, to the top layer the fast publisher is encoding. It and `seat-handover-churn-simulcast` run on a server with
  `SIMULCAST_ENABLED=true`.

The netns runner uses Chromium for all four participants unless
`MEDIA_E2E_FOUR_ENGINES=mixed` puts P2 and P4 on Firefox. In the namespace
Firefox gathers only the address of its default route, and the namespace has
none, so it had no ICE candidate at all ("failed to find default addresses"
in its nICEr log); `media.peerconnection.ice.default_address_only` does not
change that, and a default route over loopback gives no source address. For
a mixed run the runner adds a dummy interface (10.77.0.1) with the default
route: that address becomes Firefox's host candidate, and its traffic to the
SFU on 127.0.0.1 is local, so it still crosses `lo` and the tiers' port
classifiers. The suite also allows loopback and turns mDNS host names off
for Firefox there (`firefoxUserPrefs` in `scripts/test-four-person-e2e.js`);
whether either is still needed with the dummy interface was not tested. Only
`mixed-quality-room` and the lossy-download scenarios have been run that
way; the rest of the netns list has not.

| Target | What it runs | Time |
| --- | --- | --- |
| `make test-media-e2e-four-resilience` | the `resilience` scenarios below, in the netns | ~35 min |
| `make test-media-e2e-four-resilience-slow` | `link-outage-long`, `long-blackout-retry-budget` | ~15 min |
| `make test-media-e2e-four-netns-strict` | the CI scenarios with their strict checks (per-pair audio gaps, every pair's media after a recovery) | ~30 min |
| `make test-media-e2e-four-reconnect` | clean-link reconnect, identity, takeover and chat-replay scenarios, on the host | ~6 min |
| `make test-media-e2e-four-reconnect-expiry` | the same with a 1 s grace (fresh identity after expiry) | ~2 min |
| `make test-weaknet-extended` | the Go weak-net suite plus thin uplinks, an all-impaired mesh and burst loss | ~5 min |
| `make test-known-failing-go` | the Go tests that pinned B5–B8, all fixed (expected to pass) | ~2 min |
| `make test-soak-netns-strict` | the weak-network soak with full windows and continuity | ~7 min |

Two knobs run the netns suites in parallel namespaces, each with its own
loopback, server and room:

- `MEDIA_E2E_FOUR_JOBS=N` splits the four-person selection into N shards and
  runs them at once (`MEDIA_E2E_FOUR_JOBS=4 make test-media-e2e-four-netns`).
  A single shard runs with `MEDIA_E2E_FOUR_SHARD=k/n`; shards are balanced
  by the usual CI duration of each scenario (`shardSeconds` in
  `scripts/test-four-person-e2e.js`), and CI runs the list as four shards on
  four runners.
- `SLOWMEET_WEAKNET_JOBS=N` runs each Go weak-net test in a namespace of its
  own, N at once (`SLOWMEET_WEAKNET_JOBS=10 make test-weaknet`: 139 s down
  to 40 s on a 32-core machine).

Impairment results are CPU sensitive (a shard runs four browsers), so keep N
well under the core count; the defaults stay at one namespace.

Run one scenario with `MEDIA_E2E_FOUR_SCENARIO=<exact name> make
test-media-e2e-four-netns`. Grouped scenarios never match a substring, so
the CI list cannot pick them up by accident. The CI list names one of them
exactly, `slow-uplink-room`: it is the mirror of `one-fast-three-bad-uplinks`
(one participant with a thin lossy uplink, three clean), so the weaknet job
covers both 1 good / 3 bad and 3 good / 1 bad.

`resilience` scenarios: `sharer-reconnect-mid-share` (and `-impaired`),
`simultaneous-reconnect`, `server-restart-rejoin`,
`path-change-auto-ice-restart`, `slow-uplink-room`, `bursty-link-room`,
`all-impaired-room`, `reconnect-under-impairment-isolated`,
`rapid-flap-link`, `link-outage-short`, `signaling-stall-during-churn`,
`udp-blocked-relay-failover` and `relay-path-under-loss` (both start a
server with the built-in TURN relay).

How the faults are made:

- **One participant's signaling.** tc cannot single out one browser's
  WebSocket: every browser talks to the server's one TCP port on loopback.
  The scenario re-joins that participant through `scripts/signaling-relay.js`,
  a local TCP relay that can blackhole the connection (hold every byte and
  every close, the way a dead radio looks from both ends), refuse new
  connections, reset live ones, or add delay.
- **All of one participant's UDP.** `armRoleUdpIsolation` in
  `scripts/netem-tiers.js` allowlists the other participants' ports and
  sends every other UDP packet into a tier, so ports the participant opens
  later (a rebuilt peer, an ICE restart) are caught too.
- **New tiers** (`thin-uplink`, `bursty`, `relay-lossy`, `flap`,
  `narrow-downlink`) are
  installed only when a scenario names them, so the CI scenarios keep
  issuing exactly the tc commands pinned by `scripts/test-netem-tiers.js`.
- **Proof of fault.** Every armed tier must show traffic in its class
  counters when the scenario stops it; resilience scenarios also check the
  relay's held bytes or the blackout class's drops.

What the timings pin: the signaling hub evicts a silent participant after
the 60 s pong wait; a takeover or grace-window resume keeps the identity and
a resume after the grace window gets a new one; a restarted server forgets
every reconnect token, so everyone rejoins as a new participant and the
chat history is gone; a client whose media never connects goes Offline
after five failed signaling sessions (2, 4, 8, 16, 30 s apart) and stays
Offline until Leave and Rejoin.

Inspect the active interface first:

```sh
ip route get 1.1.1.1
```

Apply one scenario at a time:

```sh
# 1 Mbps, 50 ms RTT, no loss
sudo tc qdisc replace dev IFACE root netem rate 1mbit delay 50ms

# 500 kbps, 100 ms RTT, 1% loss
sudo tc qdisc replace dev IFACE root netem rate 500kbit delay 100ms loss 1%

# 200 kbps, 200 ms RTT, 3% loss
sudo tc qdisc replace dev IFACE root netem rate 200kbit delay 200ms loss 3%

# 100 kbps, 300 ms RTT, 5% loss
sudo tc qdisc replace dev IFACE root netem rate 100kbit delay 300ms loss 5%
```

The repository includes an explicit runner that removes the qdisc when it
exits:

```sh
sudo scripts/netem.sh --interface IFACE --scenario 500kbit --duration 60
sudo scripts/netem.sh --interface IFACE --scenario changing --duration 120
```

Keep the browser meeting open while the runner is active. The `changing`
scenario applies the 1 Mbps, 200 kbps, 80 kbps, and 1 Mbps phases for equal
quarters of the requested duration.

Remove impairment after every test:

```sh
sudo tc qdisc del dev IFACE root
```

## Deployed check

What the tests above measure is an emulated link on one machine. The
deployed server is checked with one real call after each deploy:
`node scripts/live-call-check.js https://<host>` (two headless Chrome
participants with cameras, one sharing a generated 1920x1080 screen, AV1
and then VP9 after a codec change; run it only on an empty room).

- **5 December 2026, `0e7c76c`** (from `0f233bd` of 24 November; B24 to
  B33 and the other work in between). `RESULT: OK`. Cameras both ways:
  150 of 150 encoded frames decoded in 10 s, no packet lost. Screen in
  AV1: 119 of 120 in 12 s. Screen in VP9 after the change: 0 of 64 in the
  first 12 s, 118 of 120 in the next once the sender had shrunk the
  picture (scale 1.5), which is what the check allows for (what that
  zero was is B34: about six seconds without a frame, found and mended
  after this deploy, so not in it). On the server
  afterwards: no frame dropped for any reason, no mailbox drop, 7
  keyframes, no NACK relayed, no error in the log. The path from the
  test machine to that server lost nothing, so this shows that the build
  runs and a call passes there; it does not show the repairs of B26 to
  B32 at work.
- **5 December 2026, later, `d27c764`** (B34 on top of the above).
  `RESULT: OK`. Cameras both ways: 150 of 150. Screen in AV1: 117 of 120
  in 12 s. Screen in VP9 after the change: 121 of 120 in the first 12 s,
  at full size (scale 1), where the deploy before it read 0 of 64 and
  needed the picture shrunk. No frame or mailbox drop on the server, 5
  keyframes (7 before), no error in the log.

## Expected behavior

| Available bandwidth | Expected result |
| --- | --- |
| 1 Mbps | 360p–480p video and clear audio |
| 300–500 kbps | 240p–360p video and usable audio |
| 100–200 kbps | Very low or disabled video; audio remains usable |
| Increased loss/jitter | Video degrades before audio |

Also test a changing link by replacing the qdisc during a live call (the
automated form of this case is `fluctuating-link` and the Go
`TestWeakNetFluctuatingImpairment`; the manual recipe below stays useful for
observation):

```sh
sudo tc qdisc replace dev IFACE root netem rate 1mbit delay 50ms
sudo tc qdisc replace dev IFACE root netem rate 200kbit delay 200ms loss 3%
sudo tc qdisc replace dev IFACE root netem rate 80kbit delay 300ms loss 5%
sudo tc qdisc replace dev IFACE root netem rate 1mbit delay 50ms
```

Record for each run:

- Whether audio remains understandable
- Time until video downgrades
- Whether video reaches audio-only mode
- Time until video recovers
- RTT, packet loss, bitrate, FPS, and resolution from the diagnostics panel
- Whether the WebSocket or ICE connection reconnects

Do not run these commands on a shared production interface. `tc` changes the
interface for all traffic handled by that namespace.

## Container media ports

The default container configuration limits Pion's server-side ICE UDP
allocation to ports `50000-50100`. Docker Compose and podman-compose publish
the configured range automatically; if you change `ICE_UDP_PORT_MIN` or
`ICE_UDP_PORT_MAX`, allow the resulting range through the host firewall. Use
TURN when direct UDP is blocked by the network or NAT.

The TURN relay built into SlowMeet listens on UDP and TCP `3478` and, for TURN
over TLS, TCP `5349`. `deploy/compose.turn.yml` (or its Podman twin) publishes
those three ports; allow them through the host and provider firewalls. The
relay's own UDP port range (`49152-49999` by default) carries traffic only
between the relay and the SFU in the same container or host: do not publish it
and do not open it in a firewall. `scripts/probe-stun-path.sh` tests the UDP
path to port 3478 with plain STUN requests, which the relay answers without
credentials.

## ICE path and simulcast staging

Keep production on `ICE_TRANSPORT_POLICY=all` and
`SIMULCAST_ENABLED=false` until the staging matrix passes. The ICE policy is
returned by `/ice-config` for browsers and also applied to the server peer
connections.

Compare one path at a time:

| Test | ICE policy | TURN configuration |
| --- | --- | --- |
| Direct UDP | `all` | Disable TURN URLs |
| TURN/UDP | `relay` | Configure one `turn:` URL with `transport=udp` |
| TURN/TLS on 443 | `relay` | Configure one `turns:` URL on port 443 with `transport=tcp` |

TURN/TLS can cross networks that block UDP. TCP can add delay when packets are
lost, so compare it with TURN/UDP on the same access network. Do not combine
multiple TURN URLs during an individual comparison.

After ICE path comparisons, enable `SIMULCAST_ENABLED=true` in staging and
compare calls with 2, 4, and 8 participants on desktop Chrome, Android Chrome,
and iOS Safari. Confirm layer switching, audio continuity, screen share, and
single-layer fallback. Record publisher uplink, SFU load, receiver bitrate,
frame drops, RTT, loss, and reconnects for each network profile above. Repeat
on available Iranian mobile and fixed connections and record provider and
access type. A regional pilot should move the SFU and TURN together; retain a
move only when p95 RTT improves by at least 20% without lower connection
success.
