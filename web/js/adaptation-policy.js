function normalizePacketCounter(value) {
  const count = Number(value);
  return Number.isFinite(count) ? Math.max(0, count) : 0;
}

function normalizePacketLoss10(packetLoss) {
  if (packetLoss === null || packetLoss === undefined ||
      !Number.isFinite(packetLoss) || packetLoss < 0) {
    return -1;
  }
  return Math.min(1000, Math.round(packetLoss * 10));
}

function packetLossPercentFromDeltas(lostPackets, receivedPackets) {
  if (!Number.isFinite(lostPackets) || lostPackets < 0 ||
      !Number.isFinite(receivedPackets) || receivedPackets < 0) {
    return null;
  }
  const totalPackets = lostPackets + receivedPackets;
  if (totalPackets <= 0) return null;
  return Number((lostPackets / totalPackets * 100).toFixed(1));
}

function packetCounterDeltas(previous, current) {
  if (!previous || !current ||
      !Number.isFinite(previous.lost) || previous.lost < 0 ||
      !Number.isFinite(previous.received) || previous.received < 0 ||
      !Number.isFinite(current.lost) || current.lost < 0 ||
      !Number.isFinite(current.received) || current.received < 0 ||
      current.lost < previous.lost || current.received < previous.received) {
    return null;
  }
  return {
    lost: current.lost - previous.lost,
    received: current.received - previous.received
  };
}

function classifyParticipantQuality(stats, rttMs) {
  if (!stats || !stats.hasData) return "unknown";
  const loss = Number.isFinite(stats.packetLossPct) && stats.packetLossPct >= 0
    ? stats.packetLossPct
    : null;
  if ((loss != null && loss > 5) || (rttMs != null && rttMs > 300)) return "poor";
  if ((loss != null && loss >= 2) || (rttMs != null && rttMs >= 150)) return "degraded";
  if (loss != null || rttMs != null) return "good";
  return "unknown";
}

// A remote tile is judged on its own sender's packets only. The round trip is
// the local path's (it is never passed here), and a window of fewer packets
// than this is noise: one lost packet out of four reads 25 % loss.
const minimumParticipantPackets = 10;

// classifyRemoteParticipantQuality judges a remote tile from the window's
// packets for that participant. It returns null when the window says nothing
// about the sender, and null means the caller keeps the badge and its streaks
// as they are (the stabilizer would otherwise reset the streak on noise):
//   - fewer than minimumParticipantPackets in the window;
//   - no packets at all while the sender is not sending (its microphone and
//     camera both off or paused: silence is normal).
// No packets at all while the sender is sending (`sending` is true when its
// microphone is on, or its camera is on and this client takes video) is a
// frozen or blacked-out stream, and reads poor.
//
// The window's loss is what this client counted on the sender's streams: the
// sender's own uplink and this client's own download together. While this
// client's own download loses ownLinkChargeLimitPct or more (`ownLinkLossPct`,
// the own-link figure the ladder uses), the window no longer speaks for the
// sender: a viewer on a lossy download in a five-person room, receiving four
// cameras, painted every healthy sender with a camera on red, and only on its
// own screen. The sender is then judged on the smaller of two figures that each
// leave this client's download out: the window's loss with the own-link loss
// divided out (1 - (1 - observed) / (1 - own), noisy over one second's
// packets), and the loss the SFU measured on the sender's packets before
// forwarding them (`senderLossPct`, from source_quality: the same figure every
// receiver gets, noisy only for a sender with few packets). A sender that
// really loses packets reads high on both. A clean own link keeps the window
// as it is.
const ownLinkChargeLimitPct = 2;

function classifyRemoteParticipantQuality(stats, { ownLinkLossPct = null, senderLossPct = null } = {}) {
  if (!stats || !stats.hasData) return null;
  const lost = Number.isFinite(stats.lostPackets) && stats.lostPackets >= 0 ? stats.lostPackets : 0;
  const received = Number.isFinite(stats.receivedPackets) && stats.receivedPackets >= 0 ? stats.receivedPackets : 0;
  if (received === 0) return stats.sending === true ? "poor" : null;
  if (lost + received < minimumParticipantPackets) return null;
  let loss = packetLossPercentFromDeltas(lost, received);
  if (Number.isFinite(ownLinkLossPct) && ownLinkLossPct >= ownLinkChargeLimitPct) {
    loss = senderShareOfLossPct(loss, ownLinkLossPct);
    if (Number.isFinite(senderLossPct) && senderLossPct >= 0) loss = Math.min(loss, senderLossPct);
  }
  if (loss > 5) return "poor";
  if (loss >= 2) return "degraded";
  return "good";
}

// The part of an observed loss left once an independent own-path loss is
// divided out: observed = 1 - (1 - sender) (1 - own).
function senderShareOfLossPct(observedPct, ownPct) {
  if (!Number.isFinite(observedPct) || observedPct <= 0) return 0;
  if (!Number.isFinite(ownPct) || ownPct <= 0) return observedPct;
  if (ownPct >= 100) return 0;
  return Math.max(0, Math.round((1 - (1 - observedPct / 100) / (1 - ownPct / 100)) * 1000) / 10);
}

// The loss the SFU measured on a remote sender's packets before forwarding
// them (its source_quality report), over the stream kinds this client is
// receiving from it: audio always, the camera only while `video` is true (a
// camera that is off or not taken here keeps its last report). Null with no
// usable report.
function reportedSenderLossPct(source, { video = false } = {}) {
  if (!source) return null;
  let loss = null;
  for (const value of [source.audioLossPct, video ? source.videoLossPct : null]) {
    if (Number.isFinite(value) && value >= 0 && (loss === null || value > loss)) loss = value;
  }
  return loss;
}

// A remote tile marked poor or degraded is reset to unknown after this many
// samples in a row that say nothing about its sender (a null verdict from
// classifyRemoteParticipantQuality). A sender that turns its microphone and
// camera off sends too few packets to be judged, so without the reset a badge
// set by a short real burst stayed red for the rest of the call.
const silentRemoteBadgeResetSamples = 8;

// nextSilentRemoteBadge counts one more silent sample for a remote tile whose
// badge is `quality`: { silentSamples, reset }. Only a poor or degraded badge
// is reset; a good or unknown one keeps counting nothing.
function nextSilentRemoteBadge(silentSamples, quality) {
  if (quality !== "poor" && quality !== "degraded") return { silentSamples: 0, reset: false };
  const next = (Number.isFinite(silentSamples) && silentSamples > 0 ? silentSamples : 0) + 1;
  if (next >= silentRemoteBadgeResetSamples) return { silentSamples: 0, reset: true };
  return { silentSamples: next, reset: false };
}

// Quality samples arrive once a second. A warning needs this many in a row:
// a one- or two-second loss or RTT burst that the video rides through must
// not paint the badge yellow or red.
const qualityWarningSamples = 3;

// warningLevel is the shared rule for a warning streak: `warnSamples` counts
// samples in a row at either warning level and `severeSamples` those in a row
// at the severe one. The severe level shows only once severeSamples reaches
// qualityWarningSamples (or it is already shown and the sample is severe
// again); a mixed streak shows the milder level. Below the threshold the
// shown level stays.
function warningLevel(shown, candidate, warnSamples, severeSamples, mild, severe) {
  if (severeSamples >= qualityWarningSamples) return severe;
  if (warnSamples < qualityWarningSamples) return shown;
  return shown === severe && candidate === severe ? severe : mild;
}

function stabilizeParticipantQuality(current, candidate, poorSamples = 0, goodSamples = 0, severeSamples = 0) {
  const quality = ["good", "degraded", "poor", "unknown"].includes(current) ? current : "unknown";
  if (candidate === "unknown") {
    return { quality, poorSamples: 0, goodSamples: 0, severeSamples: 0 };
  }
  if (candidate === "good") {
    const nextGoodSamples = goodSamples + 1;
    return {
      quality: nextGoodSamples >= 5 ? "good" : quality,
      poorSamples: 0,
      goodSamples: nextGoodSamples,
      severeSamples: 0
    };
  }
  if (candidate !== "degraded" && candidate !== "poor") {
    return { quality, poorSamples: 0, goodSamples: 0, severeSamples: 0 };
  }
  const nextPoorSamples = poorSamples + 1;
  const nextSevereSamples = candidate === "poor" ? (severeSamples || 0) + 1 : 0;
  return {
    quality: warningLevel(quality, candidate, nextPoorSamples, nextSevereSamples, "degraded", "poor"),
    poorSamples: nextPoorSamples,
    goodSamples: 0,
    severeSamples: nextSevereSamples
  };
}

// stabilizeConnectionLevel smooths the measured connection chip (good, fair,
// poor) the same way as a tile badge: fair after qualityWarningSamples
// unhealthy samples in a row, poor after that many poor ones, and back to
// good after connectionClearSamples healthy ones. `samples` is the previous
// result's { warnSamples, severeSamples, goodSamples }.
const connectionClearSamples = 2;

function stabilizeConnectionLevel(current, candidate, samples = {}) {
  const warnSamples = samples.warnSamples || 0;
  const severeSamples = samples.severeSamples || 0;
  const goodSamples = samples.goodSamples || 0;
  if (candidate === "good") {
    const nextGoodSamples = goodSamples + 1;
    return {
      level: nextGoodSamples >= connectionClearSamples ? "good" : current,
      warnSamples: 0,
      severeSamples: 0,
      goodSamples: nextGoodSamples
    };
  }
  if (candidate !== "fair" && candidate !== "poor") {
    return { level: current, warnSamples: 0, severeSamples: 0, goodSamples: 0 };
  }
  const nextWarnSamples = warnSamples + 1;
  const nextSevereSamples = candidate === "poor" ? severeSamples + 1 : 0;
  return {
    level: warningLevel(current, candidate, nextWarnSamples, nextSevereSamples, "fair", "poor"),
    warnSamples: nextWarnSamples,
    severeSamples: nextSevereSamples,
    goodSamples: 0
  };
}

const climbBaseSamples = 5;
const climbMaxSamples = 60;
const failedClimbWindowSamples = 15;
// What a failed climb leaves behind for the level it reached (levelWaits).
const levelWaitFirstSamples = 20;
const levelWaitMaxSamples = 120;
const levelTrialSamples = 30;

function chooseAdaptationLevel(level, poorSamples, goodSamples, profileCount, climbSamples = climbBaseSamples) {
  if (poorSamples >= 2 && level > 0) {
    return { level: level - 1, reset: "poor" };
  }
  if (goodSamples >= climbSamples && level < profileCount - 1) {
    return { level: level + 1, reset: "good" };
  }
  return { level, reset: null };
}

// How many healthy samples the next climb needs. A link whose real capacity
// lies between two levels looks healthy at the lower one (the sender is not
// saturating it) and congested at the higher one, so a fixed threshold flips
// between them every few seconds, and each flip re-applies sender parameters
// and capture constraints (a resolution change costs a keyframe). A climb
// that is stepped back down within failedClimbWindowSamples doubles the
// threshold for the next attempt, up to climbMaxSamples; a climb that holds
// past that window restores the base threshold.
//
// A climb only raises what this participant sends, so it fails on the send
// path: its own uplink loses packets or the round trip grows as the queue
// fills (also on a link whose up and down directions share one queue). A
// step-down on inbound loss or jitter alone — remote senders' uplinks, or
// their reports arriving late — is not a failed climb, and doubling there
// kept a participant on a fast link below the top level long after the
// remote damage was discounted. noteStepDown(onSendPath) says which it was.
//
// The doubling alone forgets: after a fall of several levels the climb back
// holds at each lower level, which restored the base threshold just before
// the level that had failed. Measured in a two-person call with one side on
// 250 kbit: the other climbed into the same overload every 35 s, each time
// with a round trip near a second and 10 to 17 % of the voice missing. So
// each level also keeps its own wait: a step-down for a link known to be full
// (linkFull: the viewers' downloads, or this upload losing packets) within
// levelTrialSamples of the climb to a level makes the next climb to that
// level wait 20 samples, then 40, 80 and 120, until the level has held for
// that long. A round-trip spike is no such proof: charging it here kept the
// recorded phone hotspot at the floor for 230 of 538 s instead of 185.
// Callers that pass no level get the doubling alone.
function createClimbBackoff() {
  let samples = climbBaseSamples;
  let sinceClimb = null;
  const levelWaits = new Map();
  let trial = null;

  return {
    threshold: (level) => Math.max(samples, levelWaits.get(level) || 0),
    // Once per classified network sample.
    tick() {
      if (trial !== null && ++trial.age > levelTrialSamples) {
        for (const level of levelWaits.keys()) {
          if (level <= trial.level) levelWaits.delete(level);
        }
        trial = null;
      }
      if (sinceClimb === null) return;
      sinceClimb += 1;
      if (sinceClimb > failedClimbWindowSamples) {
        samples = climbBaseSamples;
        sinceClimb = null;
      }
    },
    noteClimb(level) {
      sinceClimb = 0;
      trial = Number.isInteger(level) ? { level, age: 0 } : null;
    },
    noteStepDown(onSendPath = true, linkFull = false) {
      if (trial !== null && linkFull) {
        levelWaits.set(trial.level, Math.min(levelWaitMaxSamples,
          Math.max(levelWaitFirstSamples, (levelWaits.get(trial.level) || 0) * 2)));
      }
      trial = null;
      if (sinceClimb === null) return;
      if (onSendPath) samples = Math.min(climbMaxSamples, samples * 2);
      sinceClimb = null;
    },
    reset() {
      samples = climbBaseSamples;
      sinceClimb = null;
      levelWaits.clear();
      trial = null;
    }
  };
}

// The voice bitrate while a listener's download is overloaded. The camera
// ladder steps down for its viewers, but nothing lowered the voice: measured
// in a voice-only call, 96 kbps went into a listener's 100 kbit download for
// the whole call, with a round trip over a second and a quarter of the
// packets lost. Speech stays clear at all three steps. Not lower: at 16 kbps
// Opus leaves out its in-band FEC, the only repair a voice has. On 250 kbit
// with 3 % loss FEC was then in 453 of 4864 packets instead of nine in ten,
// and 2.2 % of the voice was missing instead of 1.3 %.
//
// tick(overloaded, bitrate) is called once a second with the bitrate the
// voice would have; it returns the cap in bits per second, or null for none.
// Two overloaded samples in a row lower it one step, then the queue gets
// voiceCapSettleSamples to drain. voiceCapCalmSamples without overload raise
// it one step; when that fails the next try waits twice as long. The last
// step, from 48 kbps to no cap, waits voiceCapLiftFactor times as long: it
// doubles the load, gains the least, and on that 100 kbit download each try
// overloaded the listener again.
//
// A phone link can also lose nearly all capacity for half a minute and then be
// fine, and with these waits the voice needed three more minutes to come back.
// So when the listeners carried the uncapped voice for voiceCapProvenSamples
// before the overload, the waits start from voiceCapPassingSamples, until one
// raise fails: then the link did change, and the waits are the usual ones. Not
// for every listener: on a download of 100 kbit that was never proven, trying
// early tripled the listener's buffer.
const voiceCapSteps = [48000, 32000, 24000];
const voiceCapLiftFactor = 4;
const voiceCapMaxLiftSamples = 480;
const voiceCapPoorSamples = 2;
const voiceCapSettleSamples = 4;
const voiceCapCalmSamples = 30;
const voiceCapMaxCalmSamples = 240;
const voiceCapProvenSamples = 30;
const voiceCapPassingSamples = 10;

function createVoiceCap() {
  let step = -1;
  let poor = 0;
  let calm = 0;
  let settle = 0;
  let wait = voiceCapCalmSamples;
  let sinceRaise = null;
  let uncapped = 0;
  let passing = false;
  return {
    tick(overloaded, bitrate) {
      if (settle > 0) settle -= 1;
      if (sinceRaise !== null && ++sinceRaise > voiceCapCalmSamples) {
        sinceRaise = null;
        wait = voiceCapCalmSamples;
      }
      if (overloaded) {
        calm = 0;
        poor += 1;
        if (poor >= voiceCapPoorSamples && settle === 0 && step < voiceCapSteps.length - 1) {
          if (sinceRaise !== null) {
            wait = Math.min(voiceCapMaxCalmSamples, wait * 2);
            passing = false;
          } else if (step < 0) {
            passing = uncapped >= voiceCapProvenSamples;
          }
          sinceRaise = null;
          uncapped = 0;
          step += 1;
          // A step at or above what the voice has anyway changes nothing.
          while (step < voiceCapSteps.length - 1 && voiceCapSteps[step] >= bitrate) step += 1;
          poor = 0;
          settle = voiceCapSettleSamples;
        }
      } else {
        poor = 0;
        calm = step >= 0 ? calm + 1 : 0;
        if (step < 0) uncapped += 1;
        const base = passing ? voiceCapPassingSamples : wait;
        const needed = step === 0 ? Math.min(voiceCapMaxLiftSamples, base * voiceCapLiftFactor) : base;
        if (calm >= needed) {
          step -= 1;
          calm = 0;
          sinceRaise = 0;
        }
      }
      return this.cap();
    },
    cap: () => (step >= 0 ? voiceCapSteps[step] : null),
    reset() {
      step = -1;
      poor = calm = settle = 0;
      wait = voiceCapCalmSamples;
      sinceRaise = null;
      uncapped = 0;
      passing = false;
    }
  };
}

// How the ladder accumulates climbing samples from one classified network
// sample: every transport-healthy sample without a degraded uplink counts
// toward the climb. The `good` bar alone cannot gate the climb, because the
// estimate is starved by the sender itself — each profile below the bar
// sends less than the bar demands (very-slow ~114 kbps, slow ~200 kbps vs
// the 350 kbps bar), and once the estimate dips under the 220 kbps *poor*
// bar the sample reads poor forever (observed: 102 consecutive poor samples
// on a fully healed link, BWE 191 kbps, level frozen at 0).
// `transportHealthy` — clean RTT/loss/jitter, ignoring the starved estimate
// — is the decidable signal for exactly that state (mirroring the
// video-resume allowance). A degraded uplink counts as nothing: the sender
// is saturating its own path and the climb must wait for the back-off to
// take effect. Samples with real transport damage or no measurable signal
// also count as nothing, and a congesting upgrade steps back down through
// the existing hysteresis.
function countLadderRecoverySamples(goodSamples, { transportHealthy, uplinkPoor }) {
  if (uplinkPoor) return 0;
  if (transportHealthy) return goodSamples + 1;
  return 0;
}

// The slower second way up, for links that are never quiet enough to read
// healthy. A phone hotspot measured on 2026-12-21 had a 110 ms floor and sat
// at 150-300 ms with 25-45 ms of jitter and no loss at all: only a quarter of
// its samples were transport-healthy, never five in a row, so after the
// browser's estimate fell on one delay spike the ladder stayed at very-slow
// for the rest of the call while the link carried two 140 kbps cameras
// cleanly. A sample whose transport is steady (no loss, jitter and round trip
// under the poor bars, see classifyNetworkSample) counts here; a climb needs
// steadyClimbFactor times the healthy count, and a climb that congests is
// stepped back down and doubles the next wait through the same back-off.
// The streak must also have seen the round trip and the jitter each back
// under its healthy bar at least once (rttCalm, jitterCalm): such a link
// keeps dipping to its floor, while a queue that has built up holds the
// round trip up on every sample (a rise from 20 to 180 ms must stop the
// climb, as it always did). As a step-down needs two poor samples in a row,
// one lone unsteady sample (a single round-trip spike) is passed over without
// counting; a second in a row, or a full uplink, ends the streak.
const steadyClimbFactor = 3;
// The longest a steady link waits for a climb, however often it failed.
const steadyClimbMaxSamples = 180;

// streak: { samples, rttCalm, jitterCalm, missed } or null; returns the next one.
function countLadderSteadySamples(streak, { transportSteady, rttCalm, jitterCalm, uplinkPoor }) {
  const samples = streak?.samples || 0;
  if (uplinkPoor || (!transportSteady && (streak?.missed || samples === 0))) {
    return { samples: 0, rttCalm: false, jitterCalm: false, missed: false };
  }
  if (!transportSteady) return { ...streak, missed: true };
  return {
    samples: samples + 1,
    rttCalm: Boolean(streak?.rttCalm || rttCalm),
    jitterCalm: Boolean(streak?.jitterCalm || jitterCalm),
    missed: false
  };
}

function steadyStreakClimbs(streak, threshold) {
  return Boolean(streak && streak.rttCalm && streak.jitterCalm &&
    streak.samples >= Math.min(threshold * steadyClimbFactor, Math.max(threshold, steadyClimbMaxSamples)));
}

// One diagnostics tick of the Auto ladder, as a decision. Pure apart from
// `options.climbBackoff`, the in-memory back-off object from
// createClimbBackoff(), which this advances in the same order the app always
// has: tick, then noteStepDown or noteClimb on a level change.
//   state:   { level, poorSamples, goodSamples, steady } before this sample;
//            steady is the countLadderSteadySamples streak (absent: none).
//   sample:  { poor, transportHealthy, sendPathPoor, uplinkLossPct } and
//            optionally { transportSteady, rttCalm, jitterCalm } from the
//            classified network sample and the camera's outbound loss, and
//            optionally { rttFresh, poorOnRTTAlone } (absent: fresh) and
//            viewersOverloaded: the SFU says every receiver of this
//            participant's video is on an overloaded download (the
//            viewers_overloaded message). Sending less is the
//            cure, as for a full uplink: it counts as poor, stops the climb,
//            and a step-down on it counts as on the send path.
//   options: { profileCount, climbBackoff }.
// Returns { level, poorSamples, goodSamples, steady, reset } where reset is "poor"
// (stepped down), "good" (climbed) or null (no change). A caller that sees a
// non-null reset applies the profile for `level`; the streaks are already
// cleared on a change.
// uploadLossShowsAFullLink says whether upload loss over 5 % is the loss of a
// link that is full, which sending less cures, and not loss at random on a
// link with room to spare, which sending less does not cure and resends
// repair (B25, B26). The sign is the browser's send estimate against what is
// being sent. Measured with three cameras, the viewer's frames a second with
// the senders held at "high" against the ladder stepping down: 5 % random
// loss 43.7 against 36.5; 10 % 40-43 against 20; and there the estimate was
// 4 times what was sent or more. On a 300 kbit link with 8 % loss the same
// hold gave 6 to 9 against 13 to 15, with 27 to 61 % of the audio lost
// against 8 to 10 %; and there, as at 20 and 30 % random loss (34 against
// 16 and 23 against 14 frames, but 27 against 18 and 48 against 24 s of
// frozen picture), the estimate was about what was sent. Twice lies between.
// Without an estimate or a send rate the loss counts, as it always did.
const uploadLossEstimateRatio = 2;
function uploadLossShowsAFullLink({ uplinkLossPct, estimateKbps, sentKbps } = {}) {
  if (uplinkLossPct == null || !(uplinkLossPct > 5)) return false;
  if (!(estimateKbps > 0) || !(sentKbps > 0)) return true;
  return estimateKbps < sentKbps * uploadLossEstimateRatio;
}

// uploadHasRoom says whether the send estimate is clearly above what is sent.
// A mobile link can hold packets back for 200 to 1300 ms and then deliver them
// together, whatever the load: the round trip and the jitter pass the poor bars
// with no loss and no queue, and sending less does not cure it. Measured on
// such a link with 2 mbit of room, the ladder went to the lowest level, 10
// instead of 15 frames a second and 28 to 46 kbps of voice, with an estimate
// that stayed at 486 kbps for the 230 sent. A link that is full pulls the
// estimate down to about what is sent, and then the delay counts.
// videoStalled: a camera or screen should be going out and no frame was
// encoded. Then an estimate under the poor bar is no room, whatever the ratio:
// a browser whose estimate collapsed stops encoding and sends next to nothing.
// Without video to send, a low estimate says nothing (sendEstimateForVerdict).
const uploadRoomRatio = 1.5;
const uploadRoomLeastKbps = 220;
function uploadHasRoom({ estimateKbps, sentKbps, videoStalled = false } = {}) {
  if (videoStalled && !(estimateKbps >= uploadRoomLeastKbps)) return false;
  return estimateKbps > 0 && sentKbps > 0 && estimateKbps >= sentKbps * uploadRoomRatio;
}

// createFreezeMemory brings the quality back after the link froze. A mobile link
// can stop for 5 to 20 s, in both directions, and then deliver all it held back.
// Meanwhile the ladder goes to the lowest level and the camera is paused, as on
// a full upload, and the climb back took 40 s and more with 24 to 32 kbps of
// voice. On a full link packets keep coming, only fewer, so silence of
// freezeSamples or more is a freeze. Once packets come again with a round trip
// under the critical bar and no poor estimate, the level and camera go back to
// what they were before it. A link that is not well again within
// freezeRecoveryMs has to climb as usual.
const freezeSamples = 3;
const freezeRecoveryMs = 15000;
const freezeLeastEstimateKbps = 220;
function createFreezeMemory() {
  let previous = null;
  let before = null;
  let silent = 0;
  let returnedAt = null;
  const reset = () => {
    previous = null;
    before = null;
    silent = 0;
    returnedAt = null;
  };
  return {
    reset,
    // One sample; received is the selected pair's count of packets or bytes.
    // Returns what to go back to ({ level, paused }), or null.
    tick({ id = null, received, level, paused = false, rttMs, rttFresh, rttLimitMs, estimateKbps } = {}, nowMs) {
      if (!Number.isFinite(received)) return null;
      const known = previous !== null && previous.id === id && received >= previous.received;
      const arrived = known && received > previous.received;
      previous = { id, received };
      if (!known) return null;
      if (!arrived) {
        silent += 1;
        return null;
      }
      if (silent >= freezeSamples && before) returnedAt = nowMs;
      silent = 0;
      if (returnedAt !== null && nowMs - returnedAt > freezeRecoveryMs) returnedAt = null;
      if (returnedAt === null) {
        before = { level, paused };
        return null;
      }
      const estimatePoor = Number.isFinite(estimateKbps) && estimateKbps < freezeLeastEstimateKbps;
      if (!rttFresh || !(rttMs <= rttLimitMs) || estimatePoor) return null;
      returnedAt = null;
      return before;
    }
  };
}

// createSkippedFrameWatch notices a camera encoder left skipping frames. When
// a mobile link holds packets back, Chromium counts them as a full link: it
// halves the encoder's bitrate and skips every second frame. It lifts that
// only with the next change of its estimate or of the sender's parameters, and
// on a link that has room neither may come: measured on a phone hotspot, 7 to 8
// instead of 15 frames a second for the rest of the call. Writing the
// parameters again lifts it at once (refreshCameraEncoder in app.js).
// Only while the upload has room, as on a full link the skipping is right.
const skippedFrameRatio = 0.65;
const skippedFrameLeastFps = 8;
const skippedFrameSamples = 3;
const skippedFrameWaitMs = 10000;
const skippedFrameLongestWaitMs = 80000;
function createSkippedFrameWatch() {
  let previous = null;
  let samples = 0;
  let waitMs = skippedFrameWaitMs;
  let refreshedAt = -Infinity;
  return {
    // One sample of the camera's frame counters and frame rate cap; returns
    // whether to write the parameters again. A refresh that did not hold
    // doubles the wait for the next one.
    tick({ sourceFrames, encodedFrames, maxFps, hasRoom } = {}, nowMs) {
      const last = previous;
      previous = Number.isFinite(sourceFrames) && Number.isFinite(encodedFrames)
        ? { sourceFrames, encodedFrames, nowMs } : null;
      const seconds = last && previous ? (nowMs - last.nowMs) / 1000 : 0;
      const source = seconds > 0 ? (sourceFrames - last.sourceFrames) / seconds : 0;
      const encoded = seconds > 0 ? (encodedFrames - last.encodedFrames) / seconds : 0;
      const expected = maxFps > 0 ? Math.min(source, maxFps) : source;
      const skipping = hasRoom === true && expected >= skippedFrameLeastFps &&
        encoded > 0 && encoded <= expected * skippedFrameRatio;
      samples = skipping ? samples + 1 : 0;
      if (samples < skippedFrameSamples || nowMs - refreshedAt < waitMs) return false;
      waitMs = nowMs - refreshedAt < waitMs * 2
        ? Math.min(waitMs * 2, skippedFrameLongestWaitMs) : skippedFrameWaitMs;
      refreshedAt = nowMs;
      samples = 0;
      return true;
    }
  };
}

// ladderLossPct is the download's loss as far as it counts for what is sent.
// Sending less does not mend a download, and a radio link loses 1 to 3 % at
// random whatever the load. Judged on that, a hotspot with 2 % of loss and 2
// mbit of room stepped down on two chance samples over 5 % and never came up
// again, as the climb wants many samples under 1 %: 24 to 31 kbps of voice for
// the whole call. So while the upload has room (uploadHasRoom) and the estimate
// is not poor, loss up to the critical bar counts as none. The estimate must
// pass the poor bar because voice alone on a thin link leaves it at 40 to 130
// kbps, which looks like room beside 24 kbps. A browser without an estimate
// keeps the loss.
const ladderLossLimitPct = 10;
function ladderLossPct(lossPct, hasRoom, estimateKbps) {
  return hasRoom === true && estimateKbps >= uploadRoomLeastKbps && lossPct <= ladderLossLimitPct ? 0 : lossPct;
}

// Whether the delay is the own path's: its round trip was raised within the
// last ownDelaySamples. Jitter alone can come from the others, whose packets it
// is measured on. On a fast link beside a participant on 180 kbit it is the
// first sign that their link is full, and stepping down on it matters: without
// that the overload lasted 3 s longer and their camera was paused for 28 to
// 56 s instead of 0 to 33.
const ownDelaySamples = 15;
function createOwnDelayMemory() {
  let since = Infinity;
  return {
    // One sample; rttCalm is classifyNetworkSample's.
    tick(rttCalm) {
      since = rttCalm ? since + 1 : 0;
      return since < ownDelaySamples;
    }
  };
}

function stepAdaptationLadder(state, sample, { profileCount, climbBackoff }) {
  const uplinkPoor = uploadLossShowsAFullLink(sample) || sample.viewersOverloaded === true;
  // A tick poor only on a round trip already counted (sample.rttFresh false,
  // see selectedCandidatePairRTTSample) is one answer read again: the level
  // and both streaks stay, and no step-down is charged to the climb. The
  // back-off still ticks, as it counts ticks since a climb. Healthy stale
  // ticks still count toward the climb below.
  // So does one poor only on delay while the upload has room (uploadHasRoom).
  if (!uplinkPoor && ((sample.rttFresh === false && sample.poorOnRTTAlone) ||
      (sample.poorOnDelayAlone && sample.uploadHasRoom === true))) {
    climbBackoff.tick();
    return {
      level: state.level, poorSamples: state.poorSamples, goodSamples: state.goodSamples,
      steady: state.steady ?? null, reset: null
    };
  }
  const poorSamples = sample.poor || uplinkPoor ? state.poorSamples + 1 : 0;
  const goodSamples = countLadderRecoverySamples(state.goodSamples, {
    transportHealthy: sample.transportHealthy,
    uplinkPoor
  });
  // A caller that does not report transportSteady never builds a steady
  // streak and gets the healthy-only ladder it always had.
  const steady = countLadderSteadySamples(state.steady, {
    transportSteady: sample.transportSteady === true,
    rttCalm: sample.rttCalm === true,
    jitterCalm: sample.jitterCalm === true,
    uplinkPoor
  });
  climbBackoff.tick();
  const threshold = climbBackoff.threshold(state.level + 1);
  const transition = chooseAdaptationLevel(
    state.level,
    poorSamples,
    steadyStreakClimbs(steady, threshold) ? Math.max(goodSamples, threshold) : goodSamples,
    profileCount,
    threshold
  );
  if (transition.reset === "poor") {
    climbBackoff.noteStepDown(uplinkPoor || sample.sendPathPoor, uplinkPoor);
    return { level: transition.level, poorSamples: 0, goodSamples: 0, steady: null, reset: "poor" };
  }
  if (transition.reset === "good") {
    climbBackoff.noteClimb(transition.level);
    return { level: transition.level, poorSamples: 0, goodSamples: 0, steady: null, reset: "good" };
  }
  return { level: state.level, poorSamples, goodSamples, steady, reset: null };
}

function shouldRecoverVideo(goodSamples, isGood, threshold = 5) {
  return isGood && goodSamples >= threshold;
}

// cameraLayerLossPct is the loss the camera layer choice reads: the SFU's
// measurement of this download when it is recent (ownLink from
// chooseOwnLinkQuality), or the camera's own inbound loss when that is higher
// or the SFU's is missing. The SFU's resends hide loss from the browser's
// inbound-rtp counters, as they did for the quality ladder before F4: P3 on a
// full 700 kbit downlink read at most 3.2 % in its camera stats while the
// SFU measured 6.3 %, and its layer never stepped down.
// The camera loss passed here is sender-discounted (cameraStreamsLossPct): a
// remote sender's uplink loss is not this receiver's download loss, and the
// server's figure never includes it, so the max stays between two measures of
// this receiver's own download.
function cameraLayerLossPct(ownLink, cameraLossPct) {
  const camera = Number.isFinite(cameraLossPct) && cameraLossPct >= 0 ? cameraLossPct : null;
  const server = ownLink?.source === "server" && Number.isFinite(ownLink.lossPct) && ownLink.lossPct >= 0
    ? ownLink.lossPct
    : null;
  if (server === null) return camera;
  return camera === null ? server : Math.max(server, camera);
}

// cameraStreamsLossPct is the camera's loss on this receiver's download with
// each camera stream discounted by its sender's reported uplink, through the
// same own-link estimate that judges the ladder (selectOwnLinkMeasurements).
// Pooled raw, two senders losing 8 % and 12 % upstream read as 6.7 % here and
// pushed the good receiver's one camera layer to low for every tile. Only
// video streams with the camera role count: screen shares and audio are other
// layers' business. `pooledLossPct` is the raw camera pool, used only when no
// camera stream can be measured. Null when the camera streams are all
// unmeasurable (a near-outage sender): the server's figure then decides, as it
// does for the own-link estimate.
function cameraStreamsLossPct(streams, senderUplink, pooledLossPct) {
  const cameraStreams = (Array.isArray(streams) ? streams : [])
    .filter((stream) => stream && stream.kind === "video" && stream.role === "camera");
  return selectOwnLinkMeasurements(cameraStreams, { pooledLossPct, senderUplink }).lossPct;
}

// cameraDropPctForLayer is the camera's decoded-frame drop rate for the layer
// decision, over the senders that can speak for this receiver's download. The
// same bad uplink that loses packets also starves a sender's frames, so the
// raw sum over every camera stream moved the one shared layer down for a good
// receiver (drops charged to the network). perSender holds each remote
// sender's camera framesDropped and framesDecoded deltas for the sample:
// { participantID, droppedDelta, decodedDelta }. A sender whose reported video
// uplink loses maxSenderLossPct or more is left out; an unknown uplink counts
// as good. Null when no sender qualifies or no frame was counted: no
// information, which the layer decision reads as no drop signal.
function cameraDropPctForLayer(perSender, senderUplink, maxSenderLossPct = 2) {
  let droppedFrames = 0;
  let decodedFrames = 0;
  for (const sender of Array.isArray(perSender) ? perSender : []) {
    if (!sender) continue;
    const uplink = typeof senderUplink === "function" && sender.participantID
      ? senderUplink(sender.participantID, { kind: "video" })
      : null;
    if (Number.isFinite(uplink?.lossPct) && uplink.lossPct >= maxSenderLossPct) continue;
    droppedFrames += Number.isFinite(sender.droppedDelta) ? Math.max(0, sender.droppedDelta) : 0;
    decodedFrames += Number.isFinite(sender.decodedDelta) ? Math.max(0, sender.decodedDelta) : 0;
  }
  if (droppedFrames + decodedFrames === 0) return null;
  return Number((droppedFrames / (droppedFrames + decodedFrames) * 100).toFixed(1));
}

function chooseCameraLayer(layer, poorSamples, goodSamples, packetLossPct, droppedFramesPct) {
  const layers = ["low", "medium", "high"];
  const current = layers.includes(layer) ? layer : "medium";
  const measurements = [packetLossPct, droppedFramesPct]
    .filter((value) => Number.isFinite(value) && value >= 0);
  const poor = measurements.some((value) => value >= 5);
  const good = measurements.length > 0 && measurements.every((value) => value < 1);
  if (poor) {
    const nextPoorSamples = poorSamples + 1;
    return {
      layer: nextPoorSamples >= 2 && current !== "low" ? layers[layers.indexOf(current) - 1] : current,
      poorSamples: nextPoorSamples >= 2 ? 0 : nextPoorSamples,
      goodSamples: 0
    };
  }
  if (good) {
    const nextGoodSamples = goodSamples + 1;
    return {
      layer: nextGoodSamples >= 5 && current !== "high" ? layers[layers.indexOf(current) + 1] : current,
      poorSamples: 0,
      goodSamples: nextGoodSamples >= 5 ? 0 : nextGoodSamples
    };
  }
  return { layer: current, poorSamples: 0, goodSamples: 0 };
}

// Per-sender camera caps. One layer shared by every remote camera cannot keep
// a sender on a good uplink on high while asking a sender on a bad uplink for
// low: the bad sender's top layer flaps and costs keyframes. For each visible
// remote camera, chooseSenderCameraLayers returns the layer to ask that sender
// for: the global layer, unless the sender's own reported video uplink loss,
// or its automatic pause for bandwidth, caps it lower. It is never above the
// global layer. A cap that tightens applies at once; a cap that loosens needs
// raiseSamples consecutive reports that support the higher layer, so a link on
// the edge does not flap. A report with no loss figure supports the global
// layer. `layers` holds only the senders whose layer differs from globalLayer,
// which keeps the subscription payload small. `state` carries each sender's
// cap and raise streak to the next sample; senders no longer listed drop out.
const cameraLayerNames = ["low", "medium", "high"];
const senderCameraCapThresholds = { lowLossPct: 5, mediumLossPct: 2, raiseSamples: 3 };

// reportedCameraCapRank is the highest layer rank (0 low, 1 medium, 2 high) the
// sender's own report supports. A paused camera caps at low.
function reportedCameraCapRank(sender, thresholds) {
  if (sender.paused === true) return 0;
  const loss = Number.isFinite(sender.videoLossPct) && sender.videoLossPct >= 0 ? sender.videoLossPct : null;
  if (loss === null) return 2;
  if (loss >= thresholds.lowLossPct) return 0;
  if (loss >= thresholds.mediumLossPct) return 1;
  return 2;
}

function chooseSenderCameraLayers({
  globalLayer,
  senders = [],
  previous = {},
  thresholds = senderCameraCapThresholds
} = {}) {
  const globalRank = cameraLayerNames.indexOf(globalLayer) >= 0 ? cameraLayerNames.indexOf(globalLayer) : 1;
  const layers = {};
  const state = {};
  for (const sender of Array.isArray(senders) ? senders : []) {
    if (!sender || typeof sender.id !== "string" || sender.id === "" || Object.hasOwn(state, sender.id)) continue;
    const prior = previous && Object.hasOwn(previous, sender.id) ? previous[sender.id] : null;
    const priorRank = cameraLayerNames.indexOf(prior?.cap);
    let capRank = priorRank >= 0 ? priorRank : 2;
    let raiseStreak = Number.isInteger(prior?.raiseStreak) && prior.raiseStreak > 0 ? prior.raiseStreak : 0;
    const reportedRank = reportedCameraCapRank(sender, thresholds);
    if (reportedRank < capRank) {
      // Tightening is immediate.
      capRank = reportedRank;
      raiseStreak = 0;
    } else if (reportedRank > capRank) {
      // Loosening waits for consecutive supporting reports.
      raiseStreak += 1;
      if (raiseStreak >= thresholds.raiseSamples) {
        capRank = reportedRank;
        raiseStreak = 0;
      }
    } else {
      raiseStreak = 0;
    }
    state[sender.id] = { cap: cameraLayerNames[capRank], raiseStreak };
    const effectiveRank = Math.min(capRank, globalRank);
    if (effectiveRank !== globalRank) layers[sender.id] = cameraLayerNames[effectiveRank];
  }
  return { layers, state };
}

// planCameraSimulcast fits the camera's three simulcast encodings (rids low,
// medium, high) to the capture size. Chrome caps the number of simulcast
// layers by input resolution (three from 960x540, two from 480x270, one
// below that) and keeps the LOWEST encodings: with fixed 4/2/1 scale factors,
// a 360x240 capture became a single 90x60 layer carrying 15% of the bitrate
// for every receiver (B12 in docs/network-testing.md). The plan keeps the
// same cap so every browser sends the same layers, scales the top active
// layer to the full capture size, and gives the active layers the whole
// bitrate.
function planCameraSimulcast(width, height) {
  const pixels = Number(width) * Number(height);
  let count = 1;
  if (Number.isFinite(pixels) && pixels >= 960 * 540) count = 3;
  else if (Number.isFinite(pixels) && pixels >= 480 * 270) count = 2;
  const sharesByCount = { 1: [1], 2: [0.3, 0.7], 3: [0.15, 0.3, 0.55] };
  const shares = sharesByCount[count];
  return {
    count,
    active: [0, 1, 2].map((index) => index < count),
    scales: [0, 1, 2].map((index) => index < count ? 2 ** (count - 1 - index) : 1),
    shares: [0, 1, 2].map((index) => shares[index] || 0)
  };
}

// fitCameraSimulcastEncodings writes one planCameraSimulcast plan to a
// simulcast camera's encodings: which layers run, their scales and their
// bitrates together. The writers used to split this: the profile pass wrote
// the whole plan, while the post-negotiation reconcile and the pause/resume
// write recomputed the plan but wrote only `active`. When the capture size
// changed between the two (a 360x240 `slow` capture going to 640x360), a
// resume or reconcile switched on the medium layer of a one-layer plan,
// leaving two full-size layers: low at the whole bitrate and medium at the
// 0.15 fallback share, 60 kbit/s at 400 kbit/s (B12). A capture with no
// known size keeps the size of the last fit (`fallback`). Returns whether
// any field changed.
function fitCameraSimulcastEncodings(encodings, { width, height, bitrate, fps, sending, fallback } = {}) {
  if (!Array.isArray(encodings)) return false;
  const known = (value) => Number.isFinite(Number(value)) && Number(value) > 0;
  const size = known(width) && known(height)
    ? { width: Number(width), height: Number(height) }
    : { width: fallback?.width, height: fallback?.height };
  const plan = planCameraSimulcast(size.width, size.height);
  let changed = false;
  encodings.forEach((encoding, index) => {
    const wanted = {
      active: Boolean(sending && plan.active[index]),
      scaleResolutionDownBy: plan.scales[index]
    };
    if (known(bitrate)) wanted.maxBitrate = Math.max(30000, Math.floor(bitrate * (plan.shares[index] || 0.15)));
    if (known(fps)) wanted.maxFramerate = fps;
    for (const [key, value] of Object.entries(wanted)) {
      if (encoding[key] !== value) {
        encoding[key] = value;
        changed = true;
      }
    }
  });
  return changed;
}

function applyServerDefaults(profile, defaults, enabled) {
  if (!enabled || !profile) return profile;
  return {
    ...profile,
    fps: defaults.videoFPS,
    audioBitrate: defaults.audioBitrate
  };
}

// Fixed outgoing audio bitrates a participant can pick, independent of the
// video upload quality. "auto" is not listed: it keeps the audio bitrate the
// video profile (or the host default) carries. Studio and Max are meant for
// music, sent in stereo with Music mode (music-mode.js); for speech, Opus is
// already transparent at Best.
const audioUploadQualityBitrates = Object.freeze({
  low: 24000,
  standard: 32000,
  good: 48000,
  high: 64000,
  best: 96000,
  studio: 128000,
  max: 256000
});

function isAudioUploadQuality(choice) {
  return choice === "auto" || Object.prototype.hasOwnProperty.call(audioUploadQualityBitrates, choice);
}

// resolveAudioUploadBitrate picks the outgoing audio cap: a fixed choice
// overrides the video profile's audio bitrate; "auto" (or anything unknown)
// keeps it. The host maximum caps both.
function resolveAudioUploadBitrate(choice, profileAudioBitrate, maxAudioBitrate) {
  const fixed = choice !== "auto" && Object.prototype.hasOwnProperty.call(audioUploadQualityBitrates, choice)
    ? audioUploadQualityBitrates[choice]
    : null;
  const wanted = fixed ?? profileAudioBitrate;
  return Number.isFinite(maxAudioBitrate) && maxAudioBitrate > 0 ? Math.min(wanted, maxAudioBitrate) : wanted;
}

function resolveCodecName(codecById, codecId) {
  if (!codecId) return null;
  return codecById.get(codecId) || codecId;
}

function profileNameForQuality(quality) {
  return {
    low: "slow",
    medium: "normal",
    high: "high",
    "very-good": "very-good",
    ultra: "ultra"
  }[quality] || "high";
}

// initialProfileSelection picks the profile a browser joins with. A choice
// the user saved in the picker wins. Otherwise the browser runs Automatic,
// and the server's default video quality sets where the ladder starts: never
// below "normal", so a server default of "low" no longer pins every fresh
// browser to a fixed 360x240 "slow" profile that the ladder cannot climb
// from. A server default above Automatic's ceiling ("very-good", "ultra") is
// an explicit choice of more than Automatic gives and stays a fixed profile.
// otherProfiles lists saved picker values that are not ladder rungs (Custom);
// they are kept as saved, and the caller sets their ladder level.
function initialProfileSelection({ storedProfile, defaultVideoQuality, profileNames, otherProfiles, automaticProfileCount } = {}) {
  const names = Array.isArray(profileNames) ? profileNames : [];
  const others = Array.isArray(otherProfiles) ? otherProfiles : [];
  const normalLevel = Math.max(0, names.indexOf("normal"));
  if (storedProfile && (storedProfile === "auto" || names.includes(storedProfile) || others.includes(storedProfile))) {
    const storedLevel = names.includes(storedProfile) ? names.indexOf(storedProfile) : normalLevel;
    return { value: storedProfile, adaptationLevel: storedLevel, serverDefaultProfile: false, stored: true };
  }
  const known = ["low", "medium", "high", "very-good", "ultra"].includes(defaultVideoQuality);
  const mappedLevel = known ? names.indexOf(profileNameForQuality(defaultVideoQuality)) : -1;
  if (mappedLevel >= 0 && Number.isFinite(automaticProfileCount) && mappedLevel >= automaticProfileCount) {
    return { value: names[mappedLevel], adaptationLevel: normalLevel, serverDefaultProfile: true, stored: false };
  }
  return {
    value: "auto",
    adaptationLevel: Math.max(normalLevel, mappedLevel),
    serverDefaultProfile: false,
    stored: false
  };
}

function isBelowBitrate(value, threshold) {
  return Number.isFinite(value) && value >= 0 && value < threshold;
}

// getStats() reports are read several times a second; the selected pair of a
// given report object never changes, so it is memoized per report object.
const selectedCandidatePairCache = new WeakMap();

function selectedCandidatePair(report, entries) {
  const cacheable = report !== null && typeof report === "object";
  if (cacheable && selectedCandidatePairCache.has(report)) return selectedCandidatePairCache.get(report);
  const selected = findSelectedCandidatePair(report, entries);
  if (cacheable) selectedCandidatePairCache.set(report, selected);
  return selected;
}

function statsEntries(report) {
  return Array.isArray(report) ? report : (report?.values?.() || []);
}

// Chrome moves a pair back to "in-progress" each time it sends a
// connectivity (consent) check on it and to "succeeded" on the response, so
// the pair carrying media reads "in-progress" whenever a check is in flight:
// on a link whose queue holds seconds, on nearly every sample. A pair that has
// had a response (responsesReceived > 0) has succeeded; its last round-trip
// time and send estimate still describe the path.
function pairHasSucceeded(stat) {
  return stat.state === "succeeded" ||
    (stat.state === "in-progress" && Number(stat.responsesReceived) > 0);
}

// The succeeded candidate pair with this id (pairHasSucceeded), or null. A
// Map-like report is read with get(); for an array the last succeeded entry
// with the id wins.
function succeededPairById(report, lookup, id) {
  if (lookup) {
    const stat = lookup.get(id);
    return stat && stat.type === "candidate-pair" && stat.id === id && pairHasSucceeded(stat) ? stat : null;
  }
  let found = null;
  for (const stat of report) {
    if (stat?.type === "candidate-pair" && stat.id === id && pairHasSucceeded(stat)) found = stat;
  }
  return found;
}

function findSelectedCandidatePair(report, entries) {
  // One pass: the first selected-or-nominated succeeded pair (fallback), and the
  // selectedCandidatePairId of the transports in order. The first transport and
  // any further ones are kept in scalars so no per-report Map or array is built
  // in the common single-transport case.
  const lookup = !Array.isArray(report) && typeof report?.get === "function" ? report : null;
  let fallback = null;
  let firstTransportPairId = null;
  let moreTransportPairIds = null;
  for (const stat of entries || statsEntries(report)) {
    if (stat.type === "candidate-pair") {
      if (!pairHasSucceeded(stat)) continue;
      if (fallback === null && (stat.selected === true || stat.nominated === true)) fallback = stat;
    } else if (stat.type === "transport" && stat.selectedCandidatePairId) {
      if (firstTransportPairId === null) firstTransportPairId = stat.selectedCandidatePairId;
      else (moreTransportPairIds ||= []).push(stat.selectedCandidatePairId);
    }
  }

  if (firstTransportPairId !== null) {
    const selected = succeededPairById(report, lookup, firstTransportPairId);
    if (selected) return selected;
  }
  if (moreTransportPairIds) {
    for (const id of moreTransportPairIds) {
      const selected = succeededPairById(report, lookup, id);
      if (selected) return selected;
    }
  }

  return fallback;
}

function selectedCandidatePairRTT(report) {
  const seconds = selectedCandidatePair(report)?.currentRoundTripTime;
  return Number.isFinite(seconds) && seconds >= 0 ? seconds * 1000 : null;
}

// currentRoundTripTime is the answer to one connectivity check, held until
// the next: on a stable link Chrome sends one about every 2.5 s, so 1 s
// stats ticks read each answer 2 or 3 times (responsesReceived went
// 5,6,6,6,7,7,7,8,8,9,... in a loopback probe). The streaks that step the
// ladder down (2 poor) and pause the camera (3 critical) assume one sample
// a tick, so one late answer counted twice or three times did both.
// `fresh` says whether this reading is a new answer: responsesReceived went
// up since `previous` (this function's last result). The first reading on a
// pair (a relay rotation or an ICE restart starts a new one with its
// counters at 0) is fresh once it has an answer, and a browser without the
// counters reads every tick as fresh, as before.
function selectedCandidatePairRTTSample(report, previous = null, entries) {
  const pair = selectedCandidatePair(report, entries);
  const seconds = pair?.currentRoundTripTime;
  const rttMs = Number.isFinite(seconds) && seconds >= 0 ? seconds * 1000 : null;
  const id = pair?.id ?? null;
  const responses = Number.isFinite(pair?.responsesReceived) ? pair.responsesReceived : null;
  let fresh = true;
  if (responses !== null) {
    const samePair = previous && previous.id === id && previous.responses !== null &&
      previous.responses !== undefined && responses >= previous.responses;
    fresh = samePair ? responses > previous.responses : responses > 0;
  }
  return { rttMs, fresh, id, responses };
}

// A relay rotation (an ICE restart every few seconds on TURN/TCP or TURN/TLS)
// moves media onto a fresh candidate pair whose currentRoundTripTime stays
// unset until that pair's first connectivity-check response, about a second
// later. Media keeps flowing, so the path's round-trip time has not gone
// away: hold the last measured value across that short gap instead of
// blinking the readout to a bare "Connected". A gap longer than holdMs, or a
// peer that is no longer connected, drops the held value.
const pathRTTHoldMs = 5000;

function holdPathRTT(previous, rttMs, nowMs, connected, holdMs = pathRTTHoldMs) {
  if (Number.isFinite(rttMs) && rttMs >= 0) {
    return { state: { rttMs, atMs: nowMs }, rttMs };
  }
  if (!connected || !previous || !Number.isFinite(nowMs) || nowMs - previous.atMs > holdMs) {
    return { state: null, rttMs: null };
  }
  return { state: previous, rttMs: previous.rttMs };
}

function sampleMinimumJitterBufferTarget(previous, stat) {
  const emittedCount = stat?.jitterBufferEmittedCount;
  const minimumDelay = stat?.jitterBufferMinimumDelay;
  const id = stat?.id;
  if (typeof id !== "string" || !Number.isFinite(emittedCount) || emittedCount < 0 ||
      !Number.isFinite(minimumDelay) || minimumDelay < 0) {
    return { state: previous || null, targetMs: null };
  }

  const state = previous && previous.id === id
    ? { ...previous, recent: [...previous.recent] }
    : { id, emittedCount, minimumDelay, recent: [] };
  if (previous && previous.id === id) {
    const emittedDelta = emittedCount - state.emittedCount;
    const delayDelta = minimumDelay - state.minimumDelay;
    if (emittedDelta < 0 || delayDelta < 0) {
      return { state: { id, emittedCount, minimumDelay, recent: [] }, targetMs: null };
    }
    state.emittedCount = emittedCount;
    state.minimumDelay = minimumDelay;
    if (emittedDelta > 0) {
      state.recent.push(delayDelta / emittedDelta * 1000);
      if (state.recent.length > 3) state.recent.shift();
    }
  }

  if (state.recent.length === 0) return { state, targetMs: null };
  const median = medianOfSamples(state.recent);
  return { state, targetMs: Math.min(4000, Math.max(0, Math.round(median))) };
}

// Median of the jitter-buffer window. The window holds at most three samples,
// so the common sizes are computed directly instead of sorting a copy.
function medianOfSamples(values) {
  const count = values.length;
  if (count === 1) return values[0];
  if (count === 2) return (values[0] + values[1]) / 2;
  if (count === 3) {
    const a = values[0];
    const b = values[1];
    const c = values[2];
    return Math.max(Math.min(a, b), Math.min(Math.max(a, b), c));
  }
  const sorted = [...values].sort((left, right) => left - right);
  const middle = Math.floor(sorted.length / 2);
  return sorted.length % 2 === 0 ? (sorted[middle - 1] + sorted[middle]) / 2 : sorted[middle];
}

function setVideoJitterBufferTarget(receiver, targetMs) {
  if (!receiver || !("jitterBufferTarget" in receiver) ||
      !Number.isFinite(targetMs) || targetMs < 0) return false;
  const boundedTarget = Math.min(4000, Math.max(0, Math.round(targetMs)));
  try {
    if (receiver.jitterBufferTarget === boundedTarget) return true;
    receiver.jitterBufferTarget = boundedTarget;
    return receiver.jitterBufferTarget === boundedTarget;
  } catch (_) {
    return false;
  }
}

function formatRTT(rttMs) {
  if (!Number.isFinite(rttMs) || rttMs < 0) return null;
  if (rttMs < 1) return "<1 ms";
  return `${Number(rttMs.toFixed(1))} ms`;
}

// RTT bands are judged against the path's own floor, not only against fixed
// numbers. A relayed or long-distance path can sit at 150-250 ms while
// perfectly healthy; with fixed bands such a path could step quality down but
// never climb back, and an automatic video pause could never lift. The fixed
// values stay as the minimum of each band, so a short path behaves exactly as
// before, and the floor is capped so a path that was already congested when
// its floor was learned cannot excuse itself.
const rttBaselineCapMs = 300;

// How long the selected pair's oldest unanswered connection check has waited.
// The round trip is only known once the answer is back, and on an upload that
// just collapsed that takes 2 to 10 s, while the queue grows all the time.
function createAnswerWait() {
  let previous = null;
  let since = null;
  return {
    // One sample; returns the wait in ms, 0 when nothing is unanswered.
    tick({ id = null, requests, responses } = {}, nowMs) {
      if (!Number.isFinite(requests) || !Number.isFinite(responses)) {
        previous = null;
        since = null;
        return 0;
      }
      if (!previous || previous.id !== id || responses !== previous.responses) since = null;
      else if (since === null && requests > previous.requests) since = nowMs;
      previous = { id, requests, responses };
      return since === null ? 0 : nowMs - since;
    }
  };
}
// Whether the upload has collapsed under video: a check unanswered for 2 s and
// an estimate under the poor bar. Then the ladder's steps and the critical
// samples, which take 5 to 15 s, are skipped. A mobile link that holds packets
// back answers within about a second, and one that is only cut off keeps its
// estimate, so neither is taken for it.
const collapseWaitMs = 2000;
const collapseEstimateKbps = 220;
function uploadCollapsed({ answerWaitMs, estimateKbps, encodedVideoFrames } = {}) {
  return answerWaitMs >= collapseWaitMs && encodedVideoFrames > 0 &&
    Number.isFinite(estimateKbps) && estimateKbps < collapseEstimateKbps;
}
function rttThresholds(baselineMs) {
  const baseline = Number.isFinite(baselineMs) && baselineMs > 0 ? Math.min(baselineMs, rttBaselineCapMs) : 0;
  return {
    healthyBelowMs: Math.max(120, baseline + 60),
    poorAboveMs: Math.max(250, baseline + 150),
    criticalAboveMs: Math.max(500, baseline + 400)
  };
}

// Tracks the lowest RTT seen recently as the path's floor. Two rotating
// buckets give a window of one to two bucket lengths without storing every
// sample: a path change to a longer route is learned after the old bucket
// rotates out, and a shorter route is learned at once.
function createRTTBaseline(bucketSamples = 60) {
  let currentMin = null;
  let previousMin = null;
  let count = 0;

  function value() {
    if (currentMin === null) return previousMin;
    return previousMin === null ? currentMin : Math.min(currentMin, previousMin);
  }

  function observe(rttMs) {
    if (!Number.isFinite(rttMs) || rttMs < 0) return value();
    if (count >= bucketSamples) {
      previousMin = currentMin;
      currentMin = null;
      count = 0;
    }
    currentMin = currentMin === null ? rttMs : Math.min(currentMin, rttMs);
    count += 1;
    return value();
  }

  function reset() {
    currentMin = null;
    previousMin = null;
    count = 0;
  }

  return { observe, value, reset };
}

// sendEstimateForVerdict is the browser's send estimate as far as it says
// anything about the link. A browser answers any short disturbance by cutting
// the estimate to about what it is sending, and only video brings it back up:
// nothing probes the path for a participant who sends audio alone. Measured
// on a clean 20 mbit link, 1.5 s of extra delay cut the estimate of a
// participant with the camera off from about 1000 to 115 kbps in 11 of 11
// runs, and it stayed there for the 40 s watched. Under the 220 kbps bar that
// is a "poor" link every second: the ladder fell from level 3 to 0, which
// also cut that participant's audio (the profile's audio bitrate goes from 96
// to 24 kbps; about 95 to 40 on the wire), and the camera, once
// turned on, started at the lowest level and took 24 s to reach the top
// (0 s for a participant the disturbance had not touched). So while this
// participant encodes no video frame the estimate is left out of the verdict
// (returned as undefined, "not measured"); round trip, loss and jitter still
// count. Frames, not bytes: video-stream bytes can leave a participant whose
// camera is off (70 to 294 kbps with 0 frames, resends the server went on
// asking for until it was given a limit), and a rule on bytes then did
// nothing.
// An automatic pause is not such a case: its own recovery rules already
// allow for a starved estimate and stay as they were. A frame count that is
// not measured (null) keeps the estimate.
// Audio-only mode ("Protect audio") is such a case, the one that matters
// most: it sets videoSuspended as an automatic pause does, and while the
// rule looked at that flag a participant in it was "poor" for the 36 s
// watched, at level 0 with the audio cut from about 95 to 40 kbps, 2 of 2
// runs, beside a camera-off participant in the same room who was not. Hence
// the automatic pause, and only that, as the third argument.
// Left as it is: a camera turned on while the estimate is still starved. A
// participant with the microphone on had the estimate back within 2 s and
// kept level 3 (18 of 18 starts). A muted one sent about 43 kbps for 6 to
// 9 s before it came back, and went from 3 to 2 for 7 to 9 s (12 of 14).
// Leaving the first 4 s of video out as well only moved that step 4 s later
// (6 of 6, once to level 1), so it was taken out again.
// A sender held to little is another: the browser does not raise its estimate
// far above what is sent. Measured on a phone hotspot with 2 mbit of room and
// no loss: 167 kbps for the 32 of a still shared screen, 120 to 240 for the
// 110 of a camera at the lowest level, and the level then stayed there, with
// 24 kbps of voice, for most of the call. So the estimate says nothing either
// while it is clearly above what is sent (sentKbps, uploadHasRoom).
function sendEstimateForVerdict(availableOutgoingKbps, encodedVideoFrames, pausedAutomatically, sentKbps = null) {
  if (encodedVideoFrames === 0 && !pausedAutomatically) return undefined;
  if (!pausedAutomatically && uploadHasRoom({ estimateKbps: availableOutgoingKbps, sentKbps })) return undefined;
  return availableOutgoingKbps;
}

function classifyNetworkSample({ rttMs, packetLoss, jitterMs, availableOutgoingKbps, rttBaselineMs } = {}) {
  const { healthyBelowMs, poorAboveMs, criticalAboveMs } = rttThresholds(rttBaselineMs);
  const rttKnown = Number.isFinite(rttMs) && rttMs >= 0;
  const lossKnown = Number.isFinite(packetLoss) && packetLoss >= 0;
  const jitterKnown = Number.isFinite(jitterMs) && jitterMs >= 0;
  // Browsers report zero while the bandwidth estimate is still warming up.
  const capacityKnown = Number.isFinite(availableOutgoingKbps) && availableOutgoingKbps > 0;
  const hasSignal = rttKnown || lossKnown || jitterKnown || capacityKnown;
  const poor = (rttKnown && rttMs > poorAboveMs) || (lossKnown && packetLoss > 5) ||
    (jitterKnown && jitterMs > 50) || (capacityKnown && isBelowBitrate(availableOutgoingKbps, 220));
  // Capacity estimates can briefly under-report while a sender starts or resumes.
  // Use measured transport impairment to decide when video must be suspended.
  const critical = (rttKnown && rttMs > criticalAboveMs) || (lossKnown && packetLoss > 10) ||
    (jitterKnown && jitterMs > 120);
  const good = hasSignal && !poor && !critical && (!rttKnown || rttMs < healthyBelowMs) && (!lossKnown || packetLoss < 1) &&
    (!jitterKnown || jitterMs < 30) && (!capacityKnown || availableOutgoingKbps >= 350);
  // While video is suspended almost nothing is sent, so the bandwidth
  // estimate starves below every capacity bar and can no longer distinguish
  // congestion from idleness. Recovery from an automatic pause must therefore
  // also be able to key on transport health alone (RTT/loss/jitter in the
  // good band), ignoring the starved capacity estimate. At least one transport
  // metric must be measured — capacity alone cannot vouch for health.
  const transportHealthy = (rttKnown || lossKnown || jitterKnown) && !critical &&
    (!rttKnown || rttMs < healthyBelowMs) && (!lossKnown || packetLoss < 1) && (!jitterKnown || jitterMs < 30);
  // Steady: no loss and nothing past the poor bars, the starved estimate
  // ignored as for transportHealthy. Between the two sit the mobile links
  // whose round trip and jitter never settle (countLadderSteadySamples).
  const transportSteady = (rttKnown || lossKnown || jitterKnown) && !critical &&
    (!rttKnown || rttMs <= poorAboveMs) && (!lossKnown || packetLoss < 1) && (!jitterKnown || jitterMs <= 50);
  // Steady but for a loss under the poor bar, for createPauseRecovery alone.
  const transportUsable = (rttKnown || lossKnown || jitterKnown) && !critical &&
    (!rttKnown || rttMs <= poorAboveMs) && (!lossKnown || packetLoss <= 5) && (!jitterKnown || jitterMs <= 50);
  // Each of the two under its healthy bar (or not measured) on this sample.
  const rttCalm = !rttKnown || rttMs < healthyBelowMs;
  const jitterCalm = !jitterKnown || jitterMs < 30;
  // The part of `poor` that this participant's own sending can cause: a
  // queue building on its path (round trip) or a starved send estimate. Loss
  // and jitter here are inbound, measured on what the others send.
  const sendPathPoor = (rttKnown && rttMs > poorAboveMs) || (capacityKnown && isBelowBitrate(availableOutgoingKbps, 220));
  // Whether the round trip is the only reason for poor or critical: a stale
  // round trip (selectedCandidatePairRTTSample) then must not move a streak.
  const poorOnRTTAlone = poor && !((lossKnown && packetLoss > 5) || (jitterKnown && jitterMs > 50) ||
    (capacityKnown && isBelowBitrate(availableOutgoingKbps, 220)));
  // The same for the round trip and the jitter together (uploadHasRoom).
  const poorOnDelayAlone = poor && !((lossKnown && packetLoss > 5) ||
    (capacityKnown && isBelowBitrate(availableOutgoingKbps, 220)));
  const criticalOnRTTAlone = critical && !((lossKnown && packetLoss > 10) || (jitterKnown && jitterMs > 120));
  return { poor, critical, good, transportHealthy, transportSteady, transportUsable, rttCalm, jitterCalm, sendPathPoor, poorOnRTTAlone, poorOnDelayAlone, criticalOnRTTAlone };
}

// The voice bitrate a voice-only call keeps while the browser's estimate is
// low, or null. Without video the estimate never rises above its starting
// 300 kbps, so it cannot show a fast link; but it falls on a slow one (43 to
// 115 kbps on a 100 kbit upload, 186 on 700 kbit), and there the step from 48
// to 96 kbps of voice cost ten seconds with a fifth of the voice missing.
// A low estimate alone is no sign of a slow link: one 1.5 s disturbance on a
// 20 mbit link leaves it near 100 kbps until video is sent again. So the hold
// starts only while the ladder's own level gives the voice no more than this
// (profileBitrate). The same disturbance can cost the ladder a level for some
// seconds, so a link that has carried the full voice calmly for
// voiceOnlyProvenSamples is let back up once without the hold; it has to
// prove itself again before the next time.
const voiceOnlySlowBitrate = 48000;
const voiceOnlySlowBelowKbps = 200;
const voiceOnlyFastAboveKbps = 260;
const voiceOnlyFullVoiceKbps = 70;
const voiceOnlyProvenSamples = 10;

function createVoiceOnlyHold() {
  let held = false;
  let proven = 0;
  let excused = false;
  return {
    // One sample; returns the cap in bits per second, or null for none.
    // sentKbps is what the microphone really sent, so a muted one proves
    // nothing; calm is a round trip without a queue and no poor sample.
    tick({ voiceOnly, estimateKbps, profileBitrate, sentKbps, calm }) {
      const full = profileBitrate > voiceOnlySlowBitrate;
      if (full && excused) {
        excused = false;
        proven = 0;
      }
      if (full && !calm && proven < voiceOnlyProvenSamples) proven = 0;
      else if (full && calm && sentKbps >= voiceOnlyFullVoiceKbps) proven += 1;
      if (!voiceOnly) {
        held = false;
      } else if (estimateKbps > voiceOnlyFastAboveKbps) {
        held = false;
      } else if (estimateKbps > 0 && estimateKbps < voiceOnlySlowBelowKbps && !full) {
        // Browsers report zero while they have no estimate.
        if (proven >= voiceOnlyProvenSamples) excused = true;
        if (!excused) held = true;
      }
      return this.cap();
    },
    cap: () => (held ? voiceOnlySlowBitrate : null)
  };
}

// The round trip without the queue the server measures on this download. A
// download that another participant fills holds the round trip up exactly as a
// full upload does, and pausing the own camera cannot empty it: measured with
// one side on 250 kbit, that side's camera was paused by the other's video
// and stayed off for the rest of the call.
function roundTripWithoutDownloadQueue(rttMs, ownLink) {
  if (!Number.isFinite(rttMs) || !(ownLink?.queueMs > 0)) return rttMs;
  return Math.max(0, rttMs - ownLink.queueMs);
}

// The microphone's upload loss between two of the server's reports, in
// percent, or null without a new enough pair. The ladder judges the upload on
// the camera's packets; in a voice-only call there are none, and it climbed
// to 96 kbps of voice on a 100 kbit upload again and again.
const voiceUplinkMinPackets = 50;
const voiceUplinkMaxAgeMs = 10000;

function createVoiceUplinkLoss() {
  let previous = null;
  let lossPct = null;
  return function sample(stats) {
    const outbound = stats.findLast((stat) => stat.type === "outbound-rtp" && stat.kind === "audio");
    const remote = outbound && stats.findLast((stat) => stat.type === "remote-inbound-rtp" &&
      (stat.localId === outbound.id || (stat.ssrc != null && stat.ssrc === outbound.ssrc)));
    if (!Number.isFinite(remote?.packetsLost) || !Number.isFinite(outbound.packetsSent) ||
        outbound.timestamp - remote.timestamp > voiceUplinkMaxAgeMs) {
      previous = null;
      lossPct = null;
      return null;
    }
    const current = { id: outbound.id, at: remote.timestamp, sent: outbound.packetsSent, lost: remote.packetsLost };
    if (previous?.id !== current.id || current.sent < previous.sent) {
      previous = current;
      lossPct = null;
    } else if (current.at !== previous.at && current.sent - previous.sent >= voiceUplinkMinPackets) {
      lossPct = Math.min(100, Math.max(0, current.lost - previous.lost) / (current.sent - previous.sent) * 100);
      previous = current;
    }
    return lossPct;
  };
}

// The slowest way back for an automatically paused camera. The other ways need
// under 1 % loss, which a mobile link that always loses 2 or 3 % never has:
// measured on 250 kbit with 3 % loss, a camera paused by one burst stayed off
// for the rest of the call. The paused camera sends nothing, so the loss that
// is left is not its own, and the lowest level plays through it. A resume
// that is paused again within pauseRetryHoldSamples makes the next one wait
// twice as long.
const pauseRetrySamples = 15;
const pauseRetryHoldSamples = 30;
const pauseRetryMaxSamples = 120;

function createPauseRecovery() {
  let streak = null;
  let wait = pauseRetrySamples;
  let sinceResume = null;
  let wasPaused = false;
  return {
    // One sample; returns whether the paused camera may resume.
    tick(paused, { transportUsable, rttCalm, jitterCalm } = {}) {
      if (!paused) {
        if (wasPaused) sinceResume = 0;
        else if (sinceResume !== null && ++sinceResume > pauseRetryHoldSamples) {
          sinceResume = null;
          wait = pauseRetrySamples;
        }
        wasPaused = false;
        streak = null;
        return false;
      }
      if (!wasPaused && sinceResume !== null) wait = Math.min(pauseRetryMaxSamples, wait * 2);
      if (!wasPaused) sinceResume = null;
      wasPaused = true;
      streak = countLadderSteadySamples(streak, { transportSteady: transportUsable, rttCalm, jitterCalm });
      return Boolean(streak.rttCalm && streak.jitterCalm && streak.samples >= wait);
    }
  };
}

// The critical streak that pauses the camera (shouldPauseVideo). A tick
// whose only critical reason is a round trip already counted
// (rttFresh false) leaves the streak as it was: it is the same answer read
// again, neither new evidence nor a recovery.
function countCriticalSamples(criticalSamples, { critical, criticalOnRTTAlone } = {}, rttFresh = true) {
  if (critical && criticalOnRTTAlone && rttFresh === false) return criticalSamples;
  return critical ? criticalSamples + 1 : 0;
}

function shouldPauseVideo(isAutomaticProfile, adaptationLevel, criticalSamples, threshold = 3) {
  return criticalSamples >= threshold && (!isAutomaticProfile || adaptationLevel === 0);
}

// Estimate the receiver's own-link loss and jitter from per-stream
// measurements. Both metrics measured on one inbound stream mix the sender's
// uplink with the shared downlink, so pooling every stream blames the
// receiver's link for a remote sender's congestion — in a mixed-quality room
// that suspends video room-wide. A stream can only arrive with LOW loss and
// LOW jitter if the receiver's own path delivers it intact, so the minimum
// per-stream values are the best own-link estimate. Streams with too few
// packets in the window are too noisy to trust (and suspended streams report
// none at all), so they are skipped; with no qualifying stream, fall back to
// the pooled loss / the caller's previous jitter signal.
//
// The minimum still blames the receiver when every remote sender is on a bad
// uplink (B1 in docs/network-testing.md). senderUplink(participantID, stream),
// when given, returns what that sender's stream loses and queues before it
// leaves the SFU ({ lossPct, jitterMs }, relayed by the server as
// source_quality; the loss is per stream kind) or null; each stream is then
// discounted by its sender's share before the minimum is taken: the loss the
// receiver's own path adds is 1 - (1 - observed) / (1 - senderUplinkLoss),
// and its jitter is what remains above the sender's uplink jitter. Streams
// without a sender report are taken as they are.
//
// A stream whose sender already loses maxSenderLossPct or more says almost
// nothing about the receiver's own link: its few surviving packets are noise,
// and the discount divides by what is left, so a 2-point gap between a
// sender's report and its stream reads as 7-10 % own loss at 70-85 %, while a
// receiver's real 12 % hides inside the report's own variation. Such streams
// are skipped; when only they remain the own link is unmeasurable from the
// streams (lossPct and jitterMs null, unmeasurable true), not the pooled
// value they would pollute. The round trip and the send path still judge
// the link.
//
// The raw pooled loss is a fallback only when it is itself measurable. Two
// cases make it polluted, and both now withhold the loss (lossPct null, jitterMs
// as before): the pool holds fewer than minimumPooledPackets received + lost
// (pooledPackets, flagged poolTooSmall), and a stream too small to measure
// (skipped below) belongs to a sender whose uplink loses 2 % or more (flagged
// unmeasurable, as the near-outage case): its pool is the bad senders' own
// upload loss, with no minimum.
// Without pooledPackets (null) the pool's size is not checked.
function selectOwnLinkMeasurements(streams, {
  pooledLossPct = null,
  pooledPackets = null,
  fallbackJitterMs = null,
  minimumPackets = 5,
  senderUplink = null,
  maxSenderLossPct = 50,
  minimumPooledPackets = 20
} = {}) {
  // Streams with a sender report are pooled: every packet the receiver got
  // against every packet its own path was handed (each stream's expected
  // packets after its sender's reported loss). The minimum over discounted
  // streams was biased toward zero: a video stream with five packets in a
  // second reads 0 % about a third of the time at 20 % loss, and over-stated
  // reports cancel more on some streams than others, so a receiver's own
  // 12 % download loss read as 0 % (bad-downlink-among-bad-senders). Streams
  // without a report keep the minimum: a clean one proves the receiver's path.
  // A pool of fewer than minimumPooledPackets is noise (at the onset of a
  // sender's outage only a few late video packets remain: 6 packets read as
  // 13-31 % own loss on a clean link), so it counts as unmeasurable.
  let unreportedBestLoss = null;
  let reportedReceived = 0;
  let reportedExpectedOwnPath = 0;
  let bestJitter = null;
  let unmeasuredStreams = false;
  // A stream too small to measure still says something about its sender: a
  // sender losing 2 % or more upstream means the pooled fallback would carry
  // its upload loss, so the fallback is then refused (see the return below).
  let noisySkippedStreams = false;
  for (const stream of Array.isArray(streams) ? streams : []) {
    if (!stream || !Number.isFinite(stream.receivedDelta)) continue;
    const uplink = typeof senderUplink === "function" && stream.participantID
      ? senderUplink(stream.participantID, stream)
      : null;
    const reported = Number.isFinite(uplink?.lossPct) && uplink.lossPct >= 0;
    if (stream.receivedDelta < minimumPackets) {
      if (reported && uplink.lossPct >= Math.min(maxSenderLossPct, 2)) noisySkippedStreams = true;
      continue;
    }
    if (reported && uplink.lossPct >= maxSenderLossPct) {
      unmeasuredStreams = true;
      continue;
    }
    const lossPct = stream.lossPct;
    if (Number.isFinite(lossPct) && lossPct >= 0 && lossPct < 100) {
      if (reported) {
        const expected = stream.receivedDelta / (1 - lossPct / 100);
        reportedReceived += stream.receivedDelta;
        reportedExpectedOwnPath += expected * (1 - uplink.lossPct / 100);
      } else if (unreportedBestLoss === null || lossPct < unreportedBestLoss) {
        unreportedBestLoss = lossPct;
      }
    }
    let jitterMs = stream.jitterMs;
    if (Number.isFinite(jitterMs) && jitterMs >= 0 && Number.isFinite(uplink?.jitterMs) && uplink.jitterMs > 0) {
      jitterMs = Math.max(0, jitterMs - uplink.jitterMs);
    }
    if (Number.isFinite(jitterMs) && jitterMs >= 0 &&
        (bestJitter === null || jitterMs < bestJitter)) {
      bestJitter = jitterMs;
    }
  }
  const pooledEnough = reportedReceived >= minimumPooledPackets;
  if (reportedExpectedOwnPath > 0 && !pooledEnough) unmeasuredStreams = true;
  const reportedLoss = reportedExpectedOwnPath > 0 && pooledEnough
    ? Math.max(0, Math.round((1 - reportedReceived / reportedExpectedOwnPath) * 1000) / 10)
    : null;
  const bestLoss = reportedLoss === null ? unreportedBestLoss
    : (unreportedBestLoss === null ? reportedLoss : Math.min(reportedLoss, unreportedBestLoss));
  if (bestLoss === null && bestJitter === null && unmeasuredStreams) {
    return { lossPct: null, jitterMs: null, unmeasurable: true };
  }
  // The pooled fallback is refused when the pool is too small (fewer than
  // minimumPooledPackets received + lost, a handful of late packets at an
  // outage onset) or when a too-small stream belongs to a lossy sender: the
  // pool then carries the bad senders' own upload loss with no measured
  // minimum. The noisy-stream case reads as unmeasurable; a too-small pool
  // alone is flagged poolTooSmall (loss withheld, jitter kept).
  const poolTooSmall = Number.isFinite(pooledPackets) && pooledPackets < minimumPooledPackets;
  const pooledUnsafe = noisySkippedStreams || poolTooSmall;
  const fallbackUnsafe = unmeasuredStreams || pooledUnsafe;
  const jitterMs = bestJitter !== null ? bestJitter
    : (Number.isFinite(fallbackJitterMs) && fallbackJitterMs >= 0 ? fallbackJitterMs : null);
  if (bestLoss === null && pooledUnsafe) {
    // Two different reasons, two flags. Near-outage (noisy skipped) streams
    // mean the link is unjudgeable from the streams: unmeasurable, so the app
    // also drops the jitter. A too-small pool alone (a quiet room, the first
    // tick) only withholds the loss: the jitter of the streams still stands.
    return { lossPct: null, jitterMs, unmeasurable: noisySkippedStreams, poolTooSmall };
  }
  // Streams that could not be measured (near-outage senders, a pool too
  // small) must not fall back to the pooled loss they would pollute.
  return {
    lossPct: bestLoss !== null ? bestLoss
      : (!fallbackUnsafe && Number.isFinite(pooledLossPct) && pooledLossPct >= 0 ? pooledLossPct : null),
    jitterMs
  };
}

// The receiver's own-link loss and jitter: the SFU's measurement of this
// participant's download when it has a recent one, otherwise the estimate
// from the inbound streams (selectOwnLinkMeasurements). The SFU measures the
// download from this browser's transport-cc feedback about the SFU's own
// packets (downlink_quality), with nothing of any sender's uplink in it, so
// it holds where the estimate fails: every sender near an outage leaves the
// estimate unmeasurable, and over-stated sender reports cancel real download
// loss (B1, B14 in docs/network-testing.md). `server` is the last
// downlink_quality ({ lossPct, jitterMs, at }) or null; the server re-sends it
// about once a second, so one older than maxAgeMs is stale (an older server,
// a connection without transport-cc, or the first seconds of a call). It drives
// the ladder; the video pause stays on the estimate (pauseCondition in app.js),
// because the server's loss is counted before NACK repairs it.
function chooseOwnLinkQuality(server, estimate, nowMs, { maxAgeMs = 3000 } = {}) {
  const fresh = server && Number.isFinite(server.at) && nowMs - server.at <= maxAgeMs &&
    Number.isFinite(server.lossPct) && server.lossPct >= 0 &&
    Number.isFinite(server.jitterMs) && server.jitterMs >= 0;
  if (fresh) {
    const queueMs = Number.isFinite(server.queueMs) && server.queueMs >= 0 ? server.queueMs : 0;
    return { lossPct: server.lossPct, jitterMs: server.jitterMs, queueMs, at: server.at, unmeasurable: false, source: "server" };
  }
  return { ...estimate, unmeasurable: Boolean(estimate?.unmeasurable), source: "estimate" };
}

// What one remote sender's stream loses and queues before it leaves the SFU,
// for selectOwnLinkMeasurements' senderUplink: `source` is the sender's last
// source_quality ({ videoLossPct, audioLossPct, jitterMs, audioJitterMs }, each
// null when unknown) and `stream` the inbound window being discounted. Each
// stream kind takes its own report: a sender that pauses its camera on a bad
// uplink reports no camera jitter, yet its microphone still crosses the same
// queue, and charging that queueing to the receiver's link kept a participant
// on a fast link below the top level. An audio stream without its own jitter
// report falls back to the camera's, as before audio jitter was reported.
function senderUplinkForStream(source, stream) {
  if (!source) return null;
  const audio = stream?.kind === "audio";
  return {
    lossPct: audio ? source.audioLossPct : source.videoLossPct,
    jitterMs: audio && Number.isFinite(source.audioJitterMs) ? source.audioJitterMs : source.jitterMs
  };
}

// Downlink-overload protection without simulcast. With simulcast the SFU
// forwards each remote camera on a layer the receiver picks
// (chooseCameraLayer); without it every remote camera arrives at the rate
// its publisher sends, and the ladder and the video pause only act on this
// participant's own senders, so a phone with a thin download kept receiving
// every camera at full rate. What it can lower is what it subscribes to:
// remote cameras are shed, least important first, and added back one at a
// time once the download has room again.
//
// The trigger is the SFU's own measurement of this download
// (downlink_quality), never this browser's inbound streams, and loss alone
// is not enough: a cellular link loses packets that NACK repairs without
// being full, and shedding on that would black out video that plays. A full
// download shows a queue that does not empty (queue_delay_ms, the SFU's
// smallest transit of a window above the smallest of the last ten seconds).
// Loss counts as overload only alongside a queue. Judging loss against the
// rate instead (what arrived, grossed up by the loss, above what the link
// once carried cleanly) shed a camera on a download that only lost 12 % at
// random in the netns scenario: the resends that repair the loss arrive as
// bytes too, so the grossed-up rate read 20 % over what was sent. A
// policer that drops without queueing is left to the publishers' own
// adaptation.
const incomingShedQueueMs = 300;
const incomingShedLossPct = 5;
// A tail-drop queue that is full shows loss and a queue shallower than
// incomingShedQueueMs.
const incomingShedLossQueueMs = 150;
const incomingShedSamples = 3;
// The last camera still received waits longer. In a two-person call it is
// the only one, and the SFU tells its publisher when every viewer of it is
// overloaded (the viewers_overloaded message), so the publisher's ladder
// steps down: two
// poor samples a level, from "high" to the floor in about six. Shedding it
// at three blacked out a camera that a lower rate would have kept.
const incomingShedLastCameraSamples = 8;
// A queue that shrank this much since the SFU's last measurement is
// draining: what arrives is already below what the download carries. For
// the last camera such a sample neither counts toward shedding nor starts
// the count over; the publisher reached a rate that fits only as the count
// ran out, and the camera was shed with the backlog already going down.
const incomingDrainStepMs = 50;
// A queue this short says the download has room: a camera may come back.
const incomingCleanQueueMs = 100;
// Without the SFU's measurement, the inbound streams' loss under this says
// the same.
const incomingCleanLossPct = 2;

function createIncomingShedState() {
  return { shed: [], overloadSamples: 0, goodSamples: 0, lastAt: null, lastQueueMs: null };
}

// orderCamerasForShed returns cameraIDs most important first: pinned tiles,
// then the most recent speakers (lastSpokeAt: id -> ms), then the rest in
// the order given. The last ones are shed first.
function orderCamerasForShed(cameraIDs, { pinnedIDs = [], lastSpokeAt = null } = {}) {
  const pinned = new Set(pinnedIDs);
  const spoke = (id) => (lastSpokeAt && typeof lastSpokeAt.get === "function" ? lastSpokeAt.get(id) : undefined) || 0;
  return cameraIDs
    .map((id, index) => ({ id, index, pinned: pinned.has(id), spoke: spoke(id) }))
    .sort((a, b) => (b.pinned - a.pinned) || (b.spoke - a.spoke) || (a.index - b.index))
    .map(({ id }) => id);
}

// incomingOverload classifies one fresh downlink sample: overloaded, healthy
// (room to add a camera back), or neither.
function incomingOverload({ lossPct, queueMs }) {
  const loss = Number.isFinite(lossPct) ? lossPct : 0;
  const queue = Number.isFinite(queueMs) ? queueMs : 0;
  const overloaded = queue > incomingShedQueueMs || (loss > incomingShedLossPct && queue > incomingShedLossQueueMs);
  return { overloaded, healthy: queue <= incomingCleanQueueMs };
}

// chooseIncomingCameraShed is one diagnostics tick of the shedding, as a
// decision. Pure apart from `backoff`, a createClimbBackoff() kept for this
// alone (base 5 samples, doubling to 60 for an add-back that was shed again
// within its window).
//   state:  createIncomingShedState() or the previous result's state.
//   sample: { simulcastEnabled, ownLink (chooseOwnLinkQuality's result) }
//   cameras: the remote cameras subscribed or shed, most important first
//            (orderCamerasForShed); only cameras that send video.
//   pinnedIDs: tiles the viewer pinned, never shed while another can be.
// Returns { state, shed, changed }: shed is the cameras not to subscribe.
// A sample is the SFU's measurement once: the server re-sends it about once
// a second, and a tick that sees the same one again counts nothing.
function chooseIncomingCameraShed(state, sample, { cameras = [], pinnedIDs = [], backoff = null } = {}) {
  const previous = state || createIncomingShedState();
  const known = new Set(cameras);
  const result = (next) => ({ state: next, shed: next.shed, changed: !sameIDs(previous.shed, next.shed) });
  if (sample?.simulcastEnabled) {
    backoff?.reset();
    return result(createIncomingShedState());
  }
  const next = { ...previous, shed: previous.shed.filter((id) => known.has(id)) };
  // A pinned camera that is shed changes places with the least important
  // camera still received, when there is one that is not pinned.
  const pinned = new Set(pinnedIDs);
  for (const id of next.shed) {
    if (!pinned.has(id)) continue;
    const kept = cameras.filter((camera) => !next.shed.includes(camera) && !pinned.has(camera));
    if (!kept.length) continue;
    next.shed = next.shed.map((shedID) => (shedID === id ? kept[kept.length - 1] : shedID));
  }

  const ownLink = sample?.ownLink;
  if (ownLink?.source !== "server") {
    // Without the SFU's measurement (an older server, or so little arriving
    // that a window holds too few packets: audio alone under DTX), nothing
    // is shed; a camera is added back on the inbound streams' own clean
    // read, so a silent room with every camera shed does not stay so. With
    // nothing measurable arriving at all (the only camera shed and its
    // publisher muted: a two-person call with the other side quiet) there
    // is no read, and the camera stayed shed for good although the download
    // carried nothing. An empty download is not an overloaded one, so that
    // counts as clean too; streams too damaged to judge (unmeasurable) do
    // not.
    const clean = Number.isFinite(ownLink?.lossPct)
      ? ownLink.lossPct < incomingCleanLossPct
      : Boolean(ownLink) && !ownLink.unmeasurable;
    if (next.shed.length && clean) {
      backoff?.tick();
      next.overloadSamples = 0;
      next.goodSamples += 1;
      if (next.goodSamples >= (backoff ? backoff.threshold() : incomingShedSamples)) {
        next.shed = next.shed.slice(0, -1);
        next.goodSamples = 0;
        backoff?.noteClimb();
      }
    }
    return result(next);
  }
  if (ownLink.at !== undefined && ownLink.at === previous.lastAt) return result(next);
  next.lastAt = ownLink.at;
  backoff?.tick();

  const verdict = incomingOverload({ lossPct: ownLink.lossPct, queueMs: ownLink.queueMs });
  const queueMs = Number.isFinite(ownLink.queueMs) ? ownLink.queueMs : 0;
  const draining = Number.isFinite(previous.lastQueueMs) && queueMs <= previous.lastQueueMs - incomingDrainStepMs;
  next.lastQueueMs = queueMs;

  if (verdict.overloaded) {
    next.goodSamples = 0;
    const received = cameras.filter((id) => !next.shed.includes(id));
    const last = received.length <= 1;
    if (last && draining) return result(next);
    next.overloadSamples += 1;
    const needed = last ? incomingShedLastCameraSamples : incomingShedSamples;
    if (next.overloadSamples >= needed) {
      next.overloadSamples = 0;
      // Least important first; a pinned camera only once nothing else is left.
      const unpinned = received.filter((id) => !pinned.has(id));
      const victim = unpinned.length ? unpinned[unpinned.length - 1] : received[received.length - 1];
      if (victim !== undefined) {
        next.shed = [...next.shed, victim];
        backoff?.noteStepDown(true);
      }
    }
    return result(next);
  }
  next.overloadSamples = 0;
  if (!verdict.healthy || !next.shed.length) {
    next.goodSamples = 0;
    return result(next);
  }
  next.goodSamples += 1;
  if (next.goodSamples >= (backoff ? backoff.threshold() : climbBaseSamples)) {
    // The last shed is the most important of those shed.
    next.shed = next.shed.slice(0, -1);
    next.goodSamples = 0;
    backoff?.noteClimb();
  }
  return result(next);
}

function sameIDs(a, b) {
  return a.length === b.length && a.every((id, index) => id === b[index]);
}

function chooseParticipantLayout({
  width,
  height,
  count,
  gap = 12,
  aspectRatio = 16 / 9,
  minTileWidth = 144,
  minTileHeight = 88,
  maxTileWidth = 720,
  preferredColumns = 0,
  maxColumns = 0
}) {
  const participantCount = Math.max(0, Math.floor(Number(count) || 0));
  const stageWidth = Math.max(0, Number(width) || 0);
  const stageHeight = Math.max(0, Number(height) || 0);
  if (participantCount === 0 || stageWidth === 0 || stageHeight === 0) {
    return { columns: 1, rows: 0, tileWidth: 0, tileHeight: 0, rowCounts: [], overflow: false };
  }

  const candidates = [];
  const participantColumnLimit = maxColumns > 0
    ? Math.min(participantCount, Math.floor(maxColumns))
    : participantCount;
  for (let columns = 1; columns <= participantColumnLimit; columns += 1) {
    const rows = Math.ceil(participantCount / columns);
    const availableWidth = (stageWidth - gap * (columns - 1)) / columns;
    const availableHeight = (stageHeight - gap * (rows - 1)) / rows;
    if (availableWidth <= 0 || availableHeight <= 0) continue;
    const tileWidth = Math.min(availableWidth, availableHeight * aspectRatio, maxTileWidth);
    const tileHeight = tileWidth / aspectRatio;
    const belowMinimum = tileWidth < minTileWidth || tileHeight < minTileHeight;
    const area = tileWidth * tileHeight * participantCount;
    const stabilityBonus = preferredColumns === columns ? 0.06 : 0;
    const rowCounts = Array.from({ length: rows }, (_, row) =>
      Math.min(columns, participantCount - row * columns));
    candidates.push({
      columns,
      rows,
      tileWidth,
      tileHeight,
      rowCounts,
      belowMinimum,
      overflow: false,
      score: (belowMinimum ? area * 0.2 : area) + area * stabilityBonus
    });
  }

  const fallback = { columns: 1, rows: participantCount, tileWidth: 0, tileHeight: 0, rowCounts: [participantCount], overflow: false };
  const usableCandidates = candidates.filter((candidate) => !candidate.belowMinimum);
  if (participantCount === 3) {
    const balancedCandidate = usableCandidates.find((candidate) => candidate.columns === 2);
    if (balancedCandidate) {
      // A wide, short stage fits one row of three at much larger tiles than 2x2.
      const rowCandidate = usableCandidates.find((candidate) => candidate.columns === 3);
      const rowIsClearlyLarger = rowCandidate && rowCandidate.tileWidth * rowCandidate.tileHeight >=
        balancedCandidate.tileWidth * balancedCandidate.tileHeight * 1.3;
      return rowIsClearlyLarger ? rowCandidate : balancedCandidate;
    }
  }
  const rankedCandidates = usableCandidates.length > 0 ? usableCandidates : candidates;
  rankedCandidates.sort((left, right) =>
    right.score - left.score || left.columns - right.columns);
  return rankedCandidates[0] || fallback;
}

// On an upright phone stage, chooseParticipantLayout stacks three to six tiles
// in one column, because it sizes them as 16:9. People on phones send upright
// pictures, which are tiny in such a strip, so two tiles share each row and the
// rows fill the stage height. The one-column layout stays when most cameras
// that are on send a landscape picture. Returns null when it does not apply.
const phonePairMinTiles = 3;
const phonePairMaxTiles = 6;
const phonePairMinTileWidth = 120;

function choosePhonePairLayout({ width, height, count, gap = 8, portraitCameras = 0, landscapeCameras = 0 }) {
  if (count < phonePairMinTiles || count > phonePairMaxTiles) return null;
  if (!(width > 0) || !(height > width) || landscapeCameras > portraitCameras) return null;
  const rows = Math.ceil(count / 2);
  const tileWidth = (width - gap) / 2;
  const tileHeight = (height - gap * (rows - 1)) / rows;
  if (tileWidth < phonePairMinTileWidth || tileHeight <= 0) return null;
  const rowCounts = Array.from({ length: rows }, (_, row) => Math.min(2, count - row * 2));
  return { columns: 2, rows, tileWidth, tileHeight, rowCounts, overflow: false };
}

// A remote camera tile is stalled when the sender says its camera is on, this
// device is receiving it, and the decoded-frame count has not advanced for the
// threshold. A null baseline (no frame progress observed yet) is not a stall.
function videoStalled({ cameraOn, receiving, lastDecodeAdvanceMs, nowMs, thresholdMs = 3000 } = {}) {
  if (!cameraOn || !receiving) return false;
  if (!Number.isFinite(lastDecodeAdvanceMs) || !Number.isFinite(nowMs)) return false;
  return nowMs - lastDecodeAdvanceMs >= thresholdMs;
}

// Per-tile frame-progress tracker, run once per stats sample. An inactive
// sample (camera off or paused, not subscribed, local link down) drops the
// baseline, so turning the camera on or resubscribing starts a fresh window
// instead of inheriting an old timestamp. A count that changes in either
// direction, including a reset to a lower value on a new track, is progress.
function nextDecodeProgress(prev, decoded, nowMs, active, thresholdMs = 3000) {
  if (!active || !Number.isFinite(decoded)) return { progress: undefined, stalled: false };
  const progress = !prev || prev.framesDecoded !== decoded
    ? { framesDecoded: decoded, advancedAtMs: nowMs }
    : prev;
  const stalled = videoStalled({
    cameraOn: true,
    receiving: true,
    lastDecodeAdvanceMs: progress.advancedAtMs,
    nowMs,
    thresholdMs
  });
  return { progress, stalled };
}

// Drops per-stream samples whose stat id is absent from this tick's stats
// report. A receiver that left the report (track ended, transceiver reused)
// must not keep its jitter-buffer baseline for the rest of the session.
function pruneStaleSamples(samples, liveIDs) {
  let removed = 0;
  for (const id of samples.keys()) {
    if (liveIDs.has(id)) continue;
    samples.delete(id);
    removed += 1;
  }
  return removed;
}

// A receiver rebound to a new owner must not keep the previous owner's jitter
// target. null is the unset value of RTCRtpReceiver.jitterBufferTarget.
function clearVideoJitterBufferTarget(receiver) {
  if (!receiver || !("jitterBufferTarget" in receiver)) return false;
  try {
    receiver.jitterBufferTarget = null;
    return receiver.jitterBufferTarget === null;
  } catch (_) {
    return false;
  }
}

// What a quick rejoin resets on a participant tile that was still waiting out
// its removal timer. The tile keeps its element, so the stale badge, stall chip
// and sample streaks must be cleared explicitly. The pin comes back only when it
// was dropped by the leave and the user has not pinned or unpinned since.
function tileReuseResetPlan({ pinnedBeforeLeave = false, pinnedNow = false } = {}) {
  return {
    quality: "unknown",
    videoStalled: false,
    clearDecodeProgress: true,
    clearQualitySamples: true,
    restorePin: Boolean(pinnedBeforeLeave) && !pinnedNow
  };
}

// A remote sender is expected to deliver packets while its microphone is on,
// or while its camera is on and this client receives that tile's video.
function remoteSendingExpected({ micOn, cameraOn, subscribed } = {}) {
  return micOn === true || (cameraOn === true && subscribed === true);
}

// The local link state drives the connection badge; a missing or default
// value counts as up.
function isLinkUp(connectionState) {
  return (connectionState || "connected") === "connected";
}

if (typeof module !== "undefined") {
  module.exports = {
    videoStalled,
    nextDecodeProgress,
    remoteSendingExpected,
    isLinkUp,
    normalizePacketCounter,
    normalizePacketLoss10,
    packetCounterDeltas,
    packetLossPercentFromDeltas,
    selectOwnLinkMeasurements,
    chooseOwnLinkQuality,
    senderUplinkForStream,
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
    createVoiceUplinkLoss,
    createVoiceOnlyHold,
    roundTripWithoutDownloadQueue,
    shouldRecoverVideo,
    chooseCameraLayer,
    chooseSenderCameraLayers,
    cameraLayerLossPct,
    cameraStreamsLossPct,
    cameraDropPctForLayer,
    planCameraSimulcast,
    fitCameraSimulcastEncodings,
    applyServerDefaults,
    audioUploadQualityBitrates,
    isAudioUploadQuality,
    resolveAudioUploadBitrate,
    resolveCodecName,
    profileNameForQuality,
    initialProfileSelection,
    isBelowBitrate,
    selectedCandidatePair,
    selectedCandidatePairRTT,
    selectedCandidatePairRTTSample,
    holdPathRTT,
    sampleMinimumJitterBufferTarget,
    setVideoJitterBufferTarget,
    pruneStaleSamples,
    clearVideoJitterBufferTarget,
    tileReuseResetPlan,
    formatRTT,
    classifyNetworkSample,
    sendEstimateForVerdict,
    rttThresholds,
    createRTTBaseline,
    countLadderRecoverySamples,
    countLadderSteadySamples,
    steadyStreakClimbs,
    stepAdaptationLadder,
    uploadHasRoom,
    ladderLossPct,
    createFreezeMemory,
    createSkippedFrameWatch,
    createAnswerWait,
    uploadCollapsed,
    createOwnDelayMemory,
    uploadLossShowsAFullLink,
    shouldPauseVideo,
    countCriticalSamples,
    createIncomingShedState,
    orderCamerasForShed,
    incomingOverload,
    chooseIncomingCameraShed,
    chooseParticipantLayout,
    choosePhonePairLayout
  };
}
