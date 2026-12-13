const assert = require("node:assert/strict");
const fs = require("node:fs");
const {read, update, guestName} = require("../web/js/login-url.js");

const connectionTypes = ["auto", "direct", "turn-tcp", "turn-tcp-rotate"];

const prefilled = read("?user=arman&connectionType=turn-tcp&room=weekly", connectionTypes);
assert.equal(prefilled.hasUser, true);
assert.equal(prefilled.user, "arman");
assert.equal(prefilled.connectionType, "turn-tcp");
assert.equal(prefilled.autoLogin, false);

assert.equal(read("?user=arman&autologin=true", connectionTypes).autoLogin, true);
assert.equal(read("?autologin=false", connectionTypes).autoLogin, false);
assert.equal(read("?autologin=TRUE", connectionTypes).autoLogin, false);

const invalidConnectionType = read("?user=arman&connectionType=tcp-routing", connectionTypes);
assert.equal(invalidConnectionType.connectionType, null);

const emptyUser = read("?user=&connectionType=direct", connectionTypes);
assert.equal(emptyUser.hasUser, true);
assert.equal(emptyUser.user, "");

const updated = update("https://meet.example/join?room=weekly#login", "Arman Doe + 1", "turn-tcp");
const updatedURL = new URL(updated, "https://meet.example");
assert.equal(updatedURL.searchParams.get("user"), "Arman Doe + 1");
assert.equal(updatedURL.searchParams.get("connectionType"), "turn-tcp");
assert.equal(updatedURL.searchParams.get("room"), "weekly");
assert.equal(updatedURL.hash, "#login");

const blankUpdated = new URL(update("https://meet.example/join?user=arman", "", "auto"), "https://meet.example");
assert.equal(blankUpdated.searchParams.has("user"), false,
  "a blank name must not be mirrored, or a shared link clears the recipient's saved name");
const spacesUpdated = new URL(update("https://meet.example/join", "   ", "auto"), "https://meet.example");
assert.equal(spacesUpdated.searchParams.has("user"), false);

const autologinUpdated = new URL(
  update("https://meet.example/join?user=arman&autologin=true&room=weekly", "arman", "auto"),
  "https://meet.example"
);
assert.equal(autologinUpdated.searchParams.has("autologin"), false,
  "autologin is read once; a copied link must not join the recipient under the sender's name");
assert.equal(autologinUpdated.searchParams.get("user"), "arman");
assert.equal(autologinUpdated.searchParams.get("room"), "weekly");

const appSource = fs.readFileSync("web/js/app.js", "utf8");
const indexSource = fs.readFileSync("web/index.html", "utf8");
assert.ok(indexSource.indexOf('/js/login-url.js') < indexSource.indexOf('/js/app.js'),
  "login URL helpers must load before the app");
assert.match(appSource, /if \(loginURLPreferences\.hasUser\) nameInput\.value = loginURLPreferences\.user;/,
  "URL username must override the stored username");
assert.match(appSource, /let connectionMethod = loginURLPreferences\.connectionType \|\|/,
  "URL connection type must override the stored method");
assert.match(appSource, /nameInput\.addEventListener\("input", syncLoginURL\)/,
  "username edits must update the link");
assert.match(appSource, /history\.replaceState\(window\.history\.state, "", url\)/,
  "link updates must replace the current history entry");
assert.match(appSource, /joinConnectionMethod\?\.addEventListener\("change", \(\) => \{/,
  "connection method edits must update the link");
assert.match(appSource, /iceConfigReady\.then\(\(\) => \{\s*if \(loginURLPreferences\.autoLogin\) form\.requestSubmit\(\);\s*\}\);/,
  "autologin must submit once after initial connection settings resolve");

assert.equal(guestName(() => 0), "Guest-1");
assert.equal(guestName(() => 0.9999), "Guest-999");
assert.match(guestName(), /^Guest-[1-9]\d{0,2}$/);
assert.match(appSource, /if \(!nameInput\.value\.trim\(\)\) \{\s*nameInput\.value = window\.SlowMeetLoginURL\.guestName\(\);\s*nameIsGenerated = true;/,
  "a visitor with no saved or linked name must start with a guest name");
assert.match(appSource, /nameIsGenerated \? "" : nameInput\.value,/,
  "a generated guest name must not be mirrored into the shareable link");
assert.match(appSource, /if \(!nameIsGenerated\) writeStoredValue\("meeting\.displayName", name\);/,
  "a generated guest name must not be saved as the visitor's name");
assert.ok(
  appSource.indexOf("nameIsGenerated = false;") < appSource.indexOf('nameInput.addEventListener("input", syncLoginURL)'),
  "typing must claim the name before the link sync reads it");

console.log("Login URL behavior tests passed");
