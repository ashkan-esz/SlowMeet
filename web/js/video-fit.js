(function exposeVideoFit(root, factory) {
  const chooseVideoFit = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = chooseVideoFit;
  } else {
    root.chooseVideoFit = chooseVideoFit;
  }
})(typeof globalThis === "object" ? globalThis : this, function createVideoFit() {
  // Share of the camera picture that object-fit: cover would hide in the tile.
  // Above CONTAIN_ABOVE the whole picture is shown with bars instead; the tile
  // only goes back to cover once the crop falls below COVER_BELOW, so a tile
  // resized around the threshold does not flip back and forth.
  const CONTAIN_ABOVE = 0.20;
  const COVER_BELOW = 0.16;

  function positive(value) {
    return Number.isFinite(value) && value > 0;
  }

  function cropFraction(videoWidth, videoHeight, boxWidth, boxHeight) {
    const videoRatio = videoWidth / videoHeight;
    const boxRatio = boxWidth / boxHeight;
    return 1 - Math.min(videoRatio, boxRatio) / Math.max(videoRatio, boxRatio);
  }

  /**
   * Picks object-fit for a camera video in a tile: "cover" while the shapes
   * are close, "contain" when cover would crop a large part of the picture.
   * Unknown sizes (no frame yet, hidden tile) keep the current value.
   * @param {{videoWidth: number, videoHeight: number, boxWidth: number, boxHeight: number, current?: string}} options
   * @returns {"cover"|"contain"}
   */
  function chooseVideoFit({ videoWidth, videoHeight, boxWidth, boxHeight, current } = {}) {
    const previous = current === "contain" ? "contain" : "cover";
    if (![videoWidth, videoHeight, boxWidth, boxHeight].every(positive)) return previous;
    const crop = cropFraction(videoWidth, videoHeight, boxWidth, boxHeight);
    if (crop > CONTAIN_ABOVE) return "contain";
    if (crop < COVER_BELOW) return "cover";
    return previous;
  }

  chooseVideoFit.CONTAIN_ABOVE = CONTAIN_ABOVE;
  chooseVideoFit.COVER_BELOW = COVER_BELOW;
  chooseVideoFit.cropFraction = cropFraction;
  return chooseVideoFit;
});
