const assert = require("node:assert/strict");
const chooseVideoFit = require("../web/js/video-fit.js");

const tile169 = { boxWidth: 1600, boxHeight: 900 };

// Same shape: nothing is cropped.
assert.equal(chooseVideoFit({ videoWidth: 1280, videoHeight: 720, ...tile169 }), "cover");

// 16:10 in a 16:9 tile hides about 10%: still fills the tile.
assert.equal(chooseVideoFit({ videoWidth: 1280, videoHeight: 800, ...tile169 }), "cover");

// 4:3 webcam in a 16:9 tile hides 25%: show the whole picture.
assert.equal(chooseVideoFit({ videoWidth: 640, videoHeight: 480, ...tile169 }), "contain");

// Upright phone (9:16) in a 16:9 tile hides about 68%.
assert.equal(chooseVideoFit({ videoWidth: 720, videoHeight: 1280, ...tile169 }), "contain");

// 16:9 camera in a tall tile (the grid stretched the tile).
assert.equal(chooseVideoFit({ videoWidth: 1280, videoHeight: 720, boxWidth: 400, boxHeight: 500 }), "contain");

// Unknown or zero sizes keep the current value, defaulting to cover.
assert.equal(chooseVideoFit({ videoWidth: 0, videoHeight: 0, ...tile169 }), "cover");
assert.equal(chooseVideoFit({ videoWidth: 0, videoHeight: 0, ...tile169, current: "contain" }), "contain");
assert.equal(chooseVideoFit({ videoWidth: 640, videoHeight: 480, boxWidth: 0, boxHeight: 0, current: "contain" }), "contain");
assert.equal(chooseVideoFit({ videoWidth: NaN, videoHeight: 480, ...tile169, current: "cover" }), "cover");
assert.equal(chooseVideoFit(), "cover");
assert.equal(chooseVideoFit({ videoWidth: 640, videoHeight: 480, ...tile169, current: "bogus" }), "contain");

// Between the thresholds (crop 0.18) the current value is kept both ways.
const middleWidth = Math.round(900 * (16 / 9) * (1 - 0.18));
const middle = { videoWidth: middleWidth, videoHeight: 900, ...tile169 };
const middleCrop = chooseVideoFit.cropFraction(middle.videoWidth, middle.videoHeight, middle.boxWidth, middle.boxHeight);
assert.ok(middleCrop > chooseVideoFit.COVER_BELOW && middleCrop < chooseVideoFit.CONTAIN_ABOVE, `crop ${middleCrop}`);
assert.equal(chooseVideoFit({ ...middle, current: "cover" }), "cover");
assert.equal(chooseVideoFit({ ...middle, current: "contain" }), "contain");

// The crop is symmetric: a wide video in a narrow tile counts like a narrow video in a wide tile.
assert.equal(
  chooseVideoFit.cropFraction(640, 480, 1600, 900).toFixed(6),
  chooseVideoFit.cropFraction(1600, 900, 640, 480).toFixed(6)
);

console.log("video fit tests passed");
