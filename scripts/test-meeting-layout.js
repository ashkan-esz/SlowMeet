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
  nextSelfViewCorner,
  nearestSelfViewCorner,
  parseDebugMode,
  createPoorConnectionFixture,
  chooseDebugParticipants,
  chooseActiveSpeaker,
  chooseFilmstripLayout
} = require("../web/js/meeting-layout.js");
const { chooseParticipantLayout } = require("../web/js/adaptation-policy.js");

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
  compactViewport: true,
  showSelfView: true,
  hasVisibleRemote: true,
  localParticipantId: "local",
  pinnedParticipantIds: ["remote"]
};
if (!shouldFloatSelfView(floatingSelfState)) {
  throw new Error("the self tile should float on a phone-size viewport once a remote tile is visible");
}
if (shouldFloatSelfView() ||
    shouldFloatSelfView({ ...floatingSelfState, compactViewport: false }) ||
    shouldFloatSelfView({ ...floatingSelfState, hasVisibleRemote: false }) ||
    shouldFloatSelfView({ ...floatingSelfState, showSelfView: false }) ||
    shouldFloatSelfView({ ...floatingSelfState, localParticipantId: undefined })) {
  throw new Error("the self tile should stay a full tile on a desktop, alone, hidden, or before the local participant is known");
}
if (shouldFloatSelfView({ ...floatingSelfState, pinnedParticipantIds: ["remote", "local"] })) {
  throw new Error("a self tile the user pinned should stay a full tile");
}
const selfViewCorners = ["bottom-right"];
while (selfViewCorners.length < 5) selfViewCorners.push(nextSelfViewCorner(selfViewCorners.at(-1)));
if (selfViewCorners.join(",") !== "bottom-right,bottom-left,top-left,top-right,bottom-right" ||
    nextSelfViewCorner(undefined) !== "bottom-right" || nextSelfViewCorner("nowhere") !== "bottom-right") {
  throw new Error("moving the self-view should step through all four corners and start from bottom right");
}
const dragStage = { width: 360, height: 700 };
if (nearestSelfViewCorner({ ...dragStage, x: 60, y: 80 }) !== "top-left" ||
    nearestSelfViewCorner({ ...dragStage, x: 300, y: 80 }) !== "top-right" ||
    nearestSelfViewCorner({ ...dragStage, x: 60, y: 620 }) !== "bottom-left" ||
    nearestSelfViewCorner({ ...dragStage, x: 300, y: 620 }) !== "bottom-right" ||
    nearestSelfViewCorner({ ...dragStage, x: 180, y: 350 }) !== "bottom-right" ||
    nearestSelfViewCorner() !== "bottom-right") {
  throw new Error("a dragged self-view should settle in the corner nearest its centre, bottom right when in doubt");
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
  'maxColumns: 0'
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
    !styleSource.includes("#meeting-layout-host > #self-float-layer > .participant-tile.has-raised-hand:not(.is-stage-focused) > .participant-reaction { inset-inline-start: 34px; }")) {
  throw new Error("a reaction badge must sit beside a raised hand, not over it");
}
const coarseTileStyles = styleSource.match(/@media \(hover: none\), \(pointer: coarse\) \{\n  \.participant-menu-trigger \{ opacity: \.88; \}[\s\S]*?\n\}/)?.[0] || "";
if (!/\.participant-menu-trigger:not\(\[aria-expanded="true"\]\):not\(:focus-visible\) \{\s*background: radial-gradient\(/.test(coarseTileStyles) ||
    !/\.participant-menu-trigger \{ inset-block-start: 4px; inset-inline-end: 4px; \}/.test(coarseTileStyles) ||
    !/\.participant-quality \{ inset-block-start: 50px; inset-inline-end: 22px; \}/.test(coarseTileStyles)) {
  throw new Error("the touch tile menu must not cover the quality dot or most of a small tile");
}

// Phone-size floating self-view.
const pinnedLayoutIndex = indexSource.indexOf('id="pinned-layout"');
const selfFloatLayerIndex = indexSource.indexOf('<ul id="self-float-layer" class="self-float-layer"');
if (pinnedLayoutIndex < 0 || selfFloatLayerIndex < pinnedLayoutIndex ||
    indexSource.indexOf('id="layout-parking"') < selfFloatLayerIndex) {
  throw new Error("the self-view float layer should sit inside the layout host, after the pinned layout");
}
if (!appSource.includes('window.matchMedia("(max-width: 720px), (max-height: 520px) and (orientation: landscape)")') ||
    !appSource.includes("updateSelfViewFloat(remoteEntries.length > 0)") ||
    !appSource.includes("String(visibleCount - (selfFloats ? 1 : 0))") ||
    !appSource.includes("append(selfFloatLayer, floatingSelf);") ||
    !appSource.includes('active && !focused && !floatingSelf') ||
    appSource.split("selfFloatLayer?.replaceChildren();").length !== 3) {
  throw new Error("the floating self-view should be decided with the roster, kept out of the tile counts, and cleared on reset and leave");
}
const selfFloatSource = appSource.slice(
  appSource.indexOf("function updateSelfViewFloat("),
  appSource.indexOf("\nselfFloatQuery?.addEventListener")
);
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
  selfFloatQuery: { matches: true },
  selfViewVisible: true,
  pinnedParticipantIDs: [],
  selfViewFloats: false,
  selfFloatRenderPending: false,
  meetingLayoutHost: { dataset: {} },
  shouldFloatSelfView,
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
  throw new Error("a phone-size viewport with a remote should float the self tile and queue one layout render");
}
selfFloatMicrotasks.shift()();
if (selfFloatSandbox.renders !== 1 || selfFloatSandbox.updateSelfViewFloat(true) !== true || selfFloatMicrotasks.length !== 0) {
  throw new Error("an unchanged floating state must not queue another layout render");
}
selfFloatSandbox.selfFloatQuery.matches = false;
if (selfFloatSandbox.updateSelfViewFloat(true) !== false || selfFloatClasses.has("is-floating-self") ||
    selfFloatAttributes.has("aria-keyshortcuts") ||
    selfFloatSandbox.meetingLayoutHost.dataset.selfFloat !== "false" || selfFloatMicrotasks.length !== 1) {
  throw new Error("leaving the phone-size viewport should return the self tile to the layout");
}
// A render that already followed the change makes the queued one a no-op.
selfFloatSandbox.renderMeetingLayout();
selfFloatMicrotasks.shift()();
if (selfFloatSandbox.renders !== 2) {
  throw new Error("the queued layout render should be skipped once a render has run");
}
selfFloatSandbox.selfFloatQuery.matches = true;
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
    !/meetingLayoutHost\.addEventListener\("click", \(event\) => \{\n  if \(event\.detail === 0 \|\| performance\.now\(\) >= selfDragClickGuardUntil\) return;\n[^]*?event\.stopPropagation\(\);\n\}, true\);/.test(selfDragSource) ||
    selfDragGuardReset < 0 || selfDragGuardReset > selfDragSource.indexOf('event.target.closest(".participant-flip-camera")') ||
    !selfDragSource.includes('event.pointerType === "mouse" && !(event.buttons & 1)') ||
    /function onSelfDragMove\([^]*?\n\}\n/.exec(selfDragSource)[0].includes("event.preventDefault()") ||
    !selfDragSource.includes('selfDragSettle?.playState === "running"') ||
    !appSource.includes('if (!floats && typeof endSelfDrag === "function") endSelfDrag(false);') ||
    !selfDragSource.includes('meetingLayoutHost.addEventListener("pointerdown"') ||
    !selfDragSource.includes('event.target.closest(".participant-flip-camera")') ||
    !selfDragSource.includes("nearestSelfViewCorner({") ||
    !selfDragSource.includes("reducedMotionQuery?.matches") ||
    !/#meeting-layout-host > #self-float-layer > \.participant-tile:not\(\.is-stage-focused\) \{[^}]*touch-action: none;/.test(styleSource)) {
  throw new Error("the floating self-view should be draggable to a corner without leaving pointer listeners behind, opening the menu on release, or swallowing the next tap");
}
console.log("Meeting layout tests passed");
