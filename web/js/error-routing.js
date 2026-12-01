// Decides which client requests a server "error" message fails.
//
// Newer servers tag every error with request_type, the type of the client
// message that failed. Older servers omit it; for those the caller keeps the
// legacy behaviour (every pending request is treated as failed).
function errorAffects(message) {
  const requestType = message && typeof message.request_type === "string" ? message.request_type : "";
  if (!requestType) {
    return {
      legacy: true,
      screenShare: true,
      handState: true,
      iceRestart: true,
      offerRejected: false,
      offerRetry: false,
      mediaStateRetry: false,
      statusText: true,
      joinReset: true
    };
  }
  // A rejected or rate-limited offer leaves the peer in have-local-offer, so
  // any offer error rolls it back. Rate-limited offers are retried once.
  const isOffer = requestType === "offer";
  return {
    legacy: false,
    screenShare: requestType === "screen_share",
    handState: requestType === "hand_state",
    iceRestart: requestType === "ice_restart",
    offerRejected: isOffer,
    offerRetry: isOffer && message.code === "offer_rate_limited",
    // Media and network state updates are background traffic; a rate-limit
    // on them must not overwrite what the user is looking at. A rate-limited
    // media_state is resent once by the caller.
    mediaStateRetry: requestType === "media_state" && message.code === "room_state_rate_limited",
    statusText: requestType !== "media_state" && requestType !== "network_state",
    joinReset: requestType === "join"
  };
}

if (typeof module !== "undefined") {
  module.exports = { errorAffects };
}
