/** @typedef {'grid'|'pinned'} MeetingLayoutMode */
/** @typedef {'none'|'settings'|'chat'|'people'} MeetingPanel */
/** @typedef {'audio'|'camera'|'screen'} MediaRole */

/** @param {{activeScreenShareId?: string|null, pinnedParticipantIds?: string[], pinnedParticipantId?: string|null}} state */
function deriveMeetingLayoutMode(state) {
  return (state?.pinnedParticipantIds?.length || state?.pinnedParticipantId)
    ? "pinned"
    : "grid";
}

/** @param {string[]} pinnedParticipantIds @param {string} participantId @param {number} maxPins */
function pinParticipant(pinnedParticipantIds, participantId, maxPins = 2) {
  const current = Array.isArray(pinnedParticipantIds) ? pinnedParticipantIds : [];
  if (!participantId || current.includes(participantId)) return current.slice(-maxPins);
  return [...current, participantId].slice(-maxPins);
}

/** @param {string[]} pinnedParticipantIds @param {string} participantId */
function unpinParticipant(pinnedParticipantIds, participantId) {
  return (Array.isArray(pinnedParticipantIds) ? pinnedParticipantIds : [])
    .filter((id) => id !== participantId);
}

function participantPairKey(participantIds, localParticipantId) {
  const uniqueIds = [...new Set(Array.isArray(participantIds) ? participantIds.filter(Boolean) : [])];
  if (uniqueIds.length !== 2 || !uniqueIds.includes(localParticipantId)) return null;
  return JSON.stringify(uniqueIds.sort());
}

function reconcileAutomaticParticipantPin({
  pinnedParticipantIds = [],
  participantIds = [],
  localParticipantId,
  automaticParticipantId = null,
  dismissedPairKey = null,
  hiddenParticipantIds = []
} = {}) {
  const roster = [...new Set(Array.isArray(participantIds) ? participantIds.filter(Boolean) : [])];
  const hidden = new Set(Array.isArray(hiddenParticipantIds) ? hiddenParticipantIds : []);
  const pairKey = participantPairKey(roster, localParticipantId);
  let pins = Array.isArray(pinnedParticipantIds) ? pinnedParticipantIds.slice() : [];
  let automaticId = automaticParticipantId;

  if (!pairKey || !roster.includes(automaticId) || hidden.has(automaticId)) {
    if (automaticId) pins = unpinParticipant(pins, automaticId);
    automaticId = null;
  }

  const nextDismissedPairKey = dismissedPairKey === pairKey ? dismissedPairKey : null;
  if (pairKey && !nextDismissedPairKey && !automaticId && pins.length === 0) {
    const remoteId = roster.find((participantId) => participantId !== localParticipantId && !hidden.has(participantId));
    if (remoteId) {
      pins = pinParticipant(pins, remoteId, 2);
      automaticId = remoteId;
    }
  }

  return {
    pinnedParticipantIds: pins,
    automaticParticipantId: automaticId,
    dismissedPairKey: nextDismissedPairKey,
    pairKey
  };
}

function visibleParticipantIds(participantOrder, localParticipantId, showSelfView, hiddenParticipantIds = []) {
  const hidden = new Set(hiddenParticipantIds || []);
  return (participantOrder || []).filter((id) =>
    !hidden.has(id) && (showSelfView || id !== localParticipantId));
}

/**
 * With someone else on the stage the self tile leaves the grid or filmstrip
 * and floats over the stage, so the remote tiles get the whole stage.
 * Alone in the room it stays a full tile, and so does a self tile the user
 * pinned or chose to show as a tile (the self-view menu's "Show as a tile",
 * which puts it among the others without pinning it).
 * @param {{showSelfView?: boolean, hasVisibleRemote?: boolean, localParticipantId?: string, pinnedParticipantIds?: string[], selfAsTile?: boolean}} state
 */
function shouldFloatSelfView({
  showSelfView = true,
  hasVisibleRemote = false,
  localParticipantId,
  pinnedParticipantIds = [],
  selfAsTile = false
} = {}) {
  if (!showSelfView || !hasVisibleRemote || !localParticipantId || selfAsTile) return false;
  return !(Array.isArray(pinnedParticipantIds) && pinnedParticipantIds.includes(localParticipantId));
}

// The floating self-view's place is a pair of fractions of the room the tile
// has to move in: x 0 is the left edge and 1 the right, y 0 the top and 1 the
// bottom. The stylesheet turns them into an offset, so the tile keeps its
// relative place when the stage or the tile changes size.
const defaultSelfViewPosition = Object.freeze({ x: 1, y: 1 });
const legacySelfViewCorners = Object.freeze({
  "top-left": { x: 0, y: 0 },
  "top-right": { x: 1, y: 0 },
  "bottom-left": { x: 0, y: 1 },
  "bottom-right": { x: 1, y: 1 }
});

function clampSelfViewFraction(value, fallback) {
  const number = typeof value === "string" && value.trim() === "" ? NaN : Number(value);
  if (!Number.isFinite(number)) return fallback;
  return Math.round(Math.min(1, Math.max(0, number)) * 10000) / 10000;
}

/**
 * A stored or supplied position made safe: fractions clamped to 0..1, four
 * decimals (under a pixel on any screen). Accepts {x, y}, the stored "x,y" text, and the corner names an
 * earlier version stored. Anything else is the default, bottom right.
 * @param {{x?: number, y?: number}|string|null} [value]
 */
function normalizeSelfViewPosition(value) {
  if (typeof value === "string") {
    if (Object.hasOwn(legacySelfViewCorners, value)) return { ...legacySelfViewCorners[value] };
    const parts = value.split(",");
    if (parts.length !== 2) return { ...defaultSelfViewPosition };
    return {
      x: clampSelfViewFraction(parts[0], defaultSelfViewPosition.x),
      y: clampSelfViewFraction(parts[1], defaultSelfViewPosition.y)
    };
  }
  if (!value || typeof value !== "object") return { ...defaultSelfViewPosition };
  return {
    x: clampSelfViewFraction(value.x, defaultSelfViewPosition.x),
    y: clampSelfViewFraction(value.y, defaultSelfViewPosition.y)
  };
}

/** The text a position is stored as. */
function formatSelfViewPosition(position) {
  const { x, y } = normalizeSelfViewPosition(position);
  return `${x},${y}`;
}

/**
 * The room the tile has to move in, in the coordinates of the given
 * rectangles: the stage less the margin kept around the tile, less the bands
 * kept clear at the top and bottom. The same sums as the stylesheet.
 * @param {{width: number, height: number}} tile
 * @param {{left: number, top: number, width: number, height: number}} stage
 * @param {{inset?: number, reserveTop?: number, reserveBottom?: number}} [margins]
 */
function selfViewTravel(tile, stage, { inset = 0, reserveTop = 0, reserveBottom = 0 } = {}) {
  const left = stage.left + inset;
  const top = stage.top + inset + reserveTop;
  return {
    left,
    top,
    width: Math.max(0, stage.width - tile.width - 2 * inset),
    height: Math.max(0, stage.height - tile.height - 2 * inset - reserveTop - reserveBottom)
  };
}

/**
 * The position of a tile dropped at the given rectangle. An axis with no room
 * to move in says nothing about where the tile belongs, so it keeps the
 * current position's value.
 * @param {{left: number, top: number, width: number, height: number}} tile
 * @param {{left: number, top: number, width: number, height: number}} stage
 * @param {{inset?: number, reserveTop?: number, reserveBottom?: number}} [margins]
 * @param {{x?: number, y?: number}|string} [current]
 */
function selfViewPositionFromRect(tile, stage, margins, current) {
  const travel = selfViewTravel(tile, stage, margins);
  const kept = normalizeSelfViewPosition(current);
  return normalizeSelfViewPosition({
    x: travel.width > 0 ? (tile.left - travel.left) / travel.width : kept.x,
    y: travel.height > 0 ? (tile.top - travel.top) / travel.height : kept.y
  });
}

/**
 * The position one arrow-key step away, or undefined for any other key.
 * @param {{x?: number, y?: number}|string} position
 * @param {string} key
 * @param {number} [step]
 */
function moveSelfViewPosition(position, key, step = 0.1) {
  const { x, y } = normalizeSelfViewPosition(position);
  if (key === "ArrowUp") return normalizeSelfViewPosition({ x, y: y - step });
  if (key === "ArrowDown") return normalizeSelfViewPosition({ x, y: y + step });
  if (key === "ArrowLeft") return normalizeSelfViewPosition({ x: x - step, y });
  if (key === "ArrowRight") return normalizeSelfViewPosition({ x: x + step, y });
  return undefined;
}

// Three sizes for the floating self-view; the stylesheet scales the tile.
// Medium is the size it has until the user picks another.
const selfViewSizes = Object.freeze(["small", "medium", "large"]);
const defaultSelfViewSize = "medium";

function normalizeSelfViewSize(size) {
  return selfViewSizes.includes(size) ? size : defaultSelfViewSize;
}

/**
 * The size a step away, wrapping round: a double tap goes medium, large,
 * small and back to medium.
 * @param {string} [size]
 * @param {number} [delta]
 */
function nextSelfViewSize(size, delta = 1) {
  const index = selfViewSizes.indexOf(normalizeSelfViewSize(size));
  return selfViewSizes[(index + delta + selfViewSizes.length) % selfViewSizes.length];
}

/**
 * The size a step up or down without wrapping, for the plus and minus keys.
 * @param {string} [size]
 * @param {number} delta
 */
function stepSelfViewSize(size, delta) {
  const index = selfViewSizes.indexOf(normalizeSelfViewSize(size)) + delta;
  return selfViewSizes[Math.min(selfViewSizes.length - 1, Math.max(0, index))];
}

function parseDebugMode(search = "") {
  const value = new URLSearchParams(search).get("debug");
  const mode = Number(value);
  return Number.isInteger(mode) && mode >= 1 && mode <= 10 ? mode : 0;
}

function createPoorConnectionFixture() {
  return {
    id: "debug-poor-network",
    name: "Poor connection test",
    audioEnabled: true,
    videoEnabled: true,
    debugPoorConnection: true,
    debugNetwork: { rttMs: 850, packetLoss10: 180, jitterMs: 240, videoKbps: 24, audioKbps: 24 }
  };
}

function chooseDebugParticipants(mode) {
  if (!Number.isInteger(mode) || mode < 1 || mode > 10) return [];
  const fixtures = [
    { id: "debug-normal", name: "Normal guest", audioEnabled: true, videoEnabled: true },
    createPoorConnectionFixture(),
    { id: "debug-talking", name: "Talking guest", audioEnabled: true, videoEnabled: true, debugTalking: true },
    { id: "debug-muted", name: "Muted guest", audioEnabled: false, videoEnabled: true },
    { id: "debug-camera-off", name: "Camera-off guest", audioEnabled: true, videoEnabled: false },
    { id: "debug-video-paused", name: "Paused-video guest", audioEnabled: true, videoEnabled: false, videoPaused: true },
    { id: "debug-raised-hand-1", name: "Raised hand 1", audioEnabled: true, videoEnabled: true, raisedHand: true, handOrder: 2 },
    { id: "debug-raised-hand-2", name: "Raised hand 2", audioEnabled: false, videoEnabled: true, raisedHand: true, handOrder: 3 },
    { id: "debug-mixed", name: "Mixed state guest", audioEnabled: false, videoEnabled: false, videoPaused: true, raisedHand: true, handOrder: 4, debugTalking: false }
  ];
  return fixtures.slice(0, mode - 1);
}

function chooseActiveSpeaker(levels, mutedIds = new Set()) {
  if (!(levels instanceof Map)) return null;
  let bestId;
  let bestLevel;
  let found = false;
  for (const [id, level] of levels) {
    if (mutedIds.has(id) || !Number.isFinite(level)) continue;
    if (!found || level > bestLevel || (level === bestLevel && String(id).localeCompare(String(bestId)) < 0)) {
      bestId = id;
      bestLevel = level;
      found = true;
    }
  }
  return (found ? bestId : undefined) || null;
}

/**
 * @param {{width: number, height: number, count: number, orientation?: 'vertical'|'horizontal', gap?: number, minTileWidth?: number, minTileHeight?: number, aspectRatio?: number}} options
 */
function chooseFilmstripLayout({
  width,
  height,
  count,
  orientation = "vertical",
  gap = 12,
  minTileWidth = 160,
  minTileHeight = 90,
  aspectRatio = 16 / 9
}) {
  const participantCount = Math.max(0, Math.floor(Number(count) || 0));
  const stripWidth = Math.max(0, Number(width) || 0);
  const stripHeight = Math.max(0, Number(height) || 0);
  if (participantCount === 0 || stripWidth === 0 || stripHeight === 0) {
    return { columns: 0, rows: 0, tileWidth: 0, tileHeight: 0, overflow: false };
  }

  if (orientation === "horizontal") {
    const tileWidth = Math.min(Math.floor(stripWidth), minTileWidth);
    const tileHeight = Math.min(minTileHeight, Math.floor(tileWidth / aspectRatio));
    return {
      columns: participantCount,
      rows: 1,
      tileWidth,
      tileHeight,
      overflow: tileWidth * participantCount + gap * (participantCount - 1) > stripWidth
    };
  }

  const availableHeight = (stripHeight - gap * (participantCount - 1)) / participantCount;
  const tileHeight = Math.max(minTileHeight, Math.floor(availableHeight));
  return {
    columns: 1,
    rows: participantCount,
    tileWidth: Math.floor(stripWidth),
    tileHeight,
    overflow: tileHeight * participantCount + gap * (participantCount - 1) > stripHeight
  };
}

if (typeof module !== "undefined") {
  module.exports = {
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
  };
}
