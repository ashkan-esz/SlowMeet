"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { normalizeRoundTrip, createDelayMeter, delayLine } = require("../web/js/participant-delay.js");

for (const [value, want] of [[40, 40], [1, 1], [120000, 120000], [0, null], [-1, null], [120001, null],
  [1.5, null], ["40", null], [undefined, null]]) {
  assert.equal(normalizeRoundTrip(value), want, `round trip ${value}`);
}

const stat = (id, delay, emitted) => ({ id, jitterBufferDelay: delay, jitterBufferEmittedCount: emitted });

// Half of each round trip plus what the audio waited since the last stat.
let meter = createDelayMeter();
meter.observe("a", "audio", stat("A1", 100, 48000), 0);
assert.deepEqual(meter.estimate("a", 60, 100, 0), { ms: 80, source: "network" }, "one stat gives no wait yet");
meter.observe("a", "audio", stat("A1", 100 + 0.06 * 48000, 96000), 1000);
assert.deepEqual(meter.estimate("a", 60, 100, 1000), { ms: 140, source: "audio" });

// Audio wins over video; video takes over once audio stops, then network.
meter.observe("a", "camera", stat("V1", 1, 10), 1000);
meter.observe("a", "camera", stat("V1", 1 + 0.2 * 10, 20), 2000);
assert.equal(meter.estimate("a", 60, 100, 2000).source, "audio");
assert.deepEqual(meter.estimate("a", 60, 100, 6500), { ms: 280, source: "camera" });
assert.deepEqual(meter.estimate("a", 60, 100, 8000), { ms: 80, source: "network" });

// Counters that stand still or restart are not a measurement.
meter = createDelayMeter();
meter.observe("a", "audio", stat("A1", 10, 1000), 0);
meter.observe("a", "audio", stat("A1", 10, 1000), 1000);
meter.observe("a", "audio", stat("A1", 1, 100), 2000);
assert.equal(meter.estimate("a", 60, 100, 2000).source, "network");
// Missing counters, owners and kinds are ignored.
meter.observe("a", "audio", { id: "A1" }, 3000);
meter.observe(undefined, "audio", stat("A1", 2, 200), 3000);
meter.observe("a", null, stat("A1", 2, 200), 3000);
assert.equal(meter.estimate("a", 60, 100, 3000).source, "network");

// Small changes keep the shown number; larger ones move it.
meter = createDelayMeter();
assert.equal(meter.estimate("a", 100, 100, 0).ms, 100);
assert.equal(meter.estimate("a", 110, 120, 0).ms, 100);
assert.equal(meter.estimate("a", 120, 130, 0).ms, 130);
assert.equal(meter.estimate("b", 1, 1, 0).ms, 10, "never ~0 ms");

// An unknown round trip on either side shows nothing.
assert.equal(meter.estimate("a", null, 100, 0), null);
assert.equal(meter.estimate("a", 100, undefined, 0), null);
assert.equal(delayLine(null), null);
assert.deepEqual(delayLine({ ms: 140, source: "audio" }),
  { kind: "delay", title: "Delay", detail: "Estimated from audio", rate: "~140 ms", off: false });

// Leaving and resetting drop the measured wait.
for (const drop of [(m) => m.forget("a"), (m) => m.reset()]) {
  meter = createDelayMeter();
  meter.observe("a", "audio", stat("A1", 0, 0), 0);
  meter.observe("a", "audio", stat("A1", 100, 1000), 1000);
  assert.equal(meter.estimate("a", 60, 100, 1000).source, "audio");
  drop(meter);
  assert.equal(meter.estimate("a", 60, 100, 1000).source, "network");
}

// Every language carries the line's text, and the page loads the module.
const read = (file) => fs.readFileSync(path.join(__dirname, "..", file), "utf8");
for (const language of fs.readdirSync(path.join(__dirname, "../web/js/i18n"))) {
  const source = read(`web/js/i18n/${language}`);
  for (const text of ["Delay", "Estimated from audio", "Estimated from video", "Estimated from network only"]) {
    assert.ok(source.includes(`"${text}": `), `${language} translates "${text}"`);
  }
}
const html = read("web/index.html");
const tag = html.indexOf('src="/js/participant-delay.js"');
assert.ok(tag > 0 && tag < html.indexOf('src="/js/app.js"'), "participant-delay.js loads before app.js");
// Measured only while the People panel is open, so a closed one costs nothing.
assert.match(read("web/js/app.js"), /const measuringDelay = Boolean\(delayMeter\) && peopleListVisible\(\);/);

console.log("participant delay tests passed");
