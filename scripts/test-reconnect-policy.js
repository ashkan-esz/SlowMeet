const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { nextReconnectStep, reconnectSchedule, tileRemovalDelayMs } = require("../web/js/reconnect-policy.js");

const root = path.join(__dirname, "..");
const appSource = fs.readFileSync(path.join(root, "web/js/app.js"), "utf8");
const indexSource = fs.readFileSync(path.join(root, "web/index.html"), "utf8");

function createManualTimers() {
  let nextID = 0;
  const timers = new Map();
  return {
    setTimer(callback, delay) {
      const id = ++nextID;
      timers.set(id, { callback, delay });
      return id;
    },
    count() {
      return timers.size;
    },
    delays() {
      return [...timers.values()].map(({ delay }) => delay);
    },
    clear() {
      timers.clear();
    },
    fireAll() {
      const callbacks = [...timers.values()].map(({ callback }) => callback);
      timers.clear();
      callbacks.forEach((callback) => callback());
    }
  };
}

// A model of the decisions app.js makes in its signaling socket close handler
// and its media-connected handler, driven by manual timers. It checks the policy
// sequence only; the wiring checks below tie app.js's real handler to the same
// policy and to the Offline status text.
function createClient(timers, maxAttempts = 5) {
  const client = {
    attempts: 0, offline: false, redials: 0, statuses: [],
    deviceOnline: true, waitingForNetwork: false, pendingTimer: false
  };
  client.socketClosed = () => {
    if (client.deviceOnline) client.attempts++;
    else client.waitingForNetwork = true;
    const step = nextReconnectStep(client.attempts, maxAttempts, { online: client.deviceOnline });
    if (step.waitForNetwork) {
      client.statuses.push("Waiting for network...");
      client.pendingTimer = true;
      timers.setTimer(client.redial, step.delayMs);
      return;
    }
    if (step.offline) {
      client.offline = true;
      client.statuses.push("Offline. Select the connection status to retry.");
      return;
    }
    client.statuses.push(`Reconnecting in ${Math.ceil(step.delayMs / 1000)}s...`);
    client.pendingTimer = true;
    timers.setTimer(client.redial, step.delayMs);
  };
  client.redial = () => {
    client.pendingTimer = false;
    client.offline = false;
    client.redials++;
  };
  // app.js's window "online" listener, for a meeting with no open socket.
  client.networkReturned = () => {
    client.deviceOnline = true;
    if (!client.pendingTimer && !client.waitingForNetwork) return false;
    timers.clear();
    client.redial();
    return true;
  };
  client.mediaConnected = () => {
    client.attempts = 0;
    client.waitingForNetwork = false;
  };
  return client;
}

// Backoff: 2, 4, 8, 16 s, then capped at 30 s.
assert.deepEqual([1, 2, 3, 4, 5].map((attempts) => nextReconnectStep(attempts).delayMs),
  [2000, 4000, 8000, 16000, 30000]);
assert.deepEqual(reconnectSchedule(), [2000, 4000, 8000, 16000, 30000],
  "the default budget is five retries over 60 s before the client goes Offline");
assert.equal(reconnectSchedule().reduce((sum, delay) => sum + delay, 0), 60000);

// The sixth consecutive failure goes Offline; so does every later one.
assert.deepEqual(nextReconnectStep(6), { offline: true });
assert.deepEqual(nextReconnectStep(60), { offline: true });

// The cap holds for a larger budget.
assert.deepEqual(reconnectSchedule(8), [2000, 4000, 8000, 16000, 30000, 30000, 30000, 30000]);
assert.deepEqual(reconnectSchedule(0), []);

// Six closes without connected media: five redials are scheduled with
// growing delays, the sixth close goes Offline and schedules nothing.
{
  const timers = createManualTimers();
  const client = createClient(timers);
  const delays = [];
  for (let close = 1; close <= 6; close++) {
    client.socketClosed();
    if (client.offline) break;
    delays.push(...timers.delays());
    timers.fireAll();
  }
  assert.deepEqual(delays, [2000, 4000, 8000, 16000, 30000]);
  assert.equal(client.redials, 5);
  assert.equal(client.offline, true);
  assert.equal(timers.count(), 0, "no seventh timer may be scheduled once Offline");
  assert.equal(client.statuses.at(-1), "Offline. Select the connection status to retry.");
  assert.equal(client.statuses[0], "Reconnecting in 2s...");
  assert.equal(client.statuses[4], "Reconnecting in 30s...");
}

// A close while the device reports no network fails for a reason no retry
// can fix: it takes no attempt from the budget, whatever the count already
// is, and waits for the network with a 30 s fallback try.
assert.deepEqual(nextReconnectStep(1, 5, { online: false }),
  { offline: false, waitForNetwork: true, delayMs: 30000 });
assert.deepEqual(nextReconnectStep(6, 5, { online: false }),
  { offline: false, waitForNetwork: true, delayMs: 30000 },
  "a close without a network must not end in Offline even past the budget");
assert.deepEqual(nextReconnectStep(1, 5, { online: true }), nextReconnectStep(1, 5),
  "online: true keeps the ordinary backoff");
assert.equal(nextReconnectStep(5, 5, {}).delayMs, 30000, "the online input defaults to true");

// 70 s without a network (a tunnel, a lift): the first close counts, the
// rest happen while the device is offline. The client never reaches
// Offline, and the network's return redials at once instead of waiting out
// the fallback timer.
{
  const timers = createManualTimers();
  const client = createClient(timers);
  client.socketClosed();
  timers.fireAll();
  client.deviceOnline = false;
  for (let elapsedMs = 2000; elapsedMs < 70000; elapsedMs += 30000) {
    client.socketClosed();
    assert.deepEqual(timers.delays(), [30000]);
    timers.fireAll();
  }
  client.socketClosed();
  assert.equal(client.offline, false, "an offline device must not use up the reconnect budget");
  assert.equal(client.attempts, 1, "closes while the device is offline take no attempt");
  assert.equal(client.statuses.at(-1), "Waiting for network...");
  const redials = client.redials;
  assert.equal(client.networkReturned(), true);
  assert.equal(client.redials, redials + 1, "the network's return redials at once");
  assert.equal(timers.count(), 0, "the fallback timer is replaced, not left to redial again");
}

// An Offline reached after a network loss gets one more try when the
// network returns; one reached while the device stayed online stays final.
{
  const timers = createManualTimers();
  const client = createClient(timers);
  client.deviceOnline = false;
  client.socketClosed();
  timers.fireAll();
  client.deviceOnline = true;
  for (let close = 1; close <= 6 && !client.offline; close++) {
    client.socketClosed();
    timers.fireAll();
  }
  assert.equal(client.offline, true);
  assert.equal(client.networkReturned(), true, "Offline after a network loss redials when the network returns");
  assert.equal(client.offline, false);
}
{
  const timers = createManualTimers();
  const client = createClient(timers);
  for (let close = 1; close <= 6 && !client.offline; close++) {
    client.socketClosed();
    timers.fireAll();
  }
  assert.equal(client.offline, true);
  assert.equal(client.networkReturned(), false, "Offline while the device stayed online is final");
  assert.equal(client.offline, true);
}

// Connected media between closes resets the budget back to a 2 s retry.
{
  const timers = createManualTimers();
  const client = createClient(timers);
  for (let close = 1; close <= 4; close++) {
    client.socketClosed();
    timers.fireAll();
  }
  client.mediaConnected();
  client.socketClosed();
  assert.deepEqual(timers.delays(), [2000]);
  assert.equal(client.offline, false);
}

// A departed tile: a deliberate leave keeps the short "Participant left"
// moment; a held seat keeps the tile as reconnecting past the first retry,
// but not past the server's hold, and never shorter than a leave.
assert.equal(tileRemovalDelayMs(0), 1200);
assert.equal(tileRemovalDelayMs(undefined), 1200);
assert.equal(tileRemovalDelayMs(-5), 1200);
assert.equal(tileRemovalDelayMs(30000), 6000, "the default 30 s hold is capped");
assert.equal(tileRemovalDelayMs(5000), 5000, "a shorter hold is followed");
assert.equal(tileRemovalDelayMs(1000), 1200, "a hold shorter than a leave keeps the leave's moment");
assert.ok(tileRemovalDelayMs(30000) > nextReconnectStep(1).delayMs,
  "the reconnecting tile must outlast the first retry's backoff");

// Wiring: app.js uses the policy in its socket close handler with the
// existing budget, and the policy script loads before app.js.
assert.match(appSource, /tileRemovalDelayMs\(message\.reconnect_grace_ms\)/,
  "the participant_left handler must take the tile's removal delay from tileRemovalDelayMs");
// A held seat keeps its raised hand on the server, so the reconnecting tile
// keeps it, and a resume into the tile takes the server's hand again.
assert.match(appSource,
  /if \(!reconnecting\) \{\s*element\.item\.dataset\.handRaised = "false";/,
  "only a deliberate leave lowers the tile's hand");
assert.match(appSource,
  /existing\.item\.dataset\.connection = "connected";\s*\/\/[^\n]*\n\s*existing\.item\.dataset\.handRaised = String\(participant\.raised_hand === true/,
  "a resume into a kept tile must restore the hand from participant_joined");
assert.match(appSource, /const maxReconnectAttempts = 5;/);
const socketLostSource = appSource.slice(appSource.indexOf("function handleSocketLost() {"),
  appSource.indexOf("\nfunction reconnectSocketNow() {"));
assert.ok(socketLostSource.length > 0, "app.js must keep the shared socket-lost handler");
assert.match(appSource, /currentSocket\.addEventListener\("close", \(\) => \{\s*watchdog\.stop\(\);\s*if \(generation !== socketGeneration\) return;\s*handleSocketLost\(\);\s*\}\);/,
  "a socket's close event runs the shared handler unless the socket is stale");
assert.match(socketLostSource,
  /const deviceOnline = navigator\.onLine !== false;\s*if \(deviceOnline\) reconnectAttempts\+\+;\s*else waitingForNetwork = true;\s*(?:\/\/[^\n]*\n\s*)*setConnection\("fair", "Reconnecting"(?:, \{ announce: false \})?\);\s*const reconnectStep = nextReconnectStep\(reconnectAttempts, maxReconnectAttempts, \{ online: deviceOnline \}\);/,
  "the socket close handler must take its decision from nextReconnectStep, without counting closes while the device is offline");
assert.match(socketLostSource,
  /if \(reconnectStep\.waitForNetwork\) \{\s*showStatus\("Waiting for network\.\.\."\);\s*reconnectTimer = setTimeout\(reconnectSocketNow, reconnectStep\.delayMs\);\s*return;\s*\}\s*if \(reconnectStep\.offline\) \{/,
  "a close without a network waits for it with the fallback timer, before the Offline check");
// One "online" listener, and no reaction to navigator.connection: Chrome
// fires its "change" on every RTT or bandwidth estimate change.
const onlineListeners = [...appSource.matchAll(/addEventListener\("online",/g)];
assert.equal(onlineListeners.length, 1, "app.js must have exactly one online listener");
const onlineSource = appSource.slice(onlineListeners[0].index, appSource.indexOf("\n});", onlineListeners[0].index));
assert.match(onlineSource, /if \(meeting\.hidden \|\| intentionalClose \|\| connectionMethodSwitchRequested\) return;/);
assert.match(onlineSource, /if \(readyState === WebSocket\.OPEN \|\| readyState === WebSocket\.CONNECTING\) return;/,
  "the online listener must not replace a live or opening socket");
assert.match(onlineSource, /if \(reconnectTimer === undefined && !waitingForNetwork\) return;\s*reconnectSocketNow\(\);/,
  "the online listener redials only for a pending reconnect or an Offline reached after a network loss");
assert.doesNotMatch(appSource, /navigator\.connection\??\.addEventListener/,
  "reconnects must not follow navigator.connection change events");
// The flag that lets a terminal Offline retry clears once media connects and
// on leave, and the pending-timer handle clears whenever its timer has run.
assert.match(appSource, /reconnectAttempts = 0;\s*waitingForNetwork = false;\s*if \(connectedUIChanged\)/);
assert.match(appSource, /reconnectTimer = undefined;\s*reconnectAttempts = 0;\s*waitingForNetwork = false;\s*connectionMethodSwitchRequested = false;/);
assert.match(appSource, /function reconnectSocketNow\(\) \{\s*clearTimeout\(reconnectTimer\);\s*reconnectTimer = undefined;\s*resetMediaConnection\(\);\s*connectSocket\(/);
assert.match(appSource, /const delay = reconnectStep\.delayMs;\s*showStatus\(`Reconnecting in \$\{Math\.ceil\(delay \/ 1000\)\}s\.\.\.`\);/);
assert.match(appSource, /showStatus\("Offline\. Select the connection status to retry\."\);/,
  "app.js must show the Offline status when the policy gives up");
assert.doesNotMatch(appSource, /2000 \* 2 \*\* Math\.min\(reconnectAttempts/,
  "the backoff formula must live only in reconnect-policy.js");
// A function's whole source from app.js, by brace matching.
function appFunction(name) {
  const start = appSource.indexOf(`function ${name}(`);
  assert.ok(start >= 0, `app.js must define ${name}`);
  let depth = 0;
  for (let index = appSource.indexOf("{", start); index < appSource.length; index++) {
    if (appSource[index] === "{") depth++;
    else if (appSource[index] === "}" && --depth === 0) return appSource.slice(start, index + 1);
  }
  throw new Error(`unterminated ${name}`);
}

// Runs app.js's real abandonSocket, handleSocketLost, reconnectSocketNow and
// armIceRestartReplyDeadline against a fake socket and manual timers.
function createSocketHarness() {
  const timers = new Map();
  let nextTimerID = 0;
  const fakeSocket = {
    readyState: 1,
    closeCalls: 0,
    close() {
      this.closeCalls++;
      if (this.readyState < 2) this.readyState = 2;
    }
  };
  const context = {
    WebSocket: { CONNECTING: 0, OPEN: 1, CLOSING: 2, CLOSED: 3 },
    navigator: { onLine: true },
    meeting: { hidden: false },
    joinButton: { disabled: true },
    nameInput: { value: "Ann" },
    passwordInput: { value: "" },
    nowMs: 1000,
    Date: { now: () => context.nowMs },
    setTimeout(callback, delay) {
      const id = ++nextTimerID;
      timers.set(id, { callback, due: context.nowMs + delay });
      return id;
    },
    clearTimeout(id) {
      timers.delete(id);
    },
    socket: fakeSocket,
    socketGeneration: 7,
    intentionalClose: false,
    connectionMethodSwitchRequested: false,
    pendingHandState: undefined,
    reconnectAttempts: 0,
    maxReconnectAttempts: 5,
    reconnectTimer: undefined,
    waitingForNetwork: false,
    restartRequested: true,
    lastSignalingMessageAtMs: 0,
    iceRestartReplyTimer: undefined,
    iceRestartReplyTimeoutMs: undefined,
    statuses: [],
    redials: 0,
    peerUIUpdates: 0,
    nextReconnectStep,
    isCurrentWebRTC: (generation, targetPeer, targetSocket) =>
      generation === context.socketGeneration && targetSocket === context.socket,
    updatePeerConnectionUI: () => { context.peerUIUpdates++; },
    updateRaisedHandsUI() {},
    setConnection() {},
    showStatus: (text) => { context.statuses.push(text); },
    resetMediaConnection() {},
    connectSocket: () => { context.redials++; },
    advance(ms) {
      context.nowMs += ms;
      for (const [id, timer] of [...timers]) {
        if (timer.due <= context.nowMs && timers.delete(id)) timer.callback();
      }
    }
  };
  vm.createContext(context);
  const timeoutMatch = appSource.match(/const iceRestartReplyTimeoutMs = (\d+);/);
  assert.ok(timeoutMatch, "the ice_restart reply deadline must be a named constant");
  context.iceRestartReplyTimeoutMs = Number(timeoutMatch[1]);
  vm.runInContext(["handleSocketLost", "reconnectSocketNow", "abandonSocket", "armIceRestartReplyDeadline"]
    .map(appFunction).join("\n"), context);
  return { context, fakeSocket };
}

// abandonSocket starts the reconnect at once and makes the old socket stale:
// a dead path's close event comes only after Chrome's 60 s close timeout.
{
  const { context, fakeSocket } = createSocketHarness();
  vm.runInContext("abandonSocket(socket)", context);
  assert.equal(fakeSocket.closeCalls, 1);
  assert.equal(context.socketGeneration, 8, "the abandoned socket's late events must be stale");
  assert.equal(context.reconnectAttempts, 1, "the reconnect must start without waiting for the close event");
  assert.deepEqual(context.statuses, ["Reconnecting in 2s..."]);
  context.advance(2000);
  assert.equal(context.redials, 1);
  // A second abandon of the same (already handled) socket does nothing more.
  fakeSocket.readyState = 3;
  vm.runInContext("abandonSocket(socket)", context);
  assert.equal(context.reconnectAttempts, 1);
}
// A socket that is no longer the current one is only closed.
{
  const { context } = createSocketHarness();
  const old = { readyState: 1, closed: false, close() { this.closed = true; } };
  context.old = old;
  vm.runInContext("abandonSocket(old)", context);
  assert.equal(old.closed, true);
  assert.equal(context.socketGeneration, 7);
  assert.equal(context.reconnectAttempts, 0);
}
// While the device is offline the abandon takes no attempt and waits for
// the network.
{
  const { context } = createSocketHarness();
  context.navigator.onLine = false;
  vm.runInContext("abandonSocket(socket)", context);
  assert.equal(context.reconnectAttempts, 0);
  assert.equal(context.waitingForNetwork, true);
  assert.deepEqual(context.statuses, ["Waiting for network..."]);
  context.advance(29999);
  assert.equal(context.redials, 0);
  context.advance(1);
  assert.equal(context.redials, 1, "the offline fallback tries again after 30 s");
}

// The ice_restart reply deadline: no message at all since the request means
// the signaling path is dead, so the socket is abandoned.
assert.ok(Number(appSource.match(/const iceRestartReplyTimeoutMs = (\d+);/)[1]) <= 10000,
  "the restart reply deadline must stay well inside the server's ICE-failed window");
{
  const { context, fakeSocket } = createSocketHarness();
  context.lastSignalingMessageAtMs = context.nowMs - 500;
  vm.runInContext("armIceRestartReplyDeadline({}, socket, socketGeneration)", context);
  context.advance(context.iceRestartReplyTimeoutMs - 1);
  assert.equal(fakeSocket.closeCalls, 0);
  context.advance(1);
  assert.equal(fakeSocket.closeCalls, 1, "a silent signaling socket must be abandoned at the deadline");
  assert.equal(context.socketGeneration, 8);
  assert.equal(context.reconnectAttempts, 1);
}
// Messages but no restart offer: the socket is alive, so the restart hold
// clears and the peer's state is re-applied, which retries the restart.
{
  const { context, fakeSocket } = createSocketHarness();
  vm.runInContext("armIceRestartReplyDeadline({}, socket, socketGeneration)", context);
  context.advance(3000);
  context.lastSignalingMessageAtMs = context.nowMs;
  context.advance(context.iceRestartReplyTimeoutMs);
  assert.equal(fakeSocket.closeCalls, 0, "a socket that still delivers messages is kept");
  assert.equal(context.restartRequested, false, "an unanswered restart must not block later restarts");
  assert.equal(context.peerUIUpdates, 1);
}
// An answered restart (restartRequested cleared) or a replaced socket
// leaves the deadline with nothing to do.
{
  const { context, fakeSocket } = createSocketHarness();
  vm.runInContext("armIceRestartReplyDeadline({}, socket, socketGeneration)", context);
  context.restartRequested = false;
  context.advance(context.iceRestartReplyTimeoutMs);
  assert.equal(fakeSocket.closeCalls, 0);
  assert.equal(context.peerUIUpdates, 0);
  context.restartRequested = true;
  vm.runInContext("armIceRestartReplyDeadline({}, socket, socketGeneration)", context);
  context.socketGeneration++;
  context.advance(context.iceRestartReplyTimeoutMs);
  assert.equal(fakeSocket.closeCalls, 0);
  assert.equal(context.peerUIUpdates, 0);
}
// Wiring: every message stamps the time once; every sent recovery restart
// (the manual Retry sends through requestIceRestart) arms the deadline;
// leaving and media resets clear it; every recovery site that ends the
// socket abandons it instead of waiting for its close event.
assert.match(appSource, /currentSocket\.addEventListener\("message", \(\{ data \}\) => \{\s*if \(generation !== socketGeneration\) return;\s*lastSignalingMessageAtMs = Date\.now\(\);/);
assert.equal([...appSource.matchAll(/^\s+lastSignalingMessageAtMs = /gm)].length, 1,
  "the message time is set in one place");
assert.match(appFunction("requestIceRestart"),
  /targetSocket\.send\(JSON\.stringify\(\{ version: 1, type: "ice_restart" \}\)\);\s*restartRequested = true;\s*iceRestartAttempts \+= 1;\s*status\.textContent = "Restarting media\.\.\.";\s*armIceRestartReplyDeadline\(targetPeer, targetSocket, generation\);/);
assert.match(appSource, /showStatus\("Restarting media\.\.\.", \{ kind: "recovery", duration: 8000 \}\);\s*requestIceRestart\(peer, socket, socketGeneration\);/,
  "the manual Retry must restart through requestIceRestart and its deadline");
assert.match(appFunction("resetMediaConnection"), /clearTimeout\(iceRestartReplyTimer\);\s*iceRestartReplyTimer = undefined;/);
assert.match(appSource, /intentionalClose = true;\s*socketGeneration\+\+;\s*clearTimeout\(iceDisconnectRestartTimer\);\s*iceDisconnectRestartTimer = undefined;\s*clearTimeout\(iceRestartReplyTimer\);\s*iceRestartReplyTimer = undefined;/,
  "leaving must clear the restart deadline");
const startWebRTCSource = appFunction("startWebRTC");
assert.equal([...startWebRTCSource.matchAll(/abandonSocket\(currentSocket\);/g)].length, 4,
  "token, ICE config, negotiation timeout and media setup failures abandon the socket");
assert.equal([...startWebRTCSource.matchAll(/currentSocket\??\.close\(\);/g)].length, 1,
  "only the intentional unavailable-method close may wait for the close event");
assert.match(appFunction("scheduleExhaustedMediaReconnect"), /abandonSocket\(targetSocket\);/);
assert.match(appFunction("switchConnectionMethodInPlace"), /abandonSocket\(targetSocket\);/);
assert.match(appFunction("reconnectWithConnectionMethod"), /abandonSocket\(socket\);/);
assert.doesNotMatch(appFunction("reconnectWithConnectionMethod"), /readyState === WebSocket\.CLOSED \|\| !socket/,
  "a method switch on an abandoned (CLOSING) socket must still reconnect");

const policyAt = indexSource.indexOf('<script defer src="/js/reconnect-policy.js"></script>');
const appAt = indexSource.indexOf('<script defer src="/js/app.js"></script>');
assert.ok(policyAt > 0 && appAt > policyAt, "reconnect-policy.js must load before app.js");

console.log("Reconnect policy checks passed");
