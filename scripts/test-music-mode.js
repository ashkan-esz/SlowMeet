#!/usr/bin/env node
"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { applyStereoSend, addStereoReceive, isOn, captureConstraints } = require("../web/js/music-mode.js");
const { applyOpusDTX } = require("../web/js/opus-dtx.js");

const plain = "v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=rtpmap:111 opus/48000/2\r\na=fmtp:111 minptime=10;useinbandfec=1\r\n";
const stereo = plain.replace("useinbandfec=1\r\n", "useinbandfec=1;stereo=1;sprop-stereo=1\r\n");

// Sending: the remote description decides the encoder's channels, in both
// directions.
assert.equal(applyStereoSend(plain, true), stereo, "Music mode on must ask for stereo");
assert.equal(applyStereoSend(stereo, true), stereo, "Music mode on must be idempotent");
assert.equal(applyStereoSend(stereo, false), plain, "Music mode off must strip stereo the server copied back");
assert.equal(applyStereoSend(plain, false), plain);
for (const undecided of [null, undefined, "true", 1]) {
  assert.equal(applyStereoSend(stereo, undecided), stereo, `${JSON.stringify(undecided)} must pass the SDP through`);
}
assert.equal(applyStereoSend("a=fmtp:111 stereo=0;minptime=10;useinbandfec=1\n", true),
  "a=fmtp:111 minptime=10;useinbandfec=1;stereo=1;sprop-stereo=1\n", "a conflicting stereo value is replaced");
assert.equal(applyStereoSend("a=fmtp:111 useinbandfec=1;stereo=1;usedtx=1", false), "a=fmtp:111 useinbandfec=1;usedtx=1",
  "only the stereo parameters are removed");
const twoSections = plain + "m=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=fmtp:111 minptime=10;useinbandfec=1\r\n";
assert.equal(applyStereoSend(twoSections, true).split("sprop-stereo=1").length - 1, 2);
assert.equal(applyStereoSend(applyStereoSend(twoSections, true), false), twoSections);
const videoOnly = "m=video 9 UDP/TLS/RTP/SAVPF 96\r\na=fmtp:96 profile-id=0\r\n";
assert.equal(applyStereoSend(videoOnly, true), videoOnly);
assert.equal(applyStereoSend(undefined, true), undefined);

// Music mode and DTX compose: the DTX choice is forced off in app.js, and the
// two rewrites touch different parameters.
assert.equal(applyStereoSend(applyOpusDTX(plain, false), true), stereo);
assert.equal(applyOpusDTX(applyStereoSend(plain + "", true), false), stereo);

// Receiving: every local description declares stereo decoding, once.
const receive = plain.replace("useinbandfec=1\r\n", "useinbandfec=1;stereo=1\r\n");
assert.equal(addStereoReceive(plain), receive);
assert.equal(addStereoReceive(receive), receive, "an SDP that already declares stereo is returned unchanged");
assert.equal(addStereoReceive("a=fmtp:109 maxplaybackrate=48000;stereo=1;useinbandfec=1\r\n"),
  "a=fmtp:109 maxplaybackrate=48000;stereo=1;useinbandfec=1\r\n",
  "Firefox's own stereo=1 keeps its place, so the description is not rewritten");
assert.equal(addStereoReceive("a=fmtp:111 stereo=0;minptime=10;useinbandfec=1\n"), "a=fmtp:111 minptime=10;useinbandfec=1;stereo=1\n");
assert.equal(addStereoReceive(videoOnly), videoOnly);
assert.equal(addStereoReceive(undefined), undefined);

assert.equal(isOn("true"), true);
for (const stored of ["false", null, undefined, "", "yes", true]) assert.equal(isOn(stored), false);
const constraints = captureConstraints();
assert.equal(constraints.echoCancellation, false);
assert.equal(constraints.noiseSuppression, false);
assert.equal(constraints.autoGainControl, false);
assert.deepEqual(constraints.channelCount, { ideal: 2 }, "a mono microphone must still open");

const appSource = fs.readFileSync(path.join(__dirname, "..", "web/js/app.js"), "utf8");
const indexSource = fs.readFileSync(path.join(__dirname, "..", "web/index.html"), "utf8");

assert.match(appSource, /function applyRemoteSDPChoices\(sdp\) \{\s*return applyVideoCodecChoice\(applyMusicModeChoice\(applyOpusDTXChoice\(sdp\)\)\);/,
  "every remote description carries the participant's stereo choice");
assert.match(appSource, /function applyMusicModeChoice\(sdp\) \{\s*return window\.SlowMeetMusicMode\.applyStereoSend\(sdp, musicModeEffective\(\)\);/);
// Both local descriptions declare stereo decoding, and the offer sent is the
// one that was set.
assert.match(appSource, /const offer = applyLocalSDPChoices\(await currentPeer\.createOffer\(\)\);[\s\S]{0,300}await currentPeer\.setLocalDescription\(offer\);[\s\S]{0,600}sdp: offer\.sdp/);
assert.match(appSource, /const answer = applyLocalSDPChoices\(await currentPeer\.createAnswer\(\)\);\s*await currentPeer\.setLocalDescription\(answer\);/);
assert.equal((appSource.match(/currentPeer\.setLocalDescription\((?:offer|answer)\)/g) || []).length, 2);
assert.match(appSource, /function opusDTXEffective\(\) \{\s*if \(musicModeEffective\(\)\) return false;/,
  "Music mode forces DTX off");
assert.match(appSource, /function audioCaptureConstraints\(deviceID\) \{[\s\S]{0,200}musicModeEffective\(\) \? window\.SlowMeetMusicMode\.captureConstraints\(\) : \{ echoCancellation: \{ ideal: true \} \}/,
  "every microphone capture follows Music mode");
assert.doesNotMatch(appSource, /getUserMedia\(\{ audio: true \}\)/, "no microphone capture bypasses audioCaptureConstraints");
assert.match(appSource, /let musicModeStored = readStoredValue\("meeting\.musicMode"\);/);
assert.match(appSource, /musicModeSwitch\?\.addEventListener\("change", \(\) => \{[\s\S]*?writeStoredValue\("meeting\.musicMode", musicModeStored\);[\s\S]*?refreshOpusDTXSwitch\(\);[\s\S]*?replaceLocalDevice\("audio", selectedDeviceIDs\.audio\)[\s\S]*?renegotiateLocalMedia\(\)/,
  "the switch persists, re-captures the microphone and renegotiates");

// One chain for every in-call microphone re-capture, so two cannot overlap.
assert.match(appSource, /musicModeSwitch\?\.addEventListener\("change", \(\) => \{[\s\S]*?queueAudioCapture\(apply\);/);
assert.match(appSource, /settingsMic\?\.addEventListener\("change", \(\) => \{\s*const deviceID = settingsMic\.value;\s*queueAudioCapture\(\(\) => replaceLocalDevice\("audio", deviceID\)\);/);
assert.equal((appSource.match(/(?:await |=> )replaceLocalDevice\("audio"/g) || []).length, 5,
  "the switch, the Settings microphone, the join-time check, the ended-microphone recovery and the Mic button retry are the only audio re-captures");
assert.match(appSource, /function retryMicrophoneCapture\(\) \{[\s\S]*?queueAudioCapture\(async \(\) => \{[\s\S]{0,200}await replaceLocalDevice\("audio", selectedDeviceIDs\.audio, \{/,
  "the Mic button retry runs on the same capture chain");
assert.match(appSource, /queueAudioCapture\(async \(\) => \{[\s\S]{0,300}await replaceLocalDevice\("audio", selectedDeviceIDs\.audio, \{ quietFailure: true \}\)/,
  "the ended-microphone recovery runs on the same capture chain");
// A toggle during the join capture is applied once the call is set up.
assert.match(appSource, /joinCaptureMusicMode = musicModeEffective\(\);\s*const audioStream = await getUserMediaWithDeviceFallback\(/);
assert.match(appSource, /musicModeEffective\(\) !== joinCaptureMusicMode\) \{\s*queueAudioCapture\(\(\) => replaceLocalDevice\("audio", selectedDeviceIDs\.audio\)\);/);

assert.match(indexSource, /<input id="music-mode" type="checkbox"[^>]*>/, "Settings must contain the Music mode switch");
const moduleAt = indexSource.indexOf('<script defer src="/js/music-mode.js"></script>');
const appAt = indexSource.indexOf('<script defer src="/js/app.js"></script>');
assert.ok(moduleAt > 0 && appAt > moduleAt, "music-mode.js must load before app.js");

console.log("Music mode tests passed");
