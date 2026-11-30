(function (root) {
  "use strict";

  const maxAlertsPerEpisode = 2;

  function createState() {
    return { since: 0, quietSince: 0, lastWarnAt: 0, alertCount: 0 };
  }

  function resetState(state) {
    state.since = 0;
    state.quietSince = 0;
    state.lastWarnAt = 0;
    state.alertCount = 0;
  }

  // Mutates `state` in place (create it with createState) and returns true when
  // a muted-speech warning should be shown for this tick.
  function advance(state, talking, now, activationDelay, deactivationHold, repeatInterval) {
    if (talking) {
      const since = state.since || now;
      const initialWarningDue = state.alertCount === 0 && now - since >= activationDelay;
      const repeatWarningDue = state.alertCount > 0 &&
        state.alertCount < maxAlertsPerEpisode &&
        now - state.lastWarnAt >= repeatInterval;
      const shouldWarn = initialWarningDue || repeatWarningDue;
      state.since = since;
      state.quietSince = 0;
      if (shouldWarn) {
        state.lastWarnAt = now;
        state.alertCount += 1;
      }
      return shouldWarn;
    }

    if (!state.since) return false;
    const quietSince = state.quietSince || now;
    if (now - quietSince < deactivationHold) {
      state.quietSince = quietSince;
      return false;
    }
    resetState(state);
    return false;
  }

  const api = { createState, advance };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  if (root) root.MutedSpeechWarning = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
