// Room-level network scenarios for the Auto quality ladder: a fast link that
// must reach and hold the top Auto tier, and a four-person room in which the
// participants' links differ (one good link among three bad ones, and the
// other mixes). test-adaptation.js covers each policy function on its own;
// this script drives them together, tick by tick, the way the diagnostics
// loop in web/js/app.js wires them.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const {
  packetLossPercentFromDeltas,
  selectOwnLinkMeasurements,
  chooseOwnLinkQuality,
  senderUplinkForStream,
  classifyParticipantQuality,
  stabilizeParticipantQuality,
  createClimbBackoff,
  roundTripWithoutDownloadQueue,
  uploadHasRoom,
  ladderLossPct,
  createOwnDelayMemory,
  stepAdaptationLadder,
  countLadderSteadySamples,
  steadyStreakClimbs,
  shouldRecoverVideo,
  chooseCameraLayer,
  cameraLayerLossPct,
  cameraStreamsLossPct,
  cameraDropPctForLayer,
  classifyRemoteParticipantQuality,
  reportedSenderLossPct,
  nextSilentRemoteBadge,
  classifyNetworkSample,
  createRTTBaseline,
  shouldPauseVideo,
  countCriticalSamples
} = require("../web/js/adaptation-policy.js");

// Auto walks very-slow, slow, normal, high: four levels, top level 3.
const automaticProfileCount = 4;
const topLevel = automaticProfileCount - 1;
// The app starts a session at "normal".
const initialAdaptationLevel = 2;
const localBadge = "local";

// The harness below is a copy of the app's wiring, so it is only worth
// anything while the app still wires the policy the same way. Fail loudly
// when the mirrored statements change instead of testing a stale copy.
{
  const appSource = fs.readFileSync(path.join(__dirname, "..", "web/js/app.js"), "utf8");
  const profilesStart = appSource.indexOf("const profiles = [");
  const profilesEnd = appSource.indexOf("];", profilesStart);
  const profileNames = [...appSource.slice(profilesStart, profilesEnd).matchAll(/name: "([^"]+)"/g)]
    .map((match) => match[1]);
  assert.ok(profilesStart >= 0 && profilesEnd > profilesStart, "the profile table must be readable from app.js");
  assert.equal(profileNames.indexOf("very-good"), automaticProfileCount,
    "the Auto ladder must still end below very-good (four automatic levels)");
  assert.equal(profileNames[topLevel], "high", "the top Auto level must still be the high profile");
  for (const statement of [
    `let adaptationLevel = ${initialAdaptationLevel};`,
    'let cameraLayer = "medium";',
    "const ownLinkEstimate = selectOwnLinkMeasurements(streamLossSamples, {",
    "const ownLink = chooseOwnLinkQuality(serverDownlink, ownLinkEstimate, Date.now());",
    "const estimatedJitterMs = ownLinkEstimate.unmeasurable ? null : ownLinkEstimate.jitterMs ?? values.jitterMs;",
    'const pauseCondition = ownLink.source === "server" ? classifyNetworkSample({',
    "rttMs: roundTripWithoutDownloadQueue(values.rttMs, ownLink),",
    "rttBaselineMs: rttBaseline.value(),",
    "packetLoss: ownLinkEstimate.lossPct ?? undefined,",
    "jitterMs: estimatedJitterMs,",
    "const { critical } = pauseCondition;",
    "values.packetLoss = ownLink.lossPct;",
    "if (ownLink.jitterMs !== null) values.jitterMs = ownLink.jitterMs;",
    "if (ownLink.unmeasurable) values.jitterMs = null;",
    "if (stat.jitter != null && !videoSuspended) values.jitterMs = Math.round(stat.jitter * 1000);",
    "if (stat.jitter != null && values.jitterMs == null) values.jitterMs = Math.round(stat.jitter * 1000);",
    "const lossKnown = values.packetLoss != null;",
    "const packetLoss = values.packetLoss ?? 0;",
    "rttBaselineMs: rttBaseline.observe(values.rttMs),",
    "packetLoss: lossKnown ? packetLoss : undefined,",
    "criticalSamples = countCriticalSamples(criticalSamples, pauseCondition, rttSample.fresh);",
    "rttFresh: rttSample.fresh, poorOnRTTAlone: ladderCondition.poorOnRTTAlone,",
    "const ladder = stepAdaptationLadder(",
    "packetLoss: lossKnown ? ladderLossPct(packetLoss, hasRoom, values.availableOutgoingKbps) : undefined,",
    "poor: ladderCondition.poor, transportHealthy: ladderCondition.transportHealthy, transportSteady: ladderCondition.transportSteady,",
    "rttCalm: ladderCondition.rttCalm, jitterCalm: ladderCondition.jitterCalm, sendPathPoor: ladderCondition.sendPathPoor,",
    "uplinkLossPct: voiceShowsFullUpload ? voiceUplinkLossPct : uplinkLossPct,",
    "steadyStreak = ladder.steady;",
    "estimateKbps: voiceOnly ? null : values.availableOutgoingKbps,",
    "const sentKbps = (values.outboundKbps || 0) + (values.outboundAudioKbps || 0);",
    "poorOnDelayAlone: ladderCondition.poorOnDelayAlone,",
    "const ownDelay = ownDelayMemory.tick(networkCondition.rttCalm);",
    "const hasRoom = uploadHasRoom({ estimateKbps: values.availableOutgoingKbps, sentKbps, videoStalled });",
    "uploadHasRoom: ownDelay && hasRoom,",
    "{ profileCount: activeLadder().length, climbBackoff }",
    "const senderUplink = (participantID, stream) => senderUplinkForStream(remoteSourceQuality.get(participantID), stream);",
    "const cameraDownlinkLossPct = cameraStreamsLossPct(streamLossSamples, senderUplink, values.cameraPacketLossPct);",
    "cameraLayerLossPct(ownLink, cameraDownlinkLossPct),",
    'const atFloorProfile = isAdaptiveProfile() && adaptationLevel === 0;',
    "const suspendedHealthy = videoSuspended && pauseCondition.transportHealthy && !critical;",
    "pauseSteadyStreak = videoSuspended ? countLadderSteadySamples(pauseSteadyStreak, {",
    "transportSteady: pauseCondition.transportSteady, rttCalm: pauseCondition.rttCalm, jitterCalm: pauseCondition.jitterCalm",
    "const suspendedSteady = !critical && steadyStreakClimbs(pauseSteadyStreak, 5);",
    "const recoverable = pauseCondition.good || (atFloorProfile && !pauseCondition.poor && !critical) || suspendedHealthy || suspendedSteady;",
    "recoverySamples = recoverable ? recoverySamples + 1 : 0;",
    "const decodeDropsNotNetwork = ownLinkEstimate.lossPct === 0 ||",
    '(ownLink.source === "server" && Number.isFinite(ownLink.lossPct) && ownLink.lossPct < 1 &&',
    "!(ownLinkEstimate.lossPct >= 1));",
    "decodeDropsNotNetwork ? 0 : values.cameraDroppedFramesPct",
    "const cameraDropDeltas = [];",
    "cameraDropPctForLayer(cameraDropDeltas, senderUplink);",
    "pooledPackets: lostPacketsSincePreviousSample + receivedPacketsSincePreviousSample,",
    'const collapsed = !videoSuspended && !screenStream && uploadCollapsed({',
    'if (collapsed || shouldPauseVideo(isAdaptiveProfile(), adaptationLevel, criticalSamples)) {',
    "} else if (!critical && videoSuspended && !audioOnly?.checked && (suspendedUsable || shouldRecoverVideo(recoverySamples, recoverable))) {",
    "hasData: values.rttMs != null,",
    "const remoteQuality = classifyRemoteParticipantQuality(remoteStats, {",
    "ownLinkLossPct: ownLink.lossPct,",
    "senderLossPct: reportedSenderLossPct(remoteSourceQuality.get(id), { video: remoteCameraOn && remoteSubscribed })",
    "if (remoteQuality !== null) setParticipantQualityFromSample(element, id, remoteQuality);",
    "else noteSilentRemoteSample(element, id);",
    "sending: remoteSending",
  ]) {
    assert.ok(appSource.includes(statement),
      `the ladder harness mirrors app.js wiring that has changed: ${statement}`);
  }
}

// The inbound-rtp windows of one tick. A sample either lists them, or gives
// one `packetLoss` percentage (and `jitterMs`) that stands for a single
// measurable camera stream; with neither, no stream is measurable and loss
// and jitter are unknown (the app has no jitter source besides inbound-rtp).
function inboundWindows(sample) {
  if (Array.isArray(sample.streams)) return sample.streams;
  if (!Number.isFinite(sample.packetLoss)) return [];
  const lost = Math.round(sample.packetLoss * 10);
  return [{ kind: "video", role: "camera", lost, received: 1000 - lost, jitterMs: sample.jitterMs }];
}

// Runs `ticks` diagnostics samples through the Auto ladder exactly as
// web/js/app.js does (the block from the own-link estimate to the video
// pause/resume gates), calling the real policy exports. `sampleAt(tick, view)`
// returns that tick's measurements: rttMs, jitterMs, availableOutgoingKbps,
// packetLoss or streams, and optionally uplinkLossPct, cameraPacketLossPct,
// cameraDroppedFramesPct and rttFresh (false: rttMs is an answer already read). Ticks are numbered from 1.
function runLadder(ticks, sampleAt, {
  startLevel = initialAdaptationLevel,
  uplinkLossPct: defaultUplinkLossPct = null,
  simulcastEnabled = false,
  startLayer = "medium"
} = {}) {
  let adaptationLevel = startLevel;
  let poorSamples = 0;
  let goodSamples = 0;
  let steadyStreak = null;
  let criticalSamples = 0;
  let recoverySamples = 0;
  let pauseSteadyStreak = null;
  let videoSuspended = false;
  let cameraLayer = startLayer;
  let cameraLayerPoorSamples = 0;
  let cameraLayerGoodSamples = 0;
  const ownDelayMemory = createOwnDelayMemory();
  const climbBackoff = createClimbBackoff();
  const rttBaseline = createRTTBaseline();
  const badges = new Map();
  const result = {
    climbs: [],
    stepDowns: [],
    pauses: [],
    resumes: [],
    levels: [],
    thresholds: [],
    layers: [],
    samples: []
  };

  for (let tick = 1; tick <= ticks; tick += 1) {
    const sample = sampleAt(tick, { level: adaptationLevel, videoSuspended }) || {};
    const uplinkLossPct = sample.uplinkLossPct !== undefined ? sample.uplinkLossPct : defaultUplinkLossPct;
    // Whether rttMs is a new connectivity-check answer (selectedCandidatePairRTTSample);
    // a sample that does not say is fresh, as a browser without the counters.
    const rttFresh = sample.rttFresh !== false;
    const values = {
      rttMs: sample.rttMs ?? null,
      jitterMs: null,
      availableOutgoingKbps: sample.availableOutgoingKbps ?? null,
      outboundKbps: sample.outboundKbps,
      outboundAudioKbps: sample.outboundAudioKbps
    };

    // Per-stream windows, pooled totals, and per-participant totals, as the
    // stats loop collects them from inbound-rtp counter deltas.
    const streamLossSamples = [];
    const participantStats = new Map();
    let lostPacketsSincePreviousSample = 0;
    let receivedPacketsSincePreviousSample = 0;
    let cameraLostSincePreviousSample = 0;
    let cameraReceivedSincePreviousSample = 0;
    for (const stream of inboundWindows(sample)) {
      lostPacketsSincePreviousSample += stream.lost;
      receivedPacketsSincePreviousSample += stream.received;
      streamLossSamples.push({
        lossPct: packetLossPercentFromDeltas(stream.lost, stream.received),
        receivedDelta: stream.received,
        jitterMs: stream.jitterMs ?? null,
        participantID: stream.participantID,
        kind: stream.kind,
        role: stream.role ?? null
      });
      if (stream.role === "camera") {
        cameraLostSincePreviousSample += stream.lost;
        cameraReceivedSincePreviousSample += stream.received;
      }
      // The in-loop fallback as app.js builds it: an inbound video stream's
      // jitter overwrites (ignored while this sender's own video is
      // suspended), an audio stream's only fills a missing value.
      if (stream.jitterMs != null) {
        if (stream.kind === "audio") {
          if (values.jitterMs == null) values.jitterMs = stream.jitterMs;
        } else if (!videoSuspended) {
          values.jitterMs = stream.jitterMs;
        }
      }
      if (stream.participantID) {
        const stats = participantStats.get(stream.participantID) || {
          hasData: false, lostPackets: 0, receivedPackets: 0
        };
        stats.hasData = true;
        stats.lostPackets += stream.lost;
        stats.receivedPackets += stream.received;
        participantStats.set(stream.participantID, stats);
      }
    }

    // sample.serverDownlink is what the server's downlink_quality delivers
    // (its measurement of this receiver's download), fresh at the tick.
    const senderUplink = (participantID, stream) =>
      senderUplinkForStream(sample.senderUplinks?.get(participantID), stream);
    const ownLinkEstimate = selectOwnLinkMeasurements(streamLossSamples, {
      pooledLossPct: packetLossPercentFromDeltas(
        lostPacketsSincePreviousSample,
        receivedPacketsSincePreviousSample
      ),
      pooledPackets: lostPacketsSincePreviousSample + receivedPacketsSincePreviousSample,
      fallbackJitterMs: values.jitterMs,
      // What the server's source_quality relay delivers: each remote
      // sender's own reported uplink (absent for an older server), picked
      // per stream kind exactly as app.js does.
      senderUplink
    });
    const ownLink = chooseOwnLinkQuality(sample.serverDownlink ? { ...sample.serverDownlink, at: 0 } : null,
      ownLinkEstimate, sample.serverDownlinkAgeMs ?? 0);
    const estimatedJitterMs = ownLinkEstimate.unmeasurable ? null : ownLinkEstimate.jitterMs ?? values.jitterMs;
    values.packetLoss = ownLink.lossPct;
    if (ownLink.jitterMs !== null) values.jitterMs = ownLink.jitterMs;
    // Only near-outage senders: the streams cannot judge this link at all.
    if (ownLink.unmeasurable) values.jitterMs = null;
    values.cameraPacketLossPct = sample.cameraPacketLossPct !== undefined
      ? sample.cameraPacketLossPct
      : packetLossPercentFromDeltas(cameraLostSincePreviousSample, cameraReceivedSincePreviousSample);
    // As app.js: when the sample lists each sender's camera drop deltas, the
    // layer's drop rate leaves out the senders on a bad uplink
    // (cameraDropPctForLayer); otherwise the single figure stands for it.
    values.cameraDroppedFramesPct = sample.cameraDropsBySender !== undefined
      ? cameraDropPctForLayer(sample.cameraDropsBySender, senderUplink)
      : (sample.cameraDroppedFramesPct ?? null);
    const lossKnown = values.packetLoss != null;

    // Tile badges: the local tile is judged on RTT alone, each remote tile on
    // the loss of that participant's own streams.
    const badgeCandidates = new Map([[localBadge, classifyParticipantQuality(
      { hasData: values.rttMs != null, packetLossPct: null }, values.rttMs
    )]]);
    for (const [participantID, stats] of participantStats) {
      // Remote tiles take no round trip; a null candidate is a window that says
      // nothing about the sender, so the badge and its streaks stay as they are.
      // As app.js: this client's own download is left out of the sender's verdict.
      const candidate = classifyRemoteParticipantQuality({
        hasData: stats.hasData,
        lostPackets: stats.lostPackets,
        receivedPackets: stats.receivedPackets,
        sending: true
      }, {
        ownLinkLossPct: ownLink.lossPct,
        senderLossPct: reportedSenderLossPct(sample.senderUplinks?.get(participantID), { video: true })
      });
      if (candidate !== null) badgeCandidates.set(participantID, candidate);
    }
    for (const [participantID, candidate] of badgeCandidates) {
      const previous = badges.get(participantID) || { quality: "unknown", poorSamples: 0, goodSamples: 0 };
      badges.set(participantID, stabilizeParticipantQuality(
        previous.quality, candidate, previous.poorSamples, previous.goodSamples, previous.severeSamples
      ));
    }
    // As app.js (noteSilentRemoteSample): a remote badge with no verdict this
    // sample counts a silent sample, and a poor or degraded one that has heard
    // nothing for long enough goes back to unknown.
    for (const [participantID, badge] of badges) {
      if (participantID === localBadge || badgeCandidates.has(participantID)) continue;
      const next = nextSilentRemoteBadge(badge.silentSamples, badge.quality);
      badges.set(participantID, next.reset
        ? { quality: "unknown", poorSamples: 0, goodSamples: 0 }
        : { ...badge, silentSamples: next.silentSamples });
    }

    const packetLoss = values.packetLoss ?? 0;
    const networkCondition = classifyNetworkSample({
      rttMs: values.rttMs,
      rttBaselineMs: rttBaseline.observe(values.rttMs),
      packetLoss: lossKnown ? packetLoss : undefined,
      jitterMs: values.jitterMs,
      availableOutgoingKbps: values.availableOutgoingKbps
    });
    const { poor, good, transportHealthy } = networkCondition;
    const pauseCondition = ownLink.source === "server" ? classifyNetworkSample({
      rttMs: roundTripWithoutDownloadQueue(values.rttMs, ownLink),
      rttBaselineMs: rttBaseline.value(),
      packetLoss: ownLinkEstimate.lossPct ?? undefined,
      jitterMs: estimatedJitterMs,
      availableOutgoingKbps: values.availableOutgoingKbps
    }) : networkCondition;
    const { critical } = pauseCondition;
    criticalSamples = countCriticalSamples(criticalSamples, pauseCondition, rttFresh);

    const sentKbps = (values.outboundKbps || 0) + (values.outboundAudioKbps || 0);
    const ownDelay = ownDelayMemory.tick(networkCondition.rttCalm);
    const hasRoom = uploadHasRoom({ estimateKbps: values.availableOutgoingKbps, sentKbps });
    const ladderCondition = classifyNetworkSample({
      rttMs: values.rttMs,
      rttBaselineMs: rttBaseline.value(),
      packetLoss: lossKnown ? ladderLossPct(packetLoss, hasRoom, values.availableOutgoingKbps) : undefined,
      jitterMs: values.jitterMs,
      availableOutgoingKbps: values.availableOutgoingKbps
    });
    const ladder = stepAdaptationLadder(
      { level: adaptationLevel, poorSamples, goodSamples, steady: steadyStreak },
      {
        poor: ladderCondition.poor, transportHealthy: ladderCondition.transportHealthy, transportSteady: ladderCondition.transportSteady,
        rttCalm: ladderCondition.rttCalm, jitterCalm: ladderCondition.jitterCalm, sendPathPoor: ladderCondition.sendPathPoor, uplinkLossPct,
        rttFresh, poorOnRTTAlone: ladderCondition.poorOnRTTAlone,
        poorOnDelayAlone: ladderCondition.poorOnDelayAlone,
        uploadHasRoom: ownDelay && hasRoom,
        estimateKbps: values.availableOutgoingKbps,
        sentKbps
      },
      { profileCount: automaticProfileCount, climbBackoff }
    );
    poorSamples = ladder.poorSamples;
    goodSamples = ladder.goodSamples;
    steadyStreak = ladder.steady;
    if (ladder.reset === "poor") {
      result.stepDowns.push({ tick, from: adaptationLevel, to: ladder.level });
      adaptationLevel = ladder.level;
    } else if (ladder.reset === "good") {
      result.climbs.push({ tick, from: adaptationLevel, to: ladder.level });
      adaptationLevel = ladder.level;
    }

    const atFloorProfile = adaptationLevel === 0;
    const suspendedHealthy = videoSuspended && pauseCondition.transportHealthy && !critical;
    pauseSteadyStreak = videoSuspended ? countLadderSteadySamples(pauseSteadyStreak, {
      transportSteady: pauseCondition.transportSteady, rttCalm: pauseCondition.rttCalm, jitterCalm: pauseCondition.jitterCalm
    }) : null;
    const suspendedSteady = !critical && steadyStreakClimbs(pauseSteadyStreak, 5);
    const recoverable = pauseCondition.good || (atFloorProfile && !pauseCondition.poor && !critical) || suspendedHealthy || suspendedSteady;
    recoverySamples = recoverable ? recoverySamples + 1 : 0;
    if (simulcastEnabled) {
      const decodeDropsNotNetwork = ownLinkEstimate.lossPct === 0 ||
        (ownLink.source === "server" && Number.isFinite(ownLink.lossPct) && ownLink.lossPct < 1 &&
          !(ownLinkEstimate.lossPct >= 1));
      // As app.js: the camera streams discounted by their senders' reports,
      // then the server's measurement (cameraLayerLossPct).
      const cameraDownlinkLossPct = cameraStreamsLossPct(streamLossSamples, senderUplink, values.cameraPacketLossPct);
      const layerDecision = chooseCameraLayer(
        cameraLayer, cameraLayerPoorSamples, cameraLayerGoodSamples,
        cameraLayerLossPct(ownLink, cameraDownlinkLossPct),
        decodeDropsNotNetwork ? 0 : values.cameraDroppedFramesPct
      );
      cameraLayerPoorSamples = layerDecision.poorSamples;
      cameraLayerGoodSamples = layerDecision.goodSamples;
      cameraLayer = layerDecision.layer;
    }
    if (shouldPauseVideo(true, adaptationLevel, criticalSamples)) {
      criticalSamples = 0;
      recoverySamples = 0;
      if (!videoSuspended) {
        videoSuspended = true;
        result.pauses.push(tick);
      }
    } else if (!critical && videoSuspended && shouldRecoverVideo(recoverySamples, recoverable)) {
      recoverySamples = 0;
      videoSuspended = false;
      result.resumes.push(tick);
    }

    result.levels.push(adaptationLevel);
    result.thresholds.push(climbBackoff.threshold());
    result.layers.push(cameraLayer);
    result.samples.push({
      tick,
      packetLoss: values.packetLoss,
      jitterMs: values.jitterMs,
      poor,
      critical,
      good,
      transportHealthy,
      transportSteady: networkCondition.transportSteady,
      videoSuspended,
      badgeCandidates: Object.fromEntries(badgeCandidates),
      badges: Object.fromEntries([...badges].map(([id, badge]) => [id, badge.quality]))
    });
  }

  result.level = adaptationLevel;
  result.threshold = climbBackoff.threshold();
  result.videoSuspended = videoSuspended;
  result.cameraLayer = cameraLayer;
  return result;
}

const ticksOf = (events) => events.map((event) => event.tick);
const levelAt = (result, tick) => result.levels[tick - 1];
const sampleOf = (result, tick) => result.samples[tick - 1];

const fastLink = { rttMs: 5, packetLoss: 0, jitterMs: 1, availableOutgoingKbps: 50000 };
const poorLink = { rttMs: 400, packetLoss: 8, jitterMs: 20, availableOutgoingKbps: 300 };

// Fast steady state: a link at the good end of every metric climbs from the
// starting level to the top Auto level on the first five samples and then
// stays there. Nothing may step it down, lengthen the climb, or pause video.
{
  const steady = runLadder(300, () => fastLink, { uplinkLossPct: 0 });
  assert.deepEqual(steady.climbs, [{ tick: 5, from: 2, to: 3 }],
    "a fast link must make exactly one climb, on its fifth sample, from the starting level to the top");
  assert.deepEqual(steady.stepDowns, [], "a fast link must never step down");
  assert.equal(steady.level, topLevel, "a fast link must finish at the top Auto level");
  assert.ok(steady.levels.slice(4).every((level) => level === topLevel),
    "a fast link must hold the top Auto level on every sample after the climb");
  assert.ok(steady.thresholds.every((threshold) => threshold === 5),
    "a fast link must never lengthen the climb threshold");
  assert.equal(steady.threshold, 5, "the climb threshold must rest at its base on a fast link");
  assert.deepEqual(steady.pauses, [], "a fast link must never pause video");
  assert.equal(steady.videoSuspended, false, "a fast link must keep sending video");
  assert.ok(
    steady.samples.every((sample) => sample.good && sample.transportHealthy && !sample.poor && !sample.critical),
    "every sample of a fast link must classify good and transport-healthy"
  );

  // Wherever the ladder starts, five samples per level take it to the top.
  for (const [startLevel, climbTicks] of [[0, [5, 10, 15]], [1, [5, 10]], [2, [5]], [3, []]]) {
    const fromLevel = runLadder(120, () => fastLink, { startLevel, uplinkLossPct: 0 });
    assert.deepEqual(ticksOf(fromLevel.climbs), climbTicks,
      `a fast link starting at level ${startLevel} must climb one level every five samples`);
    assert.equal(fromLevel.level, topLevel, `a fast link starting at level ${startLevel} must reach the top`);
    assert.deepEqual(fromLevel.stepDowns, [], `a fast link starting at level ${startLevel} must never step down`);
    assert.deepEqual(fromLevel.pauses, [], `a fast link starting at level ${startLevel} must never pause video`);
  }

  // A fast link is still fast while a metric is not reported yet: browsers
  // omit jitter and loss before the first inbound window, report a zero
  // bandwidth estimate while it warms up, and round a LAN round trip to zero.
  // The sender's own uplink loss is also unknown until the SFU's first
  // receiver report.
  for (const [name, overrides, options] of [
    ["jitter not reported", { jitterMs: undefined }],
    ["bandwidth estimate still zero", { availableOutgoingKbps: 0 }],
    ["bandwidth estimate not reported", { availableOutgoingKbps: undefined }],
    ["inbound loss not measurable", { packetLoss: undefined }],
    ["round trip reported as zero", { rttMs: 0 }],
    ["round trip not reported", { rttMs: undefined }],
    ["only the round trip reported", { packetLoss: undefined, jitterMs: undefined, availableOutgoingKbps: undefined }],
    // A zero round trip is a measurement, not a missing one: alone, it must
    // still carry the climb.
    ["only a zero round trip reported",
      { rttMs: 0, packetLoss: undefined, jitterMs: undefined, availableOutgoingKbps: undefined }],
    ["own uplink loss not reported", {}, { uplinkLossPct: null }]
  ]) {
    const partial = runLadder(300, () => ({ ...fastLink, ...overrides }), { uplinkLossPct: 0, ...options });
    assert.ok(partial.samples.every((sample) => sample.transportHealthy && !sample.poor && !sample.critical),
      `a fast link with ${name} must stay transport-healthy`);
    assert.deepEqual(partial.climbs, [{ tick: 5, from: 2, to: 3 }],
      `a fast link with ${name} must still climb to the top on its fifth sample`);
    assert.deepEqual(partial.stepDowns, [], `a fast link with ${name} must never step down`);
    assert.equal(partial.level, topLevel, `a fast link with ${name} must hold the top Auto level`);
    assert.deepEqual(partial.pauses, [], `a fast link with ${name} must never pause video`);
  }

  // With no measurable signal at all there is nothing to climb on.
  const silent = runLadder(60, () => ({}));
  assert.deepEqual(silent.climbs, [], "samples without any measurement must not climb the ladder");
  assert.deepEqual(silent.stepDowns, [], "samples without any measurement must not step the ladder down");
  assert.equal(silent.level, initialAdaptationLevel, "samples without any measurement must hold the level");
  assert.ok(
    silent.samples.every((sample) => !sample.good && !sample.transportHealthy && !sample.poor && !sample.critical),
    "samples without any measurement must classify as neither good nor poor"
  );

  // A bandwidth estimate alone cannot vouch for the link either: no transport
  // metric is measured, so nothing counts toward the climb.
  const estimateOnly = runLadder(60, () => ({ availableOutgoingKbps: 50000 }));
  assert.deepEqual(estimateOnly.climbs, [], "a bandwidth estimate without any transport metric must not climb the ladder");
  assert.equal(estimateOnly.level, initialAdaptationLevel, "a bandwidth estimate alone must hold the level");

  // A fast link over a long path (a relay, another continent): the round trip
  // sits at 180 ms, above the fixed 120 ms healthy bar, but it is the path's
  // own floor, so the link still climbs to the top on its fifth sample.
  const longPath = runLadder(300, () => ({ ...fastLink, rttMs: 180 }), { uplinkLossPct: 0 });
  assert.deepEqual(longPath.climbs, [{ tick: 5, from: 2, to: 3 }],
    "a clean link whose round-trip floor is 180 ms must still climb to the top on its fifth sample");
  assert.deepEqual(longPath.stepDowns, [], "a clean long-path link must never step down");
  assert.ok(longPath.levels.slice(4).every((level) => level === topLevel), "a clean long-path link must hold the top level");

  // The same 180 ms as a rise on a short path is not a floor: the link neither
  // climbs nor steps down while the round trip sits between the healthy and
  // the poor bar.
  const risen = runLadder(120, (tick) => ({ ...fastLink, rttMs: tick <= 5 ? 20 : 180 }),
    { startLevel: 1, uplinkLossPct: 0 });
  assert.deepEqual(risen.climbs, [{ tick: 5, from: 1, to: 2 }],
    "a round trip that rose from 20 ms to 180 ms must stop the climb");
  assert.deepEqual(risen.stepDowns, [], "a 180 ms round trip is not poor and must not step down");
  assert.equal(risen.level, 2, "a link whose round trip rose above the healthy bar must hold its level");
}

// A phone hotspot, measured on 2026-12-21 between this laptop and the fin VPS
// in a two-camera call: the round trip (ms) and jitter (ms) pairs the two
// participants' classifiers saw, one pair a second, in order. Its floor is
// about 110 ms; the round trip wanders 130-300 ms with spikes past the poor
// bar, the jitter 10-45 ms with a few samples past 50, and nothing was lost.
// Under a third of the samples read transport-healthy and five rarely came in
// a row, so once the browser's estimate had fallen the ladder stayed at
// very-slow for the rest of the call. The estimate here follows what the
// level sends (about twice the profile's bitrate, up to 500 kbps), as it did.
const hotspotTrace = [
    245,0, 245,14, 250,14, 250,21, 235,26, 235,23, 235,28, 218,29, 218,32, 218,35, 203,27, 203,27,
    155,30, 155,30, 155,32, 213,34, 213,30, 213,33, 154,30, 154,20, 166,24, 166,20, 166,21, 141,21,
    141,26, 141,27, 206,27, 206,24, 327,23, 327,36, 327,36, 292,34, 292,34, 292,27, 276,38, 276,41,
    260,41, 260,23, 260,24, 194,21, 194,21, 194,22, 224,30, 224,19, 211,24, 211,24, 211,23, 159,25,
    159,28, 179,24, 179,33, 179,29, 164,31, 164,28, 164,19, 153,20, 153,26, 142,26, 142,31, 142,31,
    140,26, 140,29, 140,28, 318,30, 318,24, 177,27, 177,26, 177,30, 218,30, 218,21, 218,21, 265,22,
    265,22, 253,33, 253,33, 253,27, 237,28, 237,28, 237,22, 220,22, 220,30, 204,30, 204,30, 204,30,
    190,32, 190,35, 393,35, 393,35, 350,35, 350,40, 350,40, 139,40, 139,0, 182,0, 187,20, 187,36,
    310,0, 149,0, 279,51, 279,41, 209,34, 245,22, 230,9, 230,35, 213,32, 198,7, 183,15, 183,35, 164,37,
    148,38, 150,29, 150,23, 286,13, 140,5, 306,1, 306,22, 162,36, 162,36, 271,36, 271,46, 248,44,
    304,26, 248,31, 248,33, 164,6, 164,38, 148,36, 196,22, 196,33, 167,37, 167,7, 167,46, 156,57,
    156,20, 156,39, 137,6, 137,34, 158,23, 158,23, 158,25, 324,33, 324,24, 324,34, 154,45, 154,42,
    293,40, 293,25, 293,38, 132,19, 132,31, 132,9, 260,38, 260,33, 244,3, 244,27, 244,5, 226,17,
    226,30, 226,38, 210,11, 210,40, 194,29, 194,31, 194,33, 179,8, 179,40, 161,8, 161,32, 161,34,
    146,37, 146,36, 146,50, 142,15, 142,16, 133,11, 133,30, 133,40, 317,20, 317,22, 317,18, 173,40,
    173,31, 173,34, 284,3, 284,34, 146,1, 146,34, 146,13, 255,35, 255,29, 236,7, 236,38, 236,46,
    219,12, 219,19, 219,23, 203,10, 203,20, 188,8, 188,31, 188,41, 171,13, 171,44, 171,0, 154,54,
    154,52, 138,12, 138,53, 138,5, 144,46, 144,31, 144,20, 174,39, 174,29, 179,7, 179,45, 179,55,
    161,28, 161,28, 161,8, 277,37, 277,7, 260,38, 260,44, 260,5, 245,53, 245,57, 245,12, 229,51,
    229,33, 197,48, 197,46, 197,11, 196,50, 196,23, 196,57, 180,56, 180,48, 165,25, 165,48, 165,28,
    367,39, 367,37, 131,11, 131,30, 131,6, 126,47, 126,45, 126,25, 144,48, 144,44, 157,19, 157,31,
    157,32, 286,41, 286,41, 286,1, 270,41, 270,0, 270,55, 254,45, 254,51, 335,1, 335,3, 335,11, 222,22,
    222,17, 205,41, 292,51
];
{
  const profileKbps = [90, 180, 400, 650];
  const pairs = hotspotTrace.length / 2;
  const hotspot = runLadder(pairs * 2, (tick, { level }) => {
    const at = ((tick - 1) % pairs) * 2;
    return {
      rttMs: hotspotTrace[at],
      // A round trip read again from the same connectivity-check answer is
      // stale (selectedCandidatePairRTTSample), as in the app.
      rttFresh: at === 0 || hotspotTrace[at] !== hotspotTrace[at - 2],
      packetLoss: 0,
      jitterMs: hotspotTrace[at + 1],
      availableOutgoingKbps: Math.min(500, profileKbps[level] * 2.1),
      uplinkLossPct: 0
    };
  }, { startLevel: 0 });
  const healthyShare = hotspot.samples.filter((sample) => sample.transportHealthy).length / hotspot.samples.length;
  assert.ok(healthyShare < 0.3, `the trace must read transport-healthy under a third of the time (${healthyShare})`);
  const floorTicks = hotspot.levels.filter((level) => level === 0).length;
  const meanLevel = hotspot.levels.reduce((sum, level) => sum + level, 0) / hotspot.levels.length;
  // With the healthy streak alone this replay spent 454 of its 538 ticks at
  // the floor (mean level 0.17); the steady streak gives 185 (mean 1.33).
  assert.ok(floorTicks < hotspot.levels.length * 0.4,
    `a lossless hotspot must not spend most of the call at the floor (${floorTicks} of ${hotspot.levels.length} ticks)`);
  assert.ok(meanLevel >= 1, `a lossless hotspot must average at least the slow level (${meanLevel.toFixed(2)})`);
  assert.ok(hotspot.climbs.some((climb) => climb.tick > 40),
    "the ladder must climb again after the spikes have stepped it down");
  assert.ok(hotspot.climbs.length + hotspot.stepDowns.length <= 20,
    `the steady climb must not flip the level every few seconds (${hotspot.climbs.length + hotspot.stepDowns.length} changes)`);
  assert.deepEqual(hotspot.pauses, [], "a lossless hotspot must never pause video");
}

// The same hotspot losing 2 to 3 % at random, as on 2026-12-30: chance samples
// over 5 %, few under 1 %. With room to send it must climb and stay up; on an
// upload whose estimate is about what is sent it must not.
{
  const profileKbps = [90, 180, 400, 650];
  const pairs = hotspotTrace.length / 2;
  const losses = [2.2, 5.6, 5.4, 1.7, 0, 3.7, 2.6, 4.8, 9.1, 5.3, 1.3, 2.7, 0.4, 3.5, 4.1, 2.0, 1.1, 4.3, 6.3, 2.3];
  const lossy = (estimate) => runLadder(pairs * 2, (tick, { level }) => {
    const at = ((tick - 1) % pairs) * 2;
    return {
      rttMs: hotspotTrace[at],
      rttFresh: at === 0 || hotspotTrace[at] !== hotspotTrace[at - 2],
      packetLoss: losses[tick % losses.length],
      jitterMs: hotspotTrace[at + 1],
      outboundKbps: Math.min(140, profileKbps[level]),
      outboundAudioKbps: [24, 32, 48, 96][level],
      availableOutgoingKbps: estimate(level),
      uplinkLossPct: 0
    };
  }, { startLevel: 0 });
  const room = lossy(() => 450);
  const top = room.levels.filter((level) => level === topLevel).length;
  assert.ok(top > room.levels.length * 0.7, `a lossy hotspot with room must hold the top level (${top} of ${room.levels.length} ticks)`);
  const full = lossy((level) => Math.min(140, profileKbps[level]) * 1.2);
  assert.ok(full.levels.slice(20).every((level) => level === 0), "a full link with loss must stay at the floor");
}

// The same hotspot after a three-second outage (seen on the same link on
// 2026-12-21): the critical streak pauses the camera at the floor, and with
// the healthy rule alone it stayed paused for the rest of the call, the
// estimate starved at 81 kbps. The steady streak must resume it.
{
  const pairs = hotspotTrace.length / 2;
  const outage = runLadder(pairs, (tick, { videoSuspended }) => {
    if (tick <= 6) return { rttMs: 900, packetLoss: 40, jitterMs: 150, availableOutgoingKbps: 80, uplinkLossPct: 0 };
    // From its 60th second, where the trace is rougher than at its start.
    const at = ((tick - 1 + 60) % pairs) * 2;
    return {
      rttMs: hotspotTrace[at],
      rttFresh: hotspotTrace[at] !== hotspotTrace[at - 2],
      packetLoss: 0,
      jitterMs: hotspotTrace[at + 1],
      availableOutgoingKbps: videoSuspended ? 81 : 189,
      uplinkLossPct: 0
    };
  }, { startLevel: 0 });
  assert.ok(outage.pauses.length >= 1 && outage.pauses[0] <= 6, `the outage must pause the camera (${JSON.stringify(outage.pauses)})`);
  // The healthy rule alone resumed at tick 233 here; the steady streak at 24.
  assert.ok(outage.resumes.length >= 1 && outage.resumes[0] < 60,
    `a lossless hotspot must resume a paused camera within a minute (${JSON.stringify(outage.resumes)})`);
}

// The steady streak must not climb into a queue: a round trip held between
// the healthy and the poor bar on every sample never dips to its floor, so the
// streak never reads calm (the 20 to 180 ms rise above stays put for good).
{
  const queued = runLadder(300, (tick) => (tick <= 5 ? { ...fastLink, rttMs: 20 }
    : { ...fastLink, rttMs: 180 + (tick % 3) * 20, jitterMs: 35 }),
    { startLevel: 1, uplinkLossPct: 0 });
  assert.deepEqual(queued.climbs, [{ tick: 5, from: 1, to: 2 }],
    "a round trip that stays up and a jitter that stays over the healthy bar must not climb on the steady streak");
  assert.ok(queued.samples.slice(5).every((sample) => sample.transportSteady && !sample.transportHealthy),
    "the queued samples must be steady but never healthy, or this checks nothing");
}

// A single blip at the ceiling: an isolated lossy sample every twenty seconds
// on an otherwise fast link must not cost the top level, because a step down
// needs two consecutive poor samples.
{
  const lossBlip = { ...fastLink, packetLoss: 6 };
  const blips = runLadder(300, (tick) => (tick % 20 === 0 ? lossBlip : fastLink),
    { startLevel: topLevel, uplinkLossPct: 0 });
  assert.equal(blips.samples.filter((sample) => sample.poor).length, 15,
    "the scenario must contain fifteen isolated poor samples");
  assert.deepEqual(blips.stepDowns, [], "an isolated poor sample must not step the top level down");
  assert.deepEqual(blips.climbs, [], "the ladder must have nothing to climb back from");
  assert.ok(blips.levels.every((level) => level === topLevel), "isolated blips must leave the top level untouched");
  assert.deepEqual(blips.pauses, [], "isolated blips must never pause video");

  // Chrome answers one connectivity check about every 2.5 s and the 1 s
  // ticks read that answer 2 or 3 times: one late answer, held for three
  // ticks, is one poor (and critical) sample, not three. Every stale reading
  // follows the fresh one it repeats.
  const lateAnswer = (tick) => (tick % 20 >= 10 && tick % 20 < 13
    ? { ...fastLink, rttMs: 700, rttFresh: tick % 20 === 10 }
    : fastLink);
  const heldTop = runLadder(300, lateAnswer, { startLevel: topLevel, uplinkLossPct: 0 });
  assert.deepEqual(heldTop.stepDowns, [], "one late answer read three times must not step the top level down");
  // Video pauses only at the floor, so the held answer comes before the
  // first climb: a fast tick sets the round-trip baseline, then one 700 ms
  // answer is read three times.
  const heldFloor = runLadder(4, (tick) => (tick === 1 ? fastLink : { ...fastLink, rttMs: 700, rttFresh: tick === 2 }),
    { startLevel: 0, uplinkLossPct: 0 });
  assert.equal(heldFloor.levels[3], 0, "the held answer must be read at the floor");
  assert.deepEqual(heldFloor.pauses, [], "one late answer read three times must not pause video at the floor");
  // Three late answers in a row are three samples and still pause at the
  // floor (after a fast start, so the round-trip baseline is the fast link's).
  const lateAnswers = runLadder(10, (tick) => (tick <= 5 ? fastLink : { ...fastLink, rttMs: 700 }),
    { startLevel: 0, uplinkLossPct: 0 });
  assert.ok(lateAnswers.pauses.length > 0, "three fresh critical answers must still pause video at the floor");

  // The same blip on the sender's own uplink behaves the same way.
  const uplinkBlips = runLadder(300, (tick) => ({ ...fastLink, uplinkLossPct: tick % 20 === 0 ? 6 : 0 }),
    { startLevel: topLevel });
  assert.deepEqual(uplinkBlips.stepDowns, [], "an isolated uplink-loss sample must not step the top level down");
  assert.equal(uplinkBlips.level, topLevel, "isolated uplink blips must leave the top level untouched");

  // Below the ceiling an uplink blip does cost something: it restarts the
  // climb streak, so the climb lands five samples after the blip.
  const climbingUplinkBlip = runLadder(60, (tick) => ({ ...fastLink, uplinkLossPct: tick === 3 ? 6 : 0 }));
  assert.deepEqual(climbingUplinkBlip.climbs, [{ tick: 8, from: 2, to: 3 }],
    "one uplink-loss sample must restart the climb streak");
  assert.deepEqual(climbingUplinkBlip.stepDowns, [], "one uplink-loss sample must not step down");

  // A sender whose own uplink keeps losing 8 % walks to the floor although
  // everything it receives is clean, never climbs, and (uplink loss being
  // poor, not critical) keeps sending video.
  const lossyUplink = runLadder(120, () => fastLink, { startLevel: topLevel, uplinkLossPct: 8 });
  assert.ok(lossyUplink.samples.every((sample) => sample.good && sample.packetLoss === 0),
    "the inbound side of a sender with a lossy uplink must still read clean");
  assert.deepEqual(ticksOf(lossyUplink.stepDowns), [2, 4, 6], "a sustained lossy uplink must walk the sender to the floor");
  assert.deepEqual(lossyUplink.climbs, [], "a sustained lossy uplink must not climb");
  assert.equal(lossyUplink.level, 0, "a sustained lossy uplink must rest at the floor");
  assert.deepEqual(lossyUplink.pauses, [], "a lossy uplink alone must not pause video");

  // That holds while nothing says the link has room. Once the page knows
  // what it sends and the estimate is several times that, the loss is not
  // the link being full: sending less cures nothing and the resends repair
  // it, so the sender keeps its level (measured: a viewer of three such
  // cameras at 10 % got 40 to 43 of 45 frames a second held at the top
  // level, 20 with the senders walked to the floor).
  const sending = { outboundKbps: 190, outboundAudioKbps: 33 };
  const randomLoss = runLadder(120, () => ({ ...fastLink, ...sending, availableOutgoingKbps: 919 }),
    { startLevel: topLevel, uplinkLossPct: 10 });
  assert.deepEqual(randomLoss.stepDowns, [], "upload loss with room to spare must not step the sender down");
  assert.equal(randomLoss.level, topLevel, "upload loss with room to spare must leave the top level");
  const climbsThroughLoss = runLadder(60, () => ({ ...fastLink, ...sending, availableOutgoingKbps: 919 }),
    { startLevel: 0, uplinkLossPct: 10 });
  assert.equal(climbsThroughLoss.level, topLevel, "upload loss with room to spare must not hold back the climb");
  // The same loss with the estimate at what is sent is a full link: the
  // ladder is the cure there (measured on 300 kbit and 8 %: 6 to 9 frames a
  // second and 27 to 61 % audio loss held at the top, 13 to 15 and 8 to
  // 10 % on the ladder).
  // An estimate of 345 is over the classifier's own bar, so only this rule
  // can step these samples down.
  const fullLink = runLadder(120, () => ({ ...fastLink, ...sending, availableOutgoingKbps: 345 }),
    { startLevel: topLevel, uplinkLossPct: 16 });
  assert.deepEqual(ticksOf(fullLink.stepDowns), [2, 4, 6], "upload loss on a full link must walk the sender to the floor");
  assert.deepEqual(fullLink.climbs, [], "upload loss on a full link must not climb");

  // Two poor samples in a row are what a step down takes: exactly one level,
  // regained after five clean samples, and (not following a climb) without
  // lengthening the next climb.
  const doubleBlip = runLadder(60, (tick) => (tick === 20 || tick === 21 ? lossBlip : fastLink),
    { startLevel: topLevel, uplinkLossPct: 0 });
  assert.deepEqual(doubleBlip.stepDowns, [{ tick: 21, from: 3, to: 2 }],
    "two consecutive poor samples must step the top level down exactly once");
  assert.deepEqual(doubleBlip.climbs, [{ tick: 26, from: 2, to: 3 }],
    "five clean samples after a double blip must restore the top level");
  assert.ok(doubleBlip.thresholds.every((threshold) => threshold === 5),
    "a step down that does not follow a climb must not lengthen the next climb");
}

// Recovery to the top: a poor phase walks the ladder to the floor, one climb
// attempt fails (stepped back down inside the failure window), and then the
// link turns fast for good. The one failed climb doubles the threshold, so
// the way back up takes ten samples per level instead of five; it must still
// be monotonic, and the threshold returns to its base once a climb has held.
{
  const fastFrom = 28;
  const phaseAt = (tick) => {
    if (tick <= 10) return fastLink;          // established at the top
    if (tick <= 20) return poorLink;          // walks 3 -> 0
    if (tick <= 25) return fastLink;          // five clean samples: climb to 1
    if (tick <= 27) return poorLink;          // the climb fails
    return fastLink;                          // fast for good
  };
  const recovery = runLadder(120, phaseAt, { startLevel: topLevel, uplinkLossPct: 0 });
  assert.deepEqual(recovery.stepDowns, [
    { tick: 12, from: 3, to: 2 },
    { tick: 14, from: 2, to: 1 },
    { tick: 16, from: 1, to: 0 },
    { tick: 27, from: 1, to: 0 }
  ], "the poor phase must walk to the floor and the failed climb must step back down");
  assert.equal(levelAt(recovery, 20), 0, "the poor phase must end at the floor");
  assert.equal(recovery.thresholds[25], 5, "a climb that has not failed yet must not lengthen the threshold");
  assert.equal(recovery.thresholds[26], 10, "exactly one failed climb must double the threshold once");
  assert.equal(Math.max(...recovery.thresholds), 10, "one failed climb must not lengthen the threshold past ten");
  assert.deepEqual(recovery.climbs, [
    { tick: 25, from: 0, to: 1 },
    { tick: 37, from: 0, to: 1 },
    { tick: 47, from: 1, to: 2 },
    { tick: 57, from: 2, to: 3 }
  ], "after one failed climb a fast link must climb one level every ten samples");
  const reachedTopAt = recovery.levels.findIndex((level, index) => index + 1 >= fastFrom && level === topLevel) + 1;
  assert.equal(reachedTopAt - fastFrom + 1, 30, "the fast link must be back at the top after thirty samples");
  assert.ok(reachedTopAt - fastFrom + 1 <= 60, "the fast link must be back at the top within sixty samples");
  const recoveryLevels = recovery.levels.slice(fastFrom - 1);
  assert.ok(recoveryLevels.every((level, index) => index === 0 || level >= recoveryLevels[index - 1]),
    "the climb back on a fast link must never step down");
  assert.equal(recovery.level, topLevel, "the recovered link must hold the top level");
  // The last climb is at tick 57; it has held for more than fifteen samples
  // from tick 73 on.
  assert.equal(recovery.thresholds[71], 10, "the threshold must stay lengthened while the last climb is on probation");
  assert.equal(recovery.thresholds[72], 5, "a climb that has held for more than fifteen samples must restore the base threshold");
  assert.equal(recovery.threshold, 5, "the recovered link must end with the base climb threshold");
  assert.deepEqual(recovery.pauses, [], "a poor but not critical phase must not pause video");
}

// One remote sender as one tick of the stats loop sees it: a camera and an
// audio inbound-rtp window that lost `uplinkLossPct` on the sender's uplink
// and `ownDownlinkLossPct` on the receiver's own downlink.
function remoteSender(participantID, uplinkLossPct, { ownDownlinkLossPct = 0, jitterMs = 3, cameraPaused = false } = {}) {
  const delivered = (1 - uplinkLossPct / 100) * (1 - ownDownlinkLossPct / 100);
  // A sender whose camera is paused sends audio only.
  const kinds = cameraPaused ? [["audio", 100]] : [["video", 200], ["audio", 100]];
  return kinds.map(([kind, packets]) => {
    const received = Math.round(packets * delivered);
    // The camera is the video stream that carries the camera role (app.js: the
    // remote track's role); a screen share would carry "screen".
    const role = kind === "video" ? "camera" : null;
    return { participantID, kind, role, lost: packets - received, received, jitterMs };
  });
}

// The inbound side of a four-person room for one participant: three remote
// senders, each with its own uplink: either a loss percentage, or
// { lossPct, jitterMs } for an uplink that also queues.
function roomStreams(uplinks, options) {
  return uplinks.flatMap((uplink, index) => {
    const { lossPct, jitterMs } = typeof uplink === "number" ? { lossPct: uplink } : uplink;
    return remoteSender(`remote-${index + 1}`, lossPct, jitterMs === undefined ? options : { ...options, jitterMs });
  });
}

// The senders' own uplink reports, keyed like roomStreams' participants, as
// each sender measures its uplink and the server relays it (source_quality).
// A stream's jitter in this model is the sender's uplink queueing plus the
// receiver's own path (ownPathJitterMs, remoteSender's default 3 ms), so a
// queueing sender reports the part above the receiver's path.
function senderReports(uplinks, ownPathJitterMs = 3) {
  return new Map(uplinks.map((uplink, index) => {
    const { lossPct, jitterMs } = typeof uplink === "number" ? { lossPct: uplink } : uplink;
    const reportedJitterMs = jitterMs === undefined ? 0 : Math.max(0, jitterMs - ownPathJitterMs);
    // The app's source_quality shape: per-kind loss, camera and audio jitter.
    return [`remote-${index + 1}`, {
      videoLossPct: lossPct, audioLossPct: lossPct, jitterMs: reportedJitterMs, audioJitterMs: reportedJitterMs
    }];
  }));
}

const goodParticipantLink = { rttMs: 20, availableOutgoingKbps: 5000 };
const goodParticipantSample = (uplinkLossPcts) => ({
  ...goodParticipantLink,
  streams: roomStreams(uplinkLossPcts),
  senderUplinks: senderReports(uplinkLossPcts)
});
// The same room seen without the senders' reports (an older server or
// clients): the receiver can only take the cleanest stream as its own link.
const goodParticipantSampleWithoutReports = (uplinkLossPcts) => ({
  ...goodParticipantLink,
  streams: roomStreams(uplinkLossPcts)
});

// Room mixes, seen from the participant with the good link (20 ms round trip,
// 5 Mbps estimate, clean own uplink). As long as one remote sender's stream
// arrives clean, the minimum per-stream loss proves the good participant's
// own path and the ladder holds the top level whatever the others' uplinks do.
for (const [name, uplinkLossPcts] of [
  ["4 good", [0, 0, 0]],
  ["3 good / 1 bad", [0, 0, 12]],
  ["2 good / 2 bad", [0, 8, 12]],
  ["2 good / 2 bad, critical uplinks", [0, 40, 60]],
  // Bad uplinks queue as well as drop: the bad senders' streams arrive with
  // poor (90 ms) and critical (150 ms) jitter.
  ["2 good / 2 bad, lossy and jittery uplinks", [0, { lossPct: 8, jitterMs: 90 }, { lossPct: 12, jitterMs: 150 }]],
  ["2 good / 2 bad, jittery uplinks without loss", [{ lossPct: 0, jitterMs: 150 }, 0, { lossPct: 0, jitterMs: 90 }]]
]) {
  const mix = runLadder(300, () => goodParticipantSample(uplinkLossPcts), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(mix.samples.every((sample) => sample.packetLoss === 0 && sample.jitterMs === 3 && sample.good),
    `${name}: one clean inbound stream must keep the good participant's own-link sample good`);
  assert.deepEqual(mix.stepDowns, [], `${name}: the good participant must never step down`);
  assert.ok(mix.levels.every((level) => level === topLevel), `${name}: the good participant must hold the top level`);
  assert.deepEqual(mix.pauses, [], `${name}: the good participant must never pause video`);

  const joining = runLadder(60, () => goodParticipantSample(uplinkLossPcts), { uplinkLossPct: 0 });
  assert.deepEqual(joining.climbs, [{ tick: 5, from: 2, to: 3 }],
    `${name}: a good participant joining the room must reach the top on its fifth sample`);
}

// 1 good / 3 bad: every remote sender has a lossy uplink, so the good
// participant has no clean inbound stream at all.
//
// Loss and queueing on the three senders' uplinks reach the good participant
// exactly as its own downlink's would. Each sender now reports its own uplink
// and the server relays it (source_quality), so the good participant
// discounts it: its own-link sample stays good, it holds level 3 and keeps
// sending video. Before (B1), and still without the reports, it read its own
// perfect link as poor, walked 3 -> 0, and paused its camera once the
// cleanest remote uplink lost more than 10 %.
{
  // Three lossy remote uplinks seen over a clean own link, and three clean
  // senders seen over an own downlink that really loses 8 %, now get
  // different verdicts: stepping down is right for the second only. Without
  // the senders' reports the two remain indistinguishable.
  const verdictOf = (run) => ({
    stepDowns: run.stepDowns,
    levels: run.levels,
    samples: run.samples.map(({ packetLoss, poor, critical, good }) => ({ packetLoss, poor, critical, good }))
  });
  const lossyRemoteUplinks = runLadder(30, () => goodParticipantSample([8, 12, 9]),
    { startLevel: topLevel, uplinkLossPct: 0 });
  const lossyOwnDownlink = runLadder(30, () => ({
    ...goodParticipantLink,
    streams: roomStreams([0, 0, 0], { ownDownlinkLossPct: 8 })
  }), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.equal(lossyOwnDownlink.level, 0, "an own downlink that loses 8 % must walk the ladder to the floor");
  assert.notDeepEqual(verdictOf(lossyRemoteUplinks), verdictOf(lossyOwnDownlink),
    "with the senders' reports, remote uplink loss must not read as own downlink loss");
  assert.equal(lossyRemoteUplinks.level, topLevel, "lossy remote uplinks must leave the good participant at the top level");
  const unreportedRemoteUplinks = runLadder(30, () => goodParticipantSampleWithoutReports([8, 12, 9]),
    { startLevel: topLevel, uplinkLossPct: 0 });
  assert.deepEqual(verdictOf(unreportedRemoteUplinks), verdictOf(lossyOwnDownlink),
    "without the senders' reports remote uplink loss still reads as own downlink loss");

  const healAt = 61;
  // With the senders' reports every row holds: the own-link sample stays good,
  // nothing steps down or pauses, and the good participant stays at the top
  // through a minute of bad remote uplinks and their healing.
  const allBadUplinkRows = [
    { name: "moderate bad uplinks (8/12/9 %)", uplinkLossPcts: [8, 12, 9] },
    { name: "severe bad uplinks (11/12/14 %)", uplinkLossPcts: [11, 12, 14] },
    {
      // Uplinks that queue without dropping anything: the jitter estimate
      // discounts the senders' reported uplink jitter the same way.
      name: "queueing bad uplinks (no loss, jitter 60/90/70 ms)",
      uplinkLossPcts: [{ lossPct: 0, jitterMs: 60 }, { lossPct: 0, jitterMs: 90 }, { lossPct: 0, jitterMs: 70 }]
    }
  ];
  for (const row of allBadUplinkRows) {
    // The bad uplinks hold for a minute, then heal.
    const run = runLadder(120, (tick) => goodParticipantSample(tick < healAt ? row.uplinkLossPcts : [0, 0, 0]),
      { startLevel: topLevel, uplinkLossPct: 0 });
    const whileBad = run.samples.slice(0, healAt - 1);
    assert.ok(whileBad.every((sample) => sample.packetLoss === 0),
      `${row.name}: once the senders' uplink loss is discounted the own-link loss reads 0`);
    assert.ok(whileBad.every((sample) => sample.jitterMs === 3),
      `${row.name}: once the senders' uplink jitter is discounted the own-link jitter is the own path's`);
    assert.ok(whileBad.every((sample) => !sample.poor && !sample.critical),
      `${row.name}: the good participant's own-link sample stays good`);
    assert.deepEqual(run.stepDowns, [], `${row.name}: the good participant never steps down`);
    assert.ok(run.levels.every((level) => level === topLevel), `${row.name}: the good participant holds the top level`);
    assert.deepEqual(run.pauses, [], `${row.name}: the good participant never pauses its video`);
    assert.deepEqual(run.resumes, [], `${row.name}: there is nothing to resume`);
    assert.deepEqual(run.climbs, [], `${row.name}: there is nothing to climb back`);
    assert.equal(run.videoSuspended, false, `${row.name}: the good participant ends with video sending`);
  }

  // A good participant already at the floor when the remote uplinks turn
  // critical keeps its camera too; without the reports it used to lose it on
  // the third sample.
  const atFloor = runLadder(10, () => goodParticipantSample([11, 12, 14]), { startLevel: 0, uplinkLossPct: 0 });
  assert.deepEqual(atFloor.pauses, [],
    "at the floor, critical remote uplink loss must not pause the good participant's video");
  const atFloorUnreported = runLadder(10, () => goodParticipantSampleWithoutReports([11, 12, 14]),
    { startLevel: 0, uplinkLossPct: 0 });
  assert.deepEqual(atFloorUnreported.pauses, [3],
    "without the senders' reports, three critical samples of remote uplink loss still pause the video");
}

// 4 bad: here the observed participant's own link really is lossy (8 % each
// way, 120 ms round trip), so stepping down to the floor is the right answer.
//
// Each inbound stream compounds the sender's uplink loss with the observer's
// own 8 % downlink loss (about 15 %, critical). With the senders' reports the
// observer discounts their share and reads its own 8 %: poor, at the floor,
// and not paused. Before (B1) the compounded estimate paused its camera.
{
  const badParticipantSample = {
    rttMs: 120,
    availableOutgoingKbps: 400,
    uplinkLossPct: 8,
    streams: roomStreams([8, 12, 9], { ownDownlinkLossPct: 8, jitterMs: 12 }),
    senderUplinks: senderReports([8, 12, 9])
  };
  const allBad = runLadder(120, () => badParticipantSample, { startLevel: topLevel });
  assert.deepEqual(ticksOf(allBad.stepDowns), [2, 4, 6], "4 bad: a participant on a lossy link must walk to the floor");
  assert.ok(allBad.levels.slice(5).every((level) => level === 0), "4 bad: a participant on a lossy link must stay at the floor");
  assert.deepEqual(allBad.climbs, [], "4 bad: a participant on a lossy link must not attempt a climb");
  assert.ok(allBad.samples.every((sample) => sample.packetLoss >= 7 && sample.packetLoss <= 9 && !sample.critical),
    "4 bad: with the senders' uplink loss discounted the own-link estimate reads the own link's 8 %");
  assert.deepEqual(allBad.pauses, [], "4 bad: an own link losing 8 % rests at the floor without pausing video");
  assert.equal(allBad.videoSuspended, false, "4 bad: video keeps sending at the floor");
  const allBadUnreported = runLadder(120, () => ({ ...badParticipantSample, senderUplinks: undefined }),
    { startLevel: topLevel });
  assert.deepEqual(allBadUnreported.pauses, [6],
    "4 bad without the senders' reports: the compounded estimate still pauses video on reaching the floor");

  // The own link alone at the same 8 % (clean remote senders): poor, at the
  // floor, and not paused, which is what the row above now reads too.
  const ownLinkOnly = runLadder(120, () => ({
    ...badParticipantSample,
    streams: roomStreams([0, 0, 0], { ownDownlinkLossPct: 8, jitterMs: 12 }),
    senderUplinks: senderReports([0, 0, 0])
  }), { startLevel: topLevel });
  assert.ok(ownLinkOnly.samples.every((sample) => sample.packetLoss === 8 && sample.poor && !sample.critical),
    "an 8 % own link alone reads poor, not critical");
  assert.deepEqual(ticksOf(ownLinkOnly.stepDowns), [2, 4, 6], "an 8 % own link alone walks to the floor");
  assert.deepEqual(ownLinkOnly.pauses, [], "an 8 % own link alone must not pause video");
}

// Remote badges against the own verdict, on the same ticks: each remote tile
// is judged on that sender's own streams, while the ladder is judged on the
// own-link estimate. A bad sender must wear the warning without dragging the
// good participant down, as long as one clean stream exists.
{
  const badgesFor = (uplinkLossPcts, ticks = 5) =>
    runLadder(ticks, () => goodParticipantSample(uplinkLossPcts), { startLevel: topLevel, uplinkLossPct: 0 });

  // Four-person room, one clean sender among two bad ones.
  const twoBad = badgesFor([0, 8, 12]);
  assert.deepEqual(sampleOf(twoBad, 1).badgeCandidates,
    { local: "good", "remote-1": "good", "remote-2": "poor", "remote-3": "poor" },
    "each sample must judge every remote sender on its own streams");
  assert.deepEqual(sampleOf(twoBad, 1).badges,
    { local: "unknown", "remote-1": "unknown", "remote-2": "unknown", "remote-3": "unknown" },
    "one sample must not mark any tile yet");
  assert.deepEqual(sampleOf(twoBad, 2).badges,
    { local: "unknown", "remote-1": "unknown", "remote-2": "unknown", "remote-3": "unknown" },
    "a two-second poor burst must not mark any tile yet");
  assert.deepEqual(sampleOf(twoBad, 3).badges,
    { local: "unknown", "remote-1": "unknown", "remote-2": "poor", "remote-3": "poor" },
    "three consecutive poor samples must mark the bad senders' tiles poor");
  assert.deepEqual(sampleOf(twoBad, 4).badges,
    { local: "unknown", "remote-1": "unknown", "remote-2": "poor", "remote-3": "poor" },
    "four healthy samples must not mark the local and the clean sender's tiles good yet");
  assert.deepEqual(sampleOf(twoBad, 5).badges,
    { local: "good", "remote-1": "good", "remote-2": "poor", "remote-3": "poor" },
    "five healthy samples must mark the local and the clean sender's tiles good");
  assert.ok(twoBad.samples.every((sample) => sample.good && !sample.poor),
    "the own-link verdict must stay good on the very samples that mark two senders poor");
  assert.equal(twoBad.level, topLevel, "bad senders' badges must not cost the good participant its level");

  // Three bad senders and one clean one: a fourth remote stream, so a
  // five-person room (in a four-person room three bad senders leave no clean
  // stream; that is the pinned case below).
  const threeBadOneClean = badgesFor([8, 12, 9, 0]);
  assert.deepEqual(sampleOf(threeBadOneClean, 5).badges,
    { local: "good", "remote-1": "poor", "remote-2": "poor", "remote-3": "poor", "remote-4": "good" },
    "three bad senders must wear the warning while the clean sender and the local tile stay good");
  assert.ok(threeBadOneClean.samples.every((sample) => sample.good && !sample.poor && sample.packetLoss === 0),
    "one clean stream must keep the own-link verdict good while three senders are marked poor");
  assert.equal(threeBadOneClean.level, topLevel, "one clean stream must keep the good participant at the top level");

  // Five-person room, four clean senders, and this participant's own download
  // losing 8 %: every sender's streams read 8 %, but none of it is theirs. The
  // badges used to mark all four poor on this participant's screen alone. With
  // the server's own measurement of the download, and with the senders'
  // reports only, the senders stay good.
  const ownLossyRoom = (serverDownlink) => runLadder(8, () => ({
    ...goodParticipantLink,
    streams: roomStreams([0, 0, 0, 0], { ownDownlinkLossPct: 8 }),
    senderUplinks: senderReports([0, 0, 0, 0]),
    ...(serverDownlink ? { serverDownlink: { lossPct: 8, jitterMs: 5 } } : {})
  }), { startLevel: topLevel, uplinkLossPct: 0 });
  for (const [label, run] of [["server downlink", ownLossyRoom(true)], ["senders' reports", ownLossyRoom(false)]]) {
    assert.deepEqual(sampleOf(run, 5).badges,
      { local: "good", "remote-1": "good", "remote-2": "good", "remote-3": "good", "remote-4": "good" },
      `${label}: a lossy own download must not mark clean senders poor`);
  }
  // The same lossy download with one sender really losing 12 % upstream: that
  // sender alone is marked poor.
  const ownLossyOneBad = runLadder(8, () => ({
    ...goodParticipantLink,
    streams: roomStreams([0, 12, 0, 0], { ownDownlinkLossPct: 8 }),
    senderUplinks: senderReports([0, 12, 0, 0]),
    serverDownlink: { lossPct: 8, jitterMs: 5 }
  }), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.deepEqual(sampleOf(ownLossyOneBad, 5).badges,
    { local: "good", "remote-1": "good", "remote-2": "poor", "remote-3": "good", "remote-4": "good" },
    "on a lossy own download a sender that really loses packets must still be marked poor");

  // A sender marked poor that then turns its microphone and camera off sends
  // nothing this client can judge. Its badge used to stay red for the rest of
  // the call; it now returns to unknown on the eighth silent sample, and the
  // clean senders' badges are untouched.
  const wentSilent = runLadder(14, (tick) => ({
    ...goodParticipantLink,
    streams: roomStreams(tick <= 4 ? [0, 12, 0, 0] : [0, 0, 0, 0])
      .filter((stream) => tick <= 4 || stream.participantID !== "remote-2"),
    senderUplinks: senderReports(tick <= 4 ? [0, 12, 0, 0] : [0, 0, 0, 0])
  }), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.equal(sampleOf(wentSilent, 4).badges["remote-2"], "poor", "the lossy sender is marked poor first");
  assert.equal(sampleOf(wentSilent, 11).badges["remote-2"], "poor", "seven silent samples keep the badge");
  assert.equal(sampleOf(wentSilent, 12).badges["remote-2"], "unknown", "the eighth silent sample resets it");
  assert.equal(sampleOf(wentSilent, 12).badges["remote-1"], "good", "silence of one sender leaves the others alone");

  // Degraded, not poor: a 3 % uplink marks its sender degraded only.
  assert.equal(sampleOf(badgesFor([0, 3, 12]), 3).badges["remote-2"], "degraded",
    "a sender losing 3 % must be marked degraded, not poor");

  // Four-person room, all three remote senders bad: the badges mark the three
  // senders poor and the local tile good, and with the senders' reports the
  // ladder's own-link verdict agrees with the local tile (B1: it used to read
  // poor and step the good participant down twice in five samples).
  const threeBad = badgesFor([8, 12, 9]);
  assert.deepEqual(sampleOf(threeBad, 5).badges,
    { local: "good", "remote-1": "poor", "remote-2": "poor", "remote-3": "poor" },
    "three bad senders must wear the warning while the local tile reads good");
  assert.ok(threeBad.samples.every((sample) => !sample.poor),
    "with no clean stream but the senders' reports, the own-link verdict must not read poor");
  assert.equal(threeBad.level, topLevel, "with the senders' reports the good participant holds the top level");
}

// The simulcast layer on a perfect link: the requested camera layer starts at
// medium, reaches high on the fifth clean sample, and holds.
{
  const perfect = runLadder(300, () => fastLink, { uplinkLossPct: 0, simulcastEnabled: true });
  assert.equal(perfect.layers[3], "medium", "four clean samples must not raise the camera layer yet");
  assert.equal(perfect.layers[4], "high", "the fifth clean sample must raise the camera layer to high");
  assert.ok(perfect.layers.slice(4).every((layer) => layer === "high"),
    "a perfect link must hold the high camera layer");
  assert.equal(perfect.cameraLayer, "high", "a perfect link must finish on the high camera layer");

  const fromLow = runLadder(300, () => fastLink, { uplinkLossPct: 0, simulcastEnabled: true, startLayer: "low" });
  assert.deepEqual([fromLow.layers[3], fromLow.layers[4], fromLow.layers[8], fromLow.layers[9]],
    ["low", "medium", "medium", "high"], "a perfect link must raise the camera layer one step every five samples");
  assert.ok(fromLow.layers.slice(9).every((layer) => layer === "high"),
    "a perfect link must hold the high camera layer after climbing from low");

  // A slow decoder on a perfect link drops frames without any packet loss.
  // With measured loss at zero the app leaves those drops out of the layer
  // decision, so the layer still reaches high and holds.
  const slowDecoder = runLadder(300, () => ({ ...fastLink, cameraDroppedFramesPct: 30 }),
    { uplinkLossPct: 0, simulcastEnabled: true });
  assert.equal(slowDecoder.layers[4], "high", "decode-only frame drops must not delay the high camera layer");
  assert.ok(slowDecoder.layers.slice(4).every((layer) => layer === "high"),
    "decode-only frame drops on a perfect link must not lower the camera layer");

  // The allowance is tied to a measured loss of exactly zero (app.js:
  // `lossKnown && packetLoss === 0`). With any measured loss, here 0.5 %,
  // which by itself still counts as a good camera sample, the same frame
  // drops are charged to the network and lower the layer. This contrast
  // shows the harness applies the app's rule and not a blanket exemption.
  const lossyDecoder = runLadder(20, () => ({ ...fastLink, packetLoss: 0.5, cameraDroppedFramesPct: 30 }),
    { uplinkLossPct: 0, simulcastEnabled: true, startLayer: "high" });
  assert.ok(lossyDecoder.samples.every((sample) => sample.packetLoss === 0.5 && sample.good),
    "0.5 % loss must still classify as a good link");
  assert.deepEqual([lossyDecoder.layers[0], lossyDecoder.layers[1], lossyDecoder.layers[3]],
    ["high", "medium", "low"], "frame drops alongside any measured packet loss lower the camera layer");
  assert.equal(lossyDecoder.cameraLayer, "low", "frame drops alongside measured packet loss hold the low camera layer");
}

// The camera layer is one layer for every tile, so it must not follow the bad
// senders' uplinks. Two of three remote senders lose 8 % and 12 % upstream
// with the local download clean: their camera streams carry that loss (6.7 %
// pooled), which the discount takes off by each sender's report. The layer
// holds high on every sample, where the raw pool stepped it down.
{
  const twoOfThreeBad = runLadder(120, () => goodParticipantSample([0, 8, 12]), {
    startLevel: topLevel, uplinkLossPct: 0, simulcastEnabled: true, startLayer: "high"
  });
  assert.equal(twoOfThreeBad.layers.length, 120, "the layer must be recorded on every sample");
  assert.ok(twoOfThreeBad.layers.every((layer) => layer === "high"),
    "2 good / 2 bad senders with a clean local download: the camera layer must stay high");
  assert.ok(twoOfThreeBad.samples.every((sample) => sample.packetLoss === 0),
    "the own-link verdict behind the layer must read the clean download");

  // The same room's camera frames: the two bad senders (8 % and 12 % uplink)
  // lose 20 % of their camera frames (late frames dropped at decode), the good
  // sender none. Pooled over every sender the drops read 13.3 % and stepped the
  // one shared camera layer down; the layer decision takes only the senders
  // whose uplink is under 2 %, which here is the good sender alone (0 %).
  const dropsFromBadUplinks = [
    { participantID: "remote-1", droppedDelta: 0, decodedDelta: 100 },
    { participantID: "remote-2", droppedDelta: 20, decodedDelta: 80 },
    { participantID: "remote-3", droppedDelta: 20, decodedDelta: 80 }
  ];
  const droppingRoom = runLadder(120, () => ({
    ...goodParticipantSample([0, 8, 12]), cameraDropsBySender: dropsFromBadUplinks
  }), { startLevel: topLevel, uplinkLossPct: 0, simulcastEnabled: true, startLayer: "high" });
  assert.ok(droppingRoom.layers.every((layer) => layer === "high"),
    "frame drops from the bad senders' uplinks must not move the shared camera layer");
  assert.ok(droppingRoom.samples.every((sample) => sample.packetLoss === 0),
    "the drops scenario keeps the clean own-link verdict");
}

// 1 good / 3 bad after the bad senders pause their cameras (seen in
// one-fast-three-bad-uplinks). The impairment reaches the good participant a
// second or two before the senders' updated reports do, so it steps down
// once on stale reports. From then on the three bad senders, paused at the
// floor, send audio only: their audio crosses the same queueing uplink, but
// a paused camera has no jitter to report. With only the camera's report,
// the good participant read that queueing (35-45 ms) as its own jitter, never
// counted a transport-healthy sample again, and stayed below the top level
// on a perfect link. Each sender now reports its microphone's uplink jitter
// too, and the good participant climbs straight back.
{
  const pausedBadUplinks = [{ lossPct: 8, jitterMs: 40 }, { lossPct: 12, jitterMs: 45 }, { lossPct: 9, jitterMs: 35 }];
  const withoutCameraJitter = (reports, { audioJitter }) => new Map([...reports].map(([id, report]) =>
    [id, { ...report, jitterMs: null, audioJitterMs: audioJitter ? report.audioJitterMs : null }]));
  const pausedRoom = ({ audioJitter }) => (tick) => tick <= 2
    // The first impaired seconds: every stream already lossy, every report
    // still the clean one sent just before.
    ? { ...goodParticipantLink, streams: roomStreams([60, 60, 60]), senderUplinks: senderReports([0, 0, 0]) }
    : {
      ...goodParticipantLink,
      streams: roomStreams(pausedBadUplinks, { cameraPaused: true }),
      senderUplinks: withoutCameraJitter(senderReports(pausedBadUplinks), { audioJitter })
    };

  const reported = runLadder(120, pausedRoom({ audioJitter: true }), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.deepEqual(ticksOf(reported.stepDowns), [2], "stale reports cost the good participant exactly one early step");
  assert.deepEqual(reported.climbs.map(({ from, to }) => ({ from, to })), [{ from: topLevel - 1, to: topLevel }],
    "with the senders' audio jitter reported, the good participant climbs straight back to the top");
  assert.ok(reported.climbs[0].tick <= 2 + 10, `the climb back must come within ten samples (tick ${reported.climbs[0].tick})`);
  assert.equal(reported.level, topLevel, "the good participant ends at the top level");
  assert.ok(reported.samples.slice(2).every((sample) => sample.good && sample.jitterMs === 3),
    "once the reports arrive, the good participant's own-link jitter is its own 3 ms");
  assert.deepEqual(reported.pauses, [], "the good participant never pauses");

  // Without the audio report (the camera report alone): stuck below the top.
  const cameraOnly = runLadder(120, pausedRoom({ audioJitter: false }), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.deepEqual(ticksOf(cameraOnly.stepDowns), [2], "the same early step happens without the audio report");
  assert.deepEqual(cameraOnly.climbs, [], "without the audio report the good participant never climbs back");
  assert.equal(cameraOnly.level, topLevel - 1, "without the audio report the good participant stays below the top");
  assert.ok(cameraOnly.samples.slice(2).every((sample) => !sample.good && sample.jitterMs >= 30),
    "without the audio report the senders' queueing reads as the good participant's own jitter");

  // An audio stream with no audio report of its own still takes the camera's
  // (a sender on an older client), and a stream kind's own loss is used.
  assert.deepEqual(senderUplinkForStream({ videoLossPct: 4, audioLossPct: 1, jitterMs: 20, audioJitterMs: null }, { kind: "audio" }),
    { lossPct: 1, jitterMs: 20 }, "an audio stream without an audio jitter report falls back to the camera's");
  assert.deepEqual(senderUplinkForStream({ videoLossPct: 4, audioLossPct: 1, jitterMs: 20, audioJitterMs: 35 }, { kind: "audio" }),
    { lossPct: 1, jitterMs: 35 }, "an audio stream takes the audio jitter report");
  assert.deepEqual(senderUplinkForStream({ videoLossPct: 4, audioLossPct: 1, jitterMs: 20, audioJitterMs: 35 }, { kind: "video" }),
    { lossPct: 4, jitterMs: 20 }, "a video stream takes the camera's report");
  assert.equal(senderUplinkForStream(undefined, { kind: "audio" }), null, "no report means no discount");
}

// A step-down on inbound damage alone is not a failed climb. The good
// participant joins at level 2 and climbs to the top on its fifth sample;
// four samples later the three bad senders' impairment reaches it before
// their reports do, and it steps down. A climb only raises what this
// participant sends, so a failed one shows on the send path (its uplink loss,
// a growing round trip, a starved send estimate). Here the round trip stays
// at 20 ms and the uplink is clean, so the climb threshold stays at its base
// and the participant is back at the top five samples after the reports
// arrive. The same step with the round trip blown up counts as a failed
// climb and doubles the threshold.
{
  const pausedBadUplinks = [{ lossPct: 8, jitterMs: 40 }, { lossPct: 12, jitterMs: 45 }, { lossPct: 9, jitterMs: 35 }];
  const lateReportsRoom = ({ rttMs }) => (tick) => {
    if (tick <= 7) return goodParticipantSample([0, 0, 0]);
    if (tick <= 9) {
      return { ...goodParticipantLink, rttMs, streams: roomStreams([60, 60, 60]), senderUplinks: senderReports([0, 0, 0]) };
    }
    return { ...goodParticipantLink, streams: roomStreams(pausedBadUplinks), senderUplinks: senderReports(pausedBadUplinks) };
  };

  const inboundOnly = runLadder(60, lateReportsRoom({ rttMs: 20 }), { uplinkLossPct: 0 });
  assert.deepEqual(ticksOf(inboundOnly.climbs), [5, 14],
    "after an inbound-only step the participant climbs back on the base threshold");
  assert.deepEqual(ticksOf(inboundOnly.stepDowns), [9], "the late reports cost one step");
  assert.ok(inboundOnly.thresholds.every((threshold) => threshold === 5),
    "an inbound-only step must not double the climb threshold");
  assert.equal(inboundOnly.level, topLevel, "the participant ends at the top level");

  const sendPath = runLadder(60, lateReportsRoom({ rttMs: 400 }), { uplinkLossPct: 0 });
  assert.deepEqual(ticksOf(sendPath.stepDowns), [9], "a step with the round trip blown up happens at the same tick");
  assert.equal(sendPath.thresholds[8], 10, "a step on the send path right after a climb doubles the threshold");
  assert.deepEqual(ticksOf(sendPath.climbs), [5, 19], "after a failed climb the next one waits for the doubled threshold");

  // The classifier tells the two apart.
  assert.equal(classifyNetworkSample({ rttMs: 20, packetLoss: 60, jitterMs: 3, availableOutgoingKbps: 5000 }).sendPathPoor, false,
    "inbound loss alone is not send-path damage");
  assert.equal(classifyNetworkSample({ rttMs: 400, packetLoss: 0, jitterMs: 3 }).sendPathPoor, true,
    "a round trip above the poor bar is send-path damage");
  assert.equal(classifyNetworkSample({ rttMs: 20, packetLoss: 0, jitterMs: 3, availableOutgoingKbps: 150 }).sendPathPoor, true,
    "a send estimate below the poor bar is send-path damage");
  assert.equal(classifyNetworkSample({ rttMs: 20, packetLoss: 0, jitterMs: 3, availableOutgoingKbps: 0 }).sendPathPoor, false,
    "a warming-up (zero) send estimate is not send-path damage");
}

// The sender discount must not hide the receiver's own bad downlink. The
// observer's downlink loses 12 % at a 20 ms round trip, so only loss can show
// it, and all three senders have lossy uplinks (8/12/9 %). With reports that
// match what each sender's packets lost, the discount leaves the observer's
// own 12 %, and it steps down. The discount is only as good as the reports:
// a report that over-states its sender's loss cancels the receiver's own
// loss too (5 points over still leaves it poor; 10 points over hides it),
// which is why the SFU reports its recent windows tightly (see
// bad-downlink-among-bad-senders in test-four-person-e2e.js).
{
  const badUplinks = [8, 12, 9];
  const overstated = (points) => new Map([...senderReports(badUplinks)].map(([id, report]) =>
    [id, { ...report, videoLossPct: report.videoLossPct + points, audioLossPct: report.audioLossPct + points }]));
  const badDownlinkRoom = (points) => () => ({
    ...goodParticipantLink,
    streams: roomStreams(badUplinks, { ownDownlinkLossPct: 12 }),
    senderUplinks: overstated(points)
  });

  const accurate = runLadder(30, badDownlinkRoom(0), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(accurate.samples.every((sample) => sample.packetLoss >= 10 && sample.packetLoss <= 13 && sample.poor),
    "with accurate sender reports the observer's own 12 % downlink loss shows through the discount");
  assert.ok(accurate.stepDowns.length > 0, "an own downlink losing 12 % must step the ladder down");

  const slightlyHigh = runLadder(30, badDownlinkRoom(5), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(slightlyHigh.samples.every((sample) => sample.packetLoss > 5 && sample.poor),
    "sender reports 5 points high still leave the observer's own downlink loss poor");

  const farTooHigh = runLadder(30, badDownlinkRoom(10), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(farTooHigh.samples.every((sample) => sample.packetLoss < 2),
    "sender reports 10 points high cancel the observer's own downlink loss (the limit of the discount)");

  // Small samples must not hide it either. Each sender's video delivered only
  // five packets this second, all of them by chance, while its audio lost the
  // expected ~21 % (10 % on its uplink, 12 % on the observer's downlink).
  // Taking the minimum over discounted streams read a lucky five-packet
  // stream as a clean own path (0 %); pooling every reported stream weighs
  // it by its five packets.
  const luckyVideo = ["remote-1", "remote-2", "remote-3"].flatMap((participantID) => [
    { participantID, kind: "audio", lossPct: 21, receivedDelta: 79, jitterMs: 3 },
    { participantID, kind: "video", role: "camera", lossPct: 0, receivedDelta: 5, jitterMs: 3 }
  ]);
  const tenPercentReports = new Map(["remote-1", "remote-2", "remote-3"].map((id) =>
    [id, { videoLossPct: 10, audioLossPct: 10, jitterMs: 0, audioJitterMs: 0 }]));
  const pooled = selectOwnLinkMeasurements(luckyVideo, {
    senderUplink: (id, stream) => senderUplinkForStream(tenPercentReports.get(id), stream)
  });
  assert.ok(pooled.lossPct >= 10 && pooled.lossPct <= 12,
    `a lucky five-packet stream must not hide the observer's own ~12 % loss (read ${pooled.lossPct} %)`);
}

// Senders near an outage (their uplinks lose 50 % or more) cannot speak for
// the receiver's own link: their few surviving packets are noise, and the
// discount amplifies any gap between a report and its stream. Their streams
// are skipped; with only such streams the own link is unmeasurable from the
// streams, so a fast participant is neither blamed for a 2-point report gap
// nor told its link is clean.
{
  const nearOutage = [72, 80, 85];
  // Reports two points under what the streams really lost, as at onset.
  const lagging = (uplinks, points) => new Map([...senderReports(uplinks)].map(([id, report]) =>
    [id, { ...report, videoLossPct: report.videoLossPct - points, audioLossPct: report.audioLossPct - points }]));

  const direct = selectOwnLinkMeasurements(
    roomStreams(nearOutage).map(({ participantID, kind, lost, received, jitterMs }) =>
      ({ participantID, kind, lossPct: packetLossPercentFromDeltas(lost, received), receivedDelta: received, jitterMs })),
    {
      pooledLossPct: 79, fallbackJitterMs: 60,
      senderUplink: (id, stream) => senderUplinkForStream(lagging(nearOutage, 2).get(id), stream)
    });
  assert.deepEqual(direct, { lossPct: null, jitterMs: null, unmeasurable: true },
    "only near-outage senders: the own link is unmeasurable, not the polluted pooled value");

  const fastAmongOutages = runLadder(60, () => ({
    ...goodParticipantLink, streams: roomStreams(nearOutage), senderUplinks: lagging(nearOutage, 2)
  }), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.deepEqual(fastAmongOutages.stepDowns, [], "a 2-point report gap on near-outage senders must not step a fast participant down");
  assert.ok(fastAmongOutages.samples.every((sample) => !sample.poor), "near-outage senders must not make a clean own link read poor");

  // One sender still working (10 %) is enough to see the receiver's own 12 %.
  const mixed = [72, 10, 85];
  const ownLossVisible = runLadder(30, () => ({
    ...goodParticipantLink, streams: roomStreams(mixed, { ownDownlinkLossPct: 12 }), senderUplinks: senderReports(mixed)
  }), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(ownLossVisible.samples.every((sample) => sample.packetLoss >= 10 && sample.poor),
    "one sender with a working uplink still shows the receiver's own 12 % downlink loss");
  assert.ok(ownLossVisible.stepDowns.length > 0, "and the ladder steps down on it");
}

// A pool of a few late video packets is noise. At the onset of the senders'
// outages their audio is skipped (near outage) and only a handful of video
// packets with lagging reports remain; read as own loss they stepped a fast
// participant down. Under 20 pooled packets the loss is unknown (null), not
// the pooled raw value, even when a jitter reading exists.
{
  const fewLatePackets = [
    { participantID: "remote-1", kind: "audio", lossPct: 58, receivedDelta: 15, jitterMs: 3 },
    { participantID: "remote-2", kind: "audio", lossPct: 78, receivedDelta: 11, jitterMs: 3 },
    { participantID: "remote-3", kind: "video", role: "camera", lossPct: 54, receivedDelta: 6, jitterMs: 3 }
  ];
  const reports = new Map([
    ["remote-1", { videoLossPct: 59, audioLossPct: 59, jitterMs: 0, audioJitterMs: 0 }],
    ["remote-2", { videoLossPct: 68, audioLossPct: 68, jitterMs: 0, audioJitterMs: 0 }],
    ["remote-3", { videoLossPct: 46.6, audioLossPct: 46.6, jitterMs: 0, audioJitterMs: 0 }]
  ]);
  const estimate = selectOwnLinkMeasurements(fewLatePackets, {
    pooledLossPct: 63, fallbackJitterMs: 40,
    senderUplink: (id, stream) => senderUplinkForStream(reports.get(id), stream)
  });
  assert.equal(estimate.lossPct, null, "six pooled packets must not be read as own loss");
  assert.equal(estimate.jitterMs, 3, "the jitter of a measured stream still counts");
  const verdict = classifyNetworkSample({ rttMs: 20, packetLoss: undefined, jitterMs: estimate.jitterMs, availableOutgoingKbps: 5000 });
  assert.equal(verdict.poor, false, "with own loss unknown a clean link does not read poor");
}

// The jitter discount must not hide the receiver's own jitter either. The
// observer's own download adds 60 ms of jitter (poor: above 50 ms) and its
// three senders' uplinks add 40-50 ms of their own; streams arrive with both.
// With reports that match each sender's queueing the discount leaves the
// observer's own 60 ms and the sample reads poor. Reports that over-state
// the senders' jitter cancel the observer's own: 20 ms too high leaves 40 ms
// (no longer poor, not healthy either), 40 ms too high leaves 20 ms (healthy),
// the same limit the loss discount has (B14).
{
  const senderJitter = [40, 50, 45];
  const ownJitterMs = 60;
  const jitteryRoom = (overstatedMs) => () => ({
    ...goodParticipantLink,
    streams: senderJitter.flatMap((jitterMs, index) =>
      remoteSender(`remote-${index + 1}`, 0, { jitterMs: jitterMs + ownJitterMs })),
    senderUplinks: new Map(senderJitter.map((jitterMs, index) => [`remote-${index + 1}`, {
      videoLossPct: 0, audioLossPct: 0, jitterMs: jitterMs + overstatedMs, audioJitterMs: jitterMs + overstatedMs
    }]))
  });

  const accurate = runLadder(30, jitteryRoom(0), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(accurate.samples.every((sample) => sample.jitterMs === ownJitterMs && sample.poor),
    "with accurate sender reports the observer's own 60 ms of jitter shows through the discount and reads poor");
  assert.ok(accurate.stepDowns.length > 0, "own jitter above the poor bar steps the ladder down");

  const twentyHigh = runLadder(30, jitteryRoom(20), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(twentyHigh.samples.every((sample) => sample.jitterMs === 40 && !sample.poor && !sample.good),
    "sender jitter reports 20 ms high leave 40 ms: no longer poor, not healthy either");

  const fortyHigh = runLadder(30, jitteryRoom(40), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(fortyHigh.samples.every((sample) => sample.jitterMs === 20 && sample.good),
    "sender jitter reports 40 ms high cancel the observer's own jitter (the limit of the discount)");
}

// The SFU's own measurement of the receiver's download (downlink_quality)
// replaces the estimate while it is fresh, and it holds exactly where the
// estimate fails: sender reports that over-state their loss cancel the
// receiver's own 12 % (B14), and senders near an outage leave the estimate
// unmeasurable. The server value has nothing of any sender's uplink in it.
// A stale value (older than 3 s: an older server, no transport-cc) falls
// back to the estimate.
{
  const badUplinks = [8, 12, 9];
  const overstatedByTen = new Map([...senderReports(badUplinks)].map(([id, report]) =>
    [id, { ...report, videoLossPct: report.videoLossPct + 10, audioLossPct: report.audioLossPct + 10 }]));
  const maskedRoom = (serverDownlink, serverDownlinkAgeMs = 0) => () => ({
    ...goodParticipantLink,
    streams: roomStreams(badUplinks, { ownDownlinkLossPct: 12 }),
    senderUplinks: overstatedByTen,
    serverDownlink,
    serverDownlinkAgeMs
  });
  const measured = runLadder(30, maskedRoom({ lossPct: 12, jitterMs: 2 }), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(measured.samples.every((sample) => sample.packetLoss === 12 && sample.poor),
    "the server's measured 12 % download loss shows where over-stated sender reports cancel the estimate");
  assert.ok(measured.stepDowns.length > 0, "and the ladder steps down on it");
  // It drives the ladder only. The server counts loss before NACK repair, and
  // pausing the own camera cannot help a download, so the pause and the
  // resume stay on the browser's estimate.
  assert.equal(measured.level, 0, "a measured 12 % download rests at the floor");
  assert.deepEqual(measured.pauses, [],
    "a measured critical download loss alone must not pause the own camera");
  const pausedByEstimate = runLadder(30, () => ({
    ...goodParticipantLink,
    streams: roomStreams([0, 0, 0], { ownDownlinkLossPct: 15 }),
    senderUplinks: senderReports([0, 0, 0]),
    serverDownlink: { lossPct: 15, jitterMs: 2 }
  }), { startLevel: 0, uplinkLossPct: 0 });
  assert.deepEqual(pausedByEstimate.pauses, [3],
    "an estimate that itself reads critical still pauses the camera at the floor");
  const resumes = runLadder(40, (tick) => ({
    ...goodParticipantLink,
    streams: roomStreams([0, 0, 0], { ownDownlinkLossPct: tick <= 10 ? 15 : 0 }),
    senderUplinks: senderReports([0, 0, 0]),
    serverDownlink: { lossPct: 12, jitterMs: 2 }
  }), { startLevel: 0, uplinkLossPct: 0 });
  assert.equal(resumes.pauses.length, 1, "the estimate pauses the camera once");
  assert.equal(resumes.resumes.length, 1,
    "and a healed estimate resumes it although the server still measures 12 % before repair");
  // The camera layer is not the ladder either: a server loss of exactly zero
  // must not excuse frame drops that the streams' own loss charges to the
  // network.
  const lossyStreamsCleanServer = runLadder(20, () => ({
    ...goodParticipantLink,
    streams: roomStreams([0, 0, 0], { ownDownlinkLossPct: 3 }),
    senderUplinks: senderReports([0, 0, 0]),
    serverDownlink: { lossPct: 0, jitterMs: 1 },
    cameraPacketLossPct: 0.5,
    cameraDroppedFramesPct: 30
  }), { uplinkLossPct: 0, simulcastEnabled: true, startLayer: "high" });
  assert.equal(lossyStreamsCleanServer.cameraLayer, "low",
    "frame drops alongside measured stream loss lower the camera layer whatever the server measured");
  // A queue only the streams see must reach the pause decision too.
  const jitterPause = runLadder(10, () => ({
    ...goodParticipantLink,
    streams: roomStreams([0, 0, 0], { jitterMs: 200 }),
    senderUplinks: senderReports([0, 0, 0]),
    serverDownlink: { lossPct: 0, jitterMs: 1 }
  }), { startLevel: 0, uplinkLossPct: 0 });
  assert.ok(jitterPause.samples.every((sample) => sample.critical && sample.jitterMs === 1),
    "the pause is judged on the estimate's jitter while the server's is the reported one");
  const stale = runLadder(30, maskedRoom({ lossPct: 12, jitterMs: 2 }, 3500), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(stale.samples.every((sample) => sample.packetLoss < 2),
    "a downlink_quality older than 3 s is not used: the estimate (here masked) applies");

  const nearOutage = [72, 80, 85];
  const outageRoom = (serverDownlink, ownDownlinkLossPct = 0) => () => ({
    ...goodParticipantLink,
    streams: roomStreams(nearOutage, { ownDownlinkLossPct }),
    senderUplinks: senderReports(nearOutage),
    serverDownlink
  });
  const cleanAmongOutages = runLadder(30, outageRoom({ lossPct: 0, jitterMs: 1 }), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(cleanAmongOutages.samples.every((sample) => sample.packetLoss === 0 && sample.jitterMs === 1 && !sample.poor),
    "among near-outage senders the server's measurement still judges a clean download (no longer unmeasurable)");
  assert.deepEqual(cleanAmongOutages.stepDowns, [], "and a clean download among near-outage senders holds the top level");
  const lossyAmongOutages = runLadder(30, outageRoom({ lossPct: 12, jitterMs: 1 }, 12), { startLevel: topLevel, uplinkLossPct: 0 });
  assert.ok(lossyAmongOutages.samples.every((sample) => sample.packetLoss === 12 && sample.poor),
    "among near-outage senders the server's measurement shows the receiver's own 12 % loss");

  // The server's queueing delay and the message's time travel with it, for
  // the downlink-overload shedding (chooseIncomingCameraShed); a message
  // without queue_delay_ms reads as no queue.
  assert.deepEqual(chooseOwnLinkQuality({ lossPct: 3, jitterMs: 4, at: 1000 }, { lossPct: 0, jitterMs: 0 }, 4000),
    { lossPct: 3, jitterMs: 4, queueMs: 0, at: 1000, unmeasurable: false, source: "server" });
  assert.deepEqual(chooseOwnLinkQuality({ lossPct: 3, jitterMs: 4, at: 1000 }, { lossPct: 0, jitterMs: 0 }, 4001),
    { lossPct: 0, jitterMs: 0, unmeasurable: false, source: "estimate" });
  assert.deepEqual(chooseOwnLinkQuality(null, { lossPct: null, jitterMs: null, unmeasurable: true }, 0),
    { lossPct: null, jitterMs: null, unmeasurable: true, source: "estimate" });
  assert.equal(chooseOwnLinkQuality({ lossPct: -1, jitterMs: 4, at: 0 }, { lossPct: 1, jitterMs: 1 }, 0).source, "estimate",
    "an unknown server value is not used");
}

console.log("Room network scenario tests passed");
