const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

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
  /if \(!system && chatClosed\) \{\n(?:\s*\/\/[^\n]*\n)+\s*if \(!replayed\) \{\n\s*unreadMessages \+= 1;[\s\S]*?\n\s*if \(!own\) \{\n(?:\s*\/\/[^\n]*\n)*(?:\s*const characters = Array\.from\(body\);\n)?\s*const preview = [^\n]*\n\s*showToast\(/,
  "only incoming chat messages should show a toast while chat is closed");
assert.match(addChatMessageSource, /const characters = Array\.from\(body\);\s*const preview = characters\.length > 120 \? `\$\{characters\.slice\(0, 120\)\.join\(""\)\}…` : body;/,
  "long message previews should be truncated by code point");
// Run the preview lines from app.js: an emoji straddling the 120-unit cut must stay whole.
const previewSource = addChatMessageSource.match(/const characters = Array\.from\(body\);\n\s*const preview = [^\n]*;/)[0];
const previewContext = { body: `${"a".repeat(119)}😀${"b".repeat(20)}` };
vm.runInNewContext(`${previewSource}\nthis.preview = preview;`, previewContext);
assert.equal(previewContext.preview, `${"a".repeat(119)}😀…`,
  "a truncated preview must not end in a lone surrogate half of an emoji");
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

// A hidden rail cannot scroll, so reopening it catches up: to the newest
// message when the reader was at the bottom, otherwise the "New messages" pill.
const setChatOpenSource = appSource.slice(appSource.indexOf("function setChatOpen("),
  appSource.indexOf("\nfunction setOpenPanel("));
assert.match(setChatOpenSource, /const hadUnread = unreadMessages > 0;\n\s*unreadMessages = 0;/,
  "the unread count must be read before opening clears it");
assert.match(setChatOpenSource, /requestAnimationFrame\(\(\) => \{[\s\S]*?if \(chatPinnedToBottom\) chatMessages\.scrollTop = chatMessages\.scrollHeight;\s*else if \(hadUnread && newMessages\) newMessages\.hidden = false;/,
  "reopening chat must scroll to new messages or show the New messages pill");
assert.match(indexSource, /<input id="key-shortcuts" type="checkbox" checked>/,
  "Settings must offer a switch for single-key shortcuts");

console.log("Chat notification checks passed");
