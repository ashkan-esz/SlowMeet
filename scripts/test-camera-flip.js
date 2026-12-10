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
assert.match(appSource, /const canAdopt = released \? sameCall : stillCurrent;/,
  "once the old camera is released, a capture is adopted for the same call even if the camera was turned off meanwhile");
assert.match(appSource, /if \(!reopened && sameCall\(\)\) void requestCameraState\(false, \{ force: true \}\);/,
  "a failed restore turns the camera off only for the same call, and detaches the dead track");
assert.match(appSource, /watchLocalCameraEnded\(track\);\s*\/\/ Camera permission is now granted/,
  "a camera ended by the OS refreshes the controls");

console.log("camera flip checks passed");
