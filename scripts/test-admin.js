const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {
  parseMetrics,
  capacityState,
  formatBitrate,
  formatSampleAge,
  classifyNetworkHealth,
  displayKbps,
  bitrateFromKbps,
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
assert.equal(formatBitrate(500000), '500 kbps');
assert.equal(formatBitrate(null), 'No data');
assert.equal(formatSampleAge(new Date('2026-09-07T00:00:00Z'), new Date('2026-09-07T00:00:04Z')), 'just now');
assert.equal(formatSampleAge(new Date('2026-09-07T00:00:00Z'), new Date('2026-09-07T00:01:00Z')), '1 minute ago');
assert.equal(classifyNetworkHealth({network_samples_total: 0}).level, 'unknown');
assert.equal(classifyNetworkHealth({network_samples_total: 1, average_rtt_ms: 280, last_packet_loss_percent: 0.4}).label, 'Watch');
assert.equal(classifyNetworkHealth({network_samples_total: 1, average_rtt_ms: 84, last_packet_loss_percent: 0.4}).label, 'Good');
assert.equal(classifyNetworkHealth({network_samples_total: 1, average_rtt_ms: 600, last_packet_loss_percent: 12}).label, 'Critical');
assert.equal(classifyNetworkHealth({network_samples_total: 1, last_video_kbps: 500}).label, 'No sample');
assert.equal(displayKbps(64000), '64');
assert.equal(bitrateFromKbps('64'), 64000);
// An untouched field must save the stored bitrate, even when kbps text cannot show it exactly.
assert.equal(bitrateFromField(displayKbps(96450), 96450), 96450, "an untouched non-kbps bitrate is not rounded on save");
assert.equal(bitrateFromField(displayKbps(64000), 64000), 64000);
assert.equal(bitrateFromField('97', 96450), 97000, "an edited field uses the typed kbps value");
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

const adminSource = fs.readFileSync(path.join(__dirname, '..', 'web/js/admin.js'), 'utf8');
const adminMarkup = fs.readFileSync(path.join(__dirname, '..', 'web/admin.html'), 'utf8');
const appSource = fs.readFileSync(path.join(__dirname, '..', 'web/js/app.js'), 'utf8');
const appMarkup = fs.readFileSync(path.join(__dirname, '..', 'web/index.html'), 'utf8');
assert.match(adminSource, /fetch\("\/config", \{cache: "no-store"\}\)/);
assert.match(adminSource, /const confirmed = await response\.json\(\);/);
assert.match(adminSource, /last_network_sample_timestamp_seconds/);
assert.match(adminSource, /document\.addEventListener\("visibilitychange"/);
assert.match(adminSource, /applyLoadedSettings\(settingsValues\)/);
assert.match(adminSource, /if \(!password\.value\) return Promise\.resolve\(false\);/);
// Blurring the password must not revert unsaved edits, and a settings GET that
// raced a save must not overwrite the saved state.
assert.match(adminSource, /function hasUnsavedEdits\(\) \{\n  return formBaseline === null \|\| JSON\.stringify\(collectSettings\(\)\) !== formBaseline;\n\}/);
assert.doesNotMatch(adminSource, /formBaseline !== null && /);
assert.match(adminSource, /captureFormBaseline\(\);\nloadPublicPolicy\(\);/);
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
assert.match(adminMarkup, /removed 30 minutes after the room becomes empty/);
assert.ok(!adminMarkup.includes('Authenticate to view'));
console.log('Admin dashboard tests passed');
