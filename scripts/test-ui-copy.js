const assert = require("assert");
const fs = require("fs");
const path = require("path");
const { connectionMethodLabel, friendlyServerError, genericServerError } = require("../web/js/ui-copy.js");

// Every connection method the server offers has a participant-facing name
// that avoids protocol terms.
const methodIDs = ["auto", "direct", "turn-udp", "turn-tcp", "turn-tls", "turn-tcp-rotate", "turn-tls-rotate"];
const labels = methodIDs.map((id) => connectionMethodLabel(id, "TURN server label"));
assert.equal(new Set(labels).size, methodIDs.length, "each method needs its own label");
for (const label of labels) {
  assert.ok(!/TURN|ICE/.test(label), `${label} must not use protocol terms`);
}
assert.equal(connectionMethodLabel("auto"), "Automatic");
assert.equal(connectionMethodLabel("turn-tcp-rotate", "TURN over TCP (rotating)"), "Relay (TCP, rotating)");
// An id from a newer server keeps the server's label; no label at all falls back.
assert.equal(connectionMethodLabel("turn-quic", "TURN over QUIC"), "TURN over QUIC");
assert.equal(connectionMethodLabel("turn-quic"), "Automatic");
assert.equal(connectionMethodLabel("toString", "Server label"), "Server label", "inherited keys are not methods");

// The server's method ids and this module's must not drift apart.
const serverSource = fs.readFileSync(path.join(__dirname, "../internal/httpserver/server.go"), "utf8");
const serverIDs = [...serverSource.matchAll(/\{ID: "([a-z-]+)", Label: /g)].map((match) => match[1]);
assert.deepEqual(serverIDs.sort(), [...methodIDs].sort(), "server connection methods changed; update ui-copy.js");

// Known server errors become a sentence that says what to do next.
assert.equal(friendlyServerError({ error: "meeting is full" }), "This room is full. Try again after someone leaves.");
assert.equal(friendlyServerError({ error: "invalid meeting password" }), "That password is not correct. Check it and try again.");
assert.equal(friendlyServerError({ error: "too many password attempts" }), friendlyServerError({ error: "too many join attempts" }));
// A stable code wins over the text, and matches the text an older server sends.
assert.equal(
  friendlyServerError({ error: "some new wording", code: "chat_rate_limited" }),
  friendlyServerError({ error: "chat message rate limit exceeded" })
);
assert.equal(
  friendlyServerError({ error: "offer rate limit exceeded", code: "offer_rate_limited" }),
  friendlyServerError({ error: "ice restart rate limit exceeded", code: "ice_restart_rate_limited" })
);
// Anything else never reaches the participant verbatim.
for (const unknown of [{ error: "participant_id does not belong to this connection" }, { error: "" }, {}, null, undefined, { error: 42 }, { error: "constructor" }]) {
  assert.equal(friendlyServerError(unknown), genericServerError);
}
// Every error string the signaling server can send is either mapped or generic,
// and every mapped sentence is properly punctuated.
const hubSource = fs.readFileSync(path.join(__dirname, "../internal/signaling/hub.go"), "utf8");
const serverErrors = [...hubSource.matchAll(/Error:\s+"([^"]+)"/g)].map((match) => match[1]);
assert.ok(serverErrors.includes("invalid meeting password"), "expected to find the server's error strings");
for (const error of serverErrors) {
  const sentence = friendlyServerError({ error });
  assert.match(sentence, /^[A-Z].*[.…]$/, `${error} must map to a full sentence`);
  assert.notEqual(sentence, error);
}

// The meeting page loads the module before app.js and uses it for both jobs.
const indexSource = fs.readFileSync(path.join(__dirname, "../web/index.html"), "utf8");
assert.ok(indexSource.indexOf("/js/ui-copy.js") > -1, "index.html must load ui-copy.js");
assert.ok(indexSource.indexOf("/js/ui-copy.js") < indexSource.indexOf("/js/app.js"), "ui-copy.js must load before app.js");
const appSource = fs.readFileSync(path.join(__dirname, "../web/js/app.js"), "utf8");
assert.match(appSource, /SlowMeetCopy\.friendlyServerError\(message\)/, "app.js must show server errors through friendlyServerError");
assert.match(appSource, /SlowMeetCopy\.connectionMethodLabel\(/, "app.js must name connection methods through connectionMethodLabel");

console.log("ui copy tests passed");
