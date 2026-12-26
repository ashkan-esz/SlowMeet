const assert = require("assert/strict");
const fs = require("fs");
const path = require("path");
const {
  capOptions,
  normalizeCap,
  capNumber,
  optionAllowed,
  nearestCapOption,
  customTopLevel,
  customLadder,
  capScreenBudget,
  clampCameraLayer,
  serverLimitedLabel
} = require("../web/js/video-quality.js");

// The built-in profiles as app.js defines them.
const profiles = [
  { name: "very-slow", width: 240, height: 160, fps: 5, bitrate: 90000, audioBitrate: 24000 },
  { name: "slow", width: 360, height: 240, fps: 10, bitrate: 180000, audioBitrate: 32000 },
  { name: "normal", width: 640, height: 360, fps: 15, bitrate: 400000, audioBitrate: 48000 },
  { name: "high", width: 854, height: 480, fps: 24, bitrate: 650000, audioBitrate: 96000 },
  { name: "very-good", width: 1280, height: 720, fps: 60, bitrate: 1800000, audioBitrate: 96000 },
  { name: "ultra", width: 1920, height: 1080, fps: 30, bitrate: 3000000, audioBitrate: 96000 }
];
const presets = {
  "1080p": { width: 1920, height: 1080, fps: 30 },
  "720p": { width: 1280, height: 720, fps: 60 },
  "480p": { width: 854, height: 480, fps: 24 },
  "360p": { width: 640, height: 360, fps: 15 },
  "240p": { width: 426, height: 240, fps: 15 }
};
const openLimits = { maxVideoBitrate: 3000000, maxVideoFPS: 60 };

// Options and normalisation.
for (const [kind, options] of Object.entries(capOptions)) {
  assert.equal(options[0], "auto", `${kind} must start with auto`);
  assert.ok(Object.isFrozen(options), `${kind} options must be frozen`);
  for (const option of options) assert.equal(normalizeCap(kind, option), option);
}
assert.equal(normalizeCap("videoFps", "45"), "auto", "an unknown option is auto");
assert.equal(normalizeCap("videoFps", null), "auto");
assert.equal(normalizeCap("videoFps", 30), "30", "a number matches its option");
assert.equal(normalizeCap("nope", "30"), "auto");
assert.equal(normalizeCap("receive", "low"), "low");
assert.equal(normalizeCap("receive", "ultra"), "auto");

// Numbers: fps as is, bitrate in bits per second, auto and receive are null.
assert.equal(capNumber("videoFps", "30"), 30);
assert.equal(capNumber("videoBitrate", "1500"), 1500000);
assert.equal(capNumber("screenBitrate", "300"), 300000);
assert.equal(capNumber("videoFps", "auto"), null);
assert.equal(capNumber("videoBitrate", "999"), null);
assert.equal(capNumber("receive", "low"), null);

// Server limits disable only options above them; unknown limits allow all.
assert.equal(optionAllowed("videoFps", "60", { maxVideoFPS: 30 }), false);
assert.equal(optionAllowed("videoFps", "30", { maxVideoFPS: 30 }), true);
assert.equal(optionAllowed("videoBitrate", "3000", { maxVideoBitrate: 2000000 }), false);
assert.equal(optionAllowed("videoBitrate", "2000", { maxVideoBitrate: 2000000 }), true);
assert.equal(optionAllowed("screenBitrate", "auto", { maxVideoBitrate: 1 }), true);
assert.equal(optionAllowed("videoFps", "60", undefined), true);
assert.equal(optionAllowed("receive", "high", { maxVideoFPS: 1 }), true);

// The nearest option to a preset's values.
assert.equal(nearestCapOption("videoFps", 24), "24");
assert.equal(nearestCapOption("videoFps", 20), "24");
assert.equal(nearestCapOption("videoFps", 12.5), "10", "a tie goes to the lower option");
assert.equal(nearestCapOption("videoFps", 120), "60");
assert.equal(nearestCapOption("videoBitrate", 650000), "650");
assert.equal(nearestCapOption("videoBitrate", 90000), "150");
assert.equal(nearestCapOption("videoBitrate", 1800000), "2000");
assert.equal(nearestCapOption("videoBitrate", 0), "auto");
assert.equal(nearestCapOption("videoBitrate", NaN), "auto");

// Custom top: the preset's size and rate, and the bitrate of the first
// profile tall enough for it, when no caps are set.
assert.deepEqual(customTopLevel({ profiles, preset: presets["720p"], hostLimits: openLimits }),
  { name: "custom", width: 1280, height: 720, fps: 60, bitrate: 1800000, audioBitrate: 96000 });
assert.deepEqual(customTopLevel({ profiles, preset: presets["480p"], hostLimits: openLimits }),
  { name: "custom", width: 854, height: 480, fps: 24, bitrate: 650000, audioBitrate: 96000 },
  "480p without caps matches Automatic's top");
// Explicit caps replace the preset's rate (also upwards) and the bitrate.
assert.deepEqual(customTopLevel({ profiles, preset: presets["360p"], fpsCap: 30, bitrateCap: 1000000, hostLimits: openLimits }),
  { name: "custom", width: 640, height: 360, fps: 30, bitrate: 1000000, audioBitrate: 48000 });
// Server limits win over the participant's caps.
assert.deepEqual(customTopLevel({ profiles, preset: presets["1080p"], fpsCap: 60, bitrateCap: 3000000,
  hostLimits: { maxVideoBitrate: 1200000, maxVideoFPS: 24 } }),
{ name: "custom", width: 1920, height: 1080, fps: 24, bitrate: 1200000, audioBitrate: 96000 });
// The server's maximum quality caps the size and the default bitrate.
assert.deepEqual(customTopLevel({ profiles, preset: presets["1080p"], hostLimits: openLimits, maxIndex: 3 }),
  { name: "custom", width: 854, height: 480, fps: 30, bitrate: 650000, audioBitrate: 96000 });
// A given audio bitrate wins over the one matched by camera height.
assert.equal(customTopLevel({ profiles, preset: presets["240p"], hostLimits: openLimits, audioBitrate: 96000 }).audioBitrate, 96000);
assert.equal(customTopLevel({ profiles, preset: presets["240p"], hostLimits: openLimits }).audioBitrate, 32000);
assert.equal(customTopLevel({ profiles, preset: undefined, hostLimits: openLimits }), null);
assert.equal(customTopLevel({ profiles: [], preset: presets["360p"] }), null);

// Custom ladder: a prefix of the built-in steps below the top, then the top.
const top720 = customTopLevel({ profiles, preset: presets["720p"], fpsCap: 30, bitrateCap: 1500000, hostLimits: openLimits });
const ladder720 = customLadder(profiles, top720);
assert.deepEqual(ladder720.map((step) => step.name), ["very-slow", "slow", "normal", "high", "custom"]);
assert.ok(ladder720.every((step) => step.fps <= 30), "no step runs faster than the top");
assert.deepEqual(ladder720.slice(0, -1).map((step) => step.bitrate), profiles.slice(0, 4).map((item) => item.bitrate),
  "the built-in steps keep their bitrates");
ladder720.slice(0, -1).forEach((step, index) => assert.equal(step.name, profiles[index].name, "built-in steps are a prefix"));
// A small top gives a short ladder (the case where adaptationLevel must be clamped).
const top240 = customTopLevel({ profiles, preset: presets["240p"], hostLimits: openLimits });
assert.deepEqual(customLadder(profiles, top240).map((step) => step.name), ["very-slow", "custom"]);
const tiny = customTopLevel({ profiles, preset: presets["720p"], bitrateCap: 90000, hostLimits: openLimits });
assert.deepEqual(customLadder(profiles, tiny).map((step) => step.name), ["custom"], "a top at the floor is the whole ladder");
assert.deepEqual(customLadder(profiles, null), []);
// Lower steps above the top's rate are slowed to it.
const slowTop = customTopLevel({ profiles, preset: presets["480p"], fpsCap: 10, hostLimits: openLimits });
assert.deepEqual(customLadder(profiles, slowTop).map((step) => step.fps), [5, 10, 10, 10]);
assert.equal(profiles[2].fps, 15, "customLadder must not change the built-in profiles");

// Screen ceilings only lower the budget.
assert.deepEqual(capScreenBudget({ bitrate: 650000, fps: 24 }, { bitrate: 300000, fps: 5 }), { bitrate: 300000, fps: 5 });
assert.deepEqual(capScreenBudget({ bitrate: 650000, fps: 24 }, { bitrate: 3000000, fps: 30 }), { bitrate: 650000, fps: 24 });
assert.deepEqual(capScreenBudget({ bitrate: 650000, fps: 24 }, { bitrate: null, fps: null }), { bitrate: 650000, fps: 24 });
assert.deepEqual(capScreenBudget({ bitrate: 650000, fps: 24 }), { bitrate: 650000, fps: 24 });

// Incoming camera layer cap.
assert.equal(clampCameraLayer("high", "low"), "low");
assert.equal(clampCameraLayer("medium", "low"), "low");
assert.equal(clampCameraLayer("low", "high"), "low");
assert.equal(clampCameraLayer("high", "medium"), "medium");
assert.equal(clampCameraLayer("high", "auto"), "high");
assert.equal(clampCameraLayer("medium", undefined), "medium");
assert.equal(clampCameraLayer("weird", "low"), "weird");

// Wiring in the page and the app.
const root = path.join(__dirname, "..");
const html = fs.readFileSync(path.join(root, "web/index.html"), "utf8");
const app = fs.readFileSync(path.join(root, "web/js/app.js"), "utf8");
const moduleScript = html.indexOf('<script defer src="/js/video-quality.js"></script>');
assert.ok(moduleScript > 0, "index.html must load video-quality.js");
assert.ok(moduleScript < html.indexOf('<script defer src="/js/app.js"></script>'), "video-quality.js must load before app.js");
assert.match(html, /<option value="custom"[^>]*>Custom \(my limits\)<\/option><option value="custom-fixed"[^>]*>Custom fixed \(my limits\)<\/option><\/select>/,
  "the profile select must offer Custom and Custom fixed last");
// Custom fixed is built from the same limits as Custom but never adapts: its
// ladder is the top step alone, and the adaptation loop skips it.
assert.match(app, /if \(profile\.value === "custom-fixed"\) \{\s+const top = customTopProfile\(\);\s+return top \? \[top\] : \[\];/,
  "Custom fixed must have a one-step ladder");
assert.match(app, /function isAdaptiveProfile\(\) \{\s+return profile\.value === "auto" \|\| profile\.value === "custom";\s+\}/,
  "only Automatic and Custom may adapt");
assert.match(app, /const next = profile\.value === "custom" \? "custom" : "custom-fixed";/,
  "changing a limit under Custom must stay Custom, and from anywhere else start at Custom fixed (Adapt to network off)");
for (const id of ["video-fps-cap", "video-bitrate-cap", "screen-fps-cap", "screen-bitrate-cap", "receive-quality"]) {
  assert.match(html, new RegExp(`<select id="${id}"`), `Settings must have #${id}`);
}
assert.match(html, /<div id="receive-quality-row" class="setting-line" hidden>/, "incoming quality starts hidden");
assert.match(html, /id="effective-sending"/);
for (const key of ["meeting.videoFpsCap", "meeting.videoBitrateCap", "meeting.screenFpsCap", "meeting.screenBitrateCap", "meeting.receiveQuality"]) {
  assert.ok(app.includes(`"${key}"`), `app.js must store ${key}`);
}
assert.match(app, /if \(!options\.captureConstraintsApplied && \(options\.userInitiated \|\| !isCaptureDownStep\(videoTrack, height\)\)\) \{/,
  "a participant's change must reconfigure capture even on a down-step");
assert.match(app, /function setCameraLayer\(layer\) \{\n  layer = clampCameraLayer\(layer, receiveQualityCap\);/,
  "setCameraLayer must clamp to the incoming cap");
assert.match(app, /if \(message\.camera_layer\) message\.camera_layer = clampCameraLayer\(message\.camera_layer, receiveQualityCap\);/,
  "subscriptions must never ask above the incoming cap");
assert.match(app, /return clampCameraLayer\(cameraSenderLayers\[participantID\] \?\? cameraLayer, receiveQualityCap\);/,
  "the layer shown must follow the incoming cap");
assert.match(app, /if \(receiveQualityRow\) receiveQualityRow\.hidden = !simulcastEnabled;/,
  "incoming quality is only offered with simulcast");
// Custom drives the ladder, the pause rule and the capture frame rate.
assert.match(app, /\{ profileCount: activeLadder\(\)\.length, climbBackoff \}/);
assert.match(app, /if \(collapsed \|\| shouldPauseVideo\(isAdaptiveProfile\(\), adaptationLevel, criticalSamples\)\) \{/);
assert.match(app, /function cameraConstraintsForQuality\(quality, fpsOverride = null\) \{/);
assert.match(app, /cameraConstraints = cameraConstraintsForQuality\(selectedCameraQuality, customCaptureFps\(\)\);/);
// Each cap listener enters Custom through the shared helper, not by setting
// the select's value (which fires no change event).
assert.match(app, /if \(!screenCap\) \{\n      enterCustomProfile\(\);/);
assert.match(app, /await screenShareAdaptation\.update\(bitrate, fps, \{ reset: options\.resetScreenAdaptation === true \}\);/);
// A ladder step resolves against the active stream, so a running screen
// share keeps its own budget and the screen caps.
assert.ok(app.includes('await applyProfile(profile.value === "custom" ? "custom" : profiles[adaptationLevel].name, peer, screenStream || localStream);'),
  "the ladder step must resolve against the active stream");
// The screen in Custom follows Automatic's steps, never the camera ceilings.
assert.match(app, /const screenStep = adaptationLevel === ladder\.length - 1 \? automaticTop : Math\.min\(adaptationLevel, automaticTop\);/);
// Only a raised screen limit resets the learned screen adaptation.
assert.match(app, /resetScreenAdaptation: screenCap && raised/);
// /config moves a stored Custom profile to its real top.
assert.match(app, /videoLimitsChanged\(\{ toTop: true \}\);/);
// Stored caps are never lowered before the server's limits are known.
assert.match(app, /const allowed = !hostLimitsKnown \|\| videoQuality\.optionAllowed\(kind, option\.value, hostLimits\);/);
assert.ok(app.indexOf("let hostLimitsKnown = false;") < app.indexOf("refreshVideoCapSelects();\n"),
  "load-time restore must not touch the caps before they are declared");
assert.match(app, /function enterCustomProfile\(\) \{/);
assert.match(app, /adaptationLevel = Math\.min\(adaptationLevel, ladder\.length - 1\);/,
  "the resolver must clamp the level into the active ladder");
assert.match(app, /serverDefaultProfile && name !== "auto" && name !== "custom"/,
  "server default fps must not override Custom");

// Screen share has ceilings of its own when the server sets them. They apply
// on top of the video ceilings; a server that sets none leaves only those.
assert.equal(optionAllowed("screenFps", "30", { maxVideoFPS: 60, maxScreenFPS: 15 }), false,
  "a screen frame rate above the screen ceiling is not allowed");
assert.equal(optionAllowed("screenFps", "15", { maxVideoFPS: 60, maxScreenFPS: 15 }), true);
assert.equal(optionAllowed("screenBitrate", "3000", { maxVideoBitrate: 3000000, maxScreenBitrate: 1000000 }), false,
  "a screen bitrate above the screen ceiling is not allowed");
assert.equal(optionAllowed("screenBitrate", "1000", { maxVideoBitrate: 3000000, maxScreenBitrate: 1000000 }), true);
assert.equal(optionAllowed("screenBitrate", "1500", { maxVideoBitrate: 1000000, maxScreenBitrate: 3000000 }), false,
  "the video ceiling still bounds screen share");
assert.equal(optionAllowed("screenFps", "30", { maxVideoFPS: 30, maxScreenFPS: 0 }), true,
  "no screen ceiling leaves the video ceiling alone");
assert.equal(optionAllowed("videoFps", "30", { maxVideoFPS: 30, maxScreenFPS: 5 }), true,
  "the screen ceiling does not touch the camera");
assert.equal(optionAllowed("screenFps", "auto", { maxVideoFPS: 5, maxScreenFPS: 5 }), true, "Automatic is always allowed");
// The app reads the server's resolution and screen share settings, applies a
// starting value only where nothing was saved, and marks limited choices.
assert.match(app, /function noteServerMediaSettings\(source\)/);
for (const key of ["max_camera_quality", "default_camera_quality", "max_screen_fps", "default_screen_fps",
  "max_screen_bitrate", "default_screen_bitrate", "default_video_bitrate"]) {
  assert.ok(app.includes(key), `app.js must read ${key}`);
}
assert.match(app, /readStoredValue\("meeting\.cameraQuality"\) === null/,
  "a server default resolution must not replace a saved choice");
assert.match(app, /if \(readStoredValue\(videoCapStorageKeys\[kind\]\) !== null\) continue;/,
  "a server default limit must not replace a saved choice");
assert.match(app, /return preset && limit && preset\.height > limit\.height \? limit : preset;/,
  "a resolution above the server's maximum must resolve to the maximum");
assert.match(app, /function refreshQualityOptionLimits\(\)/, "limited choices must be marked in the rows");

// Under Automatic the Bandwidth rows name Automatic and the value in force.
const { automaticRowLabels } = require("../web/js/video-quality.js");
assert.deepEqual(
  automaticRowLabels({ profileLabel: "High", width: 854, height: 480, fps: 24, bitrate: 650000 }),
  { header: "Automatic · High", profile: "Automatic · High", cameraQuality: "Automatic · 854×480", videoFps: "Automatic · 24 FPS", videoBitrate: "Automatic · 81 kB/s" },
  "each row names Automatic and the applied value");
assert.deepEqual(
  automaticRowLabels({ profileLabel: "Normal", width: 640.4, height: 359.6, fps: 15, bitrate: 1800000 }),
  { header: "Automatic · Normal", profile: "Automatic · Normal", cameraQuality: "Automatic · 640×360", videoFps: "Automatic · 15 FPS", videoBitrate: "Automatic · 225 kB/s" },
  "sizes are rounded and the budget is written in bytes per second");
assert.equal(automaticRowLabels({ profileLabel: "Ultra", width: 1920, height: 1080, fps: 30, bitrate: 3000000 }).videoBitrate,
  "Automatic · 375 kB/s", "a whole number of kilobytes has no decimal");
assert.equal(automaticRowLabels({ profileLabel: "Slow", width: 360, height: 240, fps: 15, bitrate: 180000, cameraOff: true }).cameraQuality,
  "", "a camera that is off keeps its own row text");
assert.deepEqual(automaticRowLabels(null),
  { header: "", profile: "", cameraQuality: "", videoFps: "", videoBitrate: "" },
  "outside Automatic every row shows its own choice");
assert.deepEqual(automaticRowLabels({}),
  { header: "", profile: "", cameraQuality: "", videoFps: "", videoBitrate: "" },
  "missing values leave the rows alone");
assert.equal(automaticRowLabels({ profileLabel: "Slow", width: 360, height: 240, fps: 15, bitrate: 180000, cameraOff: true }).header,
  "Automatic · Slow", "the header names the step alone, camera on or off");
// Choosing a fixed quality sets the resolution to the profile's own size.
const { cameraQualityForHeight } = require("../web/js/video-quality.js");
for (const [name, expected] of [["very-slow", "240p"], ["slow", "240p"], ["normal", "360p"], ["high", "480p"],
  ["very-good", "720p"], ["ultra", "1080p"]]) {
  const height = profiles.find((item) => item.name === name).height;
  assert.equal(cameraQualityForHeight(presets, height), expected, `${name} should set the resolution to ${expected}`);
}
assert.equal(cameraQualityForHeight(presets, 1080, 480), "480p", "the server's maximum resolution bounds the choice");
assert.equal(cameraQualityForHeight(presets, 2160), "1080p", "a size above every preset takes the tallest");
assert.equal(cameraQualityForHeight(presets, 360, 100), "", "no preset under the limit gives none");
assert.equal(cameraQualityForHeight(null, 360), "", "no presets give none");
assert.match(app, /videoQuality\.cameraQualityForHeight\(cameraQualityPresets, selected\.height, maxCameraHeight\(\)\)/,
  "a fixed quality must set the resolution, under the server's limit");
assert.match(app, /if \(quality && selectedCameraQuality !== "off" && quality !== selectedCameraQuality\) \{/,
  "a camera that is off must stay off when the quality changes");

// Each upload quality says what it sends at most; each codec says how it
// compares with H.264. Both are shown under the option's name.
const { uploadEstimateLabel, codecEfficiencyLabel } = require("../web/js/video-quality.js");
assert.equal(uploadEstimateLabel(746000, false), "up to 93 kB/s", "a fixed quality sends up to its budget");
assert.equal(uploadEstimateLabel(746000, true), "adapts, up to 93 kB/s", "an adaptive quality says that it adapts");
assert.equal(uploadEstimateLabel(3096000, false), "up to 387 kB/s", "the budget is written in bytes per second");
assert.equal(uploadEstimateLabel(12000000, false), "up to 1.5 MB/s", "a large budget is written in MB/s");
assert.equal(uploadEstimateLabel(8000000, false), "up to 1 MB/s", "a whole megabyte has no decimal");
assert.equal(uploadEstimateLabel(0, false), "", "no budget, no label");
assert.equal(uploadEstimateLabel(undefined, true), "");
assert.match(codecEfficiencyLabel("av1"), /^about \d+% less data than H\.264/, "AV1 is compared with H.264");
assert.match(codecEfficiencyLabel("VP9"), /^about \d+% less data than H\.264/, "the codec name's case does not matter");
assert.equal(codecEfficiencyLabel("vp8"), "about the same data as H.264");
assert.equal(codecEfficiencyLabel("h264"), "the baseline the others are compared with");
assert.equal(codecEfficiencyLabel("hevc"), "", "an unknown codec gets no figure");
assert.equal(codecEfficiencyLabel(null), "");
assert.ok(Number(/\d+/.exec(codecEfficiencyLabel("av1"))[0]) > Number(/\d+/.exec(codecEfficiencyLabel("vp9"))[0]),
  "AV1 must be shown as saving more than VP9");
assert.match(app, /if \(supported\) option\.title = videoQuality\.codecEfficiencyLabel\(codec\);/,
  "a usable codec must carry its comparison");
assert.match(app, /const estimate = option\.disabled \? null : uploadEstimate\(option\.value\);/,
  "a quality the server rules out must keep its server-limit mark, not an estimate");

// Screen share and audio keep an Automatic of their own: a row left on it
// shows what that comes to, and a row with a chosen value is left alone.
const { automaticChoiceLabels } = require("../web/js/video-quality.js");
assert.deepEqual(automaticChoiceLabels({ screenFps: 24, screenBitrate: 650000, audioBitrate: 48000 }),
  { screenFps: "Automatic · 24 FPS", screenBitrate: "Automatic · 81 kB/s", audio: "Automatic · 6 kB/s" },
  "each automatic row names Automatic and its present value");
assert.deepEqual(automaticChoiceLabels({ screenFps: null, screenBitrate: 1500000, audioBitrate: null }),
  { screenFps: "", screenBitrate: "Automatic · 188 kB/s", audio: "" },
  "a row with a chosen value keeps its own text");
assert.deepEqual(automaticChoiceLabels(), { screenFps: "", screenBitrate: "", audio: "" }, "no values, no labels");
assert.match(app, /videoQuality\.automaticChoiceLabels\(/, "app.js must label the screen share and audio rows");
assert.match(app, /userVideoCaps\.screenFps === "auto" \? screen\?\.fps : null/,
  "a chosen screen share frame rate must keep its own text");
assert.match(app, /selectedAudioUploadQuality === "auto" \? sending\?\.audioBitrate : null/,
  "a chosen audio quality must keep its own text");
// The open list must agree with the closed row: under Automatic the app
// asks each of the three rows to check Automatic, not the choice kept in it.
assert.match(app, /select\.dataset\.pickerChecked = "auto";/, "the open list must check Automatic under Automatic");
assert.match(app, /if \(labels\.header\) setTextIfChanged\(bandwidthGroupHint, labels\.header\);/,
  "the Bandwidth header must show what Automatic applies");
assert.match(app, /videoQuality\.automaticRowLabels\(/, "app.js must label the rows through the module");
assert.match(app, /profile\.value === "auto" \? resolveVideoProfile\("auto"/,
  "the applied values are shown only while upload quality is Automatic");
assert.match(app, /dataset\.pickerDisplay/, "the rows take their Automatic text through data-picker-display");

// A kept choice the server's limits now rule out must not read as if it were
// sent: the row names it and what goes out instead.
assert.equal(serverLimitedLabel("Ultra (server limit)", "High"), "Ultra → High (server limit)",
  "a limited choice names what is sent instead");
assert.equal(serverLimitedLabel("Max", "16 kB/s"), "Max → 16 kB/s (server limit)",
  "an audio choice names the server's audio limit");
assert.match(app, /chosenText = chosenText\.split\(" · "\)\[0\];/,
  "the audio row drops the option's own rate so \"(server limit)\" fits the row");
assert.equal(serverLimitedLabel("Ultra", ""), "", "without what is sent there is no label");
assert.equal(serverLimitedLabel("", "High"), "", "without a choice there is no label");
assert.match(app, /const shown = label \|\| serverLimitedRowLabel\(select\);/,
  "rows not under Automatic must show a choice the server limits");
assert.match(app, /const label = serverLimitedRowLabel\(profile\) \|\|/,
  "the Bandwidth header must not keep naming a quality the server limits");

console.log("video-quality tests passed");
