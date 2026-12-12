// Relay rotation for TURN/TCP and TURN/TLS paths.
//
// Some access networks degrade a long-lived real-time TCP flow roughly 20 s
// after it starts: uplink packets on that one connection begin to drop, TCP
// head-of-line blocking turns the loss into multi-second media stalls, and a
// brand-new connection is clean again for the same window. A periodic ICE
// restart makes the browser allocate fresh TURN connections and move media
// onto them before the window closes; Chrome keeps the old pair live until
// the new one is selected, so the switch does not interrupt media.
//
// A rotation whose fresh connection cannot be set up changes nothing: the
// server keeps answering on the previous pair, so the call stays where it was.
// That is noticed here (the selected relay candidate is still the one from
// before the rotation) and the rotation is tried again sooner, on every TURN
// URL of the method instead of only the one in use.
//
// This module only decides *when* to rotate; app.js sends the ice_restart.
(function exposeRelayRotation(root) {
  const rotatingRelayProtocols = new Set(["tcp", "tls"]);
  // A rotation whose offer never settles must not block later rotations.
  const pendingTimeoutMs = 10000;
  // After a refused rotation (e.g. the server's restart rate limit), retry
  // this long later instead of waiting for a whole interval.
  const failureRetryMs = 5000;
  // Chrome briefly reports the selected pair as "in-progress" while a
  // connectivity check is outstanding, and the stats can momentarily lack a
  // selected pair; only a path that stays off the TCP/TLS relay this long
  // restarts the rotation clock.
  const offRelayGraceMs = 3000;
  // A rotation moves the call onto its fresh relay candidate about a second
  // after it settles (several round trips: TCP, TLS, TURN allocation, ICE
  // checks). One still on the candidate from before it this long afterwards
  // did not land. Shorter than the smallest rotation interval (10 s).
  const landingTimeoutMs = 6000;

  // One scratch object shared by every selectedRelayInfo() call. It is
  // overwritten on the next call, so copy the fields out before calling again.
  const relayInfoScratch = {protocol: null, url: null, candidateId: null};

  // One pass over the report. The selected pair is the transport's
  // selectedCandidatePairId resolved in any check state; failing that, the
  // first candidate-pair that is selected or nominated and succeeded.
  // Returns the shared scratch object {protocol, url, candidateId}: protocol
  // is "tcp" or "tls" for a TURN relay over TCP/TLS (else null); url is the
  // TURN server URL of the selected relay candidate (else null); candidateId
  // is that candidate's stats id, which is new for every allocation (else
  // null). The pair's check state is deliberately ignored: see offRelayGraceMs.
  function selectedRelayInfo(report, entries) {
    const info = relayInfoScratch;
    info.protocol = null;
    info.url = null;
    info.candidateId = null;
    let pair = null;
    let fallback = null;
    for (const stat of entries || report?.values?.() || []) {
      if (stat.type === "transport") {
        if (!stat.selectedCandidatePairId) continue;
        const resolved = report.get(stat.selectedCandidatePairId);
        if (resolved) {
          pair = resolved;
          break;
        }
      } else if (fallback === null && stat.type === "candidate-pair" &&
        (stat.selected === true || (stat.nominated === true && stat.state === "succeeded"))) {
        fallback = stat;
      }
    }
    pair = pair || fallback;
    if (!pair) return info;
    const local = report.get(pair.localCandidateId);
    if (!local || local.candidateType !== "relay") return info;
    const protocol = String(local.relayProtocol || "").toLowerCase();
    info.protocol = rotatingRelayProtocols.has(protocol) ? protocol : null;
    info.url = typeof local.url === "string" && local.url !== "" ? local.url : null;
    info.candidateId = typeof pair.localCandidateId === "string" && pair.localCandidateId !== ""
      ? pair.localCandidateId : null;
    return info;
  }

  // Returns "tcp"/"tls" when the report's selected pair (an RTCStatsReport or
  // Map) is a TURN relay over TCP or TLS, otherwise null.
  function rotatableRelayProtocol(report) {
    return selectedRelayInfo(report).protocol;
  }

  // The TURN server URL of the selected local relay candidate, as the browser
  // reports it, or null. A rotation only needs a fresh connection to the
  // server that already works, not one to every configured server.
  function selectedRelayServerURL(report) {
    return selectedRelayInfo(report).url;
  }

  function createRelayRotation() {
    let intervalMs = 0;
    let anchorMs = null;
    let pendingSinceMs = null;
    // When the last rotation settled. While the browser switches to the fresh
    // pair the stats can briefly show no selected TCP/TLS relay; that gap must
    // not restart the clock, or every cycle would drift by the switch time.
    let settledAtMs = null;
    let offRelaySinceMs = null;
    // Landing check. candidateId is the selected relay candidate last seen;
    // sentFromId the one that carried the call when the pending rotation was
    // sent; landingFromId that same one once the rotation settled, until the
    // call is seen on another candidate. landingMissed says the wait ran out.
    let candidateId = null;
    let sentFromId = null;
    let landingFromId = null;
    let landingSinceMs = null;
    let landingMissed = false;
    // Rotations in a row that did not land. Above zero the next one gathers
    // on every TURN URL of the method (see gatherWide).
    let missedLandings = 0;

    function setIntervalSeconds(seconds) {
      intervalMs = Number.isFinite(seconds) && seconds > 0 ? Math.round(seconds * 1000) : 0;
    }

    function clearLanding() {
      sentFromId = null;
      landingFromId = null;
      landingSinceMs = null;
      landingMissed = false;
    }

    function reset() {
      anchorMs = null;
      pendingSinceMs = null;
      settledAtMs = null;
      offRelaySinceMs = null;
      candidateId = null;
      missedLandings = 0;
      clearLanding();
    }

    // Each rotation in a row that did not land doubles the wait before the
    // next try: a TURN server that takes no new connection for a while is
    // not asked every few seconds.
    function missedLandingRetryMs() {
      return failureRetryMs * 2 ** Math.min(missedLandings - 1, 8);
    }

    // Runs on every sample of a live TCP/TLS relay pair with a known
    // candidate id, while a settled rotation waits for its fresh candidate.
    function checkLanding(nowMs) {
      if (candidateId !== landingFromId) {
        // On a fresh candidate. One that arrived after the wait ran out is
        // still this rotation's, so its window counts from when it settled.
        if (landingMissed) anchorMs = landingSinceMs;
        missedLandings = 0;
        clearLanding();
        return;
      }
      if (landingMissed || nowMs - landingSinceMs < landingTimeoutMs) return;
      landingMissed = true;
      missedLandings += 1;
      // The flow is as old as it was before the rotation: try again soon,
      // and never later than the next rotation was due anyway.
      anchorMs = Math.min(anchorMs ?? nowMs, nowMs + missedLandingRetryMs() - intervalMs);
    }

    // Called once per second. relayCandidateId is the stats id of the
    // selected relay candidate (selectedRelayInfo().candidateId); without it
    // rotations are not checked for landing. Returns true when the caller
    // should send an ice_restart now (and then call rotationSent).
    function observe({rotatable, connected, busy, nowMs, relayCandidateId = null}) {
      if (!intervalMs || !connected) {
        reset();
        return false;
      }
      if (!rotatable) {
        // A brief gap or a switch in progress (pending, or settled within the
        // interval) keeps the clock; otherwise the path really left the
        // TCP/TLS relay and the next relay pair starts a fresh window.
        if (offRelaySinceMs === null) offRelaySinceMs = nowMs;
        const switching = pendingSinceMs !== null ||
          (settledAtMs !== null && nowMs - settledAtMs < intervalMs);
        if (!switching && nowMs - offRelaySinceMs >= offRelayGraceMs) {
          anchorMs = null;
          settledAtMs = null;
          candidateId = null;
          missedLandings = 0;
          clearLanding();
        }
        return false;
      }
      offRelaySinceMs = null;
      if (relayCandidateId !== null) {
        candidateId = relayCandidateId;
        if (landingFromId !== null) checkLanding(nowMs);
      }
      if (anchorMs === null) {
        anchorMs = nowMs;
        return false;
      }
      if (pendingSinceMs !== null) {
        if (nowMs - pendingSinceMs < pendingTimeoutMs) return false;
        pendingSinceMs = null;
      }
      if (busy) return false;
      return nowMs - anchorMs >= intervalMs;
    }

    function rotationSent(nowMs) {
      pendingSinceMs = nowMs;
      // A rotation sent while the one before it has not landed still has to
      // leave the same candidate.
      sentFromId = candidateId;
      landingFromId = null;
      landingSinceMs = null;
      landingMissed = false;
    }

    // The restart offer was answered: the fresh connections' window starts
    // now, and the call should leave the candidate it was on.
    function rotationSettled(nowMs) {
      if (pendingSinceMs === null) return false;
      pendingSinceMs = null;
      anchorMs = nowMs;
      settledAtMs = nowMs;
      landingFromId = sentFromId;
      landingSinceMs = nowMs;
      landingMissed = false;
      sentFromId = null;
      return true;
    }

    function rotationFailed(nowMs) {
      if (pendingSinceMs === null) return false;
      pendingSinceMs = null;
      clearLanding();
      if (intervalMs) anchorMs = nowMs - Math.max(0, intervalMs - failureRetryMs);
      return true;
    }

    function isPending() {
      return pendingSinceMs !== null;
    }

    // Makes the next observe() on a live TCP/TLS relay rotate at once, e.g.
    // when a suspended rotation must resume on a flow that is already old.
    function expedite(nowMs) {
      if (intervalMs) anchorMs = nowMs - intervalMs;
    }

    // Whether the next rotation should gather on every TURN URL of the
    // method: the last one did not land, and the server it was narrowed to
    // may be the reason.
    function gatherWide() {
      return missedLandings > 0;
    }

    return Object.freeze({
      setIntervalSeconds, reset, observe, rotationSent, rotationSettled, rotationFailed, isPending, expedite, gatherWide
    });
  }

  const utilities = Object.freeze({createRelayRotation, selectedRelayInfo, rotatableRelayProtocol, selectedRelayServerURL});
  root.SlowMeetRelayRotation = utilities;
  if (typeof module !== "undefined" && module.exports) module.exports = utilities;
})(globalThis);
