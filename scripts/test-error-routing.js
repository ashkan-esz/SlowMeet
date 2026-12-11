const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { errorAffects } = require("../web/js/error-routing.js");

const legacy = { type: "error", error: "chat rate limited" };
const legacyRouting = errorAffects(legacy);
assert.equal(legacyRouting.legacy, true);
assert.equal(legacyRouting.screenShare, true);
assert.equal(legacyRouting.handState, true);
assert.equal(legacyRouting.iceRestart, true);
assert.equal(legacyRouting.statusText, true);
assert.equal(legacyRouting.joinReset, true);
assert.equal(legacyRouting.offerRejected, false);

const chat = errorAffects({ type: "error", request_type: "chat", code: "chat_rate_limited", error: "slow down" });
assert.equal(chat.legacy, false);
assert.equal(chat.screenShare, false, "chat rate limit must not cancel a pending screen share");
assert.equal(chat.handState, false);
assert.equal(chat.iceRestart, false);
assert.equal(chat.offerRejected, false);
assert.equal(chat.statusText, true);
assert.equal(chat.joinReset, false);

const screen = errorAffects({ type: "error", request_type: "screen_share", error: "busy" });
assert.equal(screen.screenShare, true);
assert.equal(screen.handState, false);
assert.equal(screen.iceRestart, false);

const hand = errorAffects({ type: "error", request_type: "hand_state", error: "busy" });
assert.equal(hand.handState, true);
assert.equal(hand.screenShare, false);

const ice = errorAffects({ type: "error", request_type: "ice_restart", code: "ice_restart_rate_limited", error: "x" });
assert.equal(ice.iceRestart, true);
assert.equal(ice.screenShare, false);

const offer = errorAffects({ type: "error", request_type: "offer", code: "offer_rejected", error: "rejected" });
assert.equal(offer.offerRejected, true);
assert.equal(offer.iceRestart, false);
const offerRateLimited = errorAffects({ type: "error", request_type: "offer", code: "offer_rate_limited", error: "x" });
assert.equal(offerRateLimited.offerRejected, true, "rate-limited offers also roll back the local offer");
assert.equal(offerRateLimited.offerRetry, true, "rate-limited offers are retried once");
assert.equal(offer.offerRetry, false, "rejected offers are not retried");

for (const requestType of ["media_state", "network_state"]) {
  const routing = errorAffects({ type: "error", request_type: requestType, error: "rate limited" });
  assert.equal(routing.statusText, false, `${requestType} errors must not overwrite status`);
  assert.equal(routing.screenShare, false);
  assert.equal(routing.handState, false);
  assert.equal(routing.iceRestart, false);
}

const mediaState = errorAffects({ type: "error", request_type: "media_state", code: "room_state_rate_limited", error: "x" });
assert.equal(mediaState.mediaStateRetry, true, "rate-limited media_state is resent once");
assert.equal(errorAffects({ type: "error", request_type: "media_state", code: "media_state_invalid", error: "x" }).mediaStateRetry, false, "non rate-limit media_state errors are not resent");
assert.equal(errorAffects({ type: "error", request_type: "network_state" }).mediaStateRetry, false);
assert.equal(legacyRouting.mediaStateRetry, false);
assert.equal(legacyRouting.offerRetry, false);

const join = errorAffects({ type: "error", request_type: "join", error: "meeting is full" });
assert.equal(join.joinReset, true);
assert.equal(join.statusText, true);
assert.equal(errorAffects({ type: "error", request_type: "chat" }).joinReset, false);

// Join errors that a retry cannot fix end an in-meeting reconnect; others
// (a server-side WebRTC setup failure) keep the reconnect backoff.
assert.equal(join.joinRefused, "full");
assert.equal(errorAffects({ type: "error", request_type: "join", error: "invalid meeting password" }).joinRefused, "password");
assert.equal(errorAffects({ type: "error", request_type: "join", error: "too many password attempts" }).joinRefused, "",
  "the per-IP password budget refills, so the reconnect backoff must keep trying");
assert.equal(errorAffects({ type: "error", request_type: "join", error: "unable to initialize WebRTC" }).joinRefused, "");
assert.equal(errorAffects({ type: "error", request_type: "chat", error: "meeting is full" }).joinRefused, "");
assert.equal(legacyRouting.joinRefused, "", "legacy errors cannot tell a join refusal apart");

assert.equal(errorAffects(undefined).legacy, true, "missing message falls back to legacy routing");

// app.js must route the error handler through errorAffects and keep the
// relay-rotation rate-limit hook intact.
const appSource = fs.readFileSync(path.join(__dirname, "..", "web", "js", "app.js"), "utf8");
const start = appSource.indexOf('if (message.type === "error") {');
assert.notEqual(start, -1, "error handler not found in app.js");
const handler = appSource.slice(start, appSource.indexOf('if (message.type === "video_codec_state")', start));
assert.match(handler, /const routing = errorAffects\(message\);/);
assert.match(handler, /code === "ice_restart_rate_limited"/);
assert.match(handler, /if \(screenShareRequest && routing\.screenShare\)/);
assert.match(handler, /if \(routing\.joinRefused && !meeting\.hidden\) \{\s*returnToJoinForm\(routing\.joinRefused\);\s*return;/,
  "a refused reconnect must end the meeting instead of backing off");
const returnToJoin = appSource.slice(appSource.indexOf("function returnToJoinForm("), appSource.indexOf("\nfunction connectSocket("));
assert.match(returnToJoin, /intentionalClose = true;\s*\/\/[^\n]*\n\s*socket\?\.close\(\);\s*leave\.click\(\);\s*rejoin\?\.click\(\);/,
  "the refused reconnect must stop reconnecting, tear the meeting down and show the join form");
assert.match(returnToJoin, /passwordInput\.focus\(\);/, "a password refusal must focus the password field");

const indexSource = fs.readFileSync(path.join(__dirname, "..", "web", "index.html"), "utf8");
const errorScript = indexSource.indexOf('src="/js/error-routing.js"');
const appScript = indexSource.indexOf('src="/js/app.js"');
assert.notEqual(errorScript, -1, "error-routing.js must be loaded by index.html");
assert.ok(errorScript < appScript, "error-routing.js must load before app.js");

console.log("error routing tests passed");
