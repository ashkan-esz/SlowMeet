(function exposeKeyboardViewport(root, factory) {
  const keyboardViewport = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = keyboardViewport;
  } else {
    root.keyboardViewport = keyboardViewport;
  }
})(typeof globalThis === "object" ? globalThis : this, function createKeyboardViewport() {
  // Smallest loss of visible height that counts as an on-screen keyboard. A
  // collapsing address bar or a hardware keyboard's accessory bar stays under
  // this; the shortest software keyboards (landscape phones) are above it.
  const MIN_KEYBOARD_HEIGHT = 120;
  // A pinch zoom also shrinks the visual viewport. It is not a keyboard.
  const MAX_ZOOM_DRIFT = 0.02;

  const CLOSED = Object.freeze({ open: false, top: 0, height: 0 });

  /**
   * Says whether an on-screen keyboard covers part of the page and, if so,
   * which strip of the layout viewport is still visible above it.
   * Phones keep the layout at full height when the keyboard opens and only
   * shrink (and pan) the visual viewport, so the two heights are compared.
   * @param {{layoutHeight: number, viewportHeight: number, offsetTop?: number, scale?: number}} options
   * @returns {{open: boolean, top: number, height: number}} top and height in CSS pixels, from the top of the layout viewport
   */
  function keyboardViewport({ layoutHeight, viewportHeight, offsetTop = 0, scale = 1 } = {}) {
    if (!Number.isFinite(layoutHeight) || !Number.isFinite(viewportHeight)) return CLOSED;
    if (layoutHeight <= 0 || viewportHeight <= 0) return CLOSED;
    if (!Number.isFinite(scale) || Math.abs(scale - 1) > MAX_ZOOM_DRIFT) return CLOSED;
    if (layoutHeight - viewportHeight < MIN_KEYBOARD_HEIGHT) return CLOSED;
    const top = Number.isFinite(offsetTop) && offsetTop > 0 ? Math.round(offsetTop) : 0;
    return { open: true, top, height: Math.round(viewportHeight) };
  }

  keyboardViewport.MIN_KEYBOARD_HEIGHT = MIN_KEYBOARD_HEIGHT;
  return keyboardViewport;
});
