const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const {optionParts, nextEnabledIndex, typeaheadIndex} = require("../web/js/select-picker.js");

// An option's reason is shown apart from its name. Brackets that belong to
// the name of an option the user can choose must not be mistaken for one.
assert.deepEqual(optionParts("Automatic", "", false), {label: "Automatic", detail: ""},
  "a plain option has no detail");
assert.deepEqual(optionParts("Custom (my limits)", "", false), {label: "Custom (my limits)", detail: ""},
  "brackets in an enabled option's name stay in the name");
assert.deepEqual(optionParts("Automatic (AV1)", "", false), {label: "Automatic (AV1)", detail: ""},
  "the codec in Automatic's name stays in the name");
assert.deepEqual(
  optionParts("TURN over UDP (Not configured on this server)", "Not configured on this server", true),
  {label: "TURN over UDP", detail: "Not configured on this server"},
  "a reason given as the option's title is split off");
assert.deepEqual(
  optionParts("TURN over TCP (rotating) (Not configured on this server)", "Not configured on this server", true),
  {label: "TURN over TCP (rotating)", detail: "Not configured on this server"},
  "only the reason is split off a name that has brackets of its own");
assert.deepEqual(optionParts("375 kB/s (server limit)", "", true), {label: "375 kB/s", detail: "server limit"},
  "a disabled option's trailing brackets are its reason");
assert.deepEqual(optionParts("Direct", "Blocked by the host", true), {label: "Direct", detail: "Blocked by the host"},
  "a title is the reason even when the text does not repeat it");
assert.deepEqual(optionParts("  720p  ", undefined, false), {label: "720p", detail: ""},
  "surrounding whitespace is trimmed");
assert.deepEqual(optionParts(null, null, true), {label: "", detail: ""}, "missing text is an empty label");

const scale = [{disabled: false}, {disabled: true}, {disabled: false}, {disabled: false}];
assert.equal(nextEnabledIndex(scale, 0, 1), 2, "moving forward skips a disabled option");
assert.equal(nextEnabledIndex(scale, 2, -1), 0, "moving back skips a disabled option");
assert.equal(nextEnabledIndex(scale, 3, 1), 0, "moving forward wraps to the start");
assert.equal(nextEnabledIndex(scale, 0, -1), 3, "moving back wraps to the end");
assert.equal(nextEnabledIndex(scale, -1, 1), 0, "Home lands on the first enabled option");
assert.equal(nextEnabledIndex(scale, scale.length, -1), 3, "End lands on the last enabled option");
assert.equal(nextEnabledIndex([{disabled: true}, {disabled: true}], 0, 1), 0,
  "with nothing to move to the position stays");
assert.equal(nextEnabledIndex([], 0, 1), 0, "an empty list keeps the position");

const methods = [
  {label: "Automatic", disabled: false},
  {label: "Direct", disabled: false},
  {label: "TURN over UDP", disabled: true},
  {label: "TURN over TCP", disabled: false},
  {label: "TURN over TLS", disabled: false}
];
assert.equal(typeaheadIndex(methods, 0, "d"), 1, "a letter jumps to the option that starts with it");
assert.equal(typeaheadIndex(methods, 0, "t"), 3, "a disabled match is skipped");
assert.equal(typeaheadIndex(methods, 3, "t"), 4, "the same letter again moves to the next match");
assert.equal(typeaheadIndex(methods, 4, "t"), 3, "and wraps round to the first match");
assert.equal(typeaheadIndex(methods, 3, "turn over tl"), 4, "several letters narrow the match");
assert.equal(typeaheadIndex(methods, 3, "turn over tc"), 3, "several letters may keep the current option");
assert.equal(typeaheadIndex(methods, 0, "D"), 1, "matching ignores case");
assert.equal(typeaheadIndex(methods, 0, "x"), -1, "no match is reported as none");
assert.equal(typeaheadIndex(methods, 0, ""), -1, "an empty query matches nothing");
assert.equal(typeaheadIndex([], 0, "a"), -1, "an empty list matches nothing");

assert.equal(typeof globalThis.SlowMeetSelectPicker.optionParts, "function",
  "the module also exposes itself on globalThis for the browser");

// Every dropdown in the settings sidebar is shown as a row, and each keeps its
// <select> so the app and the browser suites can still drive it.
const indexSource = fs.readFileSync(path.join(__dirname, "..", "web", "index.html"), "utf8");
const sidebarStart = indexSource.indexOf('id="meeting-sidebar"');
const sidebarSource = indexSource.slice(sidebarStart, indexSource.indexOf("</aside>", sidebarStart));
const sidebarSelects = [
  "settings-connection-method",
  "profile", "camera-quality", "video-fps-cap", "video-bitrate-cap", "video-codec",
  "screen-fps-cap", "screen-bitrate-cap",
  "audio-upload-quality",
  "receive-quality",
  "settings-mic", "settings-camera", "settings-speaker",
  "settings-language"
];
const found = {};
for (const match of sidebarSource.matchAll(/<select id="([^"]+)"([^>]*)>/g)) {
  found[match[1]] = /data-picker="([^"]+)"/.exec(match[2])?.[1] || "";
}
assert.deepEqual(Object.keys(found), sidebarSelects, "the sidebar selects must appear in this order");
assert.deepEqual(Object.values(found), sidebarSelects.map(() => "row"), "each sidebar select must be shown as a row");
// A row's help note is found through the select's aria-describedby, so each
// note a select names has to exist.
for (const match of sidebarSource.matchAll(/<select id="([^"]+)"[^>]*aria-describedby="([^"]+)"/g)) {
  assert.ok(sidebarSource.includes(`id="${match[2]}"`), `#${match[1]} names a help note that must exist: #${match[2]}`);
}

// Upload quality explains its three differently behaving choices on the
// choices themselves (data-picker-hint), not in a paragraph under the list.
const profileSelect = /<select id="profile"[^>]*>(.*?)<\/select>/.exec(sidebarSource);
assert.ok(profileSelect, "the sidebar must contain the upload quality select");
const profileHints = {};
for (const match of profileSelect[1].matchAll(/<option value="([^"]+)"(?: data-picker-hint="([^"]*)")?>/g)) {
  profileHints[match[1]] = match[2] || "";
}
for (const value of ["auto", "custom", "custom-fixed"]) {
  assert.ok(profileHints[value], `upload quality "${value}" must carry a hint`);
}
for (const value of ["very-slow", "slow", "normal", "high", "very-good", "ultra"]) {
  assert.equal(profileHints[value], "", `upload quality "${value}" is a plain fixed step and carries no hint`);
}
assert.ok(!sidebarSource.includes('id="profile-help"'), "the upload quality paragraph is replaced by option hints");
const pickerHintSource = fs.readFileSync(path.join(__dirname, "..", "web", "js", "select-picker.js"), "utf8");
assert.ok(pickerHintSource.includes('element("span", "picker__option-hint")'), "the row list must render an option's hint");
assert.ok(pickerHintSource.includes('"data-picker-hint"]'), "a changed hint must re-render the row");

const moduleScriptAt = indexSource.indexOf('<script defer src="/js/select-picker.js"></script>');
const appScriptAt = indexSource.indexOf('<script defer src="/js/app.js"></script>');
assert.ok(moduleScriptAt !== -1, "index.html must load select-picker.js");
assert.ok(appScriptAt > moduleScriptAt, "select-picker.js must load before app.js");

// The hidden selects cannot take focus by Tab, so the sidebar focus trap must
// not count them as its last element.
const appSource = fs.readFileSync(path.join(__dirname, "..", "web", "js", "app.js"), "utf8");
assert.ok(appSource.includes("element.tabIndex >= 0 && element.offsetParent !== null && !hiddenByClosedDetails(element)"),
  "the sidebar focus trap must skip elements that Tab cannot reach");
// app.js focuses some native selects directly (cameraQuality.focus()). Focus must
// reach the visible row button instead of the hidden, aria-hidden select.
const pickerSource = fs.readFileSync(path.join(__dirname, "..", "web", "js", "select-picker.js"), "utf8");
assert.match(pickerSource, /select\.addEventListener\("focus", \(\) => picker\.root\.querySelector\("\.picker__button"\)\?\.focus\(\)\);/,
  "focus on a hidden native select must move to the row button");
// Under Automatic the resolution, frame-rate and bitrate rows check
// Automatic; picking the limit kept under it must still switch to Custom
// with that limit, so the picker reports a change for the option already
// chosen.
assert.match(pickerSource, /if \(!option\.inert\) choose\(select, option\.index, rechoose\);/,
  "picking the kept choice under a stand-in must be able to report a change");
assert.match(pickerSource, /select\.dataset\.pickerRechoose === "true"/,
  "only rows that ask for it report the kept choice again");
assert.match(appSource, /\/\/ to Custom with it\.\n\s*select\.dataset\.pickerRechoose = "true";/,
  "the resolution, frame-rate and bitrate rows must ask to be re-chosen under Automatic");
assert.match(appSource, /cameraQuality\?\.addEventListener\("change"[\s\S]{0,600}enterCustomProfile\(\);/,
  "choosing a resolution must switch upload quality to Custom");
// Safari does not focus a clicked button, so focusout never fires: an open
// list must also close on a pointer press outside it, and a click focuses
// the button so the arrow keys reach the list.
assert.match(pickerSource, /if \(open\) root\.document\.addEventListener\("pointerdown", closeOnOutsidePointer, true\);\s*else root\.document\.removeEventListener\("pointerdown", closeOnOutsidePointer, true\);/,
  "an open list must listen for outside presses, and only while open");
assert.match(pickerSource, /if \(wrapper\.contains\(event\.target\) \|\| label\?\.contains\(event\.target\)\) return;/,
  "a press on the row's label toggles the list itself and must not count as outside");
// The list must not close while the button is still held: what is under it
// would move before the release and the click would land elsewhere.
assert.match(pickerSource, /if \(pressing\) afterPress\.add\(closeAfterPress\);\s*else setOpen\(false\);/,
  "an outside press closes the row after the release, not at the press");
assert.match(pickerSource, /root\.document\.addEventListener\("pointerdown", startPress, true\);/,
  "the press must be under way before a row's own pointerdown listener runs");
assert.match(pickerSource, /buildRow\(select, id, label\?\.id \|\| "", line, label\)/,
  "the row's label must reach the outside-press check");
assert.match(pickerSource, /button\.addEventListener\("click", \(\) => \{\s*button\.focus\(\);\s*setOpen\(!open\);/,
  "clicking the row must focus its button");

// The join page shows its connection type with the same control, as a form
// field, and every type but Automatic says in a line what it does.
const joinSelect = /<select id="join-connection-method"([^>]*)>([\s\S]*?)<\/select>/.exec(indexSource);
assert.ok(joinSelect, "the join form must contain the connection-type select");
assert.match(joinSelect[1], /data-picker="field"/, "the join connection type must be shown as a picker field");
const joinOptions = [...joinSelect[2].matchAll(/<option value="([^"]+)"(?: data-picker-hint="([^"]*)")?>/g)];
assert.equal(joinOptions.length, 7);
for (const [, value, hint] of joinOptions) {
  if (value === "auto") assert.equal(hint, undefined, "Automatic is shown without details");
  else assert.ok(hint, `join connection type "${value}" must carry a hint`);
}
assert.ok(pickerSource.includes('enhanceAll(root.document.querySelector("#join-form"));'),
  "the picker must also start on the join form");
assert.ok(pickerSource.includes('kind === "field" ? ".form-field" : ".setting-line, .device-row"'),
  "a picker field is laid out by its form field, a row by its settings line");
assert.ok(!indexSource.includes("stored only in this browser"), "the join form no longer carries the stored-name note");
console.log("Select picker tests passed");
