// Participant-chosen video limits: the Custom profile's ceilings for the
// outgoing camera, screen-share ceilings, and a cap on the incoming camera
// layer. Every value here is an upper bound. The server's MAX_VIDEO_* limits
// still win, and adaptation still steps down underneath on a poor network.
(function exposeVideoQuality(root) {
  // Option values as the Settings selects carry them. Frame rates are in
  // frames per second, bitrates in kbit/s; "auto" means no participant limit.
  const capOptions = Object.freeze({
    videoFps: Object.freeze(["auto", "60", "30", "24", "15", "10", "5"]),
    videoBitrate: Object.freeze(["auto", "3000", "2000", "1500", "1000", "650", "400", "250", "150"]),
    screenFps: Object.freeze(["auto", "30", "15", "10", "5"]),
    screenBitrate: Object.freeze(["auto", "3000", "1500", "1000", "600", "300"]),
    receive: Object.freeze(["auto", "high", "medium", "low"])
  });
  const cameraLayerRank = Object.freeze({ low: 0, medium: 1, high: 2 });
  const bitrateKinds = new Set(["videoBitrate", "screenBitrate"]);
  const fpsKinds = new Set(["videoFps", "screenFps"]);

  // A stored or selected value, or "auto" when it is not one of the options.
  function normalizeCap(kind, value) {
    const options = capOptions[kind];
    if (!options) return "auto";
    const text = typeof value === "number" ? String(value) : value;
    return options.includes(text) ? text : "auto";
  }

  // The numeric ceiling of an option: frames per second, or bits per second
  // for a bitrate. null for "auto", anything unknown, and the receive cap.
  function capNumber(kind, value) {
    const normalized = normalizeCap(kind, value);
    if (normalized === "auto" || !(bitrateKinds.has(kind) || fpsKinds.has(kind))) return null;
    const number = Number(normalized);
    return bitrateKinds.has(kind) ? number * 1000 : number;
  }

  // Whether the server's limits leave room for an option. "auto" always fits;
  // an unknown limit (not yet loaded) allows everything.
  function optionAllowed(kind, value, hostLimits) {
    const number = capNumber(kind, value);
    if (number === null) return true;
    const limit = bitrateKinds.has(kind) ? Number(hostLimits?.maxVideoBitrate) : Number(hostLimits?.maxVideoFPS);
    if (limit > 0 && number > limit) return false;
    // Screen share has ceilings of its own when the server sets them; they
    // apply on top of the video ceilings above.
    if (kind === "screenFps" || kind === "screenBitrate") {
      const screenLimit = Number(kind === "screenBitrate" ? hostLimits?.maxScreenBitrate : hostLimits?.maxScreenFPS);
      if (screenLimit > 0 && number > screenLimit) return false;
    }
    return true;
  }

  // The numeric option nearest to a value in the option's unit (fps, or
  // bits per second for a bitrate); ties go to the lower option.
  function nearestCapOption(kind, value) {
    const target = Number(value);
    if (!Number.isFinite(target) || target <= 0) return "auto";
    let best = "auto";
    let bestDistance = Infinity;
    for (const option of capOptions[kind] || []) {
      const number = capNumber(kind, option);
      if (number === null) continue;
      const distance = Math.abs(number - target);
      if (distance < bestDistance || (distance === bestDistance && number < capNumber(kind, best))) {
        best = option;
        bestDistance = distance;
      }
    }
    return best;
  }

  // The top step of the Custom ladder. preset is the camera capture preset
  // ({width, height, fps}); fpsCap and bitrateCap are numbers or null.
  // Resolution never exceeds the server's maximum quality (profiles[maxIndex]).
  // Without a frame-rate cap the preset's rate is used; without a bitrate cap,
  // the bitrate of the first built-in profile tall enough for the preset.
  // audioBitrate (the app passes Automatic's top) keeps the video limits from
  // changing the audio; without it the tall-enough profile's audio is used.
  function customTopLevel({ profiles, preset, fpsCap = null, bitrateCap = null, hostLimits = {}, maxIndex = -1, audioBitrate = null }) {
    if (!Array.isArray(profiles) || profiles.length === 0 || !preset) return null;
    const limitIndex = maxIndex >= 0 && maxIndex < profiles.length ? maxIndex : profiles.length - 1;
    const allowed = profiles.slice(0, limitIndex + 1);
    const limitProfile = allowed[allowed.length - 1];
    const tallEnough = allowed.find((item) => item.height >= preset.height) || limitProfile;
    const shrink = preset.height > limitProfile.height;
    const width = shrink ? limitProfile.width : preset.width;
    const height = shrink ? limitProfile.height : preset.height;
    const hostFps = Number(hostLimits.maxVideoFPS) > 0 ? Number(hostLimits.maxVideoFPS) : Infinity;
    const hostBitrate = Number(hostLimits.maxVideoBitrate) > 0 ? Number(hostLimits.maxVideoBitrate) : Infinity;
    const fps = Math.min(fpsCap > 0 ? fpsCap : preset.fps, hostFps);
    const bitrate = Math.min(bitrateCap > 0 ? bitrateCap : tallEnough.bitrate, hostBitrate);
    return { name: "custom", width, height, fps, bitrate, audioBitrate: audioBitrate > 0 ? audioBitrate : tallEnough.audioBitrate };
  }

  // The Custom ladder: every built-in step that is below the top on both
  // bitrate and size, then the top. Profiles rise in both, so the built-in
  // part is always a prefix of the profile list. No step runs faster than
  // the top's frame rate.
  function customLadder(profiles, top) {
    if (!top) return [];
    return (profiles || [])
      .filter((item) => item.bitrate < top.bitrate && item.height <= top.height)
      .map((item) => (item.fps > top.fps ? { ...item, fps: top.fps } : item))
      .concat(top);
  }

  // The screen-share budget under the participant's screen ceilings (numbers
  // or null).
  function capScreenBudget({ bitrate, fps }, caps = {}) {
    return {
      bitrate: caps.bitrate > 0 ? Math.min(bitrate, caps.bitrate) : bitrate,
      fps: caps.fps > 0 ? Math.min(fps, caps.fps) : fps
    };
  }

  // A camera layer no higher than the participant's incoming cap.
  function clampCameraLayer(layer, cap) {
    if (!(layer in cameraLayerRank)) return layer;
    if (!(cap in cameraLayerRank)) return layer;
    return cameraLayerRank[layer] > cameraLayerRank[cap] ? cap : layer;
  }

  // A data rate as people read it here, in bytes per second: "81 kB/s",
  // "1.5 MB/s". The values themselves stay in bits per second, as WebRTC
  // and the server's settings have them; only the text is converted. Under
  // 10 kB/s one decimal is kept, so small audio budgets stay distinct.
  function formatBitrate(bitsPerSecond) {
    const kilobytes = bitsPerSecond / 8000;
    if (kilobytes >= 1000) return `${Number((kilobytes / 1000).toFixed(1))} MB/s`;
    return `${Number(kilobytes.toFixed(kilobytes < 10 ? 1 : 0))} kB/s`;
  }

  // What the Bandwidth rows show while upload quality is Automatic. The
  // ladder, not the rows' own stored choices, decides what is sent then, so
  // each row names Automatic and the value in force right now. applied is
  // null under any other upload quality, and every label is then empty: the
  // rows show their own choice. A camera that is off keeps its row at "Off".
  function automaticRowLabels(applied) {
    const labels = { header: "", profile: "", cameraQuality: "", videoFps: "", videoBitrate: "" };
    if (!applied) return labels;
    const prefix = "Automatic · ";
    if (applied.profileLabel) labels.profile = prefix + applied.profileLabel;
    const size = applied.width > 0 && applied.height > 0 ? `${Math.round(applied.width)}×${Math.round(applied.height)}` : "";
    if (!applied.cameraOff && size) labels.cameraQuality = prefix + size;
    // The group's header names the step alone; the rows carry the rest.
    labels.header = labels.profile;
    if (applied.fps > 0) labels.videoFps = `${prefix}${Math.round(applied.fps)} FPS`;
    if (applied.bitrate > 0) labels.videoBitrate = prefix + formatBitrate(applied.bitrate);
    return labels;
  }

  // The camera resolution a fixed quality is sent at: the smallest preset
  // tall enough for the profile, so the camera captures no more than is
  // sent, and never above maxHeight (the server's limit). presets maps a
  // name to {height}; the result is a name, or "" when none fits.
  function cameraQualityForHeight(presets, height, maxHeight = Infinity) {
    const allowed = Object.entries(presets || {})
      .filter(([, preset]) => preset.height <= maxHeight)
      .sort((a, b) => a[1].height - b[1].height);
    if (allowed.length === 0) return "";
    const tallEnough = allowed.find(([, preset]) => preset.height >= height);
    return (tallEnough || allowed[allowed.length - 1])[0];
  }

  // What an upload quality costs at most, video and audio together. Automatic
  // and Custom adapt below the figure; the others send up to it.
  function uploadEstimateLabel(bitsPerSecond, adaptive) {
    if (!(bitsPerSecond > 0)) return "";
    return `${adaptive ? "adapts, up to" : "up to"} ${formatBitrate(bitsPerSecond)}`;
  }

  // How much less data a codec needs than H.264 for the same picture, in
  // percent. These are rule-of-thumb figures from published codec
  // comparisons, not measurements of this app, and a real-time encoder
  // reaches less of the gain; the text says "about" for that reason. The
  // upload budget does not change with the codec: a better codec gives a
  // better picture inside the same budget.
  const codecDataSaving = Object.freeze({ av1: 40, vp9: 30, vp8: 0, h264: 0 });

  function codecEfficiencyLabel(codec) {
    const key = String(codec || "").toLowerCase();
    if (!Object.prototype.hasOwnProperty.call(codecDataSaving, key)) return "";
    if (key === "h264") return "the baseline the others are compared with";
    const saving = codecDataSaving[key];
    return saving > 0 ? `about ${saving}% less data than H.264 for the same picture` : "about the same data as H.264";
  }

  // Screen share and audio keep an Automatic of their own. A row left on it
  // names Automatic and what that comes to now. A value that is not
  // Automatic is passed as null and leaves the row showing its own choice.
  function automaticChoiceLabels({ screenFps = null, screenBitrate = null, audioBitrate = null } = {}) {
    const prefix = "Automatic · ";
    return {
      screenFps: screenFps > 0 ? `${prefix}${Math.round(screenFps)} FPS` : "",
      screenBitrate: screenBitrate > 0 ? prefix + formatBitrate(screenBitrate) : "",
      audio: audioBitrate > 0 ? prefix + formatBitrate(audioBitrate) : ""
    };
  }

  // What a row shows when the server's limits rule out the choice kept in it:
  // the choice and what is sent instead ("Ultra → High (server limit)"). The
  // choice's own "(server limit)" mark is dropped; "" without both parts.
  function serverLimitedLabel(chosen, inForce) {
    const choice = typeof chosen === "string" ? chosen.replace(/ \(server limit\)$/, "").trim() : "";
    const sent = typeof inForce === "string" ? inForce.trim() : "";
    return choice && sent ? `${choice} → ${sent} (server limit)` : "";
  }

  const utilities = Object.freeze({
    automaticChoiceLabels,
    automaticRowLabels,
    cameraQualityForHeight,
    codecEfficiencyLabel,
    formatDataRate: formatBitrate,
    uploadEstimateLabel,
    capOptions,
    normalizeCap,
    capNumber,
    optionAllowed,
    serverLimitedLabel,
    nearestCapOption,
    customTopLevel,
    customLadder,
    capScreenBudget,
    clampCameraLayer
  });
  root.SlowMeetVideoQuality = utilities;
  if (typeof module !== "undefined" && module.exports) module.exports = utilities;
})(globalThis);
