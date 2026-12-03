'use strict';

(function (global) {
  function hashName(value) {
    let hash = 0;
    for (let index = 0; index < value.length; index += 1) {
      hash = ((hash << 5) - hash + value.charCodeAt(index)) | 0;
    }
    return Math.abs(hash);
  }

  function initialsFor(name) {
    // Index by code point: part[0] is a UTF-16 unit, so an emoji or other
    // supplementary-plane character would leave a lone surrogate.
    const letters = name.trim().split(/\s+/).map((part) => Array.from(part)[0] ?? '').join('');
    return Array.from(letters).slice(0, 2).join('').toUpperCase() || '?';
  }

  const api = Object.freeze({ hashName, initialsFor });
  global.SlowMeetParticipantIdentity = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(typeof window !== 'undefined' ? window : globalThis);
