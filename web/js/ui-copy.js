// Participant-facing wording for values the server names in protocol terms.
//
// The server keeps its own labels ("TURN over TCP") and error strings
// ("invalid meeting password"): the admin page, copied diagnostics and older
// clients rely on them. The meeting page shows the plain-language forms below.
(function exposeCopy(root) {
  const connectionMethodLabels = Object.freeze({
    "auto": "Automatic",
    "direct": "Direct",
    "turn-udp": "Relay (UDP)",
    "turn-tcp": "Relay (TCP)",
    "turn-tls": "Relay (secure)",
    "turn-tcp-rotate": "Relay (TCP, rotating)",
    "turn-tls-rotate": "Relay (secure, rotating)"
  });

  // The participant-facing name of a connection method. An id this client does
  // not know keeps the server's label so a newer server still reads sensibly.
  function connectionMethodLabel(methodID, serverLabel) {
    if (Object.hasOwn(connectionMethodLabels, methodID)) return connectionMethodLabels[methodID];
    return typeof serverLabel === "string" && serverLabel ? serverLabel : "Automatic";
  }

  const genericServerError = "Something went wrong. Try again, or leave and rejoin.";
  const errorsByCode = Object.freeze({
    "chat_rate_limited": "You are sending messages too quickly. Wait a moment.",
    "offer_rate_limited": "Reconnecting too quickly. Retrying shortly…",
    "ice_restart_rate_limited": "Reconnecting too quickly. Retrying shortly…"
  });
  const errorsByText = Object.freeze({
    "meeting is full": "This room is full. Try again after someone leaves.",
    "invalid meeting password": "That password is not correct. Check it and try again.",
    "too many password attempts": "Too many attempts. Wait a moment, then try again.",
    "too many join attempts": "Too many attempts. Wait a moment, then try again.",
    "chat message rate limit exceeded": errorsByCode.chat_rate_limited,
    "offer rate limit exceeded": errorsByCode.offer_rate_limited,
    "ice restart rate limit exceeded": errorsByCode.ice_restart_rate_limited,
    "unable to initialize WebRTC": "The server could not start your media connection. Try joining again."
  });

  // The sentence shown for a server "error" message: matched by its stable
  // code first, then by its text (older servers send no code).
  function friendlyServerError(message) {
    const code = message && typeof message.code === "string" ? message.code : "";
    if (Object.hasOwn(errorsByCode, code)) return errorsByCode[code];
    const text = message && typeof message.error === "string" ? message.error.trim() : "";
    if (Object.hasOwn(errorsByText, text)) return errorsByText[text];
    return genericServerError;
  }

  const utilities = Object.freeze({connectionMethodLabel, friendlyServerError, genericServerError});
  root.SlowMeetCopy = utilities;
  if (typeof module !== "undefined" && module.exports) module.exports = utilities;
})(globalThis);
