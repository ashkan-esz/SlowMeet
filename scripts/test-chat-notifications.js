const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const appSource = fs.readFileSync(path.join(__dirname, "../web/js/app.js"), "utf8");
const indexSource = fs.readFileSync(path.join(__dirname, "../web/index.html"), "utf8");
const addChatMessageStart = appSource.indexOf("function addChatMessage(");
const addChatMessageEnd = appSource.indexOf("\nfunction addChatSystem", addChatMessageStart);
const addChatMessageSource = appSource.slice(addChatMessageStart, addChatMessageEnd);

assert.ok(addChatMessageStart >= 0 && addChatMessageEnd > addChatMessageStart,
  "chat message handler should be present");
// The toast sits inside the closed-chat, not-replayed block and is guarded by
// its own !own check; the spans stay inside that block, not across the function.
assert.match(addChatMessageSource,
  /if \(!system && chatClosed\) \{\n(?:\s*\/\/[^\n]*\n)+\s*if \(!replayed\) \{\n\s*unreadMessages \+= 1;[\s\S]*?\n\s*if \(!own\) \{\n\s*const preview = [^\n]*\n\s*showToast\(/,
  "only incoming chat messages should show a toast while chat is closed");
assert.match(addChatMessageSource, /const preview = body\.length > 120 \? `\$\{body\.slice\(0, 120\)\}…` : body;/,
  "long message previews should be truncated");
assert.match(addChatMessageSource, /showToast\(`\$\{author\}: \$\{preview\}`\);/,
  "the toast should show the sender followed directly by the message preview");
assert.match(addChatMessageSource, /unreadMessages \+= 1;/,
  "closed-chat messages should continue incrementing the unread count");
assert.match(appSource, /setTimeout\(\(\) => toast\.remove\(\), 4000\);/,
  "chat notification toasts should use the existing four-second dismissal");
assert.match(indexSource, /<div id="toast-region" class="toast-region" role="status" aria-live="polite"><\/div>/,
  "the toast region should expose polite status updates to assistive technology");
assert.doesNotMatch(indexSource, /id="toast-region"[^>]*aria-atomic="true"/,
  "the toast region must not be atomic, so only newly added toasts are announced");

console.log("Chat notification checks passed");
