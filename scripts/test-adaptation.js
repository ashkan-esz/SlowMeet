const {
  normalizePacketCounter,
  normalizePacketLoss10,
  packetCounterDeltas,
  packetLossPercentFromDeltas,
  selectOwnLinkMeasurements,
  classifyParticipantQuality,
  classifyRemoteParticipantQuality,
  senderShareOfLossPct,
  reportedSenderLossPct,
  nextSilentRemoteBadge,
  stabilizeParticipantQuality,
  stabilizeConnectionLevel,
  chooseAdaptationLevel,
  createClimbBackoff,
  createVoiceCap,
  createPauseRecovery,
  uploadHasRoom,
  ladderLossPct,
  createFreezeMemory,
  createSkippedFrameWatch,
  createAnswerWait,
  uploadCollapsed,
  createOwnDelayMemory,
  createVoiceUplinkLoss,
  createVoiceOnlyHold,
  roundTripWithoutDownloadQueue,
  countLadderRecoverySamples,
  countLadderSteadySamples,
  steadyStreakClimbs,
  stepAdaptationLadder,
  shouldRecoverVideo,
  chooseCameraLayer,
  planCameraSimulcast,
  fitCameraSimulcastEncodings,
  applyServerDefaults,
  audioUploadQualityBitrates,
  isAudioUploadQuality,
  resolveAudioUploadBitrate,
  resolveCodecName,
  profileNameForQuality,
  isBelowBitrate,
  selectedCandidatePair,
  selectedCandidatePairRTT,
  selectedCandidatePairRTTSample,
  countCriticalSamples,
  sampleMinimumJitterBufferTarget,
  setVideoJitterBufferTarget,
  formatRTT,
  classifyNetworkSample,
  sendEstimateForVerdict,
  rttThresholds,
  createRTTBaseline,
  shouldPauseVideo,
  chooseParticipantLayout,
  videoStalled,
  nextDecodeProgress,
  remoteSendingExpected,
  isLinkUp,
  pruneStaleSamples,
  clearVideoJitterBufferTarget,
  tileReuseResetPlan
} = require("../web/js/adaptation-policy.js");

const transition = (level, poor, good) =>
  chooseAdaptationLevel(level, poor, good, 4);

let jitterBufferSample = sampleMinimumJitterBufferTarget(null, {
  id: "video-in-1", jitterBufferMinimumDelay: 0.1, jitterBufferEmittedCount: 10
});
if (jitterBufferSample.targetMs !== null) {
  throw new Error("the first jitter-buffer sample must establish a counter baseline");
}
jitterBufferSample = sampleMinimumJitterBufferTarget(jitterBufferSample.state, {
  id: "video-in-1", jitterBufferMinimumDelay: 0.2, jitterBufferEmittedCount: 20
});
if (jitterBufferSample.targetMs !== 10) {
  throw new Error("minimum jitter-buffer delay should use the latest emitted-frame interval");
}
jitterBufferSample = sampleMinimumJitterBufferTarget(jitterBufferSample.state, {
  id: "video-in-1", jitterBufferMinimumDelay: 0.25, jitterBufferEmittedCount: 30
});
if (jitterBufferSample.targetMs !== 8) {
  throw new Error("minimum jitter-buffer targets should use a three-sample median");
}
const resetJitterBufferSample = sampleMinimumJitterBufferTarget(jitterBufferSample.state, {
  id: "video-in-1", jitterBufferMinimumDelay: 0.01, jitterBufferEmittedCount: 1
});
if (resetJitterBufferSample.targetMs !== null || resetJitterBufferSample.state.recent.length !== 0) {
  throw new Error("a jitter-buffer counter reset must clear its sample history");
}
if (sampleMinimumJitterBufferTarget(jitterBufferSample.state, {}).targetMs !== null) {
  throw new Error("missing jitter-buffer stats must not produce a target");
}
{
  // The window holds the last three delay samples; the target is their median.
  // Samples are derived from minimum-delay deltas over emitted-frame deltas
  // (10 frames per step, so 0.03 s = 3 ms, 0.12 s = 12 ms).
  const assert = require("node:assert/strict");
  const jitterStat = (minimumDelay, emittedCount) => ({
    id: "video-in-2", jitterBufferMinimumDelay: minimumDelay, jitterBufferEmittedCount: emittedCount
  });
  let chain = sampleMinimumJitterBufferTarget(null, jitterStat(0.1, 10));
  chain = sampleMinimumJitterBufferTarget(chain.state, jitterStat(0.2, 20));
  chain = sampleMinimumJitterBufferTarget(chain.state, jitterStat(0.25, 30));
  chain = sampleMinimumJitterBufferTarget(chain.state, jitterStat(0.28, 40));
  assert.deepEqual(chain.state.recent.map(Math.round), [10, 5, 3], "the window holds the three newest samples");
  assert.equal(chain.targetMs, 5, "the median of [10, 5, 3] ms must be 5 ms");
  chain = sampleMinimumJitterBufferTarget(chain.state, jitterStat(0.40, 50));
  assert.deepEqual(chain.state.recent.map(Math.round), [5, 3, 12], "the oldest sample must slide out of the window");
  assert.equal(chain.targetMs, 5, "the median of [5, 3, 12] ms must be 5 ms");

  // Sampling is copy-on-write: the previous state is left untouched.
  const before = JSON.stringify(chain.state);
  const next = jitterStat(0.52, 60);
  const r1 = sampleMinimumJitterBufferTarget(chain.state, next);
  const r2 = sampleMinimumJitterBufferTarget(chain.state, next);
  assert.equal(JSON.stringify(chain.state), before, "sampling must not mutate the previous state");
  assert.deepStrictEqual(r1, r2);
  assert.notStrictEqual(r1.state, chain.state);
  assert.notStrictEqual(r1.state.recent, chain.state.recent);

  // No newly emitted frames: no new sample is added, so the previous target holds.
  const held = sampleMinimumJitterBufferTarget(chain.state, jitterStat(0.60, 50));
  assert.equal(held.targetMs, 5, "a stat with no newly emitted frames keeps the previous target");
  assert.deepEqual(held.state.recent, chain.state.recent, "no newly emitted frames adds no sample");

  // Seeded property check against a reference that sorts a copy of the last
  // three samples and applies the same clamp and rounding as the function.
  let seed = 12345;
  const nextRandom = () => {
    seed = (seed * 1664525 + 1013904223) >>> 0;
    return seed / 4294967296;
  };
  const randomInt = (low, high) => low + Math.floor(nextRandom() * (high - low + 1));
  const referenceTarget = (window) => {
    const sorted = [...window].sort((left, right) => left - right);
    const middle = Math.floor(sorted.length / 2);
    const median = sorted.length % 2 === 0
      ? (sorted[middle - 1] + sorted[middle]) / 2
      : sorted[middle];
    return Math.min(4000, Math.max(0, Math.round(median)));
  };
  for (let run = 0; run < 200; run += 1) {
    const steps = randomInt(1, 6);
    const baseline = sampleMinimumJitterBufferTarget(null, {
      id: "video-prop", jitterBufferMinimumDelay: 0, jitterBufferEmittedCount: 0
    });
    assert.equal(baseline.targetMs, null);
    let state = baseline.state;
    let previousEmitted = 0;
    let previousMinimum = 0;
    const samples = [];
    for (let step = 0; step < steps; step += 1) {
      const emittedDelta = randomInt(1, 20);
      const sampleMs = randomInt(1, 300);
      const nextEmitted = previousEmitted + emittedDelta;
      const nextMinimum = previousMinimum + sampleMs * emittedDelta / 1000;
      const result = sampleMinimumJitterBufferTarget(state, {
        id: "video-prop", jitterBufferMinimumDelay: nextMinimum, jitterBufferEmittedCount: nextEmitted
      });
      samples.push((nextMinimum - previousMinimum) / emittedDelta * 1000);
      assert.equal(result.targetMs, referenceTarget(samples.slice(-3)), `run ${run} step ${step}`);
      state = result.state;
      previousEmitted = nextEmitted;
      previousMinimum = nextMinimum;
    }
  }
}

let assignedJitterBufferTarget = null;
const jitterBufferReceiver = {
  get jitterBufferTarget() { return assignedJitterBufferTarget; },
  set jitterBufferTarget(value) { assignedJitterBufferTarget = value; }
};
if (!setVideoJitterBufferTarget(jitterBufferReceiver, 24.6) || assignedJitterBufferTarget !== 25 ||
    !setVideoJitterBufferTarget(jitterBufferReceiver, 5000) || assignedJitterBufferTarget !== 4000 ||
    setVideoJitterBufferTarget({}, 25) || setVideoJitterBufferTarget(jitterBufferReceiver, NaN)) {
  throw new Error("video jitter-buffer targets must be bounded and safely feature-detected");
}

if (normalizePacketCounter(-4) !== 0 || normalizePacketCounter(17) !== 17 ||
    normalizePacketCounter(Number.NaN) !== 0 || normalizePacketCounter(Number.POSITIVE_INFINITY) !== 0) {
  throw new Error("signed or invalid RTP counters must not reduce the network packet totals");
}
if (normalizePacketLoss10(null) !== -1 || normalizePacketLoss10(undefined) !== -1 ||
    normalizePacketLoss10(-0.1) !== -1 || normalizePacketLoss10(Number.NaN) !== -1 ||
    normalizePacketLoss10(0) !== 0 || normalizePacketLoss10(2.4) !== 24 ||
    normalizePacketLoss10(100) !== 1000 || normalizePacketLoss10(100.1) !== 1000) {
  throw new Error("network packet loss must be unavailable or a valid nonnegative protocol value");
}
if (packetLossPercentFromDeltas(0, 0) !== null ||
    packetLossPercentFromDeltas(2, 10) !== 16.7 ||
    packetLossPercentFromDeltas(0, 10) !== 0 ||
    packetLossPercentFromDeltas(-1, 10) !== null) {
  throw new Error("packet loss must reflect the current counter interval and ignore empty or invalid samples");
}
const packetDeltas = packetCounterDeltas(
  { lost: 40, received: 960 },
  { lost: 41, received: 1960 }
);
if (packetDeltas?.lost !== 1 || packetDeltas?.received !== 1000 ||
    packetLossPercentFromDeltas(packetDeltas.lost, packetDeltas.received) !== 0.1 ||
    classifyParticipantQuality({
      hasData: true,
      lostPackets: 40,
      receivedPackets: 960,
      totalPackets: 1000,
      packetLossPct: packetLossPercentFromDeltas(packetDeltas.lost, packetDeltas.received)
    }, 45) !== "good") {
  throw new Error("participant quality must use current RTP counter deltas, not cumulative packet loss");
}
if (packetCounterDeltas(undefined, { lost: 3, received: 10 }) !== null ||
    packetCounterDeltas({ lost: 5, received: 10 }, { lost: 0, received: 0 }) !== null ||
    packetCounterDeltas({ lost: 5, received: 10 }, { lost: 5, received: 10 })?.lost !== 0) {
  throw new Error("new or reset RTP counters must establish a baseline without fabricating packet loss");
}
// A newly subscribed stream may already have large lifetime counters. Only
// streams present in both samples can contribute to this interval's loss.
const previousCameraCounters = new Map([
  ["existing", { lost: 2, received: 1000 }],
  ["removed", { lost: 300, received: 700 }]
]);
const currentCameraCounters = new Map([
  ["existing", { lost: 2, received: 1100 }],
  ["new", { lost: 500, received: 500 }]
]);
const cameraDeltas = [...currentCameraCounters].map(([id, counters]) =>
  packetCounterDeltas(previousCameraCounters.get(id), counters)).filter(Boolean);
const cameraLoss = packetLossPercentFromDeltas(
  cameraDeltas.reduce((sum, delta) => sum + delta.lost, 0),
  cameraDeltas.reduce((sum, delta) => sum + delta.received, 0)
);
if (cameraLoss !== 0 || chooseCameraLayer("high", 1, 0, cameraLoss, null).layer !== "high") {
  throw new Error("joining and leaving camera tracks must not fabricate a loss-driven layer downgrade");
}
if (classifyParticipantQuality({ hasData: true, packetLossPct: 2 }, 45) !== "degraded" ||
    classifyParticipantQuality({ hasData: true, packetLossPct: 5.1 }, 45) !== "poor" ||
    classifyParticipantQuality({ hasData: true, packetLossPct: null }, 151) !== "degraded") {
  throw new Error("participant quality must preserve existing interval-loss and RTT thresholds");
}

let participantQuality = stabilizeParticipantQuality("unknown", "good");
if (participantQuality.quality !== "unknown" || participantQuality.goodSamples !== 1) {
  throw new Error("participant quality must wait for five healthy samples before showing good");
}
participantQuality = stabilizeParticipantQuality(participantQuality.quality, "poor", participantQuality.poorSamples, participantQuality.goodSamples);
if (participantQuality.quality !== "unknown" || participantQuality.poorSamples !== 1) {
  throw new Error("one poor sample must not mark participant tiles unstable");
}
participantQuality = stabilizeParticipantQuality(participantQuality.quality, "good", participantQuality.poorSamples, participantQuality.goodSamples);
if (participantQuality.quality !== "unknown" || participantQuality.poorSamples !== 0) {
  throw new Error("a healthy sample must reset a pending poor streak");
}
const stepQuality = (state, candidate) => stabilizeParticipantQuality(
  state.quality, candidate, state.poorSamples, state.goodSamples, state.severeSamples
);
participantQuality = stepQuality(participantQuality, "poor");
participantQuality = stepQuality(participantQuality, "poor");
if (participantQuality.quality !== "unknown") {
  throw new Error("a two-second poor burst must not mark participant tiles unstable");
}
participantQuality = stepQuality(participantQuality, "good");
participantQuality = stepQuality(participantQuality, "degraded");
participantQuality = stepQuality(participantQuality, "degraded");
if (participantQuality.quality !== "unknown") {
  throw new Error("two degraded samples must not mark participant tiles degraded");
}
participantQuality = stepQuality(participantQuality, "degraded");
if (participantQuality.quality !== "degraded") {
  throw new Error("three consecutive degraded samples should mark participant tiles degraded");
}
participantQuality = stepQuality(participantQuality, "poor");
participantQuality = stepQuality(participantQuality, "poor");
if (participantQuality.quality !== "degraded") {
  throw new Error("a degraded tile must not turn poor before three poor samples in a row");
}
participantQuality = stepQuality(participantQuality, "poor");
if (participantQuality.quality !== "poor") {
  throw new Error("three consecutive poor samples should mark participant tiles poor");
}
for (let sample = 0; sample < 4; sample += 1) {
  participantQuality = stepQuality(participantQuality, "good");
}
if (participantQuality.quality !== "poor") {
  throw new Error("participant warnings should remain until five healthy samples arrive");
}
participantQuality = stepQuality(participantQuality, "good");
if (participantQuality.quality !== "good") {
  throw new Error("five consecutive healthy samples should clear participant warnings");
}

// A flapping link: degraded and poor samples count toward one warning
// streak that shows the milder level, a short clean blip must not clear the
// warning early, and the five-healthy-sample rule still governs clearance
// across flapping windows.
let flapQuality = stabilizeParticipantQuality("good", "poor");
flapQuality = stepQuality(flapQuality, "degraded");
if (flapQuality.quality !== "good") {
  throw new Error("two mixed warning samples must not mark a tile");
}
flapQuality = stepQuality(flapQuality, "poor");
if (flapQuality.quality !== "degraded") {
  throw new Error("mixed degraded and poor samples should count toward one degraded warning streak");
}
flapQuality = stepQuality(flapQuality, "good");
flapQuality = stepQuality(flapQuality, "good");
if (flapQuality.quality !== "degraded") {
  throw new Error("a clean blip inside a flapping link must not clear the warning early");
}
for (let sample = 0; sample < 3; sample += 1) {
  flapQuality = stepQuality(flapQuality, "good");
}
if (flapQuality.quality !== "good") {
  throw new Error("warning clearance still requires five consecutive healthy samples across flapping windows");
}

// The measured connection chip: one sample a second, yellow or red only
// after three unhealthy samples in a row, back to green after two healthy.
const stepChip = (state, candidate) => stabilizeConnectionLevel(state.level, candidate, state);
let chip = { level: "good" };
chip = stepChip(chip, "poor");
chip = stepChip(chip, "poor");
if (chip.level !== "good") {
  throw new Error("a two-second poor burst must not turn the connection chip red");
}
chip = stepChip(chip, "good");
chip = stepChip(chip, "poor");
chip = stepChip(chip, "fair");
chip = stepChip(chip, "poor");
if (chip.level !== "fair") {
  throw new Error("a mixed three-sample warning streak should show fair, not poor");
}
chip = stepChip(chip, "poor");
chip = stepChip(chip, "poor");
if (chip.level !== "poor") {
  throw new Error("three poor samples in a row should turn the connection chip red");
}
chip = stepChip(chip, "fair");
if (chip.level !== "fair") {
  throw new Error("a red chip should ease to fair on a fair sample in a warning streak");
}
chip = stepChip(chip, "good");
if (chip.level !== "fair") {
  throw new Error("one healthy sample must not clear the connection chip");
}
chip = stepChip(chip, "good");
if (chip.level !== "good") {
  throw new Error("two healthy samples should clear the connection chip");
}
chip = stepChip({ level: "" }, "fair");
chip = stepChip(chip, "fair");
chip = stepChip(chip, "fair");
if (chip.level !== "fair") {
  throw new Error("a chip with no measured level should take fair after three samples");
}

// B12: Chrome keeps only the lowest simulcast encodings a capture size allows
// (one below 480x270, two below 960x540). The plan must match that cap and
// put the top active layer at the full capture size, so a 240p camera is one
// full-size layer, not a 90x60 quarter-scale one.
const simulcastPlanCases = [
  { size: [360, 240], count: 1, scales: [1, 1, 1], active: [true, false, false], shares: [1, 0, 0] },
  { size: [426, 240], count: 1, scales: [1, 1, 1], active: [true, false, false], shares: [1, 0, 0] },
  { size: [640, 360], count: 2, scales: [2, 1, 1], active: [true, true, false], shares: [0.3, 0.7, 0] },
  { size: [854, 480], count: 2, scales: [2, 1, 1], active: [true, true, false], shares: [0.3, 0.7, 0] },
  { size: [1280, 720], count: 3, scales: [4, 2, 1], active: [true, true, true], shares: [0.15, 0.3, 0.55] },
  { size: [undefined, undefined], count: 1, scales: [1, 1, 1], active: [true, false, false], shares: [1, 0, 0] }
];
for (const { size, ...expected } of simulcastPlanCases) {
  require("node:assert").deepStrictEqual(planCameraSimulcast(...size), expected, `simulcast plan for ${size.join("x")}`);
}

// B12 again: the profile pass fitted a 360x240 capture (one layer, the whole
// 400 kbit/s on low at full size) and the capture then ran at 640x360. The
// reconcile after the next negotiation, or a resume, wrote only `active`
// from the new two-layer plan, so medium came on at full size with the 0.15
// fallback share: low:true:1:400000, medium:true:1:60000, high:false. Every
// writer now fits active, scale and bitrate from one plan.
{
  const { deepStrictEqual, strictEqual } = require("node:assert");
  const describe = (encodings) => encodings.map((encoding) =>
    `${encoding.rid}:${encoding.active}:${encoding.scaleResolutionDownBy}:${encoding.maxBitrate}:${encoding.maxFramerate}`);
  const oneLayer = () => [
    { rid: "low", active: true, scaleResolutionDownBy: 1, maxBitrate: 400000, maxFramerate: 15 },
    { rid: "medium", active: false, scaleResolutionDownBy: 1, maxBitrate: 60000, maxFramerate: 15 },
    { rid: "high", active: false, scaleResolutionDownBy: 1, maxBitrate: 60000, maxFramerate: 15 }
  ];
  const fit = { bitrate: 400000, fps: 15, width: 360, height: 240 };
  let encodings = oneLayer();
  strictEqual(fitCameraSimulcastEncodings(encodings, { ...fit, width: 640, height: 360, sending: true, fallback: fit }), true);
  deepStrictEqual(describe(encodings), ["low:true:2:120000:15", "medium:true:1:280000:15", "high:false:1:60000:15"],
    "a refit at 640x360 must scale and budget the layers it switches on");
  strictEqual(fitCameraSimulcastEncodings(encodings, { ...fit, width: 640, height: 360, sending: true }), false,
    "an encoding set that already fits must not be rewritten");
  encodings = oneLayer();
  fitCameraSimulcastEncodings(encodings, { ...fit, width: 640, height: 360, sending: false });
  deepStrictEqual(describe(encodings), ["low:false:2:120000:15", "medium:false:1:280000:15", "high:false:1:60000:15"],
    "a paused camera keeps every layer off");
  encodings = oneLayer();
  fitCameraSimulcastEncodings(encodings, { bitrate: 650000, fps: 24, sending: true, fallback: { width: 854, height: 480 } });
  deepStrictEqual(describe(encodings), ["low:true:2:195000:24", "medium:true:1:455000:24", "high:false:1:97500:24"],
    "a capture with no known size keeps the size of the last fit");
}

{
  // The layer choice reads the SFU's measurement of this download when it is
  // recent: the SFU's resends hide the loss from the browser's own camera
  // stats (P3 on the narrow downlink saw 6.3 % from the SFU and at most 3.2 %
  // in its camera stats, and never stepped down).
  const { deepStrictEqual } = require("node:assert");
  const { cameraLayerLossPct } = require("../web/js/adaptation-policy.js");
  if (typeof cameraLayerLossPct !== "function") throw new Error("cameraLayerLossPct is missing");
  deepStrictEqual(cameraLayerLossPct({ source: "server", lossPct: 6.3 }, 0), 6.3,
    "the server's download loss must drive the layer when the camera stats show none");
  deepStrictEqual(cameraLayerLossPct({ source: "server", lossPct: 1 }, 7), 7,
    "camera loss above the server's figure still counts");
  deepStrictEqual(cameraLayerLossPct({ source: "estimate", lossPct: 6 }, 2), 2,
    "without the server's measurement the camera's own loss decides, as before");
  deepStrictEqual(cameraLayerLossPct({ source: "server", lossPct: null }, null), null,
    "no measurement at all stays unmeasured");

}

let layerState = { layer: "high", poorSamples: 0, goodSamples: 0 };
layerState = chooseCameraLayer(layerState.layer, layerState.poorSamples, layerState.goodSamples, 5, null);
if (layerState.layer !== "high" || layerState.poorSamples !== 1) {
  throw new Error("a single poor camera sample must not change the selected layer");
}
layerState = chooseCameraLayer(layerState.layer, layerState.poorSamples, layerState.goodSamples, 5, null);
if (layerState.layer !== "medium" || layerState.poorSamples !== 0) {
  throw new Error("two consecutive poor camera samples should lower one layer");
}
layerState = chooseCameraLayer(layerState.layer, layerState.poorSamples, layerState.goodSamples, 2, null);
if (layerState.layer !== "medium" || layerState.poorSamples !== 0) {
  throw new Error("intermediate camera measurements should hold the layer and reset the streak");
}
layerState = chooseCameraLayer(layerState.layer, layerState.poorSamples, layerState.goodSamples, null, null);
if (layerState.layer !== "medium" || layerState.goodSamples !== 0) {
  throw new Error("missing camera measurements should hold the layer");
}
for (let sample = 0; sample < 5; sample += 1) {
  layerState = chooseCameraLayer(layerState.layer, layerState.poorSamples, layerState.goodSamples, 0.5, null);
}
if (layerState.layer !== "high") {
  throw new Error("five consecutive healthy camera samples should raise one layer");
}

if (transition(2, 2, 0).level !== 1) throw new Error("poor network should downgrade normal to slow");
if (transition(1, 2, 0).level !== 0) throw new Error("poor network should downgrade slow to very-slow");
if (transition(0, 2, 0).level !== 0) throw new Error("downgrade should stop at very-slow");
if (transition(0, 0, 5).level !== 1) throw new Error("good network should upgrade very-slow to slow");
if (transition(1, 0, 5).level !== 2) throw new Error("good network should upgrade slow to normal");
if (transition(2, 0, 5).level !== 3) throw new Error("good network should upgrade normal to high");
if (transition(3, 0, 5).level !== 3) throw new Error("automatic upgrade should stop at high");
if (transition(2, 1, 0).level !== 2) throw new Error("downgrade requires two samples");
if (transition(0, 0, 4).level !== 0) throw new Error("upgrade requires five samples");
if (!shouldRecoverVideo(5, true) || shouldRecoverVideo(4, true) || shouldRecoverVideo(5, false)) {
  throw new Error("video recovery requires five consecutive good samples");
}

// The Auto ladder of four levels, stepped tick by tick through the app's real
// decision with one climb backoff kept for the run, as the app keeps it.
function ladderFor(climbBackoff) {
  return (state, sample) => stepAdaptationLadder(state, sample, { profileCount: 4, climbBackoff });
}

// viewers_overloaded: every viewer of this participant's video is on an
// overloaded download. On an otherwise healthy link it steps the ladder down
// two samples a level, holds the climb while it lasts, and climbs again once
// it ends; a stale round trip does not hide it.
{
  const assert = require("node:assert/strict");
  const step = ladderFor(createClimbBackoff());
  const healthy = { poor: false, transportHealthy: true, sendPathPoor: false, uplinkLossPct: 0 };
  let state = { level: 3, poorSamples: 0, goodSamples: 0 };
  const levels = [];
  for (let tick = 0; tick < 6; tick += 1) {
    state = step(state, { ...healthy, viewersOverloaded: true });
    levels.push(state.level);
  }
  assert.deepEqual(levels, [3, 2, 2, 1, 1, 0], "viewers_overloaded steps the ladder down two samples a level");
  for (let tick = 0; tick < 10; tick += 1) state = step(state, { ...healthy, viewersOverloaded: true });
  assert.equal(state.level, 0, "no climb while the viewers stay overloaded");
  assert.equal(state.goodSamples, 0);
  const stale = step({ level: 2, poorSamples: 1, goodSamples: 0 },
    { ...healthy, poor: true, poorOnRTTAlone: true, rttFresh: false, viewersOverloaded: true });
  assert.equal(stale.level, 1, "a stale round trip does not hide viewers_overloaded");
  let climbed = state;
  for (let tick = 0; tick < 5; tick += 1) climbed = step(climbed, healthy);
  assert.ok(climbed.level >= 1, "the ladder climbs again once the viewers recover");
}

// A viewer's download carries level 1 and not level 2. The ladder must not
// walk into it every half minute: each failure makes the next try wait
// longer, also when level 1 held in between.
{
  const assert = require("node:assert/strict");
  const healthy = { poor: false, transportHealthy: true, sendPathPoor: false, uplinkLossPct: 0 };
  const run = (ticks, sampleAt) => {
    const step = ladderFor(createClimbBackoff());
    let state = { level: 1, poorSamples: 0, goodSamples: 0 };
    let above = 0;
    const tries = [];
    for (let tick = 0; tick < ticks; tick += 1) {
      const next = step(state, sampleAt(tick, above));
      if (next.level === 2 && state.level === 1) tries.push(tick);
      state = next;
      above = state.level >= 2 ? above + 1 : 0;
    }
    return { tries, level: state.level };
  };
  // The queue takes 6 s to build up at the level that does not fit.
  const { tries } = run(600, (tick, above) => ({ ...healthy, viewersOverloaded: above >= 6 }));
  const gaps = tries.slice(1).map((tick, index) => tick - tries[index]);
  assert.ok(gaps.every((gap, index) => index === 0 || gap >= gaps[index - 1]), `tries must not come closer together: ${gaps}`);
  assert.ok(tries.length <= 8, `at most eight tries in ten minutes, got ${tries.length}`);
  // Once the download has room the level is reached and kept.
  const healed = run(600, (tick, above) => ({ ...healthy, viewersOverloaded: tick < 200 && above >= 6 }));
  assert.equal(healed.level, 3);
  // A step-down without a full link leaves no wait for the level.
  const backoff = createClimbBackoff();
  backoff.noteClimb(2);
  backoff.noteStepDown(true, false);
  for (let tick = 0; tick < 40; tick += 1) backoff.tick();
  backoff.noteClimb(1);
  for (let tick = 0; tick < 40; tick += 1) backoff.tick();
  assert.equal(backoff.threshold(2), 5);
  // Holding a lower level keeps the wait of a higher one; holding it clears it.
  backoff.noteClimb(2);
  backoff.noteStepDown(true, true);
  backoff.noteClimb(1);
  for (let tick = 0; tick < 40; tick += 1) backoff.tick();
  assert.equal(backoff.threshold(2), 20);
  assert.equal(backoff.threshold(1), 5);
  backoff.noteClimb(2);
  for (let tick = 0; tick < 40; tick += 1) backoff.tick();
  assert.equal(backoff.threshold(2), 5);
}

// A sender held to little keeps the estimate low by itself.
{
  const assert = require("node:assert/strict");
  assert.equal(sendEstimateForVerdict(167, 10, false, 32), undefined, "a still screen: the estimate says nothing");
  assert.equal(sendEstimateForVerdict(97, 10, false, 83), 97, "a full link: the estimate is about what is sent");
  assert.equal(sendEstimateForVerdict(180, 10, false, 110), undefined, "a camera at the lowest level");
  assert.equal(sendEstimateForVerdict(167, 10, false, null), 167, "what is sent not known: the estimate counts");
  assert.equal(sendEstimateForVerdict(167, 0, true, 32), 167, "so does an automatic pause");
}

// Loss of the download does not count for what is sent while the upload has room.
{
  const assert = require("node:assert/strict");
  assert.equal(ladderLossPct(2.6, true, 400), 0);
  assert.equal(ladderLossPct(9.1, true, 220), 0);
  assert.equal(ladderLossPct(12, true, 400), 12, "loss past the critical bar always counts");
  assert.equal(ladderLossPct(2.6, false, 400), 2.6, "a full link");
  assert.equal(ladderLossPct(2.6, true, 90), 2.6, "voice alone on a thin link");
  assert.equal(ladderLossPct(2.6, true, null), 2.6, "a browser without an estimate");
}

// After a link froze the quality goes back to what it was before.
{
  const assert = require("node:assert/strict");
  const start = () => ({ memory: createFreezeMemory(), at: 0, received: 0 });
  const run = (state, seconds, packets, extra = {}) => {
    const results = [];
    for (let i = 0; i < seconds; i += 1) {
      state.at += 1000; state.received += packets;
      results.push(state.memory.tick({ id: "a", received: state.received, level: 0, paused: true, rttMs: 220, rttFresh: true,
        rttLimitMs: 520, estimateKbps: 450, ...extra }, state.at));
    }
    return results;
  };
  const well = { level: 3, paused: false };
  const nothing = (results) => results.every((result) => result === null);
  let state = start();
  assert.ok(nothing(run(state, 10, 50, well)));
  assert.ok(nothing(run(state, 9, 0)), "nothing during the freeze");
  assert.deepEqual(run(state, 3, 50), [well, null, null], "back at once, and only once");

  state = start();
  run(state, 10, 50, well);
  assert.ok(nothing(run(state, 2, 0)) && nothing(run(state, 20, 50)), "a short stall is no freeze");

  state = start();
  run(state, 10, 50, well);
  assert.ok(nothing(run(state, 30, 2)), "a full link still delivers a little");

  state = start();
  run(state, 10, 50, well);
  run(state, 9, 0);
  assert.ok(nothing(run(state, 4, 50, { rttFresh: false })), "the old round trip says nothing");
  assert.ok(nothing(run(state, 4, 50, { rttMs: 1500 })), "still delayed");
  assert.ok(nothing(run(state, 4, 50, { estimateKbps: 90 })), "a poor estimate");
  assert.deepEqual(run(state, 1, 50, { estimateKbps: null }), [well], "a browser without an estimate");

  state = start();
  run(state, 10, 50, well);
  run(state, 9, 0);
  assert.ok(nothing(run(state, 17, 50, { rttMs: 1500 })) && nothing(run(state, 10, 50)), "a link that stays bad climbs as usual");

  state = start();
  run(state, 10, 50, well);
  run(state, 9, 0);
  run(state, 1, 50, { rttFresh: false });
  run(state, 9, 0);
  assert.deepEqual(run(state, 1, 50), [well], "two freezes in a row: still the level before the first");
  assert.ok(nothing([state.memory.tick({}, 0)]), "a browser without the counters");
}

// A camera encoder left skipping every second frame after a stall.
{
  const assert = require("node:assert/strict");
  const run = (watch, state, seconds, { source = 15, encoded = 7.5, maxFps = 15, hasRoom = true } = {}) => {
    const refreshes = [];
    for (let i = 0; i < seconds; i += 1) {
      state.at += 1000; state.source += source; state.encoded += encoded;
      if (watch.tick({ sourceFrames: state.source, encodedFrames: state.encoded, maxFps, hasRoom }, state.at)) refreshes.push(state.at / 1000);
    }
    return refreshes;
  };
  const start = () => ({ at: 0, source: 0, encoded: 0 });
  assert.deepEqual(run(createSkippedFrameWatch(), start(), 60, { encoded: 15 }), [], "every frame encoded");
  assert.deepEqual(run(createSkippedFrameWatch(), start(), 60, { hasRoom: false }), [], "a full link may skip frames");
  assert.deepEqual(run(createSkippedFrameWatch(), start(), 60, { source: 24, encoded: 10, maxFps: 10 }), [], "the profile's own lower rate");
  assert.deepEqual(run(createSkippedFrameWatch(), start(), 60, { encoded: 0 }), [], "a stopped encoder is another fault");
  assert.deepEqual(run(createSkippedFrameWatch(), start(), 200), [4, 14, 34, 74, 154], "a refresh that does not hold waits longer");
  const watch = createSkippedFrameWatch();
  const state = start();
  assert.deepEqual(run(watch, state, 5), [4]);
  assert.deepEqual(run(watch, state, 60, { encoded: 15 }), []);
  assert.deepEqual(run(watch, state, 14), [68, 78], "one that held restores the first wait");
  assert.equal(createSkippedFrameWatch().tick({}, 0), false, "a browser without the counters");
}

// A connection check left unanswered on a collapsed upload pauses the camera
// without waiting for the late answer.
{
  const assert = require("node:assert/strict");
  const wait = createAnswerWait();
  const tick = (id, requests, responses, nowMs) => wait.tick({ id, requests, responses }, nowMs);
  assert.equal(tick("a", 10, 9, 0), 0, "the first sample only sets a baseline");
  assert.equal(tick("a", 10, 9, 1000), 0, "no new check, nothing waits");
  assert.equal(tick("a", 11, 9, 2000), 0, "a new check starts the wait");
  assert.equal(tick("a", 11, 9, 3000), 1000);
  assert.equal(tick("a", 12, 9, 4000), 2000, "a further check does not restart it");
  assert.equal(tick("a", 12, 10, 5000), 0, "an answer ends it");
  assert.equal(tick("a", 13, 10, 6000), 0);
  assert.equal(tick("b", 5, 1, 9000), 0, "another pair starts afresh");
  assert.equal(tick("b", 6, 1, 10000), 0);
  assert.equal(tick("b", undefined, undefined, 13000), 0, "a browser without the counters never waits");
  assert.equal(tick("b", 7, 1, 14000), 0);

  const video = { encodedVideoFrames: 10 };
  assert.equal(uploadCollapsed({ ...video, answerWaitMs: 2000, estimateKbps: 97 }), true);
  assert.equal(uploadCollapsed({ ...video, answerWaitMs: 2000, estimateKbps: 0 }), true, "Chromium reports 0 on an overloaded path");
  assert.equal(uploadCollapsed({ ...video, answerWaitMs: 1000, estimateKbps: 97 }), false, "a stall of a mobile link");
  assert.equal(uploadCollapsed({ ...video, answerWaitMs: 5000, estimateKbps: 486 }), false, "a link cut off, not full");
  assert.equal(uploadCollapsed({ ...video, answerWaitMs: 5000, estimateKbps: null }), false, "no estimate, as in Firefox");
  assert.equal(uploadCollapsed({ encodedVideoFrames: 0, answerWaitMs: 5000, estimateKbps: 97 }), false, "no video to pause");
  assert.equal(uploadCollapsed(), false);
}

// Delay without loss steps nothing down while the upload has room: a mobile
// link that holds packets back and delivers them together.
{
  const assert = require("node:assert/strict");
  assert.equal(uploadHasRoom({ estimateKbps: 486, sentKbps: 230 }), true);
  assert.equal(uploadHasRoom({ estimateKbps: 250, sentKbps: 230 }), false, "a full link's estimate is about what is sent");
  assert.equal(uploadHasRoom({ estimateKbps: 60, sentKbps: 20, videoStalled: true }), false, "a collapsed estimate with the encoder stopped");
  assert.equal(uploadHasRoom({ estimateKbps: 120, sentKbps: 58 }), true, "voice alone: a low estimate says nothing");
  assert.equal(uploadHasRoom({ estimateKbps: 0, sentKbps: 230 }), false, "no estimate yet");
  assert.equal(uploadHasRoom({ estimateKbps: 486, sentKbps: 0 }), false);
  const run = (network, extra, ticks = 40) => {
    const condition = classifyNetworkSample({ rttBaselineMs: 200, ...network });
    let state = { level: 3, poorSamples: 0, goodSamples: 0, steady: null };
    const climbBackoff = createClimbBackoff();
    for (let tick = 0; tick < ticks; tick += 1) {
      state = stepAdaptationLadder(state, { ...condition, rttFresh: true, uploadHasRoom: true, ...extra }, { profileCount: 4, climbBackoff });
    }
    return state.level;
  };
  const memory = createOwnDelayMemory();
  assert.equal(memory.tick(true), false, "a calm path: jitter is the others'");
  assert.equal(memory.tick(false), true);
  for (let i = 0; i < 14; i += 1) assert.equal(memory.tick(true), true);
  assert.equal(memory.tick(true), false, "calm for 15 samples");
  const stalls = { rttMs: 900, jitterMs: 90, packetLoss: 0, availableOutgoingKbps: 486 };
  assert.equal(classifyNetworkSample({ rttBaselineMs: 200, ...stalls }).poor, true);
  assert.equal(run(stalls), 3, "delay alone, with room");
  assert.equal(run(stalls, { uploadHasRoom: false }), 0, "delay on a full link");
  assert.equal(run({ ...stalls, packetLoss: 8 }), 0, "loss besides the delay");
  assert.equal(run({ ...stalls, availableOutgoingKbps: 150 }), 0, "a low estimate");
  assert.equal(run(stalls, { viewersOverloaded: true }), 0, "every viewer overloaded");
  assert.equal(run(stalls, { uplinkLossPct: 9, estimateKbps: 300, sentKbps: 230 }), 0, "upload loss on a full link");
}

// A paused camera comes back on a link that always loses a little.
{
  const assert = require("node:assert/strict");
  const lossy = classifyNetworkSample({ rttMs: 220, rttBaselineMs: 200, packetLoss: 3, jitterMs: 20 });
  assert.equal(lossy.transportSteady, false);
  assert.equal(lossy.transportUsable, true);
  const bad = classifyNetworkSample({ rttMs: 220, rttBaselineMs: 200, packetLoss: 9, jitterMs: 20 });
  assert.equal(bad.transportUsable, false);
  const recovery = createPauseRecovery();
  const samplesToResume = (sample) => {
    for (let count = 1; count <= 300; count += 1) if (recovery.tick(true, sample)) return count;
    return Infinity;
  };
  for (let i = 0; i < 50; i += 1) assert.equal(recovery.tick(false, lossy), false);
  assert.equal(samplesToResume(bad), Infinity);
  assert.equal(samplesToResume(lossy), 15);
  for (let i = 0; i < 10; i += 1) recovery.tick(false, lossy);
  assert.equal(samplesToResume(lossy), 30, "paused again soon after: twice the wait");
  for (let i = 0; i < 40; i += 1) recovery.tick(false, lossy);
  assert.equal(samplesToResume(lossy), 15, "a resume that held restores it");
}

// The download's own queue is not the upload's.
{
  const assert = require("node:assert/strict");
  assert.equal(roundTripWithoutDownloadQueue(800, { queueMs: 550 }), 250);
  assert.equal(roundTripWithoutDownloadQueue(800, { queueMs: 0 }), 800);
  assert.equal(roundTripWithoutDownloadQueue(800, { source: "estimate" }), 800);
  assert.equal(roundTripWithoutDownloadQueue(200, { queueMs: 500 }), 0);
  assert.equal(roundTripWithoutDownloadQueue(null, { queueMs: 500 }), null);
}

// A voice-only call on a slow upload stays at 48 kbps; one disturbance on a
// link that carries the full voice does not hold it there.
{
  const assert = require("node:assert/strict");
  const run = (hold, count, estimateKbps, profileBitrate, options = {}) => {
    for (let i = 0; i < count; i += 1) {
      hold.tick({ voiceOnly: true, estimateKbps, profileBitrate, sentKbps: profileBitrate / 1000, calm: true, ...options });
    }
    return hold.cap();
  };
  const slow = createVoiceOnlyHold();
  assert.equal(run(slow, 5, 303, 48000), null, "the browser's starting value: nothing known");
  assert.equal(run(slow, 5, 0, 48000), null, "no estimate yet");
  assert.equal(run(slow, 1, 115, 48000), 48000);
  assert.equal(run(slow, 5, 0, 96000), 48000);
  assert.equal(run(slow, 100, 115, 96000, { sentKbps: 48 }), 48000, "the climb back to the top level keeps the hold");
  assert.equal(run(slow, 5, 230, 96000, { sentKbps: 48 }), 48000, "no flapping between the two bars");
  assert.equal(run(slow, 1, 300, 96000), null);

  const fast = createVoiceOnlyHold();
  run(fast, 12, 303, 96000);
  assert.equal(run(fast, 40, 115, 96000), null, "a starved estimate at the top level");
  assert.equal(run(fast, 6, 115, 48000, { calm: false }), null, "the ladder dips for a moment");
  assert.equal(run(fast, 4, 115, 96000, { calm: false }), null);
  assert.equal(run(fast, 1, 115, 48000), 48000, "down again before it proved itself: the link did become slow");
  const held = createVoiceOnlyHold();
  run(held, 12, 303, 96000);
  run(held, 6, 115, 48000);
  run(held, 12, 115, 96000);
  assert.equal(run(held, 6, 115, 48000), null, "proven again, excused again");

  const muted = createVoiceOnlyHold();
  run(muted, 60, 303, 96000, { sentKbps: 2 });
  assert.equal(run(muted, 1, 115, 48000), 48000, "a muted microphone proves nothing");
  const video = createVoiceOnlyHold();
  assert.equal(run(video, 5, 100, 48000, { voiceOnly: false }), null, "with video the profile decides");
}

// The microphone's upload loss, from pairs of the server's reports.
{
  const assert = require("node:assert/strict");
  const sample = createVoiceUplinkLoss();
  const at = (seconds, sent, lost, { reportAge = 0, id = "out" } = {}) => sample([
    { type: "outbound-rtp", kind: "video", id: "cam", packetsSent: 9, timestamp: seconds * 1000 },
    { type: "outbound-rtp", kind: "audio", id, ssrc: 1, packetsSent: sent, timestamp: seconds * 1000 },
    { type: "remote-inbound-rtp", localId: id, packetsLost: lost, timestamp: (seconds - reportAge) * 1000 }
  ]);
  assert.equal(at(1, 100, 0), null, "one report is no difference");
  assert.equal(at(3, 200, 10), 10);
  assert.equal(at(4, 250, 10, { reportAge: 1 }), 10, "no new report: the last answer stands");
  assert.equal(at(6, 300, 10), 0);
  assert.equal(at(30, 310, 10, { reportAge: 20 }), null, "an old report (a muted microphone) says nothing");
  assert.equal(at(31, 400, 90, { id: "new" }), null, "a new stream starts over");
  assert.equal(sample([]), null);
}

// The voice cap for an overloaded listener.
{
  const assert = require("node:assert/strict");
  const ticks = (cap, count, overloaded, bitrate = 96000) => {
    for (let i = 0; i < count; i += 1) cap.tick(overloaded, bitrate);
    return cap.cap();
  };
  const cap = createVoiceCap();
  assert.equal(ticks(cap, 20, false), null, "no listener overloaded, no cap");
  assert.equal(ticks(cap, 1, true), null, "one sample is not enough");
  assert.equal(ticks(cap, 1, true), 48000);
  assert.equal(ticks(cap, 3, true), 48000, "the queue gets time to drain");
  assert.equal(ticks(cap, 1, true), 32000);
  assert.equal(ticks(cap, 4, true), 24000);
  assert.equal(ticks(cap, 60, true), 24000, "24 kbps is the floor: below it Opus sends no FEC");
  assert.equal(ticks(cap, 29, false), 24000);
  assert.equal(ticks(cap, 1, false), 32000, "30 calm seconds raise it one step");
  assert.equal(ticks(cap, 2, true), 24000, "which fails");
  assert.equal(ticks(cap, 59, false), 24000);
  assert.equal(ticks(cap, 1, false), 32000, "so the next try waits twice as long");
  assert.equal(ticks(cap, 31, false), 48000, "a held step, and the wait is short again");
  assert.equal(ticks(cap, 119, false), 48000, "lifting the cap takes two calm minutes");
  assert.equal(ticks(cap, 1, false), null);
  assert.equal(ticks(cap, 2, true), 48000, "the full bitrate overloads the listener again");
  assert.equal(ticks(cap, 239, false), 48000);
  assert.equal(ticks(cap, 1, false), null, "so the next try waits four");
  // Listeners that carried the full voice before: a passing spell.
  const passing = createVoiceCap();
  ticks(passing, 30, false);
  assert.equal(ticks(passing, 30, true), 24000);
  assert.equal(ticks(passing, 9, false), 24000);
  assert.equal(ticks(passing, 1, false), 32000, "ten calm seconds are enough after a passing spell");
  assert.equal(ticks(passing, 10, false), 48000);
  assert.equal(ticks(passing, 39, false), 48000);
  assert.equal(ticks(passing, 1, false), null, "the full voice is back after a minute");
  ticks(passing, 1, false);
  assert.equal(ticks(passing, 2, true), 48000, "the full bitrate fails: the link did change");
  assert.equal(ticks(passing, 239, false), 48000, "so the usual, doubled wait applies");
  assert.equal(ticks(passing, 1, false), null);
  const unproven = createVoiceCap();
  ticks(unproven, 29, false);
  ticks(unproven, 30, true);
  assert.equal(ticks(unproven, 29, false), 24000, "a listener that never carried it long gets the usual wait");
  assert.equal(ticks(unproven, 1, false), 32000);
  assert.equal(ticks(createVoiceCap(), 2, true, 32000), 24000, "a step that would change nothing is skipped");
  assert.equal(ticks(createVoiceCap(), 2, true, 24000), 24000, "never under the floor");
}

// Climb backoff: the threshold doubles after each climb that is stepped back
// down within the failure window, is capped, and returns to the base once a
// climb holds.
{
  const backoff = createClimbBackoff();
  if (backoff.threshold() !== 5) throw new Error("the first climb needs the base five healthy samples");
  backoff.noteStepDown();
  if (backoff.threshold() !== 5) throw new Error("a step down that does not follow a climb must not lengthen the next climb");
  const expected = [10, 20, 40, 60, 60];
  for (const threshold of expected) {
    backoff.noteClimb();
    backoff.tick();
    backoff.tick();
    backoff.noteStepDown();
    if (backoff.threshold() !== threshold) {
      throw new Error(`a failed climb must double the next threshold up to the cap: got ${backoff.threshold()}, want ${threshold}`);
    }
  }
  backoff.noteClimb();
  for (let sample = 0; sample < 15; sample += 1) backoff.tick();
  if (backoff.threshold() !== 60) throw new Error("a climb still inside the failure window must not restore the base threshold");
  backoff.tick();
  if (backoff.threshold() !== 5) throw new Error("a climb that holds past the failure window must restore the base threshold");
  backoff.noteStepDown();
  if (backoff.threshold() !== 5) throw new Error("a step down long after a held climb is not a failed climb");
  backoff.noteClimb();
  backoff.noteStepDown();
  backoff.reset();
  if (backoff.threshold() !== 5) throw new Error("reset must restore the base threshold");
  // A step-down that does not show on the send path (inbound damage only)
  // is not a failed climb: it ends the climb's probation without doubling.
  backoff.noteClimb();
  backoff.tick();
  backoff.noteStepDown(false);
  if (backoff.threshold() !== 5) throw new Error("an inbound-only step after a climb must not lengthen the next climb");
  backoff.noteStepDown(true);
  if (backoff.threshold() !== 5) throw new Error("the inbound-only step already ended the climb's probation");
  backoff.noteClimb();
  backoff.noteStepDown(true);
  if (backoff.threshold() !== 10) throw new Error("a send-path step after a climb must double the next threshold");
  backoff.reset();
  if (chooseAdaptationLevel(0, 0, 9, 4, 10).level !== 0 || chooseAdaptationLevel(0, 0, 10, 4, 10).level !== 1 ||
      chooseAdaptationLevel(0, 0, 5, 4).level !== 1) {
    throw new Error("the climb threshold must be honoured, and default to five samples");
  }
}

// A link whose capacity sits between the two lowest levels: healthy at level
// 0 (the sender does not saturate it) and capacity-poor at level 1. Climbs
// must thin out instead of flipping every few seconds.
{
  const stepLadder = ladderFor(createClimbBackoff());
  let state = { level: 0, poorSamples: 0, goodSamples: 0 };
  const climbTimes = [];
  for (let second = 1; second <= 240; second += 1) {
    const poor = state.level >= 1;
    state = stepLadder(state, { poor, transportHealthy: !poor });
    if (state.reset === "good") climbTimes.push(second);
  }
  const gaps = climbTimes.slice(1).map((time, index) => time - climbTimes[index]);
  if (climbTimes.length > 7 || gaps[0] < 10 || gaps[1] < 20 || gaps[2] < 40 || gaps.slice(3).some((gap) => gap < 60)) {
    throw new Error(`climbs on a link between two levels must back off, got climbs at ${climbTimes.join(", ")} s`);
  }
}

// Upload loss steps the ladder down only on a link that is full: the send
// estimate close to what is being sent. On a link that loses packets at
// random with room to spare sending less cures nothing, and the resends
// repair it. The numbers are the ones measured with three cameras.
{
  const { uploadLossShowsAFullLink } = require("../web/js/adaptation-policy.js");
  const cases = [
    ["10 % at random, room to spare", { uplinkLossPct: 10, estimateKbps: 919, sentKbps: 223 }, false],
    ["8 % on a 300 kbit link", { uplinkLossPct: 16, estimateKbps: 145, sentKbps: 149 }, true],
    ["20 % at random, the estimate cut to what is sent", { uplinkLossPct: 20, estimateKbps: 200, sentKbps: 200 }, true],
    ["under the 5 % bar", { uplinkLossPct: 4.8, estimateKbps: 145, sentKbps: 149 }, false],
    ["no loss measured", { uplinkLossPct: null, estimateKbps: 145, sentKbps: 149 }, false],
    ["no sample at all", undefined, false],
    ["loss with no estimate counts, as before", { uplinkLossPct: 10 }, true],
    ["loss with nothing sent counts, as before", { uplinkLossPct: 10, estimateKbps: 919, sentKbps: 0 }, true]
  ];
  for (const [name, sample, want] of cases) {
    if (uploadLossShowsAFullLink(sample) !== want) {
      throw new Error(`upload loss, ${name}: must ${want ? "" : "not "}count as a full link`);
    }
  }
  const healthy = { poor: false, transportHealthy: true, sendPathPoor: false };
  const random = { ...healthy, uplinkLossPct: 10, estimateKbps: 919, sentKbps: 223 };
  const full = { ...healthy, uplinkLossPct: 16, estimateKbps: 145, sentKbps: 149 };

  let step = ladderFor(createClimbBackoff());
  let state = { level: 3, poorSamples: 0, goodSamples: 0 };
  for (let second = 0; second < 30; second += 1) state = step(state, random);
  if (state.level !== 3) throw new Error(`random upload loss with room to spare stepped the ladder to ${state.level}`);

  // The same loss does not hold back a climb either.
  step = ladderFor(createClimbBackoff());
  state = { level: 1, poorSamples: 0, goodSamples: 0 };
  for (let second = 0; second < 5; second += 1) state = step(state, random);
  if (state.level !== 2) throw new Error(`random upload loss with room to spare held the climb at ${state.level}`);

  step = ladderFor(createClimbBackoff());
  state = { level: 3, poorSamples: 0, goodSamples: 0 };
  for (let second = 0; second < 2; second += 1) state = step(state, full);
  if (state.level !== 2 || state.reset !== "poor") {
    throw new Error(`upload loss on a full link must step down after two samples, got level ${state.level}`);
  }
  for (let second = 0; second < 30; second += 1) state = step(state, full);
  if (state.level !== 0) throw new Error(`upload loss on a full link must walk to the floor, got level ${state.level}`);

  // Without the estimate the loss alone decides, as before.
  step = ladderFor(createClimbBackoff());
  state = { level: 3, poorSamples: 0, goodSamples: 0 };
  for (let second = 0; second < 2; second += 1) state = step(state, { ...healthy, uplinkLossPct: 10 });
  if (state.level !== 2) throw new Error(`upload loss with no estimate must step down, got level ${state.level}`);
}

// A fluctuating link: two poor samples step the ladder down one level, a
// short clean blip must not recover it (five good samples required), the
// recovery is one level, and the next impaired window steps down again
// without ever double-stepping.
let fluctuating = { level: 2, poorSamples: 0, goodSamples: 0 };
const stepFluctuating = ladderFor(createClimbBackoff());
// Poor but not on the send path: a step-down on it is not a failed climb, so
// the climb backoff stays at its base threshold in these ladder sections
// (the backoff has its own checks above and in the climb-spacing loop).
const fluctuationPoorSample = { poor: true, sendPathPoor: false };
// A real good sample carries healthy transport metrics (good ⇒
// transportHealthy), which the ladder's recovery counter now requires.
const fluctuationGoodSample = { good: true, transportHealthy: true };
fluctuating = stepFluctuating(fluctuating,fluctuationPoorSample);
fluctuating = stepFluctuating(fluctuating,fluctuationPoorSample);
if (fluctuating.level !== 1) {
  throw new Error("a fluctuating link should step down one level after two poor samples");
}
for (let sample = 0; sample < 4; sample += 1) {
  fluctuating = stepFluctuating(fluctuating,fluctuationGoodSample);
}
if (fluctuating.level !== 1) {
  throw new Error("four clean samples inside a fluctuating link must not recover the ladder");
}
fluctuating = stepFluctuating(fluctuating,fluctuationGoodSample);
if (fluctuating.level !== 2) {
  throw new Error("five consecutive clean samples should recover exactly one ladder level");
}
fluctuating = stepFluctuating(fluctuating,fluctuationPoorSample);
fluctuating = stepFluctuating(fluctuating,fluctuationPoorSample);
if (fluctuating.level !== 1) {
  throw new Error("a second impaired window should step down again from the recovered level");
}
for (let sample = 0; sample < 20; sample += 1) {
  fluctuating = stepFluctuating(fluctuating,sample % 2 ? fluctuationGoodSample : fluctuationPoorSample);
}
if (fluctuating.level !== 1) {
  throw new Error("alternating poor and good samples must hold the ladder steady without double-stepping");
}
let floorWalk = { level: 0, poorSamples: 0, goodSamples: 0 };
const stepFloorWalk = ladderFor(createClimbBackoff());
for (let sample = 0; sample < 10; sample += 1) {
  floorWalk = stepFloorWalk(floorWalk, fluctuationPoorSample);
}
if (floorWalk.level !== 0) {
  throw new Error("sustained poor samples must hold the ladder at the very-slow floor");
}

// Ladder-recovery allowance: every transport-healthy sample counts toward
// the climb, because the sender starves its own bandwidth estimate below
// the 350 kbps `good` bar at every degraded profile (very-slow sends
// ~114 kbps, slow ~200 kbps) — and below the 220 kbps poor bar once the
// estimate dips low enough — so a participant who walked down on a bad link
// could otherwise never climb back even after the link fully heals
// (observed: 102 consecutive poor samples, BWE 191 kbps, level frozen at 0
// on a clean link). `transportHealthy` is the decidable signal for the
// starved state (mirroring the video-resume allowance); samples with real
// transport damage or no measurable signal count as nothing, and a
// congesting upgrade steps back down through the poor hysteresis.
if (countLadderRecoverySamples(0, { transportHealthy: true }) !== 1 ||
    countLadderRecoverySamples(4, { transportHealthy: true }) !== 5 ||
    countLadderRecoverySamples(3, { transportHealthy: false }) !== 0 ||
    countLadderRecoverySamples(3, { transportHealthy: true, uplinkPoor: true }) !== 0) {
  throw new Error("the ladder climb must count transport-healthy samples while transport-damaged, signal-less, and uplink-degraded samples reset it");
}
// The steady streak (mobile links whose round trip and jitter never read
// healthy for long): counts steady samples, passes over one lone unsteady
// sample, ends on a second in a row or a full uplink, and climbs only at three
// times the healthy threshold once the round trip and the jitter have each
// dipped under their healthy bars.
{
  const { deepStrictEqual, strictEqual } = require("node:assert");
  const hotspot = classifyNetworkSample({ rttMs: 230, packetLoss: 0, jitterMs: 38, availableOutgoingKbps: 180, rttBaselineMs: 120 });
  strictEqual(hotspot.transportSteady && !hotspot.transportHealthy && !hotspot.rttCalm && !hotspot.jitterCalm, true,
    `a 230 ms, 38 ms jitter, lossless sample on a 120 ms floor is steady but not healthy (${JSON.stringify(hotspot)})`);
  const dip = classifyNetworkSample({ rttMs: 150, packetLoss: 0, jitterMs: 20, availableOutgoingKbps: 180, rttBaselineMs: 120 });
  strictEqual(dip.rttCalm && dip.jitterCalm && dip.transportSteady, true, "a dip to 150 ms and 20 ms is calm on both");
  for (const [label, sample] of [
    ["0.8 % loss", { rttMs: 150, packetLoss: 0.8, jitterMs: 20 }],
    ["1 % loss", { rttMs: 150, packetLoss: 1, jitterMs: 20 }],
    ["jitter past 50 ms", { rttMs: 150, packetLoss: 0, jitterMs: 51 }],
    ["a round trip past the poor bar", { rttMs: 271, packetLoss: 0, jitterMs: 20 }]
  ]) {
    const condition = classifyNetworkSample({ ...sample, availableOutgoingKbps: 180, rttBaselineMs: 120 });
    strictEqual(condition.transportSteady, label === "0.8 % loss", `${label}: transportSteady`);
  }
  const steady = { transportSteady: true, rttCalm: false, jitterCalm: false, uplinkPoor: false };
  let streak = null;
  for (let index = 0; index < 4; index += 1) streak = countLadderSteadySamples(streak, steady);
  deepStrictEqual(streak, { samples: 4, rttCalm: false, jitterCalm: false, missed: false }, "four steady samples");
  streak = countLadderSteadySamples(streak, { ...steady, rttCalm: true });
  streak = countLadderSteadySamples(streak, { ...steady, transportSteady: false });
  deepStrictEqual(streak, { samples: 5, rttCalm: true, jitterCalm: false, missed: true },
    "one lone unsteady sample is passed over without counting");
  streak = countLadderSteadySamples(streak, { ...steady, jitterCalm: true });
  deepStrictEqual(streak, { samples: 6, rttCalm: true, jitterCalm: true, missed: false }, "the streak goes on after one miss");
  strictEqual(countLadderSteadySamples(countLadderSteadySamples(streak, { ...steady, transportSteady: false }),
    { ...steady, transportSteady: false }).samples, 0, "two unsteady samples in a row end the streak");
  strictEqual(countLadderSteadySamples(streak, { ...steady, uplinkPoor: true }).samples, 0, "a full uplink ends the streak");
  strictEqual(steadyStreakClimbs({ samples: 15, rttCalm: true, jitterCalm: true }, 5), true, "15 calm steady samples climb at threshold 5");
  strictEqual(steadyStreakClimbs({ samples: 14, rttCalm: true, jitterCalm: true }, 5), false, "14 do not");
  strictEqual(steadyStreakClimbs({ samples: 60, rttCalm: true, jitterCalm: false }, 5), false, "a jitter that never dipped does not climb");
  strictEqual(steadyStreakClimbs({ samples: 60, rttCalm: false, jitterCalm: true }, 5), false, "a round trip that never dipped does not climb");
  strictEqual(steadyStreakClimbs({ samples: 29, rttCalm: true, jitterCalm: true }, 10), false, "a doubled back-off triples too");
  // A caller that does not pass transportSteady keeps the healthy-only ladder.
  const backoff = createClimbBackoff();
  let state = { level: 0, poorSamples: 0, goodSamples: 0 };
  for (let index = 0; index < 60; index += 1) {
    state = stepAdaptationLadder(state, { poor: false, transportHealthy: false, sendPathPoor: false, uplinkLossPct: 0 },
      { profileCount: 4, climbBackoff: backoff });
  }
  strictEqual(state.level, 0, "without transportSteady the steady streak never builds");
}
// Deep starvation, end to end: a fully healed link whose estimate sits at
// 191 kbps classifies poor (below the 220 kbps bar) yet transport-healthy —
// the ladder must still climb on it. This is the state that previously froze
// the ladder at the floor forever.
const starvedSample = classifyNetworkSample({
  rttMs: 30, packetLoss: 0, jitterMs: 5, availableOutgoingKbps: 191
});
if (!starvedSample.poor || !starvedSample.transportHealthy ||
    countLadderRecoverySamples(0, starvedSample) !== 1) {
  throw new Error(`a transport-healthy sample must climb even when the chip reads poor through a starved estimate (${JSON.stringify(starvedSample)})`);
}
let floorClimb = { level: 0, poorSamples: 0, goodSamples: 0 };
const stepFloorClimb = ladderFor(createClimbBackoff());
const neutralHealthySample = { transportHealthy: true };
for (let sample = 0; sample < 15; sample += 1) {
  floorClimb = stepFloorClimb(floorClimb, neutralHealthySample);
}
if (floorClimb.level !== 3) {
  throw new Error(`sustained transport-healthy samples must climb the healed ladder to the ceiling (level=${floorClimb.level})`);
}
floorClimb = stepFloorClimb(floorClimb, fluctuationPoorSample);
floorClimb = stepFloorClimb(floorClimb, fluctuationPoorSample);
if (floorClimb.level !== 2) {
  throw new Error(`a poor excursion should step the ceiling ladder down one level (level=${floorClimb.level})`);
}
for (let sample = 0; sample < 4; sample += 1) {
  floorClimb = stepFloorClimb(floorClimb, neutralHealthySample);
}
if (floorClimb.level !== 2) {
  throw new Error(`four neutral samples must not complete the climb back (level=${floorClimb.level})`);
}
floorClimb = stepFloorClimb(floorClimb, neutralHealthySample);
if (floorClimb.level !== 3) {
  throw new Error(`the fifth neutral sample should complete the climb back to the ceiling (level=${floorClimb.level})`);
}
const signalLessSample = { transportHealthy: false };
let signalLessWalk = { level: 2, poorSamples: 0, goodSamples: 0 };
const stepSignalLessWalk = ladderFor(createClimbBackoff());
for (let sample = 0; sample < 8; sample += 1) {
  signalLessWalk = stepSignalLessWalk(signalLessWalk, signalLessSample);
}
if (signalLessWalk.level !== 2 || signalLessWalk.goodSamples !== 0) {
  throw new Error("signal-less samples must neither climb the ladder nor count as recovery");
}
// Chrome answers one connectivity check about every 2.5 s and 1 s ticks read
// each answer 2 or 3 times; the streaks count answers, not readings.
{
  const { deepStrictEqual, strictEqual } = require("node:assert");
  const pairStat = (id, responsesReceived, currentRoundTripTime) => ({
    id, type: "candidate-pair", state: "succeeded", selected: true,
    responsesReceived, currentRoundTripTime
  });
  const read = (stat, previous) => selectedCandidatePairRTTSample([stat], previous);
  // (c) Fresh only when responsesReceived went up.
  const first = read(pairStat("pair-a", 4, 0.1));
  strictEqual(first.fresh, true, "the first reading on a pair with an answer is fresh");
  strictEqual(first.rttMs, 100);
  const held = read(pairStat("pair-a", 4, 0.1), first);
  strictEqual(held.fresh, false, "the same answer read again is stale");
  strictEqual(held.rttMs, 100, "a stale reading still reports the round trip for display");
  const next = read(pairStat("pair-a", 6, 0.3), held);
  strictEqual(next.fresh, true, "a new answer is fresh");
  const unanswered = read(pairStat("pair-b", 0, undefined), next);
  strictEqual(unanswered.fresh, false, "a new pair with no answer yet is not fresh");
  strictEqual(unanswered.rttMs, null);
  const newPair = read(pairStat("pair-b", 1, 0.2), next);
  strictEqual(newPair.fresh, true, "the first answer on a new pair (relay rotation, ICE restart) is fresh");
  const restarted = read(pairStat("pair-a", 2, 0.2), next);
  strictEqual(restarted.fresh, true, "counters that went back on the same id start over and count as fresh");
  const noCounters = { id: "pair-c", type: "candidate-pair", state: "succeeded", selected: true, currentRoundTripTime: 0.3 };
  const noCountersFirst = read(noCounters);
  strictEqual(read(noCounters, noCountersFirst).fresh, true, "a browser without the counters reads every tick as fresh, as before");

  const lateRTT = 300;
  const poorRTT = classifyNetworkSample({ rttMs: lateRTT, packetLoss: 0, jitterMs: 8, availableOutgoingKbps: 1200, rttBaselineMs: 90 });
  strictEqual(poorRTT.poor && poorRTT.poorOnRTTAlone, true, `300 ms against a 90 ms baseline is poor on the round trip alone (${JSON.stringify(poorRTT)})`);
  const poorLoss = classifyNetworkSample({ rttMs: lateRTT, packetLoss: 8, jitterMs: 8, availableOutgoingKbps: 1200, rttBaselineMs: 90 });
  strictEqual(poorLoss.poorOnRTTAlone, false, "loss is a reason of its own");
  const ladderSample = (condition, rttFresh) => ({
    poor: condition.poor, transportHealthy: condition.transportHealthy, sendPathPoor: condition.sendPathPoor,
    uplinkLossPct: 0, rttFresh, poorOnRTTAlone: condition.poorOnRTTAlone
  });
  // (a) One poor answer read three times is one poor sample: no step-down.
  {
    const backoff = createClimbBackoff();
    // Just climbed: a step-down now would be charged as a failed climb and
    // double the threshold, so the threshold shows whether a tick charged one.
    backoff.noteClimb();
    const step = ladderFor(backoff);
    let state = { level: 3, poorSamples: 0, goodSamples: 0 };
    state = step(state, ladderSample(poorRTT, true));
    state = step(state, ladderSample(poorRTT, false));
    state = step(state, ladderSample(poorRTT, false));
    deepStrictEqual(state, {
      level: 3, poorSamples: 1, goodSamples: 0, steady: { samples: 0, rttCalm: false, jitterCalm: false, missed: false }, reset: null
    }, "one late answer read three times must not step the ladder down");
    strictEqual(backoff.threshold(), 5, "a skipped reading must not charge a failed climb");
    state = step(state, ladderSample(poorRTT, true));
    strictEqual(state.level, 2, "a second late answer is a second poor sample and steps down");
    strictEqual(backoff.threshold(), 10, "a step-down on a second late answer is charged as a failed climb");
    // Loss, jitter and the estimate count on every tick, stale round trip or not.
    let lossy = { level: 3, poorSamples: 0, goodSamples: 0 };
    const stepLossy = ladderFor(createClimbBackoff());
    lossy = stepLossy(lossy, ladderSample(poorLoss, true));
    lossy = stepLossy(lossy, ladderSample(poorLoss, false));
    strictEqual(lossy.level, 2, "loss steps the ladder down on a stale round trip");
  }
  // The back-off still ticks on a skipped reading: it counts ticks since a climb.
  {
    let ticks = 0;
    const counting = { ...createClimbBackoff(), tick() { ticks += 1; } };
    stepAdaptationLadder({ level: 3, poorSamples: 0, goodSamples: 0 }, ladderSample(poorRTT, false),
      { profileCount: 4, climbBackoff: counting });
    strictEqual(ticks, 1, "a skipped reading still ticks the climb back-off");
  }
  // (d) Stale healthy readings still count toward the climb.
  {
    const healthy = classifyNetworkSample({ rttMs: 100, packetLoss: 0, jitterMs: 8, availableOutgoingKbps: 1200, rttBaselineMs: 90 });
    const step = ladderFor(createClimbBackoff());
    let state = { level: 0, poorSamples: 0, goodSamples: 0 };
    for (let tick = 0; tick < 5; tick += 1) state = step(state, ladderSample(healthy, tick % 3 === 0));
    strictEqual(state.level, 1, "five healthy ticks, most of them stale, still climb one level");
  }
  // (b) At level 0, one critical answer read three times does not pause the
  // camera; three critical answers still do.
  {
    const criticalRTT = classifyNetworkSample({ rttMs: 700, packetLoss: 0, jitterMs: 8, availableOutgoingKbps: 1200, rttBaselineMs: 90 });
    strictEqual(criticalRTT.critical && criticalRTT.criticalOnRTTAlone, true, "700 ms is critical on the round trip alone");
    let streak = 0;
    for (const fresh of [true, false, false]) streak = countCriticalSamples(streak, criticalRTT, fresh);
    strictEqual(streak, 1, "one critical answer read three times is one critical sample");
    strictEqual(shouldPauseVideo(true, 0, streak), false, "one late answer must not pause the camera");
    streak = 0;
    for (const fresh of [true, true, true]) streak = countCriticalSamples(streak, criticalRTT, fresh);
    strictEqual(shouldPauseVideo(true, 0, streak), true, "three critical answers still pause the camera at level 0");
    const criticalLoss = classifyNetworkSample({ rttMs: 700, packetLoss: 12, jitterMs: 8, availableOutgoingKbps: 1200, rttBaselineMs: 90 });
    streak = 0;
    for (const fresh of [true, false, false]) streak = countCriticalSamples(streak, criticalLoss, fresh);
    strictEqual(streak, 3, "critical loss counts on every tick, stale round trip or not");
    const healthy = classifyNetworkSample({ rttMs: 100, packetLoss: 0, jitterMs: 8, availableOutgoingKbps: 1200, rttBaselineMs: 90 });
    strictEqual(countCriticalSamples(2, healthy, false), 0, "a healthy tick ends the critical streak");
  }
}
const profile = { name: "slow", fps: 10, audioBitrate: 32000 };
const configured = applyServerDefaults(profile, { videoFPS: 15, audioBitrate: 48000 }, true);
if (configured.fps !== 15 || configured.audioBitrate !== 48000 || profile.fps !== 10) {
  throw new Error("server defaults should override only the selected profile copy");
}
if (applyServerDefaults(profile, { videoFPS: 5, audioBitrate: 24000 }, false) !== profile) {
  throw new Error("disabled server defaults should preserve the selected profile");
}
// The audio upload quality is independent of the video profile: a fixed
// choice overrides the profile's audio bitrate, "auto" keeps it, and the host
// maximum caps both.
for (const [choice, profileAudio, hostMax, want] of [
  ["auto", 24000, 96000, 24000],
  ["auto", 96000, 64000, 64000],
  ["low", 96000, 96000, 24000],
  ["standard", 24000, 96000, 32000],
  ["good", 24000, 96000, 48000],
  ["high", 24000, 96000, 64000],
  ["best", 24000, 96000, 96000],
  ["best", 24000, 48000, 48000],
  ["bogus", 32000, 96000, 32000],
  [null, 48000, 96000, 48000],
  ["best", 24000, undefined, 96000],
  ["studio", 24000, 256000, 128000],
  ["max", 24000, 256000, 256000],
  ["max", 96000, 96000, 96000],
  ["studio", 24000, 96000, 96000],
  ["max", 24000, undefined, 256000]
]) {
  const got = resolveAudioUploadBitrate(choice, profileAudio, hostMax);
  if (got !== want) {
    throw new Error(`audio upload ${choice} over ${profileAudio} capped at ${hostMax}: got ${got}, want ${want}`);
  }
}
if (!isAudioUploadQuality("auto") || !Object.keys(audioUploadQualityBitrates).every(isAudioUploadQuality) ||
    isAudioUploadQuality("toString") || isAudioUploadQuality("") || isAudioUploadQuality(null)) {
  throw new Error("audio upload quality choices should be exactly auto plus the fixed levels");
}
const codecById = new Map([["C1", "video/VP8"], ["C2", "audio/opus"]]);
if (resolveCodecName(codecById, "C1") !== "video/VP8" ||
    resolveCodecName(codecById, "C2") !== "audio/opus" ||
    resolveCodecName(codecById, "unknown") !== "unknown") {
  throw new Error("codec stats should resolve opaque codec IDs to MIME names");
}
if (profileNameForQuality("low") !== "slow" ||
    profileNameForQuality("medium") !== "normal" ||
    profileNameForQuality("high") !== "high" ||
    profileNameForQuality("very-good") !== "very-good" ||
    profileNameForQuality("ultra") !== "ultra") {
  throw new Error("host quality names should map to client profile names");
}
{
  // A browser with no saved profile joins on Automatic. The server's default
  // quality sets where the ladder starts, never below "normal"; only a default
  // above Automatic's ceiling stays a fixed profile. The shipped "low" default
  // used to pin every fresh browser to a fixed 360x240 "slow" profile.
  const { deepStrictEqual } = require("node:assert");
  const { initialProfileSelection } = require("../web/js/adaptation-policy.js");
  const profileNames = ["very-slow", "slow", "normal", "high", "very-good", "ultra"];
  const automaticProfileCount = profileNames.indexOf("very-good");
  const select = (storedProfile, defaultVideoQuality) =>
    initialProfileSelection({ storedProfile, defaultVideoQuality, profileNames, otherProfiles: ["custom"], automaticProfileCount });
  const auto = (adaptationLevel) => ({ value: "auto", adaptationLevel, serverDefaultProfile: false, stored: false });
  deepStrictEqual(select(undefined, "low"), auto(2), "server low starts Automatic at normal");
  deepStrictEqual(select(undefined, "medium"), auto(2), "server medium starts Automatic at normal");
  deepStrictEqual(select(undefined, "high"), auto(3), "server high starts Automatic at high");
  deepStrictEqual(select(undefined, undefined), auto(2), "no server default starts Automatic at normal");
  deepStrictEqual(select(undefined, "bogus"), auto(2), "an unknown server default starts Automatic at normal");
  deepStrictEqual(select(undefined, "very-good"),
    { value: "very-good", adaptationLevel: 2, serverDefaultProfile: true, stored: false },
    "server very-good stays a fixed profile above Automatic's ceiling");
  deepStrictEqual(select(undefined, "ultra"),
    { value: "ultra", adaptationLevel: 2, serverDefaultProfile: true, stored: false },
    "server ultra stays a fixed profile above Automatic's ceiling");
  deepStrictEqual(select("slow", "high"),
    { value: "slow", adaptationLevel: 1, serverDefaultProfile: false, stored: true },
    "a saved profile wins over the server default");
  deepStrictEqual(select("auto", "ultra"),
    { value: "auto", adaptationLevel: 2, serverDefaultProfile: false, stored: true },
    "a saved Automatic wins over a fixed server default");
  deepStrictEqual(select("removed-profile", "low"), auto(2), "an unknown saved profile falls back to the server default");
  deepStrictEqual(select("custom", "low"),
    { value: "custom", adaptationLevel: 2, serverDefaultProfile: false, stored: true },
    "a saved Custom profile is kept; the app sets its own ladder level");

  const appSource = require("node:fs").readFileSync(require("node:path").join(__dirname, "../web/js/app.js"), "utf8");
  if (appSource.includes('config.default_video_quality === "low" ? "slow"')) {
    throw new Error("/config must not map the server default to a fixed profile");
  }
  const leaveReset = appSource.indexOf("const nextSelection = joinProfileSelection();");
  if (leaveReset < 0 || !appSource.includes("profile.value = nextSelection.value;", leaveReset) ||
      appSource.includes('profile.value = "auto";')) {
    throw new Error("leaving must restore the same starting profile as the first join");
  }
}
if (isBelowBitrate(20, 40) !== true ||
    isBelowBitrate(40, 40) !== false ||
    isBelowBitrate(null, 40) !== false ||
    isBelowBitrate(undefined, 40) !== false) {
  throw new Error("missing inbound video bitrate must not be treated as critical");
}
const nonselectedPair = {
  id: "pair-nonselected", type: "candidate-pair", state: "succeeded",
  currentRoundTripTime: 0.0009, availableOutgoingBitrate: 900000
};
const selectedPair = {
  id: "pair-selected", type: "candidate-pair", state: "succeeded",
  selected: true,
  currentRoundTripTime: 0.0004, availableOutgoingBitrate: 600000
};
const selectedTransport = {
  id: "transport-1", type: "transport", selectedCandidatePairId: "pair-selected"
};
const candidateReport = [nonselectedPair, selectedTransport, selectedPair];
if (selectedCandidatePair(candidateReport) !== selectedPair ||
    selectedCandidatePairRTT(candidateReport) !== 0.4 ||
    selectedCandidatePair(new Map(candidateReport.map((stat) => [stat.id, stat]))) !== selectedPair ||
    selectedCandidatePair([nonselectedPair]) !== null ||
    selectedCandidatePairRTT([nonselectedPair]) !== null) {
  throw new Error("RTT and capacity must use only an explicitly selected ICE candidate pair");
}
const nominatedPair = { ...selectedPair, selected: false, nominated: true };
if (selectedCandidatePair([nominatedPair]) !== nominatedPair) {
  throw new Error("nominated candidate pairs should support browsers without transport selection references");
}
{
  // The selected candidate pair must resolve identically for any stats ordering and container shape.
  const candidatePair = (id, extra = {}) => ({
    id, type: "candidate-pair", state: "succeeded", currentRoundTripTime: 0.001, ...extra
  });
  const transportFor = (id, selectedCandidatePairId) => ({ id, type: "transport", selectedCandidatePairId });
  const pairA = candidatePair("pair-a");
  const pairB = candidatePair("pair-b");
  const noMatchTransport = transportFor("transport-x", "pair-missing");
  const matchTransport = transportFor("transport-y", "pair-b");
  if (selectedCandidatePair([noMatchTransport, pairA, matchTransport, pairB]) !== pairB ||
      selectedCandidatePair([noMatchTransport, matchTransport, pairA, pairB]) !== pairB ||
      selectedCandidatePair([transportFor("t1", "pair-a"), transportFor("t2", "pair-b"), pairA, pairB]) !== pairA) {
    throw new Error("the first transport whose selected pair is in the report must win, regardless of order");
  }

  const duplicateFirst = candidatePair("pair-dup", { currentRoundTripTime: 0.01 });
  const duplicateLast = candidatePair("pair-dup", { currentRoundTripTime: 0.02 });
  if (selectedCandidatePair([transportFor("t-dup", "pair-dup"), duplicateFirst, duplicateLast]) !== duplicateLast) {
    throw new Error("a repeated candidate pair id must resolve to the last report entry");
  }
  const duplicateSelectedFirst = candidatePair("pair-sel-dup", { selected: true, currentRoundTripTime: 0.01 });
  const duplicateSelectedLast = candidatePair("pair-sel-dup", { selected: true, currentRoundTripTime: 0.02 });
  if (selectedCandidatePair([duplicateSelectedFirst, duplicateSelectedLast]) !== duplicateSelectedFirst) {
    throw new Error("the selected fallback must return the first matching report entry");
  }

  const selectedOnly = candidatePair("pair-sel", { selected: true });
  const nominatedOnly = candidatePair("pair-nom", { nominated: true });
  const failedSelected = candidatePair("pair-failed", { state: "failed", selected: true });
  if (selectedCandidatePair([candidatePair("pair-other"), selectedOnly]) !== selectedOnly ||
      selectedCandidatePair([nominatedOnly, selectedOnly]) !== nominatedOnly ||
      selectedCandidatePair([selectedOnly, nominatedOnly]) !== selectedOnly ||
      selectedCandidatePair([failedSelected, nominatedOnly]) !== nominatedOnly) {
    throw new Error("the fallback must use the first succeeded selected or nominated pair in report order");
  }
  if (selectedCandidatePair([transportFor("t-failed", "pair-failed"), failedSelected, selectedOnly]) !== selectedOnly) {
    throw new Error("a transport pointing at a non-succeeded pair must fall back to a succeeded pair");
  }
  // Chrome sets the pair carrying media to "in-progress" while a consent
  // check is in flight; on a link with a queue of seconds that is nearly every
  // sample, and dropping the pair dropped the round trip and the send
  // estimate exactly when they mattered (severe netem profile).
  const checking = candidatePair("pair-checking", { state: "in-progress", responsesReceived: 4, currentRoundTripTime: 7.5 });
  const neverAnswered = candidatePair("pair-new", { state: "in-progress", responsesReceived: 0 });
  if (selectedCandidatePair([transportFor("t-c", "pair-checking"), checking]) !== checking ||
      selectedCandidatePairRTT([transportFor("t-c", "pair-checking"), checking]) !== 7500 ||
      selectedCandidatePair(new Map([["t-c", transportFor("t-c", "pair-checking")], ["pair-checking", checking]])) !== checking ||
      selectedCandidatePair([transportFor("t-n", "pair-new"), neverAnswered]) !== null) {
    throw new Error("a selected pair being re-checked keeps its RTT and estimate; a pair never answered does not count");
  }
  if (selectedCandidatePair([selectedOnly, transportFor("t-a", "pair-a"), pairA]) !== pairA) {
    throw new Error("a transport-selected pair must take precedence over a selected-flag fallback");
  }

  for (const empty of [[], new Map(), {}, null, undefined]) {
    if (selectedCandidatePair(empty) !== null || selectedCandidatePairRTT(empty) !== null) {
      throw new Error("an empty or unrecognized stats report must yield no selected candidate pair");
    }
  }

  const entriesFor = () => [transportFor("t-map", "pair-b"), pairA, pairB, nominatedOnly];
  const mapFallbackEntries = () => [nominatedOnly, selectedOnly];
  if (selectedCandidatePair(entriesFor()) !== pairB ||
      selectedCandidatePair(new Map(entriesFor().map((stat) => [stat.id, stat]))) !== pairB ||
      selectedCandidatePair(mapFallbackEntries()) !== nominatedOnly ||
      selectedCandidatePair(new Map(mapFallbackEntries().map((stat) => [stat.id, stat]))) !== nominatedOnly) {
    throw new Error("array and Map stats reports must resolve the same selected candidate pair");
  }
}
for (const invalidRTT of [null, undefined, NaN, Infinity, -0.1]) {
  const pair = { ...selectedPair, currentRoundTripTime: invalidRTT };
  if (selectedCandidatePairRTT([pair]) !== null) {
    throw new Error("invalid selected-pair RTT samples must remain unavailable");
  }
}
{
  // A relay rotation switches to a fresh pair with no round-trip time for
  // about a second: the readout holds the last value across that gap.
  const assert = require("node:assert/strict");
  const { holdPathRTT } = require("../web/js/adaptation-policy.js");
  let step = holdPathRTT(null, 42, 1000, true);
  assert.deepEqual(step, { state: { rttMs: 42, atMs: 1000 }, rttMs: 42 }, "a fresh sample is shown and remembered");
  step = holdPathRTT(step.state, null, 2000, true);
  assert.equal(step.rttMs, 42, "a pair switch on a connected peer keeps the last round-trip time");
  assert.equal(holdPathRTT(step.state, null, 6000, true).rttMs, 42, "the hold lasts holdMs from the last sample");
  assert.deepEqual(holdPathRTT(step.state, null, 6001, true), { state: null, rttMs: null },
    "a gap longer than holdMs drops the held value");
  assert.deepEqual(holdPathRTT(step.state, null, 2000, false), { state: null, rttMs: null },
    "a peer that is not connected shows no round-trip time");
  assert.equal(holdPathRTT(step.state, 55, 2000, true).rttMs, 55, "a new sample replaces the held one");
  assert.equal(holdPathRTT(null, null, 2000, true).rttMs, null, "nothing measured yet shows nothing");
}
if (formatRTT(0) !== "<1 ms" || formatRTT(0.4) !== "<1 ms" ||
    formatRTT(1) !== "1 ms" || formatRTT(12.34) !== "12.3 ms" ||
    formatRTT(-1) !== null || formatRTT(NaN) !== null) {
  throw new Error("RTT display must preserve sub-millisecond samples and reject invalid values");
}
const missingNetworkSample = classifyNetworkSample({});
if (missingNetworkSample.poor || missingNetworkSample.critical || missingNetworkSample.good) {
  throw new Error("missing stats must not trigger adaptation or count as a recovery sample");
}
const constrainedCapacity = classifyNetworkSample({
  rttMs: 80, packetLoss: 0, jitterMs: 10, availableOutgoingKbps: 100
});
if (!constrainedCapacity.poor || constrainedCapacity.critical || constrainedCapacity.good) {
  throw new Error("low available outgoing bitrate alone should downshift quality without marking the connection critical");
}
const constrainedCapacityWithHighRTT = classifyNetworkSample({
  rttMs: 600, packetLoss: 0, jitterMs: 10, availableOutgoingKbps: 100
});
if (!constrainedCapacityWithHighRTT.poor || !constrainedCapacityWithHighRTT.critical || constrainedCapacityWithHighRTT.good) {
  throw new Error("low available outgoing bitrate should remain critical when severe measured latency corroborates it");
}
// A participant with the camera off, on a clean link, after one short
// disturbance: the browser's send estimate sits at 115 kbps and nothing
// brings it back (measured, 11 of 11 runs). It must not read as a poor link.
const audioOnlyStarvedEstimate = classifyNetworkSample({
  rttMs: 20, packetLoss: 0, jitterMs: 1, availableOutgoingKbps: sendEstimateForVerdict(115, 0, false)
});
if (audioOnlyStarvedEstimate.poor || audioOnlyStarvedEstimate.sendPathPoor || audioOnlyStarvedEstimate.critical ||
    !audioOnlyStarvedEstimate.good || !audioOnlyStarvedEstimate.transportHealthy) {
  throw new Error("a starved send estimate must not make a clean link poor while no video is sent");
}
// The same estimate while video is being sent (15 frames encoded since the
// last sample) still counts: the encoder is then held to it.
const videoStarvedEstimate = classifyNetworkSample({
  rttMs: 20, packetLoss: 0, jitterMs: 1, availableOutgoingKbps: sendEstimateForVerdict(115, 15, false)
});
if (!videoStarvedEstimate.poor || !videoStarvedEstimate.sendPathPoor) {
  throw new Error("a send estimate under the bar must still count while video is being sent");
}
// Real trouble still shows without video: round trip, loss and jitter count.
const audioOnlySlowLink = classifyNetworkSample({
  rttMs: 600, packetLoss: 0, jitterMs: 1, availableOutgoingKbps: sendEstimateForVerdict(115, 0, false)
});
if (!audioOnlySlowLink.poor || !audioOnlySlowLink.critical) {
  throw new Error("a slow round trip must still read as poor and critical while no video is sent");
}
// An automatic pause keeps the estimate (its recovery rules allow for a
// starved one), and so do a frame count that is not measured and the
// negative one of a sender that was just replaced.
if (sendEstimateForVerdict(115, 0, true) !== 115 || sendEstimateForVerdict(115, null, false) !== 115 ||
    sendEstimateForVerdict(115, undefined, false) !== 115 || sendEstimateForVerdict(900, 15, false) !== 900 ||
    sendEstimateForVerdict(115, -300, false) !== 115 || sendEstimateForVerdict(null, 0, false) !== undefined) {
  throw new Error("the send estimate is left out only while an unpaused participant encodes a measured zero of video frames");
}
const startupCapacityEstimate = classifyNetworkSample({ availableOutgoingKbps: 0 });
const healthyStartupCapacityEstimate = classifyNetworkSample({
  rttMs: 80, packetLoss: 0, jitterMs: 10, availableOutgoingKbps: 0
});
if (startupCapacityEstimate.poor || startupCapacityEstimate.critical || startupCapacityEstimate.good ||
    healthyStartupCapacityEstimate.poor || healthyStartupCapacityEstimate.critical || !healthyStartupCapacityEstimate.good) {
  throw new Error("a zero startup bandwidth estimate must remain unavailable while other healthy metrics still support recovery");
}
const recoveringCapacity = classifyNetworkSample({
  rttMs: 80, packetLoss: 0, jitterMs: 10, availableOutgoingKbps: 500
});
if (recoveringCapacity.poor || recoveringCapacity.critical || !recoveringCapacity.good) {
  throw new Error("healthy measured capacity should count toward recovery");
}
// While video is suspended the bandwidth estimate starves (nothing is being
// sent); transport health alone must remain decidable for recovery.
const starvedCapacityHealthyTransport = classifyNetworkSample({
  rttMs: 30, packetLoss: 0, jitterMs: 5, availableOutgoingKbps: 62
});
if (!starvedCapacityHealthyTransport.poor || starvedCapacityHealthyTransport.critical ||
    !starvedCapacityHealthyTransport.transportHealthy) {
  throw new Error("a starved bandwidth estimate must stay poor yet keep transport health decidable");
}
const starvedCapacityImpairedTransport = classifyNetworkSample({
  rttMs: 300, packetLoss: 0, jitterMs: 5, availableOutgoingKbps: 62
});
if (starvedCapacityImpairedTransport.transportHealthy) {
  throw new Error("impaired RTT must not count as healthy transport even when capacity is starved");
}
const starvedCapacityLossyTransport = classifyNetworkSample({
  rttMs: 30, packetLoss: 8, jitterMs: 5, availableOutgoingKbps: 62
});
if (starvedCapacityLossyTransport.transportHealthy) {
  throw new Error("impaired packet loss must not count as healthy transport even when capacity is starved");
}
const noSignalTransport = classifyNetworkSample({ availableOutgoingKbps: 62 });
if (noSignalTransport.transportHealthy) {
  throw new Error("transport health requires at least one measured signal");
}
const fallbackMetrics = classifyNetworkSample({ rttMs: 90, packetLoss: 0, jitterMs: 10 });
if (fallbackMetrics.poor || fallbackMetrics.critical || !fallbackMetrics.good) {
  throw new Error("RTT, loss, and jitter should remain usable when outgoing capacity is unavailable");
}
// RTT bands move with the path's own floor. Without a floor (or on a short
// path) they are the fixed 120/250/500 ms bands.
for (const baseline of [undefined, null, NaN, -5, 0, 40, 60]) {
  const bands = rttThresholds(baseline);
  if (bands.healthyBelowMs !== 120 || bands.poorAboveMs !== 250 || bands.criticalAboveMs !== 500) {
    throw new Error(`a short or unknown RTT floor (${baseline}) must keep the fixed RTT bands`);
  }
}
const relayBands = rttThresholds(160);
if (relayBands.healthyBelowMs !== 220 || relayBands.poorAboveMs !== 310 || relayBands.criticalAboveMs !== 560) {
  throw new Error("RTT bands must shift with a relayed path's floor");
}
const cappedBands = rttThresholds(900);
if (cappedBands.healthyBelowMs !== 360 || cappedBands.poorAboveMs !== 450 || cappedBands.criticalAboveMs !== 700) {
  throw new Error("a floor learned on an already congested path must be capped");
}
// A healthy relayed path at 170 ms: fixed bands never call it healthy, so the
// quality ladder could only step down and an automatic pause never lifted.
const relayedHealthyFixed = classifyNetworkSample({ rttMs: 170, packetLoss: 0, jitterMs: 10 });
const relayedHealthy = classifyNetworkSample({ rttMs: 170, packetLoss: 0, jitterMs: 10, rttBaselineMs: 160 });
if (relayedHealthyFixed.transportHealthy || !relayedHealthy.transportHealthy || !relayedHealthy.good ||
    relayedHealthy.poor || relayedHealthy.critical) {
  throw new Error("a relayed path sitting at its own RTT floor must count as healthy");
}
// The same path degrading (the ~20 s TCP relay stall takes RTT to 1-3 s) must
// still read poor and critical.
const relayedStalled = classifyNetworkSample({ rttMs: 1200, packetLoss: 0, jitterMs: 10, rttBaselineMs: 160 });
const relayedSlow = classifyNetworkSample({ rttMs: 330, packetLoss: 0, jitterMs: 10, rttBaselineMs: 160 });
if (!relayedStalled.poor || !relayedStalled.critical || relayedStalled.transportHealthy ||
    !relayedSlow.poor || relayedSlow.critical || relayedSlow.transportHealthy) {
  throw new Error("RTT well above a relayed path's floor must still read poor, and a stall critical");
}
{
  const baseline = createRTTBaseline(3);
  if (baseline.value() !== null || baseline.observe(NaN) !== null || baseline.observe(-1) !== null) {
    throw new Error("an RTT floor must stay unknown until a valid sample arrives");
  }
  if (baseline.observe(200) !== 200 || baseline.observe(150) !== 150 || baseline.observe(400) !== 150) {
    throw new Error("the RTT floor must be the lowest recent sample");
  }
  // Bucket two starts; the first bucket's minimum still counts.
  if (baseline.observe(300) !== 150 || baseline.observe(310) !== 150 || baseline.observe(320) !== 150) {
    throw new Error("the previous bucket must keep contributing to the RTT floor");
  }
  // Bucket three starts and the 150 ms bucket rotates out: the longer route
  // is now the floor. A shorter sample is adopted at once.
  if (baseline.observe(305) !== 300 || baseline.observe(90) !== 90) {
    throw new Error("the RTT floor must follow a path change in both directions");
  }
  baseline.reset();
  if (baseline.value() !== null) throw new Error("reset must clear the RTT floor");
}
const sustainedLoss = classifyNetworkSample({ rttMs: 180, packetLoss: 12, jitterMs: 40 });
if (!sustainedLoss.poor || !sustainedLoss.critical || sustainedLoss.good) {
  throw new Error("sustained packet loss should keep the connection in a critical state");
}
const lowInbound = classifyNetworkSample({ inboundKbps: 60 });
const criticalInbound = classifyNetworkSample({ inboundKbps: 20 });
if (lowInbound.poor || lowInbound.critical || lowInbound.good ||
    criticalInbound.poor || criticalInbound.critical || criticalInbound.good) {
  throw new Error("inbound video bitrate alone must not determine network quality");
}
const quietVideoOnHealthyNetwork = classifyNetworkSample({
  rttMs: 80, packetLoss: 0, jitterMs: 10, inboundKbps: 20
});
if (quietVideoOnHealthyNetwork.poor || quietVideoOnHealthyNetwork.critical || !quietVideoOnHealthyNetwork.good) {
  throw new Error("low inbound video bitrate must not block recovery when network metrics are healthy");
}
if (shouldPauseVideo(true, 1, 5) || !shouldPauseVideo(true, 0, 3) ||
    shouldPauseVideo(false, 2, 2) || !shouldPauseVideo(false, 2, 3)) {
  throw new Error("automatic quality must reach very-slow before sustained critical conditions pause video");
}
let criticalStreak = 0;
const sustainedCriticalSample = classifyNetworkSample({ rttMs: 180, packetLoss: 12, jitterMs: 40 });
for (let sample = 0; sample < 2; sample += 1) {
  criticalStreak = sustainedCriticalSample.critical ? criticalStreak + 1 : 0;
  if (shouldPauseVideo(true, 0, criticalStreak)) {
    throw new Error("video should keep sending until critical conditions are sustained");
  }
}
criticalStreak = sustainedCriticalSample.critical ? criticalStreak + 1 : 0;
if (!shouldPauseVideo(true, 0, criticalStreak)) {
  throw new Error("three consecutive critical samples must still pause automatic video");
}
// An inconsistent link that keeps dipping into critical conditions but never
// sustains them must degrade quality without ever pausing video: every clean
// sample resets the critical streak, so protect-audio stays out of the way.
const fluctuationHealthySample = classifyNetworkSample({
  rttMs: 80, packetLoss: 0, jitterMs: 10, availableOutgoingKbps: 600
});
let flapCriticalStreak = 0;
let pausedDuringFlap = false;
for (let sample = 0; sample < 40; sample += 1) {
  const flapSample = sample % 4 < 2 ? sustainedCriticalSample : fluctuationHealthySample;
  flapCriticalStreak = flapSample.critical ? flapCriticalStreak + 1 : 0;
  pausedDuringFlap = pausedDuringFlap || shouldPauseVideo(true, 0, flapCriticalStreak);
}
if (pausedDuringFlap) {
  throw new Error("alternating critical and good samples must never sustain the critical streak that pauses video");
}
let recoveryStreak = 0;
for (let sample = 0; sample < 5; sample += 1) {
  const healthySample = classifyNetworkSample({
    rttMs: 80, packetLoss: 0, jitterMs: 10, availableOutgoingKbps: 0
  });
  recoveryStreak = healthySample.good ? recoveryStreak + 1 : 0;
}
if (!shouldRecoverVideo(recoveryStreak, true)) {
  throw new Error("five consecutive healthy samples must restore paused video even while capacity estimation is unavailable");
}
const sixPersonLayout = chooseParticipantLayout({ width: 1200, height: 620, count: 6 });
if (sixPersonLayout.columns !== 3 || sixPersonLayout.rows !== 2 ||
    sixPersonLayout.tileWidth < 260 || sixPersonLayout.tileHeight < 140 || sixPersonLayout.overflow) {
  throw new Error("six participants should use a compact fitting grid");
}
const mobileLayout = chooseParticipantLayout({ width: 344, height: 500, count: 6, minTileWidth: 160 });
const fourParticipantMobileLayout = chooseParticipantLayout({ width: 344, height: 500, count: 4, maxColumns: 1, minTileWidth: 160 });
if (mobileLayout.columns !== 2 || mobileLayout.rows !== 3 || mobileLayout.tileWidth < 140 ||
    fourParticipantMobileLayout.columns !== 1 || fourParticipantMobileLayout.rows !== 4) {
  throw new Error("mobile layouts should use one tile per row through four participants");
}
// Stage content is narrower than the viewport because of the meeting gutters.
const compactPhoneLayout = chooseParticipantLayout({ width: 288, height: 504, count: 6, minTileWidth: 160 });
const narrowPhoneLayout = chooseParticipantLayout({ width: 328, height: 676, count: 6, minTileWidth: 160 });
const standardPhoneLayout = chooseParticipantLayout({ width: 358, height: 812, count: 6, minTileWidth: 160 });
const widePhoneLayout = chooseParticipantLayout({ width: 398, height: 900, count: 6, minTileWidth: 160 });
if (compactPhoneLayout.columns !== 2 || compactPhoneLayout.rows !== 3 ||
    narrowPhoneLayout.columns !== 1 || narrowPhoneLayout.rows !== 6 ||
    standardPhoneLayout.columns !== 1 || standardPhoneLayout.rows !== 6 ||
    widePhoneLayout.columns !== 1 || widePhoneLayout.rows !== 6) {
  throw new Error("phone layout policy should preserve the adaptive non-mobile behavior");
}
const eightPersonLayout = chooseParticipantLayout({ width: 1280, height: 720, count: 8 });
if (eightPersonLayout.columns !== 3 || eightPersonLayout.rows !== 3 ||
    Math.abs(eightPersonLayout.tileWidth / eightPersonLayout.tileHeight - 16 / 9) > 0.01) {
  throw new Error("eight participants should use a dense rectangular grid");
}
const ultraNarrowLayout = chooseParticipantLayout({ width: 120, height: 1110, count: 5, minTileWidth: 132 });
if (ultraNarrowLayout.columns !== 1 || ultraNarrowLayout.rows !== 5 ||
    Math.abs(ultraNarrowLayout.tileWidth / ultraNarrowLayout.tileHeight - 16 / 9) > 0.01) {
  throw new Error("ultra-narrow stages should use one-column rectangular tiles");
}
for (const [width, height] of [[390, 844], [780, 493], [1440, 900]]) {
  const threeParticipantLayout = chooseParticipantLayout({ width, height, count: 3 });
  if (threeParticipantLayout.columns !== 2 || threeParticipantLayout.rows !== 2 ||
      threeParticipantLayout.rowCounts.join(",") !== "2,1" || threeParticipantLayout.overflow) {
    throw new Error(`three participants should use a balanced 2x2 layout at ${width}x${height}`);
  }
}
// On a wide, short stage 2x2 halves the tiles; one row of three is much larger.
const wideShortThree = chooseParticipantLayout({
  width: 812, height: 247, count: 3, preferredColumns: 2, minTileWidth: 180, minTileHeight: 82
});
if (wideShortThree.columns !== 3 || wideShortThree.rows !== 1 || wideShortThree.tileWidth < 250) {
  throw new Error("three participants should use one row when it gives clearly larger tiles than 2x2");
}
// One row only slightly larger (about 1.2x the tile area) keeps the balanced 2x2.
const slightlyWideThree = chooseParticipantLayout({ width: 1100, height: 380, count: 3 });
if (slightlyWideThree.columns !== 2 || slightlyWideThree.rows !== 2) {
  throw new Error("three participants should keep 2x2 unless one row is clearly larger");
}
const tooNarrowForThree = chooseParticipantLayout({ width: 120, height: 600, count: 3, minTileWidth: 144 });
if (tooNarrowForThree.columns !== 1 || tooNarrowForThree.rows !== 3) {
  throw new Error("three participants should fall back to one column when two tiles are too narrow");
}

for (const [width, height] of [[390, 844], [780, 493], [1440, 900]]) {
  for (let count = 1; count <= 10; count += 1) {
    const layout = chooseParticipantLayout({ width, height, count });
    const usedWidth = layout.columns * layout.tileWidth + Math.max(0, layout.columns - 1) * 12;
    const usedHeight = layout.rows * layout.tileHeight + Math.max(0, layout.rows - 1) * 12;
    if (layout.columns < 1 || layout.rows < 1 || usedWidth > width + 0.01 || usedHeight > height + 0.01 || layout.overflow) {
      throw new Error(`layout ${width}x${height} count ${count} must fit without overflow`);
    }
  }
}
const singleLayout = chooseParticipantLayout({ width: 1600, height: 800, count: 1 });
if (singleLayout.columns !== 1 || singleLayout.rows !== 1 || singleLayout.tileWidth > 720) {
  throw new Error("single participant layout should have a sensible maximum size");
}

// Own-link loss attribution: the minimum per-stream loss estimates the
// receiver's own path, so one impaired sender's uplink cannot suspend a
// clean participant's video room-wide.
{
  const assert = require("node:assert/strict");
  const cleanParticipantStreams = [
    { lossPct: 60, receivedDelta: 300 },   // impaired sender's uplink
    { lossPct: 0.4, receivedDelta: 300 },  // clean sender through my own link
    { lossPct: 2.1, receivedDelta: 250 }
  ];
  assert.equal(selectOwnLinkMeasurements(cleanParticipantStreams, { pooledLossPct: 30 }).lossPct,
    0.4, "a clean stream proves the receiver's own path is intact");

  const impairedParticipantStreams = [
    { lossPct: 42, receivedDelta: 120 },
    { lossPct: 38.5, receivedDelta: 90 },
    { lossPct: 55, receivedDelta: 60 }
  ];
  assert.equal(selectOwnLinkMeasurements(impairedParticipantStreams, { pooledLossPct: 44 }).lossPct,
    38.5, "when every stream traverses my congested link, own-link loss stays high");

  // Streams with too few packets in the window are too noisy to trust.
  assert.equal(selectOwnLinkMeasurements(
    [{ lossPct: 0, receivedDelta: 2 }, { lossPct: 8, receivedDelta: 120 }],
    { pooledLossPct: 7.5 }
  ).lossPct, 8, "a tiny window must not be treated as a trustworthy clean signal");

  // B1: with each sender's reported uplink, its share is discounted before the
  // minimum, so senders that all have bad uplinks do not make a clean
  // receiver's link read bad; streams without a report count as they are.
  const reports = new Map([["a", { lossPct: 10, jitterMs: 40 }], ["b", { lossPct: 20, jitterMs: 0 }]]);
  const senderUplink = (id) => reports.get(id) || null;
  const allBadSenders = [
    { participantID: "a", lossPct: 10, jitterMs: 43, receivedDelta: 200 },
    { participantID: "b", lossPct: 20, jitterMs: 3, receivedDelta: 200 }
  ];
  assert.deepEqual(selectOwnLinkMeasurements(allBadSenders, { senderUplink }), { lossPct: 0, jitterMs: 3 },
    "senders' reported uplink loss and jitter must not be charged to a clean receiver");
  assert.deepEqual(selectOwnLinkMeasurements(allBadSenders), { lossPct: 10, jitterMs: 3 },
    "without reports the cleanest stream is still taken as the own link");
  // Compounded: 10 % sender uplink and an 8 % own downlink deliver 82.8 %.
  assert.equal(selectOwnLinkMeasurements(
    [{ participantID: "a", lossPct: 17.2, receivedDelta: 200 }], { senderUplink }
  ).lossPct, 8, "the receiver's own 8 % must be recovered from a compounded stream");
  assert.equal(selectOwnLinkMeasurements(
    [{ participantID: "unknown", lossPct: 12, receivedDelta: 200 }, { participantID: "b", lossPct: 20, receivedDelta: 200 }],
    { senderUplink }
  ).lossPct, 0, "a reported sender proves the own path even when an unreported one is lossy");
  // The fallback to the pooled loss is refused once the pool itself cannot be
  // measured. A pool of a few packets (here one) is noise, so the loss is
  // withheld (null) instead of the raw 7.5 %, and flagged poolTooSmall. The
  // link is NOT unmeasurable for that reason alone: unmeasurable is reserved
  // for near-outage senders, because the app nulls the jitter on it and a
  // quiet room (a tiny pool) must keep its jitter reading.
  assert.deepEqual(selectOwnLinkMeasurements([{ lossPct: 0, receivedDelta: 1 }],
    { pooledLossPct: 7.5, pooledPackets: 1, fallbackJitterMs: 4 }),
    { lossPct: null, jitterMs: 4, unmeasurable: false, poolTooSmall: true },
    "a pool under minimumPooledPackets must not fall back to the raw pooled loss");
  const { chooseOwnLinkQuality } = require("../web/js/adaptation-policy.js");
  assert.equal(chooseOwnLinkQuality(null, selectOwnLinkMeasurements(
    [{ lossPct: 0, receivedDelta: 1 }], { pooledLossPct: 7.5, pooledPackets: 1, fallbackJitterMs: 4 }
  ), 0).unmeasurable, false, "a too-small pool must not flag the own link unmeasurable (jitter kept by the app)");
  // The pool's size is unknown without pooledPackets (other callers), so the
  // pooled value still stands there.
  assert.equal(selectOwnLinkMeasurements([{ lossPct: 0, receivedDelta: 1 }], { pooledLossPct: 7.5 }).lossPct,
    7.5, "without a pool size, the pooled measurement is still the fallback");
  assert.equal(selectOwnLinkMeasurements([], { pooledLossPct: 3.3 }).lossPct, 3.3,
    "an empty stream list falls back to the pooled measurement");
  assert.equal(selectOwnLinkMeasurements([], { pooledLossPct: null }).lossPct, null,
    "unknown pooled loss stays unknown");
  assert.equal(selectOwnLinkMeasurements(undefined, {}).lossPct, null,
    "missing stream list without pooled loss yields null");
  // Two-person rooms: one stream means min == pooled, behavior unchanged.
  assert.equal(selectOwnLinkMeasurements([{ lossPct: 6.5, receivedDelta: 200 }], { pooledLossPct: 6.5 }).lossPct,
    6.5, "single-stream rooms keep the exact pooled value");
  // A qualifying stream without jitter keeps the caller's fallback jitter.
  assert.deepEqual(selectOwnLinkMeasurements(
    [{ lossPct: 0.1, receivedDelta: 200, jitterMs: null }], { pooledLossPct: 0.2, fallbackJitterMs: 70 }),
    { lossPct: 0.1, jitterMs: 70 },
    "a qualifying stream without jitter keeps the fallback jitter");

  // Jitter follows the same attribution rule: a congested remote sender's
  // arrival jitter is that sender's queueing, not my link.
  const jitterStreams = [
    { lossPct: 0.2, receivedDelta: 200, jitterMs: 180 },  // impaired sender
    { lossPct: 0.1, receivedDelta: 200, jitterMs: 12 },   // clean sender
    { lossPct: 0.3, receivedDelta: 200, jitterMs: 45 }
  ];
  assert.deepEqual(selectOwnLinkMeasurements(jitterStreams, { pooledLossPct: 1.1, fallbackJitterMs: 180 }),
    { lossPct: 0.1, jitterMs: 12 },
    "the cleanest stream's jitter proves my own path and overrides the first-stream fallback");
  assert.deepEqual(selectOwnLinkMeasurements(
    [{ lossPct: 0.1, receivedDelta: 2, jitterMs: 180 }], { pooledLossPct: 5, fallbackJitterMs: 90 }),
    { lossPct: 5, jitterMs: 90 },
    "an unqualified stream leaves both fallbacks in place");
  assert.deepEqual(selectOwnLinkMeasurements(
    [{ lossPct: 0.1, receivedDelta: 200, jitterMs: null }], { pooledLossPct: 0.2, fallbackJitterMs: 70 }),
    { lossPct: 0.1, jitterMs: 70 },
    "a qualifying stream without jitter keeps the fallback jitter");

  // A fluctuating room where a different sender is impaired in each window:
  // the clean receiver's own-link estimate stays keyed to its own path in
  // both windows because at least one stream still arrives cleanly.
  const firstFlapWindow = [
    { lossPct: 48, receivedDelta: 150 },  // sender A's congested uplink
    { lossPct: 0.3, receivedDelta: 200 }  // sender B still reaches me cleanly
  ];
  assert.equal(selectOwnLinkMeasurements(firstFlapWindow, { pooledLossPct: 24 }).lossPct,
    0.3, "the clean sender's stream carries the receiver's own-link loss in the first window");
  const secondFlapWindow = [
    { lossPct: 0.5, receivedDelta: 200 }, // sender A recovered
    { lossPct: 52, receivedDelta: 140 }   // sender B's uplink is now congested
  ];
  assert.equal(selectOwnLinkMeasurements(secondFlapWindow, { pooledLossPct: 26 }).lossPct,
    0.5, "when the impaired sender changes, the minimum still tracks the receiver's own path");

  // When the receiver's own link degrades instead, every stream degrades
  // with it and the minimum rises above the poor threshold — that is the
  // signal adaptation must react to.
  const ownDegradedFlapWindow = [
    { lossPct: 31, receivedDelta: 180 },
    { lossPct: 9.5, receivedDelta: 160 }
  ];
  assert.equal(selectOwnLinkMeasurements(ownDegradedFlapWindow, { pooledLossPct: 20 }).lossPct,
    9.5, "a degraded own link raises the minimum across all of the receiver's streams");
}

const fs = require("node:fs");
const path = require("node:path");
const appSource = fs.readFileSync(path.join(__dirname, "..", "web/js/app.js"), "utf8");
const styleSource = fs.readFileSync(path.join(__dirname, "..", "web/css/style.css"), "utf8");
const cameraStopStart = appSource.indexOf("async function disableCamera() {");
const cameraStopEnd = appSource.indexOf("\nlet sidebarFocusTrigger", cameraStopStart);
const cameraStopSource = appSource.slice(cameraStopStart, cameraStopEnd);
if (cameraStopStart < 0 || cameraStopEnd < 0 ||
    cameraStopSource.indexOf("localCameraTrack?.stop();") < 0 ||
    cameraStopSource.indexOf("localCameraTrack?.stop();") > cameraStopSource.indexOf("await detachPromise") ||
    !cameraStopSource.includes("stoppedSender.replaceTrack(null)") ||
    cameraStopSource.includes("cameraSender = undefined") ||
    cameraStopSource.includes("stoppedPeer.removeTrack(") ||
    cameraStopSource.includes("renegotiateLocalMedia()")) {
  throw new Error("camera capture must stop immediately while reusing its sender without renegotiation");
}
const cameraStartStart = appSource.indexOf("async function enableCameraOnce");
const cameraStartEnd = appSource.indexOf("\nasync function disableCamera()", cameraStartStart);
const cameraStartSource = appSource.slice(cameraStartStart, cameraStartEnd);
const cameraRenegotiationGuard = /if\s*\(\s*!cameraSenderNegotiated\s*&&\s*negotiate\s*\)\s*\{\s*await renegotiateLocalMedia\(\);\s*(?:if\s*\(\s*peer\s*!==\s*currentPeer\s*\)\s*throw new Error\("media connection changed"\);\s*)?cameraSenderNegotiated\s*=\s*true;\s*\}/;
if (cameraStartStart < 0 || cameraStartEnd < 0 ||
    !cameraStartSource.includes("cameraSender && cameraSenderPeer === currentPeer") ||
    !cameraStartSource.includes("await existingSender.replaceTrack(track)") ||
    !cameraRenegotiationGuard.test(cameraStartSource) ||
    !cameraStartSource.includes("cameraSenderNegotiated = true;") ||
    !cameraStartSource.includes("cameraSenderPeer = currentPeer;")) {
  throw new Error("camera re-enable must replace the track on the existing sender and negotiate only until that sender is established");
}
const videoDirectionStart = appSource.indexOf("function updateVideoTransceiverDirection(");
const videoDirectionEnd = appSource.indexOf("\nfunction setReceiveVideo(enabled)", videoDirectionStart);
const videoDirectionSource = appSource.slice(videoDirectionStart, videoDirectionEnd);
if (videoDirectionStart < 0 || videoDirectionEnd < 0 ||
    !videoDirectionSource.includes("cameraSender === targetTransceiver.sender") ||
    !videoDirectionSource.includes('"sendrecv" : "sendonly"') ||
    !appSource.includes("updateVideoTransceiverDirection(targetTransceiver);") ||
    !appSource.includes("updateVideoTransceiverDirection(videoTransceiver);")) {
  throw new Error("incoming-video and offer-collision direction updates must preserve a shared camera sender");
}
if (!appSource.includes("const selectedPair = selectedCandidatePair(report, reportStats);") ||
    !appSource.includes("const rttSample = selectedCandidatePairRTTSample(report, previousStats?.rttSample, reportStats);") ||
    !appSource.includes("values.rttMs = rttSample.rttMs;") ||
    !appSource.includes("packetCounters, videoPlayoutSamples, rttSample") ||
    appSource.includes("!selectedCandidatePair")) {
  throw new Error("connection metrics must derive RTT and capacity from selected ICE pair stats only");
}
if (!appSource.includes("holdPathRTT(pathRTTHold, values.rttMs,") ||
    !appSource.includes("updateConnectionMetrics(values, heldRTT.rttMs);")) {
  throw new Error("the connection readouts must hold the path round-trip time across a relay rotation's pair switch");
}
const policySource = fs.readFileSync(path.join(__dirname, "..", "web/js/adaptation-policy.js"), "utf8");
if (!appSource.includes("stepAdaptationLadder(") ||
    !policySource.includes("countLadderRecoverySamples(state.goodSamples") ||
    !policySource.includes("countLadderRecoverySamples(state.goodSamples, {\n    transportHealthy: sample.transportHealthy,\n    uplinkPoor\n  });")) {
  throw new Error("the ladder climb must count transport-healthy samples and hold during uplink degradation: a starved bandwidth estimate would otherwise strand users at a degraded level, and a saturated uplink would otherwise never step the camera down");
}
// The sender's own uplink loss must be sampled from the camera sender's
// outbound packet counters (delta-windowed, reset-safe) — inbound-rtp
// cannot see it, and without it a saturated-uplink sender pushes its
// camera at full bitrate into a queue dropping most of its packets
// (measured: ~90% drops on the severe tier, amplifying the audio blackout).
if (!appSource.includes("async function sampleCameraUplinkLoss()") ||
    !appSource.includes("cameraUplinkSamples.get(outbound.id)") ||
    !appSource.includes("packetLossPercentFromDeltas(lostDelta, sentDelta)")) {
  throw new Error("the camera sender's outbound packet counters must feed the uplink loss signal (inbound-rtp is blind to the sender's own uplink)");
}
// Loss is reported by the receiver: outbound-rtp has no packetsLost field, so
// reading it there silently disabled the signal.
if (!appSource.includes('stat.type === "remote-inbound-rtp"') ||
    !appSource.includes("remoteInbound.packetsLost") ||
    appSource.includes("outbound.packetsLost")) {
  throw new Error("uplink loss must come from the remote-inbound-rtp entry paired with the camera's outbound stream");
}
const ladderFunction = /function stepAdaptationLadder[\s\S]*?\n\}\n/.exec(policySource);
if (!ladderFunction ||
    !/climbBackoff\.tick\(\);\s*const threshold = climbBackoff\.threshold\(state\.level \+ 1\);\s*const transition = chooseAdaptationLevel\([\s\S]{0,200}threshold\s*\);/.test(ladderFunction[0]) ||
    !/transition\.reset === "poor"\) \{\s*climbBackoff\.noteStepDown\(uplinkPoor \|\| sample\.sendPathPoor, uplinkPoor\);\s*return \{ level: transition\.level, poorSamples: 0, goodSamples: 0, steady: null, reset: "poor" \};/.test(ladderFunction[0]) ||
    !/transition\.reset === "good"\) \{\s*climbBackoff\.noteClimb\(transition\.level\);\s*return \{ level: transition\.level, poorSamples: 0, goodSamples: 0, steady: null, reset: "good" \};/.test(ladderFunction[0]) ||
    !/ladder\.reset !== null\) \{\s*adaptationLevel = ladder\.level;\s*await applyProfile/.test(appSource)) {
  throw new Error("every ladder transition must clear both streaks and feed the climb backoff");
}
if (!/videoSuspendedAutomatically,\s*sentKbps\);/.test(appSource)) {
  throw new Error("the diagnostics loop must give what is sent beside the estimate");
}
if (!appSource.includes("rttBaselineMs: rttBaseline.observe(values.rttMs)") ||
    !appSource.includes("rttBaseline.reset();")) {
  throw new Error("the diagnostics loop must feed the RTT floor to the classifier and clear it when the session ends");
}
if (!appSource.includes("function enqueuePeerNegotiation(operation)") ||
    !appSource.includes("return renegotiationQueue.request();") ||
    !appSource.includes("renegotiationQueue?.answer();") ||
    !appSource.includes("renegotiationQueue?.fail(error);")) {
  throw new Error("local media renegotiation must wait for answers and preserve a recoverable operation queue");
}
if (!appSource.includes("if (generation !== socketGeneration || peer !== sharePeer) throw new Error(\"media connection changed\");") ||
    !appSource.includes("Screen share stopped; media renegotiation failed.") ||
    !appSource.includes("if (screenShareStartPromise) return screenShareStartPromise;") ||
    !appSource.includes('localScreenTrack.addEventListener("ended", () => {')) {
  throw new Error("screen share must serialize start/stop, clean up ended capture, and report renegotiation failures");
}
if (!appSource.includes("const currentPeer = new RTCPeerConnection(meetingPeerConfiguration(selectedICEServers, selectedICEPolicy));\n  restartRequested = false;")) {
  throw new Error("new WebRTC generations must reset ICE restart state");
}
for (const behavior of [
  "config.ice_transport_policy",
  "config.simulcast_enabled === true",
  '["low", "medium", "high"].map((rid, index) => ({',
  "planCameraSimulcast(settings.width, settings.height)",
  "message.camera_layer = cameraLayer",
  "cameraPacketLossPct",
  "cameraDroppedFramesPct"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`simulcast configuration or layer adaptation is missing: ${behavior}`);
  }
}
// The profile pass, the post-negotiation reconcile and the pause/resume write
// all refit the camera's layers through fitCameraSimulcastEncodings; only the
// first offer's encodings read the plan directly (B12).
for (const name of ["async function doApplyProfile(", "function reconcileCameraSimulcast(", "async function writeSenderEncodingActive("]) {
  const start = appSource.indexOf(name);
  const body = start >= 0 ? appSource.slice(start, appSource.indexOf("\n}\n", start)) : "";
  if (!body.includes("fitCameraSimulcastEncodings(parameters.encodings, {")) {
    throw new Error(`${name.replace(/\($/, "")} must fit every camera layer (active, scale, bitrate) from one plan`);
  }
}
if ((appSource.match(/planCameraSimulcast\(/g) || []).length !== 1) {
  throw new Error("only the first offer's encodings may read planCameraSimulcast directly; every refit goes through fitCameraSimulcastEncodings");
}
if (!/setConnection\("fair", "Reconnecting"(?:, \{[^}]*\})?\);/.test(appSource) ||
    !/setConnection\("poor", "Offline"(?:, \{[^}]*\})?\);/.test(appSource)) {
  throw new Error("signaling disconnects must be visible in the connection indicator");
}
if (!appSource.includes('mic.setAttribute("aria-pressed", String(audioAvailable && audioTrack.enabled));') ||
    !appSource.includes('receiveVideo.setAttribute("aria-pressed", String(enabled));') ||
    !appSource.includes('screen.setAttribute("aria-pressed", String(Boolean(screenStream)));')) {
  throw new Error("meeting controls must expose their current toggle state");
}
if (!appSource.includes("screen.disabled = !screenShareEnabled || !screenCaptureSupported || ownedByOther || Boolean(audioOnly?.checked);") ||
    appSource.includes("screen.disabled = false;")) {
  throw new Error("disabled screen sharing must remain disabled after UI refresh");
}
if (!appSource.includes('const screenCaptureSupported = typeof navigator.mediaDevices?.getDisplayMedia === "function";') ||
    !appSource.includes("screen.hidden = !screenCaptureSupported;") ||
    !appSource.includes("mobileScreen.hidden = screen.hidden;")) {
  throw new Error("screen share controls must be hidden where getDisplayMedia is unavailable");
}
{
  const screenUIBody = appSource.match(/function updateScreenShareUI\(\) \{([\s\S]*?)\n\}/)?.[1] || "";
  if (!screenUIBody.includes("mobileScreen.disabled = screen.disabled;") ||
      !screenUIBody.includes('mobileScreen.setAttribute("aria-pressed", screen.getAttribute("aria-pressed"));') ||
      !/mobileScreen(Label)?\.textContent = /.test(screenUIBody)) {
    throw new Error("the phone Share screen quick action must mirror the toolbar share state");
  }
  const receiveVideoBody = appSource.match(/function setReceiveVideo\(enabled\) \{([\s\S]*?)\n\}/)?.[1] || "";
  if (!receiveVideoBody.includes("setReceiveVideoControlLabel(mobileReceiveVideo, enabled);")) {
    throw new Error("the phone incoming-video quick action must follow the incoming-video state");
  }
  const leaveBody = appSource.match(/leave\.addEventListener\("click", \(\) => \{([\s\S]*?)\n\}\);/)?.[1] || "";
  if (!/if \(document\.fullscreenElement\) document\.exitFullscreen\(\)\.catch/.test(leaveBody)) {
    throw new Error("leaving must exit full screen so the ended page is visible");
  }
}
if (!/\.device-preview\s*\{[^}]*transform:\s*scaleX\(-1\);[^}]*\}/s.test(styleSource) ||
    !/\.meeting-layout-host video\.local-camera-preview\s*\{[^}]*transform:\s*scaleX\(-1\);[^}]*\}/s.test(styleSource) ||
    !/\.meeting-layout-host video\.remote-camera-preview\s*\{[^}]*transform:\s*scaleX\(-1\);[^}]*\}/s.test(styleSource) ||
    !appSource.includes("setLocalVideoMirror(true);") ||
    !appSource.includes("setLocalVideoMirror(false);") ||
    !appSource.includes("updateVideoOrientation(previousScreenShareOwner);") ||
    !appSource.includes("updateVideoOrientation(screenShareOwner);")) {
  throw new Error("device and participant camera previews should be mirrored without changing self-view or screen shares");
}
// The Settings preview follows the camera's facing, and reassigning the
// same stream would reload it on every control refresh.
if (/\.settings-preview\s*\{[^}]*transform:/.test(styleSource) ||
    !/\.settings-preview--mirrored\s*\{[^}]*transform:\s*scaleX\(-1\);[^}]*\}/.test(styleSource) ||
    !appSource.includes('settingsPreview.classList.toggle("settings-preview--mirrored", cameraFlip.shouldMirror(localCameraFacing()));') ||
    !appSource.includes("if (settingsPreview.srcObject !== next) settingsPreview.srcObject = next;") ||
    /settingsPreview\.srcObject = (?!next;)/.test(appSource)) {
  throw new Error("the Settings preview must mirror only a front camera and keep its stream across control refreshes");
}
if (!appSource.includes('const streamPrefix = "slowmeet-";') ||
    !appSource.includes('return track.id?.split("|")[0] || "";') ||
    !appSource.includes("const stream = new MediaStream();") ||
    !appSource.includes("let participantID = remoteParticipantID(streams, identity);") ||
    !appSource.includes("element.video.play().catch(() => {});")) {
  throw new Error("remote video tracks must resolve and start playback");
}
const indexSource = fs.readFileSync(path.join(__dirname, "..", "web/index.html"), "utf8");
if (!indexSource.includes('id="audio-only" type="checkbox" autocomplete="off"') ||
    indexSource.includes('id="audio-only" type="checkbox" checked')) {
  throw new Error("protect-audio toggle must default to off");
}
// The audio upload quality picker offers exactly the choices the policy knows,
// Automatic first, and app.js applies it to the audio senders alone.
const audioUploadSelect = indexSource.match(/<select id="audio-upload-quality"[^>]*>(.*?)<\/select>/);
const audioUploadValues = audioUploadSelect
  ? [...audioUploadSelect[1].matchAll(/<option value="([^"]+)"/g)].map((match) => match[1])
  : [];
if (JSON.stringify(audioUploadValues) !== JSON.stringify(["auto", ...Object.keys(audioUploadQualityBitrates)])) {
  throw new Error(`audio upload quality options must be auto plus the policy levels, got ${audioUploadValues}`);
}
if (!appSource.includes("resolveAudioUploadBitrate(selectedAudioUploadQuality, profileAudioBitrate, hostLimits.maxAudioBitrate)") ||
    !appSource.includes('writeStoredValue("meeting.audioUploadQuality", value);') ||
    !appSource.includes("{ audioOnly: true }")) {
  throw new Error("audio upload quality must resolve the audio cap, persist, and apply to audio senders only");
}
const sidebarPosition = indexSource.indexOf('id="meeting-sidebar"');
const stagePosition = indexSource.indexOf('<section class="stage-panel"');
if (sidebarPosition < 0 || stagePosition < 0 || sidebarPosition > stagePosition) {
  throw new Error("meeting sidebar must precede the participant stage");
}
for (const behavior of [
  'const brandBar = document.querySelector(".brand-bar");',
  "brandBar.hidden = true;",
  "brandBar.hidden = false;",
  "let cameraRequested = false;",
  "runDeviceTest",
  "attachSpeakerAnalyzer",
  "is-speaking"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`meeting media behavior is missing: ${behavior}`);
  }
}
for (const element of [
  'id="test-media"',
  'id="device-preview"',
  'id="test-camera"',
  'id="test-microphone"',
  'id="stop-media-test"'
]) {
  if (!indexSource.includes(element)) {
    throw new Error(`device test element is missing: ${element}`);
  }
}
for (const element of [
  'id="connection-popover"',
  'id="popover-stat-rtt"',
  'id="connection-popover-controls"'
]) {
  if (!indexSource.includes(element)) {
    throw new Error(`connection details element is missing: ${element}`);
  }
}
if (appSource.includes('if (setupStream.getTracks().length === 0) throw new Error("No microphone is available");')) {
  throw new Error("joining must continue when the microphone is unavailable");
}
if (!appSource.includes("if (localStream.getAudioTracks().length) attachLocalMicrophoneAnalyzer();")) {
  throw new Error("local speaker analysis must be skipped without an audio track");
}
for (const behavior of [
  "setConnectionPopoverOpen",
  "syncConnectionPopoverStats",
  "connectionPopover?.hidden !== false"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`connection details behavior is missing: ${behavior}`);
  }
}
if (!indexSource.includes('id="mic" type="button" aria-pressed="false"') ||
    !indexSource.includes('id="camera" type="button" aria-pressed="false"')) {
  throw new Error("microphone and camera must start disabled by default");
}
for (const style of [
  "--lm-header: #151b22",
  "--lm-stage: #0b0f13",
  "--lm-surface-hover: #27313d",
  "--lm-control-size: 52px",
  "--lm-toolbar-height: 72px",
  ".meeting-toolbar",
  ".toolbar-primary",
  ".toolbar-secondary",
  ".toolbar-spacer { flex: 1 1 8px; min-width: 8px; }",
  ".toolbar-session",
  "overflow: visible",
  "--lm-z-backdrop: 1200",
  "--lm-z-rail: 1300",
  "[data-tooltip]::after",
  "@container toolbar (max-width: 760px)",
  "@media (max-width: 680px)",
  "max-height: calc(100dvh - 52px - var(--lm-toolbar-height))",
  "transform: translateY(100%)"
]) {
  if (!styleSource.includes(style)) {
    throw new Error(`responsive meeting layout style is missing: ${style}`);
  }
}
for (const style of [
  ".meeting-shell.sidebar-open .meeting-sidebar",
  ".sidebar-backdrop",
  ".participant-grid li.is-speaking",
  ".participant-grid li.is-disconnected",
  ".participant-grid li[data-sharing=\"true\"]",
  ".participant-mic",
  ".chat-messages:empty::before",
  "aspect-ratio: 16 / 9",
  "background: rgba(13, 16, 20, .84)",
  "backdrop-filter: none",
  "inset-inline-start: 12px",
  "inset-block-end: 12px",
  ".participant-you",
  ".participant-menu-trigger",
  "z-index: var(--lm-z-menu)"
]) {
  if (!styleSource.includes(style)) {
    throw new Error(`meeting state style is missing: ${style}`);
  }
}
for (const style of [
  'data-count="8"',
  "grid-template-columns: repeat(var(--layout-columns, 1), minmax(0, 1fr))",
  "aspect-ratio: 16 / 9 !important",
  "scrollbar-width: thin",
  "-webkit-overflow-scrolling: touch",
  ".toolbar-primary",
  ".toolbar-secondary",
  ".toolbar-session",
  "data-columns=\"1\"",
  "data-columns=\"2\"",
  "grid-template-rows: none !important",
  "grid-auto-rows: max-content !important",
  "data-pinned-count=\"1\"][data-unpinned-count=\"3\"] > .layout-filmstrip",
  "grid-template-rows: repeat(2, 120px)",
  "height: 120px !important",
  ".layout-main > .participant-tile.is-speaking",
  ".layout-filmstrip > .participant-tile.is-speaking",
  "border: 2px solid var(--lm-accent)",
  "align-content: start",
  "@media (max-width: 700px)",
  "overflow: hidden"
]) {
  if (!styleSource.includes(style)) {
    throw new Error(`responsive meeting layout style is missing: ${style}`);
  }
}
if (!appSource.includes("maxColumns: 0") ||
    !appSource.includes("minTileWidth: Math.min(180, Math.max(160, bounds.width / 2.6))")) {
  throw new Error("runtime participant layout must use a readable mobile minimum tile width");
}
for (const behavior of [
  "video.hidden = true",
  "updateParticipantVideoVisibility(element)",
  "element.micIndicator.hidden = audioOn",
  "element.pausedChip.hidden = !videoPaused",
  "videoStage.append(avatar, video, pausedChip, stalledChip, quality, handIndicator)",
  "video_paused: videoPaused"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`self-contained participant tile behavior is missing: ${behavior}`);
  }
}
for (const behavior of [
  "video_paused",
  "videoSuspendedAutomatically",
  "setVideoSending(false, true)",
  "participantForInboundStat",
  "setParticipantQualityFromSample(element, id, classifyParticipantQuality",
  "stabilizeParticipantQuality(",
  "trackIdentifier",
  "packetsLost",
  "normalizePacketCounter(stat.packetsLost)",
  "packetCounterDeltas(previous, current)",
  "packetLossPercentFromDeltas(",
  "packet_loss10: normalizePacketLoss10(values.packetLoss)"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`bandwidth status behavior is missing: ${behavior}`);
  }
}
for (const behavior of [
  "availableOutgoingBitrate",
  "relayProtocol",
  "set_video_subscriptions",
  "camera_participant_ids",
  "receiveVideoEnabled ? visibleCameraIDs : []",
  "shouldPauseVideo"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`constrained-network behavior is missing: ${behavior}`);
  }
}
for (const style of [
  ".participant-video-paused",
  "rgba(251,191,36,.9)",
  ".participant-quality",
  'data-quality="good"',
  'data-quality="degraded"',
  'data-quality="poor"'
]) {
  if (!styleSource.includes(style)) {
    throw new Error(`bandwidth status style is missing: ${style}`);
  }
}
for (const behavior of [
  "remoteParticipantCount",
  "participantPageSize = 9",
  "updateParticipantPagination",
  "participantPagePrevious",
  "dataset.remoteCount"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`participant pagination behavior is missing: ${behavior}`);
  }
}
// The self-view is an ordinary grid cell until someone else is on the stage,
// when it floats over the stage (is-floating-self). Moving and resizing it
// with keys may be promised, announced or swallow keys only while it floats.
if (!/const selfView = element\.item\.classList\.contains\("is-floating-self"\) &&\s*!element\.item\.classList\.contains\("is-stage-focused"\)\s*\? " Self-view\. Use arrow keys to move it, plus and minus to resize it\."/.test(appSource) ||
    appSource.split("Use arrow keys to move it").length !== 2) {
  throw new Error("the key hint must be announced only while the self-view floats");
}
if (!/if \(!item\.classList\.contains\("is-floating-self"\) \|\| item\.classList\.contains\("is-stage-focused"\)\) return;\s*\/\/[^\n]*\n\s*if \(event\.ctrlKey \|\| event\.metaKey \|\| event\.altKey\) return;\s*const sizeStep = /.test(appSource) ||
    appSource.split("moveSelfViewPosition(").length !== 2 || appSource.split("stepSelfViewSize(").length !== 2) {
  throw new Error("arrow, plus and minus keys must act on the self-view only while it floats, and leave browser shortcuts alone");
}
if (!/const floatingSelf = selfViewFloats && participantID === localParticipantID;[\s\S]{0,400}?if \(focusChanged && floatingSelf\) \{\s*if \(focused\) element\.item\.removeAttribute\("aria-keyshortcuts"\);/.test(appSource)) {
  throw new Error("leaving the expanded view must restore the key shortcuts only on a floating self-view");
}
if (!/const floatingSelf = element\.item\.classList\.contains\("is-floating-self"\) &&\s*!element\.item\.classList\.contains\("is-stage-focused"\);/.test(appSource) ||
    !appSource.includes("if (participantMenuSizeGroup) participantMenuSizeGroup.hidden = !floatingSelf;") ||
    !/participantMenuSizes\.forEach\(\(button\) => \{\s*button\.hidden = !floatingSelf;/.test(appSource) ||
    !appSource.includes('action === "self-size" && owner.item.classList.contains("is-floating-self")') ||
    !appSource.includes('if (!trigger || !item.classList.contains("is-floating-self") || item.classList.contains("is-stage-focused")) return;') ||
    !appSource.includes('closest?.(".participant-tile.is-floating-self")')) {
  throw new Error("resizing and dragging the self-view must be offered only while it floats");
}
const markLocalSource = appSource.slice(appSource.indexOf("function markLocalParticipant("), appSource.indexOf("function selfViewPositionOf("));
if (!markLocalSource || markLocalSource.includes("aria-keyshortcuts")) {
  throw new Error("the self-view must not promise arrow keys before it floats");
}
if (appSource.split('setAttribute("aria-keyshortcuts", "ArrowUp ArrowDown ArrowLeft ArrowRight Plus -")').length !== 3 ||
    !/if \(floats && stageFocusParticipantID !== localParticipantID\) \{\s*local\.item\.setAttribute\("aria-keyshortcuts", "ArrowUp ArrowDown ArrowLeft ArrowRight Plus -"\);/.test(appSource)) {
  throw new Error("the move and resize key shortcuts must be advertised only while the self-view floats");
}
for (const behavior of [
  "id=\"participant-menu\"",
  "participant-menu-trigger",
  "meetingLayoutHost.addEventListener(\"click\"",
  "setPinnedParticipant",
  "data-action=\"pin\"",
  "data-action=\"self-view\"",
  "ArrowDown",
  "Home",
  "Participant actions"
]) {
  if (!appSource.includes(behavior) && !indexSource.includes(behavior)) {
    throw new Error(`participant tile menu behavior is missing: ${behavior}`);
  }
}
if (appSource.includes("participants.addEventListener(\"click\"")) {
  throw new Error("participant menu delegation must include pinned and screen-share layouts");
}
for (const behavior of [
  "cameraQualityPresets",
  "meeting.cameraQuality",
  "cameraConstraintsForQuality",
  "selectedCameraQuality",
  "getVideoTracks",
  "hasCameraTrack",
  "updateParticipantAriaLabel",
  "item.tabIndex = 0",
  "participantFocusStatus"
]) {
  if (!appSource.includes(behavior) && !indexSource.includes(behavior)) {
    throw new Error(`production edge-case behavior is missing: ${behavior}`);
  }
}
for (const behavior of [
  "const isFormField = event.target.matches(\"input, textarea, select\");",
  "if (event.key === \"Escape\")",
  "if (event.key === \"Tab\" && railsAreModal() && meeting.classList.contains(\"sidebar-open\"))",
  "connection.setAttribute(\"aria-expanded\", \"true\");",
  "cameraRequested = false;",
  "!audioOnly?.checked",
  "preserveAutomaticSuspension",
  "sharingLocal"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`interaction hardening behavior is missing: ${behavior}`);
  }
}
for (const element of [
  'id="camera-quality"',
  'id="participant-pagination"',
  'id="participant-page-previous"',
  'id="participant-page-next"',
  'id="participant-focus-status"',
  'id="participants" class="participant-grid" data-count="0" tabindex="-1"'
]) {
  if (!indexSource.includes(element)) {
    throw new Error(`production edge-case element is missing: ${element}`);
  }
}
if (!indexSource.includes('id="chat" type="button" aria-controls="chat-rail"')) {
  throw new Error("chat toggle must identify the controlled rail");
}
for (const element of [
  'class="controls meeting-toolbar"',
  'class="toolbar-primary"',
  'class="toolbar-secondary"',
  'class="toolbar-spacer"',
  'class="toolbar-session"',
  'aria-label="Turn off incoming video"',
  'aria-describedby="incoming-video-help"',
  'id="incoming-video-help"',
  'id="more-state-badge"'
]) {
  if (!indexSource.includes(element)) {
    throw new Error(`meeting UI accessibility or priority structure is missing: ${element}`);
  }
}
for (const behavior of [
  "participant-you",
  "element.youBadge.hidden = false",
  "(You)",
  'setMeasuredConnection("fair", "Unstable connection")',
  'setMeasuredConnection("poor", "Unstable connection")',
  '(values.rttMs != null && values.rttMs > 200) || (lossKnown && values.packetLoss >= 4)',
  'button.dataset.receiveVideo = enabled ? "on" : "off"',
  "setMoreIncomingVideoState(enabled)",
  'updateControlLabel(chatToggle, open ? "Close chat" : "Open chat")',
  'chatRail.setAttribute("aria-hidden", "false")',
  'chatRail.setAttribute("aria-hidden", "true")',
  "function setStatValue(element, value)",
  "function mediaAccessMessage(kind, error)",
  'setJoinStatus("Joining meeting…")',
  'setJoinStatus(errorText, "error")',
  'setJoinStatus("Unable to connect.", "error")',
  'addChatSystem("Message could not be sent. Try again.")'
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`meeting state semantics are missing: ${behavior}`);
  }
}
// Join-form failures must read as errors: the in-meeting 11px dim status
// style stays inside the meeting shell instead of overriding the join form.
if (!/\.status-message\[data-level="error"\] \{ color: var\(--danger\); \}/.test(styleSource)) {
  throw new Error("join-form errors must be styled with the danger colour");
}
if (/(^|\n)\.status-message \{ color: var\(--lm-text-dim\)/.test(styleSource)) {
  throw new Error("the in-meeting status style must be scoped to .meeting-shell");
}
if (!/localParticipantID = participant\.id;\s+markLocalParticipant\(participant\.id\);\s+updateParticipantPagination\(\);/.test(appSource)) {
  throw new Error("local participant setup must mark the participant before refreshing pagination");
}
for (const behavior of [
  "speakerThresholdDb = -45",
  "speakerStartHoldMs = 200",
  "speakerStopHoldMs = 300",
  "pendingSpeakerStates",
  "flushSpeakerStates",
  "setSpeakerState(participantID, false, true)"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`active-speaker smoothing is missing: ${behavior}`);
  }
}
for (const style of [
  "transition: box-shadow 150ms ease",
  "participant-grid li.participant-tile { transition: none !important; }"
]) {
  if (!styleSource.includes(style)) {
    throw new Error(`active-speaker motion style is missing: ${style}`);
  }
}
if (!/#meeting-layout-host > #self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \{[^}]*position: absolute;/.test(styleSource)) {
  throw new Error("the self-view must float out of the grid beside remote tiles");
}
// Place and size styles exist only for the floating self-view: every rule
// that sets one of its variables or reads its size is a float-layer rule.
const selfFloatRules = styleSource.match(/[^{}]*\{[^{}]*(?:--self-float-[a-z-]+\s*:|data-self-size)[^{}]*\}/g) || [];
const selfSizeSelectors = styleSource.match(/^#.*\[data-self-size="[a-z]+"\].*\{/gm) || [];
const floatingTile = /#self-float-layer > \.participant-tile[^\s,]*:not\(\.is-stage-focused\)$/;
if (styleSource.includes("--pip-inset") || styleSource.includes("data-pip-position") ||
    selfFloatRules.length < 8 || selfSizeSelectors.length !== 2 ||
    selfFloatRules.some((rule) => rule.slice(0, rule.indexOf("{")).replace(/\/\*[^]*?\*\//g, "").split(",")
      .some((selector) => !floatingTile.test(selector.trim())))) {
  throw new Error("self-view place and size styles must apply only to the floating self-view");
}
for (const style of [
  ".participant-pagination",
  ".participant-tile[hidden]",
  ".participant-tile.is-focused",
  "env(safe-area-inset-bottom)",
  "min-width: 44px",
  "@media (max-width: 400px)",
  ".participant-grid[data-count=\"7\"]",
  "min-height: 0"
]) {
  if (!styleSource.includes(style)) {
    throw new Error(`production edge-case style is missing: ${style}`);
  }
}
for (const style of [
      ".meeting-layout-host[data-layout-mode=\"grid\"] > .participant-grid",
      ".meeting-layout-host[data-layout-mode=\"grid\"] > .participant-grid > .participant-tile",
      ".meeting-layout-host[data-layout-mode=\"grid\"] > .participant-grid > .participant-tile.is-local",
      ".meeting-layout-host[data-layout-mode=\"grid\"] > .participant-grid.has-remote > .participant-tile.is-local",
      "overflow-y: auto",
      "aspect-ratio: 16 / 9",
      "inset-inline: auto",
      "inset-block: auto",
      "inset-inline-start: auto",
      "inset-inline-end: auto",
      "inset-block-start: auto",
      "inset-block-end: auto"
    ]) {
  if (!styleSource.includes(style)) {
    throw new Error(`narrow grid width behavior is missing: ${style}`);
  }
}
for (const behavior of [
  "sendChatMessage",
  "message.type === \"chat_message\"",
  "emoji_reaction",
  "renderReaction",
  "insertChatEmoji",
  "reactionEmojiSet",
  "chat-message--own",
  "chat-message__meta",
  "unreadMessages"
]) {
  if (!appSource.includes(behavior) && !indexSource.includes(behavior)) {
    throw new Error(`chat behavior is missing: ${behavior}`);
  }
}
for (const element of [
  'id="reactions"',
  'id="reaction-picker"',
  'id="reaction-overlay"',
  'id="chat-emoji"',
  'id="chat-emoji-picker"',
  'aria-live="polite"'
]) {
  if (!indexSource.includes(element)) throw new Error(`emoji UI contract is missing: ${element}`);
}
const reactionClassMatch = appSource.match(/reaction\.className\s*=\s*["']([^"']+)["']/);
if (!reactionClassMatch) throw new Error("reaction renderer class is missing");
const reactionStyleSelector = new RegExp("\\." + reactionClassMatch[1] + "\\s*\\{");
if (!reactionStyleSelector.test(styleSource)) {
  throw new Error(`reaction style is missing for renderer class: ${reactionClassMatch[1]}`);
}
for (const style of [
  ".reaction-overlay",
  "@media (prefers-reduced-motion: reduce)",
  ".emoji-picker--toolbar",
  ".emoji-picker--chat"
]) {
  if (!styleSource.includes(style)) throw new Error(`emoji style is missing: ${style}`);
}
for (const style of [
  ".chat-rail.is-open",
  "width: 100%; height: 60dvh",
  "background: rgba(59,130,246,.12)",
  "background: rgba(255,255,255,.06)",
  "max-width: 280px"
]) {
  if (!styleSource.includes(style)) {
    throw new Error(`chat rail style is missing: ${style}`);
  }
}
for (const style of [
  ".meeting-content {\n  display: contents;",
  "@media (max-width: 900px) {\n  .meeting-shell.has-rail { grid-template-columns: minmax(0, 1fr); }",
  ".meeting-sidebar,\n.chat-rail {\n  min-width: 0;\n  width: 100%;"
]) {
  if (!styleSource.includes(style)) {
    throw new Error(`responsive shell geometry contract is missing: ${style}`);
  }
}
if (styleSource.includes(".meeting-content {\n  min-height: 0;\n  display: grid;")) {
  throw new Error("meeting content must not create a competing panel grid");
}
for (const control of ["mic", "camera", "receive-video", "screen"]) {
  if (!indexSource.includes(`id="${control}"`) ||
      !indexSource.includes(`id="${control}" type="button" aria-pressed="`)) {
    throw new Error(`${control} control must declare an initial pressed state`);
  }
}
if (indexSource.includes("control-button__label") ||
    appSource.includes("setControlLabel")) {
  throw new Error("meeting controls should use their direct button labels");
}

{
  // Camera loss on this download is discounted by each camera sender's uplink
  // report, so two bad senders do not step the one camera layer down for every
  // tile. Sender losses 0, 8 and 12 % with the same inbound loss (the download
  // itself is clean): the raw camera pool reads 6.7 %, the discounted loss 0 %.
  const { cameraStreamsLossPct, senderUplinkForStream } = require("../web/js/adaptation-policy.js");
  const senderReports = new Map([
    ["a", { videoLossPct: 0, audioLossPct: 0, jitterMs: 0, audioJitterMs: 0 }],
    ["b", { videoLossPct: 8, audioLossPct: 8, jitterMs: 0, audioJitterMs: 0 }],
    ["c", { videoLossPct: 12, audioLossPct: 12, jitterMs: 0, audioJitterMs: 0 }]
  ]);
  const senderUplink = (participantID, stream) => senderUplinkForStream(senderReports.get(participantID), stream);
  const cameraStream = (participantID, lost, received) => ({
    participantID, kind: "video", role: "camera", lossPct: packetLossPercentFromDeltas(lost, received),
    receivedDelta: received, jitterMs: 3
  });
  const cameraStreams = [
    cameraStream("a", 0, 200),
    cameraStream("b", 16, 184),
    cameraStream("c", 24, 176),
    // The lossiest sender's screen share is not the camera and must not count.
    { participantID: "c", kind: "video", role: "screen", lossPct: 30, receivedDelta: 200, jitterMs: 3 }
  ];
  // 40 lost of the 600 packets the three camera senders sent (560 received).
  const rawCameraPool = packetLossPercentFromDeltas(40, 560);
  if (rawCameraPool !== 6.7) throw new Error("the raw camera pool for this fixture must read 6.7 %");
  const discountedCameraLoss = cameraStreamsLossPct(cameraStreams, senderUplink, rawCameraPool);
  if (discountedCameraLoss === null || discountedCameraLoss >= 5) {
    throw new Error(`camera loss must be discounted by the senders' uplink reports, got ${discountedCameraLoss}`);
  }
  const { cameraLayerLossPct } = require("../web/js/adaptation-policy.js");
  let rawLayer = { layer: "high", poorSamples: 0, goodSamples: 0 };
  let discountedLayer = { layer: "high", poorSamples: 0, goodSamples: 0 };
  for (let tick = 0; tick < 2; tick += 1) {
    rawLayer = chooseCameraLayer(rawLayer.layer, rawLayer.poorSamples, rawLayer.goodSamples, rawCameraPool, null);
    discountedLayer = chooseCameraLayer(
      discountedLayer.layer,
      discountedLayer.poorSamples,
      discountedLayer.goodSamples,
      cameraLayerLossPct({ source: "estimate", lossPct: 0 }, discountedCameraLoss),
      null
    );
  }
  if (rawLayer.layer !== "medium" || discountedLayer.layer !== "high") {
    throw new Error("two bad camera senders must not step a good receiver's camera layer down");
  }
  // Every camera sender near an outage leaves the camera unmeasurable: no
  // figure, so the server's measurement decides, as for the own-link estimate.
  if (cameraStreamsLossPct(
    [{ participantID: "d", kind: "video", role: "camera", lossPct: 80, receivedDelta: 200, jitterMs: 3 }],
    () => ({ lossPct: 75, jitterMs: 0 }),
    20
  ) !== null) {
    throw new Error("camera senders near an outage must leave the camera loss unmeasured");
  }
}

{
  const assert = require("node:assert/strict");
  const { senderUplinkForStream } = require("../web/js/adaptation-policy.js");
  // Both senders near an outage, a third peer silent: their few surviving
  // packets are too small to measure, and each small stream belongs to a
  // sender whose uplink loses 2 % or more. The raw pool (4 lost of 10 here, the
  // senders' own upload loss) must not become the own-link loss, which would
  // pause a good participant's camera. Unmeasurable, the verdict falls to the
  // server's measurement and the round trip.
  const outagePeers = new Map([
    ["a", { videoLossPct: 72, audioLossPct: 72, jitterMs: 0, audioJitterMs: 0 }],
    ["b", { videoLossPct: 80, audioLossPct: 80, jitterMs: 0, audioJitterMs: 0 }]
  ]);
  const outageUplink = (id, stream) => senderUplinkForStream(outagePeers.get(id), stream);
  assert.deepEqual(selectOwnLinkMeasurements([
    { participantID: "a", kind: "video", lossPct: 60, receivedDelta: 4, jitterMs: 3 },
    { participantID: "b", kind: "audio", lossPct: 50, receivedDelta: 4, jitterMs: 3 },
    { participantID: "c", kind: "video", lossPct: null, receivedDelta: 0, jitterMs: null }
  ], { pooledLossPct: 40, pooledPackets: 10, fallbackJitterMs: 3, senderUplink: outageUplink }),
  { lossPct: null, jitterMs: 3, unmeasurable: true, poolTooSmall: true },
  "both senders near an outage plus a silent peer: the pooled 40 % must not be the own loss");
  // A too-small stream from a sender on a near-clean uplink (1 %) proves
  // nothing against the pool: the pooled value still stands, with its packets.
  const cleanUplink = (id, stream) => senderUplinkForStream({ videoLossPct: 1, audioLossPct: 1, jitterMs: 0, audioJitterMs: 0 }, stream);
  assert.equal(selectOwnLinkMeasurements([
    { participantID: "a", kind: "video", lossPct: 0, receivedDelta: 2, jitterMs: 3 }
  ], { pooledLossPct: 3.4, pooledPackets: 60, senderUplink: cleanUplink }).lossPct, 3.4,
  "a too-small stream from a sender under 2 % uplink loss keeps the pooled fallback");
  // A pool of fewer than 20 packets is unmeasurable even when no stream is
  // small or near an outage.
  assert.equal(selectOwnLinkMeasurements([], { pooledLossPct: 25, pooledPackets: 19 }).lossPct, null,
    "an empty stream list with a pool under 20 packets is unmeasurable");
  assert.equal(selectOwnLinkMeasurements([], { pooledLossPct: 25, pooledPackets: 20 }).lossPct, 25,
    "an empty stream list with a pool of 20 packets keeps the pooled measurement");
}

{
  // Camera frame drops for the layer decision: only senders whose uplink
  // loses under 2 % speak for this download. Two bad senders (8 % and 12 %,
  // 20 % of frames dropped each) and a good one (none dropped) read as 0 %;
  // the raw sum would read 13.3 % and step the shared layer down.
  const assert = require("node:assert/strict");
  const { cameraDropPctForLayer, senderUplinkForStream } = require("../web/js/adaptation-policy.js");
  const reports = new Map([
    ["good", { videoLossPct: 0, audioLossPct: 0, jitterMs: 0, audioJitterMs: 0 }],
    ["bad-1", { videoLossPct: 8, audioLossPct: 8, jitterMs: 0, audioJitterMs: 0 }],
    ["bad-2", { videoLossPct: 12, audioLossPct: 12, jitterMs: 0, audioJitterMs: 0 }]
  ]);
  const uplink = (id, stream) => senderUplinkForStream(reports.get(id), stream);
  const perSender = [
    { participantID: "good", droppedDelta: 0, decodedDelta: 100 },
    { participantID: "bad-1", droppedDelta: 20, decodedDelta: 80 },
    { participantID: "bad-2", droppedDelta: 20, decodedDelta: 80 }
  ];
  assert.equal(cameraDropPctForLayer(perSender, uplink), 0,
    "two bad senders' drops must not count against the good receiver's camera layer");
  assert.equal(cameraDropPctForLayer(perSender.slice(0, 2), uplink), 0,
    "one bad sender is excluded too, leaving the good sender's clean frames");
  assert.equal(cameraDropPctForLayer(perSender, null), 13.3,
    "without uplink reports every sender counts (the pooled rate)");
  assert.equal(cameraDropPctForLayer(
    [{ participantID: "bad-1", droppedDelta: 20, decodedDelta: 80 }, { participantID: "bad-2", droppedDelta: 20, decodedDelta: 80 }],
    uplink
  ), null, "all senders on bad uplinks leave no drop information: null");
  assert.equal(cameraDropPctForLayer([{ participantID: "x", droppedDelta: 10, decodedDelta: 90 }], () => null), 10,
    "an unknown uplink counts as good");
  assert.equal(cameraDropPctForLayer([
    { participantID: "unknown", droppedDelta: 10, decodedDelta: 90 },
    { participantID: "bad-2", droppedDelta: 50, decodedDelta: 50 }
  ], uplink), 10, "an unreported sender counts while a reported bad one does not");
  assert.equal(cameraDropPctForLayer([], uplink), null, "no sender deltas: null");
  assert.equal(cameraDropPctForLayer(undefined, uplink), null, "missing deltas: null");
  assert.equal(cameraDropPctForLayer([{ participantID: "good", droppedDelta: -5, decodedDelta: 100 }], uplink), 0,
    "a counter that went backwards (a replaced stream) reads as no drops");
}

{
  // Remote badges: judged on the sender's own packets, with no round trip, and
  // a window too small to judge (or silence from a sender that is not sending)
  // says nothing: null keeps the badge and its streaks.
  const remote = (lostPackets, receivedPackets, sending = true) => ({
    hasData: true, lostPackets, receivedPackets, sending
  });
  const badgeChecks = [
    [remote(1, 3), null, "one lost packet out of four is noise, not 25 % loss"],
    [remote(2, 7), null, "nine packets is below the minimum window"],
    [remote(1, 9), "poor", "the first ten-packet window is judged: 1 of 10 is 10 %"],
    [remote(0, 0, true), "poor", "a sending sender with no packets in the window is frozen"],
    [remote(0, 0, false), null, "a silent sender (microphone and camera off) keeps its badge"],
    [{ hasData: false, lostPackets: 0, receivedPackets: 0, sending: true }, null, "no stats keeps the badge"],
    [remote(0, 100), "good", "a clean window is good with no round trip to judge it by"],
    [remote(3, 97), "degraded", "3 % loss is degraded"],
    [remote(12, 88), "poor", "12 % loss is poor"]
  ];
  for (const [stats, expected, why] of badgeChecks) {
    const actual = classifyRemoteParticipantQuality(stats);
    if (actual !== expected) {
      throw new Error(`remote badge: expected ${expected} (${why}), got ${actual} for ${JSON.stringify(stats)}`);
    }
  }
  // This client's own download loss is not the sender's. A five-person room
  // seen from a viewer whose download loses 7 %: a healthy sender's window
  // reads 7-16 % (2-4 of ~25 camera packets), and every such sender used to be
  // marked poor on that viewer's screen alone.
  const ownLossy = { ownLinkLossPct: 7 };
  const ownLossyChecks = [
    [remote(2, 23), ownLossy, "good", "8 % observed on a 7 % own link is the own link's"],
    [remote(4, 21), { ...ownLossy, senderLossPct: 0 }, "good",
      "16 % observed on a 7 % own link with a clean SFU report is not the sender's"],
    [remote(4, 21), ownLossy, "poor", "without a report the excess over the own link still marks the sender"],
    [remote(12, 88), { ...ownLossy, senderLossPct: 10 }, "poor", "a sender the SFU measures at 10 % stays poor"],
    [remote(12, 88), { ownLinkLossPct: 1.5, senderLossPct: 0 }, "poor",
      "below the own-link limit the window is the sender's, as before"],
    [remote(12, 88), { ownLinkLossPct: null, senderLossPct: 0 }, "poor", "an unknown own link changes nothing"],
    [remote(0, 0, true), { ownLinkLossPct: 30, senderLossPct: 0 }, "poor", "a frozen stream is poor on any own link"],
    [remote(2, 7), ownLossy, null, "a too-small window says nothing on a lossy own link either"]
  ];
  for (const [stats, options, expected, why] of ownLossyChecks) {
    const actual = classifyRemoteParticipantQuality(stats, options);
    if (actual !== expected) {
      throw new Error(`remote badge on a lossy own link: expected ${expected} (${why}), got ${actual} for ${JSON.stringify({ stats, options })}`);
    }
  }
  for (const [observed, own, expected] of [[8, 7, 1.1], [7, 7, 0], [5, 7, 0], [10, 0, 10], [0, 7, 0], [50, 100, 0]]) {
    const actual = senderShareOfLossPct(observed, own);
    if (actual !== expected) throw new Error(`senderShareOfLossPct(${observed}, ${own}): expected ${expected}, got ${actual}`);
  }
  const report = { audioLossPct: 1, videoLossPct: 9 };
  if (reportedSenderLossPct(report, { video: true }) !== 9 || reportedSenderLossPct(report, { video: false }) !== 1 ||
      reportedSenderLossPct({ audioLossPct: null, videoLossPct: 4 }) !== null || reportedSenderLossPct(null, { video: true }) !== null) {
    throw new Error("the sender's reported loss covers audio, and the camera only while this client takes it");
  }
  // A poor or degraded badge on a sender that has gone silent (microphone and
  // camera off: every window null) returns to unknown after eight samples; it
  // used to stay red for the rest of the call.
  for (const quality of ["poor", "degraded"]) {
    let silent = 0;
    for (let sample = 1; sample <= 7; sample += 1) {
      const next = nextSilentRemoteBadge(silent, quality);
      if (next.reset || next.silentSamples !== sample) {
        throw new Error(`a ${quality} badge must hold through ${sample} silent samples, got ${JSON.stringify(next)}`);
      }
      silent = next.silentSamples;
    }
    const eighth = nextSilentRemoteBadge(silent, quality);
    if (!eighth.reset || eighth.silentSamples !== 0) {
      throw new Error(`a ${quality} badge must reset on the eighth silent sample, got ${JSON.stringify(eighth)}`);
    }
  }
  for (const quality of ["good", "unknown"]) {
    if (JSON.stringify(nextSilentRemoteBadge(7, quality)) !== JSON.stringify({ silentSamples: 0, reset: false })) {
      throw new Error(`a ${quality} badge is not reset by silence`);
    }
  }
  // The local tile keeps its own RTT rule, and a remote tile never takes one.
  if (classifyParticipantQuality({ hasData: true, packetLossPct: null }, 301) !== "poor") {
    throw new Error("the local tile must keep its round-trip rule");
  }
  const remoteStart = appSource.indexOf("const remoteSending = remoteSendingExpected({");
  const remoteEnd = appSource.indexOf("setParticipantQualityFromSample(element, id, remoteQuality);", remoteStart);
  if (remoteStart < 0 || remoteEnd < 0 || appSource.slice(remoteStart, remoteEnd).includes("rttMs")) {
    throw new Error("remote tiles must be judged without the local round trip");
  }
}

{
  // A local connection drop belongs on the local tile; remote tiles must not
  // be marked poor (or "Reconnecting…") for it.
  const start = appSource.indexOf("function setParticipantConnectionState(state) {");
  const end = appSource.indexOf("\nfunction ", start + 10);
  if (start < 0 || end < 0) throw new Error("setParticipantConnectionState is missing");
  const connectionSource = appSource.slice(start, end);
  if (/setParticipantQuality\(element, "poor"\)/.test(connectionSource)) {
    throw new Error("a local disconnect must not mark remote tiles poor");
  }
  if (!/if \(participantID === localParticipantID\) \{\s*element\.item\.dataset\.connection = state;/.test(connectionSource)) {
    throw new Error("the connection state must be carried by the local tile");
  }
}
for (const statement of [
  "const remoteQuality = classifyRemoteParticipantQuality(remoteStats, {",
  "ownLinkLossPct: ownLink.lossPct,",
  "senderLossPct: reportedSenderLossPct(remoteSourceQuality.get(id), { video: remoteCameraOn && remoteSubscribed })",
  "if (remoteQuality !== null) setParticipantQualityFromSample(element, id, remoteQuality);",
  "else noteSilentRemoteSample(element, id);",
  "const next = nextSilentRemoteBadge(samples.silentSamples, element.item.dataset.quality);",
  "const cameraDownlinkLossPct = cameraStreamsLossPct(streamLossSamples, senderUplink, values.cameraPacketLossPct);",
  "role: remoteTrackRoles.get(stat.trackIdentifier) || null"
]) {
  if (!appSource.includes(statement)) throw new Error(`app wiring is missing: ${statement}`);
}
if (appSource.includes("classifyParticipantQuality(remoteStats")) {
  throw new Error("remote tiles must not be classified with the local round trip");
}

{
  // Stalled remote video: a live, subscribed camera whose decoded-frame count
  // has not moved for 3 s. A null baseline is never a stall.
  const live = { cameraOn: true, receiving: true, lastDecodeAdvanceMs: 10000, nowMs: 12999 };
  const cases = [
    [{ ...live }, false, "2999 ms without progress is not yet stalled"],
    [{ ...live, nowMs: 13000 }, true, "3000 ms without progress is stalled"],
    [{ ...live, nowMs: 60000 }, true, "a long freeze stays stalled"],
    [{ ...live, nowMs: 13000, lastDecodeAdvanceMs: 12500 }, false, "recent progress clears the stall"],
    [{ ...live, nowMs: 13000, cameraOn: false }, false, "a camera that is off or paused is never stalled"],
    [{ ...live, nowMs: 13000, receiving: false }, false, "video that is not received is not stalled"],
    [{ ...live, nowMs: 13000, lastDecodeAdvanceMs: null }, false, "no progress baseline is not a stall"],
    [{ ...live, nowMs: 13000, lastDecodeAdvanceMs: undefined }, false, "an undefined baseline is not a stall"],
    [{ ...live, nowMs: 13000, thresholdMs: 5000 }, false, "the threshold can be overridden"],
    [{ ...live, nowMs: 15000, thresholdMs: 5000 }, true, "a custom threshold is honoured"]
  ];
  for (const [input, expected, description] of cases) {
    if (videoStalled(input) !== expected) throw new Error(`videoStalled: ${description}`);
  }
  if (videoStalled() !== false) throw new Error("videoStalled must tolerate no input");
}
{
  // Frame progress, one stats sample per second, as the stall flag sees it.
  let state = nextDecodeProgress(undefined, 100, 0, false);
  if (state.progress !== undefined) throw new Error("an inactive camera must keep no baseline");
  // off -> on with the same frame count: the inactive stretch must not leak an old timestamp.
  state = nextDecodeProgress(state.progress, 100, 60000, true);
  if (state.stalled || state.progress.advancedAtMs !== 60000) {
    throw new Error("turning the camera on must start a fresh window, not stall immediately");
  }
  state = nextDecodeProgress(state.progress, 100, 62999, true);
  if (state.stalled) throw new Error("2999 ms without advance is not yet stalled");
  state = nextDecodeProgress(state.progress, 100, 63000, true);
  if (!state.stalled) throw new Error("3000 ms without advance must stall");
  state = nextDecodeProgress(state.progress, 101, 63500, true);
  if (state.stalled || state.progress.advancedAtMs !== 63500) throw new Error("an advance must clear the stall");
  // A counter that drops (new track) is progress, not a stall.
  state = nextDecodeProgress(state.progress, 5, 70000, true);
  if (state.stalled || state.progress.advancedAtMs !== 70000) throw new Error("a reset counter must count as progress");
  // Camera off mid-stall drops the stall and the baseline at once.
  const off = nextDecodeProgress(state.progress, 5, 90000, false);
  if (off.stalled || off.progress !== undefined) throw new Error("an inactive sample must clear stall and baseline");
  if (nextDecodeProgress(undefined, undefined, 1000, true).progress !== undefined) {
    throw new Error("without a decoded count there is no baseline");
  }
  // Remote senders: a hidden camera-on, mic-off sender with an empty window is
  // silence, not poor; the same sender subscribed is judged.
  // hasData: the sender's inbound stats exist, but this window received nothing.
  const empty = { hasData: true, lostPackets: 0, receivedPackets: 0 };
  if (classifyRemoteParticipantQuality({ ...empty, sending: remoteSendingExpected({ micOn: false, cameraOn: true, subscribed: false }) }) !== null) {
    throw new Error("an unsubscribed camera-on sender must not be judged poor");
  }
  if (classifyRemoteParticipantQuality({ ...empty, sending: remoteSendingExpected({ micOn: false, cameraOn: true, subscribed: true }) }) !== "poor") {
    throw new Error("a subscribed camera-on sender with an empty window must be judged poor");
  }
  if (classifyRemoteParticipantQuality({ ...empty, sending: remoteSendingExpected({ micOn: true, cameraOn: false, subscribed: false }) }) !== "poor") {
    throw new Error("a mic-on sender with an empty window must be judged poor");
  }
  if (isLinkUp("connected") !== true || isLinkUp(undefined) !== true || isLinkUp("disconnected") !== false || isLinkUp("left") !== false) {
    throw new Error("only a connected or unset local link counts as up");
  }
}
{
  // The tile wiring: the stats loop decides, the tile shows the avatar and a
  // "Video stalled" chip, and the aria label carries the same state.
  for (const statement of [
    "updateCameraStallState(cameraFramesDecodedByParticipant, Date.now());",
    "if (role === \"camera\" && participantID && Number.isFinite(stat.framesDecoded)) {",
    "const { progress, stalled } = nextDecodeProgress(cameraDecodeProgress.get(participantID),",
    "setVideoStalled(element, stalled);",
    "if (!localConnectionIsUp()) return;",
    "function remoteVideoSubscribed(element, participantID) {",
    "const stalled = videoOn && element.item.dataset.videoStalled === \"true\";",
    "const avatarHidden = Boolean((visible && !stalled) || hasScreen);",
    "stalledChip.className = \"participant-video-stalled\";",
    "stalledChip.innerHTML = ",
    "<span>Video stalled</span>",
    "if (!videoOn) setVideoStalled(element, false);",
    "\", video stalled\" : \"\")"
  ]) {
    if (!appSource.includes(statement)) throw new Error(`stalled-video wiring is missing: ${statement}`);
  }
  const cssSource = fs.readFileSync(path.join(__dirname, "..", "web/css/style.css"), "utf8");
  if (!/\.participant-tile\[data-camera="on"\]\[data-receive-video="true"\]:not\(\[data-video-stalled="true"\]\) \.participant-avatar \{ display: none; \}/.test(cssSource)) {
    throw new Error("the camera-on avatar rule must yield to a stalled tile and to a camera that is not received");
  }
  if (/\.participant-tile\[data-camera="on"\]:not\(\[data-video-stalled="true"\]\) \.participant-avatar \{ display: none; \}/.test(cssSource)) {
    throw new Error("hiding the avatar on camera state alone blanks tiles whose video is not received");
  }
  if (!/\.participant-video-paused, \.participant-video-stalled \{ position: absolute;/.test(cssSource)) {
    throw new Error("the stalled chip must share the low-bandwidth chip style");
  }
  // A stalled camera must keep playing: it is hidden with visibility only.
  const stalledVideoRule = cssSource.match(/\.participant-tile\[data-video-stalled="true"\] \.camera-video \{([^}]*)\}/);
  if (!stalledVideoRule || !/visibility:\s*hidden/.test(stalledVideoRule[1]) || /display/.test(stalledVideoRule[1])) {
    throw new Error("a stalled camera must be hidden with visibility only, never display:none");
  }
  // The stalled path must never pause or hide-with-display the video element.
  const visibilityStart = appSource.indexOf("function updateParticipantVideoVisibility(element) {");
  const visibilityEnd = appSource.indexOf("\n// Per remote participant: the camera frames", visibilityStart);
  const visibilityBody = appSource.slice(visibilityStart, visibilityEnd);
  if (visibilityStart < 0 || visibilityEnd < 0) throw new Error("updateParticipantVideoVisibility boundaries are missing");
  if (/stalled/.test(visibilityBody.slice(visibilityBody.indexOf("if (visible && !screenMain)")))) {
    throw new Error("the play/pause decision must ignore the stalled flag");
  }
  if (!/if \(visible && !screenMain\) \{\s*if \(element\.cameraVideo\.paused\) element\.cameraVideo\.play\(\)/.test(visibilityBody)) {
    throw new Error("the camera play/pause condition must be unchanged");
  }
  if (!/const cameraHidden = Boolean\(!visible \|\| screenMain\);/.test(visibilityBody)) {
    throw new Error("the camera display state must be unchanged; a stall hides via CSS only");
  }
  const setStalledStart = appSource.indexOf("function setVideoStalled(element, stalled) {");
  const setStalledBody = appSource.slice(setStalledStart, appSource.indexOf("\nfunction ", setStalledStart + 10));
  if (setStalledStart < 0 || /\.pause\(|\.play\(/.test(setStalledBody)) {
    throw new Error("setVideoStalled must not pause or play the camera element");
  }
}

// Quick rejoin inside the removal timer: the reused tile must drop the badge,
// stall chip and sample streaks of the session that left, and restore the pin
// only when the leave dropped it and the user has not changed pins since.
{
  const reset = tileReuseResetPlan({ pinnedBeforeLeave: true, pinnedNow: false });
  if (reset.quality !== "unknown" || reset.videoStalled !== false ||
      reset.clearDecodeProgress !== true || reset.clearQualitySamples !== true) {
    throw new Error("a reused tile must reset its quality badge, stall chip and sample streaks");
  }
  if (reset.restorePin !== true) throw new Error("a pin dropped by the leave must be restored on rejoin");
  if (tileReuseResetPlan({ pinnedBeforeLeave: true, pinnedNow: true }).restorePin !== false) {
    throw new Error("a pin the user re-applied meanwhile must not be restored");
  }
  if (tileReuseResetPlan({ pinnedBeforeLeave: false }).restorePin !== false) {
    throw new Error("a rejoin without a dropped pin must not pin the tile");
  }
}

// Stats samples for receivers that left the report are pruned; live ones kept.
{
  const samples = new Map([["in-a", { recent: [1] }], ["in-b", { recent: [2] }], ["gone", { recent: [3] }]]);
  const removed = pruneStaleSamples(samples, new Set(["in-a", "in-b"]));
  if (removed !== 1 || samples.has("gone") || !samples.has("in-a") || !samples.has("in-b")) {
    throw new Error("pruneStaleSamples must drop only the receivers absent from this tick's report");
  }
}

// A reused receiver's jitter target is cleared to null (the unset value).
{
  const receiver = { jitterBufferTarget: 800 };
  if (clearVideoJitterBufferTarget(receiver) !== true || receiver.jitterBufferTarget !== null) {
    throw new Error("clearVideoJitterBufferTarget must reset a receiver's jitter target to null");
  }
  if (clearVideoJitterBufferTarget({}) !== false) {
    throw new Error("a receiver without jitterBufferTarget support must report false");
  }
  const throwing = {};
  Object.defineProperty(throwing, "jitterBufferTarget", {
    get() { return 0; },
    set() { throw new Error("read-only"); }
  });
  if (clearVideoJitterBufferTarget(throwing) !== false) {
    throw new Error("a rejected jitter target write must not throw out of the helper");
  }
}

// Per-sender camera caps: a sender with a bad uplink is asked for a lower
// layer, a good sender follows the global layer, recovery waits for three
// good reports, and no sender is ever asked for more than the global layer.
{
  const assert = require("node:assert/strict");
  const { chooseSenderCameraLayers } = require("../web/js/adaptation-policy.js");
  const decide = (globalLayer, senders, previous) => chooseSenderCameraLayers({ globalLayer, senders, previous });

  const first = decide("high", [
    { id: "bad", videoLossPct: 6 },
    { id: "good", videoLossPct: 0.2 }
  ]);
  assert.deepEqual(first.layers, { bad: "low" }, "a sender at 5 % or more uplink loss must be asked for low; a good sender follows the global layer");
  assert.equal(first.state.bad.cap, "low");
  assert.equal(first.state.good.cap, "high");

  assert.equal(decide("high", [{ id: "mid", videoLossPct: 2 }]).layers.mid, "medium",
    "2 % uplink loss caps the sender at medium");
  assert.deepEqual(decide("high", [{ id: "edge", videoLossPct: 4.9 }]).layers, { edge: "medium" },
    "just under the low threshold caps at medium, not low");
  assert.deepEqual(decide("high", [{ id: "paused", videoLossPct: 0, paused: true }]).layers, { paused: "low" },
    "a sender paused for bandwidth is capped at low");

  // Never above the global layer: a cap above global changes nothing.
  assert.deepEqual(decide("low", [{ id: "clean", videoLossPct: 0 }]).layers, {},
    "a clean sender on a low global layer must not be asked for more");
  assert.deepEqual(decide("low", [{ id: "mid", videoLossPct: 3 }]).layers, {},
    "a medium cap on a low global layer must not raise or change the layer");
  assert.deepEqual(decide("medium", [{ id: "clean", videoLossPct: 0, paused: false }],
    { clean: { cap: "high", raiseStreak: 0 } }).layers, {},
    "a sender with a high cap follows the medium global layer");

  // Unknown loss follows the global layer. Tightening is at once; loosening
  // needs three consecutive supporting reports, and a report without a loss
  // figure supports the global layer.
  assert.deepEqual(decide("high", [{ id: "y" }]).layers, {}, "a sender with no loss figure follows the global layer");
  let unknown = decide("high", [{ id: "x", videoLossPct: 9 }]);
  assert.equal(unknown.layers.x, "low");
  for (let sample = 1; sample <= 2; sample++) {
    unknown = decide("high", [{ id: "x" }], unknown.state);
    assert.equal(unknown.layers.x, "low", `unknown-loss sample ${sample} must not raise the cap yet`);
  }
  unknown = decide("high", [{ id: "x" }], unknown.state);
  assert.deepEqual(unknown.layers, {}, "the third report without a loss figure lets the sender follow the global layer");
  // Each sample is judged against the state the previous one left behind.
  const sample = (state, videoLossPct) => decide("high", [{ id: "x", videoLossPct }], state);
  let recovery = sample({ x: { cap: "low", raiseStreak: 0 } }, 0);
  assert.equal(recovery.layers.x, "low", "the first good report must not raise the cap");
  recovery = sample(recovery.state, 0);
  assert.equal(recovery.layers.x, "low", "the second good report must not raise the cap");
  recovery = sample(recovery.state, 0);
  assert.deepEqual(recovery.layers, {}, "the third good report raises the cap to high");
  assert.equal(recovery.state.x.cap, "high");

  // A bad report in the middle of a recovery restarts the streak.
  let interrupted = sample({ x: { cap: "low", raiseStreak: 0 } }, 0);
  interrupted = sample(interrupted.state, 0);
  interrupted = sample(interrupted.state, 6);
  assert.equal(interrupted.state.x.cap, "low");
  assert.equal(interrupted.state.x.raiseStreak, 0, "a bad report must reset the raise streak");
  interrupted = sample(interrupted.state, 0);
  interrupted = sample(interrupted.state, 0);
  assert.equal(interrupted.layers.x, "low", "the streak must start over after a bad report");

  // A sender that left is dropped from the state; the rest keep theirs.
  const pruned = decide("high", [{ id: "stay", videoLossPct: 0 }], { gone: { cap: "low", raiseStreak: 1 }, stay: { cap: "low", raiseStreak: 0 } });
  assert.equal(Object.hasOwn(pruned.state, "gone"), false, "a departed sender must leave the state");
  assert.equal(Object.hasOwn(pruned.state, "stay"), true);
  assert.deepEqual(decide("high", [{ id: "a", videoLossPct: 1 }, { id: "", videoLossPct: 9 }]).layers, {},
    "entries without a participant id are ignored");
}

// Two good and two bad senders in one room, decided in one tick. The good
// senders (P1 and P4 at 0 % loss) follow the global layer and are not listed;
// the bad senders (P2 at 8 %, P3 at 12 %) are capped at low. Identical ticks
// that feed the returned state back must not flip any layer.
{
  const assert = require("node:assert/strict");
  const { chooseSenderCameraLayers } = require("../web/js/adaptation-policy.js");
  const senders = [
    { id: "P1", videoLossPct: 0 },
    { id: "P2", videoLossPct: 8 },
    { id: "P3", videoLossPct: 12 },
    { id: "P4", videoLossPct: 0 }
  ];
  const first = chooseSenderCameraLayers({ globalLayer: "high", senders });
  assert.deepEqual(first.layers, { P2: "low", P3: "low" },
    "the two bad senders must be capped at low; the two good senders must not be listed");
  assert.equal(first.state.P1.cap, "high");
  assert.equal(first.state.P4.cap, "high");
  assert.equal(first.state.P2.cap, "low");
  assert.equal(first.state.P3.cap, "low");

  let state = first.state;
  for (let tick = 1; tick <= 3; tick++) {
    const next = chooseSenderCameraLayers({ globalLayer: "high", senders, previous: state });
    assert.deepEqual(next.layers, { P2: "low", P3: "low" }, `identical tick ${tick} must not flip any layer`);
    assert.deepEqual(next.state, first.state, `identical tick ${tick} must leave the state unchanged`);
    state = next.state;
  }

  // Stale report: P2 reports no loss figure while its previous state is capped
  // at low. Current policy: a report with no loss figure is rank 2 (supports the
  // global layer), so it counts as one raise sample. The streak goes to 1 and
  // P2 stays at low until raiseSamples (3) consecutive such reports. This pins
  // the current behaviour; production code is not changed by this test.
  const stale = chooseSenderCameraLayers({
    globalLayer: "high",
    senders: [
      { id: "P1", videoLossPct: 0 },
      { id: "P2" },
      { id: "P3", videoLossPct: 12 },
      { id: "P4", videoLossPct: 0 }
    ],
    previous: { P2: { cap: "low", raiseStreak: 0 } }
  });
  assert.deepEqual(stale.layers, { P2: "low", P3: "low" },
    "one stale report with no loss figure must not lift P2 off low yet");
  assert.deepEqual(stale.state.P2, { cap: "low", raiseStreak: 1 },
    "a stale report counts as one raise sample toward high");
}

// Wiring: the per-sender caps are sent in the subscription message only when
// non-empty, and are part of the payload compared before each send.
for (const behavior of [
  "const cameraLayers = cameraLayerOverridesFor(participantIDs);",
  "if (cameraLayers) message.camera_layers = cameraLayers;",
  "if (socket === lastVideoSubscriptionSocket && payload === lastVideoSubscriptionPayload &&",
  "cameraSenderLayers = {};",
  "cameraSenderLayerState = {};"
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`per-sender camera layer behavior is missing: ${behavior}`);
  }
}

// Each check is scoped to the body of the function that must hold it: the
// Leave path (participant_left) and resetMediaConnection both write the same
// strings, so a whole-file match cannot prove either one still resets.
const functionBody = (source, header) => {
  const start = source.indexOf(header);
  if (start < 0) return "";
  const end = source.indexOf("\n}\n", start);
  return end < 0 ? "" : source.slice(start, end);
};
{
  const resetBody = functionBody(appSource, "function resetMediaConnection() {");
  for (const reset of ["cameraSenderLayers = {};", "cameraSenderLayerState = {};"]) {
    if (!resetBody.includes(reset)) {
      throw new Error(`resetMediaConnection must clear the per-sender camera caps: ${reset}`);
    }
  }
  const addBody = functionBody(appSource, "function addParticipant(participant) {");
  const reuseStart = addBody.indexOf("if (existing) {");
  const reuseEnd = addBody.indexOf('const item = document.createElement("li");');
  const reuseBody = reuseStart >= 0 && reuseEnd > reuseStart ? addBody.slice(reuseStart, reuseEnd) : "";
  for (const drop of ["delete cameraSenderLayers[participant.id];", "delete cameraSenderLayerState[participant.id];"]) {
    if (!reuseBody.includes(drop)) {
      throw new Error(`a quick rejoin (tile reuse) must drop the old session's camera cap: ${drop}`);
    }
  }
  const leftStart = appSource.indexOf('if (message.type === "participant_left" && message.participant?.id) {');
  // The handler runs to the end of its socket message listener.
  const leftEnd = leftStart < 0 ? -1 : appSource.indexOf("\n  });\n", leftStart);
  const leftBody = leftStart >= 0 && leftEnd > leftStart ? appSource.slice(leftStart, leftEnd) : "";
  for (const drop of ["delete cameraSenderLayers[leftParticipant.id];", "delete cameraSenderLayerState[leftParticipant.id];"]) {
    if (!leftBody.includes(drop)) {
      throw new Error(`participant_left must drop the left session's camera cap: ${drop}`);
    }
  }
  const uplinkBody = functionBody(appSource, "async function sampleCameraUplinkLoss() {");
  const guard = uplinkBody.indexOf("if (sender !== cameraSender) return null;");
  if (guard < 0 || guard > uplinkBody.indexOf("cameraUplinkSamples.set(")) {
    throw new Error("sampleCameraUplinkLoss must drop a result whose sender was replaced while getStats was pending");
  }
  const layerBody = functionBody(appSource, "function setCameraLayer(layer) {");
  if (!layerBody.includes("Date.now() - quality.receivedAt <= remoteSourceQualityMaxAgeMs")) {
    throw new Error("setCameraLayer must treat a stale source_quality report as unknown");
  }
  if (!appSource.includes("receivedAt: Date.now()")) {
    throw new Error("source_quality reports must record when they arrived");
  }
}

// Wiring: the quick-rejoin path must go through the quality setter and the
// stall setter, and the leave path must remember the dropped pin.
{
  const reuseStart = appSource.indexOf("const reset = tileReuseResetPlan({");
  const reuseBody = appSource.slice(reuseStart, appSource.indexOf("updateParticipantCount();", reuseStart));
  if (reuseStart < 0 || !reuseBody.includes("setParticipantQuality(existing, reset.quality);") ||
      !reuseBody.includes("setVideoStalled(existing, reset.videoStalled);") ||
      !reuseBody.includes("cameraDecodeProgress.delete(participant.id)") ||
      !reuseBody.includes("participantQualitySamples.delete(participant.id)")) {
    throw new Error("the reused tile must reset quality, stall chip, decode progress and quality samples");
  }
  if (!appSource.includes("pinnedBeforeLeave.add(leftParticipant.id);") ||
      !appSource.includes("remoteSourceQuality.delete(leftParticipant.id);")) {
    throw new Error("participant_left must remember a dropped pin and forget the old session's source quality");
  }
  const diagnosticsStart = appSource.indexOf("async function runDiagnosticsUpdate() {");
  const uplinkAwait = appSource.indexOf("await sampleCameraUplinkLoss();", diagnosticsStart);
  const peerGuard = appSource.indexOf("if (peer !== currentPeer) return;", uplinkAwait);
  const nextWrite = appSource.indexOf("audioUplinkJitterMs = audioUplinkJitterFromReport(reportStats);", uplinkAwait);
  if (diagnosticsStart < 0 || uplinkAwait < 0 || peerGuard < 0 || peerGuard > nextWrite) {
    throw new Error("runDiagnosticsUpdate must re-check the peer after awaiting the uplink sample");
  }
}

// Starting a share lifts an automatic pause the way turning the camera on
// does; otherwise the share's encodings stayed off until the pause recovered.
{
  const cameraOnLift = "await enableCamera();\n          if (videoSuspendedAutomatically) await setVideoSending(true);";
  const shareStart = appSource.indexOf("async function startScreenShare() {");
  const shareEnd = appSource.indexOf("} catch (error) {", shareStart);
  const shareBody = appSource.slice(shareStart, shareEnd);
  const lift = shareBody.indexOf("if (videoSuspendedAutomatically) await setVideoSending(true);\n    else await setVideoSenderActive(!videoSuspended);");
  if (!appSource.includes(cameraOnLift) || shareStart < 0 || lift < 0 ||
      lift < shareBody.indexOf("await applyProfile(profile.value, sharePeer, screenStream);")) {
    throw new Error("startScreenShare must lift an automatic pause after applyProfile, as requestCameraState does");
  }
}

// Downlink-overload protection without simulcast: remote cameras are shed on
// the SFU's measurement of this download, never on loss alone.
{
  const assert = require("node:assert/strict");
  const {
    createIncomingShedState,
    orderCamerasForShed,
    chooseIncomingCameraShed,
    chooseOwnLinkQuality: chooseOwnLink
  } = require("../web/js/adaptation-policy.js");
  const cameras = ["ann", "bob", "cat", "dan"];
  // run feeds one downlink_quality a second; returns each sample's shed list.
  const run = (samples, { state = createIncomingShedState(), backoff = createClimbBackoff(), cameraIDs = cameras, pinnedIDs = [], simulcastEnabled = false, startAt = 1000 } = {}) => {
    const history = [];
    samples.forEach((sample, index) => {
      const at = startAt + index * 1000;
      const ownLink = sample.source === "estimate"
        ? { lossPct: sample.lossPct, jitterMs: 5, source: "estimate", unmeasurable: false }
        : chooseOwnLink({ lossPct: sample.lossPct, jitterMs: 10, queueMs: sample.queueMs, at }, null, at);
      const decision = chooseIncomingCameraShed(state, { simulcastEnabled, ownLink },
        { cameras: cameraIDs, pinnedIDs, backoff });
      state = decision.state;
      history.push(decision.shed);
    });
    return { history, state, backoff };
  };
  const repeat = (count, sample) => Array.from({ length: count }, () => ({ ...sample }));

  // 12 % random loss with no queueing: NACK repairs it, nothing is shed,
  // whether the link is never clean or clean now and then at the same rate.
  {
    const { history } = run(repeat(60, { lossPct: 12, queueMs: 0 }));
    assert.deepEqual(history.at(-1), [], "12 % random loss without a queue must not shed");
    assert.ok(history.every((shed) => shed.length === 0));
    // Loss spiking to 20 % after a clean minute, the way the netns
    // lossy-downlink tier reads, sheds nothing either: the resends that
    // repair it arrive as bytes, so no rate test can tell it from a full link.
    const mixed = [...repeat(10, { lossPct: 0, queueMs: 10 }),
      ...Array.from({ length: 50 }, (_, index) => ({ lossPct: [9, 13, 20, 18, 11][index % 5], queueMs: index % 3 ? 10 : 0 }))];
    assert.ok(run(mixed).history.every((shed) => shed.length === 0),
      "random loss after a clean stretch must not shed");
    // Radio jitter queues under the threshold do not shed either.
    assert.ok(run(repeat(60, { lossPct: 3, queueMs: 250 })).history.every((shed) => shed.length === 0));
  }

  // A queue that does not empty sheds after 3 samples, least important
  // first, one camera per 3 overloaded samples.
  {
    const { history } = run(repeat(9, { lossPct: 0, queueMs: 450 }));
    assert.deepEqual(history[1], []);
    assert.deepEqual(history[2], ["dan"], "3 overloaded samples shed the least important camera");
    assert.deepEqual(history[5], ["dan", "cat"]);
    assert.deepEqual(history[8], ["dan", "cat", "bob"]);
  }

  // The last camera still received waits eight overloaded samples, not
  // three: in a two-person call it is the only one, and its publisher's
  // ladder steps down on viewers_overloaded meanwhile. A queue that drains
  // before then keeps it.
  {
    const one = run(repeat(8, { lossPct: 0, queueMs: 450 }), { cameraIDs: ["ann"] }).history;
    assert.deepEqual(one[6], [], "seven overloaded samples keep the only camera");
    assert.deepEqual(one[7], ["ann"], "the eighth sheds it");
    const drained = run([...repeat(6, { lossPct: 0, queueMs: 450 }), { lossPct: 0, queueMs: 40 }, ...repeat(6, { lossPct: 0, queueMs: 450 })],
      { cameraIDs: ["ann"] }).history;
    assert.ok(drained.every((shed) => shed.length === 0), "a queue that drains in time starts the count over");
    // A backlog that is going down holds the count: the publisher already
    // sends what fits. Six samples growing, then a 900 ms queue shrinking by
    // 60 ms a sample keeps the camera; a queue that stops shrinking sheds it
    // as soon as the held count reaches eight.
    const shrinking = Array.from({ length: 9 }, (_, index) => ({ lossPct: 0, queueMs: 900 - index * 60 }));
    const backlog = run([...Array.from({ length: 6 }, (_, index) => ({ lossPct: 0, queueMs: 400 + index * 100 })), ...shrinking],
      { cameraIDs: ["ann"] });
    assert.ok(backlog.history.every((shed) => shed.length === 0), "a draining backlog keeps the last camera");
    const stuck = run(repeat(2, { lossPct: 0, queueMs: 420 }), { cameraIDs: ["ann"], state: backlog.state, backoff: backlog.backoff, startAt: 20000 });
    assert.deepEqual(stuck.history.at(-1), ["ann"], "a backlog that stops draining sheds once the count is reached");
    // With more cameras a shrinking queue still sheds at three samples.
    const many = run([...repeat(2, { lossPct: 0, queueMs: 900 }), { lossPct: 0, queueMs: 800 }]);
    assert.deepEqual(many.history.at(-1), ["dan"]);
  }

  // Loss with a shallower full queue is overload too; the same queue
  // without loss is not.
  {
    assert.deepEqual(run(repeat(3, { lossPct: 9, queueMs: 200 })).history.at(-1), ["dan"]);
    assert.deepEqual(run(repeat(6, { lossPct: 1, queueMs: 200 })).history.at(-1), []);
  }

  // The pinned camera and then the most recent speaker are kept until last.
  {
    const spoke = new Map([["bob", 5000], ["dan", 9000]]);
    const ordered = orderCamerasForShed(cameras, { pinnedIDs: ["cat"], lastSpokeAt: spoke });
    assert.deepEqual(ordered, ["cat", "dan", "bob", "ann"]);
    // Three cameras at three samples each, then the last one at eight.
    const { history } = run(repeat(17, { lossPct: 0, queueMs: 600 }), { cameraIDs: ordered, pinnedIDs: ["cat"] });
    assert.deepEqual(history.at(-2), ["ann", "bob", "dan"], "the last camera waits longer");
    assert.deepEqual(history.at(-1), ["ann", "bob", "dan", "cat"], "the pinned camera goes last");
    // Pinning a shed camera trades it for the least important one received.
    const shedThree = run(repeat(9, { lossPct: 0, queueMs: 600 }));
    const swapped = chooseIncomingCameraShed(shedThree.state, {
      simulcastEnabled: false, ownLink: { source: "estimate", lossPct: 10 }
    }, { cameras, pinnedIDs: ["cat"], backoff: shedThree.backoff });
    assert.deepEqual(swapped.shed, ["dan", "ann", "bob"]);
    assert.equal(swapped.changed, true);
  }

  // Added back one at a time after 5 healthy samples; an add-back shed again
  // within its window doubles the wait.
  {
    const backoff = createClimbBackoff();
    let { state, history } = run(repeat(6, { lossPct: 0, queueMs: 500 }), { backoff });
    assert.deepEqual(history.at(-1), ["dan", "cat"]);
    ({ state, history } = run(repeat(5, { lossPct: 12, queueMs: 30 }), { state, backoff, startAt: 10000 }));
    assert.deepEqual(history[3], ["dan", "cat"]);
    assert.deepEqual(history[4], ["dan"], "5 healthy samples add the most important shed camera back");
    ({ state, history } = run(repeat(3, { lossPct: 0, queueMs: 500 }), { state, backoff, startAt: 20000 }));
    assert.deepEqual(history.at(-1), ["dan", "cat"]);
    assert.equal(backoff.threshold(), 10, "a failed add-back doubles the back-off");
    ({ history } = run(repeat(10, { lossPct: 0, queueMs: 20 }), { state, backoff, startAt: 30000 }));
    assert.deepEqual(history[8], ["dan", "cat"]);
    assert.deepEqual(history[9], ["dan"]);
  }

  // One downlink_quality counts once, however many ticks see it.
  {
    let state = createIncomingShedState();
    const ownLink = chooseOwnLink({ lossPct: 0, jitterMs: 10, queueMs: 900, at: 5000 }, null, 5000);
    for (let tick = 0; tick < 6; tick += 1) {
      state = chooseIncomingCameraShed(state, { simulcastEnabled: false, ownLink }, { cameras }).state;
    }
    assert.deepEqual(state.shed, []);
    assert.equal(state.overloadSamples, 1);
  }

  // Simulcast forwards layers instead; without the SFU's measurement nothing
  // is shed, and a shed camera comes back on the streams' own clean read.
  {
    assert.ok(run(repeat(10, { lossPct: 0, queueMs: 900 }), { simulcastEnabled: true }).history.every((shed) => shed.length === 0));
    assert.ok(run(repeat(10, { lossPct: 30, source: "estimate" })).history.every((shed) => shed.length === 0));
    const { state, backoff } = run(repeat(3, { lossPct: 0, queueMs: 900 }));
    const back = run(repeat(5, { lossPct: 0, source: "estimate" }), { state, backoff, startAt: 9000 });
    assert.deepEqual(back.history.at(-1), []);
    const cleared = chooseIncomingCameraShed(state, { simulcastEnabled: true }, { cameras, backoff });
    assert.deepEqual(cleared.shed, []);
    assert.equal(cleared.changed, true);
  }

  // Nothing measurable arriving (the only camera shed and its publisher
  // muted) is an empty download, not an overloaded one: the camera comes
  // back. Streams too damaged to judge keep it shed.
  {
    const shedOnly = () => run(repeat(8, { lossPct: 0, queueMs: 900 }), { cameraIDs: ["ann"] });
    const before = shedOnly();
    assert.deepEqual(before.history.at(-1), ["ann"]);
    let state = before.state;
    const quiet = { source: "estimate", lossPct: null, jitterMs: null, unmeasurable: false, poolTooSmall: true };
    const shedSeen = [];
    for (let tick = 0; tick < 5; tick += 1) {
      const decision = chooseIncomingCameraShed(state, { simulcastEnabled: false, ownLink: quiet },
        { cameras: ["ann"], backoff: before.backoff });
      state = decision.state;
      shedSeen.push(decision.shed);
    }
    assert.deepEqual(shedSeen.at(-1), [], "a shed camera comes back when nothing measurable arrives");
    const damaged = shedOnly();
    state = damaged.state;
    for (let tick = 0; tick < 10; tick += 1) {
      state = chooseIncomingCameraShed(state, {
        simulcastEnabled: false, ownLink: { source: "estimate", lossPct: null, jitterMs: null, unmeasurable: true }
      }, { cameras: ["ann"], backoff: damaged.backoff }).state;
    }
    assert.deepEqual(state.shed, ["ann"], "unmeasurable streams do not bring a camera back");
  }

  // A camera that left or stopped sending leaves the shed list.
  {
    const { state } = run(repeat(3, { lossPct: 0, queueMs: 900 }));
    const left = chooseIncomingCameraShed(state, { simulcastEnabled: false, ownLink: { source: "estimate", lossPct: 50 } },
      { cameras: ["ann", "bob", "cat"] });
    assert.deepEqual(left.shed, []);
  }

  // The server's queueing delay reaches the policy; an older server's
  // message without it reads as no queue.
  assert.equal(chooseOwnLink({ lossPct: 1, jitterMs: 4, queueMs: 320, at: 100 }, null, 200).queueMs, 320);
  assert.equal(chooseOwnLink({ lossPct: 1, jitterMs: 4, at: 100 }, null, 200).queueMs, 0);

  // Wiring: the shed cameras are left out of the subscription, labelled on
  // their tiles, and the decision runs on the diagnostics tick.
  assert.ok(appSource.includes("queueMs: Number.isFinite(queue) && queue >= 0 ? queue : 0"),
    "downlink_quality's queue_delay_ms must reach serverDownlink");
  assert.ok(/function sendVideoSubscriptions\(cameraParticipantIDs\) \{[\s\S]{0,400}incomingShedCameraIDs\.has\(id\)/.test(appSource),
    "sendVideoSubscriptions must leave the shed cameras out");
  assert.ok(appSource.includes('label = "Video paused: your connection"'), "a shed tile must say why it has no video");
  assert.ok(appSource.includes("applyIncomingCameraShed(ownLink);"),
    "the diagnostics tick must run the shedding decision");
  assert.ok(/message\.type === "viewers_overloaded"\) \{[\s\S]{0,300}viewersOverloadedAt = message\.viewers_overloaded === true/.test(appSource),
    "the viewers_overloaded message must reach the ladder's flag");
  assert.ok(/stepAdaptationLadder\([\s\S]{0,1200}viewersOverloaded,/.test(appSource),
    "the ladder must be given viewersOverloaded");
}

console.log("Adaptation tests passed");
