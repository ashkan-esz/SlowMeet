const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const {parseOpenGroups, serializeOpenGroups} = require("../web/js/settings-groups.js");

const groups = ["connection", "bandwidth", "devices", "diagnostics"];

// The stored list is user-editable localStorage; every malformed value must
// degrade to "everything collapsed" instead of throwing.
assert.deepEqual(parseOpenGroups('["bandwidth","devices"]', groups), ["bandwidth", "devices"],
  "a stored list parses to its ids");
assert.deepEqual(parseOpenGroups('["devices","bandwidth"]', groups), ["bandwidth", "devices"],
  "parsed ids follow the sidebar order, not the stored order");
// Live status and Connection were separate groups once; a list stored then
// still names "status", which no longer exists.
assert.deepEqual(parseOpenGroups('["status","connection","devices"]', groups), ["connection", "devices"],
  "an id from an older sidebar layout is dropped");
assert.deepEqual(parseOpenGroups('["devices","devices","removed-group"]', groups), ["devices"],
  "unknown and repeated ids are dropped");
assert.deepEqual(parseOpenGroups("", groups), [], "an empty string opens nothing");
assert.deepEqual(parseOpenGroups("garbage", groups), [], "garbage opens nothing");
assert.deepEqual(parseOpenGroups('{"devices":true}', groups), [], "a non-array value opens nothing");
assert.deepEqual(parseOpenGroups('"devices"', groups), [], "a bare string opens nothing");
assert.deepEqual(parseOpenGroups("[1,null,{}]", groups), [], "non-string entries open nothing");
assert.deepEqual(parseOpenGroups(null, groups), [], "no stored value opens nothing");
assert.deepEqual(parseOpenGroups(undefined, groups), [], "an undefined value opens nothing");
assert.deepEqual(parseOpenGroups('["devices"]', undefined), [], "no known groups opens nothing");

assert.equal(serializeOpenGroups(["devices", "bandwidth"]), '["devices","bandwidth"]',
  "open ids serialize to a JSON array");
assert.equal(serializeOpenGroups(["devices", "devices", "", null, 3]), '["devices"]',
  "repeated, empty and non-string ids are not stored");
assert.equal(serializeOpenGroups([]), "[]", "no open groups serialize to an empty array");
assert.equal(serializeOpenGroups(null), "[]", "a missing list serializes to an empty array");
assert.deepEqual(parseOpenGroups(serializeOpenGroups(["connection", "diagnostics"]), groups),
  ["connection", "diagnostics"], "a serialized list round-trips");

assert.equal(typeof globalThis.SlowMeetSettingsGroups.parseOpenGroups, "function",
  "the module also exposes itself on globalThis for the browser");

// The sidebar markup must offer exactly these groups, all collapsed until the
// user (or the remembered list) opens them.
const indexSource = fs.readFileSync(path.join(__dirname, "..", "web", "index.html"), "utf8");
const markedGroups = [...indexSource.matchAll(/<details([^>]*)data-settings-group="([^"]+)"([^>]*)>/g)];
assert.deepEqual(markedGroups.map((match) => match[2]), groups,
  "index.html must carry the four settings groups in sidebar order");
for (const match of markedGroups) {
  assert.ok(!/\bopen\b/.test(match[1] + match[3]), `settings group ${match[2]} must start collapsed`);
}
// The Bandwidth group is laid out as cards of rows. Rearranging it must never
// drop a control: every one of these has to sit inside that group.
const bandwidthAt = indexSource.indexOf('data-settings-group="bandwidth"');
const bandwidthMarkup = indexSource.slice(bandwidthAt, indexSource.indexOf('data-settings-group="devices"'));
for (const id of [
  "profile", "camera-quality", "video-codec", "audio-upload-quality",
  "video-fps-cap", "video-bitrate-cap", "screen-fps-cap", "screen-bitrate-cap", "receive-quality",
  "audio-only", "opus-dtx", "music-mode", "self-view",
  "video-codec-note",
  "bandwidth-camera-title", "bandwidth-screen-title", "bandwidth-audio-title", "bandwidth-view-title"
]) {
  assert.ok(bandwidthMarkup.includes(`id="${id}"`), `the Bandwidth group must contain #${id}`);
}
// The two status lines the app writes ("Sending: ..." and the requested and
// effective profile) are diagnostics now: the rows show what is applied.
const diagnosticsMarkup = indexSource.slice(indexSource.indexOf('data-settings-group="diagnostics"'));
for (const id of ["effective-sending", "effective-profile"]) {
  assert.ok(diagnosticsMarkup.includes(`id="${id}"`), `the Diagnostics group must contain #${id}`);
  assert.ok(!bandwidthMarkup.includes(`id="${id}"`), `#${id} must not sit in the Bandwidth group`);
}
const moduleScriptAt = indexSource.indexOf('<script defer src="/js/settings-groups.js"></script>');
const appScriptAt = indexSource.indexOf('<script defer src="/js/app.js"></script>');
assert.ok(moduleScriptAt !== -1, "index.html must load settings-groups.js");
assert.ok(appScriptAt > moduleScriptAt, "settings-groups.js must load before app.js");

const appSource = fs.readFileSync(path.join(__dirname, "..", "web", "js", "app.js"), "utf8");
for (const behavior of [
  "SlowMeetSettingsGroups.parseOpenGroups",
  "SlowMeetSettingsGroups.serializeOpenGroups",
  'details.addEventListener("toggle"',
  // Controls inside a collapsed group keep an offsetParent, so the sidebar
  // focus trap needs its own check or Tab escapes past the last header.
  "element.offsetParent !== null && !hiddenByClosedDetails(element)"
]) {
  assert.ok(appSource.includes(behavior), `settings group behavior is missing: ${behavior}`);
}
console.log("Settings group tests passed");
