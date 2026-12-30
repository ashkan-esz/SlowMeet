const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const appSource = fs.readFileSync(path.join(__dirname, "../web/js/app.js"), "utf8");
const adaptationSource = fs.readFileSync(
  path.join(__dirname, "../web/js/screen-share-adaptation.js"), "utf8");

const slice = (source, startMarker, endMarker) => {
  const start = source.indexOf(startMarker);
  assert.ok(start >= 0, `${startMarker} should be present`);
  const end = source.indexOf(endMarker, start + startMarker.length);
  return source.slice(start, end > start ? end : undefined);
};

// Camera device switching must retarget the capture handles, otherwise the
// OS camera stays on after "camera off" and re-enabling drops the capture.
const replaceLocalDevice = slice(appSource, "async function replaceLocalDevice(",
  "\nasync function runDeviceTest()");
assert.match(replaceLocalDevice, /localCameraStream = stream;/,
  "a video device switch must retarget the camera capture stream");
assert.match(replaceLocalDevice, /localCameraTrack = nextTrack;/,
  "a video device switch must retarget the camera capture track");
assert.match(replaceLocalDevice, /previousCameraStream\.getTracks\(\)\)[\s\S]*?captureTrack\.stop\(\)/,
  "the replaced camera capture must be stopped");

// Re-enabling must reuse a capture parked by a device switch instead of
// acquiring a second device handle (and silently failing on the guard).
const enableCameraOnce = slice(appSource, "async function enableCameraOnce(",
  "\nasync function disableCamera()");
assert.match(enableCameraOnce,
  /const reusedCapture = Boolean\(localCameraTrack && localCameraStream &&\s*\n\s*localCameraTrack\.readyState === "live" && localCameraStream\.active\);/,
  "enableCameraOnce should detect a live existing capture");
assert.match(enableCameraOnce, /if \(reusedCapture\) \{[\s\S]*?stream = localCameraStream;/,
  "enableCameraOnce should reuse the parked capture instead of acquiring again");
assert.match(enableCameraOnce, /if \(!reusedCapture\) localStream\?\.addTrack\(track\);/,
  "a reused capture must not be re-added to the local stream");

// A participant who rejoins within the tile-linger window reattaches to the
// same <audio> element; a second createMediaElementSource call throws and the
// tile used to stay silent permanently.
assert.match(appSource, /const audioElementSourceNodes = new WeakMap\(\);/,
  "media element source nodes must be cached per element");
const attachSpeakerAnalyzer = slice(appSource, "function attachSpeakerAnalyzer(",
  "\nfunction attachLocalMicrophoneAnalyzer()");
assert.match(attachSpeakerAnalyzer, /audioElementSourceNodes\.get\(source\)/,
  "reattaching must reuse the element's existing source node");
assert.match(attachSpeakerAnalyzer, /if \(!sourceNode\) \{[\s\S]*?createMediaElementSource\(source\)/,
  "only the first attach may wrap the element");

// Reconnects restore the pre-drop microphone state instead of forcing mute.
const startWebRTCAudio = slice(appSource, "audioStream.getAudioTracks().forEach((track) => {",
  "setupStream.addTrack(track);");
assert.match(startWebRTCAudio, /track\.enabled = microphoneRequested;/,
  "reconnect should restore microphone intent independently of the cleared UI");
assert.match(appSource, /let microphoneRequested = false;/,
  "new meetings must start muted");
const resetMediaConnection = slice(appSource, "function resetMediaConnection() {",
  "\nasync function startWebRTC()");
assert.doesNotMatch(resetMediaConnection, /microphoneRequested\s*=/,
  "temporarily clearing capture must not clear microphone intent");
const restoreMicrophone = new Function("track", "microphoneRequested", "mic",
  startWebRTCAudio.slice(startWebRTCAudio.indexOf("{") + 1));
for (const requested of [true, false]) {
  const track = { enabled: !requested };
  restoreMicrophone(track, requested, { getAttribute: () => "false" });
  assert.equal(track.enabled, requested,
    "reconnect must preserve intent even after the UI reports no microphone");
}
assert.match(replaceLocalDevice, /nextTrack\.enabled = microphoneRequested;/,
  "device replacement must preserve microphone intent before attaching the track");

// One unusable queued ICE candidate must not abort the offer/answer flush.
assert.match(appSource, /await Promise\.allSettled\(pendingCandidates\.splice\(0\)\.map\(\(candidate\) =>[\s\S]*?addIceCandidate\(candidate\)\.catch/,
  "queued candidate flushes must tolerate individual failures");
assert.equal((appSource.match(/Promise\.allSettled\(pendingCandidates/g) || []).length, 3,
  "the offer, answer and flushPendingCandidates paths must use the tolerant flush");

// Small bug fixes.
assert.match(appSource, /isFullscreen \? "Exit full screen" : "Full screen"/,
  "fullscreen controls must expose an exit label");
assert.match(appSource, /!event\.target\.closest\("button, \[role='button'\], a, summary[,"]/,
  "push-to-talk must not trigger while an activatable control has focus");
assert.match(appSource, /for \(const trackID of element\?\.trackIDs \|\| \[\]\) \{[\s\S]*?remoteTrackRoles\.delete\(trackID\);/,
  "forgotten participants must prune their remote track roles");
const leaveHandler = slice(appSource, "leave.addEventListener(\"click\", () => {",
  "\nrejoin?.addEventListener");
assert.match(leaveHandler, /microphoneRequested = false;/,
  "intentional leave must reset microphone intent for a muted new join");
const microphoneHandler = slice(appSource, 'mic.addEventListener("click", () => {',
  '\nraiseHand?.addEventListener');
assert.match(microphoneHandler, /microphoneRequested = !track\.enabled;\s*track\.enabled = microphoneRequested;/,
  "a genuine microphone action must update capture and durable reconnect intent together");
assert.match(leaveHandler, /unreadMessages = 0;/,
  "leaving must reset the unread badge for the next meeting");
assert.match(leaveHandler, /chatHistoryTracker\?\.reset\(\);/,
  "leaving must reset the chat history tracker");
const rejoinHandler = slice(appSource, "rejoin?.addEventListener(\"click\", () => {",
  "\nfunction requestParticipantLayout");
assert.ok(rejoinHandler.length > 0, "rejoin handler should be present");
assert.match(appSource.slice(appSource.indexOf("rejoin?.addEventListener")),
  /queueRoomRosterRefresh\(\);/,
  "rejoining must re-arm the roster preview");

// Performance: layout renders fire several times per second during active
// conversation, so redundant DOM moves, play/pause churn, and full rebuilds
// must be skipped.
const renderMeetingLayout = slice(appSource, "function renderMeetingLayout() {",
  "\nfunction requestParticipantLayout()");
assert.match(renderMeetingLayout, /if \(reorder && container\.lastElementChild !== element\.item\) container\.append\(element\.item\);/,
  "layout rendering must skip re-appending tiles already in place");
assert.match(renderMeetingLayout, /const gridInOrder = isTailInOrder\(participants, visible\);/,
  "layout rendering must skip the whole re-append when the grid is already in order");
const videoVisibility = slice(appSource, "function updateParticipantVideoVisibility(",
  "\nfunction updateParticipantPagination()");
assert.match(videoVisibility, /if \(element\.cameraVideo\.paused\) element\.cameraVideo\.play\(\)/,
  "video visibility must not restart playback that is already running");
assert.match(videoVisibility, /else if \(!element\.cameraVideo\.paused\) element\.cameraVideo\.pause\(\);/,
  "video visibility must not pause already-paused elements");
const updateDiagnostics = slice(appSource, "async function updateDiagnostics() {",
  "\nasync function runDiagnosticsUpdate()");
// A hidden tab still publishes media, so adaptation keeps sampling there, at
// a third of the rate; it used to stop entirely.
assert.match(updateDiagnostics, /if \(document\.hidden\) \{\s*hiddenDiagnosticsTicks \+= 1;\s*if \(hiddenDiagnosticsTicks % hiddenDiagnosticsEveryTicks !== 0\) return;\s*\} else \{\s*hiddenDiagnosticsTicks = 0;\s*\}/,
  "the stats loop must slow down, not stop, while the tab is hidden");
assert.match(appSource, /const hiddenDiagnosticsEveryTicks = 3;/,
  "a hidden tab samples every third tick");
const runDiagnosticsUpdate = slice(appSource, "async function runDiagnosticsUpdate() {",
  "\nfunction resolveVideoProfile(");
assert.match(runDiagnosticsUpdate, /cameraLostSincePreviousSample \+= packetDeltas\.lost/,
  "camera layer loss must use each existing RTP stream's interval deltas");
assert.doesNotMatch(runDiagnosticsUpdate, /cameraLost - previousStats\.cameraLost/,
  "track churn must not turn lifetime camera counters into apparent loss");
assert.match(appSource, /if \(diagnosticsDumpVisible\(\)\) \{\s*diagnostics\.textContent = JSON\.stringify/,
  "the diagnostics dump must be skipped while its panel is hidden");
assert.match(appSource, /function syncConnectionPopoverStats\(\) \{\n  if \(!connectionPopover \|\| connectionPopover\.hidden\) return;/,
  "popover stat mirroring must be skipped while the popover is closed");
const renderPeopleList = slice(appSource, "let peopleListSignature = \"\";",
  "\nfunction updateParticipantCount()");
assert.match(renderPeopleList, /if \(signature === peopleListSignature\) return;/,
  "the people list must skip rebuilds when its inputs are unchanged");
const runSpeakerDetection = slice(appSource, "function runSpeakerDetection(",
  "\nfunction attachSpeakerAnalyzer");
assert.match(runSpeakerDetection, /speakerDetectionIntervalMs/,
  "speaker detection must run below the animation frame rate");
assert.match(runSpeakerDetection, /1 - Math\.exp\(-sampleInterval \/ speakerLevelTimeConstantMs\)/,
  "speaker smoothing must keep its time constant at the lower sample rate");
assert.match(appSource, /while \(chatMessages\.children\.length > 300\) chatMessages\.firstElementChild\.remove\(\);/,
  "the chat rail must stay bounded on long meetings");

// Screen-share adaptation keeps learned degradation across same-budget
// refreshes (profile/config changes) and only resets when the budget changes.
const adaptationUpdate = slice(adaptationSource, "async update(bitrate, fps, options = {}) {", "},\n      sample,");
assert.match(adaptationUpdate, /if \(!reset && nextBitrate === maxBitrate && nextFrameRate === maxFrameRate\) \{/,
  "same-budget updates must preserve the adapted frame rate and resolution unless the participant reset them");

// Pass 2: a microphone enabled after a failed join-time capture must adopt
// the reserved recvonly audio transceiver and renegotiate.
assert.match(appSource, /audioTransceiver = currentPeer\.addTransceiver\("audio", \{ direction: "recvonly" \}\);/,
  "the join flow must keep the audio transceiver reference");
const replaceLocalDeviceSource = appSource.slice(
  appSource.indexOf("async function replaceLocalDevice("),
  appSource.indexOf("async function runDeviceTest()"));
assert.match(replaceLocalDeviceSource,
  /!sender && audioTransceiver && peer\?\.getTransceivers\(\)\.includes\(audioTransceiver\)[\s\S]*?audioTransceiver\.direction = "sendrecv";[\s\S]*?await audioTransceiver\.sender\.replaceTrack\(nextTrack\);[\s\S]*?await renegotiateLocalMedia\(\);/,
  "a late microphone must be adopted onto the reserved m-line and renegotiated");
// The device test must check the camera and microphone selected in Settings.
const runDeviceTestSource = slice(appSource, "async function runDeviceTest()",
  "\nfunction setLocalMediaControls()");
assert.match(runDeviceTestSource, /deviceId: \{ exact: selectedDeviceIDs\.video \}/,
  "the device test must request the selected camera");
assert.match(runDeviceTestSource, /navigator\.mediaDevices\.getUserMedia\(audioCaptureConstraints\(selectedDeviceIDs\.audio\)\)/,
  "the device test must request the selected microphone");
assert.match(runDeviceTestSource, /classList\.add\("device-test--active"\);\s*revealDeviceTest\(\);/,
  "starting the device test must bring it into view on phones");
for (const resetSite of appSource.matchAll(/videoTransceiver = undefined;/g)) {
  // both reset sites (reconnect teardown and leave) must clear the audio
  // transceiver alongside the video one
  assert.match(appSource.slice(resetSite.index, resetSite.index + 120), /audioTransceiver = undefined;/,
    "each videoTransceiver reset must also clear audioTransceiver");
}
assert.equal((appSource.match(/videoTransceiver = undefined;/g) || []).length, 2,
  "the video transceiver must be reset on reconnect teardown and leave");
assert.equal((appSource.match(/audioTransceiver = undefined;/g) || []).length, 2,
  "the audio transceiver must be reset on reconnect teardown and leave");

// The people-list signature must include camera state and incoming-video
// preference; both feed participantCameraLabel.
const peopleListSource = appSource.slice(
  appSource.indexOf("let peopleListSignature = \"\";"),
  appSource.indexOf("\nfunction updateParticipantCount()"));
assert.match(peopleListSource, /element\.item\.dataset\.camera \|\| ""/,
  "the people-list signature must track camera state");
assert.match(peopleListSource, /receiveVideoEnabled \? 1 : 0/,
  "the people-list signature must track the incoming-video preference");

// The camera reuse branch must discard a dead parked capture and fall through
// to the fresh-capture path.
const enableCameraOnceSource = appSource.slice(
  appSource.indexOf("async function enableCameraOnce("),
  appSource.indexOf("\nasync function disableCamera()"));
assert.match(enableCameraOnceSource,
  /localCameraTrack\.readyState === "live" && localCameraStream\.active/,
  "a parked capture must be live before it is reused");
assert.match(enableCameraOnceSource,
  /localCameraTrack = undefined;\n\s*localCameraStream = undefined;/,
  "a dead parked capture must be discarded");
assert.match(enableCameraOnceSource,
  /if \(localCameraTrack\) localStream\?\.removeTrack\(localCameraTrack\);\n\s*localCameraTrack = undefined;/,
  "a dead parked capture must also leave the local stream");
assert.match(appSource,
  /targetStream\?\.getVideoTracks\(\)\.find\(\(track\) => track\.readyState === "live"\)/,
  "profile constraints must target a live video track, not an ended one");

// Profile refreshes while a screen share is active must resolve against the
// screen stream so the camera-quality preset cannot cap the share's fps.
assert.ok((appSource.match(/applyProfile\(profile\.value, peer, screenStream \|\| localStream(?:, \{[^}]*\})?\)/g) || []).length >= 5,
  "profile change, config_update, adaptation, and the pre-existing sites must resolve against the active stream");
assert.match(appSource,
  /await applyProfile\((?:profile\.value === "custom" \? "custom" : )?profiles\[adaptationLevel\]\.name, peer, screenStream \|\| localStream\);/,
  "the auto-ladder step must resolve against the active screen stream, not the camera preset");

// A failed screen-share start must restore the camera only after the start
// promise has cleared; requestCameraState refuses to run while it is pending.
const toggleScreenShareSource = slice(appSource, "async function toggleScreenShare(",
  "\nasync function stopScreenShare()");
assert.match(toggleScreenShareSource,
  /startScreenShare\(\)\.then\(async \(restoreCamera\) => \{[\s\S]*?screenShareStartPromise = undefined;[\s\S]*?if \(restoreCamera\) await requestCameraState\(true\)/,
  "the camera restore must run after the share start promise is cleared");
const startScreenShareSource = slice(appSource, "async function startScreenShare(",
  "\nasync function toggleScreenShare()");
assert.doesNotMatch(startScreenShareSource, /await requestCameraState\(true\)/,
  "startScreenShare must not restore the camera while its own start promise is pending");

// An automatic video pause with the camera off and no share reports nothing.
assert.match(appSource,
  /if \(!videoSuspended && \(cameraRequested \|\| screenStream\)\) \{\s*\n\s*await setVideoSending\(false, true\);/,
  "the automatic video pause must only engage while video is actually being sent");

// Status-only connection updates must not mark metrics as sampled ("Live").
assert.match(appSource, /lastSampleAt: values\.timestamp \|\| connectionMetrics\.lastSampleAt,/,
  "a status-only metrics update must keep the previous sample time");
assert.doesNotMatch(appSource, /updateConnectionMetrics\(\{ ice: peer\?\.iceConnectionState, timestamp: Date\.now\(\) \}\)/,
  "setConnection must not stamp a sample time");

// A stat stream that disappears between ticks shrinks the byte sums; the
// bitrate deltas must not go negative.
for (const field of ["outboundKbps", "inboundKbps", "outboundAudioKbps", "inboundAudioKbps"]) {
  assert.match(appSource, new RegExp(`values\\.${field} = Math\\.max\\(0, Math\\.round\\(`),
    `${field} must be clamped at zero when a stats stream disappears`);
}

// Successful reconnects must increment the visible reconnects metric.
assert.match(appSource, /wasReconnectResume = Boolean\(reconnectToken\);/,
  "the join flow must record whether it resumed a dropped session");
assert.match(appSource, /if \(wasReconnectResume\) \{[\s\S]*?connectionMetrics\.reconnects \+= 1;/,
  "a resumed session must count a reconnect");

// Checking "Protect audio" must refresh the share control's disabled state;
// the guard inside toggleScreenShare alone leaves the button looking usable
// and silently ignoring clicks.
const audioOnlyHandler = slice(appSource, 'audioOnly?.addEventListener("change", () => {',
  "\nfunction setSelfViewVisibility(");
assert.match(audioOnlyHandler, /updateScreenShareUI\(\);/,
  "the audio-only change handler must refresh the screen-share control state");

console.log("Media fix checks passed");

// Automatic congestion pauses on fixed (non-auto) profiles must have a
// recovery path: while video is suspended the bandwidth estimate starves, so
// recovery has to key on transport health instead of the capacity estimate.
assert.match(appSource, /const suspendedHealthy = videoSuspended && pauseCondition\.transportHealthy && !critical;/,
  "the diagnostics loop must count suspended-and-healthy samples toward recovery");
assert.match(appSource, /const recoverable = pauseCondition\.good \(?\|\|/s,
  "the recovery gate must keep the good and floor-profile paths");

console.log("Media fix checks passed (adaptation recovery)");

// Pass 4: the protect-audio pause must deactivate every simulcast encoding,
// not just the first — a camera carries three and the pause exists to free
// uplink on weak connections.
// A simulcast camera resumes only the layers its capture supports (B12), and
// the write joins the profile pass's serialized chain.
const setSenderEncodingActiveSource = appSource.slice(
  appSource.indexOf("function setSenderEncodingActive("),
  appSource.indexOf("\nasync function setVideoSenderActive("));
assert.match(setSenderEncodingActiveSource,
  /fitCameraSimulcastEncodings\(parameters\.encodings, \{[^}]*sending: enabled,[\s\S]*?\} else \{\n\s+parameters\.encodings\.forEach\(\(encoding\) => \{\n\s+encoding\.active = enabled;/,
  "pausing a sender must flip all of its encodings (a simulcast camera through its layer fit)");
assert.match(setSenderEncodingActiveSource,
  /senderParameterChain = senderParameterChain\.then\(run, run\);/,
  "the pause and resume write must join the serialized sender-parameter chain");

// Video recovery must not be gated on the BWE threshold inside `good`: at the
// floor profile, recovered loss/RTT/jitter are enough.
const adaptationTick = slice(appSource, "const { poor, good, transportHealthy } = networkCondition;",
  "} else if (!critical && videoSuspended && !audioOnly?.checked && shouldRecoverVideo(recoverySamples, recoverable))");
assert.match(adaptationTick,
  /const atFloorProfile = isAdaptiveProfile\(\) && adaptationLevel === 0;/,
  "the floor profile must be detected for ungated video recovery");
assert.match(adaptationTick,
  /const recoverable = pauseCondition\.good \|\| \(atFloorProfile && !pauseCondition\.poor && !critical\) \|\| suspendedHealthy \|\| suspendedSteady;/,
  "recovery must accept floor-profile non-poor samples and healthy transports while suspended");

// ICE-restart exhaustion schedules one full reconnect instead of stranding
// the client in Offline until a manual retry.
assert.match(appSource, /function scheduleExhaustedMediaReconnect\(/,
  "exhaustion must schedule a full reconnect");
assert.equal((appSource.match(/scheduleExhaustedMediaReconnect\(targetPeer, targetSocket, generation\);/g) || []).length, 3,
  "the failed and disconnected exhaustion sites and the shared Automatic relay handoff (its fallback when an in-place switch is impossible) must schedule the reconnect");
assert.equal((appSource.match(/handOffAutomaticToRelay\(targetPeer, targetSocket, generation\)/g) || []).length, 3,
  "the handoff helper is defined once and used by the Automatic strike handoff and the direct-episode strike handoff");
assert.match(appSource, /clearTimeout\(exhaustedReconnectTimer\);\s*\n\s*exhaustedReconnectTimer = undefined;\s*\n\s*clearTimeout\(reconnectTimer\);/,
  "an intentional leave must cancel the exhausted reconnect");

// The screen-share adaptation steps back up after sustained within-budget
// samples instead of staying degraded forever.
const screenShareSource = fs.readFileSync(
  path.join(__dirname, "..", "web/js/screen-share-adaptation.js"), "utf8");
assert.match(screenShareSource, /underLimitSamplesToRecover/,
  "the screen sampler must track a recovery streak");
assert.match(screenShareSource,
  /frameRate = Math\.min\(maxFrameRate, Math\.ceil\(frameRate \* 1\.25\)\);/,
  "recovery must raise the frame rate first, mirroring the down-step");
assert.match(screenShareSource,
  /if \(nextBitrate < previousBitrate && Number\.isFinite\(lastMeasuredBitrate\) && lastMeasuredBitrate > 0\) \{/,
  "a budget cut must compare against the previous budget and seed the learned state from the measured bitrate");

// Own-link loss attribution: the diagnostics sampler must estimate the
// receiver's own link from the minimum per-stream loss (via the policy
// module), never from loss pooled across every inbound stream — pooled loss
// let one impaired sender's uplink suspend video room-wide.
assert.match(appSource,
  /selectOwnLinkMeasurements\(streamLossSamples, \{/,
  "packet loss for adaptation must come from the per-stream own-link estimate");

// Decode-side frame drops must not downgrade the SFU layer when the measured
// packet loss is zero.
const layerDecisionSource = slice(appSource, "const decodeDropsNotNetwork = ownLinkEstimate.lossPct === 0 ||",
  "setCameraLayer(layerDecision.layer);");
assert.match(layerDecisionSource,
  /decodeDropsNotNetwork \? 0 : values\.cameraDroppedFramesPct/,
  "zero-loss drops must be excluded from the layer decision");
// A server-measured download under 1 % loss excludes them too.
assert.match(layerDecisionSource,
  /ownLink\.source === "server" && Number\.isFinite\(ownLink\.lossPct\) && ownLink\.lossPct < 1 &&\s*!\(ownLinkEstimate\.lossPct >= 1\)/,
  "a server-measured download under 1 % must also exclude decode-side drops");

// A failed media setup closes the socket so the reconnect state machine
// takes over instead of stranding a live socket with no peer.
const startWebRTCCatch = slice(appSource, 'showStatus(`Media unavailable: ${error.message}`);',
  "\n}\n\nfunction syncConnectionPopoverStats");
assert.match(startWebRTCCatch, /abandonSocket\(currentSocket\);/,
  "startWebRTC failure must hand control to the reconnect state machine at once");

// Sender parameter writes are serialized across competing callers.
assert.match(appSource, /let senderParameterChain = Promise\.resolve\(\);/,
  "applyProfile must serialize sender parameter writes");
assert.match(appSource, /senderParameterChain = senderParameterChain\.then\(run, run\);/,
  "applyProfile must chain onto the sender parameter queue");

// Camera intent survives a transient reconnect-restore failure via one retry.
const restoreCatch = slice(appSource, "} catch (firstError) {",
  "showStatus(mediaAccessMessage(\"video\", error));");
assert.match(restoreCatch, /await new Promise\(\(resolve\) => setTimeout\(resolve, 250\)\);[\s\S]*?await enableCameraOnce\(\{ negotiate: false, markRequested: !audioOnly\?\.checked \}\);/,
  "a failed camera restore must retry once before dropping the intent");

// Auto-profile down-steps skip live capture reconfiguration; the encoder's
// degradation preference shrinks resolution without stalling the track. A
// participant's own change (userInitiated) reconfigures capture either way.
assert.match(appSource, /function isCaptureDownStep\(videoTrack, targetHeight\) \{/,
  "down-step detection must exist");
assert.match(appSource,
  /if \(!options\.captureConstraintsApplied && \(options\.userInitiated \|\| !isCaptureDownStep\(videoTrack, height\)\)\) \{\s*\n\s*await applyVideoCaptureConstraints/,
  "down-steps must skip capture reconfiguration");

// Inbound stat ownership: direct track and receiver owners win over the
// stats owners, key by key, in the order track id, track, receiver.
const inboundStatSource = slice(appSource, "function participantForInboundStat(",
  "\nfunction remoteMediaStream(");
const inboundContext = vm.createContext({
  remoteTrackOwners: new Map([["t1", "A"]]),
  remoteReceiverOwners: new Map([["r1", "B"]]),
});
const participantForInboundStatOf = vm.runInContext(`${inboundStatSource}\nparticipantForInboundStat`,
  inboundContext);
const statOwners = new Map([["s1", "C"], ["t9", "D"]]);
assert.equal(participantForInboundStatOf({ trackIdentifier: "t1", receiverId: "r1" }, statOwners), "A",
  "a direct track owner wins over the receiver owner");
assert.equal(participantForInboundStatOf({ trackIdentifier: "zz", receiverId: "r1" }, statOwners), "B",
  "a receiver owner is found when the track id is unknown");
assert.equal(participantForInboundStatOf({ trackIdentifier: "t9", receiverId: "r1" }, statOwners), "D",
  "a stats owner for the track id wins over a later receiver owner");
assert.equal(participantForInboundStatOf({ trackId: "s1" }, statOwners), "C",
  "a stats owner is found through the track id field");
assert.equal(participantForInboundStatOf({ trackIdentifier: "", trackId: undefined }, statOwners), undefined,
  "a stat with no known key has no owner");

// Camera layer flow: only remote cameras whose flowing layer set changed are
// re-picked, and only when they have a tile on the page.
const flowingCameraSource = slice(appSource, "function updateFlowingCameraLayers(",
  "\nfunction setCameraLayer(");
const pickedCameras = [];
const flowingContext = vm.createContext({
  flowingRemoteVideoTrackIDs: new Set(["x1"]),
  remoteCameraLayerTracks: new Map([
    ["A", new Map([["low", { id: "x1" }], ["high", { id: "x2" }]])],
    ["B", new Map([["low", { id: "y1" }]])],
    ["C", new Map([["low", { id: "z1" }]])],
  ]),
  participantElements: new Map([["A", { name: "A" }], ["B", { name: "B" }]]),
  showSelectedRemoteCamera: (element) => pickedCameras.push(element.name),
});
const runFlowingCameras = (flowing) => {
  pickedCameras.length = 0;
  flowingContext.nextFlowing = flowing;
  vm.runInContext(`${flowingCameraSource}\nupdateFlowingCameraLayers(nextFlowing);`, flowingContext);
  return [...pickedCameras];
};
assert.deepEqual(runFlowingCameras(new Set(["x1"])), [],
  "an unchanged flowing set re-picks no camera");
assert.deepEqual(runFlowingCameras(new Set(["x1", "x2", "y1", "z1"])), ["A", "B"],
  "only cameras whose flowing layers changed are re-picked, and C has no tile");
assert.deepEqual(runFlowingCameras(new Set(["x1", "x2", "y1", "z1"])), [],
  "a repeated flowing set re-picks no camera");
assert.ok(flowingContext.flowingRemoteVideoTrackIDs.has("z1") && flowingContext.flowingRemoteVideoTrackIDs.size === 4,
  "the flowing set is replaced by the new one");

// A removed speaker analyzer also drops the level it last reported.
const removeSpeakerSource = slice(appSource, "function removeSpeakerAnalyzer(",
  "\nfunction resetSpeakerDetection(");
assert.match(removeSpeakerSource, /speakerLevels\.delete\(participantID\)/,
  "removing a speaker analyzer must drop its stored level");

// Remote voices run through the AudioContext once it wraps their element, so a
// speaker change must move the context's sink as well as the element's.
const setSpeakerOutputSource = slice(appSource, "async function setSpeakerOutput(",
  "\nasync function replaceLocalDevice(");
const speakerSinkCalls = { element: [], context: [] };
const speakerContext = {
  setSinkId: (id) => { speakerSinkCalls.context.push(id); return Promise.resolve(); },
};
const speakerSandbox = {
  audioContext: speakerContext,
  remoteAudioElements: new Set([{
    setSinkId: (id) => { speakerSinkCalls.element.push(id); return Promise.resolve(); },
  }]),
  selectedDeviceIDs: { speaker: "" },
  setSelectedDevice: () => {},
  refreshDeviceSelectors: async () => [],
  showToast: () => assert.fail("a supported speaker change must not show the unsupported toast"),
};
vm.runInNewContext(`${setSpeakerOutputSource}\nthis.setSpeakerOutput = setSpeakerOutput;`, speakerSandbox);
async function checkSpeakerOutputSinks() {
  await speakerSandbox.setSpeakerOutput("headset-1");
  assert.deepEqual(speakerSinkCalls.context, ["headset-1"],
    "a speaker change must set the AudioContext sink so analyzed remote audio follows it");
  assert.deepEqual(speakerSinkCalls.element, ["headset-1"],
    "a speaker change must still set each remote element's sink");
}

// Hiding self-view while another participant is pinned must drop only the
// local pin; the invalid-id branch used to clear the whole pin list.
const setPinnedSource = slice(appSource, "function setPinnedParticipant(",
  "\nfunction setParticipantTileHidden(");
const pinSandbox = {
  localParticipantID: "me",
  selfViewVisible: false,
  pinnedParticipantIDs: ["alice", "me"],
  automaticPinnedParticipantID: null,
  automaticPinDismissedPairKey: null,
  pinnedBeforeLeave: new Map(),
  participantPairKey: () => null,
  participantElements: new Map([["alice", { item: { classList: { toggle() {} } } }],
    ["me", { item: { classList: { toggle() {} } } }]]),
  meetingViewState: {},
  participants: { classList: { toggle() {} }, dataset: {} },
  updateParticipantAriaLabel: () => {},
  updateParticipantPagination: () => {},
  renderMeetingLayout: () => {},
  pinParticipant: (ids, id) => [...ids, id].slice(-2),
  unpinParticipant: (ids, id) => ids.filter((item) => item !== id),
};
vm.runInNewContext(`${setPinnedSource}\nthis.setPinnedParticipant = setPinnedParticipant;`, pinSandbox);
pinSandbox.setPinnedParticipant("me");
assert.deepEqual(pinSandbox.pinnedParticipantIDs, ["alice"],
  "hiding self-view must unpin only the local participant");

// Enter on the tile's participant menu button must reach the button's own
// activation instead of being swallowed as a tile focus gesture.
const tileKeydownSource = slice(appSource, "meetingLayoutHost.addEventListener(\"keydown\"",
  "meetingLayoutHost.addEventListener(\"click\"");
assert.match(tileKeydownSource, /if \(event\.key === "Enter" && innerControl\) return;/,
  "Enter on a control inside a tile must not be prevented by the tile handler");
assert.ok(tileKeydownSource.indexOf("innerControl) return;") < tileKeydownSource.indexOf("event.preventDefault();"),
  "the inner-control guard must run before the Enter preventDefault");

// A lost Space keyup (focus left the window mid-hold) must end push-to-talk,
// otherwise the microphone stays open and the next tap toggles the wrong way.
const pushToTalkBlurSource = slice(appSource, "window.addEventListener(\"blur\", () => {\n  if (!pushToTalkActive)",
  "\nfunction mountDebugParticipants(");
assert.match(pushToTalkBlurSource, /if \(!pushToTalkActive\) return;\s*pushToTalkActive = false;\s*releasePushToTalkMicrophone\(\);/,
  "losing window focus must end an active push-to-talk and mute the microphone");
const pushToTalkKeyupSource = slice(appSource, "document.addEventListener(\"keyup\", (event) => {",
  "\n});");
assert.match(pushToTalkKeyupSource, /releasePushToTalkMicrophone\(\);/,
  "releasing Space must end push-to-talk through the release helper");
assert.doesNotMatch(pushToTalkKeyupSource + pushToTalkBlurSource, /mic\.click\(\)/,
  "a push-to-talk release must not click Mic directly, which retries a missing capture");
const pushToTalkReleaseSource = slice(appSource, "function releasePushToTalkMicrophone() {", "\n}\n");
assert.match(pushToTalkReleaseSource, /if \(!microphoneCaptureMissing\(\)\) \{\s*mic\.click\(\);\s*return;\s*\}\s*microphoneRequested = false;/,
  "a push-to-talk release with no working microphone must mute the intent instead of retrying");
assert.doesNotMatch(pushToTalkReleaseSource, /retryMicrophoneCapture/,
  "a push-to-talk release must never retry the microphone capture");

// Space scrolls the chat log and the People list, and pickers, menus and the
// chat log read letters themselves: none of them may toggle the mic. The
// single-key shortcuts can be turned off; Ctrl/Cmd+D keeps working.
const shortcutSource = slice(appSource, "const keyOwningWidgets =", "\ndocument.addEventListener(\"pointerdown\"");
assert.match(shortcutSource, /const singleKeys = singleKeyShortcutsEnabled && !event\.target\.closest\(keyOwningWidgets\);/,
  "single-key shortcuts must honour the setting and skip widgets that own their keys");
assert.match(shortcutSource, /const plainKey = singleKeys && !\(event\.ctrlKey/,
  "letter shortcuts must be gated by the single-key check");
assert.match(shortcutSource, /else if \(singleKeys && event\.key === " "[\s\S]*?#chat-rail, #meeting-sidebar"\)\)/,
  "push-to-talk must not fire from the chat rail or the sidebar");
// Ctrl/Cmd+D stays outside the single-key setting and works while typing.
const meetingKeySource = slice(appSource, "const isFormField = event.target.matches(", "\ndocument.addEventListener(\"pointerdown\"");
const micChordAt = meetingKeySource.indexOf('if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "d") {');
assert.ok(micChordAt > 0, "Ctrl/Cmd+D must toggle the microphone");
assert.ok(micChordAt < meetingKeySource.indexOf("if (isFormField) return;"),
  "Ctrl/Cmd+D must be handled before form fields are skipped, so it works from the chat composer");
assert.ok(!/singleKeys[^\n]*"d"/.test(meetingKeySource), "Ctrl/Cmd+D must not depend on the single-key setting");
assert.match(appSource, /const keyOwningWidgets = "\[role='combobox'\], \[role='listbox'\], \[role='menu'\], \[role='log'\]";/,
  "comboboxes, listboxes, menus and the chat log must own their keys");
assert.match(appSource, /applySingleKeyShortcuts\(readStoredValue\("meeting\.keyShortcuts"\) !== "false"\);/,
  "the single-key shortcut choice must be restored from storage");
const participantMenuKeys = slice(appSource, "participantMenu?.addEventListener(\"keydown\"",
  "\ndocument.addEventListener(\"pointerdown\"");
assert.match(participantMenuKeys, /!\(event\.ctrlKey \|\| event\.metaKey \|\| event\.altKey\)\) \{[\s\S]*?event\.stopPropagation\(\);\s*const match =/,
  "every printable key in the participant menu is type-ahead, even without a match");
// Holding a key auto-repeats keydown; a toggle must fire once per press.
assert.match(shortcutSource, /const plainKey = singleKeys && [^\n]*&& !event\.repeat;/,
  "held letter shortcuts must not auto-repeat their toggle");
assert.match(meetingKeySource, /event\.key\.toLowerCase\(\) === "d"\) \{[\s\S]*?event\.preventDefault\(\);\s*if \(!event\.repeat\) mic\.click\(\);/,
  "a held Ctrl/Cmd+D must toggle the microphone once");

// The toolbar accessible name is built from the visible label and count
// badge, so both must be current before updateControlLabel runs.
const controlLabelSource = slice(appSource, "function updateControlLabel(button, label) {", "\n}\n");
const controlLabelContext = { setControlHint: () => {} };
vm.runInNewContext(`${controlLabelSource}\n}\nthis.updateControlLabel = updateControlLabel;`, controlLabelContext);
const fakeControl = (id, text, badgeText) => {
  const attributes = {};
  const parts = {
    "[data-control-label]": { textContent: text },
    ".count-badge": badgeText === undefined ? null : { textContent: badgeText, hidden: false }
  };
  return {
    id,
    parts,
    querySelector: (selector) => parts[selector],
    setAttribute: (name, value) => { attributes[name] = value; },
    attributes
  };
};
const handButton = fakeControl("raise-hand", "Lower hand");
controlLabelContext.updateControlLabel(handButton, "Lower hand");
assert.equal(handButton.attributes["aria-label"], "Lower hand");
const chatButton = fakeControl("chat", "Chat", "3");
controlLabelContext.updateControlLabel(chatButton, "Open chat");
assert.equal(chatButton.attributes["aria-label"], "3 Chat: Open chat");
// The count stays a word of its own whether or not the label is shown, so
// the markup keeps whitespace between the icon (with its badge) and the label.
const indexSource = fs.readFileSync(path.join(__dirname, "../web/index.html"), "utf8");
for (const id of ["chat", "participants-button"]) {
  assert.match(indexSource, new RegExp(`<button id="${id}"[^\\n]*?</span></span> <span data-control-label>`),
    `#${id} needs a space between its count badge and its label`);
}
chatButton.parts[".count-badge"].hidden = true;
controlLabelContext.updateControlLabel(chatButton, "Close chat");
assert.equal(chatButton.attributes["aria-label"], "Close chat");
const raisedHandsSource = slice(appSource, "function updateRaisedHandsUI() {", "\n}\n");
assert.ok(raisedHandsSource.indexOf("label.textContent = raised") <
  raisedHandsSource.indexOf("updateControlLabel(raiseHand"),
  "Raise hand must update its visible label before its accessible name");
// A pending hand change must not disable the focused button (focus would drop);
// the click handler ignores presses instead.
assert.doesNotMatch(raisedHandsSource, /raiseHand\.disabled =/,
  "Raise hand must not be disabled while its change is pending");
assert.match(raisedHandsSource, /raiseHand\.setAttribute\("aria-disabled", String\(pendingHandState !== undefined\)\)/);
assert.match(slice(appSource, "raiseHand?.addEventListener(\"click\", () => {", "\n});\n"),
  /if \(pendingHandState !== undefined\) return;/, "Raise hand must ignore presses while pending");
// Rebuilding the People list must put focus back on the participant's Show
// tile button, or on the list once that tile is shown.
const peopleRebuildSource = slice(appSource, "function renderPeopleList() {", "\nfunction updateParticipantCount()");
assert.match(peopleRebuildSource, /if \(participantID === refocusParticipantID\) refocusTarget = showTile;/);
assert.match(peopleRebuildSource, /refocusTarget\?\.focus\(\{ preventScroll: true \}\);/);
const chatOpenSource = slice(appSource, "function setChatOpen(open, trigger = null, restoreFocus = true) {", "\n}\n");
assert.ok(chatOpenSource.indexOf("chatBadge.hidden = true") <
  chatOpenSource.indexOf('updateControlLabel(chatToggle, open ? "Close chat" : "Open chat")'),
  "opening chat must hide the unread badge before relabelling, or the name keeps the stale count");
const leaveSource = slice(appSource, "leave.addEventListener(\"click\", () => {", "\n});\n");
assert.match(leaveSource, /chatBadge\.hidden = true;[\s\S]*?updateControlLabel\(chatToggle, "Open chat"\);/,
  "leaving must relabel Chat after hiding its badge");

// Hand-raise failures are toasts: system lines in a closed chat go unseen.
const sendHandStateSource = slice(appSource, "function sendHandState(raised) {", "\n}\n");
assert.doesNotMatch(sendHandStateSource, /addChatSystem\(/,
  "hand-raise failures must not be reported only in the chat log");
assert.equal((sendHandStateSource.match(/showToast\("[^"]+", "warning"\);/g) || []).length, 2,
  "both hand-raise failures must show a warning toast");

// IME composition keys (Enter commits, Escape cancels) must not send chat or
// close panels; Safari reports the committing Enter as keyCode 229.
const imeSource = slice(appSource, "function isImeKeyEvent(event) {", "\n}");
const imeContext = {};
vm.runInNewContext(`${imeSource}\n}\nthis.isImeKeyEvent = isImeKeyEvent;`, imeContext);
assert.equal(imeContext.isImeKeyEvent({ isComposing: true, keyCode: 13 }), true);
assert.equal(imeContext.isImeKeyEvent({ isComposing: false, keyCode: 229 }), true);
assert.equal(imeContext.isImeKeyEvent({ isComposing: false, keyCode: 13 }), false);
assert.match(appSource, /chatInput\?\.addEventListener\("keydown", \(event\) => \{\n\s*if \(isImeKeyEvent\(event\)\) return;/,
  "the chat composer must ignore IME composition keys");
assert.match(appSource, /if \(meeting\.hidden\) return;\n\s*if \(isImeKeyEvent\(event\)\) return;/,
  "the meeting-wide key handler must ignore IME composition keys");

// Escape closes one layer per press, topmost first: pickers, the connection
// popover, the open panel, full screen, then an expanded tile.
const escapeSource = slice(appSource, '  if (event.key === "Escape") {',
  '  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "d") {');
function escapeHarness(open) {
  const closed = [];
  const layer = (name) => ({ hidden: !open.includes(name) });
  const sandbox = {
    closed,
    chatEmojiPicker: layer("chat-emoji"),
    reactionPicker: layer("reactions"),
    connectionPopover: layer("popover"),
    chatRail: layer("chat"),
    meetingViewState: { openPanel: open.includes("chat") ? "chat" : open.includes("settings") ? "settings" : "none" },
    meeting: { classList: { contains: (name) => name === "sidebar-open" && open.includes("settings") } },
    document: {
      fullscreenElement: null,
      exitFullscreen: () => { closed.push("fullscreen"); return Promise.resolve(); },
    },
    stageFocusParticipantID: open.includes("stage") ? "p2" : undefined,
    setChatEmojiPickerOpen: () => closed.push("chat-emoji"),
    setReactionPickerOpen: () => closed.push("reactions"),
    setConnectionPopoverOpen: () => closed.push("popover"),
    closeOpenPanel: () => closed.push("panel"),
    clearStageFocus: () => closed.push("stage"),
    showToast() {},
  };
  sandbox.document.fullscreenElement = open.includes("fullscreen") ? sandbox.meeting : null;
  vm.runInNewContext(`(function (event) {\n${escapeSource}\n})({ key: "Escape" });`, sandbox);
  return closed;
}
assert.deepEqual(escapeHarness(["chat", "chat-emoji", "stage"]), ["chat-emoji"],
  "Escape must close the chat emoji picker before the chat rail");
assert.deepEqual(escapeHarness(["chat", "reactions", "stage"]), ["reactions"],
  "Escape must close the reaction picker before the chat rail or the expanded tile");
assert.deepEqual(escapeHarness(["popover", "stage"]), ["popover"],
  "Escape must close the connection popover before the expanded tile");
assert.deepEqual(escapeHarness(["settings", "stage", "fullscreen"]), ["panel"],
  "Escape must close an open panel before full screen or the expanded tile");
assert.deepEqual(escapeHarness(["stage", "fullscreen"]), ["fullscreen"],
  "Escape must leave full screen before clearing the expanded tile");
assert.deepEqual(escapeHarness(["stage"]), ["stage"], "Escape must finally clear the expanded tile");
assert.deepEqual(escapeHarness([]), [], "Escape with nothing open must do nothing");
const emojiPickerKeys = slice(appSource, "function bindEmojiPickerKeys(", "\n}\n");
assert.match(emojiPickerKeys, /event\.key === "ArrowRight" \|\| event\.key === "ArrowDown"/,
  "the role=menu emoji pickers must move between items with the arrow keys");
assert.match(emojiPickerKeys, /addEventListener\("focusout"[\s\S]*?setOpen\(false, false\);/,
  "an emoji picker must close when focus moves elsewhere");
assert.match(appSource, /bindEmojiPickerKeys\(reactionPicker, reactions, setReactionPickerOpen\);\nbindEmojiPickerKeys\(chatEmojiPicker, chatEmoji, setChatEmojiPickerOpen\);/,
  "both emoji pickers must get the menu keys");

// The sidebar and chat rail are modal dialogs only where they cover the stage
// (900 px and narrower); wider they sit beside the toolbar and must not trap Tab.
const railModalitySource = slice(appSource, "function railsAreModal() {", "\nsyncRailModality();");
function railRoles(matches) {
  const rail = () => ({ attributes: {}, setAttribute(name, value) { this.attributes[name] = value; }, removeAttribute(name) { delete this.attributes[name]; } });
  const sandbox = { overlayRailQuery: { matches }, meetingSidebar: rail(), chatRail: rail(), participantsButton: rail(), more: rail(), mobilePeople: rail() };
  sandbox.meetingSidebar.attributes["aria-modal"] = "true";
  sandbox.more.attributes["aria-haspopup"] = "dialog";
  vm.runInNewContext(`${railModalitySource}\nsyncRailModality();`, sandbox);
  return [sandbox.meetingSidebar.attributes, sandbox.chatRail.attributes,
    [sandbox.participantsButton, sandbox.more, sandbox.mobilePeople].map((trigger) => trigger.attributes["aria-haspopup"] || null)];
}
assert.deepEqual(railRoles(true), [{ role: "dialog", "aria-modal": "true" }, { role: "dialog", "aria-modal": "true" }, ["dialog", "dialog", "dialog"]]);
assert.deepEqual(railRoles(false), [{ role: "complementary" }, { role: "complementary" }, [null, null, null]],
  "wide rails are not dialogs, so their triggers must not announce one");
assert.match(appSource, /const overlayRailQuery = typeof window\.matchMedia === "function"\n\s*\? window\.matchMedia\("\(max-width: 900px\)"\)/,
  "rail modality must follow the 900 px overlay breakpoint in style.css");
assert.match(meetingKeySource, /if \(event\.key === "Tab" && railsAreModal\(\) && meeting\.classList\.contains\("sidebar-open"\)\)/,
  "the sidebar focus trap must apply only while the sidebar is modal");
assert.match(meetingKeySource, /if \(event\.key === "Tab" && railsAreModal\(\) && chatRail && !chatRail\.hidden/,
  "the chat focus trap must apply only while the chat rail is modal");

// People and More share the sidebar: each says "Close" only for its own panel,
// and the connection chip's expanded state belongs to its popover alone.
const sidebarLabelSource = slice(appSource, "function sidebarPanelShowing(panel) {", "\nfunction setSidebarOpen(");
function sidebarLabels(sidebarOpen, openPanel, incomingVideoOn = true) {
  const sandbox = {
    meeting: { classList: { contains: (name) => name === "sidebar-open" && sidebarOpen } },
    meetingViewState: { openPanel },
  };
  vm.runInNewContext(`${sidebarLabelSource}\nthis.result = [participantsButtonLabel(), moreButtonLabel(${incomingVideoOn})];`, sandbox);
  return [...sandbox.result];
}
assert.deepEqual(sidebarLabels(true, "people"), ["Close participants", "Open more meeting controls"]);
assert.deepEqual(sidebarLabels(true, "settings"), ["Open participants", "Close meeting controls"]);
assert.deepEqual(sidebarLabels(false, "none", false), ["Open participants", "Open more meeting controls. Incoming video is off."]);
const setSidebarOpenSource = slice(appSource, "function setSidebarOpen(", "\ncloseSidebar.addEventListener(");
assert.doesNotMatch(setSidebarOpenSource, /connection\.setAttribute\("aria-expanded"/,
  "opening the sidebar must not mark the connection chip expanded");
assert.match(setSidebarOpenSource, /participantsButton\?\.setAttribute\("aria-expanded", String\(activePanel === "people"\)\)/,
  "People must report expanded only while its own panel shows");
assert.match(setSidebarOpenSource, /more\?\.setAttribute\("aria-expanded", String\(activePanel === "settings"\)\)/,
  "More must report expanded only while its own panel shows");
assert.match(appSource, /if \(enteringMeeting\) \{[\s\S]{0,800}participantFocusStatus\.textContent = "";\n\s*setTimeout\(/,
  "joining must clear the status first so a rejoin announces again");

// Joining and leaving hide the focused control; focus must land on the new
// screen's heading (never Mic, where Space toggles the microphone).
assert.match(appSource, /const enteringMeeting = meeting\.hidden;[\s\S]{0,400}document\.querySelector\("#meeting-title"\)\?\.focus\(/,
  "joining must move focus from the hidden join form to the meeting heading");
assert.match(appSource, /participantFocusStatus\.textContent = "Joined the meeting\.";/,
  "joining must be announced once");
assert.match(appSource, /if \(meetingEnded\) meetingEnded\.hidden = false;[\s\S]{0,200}document\.querySelector\("#meeting-ended-title"\)\?\.focus\(/,
  "leaving must move focus to the meeting-ended heading");

// A screen share on another page reveals that page once; Previous and Next must
// still move the user afterwards instead of snapping back on every pass.
const paginationSource = [
  slice(appSource, "function subscribedRemoteCameraIDs() {", "\n// cameraLayerForParticipant"),
  slice(appSource, "function updateParticipantPagination(", "\nfunction setParticipantPage("),
  slice(appSource, "function setParticipantPage(", "\nfunction markLocalParticipant("),
].join("\n");
const paginationElements = new Map();
for (let index = 0; index < 12; index += 1) {
  paginationElements.set(`remote-${index}`, { item: { hidden: false, classList: { toggle() {}, remove() {} } } });
}
paginationElements.set("me", { item: { hidden: false, classList: { toggle() {}, remove() {} } } });
const paginationSandbox = {
  participants: { classList: { toggle() {} }, dataset: {} },
  participantElements: paginationElements,
  hiddenParticipantIDs: new Set(),
  localParticipantID: "me",
  selfViewVisible: false,
  screenShareOwner: "remote-10",
  revealedScreenShareOwner: undefined,
  pinnedParticipantIDs: [],
  revealedPinnedKey: "",
  participantPage: 0,
  participantPageSize: 9,
  focusedParticipantID: undefined,
  participantMenuOwner: undefined,
  participantPagination: null,
  participantPageStatus: null,
  participantPagePrevious: null,
  participantPageNext: null,
  receiveVideoEnabled: true,
  requestParticipantLayout: () => {},
  closeParticipantMenu: () => {},
  updateParticipantAriaLabel: () => {},
  sendVideoSubscriptions: () => {},
};
vm.runInNewContext(`${paginationSource}\nthis.updateParticipantPagination = updateParticipantPagination;` +
  "\nthis.setParticipantPage = setParticipantPage;", paginationSandbox);
paginationSandbox.updateParticipantPagination();
assert.equal(paginationSandbox.participantPage, 1,
  "a screen share on another page must reveal that page once");
paginationSandbox.setParticipantPage(-1);
assert.equal(paginationSandbox.participantPage, 0,
  "Previous must move off the sharer's page while the share continues");
// Next on the second-to-last page disables itself; keyboard focus must move
// to Previous rather than fall to the page body.
const fakePageButton = () => {
  const button = { disabled: false, focus() { paginationSandbox.document.activeElement = button; } };
  return button;
};
paginationSandbox.participantPagePrevious = fakePageButton();
paginationSandbox.participantPageNext = fakePageButton();
paginationSandbox.document = { activeElement: paginationSandbox.participantPageNext };
paginationSandbox.setParticipantPage(1);
assert.equal(paginationSandbox.participantPageNext.disabled, true, "Next is disabled on the last page");
assert.equal(paginationSandbox.document.activeElement, paginationSandbox.participantPagePrevious,
  "focus must move from the disabled Next to Previous");
paginationSandbox.setParticipantPage(-1);
assert.equal(paginationSandbox.document.activeElement, paginationSandbox.participantPageNext,
  "focus must move from the disabled Previous to Next");
// When people leave and the pager hides, both buttons are disabled; focus
// must land on the grid rather than fall to the page body.
paginationSandbox.participants.focus = () => { paginationSandbox.document.activeElement = paginationSandbox.participants; };
for (let index = 9; index < 12; index += 1) paginationElements.delete(`remote-${index}`);
paginationSandbox.updateParticipantPagination();
assert.equal(paginationSandbox.participantPageNext.disabled, true, "an unpaginated grid disables Next");
assert.equal(paginationSandbox.document.activeElement, paginationSandbox.participants,
  "focus on a page button must move to the grid when the pager hides");

// Leaving an expanded tile must not pull focus out of the chat rail; focus only
// moves back while it is still in the meeting or was lost with the tile.
const stageFocusSource = slice(appSource, "function stageFocusMayMoveFocus(", "\nfunction clearStageFocus(");
const stageFocusSandbox = {
  document: { activeElement: "chat-input", body: "body-node" },
  // The body check is what detects focus lost with a removed tile.
  meetingLayoutHost: { contains: (node) => node === "tile-in-host" },
};
vm.runInNewContext(`${stageFocusSource}\nthis.stageFocusMayMoveFocus = stageFocusMayMoveFocus;`, stageFocusSandbox);
assert.equal(stageFocusSandbox.stageFocusMayMoveFocus(undefined), false,
  "focus in the chat rail must not be moved by a stage-focus cleanup");
stageFocusSandbox.document.activeElement = "body-node";
assert.equal(stageFocusSandbox.stageFocusMayMoveFocus(undefined), true,
  "focus lost to the body (for example after a tile was removed) may be restored");
stageFocusSandbox.document.activeElement = "tile-in-host";
assert.equal(stageFocusSandbox.stageFocusMayMoveFocus(undefined), true,
  "focus still inside the meeting layout may be restored");

// Off-screen reaction bubbles must fan out on the same 4-column grid as their badge.
const reactionOffsetSource = slice(appSource, "  let fallbackIndex = 0;", "\n    const bubbleTarget = tileVisible");
assert.match(reactionOffsetSource, /reaction\.style\.setProperty\("--reaction-stage-offset-y", `\$\{Math\.floor\(fallbackIndex \/ 4\) \* 44\}px`\);/,
  "the badge offset must use the 4-column grid");
assert.match(reactionOffsetSource, /bubble\.style\.setProperty\("--reaction-stage-offset-y", `\$\{Math\.floor\(fallbackIndex \/ 4\) \* 44\}px`\);/,
  "the bubble offset must use the same 4-column grid as the badge");

// Audio senders get high priority over the camera on a thin uplink, set in the
// same setParameters write as the audio bitrate cap (no extra call, no delay).
const audioSenderLoop = slice(appSource, "for (const sender of targetPeer.getSenders()) {\n    if (sender.track?.kind !== \"audio\") continue;",
  "\n}\n\n// isCaptureDownStep");
assert.match(audioSenderLoop, /parameters\.encodings\[0\]\.maxBitrate = audioBitrate;/,
  "the audio sender path must keep its bitrate cap");
assert.match(audioSenderLoop, /parameters\.encodings\[0\]\.priority = "high";/,
  "the audio sender path must set priority high");
// networkPriority "high" on the audio sender made the cameras send half
// again as much at the lowest level and cost the audio on a full shared
// link (B33); it must not come back unmeasured.
assert.doesNotMatch(audioSenderLoop, /encodings\[0\]\.networkPriority\s*=/,
  "the audio sender path must not set networkPriority (B33: it raised audio loss on a full link from 10 % to 18 %)");

// The Enable remote audio button must hide only after every play() succeeds,
// and stay visible while any remote audio is still blocked.
assert.match(appSource, /enableAudio\.hidden = !blocked \|\| remoteAudioElements\.size === 0;/,
  "Enable remote audio must be hidden only when audio is not blocked");
assert.doesNotMatch(appSource, /enableAudio\.hidden = blocked \|\| remoteAudioElements\.size === 0;/);

// Automatic screen rows must resolve the screen profile even when nothing is
// shared: an undefined screenStream would otherwise fall back to localStream
// and resolve the camera's values.
assert.match(appSource, /resolveVideoProfile\(profile\.value, screenStream, \{ forScreen: true \}\)/,
  "the Automatic screen rows must pass forScreen explicitly");

// Turning Protect audio off must lift the audio-only pause even when the camera
// was not on: setVideoSending(cameraRequested) left videoSuspended set (item 4).
assert.doesNotMatch(appSource, /setVideoSending\(cameraRequested\)/,
  "unchecking Protect audio must not pass cameraRequested as the suspension state");
assert.match(appSource, /Lift the audio-only pause whatever the camera state/);

// Camera device switches must share one chain; a direct replaceLocalDevice
// call lets overlapping switches leave an ended camera track in localStream (item 24).
assert.match(appSource, /queueVideoCapture\(\(\) => replaceLocalDevice\("video", deviceID\)\)/);
assert.doesNotMatch(appSource, /addEventListener\("change", \(\) => replaceLocalDevice\("video"/);

// The join-page roster must be re-armed on show even when the ICE refresh
// fails; an early return on !refreshed froze the list (item 28).
assert.doesNotMatch(appSource, /if \(!refreshed\) return;/,
  "a failed ICE refresh must not skip the roster refresh on tab show");
assert.match(appSource, /    if \(!welcomeGrid\.hidden\) refreshRoomRoster\(\);\n  \}\);/);
assert.match(appSource, /function resolveVideoProfile\(name, targetStream = localStream, \{ forScreen = targetStream === screenStream \} = \{\}\)/);


// A camera picked in Settings while the camera is off (or a share turned it
// off) is only saved: opening it would light the camera while the button
// says off. A capture kept while video is paused is still replaced.
const cameraOffGuard = replaceLocalDevice.indexOf('if (kind === "video" && (!localCameraTrack || screenStream)) {');
assert.ok(cameraOffGuard >= 0 && cameraOffGuard < replaceLocalDevice.indexOf("getUserMediaWithDeviceFallback("),
  "a camera switch with the camera off must return before opening the device");
assert.match(replaceLocalDevice.slice(cameraOffGuard, cameraOffGuard + 300), /await refreshDeviceSelectors\(\);\s*return false;/,
  "a saved-only camera choice still refreshes the pickers");
assert.doesNotMatch(appSource, /The camera will switch after screen sharing stops\./,
  "no toast promises a switch that a share never performs");

// A camera that ends on its own turns the camera off, so the button and the
// other participants stop showing a camera that sends nothing.
const watchCameraEnded = slice(appSource, "function watchLocalCameraEnded(", "\n}\n");
assert.match(watchCameraEnded, /if \(track !== localCameraTrack\) return;/,
  "only the current camera's end matters");
assert.match(watchCameraEnded, /turnOffEndedCamera\(\);/,
  "a camera that ends in the foreground is turned off");
const turnOffEndedCamera = slice(appSource, "function turnOffEndedCamera(", "\n}\n");
assert.match(turnOffEndedCamera, /void requestCameraState\(false, \{ force: true \}\);/,
  "an ended camera must be turned off, which also tells the others");
assert.match(turnOffEndedCamera, /if \(audioOnly\?\.checked\) cameraBeforeAudioOnly = false;/,
  "a dead capture must not come back as camera on when audio-only ends");
assert.match(turnOffEndedCamera, /showToast\("Camera disconnected\./);

// A phone ends (or mutes) the captures when the page goes to the background:
// the camera stays on and both are reopened when the page shows again.
const backgroundCheck = watchCameraEnded.indexOf("if (pageInBackgroundRecently()) {");
assert.ok(backgroundCheck >= 0 && backgroundCheck < watchCameraEnded.indexOf("turnOffEndedCamera();"),
  "a camera ended by backgrounding must not be turned off");
const watchMicEnded = slice(appSource, "function watchLocalMicrophoneEnded(", "\n}\n");
assert.match(watchMicEnded, /if \(document\.hidden\) \{[^}]*sendMediaState\(\);\s*return;\s*\}/,
  "a microphone ended in the background waits for the page to show before reopening");
const resumeCaptures = slice(appSource, "function resumeCapturesAfterBackground(", "\n}\n");
assert.match(resumeCaptures, /if \(audioTrack\?\.readyState === "ended"\) recoverEndedMicrophone\(audioTrack, false\);/,
  "an ended microphone is reopened on return");
assert.match(resumeCaptures, /if \(cameraCapture\.readyState === "ended"\) \{\s*reopenCameraAfterBackground\(cameraCapture\);/,
  "an ended camera is reopened on return");
assert.match(resumeCaptures, /cameraCapture === localCameraTrack && cameraCapture\.muted/,
  "a camera still muted after return is reopened");
const reopenCamera = slice(appSource, "function reopenCameraAfterBackground(", "\n}\n");
assert.match(reopenCamera, /replaceLocalDevice\("video", selectedDeviceIDs\.video, \{ quietFailure: true \}\)/,
  "the camera is reopened in place, keeping the sender");
assert.match(reopenCamera, /staleTrack\.readyState === "ended"[^]*turnOffEndedCamera\(\);/,
  "a camera that cannot be reopened is turned off as before");
assert.match(appSource, /pageShownAt = performance\.now\(\);\s*resumeCapturesAfterBackground\(\);/,
  "showing the page resumes the captures");
assert.match(replaceLocalDevice, /\} else \{\s*watchLocalCameraEnded\(nextTrack\);/,
  "a camera adopted from Settings is watched too");

// A microphone that failed at join, or ended with no other one, leaves the
// Mic button usable: it retries the capture instead of doing nothing.
const localControls = slice(appSource, "function setLocalMediaControls() {", "\nfunction enqueuePeerNegotiation(");
assert.match(localControls, /mic\.disabled = !audioAvailable && \(!localStream \|\| !peer \|\| meeting\.hidden\);/,
  "the Mic button stays enabled in a call without a microphone");
assert.match(localControls, /statusRouter\?\.clear\("microphone"\);/,
  "the microphone failure message goes once a capture works");
assert.match(microphoneHandler, /if \(microphoneCaptureMissing\(\)\) \{\s*retryMicrophoneCapture\(\);\s*return;\s*\}/,
  "the Mic button retries a missing capture");
assert.match(appSource, /mic\.getAttribute\("aria-pressed"\) === "false" &&\s*!microphoneCaptureMissing\(\) &&/,
  "holding Space must not start a microphone retry that stays live after release");
const retryMicrophone = slice(appSource, "function retryMicrophoneCapture() {", "\n}\n");
assert.match(retryMicrophone, /if \(microphoneRetryPending \|\|/, "one retry at a time");
assert.match(retryMicrophone, /microphoneRequested = previousRequested;\s*showStatus\(microphoneUnavailableMessage\(failure\), microphoneStatusOptions\);/,
  "a failed retry restores the mute intent and says why");
assert.match(appSource, /\} catch \(error\) \{\s*showStatus\(microphoneUnavailableMessage\(error\), microphoneStatusOptions\);/,
  "the join-time microphone failure uses in-call copy that clears itself");
const messageContext = { navigator: {} };
vm.runInNewContext(`${slice(appSource, "function mediaAccessMessage(", "\nconst { hashName")}
this.mediaAccessMessage = mediaAccessMessage; this.microphoneUnavailableMessage = microphoneUnavailableMessage;`,
messageContext);
assert.match(messageContext.microphoneUnavailableMessage(new TypeError("x")), /secure connection/,
  "an insecure origin names HTTPS as the cause");
messageContext.navigator.mediaDevices = { getUserMedia() {} };
for (const name of ["NotAllowedError", "NotReadableError", "NotFoundError", "AbortError"]) {
  const message = messageContext.microphoneUnavailableMessage({ name });
  assert.match(message, /select Mic to try again\.$/i, `${name} points at the Mic button`);
  assert.doesNotMatch(message, /join/i, `${name} gives no pre-join advice in the call`);
}

// A fixed upload quality's resolution is not kept by Automatic: the size it
// replaced comes back, unless a resolution was chosen by hand meanwhile.
const fixedQualitySource = `var selectedCameraQuality = "720p";
var lastCameraQuality = "720p";
var cameraQualityBeforeFixed = "";
var cameraQuality = { value: "720p" };
var profile = { value: "auto" };
var userVideoCaps = {};
var stored = {};
var toasts = [];
var cameraQualityPresets = {};
var videoQuality = {
  nearestCapOption: (kind, value) => String(value),
  cameraQualityForHeight: (presets, height) => height <= 240 ? "240p" : height <= 360 ? "360p" : "720p"
};
function writeStoredValue(key, value) { stored[key] = value; }
function maxCameraHeight() { return 1080; }
function refreshVideoCapSelects() {}
function refreshCameraConstraints() {}
function usesCustomLimits() { return false; }
function showToast(message) { toasts.push(message); }
${slice(appSource, "function fillCameraCapsFromProfile(", "\n// The Settings selects show the stored ceilings;")}
this.run = (code) => eval(code);`;
const qualityContext = {};
vm.runInNewContext(fixedQualitySource, qualityContext);
const quality = qualityContext.run;
quality("fillCameraCapsFromProfile({ fps: 15, bitrate: 150, height: 240 })");
assert.equal(quality("selectedCameraQuality"), "240p", "a fixed quality is sent at its own size");
quality("fillCameraCapsFromProfile({ fps: 15, bitrate: 300, height: 360 })");
assert.equal(quality("cameraQualityBeforeFixed"), "720p",
  "a hop between fixed qualities keeps the participant's own resolution");
quality("restoreCameraQualityBeforeFixed()");
assert.equal(quality("selectedCameraQuality"), "720p", "Automatic gets the replaced resolution back");
assert.equal(quality("cameraQuality.value"), "720p", "the Resolution row shows it");
assert.equal(quality("stored['meeting.cameraQuality']"), "720p", "and it is saved");
assert.equal(quality("stored['meeting.cameraQualityBeforeFixed']"), "", "the saved size is used once");
quality("fillCameraCapsFromProfile({ fps: 15, bitrate: 150, height: 240 }); selectedCameraQuality = 'off'");
quality("restoreCameraQualityBeforeFixed()");
assert.equal(quality("selectedCameraQuality"), "off", "a camera turned off stays off");
assert.equal(quality("lastCameraQuality"), "720p", "and turns back on at the replaced resolution");
const profileHandler = slice(appSource, 'profile.addEventListener("change", async () => {', "\n});\n");
assert.match(profileHandler, /if \(profile\.value === "auto"\) \{[^}]*restoreCameraQualityBeforeFixed\(\);/,
  "choosing Automatic restores the replaced resolution");
const cameraQualityHandler = slice(appSource, 'cameraQuality?.addEventListener("change", async () => {', "\n});\n");
assert.match(cameraQualityHandler, /if \(value !== "off"\) \{[^}]*setCameraQualityBeforeFixed\(""\);/,
  "a resolution chosen by hand is kept by Automatic");

// The camera button turns a saved Resolution "Off" into the last resolution
// instead of refusing, and offers to lift Protect audio rather than pointing
// at a hidden setting.
quality("selectedCameraQuality = 'off'; lastCameraQuality = '480p'; leaveCameraResolutionOff()");
assert.equal(quality("selectedCameraQuality"), "480p", "the camera turns on at the last resolution");
assert.equal(quality("cameraQuality.value"), "480p", "the Resolution row follows");
assert.match(quality("toasts.at(-1)"), /480p/, "the change is announced");
const cameraClick = slice(appSource, 'camera.addEventListener("click", async (event) => {', "\n});\n");
assert.doesNotMatch(cameraClick, /cameraQuality\?\.focus\(\)/, "no focus on the hidden native select");
assert.match(cameraClick, /showActionToast\([^)]*Protect audio[\s\S]*?audioOnly\.dispatchEvent\(new Event\("change"\)\);[\s\S]*?requestCameraState\(true\)/,
  "Protect audio gets an action that turns it off and starts the camera");
assert.match(cameraClick, /if \(requestedTarget\) leaveCameraResolutionOff\(\);\s*await requestCameraState\(requestedTarget/);
assert.match(slice(appSource, "function updateScreenShareUI() {", "\nfunction requestScreenShare("),
  /audioOnly\?\.checked && screenShareEnabled \? "Share screen: off while Protect audio is on"/,
  "the disabled Share button says why, but only when Protect audio is what blocks it");
assert.match(cameraClick, /\}, camera\);/, "the action returns keyboard focus to the camera button");
const actionToastSource = slice(appSource, "function showActionToast(", "\n// The muted-speech warning");
assert.match(actionToastSource, /if \(hadFocus\) returnFocus\?\.focus\(\);/, "activating the action keeps keyboard focus");
assert.match(actionToastSource, /toast\.matches\(":hover, :focus-within"\)/, "a hovered or focused action toast does not expire");

// A missing chosen device falls back to the default visibly: one warning, the
// picker shows the default, and the device is offered once when it returns.
const fallbackSource = `var selectedDeviceIDs = { audio: "mic-1", video: "" };
var toasts = []; var refreshes = 0; var meeting = { hidden: false }; var available = false;
var navigator = { mediaDevices: { getUserMedia: async (constraints) => {
  if (constraints.audio?.deviceId && !available) throw Object.assign(new Error("gone"), { name: "OverconstrainedError" });
  return { constraints };
} } };
var mic = {}; var camera = {}; var lastAction = null;
function showToast(message) { toasts.push(message); }
function showActionToast(message, label, onAction) { toasts.push(message); lastAction = onAction; }
function setSelectedDevice(kind, id) { selectedDeviceIDs[kind] = id; }
async function refreshDeviceSelectors() { refreshes += 1; return []; }
function isUnavailableDeviceError(error) { return error?.name === "NotFoundError" || error?.name === "OverconstrainedError"; }
${slice(appSource, "const deviceFallbackKinds = new Set();", "\nasync function refreshDeviceSelectors()")}
${slice(appSource, "function offerReturnedDevices(", "\nfunction isUnavailableDeviceError(")}
${slice(appSource, "function showDeviceFallbackToast(", "\nasync function setSpeakerOutput(")}
this.run = (code) => eval(code);`;
const fallbackContext = {};
vm.runInNewContext(fallbackSource, fallbackContext);
const fallback = fallbackContext.run;
const preferredMic = { audio: { deviceId: { exact: "mic-1" } } };
async function checkDeviceFallback() {
  await fallback("getUserMediaWithDeviceFallback('audio', 'mic-1', " + JSON.stringify(preferredMic) + ", { audio: {} })");
  assert.equal(fallback("shownDeviceID('audio')"), "", "the picker shows the default that is captured");
  assert.equal(fallback("selectedDeviceIDs.audio"), "mic-1", "the choice itself stays saved");
  assert.equal(fallback("toasts.length"), 1, "the fallback is announced");
  await fallback("getUserMediaWithDeviceFallback('audio', 'mic-1', " + JSON.stringify(preferredMic) + ", { audio: {} })");
  assert.equal(fallback("toasts.length"), 1, "a repeated fallback is announced once");
  fallback("offerReturnedDevices([{ kind: 'audioinput', deviceId: 'mic-1', label: 'Headset' }])");
  fallback("offerReturnedDevices([{ kind: 'audioinput', deviceId: 'mic-1', label: 'Headset' }])");
  assert.equal(fallback("toasts.length"), 2, "a returned device is offered once");
  assert.match(fallback("toasts[1]"), /^Headset is connected again/);
  fallback("available = true");
  await fallback("getUserMediaWithDeviceFallback('audio', 'mic-1', " + JSON.stringify(preferredMic) + ", { audio: {} })");
  assert.equal(fallback("shownDeviceID('audio')"), "mic-1", "a capture of the chosen device shows it again");
  // The fallback toast can make the default the saved choice, so a device
  // that is gone for good is not retried and announced on every join.
  fallback("available = false");
  await fallback("getUserMediaWithDeviceFallback('audio', 'mic-1', " + JSON.stringify(preferredMic) + ", { audio: {} })");
  assert.match(fallback("toasts.at(-1)"), /^Your chosen microphone is not available/);
  fallback("lastAction()");
  assert.equal(fallback("selectedDeviceIDs.audio"), "", "Use system default saves the default");
  assert.equal(fallback("deviceFallbackKinds.size"), 0, "and ends the fallback state");
}
assert.match(slice(appSource, "function setDeviceOptions(", "\nconst deviceStorageKeys"), /preferredDeviceID \?\? previous/,
  "an empty preferred id selects System default, not the failed pick left in the select");

// Unlabelled devices are named by kind, and the placeholder a browser lists
// before permission is not offered as a second System default.
{
  const optionsSandbox = {
    Option: function Option(text, value) { Object.assign(this, { text, value, disabled: false }); }
  };
  vm.runInNewContext(`${slice(appSource, "function setDeviceOptions(", "\nconst deviceStorageKeys")}
this.setDeviceOptions = setDeviceOptions;`, optionsSandbox);
  const makeSelect = () => ({
    value: "", options: [],
    replaceChildren(...options) { this.options = options; },
    append(option) { this.options.push(option); }
  });
  const listed = (select) => select.options.map((option) => `${option.text}|${option.value}${option.disabled ? "|disabled" : ""}`);
  const camera = makeSelect();
  optionsSandbox.setDeviceOptions(camera, [{ deviceId: "", label: "" }], "Camera", "camera", "");
  assert.deepEqual(listed(camera), ["System default|", "Allow camera access to choose a camera|permission-needed|disabled"]);
  assert.equal(camera.value, "");
  const speaker = makeSelect();
  optionsSandbox.setDeviceOptions(speaker, [{ deviceId: "", label: "" }], "Speaker", "microphone", "");
  assert.deepEqual(listed(speaker), ["System default|", "Allow microphone access to choose a speaker|permission-needed|disabled"]);
  const mic = makeSelect();
  optionsSandbox.setDeviceOptions(mic, [{ deviceId: "a", label: "" }, { deviceId: "b", label: "Headset" }], "Microphone", "microphone", "b");
  assert.deepEqual(listed(mic), ["System default|", "Microphone 1|a", "Headset|b"]);
  assert.equal(mic.value, "b");
  const none = makeSelect();
  optionsSandbox.setDeviceOptions(none, [], "Camera", "camera", "");
  assert.deepEqual(listed(none), ["System default|"], "with no device at all there is nothing to allow");
}
assert.match(replaceLocalDevice, /if \(currentTrack && currentTrack === trackBeforeSwitch && currentTrack\.readyState === "live"\) \{\s*setSelectedDevice\(kind, previousDeviceID\);/,
  "a failed switch puts the picker back on the device still in use, not after the new track was adopted");
assert.match(appSource, /refreshDeviceSelectors\(\)\.then\(offerReturnedDevices\)/);

// A speaker the browser cannot route to is not left showing in the picker.
async function checkUnsupportedSpeaker() {
  const selections = [];
  const sandbox = {
    audioContext: undefined,
    remoteAudioElements: new Set([{}]),
    selectedDeviceIDs: { speaker: "old-speaker" },
    setSelectedDevice: (kind, id) => selections.push(id),
    refreshDeviceSelectors: async () => [],
    showToast: () => {},
  };
  vm.runInNewContext(`${setSpeakerOutputSource}\nthis.setSpeakerOutput = setSpeakerOutput;`, sandbox);
  await sandbox.setSpeakerOutput("new-speaker");
  assert.deepEqual(selections, ["new-speaker", "old-speaker"], "an unsupported speaker change is undone");
}

Promise.all([checkSpeakerOutputSinks(), checkDeviceFallback(), checkUnsupportedSpeaker()]).then(() => {
  console.log("Media fix checks passed (pass 4)");
}, (error) => {
  console.error(error);
  process.exitCode = 1;
});
