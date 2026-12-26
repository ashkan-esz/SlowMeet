'use strict';

// How late this participant hears (or sees) each other one, for the People
// panel. An estimate: half the sender's round trip to the server, half this
// browser's own, and the time the sender's media waits in this browser's
// jitter buffer. Clocks are never compared, so they need not agree. Capture,
// encoding, decoding and the speaker or screen are not measured, so the real
// delay is somewhat higher.
(function (global) {
  // Audio first: it is what makes a conversation feel late. A kind that has
  // not played anything for bufferMaxAgeMs is passed over.
  const kinds = ['audio', 'camera', 'screen'];
  const bufferMaxAgeMs = 5000;
  const smoothing = 0.3;
  const maxRttMs = 120000;
  // The shown number moves only by a change worth reading.
  const minShownStepMs = 20;
  const shownStepShare = 0.1;
  const details = Object.freeze({
    audio: 'Estimated from audio',
    camera: 'Estimated from video',
    screen: 'Estimated from video',
    network: 'Estimated from network only'
  });

  // A relayed rtt_ms; null when missing or out of range.
  function normalizeRoundTrip(value) {
    return Number.isInteger(value) && value >= 1 && value <= maxRttMs ? value : null;
  }

  function createDelayMeter() {
    const counters = new Map(); // inbound-rtp stat id -> { delay, emitted }
    const buffers = new Map(); // participant -> { [kind]: { ms, atMs } }
    const shown = new Map(); // participant -> { ms, source }

    // Takes one inbound-rtp stat. The counters are totals, so the wait is
    // the growth since the previous stat of the same stream.
    function observe(participantID, kind, stat, nowMs) {
      const delay = stat?.jitterBufferDelay;
      const emitted = stat?.jitterBufferEmittedCount;
      if (!participantID || !kinds.includes(kind) || !stat.id || !Number.isFinite(delay) || !Number.isFinite(emitted)) return;
      const previous = counters.get(stat.id);
      counters.set(stat.id, { delay, emitted });
      if (!previous || emitted <= previous.emitted || delay < previous.delay) return;
      const ms = (delay - previous.delay) / (emitted - previous.emitted) * 1000;
      const own = buffers.get(participantID) || {};
      const last = own[kind];
      const fresh = last && nowMs - last.atMs <= bufferMaxAgeMs;
      own[kind] = { ms: fresh ? last.ms + (ms - last.ms) * smoothing : ms, atMs: nowMs };
      buffers.set(participantID, own);
    }

    // { ms, source } to show, or null while either round trip is unknown.
    function estimate(participantID, ownRttMs, theirRttMs, nowMs) {
      if (!Number.isFinite(ownRttMs) || ownRttMs < 0 || !Number.isFinite(theirRttMs) || theirRttMs < 0) {
        shown.delete(participantID);
        return null;
      }
      const own = buffers.get(participantID);
      const source = kinds.find((kind) => own?.[kind] && nowMs - own[kind].atMs <= bufferMaxAgeMs) || 'network';
      const ms = (ownRttMs + theirRttMs) / 2 + (source === 'network' ? 0 : own[source].ms);
      const last = shown.get(participantID);
      if (last && last.source === source && Math.abs(ms - last.ms) < Math.max(minShownStepMs, last.ms * shownStepShare)) {
        return last;
      }
      const next = { ms: Math.max(10, Math.round(ms / 10) * 10), source };
      shown.set(participantID, next);
      return next;
    }

    function forget(participantID) {
      buffers.delete(participantID);
      shown.delete(participantID);
    }

    function reset() {
      counters.clear();
      buffers.clear();
      shown.clear();
    }

    return Object.freeze({ observe, estimate, forget, reset });
  }

  // The People row's line for an estimate, in describePublishStats' shape.
  function delayLine(estimate) {
    if (!estimate) return null;
    return { kind: 'delay', title: 'Delay', detail: details[estimate.source], rate: `~${estimate.ms} ms`, off: false };
  }

  const api = Object.freeze({ normalizeRoundTrip, createDelayMeter, delayLine });
  global.SlowMeetParticipantDelay = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(typeof window !== 'undefined' ? window : globalThis);
