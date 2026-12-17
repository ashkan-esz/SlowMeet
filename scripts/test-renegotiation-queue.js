const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { createRenegotiationQueue } = require("../web/js/renegotiation-queue.js");

const tick = () => new Promise((resolve) => setImmediate(resolve));

function createManualTimers() {
  let nextID = 0;
  const timers = new Map();
  return {
    setTimer(callback, delay) {
      const id = ++nextID;
      timers.set(id, { callback, delay });
      return id;
    },
    clearTimer(id) {
      timers.delete(id);
    },
    count() {
      return timers.size;
    },
    activeIDs() {
      return [...timers.keys()];
    },
    fireAll() {
      const callbacks = [...timers.values()].map(({ callback }) => callback);
      timers.clear();
      callbacks.forEach((callback) => callback());
    }
  };
}

function createHarness({ timers, offerTimeoutMs = 15000, onTimeout = () => {}, sendOffer } = {}) {
  const peer = {
    signalingState: "stable",
    current: true,
    offers: 0,
    async createOffer() {
      this.offers += 1;
      return { type: "offer", sdp: `offer-${this.offers}` };
    },
    async setLocalDescription(description) {
      this.signalingState = description.type === "rollback" ? "stable" : "have-local-offer";
    }
  };
  const sentOffers = [];
  const queue = createRenegotiationQueue({
    isCurrent: () => peer.current,
    isStable: () => peer.signalingState === "stable",
    offerTimeoutMs,
    onTimeout,
    ...(timers ? { setTimer: timers.setTimer, clearTimer: timers.clearTimer } : {}),
    sendOffer: sendOffer || (async () => {
      if (peer.signalingState !== "stable") return false;
      const offer = await peer.createOffer();
      await peer.setLocalDescription(offer);
      sentOffers.push(offer.sdp);
      return true;
    })
  });
  return { peer, queue, sentOffers };
}

async function testRequestResolvesOnlyAfterItsAnswer() {
  const timers = createManualTimers();
  let timeoutCount = 0;
  const { peer, queue, sentOffers } = createHarness({ timers, onTimeout: () => { timeoutCount += 1; } });
  let resolved = false;
  const request = queue.request().then(() => { resolved = true; });
  await tick();
  assert.deepEqual(sentOffers, ["offer-1"]);
  assert.equal(timers.count(), 1, "a sent offer should have one answer watchdog");
  const firstWatchdog = timers.activeIDs()[0];
  assert.equal(resolved, false, "sending the offer must not resolve the request");

  const secondRequest = queue.request();
  await tick();
  assert.equal(sentOffers.length, 1, "track changes must wait while an offer is outstanding");
  peer.signalingState = "stable";
  queue.answer();
  assert.equal(timers.count(), 1, "answer should replace the completed attempt watchdog for the next offer");
  assert.notEqual(timers.activeIDs()[0], firstWatchdog);
  await request;
  await tick();
  assert.deepEqual(sentOffers, ["offer-1", "offer-2"]);

  let secondResolved = false;
  secondRequest.then(() => { secondResolved = true; });
  await tick();
  assert.equal(secondResolved, false);
  peer.signalingState = "stable";
  queue.answer();
  await secondRequest;
  assert.equal(secondResolved, true);
  assert.equal(timers.count(), 0);
  assert.equal(timeoutCount, 0);
}

async function testBusyPeerCoalescesAndResumesAfterRemoteOffer() {
  const { peer, queue, sentOffers } = createHarness();
  peer.signalingState = "have-local-offer";
  let resolved = false;
  const first = queue.request().then(() => { resolved = true; });
  const second = queue.request();
  await tick();
  assert.deepEqual(sentOffers, []);
  assert.equal(resolved, false);

  peer.signalingState = "have-remote-offer";
  peer.signalingState = "stable"; // Remote offer has been answered.
  queue.resume();
  await tick();
  assert.deepEqual(sentOffers, ["offer-1"], "queued changes should share one local offer");
  assert.equal(resolved, false);
  queue.answer();
  await Promise.all([first, second]);
}

async function testGlareRollsBackAndRetriesWithoutSettling() {
  const timers = createManualTimers();
  const { peer, queue, sentOffers } = createHarness({ timers });
  let resolved = false;
  const request = queue.request().then(() => { resolved = true; });
  await tick();
  assert.deepEqual(sentOffers, ["offer-1"]);
  assert.equal(timers.count(), 1);

  peer.signalingState = "have-local-offer";
  await peer.setLocalDescription({ type: "rollback" });
  queue.rollback();
  assert.deepEqual(sentOffers, ["offer-1"], "rollback must not send during the transition to the remote offer");
  assert.equal(timers.count(), 1, "rolled-back requests should remain covered while glare is resolved");
  peer.signalingState = "have-remote-offer";
  peer.signalingState = "stable"; // Answer the colliding remote offer.
  queue.resume();
  await tick();
  assert.deepEqual(sentOffers, ["offer-1", "offer-2"]);
  assert.equal(timers.count(), 1, "retry should get a fresh watchdog");
  assert.equal(resolved, false, "a rolled-back offer must not settle the request");

  queue.answer();
  await request;
  assert.equal(timers.count(), 0);
  assert.equal(resolved, true);
}

async function testTimeoutRejectsAllRequestsAndSignalsReconnect() {
  const timers = createManualTimers();
  const timeoutErrors = [];
  const { peer, queue, sentOffers } = createHarness({
    timers,
    offerTimeoutMs: 15000,
    onTimeout: (error) => {
      timeoutErrors.push(error);
      peer.current = false;
    }
  });
  const first = queue.request();
  await tick();
  const second = queue.request();
  await tick();
  assert.deepEqual(sentOffers, ["offer-1"]);
  assert.equal(timers.count(), 1);

  timers.fireAll();
  await assert.rejects(first, /renegotiation attempt timed out/);
  await assert.rejects(second, /renegotiation attempt timed out/);
  assert.equal(timeoutErrors.length, 1);
  assert.equal(peer.current, false, "timeout callback should invalidate the peer connection");
  assert.equal(timers.count(), 0);
  await assert.rejects(queue.request(), /renegotiation queue is closed/);
}

async function testDeadlineStartsBeforeOfferCreationCompletes() {
  const timers = createManualTimers();
  let finishOffer;
  const { queue } = createHarness({
    timers,
    sendOffer: () => new Promise((resolve) => { finishOffer = resolve; })
  });
  const request = queue.request();
  await tick();
  assert.equal(typeof finishOffer, "function");
  assert.equal(timers.count(), 1, "deadline should run while offer creation is pending");

  timers.fireAll();
  await assert.rejects(request, /renegotiation attempt timed out/);
  finishOffer(true);
  await tick();
  assert.equal(timers.count(), 0);
}

async function testBlockedRequestsAlsoHaveAWatchdog() {
  const timers = createManualTimers();
  let timeoutCount = 0;
  const { peer, queue, sentOffers } = createHarness({
    timers,
    onTimeout: () => {
      timeoutCount += 1;
      peer.current = false;
    }
  });
  peer.signalingState = "have-local-offer";
  const first = queue.request();
  const second = queue.request();
  await tick();
  assert.deepEqual(sentOffers, [], "unstable signaling should keep requests queued");
  assert.equal(timers.count(), 1, "blocked requests should share one stability watchdog");

  timers.fireAll();
  await assert.rejects(first, /timed out waiting for signaling stability/);
  await assert.rejects(second, /timed out waiting for signaling stability/);
  assert.equal(timeoutCount, 1);
  assert.equal(timers.count(), 0);
}

async function testOfferFailureAndPeerResetRejectRequests() {
  let shouldFail = true;
  const { peer, queue, sentOffers } = createHarness();
  const failedQueue = createRenegotiationQueue({
    isCurrent: () => peer.current,
    isStable: () => peer.signalingState === "stable",
    sendOffer: async () => {
      if (shouldFail) throw new Error("offer failed");
      const offer = await peer.createOffer();
      await peer.setLocalDescription(offer);
      sentOffers.push(offer.sdp);
      return true;
    }
  });
  await assert.rejects(failedQueue.request(), /offer failed/);
  shouldFail = false;
  const recovered = failedQueue.request();
  await tick();
  assert.deepEqual(sentOffers, ["offer-1"]);
  peer.signalingState = "stable";
  failedQueue.answer();
  await recovered;

  const pending = queue.request();
  await tick();
  queue.close(new Error("peer reset"));
  await assert.rejects(pending, /peer reset/);
}

async function testStartAndStopChangesRemainOrdered() {
  const { peer, queue, sentOffers } = createHarness();
  const start = queue.request();
  await tick();
  const stop = queue.request();
  await tick();
  assert.deepEqual(sentOffers, ["offer-1"]);

  peer.signalingState = "stable";
  queue.answer();
  await start;
  await tick();
  assert.deepEqual(sentOffers, ["offer-1", "offer-2"]);
  let stopResolved = false;
  stop.then(() => { stopResolved = true; });
  await tick();
  assert.equal(stopResolved, false, "stop waits for its corresponding answer");
  peer.signalingState = "stable";
  queue.answer();
  await stop;
  assert.equal(stopResolved, true);
}

async function testStalePeerRejectsInflightAndQueuedRequests() {
  const { peer, queue, sentOffers } = createHarness();
  const first = queue.request();
  await tick();
  const second = queue.request();
  peer.current = false;
  await assert.rejects(queue.request(), /stale WebRTC connection/);
  await assert.rejects(first, /stale WebRTC connection/);
  await assert.rejects(second, /stale WebRTC connection/);
  assert.deepEqual(sentOffers, ["offer-1"]);
}

async function run() {
  await testRequestResolvesOnlyAfterItsAnswer();
  await testBusyPeerCoalescesAndResumesAfterRemoteOffer();
  await testGlareRollsBackAndRetriesWithoutSettling();
  await testTimeoutRejectsAllRequestsAndSignalsReconnect();
  await testDeadlineStartsBeforeOfferCreationCompletes();
  await testBlockedRequestsAlsoHaveAWatchdog();
  await testOfferFailureAndPeerResetRejectRequests();
  await testStartAndStopChangesRemainOrdered();
  await testStalePeerRejectsInflightAndQueuedRequests();

  const appSource = fs.readFileSync(path.join(__dirname, "..", "web/js/app.js"), "utf8");
  const receiveVideoHandler = appSource.match(/function setReceiveVideo\(enabled\) \{([\s\S]*?)\n\}/)?.[1];
  assert.ok(receiveVideoHandler, "incoming-video control handler should exist");
  assert.ok(
    receiveVideoHandler.indexOf("updateVideoTransceiverDirection(targetTransceiver)") <
      receiveVideoHandler.indexOf("updateParticipantPagination()"),
    "set receive direction before the subscription update can trigger a server offer"
  );
  assert.doesNotMatch(receiveVideoHandler, /renegotiateLocalMedia\(\)/,
    "subscription changes should not also request a browser offer");
  assert.match(appSource, /function isPeerConnectionConnected\(targetPeer\)[\s\S]*?targetPeer\?\.connectionState === "connected"[\s\S]*?targetPeer\.iceConnectionState === "connected"[\s\S]*?targetPeer\.iceConnectionState === "completed"/);
  assert.match(appSource, /function setMeasuredConnection\(level, label\) \{\s*(\/\/[^\n]*\n\s*)*if \(!isPeerConnectionConnected\(peer\)\) return;/,
    "stats must not replace a disconnected transport label with Connected or a measured unstable level");
  assert.match(appSource, /iceDisconnectRestartTimer = setTimeout\(\(\) => \{[\s\S]*?if \(requestIceRestart\(targetPeer, targetSocket, generation\)\) return;[\s\S]*?\}, iceRestartDelayMs\(targetPeer\)\);/,
    "a sustained disconnected peer should request one delayed ICE restart");
  assert.match(appSource, /function iceRestartDelayMs\(targetPeer\)[\s\S]*?\/typ relay\/\.test\(sdp\) \? iceRestartRelayGraceDelayMs : iceRestartRetryDelayMs/,
    "the restart delay must give ICE a longer grace window when relay candidates exist (natural failover before agent reset)");
  assert.match(appSource, /function iceRestartDelayMs\(targetPeer\) \{[\s\S]{0,300}if \(appliedConnectionMethod\.startsWith\("turn-"\)\) return iceRestartRetryDelayMs;/,
    "a relay-only method has no other pair to wait for, so its restart must not wait out the relay grace window");
  // An open signaling socket is not a recovered call: clearing the retry count
  // there kept the delay at its minimum and the retry limit unreachable.
  const socketOpenHandler = appSource.slice(appSource.indexOf('currentSocket.addEventListener("open"'),
    appSource.indexOf('currentSocket.addEventListener("message"'));
  assert.ok(socketOpenHandler.length > 0, "the socket open handler must be found");
  assert.doesNotMatch(socketOpenHandler, /reconnectAttempts = 0;/,
    "opening the signaling socket must not clear the reconnect attempt count");
  assert.match(appSource, /iceRestartAttempts = 0;\s*reconnectAttempts = 0;\s*(?:\S[^\n]*\n\s*){0,12}?if \(connectedUIChanged\) \{\s*setConnection\("good", "Connected"\);/,
    "the reconnect attempt count clears once media is connected, before the connected-side UI");
  assert.match(appSource, /const iceRestartRetryDelayMs = 5000;/,
    "without relay candidates the delayed restart keeps the 5s cadence");
  assert.match(appSource, /const iceRestartRelayGraceDelayMs = 12000;/,
    "with relay candidates the restart waits 12s for ICE to nominate the fallback pair");
  // The auto guard may be written as one compound condition or as a nested
  // branch (the nested form also carries the direct-UDP path-memory skip);
  // the contract is the same either way.
  assert.match(appSource, /function effectiveConnectionMethod\(\) \{[\s\S]*?connectionMethod === "auto"[\s\S]*?autoTurnFailoverStrikes >= autoTurnFailoverStrikesLimit[\s\S]*?return relayFallback;/,
    "an Automatic session that cycled direct-led restarts must move to the relay fallback");
  assert.match(appSource, /autoTurnFailoverStrikes >= autoTurnFailoverStrikesLimit && relayFallback\)/,
    "stale strikes must never divert a deployment with no TURN/TCP configured (that stranded calls offline at the Method unavailable dead end)");
  const connectedBranch = appSource.match(
    /if \(isPeerConnectionConnected\(targetPeer\)\) \{[\s\S]*?\n  \}\n\n  if \(targetPeer\.connectionState === "failed"/
  );
  assert.ok(connectedBranch, "updatePeerConnectionUI must have a connected branch");
  assert.doesNotMatch(connectedBranch[0], /autoTurnFailoverStrikes = 0;/,
    "a momentary connect must NOT clear the failover latch: on a flapping path every restart briefly connects the dying direct pair, which kept washing the latch before the TURN/TCP handoff");
  assert.match(appSource, /directDisconnectCounted = false;\s*clearTimeout\(iceDisconnectRestartTimer\);/,
    "a recovery opens a new disconnect episode (the latch itself clears only via sustained stability)");
  assert.match(appSource, /function noteDirectLedDisconnectEpisode\(targetPeer, targetSocket, generation\) \{[\s\S]*?if \(directDisconnectCounted\) return;\s*directDisconnectCounted = true;[\s\S]*?autoTurnFailoverStrikes \+= 1;/,
    "each direct-led disconnect episode counts one strike: Chrome can briefly self-recover every doomed pair on a UDP-policing path, cancelling the restart timer before it fires, so restart-driven counting alone never fills the latch");
  assert.match(appSource, /noteDirectLedDisconnectEpisode\(targetPeer, targetSocket, generation\);\s*scheduleIceRestartRetry\(targetPeer, targetSocket, generation\);/,
    "the disconnected branch counts the doomed episode before scheduling the (grace-cancellable) restart");
  assert.match(appSource, /if \(targetPeer\.connectionState === "failed"[\s\S]*?noteDirectLedDisconnectEpisode\(targetPeer, targetSocket, generation\);/,
    "a failed attempt without a disconnected transition still counts as a doomed direct episode");
  assert.match(appSource, /const directPathStableResetSeconds = \d+;/,
    "the failover latch clears only after sustained direct health, not a momentary connect");
  assert.match(appSource, /function noteStableDirectPath\(\) \{[\s\S]*?directPathStableSamples \+= 1;[\s\S]*?autoTurnFailoverStrikes = 0;[\s\S]*?clearDirectUdpFailure\(\);/,
    "sustained direct health clears both the strike latch and the remembered direct-UDP failure");
  assert.match(appSource, /if \(isPeerConnectionConnected\(currentPeer\)\) \{\s*noteStableDirectPath\(\);\s*\} else \{\s*directPathStableSamples = 0;/,
    "only a live non-relay pair on a connected peer accumulates direct-path stability");
  assert.match(appSource, /if \(connectionMethod === "auto"\) \{[\s\S]*?if \(autoTurnFailoverStrikes >= autoTurnFailoverStrikesLimit &&\s*handOffAutomaticToRelay\(targetPeer, targetSocket, generation\)\) \{[\s\S]*?return true;/,
    "when the strike limit is hit the session stops restarting the dying direct path and hands off to the relay fallback; strikes accrue per episode, not per restart");
  assert.match(appSource, /function handOffAutomaticToRelay\(targetPeer, targetSocket, generation\) \{\s*recordDirectUdpFailure\(\);\s*if \(effectiveConnectionMethod\(\) === appliedConnectionMethod\) return false;[\s\S]*?switchConnectionMethodInPlace\(\)[\s\S]*?restartRequested = true;[\s\S]*?scheduleExhaustedMediaReconnect\(targetPeer, targetSocket, generation\);/,
    "the handoff switches the live peer in place, falls back to the reconnect state machine, and leaves a peer already on the relay to ordinary recovery");
  assert.match(appSource, /const effectiveMethod = effectiveConnectionMethod\(\);\s*const selectedICEServers = filteredICEServers\(effectiveMethod\);/,
    "the peer must be built from the effective (possibly fallback) method");
  assert.match(appSource, /function requestIceRestart\(targetPeer, targetSocket, generation\)[\s\S]*?type: "ice_restart"/,
    "the delayed restart request should send an ice_restart message");
  assert.match(appSource, /renegotiationQueue = createRenegotiationQueue\(/);
  assert.match(appSource, /renegotiationQueue\?\.answer\(\)/);
  assert.match(appSource, /renegotiationQueue\?\.rollback\(\)/);
  assert.match(appSource, /renegotiationQueue\?\.resume\(\)/);
  assert.match(appSource, /return renegotiationQueue\.request\(\)/);
  assert.match(appSource, /offerTimeoutMs: 15000/);
  // abandonSocket, not a bare close(): a silently dead socket fires "close"
  // only after Chrome's 60 s close handshake timeout.
  assert.match(appSource, /showStatus\("Media negotiation timed out\. Reconnecting\.\.\."\);\s*abandonSocket\(currentSocket\);/);
  assert.match(appSource, /statsTimer = setInterval\(updateDiagnostics, 1000\);\s*await renegotiateLocalMedia\(\);/);
  assert.equal([...appSource.matchAll(/currentPeer\.createOffer\(\)/g)].length, 1,
    "startup and media renegotiation should share the queued offer path");
  console.log("renegotiation queue tests passed");
}

run().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
