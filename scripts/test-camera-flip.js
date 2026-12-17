const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const cameraFlip = require("../web/js/camera-flip.js");

const { cameraFacing, shouldMirror, flipCandidates, flipLabel, isCameraBusyError } = cameraFlip;

// Only the two phone directions count; anything else is unknown.
assert.equal(cameraFacing("user"), "user");
assert.equal(cameraFacing("environment"), "environment");
assert.equal(cameraFacing("left"), "");
assert.equal(cameraFacing(""), "");
assert.equal(cameraFacing(undefined), "");
assert.equal(cameraFacing("Environment"), "");

// A front camera and an unknown webcam are mirrored; a back camera is not.
assert.equal(shouldMirror("user"), true);
assert.equal(shouldMirror(undefined), true);
assert.equal(shouldMirror(""), true);
assert.equal(shouldMirror("environment"), false);

// A front camera flips to the back by facing first, so a phone with several
// back lenses lands on its main one; the next device is the fallback.
assert.deepEqual(
  flipCandidates({ facing: "user", deviceId: "front", deviceIds: ["front", "back-wide", "back-ultra"] }),
  [{ facingMode: { exact: "environment" } }, { deviceId: { exact: "back-wide" } }]
);
assert.deepEqual(
  flipCandidates({ facing: "environment", deviceId: "back-ultra", deviceIds: ["front", "back-wide", "back-ultra"] }),
  [{ facingMode: { exact: "user" } }, { deviceId: { exact: "front" } }],
  "the device fallback wraps around the list"
);

// A camera without a facing cycles through the devices in order.
assert.deepEqual(
  flipCandidates({ deviceId: "cam-a", deviceIds: ["cam-a", "cam-b", "cam-c"] }),
  [{ deviceId: { exact: "cam-b" } }]
);
assert.deepEqual(
  flipCandidates({ deviceId: "cam-c", deviceIds: ["cam-a", "cam-b", "cam-c"] }),
  [{ deviceId: { exact: "cam-a" } }]
);

// A current camera missing from the list moves to the first other device.
assert.deepEqual(
  flipCandidates({ deviceId: "gone", deviceIds: ["cam-a", "cam-b"] }),
  [{ deviceId: { exact: "cam-a" } }]
);

// Empty and duplicate ids (cameras listed before permission) are ignored.
assert.deepEqual(flipCandidates({ deviceId: "cam-a", deviceIds: ["", "cam-a", "cam-a", null] }), []);
assert.deepEqual(
  flipCandidates({ facing: "user", deviceId: "", deviceIds: ["", ""] }),
  [{ facingMode: { exact: "environment" } }],
  "a known facing still flips when the browser hides device ids"
);
assert.deepEqual(flipCandidates(), []);
assert.deepEqual(flipCandidates({ facing: "left", deviceIds: "not a list" }), []);

// The button says where it goes.
assert.equal(flipLabel("user"), "Switch to back camera");
assert.equal(flipLabel("environment"), "Switch to front camera");
assert.equal(flipLabel(undefined), "Switch camera");

// Busy errors free the current camera and retry; others do not.
for (const name of ["NotReadableError", "TrackStartError", "AbortError"]) {
  assert.equal(isCameraBusyError({ name }), true, name);
}
for (const name of ["NotAllowedError", "NotFoundError", "OverconstrainedError"]) {
  assert.equal(isCameraBusyError({ name }), false, name);
}
assert.equal(isCameraBusyError(undefined), false);

// A busy camera is retried with growing waits, a few seconds in all.
const delays = cameraFlip.BUSY_RETRY_DELAYS_MS;
assert.ok(Object.isFrozen(delays));
assert.ok(delays.every((delay, index) => index === 0 || delay > delays[index - 1]), "waits grow");
const totalWait = delays.reduce((sum, delay) => sum + delay, 0);
assert.ok(totalWait >= 2000 && totalWait <= 5000, `total wait ${totalWait} ms`);
assert.equal(isCameraBusyError("NotReadableError"), false);

// The browser build exposes the same API under window.SlowMeetCameraFlip.
const moduleSource = fs.readFileSync(path.join(__dirname, "../web/js/camera-flip.js"), "utf8");
const browserWindow = {};
new Function("globalThis", "module", moduleSource)(browserWindow, undefined);
assert.equal(typeof browserWindow.SlowMeetCameraFlip?.flipCandidates, "function");

// Wiring in the page: the module loads before app.js, and the app sends the
// facing with its media state and honours it for remote tiles.
const indexSource = fs.readFileSync(path.join(__dirname, "../web/index.html"), "utf8");
const appSource = fs.readFileSync(path.join(__dirname, "../web/js/app.js"), "utf8");
assert.ok(indexSource.indexOf("/js/camera-flip.js") >= 0, "index.html loads camera-flip.js");
assert.ok(indexSource.indexOf("/js/camera-flip.js") < indexSource.indexOf("/js/app.js"),
  "camera-flip.js loads before app.js");
assert.match(indexSource, /<button id="flip-camera"[^>]*\bhidden\b/, "the flip button starts hidden");
assert.match(appSource, /\.\.\.\(videoFacing \? \{ video_facing: videoFacing \} : \{\}\)/,
  "media_state carries video_facing when the camera reports it");
assert.match(appSource, /cameraFlip\.shouldMirror\(isLocal \? localCameraFacing\(\) : element\.cameraFacing\)/,
  "remote and local tiles mirror by the camera's facing");
assert.match(appSource, /operation = \(cameraFlipOperation \|\| Promise\.resolve\(\)\)\.then\(/,
  "camera on/off waits for a flip in progress");
assert.match(appSource, /video_paused: element\.item\.dataset\.camera === "paused",[\s\S]{0,120}video_facing: element\.cameraFacing/,
  "the connection-state replay of a tile's media state keeps its facing");
const flipSource = appSource.slice(appSource.indexOf("async function flipCameraOnce("),
  appSource.indexOf("function watchLocalCameraEnded("));
assert.ok(flipSource.indexOf("previousTrack.stop();") >= 0 &&
  flipSource.indexOf("previousTrack.stop();") < flipSource.indexOf("captureWhenFree(candidate)"),
  "Android opens one camera at a time: the old camera is released before the other one is opened");
assert.doesNotMatch(flipSource, /await capture\(candidate\)/,
  "every flip capture waits out a camera that is still closing");
assert.match(flipSource, /const restored = await captureWhenFree\(restore\)/,
  "reopening the old camera also waits out a busy camera");
assert.match(flipSource, /adoptFlippedCamera\(stream, previousTrack, previousStream, targetPeer, targetLocalStream, sameCall\)/,
  "a capture is adopted for the same call even if the camera was turned off meanwhile");
assert.match(appSource, /const delay = cameraFlip\.isCameraBusyError\(error\)\s*\? cameraFlip\.BUSY_RETRY_DELAYS_MS\[attempt\]/,
  "turning the camera on waits out a busy camera longer than other errors");
assert.match(appSource, /if \(!reopened && sameCall\(\)\) void requestCameraState\(false, \{ force: true \}\);/,
  "a failed restore turns the camera off only for the same call, and detaches the dead track");
// The switch sits on the self-view tile, not in the header, and holding the
// camera button switches cameras without also toggling the camera.
assert.doesNotMatch(indexSource.slice(indexSource.indexOf('<header class="meeting-header">'),
  indexSource.indexOf("</header>", indexSource.indexOf('<header class="meeting-header">'))), /flip-camera/,
  "the header no longer holds the switch");
assert.match(appSource, /if \(localStage && flipCameraButton\.parentElement !== localStage\) localStage\.append\(flipCameraButton\);/,
  "the switch follows the current self-view tile");
assert.match(appSource, /const visible = Boolean\(localStage\) && \(flipping \|\| canFlipCamera\(\)\);/);
assert.match(appSource, /press\.timer = setTimeout\(\(\) => fireCameraLongPress\(press\), cameraLongPressMs\);/,
  "holding the camera button starts a switch");
assert.match(appSource, /camera\.addEventListener\("click", async \(event\) => \{\s*if \(cameraLongPressFired\) \{\s*cameraLongPressFired = false;\s*event\.preventDefault\(\);\s*return;/,
  "the click after a hold does not turn the camera off");
assert.match(appSource, /function fireCameraLongPress\(press\) \{[\s\S]{0,200}if \(!canFlipCamera\(\)\) return;/,
  "a hold only switches when a switch is offered");
const styleSource = fs.readFileSync(path.join(__dirname, "../web/css/style.css"), "utf8");
assert.match(styleSource, /#camera \{ -webkit-touch-callout: none; -webkit-user-select: none; user-select: none; \}/);
assert.doesNotMatch(styleSource, /\.flip-camera\b/, "the header button styles are gone");
assert.match(appSource, /watchLocalCameraEnded\(track\);\s*\/\/ Camera permission is now granted/,
  "a camera ended by the OS refreshes the controls");

// Android's camera labels read as plain front and back names.
assert.deepEqual(cameraFlip.cameraDisplayNames([
  "camera2 1, facing front", "camera2 0, facing back", "camera2 2, facing back", "Integrated Webcam", "Back Camera", "",
]), ["Front camera", "Back camera", "Back camera 2", "Integrated Webcam", "Back Camera", ""]);

console.log("camera flip checks passed");
