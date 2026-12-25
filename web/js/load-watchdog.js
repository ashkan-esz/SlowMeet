// Recovers a page load whose connection has died. The server inlines this
// file at the top of index.html, so it runs however little of the page
// arrives; it must stay before the stylesheet link, which blocks scripts.
//
// On mobile links a TCP connection now and then goes silent for good while
// new ones work (2026-12-25, a phone hotspot: 3 of 10 first visits still not
// loaded after 15 s, and the same rate of dead connections to GitHub). All of
// the page's files share one HTTP/2 connection, and the browser leaves the
// requests already on it waiting, so nobody can join. New requests get a new
// connection: a reload finishes the page, with the files that did arrive
// coming from the cache.
//
// A slow link must not be reloaded: that throws away what is under way. So
// after a quiet spell a file that is still missing is requested a second
// time. On a slow link the first request, seconds ahead, finishes first and
// the copy is dropped. Only when the copy is complete and the first request
// still is not has that one's connection died. With the network away the copy
// does not arrive either, and nothing is reloaded into an error page.
//
// A phone that changes network while the page loads (mobile data to Wi-Fi)
// fails the requests under way instead. The page then finished without those
// scripts, and Join did nothing. A page that ends up with a failed file is
// reloaded as soon as that file can be fetched.
(function (root, factory) {
  if (typeof module === 'object' && module.exports) module.exports = factory;
  else factory(root);
})(typeof globalThis !== 'undefined' ? globalThis : this, function startLoadWatchdog(root) {
  const quietMs = 4000;
  const copyQuietMs = 6000;
  const maxReloads = 3;
  const storageKey = 'slowmeet.loadReloads';
  const { document, performance } = root;
  let lastProgress = performance.now();
  let copy = null;
  let finished = false;
  const failed = [];

  // Without storage the reloads cannot be counted, so there are none.
  function reloads() {
    try {
      return Number(root.sessionStorage.getItem(storageKey)) || 0;
    } catch (_) {
      return maxReloads;
    }
  }

  // The page itself while it is still being parsed, else the last script or
  // stylesheet without a finished request. The last is app.js for as long as
  // that is missing: the largest file, so its copy cannot overtake a request
  // that is only slow.
  function missingFile() {
    if (document.readyState === 'loading') return root.location.href;
    if (failed.length) return failed[0];
    return [...document.querySelectorAll('script[src], link[rel="stylesheet"]')]
      .map((element) => element.src || element.href)
      .filter((address) => performance.getEntriesByName(address).length === 0)
      .pop();
  }

  async function requestCopy(address) {
    const abort = new root.AbortController();
    const current = { abort, lastBytes: performance.now() };
    copy = current;
    try {
      // "reload" goes to the network and leaves the copy in the cache.
      const response = await root.fetch(address, { cache: 'reload', signal: abort.signal });
      const reader = response.body.getReader();
      while (!(await reader.read()).done) current.lastBytes = performance.now();
      if (response.ok && copy === current && !finished) {
        // The page may have been usable without the failed file.
        if (document.querySelector('#meeting')?.hidden === false) finish();
        else reload();
      } else if (failed.length && copy === current) {
        // The server has no such file: another try gives the same answer.
        finish();
      }
    } catch (_) {
      // Dropped, or the network is away: the next quiet spell tries again.
    }
    if (copy === current) endCopy();
  }

  function endCopy() {
    copy?.abort.abort();
    copy = null;
    lastProgress = performance.now();
  }

  function reload() {
    const count = reloads();
    if (count >= maxReloads) return;
    try {
      root.sessionStorage.setItem(storageKey, String(count + 1));
    } catch (_) {
      return;
    }
    root.location.reload();
  }

  if (reloads() >= maxReloads || !root.PerformanceObserver) return;
  // A finished file is progress, unless it is the copy itself.
  const observer = new root.PerformanceObserver((list) => {
    if (list.getEntries().some((entry) => entry.initiatorType !== 'fetch')) endCopy();
  });
  observer.observe({ type: 'resource', buffered: true });
  const timer = root.setInterval(() => {
    const now = performance.now();
    if (copy) {
      if (now - copy.lastBytes >= copyQuietMs) endCopy();
      return;
    }
    if (now - lastProgress < quietMs) return;
    const address = missingFile();
    if (address) requestCopy(address);
  }, 1000);
  // Every script is deferred, so this event means all of them have run. From
  // here on the page may be in a call and is never reloaded.
  document.addEventListener('DOMContentLoaded', () => {
    if (!failed.length) {
      finish();
      return;
    }
    copy?.abort.abort();
    requestCopy(failed[0]);
  }, { once: true });
  // A failed script or stylesheet reports to its element only, which the
  // capture phase sees.
  document.addEventListener('error', ({ target }) => {
    const address = target?.localName === 'script' ? target.src : target?.rel === 'stylesheet' && target.href;
    if (address) failed.push(address);
  }, true);

  function finish() {
    finished = true;
    root.clearInterval(timer);
    observer.disconnect();
    endCopy();
    try {
      root.sessionStorage.removeItem(storageKey);
    } catch (_) {
      // Nothing was counted either.
    }
  }
});
