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
assert.match(appSource, /videoSuspended && !audioOnly\?\.checked && shouldRecoverVideo\(recoverySamples, recoverable\)/,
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

console.log("connection UI fixes: ok");
