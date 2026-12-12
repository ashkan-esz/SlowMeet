const assert = require("node:assert/strict");
const keyboardViewport = require("../web/js/keyboard-inset.js");

const closed = { open: false, top: 0, height: 0 };

// No keyboard: the visual viewport is the whole layout.
assert.deepEqual(keyboardViewport({ layoutHeight: 800, viewportHeight: 800 }), closed);

// A collapsing address bar changes the height by less than a keyboard does.
assert.deepEqual(keyboardViewport({ layoutHeight: 800, viewportHeight: 744 }), closed);
// The address bar hidden makes the visual viewport taller than the layout.
assert.deepEqual(keyboardViewport({ layoutHeight: 744, viewportHeight: 800 }), closed);

// Keyboard up, page not panned: the visible strip starts at the top.
assert.deepEqual(
  keyboardViewport({ layoutHeight: 800, viewportHeight: 460 }),
  { open: true, top: 0, height: 460 },
);

// Keyboard up and the browser panned the page to reach the field: the visible
// strip starts where the visual viewport does.
assert.deepEqual(
  keyboardViewport({ layoutHeight: 800, viewportHeight: 460.4, offsetTop: 211.6, scale: 1 }),
  { open: true, top: 212, height: 460 },
);

// The threshold itself counts as a keyboard; one pixel less does not.
const edge = keyboardViewport.MIN_KEYBOARD_HEIGHT;
assert.equal(keyboardViewport({ layoutHeight: 800, viewportHeight: 800 - edge }).open, true);
assert.equal(keyboardViewport({ layoutHeight: 800, viewportHeight: 800 - edge + 1 }).open, false);

// A pinch zoom shrinks the visual viewport too, and is not a keyboard.
assert.deepEqual(keyboardViewport({ layoutHeight: 800, viewportHeight: 400, scale: 2 }), closed);
// Browsers report a scale a hair off 1 when not zoomed.
assert.equal(keyboardViewport({ layoutHeight: 800, viewportHeight: 460, scale: 1.004 }).open, true);

// A negative pan offset (rubber-band scrolling) is not carried into the layout.
assert.equal(keyboardViewport({ layoutHeight: 800, viewportHeight: 460, offsetTop: -18 }).top, 0);

// Missing or unusable measurements leave the layout alone.
assert.deepEqual(keyboardViewport(), closed);
assert.deepEqual(keyboardViewport({ layoutHeight: 800 }), closed);
assert.deepEqual(keyboardViewport({ layoutHeight: 0, viewportHeight: 0 }), closed);
assert.deepEqual(keyboardViewport({ layoutHeight: 800, viewportHeight: NaN }), closed);
assert.deepEqual(keyboardViewport({ layoutHeight: 800, viewportHeight: 460, scale: NaN }), closed);

console.log("keyboard inset checks passed");
