// Finds connections that have silently died and gets past them.
//
// On mobile links a TCP connection now and then goes silent for good while
// new ones work. The browser reports nothing: a page joining over such a
// connection showed "Joining meeting…" for as long as it was watched (90 s),
// and in a call the chat and controls stopped with no sign of it.
//
// The hard part is telling a dead connection from a slow one, because
// replacing a slow one makes a bad link worse. While joining nothing is lost
// by trying again, so a deadline decides, longer on each try. In a call a new
// signaling connection also restarts audio and video, so there a deadline is
// not enough: the connection is given up only after a second one, opened
// later, got through while the first still said nothing.
(function (root) {
  // The first server message of a join arrives after four round trips and the
  // server's own work: 1 to 3 s on a 700 kbps link with 150 ms round trips
  // and 12% loss.
  const joinDeadlinesMs = [8000, 12000, 18000, 25000];
  const idleBeforePingMs = 10000;
  const pingReplyMs = 8000;
  const probeOpenMs = 10000;
  // Once the second connection is open, the first gets this much longer.
  const lastChanceMs = 2000;
  const requestCopyAfterMs = 5000;
  const requestDeadlineMs = 25000;

  function joinDeadlineMs(attempt) {
    return joinDeadlinesMs[Math.min(Math.max(0, attempt), joinDeadlinesMs.length - 1)];
  }

  // Watches one signaling socket. isCurrent says whether it still is the one
  // in use; once it is not, the watchdog ends by itself.
  //   sendPing()        asks the server for a reply
  //   openProbe(opened) opens a second connection, calls opened() once it is
  //                     through, and returns a function that closes it
  //   onJoinTimeout()   the join got no answer in time
  //   onDead()          the connection of a running call has died
  function createSignalingWatchdog({ isCurrent, sendPing, openProbe, onJoinTimeout, onDead,
    now = () => Date.now(),
    setTimer = (callback, ms) => root.setTimeout(callback, ms),
    clearTimer = (id) => root.clearTimeout(id) }) {
    let timer;
    let heardAt = now();
    let closeProbe;
    let admitted = false;
    let stopped = false;

    function schedule(callback, ms) {
      clearTimer(timer);
      timer = setTimer(() => {
        timer = undefined;
        if (stopped) return;
        if (isCurrent()) callback();
        else stop();
      }, ms);
    }

    function endProbe() {
      const close = closeProbe;
      closeProbe = undefined;
      close?.();
    }

    // One timer for the whole wait: a message only stamps the time, so a busy
    // connection costs nothing here.
    function waitForSilence() {
      endProbe();
      const quietMs = now() - heardAt;
      if (quietMs < idleBeforePingMs) {
        schedule(waitForSilence, idleBeforePingMs - quietMs);
        return;
      }
      const askedAt = now();
      try {
        sendPing();
      } catch (_) {
        // A closing socket reports itself through its close event.
      }
      schedule(() => {
        if (heardAt >= askedAt) waitForSilence();
        else compareWithNewConnection(askedAt);
      }, pingReplyMs);
    }

    function compareWithNewConnection(askedAt) {
      // No second connection either: the network is away or very slow, which
      // the media recovery handles. Ask again later.
      schedule(waitForSilence, probeOpenMs);
      closeProbe = openProbe(() => {
        if (stopped || closeProbe === undefined) return;
        endProbe();
        schedule(() => {
          if (heardAt >= askedAt) {
            waitForSilence();
            return;
          }
          stop();
          onDead();
        }, lastChanceMs);
      });
    }

    function stop() {
      stopped = true;
      clearTimer(timer);
      timer = undefined;
      endProbe();
    }

    return {
      joining(attempt) {
        schedule(() => {
          stop();
          onJoinTimeout();
        }, joinDeadlineMs(attempt));
      },
      heard() {
        heardAt = now();
        // Any answer to a join, a refusal too, shows the connection works.
        if (!admitted && timer !== undefined) {
          clearTimer(timer);
          timer = undefined;
        }
      },
      admitted() {
        if (stopped || admitted) return;
        admitted = true;
        waitForSilence();
      },
      stop
    };
  }

  // Fetches JSON the page cannot go on without. When the answer takes long
  // the request is sent a second time, and the first good answer counts: on a
  // slow link that is the first request, on a dead connection the second.
  // Leaving out the credentials (none are used) makes the browser open a new
  // connection instead of queueing the second request on the dead one.
  // Once a second request has won, the next ones start on that connection.
  let oldConnectionsDead = false;

  async function fetchPastDeadConnection(url, options = {}, {
    fetch = (...args) => root.fetch(...args),
    setTimer = (callback, ms) => root.setTimeout(callback, ms),
    clearTimer = (id) => root.clearTimeout(id) } = {}) {
    const abort = new root.AbortController();
    const load = async (extra) => {
      const response = await fetch(url, { ...options, ...extra, signal: abort.signal });
      if (!response.ok) throw new Error(`${url} answered ${response.status}`);
      return response.json();
    };
    let copyTimer;
    const deadline = setTimer(() => abort.abort(), requestDeadlineMs);
    const first = load(oldConnectionsDead ? { credentials: "omit" } : {});
    const copy = new Promise((resolve, reject) => {
      copyTimer = setTimer(() => {
        copyTimer = undefined;
        load({ credentials: "omit" }).then((answer) => {
          if (!abort.signal.aborted) oldConnectionsDead = true;
          resolve(answer);
        }, reject);
      }, requestCopyAfterMs);
      // A failure before the copy was sent is an answer, not silence.
      first.catch((error) => {
        if (copyTimer === undefined) return;
        clearTimer(copyTimer);
        reject(error);
      });
    });
    try {
      return await Promise.any([first, copy]);
    } finally {
      clearTimer(copyTimer);
      clearTimer(deadline);
      abort.abort();
    }
  }

  const api = { createSignalingWatchdog, fetchPastDeadConnection, joinDeadlineMs, maxJoinAttempts: joinDeadlinesMs.length };
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.SlowMeetDeadConnection = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
