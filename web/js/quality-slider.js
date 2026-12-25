// Phone settings sheet: an upload quality is an Automatic switch and a
// slider of fixed levels instead of a choice row whose list opens inside the
// already expanded Bandwidth group (three nested expand-in-place levels).
// The <select> stays the source of truth: the slider and switch write its
// value and fire the same input and change events the choice row does, so
// app.js keeps storing, limiting and applying the choice as before. Wider
// screens keep the choice row; style.css shows one or the other.
(function exposeQualitySlider(root) {
  // The slider position for a level index under the server's limits: the
  // highest allowed level at or below it, or the lowest allowed one when
  // nothing below is allowed. enabled lists each level's availability.
  function clampToEnabled(index, enabled) {
    const flags = Array.isArray(enabled) ? enabled : [];
    if (flags.length === 0) return 0;
    const from = Math.max(0, Math.min(flags.length - 1, Math.round(Number(index) || 0)));
    for (let step = from; step >= 0; step -= 1) if (flags[step]) return step;
    const lowest = flags.findIndex(Boolean);
    return lowest >= 0 ? lowest : from;
  }

  // The index of the value closest to target, or -1 without a usable one.
  // Ties keep the lower level, so a figure between two levels never claims
  // the dearer one.
  // A level's colour runs from red at the lowest step to green at the
  // highest (an HSL hue, 0 to 140), so how much is being sent reads at a
  // glance. A single-step slider is green.
  function levelHue(index, count) {
    if (!(count > 1)) return 140;
    const clamped = Math.min(Math.max(Number(index) || 0, 0), count - 1);
    return Math.round((clamped / (count - 1)) * 140);
  }

  function nearestIndex(values, target) {
    if (!Array.isArray(values) || !(Number(target) > 0)) return -1;
    let best = -1;
    values.forEach((value, index) => {
      if (!(Number(value) > 0)) return;
      if (best < 0 || Math.abs(value - target) < Math.abs(values[best] - target)) best = index;
    });
    return best;
  }

  // What the control shows for a select value: "auto" (the switch on),
  // "level" (a slider step), or "other" (a choice the slider does not hold,
  // such as Custom, which lives under Advanced).
  function modeFor(value, levels, autoValue = "auto") {
    if (value === autoValue) return "auto";
    return Array.isArray(levels) && levels.includes(value) ? "level" : "other";
  }

  // The line under the slider and its spoken value: the name, and the
  // estimate beside it when there is one ("Normal · up to 56 kB/s"). The
  // " · " join is one the page translation splits on.
  function valueText(name, detail) {
    const head = typeof name === "string" ? name.trim() : "";
    const tail = typeof detail === "string" ? detail.trim() : "";
    return head && tail ? `${head} · ${tail}` : head || tail;
  }

  // The option's own name without the "(server limit)" mark app.js adds to
  // a choice the server rules out.
  function optionName(option) {
    const text = option ? root.SlowMeetI18n?.sourceOf?.(option) ?? option.textContent : "";
    return String(text || "").replace(/ \(server limit\)$/, "").trim();
  }

  // attach builds the control's behaviour around markup already in the page:
  // container holds an Automatic checkbox ([data-quality-auto]), a range
  // input ([data-quality-range]), tick marks ([data-quality-ticks]), the
  // value line ([data-quality-name], [data-quality-detail]) and an optional
  // note for choices the slider does not hold ([data-quality-note]).
  // levels are the select values the slider steps through, lowest first.
  // Returns sync(state), which app.js calls whenever the select's options,
  // value or Automatic's level may have moved: state.automaticIndex is the
  // level Automatic sends now, state.otherIndex where to rest for a choice
  // the slider does not hold (-1: the lowest).
  function attach(container, {select, levels}) {
    const autoSwitch = container.querySelector("[data-quality-auto]");
    const range = container.querySelector("[data-quality-range]");
    const ticks = container.querySelector("[data-quality-ticks]");
    const nameNode = container.querySelector("[data-quality-name]");
    const detailNode = container.querySelector("[data-quality-detail]");
    const note = container.querySelector("[data-quality-note]");
    const i18n = root.SlowMeetI18n;
    let last = {automaticIndex: -1, otherIndex: -1};

    range.min = "0";
    range.max = String(levels.length - 1);
    range.step = "1";
    for (let index = 0; index < levels.length; index += 1) {
      ticks.append(root.document.createElement("span"));
    }

    const optionFor = (value) => [...select.options].find((option) => option.value === value);
    const enabledLevels = () => levels.map((value) => {
      const option = optionFor(value);
      return Boolean(option) && !option.disabled;
    });
    // Text written here is compared with its English source, so a translated
    // page does not rewrite (and re-translate) an unchanged line.
    const setText = (node, text) => {
      if (!node) return;
      const shown = i18n?.sourceOf?.(node) ?? node.textContent;
      if (shown !== text) node.textContent = text;
    };
    const setAttr = (node, name, value) => {
      const shown = i18n?.attributeSourceOf?.(node, name) ?? node.getAttribute(name);
      if (shown !== value) node.setAttribute(name, value);
    };

    // The value line for a slider step, before or after it is committed.
    // The thumb and the level's name take the level's colour (--quality-hue);
    // a Custom quality the slider does not hold has none and stays in the
    // accent colour.
    function paint(index) {
      if (index === null) container.style.removeProperty("--quality-hue");
      else container.style.setProperty("--quality-hue", String(levelHue(index, levels.length)));
    }

    function showLevel(index) {
      paint(index);
      const option = optionFor(levels[index]);
      const name = select.value === levels[index] && select.dataset.pickerDisplay
        ? select.dataset.pickerDisplay : optionName(option);
      show(name, option?.title || "");
    }
    function show(name, detail) {
      setText(nameNode, name);
      setText(detailNode, detail);
      setAttr(range, "aria-valuetext", valueText(name, detail));
    }

    function sync(state = last) {
      last = {...last, ...state};
      const enabled = enabledLevels();
      const mode = modeFor(select.value, levels);
      const top = enabled.lastIndexOf(true);
      // The steps the server rules out are drawn past the limit mark and
      // cannot be reached; the track stops at the last allowed one.
      container.style.setProperty("--quality-limit", top < 0 || top === levels.length - 1 ? "100%"
        : `${(top / (levels.length - 1)) * 100}%`);
      [...ticks.children].forEach((tick, index) => tick.classList.toggle("is-limited", !enabled[index]));
      container.dataset.mode = mode;
      autoSwitch.checked = mode === "auto";
      if (note) note.hidden = mode !== "other";
      let index;
      if (mode === "level") index = levels.indexOf(select.value);
      else if (mode === "auto") index = last.automaticIndex >= 0 ? last.automaticIndex : 0;
      else index = last.otherIndex >= 0 ? last.otherIndex : 0;
      // A kept choice the server now rules out sits at the highest step
      // still allowed, the one actually sent.
      range.value = String(clampToEnabled(index, enabled));
      paint(mode === "other" ? null : Number(range.value));
      if (mode === "level") showLevel(levels.indexOf(select.value));
      else {
        const option = select.selectedOptions[0];
        show(select.dataset.pickerDisplay || optionName(option), option?.title || "");
      }
    }

    function commit(value) {
      if (select.value === value) return;
      select.value = value;
      select.dispatchEvent(new Event("input", {bubbles: true}));
      select.dispatchEvent(new Event("change", {bubbles: true}));
    }

    // Dragging previews each step's name and estimate; letting go (or each
    // arrow-key step, which fires change too) chooses it, which also turns
    // Automatic off.
    range.addEventListener("input", () => {
      const index = clampToEnabled(range.value, enabledLevels());
      if (String(index) !== range.value) range.value = String(index);
      container.dataset.mode = "level";
      showLevel(index);
    });
    range.addEventListener("change", () => {
      commit(levels[clampToEnabled(range.value, enabledLevels())]);
      sync();
    });
    // Automatic off keeps the level Automatic was sending, so turning it
    // off changes nothing until the slider moves.
    autoSwitch.addEventListener("change", () => {
      commit(autoSwitch.checked ? "auto" : levels[clampToEnabled(range.value, enabledLevels())]);
      sync();
    });
    sync();
    return sync;
  }

  // Screen sharing on a phone is chosen by what is shared, not by numbers:
  // a purpose sets the frame rate ceiling and leaves the bitrate to the
  // adaptation (Automatic). Slides and documents want few, sharp frames;
  // video wants many. Wider screens keep the two number rows.
  const SCREEN_PURPOSES = Object.freeze({
    auto: Object.freeze({fps: "auto", bitrate: "auto"}),
    text: Object.freeze({fps: "5", bitrate: "auto"}),
    balanced: Object.freeze({fps: "15", bitrate: "auto"}),
    motion: Object.freeze({fps: "30", bitrate: "auto"})
  });

  // The purpose whose limits both rows hold now, or "" for limits set
  // another way (on a wider screen), which no purpose button claims.
  function screenPurposeFor(fps, bitrate) {
    return Object.keys(SCREEN_PURPOSES).find((key) =>
      SCREEN_PURPOSES[key].fps === fps && SCREEN_PURPOSES[key].bitrate === bitrate) || "";
  }

  // container holds one button per purpose ([data-purpose]). A purpose
  // whose frame rate the server rules out is disabled. Choosing writes both
  // selects and reports input and change from each that moved, as their
  // choice rows do. Returns sync(), for when options or values change.
  function attachPurpose(container, {fpsSelect, bitrateSelect}) {
    const buttons = [...container.querySelectorAll("[data-purpose]")];
    const usable = (select, value) => [...select.options].some((option) => option.value === value && !option.disabled);
    function set(select, value) {
      if (select.value === value) return;
      select.value = value;
      select.dispatchEvent(new Event("input", {bubbles: true}));
      select.dispatchEvent(new Event("change", {bubbles: true}));
    }
    function sync() {
      const current = screenPurposeFor(fpsSelect.value, bitrateSelect.value);
      const focusable = buttons.find((button) => button.dataset.purpose === current) || buttons[0];
      for (const button of buttons) {
        const purpose = SCREEN_PURPOSES[button.dataset.purpose];
        button.setAttribute("aria-checked", String(button.dataset.purpose === current));
        button.disabled = !purpose || !usable(fpsSelect, purpose.fps) || !usable(bitrateSelect, purpose.bitrate);
        if (root.document.activeElement?.parentElement !== container) button.tabIndex = button === focusable ? 0 : -1;
      }
    }
    container.addEventListener("click", (event) => {
      const button = event.target.closest("[data-purpose]");
      const purpose = button && !button.disabled && SCREEN_PURPOSES[button.dataset.purpose];
      if (!purpose) return;
      set(fpsSelect, purpose.fps);
      set(bitrateSelect, purpose.bitrate);
      sync();
    });
    // Arrow keys move focus along the buttons; Space or Enter chooses.
    container.addEventListener("keydown", (event) => {
      const step = {ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1}[event.key];
      if (!step) return;
      const all = buttons.filter((button) => !button.disabled);
      const current = all.indexOf(root.document.activeElement);
      if (current < 0) return;
      event.preventDefault();
      const rtl = /Left|Right/.test(event.key) && root.getComputedStyle?.(container).direction === "rtl";
      const next = all[(current + (rtl ? -step : step) + all.length) % all.length];
      all.forEach((button) => { button.tabIndex = button === next ? 0 : -1; });
      next.focus();
    });
    fpsSelect.addEventListener("change", sync);
    bitrateSelect.addEventListener("change", sync);
    sync();
    return sync;
  }

  const utilities = Object.freeze({clampToEnabled, levelHue, nearestIndex, modeFor, valueText, optionName, attach,
    SCREEN_PURPOSES, screenPurposeFor, attachPurpose});
  root.SlowMeetQualitySlider = utilities;
  if (typeof module !== "undefined" && module.exports) module.exports = utilities;
})(typeof window !== "undefined" ? window : globalThis);
