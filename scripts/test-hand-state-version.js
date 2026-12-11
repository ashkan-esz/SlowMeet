const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const appSource = fs.readFileSync(path.join(__dirname, "../web/js/app.js"), "utf8");

// Extract the real hand-version map, gate, and hand_state handler from app.js.
const mapDeclaration = appSource.match(/^const handStateVersions = new Map\(\);$/m);
assert.ok(mapDeclaration, "the per-participant hand version map should be declared");
const fnStart = appSource.indexOf("function acceptHandStateVersion(");
const fnEnd = appSource.indexOf("\nfunction participantCameraLabel(", fnStart);
assert.ok(fnStart >= 0 && fnEnd > fnStart, "hand_version gate and hand_state handler should be present");
const blockSource = `${mapDeclaration[0]}\n${appSource.slice(fnStart, fnEnd)}`;

const makeElement = (id) => ({ item: { dataset: { participantId: id, handRaised: "false", handOrder: "0" } } });
const sandbox = {
  participantElements: new Map(),
  localParticipantID: "me",
  pendingHandState: undefined,
  updateRaisedHandsUI: () => {},
  renderPeopleList: () => {}
};
sandbox.participantElements.set("y", makeElement("y"));
sandbox.participantElements.set("a", makeElement("a"));
sandbox.participantElements.set("c", makeElement("c"));
vm.createContext(sandbox);
vm.runInContext(
  `${blockSource}\nthis.handStateVersions = handStateVersions;\nthis.acceptHandStateVersion = acceptHandStateVersion;\nthis.updateParticipantHandState = updateParticipantHandState;`,
  sandbox
);

const hand = (participantID, raised, order, version) => ({
  type: "hand_state",
  participant_id: participantID,
  hand_raised: raised,
  hand_order: order,
  ...(version === undefined ? {} : { hand_version: version })
});
const stateOf = (id) => {
  const dataset = sandbox.participantElements.get(id).item.dataset;
  return { raised: dataset.handRaised, order: dataset.handOrder };
};

// Y raises at v5. A lowers at v6 and the server sends a message only about A.
// Y's v5 then arrives late: it is for Y, which has no newer applied version,
// so it must still be applied.
sandbox.updateParticipantHandState(hand("y", true, 1, 5));
sandbox.updateParticipantHandState(hand("a", false, 0, 6));
sandbox.updateParticipantHandState(hand("y", true, 1, 5));
assert.deepEqual(stateOf("y"), { raised: "true", order: "1" },
  "a late v5 for Y must still apply after A's v6 message");

// Stale-snapshot reorder: C is renumbered to #2 at v8, then to #1 at v9.
// The v9 snapshot arrives first; the older v8 must not put C back at #2.
sandbox.updateParticipantHandState(hand("c", true, 1, 9));
sandbox.updateParticipantHandState(hand("c", true, 2, 8));
assert.deepEqual(stateOf("c"), { raised: "true", order: "1" },
  "an older v8 for C must not overwrite the newer v9 order");
assert.equal(sandbox.handStateVersions.get("c"), 9);

// An equal version is still applied (not lower than the newest applied).
sandbox.updateParticipantHandState(hand("c", true, 1, 9));
assert.deepEqual(stateOf("c"), { raised: "true", order: "1" });

// Messages with no version are applied exactly as before and record nothing.
sandbox.updateParticipantHandState(hand("y", false, 0));
assert.deepEqual(stateOf("y"), { raised: "false", order: "0" },
  "an unversioned hand_state must be applied");
assert.equal(sandbox.handStateVersions.get("y"), 5, "unversioned messages must not change the stored version");
assert.equal(sandbox.acceptHandStateVersion({ participant_id: "z", hand_version: 0 }), true);
assert.equal(sandbox.acceptHandStateVersion({ participant_id: "z", hand_version: "bogus" }), true);
assert.equal(sandbox.handStateVersions.has("z"), false);

// The gate is per participant: a high version for A never blocks Y.
assert.equal(sandbox.acceptHandStateVersion({ participant_id: "a", hand_version: 50, hand_raised: false }), true);
assert.equal(sandbox.acceptHandStateVersion({ participant_id: "y", hand_version: 6 }), true);
assert.equal(sandbox.acceptHandStateVersion({ participant_id: "a", hand_version: 49 }), false);

// The per-participant map is cleared on reset (leave, rejoin, reconnect).
sandbox.handStateVersions.clear();
assert.equal(sandbox.acceptHandStateVersion({ participant_id: "a", hand_version: 1 }), true,
  "after a reset an earlier version is accepted again");

// Source wiring: the gate runs first in the handler, the entry is dropped only
// when a participant truly leaves, and the reset sites clear the map.
assert.match(appSource, /function updateParticipantHandState\(message\) \{\n  if \(!acceptHandStateVersion\(message\)\) return;/,
  "updateParticipantHandState must consult the gate before touching the DOM");
assert.match(appSource, /if \(!reconnecting\) \{[\s\S]*?handStateVersions\.delete\(leftParticipant\.id\);[\s\S]*?\}/,
  "a participant that leaves must drop its version entry");
assert.match(appSource, /participantElements\.clear\(\);\n  handStateVersions\.clear\(\);/,
  "the media reset must clear the hand version map");
assert.match(appSource, /handStatePendingTimer = undefined;\n  handStateVersions\.clear\(\);/,
  "leaving the meeting must clear the hand version map");

console.log("hand-state version checks passed");
