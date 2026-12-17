// Decides what the client does after its signaling socket closes
// unexpectedly. attempts is the number of consecutive failed signaling
// sessions including this one (app.js increments it before asking and resets
// it only once media connects). Past maxAttempts the client gives up and goes
// Offline until the user leaves and rejoins; before that it retries with an
// exponential backoff of 2, 4, 8, 16 and then 30 seconds.
//
// online: false means the device reported no network when the socket closed.
// Such a close fails for a reason no retry can fix, so app.js does not count
// it and the client waits for the browser's "online" event, with one slow
// fallback try in case that event never comes (onLine can be wrong).
const waitForNetworkFallbackMs = 30000;

function nextReconnectStep(attempts, maxAttempts = 5, { online = true } = {}) {
  if (!online) return { offline: false, waitForNetwork: true, delayMs: waitForNetworkFallbackMs };
  if (attempts > maxAttempts) return { offline: true };
  return { offline: false, delayMs: Math.min(30000, 2000 * 2 ** Math.min(attempts - 1, 4)) };
}

// The full retry schedule for a run of failures that never reaches connected
// media: one delay per attempt before the client goes Offline.
function reconnectSchedule(maxAttempts = 5) {
  const delays = [];
  for (let attempts = 1; ; attempts++) {
    const step = nextReconnectStep(attempts, maxAttempts);
    if (step.offline) return delays;
    delays.push(step.delayMs);
  }
}

// How long another participant's tile stays after participant_left. A
// deliberate leave (graceMs 0) keeps the short "Participant left" moment. A
// dropped connection whose seat the server holds (graceMs, reconnect_grace_ms)
// keeps the tile as reconnecting for long enough to cover the first retry
// above (2 s, plus the new socket and the join), but never past the server's
// own hold and never shorter than the deliberate leave: a resume used to find
// the tile already gone, so it vanished and came back on every short drop.
const leftTileRemovalMs = 1200;
const reconnectingTileMaxMs = 6000;

function tileRemovalDelayMs(graceMs) {
  if (!(graceMs > 0)) return leftTileRemovalMs;
  return Math.max(leftTileRemovalMs, Math.min(graceMs, reconnectingTileMaxMs));
}

if (typeof module !== "undefined") {
  module.exports = { nextReconnectStep, reconnectSchedule, tileRemovalDelayMs };
}
