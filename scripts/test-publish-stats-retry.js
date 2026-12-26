const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const appSource = fs.readFileSync(path.join(__dirname, "../web/js/app.js"), "utf8");
const blockStart = appSource.indexOf("// Tells the server whether the People panel");
const blockEnd = appSource.indexOf("\nfunction peopleMediaLine(", blockStart);
assert.ok(blockStart >= 0 && blockEnd > blockStart, "publish_stats subscription block should be present");
const blockSource = appSource.slice(blockStart, blockEnd);

assert.match(appSource, /if \(message\.type === "error"\) \{[\s\S]*?notePublishStatsRefused\(message\);/,
  "the server error handler should pass errors to notePublishStatsRefused");

const fakeSocket = (sent) => ({ readyState: 1, send: (text) => sent.push(JSON.parse(text)) });
const sent = [];
const timers = [];
const sandbox = {
  WebSocket: { OPEN: 1 },
  socket: undefined,
  publishAdmittedSocket: undefined,
  localParticipantID: "me",
  publishStatsSubscribedSocket: null,
  publishStatsRetryTimer: undefined,
  remotePublishStats: new Map([["someone", {}]]),
  remoteRoundTrips: new Map([["someone", 40]]),
  panelOpen: true,
  peopleListVisible: () => sandbox.panelOpen,
  setTimeout: (fn, ms) => { timers.push({ fn, ms }); return timers.length; },
  clearTimeout: () => {}
};
vm.createContext(sandbox);
vm.runInContext(`${blockSource}\nthis.syncPublishStatsSubscription = syncPublishStatsSubscription;\nthis.notePublishStatsRefused = notePublishStatsRefused;`, sandbox);

const refused = { type: "error", request_type: "publish_stats_subscription", code: "room_state_rate_limited", error: "room state rate limit exceeded" };
const s1 = fakeSocket(sent);
sandbox.socket = s1;
sandbox.publishAdmittedSocket = s1;

// The panel opens: the subscription is sent and recorded.
sandbox.syncPublishStatsSubscription();
assert.deepEqual(sent, [{ version: 1, type: "publish_stats_subscription", subscribed: true }]);
assert.equal(sandbox.publishStatsSubscribedSocket, s1);

// The server refuses it: nothing is re-sent at once, the record is forgotten, one timer is set.
sandbox.notePublishStatsRefused(refused);
assert.equal(sent.length, 1, "a refused subscription must not be re-sent immediately");
assert.equal(sandbox.publishStatsSubscribedSocket, null, "the refused subscription must not stay recorded");
assert.equal(timers.length, 1, "one retry should be scheduled");
assert.equal(timers[0].ms, 1000);

// A second refusal while the retry is pending does not add a timer.
sandbox.notePublishStatsRefused(refused);
assert.equal(timers.length, 1, "at most one retry timer may be pending");

// The retry re-sends the state the panel is in now, and records it.
timers[0].fn();
assert.deepEqual(sent[1], { version: 1, type: "publish_stats_subscription", subscribed: true });
assert.equal(sandbox.publishStatsSubscribedSocket, s1);
assert.equal(sandbox.publishStatsRetryTimer, undefined);

// Refusals for other requests or other codes schedule nothing.
sandbox.notePublishStatsRefused({ type: "error", request_type: "media_state", code: "room_state_rate_limited", error: "x" });
sandbox.notePublishStatsRefused({ type: "error", request_type: "publish_stats_subscription", code: "not_joined", error: "x" });
assert.equal(timers.length, 1, "unrelated errors must not schedule a retry");

// If the panel closed meanwhile, the retry sends the closed state.
sandbox.notePublishStatsRefused(refused);
sandbox.panelOpen = false;
timers[1].fn();
assert.deepEqual(sent[2], { version: 1, type: "publish_stats_subscription", subscribed: false });

// A retry scheduled on a socket that has since been replaced sends nothing.
sandbox.notePublishStatsRefused(refused);
const s2 = fakeSocket(sent);
sandbox.socket = s2;
sandbox.publishAdmittedSocket = s2;
const before = sent.length;
timers[2].fn();
assert.equal(sent.length, before, "a retry must not send on a replaced socket");

console.log("Publish stats retry checks passed");
