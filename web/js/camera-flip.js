(function exposeCameraFlip(root, factory) {
  const cameraFlip = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = cameraFlip;
  } else {
    root.SlowMeetCameraFlip = cameraFlip;
  }
})(typeof globalThis === "object" ? globalThis : this, function createCameraFlip() {
  const USER = "user";
  const ENVIRONMENT = "environment";

  /**
   * Normalizes a track's reported facingMode. Only the two directions a phone
   * flip moves between count; desktop webcams report nothing, and "left" or
   * "right" (rare side cameras) are treated as unknown.
   * @param {unknown} facingMode
   * @returns {"user"|"environment"|""}
   */
  function cameraFacing(facingMode) {
    return facingMode === USER || facingMode === ENVIRONMENT ? facingMode : "";
  }

  /**
   * Whether a camera picture is shown mirrored. A front camera is mirrored so
   * it behaves like a mirror; a back camera shows the world as it is, so text
   * held up to it stays readable. Unknown cameras keep the mirrored default.
   * @param {unknown} facingMode
   * @returns {boolean}
   */
  function shouldMirror(facingMode) {
    return cameraFacing(facingMode) !== ENVIRONMENT;
  }

  /**
   * The captures to try, in order, when the user flips the camera. A camera
   * that reports its facing flips to the opposite facing, so a phone with
   * several back lenses lands on the main one instead of cycling through each
   * lens; the next device in the list is the fallback when no camera matches.
   * A camera that reports no facing moves to the next device, wrapping around.
   * @param {{facing?: string, deviceId?: string, deviceIds?: string[]}} options
   * @returns {Array<{facingMode: {exact: string}} | {deviceId: {exact: string}}>}
   */
  function flipCandidates({ facing, deviceId, deviceIds } = {}) {
    const ids = [...new Set((Array.isArray(deviceIds) ? deviceIds : []).filter(
      (id) => typeof id === "string" && id !== ""))];
    const candidates = [];
    const current = cameraFacing(facing);
    if (current) {
      candidates.push({ facingMode: { exact: current === USER ? ENVIRONMENT : USER } });
    }
    const others = ids.filter((id) => id !== deviceId);
    if (others.length) {
      const index = ids.indexOf(deviceId);
      // The device after the current one, wrapping; the first other device
      // when the current one is not listed.
      const next = index >= 0 ? ids[(index + 1) % ids.length] : others[0];
      candidates.push({ deviceId: { exact: next } });
    }
    return candidates;
  }

  /**
   * The flip button's accessible name for the camera currently in use.
   * @param {unknown} facingMode
   * @returns {string}
   */
  function flipLabel(facingMode) {
    const facing = cameraFacing(facingMode);
    if (facing === USER) return "Switch to back camera";
    if (facing === ENVIRONMENT) return "Switch to front camera";
    return "Switch camera";
  }

  /**
   * Errors where the new camera could not open because the current one still
   * holds the hardware: many Android phones open one camera at a time.
   * @param {unknown} error
   * @returns {boolean}
   */
  function isCameraBusyError(error) {
    const name = error && typeof error === "object" ? error.name : "";
    return name === "NotReadableError" || name === "TrackStartError" || name === "AbortError";
  }

  // Waits before each new attempt to open a camera that reported busy. A
  // phone's camera keeps the hardware for a moment after its track stops
  // (Android closes it asynchronously), so the first tries after a release
  // can fail; about three seconds in all covers a slow close.
  const BUSY_RETRY_DELAYS_MS = Object.freeze([250, 500, 1000, 1500]);

  /**
   * Plain names for the cameras a phone lists. Android reports labels such
   * as "camera2 1, facing front"; those become "Front camera" and "Back
   * camera", the second and later on one side numbered from 2. Any other
   * label (a desktop webcam, iOS's "Back Camera") is kept as it is.
   * @param {string[]} labels
   * @returns {string[]}
   */
  function cameraDisplayNames(labels) {
    const facingOf = (label) => /\bfacing\s+(front|back)\b/i.exec(String(label || ""))?.[1].toLowerCase() || "";
    const seen = { front: 0, back: 0 };
    return labels.map((label) => {
      const facing = facingOf(label);
      if (!facing) return label;
      seen[facing] += 1;
      const base = facing === "front" ? "Front camera" : "Back camera";
      return seen[facing] > 1 ? `${base} ${seen[facing]}` : base;
    });
  }

  return { cameraFacing, shouldMirror, flipCandidates, flipLabel, cameraDisplayNames, isCameraBusyError, BUSY_RETRY_DELAYS_MS, USER, ENVIRONMENT };
});
