const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { createChatRateBudget } = require("../web/js/chat-rate-budget.js");

// The default budget must match the server limit it mirrors.
const hubSource = fs.readFileSync(path.join(__dirname, "..", "internal", "signaling", "hub.go"), "utf8");
assert.match(hubSource, /chatBurstLimit\s*=\s*10\b/, "server chat burst limit changed; update chat-rate-budget.js");
assert.match(hubSource, /chatBurstWindow\s*=\s*10 \* time\.Second/, "server chat burst window changed; update chat-rate-budget.js");

// Ten messages fit, the eleventh waits until the oldest leaves the window
// plus the jitter margin.
const budget = createChatRateBudget();
for (let index = 0; index < 10; index++) {
  assert.equal(budget.tryConsume(index * 100).allowed, true, `message ${index + 1} fits`);
}
let refused = budget.tryConsume(1000);
assert.equal(refused.allowed, false, "the eleventh message within the window is refused");
assert.equal(refused.retryAfterMs, 10000, "the wait runs to the oldest send plus 11 s");
assert.equal(budget.tryConsume(10999).allowed, false, "still refused just before the margin passes");
assert.equal(budget.tryConsume(11000).allowed, true, "fits once the oldest send leaves the window");
assert.equal(budget.tryConsume(11000).allowed, false, "only one slot freed");
assert.equal(budget.tryConsume(11100).allowed, true, "the next oldest send frees the next slot");

// A refused send does not use up the budget.
const idle = createChatRateBudget({ limit: 2, windowMs: 1000, marginMs: 0 });
assert.equal(idle.tryConsume(0).allowed, true);
assert.equal(idle.tryConsume(10).allowed, true);
assert.equal(idle.tryConsume(20).allowed, false);
assert.equal(idle.tryConsume(30).allowed, false);
assert.equal(idle.tryConsume(1000).allowed, true, "refused attempts are not counted as sends");

// Any burst the client allows fits the server's fixed window: no 1 s span
// holds more than the limit.
const steady = createChatRateBudget({ limit: 3, windowMs: 1000, marginMs: 100 });
const accepted = [];
for (let now = 0; now < 10000; now += 37) {
  if (steady.tryConsume(now).allowed) accepted.push(now);
}
for (let start = 0; start < 10000; start += 37) {
  const inWindow = accepted.filter((sent) => sent >= start && sent < start + 1000).length;
  assert.ok(inWindow <= 3, `window at ${start} ms holds ${inWindow} sends`);
}

// A server refusal blocks sending for one more window.
const rejected = createChatRateBudget();
assert.equal(rejected.tryConsume(0).allowed, true);
rejected.noteRejected(500);
refused = rejected.tryConsume(600);
assert.equal(refused.allowed, false, "a server refusal blocks the next send");
assert.equal(refused.retryAfterMs, 10900);
assert.equal(rejected.tryConsume(11500).allowed, true, "the block ends after one window and the margin");

rejected.noteRejected(20000);
rejected.reset();
assert.equal(rejected.tryConsume(20001).allowed, true, "reset clears sends and the block");
assert.equal(rejected.retryAfterMs(20001), 0);

// app.js mirrors the limit before sending and keeps the text on a refusal.
const appSource = fs.readFileSync(path.join(__dirname, "..", "web", "js", "app.js"), "utf8");
const sendStart = appSource.indexOf("function sendChatMessage(");
const sendSource = appSource.slice(sendStart, appSource.indexOf("\nfunction ", sendStart + 1));
assert.match(sendSource, /chatRateBudget\?\.tryConsume\(Date\.now\(\)\)/, "sendChatMessage must check the budget");
assert.ok(sendSource.indexOf("tryConsume") < sendSource.indexOf("socket.send("), "the budget is checked before sending");
assert.match(appSource, /message\.code === "chat_rate_limited"\) \{[\s\S]{0,400}chatRateBudget\?\.noteRejected\(Date\.now\(\)\);\s*showToast\(/,
  "a server chat refusal pauses sending and tells the user in a toast");
const indexSource = fs.readFileSync(path.join(__dirname, "..", "web", "index.html"), "utf8");
const budgetScript = indexSource.indexOf('src="/js/chat-rate-budget.js"');
assert.notEqual(budgetScript, -1, "chat-rate-budget.js must be loaded by index.html");
assert.ok(budgetScript < indexSource.indexOf('src="/js/app.js"'), "chat-rate-budget.js must load before app.js");

console.log("chat rate budget tests passed");
