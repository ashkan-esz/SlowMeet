const fs = require("node:fs");
const path = require("node:path");
const {
  deriveMeetingLayoutMode,
  pinParticipant,
  unpinParticipant,
  participantPairKey,
  reconcileAutomaticParticipantPin,
  visibleParticipantIds,
  shouldFloatSelfView,
  normalizeSelfViewPosition,
  formatSelfViewPosition,
  selfViewTravel,
  selfViewPositionFromRect,
  moveSelfViewPosition,
  selfViewSizes,
  defaultSelfViewSize,
  normalizeSelfViewSize,
  nextSelfViewSize,
  stepSelfViewSize,
  parseDebugMode,
  createPoorConnectionFixture,
  chooseDebugParticipants,
  chooseActiveSpeaker,
  chooseFilmstripLayout
} = require("../web/js/meeting-layout.js");
const { chooseParticipantLayout, choosePhonePairLayout } = require("../web/js/adaptation-policy.js");

if (deriveMeetingLayoutMode({ pinnedParticipantIds: ["p1"], activeScreenShareId: "p2" }) !== "pinned" ||
    deriveMeetingLayoutMode({ activeScreenShareId: "p2" }) !== "grid" ||
    deriveMeetingLayoutMode({ pinnedParticipantIds: ["p1", "p2"] }) !== "pinned" ||
    deriveMeetingLayoutMode({}) !== "grid") {
  throw new Error("layout mode precedence is incorrect");
}
if (pinParticipant([], "p1").join(",") !== "p1" ||
    pinParticipant(["p1"], "p2").join(",") !== "p1,p2" ||
    pinParticipant(["p1", "p2"], "p3").join(",") !== "p2,p3" ||
    pinParticipant(["p1", "p2"], "p2").join(",") !== "p1,p2" ||
    unpinParticipant(["p1", "p2"], "p1").join(",") !== "p2") {
  throw new Error("two-participant pin state should preserve order and replace the oldest pin");
}
const automaticPair = reconcileAutomaticParticipantPin({
  participantIds: ["local", "remote"],
  localParticipantId: "local"
});
if (automaticPair.pinnedParticipantIds.join(",") !== "remote" ||
    automaticPair.automaticParticipantId !== "remote" ||
    automaticPair.pairKey !== participantPairKey(["local", "remote"], "local")) {
  throw new Error("a two-person room should automatically pin the remote participant");
}
const dismissedPair = reconcileAutomaticParticipantPin({
  participantIds: ["local", "remote"],
  localParticipantId: "local",
  dismissedPairKey: automaticPair.pairKey
});
if (dismissedPair.pinnedParticipantIds.length !== 0 || dismissedPair.automaticParticipantId) {
  throw new Error("a manual unpin should remain in effect for the same participant pair");
}
const changedPair = reconcileAutomaticParticipantPin({
  pinnedParticipantIds: ["remote"],
  participantIds: ["local", "replacement"],
  localParticipantId: "local",
  automaticParticipantId: "remote",
  dismissedPairKey: automaticPair.pairKey
});
if (changedPair.pinnedParticipantIds.join(",") !== "replacement" ||
    changedPair.automaticParticipantId !== "replacement" ||
    changedPair.dismissedPairKey !== null) {
  throw new Error("a changed two-person room should automatically pin its new remote participant");
}
const expandedRoom = reconcileAutomaticParticipantPin({
  pinnedParticipantIds: ["remote", "manual"],
  participantIds: ["local", "remote", "manual"],
  localParticipantId: "local",
  automaticParticipantId: "remote"
});
if (expandedRoom.pinnedParticipantIds.join(",") !== "manual" || expandedRoom.automaticParticipantId) {
  throw new Error("leaving a two-person room should clear only the automatic pin");
}
const hiddenRemote = reconcileAutomaticParticipantPin({
  participantIds: ["local", "remote"],
  localParticipantId: "local",
  hiddenParticipantIds: ["remote"]
});
if (hiddenRemote.pinnedParticipantIds.length !== 0 || hiddenRemote.automaticParticipantId) {
  throw new Error("a hidden remote tile should not be automatically pinned");
}
const pinAppSource = fs.readFileSync(path.join(__dirname, "../web/js/app.js"), "utf8");
const pinStyleSource = fs.readFileSync(path.join(__dirname, "../web/css/style.css"), "utf8");
if (!pinAppSource.includes("let pinnedParticipantIDs = []") ||
    !pinAppSource.includes("syncAutomaticParticipantPin();") ||
    !pinAppSource.includes("setPinnedParticipant(owner.participantID, { userInitiated: true })") ||
    !pinAppSource.includes("meetingViewState.pinnedParticipantIds = [...pinnedParticipantIDs]") ||
    !pinAppSource.includes("pinnedParticipantIDs.includes(participantID)")) {
  throw new Error("two-participant pin state wiring is missing");
}
if (!pinStyleSource.includes("grid-template-columns: repeat(var(--pinned-count, 1), minmax(0, 1fr));")) {
  throw new Error("pinned stage must support equal two-up tiles");
}
for (let mode = 1; mode <= 10; mode += 1) {
  if (parseDebugMode(`?debug=${mode}`) !== mode) {
    throw new Error(`debug mode ${mode} should be accepted`);
  }
}
if (parseDebugMode("?debug=0") !== 0 || parseDebugMode("?debug=11") !== 0 ||
    parseDebugMode("?debug=-1") !== 0 || parseDebugMode("?debug=1.5") !== 0 ||
    parseDebugMode("?debug=abc") !== 0 || parseDebugMode("?debug=6&debug=5") !== 6) {
  throw new Error("debug mode parsing should accept only integer values from 1 through 10");
}
if (!pinAppSource.includes('meetingLayoutHost.dataset.debugDensity = mode >= 6 ? "compact" : "default";') ||
    !pinStyleSource.includes('@media (max-width: 700px)') ||
    !pinStyleSource.includes('#meeting-layout-host[data-debug-density="compact"] .participant-meta') ||
    !pinStyleSource.includes('#meeting-layout-host[data-debug-density="compact"] .participant-state') ||
    !pinStyleSource.includes('#meeting-layout-host[data-debug-density="compact"] .participant-menu') ||
    !pinStyleSource.includes('#meeting-layout-host[data-debug-density="compact"] .participant-menu-trigger') ||
    !pinStyleSource.includes('min-width: 44px;') ||
    !pinStyleSource.includes('min-height: 44px;')) {
  throw new Error("dense debug participant controls must be scoped to mobile debug modes and retain touch targets");
}
const poorFixture = createPoorConnectionFixture();
if (poorFixture.id !== "debug-poor-network" || !poorFixture.debugPoorConnection ||
    poorFixture.debugNetwork.rttMs < 500 || poorFixture.debugNetwork.packetLoss10 < 100) {
  throw new Error("poor connection fixture is not sufficiently degraded");
}
for (let mode = 1; mode <= 10; mode += 1) {
  const participants = chooseDebugParticipants(mode);
  if (participants.length !== mode - 1) {
    throw new Error(`debug mode ${mode} should provide ${mode - 1} synthetic participants`);
  }
  if (new Set(participants.map((participant) => participant.id)).size !== participants.length) {
    throw new Error(`debug mode ${mode} should provide unique participant IDs`);
  }
}
const debugRoster = chooseDebugParticipants(10);
if (!debugRoster.some((participant) => participant.debugPoorConnection) ||
    !debugRoster.some((participant) => participant.debugTalking) ||
    !debugRoster.some((participant) => participant.audioEnabled === false) ||
    !debugRoster.some((participant) => participant.videoEnabled === false && !participant.videoPaused) ||
    !debugRoster.some((participant) => participant.videoPaused) ||
    debugRoster.filter((participant) => participant.raisedHand === true).length < 2 ||
    debugRoster.filter((participant) => participant.debugPoorConnection).length !== 1) {
  throw new Error("debug mode 10 should cover connection, talking, mute, video, and raised-hand states");
}
if (visibleParticipantIds(["local", "p1", "p2"], "local", false).join(",") !== "p1,p2") {
  throw new Error("self-view filtering must not alter the roster order");
}
if (visibleParticipantIds(["local", "p1"], "local", true).length !== 2) {
  throw new Error("self-view enabled should preserve all participants");
}
if (visibleParticipantIds(["local", "p1", "p2"], "local", true, ["p2"]).join(",") !== "local,p1" ||
    visibleParticipantIds(["local", "p1", "p2"], "local", false, ["p1"]).join(",") !== "p2") {
  throw new Error("hidden participant tiles should be excluded without changing the remaining order or self-view");
}
const floatingSelfState = {
  showSelfView: true,
  hasVisibleRemote: true,
  localParticipantId: "local",
  pinnedParticipantIds: ["remote"]
};
if (!shouldFloatSelfView(floatingSelfState)) {
  throw new Error("the self tile should float once a remote tile is visible");
}
if (shouldFloatSelfView() ||
    shouldFloatSelfView({ ...floatingSelfState, hasVisibleRemote: false }) ||
    shouldFloatSelfView({ ...floatingSelfState, showSelfView: false }) ||
    shouldFloatSelfView({ ...floatingSelfState, localParticipantId: undefined })) {
  throw new Error("the self tile should stay a full tile alone, hidden, or before the local participant is known");
}
if (shouldFloatSelfView({ ...floatingSelfState, pinnedParticipantIds: ["remote", "local"] })) {
  throw new Error("a self tile the user pinned should stay a full tile");
}
// "Show as a tile" keeps the self tile among the others without pinning it.
if (shouldFloatSelfView({ ...floatingSelfState, selfAsTile: true })) {
  throw new Error("a self tile shown as a tile should not float");
}
// The floating self-view's place: fractions of the room it has to move in.
const samePosition = (position, x, y) => position.x === x && position.y === y;
if (!samePosition(normalizeSelfViewPosition(undefined), 1, 1) ||
    !samePosition(normalizeSelfViewPosition("nowhere"), 1, 1) ||
    !samePosition(normalizeSelfViewPosition(","), 1, 1) ||
    !samePosition(normalizeSelfViewPosition("0.25,0.8"), 0.25, 0.8) ||
    !samePosition(normalizeSelfViewPosition({ x: -3, y: 7 }), 0, 1) ||
    !samePosition(normalizeSelfViewPosition({ x: 0.33333, y: "x" }), 0.3333, 1) ||
    ["constructor", "toString", "__proto__", "hasOwnProperty"].some((name) => !samePosition(normalizeSelfViewPosition(name), 1, 1)) ||
    !samePosition(normalizeSelfViewPosition("top-left"), 0, 0) ||
    !samePosition(normalizeSelfViewPosition("bottom-left"), 0, 1) ||
    formatSelfViewPosition({ x: 0.33333, y: 2 }) !== "0.3333,1") {
  throw new Error("a self-view position should be two clamped fractions, default bottom right, and read the corner names stored before");
}
const dragStage = { left: 10, top: 60, width: 1244, height: 640 };
const dragMargins = { inset: 16, reserveTop: 50, reserveBottom: 0 };
const dragTravel = selfViewTravel({ width: 224, height: 126 }, dragStage, dragMargins);
if (dragTravel.left !== 26 || dragTravel.top !== 126 || dragTravel.width !== 988 || dragTravel.height !== 432 ||
    selfViewTravel({ width: 400, height: 900 }, { left: 0, top: 0, width: 300, height: 500 }, { inset: 10 }).width !== 0 ||
    selfViewTravel({ width: 400, height: 900 }, { left: 0, top: 0, width: 300, height: 500 }, { inset: 10 }).height !== 0) {
  throw new Error("the room the self-view moves in is the stage less its margin and the bands kept clear, never negative");
}
if (!samePosition(selfViewPositionFromRect({ left: 26, top: 126, width: 224, height: 126 }, dragStage, dragMargins), 0, 0) ||
    !samePosition(selfViewPositionFromRect({ left: 1014, top: 558, width: 224, height: 126 }, dragStage, dragMargins), 1, 1) ||
    !samePosition(selfViewPositionFromRect({ left: 520, top: 342, width: 224, height: 126 }, dragStage, dragMargins), 0.5, 0.5) ||
    !samePosition(selfViewPositionFromRect({ left: -500, top: 5000, width: 224, height: 126 }, dragStage, dragMargins), 0, 1) ||
    !samePosition(selfViewPositionFromRect({ left: 0, top: 0, width: 400, height: 900 }, { left: 0, top: 0, width: 300, height: 500 }), 1, 1)) {
  throw new Error("a dropped self-view should stay where it was dropped, inside the room it has");
}
// An axis with no room keeps the place the tile had there.
if (!samePosition(selfViewPositionFromRect({ left: 160, top: 10, width: 227, height: 151 }, { left: 0, top: 0, width: 620, height: 164 }, { inset: 10 }, { x: 0.2, y: 0 }), 0.4021, 0) ||
    !samePosition(selfViewPositionFromRect({ left: 10, top: 80, width: 640, height: 100 }, { left: 0, top: 0, width: 620, height: 400 }, { inset: 10 }, "0.7,0.3"), 0.7, 0.25)) {
  throw new Error("a drag along the one axis that has room must not move the self-view on the other");
}
if (!samePosition(moveSelfViewPosition({ x: 1, y: 1 }, "ArrowLeft"), 0.9, 1) ||
    !samePosition(moveSelfViewPosition({ x: 0.5, y: 0.5 }, "ArrowUp"), 0.5, 0.4) ||
    !samePosition(moveSelfViewPosition("0,0", "ArrowUp"), 0, 0) ||
    !samePosition(moveSelfViewPosition({ x: 0.95, y: 0.95 }, "ArrowRight"), 1, 0.95) ||
    !samePosition(moveSelfViewPosition({ x: 0.5, y: 0.95 }, "ArrowDown"), 0.5, 1) ||
    moveSelfViewPosition({ x: 0.5, y: 0.5 }, "Enter") !== undefined) {
  throw new Error("arrow keys should nudge the self-view a step and stop at the edges");
}
if (selfViewSizes.join(",") !== "small,medium,large" || defaultSelfViewSize !== "medium" ||
    normalizeSelfViewSize("huge") !== "medium" || normalizeSelfViewSize(undefined) !== "medium" ||
    normalizeSelfViewSize("large") !== "large" || normalizeSelfViewSize("small") !== "small" ||
    [nextSelfViewSize("small"), nextSelfViewSize("medium"), nextSelfViewSize("large"), nextSelfViewSize(undefined)].join(",") !== "medium,large,small,large" ||
    [stepSelfViewSize("small", 1), stepSelfViewSize("large", 1), stepSelfViewSize("small", -1), stepSelfViewSize("medium", -1)].join(",") !== "medium,large,small,small") {
  throw new Error("the self-view has three sizes, medium by default: a double tap wraps round them, plus and minus stop at the ends");
}
const five =chooseParticipantLayout({ width: 1200, height: 620, count: 5 });
if (five.columns !== 3 || five.rows !== 2 || five.rowCounts.join(",") !== "3,2") {
  throw new Error("five tiles should use the largest fitting responsive layout");
}
// A four-person room on a desktop stage is a balanced 2x2 grid, and its tiles
// are never smaller than the tiles of a five-person room on the same stage.
for (const [width, height] of [[1440, 900], [1200, 620], [780, 493]]) {
  const four = chooseParticipantLayout({ width, height, count: 4 });
  const usedWidth = four.columns * four.tileWidth + Math.max(0, four.columns - 1) * 12;
  const usedHeight = four.rows * four.tileHeight + Math.max(0, four.rows - 1) * 12;
  if (four.columns !== 2 || four.rows !== 2 || four.rowCounts.join(",") !== "2,2" || four.overflow ||
      usedWidth > width + 0.01 || usedHeight > height + 0.01) {
    throw new Error(`four participants should use a fitting 2x2 layout at ${width}x${height}`);
  }
  // The tiles keep the camera aspect ratio and are as large as the stage
  // allows: the grid touches the stage edge on at least one axis.
  if (Math.abs(four.tileWidth / four.tileHeight - 16 / 9) > 0.001 ||
      (usedWidth < width - 0.01 && usedHeight < height - 0.01)) {
    throw new Error(`four-participant tiles should be 16:9 and fill the stage on one axis at ${width}x${height}`);
  }
  const fiveOnSameStage = chooseParticipantLayout({ width, height, count: 5 });
  if (four.tileWidth < fiveOnSameStage.tileWidth) {
    throw new Error(`four-participant tiles should not be narrower than five-participant tiles at ${width}x${height}`);
  }
  // The app feeds the previous column count back in as preferredColumns. When
  // a fifth participant leaves (or a third joins), the stale preference must
  // not keep the four remaining tiles in a 1x4, 3+1 or 4x1 grid. The
  // five-person grid is 3 columns on some of these stages and 2 on others, so
  // every stale column count is checked explicitly.
  for (const staleColumns of new Set([1, 3, 4, fiveOnSameStage.columns])) {
    const afterChange = chooseParticipantLayout({ width, height, count: 4, preferredColumns: staleColumns });
    if (afterChange.columns !== 2 || afterChange.rowCounts.join(",") !== "2,2" ||
        afterChange.tileWidth !== four.tileWidth) {
      throw new Error(`four participants should return to the 2x2 layout from a stale ${staleColumns}-column preference at ${width}x${height}`);
    }
  }
  // The same holds with the arguments app.js passes for a desktop window
  // (updateParticipantLayout: minTileWidth from the stage width, 82 px
  // minimum height, 1000 px cap above a 1400 px window, 720 px below; the
  // stage width stands in for the window width here).
  const appArgs = {
    width,
    height,
    gap: 12,
    maxColumns: 0,
    minTileWidth: Math.min(180, Math.max(160, width / 2.6)),
    minTileHeight: 82,
    maxTileWidth: width > 1400 ? 1000 : 720
  };
  const fourInApp = chooseParticipantLayout({ ...appArgs, count: 4, preferredColumns: 3 });
  const fiveInApp = chooseParticipantLayout({ ...appArgs, count: 5 });
  if (fourInApp.columns !== 2 || fourInApp.rowCounts.join(",") !== "2,2" || fourInApp.overflow ||
      fourInApp.tileWidth < fiveInApp.tileWidth) {
    throw new Error(`four participants should use a 2x2 layout with the app's layout arguments at ${width}x${height}`);
  }
}
// An upright phone shows three to six tiles two per row, filling the height.
for (const [width, height] of [[304, 470], [344, 560], [370, 740], [410, 810]]) {
  for (const [count, rowCounts] of [[3, "2,1"], [4, "2,2"], [5, "2,2,1"], [6, "2,2,2"]]) {
    const pairs = choosePhonePairLayout({ width, height, count, gap: 8 });
    if (pairs?.columns !== 2 || pairs.rowCounts.join(",") !== rowCounts ||
        Math.abs(pairs.tileWidth * 2 + 8 - width) > 0.01 ||
        Math.abs(pairs.tileHeight * pairs.rows + 8 * (pairs.rows - 1) - height) > 0.01) {
      throw new Error(`${count} tiles should pair up and fill a ${width}x${height} phone stage`);
    }
  }
}
const phoneStage = { width: 370, height: 740, count: 4 };
if (choosePhonePairLayout({ ...phoneStage, count: 2 }) || choosePhonePairLayout({ ...phoneStage, count: 7 }) ||
    choosePhonePairLayout({ ...phoneStage, width: 740, height: 320 }) ||
    choosePhonePairLayout({ ...phoneStage, width: 200 }) ||
    choosePhonePairLayout({ ...phoneStage, landscapeCameras: 2, portraitCameras: 1 }) ||
    !choosePhonePairLayout({ ...phoneStage, landscapeCameras: 1, portraitCameras: 1 })) {
  throw new Error("phone pairs are only for three to six tiles on an upright stage without mostly landscape cameras");
}
const wide = chooseParticipantLayout({ width: 1200, height: 620, count: 6 });
const narrow = chooseParticipantLayout({ width: 344, height: 500, count: 6 });
const ultraNarrow = chooseParticipantLayout({ width: 120, height: 1110, count: 5, minTileWidth: 132 });
const eight = chooseParticipantLayout({ width: 1200, height: 620, count: 8 });
const nine = chooseParticipantLayout({ width: 1200, height: 620, count: 9 });
if (wide.columns !== 3 || wide.rows !== 2 || narrow.columns !== 2 || narrow.rows !== 3 ||
    ultraNarrow.columns !== 1 || ultraNarrow.rows !== 5 ||
    eight.columns !== 3 || eight.rows !== 3 || nine.columns !== 3 || nine.rows !== 3 ||
    [five, wide, narrow, ultraNarrow, eight, nine].some((layout) => layout.overflow)) {
  throw new Error("participant layouts should use fitting responsive grids without overflow");
}
for (const [width, height] of [[368, 220], [748, 220], [1408, 300]]) {
  for (let count = 1; count <= 8; count += 1) {
    const layout = chooseParticipantLayout({ width, height, count, minTileWidth: 104, minTileHeight: 58 });
    const usedWidth = layout.columns * layout.tileWidth + Math.max(0, layout.columns - 1) * 12;
    const usedHeight = layout.rows * layout.tileHeight + Math.max(0, layout.rows - 1) * 12;
    if (usedWidth > width + 0.01 || usedHeight > height + 0.01 || layout.overflow) {
      throw new Error(`pinned companion grid ${width}x${height} count ${count} must fit`);
    }
  }
}
if (chooseActiveSpeaker(new Map([["muted", 9], ["quiet", 2], ["loud", 4]]), new Set(["muted"])) !== "loud") {
  throw new Error("muted speakers must not win active-speaker selection");
}

// Reference copy of the original sort-based chooseActiveSpeaker. The single-pass
// implementation must return identical results for every input.
function legacyChooseActiveSpeaker(levels, mutedIds = new Set()) {
  return [...(levels instanceof Map ? levels : new Map())]
    .filter(([id, level]) => !mutedIds.has(id) && Number.isFinite(level))
    .sort((left, right) => right[1] - left[1] || String(left[0]).localeCompare(String(right[0])))[0]?.[0] || null;
}

function assertActiveSpeakerMatchesLegacy(levels, mutedIds, label) {
  const expected = legacyChooseActiveSpeaker(levels, mutedIds);
  const actual = chooseActiveSpeaker(levels, mutedIds);
  if (!Object.is(actual, expected)) {
    throw new Error(`chooseActiveSpeaker ${label}: expected ${String(expected)} but got ${String(actual)}`);
  }
}

{
  const noMuted = new Set();
  const mutedA = new Set(["a"]);
  const mutedNumeric = new Set([0, 10]);
  const nonMapInputs = [undefined, null, 0, "abc", [["a", 1]], { a: 1 }, new Set(["a"])];
  nonMapInputs.forEach((input, index) => {
    assertActiveSpeakerMatchesLegacy(input, noMuted, `non-Map input ${index}`);
    assertActiveSpeakerMatchesLegacy(input, mutedA, `non-Map input ${index} with muted`);
  });
  assertActiveSpeakerMatchesLegacy(undefined, undefined, "undefined muted default");

  const fixedCases = [
    ["empty map", new Map()],
    ["single entry", new Map([["x", 1]])],
    ["single NaN entry", new Map([["x", NaN]])],
    ["NaN, Infinity and -Infinity levels", new Map([["a", NaN], ["b", Infinity], ["c", -Infinity], ["d", 3]])],
    ["only non-finite levels", new Map([["a", NaN], ["b", Infinity], ["c", -Infinity]])],
    ["negative levels", new Map([["a", -1], ["b", -0.5], ["c", -3]])],
    ["-0 before 0", new Map([["b", -0], ["a", 0]])],
    ["0 before -0", new Map([["b", 0], ["a", -0]])],
    ["zero id wins by level", new Map([[0, 9], [1, 2]])],
    ["numeric ids tie", new Map([[2, 5], [10, 5], [1, 5]])],
    ["zero id ties", new Map([[0, 5], [1, 5]])],
    ["empty string id", new Map([["", 4], ["a", 4]])],
    ["empty string id alone", new Map([["", 4]])],
    ["muted winner", new Map([["muted", 9], ["quiet", 2], ["loud", 4]])]
  ];
  for (const [label, levels] of fixedCases) {
    assertActiveSpeakerMatchesLegacy(levels, noMuted, label);
    assertActiveSpeakerMatchesLegacy(levels, mutedA, `${label} with muted a`);
    assertActiveSpeakerMatchesLegacy(levels, new Set(["muted"]), `${label} with muted`);
    assertActiveSpeakerMatchesLegacy(levels, mutedNumeric, `${label} with numeric muted`);
  }

  // Every insertion order of tied levels exercises Map-order tie-breaking.
  const tiedIds = ["b", "a", "B", "é", "e"];
  const permute = (items) => (items.length <= 1
    ? [items]
    : items.flatMap((item, index) => permute([...items.slice(0, index), ...items.slice(index + 1)]).map((rest) => [item, ...rest])));
  for (const order of permute(tiedIds)) {
    const levels = new Map(order.map((id) => [id, 5]));
    assertActiveSpeakerMatchesLegacy(levels, noMuted, `tie order ${order.join(",")}`);
    assertActiveSpeakerMatchesLegacy(levels, new Set(["a"]), `tie order ${order.join(",")} with muted a`);
    assertActiveSpeakerMatchesLegacy(levels, new Set(["e", "B"]), `tie order ${order.join(",")} with muted e,B`);
  }
  // Exact localeCompare equality keeps the first entry in Map order.
  assertActiveSpeakerMatchesLegacy(new Map([["same", 1], ["same2", 1]]), noMuted, "distinct ids tie");
  assertActiveSpeakerMatchesLegacy(new Map([[1, 3], ["1", 3]]), noMuted, "number and string with same text");
  assertActiveSpeakerMatchesLegacy(new Map([["1", 3], [1, 3]]), noMuted, "string then number with same text");

  // Deterministic randomized comparison (LCG, fixed seed).
  let seed = 20260429;
  const nextRandom = () => {
    seed = (seed * 1664525 + 1013904223) % 4294967296;
    return seed / 4294967296;
  };
  const pick = (items) => items[Math.floor(nextRandom() * items.length)];
  const idAlphabet = ["a", "b", "A", "e", "é", "0", "10", ""];
  const levelChoices = [-1, -0, 0, 1, 2, 0.5, NaN, Infinity, -Infinity];
  for (let iteration = 0; iteration < 500; iteration += 1) {
    const size = Math.floor(nextRandom() * 7);
    const levels = new Map();
    for (let index = 0; index < size; index += 1) {
      levels.set(pick(idAlphabet), pick(levelChoices));
    }
    const muted = new Set();
    for (const id of idAlphabet) {
      if (nextRandom() < 0.25) muted.add(id);
    }
    assertActiveSpeakerMatchesLegacy(levels, muted, `random iteration ${iteration}`);
  }
}

const indexSource = fs.readFileSync(path.join(__dirname, "..", "web/index.html"), "utf8");
const appSource = fs.readFileSync(path.join(__dirname, "..", "web/js/app.js"), "utf8");
const addParticipantStart = appSource.indexOf("function addParticipant(participant) {");
const addParticipantEnd = appSource.indexOf("\nfunction setParticipantHandState", addParticipantStart);
const addParticipantSource = appSource.slice(addParticipantStart, addParticipantEnd);
if (addParticipantStart < 0 || addParticipantEnd < 0 ||
    (addParticipantSource.match(/updateParticipantPagination\(\)/g) || []).length !== 2) {
  throw new Error("adding or reconnecting a participant must refresh visible camera subscriptions");
}
if (!indexSource.includes('data-action="hide-tile"') ||
    !appSource.includes("const hiddenParticipantIDs = new Set()") ||
    !appSource.includes('showTile.dataset.action = "show-tile"') ||
    !appSource.includes("hiddenParticipantIDs.has(participantID)")) {
  throw new Error("local tile hiding must be available from the tile menu and restorable from the People list");
}
if (!appSource.includes("pinnedParticipantIDs = unpinParticipant(pinnedParticipantIDs, participantID)") ||
    !appSource.includes("(!element.item.hidden || hiddenParticipantIDs.has(participantID))")) {
  throw new Error("hiding a pinned tile must clear its pin while preserving its video subscription");
}
const styleSource = fs.readFileSync(path.join(__dirname, "..", "web/css/style.css"), "utf8");
if (!indexSource.includes('id="participant-menu-stage-focus"') ||
    !indexSource.includes('id="participant-stage-focus-exit"') ||
    !appSource.includes("let stageFocusParticipantID") ||
    !appSource.includes("function setStageFocusParticipant(participantID, trigger)") ||
    !appSource.includes('stageFocusParticipantID === owner.participantID') ||
    !appSource.includes('stageFocusExit?.addEventListener("click", () => clearStageFocus(true));') ||
    !appSource.includes('if (stageFocusParticipantID) clearStageFocus(true);\n    return;\n  }') ||
    !appSource.includes('if (stageFocusParticipantID === owner.participantID) {\n      clearStageFocus(true);\n    }') ||
    !styleSource.includes('.meeting-layout-host[data-stage-focus="true"] .participant-tile.is-stage-focused') ||
    !styleSource.includes('.meeting-layout-host[data-stage-focus="true"] .participant-tile.is-stage-suppressed') ||
    !styleSource.includes('.stage-focus-exit')) {
  throw new Error("single-tile expanded stage view must be available from the tile menu and exit safely");
}
if ((indexSource.match(/id="participant-menu-stage-focus"/g) || []).length !== 1 ||
    (indexSource.match(/id="participant-stage-focus-exit"/g) || []).length !== 1) {
  throw new Error("single-tile expanded view controls must not be duplicated");
}
for (const element of [
  'class="mobile-more-actions"',
  'id="mobile-people"'
]) {
  if (!indexSource.includes(element)) {
    throw new Error(`mobile meeting action is missing: ${element}`);
  }
}
if (indexSource.includes('id="mobile-chat"') || indexSource.includes('id="mobile-raise-hand"')) {
  throw new Error("chat and raise-hand actions must stay in the meeting toolbar, not quick actions");
}
for (const behavior of [
  'const mobilePeople = document.querySelector("#mobile-people");',
  'function openPeoplePanel(trigger = participantsButton)',
  'mobilePeople?.addEventListener("click", () => openPeoplePanel(mobilePeople));'
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`mobile meeting action behavior is missing: ${behavior}`);
  }
}
for (const behavior of [
  "function closeOpenPanel(restoreFocus = true) {",
  'meetingViewState.openPanel = "none";',
  "const chatWasOpen = Boolean(chatRail && !chatRail.hidden);",
  "setChatOpen(false, null, restoreFocus);",
  "setSidebarOpen(false, null, restoreFocus && sidebarWasOpen && !chatWasOpen);",
  'closeChat?.addEventListener("click", () => closeOpenPanel());',
  'closeSidebar.addEventListener("click", () => {\n  closeOpenPanel();\n});',
  'sidebarBackdrop.addEventListener("click", () => {\n  closeOpenPanel();\n});',
  'if (event.key === "Escape") {',
  'if (stageFocusParticipantID) {',
  'clearStageFocus(true);',
  'if (document.fullscreenElement === meeting) {',
  'if (connectionPopover && !connectionPopover.hidden) {\n      setConnectionPopoverOpen(false);\n      return;\n    }',
  'if (reactionPicker && !reactionPicker.hidden) {\n      setReactionPickerOpen(false);\n      return;\n    }',
  'if (chatEmojiPicker && !chatEmojiPicker.hidden) {\n      setChatEmojiPickerOpen(false);\n      return;\n    }',
  'closeOpenPanel();\n      return;',
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`panel close behavior is missing: ${behavior}`);
  }
}
for (const behavior of [
  'setTimeout(() => chatRail.classList.add("is-open"), 0);',
  'setTimeout(() => chatInput?.focus(), 0);'
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`chat panel opening must not depend on a stalled animation frame: ${behavior}`);
  }
}
for (const behavior of [
  'setTimeout(() => {\n      connectionPopover.classList.add("is-open");',
  'closeConnectionPopover?.focus();\n    }, 0);'
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`connection popover opening must not depend on a stalled animation frame: ${behavior}`);
  }
}
for (const behavior of [
  'function openPeoplePanel(trigger = participantsButton) {\n  setOpenPanel("people", trigger);\n  setTimeout(() => {',
  'peopleList.focus({ preventScroll: true });\n  }, 0);'
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`People panel focus must not depend on a stalled animation frame: ${behavior}`);
  }
}
if ((appSource.match(/closeOpenPanel\(false\);/g) || []).length < 2) {
  throw new Error("connection popover and meeting teardown must clear panel state");
}
if ((indexSource.match(/id="receive-video"/g) || []).length !== 1 ||
    indexSource.includes("pause-all") || indexSource.includes("more-receive-video") ||
    appSource.includes("pauseAll") || appSource.includes("moreReceiveVideo")) {
  throw new Error("legacy incoming-video controls are still present");
}
for (const behavior of [
  "navigator.mediaDevices.getUserMedia({",
  "video: {",
  "cameraSender",
  "screenSender",
  "renderMeetingLayout()",
  "cameraVideo",
  "screenVideo",
  "media_stream_id"
]) {
  if (!appSource.includes(behavior) && !indexSource.includes(behavior)) {
    throw new Error(`meeting layout/media contract is missing: ${behavior}`);
  }
}
if (!appSource.includes('item.classList.toggle("is-poor-connection", normalized === "poor")') ||
    !appSource.includes('debugPoorConnection') ||
    !appSource.includes('cameraOperation') ||
    !appSource.includes(': (attempt < 2 ? 100 * (attempt + 1) : undefined);') ||
    !appSource.includes('? cameraFlip.BUSY_RETRY_DELAYS_MS[attempt]')) {
  throw new Error("media and poor-connection state handling is missing");
}
if (!indexSource.includes('data-network-label') || !indexSource.includes('id="chat-rail"')) {
  throw new Error("meeting status and chat rail markup is missing");
}
if ((indexSource.match(/id="leave"/g) || []).length !== 1 ||
    !indexSource.includes('<button id="leave"') ||
    !indexSource.includes('<div class="toolbar-leave">\n          <button id="leave"')) {
  throw new Error("leave control must remain a single action inside its toolbar wrapper");
}
for (const rule of [
  ".stage-panel {\n  border: 0;",
  ".participant-grid {\n  width: 100%;",
  "@media (max-height: 1220px) and (min-width: 901px)",
  "@media (min-height: 1101px) and (min-width: 901px)",
  ".participant-grid > li.participant-tile",
  ".participant-grid.has-remote > li.participant-tile.is-local",
  ".meeting-toolbar {\n  justify-content: space-between;",
  ".meeting-toolbar::before",
  ".meeting-toolbar > #leave",
  ".network-chip.connection {\n  min-width: 0;"
]) {
  if (!styleSource.includes(rule)) {
    throw new Error(`meeting UI refinement rule is missing: ${rule}`);
  }
}
// Opening a side rail must not move the toolbar: on wide windows the toolbar
// row spans both columns, and no control is hidden while a rail is open.
if (!/@media \(min-width: 901px\) \{\n  \.meeting-shell \{ grid-template-areas: "header header" "stage rail" "bar bar"; \}/.test(styleSource)) {
  throw new Error("the wide toolbar row must span the side rail column");
}
if (/\.meeting-shell\.has-rail \.meeting-toolbar #/.test(styleSource)) {
  throw new Error("opening a side rail must not hide toolbar controls (the toolbar would shift)");
}
// Top-of-stage banners share one stacking column so they never overlap.
const stageBanners = indexSource.match(/<div class="stage-banners">([\s\S]*?)\n          <\/div>\n/);
if (!stageBanners || !["meeting-alert", "path-fallback-banner", "rotation-suggest-banner", "meeting-status"]
  .every((id) => stageBanners[1].includes(`id="${id}"`))) {
  throw new Error("the stage alerts, fallback banners and meeting status must share the stage-banners column");
}
const stageBannersRule = styleSource.match(/\.stage-banners \{([^}]*)\}/);
if (!stageBannersRule || !/flex-direction: column;/.test(stageBannersRule[1]) || !/gap: 8px;/.test(stageBannersRule[1]) ||
    !/pointer-events: none;/.test(stageBannersRule[1]) ||
    !/\.stage-banners > \.meeting-alert,\n\.stage-banners > \.meeting-status \{\n  position: static;/.test(styleSource)) {
  throw new Error("stage banners must stack in a flex column instead of fixed overlapping offsets");
}
if (!stageBannersRule || !/z-index: calc\(var\(--lm-z-popover, 1100\) - 1\);/.test(stageBannersRule[1])) {
  throw new Error("stage banners must paint under the connection popover");
}
// A long toast wraps at the region's cap instead of widening its auto track
// past the screen edge.
if (!/\.toast-region \{[^}]*grid-template-columns: minmax\(0, max-content\);[^}]*max-width: min\(420px, calc\(100vw - 32px\)\);/.test(styleSource)) {
  throw new Error("the toast track must be capped by the toast region width");
}
// Firefox drew the mirrored floating self-view as an empty tile unless the
// flipped video went through a filter (or a mask, or lost the flip).
if (!styleSource.includes(".meeting-layout-host video.local-camera-preview { transform: scaleX(-1); filter: opacity(.999); }")) {
  throw new Error("the mirrored self-view must be drawn through a no-op filter, or Firefox shows it blank");
}
// Tile names wrap at spaces and stop at two lines.
const tileNameRule = styleSource.match(/\n\.participant-name \{\n([^}]*)\}/);
if (!tileNameRule || !/-webkit-line-clamp: 2;/.test(tileNameRule[1]) || !/overflow-wrap: break-word;/.test(tileNameRule[1]) ||
    !/overflow: hidden;/.test(tileNameRule[1]) || /overflow-wrap: anywhere;/.test(tileNameRule[1])) {
  throw new Error("participant tile names must clamp to two lines without breaking mid-word");
}
// On a landscape phone the connection popover scrolls instead of running
// below the screen.
const popoverRule = styleSource.match(/\n\.connection-popover \{\n([^}]*)\}/);
if (!popoverRule || !/max-height: calc\(100dvh - 52px - 84px - 12px\);/.test(popoverRule[1]) ||
    !/overflow-y: auto;/.test(popoverRule[1])) {
  throw new Error("the connection popover must cap its height and scroll");
}
// The join error is revealed even when the sticky Join button covers it.
if (!/if \(level === "error"\) status\.scrollIntoView\?\.\(\{ block: "nearest" \}\);/.test(appSource)) {
  throw new Error("join-form errors must scroll the status line into view");
}
// The camera-off avatar is sized by its tile, not the viewport, and a tile too
// short for the "Camera off" chip drops it.
if (!/\.participant-video \{ container: tile \/ size; \}/.test(styleSource) ||
    !/--avatar-size: clamp\(40px, 45cqmin, 132px\);/.test(styleSource) ||
    !/@container tile \(max-height: 135px\) \{[^@]*\[data-camera="off"\]\[data-connection="connected"\] \.participant-state \{ display: none; \}/.test(styleSource) ||
    // Only tiles whose chip is hidden may raise the avatar into the chip band.
    /@container tile \(max-height: 135px\) \{[^@]*\n  \.participant-avatar \{/.test(styleSource) ||
    !/inset: var\(--avatar-top, 50%\) auto auto 50%;\n  width: var\(--avatar-size\);\n  height: var\(--avatar-size\);/.test(styleSource) ||
    /clamp\(72px, 13vw, 132px\)/.test(styleSource)) {
  throw new Error("the camera-off avatar must scale with its tile");
}
// Short landscape: the overlay insets stay out of the in-flow desktop rail,
// and the compact 48/64 rows win over the later 701px+ dock rows.
const shortLandscapeBlocks = [...styleSource.matchAll(/@media \(max-height: 520px\) and \(orientation: landscape\) \{([^@]*?)\n\}/g)];
if (shortLandscapeBlocks.length === 0 || shortLandscapeBlocks.some((block) => /meeting-sidebar|sidebar-backdrop/.test(block[1]))) {
  throw new Error("short-landscape sidebar insets must not apply to the desktop rail");
}
if (!styleSource.includes("@media (max-width: 900px) and (max-height: 520px) and (orientation: landscape) {\n  .meeting-sidebar { inset-block-start: 48px; inset-block-end: 64px; }")) {
  throw new Error("the overlay sidebar must keep its short-landscape insets");
}
const dockRows = styleSource.lastIndexOf("@media (min-width: 701px) and (max-width: 900px) {\n  .meeting-shell { grid-template-rows: 52px minmax(0, 1fr) 76px; }");
const compactRows = styleSource.lastIndexOf("@media (min-width: 701px) and (max-height: 520px) and (orientation: landscape) {\n  .meeting-shell { grid-template-rows: 48px minmax(0, 1fr) 64px; }");
if (dockRows < 0 || compactRows < dockRows) {
  throw new Error("landscape phones must get the compact header and bar rows");
}
if (!/@media \(min-width: 701px\) \{[^@]*\.meeting-shell \{ grid-template-rows: 48px minmax\(0, 1fr\) 76px; \}\n\}/.test(styleSource) ||
    !styleSource.includes("@media (min-width: 901px) {\n  .meeting-header { min-height: 48px; }\n}")) {
  throw new Error("the desktop header must be as tall as its 48px row");
}
if (!styleSource.includes("@media (min-width: 701px) and (max-width: 900px) and (max-height: 520px) and (orientation: landscape) {\n  .chat-rail { inset-block-start: 48px; inset-block-end: 64px; }")) {
  throw new Error("the chat overlay must match the compact landscape rows");
}
for (const rule of [
  "background: color-mix(in srgb, var(--chip-tone) 12%, var(--lm-surface-2));",
  ".network-chip.connection.connecting {\n  --chip-tone: var(--lm-text-dim);",
  ".network-chip.connection.good {\n  --chip-tone: var(--lm-success);\n  color: var(--lm-text);",
  ".network-chip.connection.fair {\n  --chip-tone: var(--lm-warning);",
  ".network-chip.connection.poor {\n  --chip-tone: var(--lm-danger);",
  ".network-chip.connection.fair .network-chip__bar:nth-child(n + 3),\n.network-chip.connection.poor .network-chip__bar:nth-child(n + 2) {\n  opacity: .24;"
]) {
  if (!styleSource.includes(rule)) {
    throw new Error(`connection chip state color rule is missing: ${rule}`);
  }
}
if (!styleSource.includes(".network-chip.connection .network-chip__copy small {\n  color: currentColor;\n  font-size: 11px;\n  font-weight: 600;") ||
    styleSource.includes(".network-chip.connection .network-chip__copy small {\n    display: none;")) {
  throw new Error("connection summary must remain readable in compact desktop layouts");
}
for (const rule of [
  "grid-template-columns: repeat(var(--layout-columns, 1), minmax(0, 1fr));",
  "grid-template-rows: repeat(var(--layout-rows, 1), minmax(0, 1fr)) !important;",
  ".pinned-layout { grid-template-columns: minmax(0, 1fr);",
  ".pinned-layout[data-unpinned-count=\"0\"]",
  "grid-template-columns: repeat(var(--filmstrip-columns, 1), minmax(0, 1fr));",
  "@media (min-width: 721px)",
  "[data-debug-mode=\"3\"][data-layout-mode=\"pinned\"] > .pinned-layout[data-pinned-count=\"1\"] > .layout-filmstrip",
  "grid-template-columns: repeat(var(--filmstrip-columns, 1), minmax(0, 1fr));",
  "grid-template-rows: minmax(0, 1fr);",
  "overflow: hidden !important;",
  ".participant-tile > .participant-video",
  "height: 100% !important;",
  "@media (max-width: 700px) and (orientation: portrait)",
  "[data-layout-mode=\"pinned\"] > .pinned-layout[data-pinned-count=\"2\"] > .layout-main",
  "grid-template-rows: repeat(2, minmax(0, 1fr));",
  "aspect-ratio: 16 / 9;",
  "[data-layout-mode=\"pinned\"] > .pinned-layout[data-pinned-count=\"2\"]",
  "grid-template-rows: minmax(0, 1.3fr) minmax(0, .7fr);",
  "grid-template-rows: repeat(var(--filmstrip-rows, 1), var(--filmstrip-tile-height, 90px));",
  "row-gap: 8px;",
  "align-content: start;",
  "height: var(--filmstrip-tile-height, 90px);",
  "[data-pinned-count=\"2\"][data-unpinned-count=\"1\"] > .layout-filmstrip > .participant-tile",
  "width: 240px;",
  "height: 135px;",
  "@media (max-width: 700px) and (orientation: landscape)",
  "[data-layout-mode=\"pinned\"] > .pinned-layout[data-pinned-count=\"1\"]",
  "grid-template-rows: minmax(0, .8fr) minmax(0, 1fr);",
  "[data-columns=\"2\"][data-rows=\"2\"] > .participant-tile:nth-child(3):last-child",
  "grid-column: 1 / -1;"
]) {
  if (!styleSource.includes(rule)) {
    throw new Error(`no-scroll participant layout rule is missing: ${rule}`);
  }
}
for (const behavior of [
  'meetingLayoutHost.dataset.debugMode = String(mode)',
  'pinnedLayout?.dataset.pinnedCount === "1" && !isMobilePinned',
  'String(Math.max(1, filmstripItems.length))',
  'pinnedLayout.dataset.unpinnedCount',
  'const screenMain = hasScreen;',
  'setStylePropertyIfChanged(filmstripContainer, "--filmstrip-columns"',
  'filmstripContainer.dataset.overflow = "false"',
  'maxColumns: 0',
  'choosePhonePairLayout({',
  'participants.dataset.phonePairs = pairs'
]) {
  if (!appSource.includes(behavior)) {
    throw new Error(`responsive participant layout behavior is missing: ${behavior}`);
  }
}
if (appSource.includes('mode === "screen-share"') ||
    appSource.includes('screenShareLayout') ||
    appSource.includes('screenShareMain') ||
    styleSource.includes('.screen-share-layout')) {
  throw new Error("screen sharing must not create a dedicated layout");
}
// Tile frames are overlays: a real border would shrink the video and fire ResizeObservers on every toggle.
if (/participant-tile(?:\.[\w-]+)*\.is-(speaking|poor-connection)\s*\{[^}]*\bborder:\s*[1-9]/.test(styleSource) ||
    !/\.participant-tile\.is-speaking::after,\s*\.participant-tile\.is-poor-connection::after \{[^}]*inset: 0;[^}]*border: 2px solid var\(--lm-accent\);[^}]*pointer-events: none;/.test(styleSource)) {
  throw new Error("speaking and poor-connection frames must be non-layout overlays");
}
if (!/\.participant-tile\.is-speaking\.is-poor-connection::after \{\s*border-color: var\(--lm-accent\);/.test(styleSource)) {
  throw new Error("a poor connection must not hide the speaking frame");
}
if (!styleSource.includes("#meeting-layout-host .participant-tile.has-raised-hand > .participant-reaction { inset-inline-start: 64px; }") ||
    !styleSource.includes("#meeting-layout-host > #self-float-layer > .participant-tile.has-raised-hand:not(.is-stage-focused) > .participant-reaction { inset-inline-start: 38px; }") ||
    !/self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \.participant-hand-indicator \{\s*inset-block-start: 8px;\s*inset-inline-start: 8px;/.test(styleSource)) {
  throw new Error("a reaction badge must sit beside a raised hand, not over it");
}
const coarseTileStyles = styleSource.match(/@media \(hover: none\), \(pointer: coarse\) \{\n  \.participant-menu-trigger \{ opacity: \.88; \}[\s\S]*?\n\}/)?.[0] || "";
if (!/\.participant-menu-trigger:not\(\[aria-expanded="true"\]\):not\(:focus-visible\) \{\s*background: radial-gradient\(/.test(coarseTileStyles) ||
    !/\.participant-menu-trigger \{ inset-block-start: 2px; inset-inline-end: 2px; \}/.test(coarseTileStyles) ||
    !/\.participant-quality \{ inset-block-start: 50px; inset-inline-end: 22px; \}/.test(coarseTileStyles)) {
  throw new Error("the touch tile menu must not cover the quality dot or most of a small tile");
}

// Floating self-view, at every window size.
const pinnedLayoutIndex = indexSource.indexOf('id="pinned-layout"');
const selfFloatLayerIndex = indexSource.indexOf('<ul id="self-float-layer" class="self-float-layer"');
if (pinnedLayoutIndex < 0 || selfFloatLayerIndex < pinnedLayoutIndex ||
    indexSource.indexOf('id="layout-parking"') < selfFloatLayerIndex) {
  throw new Error("the self-view float layer should sit inside the layout host, after the pinned layout");
}
if (appSource.includes("selfFloatQuery") || appSource.includes("compactViewport") ||
    !appSource.includes("updateSelfViewFloat(remoteEntries.length > 0)") ||
    !appSource.includes("String(visibleCount - (selfFloats ? 1 : 0))") ||
    !appSource.includes("append(selfFloatLayer, floatingSelf);") ||
    !appSource.includes('active && !focused && !floatingSelf') ||
    appSource.split("selfFloatLayer?.replaceChildren();").length !== 3) {
  throw new Error("the floating self-view should be decided with the roster at every window size, kept out of the tile counts, and cleared on reset and leave");
}
const selfFloatSource = appSource.slice(
  appSource.indexOf("function updateSelfViewFloat("),
  appSource.indexOf("\n// On phones the primary group holds only mic and camera")
);
if (!selfFloatSource.startsWith("function updateSelfViewFloat(") || selfFloatSource.length > 2500) {
  throw new Error("updateSelfViewFloat should sit just before the phone toolbar grouping code");
}
const selfFloatClasses = new Set();
const selfFloatAttributes = new Set();
const selfFloatMicrotasks = [];
const selfFloatSandbox = {
  participantElements: new Map([["local", {
    item: {
      classList: { toggle(name, on) { if (on) selfFloatClasses.add(name); else selfFloatClasses.delete(name); } },
      setAttribute(name) { selfFloatAttributes.add(name); },
      removeAttribute(name) { selfFloatAttributes.delete(name); }
    }
  }]]),
  localParticipantID: "local",
  stageFocusParticipantID: undefined,
  selfFloatLayer: {},
  selfViewVisible: true,
  pinnedParticipantIDs: [],
  selfViewFloats: false,
  selfFloatRenderPending: false,
  meetingLayoutHost: { dataset: {} },
  shouldFloatSelfView,
  selfViewAsTile: false,
  queueMicrotask(task) { selfFloatMicrotasks.push(task); },
  renders: 0,
  renderMeetingLayout() {
    selfFloatSandbox.renders += 1;
    selfFloatSandbox.selfFloatRenderPending = false;
  }
};
require("node:vm").runInNewContext(`${selfFloatSource}\nthis.updateSelfViewFloat = updateSelfViewFloat;`, selfFloatSandbox);
if (selfFloatSandbox.updateSelfViewFloat(true) !== true || !selfFloatClasses.has("is-floating-self") ||
    !selfFloatAttributes.has("aria-keyshortcuts") ||
    selfFloatSandbox.meetingLayoutHost.dataset.selfFloat !== "true" || selfFloatMicrotasks.length !== 1) {
  throw new Error("a remote on the stage should float the self tile and queue one layout render");
}
selfFloatMicrotasks.shift()();
if (selfFloatSandbox.renders !== 1 || selfFloatSandbox.updateSelfViewFloat(true) !== true || selfFloatMicrotasks.length !== 0) {
  throw new Error("an unchanged floating state must not queue another layout render");
}
if (selfFloatSandbox.updateSelfViewFloat(false) !== false || selfFloatClasses.has("is-floating-self") ||
    selfFloatAttributes.has("aria-keyshortcuts") ||
    selfFloatSandbox.meetingLayoutHost.dataset.selfFloat !== "false" || selfFloatMicrotasks.length !== 1) {
  throw new Error("the last remote leaving should return the self tile to the layout");
}
// A render that already followed the change makes the queued one a no-op.
selfFloatSandbox.renderMeetingLayout();
selfFloatMicrotasks.shift()();
if (selfFloatSandbox.renders !== 2) {
  throw new Error("the queued layout render should be skipped once a render has run");
}
selfFloatSandbox.selfViewAsTile = true;
if (selfFloatSandbox.updateSelfViewFloat(true) !== false || selfFloatClasses.has("is-floating-self")) {
  throw new Error("Show as a tile should keep the self tile out of the float");
}
selfFloatSandbox.selfViewAsTile = false;
selfFloatSandbox.participantElements.clear();
if (selfFloatSandbox.updateSelfViewFloat(true) !== false) {
  throw new Error("without a local tile nothing floats");
}
const selfFloatSelectors = styleSource.match(/[^\n{},]*#self-float-layer > \.participant-tile[^\n{,]*/g) || [];
if (selfFloatSelectors.length < 20 ||
    selfFloatSelectors.some((selector) => !selector.includes(":not(.is-stage-focused)"))) {
  throw new Error("every floating self-view rule must leave an expanded self tile to the stage-focus rules");
}
if (!/#meeting-layout-host > #self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \{[^}]*position: absolute;[^}]*z-index: 5;/.test(styleSource) ||
    !styleSource.includes(".self-float-layer { display: contents; list-style: none; }") ||
    !/#self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \{[^}]*--self-float-base: 84px;\s*--self-float-ratio: 1\.5;\s*--self-float-scale: 1\.4;\s*--self-float-short: calc\(var\(--self-float-base\) \* var\(--self-float-scale\)\);\s*--self-float-long: calc\(var\(--self-float-short\) \* var\(--self-float-ratio\)\);/.test(styleSource) ||
    !styleSource.includes('#meeting-layout-host > #self-float-layer > .participant-tile[data-self-size="small"]:not(.is-stage-focused) { --self-float-scale: 1; }') ||
    !styleSource.includes('#meeting-layout-host > #self-float-layer > .participant-tile[data-self-size="large"]:not(.is-stage-focused) { --self-float-scale: 1.8; }') ||
    !/@media \(min-width: 721px\) and \(min-height: 521px\) \{\s*#meeting-layout-host > #self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \{\s*--self-float-base: clamp\(96px, min\(11cqw, \.27 \* var\(--self-float-cell, 100cqw\), \(100vh - 160px\) \* \.26\), 140px\);\s*--self-float-ratio: calc\(16 \/ 9\);\s*--self-float-inset: 16px;/.test(styleSource) ||
    // Place: two fractions, turned into offsets inside the margin and the reserved bands. The margin and the bands
    // must stay plain pixel lengths, because app.js selfViewMargins reads them with parseFloat.
    !styleSource.includes("left: calc(var(--self-float-inset) + max(0px, 100% - var(--self-float-width) - 2 * var(--self-float-inset)) * var(--self-float-x, 1));") ||
    !styleSource.includes("top: calc(var(--self-float-inset) + var(--self-float-reserve-top) + max(0px, 100% - var(--self-float-height) - 2 * var(--self-float-inset) - var(--self-float-reserve-top) - var(--self-float-reserve-bottom)) * var(--self-float-y, 1));") ||
    (styleSource.match(/--self-float-(?:inset|reserve-top|reserve-bottom): [^;]*;/g) || []).some((declaration) => !/: \d+px;$/.test(declaration)) ||
    (styleSource.match(/--self-float-(?:inset|reserve-top|reserve-bottom): [^;]*;/g) || []).length < 6 ||
    !styleSource.includes(".meeting-layout-host { container-type: inline-size;") ||
    !/@media \(min-width: 721px\) and \(min-height: 521px\) and \(hover: hover\) and \(pointer: fine\) \{\s*#meeting-layout-host > #self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \{\s*--self-float-width: var\(--self-float-long\);\s*--self-float-height: var\(--self-float-short\);/.test(styleSource) ||
    !/\.participant-reaction-bubble \{\s*inset-inline-start: calc\(50% \+ var\(--reaction-bubble-offset-x, 0px\)\);/.test(styleSource) ||
    !/#meeting-layout-host\[data-stage-focus="true"\] > #self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \{\s*--self-float-reserve-top: 50px;/.test(styleSource) ||
    styleSource.includes("data-pip-position") ||
    !styleSource.includes('.meeting-layout-host[data-self-float="true"][data-layout-mode="pinned"] > .pinned-layout[data-unpinned-count="0"] > .layout-filmstrip {\n  display: none;') ||
    !styleSource.includes('.meeting-layout-host[data-self-float="true"][data-layout-mode="grid"] > .participant-grid[data-count="1"][data-columns="1"] > .participant-tile {\n  width: 100% !important;\n  height: 100% !important;')) {
  throw new Error("the floating self-view should sit over the stage and leave the whole stage to the other tiles");
}
// Dragging the floating self-view: the pointer listeners live only for the
// length of a press, and the tile must not scroll the page under a finger.
const selfDragSource = appSource.slice(
  appSource.indexOf("function onSelfDragMove("),
  appSource.indexOf('meetingLayoutHost.addEventListener("click", (event) => {\n  const trigger')
);
const selfDragWindowListeners = [
  ["pointermove", "onSelfDragMove"],
  ["pointerup", "onSelfDragRelease"],
  ["pointercancel", "onSelfDragRelease"],
  ["resize", "onSelfDragResize"]
];
const selfDragGuardReset = selfDragSource.indexOf("selfDragClickGuardUntil = 0;");
if (selfDragWindowListeners.some(([type, handler]) =>
      selfDragSource.split(`window.addEventListener("${type}", ${handler});`).length !== 2 ||
      selfDragSource.split(`window.removeEventListener("${type}", ${handler});`).length !== 2) ||
    !/selfDragClickGuardUntil = performance\.now\(\) \+ \d+;/.test(selfDragSource) ||
    !/meetingLayoutHost\.addEventListener\("click", \(event\) => \{\n  if \(event\.detail === 0\) return;\n  const afterDrag = performance\.now\(\) < selfDragClickGuardUntil;\n  selfDragClickGuardUntil = 0;\n[^]*?\n\}, true\);/.test(selfDragSource) ||
    selfDragGuardReset < 0 || selfDragGuardReset > selfDragSource.indexOf('event.target.closest(".participant-flip-camera")') ||
    !selfDragSource.includes('event.pointerType === "mouse" && !(event.buttons & 1)') ||
    /function onSelfDragMove\([^]*?\n\}\n/.exec(selfDragSource)[0].includes("event.preventDefault()") ||
    !selfDragSource.includes('selfDragSettle?.playState === "running"') ||
    !appSource.includes('if (!floats && typeof endSelfDrag === "function") endSelfDrag(false);') ||
    !selfDragSource.includes('meetingLayoutHost.addEventListener("pointerdown"') ||
    !selfDragSource.includes('event.target.closest(".participant-flip-camera")') ||
    !/selfViewPositionFromRect\(\s*from, meetingLayoutHost\.getBoundingClientRect\(\), drag\.margins, selfViewPositionOf\(item\)\)/.test(selfDragSource) ||
    !selfDragSource.includes("const travel = selfViewTravel(tile, meetingLayoutHost.getBoundingClientRect(), drag.margins);") ||
    !selfDragSource.includes("reducedMotionQuery?.matches") ||
    // The lift (scale) must not shift where the tile is dropped.
    !selfDragSource.includes("const from = { ...drag.tile, left: drag.tile.left + drag.x, top: drag.tile.top + drag.y };") ||
    !/#meeting-layout-host > #self-float-layer > \.participant-tile\.is-dragging:not\(\.is-stage-focused\) \{[^}]*scale: 1\.04;[^}]*will-change: transform;/.test(styleSource) ||
    !/#meeting-layout-host > #self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \{[^}]*touch-action: none;/.test(styleSource)) {
  throw new Error("the floating self-view should be draggable anywhere on the stage without leaving pointer listeners behind, opening the menu on release, or swallowing the next tap");
}
// The floating self-view's place, size, drag, taps, menu actions and keys: the
// real app.js code runs in one sandbox against a fake tile that is laid out
// the way the stylesheet does it, with a fake clock.
{
  const assert = require("node:assert/strict");
  const sliceApp = (from, to) => {
    const start = appSource.indexOf(from);
    const end = appSource.indexOf(to, start);
    assert.ok(start >= 0 && end > start, `app.js slice not found: ${from}`);
    return appSource.slice(start, end);
  };
  const source = [
    sliceApp("let selfTap;", "let selfFloatRenderPending"),
    sliceApp("function markLocalParticipant(", "function closeParticipantMenu("),
    sliceApp('meetingLayoutHost.addEventListener("keydown", (event) => {', "// Dragging the floating self-view."),
    sliceApp("const selfDragThreshold = 8;", 'meetingLayoutHost.addEventListener("click", (event) => {\n  const trigger'),
    sliceApp('participantMenu?.addEventListener("click", (event) => {', 'stageFocusExit?.addEventListener("click"')
  ].join("\n");
  const stage = { left: 10, top: 60, width: 1244, height: 640 };
  const margins = { inset: 16, reserveTop: 50, reserveBottom: 0 };
  const tileSize = { width: 224, height: 126 };
  const room = selfViewTravel(tileSize, stage, margins);
  const classes = new Set(["participant-tile", "is-local", "is-floating-self"]);
  const styleProps = new Map();
  const trigger = { isConnected: true, dataset: { participantId: "local" } };
  const item = {
    dataset: { participantId: "local" },
    isConnected: true,
    tabIndex: -1,
    classList: { contains: (name) => classes.has(name), add: (name) => classes.add(name), remove: (name) => classes.delete(name), toggle() {} },
    style: {
      transform: "",
      setProperty: (name, value) => styleProps.set(name, value),
      removeProperty(name) { if (name === "transform") item.style.transform = ""; else styleProps.delete(name); }
    },
    querySelector: (selector) => (selector === ".participant-menu-trigger" ? trigger : null),
    getBoundingClientRect() {
      const x = Number(styleProps.get("--self-float-x") ?? 1);
      const y = Number(styleProps.get("--self-float-y") ?? 1);
      const moved = /translate\((-?[\d.]+)px, (-?[\d.]+)px\)/.exec(item.style.transform) || [0, 0, 0];
      return { left: room.left + room.width * x + Number(moved[1]), top: room.top + room.height * y + Number(moved[2]), ...tileSize };
    }
  };
  const store = new Map();
  const timers = new Map();
  const hostListeners = {};
  const documentListeners = {};
  const windowListeners = new Map();
  let menuClick;
  const sandbox = {
    normalizeSelfViewPosition, formatSelfViewPosition, selfViewTravel, selfViewPositionFromRect, moveSelfViewPosition,
    normalizeSelfViewSize, nextSelfViewSize, stepSelfViewSize,
    Math, Number, String, Boolean,
    now: 1000,
    nextTimer: 0,
    opened: 0,
    closed: 0,
    selfViewCalls: [],
    toasts: [],
    performance: { now: () => sandbox.now },
    setTimeout(callback, delay) { sandbox.nextTimer += 1; timers.set(sandbox.nextTimer, { callback, at: sandbox.now + delay }); return sandbox.nextTimer; },
    clearTimeout(id) { timers.delete(id); },
    participantElements: new Map([["local", { item, youBadge: { hidden: true } }]]),
    participantFocusStatus: { textContent: "" },
    participantMenuOwner: undefined,
    focusedParticipantID: undefined,
    localParticipantID: "local",
    stageFocusParticipantID: undefined,
    pinnedParticipantIDs: [],
    reducedMotionQuery: { matches: true },
    readStoredValue: (key) => (store.has(key) ? store.get(key) : null),
    writeStoredValue: (key, value) => store.set(key, value),
    updateParticipantCount() {},
    updateRaisedHandsUI() {},
    // As in app.js, opening or closing a menu ends a pending tap.
    closeParticipantMenu() { sandbox.api.cancelSelfTap(); if (sandbox.participantMenuOwner) sandbox.closed += 1; sandbox.participantMenuOwner = undefined; },
    openParticipantMenu(participantID, menuTrigger) { sandbox.api.cancelSelfTap(); sandbox.opened += 1; sandbox.participantMenuOwner = { participantID, trigger: menuTrigger, item }; },
    setSelfViewVisibility(visible, notify) { sandbox.selfViewCalls.push(`${visible},${notify}`); },
    showActionToast(message, label, onAction, returnFocus) { sandbox.toasts.push({ message, label, onAction, returnFocus }); },
    getComputedStyle: (element) => ({
      getPropertyValue: (name) => (element === item ? {
        "--self-float-inset": `${margins.inset}px`,
        "--self-float-reserve-top": `${margins.reserveTop}px`,
        "--self-float-reserve-bottom": `${margins.reserveBottom}px`
      }[name] || "" : "")
    }),
    window: {
      addEventListener: (type, handler) => windowListeners.set(type, handler),
      removeEventListener: (type) => windowListeners.delete(type)
    },
    document: { addEventListener(type, handler, capture) { if (capture === true) documentListeners[type] = handler; } },
    meetingLayoutHost: {
      getBoundingClientRect: () => stage,
      addEventListener(type, handler, capture) { hostListeners[capture === true ? `${type}:capture` : type] = handler; }
    },
    participantMenu: {
      addEventListener(type, handler) { if (type === "click") menuClick = handler; },
      contains: () => sandbox.menuHasFocus
    },
    menuHasFocus: false,
    focused: [],
    selfViewRestore: { hidden: false, focus() { sandbox.focused.push("restore"); } },
    participantsButton: { focus() { sandbox.focused.push("people"); } }
  };
  require("node:vm").runInNewContext(
    `${source}\nthis.api = { markLocalParticipant, setSelfViewPosition, setSelfViewSize, selfViewMargins, cancelSelfTap, pendingTap: () => selfTap };`, sandbox);
  const { markLocalParticipant, setSelfViewPosition, setSelfViewSize, selfViewMargins } = sandbox.api;
  const place = () => `${item.dataset.selfPosition} ${styleProps.get("--self-float-x")} ${styleProps.get("--self-float-y")}`;
  const advance = (ms) => {
    sandbox.now += ms;
    for (const [id, timer] of [...timers]) {
      if (timer.at <= sandbox.now) { timers.delete(id); timer.callback(); }
    }
  };

  // Join: the stored place and size come back, and reading them writes nothing.
  store.set("meeting.selfViewPosition", "0.25,0.8");
  store.set("meeting.selfViewSize", "large");
  markLocalParticipant("local");
  assert.equal(place(), "0.25,0.8 0.25 0.8", "join should restore the stored place");
  assert.equal(item.dataset.selfSize, "large", "join should restore the stored size");
  store.clear();
  store.set("meeting.pipPosition", "top-left");
  markLocalParticipant("local");
  assert.equal(place(), "0,0 0 0", "join should still read a corner name stored by an older build");
  assert.equal(item.dataset.selfSize, "medium", "the self-view is medium until a size is chosen");
  assert.deepEqual([...store.keys()], ["meeting.pipPosition"], "restoring on join must store nothing");

  // The setters: dataset, custom properties, storage, announcement.
  setSelfViewPosition(item, { x: 0.5, y: 0.25 });
  assert.equal(place(), "0.5,0.25 0.5 0.25");
  assert.equal(store.get("meeting.selfViewPosition"), "0.5,0.25");
  setSelfViewPosition(item, "1,1", false);
  assert.equal(store.get("meeting.selfViewPosition"), "0.5,0.25", "persist=false must store no place");
  setSelfViewPosition(item, "constructor", false);
  assert.equal(place(), "1,1 1 1", "a stored place that is no place must not reach the stylesheet");
  setSelfViewSize(item, "small");
  assert.equal(item.dataset.selfSize, "small");
  assert.equal(store.get("meeting.selfViewSize"), "small");
  assert.equal(sandbox.participantFocusStatus.textContent, "Self-view size: small.");
  sandbox.participantFocusStatus.textContent = "";
  setSelfViewSize(item, "large", false);
  assert.equal(store.get("meeting.selfViewSize"), "small", "persist=false must store no size");
  assert.equal(sandbox.participantFocusStatus.textContent, "");
  assert.deepEqual({ ...selfViewMargins(item) }, margins, "the drag must read the margin and both bands from the tile's style");

  // Drag: the tile stays where it is released, inside the room, and the place is stored.
  const onTile = (selector) => (selector.includes("flip-camera") ? null : selector === ".participant-menu-trigger" ? trigger : item);
  const pointer = (type, x, y, extra = {}) => ({ type, pointerId: 7, isPrimary: true, pointerType: "touch", button: 0, buttons: 1,
    clientX: x, clientY: y, target: { closest: onTile }, ...extra });
  const drag = (dx, dy) => {
    hostListeners.pointerdown(pointer("pointerdown", 600, 400));
    windowListeners.get("pointermove")(pointer("pointermove", 600 + dx, 400 + dy));
    const during = item.style.transform;
    windowListeners.get("pointerup")(pointer("pointerup", 600 + dx, 400 + dy));
    return during;
  };
  setSelfViewPosition(item, "1,1");
  store.clear();
  assert.equal(drag(-494, -216), "translate(-494px, -216px)");
  assert.equal(place(), "0.5,0.5 0.5 0.5", "a tile released mid-stage must stay mid-stage");
  assert.equal(store.get("meeting.selfViewPosition"), "0.5,0.5", "the released place must be stored");
  assert.equal(windowListeners.size, 0, "a finished drag must leave no window listener");
  assert.equal(drag(-5000, -5000), "translate(-494px, -216px)", "a drag stops at the margin and the reserved band");
  assert.equal(place(), "0,0 0 0");
  assert.equal(drag(5000, 5000), "translate(988px, 432px)", "a drag stops at the far margin");
  assert.equal(place(), "1,1 1 1");
  assert.equal(drag(3, 2), "", "a press that barely moves is no drag");
  assert.equal(place(), "1,1 1 1");
  // The click that ends a drag is dropped and starts no tap.
  drag(-100, -100);
  advance(20);
  const click = (options = {}) => {
    const event = { detail: 1, clientX: 100, clientY: 100, prevented: false, preventDefault() { event.prevented = true; }, stopPropagation() {},
      target: { closest: onTile }, ...options };
    hostListeners["click:capture"](event);
    return event;
  };
  assert.equal(click().prevented, true, "the click that ends a drag must be dropped");
  assert.equal(sandbox.api.pendingTap(), undefined, "the click that ends a drag must not start a tap");
  advance(1000);
  assert.equal(sandbox.opened, 0);

  // Taps. A press comes before each click, as on a real device.
  const tap = (options = {}) => {
    const x = options.clientX ?? 100;
    const y = options.clientY ?? 100;
    documentListeners.pointerdown(pointer("pointerdown", x, y));
    hostListeners.pointerdown(pointer("pointerdown", x, y));
    windowListeners.get("pointerup")?.(pointer("pointerup", x, y));
    return click(options);
  };
  setSelfViewSize(item, "small");
  store.clear();
  assert.equal(tap().prevented, true);
  assert.equal(sandbox.opened, 0, "a tap on the floating self-view must not open its menu at once");
  advance(279);
  assert.equal(sandbox.opened, 0, "the menu must wait out the whole double-tap window");
  advance(1);
  assert.equal(sandbox.opened, 1, "a single tap should open the menu after the double-tap window");
  assert.equal(item.dataset.selfSize, "small");
  // Under its own open menu a tap only dismisses the menu; a second tap then steps the size.
  tap();
  advance(1000);
  assert.deepEqual([sandbox.opened, sandbox.closed, timers.size], [1, 1, 0], "a tap on the tile under its own open menu should close it and reopen nothing");
  sandbox.openParticipantMenu("local", trigger);
  tap();
  advance(150);
  tap();
  advance(1000);
  assert.deepEqual([item.dataset.selfSize, sandbox.opened, sandbox.participantMenuOwner], ["medium", 2, undefined],
    "a double tap with the tile's menu open should close it, step the size and reopen nothing");
  // A double tap steps the size, stores it, and opens nothing; quick extra taps keep stepping.
  tap();
  advance(150);
  tap();
  assert.equal(item.dataset.selfSize, "large");
  assert.equal(store.get("meeting.selfViewSize"), "large", "a double tap must store the size it chose");
  advance(150);
  tap();
  assert.equal(item.dataset.selfSize, "small", "a third quick tap steps the size again");
  advance(1000);
  assert.equal(sandbox.opened, 2, "taps that stepped the size must open no menu");
  // The window ends at the start of the second press: a press that begins in time may be held.
  tap();
  advance(250);
  documentListeners.pointerdown(pointer("pointerdown", 104, 98));
  hostListeners.pointerdown(pointer("pointerdown", 104, 98));
  advance(400);
  assert.equal(sandbox.opened, 2, "the menu must not open under a second press that began inside the window");
  windowListeners.get("pointerup")(pointer("pointerup", 104, 98));
  click({ clientX: 104, clientY: 98 });
  assert.equal(item.dataset.selfSize, "medium", "a second press that began in time is a double tap, however long it is held");
  advance(1000);
  // A second press that ends with no click (a long press, a cancelled touch) drops the pending tap.
  for (const release of ["pointerup", "pointercancel"]) {
    tap();
    advance(200);
    documentListeners.pointerdown(pointer("pointerdown", 100, 100));
    hostListeners.pointerdown(pointer("pointerdown", 100, 100));
    windowListeners.get(release)(pointer(release, 100, 100));
    advance(100);
    assert.equal(sandbox.api.pendingTap(), undefined, `a second press that ends in ${release} with no click must drop the pending tap`);
    advance(1000);
  }
  assert.deepEqual([item.dataset.selfSize, sandbox.opened], ["medium", 2]);
  // Two taps far apart are two taps: the second opens the menu.
  tap();
  advance(150);
  tap({ clientX: 180, clientY: 100 });
  advance(1000);
  assert.deepEqual([item.dataset.selfSize, sandbox.opened], ["medium", 3], "two taps far apart are not a double tap");
  sandbox.closeParticipantMenu();
  // A pending tap ends when the user goes on to something else.
  const elsewhere = { closest: () => null };
  for (const [label, interrupt, kept] of [
    ["a press elsewhere", () => documentListeners.pointerdown({ target: elsewhere }), false],
    ["a key", () => documentListeners.keydown({ key: "Escape" }), false],
    ["a bare modifier key", () => documentListeners.keydown({ key: "Shift" }), true],
    ["another menu opening", () => { sandbox.openParticipantMenu("remote", {}); sandbox.opened -= 1; }, false]
  ]) {
    const before = sandbox.opened;
    tap();
    advance(100);
    interrupt();
    advance(1000);
    assert.equal(sandbox.opened - before, kept ? 1 : 0, `a pending self-view tap and ${label}`);
    sandbox.closeParticipantMenu();
  }
  // Left alone: keyboard activation, another tile, the camera switch, a self tile that does not float or is expanded.
  for (const [label, options, setup] of [
    ["keyboard", { detail: 0 }],
    ["another tile", { target: { closest: () => null } }],
    ["camera switch", { target: { closest: (selector) => (selector === ".participant-tile.is-local" ? item : null) } }],
    ["not floating", {}, () => classes.delete("is-floating-self")],
    ["expanded", {}, () => { classes.add("is-floating-self"); classes.add("is-stage-focused"); }]
  ]) {
    setup?.();
    assert.equal(click(options).prevented, false, `the self-view tap handler must leave this click alone: ${label}`);
    assert.equal(timers.size, 0);
  }
  classes.delete("is-stage-focused");
  // A tap whose tile stops floating before the window ends opens nothing.
  const openedBefore = sandbox.opened;
  tap();
  classes.delete("is-floating-self");
  advance(1000);
  assert.equal(sandbox.opened, openedBefore, "a pending tap must not open the menu of a tile that stopped floating");
  classes.add("is-floating-self");

  // Menu: the size choices, and hiding with a way back.
  const choose = (dataset) => {
    sandbox.participantMenuOwner = { participantID: "local", item, trigger };
    menuClick({ target: { closest: () => ({ dataset }) } });
  };
  choose({ action: "self-size", size: "large" });
  assert.equal(item.dataset.selfSize, "large");
  assert.equal(store.get("meeting.selfViewSize"), "large", "a size picked in the menu must be stored");
  choose({ action: "self-view" });
  // No toast: the "Show self-view" button left in the tile's place is the way
  // back, and the change is said to screen readers (setSelfViewVisibility).
  assert.deepEqual(sandbox.selfViewCalls, ["false,true"], "hiding from the menu must hide the self-view and announce it");
  assert.equal(sandbox.toasts.length, 0, "hiding the self-view must not show a toast");
  assert.deepEqual(sandbox.focused, [], "a pointer hide (focus not in the menu) moves no focus");
  // Keyboard: hiding closes the menu early, so focus goes to the button left
  // in the tile's place, or to People when the camera is off and there is none.
  sandbox.menuHasFocus = true;
  choose({ action: "self-view" });
  sandbox.selfViewRestore.hidden = true;
  choose({ action: "self-view" });
  assert.deepEqual(sandbox.focused, ["restore", "people"], "keyboard focus must land on Show self-view, else People");
  sandbox.menuHasFocus = false;
  sandbox.selfViewRestore.hidden = false;
  sandbox.selfViewCalls.length = 0;
  classes.delete("is-floating-self");
  choose({ action: "self-size", size: "small" });
  assert.equal(item.dataset.selfSize, "large", "the size action must do nothing to a tile that does not float");
  classes.add("is-floating-self");

  // Keys: arrows nudge the place, plus and minus step the size, browser shortcuts are left alone.
  const key = (name, modifiers = {}) => {
    const event = { key: name, prevented: false, preventDefault() { event.prevented = true; },
      target: { closest: (selector) => (selector === ".participant-tile" ? item : null) }, ...modifiers };
    hostListeners.keydown(event);
    return event.prevented;
  };
  setSelfViewPosition(item, "1,1");
  assert.equal(key("ArrowLeft"), true);
  assert.equal(place(), "0.9,1 0.9 1");
  assert.equal(store.get("meeting.selfViewPosition"), "0.9,1");
  assert.equal(key("-"), true);
  assert.equal(store.get("meeting.selfViewSize"), "medium", "a size stepped with a key must be stored");
  assert.equal(key("+", { shiftKey: true }), true);
  assert.equal(key("+"), true);
  assert.equal(item.dataset.selfSize, "large", "plus stops at the largest size");
  assert.deepEqual([key("ArrowLeft", { altKey: true }), key("+", { ctrlKey: true }), key("-", { metaKey: true }), key("ArrowUp", { shiftKey: true }), key("a")],
    [false, false, false, false, false], "browser and system shortcuts and other keys are not the tile's");
  assert.deepEqual([place(), item.dataset.selfSize], ["0.9,1 0.9 1", "large"]);
  classes.delete("is-floating-self");
  assert.deepEqual([key("ArrowLeft"), key("-")], [false, false], "the keys must do nothing to a tile that does not float");
}
if (!/function closeParticipantMenu\(restoreFocus = true\) \{\n  cancelSelfTap\(\);/.test(appSource) ||
    !/!participantMenuHideTile \|\| !participantMenuSelfView\) return;\n  cancelSelfTap\(\);/.test(appSource) ||
    !appSource.includes('if (!floats && typeof cancelSelfTap === "function") cancelSelfTap();') ||
    !/drag\.active = true;\n    cancelSelfTap\(\);/.test(appSource)) {
  throw new Error("a pending tap must end when a tile menu opens or closes, with the float, and with the start of a drag");
}
// The self-view's menu: its own look and wording, two actions, then the three
// sizes as the last thing in it. No corner step, and no offer to expand.
const selfMenuSource = indexSource.slice(indexSource.indexOf('<div id="participant-menu"'), indexSource.indexOf('<div id="reaction-overlay"'));
const sizeRow = selfMenuSource.match(/<div id="participant-menu-sizes"[^>]*role="group"[^>]*hidden>[^]*<\/div>\s*<\/div>\s*<\/div>\s*$/)?.[0] || "";
if ((sizeRow.match(/role="menuitemradio"[^>]*data-action="self-size" data-size="(small|medium|large)" hidden>/g) || []).length !== 3 ||
    !sizeRow.includes('<div class="participant-menu__size-track">') ||
    selfMenuSource.indexOf('data-action="self-view"') > selfMenuSource.indexOf('id="participant-menu-sizes"') ||
    indexSource.includes("move-self-view") || appSource.includes("move-self-view") || appSource.includes("nextSelfViewCorner") ||
    appSource.includes("Expand self-view")) {
  throw new Error("the self-view's menu should end with its three sizes and offer neither a corner step nor expanding");
}
// The tile menu holds exactly these items, in this order, and nothing else.
{
  const menuActions = [...selfMenuSource.matchAll(/<(?:button|a|div|li|span)\b[^>]*\brole="menuitem(?:radio|checkbox)?"[^>]*>/g)]
    .map((tag) => tag[0].match(/data-action="([^"]*)"/)?.[1] || "");
  if (menuActions.join(",") !== "pin,stage-focus,hide-tile,self-tile,self-view,self-size,self-size,self-size" ||
      (selfMenuSource.match(/<button\b/g) || []).length !== 8) {
    throw new Error(`the tile menu should hold pin, expand, hide tile, show as a tile, hide self-view and three sizes, in that order: ${menuActions.join(",")}`);
  }
}
if (!/  if \(isSelf\) \{\n    participantMenuPin\.textContent = pinnedParticipantIDs\.includes\(participantID\)\n      \? "Unpin from stage" : "Pin to stage";\n  \} else \{\n    participantMenuPin\.textContent = pinnedParticipantIDs\.includes\(participantID\)\n      \? "Unpin participant" : "Pin participant";\n  \}/.test(appSource) ||
    !/participantMenuStageFocus\.textContent = stageFocusParticipantID === participantID\n    \? "Exit expanded view" : "Expand tile";/.test(appSource) ||
    !appSource.includes('participantMenuHideTile.textContent = hiddenParticipantIDs.has(participantID) ? "Show tile" : "Hide tile";')) {
  throw new Error("a remote tile's menu keeps its wording (Pin participant, Expand tile, Hide tile) and the self-view's says Pin to stage");
}
if (!appSource.includes('participantMenu.dataset.variant = isSelf ? "self-view" : "participant";') ||
    !appSource.includes("participantMenuStageFocus.hidden = isSelf;") ||
    !/\(participantID === localParticipantID && !meetingViewState\.showSelfView\)\) return;\n  \/\/[^\n]*\n  if \(participantID === localParticipantID\) return;\n  stageFocusParticipantID = participantID;/.test(appSource) ||
    !appSource.includes('participantMenu.dataset.selfShape = element.item.clientHeight > element.item.clientWidth ? "portrait" : "landscape";') ||
    !appSource.includes('if (meetingLayoutHost) setStylePropertyIfChanged(meetingLayoutHost, "--self-float-cell", `${Math.floor(layout.tileWidth)}px`);') ||
    appSource.split('meetingLayoutHost?.style.removeProperty("--self-float-cell");').length !== 3 ||
    !appSource.includes('"Unpin from stage" : "Pin to stage"') ||
    !appSource.includes('button.setAttribute("aria-checked", String(button.dataset.size === element.item.dataset.selfSize));') ||
    appSource.split("participantMenu.querySelectorAll(participantMenuItemSelector)").length !== 3 ||
    appSource.includes("participantMenu.querySelectorAll('[role=\"menuitem\"]')") ||
    !appSource.includes('participantMenu.dataset.placement = "beside";') ||
    !appSource.includes("items.map((_, index) => items[(currentIndex + 1 + index) % items.length])") ||
    !appSource.includes("participantMenuSizeGroup?.contains(document.activeElement)")) {
  throw new Error("the self-view's menu should name the self-view, mark the chosen size, and open beside the tile when there is no room above or below");
}
if (!/\.participant-menu > button::before \{\s*content: "";[^}]*-webkit-mask: var\(--menu-icon\)[^}]*\bmask: var\(--menu-icon\)/.test(styleSource) ||
    ['pin"]', 'pin"][data-state="on"]', 'stage-focus"]', 'stage-focus"][data-state="on"]', 'hide-tile"][data-state="on"]']
      .some((item) => !styleSource.includes(`.participant-menu > [data-action="${item} { --menu-icon: url(`)) ||
    !styleSource.includes('.participant-menu > [data-action="hide-tile"],\n.participant-menu > [data-action="self-view"] { --menu-icon: url(') ||
    !appSource.includes('participantMenuStageFocus.dataset.state = stageFocusParticipantID === participantID ? "on" : "off";') ||
    !appSource.includes('participantMenuPin.dataset.state = pinnedParticipantIDs.includes(participantID) ? "on" : "off";') ||
    !appSource.includes('participantMenuHideTile.dataset.state = hiddenParticipantIDs.has(participantID) ? "on" : "off";') ||
    !/self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \.participant-flip-camera \{\s*z-index: 6;\s*\/\*[^*]*\*\/\s*inset-block-end: 8px;\s*inset-inline-end: 8px;/.test(styleSource) ||
    /<span[^>]*>Size<\/span>/.test(selfMenuSource) ||
    !/<div id="participant-menu-sizes"[^>]*aria-label="Self-view size"/.test(selfMenuSource) ||
    !/\.participant-menu__size-track \{[^}]*grid-template-columns: repeat\(3, minmax\(40px, 1fr\)\);/.test(styleSource) ||
    !/\.participant-menu\[data-variant="self-view"\] > button \{\s*min-height: 34px;/.test(styleSource) ||
    !/self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \.participant-meta \{\s*inset-block-end: 8px;\s*inset-inline-start: 8px;/.test(styleSource) ||
    !/\.participant-menu\[data-self-shape="portrait"\] \.participant-menu__sizes button::before \{[^}]*aspect-ratio: 2 \/ 3;/.test(styleSource) ||
    !/\.participant-menu \.participant-menu__sizes button \{[^}]*min-height: 34px;/.test(styleSource) ||
    !/\.participant-menu \.participant-menu__sizes button\[aria-checked="true"\] \{\s*color: var\(--lm-bg\);\s*background: var\(--lm-accent\);/.test(styleSource) ||
    !/\.participant-menu \.participant-menu__sizes button:focus-visible \{[^}]*outline: 2px solid/.test(styleSource) ||
    !/@media \(forced-colors: active\) \{[^@]*\.participant-menu \.participant-menu__sizes button\[aria-checked="true"\] \{[^}]*background: Highlight;/.test(styleSource) ||
    !/max-height: max\(44px, calc\(100% - 2 \* var\(--self-float-inset\) - var\(--self-float-reserve-top\) - var\(--self-float-reserve-bottom\)\)\);/.test(styleSource)) {
  throw new Error("every tile menu item should lead with an icon for its action, and the self-view's sizes should be a compact segmented control that works in forced colours");
}

// A hidden self-view leaves a one-tap restore button on the stage, where the
// tile last floated, instead of only the Settings switch.
const selfRestoreSource = /function updateSelfViewRestore\(\) \{[^]*?\n\}\n/.exec(appSource)?.[0] || "";
if (!/<div id="meeting-layout-host"[^]*?<button id="self-view-restore"[^>]*\bhidden\b[^>]*>[^]*?Show <span class="self-view-restore__word">self-view<\/span><\/span><\/button>[^]*?<\/div>/.test(indexSource) ||
    !selfRestoreSource.includes("!selfViewVisible") ||
    // Only while the camera is on (or paused by congestion control), and
    // resynced on every camera change.
    !selfRestoreSource.includes('local?.item.dataset.camera === "on"') ||
    !selfRestoreSource.includes("&& cameraActive;") ||
    !/local\.item\.dataset\.camera = cameraOn \? "on" :\n\s*\(videoSuspendedAutomatically \? "paused" : "off"\);\n\s*updateSelfViewRestore\(\);/.test(appSource) ||
    !selfRestoreSource.includes("selfViewPositionOf(local.item)") ||
    !appSource.includes('if (typeof updateSelfViewRestore === "function") updateSelfViewRestore();') ||
    !/selfViewRestore\?\.addEventListener\("click", \(\) => \{[^]*?setSelfViewVisibility\(true\);/.test(appSource) ||
    appSource.includes("Show it again in Settings > Preferences.") ||
    !styleSource.includes(".self-view-restore[hidden] { display: none; }") ||
    !/\.self-view-restore \{[^}]*min-height: 44px;/.test(styleSource) ||
    // Sized by its (translated) label: the translate takes off its own size,
    // so it lands where the tile's sum puts it without a fixed width.
    !/\.self-view-restore \{[^}]*left: calc\(var\(--self-restore-inset\)[^}]*var\(--self-float-x, 1\)\);/.test(styleSource) ||
    !/\.self-view-restore \{[^}]*transform: translate\(calc\(-100% \* var\(--self-float-x, 1\)\), calc\(-100% \* var\(--self-float-y, 1\)\)\);/.test(styleSource) ||
    !styleSource.includes(".self-view-restore__word:lang(en) { white-space: nowrap; }")) {
  throw new Error("a hidden self-view should leave a one-tap Show self-view button where the tile last floated");
}
console.log("Meeting layout tests passed");
