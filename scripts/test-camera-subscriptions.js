"use strict";

// Bughunt5 item #23: the camera-layer path and the pagination path must build
// the remote camera subscription list with one shared helper, so user-hidden
// tiles stay subscribed in both and the two requests never disagree.

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const appSource = fs.readFileSync(path.join(__dirname, "..", "web/js/app.js"), "utf8");

// Load the real helper out of app.js, so the behaviour checked is the shipped code.
const start = appSource.indexOf("function subscribedRemoteCameraIDs() {");
assert.notEqual(start, -1, "app.js must define subscribedRemoteCameraIDs");
const end = appSource.indexOf("\n}\n", start);
assert.notEqual(end, -1, "subscribedRemoteCameraIDs must have a closing brace");
const helperSource = appSource.slice(start, end + 3);
const subscribedRemoteCameraIDs = new Function(
  "participantElements", "localParticipantID", "hiddenParticipantIDs",
  `${helperSource}\nreturn subscribedRemoteCameraIDs();`
);

const tile = (hidden) => ({ item: { hidden } });
const elements = new Map([
  ["local", tile(false)],
  ["onPage", tile(false)],
  ["pagedOut", tile(true)],
  ["userHidden", tile(true)]
]);
const hiddenParticipantIDs = new Set(["userHidden"]);
assert.deepEqual(
  subscribedRemoteCameraIDs(elements, "local", hiddenParticipantIDs).sort(),
  ["onPage", "userHidden"],
  "the local tile is never subscribed, a paged-out tile is not, a user-hidden tile stays subscribed"
);

// Both call sites must use the helper, and the old visible-only list must be gone.
assert.ok(!appSource.includes("visibleRemoteCameraIDs"),
  "the visible-only camera list must not remain; it disagrees with pagination");
const pagination = appSource.slice(appSource.indexOf("function updateParticipantPagination() {"));
assert.ok(pagination.slice(0, pagination.indexOf("\nfunction setParticipantPage")).includes(
  "const visibleCameraIDs = subscribedRemoteCameraIDs();"),
  "pagination must build its subscription list with subscribedRemoteCameraIDs");
const setLayer = appSource.slice(appSource.indexOf("function setCameraLayer(layer) {"));
const setLayerBody = setLayer.slice(0, setLayer.indexOf("\nfunction rememberRemoteTrack"));
assert.ok(setLayerBody.includes("senders: subscribedRemoteCameraIDs().map("),
  "chooseSenderCameraLayers must judge the same senders as the subscription list");
assert.ok(setLayerBody.includes("const visibleCameraIDs = subscribedRemoteCameraIDs();"),
  "setCameraLayer must send the shared subscription list");

console.log("camera subscription list checks passed");
