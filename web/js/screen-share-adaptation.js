(function (root) {
  const sampleIntervalMs = 5000;
  // For a while after a codec change the sampler runs faster. A full-size
  // keyframe in a codec that cannot carry the picture costs seconds of
  // bitrate, and at 5 s a sample the share stood still for 10 to 15 s before
  // two starved samples had been seen and it shrank.
  const codecChangeSampleIntervalMs = 2000;
  const codecChangeFastMs = 20000;
  const minimumFrameRate = 5;
  const maximumResolutionScale = 3;
  // Consecutive within-budget samples before one recovery step up. Mirrors
  // the camera ladder's asymmetric 2-down / N-up hysteresis so a share that
  // was degraded by transient congestion steps back up instead of staying at
  // the floor forever.
  const underLimitSamplesToRecover = 5;
  // An encoder held at full resolution on a small budget can starve: it uses
  // the budget and still makes a frame every few seconds. Measured at
  // 180 kbps with a 1920x1080 screen: VP9 2 frames in 12 s and VP8 12, against
  // 87 and 90 at 960x540. Its bitrate stays inside the cap, so the over-limit
  // rule above never sees it.
  const starvationFrameRate = 2;
  const starvationSourceFrameRate = 4;
  const starvationSamples = 2;
  const starvationScales = [1, 1.5, 2, 3];
  // Samples (of 5 s) a starved resolution stays ruled out before recovery may
  // try it again.
  const starvationHoldSamples = 36;
  // Under the lowest camera rung's budget a full-size screen cannot be
  // carried at all. Measured at 90 kbps on a 400 kbit link with 1% loss: a
  // 1080p AV1 share decoded 0 frames in 12 s (each keyframe is seconds of
  // budget, lost and asked for again before it lands), 720p 1, and the same
  // screen at 640x360 120 of 120. Below this budget the share starts at
  // about 360 lines and recovery does not grow it past that.
  const lowBudgetBitrate = 150000;
  const lowBudgetLines = 360;
  // Beyond the 3x the bitrate rule may reach, so a 1600- or 2160-line
  // screen still comes down to about 360 lines.
  const maximumLowBudgetScale = 6;

  // The scale that brings a capture of this size to about lowBudgetLines.
  // The shorter side counts, so a portrait screen is not cut below it.
  function lowBudgetScale(track) {
    let settings;
    try {
      settings = track?.getSettings?.() || {};
    } catch (_) {
      return 1;
    }
    const sides = [settings.width, settings.height].filter((side) => Number.isFinite(side) && side > 0);
    if (!sides.length) return 1;
    return Math.min(maximumLowBudgetScale, Math.max(1, Math.min(...sides) / lowBudgetLines));
  }

  // Whether the encoder is starving. Where the browser reports the frames its
  // video source delivers, it is what the screen offers against what the
  // encoder makes: a screen that does not change offers nothing and is never
  // starving. Without that report, only an encoder that spends half its
  // budget on less than a frame a second counts.
  function screenShareStarving({ encodedFrameRate, sourceFrameRate, bitrate, maxBitrate }) {
    if (!Number.isFinite(encodedFrameRate)) return false;
    if (Number.isFinite(sourceFrameRate)) {
      return sourceFrameRate >= starvationSourceFrameRate && encodedFrameRate < starvationFrameRate;
    }
    return encodedFrameRate < 1 && Number.isFinite(bitrate) && maxBitrate > 0 && bitrate >= maxBitrate / 2;
  }

  function createScreenShareAdaptation(sender) {
    let timer;
    let stopped = false;
    let maxBitrate = 0;
    let maxFrameRate = 0;
    let frameRate = 0;
    let resolutionScale = 1;
    let previousBytes;
    let previousTimestamp;
    let lastMeasuredBitrate;
    let overLimitSamples = 0;
    let underLimitSamples = 0;
    let sampleInProgress = false;
    let generation = 0;
    let previousFrames;
    let previousSourceFrames;
    let starvedSamples = 0;
    // The smallest scale recovery may return to; above 1 while a resolution
    // that starved the encoder is ruled out (holdSamples counts that down).
    let minimumScale = 1;
    let holdSamples = 0;
    // The smallest scale the budget allows (lowBudgetBitrate); kept apart from
    // the starvation floor because it lasts as long as the budget, not a hold,
    // and is no lesson about the codec.
    let budgetScale = 1;
    // The scale in force when budgetScale first rose above 1, restored when
    // the budget lifts the floor again.
    let preFloorScale = 1;
    // The codec the sender was last seen sending, and for each codec the size
    // that starved it. A size that starves VP9 is fine for AV1: without this a
    // share that shrank in one codec stayed small for minutes after the room
    // moved to another.
    let sentCodec = "";
    const starvedScales = new Map();
    let timerIntervalMs = 0;
    let fastPending = false;
    let fastUntil = 0;
    let settleWindows = 0;

    function lowestScale() {
      return Math.max(minimumScale, budgetScale);
    }

    // Moves what starvation taught to the codec now in use. Returns whether
    // the sender's parameters changed.
    function noteSentCodec(codec) {
      if (codec === sentCodec) return false;
      const first = sentCodec === "";
      if (minimumScale > 1) starvedScales.set(sentCodec, minimumScale);
      else starvedScales.delete(sentCodec);
      sentCodec = codec;
      if (first) return false;
      const learned = starvedScales.get(codec) || 1;
      const previousScale = resolutionScale;
      // Without the size starvation forced for the previous codec, the scale
      // the bitrate rule reached on its own stays.
      resolutionScale = Math.max(learned, budgetScale, minimumScale > 1 ? 1 : resolutionScale);
      minimumScale = learned;
      holdSamples = learned > 1 ? starvationHoldSamples : 0;
      starvedSamples = 0;
      overLimitSamples = 0;
      underLimitSamples = 0;
      return resolutionScale !== previousScale;
    }

    async function applyParameters() {
      if (stopped || !sender) return;
      const parameters = sender.getParameters();
      parameters.encodings = parameters.encodings?.length ? parameters.encodings : [{}];
      const encoding = parameters.encodings[0];
      encoding.maxBitrate = maxBitrate;
      encoding.maxFramerate = frameRate;
      encoding.scaleResolutionDownBy = resolutionScale;
      parameters.degradationPreference = "maintain-resolution";
      await sender.setParameters(parameters).catch(() => {});
    }

    function setSampling(intervalMs) {
      if (timer && timerIntervalMs === intervalMs) return;
      if (timer) root.clearInterval(timer);
      timerIntervalMs = intervalMs;
      timer = root.setInterval(sample, intervalMs);
    }

    function ensureSampling() {
      if (!timer) setSampling(fastPending || fastUntil ? codecChangeSampleIntervalMs : sampleIntervalMs);
    }

    // Samples faster from now until codecChangeFastMs after the next sample
    // (the sampler's clock is the stats' own).
    function sampleFaster() {
      fastPending = true;
      if (timer) setSampling(codecChangeSampleIntervalMs);
    }

    // Whether the app has switched the sender off. The pause that protects
    // audio and audio-only mode set every encoding inactive and disable the
    // track; a share started during such a pause has an enabled track and
    // only its encodings off.
    function sendingSwitchedOff() {
      if (sender.track?.enabled === false) return true;
      let encodings;
      try {
        encodings = sender.getParameters().encodings;
      } catch (_) {
        // A sender that cannot say is measured as it was before this check.
        return false;
      }
      return Boolean(encodings?.length) && encodings.every((encoding) => encoding.active === false);
    }

    async function sample() {
      if (stopped || sampleInProgress || !sender?.getStats || maxBitrate <= 0) return;
      sampleInProgress = true;
      // However a sample ends, the next one may run: a sender that threw once
      // used to leave this set, and the sampler silent for the rest of the
      // share.
      try {
        await measure();
      } finally {
        sampleInProgress = false;
      }
    }

    async function measure() {
      if (sendingSwitchedOff()) {
        // A switched-off sender is not measured. Chromium goes on counting
        // the frames of its source and encodes none, which is what a starving
        // encoder looks like, and nothing sent reads as a budget with room to
        // spare. Measured: the size went to 1.5 after 10 s of pause, 2 after
        // 20 s and 3 after 30 s, and a 1080p share came back at 640x360 and
        // took six minutes to grow again. Nothing counted before or during
        // the pause is carried over it, and the first sample after it only
        // sets a baseline, so the window a pause begins or ends in is never
        // judged. Faster sampling asked for meanwhile starts with that first
        // sample: a new codec's encoder cannot starve before it runs.
        previousBytes = undefined;
        previousTimestamp = undefined;
        previousFrames = undefined;
        previousSourceFrames = undefined;
        starvedSamples = 0;
        overLimitSamples = 0;
        underLimitSamples = 0;
        settleWindows = 0;
        return;
      }
      const sampleGeneration = generation;
      let stats;
      try {
        stats = await sender.getStats();
      } catch (_) {
        return;
      }
      if (stopped || sampleGeneration !== generation) return;
      let outbound;
      let source;
      stats.forEach((stat) => {
        if (stat.type === "media-source" && stat.kind === "video" && Number.isFinite(stat.frames)) source = stat;
        if (stat.type === "outbound-rtp" &&
            (stat.kind === "video" || stat.mediaType === "video") &&
            Number.isFinite(stat.bytesSent) && Number.isFinite(stat.timestamp)) {
          outbound = stat;
        }
      });
      if (!outbound) return;
      const codec = String(stats.get?.(outbound.codecId)?.mimeType || "").toLowerCase();
      if (codec && codec !== sentCodec) {
        const first = sentCodec === "";
        const changed = noteSentCodec(codec);
        if (!first) {
          // This window holds frames of both codecs: it starts a new baseline
          // instead of giving a verdict.
          previousBytes = undefined;
          previousTimestamp = undefined;
          sampleFaster();
          if (changed) await applyParameters();
        }
      }
      if (fastPending) {
        fastPending = false;
        fastUntil = outbound.timestamp + codecChangeFastMs;
      } else if (fastUntil && outbound.timestamp >= fastUntil) {
        fastUntil = 0;
        if (timer) setSampling(sampleIntervalMs);
      }
      // A counter that starts again (a replaced stream) gives a negative
      // difference, which says nothing about the encoder.
      const rate = (current, previous, elapsedMs) =>
        Number.isFinite(current) && Number.isFinite(previous) && current >= previous
          ? (current - previous) * 1000 / elapsedMs
          : NaN;
      // The window right after a size change made by a short sample holds the
      // keyframe of the new size and is not judged.
      const settling = settleWindows > 0;
      if (settling) settleWindows -= 1;
      const fast = fastUntil > 0;
      if (!settling && Number.isFinite(previousBytes) && Number.isFinite(previousTimestamp)) {
        const elapsedMs = outbound.timestamp - previousTimestamp;
        if (elapsedMs > 0 && outbound.bytesSent >= previousBytes) {
          const bitrate = ((outbound.bytesSent - previousBytes) * 8 * 1000) / elapsedMs;
          lastMeasuredBitrate = bitrate;
          const encodedFrameRate = rate(outbound.framesEncoded, previousFrames, elapsedMs);
          const sourceFrameRate = rate(source?.frames, previousSourceFrames, elapsedMs);
          // The hold is counted in 5 s samples.
          if (!fast && holdSamples > 0 && --holdSamples === 0) minimumScale = 1;
          if (screenShareStarving({ encodedFrameRate, sourceFrameRate, bitrate, maxBitrate })) starvedSamples++;
          else starvedSamples = 0;
          const starved = starvedSamples >= starvationSamples && resolutionScale < maximumResolutionScale;
          if (fast) {
            // A short window is all burst or all pause, with a keyframe in
            // it more often than not: only the starvation rule reads it.
            // Measured with the bitrate rule on: the frame-rate cap fell from
            // 15 to between 7 and 12 after every codec change.
            overLimitSamples = 0;
            underLimitSamples = 0;
          } else if (bitrate > maxBitrate * 1.1) {
            overLimitSamples++;
            underLimitSamples = 0;
          } else {
            overLimitSamples = 0;
            // Full quality already: nothing to step up into.
            if (frameRate < maxFrameRate || resolutionScale > lowestScale()) underLimitSamples++;
            else underLimitSamples = 0;
          }
          if (starved) {
            // A smaller picture is the only thing that feeds a starving
            // encoder; step straight to the next size and keep the starved
            // one ruled out for a while, or recovery would walk back into it.
            starvedSamples = 0;
            overLimitSamples = 0;
            underLimitSamples = 0;
            resolutionScale = starvationScales.find((scale) => scale > resolutionScale) ?? maximumResolutionScale;
            minimumScale = resolutionScale;
            holdSamples = starvationHoldSamples;
            // Measured without this: two more short windows, both holding
            // the smaller size's first keyframe, took the picture straight
            // on to the size after it.
            if (fast) settleWindows = 1;
            await applyParameters();
          } else if (overLimitSamples >= 2) {
            overLimitSamples = 0;
            underLimitSamples = 0;
            if (frameRate > minimumFrameRate) {
              frameRate = Math.max(minimumFrameRate, Math.floor(frameRate * 0.8));
            } else if (resolutionScale < maximumResolutionScale) {
              resolutionScale = Math.min(maximumResolutionScale, resolutionScale + 0.25);
            }
            await applyParameters();
          } else if (underLimitSamples >= underLimitSamplesToRecover) {
            underLimitSamples = 0;
            // Mirror of the down-step: frame rate recovers first (readability
            // of moving content), then resolution.
            if (frameRate < maxFrameRate) {
              frameRate = Math.min(maxFrameRate, Math.ceil(frameRate * 1.25));
            } else if (resolutionScale > lowestScale()) {
              resolutionScale = Math.max(lowestScale(), resolutionScale - 0.25);
            }
            await applyParameters();
          }
        }
      }
      previousBytes = outbound.bytesSent;
      previousTimestamp = outbound.timestamp;
      previousFrames = outbound.framesEncoded;
      previousSourceFrames = source?.frames;
    }

    return {
      // options.reset: the participant changed a screen-share limit, so the
      // new budget starts at its full frame rate and finest allowed scale
      // instead of recovering in +25 % steps over minutes.
      async update(bitrate, fps, options = {}) {
        if (stopped) return;
        generation++;
        const nextBitrate = Math.max(1, Math.floor(bitrate));
        const nextFrameRate = Math.max(1, Math.floor(fps));
        const reset = options?.reset === true;
        if (!reset && nextBitrate === maxBitrate && nextFrameRate === maxFrameRate) {
          // The same budget (a profile or config refresh): keep the adaptation
          // the sampler has already learned for this sender.
          previousBytes = undefined;
          previousTimestamp = undefined;
          await applyParameters();
          ensureSampling();
          return;
        }
        const previousBitrate = maxBitrate;
        maxBitrate = nextBitrate;
        maxFrameRate = nextFrameRate;
        if (nextBitrate > previousBitrate) {
          // A larger budget may feed the resolution that starved before.
          minimumScale = 1;
          holdSamples = 0;
          starvedScales.clear();
        }
        starvedSamples = 0;
        // Read on a budget change only, not per sample: the capture size of
        // a screen rarely changes, and the next budget change reads it again.
        // The floor also applies to a budget that is low on purpose (the
        // very-slow profile, or a server cap under lowBudgetBitrate).
        const previousBudgetScale = budgetScale;
        budgetScale = nextBitrate < lowBudgetBitrate ? lowBudgetScale(sender?.track) : 1;
        if (budgetScale > 1 && previousBudgetScale <= 1) {
          preFloorScale = resolutionScale;
        } else if (budgetScale <= 1 && previousBudgetScale > 1) {
          // The floor came from the budget, not from what the encoder showed,
          // so a brief dip to the lowest rung must not leave a text share small
          // for the minutes the 0.25 recovery steps take. The starvation rule
          // still shrinks a codec that cannot carry this size.
          resolutionScale = Math.max(minimumScale, preFloorScale);
          preFloorScale = 1;
        }
        // A changed budget used to reset the learned stepping to full quality,
        // which overspends for two sampling windows right after a camera
        // up-step and can re-trigger congestion. Keep the learned adaptation
        // (clamped to the new budget) — the recovery up-step reopens quality
        // once the measured bitrate stays under the new cap.
        if (frameRate > 0) {
          frameRate = Math.min(maxFrameRate, frameRate);
        } else {
          frameRate = maxFrameRate;
        }
        if (nextBitrate < previousBitrate && Number.isFinite(lastMeasuredBitrate) && lastMeasuredBitrate > 0) {
          // A budget cut: seed the frame rate in proportion to how far the
          // measured share overshoots the new cap, so the sender starts near
          // the link. A share already under the new cap keeps its frame rate.
          // The configured cap wins over the 5 fps floor, so a cap below 5 is not exceeded.
          frameRate = Math.min(maxFrameRate, Math.max(minimumFrameRate, Math.min(frameRate,
            Math.ceil(maxFrameRate * Math.min(1, nextBitrate / lastMeasuredBitrate)))));
        }
        if (reset) {
          frameRate = maxFrameRate;
          resolutionScale = lowestScale();
        }
        resolutionScale = Math.min(Math.max(maximumResolutionScale, budgetScale),
          Math.max(lowestScale(), resolutionScale));
        previousBytes = undefined;
        previousTimestamp = undefined;
        overLimitSamples = 0;
        underLimitSamples = 0;
        await applyParameters();
        ensureSampling();
      },
      sample,
      // The app has picked another codec; the encoder follows with the next
      // negotiation. The sampler sees the change in its own stats, this only
      // makes it look sooner.
      codecChanged() {
        if (!stopped) sampleFaster();
      },
      stop() {
        stopped = true;
        generation++;
        if (timer) root.clearInterval(timer);
        timer = undefined;
      },
      state() {
        return { maxBitrate, maxFrameRate, frameRate, resolutionScale, sampleIntervalMs: timerIntervalMs };
      }
    };
  }

  root.createScreenShareAdaptation = createScreenShareAdaptation;
  if (typeof module !== "undefined" && module.exports) {
    module.exports = { createScreenShareAdaptation, screenShareStarving };
  }
})(typeof window !== "undefined" ? window : globalThis);
