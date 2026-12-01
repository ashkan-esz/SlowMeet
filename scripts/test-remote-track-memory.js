// Checks web/js/remote-track-memory.js: the record app.js uses to bind a
// resumed participant's existing tracks to its tile again (B11, B9).
"use strict";

const assert = require("node:assert/strict");
const { createRemoteTrackMemory } = require("../web/js/remote-track-memory.js");

const track = (id, readyState = "live") => ({ id, readyState });
const event = (trackValue, receiver = {}) => ({ streams: [], track: trackValue, receiver });

const memory = createRemoteTrackMemory();
const audio = track("a");
const camera = track("c");
memory.remember("P2", event(audio));
memory.remember("P2", event(camera));
assert.equal(memory.size("P2"), 2);

// Binding the same track again (a rebind, or a renegotiated ontrack) keeps
// one entry for it.
memory.remember("P2", event(audio));
assert.equal(memory.size("P2"), 2, "a rebound track is not remembered twice");

// take returns what is still bindable and forgets the participant.
const taken = memory.take("P2", (entry) => entry.track !== camera);
assert.deepEqual(taken.map((entry) => entry.track.id), ["a"]);
assert.equal(memory.size("P2"), 0, "take forgets the participant");
assert.deepEqual(memory.take("P2"), []);

// Ended tracks are pruned when the participant's next track is remembered.
const ended = track("old", "ended");
memory.remember("P3", event(ended));
memory.remember("P3", event(track("new")));
assert.deepEqual(memory.take("P3").map((entry) => entry.track.id), ["new"]);

// Participants are independent; forget and clear drop them.
memory.remember("P4", event(track("x")));
memory.remember("P5", event(track("y")));
memory.forget("P4");
assert.equal(memory.size("P4"), 0);
assert.equal(memory.size("P5"), 1);
memory.clear();
assert.equal(memory.size("P5"), 0);

// Events without a participant or a track are ignored.
memory.remember("", event(track("z")));
memory.remember("P6", { streams: [] });
assert.equal(memory.size(""), 0);
assert.equal(memory.size("P6"), 0);

// A receiver carries one participant at a time: once it carries another
// participant's track, the earlier owner's entry on it is stale and dropped.
// That, not the tile's removal, is what bounds the memory.
const sharedReceiver = {};
const keptReceiver = {};
memory.remember("P7", event(track("p7-audio"), sharedReceiver));
memory.remember("P7", event(track("p7-camera"), keptReceiver));
memory.remember("P8", event(track("p8-audio"), sharedReceiver));
assert.deepEqual(memory.take("P7").map((entry) => entry.track.id), ["p7-camera"],
  "an entry whose receiver now carries another participant is dropped");
assert.deepEqual(memory.take("P8").map((entry) => entry.track.id), ["p8-audio"]);
memory.remember("P9", event(track("p9-audio"), sharedReceiver));
memory.remember("P10", event(track("p10-audio"), sharedReceiver));
assert.equal(memory.size("P9"), 0, "a participant left with no receivers is forgotten");

// The resume path in app.js: participant_left removes the tile 1.2 s later,
// and a resume inside the grace window announces participant_joined after
// that (the client's first retry is 2 s). The server swaps the media behind
// the existing receivers, so no ontrack fires and the remembered tracks are
// the only way the new tile gets the participant's audio. The left handler
// must therefore not forget them; a regression silenced every resumed
// participant's audio in reconnect-under-impairment.
const fs = require("node:fs");
const path = require("node:path");
const appSource = fs.readFileSync(path.join(__dirname, "../web/js/app.js"), "utf8");
const leftStart = appSource.indexOf('message.type === "participant_left"');
assert.ok(leftStart >= 0, "app.js participant_left handler not found");
const leftEnd = appSource.indexOf('currentSocket.addEventListener("close"', leftStart);
assert.ok(leftEnd > leftStart, "end of the app.js participant_left handler not found");
const leftHandler = appSource.slice(leftStart, leftEnd);
assert.doesNotMatch(leftHandler, /remoteTrackMemory\s*\??\.\s*(forget|clear)\s*\(/,
  "the participant_left handler drops the tracks a resume inside the grace window rebinds");

console.log("remote track memory checks passed");
