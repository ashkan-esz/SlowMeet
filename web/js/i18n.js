// Page language. English is written in the HTML and in app.js; every other
// language is a catalog (web/js/i18n/<code>.js) keyed by the English text,
// loaded only when chosen, so an English page downloads nothing extra.
//
// Translation works on the rendered page rather than at each call site: the
// document is walked when the language changes, and while a non-English
// language is active a MutationObserver translates the text and labels
// app.js writes later. Each translated text node and attribute remembers
// the English it came from, so switching languages, and code comparing what
// it wrote with what the page shows (sourceOf), always start from the real
// English. In English the observer is off, so the default costs nothing
// during a call.
(function exposeI18n(root) {
  const LANGUAGES = Object.freeze([
    Object.freeze({code: "en", name: "English", html: "en", dir: "ltr"}),
    Object.freeze({code: "fa", name: "فارسی", html: "fa", dir: "rtl"}),
    Object.freeze({code: "de", name: "Deutsch", html: "de", dir: "ltr"}),
    Object.freeze({code: "no", name: "Norsk", html: "nb", dir: "ltr"}),
    Object.freeze({code: "fi", name: "Suomi", html: "fi", dir: "ltr"}),
    Object.freeze({code: "it", name: "Italiano", html: "it", dir: "ltr"}),
    Object.freeze({code: "ko", name: "한국어", html: "ko", dir: "ltr"})
  ]);
  const CODES = Object.freeze(LANGUAGES.map((entry) => entry.code));
  const DEFAULT_LANGUAGE = "en";
  const URL_PARAMETER = "lang";
  const STORAGE_KEY = "meeting.language";
  const ATTRIBUTES = Object.freeze(["aria-label", "title", "placeholder", "data-hint", "data-tooltip", "data-picker-hint", "alt", "aria-valuetext"]);
  // Text people typed (chat) and machine-readable dumps stay as they are.
  const SKIP_TREE = "[translate=\"no\"], script, style, #diagnostics, .chat-message:not(.chat-message--system)";
  // Elements whose own text and tooltip are a participant's name; their
  // child elements (the "You" tag) are still interface text.
  const NAME_PARENTS = ".people-list__name, .room-roster__name, .participant-name";
  // Composite labels app.js builds from known pieces ("Mic: Unmute
  // microphone", "Low · 3 kB/s", "Muted, Hand raised").
  const SEPARATORS = Object.freeze([" · ", ": ", ", "]);
  const SENTENCE_BREAK = /(?<=[.!?…])\s+(?=\S)/u;
  // "TURN over UDP (Not configured on this server)": a label and a reason.
  const PARENTHETICAL = /^(.+) \(([^()]+)\)$/su;
  const LETTER = /\p{L}/u;
  const MAX_DEPTH = 3;
  const MAX_PROTECTED = 1000;

  // Right-to-left text reorders a measurement around its separators: "640×360"
  // reads "360×640" and "15 FPS" reads "FPS 15". Invisible isolates
  // (U+2066 … U+2069) keep each one in its own left-to-right run.
  const ISOLATES = /[\u2066\u2069]/g;
  const NUMBER = "[<>~≈+-]?\\d+(?:[.,:]\\d+)*";
  const AMOUNT = `(?:${NUMBER}(?:[×x]${NUMBER})?|[-—](?= / ))`;
  const MEASURE = new RegExp(`(?<![\\p{L}\\d])${AMOUNT}(?: / (?:${AMOUNT}|[-—]))*(?: (?:[kM]B/s|FPS|ms)(?![\\p{L}\\d]))?`, "gu");

  function stripIsolates(text) {
    return text.replace(ISOLATES, "");
  }

  function isolateMeasures(text) {
    if (!/\d/.test(text)) return text;
    return stripIsolates(text).replace(MEASURE, (run) =>
      /\d/.test(run) && /[^\d.,:]/.test(run) ? `\u2066${run}\u2069` : run);
  }

  function normalize(code) {
    const value = String(code || "").trim().toLowerCase();
    if (CODES.includes(value)) return value;
    if (value === "nb" || value === "nn") return "no";
    return null;
  }

  function language(code) {
    return LANGUAGES.find((entry) => entry.code === normalize(code)) || LANGUAGES[0];
  }

  // The requested language: the link wins (so a shared link opens in its
  // language), then the one saved on this device, then English.
  function read(search, stored) {
    const params = new URLSearchParams(search || "");
    return normalize(params.get(URL_PARAMETER)) || normalize(stored) || DEFAULT_LANGUAGE;
  }

  function update(currentURL, code) {
    const url = new URL(currentURL);
    url.searchParams.set(URL_PARAMETER, normalize(code) || DEFAULT_LANGUAGE);
    return `${url.pathname}${url.search}${url.hash}`;
  }

  function escapeRegExp(text) {
    return text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  }

  // A leading placeholder takes as much as it can ("64 kB/s" in "{0}
  // {1}audio"), as does the first of two adjacent ones ("Using: {0}{1}"):
  // text cannot split those, and the later slot is an optional suffix
  // (" (rotating)", " #2") that may be empty, as may any other slot.
  function compileTemplate(template) {
    const order = [];
    const pieces = template.split(/\{(\d)\}/);
    let source = "^";
    pieces.forEach((piece, index) => {
      if (!(index % 2)) {
        source += escapeRegExp(piece);
        return;
      }
      order.push(Number(piece));
      const leading = index === 1 && pieces[0] === "";
      const followedByPlaceholder = pieces[index + 1] === "" && index + 2 < pieces.length;
      source += leading || followedByPlaceholder ? "(.*)" : "(.*?)";
    });
    return {template, order, pattern: new RegExp(`${source}$`, "su")};
  }

  function literalLength(template) {
    return template.replace(/\{\d\}/g, "").length;
  }

  function fill(template, args) {
    return template.replace(/\{(\d)\}/g, (_, index) => args[Number(index)] ?? "");
  }

  // catalogs: {fa: {"English": "ترجمه", ...}, ...}. options.isProtected
  // names text that must never change (participant names), which matters
  // when a name fills a template slot.
  function createTranslator(catalogs, options = {}) {
    const isProtected = typeof options.isProtected === "function" ? options.isProtected : () => false;
    const exact = new Map(); // English -> {en, fa, ...}
    const reverse = new Map(); // a translation -> its first English
    const templates = []; // {en, byCode: {code: compiled}}, most specific first

    function register(code, table) {
      Object.entries(table || {}).forEach(([english, translated]) => {
        if (typeof translated !== "string" || !translated) return;
        if (/\{\d\}/.test(english)) {
          let entry = templates.find((candidate) => candidate.en === english);
          if (!entry) {
            entry = {en: english, byCode: {en: compileTemplate(english)}};
            templates.push(entry);
          }
          entry.byCode[code] = compileTemplate(translated);
          return;
        }
        if (!exact.has(english)) exact.set(english, {en: english});
        exact.get(english)[code] = translated;
        if (translated !== english && !exact.has(translated) && !reverse.has(translated)) {
          reverse.set(translated, english);
        }
      });
      // The most specific template wins: "{0} keeps audio useful and lets
      // video adapt…" must be tried before "{0} and {1}".
      templates.sort((a, b) => literalLength(b.en) - literalLength(a.en));
    }

    Object.entries(catalogs || {}).forEach(([code, table]) => register(code, table));

    // Converts a captured piece, keeping the spaces around it.
    function convertPiece(piece, code, from, depth) {
      const trimmed = piece.trim();
      if (!trimmed || isProtected(trimmed)) return piece;
      const start = piece.indexOf(trimmed);
      return piece.slice(0, start) + convert(trimmed, code, from, depth) + piece.slice(start + trimmed.length);
    }

    // Rewrites text (English, or any registered language) into `code`.
    // `from` limits the languages templates are matched in.
    function convert(text, code, from, depth) {
      if (depth > 0 && isProtected(text)) return text;
      const entry = exact.get(text) || exact.get(reverse.get(text));
      if (entry) return entry[code] || entry.en;
      for (const template of templates) {
        for (const known of from || Object.keys(template.byCode)) {
          const compiled = template.byCode[known];
          const match = compiled && compiled.pattern.exec(text);
          if (!match) continue;
          const args = [];
          compiled.order.forEach((slot, index) => {
            args[slot] = depth < MAX_DEPTH ? convertPiece(match[index + 1], code, from, depth + 1) : match[index + 1];
          });
          return fill((template.byCode[code] || template.byCode.en).template, args);
        }
      }
      if (depth >= MAX_DEPTH) return text;
      const sentences = text.split(SENTENCE_BREAK);
      if (sentences.length > 1) {
        return sentences.map((sentence) => convert(sentence, code, from, depth + 1)).join(" ");
      }
      for (const separator of SEPARATORS) {
        if (!text.includes(separator)) continue;
        const parts = text.split(separator);
        const converted = parts.map((part) => convertPiece(part, code, from, depth + 1));
        if (converted.some((part, index) => part !== parts[index])) return converted.join(separator);
      }
      const parenthetical = PARENTHETICAL.exec(text);
      if (parenthetical) {
        const label = convertPiece(parenthetical[1], code, from, depth + 1);
        const detail = convertPiece(parenthetical[2], code, from, depth + 1);
        if (label !== parenthetical[1] || detail !== parenthetical[2]) return `${label} (${detail})`;
      }
      return text;
    }

    // A whole label is translated even if someone is named like it ("Camera");
    // names are protected only where they fill a slot.
    function translate(text, code, from) {
      if (typeof text !== "string" || !LETTER.test(text)) return text;
      const trimmed = text.trim();
      const start = text.indexOf(trimmed);
      return text.slice(0, start) + convert(trimmed, code, from || null, 0) + text.slice(start + trimmed.length);
    }

    return Object.freeze({register, translate});
  }

  const utilities = Object.freeze({
    LANGUAGES, CODES, DEFAULT_LANGUAGE, URL_PARAMETER, STORAGE_KEY,
    normalize, language, read, update, createTranslator, isolateMeasures
  });
  if (typeof module !== "undefined" && module.exports) module.exports = utilities;

  const document = root.document;
  if (!document || !root.MutationObserver) {
    root.SlowMeetI18n = utilities;
    return;
  }

  const catalogVersions = root.document?.currentScript?.dataset?.catalogVersions || "";
  const catalogs = root.SlowMeetI18nCatalogs = root.SlowMeetI18nCatalogs || {};
  const protectedNames = new Set();
  const translator = createTranslator({}, {isProtected: (text) => protectedNames.has(text)});
  const registered = new Set();
  const loading = new Map();
  const listeners = new Set();
  // What each translated text node / attribute was in English, and what it
  // was turned into: {en, shown}. Text that no longer equals `shown` was
  // rewritten by app.js, in English.
  const textRecords = new WeakMap();
  const attributeRecords = new WeakMap();
  let current = DEFAULT_LANGUAGE;
  let applied = DEFAULT_LANGUAGE;
  let observing = false;

  function readStored() {
    try {
      return root.localStorage.getItem(STORAGE_KEY);
    } catch (_) {
      return null;
    }
  }

  function writeStored(code) {
    try {
      root.localStorage.setItem(STORAGE_KEY, code);
    } catch (_) {
      // Storage is optional; the link still carries the language.
    }
  }

  function writeURL(code) {
    if (!root.history?.replaceState) return;
    root.history.replaceState(root.history.state, "", update(root.location.href, code));
  }

  function registerLoaded(code) {
    if (!catalogs[code]) return false;
    if (!registered.has(code)) {
      translator.register(code, catalogs[code]);
      registered.add(code);
    }
    return true;
  }

  // The server lists each catalog's version on this script's tag
  // ("de=<hash> fa=<hash> ..."); the versioned address is cached for good.
  function catalogURL(code) {
    const entry = catalogVersions.split(" ").find((item) => item.startsWith(`${code}=`));
    return `/js/i18n/${code}.js${entry ? `?v=${entry.slice(code.length + 1)}` : ""}`;
  }

  function loadCatalog(code) {
    if (code === DEFAULT_LANGUAGE || registerLoaded(code)) return Promise.resolve(true);
    if (loading.has(code)) return loading.get(code);
    const request = new Promise((resolve) => {
      const script = document.createElement("script");
      let timedOut = false;
      const timer = root.setTimeout(() => {
        // Show English for now; a catalog that still arrives is applied then.
        timedOut = true;
        resolve(false);
      }, 8000);
      script.src = catalogURL(code);
      script.async = true;
      script.onload = () => {
        root.clearTimeout(timer);
        loading.delete(code);
        const ready = registerLoaded(code);
        if (timedOut && ready && current === code && applied !== code) applyLanguage(code);
        resolve(ready);
      };
      script.onerror = () => {
        root.clearTimeout(timer);
        loading.delete(code);
        script.remove();
        resolve(false);
      };
      document.head.append(script);
    });
    loading.set(code, request);
    return request;
  }

  function skipped(element) {
    return !element || Boolean(element.closest(SKIP_TREE));
  }

  // The English behind a value: what it was translated from, or, when a
  // language switch meets text nobody recorded (a copy the pickers made),
  // whatever the catalogs map it back to. Anything else is fresh English.
  function englishOf(value, record, wide) {
    if (record && value === record.shown) return record.en;
    return wide ? translator.translate(stripIsolates(value), DEFAULT_LANGUAGE, null) : value;
  }

  function translated(english) {
    if (applied === DEFAULT_LANGUAGE) return english;
    const text = translator.translate(english, applied, [DEFAULT_LANGUAGE]);
    return language(applied).dir === "rtl" ? isolateMeasures(text) : text;
  }

  function translateText(node, wide) {
    const parent = node.parentElement;
    if (skipped(parent) || parent.matches(NAME_PARENTS) || parent.tagName === "TEXTAREA") return;
    const value = node.data;
    const english = englishOf(value, textRecords.get(node), wide);
    const next = translated(english);
    if (next === english) textRecords.delete(node);
    else textRecords.set(node, {en: english, shown: next});
    if (next !== value) node.data = next;
  }

  function translateAttribute(element, name, wide) {
    const value = element.getAttribute(name);
    if (!value || skipped(element) || element.matches(NAME_PARENTS)) return;
    let records = attributeRecords.get(element);
    const english = englishOf(value, records?.get(name), wide);
    const next = translated(english);
    if (next === english) {
      records?.delete(name);
    } else {
      if (!records) attributeRecords.set(element, records = new Map());
      records.set(name, {en: english, shown: next});
    }
    if (next !== value) element.setAttribute(name, next);
  }

  function translateTree(node, wide) {
    if (node.nodeType === 3) {
      translateText(node, wide);
      return;
    }
    if (node.nodeType !== 1 || skipped(node)) return;
    const walker = document.createTreeWalker(node, 5, {
      acceptNode(candidate) {
        return candidate.nodeType === 1 && candidate.matches(SKIP_TREE) ? 2 : 1;
      }
    });
    for (let candidate = walker.currentNode; candidate; candidate = walker.nextNode()) {
      if (candidate.nodeType === 3) {
        translateText(candidate, wide);
        continue;
      }
      ATTRIBUTES.forEach((name) => {
        if (candidate.hasAttribute(name)) translateAttribute(candidate, name, wide);
      });
    }
  }

  const observer = new root.MutationObserver((records) => {
    records.forEach((record) => {
      if (record.type === "characterData") translateText(record.target, false);
      else if (record.type === "attributes") translateAttribute(record.target, record.attributeName, false);
      else record.addedNodes.forEach((node) => translateTree(node, false));
    });
  });

  function setObserving(on) {
    if (on === observing) return;
    observing = on;
    if (!on) {
      observer.disconnect();
      return;
    }
    observer.observe(document.documentElement, {
      subtree: true,
      childList: true,
      characterData: true,
      attributes: true,
      attributeFilter: ATTRIBUTES
    });
  }

  function syncControls() {
    document.querySelectorAll("select[data-language-select]").forEach((select) => {
      if (select.value !== current) select.value = current;
    });
  }

  function applyLanguage(code) {
    const entry = language(code);
    // Changes app.js made since the last observer callback are still
    // English; translate them before the observer stops.
    observer.takeRecords().forEach((record) => {
      if (record.type === "characterData") translateText(record.target, false);
    });
    setObserving(false);
    applied = entry.code;
    document.documentElement.lang = entry.html;
    document.documentElement.dir = entry.dir;
    translateTree(document.body, true);
    document.documentElement.classList.remove("i18n-pending");
    setObserving(entry.code !== DEFAULT_LANGUAGE);
    listeners.forEach((listener) => {
      try {
        listener(entry.code);
      } catch (_) {
        // One listener must not stop the others.
      }
    });
  }

  // persist: "choice" (a picker; saved and put in the link), "link" (put in
  // the link only), or false.
  async function set(code, options = {}) {
    const next = normalize(code) || DEFAULT_LANGUAGE;
    const persist = options.persist === undefined ? "choice" : options.persist;
    current = next;
    syncControls();
    if (persist === "choice") writeStored(next);
    if (persist) writeURL(next);
    const ready = await loadCatalog(next);
    // A later choice may have arrived while this catalog loaded.
    if (current !== next) return;
    applyLanguage(ready ? next : DEFAULT_LANGUAGE);
  }

  // For code that needs a string before it reaches the page.
  function translate(text) {
    return translated(text);
  }

  // The English a node's text was translated from, so code comparing what
  // it wrote with what the page shows works in any language.
  function sourceOf(node) {
    if (!node) return "";
    if (applied === DEFAULT_LANGUAGE) return node.textContent;
    if (node.nodeType === 3) return englishOf(node.data, textRecords.get(node), false);
    let text = "";
    const walker = document.createTreeWalker(node, 4);
    for (let child = walker.nextNode(); child; child = walker.nextNode()) {
      text += englishOf(child.data, textRecords.get(child), false);
    }
    return text;
  }

  function attributeSourceOf(element, name) {
    const value = element?.getAttribute(name) ?? null;
    if (value === null || applied === DEFAULT_LANGUAGE) return value;
    return englishOf(value, attributeRecords.get(element)?.get(name), false);
  }

  // Participant names are never translated, even inside a sentence.
  function protect(name) {
    const value = String(name ?? "").trim();
    if (!value) return;
    if (protectedNames.size >= MAX_PROTECTED) protectedNames.clear();
    protectedNames.add(value);
  }

  function onChange(listener) {
    listeners.add(listener);
    return () => listeners.delete(listener);
  }

  function bindControls() {
    document.querySelectorAll("select[data-language-select]").forEach((select) => {
      if (select.dataset.languageBound) return;
      select.dataset.languageBound = "true";
      if (!select.options.length) {
        LANGUAGES.forEach((entry) => {
          const option = document.createElement("option");
          option.value = entry.code;
          option.lang = entry.html;
          option.translate = false;
          option.textContent = entry.name;
          select.append(option);
        });
      }
      select.value = current;
      select.addEventListener("change", () => set(select.value));
    });
  }

  const linkedLanguage = normalize(new URLSearchParams(root.location.search).get(URL_PARAMETER));
  current = read(root.location.search, readStored());
  if (current !== DEFAULT_LANGUAGE) document.documentElement.classList.add("i18n-pending");
  bindControls();
  // Opening the page only mirrors a language that is not the default into
  // the link (like connectionType); it saves nothing, so a shared link does
  // not overwrite the language someone saved on their own device.
  set(current, {persist: linkedLanguage || current !== DEFAULT_LANGUAGE ? "link" : false});

  root.SlowMeetI18n = Object.freeze({
    ...utilities,
    current: () => current,
    set,
    translate,
    sourceOf,
    attributeSourceOf,
    protect,
    onChange
  });
})(globalThis);
