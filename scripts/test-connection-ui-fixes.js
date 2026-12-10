const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

// SLOWMEET_APP_JS lets a run point the checks at another revision of app.js
// (for example one extracted with git show) to confirm they fail without a fix.
const appPath = process.env.SLOWMEET_APP_JS || path.join(__dirname, "../web/js/app.js");
const appSource = fs.readFileSync(appPath, "utf8");

const slice = (source, startMarker, endMarker) => {
  const start = source.indexOf(startMarker);
  assert.ok(start >= 0, `${startMarker} should be present`);
  const end = source.indexOf(endMarker, start + startMarker.length);
  return source.slice(start, end > start ? end : undefined);
};

// An ICE restart answer keeps the peer connected. Its connected-side effects
// (blanking every remote quality badge, overwriting a measured chip with
// "Connected") must run once per connected transition, not on every rotation.
{
  const updatePeerConnectionUI = slice(appSource, "function updatePeerConnectionUI(",
    "\nfunction ");
  assert.match(updatePeerConnectionUI, /if \(connectedUIChanged\) \{\s*setConnection\("good", "Connected"\);\s*setParticipantConnectionState\("connected"\);\s*\}/,
    "the connected branch must skip setConnection and tile reset when the connected UI is already applied");
  assert.equal((updatePeerConnectionUI.match(/connectedUIPeer = null;/g) || []).length, 2,
    "the failed and disconnected transitions must clear the applied connected UI");
}

console.log("connection UI fixes: ok");
