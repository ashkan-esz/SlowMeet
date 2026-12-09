"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const {
  normalizePublishStats,
  describePublishStats,
  publishReport,
  publishReportChanged,
  formatRate
} = require("../web/js/media-profile.js");
const videoQuality = require("../web/js/video-quality.js");

// The rate text matches the rest of the page (bytes per second).
for (const bps of [0, 4000, 24000, 79000, 400000, 1800000, 8000000, 25000000]) {
  assert.equal(formatRate(bps), videoQuality.formatDataRate(bps), `rate text for ${bps} bps`);
}

// A full report reads back as one line per stream, camera, screen, audio.
const relayed = {
  camera: { profile: "normal", auto: true, width: 640, height: 360, fps: 15, target_kbps: 400, kbps: 312 },
  screen: { width: 1920, height: 1080, fps: 5, target_kbps: 1200, kbps: 640 },
  audio: { profile: "good", target_kbps: 48, kbps: 41 }
};
assert.deepEqual(describePublishStats(normalizePublishStats(relayed)), [
  { kind: "camera", title: "Camera", detail: "Automatic (Normal) · 640×360 · 15 FPS · max 50 kB/s", rate: "39 kB/s", off: false },
  { kind: "screen", title: "Screen", detail: "1920×1080 · 5 FPS · max 150 kB/s", rate: "80 kB/s", off: false },
  { kind: "audio", title: "Audio", detail: "Good · max 6 kB/s", rate: "5.1 kB/s", off: false }
]);

// Fixed profiles, automatic audio, and a rate not measured yet.
assert.deepEqual(describePublishStats(normalizePublishStats({
  camera: { profile: "very-good", width: 1280, height: 720, fps: 30, target_kbps: 1800, kbps: -1 },
  audio: { auto: true, target_kbps: 32, kbps: 0 }
})), [
  { kind: "camera", title: "Camera", detail: "Very good · 1280×720 · 30 FPS · max 225 kB/s", rate: "—", off: false },
  { kind: "audio", title: "Audio", detail: "Automatic · max 4 kB/s", rate: "0 kB/s", off: false }
]);

// A camera that is off and a muted microphone keep their profile and say
// so in place of a rate; a screen share is never off, only absent.
assert.deepEqual(describePublishStats(normalizePublishStats({
  camera: { profile: "normal", auto: true, off: true, width: 640, height: 360, fps: 15, target_kbps: 400, kbps: 0 },
  screen: { off: true, width: 800, height: 600, kbps: 10 },
  audio: { profile: "good", off: true, target_kbps: 48, kbps: 0 }
})), [
  { kind: "camera", title: "Camera", detail: "Automatic (Normal) · 640×360 · 15 FPS · max 50 kB/s", rate: "Off", off: true },
  { kind: "screen", title: "Screen", detail: "800×600", rate: "1.3 kB/s", off: false },
  { kind: "audio", title: "Audio", detail: "Good · max 6 kB/s", rate: "Muted", off: true }
]);
// The browser reports an off stream with no rate, whatever it measured.
assert.deepEqual(publishReport({
  camera: { profile: "slow", auto: true, off: true, width: 360, height: 240, fps: 15, targetKbps: 180, kbps: 42 },
  screen: { off: true, width: 800, height: 600, kbps: 10 },
  audio: { profile: "good", off: true, targetKbps: 48, kbps: 7 }
}), {
  camera: { profile: "slow", auto: true, off: true, width: 360, height: 240, fps: 15, target_kbps: 180, kbps: 0 },
  screen: { width: 800, height: 600, kbps: 10 },
  audio: { profile: "good", off: true, target_kbps: 48, kbps: 0 }
});

// Streams not sent are left out; nothing at all is no lines.
assert.deepEqual(describePublishStats(normalizePublishStats({ audio: { profile: "low", kbps: 3 } })), [
  { kind: "audio", title: "Audio", detail: "Low", rate: "0.4 kB/s", off: false }
]);
assert.deepEqual(describePublishStats(normalizePublishStats({ audio: { profile: "max", target_kbps: 256, kbps: 250 } })), [
  { kind: "audio", title: "Audio", detail: "Max · max 32 kB/s", rate: "31 kB/s", off: false }
]);
// Every audio upload quality the picker offers has a name here.
const { audioUploadQualityBitrates } = require("../web/js/adaptation-policy.js");
for (const quality of Object.keys(audioUploadQualityBitrates)) {
  assert.equal(publishReport({ audio: { profile: quality, kbps: 1 } }).audio.profile, quality, `audio quality ${quality}`);
}
assert.deepEqual(describePublishStats(normalizePublishStats({})), []);
assert.deepEqual(describePublishStats(null), []);
assert.equal(normalizePublishStats(undefined), null);
assert.equal(normalizePublishStats("camera"), null);

// A malformed relay never reaches the page as text: unknown profiles,
// non-integers, out-of-range and wrong-typed values read as unknown.
const hostile = normalizePublishStats({
  camera: { profile: "<img src=x>", auto: "yes", width: 1e9, height: -5, fps: 15.5, target_kbps: "400", kbps: 30000 },
  screen: { profile: "normal", auto: true, width: 800, height: 600 },
  audio: { profile: "__proto__", width: 10, kbps: 2048 }
});
assert.deepEqual(hostile.camera, { profile: "", auto: false, off: false, width: null, height: null, fps: null, targetKbps: null, kbps: null });
assert.equal(hostile.screen.profile, "", "a screen carries no profile");
assert.equal(hostile.screen.auto, false, "a screen is never automatic");
assert.deepEqual(hostile.audio, { profile: "", auto: false, off: false, width: null, height: null, fps: null, targetKbps: null, kbps: null });
assert.deepEqual(describePublishStats(hostile).map((line) => line.detail), ["", "800×600", ""]);

// The browser's own report is shaped for the server's validation.
assert.deepEqual(publishReport({
  camera: { profile: "slow", auto: true, width: 359.6, height: 240, fps: 14.7, targetKbps: 180, kbps: 151.4 },
  screen: { width: 2560, height: 1440, fps: null, targetKbps: null, kbps: null },
  audio: { profile: "", auto: true, targetKbps: 32, kbps: 30.6 }
}), {
  camera: { profile: "slow", auto: true, width: 360, height: 240, fps: 15, target_kbps: 180, kbps: 151 },
  screen: { width: 2560, height: 1440, kbps: -1 },
  audio: { auto: true, target_kbps: 32, kbps: 31 }
});
// An unnamed camera step reports as custom; values past the bounds are clamped.
assert.deepEqual(publishReport({
  camera: { profile: "step-7", width: 99999, height: 99999, fps: 500, targetKbps: 99999, kbps: 99999 },
  audio: { profile: "best", targetKbps: 5000, kbps: 5000 }
}), {
  camera: { profile: "custom", width: 8192, height: 8192, fps: 120, target_kbps: 25000, kbps: 25000 },
  audio: { profile: "best", target_kbps: 1024, kbps: 1024 }
});
assert.deepEqual(publishReport(null), {}, "nothing sent is an empty report, so the room hears streams stop");
assert.deepEqual(publishReport({ camera: null, screen: null, audio: null }), {});
// What the browser reports reads back the same way the room shows it.
assert.deepEqual(
  describePublishStats(normalizePublishStats(publishReport({
    camera: { profile: "high", auto: false, width: 854, height: 480, fps: 24, targetKbps: 650, kbps: 600 }
  }))),
  [{ kind: "camera", title: "Camera", detail: "High · 854×480 · 24 FPS · max 81 kB/s", rate: "75 kB/s", off: false }]
);

// A report goes out only when it changed enough: a stream starting or
// stopping, or a profile, size or ceiling change, at once; a rate or frame
// rate change past its step after 5 s; nothing for a steady sender.
const steady = {
  camera: { profile: "normal", auto: true, width: 640, height: 360, fps: 15, target_kbps: 400, kbps: 300 },
  audio: { auto: true, target_kbps: 48, kbps: 40 }
};
const edited = (edit) => {
  const next = JSON.parse(JSON.stringify(steady));
  edit(next);
  return next;
};
const changeCases = [
  ["first report", null, steady, 0, true],
  ["unchanged", steady, edited(() => {}), 60000, false],
  ["camera stops", steady, edited((r) => { delete r.camera; }), 0, true],
  ["screen starts", steady, edited((r) => { r.screen = { kbps: -1 }; }), 0, true],
  ["step changes", steady, edited((r) => { r.camera.profile = "slow"; }), 0, true],
  ["size changes", steady, edited((r) => { r.camera.width = 360; }), 0, true],
  ["ceiling changes", steady, edited((r) => { r.audio.target_kbps = 32; }), 0, true],
  ["camera turns off", steady, edited((r) => { r.camera.off = true; r.camera.kbps = 0; }), 0, true],
  ["microphone mutes", steady, edited((r) => { r.audio.off = true; r.audio.kbps = 0; }), 0, true],
  ["automatic changes", steady, edited((r) => { delete r.camera.auto; }), 0, true],
  ["large rate change too soon", steady, edited((r) => { r.camera.kbps = 100; }), 4999, false],
  ["large rate change later", steady, edited((r) => { r.camera.kbps = 100; }), 5000, true],
  ["small rate change", steady, edited((r) => { r.camera.kbps = 330; }), 60000, false],
  ["rate at the percent step", steady, edited((r) => { r.camera.kbps = 345; }), 60000, true],
  ["audio below the floor", steady, edited((r) => { r.audio.kbps = 33; }), 60000, false],
  ["audio at the floor", steady, edited((r) => { r.audio.kbps = 32; }), 60000, true],
  ["rate becomes unknown", steady, edited((r) => { r.camera.kbps = -1; }), 60000, true],
  ["frame rate wanders", steady, edited((r) => { r.camera.fps = 14; }), 60000, false],
  ["frame rate drops", steady, edited((r) => { r.camera.fps = 10; }), 60000, true]
];
for (const [name, previous, next, sinceLastMs, want] of changeCases) {
  assert.equal(publishReportChanged(previous, next, sinceLastMs), want, name);
}

// The page loads the helper as a browser global, before app.js.
const source = fs.readFileSync(require.resolve("../web/js/media-profile.js"), "utf8");
const browserWindow = {};
vm.runInNewContext(source, { window: browserWindow });
assert.equal(typeof browserWindow.SlowMeetMediaProfile.describePublishStats, "function");
const html = fs.readFileSync(path.join(__dirname, "..", "web/index.html"), "utf8");
const helperTag = html.indexOf('src="/js/media-profile.js"');
assert.ok(helperTag > 0 && helperTag < html.indexOf('src="/js/app.js"'), "media-profile.js loads before app.js");

// app.js reports its uploads in network_state and fills the People rows.
const app = fs.readFileSync(path.join(__dirname, "..", "web/js/app.js"), "utf8");
assert.match(app, /const mediaProfile = window\.SlowMeetMediaProfile;/);
assert.match(app, /publish: takePublishReport\(values\.timestamp\)/);
assert.match(app, /mediaProfile\.publishReportChanged\(lastSentPublish, report, now - lastSentPublishAt\)/);
// The server is told when the People panel opens and closes.
assert.match(app, /type: "publish_stats_subscription", subscribed: open/);
// The stats tick never re-resolves a profile: resolveVideoProfile can move
// the adaptation level.
const localStats = app.slice(app.indexOf("function currentLocalPublishStats("), app.indexOf("\nasync function updateEffectiveSending()"));
assert.ok(localStats.length > 0);
assert.doesNotMatch(localStats, /resolveVideoProfile\(/);
// The camera and the microphone are reported when they are not sending too.
assert.match(localStats, /off: !cameraSending/);
assert.match(localStats, /off: !audioTrack/);
assert.match(app, /message\.type === "publish_stats"/);
assert.match(app, /remotePublishStats\.delete\(leftParticipant\.id\)/);
const renderPeople = app.slice(app.indexOf("function renderPeopleList()"), app.indexOf("\nfunction updateParticipantCount()"));
assert.match(renderPeople, /peopleMediaNodes\.set\(participantID, media\)/);
assert.match(renderPeople, /updatePeopleMedia\(\);/);
// Rates change every second; they must not be part of the list's rebuild
// signature, or the list would be rebuilt every tick.
const signature = renderPeople.slice(0, renderPeople.indexOf("if (signature === peopleListSignature) return;"));
assert.doesNotMatch(signature, /PublishStats/);

console.log("media profile tests passed");
