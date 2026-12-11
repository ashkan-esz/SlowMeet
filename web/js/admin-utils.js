(function (global) {
  function parseMetrics(body) {
    return body.split('\n').reduce((values, line) => {
      const match = line.match(/^slowmeet_([a-z0-9_]+)\s+([-+]?[0-9]*\.?[0-9]+)$/);
      if (match) values[match[1]] = Number(match[2]);
      return values;
    }, {});
  }

  function capacityState(active, max) {
    if (!Number.isFinite(active) || !Number.isFinite(max) || max <= 0) {
      return {fraction: 0, label: 'Waiting for metrics', ariaLabel: 'Capacity unavailable'};
    }
    const fraction = Math.min(1, Math.max(0, active / max));
    const countLabel = `${active} of ${max} participant${max === 1 ? '' : 's'} allowed`;
    if (fraction >= 1) {
      return {fraction, label: `${countLabel} · full`, ariaLabel: `${countLabel}; meeting is full`};
    }
    if (fraction >= 0.8) {
      return {fraction, label: `${countLabel} · nearly full`, ariaLabel: `${countLabel}; meeting is nearly full`};
    }
    return {fraction, label: countLabel, ariaLabel: `${countLabel}; capacity available`};
  }

  // The server, its API and its config file use bits per second. The page shows
  // and accepts kilobytes per second: 1 kB/s is 8000 bits per second.
  const bitsPerKilobyte = 8000;

  // At most one decimal, and none when the rounded value is whole.
  function oneDecimal(value) {
    return String(Math.round(value * 10) / 10);
  }

  // Text for a rate given in bits per second: kB/s, and MB/s from 1000 kB/s up.
  function formatBitrate(value) {
    if (!Number.isFinite(value) || value < 0) return 'No data';
    const kilobytes = Math.round(value / bitsPerKilobyte * 10) / 10;
    if (kilobytes >= 1000) return `${oneDecimal(kilobytes / 1000)} MB/s`;
    return `${kilobytes} kB/s`;
  }

  function formatSampleAge(sampleAt, now = new Date()) {
    if (!(sampleAt instanceof Date) || Number.isNaN(sampleAt.getTime()) ||
        !(now instanceof Date) || Number.isNaN(now.getTime())) return 'Unknown age';
    const seconds = Math.max(0, Math.floor((now.getTime() - sampleAt.getTime()) / 1000));
    if (seconds < 5) return 'just now';
    if (seconds < 60) return `${seconds} seconds ago`;
    const minutes = Math.floor(seconds / 60);
    if (minutes < 60) return `${minutes} minute${minutes === 1 ? '' : 's'} ago`;
    const hours = Math.floor(minutes / 60);
    return `${hours} hour${hours === 1 ? '' : 's'} ago`;
  }

  function classifyNetworkHealth(values = {}) {
    if (!(values.network_samples_total > 0)) {
      return {level: 'unknown', label: 'No sample', detail: 'Awaiting network sample'};
    }
    const rtt = Number.isFinite(values.average_rtt_ms) ? values.average_rtt_ms : values.last_rtt_ms;
    const loss = values.last_packet_loss_percent;
    const jitter = values.last_jitter_ms;
    if (![rtt, loss, jitter].some(Number.isFinite)) {
      return {level: 'unknown', label: 'No sample', detail: 'No quality sample available'};
    }
    if ((Number.isFinite(rtt) && rtt > 500) || (Number.isFinite(loss) && loss > 10)) {
      return {level: 'danger', label: 'Critical', detail: 'Video may be reduced to protect audio'};
    }
    if ((Number.isFinite(rtt) && rtt > 250) || (Number.isFinite(loss) && loss >= 2)) {
      return {level: 'warning', label: 'Watch', detail: 'Video may reduce quality'};
    }
    return {level: 'success', label: 'Good', detail: 'Audio is prioritized'};
  }

  // The kB/s text an input shows for a stored value in bits per second.
  function displayByteRate(value) {
    if (!Number.isFinite(value) || value < 0) return '';
    return oneDecimal(value / bitsPerKilobyte);
  }

  // The bits per second to send for kB/s typed into an input, to the nearest
  // whole bit. Zero, empty and invalid text pass through for validation.
  function bitrateFromByteRate(value) {
    const kilobytes = Number(value);
    return Number.isFinite(kilobytes) && kilobytes > 0 ? Math.round(kilobytes * bitsPerKilobyte) : kilobytes;
  }

  // Keep the stored value while the field still shows its display text, so
  // saving an untouched field cannot round a rate that one decimal of kB/s
  // cannot express.
  function bitrateFromField(text, stored) {
    if (Number.isInteger(stored) && text === displayByteRate(stored)) return stored;
    return bitrateFromByteRate(text);
  }

  // Camera resolutions, smallest first, and the bitrate bounds in bits per
  // second. They mirror the server's validation, so the page can name a limit
  // in kB/s before the server rejects it.
  const cameraQualityOrder = ['240p', '360p', '480p', '720p', '1080p'];
  const maxVideoBitrate = 20000000;
  const maxAudioBitrate = 512000;
  const minScreenBitrate = 100000;
  const maxScreenBitrate = 8000000;

  function validateSettings(values, defaults = {}) {
    const errors = {};
    const qualityRank = {low: 0, medium: 1, high: 2, 'very-good': 3, ultra: 4};
    if (!Number.isInteger(values.max_participants) || values.max_participants < 1 || values.max_participants > 100) {
      errors.max_participants = 'Maximum participants must be a whole number from 1 to 100.';
    }
    if (!(values.default_video_quality in qualityRank)) {
      errors.default_video_quality = 'Choose a supported default video quality.';
    }
    if (!(values.max_video_quality in qualityRank)) {
      errors.max_video_quality = 'Choose a supported maximum video quality.';
    } else if (values.default_video_quality in qualityRank &&
      qualityRank[values.default_video_quality] > qualityRank[values.max_video_quality]) {
      errors.default_video_quality = 'Default quality cannot exceed the maximum quality.';
    }
    if (!Number.isInteger(values.max_video_bitrate) || values.max_video_bitrate < 1) {
      errors.max_video_bitrate = 'Maximum video bitrate must be positive.';
    } else if (values.max_video_bitrate > maxVideoBitrate) {
      errors.max_video_bitrate = `Maximum video bitrate cannot exceed ${displayByteRate(maxVideoBitrate)} kB/s.`;
    }
    // The defaults are edited in the same form; a caller that does not send
    // them is checked against the values the server last reported.
    const defaultVideoFPS = Number(values.default_video_fps ?? defaults.default_video_fps);
    if (values.default_video_fps !== undefined &&
      (!Number.isInteger(values.default_video_fps) || values.default_video_fps < 1 || values.default_video_fps > 60)) {
      errors.default_video_fps = 'Default video FPS must be a whole number from 1 to 60.';
    }
    if (!Number.isInteger(values.max_video_fps) || values.max_video_fps < 1 || values.max_video_fps > 60) {
      errors.max_video_fps = 'Maximum video FPS must be a whole number from 1 to 60.';
    } else if (Number.isFinite(defaultVideoFPS) && values.max_video_fps < defaultVideoFPS) {
      errors.max_video_fps = `Maximum video FPS cannot be below the default of ${defaultVideoFPS} FPS.`;
    }
    const defaultAudioBitrate = Number(values.default_audio_bitrate ?? defaults.default_audio_bitrate);
    if (values.default_audio_bitrate !== undefined &&
      (!Number.isInteger(values.default_audio_bitrate) || values.default_audio_bitrate < 1)) {
      errors.default_audio_bitrate = 'Default audio bitrate must be positive.';
    }
    if (!Number.isInteger(values.max_audio_bitrate) || values.max_audio_bitrate < 1) {
      errors.max_audio_bitrate = 'Maximum audio bitrate must be positive.';
    } else if (Number.isFinite(defaultAudioBitrate) && values.max_audio_bitrate < defaultAudioBitrate) {
      errors.max_audio_bitrate = 'Maximum audio bitrate cannot be below the default audio bitrate.';
    } else if (values.max_audio_bitrate > maxAudioBitrate) {
      errors.max_audio_bitrate = `Maximum audio bitrate cannot exceed ${displayByteRate(maxAudioBitrate)} kB/s.`;
    }
    if (values.default_video_bitrate !== undefined) {
      // Zero means Automatic, so it is valid under any maximum.
      if (!Number.isInteger(values.default_video_bitrate) || values.default_video_bitrate < 0) {
        errors.default_video_bitrate = 'Default video bitrate must be 0 (Automatic) or positive.';
      } else if (Number.isInteger(values.max_video_bitrate) && values.default_video_bitrate > values.max_video_bitrate) {
        errors.default_video_bitrate = 'Default video bitrate cannot exceed the maximum video bitrate.';
      }
    }
    if (values.max_camera_quality !== undefined || values.default_camera_quality !== undefined) {
      const maxRank = cameraQualityOrder.indexOf(values.max_camera_quality);
      const defaultRank = cameraQualityOrder.indexOf(values.default_camera_quality);
      if (maxRank < 0) errors.max_camera_quality = 'Choose a supported maximum camera resolution.';
      if (defaultRank < 0) {
        errors.default_camera_quality = 'Choose a supported default camera resolution.';
      } else if (maxRank >= 0 && defaultRank > maxRank) {
        errors.default_camera_quality = 'Default camera resolution cannot exceed the maximum camera resolution.';
      }
    }
    if (values.max_screen_fps !== undefined || values.default_screen_fps !== undefined) {
      const maxValid = Number.isInteger(values.max_screen_fps) && values.max_screen_fps >= 1 && values.max_screen_fps <= 60;
      if (!maxValid) errors.max_screen_fps = 'Maximum screen share FPS must be a whole number from 1 to 60.';
      if (!Number.isInteger(values.default_screen_fps) || values.default_screen_fps < 0) {
        errors.default_screen_fps = 'Default screen share FPS must be 0 (Automatic) or a whole number of at least 1.';
      } else if (maxValid && values.default_screen_fps > values.max_screen_fps) {
        errors.default_screen_fps = 'Default screen share FPS cannot exceed the maximum screen share FPS.';
      }
    }
    if (values.max_screen_bitrate !== undefined || values.default_screen_bitrate !== undefined) {
      const maxValid = Number.isInteger(values.max_screen_bitrate) &&
        values.max_screen_bitrate >= minScreenBitrate && values.max_screen_bitrate <= maxScreenBitrate;
      const lowest = displayByteRate(minScreenBitrate);
      const highest = displayByteRate(maxScreenBitrate);
      if (!maxValid) errors.max_screen_bitrate = `Maximum screen share bitrate must be from ${lowest} to ${highest} kB/s.`;
      if (!Number.isInteger(values.default_screen_bitrate) ||
        (values.default_screen_bitrate !== 0 && values.default_screen_bitrate < minScreenBitrate)) {
        errors.default_screen_bitrate = `Default screen share bitrate must be 0 (Automatic) or at least ${lowest} kB/s.`;
      } else if (maxValid && values.default_screen_bitrate > values.max_screen_bitrate) {
        errors.default_screen_bitrate = 'Default screen share bitrate cannot exceed the maximum screen share bitrate.';
      }
    }
    if (values.video_codecs !== undefined || values.default_video_codec !== undefined) {
      const videoCodecs = Array.isArray(values.video_codecs) ? values.video_codecs : [];
      if (!videoCodecs.includes('vp8')) {
        errors.default_video_codec = 'VP8 must stay enabled as the codec every browser can play.';
      } else if (!videoCodecs.includes(values.default_video_codec)) {
        errors.default_video_codec = 'The default codec must be one of the enabled codecs.';
      }
    }
    return errors;
  }

  function buildDiagnostics(input) {
    const metrics = input.metrics || {};
    const settings = input.settings || {};
    return JSON.stringify({
      captured_at: input.capturedAt,
      service: {
        status: input.serviceStatus ?? null,
        active_participants: metrics.active_participants ?? null,
        max_participants: metrics.max_participants ?? null,
        peer_connections: metrics.peer_connections ?? null,
        reconnects_total: metrics.reconnects_total ?? null,
        connection_failures_total: metrics.connection_failures_total ?? null
      },
      network: {
        network_samples_total: metrics.network_samples_total ?? null,
        last_network_sample_timestamp_seconds: metrics.last_network_sample_timestamp_seconds ?? null,
        average_rtt_ms: metrics.average_rtt_ms ?? null,
        last_rtt_ms: metrics.last_rtt_ms ?? null,
        last_packet_loss_percent: metrics.last_packet_loss_percent ?? null,
        last_jitter_ms: metrics.last_jitter_ms ?? null,
        last_video_kbps: metrics.last_video_kbps ?? null,
        last_audio_kbps: metrics.last_audio_kbps ?? null
      },
      policy: {
        default_video_quality: settings.default_video_quality ?? null,
        max_video_quality: settings.max_video_quality ?? null,
        max_video_bitrate: settings.max_video_bitrate ?? metrics.max_video_bitrate ?? null,
        max_video_fps: settings.max_video_fps ?? null,
        max_audio_bitrate: settings.max_audio_bitrate ?? metrics.max_audio_bitrate ?? null,
        default_video_fps: settings.default_video_fps ?? null,
        default_audio_bitrate: settings.default_audio_bitrate ?? null,
        max_camera_quality: settings.max_camera_quality ?? null,
        default_camera_quality: settings.default_camera_quality ?? null,
        default_video_bitrate: settings.default_video_bitrate ?? null,
        max_screen_fps: settings.max_screen_fps ?? null,
        default_screen_fps: settings.default_screen_fps ?? null,
        max_screen_bitrate: settings.max_screen_bitrate ?? null,
        default_screen_bitrate: settings.default_screen_bitrate ?? null,
        screen_share_enabled: settings.screen_share_enabled ?? null,
        video_codecs: settings.video_codecs ?? null,
        default_video_codec: settings.default_video_codec ?? null,
        max_participants: settings.max_participants ?? null,
        retain_chat_history: settings.retain_chat_history ?? null,
        enabled_connection_methods: settings.enabled_connection_methods ?? null
      }
    }, null, 2);
  }

  global.parseMetrics = parseMetrics;
  global.capacityState = capacityState;
  global.formatBitrate = formatBitrate;
  global.formatSampleAge = formatSampleAge;
  global.classifyNetworkHealth = classifyNetworkHealth;
  global.displayByteRate = displayByteRate;
  global.bitrateFromByteRate = bitrateFromByteRate;
  global.bitrateFromField = bitrateFromField;
  global.validateSettings = validateSettings;
  global.buildDiagnostics = buildDiagnostics;
  if (typeof module !== 'undefined') {
    module.exports = {
      parseMetrics,
      capacityState,
      formatBitrate,
      formatSampleAge,
      classifyNetworkHealth,
      displayByteRate,
      bitrateFromByteRate,
      bitrateFromField,
      validateSettings,
      buildDiagnostics
    };
  }
})(typeof window !== 'undefined' ? window : globalThis);
