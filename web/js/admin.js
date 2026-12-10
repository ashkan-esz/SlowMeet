const form = document.querySelector("#admin-form");
const password = document.querySelector("#password");
const status = document.querySelector("#status");
const save = document.querySelector("#save");
const refresh = document.querySelector("#refresh");
const serviceLabel = document.querySelector("#service-label");
const serviceDetail = document.querySelector("#service-detail");
const signalRail = document.querySelector(".signal-rail");
const healthCheck = document.querySelector("#health-check");
const healthLabel = document.querySelector("#health-label");
const healthDetail = document.querySelector("#health-detail");
const readyCheck = document.querySelector("#ready-check");
const readyLabel = document.querySelector("#ready-label");
const readyDetail = document.querySelector("#ready-detail");
const updatedAt = document.querySelector("#updated-at");
const policySummary = document.querySelector("#policy-summary");
const recentEvents = document.querySelector("#recent-events");
const validationSummary = document.querySelector("#validation-summary");
const networkSampleAge = document.querySelector("#network-sample-age");
const networkCard = document.querySelector("#network");
const networkHealthStatus = document.querySelector("#network-health-status");
const diagnosticsPreview = document.querySelector("#diagnostics-preview");
const adminNavLinks = [...document.querySelectorAll(".admin-nav .nav-link")];
const fields = {
  max_participants: document.querySelector("#participants"),
  default_video_quality: document.querySelector("#video-quality"),
  max_video_quality: document.querySelector("#max-video-quality"),
  default_video_codec: document.querySelector("#default-video-codec"),
  max_video_bitrate: document.querySelector("#video-bitrate"),
  max_video_fps: document.querySelector("#video-fps"),
  max_audio_bitrate: document.querySelector("#audio-bitrate"),
  default_video_fps: document.querySelector("#default-video-fps"),
  default_audio_bitrate: document.querySelector("#default-audio-bitrate"),
  max_camera_quality: document.querySelector("#max-camera-quality"),
  default_camera_quality: document.querySelector("#default-camera-quality"),
  default_video_bitrate: document.querySelector("#default-video-bitrate"),
  max_screen_fps: document.querySelector("#max-screen-fps"),
  default_screen_fps: document.querySelector("#default-screen-fps"),
  max_screen_bitrate: document.querySelector("#max-screen-bitrate"),
  default_screen_bitrate: document.querySelector("#default-screen-bitrate"),
  screen_share_enabled: document.querySelector("#screen-share"),
  retain_chat_history: document.querySelector("#retain-chat-history")
};
const videoCodecFields = {
  av1: document.querySelector("#codec-av1"),
  vp9: document.querySelector("#codec-vp9"),
  vp8: document.querySelector("#codec-vp8"),
  h264: document.querySelector("#codec-h264")
};
const connectionMethodFields = {
  direct: document.querySelector("#connection-direct"),
  "turn-udp": document.querySelector("#connection-turn-udp"),
  "turn-tcp": document.querySelector("#connection-turn-tcp"),
  "turn-tls": document.querySelector("#connection-turn-tls"),
  "turn-tcp-rotate": document.querySelector("#connection-turn-tcp-rotate"),
  "turn-tls-rotate": document.querySelector("#connection-turn-tls-rotate")
};

const metricFields = {
  active: document.querySelector("#active-participants"),
  capacity: document.querySelector("#capacity-detail"),
  capacityMeter: document.querySelector("#capacity-meter"),
  peers: document.querySelector("#peer-connections"),
  reconnects: document.querySelector("#reconnect-count"),
  averageRtt: document.querySelector("#average-rtt"),
  latestRtt: document.querySelector("#latest-rtt"),
  latestPacketLoss: document.querySelector("#latest-packet-loss"),
  packetLoss: document.querySelector("#packet-loss"),
  jitter: document.querySelector("#jitter"),
  video: document.querySelector("#video-kbps"),
  audio: document.querySelector("#audio-kbps"),
  samples: document.querySelector("#network-samples"),
  failures: document.querySelector("#connection-failures"),
  network: document.querySelector("#network-detail")
};
let latestMetrics = {};
let latestMetricsAt = null;
let latestSampleAt = null;
let settingsValues = {};
let metricsStale = false;
let serviceAvailability = "checking";
let refreshTimer;
let refreshInFlight;
let settingsRequest;
let publicPolicyRequest;
// Snapshot of the form as last loaded or saved; differs from the form only by unsaved edits.
let formBaseline = null;
// Bumped when a save starts or succeeds so a settings GET that began earlier cannot overwrite it.
let settingsGeneration = 0;

if ("scrollRestoration" in history) history.scrollRestoration = "manual";

const adminNav = document.querySelector(".admin-nav");
const sideStack = document.querySelector(".admin-side-stack");
const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
let activeNavHash = null;
let navPinnedByUser = false;

function setActiveNav(hash) {
  adminNavLinks.forEach((link) => {
    const active = link.getAttribute("href") === hash;
    link.classList.toggle("nav-link--active", active);
    if (active) link.setAttribute("aria-current", "location");
    else link.removeAttribute("aria-current");
    // In the horizontal tab strip, keep the active tab in view without
    // scrolling the page itself.
    if (active && hash !== activeNavHash && adminNav && adminNav.scrollWidth > adminNav.clientWidth) {
      adminNav.scrollTo({left: Math.max(0, link.offsetLeft - 16), behavior: reducedMotion.matches ? "auto" : "smooth"});
    }
  });
  activeNavHash = hash;
}

function updateActiveNav() {
  // A section the user picked stays highlighted until they scroll themselves,
  // even when a taller neighbour shares the same part of the screen.
  navPinnedByUser = Boolean(location.hash);
  setActiveNav(location.hash || "#overview");
}

// Follow the reader while they scroll: the highlighted section is the lowest
// one whose top has passed the upper third of the viewport. Cards in the sticky
// status column never scroll past that line, so they only highlight when picked.
function observeSections() {
  const sections = adminNavLinks
    .map((link) => document.querySelector(link.getAttribute("href")))
    .filter(Boolean);
  let frame = 0;
  const update = () => {
    frame = 0;
    if (navPinnedByUser) return;
    const sideIsSticky = sideStack && getComputedStyle(sideStack).position === "sticky";
    const candidates = sections.filter((section) => !(sideIsSticky && sideStack.contains(section)));
    if (!candidates.length) return;
    const atBottom = window.scrollY + window.innerHeight >= document.documentElement.scrollHeight - 2;
    const line = window.innerHeight * 0.35;
    let current = candidates[0];
    let currentTop = -Infinity;
    candidates.forEach((section) => {
      const top = section.getBoundingClientRect().top;
      if (atBottom ? top > currentTop : top <= line && top > currentTop) {
        current = section;
        currentTop = top;
      }
    });
    setActiveNav(`#${current.id}`);
  };
  window.addEventListener("scroll", () => {
    if (!frame) frame = requestAnimationFrame(update);
  }, {passive: true});
  const release = () => { navPinnedByUser = false; };
  ["wheel", "touchstart"].forEach((type) => window.addEventListener(type, release, {passive: true}));
  window.addEventListener("keydown", (event) => {
    if (["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "].includes(event.key)) release();
  });
}

// The status column sticks beside the long settings card. When it is taller
// than the viewport, stick it by its bottom edge instead so every card in it
// can still be reached while scrolling.
function fitStickySide() {
  if (!sideStack) return;
  const fit = () => {
    const topOffset = adminNav && getComputedStyle(adminNav).flexDirection === "row"
      ? adminNav.getBoundingClientRect().height + 16
      : 16;
    const top = Math.min(topOffset, window.innerHeight - sideStack.offsetHeight - 16);
    sideStack.style.setProperty("--side-sticky-top", `${Math.round(top)}px`);
  };
  fit();
  window.addEventListener("resize", fit);
  if ("ResizeObserver" in window) new ResizeObserver(fit).observe(sideStack);
}

function setFormStatus(message, level) {
  status.textContent = message;
  if (level) status.dataset.level = level;
  else delete status.dataset.level;
}

function setSaveState(label, level) {
  const saveState = document.querySelector("#save-state");
  saveState.textContent = label;
  if (level) saveState.dataset.level = level;
  else delete saveState.dataset.level;
}

// Placeholder values ("No sample", "No data") are styled quieter than real readings.
function markEmptyValues(elements) {
  elements.forEach((element) => {
    element.dataset.empty = String(/^No (sample|data)$/.test(element.textContent));
  });
}

function activityLevel(label) {
  if (/unavailable|rejected|failed|error|offline|critical/i.test(label)) return "danger";
  if (/watch|stale|retry|degrad|reconnect|not ready/i.test(label)) return "warning";
  return "success";
}

function recordEvent(label, level = activityLevel(label)) {
  if (!recentEvents) return;
  recentEvents.querySelector(".empty-event")?.remove();
  const item = document.createElement("li");
  item.className = `activity-event activity-event--${level}`;
  item.dataset.level = level;
  const content = document.createElement("span");
  content.className = "activity-event__content";
  const indicator = document.createElement("span");
  indicator.className = "activity-event__indicator";
  indicator.setAttribute("aria-hidden", "true");
  const levelLabel = document.createElement("span");
  levelLabel.className = "sr-only";
  levelLabel.textContent = level === "danger" ? "Error: " : level === "warning" ? "Warning: " : "Success: ";
  const eventLabel = document.createElement("strong");
  const timestamp = document.createElement("time");
  const now = new Date();
  eventLabel.textContent = label;
  timestamp.dateTime = now.toISOString();
  timestamp.textContent = now.toLocaleTimeString([], {hour: "2-digit", minute: "2-digit"});
  content.append(indicator, levelLabel, eventLabel);
  item.append(content, timestamp);
  recentEvents.prepend(item);
  while (recentEvents.children.length > 4) recentEvents.lastElementChild.remove();
}

function renderPolicySummary(values) {
  if (!policySummary) return;
  const summaryValues = policySummary.querySelectorAll("dd");
  if (summaryValues.length < 3) return;
  if (!values.default_video_quality && !values.max_video_quality) {
    summaryValues.forEach((value, index) => { value.textContent = index === 0 ? "Unlock with the admin password" : "Locked"; });
    return;
  }
  const videoQuality = values.default_video_quality || "Unknown";
  const maxVideoQuality = values.max_video_quality || "Unknown";
  const videoBitrate = formatBitrate(values.max_video_bitrate);
  const audioBitrate = formatBitrate(values.max_audio_bitrate);
  const qualityLabel = (value) => value.charAt(0).toUpperCase() + value.slice(1);
  const codecLabels = { av1: "AV1", vp9: "VP9", vp8: "VP8", h264: "H.264" };
  const codecLabel = (codec) => codecLabels[codec] || codec;
  const codecSummary = values.default_video_codec && Array.isArray(values.video_codecs)
    ? ` · ${codecLabel(values.default_video_codec)} default (${values.video_codecs.map(codecLabel).join(", ")})`
    : "";
  const fpsLabel = Number.isFinite(values.max_video_fps) ? `${values.max_video_fps} fps · ` : "";
  summaryValues[0].textContent = `${qualityLabel(videoQuality)} default · ${qualityLabel(maxVideoQuality)} max · ${fpsLabel}${videoBitrate}${codecSummary}`;
  summaryValues[1].textContent = `${audioBitrate} max`;
  const screenShareLabel = values.screen_share_enabled == null
    ? "Screen sharing unknown"
    : values.screen_share_enabled ? "Screen sharing allowed" : "Screen sharing disabled";
  const retentionLabel = values.retain_chat_history ? "chat history retained" : "chat history not retained";
  summaryValues[2].textContent = `${screenShareLabel} · ${retentionLabel}`;
}

// The last settled service state that was written to the activity log. Compared
// against settled states only, so the transient "Checking service" text between
// refreshes does not make an unchanged state look new.
let lastRecordedServiceState = "";

function setServiceState(level, label, detail, record = true) {
  signalRail.className = `signal-rail ${level}`;
  // The transient checking state only restyles the rail. Its text stays out of the
  // aria-live labels, or screen readers would hear "Checking service" on every refresh.
  if (label === "Checking service") return;
  serviceLabel.textContent = label;
  serviceDetail.textContent = detail;
  if (!record) return;
  const settledState = `${level}\u0000${label}\u0000${detail}`;
  if (settledState === lastRecordedServiceState) return;
  lastRecordedServiceState = settledState;
  recordEvent(label, level);
}

function setServiceCheck(element, labelElement, detailElement, level, label, detail) {
  if (!element || !labelElement || !detailElement) return;
  element.dataset.level = level;
  labelElement.textContent = label;
  detailElement.textContent = detail;
}

function setChecksChecking() {
  setServiceCheck(healthCheck, healthLabel, healthDetail, "checking", "Health check", "Checking");
  setServiceCheck(readyCheck, readyLabel, readyDetail, "checking", "Meeting path", "Checking");
}

function renderServiceChecks(health, ready) {
  const healthOK = health.ok;
  const readyOK = ready.ok;
  setServiceCheck(healthCheck, healthLabel, healthDetail, healthOK ? "success" : "danger",
    healthOK ? "Health check" : "Health unavailable",
    healthOK ? "Responding" : health.detail);
  setServiceCheck(readyCheck, readyLabel, readyDetail, readyOK ? "success" : "danger",
    readyOK ? "Meeting path" : "Meeting path unavailable",
    readyOK ? "Ready" : ready.detail);
  serviceAvailability = !healthOK ? "unavailable" : !readyOK ? "degraded" : "available";
  const level = !healthOK ? "danger" : !readyOK ? "warning" : "success";
  const label = !healthOK ? "Service unavailable" : !readyOK ? "Service degraded" : "Service ready";
  const detail = !healthOK ? health.detail : !readyOK ? ready.detail : "Meeting path is available";
  setServiceState(level, label, detail);
}

function formatMetric(value, suffix = "") {
  return Number.isFinite(value) && value >= 0 ? `${value}${suffix}` : "No sample";
}

// The server reports the latest media rates in kilobits per second.
function formatRateMetric(kilobits) {
  return Number.isFinite(kilobits) && kilobits >= 0 ? formatBitrate(kilobits * 1000) : "No sample";
}

function formatCount(value, suffix = "") {
  return Number.isFinite(value) && value >= 0 ? `${value.toLocaleString()}${suffix}` : "No data";
}

function loadPublicPolicy() {
  if (publicPolicyRequest) return publicPolicyRequest;
  publicPolicyRequest = (async () => {
    try {
      const response = await fetch("/config", {cache: "no-store"});
      if (!response.ok) return false;
      const values = await response.json();
      settingsValues = {...values, ...settingsValues};
      applyLoadedSettings(settingsValues);
      renderPolicySummary(settingsValues);
      return true;
    } catch (_) {
      return false;
    }
  })().finally(() => {
    publicPolicyRequest = undefined;
  });
  return publicPolicyRequest;
}

// The rate fields hold kB/s; bitrateFromField turns them into the bits per
// second the server expects.
function collectSettings() {
  return {
    max_participants: Number(fields.max_participants.value),
    default_video_quality: fields.default_video_quality.value,
    max_video_quality: fields.max_video_quality.value,
    default_video_codec: fields.default_video_codec.value,
    video_codecs: Object.entries(videoCodecFields)
      .filter(([, field]) => field.checked).map(([codec]) => codec),
    max_video_bitrate: bitrateFromField(fields.max_video_bitrate.value, settingsValues.max_video_bitrate),
    max_video_fps: Number(fields.max_video_fps.value),
    max_audio_bitrate: bitrateFromField(fields.max_audio_bitrate.value, settingsValues.max_audio_bitrate),
    default_video_fps: Number(fields.default_video_fps.value),
    default_audio_bitrate: bitrateFromField(fields.default_audio_bitrate.value, settingsValues.default_audio_bitrate),
    max_camera_quality: fields.max_camera_quality.value,
    default_camera_quality: fields.default_camera_quality.value,
    // An empty or zero default means Automatic, which the server stores as 0.
    default_video_bitrate: bitrateFromField(fields.default_video_bitrate.value, settingsValues.default_video_bitrate),
    max_screen_fps: Number(fields.max_screen_fps.value),
    default_screen_fps: Number(fields.default_screen_fps.value),
    max_screen_bitrate: bitrateFromField(fields.max_screen_bitrate.value, settingsValues.max_screen_bitrate),
    default_screen_bitrate: bitrateFromField(fields.default_screen_bitrate.value, settingsValues.default_screen_bitrate),
    screen_share_enabled: fields.screen_share_enabled.checked,
    retain_chat_history: fields.retain_chat_history.checked,
    enabled_connection_methods: Object.entries(connectionMethodFields)
      .filter(([, field]) => field.checked)
      .map(([method]) => method)
  };
}

function captureFormBaseline() {
  formBaseline = JSON.stringify(collectSettings());
}

// A missing baseline counts as dirty so server values can never replace input we have not snapshotted.
function hasUnsavedEdits() {
  return formBaseline === null || JSON.stringify(collectSettings()) !== formBaseline;
}

// Server values replace the form only when the admin has no unsaved edits to lose.
function applyLoadedSettings(values) {
  if (hasUnsavedEdits()) return false;
  applySettingsToForm(values);
  captureFormBaseline();
  return true;
}

function applySettingsToForm(values) {
  if (values.max_participants != null) fields.max_participants.value = values.max_participants;
  if (values.default_video_quality) fields.default_video_quality.value = values.default_video_quality;
  if (values.max_video_quality) fields.max_video_quality.value = values.max_video_quality;
  if (values.default_video_codec) fields.default_video_codec.value = values.default_video_codec;
  if (Array.isArray(values.video_codecs)) {
    Object.entries(videoCodecFields).forEach(([codec, field]) => {
      field.checked = codec === "vp8" || values.video_codecs.includes(codec);
    });
  }
  if (values.max_video_bitrate != null) fields.max_video_bitrate.value = displayByteRate(values.max_video_bitrate);
  if (values.max_video_fps != null) fields.max_video_fps.value = values.max_video_fps;
  if (values.max_audio_bitrate != null) fields.max_audio_bitrate.value = displayByteRate(values.max_audio_bitrate);
  if (values.default_video_fps != null) fields.default_video_fps.value = values.default_video_fps;
  if (values.default_audio_bitrate != null) fields.default_audio_bitrate.value = displayByteRate(values.default_audio_bitrate);
  if (values.max_camera_quality) fields.max_camera_quality.value = values.max_camera_quality;
  if (values.default_camera_quality) fields.default_camera_quality.value = values.default_camera_quality;
  if (values.default_video_bitrate != null) fields.default_video_bitrate.value = displayByteRate(values.default_video_bitrate);
  if (values.max_screen_fps != null) fields.max_screen_fps.value = values.max_screen_fps;
  if (values.default_screen_fps != null) fields.default_screen_fps.value = values.default_screen_fps;
  if (values.max_screen_bitrate != null) fields.max_screen_bitrate.value = displayByteRate(values.max_screen_bitrate);
  if (values.default_screen_bitrate != null) fields.default_screen_bitrate.value = displayByteRate(values.default_screen_bitrate);
  if (values.screen_share_enabled != null) fields.screen_share_enabled.checked = values.screen_share_enabled;
  if (values.retain_chat_history != null) fields.retain_chat_history.checked = values.retain_chat_history;
  if (Array.isArray(values.enabled_connection_methods)) {
    Object.entries(connectionMethodFields).forEach(([method, field]) => {
      field.checked = values.enabled_connection_methods.includes(method);
    });
  }
  syncDefaultCodecOptions();
}

// The default codec has to be one of the allowed codecs, so the select offers
// only those. When the chosen default is switched off it moves to the newest
// codec still allowed, which is what the server uses for an unset default.
function syncDefaultCodecOptions() {
  const options = [...fields.default_video_codec.options];
  options.forEach((option) => {
    option.disabled = !videoCodecFields[option.value]?.checked;
  });
  const selected = options.find((option) => option.value === fields.default_video_codec.value);
  if (selected && !selected.disabled) return;
  const newestAllowed = options.find((option) => !option.disabled);
  if (newestAllowed) fields.default_video_codec.value = newestAllowed.value;
}

function renderValidation(errors) {
  Object.entries(fields).forEach(([name, field]) => {
    if (!field) return;
    const invalid = Boolean(errors[name]);
    field.setAttribute("aria-invalid", String(invalid));
    field.setCustomValidity(errors[name] || "");
  });
  const messages = Object.values(errors);
  if (!validationSummary) return messages.length;
  validationSummary.hidden = messages.length === 0;
  validationSummary.textContent = messages.length ? messages.join(" ") : "";
  return messages.length;
}

function renderMetrics(values) {
  latestMetrics = values;
  latestMetricsAt = new Date();
  latestSampleAt = Number.isFinite(values.last_network_sample_timestamp_seconds) &&
    values.last_network_sample_timestamp_seconds > 0
    ? new Date(values.last_network_sample_timestamp_seconds * 1000)
    : null;
  const active = values.active_participants;
  const max = values.max_participants;
  metricFields.active.textContent = formatCount(active);
  const capacity = capacityState(active, max);
  metricFields.capacity.textContent = capacity.label;
  metricFields.capacityMeter.value = capacity.fraction;
  metricFields.capacityMeter.setAttribute("aria-label", capacity.ariaLabel);
  metricFields.peers.textContent = formatCount(values.peer_connections);
  metricFields.reconnects.textContent = formatCount(values.reconnects_total, " reconnects");
  const hasSamples = values.network_samples_total > 0;
  const packetLoss = hasSamples && Number.isFinite(values.last_packet_loss_percent)
    ? `${values.last_packet_loss_percent.toFixed(1)}%` : "No sample";
  metricFields.averageRtt.textContent = hasSamples ? formatMetric(values.average_rtt_ms, " ms") : "No sample";
  metricFields.latestRtt.textContent = hasSamples ? formatMetric(values.last_rtt_ms, " ms") : "No sample";
  metricFields.latestPacketLoss.textContent = packetLoss;
  metricFields.packetLoss.textContent = packetLoss;
  metricFields.jitter.textContent = hasSamples ? formatMetric(values.last_jitter_ms, " ms") : "No sample";
  metricFields.video.textContent = hasSamples ? formatRateMetric(values.last_video_kbps) : "No sample";
  metricFields.audio.textContent = hasSamples ? formatRateMetric(values.last_audio_kbps) : "No sample";
  metricFields.samples.textContent = formatCount(values.network_samples_total);
  metricFields.failures.textContent = formatCount(values.connection_failures_total);
  markEmptyValues([metricFields.active, metricFields.peers, metricFields.averageRtt, metricFields.latestRtt,
    metricFields.latestPacketLoss, metricFields.packetLoss, metricFields.jitter, metricFields.video,
    metricFields.audio, metricFields.samples, metricFields.failures]);
  networkCard?.toggleAttribute("data-empty", !hasSamples);
  const networkHealth = classifyNetworkHealth(values);
  const sampleAgeSeconds = latestSampleAt
    ? Math.max(0, Math.floor((latestMetricsAt.getTime() - latestSampleAt.getTime()) / 1000))
    : null;
  if (networkSampleAge) {
    networkSampleAge.classList.toggle("is-stale", sampleAgeSeconds != null && sampleAgeSeconds >= 60);
    networkSampleAge.textContent = latestSampleAt
      ? `Last sample: ${formatSampleAge(latestSampleAt, latestMetricsAt)}`
      : hasSamples ? "Sample time unavailable" : "No network sample collected.";
  }
  if (networkHealthStatus) {
    networkHealthStatus.textContent = networkHealth.label;
    networkHealthStatus.dataset.level = networkHealth.level;
  }
  metricFields.network.textContent = !hasSamples
    ? "Awaiting network sample"
    : networkHealth.detail;
  renderNetworkRail(values);
}

// The service rail reports network quality once health checks have settled.
// /health and /ready and /metrics run concurrently, so either side may arrive first.
function renderNetworkRail(values) {
  if (serviceAvailability !== "available") return;
  const networkHealth = classifyNetworkHealth(values);
  const degraded = networkHealth.level === "warning" || networkHealth.level === "danger";
  setServiceState(degraded ? "warning" : "success", degraded ? "Network watch" : "Service ready",
    degraded ? networkHealth.detail : "Meeting path is available");
}

async function refreshHealth() {
  const check = async (path) => {
    try {
      const response = await fetch(path, {cache: "no-store"});
      return {
        ok: response.ok,
        detail: response.ok ? "Responding" : `HTTP ${response.status}`
      };
    } catch (_) {
      return {ok: false, detail: "Request failed"};
    }
  };
  const [health, ready] = await Promise.all([check("/health"), check("/ready")]);
  renderServiceChecks(health, ready);
  if (!health.ok || !ready.ok) throw new Error("Service is not ready");
}

async function refreshMetrics() {
  const response = await fetch("/metrics", {cache: "no-store"});
  if (!response.ok) throw new Error(`Metrics unavailable (${response.status})`);
  renderMetrics(parseMetrics(await response.text()));
  updatedAt.textContent = `Updated ${latestMetricsAt.toLocaleTimeString()}`;
}

async function refreshStatus() {
  if (refreshInFlight) return refreshInFlight;
  refresh.disabled = true;
  refresh.textContent = "Refreshing…";
  serviceAvailability = "checking";
  setChecksChecking();
  setServiceState("checking", "Checking service", "Refreshing health and readiness", false);
  refreshInFlight = (async () => {
    const [healthResult, metricsResult] = await Promise.allSettled([refreshHealth(), refreshMetrics()]);
    if (metricsResult.status === "fulfilled") renderNetworkRail(latestMetrics);
    if (healthResult.status === "rejected") {
      if (serviceAvailability === "checking") {
        serviceAvailability = "unavailable";
        setServiceState("danger", "Service unavailable", healthResult.reason.message);
      }
    }
    if (metricsResult.status === "rejected") {
      updatedAt.textContent = latestMetricsAt ?
        `Stale · last updated ${latestMetricsAt.toLocaleTimeString()}` : "Metrics unavailable";
      metricFields.network.textContent = "Metrics unavailable; retry refresh";
      if (networkSampleAge) {
        networkSampleAge.classList.add("is-stale");
        networkSampleAge.textContent = latestMetricsAt
          ? `Showing last known values from ${latestMetricsAt.toLocaleTimeString()}`
          : "No network sample available; retry refresh.";
      }
      if (!metricsStale) recordEvent("Metrics unavailable; showing last known values");
      metricsStale = true;
    } else if (metricsStale) {
      recordEvent("Metrics recovered");
      metricsStale = false;
    }
  })().finally(() => {
    refresh.disabled = false;
    refresh.textContent = "Refresh status";
    refreshInFlight = undefined;
    scheduleRefresh();
  });
  return refreshInFlight;
}

function scheduleRefresh() {
  clearTimeout(refreshTimer);
  if (document.hidden) return;
  refreshTimer = setTimeout(() => refreshStatus(), 10000);
}

function loadSettings({silent = false} = {}) {
  if (!password.value) return Promise.resolve(false);
  if (settingsRequest) return settingsRequest;
  const generation = settingsGeneration;
  settingsRequest = (async () => {
    try {
      const response = await fetch("/admin/config", {
        cache: "no-store",
        headers: {"X-Admin-Password": password.value}
      });
      if (response.status === 401) {
        renderPolicySummary(settingsValues);
        setSaveState("Protected");
        password.value = "";
        if (!silent) setFormStatus("Admin password rejected.", "danger");
        return false;
      }
      if (!response.ok) {
        if (!silent) setFormStatus(`Could not load settings (${response.status}).`, "danger");
        return false;
      }
      const values = await response.json();
      // A save started after this request was sent; its response is the newer state.
      if (generation !== settingsGeneration) return false;
      settingsValues = {...settingsValues, ...values};
      const applied = applyLoadedSettings(values);
      renderValidation({});
      renderPolicySummary(values);
      if (!silent) setFormStatus(applied ? "Loaded." : "Loaded. Unsaved edits were kept.");
      setSaveState("Authenticated", "info");
      recordEvent("Settings loaded");
      return true;
    } catch (_) {
      if (!silent) setFormStatus("Could not reach the service. Settings were not loaded.", "danger");
      return false;
    }
  })().finally(() => {
    settingsRequest = undefined;
  });
  return settingsRequest;
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const body = collectSettings();
  const errors = validateSettings(body, settingsValues);
  if (renderValidation(errors)) {
    setFormStatus("Review the highlighted settings before saving.", "danger");
    return;
  }
  settingsGeneration += 1;
  save.disabled = true;
  setFormStatus("Saving…");
  save.textContent = "Saving settings…";
  try {
    const response = await fetch("/admin/config", {
      method: "POST",
      headers: {"Content-Type": "application/json", "X-Admin-Password": password.value},
      body: JSON.stringify(body)
    });
    if (response.status === 401) {
      setFormStatus("Admin password rejected.", "danger");
      password.value = "";
      setSaveState("Protected");
    } else if (response.status === 400) {
      setFormStatus(`Settings rejected: ${await response.text()}`, "danger");
      recordEvent("Settings rejected", "danger");
    } else if (!response.ok) {
      setFormStatus(`Could not save settings (${response.status}).`, "danger");
    } else {
      const confirmed = await response.json();
      settingsValues = {...settingsValues, ...confirmed};
      settingsGeneration += 1;
      applySettingsToForm(confirmed);
      captureFormBaseline();
      renderValidation({});
      renderPolicySummary(settingsValues);
      if (confirmed.persisted === false) {
        setFormStatus("Saved for this run only: the server could not write its config file, so these changes are lost on restart.", "warning");
        setSaveState("Not persisted", "warning");
        recordEvent("Settings saved for this run only", "warning");
      } else {
        setFormStatus("Settings saved. Changes are live.", "success");
        setSaveState("Saved", "success");
        recordEvent("Settings saved");
      }
      await refreshStatus();
    }
  } catch (_) {
    setFormStatus("Could not reach the service. Settings were not changed.", "danger");
  } finally {
    save.disabled = false;
    save.textContent = "Save settings";
  }
});

password.addEventListener("change", loadSettings);
password.addEventListener("blur", loadSettings);
Object.values(fields).forEach((field) => field?.addEventListener("input", () => {
  if (validationSummary && !validationSummary.hidden) renderValidation({});
}));
Object.values(videoCodecFields).forEach((field) => field?.addEventListener("change", syncDefaultCodecOptions));
refresh.addEventListener("click", refreshStatus);
document.querySelector("#copy-diagnostics").addEventListener("click", async () => {
  const report = buildDiagnostics({
    capturedAt: latestMetricsAt ? latestMetricsAt.toISOString() : null,
    metrics: latestMetrics,
    settings: settingsValues
  });
  if (diagnosticsPreview) {
    diagnosticsPreview.hidden = false;
    diagnosticsPreview.textContent = report;
  }
  try {
    await navigator.clipboard.writeText(report);
    document.querySelector("#diagnostics-status").textContent = "Diagnostics copied.";
  } catch (_) {
    document.querySelector("#diagnostics-status").textContent =
      "Clipboard unavailable; select the redacted snapshot below and copy it manually.";
  }
});
document.addEventListener("visibilitychange", () => {
  if (document.hidden) {
    clearTimeout(refreshTimer);
    return;
  }
  refreshStatus();
});
window.addEventListener("hashchange", updateActiveNav);
adminNavLinks.forEach((link) => link.addEventListener("click", () => {
  navPinnedByUser = true;
  setActiveNav(link.getAttribute("href"));
}));
updateActiveNav();
observeSections();
fitStickySide();
if (!location.hash || location.hash === "#overview") {
  window.scrollTo(0, 0);
}
// Snapshot the form before any async load can run, so early edits are seen as unsaved.
captureFormBaseline();
loadPublicPolicy();
refreshStatus();
