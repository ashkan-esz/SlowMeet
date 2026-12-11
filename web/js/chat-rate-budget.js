'use strict';

// SlowMeetChatRateBudget mirrors the server's chat rate limit
// (internal/signaling/hub.go chatBurstLimit and chatBurstWindow: 10 messages
// per 10 s) so the client refuses a send the server would drop, and the text
// stays in the composer instead of being shown as sent. The server counts a
// fixed window from its first message; this keeps a sliding window one margin
// longer, which never lets through a burst the server refuses while network
// jitter stays under the margin.
(function (global) {
  const defaultLimit = 10;
  const defaultWindowMs = 10000;
  const defaultMarginMs = 1000;

  function createChatRateBudget(options) {
    const settings = options || {};
    const limit = settings.limit > 0 ? settings.limit : defaultLimit;
    const windowMs = settings.windowMs > 0 ? settings.windowMs : defaultWindowMs;
    const spanMs = windowMs + (settings.marginMs >= 0 ? settings.marginMs : defaultMarginMs);
    // Send times, oldest first; never longer than limit.
    let sent = [];
    let blockedUntil = 0;

    // retryAfterMs is how long until one more message fits (0 means now).
    function retryAfterMs(now) {
      while (sent.length && now - sent[0] >= spanMs) sent.shift();
      const full = sent.length >= limit ? spanMs - (now - sent[sent.length - limit]) : 0;
      return Math.max(0, full, blockedUntil - now);
    }

    return {
      retryAfterMs,
      // tryConsume records a send at now when it fits the budget.
      tryConsume(now) {
        const wait = retryAfterMs(now);
        if (wait > 0) return { allowed: false, retryAfterMs: wait };
        sent.push(now);
        return { allowed: true, retryAfterMs: 0 };
      },
      // noteRejected records that the server dropped a message anyway; its
      // window is full for at most one more window from now.
      noteRejected(now) {
        blockedUntil = Math.max(blockedUntil, now + spanMs);
      },
      reset() {
        sent = [];
        blockedUntil = 0;
      }
    };
  }

  const api = { createChatRateBudget };
  global.SlowMeetChatRateBudget = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(typeof window !== 'undefined' ? window : globalThis);
