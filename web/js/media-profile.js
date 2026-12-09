'use strict';

// What each participant uploads, as the People panel shows it: the camera,
// screen share and microphone each with the profile they send with and the
// rate they upload at. The server relays every participant's own report
// (publish_stats); this module checks those reports and writes the lines.
(function (global) {
  const cameraProfileLabels = Object.freeze({
    'very-slow': 'Very slow',
    slow: 'Slow',
    normal: 'Normal',
    high: 'High',
    'very-good': 'Very good',
    ultra: 'Ultra',
    custom: 'Custom'
  });
  const audioProfileLabels = Object.freeze({
    low: 'Low',
    standard: 'Standard',
    good: 'Good',
    high: 'High',
    best: 'Best',
    studio: 'Studio',
    max: 'Max'
  });
  const maxDimension = 8192;
  const maxFps = 120;
  const maxVideoKbps = 25000;
  const maxAudioKbps = 1024;

  // Same text as SlowMeetVideoQuality.formatDataRate (the house unit is
  // bytes per second); kept here so this module loads on its own.
  function formatRate(bitsPerSecond) {
    const kilobytes = bitsPerSecond / 8000;
    if (kilobytes >= 1000) return `${Number((kilobytes / 1000).toFixed(1))} MB/s`;
    return `${Number(kilobytes.toFixed(kilobytes < 10 ? 1 : 0))} kB/s`;
  }

  function boundedInteger(value, min, max) {
    return Number.isInteger(value) && value >= min && value <= max ? value : null;
  }

  function knownProfile(labels, value) {
    return Boolean(labels) && typeof value === 'string' && Object.prototype.hasOwnProperty.call(labels, value);
  }

  function normalizeStream(raw, kind) {
    if (!raw || typeof raw !== 'object') return null;
    const video = kind !== 'audio';
    const labels = kind === 'camera' ? cameraProfileLabels : kind === 'audio' ? audioProfileLabels : null;
    const maxKbps = video ? maxVideoKbps : maxAudioKbps;
    return {
      profile: knownProfile(labels, raw.profile) ? raw.profile : '',
      auto: kind !== 'screen' && raw.auto === true,
      off: kind !== 'screen' && raw.off === true,
      width: video ? boundedInteger(raw.width, 1, maxDimension) : null,
      height: video ? boundedInteger(raw.height, 1, maxDimension) : null,
      fps: video ? boundedInteger(raw.fps, 1, maxFps) : null,
      targetKbps: boundedInteger(raw.target_kbps, 1, maxKbps),
      kbps: boundedInteger(raw.kbps, 0, maxKbps)
    };
  }

  // The relayed publish object, checked field by field: anything out of
  // range or of the wrong type reads as unknown. null when there is nothing.
  function normalizePublishStats(raw) {
    if (!raw || typeof raw !== 'object') return null;
    return {
      camera: normalizeStream(raw.camera, 'camera'),
      screen: normalizeStream(raw.screen, 'screen'),
      audio: normalizeStream(raw.audio, 'audio')
    };
  }

  function videoDetail(stream) {
    const parts = [];
    if (stream.width && stream.height) parts.push(`${stream.width}×${stream.height}`);
    if (stream.fps) parts.push(`${stream.fps} FPS`);
    if (stream.targetKbps) parts.push(`max ${formatRate(stream.targetKbps * 1000)}`);
    return parts;
  }

  function profileName(stream, labels) {
    const label = labels[stream.profile] || '';
    if (stream.auto) return label ? `Automatic (${label})` : 'Automatic';
    return label;
  }

  // The rate, or for a stream set up but not sending what it is instead:
  // a camera that is off, a microphone that is muted.
  function rateText(stream, offText) {
    if (stream.off) return offText;
    return stream.kbps == null ? '—' : formatRate(stream.kbps * 1000);
  }

  // One line per stream a participant has set up, camera then screen then
  // microphone: { kind, title, detail, rate, off }. A camera or microphone
  // that is not sending keeps its line, with the profile it would send with
  // and off set; streams never set up are left out.
  function describePublishStats(stats) {
    if (!stats) return [];
    const lines = [];
    if (stats.camera) {
      const name = profileName(stats.camera, cameraProfileLabels);
      lines.push({
        kind: 'camera',
        title: 'Camera',
        detail: [name, ...videoDetail(stats.camera)].filter(Boolean).join(' · '),
        rate: rateText(stats.camera, 'Off'),
        off: stats.camera.off
      });
    }
    if (stats.screen) {
      lines.push({
        kind: 'screen', title: 'Screen', detail: videoDetail(stats.screen).join(' · '), rate: rateText(stats.screen), off: false
      });
    }
    if (stats.audio) {
      const parts = [profileName(stats.audio, audioProfileLabels)];
      if (stats.audio.targetKbps) parts.push(`max ${formatRate(stats.audio.targetKbps * 1000)}`);
      lines.push({
        kind: 'audio', title: 'Audio', detail: parts.filter(Boolean).join(' · '), rate: rateText(stats.audio, 'Muted'), off: stats.audio.off
      });
    }
    return lines;
  }

  // The wire form of one stream for network_state's publish object, from
  // the browser's own sender: whole numbers inside the server's bounds.
  // stream is { profile, auto, width, height, fps, targetKbps, kbps } with
  // kbps null while not measured yet.
  function publishStreamReport(stream, kind) {
    if (!stream) return undefined;
    const video = kind !== 'audio';
    const maxKbps = video ? maxVideoKbps : maxAudioKbps;
    const clamp = (value, max) => (Number.isFinite(value) && value > 0 ? Math.min(max, Math.round(value)) : 0);
    const report = {};
    const labels = kind === 'camera' ? cameraProfileLabels : kind === 'audio' ? audioProfileLabels : null;
    if (knownProfile(labels, stream.profile)) report.profile = stream.profile;
    else if (kind === 'camera') report.profile = 'custom';
    if (kind !== 'screen' && stream.auto) report.auto = true;
    const off = kind !== 'screen' && stream.off === true;
    if (off) report.off = true;
    if (video) {
      const width = clamp(stream.width, maxDimension);
      const height = clamp(stream.height, maxDimension);
      const fps = clamp(stream.fps, maxFps);
      if (width) report.width = width;
      if (height) report.height = height;
      if (fps) report.fps = fps;
    }
    const target = clamp(stream.targetKbps, maxKbps);
    if (target) report.target_kbps = target;
    // A stream that is off reports no rate: resends and padding can still
    // leave a muted or stopped sender, and they would only add noise.
    report.kbps = off ? 0 : Number.isFinite(stream.kbps) && stream.kbps >= 0 ? Math.min(maxKbps, Math.round(stream.kbps)) : -1;
    return report;
  }

  // network_state's publish object: an empty object when nothing is sent,
  // so the room hears a stream stop.
  function publishReport(stats) {
    const report = {};
    const camera = publishStreamReport(stats?.camera, 'camera');
    const screen = publishStreamReport(stats?.screen, 'screen');
    const audio = publishStreamReport(stats?.audio, 'audio');
    if (camera) report.camera = camera;
    if (screen) report.screen = screen;
    if (audio) report.audio = audio;
    return report;
  }

  // Whether a new publish report is worth sending, given the last one sent
  // and the milliseconds since: a stream starting or stopping, or a change of
  // profile, size or ceiling, at once; a rate or frame-rate change only past
  // the step and after minRateIntervalMs. Everything else is left out of
  // network_state, so a steady sender adds nothing to its upload.
  const minRateIntervalMs = 5000;
  const minKbpsStep = 8;
  const kbpsStepPercent = 15;
  const fpsStep = 3;
  const streamKinds = ['camera', 'screen', 'audio'];

  function streamProfileChanged(previous, next) {
    if (!previous !== !next) return true;
    if (!previous) return false;
    return previous.profile !== next.profile || Boolean(previous.auto) !== Boolean(next.auto) ||
      Boolean(previous.off) !== Boolean(next.off) ||
      previous.width !== next.width || previous.height !== next.height || previous.target_kbps !== next.target_kbps;
  }

  function streamRateChanged(previous, next) {
    if (!previous || !next) return false;
    if (Math.abs((previous.fps || 0) - (next.fps || 0)) >= fpsStep) return true;
    if ((previous.kbps < 0) !== (next.kbps < 0)) return true;
    const step = Math.max(minKbpsStep, Math.trunc(previous.kbps * kbpsStepPercent / 100));
    return Math.abs(previous.kbps - next.kbps) >= step;
  }

  function publishReportChanged(previous, next, sinceLastMs) {
    if (!previous) return true;
    if (streamKinds.some((kind) => streamProfileChanged(previous[kind], next[kind]))) return true;
    if (!(sinceLastMs >= minRateIntervalMs)) return false;
    return streamKinds.some((kind) => streamRateChanged(previous[kind], next[kind]));
  }

  const api = Object.freeze({ normalizePublishStats, describePublishStats, publishReport, publishReportChanged, formatRate });
  global.SlowMeetMediaProfile = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(typeof window !== 'undefined' ? window : globalThis);
