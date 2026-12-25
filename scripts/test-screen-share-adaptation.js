const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { createScreenShareAdaptation } = require("../web/js/screen-share-adaptation.js");

// A fake sender with controllable outbound-rtp counters. The test moves
// `report` between samples to script the measured bitrate.
function makeSenderHarness() {
  const harness = { parameters: { encodings: [{}] }, report: { bytesSent: 0, timestamp: 0 }, statsReads: 0 };
  harness.sender = {
    getParameters() {
      return structuredClone(harness.parameters);
    },
    async setParameters(next) {
      harness.parameters = next;
    },
    async getStats() {
      harness.statsReads++;
      return new Map([["outbound", {
        type: "outbound-rtp",
        kind: "video",
        bytesSent: harness.report.bytesSent,
        timestamp: harness.report.timestamp
      }]]);
    }
  };
  harness.adaptation = createScreenShareAdaptation(harness.sender);
  return harness;
}

// bitrate over one sampling window in bits per second.
function overWindow(harness, bytes, elapsedMs) {
  return bytes * 8 * 1000 / elapsedMs;
}

// A share on a track of the given size whose estimate, bytes and picture
// requests the test moves one sample at a time.
function makeStartHarness({ width = 1920, height = 1080, estimate }) {
  let parameters = { encodings: [{}] };
  const stat = { type: "outbound-rtp", kind: "video", bytesSent: 0, timestamp: 0, framesEncoded: 0, pliCount: 0 };
  const harness = {
    estimate,
    scale: () => parameters.encodings[0].scaleResolutionDownBy,
    async window({ seconds = 5, kbps = 10, frames = 10, requests = 0 } = {}) {
      stat.timestamp += seconds * 1000;
      stat.bytesSent += kbps * 125 * seconds;
      stat.framesEncoded += frames * seconds;
      stat.pliCount += requests;
      await harness.adaptation.sample();
      return harness.scale();
    }
  };
  harness.adaptation = createScreenShareAdaptation({
    track: { getSettings: () => ({ width, height }) },
    getParameters: () => structuredClone(parameters),
    async setParameters(next) { parameters = next; },
    async getStats() { return new Map([["outbound", { ...stat }]]); }
  }, { estimateKbps: () => harness.estimate });
  return harness;
}

async function testStartingSize() {
  const start = async (options) => {
    const harness = makeStartHarness(options);
    await harness.adaptation.update(800000, 15);
    return harness;
  };
  const stop = (harness) => harness.adaptation.stop();
  // The starting size follows the estimate; without one (Firefox) or with
  // room for a full keyframe the share starts at full size.
  for (const [estimate, scale] of [[null, 1], [undefined, 1], [0, 3], [300, 3], [450, 2], [700, 1.5], [1000, 1], [5000, 1]]) {
    const harness = await start({ estimate });
    assert.equal(harness.scale(), scale, `estimate ${estimate}`);
    stop(harness);
  }
  const portrait = await start({ width: 1080, height: 1920, estimate: 300 });
  assert.equal(portrait.scale(), 3);
  stop(portrait);
  const small = await start({ width: 640, height: 360, estimate: 300 });
  assert.equal(small.scale(), 1, "a small screen is never enlarged or cut");
  stop(small);

  // Fast link: full size at the first sample with frames, not before, and
  // the first two seconds are sampled fast.
  {
    const harness = await start({ estimate: 303 });
    assert.equal(harness.adaptation.state().sampleIntervalMs, 2000);
    harness.estimate = 1600;
    assert.equal(await harness.window({ seconds: 2, kbps: 0, frames: 0 }), 3, "no frames yet");
    assert.equal(await harness.window({ seconds: 2, kbps: 230 }), 1);
    // Later dips of the estimate do not bring the starting size back.
    harness.estimate = 200;
    assert.equal(await harness.window(), 1);
    stop(harness);
  }
  // In between it grows one size at a time, on two samples in a row.
  {
    const harness = await start({ estimate: 303 });
    harness.estimate = 700;
    assert.equal(await harness.window({ seconds: 2, kbps: 300 }), 3);
    assert.equal(await harness.window({ seconds: 2, kbps: 300 }), 2);
    stop(harness);
  }
  // A quiet screen whose estimate stays low is tried larger; steady sending
  // near the estimate is not.
  {
    const harness = await start({ estimate: 350 });
    await harness.window();
    assert.equal(await harness.window(), 3);
    assert.equal(await harness.window(), 2, "10 s quiet");
    assert.equal(await harness.window({ kbps: 200, requests: 1 }), 2, "one request is the size's own keyframe");
    await harness.window();
    assert.equal(await harness.window(), 1.5);
    for (let i = 0; i < 10; i++) assert.equal(await harness.window(), 1.5, "350 kbps does not carry a full-size keyframe");
    stop(harness);
    const busy = await start({ estimate: 350 });
    for (let i = 0; i < 10; i++) assert.equal(await busy.window({ kbps: 200 }), 3);
    stop(busy);
    const thin = await start({ estimate: 120 });
    for (let i = 0; i < 10; i++) assert.equal(await thin.window(), 3);
    stop(thin);
  }
  // A size viewers cannot get goes back, and is tried again only after a
  // longer quiet spell.
  {
    const harness = await start({ estimate: 200 });
    await harness.window();
    await harness.window();
    assert.equal(await harness.window(), 2);
    await harness.window({ kbps: 200, requests: 1 });
    assert.equal(await harness.window({ kbps: 200, requests: 1 }), 3);
    const samplesUntilLarger = async () => {
      for (let samples = 1; samples < 40; samples++) {
        if (await harness.window() < 3) return samples;
      }
      return Infinity;
    };
    assert.equal(await samplesUntilLarger(), 8, "30 s hold, then 10 s quiet");
    await harness.window({ kbps: 200, requests: 2 });
    assert.equal(harness.scale(), 3);
    assert.equal(await samplesUntilLarger(), 20, "90 s hold, then 10 s quiet");
    stop(harness);
  }
  // The sharer's link is fast, a viewer's is not: full size fails, and it
  // returns one size at a time.
  {
    const harness = await start({ estimate: 1600 });
    assert.equal(harness.scale(), 1, "known to be fast: full size at once");
    stop(harness);
    const unknown = await start({ estimate: 303 });
    unknown.estimate = 1600;
    assert.equal(await unknown.window({ seconds: 2 }), 1);
    assert.equal(await unknown.window({ requests: 2 }), 3);
    for (let i = 0; i < 6; i++) assert.equal(await unknown.window({ kbps: 800 }), 3);
    await unknown.window({ kbps: 800 });
    assert.equal(await unknown.window({ kbps: 800 }), 2, "a moving picture grows back too");
    // Requests after the trial are ordinary ones, a new viewer for example.
    for (let i = 0; i < 12; i++) await unknown.window({ kbps: 800 });
    assert.equal(unknown.scale(), 1);
    for (let i = 0; i < 4; i++) await unknown.window({ kbps: 800 });
    assert.equal(await unknown.window({ requests: 3 }), 1);
    stop(unknown);
  }
  // An overloaded path (estimate 0) never makes the picture larger.
  {
    const harness = await start({ estimate: 300 });
    harness.estimate = 0;
    for (let i = 0; i < 6; i++) assert.equal(await harness.window(), 3);
    harness.estimate = null;
    for (let i = 0; i < 6; i++) assert.equal(await harness.window(), 3);
    stop(harness);
  }
}

async function main() {
  await testStartingSize();
  let parameters = { encodings: [{}] };
  let report = { bytesSent: 0, timestamp: 0 };
  const sender = {
    getParameters() {
      return structuredClone(parameters);
    },
    async setParameters(next) {
      parameters = next;
    },
    async getStats() {
      return new Map([["outbound", {
        type: "outbound-rtp",
        kind: "video",
        bytesSent: report.bytesSent,
        timestamp: report.timestamp
      }]]);
    }
  };

  const adaptation = createScreenShareAdaptation(sender);
  const appSource = fs.readFileSync(path.join(__dirname, "..", "web/js/app.js"), "utf8");
  const indexSource = fs.readFileSync(path.join(__dirname, "..", "web/index.html"), "utf8");
  try {
    assert.match(appSource, /screenShareAdaptation = createScreenShareAdaptation\(screenSender, \{\s*estimateKbps: \(\) => connectionMetrics\.availableOutgoingKbps\s*\}\)/);
    assert.match(appSource, /await applyProfile\(profile\.value, sharePeer, screenStream\)/);
    assert.match(indexSource, /screen-share-adaptation\.js/);
    await adaptation.update(500_000, 30);
    assert.equal(parameters.encodings[0].maxBitrate, 500_000);
    assert.equal(parameters.encodings[0].maxFramerate, 30);
    assert.equal(parameters.encodings[0].scaleResolutionDownBy, 1);
    assert.equal(parameters.degradationPreference, "maintain-resolution");

    await adaptation.sample();
    report = { bytesSent: 400_000, timestamp: 5_000 };
    await adaptation.sample();
    report = { bytesSent: 800_000, timestamp: 10_000 };
    await adaptation.sample();
    assert.equal(adaptation.state().frameRate, 24, "lower frame rate before resolution");
    assert.equal(adaptation.state().resolutionScale, 1);

    await adaptation.update(500_000, 5);
    await adaptation.sample();
    report = { bytesSent: 1_200_000, timestamp: 15_000 };
    await adaptation.sample();
    report = { bytesSent: 1_600_000, timestamp: 20_000 };
    await adaptation.sample();
    assert.equal(adaptation.state().frameRate, 5);
    assert.equal(adaptation.state().resolutionScale, 1.25, "reduce resolution after reaching the minimum frame rate");
    assert.equal(parameters.encodings[0].scaleResolutionDownBy, 1.25);
  } finally {
    adaptation.stop();
  }

  // Recovery: after congestion steps the share down, consecutive within-budget
  // samples must step it back up — frame rate first (×1.25), then resolution
  // — so a transient congestion spike does not degrade a share forever.
  {
    const harness = makeSenderHarness();
    try {
      await harness.adaptation.update(500_000, 30);
      // Baseline sample, then two over-limit windows (>110% of 500 kbps):
      // 500 kB over 1 s = 4 Mbps, then 800 kB over 1 s = 6.4 Mbps.
      await harness.adaptation.sample();
      harness.report = { bytesSent: 500_000, timestamp: 1_000 };
      await harness.adaptation.sample();
      harness.report = { bytesSent: 1_300_000, timestamp: 2_000 };
      await harness.adaptation.sample();
      assert.equal(harness.adaptation.state().frameRate, 24, "congestion stepped the frame rate down");

      // Five within-budget windows (40 kB over 1 s = 320 kbps) must open one
      // recovery step: 24 → ceil(24 × 1.25) = 30.
      for (let step = 0; step < 5; step++) {
        harness.report = {
          bytesSent: 1_300_000 + (step + 1) * 40_000,
          timestamp: 3_000 + (step + 1) * 1_000
        };
        await harness.adaptation.sample();
      }
      assert.equal(harness.adaptation.state().frameRate, 30, "five within-budget samples recovered the frame rate");
      assert.equal(harness.adaptation.state().resolutionScale, 1);
      assert.equal(harness.parameters.encodings[0].maxFramerate, 30);
      assert.equal(harness.parameters.encodings[0].scaleResolutionDownBy, 1);

      // Recovery of a resolution-degraded share must raise the frame rate
      // before shrinking the scale, mirroring the down-step order. Drive the
      // share all the way down: every 800 kbps window is over-limit, so each
      // pair of samples steps once — 7 steps to the 5 fps floor, then one
      // more pair steps the resolution.
      const window = { bytes: 0, timestamp: 10_000 };
      const sampleOverLimit = async () => {
        window.bytes += 100_000;
        window.timestamp += 1_000;
        harness.report = { bytesSent: window.bytes, timestamp: window.timestamp };
        await harness.adaptation.sample();
      };
      const sampleUnderLimit = async () => {
        window.bytes += 40_000;
        window.timestamp += 1_000;
        harness.report = { bytesSent: window.bytes, timestamp: window.timestamp };
        await harness.adaptation.sample();
      };
      for (let i = 0; i < 20 && harness.adaptation.state().resolutionScale < 1.25; i++) {
        await sampleOverLimit();
      }
      assert.equal(harness.adaptation.state().frameRate, 5, "the ladder bottoms out at the 5 fps floor");
      assert.equal(harness.adaptation.state().resolutionScale, 1.25, "resolution stepped down after the frame rate floor");

      for (let step = 0; step < 5; step++) {
        await sampleUnderLimit();
      }
      assert.equal(harness.adaptation.state().frameRate, 7, "frame rate recovered before resolution");
      assert.equal(harness.adaptation.state().resolutionScale, 1.25);
      for (let i = 0; i < 50 && harness.adaptation.state().resolutionScale > 1; i++) {
        await sampleUnderLimit();
      }
      assert.equal(harness.adaptation.state().frameRate, 30, "full frame rate recovered first");
      assert.equal(harness.adaptation.state().resolutionScale, 1, "resolution recovered last");
    } finally {
      harness.adaptation.stop();
    }
  }

  // Budget cuts must seed the frame rate from the last measured bitrate so a
  // degraded share does not overspend the new cap for two sampling windows.
  {
    const harness = makeSenderHarness();
    try {
      await harness.adaptation.update(500_000, 30);
      await harness.adaptation.sample();
      // 100 kB over 1 s = 800 kbps measured.
      harness.report = { bytesSent: 100_000, timestamp: 1_000 };
      await harness.adaptation.sample();

      // Cut to 200 kbps against an 800 kbps share: the share is 4x the cap,
      // so the frame rate is cut to ceil(15 × 200/800) = 4, floored at the
      // 5 fps minimum.
      await harness.adaptation.update(200_000, 15);
      assert.equal(harness.adaptation.state().frameRate, Math.max(5, Math.ceil(15 * 200_000 / 800_000)), "an over-cap share is cut proportionally, floored at 5 fps");
      assert.equal(harness.parameters.encodings[0].maxFramerate, 5);
      assert.equal(harness.parameters.encodings[0].maxBitrate, 200_000);
    } finally {
      harness.adaptation.stop();
    }
  }
  {
    // A frame-rate cap below the 5 fps floor is a hard ceiling: a budget cut must
    // not raise the encoder's maxFramerate above it.
    const harness = makeSenderHarness();
    try {
      await harness.adaptation.update(500_000, 3);
      await harness.adaptation.sample();
      harness.report = { bytesSent: 100_000, timestamp: 1_000 };
      await harness.adaptation.sample();
      await harness.adaptation.update(200_000, 3);
      assert.ok(harness.adaptation.state().frameRate <= 3, "the adapted frame rate stays within a 3 fps cap");
      assert.ok(harness.parameters.encodings[0].maxFramerate <= 3, "the encoder maxFramerate stays within a 3 fps cap");
    } finally {
      harness.adaptation.stop();
    }
  }
  {
    // Over-cap share: 800 kbps measured, cut to 400 kbps. Expected
    // ceil(15 × 400/800) = 8.
    const harness = makeSenderHarness();
    try {
      await harness.adaptation.update(500_000, 30);
      await harness.adaptation.sample();
      harness.report = { bytesSent: 100_000, timestamp: 1_000 };
      await harness.adaptation.sample();
      await harness.adaptation.update(400_000, 15);
      assert.equal(harness.adaptation.state().frameRate, Math.max(5, Math.ceil(15 * 400_000 / 800_000)), "an over-cap share is cut in proportion to the overshoot");
      assert.equal(harness.parameters.encodings[0].maxFramerate, 8);
    } finally {
      harness.adaptation.stop();
    }
  }
  {
    const harness = makeSenderHarness();
    try {
      await harness.adaptation.update(500_000, 30);
      await harness.adaptation.sample();
      // 50 kB over 4 s = 100 kbps measured: well under the new 200 kbps cap.
      harness.report = { bytesSent: 50_000, timestamp: 4_000 };
      await harness.adaptation.sample();
      const beforeCut = harness.adaptation.state().frameRate;
      await harness.adaptation.update(200_000, 15);
      // An under-cap share is not cut: it keeps its frame rate, clamped to
      // the new 15 fps maximum.
      assert.equal(harness.adaptation.state().frameRate, Math.min(beforeCut, 15), "an under-cap share keeps its frame rate");
      assert.equal(harness.parameters.encodings[0].maxFramerate, Math.min(beforeCut, 15));
    } finally {
      harness.adaptation.stop();
    }
  }

  // A same-budget update (profile or config refresh) must keep the learned
  // adaptation instead of resetting the share to full quality.
  {
    const harness = makeSenderHarness();
    try {
      await harness.adaptation.update(500_000, 30);
      await harness.adaptation.sample();
      harness.report = { bytesSent: 500_000, timestamp: 1_000 };
      await harness.adaptation.sample();
      harness.report = { bytesSent: 1_300_000, timestamp: 2_000 };
      await harness.adaptation.sample();
      assert.equal(harness.adaptation.state().frameRate, 24);

      await harness.adaptation.update(500_000, 30);
      assert.equal(harness.adaptation.state().frameRate, 24, "a same-budget refresh keeps the learned frame rate");
      assert.equal(harness.parameters.encodings[0].maxFramerate, 24, "the learned frame rate is reapplied to the sender");
    } finally {
      harness.adaptation.stop();
    }
  }

  // An in-flight sample from before an update belongs to the old generation
  // and must not feed the new generation's counters.
  {
    let statsProvider = () => Promise.resolve(new Map());
    const parameters = { encodings: [{}] };
    const sender = {
      getParameters() {
        return structuredClone(parameters);
      },
      async setParameters(next) {
        parameters = next;
      },
      getStats() {
        return statsProvider();
      }
    };
    const adaptation = createScreenShareAdaptation(sender);
    try {
      await adaptation.update(600_000, 30);
      const outbound = (bytesSent, timestamp) => new Map([["outbound", {
        type: "outbound-rtp", kind: "video", bytesSent, timestamp
      }]]);
      statsProvider = () => Promise.resolve(outbound(0, 0));
      await adaptation.sample(); // baseline: previous window recorded

      // Park a sample inside getStats, then move the sampler to a new
      // generation before releasing it with a stale over-limit delta.
      let releaseStats;
      statsProvider = () => new Promise((resolve) => { releaseStats = resolve; });
      const parked = adaptation.sample();
      await adaptation.update(600_000, 30);
      releaseStats(outbound(10_000_000, 1_000));
      await parked;

      // With the guard working, the stale sample left nothing behind — and
      // the same-budget update cleared the baseline — so the first live
      // window re-baselines and two more over-limit windows are needed. A
      // broken guard would leak the stale delta in and step down one window
      // early.
      statsProvider = () => Promise.resolve(outbound(20_000_000, 2_000));
      await adaptation.sample();
      statsProvider = () => Promise.resolve(outbound(30_000_000, 3_000));
      await adaptation.sample();
      assert.equal(adaptation.state().frameRate, 30, "the stale generation's sample did not leak into the counters");
      statsProvider = () => Promise.resolve(outbound(40_000_000, 4_000));
      await adaptation.sample();
      assert.equal(adaptation.state().frameRate, 24, "two evaluated over-limit windows step down exactly once");
      assert.equal(adaptation.state().resolutionScale, 1);
    } finally {
      adaptation.stop();
    }
  }

  // stop() must silence the sampler: no further stats reads or writes.
  {
    const harness = makeSenderHarness();
    await harness.adaptation.update(500_000, 30);
    const readsAtStop = harness.statsReads;
    harness.adaptation.stop();
    harness.report = { bytesSent: 10_000_000, timestamp: 60_000 };
    await harness.adaptation.sample();
    assert.equal(harness.statsReads, readsAtStop, "sample after stop must not read stats");
    assert.equal(harness.adaptation.state().frameRate, 30, "stop freezes the learned state");
    await harness.adaptation.update(400_000, 20);
    assert.equal(harness.adaptation.state().maxFrameRate, 30, "update after stop is ignored");
    assert.equal(harness.parameters.encodings[0].maxBitrate, 500_000, "update after stop does not touch the sender");
  }

  {
    // A starving encoder: the screen offers ten frames a second, the encoder
    // makes one every few seconds and stays inside its budget.
    const { screenShareStarving } = require("../web/js/screen-share-adaptation.js");
    const starving = { encodedFrameRate: 0.2, sourceFrameRate: 10, bitrate: 150_000, maxBitrate: 180_000 };
    assert.equal(screenShareStarving(starving), true);
    assert.equal(screenShareStarving({ ...starving, sourceFrameRate: 0.3, bitrate: 5_000 }), false,
      "a screen that hardly changes is not starving");
    assert.equal(screenShareStarving({ ...starving, encodedFrameRate: 5 }), false, "five frames a second is fed");
    assert.equal(screenShareStarving({ ...starving, sourceFrameRate: NaN }), true,
      "without a source report, a spent budget for less than a frame a second counts");
    assert.equal(screenShareStarving({ ...starving, sourceFrameRate: NaN, bitrate: 20_000 }), false,
      "without a source report, a quiet screen is left alone");
    assert.equal(screenShareStarving({ ...starving, encodedFrameRate: NaN }), false, "no frame count, no verdict");

    const makeFedSender = () => {
      const fed = { parameters: { encodings: [{}] }, time: 0, bytes: 0, encoded: 0, sourceFrames: 0 };
      fed.sender = {
        getParameters: () => structuredClone(fed.parameters),
        async setParameters(next) { fed.parameters = next; },
        async getStats() {
          return new Map([
            ["outbound", { type: "outbound-rtp", kind: "video", bytesSent: fed.bytes, timestamp: fed.time,
              framesEncoded: fed.encoded, codecId: fed.codec ? "codec" : undefined }],
            ["source", { type: "media-source", kind: "video", frames: fed.sourceFrames }],
            ...(fed.codec ? [["codec", { type: "codec", mimeType: fed.codec }]] : [])
          ]);
        }
      };
      fed.adaptation = createScreenShareAdaptation(fed.sender);
      // One 5 s sampling window: frames encoded, frames the screen offered,
      // and bytes sent (93 750 bytes is 150 kbps).
      fed.window = async (encodedFrames, sourceFrames = 50, bytes = 93_750) => {
        fed.time += 5_000;
        fed.bytes += bytes;
        fed.encoded += encodedFrames;
        fed.sourceFrames += sourceFrames;
        await fed.adaptation.sample();
      };
      // One 2 s window, as sampled for a while after a codec change (37 500
      // bytes is 150 kbps; the screen offers ten frames a second).
      fed.shortWindow = async (encodedFrames, sourceFrames = 20, bytes = 37_500) => {
        fed.time += 2_000;
        fed.bytes += bytes;
        fed.encoded += encodedFrames;
        fed.sourceFrames += sourceFrames;
        await fed.adaptation.sample();
      };
      return fed;
    };

    const fed = makeFedSender();
    try {
      await fed.adaptation.update(180_000, 15);
      await fed.adaptation.sample(); // baseline
      await fed.window(1);
      assert.equal(fed.adaptation.state().resolutionScale, 1, "one starved window is not enough");
      await fed.window(1);
      assert.equal(fed.adaptation.state().resolutionScale, 1.5, "two starved windows shrink the picture to the next size");
      assert.equal(fed.parameters.encodings[0].scaleResolutionDownBy, 1.5);
      await fed.window(1);
      await fed.window(1);
      assert.equal(fed.adaptation.state().resolutionScale, 2, "still starving: the next size");
      for (let index = 0; index < 12; index += 1) await fed.window(35);
      assert.equal(fed.adaptation.state().resolutionScale, 2, "recovery does not walk back into a resolution that starved");
      assert.equal(fed.adaptation.state().frameRate, 15, "starvation does not touch the frame-rate cap");

      // A larger budget may feed the larger picture again.
      await fed.adaptation.update(400_000, 15);
      for (let index = 0; index < 7; index += 1) await fed.window(35);
      assert.ok(fed.adaptation.state().resolutionScale < 2, "a larger budget lets the picture grow again");
    } finally {
      fed.adaptation.stop();
    }

    // A document on screen: the screen itself offers a frame now and then.
    const quiet = makeFedSender();
    try {
      await quiet.adaptation.update(180_000, 15);
      await quiet.adaptation.sample();
      for (let index = 0; index < 6; index += 1) await quiet.window(1, 1, 4_000);
      assert.equal(quiet.adaptation.state().resolutionScale, 1, "a quiet screen keeps its full resolution");
    } finally {
      quiet.adaptation.stop();
    }

    // What starvation taught belongs to the codec that starved: a share that
    // shrank in VP9 is full size again once it is sent in AV1, instead of
    // staying small for the three minutes the starved size is ruled out.
    const switching = makeFedSender();
    try {
      switching.codec = "video/VP9";
      await switching.adaptation.update(180_000, 15);
      await switching.adaptation.sample();
      await switching.window(1);
      await switching.window(1);
      assert.equal(switching.adaptation.state().resolutionScale, 1.5);
      switching.codec = "video/AV1";
      await switching.window(1);
      assert.equal(switching.adaptation.state().resolutionScale, 1, "full size as soon as the codec that starved is gone");
      assert.equal(switching.parameters.encodings[0].scaleResolutionDownBy, 1);
      await switching.window(1);
      assert.equal(switching.adaptation.state().resolutionScale, 1,
        "the window in which the codec changed starts a new baseline; one starved window after it is not enough");
      for (let index = 0; index < 6; index += 1) await switching.window(45);
      assert.equal(switching.adaptation.state().resolutionScale, 1);
      // Back in the codec that starved: not into the slideshow a second time.
      switching.codec = "video/VP9";
      await switching.window(45);
      assert.equal(switching.adaptation.state().resolutionScale, 1.5, "the size that starved a codec is remembered for it");
      assert.equal(switching.parameters.encodings[0].scaleResolutionDownBy, 1.5);
      for (let index = 0; index < 12; index += 1) await switching.window(35);
      assert.equal(switching.adaptation.state().resolutionScale, 1.5, "and stays ruled out while that codec is in use");
      // A larger budget forgets it for every codec.
      await switching.adaptation.update(400_000, 15);
      switching.codec = "video/AV1";
      await switching.window(45);
      switching.codec = "video/VP9";
      await switching.window(45);
      assert.ok(switching.adaptation.state().resolutionScale <= 1.5);
      // Recovery does not count the 20 s of faster sampling after a codec
      // change (four of these 5 s windows).
      for (let index = 0; index < 16; index += 1) await switching.window(45);
      assert.equal(switching.adaptation.state().resolutionScale, 1, "after a larger budget the picture grows back in any codec");
    } finally {
      switching.adaptation.stop();
    }

    // A codec change must not drop the low-budget floor when another codec's
    // starvation is still on record: VP9 starved 1080p at 180 kbps (1.5), the
    // budget fell to 90 kbps (floor 3), then the room moved to AV1. Without
    // the floor in noteSentCodec the encoder went back to 1080p at 90 kbps.
    const learned = makeFedSender();
    learned.sender.track = { enabled: true, getSettings: () => ({ width: 1920, height: 1080 }) };
    try {
      learned.codec = "video/VP9";
      await learned.adaptation.update(180_000, 15);
      await learned.adaptation.sample();
      await learned.window(1);
      await learned.window(1);
      assert.equal(learned.adaptation.state().resolutionScale, 1.5, "VP9 starved at 1080p");
      await learned.adaptation.update(90_000, 10);
      assert.equal(learned.adaptation.state().resolutionScale, 3);
      learned.codec = "video/AV1";
      await learned.window(1);
      assert.equal(learned.adaptation.state().resolutionScale, 3, "a codec change keeps the budget floor");
      assert.equal(learned.parameters.encodings[0].scaleResolutionDownBy, 3);
      // Lifting the floor restores the size that was in force before it.
      await learned.adaptation.update(400_000, 15);
      assert.equal(learned.adaptation.state().resolutionScale, 1.5, "the floor clears back to the pre-floor size");
    } finally {
      learned.adaptation.stop();
    }

    // After a codec change the sampler runs every 2 s for 20 s: a share that
    // starves in the new codec shrinks two short windows after the change was
    // seen, not two 5 s windows after it.
    const quick = makeFedSender();
    try {
      quick.codec = "video/AV1";
      await quick.adaptation.update(180_000, 15);
      await quick.adaptation.sample();
      await quick.window(45);
      assert.equal(quick.adaptation.state().sampleIntervalMs, 5000);
      quick.adaptation.codecChanged();
      assert.equal(quick.adaptation.state().sampleIntervalMs, 2000, "the app's codec pick makes the sampler look sooner");
      quick.codec = "video/VP9";
      await quick.shortWindow(1);
      await quick.shortWindow(1);
      assert.equal(quick.adaptation.state().resolutionScale, 1, "one starved window after the change is not enough");
      await quick.shortWindow(1);
      assert.equal(quick.adaptation.state().resolutionScale, 1.5, "two starved 2 s windows shrink the picture");
      await quick.shortWindow(1);
      await quick.shortWindow(1);
      assert.equal(quick.adaptation.state().resolutionScale, 1.5,
        "the window right after the size change holds the new size's keyframe and is not judged");
      await quick.shortWindow(1);
      assert.equal(quick.adaptation.state().resolutionScale, 2, "still starving after it: the next size");
      // Short windows over the budget do not touch the frame-rate cap.
      for (let index = 0; index < 4; index += 1) await quick.shortWindow(14, 20, 60_000);
      assert.equal(quick.adaptation.state().frameRate, 15, "the bitrate rule does not read 2 s windows");
      for (let index = 0; index < 6; index += 1) await quick.shortWindow(14);
      assert.equal(quick.adaptation.state().sampleIntervalMs, 5000, "20 s after the change the sampler is back at 5 s");
      assert.equal(quick.adaptation.state().resolutionScale, 2);
    } finally {
      quick.adaptation.stop();
    }

    // The faster sampler keeps the rule: a screen that offers nothing after a
    // codec change is not shrunk, and a change the app did not announce is
    // sampled faster as well.
    const still = makeFedSender();
    try {
      still.codec = "video/AV1";
      await still.adaptation.update(180_000, 15);
      await still.adaptation.sample();
      await still.window(45);
      still.codec = "video/VP9";
      await still.window(1, 1, 4_000);
      assert.equal(still.adaptation.state().sampleIntervalMs, 2000, "a codec change seen in the stats is sampled faster");
      for (let index = 0; index < 6; index += 1) await still.shortWindow(0, 0, 1_500);
      assert.equal(still.adaptation.state().resolutionScale, 1, "a still screen keeps its full size after a codec change");
    } finally {
      still.adaptation.stop();
    }

    // A frame counter that starts again (a replaced stream) says nothing.
    const restarted = makeFedSender();
    try {
      await restarted.adaptation.update(180_000, 15);
      await restarted.adaptation.sample();
      await restarted.window(45);
      for (let index = 0; index < 3; index += 1) {
        restarted.encoded -= 400;
        await restarted.window(0);
      }
      assert.equal(restarted.adaptation.state().resolutionScale, 1, "a counter running backwards is not starvation");
    } finally {
      restarted.adaptation.stop();
    }

    // A fed sender with the track the app disables on a pause, a count of its
    // stats reads and parameter writes, and reads that can be made to throw.
    const makeSwitchableSender = () => {
      const switchable = makeFedSender();
      Object.assign(switchable, { statsReads: 0, writes: 0, failParameterReads: 0, failStatsReads: 0 });
      const { getParameters, setParameters, getStats } = switchable.sender;
      switchable.sender.track = { enabled: true };
      switchable.sender.getParameters = () => {
        if (switchable.failParameterReads > 0) {
          switchable.failParameterReads -= 1;
          throw new Error("getParameters failed");
        }
        return getParameters();
      };
      switchable.sender.setParameters = async (next) => {
        switchable.writes += 1;
        await setParameters(next);
      };
      switchable.sender.getStats = () => {
        switchable.statsReads += 1;
        if (switchable.failStatsReads > 0) {
          switchable.failStatsReads -= 1;
          throw new Error("getStats failed");
        }
        const stats = getStats();
        const afterStatsRead = switchable.afterStatsRead;
        switchable.afterStatsRead = undefined;
        afterStatsRead?.();
        return stats;
      };
      // What setVideoSending and writeSenderEncodingActive in app.js do to the
      // screen sender for a pause and for the resume.
      switchable.switchSending = (enabled) => {
        switchable.parameters.encodings.forEach((encoding) => { encoding.active = enabled; });
        switchable.sender.track.enabled = enabled;
      };
      // A 5 s window of a switched-off share as Chromium reports it: the
      // source's frames are still counted (15 a second), none is encoded and
      // nothing is sent.
      switchable.switchedOffWindow = () => switchable.window(0, 75, 0);
      // A 5 s window in which every offered frame is encoded, at 300 kbps.
      switchable.healthyWindow = () => switchable.window(75, 75, 187_500);
      // A 5 s window at 480 kbps.
      switchable.overLimitWindow = () => switchable.window(75, 75, 300_000);
      return switchable;
    };

    // A share paused to protect audio is not a starving encoder. Measured in
    // Chromium before this was told apart: the size went to 1.5 after 10 s of
    // pause, 2 after 20 s and 3 after 30 s, and a 1080p share came back at
    // 640x360 for the three minutes a starved size is ruled out.
    const paused = makeSwitchableSender();
    try {
      await paused.adaptation.update(400_000, 15);
      await paused.adaptation.sample();
      await paused.overLimitWindow();
      await paused.overLimitWindow();
      assert.equal(paused.adaptation.state().frameRate, 12, "two windows over the budget teach a frame-rate cap");
      await paused.healthyWindow();
      paused.switchSending(false);
      const writesBeforePause = paused.writes;
      for (let index = 1; index <= 8; index += 1) {
        await paused.switchedOffWindow();
        assert.equal(paused.adaptation.state().resolutionScale, 1, `the size stands after ${index * 5} s of pause`);
        assert.equal(paused.adaptation.state().frameRate, 12, `the frame-rate cap stands after ${index * 5} s of pause`);
      }
      assert.equal(paused.writes, writesBeforePause, "the sampler writes nothing to a switched-off sender");
      assert.equal(paused.parameters.encodings[0].scaleResolutionDownBy, 1);
      assert.equal(paused.parameters.encodings[0].maxFramerate, 12);
      assert.equal(paused.parameters.encodings[0].active, false);

      // After the resume the first sample only sets a baseline and recovery
      // counts five windows from there: the healthy window from before the
      // pause is not one of them.
      paused.switchSending(true);
      for (let index = 0; index < 5; index += 1) await paused.healthyWindow();
      assert.equal(paused.adaptation.state().frameRate, 12, "four judged windows after the resume are not yet a recovery step");
      await paused.healthyWindow();
      assert.equal(paused.adaptation.state().frameRate, 15, "the fifth judged window after the resume is");
      assert.equal(paused.adaptation.state().resolutionScale, 1);
    } finally {
      paused.adaptation.stop();
    }

    // Nor is a paused share one with room to spare: it sends nothing, which
    // the bitrate rule read as inside the budget, and the cap climbed a step
    // every 25 s of pause. These are the stats of a browser that offers about
    // a frame a second from a disabled track (Firefox).
    const idle = makeSwitchableSender();
    try {
      await idle.adaptation.update(180_000, 15);
      await idle.adaptation.sample();
      for (let index = 0; index < 4; index += 1) await idle.window(75, 75, 150_000);
      assert.equal(idle.adaptation.state().frameRate, 9);
      idle.switchSending(false);
      const writesBeforePause = idle.writes;
      for (let index = 1; index <= 8; index += 1) {
        await idle.window(0, 5, 0);
        assert.equal(idle.adaptation.state().frameRate, 9, `the frame-rate cap does not climb in ${index * 5} s of pause`);
      }
      assert.equal(idle.adaptation.state().resolutionScale, 1);
      assert.equal(idle.writes, writesBeforePause);
      assert.equal(idle.parameters.encodings[0].maxFramerate, 9);
    } finally {
      idle.adaptation.stop();
    }

    // A pause that begins or ends inside a sampling window: the window it
    // begins in is not judged, nothing counted before it is carried over it,
    // and the stretch from the resume to the first sample after it (the
    // keyframe the resume costs) is not judged either.
    const resumed = makeSwitchableSender();
    try {
      await resumed.adaptation.update(180_000, 15);
      await resumed.adaptation.sample();
      await resumed.window(45);
      await resumed.window(1);
      resumed.switchSending(false);
      // Half a second of frames, then the pause.
      await resumed.window(7, 75, 9_000);
      assert.equal(resumed.adaptation.state().resolutionScale, 1, "the window a pause began in is not judged");
      await resumed.switchedOffWindow();
      resumed.switchSending(true);
      await resumed.window(1, 75, 600_000);
      assert.equal(resumed.adaptation.state().resolutionScale, 1, "the first sample after the resume passes no verdict");
      await resumed.window(1);
      assert.equal(resumed.adaptation.state().resolutionScale, 1,
        "one starved window after the resume is not enough: the one from before the pause does not count");
      await resumed.window(1);
      assert.equal(resumed.adaptation.state().resolutionScale, 1.5, "a share that starves after the resume shrinks as any other");
      assert.equal(resumed.parameters.encodings[0].scaleResolutionDownBy, 1.5);
    } finally {
      resumed.adaptation.stop();
    }

    // The second sample after the resume judges only what was sent since the
    // first: the 960 kbps of the resume's own window are not in its verdict.
    const burst = makeSwitchableSender();
    try {
      await burst.adaptation.update(180_000, 15);
      await burst.adaptation.sample();
      await burst.window(45);
      burst.switchSending(false);
      await burst.switchedOffWindow();
      await burst.switchedOffWindow();
      burst.switchSending(true);
      await burst.window(45, 50, 600_000);
      await burst.window(45);
      await burst.window(45, 50, 150_000);
      assert.equal(burst.adaptation.state().frameRate, 15, "one window over the budget since the resume is not enough");
      await burst.window(45, 50, 150_000);
      assert.equal(burst.adaptation.state().frameRate, 12, "two are");
      assert.equal(burst.adaptation.state().resolutionScale, 1);
    } finally {
      burst.adaptation.stop();
    }

    // A pause shorter than a sampling window, begun and ended between two
    // samples, is not seen: its window is judged like any other and counts as
    // one starved sample at most, which is not enough to shrink.
    const blink = makeSwitchableSender();
    try {
      await blink.adaptation.update(180_000, 15);
      await blink.adaptation.sample();
      await blink.window(45);
      blink.switchSending(false);
      blink.switchSending(true);
      await blink.window(7, 75, 14_000);
      await blink.window(45);
      await blink.window(45);
      assert.equal(blink.adaptation.state().resolutionScale, 1);
    } finally {
      blink.adaptation.stop();
    }

    // A share that is not paused and starves shrinks exactly as it did, with
    // a track and with encodings marked active: a size every second starved
    // window, and the starved size ruled out for 36 samples.
    const sending = makeSwitchableSender();
    try {
      sending.switchSending(true);
      await sending.adaptation.update(180_000, 15);
      await sending.adaptation.sample();
      const sizes = [];
      for (let index = 0; index < 6; index += 1) {
        await sending.window(1);
        sizes.push(sending.adaptation.state().resolutionScale);
      }
      assert.deepEqual(sizes, [1, 1.5, 1.5, 2, 2, 3]);
      assert.equal(sending.parameters.encodings[0].scaleResolutionDownBy, 3);
      assert.equal(sending.adaptation.state().frameRate, 15);
      let fedWindows = 0;
      while (sending.adaptation.state().resolutionScale === 3 && fedWindows < 100) {
        await sending.window(45);
        fedWindows += 1;
      }
      assert.equal(fedWindows, 40, "36 samples of hold and five within the budget before the picture grows a step");
      assert.equal(sending.adaptation.state().resolutionScale, 2.75);
    } finally {
      sending.adaptation.stop();
    }

    // A share started while video is paused: startScreenShare leaves the new
    // track enabled and only the encodings off, in which state Firefox goes
    // on counting source frames as well.
    const startedPaused = makeSwitchableSender();
    try {
      startedPaused.parameters.encodings[0].active = false;
      await startedPaused.adaptation.update(400_000, 15);
      assert.equal(startedPaused.parameters.encodings[0].active, false, "setting the budget does not switch the sender on");
      await startedPaused.adaptation.sample();
      for (let index = 1; index <= 8; index += 1) {
        await startedPaused.switchedOffWindow();
        assert.equal(startedPaused.adaptation.state().resolutionScale, 1,
          `a share started while paused keeps its size after ${index * 5} s`);
      }
      assert.equal(startedPaused.parameters.encodings[0].scaleResolutionDownBy, 1);
      startedPaused.parameters.encodings[0].active = true;
      for (let index = 0; index < 4; index += 1) await startedPaused.healthyWindow();
      assert.equal(startedPaused.adaptation.state().resolutionScale, 1);
      assert.equal(startedPaused.adaptation.state().frameRate, 15);
    } finally {
      startedPaused.adaptation.stop();
    }

    // The track disabled with the encodings still on (the write that switches
    // them off can fail): the encoder is fed black frames, which say nothing
    // about what the share costs.
    const blackFrames = makeSwitchableSender();
    try {
      await blackFrames.adaptation.update(180_000, 15);
      await blackFrames.adaptation.sample();
      for (let index = 0; index < 4; index += 1) await blackFrames.window(75, 75, 150_000);
      assert.equal(blackFrames.adaptation.state().frameRate, 9);
      blackFrames.sender.track.enabled = false;
      for (let index = 0; index < 8; index += 1) await blackFrames.window(75, 75, 2_000);
      assert.equal(blackFrames.adaptation.state().frameRate, 9, "black frames from a disabled track are no reason to climb");
    } finally {
      blackFrames.adaptation.stop();
    }

    // A sender that reports no encodings is not one that was switched off:
    // it is measured as before.
    const bare = makeSwitchableSender();
    try {
      bare.sender.getParameters = () => ({});
      await bare.adaptation.update(180_000, 15);
      await bare.adaptation.sample();
      await bare.window(1);
      await bare.window(1);
      assert.equal(bare.adaptation.state().resolutionScale, 1.5);
    } finally {
      bare.adaptation.stop();
    }

    // A codec picked during a pause: the faster sampling waits for the
    // resume, when the new encoder first runs, and nothing is judged before.
    const announced = makeSwitchableSender();
    try {
      announced.codec = "video/AV1";
      await announced.adaptation.update(180_000, 15);
      await announced.adaptation.sample();
      await announced.window(45);
      announced.switchSending(false);
      announced.adaptation.codecChanged();
      for (let index = 0; index < 12; index += 1) await announced.shortWindow(0, 30, 0);
      assert.equal(announced.adaptation.state().resolutionScale, 1, "24 s of pause sampled every 2 s shrink nothing");
      assert.equal(announced.adaptation.state().sampleIntervalMs, 2000, "the faster sampling is still to come");
      announced.codec = "video/VP9";
      announced.switchSending(true);
      await announced.shortWindow(1);
      await announced.shortWindow(1);
      assert.equal(announced.adaptation.state().resolutionScale, 1);
      await announced.shortWindow(1);
      assert.equal(announced.adaptation.state().resolutionScale, 1.5,
        "starving in the new codec after the resume: two short windows after the baseline");
      for (let index = 0; index < 9; index += 1) await announced.shortWindow(14);
      assert.equal(announced.adaptation.state().sampleIntervalMs, 5000, "20 s after the resume the sampler is back at 5 s");
    } finally {
      announced.adaptation.stop();
    }

    // A sender that throws once must not stop the sampler for the rest of
    // the share. Whether that one sample rejects is not pinned.
    const throwing = makeSwitchableSender();
    try {
      await throwing.adaptation.update(400_000, 15);
      await throwing.adaptation.sample();

      throwing.failStatsReads = 1;
      await throwing.overLimitWindow().catch(() => {});
      let readsBefore = throwing.statsReads;
      await throwing.overLimitWindow();
      await throwing.overLimitWindow();
      assert.equal(throwing.statsReads, readsBefore + 2, "the sampler reads stats again after a getStats that threw");
      assert.equal(throwing.adaptation.state().frameRate, 12);
      assert.equal(throwing.parameters.encodings[0].maxFramerate, 12);

      // getParameters throws while the sampler writes a step: the step is in
      // the sampler and not in the sender until the next write.
      await throwing.overLimitWindow();
      throwing.afterStatsRead = () => { throwing.failParameterReads = 1; };
      await throwing.overLimitWindow().catch(() => {});
      assert.equal(throwing.failParameterReads, 0, "the write of the step is what threw");
      assert.equal(throwing.adaptation.state().frameRate, 9);
      assert.equal(throwing.parameters.encodings[0].maxFramerate, 12);
      readsBefore = throwing.statsReads;
      await throwing.overLimitWindow();
      await throwing.overLimitWindow();
      assert.equal(throwing.statsReads, readsBefore + 2, "the sampler reads stats again after a getParameters that threw");
      assert.equal(throwing.adaptation.state().frameRate, 7, "and steps again");
      assert.equal(throwing.parameters.encodings[0].maxFramerate, 7, "its next write brings the sender level with it");

      // getParameters throws at whatever reads it next: the check whether
      // the sender is switched off. A sender that cannot say is measured as
      // it was before there was such a check, so no sample is lost.
      throwing.failParameterReads = 1;
      readsBefore = throwing.statsReads;
      for (let index = 0; index < 4; index += 1) await throwing.overLimitWindow();
      assert.equal(throwing.failParameterReads, 0);
      assert.equal(throwing.statsReads, readsBefore + 4, "a failed read of the parameters costs no sample");
      assert.equal(throwing.adaptation.state().frameRate, 5);
      assert.equal(throwing.parameters.encodings[0].maxFramerate, 5);
    } finally {
      throwing.adaptation.stop();
    }
  }

  // A participant raising the screen-share frame-rate limit gets the new rate
  // at once (reset), while a plain budget refresh keeps the learned rate and
  // recovers in steps.
  {
    const capped = makeSenderHarness();
    try {
      await capped.adaptation.update(600000, 30);
      await capped.adaptation.update(600000, 5);
      assert.equal(capped.adaptation.state().frameRate, 5);
      await capped.adaptation.update(600000, 30);
      assert.equal(capped.adaptation.state().frameRate, 5, "without reset the learned rate is kept");
      await capped.adaptation.update(600000, 30, { reset: true });
      assert.equal(capped.adaptation.state().frameRate, 30, "reset starts at the full new rate");
      assert.equal(capped.parameters.encodings[0].maxFramerate, 30);
      await capped.adaptation.update(600000, 30, { reset: true });
      assert.equal(capped.adaptation.state().frameRate, 30, "a same-budget reset still applies");
    } finally {
      capped.adaptation.stop();
    }
  }

  // Under the lowest rung's budget a full-size screen is never carried (a
  // 1080p AV1 share decoded nothing at 90 kbps): the share starts at about
  // 360 lines and stays at least that small for as long as the budget does.
  {
    const withScreen = (width, height) => {
      const harness = makeSenderHarness();
      harness.sender.track = { enabled: true, getSettings: () => ({ width, height }) };
      return harness;
    };
    // Within-budget 5 s windows: 10 kB is 16 kbps.
    const quietWindows = async (harness, count) => {
      for (let index = 0; index < count; index += 1) {
        harness.report = {
          bytesSent: harness.report.bytesSent + 10_000,
          timestamp: harness.report.timestamp + 5_000
        };
        await harness.adaptation.sample();
      }
    };

    const fullHD = withScreen(1920, 1080);
    try {
      await fullHD.adaptation.update(90_000, 10);
      assert.equal(fullHD.adaptation.state().resolutionScale, 3, "1080p starts at 640x360 on the 90 kbps floor");
      assert.equal(fullHD.parameters.encodings[0].scaleResolutionDownBy, 3);
      assert.equal(fullHD.parameters.degradationPreference, "maintain-resolution");
      await fullHD.adaptation.sample();
      await quietWindows(fullHD, 12);
      assert.equal(fullHD.adaptation.state().resolutionScale, 3, "recovery does not grow the picture past the floor");
      await fullHD.adaptation.update(120_000, 10);
      assert.equal(fullHD.adaptation.state().resolutionScale, 3, "a budget still under the threshold keeps the floor");

      // A budget above the threshold lifts the floor and brings back the size
      // from before it: a brief dip to the lowest rung must not leave a text
      // share at 640x360 for the minutes the 0.25 recovery steps take.
      await fullHD.adaptation.update(400_000, 10);
      assert.equal(fullHD.adaptation.state().resolutionScale, 1, "the floor clears back to the size before it");
      assert.equal(fullHD.parameters.encodings[0].scaleResolutionDownBy, 1);
    } finally {
      fullHD.adaptation.stop();
    }

    const fedBudget = withScreen(1920, 1080);
    try {
      await fedBudget.adaptation.update(180_000, 15);
      assert.equal(fedBudget.adaptation.state().resolutionScale, 1,
        "180 kbps is left to the per-codec starvation rule (AV1 carries 1080p there)");
    } finally {
      fedBudget.adaptation.stop();
    }

    const large = withScreen(2560, 1600);
    try {
      await large.adaptation.update(90_000, 10);
      assert.ok(Math.abs(large.adaptation.state().resolutionScale - 1600 / 360) < 1e-9,
        "a screen above 1080p also comes down to about 360 lines, past the 3x bitrate cap");
      assert.ok(Math.abs(large.parameters.encodings[0].scaleResolutionDownBy - 1600 / 360) < 1e-9);
      await large.adaptation.update(400_000, 10);
      assert.equal(large.adaptation.state().resolutionScale, 1, "without the floor the size before it comes back");
    } finally {
      large.adaptation.stop();
    }

    const huge = withScreen(7680, 4320);
    try {
      await huge.adaptation.update(90_000, 10);
      assert.equal(huge.adaptation.state().resolutionScale, 6, "the floor scale is capped");
    } finally {
      huge.adaptation.stop();
    }

    const portrait = withScreen(1080, 2400);
    try {
      await portrait.adaptation.update(90_000, 10);
      assert.equal(portrait.adaptation.state().resolutionScale, 3, "a portrait screen counts its shorter side");
    } finally {
      portrait.adaptation.stop();
    }

    const small = withScreen(640, 360);
    try {
      await small.adaptation.update(90_000, 10);
      assert.equal(small.adaptation.state().resolutionScale, 1, "a screen already that small is not shrunk");
    } finally {
      small.adaptation.stop();
    }

    const unknown = makeSenderHarness();
    try {
      unknown.sender.track = { enabled: true, getSettings: () => { throw new Error("ended"); } };
      await unknown.adaptation.update(90_000, 10);
      assert.equal(unknown.adaptation.state().resolutionScale, 1, "a capture of unknown size keeps its scale");
    } finally {
      unknown.adaptation.stop();
    }

    // A codec change at the floor keeps it, and the floor is no lesson about
    // the codec: it does not follow the share into a larger budget.
    const switching = withScreen(1920, 1080);
    let codec = "video/VP9";
    const plainStats = switching.sender.getStats;
    switching.sender.getStats = async () => {
      const stats = await plainStats();
      stats.get("outbound").codecId = "codec";
      stats.set("codec", { type: "codec", mimeType: codec });
      return stats;
    };
    try {
      await switching.adaptation.update(90_000, 10);
      await switching.adaptation.sample();
      codec = "video/AV1";
      await quietWindows(switching, 1);
      assert.equal(switching.adaptation.state().resolutionScale, 3, "a codec change keeps the budget floor");
      await quietWindows(switching, 12);
      assert.equal(switching.adaptation.state().resolutionScale, 3);
    } finally {
      switching.adaptation.stop();
    }
  }

  console.log("Screen-share adaptation tests passed");
}

main().then(() => {
  console.log("Screen-share adaptation tests passed");
}).catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
