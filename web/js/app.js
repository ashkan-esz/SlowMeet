const form = document.querySelector("#join-form");
const nameInput = document.querySelector("#name");
const passwordInput = document.querySelector("#password");
const passwordField = document.querySelector("#password-field");
const joinButton = document.querySelector("#join");
const status = document.querySelector("#status");
const brandBar = document.querySelector(".brand-bar");
const welcomeGrid = document.querySelector(".welcome-grid");
const meeting = document.querySelector("#meeting");
const meetingEnded = document.querySelector("#meeting-ended");
const rejoin = document.querySelector("#rejoin");
const participants = document.querySelector("#participants");
const roomRosterCount = document.querySelector("#room-roster-count");
const roomRosterStatus = document.querySelector("#room-roster-status");
const roomRosterList = document.querySelector("#room-roster-list");
const stagePanel = document.querySelector(".stage-panel");
const meetingLayoutHost = document.querySelector("#meeting-layout-host");
const pinnedLayout = document.querySelector("#pinned-layout");
const pinnedMain = document.querySelector("#pinned-main");
const pinnedFilmstrip = document.querySelector("#pinned-filmstrip");
const layoutParking = document.querySelector("#layout-parking");
const selfFloatLayer = document.querySelector("#self-float-layer");
const selfViewRestore = document.querySelector("#self-view-restore");
const mic = document.querySelector("#mic");
const camera = document.querySelector("#camera");
const flipCameraButton = document.querySelector("#flip-camera");
const raiseHand = document.querySelector("#raise-hand");
const receiveVideo = document.querySelector("#receive-video");
const screen = document.querySelector("#screen");
const leave = document.querySelector("#leave");
const connection = document.querySelector("#connection");
const meetingSidebar = document.querySelector("#meeting-sidebar");
const closeSidebar = document.querySelector("#close-sidebar");
const sidebarBackdrop = document.querySelector("#sidebar-backdrop");
const diagnostics = document.querySelector("#diagnostics");
const copyDiagnostics = document.querySelector("#copy-diagnostics");
const diagnosticsStatus = document.querySelector("#diagnostics-status");
const startHistoryRecording = document.querySelector("#start-history-recording");
const stopHistoryRecording = document.querySelector("#stop-history-recording");
const showConnectionHistory = document.querySelector("#show-connection-history");
const exportConnectionHistory = document.querySelector("#export-connection-history");
const endedShowConnectionHistory = document.querySelector("#ended-show-connection-history");
const endedExportConnectionHistory = document.querySelector("#ended-export-connection-history");
const historyRecordingStatus = document.querySelector("#history-recording-status");
const connectionHistoryPanel = document.querySelector("#connection-history");
const hideConnectionHistory = document.querySelector("#hide-connection-history");
const connectionHistoryModel = window.SlowMeetConnectionHistory?.createConnectionHistory();
const enableAudio = document.querySelector("#enable-audio");
const profile = document.querySelector("#profile");
const cameraQuality = document.querySelector("#camera-quality");
const audioUploadQuality = document.querySelector("#audio-upload-quality");
const effectiveProfile = document.querySelector("#effective-profile");
const effectiveSending = document.querySelector("#effective-sending");
const videoFpsCapSelect = document.querySelector("#video-fps-cap");
const videoBitrateCapSelect = document.querySelector("#video-bitrate-cap");
const screenFpsCapSelect = document.querySelector("#screen-fps-cap");
const screenBitrateCapSelect = document.querySelector("#screen-bitrate-cap");
const receiveQualitySelect = document.querySelector("#receive-quality");
const receiveQualityRow = document.querySelector("#receive-quality-row");
const receiveQualityHelp = document.querySelector("#receive-quality-help");
// The row's card and heading: with the row hidden the card would be empty.
const receiveQualityGroup = document.querySelector("#receive-quality-group");
const settingsMic = document.querySelector("#settings-mic");
const settingsCamera = document.querySelector("#settings-camera");
const settingsSpeaker = document.querySelector("#settings-speaker");
const settingsPreview = document.querySelector("#settings-preview");
const micLevelMeter = document.querySelector("#mic-level-meter");
// Last level written to the mic meter; the speaker loop skips the DOM writes
// when the rounded level has not moved.
let lastMicMeterLevel = null;
const chatTimeFormat = new Intl.DateTimeFormat([], { hour: "numeric", minute: "2-digit" });
// Dates and times follow the browser's own locale, except on a Persian page:
// there they are Persian, in the same digits as every other number shown.
const persianPageLocale = "fa-u-nu-latn";
const persianChatTimeFormat = new Intl.DateTimeFormat(persianPageLocale, { hour: "numeric", minute: "2-digit" });

function pageDateLocale() {
  return window.SlowMeetI18n?.current?.() === "fa" ? persianPageLocale : [];
}
const micIndicatorIcons = new WeakMap();
const micOnIconMarkup = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="8" y="3" width="8" height="12" rx="4"/><path d="M5 11a7 7 0 0 0 14 0M12 18v3M9 21h6"/></svg>';
const micOffIconMarkup = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="8" y="3" width="8" height="12" rx="4"/><path d="M5 11a7 7 0 0 0 14 0M12 18v3M9 21h6M4 4l16 16"/></svg>';
const peopleList = document.querySelector("#people-list");
const peopleCount = document.querySelector("#people-count");
const selfView = document.querySelector("#self-view");
const connectionSummary = document.querySelector("#connection-summary");
const connectionSummaryTitle = document.querySelector("#connection-summary-title");
const connectionPreference = document.querySelector("#connection-preference");
const connectionActivePath = document.querySelector("#connection-active-path");
const joinConnectionMethod = document.querySelector("#join-connection-method");
const loginURLPreferences = window.SlowMeetLoginURL.read(
  window.location.search,
  [...joinConnectionMethod.options].map((option) => option.value)
);
const settingsConnectionMethod = document.querySelector("#settings-connection-method");
const joinConnectionMethodHelp = document.querySelector("#join-connection-method-help");
const settingsConnectionMethodHelp = document.querySelector("#settings-connection-method-help");
const connectionPopover = document.querySelector("#connection-popover");
const closeConnectionPopover = document.querySelector("#close-connection-popover");
const connectionPopoverTitle = document.querySelector("#connection-popover-title");
const connectionPopoverCopy = document.querySelector("#connection-popover-copy");
const connectionPopoverEmpty = document.querySelector("#connection-popover-empty");
const connectionPopoverRetry = document.querySelector("#connection-popover-retry");
const connectionPopoverControls = document.querySelector("#connection-popover-controls");
const meetingAlert = document.querySelector("#meeting-alert");
const pathFallbackBanner = document.querySelector("#path-fallback-banner");
const pathFallbackSwitch = document.querySelector("#path-fallback-switch");
const pathFallbackDismiss = document.querySelector("#path-fallback-dismiss");
const rotationSuggestBanner = document.querySelector("#rotation-suggest-banner");
const rotationSuggestSwitch = document.querySelector("#rotation-suggest-switch");
const rotationSuggestDismiss = document.querySelector("#rotation-suggest-dismiss");
const meetingStatusBanner = document.querySelector("#meeting-status");
const testMedia = document.querySelector("#test-media");
const deviceTest = document.querySelector(".device-test");
const devicePreview = document.querySelector("#device-preview");
const testCamera = document.querySelector("#test-camera");
const testMicrophone = document.querySelector("#test-microphone");
const stopMediaTest = document.querySelector("#stop-media-test");
const deviceTestStatus = document.querySelector("#device-test-status");
const secureOriginWarning = document.querySelector("#secure-origin-warning");
const applicationName = document.querySelector("meta[name=application-name]")?.content || document.title;
const chatToggle = document.querySelector("#chat");
const participantsButton = document.querySelector("#participants-button");
const mobilePeople = document.querySelector("#mobile-people");
const mobileScreen = document.querySelector("#mobile-screen");
const fullscreenToggle = document.querySelector("#fullscreen");
const mobileFullscreenToggle = document.querySelector("#mobile-fullscreen");
const mobileReceiveVideo = document.querySelector("#mobile-receive-video");
const chatRail = document.querySelector("#chat-rail");
const closeChat = document.querySelector("#close-chat");
const chatMessages = document.querySelector("#chat-messages");
const chatForm = document.querySelector("#chat-form");
const chatInput = document.querySelector("#chat-input");
const chatBadge = document.querySelector("#chat-badge");
const newMessages = document.querySelector("#new-messages");
const reactions = document.querySelector("#reactions");
const reactionPicker = document.querySelector("#reaction-picker");
const reactionOverlay = document.querySelector("#reaction-overlay");
const reactionAnnouncements = document.querySelector("#reaction-announcements");
const chatEmoji = document.querySelector("#chat-emoji");
const chatEmojiPicker = document.querySelector("#chat-emoji-picker");
const participantCount = document.querySelector("#participant-count");
const participantCountBadge = document.querySelector("#participant-count-badge");
const audioOnly = document.querySelector("#audio-only");
const opusDTXSwitch = document.querySelector("#opus-dtx");
const musicModeSwitch = document.querySelector("#music-mode");
let audioOnlyPreference = readStoredValue("meeting.audioOnly") === "true";
if (audioOnly) audioOnly.checked = audioOnlyPreference;
const toastRegion = document.querySelector("#toast-region");
const connectionMessage = document.querySelector("#connection-message");
const participantPagination = document.querySelector("#participant-pagination");
const participantPagePrevious = document.querySelector("#participant-page-previous");
const participantPageNext = document.querySelector("#participant-page-next");
const participantPageStatus = document.querySelector("#participant-page-status");
const participantFocusStatus = document.querySelector("#participant-focus-status");
const participantMenu = document.querySelector("#participant-menu");
const participantMenuStageFocus = document.querySelector("#participant-menu-stage-focus");
const participantMenuPin = document.querySelector("#participant-menu-pin");
const participantMenuHideTile = document.querySelector("#participant-menu-hide-tile");
const participantMenuSelfView = document.querySelector("#participant-menu-self-view");
const participantMenuSelfTile = document.querySelector("#participant-menu-self-tile");
const participantMenuSizeGroup = document.querySelector("#participant-menu-sizes");
const participantMenuSizes = [...document.querySelectorAll('#participant-menu [data-action="self-size"]')];
// Plain items and the self-view's size choices.
const participantMenuItemSelector = '[role="menuitem"], [role="menuitemradio"]';
const stageFocusExit = document.querySelector("#participant-stage-focus-exit");
const networkLabel = document.querySelector("[data-network-label]");
const statRTT = document.querySelector("#stat-rtt");
const statJitter = document.querySelector("#stat-jitter");
const statLoss = document.querySelector("#stat-loss");
const statBitrate = document.querySelector("#stat-bitrate");
const statSendResolution = document.querySelector("#stat-send-resolution");
const statReceiveResolution = document.querySelector("#stat-receive-resolution");
const more = document.querySelector("#more");
const moreStateBadge = document.querySelector("#more-state-badge");

function updateConnectionHistoryControls() {
  const hasHistory = Boolean(connectionHistoryModel?.hasRecording());
  const counts = hasHistory ? connectionHistoryModel.counts() : null;
  const active = connectionHistoryModel?.isRecording() || false;
  if (startHistoryRecording) startHistoryRecording.hidden = active;
  if (stopHistoryRecording) stopHistoryRecording.hidden = !active;
  if (showConnectionHistory) showConnectionHistory.hidden = !hasHistory;
  if (exportConnectionHistory) exportConnectionHistory.hidden = !hasHistory;
  if (endedShowConnectionHistory) endedShowConnectionHistory.hidden = !hasHistory;
  if (endedExportConnectionHistory) endedExportConnectionHistory.hidden = !hasHistory;
  // The collapsed Diagnostics header says when a recording is running.
  const diagnosticsGroupHint = document.getElementById("diagnostics-group-hint");
  if (diagnosticsGroupHint && diagnosticsGroupHint.textContent !== (active ? "Recording" : "")) {
    diagnosticsGroupHint.textContent = active ? "Recording" : "";
  }
  if (historyRecordingStatus) {
    historyRecordingStatus.textContent = active ? "Recording connection states and quality samples in this browser." :
      hasHistory ? `Stopped. Saved ${counts.samples} quality samples and ${counts.transitions} state events in this browser.` : "";
  }
}

function formatHistoryTime(timestamp) {
  return new Date(timestamp).toLocaleTimeString(pageDateLocale());
}

function renderConnectionHistory() {
  const snapshot = connectionHistoryModel?.get();
  if (!snapshot) return;
  const summary = document.querySelector("#connection-history-summary");
  const eventList = document.querySelector("#connection-history-events");
  const sampleBody = document.querySelector("#connection-history-samples");
  const chart = document.querySelector("#connection-history-chart");
  const empty = document.querySelector("#connection-history-chart-empty");
  const lineHost = document.querySelector("#connection-history-chart-lines");
  const legend = document.querySelector("#connection-history-legend");
  const metricSeries = [
    ["RTT", "rttMs", "#2563eb"], ["Jitter", "jitterMs", "#7c3aed"],
    ["Packet loss", "packetLossPct", "#dc2626"], ["Video in", "inboundVideoKbps", "#0891b2"],
    ["Video out", "outboundVideoKbps", "#0f766e"], ["Audio in", "inboundAudioKbps", "#ca8a04"],
    ["Audio out", "outboundAudioKbps", "#ea580c"]
  ];
  // Separate text nodes: the page translation knows these pieces, not every
  // way they join.
  if (summary) summary.replaceChildren(
    `Started ${new Date(snapshot.startedAt).toLocaleString(pageDateLocale())}; `,
    `${snapshot.samples.length} quality samples; ${snapshot.stateTransitions.length} state events`,
    snapshot.endedAt ? `; stopped ${new Date(snapshot.endedAt).toLocaleString(pageDateLocale())}.` : "; recording.");
  if (eventList) {
    eventList.replaceChildren(...snapshot.stateTransitions.map((event) => {
      const item = document.createElement("li");
      item.append(`${formatHistoryTime(event.at)} — ${event.state === "ice" ? "ICE" : "Connection"} state: ${event.value}`);
      if (event.initial) item.append(" (initial)");
      return item;
    }));
  }
  if (sampleBody) {
    sampleBody.replaceChildren(...snapshot.samples.map((sample) => {
      const row = document.createElement("tr");
      const values = [sample.at, sample.rttMs, sample.jitterMs, sample.packetLossPct,
        `${kilobytes(sample.inboundVideoKbps, "—")} / ${kilobytes(sample.outboundVideoKbps, "—")} kB/s`,
        `${kilobytes(sample.inboundAudioKbps, "—")} / ${kilobytes(sample.outboundAudioKbps, "—")} kB/s`];
      values.forEach((value, index) => {
        const cell = document.createElement("td");
        cell.textContent = index === 0 ? formatHistoryTime(value) :
          value == null ? "—" : index === 1 || index === 2 ? `${value} ms` :
            index === 3 ? `${value}%` : value;
        row.append(cell);
      });
      return row;
    }));
  }
  if (!lineHost || !chart || !empty) return;
  lineHost.replaceChildren();
  legend?.replaceChildren();
  chart.hidden = snapshot.samples.length < 2;
  empty.hidden = snapshot.samples.length >= 2;
  if (legend) legend.hidden = snapshot.samples.length < 2;
  if (snapshot.samples.length < 2) return;
  const left = 40, right = 625, top = 18, bottom = 190;
  for (const [label, key, color] of metricSeries) {
    const points = snapshot.samples.map((sample, index) => ({
      x: left + (right - left) * index / (snapshot.samples.length - 1),
      value: sample[key]
    })).filter((point) => point.value != null);
    if (points.length < 2) continue;
    let min = Infinity;
    let max = -Infinity;
    for (const point of points) {
      if (point.value < min) min = point.value;
      if (point.value > max) max = point.value;
    }
    const range = max - min || Math.max(1, Math.abs(max) * 0.1);
    const path = document.createElementNS("http://www.w3.org/2000/svg", "polyline");
    path.setAttribute("points", points.map((point) =>
      `${point.x},${bottom - (point.value - min) / range * (bottom - top)}`).join(" "));
    path.setAttribute("fill", "none");
    path.setAttribute("stroke", color);
    path.setAttribute("stroke-width", "2");
    path.dataset.metric = label;
    lineHost.append(path);
    if (legend) {
      const item = document.createElement("li");
      const swatch = document.createElement("span");
      swatch.className = "connection-history__swatch";
      swatch.style.backgroundColor = color;
      swatch.setAttribute("aria-hidden", "true");
      item.append(swatch, document.createTextNode(label));
      legend.append(item);
    }
  }
}

function showRecordedConnectionHistory() {
  if (!connectionHistoryModel?.hasRecording() || !connectionHistoryPanel) return;
  if (!meeting.hidden && meetingSidebar && connectionHistoryPanel.parentElement !== meetingSidebar) {
    meetingSidebar.append(connectionHistoryPanel);
  }
  renderConnectionHistory();
  connectionHistoryPanel.hidden = false;
  showConnectionHistory?.setAttribute("aria-expanded", "true");
  endedShowConnectionHistory?.setAttribute("aria-expanded", "true");
  connectionHistoryPanel.scrollIntoView({block: "nearest"});
}

function hideRecordedConnectionHistory() {
  if (connectionHistoryPanel) connectionHistoryPanel.hidden = true;
  showConnectionHistory?.setAttribute("aria-expanded", "false");
  endedShowConnectionHistory?.setAttribute("aria-expanded", "false");
}

function recordConnectionStateTransition(state, value) {
  connectionHistoryModel?.addTransition(state, value);
  if (connectionHistoryModel?.hasRecording()) updateConnectionHistoryControls();
}

function exportRecordedConnectionHistory() {
  const data = connectionHistoryModel?.exportJSON();
  if (!data) return;
  const blob = new Blob([JSON.stringify(data, null, 2)], {type: "application/json"});
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `slowmeet-connection-history-${new Date(data.startedAt).toISOString().replace(/[:.]/g, "-")}.json`;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

startHistoryRecording?.addEventListener("click", () => {
  if (!connectionHistoryModel || !peer) {
    if (historyRecordingStatus) historyRecordingStatus.textContent = "Join a meeting before starting a recording.";
    return;
  }
  connectionHistoryModel.start(Date.now(), {connection: peer.connectionState, ice: peer.iceConnectionState});
  hideRecordedConnectionHistory();
  updateConnectionHistoryControls();
});
stopHistoryRecording?.addEventListener("click", () => {
  connectionHistoryModel?.stop();
  updateConnectionHistoryControls();
});
showConnectionHistory?.addEventListener("click", showRecordedConnectionHistory);
endedShowConnectionHistory?.addEventListener("click", showRecordedConnectionHistory);
hideConnectionHistory?.addEventListener("click", hideRecordedConnectionHistory);
exportConnectionHistory?.addEventListener("click", exportRecordedConnectionHistory);
endedExportConnectionHistory?.addEventListener("click", exportRecordedConnectionHistory);

function updateControlLabel(button, label) {
  if (!button) return;
  const visibleLabel = button.querySelector("[data-control-label]")?.textContent.trim();
  // Count badges (participants, unread chat) are part of the button's visible
  // text; the accessible name must include them or axe's
  // label-content-name-mismatch fires the moment a badge appears. The count
  // is a word of its own: the compact toolbar hides the label, leaving the
  // badge as the only visible text, and the markup keeps a space between
  // icon and label so the badge never fuses with a shown label either.
  const badge = button.querySelector(".count-badge");
  const count = (button.id === "participants-button" || button.id === "chat") &&
    badge && !badge.hidden ? badge.textContent.trim() : undefined;
  const namePrefix = count ? `${count} ${visibleLabel}` : visibleLabel;
  const accessibleLabel = namePrefix && !` ${label.toLowerCase()} `.includes(` ${namePrefix.toLowerCase()} `)
    ? `${namePrefix}: ${label}` : label;
  button.setAttribute("aria-label", accessibleLabel);
  setControlHint(button, label);
}

// Toolbar buttons are icon-only and show a styled tooltip from data-hint
// (plus data-shortcut). A native title would pop up over it, so they carry
// none; controls outside the toolbar keep the plain title tooltip.
function setControlHint(button, label) {
  if (button.closest(".meeting-toolbar")) {
    button.dataset.hint = label;
    button.removeAttribute("title");
  } else {
    button.setAttribute("title", label);
  }
}

for (const button of [mic, document.querySelector("#participants-button")]) {
  if (button) updateControlLabel(button, button.getAttribute("aria-label"));
}

function setCameraPending(pending) {
  camera.classList.toggle("control-button--pending", pending);
  if (pending) camera.setAttribute("aria-busy", "true");
  else camera.removeAttribute("aria-busy");
  updateFlipCameraButton();
}

function mediaAccessMessage(kind, error) {
  const denied = error?.name === "NotAllowedError" || error?.name === "SecurityError";
  const deviceLabel = kind === "audio" ? "Microphone" : "Camera";
  const continueLabel = kind === "audio"
    ? "You can still join without audio."
    : "You can still join audio-only.";
  // Browsers hide navigator.mediaDevices outside a secure context, so the
  // capture call fails with a TypeError that says nothing useful.
  if (!navigator.mediaDevices?.getUserMedia) {
    return `${deviceLabel} access needs a secure connection. Open this meeting with an https:// address.`;
  }
  if (denied) {
    return kind === "audio"
      ? "Microphone access was denied. Check your browser permissions or join muted."
      : "Camera access was denied. You can still join without video.";
  }
  // Device-level failures are not the same as "no device": give each cause
  // its own message instead of masking it as plain unavailability.
  if (error?.name === "NotReadableError" || error?.name === "TrackStartError") {
    return `${deviceLabel} is busy or reported a hardware error. Close other apps using it and try again.`;
  }
  if (error?.name === "OverconstrainedError") {
    return `${deviceLabel} does not support the requested quality settings. ${continueLabel}`;
  }
  if (error?.name === "AbortError") {
    return `${deviceLabel} could not be started. Try again in a moment.`;
  }
  return kind === "audio"
    ? "Microphone unavailable; continuing without audio."
    : "Camera unavailable; continuing audio-only.";
}

// Once in the call the join-time advice ("join muted") no longer applies; the
// Mic button tries the capture again.
function microphoneUnavailableMessage(error) {
  if (!navigator.mediaDevices?.getUserMedia) return mediaAccessMessage("audio", error);
  if (error?.name === "NotAllowedError" || error?.name === "SecurityError") {
    return "Microphone access is blocked. Allow it in the browser's site settings, then select Mic to try again.";
  }
  if (error?.name === "NotReadableError" || error?.name === "TrackStartError") {
    return "Microphone is busy or reported a hardware error. Close other apps using it, then select Mic to try again.";
  }
  if (error?.name === "NotFoundError" || error?.name === "DevicesNotFoundError") {
    return "No microphone found. Connect one, then select Mic to try again.";
  }
  return "Microphone could not be started. Select Mic to try again.";
}

const { hashName, initialsFor } = window.SlowMeetParticipantIdentity;

const participantPageSize = 9;
let participantPage = 0;
// The page is revealed to the sharer or pinned remotes only when those change,
// so Previous and Next still work while a share or pin sits on another page.
let revealedScreenShareOwner;
let revealedPinnedKey = "";
let focusedParticipantID;
let pinnedParticipantIDs = [];
// Remote cameras this participant stopped receiving because its own download
// is overloaded (chooseIncomingCameraShed in adaptation-policy.js): left out
// of the subscription, their tiles say why. Only without simulcast.
let incomingShedCameraIDs = new Set();
let incomingShedState = typeof createIncomingShedState === "function" ? createIncomingShedState() : null;
// Its own back-off: an add-back that overloads the download again waits
// twice as long next time (5 to 60 samples), apart from the ladder's.
const incomingShedBackoff = typeof createClimbBackoff === "function" ? createClimbBackoff() : null;
// When each remote participant last started speaking, so the most recent
// speaker's camera is shed last. Written on speaking changes only.
const lastSpokeAt = new Map();
// Participants whose pin was dropped by participant_left while their tile still
// waits out the removal timer. A rejoin inside that window restores the pin;
// any user pin or unpin meanwhile clears the entry (see setPinnedParticipant).
const pinnedBeforeLeave = new Set();
let automaticPinnedParticipantID = null;
let automaticPinDismissedPairKey = null;
let mediaStateRetryTimer;
const hiddenParticipantIDs = new Set();
let participantMenuOwner;
let stageFocusParticipantID;
let stageFocusReturnTrigger;
let layoutFrame;
// True while the self tile floats over the stage (updateSelfViewFloat).
let selfViewFloats = false;
// A tap on the floating self-view that is waiting to learn whether it is the
// first of a double tap (see the capture-phase click listener on the layout
// host). Opening or closing a tile menu, any other press and any key end it.
let selfTap;

function cancelSelfTap() {
  if (!selfTap) return;
  clearTimeout(selfTap.timer);
  selfTap = undefined;
}
let selfFloatRenderPending = false;
// The self-view menu's "Show as a tile": the self tile stays among the other
// tiles instead of floating over the stage, without being pinned. Kept on
// this device, like the self-view's place and size.
let selfViewAsTile = readStoredValue("meeting.selfViewAsTile") === "true";
let preferredLayoutColumns = 0;
let participantResizeObserver;
let tileFitObserver;
const meetingViewState = {
  openPanel: "none",
  pinnedParticipantIds: [],
  activeSpeakerId: null,
  showSelfView: true,
  cameraEnabled: false,
  incomingVideoEnabled: true,
  activeScreenShareId: null
};
const participantOrder = [];

function currentMeetingLayoutMode() {
  return typeof deriveMeetingLayoutMode === "function"
    ? deriveMeetingLayoutMode(meetingViewState)
    : (meetingViewState.pinnedParticipantIds.length ? "pinned" : "grid");
}

function updateStageFocusState() {
  let active = false;
  if (stageFocusParticipantID) {
    const element = participantElements.get(stageFocusParticipantID);
    active = Boolean(element && !element.item.hidden && element.item.isConnected);
    if (!active) {
      clearStageFocus(true);
      return false;
    }
  }
  if (meetingLayoutHost) {
    const stageFocus = active ? "true" : "false";
    if (meetingLayoutHost.dataset.stageFocus !== stageFocus) meetingLayoutHost.dataset.stageFocus = stageFocus;
    if (active) meetingLayoutHost.dataset.stageFocusParticipantId = stageFocusParticipantID;
    else delete meetingLayoutHost.dataset.stageFocusParticipantId;
  }
  if (stageFocusExit && stageFocusExit.hidden !== !active) stageFocusExit.hidden = !active;
  participantElements.forEach((element, participantID) => {
    const focused = active && participantID === stageFocusParticipantID;
    const focusChanged = element.item.classList.contains("is-stage-focused") !== focused;
    element.item.classList.toggle("is-stage-focused", focused);
    // The floating self-view keeps its place over an expanded tile.
    const floatingSelf = selfViewFloats && participantID === localParticipantID;
    element.item.classList.toggle("is-stage-suppressed", active && !focused && !floatingSelf);
    // Expanded, the self tile does not float: it drops the key hint.
    if (focusChanged && floatingSelf) {
      if (focused) element.item.removeAttribute("aria-keyshortcuts");
      else element.item.setAttribute("aria-keyshortcuts", "ArrowUp ArrowDown ArrowLeft ArrowRight Plus -");
      updateParticipantAriaLabel(element);
    }
  });
  return active;
}

// Focus is only moved back when the user is still in the meeting, or when it was
// lost with a removed or hidden tile. Focus elsewhere (such as the chat rail) stays put.
function stageFocusMayMoveFocus(previousElement) {
  const active = document.activeElement;
  if (!active || active === document.body) return true;
  return Boolean(meetingLayoutHost?.contains(active) || previousElement?.item?.contains(active));
}

function clearStageFocus(restoreFocus = true) {
  if (!stageFocusParticipantID) return;
  const previousParticipantID = stageFocusParticipantID;
  const returnTrigger = stageFocusReturnTrigger || participantElements.get(previousParticipantID)?.menuTrigger;
  stageFocusParticipantID = undefined;
  stageFocusReturnTrigger = undefined;
  updateStageFocusState();
  requestParticipantLayout();
  if (participantFocusStatus) participantFocusStatus.textContent = "Expanded tile closed.";
  const previousElement = participantElements.get(previousParticipantID);
  if (!restoreFocus || !stageFocusMayMoveFocus(previousElement)) return;
  if (returnTrigger?.isConnected && previousElement && !previousElement.item.hidden &&
      !hiddenParticipantIDs.has(previousParticipantID) &&
      (previousParticipantID !== localParticipantID || meetingViewState.showSelfView)) {
    returnTrigger.focus();
  } else {
    participantsButton?.focus();
  }
}

function setStageFocusParticipant(participantID, trigger) {
  const element = participantElements.get(participantID);
  if (!element || element.item.hidden || hiddenParticipantIDs.has(participantID) ||
      (participantID === localParticipantID && !meetingViewState.showSelfView)) return;
  // The self-view is never expanded: it floats over the stage instead.
  if (participantID === localParticipantID) return;
  stageFocusParticipantID = participantID;
  stageFocusReturnTrigger = trigger || element.menuTrigger;
  updateStageFocusState();
  requestParticipantLayout();
  if (participantFocusStatus) participantFocusStatus.textContent =
    `${element.name.textContent || "Participant"} expanded.`;
}

// Cached once like reducedMotionQuery; the layout pass read the media query on
// every call. A missing matchMedia still yields a falsy result.
const mobileLayoutQuery = typeof window.matchMedia === "function"
  ? window.matchMedia("(max-width: 720px)") : undefined;

// Decides whether the self tile floats over the stage and marks it.
// It floats at every window size; the stylesheet picks the tile's size. Called from
// updateParticipantPagination, which runs on every roster, pin and self-view
// change; renderMeetingLayout then moves the tile into or out of the float
// layer. Not every pagination is followed by a render, so a change queues one.
function updateSelfViewFloat(hasVisibleRemote) {
  const local = participantElements.get(localParticipantID);
  const floats = Boolean(local && selfFloatLayer) && typeof shouldFloatSelfView === "function" &&
    shouldFloatSelfView({
      showSelfView: selfViewVisible,
      hasVisibleRemote,
      localParticipantId: localParticipantID,
      pinnedParticipantIds: pinnedParticipantIDs,
      selfAsTile: selfViewAsTile
    });
  if (local) {
    local.item.classList.toggle("is-floating-self", floats);
    // The arrow keys move the tile and plus and minus resize it only while it
    // floats. "Plus" is the attribute's name for the + key.
    if (floats && stageFocusParticipantID !== localParticipantID) {
      local.item.setAttribute("aria-keyshortcuts", "ArrowUp ArrowDown ArrowLeft ArrowRight Plus -");
    } else {
      local.item.removeAttribute("aria-keyshortcuts");
    }
  }
  // A drag ends with the float: a resting pointer sends no event to end it,
  // and the tile must not carry the drag offset into the grid.
  if (!floats && typeof endSelfDrag === "function") endSelfDrag(false);
  if (!floats && typeof cancelSelfTap === "function") cancelSelfTap();
  if (floats === selfViewFloats) return floats;
  selfViewFloats = floats;
  if (meetingLayoutHost) meetingLayoutHost.dataset.selfFloat = String(floats);
  selfFloatRenderPending = true;
  queueMicrotask(() => {
    if (selfFloatRenderPending) renderMeetingLayout();
  });
  return floats;
}

// On phones the primary group holds only mic and camera, so Raise hand moves
// into the secondary group next to Reactions. The button itself moves (not a
// CSS order swap), so focus and screen-reader order match what is on screen.
const phoneToolbarQuery = typeof window.matchMedia === "function"
  ? window.matchMedia("(max-width: 700px)") : undefined;

// Front/back camera switch. The phone toolbar has no room left, so the button
// sits in the header, and only on touch devices with more than one camera
// while the camera is on: a desktop picks its camera in Settings.
const cameraFlip = window.SlowMeetCameraFlip;
const touchPrimaryQuery = typeof window.matchMedia === "function"
  ? window.matchMedia("(pointer: coarse)") : undefined;
let videoInputCount = 0;
let cameraFlipOperation;
const raiseHandHome = raiseHand ? { parent: raiseHand.parentElement, next: raiseHand.nextElementSibling } : undefined;

function placeRaiseHandForViewport() {
  if (!raiseHand || !raiseHandHome?.parent) return;
  const reactionsWrap = reactions?.closest(".toolbar-popover-wrap") || reactions;
  if (phoneToolbarQuery?.matches && reactionsWrap?.parentElement) {
    if (reactionsWrap.nextElementSibling !== raiseHand) reactionsWrap.after(raiseHand);
  } else if (raiseHand.parentElement !== raiseHandHome.parent) {
    raiseHandHome.parent.insertBefore(raiseHand, raiseHandHome.next?.parentElement === raiseHandHome.parent ? raiseHandHome.next : null);
  }
}
placeRaiseHandForViewport();
phoneToolbarQuery?.addEventListener?.("change", placeRaiseHandForViewport);

// At 900 px and narrower the sidebar and chat rail cover the stage, so they
// are modal dialogs that keep Tab inside. Wider, they are columns beside a
// usable toolbar and must not trap focus away from Mic and Leave.
const overlayRailQuery = typeof window.matchMedia === "function"
  ? window.matchMedia("(max-width: 900px)") : undefined;
function railsAreModal() {
  return !overlayRailQuery || overlayRailQuery.matches;
}
// A phone: a phone-width screen, or a touch screen narrow enough for the
// overlay rails (a phone held sideways, which matches no width breakpoint).
function isPhoneScreen() {
  return Boolean(mobileLayoutQuery?.matches ||
    (touchPrimaryQuery?.matches && overlayRailQuery?.matches));
}
function syncRailModality() {
  const modal = railsAreModal();
  for (const rail of [meetingSidebar, chatRail]) {
    if (!rail) continue;
    rail.setAttribute("role", modal ? "dialog" : "complementary");
    if (modal) rail.setAttribute("aria-modal", "true");
    else rail.removeAttribute("aria-modal");
  }
  for (const trigger of [participantsButton, more, mobilePeople]) {
    if (!trigger) continue;
    if (modal) trigger.setAttribute("aria-haspopup", "dialog");
    else trigger.removeAttribute("aria-haspopup");
  }
}
syncRailModality();
overlayRailQuery?.addEventListener?.("change", syncRailModality);

// Scratch collections reused by every layout pass so the per-pass tile lists
// and pinned set are not reallocated on each speaker change.
const pinnedFilmstripScratch = [];
const pinnedSetScratch = new Set();
const gridTileScratch = [];
const filmstripTileScratch = [];

// Fills out with the visible participant tiles that are direct children of
// container (an absent container yields an empty list).
function collectVisibleTiles(container, out) {
  out.length = 0;
  if (!container) return out;
  for (const child of container.children) {
    if (child.classList.contains("participant-tile") && !child.hidden) out.push(child);
  }
  return out;
}

// True when the last list.length children of container are exactly list, in
// order, so appending them again would not change the DOM.
function isTailInOrder(container, list) {
  if (!container) return false;
  const children = container.children;
  const start = children.length - list.length;
  if (start < 0) return false;
  return list.every((element, index) => children[start + index] === element.item);
}

function renderMeetingLayout() {
  if (!meetingLayoutHost) return;
  selfFloatRenderPending = false;
  const mode = currentMeetingLayoutMode();
  if (meetingLayoutHost.dataset.layoutMode !== mode) meetingLayoutHost.dataset.layoutMode = mode;
  const participantsHidden = mode !== "grid";
  if (participants.hidden !== participantsHidden) participants.hidden = participantsHidden;
  const pinnedLayoutHidden = mode !== "pinned";
  if (pinnedLayout.hidden !== pinnedLayoutHidden) pinnedLayout.hidden = pinnedLayoutHidden;
  const visibleIDs = new Set(typeof visibleParticipantIds === "function"
    ? visibleParticipantIds(participantOrder, localParticipantID, meetingViewState.showSelfView, hiddenParticipantIDs)
    : participantOrder.filter((id) => !hiddenParticipantIDs.has(id)));
  const visible = [];
  const excluded = [];
  // The floating self tile is in neither list: CSS alone places it, and the
  // grid, the filmstrip and their counts hold the other tiles only.
  let floatingSelf;
  for (const id of participantOrder) {
    const element = participantElements.get(id);
    if (!element) continue;
    if (element.item.hidden || !visibleIDs.has(id)) excluded.push(element);
    else if (selfViewFloats && id === localParticipantID) floatingSelf = element;
    else visible.push(element);
  }
  // reorder=false skips the DOM move when the container already holds these
  // tiles in order; class toggles and video visibility still run per element.
  const append = (container, element, className = "", reorder = true) => {
    if (!container || !element) return;
    element.item.classList.toggle("is-layout-main", className === "main");
    // Re-appending a node that is already the container's last child is a
    // DOM move that invalidates layout; skip it. This render fires on every
    // speaker change, and each moved tile costs a layout pass.
    // Moving a tile to another list drops keyboard focus inside it to <body>;
    // it is handed back. Only looked up when the tile really moves.
    const moves = reorder && container.lastElementChild !== element.item;
    const refocus = moves && element.item.contains(document.activeElement) ? document.activeElement : undefined;
    if (reorder && container.lastElementChild !== element.item) container.append(element.item);
    if (refocus?.isConnected) refocus.focus({ preventScroll: true });
    updateParticipantVideoVisibility(element);
  };
  append(selfFloatLayer, floatingSelf);
  if (mode === "grid") {
    const gridInOrder = isTailInOrder(participants, visible);
    visible.forEach((element) => append(participants, element, "", !gridInOrder));
  } else if (mode === "pinned") {
    const pinned = pinnedParticipantIDs
      .map((participantID) => participantElements.get(participantID))
      .filter(Boolean);
    setStylePropertyIfChanged(pinnedMain, "--pinned-count", String(Math.max(1, pinned.length)));
    const pinnedCount = String(pinned.length);
    if (pinnedLayout.dataset.pinnedCount !== pinnedCount) pinnedLayout.dataset.pinnedCount = pinnedCount;
    const unpinnedCount = String(Math.max(0, visible.length - pinned.length));
    if (pinnedLayout.dataset.unpinnedCount !== unpinnedCount) pinnedLayout.dataset.unpinnedCount = unpinnedCount;
    const pinnedMainInOrder = isTailInOrder(pinnedMain, pinned);
    pinned.forEach((element) => append(pinnedMain, element, "main", !pinnedMainInOrder));
    const pinnedSet = pinnedSetScratch;
    pinnedSet.clear();
    for (const element of pinned) pinnedSet.add(element);
    const filmstrip = pinnedFilmstripScratch;
    filmstrip.length = 0;
    for (const element of visible) {
      if (!pinnedSet.has(element)) filmstrip.push(element);
    }
    pinnedSet.clear();
    const filmstripInOrder = isTailInOrder(pinnedFilmstrip, filmstrip);
    filmstrip.forEach((element) => append(pinnedFilmstrip, element, "", !filmstripInOrder));
    filmstrip.length = 0;
  }
  const parkingInOrder = isTailInOrder(layoutParking, excluded);
  excluded.forEach((element) => append(layoutParking, element, "", !parkingInOrder));
  updateStageFocusState();
  positionParticipantMenu();
  requestParticipantLayout();
}

function requestParticipantLayout() {
  if (layoutFrame || typeof requestAnimationFrame !== "function") return;
  layoutFrame = requestAnimationFrame(() => {
    layoutFrame = undefined;
    updateParticipantLayout();
  });
}

// setStylePropertyIfChanged avoids restyling the grid when a layout pass
// computes the same values; the write-then-measure cycle was forcing a full
// relayout on every speaker change.
function setStylePropertyIfChanged(element, name, value) {
  if (element.style.getPropertyValue(name) === value) return;
  element.style.setProperty(name, value);
}

// Counts the tiles whose camera is on (or briefly paused) and sends a picture
// of the given shape. A camera that is off says nothing about the shape.
function countCameraShape(items, shape) {
  let count = 0;
  for (const { dataset } of items) {
    if (dataset.videoShape === shape && (dataset.camera === "on" || dataset.camera === "paused")) count += 1;
  }
  return count;
}

function updateParticipantLayout() {
  if (!participants) return;
  const mode = currentMeetingLayoutMode();
  const layoutContainer = mode === "grid" ? participants : pinnedMain;
  if (!layoutContainer || layoutContainer.hidden) return;
  const visibleItems = collectVisibleTiles(layoutContainer, gridTileScratch);
  const filmstripContainer = mode === "pinned" ? pinnedFilmstrip : null;
  const filmstripItems = collectVisibleTiles(filmstripContainer, filmstripTileScratch);

  if (filmstripContainer && typeof chooseParticipantLayout === "function") {
    const filmstripBounds = filmstripContainer.getBoundingClientRect();
    const isMobilePinned = mode === "pinned" && Boolean(mobileLayoutQuery?.matches);
    if (mode === "pinned" && typeof chooseParticipantLayout === "function") {
      const gridLayout = chooseParticipantLayout({
        width: filmstripBounds.width,
        height: filmstripBounds.height,
        count: filmstripItems.length,
        gap: parseFloat(getComputedStyle(filmstripContainer).gap) || 12,
        minTileWidth: isMobilePinned ? 104 : 132,
        minTileHeight: isMobilePinned ? 58 : 74,
        maxTileWidth: 420
      });
      setStylePropertyIfChanged(filmstripContainer, "--filmstrip-columns", String(Math.max(1, gridLayout.columns)));
      setStylePropertyIfChanged(filmstripContainer, "--filmstrip-rows", String(Math.max(1, gridLayout.rows)));
      setStylePropertyIfChanged(filmstripContainer, "--filmstrip-tile-width", `${Math.floor(gridLayout.tileWidth)}px`);
      setStylePropertyIfChanged(filmstripContainer, "--filmstrip-tile-height", `${Math.floor(gridLayout.tileHeight)}px`);
      const isDebugThreeOnePinnedDesktop = meetingLayoutHost?.dataset.debugMode === "3" &&
        pinnedLayout?.dataset.pinnedCount === "1" && !isMobilePinned;
      if (isDebugThreeOnePinnedDesktop) {
        setStylePropertyIfChanged(filmstripContainer, "--filmstrip-columns", String(Math.max(1, filmstripItems.length)));
        setStylePropertyIfChanged(filmstripContainer, "--filmstrip-rows", "1");
      }
      if (filmstripContainer.dataset.overflow !== "false") filmstripContainer.dataset.overflow = "false";
    }
    if (mode === "pinned") {
      meetingLayoutHost?.style.removeProperty("--self-float-cell");
      positionParticipantMenu();
      return;
    }
  }

  if (visibleItems.length === 0) {
    participants.style.removeProperty("--tile-width");
    participants.style.removeProperty("--tile-height");
    meetingLayoutHost?.style.removeProperty("--self-float-cell");
    return;
  }
  const bounds = layoutContainer.getBoundingClientRect();
  if (bounds.width <= 0 || bounds.height <= 0 || typeof chooseParticipantLayout !== "function") return;
  const computed = getComputedStyle(participants);
  const rowGap = parseFloat(computed.rowGap);
  const phonePairs = mobileLayoutQuery?.matches && mode === "grid"
    ? choosePhonePairLayout({
      width: bounds.width,
      height: bounds.height,
      count: visibleItems.length,
      gap: Number.isFinite(rowGap) ? rowGap : 8,
      portraitCameras: countCameraShape(visibleItems, "portrait"),
      landscapeCameras: countCameraShape(visibleItems, "landscape")
    }) : null;
  const layout = phonePairs || chooseParticipantLayout({
    width: bounds.width,
    height: bounds.height,
    count: visibleItems.length,
    gap: Number.isFinite(rowGap) ? rowGap : 12,
    preferredColumns: preferredLayoutColumns,
    maxColumns: 0,
    minTileWidth: Math.min(180, Math.max(160, bounds.width / 2.6)),
    minTileHeight: 82,
    maxTileWidth: window.innerWidth > 1400 ? 1000 : 720
  });
  preferredLayoutColumns = layout.columns;
  setStylePropertyIfChanged(layoutContainer, "--tile-width", `${Math.floor(layout.tileWidth)}px`);
  setStylePropertyIfChanged(layoutContainer, "--tile-height", `${Math.floor(layout.tileHeight)}px`);
  setStylePropertyIfChanged(layoutContainer, "--layout-columns", String(layout.columns));
  setStylePropertyIfChanged(layoutContainer, "--layout-rows", String(layout.rows));
  // The floating self-view, a sibling of the grid, keeps to a share of a tile.
  if (meetingLayoutHost) setStylePropertyIfChanged(meetingLayoutHost, "--self-float-cell", `${Math.floor(layout.tileWidth)}px`);
  const pairs = String(Boolean(phonePairs));
  if (participants.dataset.phonePairs !== pairs) participants.dataset.phonePairs = pairs;
  if (participants.dataset.columns !== String(layout.columns)) {
    participants.dataset.columns = String(layout.columns);
  }
  if (participants.dataset.rows !== String(layout.rows)) {
    participants.dataset.rows = String(layout.rows);
  }
  positionParticipantMenu();
}

if (typeof ResizeObserver !== "undefined" && stagePanel) {
  participantResizeObserver = new ResizeObserver(requestParticipantLayout);
  participantResizeObserver.observe(stagePanel);
  // Tiles change shape with the grid; the camera's fit follows the tile.
  tileFitObserver = new ResizeObserver((entries) => {
    entries.forEach((entry) => {
      const element = participantElements.get(entry.target.dataset.participantId);
      if (element?.item !== entry.target) return;
      element.fitBox = { width: entry.contentRect.width, height: entry.contentRect.height };
      updateCameraVideoFit(element);
    });
  });
}

// Camera video fills its tile (object-fit: cover) while the camera and tile
// shapes are close. When cover would hide a large part of the picture (a 4:3
// webcam, an upright phone, a tile stretched by the grid) the tile shows the
// whole picture instead (video-fit.js, data-video-fit in style.css).
// The tile size comes from tileFitObserver, so the frequent visibility
// updates never force a layout read.
function updateCameraVideoFit(element) {
  if (!element?.item || !element.cameraVideo || typeof chooseVideoFit !== "function") return;
  const box = element.fitBox ?? { width: element.item.clientWidth, height: element.item.clientHeight };
  const current = element.item.dataset.videoFit;
  // The floating self-view takes the camera's orientation (style.css). A
  // near-square picture names neither, and the tile follows the viewport.
  const { videoWidth, videoHeight } = element.cameraVideo;
  if (videoWidth > 0 && videoHeight > 0) {
    const shape = videoHeight > videoWidth * 1.1 ? "portrait" : videoWidth > videoHeight * 1.1 ? "landscape" : "";
    if ((element.item.dataset.videoShape || "") !== shape) {
      if (shape) element.item.dataset.videoShape = shape;
      else delete element.item.dataset.videoShape;
      // The phone grid depends on which way the cameras are held.
      requestParticipantLayout();
    }
  }
  const fit = chooseVideoFit({
    videoWidth: element.cameraVideo.videoWidth,
    videoHeight: element.cameraVideo.videoHeight,
    boxWidth: box.width,
    boxHeight: box.height,
    current
  });
  if (current !== fit) element.item.dataset.videoFit = fit;
}

function remoteParticipantCount() {
  let count = 0;
  participantElements.forEach((_, participantID) => {
    if (participantID !== localParticipantID) count += 1;
  });
  return count;
}

function raisedHandCount() {
  let count = 0;
  participantElements.forEach((element) => {
    if (element.item.dataset.handRaised === "true") count += 1;
  });
  return count;
}

function normalizeRaisedHandOrders() {
  const raised = [...participantElements.values()]
    .filter((element) => element.item.dataset.handRaised === "true")
    .sort((left, right) => {
      const orderDifference = (Number(left.item.dataset.handOrder) || 0) -
        (Number(right.item.dataset.handOrder) || 0);
      if (orderDifference !== 0) return orderDifference;
      return participantOrder.indexOf(left.item.dataset.participantId) -
        participantOrder.indexOf(right.item.dataset.participantId);
    });
  raised.forEach((element, index) => {
    element.item.dataset.handOrder = String(index + 1);
  });
}

function updateRaisedHandsUI() {
  const count = raisedHandCount();
  participantElements.forEach((element) => {
    const raised = element.item.dataset.handRaised === "true";
    const order = Number(element.item.dataset.handOrder) || 0;
    element.item.classList.toggle("has-raised-hand", raised);
    if (!raised) element.item.classList.remove("hand-just-raised");
    if (element.handIndicator) {
      element.handIndicator.hidden = !raised;
      element.handIndicator.setAttribute("aria-label", raised
        ? `${element.name.textContent} has raised their hand${count > 1 && order > 0 ? `, number ${order}` : ""}`
        : `${element.name.textContent} has not raised their hand`);
    }
    if (element.handOrder) {
      element.handOrder.hidden = !raised || count < 2 || order < 1;
      element.handOrder.textContent = order > 0 ? `#${order}` : "";
    }
    updateParticipantAriaLabel(element);
  });
  const local = participantElements.get(localParticipantID);
  const raised = local?.item.dataset.handRaised === "true";
  if (raiseHand) {
    // aria-disabled, not disabled: disabling the focused button would drop
    // keyboard focus; the click handler ignores presses while pending.
    raiseHand.setAttribute("aria-disabled", String(pendingHandState !== undefined));
    raiseHand.setAttribute("aria-pressed", String(raised));
    // The accessible name is built from the visible label, so it changes first.
    const label = raiseHand.querySelector("[data-control-label]");
    if (label) label.textContent = raised ? "Lower hand" : "Raise hand";
    updateControlLabel(raiseHand, raised ? "Lower hand" : "Raise hand");
  }
  // The header and the People button carry the number of raised hands, so a
  // hand on another page or behind a pinned tile still shows somewhere.
  for (const target of [participantCount, participantsButton]) {
    if (!target) continue;
    if (count > 0) target.dataset.raisedHands = String(count);
    else delete target.dataset.raisedHands;
  }
}

// A hand going up is pointed out once, when it happens: the tile's badge waves
// for a moment and, for someone else's hand, the screen-reader status line
// names them. No toast: the header and People counts already show it to the
// eye. Hands already up when the roster arrives are drawn raised without either.
const HAND_RAISE_ATTENTION_MS = 2600;
function noteHandRaised(element, participantID) {
  const item = element.item;
  item.classList.add("hand-just-raised");
  clearTimeout(element.handAttentionTimer);
  element.handAttentionTimer = setTimeout(() => {
    item.classList.remove("hand-just-raised");
  }, HAND_RAISE_ATTENTION_MS);
  if (participantID === localParticipantID) return;
  if (participantFocusStatus) participantFocusStatus.textContent =
    `${element.name.textContent || "Someone"} raised their hand`;
}

function acceptHandStateVersion(message) {
  const version = Number(message.hand_version);
  if (!Number.isFinite(version) || version <= 0) return true;
  const newest = handStateVersions.get(message.participant_id);
  if (newest !== undefined && version < newest) return false;
  handStateVersions.set(message.participant_id, version);
  return true;
}

function updateParticipantHandState(message) {
  if (!acceptHandStateVersion(message)) return;
  const element = participantElements.get(message.participant_id);
  if (!element) return;
  const raised = message.hand_raised === true;
  const wasRaised = element.item.dataset.handRaised === "true";
  element.item.dataset.handRaised = String(raised);
  element.item.dataset.handOrder = raised ? String(Number(message.hand_order) || 0) : "0";
  if (message.participant_id === localParticipantID && pendingHandState === raised) {
    pendingHandState = undefined;
  }
  if (raised && !wasRaised) noteHandRaised(element, message.participant_id);
  updateRaisedHandsUI();
  renderPeopleList();
}

function participantCameraLabel(element) {
  if (!element?.item) return "unknown";
  const cameraState = element.item.dataset.camera || "unknown";
  if (cameraState === "on" && !element.item.classList.contains("is-local") && !receiveVideoEnabled) {
    return "incoming video off";
  }
  if (cameraState === "on" && incomingShedCameraIDs.has(element.item.dataset.participantId)) return "video paused";
  if (cameraState === "paused") return "video paused";
  return cameraState;
}

function updateParticipantTileState(element) {
  if (!element?.state) return;
  const cameraState = element.item.dataset.camera || "unknown";
  const connectionState = element.item.dataset.connection || "connected";
  let label = "";
  if (connectionState === "left") label = "Participant left";
  else if (connectionState === "disconnected" || connectionState === "reconnecting") label = "Reconnecting…";
  else if (cameraState === "paused") label = "Video paused to protect audio";
  else if (cameraState === "on" && !element.item.classList.contains("is-local") && !receiveVideoEnabled) {
    label = "Incoming video off for you";
  } else if (cameraState === "on" && incomingShedCameraIDs.has(element.item.dataset.participantId)) {
    label = "Video paused: your connection";
  } else if (cameraState === "off" && element.item.dataset.participantId !== screenShareOwner) {
    label = "Camera off";
  } else if (cameraState === "unknown") {
    label = "Connecting…";
  }
  if (!pageTextIs(element.state, label)) element.state.textContent = label;
  if (element.state.hidden !== !label) element.state.hidden = !label;
}

let peopleListSignature = "";
// Each People row's upload lines (camera, screen, microphone), refreshed in
// place by updatePeopleMedia so the per-second rates never rebuild the list.
const peopleMediaNodes = new Map();
const peopleMediaKeys = new Map();

function peopleListVisible() {
  return meetingViewState.openPanel === "people" && meeting.classList.contains("sidebar-open");
}

// This participant's publish report for the next network_state, or
// undefined (left out) when nothing worth telling the room changed.
function takePublishReport(now) {
  if (!mediaProfile || socket !== publishAdmittedSocket) return undefined;
  const report = mediaProfile.publishReport(localPublishStats);
  if (lastSentPublishSocket === socket &&
    !mediaProfile.publishReportChanged(lastSentPublish, report, now - lastSentPublishAt)) {
    return undefined;
  }
  lastSentPublish = report;
  lastSentPublishAt = now;
  lastSentPublishSocket = socket;
  return report;
}

// Tells the server whether the People panel is open, so it sends the
// others' uploads only while they can be seen. A new socket starts closed.
function syncPublishStatsSubscription() {
  if (!(socket?.readyState === WebSocket.OPEN && localParticipantID) || socket !== publishAdmittedSocket) return;
  const open = peopleListVisible();
  if ((publishStatsSubscribedSocket === socket) === open) return;
  sendPublishStatsSubscription(open);
}

function sendPublishStatsSubscription(open) {
  socket.send(JSON.stringify({ version: 1, type: "publish_stats_subscription", subscribed: open }));
  publishStatsSubscribedSocket = open ? socket : null;
  // What was relayed before may be stale; the server sends everyone's
  // current uploads in reply.
  if (open) {
    remotePublishStats.clear();
    remoteRoundTrips.clear();
  }
}

// Requests the app sends on its own; their errors are recovered or retried
// in code and are not news to the user mid-meeting.
const backgroundErrorRequests = new Set([
  "offer", "answer", "candidate", "ice_restart",
  "publish_stats_subscription", "set_video_subscriptions"
]);

// Called for each error the server answers. A rate-limited subscription was
// not recorded by the server, so forget the recorded state and re-send the
// current People panel state once, after a short delay.
function notePublishStatsRefused(message) {
  if (message.request_type !== "publish_stats_subscription" || message.code !== "room_state_rate_limited") return;
  publishStatsSubscribedSocket = null;
  if (publishStatsRetryTimer !== undefined) return;
  const retrySocket = socket;
  publishStatsRetryTimer = setTimeout(() => {
    publishStatsRetryTimer = undefined;
    if (socket !== retrySocket || socket?.readyState !== WebSocket.OPEN || !localParticipantID || socket !== publishAdmittedSocket) return;
    sendPublishStatsSubscription(peopleListVisible());
  }, 1000);
}

function peopleMediaLine(line) {
  const item = document.createElement("div");
  item.className = `people-list__stream people-list__stream--${line.kind}${line.off ? " is-off" : ""}`;
  const title = document.createElement("span");
  title.className = "people-list__stream-title";
  title.textContent = line.title;
  const rate = document.createElement("span");
  rate.className = "people-list__stream-rate";
  const arrow = document.createElement("span");
  arrow.setAttribute("aria-hidden", "true");
  arrow.textContent = "↑ ";
  const spoken = document.createElement("span");
  spoken.className = "sr-only";
  spoken.textContent = "uploading ";
  // A camera that is off or a muted microphone says so in place of a rate.
  if (line.off || line.kind === "delay") rate.append(line.rate);
  else rate.append(arrow, spoken, line.rate);
  const detail = document.createElement("span");
  detail.className = "people-list__stream-detail";
  detail.textContent = line.detail;
  item.append(title, rate, detail);
  return item;
}

// Fills each People row with what that participant uploads: the local row
// from this browser's own senders, the others from their relayed reports,
// each with the estimated delay it is heard at here.
// Only while the panel is open; opening it calls this again.
function updatePeopleMedia() {
  if (!mediaProfile || peopleMediaNodes.size === 0 || !peopleListVisible()) return;
  const local = localPublishStats ? mediaProfile.normalizePublishStats(mediaProfile.publishReport(localPublishStats)) : null;
  const now = Date.now();
  peopleMediaNodes.forEach((node, participantID) => {
    const isLocal = participantID === localParticipantID;
    const element = participantElements.get(participantID);
    const connection = element?.item.dataset.connection;
    let lines = connection === "left" || connection === "reconnecting"
      ? []
      : mediaProfile.describePublishStats(isLocal ? local : remotePublishStats.get(participantID));
    // A relayed screen line outlives the share by up to one report.
    if (!isLocal && screenShareOwner !== participantID) lines = lines.filter((line) => line.kind !== "screen");
    const delay = isLocal || connection === "left" || connection === "reconnecting"
      ? null
      : participantDelay?.delayLine(delayMeter.estimate(participantID, pathRTTHold?.rttMs, remoteRoundTrips.get(participantID), now));
    if (delay) lines = [delay, ...lines];
    const key = lines.map((line) => `${line.kind}\u0001${line.detail}\u0001${line.rate}\u0001${line.off ? 1 : 0}`).join("\u0002");
    if (peopleMediaKeys.get(participantID) === key) return;
    peopleMediaKeys.set(participantID, key);
    node.replaceChildren(...lines.map(peopleMediaLine));
    node.hidden = lines.length === 0;
  });
}

function renderPeopleList() {
  if (!peopleList || !peopleListVisible()) return;
  // The list rebuilds from hot paths (media state, connection state, hands);
  // skip the DOM rebuild when nothing it renders has changed.
  let signature = "";
  participantElements.forEach((element, participantID) => {
    if (signature !== "") signature += "|";
    signature += `${participantID}:${element.name.textContent}:${participantID === localParticipantID ? 1 : 0}:` +
      `${element.item.dataset.connection || ""}:${element.item.dataset.mic || ""}:${element.item.dataset.camera || ""}:` +
      `${element.item.dataset.quality || ""}:${element.item.dataset.handRaised || ""}:${element.item.dataset.handOrder || ""}:` +
      `${receiveVideoEnabled ? 1 : 0}:${hiddenParticipantIDs.has(participantID) ? 1 : 0}`;
  });
  if (signature === peopleListSignature) return;
  peopleListSignature = signature;
  // The rebuild destroys a focused "Show tile" button; focus returns to the
  // same participant's button, or to the list once that tile is shown.
  const refocusParticipantID = peopleList.contains(document.activeElement)
    ? document.activeElement.closest?.('[data-action="show-tile"]')?.dataset.participantId
    : undefined;
  let refocusTarget = refocusParticipantID === undefined ? undefined : peopleList;
  peopleList.replaceChildren();
  peopleMediaNodes.clear();
  peopleMediaKeys.clear();
  const raisedCount = raisedHandCount();
  participantElements.forEach((element, participantID) => {
    const row = document.createElement("li");
    row.className = "people-list__item";
    const name = document.createElement("span");
    name.className = "people-list__name";
    name.textContent = element.name.textContent;
    if (participantID === localParticipantID) {
      const you = document.createElement("small");
      you.textContent = "You";
      name.append(" ", you);
    }
    const state = document.createElement("span");
    state.className = "people-list__state";
    const cameraState = participantCameraLabel(element);
    const handRaised = element.item.dataset.handRaised === "true";
    const handOrder = Number(element.item.dataset.handOrder) || 0;
    const baseState = element.item.dataset.connection === "left" ? "Left" :
      element.item.dataset.connection === "disconnected" || element.item.dataset.connection === "reconnecting" ? "Reconnecting" :
        element.item.dataset.mic === "off" ? "Muted" :
          cameraState === "incoming video off" ? "Incoming video off" :
            cameraState === "video paused" ? "Video paused" :
              cameraState === "off" ? "Camera off" :
                cameraState === "unknown" ? "Connecting" : "Connected";
    state.textContent = handRaised
      ? `${baseState}, Hand raised${raisedCount > 1 && handOrder > 0 ? ` #${handOrder}` : ""}`
      : baseState;
    row.classList.toggle("is-hand-raised", handRaised);
    // The same initials the tile shows, so a name in the list is easy to
    // match with its tile.
    const avatar = document.createElement("span");
    avatar.className = "people-list__avatar";
    avatar.textContent = initialsFor(element.name.textContent);
    avatar.setAttribute("aria-hidden", "true");
    row.append(avatar, name, state);
    if (hiddenParticipantIDs.has(participantID)) {
      const showTile = document.createElement("button");
      showTile.type = "button";
      showTile.className = "text-button people-list__tile-action";
      showTile.dataset.action = "show-tile";
      showTile.dataset.participantId = participantID;
      showTile.textContent = "Show tile";
      showTile.setAttribute("aria-label", `Show ${element.name.textContent} tile`);
      if (participantID === refocusParticipantID) refocusTarget = showTile;
      row.append(showTile);
    }
    const media = document.createElement("div");
    media.className = "people-list__media";
    media.hidden = true;
    row.append(media);
    peopleMediaNodes.set(participantID, media);
    peopleList.append(row);
  });
  if (peopleCount) peopleCount.textContent = String(participantElements.size);
  if (refocusTarget === peopleList) peopleList.tabIndex = -1;
  refocusTarget?.focus({ preventScroll: true });
  updatePeopleMedia();
}

function updateParticipantCount() {
  const count = participantElements.size;
  const pinsChanged = syncAutomaticParticipantPin();
  updateParticipantPagination();
  if (pinsChanged) renderMeetingLayout();
  if (participantCount) participantCount.textContent = `${count} participant${count === 1 ? "" : "s"}`;
  if (participantCountBadge) {
    participantCountBadge.textContent = String(count);
    updateControlLabel(participantsButton, participantsButtonLabel());
  }
  renderPeopleList();
}

function syncAutomaticParticipantPin() {
  const next = reconcileAutomaticParticipantPin({
    pinnedParticipantIds: pinnedParticipantIDs,
    participantIds: [...participantElements.keys()],
    localParticipantId: localParticipantID,
    automaticParticipantId: automaticPinnedParticipantID,
    dismissedPairKey: automaticPinDismissedPairKey,
    hiddenParticipantIds: [...hiddenParticipantIDs]
  });
  automaticPinnedParticipantID = next.automaticParticipantId;
  automaticPinDismissedPairKey = next.dismissedPairKey;
  if (next.pinnedParticipantIds.join("\u0000") === pinnedParticipantIDs.join("\u0000")) return;

  pinnedParticipantIDs = next.pinnedParticipantIds;
  meetingViewState.pinnedParticipantIds = [...pinnedParticipantIDs];
  participantElements.forEach((element, participantID) => {
    element.item.classList.toggle("is-pinned", pinnedParticipantIDs.includes(participantID));
    updateParticipantAriaLabel(element);
  });
  participants.classList.toggle("has-pinned", pinnedParticipantIDs.length > 0);
  participants.dataset.pinned = pinnedParticipantIDs.length > 0 ? "true" : "false";
  return true;
}

function updateParticipantAriaLabel(element) {
  if (!element?.item) return;
  const cameraState = participantCameraLabel(element) +
    (element.item.dataset.videoStalled === "true" ? ", video stalled" : "");
  const microphoneState = element.item.dataset.mic || "unknown";
  const qualityState = participantQualityLabels[element.item.dataset.quality] || "unknown";
  const pinnedState = element.item.classList.contains("is-pinned") ? " Pinned." : "";
  const localState = element.item.classList.contains("is-local") ? " (You)" : "";
  // The key hint is only true while the local tile floats over the stage
  // (updateSelfViewFloat) and is not expanded to the whole stage.
  const selfView = element.item.classList.contains("is-floating-self") &&
    !element.item.classList.contains("is-stage-focused")
    ? " Self-view. Use arrow keys to move it, plus and minus to resize it."
    : "";
  const raisedHand = element.item.dataset.handRaised === "true";
  const handOrder = Number(element.item.dataset.handOrder) || 0;
  const handState = raisedHand
    ? ` Hand raised${raisedHandCount() > 1 && handOrder > 0 ? `, queue position ${handOrder}` : ""}.`
    : " Hand not raised.";
  const label = `${element.name.textContent}${localState}: camera ${cameraState}; microphone ${microphoneState}; ` +
    `connection quality ${qualityState}.${handState}${pinnedState}${selfView}`;
  if (!pageAttributeIs(element.item, "aria-label", label)) element.item.setAttribute("aria-label", label);
}

function updateParticipantVideoVisibility(element) {
  if (!element?.item) return;
  const videoOn = element.item.dataset.camera === "on";
  const isLocal = element.item.classList.contains("is-local");
  // A camera shed for this participant's own download is not received.
  const receiving = isLocal || (receiveVideoEnabled && !incomingShedCameraIDs.has(element.item.dataset.participantId));
  const hasCameraTrack = videoOn && receiving &&
    Boolean(element.cameraVideo?.srcObject?.getVideoTracks?.()
      .some((track) => track.readyState !== "ended"));
  const visible = videoOn && hasCameraTrack && receiving;
  // A stalled remote camera keeps playing (pausing it could stop decoding, and
  // the stall would never clear). It is only hidden visually via CSS, with the
  // avatar shown over it, so the avatar's hidden state ignores the video.
  const stalled = videoOn && element.item.dataset.videoStalled === "true";
  const hasScreen = Boolean(element.screenVideo?.srcObject) && element.item.dataset.sharing === "true";
  const screenMain = hasScreen;
  element.item.classList.toggle("is-screen-main", screenMain);
  const receiveVideo = String(visible);
  if (element.item.dataset.receiveVideo !== receiveVideo) element.item.dataset.receiveVideo = receiveVideo;
  const avatarHidden = Boolean((visible && !stalled) || hasScreen);
  if (element.avatar.hidden !== avatarHidden) element.avatar.hidden = avatarHidden;
  const cameraHidden = Boolean(!visible || screenMain);
  if (element.cameraVideo.hidden !== cameraHidden) element.cameraVideo.hidden = cameraHidden;
  if (element.screenVideo.hidden !== !hasScreen) element.screenVideo.hidden = !hasScreen;
  // play()/pause() churn runs several times per second per tile during
  // active conversation; only touch the elements when the state changed.
  if (visible && !screenMain) {
    if (element.cameraVideo.paused) element.cameraVideo.play().catch(() => {});
  } else if (!element.cameraVideo.paused) element.cameraVideo.pause();
  if (hasScreen) {
    if (element.screenVideo.paused) element.screenVideo.play().catch(() => {});
  } else if (!element.screenVideo.paused) element.screenVideo.pause();
  if (visible && !screenMain) updateCameraVideoFit(element);
  updateParticipantTileState(element);
}

// Per remote participant: the camera frames decoded at the last stats sample
// and when that count last moved. Feeds the "Video stalled" flag.
const cameraDecodeProgress = new Map();

function setVideoStalled(element, stalled) {
  if (!element?.item) return;
  const value = String(stalled);
  if (element.item.dataset.videoStalled === value) return;
  element.item.dataset.videoStalled = value;
  if (element.stalledChip) element.stalledChip.hidden = !stalled;
  updateParticipantVideoVisibility(element);
  updateParticipantAriaLabel(element);
}

// This client's own link state (the local tile's connection badge). Remote
// windows are not judged while it is down.
function localConnectionIsUp() {
  return isLinkUp(participantElements.get(localParticipantID)?.item.dataset.connection);
}

// Whether this client takes a remote tile's video: the same predicate that
// builds the subscription list (not paged out, or hidden by the user but still
// subscribed) and the incoming-video toggle.
function remoteVideoSubscribed(element, participantID) {
  return receiveVideoEnabled && (!element.item.hidden || hiddenParticipantIDs.has(participantID));
}

// Runs once per stats sample. framesDecodedByParticipant maps each remote
// participant to the sum of framesDecoded over its inbound camera tracks; a
// count that changes in either direction (a new track starts over) counts as
// progress.
function updateCameraStallState(framesDecodedByParticipant, nowMs) {
  const linkUp = localConnectionIsUp();
  participantElements.forEach((element, participantID) => {
    if (participantID === localParticipantID) return;
    // While this client's own link is down nobody's frames decode, so no
    // remote camera can be judged stalled.
    const active = linkUp && element.item.dataset.camera === "on" &&
      element.item.dataset.receiveVideo === "true" && remoteVideoSubscribed(element, participantID);
    const { progress, stalled } = nextDecodeProgress(cameraDecodeProgress.get(participantID),
      framesDecodedByParticipant.get(participantID), nowMs, active);
    if (progress) cameraDecodeProgress.set(participantID, progress);
    else cameraDecodeProgress.delete(participantID);
    setVideoStalled(element, stalled);
  });
  for (const participantID of cameraDecodeProgress.keys()) {
    if (!participantElements.has(participantID)) cameraDecodeProgress.delete(participantID);
  }
}

function updateParticipantPagination() {
  if (!participants) return;
  const remoteEntries = [...participantElements.entries()]
    .filter(([participantID]) => participantID !== localParticipantID && !hiddenParticipantIDs.has(participantID));
  const pageCount = Math.max(1, Math.ceil(remoteEntries.length / participantPageSize));
  if (!screenShareOwner) revealedScreenShareOwner = undefined;
  if (screenShareOwner && screenShareOwner !== revealedScreenShareOwner && remoteEntries.length > participantPageSize) {
    const ownerIndex = remoteEntries.findIndex(([participantID]) => participantID === screenShareOwner);
    if (ownerIndex >= 0) {
      revealedScreenShareOwner = screenShareOwner;
      participantPage = Math.floor(ownerIndex / participantPageSize);
    }
  }
  const pinnedRemoteIndexes = pinnedParticipantIDs
    .filter((participantID) => participantID !== localParticipantID)
    .map((participantID) => remoteEntries.findIndex(([id]) => id === participantID))
    .filter((index) => index >= 0);
  const pinnedKey = pinnedParticipantIDs.join("\n");
  const pinnedChanged = pinnedKey !== revealedPinnedKey;
  revealedPinnedKey = pinnedKey;
  if (pinnedChanged && pinnedRemoteIndexes.length > 0 && remoteEntries.length > participantPageSize) {
    const firstPinnedPage = Math.floor(pinnedRemoteIndexes[0] / participantPageSize);
    if (pinnedRemoteIndexes.some((index) => Math.floor(index / participantPageSize) !== participantPage)) {
      participantPage = firstPinnedPage;
    }
  }
  participantPage = Math.min(Math.max(participantPage, 0), pageCount - 1);
  const first = participantPage * participantPageSize;
  const visibleEntries = remoteEntries.slice(first, first + participantPageSize);
  const visibleRemoteIDs = new Set(visibleEntries.map(([participantID]) => participantID));
  // Decided before the tile pass, which refreshes the aria labels that name it.
  const selfFloats = typeof updateSelfViewFloat === "function" && updateSelfViewFloat(remoteEntries.length > 0);
  if (typeof updateSelfViewRestore === "function") updateSelfViewRestore();
  participantElements.forEach((element, participantID) => {
    const localVisible = participantID === localParticipantID && selfViewVisible;
    const pinned = pinnedParticipantIDs.includes(participantID);
    const visible = localVisible || (participantID !== localParticipantID && !hiddenParticipantIDs.has(participantID) &&
      (remoteEntries.length === 0 || visibleRemoteIDs.has(participantID) || pinned));
    if (element.item.hidden !== !visible) element.item.hidden = !visible;
    if (!visible && participantID === focusedParticipantID) {
      element.item.classList.remove("is-focused");
      focusedParticipantID = undefined;
    }
    updateParticipantAriaLabel(element);
  });
  const visibleCount = [...participantElements.values()].filter((element) => !element.item.hidden).length;
  // data-count is the number of tiles in the grid or filmstrip; a floating
  // self tile is in neither.
  const countValue = String(visibleCount - (selfFloats ? 1 : 0));
  if (participants.dataset.count !== countValue) participants.dataset.count = countValue;
  const remoteCountValue = String(visibleEntries.length);
  if (participants.dataset.remoteCount !== remoteCountValue) participants.dataset.remoteCount = remoteCountValue;
  participants.classList.toggle("has-remote", remoteEntries.length > 0);
  const pinnedIsVisible = pinnedParticipantIDs.some((participantID) => {
    const element = participantElements.get(participantID);
    return element && !element.item.hidden;
  });
  participants.classList.toggle("has-pinned", pinnedIsVisible);
  const pinnedValue = pinnedIsVisible ? "true" : "false";
  if (participants.dataset.pinned !== pinnedValue) participants.dataset.pinned = pinnedValue;
  if (participantMenuOwner?.item.hidden) closeParticipantMenu(false);
  const paginated = remoteEntries.length > participantPageSize;
  // Reaching the first or last page disables the button just pressed, and
  // too few people hides the pager; hand keyboard focus to the other page
  // button, or to the grid, instead of dropping it.
  const focusedPageButton = [participantPagePrevious, participantPageNext]
    .find((button) => button && button === document.activeElement);
  if (participantPagination) participantPagination.hidden = !paginated;
  if (participantPageStatus) {
    participantPageStatus.textContent = paginated
      ? `Page ${participantPage + 1} of ${pageCount}; showing ${visibleEntries.length} participants`
      : "";
  }
  if (participantPagePrevious) participantPagePrevious.disabled = !paginated || participantPage === 0;
  if (participantPageNext) participantPageNext.disabled = !paginated || participantPage >= pageCount - 1;
  if (focusedPageButton?.disabled) {
    const otherPageButton = focusedPageButton === participantPagePrevious ? participantPageNext : participantPagePrevious;
    if (otherPageButton && !otherPageButton.disabled) otherPageButton.focus();
    else participants.focus({preventScroll: true});
  }
  requestParticipantLayout();
  const visibleCameraIDs = subscribedRemoteCameraIDs();
  sendVideoSubscriptions(receiveVideoEnabled ? visibleCameraIDs : []);
}

function setParticipantPage(delta) {
  participantPage += delta;
  updateParticipantPagination();
}

function markLocalParticipant(participantID) {
  const element = participantElements.get(participantID);
  if (!element) return;
  element.item.classList.add("is-local");
  if (element.youBadge) element.youBadge.hidden = false;
  element.item.tabIndex = 0;
  // "meeting.pipPosition" held a corner name before the tile could go anywhere.
  setSelfViewPosition(element.item,
    readStoredValue("meeting.selfViewPosition") || readStoredValue("meeting.pipPosition"), false);
  setSelfViewSize(element.item, readStoredValue("meeting.selfViewSize"), false);
  updateParticipantCount();
  updateRaisedHandsUI();
}

// Where the floating self-view sits and how large it is. Both stay on the
// local tile whether or not it floats (updateSelfViewFloat); the stylesheet
// places and sizes only the floating tile from them.
function selfViewPositionOf(item) {
  return normalizeSelfViewPosition(item.dataset.selfPosition);
}

function setSelfViewPosition(item, position, persist = true) {
  const normalized = normalizeSelfViewPosition(position);
  item.dataset.selfPosition = formatSelfViewPosition(normalized);
  item.style.setProperty("--self-float-x", String(normalized.x));
  item.style.setProperty("--self-float-y", String(normalized.y));
  if (persist) writeStoredValue("meeting.selfViewPosition", item.dataset.selfPosition);
}

function setSelfViewSize(item, size, persist = true) {
  const normalized = normalizeSelfViewSize(size);
  const changed = item.dataset.selfSize !== normalized;
  item.dataset.selfSize = normalized;
  if (!persist) return;
  writeStoredValue("meeting.selfViewSize", normalized);
  if (changed && participantFocusStatus) participantFocusStatus.textContent = `Self-view size: ${normalized}.`;
}

// The margin kept around the floating tile and the bands kept clear above and
// below it, as the stylesheet has them for the tile right now.
function selfViewMargins(item) {
  const style = getComputedStyle(item);
  const pixels = (name) => Number.parseFloat(style.getPropertyValue(name)) || 0;
  return {
    inset: pixels("--self-float-inset"),
    reserveTop: pixels("--self-float-reserve-top"),
    reserveBottom: pixels("--self-float-reserve-bottom")
  };
}

function closeParticipantMenu(restoreFocus = true) {
  cancelSelfTap();
  if (!participantMenu) return;
  const owner = participantMenuOwner;
  participantMenu.hidden = true;
  participantMenuOwner = undefined;
  if (!owner?.trigger) return;
  owner.trigger.setAttribute("aria-expanded", "false");
  if (!restoreFocus) return;
  if (owner.trigger.isConnected && !owner.item.hidden) owner.trigger.focus();
  else if (owner.participantID === localParticipantID) (participantsButton || more)?.focus();
}

function positionParticipantMenu() {
  if (!participantMenu || participantMenu.hidden || !participantMenuOwner?.trigger || !stagePanel) return;
  const stageBounds = stagePanel.getBoundingClientRect();
  const triggerBounds = participantMenuOwner.trigger.getBoundingClientRect();
  if (stageBounds.width <= 0 || stageBounds.height <= 0) return;
  const padding = 8;
  const menuWidth = participantMenu.offsetWidth;
  const menuHeight = participantMenu.offsetHeight;
  const triggerLeft = triggerBounds.left - stageBounds.left;
  const triggerTop = triggerBounds.top - stageBounds.top;
  let left = triggerLeft + triggerBounds.width - menuWidth;
  let top = triggerTop + triggerBounds.height + 6;
  const above = top + menuHeight > stageBounds.height - padding;
  if (above) top = triggerTop - menuHeight - 6;
  participantMenu.dataset.placement = above ? "above" : "below";
  // A tall trigger in the middle of the stage (the floating self-view, whose
  // whole tile is the trigger) leaves room neither below nor above: the menu
  // goes beside it instead of over it.
  if (above && top < padding) {
    const before = triggerLeft - menuWidth - 6;
    const after = triggerLeft + triggerBounds.width + 6;
    if (before >= padding) left = before;
    else if (after + menuWidth <= stageBounds.width - padding) left = after;
    if (before >= padding || after + menuWidth <= stageBounds.width - padding) {
      top = triggerTop;
      participantMenu.dataset.placement = "beside";
    } else if (stageBounds.height - (triggerTop + triggerBounds.height) > triggerTop) {
      // No room anywhere: the clamp below covers part of the tile, so take
      // the side with more free room to cover as little of it as possible.
      top = triggerTop + triggerBounds.height + 6;
      participantMenu.dataset.placement = "below";
    }
  }
  left = Math.max(padding, Math.min(left, stageBounds.width - menuWidth - padding));
  top = Math.max(padding, Math.min(top, stageBounds.height - menuHeight - padding));
  participantMenu.style.insetInlineStart = `${left}px`;
  participantMenu.style.insetBlockStart = `${top}px`;
}

function setPinnedParticipant(participantID, { userInitiated = false } = {}) {
  if (userInitiated) {
    automaticPinDismissedPairKey = participantPairKey([...participantElements.keys()], localParticipantID);
    automaticPinnedParticipantID = null;
    // The user chose the pin state now; a pending rejoin must not override it.
    pinnedBeforeLeave.clear();
  } else if (automaticPinnedParticipantID === participantID) {
    automaticPinnedParticipantID = null;
  }
  const validID = participantID && participantElements.has(participantID) &&
    (participantID !== localParticipantID || selfViewVisible) ? participantID : undefined;
  if (!validID) {
    // A hidden self-view only gives up its own pin; other pins stay.
    pinnedParticipantIDs = participantID === localParticipantID
      ? unpinParticipant(pinnedParticipantIDs, localParticipantID)
      : [];
  } else if (pinnedParticipantIDs.includes(validID)) {
    pinnedParticipantIDs = unpinParticipant(pinnedParticipantIDs, validID);
  } else {
    pinnedParticipantIDs = pinParticipant(pinnedParticipantIDs, validID, 2);
  }
  meetingViewState.pinnedParticipantIds = [...pinnedParticipantIDs];
  participantElements.forEach((element, currentID) => {
    element.item.classList.toggle("is-pinned", pinnedParticipantIDs.includes(currentID));
    updateParticipantAriaLabel(element);
  });
  participants.classList.toggle("has-pinned", pinnedParticipantIDs.length > 0);
  participants.dataset.pinned = pinnedParticipantIDs.length > 0 ? "true" : "false";
  updateParticipantPagination();
  renderMeetingLayout();
}

function setParticipantTileHidden(participantID, hidden) {
  const element = participantElements.get(participantID);
  if (!element || participantID === localParticipantID) return;
  const shouldHide = Boolean(hidden);
  if (hiddenParticipantIDs.has(participantID) === shouldHide) return;

  if (shouldHide) {
    hiddenParticipantIDs.add(participantID);
    // Hiding is a user choice about the pin as well; drop any pending rejoin restore.
    pinnedBeforeLeave.delete(participantID);
    if (pinnedParticipantIDs.includes(participantID)) {
      if (automaticPinnedParticipantID === participantID) {
        automaticPinDismissedPairKey = participantPairKey([...participantElements.keys()], localParticipantID);
        automaticPinnedParticipantID = null;
      }
      pinnedParticipantIDs = unpinParticipant(pinnedParticipantIDs, participantID);
      meetingViewState.pinnedParticipantIds = [...pinnedParticipantIDs];
      element.item.classList.remove("is-pinned");
      participants.classList.toggle("has-pinned", pinnedParticipantIDs.length > 0);
      participants.dataset.pinned = pinnedParticipantIDs.length > 0 ? "true" : "false";
    }
  } else {
    hiddenParticipantIDs.delete(participantID);
    const remoteIndex = [...participantElements.keys()]
      .filter((id) => id !== localParticipantID && !hiddenParticipantIDs.has(id))
      .indexOf(participantID);
    if (remoteIndex >= 0) participantPage = Math.floor(remoteIndex / participantPageSize);
  }

  updateParticipantPagination();
  renderMeetingLayout();
  renderPeopleList();
  const name = element.name.textContent || "Participant";
  if (participantFocusStatus) participantFocusStatus.textContent = shouldHide
    ? `${name}'s tile hidden for you.`
    : `${name}'s tile shown.`;
  if (shouldHide) participantsButton?.focus();
  else element.item.querySelector(".participant-menu-trigger")?.focus();
}

function openParticipantMenu(participantID, trigger) {
  const element = participantElements.get(participantID);
  if (!element || !participantMenu || !participantMenuStageFocus || !participantMenuPin ||
      !participantMenuHideTile || !participantMenuSelfView) return;
  cancelSelfTap();
  if (participantMenuOwner?.trigger === trigger) {
    closeParticipantMenu(false);
    return;
  }
  closeParticipantMenu(false);
  participantMenuOwner = { participantID, trigger, item: element.item };
  participantMenu.setAttribute("aria-label", `${element.name.textContent} actions`);
  // The local tile's items are named for what they act on: the self-view,
  // and its menu has its own look (style.css, data-variant).
  const isSelf = participantID === localParticipantID;
  participantMenu.dataset.variant = isSelf ? "self-view" : "participant";
  if (isSelf) {
    participantMenu.dataset.selfShape = element.item.clientHeight > element.item.clientWidth ? "portrait" : "landscape";
  } else {
    delete participantMenu.dataset.selfShape;
  }
  const floatingSelf = element.item.classList.contains("is-floating-self") &&
    !element.item.classList.contains("is-stage-focused");
  participantMenuStageFocus.textContent = stageFocusParticipantID === participantID
    ? "Exit expanded view" : "Expand tile";
  // data-state picks the icon of an item whose action flips (style.css).
  participantMenuStageFocus.dataset.state = stageFocusParticipantID === participantID ? "on" : "off";
  participantMenuPin.dataset.state = pinnedParticipantIDs.includes(participantID) ? "on" : "off";
  participantMenuHideTile.dataset.state = hiddenParticipantIDs.has(participantID) ? "on" : "off";
  // The self-view is never expanded (setStageFocusParticipant).
  participantMenuStageFocus.hidden = isSelf;
  if (isSelf) {
    participantMenuPin.textContent = pinnedParticipantIDs.includes(participantID)
      ? "Unpin from stage" : "Pin to stage";
  } else {
    participantMenuPin.textContent = pinnedParticipantIDs.includes(participantID)
      ? "Unpin participant" : "Pin participant";
  }
  participantMenuHideTile.hidden = participantID === localParticipantID;
  participantMenuHideTile.textContent = hiddenParticipantIDs.has(participantID) ? "Show tile" : "Hide tile";
  participantMenuSelfView.hidden = participantID !== localParticipantID;
  participantMenuSelfView.textContent = selfViewVisible ? "Hide self-view" : "Show self-view";
  // Offered while the self tile floats, or after it was made a tile; not for
  // a self tile that is pinned or alone in the room.
  if (participantMenuSelfTile) {
    participantMenuSelfTile.hidden = !isSelf || pinnedParticipantIDs.includes(participantID) ||
      !(floatingSelf || selfViewAsTile);
    participantMenuSelfTile.textContent = selfViewAsTile ? "Float self-view" : "Show as a tile";
    participantMenuSelfTile.dataset.state = selfViewAsTile ? "on" : "off";
  }
  // The size belongs to the floating tile only.
  if (participantMenuSizeGroup) participantMenuSizeGroup.hidden = !floatingSelf;
  participantMenuSizes.forEach((button) => {
    button.hidden = !floatingSelf;
    button.setAttribute("aria-checked", String(button.dataset.size === element.item.dataset.selfSize));
  });
  participantMenu.hidden = false;
  trigger.setAttribute("aria-expanded", "true");
  // Place it before the first paint so it never shows at the last tile's spot.
  positionParticipantMenu();
  requestAnimationFrame(() => {
    positionParticipantMenu();
    const firstItem = [...participantMenu.querySelectorAll(participantMenuItemSelector)]
      .find((item) => !item.hidden && !item.disabled);
    firstItem?.focus();
  });
}

// Listen on the layout host so tiles moved into pinnedMain/pinnedFilmstrip keep working.
meetingLayoutHost.addEventListener("keydown", (event) => {
  const item = event.target.closest?.(".participant-tile");
  if (!item) return;
  // Enter on a control inside the tile (such as the participant menu button)
  // must keep its own activation; only Enter on the tile itself focuses it.
  const innerControl = event.target !== item && event.target.closest?.("button, a, input, select, textarea");
  if (event.key === "Enter" && innerControl) return;
  if (event.key === "Enter") {
    event.preventDefault();
    focusedParticipantID = item.dataset.participantId;
    participantElements.forEach((element, participantID) => {
      element.item.classList.toggle("is-focused", participantID === focusedParticipantID);
    });
    if (participantFocusStatus) participantFocusStatus.textContent =
      `${item.querySelector(".participant-name")?.textContent || "Participant"} focused.`;
  }
  if (!item.classList.contains("is-floating-self") || item.classList.contains("is-stage-focused")) return;
  // Browser and system shortcuts (Alt+Left, Ctrl+Plus) are not the tile's.
  if (event.ctrlKey || event.metaKey || event.altKey) return;
  const sizeStep = event.key === "+" || event.key === "=" ? 1 : event.key === "-" || event.key === "_" ? -1 : 0;
  if (sizeStep) {
    event.preventDefault();
    setSelfViewSize(item, stepSelfViewSize(item.dataset.selfSize, sizeStep));
    return;
  }
  const position = event.shiftKey ? undefined : moveSelfViewPosition(selfViewPositionOf(item), event.key);
  if (!position) return;
  event.preventDefault();
  setSelfViewPosition(item, position);
});

// Dragging the floating self-view. The tile follows the pointer inside the
// room it has on the stage and stays where it is released. A press that moves
// less than the threshold stays a tap. The move and release listeners exist
// only while a pointer is down on the tile.
const selfDragThreshold = 8;
let selfDrag;
let selfDragSettle;
let selfDragClickGuardUntil = 0;

// A tap on the floating self-view opens its menu and a double tap steps its
// size, so the menu waits out the double-tap window. The window runs from the
// first tap to the start of the second press, which has to land near the
// first; a second press that began in time may be held a little before it is
// released.
const selfDoubleTapMs = 280;
const selfDoubleTapHoldMs = 1000;
const selfDoubleTapSlop = 32;

function onSelfDragMove(event) {
  const drag = selfDrag;
  if (!drag || event.pointerId !== drag.pointerId) return;
  // A mouse release can be lost (a context menu, a focus change) or arrive as
  // a move while another button is held: no primary button, no drag.
  if (event.pointerType === "mouse" && !(event.buttons & 1)) {
    endSelfDrag(false);
    return;
  }
  const { item } = drag;
  if (!item.classList.contains("is-floating-self") || item.classList.contains("is-stage-focused")) {
    endSelfDrag(false);
    return;
  }
  const deltaX = event.clientX - drag.startX;
  const deltaY = event.clientY - drag.startY;
  if (!drag.active) {
    if (Math.hypot(deltaX, deltaY) < selfDragThreshold) return;
    drag.active = true;
    cancelSelfTap();
    closeParticipantMenu(false);
    selfDragSettle?.cancel();
    selfDragSettle = undefined;
    const tile = item.getBoundingClientRect();
    // Measured before the lift (is-dragging scales the tile up a little), so
    // the release can place the tile from these numbers and not a scaled box.
    drag.tile = { left: tile.left, top: tile.top, width: tile.width, height: tile.height };
    drag.x = 0;
    drag.y = 0;
    drag.margins = selfViewMargins(item);
    const travel = selfViewTravel(tile, meetingLayoutHost.getBoundingClientRect(), drag.margins);
    drag.minX = travel.left - tile.left;
    drag.maxX = travel.left + travel.width - tile.left;
    drag.minY = travel.top - tile.top;
    drag.maxY = travel.top + travel.height - tile.top;
    item.classList.add("is-dragging");
  }
  // No preventDefault here: touch-action and user-select on the tile already
  // keep the browser out, and Chrome drops the click of the tap that follows
  // a touch whose moves were cancelled.
  // Whole pixels while the tile moves freely; at an edge the exact bound, so a
  // tile pushed against it is stored as at the edge and not a hair short.
  const x = Math.min(drag.maxX, Math.max(drag.minX, Math.round(deltaX)));
  const y = Math.min(drag.maxY, Math.max(drag.minY, Math.round(deltaY)));
  if (x === drag.x && y === drag.y && item.style.transform) return;
  drag.x = x;
  drag.y = y;
  item.style.transform = `translate(${x}px, ${y}px)`;
}

function onSelfDragRelease(event) {
  if (!selfDrag || event.pointerId !== selfDrag.pointerId) return;
  endSelfDrag(event.type === "pointerup");
  // The second press of a double tap is settled by its click. A release that
  // brings none (a long press, a cancelled touch) drops the pending tap.
  if (!selfTap?.second) return;
  if (event.type === "pointerup") selfTap.timer = setTimeout(cancelSelfTap, 100);
  else cancelSelfTap();
}

// The bounds were measured for the stage as it was when the drag began.
function onSelfDragResize() {
  endSelfDrag(false);
}

// commit=false puts the tile back where the drag started (a cancelled touch,
// a lost release, or a tile that stopped floating under the finger).
function endSelfDrag(commit) {
  const drag = selfDrag;
  if (!drag) return;
  selfDrag = undefined;
  window.removeEventListener("pointermove", onSelfDragMove);
  window.removeEventListener("pointerup", onSelfDragRelease);
  window.removeEventListener("pointercancel", onSelfDragRelease);
  window.removeEventListener("resize", onSelfDragResize);
  if (!drag.active) return;
  const { item } = drag;
  // Where the tile is, without the lift: its rectangle when the drag began
  // plus the last move.
  const from = { ...drag.tile, left: drag.tile.left + drag.x, top: drag.tile.top + drag.y };
  item.classList.remove("is-dragging");
  item.style.removeProperty("transform");
  // The release is not a tap on the tile: its click must not open the menu.
  selfDragClickGuardUntil = performance.now() + 400;
  const floating = item.isConnected && item.classList.contains("is-floating-self") &&
    !item.classList.contains("is-stage-focused");
  if (!floating) return;
  if (commit) {
    setSelfViewPosition(item, selfViewPositionFromRect(
      from, meetingLayoutHost.getBoundingClientRect(), drag.margins, selfViewPositionOf(item)));
  }
  if (reducedMotionQuery?.matches || typeof item.animate !== "function") return;
  // The lift eases off from the centre, so the unscaled corner is the
  // centre less half the unscaled size.
  const box = item.getBoundingClientRect();
  const to = {
    left: box.left + box.width / 2 - drag.tile.width / 2,
    top: box.top + box.height / 2 - drag.tile.height / 2
  };
  const offsetX = Math.round(from.left - to.left);
  const offsetY = Math.round(from.top - to.top);
  if (offsetX === 0 && offsetY === 0) return;
  selfDragSettle = item.animate(
    [{ transform: `translate(${offsetX}px, ${offsetY}px)` }, { transform: "none" }],
    { duration: 220, easing: "cubic-bezier(.2, .8, .2, 1)" }
  );
}

meetingLayoutHost.addEventListener("pointerdown", (event) => {
  if (!event.isPrimary || (event.pointerType === "mouse" && event.button !== 0)) return;
  // A new press is a new gesture. The guard covers only the click of the drag
  // that just ended, and a touch drag never produces one.
  endSelfDrag(false);
  selfDragClickGuardUntil = 0;
  const item = event.target.closest?.(".participant-tile.is-floating-self");
  // The camera switch on the tile keeps its own press.
  if (!item || item.classList.contains("is-stage-focused") || event.target.closest(".participant-flip-camera")) return;
  // A second press in time and near the first tap is the double tap, however
  // long it is then held: the menu no longer opens under it.
  if (selfTap && !selfTap.second && performance.now() - selfTap.at <= selfDoubleTapMs &&
      Math.hypot(event.clientX - selfTap.x, event.clientY - selfTap.y) <= selfDoubleTapSlop) {
    clearTimeout(selfTap.timer);
    selfTap.timer = undefined;
    selfTap.second = true;
  }
  // A tile still settling into place is not grabbed: the press would be
  // measured against a position the tile is already leaving.
  if (selfDragSettle?.playState === "running") return;
  selfDrag = { item, pointerId: event.pointerId, startX: event.clientX, startY: event.clientY, active: false };
  window.addEventListener("pointermove", onSelfDragMove);
  window.addEventListener("pointerup", onSelfDragRelease);
  window.addEventListener("pointercancel", onSelfDragRelease);
  window.addEventListener("resize", onSelfDragResize);
});

// Capture phase, ahead of the menu handler below. The click that ends a drag
// is dropped. On the floating self-view a tap opens the menu after the
// double-tap window and a second tap inside it steps the size instead. A
// keyboard activation (detail 0) is neither: it opens the menu at once.
meetingLayoutHost.addEventListener("click", (event) => {
  if (event.detail === 0) return;
  const afterDrag = performance.now() < selfDragClickGuardUntil;
  selfDragClickGuardUntil = 0;
  const item = event.target.closest?.(".participant-tile.is-local");
  if (!item) return;
  if (afterDrag) {
    event.preventDefault();
    event.stopPropagation();
    return;
  }
  const trigger = event.target.closest(".participant-menu-trigger");
  if (!trigger || !item.classList.contains("is-floating-self") || item.classList.contains("is-stage-focused")) return;
  event.preventDefault();
  event.stopPropagation();
  const now = performance.now();
  const repeat = Boolean(selfTap) &&
    now - selfTap.at <= (selfTap.second ? selfDoubleTapHoldMs : selfDoubleTapMs) &&
    Math.hypot(event.clientX - selfTap.x, event.clientY - selfTap.y) <= selfDoubleTapSlop;
  const ownMenuOpen = participantMenuOwner?.trigger === trigger;
  cancelSelfTap();
  // Any open tile menu goes at once, the tile's own or another tile's.
  if (participantMenuOwner) closeParticipantMenu(false);
  if (repeat) {
    setSelfViewSize(item, nextSelfViewSize(item.dataset.selfSize));
    // No timer: another quick tap steps again and never opens the menu.
    selfTap = { at: now, x: event.clientX, y: event.clientY };
    return;
  }
  const participantID = trigger.dataset.participantId;
  selfTap = {
    at: now,
    x: event.clientX,
    y: event.clientY,
    // A tap under the tile's own open menu only dismisses it.
    timer: ownMenuOpen ? undefined : setTimeout(() => {
      selfTap = undefined;
      if (trigger.isConnected && item.classList.contains("is-floating-self") &&
          !item.classList.contains("is-stage-focused") &&
          participantMenuOwner?.trigger !== trigger) openParticipantMenu(participantID, trigger);
    }, selfDoubleTapMs)
  };
}, true);

// A pending tap means "open the menu unless a second tap follows". A press
// anywhere else, or any key, is something else the user went on to do.
document.addEventListener("pointerdown", (event) => {
  if (selfTap && !event.target.closest?.(".participant-tile.is-floating-self .participant-menu-trigger")) cancelSelfTap();
}, true);
document.addEventListener("keydown", (event) => {
  if (selfTap && !["Shift", "Control", "Alt", "Meta"].includes(event.key)) cancelSelfTap();
}, true);

meetingLayoutHost.addEventListener("click", (event) => {
  const trigger = event.target.closest?.(".participant-menu-trigger");
  if (!trigger) return;
  event.preventDefault();
  event.stopPropagation();
  openParticipantMenu(trigger.dataset.participantId, trigger);
});

// Puts the self tile among the other tiles, or back to floating over the
// stage. The pagination pass decides the float (updateSelfViewFloat) and
// queues the layout render that moves the tile.
function setSelfViewAsTile(asTile) {
  selfViewAsTile = Boolean(asTile);
  writeStoredValue("meeting.selfViewAsTile", String(selfViewAsTile));
  updateParticipantPagination();
  if (participantFocusStatus) participantFocusStatus.textContent = selfViewAsTile
    ? "Self-view shown as a tile." : "Self-view floating.";
}

participantMenu?.addEventListener("click", (event) => {
  const actionButton = event.target.closest?.("[data-action]");
  const action = actionButton?.dataset.action;
  const owner = participantMenuOwner;
  if (!action || !owner) return;
  if (action === "stage-focus") {
    if (stageFocusParticipantID === owner.participantID) {
      clearStageFocus(true);
    } else {
      setStageFocusParticipant(owner.participantID, owner.trigger);
      stageFocusExit?.focus({ preventScroll: true });
    }
    closeParticipantMenu(false);
    return;
  }
  if (action === "pin") {
    const shouldPin = !pinnedParticipantIDs.includes(owner.participantID);
    // Only the floating self-view offers its menu beside another expanded
    // tile. Pinning ends the float, so the expanded view closes first;
    // otherwise the pinned tile would be hidden behind it.
    if (stageFocusParticipantID && stageFocusParticipantID !== owner.participantID) clearStageFocus(false);
    setPinnedParticipant(owner.participantID, { userInitiated: true });
    if (participantFocusStatus) participantFocusStatus.textContent = shouldPin
      ? `${owner.item.querySelector(".participant-name")?.textContent || "Participant"} pinned.`
      : `${owner.item.querySelector(".participant-name")?.textContent || "Participant"} unpinned.`;
  } else if (action === "self-tile" && owner.participantID === localParticipantID) {
    setSelfViewAsTile(!selfViewAsTile);
  } else if (action === "self-size" && owner.item.classList.contains("is-floating-self")) {
    setSelfViewSize(owner.item, actionButton.dataset.size);
  } else if (action === "self-view" && owner.participantID === localParticipantID) {
    // The tile and its menu go with the self-view; the "Show self-view"
    // button left in its place is the way back. Hiding the tile closes the
    // menu without moving focus (updateParticipantPagination), so focus that
    // was in the menu goes to the button, or to People with the camera off.
    const hadFocus = participantMenu.contains(document.activeElement);
    setSelfViewVisibility(false, true);
    if (hadFocus) (selfViewRestore && !selfViewRestore.hidden ? selfViewRestore : (participantsButton || more))?.focus();
  } else if (action === "hide-tile" && owner.participantID !== localParticipantID) {
    setParticipantTileHidden(owner.participantID, true);
  }
  closeParticipantMenu(true);
});

stageFocusExit?.addEventListener("click", () => clearStageFocus(true));

peopleList?.addEventListener("click", (event) => {
  const button = event.target.closest?.('[data-action="show-tile"]');
  if (!button) return;
  setParticipantTileHidden(button.dataset.participantId, false);
});

participantMenu?.addEventListener("keydown", (event) => {
  const items = [...participantMenu.querySelectorAll(participantMenuItemSelector)]
    .filter((item) => !item.hidden && !item.disabled);
  if (!items.length) return;
  const currentIndex = items.indexOf(document.activeElement);
  if (event.key === "ArrowDown" || event.key === "ArrowUp") {
    event.preventDefault();
    event.stopPropagation();
    const delta = event.key === "ArrowDown" ? 1 : -1;
    items[(currentIndex + delta + items.length) % items.length].focus();
  } else if (event.key === "Home" || event.key === "End") {
    event.preventDefault();
    event.stopPropagation();
    items[event.key === "Home" ? 0 : items.length - 1].focus();
  } else if (event.key === "Escape") {
    event.preventDefault();
    event.stopPropagation();
    closeParticipantMenu(true);
  } else if (event.key === "Tab") {
    closeParticipantMenu(false);
  } else if ((event.key === "ArrowRight" || event.key === "ArrowLeft") &&
      participantMenuSizeGroup?.contains(document.activeElement)) {
    // The three sizes sit on one row.
    event.preventDefault();
    event.stopPropagation();
    const sizes = items.filter((item) => participantMenuSizeGroup.contains(item));
    let delta = event.key === "ArrowRight" ? 1 : -1;
    if (getComputedStyle(participantMenuSizeGroup).direction === "rtl") delta = -delta;
    sizes[(sizes.indexOf(document.activeElement) + delta + sizes.length) % sizes.length].focus();
  } else if (event.key.length === 1 && /\S/.test(event.key) && !(event.ctrlKey || event.metaKey || event.altKey)) {
    // Letters here are type-ahead even without a match, never page shortcuts.
    // The search starts after the focused item, so a repeated letter walks
    // through every item that starts with it.
    event.stopPropagation();
    const match = items.map((_, index) => items[(currentIndex + 1 + index) % items.length])
      .find((item) => item.textContent.trim().toLowerCase().startsWith(event.key.toLowerCase()));
    if (match) {
      event.preventDefault();
      match.focus();
    }
  }
});

document.addEventListener("pointerdown", (event) => {
  if (!participantMenu || participantMenu.hidden) return;
  if (participantMenu.contains(event.target) || event.target.closest?.(".participant-menu-trigger")) return;
  closeParticipantMenu(false);
});

participantPagePrevious?.addEventListener("click", () => setParticipantPage(-1));
participantPageNext?.addEventListener("click", () => setParticipantPage(1));

function showToast(message, variant) {
  if (!toastRegion) return;
  const toast = document.createElement("div");
  toast.className = "toast";
  if (variant === "warning") toast.classList.add("toast--warning");
  toast.textContent = message;
  toastRegion.append(toast);
  setTimeout(() => toast.remove(), 4000);
}

// One toast with a button at a time: a repeat replaces it rather than stacking.
let actionToast = null;
function showActionToast(message, actionLabel, onAction, returnFocus) {
  if (!toastRegion) return;
  actionToast?.remove();
  const toast = document.createElement("div");
  toast.className = "toast toast--action";
  const text = document.createElement("span");
  text.textContent = message;
  const button = document.createElement("button");
  button.type = "button";
  button.className = "toast__action";
  button.textContent = actionLabel;
  button.addEventListener("click", () => {
    const hadFocus = toast.contains(document.activeElement);
    toast.remove();
    onAction();
    // Removing the focused button would drop keyboard focus to the page.
    if (hadFocus) returnFocus?.focus();
  });
  toast.append(text, button);
  actionToast = toast;
  toastRegion.append(toast);
  // A toast being read or about to be clicked stays until it is left.
  const expire = () => {
    if (toast.matches(":hover, :focus-within")) setTimeout(expire, 2000);
    else toast.remove();
  };
  setTimeout(expire, 8000);
}

// The muted-speech warning is one toast with an Unmute action, not a stack of
// plain lines: a repeat warning restarts its timer, and unmuting (here or from
// the control bar) dismisses it.
const mutedSpeechToastLifetimeMs = 6000;
let mutedSpeechToast = null;
let mutedSpeechToastTimer = 0;

function dismissMutedSpeechToast() {
  if (!mutedSpeechToast) return;
  clearTimeout(mutedSpeechToastTimer);
  mutedSpeechToast.remove();
  mutedSpeechToast = null;
}

function showMutedSpeechToast() {
  if (!toastRegion) return;
  if (!mutedSpeechToast) {
    const toast = document.createElement("div");
    toast.className = "toast toast--muted-speech";
    toast.innerHTML = `
      <span class="toast__icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M15 9.3V7a3 3 0 0 0-5.7-1.3M9 9v2a3 3 0 0 0 5 2.2M5 11a7 7 0 0 0 11.5 5.4M19 11a7 7 0 0 1-.7 3M12 18v3M9 21h6M4 4l16 16"/></svg></span>
      <span class="toast__body"><strong class="toast__title">You're muted</strong><span class="toast__text">Others can't hear you.</span></span>
      <button type="button" class="toast__action">Unmute</button>`;
    toast.querySelector(".toast__action").addEventListener("click", () => {
      dismissMutedSpeechToast();
      if (mic.getAttribute("aria-pressed") !== "true") mic.click();
    });
    mutedSpeechToast = toast;
    toastRegion.append(toast);
  }
  clearTimeout(mutedSpeechToastTimer);
  mutedSpeechToastTimer = setTimeout(dismissMutedSpeechToast, mutedSpeechToastLifetimeMs);
}

const fullscreenControls = [fullscreenToggle, mobileFullscreenToggle].filter(Boolean);
const supportsMeetingFullscreen = Boolean(
  meeting &&
  typeof meeting.requestFullscreen === "function" &&
  typeof document.exitFullscreen === "function"
);

function syncFullscreenControls() {
  const isFullscreen = document.fullscreenElement === meeting;
  const label = isFullscreen ? "Exit full screen" : "Full screen";
  fullscreenControls.forEach((button) => {
    button.setAttribute("aria-pressed", String(isFullscreen));
    button.setAttribute("aria-label", label);
    setControlHint(button, label);
    const text = button.querySelector("[data-fullscreen-label]");
    if (text) text.textContent = label;
    else button.textContent = label;
  });
}

async function toggleMeetingFullscreen() {
  const entering = document.fullscreenElement !== meeting;
  try {
    if (entering) await meeting.requestFullscreen();
    else await document.exitFullscreen();
  } catch {
    showToast(entering ? "Could not enter full screen." : "Could not exit full screen.", "warning");
  }
}

if (supportsMeetingFullscreen) {
  fullscreenControls.forEach((button) => { button.hidden = false; });
  document.addEventListener("fullscreenchange", syncFullscreenControls);
  syncFullscreenControls();
}

let unreadMessages = 0;
let chatPinnedToBottom = true;
const chatHistoryTracker = window.SlowMeetChatHistory ? window.SlowMeetChatHistory.newChatHistoryTracker() : null;
const statusRouter = window.SlowMeetMeetingStatus
  ? window.SlowMeetMeetingStatus.createMeetingStatusRouter({
    joinStatus: status,
    meetingStatus: meetingStatusBanner,
    isInMeeting: () => !meeting.hidden
  })
  : null;
const connectionNotice = window.SlowMeetMeetingStatus && meetingAlert
  ? window.SlowMeetMeetingStatus.createConnectionNotice({ element: meetingAlert })
  : null;

// showStatus surfaces a message on the join form while it is visible and on
// the in-meeting banner afterwards, so mid-meeting errors are never written
// to the hidden join-form status line. The banner has no close control, so
// confirmations pass statusConfirmationOptions to dismiss themselves and
// media-recovery messages pass kind "recovery" so a reconnected peer clears
// them.
const statusConfirmationOptions = Object.freeze({ duration: 4000 });
// A failed microphone is reported once; the message goes as soon as a capture
// works, and the Mic button keeps showing the state.
const microphoneStatusOptions = Object.freeze({ kind: "microphone", duration: 10000 });
function showStatus(message, options) {
  if (statusRouter) {
    statusRouter.show(message, options);
    return;
  }
  setJoinStatus(message, options?.level);
}
// Join-form failures are styled as errors; progress text ("Joining meeting…")
// stays neutral, so a refused join does not read like another attempt.
function setJoinStatus(message, level) {
  status.textContent = message;
  if (level) status.dataset.level = level;
  else delete status.dataset.level;
  // On phones Join is sticky and the status line sits below it, off screen.
  if (level === "error") status.scrollIntoView?.({ block: "nearest" });
}
let pushToTalkActive = false;
let chatCloseTimer;
let chatFocusTrigger;
const reactionEmojiSet = new Set(["👍", "👎", "❤️", "😂", "🎉", "😮", "👏", "🙌", "🔥", "💯", "😢", "🤔"]);
let reactionFocusTrigger;
let reactionAnnouncementTimer;
const reactionElements = new Map();
const reactionTimers = new Map();
const reactionBadgeInDuration = 160;
const reactionBubbleDuration = 1800;
const reactionDisplayDuration = 3000;

function setReactionPickerOpen(open, restoreFocus = true) {
  if (!reactionPicker || !reactions) return;
  reactionPicker.hidden = !open;
  reactionPicker.classList.toggle("is-open", open);
  reactions.setAttribute("aria-expanded", String(open));
  if (open) {
    positionReactionPicker();
    reactionFocusTrigger = document.activeElement;
    reactionPicker.querySelector("[data-reaction]")?.focus();
  } else {
    const focusTrigger = reactionFocusTrigger;
    reactionFocusTrigger = undefined;
    if (restoreFocus && focusTrigger?.isConnected) {
      focusTrigger.focus();
    }
  }
}

function positionReactionPicker() {
  if (!reactionPicker || !reactions || reactionPicker.hidden) return;
  const trigger = reactions.getBoundingClientRect();
  const pickerWidth = Math.max(reactionPicker.offsetWidth, 244);
  const left = Math.max(8, Math.min(
    window.innerWidth - pickerWidth - 8,
    trigger.left + (trigger.width - pickerWidth) / 2
  ));
  reactionPicker.style.left = `${left}px`;
  reactionPicker.style.bottom = `${Math.max(8, window.innerHeight - trigger.top + 8)}px`;
}

function setChatEmojiPickerOpen(open, restoreFocus = true) {
  if (!chatEmojiPicker || !chatEmoji) return;
  const hadFocus = chatEmojiPicker.contains(document.activeElement);
  chatEmojiPicker.hidden = !open;
  chatEmoji.setAttribute("aria-expanded", String(open));
  if (open) chatEmojiPicker.querySelector("[data-emoji]")?.focus();
  else if (restoreFocus && hadFocus) chatEmoji.focus();
}

// Both emoji pickers are role=menu: arrows move between items, Tab or focus
// moving elsewhere closes them.
function bindEmojiPickerKeys(picker, trigger, setOpen) {
  if (!picker || !trigger) return;
  picker.addEventListener("keydown", (event) => {
    const items = [...picker.querySelectorAll("button")];
    const currentIndex = items.indexOf(document.activeElement);
    let next;
    if (event.key === "ArrowRight" || event.key === "ArrowDown") next = (currentIndex + 1) % items.length;
    else if (event.key === "ArrowLeft" || event.key === "ArrowUp") next = (currentIndex - 1 + items.length) % items.length;
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = items.length - 1;
    else if (event.key === "Tab") setOpen(false, false);
    if (next === undefined) return;
    event.preventDefault();
    items[next]?.focus();
  });
  // A null relatedTarget is a click on something unfocusable; the pointerdown
  // handler owns that case, and Safari blurs buttons it is clicking.
  picker.addEventListener("focusout", (event) => {
    const target = event.relatedTarget;
    if (picker.hidden || !target || picker.contains(target) || trigger.contains(target)) return;
    setOpen(false, false);
  });
}

function insertChatEmoji(emoji) {
  if (!chatInput) return;
  const start = chatInput.selectionStart ?? chatInput.value.length;
  const end = chatInput.selectionEnd ?? start;
  const next = `${chatInput.value.slice(0, start)}${emoji}${chatInput.value.slice(end)}`.slice(0, 500);
  const caret = Math.min(start + emoji.length, next.length);
  chatInput.value = next;
  chatInput.focus();
  chatInput.setSelectionRange(caret, caret);
  autoGrowChat();
}

function announceReaction(name, emoji) {
  if (!reactionAnnouncements) return;
  clearTimeout(reactionAnnouncementTimer);
  reactionAnnouncements.textContent = `${name || "Participant"} sent ${emoji}`;
  reactionAnnouncementTimer = setTimeout(() => {
    reactionAnnouncements.textContent = "";
  }, 1200);
}

// matchMedia allocates and re-registers a MediaQueryList per reaction; cache
// it once and track changes instead.
const reducedMotionQuery = typeof window.matchMedia === "function"
  ? window.matchMedia("(prefers-reduced-motion: reduce)") : undefined;
if (reducedMotionQuery && typeof reducedMotionQuery.addEventListener === "function") {
  reducedMotionQuery.addEventListener("change", () => {});
}

function renderReaction(message) {
  if (!reactionOverlay || !reactionEmojiSet.has(message?.emoji)) return;
  const participantID = message.participant_id || message.name || "unknown";
  const senderTile = participantElements.get(participantID)?.item;
  // Batch the geometry reads before any write in this function so a dirty
  // style tree cannot force a synchronous layout between them.
  const tileRect = senderTile?.getBoundingClientRect();
  const overlayRect = reactionOverlay.getBoundingClientRect();
  const tileIntersectsViewport = tileRect && tileRect.right > 0 && tileRect.left < window.innerWidth &&
    tileRect.bottom > 0 && tileRect.top < window.innerHeight;
  const tileVisible = senderTile?.isConnected && !senderTile.hidden &&
    tileRect?.width > 0 && tileRect?.height > 0 &&
    tileIntersectsViewport &&
    tileRect.right > overlayRect.left && tileRect.left < overlayRect.right &&
    tileRect.bottom > overlayRect.top && tileRect.top < overlayRect.bottom;
  const reducedMotion = Boolean(reducedMotionQuery?.matches);
  let reaction = reactionElements.get(participantID);
  if (!reaction) {
    reaction = document.createElement("span");
    reaction.className = "participant-reaction";
    reaction.setAttribute("aria-hidden", "true");
    reactionElements.set(participantID, reaction);
  }
  reaction.getAnimations().forEach((animation) => animation.cancel());
  reaction.textContent = message.emoji;
  reaction.classList.toggle("participant-reaction--stage", !tileVisible);
  let fallbackIndex = 0;
  if (tileVisible) {
    reaction.style.removeProperty("--reaction-stage-offset-x");
    reaction.style.removeProperty("--reaction-stage-offset-y");
  } else {
    fallbackIndex = [...reactionElements.entries()]
      .filter(([id, element]) => id !== participantID && element.parentElement === reactionOverlay)
      .length;
    reaction.style.setProperty("--reaction-stage-offset-x", `${(fallbackIndex % 4) * 44}px`);
    reaction.style.setProperty("--reaction-stage-offset-y", `${Math.floor(fallbackIndex / 4) * 44}px`);
  }
  const target = tileVisible ? senderTile : reactionOverlay;
  if (reaction.parentElement !== target) target.append(reaction);

  if (!reducedMotion && typeof reaction.animate === "function") {
    reaction.animate([
      { opacity: 0.65, transform: "scale(.72)" },
      { opacity: 1, transform: "scale(1)" },
    ], {
      duration: reactionBadgeInDuration,
      easing: "cubic-bezier(.2, .75, .25, 1)",
    });
  }

  if (!reducedMotion && typeof Element.prototype.animate === "function") {
    const bubble = document.createElement("span");
    bubble.className = "participant-reaction-bubble";
    bubble.setAttribute("aria-hidden", "true");
    bubble.textContent = message.emoji;
    if (!tileVisible) {
      bubble.classList.add("participant-reaction-bubble--stage");
      // Same grid as the badge above, so the bubble rises from the cell its badge occupies.
      bubble.style.setProperty("--reaction-stage-offset-x", `${(fallbackIndex % 4) * 44}px`);
      bubble.style.setProperty("--reaction-stage-offset-y", `${Math.floor(fallbackIndex / 4) * 44}px`);
    }
    const bubbleTarget = tileVisible ? senderTile : reactionOverlay;
    const bubbleLanes = [0, -28, 28, -48, 48];
    const activeBubbleCount = bubbleTarget.querySelectorAll(".participant-reaction-bubble").length;
    bubble.style.setProperty("--reaction-bubble-offset-x", `${bubbleLanes[activeBubbleCount % bubbleLanes.length]}px`);
    bubbleTarget.append(bubble);
    const riseDistance = tileVisible
      ? Math.max(52, Math.min(260, tileRect.height * 0.72))
      : 112;
    const startTransform = tileVisible ? "translate(-50%, 0) scale(.68)" : "translate(0, 0) scale(.68)";
    const endTransform = tileVisible
      ? `translate(-50%, -${riseDistance}px) scale(.78)`
      : `translate(0, -${riseDistance}px) scale(.78)`;
    const animation = bubble.animate([
      { opacity: 0, transform: startTransform, offset: 0 },
      { opacity: 1, transform: tileVisible
        ? `translate(-50%, -${riseDistance * 0.2}px) scale(1)`
        : `translate(0, -${riseDistance * 0.2}px) scale(1)`, offset: 0.14 },
      { opacity: 0.92, transform: endTransform, offset: 0.78 },
      { opacity: 0, transform: tileVisible
        ? `translate(-50%, -${riseDistance + 24}px) scale(.72)`
        : `translate(0, -${riseDistance + 24}px) scale(.72)`, offset: 1 },
    ], {
      duration: reactionBubbleDuration,
      easing: "cubic-bezier(.18, .67, .3, 1)",
    });
    animation.finished.then(() => bubble.remove()).catch(() => bubble.remove());
  }

  clearTimeout(reactionTimers.get(participantID));
  const timer = setTimeout(() => {
    if (reactionTimers.get(participantID) !== timer) return;
    reactionTimers.delete(participantID);
    if (reactionElements.get(participantID) !== reaction) return;
    reaction.remove();
    reactionElements.delete(participantID);
  }, reactionDisplayDuration);
  reactionTimers.set(participantID, timer);
  announceReaction(message.name, message.emoji);
}

function sendReaction(emoji) {
  if (!reactionEmojiSet.has(emoji)) return false;
  if (socket?.readyState !== WebSocket.OPEN || !localParticipantID) {
    showToast("Reactions are unavailable while the meeting reconnects.");
    return false;
  }
  try {
    socket.send(JSON.stringify({
      version: 1,
      type: "emoji_reaction",
      participant_id: localParticipantID,
      emoji
    }));
    return true;
  } catch (_) {
    showToast("Reaction could not be sent. Try again.");
    return false;
  }
}

function isVisibleFocusTarget(element) {
  return Boolean(
    element?.isConnected &&
      !element.disabled &&
      !element.closest("[hidden]") &&
      !element.closest('[aria-hidden="true"]') &&
      element.getClientRects().length
  );
}

function restoreFocusTo(target, fallback) {
  if (isVisibleFocusTarget(target)) {
    target.focus();
    return;
  }
  if (isVisibleFocusTarget(fallback)) fallback.focus();
}

function addChatMessage(author, body, system = false, own = false, timestampValue = null, replayed = false) {
  if (!chatMessages) return;
  const message = document.createElement("article");
  message.className = `chat-message${system ? " chat-message--system" : ""}${own ? " chat-message--own" : ""}`;
  message.dataset.author = author;
  const previous = chatMessages.lastElementChild;
  if (previous?.dataset.author && previous.dataset.author !== author) {
    message.classList.add("chat-message--new-speaker");
  }
  const meta = document.createElement("div");
  meta.className = "chat-message__meta";
  const authorLabel = document.createElement("span");
  authorLabel.textContent = system ? "System" : author;
  const timestamp = document.createElement("time");
  const parsedDate = timestampValue ? new Date(timestampValue) : new Date();
  const timestampDate = Number.isNaN(parsedDate.getTime()) ? new Date() : parsedDate;
  timestamp.dateTime = timestampDate.toISOString();
  timestamp.textContent = (pageDateLocale() === persianPageLocale ? persianChatTimeFormat : chatTimeFormat).format(timestampDate);
  meta.append(authorLabel, timestamp);
  message.dataset.time = String(timestampDate.getTime());
  // A run of messages from one person within a few minutes reads as one
  // block: only the first shows the avatar, name and time. The others keep
  // the name and time for screen readers and show the time on hover.
  const grouped = !system && previous?.dataset.author === author &&
    !previous.classList.contains("chat-message--system") &&
    Math.abs(timestampDate.getTime() - Number(previous.dataset.time)) < 5 * 60 * 1000;
  if (grouped) {
    message.classList.add("chat-message--grouped");
    message.title = timestamp.textContent;
  }
  if (!system) {
    // The same hue for a name every time, so each person is easy to follow.
    message.style.setProperty("--chat-hue", String(hashName(author) % 360));
  }
  if (!system && !own && !grouped) {
    const avatar = document.createElement("span");
    avatar.className = "chat-message__avatar";
    avatar.setAttribute("aria-hidden", "true");
    avatar.textContent = initialsFor(author);
    message.append(avatar);
  }
  const content = document.createElement("div");
  content.className = "chat-message__body";
  // People's messages take their direction from their own text (Persian reads
  // right-to-left). System lines are English sentences that may start with a
  // Persian name, so they stay left-to-right.
  content.dir = system ? "ltr" : "auto";
  content.textContent = body;
  message.append(meta, content);
  chatMessages.append(message);
  // Long meetings replay history and accumulate live messages; drop the
  // oldest nodes so the rail cannot grow without bound.
  while (chatMessages.children.length > 300) chatMessages.firstElementChild.remove();
  const chatClosed = chatRail?.hidden === true;
  if (!system && chatClosed) {
    // Replayed history is not new traffic: no unread bump and no toast.
    if (!replayed) {
      unreadMessages += 1;
      if (chatBadge) {
        chatBadge.hidden = false;
        chatBadge.textContent = String(unreadMessages);
      }
      chatToggle?.classList.add("has-unread");
      // The badge changes the button's visible text; the accessible name must
      // follow or axe's label-content-name-mismatch fires.
      if (chatToggle) updateControlLabel(chatToggle, "Open chat");
      if (!own) {
        // Count code points so an emoji at the cut is kept whole, not split into a lone surrogate.
        const characters = Array.from(body);
        const preview = characters.length > 120 ? `${characters.slice(0, 120).join("")}…` : body;
        showToast(`${author}: ${preview}`);
      }
    }
  } else if (!chatPinnedToBottom && !chatClosed && newMessages) {
    newMessages.hidden = false;
  }
  if (chatPinnedToBottom && !chatClosed) chatMessages.scrollTop = chatMessages.scrollHeight;
}

function addChatSystem(message) { addChatMessage("System", message, true); }

// Set when the connection resets mid-meeting; the next participant message
// either rebuilds the rail from replayed history or keeps it with a notice.
let chatRejoinPending = false;
const chatRejoinNotice = "Reconnected. Messages sent while you were away may be missing.";

function addChatRejoinNotice() {
  // A run of drops on a flaky network leaves one notice, not one per drop.
  const last = chatMessages?.lastElementChild;
  if (last?.classList.contains("chat-message--system") &&
      pageTextIs(last.querySelector(".chat-message__body"), chatRejoinNotice)) return;
  addChatSystem(chatRejoinNotice);
}

// The server drops chat past its rate limit, so a send it would refuse is
// stopped here and the text stays in the composer.
const chatRateBudget = window.SlowMeetChatRateBudget?.createChatRateBudget();
let chatRateToastAt = 0;

function sendChatMessage(body) {
  const text = body.trim();
  if (!text) return false;
  if (socket?.readyState !== WebSocket.OPEN || !localParticipantID) {
    addChatSystem("Chat is unavailable while the meeting reconnects.");
    return false;
  }
  const budget = chatRateBudget?.tryConsume(Date.now());
  if (budget && !budget.allowed) {
    // Repeated Enter presses while waiting show one toast, not a stack.
    if (Date.now() - chatRateToastAt > 2000) {
      chatRateToastAt = Date.now();
      showToast(`You're sending messages too quickly. You can send again in ${Math.ceil(budget.retryAfterMs / 1000)} s.`, "warning");
    }
    return false;
  }
  try {
    socket.send(JSON.stringify({
      version: 1,
      type: "chat_message",
      participant_id: localParticipantID,
      text
    }));
  } catch (_) {
    addChatSystem("Message could not be sent. Try again.");
    return false;
  }
  return true;
}

function setChatOpen(open, trigger = null, restoreFocus = true) {
  if (!chatRail) return;
  clearTimeout(chatCloseTimer);
  if (open) {
    setConnectionPopoverOpen(false, null, false);
    chatFocusTrigger = trigger || document.activeElement;
    setSidebarOpen(false);
    chatRail.hidden = false;
    chatRail.setAttribute("aria-hidden", "false");
    meeting.classList.add("has-rail", "chat-open");
    // As with the settings sheet, the backdrop takes taps outside the chat:
    // on a phone it covers the blurred toolbar, so a tap there closes the
    // chat instead of muting or leaving.
    sidebarBackdrop.hidden = false;
    setTimeout(() => chatRail.classList.add("is-open"), 0);
  } else {
    const hasFocusInside = chatRail.contains(document.activeElement);
    const focusTarget = chatFocusTrigger;
    chatFocusTrigger = undefined;
    chatRail.classList.remove("is-open");
    meeting.classList.remove("chat-open");
    if (!meeting.classList.contains("sidebar-open")) sidebarBackdrop.hidden = true;
    chatCloseTimer = setTimeout(() => {
      chatRail.hidden = true;
      chatRail.setAttribute("aria-hidden", "true");
      meeting.classList.toggle("has-rail", meeting.classList.contains("sidebar-open"));
      if (restoreFocus && hasFocusInside && chatRail.contains(document.activeElement)) {
        restoreFocusTo(focusTarget, chatToggle);
      }
    }, 0);
  }
  chatToggle?.setAttribute("aria-pressed", String(open));
  if (open) {
    const hadUnread = unreadMessages > 0;
    unreadMessages = 0;
    if (chatBadge) chatBadge.hidden = true;
    chatToggle?.classList.remove("has-unread");
    setTimeout(() => chatInput?.focus(), 0);
    // A hidden rail cannot scroll, so messages that arrived while it was
    // closed are caught up here once it is laid out again.
    requestAnimationFrame(() => {
      if (!chatMessages || chatRail.hidden) return;
      if (chatPinnedToBottom) chatMessages.scrollTop = chatMessages.scrollHeight;
      else if (hadUnread && newMessages) newMessages.hidden = false;
    });
  }
  // After the badge is hidden: a visible count is part of the accessible name.
  if (chatToggle) {
    updateControlLabel(chatToggle, open ? "Close chat" : "Open chat");
  }
}

/** @param {MeetingPanel} panel */
function setOpenPanel(panel, trigger = null) {
  const nextPanel = panel === meetingViewState.openPanel ? "none" : panel;
  meetingViewState.openPanel = nextPanel;
  if (nextPanel === "chat") {
    setSidebarOpen(false, null, false);
    setChatOpen(true, trigger || chatToggle);
    return;
  }
  setChatOpen(false, null, false);
  if (nextPanel === "none") {
    closeOpenPanel();
    return;
  }
  // A phone opens Settings with every group collapsed each time.
  if (nextPanel === "settings" && settingsGroupsForgotten()) collapseSettingsGroups();
  setSidebarOpen(true, trigger, true);
  const sidebarTitle = document.querySelector("#sidebar-title");
  if (sidebarTitle) sidebarTitle.textContent = nextPanel === "people" ? "People" : "Settings";
  document.querySelectorAll("#meeting-sidebar > .settings-section").forEach((section) => {
    section.hidden = section.id === "people-section" ? nextPanel !== "people" : nextPanel !== "settings";
  });
  syncBandwidthRows();
  if (nextPanel === "people") {
    renderPeopleList();
    updatePeopleMedia();
  }
  syncPublishStatsSubscription();
}

function closeOpenPanel(restoreFocus = true) {
  const chatWasOpen = Boolean(chatRail && !chatRail.hidden);
  const sidebarWasOpen = meeting.classList.contains("sidebar-open");
  meetingViewState.openPanel = "none";
  if (chatWasOpen) setChatOpen(false, null, restoreFocus);
  setSidebarOpen(false, null, restoreFocus && sidebarWasOpen && !chatWasOpen);
  syncPublishStatsSubscription();
}

function autoGrowChat() {
  if (!chatInput) return;
  chatInput.style.height = "auto";
  // The field is border-box and scrollHeight leaves the border out. Without it
  // the field came out a border short of its text, and the scrollbar that
  // appeared for those two pixels covered the field's right edge.
  const border = chatInput.offsetHeight - chatInput.clientHeight;
  const wanted = chatInput.scrollHeight + border;
  chatInput.style.height = `${Math.min(wanted, 96)}px`;
  // Below the cap the field shows all its text, so a rounding fraction must
  // not bring up a scrollbar; at the cap long text scrolls.
  chatInput.style.overflowY = wanted > 96 ? "auto" : "hidden";
}

// Phones leave the layout at full height when the on-screen keyboard opens and
// pan the page until the focused field shows. That pushed the chat header off
// screen and left the messages scrolling with the page. While the keyboard is
// up, style.css fits the open chat to the visible strip instead
// (.keyboard-open, keyboard-inset.js). The visual viewport only reports
// changes, so nothing here runs while the keyboard is still.
let keyboardFrame = 0;
let keyboardApplied = "";

function syncKeyboardViewport() {
  keyboardFrame = 0;
  const viewport = window.visualViewport;
  if (!viewport || typeof keyboardViewport !== "function") return;
  const visible = keyboardViewport({
    layoutHeight: document.documentElement.clientHeight,
    viewportHeight: viewport.height,
    offsetTop: viewport.offsetTop,
    scale: viewport.scale,
  });
  const applied = visible.open ? `${visible.top}:${visible.height}` : "";
  if (applied === keyboardApplied) return;
  keyboardApplied = applied;
  meeting.classList.toggle("keyboard-open", visible.open);
  if (visible.open) {
    meeting.style.setProperty("--keyboard-top", `${visible.top}px`);
    meeting.style.setProperty("--keyboard-height", `${visible.height}px`);
  } else {
    meeting.style.removeProperty("--keyboard-top");
    meeting.style.removeProperty("--keyboard-height");
  }
  // The message list just changed height; a reader at the newest message
  // stays there.
  if (chatPinnedToBottom && chatMessages && chatRail && !chatRail.hidden) {
    chatMessages.scrollTop = chatMessages.scrollHeight;
  }
}

function scheduleKeyboardViewport() {
  if (!keyboardFrame) keyboardFrame = requestAnimationFrame(syncKeyboardViewport);
}

window.visualViewport?.addEventListener("resize", scheduleKeyboardViewport);
window.visualViewport?.addEventListener("scroll", scheduleKeyboardViewport);

chatToggle?.addEventListener("click", () => setOpenPanel("chat", chatToggle));
closeChat?.addEventListener("click", () => closeOpenPanel());
reactions?.addEventListener("click", () => setReactionPickerOpen(reactionPicker?.hidden !== false));
window.addEventListener("resize", positionReactionPicker);
reactionPicker?.addEventListener("click", (event) => {
  const button = event.target.closest("[data-reaction]");
  if (!button) return;
  sendReaction(button.dataset.reaction);
});
chatEmoji?.addEventListener("click", () => setChatEmojiPickerOpen(chatEmojiPicker?.hidden !== false));
chatEmojiPicker?.addEventListener("click", (event) => {
  const button = event.target.closest("[data-emoji]");
  if (!button) return;
  setChatEmojiPickerOpen(false, false);
  insertChatEmoji(button.dataset.emoji);
});
bindEmojiPickerKeys(reactionPicker, reactions, setReactionPickerOpen);
bindEmojiPickerKeys(chatEmojiPicker, chatEmoji, setChatEmojiPickerOpen);
connection?.addEventListener("click", () => {
  setConnectionPopoverOpen(connectionPopover?.hidden !== false, connection);
});
closeConnectionPopover?.addEventListener("click", () => setConnectionPopoverOpen(false));
connectionPopoverControls?.addEventListener("click", () => {
  setConnectionPopoverOpen(false, null, false);
  setOpenPanel("settings", connectionPopoverControls);
});
connectionPopoverRetry?.addEventListener("click", () => {
  setConnectionPopoverOpen(false, null, false);
  if (socket?.readyState === WebSocket.OPEN && peer) {
    clearTimeout(iceDisconnectRestartTimer);
    iceDisconnectRestartTimer = undefined;
    clearTimeout(exhaustedReconnectTimer);
    exhaustedReconnectTimer = undefined;
    iceRestartAttempts = 0;
    restartRequested = false;
    directDisconnectCounted = false;
    // A restart on a peer that never leaves "connected" fires no state
    // change to clear this, so it also times out on its own.
    showStatus("Restarting media...", { kind: "recovery", duration: 8000 });
    requestIceRestart(peer, socket, socketGeneration);
    return;
  }
  if (!meeting.hidden) {
    // The same teardown the backoff timer does: the new socket's open
    // cancels that timer, and its join would otherwise start a second peer
    // over the old one and its still-running capture.
    clearTimeout(reconnectTimer);
    reconnectTimer = undefined;
    intentionalClose = false;
    resetMediaConnection();
    connectSocket(nameInput.value.trim(), passwordInput.value);
  }
});
pathFallbackSwitch?.addEventListener("click", () => {
  hidePathFallbackBanner();
  if (connectionMethod === "auto") {
    useRelayForThisSession();
    return;
  }
  // An explicitly chosen method is the user's own setting to change.
  recordDirectUdpFailure();
  selectConnectionMethod(autoRelayFallbackMethod() || "turn-tcp");
});
pathFallbackDismiss?.addEventListener("click", hidePathFallbackBanner);
rotationSuggestSwitch?.addEventListener("click", () => {
  const rotatingMethod = window.SlowMeetConnectionMethods.rotatingVariant(connectionMethod);
  hideRotationSuggestBanner();
  if (rotatingMethod) selectConnectionMethod(rotatingMethod);
});
rotationSuggestDismiss?.addEventListener("click", () => {
  // Asked once per method choice; the user decided to stay on the plain relay.
  rotationSuggestDismissed = true;
  hideRotationSuggestBanner();
});
chatMessages?.addEventListener("scroll", () => {
  chatPinnedToBottom = chatMessages.scrollHeight - chatMessages.scrollTop - chatMessages.clientHeight < 24;
  if (chatPinnedToBottom && newMessages && newMessages.hidden !== true) newMessages.hidden = true;
});
newMessages?.addEventListener("click", () => {
  chatMessages.scrollTop = chatMessages.scrollHeight;
  newMessages.hidden = true;
});
chatInput?.addEventListener("input", autoGrowChat);
// An IME commits a candidate with Enter and cancels it with Escape; those keys
// belong to the composition. Safari sends the committing keydown after
// compositionend, with isComposing false but keyCode 229.
function isImeKeyEvent(event) {
  return event.isComposing || event.keyCode === 229;
}
chatInput?.addEventListener("keydown", (event) => {
  if (isImeKeyEvent(event)) return;
  if (event.key === "Enter" && !event.shiftKey) {
    event.preventDefault();
    chatForm?.requestSubmit();
  }
});
chatForm?.addEventListener("submit", (event) => {
  event.preventDefault();
  const message = chatInput.value.trim();
  if (!message) return;
  if (!sendChatMessage(message)) return;
  addChatMessage(localParticipantName || nameInput.value.trim() || "You", message, false, true);
  chatInput.value = "";
  autoGrowChat();
});

audioOnly?.addEventListener("change", () => {
  audioOnlyPreference = audioOnly.checked;
  writeStoredValue("meeting.audioOnly", String(audioOnlyPreference));
  if (audioOnly.checked) {
    cameraBeforeAudioOnly = cameraRequested;
    cameraRequested = false;
    const videoStop = screenStream ? stopScreenShare() : setVideoSending(false);
    videoStop.catch(() => {});
    showToast("Video paused to protect audio");
  } else {
    cameraRequested = cameraBeforeAudioOnly && selectedCameraQuality !== "off";
    // Lift the audio-only pause whatever the camera state: cameraRequested
    // still keeps the camera track and its encoding off when it was not on.
    // Passing cameraRequested here left videoSuspended set, so a camera turned
    // on later captured but never sent.
    setVideoSending(true).catch(() => {});
  }
  // The share control's disabled state depends on audio-only; refresh it so
  // the button reflects the guard instead of silently ignoring clicks.
  updateScreenShareUI();
  updateConnectionSummary(lastConnectionLevel || "connecting", pageText(networkLabel) || "Connecting");
});

opusDTXSwitch?.addEventListener("change", () => {
  opusDTXStored = String(opusDTXSwitch.checked);
  writeStoredValue("meeting.opusDtx", opusDTXStored);
  showToast(opusDTXSwitch.checked ? "Silence suppression on" : "Silence suppression off");
  // The choice reaches the encoder through the next remote description (see
  // applyOpusDTXChoice), so a live call renegotiates once to apply it now.
  // Without a call, or if this renegotiation fails, the stored choice is
  // applied by the next one anyway.
  if (peer && renegotiationQueue) renegotiateLocalMedia().catch(() => {});
});

// Every microphone re-capture during a call (a Music mode toggle, a
// microphone picked in Settings, a toggle that landed during the join
// capture) runs on one chain: two overlapping replaceLocalDevice("audio")
// calls could both swap out the same old track and leave a second, unmuted
// track sending. Each task reads the current device and Music mode choice
// when it runs, so the last request wins.
let audioCaptureChain = Promise.resolve();
function queueAudioCapture(task) {
  audioCaptureChain = audioCaptureChain.then(task, task).catch(() => {});
  return audioCaptureChain;
}
musicModeSwitch?.addEventListener("change", () => {
  musicModeStored = String(musicModeSwitch.checked);
  writeStoredValue("meeting.musicMode", musicModeStored);
  refreshOpusDTXSwitch();
  showToast(musicModeSwitch.checked
    ? "Music mode on. Use headphones so others do not hear an echo."
    : "Music mode off");
  // A microphone already captured is re-captured below, so the join-time
  // check in startWebRTC need not do it again.
  if (localStream?.getAudioTracks().length) joinCaptureMusicMode = musicModeEffective();
  const apply = async () => {
    if (localStream?.getAudioTracks().length) {
      // A fresh capture with the new constraints, on the same device and
      // keeping the mute state; replaceTrack keeps the sender's bitrate cap.
      await replaceLocalDevice("audio", selectedDeviceIDs.audio);
    } else if (mediaTestStream) {
      await runDeviceTest();
    }
    // Stereo and DTX reach the encoder through the next remote description
    // (applyRemoteSDPChoices), so a live call renegotiates once now.
    if (peer && renegotiationQueue) await renegotiateLocalMedia();
  };
  queueAudioCapture(apply);
});

function setSelfViewVisibility(visible, notify = true) {
  selfViewVisible = Boolean(visible);
  meetingViewState.showSelfView = selfViewVisible;
  if (selfView) selfView.checked = selfViewVisible;
  writeStoredValue("meeting.showSelfView", String(selfViewVisible));
  if (!selfViewVisible && pinnedParticipantIDs.includes(localParticipantID)) setPinnedParticipant(localParticipantID);
  updateParticipantPagination();
  renderMeetingLayout();
  // Said to screen readers only: the tile, or the button left in its place,
  // already shows the change.
  if (notify && participantFocusStatus) participantFocusStatus.textContent =
    selfViewVisible ? "Self-view shown" : "Self-view hidden; your camera is still on";
}
selfView?.addEventListener("change", () => setSelfViewVisibility(selfView.checked));

// A hidden self-view leaves a small "Show self-view" button where the tile
// last floated, so bringing it back is one tap instead of a trip through
// Settings. Called from updateParticipantPagination, which runs on every
// roster and self-view change, and from updateMediaState on every camera
// change; it touches the DOM only when something changed. Only a camera that
// is sending has a picture to bring back: with it off the button stays away.
// A camera the congestion control paused (data-camera "paused") still counts,
// so the button does not blink while sending recovers.
function updateSelfViewRestore() {
  if (!selfViewRestore) return;
  const local = participantElements.get(localParticipantID);
  const cameraActive = local?.item.dataset.camera === "on" || local?.item.dataset.camera === "paused";
  const show = !selfViewVisible && Boolean(local) && cameraActive;
  if (selfViewRestore.hidden === show) selfViewRestore.hidden = !show;
  if (!show) return;
  // The same fractions of the stage as the tile (setSelfViewPosition); the
  // stylesheet places the button with the tile's sums and its own size.
  const { x, y } = selfViewPositionOf(local.item);
  if (selfViewRestore.style.getPropertyValue("--self-float-x") !== String(x)) {
    selfViewRestore.style.setProperty("--self-float-x", String(x));
  }
  if (selfViewRestore.style.getPropertyValue("--self-float-y") !== String(y)) {
    selfViewRestore.style.setProperty("--self-float-y", String(y));
  }
  // Which half of the stage it is in: toasts on a phone keep clear of a
  // button in the lower half (style.css).
  const edge = y >= 0.5 ? "bottom" : "top";
  if (selfViewRestore.dataset.edge !== edge) selfViewRestore.dataset.edge = edge;
}
selfViewRestore?.addEventListener("click", () => {
  const hadFocus = document.activeElement === selfViewRestore;
  setSelfViewVisibility(true);
  // The button hides itself; keyboard focus moves to the tile it brought back.
  const local = participantElements.get(localParticipantID);
  if (hadFocus && local && !local.item.hidden) local.item.focus({ preventScroll: true });
});
more?.addEventListener("click", () => setOpenPanel("settings", more));
function openPeoplePanel(trigger = participantsButton) {
  setOpenPanel("people", trigger);
  setTimeout(() => {
    if (!peopleList) return;
    peopleList.tabIndex = -1;
    peopleList.focus({ preventScroll: true });
  }, 0);
}
participantsButton?.addEventListener("click", openPeoplePanel);
mobilePeople?.addEventListener("click", () => openPeoplePanel(mobilePeople));
mobileScreen?.addEventListener("click", () => screen?.click());
fullscreenToggle?.addEventListener("click", toggleMeetingFullscreen);
mobileFullscreenToggle?.addEventListener("click", toggleMeetingFullscreen);
mobileReceiveVideo?.addEventListener("click", () => receiveVideo?.click());
// Single-key shortcuts can be turned off (WCAG 2.1.4), for speech input or
// stray key presses; Ctrl/Cmd+D still toggles the mic.
const keyShortcutsSwitch = document.querySelector("#key-shortcuts");
const singleKeyShortcutButtons = [[mic, "M", "Control+D Meta+D"], [camera, "V", ""], [chatToggle, "C", ""], [screen, "S", ""]];
let singleKeyShortcutsEnabled = true;
function applySingleKeyShortcuts(enabled) {
  singleKeyShortcutsEnabled = enabled;
  if (keyShortcutsSwitch) keyShortcutsSwitch.checked = enabled;
  for (const [button, key, chords] of singleKeyShortcutButtons) {
    if (!button) continue;
    if (enabled) button.dataset.shortcut = key;
    else delete button.dataset.shortcut;
    const keys = [enabled ? key : "", chords].filter(Boolean).join(" ");
    if (keys) button.setAttribute("aria-keyshortcuts", keys);
    else button.removeAttribute("aria-keyshortcuts");
  }
}
applySingleKeyShortcuts(readStoredValue("meeting.keyShortcuts") !== "false");
keyShortcutsSwitch?.addEventListener("change", () => {
  applySingleKeyShortcuts(keyShortcutsSwitch.checked);
  writeStoredValue("meeting.keyShortcuts", String(keyShortcutsSwitch.checked));
});
// Pickers, menus and the chat log read letters and Space themselves.
const keyOwningWidgets = "[role='combobox'], [role='listbox'], [role='menu'], [role='log']";
document.addEventListener("keydown", (event) => {
  if (meeting.hidden) return;
  if (isImeKeyEvent(event)) return;
  const isFormField = event.target.matches("input, textarea, select");
  if (event.key === "Escape") {
    // One layer per press, topmost first.
    if (chatEmojiPicker && !chatEmojiPicker.hidden) {
      setChatEmojiPickerOpen(false);
      return;
    }
    if (reactionPicker && !reactionPicker.hidden) {
      setReactionPickerOpen(false);
      return;
    }
    if (connectionPopover && !connectionPopover.hidden) {
      setConnectionPopoverOpen(false);
      return;
    }
    if (meetingViewState.openPanel !== "none" || meeting.classList.contains("sidebar-open") || (chatRail && !chatRail.hidden)) {
      closeOpenPanel();
      return;
    }
    if (document.fullscreenElement === meeting) {
      document.exitFullscreen().catch(() => showToast("Could not exit full screen.", "warning"));
      return;
    }
    if (stageFocusParticipantID) clearStageFocus(true);
    return;
  }
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "d") {
    // The chord works from the chat composer and settings fields too.
    event.preventDefault();
    if (!event.repeat) mic.click();
    return;
  }
  if (event.key === "Tab" && railsAreModal() && meeting.classList.contains("sidebar-open")) {
    const focusable = [...meetingSidebar.querySelectorAll("button, select, input, summary, textarea, [tabindex]")].filter((element) => !element.disabled && element.tabIndex >= 0 && element.offsetParent !== null && !hiddenByClosedDetails(element));
    if (!focusable.length) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus(); }
    else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
    return;
  }
  if (event.key === "Tab" && railsAreModal() && chatRail && !chatRail.hidden && chatRail.classList.contains("is-open")) {
    const focusable = [...chatRail.querySelectorAll("button, textarea, input, select, summary, [tabindex]")]
      .filter((element) => !element.disabled && element.offsetParent !== null);
    if (!focusable.length) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus(); }
    else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
    return;
  }
  if (isFormField) return;
  const key = event.key.toLowerCase();
  const singleKeys = singleKeyShortcutsEnabled && !event.target.closest(keyOwningWidgets);
  // Letter shortcuts must not fire on browser chords such as Ctrl+C or Cmd+S.
  // A held key auto-repeats; a toggle must fire once per press.
  const plainKey = singleKeys && !(event.ctrlKey || event.metaKey || event.altKey) && !event.repeat;
  if (plainKey && key === "m") mic.click();
  else if (plainKey && key === "v") camera.click();
  else if (plainKey && key === "c") chatToggle?.click();
  else if (plainKey && key === "s") screen.click();
  else if (singleKeys && event.key === " " && !event.repeat && mic.getAttribute("aria-pressed") === "false" &&
      !microphoneCaptureMissing() &&
      !event.target.closest("button, [role='button'], a, summary, #chat-rail, #meeting-sidebar")) {
    // Space also activates a focused button and scrolls the open panels (the
    // People list gets focus when it opens); keep push-to-talk out of both.
    // A missing microphone is retried by the mic button, not push-to-talk.
    event.preventDefault();
    mic.click();
    pushToTalkActive = true;
  }
});
document.addEventListener("pointerdown", (event) => {
  if (!connectionPopover || connectionPopover.hidden) return;
  if (connectionPopover.contains(event.target) || event.target.closest?.("#connection")) return;
  setConnectionPopoverOpen(false, null, false);
});
document.addEventListener("pointerdown", (event) => {
  if (reactionPicker && !reactionPicker.hidden &&
      !reactionPicker.contains(event.target) && !reactions?.contains(event.target)) {
    setReactionPickerOpen(false, false);
  }
  if (chatEmojiPicker && !chatEmojiPicker.hidden &&
      !chatEmojiPicker.contains(event.target) && !chatEmoji?.contains(event.target)) {
    setChatEmojiPickerOpen(false);
  }
});
document.addEventListener("keyup", (event) => {
  if (event.key === " " && pushToTalkActive) {
    event.preventDefault();
    releasePushToTalkMicrophone();
    pushToTalkActive = false;
  }
});
// When focus leaves the window mid-hold the Space keyup never arrives, so end
// push-to-talk here rather than leaving the microphone open.
window.addEventListener("blur", () => {
  if (!pushToTalkActive) return;
  pushToTalkActive = false;
  releasePushToTalkMicrophone();
});

function mountDebugParticipants() {
  const mode = typeof parseDebugMode === "function"
    ? parseDebugMode(window.location.search)
    : 0;
  if (meetingLayoutHost) {
    meetingLayoutHost.dataset.debugMode = String(mode);
    meetingLayoutHost.dataset.debugDensity = mode >= 6 ? "compact" : "default";
  }
  if (!mode || !localStream) return;
  const fixtures = typeof chooseDebugParticipants === "function"
    ? chooseDebugParticipants(mode)
    : [];
  if (localParticipantID && participantElements.has(localParticipantID)) {
    setParticipantHandState(localParticipantID, true, 1);
  }
  fixtures.forEach((fixture, index) => {
    const id = fixture.id;
    if (participantElements.has(id)) return;
    addParticipant(fixture);
    const element = participantElements.get(id);
    if (!element) return;
    element.video.srcObject = localStream;
    element.video.autoplay = true;
    element.video.muted = true;
    if (fixture.debugNetwork) {
      Object.entries(fixture.debugNetwork).forEach(([key, value]) => {
        element.item.dataset[key] = String(value);
      });
    }
    element.avatar.hidden = true;
    updateMediaState({
      participant_id: id,
      audio_enabled: fixture.audioEnabled !== false,
      video_enabled: fixture.videoEnabled !== false,
      video_paused: fixture.videoPaused === true
    });
    element.item.classList.toggle("is-speaking", fixture.debugTalking === true && fixture.audioEnabled !== false);
    if (fixture.debugPoorConnection) {
      element.item.dataset.connection = "poor";
      setParticipantQuality(element, "poor");
    }
  });
  updateRaisedHandsUI();
  addChatSystem(`Debug mode: ${mode} participant${mode === 1 ? "" : "s"} mounted`);
}

function readStoredValue(key) {
  try {
    return localStorage.getItem(key);
  } catch (_) {
    return null;
  }
}

function writeStoredValue(key, value) {
  try {
    localStorage.setItem(key, value);
  } catch (_) {
    // Storage is optional; a blocked storage policy must not break the call.
  }
}

const storedName = readStoredValue("meeting.displayName");
if (storedName) nameInput.value = storedName;
if (loginURLPreferences.hasUser) nameInput.value = loginURLPreferences.user;
// With no name saved and none in the link, the field starts with a guest
// name, so Join works at once. It becomes the visitor's own name only when
// they type one: until then it is neither saved nor mirrored into the link,
// or a shared link would hand every recipient the same guest name.
let nameIsGenerated = false;
if (!nameInput.value.trim()) {
  nameInput.value = window.SlowMeetLoginURL.guestName();
  nameIsGenerated = true;
}
// The name the server admitted us under, which has a number appended when
// someone in the room already uses the name asked for.
let localParticipantName = "";
let announcedAssignedName;

let socket;
let socketGeneration = 0;
let peer;
let videoTransceiver;
let audioTransceiver;
let renegotiationChain = Promise.resolve();
let renegotiationQueue;
let localStream;
let localAudioStream;
let localMicrophoneAnalysisTrack;
let localCameraStream;
let localScreenStream;
let screenStream;
let localCameraTrack;
let localScreenTrack;
let cameraOperation;
let cameraRequestedTarget;
let cameraSender;
let cameraSenderPeer;
let cameraSenderNegotiated = false;
let screenSender;
let screenSenderPeer;
let screenShareAdaptation;
let cameraTrack;
let localParticipantID;
let pendingHandState;
let handStatePendingTimer;
const handStatePendingTimeout = 5000;
// Newest server hand_version applied per participant_id. A hand_state older
// than that participant's newest applied version is a reordered echo and is
// dropped; a message without a version is always applied.
const handStateVersions = new Map();
let reconnectToken;
let screenShareOwner;
let screenShareRequest;
let screenShareStartPromise;
let screenShareStopPromise;
let screenShareEnabled = true;
// Phones and tablets have no getDisplayMedia; offering Share there only
// surfaced a raw "is not a function" error.
const screenCaptureSupported = typeof navigator.mediaDevices?.getDisplayMedia === "function";
// Without screen sharing, the Bandwidth group's Screen share limits would
// only set the quality of something this browser can never send.
{
  const screenBandwidthGroup = document.querySelector('[aria-labelledby="bandwidth-screen-title"]');
  if (screenBandwidthGroup && !screenCaptureSupported) screenBandwidthGroup.hidden = true;
}
let serverDefaultProfile = false;
// The server's default video quality from /config; it sets where Automatic
// starts for a browser with no saved profile (initialProfileSelection).
let serverDefaultVideoQuality;
let remoteDescriptionSet = false;
let reconnectTimer;
let connectionMethodSwitchRequested = false;
let intentionalClose = false;
let restartRequested = false;
let iceRestartAttempts = 0;
let iceDisconnectRestartTimer;
// Periodic make-before-break ICE restarts while media rides a TURN/TCP or
// TURN/TLS relay (see relay-rotation.js): some access networks degrade a
// real-time TCP flow ~20 s after it starts, and fresh TURN connections reset
// that window. The check runs on its own timer because updateDiagnostics
// skips hidden tabs, and a backgrounded meeting must keep rotating.
const relayRotation = window.SlowMeetRelayRotation?.createRelayRotation() || null;
let relayRotationTimer;
let relayRotationCheckRunning = false;
// The diagnostics loop's most recent stats report. The rotation check reuses
// it while fresh instead of walking getStats a second time every second; it
// only reads its own when diagnostics is not sampling (a hidden tab).
const sharedStatsMaxAgeMs = 1500;
// In a hidden tab diagnostics sample every third second; the rotation check
// accepts a report that old there instead of fetching its own every second.
const hiddenSharedStatsMaxAgeMs = 3500;
let lastDiagnosticsStats = null;
// Whether the last rotation check found rotation in effect (shown in the
// active-path label).
let relayRotationActive = false;
// The connection method the current peer's ICE configuration was built for.
// It differs from connectionMethod when "Automatic" resolved to a relay.
let appliedConnectionMethod = "auto";
// A connection-method change is applied to the live peer (setConfiguration +
// ICE restart) instead of rejoining. If the restart offer has not arrived and
// connected within this window, the old rejoin path takes over.
const methodSwitchFallbackMs = 8000;
let methodSwitchTimer;
let methodSwitchSettled = false;
// A direct-led connection that dies this soon after first connecting matches
// a path that polices WebRTC UDP (a fresh flow passes briefly, then is cut):
// "Automatic" hands off to a relay at once instead of spending more cycles.
const earlyDirectDeathWindowMs = 20000;
let peerFirstConnectedAtMs = null;
// The last measured path round-trip time, held across a relay rotation's
// candidate-pair switch so the readouts do not blink (holdPathRTT).
let pathRTTHold = null;
// Plain-relay probe (plain-relay-probe.js): while "Automatic" is on a rotating
// relay, test in the background whether a plain relay holds up; if it does,
// rotation is suspended, guarded by the live call's round-trip time.
const plainRelayProbe = window.SlowMeetPlainRelayProbe || null;
const plainRelayGuard = plainRelayProbe?.createSuspensionGuard() || null;
// An explicit plain TURN/TCP or TURN/TLS choice is never overridden, but when
// its flow shows the same stall the user is offered the rotating variant.
const rotationSuggestGuard = plainRelayProbe?.createSuspensionGuard() || null;
let rotationSuggestDismissed = false;
let plainRelaySuspended = false;
// The TCP/TLS relay protocol rotation was last suspended on, for recording a
// verdict when the suspended flow dies instead of merely slowing down.
let plainRelaySuspendedProtocol = null;
let plainRelayProbeChecked = false;
let plainRelayProbeRun = null;
let relayConnectedSinceMs = null;
// After ICE-restart attempts are exhausted, one delayed full reconnect is
// scheduled: closing the socket drives the ordinary reconnect state machine
// (token resume inside the server grace window) instead of stranding the
// client in Offline until a manual retry.
let exhaustedReconnectTimer;
const exhaustedReconnectDelayMs = 3000;
const maxIceRestartAttempts = 3;
// An ice_restart sent into a signaling socket whose path silently died (an
// IP change with no FIN or RST) is never answered, and restartRequested then
// blocks every later restart. 10 s is over 10x the worst measured STUN RTT
// and well inside the server's ICE-failed window.
const iceRestartReplyTimeoutMs = 10000;
let iceRestartReplyTimer;
// When the current socket last delivered any message: one assignment per
// message, read only by the restart reply deadline.
let lastSignalingMessageAtMs = 0;
// Finds a signaling connection that has silently died (dead-connection.js).
let signalingWatchdog;
// Names one press of Join on every retry of it, so that a retry after a lost
// reply takes over the session already made (join_id in protocol.go).
let joinID = "";
// When TURN (relay) candidates were gathered, ICE can nominate the relay pair
// on its own after a direct path dies; give Chrome that window before
// resetting the agent with an ice_restart, which re-nominates the (dying)
// direct pair and starts the disconnect cycle over.
const iceRestartRetryDelayMs = 5000;
const iceRestartRelayGraceDelayMs = 12000;
// Some paths police valid-STUN UDP while also resetting TURN allocations that
// run concurrently with direct-UDP bursts, so "Automatic" sessions can cycle
// direct-led disconnects without ever gathering a relay candidate. After this
// many restarts burned on direct-led cycles, the next reconnect builds the
// peer as TURN/TCP instead (no UDP burst, so the relay allocation gets a clean
// window) for the rest of the session. Explicit user method choices are never
// overridden; the strike count resets on page load.
const autoTurnFailoverStrikesLimit = 2;
let autoTurnFailoverStrikes = 0;
// Chrome can self-recover a cut direct pair for a few seconds: on paths that
// police valid-STUN UDP, every fresh flow briefly works, so ICE oscillates
// disconnected → connected → disconnected and each recovery cancels the
// pending ICE-restart timer (updatePeerConnectionUI) before it can fire —
// the restart-driven strike counting below never runs and the latch never
// fills. Each direct-led disconnect episode therefore counts a strike too
// (noteDirectLedDisconnectEpisode), deduped per episode with this flag.
let directDisconnectCounted = false;
// A direct-led connection that never establishes within this window gets a
// user-facing prompt offering the TURN/TCP method (only when the server
// enables it). Confirmed direct failures are remembered per browser so the
// next "Automatic" join skips the doomed direct attempt entirely.
const directPathPromptDelayMs = 8000;
const directPathMemoryTtlMs = 86400000;
const directUdpFailureStorageKey = "meeting.directUdpFailAt";
// A momentary ICE "connected" transition proves nothing on a path that
// flaps: every restart briefly connected the dying direct pair, which kept
// washing the failover latch clean before it could reach the handoff. Only
// a direct pair that stays live this long proves the path recovered, so
// only that clears the strike latch and the remembered direct-UDP failure.
const directPathStableResetSeconds = 30;
let directPathStableSamples = 0;
let directPathWatchdogTimer;
let reconnectAttempts = 0;
// Set once a socket closed while the device reported no network; an Offline
// reached after that gets one more try when the network returns.
let waitingForNetwork = false;
let wasReconnectResume = false;
const maxReconnectAttempts = 5;
let statsTimer;
let previousStats;
const connectionDiagnosticHistory = [];
const maxConnectionDiagnosticSamples = 30;
const connectionMetrics = {
  status: "Connecting",
  iceState: "new",
  audioState: "No sample",
  incomingVideoState: "No sample",
  outgoingVideoState: "Not active",
  lastSampleAt: null,
  rttMs: null,
  jitterMs: null,
  packetLossPct: null,
  incomingVideoKbps: null,
  outgoingVideoKbps: null,
  incomingAudioKbps: null,
  outgoingAudioKbps: null,
  availableOutgoingKbps: null,
  icePath: null,
  incomingCameraResolution: null,
  incomingCameraFps: null,
  incomingScreenResolution: null,
  incomingScreenFps: null,
  reconnects: 0
};
// Meeting-scoped metrics: the reconnect count and the last meeting's format and
// rate samples must not show in the next meeting joined from the same tab.
function resetMeetingConnectionMetrics() {
  Object.assign(connectionMetrics, {
    reconnects: 0,
    incomingCameraResolution: null,
    incomingCameraFps: null,
    incomingScreenResolution: null,
    incomingScreenFps: null,
    rttMs: null,
    jitterMs: null,
    packetLossPct: null,
    incomingVideoKbps: null,
    outgoingVideoKbps: null,
    incomingAudioKbps: null,
    outgoingAudioKbps: null,
    availableOutgoingKbps: null,
    icePath: null,
    lastSampleAt: null
  });
  updateConnectionMetrics({});
}
let adaptationLevel = 2;
let poorSamples = 0;
let goodSamples = 0;
// The transport-steady streak (countLadderSteadySamples): the slower climb
// for links whose round trip and jitter never read healthy for long.
let steadyStreak = null;
// Lengthens the wait before the next quality climb after a climb that had to
// be stepped back down, so a link between two levels does not flip every few
// seconds (see createClimbBackoff).
const climbBackoff = createClimbBackoff();
let cameraLayer = "medium";
// Track IDs of remote video receivers that took packets in the last stats
// sample; the camera layer shown is the one the SFU is forwarding (B12).
let flowingRemoteVideoTrackIDs = new Set();
let cameraLayerPoorSamples = 0;
let cameraLayerGoodSamples = 0;
// Per-sender camera caps (chooseSenderCameraLayers, simulcast only): the layer
// asked of each remote camera whose cap is below cameraLayer, and the state
// behind the caps (cap and raise streak per sender).
let cameraSenderLayers = {};
let cameraSenderLayerState = {};
// Participant-chosen video limits (video-quality.js). The camera caps shape
// the Custom profile; the screen caps and the incoming camera layer cap apply
// in every profile. Stored values are only normalised here, never lowered to
// the server's limits: those are not known until /config answers.
const videoQuality = window.SlowMeetVideoQuality;
const mediaProfile = window.SlowMeetMediaProfile;
const participantDelay = window.SlowMeetParticipantDelay;
const { clampCameraLayer } = videoQuality;
const userVideoCaps = {
  videoFps: videoQuality.normalizeCap("videoFps", readStoredValue("meeting.videoFpsCap")),
  videoBitrate: videoQuality.normalizeCap("videoBitrate", readStoredValue("meeting.videoBitrateCap")),
  screenFps: videoQuality.normalizeCap("screenFps", readStoredValue("meeting.screenFpsCap")),
  screenBitrate: videoQuality.normalizeCap("screenBitrate", readStoredValue("meeting.screenBitrateCap"))
};
let receiveQualityCap = videoQuality.normalizeCap("receive", readStoredValue("meeting.receiveQuality"));
// False until /config or config_update reports the server's limits; until
// then no option is disabled for being above them.
let hostLimitsKnown = false;
const videoCapSelects = [
  [videoFpsCapSelect, "videoFps"],
  [videoBitrateCapSelect, "videoBitrate"],
  [screenFpsCapSelect, "screenFps"],
  [screenBitrateCapSelect, "screenBitrate"]
];
let criticalSamples = 0;
// The connection's own RTT floor; RTT health is judged relative to it so a
// relayed path with a naturally higher RTT is not read as congested.
const rttBaseline = createRTTBaseline();
let lastPauseCriticalSamples = 0;
let recoverySamples = 0;
// The steady streak of a paused camera's samples (see suspendedSteady).
let pauseSteadyStreak = null;
let videoSuspended = false;
let videoSuspendedAutomatically = false;
let microphoneRequested = false;
let microphoneRetryPending = false;
let cameraRequested = false;
let receiveVideoEnabled = true;
let selfViewVisible = readStoredValue("meeting.showSelfView") !== "false";
let cameraBeforeAudioOnly = false;
const selectedDeviceIDs = {
  audio: readStoredValue("meeting.audioInputDevice") || "",
  video: readStoredValue("meeting.videoInputDevice") || "",
  speaker: readStoredValue("meeting.audioOutputDevice") || ""
};
if (selfView) selfView.checked = selfViewVisible;
meetingViewState.showSelfView = selfViewVisible;
let mediaTestStream;
let audioContext;
let speakerAnimationFrame;
let speakerUpdateTimer;
let lastSpeakerUpdateAt = 0;
let lastConnectionLevel = "";
let connectionLevelSamples = {};
let connectionPopoverFocusTrigger;
const speakerAnalyzers = new Map();
const activeSpeakers = new Set();
const speakerLevels = new Map();
const pendingSpeakerStates = new Map();
const speakerThresholdDb = -45;
const speakerStartHoldMs = 200;
const speakerStopHoldMs = 300;
const speakerActivationDelayMs = 300;
const speakerDeactivationHoldMs = 1000;
const mutedSpeechWarningRepeatIntervalMs = 10000;
let hostLimits = {
  maxVideoBitrate: 500000,
  maxVideoFPS: 30,
  maxAudioBitrate: 256000,
  maxVideoQuality: "high",
  // The tallest camera resolution the server allows, and screen share's own
  // ceilings. A screen ceiling of 0 means the server set none: screen share
  // is then bounded by the video ceilings alone.
  maxCameraQuality: "1080p",
  maxScreenFPS: 0,
  maxScreenBitrate: 0
};
const hostDefaults = {
  videoFPS: 15,
  audioBitrate: 32000,
  // Starting values for a participant who has never chosen. An empty
  // resolution and a 0 limit mean the server leaves the choice at Automatic.
  cameraQuality: "",
  videoBitrate: 0,
  screenFPS: 0,
  screenBitrate: 0
};
let iceServers = [];
let iceTransportPolicy = "all";
let simulcastEnabled = false;
// Opus DTX (silence suppression) for this participant's outgoing audio: the
// participant's stored choice, else the server default from the ICE
// configuration. See opus-dtx.js for how the choice reaches the encoder.
let opusDTXStored = readStoredValue("meeting.opusDtx");
let opusDTXServerDefault = null;
// Music mode for this participant's outgoing audio: stereo Opus, the
// microphone captured without voice processing, and DTX forced off (quiet
// passages of music must not be cut). See music-mode.js.
let musicModeStored = readStoredValue("meeting.musicMode");
// The Music mode choice the latest join or reconnect capture was opened with.
let joinCaptureMusicMode = null;

function musicModeEffective() {
  return window.SlowMeetMusicMode.isOn(musicModeStored);
}

function opusDTXEffective() {
  if (musicModeEffective()) return false;
  return window.SlowMeetOpusDTX.effectivePreference(opusDTXStored, opusDTXServerDefault);
}

function applyOpusDTXChoice(sdp) {
  return window.SlowMeetOpusDTX.applyOpusDTX(sdp, opusDTXEffective());
}

function refreshOpusDTXSwitch() {
  if (opusDTXSwitch) {
    opusDTXSwitch.checked = opusDTXEffective() === true;
    // Music mode keeps silence suppression off; the switch shows that.
    opusDTXSwitch.disabled = musicModeEffective();
  }
}
refreshOpusDTXSwitch();
if (musicModeSwitch) musicModeSwitch.checked = musicModeEffective();

function applyMusicModeChoice(sdp) {
  return window.SlowMeetMusicMode.applyStereoSend(sdp, musicModeEffective());
}

// Video codec for this participant's outgoing camera and screen video (see
// video-codec.js). The server allows a list and names a default, the room can
// only use what every participant's device supports, and the participant may
// pick one in Settings.
const videoCodecSelect = document.querySelector("#video-codec");
const videoCodecNote = document.querySelector("#video-codec-note");
const videoCodecMetric = document.querySelector("#metric-video-codec");
const videoCodecUpgradeDelayMs = 15000;
let videoCodecStored = readStoredValue("meeting.videoCodec") || "auto";
let videoCodecsAllowed = null;
let videoCodecServerDefault = null;
let videoCodecsRoom = null;
// The codec the encoder is asked for through the remote description, or null
// to leave the browser's own order alone.
let videoCodecApplied = null;
let videoCodecUpgradeTimer;
// The codec the last applied remote description asked for; it differs from
// videoCodecApplied while a change waits for this participant to send video.
let videoCodecDescribed = null;
let videoCodecOptionsKey = "";
let videoCodecCpu = { samples: [], lastAt: 0 };
let videoCodecSentAt = 0;
const videoCodecFramesEncoded = new Map();
// Codecs Automatic skips on this device: not smooth to encode, or caught
// CPU-limited during this session.
const videoCodecsAvoided = new Set();
const videoSenderCapabilities = (() => {
  try {
    return RTCRtpSender.getCapabilities("video");
  } catch (_) {
    return null;
  }
})();
const videoReceiverCapabilities = (() => {
  try {
    return RTCRtpReceiver.getCapabilities("video");
  } catch (_) {
    return null;
  }
})();
// The codecs this device sends: what sending, the codec note and the Settings
// picker work with.
const videoCodecsDevice = (() => {
  try {
    return window.SlowMeetVideoCodec.deviceCodecs(videoSenderCapabilities, videoReceiverCapabilities);
  } catch (_) {
    return null;
  }
})();
// Newer codecs this device cannot send but plays in hardware. The join claim
// lists them too (videoCodecsClaim), so a phone that only decodes AV1 does
// not take AV1 away from the room. Filled once by the probe below.
const videoCodecsHardwareDecoded = new Set();
const videoCodecDecodeProbe = (() => {
  if (!videoCodecsDevice || !navigator.mediaCapabilities?.decodingInfo) return Promise.resolve();
  const contentTypes = { av1: "video/AV1", vp9: "video/VP9" };
  return Promise.all(window.SlowMeetVideoCodec.decodeClaimCodecs
    .filter((codec) => !videoCodecsDevice.includes(codec))
    .map((codec) => {
      try {
        return navigator.mediaCapabilities.decodingInfo({
          type: "webrtc",
          video: { contentType: contentTypes[codec], width: 640, height: 360, bitrate: 400000, framerate: 15 }
        }).then((info) => {
          if (window.SlowMeetVideoCodec.decodesInHardware(info)) videoCodecsHardwareDecoded.add(codec);
        }, () => {});
      } catch (_) {
        // Browsers without the "webrtc" configuration type reject it here.
        return undefined;
      }
    }));
})();
// The join waits for the probe, but never longer than this after page load:
// a claim without the decode-only codecs is the safe side.
const videoCodecClaimReady = Promise.race([
  videoCodecDecodeProbe, new Promise((resolve) => setTimeout(resolve, 1000))
]);
function videoCodecsClaim() {
  return window.SlowMeetVideoCodec.claimCodecs(
    videoCodecsDevice, videoReceiverCapabilities, videoCodecsHardwareDecoded);
}
// With simulcast on, the camera can only use a codec this browser sends as
// separate layers. A codec that turned out to be packed into one stream after
// all is left out for the rest of the session (noteSimulcastLayerMode).
// videoCodecsLayerable is filled by the capability query further down.
const videoCodecsLayerable = new Set();
const videoCodecsNotSimulcast = new Set();
// Codecs this device lists but turned out unable to encode at all; they are
// treated as unsupported for the rest of the session.
const videoCodecsBroken = new Set();
// Codecs this device has encoded at least one frame in during this session.
const videoCodecsProven = new Set();
let videoCodecStalledSince = 0;
let videoCodecStallCheckedAt = 0;

function videoCodecsUsableDevice() {
  return videoCodecsDevice ? videoCodecsDevice.filter((codec) => !videoCodecsBroken.has(codec)) : videoCodecsDevice;
}
let videoSimulcastModeSamples = [];
let videoSimulcastModeSample = { at: 0, modes: [] };

function videoSimulcastCodecs() {
  if (!simulcastEnabled) return null;
  return window.SlowMeetVideoCodec.simulcastCapableCodecs(videoCodecsLayerable)
    .filter((codec) => !videoCodecsNotSimulcast.has(codec));
}

// A simulcast camera about to send VP9 or AV1 gets a scalability mode on every
// layer first (see video-codec.js). With the codec arriving first, Chromium
// would pack the layers into one stream until the mode followed, and viewers
// of the other layers would lose the picture meanwhile.
function ensureSimulcastLayerMode(codec) {
  const run = async () => {
    const sender = cameraSender;
    if (!simulcastEnabled || !sender?.track || !window.SlowMeetVideoCodec.needsLayerMode(codec)) return;
    const parameters = sender.getParameters();
    if (!Array.isArray(parameters.encodings) || parameters.encodings.length < 2) return;
    const wanted = window.SlowMeetVideoCodec.simulcastEncodings(parameters.encodings, codec);
    if (wanted.every((encoding, index) => encoding.scalabilityMode === parameters.encodings[index].scalabilityMode)) return;
    parameters.encodings.forEach((encoding, index) => {
      encoding.scalabilityMode = wanted[index].scalabilityMode;
    });
    await sender.setParameters(parameters);
  };
  senderParameterChain = senderParameterChain.then(run, run);
  return senderParameterChain;
}

// Called with the scalability mode of each simulcast stream of a stats
// sample. If the browser reports several spatial layers in one stream for a
// few samples in a row, the codec is given up for simulcast.
function noteSimulcastLayerMode(scalabilityMode) {
  const now = Date.now();
  if (now - videoSimulcastModeSample.at >= 900) {
    if (videoSimulcastModeSample.at) {
      videoSimulcastModeSamples.push(videoSimulcastModeSample.modes);
      if (videoSimulcastModeSamples.length > 5) videoSimulcastModeSamples.shift();
    }
    videoSimulcastModeSample = { at: now, modes: [] };
    const codec = videoCodecApplied;
    if (window.SlowMeetVideoCodec.simulcastCollapsed(videoSimulcastModeSamples)) {
      videoSimulcastModeSamples = [];
      videoCodecsNotSimulcast.add(codec);
      showToast(`This browser cannot send ${window.SlowMeetVideoCodec.codecLabel(codec)} as simulcast layers. Switching codec.`, "warning");
      updateVideoCodecChoice(true);
    }
  }
  videoSimulcastModeSample.modes.push(scalabilityMode || "");
}

function videoCodecRoomList() {
  return videoCodecsRoom || videoCodecsAllowed;
}

function videoCodecChoice() {
  return window.SlowMeetVideoCodec.effectiveChoice(videoCodecStored, videoCodecsAllowed);
}

function videoCodecTarget() {
  return window.SlowMeetVideoCodec.chooseSendCodec({
    stored: videoCodecChoice(), serverDefault: videoCodecServerDefault,
    roomCodecs: videoCodecRoomList(), device: videoCodecsUsableDevice(),
    avoid: videoCodecsAvoided, simulcastCodecs: videoSimulcastCodecs()
  });
}

function applyVideoCodecChoice(sdp) {
  videoCodecDescribed = videoCodecApplied;
  return window.SlowMeetVideoCodec.preferVideoCodec(sdp, videoCodecApplied);
}

function applyRemoteSDPChoices(sdp) {
  return applyVideoCodecChoice(applyMusicModeChoice(applyOpusDTXChoice(sdp)));
}

// What this browser declares about receiving, applied to every description
// it creates before it is set: it decodes Opus in stereo (music-mode.js).
// A description the rewrite leaves unchanged is passed through as it is.
function applyLocalSDPChoices(description) {
  const sdp = window.SlowMeetMusicMode.addStereoReceive(description.sdp);
  return sdp === description.sdp ? description : { type: description.type, sdp };
}

function videoCodecNoteText() {
  return window.SlowMeetVideoCodec.codecNote({
    applied: videoCodecApplied, stored: videoCodecChoice(), serverDefault: videoCodecServerDefault,
    roomCodecs: videoCodecRoomList(), device: videoCodecsUsableDevice(),
    avoided: videoCodecsAvoided, simulcastCodecs: videoSimulcastCodecs()
  });
}

function refreshVideoCodecUI() {
  const { codecLabel } = window.SlowMeetVideoCodec;
  if (videoCodecSelect) {
    const allowed = videoCodecsAllowed || [];
    // The entries are rebuilt only when they would differ: replacing them
    // closes the picker if the participant has it open.
    const optionsKey = JSON.stringify([videoCodecServerDefault, allowed, videoCodecsDevice]);
    if (optionsKey !== videoCodecOptionsKey) {
      videoCodecOptionsKey = optionsKey;
      const automatic = document.createElement("option");
      automatic.value = "auto";
      automatic.textContent = videoCodecServerDefault
        ? `Automatic (${codecLabel(videoCodecServerDefault)})` : "Automatic";
      videoCodecSelect.replaceChildren(automatic, ...allowed.map((codec) => {
        const supported = !videoCodecsDevice || videoCodecsDevice.includes(codec);
        const option = document.createElement("option");
        option.value = codec;
        option.textContent = supported ? codecLabel(codec) : `${codecLabel(codec)} (not supported on this device)`;
        option.disabled = !supported;
        // A codec the device can use says how it compares; the row shows an
        // option's title under its name.
        if (supported) option.title = videoQuality.codecEfficiencyLabel(codec);
        return option;
      }));
    }
    videoCodecSelect.value = allowed.includes(videoCodecStored) ? videoCodecStored : "auto";
  }
  if (videoCodecNote) videoCodecNote.textContent = videoCodecNoteText();
}

function sendingVideo() {
  return [cameraSender, screenSender].some((sender) => sender?.track?.readyState === "live");
}

// Recomputes the codec to send with. immediate applies it now; otherwise a
// move to a newer codec waits until the room has held still (planCodecChange).
function updateVideoCodecChoice(immediate) {
  clearTimeout(videoCodecUpgradeTimer);
  const target = videoCodecTarget();
  const plan = window.SlowMeetVideoCodec.planCodecChange({
    target, applied: videoCodecApplied, roomCodecs: videoCodecRoomList(), immediate
  });
  if (plan === "hold") {
    videoCodecUpgradeTimer = setTimeout(() => updateVideoCodecChoice(true), videoCodecUpgradeDelayMs);
  } else if (plan === "apply") {
    videoCodecApplied = target;
    videoCodecCpu = { samples: [], lastAt: 0 };
    screenShareAdaptation?.codecChanged();
    // The choice reaches the encoder through the next remote description
    // (applyRemoteSDPChoices), so a call that is sending video renegotiates
    // once to apply it. A participant who sends none has nothing to switch;
    // the description is brought up to date when their video starts
    // (noteOutboundVideoStat).
    const renegotiate = () => {
      if (peer && renegotiationQueue && sendingVideo()) renegotiateLocalMedia().catch(() => {});
    };
    // A simulcast camera gets its layers ready for the new codec before the
    // negotiation that switches to it.
    videoSimulcastModeSamples = [];
    ensureSimulcastLayerMode(target).then(renegotiate, renegotiate);
  }
  refreshVideoCodecUI();
}

function noteServerVideoCodecs(allowed, serverDefault) {
  const { isCodec } = window.SlowMeetVideoCodec;
  if (Array.isArray(allowed)) videoCodecsAllowed = allowed.filter((codec) => isCodec(codec));
  if (isCodec(serverDefault)) videoCodecServerDefault = serverDefault;
  updateVideoCodecChoice(true);
}

function noteRoomVideoCodecs(room, immediate) {
  if (!Array.isArray(room)) return;
  videoCodecsRoom = room.filter((codec) => window.SlowMeetVideoCodec.isCodec(codec));
  updateVideoCodecChoice(immediate);
}

// Called for every outbound video stream of each stats sample. In Automatic, a
// newer codec the encoder cannot keep up with is given up for this session.
function noteOutboundVideoStat(mimeType, limitationReason, streamID, framesEncoded, rid, scalabilityMode) {
  const codecs = window.SlowMeetVideoCodec;
  if (simulcastEnabled && rid && codecs.needsLayerMode(videoCodecApplied) &&
      codecs.codecNameFromMime(mimeType) === videoCodecApplied) {
    noteSimulcastLayerMode(scalabilityMode);
  }
  // A camera that was turned off keeps its stream in the stats, so only a
  // stream that encoded frames since the last sample counts as sending.
  const encoded = Number(framesEncoded) || 0;
  const advanced = encoded > (videoCodecFramesEncoded.get(streamID) ?? 0);
  videoCodecFramesEncoded.set(streamID, encoded);
  if (!advanced || !mimeType) return;
  const sending = codecs.codecNameFromMime(mimeType);
  if (sending) videoCodecsProven.add(sending);
  videoCodecSentAt = Date.now();
  if (videoCodecMetric) setTextIfChanged(videoCodecMetric, codecs.codecLabel(sending) || mimeType);
  // This video started after the codec choice last changed, so its encoder
  // still follows a description written for the earlier choice.
  if (videoCodecDescribed !== videoCodecApplied && peer && renegotiationQueue) {
    videoCodecDescribed = videoCodecApplied;
    renegotiateLocalMedia().catch(() => {});
  }
  if (!codecs.cpuFallbackWatched({ sending, applied: videoCodecApplied, stored: videoCodecChoice() })) {
    if (videoCodecCpu.samples.length !== 0 || videoCodecCpu.lastAt !== 0) videoCodecCpu = { samples: [], lastAt: 0 };
    return;
  }
  videoCodecCpu = codecs.addCpuSample(videoCodecCpu, { now: Date.now(), cpuLimited: limitationReason === "cpu" });
  if (!codecs.cpuFallbackDue(videoCodecCpu.samples)) return;
  videoCodecsAvoided.add(sending);
  showToast(`${codecs.codecLabel(sending)} is too heavy for this device. Switching to an older codec.`, "warning");
  updateVideoCodecChoice(true);
}

// The codec row in the connection details goes back to "Not active" once no
// stream has encoded a frame for a few stats samples.
setInterval(() => {
  const now = Date.now();
  const encodedRecently = videoCodecSentAt && now - videoCodecSentAt <= 3500;
  if (videoCodecMetric && videoCodecSentAt && !encodedRecently) {
    videoCodecSentAt = 0;
    videoCodecMetric.textContent = "Not active";
  }
  // A live, enabled camera always produces frames. If it produces none in
  // the codec in use, the browser has no working encoder for that codec
  // (stalledFallbackDue), and the codec is dropped for this device. Only the
  // camera is judged: a shared screen that does not change sends no frames.
  // The verdict needs certainty; encoderSilenceCounts decides from these
  // facts whether anything else could explain the silence.
  const camera = cameraSender?.track;
  const onTime = now - videoCodecStallCheckedAt < 2500;
  videoCodecStallCheckedAt = now;
  if (encodedRecently) {
    videoCodecStalledSince = 0;
    return;
  }
  // encoderSilenceCounts is a pure conjunction, so a camera that is not live
  // already yields false; the && guards skip the getParameters and
  // getTransceivers reads unless the camera is live.
  const cameraLive = camera?.readyState === "live" && camera.enabled && !camera.muted;
  const expecting = window.SlowMeetVideoCodec.encoderSilenceCounts({
    onTime,
    connected: peer?.connectionState === "connected",
    signalingStable: peer?.signalingState === "stable",
    codec: videoCodecApplied,
    proven: videoCodecsProven.has(videoCodecApplied),
    cameraLive,
    encodingActive: cameraLive &&
      cameraSender.getParameters().encodings.some((encoding) => encoding.active !== false),
    lineNegotiated: cameraLive && Boolean(peer) && peer.getTransceivers().some((transceiver) =>
      transceiver.sender === cameraSender && /send/.test(transceiver.currentDirection || ""))
  });
  if (!expecting || encodedRecently) {
    videoCodecStalledSince = 0;
    return;
  }
  if (!videoCodecStalledSince) videoCodecStalledSince = now;
  const codec = videoCodecApplied;
  if (!window.SlowMeetVideoCodec.stalledFallbackDue(now - videoCodecStalledSince, codec)) return;
  videoCodecStalledSince = 0;
  videoCodecsBroken.add(codec);
  showToast(`This device cannot send ${window.SlowMeetVideoCodec.codecLabel(codec)}. Switching codec.`, "warning");
  updateVideoCodecChoice(true);
}, 1000);

videoCodecSelect?.addEventListener("change", () => {
  videoCodecStored = videoCodecSelect.value;
  writeStoredValue("meeting.videoCodec", videoCodecStored);
  updateVideoCodecChoice(true);
  showToast(videoCodecApplied
    ? `Sending ${window.SlowMeetVideoCodec.codecLabel(videoCodecApplied)} video`
    : "Video codec set to automatic");
});

// Some devices list a codec they cannot encode in real time. Where the browser
// can say so, Automatic skips those codecs from the start.
if (videoCodecsDevice && navigator.mediaCapabilities?.encodingInfo) {
  [["av1", "video/AV1"], ["vp9", "video/VP9"]].forEach(([codec, contentType]) => {
    if (!videoCodecsDevice.includes(codec)) return;
    try {
      navigator.mediaCapabilities.encodingInfo({
        type: "webrtc",
        video: { contentType, width: 640, height: 360, bitrate: 400000, framerate: 15 }
      }).then((info) => {
        if (info && (info.supported === false || info.smooth === false)) {
          videoCodecsAvoided.add(codec);
          updateVideoCodecChoice(true);
        }
      }).catch(() => {});
    } catch (_) {
      // Browsers without the "webrtc" configuration type reject it here.
    }
  });
}
// Whether this browser keeps simulcast layers apart for a newer codec: it must
// accept the single-spatial-layer scalability mode and reject one that does
// not exist. A browser that ignores the field accepts both, and would pack the
// layers into one stream.
if (videoCodecsDevice && navigator.mediaCapabilities?.encodingInfo) {
  const acceptsLayerMode = (contentType, scalabilityMode) => navigator.mediaCapabilities.encodingInfo({
    type: "webrtc",
    video: { contentType, width: 640, height: 360, bitrate: 400000, framerate: 15, scalabilityMode }
  }).then((info) => info?.supported === true, () => false);
  [["av1", "video/AV1"], ["vp9", "video/VP9"]].forEach(([codec, contentType]) => {
    if (!videoCodecsDevice.includes(codec)) return;
    try {
      Promise.all([acceptsLayerMode(contentType, "L1T1"), acceptsLayerMode(contentType, "L9T9")])
        .then(([layered, anything]) => {
          if (!layered || anything) return;
          videoCodecsLayerable.add(codec);
          updateVideoCodecChoice(true);
        });
    } catch (_) {
      // Browsers without the "webrtc" configuration type reject it here.
    }
  });
}
refreshVideoCodecUI();
const connectionMethodOptions = new Map();
let connectionMethod = loginURLPreferences.connectionType ||
  readStoredValue("meeting.connectionMethod") || "auto";
// True while the saved method is only set aside because the ICE configuration
// could not be fetched; the next successful response brings it back.
let connectionMethodSetAside = false;
let iceConfigRequest;
let iceCredentialRequest;
let iceCredentialRequestToken;
let iceConfigRequestVersion = 0;
async function refreshICEConfig(sessionToken) {
  if (!sessionToken && iceConfigRequest) return iceConfigRequest;
  if (sessionToken && iceCredentialRequest && iceCredentialRequestToken === sessionToken) {
    return iceCredentialRequest;
  }
  const requestVersion = ++iceConfigRequestVersion;
  const endpoint = sessionToken ? "/ice-config/credentials" : "/ice-config";
  const headers = sessionToken ? { Authorization: `Bearer ${sessionToken}` } : {};
  const request = (async () => {
    try {
      const config = await window.SlowMeetDeadConnection.fetchPastDeadConnection(
        endpoint, { cache: "no-store", headers });
      // A delayed public discovery request must not overwrite credentials from
      // the admitted-session response.
      if (requestVersion !== iceConfigRequestVersion) return false;
      if (config.ice_transport_policy === "relay" || config.ice_transport_policy === "all") {
        iceTransportPolicy = config.ice_transport_policy;
      }
      simulcastEnabled = config.simulcast_enabled === true;
      if (receiveQualityRow) receiveQualityRow.hidden = !simulcastEnabled;
      if (receiveQualityHelp) receiveQualityHelp.hidden = !simulcastEnabled;
      if (receiveQualityGroup) receiveQualityGroup.hidden = !simulcastEnabled;
      opusDTXServerDefault = typeof config.opus_dtx_enabled === "boolean" ? config.opus_dtx_enabled : null;
      refreshOpusDTXSwitch();
      updateVideoCodecChoice(true);
      relayRotation?.setIntervalSeconds(Number(config.turn_tcp_rotate_seconds));
      connectionMethodOptions.clear();
      if (Array.isArray(config.connection_methods)) {
        config.connection_methods.forEach((method) => {
          if (!method || typeof method.id !== "string") return;
          connectionMethodOptions.set(method.id, method);
        });
      }
      connectionMethodOptions.set("auto", connectionMethodOptions.get("auto") || {
        id: "auto", label: "Automatic", enabled: true
      });
      if (Array.isArray(config.ice_servers)) {
        iceServers = config.ice_servers.map((server) => {
          const urls = Array.isArray(server.urls) ?
            server.urls.filter((url) => typeof url === "string" && url.length > 0) : [];
          if (urls.length === 0) return null;
          const normalized = { urls };
          if (typeof server.username === "string" && server.username) normalized.username = server.username;
          if (typeof server.credential === "string" && server.credential) normalized.credential = server.credential;
          return normalized;
        }).filter(Boolean);
      }
      if (connectionMethodSetAside) {
        connectionMethodSetAside = false;
        connectionMethod = readStoredValue("meeting.connectionMethod") || "auto";
      }
      refreshConnectionMethodSelectors();
      return true;
    } catch (_) {
      if (requestVersion === iceConfigRequestVersion && connectionMethodOptions.size === 0) {
        connectionMethodOptions.set("auto", {id: "auto", label: "Automatic", enabled: true});
        iceServers = [];
        // Not the server's answer: fall back to Automatic for now, but do
        // not overwrite the saved choice because one request failed.
        refreshConnectionMethodSelectors({ authoritative: false });
      }
      return false;
    }
  })();
  if (!sessionToken) {
    iceConfigRequest = request;
    request.finally(() => {
      if (iceConfigRequest === request) iceConfigRequest = undefined;
    });
  } else {
    iceCredentialRequest = request;
    iceCredentialRequestToken = sessionToken;
    request.finally(() => {
      if (iceCredentialRequest === request) {
        iceCredentialRequest = undefined;
        iceCredentialRequestToken = undefined;
      }
    });
  }
  return request;
}
const iceConfigReady = refreshICEConfig(undefined);

// authoritative: the method list came from the server. Only then is a saved
// method that is no longer offered replaced in storage.
function refreshConnectionMethodSelectors({ authoritative = true } = {}) {
  [joinConnectionMethod, settingsConnectionMethod].forEach((select) => {
    if (!select) return;
    [...select.options].forEach((option) => {
      const method = connectionMethodOptions.get(option.value);
      option.disabled = !method?.enabled;
      option.textContent = method?.label || option.textContent.replace(/ \(.*\)$/, "");
      if (!method?.enabled) option.textContent += ` (${method?.reason || "unavailable"})`;
      option.title = method?.reason || "";
    });
    select.value = connectionMethodOptions.get(connectionMethod)?.enabled ? connectionMethod : "auto";
  });
  const selectedMethod = connectionMethodOptions.get(connectionMethod);
  if (!selectedMethod?.enabled) {
    connectionMethod = "auto";
    if (authoritative) writeStoredValue("meeting.connectionMethod", connectionMethod);
    else connectionMethodSetAside = true;
  }
  const reason = connectionMethodOptions.get(connectionMethod)?.reason;
  if (joinConnectionMethodHelp) {
    joinConnectionMethodHelp.textContent = reason ||
      "Leave this on Automatic unless calls keep reconnecting.";
  }
  // The sidebar line speaks only when the chosen method has something to
  // say (why it is unavailable); the label already names the control.
  if (settingsConnectionMethodHelp) settingsConnectionMethodHelp.textContent = reason || "";
  updateConnectionMethodSummary();
  syncLoginURL();
}

function syncLoginURL() {
  const url = window.SlowMeetLoginURL.update(
    window.location.href,
    nameIsGenerated ? "" : nameInput.value,
    joinConnectionMethod?.value || connectionMethod
  );
  window.history.replaceState(window.history.state, "", url);
}

function updateConnectionMethodSummary() {
  const method = connectionMethodOptions.get(connectionMethod);
  if (connectionPreference) setTextIfChanged(connectionPreference, `Connection method: ${method?.label || "Automatic"}`);
}

// The Live status card shows the transport actually in use (from the selected
// candidate pair), which can differ from the chosen method: "Automatic"
// starts direct and converges on the relay when the path kills direct UDP.
function describeActivePath(icePath) {
  if (!icePath) return "measuring…";
  if (icePath.startsWith("TURN")) {
    const protocol = icePath.split("/")[1];
    return protocol ? `relay — TURN over ${protocol}` : "relay — TURN";
  }
  const protocol = icePath.split("/")[1];
  return protocol ? `direct — ${protocol}` : "direct";
}

function updateConnectionActivePath() {
  if (connectionActivePath) {
    const rotating = relayRotationActive && connectionMetrics.icePath?.startsWith("TURN") ? " (rotating)" : "";
    setTextIfChanged(connectionActivePath, `Using: ${describeActivePath(connectionMetrics.icePath)}${rotating}`);
  }
}

function scheduleConnectionMethodReconnect() {
  clearTimeout(reconnectTimer);
  reconnectTimer = setTimeout(() => {
    // The "online" listener treats a set reconnectTimer as a pending reconnect.
    reconnectTimer = undefined;
    if (!connectionMethodSwitchRequested || intentionalClose || meeting.hidden) return;
    connectionMethodSwitchRequested = false;
    reconnectAttempts = 0;
    resetMediaConnection();
    connectSocket(nameInput.value.trim(), passwordInput.value);
  }, 0);
}

function selectConnectionMethod(methodID) {
  const method = connectionMethodOptions.get(methodID);
  if (!method?.enabled) {
    showStatus(method?.reason || "That connection method is unavailable.", { level: "error" });
    refreshConnectionMethodSelectors();
    return false;
  }
  if (connectionMethod === methodID) return true;
  connectionMethod = methodID;
  connectionMethodSetAside = false;
  autoTurnFailoverStrikes = 0;
  rotationSuggestDismissed = false;
  hideRotationSuggestBanner();
  hidePathFallbackBanner();
  clearTimeout(directPathWatchdogTimer);
  directPathWatchdogTimer = undefined;
  writeStoredValue("meeting.connectionMethod", methodID);
  refreshConnectionMethodSelectors();
  if (!meeting.hidden) {
    if (switchConnectionMethodInPlace()) {
      showStatus(`Switched to ${method.label}.`, statusConfirmationOptions);
      return true;
    }
    reconnectWithConnectionMethod(method.label);
  }
  return true;
}

function reconnectWithConnectionMethod(label) {
  connectionMethodSwitchRequested = true;
  clearTimeout(reconnectTimer);
  const readyState = socket?.readyState;
  if (readyState === WebSocket.OPEN || readyState === WebSocket.CONNECTING) {
    showStatus(`Switching to ${label}. Reconnecting…`);
    abandonSocket(socket);
  } else {
    // CLOSING too: an abandoned socket stays CLOSING for up to 60 s and its
    // close event is stale, so nothing else would start this reconnect.
    intentionalClose = false;
    scheduleConnectionMethodReconnect();
  }
}

// "Use relay" under Automatic moves this session to the relay the way the
// automatic handoff does. The saved method stays Automatic, so later joins go
// direct again once the remembered direct-UDP failure expires.
function useRelayForThisSession() {
  const relayMethod = autoRelayFallbackMethod();
  if (!relayMethod || meeting.hidden) return;
  recordDirectUdpFailure();
  autoTurnFailoverStrikes = autoTurnFailoverStrikesLimit;
  const label = connectionMethodOptions.get(relayMethod)?.label || "relay";
  if (switchConnectionMethodInPlace()) {
    showStatus(`Switched to ${label}.`, statusConfirmationOptions);
    return;
  }
  reconnectWithConnectionMethod(label);
}

function filteredICEServers(methodID) {
  return window.SlowMeetConnectionMethods.filterICEServers(iceServers, methodID);
}
const pendingCandidates = [];
// Adds the candidates queued while remoteDescriptionSet was false. Every
// path that restores remoteDescriptionSet after a rolled-back or failed offer
// must call this, or candidates that arrived during the window stay queued
// until the next server offer.
async function flushPendingCandidates(targetPeer) {
  if (!remoteDescriptionSet) return;
  await Promise.allSettled(pendingCandidates.splice(0).map((candidate) =>
    targetPeer.addIceCandidate(candidate).catch((error) => {
      console.warn("Dropping unusable queued ICE candidate", error);
    })));
}
const participantElements = new Map();
const participantRemovalTimers = new Map();
const remoteAudioElements = new Set();
const participantQualitySamples = new Map();
// The camera sender's cumulative outbound packet counters, keyed by the
// outbound-rtp stat id: the previous sample each diagnostics tick deltas
// against to measure the sender's own uplink loss (inbound-rtp cannot see
// it — the classifier's loss inputs are receive-side only).
const cameraUplinkSamples = new Map();
// The SFU sends a receiver report about once a second; a loss figure older
// than this is no longer evidence about the uplink.
const cameraUplinkReportMaxAgeMs = 3000;
const remoteTrackOwners = new Map();
const remoteTrackRoles = new Map();
const remoteReceiverOwners = new Map();
// Each remote sender's own uplink loss and jitter, as it reported them and the
// server relayed them (source_quality). The own-link estimate discounts them,
// so a sender's bad uplink is not charged to this participant's link (B1).
const remoteSourceQuality = new Map();
// How long a sender's source_quality report still speaks for its uplink.
const remoteSourceQualityMaxAgeMs = 5000;
// What each remote participant uploads (camera, screen, microphone: profile
// and rate), as it reported it and the server relayed it (publish_stats),
// normalized by mediaProfile.normalizePublishStats. The People panel shows
// it; localPublishStats is the same for this participant, from its own
// senders, refreshed on every stats tick and reported in network_state.
const remotePublishStats = new Map();
// Each remote participant's round trip to the server, relayed with its
// uploads, and the meter that estimates its delay from it for the People
// panel. The meter reads playout statistics only while the panel is open.
const remoteRoundTrips = new Map();
const delayMeter = participantDelay?.createDelayMeter();
let localPublishStats = null;
// The last publish report sent in network_state, when, and on which socket:
// a report goes out only when it changed (mediaProfile.publishReportChanged)
// or the socket is new, so a steady sender adds nothing to its upload.
let lastSentPublish = null;
let lastSentPublishAt = 0;
let lastSentPublishSocket = null;
// The socket the server was told this participant's People panel is open
// on; the server sends publish_stats only to open panels.
let publishStatsSubscribedSocket = null;
// Pending re-send after the server refused a subscription (notePublishStatsRefused).
let publishStatsRetryTimer;
// The socket the server has admitted this participant on (its participant
// message arrived); the two reports above wait for it, since a message sent
// before admission is refused.
let publishAdmittedSocket = null;
// This participant's own download as the SFU measures it from this browser's
// transport-cc feedback (downlink_quality): { lossPct, jitterMs, at }, or
// null before the first one.
let serverDownlink = null;
// When the server last said every receiver of this participant's video is on
// an overloaded download (viewers_overloaded), or null once it said that
// ended. It repeats the word every second while it holds, so one older than
// viewersOverloadedMaxAgeMs is stale (a lost connection, an older server).
let viewersOverloadedAt = null;
const viewersOverloadedMaxAgeMs = 3000;
// The same for a listener of the own microphone; voiceCap lowers the voice
// while it lasts (createVoiceCap in adaptation-policy.js).
let listenersOverloadedAt = null;
const voiceCap = createVoiceCap();
const voiceOnlyHold = createVoiceOnlyHold();
const pauseRecovery = createPauseRecovery();
const ownDelayMemory = createOwnDelayMemory();
const answerWait = createAnswerWait();
const skippedFrameWatch = createSkippedFrameWatch();
const freezeMemory = createFreezeMemory();
const sampleVoiceUplinkLoss = createVoiceUplinkLoss();

// The microphone's bitrate: the chosen or the profile's one, under the cap
// for overloaded listeners and for a voice-only call on a slow upload. A
// quality the participant picked, and Music mode, are kept as they are.
function voiceUploadBitrate(profileAudioBitrate) {
  const bitrate = resolveAudioUploadBitrate(selectedAudioUploadQuality, profileAudioBitrate, hostLimits.maxAudioBitrate);
  if (!voiceCapApplies()) return bitrate;
  return Math.min(bitrate, voiceCap.cap() ?? bitrate, voiceOnlyHold.cap() ?? bitrate);
}

function voiceCapApplies() {
  return selectedAudioUploadQuality === "auto" && !musicModeEffective();
}

async function updateVoiceCap(sample) {
  const overloaded = listenersOverloadedAt !== null && Date.now() - listenersOverloadedAt <= viewersOverloadedMaxAgeMs;
  const before = [voiceCap.cap(), voiceOnlyHold.cap()];
  const held = voiceOnlyHold.tick({ ...sample, profileBitrate: lastProfileAudioBitrate });
  if ((voiceCap.tick(overloaded, lastAppliedAudioBitrate) === before[0] && held === before[1]) ||
      !voiceCapApplies()) return;
  await applyProfile(profile.value, peer, screenStream || localStream, { audioOnly: true });
}
// The camera uplink's jitter from the latest SFU receiver report, reported in
// network_state alongside the uplink loss.
let cameraUplinkJitterMs = null;
// The microphone uplink's jitter from the SFU's receiver reports. A sender
// that paused its camera on a bad uplink has no camera report, but its audio
// still crosses the same queue, so receivers discount it per stream kind.
let audioUplinkJitterMs = null;
// Every track event bound to a remote participant's tile, kept so a resumed
// participant's still-live tracks can be bound again (remote-track-memory.js).
const remoteTrackMemory = typeof createRemoteTrackMemory === "function" ? createRemoteTrackMemory() : null;
const remoteCameraLayerTracks = new Map();
const remoteScreenTracks = new Map();
const participantQualityLabels = {
  good: "good",
  degraded: "degraded",
  poor: "poor",
  unknown: "unknown"
};
const storedProfile = readStoredValue("meeting.bandwidthProfile");
const cameraQualityPresets = {
  "1080p": { width: 1920, height: 1080, fps: 30 },
  "720p": { width: 1280, height: 720, fps: 60 },
  "480p": { width: 854, height: 480, fps: 24 },
  "360p": { width: 640, height: 360, fps: 15 },
  "240p": { width: 426, height: 240, fps: 15 }
};
// "auto" sets no resolution of its own: the camera is captured as tall as
// the server allows (limitedCameraPreset) and the frame rate and bitrate
// limits, or the ladder, decide the rest.
const cameraQualityOptions = ["auto", ...Object.keys(cameraQualityPresets), "off"];
const storedCameraQuality = readStoredValue("meeting.cameraQuality");
let selectedCameraQuality = cameraQualityOptions.includes(storedCameraQuality) ? storedCameraQuality : "360p";
// Outgoing audio bitrate choice, separate from the video upload quality.
// "auto" keeps the audio bitrate the video profile carries (see
// resolveAudioUploadBitrate in adaptation-policy.js).
const storedAudioUploadQuality = readStoredValue("meeting.audioUploadQuality");
let selectedAudioUploadQuality = isAudioUploadQuality(storedAudioUploadQuality) ? storedAudioUploadQuality : "auto";
// The last camera quality that was not "off": Custom keeps its size from it
// while the camera is off (screen share still resolves the Custom ladder).
let lastCameraQuality = selectedCameraQuality === "off" ? "360p" : selectedCameraQuality;
// The resolution a fixed upload quality replaced (fillCameraCapsFromProfile).
// Automatic caps its capture at the resolution, so it gets this one back
// instead of keeping a Slow profile's 240p for good.
const storedCameraQualityBeforeFixed = readStoredValue("meeting.cameraQualityBeforeFixed");
let cameraQualityBeforeFixed = storedCameraQualityBeforeFixed !== "off" &&
  cameraQualityOptions.includes(storedCameraQualityBeforeFixed) ? storedCameraQualityBeforeFixed : "";
// The two lowest profiles protect the audio by their bitrate, not by their
// frame rate. They sent 5 and 10 frames a second; a sender the ladder had
// walked down on heavy upload loss then gave its viewers a third of the
// frames a browser held at "high" gives on the same small budget (it keeps
// 15 and shrinks the picture), for the same audio loss. With 10 and 15 a
// viewer of three such senders got 32 to 36 of 45 frames a second at 20 %
// loss in place of 22 to 23. Both at 15 gave 42 to 43, but on a link that
// is full (300 kbit and 8 % loss) the listener then lost 13 % of the audio
// against 10.5 to 11 % (docs/network-testing.md, B31).
const profiles = [
  { name: "very-slow", width: 240, height: 160, fps: 10, bitrate: 90000, audioBitrate: 24000 },
  { name: "slow", width: 360, height: 240, fps: 15, bitrate: 180000, audioBitrate: 32000 },
  { name: "normal", width: 640, height: 360, fps: 15, bitrate: 400000, audioBitrate: 48000 },
  { name: "high", width: 854, height: 480, fps: 24, bitrate: 650000, audioBitrate: 96000 },
  { name: "very-good", width: 1280, height: 720, fps: 60, bitrate: 1800000, audioBitrate: 96000 },
  { name: "ultra", width: 1920, height: 1080, fps: 30, bitrate: 3000000, audioBitrate: 96000 }
];
const automaticProfileCount = profiles.findIndex((item) => item.name === "very-good");
// The profile a meeting starts with: the saved picker choice (Custom
// included), or Automatic from the server's default quality. Read when
// /config arrives and again at leave, so every meeting in a tab starts the
// same way.
function joinProfileSelection() {
  return initialProfileSelection({
    storedProfile: readStoredValue("meeting.bandwidthProfile"),
    defaultVideoQuality: serverDefaultVideoQuality,
    profileNames: profiles.map((item) => item.name),
    otherProfiles: ["custom", "custom-fixed"],
    automaticProfileCount
  });
}
// fpsOverride replaces the preset's bundled frame rate (the Custom profile's
// frame-rate ceiling), so a fresh capture already runs at it.
function cameraConstraintsForQuality(quality, fpsOverride = null) {
  const preset = limitedCameraPreset(quality) || cameraQualityPresets["360p"];
  const fps = fpsOverride > 0 ? fpsOverride : preset.fps;
  return {
    width: { ideal: preset.width, max: preset.width },
    height: { ideal: preset.height, max: preset.height },
    frameRate: { ideal: fps, max: fps }
  };
}
let cameraConstraints = cameraConstraintsForQuality(selectedCameraQuality);

function setDeviceResult(element, state, label) {
  element.className = `device-result device-result--${state}`;
  element.textContent = label;
}

function stopDeviceTest() {
  mediaTestStream?.getTracks().forEach((track) => track.stop());
  mediaTestStream = undefined;
  deviceTest?.classList.remove("device-test--active");
  devicePreview.srcObject = null;
  devicePreview.hidden = true;
  stopMediaTest.hidden = true;
  testMedia.disabled = false;
}

// noun names one device of the kind ("Camera"); access is the permission that
// lists them ("camera").
function setDeviceOptions(select, devices, noun, access, preferredDeviceID = "") {
  if (!select) return;
  const previous = select.value;
  select.replaceChildren(new Option("System default", ""));
  // Before permission a browser lists a placeholder with an empty id and no
  // label; it stands for the default, not for a device to pick.
  const listed = devices.filter((device) => device.deviceId);
  // Android names its cameras "camera2 1, facing front"; they read as
  // "Front camera" and "Back camera" instead.
  const labels = listed.map((device) => device.label);
  const displayNames = globalThis.SlowMeetCameraFlip?.cameraDisplayNames;
  const names = noun === "Camera" && displayNames ? displayNames(labels) : labels;
  listed.forEach((device, index) => {
    const option = new Option(names[index] || `${noun} ${index + 1}`, device.deviceId);
    select.append(option);
  });
  if (!listed.length && devices.length) {
    const hint = new Option(`Allow ${access} access to choose a ${noun.toLowerCase()}`, "permission-needed");
    hint.disabled = true;
    select.append(hint);
  }
  const desired = preferredDeviceID ?? previous;
  select.value = [...select.options].some((option) => option.value === desired) ? desired : "";
}

const deviceStorageKeys = {
  audio: "meeting.audioInputDevice",
  video: "meeting.videoInputDevice",
  speaker: "meeting.audioOutputDevice"
};

function setSelectedDevice(kind, deviceID) {
  const normalized = deviceID || "";
  selectedDeviceIDs[kind] = normalized;
  writeStoredValue(deviceStorageKeys[kind], normalized);
}

// Kinds ("audio", "video") whose capture is the system default because the
// chosen device was missing (getUserMediaWithDeviceFallback). The choice stays
// saved, but the picker shows the device in use, so picking the chosen one
// again is a real change that switches to it.
const deviceFallbackKinds = new Set();
const deviceReturnOffered = new Set();

function shownDeviceID(kind) {
  return deviceFallbackKinds.has(kind) ? "" : selectedDeviceIDs[kind];
}

async function refreshDeviceSelectors() {
  if (!navigator.mediaDevices?.enumerateDevices) return [];
  const devices = await navigator.mediaDevices.enumerateDevices().catch(() => []);
  const videoInputs = devices.filter((device) => device.kind === "videoinput");
  setDeviceOptions(settingsMic, devices.filter((device) => device.kind === "audioinput"), "Microphone", "microphone", shownDeviceID("audio"));
  setDeviceOptions(settingsCamera, videoInputs, "Camera", "camera", shownDeviceID("video"));
  setDeviceOptions(settingsSpeaker, devices.filter((device) => device.kind === "audiooutput"), "Speaker", "microphone", selectedDeviceIDs.speaker);
  // Most phone browsers cannot route audio to a chosen output (no setSinkId)
  // or list no output but the default, so the Speaker row offered a choice
  // that only ended in "This browser cannot change the speaker output".
  const speakerRow = settingsSpeaker?.closest(".device-row");
  if (speakerRow) {
    const speakerChoosable = typeof HTMLMediaElement !== "undefined" &&
      typeof HTMLMediaElement.prototype.setSinkId === "function" && settingsSpeaker.options.length > 1;
    if (speakerRow.hidden === speakerChoosable) speakerRow.hidden = !speakerChoosable;
  }
  // Before camera permission a browser lists at most one placeholder camera,
  // so the count is re-read once the camera starts (enableCameraOnce).
  videoInputCount = videoInputs.length;
  updateFlipCameraButton();
  return devices;
}

// A chosen device that comes back while the default stands in for it is
// offered once, not switched to: the call may rely on the default by now.
function offerReturnedDevices(devices) {
  if (meeting.hidden) return;
  for (const kind of deviceFallbackKinds) {
    const device = devices.find((item) => item.kind === `${kind}input` && item.deviceId === selectedDeviceIDs[kind]);
    if (!device || deviceReturnOffered.has(kind)) continue;
    deviceReturnOffered.add(kind);
    const noun = kind === "audio" ? "microphone" : "camera";
    showToast(`${device.label || `Your chosen ${noun}`} is connected again. Pick it in Settings > Devices to switch back.`);
  }
}

function isUnavailableDeviceError(error) {
  return error?.name === "NotFoundError" || error?.name === "OverconstrainedError";
}

function audioCaptureConstraints(deviceID) {
  return {
    audio: {
      ...(musicModeEffective() ? window.SlowMeetMusicMode.captureConstraints() : { echoCancellation: { ideal: true } }),
      ...(deviceID ? { deviceId: { exact: deviceID } } : {})
    }
  };
}

function audioProcessingSettings(track) {
  const settings = track?.getSettings?.() || {};
  return {
    echoCancellation: typeof settings.echoCancellation === "boolean" ? settings.echoCancellation : null,
    noiseSuppression: typeof settings.noiseSuppression === "boolean" ? settings.noiseSuppression : null,
    autoGainControl: typeof settings.autoGainControl === "boolean" ? settings.autoGainControl : null,
    channelCount: Number.isFinite(settings.channelCount) ? settings.channelCount : null
  };
}

// The picker already shows System default while it stands in, so the toast
// carries the only way to stop retrying the missing device on every join.
function showDeviceFallbackToast() {
  const nouns = [...deviceFallbackKinds].sort().map((kind) => kind === "audio" ? "microphone" : "camera");
  const subject = nouns.length > 1 ? `Your chosen ${nouns.join(" and ")} are` : `Your chosen ${nouns[0]} is`;
  showActionToast(`${subject} not available, so the system default is used.`, "Use system default", () => {
    for (const kind of deviceFallbackKinds) setSelectedDevice(kind, "");
    deviceFallbackKinds.clear();
    deviceReturnOffered.clear();
    void refreshDeviceSelectors();
  }, deviceFallbackKinds.has("audio") ? mic : camera);
}

async function getUserMediaWithDeviceFallback(kind, deviceID, preferredConstraints, fallbackConstraints) {
  let stream;
  try {
    stream = await navigator.mediaDevices.getUserMedia(preferredConstraints);
  } catch (error) {
    if (!deviceID || !isUnavailableDeviceError(error)) throw error;
    stream = await navigator.mediaDevices.getUserMedia(fallbackConstraints);
    if (!deviceFallbackKinds.has(kind)) {
      deviceFallbackKinds.add(kind);
      showDeviceFallbackToast();
      void refreshDeviceSelectors();
    }
    return stream;
  }
  if (deviceFallbackKinds.delete(kind)) {
    deviceReturnOffered.delete(kind);
    void refreshDeviceSelectors();
  }
  return stream;
}

async function setSpeakerOutput(deviceID) {
  const previousDeviceID = selectedDeviceIDs.speaker;
  setSelectedDevice("speaker", deviceID);
  let unsupported = false;
  for (const audio of remoteAudioElements) {
    if (typeof audio.setSinkId !== "function") {
      unsupported = true;
      continue;
    }
    await audio.setSinkId(deviceID || "").catch(() => { unsupported = true; });
  }
  // Remote voices are routed through the AudioContext for level detection, so the
  // element's sink no longer decides where they play; the context's sink must follow.
  if (audioContext) {
    if (typeof audioContext.setSinkId !== "function") {
      unsupported = true;
    } else {
      await audioContext.setSinkId(deviceID || "").catch(() => { unsupported = true; });
    }
  }
  if (unsupported && deviceID) {
    // The picker must not name a speaker the sound is not going to.
    setSelectedDevice("speaker", previousDeviceID);
    await refreshDeviceSelectors();
    showToast("This browser cannot change the speaker output.");
  }
}

// Returns true once the new capture is in use. options.quietFailure leaves
// reporting a failed capture to the caller.
async function replaceLocalDevice(kind, deviceID, options = {}) {
  const previousDeviceID = selectedDeviceIDs[kind];
  setSelectedDevice(kind, deviceID);
  if (!localStream || !navigator.mediaDevices?.getUserMedia) return false;
  // With the camera off (a share turns it off too) only the choice is saved:
  // opening the device now would light the camera while the button says off.
  // Turning the camera on opens the saved device. A capture kept while video
  // is paused (audio-only) is still replaced.
  if (kind === "video" && (!localCameraTrack || screenStream)) {
    // No camera capture runs, so the picker shows the choice itself.
    deviceFallbackKinds.delete("video");
    await refreshDeviceSelectors();
    return false;
  }
  const targetStream = localStream;
  const targetPeer = peer;
  const targetParticipantID = localParticipantID;
  const constraints = kind === "audio"
    ? audioCaptureConstraints(deviceID)
    : { video: { ...cameraConstraints, ...(deviceID ? { deviceId: { exact: deviceID } } : {}) } };
  const fallbackConstraints = kind === "audio"
    ? audioCaptureConstraints()
    : { video: { ...cameraConstraints } };
  const trackBeforeSwitch = kind === "audio" ? localStream.getAudioTracks()[0] : localCameraTrack;
  try {
    const stream = await getUserMediaWithDeviceFallback(kind, deviceID, constraints, fallbackConstraints);
    if (localStream !== targetStream || peer !== targetPeer ||
        localParticipantID !== targetParticipantID || meeting.hidden) {
      stream.getTracks().forEach((track) => track.stop());
      return false;
    }
    const nextTrack = kind === "audio" ? stream.getAudioTracks()[0] : stream.getVideoTracks()[0];
    if (!nextTrack) throw new Error(`${kind} device is unavailable`);
    if (kind === "audio") {
      nextTrack.enabled = microphoneRequested;
      watchLocalMicrophoneEnded(nextTrack);
    } else {
      watchLocalCameraEnded(nextTrack);
    }
    const previousTrack = kind === "audio"
      ? localStream.getAudioTracks()[0]
      : localStream.getVideoTracks()[0];
    const sender = peer?.getSenders().find((item) => item.track?.kind === kind);
    if (kind === "audio" && sender) await sender.replaceTrack(nextTrack);
    if (kind === "video") {
      cameraTrack = nextTrack;
      if (sender && !screenStream) await sender.replaceTrack(nextTrack);
      // The device switch produced a fresh capture: retarget the camera
      // capture handles at the new stream so turning the camera off stops the
      // live device instead of the replaced one, and re-enabling publishes
      // the capture that already exists.
      const previousCameraStream = localCameraStream;
      localCameraStream = stream;
      localCameraTrack = nextTrack;
      if (previousCameraStream && previousCameraStream !== stream) {
        for (const captureTrack of previousCameraStream.getTracks()) {
          if (captureTrack !== previousTrack) captureTrack.stop();
        }
      }
    }
    if (previousTrack) {
      localStream.removeTrack(previousTrack);
      previousTrack.stop();
    }
    localStream.addTrack(nextTrack);
    nextTrack.enabled = kind === "audio"
      ? microphoneRequested
      : cameraRequested && !videoSuspended && !audioOnly?.checked;
    if (kind === "audio") {
      if (!sender && audioTransceiver && peer?.getTransceivers().includes(audioTransceiver) &&
          !audioTransceiver.sender.track) {
        // The join-time microphone capture failed, so no audio sender exists.
        // Adopt the reserved recvonly audio m-line and renegotiate; otherwise
        // the track stays local-only while every participant sees "mic on".
        audioTransceiver.direction = "sendrecv";
        await audioTransceiver.sender.replaceTrack(nextTrack);
        audioTransceiver.sender.setStreams?.(localStream);
        await renegotiateLocalMedia();
        // The join-time profile passes skipped this sender (it had no track),
        // so give it the audio upload cap now.
        await applyProfile(profile.value, peer, screenStream || localStream, { audioOnly: true });
      }
      removeSpeakerAnalyzer(localParticipantID);
      attachLocalMicrophoneAnalyzer();
    } else {
      const local = participantElements.get(localParticipantID);
      if (local && !screenStream) local.video.srcObject = localStream;
      if (!screenStream) setLocalVideoMirror(true);
      await applyProfile(profile.value, peer, screenStream || localStream, { userInitiated: true });
    }
    if (settingsPreview) {
      setSettingsPreviewStream(localStream);
      settingsPreview.hidden = !localStream.getVideoTracks().length;
    }
    setLocalMediaControls();
    sendMediaState();
    await refreshDeviceSelectors();
    return true;
  } catch (error) {
    if (!options.quietFailure) showToast(mediaAccessMessage(kind, error));
    else options.onFailure?.(error);
    // A failed switch keeps the old capture running: the picker, and the
    // device tried first next time, go back to it. A failure after the new
    // track was adopted (renegotiation, applyProfile) keeps the new choice.
    const currentTrack = kind === "audio" ? localStream?.getAudioTracks()[0] : localCameraTrack;
    if (currentTrack && currentTrack === trackBeforeSwitch && currentTrack.readyState === "live") {
      setSelectedDevice(kind, previousDeviceID);
    }
    await refreshDeviceSelectors();
    return false;
  }
}

function localCameraFacing() {
  return cameraFlip.cameraFacing(localCameraTrack?.getSettings?.().facingMode);
}

// Whether a front/back switch is offered now: a touch device with more than
// one camera, the camera on, no share in the way. Shared by the self-view
// button and holding the camera button.
function canFlipCamera() {
  const cameraLive = Boolean(localCameraTrack && localCameraTrack.readyState === "live");
  const sharing = Boolean(screenShareStartPromise || screenStream || screenShareStopPromise);
  return Boolean(touchPrimaryQuery?.matches) && videoInputCount > 1 && !meeting.hidden &&
    Boolean(peer) && cameraLive && cameraRequested && !audioOnly?.checked && !sharing;
}

function updateFlipCameraButton() {
  if (!flipCameraButton) return;
  const flipping = Boolean(cameraFlipOperation);
  // The button lives on the self-view tile. Tiles are rebuilt on rejoin, so
  // it follows the current local tile rather than being created with it.
  const localStage = participantElements.get(localParticipantID)?.video?.parentElement;
  if (localStage && flipCameraButton.parentElement !== localStage) localStage.append(flipCameraButton);
  // A flip in progress keeps the button up even while the old camera is
  // released, so it does not blink out under the user's finger.
  const visible = Boolean(localStage) && (flipping || canFlipCamera());
  if (flipCameraButton.hidden === visible) flipCameraButton.hidden = !visible;
  const busy = flipping || Boolean(cameraOperation);
  flipCameraButton.classList.toggle("is-pending", flipping);
  if (busy) flipCameraButton.setAttribute("aria-busy", "true");
  else flipCameraButton.removeAttribute("aria-busy");
  const label = cameraFlip.flipLabel(localCameraFacing());
  if (!pageAttributeIs(flipCameraButton, "aria-label", label)) {
    flipCameraButton.setAttribute("aria-label", label);
    flipCameraButton.title = label;
  }
}

// Switches between the front and back cameras. Camera on/off requests made
// meanwhile wait for it (requestCameraState), and a flip is ignored while one
// of those runs, so the two never replace the capture under each other.
function flipCamera() {
  if (cameraFlipOperation || cameraOperation) return cameraFlipOperation || cameraOperation;
  const operation = flipCameraOnce()
    .catch((error) => {
      if (error?.name === "NotAllowedError" || error?.name === "SecurityError") {
        showToast(mediaAccessMessage("video", error));
        return;
      }
      // A busy camera here is the phone still switching, not another app,
      // so the generic "close other apps" advice would mislead.
      showToast(localCameraTrack?.readyState === "live"
        ? "Could not switch cameras. Try again in a moment."
        : "Could not switch cameras. Turn the camera on again in a moment.");
    })
    .finally(() => {
      if (cameraFlipOperation === operation) cameraFlipOperation = undefined;
      updateFlipCameraButton();
    });
  cameraFlipOperation = operation;
  updateFlipCameraButton();
  return operation;
}

async function flipCameraOnce() {
  const previousTrack = localCameraTrack;
  const previousStream = localCameraStream;
  const targetPeer = peer;
  const targetLocalStream = localStream;
  if (!navigator.mediaDevices?.getUserMedia || !previousTrack || previousTrack.readyState !== "live" ||
      !targetPeer || !targetLocalStream || !cameraRequested) return;
  const previousSettings = previousTrack.getSettings?.() || {};
  const devices = navigator.mediaDevices.enumerateDevices
    ? await navigator.mediaDevices.enumerateDevices().catch(() => []) : [];
  const candidates = cameraFlip.flipCandidates({
    facing: previousSettings.facingMode,
    deviceId: previousSettings.deviceId,
    deviceIds: devices.filter((device) => device.kind === "videoinput").map((device) => device.deviceId)
  });
  if (!candidates.length) {
    showToast("No other camera was found.");
    return;
  }
  // sameCall: the capture being replaced is still this call's camera. Once
  // the old camera is released its track is dead, so for the same call a
  // capture must be put in its place (parked when the camera is no longer
  // wanted) or the camera turned off, never left on the stopped track.
  const sameCall = () => peer === targetPeer && localStream === targetLocalStream &&
    localCameraTrack === previousTrack && !meeting.hidden;
  if (!cameraRequested || screenShareStartPromise || screenStream || screenShareStopPromise) return;
  const capture = (selector) => navigator.mediaDevices.getUserMedia({ video: { ...cameraConstraints, ...selector } });
  // Opens a camera, waiting out a busy one: after its track stops, a phone's
  // camera can refuse to open for a moment while the hardware closes.
  const captureWhenFree = async (selector) => {
    for (let attempt = 0; ; attempt += 1) {
      try {
        return await capture(selector);
      } catch (error) {
        const delay = cameraFlip.BUSY_RETRY_DELAYS_MS[attempt];
        if (!cameraFlip.isCameraBusyError(error) || delay === undefined || !sameCall()) throw error;
        await waitForCameraRetry(delay);
        if (!sameCall()) throw error;
      }
    }
  };
  // Release first. Android opens one camera at a time: asking for the other
  // camera while this one is open fails, and the failed open can keep the
  // camera busy for a while after. The picture freezes for the moment the
  // switch takes.
  previousTrack.stop();
  let stream;
  let lastError;
  for (const candidate of candidates) {
    if (!sameCall()) break;
    try {
      stream = await captureWhenFree(candidate);
      break;
    } catch (error) {
      lastError = error;
      if (error?.name === "NotAllowedError" || error?.name === "SecurityError") break;
    }
  }
  if (stream && await adoptFlippedCamera(stream, previousTrack, previousStream, targetPeer, targetLocalStream, sameCall)) {
    return;
  }
  if (!sameCall()) {
    if (stream) return;
    throw lastError || new Error("camera is unavailable");
  }
  // The switch failed: reopen the old camera, or turn the camera off if even
  // that fails, so the tile is never left on a dead capture.
  const restore = previousSettings.deviceId
    ? { deviceId: { exact: previousSettings.deviceId } }
    : (cameraFlip.cameraFacing(previousSettings.facingMode)
      ? { facingMode: { exact: previousSettings.facingMode } } : {});
  const restored = await captureWhenFree(restore).catch(() => undefined);
  const reopened = restored &&
    await adoptFlippedCamera(restored, previousTrack, previousStream, targetPeer, targetLocalStream, sameCall);
  // force: the camera may already count as off (Protect audio turned on
  // meanwhile), and the dead track must still be detached.
  if (!reopened && sameCall()) void requestCameraState(false, { force: true });
  throw lastError || new Error("camera is unavailable");
}

// Ends of the local camera that the app did not cause (the OS took the camera
// back, the device was unplugged) turn the camera off, so the button and
// everyone else stop showing a camera that sends nothing. track.stop() fires
// no "ended". A flip in progress replaces the dead capture itself.
function watchLocalCameraEnded(track) {
  track?.addEventListener?.("ended", () => {
    if (track !== localCameraTrack) return;
    if (cameraFlipOperation || meeting.hidden) {
      setLocalMediaControls();
      return;
    }
    // A phone took the camera back because the page went to the background:
    // the camera stays on and is reopened once the page shows again.
    if (pageInBackgroundRecently()) {
      setLocalMediaControls();
      if (!document.hidden) resumeCapturesAfterBackground();
      return;
    }
    turnOffEndedCamera();
  }, { once: true });
}

function turnOffEndedCamera() {
  // Audio-only keeps the capture with the camera intent parked; a dead
  // capture must not come back as "camera on" when audio-only ends.
  const wasWanted = cameraRequested || (audioOnly?.checked && cameraBeforeAudioOnly);
  if (audioOnly?.checked) cameraBeforeAudioOnly = false;
  if (wasWanted) showToast("Camera disconnected. Select Camera to turn it on again.", "warning");
  void requestCameraState(false, { force: true });
}

// The microphone in use ending on its own (unplugged, taken by the OS,
// permission revoked) switches to another microphone; otherwise the mic shows
// as unavailable, here and to everyone else. Device switches and leaving stop
// tracks with track.stop(), which fires no "ended", and a track that is no
// longer the current one is ignored. One that ends while the page is in the
// background is reopened when the page shows again (getUserMedia is refused
// or held while hidden); until then everyone sees the mic as off.
function watchLocalMicrophoneEnded(track) {
  track?.addEventListener?.("ended", () => {
    if (track !== localStream?.getAudioTracks()[0] || meeting.hidden) return;
    if (document.hidden) {
      removeSpeakerAnalyzer(localParticipantID);
      dismissMutedSpeechToast();
      setLocalMediaControls();
      sendMediaState();
      return;
    }
    recoverEndedMicrophone(track, !pageInBackgroundRecently());
  }, { once: true });
}

// Phones take the camera and microphone back while the page is in the
// background (another app or tab in front, the screen locked): the captures
// end, or stay muted after the page returns. That is not the user turning
// them off, so the camera stays on, the microphone keeps its mute state, and
// both are reopened when the page shows again. Some browsers report the end
// only as the page comes back, so an end shortly after that counts too.
const backgroundCaptureEndGraceMs = 3000;
const backgroundMutedCameraWaitMs = 2000;
let pageShownAt = -Infinity;
let mutedCameraResumeTimer;

function pageInBackgroundRecently() {
  return document.hidden || performance.now() - pageShownAt < backgroundCaptureEndGraceMs;
}

function resumeCapturesAfterBackground() {
  if (document.hidden || meeting.hidden || !localStream) return;
  const audioTrack = localStream.getAudioTracks()[0];
  if (audioTrack?.readyState === "ended") recoverEndedMicrophone(audioTrack, false);
  const cameraCapture = localCameraTrack;
  if (!cameraCapture || cameraFlipOperation) return;
  if (cameraCapture.readyState === "ended") {
    reopenCameraAfterBackground(cameraCapture);
    return;
  }
  // A camera muted by the interruption normally unmutes within a moment of
  // the page returning; one that stays muted is reopened.
  if (!cameraCapture.muted) return;
  clearTimeout(mutedCameraResumeTimer);
  mutedCameraResumeTimer = setTimeout(() => {
    mutedCameraResumeTimer = undefined;
    if (cameraCapture === localCameraTrack && cameraCapture.muted && !document.hidden && !cameraFlipOperation) {
      reopenCameraAfterBackground(cameraCapture);
    }
  }, backgroundMutedCameraWaitMs);
}

function reopenCameraAfterBackground(staleTrack) {
  queueVideoCapture(async () => {
    if (staleTrack !== localCameraTrack || meeting.hidden || document.hidden || screenStream) return;
    const reopened = await replaceLocalDevice("video", selectedDeviceIDs.video, { quietFailure: true });
    // A muted capture that could not be replaced keeps running; an ended one
    // turns the camera off, as an unplugged camera does.
    if (!reopened && staleTrack === localCameraTrack && staleTrack.readyState === "ended" &&
        !meeting.hidden && !cameraFlipOperation) {
      turnOffEndedCamera();
    }
  });
}

document.addEventListener("visibilitychange", () => {
  if (document.hidden) {
    clearTimeout(mutedCameraResumeTimer);
    mutedCameraResumeTimer = undefined;
    return;
  }
  pageShownAt = performance.now();
  resumeCapturesAfterBackground();
});

let microphoneRecoveryRunning = false;
function recoverEndedMicrophone(endedTrack, justEnded) {
  if (microphoneRecoveryRunning) return;
  microphoneRecoveryRunning = true;
  // Until a replacement is live, the controls and everyone else see the mic
  // off, and the level meter and muted-speech warning stop with the capture
  // (a recapture attaches a new analyzer).
  removeSpeakerAnalyzer(localParticipantID);
  dismissMutedSpeechToast();
  setLocalMediaControls();
  sendMediaState();
  queueAudioCapture(async () => {
    try {
      // A device picked in Settings meanwhile already replaced the track.
      if (endedTrack !== localStream?.getAudioTracks()[0] || meeting.hidden) return;
      // The saved choice stays: a missing device falls back to the default.
      const adopted = await replaceLocalDevice("audio", selectedDeviceIDs.audio, { quietFailure: true });
      const current = localStream?.getAudioTracks()[0];
      if (adopted && current?.readyState === "live") {
        const name = current.label || "the default microphone";
        showToast(justEnded ? `Microphone disconnected. Switched to ${name}.` : `Microphone available again: ${name}.`);
      } else if (justEnded && current === endedTrack && !meeting.hidden) {
        showToast("Microphone disconnected. No other microphone is available.", "warning");
      }
    } finally {
      microphoneRecoveryRunning = false;
    }
  });
}

// Puts a newly opened camera in place of previousTrack: on the sender, in the
// local tile and in localStream, then stops the old capture. Returns false and
// discards the capture when canAdopt() says the call moved on while it opened.
async function adoptFlippedCamera(stream, previousTrack, previousStream, targetPeer, targetLocalStream, canAdopt) {
  const track = stream.getVideoTracks()[0];
  if (!track || !canAdopt()) {
    stream.getTracks().forEach((streamTrack) => streamTrack.stop());
    return false;
  }
  watchLocalCameraEnded(track);
  track.enabled = cameraRequested && !videoSuspended && !audioOnly?.checked;
  localCameraStream = stream;
  localCameraTrack = track;
  cameraTrack = track;
  targetLocalStream.removeTrack(previousTrack);
  targetLocalStream.addTrack(track);
  const local = participantElements.get(localParticipantID);
  if (local) local.cameraVideo.srcObject = stream;
  setLocalVideoMirror(true);
  const sender = cameraSender && cameraSenderPeer === targetPeer ? cameraSender : undefined;
  try {
    if (sender) await sender.replaceTrack(track);
  } finally {
    previousTrack.stop();
    for (const streamTrack of previousStream?.getTracks() || []) {
      if (streamTrack !== track) streamTrack.stop();
    }
  }
  // The next camera start (and the next visit) opens the camera now in use.
  const deviceId = track.getSettings?.().deviceId;
  if (deviceId) setSelectedDevice("video", deviceId);
  setLocalMediaControls();
  sendMediaState();
  await applyProfile(profile.value, targetPeer, targetLocalStream, { userInitiated: true });
  void refreshDeviceSelectors();
  return true;
}

// On phones the test opens below the fold, partly behind the pinned Join
// button, so the page moves to it. The page's own scroll-behavior decides
// whether that is smooth (not with reduced motion).
function revealDeviceTest() {
  if (window.matchMedia?.("(max-width: 40rem)").matches) deviceTest?.scrollIntoView?.({ block: "start" });
}

async function runDeviceTest() {
  stopDeviceTest();
  deviceTest?.classList.add("device-test--active");
  revealDeviceTest();
  setDeviceResult(testCamera, "pending", "Checking camera…");
  setDeviceResult(testMicrophone, "pending", "Checking microphone…");
  deviceTestStatus.textContent = "Requesting temporary access. Nothing is recorded.";
  testMedia.disabled = true;
  stopMediaTest.hidden = false;
  // The test button gives way to the frame; keyboard focus moves with it.
  stopMediaTest.focus({ preventScroll: true });
  const testStream = new MediaStream();
  mediaTestStream = testStream;
  let cameraReady = false;
  let microphoneReady = false;
  let cameraDenied = false;
  let microphoneDenied = false;

  if (!navigator.mediaDevices?.getUserMedia) {
    setDeviceResult(testCamera, "error", "Camera unavailable");
    setDeviceResult(testMicrophone, "error", "Microphone unavailable");
    deviceTestStatus.textContent = window.isSecureContext
      ? "This browser does not support camera and microphone checks."
      : `Camera and microphone access needs trusted HTTPS on another device. Open ${applicationName} using its HTTPS address.`;
    stopMediaTest.hidden = true;
    testMedia.disabled = false;
    return;
  }

  try {
    // Test the camera the user selected in Settings, not the system default.
    const videoStream = await navigator.mediaDevices.getUserMedia({
      video: {
        ...cameraConstraints,
        ...(selectedDeviceIDs.video ? { deviceId: { exact: selectedDeviceIDs.video } } : {})
      }
    }).catch((error) => {
      if (!selectedDeviceIDs.video || !isUnavailableDeviceError(error)) throw error;
      return navigator.mediaDevices.getUserMedia({ video: { ...cameraConstraints } });
    });
    if (mediaTestStream !== testStream) {
      videoStream.getTracks().forEach((track) => track.stop());
      return;
    }
    videoStream.getTracks().forEach((track) => testStream.addTrack(track));
    cameraReady = videoStream.getVideoTracks().length > 0;
    setDeviceResult(testCamera, cameraReady ? "ready" : "error",
      cameraReady ? "Camera ready" : "Camera unavailable");
  } catch (error) {
    cameraDenied = error?.name === "NotAllowedError" || error?.name === "SecurityError";
    setDeviceResult(testCamera, "error", cameraDenied ? "Camera access denied" : "Camera unavailable");
  }

  try {
    const audioStream = await navigator.mediaDevices.getUserMedia(audioCaptureConstraints(selectedDeviceIDs.audio))
      .catch((error) => {
        if (!selectedDeviceIDs.audio || !isUnavailableDeviceError(error)) throw error;
        return navigator.mediaDevices.getUserMedia(audioCaptureConstraints());
      });
    if (mediaTestStream !== testStream) {
      audioStream.getTracks().forEach((track) => track.stop());
      return;
    }
    audioStream.getTracks().forEach((track) => testStream.addTrack(track));
    microphoneReady = audioStream.getAudioTracks().length > 0;
    setDeviceResult(testMicrophone, microphoneReady ? "ready" : "error",
      microphoneReady ? "Microphone ready" : "Microphone unavailable");
  } catch (error) {
    microphoneDenied = error?.name === "NotAllowedError" || error?.name === "SecurityError";
    setDeviceResult(testMicrophone, "error", microphoneDenied ? "Microphone access denied" : "Microphone unavailable");
  }

  if (mediaTestStream !== testStream) {
    testStream.getTracks().forEach((track) => track.stop());
    return;
  }
  devicePreview.srcObject = testStream;
  devicePreview.hidden = !cameraReady;
  await refreshDeviceSelectors();
  if (cameraDenied || microphoneDenied) {
    const messages = [];
    if (cameraDenied) messages.push("Camera access was denied. You can still join without video.");
    if (microphoneDenied) messages.push("Microphone access was denied. Check your browser permissions or join muted.");
    // One element per sentence: each is translated as a text of its own.
    deviceTestStatus.replaceChildren(...messages.map((message) => {
      const line = document.createElement("span");
      line.textContent = `${message} `;
      return line;
    }));
  } else {
    deviceTestStatus.textContent = cameraReady && microphoneReady
      ? ""
      : "Some devices need attention. You can still join and use the available media.";
  }
}

testMedia.addEventListener("click", runDeviceTest);
stopMediaTest.addEventListener("click", () => {
  stopDeviceTest();
  testMedia.focus({ preventScroll: true });
  deviceTestStatus.textContent = "";
});
settingsMic?.addEventListener("change", () => {
  const deviceID = settingsMic.value;
  queueAudioCapture(() => replaceLocalDevice("audio", deviceID));
});
// Camera switches run one at a time, as microphone switches do: overlapping
// replaceLocalDevice("video") calls each read the same previous track and
// leave an ended camera track in localStream. The last pick still wins.
let videoCaptureChain = Promise.resolve();
function queueVideoCapture(task) {
  videoCaptureChain = videoCaptureChain.then(task, task).catch(() => {});
  return videoCaptureChain;
}
settingsCamera?.addEventListener("change", () => {
  const deviceID = settingsCamera.value;
  queueVideoCapture(() => replaceLocalDevice("video", deviceID));
});
settingsSpeaker?.addEventListener("change", () => setSpeakerOutput(settingsSpeaker.value));
navigator.mediaDevices?.addEventListener?.("devicechange", () => {
  void refreshDeviceSelectors().then(offerReturnedDevices);
  // A microphone plugged in after the last one ended is picked up.
  const audioTrack = localStream?.getAudioTracks()[0];
  if (audioTrack?.readyState === "ended" && !meeting.hidden) recoverEndedMicrophone(audioTrack, false);
});
void refreshDeviceSelectors();

if (secureOriginWarning && !window.isSecureContext) {
  secureOriginWarning.hidden = false;
}

function setLocalMediaControls() {
  const audioTrack = localStream?.getAudioTracks()[0];
  const videoTrack = localCameraTrack;
  // An ended microphone keeps enabled === true but sends nothing.
  const audioAvailable = Boolean(audioTrack) && audioTrack.readyState !== "ended";
  const videoAvailable = Boolean(videoTrack);
  const audioOn = audioAvailable && audioTrack.enabled;
  const cameraOn = videoAvailable && cameraRequested && !videoSuspended && !audioOnly?.checked;
  // With no working capture the Mic button tries again (retryMicrophoneCapture)
  // once the call's media is set up.
  mic.disabled = !audioAvailable && (!localStream || !peer || meeting.hidden);
  camera.disabled = meeting.hidden || !peer || Boolean(screenShareStartPromise || screenStream || screenShareStopPromise);
  updateControlLabel(mic, audioOn ? "Mute microphone" : "Unmute microphone");
  mic.setAttribute("aria-pressed", String(audioAvailable && audioTrack.enabled));
  updateControlLabel(camera, cameraOn ? "Turn camera off" : "Turn camera on");
  camera.setAttribute("aria-pressed", String(cameraOn));
  if (!audioAvailable) {
    updateControlLabel(mic, microphoneRetryPending ? "Starting microphone" :
      (mic.disabled ? "Microphone unavailable" : "Microphone unavailable, select to try again"));
  } else {
    statusRouter?.clear("microphone");
  }
  mic.classList.toggle("control-button--pending", microphoneRetryPending);
  if (microphoneRetryPending) mic.setAttribute("aria-busy", "true");
  else mic.removeAttribute("aria-busy");
  if (!videoAvailable) updateControlLabel(camera, "Turn camera on");
  const local = participantElements.get(localParticipantID);
  if (local) {
    local.item.dataset.mic = audioOn ? "on" : "off";
    local.item.dataset.camera = cameraOn ? "on" :
      (videoSuspendedAutomatically ? "paused" : "off");
    updateSelfViewRestore();
    updateParticipantVideoVisibility(local);
    local.micIndicator.hidden = audioOn;
    local.micIndicator.classList.toggle("is-on", audioOn);
    local.micIndicator.classList.toggle("is-off", !audioOn);
    updateParticipantTileState(local);
    updateParticipantAriaLabel(local);
  }
  if (settingsPreview) {
    setSettingsPreviewStream(localStream);
    settingsPreview.hidden = !videoAvailable;
  }
  updateFlipCameraButton();
  renderPeopleList();
  // The open connection popover describes the mic; while Offline no stats tick refreshes it.
  if (connectionPopover && !connectionPopover.hidden) {
    updateConnectionPopover(lastConnectionLevel || "connecting", connectionMetrics.status || "Connecting");
  }
}

function enqueuePeerNegotiation(operation) {
  const queued = renegotiationChain.catch(() => {}).then(operation);
  renegotiationChain = queued.catch(() => {});
  return queued;
}

function renegotiateLocalMedia() {
  if (!renegotiationQueue) return Promise.reject(new Error("WebRTC negotiation is unavailable"));
  return renegotiationQueue.request();
}

function waitForCameraRetry(delayMs) {
  return new Promise((resolve) => setTimeout(resolve, delayMs));
}

async function enableCamera() {
  let lastError;
  for (let attempt = 0; ; attempt += 1) {
    try {
      return await enableCameraOnce();
    } catch (error) {
      lastError = error;
      if (localCameraTrack || localCameraStream || cameraSender) {
        await disableCamera().catch(() => {});
      }
      // A busy camera on a phone is often still closing (just turned off,
      // or just switched): it gets the longer camera-switch waits, about
      // three seconds in all, instead of two short retries.
      const delay = cameraFlip.isCameraBusyError(error)
        ? cameraFlip.BUSY_RETRY_DELAYS_MS[attempt]
        : (attempt < 2 ? 100 * (attempt + 1) : undefined);
      if (delay === undefined) break;
      await waitForCameraRetry(delay);
    }
  }
  throw lastError || new Error("camera is unavailable");
}

async function enableCameraOnce({ negotiate = true, markRequested = true } = {}) {
  if (!navigator.mediaDevices?.getUserMedia || !peer) return;
  const currentPeer = peer;
  let stream;
  let track;
  const reusedCapture = Boolean(localCameraTrack && localCameraStream &&
    localCameraTrack.readyState === "live" && localCameraStream.active);
  if (reusedCapture) {
    // A device switch with the camera off parked a fresh capture: publish it
    // instead of acquiring a second device handle and dropping the first.
    stream = localCameraStream;
    track = localCameraTrack;
  } else {
    if (localCameraTrack || localCameraStream) {
      // The parked capture died (device unplugged or permission revoked).
      // Discard it so the fresh-capture path below acquires a live one and
      // the usual NotFoundError retry logic applies.
      if (localCameraTrack) localStream?.removeTrack(localCameraTrack);
      localCameraTrack = undefined;
      localCameraStream = undefined;
    }
    stream = await getUserMediaWithDeviceFallback(
      "video",
      selectedDeviceIDs.video,
      {
        video: {
          ...cameraConstraints,
          ...(selectedDeviceIDs.video ? { deviceId: { exact: selectedDeviceIDs.video } } : {})
        }
      },
      { video: { ...cameraConstraints } }
    );
    track = stream.getVideoTracks()[0];
    if (!track) {
      stream.getTracks().forEach((streamTrack) => streamTrack.stop());
      throw new Error("camera is unavailable");
    }
    if (peer !== currentPeer) {
      stream.getTracks().forEach((streamTrack) => streamTrack.stop());
      throw new Error("media connection changed");
    }
    watchLocalCameraEnded(track);
    // Camera permission is now granted, so the browser lists every camera
    // (before, at most a placeholder): this decides whether the flip button
    // shows and fills in the Settings camera names.
    void refreshDeviceSelectors();
  }
  const captureProfileName = profile.value;
  const captureProfile = resolveVideoProfile(captureProfileName, stream);
  if (peer !== currentPeer) {
    stream.getTracks().forEach((streamTrack) => streamTrack.stop());
    throw new Error("media connection changed");
  }
  const existingSender = cameraSender && cameraSenderPeer === currentPeer ? cameraSender : undefined;
  if (!existingSender) {
    cameraSender = undefined;
    cameraSenderPeer = undefined;
    cameraSenderNegotiated = false;
  }
  localCameraStream = stream;
  localCameraTrack = track;
  cameraTrack = track;
  track.enabled = !videoSuspended && !audioOnly?.checked;
  if (!reusedCapture) localStream?.addTrack(track);
  const local = participantElements.get(localParticipantID);
  if (local) local.cameraVideo.srcObject = stream;
  if (markRequested) {
    cameraRequested = true;
    meetingViewState.cameraEnabled = true;
  }
  setLocalVideoMirror(true);
  setLocalMediaControls();
  try {
    await applyVideoCaptureConstraints(track, captureProfile);
  } catch (error) {
    stream.getTracks().forEach((streamTrack) => streamTrack.stop());
    throw error;
  }
  if (peer !== currentPeer) {
    stream.getTracks().forEach((streamTrack) => streamTrack.stop());
    throw new Error("media connection changed");
  }
  if (existingSender) {
    await existingSender.replaceTrack(track);
  } else if (!simulcastEnabled && videoTransceiver &&
      currentPeer.getTransceivers().includes(videoTransceiver) && !videoTransceiver.sender.track) {
    // Keep camera publishing on the already negotiated video m-line. Adding a
    // second video transceiver here can disturb the active ICE transport while
    // the SFU is negotiating the matching subscription with other participants.
    cameraSender = videoTransceiver.sender;
    cameraSenderPeer = currentPeer;
    cameraSenderNegotiated = false;
    await cameraSender.replaceTrack(track);
    cameraSender.setStreams?.(stream);
  } else {
    if (typeof currentPeer.addTransceiver === "function") {
      const transceiverOptions = { direction: "sendonly", streams: [stream] };
      if (simulcastEnabled) {
        // Fit the layers to the capture (see planCameraSimulcast); the
        // profile pass refits them whenever the capture size changes.
        const settings = track.getSettings?.() || {};
        const plan = planCameraSimulcast(settings.width, settings.height);
        // simulcastEncodings adds what the codec in use needs for its layers
        // to stay separate streams.
        transceiverOptions.sendEncodings = window.SlowMeetVideoCodec.simulcastEncodings(
          ["low", "medium", "high"].map((rid, index) => ({
            rid,
            active: plan.active[index],
            scaleResolutionDownBy: plan.scales[index],
            maxBitrate: Math.max(30000, Math.floor(400000 * (plan.shares[index] || 0.15)))
          })), videoCodecApplied);
      }
      try {
        cameraSender = currentPeer.addTransceiver(track, transceiverOptions).sender;
      } catch (_) {
        if (simulcastEnabled) {
          try {
            cameraSender = currentPeer.addTransceiver(track, {
              direction: "sendonly",
              streams: [stream]
            }).sender;
          } catch (_) {
            cameraSender = currentPeer.addTrack(track, stream);
          }
        } else {
          cameraSender = currentPeer.addTrack(track, stream);
        }
      }
    } else {
      cameraSender = currentPeer.addTrack(track, stream);
    }
    cameraSenderPeer = currentPeer;
    cameraSenderNegotiated = false;
  }
  updateVideoTransceiverDirection();
  setLocalMediaControls();
  await applyProfile(captureProfileName, currentPeer, stream, {
    captureConstraintsApplied: true,
    resolvedProfile: captureProfile
  });
  if (peer !== currentPeer) throw new Error("media connection changed");
  if (profile.value !== captureProfileName) {
    await applyProfile(profile.value, currentPeer, stream);
    if (peer !== currentPeer) throw new Error("media connection changed");
  }
  // Screen sharing pauses the established camera encoding while detaching its
  // track. Replacing the track alone preserves that inactive encoding.
  if (!await setSenderEncodingActive(cameraSender, track.enabled && cameraRequested)) {
    throw new Error("camera sender could not be resumed");
  }
  if (!cameraSenderNegotiated && negotiate) {
    await renegotiateLocalMedia();
    if (peer !== currentPeer) throw new Error("media connection changed");
    cameraSenderNegotiated = true;
  }
  sendMediaState();
}

async function disableCamera() {
  cameraRequested = false;
  meetingViewState.cameraEnabled = false;
  const stoppedPeer = peer;
  const stoppedSender = cameraSender && cameraSenderPeer === stoppedPeer ? cameraSender : undefined;
  const stoppedTrack = localCameraTrack;
  const stoppedStream = localCameraStream;
  const stoppedLocalStream = localStream;
  const detachPromise = stoppedSender
    ? stoppedSender.replaceTrack(null).catch((error) => error)
    : Promise.resolve(undefined);
  const local = participantElements.get(localParticipantID);
  if (local) local.cameraVideo.srcObject = null;
  setLocalMediaControls();
  localCameraTrack?.stop();
  const detachError = await detachPromise;
  if (stoppedTrack) stoppedLocalStream?.removeTrack(stoppedTrack);
  localCameraTrack = undefined;
  localCameraStream = undefined;
  cameraTrack = undefined;
  for (const track of new Set((stoppedStream?.getTracks() || []).filter(Boolean))) {
    if (track !== stoppedTrack) track.stop();
  }
  sendMediaState();
  if (detachError && peer === stoppedPeer) {
    showStatus("Camera stopped, but media could not be detached. Try enabling it again.");
  }
}

function requestCameraState(target, { force = false } = {}) {
  if (target && (screenShareStartPromise || screenStream || screenShareStopPromise)) {
    setLocalMediaControls();
    return Promise.resolve();
  }
  cameraRequestedTarget = target;
  if (cameraOperation) return cameraOperation;

  let operation;
  // A front/back switch in progress finishes first (it never rejects), so
  // turning the camera off cannot race the capture it is putting in place.
  operation = (cameraFlipOperation || Promise.resolve()).then(async () => {
    let forceNextOperation = force;
    try {
      setCameraPending(true);
      while (forceNextOperation || cameraRequested !== cameraRequestedTarget) {
        forceNextOperation = false;
        const nextTarget = cameraRequestedTarget;
        const previousRequested = cameraRequested;
        if (nextTarget) {
          await enableCamera();
          if (videoSuspendedAutomatically) await setVideoSending(true);
        } else await disableCamera();
        if (cameraRequested === previousRequested && cameraRequestedTarget === nextTarget) break;
      }
    } catch (error) {
      cameraRequested = false;
      meetingViewState.cameraEnabled = false;
      cameraRequestedTarget = false;
      setLocalMediaControls();
      showStatus(mediaAccessMessage("video", error));
    } finally {
      if (cameraOperation === operation) {
        cameraOperation = undefined;
        cameraRequestedTarget = undefined;
        setCameraPending(false);
      }
    }
  });
  cameraOperation = operation;
  return operation;
}

let sidebarFocusTrigger;

// People and More open the same sidebar; each offers "Close" only while its
// own panel shows, because pressing it with the other panel open switches.
function sidebarPanelShowing(panel) {
  return meeting.classList.contains("sidebar-open") && meetingViewState.openPanel === panel;
}
function participantsButtonLabel() {
  return sidebarPanelShowing("people") ? "Close participants" : "Open participants";
}
function moreButtonLabel(incomingVideoOn) {
  if (sidebarPanelShowing("settings")) return "Close meeting controls";
  return incomingVideoOn ? "Open more meeting controls" : "Open more meeting controls. Incoming video is off.";
}

function setSidebarOpen(open, trigger = null, restoreFocus = true) {
  closeParticipantMenu(false);
  if (open) setConnectionPopoverOpen(false, null, false);
  if (open) sidebarFocusTrigger = trigger || document.activeElement;
  if (open && chatRail && !chatRail.hidden) setChatOpen(false, null, false);
  meeting.classList.toggle("sidebar-open", open);
  // Both buttons open the same sidebar; each reports expanded only while its
  // own panel shows, matching its label and toolbar highlight.
  const activePanel = open ? meetingViewState.openPanel : "none";
  participantsButton?.setAttribute("aria-expanded", String(activePanel === "people"));
  if (participantsButton) updateControlLabel(participantsButton, participantsButtonLabel());
  more?.setAttribute("aria-expanded", String(activePanel === "settings"));
  participantsButton?.classList.toggle("is-panel-open", activePanel === "people");
  more?.classList.toggle("is-panel-open", activePanel === "settings");
  if (more) updateControlLabel(more, moreButtonLabel(moreStateBadge?.hidden !== false));
  meetingSidebar.setAttribute("aria-hidden", String(!open));
  meeting.classList.toggle("has-rail", open || !chatRail?.hidden);
  sidebarBackdrop.hidden = !open;
  requestParticipantLayout();
  if (open) {
    closeSidebar.focus();
  } else {
    const focusTarget = sidebarFocusTrigger;
    sidebarFocusTrigger = undefined;
    if (restoreFocus) restoreFocusTo(focusTarget, participantsButton || more);
  }
}

closeSidebar.addEventListener("click", () => {
  closeOpenPanel();
});
sidebarBackdrop.addEventListener("click", () => {
  closeOpenPanel();
});

// On a phone the sidebar is a bottom sheet: dragging its title row down
// moves the sheet with the finger, and letting go far enough (or with a
// quick flick) closes it; otherwise it springs back. Only touch and pen
// drags count, and a press on a button in the row (Close) stays a tap.
(function enableSheetSwipeToClose() {
  const handle = meetingSidebar.querySelector(".rail-header");
  if (!handle) return;
  let drag;
  const reset = (animate) => {
    meetingSidebar.style.transition = animate ? "transform .2s ease" : "";
    meetingSidebar.style.transform = "";
    if (animate) {
      meetingSidebar.addEventListener("transitionend", () => { meetingSidebar.style.transition = ""; }, {once: true});
    }
  };
  handle.addEventListener("pointerdown", (event) => {
    if (event.pointerType === "mouse" || !isPhoneScreen() || event.target.closest("button")) return;
    drag = {id: event.pointerId, startY: event.clientY, lastY: event.clientY, lastAt: event.timeStamp, velocity: 0};
    handle.setPointerCapture?.(event.pointerId);
    meetingSidebar.style.transition = "none";
  });
  handle.addEventListener("pointermove", (event) => {
    if (!drag || event.pointerId !== drag.id) return;
    const elapsed = Math.max(1, event.timeStamp - drag.lastAt);
    drag.velocity = (event.clientY - drag.lastY) / elapsed;
    drag.lastY = event.clientY;
    drag.lastAt = event.timeStamp;
    const offset = Math.max(0, event.clientY - drag.startY);
    meetingSidebar.style.transform = offset ? `translateY(${offset}px)` : "";
  });
  const finish = (event) => {
    if (!drag || event.pointerId !== drag.id) return;
    const offset = Math.max(0, event.clientY - drag.startY);
    const closing = event.type === "pointerup" &&
      (offset > Math.min(120, meetingSidebar.offsetHeight / 4) || (offset > 24 && drag.velocity > .6));
    drag = undefined;
    if (closing) {
      reset(false);
      closeOpenPanel();
    } else {
      reset(offset > 0);
    }
  };
  handle.addEventListener("pointerup", finish);
  handle.addEventListener("pointercancel", finish);
})();

// A closed <details> keeps its content in the layout tree, so offsetParent is
// still set on controls the user cannot reach. The sidebar focus trap must
// skip them, or its "last" element is one that can never hold focus and Tab
// leaves the sidebar. A closed group's own summary stays reachable.
function hiddenByClosedDetails(element) {
  let node = element;
  for (;;) {
    const details = node.parentElement?.closest("details:not([open])");
    if (!details) return false;
    if (!(node.tagName === "SUMMARY" && node.parentElement === details)) return true;
    node = details;
  }
}

// Settings groups start collapsed; the ones the user opened are remembered.
// On a phone (isPhoneScreen) the sidebar covers the call, so it always opens
// with every group collapsed and nothing is remembered.
const settingsGroupsStorageKey = "meeting.settingsGroups";
const settingsGroupDetails = [...meetingSidebar.querySelectorAll("details[data-settings-group]")];
function settingsGroupsForgotten() {
  return isPhoneScreen();
}
function collapseSettingsGroups() {
  for (const details of settingsGroupDetails) details.open = false;
}
// A phone sheet shows one group at a time: opening a group closes the others
// and scrolls its header to the top of the sheet, under the sticky title, so
// what was opened is in view instead of below the fold.
function focusPhoneSettingsGroup(opened) {
  for (const details of settingsGroupDetails) {
    if (details !== opened) details.open = false;
  }
  const section = opened.closest(".settings-section") || opened;
  if (meetingSidebar.getAttribute("aria-hidden") === "true") return;
  const header = meetingSidebar.querySelector(".rail-header");
  const headerBottom = header ? header.getBoundingClientRect().bottom : meetingSidebar.getBoundingClientRect().top;
  // The section's own top border tucks under the title's divider.
  const top = meetingSidebar.scrollTop + section.getBoundingClientRect().top - headerBottom + 1;
  const smooth = !window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
  meetingSidebar.scrollTo({top: Math.max(0, top), behavior: smooth ? "smooth" : "auto"});
}
const bandwidthGroupHint = document.querySelector("#bandwidth-group-hint");

// The collapsed Bandwidth header names the upload quality, so reading what
// is selected needs no expanding. Setting a select's value from code fires no
// change event, so the code paths that do it call this themselves.
function syncBandwidthGroupHint() {
  const label = serverLimitedRowLabel(profile) ||
    optionSourceText(profile.selectedOptions[0]);
  setTextIfChanged(bandwidthGroupHint, label);
}

// The phone sheet's Automatic switch and level slider for the camera and
// audio upload qualities (quality-slider.js); set up below the Advanced row.
let syncProfileSlider = null;
let syncAudioQualitySlider = null;
let syncScreenPurpose = null;

// An option's own name in English, without the "(server limit)" mark. On a
// translated page the option shows another language; a label built from that
// text would stay in it after the next language change.
function optionSourceText(option) {
  if (!option) return "";
  const text = window.SlowMeetI18n?.sourceOf?.(option) ?? option.textContent;
  return text.replace(/ \(server limit\)$/, "").trim();
}

// Under Automatic the ladder decides what is sent, not the choices kept in
// the Resolution, Frame rate and Max bitrate rows. Those rows and the Upload
// quality row then read "Automatic" with the value in force now ("Automatic ·
// High", "Automatic · 15 FPS"); under any other upload quality they show
// their own choice again. Only called once the page has loaded: resolving a
// profile reads state that is declared further down this file.
function syncAutomaticRowValues() {
  // The camera may not be captured yet. Any target other than the shared
  // screen resolves the camera's values.
  const camera = profile.value === "auto" ? resolveVideoProfile("auto", localStream || {}) : null;
  const labels = videoQuality.automaticRowLabels(camera && {
    // In English: the page translation turns the whole label at once.
    profileLabel: optionSourceText([...profile.options].find((option) => option.value === camera.requested.name)),
    width: camera.width,
    height: camera.height,
    fps: camera.fps,
    bitrate: camera.bitrate,
    cameraOff: selectedCameraQuality === "off"
  });
  for (const [select, label] of [
    [profile, labels.profile],
    [cameraQuality, labels.cameraQuality],
    [videoFpsCapSelect, labels.videoFps],
    [videoBitrateCapSelect, labels.videoBitrate]
  ]) {
    if (!select) continue;
    const shown = label || serverLimitedRowLabel(select);
    if (!shown) delete select.dataset.pickerDisplay;
    else if (select.dataset.pickerDisplay !== shown) select.dataset.pickerDisplay = shown;
    // The open list agrees with the closed row: Automatic is the checked
    // entry, and the choice kept in the row says what it is still for. The
    // quality row needs none of this; Automatic is its chosen option.
    if (select === profile) continue;
    if (!label) {
      delete select.dataset.pickerChecked;
      delete select.dataset.pickerChosenNote;
      delete select.dataset.pickerRechoose;
    } else {
      select.dataset.pickerChecked = "auto";
      select.dataset.pickerChosenNote = "your limit in Custom";
      // Picking the kept resolution, frame rate or bitrate again switches
      // to Custom with it.
      select.dataset.pickerRechoose = "true";
    }
  }
  // The estimates in the quality list move with the limits and the audio
  // choice, so they are refreshed on the same occasions.
  refreshUploadEstimates();
  // Screen share and audio have an Automatic of their own, whatever the
  // upload quality. A row left on it shows what that comes to now.
  const screen = resolveVideoProfile(profile.value, screenStream, { forScreen: true });
  const sending = camera || resolveVideoProfile(profile.value, localStream || {});
  const own = videoQuality.automaticChoiceLabels({
    screenFps: userVideoCaps.screenFps === "auto" ? screen?.fps : null,
    screenBitrate: userVideoCaps.screenBitrate === "auto" ? screen?.bitrate : null,
    audioBitrate: selectedAudioUploadQuality === "auto" ? sending?.audioBitrate : null
  });
  for (const [select, label] of [
    [screenFpsCapSelect, own.screenFps],
    [screenBitrateCapSelect, own.screenBitrate],
    [audioUploadQuality, own.audio]
  ]) {
    if (!select) continue;
    const shown = label || serverLimitedRowLabel(select);
    if (!shown) delete select.dataset.pickerDisplay;
    else if (select.dataset.pickerDisplay !== shown) select.dataset.pickerDisplay = shown;
  }
  // The group's header follows suit; outside Automatic it names the quality.
  if (labels.header) setTextIfChanged(bandwidthGroupHint, labels.header);
  else syncBandwidthGroupHint();
  syncQualitySliders(camera, sending);
}

// The phone sliders rest on the level in force: Automatic's current step,
// and under Custom the fixed level nearest its top bitrate. The audio
// slider under Automatic rests on the level nearest the audio bitrate the
// camera's quality sends.
function syncQualitySliders(camera, sending) {
  const sliderTools = window.SlowMeetQualitySlider;
  if (!sliderTools) return;
  syncProfileSlider?.({
    automaticIndex: camera ? profiles.findIndex((item) => item.name === camera.requested.name) : -1,
    otherIndex: usesCustomLimits(profile.value)
      ? sliderTools.nearestIndex(profiles.map((item) => item.bitrate), customTopProfile()?.bitrate) : -1
  });
  syncAudioQualitySlider?.({
    automaticIndex: sliderTools.nearestIndex(audioSliderLevels.map((value) => audioUploadQualityBitrates[value]),
      sending?.audioBitrate)
  });
  syncProfileAdaptSwitch();
  syncScreenPurpose?.();
}

function syncBandwidthRows() {
  syncBandwidthGroupHint();
  syncDevicesGroupHint();
  syncAutomaticRowValues();
}

// The collapsed Devices header names the microphone in use, so which mic
// the call hears is readable without expanding.
const devicesGroupHint = document.querySelector("#devices-group-hint");
function syncDevicesGroupHint() {
  if (!devicesGroupHint || !settingsMic) return;
  setTextIfChanged(devicesGroupHint, settingsMic.selectedOptions[0]?.textContent.trim() || "");
}

const rememberedSettingsGroups = settingsGroupsForgotten() ? [] :
  window.SlowMeetSettingsGroups.parseOpenGroups(
    readStoredValue(settingsGroupsStorageKey),
    settingsGroupDetails.map((details) => details.dataset.settingsGroup));
for (const details of settingsGroupDetails) {
  details.open = rememberedSettingsGroups.includes(details.dataset.settingsGroup);
  details.addEventListener("toggle", () => {
    if (!settingsGroupsForgotten()) writeStoredValue(settingsGroupsStorageKey, window.SlowMeetSettingsGroups.serializeOpenGroups(
      settingsGroupDetails.filter((group) => group.open).map((group) => group.dataset.settingsGroup)));
    if (details.open && isPhoneScreen()) focusPhoneSettingsGroup(details);
    syncBandwidthRows();
  });
}
meetingSidebar.addEventListener("change", syncBandwidthRows);
syncBandwidthGroupHint();

// Phone Bandwidth group (style.css .settings-advanced-toggle): the rows past
// Upload quality open behind Advanced. They start open under a Custom
// quality, whose limits live in those rows, and closed otherwise, each time
// the group is opened.
const bandwidthGroupDetails = settingsGroupDetails.find((details) => details.dataset.settingsGroup === "bandwidth");
const bandwidthAdvancedToggle = document.querySelector("#bandwidth-advanced");
function setBandwidthAdvanced(open) {
  bandwidthGroupDetails?.classList.toggle("is-advanced", open);
  bandwidthAdvancedToggle?.setAttribute("aria-expanded", String(open));
}
bandwidthAdvancedToggle?.addEventListener("click", () => {
  setBandwidthAdvanced(bandwidthAdvancedToggle.getAttribute("aria-expanded") !== "true");
});
bandwidthGroupDetails?.addEventListener("toggle", () => {
  if (bandwidthGroupDetails.open) setBandwidthAdvanced(profile.value.startsWith("custom"));
});

// Phone Bandwidth group (style.css .quality-slider): the camera and audio
// Upload quality rows are an Automatic switch and a slider of the fixed
// levels, which write the hidden selects as their choice rows do. Custom
// and Custom fixed are not slider steps: their limits live under Advanced,
// where the Adapt to network switch picks between the two.
const profileSliderLevels = profiles.map((item) => item.name);
const audioSliderLevels = [...(audioUploadQuality?.options || [])]
  .map((option) => option.value).filter((value) => value !== "auto");
const profileSliderRoot = document.querySelector("#profile-slider");
const audioQualitySliderRoot = document.querySelector("#audio-quality-slider");
if (window.SlowMeetQualitySlider && profileSliderRoot) {
  syncProfileSlider = window.SlowMeetQualitySlider.attach(profileSliderRoot, {select: profile, levels: profileSliderLevels});
}
if (window.SlowMeetQualitySlider && audioQualitySliderRoot && audioUploadQuality) {
  syncAudioQualitySlider = window.SlowMeetQualitySlider.attach(audioQualitySliderRoot, {select: audioUploadQuality, levels: audioSliderLevels});
}
// Phone screen sharing (style.css .screen-purpose): Sharp text, Balanced
// or Smooth video in place of the frame rate and bitrate rows.
const screenPurposeRoot = document.querySelector("#screen-purpose");
if (window.SlowMeetQualitySlider && screenPurposeRoot && screenFpsCapSelect && screenBitrateCapSelect) {
  syncScreenPurpose = window.SlowMeetQualitySlider.attachPurpose(screenPurposeRoot,
    {fpsSelect: screenFpsCapSelect, bitrateSelect: screenBitrateCapSelect});
}
// Shown only under a Custom quality: on is Custom (adapts below the
// limits), off is Custom fixed (holds them), which choosing a limit starts
// from (enterCustomProfile). Its one-line note is fixed in index.html.
const profileAdaptRow = document.querySelector("#profile-adapt-row");
const profileAdaptSwitch = document.querySelector("#profile-adapt");
function syncProfileAdaptSwitch() {
  if (!profileAdaptRow || !profileAdaptSwitch) return;
  const custom = usesCustomLimits(profile.value);
  if (profileAdaptRow.hidden === custom) profileAdaptRow.hidden = !custom;
  if (!custom) return;
  profileAdaptSwitch.checked = profile.value === "custom";
}
profileAdaptSwitch?.addEventListener("change", () => {
  profile.value = profileAdaptSwitch.checked ? "custom" : "custom-fixed";
  profile.dispatchEvent(new Event("input", {bubbles: true}));
  profile.dispatchEvent(new Event("change", {bubbles: true}));
});
syncProfileAdaptSwitch();

// Assigning srcObject reloads the video even when the stream is the same one,
// so the Settings preview only takes a stream that changed. It follows the
// camera's facing like the self-view: a back camera is not mirrored.
function setSettingsPreviewStream(stream) {
  const next = stream || null;
  if (settingsPreview.srcObject !== next) settingsPreview.srcObject = next;
  settingsPreview.classList.toggle("settings-preview--mirrored", cameraFlip.shouldMirror(localCameraFacing()));
}

// A back camera is never mirrored, for the sender or anyone watching, so text
// held up to it reads correctly (camera-flip.js shouldMirror).
function setLocalVideoMirror(enabled) {
  const local = participantElements.get(localParticipantID);
  if (!local) return;
  local.video.classList.toggle("local-camera-preview",
    enabled && cameraFlip.shouldMirror(localCameraFacing()));
  local.video.classList.remove("remote-camera-preview");
}

function updateVideoOrientation(participantID) {
  if (!participantID) return;
  const element = participantElements.get(participantID);
  if (!element) return;
  const isScreenShare = participantID === screenShareOwner;
  const isLocal = participantID === localParticipantID;
  const mirror = !isScreenShare &&
    cameraFlip.shouldMirror(isLocal ? localCameraFacing() : element.cameraFacing);
  element.video.classList.toggle("local-camera-preview", isLocal && mirror);
  element.video.classList.toggle("remote-camera-preview", !isLocal && mirror);
}

function ensureAudioContext() {
  if (!audioContext) {
    const AudioContextClass = window.AudioContext || window.webkitAudioContext;
    if (!AudioContextClass) return undefined;
    const speakerID = selectedDeviceIDs.speaker;
    try {
      audioContext = speakerID ? new AudioContextClass({ sinkId: speakerID }) : new AudioContextClass();
    } catch (_) {
      audioContext = new AudioContextClass();
    }
  }
  audioContext.resume().catch(() => {});
  return audioContext;
}

function signaledRemoteTrackID(receiver) {
  if (!receiver || !peer || typeof signaledTrackID !== "function") return "";
  const transceiver = peer.getTransceivers?.().find((item) => item.receiver === receiver);
  if (!transceiver?.mid) return "";
  return signaledTrackID(peer.remoteDescription?.sdp, transceiver.mid);
}

function remoteParticipantID(streams, track) {
  const streamID = streams?.[0]?.id || "";
  const streamPrefix = "slowmeet-";
  if (streamID.startsWith(streamPrefix)) {
    return streamID.slice(streamPrefix.length).replace(/-(?:audio|camera|screen)$/, "");
  }
  return track.id?.split("|")[0] || "";
}

function bindRemoteScreenTrackForParticipant(participantID, element, track) {
  let stream;
  stream = bindRemoteScreenTrack(element.screenVideo, track, () => {
    if (remoteScreenTracks.get(participantID)?.stream === stream) {
      remoteScreenTracks.delete(participantID);
    }
    updateParticipantVideoVisibility(element);
  });
  remoteScreenTracks.set(participantID, { track, stream });
  return stream;
}

function showSelectedRemoteCamera(element) {
  const participantID = element.item.dataset.participantId;
  const tracks = remoteCameraLayerTracks.get(participantID);
  if (!tracks) return false;
  const track = bindRemoteCameraTrack.selectLayer(tracks, cameraLayerForParticipant(participantID),
    (candidate) => flowingRemoteVideoTrackIDs.has(candidate.id));
  if (track) {
    // Rebinding the track already shown would restart its playback.
    if (element.cameraVideo.srcObject?.getVideoTracks?.()[0] !== track) {
      bindRemoteCameraTrack(element.cameraVideo, track, () => updateParticipantVideoVisibility(element));
    }
  } else {
    bindRemoteCameraTrack.clear(element.cameraVideo);
  }
  updateParticipantVideoVisibility(element);
  return true;
}

// updateFlowingCameraLayers re-picks the shown layer of every remote camera
// whose set of packet-receiving layer tracks changed since the last sample.
function updateFlowingCameraLayers(flowing) {
  const previous = flowingRemoteVideoTrackIDs;
  flowingRemoteVideoTrackIDs = flowing;
  remoteCameraLayerTracks.forEach((tracks, participantID) => {
    const changed = cameraLayerFlowChanged(tracks, previous, flowing);
    const element = participantElements.get(participantID);
    if (changed && element) showSelectedRemoteCamera(element);
  });
}

function cameraLayerFlowChanged(tracks, previous, flowing) {
  for (const track of tracks.values()) {
    if (previous.has(track.id) !== flowing.has(track.id)) return true;
  }
  return false;
}

// subscribedRemoteCameraIDs is the one remote camera subscription list: the
// tiles on the current page plus tiles the user hid but keeps subscribed.
// Pagination and the camera-layer decision both use it, so the two requests
// never disagree and hiding a tile does not renegotiate.
function subscribedRemoteCameraIDs() {
  return [...participantElements.entries()]
    .filter(([participantID, element]) => participantID !== localParticipantID &&
      (!element.item.hidden || hiddenParticipantIDs.has(participantID)))
    .map(([participantID]) => participantID);
}

// cameraLayerForParticipant is the layer the viewer asks one remote camera for.
function cameraLayerForParticipant(participantID) {
  return clampCameraLayer(cameraSenderLayers[participantID] ?? cameraLayer, receiveQualityCap);
}

// applyIncomingCameraShed runs one diagnostics tick of the downlink-overload
// shedding (chooseIncomingCameraShed) and, only when the shed set changes,
// re-sends the subscription and relabels the tiles it touches.
function applyIncomingCameraShed(ownLink) {
  if (!incomingShedState || typeof chooseIncomingCameraShed !== "function") return;
  const cameras = subscribedRemoteCameraIDs().filter((id) => participantElements.get(id)?.item.dataset.camera === "on");
  const decision = chooseIncomingCameraShed(incomingShedState, {
    simulcastEnabled,
    ownLink
  }, {
    cameras: orderCamerasForShed(cameras, { pinnedIDs: pinnedParticipantIDs, lastSpokeAt }),
    pinnedIDs: pinnedParticipantIDs,
    backoff: incomingShedBackoff
  });
  incomingShedState = decision.state;
  if (!decision.changed) return;
  setIncomingShedCameras(decision.shed);
}

function setIncomingShedCameras(shedIDs) {
  const previous = incomingShedCameraIDs;
  incomingShedCameraIDs = new Set(shedIDs);
  for (const id of new Set([...previous, ...incomingShedCameraIDs])) {
    if (previous.has(id) === incomingShedCameraIDs.has(id)) continue;
    const element = participantElements.get(id);
    if (element) updateParticipantVideoVisibility(element);
  }
  renderPeopleList();
  sendVideoSubscriptions(receiveVideoEnabled ? subscribedRemoteCameraIDs() : []);
}

// resetIncomingCameraShed starts a new connection receiving every camera.
function resetIncomingCameraShed() {
  incomingShedState = typeof createIncomingShedState === "function" ? createIncomingShedState() : null;
  incomingShedBackoff?.reset();
  incomingShedCameraIDs = new Set();
}

function sameCameraLayers(a, b) {
  const keys = Object.keys(a);
  return keys.length === Object.keys(b).length && keys.every((id) => a[id] === b[id]);
}

// setCameraLayer applies one sample's layer decision. The per-sender caps are
// judged on the same sample against that layer, so a change of either one
// goes out in a single subscription message.
function setCameraLayer(layer) {
  layer = clampCameraLayer(layer, receiveQualityCap);
  if (!simulcastEnabled || !["low", "medium", "high"].includes(layer)) return;
  const previousSenderLayers = cameraSenderLayers;
  const senderDecision = chooseSenderCameraLayers({
    globalLayer: layer,
    senders: subscribedRemoteCameraIDs().map((id) => {
      // A report older than remoteSourceQualityMaxAgeMs is unknown, not the
      // last loss the sender ever reported.
      const quality = remoteSourceQuality.get(id);
      const fresh = Boolean(quality) && Date.now() - quality.receivedAt <= remoteSourceQualityMaxAgeMs;
      return {
        id,
        videoLossPct: fresh ? quality.videoLossPct : undefined,
        paused: participantElements.get(id)?.item.dataset.camera === "paused"
      };
    }),
    previous: cameraSenderLayerState
  });
  cameraSenderLayerState = senderDecision.state;
  cameraSenderLayers = senderDecision.layers;
  if (cameraLayer === layer && sameCameraLayers(previousSenderLayers, cameraSenderLayers)) return;
  cameraLayer = layer;
  participantElements.forEach((element, id) => {
    if (id !== localParticipantID) showSelectedRemoteCamera(element);
  });
  const visibleCameraIDs = subscribedRemoteCameraIDs();
  sendVideoSubscriptions(receiveVideoEnabled ? visibleCameraIDs : []);
}

function rememberRemoteTrack(participantID, track, receiver) {
  const element = participantElements.get(participantID);
  if (!element) return;
  if (track?.id) {
    element.trackIDs.add(track.id);
    remoteTrackOwners.set(track.id, participantID);
  }
  if (receiver?.id) remoteReceiverOwners.set(receiver.id, participantID);
}

// bindRemoteTrack attaches one remote track to its participant's tile. It is
// the peer connection's ontrack handler and also the rebind path for a
// participant that resumes onto the same receivers (rebindRememberedTracks).
function bindRemoteTrack({ streams, track, receiver }) {
  // Identity comes from the ID the SFU signaled for this receiver's m-line,
  // not track.id, which a reused transceiver keeps from its first use (B12).
  const signaledID = signaledRemoteTrackID(receiver);
  const identity = signaledID && signaledID !== track.id
    ? { id: signaledID, kind: track.kind, streamId: track.streamId }
    : track;
  let participantID = remoteParticipantID(streams, identity);
  let role = remoteMediaRole(streams, identity);
  let element = participantElements.get(participantID);
  if (track.kind === "video") {
    // While someone else shares, an ambiguous video track is the sharer's
    // screen; one that names its participant stays with it (routeRemoteVideo).
    const routed = routeRemoteVideo({
      participantID,
      role,
      known: Boolean(element),
      streamID: streams?.[0]?.id || track?.streamId || track?.StreamID?.() || "",
      trackID: identity?.id || "",
      screenShareOwner,
      localParticipantID
    });
    if (routed.participantID !== participantID) element = participantElements.get(routed.participantID);
    participantID = routed.participantID;
    role = routed.role;
  }
  if (!element) return;
  rememberRemoteTrack(participantID, track, receiver);
  remoteTrackMemory?.remember(participantID, { streams, track, receiver });
  // A reused receiver keeps the jitter target of its previous owner until the
  // next stats sample sets a new one (e).
  if (track.kind === "video") clearVideoJitterBufferTarget(receiver);
  const stream = remoteMediaStream(streams, track);
  if (track.kind === "video") {
    const layer = role === "camera" ? remoteCameraLayer(identity) : "";
    const video = role === "screen" ? element.screenVideo : element.cameraVideo;
    if (layer) {
      const tracks = remoteCameraLayerTracks.get(participantID) || new Map();
      tracks.set(layer, track);
      remoteCameraLayerTracks.set(participantID, tracks);
      const updateSelectedLayer = () => {
        if (remoteCameraLayerTracks.get(participantID) !== tracks || tracks.get(layer) !== track) return;
        if (participantElements.get(participantID) === element) showSelectedRemoteCamera(element);
      };
      track.addEventListener("mute", updateSelectedLayer);
      track.addEventListener("unmute", updateSelectedLayer);
      track.addEventListener("ended", () => {
        if (remoteCameraLayerTracks.get(participantID) !== tracks || tracks.get(layer) !== track) return;
        tracks.delete(layer);
        if (tracks.size === 0) remoteCameraLayerTracks.delete(participantID);
        if (participantElements.get(participantID) === element) showSelectedRemoteCamera(element);
      }, { once: true });
      showSelectedRemoteCamera(element);
    } else {
      if (role === "screen") {
        bindRemoteScreenTrackForParticipant(participantID, element, track);
      } else if (role === "camera") {
        bindRemoteCameraTrack(video, track, () => updateParticipantVideoVisibility(element));
      } else {
        video.srcObject = stream;
      }
    }
    video.autoplay = true;
    video.playsInline = true;
    video.dataset.mediaRole = role;
    remoteTrackRoles.set(track.id, role);
    video.classList.toggle("is-screen-content", role === "screen");
    updateParticipantVideoVisibility(element);
    updateVideoOrientation(participantID);
    if (!layer && (role !== "screen" || video.srcObject?.getTracks().includes(track))) video.play().catch(() => {});
    if (role === "camera") element.video.play().catch(() => {});
  } else {
    element.audio.srcObject = stream;
    element.audio.autoplay = true;
    remoteAudioElements.add(element.audio);
    if (selectedDeviceIDs.speaker && typeof element.audio.setSinkId === "function") {
      element.audio.setSinkId(selectedDeviceIDs.speaker).catch(() => {});
    }
    attachSpeakerAnalyzer(participantID, element.audio, true);
    Promise.resolve(element.audio.play()).then(() => {
      if (remoteAudioElements.size > 0) enableAudio.hidden = true;
    }).catch(() => {
      enableAudio.hidden = false;
      showStatus("Click “Enable remote audio” to hear participants.");
    });
  }
}

// rebindRememberedTracks binds a participant's remembered tracks to its tile
// again when it rejoins under the same ID. A resume inside the reconnect grace
// window keeps the receivers and swaps the media source behind them on the
// server, so no ontrack fires; without this the tile the participant_left
// handler cleared stays silent and black (B11, B9). Only live tracks on
// receivers the current connection still receives on are rebound.
function rebindRememberedTracks(participantID) {
  if (!remoteTrackMemory || !peer) return;
  const receiving = new Set(peer.getTransceivers()
    .filter((transceiver) => !transceiver.stopped &&
      transceiver.currentDirection !== "inactive" && transceiver.currentDirection !== "sendonly")
    .map((transceiver) => transceiver.receiver));
  const events = remoteTrackMemory.take(participantID, (event) =>
    event.track?.readyState === "live" && receiving.has(event.receiver));
  events.forEach((event) => bindRemoteTrack(event));
}

function forgetRemoteTracks(element, participantID) {
  for (const trackID of element?.trackIDs || []) {
    remoteTrackOwners.delete(trackID);
    remoteTrackRoles.delete(trackID);
  }
  for (const [receiverID, owner] of remoteReceiverOwners) {
    if (owner === participantID) remoteReceiverOwners.delete(receiverID);
  }
}

function setParticipantQuality(element, quality) {
  const normalized = participantQualityLabels[quality] ? quality : "unknown";
  if (element.item.dataset.quality === normalized) {
    // The diagnostics loop runs per second per participant; unchanged
    // quality must not rewrite dataset, classes, and aria labels.
    return;
  }
  const label = participantQualityLabels[normalized];
  element.item.dataset.quality = normalized;
  element.item.classList.toggle("is-poor-connection", normalized === "poor");
  element.quality.hidden = normalized === "unknown";
  element.quality.setAttribute("aria-label", `${element.name.textContent} connection quality: ${label}`);
  element.quality.title = `Connection quality: ${label}`;
  updateParticipantAriaLabel(element);
}

function setParticipantQualityFromSample(element, participantID, candidate) {
  const current = element.item.dataset.quality || "unknown";
  const previous = participantQualitySamples.get(participantID) || {
    quality: current,
    poorSamples: 0,
    goodSamples: 0
  };
  const next = stabilizeParticipantQuality(
    current,
    candidate,
    previous.poorSamples,
    previous.goodSamples,
    previous.severeSamples
  );
  participantQualitySamples.set(participantID, next);
  setParticipantQuality(element, next.quality);
}

// A sample that says nothing about a remote sender (silence, too few packets,
// no stats) keeps its badge and streaks, but a poor or degraded badge that has
// heard nothing for silentRemoteBadgeResetSamples samples goes back to unknown
// (nextSilentRemoteBadge). The count lives in the sender's quality samples, so
// any real verdict (setParticipantQualityFromSample replaces the entry) and
// every path that clears the samples also clears it.
function noteSilentRemoteSample(element, participantID) {
  const samples = participantQualitySamples.get(participantID);
  if (!samples) return;
  const next = nextSilentRemoteBadge(samples.silentSamples, element.item.dataset.quality);
  if (next.reset) {
    participantQualitySamples.delete(participantID);
    setParticipantQuality(element, "unknown");
    return;
  }
  samples.silentSamples = next.silentSamples;
}

function participantForInboundStat(stat, trackStatsOwners) {
  return inboundStatOwner(stat.trackIdentifier, trackStatsOwners) ||
    inboundStatOwner(stat.trackId, trackStatsOwners) ||
    inboundStatOwner(stat.receiverId, trackStatsOwners);
}

function inboundStatOwner(key, trackStatsOwners) {
  if (!key) return undefined;
  return remoteTrackOwners.get(key) || remoteReceiverOwners.get(key) || trackStatsOwners.get(key) || undefined;
}

function remoteMediaStream(streams, track) {
  if (streams?.[0]) return streams[0];
  const stream = new MediaStream();
  stream.addTrack(track);
  return stream;
}

function applySpeakerState(participantID, speaking) {
  const element = participantElements.get(participantID);
  if (!element) return;
  element.item.classList.toggle("is-speaking", speaking);
  element.item.dataset.speaking = String(speaking);
  if (speaking) {
    activeSpeakers.add(participantID);
    lastSpokeAt.set(participantID, Date.now());
  } else activeSpeakers.delete(participantID);
}

// refreshPrimarySpeaker recomputes the primary speaker from the active set and
// refreshes the layout once. Speaker flushes can batch several start/stop
// flips in one frame; each flip must update state only, with exactly one
// layout pass afterwards.
const primarySpeakerEligibleScratch = new Map();

function refreshPrimarySpeaker() {
  const eligible = primarySpeakerEligibleScratch;
  eligible.clear();
  for (const [id, level] of speakerLevels) {
    const item = participantElements.get(id)?.item;
    if (activeSpeakers.has(id) && item?.dataset.mic !== "off") eligible.set(id, level);
  }
  meetingViewState.activeSpeakerId = typeof chooseActiveSpeaker === "function"
    ? chooseActiveSpeaker(eligible)
    : [...eligible.keys()].sort()[0] || null;
  eligible.clear();
  participantElements.forEach((participant, id) => {
    participant.item.classList.toggle("is-primary-speaker", id === meetingViewState.activeSpeakerId);
  });
  renderMeetingLayout();
}

function flushSpeakerStates() {
  speakerUpdateTimer = undefined;
  lastSpeakerUpdateAt = performance.now();
  const hadPending = pendingSpeakerStates.size > 0;
  for (const [participantID, speaking] of pendingSpeakerStates) {
    applySpeakerState(participantID, speaking);
  }
  pendingSpeakerStates.clear();
  if (hadPending) refreshPrimarySpeaker();
}

function setSpeakerState(participantID, speaking, immediate = false) {
  if (immediate) {
    pendingSpeakerStates.delete(participantID);
    applySpeakerState(participantID, speaking);
    refreshPrimarySpeaker();
    return;
  }
  pendingSpeakerStates.set(participantID, speaking);
  const elapsed = performance.now() - lastSpeakerUpdateAt;
  if (elapsed >= 300) {
    flushSpeakerStates();
  } else if (!speakerUpdateTimer) {
    speakerUpdateTimer = setTimeout(flushSpeakerStates, 300 - elapsed);
  }
}

// The connection state is this client's own (its one peer connection to the SFU),
// so it belongs on the local side: the local tile carries "Reconnecting…" and the
// local people-list row says so, next to the connection indicator in the top bar.
// Remote tiles do not take it: a local drop says nothing about a remote sender's
// link, so their badges go neutral (unknown) rather than poor, and their state
// is left as the media stream reports it.
function setParticipantConnectionState(state) {
  const disconnected = state === "disconnected";
  participantElements.forEach((element, participantID) => {
    if (participantID === localParticipantID) {
      element.item.dataset.connection = state;
      element.item.classList.toggle("is-disconnected", disconnected);
      updateParticipantTileState(element);
      updateParticipantAriaLabel(element);
      return;
    }
    // A tile already leaving (pending removal) keeps its "left" or
    // "reconnecting" state.
    if (element.item.dataset.connection === "left" || element.item.dataset.connection === "reconnecting") return;
    if (disconnected) {
      participantQualitySamples.delete(participantID);
      setParticipantQuality(element, "unknown");
      return;
    }
    element.item.dataset.connection = state;
    element.item.classList.toggle("is-disconnected", disconnected);
    participantQualitySamples.delete(participantID);
    setParticipantQuality(element, element.item.dataset.debugPoorConnection === "true" ? "poor" : "unknown");
    if (element.item.dataset.camera !== "unknown" || element.item.dataset.mic !== "unknown") {
      updateMediaState({
        participant_id: participantID,
        audio_enabled: element.item.dataset.mic !== "off",
        video_enabled: element.item.dataset.camera === "on",
        video_paused: element.item.dataset.camera === "paused",
        // Replayed from the tile, so a back camera stays unmirrored.
        video_facing: element.cameraFacing
      });
    } else {
      updateParticipantAriaLabel(element);
    }
    updateParticipantTileState(element);
  });
  renderPeopleList();
}

// Sampling every animation frame costs an FFT-window read per participant at
// 60Hz; 15Hz is plenty for speaking detection, with the smoothing time
// constant (about 75ms) preserved across the lower sample rate.
const speakerDetectionIntervalMs = 66;
const speakerLevelTimeConstantMs = 75;
let lastSpeakerDetectionAt = 0;

function runSpeakerDetection(timestamp) {
  const now = typeof timestamp === "number" ? timestamp : performance.now();
  if (lastSpeakerDetectionAt && now - lastSpeakerDetectionAt < speakerDetectionIntervalMs) {
    speakerAnimationFrame = speakerAnalyzers.size > 0
      ? requestAnimationFrame(runSpeakerDetection) : undefined;
    return;
  }
  const sampleInterval = lastSpeakerDetectionAt
    ? Math.min(Math.max(now - lastSpeakerDetectionAt, 1), 250)
    : speakerDetectionIntervalMs;
  lastSpeakerDetectionAt = now;
  const levelAlpha = 1 - Math.exp(-sampleInterval / speakerLevelTimeConstantMs);
  for (const [participantID, entry] of speakerAnalyzers) {
    entry.analyser.getByteTimeDomainData(entry.data);
    let total = 0;
    const data = entry.data;
    for (let i = 0; i < data.length; i++) {
      const normalized = (data[i] - 128) / 128;
      total += normalized * normalized;
    }
    const rms = Math.sqrt(total / entry.data.length);
    entry.level = entry.level * (1 - levelAlpha) + rms * levelAlpha;
    speakerLevels.set(participantID, entry.level);
    const levelDb = 20 * Math.log10(Math.max(entry.level, 0.000001));
    if (participantID === localParticipantID && micLevelMeter) {
      const level = Math.max(0, Math.min(100, Math.round(((levelDb + 60) / 60) * 100)));
      if (level !== lastMicMeterLevel) {
        lastMicMeterLevel = level;
        micLevelMeter.setAttribute("aria-valuenow", String(level));
        micLevelMeter.firstElementChild.style.setProperty("--level-meter-fill", String(level / 100));
      }
    }
    const muted = participantElements.get(participantID)?.item.dataset.mic === "off";
    const aboveThreshold = levelDb > speakerThresholdDb;
    if (participantID === localParticipantID) {
      const shouldWarn = MutedSpeechWarning.advance(
        entry.mutedSpeechWarning,
        muted && aboveThreshold,
        now,
        speakerActivationDelayMs,
        speakerDeactivationHoldMs,
        mutedSpeechWarningRepeatIntervalMs
      );
      if (shouldWarn) showMutedSpeechToast();
      else if (!muted) dismissMutedSpeechToast();
    }
    if (aboveThreshold && !muted) {
      entry.quietSince = 0;
      if (!entry.speaking && !entry.speakingSince) entry.speakingSince = now;
      if (!entry.speaking && now - entry.speakingSince >= speakerActivationDelayMs) {
        entry.speaking = true;
        setSpeakerState(participantID, true);
      }
    } else if (!muted || participantID !== localParticipantID) {
      entry.speakingSince = 0;
      if (entry.speaking && !entry.quietSince) entry.quietSince = now;
      if (entry.speaking && now - entry.quietSince >= speakerDeactivationHoldMs) {
        entry.speaking = false;
        setSpeakerState(participantID, false);
      }
    } else if (entry.speaking) {
      entry.speaking = false;
      entry.speakingSince = 0;
      entry.quietSince = 0;
      setSpeakerState(participantID, false);
    }
  }
  speakerAnimationFrame = speakerAnalyzers.size > 0
    ? requestAnimationFrame(runSpeakerDetection) : undefined;
}

// MediaElementAudioSourceNodes are single-wrap: wrapping the same element
// again throws InvalidStateError, and an element that was ever wrapped routes
// its output only through the WebAudio graph. Keep one node per element so a
// participant who rejoins onto the same tile element reconnects the existing
// node instead of going silent.
const audioElementSourceNodes = new WeakMap();

function attachSpeakerAnalyzer(participantID, source, preserveOutput = false) {
  const context = ensureAudioContext();
  if (!context || !source || speakerAnalyzers.has(participantID)) return;
  try {
    const analyser = context.createAnalyser();
    analyser.fftSize = 512;
    analyser.smoothingTimeConstant = 0.75;
    let sourceNode;
    if (source instanceof MediaStream) {
      sourceNode = context.createMediaStreamSource(source);
    } else {
      sourceNode = audioElementSourceNodes.get(source);
      if (!sourceNode) {
        sourceNode = context.createMediaElementSource(source);
        audioElementSourceNodes.set(source, sourceNode);
      }
    }
    sourceNode.connect(analyser);
    if (preserveOutput) analyser.connect(context.destination);
    speakerAnalyzers.set(participantID, {
      analyser,
      data: new Uint8Array(analyser.fftSize),
      level: 0,
      speaking: false,
      speakingSince: 0,
      quietSince: 0,
      mutedSpeechWarning: MutedSpeechWarning.createState(),
      sourceNode
    });
    if (!speakerAnimationFrame) speakerAnimationFrame = requestAnimationFrame(runSpeakerDetection);
  } catch (_) {
    // Audio analysis is a visual enhancement; media playback must continue if it is unavailable.
  }
}

function attachLocalMicrophoneAnalyzer() {
  const track = localStream?.getAudioTracks()[0];
  if (!track || track.readyState !== "live") return;
  let analysisTrack;
  try {
    analysisTrack = track.clone();
    analysisTrack.enabled = true;
    attachSpeakerAnalyzer(localParticipantID, new MediaStream([analysisTrack]));
    if (speakerAnalyzers.has(localParticipantID)) {
      localMicrophoneAnalysisTrack = analysisTrack;
    } else {
      analysisTrack.stop();
    }
  } catch (_) {
    analysisTrack?.stop();
  }
}

function stopLocalMicrophoneAnalyzer() {
  localMicrophoneAnalysisTrack?.stop();
  localMicrophoneAnalysisTrack = undefined;
}

function removeSpeakerAnalyzer(participantID) {
  if (participantID === localParticipantID) stopLocalMicrophoneAnalyzer();
  const entry = speakerAnalyzers.get(participantID);
  if (!entry) return;
  try {
    entry.sourceNode.disconnect();
    entry.analyser.disconnect();
  } catch (_) {}
  speakerAnalyzers.delete(participantID);
  speakerLevels.delete(participantID);
  setSpeakerState(participantID, false, true);
  if (speakerAnalyzers.size === 0 && speakerAnimationFrame) {
    cancelAnimationFrame(speakerAnimationFrame);
    speakerAnimationFrame = undefined;
  }
}

function resetSpeakerDetection() {
  if (speakerAnimationFrame) cancelAnimationFrame(speakerAnimationFrame);
  if (speakerUpdateTimer) clearTimeout(speakerUpdateTimer);
  speakerAnimationFrame = undefined;
  speakerUpdateTimer = undefined;
  lastSpeakerUpdateAt = 0;
  lastSpeakerDetectionAt = 0;
  pendingSpeakerStates.clear();
  for (const entry of speakerAnalyzers.values()) {
    try {
      entry.sourceNode.disconnect();
      entry.analyser.disconnect();
    } catch (_) {}
  }
  stopLocalMicrophoneAnalyzer();
  speakerAnalyzers.clear();
  activeSpeakers.clear();
  speakerLevels.clear();
  participantElements.forEach((element) => {
    element.item.classList.remove("is-speaking");
  });
  if (micLevelMeter) {
    lastMicMeterLevel = null;
    micLevelMeter.setAttribute("aria-valuenow", "0");
    if (micLevelMeter.firstElementChild) {
      micLevelMeter.firstElementChild.style.setProperty("--level-meter-fill", "0");
    }
  }
  if (audioContext) {
    audioContext.close().catch(() => {});
    audioContext = undefined;
  }
}
// The latest stats sample, kept by reference so Copy diagnostics is never
// stale even while the settings dump is not being rendered.
let latestDiagnosticValues = null;
// The dump is read only from the open Diagnostics group in the open settings
// panel. A collapsed group or a closed sidebar means nobody can see it.
function diagnosticsDumpVisible() {
  return meetingViewState.openPanel === "settings" &&
    meeting.classList.contains("sidebar-open") &&
    diagnostics.closest("details")?.open === true &&
    !diagnostics.closest("[hidden]");
}
function diagnosticCopyPayload() {
  const current = latestDiagnosticValues ?? (diagnostics.textContent || "");
  return JSON.stringify({ current, recentSamples: connectionDiagnosticHistory }, null, 2);
}
diagnostics.closest("details")?.addEventListener("toggle", () => {
  if (latestDiagnosticValues && diagnosticsDumpVisible()) {
    diagnostics.textContent = JSON.stringify(latestDiagnosticValues, null, 2);
  }
});

copyDiagnostics.addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText(diagnosticCopyPayload());
    diagnosticsStatus.textContent = "Diagnostics copied.";
  } catch (_) {
    diagnosticsStatus.textContent = "Clipboard access is unavailable.";
  }
});
enableAudio.addEventListener("click", async () => {
  audioContext?.resume().catch(() => {});
  let blocked = false;
  for (const audio of remoteAudioElements) {
    try {
      await audio.play();
    } catch (_) {
      blocked = true;
    }
  }
  enableAudio.hidden = !blocked || remoteAudioElements.size === 0;
  if (!blocked) showStatus("Remote audio enabled.", statusConfirmationOptions);
});
fetch("/config").then((response) => response.json()).then((config) => {
  noteServerVideoCodecs(config.video_codecs, config.default_video_codec);
  hostLimits.maxVideoBitrate = config.max_video_bitrate || hostLimits.maxVideoBitrate;
  hostLimits.maxVideoFPS = config.max_video_fps || hostLimits.maxVideoFPS;
  hostLimits.maxAudioBitrate = config.max_audio_bitrate || hostLimits.maxAudioBitrate;
  if (config.max_video_quality) hostLimits.maxVideoQuality = config.max_video_quality;
  noteServerMediaSettings(config);
  if (Number.isFinite(config.default_video_fps) && config.default_video_fps > 0) {
    hostDefaults.videoFPS = config.default_video_fps;
  }
  if (Number.isFinite(config.default_audio_bitrate) && config.default_audio_bitrate > 0) {
    hostDefaults.audioBitrate = config.default_audio_bitrate;
  }
  screenShareEnabled = config.screen_share_enabled !== false;
  screen.disabled = !screenShareEnabled;
  if (config.meeting_password_required === false) passwordField.hidden = true;
  if (config.default_video_quality) serverDefaultVideoQuality = config.default_video_quality;
  // Without a saved choice the browser runs Automatic, starting from the
  // server's default quality (initialProfileSelection). It used to take a
  // fixed profile from it, which with the shipped "low" default pinned every
  // fresh browser to 360x240 at 180 kbit/s with no way to climb.
  const selection = joinProfileSelection();
  if (!selection.stored) {
    profile.value = selection.value;
    serverDefaultProfile = selection.serverDefaultProfile;
    if (!peer) adaptationLevel = selection.adaptationLevel;
  }
  applyServerDefaultChoices();
  videoLimitsChanged({ toTop: true });
  syncBandwidthGroupHint();
  if (peer) applyProfile(profile.value, peer, screenStream || localStream);
}).catch(() => {});
if (storedProfile && [...profile.options].some((option) => option.value === storedProfile)) {
  profile.value = storedProfile;
}
if (cameraQuality) cameraQuality.value = selectedCameraQuality;
syncBandwidthGroupHint();
if (audioUploadQuality) audioUploadQuality.value = selectedAudioUploadQuality;
if (usesCustomLimits(profile.value)) adaptationLevel = activeLadder().length - 1;
refreshCameraConstraints();
refreshVideoCapSelects();

let roomRosterRefreshTimer;
let roomRosterDebounceTimer;
let roomRosterController;
let roomRosterRequestVersion = 0;
let roomRosterCanRefresh = false;
let roomRosterHasLoaded = false;
let roomRosterPasswordRejected = false;
const roomRosterWrongPassword = "That password is not correct. Check it and try again.";

function clearRoomRoster() {
  roomRosterCount.textContent = "";
  roomRosterCount.hidden = true;
  roomRosterList.replaceChildren();
  roomRosterList.hidden = true;
  roomRosterHasLoaded = false;
}

function setRoomRosterStatus(message, clear = false) {
  if (clear) clearRoomRoster();
  roomRosterStatus.textContent = message;
  roomRosterStatus.hidden = false;
}

function stopRoomRosterRefresh() {
  clearTimeout(roomRosterRefreshTimer);
  roomRosterRefreshTimer = undefined;
}

function cancelRoomRosterRequest() {
  roomRosterRequestVersion += 1;
  roomRosterController?.abort();
  roomRosterController = undefined;
}

function stopRoomRoster() {
  clearTimeout(roomRosterDebounceTimer);
  roomRosterCanRefresh = false;
  stopRoomRosterRefresh();
  cancelRoomRosterRequest();
}

function renderRoomRoster(activeParticipants) {
  const rows = activeParticipants
    .filter((participant) => typeof participant?.name === "string" && participant.name.length > 0)
    .map((participant) => {
      const row = document.createElement("li");
      row.className = "room-roster__item";

      const initials = document.createElement("span");
      initials.className = "room-roster__initials";
      initials.setAttribute("aria-hidden", "true");
      initials.textContent = initialsFor(participant.name);

      const name = document.createElement("span");
      name.className = "room-roster__name";
      name.textContent = participant.name;

      row.append(initials, name);
      return row;
    });

  roomRosterCount.textContent = `${rows.length} participant${rows.length === 1 ? "" : "s"}`;
  roomRosterCount.hidden = false;
  roomRosterList.replaceChildren(...rows);
  roomRosterList.hidden = rows.length === 0;
  roomRosterStatus.textContent = rows.length === 0 ? "No one is here yet." : "";
  roomRosterStatus.hidden = rows.length > 0;
  roomRosterHasLoaded = true;
}

function scheduleRoomRosterRefresh(delay = 10000) {
  stopRoomRosterRefresh();
  if (!roomRosterCanRefresh || document.hidden || welcomeGrid.hidden) return;
  roomRosterRefreshTimer = setTimeout(refreshRoomRoster, delay);
}

async function refreshRoomRoster() {
  if (document.hidden || welcomeGrid.hidden) return;
  stopRoomRosterRefresh();
  roomRosterController?.abort();

  const controller = new AbortController();
  roomRosterController = controller;
  const requestVersion = ++roomRosterRequestVersion;
  let nextRefreshDelay;
  if (!roomRosterHasLoaded) setRoomRosterStatus("Loading participants...");

  try {
    const response = await fetch("/room/participants", {
      method: "POST",
      headers: {"Content-Type": "application/json"},
      body: JSON.stringify({password: passwordInput.value}),
      cache: "no-store",
      signal: controller.signal
    });
    const payload = await response.json().catch(() => null);
    if (requestVersion !== roomRosterRequestVersion) return;

    if (response.status === 401 || response.status === 403) {
      roomRosterCanRefresh = false;
      // A check after a typing pause must not call a half-typed password
      // wrong; that is said once the user leaves the field.
      roomRosterPasswordRejected = response.status === 403;
      setRoomRosterStatus(roomRosterPasswordRejected && document.activeElement !== passwordInput
        ? roomRosterWrongPassword
        : "Enter the meeting password to see who is in the room.", true);
      return;
    }
    if (response.status === 429) {
      // Each wrong password uses up the per-minute check budget; polling
      // waits for it to refill instead of reporting a load failure.
      roomRosterCanRefresh = true;
      nextRefreshDelay = 60000;
      setRoomRosterStatus("Too many password checks. Trying again in a minute.");
      return;
    }
    if (!response.ok || !Array.isArray(payload?.participants)) {
      throw new Error("participant preview unavailable");
    }

    roomRosterPasswordRejected = false;
    renderRoomRoster(payload.participants);
    roomRosterCanRefresh = true;
  } catch (error) {
    if (error.name === "AbortError" || requestVersion !== roomRosterRequestVersion) return;
    roomRosterCanRefresh = true;
    const message = roomRosterHasLoaded
      ? "Could not refresh the participant list. Showing the last update."
      : "Could not load participants. Try again in a moment.";
    setRoomRosterStatus(message);
  } finally {
    if (roomRosterController === controller) roomRosterController = undefined;
    if (requestVersion === roomRosterRequestVersion) scheduleRoomRosterRefresh(nextRefreshDelay);
  }
}

function queueRoomRosterRefresh() {
  clearTimeout(roomRosterDebounceTimer);
  roomRosterCanRefresh = false;
  roomRosterPasswordRejected = false;
  stopRoomRosterRefresh();
  cancelRoomRosterRequest();
  // A non-empty password check uses the per-minute budget, so it waits for
  // a longer pause in typing (or for the field to lose focus).
  roomRosterDebounceTimer = setTimeout(() => {
    roomRosterDebounceTimer = undefined;
    refreshRoomRoster();
  }, passwordInput.value ? 1500 : 450);
}

passwordInput.addEventListener("input", queueRoomRosterRefresh);
passwordInput.addEventListener("blur", () => {
  // The window losing focus (a password manager, another app) keeps the
  // field focused and is not the user leaving it.
  if (document.activeElement === passwordInput) return;
  if (roomRosterDebounceTimer !== undefined) {
    clearTimeout(roomRosterDebounceTimer);
    roomRosterDebounceTimer = undefined;
    refreshRoomRoster();
  } else if (roomRosterPasswordRejected) {
    setRoomRosterStatus(roomRosterWrongPassword, true);
  }
});
document.addEventListener("visibilitychange", () => {
  if (document.hidden) {
    stopRoomRosterRefresh();
    return;
  }
  const activeMethod = connectionMethod;
  const sessionToken = meeting.hidden ? undefined : reconnectToken;
  refreshICEConfig(sessionToken).then((refreshed) => {
    // The roster timer was stopped on hide, so it is re-armed here even when
    // the ICE refresh failed or was superseded; otherwise it stays frozen.
    if (refreshed && !meeting.hidden && !connectionMethodOptions.get(activeMethod)?.enabled) {
      connectionMethod = activeMethod;
      selectConnectionMethod("auto");
    }
    if (!welcomeGrid.hidden) refreshRoomRoster();
  });
});
refreshRoomRoster();

// Registered before the link sync below, which must already see the typed
// name as the visitor's own.
nameInput.addEventListener("input", () => {
  nameIsGenerated = false;
});
// A guest name is there to be replaced: selected on focus, so typing
// overwrites it. Deferred, because a click places the caret after focus.
nameInput.addEventListener("focus", () => {
  if (!nameIsGenerated) return;
  requestAnimationFrame(() => {
    if (nameIsGenerated && document.activeElement === nameInput) nameInput.select();
  });
});
nameInput.addEventListener("input", syncLoginURL);
nameInput.addEventListener("input", () => {
  nameInput.setCustomValidity("");
  nameInput.removeAttribute("aria-invalid");
});
form.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (joinButton.disabled) return;
  // `required` accepts a name of only spaces, which the server refuses.
  // Checked before anything is saved, so the stored name survives.
  if (!nameInput.value.trim()) {
    nameInput.setCustomValidity("Enter your name.");
    nameInput.setAttribute("aria-invalid", "true");
    nameInput.focus();
    nameInput.reportValidity();
    return;
  }
  const requestedMethod = joinConnectionMethod?.value || "auto";
  joinButton.disabled = true;
  if (!(await refreshICEConfig(undefined))) {
    setJoinStatus("Connection settings could not be refreshed. Please try again.", "error");
    joinButton.disabled = false;
    return;
  }
  const method = connectionMethodOptions.get(requestedMethod);
  if (!method?.enabled) {
    setJoinStatus(method?.reason || "That connection method is no longer available. Choose another method.", "error");
    joinButton.disabled = false;
    return;
  }
  if (!selectConnectionMethod(requestedMethod)) {
    joinButton.disabled = false;
    return;
  }
  connectionHistoryModel?.clear();
  hideRecordedConnectionHistory();
  updateConnectionHistoryControls();
  const name = nameInput.value.trim();
  if (!nameIsGenerated) writeStoredValue("meeting.displayName", name);
  announcedAssignedName = undefined;
  stopDeviceTest();
  deviceTestStatus.textContent = "";
  intentionalClose = false;
  joinID = newJoinID();
  connectSocket(name, passwordInput.value);
});

joinConnectionMethod?.addEventListener("change", () => {
  if (selectConnectionMethod(joinConnectionMethod.value)) syncLoginURL();
});
settingsConnectionMethod?.addEventListener("change", () => selectConnectionMethod(settingsConnectionMethod.value));

iceConfigReady.then(() => {
  if (loginURLPreferences.autoLogin) form.requestSubmit();
});

// A reconnect the server refuses for good (the password changed, or the room
// filled during the drop) would otherwise wait out the admission timeout and
// then back off for minutes. It ends the meeting and the join form says why.
function returnToJoinForm(refusal) {
  intentionalClose = true;
  // Closed first, so leaving sends no "leave" on the refused socket.
  socket?.close();
  leave.click();
  showJoinForm();
  if (refusal === "password") {
    passwordField.hidden = false;
    showStatus("You were disconnected, and the meeting password has changed. Enter the new password to rejoin.");
    passwordInput.focus();
    passwordInput.select();
    return;
  }
  showStatus("You were disconnected, and the room is now full. Try again after someone leaves.");
  nameInput.focus();
}

// crypto.randomUUID exists only on secure pages; this works on plain HTTP too.
function newJoinID() {
  return [...crypto.getRandomValues(new Uint8Array(16))]
    .map((byte) => byte.toString(16).padStart(2, "0")).join("");
}

function signalingURL() {
  return `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/ws`;
}

// A second connection to the same server, closed as soon as it opens.
function openSignalingProbe(opened) {
  const probe = new WebSocket(signalingURL());
  probe.addEventListener("open", opened);
  return () => probe.close();
}

// The join got no answer in time. In a call this is one more failed
// reconnect; on the join form nobody else would try again.
function handleJoinTimeout(targetSocket, name, password, attempt) {
  if (!meeting.hidden) {
    abandonSocket(targetSocket);
    return;
  }
  if (attempt + 1 < window.SlowMeetDeadConnection.maxJoinAttempts) {
    connectSocket(name, password, attempt + 1);
    return;
  }
  socketGeneration++;
  targetSocket.close();
  setJoinStatus("Unable to connect.", "error");
  joinButton.disabled = false;
}

function connectSocket(name, password, attempt = reconnectAttempts) {
  const generation = ++socketGeneration;
  if (socket && socket.readyState !== WebSocket.CLOSED) {
    socket.close();
  }
  setJoinStatus("Joining meeting…");
  const currentSocket = new WebSocket(signalingURL());
  socket = currentSocket;
  signalingWatchdog?.stop();
  const watchdog = window.SlowMeetDeadConnection.createSignalingWatchdog({
    isCurrent: () => generation === socketGeneration,
    sendPing: () => currentSocket.send(JSON.stringify({ version: 1, type: "ping" })),
    openProbe: openSignalingProbe,
    onJoinTimeout: () => handleJoinTimeout(currentSocket, name, password, attempt),
    onDead: () => abandonSocket(currentSocket)
  });
  signalingWatchdog = watchdog;
  watchdog.joining(attempt);
  currentSocket.addEventListener("open", () => {
    if (generation !== socketGeneration) return;
    clearTimeout(reconnectTimer);
    reconnectTimer = undefined;
    // reconnectAttempts is not cleared here: an open socket proves only that
    // signaling is reachable. Every later failure (credentials, media setup,
    // negotiation timeout, exhausted ICE restarts) closes this socket again,
    // and clearing the count on open kept the retry delay at its minimum and
    // the retry limit unreachable. The count clears once media connects.
    // A non-empty reconnect token means this connection resumes a dropped
    // session; the participant response then counts a successful reconnect.
    wasReconnectResume = Boolean(reconnectToken);
    // Settled within a second of page load, so only a join in that first
    // second waits for it.
    videoCodecClaimReady.then(() => {
      if (generation !== socketGeneration || currentSocket.readyState !== WebSocket.OPEN) return;
      try {
        currentSocket.send(JSON.stringify({
          version: 1, type: "join", name, password, reconnect_token: reconnectToken, join_id: joinID || undefined,
          video_codecs: videoCodecsClaim() || undefined
        }));
      } catch (_) {
        // The socket can close between open and the join send; the close
        // handler drives the reconnect path.
      }
    });
  });
  currentSocket.addEventListener("message", ({ data }) => {
    if (generation !== socketGeneration) return;
    lastSignalingMessageAtMs = Date.now();
    watchdog.heard();
    const message = parseSignalingMessage(data);
    if (!message) {
      showStatus("Received an invalid server message.");
      return;
    }
    handleWebRTCMessage(message, generation);
    if (message.type === "screen_share_state") {
      const previousScreenShareOwner = screenShareOwner;
      screenShareOwner = message.screen_share_active === true ? message.screen_share_owner : undefined;
      participantElements.forEach(updateParticipantTileState);
      if (previousScreenShareOwner && previousScreenShareOwner !== screenShareOwner) {
        const previousElement = participantElements.get(previousScreenShareOwner);
        const previousBinding = remoteScreenTracks.get(previousScreenShareOwner);
        const cleared = previousElement && previousBinding && bindRemoteScreenTrack.clear(
          previousElement.screenVideo,
          previousBinding.stream,
          () => updateParticipantVideoVisibility(previousElement)
        );
        if (cleared && previousBinding.track.readyState === "ended") {
          remoteScreenTracks.delete(previousScreenShareOwner);
        }
      }
      if (screenShareOwner && screenShareOwner !== localParticipantID) {
        const activeElement = participantElements.get(screenShareOwner);
        const activeBinding = remoteScreenTracks.get(screenShareOwner);
        if (activeBinding?.track.readyState === "ended") {
          remoteScreenTracks.delete(screenShareOwner);
        } else if (activeElement && activeBinding) {
          bindRemoteScreenTrackForParticipant(
            screenShareOwner,
            activeElement,
            activeBinding.track
          );
        }
      }
      meetingViewState.activeScreenShareId = screenShareOwner || (screenStream ? localParticipantID : null);
      updateVideoOrientation(previousScreenShareOwner);
      updateVideoOrientation(screenShareOwner);
      updateScreenShareUI();
      if (screenShareRequest) {
        const granted = screenShareRequest.active
          ? screenShareOwner === localParticipantID
          : !screenShareOwner;
        if (granted) {
          clearTimeout(screenShareRequest.timer);
          screenShareRequest.resolve();
          screenShareRequest = undefined;
        } else if (screenShareRequest.active && screenShareOwner &&
            screenShareOwner !== localParticipantID) {
          clearTimeout(screenShareRequest.timer);
          screenShareRequest.reject(new Error("screen sharing is already active"));
          screenShareRequest = undefined;
        }
      }
      return;
    }
    if (message.type === "chat_message") {
      if (message.text) addChatMessage(message.name || "Participant", message.text);
      return;
    }
    if (message.type === "room_full") {
      showToast("Someone could not join because the room is full.", "warning");
      return;
    }
    if (message.type === "emoji_reaction") {
      renderReaction(message);
      return;
    }
    if (message.type === "hand_state") {
      updateParticipantHandState(message);
      return;
    }
    if (message.type === "config_update") {
      if (Number.isFinite(message.max_video_bitrate) && message.max_video_bitrate > 0) {
        hostLimits.maxVideoBitrate = message.max_video_bitrate;
      }
      if (Number.isFinite(message.max_video_fps) && message.max_video_fps > 0) {
        hostLimits.maxVideoFPS = message.max_video_fps;
      }
      if (Number.isFinite(message.max_audio_bitrate) && message.max_audio_bitrate > 0) {
        hostLimits.maxAudioBitrate = message.max_audio_bitrate;
      }
      if (message.max_video_quality) hostLimits.maxVideoQuality = message.max_video_quality;
      noteServerMediaSettings(message);
      applyServerDefaultChoices();
      noteServerVideoCodecs(message.video_codecs, message.default_video_codec);
      if (message.screen_share_enabled === false) {
        screenShareEnabled = false;
        if (screenStream) stopScreenShare();
      } else if (message.screen_share_enabled === true) {
        screenShareEnabled = true;
      }
      updateScreenShareUI();
      videoLimitsChanged();
      applyProfile(profile.value, peer, screenStream || localStream);
      return;
    }
    if (message.type === "error") {
      const routing = errorAffects(message);
      if (relayRotation?.isPending() && message.code === "ice_restart_rate_limited") {
        relayRotation.rotationFailed(Date.now());
      }
      // A rejected offer can be the restart's own offer (a method switch), so
      // it retries the restart too instead of leaving restartRequested stuck.
      if (restartRequested && peer && socket && (routing.legacy || routing.iceRestart || (routing.offerRejected && !routing.offerRetry))) {
        restartRequested = false;
        directDisconnectCounted = false;
        scheduleIceRestartRetry(peer, socket, generation);
      }
      // A screen-share start reports its own failure through the rejected
      // request, so the error is not shown twice.
      let reportedByRequest = false;
      if (screenShareRequest && routing.screenShare) {
        clearTimeout(screenShareRequest.timer);
        screenShareRequest.reject(new Error(message.error || "screen share request failed"));
        screenShareRequest = undefined;
        reportedByRequest = !routing.legacy;
      }
      if (pendingHandState !== undefined && routing.handState) {
        pendingHandState = undefined;
        updateRaisedHandsUI();
      }
      if (routing.offerRejected && peer && socket) {
        // The server refused our offer, so no answer will come. Roll back the
        // local offer and fail the in-flight renegotiation now instead of
        // waiting for the 15s watchdog.
        const rejectedPeer = peer;
        const rejectedSocket = socket;
        const rejectedQueue = renegotiationQueue;
        enqueuePeerNegotiation(async () => {
          if (!isCurrentWebRTC(generation, rejectedPeer, rejectedSocket)) return;
          if (rejectedPeer.signalingState === "have-local-offer") {
            await rejectedPeer.setLocalDescription({ type: "rollback" }).catch(() => {});
            remoteDescriptionSet = Boolean(rejectedPeer.remoteDescription);
            await flushPendingCandidates(rejectedPeer);
          }
          if (routing.offerRetry) {
            // Keep the batch queued for the retry timer below instead of failing it.
            rejectedQueue?.rollback();
            return;
          }
          rejectedQueue?.fail(new Error(message.error || "renegotiation offer was rejected"));
        }).catch(() => {});
      }
      if (routing.offerRetry && peer && socket) {
        // The rate-limited offer was rolled back above; resume the queued
        // renegotiation once instead of waiting for the 15s watchdog to reconnect.
        const retryGeneration = generation;
        const retryPeer = peer;
        const retrySocket = socket;
        setTimeout(() => {
          if (!isCurrentWebRTC(retryGeneration, retryPeer, retrySocket)) return;
          renegotiationQueue?.resume();
        }, 2000);
      }
      if (routing.mediaStateRetry && mediaStateRetryTimer === undefined) {
        mediaStateRetryTimer = setTimeout(() => {
          mediaStateRetryTimer = undefined;
          sendMediaState();
        }, 3000);
      }
      notePublishStatsRefused(message);
      const errorText = message.error === "meeting is full"
        ? "This room is full. Try again after someone leaves."
        : message.error;
      if (routing.joinRefused && !meeting.hidden) {
        returnToJoinForm(routing.joinRefused);
        return;
      }
      if (message.code === "chat_rate_limited") {
        // The client budget normally stops this first (a reconnect or a clock
        // jump can still get here). The error does not say which message was
        // dropped, so none is marked; the user is told and sending pauses.
        chatRateBudget?.noteRejected(Date.now());
        showToast("A chat message was not delivered because messages were sent too quickly. Wait a few seconds, then send it again.", "warning");
      } else if (!routing.statusText) {
        console.warn("Server rate-limited background update", message.request_type, message.error);
      } else if (meeting.hidden) {
        setJoinStatus(errorText, "error");
      } else if (!routing.legacy && backgroundErrorRequests.has(message.request_type)) {
        // Negotiation and subscription errors are retried or recovered above;
        // the connection chip and recovery banner already tell the user.
        console.warn("Server refused a background request", message.request_type, message.error);
      } else if (errorText && !reportedByRequest) {
        // The join form, and its status line, are hidden during the meeting.
        showToast(message.code === "room_state_rate_limited"
          ? "Too many changes at once. Wait a moment, then try again."
          : errorText, "warning");
      }
      if (meeting.hidden && routing.joinReset) joinButton.disabled = false;
      return;
    }
    if (message.type === "video_codec_state") {
      noteRoomVideoCodecs(message.room_video_codecs, false);
      return;
    }
    if (message.type === "participant") {
      if (window.SlowMeetVideoCodec.isCodec(message.default_video_codec)) {
        videoCodecServerDefault = message.default_video_codec;
      }
      noteRoomVideoCodecs(message.room_video_codecs, true);
    }
    if (message.type === "participant" || message.type === "participant_joined") {
      const participant = message.participant;
      // A resume into a tile still shown as reconnecting: the chat never said
      // this participant left, so it does not say they joined either.
      const resumed = participantElements.get(participant.id)?.item.dataset.connection === "reconnecting";
      addParticipant(participant);
      if (message.type === "participant_joined") {
        // The server replays participant_joined, marked replay, for everyone
        // already in the room right after our own participant message; only a
        // real arrival gets a chat line. A time window here used to swallow
        // people who joined within 1.5 s of us.
        if (!message.replay && !resumed) addChatSystem(`${participant.name} joined the room`);
        rebindRememberedTracks(participant.id);
      }
        if (message.type === "participant") {
          localParticipantID = participant.id;
          markLocalParticipant(participant.id);
          updateParticipantPagination();
          localParticipantName = participant.name;
          // Said once per assigned name, not again on every resume.
          if (participant.name !== name && participant.name !== announcedAssignedName) {
            showToast(`${name} is already in the room. You joined as ${participant.name}.`);
          }
          announcedAssignedName = participant.name;
          publishAdmittedSocket = currentSocket;
          reconnectToken = message.reconnect_token;
          watchdog.admitted();
          if (wasReconnectResume) {
            wasReconnectResume = false;
            connectionMetrics.reconnects += 1;
          }
          brandBar.hidden = true;
        welcomeGrid.hidden = true;
        stopRoomRoster();
        form.hidden = true;
        const enteringMeeting = meeting.hidden;
        meeting.hidden = false;
        if (meetingEnded) meetingEnded.hidden = true;
        if (enteringMeeting) {
          // Hiding the join form drops focus to <body>. The heading, not Mic,
          // takes it: Space on a focused Mic would toggle the microphone.
          if (!isVisibleFocusTarget(document.activeElement) || document.activeElement === document.body) {
            document.querySelector("#meeting-title")?.focus({ preventScroll: true });
          }
          // The stage was hidden until now; a live region changed in the same
          // task as it appears is not announced. Clearing it first keeps the
          // write a change on rejoin, when it still holds the same text.
          if (participantFocusStatus) participantFocusStatus.textContent = "";
          setTimeout(() => {
            if (participantFocusStatus && !meeting.hidden) participantFocusStatus.textContent = "Joined the meeting.";
          }, 100);
        }
        setJoinStatus("");
        statusRouter?.clear();
        const chatRejoined = chatRejoinPending;
        chatRejoinPending = false;
        if (Array.isArray(message.chat_history)) {
          if (chatRejoined) {
            // The retained history is the whole conversation, including our
            // own messages (shown locally without an id): rebuild the rail
            // from it instead of appending duplicates. Unread stays counted.
            chatMessages?.replaceChildren();
            chatHistoryTracker?.reset();
            chatPinnedToBottom = true;
            if (newMessages) newMessages.hidden = true;
          }
          const applyHistory = (entries) => {
            entries.forEach((entry) => {
              addChatMessage(entry.author, entry.text, false, entry.participantId === localParticipantID, entry.timestamp, true);
            });
          };
          if (chatHistoryTracker) {
            applyHistory(chatHistoryTracker.apply(message.chat_history));
          } else {
            applyHistory(message.chat_history.filter((entry) => entry?.text));
          }
        } else if (chatRejoined) {
          addChatRejoinNotice();
        }
        startWebRTC();
      }
    }
    if (message.type === "source_quality" && message.participant_id) {
      // Camera and audio loss before the SFU forwards them, as the SFU
      // measures it, and the sender's own reported uplink jitter.
      const percent = (value) => {
        const tenths = Number(value ?? 0);
        return Number.isFinite(tenths) && tenths >= 0 ? tenths / 10 : null;
      };
      const milliseconds = (value) => {
        const ms = Number(value ?? 0);
        return Number.isFinite(ms) && ms >= 0 ? ms : null;
      };
      remoteSourceQuality.set(message.participant_id, {
        videoLossPct: percent(message.uplink_loss10),
        audioLossPct: percent(message.audio_loss10),
        jitterMs: milliseconds(message.uplink_jitter_ms),
        audioJitterMs: milliseconds(message.audio_uplink_jitter_ms),
        // When this report arrived: a sender that stops reporting (its camera
        // is off) must not keep its last loss pinning the camera cap.
        receivedAt: Date.now()
      });
    }
    if (message.type === "publish_stats" && message.participant_id) {
      const stats = mediaProfile?.normalizePublishStats(message.publish);
      if (stats) remotePublishStats.set(message.participant_id, stats);
      else remotePublishStats.delete(message.participant_id);
      const roundTrip = participantDelay?.normalizeRoundTrip(message.rtt_ms) ?? null;
      if (roundTrip === null) remoteRoundTrips.delete(message.participant_id);
      else remoteRoundTrips.set(message.participant_id, roundTrip);
      updatePeopleMedia();
    }
    if (message.type === "downlink_quality") {
      const tenths = Number(message.packet_loss10 ?? 0);
      const jitter = Number(message.jitter_ms ?? 0);
      // How long the download holds the SFU's packets in a queue that does
      // not empty; an older server sends none, which reads as no queue.
      const queue = Number(message.queue_delay_ms ?? 0);
      serverDownlink = Number.isFinite(tenths) && tenths >= 0 && Number.isFinite(jitter) && jitter >= 0
        ? { lossPct: tenths / 10, jitterMs: jitter, queueMs: Number.isFinite(queue) && queue >= 0 ? queue : 0, at: Date.now() }
        : null;
    }
    if (message.type === "viewers_overloaded") {
      // Every receiver of this participant's video is on an overloaded
      // download; the server repeats it every second while it holds.
      viewersOverloadedAt = message.viewers_overloaded === true ? Date.now() : null;
      listenersOverloadedAt = message.listeners_overloaded === true ? Date.now() : null;
    }
    if (message.type === "participant_left" && message.participant?.id) {
      const leftParticipant = message.participant;
      const leftName = leftParticipant.name || "A participant";
      const element = participantElements.get(leftParticipant.id);
      // A dropped connection whose seat the server holds shows as
      // reconnecting until a resume reuses the tile or the delay ends;
      // the chat says "left" only if it ends.
      const reconnecting = element !== undefined && message.reconnect_grace_ms > 0;
      if (!reconnecting) addChatSystem(`${leftName} left the room`);
      if (element) {
        // Schedule the tile's removal before any of the UI updates below, so
        // an exception in one of them cannot leave a "Participant left" ghost
        // tile behind (B10 in docs/network-testing.md).
        const removalTimer = setTimeout(() => {
          participantRemovalTimers.delete(leftParticipant.id);
          if (participantElements.get(leftParticipant.id)?.item === element.item) {
            if (reconnecting) addChatSystem(`${leftName} left the room`);
            // The window closed without a rejoin: the dropped pin is not restored later.
            pinnedBeforeLeave.delete(leftParticipant.id);
            tileFitObserver?.unobserve(element.item);
            element.item.remove();
            participantElements.delete(leftParticipant.id);
            // remoteTrackMemory keeps this participant's tracks: a resume
            // inside the grace window rebinds them on participant_joined,
            // usually after this timer (remote-track-memory.js).
            if (stageFocusParticipantID === leftParticipant.id) clearStageFocus(true);
            remoteCameraLayerTracks.delete(leftParticipant.id);
            const orderIndex = participantOrder.indexOf(leftParticipant.id);
            if (orderIndex >= 0) participantOrder.splice(orderIndex, 1);
            if (reconnecting) {
              // The kept hand leaves with the tile.
              normalizeRaisedHandOrders();
              updateRaisedHandsUI();
              renderPeopleList();
            }
            updateParticipantCount();
            renderMeetingLayout();
          }
        }, tileRemovalDelayMs(message.reconnect_grace_ms));
        const previousRemovalTimer = participantRemovalTimers.get(leftParticipant.id);
        if (previousRemovalTimer) clearTimeout(previousRemovalTimer);
        participantRemovalTimers.set(leftParticipant.id, removalTimer);
        if (participantMenuOwner?.participantID === leftParticipant.id) closeParticipantMenu(false);
        // Remember a pin the leave drops so a quick rejoin can restore it (a)
        // unless the user changes the pin first (setPinnedParticipant clears it).
        if (pinnedParticipantIDs.includes(leftParticipant.id)) {
          pinnedBeforeLeave.add(leftParticipant.id);
          setPinnedParticipant(leftParticipant.id);
        }
        participantQualitySamples.delete(leftParticipant.id);
        // The uplink loss the SFU reported for the old session must not discount
        // a peer that rejoins under the same ID (c).
        remoteSourceQuality.delete(leftParticipant.id);
        lastSpokeAt.delete(leftParticipant.id);
        remotePublishStats.delete(leftParticipant.id);
        remoteRoundTrips.delete(leftParticipant.id);
        delayMeter?.forget(leftParticipant.id);
        // The per-sender camera cap of the old session must not carry over to
        // a quick rejoin under the same ID.
        delete cameraSenderLayers[leftParticipant.id];
        delete cameraSenderLayerState[leftParticipant.id];
        remoteAudioElements.delete(element.audio);
        removeSpeakerAnalyzer(leftParticipant.id);
        forgetRemoteTracks(element, leftParticipant.id);
        remoteCameraLayerTracks.delete(leftParticipant.id);
        remoteScreenTracks.delete(leftParticipant.id);
        element.item.classList.remove("is-speaking");
        element.item.classList.add("is-disconnected");
        element.item.dataset.connection = reconnecting ? "reconnecting" : "left";
        // The server keeps a held seat's raised hand and queue place, so a
        // reconnecting tile keeps them too; they go when the tile does.
        if (!reconnecting) {
          element.item.dataset.handRaised = "false";
          element.item.dataset.handOrder = "0";
          normalizeRaisedHandOrders();
          handStateVersions.delete(leftParticipant.id);
        }
        element.micIndicator.setAttribute("aria-label", `${leftName} ${reconnecting ? "reconnecting" : "disconnected"}`);
        updateParticipantTileState(element);
        renderPeopleList();
      }
      if (leftParticipant.id === screenShareOwner) {
        screenShareOwner = undefined;
        updateScreenShareUI();
      }
    }
  });
  currentSocket.addEventListener("close", () => {
    watchdog.stop();
    if (generation !== socketGeneration) return;
    handleSocketLost();
  });
  currentSocket.addEventListener("error", () => {
    if (generation === socketGeneration) setJoinStatus("Unable to connect.", "error");
  });
}

// Runs once per lost signaling socket: from its close event, or at once from
// abandonSocket, which makes that socket's late close event stale.
function handleSocketLost() {
  if (pendingHandState !== undefined) {
    pendingHandState = undefined;
    updateRaisedHandsUI();
  }
  if (intentionalClose || meeting.hidden) {
    if (meeting.hidden) joinButton.disabled = false;
    return;
  }
  if (connectionMethodSwitchRequested) {
    scheduleConnectionMethodReconnect();
    return;
  }
  // Without a network every attempt fails at once, so counting those closes
  // used up the whole budget in about a minute; they wait for the network
  // (the "online" listener) with a slow fallback try instead.
  const deviceOnline = navigator.onLine !== false;
  if (deviceOnline) reconnectAttempts++;
  else waitingForNetwork = true;
  // The status banner below says when the reconnect happens.
  setConnection("fair", "Reconnecting", { announce: false });
  const reconnectStep = nextReconnectStep(reconnectAttempts, maxReconnectAttempts, { online: deviceOnline });
  clearTimeout(reconnectTimer);
  if (reconnectStep.waitForNetwork) {
    showStatus("Waiting for network...");
    reconnectTimer = setTimeout(reconnectSocketNow, reconnectStep.delayMs);
    return;
  }
  if (reconnectStep.offline) {
    reconnectTimer = undefined;
    resetMediaConnection();
    setConnection("poor", "Offline", { announce: false });
    showStatus("Offline. Select the connection status to retry.");
    return;
  }
  const delay = reconnectStep.delayMs;
  showStatus(`Reconnecting in ${Math.ceil(delay / 1000)}s...`);
  reconnectTimer = setTimeout(reconnectSocketNow, delay);
}

function reconnectSocketNow() {
  clearTimeout(reconnectTimer);
  reconnectTimer = undefined;
  resetMediaConnection();
  connectSocket(nameInput.value.trim(), passwordInput.value);
}

// Closing a socket whose path silently died fires "close" only after the
// browser's close handshake times out (60 s in Chrome). The reconnect starts
// now instead: the generation bump makes the old socket's late message and
// close events stale.
function abandonSocket(targetSocket) {
  if (!targetSocket) return;
  if (targetSocket !== socket || targetSocket.readyState === WebSocket.CLOSED) {
    targetSocket.close();
    return;
  }
  socketGeneration++;
  targetSocket.close();
  handleSocketLost();
}

// The device's network came back: a reconnect waiting out its backoff or the
// offline fallback runs now instead of up to 30 s later, and an Offline
// reached during a network loss gets one more try. An Offline reached while
// the device stayed online stays final. navigator.connection "change" is not
// used: it fires on every RTT or bandwidth estimate change.
window.addEventListener("online", () => {
  if (meeting.hidden || intentionalClose || connectionMethodSwitchRequested) return;
  const readyState = socket?.readyState;
  if (readyState === WebSocket.OPEN || readyState === WebSocket.CONNECTING) return;
  if (reconnectTimer === undefined && !waitingForNetwork) return;
  reconnectSocketNow();
});

function resetMediaConnection() {
  const preserveVideoSuspension = videoSuspended;
  const preserveAutomaticSuspension = videoSuspendedAutomatically;
  resetSpeakerDetection();
  closeParticipantMenu(false);
  pinnedParticipantIDs = [];
  pinnedBeforeLeave.clear();
  meetingViewState.pinnedParticipantIds = [];
  participants.classList.remove("has-pinned");
  participants.dataset.pinned = "false";
  pinnedMain.replaceChildren();
  pinnedFilmstrip.replaceChildren();
  layoutParking.replaceChildren();
  selfFloatLayer?.replaceChildren();
  for (const timer of participantRemovalTimers.values()) clearTimeout(timer);
  participantRemovalTimers.clear();
  participants.replaceChildren();
  tileFitObserver?.disconnect();
  participantElements.clear();
  handStateVersions.clear();
  remoteTrackMemory?.clear();
  remoteSourceQuality.clear();
  remotePublishStats.clear();
  remoteRoundTrips.clear();
  delayMeter?.reset();
  clearTimeout(publishStatsRetryTimer);
  publishStatsRetryTimer = undefined;
  localPublishStats = null;
  serverDownlink = null;
  viewersOverloadedAt = null;
  listenersOverloadedAt = null;
  participantOrder.splice(0);
  pendingHandState = undefined;
  updateRaisedHandsUI();
  participantPage = 0;
  focusedParticipantID = undefined;
  updateParticipantPagination();
  remoteAudioElements.clear();
  remoteTrackOwners.clear();
  remoteTrackRoles.clear();
  remoteReceiverOwners.clear();
  // Quality streaks from the previous session must not degrade a freshly
  // resumed participant's tile.
  participantQualitySamples.clear();
  // Screen and camera-layer bindings point at the previous peer connection's
  // tracks; the reconnect rebinds them from fresh signaling state.
  remoteScreenTracks.clear();
  remoteCameraLayerTracks.clear();
  // The chat rail survives the reconnect: the server replays history only
  // when it retains it, and the next participant message decides whether
  // the rail is rebuilt from that history or kept with a notice.
  chatRejoinPending = true;
  enableAudio.hidden = true;
  renegotiationQueue?.close(new Error("signaling connection closed"));
  renegotiationQueue = undefined;
  clearTimeout(exhaustedReconnectTimer);
  exhaustedReconnectTimer = undefined;
  peer?.close();
  peer = undefined;
  videoTransceiver = undefined;
  audioTransceiver = undefined;
  clearInterval(statsTimer);
  statsTimer = undefined;
  stopRelayRotation();
  localStream?.getTracks().forEach((track) => track.stop());
  screenStream?.getTracks().forEach((track) => track.stop());
  screenShareAdaptation?.stop();
  screenShareAdaptation = undefined;
  localStream = undefined;
  localAudioStream = undefined;
  localCameraStream = undefined;
  localScreenStream = undefined;
  screenStream = undefined;
  localCameraTrack = undefined;
  localScreenTrack = undefined;
  cameraSender = undefined;
  cameraSenderPeer = undefined;
  cameraSenderNegotiated = false;
  screenSender = undefined;
  screenSenderPeer = undefined;
  cameraTrack = undefined;
  screenShareOwner = undefined;
  setLocalMediaControls();
  if (screenShareRequest) {
    clearTimeout(screenShareRequest.timer);
    screenShareRequest.reject(new Error("signaling connection closed"));
    screenShareRequest = undefined;
  }
  updateScreenShareUI();
  remoteDescriptionSet = false;
  pendingCandidates.splice(0);
  clearTimeout(iceDisconnectRestartTimer);
  iceDisconnectRestartTimer = undefined;
  clearTimeout(iceRestartReplyTimer);
  iceRestartReplyTimer = undefined;
  clearTimeout(directPathWatchdogTimer);
  directPathWatchdogTimer = undefined;
  hidePathFallbackBanner();
  restartRequested = false;
  iceRestartAttempts = 0;
  directDisconnectCounted = false;
  previousStats = undefined;
  // The camera layer is re-sent from this state on the new connection, so it
  // is reset by assignment here: setCameraLayer would send subscriptions over
  // the socket that is being replaced (d).
  cameraLayer = "medium";
  cameraLayerPoorSamples = 0;
  cameraLayerGoodSamples = 0;
  cameraSenderLayers = {};
  cameraSenderLayerState = {};
  // Flowing-track and uplink-loss state belong to the old peer connection.
  flowingRemoteVideoTrackIDs = new Set();
  cameraUplinkSamples.clear();
  criticalSamples = 0;
  recoverySamples = 0;
  pauseSteadyStreak = null;
  // The server measured the old peer connection's download.
  serverDownlink = null;
  viewersOverloadedAt = null;
  listenersOverloadedAt = null;
  videoSuspended = preserveVideoSuspension || Boolean(audioOnly?.checked);
  videoSuspendedAutomatically = preserveAutomaticSuspension && !audioOnly?.checked;
}

async function startWebRTC() {
  const generation = socketGeneration;
  const currentSocket = socket;
  const currentReconnectToken = reconnectToken;
  const debugMode = typeof parseDebugMode === "function" ? parseDebugMode(window.location.search) : 0;
  if ((debugMode === 5 || debugMode === 6) && selectedCameraQuality !== "off") {
    cameraRequested = true;
  }
  if (!currentReconnectToken) {
    showStatus("The meeting session could not be authenticated. Reconnecting...");
    abandonSocket(currentSocket);
    return;
  }
  const credentialsReady = await refreshICEConfig(currentReconnectToken);
  if (generation !== socketGeneration || socket !== currentSocket ||
      currentSocket?.readyState !== WebSocket.OPEN) return;
  if (!credentialsReady) {
    showStatus("Connection settings could not be refreshed. Reconnecting...");
    abandonSocket(currentSocket);
    return;
  }
  clearTimeout(iceDisconnectRestartTimer);
  iceDisconnectRestartTimer = undefined;
  renegotiationQueue?.close(new Error("WebRTC connection replaced"));
  const effectiveMethod = effectiveConnectionMethod();
  const selectedICEServers = filteredICEServers(effectiveMethod);
  const selectedICEPolicy = icePolicyForMethod(effectiveMethod);
  if (effectiveMethod.startsWith("turn-") && connectionMethod === "auto" &&
      autoTurnFailoverStrikes < autoTurnFailoverStrikesLimit) {
    // The memory shortcut (not the strike-based failover) picked the relay.
    const relayLabel = connectionMethodOptions.get(effectiveMethod)?.label || "a relay";
    showToast(`Connecting via ${relayLabel} — direct UDP failed recently.`, "warning");
  }
  if (window.SlowMeetConnectionMethods.requiresConfiguredICEServers(effectiveMethod) &&
      selectedICEServers.length === 0) {
    showStatus("The selected connection method is unavailable. Choose another method and retry.");
    setConnection("poor", "Method unavailable", { announce: false });
    intentionalClose = true;
    currentSocket.close();
    return;
  }
  const currentPeer = new RTCPeerConnection(meetingPeerConfiguration(selectedICEServers, selectedICEPolicy));
  restartRequested = false;
  iceRestartAttempts = 0;
  directDisconnectCounted = false;
  // Frame counts belong to the connection that reported them: a new
  // connection counts from zero and must not be measured against the old one.
  videoCodecFramesEncoded.clear();
  relayRotation?.reset();
  appliedConnectionMethod = effectiveMethod;
  peerFirstConnectedAtMs = null;
  pathRTTHold = null;
  clearTimeout(methodSwitchTimer);
  methodSwitchTimer = undefined;
  resetPlainRelayProbe();
  peer = currentPeer;
  armDirectPathWatchdog(currentPeer, currentSocket, generation);
  renegotiationChain = Promise.resolve();
  renegotiationQueue = createRenegotiationQueue({
    isCurrent: () => isCurrentWebRTC(generation, currentPeer, currentSocket),
    isStable: () => currentPeer.signalingState === "stable",
    offerTimeoutMs: 15000,
    onTimeout: () => {
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
      showStatus("Media negotiation timed out. Reconnecting...");
      abandonSocket(currentSocket);
    },
    sendOffer: () => enqueuePeerNegotiation(async () => {
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) {
        throw new Error("stale WebRTC connection");
      }
      if (currentPeer.signalingState !== "stable") return false;
      const offer = applyLocalSDPChoices(await currentPeer.createOffer());
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) {
        throw new Error("stale WebRTC connection");
      }
      await currentPeer.setLocalDescription(offer);
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) {
        throw new Error("stale WebRTC connection");
      }
      const previousRemoteDescriptionSet = remoteDescriptionSet;
      remoteDescriptionSet = false;
      try {
        currentSocket.send(JSON.stringify({ version: 1, type: "offer", sdp: offer.sdp }));
      } catch (error) {
        if (currentPeer.signalingState === "have-local-offer") {
          await currentPeer.setLocalDescription({ type: "rollback" }).catch(() => {});
        }
        remoteDescriptionSet = previousRemoteDescriptionSet;
        await flushPendingCandidates(currentPeer);
        throw error;
      }
      return true;
    })
  });
  currentPeer.oniceconnectionstatechange = () => {
    recordConnectionStateTransition("ice", currentPeer.iceConnectionState);
    updatePeerConnectionUI(currentPeer, currentSocket, generation);
  };
  currentPeer.onconnectionstatechange = () => {
    recordConnectionStateTransition("connection", currentPeer.connectionState);
    updatePeerConnectionUI(currentPeer, currentSocket, generation);
  };
  // Keep the audio transceiver reference: a microphone enabled after a failed
  // join-time capture must adopt it (the join loop only attaches tracks that
  // existed at join time).
  audioTransceiver = currentPeer.addTransceiver("audio", { direction: "recvonly" });
  videoTransceiver = currentPeer.addTransceiver("video", {
    direction: receiveVideoEnabled ? "sendrecv" : "sendonly"
  });
  currentPeer.ontrack = (event) => bindRemoteTrack(event);
  currentPeer.onicecandidate = ({ candidate }) => {
    if (candidate && isCurrentWebRTC(generation, currentPeer, currentSocket)) currentSocket.send(JSON.stringify({
      version: 1, type: "candidate", candidate: candidate.candidate,
      sdp_mid: candidate.sdpMid, sdp_mline_index: candidate.sdpMLineIndex
    }));
  };
  try {
    const setupStream = new MediaStream();
    mic.disabled = true;
    camera.disabled = true;
    const abortIfStale = () => {
      if (isCurrentWebRTC(generation, currentPeer, currentSocket)) return false;
      setupStream.getTracks().forEach((track) => track.stop());
      currentPeer.close();
      return true;
    };
    try {
      joinCaptureMusicMode = musicModeEffective();
      const audioStream = await getUserMediaWithDeviceFallback(
        "audio",
        selectedDeviceIDs.audio,
        audioCaptureConstraints(selectedDeviceIDs.audio),
        audioCaptureConstraints()
      );
      audioStream.getAudioTracks().forEach((track) => {
        // Capture disappears during peer reset, so the rendered mic control
        // is not a reliable source of the user's pre-drop microphone intent.
        track.enabled = microphoneRequested;
        setupStream.addTrack(track);
        watchLocalMicrophoneEnded(track);
      });
      if (abortIfStale()) return;
    } catch (error) {
      showStatus(microphoneUnavailableMessage(error), microphoneStatusOptions);
    }
    if (abortIfStale()) return;
    localStream = setupStream;
    localAudioStream = setupStream.getAudioTracks().length ? setupStream : undefined;
    localCameraStream = undefined;
    localCameraTrack = undefined;
    localScreenStream = undefined;
    localScreenTrack = undefined;
    cameraTrack = undefined;
    cameraSender = undefined;
    cameraSenderPeer = undefined;
    cameraSenderNegotiated = false;
    screenSender = undefined;
    setLocalMediaControls();
    if (localStream.getAudioTracks().length) attachLocalMicrophoneAnalyzer();
    const local = participantElements.get(localParticipantID);
    if (local) {
      local.cameraVideo.srcObject = null;
      local.video.srcObject = null;
      local.video.autoplay = true;
      local.video.muted = true;
    }
    if (settingsPreview) {
      setSettingsPreviewStream(localStream);
      settingsPreview.hidden = !localStream.getVideoTracks().length;
    }
    await refreshDeviceSelectors();
    mountDebugParticipants();
    setLocalVideoMirror(true);
    sendMediaState();
    if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
    for (const track of localStream.getAudioTracks()) currentPeer.addTrack(track, localStream);
    await setVideoSending(!videoSuspended, videoSuspendedAutomatically);
    if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
    await applyProfile(profile.value, currentPeer, localStream);
    if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
    const restoreCamera = cameraRequested ||
      (audioOnly?.checked && cameraBeforeAudioOnly && selectedCameraQuality !== "off");
    if (restoreCamera) {
      try {
        await enableCameraOnce({ negotiate: false, markRequested: !audioOnly?.checked });
      } catch (firstError) {
        if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
        // One retry: a capture that fails right after a drop is often the
        // device still settling, and losing the user's camera intent over a
        // transient error is worse than a short delay.
        try {
          await new Promise((resolve) => setTimeout(resolve, 250));
          if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
          await enableCameraOnce({ negotiate: false, markRequested: !audioOnly?.checked });
        } catch (error) {
          if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
          if (audioOnly?.checked) cameraBeforeAudioOnly = false;
          else cameraRequested = false;
          meetingViewState.cameraEnabled = false;
          setLocalMediaControls();
          sendMediaState();
          showStatus(mediaAccessMessage("video", error));
        }
      }
    }
    if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
    startRelayRotation();
    clearInterval(statsTimer);
    previousStats = undefined;
    statsTimer = setInterval(updateDiagnostics, 1000);
    await renegotiateLocalMedia();
    if (cameraSender && cameraSenderPeer === currentPeer) cameraSenderNegotiated = true;
    // Music mode toggled while the join capture was open: the switch found no
    // microphone to re-capture, so the capture still has the old constraints.
    if (isCurrentWebRTC(generation, currentPeer, currentSocket) &&
        localStream?.getAudioTracks().length && musicModeEffective() !== joinCaptureMusicMode) {
      queueAudioCapture(() => replaceLocalDevice("audio", selectedDeviceIDs.audio));
    }
  } catch (error) {
    showStatus(`Media unavailable: ${error.message}`);
    // A failed media setup leaves a live signaling socket with no peer
    // connection and no retry; closing it hands control to the reconnect
    // state machine, which re-enters the meeting with the token.
    if (isCurrentWebRTC(generation, currentPeer, currentSocket) && currentSocket?.readyState === WebSocket.OPEN) {
      abandonSocket(currentSocket);
    }
  }
}

// The popover and settings stat rows are static markup, so each pair and its
// row containers are looked up once instead of on every stats sync.
const popoverStatRefCache = new Map();

function popoverStatRefs(sourceID, targetID) {
  if (!popoverStatRefCache.has(sourceID)) {
    const source = document.querySelector(`#${sourceID}`);
    const target = document.querySelector(`#${targetID}`);
    popoverStatRefCache.set(sourceID, {
      source,
      sourceRow: source?.closest("div"),
      target,
      targetRow: target?.closest("div")
    });
  }
  return popoverStatRefCache.get(sourceID);
}

const popoverStatMap = {
  "stat-rtt": "popover-stat-rtt",
  "stat-jitter": "popover-stat-jitter",
  "stat-loss": "popover-stat-loss",
  "stat-send-resolution": "popover-stat-send-resolution",
  "stat-receive-resolution": "popover-stat-receive-resolution"
};
const popoverStatEntries = Object.entries(popoverStatMap);

// A popover stat's enclosing row is fixed in the markup, so the closest()
// lookup runs once per element instead of on every stats tick.
const popoverStatRowCache = new WeakMap();

function popoverStatRowFor(element) {
  if (popoverStatRowCache.has(element)) return popoverStatRowCache.get(element);
  const row = element.closest("[data-popover-stat]");
  if (row) popoverStatRowCache.set(element, row);
  return row;
}

function syncConnectionPopoverStats() {
  if (!connectionPopover || connectionPopover.hidden) return;
  let available = false;
  popoverStatEntries.forEach(([sourceID, targetID]) => {
    const {source, sourceRow, target, targetRow} = popoverStatRefs(sourceID, targetID);
    const visible = Boolean(source && target && sourceRow && !sourceRow.hidden);
    if (target) setTextIfChanged(target, source?.textContent || "");
    if (targetRow && targetRow.hidden !== !visible) targetRow.hidden = !visible;
    available ||= visible;
  });

  const renderMetric = (key, value) => {
    const target = metricElement(`popover-stat-${key}`);
    const row = target ? popoverStatRowFor(target) : null;
    const visible = value !== null && value !== undefined && value !== "";
    if (target && visible) setTextIfChanged(target, value);
    if (row && row.hidden !== !visible) row.hidden = !visible;
    available ||= visible;
  };
  renderMetric("path", connectionMetrics.icePath);
  renderMetric("ice", connectionMetrics.iceState && connectionMetrics.iceState !== "new"
    ? connectionMetrics.iceState : null);
  renderMetric("video", connectionMetrics.incomingVideoKbps == null && connectionMetrics.outgoingVideoKbps == null
    ? null : `${kilobytes(connectionMetrics.incomingVideoKbps, "-")} / ${kilobytes(connectionMetrics.outgoingVideoKbps, "-")} kB/s`);
  renderMetric("audio", connectionMetrics.incomingAudioKbps == null && connectionMetrics.outgoingAudioKbps == null
    ? null : `${kilobytes(connectionMetrics.incomingAudioKbps, "-")} / ${kilobytes(connectionMetrics.outgoingAudioKbps, "-")} kB/s`);
  renderMetric("available", connectionMetrics.availableOutgoingKbps == null
    ? null : `${kilobytes(connectionMetrics.availableOutgoingKbps, "-")} kB/s`);
  if (connectionPopoverEmpty) connectionPopoverEmpty.hidden = available;
}

function updateConnectionPopover(level, label) {
  if (!connectionPopover) return;
  if (connectionPopoverTitle) setTextIfChanged(connectionPopoverTitle, label);
  // Call audio follows the media connection, not the local mic: a listen-only
  // participant still hears everyone, and an Offline one hears no one.
  const audioText = isPeerConnectionConnected(peer) ? "Audio is connected."
    : label === "Reconnecting" ? "Audio is reconnecting."
    : label === "Connecting" ? "Audio is connecting."
    : "Audio is disconnected.";
  const micTrack = localStream?.getAudioTracks()[0];
  const micText = !micTrack || micTrack.readyState === "ended" ? "Your microphone is not shared."
    : micTrack.enabled ? "Your microphone is on." : "Your microphone is off.";
  const videoText = receiveVideoEnabled ? "Incoming video is on for this device." : "Incoming video is off for this device.";
  if (connectionPopoverCopy) {
    const failureText = label === "Offline" ? `${connectionMethodFailureMessage()} ` : "";
    // A phone skips the audio, microphone and incoming video sentence so the
    // popover stays small; only the reason a call is offline is kept.
    const copy = isPhoneScreen() ? failureText.trim() : `${failureText}${audioText} ${micText} ${videoText}`;
    setTextIfChanged(connectionPopoverCopy, copy);
    if (connectionPopoverCopy.hidden !== !copy) connectionPopoverCopy.hidden = !copy;
  }
  const levelValue = level || "connecting";
  if (connectionPopover.dataset.level !== levelValue) connectionPopover.dataset.level = levelValue;
  syncConnectionPopoverStats();
}

function setConnectionPopoverOpen(open, trigger = null, restoreFocus = true) {
  if (!connectionPopover) return;
  if (open) {
    if (meetingViewState.openPanel !== "none" || meeting.classList.contains("sidebar-open") || (chatRail && !chatRail.hidden)) {
      closeOpenPanel(false);
    }
    connectionPopoverFocusTrigger = trigger || document.activeElement || connection;
    connectionPopover.hidden = false;
    connectionPopover.setAttribute("aria-hidden", "false");
    connection.setAttribute("aria-expanded", "true");
    updateConnectionPopover(lastConnectionLevel || "connecting", connectionMetrics.status || "Connecting");
    setTimeout(() => {
      connectionPopover.classList.add("is-open");
      closeConnectionPopover?.focus();
    }, 0);
    return;
  }
  const focusTarget = connectionPopoverFocusTrigger;
  connectionPopoverFocusTrigger = undefined;
  connectionPopover.classList.remove("is-open");
  connectionPopover.hidden = true;
  connectionPopover.setAttribute("aria-hidden", "true");
  connection.setAttribute("aria-expanded", "false");
  if (restoreFocus) restoreFocusTo(focusTarget, connection);
}

function updateConnectionSummary(level, label) {
  setTextIfChanged(connectionSummaryTitle, label);
  if (connectionPreference) {
    updateConnectionMethodSummary();
  }
  updateConnectionPopover(level, label);
  if (!meetingAlert) return;
  const shouldAlert = level === "fair" || level === "poor";
  if (meetingAlert.hidden !== !shouldAlert) meetingAlert.hidden = !shouldAlert;
  const alertLevel = level || "connecting";
  if (meetingAlert.dataset.level !== alertLevel) meetingAlert.dataset.level = alertLevel;
  const alertText = shouldAlert ? connectionAlertText(level, label) : "";
  if (shouldAlert) setTextIfChanged(meetingAlert, alertText);
  // Only the measured-quality warning is a passing notice. Reconnecting,
  // Offline and Method unavailable stay up: media is down and the text says
  // what to do about it. Matched by exclusion, since two callers pass the
  // chip's text, which is a round-trip time once media is measured.
  const standingAlert = label === "Reconnecting" || label === "Offline" || label === "Method unavailable";
  connectionNotice?.sync(standingAlert ? "" : alertText);
}

function connectionAlertText(level, label) {
  return label === "Offline"
    ? "Media disconnected. Select the connection status to retry."
    : label === "Method unavailable"
    ? "Media disconnected. Choose another connection method in Settings."
    : label === "Reconnecting"
    ? "Reconnecting media…"
    : videoSuspendedAutomatically && !audioOnly?.checked
    ? "Your camera was paused to keep audio connected."
    : level === "poor"
      ? "Connection unstable. Video may be reduced to keep audio connected."
      : "Connection unstable. Audio is prioritized.";
}

// #connection-message is the one live announcement of connection changes:
// the chip label and #meeting-alert are not live regions. It is written only
// when the announced text changes, and a caller that shows its own status
// message for the same change passes { announce: false } so it is not
// announced twice.
let lastAnnouncedConnection = "";
function connectionAnnouncement(level, label) {
  return label === "Reconnecting" || label === "Unstable connection" ? connectionAlertText(level, label) : label;
}

function setConnection(level, label, options = {}) {
  const normalizedLevel = level || "connecting";
  const normalizedLabel = label || "Connecting";
  connection.className = `network-chip connection ${normalizedLevel}`;
  connectionSummary?.setAttribute("data-level", normalizedLevel);
  connection.setAttribute("aria-label", `Connection status: ${normalizedLabel}`);
  if (networkLabel) networkLabel.textContent = normalizedLabel;
  const announcement = connectionAnnouncement(normalizedLevel, normalizedLabel);
  const announcementKey = `${normalizedLevel}|${announcement}`;
  if (connectionMessage && announcementKey !== lastAnnouncedConnection) {
    lastAnnouncedConnection = announcementKey;
    // Cleared rather than kept, so the next change is announced even when its
    // text matches the last one spoken.
    setTextIfChanged(connectionMessage, options.announce === false ? "" : announcement);
  }
  updateConnectionSummary(normalizedLevel, normalizedLabel);
  lastConnectionLevel = normalizedLevel;
  connectionMetrics.status = normalizedLabel;
  updateConnectionMetrics({ ice: peer?.iceConnectionState });
  connectionLevelSamples = {};
}

function isPeerConnectionConnected(targetPeer) {
  return targetPeer?.connectionState === "connected" &&
    (targetPeer.iceConnectionState === "connected" || targetPeer.iceConnectionState === "completed");
}

function connectionMethodFailureMessage() {
  const label = connectionMethodOptions.get(connectionMethod)?.label || "selected";
  return `The ${label} connection failed. Retry or choose another method in Settings.`;
}

// The peer whose connected-side UI (tile connection state, quality reset,
// "Connected" chip) is already applied. A rotation's ICE restart answer
// reaches the connected branch on a peer that never left "connected"; those
// side effects must not run again, or every remote quality badge is blanked
// and a measured fair or poor chip is overwritten each restart.
let connectedUIPeer = null;

function updatePeerConnectionUI(targetPeer, targetSocket, generation) {
  if (!isCurrentWebRTC(generation, targetPeer, targetSocket) || targetPeer.connectionState === "closed") return;
  if (isPeerConnectionConnected(targetPeer)) {
    const connectedUIChanged = connectedUIPeer !== targetPeer;
    connectedUIPeer = targetPeer;
    clearTimeout(directPathWatchdogTimer);
    directPathWatchdogTimer = undefined;
    hidePathFallbackBanner();
    // A "connected" transition is not proof the path recovered (see
    // directPathStableResetSeconds): the failover latch and the remembered
    // direct-UDP failure clear only after a sustained live direct pair,
    // sampled by the stats loop. A no-TURN deployment stays safe because
    // the handoff only diverts when TURN/TCP is actually enabled.
    if (peerFirstConnectedAtMs === null) peerFirstConnectedAtMs = Date.now();
    directDisconnectCounted = false;
    clearTimeout(iceDisconnectRestartTimer);
    iceDisconnectRestartTimer = undefined;
    clearTimeout(exhaustedReconnectTimer);
    exhaustedReconnectTimer = undefined;
    restartRequested = false;
    iceRestartAttempts = 0;
    reconnectAttempts = 0;
    waitingForNetwork = false;
    if (connectedUIChanged) {
      setConnection("good", "Connected");
      setParticipantConnectionState("connected");
    }
    status.textContent = "Connected";
    statusRouter?.clear("recovery");
    return;
  }

  if (targetPeer.connectionState === "failed" || targetPeer.iceConnectionState === "failed") {
    connectedUIPeer = null;
    clearTimeout(iceDisconnectRestartTimer);
    iceDisconnectRestartTimer = undefined;
    noteDirectLedDisconnectEpisode(targetPeer, targetSocket, generation);
    setConnection("poor", iceRestartAttempts >= maxIceRestartAttempts ? "Offline" : "Reconnecting",
      { announce: iceRestartAttempts < maxIceRestartAttempts });
    setParticipantConnectionState("disconnected");
    status.textContent = iceRestartAttempts >= maxIceRestartAttempts
      ? connectionMethodFailureMessage()
      : "Restarting media...";
    if (iceRestartAttempts >= maxIceRestartAttempts) {
      showStatus(connectionMethodFailureMessage(), { kind: "recovery" });
      scheduleExhaustedMediaReconnect(targetPeer, targetSocket, generation);
    }
    requestIceRestart(targetPeer, targetSocket, generation);
    return;
  }

  if (targetPeer.connectionState === "disconnected" || targetPeer.iceConnectionState === "disconnected") {
    connectedUIPeer = null;
    const restartsExhausted = !restartRequested && iceRestartAttempts >= maxIceRestartAttempts;
    setConnection("fair", "Reconnecting", { announce: !restartsExhausted });
    setParticipantConnectionState("disconnected");
    status.textContent = restartRequested ? "Restarting media..." : "Reconnecting media...";
    if (restartsExhausted) {
      setConnection("poor", "Offline", { announce: false });
      showStatus(connectionMethodFailureMessage(), { kind: "recovery" });
      scheduleExhaustedMediaReconnect(targetPeer, targetSocket, generation);
      return;
    }
    noteDirectLedDisconnectEpisode(targetPeer, targetSocket, generation);
    scheduleIceRestartRetry(targetPeer, targetSocket, generation);
    return;
  }

  connectedUIPeer = null;
  setConnection("", "Connecting");
  status.textContent = restartRequested ? "Restarting media..." : "Connecting media...";
}

// Counts one direct-led disconnect episode toward the TURN/TCP handoff.
// The restart-driven counting in requestIceRestart alone cannot fill the
// latch on paths that cut direct UDP: Chrome briefly self-recovers every
// doomed pair (a fresh flow gets the path's small packet allowance again),
// and that recovery cancels the pending ICE-restart timer before it can
// fire — so the session would cycle "Reconnecting" forever. A relay-led
// blip does not count (transient by nature; sustained direct stability
// still clears the latch via noteStableDirectPath). Once the latch fills,
// hand this connection to the reconnect state machine directly — its next
// peer is built as TURN/TCP (see effectiveConnectionMethod), and the close
// stays cancellable if ICE recovers during the grace window.
function noteDirectLedDisconnectEpisode(targetPeer, targetSocket, generation) {
  if (directDisconnectCounted) return;
  directDisconnectCounted = true;
  if (connectionMethod !== "auto") return;
  const measuredPath = connectionMetrics.icePath;
  // An unmeasured path counts as direct-led: a relay pair is visible to the
  // stats loop within a second of a blip that lasts several seconds.
  if (measuredPath && !measuredPath.startsWith("Direct/")) return;
  autoTurnFailoverStrikes += 1;
  if (peerFirstConnectedAtMs !== null && Date.now() - peerFirstConnectedAtMs <= earlyDirectDeathWindowMs &&
      autoRelayFallbackMethod()) {
    // Connected, then cut within seconds: the policed-UDP signature. Waiting
    // for a second episode only costs the user another reconnect cycle.
    autoTurnFailoverStrikes = Math.max(autoTurnFailoverStrikes, autoTurnFailoverStrikesLimit);
  }
  if (autoTurnFailoverStrikes < autoTurnFailoverStrikesLimit) return;
  handOffAutomaticToRelay(targetPeer, targetSocket, generation);
}

// "Automatic" gives up on direct UDP for this session: remember the failure
// and move the live peer onto the relay fallback in place. When no in-place
// switch is possible, the reconnect state machine rebuilds the peer on the
// relay instead (see effectiveConnectionMethod); that close stays cancellable
// if ICE recovers during the grace window. Returns false when the peer is
// already on the fallback, so the caller's ordinary recovery must run.
function handOffAutomaticToRelay(targetPeer, targetSocket, generation) {
  recordDirectUdpFailure();
  if (effectiveConnectionMethod() === appliedConnectionMethod) return false;
  if (isCurrentWebRTC(generation, targetPeer, targetSocket) && switchConnectionMethodInPlace()) {
    status.textContent = "Switching to relay...";
    return true;
  }
  // The exhausted reconnect below owns this hold, not a restart deadline.
  restartRequested = true;
  clearTimeout(iceRestartReplyTimer);
  iceRestartReplyTimer = undefined;
  status.textContent = "Reconnecting media...";
  scheduleExhaustedMediaReconnect(targetPeer, targetSocket, generation);
  return true;
}

function icePolicyForMethod(methodID) {
  if (methodID.startsWith("turn-")) return "relay";
  return methodID === "direct" ? "all" : iceTransportPolicy;
}

// The meeting peer's configuration, for its constructor and for every later
// setConfiguration. The first offer has an audio and a video section; with the
// default "balanced" policy the browser gathers a second set of candidates for
// the video section, opening a second connection to every TURN server, and
// drops it when the SFU's answer bundles the two. "max-bundle" gathers once.
// setConfiguration refuses a policy other than the one the peer was created
// with, and an omitted one counts as "balanced", so no call may leave it out.
function meetingPeerConfiguration(servers, transportPolicy) {
  return { iceServers: servers, iceTransportPolicy: transportPolicy, bundlePolicy: "max-bundle" };
}

// Applies the effective connection method to the live peer without rejoining:
// the signaling socket, room seat, tracks and senders all stay. Plain and
// rotating variants of one transport share a peer configuration, so that
// change only starts or stops rotation; any other change swaps the ICE
// servers/policy and asks the server for an ICE restart, which makes the
// browser gather on the new configuration. Returns false when the switch
// cannot be done in place and the caller must fall back to a rejoin.
function switchConnectionMethodInPlace() {
  const targetPeer = peer;
  const targetSocket = socket;
  const generation = socketGeneration;
  if (!targetPeer || targetPeer.connectionState === "closed" ||
      targetSocket?.readyState !== WebSocket.OPEN || typeof targetPeer.setConfiguration !== "function") {
    return false;
  }
  const nextMethod = effectiveConnectionMethod();
  if (nextMethod === appliedConnectionMethod) return true;
  const methods = window.SlowMeetConnectionMethods;
  if (!methods.sharesPeerConfiguration(appliedConnectionMethod, nextMethod)) {
    const servers = filteredICEServers(nextMethod);
    if (methods.requiresConfiguredICEServers(nextMethod) && servers.length === 0) return false;
    try {
      targetPeer.setConfiguration(meetingPeerConfiguration(servers, icePolicyForMethod(nextMethod)));
      targetSocket.send(JSON.stringify({ version: 1, type: "ice_restart", reason: "switch" }));
      rotationNarrowedPeer = null;
    } catch (_) {
      return false;
    }
    // Hold off recovery restarts and rotation until the switch offer lands;
    // this restart is planned, so it does not count as a recovery attempt.
    // The switch has its own deadline (methodSwitchTimer), so an earlier
    // recovery restart's reply deadline must not release this hold.
    restartRequested = true;
    clearTimeout(iceRestartReplyTimer);
    iceRestartReplyTimer = undefined;
    clearTimeout(iceDisconnectRestartTimer);
    iceDisconnectRestartTimer = undefined;
    clearTimeout(exhaustedReconnectTimer);
    exhaustedReconnectTimer = undefined;
    methodSwitchSettled = false;
    clearTimeout(methodSwitchTimer);
    methodSwitchTimer = setTimeout(() => {
      methodSwitchTimer = undefined;
      if (!isCurrentWebRTC(generation, targetPeer, targetSocket)) return;
      if (methodSwitchSettled && isPeerConnectionConnected(targetPeer)) return;
      connectionMethodSwitchRequested = true;
      showStatus("Switching connection method. Reconnecting…");
      abandonSocket(targetSocket);
    }, methodSwitchFallbackMs);
  }
  appliedConnectionMethod = nextMethod;
  relayRotation?.reset();
  resetPlainRelayProbe();
  hidePathFallbackBanner();
  clearTimeout(directPathWatchdogTimer);
  directPathWatchdogTimer = undefined;
  return true;
}

function startRelayRotation() {
  clearInterval(relayRotationTimer);
  relayRotation?.reset();
  relayRotationTimer = relayRotation ? setInterval(checkRelayRotation, 1000) : undefined;
}

function stopRelayRotation() {
  clearInterval(relayRotationTimer);
  relayRotationTimer = undefined;
  relayRotation?.reset();
  resetPlainRelayProbe();
  setRelayRotationActive(false);
}

function setRelayRotationActive(active) {
  if (relayRotationActive === active) return;
  relayRotationActive = active;
  updateConnectionActivePath();
}

// Rotation applies to the rotating connection methods. "Automatic" that ended
// up on a TCP/TLS relay by ICE's own choice (no handoff yet) rotates too when
// the server enables the matching rotating method.
function relayRotationWanted(relayProtocol) {
  const methods = window.SlowMeetConnectionMethods;
  if (methods.isRotatingMethod(appliedConnectionMethod)) return true;
  if (appliedConnectionMethod !== "auto") return false;
  const rotatingMethod = methods.rotatingMethodForProtocol(relayProtocol);
  return rotatingMethod !== null && connectionMethodOptions.get(rotatingMethod)?.enabled === true;
}

function plainRelayVerdictKey(relayProtocol) {
  return `meeting.plainRelayProbe.${relayProtocol}`;
}

function resetPlainRelayProbe() {
  plainRelayProbeRun?.cancel();
  plainRelayProbeRun = null;
  plainRelaySuspended = false;
  plainRelaySuspendedProtocol = null;
  plainRelayProbeChecked = false;
  relayConnectedSinceMs = null;
  plainRelayGuard?.reset();
  hideRotationSuggestBanner();
}

function applyPlainRelayVerdict(relayProtocol, verdict, nowMs) {
  if (verdict !== "pass" && verdict !== "fail") return;
  writeStoredValue(plainRelayVerdictKey(relayProtocol), plainRelayProbe.encodeVerdict(verdict, nowMs));
  if (verdict === "pass" && connectionMethod === "auto") {
    plainRelayGuard.reset();
    plainRelaySuspended = true;
  }
}

// Only "Automatic" second-guesses rotation; an explicit rotating choice always
// rotates. Called once per rotation check with the live relay protocol,
// whether rotation is wanted, and the selected pair's round-trip time.
function managePlainRelayProbe(relayProtocol, wanted, rttMs, nowMs, targetPeer) {
  if (!plainRelayProbe || !wanted || connectionMethod !== "auto") {
    relayConnectedSinceMs = null;
    return;
  }
  if (plainRelaySuspended) {
    if (plainRelayGuard.observe(rttMs)) {
      // The plain relay started degrading after all: rotate now and remember.
      plainRelaySuspended = false;
      plainRelayGuard.reset();
      writeStoredValue(plainRelayVerdictKey(relayProtocol), plainRelayProbe.encodeVerdict("fail", nowMs));
      relayRotation.expedite(nowMs);
    }
    return;
  }
  if (relayConnectedSinceMs === null) relayConnectedSinceMs = nowMs;
  if (plainRelayProbeChecked || plainRelayProbeRun || document.hidden ||
      nowMs - relayConnectedSinceMs < plainRelayProbe.probe.startDelayMs) {
    return;
  }
  plainRelayProbeChecked = true;
  const remembered = plainRelayProbe.freshVerdict(readStoredValue(plainRelayVerdictKey(relayProtocol)), nowMs);
  if (remembered === "fail") return;
  if (remembered === "pass") {
    plainRelayGuard.reset();
    plainRelaySuspended = true;
    return;
  }
  if (!plainRelayProbe.hasHeadroom(connectionMetrics)) {
    // The probe would compete with the call for a thin link. Rotation simply
    // continuing is the safe outcome, so look again on a later tick.
    plainRelayProbeChecked = false;
    return;
  }
  startPlainRelayProbe(relayProtocol, targetPeer);
}

// Echoes a steady low-rate stream between two throwaway peers through the
// plain relay (no rotation) and hands the samples to plain-relay-probe.js.
// The verdict only applies while forPeer is still the meeting's peer.
function startPlainRelayProbe(relayProtocol, forPeer) {
  const servers = filteredICEServers(`turn-${relayProtocol}`);
  if (servers.length === 0) return;
  const settings = plainRelayProbe.probe;
  const configuration = { iceServers: servers, iceTransportPolicy: "relay" };
  const sender = new RTCPeerConnection(configuration);
  const echo = new RTCPeerConnection(configuration);
  const samples = [];
  const awaitingEcho = new Map();
  let sendTimer;
  let verdictTimer;
  let finished = false;
  const finish = (verdict) => {
    if (finished) return;
    finished = true;
    clearInterval(sendTimer);
    clearTimeout(verdictTimer);
    clearTimeout(setupTimer);
    sender.close();
    echo.close();
    if (plainRelayProbeRun === run) plainRelayProbeRun = null;
    if (verdict && peer === forPeer) applyPlainRelayVerdict(relayProtocol, verdict, Date.now());
  };
  const run = { cancel: () => finish(null) };
  plainRelayProbeRun = run;
  const setupTimer = setTimeout(() => finish(null), 15000);
  sender.onicecandidate = (event) => { if (event.candidate) echo.addIceCandidate(event.candidate).catch(() => {}); };
  echo.onicecandidate = (event) => { if (event.candidate) sender.addIceCandidate(event.candidate).catch(() => {}); };
  const channel = sender.createDataChannel("plain-relay-probe", { ordered: false, maxRetransmits: 0 });
  channel.binaryType = "arraybuffer";
  echo.ondatachannel = (event) => {
    event.channel.binaryType = "arraybuffer";
    event.channel.onmessage = (message) => {
      try {
        event.channel.send(message.data.slice(0, 4));
      } catch (_) {
        // A closing probe channel only loses echoes, which the verdict counts.
      }
    };
  };
  channel.onmessage = (message) => {
    const sequence = new Uint32Array(message.data.slice(0, 4))[0];
    const sample = awaitingEcho.get(sequence);
    if (!sample) return;
    awaitingEcho.delete(sequence);
    sample.echoMs = performance.now() - sample.sentAt;
  };
  channel.onopen = () => {
    clearTimeout(setupTimer);
    const startedAt = performance.now();
    let sequence = 0;
    sendTimer = setInterval(() => {
      const now = performance.now();
      if (now - startedAt >= settings.durationMs) {
        clearInterval(sendTimer);
        // Late echoes get a short grace period; anything slower is a loss.
        verdictTimer = setTimeout(() => finish(plainRelayProbe.evaluateProbe(samples)), 1500);
        return;
      }
      const packet = new ArrayBuffer(settings.packetBytes);
      new Uint32Array(packet, 0, 1)[0] = sequence;
      const sample = { sentAtMs: now - startedAt, echoMs: null, sentAt: now };
      try {
        channel.send(packet);
      } catch (_) {
        return;
      }
      samples.push(sample);
      awaitingEcho.set(sequence, sample);
      sequence += 1;
    }, settings.packetIntervalMs);
  };
  (async () => {
    await sender.setLocalDescription(await sender.createOffer());
    await echo.setRemoteDescription(sender.localDescription);
    await echo.setLocalDescription(await echo.createAnswer());
    await sender.setRemoteDescription(echo.localDescription);
  })().catch(() => finish(null));
}

// A rotation gathers on every configured TURN URL of the method, but it only
// needs a fresh connection to the server that already carries the call: with
// two TURN/TLS URLs every rotation was two TLS handshakes and two allocations
// for one used pair. Before a rotation the peer's server list is reduced to
// the selected relay's URL; a recovery restart puts the full list back first,
// and so does the rotation after one that did not land (see relay-rotation.js),
// so a server that stopped working can still be replaced by another one.
let rotationNarrowedPeer = null;

function narrowRotationServers(targetPeer, relayServerURL) {
  if (rotationNarrowedPeer === targetPeer || typeof targetPeer.setConfiguration !== "function") return;
  const servers = window.SlowMeetConnectionMethods.narrowICEServersToURL(
    filteredICEServers(appliedConnectionMethod), relayServerURL);
  if (!servers) return;
  try {
    targetPeer.setConfiguration(meetingPeerConfiguration(servers, icePolicyForMethod(appliedConnectionMethod)));
    rotationNarrowedPeer = targetPeer;
  } catch (_) {
    // The full list keeps working; narrowing is only a saving.
  }
}

function restoreRotationServers(targetPeer) {
  if (rotationNarrowedPeer !== targetPeer) return;
  rotationNarrowedPeer = null;
  try {
    targetPeer.setConfiguration(meetingPeerConfiguration(
      filteredICEServers(appliedConnectionMethod), icePolicyForMethod(appliedConnectionMethod)));
  } catch (_) {
    // The restart still runs on the narrowed list.
  }
}

// Once per second: while rotation is in effect and the selected pair is a
// TURN/TCP or TURN/TLS relay, ask the server for an ICE restart every
// rotation interval. Unlike requestIceRestart this is not recovery: it
// neither counts toward maxIceRestartAttempts nor changes the visible
// connection status.
async function checkRelayRotation() {
  if (!relayRotation || relayRotationCheckRunning) return;
  const targetPeer = peer;
  const targetSocket = socket;
  const generation = socketGeneration;
  if (!targetPeer || !targetSocket) return;
  relayRotationCheckRunning = true;
  try {
    const connected = isPeerConnectionConnected(targetPeer);
    let relayProtocol = null;
    let relayServerURL = null;
    let relayCandidateId = null;
    let rttMs = null;
    if (connected) {
      const shared = lastDiagnosticsStats;
      const sharedMaxAgeMs = document.hidden ? hiddenSharedStatsMaxAgeMs : sharedStatsMaxAgeMs;
      const report = shared && shared.peer === targetPeer && Date.now() - shared.atMs < sharedMaxAgeMs
        ? shared.report
        : await targetPeer.getStats();
      if (!isCurrentWebRTC(generation, targetPeer, targetSocket)) return;
      // One pass over the report; the result is a shared scratch object, so
      // copy its fields out before the next call.
      const relayInfo = window.SlowMeetRelayRotation.selectedRelayInfo(report, shared && report === shared.report ? shared.entries : undefined);
      relayProtocol = relayInfo.protocol;
      relayServerURL = relayInfo.url;
      relayCandidateId = relayInfo.candidateId;
      rttMs = selectedCandidatePairRTT(report);
    }
    const nowMs = Date.now();
    manageRotationSuggestion(relayProtocol, rttMs);
    if (!connected && plainRelaySuspended &&
        (targetPeer.iceConnectionState === "disconnected" || targetPeer.iceConnectionState === "failed")) {
      // Rotation was suspended because the plain relay looked healthy, and
      // the flow then died outright instead of slowing down. The guard only
      // sees round-trip times on a live pair, so without this the recovery
      // restart would come back still suspended and die the same way.
      plainRelaySuspended = false;
      plainRelayGuard.reset();
      if (plainRelaySuspendedProtocol) {
        writeStoredValue(plainRelayVerdictKey(plainRelaySuspendedProtocol),
          plainRelayProbe.encodeVerdict("fail", nowMs));
      }
    }
    const wanted = relayProtocol !== null && relayRotationWanted(relayProtocol);
    managePlainRelayProbe(relayProtocol, wanted, rttMs, nowMs, targetPeer);
    if (plainRelaySuspended) plainRelaySuspendedProtocol = relayProtocol;
    const rotatable = wanted && !plainRelaySuspended;
    if (connected) setRelayRotationActive(rotatable);
    const busy = restartRequested || targetSocket.readyState !== WebSocket.OPEN;
    if (!relayRotation.observe({ rotatable, connected, busy, nowMs, relayCandidateId })) return;
    if (relayRotation.gatherWide()) {
      // The last rotation did not land: the server it was narrowed to may
      // not take a new connection, so this one may use any of them.
      restoreRotationServers(targetPeer);
    } else {
      narrowRotationServers(targetPeer, relayServerURL);
    }
    targetSocket.send(JSON.stringify({ version: 1, type: "ice_restart", reason: "rotate" }));
    relayRotation.rotationSent(nowMs);
  } catch (_) {
    // Rotation is an optimization: a stats or send failure must not disturb
    // the call; the next tick tries again.
  } finally {
    relayRotationCheckRunning = false;
  }
}

function requestIceRestart(targetPeer, targetSocket, generation) {
  if (restartRequested || iceRestartAttempts >= maxIceRestartAttempts ||
      !isCurrentWebRTC(generation, targetPeer, targetSocket) || targetSocket.readyState !== WebSocket.OPEN) {
    return false;
  }
  if (connectionMethod === "auto") {
    // Strikes accrue per direct-led disconnect episode (see
    // noteDirectLedDisconnectEpisode), not per restart — a doomed episode
    // may recover before its restart timer fires, and the latch must fill
    // either way.
    if (autoTurnFailoverStrikes >= autoTurnFailoverStrikesLimit &&
        handOffAutomaticToRelay(targetPeer, targetSocket, generation)) {
      // Another ice_restart would just reset the agent into the same dying
      // direct path, so the peer moves to the relay fallback instead (see
      // effectiveConnectionMethod). Once it is on the fallback, relay
      // trouble gets ordinary ICE-restart recovery below.
      return true;
    }
  }
  try {
    restoreRotationServers(targetPeer);
    targetSocket.send(JSON.stringify({ version: 1, type: "ice_restart" }));
    restartRequested = true;
    iceRestartAttempts += 1;
    status.textContent = "Restarting media...";
    armIceRestartReplyDeadline(targetPeer, targetSocket, generation);
    return true;
  } catch (_) {
    return false;
  }
}

// One timer per sent ice_restart (the manual Retry sends through
// requestIceRestart too). No message at all since the request means the
// signaling path is dead, so the socket is abandoned and the token resume
// takes over. Messages but no restart offer means the socket is alive and
// the server dropped the request: restartRequested clears and the peer's
// current state is re-applied, which retries the restart (failed) or
// schedules it (disconnected, via scheduleIceRestartRetry), so the attempts
// can still reach the exhausted reconnect.
function armIceRestartReplyDeadline(targetPeer, targetSocket, generation) {
  const requestedAtMs = Date.now();
  clearTimeout(iceRestartReplyTimer);
  iceRestartReplyTimer = setTimeout(() => {
    iceRestartReplyTimer = undefined;
    if (!restartRequested || !isCurrentWebRTC(generation, targetPeer, targetSocket)) return;
    if (lastSignalingMessageAtMs < requestedAtMs) {
      abandonSocket(targetSocket);
      return;
    }
    restartRequested = false;
    updatePeerConnectionUI(targetPeer, targetSocket, generation);
  }, iceRestartReplyTimeoutMs);
}

function recordDirectUdpFailure() {
  writeStoredValue(directUdpFailureStorageKey, String(Date.now()));
}

function clearDirectUdpFailure() {
  try {
    localStorage.removeItem(directUdpFailureStorageKey);
  } catch (_) {
    // Storage is optional; a blocked storage policy must not break the call.
  }
}

// The stats loop calls this once per second while a live non-relay pair
// exists on a connected peer. Sustained direct health proves the path
// recovered, so only then are the failover latch and the remembered
// direct-UDP failure cleared; a momentary connect on a flapping path
// resets the counter instead of washing the latch.
function noteStableDirectPath() {
  directPathStableSamples += 1;
  if (directPathStableSamples < directPathStableResetSeconds) return;
  directPathStableSamples = 0;
  autoTurnFailoverStrikes = 0;
  clearDirectUdpFailure();
}

function hasFreshDirectUdpFailure() {
  const timestamp = window.SlowMeetPathMemory.parseStoredTimestamp(
    readStoredValue(directUdpFailureStorageKey)
  );
  return window.SlowMeetPathMemory.isFreshFailure(timestamp, Date.now(), directPathMemoryTtlMs);
}

// The relay "Automatic" falls back to when direct UDP is unusable: the first
// method the server enables of rotating TCP, rotating TLS, TCP, TLS. Null
// when the deployment offers no TCP/TLS relay.
function autoRelayFallbackMethod() {
  return window.SlowMeetConnectionMethods.autoRelayFallback(
    (methodID) => connectionMethodOptions.get(methodID)?.enabled === true);
}

function showPathFallbackBanner() {
  if (pathFallbackBanner) pathFallbackBanner.hidden = false;
}

function hidePathFallbackBanner() {
  if (pathFallbackBanner) pathFallbackBanner.hidden = true;
}

function hideRotationSuggestBanner() {
  if (rotationSuggestBanner) rotationSuggestBanner.hidden = true;
  rotationSuggestGuard?.reset();
}

// Called once per rotation check. On an explicitly chosen plain TURN/TCP or
// TURN/TLS method, a round-trip time that keeps exceeding the stall threshold
// is the long-lived-TCP degradation relay rotation exists for (see
// relay-rotation.js). The choice is the user's, so this only offers the
// rotating variant of the same transport, which switches in place.
function manageRotationSuggestion(relayProtocol, rttMs) {
  if (!rotationSuggestGuard || !rotationSuggestBanner || rotationSuggestDismissed) return;
  const rotatingMethod = connectionMethod === appliedConnectionMethod
    ? window.SlowMeetConnectionMethods.rotatingVariant(appliedConnectionMethod)
    : null;
  if (!rotatingMethod || relayProtocol === null || connectionMethodOptions.get(rotatingMethod)?.enabled !== true) {
    // Not on a plain TCP/TLS relay right now; samples from another path or
    // from before a disconnect must not add up to a suggestion.
    rotationSuggestGuard.reset();
    return;
  }
  if (!rotationSuggestBanner.hidden || !rotationSuggestGuard.observe(rttMs)) return;
  rotationSuggestGuard.reset();
  rotationSuggestBanner.hidden = false;
}

// Arms the "direct is slow" watchdog for direct-led connections. It only
// prompts: ICE keeps running, and the banner offers the relay method the
// server has enabled instead of silently burning restart cycles first.
function armDirectPathWatchdog(targetPeer, targetSocket, generation) {
  clearTimeout(directPathWatchdogTimer);
  directPathWatchdogTimer = undefined;
  if (effectiveConnectionMethod().startsWith("turn-") || !autoRelayFallbackMethod()) return;
  directPathWatchdogTimer = setTimeout(() => {
    directPathWatchdogTimer = undefined;
    if (!isCurrentWebRTC(generation, targetPeer, targetSocket) || isPeerConnectionConnected(targetPeer)) return;
    showPathFallbackBanner();
  }, directPathPromptDelayMs);
}

// "Automatic" is direct-first: direct candidates win while the network allows
// them, and once the session has burned enough restarts on direct-led cycles
// the reconnect below rebuilds the peer as TURN/TCP instead. An explicit
// method choice always wins over this fallback.
function effectiveConnectionMethod() {
  if (connectionMethod === "auto") {
    // Guard on enablement: stale strikes must never divert a deployment
    // that has no TURN/TCP configured — that stranded calls offline at
    // the "Method unavailable" dead end instead of retrying direct.
    const relayFallback = autoRelayFallbackMethod();
    if (autoTurnFailoverStrikes >= autoTurnFailoverStrikesLimit && relayFallback) {
      return relayFallback;
    }
    // The same browser recorded a direct-UDP failure within the TTL and the
    // server still enables TURN/TCP: skip the doomed direct attempt. A live
    // direct pair clears the memory, so this only shortcuts joins on
    // networks that keep killing direct UDP.
    if (relayFallback && hasFreshDirectUdpFailure()) {
      return relayFallback;
    }
  }
  return connectionMethod;
}

// Relay candidates show up in the local SDP once gathered; their presence
// means a working fallback pair may exist that ICE can nominate without a
// restart, so the restart timer uses the longer grace window.
function iceRestartDelayMs(targetPeer) {
  // On a relay-only method every pair is already a relay pair: there is no
  // other pair to wait for, and relay rotation is idle while disconnected.
  if (appliedConnectionMethod.startsWith("turn-")) return iceRestartRetryDelayMs;
  const sdp = targetPeer?.currentLocalDescription?.sdp ?? targetPeer?.localDescription?.sdp ?? "";
  return /typ relay/.test(sdp) ? iceRestartRelayGraceDelayMs : iceRestartRetryDelayMs;
}

function scheduleIceRestartRetry(targetPeer, targetSocket, generation) {
  if (restartRequested || iceRestartAttempts >= maxIceRestartAttempts || iceDisconnectRestartTimer !== undefined) return;
  iceDisconnectRestartTimer = setTimeout(() => {
    iceDisconnectRestartTimer = undefined;
    if (!isCurrentWebRTC(generation, targetPeer, targetSocket) || isPeerConnectionConnected(targetPeer)) return;
    if (requestIceRestart(targetPeer, targetSocket, generation)) return;
    if (iceRestartAttempts >= maxIceRestartAttempts) {
      setConnection("poor", "Offline", { announce: false });
      showStatus("Media connection failed. Retry to reconnect.", { kind: "recovery" });
    }
  }, iceRestartDelayMs(targetPeer));
}

// One delayed full reconnect after ICE restarts are exhausted: closing the
// socket hands control to the ordinary reconnect state machine, whose token
// resume re-enters the meeting without the room renegotiating (grace window).
function scheduleExhaustedMediaReconnect(targetPeer, targetSocket, generation) {
  if (exhaustedReconnectTimer !== undefined) return;
  exhaustedReconnectTimer = setTimeout(() => {
    exhaustedReconnectTimer = undefined;
    if (!isCurrentWebRTC(generation, targetPeer, targetSocket)) return;
    if (isPeerConnectionConnected(targetPeer)) return;
    abandonSocket(targetSocket);
  }, exhaustedReconnectDelayMs);
}

function hasNewRemoteICECredentials(previousDescription, nextSDP) {
  const previousUfrag = previousDescription?.sdp.match(/^a=ice-ufrag:(.+)$/m)?.[1];
  const nextUfrag = nextSDP.match(/^a=ice-ufrag:(.+)$/m)?.[1];
  return Boolean(previousUfrag && nextUfrag && previousUfrag !== nextUfrag);
}

function setMeasuredConnection(level, label) {
  // A disconnected peer's stats freeze at their last values: a stale RTT must
  // not replace "Reconnecting" or "Offline" with any measured level.
  if (!isPeerConnectionConnected(peer)) return;
  // One sample a second: a short burst must last qualityWarningSamples
  // samples before the chip turns yellow or red (stabilizeConnectionLevel).
  const next = stabilizeConnectionLevel(lastConnectionLevel, level, connectionLevelSamples);
  connectionLevelSamples = next;
  if (next.level === lastConnectionLevel) {
    if (level === lastConnectionLevel) updateConnectionSummary(level, connectionMetrics.status || label);
    return;
  }
  setConnection(next.level, next.level === "good" ? "Connected" : "Unstable connection");
}

// Each stat's enclosing row is fixed in the markup, so the closest("div")
// lookup runs once per element instead of on every stats tick.
const statRowCache = new WeakMap();

function statRowFor(element) {
  if (!statRowCache.has(element)) statRowCache.set(element, element.closest("div"));
  return statRowCache.get(element);
}

function setStatValue(element, value) {
  if (!element) return;
  const available = value !== null && value !== undefined && value !== "";
  const row = statRowFor(element);
  if (row && row.hidden !== !available) row.hidden = !available;
  if (available) setTextIfChanged(element, value);
}

// The settings panel's metric rows are queried once and cached: the
// one-second diagnostics loop was making a dozen querySelector calls per tick
// for elements that never change identity.
const metricElementCache = new Map();

function metricElement(id) {
  if (!metricElementCache.has(id)) {
    metricElementCache.set(id, document.querySelector(`#${id}`));
  }
  return metricElementCache.get(id);
}

// Skips identical text writes so a steady one-second stats tick does not
// re-dirty the DOM for labels that did not change.
// Rates are measured in kilobits per second and shown in kilobytes per
// second: divided by 8, with one decimal under 10 so small audio rates do not
// all read the same. missing is shown when there is no sample.
function kilobytes(kbps, missing) {
  if (kbps == null || !Number.isFinite(Number(kbps))) return missing;
  const value = Number(kbps) / 8;
  return String(Number(value.toFixed(value < 10 ? 1 : 0)));
}

// The English a node shows. In another page language (web/js/i18n.js) the
// page holds a translation; compare and parse its English source instead, so
// a translated label is not rewritten in English on every update only to be
// translated again, and logic keyed on English labels keeps working.
function pageText(node) {
  if (!node) return "";
  return window.SlowMeetI18n?.sourceOf?.(node) ?? node.textContent;
}

function pageTextIs(node, text) {
  return Boolean(node) && pageText(node) === text;
}

function pageAttributeIs(element, name, text) {
  const shown = element.getAttribute(name);
  return shown === text || (window.SlowMeetI18n?.attributeSourceOf?.(element, name) ?? shown) === text;
}

function setTextIfChanged(node, text) {
  if (node && !pageTextIs(node, text)) node.textContent = text;
}

// displayRttMs, when given, is the round-trip time to show in place of
// values.rttMs (the stats loop's held value, see holdPathRTT).
function updateConnectionMetrics(values, displayRttMs) {
  // Only the changed fields are built; every field here reads its own old
  // value (or `values`) before the single assign, so the result matches a
  // full copy of connectionMetrics with these fields overwritten.
  const next = {
    iceState: values.ice || connectionMetrics.iceState,
    // Only a stats sample (which carries its own timestamp) marks the
    // connection as sampled; status-only updates keep the previous value.
    lastSampleAt: values.timestamp || connectionMetrics.lastSampleAt,
    rttMs: displayRttMs !== undefined ? displayRttMs
      : values.rttMs === undefined ? connectionMetrics.rttMs : values.rttMs,
    jitterMs: values.jitterMs === undefined ? connectionMetrics.jitterMs : values.jitterMs,
    packetLossPct: values.packetLoss === undefined ? connectionMetrics.packetLossPct : values.packetLoss,
    availableOutgoingKbps: values.availableOutgoingKbps === undefined
      ? connectionMetrics.availableOutgoingKbps : values.availableOutgoingKbps,
    icePath: values.icePath === undefined ? connectionMetrics.icePath : values.icePath,
    incomingVideoKbps: values.inboundKbps === undefined ? connectionMetrics.incomingVideoKbps : values.inboundKbps,
    outgoingVideoKbps: values.outboundKbps === undefined ? connectionMetrics.outgoingVideoKbps : values.outboundKbps,
    incomingAudioKbps: values.inboundAudioKbps === undefined
      ? connectionMetrics.incomingAudioKbps : values.inboundAudioKbps,
    outgoingAudioKbps: values.outboundAudioKbps === undefined
      ? connectionMetrics.outgoingAudioKbps : values.outboundAudioKbps,
    incomingVideoState: values.inboundKbps == null ? "No sample" : "Receiving",
    outgoingVideoState: values.outboundKbps == null ? (cameraRequested ? "No sample" : "Not active") : "Sending",
    audioState: values.inboundAudioKbps == null && values.outboundAudioKbps == null ? "No sample" : "Connected"
  };
  Object.assign(connectionMetrics, next);
  updateConnectionActivePath();
  const text = (id, value) => {
    const node = metricElement(id);
    if (!node) return;
    const rendered = String(value);
    if (!pageTextIs(node, rendered)) node.textContent = rendered;
  };
  text("metric-status", connectionMetrics.status);
  text("metric-ice-state", [connectionMetrics.iceState, connectionMetrics.icePath]
    .filter(Boolean).join(" · ") || "No sample");
  text("metric-rtt", formatRTT(connectionMetrics.rttMs) || "No sample");
  text("metric-jitter-loss", connectionMetrics.jitterMs == null && connectionMetrics.packetLossPct == null
    ? "No sample"
    : `${connectionMetrics.jitterMs == null ? "Unavailable" : `${connectionMetrics.jitterMs} ms`} / ` +
      `${connectionMetrics.packetLossPct == null ? "Unavailable" : `${connectionMetrics.packetLossPct}%`}`);
  text("metric-video-bitrate", connectionMetrics.incomingVideoKbps == null && connectionMetrics.outgoingVideoKbps == null
    ? "No sample" : `${kilobytes(connectionMetrics.incomingVideoKbps, "Unavailable")} / ${kilobytes(connectionMetrics.outgoingVideoKbps, "Unavailable")} kB/s`);
  text("metric-audio-bitrate", connectionMetrics.incomingAudioKbps == null && connectionMetrics.outgoingAudioKbps == null
    ? "No sample" : `${kilobytes(connectionMetrics.incomingAudioKbps, "Unavailable")} / ${kilobytes(connectionMetrics.outgoingAudioKbps, "Unavailable")} kB/s`);
  text("metric-camera-format", connectionMetrics.incomingCameraResolution
    ? `${connectionMetrics.incomingCameraResolution} / ${connectionMetrics.incomingCameraFps ?? "Unavailable"} FPS` : "Not active");
  text("metric-screen-format", connectionMetrics.incomingScreenResolution
    ? `${connectionMetrics.incomingScreenResolution} / ${connectionMetrics.incomingScreenFps ?? "Unavailable"} FPS` : "Not active");
  // The incoming camera and screen rows show only while that video arrives;
  // "Not active" told nothing. The row is touched only when that flips.
  const showMetricRow = (id, shown) => {
    const row = metricElement(id)?.parentElement;
    if (row && row.hidden === shown) row.hidden = !shown;
  };
  showMetricRow("metric-camera-format", Boolean(connectionMetrics.incomingCameraResolution));
  showMetricRow("metric-screen-format", Boolean(connectionMetrics.incomingScreenResolution));
  text("metric-reconnects", connectionMetrics.reconnects);
  text("connection-metrics-status", connectionMetrics.lastSampleAt ? "Live" : "No sample");
  const chipLabel = lastConnectionLevel === "good" && connectionMetrics.rttMs != null
    ? formatRTT(connectionMetrics.rttMs) : connectionMetrics.status;
  if (networkLabel && !pageTextIs(networkLabel, chipLabel)) networkLabel.textContent = chipLabel;
  const connectionDescription = lastConnectionLevel === "good" && connectionMetrics.rttMs != null
    ? `Connection status: ${connectionMetrics.status}, path round-trip time ${formatRTT(connectionMetrics.rttMs)}`
    : `Connection status: ${connectionMetrics.status}`;
  if (connection && !pageAttributeIs(connection, "aria-label", connectionDescription)) {
    connection.setAttribute("aria-label", connectionDescription);
  }
  syncConnectionPopoverStats();
}

let diagnosticsUpdateRunning = false;
const hiddenDiagnosticsEveryTicks = 3;
let hiddenDiagnosticsTicks = 0;

async function updateDiagnostics() {
  // The interval can fire again while an update is still awaiting stats or
  // applying a profile; overlapping runs would double-send network_state.
  if (diagnosticsUpdateRunning) return;
  // A backgrounded meeting still publishes its camera and microphone, so
  // adaptation (stepping video down, pausing it to protect audio) has to keep
  // running; it samples every third tick there to keep the cost low. Relay
  // rotation reuses the same report (see hiddenSharedStatsMaxAgeMs).
  if (document.hidden) {
    hiddenDiagnosticsTicks += 1;
    if (hiddenDiagnosticsTicks % hiddenDiagnosticsEveryTicks !== 0) return;
  } else {
    hiddenDiagnosticsTicks = 0;
  }
  diagnosticsUpdateRunning = true;
  try {
    await runDiagnosticsUpdate();
  } finally {
    diagnosticsUpdateRunning = false;
  }
}

// The sender's own saturated uplink is invisible to the classifier's
// inbound-only loss inputs: the camera's packets are dropped before they
// ever reach an inbound counter. Sample the camera sender's cumulative
// outbound packet counters instead and delta them per tick — the same
// reset-safe windowing the inbound counters use (a counter reset or a
// replaced sender re-baselines without fabricating loss). Simulcast caveat:
// per-layer encodings each report their own loss; SlowMeet sends a single
// camera encoding by default, so the camera sender's video outbound entry
// is the uplink signal.
// The microphone uplink's jitter as the SFU reports it (remote-inbound-rtp
// paired with the audio outbound-rtp), in ms, or null without a recent
// report. Read from the peer's full stats report the diagnostics tick already
// has; a report older than cameraUplinkReportMaxAgeMs (a muted or silent
// microphone sends nothing to report on) is no longer evidence.
function audioUplinkJitterFromReport(report) {
  if (!report || typeof report.forEach !== "function") return null;
  let outbound;
  const remoteInbounds = [];
  report.forEach((stat) => {
    if (stat.type === "outbound-rtp" && (stat.kind === "audio" || stat.mediaType === "audio")) outbound = stat;
    if (stat.type === "remote-inbound-rtp") remoteInbounds.push(stat);
  });
  if (!outbound) return null;
  // The match depends on the final outbound stat, so it is resolved after the
  // single collection pass; the last matching entry still wins.
  let remoteInbound;
  for (const stat of remoteInbounds) {
    if (stat.localId === outbound.id || (stat.ssrc != null && stat.ssrc === outbound.ssrc)) {
      remoteInbound = stat;
    }
  }
  if (!Number.isFinite(remoteInbound?.jitter)) return null;
  if (Number.isFinite(outbound.timestamp) && Number.isFinite(remoteInbound.timestamp) &&
      outbound.timestamp - remoteInbound.timestamp > cameraUplinkReportMaxAgeMs) {
    return null;
  }
  return remoteInbound.jitter * 1000;
}

async function sampleCameraUplinkLoss() {
  if (!cameraSender || typeof cameraSender.getStats !== "function") {
    cameraUplinkJitterMs = null;
    return null;
  }
  // The sender can be replaced while getStats is pending (a camera restart,
  // a new peer generation): its result then belongs to the old sender and must
  // not seed the new one's baseline.
  const sender = cameraSender;
  let report;
  try {
    report = await sender.getStats();
  } catch (_) {
    return null;
  }
  if (sender !== cameraSender) return null;
  let outbound;
  report.forEach((stat) => {
    if (stat.type === "outbound-rtp" && (stat.kind === "video" || stat.mediaType === "video") &&
        Number.isFinite(stat.timestamp)) {
      outbound = stat;
    }
  });
  if (!outbound) return null;
  // Loss is not an outbound-rtp field: the receiver (the SFU) reports it in
  // RTCP receiver reports, which the browser exposes on the remote-inbound-rtp
  // entry paired with this outbound stream.
  let remoteInbound;
  report.forEach((stat) => {
    if (stat.type === "remote-inbound-rtp" &&
        (stat.localId === outbound.id || (stat.ssrc != null && stat.ssrc === outbound.ssrc))) {
      remoteInbound = stat;
    }
  });
  const sent = Number.isFinite(outbound.packetsSent) ? outbound.packetsSent : null;
  const lost = Number.isFinite(remoteInbound?.packetsLost) ? remoteInbound.packetsLost : null;
  const reportedAt = Number.isFinite(remoteInbound?.timestamp) ? remoteInbound.timestamp : null;
  const previous = cameraUplinkSamples.get(outbound.id);
  if (previous && reportedAt != null && reportedAt === previous.reportedAt) {
    // No receiver report arrived since the last tick. Keep the last result
    // briefly so a tick between two reports does not read as a clean uplink,
    // but never let a stale value outlive the reports themselves.
    return outbound.timestamp - previous.seenAt <= cameraUplinkReportMaxAgeMs ? previous.lossPct : null;
  }
  let lossPct = null;
  if (previous && previous.sent != null && previous.lost != null && sent != null && lost != null) {
    const sentDelta = sent - previous.sent;
    const lostDelta = lost - previous.lost;
    // A sender that paused (or counters that reset) provides no signal; the
    // next sample re-baselines instead of fabricating loss.
    if (sentDelta > 0 && lostDelta >= 0) lossPct = packetLossPercentFromDeltas(lostDelta, sentDelta);
  }
  cameraUplinkSamples.set(outbound.id, { sent, lost, reportedAt, seenAt: outbound.timestamp, lossPct });
  cameraUplinkJitterMs = Number.isFinite(remoteInbound?.jitter) ? remoteInbound.jitter * 1000 : null;
  return lossPct;
}

// Lookup tables for runDiagnosticsUpdate, hoisted so the 1 Hz pass does not
// allocate them every tick. diagnosticsUpdateRunning serializes the passes, so
// they are only used by one tick at a time. flowingVideoTrackIDs (kept as
// flowingRemoteVideoTrackIDs) and packetCounters (kept as previousStats) are
// read after the tick ends, so they alternate between two buffers and the
// pick never writes the one still referenced.
const diagnosticsCodecById = new Map();
const diagnosticsCandidatesById = new Map();
const diagnosticsVideoReceiversByTrackID = new Map();
const diagnosticsTrackStatsOwners = new Map();
const diagnosticsParticipantStats = new Map();
const diagnosticsCameraFramesDecodedByParticipant = new Map();
const diagnosticsStreamLossSamples = [];
// Inbound video stat ids seen in this tick's report; videoPlayoutSamples keeps
// only these so a receiver that left the report drops its jitter baseline (e).
const diagnosticsVideoPlayoutIDs = new Set();
const diagnosticsFlowingTrackBuffers = [new Set(), new Set()];
const diagnosticsPacketCounterBuffers = [new Map(), new Map()];

function largerFrameStat(current, stat) {
  return !current || stat.frameWidth * stat.frameHeight > current.frameWidth * current.frameHeight ? stat : current;
}

function pickScratchBuffer(buffers, inUse) {
  const buffer = buffers[0] === inUse ? buffers[1] : buffers[0];
  buffer.clear();
  return buffer;
}

async function runDiagnosticsUpdate() {
  const currentPeer = peer;
  if (!currentPeer) return;
  const report = await currentPeer.getStats().catch(() => undefined);
  if (!report || peer !== currentPeer) return;
  lastDiagnosticsStats = { report, peer: currentPeer, atMs: Date.now() };
  const uplinkLossPct = await sampleCameraUplinkLoss();
  // The uplink sample awaits getStats; a reconnect may have replaced the peer
  // meanwhile, and this tick must not write the old connection's numbers (b).
  if (peer !== currentPeer) return;
  // Chrome builds a fresh object for every stat on each walk of an RTCStatsReport,
  // so the report is walked once and the passes below reuse its entries.
  const reportStats = [...report.values()];
  if (lastDiagnosticsStats && lastDiagnosticsStats.report === report) lastDiagnosticsStats.entries = reportStats;
  audioUplinkJitterMs = audioUplinkJitterFromReport(reportStats);
  const values = {
    rttMs: null,
    jitterMs: null,
    packetLoss: null,
    outboundKbps: null,
    inboundKbps: null,
    outboundAudioKbps: null,
    inboundAudioKbps: null,
    sentFps: null,
    receivedFps: null,
    framesDropped: null,
    sendResolution: null,
    receiveResolution: null,
    cameraResolution: null,
    cameraFps: null,
    screenResolution: null,
    screenFps: null,
    codec: null,
    ice: currentPeer.iceConnectionState,
    iceCandidateType: null,
    iceTransport: null,
    icePath: null,
    availableOutgoingKbps: null,
    cameraPacketLossPct: null,
    cameraDroppedFramesPct: null,
    connection: currentPeer.connectionState
  };
  values.timestamp = Date.now();
  let sentBytes = 0;
  // The camera's and the screen share's share of sentBytes, and the frame
  // each sends (the largest active camera layer), for the People panel.
  let sentCameraBytes = 0;
  let sentScreenBytes = 0;
  let cameraSendFrame = null;
  let screenSendFrame = null;
  // The largest frame of each kind of incoming video that is showing this
  // tick. A stopped stream's stat keeps its last frame size, so it would
  // otherwise show long after the video went away.
  let receiveFrameStat = null;
  let cameraReceiveFrameStat = null;
  let screenReceiveFrameStat = null;
  // A static screen share sends almost no packets while it stays on screen,
  // so it counts while the share is active and its track is live instead.
  const remoteScreenTrack = screenShareOwner && screenShareOwner !== localParticipantID
    ? remoteScreenTracks.get(screenShareOwner)?.track
    : null;
  const activeRemoteScreenTrackID = remoteScreenTrack?.readyState === "live" ? remoteScreenTrack.id : null;
  const screenSenderMid = screenSender
    ? currentPeer.getTransceivers?.().find((transceiver) => transceiver.sender === screenSender)?.mid ?? null
    : null;
  // Frames this participant's video encoders have produced, summed over its
  // outgoing video streams; null when a stream is there but does not report
  // the count. Bytes do not say whether video is being sent: resends leave
  // with the camera off too (measured: 70 to 294 kbps of video-stream
  // bytes, 0 frames, while the server asked for them without limit).
  let encodedVideoFrames = 0;
  // The camera alone, for skippedFrameWatch; the largest simulcast layer counts.
  let cameraEncodedFrames = null;
  let cameraSourceFrames = null;
  let receivedBytes = 0;
  let sentAudioBytes = 0;
  let receivedAudioBytes = 0;
  let framesDropped = 0;
  let hasFrameDropStats = false;
  let totalLost = 0;
  let totalReceived = 0;
  let cameraLostSincePreviousSample = 0;
  let cameraReceivedSincePreviousSample = 0;
  // Cumulative camera framesDropped / framesDecoded per remote sender, so the
  // layer's drop rate can leave out senders on a bad uplink
  // (cameraDropPctForLayer). A fresh map each sample: it is kept in previousStats.
  const cameraFrameCountsByParticipant = new Map();
  let timestamp = 0;
  let hasInboundVideo = false;
  const flowingVideoTrackIDs = pickScratchBuffer(diagnosticsFlowingTrackBuffers, flowingRemoteVideoTrackIDs);
  const cameraFramesDecodedByParticipant = diagnosticsCameraFramesDecodedByParticipant;
  cameraFramesDecodedByParticipant.clear();
  const codecById = diagnosticsCodecById;
  codecById.clear();
  const candidatesById = diagnosticsCandidatesById;
  candidatesById.clear();
  const videoReceiversByTrackID = diagnosticsVideoReceiversByTrackID;
  videoReceiversByTrackID.clear();
  try {
    for (const receiver of currentPeer.getReceivers()) {
      if (receiver.track?.kind === "video" && receiver.track.id) {
        videoReceiversByTrackID.set(receiver.track.id, receiver);
      }
    }
  } catch (_) {
    // Keep diagnostics available on implementations without receiver enumeration.
  }
  const trackStatsOwners = diagnosticsTrackStatsOwners;
  trackStatsOwners.clear();
  const participantStats = diagnosticsParticipantStats;
  participantStats.clear();
  const packetCounters = pickScratchBuffer(diagnosticsPacketCounterBuffers, previousStats?.packetCounters);
  // Reuses the previous tick's Map in place: nothing reads the old entries
  // after this tick writes to it, and previousStats is replaced at the end.
  const videoPlayoutSamples = previousStats?.videoPlayoutSamples ?? new Map();
  const liveVideoPlayoutIDs = diagnosticsVideoPlayoutIDs;
  liveVideoPlayoutIDs.clear();
  let lostPacketsSincePreviousSample = 0;
  let receivedPacketsSincePreviousSample = 0;
  // Per-stream window measurements for the own-link loss estimate; the
  // pooled totals stay as the fallback when no stream is measurable.
  const streamLossSamples = diagnosticsStreamLossSamples;
  streamLossSamples.length = 0;
  const recordPacketCounters = (stat, lostPackets, receivedPackets) => {
    const previous = previousStats?.packetCounters?.get(stat.id);
    const current = { lost: lostPackets, received: receivedPackets };
    const deltas = packetCounterDeltas(previous, current);
    if (stat.id) packetCounters.set(stat.id, current);
    if (deltas) {
      lostPacketsSincePreviousSample += deltas.lost;
      receivedPacketsSincePreviousSample += deltas.received;
      streamLossSamples.push({
        lossPct: packetLossPercentFromDeltas(deltas.lost, deltas.received),
        receivedDelta: deltas.received,
        jitterMs: stat.jitter != null ? Math.round(stat.jitter * 1000) : null,
        participantID: participantForInboundStat(stat, trackStatsOwners),
        kind: stat.kind,
        // The track's media role (camera, screen): the camera layer is judged
        // on the camera streams alone (cameraStreamsLossPct).
        role: remoteTrackRoles.get(stat.trackIdentifier) || null
      });
    }
    return deltas;
  };
  const recordParticipantPacketDeltas = (participantID, deltas) => {
    if (!participantID || !deltas) return;
    const stats = participantStats.get(participantID) || {
      hasData: false, lostPackets: 0, receivedPackets: 0
    };
    stats.hasData = true;
    stats.lostPackets += deltas.lost;
    stats.receivedPackets += deltas.received;
    participantStats.set(participantID, stats);
  };
  const selectedPair = selectedCandidatePair(report, reportStats);
  // Kept in previousStats by pair id: whether this round trip is a new
  // answer or one already counted (selectedCandidatePairRTTSample).
  const rttSample = selectedCandidatePairRTTSample(report, previousStats?.rttSample, reportStats);
  values.rttMs = rttSample.rttMs;
  const answerWaitMs = answerWait.tick({
    id: selectedPair?.id, requests: selectedPair?.requestsSent, responses: selectedPair?.responsesReceived
  }, performance.now());
  values.availableOutgoingKbps = Number.isFinite(selectedPair?.availableOutgoingBitrate)
    ? Math.round(selectedPair.availableOutgoingBitrate / 1000)
    : null;
  for (const stat of reportStats) {
    if (stat.type === "codec" && stat.id && stat.mimeType) {
      codecById.set(stat.id, stat.mimeType);
    }
    if ((stat.type === "local-candidate" || stat.type === "remote-candidate") && stat.id) {
      candidatesById.set(stat.id, stat);
    }
    if (stat.type === "track" && stat.id) {
      const owner = remoteTrackOwners.get(stat.trackIdentifier) ||
        remoteReceiverOwners.get(stat.receiverId);
      if (owner) trackStatsOwners.set(stat.id, owner);
    }
  }
  const measuringDelay = Boolean(delayMeter) && peopleListVisible();
  // Waits measured before the panel closed say nothing about now.
  if (!measuringDelay) delayMeter?.reset();
  const delayNow = Date.now();
  for (const stat of reportStats) {
    timestamp = Math.max(timestamp, stat.timestamp || 0);
    if (stat.type === "outbound-rtp" && stat.kind === "video") {
      sentBytes += stat.bytesSent || 0;
      const fromScreen = isScreenOutboundStat(stat, report, screenSenderMid);
      if (fromScreen) sentScreenBytes += stat.bytesSent || 0;
      else {
        sentCameraBytes += stat.bytesSent || 0;
        if (stat.framesEncoded > 0) cameraEncodedFrames = Math.max(cameraEncodedFrames ?? 0, stat.framesEncoded);
      }
      if (stat.active !== false && stat.frameWidth > 0 && stat.frameHeight > 0) {
        const frame = { width: stat.frameWidth, height: stat.frameHeight, fps: stat.framesPerSecond ?? null };
        if (fromScreen) {
          if (!screenSendFrame || frame.width > screenSendFrame.width) screenSendFrame = frame;
        } else if (!cameraSendFrame || frame.width > cameraSendFrame.width) {
          cameraSendFrame = frame;
        }
      }
      if (encodedVideoFrames !== null) {
        encodedVideoFrames = Number.isFinite(stat.framesEncoded) ? encodedVideoFrames + stat.framesEncoded : null;
      }
      values.sentFps = stat.framesPerSecond ?? null;
      if (stat.framesDropped != null) {
        hasFrameDropStats = true;
        framesDropped += stat.framesDropped;
      }
      values.codec = resolveCodecName(codecById, stat.codecId) || values.codec;
      noteOutboundVideoStat(codecById.get(stat.codecId), stat.qualityLimitationReason, stat.id, stat.framesEncoded,
        stat.rid, stat.scalabilityMode);
    }
    if (stat.type === "media-source" && stat.kind === "video" && stat.trackIdentifier === cameraSender?.track?.id) {
      cameraSourceFrames = stat.frames ?? null;
    }
    if (stat.type === "outbound-rtp" && stat.kind === "audio") {
      sentAudioBytes += stat.bytesSent || 0;
    }
    if (stat.type === "inbound-rtp" && stat.kind === "video") {
      const jitterBufferSample = sampleMinimumJitterBufferTarget(videoPlayoutSamples.get(stat.id), stat);
      if (stat.id) {
        videoPlayoutSamples.set(stat.id, jitterBufferSample.state);
        liveVideoPlayoutIDs.add(stat.id);
      }
      const receiver = videoReceiversByTrackID.get(stat.trackIdentifier);
      if (receiver && jitterBufferSample.targetMs != null) {
        setVideoJitterBufferTarget(receiver, jitterBufferSample.targetMs);
      }
      const lostPackets = normalizePacketCounter(stat.packetsLost);
      const receivedPackets = normalizePacketCounter(stat.packetsReceived);
      const packetDeltas = recordPacketCounters(stat, lostPackets, receivedPackets);
      if (packetDeltas?.received > 0 && stat.trackIdentifier) flowingVideoTrackIDs.add(stat.trackIdentifier);
      hasInboundVideo = true;
      receivedBytes += stat.bytesReceived || 0;
      values.receivedFps = stat.framesPerSecond ?? null;
      if (stat.framesDropped != null) {
        hasFrameDropStats = true;
        framesDropped += stat.framesDropped;
      }
      // A suspended video stream receives no packets, so its jitter stat
      // freezes at the congested value and would keep every later sample
      // "critical" — the protect-audio pause could then never recover. While
      // video sending is suspended, let the still-flowing audio stream
      // provide the jitter signal instead.
      if (stat.jitter != null && !videoSuspended) values.jitterMs = Math.round(stat.jitter * 1000);
      const role = remoteTrackRoles.get(stat.trackIdentifier);
      const frameShowing = role === "screen"
        ? stat.trackIdentifier === activeRemoteScreenTrackID
        : packetDeltas?.received > 0;
      if (frameShowing && stat.frameWidth > 0 && stat.frameHeight > 0) {
        receiveFrameStat = largerFrameStat(receiveFrameStat, stat);
        if (role === "screen") screenReceiveFrameStat = largerFrameStat(screenReceiveFrameStat, stat);
        else if (role === "camera") cameraReceiveFrameStat = largerFrameStat(cameraReceiveFrameStat, stat);
      }
      if (role === "camera") {
        if (packetDeltas) {
          cameraLostSincePreviousSample += packetDeltas.lost;
          cameraReceivedSincePreviousSample += packetDeltas.received;
        }
      }
      const participantID = participantForInboundStat(stat, trackStatsOwners);
      recordParticipantPacketDeltas(participantID, packetDeltas);
      if (measuringDelay) delayMeter.observe(participantID, role, stat, delayNow);
      if (role === "camera" && participantID && Number.isFinite(stat.framesDecoded)) {
        cameraFramesDecodedByParticipant.set(participantID,
          (cameraFramesDecodedByParticipant.get(participantID) || 0) + stat.framesDecoded);
      }
      if (role === "camera" && participantID && Number.isFinite(stat.framesDropped) && Number.isFinite(stat.framesDecoded)) {
        const counts = cameraFrameCountsByParticipant.get(participantID) || { dropped: 0, decoded: 0 };
        counts.dropped += Math.max(0, stat.framesDropped);
        counts.decoded += Math.max(0, stat.framesDecoded);
        cameraFrameCountsByParticipant.set(participantID, counts);
      }
    }
    if (stat.type === "inbound-rtp" && stat.kind === "audio") {
      const lostPackets = normalizePacketCounter(stat.packetsLost);
      const receivedPackets = normalizePacketCounter(stat.packetsReceived);
      const packetDeltas = recordPacketCounters(stat, lostPackets, receivedPackets);
      receivedAudioBytes += stat.bytesReceived || 0;
      if (stat.jitter != null && values.jitterMs == null) values.jitterMs = Math.round(stat.jitter * 1000);
      const participantID = participantForInboundStat(stat, trackStatsOwners);
      recordParticipantPacketDeltas(participantID, packetDeltas);
      if (measuringDelay) delayMeter.observe(participantID, "audio", stat, delayNow);
    }
  }
  if (receiveFrameStat) values.receiveResolution = `${receiveFrameStat.frameWidth}x${receiveFrameStat.frameHeight}`;
  if (cameraReceiveFrameStat) {
    values.cameraResolution = `${cameraReceiveFrameStat.frameWidth}x${cameraReceiveFrameStat.frameHeight}`;
    values.cameraFps = cameraReceiveFrameStat.framesPerSecond ?? null;
  }
  if (screenReceiveFrameStat) {
    values.screenResolution = `${screenReceiveFrameStat.frameWidth}x${screenReceiveFrameStat.frameHeight}`;
    values.screenFps = screenReceiveFrameStat.framesPerSecond ?? null;
  }
  // Receivers absent from this report no longer carry a jitter baseline.
  pruneStaleSamples(videoPlayoutSamples, liveVideoPlayoutIDs);
  updateCameraStallState(cameraFramesDecodedByParticipant, Date.now());
  if (previousStats) updateFlowingCameraLayers(flowingVideoTrackIDs);
  if (selectedPair) {
    const localCandidate = candidatesById.get(selectedPair.localCandidateId);
    const remoteCandidate = candidatesById.get(selectedPair.remoteCandidateId);
    if (localCandidate?.candidateType || remoteCandidate?.candidateType) {
      values.iceCandidateType = `${localCandidate?.candidateType || "unknown"}/` +
        `${remoteCandidate?.candidateType || "unknown"}`;
    }
    values.iceTransport = localCandidate?.protocol || remoteCandidate?.protocol || null;
    const relayed = localCandidate?.candidateType === "relay" || remoteCandidate?.candidateType === "relay";
    if (relayed) {
      const relayProtocol = localCandidate?.relayProtocol || remoteCandidate?.relayProtocol ||
        localCandidate?.protocol || remoteCandidate?.protocol;
      values.icePath = relayProtocol ? `TURN/${relayProtocol.toUpperCase()}` : "TURN";
      // Only sustained direct health proves the path recovered; a relay
      // pair says nothing about direct, so the stability counter resets.
      directPathStableSamples = 0;
    } else if (values.iceTransport) {
      values.icePath = `Direct/${values.iceTransport.toUpperCase()}`;
      // A live non-relay pair on a connected peer is direct working here —
      // but a momentary one on a flapping path must not clear the
      // remembered failure and the failover latch, so require the pair to
      // stay live for directPathStableResetSeconds first.
      if (isPeerConnectionConnected(currentPeer)) {
        noteStableDirectPath();
      } else {
        directPathStableSamples = 0;
      }
    } else {
      directPathStableSamples = 0;
    }
  } else {
    // No nominated pair (connecting or flapping): direct health unproven.
    directPathStableSamples = 0;
  }
  if (previousStats && timestamp > previousStats.timestamp && hasInboundVideo) {
    const seconds = (timestamp - previousStats.timestamp) / 1000;
    values.outboundKbps = Math.max(0, Math.round((sentBytes - previousStats.sentBytes) * 8 / seconds / 1000));
    values.inboundKbps = Math.max(0, Math.round((receivedBytes - previousStats.receivedBytes) * 8 / seconds / 1000));
    values.outboundAudioKbps = Math.max(0, Math.round((sentAudioBytes - previousStats.sentAudioBytes) * 8 / seconds / 1000));
    values.inboundAudioKbps = Math.max(0, Math.round((receivedAudioBytes - previousStats.receivedAudioBytes) * 8 / seconds / 1000));
  } else if (previousStats && timestamp > previousStats.timestamp) {
    const seconds = (timestamp - previousStats.timestamp) / 1000;
    values.outboundKbps = Math.max(0, Math.round((sentBytes - previousStats.sentBytes) * 8 / seconds / 1000));
    values.outboundAudioKbps = Math.max(0, Math.round((sentAudioBytes - previousStats.sentAudioBytes) * 8 / seconds / 1000));
    values.inboundAudioKbps = Math.max(0, Math.round((receivedAudioBytes - previousStats.receivedAudioBytes) * 8 / seconds / 1000));
  }
  // The SFU's measurement of this download (downlink_quality) when it is
  // recent; the estimate from the inbound streams otherwise.
  const senderUplink = (participantID, stream) => senderUplinkForStream(remoteSourceQuality.get(participantID), stream);
  const ownLinkEstimate = selectOwnLinkMeasurements(streamLossSamples, {
    pooledLossPct: packetLossPercentFromDeltas(
      lostPacketsSincePreviousSample,
      receivedPacketsSincePreviousSample
    ),
    // The pool's packet count: a pool of a few packets is noise (pooledPackets).
    pooledPackets: lostPacketsSincePreviousSample + receivedPacketsSincePreviousSample,
    fallbackJitterMs: values.jitterMs,
    senderUplink
  });
  const ownLink = chooseOwnLinkQuality(serverDownlink, ownLinkEstimate, Date.now());
  const viewersOverloaded = viewersOverloadedAt !== null && Date.now() - viewersOverloadedAt <= viewersOverloadedMaxAgeMs;
  // The video pause is judged on the estimate even while the server's
  // measurement drives the ladder (see pauseCondition below).
  const estimatedJitterMs = ownLinkEstimate.unmeasurable ? null : ownLinkEstimate.jitterMs ?? values.jitterMs;
  values.packetLoss = ownLink.lossPct;
  // The in-loop assignments above keep the video-wins/audio-fills fallback;
  // the own-link minimum (a clean sender's stream proves my path is calm)
  // overrides them so a remote sender's queueing cannot read as my jitter.
  if (ownLink.jitterMs !== null) values.jitterMs = ownLink.jitterMs;
  // Only near-outage senders: the streams cannot judge this link at all.
  if (ownLink.unmeasurable) values.jitterMs = null;
  connectionHistoryModel?.addSample({
    at: values.timestamp,
    rttMs: values.rttMs,
    jitterMs: values.jitterMs,
    packetLossPct: values.packetLoss,
    inboundVideoKbps: values.inboundKbps,
    outboundVideoKbps: values.outboundKbps,
    inboundAudioKbps: values.inboundAudioKbps,
    outboundAudioKbps: values.outboundAudioKbps
  });
  values.cameraPacketLossPct = packetLossPercentFromDeltas(
    cameraLostSincePreviousSample, cameraReceivedSincePreviousSample
  );
  // Per-sender camera drop deltas since the previous sample. A sender new to
  // the window has no baseline yet and is left out; a counter that went
  // backwards (a replaced stream) reads as no drops (Math.max in the helper).
  const cameraDropDeltas = [];
  if (previousStats && timestamp > previousStats.timestamp && previousStats.cameraFrameCountsByParticipant) {
    for (const [participantID, counts] of cameraFrameCountsByParticipant) {
      const previousCounts = previousStats.cameraFrameCountsByParticipant.get(participantID);
      if (!previousCounts) continue;
      cameraDropDeltas.push({
        participantID,
        droppedDelta: counts.dropped - previousCounts.dropped,
        decodedDelta: counts.decoded - previousCounts.decoded
      });
    }
  }
  // Senders whose reported video uplink loses 2 % or more are left out: their
  // drops are their own upload, not this download (cameraDropPctForLayer).
  values.cameraDroppedFramesPct = cameraDropPctForLayer(cameraDropDeltas, senderUplink);
  values.framesDropped = hasFrameDropStats ? framesDropped : null;
  // Frames encoded since the previous sample; null when either count is
  // missing. A replaced sender starts its count over (a negative number).
  values.encodedVideoFrames = previousStats && Number.isFinite(previousStats.encodedVideoFrames) && encodedVideoFrames !== null
    ? encodedVideoFrames - previousStats.encodedVideoFrames
    : null;
  let cameraUploadKbps = null;
  let screenUploadKbps = null;
  if (previousStats && timestamp > previousStats.timestamp) {
    const seconds = (timestamp - previousStats.timestamp) / 1000;
    const kbps = (bytes, previousBytes) => Number.isFinite(previousBytes)
      ? Math.max(0, Math.round((bytes - previousBytes) * 8 / seconds / 1000))
      : null;
    cameraUploadKbps = kbps(sentCameraBytes, previousStats.sentCameraBytes);
    screenUploadKbps = kbps(sentScreenBytes, previousStats.sentScreenBytes);
  }
  localPublishStats = currentLocalPublishStats({
    cameraKbps: cameraUploadKbps,
    screenKbps: screenUploadKbps,
    audioKbps: values.outboundAudioKbps,
    cameraFrame: cameraSendFrame,
    screenFrame: screenSendFrame
  });
  // A camera turned off keeps its stream, and its last frame size, in the stats.
  if (cameraSendFrame && localPublishStats.camera?.off === false) {
    values.sendResolution = `${cameraSendFrame.width}x${cameraSendFrame.height}`;
  }
  syncPublishStatsSubscription();
  updatePeopleMedia();
  previousStats = {
    timestamp, sentBytes, sentCameraBytes, sentScreenBytes, encodedVideoFrames, receivedBytes, sentAudioBytes, receivedAudioBytes,
    cameraFrameCountsByParticipant,
    packetCounters, videoPlayoutSamples, rttSample
  };
  const lossKnown = values.packetLoss != null;
  const connectionHasMetrics = values.rttMs != null || lossKnown;
  if (connectionHasMetrics) {
    if ((values.rttMs != null && values.rttMs > 250) || (lossKnown && values.packetLoss > 5)) {
      setMeasuredConnection("poor", "Unstable connection");
    } else if ((values.rttMs != null && values.rttMs > 200) || (lossKnown && values.packetLoss >= 4)) {
      // Yellow is reserved for clearly degraded links: typical relayed connections
      // (~120-200 ms RTT) stay green. Red remains at 250 ms / 5% loss.
      setMeasuredConnection("fair", "Unstable connection");
    } else {
      setMeasuredConnection("good", "Connected");
    }
  }
  // The readouts hold the last measured round-trip time across a relay
  // rotation's pair switch; the quality checks above and the adaptation
  // below judge only the measured (not held) sample in values.rttMs;
  // rttSample.fresh says whether it is a new answer.
  const heldRTT = holdPathRTT(pathRTTHold, values.rttMs, Date.now(), isPeerConnectionConnected(currentPeer));
  pathRTTHold = heldRTT.state;
  setStatValue(statRTT, formatRTT(heldRTT.rttMs));
  setStatValue(statJitter, values.jitterMs == null ? null : `${values.jitterMs} ms`);
  setStatValue(statLoss, values.packetLoss == null ? null : `${values.packetLoss.toFixed(1)}%`);
  setStatValue(statBitrate, values.inboundKbps == null && values.outboundKbps == null
    ? null
    : `${kilobytes(values.inboundKbps, "-")} / ${kilobytes(values.outboundKbps, "-")} kB/s`);
  setStatValue(statSendResolution, values.sendResolution);
  setStatValue(statReceiveResolution, values.receiveResolution);
  // Every sample replaces the formats: a stream that stopped reads as
  // "Not active" instead of keeping its last size.
  connectionMetrics.incomingCameraResolution = values.cameraResolution;
  connectionMetrics.incomingCameraFps = values.cameraFps;
  connectionMetrics.incomingScreenResolution = values.screenResolution;
  connectionMetrics.incomingScreenFps = values.screenFps;
  updateConnectionMetrics(values, heldRTT.rttMs);
  participantElements.forEach((element, id) => {
    if (element.item.dataset.debugPoorConnection === "true") {
      participantQualitySamples.delete(id);
      setParticipantQuality(element, "poor");
      return;
    }
    if (id === localParticipantID) {
      const localStats = {
        // Inbound RTP loss belongs to remote senders; do not attribute it to the local tile.
        hasData: values.rttMs != null,
        packetLossPct: null
      };
      setParticipantQualityFromSample(element, id, classifyParticipantQuality(localStats, values.rttMs));
      return;
    }
    const participantLossStats = participantStats.get(id);
    // Connection-wide loss can include other participants' streams. When receiver ownership
    // is unavailable, leave this tile unknown instead of assigning that loss to its participant.
    // The round trip is the local path's, not this sender's, so a remote tile is judged on
    // its own packets alone (classifyRemoteParticipantQuality takes no RTT). A sender is
    // expected to deliver packets while its microphone is on, or its camera is on and this
    // client takes video; with neither, an empty window is silence, not a frozen stream.
    // A local drop empties every remote window for a reason that is not the
    // sender's; the badges stay as setParticipantConnectionState set them.
    if (!localConnectionIsUp()) return;
    const remoteCameraOn = element.item.dataset.camera === "on";
    const remoteSubscribed = remoteVideoSubscribed(element, id);
    const remoteSending = remoteSendingExpected({
      micOn: element.item.dataset.mic === "on",
      cameraOn: remoteCameraOn,
      subscribed: remoteSubscribed
    });
    const remoteStats = participantLossStats
      ? {
        hasData: participantLossStats.hasData,
        lostPackets: participantLossStats.lostPackets,
        receivedPackets: participantLossStats.receivedPackets,
        sending: remoteSending
      }
      : { hasData: false, lostPackets: 0, receivedPackets: 0, sending: false };
    // null: this window says nothing about the sender (too few packets, or silence from
    // a sender that is not sending). The badge and its streaks stay as they were.
    // This client's own download loss is not the sender's: with a lossy own link the
    // sender is judged without it (ownLinkLossPct, and the SFU's measurement of the
    // sender's packets before forwarding, senderLossPct).
    const remoteQuality = classifyRemoteParticipantQuality(remoteStats, {
      ownLinkLossPct: ownLink.lossPct,
      senderLossPct: reportedSenderLossPct(remoteSourceQuality.get(id), { video: remoteCameraOn && remoteSubscribed })
    });
    if (remoteQuality !== null) setParticipantQualityFromSample(element, id, remoteQuality);
    else noteSilentRemoteSample(element, id);
  });
  const packetLoss = values.packetLoss ?? 0;
  // With the camera off and no screen shared, or in audio-only mode, the
  // send estimate says nothing about the link (sendEstimateForVerdict). An
  // automatic pause keeps it: videoSuspended alone is also set by
  // audio-only mode.
  const sentKbps = (values.outboundKbps || 0) + (values.outboundAudioKbps || 0);
  const sendEstimateKbps = sendEstimateForVerdict(
    values.availableOutgoingKbps, values.encodedVideoFrames, videoSuspendedAutomatically,
    sentKbps);
  const networkCondition = classifyNetworkSample({
    rttMs: values.rttMs,
    rttBaselineMs: rttBaseline.observe(values.rttMs),
    packetLoss: lossKnown ? packetLoss : undefined,
    jitterMs: values.jitterMs,
    availableOutgoingKbps: sendEstimateKbps
  });
  const { poor, good, transportHealthy } = networkCondition;
  // Pausing the own camera, and resuming it, stays on the browser's estimate.
  // The server counts transport loss before NACK repairs it, so a download
  // steadily losing 12 % crosses the critical bar in most samples although
  // most of the loss is repaired, and pausing the upload cannot help a
  // download: it kept the camera paused in 34 of 35 samples, against 0-9 on
  // the estimate. The measurement still drives the ladder.
  const pauseCondition = ownLink.source === "server" ? classifyNetworkSample({
    rttMs: roundTripWithoutDownloadQueue(values.rttMs, ownLink),
    rttBaselineMs: rttBaseline.value(),
    packetLoss: ownLinkEstimate.lossPct ?? undefined,
    jitterMs: estimatedJitterMs,
    availableOutgoingKbps: sendEstimateKbps
  }) : networkCondition;
  const { critical } = pauseCondition;
  const voiceUplinkLossPct = sampleVoiceUplinkLoss(reportStats);
  // Without video the voice is all there is to judge the upload on. Its loss
  // counts only beside a raised round trip, the sign of a queue: a link that
  // loses packets at random does not lose fewer at a lower bitrate.
  const voiceOnly = !values.encodedVideoFrames && !videoSuspendedAutomatically;
  const voiceShowsFullUpload = voiceOnly && !networkCondition.rttCalm;
  criticalSamples = countCriticalSamples(criticalSamples, pauseCondition, rttSample.fresh);
  await updateVoiceCap({
    voiceOnly, estimateKbps: values.availableOutgoingKbps, sentKbps: values.outboundAudioKbps || 0,
    calm: networkCondition.rttCalm && !poor
  });
  if (skippedFrameWatch.tick({
    sourceFrames: videoSuspended ? null : cameraSourceFrames,
    encodedFrames: cameraEncodedFrames,
    maxFps: lastAppliedCameraProfile?.fps,
    hasRoom: values.availableOutgoingKbps >= uploadRoomLeastKbps &&
      uploadHasRoom({ estimateKbps: values.availableOutgoingKbps, sentKbps })
  }, performance.now())) refreshCameraEncoder();
  const ownDelay = ownDelayMemory.tick(networkCondition.rttCalm);
  const videoStalled = !values.encodedVideoFrames && !videoSuspended && [cameraSender, screenSender].some((sender) =>
    sender?.track?.readyState === "live" && sender.track.enabled);
  const hasRoom = uploadHasRoom({ estimateKbps: values.availableOutgoingKbps, sentKbps, videoStalled });
  const ladderCondition = classifyNetworkSample({
    rttMs: values.rttMs,
    rttBaselineMs: rttBaseline.value(),
    packetLoss: lossKnown ? ladderLossPct(packetLoss, hasRoom, values.availableOutgoingKbps) : undefined,
    jitterMs: values.jitterMs,
    availableOutgoingKbps: sendEstimateKbps
  });
  if (isAdaptiveProfile()) {
    // The sender's own saturated uplink is invisible to inbound-rtp; the
    // camera's outbound loss is the direct evidence, and the ladder is the
    // actuator: step the camera's maxBitrate down before the queue starves
    // everything else sharing the path.
    // The camera's outbound loss (uplinkLossPct) is the uplink evidence: the
    // sender's own saturated uplink is invisible to inbound-rtp, and the
    // ladder is the actuator for it.
    // The climb counts transport-healthy samples: the sender starves its
    // own bandwidth estimate below the 350 kbps `good` bar at every profile
    // under it — and below the 220 kbps poor bar once the estimate dips low
    // enough — so gating the climb on `good` (or on !poor) strands a healed
    // link at a degraded level. Samples with no measurable signal, with
    // real transport damage, or with a degraded uplink count as nothing,
    // and a congesting upgrade steps straight back down through the poor
    // hysteresis. The decision lives in stepAdaptationLadder (adaptation-policy.js).
    const ladder = stepAdaptationLadder(
      { level: adaptationLevel, poorSamples, goodSamples, steady: steadyStreak },
      {
        poor: ladderCondition.poor, transportHealthy: ladderCondition.transportHealthy, transportSteady: ladderCondition.transportSteady,
        rttCalm: ladderCondition.rttCalm, jitterCalm: ladderCondition.jitterCalm, sendPathPoor: ladderCondition.sendPathPoor,
        uplinkLossPct: voiceShowsFullUpload ? voiceUplinkLossPct : uplinkLossPct,
        rttFresh: rttSample.fresh, poorOnRTTAlone: ladderCondition.poorOnRTTAlone,
        // Delay of the own path alone steps nothing down while the upload
        // has room.
        poorOnDelayAlone: ladderCondition.poorOnDelayAlone,
        uploadHasRoom: ownDelay && hasRoom,
        // The SFU's word that every viewer of this video is overloaded.
        viewersOverloaded,
        // Upload loss steps the ladder down only on a link that is full
        // (uploadLossShowsAFullLink): the estimate against what is sent.
        estimateKbps: voiceOnly ? null : values.availableOutgoingKbps,
        sentKbps
      },
      { profileCount: activeLadder().length, climbBackoff }
    );
    poorSamples = ladder.poorSamples;
    goodSamples = ladder.goodSamples;
    steadyStreak = ladder.steady;
    // A level change starts both streaks over at the new level (done in
    // stepAdaptationLadder): a streak earned at the old level says nothing
    // about the new one, and a stale poor streak used to step a fresh climb
    // straight back down.
    if (ladder.reset !== null) {
      adaptationLevel = ladder.level;
      await applyProfile(profile.value === "custom" ? "custom" : profiles[adaptationLevel].name, peer, screenStream || localStream);
    }
  }
  // Video recovery must not be gated on the BWE threshold inside `good`:
  // after congestion the browser's bandwidth estimate can sit below the 350
  // kbps `good` bar for a long time while the floor profile needs only
  // 90 kbps. At the floor profile, recovered loss/RTT/jitter are enough.
  // While an automatic pause holds, the estimate starves outright (almost
  // nothing is being sent), so recovery keys on transport health alone —
  // otherwise a paused sender with a fixed profile could never resume.
  const atFloorProfile = isAdaptiveProfile() && adaptationLevel === 0;
  const suspendedHealthy = videoSuspended && pauseCondition.transportHealthy && !critical;
  // A link whose round trip and jitter never read healthy for long (a phone
  // hotspot) kept an automatically paused camera off for the rest of the
  // call. A paused camera sends nothing, so it cannot be what fills the
  // queue: the steady streak the ladder climbs on (countLadderSteadySamples)
  // also lets it resume, at three times the healthy count.
  pauseSteadyStreak = videoSuspended ? countLadderSteadySamples(pauseSteadyStreak, {
    transportSteady: pauseCondition.transportSteady, rttCalm: pauseCondition.rttCalm, jitterCalm: pauseCondition.jitterCalm
  }) : null;
  const suspendedSteady = !critical && steadyStreakClimbs(pauseSteadyStreak, 5);
  // The last way needs its own long streak, so it resumes at once when met.
  const suspendedUsable = pauseRecovery.tick(videoSuspended && videoSuspendedAutomatically, pauseCondition) && !critical;
  const recoverable = pauseCondition.good || (atFloorProfile && !pauseCondition.poor && !critical) || suspendedHealthy || suspendedSteady;
  recoverySamples = recoverable ? recoverySamples + 1 : 0;
  if (simulcastEnabled) {
    // Decode-side frame drops are not network damage: when the measured
    // packet loss is zero, drop the drop count from the layer decision so a
    // slow decoder on a perfect link does not downgrade (and never recover)
    // the SFU layer.
    // A server-measured download under 1 % loss counts too: the estimate's
    // exact zero rarely holds after the sender-loss discount. The streams'
    // own estimate of 1 % or more still charges the drops to the network: a
    // clean server figure (measured before NACK repair) does not excuse them.
    const decodeDropsNotNetwork = ownLinkEstimate.lossPct === 0 ||
      (ownLink.source === "server" && Number.isFinite(ownLink.lossPct) && ownLink.lossPct < 1 &&
        !(ownLinkEstimate.lossPct >= 1));
    // The SFU's measurement of this download counts as well as the camera's
    // own stats (cameraLayerLossPct). The camera's own stats are discounted
    // by each sender's reported uplink first (cameraStreamsLossPct): a bad
    // sender's upstream loss is not this download's loss, and the raw pool
    // would move the one layer every tile shares for every other sender too.
    const cameraDownlinkLossPct = cameraStreamsLossPct(streamLossSamples, senderUplink, values.cameraPacketLossPct);
    const layerDecision = chooseCameraLayer(
      cameraLayer, cameraLayerPoorSamples, cameraLayerGoodSamples,
      cameraLayerLossPct(ownLink, cameraDownlinkLossPct),
      decodeDropsNotNetwork ? 0 : values.cameraDroppedFramesPct
    );
    cameraLayerPoorSamples = layerDecision.poorSamples;
    cameraLayerGoodSamples = layerDecision.goodSamples;
    setCameraLayer(layerDecision.layer);
  }
  applyIncomingCameraShed(ownLink);
  const beforeFreeze = freezeMemory.tick({
    id: selectedPair?.id, received: selectedPair?.packetsReceived ?? selectedPair?.bytesReceived,
    level: adaptationLevel, paused: videoSuspended,
    rttMs: values.rttMs, rttFresh: rttSample.fresh, rttLimitMs: rttThresholds(rttBaseline.value()).criticalAboveMs,
    estimateKbps: values.availableOutgoingKbps
  }, performance.now());
  if (beforeFreeze) {
    criticalSamples = 0;
    const level = Math.min(beforeFreeze.level, activeLadder().length - 1);
    if (isAdaptiveProfile() && level > adaptationLevel) {
      adaptationLevel = level;
      poorSamples = 0;
      goodSamples = 0;
      steadyStreak = null;
      await applyProfile(profile.value === "custom" ? "custom" : profiles[adaptationLevel].name, peer, screenStream || localStream);
    }
    if (videoSuspended && videoSuspendedAutomatically && !beforeFreeze.paused) await setVideoSending(true);
  }
  // Not with a shared screen: there it left more of the voice missing, as the
  // fall to the lowest level sends the screen's new size as a whole picture.
  const collapsed = !videoSuspended && !screenStream && uploadCollapsed({
    answerWaitMs, estimateKbps: values.availableOutgoingKbps, encodedVideoFrames: values.encodedVideoFrames
  });
  if (collapsed && isAdaptiveProfile() && adaptationLevel > 0) {
    climbBackoff.noteStepDown(true, false);
    adaptationLevel = 0;
    poorSamples = 0;
    goodSamples = 0;
    steadyStreak = null;
    await applyProfile(profiles[0].name, peer, screenStream || localStream);
  }
  if (collapsed || shouldPauseVideo(isAdaptiveProfile(), adaptationLevel, criticalSamples)) {
    lastPauseCriticalSamples = criticalSamples;
    criticalSamples = 0;
    recoverySamples = 0;
    // With the camera off and no screen share there is no video to pause, so
    // do not report a pause (toast, chat line, remote "Low bandwidth" chip).
    if (!videoSuspended && (cameraRequested || screenStream)) {
      await setVideoSending(false, true);
      addChatSystem("Auto quality dropped to audio only");
      showToast("Your video paused to protect audio");
    }
  } else if (!critical && videoSuspended && !audioOnly?.checked && (suspendedUsable || shouldRecoverVideo(recoverySamples, recoverable))) {
    // Audio-only keeps the camera off on purpose (setVideoSending(true) would
    // leave it off again); recovering here only rewrote the sender and sent a
    // room-wide media_state every few samples. Leaving audio-only resumes the
    // camera through its own change handler.
    recoverySamples = 0;
    await setVideoSending(true);
  }
  updateEffectiveSending();
  if (window.__slowMeetTest) {
    window.__slowMeetTest.networkQuality = {
      rttMs: values.rttMs,
      packetLossPct: values.packetLoss,
      jitterMs: values.jitterMs,
      estimatedOutgoingKbps: values.availableOutgoingKbps,
      outgoingVideoKbps: values.outboundKbps,
      uplinkLossPct,
      poor,
      critical,
      good,
      // Evidence for the own-link estimate: this tick's inbound streams as
      // measured, and each sender's last relayed uplink report.
      ownLinkStreams: streamLossSamples.map(({ participantID, kind, lossPct, jitterMs, receivedDelta }) =>
        ({ participantID, kind, lossPct, jitterMs, receivedDelta })),
      senderReports: Object.fromEntries(remoteSourceQuality),
      serverDownlink,
      ownLinkSource: ownLink.source,
      viewersOverloaded,
      incomingShedCameraIDs: [...incomingShedCameraIDs]
    };
    window.__slowMeetTest.adaptationState = {
      selectedProfile: profile.value,
      effectiveProfile: isAdaptiveProfile() ? activeLadder()[adaptationLevel]?.name : profile.value,
      profileLevel: adaptationLevel,
      poorSamples,
      goodSamples,
      steadySamples: steadyStreak?.samples ?? 0,
      criticalSamples,
      lastPauseCriticalSamples,
      recoverySamples,
      videoSuspended,
      videoSuspendedAutomatically
    };
  }
  values.audioProcessing = audioProcessingSettings(localStream?.getAudioTracks()[0]);
  const historyTiles = [];
  for (const [participantID, element] of participantElements) {
    const participantStat = participantStats.get(participantID);
    historyTiles.push({
      local: participantID === localParticipantID,
      quality: element.item.dataset.quality || "unknown",
      rttMs: values.rttMs,
      packetLossPct: participantID === localParticipantID
        ? values.packetLoss
        : participantStat
          ? packetLossPercentFromDeltas(participantStat.lostPackets, participantStat.receivedPackets)
          : values.packetLoss,
      connection: element.item.dataset.connection || "connected",
      mic: element.item.dataset.mic || "unknown",
      camera: element.item.dataset.camera || "unknown"
    });
  }
  connectionDiagnosticHistory.push({
    timestamp: new Date(values.timestamp).toISOString(),
    micEnabled: Boolean(localStream?.getAudioTracks().some((track) =>
      track.readyState === "live" && track.enabled)),
    audioProcessing: values.audioProcessing,
    peerState: peer?.connectionState || "missing",
    iceState: peer?.iceConnectionState || "missing",
    signalingState: peer?.signalingState || "missing",
    connectionLevel: lastConnectionLevel || "connecting",
    connectionStatus: connectionMetrics.status,
    warning: meetingAlert && !meetingAlert.hidden ? meetingAlert.textContent : "",
    metrics: {
      rttMs: values.rttMs,
      jitterMs: values.jitterMs,
      packetLossPct: values.packetLoss,
      inboundAudioKbps: values.inboundAudioKbps,
      outboundAudioKbps: values.outboundAudioKbps,
      audioBytesReceived: receivedAudioBytes,
      audioBytesSent: sentAudioBytes
    },
    tiles: historyTiles
  });
  // Exactly one entry is pushed per call and the cap is enforced on every
  // call, so at most one entry exceeds it.
  if (connectionDiagnosticHistory.length > maxConnectionDiagnosticSamples) {
    connectionDiagnosticHistory.shift();
  }
  // The pretty-printed diagnostics dump is only consumed by the settings
  // panel; skip the serialization when it cannot be seen. The network_state
  // report below always runs because adaptation depends on it.
  latestDiagnosticValues = values;
  if (diagnosticsDumpVisible()) {
    diagnostics.textContent = JSON.stringify(values, null, 2);
  }
  if (socket?.readyState === WebSocket.OPEN && localParticipantID) {
    socket.send(JSON.stringify({
      version: 1,
      type: "network_state",
      participant_id: localParticipantID,
      rtt_ms: values.rttMs == null ? -1 : Math.round(values.rttMs),
      packet_loss10: normalizePacketLoss10(values.packetLoss),
      jitter_ms: values.jitterMs == null ? -1 : Math.round(values.jitterMs),
      video_kbps: values.outboundKbps == null ? -1 : Math.round(Math.max(0, values.outboundKbps)),
      audio_kbps: values.outboundAudioKbps == null ? -1 : Math.round(Math.max(0, values.outboundAudioKbps)),
      uplink_loss10: uplinkLossPct == null ? -1 : normalizePacketLoss10(uplinkLossPct),
      uplink_jitter_ms: cameraUplinkJitterMs == null ? -1 : Math.min(120000, Math.max(0, Math.round(cameraUplinkJitterMs))),
      audio_uplink_jitter_ms: audioUplinkJitterMs == null ? -1 : Math.min(120000, Math.max(0, Math.round(audioUplinkJitterMs))),
      publish: takePublishReport(values.timestamp)
    }));
  }
}

// The index of the highest built-in profile the server allows (MAX_VIDEO_QUALITY).
function hostMaxProfileIndex() {
  return profiles.findIndex((item) => item.name === profileNameForQuality(hostLimits.maxVideoQuality));
}

// The Custom profile's top step: the camera quality's size, the frame-rate and
// bitrate ceilings, all within the server's limits (video-quality.js).
function customTopProfile() {
  return videoQuality.customTopLevel({
    profiles,
    preset: limitedCameraPreset(selectedCameraQuality) || limitedCameraPreset(lastCameraQuality),
    fpsCap: videoQuality.capNumber("videoFps", userVideoCaps.videoFps),
    bitrateCap: videoQuality.capNumber("videoBitrate", userVideoCaps.videoBitrate),
    hostLimits,
    maxIndex: hostMaxProfileIndex(),
    audioBitrate: profiles[automaticProfileCount - 1].audioBitrate
  });
}

// The steps the adaptation ladder moves through: Automatic's built-in steps,
// or the Custom ladder (built-in steps below the participant's top, then it).
function activeLadder() {
  // Custom fixed holds the participant's limits: its ladder is that one step.
  if (profile.value === "custom-fixed") {
    const top = customTopProfile();
    return top ? [top] : [];
  }
  if (profile.value === "custom") return videoQuality.customLadder(profiles, customTopProfile());
  return profiles.slice(0, automaticProfileCount);
}

// Automatic and Custom adapt to the network; the fixed profiles and Custom
// fixed do not.
function isAdaptiveProfile() {
  return profile.value === "auto" || profile.value === "custom";
}

// Two upload qualities are built from the participant's own limits (camera
// resolution, frame rate, max bitrate): Custom adapts below them, Custom
// fixed holds them whatever the network does.
function usesCustomLimits(value) {
  return value === "custom" || value === "custom-fixed";
}

// The capture frame rate the Custom profile asks of the camera, or null to
// keep the camera quality's own rate.
function customCaptureFps() {
  return usesCustomLimits(profile.value) ? customTopProfile()?.fps ?? null : null;
}

function refreshCameraConstraints() {
  cameraConstraints = cameraConstraintsForQuality(selectedCameraQuality, customCaptureFps());
}

// forScreen must be passed explicitly when no screen is shared: screenStream is
// undefined then, and an undefined targetStream falls back to localStream.
function resolveVideoProfile(name, targetStream = localStream, { forScreen = targetStream === screenStream } = {}) {
  let selected;
  if (usesCustomLimits(name)) {
    // The ladder shrinks when a ceiling, the camera quality or a server limit
    // drops; the level is pulled into it here so no caller can index past it.
    const ladder = activeLadder();
    if (ladder.length === 0) return null;
    adaptationLevel = Math.min(adaptationLevel, ladder.length - 1);
    // The screen does not take the camera ceilings: at Custom's top it gets
    // Automatic's top, below it the built-in step at the same position (the
    // Custom ladder's built-in part is a prefix of the profiles), never above
    // Automatic's top.
    const automaticTop = automaticProfileCount - 1;
    const screenStep = adaptationLevel === ladder.length - 1 ? automaticTop : Math.min(adaptationLevel, automaticTop);
    selected = forScreen ? profiles[screenStep] : ladder[adaptationLevel];
  } else {
    selected = name === "auto" ? profiles[adaptationLevel] : profiles.find((item) => item.name === name);
  }
  const selectedIndex = selected ? profiles.findIndex((item) => item.name === selected.name) : -1;
  const maximumIndex = hostMaxProfileIndex();
  const capped = maximumIndex >= 0 && selectedIndex > maximumIndex ? profiles[maximumIndex] : selected;
  const requested = applyServerDefaults(capped, hostDefaults, serverDefaultProfile && name !== "auto" && name !== "custom" && name !== "custom-fixed");
  if (!requested) return null;
  const cameraPreset = forScreen ? undefined : limitedCameraPreset(selectedCameraQuality);
  // In Custom the frame-rate ceiling replaces the camera quality's bundled rate.
  const capturePreset = cameraPreset && usesCustomLimits(name) ?{ ...cameraPreset, fps: customCaptureFps() || cameraPreset.fps } : cameraPreset;
  let bitrate = Math.min(requested.bitrate, hostLimits.maxVideoBitrate);
  let fps = Math.min(requested.fps, hostLimits.maxVideoFPS, capturePreset?.fps || requested.fps);
  if (forScreen) {
    ({ bitrate, fps } = videoQuality.capScreenBudget({ bitrate, fps }, {
      bitrate: videoQuality.capNumber("screenBitrate", userVideoCaps.screenBitrate),
      fps: videoQuality.capNumber("screenFps", userVideoCaps.screenFps)
    }));
    // The server's screen share ceilings, when it sets any, bound the result.
    if (hostLimits.maxScreenBitrate > 0) bitrate = Math.min(bitrate, hostLimits.maxScreenBitrate);
    if (hostLimits.maxScreenFPS > 0) fps = Math.min(fps, hostLimits.maxScreenFPS);
  }
  const width = capturePreset ? Math.min(requested.width, capturePreset.width) : requested.width;
  const height = capturePreset ? Math.min(requested.height, capturePreset.height) : requested.height;
  const audioBitrate = voiceUploadBitrate(requested.audioBitrate);
  return { selected, requested, capturePreset, bitrate, fps, width, height, audioBitrate };
}

async function applyVideoCaptureConstraints(videoTrack, resolvedProfile) {
  if (!videoTrack || !resolvedProfile?.capturePreset) return;
  await videoTrack.applyConstraints({
    width: { ideal: resolvedProfile.width, max: resolvedProfile.width },
    height: { ideal: resolvedProfile.height, max: resolvedProfile.height },
    frameRate: { ideal: resolvedProfile.fps, max: resolvedProfile.fps }
  }).catch(() => {});
}

// Sender parameter writes are read-modify-write cycles on shared
// RTCRtpSender state; the adaptation loop, the profile picker, config
// updates, device switches, and camera enables can all race. Serialize them
// so a stale getParameters snapshot cannot clobber a newer write.
let senderParameterChain = Promise.resolve();
// The bitrate, frame rate and capture size the profile pass last fitted the
// simulcast camera's layers to. The reconcile and pause/resume writes refit
// every layer from it (fitCameraSimulcastEncodings), so no writer switches
// a layer on without its scale and bitrate (B12). 400 kbit/s matches the
// first offer's encodings, before any profile pass.
let cameraSimulcastFit = { bitrate: 400000 };
// The camera profile and audio cap the last profile pass applied, for the
// People panel. Read on every stats tick, so the tick never re-resolves a
// profile (resolveVideoProfile can move the adaptation level).
let lastAppliedCameraProfile = null;
let lastAppliedAudioBitrate = null;
// What the profile alone gives the voice, before voiceUploadBitrate's caps.
let lastProfileAudioBitrate = null;

function applyProfile(name, targetPeer = peer, targetStream = localStream, options = {}) {
  if (!targetPeer) return Promise.resolve();
  const run = () => doApplyProfile(name, targetPeer, targetStream, options);
  senderParameterChain = senderParameterChain.then(run, run);
  return senderParameterChain;
}

async function doApplyProfile(name, targetPeer, targetStream, options = {}) {
  const resolvedProfile = options.resolvedProfile || resolveVideoProfile(name, targetStream);
  if (!resolvedProfile) return;
  const { selected, requested, bitrate, fps, width, height } = resolvedProfile;
  // The audio cap is resolved here, not taken from resolvedProfile: a caller
  // may have resolved its profile before awaiting capture setup (the camera
  // start path), and a newer audio upload quality choice made meanwhile must
  // not be overwritten by the one current at that time.
  const audioBitrate = voiceUploadBitrate(requested.audioBitrate);
  lastAppliedAudioBitrate = audioBitrate;
  lastProfileAudioBitrate = requested.audioBitrate;
  if (!options.audioOnly && targetStream !== screenStream) {
    lastAppliedCameraProfile = {
      name: usesCustomLimits(profile.value) ? "custom" : requested.name,
      auto: isAdaptiveProfile(),
      bitrate,
      fps,
      width,
      height
    };
  }
  if (effectiveProfile) {
    const requestedLabel = usesCustomLimits(name)
      ? `${name} (step: ${selected?.name === "custom" ? "top" : selected?.name || "unknown"})`
      : selected?.name || "unknown";
    effectiveProfile.textContent =
      `Requested: ${requestedLabel}; effective: ${requested.name} ` +
      `${Math.round(width)}x${Math.round(height)} / ` +
      `${fps} FPS / ${videoQuality.formatDataRate(bitrate)} video / ` +
      `${videoQuality.formatDataRate(audioBitrate)} ${musicModeEffective() ? "stereo " : ""}audio (${selectedAudioUploadQuality})`;
  }
  // Every profile pass, the ladder's steps included, refreshes what the
  // Bandwidth rows show under Automatic.
  syncAutomaticRowValues();
  // An audio-only pass (the audio upload quality picker) rewrites the audio
  // senders alone: it must not reconfigure the live camera capture or touch
  // the camera, simulcast or screen-share encodings.
  if (options.audioOnly) {
    await applyAudioSenderBitrate(targetPeer, audioBitrate);
    return;
  }
  const videoTrack = targetStream?.getVideoTracks().find((track) => track.readyState === "live")
    || targetStream?.getVideoTracks()[0];
  if (!options.captureConstraintsApplied && (options.userInitiated || !isCaptureDownStep(videoTrack, height))) {
    await applyVideoCaptureConstraints(videoTrack, resolvedProfile);
  }
  // An automatic down-step (isCaptureDownStep true) skips capture
  // reconfiguration on purpose; a participant's own change does not: reconfiguring a live camera briefly stalls the track on
  // precisely the weakest link. The encoder's maintain-framerate degradation
  // preference shrinks the encoded resolution immediately under the lower
  // bitrate cap instead; capture constraints re-arm on the next up-step or
  // manual change.
  for (const sender of targetPeer.getSenders()) {
    if (sender.track?.kind !== "video") continue;
    const parameters = sender.getParameters();
    parameters.degradationPreference = sender === screenSender
      ? "maintain-resolution"
      : "maintain-framerate";
    parameters.encodings = parameters.encodings?.length ? parameters.encodings : [{}];
    if (sender === screenSender && screenShareAdaptation) {
      await screenShareAdaptation.update(bitrate, fps, { reset: options.resetScreenAdaptation === true });
      continue;
    }
    if (sender === cameraSender && simulcastEnabled && parameters.encodings.length >= 3) {
      // Refit the layers to the capture actually running (B12): a paused
      // camera stays paused, a sending one sends exactly the planned layers.
      const settings = sender.track.getSettings?.() || {};
      cameraSimulcastFit = {
        bitrate,
        fps,
        width: settings.width || width,
        height: settings.height || height
      };
      fitCameraSimulcastEncodings(parameters.encodings, {
        ...cameraSimulcastFit,
        sending: parameters.encodings.some((encoding) => encoding.active !== false)
      });
    } else {
      parameters.encodings[0].maxBitrate = bitrate;
      parameters.encodings[0].maxFramerate = fps;
    }
    await sender.setParameters(parameters).catch(() => {});
  }
  await applyAudioSenderBitrate(targetPeer, audioBitrate);
}

// Frees a camera encoder left skipping frames (createSkippedFrameWatch): any
// change of its bitrate cap does, so the cap goes down by 1 kbps and back.
function refreshCameraEncoder() {
  const run = async () => {
    const sender = cameraSender;
    for (const change of [-1000, 1000]) {
      const parameters = sender?.getParameters();
      const capped = (parameters?.encodings || []).filter((encoding) => encoding.maxBitrate > 2000);
      if (capped.length === 0) return;
      for (const encoding of capped) encoding.maxBitrate += change;
      await sender.setParameters(parameters).catch(() => {});
    }
  };
  senderParameterChain = senderParameterChain.then(run, run);
  return senderParameterChain;
}

async function applyAudioSenderBitrate(targetPeer, audioBitrate) {
  for (const sender of targetPeer.getSenders()) {
    if (sender.track?.kind !== "audio") continue;
    const parameters = sender.getParameters();
    parameters.encodings = parameters.encodings?.length ? parameters.encodings : [{}];
    parameters.encodings[0].maxBitrate = audioBitrate;
    // On a thin uplink the audio stream should win the send budget over the
    // camera. priority changes allocation between streams, not buffering, so
    // no delay is added.
    // networkPriority is left alone on purpose. Set to "high" beside this it
    // made each camera send half again as much at the lowest level (58 to 85
    // kbps against 43 to 49) with the same send estimate; three senders on
    // one link of 300 kbit then overfilled it and the listener lost 18 % of
    // the audio against 10 % (docs/network-testing.md, B33). priority alone
    // does not do that.
    parameters.encodings[0].priority = "high";
    await sender.setParameters(parameters).catch(() => {});
  }
}

// updateEffectiveSending shows what the camera actually sends under the
// profile line in Settings, so a participant can see whether a limit took
// effect: the active encoding with the largest frame (the top simulcast
// layer), from the camera sender alone (the shared stats loop mixes layers
// and the screen). Skipped while Settings is closed.
// Whether an outbound video stat belongs to the screen share sender rather
// than the camera: by the transceiver's mid, or by the sent track when the
// browser reports no mid.
function isScreenOutboundStat(stat, report, screenMid) {
  if (!screenSender) return false;
  if (screenMid != null && stat.mid != null) return stat.mid === screenMid;
  const source = stat.mediaSourceId ? report?.get?.(stat.mediaSourceId) : null;
  return Boolean(source && localScreenTrack && source.trackIdentifier === localScreenTrack.id);
}

// What this participant uploads right now, for the People panel and the
// publish report in network_state: each stream it sends with the profile in
// force and the measured rate (null until two samples exist). The frame
// sizes are what the encoders send, falling back to the profile's.
function currentLocalPublishStats({ cameraKbps, screenKbps, audioKbps, cameraFrame, screenFrame }) {
  const stats = { camera: null, screen: null, audio: null };
  const cameraSending = Boolean(localCameraTrack && cameraSender) && cameraRequested && !videoSuspended && !audioOnly?.checked;
  const screenSending = Boolean(screenStream && localScreenTrack && screenSender) && !videoSuspended;
  const audioTrack = localStream?.getAudioTracks().find((track) => track.readyState === "live" && track.enabled);
  // The camera and the microphone are always reported once a profile pass
  // has run: a camera that is off and a muted microphone keep the profile
  // they would send with, marked off.
  const applied = lastAppliedCameraProfile;
  if (applied) {
    const frame = cameraSending ? cameraFrame : null;
    stats.camera = {
      profile: applied.name,
      auto: applied.auto === true,
      off: !cameraSending,
      width: frame?.width ?? applied.width,
      height: frame?.height ?? applied.height,
      fps: frame?.fps ?? applied.fps,
      targetKbps: Number.isFinite(applied.bitrate) ? applied.bitrate / 1000 : null,
      kbps: cameraSending ? cameraKbps : 0
    };
  }
  if (screenSending) {
    const adaptation = screenShareAdaptation?.state?.();
    const budget = adaptation?.maxBitrate;
    const settings = localScreenTrack.getSettings?.() || {};
    stats.screen = {
      width: screenFrame?.width ?? settings.width,
      height: screenFrame?.height ?? settings.height,
      fps: screenFrame?.fps ?? adaptation?.frameRate ?? settings.frameRate,
      targetKbps: Number.isFinite(budget) ? budget / 1000 : null,
      kbps: screenKbps
    };
  }
  if (applied || audioTrack) {
    stats.audio = {
      profile: selectedAudioUploadQuality === "auto" ? "" : selectedAudioUploadQuality,
      auto: selectedAudioUploadQuality === "auto",
      off: !audioTrack,
      targetKbps: Number.isFinite(lastAppliedAudioBitrate) ? lastAppliedAudioBitrate / 1000 : null,
      kbps: audioTrack ? audioKbps : 0
    };
  }
  return stats;
}

async function updateEffectiveSending() {
  if (!effectiveSending || !meeting.classList.contains("sidebar-open") || effectiveSending.offsetParent === null) return;
  const sender = cameraSender;
  const track = sender?.track;
  if (!track || track.readyState !== "live" || !track.enabled) {
    effectiveSending.textContent = "Sending: no camera";
    return;
  }
  let report;
  try {
    report = await sender.getStats();
  } catch (_) {
    return;
  }
  let best;
  report.forEach((stat) => {
    if (stat.type !== "outbound-rtp" || stat.kind !== "video" || stat.active === false) return;
    if (!(stat.frameWidth > 0)) return;
    if (!best || stat.frameWidth > best.frameWidth) best = stat;
  });
  if (!best) {
    effectiveSending.textContent = "Sending: camera starting";
    return;
  }
  const fps = Number.isFinite(best.framesPerSecond) ? Math.round(best.framesPerSecond) : "?";
  const reason = best.qualityLimitationReason && best.qualityLimitationReason !== "none"
    ? `, limited by ${best.qualityLimitationReason}`
    : "";
  effectiveSending.textContent = `Sending: ${best.frameWidth}x${best.frameHeight} @ ${fps} FPS${reason}`;
}

// isCaptureDownStep reports whether a profile targets a materially lower
// capture height than the track is running at. Down-steps skip live capture
// reconfiguration (the encoder's degradation preference handles them without
// stalling the track); up-steps and unknown states re-arm the constraints.
function isCaptureDownStep(videoTrack, targetHeight) {
  const settings = videoTrack?.getSettings?.();
  const currentHeight = Number(settings?.height) || 0;
  return currentHeight > 0 && targetHeight > 0 && targetHeight < currentHeight * 0.95;
}

profile.addEventListener("change", async () => {
  writeStoredValue("meeting.bandwidthProfile", profile.value);
  serverDefaultProfile = false;
  climbBackoff.reset();
  freezeMemory.reset();
  if (profile.value === "auto") {
    adaptationLevel = Math.min(adaptationLevel, automaticProfileCount - 1);
    poorSamples = 0;
    goodSamples = 0;
    steadyStreak = null;
    restoreCameraQualityBeforeFixed();
  } else if (usesCustomLimits(profile.value)) {
    adaptationLevel = activeLadder().length - 1;
    poorSamples = 0;
    goodSamples = 0;
    steadyStreak = null;
  } else {
    adaptationLevel = profiles.findIndex((item) => item.name === profile.value);
    poorSamples = 0;
    goodSamples = 0;
    steadyStreak = null;
    fillCameraCapsFromProfile(profiles[adaptationLevel]);
  }
  refreshCameraConstraints();
  await applyProfile(profile.value, peer, screenStream || localStream, { userInitiated: true });
});

// enterCustomProfile switches to Custom the way choosing it in the profile
// select does (setting the select's value from code fires no change event):
// stored, no server-default frame rate, fresh streaks, at the top step.
function enterCustomProfile() {
  // A limit changed under Custom stays Custom (adapting); from anywhere
  // else it leads to Custom fixed, which holds the limits as chosen until
  // Adapt to network is turned on.
  const next = profile.value === "custom" ? "custom" : "custom-fixed";
  profile.value = next;
  writeStoredValue("meeting.bandwidthProfile", next);
  serverDefaultProfile = false;
  climbBackoff.reset();
  freezeMemory.reset();
  poorSamples = 0;
  goodSamples = 0;
  adaptationLevel = activeLadder().length - 1;
}

// A fixed profile's frame rate and bitrate become the starting point of the
// camera ceilings, so switching to Custom afterwards starts from it.
function fillCameraCapsFromProfile(selected) {
  if (!selected) return;
  userVideoCaps.videoFps = videoQuality.nearestCapOption("videoFps", selected.fps);
  userVideoCaps.videoBitrate = videoQuality.nearestCapOption("videoBitrate", selected.bitrate);
  writeStoredValue("meeting.videoFpsCap", userVideoCaps.videoFps);
  writeStoredValue("meeting.videoBitrateCap", userVideoCaps.videoBitrate);
  // The resolution follows as well. A fixed quality is sent at its own size;
  // an older resolution choice left in the row would cap it below that, or
  // show a size that is not the one sent. A camera turned off stays off.
  const quality = videoQuality.cameraQualityForHeight(cameraQualityPresets, selected.height, maxCameraHeight());
  if (quality && selectedCameraQuality !== "off" && quality !== selectedCameraQuality) {
    // Only the participant's own choice is kept: a hop from one fixed
    // quality to another must not save the first one's size.
    if (!cameraQualityBeforeFixed) setCameraQualityBeforeFixed(selectedCameraQuality);
    selectedCameraQuality = quality;
    lastCameraQuality = quality;
    if (cameraQuality) cameraQuality.value = quality;
    writeStoredValue("meeting.cameraQuality", quality);
  }
  refreshVideoCapSelects();
}

function setCameraQualityBeforeFixed(value) {
  cameraQualityBeforeFixed = value;
  writeStoredValue("meeting.cameraQualityBeforeFixed", value);
}

// Back on Automatic, the resolution a fixed quality replaced returns. A
// camera turned off stays off and comes back on at it.
function restoreCameraQualityBeforeFixed() {
  const saved = cameraQualityBeforeFixed;
  if (!saved) return;
  setCameraQualityBeforeFixed("");
  lastCameraQuality = saved;
  if (selectedCameraQuality === "off" || selectedCameraQuality === saved) return;
  selectedCameraQuality = saved;
  if (cameraQuality) cameraQuality.value = saved;
  writeStoredValue("meeting.cameraQuality", saved);
}

// Resolution "Off" is saved across meetings, so the camera button turns the
// camera on at the last resolution instead of refusing over a setting the
// participant may not remember choosing.
function leaveCameraResolutionOff() {
  if (selectedCameraQuality !== "off") return;
  selectedCameraQuality = lastCameraQuality;
  if (cameraQuality) cameraQuality.value = lastCameraQuality;
  writeStoredValue("meeting.cameraQuality", lastCameraQuality);
  if (usesCustomLimits(profile.value)) adaptationLevel = activeLadder().length - 1;
  refreshCameraConstraints();
  showToast(`Camera resolution set to ${lastCameraQuality}`);
}

// The Settings selects show the stored ceilings; options above the server's
// limits are disabled once those limits are known (hostLimitsKnown).
function refreshVideoCapSelects() {
  for (const [select, kind] of videoCapSelects) {
    if (!select) continue;
    for (const option of select.options) {
      const allowed = !hostLimitsKnown || videoQuality.optionAllowed(kind, option.value, hostLimits);
      option.disabled = !allowed;
      option.textContent = optionSourceText(option) + (allowed ? "" : " (server limit)");
    }
    select.value = userVideoCaps[kind];
  }
  if (receiveQualitySelect) receiveQualitySelect.value = receiveQualityCap;
  refreshQualityOptionLimits();
}

// The camera preset in force for a quality: the chosen one, or the server's
// maximum resolution when the choice is above it. Undefined for "off".
function limitedCameraPreset(quality) {
  if (quality === "auto") {
    const maxHeight = maxCameraHeight();
    return Object.values(cameraQualityPresets).find((item) => item.height <= maxHeight) ||
      cameraQualityPresets["240p"];
  }
  const preset = cameraQualityPresets[quality];
  const limit = cameraQualityPresets[hostLimits.maxCameraQuality];
  return preset && limit && preset.height > limit.height ? limit : preset;
}

// The server's resolution and screen share limits and its starting values,
// from /config and from a config_update. A key the server does not send (an
// older server) leaves the setting as it was.
function noteServerMediaSettings(source) {
  if (cameraQualityPresets[source.max_camera_quality]) hostLimits.maxCameraQuality = source.max_camera_quality;
  if (Number.isFinite(source.max_screen_fps) && source.max_screen_fps > 0) hostLimits.maxScreenFPS = source.max_screen_fps;
  if (Number.isFinite(source.max_screen_bitrate) && source.max_screen_bitrate > 0) {
    hostLimits.maxScreenBitrate = source.max_screen_bitrate;
  }
  if (cameraQualityPresets[source.default_camera_quality]) hostDefaults.cameraQuality = source.default_camera_quality;
  // The default frame rate and audio bitrate can change from the admin page
  // while a meeting runs, so a config_update carries them too.
  if (Number.isFinite(source.default_video_fps) && source.default_video_fps > 0) hostDefaults.videoFPS = source.default_video_fps;
  if (Number.isFinite(source.default_audio_bitrate) && source.default_audio_bitrate > 0) {
    hostDefaults.audioBitrate = source.default_audio_bitrate;
  }
  for (const [key, name] of [
    ["default_video_bitrate", "videoBitrate"],
    ["default_screen_fps", "screenFPS"],
    ["default_screen_bitrate", "screenBitrate"]
  ]) {
    if (Number.isFinite(source[key]) && source[key] >= 0) hostDefaults[name] = source[key];
  }
}

// A starting value from the server applies only where the participant has
// never chosen: a saved choice always wins, and so does a camera turned off.
function applyServerDefaultChoices() {
  if (hostDefaults.cameraQuality && selectedCameraQuality !== "off" && readStoredValue("meeting.cameraQuality") === null) {
    selectedCameraQuality = hostDefaults.cameraQuality;
    lastCameraQuality = selectedCameraQuality;
    if (cameraQuality) cameraQuality.value = selectedCameraQuality;
  }
  for (const [kind, value] of [
    ["videoBitrate", hostDefaults.videoBitrate],
    ["screenFps", hostDefaults.screenFPS],
    ["screenBitrate", hostDefaults.screenBitrate]
  ]) {
    if (readStoredValue(videoCapStorageKeys[kind]) !== null) continue;
    userVideoCaps[kind] = value > 0 ? videoQuality.nearestCapOption(kind, value) : "auto";
  }
}

// A choice the server's limits rule out stays listed, but disabled and
// marked, so the row shows why it cannot be picked.
function markServerLimit(option, allowed) {
  option.disabled = !allowed;
  option.textContent = optionSourceText(option) + (allowed ? "" : " (server limit)");
}

// A row whose kept choice the server's limits now rule out names what is sent
// instead, so it does not claim "Ultra" while High goes out. "" otherwise.
function serverLimitedRowLabel(select) {
  const chosen = select?.selectedOptions[0];
  if (!hostLimitsKnown || !chosen?.disabled) return "";
  const optionText = optionSourceText;
  let chosenText = chosen.textContent;
  let inForce = "";
  if (select === profile) {
    const top = profiles[hostMaxProfileIndex()]?.name;
    inForce = optionText([...profile.options].find((option) => option.value === top));
  } else if (select === cameraQuality) {
    inForce = optionText([...cameraQuality.options].find((option) => !option.disabled && cameraQualityPresets[option.value]));
  } else if (select === audioUploadQuality) {
    // "Max", not "Max · 32 kB/s": the second rate would push "(server limit)"
    // out of the row.
    chosenText = chosenText.split(" · ")[0];
    inForce = hostLimits.maxAudioBitrate > 0 ? videoQuality.formatDataRate(hostLimits.maxAudioBitrate) : "";
  } else {
    const kind = videoCapSelects.find(([capSelect]) => capSelect === select)?.[1];
    const bitrate = kind === "videoBitrate" || kind === "screenBitrate";
    const screen = kind === "screenFps" || kind === "screenBitrate";
    const limits = bitrate ? [hostLimits.maxVideoBitrate, screen && hostLimits.maxScreenBitrate] :
      [hostLimits.maxVideoFPS, screen && hostLimits.maxScreenFPS];
    const limit = Math.min(...limits.filter((value) => value > 0));
    if (kind && Number.isFinite(limit)) inForce = bitrate ? videoQuality.formatDataRate(limit) : `${limit} FPS`;
  }
  return videoQuality.serverLimitedLabel(chosenText, inForce);
}

// The tallest camera picture the server allows: its maximum video quality's
// height, and its maximum camera resolution when it sets one.
function maxCameraHeight() {
  const limitProfile = profiles[hostMaxProfileIndex()];
  const qualityHeight = limitProfile ? limitProfile.height : Infinity;
  const resolutionHeight = cameraQualityPresets[hostLimits.maxCameraQuality]?.height ?? Infinity;
  return Math.min(qualityHeight, resolutionHeight);
}

// Upload quality, resolution and audio upload quality follow the server's
// limits the way the frame-rate and bitrate rows do. Automatic, Custom and
// Off are never limited: they resolve under the limits by themselves.
function refreshQualityOptionLimits() {
  const maxIndex = hostMaxProfileIndex();
  for (const option of profile.options) {
    const index = profiles.findIndex((item) => item.name === option.value);
    markServerLimit(option, !hostLimitsKnown || index < 0 || maxIndex < 0 || index <= maxIndex);
  }
  const maxHeight = maxCameraHeight();
  for (const option of cameraQuality?.options || []) {
    const preset = cameraQualityPresets[option.value];
    markServerLimit(option, !hostLimitsKnown || !preset || preset.height <= maxHeight);
  }
  const maxAudio = Number(hostLimits.maxAudioBitrate);
  for (const option of audioUploadQuality?.options || []) {
    const bitrate = audioUploadQualityBitrates[option.value];
    markServerLimit(option, !hostLimitsKnown || !(bitrate > 0) || !(maxAudio > 0) || bitrate <= maxAudio);
  }
  refreshUploadEstimates();
  // The phone sliders stop at the new limit.
  syncProfileSlider?.();
  syncAudioQualitySlider?.();
}

// What an upload quality sends at most, video and audio together, under the
// server's limits. Automatic and Custom adapt below it.
function uploadEstimate(value) {
  const total = (step) => Math.min(step.bitrate, hostLimits.maxVideoBitrate) +
    resolveAudioUploadBitrate(selectedAudioUploadQuality, step.audioBitrate, hostLimits.maxAudioBitrate);
  if (value === "auto") {
    const maxIndex = hostMaxProfileIndex();
    const top = profiles[Math.min(automaticProfileCount - 1, maxIndex >= 0 ? maxIndex : automaticProfileCount - 1)];
    return top ? { bitrate: total(top), adaptive: true } : null;
  }
  if (usesCustomLimits(value)) {
    const top = customTopProfile();
    return top ? { bitrate: total(top), adaptive: value === "custom" } : null;
  }
  const step = profiles.find((item) => item.name === value);
  return step ? { bitrate: total(step), adaptive: false } : null;
}

// Each upload quality carries that figure as its option title, which the row
// shows beside the option's name. A choice the server rules out keeps its
// "server limit" mark in that place.
function refreshUploadEstimates() {
  for (const option of profile.options) {
    const estimate = option.disabled ? null : uploadEstimate(option.value);
    const title = estimate ? videoQuality.uploadEstimateLabel(estimate.bitrate, estimate.adaptive) : "";
    if (option.title !== title) option.title = title;
  }
}

// The server's limits arrived or changed: the Custom ladder and the select
// options follow them.
// toTop: the first real limits (/config) replace the client's placeholders,
// under which a stored Custom profile was restored, so Custom starts at its
// real top. A later config_update only keeps the level inside the ladder.
function videoLimitsChanged({ toTop = false } = {}) {
  hostLimitsKnown = true;
  if (usesCustomLimits(profile.value)) {
    const top = activeLadder().length - 1;
    adaptationLevel = toTop ? top : Math.min(adaptationLevel, top);
  }
  refreshCameraConstraints();
  refreshVideoCapSelects();
}

const videoCapStorageKeys = {
  videoFps: "meeting.videoFpsCap",
  videoBitrate: "meeting.videoBitrateCap",
  screenFps: "meeting.screenFpsCap",
  screenBitrate: "meeting.screenBitrateCap"
};
for (const [select, kind] of videoCapSelects) {
  select?.addEventListener("change", async () => {
    const previousCap = videoQuality.capNumber(kind, userVideoCaps[kind]) ?? Infinity;
    userVideoCaps[kind] = videoQuality.normalizeCap(kind, select.value);
    const raised = (videoQuality.capNumber(kind, userVideoCaps[kind]) ?? Infinity) > previousCap;
    writeStoredValue(videoCapStorageKeys[kind], userVideoCaps[kind]);
    const screenCap = kind === "screenFps" || kind === "screenBitrate";
    if (!screenCap) {
      enterCustomProfile();
      refreshCameraConstraints();
    }
    await applyProfile(profile.value, peer, screenStream || localStream, {
      userInitiated: true,
      resetScreenAdaptation: screenCap && raised
    });
    showToast(screenCap ? "Screen share limit updated" : "Custom video limits applied");
  });
}

receiveQualitySelect?.addEventListener("change", () => {
  receiveQualityCap = videoQuality.normalizeCap("receive", receiveQualitySelect.value);
  writeStoredValue("meeting.receiveQuality", receiveQualityCap);
  // Lowering applies at once; raising lets the layer climb on good samples.
  setCameraLayer(cameraLayer);
  showToast(receiveQualityCap === "auto" ? "Incoming video quality is automatic" : `Incoming video capped at ${receiveQualityCap}`);
});

cameraQuality?.addEventListener("change", async () => {
  const value = cameraQualityOptions.includes(cameraQuality.value) ? cameraQuality.value : "360p";
  selectedCameraQuality = value;
  if (value !== "off") {
    lastCameraQuality = value;
    // A resolution chosen by hand is the one Automatic keeps.
    setCameraQualityBeforeFixed("");
    // Choosing a resolution is choosing a limit, like Frame rate and Max
    // bitrate: Upload quality becomes Custom (Custom fixed stays fixed).
    enterCustomProfile();
  }
  if (usesCustomLimits(profile.value)) adaptationLevel = activeLadder().length - 1;
  refreshCameraConstraints();
  writeStoredValue("meeting.cameraQuality", value);
  if (value === "off") {
    await requestCameraState(false, { force: true });
  } else if (!screenStream && cameraRequested) {
    await setVideoSending(true);
  }
  await applyProfile(profile.value, peer, screenStream || localStream, { userInitiated: true });
  showToast(value === "off" ? "Camera turned off" : `Camera quality set to ${value}`);
});

// The audio upload quality changes only the audio senders' bitrate cap: the
// video ladder, its streaks and the camera capture stay as they are.
audioUploadQuality?.addEventListener("change", async () => {
  const value = isAudioUploadQuality(audioUploadQuality.value) ? audioUploadQuality.value : "auto";
  selectedAudioUploadQuality = value;
  writeStoredValue("meeting.audioUploadQuality", value);
  await applyProfile(profile.value, peer, screenStream || localStream, { audioOnly: true });
});

function addParticipant(participant) {
  const existing = participantElements.get(participant.id);
  if (existing) {
    const removalTimer = participantRemovalTimers.get(participant.id);
    if (removalTimer) {
      clearTimeout(removalTimer);
      participantRemovalTimers.delete(participant.id);
      if (participantMenuOwner?.participantID === participant.id) closeParticipantMenu(false);
      existing.item.classList.remove("is-disconnected");
      existing.item.dataset.connection = "connected";
      // The resumed session's hand is the server's, as for a new tile.
      existing.item.dataset.handRaised = String(participant.raised_hand === true || participant.raisedHand === true);
      existing.item.dataset.handOrder = String(Number(participant.hand_order ?? participant.handOrder) || 0);
      existing.item.dataset.camera = "unknown";
      existing.item.dataset.mic = "unknown";
      existing.video.srcObject = null;
      existing.audio.srcObject = null;
      existing.item.dataset.receiveVideo = "false";
      existing.item.dataset.videoFit = "cover";
      existing.video.hidden = true;
      existing.avatar.hidden = false;
      existing.pausedChip.hidden = true;
      // The tile keeps the badge, stall chip and sample streaks of the session
      // that left. Reset them through the normal setters: setParticipantQuality
      // returns early when dataset.quality already matches, so it must be the
      // one that writes "unknown" (dataset, classes and aria), not a bare hidden.
      const reset = tileReuseResetPlan({
        pinnedBeforeLeave: pinnedBeforeLeave.has(participant.id),
        pinnedNow: pinnedParticipantIDs.includes(participant.id)
      });
      pinnedBeforeLeave.delete(participant.id);
      // The per-sender camera cap of the session that left must not carry over
      // either: the rejoined sender starts from the global layer.
      delete cameraSenderLayers[participant.id];
      delete cameraSenderLayerState[participant.id];
      setParticipantQuality(existing, reset.quality);
      setVideoStalled(existing, reset.videoStalled);
      if (reset.clearDecodeProgress) cameraDecodeProgress.delete(participant.id);
      if (reset.clearQualitySamples) participantQualitySamples.delete(participant.id);
      existing.menuTrigger.setAttribute("aria-expanded", "false");
      updateRaisedHandsUI();
      updateParticipantTileState(existing);
      updateParticipantAriaLabel(existing);
      updateParticipantCount();
      // A quick rejoin keeps the pin the leave dropped, as long as the user has
      // not changed the pins meanwhile (the plan above checked that). The
      // automatic 1:1 spotlight may have pinned it again in
      // updateParticipantCount; setPinnedParticipant toggles, so skip it then.
      if (reset.restorePin && !pinnedParticipantIDs.includes(participant.id)) {
        setPinnedParticipant(participant.id);
      }
    }
    if (localParticipantID) updateParticipantPagination();
    return;
  }
  const item = document.createElement("li");
  item.className = "participant-tile";
  item.tabIndex = 0;
  if (participant.id === localParticipantID) item.classList.add("is-local");
  item.dataset.participantId = participant.id;
  item.dataset.connection = "connected";
  item.dataset.sharing = "false";
  item.dataset.camera = "unknown";
  item.dataset.quality = "unknown";
  item.dataset.handRaised = String(participant.raised_hand === true || participant.raisedHand === true);
  item.dataset.handOrder = String(Number(participant.hand_order ?? participant.handOrder) || 0);
  item.dataset.debugPoorConnection = String(participant.debugPoorConnection === true);
  const avatarSeed = hashName(participant.name);
  item.style.setProperty("--avatar-angle", `${120 + avatarSeed % 121}deg`);
  const avatar = document.createElement("span");
  avatar.className = "participant-avatar";
  avatar.textContent = initialsFor(participant.name);
  avatar.setAttribute("aria-hidden", "true");
  const name = document.createElement("strong");
  name.className = "participant-name";
  name.textContent = participant.name;
  name.title = participant.name;
  window.SlowMeetI18n?.protect?.(participant.name);
  const youBadge = document.createElement("span");
  youBadge.className = "participant-you";
  youBadge.textContent = "You";
  youBadge.hidden = participant.id !== localParticipantID;
  const menuTrigger = document.createElement("button");
  menuTrigger.type = "button";
  menuTrigger.className = "participant-menu-trigger";
  menuTrigger.dataset.participantId = participant.id;
  menuTrigger.setAttribute("aria-haspopup", "menu");
  menuTrigger.setAttribute("aria-expanded", "false");
  menuTrigger.setAttribute("aria-label", `${participant.name} participant actions`);
  menuTrigger.title = `Participant actions for ${participant.name}`;
  menuTrigger.innerHTML = '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><circle cx="5" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="19" cy="12" r="1.5"/></svg>';
  const meta = document.createElement("div");
  meta.className = "participant-meta";
  const videoStage = document.createElement("div");
  videoStage.className = "participant-video";
  const pausedChip = document.createElement("span");
  pausedChip.className = "participant-video-paused";
  pausedChip.hidden = true;
  pausedChip.setAttribute("role", "status");
  pausedChip.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="4" y="3" width="16" height="18" rx="2"/><path d="M9 8v8M15 8v8"/></svg><span>Low bandwidth</span>';
  const stalledChip = document.createElement("span");
  stalledChip.className = "participant-video-stalled";
  stalledChip.hidden = true;
  stalledChip.setAttribute("role", "status");
  stalledChip.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 12a9 9 0 1 0 3-6.7"/><path d="M3 4v5h5"/></svg><span>Video stalled</span>';
  const quality = document.createElement("span");
  quality.className = "participant-quality";
  quality.hidden = true;
  quality.setAttribute("role", "img");
  quality.setAttribute("aria-label", `${participant.name} connection quality: unknown`);
  quality.title = "Connection quality: unknown";
  const handIndicator = document.createElement("span");
  handIndicator.className = "participant-hand-indicator";
  handIndicator.hidden = item.dataset.handRaised !== "true";
  handIndicator.setAttribute("role", "img");
  handIndicator.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 11V6a1.5 1.5 0 0 1 3 0v4V4.5a1.5 1.5 0 0 1 3 0V10V5.5a1.5 1.5 0 0 1 3 0V11V8a1.5 1.5 0 0 1 3 0v6.5c0 3.6-2.4 6-6 6h-1.5c-2.3 0-4.2-1.1-5.5-3L3.5 14a1.5 1.5 0 0 1 2.5-1.6Z"/></svg>';
  const handOrder = document.createElement("span");
  handOrder.className = "participant-hand-order";
  handOrder.hidden = true;
  const state = document.createElement("span");
  state.className = "participant-state";
  state.hidden = true;
  state.setAttribute("role", "status");
  const shareLabel = document.createElement("span");
  // For screen readers only: the picture itself shows that this is a screen.
  shareLabel.className = "sr-only";
  shareLabel.hidden = true;
  shareLabel.textContent = "Screen sharing";
  const video = document.createElement("video");
  const screenVideo = document.createElement("video");
  const audio = document.createElement("audio");
  const micIndicator = document.createElement("span");
  micIndicator.className = "participant-mic is-off";
  micIndicator.hidden = true;
  micIndicator.setAttribute("role", "img");
  micIndicator.setAttribute("aria-label", `${participant.name}: microphone status unknown`);
  micIndicator.title = "Microphone status unknown";
  micIndicator.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="8" y="3" width="8" height="12" rx="4"/><path d="M5 11a7 7 0 0 0 14 0M12 18v3M9 21h6"/></svg>';
  video.playsInline = true;
  video.hidden = true;
  video.className = "camera-video";
  item.dataset.videoFit = "cover";
  // "resize" fires on the first frame and on every resolution or orientation
  // change (a simulcast layer switch, a phone rotated); the element lives as
  // long as the tile, across re-joins and track rebinds.
  const refreshVideoFit = () => updateCameraVideoFit(participantElements.get(participant.id));
  video.addEventListener("loadedmetadata", refreshVideoFit);
  video.addEventListener("resize", refreshVideoFit);
  screenVideo.playsInline = true;
  screenVideo.hidden = true;
  screenVideo.className = "screen-video";
  meta.append(name, youBadge, micIndicator);
  handIndicator.append(handOrder);
  videoStage.append(avatar, video, pausedChip, stalledChip, quality, handIndicator);
  videoStage.insertBefore(screenVideo, pausedChip);
  videoStage.append(state, shareLabel, meta);
  videoStage.append(menuTrigger);
  item.append(videoStage, audio);
  participants.append(item);
  participantOrder.push(participant.id);
  participantElements.set(participant.id, {
    item, name, youBadge, video, cameraVideo: video, screenVideo, audio, micIndicator, avatar, pausedChip, stalledChip, quality, state, shareLabel, menuTrigger, handIndicator, handOrder,
    trackIDs: new Set()
  });
  item.dataset.mic = "unknown";
  tileFitObserver?.observe(item);
  setParticipantQuality(participantElements.get(participant.id), participant.debugPoorConnection ? "poor" : "unknown");
  updateParticipantTileState(participantElements.get(participant.id));
  updateParticipantAriaLabel(participantElements.get(participant.id));
  updateRaisedHandsUI();
  updateParticipantCount();
  updateScreenShareUI();
  if (localParticipantID) updateParticipantPagination();
}

function setParticipantHandState(participantID, raised, order = 0) {
  const element = participantElements.get(participantID);
  if (!element) return;
  element.item.dataset.handRaised = String(raised);
  element.item.dataset.handOrder = raised ? String(Number(order) || 0) : "0";
  updateRaisedHandsUI();
  renderPeopleList();
}

function updateMediaState(message) {
  const element = participantElements.get(message.participant_id);
  if (!element) return;
  const audioOn = message.audio_enabled !== false;
  const videoOn = message.video_enabled !== false;
  const videoPaused = !videoOn && message.video_paused === true;
  if (message.participant_id !== localParticipantID) {
    const facing = cameraFlip.cameraFacing(message.video_facing);
    if (element.cameraFacing !== facing) {
      element.cameraFacing = facing;
      updateVideoOrientation(message.participant_id);
    }
  }
  element.item.dataset.mic = audioOn ? "on" : "off";
  const cameraState = videoOn ? "on" : (videoPaused ? "paused" : "off");
  if (element.item.dataset.camera !== cameraState) {
    element.item.dataset.camera = cameraState;
    requestParticipantLayout();
  }
  if (!videoOn) setVideoStalled(element, false);
  updateParticipantVideoVisibility(element);
  element.pausedChip.hidden = !videoPaused;
  element.micIndicator.hidden = audioOn;
  element.micIndicator.classList.toggle("is-on", audioOn);
  element.micIndicator.classList.toggle("is-off", !audioOn);
  const micIcon = audioOn ? micOnIconMarkup : micOffIconMarkup;
  if (micIndicatorIcons.get(element.micIndicator) !== micIcon) {
    micIndicatorIcons.set(element.micIndicator, micIcon);
    element.micIndicator.innerHTML = micIcon;
  }
  const cameraStatus = videoPaused ? "paused for low bandwidth" : (videoOn ? "on" : "off");
  const micLabel = `${element.name.textContent}: microphone ${audioOn ? "on" : "off"}; camera ${cameraStatus}`;
  if (!pageAttributeIs(element.micIndicator, "aria-label", micLabel)) {
    element.micIndicator.setAttribute("aria-label", micLabel);
  }
  const micTitle = `Microphone ${audioOn ? "on" : "off"} · Camera ${cameraStatus}`;
  if (!pageAttributeIs(element.micIndicator, "title", micTitle)) element.micIndicator.title = micTitle;
  updateParticipantTileState(element);
  updateParticipantAriaLabel(element);
  renderPeopleList();
}

function sendMediaState() {
  const audioTrack = localStream?.getAudioTracks()[0];
  const audioEnabled = audioTrack?.enabled === true && audioTrack.readyState !== "ended";
  const videoTrack = localCameraTrack;
  const videoEnabled = !audioOnly?.checked && videoTrack?.enabled === true &&
    cameraRequested && !videoSuspended;
  const videoPaused = !audioOnly?.checked && videoSuspendedAutomatically;
  const videoFacing = localCameraFacing();
  const message = {
    version: 1, type: "media_state", participant_id: localParticipantID,
    audio_enabled: audioEnabled, video_enabled: videoEnabled, video_paused: videoPaused,
    // Lets everyone else show a back camera unmirrored. Omitted when the
    // camera does not say which way it faces (desktop webcams).
    ...(videoFacing ? { video_facing: videoFacing } : {})
  };
  updateMediaState(message);
  if (socket?.readyState === WebSocket.OPEN && localParticipantID) {
    socket.send(JSON.stringify(message));
  }
}

// The server accepts at most this many camera_layers entries (protocol.go
// MaxCameraLayerOverrides), each for a camera it is subscribed to. A sender
// past the cap follows the global layer.
const maxCameraLayerOverrides = 16;

// cameraLayerOverridesFor returns the per-sender layers for the subscribed
// cameras in participantIDs (sorted, so the payload is stable), or null when
// none differ from the global layer.
function cameraLayerOverridesFor(participantIDs) {
  const layers = {};
  let count = 0;
  for (const id of participantIDs) {
    if (count >= maxCameraLayerOverrides) break;
    const layer = cameraSenderLayers[id];
    if (typeof layer !== "string") continue;
    layers[id] = layer;
    count += 1;
  }
  return count > 0 ? layers : null;
}

let lastVideoSubscriptionSocket;
let lastVideoSubscriptionPayload;
let lastVideoSubscriptionSentAt = 0;
function sendVideoSubscriptions(cameraParticipantIDs) {
  if (socket?.readyState !== WebSocket.OPEN || !localParticipantID) return;
  // Cameras shed for this download stay out of every subscription update,
  // pagination's included.
  const participantIDs = [...new Set(cameraParticipantIDs)].filter((id) => !incomingShedCameraIDs.has(id)).sort();
  const message = {
    version: 1,
    type: "set_video_subscriptions",
    camera_participant_ids: participantIDs
  };
  if (simulcastEnabled) message.camera_layer = cameraLayer;
  // The incoming cap also covers the direct "medium" resets on a new
  // connection, which bypass setCameraLayer.
  if (message.camera_layer) message.camera_layer = clampCameraLayer(message.camera_layer, receiveQualityCap);
  const cameraLayers = cameraLayerOverridesFor(participantIDs);
  if (cameraLayers) message.camera_layers = cameraLayers;
  const payload = JSON.stringify(message);
  // The server silently drops subscription updates over its rate limit, so an
  // identical payload is only skipped when it was sent recently.
  if (socket === lastVideoSubscriptionSocket && payload === lastVideoSubscriptionPayload &&
    Date.now() - lastVideoSubscriptionSentAt < 10000) return;
  socket.send(payload);
  lastVideoSubscriptionSocket = socket;
  lastVideoSubscriptionPayload = payload;
  lastVideoSubscriptionSentAt = Date.now();
}

function sendHandState(raised) {
  if (socket?.readyState !== WebSocket.OPEN || !localParticipantID) {
    showToast("Hand raising is unavailable while the meeting reconnects.", "warning");
    return;
  }
  pendingHandState = raised;
  updateRaisedHandsUI();
  try {
    socket.send(JSON.stringify({
      version: 1,
      type: "hand_state",
      participant_id: localParticipantID,
      hand_raised: raised
    }));
  } catch (_) {
    pendingHandState = undefined;
    updateRaisedHandsUI();
    showToast("Could not update your raised-hand state. Try again.", "warning");
    return;
  }
  // If the server echo is lost, the button must not stay disabled forever.
  clearTimeout(handStatePendingTimer);
  handStatePendingTimer = setTimeout(() => {
    handStatePendingTimer = undefined;
    if (pendingHandState !== undefined) {
      pendingHandState = undefined;
      updateRaisedHandsUI();
    }
  }, handStatePendingTimeout);
}

async function setVideoSending(enabled, automatic = false) {
  const sendingEnabled = enabled && !audioOnly?.checked;
  videoSuspended = !sendingEnabled;
  videoSuspendedAutomatically = !sendingEnabled && automatic && !audioOnly?.checked;
  await setSenderEncodingActive(cameraSender, sendingEnabled && cameraRequested);
  await setSenderEncodingActive(screenSender, sendingEnabled);
  if (localCameraTrack) localCameraTrack.enabled = sendingEnabled && cameraRequested;
  if (localScreenTrack) localScreenTrack.enabled = sendingEnabled;
  setLocalMediaControls();
  if (!sendingEnabled && automatic) setConnection("poor", "Unstable connection");
  sendMediaState();
}

// The pause and resume write joins the profile pass's serialized chain: both
// read-modify-write the camera's encodings, and a resume that read the
// capture size before a profile change applied could otherwise land last and
// switch off a simulcast layer the profile pass had just enabled.
function setSenderEncodingActive(sender, enabled) {
  if (!sender) return Promise.resolve(true);
  const run = () => writeSenderEncodingActive(sender, enabled);
  senderParameterChain = senderParameterChain.then(run, run);
  return senderParameterChain;
}

// Chrome applies a remote description's simulcast pause marks (`~rid`) to
// the sender's encodings on every renegotiation, so the SDP, not this
// client, would decide which camera layers run: a layer paused when the
// camera was first offered was switched off again by each later offer, and
// one switched on by a renegotiation could undo the protect-audio pause
// (B12). After each negotiation the camera's layers are put back to what the
// client wants: the planned layers while it sends, none while it is paused.
function reconcileCameraSimulcast(targetPeer) {
  if (!simulcastEnabled || !cameraSender || cameraSenderPeer !== targetPeer) return Promise.resolve();
  const run = async () => {
    const sender = cameraSender;
    if (!sender?.track || cameraSenderPeer !== targetPeer) return;
    const parameters = sender.getParameters();
    if (!parameters.encodings || parameters.encodings.length < 3) return;
    const settings = sender.track.getSettings?.() || {};
    const changed = fitCameraSimulcastEncodings(parameters.encodings, {
      ...cameraSimulcastFit,
      width: settings.width,
      height: settings.height,
      sending: cameraRequested && !videoSuspended,
      fallback: cameraSimulcastFit
    });
    if (changed) await sender.setParameters(parameters).catch(() => {});
  };
  senderParameterChain = senderParameterChain.then(run, run);
  return senderParameterChain;
}

async function writeSenderEncodingActive(sender, enabled) {
  const parameters = sender.getParameters();
  parameters.encodings = parameters.encodings?.length ? parameters.encodings : [{}];
  // Every encoding must flip: a simulcast camera carries three, and pausing
  // only the first leaves the medium and high layers streaming — the
  // protect-audio pause would recover a fraction of the uplink exactly when
  // it matters most.
  // A simulcast camera resumes only the layers its capture supports
  // (planCameraSimulcast), each at its planned scale and bitrate; the others
  // stay off.
  if (sender === cameraSender && simulcastEnabled && parameters.encodings.length >= 3) {
    const settings = sender.track?.getSettings?.() || {};
    fitCameraSimulcastEncodings(parameters.encodings, {
      ...cameraSimulcastFit,
      width: settings.width,
      height: settings.height,
      sending: enabled,
      fallback: cameraSimulcastFit
    });
  } else {
    parameters.encodings.forEach((encoding) => {
      encoding.active = enabled;
    });
  }
  try {
    await sender.setParameters(parameters);
    return true;
  } catch (_) {
    return false;
  }
}

async function setVideoSenderActive(enabled) {
  await setSenderEncodingActive(cameraSender, enabled && cameraRequested);
  await setSenderEncodingActive(screenSender, enabled);
}

function setReceiveVideoControlLabel(button, enabled) {
  if (!button) return;
  const label = enabled ? "Incoming video" : "Incoming video off";
  const tooltip = enabled
    ? "Turn off video received by this device. Other participants can still see your camera."
    : "Turn on video received by this device.";
  const target = button.querySelector("[data-control-label]") || button.querySelector("span:not(.control-icon)");
  if (target) target.textContent = label;
  else button.textContent = label;
  updateControlLabel(button, enabled ? "Turn off incoming video" : "Turn on incoming video");
  // The CSS tooltip is sized for the toolbar; in the quick-action grid it ran
  // off the rail edge, and the title from updateControlLabel already explains.
  if (button.closest(".meeting-toolbar")) button.dataset.tooltip = tooltip;
  button.setAttribute("aria-pressed", String(enabled));
  button.dataset.receiveVideo = enabled ? "on" : "off";
}

function updateVideoTransceiverDirection(targetTransceiver = videoTransceiver) {
  if (!targetTransceiver) return;
  const cameraSharesTransceiver = cameraSender && cameraSenderPeer === peer &&
    cameraSender === targetTransceiver.sender;
  if (cameraSharesTransceiver) {
    targetTransceiver.direction = receiveVideoEnabled ? "sendrecv" : "sendonly";
    return;
  }
  if (targetTransceiver === videoTransceiver && (!cameraSender || cameraSenderPeer !== peer)) {
    targetTransceiver.direction = receiveVideoEnabled ? "sendrecv" : "sendonly";
    return;
  }
  targetTransceiver.direction = receiveVideoEnabled ? "recvonly" : "inactive";
}

function setMoreIncomingVideoState(enabled) {
  if (moreStateBadge) moreStateBadge.hidden = enabled;
  if (!more) return;
  updateControlLabel(more, moreButtonLabel(enabled));
  more.title = sidebarPanelShowing("settings")
    ? "Close meeting controls"
    : enabled ? "More controls" : "More controls. Incoming video is off";
}

function setReceiveVideo(enabled) {
  receiveVideoEnabled = enabled;
  const targetPeer = peer;
  const targetSocket = socket;
  const targetTransceiver = videoTransceiver;
  const generation = socketGeneration;
  if (targetPeer && targetTransceiver && isCurrentWebRTC(generation, targetPeer, targetSocket)) {
    updateVideoTransceiverDirection(targetTransceiver);
  }
  // The router offers subscription changes; a simultaneous browser offer can collide with it.
  updateParticipantPagination();
  setReceiveVideoControlLabel(receiveVideo, enabled);
  setReceiveVideoControlLabel(mobileReceiveVideo, enabled);
  receiveVideo.setAttribute("aria-pressed", String(enabled));
  setMoreIncomingVideoState(enabled);
  for (const [participantID, element] of participantElements) {
    if (participantID !== localParticipantID) updateParticipantVideoVisibility(element);
  }
  renderPeopleList();
  updateConnectionSummary(lastConnectionLevel || "connecting", pageText(networkLabel) || "Connecting");
  showToast(enabled ? "Incoming video is on for this device." : "Incoming video is off for this device.");
}

function updateScreenShareUI() {
  participantElements.forEach((element, participantID) => {
    const sharing = String(participantID === screenShareOwner);
    if (element.item.dataset.sharing !== sharing) element.item.dataset.sharing = sharing;
    const shareLabelHidden = participantID !== screenShareOwner;
    if (element.shareLabel && element.shareLabel.hidden !== shareLabelHidden) element.shareLabel.hidden = shareLabelHidden;
  });
  updateParticipantPagination();
  if (participants) {
    const sharingOwner = String(Boolean(screenShareOwner));
    if (participants.dataset.sharingOwner !== sharingOwner) participants.dataset.sharingOwner = sharingOwner;
    const sharingLocal = String(screenShareOwner === localParticipantID);
    if (participants.dataset.sharingLocal !== sharingLocal) participants.dataset.sharingLocal = sharingLocal;
  }
  meetingViewState.activeScreenShareId = screenShareOwner || (screenStream ? localParticipantID : null);
  participantElements.forEach((element) => updateParticipantVideoVisibility(element));
  renderMeetingLayout();
  const ownedByOther = Boolean(screenShareOwner && screenShareOwner !== localParticipantID);
  screen.hidden = !screenCaptureSupported;
  screen.disabled = !screenShareEnabled || !screenCaptureSupported || ownedByOther || Boolean(audioOnly?.checked);
  screen.setAttribute("aria-pressed", String(Boolean(screenStream)));
  const screenLabel = ownedByOther ? "In use" : screenStream ? "Stop sharing"
    : audioOnly?.checked && screenShareEnabled ? "Share screen: off while Protect audio is on" : "Share screen";
  updateControlLabel(screen, screenLabel);
  if (mobileScreen) {
    mobileScreen.hidden = screen.hidden;
    mobileScreen.disabled = screen.disabled;
    mobileScreen.setAttribute("aria-pressed", screen.getAttribute("aria-pressed"));
    // The tile keeps its icon; only its label changes.
    const mobileScreenLabel = mobileScreen.querySelector("[data-control-label]") || mobileScreen;
    mobileScreenLabel.textContent = ownedByOther ? "Screen share in use" : screenLabel;
  }
}

function requestScreenShare(active, mediaStreamID = "", mediaTrackID = "") {
  if (screenShareRequest) {
    return Promise.reject(new Error("screen share request already in progress"));
  }
  if (socket?.readyState !== WebSocket.OPEN || !localParticipantID) {
    return Promise.reject(new Error("signaling connection is unavailable"));
  }
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      if (!screenShareRequest) return;
      screenShareRequest = undefined;
      if (active && socket?.readyState === WebSocket.OPEN && localParticipantID) {
      socket.send(JSON.stringify({
        version: 1, type: "screen_share", participant_id: localParticipantID,
        screen_share_active: false, media_stream_id: "", media_track_id: ""
        }));
      }
      reject(new Error("screen share request timed out"));
    }, 5000);
    screenShareRequest = { active, resolve, reject, timer };
    socket?.send(JSON.stringify({
      version: 1, type: "screen_share", participant_id: localParticipantID,
      screen_share_active: active, media_stream_id: mediaStreamID, media_track_id: mediaTrackID
    }));
  });
}

async function toggleScreenShare() {
  if (screenShareStopPromise) return screenShareStopPromise;
  if (screenShareStartPromise) return screenShareStartPromise;
  if (screenStream) {
    return stopScreenShare();
  }
  if (screen.disabled || audioOnly?.checked || !peer || (screenShareOwner && screenShareOwner !== localParticipantID)) return;
  screenShareStartPromise = startScreenShare().then(async (restoreCamera) => {
    screenShareStartPromise = undefined;
    setLocalMediaControls();
    if (restoreCamera) await requestCameraState(true).catch(() => {});
  }, (error) => {
    screenShareStartPromise = undefined;
    setLocalMediaControls();
    throw error;
  });
  setLocalMediaControls();
  return screenShareStartPromise;
}

async function startScreenShare() {
  const sharePeer = peer;
  const generation = socketGeneration;
  // Sharing disables the camera first; remember that state so a failure after
  // the picker resolved can put the camera back the way the user had it.
  const cameraWasRequested = cameraRequested;
  const cameraCaptureWasLive = Boolean(localCameraTrack?.readyState === "live");
  try {
    screenStream = await navigator.mediaDevices.getDisplayMedia({ video: true });
    localScreenStream = screenStream;
    localScreenTrack = screenStream.getVideoTracks()[0];
    if (!localScreenTrack) throw new Error("screen capture is unavailable");
    localScreenTrack.contentHint = "detail";
    localScreenTrack.addEventListener("ended", () => {
      const stopAfterStart = () => stopScreenShare();
      if (screenShareStartPromise) screenShareStartPromise.then(stopAfterStart).catch(() => {});
      else stopAfterStart();
    }, { once: true });
    await requestCameraState(false, { force: Boolean(localCameraTrack) });
    await requestScreenShare(true, screenStream.id, localScreenTrack.id);
    if (generation !== socketGeneration || peer !== sharePeer) throw new Error("media connection changed");
    if (screenSender && screenSenderPeer === sharePeer &&
        typeof screenSender.setStreams === "function") {
      if (!(await setSenderEncodingActive(screenSender, false))) {
        throw new Error("screen sender could not be paused before restarting");
      }
      screenSender.setStreams(screenStream);
      await screenSender.replaceTrack(localScreenTrack);
    } else if (typeof sharePeer.addTransceiver === "function") {
      screenSender = sharePeer.addTransceiver(localScreenTrack, {
        direction: "sendonly",
        streams: [screenStream]
      }).sender;
      screenSenderPeer = sharePeer;
      await setSenderEncodingActive(screenSender, false);
    } else {
      screenSender = sharePeer.addTrack(localScreenTrack, screenStream);
      screenSenderPeer = sharePeer;
    }
    screenShareAdaptation = createScreenShareAdaptation(screenSender, {
      estimateKbps: () => connectionMetrics.availableOutgoingKbps
    });
    await applyProfile(profile.value, sharePeer, screenStream);
    await renegotiateLocalMedia();
    // A share the user asks for lifts an automatic pause, as turning the
    // camera on does; left on, it sent nothing until the pause recovered.
    if (videoSuspendedAutomatically) await setVideoSending(true);
    else await setVideoSenderActive(!videoSuspended);
    if (localScreenTrack.readyState === "ended") throw new Error("screen capture ended before sharing started");
    const local = participantElements.get(localParticipantID);
    if (local) local.screenVideo.srcObject = screenStream;
    setLocalVideoMirror(false);
    meetingViewState.activeScreenShareId = localParticipantID;
    sendMediaState();
    updateScreenShareUI();
  } catch (error) {
    const failedSender = screenSender;
    const failedSenderPeer = screenSenderPeer;
    const canReuseFailedSender = Boolean(failedSender && failedSenderPeer === sharePeer &&
      typeof failedSender.setStreams === "function");
    const failedTrack = localScreenTrack;
    const failedStream = screenStream;
    screenShareAdaptation?.stop();
    screenShareAdaptation = undefined;
    screenStream = undefined;
    localScreenStream = undefined;
    localScreenTrack = undefined;
    if (failedSender && failedSenderPeer) {
      if (canReuseFailedSender) {
        await setSenderEncodingActive(failedSender, false);
        await failedSender.replaceTrack(null).catch(() => {});
      } else {
        failedSenderPeer.removeTrack(failedSender);
        screenSender = undefined;
        screenSenderPeer = undefined;
        if (peer === failedSenderPeer) renegotiateLocalMedia().catch(() => {});
      }
    }
    failedTrack?.stop();
    failedStream?.getTracks().forEach((track) => track.stop());
    if (meetingViewState.activeScreenShareId === localParticipantID) {
      meetingViewState.activeScreenShareId = screenShareOwner || null;
    }
    if (socket?.readyState === WebSocket.OPEN && localParticipantID) {
      socket?.send(JSON.stringify({
        version: 1, type: "screen_share", participant_id: localParticipantID,
        screen_share_active: false, media_stream_id: "", media_track_id: ""
      }));
    }
    const local = participantElements.get(localParticipantID);
    if (local) local.screenVideo.srcObject = null;
    setLocalVideoMirror(true);
    updateScreenShareUI();
    if (error.name !== "NotAllowedError") showStatus(`Screen share unavailable: ${error.message}`);
    // The camera was disabled to make room for the share; a failed start must
    // not leave it off when the user had it on. The caller restores it once
    // the start promise has cleared, because requestCameraState refuses to
    // run while a share is starting.
    return cameraWasRequested && cameraCaptureWasLive && !cameraRequested &&
      !screenStream && error.name !== "NotAllowedError";
  }
}

async function stopScreenShare() {
  if (screenShareStopPromise) return screenShareStopPromise;
  const stream = screenStream;
  if (!stream) return;
  const sender = screenSender;
  const track = localScreenTrack;
  const senderPeer = screenSenderPeer || peer;
  const keepSender = Boolean(sender && senderPeer === screenSenderPeer &&
    typeof sender.setStreams === "function");
  const wasAutomaticallySuspended = videoSuspended && videoSuspendedAutomatically;
  screenStream = undefined;
  localScreenStream = undefined;
  localScreenTrack = undefined;
  screenShareAdaptation?.stop();
  screenShareAdaptation = undefined;
  screenShareStopPromise = (async () => {
    let negotiation;
    if (sender && senderPeer) {
      if (keepSender) {
        await setSenderEncodingActive(sender, false);
        await sender.replaceTrack(null).catch(() => {
          senderPeer.removeTrack(sender);
          screenSender = undefined;
          screenSenderPeer = undefined;
          if (peer === senderPeer) negotiation = renegotiateLocalMedia();
        });
      } else {
        senderPeer.removeTrack(sender);
        screenSender = undefined;
        screenSenderPeer = undefined;
        if (peer === senderPeer) negotiation = renegotiateLocalMedia();
      }
    }
    track?.stop();
    stream.getTracks().forEach((streamTrack) => streamTrack.stop());
    meetingViewState.activeScreenShareId = screenShareOwner === localParticipantID ? localParticipantID : null;
    if (socket?.readyState === WebSocket.OPEN && localParticipantID) {
      socket.send(JSON.stringify({
        version: 1, type: "screen_share", participant_id: localParticipantID,
        screen_share_active: false, media_stream_id: "", media_track_id: ""
      }));
    }
    const local = participantElements.get(localParticipantID);
    if (local) local.screenVideo.srcObject = null;
    setLocalVideoMirror(true);
    await setVideoSending(!videoSuspended, wasAutomaticallySuspended).catch(() => {});
    sendMediaState();
    updateScreenShareUI();
    negotiation?.catch(() => {
      showStatus("Screen share stopped; media renegotiation failed.");
    });
  })().finally(() => {
    screenShareStopPromise = undefined;
    setLocalMediaControls();
  });
  setLocalMediaControls();
  return screenShareStopPromise;
}

function isCurrentWebRTC(generation, currentPeer, currentSocket) {
  return generation === socketGeneration && peer === currentPeer && socket === currentSocket &&
    currentSocket.readyState === WebSocket.OPEN;
}

function handleWebRTCMessage(message, generation = socketGeneration) {
  if (message.type === "media_state") {
    updateMediaState(message);
    return;
  }
  if (message.type === "offer") {
    const currentPeer = peer;
    const currentSocket = socket;
    if (!currentPeer || !currentSocket || generation !== socketGeneration) return;
    const iceRestartOffer = hasNewRemoteICECredentials(currentPeer.remoteDescription, message.sdp);
    enqueuePeerNegotiation(async () => {
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
      const collided = currentPeer.signalingState === "have-local-offer";
      if (collided) {
        await currentPeer.setLocalDescription({ type: "rollback" });
        renegotiationQueue?.rollback();
      }
      await currentPeer.setRemoteDescription({ type: "offer", sdp: applyRemoteSDPChoices(message.sdp) });
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) throw new Error("stale WebRTC connection");
      remoteDescriptionSet = true;
      // One unusable queued candidate must not abort the whole flush: a
      // rejection here used to prevent the answer from ever being sent and
      // starve negotiation until the renegotiation watchdog reset the socket.
      await Promise.allSettled(pendingCandidates.splice(0).map((candidate) =>
        currentPeer.addIceCandidate(candidate).catch((error) => {
          console.warn("Dropping unusable queued ICE candidate", error);
        })));
      const answer = applyLocalSDPChoices(await currentPeer.createAnswer());
      await currentPeer.setLocalDescription(answer);
      reconcileCameraSimulcast(currentPeer);
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
      currentSocket.send(JSON.stringify({
        version: 1, type: "answer", sdp: currentPeer.localDescription.sdp
      }));
      if (iceRestartOffer) {
        methodSwitchSettled = true;
        relayRotation?.rotationSettled(Date.now());
        restartRequested = false;
        directDisconnectCounted = false;
        updatePeerConnectionUI(currentPeer, currentSocket, generation);
        scheduleIceRestartRetry(currentPeer, currentSocket, generation);
      }
      if (renegotiationQueue?.hasPending() && videoTransceiver) {
        updateVideoTransceiverDirection(videoTransceiver);
      }
      renegotiationQueue?.resume();
    }).catch(() => {
      renegotiationQueue?.resume();
      if (iceRestartOffer && isCurrentWebRTC(generation, currentPeer, currentSocket)) {
        relayRotation?.rotationFailed(Date.now());
        restartRequested = false;
        directDisconnectCounted = false;
        updatePeerConnectionUI(currentPeer, currentSocket, generation);
        scheduleIceRestartRetry(currentPeer, currentSocket, generation);
      }
    });
  }
  if (message.type === "answer") {
    const currentPeer = peer;
    const currentSocket = socket;
    if (!currentPeer || !currentSocket || generation !== socketGeneration) return;
    enqueuePeerNegotiation(async () => {
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
      if (currentPeer.signalingState !== "have-local-offer") {
        // A stray answer must not leave a queued renegotiation waiting for
        // its watchdog.
        renegotiationQueue?.fail(new Error("received an answer without a local offer"));
        return;
      }
      await currentPeer.setRemoteDescription({ type: "answer", sdp: applyRemoteSDPChoices(message.sdp) });
      reconcileCameraSimulcast(currentPeer);
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) throw new Error("stale WebRTC connection");
      remoteDescriptionSet = true;
      await Promise.allSettled(pendingCandidates.splice(0).map((candidate) =>
        currentPeer.addIceCandidate(candidate).catch((error) => {
          console.warn("Dropping unusable queued ICE candidate", error);
        })));
      renegotiationQueue?.answer();
    }).catch((error) => {
      renegotiationQueue?.fail(error);
    });
  }
  if (message.type === "candidate") {
    const candidate = {
      candidate: message.candidate,
      sdpMid: message.sdp_mid,
      sdpMLineIndex: message.sdp_mline_index
    };
    const currentPeer = peer;
    const currentSocket = socket;
    if (!currentPeer || !currentSocket || generation !== socketGeneration) return;
    enqueuePeerNegotiation(async () => {
      if (!isCurrentWebRTC(generation, currentPeer, currentSocket)) return;
      if (remoteDescriptionSet) await currentPeer.addIceCandidate(candidate);
      else pendingCandidates.push(candidate);
    }).catch(() => {});
  }
}

// True when the call has no working microphone capture: the join-time capture
// failed, or the microphone ended with no other one to switch to.
function microphoneCaptureMissing() {
  const track = localStream?.getAudioTracks()[0];
  return !track || track.readyState === "ended";
}

// The Mic button of a call without a working microphone opens the selected
// microphone again, unmuted: the user pressed it to talk. A failure keeps the
// previous mute intent and says why.
function retryMicrophoneCapture() {
  if (microphoneRetryPending || !localStream || !peer || meeting.hidden) return;
  if (!navigator.mediaDevices?.getUserMedia) {
    showStatus(mediaAccessMessage("audio"), microphoneStatusOptions);
    return;
  }
  const previousRequested = microphoneRequested;
  microphoneRequested = true;
  microphoneRetryPending = true;
  setLocalMediaControls();
  queueAudioCapture(async () => {
    try {
      // Device recovery or a Settings pick may have brought one back already.
      if (!microphoneCaptureMissing() || meeting.hidden) return;
      let failure;
      await replaceLocalDevice("audio", selectedDeviceIDs.audio, {
        quietFailure: true,
        onFailure: (error) => { failure = error; }
      });
      if (failure && microphoneCaptureMissing() && !meeting.hidden) {
        microphoneRequested = previousRequested;
        showStatus(microphoneUnavailableMessage(failure), microphoneStatusOptions);
      }
    } finally {
      microphoneRetryPending = false;
      setLocalMediaControls();
    }
  });
}

// Ends a push-to-talk hold. A microphone lost mid-hold must not turn the
// release into a capture retry, which would leave the next microphone unmuted.
function releasePushToTalkMicrophone() {
  if (!microphoneCaptureMissing()) {
    mic.click();
    return;
  }
  microphoneRequested = false;
  setLocalMediaControls();
}

mic.addEventListener("click", () => {
  audioContext?.resume().catch(() => {});
  if (microphoneCaptureMissing()) {
    retryMicrophoneCapture();
    return;
  }
  const track = localStream.getAudioTracks()[0];
  microphoneRequested = !track.enabled;
  track.enabled = microphoneRequested;
  setLocalMediaControls();
  sendMediaState();
});

raiseHand?.addEventListener("click", () => {
  if (pendingHandState !== undefined) return;
  const local = participantElements.get(localParticipantID);
  sendHandState(local?.item.dataset.handRaised !== "true");
});

flipCameraButton?.addEventListener("click", (event) => {
  // The tile around it must not treat the tap as its own.
  event.stopPropagation();
  audioContext?.resume().catch(() => {});
  void flipCamera();
});
touchPrimaryQuery?.addEventListener?.("change", updateFlipCameraButton);

// Holding the camera button switches cameras, a shortcut beside the
// self-view button. A hold shorter than this is an ordinary tap (camera
// on/off); a finger that slides away cancels the hold.
const cameraLongPressMs = 500;
const cameraLongPressSlopPx = 12;
let cameraLongPress;
let cameraLongPressFired = false;

function cancelCameraLongPress() {
  if (cameraLongPress) clearTimeout(cameraLongPress.timer);
  cameraLongPress = undefined;
}

function fireCameraLongPress(press) {
  if (cameraLongPress !== press) return;
  cancelCameraLongPress();
  if (!canFlipCamera()) return;
  // The click that follows the release must not also turn the camera off.
  cameraLongPressFired = true;
  navigator.vibrate?.(15);
  audioContext?.resume().catch(() => {});
  void flipCamera();
}

camera.addEventListener("pointerdown", (event) => {
  cancelCameraLongPress();
  cameraLongPressFired = false;
  if (event.button !== 0 || !canFlipCamera() || cameraFlipOperation || cameraOperation) return;
  const press = { x: event.clientX, y: event.clientY, pointerId: event.pointerId };
  press.timer = setTimeout(() => fireCameraLongPress(press), cameraLongPressMs);
  cameraLongPress = press;
});
camera.addEventListener("pointermove", (event) => {
  if (!cameraLongPress || event.pointerId !== cameraLongPress.pointerId) return;
  if (Math.hypot(event.clientX - cameraLongPress.x, event.clientY - cameraLongPress.y) > cameraLongPressSlopPx) {
    cancelCameraLongPress();
  }
});
camera.addEventListener("pointerup", () => {
  cancelCameraLongPress();
  // A release after a hold may send no click at all (Android after a long
  // press), so the guard expires instead of swallowing the next tap.
  if (cameraLongPressFired) setTimeout(() => { cameraLongPressFired = false; }, 350);
});
for (const type of ["pointercancel", "pointerleave"]) {
  camera.addEventListener(type, cancelCameraLongPress);
}
// Android's own long press opens a context menu at about the same moment:
// the hold is ours, so that counts as the hold completing.
camera.addEventListener("contextmenu", (event) => {
  if (!cameraLongPress && !cameraLongPressFired) return;
  event.preventDefault();
  if (cameraLongPress) fireCameraLongPress(cameraLongPress);
});

camera.addEventListener("click", async (event) => {
  if (cameraLongPressFired) {
    cameraLongPressFired = false;
    event.preventDefault();
    return;
  }
  audioContext?.resume().catch(() => {});
  const cameraOn = camera.getAttribute("aria-pressed") === "true";
  const requestedTarget = !(cameraRequestedTarget ?? cameraOn);
  if (requestedTarget && audioOnly?.checked) {
    showActionToast("Protect audio is on, so your camera stays off.", "Turn off and start camera", () => {
      if (meeting.hidden || !peer) return;
      if (audioOnly.checked) {
        audioOnly.checked = false;
        audioOnly.dispatchEvent(new Event("change"));
      }
      leaveCameraResolutionOff();
      void requestCameraState(true);
    }, camera);
    return;
  }
  if (requestedTarget) leaveCameraResolutionOff();
  await requestCameraState(requestedTarget, {
    force: requestedTarget && videoSuspendedAutomatically
  });
});

screen.addEventListener("click", toggleScreenShare);
receiveVideo.addEventListener("click", () => setReceiveVideo(!receiveVideoEnabled));

// On a phone the Leave button sits where thumbs rest, so a tap there first
// asks "Leave meeting?" in a dialog centred over the dimmed call. Only a real tap
// is held back: the code that ends a meeting itself (returnToJoinForm) calls
// leave.click(), which is untrusted and goes straight through, as does a tap
// on a wider screen.
const leaveConfirm = document.querySelector("#leave-confirm");
const leaveConfirmCancel = document.querySelector("#leave-confirm-cancel");
const leaveConfirmLeave = document.querySelector("#leave-confirm-leave");
function setLeaveConfirmOpen(open) {
  if (!leaveConfirm || leaveConfirm.hidden === !open) return;
  leaveConfirm.hidden = !open;
  if (open) {
    leave.setAttribute("aria-expanded", "true");
    leaveConfirmCancel?.focus({preventScroll: true});
  } else {
    leave.removeAttribute("aria-expanded");
  }
}
if (leaveConfirm) {
  leave.parentElement.addEventListener("click", (event) => {
    if (!event.isTrusted || !leave.contains(event.target) || !isPhoneScreen()) return;
    event.preventDefault();
    event.stopPropagation();
    setLeaveConfirmOpen(leaveConfirm.hidden);
  }, true);
  leaveConfirmCancel?.addEventListener("click", () => {
    setLeaveConfirmOpen(false);
    leave.focus({preventScroll: true});
  });
  leaveConfirmLeave?.addEventListener("click", () => {
    setLeaveConfirmOpen(false);
    leave.click();
  });
  leaveConfirm.addEventListener("keydown", (event) => {
    if (event.key !== "Escape") return;
    event.stopPropagation();
    setLeaveConfirmOpen(false);
    leave.focus({preventScroll: true});
  });
  // The dimmed backdrop covers the call and the toolbar: a tap on it cancels.
  leaveConfirm.addEventListener("click", (event) => {
    if (event.target === leaveConfirm) setLeaveConfirmOpen(false);
  });
}

leave.addEventListener("click", () => {
  connectionHistoryModel?.stop();
  setLeaveConfirmOpen(false);
  // Full screen is on #meeting, which leave hides; the ended page is outside
  // it, so staying full screen would leave a black view until Esc.
  if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
  updateConnectionHistoryControls();
  if (meetingEnded && connectionHistoryPanel?.parentElement !== meetingEnded.parentElement) {
    meetingEnded.after(connectionHistoryPanel);
  }
  hiddenParticipantIDs.clear();
  intentionalClose = true;
  socketGeneration++;
  clearTimeout(iceDisconnectRestartTimer);
  iceDisconnectRestartTimer = undefined;
  clearTimeout(iceRestartReplyTimer);
  iceRestartReplyTimer = undefined;
  clearTimeout(exhaustedReconnectTimer);
  exhaustedReconnectTimer = undefined;
  clearTimeout(reconnectTimer);
  reconnectTimer = undefined;
  reconnectAttempts = 0;
  waitingForNetwork = false;
  connectionMethodSwitchRequested = false;
  clearTimeout(methodSwitchTimer);
  methodSwitchTimer = undefined;
  clearTimeout(directPathWatchdogTimer);
  directPathWatchdogTimer = undefined;
  clearTimeout(handStatePendingTimer);
  handStatePendingTimer = undefined;
  handStateVersions.clear();
  renegotiationQueue?.close(new Error("meeting left"));
  renegotiationQueue = undefined;
  remoteTrackMemory?.clear();
  clearInterval(statsTimer);
  stopRelayRotation();
  resetMeetingConnectionMetrics();
  if (socket?.readyState === WebSocket.OPEN && localParticipantID) {
    socket.send(JSON.stringify({
      version: 1, type: "leave", participant_id: localParticipantID
    }));
  }
  socket?.close();
  reconnectToken = undefined;
  localStream?.getTracks().forEach((track) => track.stop());
  screenStream?.getTracks().forEach((track) => track.stop());
  screenShareAdaptation?.stop();
  screenShareAdaptation = undefined;
  if (screenShareRequest) {
    clearTimeout(screenShareRequest.timer);
    screenShareRequest.reject(new Error("meeting left"));
    screenShareRequest = undefined;
  }
  remoteAudioElements.clear();
  enableAudio.hidden = true;
  peer?.close();
  resetSpeakerDetection();
  closeParticipantMenu(false);
  pinnedParticipantIDs = [];
  meetingViewState.pinnedParticipantIds = [];
  participants.classList.remove("has-pinned");
  participants.dataset.pinned = "false";
  for (const timer of participantRemovalTimers.values()) clearTimeout(timer);
  participantRemovalTimers.clear();
  localStream = undefined;
  localAudioStream = undefined;
  localCameraStream = undefined;
  localScreenStream = undefined;
  screenStream = undefined;
  localCameraTrack = undefined;
  localScreenTrack = undefined;
  cameraSender = undefined;
  cameraSenderPeer = undefined;
  cameraSenderNegotiated = false;
  screenSender = undefined;
  cameraTrack = undefined;
  peer = undefined;
  videoTransceiver = undefined;
  audioTransceiver = undefined;
  localParticipantID = undefined;
  pendingHandState = undefined;
  updateRaisedHandsUI();
  remoteDescriptionSet = false;
  criticalSamples = 0;
  videoSuspended = false;
  videoSuspendedAutomatically = false;
  microphoneRequested = false;
  cameraRequested = false;
  remoteTrackOwners.clear();
  remoteTrackRoles.clear();
  remoteReceiverOwners.clear();
  remoteScreenTracks.clear();
  remoteCameraLayerTracks.clear();
  remoteScreenTracks.clear();
  previousStats = undefined;
  rttBaseline.reset();
  criticalSamples = 0;
  lastPauseCriticalSamples = 0;
  recoverySamples = 0;
  pauseSteadyStreak = null;
  const nextSelection = joinProfileSelection();
  adaptationLevel = nextSelection.adaptationLevel;
  serverDefaultProfile = nextSelection.serverDefaultProfile;
  poorSamples = 0;
  goodSamples = 0;
  climbBackoff.reset();
  freezeMemory.reset();
  resetIncomingCameraShed();
  cameraLayer = "medium";
  cameraLayerPoorSamples = 0;
  cameraLayerGoodSamples = 0;
  cameraSenderLayers = {};
  cameraSenderLayerState = {};
  participantPage = 0;
  focusedParticipantID = undefined;
  profile.value = nextSelection.value;
  if (usesCustomLimits(profile.value)) adaptationLevel = activeLadder().length - 1;
  cameraQuality.value = selectedCameraQuality;
  syncBandwidthGroupHint();
  audioOnly.checked = audioOnlyPreference;
  cameraBeforeAudioOnly = false;
  pendingCandidates.splice(0);
  // The next meeting replays its own chat history; start from an empty rail
  // and badge instead of carrying the previous meeting's leftovers.
  chatMessages?.replaceChildren();
  chatPinnedToBottom = true;
  chatHistoryTracker?.reset();
  chatRejoinPending = false;
  chatRateBudget?.reset();
  unreadMessages = 0;
  if (chatBadge) {
    chatBadge.hidden = true;
    chatBadge.textContent = "";
  }
  chatToggle?.classList.remove("has-unread");
  if (chatToggle) updateControlLabel(chatToggle, "Open chat");
  if (newMessages) newMessages.hidden = true;
  updateControlLabel(mic, "Unmute microphone");
  mic.setAttribute("aria-pressed", "false");
  updateControlLabel(camera, "Turn camera on");
  camera.setAttribute("aria-pressed", "false");
  mic.disabled = false;
  camera.disabled = false;
  receiveVideoEnabled = true;
  setReceiveVideoControlLabel(receiveVideo, true);
  setReceiveVideoControlLabel(mobileReceiveVideo, true);
  setMoreIncomingVideoState(true);
  updateControlLabel(screen, "Share screen");
  screen.setAttribute("aria-pressed", "false");
  screenShareOwner = undefined;
  screenShareEnabled = true;
  updateScreenShareUI();
  closeOpenPanel(false);
  setConnection("", "Connecting");
  lastConnectionLevel = "";
  connectionLevelSamples = {};
  connectionDiagnosticHistory.splice(0);
  latestDiagnosticValues = null;
  diagnostics.textContent = "Waiting for media statistics…";
  if (settingsPreview) {
    setSettingsPreviewStream(null);
    settingsPreview.hidden = true;
  }
  if (meetingAlert) meetingAlert.hidden = true;
  connectionNotice?.reset();
  if (selfView) selfView.checked = selfViewVisible;
  tileFitObserver?.disconnect();
  participantElements.clear();
  participantOrder.splice(0);
  participants.replaceChildren();
  pinnedMain.replaceChildren();
  pinnedFilmstrip.replaceChildren();
  layoutParking.replaceChildren();
  selfFloatLayer?.replaceChildren();
  automaticPinnedParticipantID = null;
  automaticPinDismissedPairKey = null;
  clearTimeout(mediaStateRetryTimer);
  mediaStateRetryTimer = undefined;
  updateParticipantPagination();
  brandBar.hidden = false;
  welcomeGrid.hidden = true;
  meeting.hidden = true;
  form.hidden = true;
  hiddenParticipantIDs.clear();
  if (meetingEnded) meetingEnded.hidden = false;
  if (rejoin) rejoin.textContent = canRejoinDirectly() ? "Rejoin meeting" : "Back to join screen";
  joinButton.disabled = false;
  // #leave is hidden now; without this focus falls to <body>.
  document.querySelector("#meeting-ended-title")?.focus({ preventScroll: true });
});

// The join form still holds the name (and password) of the meeting just
// left, so Rejoin can join straight away instead of stopping at the form.
function canRejoinDirectly() {
  return Boolean(nameInput.value.trim()) && (passwordField.hidden || Boolean(passwordInput.value));
}

rejoin?.addEventListener("click", () => {
  showJoinForm();
  // Focusing the name field would open the keyboard on phones mid-join.
  if (canRejoinDirectly()) form.requestSubmit();
  else nameInput.focus();
});

function showJoinForm() {
  hiddenParticipantIDs.clear();
  meetingEnded.hidden = true;
  welcomeGrid.hidden = false;
  form.hidden = false;
  joinButton.disabled = false;
  // Leftover in-meeting statuses (e.g. "Restarting media...") must not
  // poison the join form.
  setJoinStatus("");
  statusRouter?.clear();
  // Leaving disabled the roster preview; re-arm it now that the welcome
  // screen is visible again.
  queueRoomRosterRefresh();
}
