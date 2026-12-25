"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { createSignalingWatchdog, fetchPastDeadConnection, joinDeadlineMs, maxJoinAttempts } =
  require("../web/js/dead-connection.js");

function createClock() {
  let nowMs = 0;
  let nextID = 0;
  const timers = new Map();
  return {
    now: () => nowMs,
    setTimer(callback, ms) {
      timers.set(++nextID, { callback, due: nowMs + ms });
      return nextID;
    },
    clearTimer: (id) => { timers.delete(id); },
    pending: () => timers.size,
    advance(ms) {
      const end = nowMs + ms;
      for (;;) {
        const next = [...timers].filter(([, timer]) => timer.due <= end).sort((a, b) => a[1].due - b[1].due)[0];
        if (!next) break;
        timers.delete(next[0]);
        nowMs = next[1].due;
        next[1].callback();
      }
      nowMs = end;
    }
  };
}

function createHarness() {
  const clock = createClock();
  const seen = { pings: 0, probes: 0, probesClosed: 0, joinTimeouts: 0, dead: 0 };
  const harness = { clock, seen, current: true, opened: undefined };
  harness.watchdog = createSignalingWatchdog({
    isCurrent: () => harness.current,
    sendPing: () => { seen.pings++; },
    openProbe: (opened) => {
      seen.probes++;
      harness.opened = opened;
      return () => { seen.probesClosed++; };
    },
    onJoinTimeout: () => { seen.joinTimeouts++; },
    onDead: () => { seen.dead++; },
    now: clock.now, setTimer: clock.setTimer, clearTimer: clock.clearTimer
  });
  return harness;
}

// A join without an answer ends at its deadline, later on each try.
{
  const { watchdog, clock, seen } = createHarness();
  watchdog.joining(0);
  clock.advance(joinDeadlineMs(0) - 1);
  assert.equal(seen.joinTimeouts, 0);
  clock.advance(1);
  assert.equal(seen.joinTimeouts, 1);
  assert.equal(clock.pending(), 0);
  for (let attempt = 1; attempt < maxJoinAttempts; attempt++) {
    assert.ok(joinDeadlineMs(attempt) > joinDeadlineMs(attempt - 1));
  }
  assert.equal(joinDeadlineMs(50), joinDeadlineMs(maxJoinAttempts - 1));
}
// Any answer, a refused password too, ends the deadline.
{
  const { watchdog, clock, seen } = createHarness();
  watchdog.joining(0);
  clock.advance(7000);
  watchdog.heard();
  clock.advance(60000);
  assert.equal(seen.joinTimeouts, 0);
  assert.equal(clock.pending(), 0);
}
// A connection that keeps talking is never asked anything.
{
  const { watchdog, clock, seen } = createHarness();
  watchdog.joining(0);
  watchdog.heard();
  watchdog.admitted();
  for (let second = 0; second < 120; second++) {
    clock.advance(1000);
    watchdog.heard();
    assert.equal(clock.pending(), 1);
  }
  assert.deepEqual(seen, { pings: 0, probes: 0, probesClosed: 0, joinTimeouts: 0, dead: 0 });
}
// A quiet one that answers its pings is kept.
{
  const { watchdog, clock, seen } = createHarness();
  watchdog.admitted();
  for (let round = 1; round <= 5; round++) {
    while (seen.pings < round) clock.advance(500);
    clock.advance(1500);
    watchdog.heard();
  }
  assert.equal(seen.probes, 0);
  assert.equal(seen.dead, 0);
}
// Silent while a new connection gets through: dead.
{
  const harness = createHarness();
  harness.watchdog.admitted();
  harness.clock.advance(18000);
  harness.opened();
  assert.equal(harness.seen.probesClosed, 1, "the second connection is closed at once");
  assert.equal(harness.seen.dead, 0);
  harness.clock.advance(2000);
  assert.equal(harness.seen.dead, 1);
  harness.clock.advance(120000);
  assert.equal(harness.seen.dead, 1);
  assert.equal(harness.clock.pending(), 0);
}
// The late reply of a slow connection saves it, up to the last moment.
{
  const harness = createHarness();
  harness.watchdog.admitted();
  harness.clock.advance(18000);
  harness.opened();
  harness.clock.advance(1900);
  harness.watchdog.heard();
  harness.clock.advance(60);
  assert.equal(harness.seen.dead, 0);
  harness.clock.advance(5000);
  assert.equal(harness.seen.dead, 0);
}
// With no way to the server at all nothing is given up: it asks again.
{
  const harness = createHarness();
  harness.watchdog.admitted();
  harness.clock.advance(120000);
  assert.equal(harness.seen.dead, 0);
  assert.ok(harness.seen.pings >= 3);
  assert.equal(harness.seen.probes - harness.seen.probesClosed <= 1, true, "an unanswered probe is closed");
}
// A replaced or stopped connection leaves nothing behind.
{
  const harness = createHarness();
  harness.watchdog.admitted();
  harness.current = false;
  harness.clock.advance(60000);
  assert.equal(harness.seen.pings, 0);
  assert.equal(harness.clock.pending(), 0);
  const stopped = createHarness();
  stopped.watchdog.admitted();
  stopped.clock.advance(18000);
  stopped.watchdog.stop();
  stopped.opened();
  stopped.clock.advance(60000);
  assert.equal(stopped.seen.dead, 0);
  assert.equal(stopped.seen.probesClosed, 1);
}

async function testRequests() {
  const settle = () => new Promise((resolve) => setImmediate(resolve));
  const start = (answers) => {
    const clock = createClock();
    const calls = [];
    const result = fetchPastDeadConnection("/ice-config", { cache: "no-store" }, {
      fetch: (url, options) => {
        calls.push(options);
        return new Promise((resolve, reject) => {
          answers.push({ resolve: (body, ok = true) => resolve({ ok, status: ok ? 200 : 503, json: async () => body }), reject });
          options.signal.addEventListener("abort", () => reject(new Error("aborted")));
        });
      },
      setTimer: clock.setTimer, clearTimer: clock.clearTimer
    });
    result.catch(() => {});
    return { clock, calls, result };
  };
  {
    const answers = [];
    const { clock, calls, result } = start(answers);
    answers[0].resolve({ n: 1 });
    assert.deepEqual(await result, { n: 1 });
    assert.equal(calls.length, 1);
    assert.equal(clock.pending(), 0);
  }
  {
    const answers = [];
    const { clock, calls, result } = start(answers);
    clock.advance(5000);
    assert.equal(calls.length, 2);
    assert.equal(calls[1].credentials, "omit", "the copy must not share the dead connection");
    assert.equal(calls[1].cache, "no-store");
    answers[1].resolve({ n: 2 });
    assert.deepEqual(await result, { n: 2 });
    assert.equal(calls[0].signal.aborted, true);
    // The next request does not wait on the dead connection again.
    const next = start([]);
    assert.equal(next.calls[0].credentials, "omit");
  }
  {
    // The first fails after the copy was sent: the copy still counts.
    const answers = [];
    const { clock, result } = start(answers);
    clock.advance(5000);
    answers[0].reject(new Error("reset"));
    await settle();
    answers[1].resolve({ n: 3 });
    assert.deepEqual(await result, { n: 3 });
  }
  {
    // An error answer comes back at once, without a copy.
    const answers = [];
    const { calls, result } = start(answers);
    answers[0].resolve({}, false);
    await assert.rejects(result);
    assert.equal(calls.length, 1);
  }
  {
    const answers = [];
    const { clock, result } = start(answers);
    clock.advance(25000);
    await assert.rejects(result, "a request must not hang for good");
  }
}

// Wiring.
const web = path.join(__dirname, "..", "web");
const appSource = fs.readFileSync(path.join(web, "js/app.js"), "utf8");
const indexSource = fs.readFileSync(path.join(web, "index.html"), "utf8");
assert.ok(indexSource.indexOf('src="/js/dead-connection.js"') > 0 &&
  indexSource.indexOf('src="/js/dead-connection.js"') < indexSource.indexOf('src="/js/app.js"'));
assert.match(appSource, /joinID = newJoinID\(\);\s*connectSocket\(name, passwordInput\.value\);/,
  "each press of Join is a join of its own");
assert.match(appSource, /signalingWatchdog\?\.stop\(\);/);
assert.match(appSource, /reconnectToken = message\.reconnect_token;\s*watchdog\.admitted\(\);/);

testRequests().then(() => console.log("Dead connection checks passed"), (error) => {
  console.error(error);
  process.exit(1);
});
