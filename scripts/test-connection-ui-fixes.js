const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

// SLOWMEET_APP_JS lets a run point the checks at another revision of app.js
// (for example one extracted with git show) to confirm they fail without a fix.
const appPath = process.env.SLOWMEET_APP_JS || path.join(__dirname, "../web/js/app.js");
const appSource = fs.readFileSync(appPath, "utf8");

const slice = (source, startMarker, endMarker) => {
  const start = source.indexOf(startMarker);
  assert.ok(start >= 0, `${startMarker} should be present`);
  const end = source.indexOf(endMarker, start + startMarker.length);
  return source.slice(start, end > start ? end : undefined);
};

// An ICE restart answer keeps the peer connected. Its connected-side effects
// (blanking every remote quality badge, overwriting a measured chip with
// "Connected") must run once per connected transition, not on every rotation.
{
  const updatePeerConnectionUI = slice(appSource, "function updatePeerConnectionUI(",
    "\nfunction ");
  assert.match(updatePeerConnectionUI, /if \(connectedUIChanged\) \{\s*setConnection\("good", "Connected"\);\s*setParticipantConnectionState\("connected"\);\s*\}/,
    "the connected branch must skip setConnection and tile reset when the connected UI is already applied");
  assert.equal((updatePeerConnectionUI.match(/connectedUIPeer = null;/g) || []).length, 3,
    "the failed, disconnected and connecting transitions must clear the applied connected UI");
}

// Audio-only keeps the camera off on purpose. The video recovery tick must not
// run there, or every five healthy samples rewrites the camera sender and
// broadcasts an unchanged media_state.
assert.match(appSource, /videoSuspended && !audioOnly\?\.checked && \(suspendedUsable \|\| shouldRecoverVideo\(recoverySamples, recoverable\)\)/,
  "video recovery must not run while audio-only is on");

// Candidates queued during a rolled-back or failed local offer must be added
// when remoteDescriptionSet is restored, not left until the next server offer.
{
  const rejectedOffer = slice(appSource, "if (routing.offerRejected && peer && socket) {",
    "if (routing.offerRetry && peer && socket) {");
  assert.match(rejectedOffer, /await flushPendingCandidates\(rejectedPeer\);/,
    "the offer-rejected rollback must flush the queued candidates");
  const sendOffer = slice(appSource, "sendOffer: () => enqueuePeerNegotiation(", "return true;");
  assert.match(sendOffer, /remoteDescriptionSet = previousRemoteDescriptionSet;\s*\n\s*await flushPendingCandidates\(currentPeer\);/,
    "the sendOffer send-failure path must flush the queued candidates");
}

// Reconnects and the incoming format rows belong to one meeting; leaving must
// reset them so the next meeting in this tab starts from zero.
{
  const leaveHandler = slice(appSource, "leave.addEventListener(\"click\", () => {", "\nrejoin?.addEventListener");
  assert.match(leaveHandler, /resetMeetingConnectionMetrics\(\);/,
    "leaving a meeting must reset the meeting-scoped connection metrics");
  const resetMetrics = slice(appSource, "function resetMeetingConnectionMetrics() {", "\nlet adaptationLevel");
  assert.match(resetMetrics, /reconnects: 0,/, "the reset must zero the reconnect count");
  assert.match(resetMetrics, /incomingCameraResolution: null,/, "the reset must clear the incoming camera format");
  assert.match(resetMetrics, /incomingScreenResolution: null,/, "the reset must clear the incoming screen format");
}

// The pretty-printed dump is built only when the Diagnostics group can be
// seen. The old hidden-attribute check never matched, so it ran every tick.
{
  assert.doesNotMatch(appSource, /!diagnostics\.hidden/,
    "the diagnostics dump must not be gated on the never-set hidden property");
  const visible = slice(appSource, "function diagnosticsDumpVisible() {", "\nfunction diagnosticCopyPayload");
  assert.match(visible, /meetingViewState\.openPanel === "settings"/, "the dump needs the settings panel open");
  assert.match(visible, /diagnostics\.closest\("details"\)\?\.open === true/,
    "the dump needs the Diagnostics group open");
  assert.match(appSource, /if \(diagnosticsDumpVisible\(\)\) \{\s*diagnostics\.textContent = JSON\.stringify\(values, null, 2\);/,
    "the stats tick must serialize only when the dump is visible");
}

// "Retry connection" while the socket is down must tear the old peer and
// capture down like the backoff timer does, or the new join starts a second
// peer over them (and the camera stays on after Leave).
{
  const retry = slice(appSource, "connectionPopoverRetry?.addEventListener(\"click\", () => {", "\n});");
  assert.match(retry, /if \(!meeting\.hidden\) \{[\s\S]*clearTimeout\(reconnectTimer\);\s*reconnectTimer = undefined;\s*intentionalClose = false;\s*resetMediaConnection\(\);\s*connectSocket\(/,
    "the socket-down retry must clear the backoff timer and reset media before reconnecting");
}

// The automatic 1:1 spotlight re-pins a resumed participant in
// updateParticipantCount; the pin restore toggles, so it must not run again.
assert.match(appSource, /updateParticipantCount\(\);\s*(\/\/[^\n]*\n\s*)*if \(reset\.restorePin && !pinnedParticipantIDs\.includes\(participant\.id\)\) \{\s*setPinnedParticipant\(participant\.id\);/,
  "the rejoin pin restore must skip a participant that is already pinned");

// The pre-join roster must not call a half-typed password wrong, and a rate
// limit is not a load failure.
{
  const refresh = slice(appSource, "async function refreshRoomRoster() {", "\nfunction queueRoomRosterRefresh");
  assert.match(refresh, /roomRosterPasswordRejected && document\.activeElement !== passwordInput\s*\? roomRosterWrongPassword/,
    "a wrong password is reported only when the password field is not focused");
  assert.match(refresh, /response\.status === 429\) \{[\s\S]*?nextRefreshDelay = 60000;[\s\S]*?Too many password checks/,
    "a rate-limited check needs its own copy and a slower retry");
  const queue = slice(appSource, "function queueRoomRosterRefresh() {", "\ndocument.addEventListener(\"visibilitychange\"");
  assert.match(queue, /passwordInput\.value \? 1500 : 450\);/, "a non-empty password waits for a longer typing pause");
  assert.match(queue, /passwordInput\.addEventListener\("blur", \(\) => \{\s*(\/\/[^\n]*\n\s*)*if \(document\.activeElement === passwordInput\) return;[\s\S]*?setRoomRosterStatus\(roomRosterWrongPassword, true\);/,
    "leaving the password field checks it now, or reports the held wrong-password result");
}

// The top alert must not call an Offline or failed connection "unstable", and
// Reconnecting outranks the camera-paused note.
{
  const alertText = slice(appSource, "function connectionAlertText(level, label) {", "\n}");
  const offline = alertText.indexOf('label === "Offline"');
  const reconnecting = alertText.indexOf('label === "Reconnecting"');
  const cameraPaused = alertText.indexOf("videoSuspendedAutomatically");
  assert.ok(offline >= 0 && offline < reconnecting && reconnecting < cameraPaused,
    "the alert checks Offline, then Reconnecting, then the paused camera");
  assert.match(alertText, /label === "Method unavailable"/, "an unavailable method has its own alert copy");
}

// The popover's audio line follows the media connection; the local mic is
// described on its own (listen-only participants still hear everyone).
{
  const popover = slice(appSource, "function updateConnectionPopover(level, label) {", "\nfunction ");
  assert.match(popover, /const audioText = isPeerConnectionConnected\(peer\) \? "Audio is connected\."/,
    "the audio line must come from the peer connection state");
  assert.match(popover, /Your microphone is not shared\.[\s\S]*Your microphone is on\.[\s\S]*Your microphone is off\./,
    "the local microphone gets its own line");
  const mediaControls = slice(appSource, "function setLocalMediaControls() {", "\n}");
  assert.match(mediaControls, /if \(connectionPopover && !connectionPopover\.hidden\) \{\s*updateConnectionPopover\(/,
    "a mic change re-renders the open popover (no stats tick refreshes it while Offline)");
}

// "Use relay" under Automatic is a session-only relay choice: it must not
// persist a different connection method.
{
  const relaySwitch = slice(appSource, "pathFallbackSwitch?.addEventListener(\"click\", () => {", "\n});");
  assert.match(relaySwitch, /if \(connectionMethod === "auto"\) \{\s*useRelayForThisSession\(\);\s*return;\s*\}/,
    "Automatic must take the session-only relay path");
  const sessionRelay = slice(appSource, "function useRelayForThisSession() {", "\n}");
  assert.doesNotMatch(sessionRelay, /writeStoredValue\("meeting\.connectionMethod"|selectConnectionMethod\(/,
    "the session-only relay must not save a connection method");
  assert.match(sessionRelay, /autoTurnFailoverStrikes = autoTurnFailoverStrikesLimit;[\s\S]*switchConnectionMethodInPlace\(\)[\s\S]*reconnectWithConnectionMethod\(label\);/,
    "the session-only relay switches in place, or reconnects when it cannot");
}

// A name of only spaces passes `required`; the submit handler must refuse it
// before the stored name is overwritten or a socket is opened.
{
  const submitHandler = slice(appSource, "form.addEventListener(\"submit\", async (event) => {", "\n});");
  const blankCheck = submitHandler.indexOf("if (!nameInput.value.trim()) {");
  assert.ok(blankCheck >= 0, "the join form must reject a blank name");
  assert.ok(blankCheck < submitHandler.indexOf("writeStoredValue(\"meeting.displayName\""),
    "the blank-name check must run before the name is saved");
  assert.ok(blankCheck < submitHandler.indexOf("refreshICEConfig("),
    "the blank-name check must run before any network work");
  assert.match(submitHandler.slice(blankCheck), /^[^}]*setCustomValidity\("Enter your name\."\);[^}]*setAttribute\("aria-invalid", "true"\);[^}]*return;/,
    "a blank name must be flagged invalid on the field");
  assert.match(appSource, /nameInput\.addEventListener\("input", \(\) => \{\s*nameInput\.setCustomValidity\(""\);\s*nameInput\.removeAttribute\("aria-invalid"\);/,
    "editing the name must clear the invalid state");
}

// Rejoin joins straight away when the form already holds what it needs; a
// refused reconnect only shows the form, so it cannot loop on the refusal.
{
  const rejoinHandler = slice(appSource, "rejoin?.addEventListener(\"click\", () => {", "\n});");
  assert.match(rejoinHandler, /showJoinForm\(\);[\s\S]*if \(canRejoinDirectly\(\)\) form\.requestSubmit\(\);\s*else nameInput\.focus\(\);/,
    "Rejoin must submit the form when it can, and focus the name only when it cannot");
  const canRejoin = slice(appSource, "function canRejoinDirectly() {", "\n}");
  assert.match(canRejoin, /nameInput\.value\.trim\(\)/, "Rejoin needs a name");
  assert.match(canRejoin, /passwordField\.hidden \|\| Boolean\(passwordInput\.value\)/,
    "Rejoin needs the password when the room has one");
  const returnToJoin = slice(appSource, "function returnToJoinForm(", "\nfunction connectSocket(");
  assert.doesNotMatch(returnToJoin, /rejoin\?\.click\(\)|requestSubmit/,
    "a refused reconnect must not resubmit the join form");
  const leaveHandler = slice(appSource, "leave.addEventListener(\"click\", () => {", "\nfunction canRejoinDirectly");
  assert.match(leaveHandler, /rejoin\.textContent = canRejoinDirectly\(\) \? "Rejoin meeting" : "Back to join screen";/,
    "the ended screen must say when the button only returns to the form");
}

// Each stats sample replaces the incoming formats, from cameras that received
// packets this tick and the active remote share, so a stopped camera or share
// reads as "Not active".
// Sent and received resolutions are separate rows, not whichever came last.
{
  assert.doesNotMatch(appSource, /incoming(Camera|Screen)(Resolution|Fps) = values\.\w+ (\|\||\?\?) connectionMetrics/,
    "a sample must not keep the previous incoming format");
  assert.match(appSource, /connectionMetrics\.incomingCameraResolution = values\.cameraResolution;/,
    "each sample must set the incoming camera format");
  assert.match(appSource, /connectionMetrics\.incomingScreenResolution = values\.screenResolution;/,
    "each sample must set the incoming screen format");
  assert.match(appSource, /const frameShowing = role === "screen"\s*\? stat\.trackIdentifier === activeRemoteScreenTrackID\s*: packetDeltas\?\.received > 0;\s*if \(frameShowing && stat\.frameWidth > 0 && stat\.frameHeight > 0\) \{\s*receiveFrameStat = largerFrameStat\(/,
    "only a flowing camera stream or the active screen share may supply a received format");
  // A static share sends almost no packets, so packet flow must not gate it.
  assert.match(appSource, /const remoteScreenTrack = screenShareOwner && screenShareOwner !== localParticipantID\s*\? remoteScreenTracks\.get\(screenShareOwner\)\?\.track\s*: null;\s*const activeRemoteScreenTrackID = remoteScreenTrack\?\.readyState === "live" \? remoteScreenTrack\.id : null;/,
    "the incoming screen format must follow the active, live remote share");
  assert.doesNotMatch(appSource, /values\.resolution =/, "the single last-stream-wins resolution is gone");
  assert.match(appSource, /if \(cameraSendFrame && localPublishStats\.camera\?\.off === false\) \{\s*values\.sendResolution = `\$\{cameraSendFrame\.width\}x\$\{cameraSendFrame\.height\}`/,
    "the sending resolution comes from the largest camera layer, only while the camera is sending");
  assert.match(appSource, /setStatValue\(statSendResolution, values\.sendResolution\);\s*setStatValue\(statReceiveResolution, values\.receiveResolution\);/,
    "the diagnostics rows show sent and received resolution separately");
  const indexSource = fs.readFileSync(path.join(path.dirname(appPath), "../index.html"), "utf8");
  for (const id of ["stat-send-resolution", "stat-receive-resolution",
    "popover-stat-send-resolution", "popover-stat-receive-resolution"]) {
    assert.ok(indexSource.includes(`id="${id}"`), `${id} must be in the page`);
  }
  assert.match(indexSource, /<dt>Video in \/ out<\/dt><dd id="stat-bitrate">/,
    "the diagnostics bitrate row must say it is video");
}

console.log("connection UI fixes: ok");
