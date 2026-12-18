const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const {parseOpenGroups, serializeOpenGroups} = require("../web/js/settings-groups.js");

const groups = ["connection", "bandwidth", "devices", "preferences", "diagnostics"];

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
  "index.html must carry the five settings groups in sidebar order");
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
  "video-codec-note",
  "bandwidth-camera-title", "bandwidth-screen-title", "bandwidth-audio-title", "bandwidth-incoming-title"
]) {
  assert.ok(bandwidthMarkup.includes(`id="${id}"`), `the Bandwidth group must contain #${id}`);
}
// Bandwidth holds only the controls that set what is sent. The on/off
// preferences live in Preferences, so those rows are not buried among
// unrelated toggles; the one switch row here is the phone's Adapt to network
// (Custom against Custom fixed), and the phone's Automatic switches belong
// to the Upload quality sliders.
assert.deepEqual([...bandwidthMarkup.matchAll(/<label id="([^"]+)" class="switch-row"/g)].map((match) => match[1]),
  ["profile-adapt-row"], "the Bandwidth group's only switch row is Adapt to network");
assert.ok(!bandwidthMarkup.includes('<label class="switch-row"'), "the Bandwidth group must not contain a preference switch");
const preferencesAt = indexSource.indexOf('data-settings-group="preferences"');
const preferencesMarkup = indexSource.slice(preferencesAt, indexSource.indexOf('data-settings-group="diagnostics"'));
for (const id of [
  "opus-dtx", "music-mode", "audio-only", "self-view", "key-shortcuts",
  "preferences-audio-title", "preferences-view-title"
]) {
  assert.ok(preferencesMarkup.includes(`id="${id}"`), `the Preferences group must contain #${id}`);
}
// The two upload quality rows are marked apart from the ceilings under them.
for (const id of ["profile", "audio-upload-quality"]) {
  assert.ok(bandwidthMarkup.includes(`<div class="setting-line setting-line--primary"><label for="${id}">`),
    `#${id} must sit in a primary row`);
}
assert.equal(bandwidthMarkup.split("setting-line--primary").length - 1, 2,
  "only the two upload quality rows are primary");
// Incoming video quality is the only row in its card, so the whole card
// group is hidden with it: an empty card would show as a stray box.
assert.match(bandwidthMarkup, /<section id="receive-quality-group" class="settings-card-group"[^>]* hidden>/,
  "the incoming video card group starts hidden");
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
  // A phone neither restores nor saves open groups, and Settings opens there
  // with every group collapsed.
  "const rememberedSettingsGroups = settingsGroupsForgotten() ? [] :",
  "if (!settingsGroupsForgotten()) writeStoredValue(",
  'if (nextPanel === "settings" && settingsGroupsForgotten()) collapseSettingsGroups();',
  // Controls inside a collapsed group keep an offsetParent, so the sidebar
  // focus trap needs its own check or Tab escapes past the last header.
  "element.offsetParent !== null && !hiddenByClosedDetails(element)"
]) {
  assert.ok(appSource.includes(behavior), `settings group behavior is missing: ${behavior}`);
}
console.log("Settings group tests passed");
