// The load watchdog (web/js/load-watchdog.js) on a fake clock: it reloads a
// page only when a late copy of a missing file overtakes the first request.
const assert = require('node:assert/strict');
const startLoadWatchdog = require('../web/js/load-watchdog.js');

const files = ['https://m.test/css/style.css', 'https://m.test/js/i18n.js', 'https://m.test/js/app.js'];

// arrivals: when each file's first request finishes (ms, absent for never).
// copyMs: how long a second request takes, null when it never gets a byte.
async function run({ arrivals = {}, copyMs = 1000, copyChunks = 1, seconds = 40, parsedAt = 0, stored = null, storage = true, ok = true, failures = {}, inMeeting = false }) {
  let now = 0;
  let sequence = 0;
  let timers = [];
  let observe = () => {};
  let loaded = () => {};
  let fail = () => {};
  const at = (delay, fn, every = 0) => { timers.push({ id: ++sequence, at: now + delay, fn, every }); return sequence; };
  const store = new Map(stored === null ? [] : [['slowmeet.loadReloads', String(stored)]]);
  const arrived = new Set();
  const result = { reloads: [], copies: [], aborted: 0, store };
  const root = {
    performance: { now: () => now, getEntriesByName: (name) => (arrived.has(name) ? [{ name }] : []) },
    document: {
      get readyState() { return now >= parsedAt ? 'interactive' : 'loading'; },
      querySelectorAll: () => files.map((name) => (name.endsWith('.css') ? { href: name } : { src: name })),
      addEventListener: (type, fn) => { if (type === 'DOMContentLoaded') loaded = fn; else if (type === 'error') fail = fn; },
      querySelector: () => (inMeeting ? { hidden: false } : { hidden: true })
    },
    sessionStorage: {
      getItem: (key) => { if (!storage) throw new Error('blocked'); return store.get(key) ?? null; },
      setItem: (key, value) => store.set(key, value),
      removeItem: (key) => store.delete(key)
    },
    AbortController,
    PerformanceObserver: class { constructor(fn) { observe = (entry) => fn({ getEntries: () => [entry] }); } observe() {} disconnect() {} },
    fetch: async (address, { cache, signal }) => {
      assert.equal(cache, 'reload', 'the copy goes to the network and stays in the cache');
      result.copies.push(address);
      signal.addEventListener('abort', () => { result.aborted += 1; });
      let chunks = copyChunks;
      const read = () => new Promise((resolve, reject) => {
        signal.addEventListener('abort', () => reject(new Error('aborted')));
        if (copyMs !== null) at(copyMs / copyChunks, () => { chunks -= 1; if (chunks === 0) observe({ initiatorType: 'fetch' }); resolve({ done: chunks <= 0 }); });
      });
      return { ok, body: { getReader: () => ({ read }) } };
    },
    setInterval: (fn, delay) => at(delay, fn, delay),
    clearInterval: (id) => { timers = timers.filter((timer) => timer.id !== id); },
    location: { href: 'https://m.test/', reload: () => result.reloads.push(now) }
  };
  startLoadWatchdog(root);
  for (const [name, ms] of Object.entries(arrivals)) {
    at(ms, () => { arrived.add(name); observe({ initiatorType: 'script' }); if (arrived.size === files.length) loaded(); });
  }
  for (const [name, ms] of Object.entries(failures)) {
    at(ms, () => { arrived.add(name); fail({ target: { localName: 'script', src: name } }); if (arrived.size === files.length) loaded(); });
  }
  for (; now <= seconds * 1000 && !result.reloads.length; now += 100) {
    for (const timer of timers.filter((item) => item.at <= now)) {
      if (!timers.includes(timer)) continue;
      timers = timers.filter((item) => item !== timer);
      if (timer.every) timers.push({ ...timer, at: timer.at + timer.every });
      timer.fn();
    }
    await new Promise((resolve) => setImmediate(resolve));
  }
  return result;
}

(async () => {
  const [style, i18n, app] = files;
  const dead = await run({ arrivals: { [style]: 500, [i18n]: 800 } });
  assert.equal(dead.reloads.length, 1, 'a copy that overtakes the first request reloads the page');
  assert.ok(dead.reloads[0] <= 7000, `the reload comes within seven seconds (${dead.reloads[0]} ms)`);
  assert.deepEqual([dead.copies, dead.store.get('slowmeet.loadReloads')], [[app], '1'], 'the largest missing file is copied and the reload counted');

  const slow = await run({ arrivals: { [style]: 3000, [i18n]: 6000, [app]: 14000 }, copyMs: 12000, copyChunks: 12 });
  assert.deepEqual([slow.reloads, slow.copies, slow.store.size], [[], [app], 0], 'a slow link finishes its first request and is left alone');
  assert.ok(slow.aborted >= 1, 'the copy is dropped once the first request finishes');

  const away = await run({ copyMs: null });
  assert.deepEqual(away.reloads, [], 'with the network away there is no reload into an error page');
  assert.ok(away.copies.length >= 3 && away.aborted >= 3, 'a silent copy is dropped and asked for again');
  assert.deepEqual((await run({ ok: false })).reloads, [], 'an error answer is no copy');

  const quick = await run({ arrivals: { [style]: 300, [i18n]: 500, [app]: 1500 }, stored: 2 });
  assert.deepEqual([quick.reloads, quick.copies, quick.store.size], [[], [], 0], 'a page that loads costs nothing and clears the count');
  assert.deepEqual((await run({ parsedAt: 60000 })).copies, ['https://m.test/'], 'a page cut short is itself the missing file');
  assert.deepEqual((await run({ stored: 3 })).reloads, [], 'three reloads are the most');
  assert.deepEqual((await run({ storage: false })).reloads, [], 'without storage to count in there is no reload');

  // A network change failed one file and the page finished without it.
  const changed = await run({ arrivals: { [style]: 300, [app]: 1500 }, failures: { [i18n]: 900 }, copyMs: 700 });
  assert.deepEqual([changed.reloads.length, changed.copies, changed.store.get('slowmeet.loadReloads')], [1, [i18n], '1'], 'a page with a failed file is reloaded');
  assert.ok(changed.reloads[0] <= 2500, `without waiting for a quiet spell (${changed.reloads[0]} ms)`);
  const gone = await run({ arrivals: { [style]: 300, [app]: 1500 }, failures: { [i18n]: 900 }, copyMs: null });
  assert.deepEqual(gone.reloads, [], 'not before the file can be fetched');
  assert.ok(gone.copies.length >= 3, 'which is tried until it works');
  assert.deepEqual((await run({ arrivals: { [style]: 300, [app]: 1500 }, failures: { [i18n]: 900 }, inMeeting: true })).reloads, [], 'a page already in a meeting is never reloaded');
  assert.deepEqual((await run({ arrivals: { [style]: 300, [app]: 1500 }, failures: { [i18n]: 900 }, stored: 3 })).reloads, [], 'three reloads are the most here too');
  const missing = await run({ arrivals: { [style]: 300, [app]: 1500 }, failures: { [i18n]: 900 }, ok: false });
  assert.deepEqual([missing.reloads, missing.copies.length], [[], 1], 'a file the server does not have is not asked for again');
  console.log('Load watchdog tests passed');
})();
