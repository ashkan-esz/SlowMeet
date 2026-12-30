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
// Snapshot of the form as last loaded or saved; differs from the form only by unsaved edits.
let formBaseline = null;
// Bumped when a save starts or succeeds so a settings GET that began earlier cannot overwrite it.
let settingsGeneration = 0;
// The first status load shows the "checking" state; later timer refreshes are quiet.
let hasRefreshed = false;
// Nothing but the sign-in form shows, and no status is fetched, until the admin
// config has loaded with the password.
let adminSettingsLoaded = false;

if ("scrollRestoration" in history) history.scrollRestoration = "manual";

const adminViews = [...document.querySelectorAll(".admin-view")];
const settingsTabs = [...document.querySelectorAll(".settings-tab")];
const settingsPanels = settingsTabs.map((tab) => document.getElementById(tab.getAttribute("aria-controls")));
const dirtyState = document.querySelector("#dirty-state");
const formActions = document.querySelector(".form-actions");
const settingsFields = document.querySelector("#settings-fields");
const loginView = document.querySelector("#admin-login");
const loginForm = document.querySelector("#login-form");
const passwordToggle = document.querySelector("#password-toggle");
const adminApp = document.querySelector("#admin-app");
const unlockStatus = document.querySelector("#unlock-status");
const settingsNavLink = adminNavLinks.find((link) => link.getAttribute("href") === "#settings");
const topBar = document.querySelector(".admin-topbar");
const baseTitle = document.title;
const clockFormat = {hour: "2-digit", minute: "2-digit", second: "2-digit"};
// Cards inside a view keep their old anchors: they open the view that holds them.
const viewAliases = {"#network": "#overview", "#activity": "#overview"};

function formatClock(date) {
  return date.toLocaleTimeString([], clockFormat);
}

// The element a hash names, or null. A hash that is not a plain id must not
// stop the page from loading.
function elementForHash(hash) {
  try {
    return document.getElementById(decodeURIComponent(hash.slice(1)));
  } catch (_) {
    return null;
  }
}

// Each nav link opens one view; the others are hidden, so no view is a long scroll.
// A hash naming an element inside a view (a card, a field) opens that view.
function showView(hash) {
  const target = elementForHash(viewAliases[hash] || hash);
  const view = adminViews.find((item) => item === target || item.contains(target)) || adminViews[0];
  adminViews.forEach((item) => { item.hidden = item !== view; });
  const heading = view.querySelector("h1");
  document.title = heading ? `${heading.textContent} · ${baseTitle}` : baseTitle;
  if (view.id === "diagnostics") renderDiagnosticsPreview();
  adminNavLinks.forEach((link) => {
    const active = link.getAttribute("href") === `#${view.id}`;
    link.classList.toggle("nav-link--active", active);
    if (active) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  });
  return view;
}

// Focus moves to the view's heading on sign-in and on a view change, so
// keyboard and screen reader users land in the new view.
function updateActiveNav({focus = false} = {}) {
  if (!adminSettingsLoaded) return;
  const hash = location.hash || "#overview";
  const view = showView(hash);
  const anchor = hash !== `#${view.id}` ? elementForHash(hash) : null;
  if (anchor) anchor.scrollIntoView({block: "start"});
  else window.scrollTo({top: 0, left: 0, behavior: "instant"});
  if (!focus) return;
  const heading = anchor?.querySelector("h2") || view.querySelector("h1");
  heading?.focus({preventScroll: true});
}

function selectSettingsTab(tab, {focus = false} = {}) {
  settingsTabs.forEach((item, index) => {
    const selected = item === tab;
    item.setAttribute("aria-selected", String(selected));
    item.tabIndex = selected ? 0 : -1;
    settingsPanels[index].hidden = !selected;
  });
  if (focus) tab.focus();
}

// Arrow keys, Home and End move between setting groups, as in any tab list.
function wireSettingsTabs() {
  const steps = {ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1};
  settingsTabs.forEach((tab, index) => {
    tab.addEventListener("click", () => {
      selectSettingsTab(tab);
      // After scrolling down a long group, a new group starts at its top.
      const panel = settingsPanels[index];
      const offset = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;
      if (panel.getBoundingClientRect().top < offset) panel.scrollIntoView({block: "start"});
    });
    tab.addEventListener("keydown", (event) => {
      let next = null;
      if (event.key in steps) next = settingsTabs[(index + steps[event.key] + settingsTabs.length) % settingsTabs.length];
      else if (event.key === "Home") next = settingsTabs[0];
      else if (event.key === "End") next = settingsTabs[settingsTabs.length - 1];
      if (!next) return;
      event.preventDefault();
      selectSettingsTab(next, {focus: true});
    });
  });
}

// A field the admin must fix may sit in a hidden group: open that group so the
// field can take focus.
function revealField(field) {
  if (!field) return;
  const index = settingsPanels.findIndex((panel) => panel.contains(field));
  if (index >= 0) selectSettingsTab(settingsTabs[index]);
  field.focus();
}

// Flag every setting group that holds a field the admin must fix.
function markInvalidPanels() {
  settingsPanels.forEach((panel, index) => {
    settingsTabs[index].toggleAttribute("data-invalid", Boolean(panel.querySelector('[aria-invalid="true"]')));
    describeMarker(settingsTabs[index]);
  });
}

// The form controls whose value differs from the last loaded or saved settings.
function changedFieldElements() {
  if (!formBaseline || !hasUnsavedEdits()) return [];
  const baseline = JSON.parse(formBaseline);
  const current = collectSettings();
  const changed = [];
  Object.keys(current).forEach((key) => {
    if (JSON.stringify(current[key]) === JSON.stringify(baseline[key])) return;
    if (key === "video_codecs") changed.push(...Object.values(videoCodecFields));
    else if (key === "enabled_connection_methods") changed.push(...Object.values(connectionMethodFields));
    else if (fields[key]) changed.push(fields[key]);
  });
  return changed;
}

// The save bar always says where the form stands, each group with an edit gets
// an amber dot, and so does the Settings link, so the edit is visible from any view.
function updateDirtyState() {
  const changed = changedFieldElements();
  settingsPanels.forEach((panel, index) => {
    settingsTabs[index].toggleAttribute("data-dirty", changed.some((field) => panel.contains(field)));
    describeMarker(settingsTabs[index]);
  });
  settingsNavLink?.toggleAttribute("data-dirty", changed.length > 0);
  if (settingsNavLink) describeMarker(settingsNavLink);
  const state = changed.length ? "dirty" : adminSettingsLoaded ? "clean" : "locked";
  if (formActions) formActions.dataset.state = state;
  if (dirtyState) {
    dirtyState.textContent = state === "dirty" ? "Unsaved changes"
      : "No unsaved changes";
  }
}

// The dots on group tabs and the Settings link are also read out, not shown by colour alone.
function describeMarker(element) {
  let note = element.querySelector(".marker-note");
  if (!note) {
    note = document.createElement("span");
    note.className = "sr-only marker-note";
    element.append(note);
  }
  const parts = [];
  if (element.hasAttribute("data-invalid")) parts.push("has errors");
  if (element.hasAttribute("data-dirty")) parts.push("unsaved changes");
  const text = parts.length ? `, ${parts.join(", ")}` : "";
  if (note.textContent !== text) note.textContent = text;
}

// The accepted password is kept in this tab's sessionStorage, so a refresh
// stays signed in. An open, visible page keeps renewing it; it expires
// passwordMemoryMs after the page was last in use. Storage may be blocked, in
// which case every load asks again.
const passwordMemoryKey = "slowmeet.admin.password";
const passwordMemoryMs = 60 * 60 * 1000;

function rememberPassword() {
  try {
    sessionStorage.setItem(passwordMemoryKey, JSON.stringify({value: password.value, expires: Date.now() + passwordMemoryMs}));
  } catch (_) {}
}

function forgetPassword() {
  try {
    sessionStorage.removeItem(passwordMemoryKey);
  } catch (_) {}
}

function rememberedPassword() {
  try {
    const saved = JSON.parse(sessionStorage.getItem(passwordMemoryKey));
    if (typeof saved?.value === "string" && saved.expires > Date.now()) return saved.value;
  } catch (_) {}
  forgetPassword();
  return "";
}

function showPassword(visible) {
  password.type = visible ? "text" : "password";
  passwordToggle.setAttribute("aria-pressed", String(visible));
}

function setUnlocked(unlocked) {
  const changed = adminSettingsLoaded !== unlocked;
  adminSettingsLoaded = unlocked;
  if (settingsFields) settingsFields.disabled = !unlocked;
  loginView.hidden = unlocked;
  adminApp.hidden = !unlocked;
  showPassword(false);
  updateDirtyState();
  if (!unlocked) {
    clearTimeout(refreshTimer);
    document.title = baseTitle;
    password.focus();
  } else if (changed) {
    updateActiveNav({focus: true});
    refreshStatus();
  }
}

function setUnlockStatus(message, level) {
  if (!unlockStatus) return;
  unlockStatus.textContent = message;
  if (level) unlockStatus.dataset.level = level;
  else delete unlockStatus.dataset.level;
}

// A field's validation message sits under it and is read with it.
function setFieldError(field, message) {
  const id = `${field.id}-error`;
  let note = document.getElementById(id);
  const describedBy = (field.getAttribute("aria-describedby") || "").split(" ").filter((value) => value && value !== id);
  if (message) {
    if (!note) {
      note = document.createElement("span");
      note.id = id;
      note.className = "field-error";
      (field.closest(".pair-cell, .form-field, .checkbox-row") || field.parentElement).append(note);
    }
    note.textContent = message;
    describedBy.push(id);
  } else {
    note?.remove();
  }
  if (describedBy.length) field.setAttribute("aria-describedby", describedBy.join(" "));
  else field.removeAttribute("aria-describedby");
}

// The top bar's height changes with width and service state; sticky bars and
// jump targets below it read it from this property.
function trackTopBarHeight() {
  if (!topBar) return;
  const publish = () => {
    document.documentElement.style.setProperty("--admin-topbar-h", `${Math.ceil(topBar.getBoundingClientRect().height)}px`);
  };
  publish();
  if ("ResizeObserver" in window) new ResizeObserver(publish).observe(topBar);
  else window.addEventListener("resize", publish);
}

function diagnosticsReport() {
  return buildDiagnostics({
    capturedAt: new Date().toISOString(),
    metrics: latestMetrics,
    settings: settingsValues,
    serviceStatus: serviceLabel.textContent
  });
}

// The Diagnostics view shows the current snapshot, not the one from the last copy.
function renderDiagnosticsPreview() {
  if (!diagnosticsPreview) return;
  diagnosticsPreview.hidden = false;
  diagnosticsPreview.textContent = diagnosticsReport();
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
  timestamp.textContent = formatClock(now);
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
    summaryValues.forEach((value) => { value.textContent = "No data"; });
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
  // Text is only rewritten when it changes, so the live region speaks on real transitions.
  if (serviceLabel.textContent !== label) serviceLabel.textContent = label;
  if (serviceDetail.textContent !== detail) serviceDetail.textContent = detail;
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
  if (serviceAvailability === "available") {
    renderNetworkRail(latestMetrics);
    return;
  }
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
  updateDirtyState();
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
    field.setCustomValidity(errors[name] || "");
    const message = errors[name] || (field.validity.valid ? "" : field.validationMessage);
    field.setAttribute("aria-invalid", String(Boolean(message)));
    setFieldError(field, message);
  });
  markInvalidPanels();
  const messages = Object.values(errors);
  if (!validationSummary) return messages.length;
  const text = messages.join(" ");
  validationSummary.hidden = messages.length === 0;
  if (validationSummary.textContent !== text) validationSummary.textContent = text;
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
  updatedAt.textContent = `Updated ${formatClock(latestMetricsAt)}`;
  const previewInUse = document.activeElement === diagnosticsPreview ||
    Boolean(diagnosticsPreview && window.getSelection()?.containsNode(diagnosticsPreview, true));
  if (!previewInUse && adminViews.find((view) => view.id === "diagnostics")?.hidden === false) renderDiagnosticsPreview();
}

// Only the first load and a click on Refresh show the checking state. Timer
// refreshes keep the last known state until results arrive, so a healthy page
// does not blink, and the button keeps focus because it is never disabled.
async function refreshStatus({manual = false} = {}) {
  if (refreshInFlight) return refreshInFlight;
  if (manual || !hasRefreshed) {
    refresh.setAttribute("aria-busy", "true");
    refresh.textContent = "Refreshing…";
    serviceAvailability = "checking";
    setChecksChecking();
    setServiceState("checking", "Checking service", "Refreshing health and readiness", false);
  }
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
        `Stale · last updated ${formatClock(latestMetricsAt)}` : "Metrics unavailable";
      metricFields.network.textContent = "Metrics unavailable; retry refresh";
      if (networkSampleAge) {
        networkSampleAge.classList.add("is-stale");
        networkSampleAge.textContent = latestMetricsAt
          ? `Showing last known values from ${formatClock(latestMetricsAt)}`
          : "No network sample available; retry refresh.";
      }
      if (!metricsStale) recordEvent("Metrics unavailable; showing last known values");
      metricsStale = true;
    } else if (metricsStale) {
      recordEvent("Metrics recovered");
      metricsStale = false;
    }
  })().finally(() => {
    hasRefreshed = true;
    refresh.removeAttribute("aria-busy");
    refresh.textContent = "Refresh status";
    refreshInFlight = undefined;
    scheduleRefresh();
  });
  return refreshInFlight;
}

function scheduleRefresh() {
  clearTimeout(refreshTimer);
  if (document.hidden || !adminSettingsLoaded) return;
  rememberPassword();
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
        setSaveState("Locked");
        setUnlocked(false);
        password.value = "";
        forgetPassword();
        if (!silent) setUnlockStatus("Admin password rejected, or no admin password is set on this server.", "danger");
        return false;
      }
      if (response.status === 429) {
        if (!silent) setUnlockStatus("Too many attempts; wait a minute and try again.", "warning");
        return false;
      }
      if (!response.ok) {
        if (!silent) setUnlockStatus(`Could not load settings (${response.status}).`, "danger");
        return false;
      }
      const values = await response.json();
      // A save started after this request was sent; its response is the newer state.
      if (generation !== settingsGeneration) return false;
      settingsValues = {...settingsValues, ...values};
      const applied = applyLoadedSettings(values);
      renderValidation({});
      renderPolicySummary(values);
      rememberPassword();
      setUnlocked(true);
      setUnlockStatus("");
      setFormStatus(applied ? "" : "Signed in again. Your unsaved edits were kept.", applied ? undefined : "success");
      setSaveState("Loaded", "info");
      recordEvent("Settings loaded");
      return true;
    } catch (_) {
      if (!silent) setUnlockStatus("Could not reach the service. Settings were not loaded.", "danger");
      return false;
    }
  })().finally(() => {
    settingsRequest = undefined;
  });
  return settingsRequest;
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  // Nothing is saved until the admin settings are loaded.
  if (!adminSettingsLoaded) return;
  if (save.getAttribute("aria-disabled") === "true") return;
  const body = collectSettings();
  const errors = validateSettings(body, settingsValues);
  if (renderValidation(errors)) {
    setFormStatus("Review the highlighted settings before saving.", "danger");
    revealField(form.querySelector('[aria-invalid="true"]'));
    return;
  }
  // The form skips the browser's own check because it cannot focus a field in
  // a hidden group; run it here and open the group that holds the problem.
  const outOfRange = form.querySelector("input:invalid, select:invalid");
  if (outOfRange) {
    outOfRange.setAttribute("aria-invalid", "true");
    setFieldError(outOfRange, outOfRange.validationMessage);
    markInvalidPanels();
    revealField(outOfRange);
    setFormStatus("Review the highlighted settings before saving.", "danger");
    return;
  }
  settingsGeneration += 1;
  save.setAttribute("aria-disabled", "true");
  setFormStatus("Saving…");
  save.textContent = "Saving settings…";
  try {
    const response = await fetch("/admin/config", {
      method: "POST",
      headers: {"Content-Type": "application/json", "X-Admin-Password": password.value},
      body: JSON.stringify(body)
    });
    if (response.status === 401) {
      setFormStatus("");
      setUnlockStatus("Admin password rejected. Your edits are kept; sign in again to save.", "danger");
      password.value = "";
      forgetPassword();
      setSaveState("Locked");
      setUnlocked(false);
    } else if (response.status === 429) {
      setFormStatus("Too many attempts; wait a minute and try again.", "warning");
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
    save.removeAttribute("aria-disabled");
    save.textContent = "Save settings";
  }
});

passwordToggle.addEventListener("click", () => {
  showPassword(password.type === "password");
  password.focus();
});
loginForm.addEventListener("submit", (event) => {
  event.preventDefault();
  if (password.value) {
    setUnlockStatus("Checking…");
    loadSettings();
  } else {
    setUnlockStatus("Enter the admin password first.", "warning");
    password.focus();
  }
});
// Once a save has shown errors, each edit re-checks the form, so fixed fields
// clear and groups that still have problems keep their marks.
Object.values(fields).forEach((field) => field?.addEventListener("input", () => {
  const showingErrors = (validationSummary && !validationSummary.hidden) || field.getAttribute("aria-invalid") === "true";
  if (showingErrors) renderValidation(validateSettings(collectSettings(), settingsValues));
}));
window.addEventListener("beforeunload", (event) => {
  if (!changedFieldElements().length) return;
  event.preventDefault();
  event.returnValue = "";
});
Object.values(videoCodecFields).forEach((field) => field?.addEventListener("change", syncDefaultCodecOptions));
refresh.addEventListener("click", () => refreshStatus({manual: true}));
document.querySelector("#copy-diagnostics").addEventListener("click", async () => {
  const report = diagnosticsReport();
  const diagnosticsStatus = document.querySelector("#diagnostics-status");
  diagnosticsStatus.textContent = "";
  if (diagnosticsPreview) {
    diagnosticsPreview.hidden = false;
    diagnosticsPreview.textContent = report;
  }
  try {
    await navigator.clipboard.writeText(report);
    diagnosticsStatus.dataset.level = "success";
    diagnosticsStatus.textContent = "Diagnostics copied.";
  } catch (_) {
    // Select the snapshot so one more Ctrl+C (Cmd+C) or a long-press copies it.
    diagnosticsStatus.dataset.level = "warning";
    diagnosticsStatus.textContent = "Clipboard unavailable; the snapshot below is selected, so press Ctrl+C (Cmd+C) to copy it.";
    if (diagnosticsPreview) {
      diagnosticsPreview.focus();
      window.getSelection()?.selectAllChildren(diagnosticsPreview);
    }
  }
});
document.addEventListener("visibilitychange", () => {
  if (document.hidden) {
    clearTimeout(refreshTimer);
    return;
  }
  if (adminSettingsLoaded) refreshStatus();
});
window.addEventListener("hashchange", () => updateActiveNav({focus: true}));
form.addEventListener("input", updateDirtyState);
form.addEventListener("change", updateDirtyState);
wireSettingsTabs();
trackTopBarHeight();
setUnlocked(false);
// Snapshot the form before the settings load, so the server's values may replace it.
captureFormBaseline();
const savedPassword = rememberedPassword();
if (savedPassword) {
  password.value = savedPassword;
  setUnlockStatus("Signing in…");
  loadSettings();
}
