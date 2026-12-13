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
 * On a phone-size viewport the self tile leaves the grid or filmstrip and
 * floats as a small corner tile, so the remote tiles get the whole stage.
 * Alone in the room it stays a full tile, and so does a self tile the user
 * pinned.
 * @param {{compactViewport?: boolean, showSelfView?: boolean, hasVisibleRemote?: boolean, localParticipantId?: string, pinnedParticipantIds?: string[]}} state
 */
function shouldFloatSelfView({
  compactViewport = false,
  showSelfView = true,
  hasVisibleRemote = false,
  localParticipantId,
  pinnedParticipantIds = []
} = {}) {
  if (!compactViewport || !showSelfView || !hasVisibleRemote || !localParticipantId) return false;
  return !(Array.isArray(pinnedParticipantIds) && pinnedParticipantIds.includes(localParticipantId));
}

/**
 * The corner after the given one, clockwise from bottom right. A touch screen
 * has no arrow keys, so the tile's menu steps the floating self-view around.
 * @param {string} [position]
 */
function nextSelfViewCorner(position) {
  const corners = ["bottom-right", "bottom-left", "top-left", "top-right"];
  return corners[(corners.indexOf(position) + 1) % corners.length];
}

/**
 * The corner a dragged self-view settles in: the one nearest the tile's
 * centre, given in stage coordinates.
 * @param {{x?: number, y?: number, width?: number, height?: number}} point
 */
function nearestSelfViewCorner({ x, y, width, height } = {}) {
  return `${y < height / 2 ? "top" : "bottom"}-${x < width / 2 ? "left" : "right"}`;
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
    nextSelfViewCorner,
    nearestSelfViewCorner,
    parseDebugMode,
    createPoorConnectionFixture,
    chooseDebugParticipants,
    chooseActiveSpeaker,
    chooseFilmstripLayout
  };
}
