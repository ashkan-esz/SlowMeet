const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {
  parseMetrics,
  capacityState,
  formatBitrate,
  formatSampleAge,
  classifyNetworkHealth,
  displayByteRate,
  bitrateFromByteRate,
  bitrateFromField,
  validateSettings,
  buildDiagnostics
} = require('../web/js/admin-utils.js');

assert.deepEqual(parseMetrics('slowmeet_active_participants 4\nslowmeet_last_rtt_ms 280.0\n'), {
  active_participants: 4,
  last_rtt_ms: 280
});
assert.equal(capacityState(4, 5).fraction, 0.8);
assert.match(capacityState(5, 5).ariaLabel, /full/);
assert.match(capacityState(1, 1).label, /participant allowed/);
// Rates are shown in bytes: 1 kB/s is 8000 bits per second, MB/s from 1000 kB/s up.
assert.equal(formatBitrate(500000), '62.5 kB/s');
assert.equal(formatBitrate(1500000), '187.5 kB/s');
assert.equal(formatBitrate(64000), '8 kB/s');
assert.equal(formatBitrate(96450), '12.1 kB/s', 'text shows at most one decimal');
assert.equal(formatBitrate(0), '0 kB/s');
assert.equal(formatBitrate(7996000), '999.5 kB/s');
assert.equal(formatBitrate(7999900), '1 MB/s', 'a value that rounds up to 1000 kB/s is shown in MB/s');
assert.equal(formatBitrate(8000000), '1 MB/s');
assert.equal(formatBitrate(20000000), '2.5 MB/s');
assert.equal(formatBitrate(null), 'No data');
assert.equal(formatBitrate(-1), 'No data');
assert.equal(formatSampleAge(new Date('2026-09-07T00:00:00Z'), new Date('2026-09-07T00:00:04Z')), 'just now');
assert.equal(formatSampleAge(new Date('2026-09-07T00:00:00Z'), new Date('2026-09-07T00:01:00Z')), '1 minute ago');
assert.equal(classifyNetworkHealth({network_samples_total: 0}).level, 'unknown');
assert.equal(classifyNetworkHealth({network_samples_total: 1, average_rtt_ms: 280, last_packet_loss_percent: 0.4}).label, 'Watch');
assert.equal(classifyNetworkHealth({network_samples_total: 1, average_rtt_ms: 84, last_packet_loss_percent: 0.4}).label, 'Good');
assert.equal(classifyNetworkHealth({network_samples_total: 1, average_rtt_ms: 600, last_packet_loss_percent: 12}).label, 'Critical');
assert.equal(classifyNetworkHealth({network_samples_total: 1, last_video_kbps: 500}).label, 'No sample');
// The inputs hold kB/s; the payload stays in bits per second.
assert.equal(displayByteRate(64000), '8');
assert.equal(displayByteRate(1500000), '187.5');
assert.equal(displayByteRate(0), '0', 'Automatic is still shown as 0');
assert.equal(displayByteRate(undefined), '');
assert.equal(bitrateFromByteRate('8'), 64000);
assert.equal(bitrateFromByteRate('187.5'), 1500000);
assert.equal(bitrateFromByteRate('0.1'), 800, 'the payload is rounded to a whole bit');
assert.ok(Number.isNaN(bitrateFromByteRate('abc')), 'invalid text is left for validation to reject');
assert.equal(bitrateFromByteRate('-1'), -1, 'a negative rate is left for validation to reject');
// The audio bitrates the meeting offers are whole numbers of kB/s.
[[24000, '3'], [32000, '4'], [48000, '6'], [64000, '8'], [96000, '12'], [128000, '16'], [256000, '32']].forEach(([bits, text]) => {
  assert.equal(displayByteRate(bits), text);
  assert.equal(bitrateFromByteRate(text), bits);
});
// An untouched field must save the stored bitrate, even when one decimal of kB/s cannot show it exactly.
assert.equal(displayByteRate(96450), '12.1');
assert.equal(bitrateFromField(displayByteRate(96450), 96450), 96450, "an untouched bitrate is not rounded on save");
assert.equal(bitrateFromField(displayByteRate(64000), 64000), 64000);
assert.equal(bitrateFromField('12.2', 96450), 97600, "an edited field uses the typed kB/s value");
// Round trip: server value in bits/s -> shown kB/s -> saved bits/s, unchanged.
// These are the server defaults, the limits and the page's own initial values.
[0, 1, 100, 24000, 32000, 48000, 64000, 96000, 96450, 100000, 128000, 250000, 256000, 500000, 512000, 1000000, 1500000,
  2500000, 3000000, 8000000, 20000000].forEach((bits) => {
  assert.equal(bitrateFromField(displayByteRate(bits), bits), bits, `${bits} bits/s survives load and save`);
});
// A rate that one decimal of kB/s shows exactly survives without the stored value too.
for (let bits = 0; bits <= 20000000; bits += 800) {
  assert.equal(bitrateFromByteRate(displayByteRate(bits)), bits, `${bits} bits/s round trips through its text`);
}
// Every value the old kbps inputs could hold (steps of 0.1 kbps) is still typeable.
for (let bits = 100; bits <= 8000000; bits += 100) {
  assert.equal(bitrateFromByteRate(String(bits / 8000)), bits, `${bits} bits/s can be typed in kB/s`);
}
assert.equal(Object.keys(validateSettings({
  max_participants: 5,
  default_video_quality: 'ultra',
  max_video_quality: 'very-good',
  max_video_bitrate: 3000000,
  max_video_fps: 60,
  max_audio_bitrate: 64000
})).length, 1);
assert.equal(validateSettings({
  max_participants: 5,
  default_video_quality: 'low',
  max_video_quality: 'high',
  max_video_bitrate: 500000,
  max_video_fps: 10,
  max_audio_bitrate: 32000
}, {default_video_fps: 15, default_audio_bitrate: 48000}).max_video_fps,
  'Maximum video FPS cannot be below the default of 15 FPS.');
assert.equal(validateSettings({
  max_participants: 5,
  default_video_quality: 'low',
  max_video_quality: 'high',
  max_video_bitrate: 500000,
  max_video_fps: 30,
  max_audio_bitrate: 32000
}, {default_video_fps: 15, default_audio_bitrate: 48000}).max_audio_bitrate,
  'Maximum audio bitrate cannot be below the default audio bitrate.');

const diagnostics = buildDiagnostics({
  capturedAt: '2026-09-03T00:00:00Z',
  metrics: {
    active_participants: 1,
    max_participants: 5,
    last_audio_kbps: 32,
    last_network_sample_timestamp_seconds: 1788393600
  },
  settings: {
    default_video_quality: 'medium',
    max_video_quality: 'high',
    max_video_bitrate: 500000,
    max_video_fps: 30,
    max_audio_bitrate: 64000,
    screen_share_enabled: true
  }
});
assert.match(diagnostics, /active_participants/);
assert.match(diagnostics, /screen_share_enabled/);
assert.match(diagnostics, /last_network_sample_timestamp_seconds/);
assert.ok(!diagnostics.includes('password'));
assert.ok(!diagnostics.includes('reconnect_token'));
// A bug report carries the service state and the room settings most likely to matter.
const roomDiagnostics = JSON.parse(buildDiagnostics({
  capturedAt: '2026-12-11T00:00:00Z',
  serviceStatus: 'Service ready',
  settings: {max_participants: 8, retain_chat_history: true, enabled_connection_methods: ['direct', 'turn-tls']}
}));
assert.equal(roomDiagnostics.service.status, 'Service ready');
assert.equal(roomDiagnostics.policy.max_participants, 8);
assert.equal(roomDiagnostics.policy.retain_chat_history, true);
assert.deepEqual(roomDiagnostics.policy.enabled_connection_methods, ['direct', 'turn-tls']);

const adminSource = fs.readFileSync(path.join(__dirname, '..', 'web/js/admin.js'), 'utf8');
const adminMarkup = fs.readFileSync(path.join(__dirname, '..', 'web/admin.html'), 'utf8');
const appSource = fs.readFileSync(path.join(__dirname, '..', 'web/js/app.js'), 'utf8');
const appMarkup = fs.readFileSync(path.join(__dirname, '..', 'web/index.html'), 'utf8');
// The password is remembered per tab and with an expiry, never in localStorage,
// and a rejected one is forgotten.
assert.match(adminSource, /saved\.expires > Date\.now\(\)/);
assert.doesNotMatch(adminSource, /localStorage/);
assert.equal(adminSource.match(/password\.value = "";\n\s+forgetPassword\(\);/g).length, 2);
assert.match(adminMarkup, /id="password-toggle"[^>]+type="button"[^>]+aria-label="Show password"/);
// Nothing but the sign-in form shows, and nothing is fetched, before the
// password is accepted.
assert.match(adminMarkup, /<div id="admin-app" class="admin-app" hidden>/);
assert.ok(adminMarkup.indexOf('id="password"') < adminMarkup.indexOf('id="admin-app"'), 'the password field is outside the hidden app');
assert.doesNotMatch(adminSource, /fetch\("\/config"/);
assert.match(adminSource, /loginView\.hidden = unlocked;\n  adminApp\.hidden = !unlocked;/);
assert.match(adminSource, /if \(document\.hidden \|\| !adminSettingsLoaded\) return;/);
assert.match(adminSource, /if \(adminSettingsLoaded\) refreshStatus\(\);/);
assert.doesNotMatch(adminSource, /^(refreshStatus|loadSettings|updateActiveNav)\(/m, 'no load-time fetch or view');
assert.match(adminSource, /const confirmed = await response\.json\(\);/);
assert.match(adminSource, /last_network_sample_timestamp_seconds/);
assert.match(adminSource, /document\.addEventListener\("visibilitychange"/);
assert.match(adminSource, /if \(!password\.value\) return Promise\.resolve\(false\);/);
// Blurring the password must not revert unsaved edits, and a settings GET that
// raced a save must not overwrite the saved state.
assert.match(adminSource, /function hasUnsavedEdits\(\) \{\n  return formBaseline === null \|\| JSON\.stringify\(collectSettings\(\)\) !== formBaseline;\n\}/);
assert.doesNotMatch(adminSource, /formBaseline !== null && /);
assert.match(adminSource, /^captureFormBaseline\(\);/m);
assert.match(adminSource, /function applyLoadedSettings\(values\) \{\n  if \(hasUnsavedEdits\(\)\) return false;/);
assert.match(adminSource, /const applied = applyLoadedSettings\(values\);/);
assert.match(adminSource, /if \(generation !== settingsGeneration\) return false;/);
assert.doesNotMatch(adminSource, /applySettingsToForm\(values\);\n      renderValidation/);
// The service rail must show network degradation whichever of /metrics or
// /health+/ready settles first in a refresh.
assert.match(adminSource, /const \[healthResult, metricsResult\] = await Promise\.allSettled\(\[refreshHealth\(\), refreshMetrics\(\)\]\);\n    if \(metricsResult\.status === "fulfilled"\) renderNetworkRail\(latestMetrics\);/);
assert.match(adminSource, /function renderNetworkRail\(values\) \{\n  if \(serviceAvailability !== "available"\) return;/);
assert.match(adminMarkup, /id="health-check"/);
assert.match(adminMarkup, /id="ready-check"/);
assert.match(adminMarkup, /id="network-health-status"/);
assert.match(adminMarkup, /id="password"[^>]+aria-describedby="password-help"/);
assert.match(adminMarkup, /id="service-label"[^>]+aria-live="polite"/);
assert.match(adminSource, /retain_chat_history/);
assert.match(adminMarkup, /id="retain-chat-history"/);
assert.match(adminSource, /enabled_connection_methods/);
assert.match(adminMarkup, /id="connection-direct"/);
assert.match(adminMarkup, /id="connection-turn-udp"/);
assert.match(adminMarkup, /id="connection-turn-tcp"/);
assert.match(adminMarkup, /id="connection-turn-tls"/);
assert.match(adminMarkup, /id="connection-turn-tcp-rotate"/);
assert.match(adminMarkup, /id="connection-turn-tls-rotate"/);
assert.match(adminSource, /"turn-tcp-rotate": document\.querySelector\("#connection-turn-tcp-rotate"\)/);

// Video codecs: the allowed list and its default travel with the other settings.
const codecSettings = {
  max_participants: 5, default_video_quality: "low", max_video_quality: "ultra",
  max_video_bitrate: 1000000, max_video_fps: 30, max_audio_bitrate: 64000,
  video_codecs: ["av1", "vp9", "vp8", "h264"], default_video_codec: "av1"
};
assert.deepEqual(validateSettings(codecSettings), {});
assert.deepEqual(Object.keys(validateSettings({...codecSettings, video_codecs: ["vp8", "vp9"]})), ["default_video_codec"],
  "a default outside the enabled codecs is rejected before it is sent");
assert.deepEqual(Object.keys(validateSettings({...codecSettings, video_codecs: ["av1"]})), ["default_video_codec"],
  "VP8 cannot be switched off");
assert.match(adminMarkup, /id="codec-vp8" type="checkbox" checked disabled/);
assert.match(adminMarkup, /<select id="default-video-codec">/);
assert.match(adminSource, /video_codecs: Object\.entries\(videoCodecFields\)/);
assert.match(adminSource, /default_video_codec: fields\.default_video_codec\.value/);
assert.match(adminSource, /field\.checked = codec === "vp8" \|\| values\.video_codecs\.includes\(codec\)/);
const codecDiagnostics = JSON.parse(buildDiagnostics({capturedAt: "2026-11-23T00:00:00Z", settings: codecSettings}));
assert.deepEqual(codecDiagnostics.policy.video_codecs, codecSettings.video_codecs);
assert.equal(codecDiagnostics.policy.default_video_codec, "av1");
assert.equal(JSON.parse(buildDiagnostics({capturedAt: "2026-11-23T00:00:00Z"})).policy.video_codecs, null);
assert.match(adminSource,
  /codecLabel\(values\.default_video_codec\)\} default \(\$\{values\.video_codecs\.map\(codecLabel\)\.join\(", "\)\}\)/,
  "the policy summary names the default codec and the allowed list");
assert.match(adminSource, /\$\{videoBitrate\}\$\{codecSummary\}`/);
assert.match(adminSource, /"turn-tls-rotate": document\.querySelector\("#connection-turn-tls-rotate"\)/);
assert.match(appSource, /option\.disabled = !method\?\.enabled/);
assert.match(appSource, /connectionMethodSwitchRequested = true/);
assert.match(appMarkup, /id="join-connection-method"/);
assert.match(appMarkup, /id="settings-connection-method"/);
// Camera resolution, screen share and default settings follow the server's rules.
const mediaSettings = {
  ...codecSettings,
  default_video_fps: 15, default_audio_bitrate: 32000,
  max_camera_quality: "1080p", default_camera_quality: "360p", default_video_bitrate: 0,
  max_screen_fps: 30, default_screen_fps: 0,
  max_screen_bitrate: 3000000, default_screen_bitrate: 0
};
assert.deepEqual(validateSettings(mediaSettings), {}, "the server defaults are valid, with 0 meaning Automatic");
assert.deepEqual(validateSettings({
  ...mediaSettings,
  max_camera_quality: "720p", default_camera_quality: "720p", default_video_bitrate: 1000000,
  default_video_fps: 30, default_audio_bitrate: 64000,
  max_screen_fps: 60, default_screen_fps: 60, max_screen_bitrate: 8000000, default_screen_bitrate: 8000000
}), {}, "a default may equal its maximum");
assert.deepEqual(validateSettings({
  ...mediaSettings, max_screen_fps: 1, default_screen_fps: 1, max_screen_bitrate: 100000, default_screen_bitrate: 100000
}), {}, "the lowest screen share limits are accepted");
const mediaErrors = (overrides) => validateSettings({...mediaSettings, ...overrides});
assert.deepEqual(mediaErrors({max_camera_quality: "4k"}),
  {max_camera_quality: "Choose a supported maximum camera resolution."});
assert.deepEqual(mediaErrors({default_camera_quality: "low"}),
  {default_camera_quality: "Choose a supported default camera resolution."});
assert.deepEqual(mediaErrors({max_camera_quality: "360p", default_camera_quality: "480p"}),
  {default_camera_quality: "Default camera resolution cannot exceed the maximum camera resolution."});
assert.deepEqual(mediaErrors({default_video_bitrate: 1000001}),
  {default_video_bitrate: "Default video bitrate cannot exceed the maximum video bitrate."});
assert.deepEqual(mediaErrors({default_video_bitrate: -1}),
  {default_video_bitrate: "Default video bitrate must be 0 (Automatic) or positive."});
assert.deepEqual(mediaErrors({default_video_bitrate: NaN}),
  {default_video_bitrate: "Default video bitrate must be 0 (Automatic) or positive."});
assert.deepEqual(mediaErrors({default_video_fps: 0}),
  {default_video_fps: "Default video FPS must be a whole number from 1 to 60."});
assert.deepEqual(mediaErrors({default_video_fps: 31}),
  {max_video_fps: "Maximum video FPS cannot be below the default of 31 FPS."},
  "the default FPS edited in the form is the one the maximum is checked against");
assert.deepEqual(mediaErrors({default_audio_bitrate: 0}),
  {default_audio_bitrate: "Default audio bitrate must be positive."});
assert.deepEqual(mediaErrors({default_audio_bitrate: 64001}),
  {max_audio_bitrate: "Maximum audio bitrate cannot be below the default audio bitrate."});
assert.deepEqual(mediaErrors({max_screen_fps: 0}),
  {max_screen_fps: "Maximum screen share FPS must be a whole number from 1 to 60."});
assert.deepEqual(mediaErrors({max_screen_fps: 61}),
  {max_screen_fps: "Maximum screen share FPS must be a whole number from 1 to 60."});
assert.deepEqual(mediaErrors({default_screen_fps: 31}),
  {default_screen_fps: "Default screen share FPS cannot exceed the maximum screen share FPS."});
assert.deepEqual(mediaErrors({default_screen_fps: 2.5}),
  {default_screen_fps: "Default screen share FPS must be 0 (Automatic) or a whole number of at least 1."});
// The server's upper limits (20000000 and 512000 bits/s) are named in kB/s
// before the server can reject them in its own words.
assert.deepEqual(mediaErrors({max_video_bitrate: 20000000}), {});
assert.deepEqual(mediaErrors({max_video_bitrate: 20000001}),
  {max_video_bitrate: "Maximum video bitrate cannot exceed 2500 kB/s."});
assert.deepEqual(mediaErrors({max_audio_bitrate: 512000}), {});
assert.deepEqual(mediaErrors({max_audio_bitrate: 512001}),
  {max_audio_bitrate: "Maximum audio bitrate cannot exceed 64 kB/s."});
// The limits are the server's (100000 to 8000000 bits/s), stated in kB/s.
assert.deepEqual(mediaErrors({max_screen_bitrate: 99999}),
  {max_screen_bitrate: "Maximum screen share bitrate must be from 12.5 to 1000 kB/s."});
assert.deepEqual(mediaErrors({max_screen_bitrate: 8000001}),
  {max_screen_bitrate: "Maximum screen share bitrate must be from 12.5 to 1000 kB/s."});
assert.deepEqual(mediaErrors({default_screen_bitrate: 99999}),
  {default_screen_bitrate: "Default screen share bitrate must be 0 (Automatic) or at least 12.5 kB/s."});
assert.deepEqual(mediaErrors({max_screen_bitrate: bitrateFromByteRate("12.5")}), {},
  "the lowest screen share rate the page names is accepted");
assert.deepEqual(mediaErrors({max_screen_bitrate: bitrateFromByteRate("1000")}), {},
  "the highest screen share rate the page names is accepted");
assert.deepEqual(mediaErrors({default_screen_bitrate: 3000001}),
  {default_screen_bitrate: "Default screen share bitrate cannot exceed the maximum screen share bitrate."});
// Every setting the form sends has an input, is read on save and is filled on load.
const mediaFieldIds = {
  default_video_fps: "default-video-fps", default_audio_bitrate: "default-audio-bitrate",
  max_camera_quality: "max-camera-quality", default_camera_quality: "default-camera-quality",
  default_video_bitrate: "default-video-bitrate",
  max_screen_fps: "max-screen-fps", default_screen_fps: "default-screen-fps",
  max_screen_bitrate: "max-screen-bitrate", default_screen_bitrate: "default-screen-bitrate"
};
Object.entries(mediaFieldIds).forEach(([key, id]) => {
  assert.ok(adminMarkup.includes(`id="${id}"`), `${key} has an input`);
  assert.ok(adminMarkup.includes(`<label for="${id}">`), `${key} has a label`);
  assert.ok(adminSource.includes(`${key}: document.querySelector("#${id}")`), `${key} is in the fields map`);
  assert.match(adminSource, new RegExp(`\\n    ${key}: (Number|bitrateFromField)?\\(?fields\\.${key}\\.value`),
    `${key} is read on save`);
  assert.match(adminSource, new RegExp(`if \\(values\\.${key}( != null)?\\) fields\\.${key}\\.value = `),
    `${key} is filled on load`);
});
["default_video_bitrate", "default_screen_fps", "default_screen_bitrate"].forEach((key) => {
  assert.ok(adminSource.includes(`if (values.${key} != null) fields.${key}.value = `),
    `${key} of 0 (Automatic) still fills its field`);
  assert.match(adminMarkup, new RegExp(`id="${mediaFieldIds[key]}"[^>]+min="0"`), `${key} accepts 0`);
});
// The six rate inputs are in kB/s, take decimals, and start at the server defaults.
const rateInputs = {
  "default-video-bitrate": {min: "0", value: 0},
  "video-bitrate": {min: "0.125", value: 500000},
  "default-screen-bitrate": {min: "0", max: "1000", value: 0},
  "max-screen-bitrate": {min: "12.5", max: "1000", value: 3000000},
  "default-audio-bitrate": {min: "0.125", value: 32000},
  "audio-bitrate": {min: "0.125", value: 256000}
};
Object.entries(rateInputs).forEach(([id, expected]) => {
  const tag = adminMarkup.match(new RegExp(`<input id="${id}"[^>]*>(<span[^>]*>([^<]*)</span>)?`));
  assert.ok(tag, `${id} is an input`);
  const attribute = (name) => (tag[0].match(new RegExp(` ${name}="([^"]*)"`)) || [])[1];
  assert.equal(tag[2], "kB/s", `${id} is labelled in kB/s`);
  assert.equal(attribute("step"), "any", `${id} accepts decimals`);
  assert.equal(attribute("min"), expected.min, `${id} has its lower limit in kB/s`);
  assert.equal(attribute("max"), expected.max, `${id} has its upper limit in kB/s`);
  assert.equal(attribute("value"), displayByteRate(expected.value), `${id} starts at the server default`);
  assert.equal(bitrateFromByteRate(attribute("value")), expected.value);
});
// No rate on the page is written in bits; only the two metric element ids keep the server's name.
assert.doesNotMatch(adminMarkup.replace(/id="(video|audio)-kbps"/g, ""), /kbps|Mbps|\bbps\b|bits per second/i);
assert.doesNotMatch(adminSource, /" kbps"|Mbps/);
assert.match(adminSource, /formatBitrate\(kilobits \* 1000\)/, "the latest media rates are converted before they are shown");
assert.match(adminSource, /metricFields\.video\.textContent = hasSamples \? formatRateMetric\(values\.last_video_kbps\)/);
assert.match(adminSource, /metricFields\.audio\.textContent = hasSamples \? formatRateMetric\(values\.last_audio_kbps\)/);
assert.equal(bitrateFromField("0", 0), 0, "an Automatic bitrate is sent as 0");
assert.equal(bitrateFromField("", undefined), 0, "an empty default bitrate is sent as 0");
assert.equal((adminMarkup.match(/0 means Automatic/g) || []).length, 3);
const mediaDiagnostics = JSON.parse(buildDiagnostics({capturedAt: "2026-12-07T00:00:00Z", settings: mediaSettings}));
Object.keys(mediaFieldIds).forEach((key) => {
  assert.equal(mediaDiagnostics.policy[key], mediaSettings[key], `${key} is in the diagnostics`);
});
// The default codec select offers only the codecs that are switched on.
assert.match(adminSource, /option\.disabled = !videoCodecFields\[option\.value\]\?\.checked;/);
assert.match(adminSource, /addEventListener\("change", syncDefaultCodecOptions\)/);
assert.match(adminMarkup, /removed 30 minutes after the room becomes empty/);
assert.ok(!adminMarkup.includes('Authenticate to view'));
// Every aria-describedby on the room page must point at an element that exists.
for (const [, id] of appMarkup.matchAll(/aria-describedby="([^"]+)"/g)) {
  assert.match(appMarkup, new RegExp(`id="${id}"`), `aria-describedby="${id}" points at a missing element`);
}
// Each 10 s refresh passes through the transient "Checking service" text. Only a settled
// state that differs from the last recorded one may reach the activity log.
assert.match(adminSource, /let lastRecordedServiceState = ""/, 'the last recorded service state is tracked');
assert.match(adminSource, /if \(settledState === lastRecordedServiceState\) return;/,
  'an unchanged settled service state is not logged again');
assert.doesNotMatch(adminSource, /changed && record && label !== "Checking service"/,
  'the activity log is not gated on the transient label text');
// The transient checking text must not reach the aria-live #service-label or #service-detail.
assert.match(adminSource, /function setServiceState[\s\S]*?if \(label === "Checking service"\) return;[\s\S]*?serviceLabel\.textContent = label;/,
  'the transient checking state returns before the aria-live label is written');
assert.doesNotMatch(adminSource, /serviceLabel\.textContent === "Checking service"/,
  'the refresh failure check does not read the transient label text');
console.log('Admin dashboard tests passed');
