// Checks web/js/i18n.js (language choice, URL, translation engine) and the
// catalogs in web/js/i18n/: same keys in every language, placeholders kept,
// and every piece of static text in web/index.html covered.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const i18n = require("../web/js/i18n.js");

const {CODES, read, update, normalize, createTranslator} = i18n;

assert.deepEqual([...CODES], ["en", "fa", "de", "no", "fi", "it", "ko"]);

// English by default; the link wins over the saved choice; unknown codes fall back.
assert.equal(read("", null), "en");
assert.equal(read("?user=a", "de"), "de");
assert.equal(read("?lang=fa", "de"), "fa");
assert.equal(read("?lang=xx", "it"), "it");
assert.equal(read("?lang=xx", "xx"), "en");
assert.equal(read("?lang=NB", null), "no");
assert.equal(normalize("KO"), "ko");

const updated = new URL(update("https://meet.example/?user=Ann&connectionType=turn-tcp#x", "fi"), "https://meet.example");
assert.equal(updated.searchParams.get("lang"), "fi");
assert.equal(updated.searchParams.get("user"), "Ann");
assert.equal(updated.searchParams.get("connectionType"), "turn-tcp");
assert.equal(updated.hash, "#x");
assert.equal(new URL(update("https://meet.example/?lang=fi", "bogus"), "https://meet.example").searchParams.get("lang"), "en");

// Measurements keep their own left-to-right order inside right-to-left text.
const visible = (text) => i18n.isolateMeasures(text).replace(/\u2066/g, "[").replace(/\u2069/g, "]");
assert.equal(visible("خودکار · 640×360"), "خودکار · [640×360]");
assert.equal(visible("خودکار · 15 FPS · حداکثر 81 kB/s"), "خودکار · [15 FPS] · حداکثر [81 kB/s]");
assert.equal(visible("0 / 0.1 kB/s"), "[0 / 0.1 kB/s]");
assert.equal(visible("- / 0 kB/s"), "[- / 0 kB/s]");
assert.equal(visible("<1 ms"), "[<1 ms]");
assert.equal(visible("4 شرکت‌کننده"), "4 شرکت‌کننده");
assert.equal(visible("H.264، 1080p"), "H.264، 1080p");
assert.equal(visible("ساعت 2:51"), "ساعت 2:51");
assert.equal(i18n.isolateMeasures(i18n.isolateMeasures("تا 93 kB/s")), i18n.isolateMeasures("تا 93 kB/s"));

// Engine: exact, templates with reordered placeholders, composites, round trips.
const translator = createTranslator({
  de: {
    "Mic": "Mikro",
    "Unmute microphone": "Mikrofon einschalten",
    "Low": "Niedrig",
    "Muted": "Stumm",
    "Hand raised": "Hand gehoben",
    "Audio is connected.": "Audio ist verbunden.",
    "Your microphone is on.": "Ihr Mikrofon ist an.",
    "{0} participants": "{0} Teilnehmende",
    "Page {0} of {1}": "Seite {0} von {1}",
    "Switched to {0}.": "Zu {0} gewechselt.",
    "Automatic": "Automatisch",
    "{0} and {1}": "{0} und {1}",
    "Using: {0}{1}": "Verwendet: {0}{1}",
    "direct — {0}": "direkt — {0}",
    "{0} keeps audio useful and lets video adapt.": "{0} hält Audio nutzbar und lässt Video sich anpassen."
  },
  fa: {
    "Mic": "میکروفون",
    "Automatic": "خودکار",
    "Page {0} of {1}": "{1} صفحه، {0}",
    "{0} participants": "{0} شرکت‌کننده"
  }
});
assert.equal(translator.translate("Mic", "de"), "Mikro");
assert.equal(translator.translate("  Mic \n", "de"), "  Mikro \n");
assert.equal(translator.translate("Unknown words", "de"), "Unknown words");
assert.equal(translator.translate("12", "de"), "12");
assert.equal(translator.translate("3 participants", "de"), "3 Teilnehmende");
assert.equal(translator.translate("Page 2 of 5", "fa"), "5 صفحه، 2");
assert.equal(translator.translate("Switched to Automatic.", "de"), "Zu Automatisch gewechselt.");
assert.equal(translator.translate("SlowMeet keeps audio useful and lets video adapt.", "de"),
  "SlowMeet hält Audio nutzbar und lässt Video sich anpassen.");
assert.equal(translator.translate("Mic and Automatic", "de"), "Mikro und Automatisch");
assert.equal(translator.translate("Using: direct — UDP", "de"), "Verwendet: direkt — UDP");
assert.equal(translator.translate("Mic: Unmute microphone", "de"), "Mikro: Mikrofon einschalten");
assert.equal(translator.translate("Low · 3 kB/s", "de"), "Niedrig · 3 kB/s");
assert.equal(translator.translate("Muted, Hand raised", "de"), "Stumm, Hand gehoben");
assert.equal(translator.translate("Audio is connected. Your microphone is on.", "de"), "Audio ist verbunden. Ihr Mikrofon ist an.");
// Text already in one language converts to another, and back to English.
assert.equal(translator.translate("Mikro", "fa"), "میکروفون");
assert.equal(translator.translate("Mikro", "en"), "Mic");
assert.equal(translator.translate("3 Teilnehmende", "en"), "3 participants");
assert.equal(translator.translate("5 صفحه، 2", "de"), "Seite 2 von 5");
assert.equal(translator.translate("5 صفحه، 2", "en", ["en", "fa"]), "Page 2 of 5");
// A language without the entry keeps English.
assert.equal(translator.translate("Muted", "fa"), "Muted");

// Names filling a slot are never translated, even when they are catalog words.
const guarded = createTranslator({
  de: {"Camera": "Kamera", "{0} has raised their hand": "{0} hat die Hand gehoben"}
}, {isProtected: (text) => text === "Camera"});
assert.equal(guarded.translate("Camera has raised their hand", "de"), "Camera hat die Hand gehoben");
assert.equal(guarded.translate("Camera", "de"), "Kamera");

// Optional and adjacent slots: a leading slot takes the value, an empty
// suffix stays empty, and suffix sentences are still translated.
const slots = createTranslator({
  fa: {"High": "بالا", "{0} {1}audio ({2})": "صدای {1}{0} ({2})"},
  de: {
    "good": "gut",
    "Hand not raised.": "Hand nicht gehoben.",
    "Pinned.": "Angeheftet.",
    "Quality {0}.{1}{2}": "Qualität {0}.{1}{2}",
    "TURN over UDP": "TURN über UDP",
    "Not configured on this server": "Auf diesem Server nicht eingerichtet"
  }
});
assert.equal(slots.translate("64 kB/s audio (High)", "fa"), "صدای 64 kB/s (بالا)");
assert.equal(slots.translate("Quality good. Hand not raised. Pinned.", "de"), "Qualität gut. Hand nicht gehoben. Angeheftet.");
assert.equal(slots.translate("TURN over UDP (Not configured on this server)", "de"),
  "TURN über UDP (Auf diesem Server nicht eingerichtet)");
assert.equal(slots.translate("Unknown (words)", "de"), "Unknown (words)");

// Catalogs.
const catalogDir = path.join(__dirname, "../web/js/i18n");
globalThis.SlowMeetI18nCatalogs = {};
const languages = CODES.filter((code) => code !== "en");
for (const code of languages) {
  const file = path.join(catalogDir, `${code}.js`);
  assert.ok(fs.existsSync(file), `missing catalog ${code}.js`);
  require(file);
  assert.equal(typeof globalThis.SlowMeetI18nCatalogs[code], "object", `${code}.js must register its catalog`);
}
assert.deepEqual(fs.readdirSync(catalogDir).sort(), languages.map((code) => `${code}.js`).sort());

const placeholders = (text) => (text.match(/\{\d\}/g) || []).sort().join("");
const reference = Object.keys(globalThis.SlowMeetI18nCatalogs.fa).sort();
for (const code of languages) {
  const catalog = globalThis.SlowMeetI18nCatalogs[code];
  assert.deepEqual(Object.keys(catalog).sort(), reference, `${code} must have the same keys as fa`);
  for (const [english, translated] of Object.entries(catalog)) {
    assert.equal(typeof translated, "string", `${code}: ${english}`);
    assert.ok(translated.trim(), `${code}: empty translation for ${english}`);
    assert.equal(placeholders(translated), placeholders(english), `${code}: placeholders differ for ${english}`);
  }
}

// Every visible string and label in the page HTML has a translation.
const decode = (text) => text.replace(/&amp;/g, "&").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, "\"")
  .replace(/\{\{APP_NAME\}\}/g, "{0}").trim();
let html = fs.readFileSync(path.join(__dirname, "../web/index.html"), "utf8")
  .replace(/^[\s\S]*?<body[^>]*>/, "")
  .replace(/<script[\s\S]*?<\/script>/g, "")
  .replace(/<!--[\s\S]*?-->/g, "")
  .replace(/<svg[\s\S]*?<\/svg>/g, "")
  .replace(/<option[^>]*translate="no"[^>]*>[^<]*<\/option>/g, "");
const pageStrings = new Set();
for (const match of html.matchAll(/>([^<]+)</g)) pageStrings.add(decode(match[1]));
for (const match of html.matchAll(/\s(?:aria-label|title|placeholder|data-hint|data-tooltip|data-picker-hint)="([^"]*)"/g)) {
  pageStrings.add(decode(match[1]));
}
const engine = createTranslator(globalThis.SlowMeetI18nCatalogs);
// Each must come out as its own catalog entry, not as a partial match of a
// more generic one ("{0} and {1}").
const missing = {};
for (const text of pageStrings) {
  if (!/\p{L}{2}/u.test(text)) continue;
  for (const code of languages) {
    const catalog = globalThis.SlowMeetI18nCatalogs[code];
    const probe = text.replace(/\{0\}/g, "SlowMeet");
    const expected = text in catalog ? catalog[text].replace(/\{0\}/g, "SlowMeet") : null;
    if (expected === null || engine.translate(probe, code) !== expected) (missing[code] ||= []).push(text);
  }
}
for (const code of languages) {
  assert.deepEqual(missing[code] || [], [], `${code}: page text without its own translation`);
}

// Every template reaches its own translation with placeholder values filled in.
const shadowed = [];
for (const code of languages) {
  const catalog = globalThis.SlowMeetI18nCatalogs[code];
  for (const [english, translated] of Object.entries(catalog)) {
    if (!/\{\d\}/.test(english)) continue;
    const sample = (text) => text.replace(/\{(\d)\}/g, (_, index) => `Qx${index}`);
    if (engine.translate(sample(english), code) !== sample(translated)) shadowed.push(`${code}: ${english}`);
  }
}
assert.deepEqual(shadowed, [], "templates matched by a different entry");

console.log(`i18n checks passed (${reference.length} strings, ${languages.length} languages)`);
